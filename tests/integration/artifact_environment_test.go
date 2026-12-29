// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !windows

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const emitBothArtifactNames = `set -eu
test "$DISPAT_ARTIFACT" = "$DISPAT_OUTPUT"
test -f "$DISPAT_ARTIFACT"
printf 'DISPAT_OUTPUT_ALPHA=legacy\nDISPAT_ARTIFACT_BETA=new\n' >> "$DISPAT_OUTPUT"
printf 'DISPAT_ARTIFACT_ALPHA=canonical\n' >> "$DISPAT_ARTIFACT"
`

const checkBothArtifactFamilies = `set -eu
test "$DISPAT_ARTIFACT" = "$DISPAT_OUTPUT"
test -f "$DISPAT_ARTIFACT"
printf '%s\n' 'WRITABLE=yes' >> "$DISPAT_ARTIFACT"
test "$(cat "$DISPAT_OUTPUT")" = WRITABLE=yes
actual=$(env | grep -E '^DISPAT_(ARTIFACT|OUTPUT)(S|_[A-Z0-9_]+)=' | LC_ALL=C sort)
expected='DISPAT_ARTIFACTS=ALPHA BETA
DISPAT_ARTIFACT_ALPHA=canonical
DISPAT_ARTIFACT_BETA=new
DISPAT_ARTIFACT_SOURCE_ALPHA=core:build
DISPAT_ARTIFACT_SOURCE_BETA=core:build
DISPAT_OUTPUTS=ALPHA BETA
DISPAT_OUTPUT_ALPHA=canonical
DISPAT_OUTPUT_BETA=new
DISPAT_OUTPUT_SOURCE_ALPHA=core:build
DISPAT_OUTPUT_SOURCE_BETA=core:build'
if [ "$actual" != "$expected" ]; then
 printf 'artifact environment mismatch:\n%s\n' "$actual" >&2
 exit 79
fi
`

func configureArtifactEnvironment(cfg *models.File) {
	cfg.Scripts["build"] = models.Script{emitBothArtifactNames}
	cfg.Scripts["publish"] = models.Script{checkBothArtifactFamilies}
	cfg.Spaces["libs"].Flow.Build = []string{"build"}
	cfg.Spaces["libs"].Flow.Publish = []string{"publish"}
}

func TestArtifactEnvironmentTwinNamesReachShellDockerAndPlacedTasks(t *testing.T) {
	for _, mode := range []string{"os", "docker", "placed"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "placed" {
				rig := newExecutionRig(t, executionSweepPinnedToWorkers, configureArtifactEnvironment)
				peer := rig.startWorker(executionWorkerConfig(rig.mailbox), 90, executionNodeHomeEnv(t, t.TempDir())...)
				defer func() {
					stopped := peer.stop(t)
					if t.Failed() {
						t.Log(stopped.Stdout, stopped.Stderr)
					}
				}()
				result := rig.release()
				require.Equal(t, 0, result.Code, "%s\n%s", result.Stdout, result.Stderr)
				require.True(t, rig.repo.IsTagged("core@0.1.0"))
				var workerClaimedBuild bool
				for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
					if event.Task == "core:1:" && event.Kind == "claim-accepted" && event.Node == executionNode {
						workerClaimedBuild = true
					}
				}
				require.True(t, workerClaimedBuild, "the artifact producer must be a placed worker build")
				return
			}

			repo := harness.New(t)
			cfg := libsConfig(emitBothArtifactNames, 1)
			configureArtifactEnvironment(&cfg)
			var env []string
			if mode == "docker" {
				installArtifactDocker(t, repo)
				env = []string{"PATH=" + repo.Path("bin") + string(filepath.ListSeparator) + os.Getenv("PATH"), "DOCKER_HOST=", "DIGEST=sha256:" + strings.Repeat("a", 64)}
				cfg.Runtime = &models.Runtime{Type: models.RuntimeDocker, Image: "node@sha256:" + strings.Repeat("a", 64)}
			}
			repo.WriteConfigModel(cfg)
			repo.SeedPackage("packages", "core")
			repo.Commit("feat(core): capture both artifact names")
			result := repo.CommandEnv(env, "release")
			require.Equal(t, 0, result.Code, "%s\n%s", result.Stdout, result.Stderr)
			require.True(t, repo.IsTagged("core@0.1.0"))
		})
	}
}

func installArtifactDocker(t *testing.T, repo *harness.Repo) {
	t.Helper()
	repo.WriteFile("bin/docker", `#!/bin/sh
set -eu
case "$1" in
 version|image|rm|ps) exit 0 ;;
 buildx) echo "$DIGEST"; exit 0 ;;
 context) echo default; exit 0 ;;
 run) shift ;;
 *) exit 85 ;;
esac
mounts=0
while [ "$1" != --entrypoint ]; do
 case "$1" in
  --workdir) cd "$2"; shift ;;
  --mount)
   case "$2" in *dispat-output-*) mounts=$((mounts + 1));; esac
   shift ;;
  --env-file)
   while IFS= read -r entry; do export "$entry"; done < "$2"
   shift ;;
  --env) export "$2"; shift ;;
 esac
 shift
done
test "$mounts" = 1
shell="$2"
shift 3
exec "$shell" "$@"
`)
	require.NoError(t, os.Chmod(repo.Path("bin/docker"), 0o755))
}
