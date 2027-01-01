// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

// A sealed run may still have an active locator after a crash. The next
// invocation supplies a different override. The retained carrier must verify
// against the old layout and the new run must use its own layout.
func TestExecutionScriptGroupRecoversSettledSweep(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Concurrency = []int{1, 1}
		executionSweepPinnedToWorkers(cfg)
		cfg.RunOutputs = map[string][]string{"zeta": {"out-zeta"}, "alpha": {"out-alpha"}}
		for _, member := range []string{"zeta", "alpha"} {
			cfg.Scripts[member] = models.Script{fmt.Sprintf(`set -eu
mkdir -p ../../out-%[1]s
echo %[1]s > ../../out-%[1]s/value
printf 'settled %%s %%s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"`, member)}
		}
	})
	declareScriptGroup(t, rig.repo, `{"group":["zeta","alpha"],"settle":"race"}`)
	rig.repo.WriteFile(".gitignore", "/out-alpha/\n/out-zeta/\n")
	rig.repo.Commit("feat(core): reconcile one settlement before a different sweep")
	workers := rig.startWorkers([]string{executionNode}, 1)
	defer stopAll(t, workers)
	run := func(settle string) {
		res := rig.repo.CommandEnv(rig.env(), "run", "checks", "--since", "all", "--settle", settle,
			"--return-endpoint", rig.returnURL)
		require.Zero(t, res.Code, "%s\n%s", res.Stdout, res.Stderr)
	}
	run("any")
	var signed []string
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Kind == executionQueueTerminalKind && strings.HasPrefix(event.Task, "core:run:any:") {
			require.NotEmpty(t, event.ResultReceiptOID)
			signed = append(signed, event.Task)
		}
	}
	ids := []string{"core:run:any:00000000", "core:run:any:00000001"}
	require.ElementsMatch(t, ids, signed)
	for index, member := range []string{"zeta", "alpha"} {
		path := "out-" + member + "/value"
		if signed[0] == ids[index] {
			require.Equal(t, member+"\n", readRepoFile(t, rig.repo, path))
		} else {
			require.NoFileExists(t, rig.repo.Path(path))
		}
	}
	ref := "refs/heads/" + executionProtocolRefs(t, rig.mailbox, "dispat-ledger-")[0]
	seal := bareGit(t, rig.mailbox, "rev-parse", ref)
	base := restartReturnRuns(rig)
	entries, err := os.ReadDir(base)
	require.NoError(t, err)
	var prior string
	for _, entry := range entries {
		if entry.IsDir() && len(entry.Name()) == 32 {
			require.Empty(t, prior)
			prior = entry.Name()
		}
	}
	require.NotEmpty(t, prior)
	active := filepath.Join(base, restartActiveRunName)
	require.NoError(t, os.WriteFile(active, []byte(prior), 0o600))
	run("all")
	require.NoFileExists(t, active)
	require.Equal(t, seal, bareGit(t, rig.mailbox, "rev-parse", ref))
	require.Equal(t, "zeta\n", readRepoFile(t, rig.repo, "out-zeta/value"))
	require.Equal(t, "alpha\n", readRepoFile(t, rig.repo, "out-alpha/value"))
	pair := []executionRun{{"settled", "core", "run:zeta"}, {"settled", "core", "run:alpha"}}
	require.ElementsMatch(t, append(pair, pair...), rig.runs())
}
