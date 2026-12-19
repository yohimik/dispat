package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func runtimeDockerFixture(t *testing.T) (*harness.Repo, []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX Docker fixture")
	}
	r := harness.New(t)
	r.WorkFrom()
	r.SeedPackage("packages", "api")
	r.SeedPackage("packages", "app")
	r.WriteFile("bin/docker", `#!/bin/sh
set -eu
CALLS=${CALLS:-$(cd "$(dirname "$0")/.." && pwd)/calls}
printf '%s\n' "$*" >> "$CALLS"
case "$1" in
 version) exit "${DAEMON_EXIT:-0}" ;;
 run)
   ENV_DUMP=${DOCKER_TEST_ENV_DUMP:-}
   if [ -n "$ENV_DUMP" ]; then
     mkdir -p "$ENV_DUMP"
     if [ -r "/proc/$$/environ" ]; then tr '\000' '\n' < "/proc/$$/environ"; else env; fi > "$ENV_DUMP/.client-environment"
     for arg in "$@"; do
       case "${previous:-}" in
        --env-file) cat "$arg" >> "$ENV_DUMP/env-file" ;;
        --env) case "$arg" in *=*) ;; *) awk -v name="$arg" 'BEGIN { printf "%s", ENVIRON[name] }' > "$ENV_DUMP/$arg" ;; esac ;;
       esac
       previous=$arg
     done
   fi
   case "$*" in
    *write-report)
     while [ "$1" != --workdir ]; do shift; done
     cd "$2"
     mkdir -p ../../coverage
     printf 'from verified miner' > ../../coverage/api.out
     ;;
   esac
   echo "container ran"; exit "${TASK_EXIT:-0}" ;;
 buildx)
   case "$2" in
    imagetools)
      if [ "$4" = --raw ]; then echo "$MANIFEST_INDEX"; else echo "$DIGEST"; fi
      ;;
    inspect) test -e "$CALLS.builder" && { [ "$3" = --bootstrap ] || cat "$CALLS.builder"; } ;;
    create) [ -z "${CREATE_EXIT:-}" ] || exit "$CREATE_EXIT"; printf 'Driver: docker-container\nDriver Options: %s\n' "$6" > "$CALLS.builder" ;;
    rm) rm -f "$CALLS.builder" ;;
    build) exit 0 ;;
    *) exit 83 ;;
   esac
   ;;
 image|pull) exit 0 ;;
 context) echo default ;;
 *) exit 81 ;;
esac
`)
	require.NoError(t, os.Chmod(r.Path("bin/docker"), 0o755))
	return r, []string{
		"PATH=" + r.Path("bin") + string(filepath.ListSeparator) + os.Getenv("PATH"),
		"CALLS=" + r.Path("calls"),
		"DIGEST=sha256:" + strings.Repeat("a", 64),
		"DOCKER_HOST=",
		"MANIFEST_INDEX=" + fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"digest":"sha256:%s","platform":{"os":"linux","architecture":"%s"}}]}`, strings.Repeat("b", 64), runtime.GOARCH),
	}
}

// defaultContextBuilderSuffix is the first 8 hexadecimal characters of the
// SHA-256 of "default", the context the fake docker reports.
const defaultContextBuilderSuffix = "-37a8eec1"

func readDockerCalls(t *testing.T, r *harness.Repo) string {
	t.Helper()
	data, err := os.ReadFile(r.Path("calls"))
	require.NoError(t, err)
	return string(data)
}

func TestRunDockerRuntimeOverridesAndPlacement(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	const project = `{
  "runtime":{"type":"docker","image":"node:24"},
  "scripts":{"verify":"echo ran-on-host > host"},
  "spaces":{"libs":{"path":"packages"}}
 }`
	r.WriteConfig(project)
	r.WriteFile("packages/app/dispat.yaml", "runtime: {type: os}\n")
	r.Commit("feat(api,app): introduce packages")
	result := r.CommandEnv(env, "run", "verify", "--since", "all")
	require.Equal(t, 0, result.Code, result.Stderr)
	calls := readDockerCalls(t, r)
	require.Contains(t, calls, "--workdir "+r.Path("packages/api"))
	require.Contains(t, calls, "node@sha256:"+strings.Repeat("a", 64))
	require.NotContains(t, calls, "--workdir "+r.Path("packages/app"))
	require.NoFileExists(t, r.Path("packages/api/host"))
	require.FileExists(t, r.Path("packages/app/host"))
	local := r.CommandEnv(env, "run", "verify", "--since", "all", "--runtime", "os")
	require.Equal(t, 0, local.Code, local.Stderr)
	require.FileExists(t, r.Path("packages/api/host"))
	require.Equal(t, calls, readDockerCalls(t, r))
	forced := r.CommandEnv(env, "run", "verify", "--since", "all", "--package", "api", "--runtime", "docker")
	require.Equal(t, 0, forced.Code, forced.Stderr)
	require.Equal(t, 2, strings.Count(readDockerCalls(t, r), "--workdir "+r.Path("packages/api")))
	require.Equal(t, 2, r.CommandEnv(env, "run", "verify", "--runtime", "unknown").Code)
	require.Equal(t, 2, r.CommandEnv(env, "release", "--runtime", "docker").Code)
	original, err := os.ReadFile(r.Path("dispat.json"))
	require.NoError(t, err)
	require.Equal(t, project, string(original))
}

func TestExecDockerRuntimeSubjectAndOverrides(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	digest := "sha256:" + strings.Repeat("b", 64)
	r.WriteConfig(fmt.Sprintf(`{
  "runtime":{"type":"os"},
  "scripts":{"verify":"echo ran-on-host"},
  "spaces":{"libs":{"path":"packages"}},
  "packages":{"api":{"runtime":{"image":"my-app:3@%s"}}}
 }`, digest))
	args := []string{"exec", "verify", "--for", "pkg:api", "--script-from", "root", "--in", "pkg:app"}
	task := r.CommandEnv(env, args...)
	require.Equal(t, 0, task.Code, task.Stderr)
	require.Contains(t, task.Stdout, "container ran")
	calls := readDockerCalls(t, r)
	require.Contains(t, calls, "--workdir "+r.Path("packages/app"))
	require.Contains(t, calls, "my-app@"+digest)
	require.NotContains(t, calls, "imagetools")
	host := r.CommandEnv(env, append(args, "--runtime", "os")...)
	require.Equal(t, 0, host.Code, host.Stderr)
	require.Equal(t, "ran-on-host", strings.TrimSpace(host.Stdout))
	require.Contains(t, host.Stderr, "OS execution depends on the host")
	t.Run("legacy script output remains machine readable", func(t *testing.T) {
		legacy := harness.New(t)
		legacy.WriteConfig(`{"spaces":{"lib":{"path":"pkg"}},"scripts":{"value":"printf readable"},"execution":{"timeouts":{"task":30}}}`)
		output := legacy.Command("exec", "value", "--log-format", "json")
		require.Equal(t, 0, output.Code, output.Stderr)
		require.Equal(t, "readable", output.Stdout)
		require.Contains(t, output.Stderr, "No runtime configured")
		require.Contains(t, output.Stderr, "Unitless execution limits")
	})
	require.Equal(t, calls, readDockerCalls(t, r))
	failed := r.CommandEnv(append(env, "TASK_EXIT=17"), append(args, "--runtime", "docker")...)
	require.Equal(t, 17, failed.Code, failed.Stderr)
	noDocker := r.CommandEnv(append(env, "DAEMON_EXIT=9"), args...)
	require.Equal(t, 1, noDocker.Code)
	require.Contains(t, noDocker.Stdout+noDocker.Stderr, "Docker is unavailable")
}

func TestExecDockerRuntimeRejectsInvalidConfiguration(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	for _, setting := range []string{
		`{"type":"os","image":"node"}`,
		`{"type":"os","build":{"image":"node"}}`,
		`{"type":"docker"}`,
		`{"type":"docker","image":"node","build":{"image":"buildkit"}}`,
		`{"type":"docker","image":"node@sha256:bad"}`,
		`{"type":"unknown"}`,
		`{"type":"docker","image":"node","sha":"bad"}`,
		`{"type":"docker","build":{"image":"buildkit","output":{"type":"local"}}}`,
		`{"type":"docker","image":"-registry:5000/node:24"}`,
		`{"type":"docker","build":{"image":"-registry:5000/moby/buildkit"}}`,
	} {
		r.WriteConfig(`{"runtime":` + setting + `,"scripts":{"verify":"touch forbidden"}}`)
		result := r.CommandEnv(env, "exec", "verify")
		require.NotZero(t, result.Code, setting)
		require.Contains(t, result.Stderr, "runtime")
		require.NoFileExists(t, r.Path("forbidden"))
		require.NoFileExists(t, r.Path("calls"))
	}
}

func TestExecDockerNestedRuntimeAndBuildx(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	r.WriteConfig(`{
  "runtime":{"image":"node:24"},
  "spaces":{"libs":{"path":"packages"}},
  "runtimes":{"scripts":{
   "different":{"image":"node:25"},
   "compile":{"build":{
    "image":"moby/buildkit:stable",
    "dockerfile":"Dockerfile.test",
    "context":".",
    "target":"output",
    "output":{"type":"local","destination":"artifacts"}
   }}
  }},
  "scripts":{
   "same":"echo reused-runtime",
   "different":"echo should-not-run",
   "compile":"dispat:build"
  }
 }`)
	r.WriteFile("Dockerfile.test", "FROM scratch AS output\n")
	active := append(env, "DISPAT_INTERNAL_RUNTIME_IMAGE=node:24@sha256:"+strings.Repeat("a", 64))
	same := r.CommandEnv(active, "exec", "same")
	require.Equal(t, 0, same.Code, same.Stderr)
	require.Contains(t, same.Stdout, "reused-runtime")
	mismatch := r.CommandEnv(active, "exec", "different")
	require.NotZero(t, mismatch.Code)
	require.NotContains(t, mismatch.Stdout, "should-not-run")
	blocked := r.CommandEnv(active, "exec", "same", "--runtime", "os")
	require.NotZero(t, blocked.Code)
	require.NoFileExists(t, r.Path("calls"))
	r.WriteFile("bin/dispat:build", "#!/bin/sh\ntouch unexpected-host-build\n")
	require.NoError(t, os.Chmod(r.Path("bin/dispat:build"), 0o755))
	hostBuild := r.CommandEnv(env, "exec", "compile", "--runtime", "os")
	require.NotZero(t, hostBuild.Code)
	require.NotZero(t, r.CommandEnv(env, "exec", "compile", "--runtime", "os", "--", "--target").Code)
	require.NoFileExists(t, r.Path("unexpected-host-build"))
	require.Contains(t, hostBuild.Stderr+hostBuild.Stdout, "dispat:build")
	for range 2 {
		compile := r.CommandEnv(env, "exec", "compile")
		require.Equal(t, 0, compile.Code, compile.Stderr)
	}
	calls := readDockerCalls(t, r)
	builder := "dispat-buildkit-" + strings.Repeat("a", 12) + defaultContextBuilderSuffix
	require.Equal(t, 1, strings.Count(calls, "buildx create --driver docker-container --driver-opt image=moby/buildkit@sha256:"+strings.Repeat("a", 64)+" --name "+builder))
	require.Equal(t, 2, strings.Count(calls, "buildx build --builder "+builder))
	require.Contains(t, calls, "--target output --output type=local,dest="+r.Path("artifacts"))
	require.NotContains(t, calls, "buildx rm")
	require.NotContains(t, calls, "docker.sock")
}

func TestRunDockerSignedSweepPinsOnceBeforeDispatch(t *testing.T) {
	fixture, env := runtimeDockerFixture(t)
	rig := newExecutionSweepRig(t, "exit 73", executionSweepPinnedToWorkers, func(cfg *models.File) {
		cfg.Execution.Workers = cfg.Execution.Workers[:1]
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 15, Task: 45}
		cfg.Runtime = &models.Runtime{Type: models.RuntimeOS}
		cfg.Runtimes = &models.Runtimes{Scripts: map[string]models.Runtime{"tests": {Type: models.RuntimeDocker, Image: "node:24"}}}
	})
	peerEnv := append(executionNodeHomeEnv(t, t.TempDir()), env...)
	peerEnv = append(peerEnv, "CALLS="+fixture.Path("peer-calls"), "DIGEST=sha256:"+strings.Repeat("b", 64))
	peer := rig.startWorker(executionWorkerConfig(rig.mailbox), 90, peerEnv...)
	defer func() {
		stopped := peer.stop(t)
		if t.Failed() {
			t.Log(stopped.Stdout, stopped.Stderr)
		}
	}()
	res := rig.sweep(append(executionNodeHomeEnv(t, t.TempDir()), env...), "--runtime", "docker")
	require.Equal(t, 0, res.Code, "%s\n%s", res.Stdout, res.Stderr)
	first := readDockerCalls(t, fixture)
	require.Equal(t, 1, strings.Count(first, "imagetools inspect"))
	require.NotContains(t, first, "--workdir")
	data, err := os.ReadFile(fixture.Path("peer-calls"))
	require.NoError(t, err)
	require.NotContains(t, string(data), "imagetools")
	require.Equal(t, len(executionSweepPackages), strings.Count(string(data), "node@sha256:"+strings.Repeat("a", 64)))
}

func TestRunDockerSignedReleaseKeepsHooksAndBuildxDistinct(t *testing.T) {
	fixture, env := runtimeDockerFixture(t)
	rig := newExecutionRig(t, executionSweepPinnedToWorkers, func(cfg *models.File) {
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 30, Task: 45}
		cfg.Runtime = &models.Runtime{Type: models.RuntimeOS}
		cfg.Runtimes = &models.Runtimes{Stages: map[string]models.Runtime{
			"beforeBuild": {Type: models.RuntimeDocker, Image: "node:24"},
			"build":       {Type: models.RuntimeDocker, Build: &models.RuntimeBuild{Image: "moby/buildkit:stable", Target: "check", Context: ".", Args: map[string]string{"SCOPE": "core"}}},
			"postBuild":   {Type: models.RuntimeDocker, Image: "node:24"},
		}}
		cfg.Scripts["setup"] = models.Script{"exit 71"}
		cfg.Scripts["build"] = models.Script{models.BuildCommand}
		cfg.Scripts["finish"] = models.Script{"exit 72"}
		cfg.Spaces["libs"].Flow.BeforeBuild = []string{"setup"}
		cfg.Spaces["libs"].Flow.PostBuild = []string{"finish"}
	})
	peerEnv := append(executionNodeHomeEnv(t, t.TempDir()), env...)
	peerEnv = append(peerEnv, "CALLS="+fixture.Path("peer-calls"), "DIGEST=sha256:"+strings.Repeat("b", 64))
	peer := rig.startWorker(executionWorkerConfig(rig.mailbox), 90, peerEnv...)
	defer func() {
		stopped := peer.stop(t)
		if t.Failed() {
			t.Log(stopped.Stdout, stopped.Stderr)
		}
	}()
	res := rig.release(env...)
	require.Equal(t, 0, res.Code, "%s\n%s", res.Stdout, res.Stderr)
	first := readDockerCalls(t, fixture)
	require.Equal(t, 2, strings.Count(first, "imagetools inspect"))
	require.NotContains(t, first, "--workdir")
	data, err := os.ReadFile(fixture.Path("peer-calls"))
	require.NoError(t, err)
	require.NotContains(t, string(data), "imagetools")
	require.Equal(t, 2, strings.Count(string(data), "node@sha256:"+strings.Repeat("a", 64)))
	require.Contains(t, string(data), "image=moby/buildkit@sha256:"+strings.Repeat("a", 64))
	require.Contains(t, string(data), "--target check --build-arg SCOPE=core")
	require.Contains(t, string(data), "buildx rm --force dispat-")
	require.NotContains(t, string(data), "dispat-buildkit-")
}

func TestStatusRuntimePreviewIsReadOnly(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	const project = `{
  "runtime":{"image":"node:24"},
  "runtimes":{"scripts":{"lint":{"type":"os"},"verify":{"type":"os"}},"stages":{"build":{"build":{
    "image":"moby/buildkit:stable@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
    "args":{"SECRET":"private-value"},"secrets":{"id":"WALLET_ENV"}
  }}}},
  "spaces":{"libs":{"path":"packages"}},
  "scripts":{"verify":"touch forbidden"}
 }`
	r.WriteConfig(project)
	r.Commit("feat(api,app): introduce packages")
	result := r.CommandEnv(env, "status", "--package", "api", "--log-format", "json")
	require.Equal(t, 0, result.Code, result.Stderr)
	output := result.Stdout + result.Stderr
	var previews []string
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "configured runtime") {
			previews = append(previews, line)
		}
	}
	require.Len(t, previews, 3, output)
	for _, line := range previews {
		require.Contains(t, line, `"package":"api"`)
	}
	require.Contains(t, previews[0], `"image":"node:24"`)
	require.Contains(t, previews[0], `"pinned":false`)
	require.Contains(t, previews[1], `"stage":"build"`)
	require.Contains(t, previews[1], `"buildx":true`)
	require.Contains(t, previews[1], `"pinned":true`)
	require.Contains(t, previews[2], `"scripts":["lint","verify"]`)
	require.Contains(t, previews[2], `"runtime":"os"`)
	require.NotContains(t, output, "private-value")
	require.NotContains(t, output, "WALLET_ENV")
	require.NoFileExists(t, r.Path("calls"))
	require.NoFileExists(t, r.Path("forbidden"))
	require.Empty(t, r.Git("status", "--porcelain"))
}

// readContainerEnvironment rebuilds what the fake docker received for the
// container: the env-file's NAME=value lines and every name-only --env value.
func readContainerEnvironment(t *testing.T, dump string) map[string]string {
	t.Helper()
	values := map[string]string{}
	entries, err := os.ReadDir(dump)
	require.NoError(t, err)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dump, entry.Name()))
		require.NoError(t, err)
		if entry.Name() != "env-file" {
			values[entry.Name()] = string(data)
			continue
		}
		for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			name, value, _ := strings.Cut(line, "=")
			values[name] = value
		}
	}
	return values
}

func TestRunDockerCarriesMultilineReleaseNotesExactly(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	const oddValue = " lead=a 'quoted' \"double\" #hash \\ tab\tcarriage\rline\nlast  "
	r.WriteConfig(fmt.Sprintf(`{
  "runtime":{"type":"docker","image":"node:24@sha256:%s"},
  "scripts":{"verify":"true"},
  "env":{"ODD_VALUE":%q,"PLAIN_VALUE":"single line =","my-var":"dashed\nname"},
  "spaces":{"libs":{"path":"packages"}}
 }`, strings.Repeat("a", 64), oddValue))
	r.Commit("feat(api): add the first feature")
	r.WriteFile("packages/api/second.txt", "second\n")
	r.Commit("feat(api): add the second feature")
	r.WriteFile("packages/api/fix.txt", "fix\n")
	r.Commit("fix(api): repair the first feature")
	dump := filepath.Join(t.TempDir(), "dump")
	result := r.CommandEnv(append(env, "DOCKER_TEST_ENV_DUMP="+dump, "AWS_SECRET_ACCESS_KEY=host-secret", "DOCKER_CONFIG="+r.Path("docker-config")), "run", "verify", "--since", "all", "--package", "api")
	require.Equal(t, 0, result.Code, result.Stdout+result.Stderr)
	container := readContainerEnvironment(t, dump)
	client := readFileText(t, filepath.Join(dump, ".client-environment"))
	if runtime.GOOS == "linux" {
		// The shell of the fake drops a name it cannot hold, so the client's
		// environment as exec delivered it is the evidence.
		require.Contains(t, client, "my-var=dashed\nname")
	}
	require.Contains(t, readDockerCalls(t, r), "--env my-var ")
	require.NotContains(t, client, "host-secret", "the client carrying task values gets no other host variable")
	require.Contains(t, client, "DOCKER_CONFIG="+r.Path("docker-config"))
	require.Contains(t, client, "DOCKER_CLI_HOOKS=false")
	require.Equal(t, "add the second feature\nadd the first feature", container["DISPAT_FEATURES"])
	require.Equal(t, "repair the first feature", container["DISPAT_FIXES"])
	require.Equal(t, oddValue, container["ODD_VALUE"])
	require.Equal(t, "single line =", container["PLAIN_VALUE"])
	calls := readDockerCalls(t, r)
	require.Contains(t, calls, "--env DISPAT_FEATURES ")
	require.Contains(t, calls, "image inspect --format {{.Id}} node@sha256:")
	require.Contains(t, calls, "--pull never")
	require.NotContains(t, calls, "add the second feature")
	require.NotContains(t, calls, "single line")

	r.WriteConfig(fmt.Sprintf(`{
  "runtime":{"type":"docker","image":"node:24@sha256:%s"},
  "scripts":{"verify":"true"},
  "env":{"HTTPS_PROXY":"http://proxy.example\nsecond"},
  "spaces":{"libs":{"path":"packages"}}
 }`, strings.Repeat("a", 64)))
	refused := r.CommandEnv(env, "run", "verify", "--since", "all", "--package", "api")
	require.Equal(t, 1, refused.Code, refused.Stderr)
	require.Contains(t, refused.Stdout+refused.Stderr, "HTTPS_PROXY")
	require.Contains(t, refused.Stdout+refused.Stderr, "Docker client")
}

func TestExecDockerResolvesMutableTagsAndRefusesBadDigests(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	r.WriteConfig(`{"runtime":{"type":"docker","image":"registry.example:5000/team/node:24"},"scripts":{"verify":"true"},"spaces":{"libs":{"path":"packages"}}}`)
	resolved := r.CommandEnv(env, "exec", "verify", "--in", "pkg:api")
	require.Equal(t, 0, resolved.Code, resolved.Stdout+resolved.Stderr)
	require.Contains(t, resolved.Stdout+resolved.Stderr, "mutable tag")
	calls := readDockerCalls(t, r)
	require.Contains(t, calls, "buildx imagetools inspect --format {{.Manifest.Digest}} registry.example:5000/team/node:24")
	require.Contains(t, calls, "registry.example:5000/team/node@sha256:"+strings.Repeat("a", 64))
	badDigest := r.CommandEnv(append(env, "DIGEST=sha256:short"), "exec", "verify", "--in", "pkg:api")
	require.Equal(t, 1, badDigest.Code)
	require.Contains(t, badDigest.Stdout+badDigest.Stderr, "registry did not return a valid Docker manifest SHA-256 digest")
	r.WriteFile("bin/docker", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$CALLS\"\ncase \"$1\" in version) exit 0 ;; esac\nexit 9\n")
	unreachable := r.CommandEnv(env, "exec", "verify", "--in", "pkg:api")
	require.Equal(t, 1, unreachable.Code)
	require.Contains(t, unreachable.Stdout+unreachable.Stderr, "cannot resolve Docker image manifest")
	require.Equal(t, 1, strings.Count(readDockerCalls(t, r), "run --rm"))
}

func TestRunDockerRefusesVariablesDockerCannotCarryAndPassesLongOnes(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	long := strings.Repeat("l", 40000)
	write := func(variables string) {
		r.WriteConfig(fmt.Sprintf(`{"runtime":{"type":"docker","image":"node:24@sha256:%s"},"scripts":{"verify":"true"},"env":{%s},"spaces":{"libs":{"path":"packages"}}}`, strings.Repeat("a", 64), variables))
	}
	write(`"LONG_VALUE":"` + long + `"`)
	r.Commit("feat(api,app): introduce packages")
	dump := filepath.Join(t.TempDir(), "dump")
	passed := r.CommandEnv(append(env, "DOCKER_TEST_ENV_DUMP="+dump), "run", "verify", "--since", "all", "--package", "api")
	require.Equal(t, 0, passed.Code, passed.Stdout+passed.Stderr)
	require.Equal(t, long, readContainerEnvironment(t, dump)["LONG_VALUE"])
	require.Contains(t, readDockerCalls(t, r), "--env LONG_VALUE ")
	for variables, message := range map[string]string{
		`"BAD NAME":"x"`: `BAD NAME\" cannot reach a container`,
		`"HUGE_VALUE":"` + strings.Repeat("h", 140000) + `"`: "HUGE_VALUE needs 140012 bytes, more than the 131072 bytes",
	} {
		write(variables)
		refused := r.CommandEnv(env, "run", "verify", "--since", "all", "--package", "api")
		require.Equal(t, 1, refused.Code, refused.Stdout+refused.Stderr)
		require.Contains(t, refused.Stdout+refused.Stderr, message)
	}
}

