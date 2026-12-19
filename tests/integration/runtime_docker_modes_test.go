package integration

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

// runtimeDockerModes are the distribution modes besides compilation, whose
// nodes plan the run themselves and so must take the pinned image digests
// from the signed inputs rather than resolve the tags again.
var runtimeDockerModes = []string{"interpretation", hybridDistributionModeName}

func TestRunDockerSignedSweepPinsOnceInEveryDistributionMode(t *testing.T) {
	for _, mode := range runtimeDockerModes {
		t.Run(mode, func(t *testing.T) {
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
			res := rig.sweep(append(executionNodeHomeEnv(t, t.TempDir()), env...), "--runtime", "docker", "--distribution-mode", mode)
			require.Equal(t, 0, res.Code, "%s\n%s", res.Stdout, res.Stderr)
			require.Equal(t, 1, strings.Count(readDockerCalls(t, fixture), "imagetools inspect"))
			data, err := os.ReadFile(fixture.Path("peer-calls"))
			require.NoError(t, err)
			require.NotContains(t, string(data), "imagetools", "the peer takes the signed digest")
			require.Equal(t, len(executionSweepPackages), strings.Count(string(data), "node@sha256:"+strings.Repeat("a", 64)))
		})
	}
}

func TestRunDockerSignedReleaseKeepsStageRuntimesInEveryDistributionMode(t *testing.T) {
	for _, mode := range runtimeDockerModes {
		t.Run(mode, func(t *testing.T) {
			fixture, env := runtimeDockerFixture(t)
			rig := newExecutionRig(t, executionSweepPinnedToWorkers, func(cfg *models.File) {
				cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 30, Task: 45}
				cfg.Runtime = &models.Runtime{Type: models.RuntimeOS}
				cfg.Runtimes = &models.Runtimes{Stages: map[string]models.Runtime{
					"beforeBuild": {Type: models.RuntimeDocker, Image: "node:24"},
					"build":       {Type: models.RuntimeDocker, Build: &models.RuntimeBuild{Image: "moby/buildkit:stable", Target: "check", Context: ".", Args: map[string]string{"SCOPE": "core"}}},
				}}
				cfg.Scripts["setup"] = models.Script{"exit 71"}
				cfg.Scripts["build"] = models.Script{models.BuildCommand}
				cfg.Spaces["libs"].Flow.BeforeBuild = []string{"setup"}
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
			res := rig.repo.CommandEnv(rig.env(env...), "release", "--distribution-mode", mode, "--return-endpoint", rig.returnURL)
			require.Equal(t, 0, res.Code, "%s\n%s", res.Stdout, res.Stderr)
			require.Equal(t, 2, strings.Count(readDockerCalls(t, fixture), "imagetools inspect"))
			data, err := os.ReadFile(fixture.Path("peer-calls"))
			require.NoError(t, err)
			require.NotContains(t, string(data), "imagetools", "the peer takes the signed digests")
			require.Contains(t, string(data), "node@sha256:"+strings.Repeat("a", 64), "the hook keeps its own runtime")
			require.Contains(t, string(data), "image=moby/buildkit@sha256:"+strings.Repeat("a", 64), "the build keeps its Buildx runtime")
		})
	}
}
