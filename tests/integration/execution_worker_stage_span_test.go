// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package integration

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

func TestExecutionWorkerGroupedStageSettlement(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range []string{executionCompilationModeName, executionInterpretationModeName} {
		for _, trial := range []struct {
			mode     string
			first    int
			second   int
			exit     int
			admitted string
		}{
			{mode: "all", first: 7, exit: 1},
			{mode: "any", first: 7, admitted: "second"},
			{mode: "race", second: 7, admitted: "first"},
		} {
			t.Run(mode+"/"+trial.mode, func(t *testing.T) {
				rig := newExecutionRig(t, func(cfg *models.File) {
					cfg.BuildOutputs = []string{"dist"}
					cfg.ScriptGroups = map[string]models.ScriptGroupConfig{
						"pre":  {Members: []string{"pre-one", "pre-two"}, Settle: "all"},
						"work": {Members: []string{"first", "second"}, Settle: trial.mode},
						"post": {Members: []string{"post-one", "post-two"}, Settle: "all"},
					}
					flow := cfg.Spaces["libs"].Flow
					flow.BeforeBuild = []string{"pre"}
					flow.Build = []string{"work"}
					flow.PostBuild = []string{"post"}
					cfg.Scripts["pre-one"] = models.Script{`test "$DISPAT_STAGE" = beforeBuild && echo F1_BEFORE=ready >> "$DISPAT_OUTPUT"`}
					cfg.Scripts["pre-two"] = models.Script{`test "$DISPAT_STAGE" = beforeBuild && mkdir -p dist && touch dist/before`}
					for _, member := range []struct {
						name string
						code int
					}{{"first", trial.first}, {"second", trial.second}} {
						cfg.Scripts[member.name] = models.Script{fmt.Sprintf(`set -eu
test "$DISPAT_STAGE" = build
test "$DISPAT_OUTPUT_F1_BEFORE" = ready
test -f dist/before
printf '%%s\n' %[1]q > dist/%[1]s
printf 'F1_DECISION=%%s\n' %[1]q >> "$DISPAT_OUTPUT"
%[2]s
exit %[3]d`, member.name, executionRecordingScript, member.code)}
					}
					cfg.Scripts["post-one"] = models.Script{fmt.Sprintf(`test "$DISPAT_STAGE" = postBuild && test "$DISPAT_OUTPUT_F1_DECISION" = %q && touch dist/post-one "$DISPAT_IT_EXECUTION_LOG.post"`, trial.admitted)}
					cfg.Scripts["post-two"] = models.Script{`test "$DISPAT_STAGE" = postBuild && touch dist/post-two`}
					cfg.Scripts["publish"] = models.Script{`test -f dist/before && grep -qx first dist/first && grep -qx second dist/second && test -f dist/post-one && test -f dist/post-two`}
				}, pinPackages(map[string]*models.RunOnly{
					"core": placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator),
				}))
				rig.repo.WriteFile(".gitignore", "dist/\n")
				rig.repo.Commit("feat(core): capture one grouped build frame")
				worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)
				defer worker.stop(t)
				result := rig.repo.StartReleaseEnv(rig.env(), "release", "--distribution-mode", mode,
					"--return-endpoint", rig.returnURL).WaitFor(45 * time.Second)
				require.Equal(t, trial.exit, result.Code, "%s\n%s", result.Stdout, result.Stderr)
				require.Equal(t, 2, executionBuildCount(rig, "core"), "both members ran, including after an early failure")
				for _, run := range rig.runs() {
					require.Equal(t, executionNode, run.Node)
				}
				claims := interpretationWorkerClaims(t, rig.mailbox)
				require.Len(t, claims, 1, "the grouped stage occupied one worker task")
				results := 0
				for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
					if event.Kind == pickupFailoverResultKind && event.Task == claims[0].Task {
						results++
					}
				}
				require.Equal(t, 1, results, "the frame issued one result for both members and all hooks")
				if trial.exit == 0 {
					require.Equal(t, []string{"core@0.1.0"}, rig.repo.TagList())
					require.FileExists(t, rig.builds+".post")
				} else {
					require.Empty(t, rig.repo.TagList())
					require.NoFileExists(t, rig.builds+".post")
				}
			})
		}
	}
}
