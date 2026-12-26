// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, compilation: the first node's run journal. A release whose first
// node died before it retired its run locator is checked by the next release
// from the same checkout against what the journal, the ledger, the bootstrap
// and the local tags say. Damage to any of them refuses that release before
// it starts anything, and the journal stays for the operator.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

const (
	journalRefusedMessage = "cannot dispatch this release"
	journalRunIDLength    = 32
	journalOwnerOnly      = 0o600
	journalGroupReadable  = 0o640
)

// journalDamage is one way the retained run can disagree with itself and the
// error the next release names for it. Every row starts from the intact
// journal, tag and ledger, and env is added to that release's environment.
type journalDamage struct {
	damage        func(run journalRun)
	env           []string
	error         string
	deletesLedger bool
}

// journalRun is the retained run of one completed compilation release.
type journalRun struct {
	t        *testing.T
	rig      *executionRig
	locator  string
	identity string
	original []byte
	id       string
}

// rewrite stores the journal's identity with change applied to its fields.
func (r journalRun) rewrite(change func(map[string]any)) {
	fields := map[string]any{}
	require.NoError(r.t, json.Unmarshal(r.original, &fields))
	change(fields)
	document, err := json.Marshal(fields)
	require.NoError(r.t, err)
	require.NoError(r.t, os.WriteFile(r.identity, document, journalOwnerOnly))
}

// TestExecutionFirstNodeRefusesADamagedRunJournal: a compilation release
// completes, and its run locator is put back as if the first node had died
// before retiring it. Each row damages one thing the next release checks
// before it may retire that run: the locator's permissions or contents, the
// identity file's permissions, syntax, fields, run, bootstrap, certificate
// pin, endpoint or ledger, the signing secret, the released tag or the
// ledger ref. That release exits 1 with an error line naming the damage,
// starts no run, builds nothing, tags nothing and leaves the locator. With
// the damage undone, the next release retires the run and exits 0.
func TestExecutionFirstNodeRefusesADamagedRunJournal(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 10, Task: 30}
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
	})
	peer := rig.startWorker(executionWorkerConfig(rig.mailbox), 90)
	defer peer.stop(t)
	env := restartFirstNodeEnv(t)
	release := func(extra ...string) (int, string) {
		res := rig.repo.CommandEnv(rig.env(append(append([]string{}, env...), extra...)...),
			"release", "--return-endpoint", rig.returnURL)
		return res.Code, res.Stdout + res.Stderr
	}
	code, output := release()
	require.Equal(t, 0, code, "the first release completes:\n%s", output)
	tags := rig.repo.TagList()
	require.Len(t, tags, 1)
	tag := tags[0]
	tagObject := strings.TrimSpace(rig.repo.Git("rev-parse", "refs/tags/"+tag))
	ledgers := map[string]string{}
	for _, ref := range executionProtocolRefs(t, rig.mailbox, "dispat-ledger-") {
		ledgers[ref] = strings.TrimSpace(bareGit(t, rig.mailbox, "rev-parse", "refs/heads/"+ref))
	}
	require.Len(t, ledgers, 1)
	builds := len(rig.runs())
	run := journalRetainedRun(t, rig)

	for _, row := range []struct {
		name string
		journalDamage
	}{
		{"the locator is readable by others", journalDamage{error: "unsafe active first-node locator",
			damage: func(run journalRun) { require.NoError(t, os.Chmod(run.locator, journalGroupReadable)) }}},
		{"the locator names no run", journalDamage{error: "invalid active first-node locator",
			damage: func(run journalRun) {
				require.NoError(t, os.WriteFile(run.locator, []byte(strings.Repeat("z", journalRunIDLength)), journalOwnerOnly))
			}}},
		{"the locator names a run with no journal", journalDamage{error: "identity.json",
			damage: func(run journalRun) {
				require.NoError(t, os.WriteFile(run.locator, []byte(strings.Repeat("a", journalRunIDLength)), journalOwnerOnly))
			}}},
		{"the identity is readable by others", journalDamage{error: "unsafe first-node identity file",
			damage: func(run journalRun) { require.NoError(t, os.Chmod(run.identity, journalGroupReadable)) }}},
		{"the identity is not a document", journalDamage{error: "unexpected EOF",
			damage: func(run journalRun) { require.NoError(t, os.WriteFile(run.identity, []byte("{"), journalOwnerOnly)) }}},
		{"the identity has a field the journal does not define", journalDamage{error: `unknown field "extra"`,
			damage: func(run journalRun) { run.rewrite(func(fields map[string]any) { fields["extra"] = 1 }) }}},
		{"the identity names another run", journalDamage{error: "malformed first-node identity",
			damage: func(run journalRun) {
				run.rewrite(func(fields map[string]any) { fields["run"] = strings.Repeat("b", journalRunIDLength) })
			}}},
		{"the identity's bootstrap is not an object id", journalDamage{error: "malformed first-node run identity",
			damage: func(run journalRun) { run.rewrite(func(fields map[string]any) { fields["bootstrapOid"] = "xyz" }) }}},
		{"the identity pins another certificate", journalDamage{
			error: "first-node return certificate pin differs from journal",
			damage: func(run journalRun) {
				run.rewrite(func(fields map[string]any) { fields["certPin"] = strings.Repeat("0", 64) })
			}}},
		{"the identity names another endpoint", journalDamage{
			error: "retained release bootstrap differs from protected identity",
			damage: func(run journalRun) {
				run.rewrite(func(fields map[string]any) { fields["endpoint"] = "https://127.0.0.1:1" })
			}}},
		{"the identity names another ledger", journalDamage{error: "retained release ledger differs from journal",
			damage: func(run journalRun) {
				run.rewrite(func(fields map[string]any) { fields["ledgerRootOid"] = strings.Repeat("1", 40) })
			}}},
		{"the identity names another bootstrap", journalDamage{error: "retained release bootstrap is not authentic",
			damage: func(run journalRun) {
				run.rewrite(func(fields map[string]any) { fields["bootstrapOid"] = strings.Repeat("1", 40) })
			}}},
		{"the release is signed with another secret", journalDamage{
			error:  "retained release bootstrap is not authentic: execution: the message was rejected (signature)",
			env:    []string{executionSecretEnv + "=another-secret-value"},
			damage: func(journalRun) {}}},
		{"the released tag was moved", journalDamage{error: "retained local tag " + tag + " differs from signed effect",
			damage: func(run journalRun) { run.rig.repo.Git("tag", "-f", "-a", "-m", "moved", tag, "HEAD") }}},
		{"the released tag was deleted", journalDamage{error: "retained local tag " + tag + " differs from signed effect",
			damage: func(run journalRun) { run.rig.repo.Git("tag", "-d", tag) }}},
		{"the ledger ref was deleted", journalDamage{error: "canonical ledger ref is unavailable", deletesLedger: true,
			damage: func(run journalRun) {
				for ref := range ledgers {
					bareGit(t, run.rig.mailbox, "update-ref", "-d", "refs/heads/"+ref)
				}
			}}},
	} {
		t.Run(row.name, func(t *testing.T) {
			run.t = t
			row.damage(run)
			code, output := release(row.env...)

			assert.Equal(t, 1, code, "output:\n%s", output)
			journalRequireRefusal(t, output, row.error)
			assert.Equal(t, builds, len(rig.runs()), "nothing was built")
			assert.False(t, remoteHoldsLock(t, rig.origin), "the refused release holds no lock")
			_, err := os.Stat(run.locator)
			assert.NoError(t, err, "the locator stays for the operator")
			remaining := len(ledgers)
			if row.deletesLedger {
				remaining = 0
			}
			assert.Len(t, executionProtocolRefs(t, rig.mailbox, "dispat-ledger-"), remaining, "no run was started")

			run.restore(tag, tagObject, ledgers)
		})
	}

	code, output = release()
	require.Equal(t, 0, code, "the intact journal is retired:\n%s", output)
	_, err := os.Stat(run.locator)
	require.ErrorIs(t, err, os.ErrNotExist, "the run locator was retired")
	require.Equal(t, builds, len(rig.runs()), "retiring the run built nothing")
	require.Equal(t, []string{tag}, rig.repo.TagList(), "retiring the run published nothing")
	require.False(t, remoteHoldsLock(t, rig.origin))
}