func TestExecDockerBuildxTranslatesEveryBuildSetting(t *testing.T) {
	r, env := runtimeDockerFixture(t)
	build := func(settings string) {
		r.WriteConfig(fmt.Sprintf(`{"runtimes":{"scripts":{"bundle":{"build":{"image":"moby/buildkit:stable@sha256:%s",%s}}}},"scripts":{"bundle":"dispat:build","plain":"echo no"},"spaces":{"libs":{"path":"packages"}}}`, strings.Repeat("c", 64), settings))
	}
	build(`"context":".","dockerfile":"build/Dockerfile","target":"export-$DISPAT_PACKAGE",
	  "args":{"FROM_TASK":"$DISPAT_PACKAGE","FROM_HOST":"$FROM_HOST","LITERAL":"fixed"},
	  "contexts":{"assets":"assets"},"secrets":{"token":"BUILD_TOKEN","absent":"ABSENT_TOKEN"},
	  "platforms":["linux/amd64","linux/arm64"],
	  "cacheFrom":["type=gha,scope=bundle-$DISPAT_PACKAGE","type=local,src=cache/in","type=registry,ref=registry.example/team/cache:bundle"],
	  "cacheTo":["type=gha,scope=bundle-$DISPAT_PACKAGE,mode=max","type=local,dest=cache/out,mode=min"],
	  "output":{"type":"local","destination":"dist"}`)
	r.WriteFile("packages/api/build/Dockerfile", "FROM scratch\n")
	r.Commit("feat(api,app): introduce packages")
	hostEnv := append(env, "FROM_HOST=host-value", "BUILD_TOKEN=build-secret", "GITHUB_ACTIONS=true", "GITHUB_SHA=feedface")
	bundle := []string{"exec", "bundle", "--for", "pkg:api", "--script-from", "root", "--in", "pkg:api", "--env", "dispat"}
	result := r.CommandEnv(hostEnv, bundle...)
	require.Equal(t, 0, result.Code, result.Stdout+result.Stderr)
	calls := readDockerCalls(t, r)
	api := r.Path("packages/api")
	for _, argument := range []string{
		"buildx build --builder dispat-buildkit-" + strings.Repeat("c", 12) + defaultContextBuilderSuffix + " --file " + api + "/build/Dockerfile --target export-api",
		"--platform linux/amd64,linux/arm64",
		"--build-arg FROM_HOST --build-arg FROM_TASK=api --build-arg LITERAL=fixed",
		"--build-context assets=" + api + "/assets",
		"--secret id=token,env=BUILD_TOKEN",
		"--cache-from type=gha,scope=bundle-api --cache-from type=local,src=" + api + "/cache/in --cache-from type=registry,ref=registry.example/team/cache:bundle",
		"--cache-to type=gha,scope=bundle-api,mode=max --cache-to type=local,dest=" + api + "/cache/out,mode=min",
		"--output type=local,dest=" + api + "/dist " + api,
	} {
		require.Contains(t, calls, argument)
	}
	require.NotContains(t, calls, "build-secret")
	require.NotContains(t, calls, "ABSENT_TOKEN")
	local := r.CommandEnv(append(env, "FROM_HOST=host-value"), bundle...)
	require.Equal(t, 0, local.Code, local.Stdout+local.Stderr)
	require.Equal(t, 1, strings.Count(readDockerCalls(t, r), "type=gha,scope=bundle-api,mode=max"), "GitHub Actions caches are skipped elsewhere")
	for settings, message := range map[string]string{
		`"cacheTo":["type=local,dest=../../outside"]`:        "invalid Docker cache",
		`"cacheFrom":["type=registry,ref=user:pw@x/y"]`:      "invalid Docker cache",
		`"args":{"MISSING":"$NOT_DECLARED"}`:                 `Docker build refers to unavailable variable \"NOT_DECLARED\"`,
		`"output":{"type":"local","destination":"../../.."}`: "repository root",
		`"secrets":{"bad id":"BUILD_TOKEN"}`:                 "Docker build secrets require a simple ID",
	} {
		build(settings)
		refused := r.CommandEnv(hostEnv, bundle...)
		require.Equal(t, 1, refused.Code, settings)
		require.Contains(t, refused.Stdout+refused.Stderr, message, settings)
	}
	build(`"target":"x","args":{"TEST_COMMIT":"$TEST_COMMIT"}`)
	fromGit := r.CommandEnv(append(env, "GITHUB_SHA="), bundle...)
	require.Equal(t, 0, fromGit.Code, fromGit.Stdout+fromGit.Stderr)
	require.Contains(t, readDockerCalls(t, r), "--build-arg TEST_COMMIT="+strings.TrimSpace(r.Git("rev-parse", "HEAD")))
	require.NoError(t, os.Remove(r.Path("calls.builder")))
	noBuilder := r.CommandEnv(append(env, "CREATE_EXIT=7"), bundle...)
	require.Equal(t, 1, noBuilder.Code, "a builder that cannot be created is no exit status of the build")
	require.Contains(t, noBuilder.Stdout+noBuilder.Stderr, "cannot create the shared Buildx builder dispat-buildkit-"+strings.Repeat("c", 12)+defaultContextBuilderSuffix)
	r.WriteConfig(strings.Replace(readFileText(t, r.Path("dispat.json")), `"bundle":"dispat:build"`, `"bundle":"echo not a build"`, 1))
	wrong := r.CommandEnv(hostEnv, bundle...)
	require.Equal(t, 1, wrong.Code)
	require.Contains(t, wrong.Stdout+wrong.Stderr, "runtime.build requires dispat:build as the script command")
}

func readFileText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}
