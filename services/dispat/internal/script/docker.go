// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package script

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
)

const (
	DockerImageEnv          = "DISPAT_INTERNAL_RUNTIME_IMAGE"
	dockerCLI               = "docker"
	dockerDigestFormat      = "{{.Manifest.Digest}}"
	dockerMetadataTimeout   = 45 * time.Second
	dockerCleanupTimeout    = 30 * time.Second
	dockerWaitDelay         = 5 * time.Second
	dockerNameBytes         = 16
	dockerOutputEnv         = "DISPAT_OUTPUT"
	dockerDigestDelimiter   = "@"
	dockerMountFormat       = "type=bind,src=%s,dst=%s"
	dockerUnconfiguredError = "Docker runtime needs an image or a Buildx target"
	dockerMissingError      = "Docker is unavailable, install and start Docker or select runtime.type os where permitted: %w"
	dockerBuildOnlyError    = "runtime.build requires dispat:build as the script command"
	dockerNestedError       = "nested execution cannot change the active Docker runtime"
	dockerImageError        = "invalid Docker image reference"
	dockerDigestError       = "registry did not return a valid Docker manifest SHA-256 digest"
	dockerInspectError      = "cannot resolve Docker image manifest: %w"
	dockerOutputError       = "DISPAT_OUTPUT must name a regular Dispat output file"
	dockerPathError         = "Docker runtime path must stay inside the repository root"
	dockerMountError        = "Docker mount paths cannot contain commas, quotes or line breaks"
	dockerWindowsHostError  = "a Docker image runtime mounts the checkout at its own path inside a Linux container, which a Windows path cannot be: run dispat in WSL or select runtime.type os"
	windowsHostOS           = "windows"
	dockerPullFlag          = "--pull"
	dockerPullNever         = "never"
	dockerImageIDFormat     = "{{.Id}}"
	dockerPullErrorFormat   = "cannot pull Docker image %s: %v"
	dockerWarning           = "Docker image uses a mutable tag, run dispat compute docker --write to pin it"
	dockerRuntimeDebug      = "resolved Docker runtime"
	dockerFinishedTrace     = "Docker command finished"
	dockerOperationKey      = "operation"
	dockerImageKey          = "image"
	dockerDurationKey       = "duration"
)

// dockerHostOS is a variable so a test on any host can take the Windows path.
var dockerHostOS = runtime.GOOS

var dockerDigestPattern = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var dockerEnvPattern = regexp.MustCompile("^[A-Za-z_][A-Za-z_0-9]*$")
var dockerTagPattern = regexp.MustCompile(`^(?:[a-zA-Z0-9][a-zA-Z0-9.-]*:[0-9]+/)?[a-z0-9]+(?:[._/-]+[a-z0-9]+)*(?::[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127})?$`)

// IsDockerImageReference reports an image name with an optional tag and an
// optional SHA-256 digest, the one form the configuration and the runtime
// accept: a registry host must start with a letter or digit, so no
// reference reaches Docker as something it could read as an option.
func IsDockerImageReference(image string) bool {
	name, digest, pinned := strings.Cut(image, dockerDigestDelimiter)
	if pinned && !dockerDigestPattern.MatchString(digest) {
		return false
	}
	return dockerTagPattern.MatchString(name) && !strings.Contains(name, "//")
}

// ValidateDockerPin checks the signed reference without contacting a registry.
func ValidateDockerPin(image string) error {
	if !strings.Contains(image, dockerDigestDelimiter) || !IsDockerImageReference(image) {
		return errors.New(dockerImageError)
	}
	return nil
}

// ResolveDockerImage preserves the tag for configuration updates; execution uses only the digest.
func ResolveDockerImage(ctx context.Context, image string) (string, error) {
	name, digest, pinned := strings.Cut(image, dockerDigestDelimiter)
	if pinned {
		if err := ValidateDockerPin(image); err != nil {
			return "", err
		}
		return image, nil
	}
	if !IsDockerImageReference(name) {
		return "", errors.New(dockerImageError)
	}
	ctx, cancel := context.WithTimeout(ctx, dockerMetadataTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, dockerCLI, "buildx", "imagetools", "inspect", "--format", dockerDigestFormat, name)
	cmd.WaitDelay = dockerWaitDelay
	setSysProcAttr(cmd)
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf(dockerInspectError, err)
	}
	digest = strings.TrimSpace(string(output))
	if !dockerDigestPattern.MatchString(digest) {
		return "", errors.New(dockerDigestError)
	}
	return name + dockerDigestDelimiter + digest, nil
}

func dockerPullReference(image string) string {
	name, digest, _ := strings.Cut(image, dockerDigestDelimiter)
	if tag := strings.LastIndexByte(name, ':'); tag > strings.LastIndexByte(name, '/') {
		name = name[:tag]
	}
	return name + dockerDigestDelimiter + digest
}