// journalRetainedRun finds the completed release's run, puts its locator
// back as if the first node had died before retiring it, and remembers the
// journal's identity as it was written.
func journalRetainedRun(t *testing.T, rig *executionRig) journalRun {
	t.Helper()
	base := restartReturnRuns(rig)
	entries, err := os.ReadDir(base)
	require.NoError(t, err)
	run := journalRun{t: t, rig: rig, locator: filepath.Join(base, restartActiveRunName)}
	for _, entry := range entries {
		if entry.IsDir() && len(entry.Name()) == journalRunIDLength {
			require.Empty(t, run.id, "one run was journaled")
			run.id = entry.Name()
		}
	}
	require.NotEmpty(t, run.id)
	run.identity = filepath.Join(base, run.id, "identity.json")
	run.original, err = os.ReadFile(run.identity)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(run.locator, []byte(run.id), journalOwnerOnly))
	return run
}

// restore undoes a row's damage: the locator, the identity, the tag and the
// ledger ref are put back exactly as the completed release left them.
func (r journalRun) restore(tag, tagObject string, ledgers map[string]string) {
	require.NoError(r.t, os.WriteFile(r.locator, []byte(r.id), journalOwnerOnly))
	require.NoError(r.t, os.Chmod(r.locator, journalOwnerOnly))
	require.NoError(r.t, os.WriteFile(r.identity, r.original, journalOwnerOnly))
	require.NoError(r.t, os.Chmod(r.identity, journalOwnerOnly))
	r.rig.repo.Git("update-ref", "refs/tags/"+tag, tagObject)
	for ref, oid := range ledgers {
		bareGit(r.t, r.rig.mailbox, "update-ref", "refs/heads/"+ref, oid)
	}
}

// journalRequireRefusal requires an error-level line refusing the release
// whose error names the damage.
func journalRequireRefusal(t *testing.T, output, damage string) {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		var entry struct {
			Level   string `json:"level"`
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil {
			continue
		}
		if entry.Level == "error" && entry.Message == journalRefusedMessage && strings.Contains(entry.Error, damage) {
			return
		}
	}
	t.Errorf("no error line refuses the release for %q:\n%s", damage, output)
}
