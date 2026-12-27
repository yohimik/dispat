// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	fleetTagOnlyReleaseTag = "lib@0.1.0"
	fleetTagOnlyReceiptRef = "refs/dispat/receipts/" + fleetTagOnlyReleaseTag
	fleetTagOnlyDecoy      = "tag-only-must-not-push-this-branch"
)

type tagOnlyReceiptFleet struct {
	control                      *harness.Repo
	sourceBare, controlBare      string
	publications, hooks, planned string
}

func newTagOnlyReceiptFleet(t *testing.T) tagOnlyReceiptFleet {
	t.Helper()
	control, sourceBare, controlBare, log := countingControlFleet(t, true)
	hooks := filepath.Join(t.TempDir(), "hooks")
	cfg := polyrepoModelFile()
	cfg.Spaces = polyrepoModelSpaces(map[string]string{"libs": "sources/lib/packages"})
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Branch: harness.DefaultBranch}
	cfg.RepositoryOverrides = map[string]models.RepositoryOverrideConfig{
		"lib-source": {Commit: &models.CommitConfig{Enabled: models.Bool(false), Push: true, Branch: fleetTagOnlyDecoy}},
	}
	cfg.Scripts["publish"] = models.Script{publishCountScript(log)}
	cfg.Scripts["trace"] = hookTrace(hooks)
	cfg.Run = &models.RunConfig{BeforeCommit: []string{"trace"}, PostCommit: []string{"trace"},
		BeforePush: []string{"trace"}, AfterPush: []string{"trace"}}
	control.WriteConfigModel(cfg)
	control.Commit("chore: push only the source release tag")
	control.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	return tagOnlyReceiptFleet{control: control, sourceBare: sourceBare, controlBare: controlBare,
		publications: log, hooks: hooks, planned: bareGit(t, sourceBare, "rev-parse", "refs/heads/"+harness.DefaultBranch)}
}

func (f tagOnlyReceiptFleet) refuseReleaseTag(t *testing.T) func() {
	t.Helper()
	hook := filepath.Join(f.sourceBare, "hooks", "pre-receive")
	script := "#!/bin/sh\nwhile read old new ref; do\n" +
		"  if [ \"$ref\" = refs/tags/" + fleetTagOnlyReleaseTag + " ]; then exit 1; fi\n" +
		"done\nexit 0\n"
	require.NoError(t, os.WriteFile(hook, []byte(script), 0o755))
	return func() { require.NoError(t, os.Remove(hook)) }
}

func (f tagOnlyReceiptFleet) requireRefusedPublication(t *testing.T) {
	t.Helper()
	res := f.control.Release()
	require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	requireDiagnostic(t, res, "E335")
	require.Equal(t, 1, publishCount(t, f.publications, "lib", "0.1.0"))
	assert.Empty(t, bareGit(t, f.sourceBare, "tag", "--list"))
	require.Equal(t, fleetTagOnlyReceiptRef, remoteRefsUnder(f.control, f.sourceBare, "refs/dispat/receipts"))
	assert.Equal(t, f.planned, bareGit(t, f.sourceBare, "rev-parse", fleetTagOnlyReceiptRef+"^{commit}"))
}

func (f tagOnlyReceiptFleet) assertSettled(t *testing.T) {
	t.Helper()
	assert.Equal(t, 1, publishCount(t, f.publications, "lib", "0.1.0"))
	assert.Equal(t, f.planned, bareGit(t, f.sourceBare, "rev-parse", "refs/tags/"+fleetTagOnlyReleaseTag+"^{commit}"))
	assert.Equal(t, harness.DefaultBranch, strings.TrimSpace(bareGit(t, f.sourceBare,
		"for-each-ref", "--format=%(refname:short)", "refs/heads/")))
	assert.Equal(t, f.planned, bareGit(t, f.sourceBare, "rev-parse", "refs/heads/"+harness.DefaultBranch))
	assert.Empty(t, remoteRefsUnder(f.control, f.sourceBare, "refs/dispat/receipts"))
	assert.NoFileExists(t, f.hooks, "a tag-only source and unchanged checkpoint have no commit or branch-push hooks")
}

