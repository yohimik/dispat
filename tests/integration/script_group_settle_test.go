// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package integration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

// The external receipt is a gate, never a duration assertion. A late sibling
// writes only after the consumer has read the deciding member's result.
func TestExecutionScriptGroupSettlement(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionAllModeNames {
		for _, trial := range []struct {
			name, configured, override string
			slots                      int
			zeta, alpha                int
			early                      bool
			winner                     string
			code                       int
		}{
			{name: "any passes after failure", configured: "any", slots: 1, zeta: 7, winner: "alpha"},
			{name: "any first pass", configured: "all", override: "any", slots: 2, zeta: 7, early: true, winner: "alpha"},
			{name: "any exhausted", configured: "any", slots: 1, zeta: 7, alpha: 8, code: 1},
			{name: "race pass", configured: "race", slots: 2, early: true, winner: "alpha"},
			{name: "race failure", configured: "any", override: "race", slots: 2, alpha: 8, early: true, winner: "alpha", code: 1},
			{name: "all override", configured: "race", override: "all", slots: 1, winner: "both"},
		} {
			t.Run(mode+"/"+trial.name, func(t *testing.T) {
				rig := newExecutionRig(t, func(cfg *models.File) {
					cfg.Concurrency = []int{trial.slots, 1}
					cfg.Dependencies = models.Dependencies{{Consumer: "api", Provider: "core"}}
					executionSweepPinnedToWorkers(cfg)
					cfg.Execution.Concurrency = models.Int(trial.slots)
					cfg.RunOutputs = map[string][]string{"zeta": {"out-zeta"}, "alpha": {"out-alpha"}}
					for member, code := range map[string]int{"zeta": trial.zeta, "alpha": trial.alpha} {
						wait := ""
						if trial.early && member == "zeta" {
							wait = `i=0
while [ ! -f "$DISPAT_IT_EXECUTION_LOG.received" ]; do
  i=$((i+1)); test "$i" -lt 600 || exit 9; sleep .05
done
`
						}
						cfg.Scripts[member] = models.Script{wait + fmt.Sprintf(`set -eu
mkdir -p ../../out-%[1]s
echo %[1]s > ../../out-%[1]s/value
echo %[2]s=%[1]s >> "$DISPAT_OUTPUT"
printf 'done %%s %%s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"
exit %[3]d`, member, strings.ToUpper(member), code)}
					}
				})
				rig.repo.SeedPackage("packages", "api")
				rig.repo.WriteFile("packages/api/dispat.json", `{"scripts":{"checks":"exec sh ../../verify.sh"}}`)
				declareScriptGroup(t, rig.repo, `{"group":["zeta","alpha"],"settle":"`+trial.configured+`"}`)
				expected := func(name string) string {
					if trial.winner == name || trial.winner == "both" {
						return name
					}
					return ""
				}
				rig.repo.WriteFile("verify.sh", `set -eu
test "${DISPAT_OUTPUT_ZETA:-}" = "`+expected("zeta")+`"
test "${DISPAT_OUTPUT_ALPHA:-}" = "`+expected("alpha")+`"
printf 'received %s %s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"
touch "$DISPAT_IT_EXECUTION_LOG.received"`)
				rig.repo.WriteFile(".gitignore", "/out-alpha/\n/out-zeta/\n")
				rig.repo.Commit("feat(core,api): consume the selected member result")
				workers := rig.startWorkers([]string{executionNode}, trial.slots)
				defer stopAll(t, workers)
				args := []string{"run", "checks", "--since", "all", "--on-error", "continue", "--return-endpoint", rig.returnURL}
				if trial.override != "" {
					args = append(args, "--settle", trial.override)
				}
				result := rig.repo.CommandEnv(rig.env(), append(args, executionModeArgs(mode)...)...)
				require.Equal(t, trial.code, result.Code, "%s\n%s", result.Stdout, result.Stderr)
				require.ElementsMatch(t, []executionRun{{"done", "core", "run:zeta"}, {"done", "core", "run:alpha"},
					{"received", "api", "run:checks"}}, rig.runs(), "%s\n%s", result.Stdout, result.Stderr)
				for _, member := range []string{"zeta", "alpha"} {
					path := "out-" + member + "/value"
					if expected(member) == "" {
						require.NoFileExists(t, rig.repo.Path(path))
					} else {
						require.Equal(t, member+"\n", readRepoFile(t, rig.repo, path))
					}
				}
				if trial.winner == "" {
					failed, ok := executionLine(result, "package failed")
					require.True(t, ok)
					msg := failed.Str("error")
					require.Contains(t, msg, "zeta")
					require.Contains(t, msg, "alpha")
					require.Less(t, strings.Index(msg, "zeta"), strings.Index(msg, "alpha"))
				}
				if trial.early && trial.zeta != 0 {
					warning, ok := executionLine(result, "script group member failed after settlement")
					require.True(t, ok)
					require.Equal(t, "zeta", warning.Str("member"))
					require.Equal(t, "warn", warning.Str("level"))
				}
			})
		}
	}
}
