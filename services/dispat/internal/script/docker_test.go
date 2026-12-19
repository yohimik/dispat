// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build unix

package script

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

const imageTag = "registry.example:5000/org/image:test"
const manifestDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const imagePin = imageTag + "@" + manifestDigest

var sharedBuilder = dockerBuilderName(imagePin, dockerDefaultContext)

func recordDocker(t *testing.T) (string, func() string) {
	t.Helper()
	bin := t.TempDir()
	root := t.TempDir()
	log := filepath.Join(bin, "log")
	t.Setenv(DockerImageEnv, "")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("DOCKER_LOG", log)
	t.Setenv("DIGEST", manifestDigest)
	t.Setenv("ERROR_CODE", "0")
	t.Setenv("FAIL_CLEANUP", "")
	t.Setenv("BLOCK_TASK", "")
	t.Setenv("DOCKER_TEST_DUMP_NAME", "")
	t.Setenv("CREATE_RACE", "")
	t.Setenv("CREATE_DELAY", "0")
	t.Setenv("BROKEN_BUILDER", "")
	t.Setenv("MISSING_IMAGE", "")
	t.Setenv("PULL_FAILS", "")
	t.Setenv("DOCKER_TEST_DUMP_ENV", "")
	t.Setenv("DOCKER_TEST_REQUIRE_CONTAINER_HOST", "")
	t.Setenv("DOCKER_HOST", "")
	require.NoError(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
echo "$*" >>"$DOCKER_LOG"
printf '%s %s VALUE=%s\n' "$1" "$2" "${VALUE:+set}" >>"$DOCKER_LOG.seen"
if test -n "${DOCKER_TEST_DUMP_NAME:-}"; then eval "printf '%s' \"\${$DOCKER_TEST_DUMP_NAME}\"" >"$DOCKER_LOG.value"; fi
case "$1 $2" in
 "buildx imagetools") echo "$DIGEST";;
 "version --format") exit 0;;
 "buildx inspect")
  if test "$3" = --bootstrap; then name=$4; else name=$3; fi
  test -e "$DOCKER_LOG.builder.$name" || exit 1
  if test "$3" = --bootstrap; then test "$name" != "${BROKEN_BUILDER:-}"; exit; fi
  cat "$DOCKER_LOG.builder.$name";;
 "buildx create")
  sleep "${CREATE_DELAY:-0}"
  describe() { printf 'Driver: docker-container\nDriver Options: %s\n' "$6" >"$DOCKER_LOG.builder.$8"; }
  if test -n "${CREATE_RACE:-}"; then describe "$@"; exit 5; fi
  test "${CREATE_CODE:-0}" = 0 && describe "$@"; exit "${CREATE_CODE:-0}";;
 "buildx rm") rm -f "$DOCKER_LOG.builder.$4"; test -z "$FAIL_CLEANUP";;
 "rm --force") test -z "$FAIL_CLEANUP";;
 "context show") echo default;;
 "image inspect") test -z "${MISSING_IMAGE:-}";;
 "pull --quiet") test -z "${PULL_FAILS:-}";;
 "run --rm") if test -n "${DOCKER_TEST_DUMP_ENV:-}"; then env >"$DOCKER_LOG.env"; fi
  if test -n "${DOCKER_TEST_REQUIRE_CONTAINER_HOST:-}" && test -z "${CONTAINER_HOST:-}"; then echo "no engine" >&2; exit 125; fi
  printf 'stdout'
  printf 'stderr' >&2
  if test -n "${BLOCK_TASK:-}"; then sleep 30; fi
  exit "${ERROR_CODE:-0}";;
 *)
  printf 'stdout'
  printf 'stderr' >&2
  if test -n "$BLOCK_TASK"; then sleep 30; fi
  exit "$ERROR_CODE"
 ;;