// Every frame can construct several runtimes. Only the first eligible image
// runtime in this process scans for abandoned tasks. Other frames need not
// wait for the Docker listing or for cleanup to finish.
var processSweepStarted atomic.Bool

// DockerRuntime owns one resolved image, even across multiple commands in a frame.
type DockerRuntime struct {
	root          string
	runtime       models.Runtime
	shell         []string
	log           *logger.Logger
	validate      sync.Once
	sweepStarted  *atomic.Bool
	validationErr error
	image         string
	nested        bool
	limits        *MinerLimits
	minerListings MinerListings
	// isolatedBuilder gives every Buildx task a builder of its own that is
	// removed afterwards, trading the shared layer cache for proof of stop.
	isolatedBuilder bool
}

var _ Runnerx = (*DockerRuntime)(nil)

func NewDockerRuntime(root string, runtime models.Runtime, shell []string, log zerolog.Logger) *DockerRuntime {
	if len(shell) == 0 {
		shell = DefaultShell()
	}
	return &DockerRuntime{sweepStarted: &processSweepStarted, root: root, runtime: runtime, shell: shell, log: logbridge.FromZerolog(log)}
}

// IsolateBuilder makes every dispat:build task create and remove its own
// Buildx builder. A choreographer needs that: removing the builder is what
// proves a cancelled build stopped before it settles the task.
func (r *DockerRuntime) IsolateBuilder() {
	r.isolatedBuilder = true
}

func (r *DockerRuntime) Validate(ctx context.Context) error {
	r.validate.Do(func() { r.validationErr = r.prepare(ctx) })
	return r.validationErr
}

func (r *DockerRuntime) prepare(ctx context.Context) error {
	image := r.runtime.Image
	if r.runtime.Build != nil {
		image = r.runtime.Build.Image
	}
	if image == "" {
		return errors.New(dockerUnconfiguredError)
	}
	if r.limits != nil {
		if err := r.validateMiner(image); err != nil {
			return err
		}
	}
	if active := os.Getenv(DockerImageEnv); active != "" {
		sameTag := !strings.Contains(image, dockerDigestDelimiter) && strings.HasPrefix(active, image+dockerDigestDelimiter)
		if r.runtime.Build != nil || image != active && !sameTag {
			return errors.New(dockerNestedError)
		}
		r.nested = true
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, dockerMetadataTimeout)
	defer cancel()
	if err := dockerRun(ctx, []string{"version", "--format", "{{.Server.Version}}"}, dockerProcess{}); err != nil {
		return fmt.Errorf(dockerMissingError, err)
	}
	pinned, err := ResolveDockerImage(ctx, image)
	if err != nil {
		return err
	}
	if pinned != image {
		r.log.Warn(dockerWarning, logger.Str(dockerImageKey, pinned))
	}
	r.image = pinned
	if r.runtime.Build == nil && r.sweepStarted.CompareAndSwap(false, true) {
		r.sweepTasks(ctx)
	}
	r.log.Debug(dockerRuntimeDebug, logger.Str(dockerImageKey, pinned))
	return nil
}

type dockerProcess struct {
	dir            string
	stdout, stderr io.Writer
	// env replaces the Docker client's environment when it carries task
	// values; nil inherits the host's.
	env []string
}

func dockerRun(ctx context.Context, args []string, p dockerProcess) error {
	cmd := exec.CommandContext(ctx, dockerCLI, args...)
	cmd.Dir = p.dir
	if p.env != nil {
		cmd.Env = p.env
	}
	cmd.Stdout = p.stdout
	cmd.Stderr = p.stderr
	cmd.WaitDelay = dockerWaitDelay
	setSysProcAttr(cmd)
	return cmd.Run()
}

func (r *DockerRuntime) Run(ctx context.Context, dir, command string, env []string, stdout, stderr io.Writer) error {
	if err := r.Validate(ctx); err != nil {
		return err
	}
	if r.nested {
		runner := ShellRunner{Shell: r.shell, log: r.log}
		return runner.Run(ctx, dir, command, env, stdout, stderr)
	}
	var id [dockerNameBytes]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	task := dockerTask{name: "dispat-" + hex.EncodeToString(id[:]), env: env, process: dockerProcess{dir: dir, stdout: stdout, stderr: stderr}}
	started := time.Now()
	defer func() {
		if r.log.IsEnabled(logger.LevelTrace) {
			r.log.Trace(dockerFinishedTrace, logger.Duration(dockerDurationKey, time.Since(started)), logger.Str(dockerOperationKey, task.name))
		}
	}()
	if r.runtime.Build != nil {
		if command != models.BuildCommand {
			return errors.New(dockerBuildOnlyError)
		}
		return r.build(ctx, task)
	}
	return r.container(ctx, task, command)
}