func assertBranchlessReceiptPush(t *testing.T, push *harness.GitFault) {
	t.Helper()
	require.Equal(t, 1, push.Matches(), push.Record())
	record := push.Record()
	assert.Contains(t, record, "--atomic")
	assert.Contains(t, record, "--force-with-lease="+fleetTagOnlyReceiptRef+":")
	assert.Contains(t, record, " :"+fleetTagOnlyReceiptRef)
	assert.NotContains(t, record, "refs/heads/")
}

func TestFleetTagOnlyReceiptSettlesWithTheHealthyTagPush(t *testing.T) {
	fleet := newTagOnlyReceiptFleet(t)
	push := harness.NewGitFault(t, harness.GitFault{Pattern: "*push*refs/tags/" + fleetTagOnlyReleaseTag + "*", Hold: true})
	push.Resume()
	res := fleet.control.CommandEnv(append(fileProtocolEnv(), push.Env()...))
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	fleet.assertSettled(t)
	assertBranchlessReceiptPush(t, push)
}

func TestFleetTagOnlyReceiptResumesInSameCheckout(t *testing.T) {
	fleet := newTagOnlyReceiptFleet(t)
	heal := fleet.refuseReleaseTag(t)
	fleet.requireRefusedPublication(t)
	prepared := fleet.control.Git("-C", "sources/lib", "rev-parse", "refs/dispat/prepared/"+fleetTagOnlyReleaseTag)
	stuck := fleet.control.Release()
	require.NotZero(t, stuck.Code, "stdout:\n%s\nstderr:\n%s", stuck.Stdout, stuck.Stderr)
	assert.Equal(t, 1, publishCount(t, fleet.publications, "lib", "0.1.0"))
	assert.Equal(t, fleetTagOnlyReceiptRef, remoteRefsUnder(fleet.control, fleet.sourceBare, "refs/dispat/receipts"))
	assert.Equal(t, prepared, fleet.control.Git("-C", "sources/lib", "rev-parse", "refs/dispat/prepared/"+fleetTagOnlyReleaseTag))

	heal()
	push := harness.NewGitFault(t, harness.GitFault{Pattern: "*push*refs/tags/" + fleetTagOnlyReleaseTag + "*", Hold: true})
	push.Resume()
	res := fleet.control.CommandEnv(append(fileProtocolEnv(), push.Env()...))
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	fleet.assertSettled(t)
	assertBranchlessReceiptPush(t, push)
	assert.Empty(t, fleet.control.Git("-C", "sources/lib", "for-each-ref", "refs/dispat/"))
}

func TestFleetTagOnlyReceiptIsAdoptedByFreshClone(t *testing.T) {
	fleet := newTagOnlyReceiptFleet(t)
	heal := fleet.refuseReleaseTag(t)
	fleet.requireRefusedPublication(t)
	heal()

	fresh := freshControlClone(t, fleet.controlBare)
	res := fresh.Release()
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	requireDiagnostic(t, res, "W246")
	fleet.assertSettled(t)
}

func TestFleetTagOnlyReceiptIsSettledOnceByRacingEntries(t *testing.T) {
	fleet := newTagOnlyReceiptFleet(t)
	heal := fleet.refuseReleaseTag(t)
	fleet.requireRefusedPublication(t)
	heal()

	first, second := freshControlClone(t, fleet.controlBare), freshControlClone(t, fleet.controlBare)
	env := append(fileProtocolEnv(), harness.LockEnabled...)
	hold := harness.NewGitFault(t, harness.GitFault{Pattern: "*push*refs/tags/" + fleetTagOnlyReleaseTag + "*", Hold: true})
	winner := first.StartCommandEnv(append(env, hold.Env()...))
	defer hold.Resume()
	require.Eventually(t, hold.IsHeld, 20*time.Second, 20*time.Millisecond, "the first entry is settling the tag")
	refused := second.CommandEnv(env)
	require.NotZero(t, refused.Code, "stdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
	requireDiagnostic(t, refused, "E336")
	assert.Equal(t, fleetTagOnlyReceiptRef, remoteRefsUnder(fleet.control, fleet.sourceBare, "refs/dispat/receipts"))
	hold.Resume()
	res := winner.Wait()
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	fleet.assertSettled(t)
}
