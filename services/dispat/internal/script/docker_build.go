// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package script

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const (
	githubCacheType            = "type=gha"
	githubActionsEnv           = "GITHUB_ACTIONS"
	githubActionsActive        = "true"
	githubCommitEnv            = "GITHUB_SHA"
	testCommitEnv              = "TEST_COMMIT"
	dockerBuildCacheOnly       = "cacheonly"
	dockerBuildLocal           = "local"
	dockerBuildOutputError     = "Docker build output must be cacheonly or local with a destination"
	dockerBuildSecretError     = "Docker build secrets require a simple ID and an environment variable name"
	dockerBuildMissingEnvError = "Docker build refers to unavailable variable %q"
	dockerCommitError          = "cannot resolve the commit for the Docker build: %w"
	dockerBuildArgError        = "Docker build argument or context name is invalid"
	// %v on purpose: a failed builder is no exit status of the build, and a
	// wrapped *exec.ExitError would make `dispat exec` exit with it silently.
	dockerBuilderErrorFormat = "cannot create the shared Buildx builder %s: %v"
	// One BuildKit image digest gives one builder name: 12 hexadecimal
	// characters keep names short and distinct for any realistic set of pins.
	dockerSharedBuilderPrefix      = "dispat-buildkit-"
	dockerSharedBuilderDigestChars = 12
	dockerDigestAlgorithmPrefix    = "sha256:"
)

func (r *DockerRuntime) build(ctx context.Context, task dockerTask) error {
	if r.isolatedBuilder {
		return r.buildIsolated(ctx, task)
	}
	builder := dockerBuilderName(r.image)
	args, err := r.buildArgs(ctx, task, builder)
	if err != nil {
		return err
	}
	if err := ensureDockerBuilder(ctx, builder, r.image, task.process); err != nil {
		return err
	}
	return dockerRun(ctx, args, task.process)
}

// buildIsolated gives the task a builder of its own and removes it, which is
// how a choreographer proves that a cancelled build stopped.
func (r *DockerRuntime) buildIsolated(ctx context.Context, task dockerTask) error {
	args, err := r.buildArgs(ctx, task, task.name)
	if err != nil {
		return err
	}
	create := dockerBuilderCreateArgs(task.name, r.image)
	if err = dockerRun(ctx, create, dockerProcess{dir: task.process.dir, stderr: task.process.stderr}); err != nil {
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), removeDockerResource(ctx, []string{"buildx", "rm", "--force", task.name}))
		}
		return err
	}
	err = dockerRun(ctx, args, task.process)
	cleanupErr := removeDockerResource(ctx, []string{"buildx", "rm", "--force", task.name})
	return errors.Join(err, ctx.Err(), cleanupErr)
}

// dockerBuilderName names the builder after its pinned BuildKit image, so
// every build with that image on one Docker host shares the builder and its
// layer cache, and a different pin never reuses another version's state.
func dockerBuilderName(image string) string {
	_, digest, _ := strings.Cut(image, dockerDigestDelimiter)
	digest = strings.TrimPrefix(digest, dockerDigestAlgorithmPrefix)
	return dockerSharedBuilderPrefix + digest[:min(len(digest), dockerSharedBuilderDigestChars)]
}

func dockerBuilderCreateArgs(name, image string) []string {
	return []string{"buildx", "create", "--driver", "docker-container", "--driver-opt", "image=" + dockerPullReference(image), "--name", name}
}

// dockerBuilderMutex keeps this process's parallel tasks from racing to
// create the same builder; another process that wins the race is detected
// by inspecting again.
var dockerBuilderMutex sync.Mutex

func ensureDockerBuilder(ctx context.Context, name, image string, process dockerProcess) error {
	dockerBuilderMutex.Lock()
	defer dockerBuilderMutex.Unlock()
	inspect := []string{"buildx", "inspect", name}
	quiet := dockerProcess{dir: process.dir}
	if dockerRun(ctx, inspect, quiet) == nil {
		return nil
	}
	createErr := dockerRun(ctx, dockerBuilderCreateArgs(name, image), dockerProcess{dir: process.dir, stderr: process.stderr})
	if createErr == nil || dockerRun(ctx, inspect, quiet) == nil {
		return nil
	}
	return fmt.Errorf(dockerBuilderErrorFormat, name, createErr)
}