type dockerTask struct {
	name    string
	env     []string
	process dockerProcess
}

func dockerMount(path string) (string, error) {
	if strings.ContainsAny(path, ",\"\r\n") {
		return "", errors.New(dockerMountError)
	}
	return fmt.Sprintf(dockerMountFormat, path, path), nil
}

func (r *DockerRuntime) container(ctx context.Context, task dockerTask, command string) (result error) {
	if dockerHostOS == windowsHostOS {
		return errors.New(dockerWindowsHostError)
	}
	root, err := filepath.Abs(r.root)
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(task.process.dir)
	if err != nil {
		return err
	}
	if !insideRoot(root, dir) {
		return errors.New(dockerPathError)
	}
	mount, err := dockerMount(root)
	if err != nil {
		return err
	}
	args := []string{"run", "--rm", "--init", "--env", "HOME=/tmp", "--name", task.name, "--mount", mount, "--workdir", dir}
	args = append(args, currentTaskOwner().labels()...)
	if r.limits != nil {
		args = append(args, r.limits.flags()...)
	}
	if uid := os.Getuid(); uid >= 0 {
		args = append(args, "--user", fmt.Sprintf("%d:%d", uid, os.Getgid()))
	}
	environment, err := r.environment(task.env)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp("", currentTaskOwner().environmentPattern())
	if err != nil {
		return err
	}
	defer func() {
		if err := os.Remove(file.Name()); err != nil {
			result = errors.Join(result, err)
		}
	}()
	if err := errors.Join(writeDockerEnvironmentFile(file, environment.file), file.Close()); err != nil {
		return err
	}
	args = append(args, "--env-file", file.Name())
	for _, name := range environment.names {
		args = append(args, "--env", name)
	}
	if len(environment.client) > 0 {
		// The client that carries task values gets a minimal environment and
		// must not pull: a pull could start a credential helper, and every
		// process the client starts inherits its environment.
		if err := ensureDockerImage(ctx, dockerPullReference(r.image), task.process); err != nil {
			return err
		}
		args = append(args, dockerPullFlag, dockerPullNever)
		task.process.env = dockerClientEnvironment(os.Environ(), environment.client)
	}
	output := environment.output
	if output != "" && !insideRoot(root, output) {
		info, err := os.Lstat(output)
		outputDir := filepath.Clean(filepath.Dir(output))
		allowedDir := filepath.Clean(os.TempDir())
		if r.limits != nil && len(r.minerListings.entries) != 0 {
			allowedDir = filepath.Dir(root)
		}
		if err != nil || !info.Mode().IsRegular() || !strings.HasPrefix(filepath.Base(output), "dispat-output-") || outputDir != allowedDir {
			return errors.New(dockerOutputError)
		}
		outputMount, err := dockerMount(output)
		if err != nil {
			return err
		}
		args = append(args, "--mount", outputMount)
	}
	args = append(args, "--env", DockerImageEnv+"="+r.image, "--entrypoint", r.shell[0], dockerPullReference(r.image))
	args = append(args, r.shell[1:]...)
	args = append(args, command)
	if err := checkDarwinArguments(args, task.process.env, environment.client); err != nil {
		return err
	}
	err = dockerRun(ctx, args, task.process)
	if ctx.Err() != nil || err != nil {
		cleanupErr := removeDockerResource(ctx, []string{"rm", "--force", task.name})
		if cleanupErr == nil && ctx.Err() == nil {
			return err
		}
		cause := context.Cause(ctx)
		if cause == ctx.Err() {
			cause = nil
		}
		return errors.Join(err, ctx.Err(), cause, cleanupErr)
	}
	return err
}

// ensureDockerImage pulls a missing image with the host's own environment
// and no task value, so a credential helper never sees one.
func ensureDockerImage(ctx context.Context, image string, process dockerProcess) error {
	if dockerRun(ctx, []string{"image", "inspect", "--format", dockerImageIDFormat, image}, dockerProcess{dir: process.dir}) == nil {
		return nil
	}
	if err := dockerRun(ctx, []string{"pull", "--quiet", image}, dockerProcess{dir: process.dir, stderr: process.stderr}); err != nil {
		return fmt.Errorf(dockerPullErrorFormat, image, err)
	}
	return nil
}

func removeDockerResource(ctx context.Context, args []string) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), dockerCleanupTimeout)
	defer cancel()
	if err := dockerRun(cleanup, args, dockerProcess{}); err != nil {
		return errors.Join(ErrProcessGroupUnsettled, err)
	}
	return nil
}

func insideRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

// MinerLimits are the operator's per-assignment ceilings, independent of the job recipe.
type MinerLimits struct {
	CPUPercent  int
	MemoryBytes int64
	PIDs        int
}

const (
	minerRuntimeError     = "miner Docker execution needs a pinned image, an isolated source tree and positive CPU, memory and process limits"
	minerPrivateFileError = "miner source tree contains Git or SSH credentials"
	cpuPercentPerCore     = 100
	minerHome             = "/tmp"
)

func NewMinerDockerRuntime(root string, runtime models.Runtime, shell []string, log zerolog.Logger, limits MinerLimits) *DockerRuntime {
	r := NewDockerRuntime(root, runtime, shell, log)
	r.limits = &limits
	return r
}

func (r *DockerRuntime) validateMiner(image string) error {
	limits := r.limits
	if r.runtime.Build != nil || !strings.Contains(image, dockerDigestDelimiter) || os.Getenv(DockerImageEnv) != "" || limits.CPUPercent <= 0 || limits.MemoryBytes <= 0 || limits.PIDs <= 0 || os.Getuid() <= 0 {
		return errors.New(minerRuntimeError)
	}
	// Only disposable, source-only materializations can be bound into the guest.
	return filepath.WalkDir(r.root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch strings.ToLower(entry.Name()) {
		case ".git", ".ssh", ".gnupg", ".docker", ".git-credentials", ".netrc":
			return errors.New(minerPrivateFileError)
		}
		if path == r.root && !entry.IsDir() || entry.Type()&os.ModeSocket != 0 {
			return errors.New(minerPrivateFileError)
		}
		return nil
	})
}

func safeMinerEnvironment(key string) bool {
	switch key {
	case "SSH_AUTH_SOCK", "SSH_AGENT_PID", "GIT_SSH_COMMAND", "GIT_ASKPASS", "SSH_ASKPASS", "DOCKER_HOST", "DOCKER_CONFIG", "GITHUB_TOKEN":
		return false
	}
	return !strings.Contains(key, "PRIVATE_KEY") && !strings.HasSuffix(key, "_TOKEN") && !strings.HasSuffix(key, "_PASSWORD") && !strings.HasSuffix(key, "_SECRET") && !strings.HasSuffix(key, "_SIGNER")
}

func (l MinerLimits) flags() []string {
	cpu := fmt.Sprintf("%d.%02d", l.CPUPercent/cpuPercentPerCore, l.CPUPercent%cpuPercentPerCore)
	memory := strconv.FormatInt(l.MemoryBytes, 10)
	return []string{"--platform", MinerPlatform, "--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--read-only", "--tmpfs", minerHome + ":rw,nosuid,nodev", "--cpus", cpu, "--memory", memory, "--memory-swap", memory, "--pids-limit", strconv.Itoa(l.PIDs), "--env", "HOME=" + minerHome}
}

const (
	taskFilePrefix         = "dispat-docker-env-"
	taskFileSeparator      = "-"
	taskFilePattern        = "*"
	taskFileListWarning    = "could not list Docker task environment files"
	taskFileRemovalWarning = "could not remove an abandoned Docker task environment file"
	taskFileSuffixBits     = 32
)

func (owner taskOwner) environmentPrefix() string {
	return taskFilePrefix + hex.EncodeToString([]byte(owner.boot)) + taskFileSeparator + hex.EncodeToString([]byte(owner.namespace)) + taskFileSeparator
}

func (owner taskOwner) environmentPattern() string {
	return owner.environmentPrefix() + owner.pid + taskFileSeparator + owner.nonce + taskFileSeparator + taskFilePattern
}

// Docker may already have removed the container. Never read a path from
// its labels or open a file left by another process.
func (r *DockerRuntime) sweepEnvironmentFiles(ctx context.Context, owner taskOwner) {
	dir := os.TempDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		r.log.Warn(taskFileListWarning)
		return
	}
	prefix := owner.environmentPrefix()
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		rest, found := strings.CutPrefix(entry.Name(), prefix)
		if !found || !entry.Type().IsRegular() {
			continue
		}
		pidText, rest, found := strings.Cut(rest, taskFileSeparator)
		if !found {
			continue
		}
		nonce, suffix, found := strings.Cut(rest, taskFileSeparator)
		if !found || !taskNonceExpression.MatchString(nonce) {
			continue
		}
		if _, err := strconv.ParseUint(suffix, 10, taskFileSuffixBits); err != nil {
			continue
		}
		pid, valid := taskOwnerPID(pidText)
		if !valid || taskProcessState(pid) != taskOwnerDead {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			r.log.Warn(taskFileRemovalWarning, logger.Int(taskPIDKey, pid))
		}
	}
}