esac
`), 0700))
	return root, func() string {
		data, err := os.ReadFile(log)
		require.NoError(t, err)
		return string(data)
	}
}

func TestResolveDockerImage(t *testing.T) {
	root, calls := recordDocker(t)
	t.Setenv("DIGEST", "bad")
	_, err := ResolveDockerImage(t.Context(), imageTag)
	require.ErrorContains(t, err, "manifest SHA")
	pinned, err := ResolveDockerImage(t.Context(), imagePin)
	require.NoError(t, err)
	require.Equal(t, imagePin, pinned)
	require.Equal(t, 1, strings.Count(calls(), "imagetools"))
	require.Equal(t, "registry.example:5000/org/image@"+manifestDigest, dockerPullReference(pinned))
	require.Equal(t, "host:443/node@"+manifestDigest, dockerPullReference("host:443/node@"+manifestDigest))
	for _, input := range []string{"", "--bad", "https://invalid", "name@bad", "-registry:5000/org/image:test", "-registry:5000/org/image@" + manifestDigest} {
		_, err = ResolveDockerImage(t.Context(), input)
		require.ErrorContains(t, err, "invalid Docker")
	}
	t.Setenv("PATH", root)
	_, err = ResolveDockerImage(t.Context(), imageTag)
	require.ErrorContains(t, err, "cannot resolve")
	require.ErrorContains(t, NewDockerRuntime(root, models.Runtime{Image: imageTag}, nil, zerolog.Nop()).Validate(t.Context()), "Docker is unavailable")
}

func TestDockerRunnerPreservesOutputAndExitStatus(t *testing.T) {
	root, calls := recordDocker(t)
	runner := NewDockerRuntime(root, models.Runtime{Image: imageTag}, []string{"bash", "-eu", "-c"}, zerolog.Nop())
	var out, stderr bytes.Buffer
	t.Setenv("SECRET", "host-secret")
	output, err := os.CreateTemp("", "dispat-output-")
	require.NoError(t, err)
	require.NoError(t, output.Close())
	t.Cleanup(func() { _ = os.Remove(output.Name()) })
	require.NoError(t, runner.Run(t.Context(), root, "echo 'hello world'", []string{"ARG=ok", "DISPAT_OUTPUT=" + output.Name()}, &out, &stderr))
	require.Equal(t, "stdout", out.String())
	require.Equal(t, "stderr", stderr.String())
	t.Setenv("ERROR_CODE", "17")
	err = runner.Run(t.Context(), root, "exit 17", nil, nil, nil)
	var code *exec.ExitError
	require.ErrorAs(t, err, &code)
	require.Equal(t, 17, code.ExitCode())
	log := calls()
	require.Equal(t, 1, strings.Count(log, "imagetools"))
	require.Contains(t, log, "--entrypoint bash registry.example:5000/org/image@"+manifestDigest+" -eu -c echo 'hello world'")
	require.Contains(t, log, "--mount type=bind,src="+output.Name())
	require.NotContains(t, log, "host-secret")
	require.ErrorContains(t, runner.Run(t.Context(), root, "", []string{"DISPAT_OUTPUT=/etc/passwd"}, nil, nil), "DISPAT_OUTPUT")
	foreign, err := os.CreateTemp("", "other-output-")
	require.NoError(t, err)
	require.NoError(t, foreign.Close())
	t.Cleanup(func() { require.NoError(t, os.Remove(foreign.Name())) })
	require.ErrorContains(t, runner.Run(t.Context(), root, "", []string{"DISPAT_OUTPUT=" + foreign.Name()}, nil, nil), "DISPAT_OUTPUT")
	nested := filepath.Join(t.TempDir(), "dispat-output-nested")
	require.NoError(t, os.WriteFile(nested, nil, 0o600))
	require.ErrorContains(t, runner.Run(t.Context(), root, "", []string{"DISPAT_OUTPUT=" + nested}, nil, nil), "DISPAT_OUTPUT")
	require.ErrorContains(t, runner.Run(t.Context(), root, "", []string{"BAD NAME=a"}, nil, nil), `name "BAD NAME" cannot reach a container`)
	require.ErrorContains(t, runner.Run(t.Context(), filepath.Dir(root), "", nil, nil, nil), "repository root")
}

func TestBuildxRunner(t *testing.T) {
	root, calls := recordDocker(t)
	b := models.RuntimeBuild{
		Image:   imagePin,
		Context: ".", Dockerfile: "Dockerfile", Target: "export-$DISPAT_PACKAGE",
		Output: models.BuildOutput{Type: "local", Destination: "coverage/out"},
		Args:   map[string]string{"TEST_COMMIT": "$TEST_COMMIT"}, Contexts: map[string]string{"dist": "dist"},
		Secrets: map[string]string{"TOKEN": "TEST_TOKEN"}, Platforms: []string{"linux/amd64", "linux/arm64"},
		CacheFrom: []string{"type=gha,scope=tests"}, CacheTo: []string{"type=gha,scope=tests,mode=max"},
	}
	t.Setenv("TEST_TOKEN", "secret_value")
	t.Setenv("GITHUB_SHA", "revision")
	t.Setenv("GITHUB_ACTIONS", "false")
	r := NewDockerRuntime(root, models.Runtime{Build: &b}, nil, zerolog.Nop())
	run := func() error {
		return r.Run(t.Context(), root, models.BuildCommand, []string{"DISPAT_PACKAGE=test"}, io.Discard, io.Discard)
	}
	require.ErrorContains(t, r.Run(t.Context(), root, "other", nil, nil, nil), "dispat:build")
	require.NoError(t, run())
	log := calls()
	for _, s := range []string{"buildx create --driver docker-container --driver-opt image=registry.example:5000/org/image@" + manifestDigest + " --name " + sharedBuilder, "buildx build --builder " + sharedBuilder, "--target export-test", "--build-arg TEST_COMMIT=revision", "--build-context dist=" + root + "/dist", "--secret id=TOKEN,env=TEST_TOKEN", "--platform linux/amd64,linux/arm64", "--output type=local,dest=" + root + "/coverage/out"} {
		require.Contains(t, log, s)
	}
	require.NotContains(t, log, "secret_value")
	require.NotContains(t, log, "type=gha")
	require.NotContains(t, log, "buildx rm")
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("ERROR_CODE", "9")
	require.Error(t, run())
	require.Contains(t, calls(), "--cache-to type=gha,scope=tests,mode=max")
	require.Equal(t, 1, strings.Count(calls(), "buildx create"))
	require.Equal(t, 2, strings.Count(calls(), "buildx build --builder "+sharedBuilder))
	require.NotContains(t, calls(), "buildx rm")
	isolated := NewDockerRuntime(root, models.Runtime{Build: &b}, nil, zerolog.Nop())
	isolated.IsolateBuilder()
	require.Error(t, isolated.Run(t.Context(), root, models.BuildCommand, []string{"DISPAT_PACKAGE=test"}, io.Discard, io.Discard))
	require.Equal(t, 1, strings.Count(calls(), "buildx rm --force dispat-"))
	require.Equal(t, 3, strings.Count(calls(), "buildx build --builder dispat-"))
	require.Equal(t, 2, strings.Count(calls(), "buildx build --builder dispat-buildkit-"))
	t.Setenv("FAIL_CLEANUP", "1")
	require.ErrorIs(t, isolated.Run(t.Context(), root, models.BuildCommand, []string{"DISPAT_PACKAGE=test"}, io.Discard, io.Discard), ErrProcessGroupUnsettled)
	b.Output.Destination = "../outside"
	require.ErrorContains(t, run(), "repository root")
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(root, "outside")))
	b.Output.Destination = "outside/new"
	require.ErrorContains(t, run(), "repository root")
	b.Output = models.BuildOutput{}
	b.Args["TRY"] = "$NONEXISTENT"
	require.ErrorContains(t, run(), "NONEXISTENT")
	b.Args["1BAD"] = "ignored"
	require.ErrorContains(t, run(), "argument")
	delete(b.Args, "1BAD")
	b.Contexts["a=b"] = "."
	require.ErrorContains(t, run(), "context")
	delete(b.Contexts, "a=b")
	b.Secrets["UNSAFE"] = "A,B"
	require.ErrorContains(t, run(), "secrets")
}

func TestDockerCancellationForcesCleanup(t *testing.T) {
	root, calls := recordDocker(t)
	t.Setenv("BLOCK_TASK", "1")
	runner := NewDockerRuntime(root, models.Runtime{Image: imagePin}, nil, zerolog.Nop())
	require.NoError(t, runner.Validate(t.Context()))
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, runner.Run(ctx, root, "block", nil, nil, nil), context.DeadlineExceeded)
	require.Contains(t, calls(), "rm --force dispat-")
}

func TestDockerMinerLimits(t *testing.T) {
	root, calls := recordDocker(t)
	limits := MinerLimits{CPUPercent: 125, MemoryBytes: 1 << 30, PIDs: 30}
	create := func(image string) *DockerRuntime {
		return NewMinerDockerRuntime(root, models.Runtime{Image: image}, nil, zerolog.Nop(), limits)
	}
	require.Error(t, create(imageTag).Validate(t.Context()))
	if os.Getuid() == 0 {
		require.Error(t, create(imagePin).Validate(t.Context()))
		return
	}
	runner := create(imagePin)
	require.NoError(t, runner.Run(t.Context(), root, "test", nil, nil, nil))
	log := calls()
	for _, s := range []string{"--platform linux/" + runtime.GOARCH, "--network none", "--cap-drop ALL", "--read-only", "--pids-limit 30", "--cpus 1.25", "--memory 1073741824"} {
		require.Contains(t, log, s)
	}
	require.ErrorContains(t, runner.Run(t.Context(), root, "test", []string{"SSH_AUTH_SOCK=/sock"}, nil, nil), "credential-like variable SSH_AUTH_SOCK")
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0700))
	require.ErrorContains(t, create(imagePin).Validate(t.Context()), "Git or SSH")
}

func TestDockerNested(t *testing.T) {
	root := t.TempDir()
	t.Setenv(DockerImageEnv, imagePin)
	create := func(image string) *DockerRuntime {
		return NewDockerRuntime(root, models.Runtime{Image: image}, nil, zerolog.Nop())
	}
	var buf bytes.Buffer
	require.NoError(t, create(imageTag).Run(t.Context(), root, "echo nested", nil, &buf, nil))
	require.Equal(t, "nested\n", buf.String())
	require.ErrorContains(t, create("different").Validate(t.Context()), "nested")
	require.ErrorContains(t, create("").Validate(t.Context()), "needs an image")
	require.NoError(t, create(imagePin).Validate(t.Context()))
}

func TestMinerRuntimeRefusesSourceRootSymlink(t *testing.T) {
	root, _ := recordDocker(t)
	if os.Getuid() == 0 {
		t.Skip("root is refused before scanning")
	}
	private := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(private, ".ssh"), 0700))
	alias := filepath.Join(root, "input")
	require.NoError(t, os.Symlink(private, alias))
	runtime := NewMinerDockerRuntime(alias, models.Runtime{Image: imagePin}, nil, zerolog.Nop(), MinerLimits{CPUPercent: 100, MemoryBytes: 1 << 30, PIDs: 30})
	require.ErrorContains(t, runtime.Validate(t.Context()), "source")
}

func TestBuildxInvalidPathsAndOutputContracts(t *testing.T) {
	root, _ := recordDocker(t)
	b := models.RuntimeBuild{Image: imagePin}
	r := NewDockerRuntime(root, models.Runtime{Build: &b}, nil, zerolog.Nop())
	run := func() error { return r.Run(t.Context(), root, models.BuildCommand, nil, nil, nil) }
	for _, output := range []models.BuildOutput{{Type: "local"}, {Type: "cacheonly", Destination: "coverage"}, {Type: "registry"}} {
		b.Output = output
		require.ErrorContains(t, run(), "output")
	}
	b.Output = models.BuildOutput{}
	b.Context = "../input"
	require.ErrorContains(t, run(), "repository root")
	b.Context = ""
	b.Dockerfile = "../Dockerfile"
	require.ErrorContains(t, run(), "repository root")
	b.Dockerfile = ""
	b.Contexts = map[string]string{"dist": "../outside"}
	require.ErrorContains(t, run(), "repository root")
	b.Contexts = nil
	t.Setenv("DISPAT_TEST_LANE", "integration")
	b.Target = "$DISPAT_TEST_LANE"
	t.Setenv("CREATE_CODE", "5")
	require.NoFileExists(t, os.Getenv("DOCKER_LOG")+".builder."+sharedBuilder)
	require.ErrorContains(t, run(), "cannot create the shared Buildx builder "+sharedBuilder)
	t.Setenv("CREATE_CODE", "0")
	t.Setenv("GITHUB_SHA", "")
	b.Args = map[string]string{"TEST_COMMIT": "$TEST_COMMIT"}
	require.ErrorContains(t, run(), "cannot resolve the commit")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-qm", "fixture", "--allow-empty"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		require.NoError(t, cmd.Run())
	}
	require.NoError(t, run())
}

func TestRuntimeRejectsMalformedInputsBeforeExecution(t *testing.T) {
	root, calls := recordDocker(t)
	t.Setenv("DIGEST", "none")
	prepare := func(root, image string) *DockerRuntime {
		return NewDockerRuntime(root, models.Runtime{Image: image}, nil, zerolog.Nop())
	}
	require.ErrorContains(t, prepare(root, imageTag).Run(t.Context(), root, "true", nil, nil, nil), "digest")
	bad := filepath.Join(root, "invalid,mount")
	require.ErrorContains(t, prepare(bad, imagePin).Run(t.Context(), bad, "true", nil, nil, nil), "mount path")
	require.NotContains(t, calls(), "run --rm")
	require.True(t, safeMinerEnvironment("DISPAT_PACKAGE"))
	require.False(t, safeMinerEnvironment("CLOUD_PRIVATE_KEY"))
	_, err := buildPath(filepath.Join(root, "missing"), filepath.Join(root, "missing"))
	require.Error(t, err)
}

func TestDockerEnvironmentAndCacheNeverReachHostControls(t *testing.T) {
	root, calls := recordDocker(t)
	run := NewDockerRuntime(root, models.Runtime{Image: imagePin}, nil, zerolog.Nop())
	require.NoError(t, run.Run(t.Context(), root, "true", []string{"PROJECT_TOKEN=secret-token", "DOCKER_HOST=untrusted"}, nil, nil))
	require.NotContains(t, calls(), "secret-token")
	require.NotContains(t, calls(), "DOCKER_HOST=untrusted")
	require.Contains(t, calls(), "--env-file")
	t.Setenv("DOCKER_TEST_DUMP_NAME", "VALUE")
	require.NoError(t, run.Run(t.Context(), root, "true", []string{"VALUE=first\nSECOND=second"}, nil, nil))
	require.Contains(t, calls(), "--env VALUE ")
	require.NotContains(t, calls(), "SECOND=second")
	value, err := os.ReadFile(os.Getenv("DOCKER_LOG") + ".value")
	require.NoError(t, err)
	require.Equal(t, "first\nSECOND=second", string(value))
	require.ErrorContains(t, run.Run(t.Context(), root, "true", []string{"DOCKER_HOST=first\nsecond"}, nil, nil), "DOCKER_HOST")
	t.Setenv("GITHUB_ACTIONS", "true")
	for _, entry := range []string{"type=local,dest=../outside", "type=gha,scope=abc,url=https://untrusted.example", "type=registry,ref=server,token=secret", "type=registry,ref=x,insecure=true", "type=unknown"} {
		build := models.RuntimeBuild{Image: imagePin, CacheTo: []string{entry}}
		builder := NewDockerRuntime(root, models.Runtime{Build: &build}, nil, zerolog.Nop())
		err := builder.Run(t.Context(), root, models.BuildCommand, nil, nil, nil)
		require.ErrorContains(t, err, "cache", entry)
	}
	require.NotContains(t, calls(), "buildx create")
}

func TestBuildxCacheWorkspaceAndRegistry(t *testing.T) {
	root, calls := recordDocker(t)
	b := models.RuntimeBuild{
		Image:     imagePin,
		CacheFrom: []string{"type=local,src=cache/in", "type=registry,ref=registry.example:5000/org/image:test"},
		CacheTo:   []string{"type=local,dest=cache/out,mode=max", "type=registry,ref=registry.example:5000/org/image:test,mode=min"},
	}
	r := NewDockerRuntime(root, models.Runtime{Build: &b}, nil, zerolog.Nop())
	require.NoError(t, r.Run(t.Context(), root, models.BuildCommand, nil, nil, nil))
	log := calls()
	for _, arg := range []string{"--cache-from type=local,src=" + root + "/cache/in", "--cache-to type=local,dest=" + root + "/cache/out,mode=max", "--cache-from " + b.CacheFrom[1], "--cache-to " + b.CacheTo[1]} {
		require.Contains(t, log, arg)
	}
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(root, "cache")))
	require.ErrorIs(t, r.Run(t.Context(), root, models.BuildCommand, nil, nil, nil), errInvalidDockerCache)
	for _, entry := range []string{"type=local,src=", "type=gha,token=secret", "type=registry,ref=user:pass@registry.example/image", "type=other,src=cache"} {
		_, err := dockerCache(root, root, "--cache-from", entry)
		require.ErrorIs(t, err, errInvalidDockerCache)
	}
}

func TestDockerEnvironmentFileLifetime(t *testing.T) {
	root, calls := recordDocker(t)
	r := NewDockerRuntime(root, models.Runtime{Image: imagePin}, nil, zerolog.Nop())
	run := func() error {
		return r.Run(t.Context(), root, "true", []string{"PROJECT_TOKEN=secret-token"}, nil, nil)
	}
	t.Setenv("ERROR_CODE", "1")
	require.Error(t, run())
	_, suffix, found := strings.Cut(calls(), "--env-file ")
	require.True(t, found)
	path, _, _ := strings.Cut(suffix, " --env")
	require.NoFileExists(t, path)
	t.Setenv("TMPDIR", filepath.Join(root, "does-not-exist"))
	require.ErrorIs(t, run(), os.ErrNotExist)
	file, err := os.Open(os.DevNull)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	require.ErrorIs(t, writeDockerEnvironmentFile(file, []dockerVariable{{name: "PROJECT_TOKEN", value: "secret-token"}}), os.ErrClosed)
}

func TestBuildxExplicitHostInputsAndOptionalSecrets(t *testing.T) {
	root, calls := recordDocker(t)
	t.Setenv("BUNDLE_VERSION", "dynamic-version")
	t.Setenv("BUNDLE_TOKEN", "sensitive-value")
	t.Setenv("EMPTY_SECRET", "")
	b := models.RuntimeBuild{Image: imagePin, Args: map[string]string{"BUNDLE_VERSION": "$BUNDLE_VERSION"}, Secrets: map[string]string{"token": "BUNDLE_TOKEN", "empty": "EMPTY_SECRET", "omitted": "ABSENT_TEST_SECRET"}}
	runner := NewDockerRuntime(root, models.Runtime{Build: &b}, nil, zerolog.Nop())
	run := func() error { return runner.Run(t.Context(), root, models.BuildCommand, nil, nil, nil) }
	require.NoError(t, run())
	log := calls()
	require.Contains(t, log, "--build-arg BUNDLE_VERSION ")
	require.Contains(t, log, "--secret id=token,env=BUNDLE_TOKEN")
	for _, text := range []string{"sensitive-value", "dynamic-version", "id=empty", "id=omitted"} {
		require.NotContains(t, log, text)
	}
	b.Args["BUNDLE_TOKEN"] = "$BUNDLE_TOKEN"
	require.Error(t, run())
	delete(b.Args, "BUNDLE_TOKEN")
	b.Secrets["overlap"] = "BUNDLE_VERSION"
	require.Error(t, run())
}

func TestBuildxTaskSecretsCannotBecomeLiteralArguments(t *testing.T) {
	root, calls := recordDocker(t)
	b := models.RuntimeBuild{Image: imagePin, Args: map[string]string{"SETTING": "prefix-$PRIVATE_CREDENTIAL"}, Secrets: map[string]string{"auth": "PRIVATE_CREDENTIAL"}}
	r := NewDockerRuntime(root, models.Runtime{Build: &b}, nil, zerolog.Nop())
	err := r.Run(t.Context(), root, models.BuildCommand, []string{"PRIVATE_CREDENTIAL=sensitive-value"}, nil, nil)
	require.Error(t, err)
	require.NotContains(t, calls(), "sensitive-value")
}

func TestResolveMinerManifest(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(filepath.ListSeparator)+os.Getenv("PATH"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(`#!/bin/sh
set -eu
if [ "$4" = "--raw" ]; then echo "$RAW"; else echo "$CONFIG"; fi
`), 0700))
	config := `{"os":"linux","architecture":"` + runtime.GOARCH + `"}`
	digest := "sha256:" + strings.Repeat("a", 64)
	native := `{"digest":"` + digest + `","platform":` + config + `}`
	foreign := `{"digest":"` + manifestDigest + `","platform":{"os":"unknown","architecture":"unknown"}}`
	index := func(entries ...string) string {
		return `{"schemaVersion":2,"manifests":[` + strings.Join(entries, ",") + `]}`
	}
	resolve := func(raw string) (string, error) {
		t.Setenv("RAW", raw)
		return ResolveMinerManifest(t.Context(), imagePin)
	}
	selected, err := resolve(index(foreign, native))
	require.NoError(t, err)
	require.Equal(t, "registry.example:5000/org/image@"+digest, selected)
	for _, raw := range []string{"malformed", "{}", index(foreign), index(native, native), index(strings.Replace(native, digest, "invalid", 1))} {
		_, err = resolve(raw)
		require.ErrorContains(t, err, manifestPlatformError)
	}
	single := `{"schemaVersion":2,"config":{"digest":"` + digest + `"}}`
	t.Setenv("CONFIG", config)
	selected, err = resolve(single)
	require.NoError(t, err)
	require.Equal(t, dockerPullReference(imagePin), selected)
	for _, raw := range []string{"malformed", `{"os":"windows","architecture":"amd64"}`} {
		t.Setenv("CONFIG", raw)
		_, err = resolve(single)
		require.ErrorContains(t, err, manifestPlatformError)
	}
	_, err = ResolveMinerManifest(t.Context(), imageTag)
	require.Error(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = ResolveMinerManifest(ctx, imagePin)
	require.ErrorIs(t, err, context.Canceled)
	var output manifestOutput
	_, err = output.Write(make([]byte, manifestInspectLimit+1))
	require.Error(t, err)
	require.Empty(t, output)
}

func TestDockerEnvironmentChannels(t *testing.T) {
	runtime := NewDockerRuntime(t.TempDir(), models.Runtime{Image: imagePin}, nil, zerolog.Nop())
	longValue := strings.Repeat("x", dockerEnvFileValueBytes)
	largestValue := strings.Repeat("y", dockerEnvEntryBytes-len("LARGEST=")-dockerEnvTerminatorBytes)
	env, err := runtime.environment([]string{
		"PLAIN= lead 'quote' \"double\" $HOME #hash = tail  ",
		"EMPTY=",
		"NOTES=second\nfirst",
		"OUTPUT_LINE=value\r",
		"LONG=" + longValue,
		"LONGER=" + longValue + "z",
		"LARGEST=" + largestValue,
		"DOCKER_HOST=tcp://single-line",
		"REPEATED=first\nsecond",
		"REPEATED=last",
		DockerImageEnv + "=" + imagePin,
		dockerOutputEnv + "=/tmp/dispat-output-1",
	})
	require.NoError(t, err)
	require.Equal(t, []dockerVariable{
		{name: "PLAIN", value: " lead 'quote' \"double\" $HOME #hash = tail  "},
		{name: "EMPTY"},
		{name: "LONG", value: longValue},
		{name: "DOCKER_HOST", value: "tcp://single-line"},
		{name: "REPEATED", value: "last"},
		{name: dockerOutputEnv, value: "/tmp/dispat-output-1"},
	}, env.file)
	require.Equal(t, []string{"NOTES", "OUTPUT_LINE", "LONGER", "LARGEST"}, env.names)
	require.Equal(t, []string{"NOTES=second\nfirst", "OUTPUT_LINE=value\r", "LONGER=" + longValue + "z", "LARGEST=" + largestValue}, env.client)
	require.Equal(t, "/tmp/dispat-output-1", env.output)
	var file bytes.Buffer
	require.NoError(t, writeDockerEnvironmentFile(&file, env.file[:2]))
	require.Equal(t, "PLAIN= lead 'quote' \"double\" $HOME #hash = tail  \nEMPTY=\n", file.String())

	for pair, message := range map[string]string{
		"NO_SEPARATOR":                    "NO_SEPARATOR",
		"BAD NAME=x":                      `"BAD NAME" cannot reach a container`,
		"#NAME=x":                         `"#NAME" cannot reach a container`,
		"TAB\tNAME=x":                     "cannot reach a container",
		"NUL=a\x00b":                      "NUL contains a NUL",
		"LATIN=caf\xe9":                   "LATIN is not valid UTF-8",
		"LARGEST=" + largestValue + "y":   "LARGEST needs 131073 bytes",
		"DOCKER_CONFIG=a\nb":              "reads DOCKER_CONFIG",
		"https_proxy=a\nb":                "reads https_proxy",
		"PATH=" + longValue + "z":         "reads PATH",
		"GODEBUG=a\rb":                    "reads GODEBUG",
		"SSH_AUTH_SOCK=a\nb":              "reads SSH_AUTH_SOCK",
		"SSL_CERT_FILE=a\nb":              "reads SSL_CERT_FILE",
		"GOMAXPROCS=" + longValue + "z":   "reads GOMAXPROCS",
		"DOCKER_CLI_HOOKS=a\nb":           "reads DOCKER_CLI_HOOKS",
		"LD_PRELOAD=a\nb":                 "reads LD_PRELOAD",
		"ld_library_path=a\nb":            "reads ld_library_path",
		"DYLD_INSERT_LIBRARIES=a\nb":      "reads DYLD_INSERT_LIBRARIES",
		"REQUEST_METHOD=a\nb":             "reads REQUEST_METHOD",
		"KUBECONFIG=a\nb":                 "reads KUBECONFIG",
		"OTEL_EXPORTER_OTLP_HEADERS=a\nb": "reads OTEL_EXPORTER_OTLP_HEADERS",
		"CONTAINER_HOST=a\nb":             "reads CONTAINER_HOST",
		"AWS_PROFILE=a\nb":                "reads AWS_PROFILE",
		"GIT_SSH_COMMAND=a\nb":            "reads GIT_SSH_COMMAND",
		"LC_MESSAGES=a\nb":                "reads LC_MESSAGES",
		"XDG_CONFIG_HOME=a\nb":            "reads XDG_CONFIG_HOME",
	} {
		_, err := runtime.environment([]string{pair})
		require.ErrorContains(t, err, message)
	}
	require.True(t, isDockerClientVariable("GOOGLE_PROJECT"))
	require.False(t, isDockerClientVariable("CERT_CHAIN"))
	require.False(t, isDockerClientVariable("RELEASE_NOTES"))
	carried, err := runtime.environment([]string{"my-var=a\nb", "1NAME=x", "naïve=y"})
	require.NoError(t, err)
	require.Equal(t, []string{"my-var"}, carried.names)
	require.Equal(t, []dockerVariable{{name: "1NAME", value: "x"}, {name: "naïve", value: "y"}}, carried.file)
	require.False(t, isDockerClientVariable("DISPAT_FEATURES"))
	miner := NewMinerDockerRuntime(t.TempDir(), models.Runtime{Image: imagePin}, nil, zerolog.Nop(), MinerLimits{CPUPercent: 100, MemoryBytes: 1, PIDs: 1})
	_, err = miner.environment([]string{"CLOUD_PRIVATE_KEY=a"})
	require.ErrorContains(t, err, "credential-like variable CLOUD_PRIVATE_KEY")
}

func TestSharedBuilderIsCreatedOnceAndToleratesAnotherCreator(t *testing.T) {
	root, calls := recordDocker(t)
	build := models.RuntimeBuild{Image: imagePin}
	runtime := NewDockerRuntime(root, models.Runtime{Build: &build}, nil, zerolog.Nop())
	require.NoError(t, runtime.Validate(t.Context()))
	t.Setenv("CREATE_DELAY", "0.3")
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- runtime.Run(t.Context(), root, models.BuildCommand, nil, io.Discard, io.Discard) }()
	}
	require.NoError(t, <-results)
	require.NoError(t, <-results)
	require.Equal(t, 1, strings.Count(calls(), "buildx create"))
	require.Equal(t, 2, strings.Count(calls(), "buildx build --builder "+sharedBuilder))
	require.NoError(t, os.Remove(os.Getenv("DOCKER_LOG")+".builder."+sharedBuilder))
	t.Setenv("CREATE_RACE", "1")
	require.NoError(t, runtime.Run(t.Context(), root, models.BuildCommand, nil, io.Discard, io.Discard))
	require.Equal(t, 2, strings.Count(calls(), "buildx create"))
	require.Equal(t, "dispat-buildkit--37a8eec1", dockerBuilderName("image:tag", "default"))
	require.NotEqual(t, sharedBuilder, dockerBuilderName(imagePin, "ssh://other-daemon"))
}

func TestDockerImageRuntimeRefusesAWindowsHostBeforeDocker(t *testing.T) {
	root, calls := recordDocker(t)
	original := dockerHostOS
	dockerHostOS = windowsHostOS
	t.Cleanup(func() { dockerHostOS = original })
	runner := NewDockerRuntime(root, models.Runtime{Image: imagePin}, nil, zerolog.Nop())
	require.ErrorContains(t, runner.Run(t.Context(), root, "true", nil, nil, nil), "run dispat in WSL")
	require.NotContains(t, calls(), "run --rm")
}

func TestDockerClientCarryingTaskValuesGetsOnlyItsOwnEnvironment(t *testing.T) {
	root, calls := recordDocker(t)
	t.Setenv("AWS_SECRET_ACCESS_KEY", "host-secret")
	t.Setenv("SSL_CERT_FILE", "/etc/certs/bundle.pem")
	t.Setenv("HTTPS_PROXY", "http://proxy.example:3128")
	t.Setenv("DOCKER_CONFIG", "/home/user/.docker")
	t.Setenv("DOCKER_TEST_DUMP_ENV", "1")
	t.Setenv("DOCKER_TEST_REQUIRE_CONTAINER_HOST", "1")
	t.Setenv("CONTAINER_HOST", "ssh://podman.example")
	t.Setenv("CONTAINERS_CONF", "/etc/containers.conf")
	t.Setenv("KRB5CCNAME", "FILE:/tmp/krb5cc")
	t.Setenv("NIX_SSL_CERT_FILE", "/nix/certs.pem")
	t.Setenv("MISSING_IMAGE", "1")
	runner := NewDockerRuntime(root, models.Runtime{Image: imagePin}, nil, zerolog.Nop())
	pem := "-----BEGIN KEY-----\nsecret\n-----END KEY-----"
	require.NoError(t, runner.Run(t.Context(), root, "true", []string{"VALUE=" + pem, "CERT_CHAIN=first\nsecond", "PLAIN=single"}, nil, nil))
	dumped, err := os.ReadFile(os.Getenv("DOCKER_LOG") + ".env")
	require.NoError(t, err)
	client := string(dumped)
	for _, present := range []string{"VALUE=" + pem, "CERT_CHAIN=first\nsecond", "CONTAINER_HOST=ssh://podman.example", "CONTAINERS_CONF=/etc/containers.conf", "KRB5CCNAME=FILE:/tmp/krb5cc", "NIX_SSL_CERT_FILE=/nix/certs.pem", "SSL_CERT_FILE=/etc/certs/bundle.pem", "HTTPS_PROXY=http://proxy.example:3128", "DOCKER_CONFIG=/home/user/.docker", "DOCKER_CLI_HOOKS=false", "PATH="} {
		require.Contains(t, client, present)
	}
	for _, absent := range []string{"host-secret", "AWS_SECRET_ACCESS_KEY", "PLAIN=", "MISSING_IMAGE"} {
		require.NotContains(t, client, absent)
	}
	log := calls()
	reference := dockerPullReference(imagePin)
	require.Contains(t, log, "image inspect --format {{.Id}} "+reference+"\npull --quiet "+reference+"\nrun --rm")
	require.Contains(t, log, "--pull never")
	seen, err := os.ReadFile(os.Getenv("DOCKER_LOG") + ".seen")
	require.NoError(t, err)
	require.Contains(t, string(seen), "image inspect VALUE=\npull --quiet VALUE=\nrun --rm VALUE=set")
	t.Setenv("PULL_FAILS", "1")
	require.ErrorContains(t, runner.Run(t.Context(), root, "true", []string{"VALUE=" + pem}, nil, nil), "cannot pull Docker image "+reference)
	before := strings.Count(calls(), "image inspect")
	require.NoError(t, runner.Run(t.Context(), root, "true", []string{"PLAIN=single"}, nil, nil))
	require.Equal(t, before, strings.Count(calls(), "image inspect"), "single-line values keep the inherited client")
}

func TestDockerNamesTheMacOSArgumentLimit(t *testing.T) {
	root, calls := recordDocker(t)
	original := dockerHostOS
	t.Cleanup(func() { dockerHostOS = original })
	runner := NewDockerRuntime(root, models.Runtime{Image: imagePin}, nil, zerolog.Nop())
	var values []string
	for i := range 9 {
		values = append(values, fmt.Sprintf("NOTES_%d=%s", i, strings.Repeat("n", 120*1024)))
	}
	values = append(values, "BIGGEST="+strings.Repeat("b", 125*1024))
	dockerHostOS = darwinHostOS
	err := runner.Run(t.Context(), root, "true", values, nil, nil)
	require.ErrorContains(t, err, "more than the 1048576 bytes macOS accepts for one process; the largest task variable is BIGGEST with 128000 bytes")
	require.NotContains(t, calls(), "run --rm")
	require.NoError(t, runner.Run(t.Context(), root, "true", values[:7], nil, nil))
	dockerHostOS = "linux"
	require.NoError(t, runner.Run(t.Context(), root, "true", values, nil, nil))
}

func TestSharedBuilderIsVerifiedAndNeverRemoved(t *testing.T) {
	root, calls := recordDocker(t)
	build := models.RuntimeBuild{Image: imagePin}
	runtime := NewDockerRuntime(root, models.Runtime{Build: &build}, nil, zerolog.Nop())
	run := func() error { return runtime.Run(t.Context(), root, models.BuildCommand, nil, io.Discard, io.Discard) }
	marker := func(name string) string { return os.Getenv("DOCKER_LOG") + ".builder." + name }
	foreign := "Driver: docker-container\nDriver Options: image=\"moby/buildkit@sha256:" + strings.Repeat("f", 64) + "\"\n"
	require.NoError(t, os.WriteFile(marker(sharedBuilder), []byte(foreign), 0o600))
	require.NoError(t, run())
	second := sharedBuilder + "-2"
	require.Contains(t, calls(), "buildx build --builder "+second+" ")
	require.FileExists(t, marker(sharedBuilder), "a builder that is not the pinned one is left in place")
	require.NoError(t, run())
	require.Equal(t, 1, strings.Count(calls(), "buildx create"), "a verified builder is reused")
	require.Contains(t, calls(), "buildx inspect --bootstrap "+second)
	t.Setenv("BROKEN_BUILDER", second)
	require.NoError(t, run())
	require.Contains(t, calls(), "buildx build --builder "+sharedBuilder+"-3 ")
	require.NotContains(t, calls(), "buildx rm", "a builder that does not start may be in use and is never removed")
	t.Setenv("CREATE_CODE", "5")
	require.NoError(t, os.WriteFile(marker(sharedBuilder+"-4"), []byte(foreign), 0o600))
	require.NoError(t, os.Remove(marker(sharedBuilder+"-3")))
	require.ErrorContains(t, run(), "cannot create the shared Buildx builder "+sharedBuilder+"-3")
	require.NoError(t, os.WriteFile(marker(sharedBuilder+"-3"), []byte(foreign), 0o600))
	require.ErrorContains(t, run(), "no usable Buildx builder among "+sharedBuilder+" and its 4 numbered alternatives")
	t.Setenv("CREATE_CODE", "0")
	t.Setenv("DOCKER_HOST", "ssh://other-daemon")
	require.NoError(t, run())
	require.Contains(t, calls(), "buildx build --builder "+dockerBuilderName(imagePin, "ssh://other-daemon"))
	require.False(t, isPinnedBuilder("Driver: docker\nDriver Options: image=\"x@"+manifestDigest+"\"", imagePin))
	require.False(t, isPinnedBuilder("Driver: docker-container", "moby/buildkit:tag"))
	require.True(t, isPinnedBuilder("Name: b\nDriver: docker-container\n", imagePin), "a Buildx that prints no driver options is trusted by name")
	require.False(t, isPinnedBuilder(foreign, imagePin))
}