func (r *DockerRuntime) buildArgs(ctx context.Context, task dockerTask, builder string) ([]string, error) {
	b := r.runtime.Build
	env := make(map[string]string, len(task.env))
	for _, pair := range task.env {
		key, value, ok := strings.Cut(pair, "=")
		if ok {
			env[key] = value
		}
	}
	for _, key := range []string{"DISPAT_PACKAGE", "DISPAT_NEW_VERSION", "DISPAT_OUTPUT_DIST_DIR", "DISPAT_TEST_LANE", "DISPAT_TEST_REQUIRE_ALL"} {
		if _, ok := env[key]; !ok {
			if value, ok := os.LookupEnv(key); ok {
				env[key] = value
			}
		}
	}
	if env["DISPAT_TEST_REQUIRE_ALL"] == "" {
		env["DISPAT_TEST_REQUIRE_ALL"] = "false"
	}
	if _, ok := b.Args[testCommitEnv]; ok && env[testCommitEnv] == "" && strings.Contains(b.Args[testCommitEnv], testCommitEnv) {
		commit, err := buildCommit(ctx, task.process.dir)
		if err != nil {
			return nil, err
		}
		env[testCommitEnv] = commit
	}
	protected := make(map[string]bool, len(b.Secrets))
	for _, name := range b.Secrets {
		protected[name] = true
	}
	var missing string
	expand := func(value string) string {
		return os.Expand(value, func(name string) string {
			resolved, ok := env[name]
			if !ok || protected[name] || !safeMinerEnvironment(name) {
				missing = name
				return ""
			}
			return resolved
		})
	}
	root, err := filepath.Abs(r.root)
	if err != nil {
		return nil, err
	}
	path := func(value string) (string, error) {
		expanded := expand(value)
		if !filepath.IsAbs(expanded) {
			expanded = filepath.Join(task.process.dir, expanded)
		}
		return buildPath(root, expanded)
	}
	dir, err := path(b.Context)
	if err != nil {
		return nil, err
	}
	args := []string{"buildx", "build", "--builder", builder}
	if b.Dockerfile != "" {
		file, err := path(b.Dockerfile)
		if err != nil {
			return nil, err
		}
		args = append(args, "--file", file)
	}
	if b.Target != "" {
		args = append(args, "--target", expand(b.Target))
	}
	if len(b.Platforms) > 0 {
		args = append(args, "--platform", strings.Join(b.Platforms, ","))
	}
	for _, name := range slices.Sorted(maps.Keys(b.Args)) {
		if !dockerEnvPattern.MatchString(name) {
			return nil, errors.New(dockerBuildArgError)
		}
		// Forward an explicitly named host value through Buildx's name-only
		// form. Task variables take precedence, and secrets have their own
		// transport instead of becoming cached Dockerfile arguments.
		if _, declared := env[name]; !declared && b.Args[name] == "$"+name {
			if _, available := os.LookupEnv(name); available {
				if !safeMinerEnvironment(name) || protected[name] {
					return nil, errors.New(dockerBuildSecretError)
				}
				args = append(args, "--build-arg", name)
				continue
			}
		}
		args = append(args, "--build-arg", name+"="+expand(b.Args[name]))
	}
	for _, name := range slices.Sorted(maps.Keys(b.Contexts)) {
		if name == "" || strings.ContainsAny(name, ",=") {
			return nil, errors.New(dockerBuildArgError)
		}
		target, err := path(b.Contexts[name])
		if err != nil {
			return nil, err
		}
		args = append(args, "--build-context", name+"="+target)
	}
	for _, id := range slices.Sorted(maps.Keys(b.Secrets)) {
		name := b.Secrets[id]
		if !dockerEnvPattern.MatchString(id) || !dockerEnvPattern.MatchString(name) {
			return nil, errors.New(dockerBuildSecretError)
		}
		if os.Getenv(name) != "" {
			args = append(args, "--secret", "id="+id+",env="+name)
		}
	}
	for _, option := range []struct {
		flag   string
		values []string
	}{{"--cache-from", b.CacheFrom}, {"--cache-to", b.CacheTo}} {
		for _, value := range option.values {
			if strings.HasPrefix(value, githubCacheType) && os.Getenv(githubActionsEnv) != githubActionsActive {
				continue
			}
			cache, err := dockerCache(root, task.process.dir, option.flag, expand(value))
			if err != nil {
				return nil, err
			}
			args = append(args, option.flag, cache)
		}
	}
	output := "type=" + dockerBuildCacheOnly
	switch b.Output.Type {
	case "", dockerBuildCacheOnly:
		if b.Output.Destination != "" {
			return nil, errors.New(dockerBuildOutputError)
		}
	case dockerBuildLocal:
		if b.Output.Destination == "" {
			return nil, errors.New(dockerBuildOutputError)
		}
		destination, err := path(b.Output.Destination)
		if err != nil {
			return nil, err
		}
		output = "type=local,dest=" + destination
	default:
		return nil, errors.New(dockerBuildOutputError)
	}
	if missing != "" {
		return nil, fmt.Errorf(dockerBuildMissingEnvError, missing)
	}
	return append(args, "--output", output, dir), nil
}

func buildPath(root, path string) (string, error) {
	full, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if !insideRoot(root, full) || strings.ContainsAny(full, ",\"\r\n") {
		return "", errors.New(dockerPathError)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	// A local exporter may create missing directories, but no existing parent can point outside the workspace.
	for current := full; ; current = filepath.Dir(current) {
		if _, err := os.Lstat(current); errors.Is(err, os.ErrNotExist) && current != root {
			continue
		}
		real, err := filepath.EvalSymlinks(current)
		if err != nil || !insideRoot(canonical, real) {
			return "", errors.New(dockerPathError)
		}
		return full, nil
	}
}

func buildCommit(ctx context.Context, dir string) (string, error) {
	if revision := os.Getenv(githubCommitEnv); revision != "" {
		return revision, nil
	}
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
	cmd.Dir = dir
	cmd.WaitDelay = dockerWaitDelay
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf(dockerCommitError, err)
	}
	return strings.TrimSpace(string(out)), nil
}

var dockerCacheScope = regexp.MustCompile("^[A-Za-z0-9._/-]+$")
var dockerCacheRegistry = regexp.MustCompile("^[A-Za-z0-9._-]+(:[0-9]+)?/[a-z0-9._/-]+(:[a-zA-Z0-9._-]+)?$")
var errInvalidDockerCache = errors.New("invalid Docker cache type or options, use gha scope, a registry image or a local workspace path")

func dockerCache(root, dir, flag, spec string) (string, error) {
	parts := strings.Split(spec, ",")
	if len(parts) < 2 || len(parts) > 3 {
		return "", errInvalidDockerCache
	}
	export := flag == "--cache-to"
	if len(parts) == 3 && (!export || parts[2] != "mode=max" && parts[2] != "mode=min") {
		return "", errInvalidDockerCache
	}
	key, value, ok := strings.Cut(parts[1], "=")
	if !ok || value == "" {
		return "", errInvalidDockerCache
	}
	switch parts[0] {
	case githubCacheType:
		if key != "scope" || !dockerCacheScope.MatchString(value) {
			return "", errInvalidDockerCache
		}
	case "type=registry":
		if key != "ref" || !dockerCacheRegistry.MatchString(value) {
			return "", errInvalidDockerCache
		}
	case "type=local":
		if export && key != "dest" || !export && key != "src" || !filepath.IsLocal(value) {
			return "", errInvalidDockerCache
		}
		path, err := buildPath(root, filepath.Join(dir, value))
		if err != nil {
			return "", errors.Join(errInvalidDockerCache, err)
		}
		parts[1] = key + "=" + path
	default:
		return "", errInvalidDockerCache
	}
	return strings.Join(parts, ","), nil
}
