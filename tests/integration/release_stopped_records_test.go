//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A package that published is recorded by the run that published it, whatever
// another package does to that run afterwards (CCME SPEC.md §19.3, §19.4). The
// receipt protects a run that was killed; a run that is still alive when its
// task graph stops owes the release commit, the tags, the push and the GitHub
// releases of everything it published.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	stoppedSlotWaitSeconds    = 4
	stoppedSlotHolderSeconds  = "120"
	stoppedStartTimeout       = 60 * time.Second
	stoppedStartPollInterval  = 20 * time.Millisecond
	stoppedCapacityErrorText  = "local node capacity did not become available"
	stoppedGitHubTokenEnvName = "DISPAT_IT_TOKEN"
	stoppedFinishedEventName  = "release.finished"
	stoppedClosingHookSeconds = "30"
	stoppedRecordingLogText   = "the run stopped early; recording the packages that published"
	unsettledRecordingLogText = "the run stopped with unsettled state; recording the packages known to have published"
	receiptRemovedLogText     = "That run may not have written the GitHub release or the changelog entry"
)

// useFreshMachine gives the following dispat processes a user directory of
// their own. The slots of execution.concurrency belong to the machine's user,
// so a killed run keeps its slot there, and the retry of a CI job starts on
// another machine.
func useFreshMachine(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
}

// stoppedRelease is core and cli publishing first, then two packages that
// build only once both are out, on a single local slot. The marker file makes
// the later builds fail or hold the slot; without it they succeed.
type stoppedRelease struct {
	repo     *harness.Repo
	registry fileRegistry
	remote   string
	marker   string
	started  string
	releases func() []string
	// outcomes receives the closing webhook.
	outcomes *webhookSink
	// subject is the release commit a stopped run owes.
	subject string
}

// failLater makes the first build after core and cli fail.
const failLater = "exit 1"

// holdLater keeps the only local slot in the first build after core and cli,
// so the other one waits for it.
const holdLater = "sleep " + stoppedSlotHolderSeconds

func newStoppedRelease(t *testing.T, later string, adjust ...func(*models.File)) stoppedRelease {
	t.Helper()
	useFreshMachine(t)
	reg := newFileRegistry(t)
	dir := t.TempDir()
	s := stoppedRelease{repo: harness.New(t), registry: reg,
		marker: filepath.Join(dir, "marker"), started: filepath.Join(dir, "started"),
		outcomes: newWebhookSink(t), subject: "chore(release): cli@0.1.0, core@0.1.0"}
	require.NoError(t, os.WriteFile(s.marker, nil, 0o644))
	srv, bodies := githubFake(t)
	s.releases = func() []string {
		var tags []string
		for _, created := range decodeAll[struct {
			TagName string `json:"tag_name"`
		}](t, bodies()) {
			tags = append(tags, created.TagName)
		}
		return tags
	}
	t.Setenv(stoppedGitHubTokenEnvName, "tkn")

	cfg := harness.BaseFile(2)
	cfg.Scripts = map[string]models.Script{
		"build": {reg.build()}, "publish": {reg.publish()}, "verify": {reg.verify()},
		"later-build": {`if [ -f ` + harness.ShQuote(s.marker) + ` ]; then echo "$DISPAT_PACKAGE" >> ` +
			harness.ShQuote(s.started) + `; ` + later + `; fi`, reg.build()}}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages"}, Flow: buildPublish(),
			IsBuildWaitingPublish: &models.StageRelation{Build: models.StageWaitPublish}},
		"sites": {Path: models.PathList{"sites"},
			Flow: &models.SpaceFlowConfig{Build: []string{"later-build"}, Publish: []string{"publish"}}}}
	for _, consumer := range []string{"docs", "wiki"} {
		for _, provider := range []string{"cli", "core"} {
			cfg.Dependencies = append(cfg.Dependencies, models.DependencyConfig{Consumer: consumer, Provider: provider})
		}
	}
	cfg.Execution = &models.ExecutionConfig{Concurrency: models.Int(1),
		Timeouts: &models.ExecutionTimeoutsConfig{Task: stoppedSlotWaitSeconds}}
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true}
	cfg.Publish = &models.PublishConfig{AdoptPublished: &models.AdoptPublishedConfig{Verify: []string{"verify"}}}
	cfg.GitHub = &models.GitHubConfig{Enabled: models.Bool(true), AllPackages: models.Bool(true),
		Owner: "acme", Repo: "mono", APIURL: srv.URL, TokenEnv: stoppedGitHubTokenEnvName}
	cfg.Webhooks = []models.WebhookConfig{{URL: s.outcomes.srv.URL, Events: []string{stoppedFinishedEventName}}}
	for _, change := range adjust {
		change(&cfg)
	}
	s.remote = s.repo.AddBareRemote()
	s.repo.WriteConfigModel(cfg)
	s.repo.SeedPackage("packages", "cli")
	s.repo.SeedPackage("packages", "core")
	s.repo.SeedPackage("sites", "docs")
	s.repo.SeedPackage("sites", "wiki")
	s.repo.Commit("feat(cli,core,docs,wiki): first release")
	s.repo.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	return s
}

// recordCoreItself makes core's publish stage run `dispat changelog` and
// `dispat commit --tag --push`, so its release commit and tag are on the
// remote before the run writes its receipt.
func (s stoppedRelease) recordCoreItself() {
	s.repo.WriteFile("packages/core/dispat.json", `{"flow":{"publish":["publish","record"]},"scripts":{"record":[`+
		strconv.Quote(s.repo.DispatCommand("changelog"))+`,`+
		strconv.Quote(s.repo.DispatCommand("commit", "--tag", "--push"))+`]}}`)
	s.repo.Commit("chore: core records itself")
	s.repo.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
}

// requirePublishedAreRecorded checks everything the stopped run owes cli and
// core, and that nothing claims docs or wiki.
func (s stoppedRelease) requirePublishedAreRecorded(t *testing.T, stopped harness.RunResult) {
	t.Helper()
	output := "stdout:\n" + stopped.Stdout + "\nstderr:\n" + stopped.Stderr
	require.NotZero(t, stopped.Code, output)
	require.Equal(t, 1, s.registry.uploads(t, "cli@0.1.0"), output)
	require.Equal(t, 1, s.registry.uploads(t, "core@0.1.0"), output)

	refs := remoteRefs(t, s.repo, s.remote)
	require.Contains(t, refs, "refs/tags/cli@0.1.0", output)
	require.Contains(t, refs, "refs/tags/core@0.1.0", output)
	assert.NotContains(t, refs, "refs/tags/docs@0.1.0")
	assert.NotContains(t, refs, "refs/tags/wiki@0.1.0")
	assert.Empty(t, receiptsOn(refs), "the records replaced the receipts")
	assert.Equal(t, s.subject,
		s.repo.Git("log", "-1", "--format=%s", refs["refs/heads/"+harness.DefaultBranch]),
		"the release commit is on the remote branch")
	assert.ElementsMatch(t, []string{"cli@0.1.0", "core@0.1.0"}, s.releases())
	statuses := summaryStatuses(stopped.Events)
	assert.Equal(t, "published", statuses["cli"], output)
	assert.Equal(t, "published", statuses["core"], output)
}

// requireRestReleasesOnce removes the cause and releases again from a fresh
// clone, as CI does: only docs and wiki are left, and nothing uploads twice.
func (s stoppedRelease) requireRestReleasesOnce(t *testing.T) {
	t.Helper()
	require.NoError(t, os.Remove(s.marker))
	next := harness.Clone(t, s.remote).ReleaseOK()
	assert.Equal(t, map[string]string{"docs": "published", "wiki": "published"}, summaryStatuses(next.Events))
	assert.False(t, harness.IsCodePresent(next.Events, "W246"), "no publication waited for its record")
	for _, name := range []string{"cli", "core", "docs", "wiki"} {
		assert.Equal(t, 1, s.registry.uploads(t, name+"@0.1.0"), name)
	}
	refs := remoteRefs(t, s.repo, s.remote)
	assert.Contains(t, refs, "refs/tags/docs@0.1.0")
	assert.Contains(t, refs, "refs/tags/wiki@0.1.0")
	assert.Empty(t, receiptsOn(refs))
	assert.ElementsMatch(t, []string{"cli@0.1.0", "core@0.1.0", "docs@0.1.0", "wiki@0.1.0"}, s.releases())
}

// TestFailedPackageLeavesEarlierPublicationsRecorded: a build that fails after
// two packages published costs neither of them its record.
func TestFailedPackageLeavesEarlierPublicationsRecorded(t *testing.T) {
	s := newStoppedRelease(t, failLater)
	s.requirePublishedAreRecorded(t, s.repo.Release())
	s.requireRestReleasesOnce(t)
}

// TestStalledSlotWaitLeavesEarlierPublicationsRecorded: a task whose wait for
// the only local slot ends at execution.timeouts.task stops the task graph.
// The run is alive, so it records what it published before it exits. The
// 1.11.0-rc.14 release published five packages, stopped this way and left
// them with receipts alone.
func TestStalledSlotWaitLeavesEarlierPublicationsRecorded(t *testing.T) {
	s := newStoppedRelease(t, holdLater)
	stopped := s.repo.Release()
	require.Contains(t, stopped.Stdout, stoppedCapacityErrorText)
	s.requirePublishedAreRecorded(t, stopped)
	assert.Equal(t, "failed", s.outcomes.find(t, stoppedFinishedEventName)["status"])
	assert.True(t, isWarned(stopped.Events, stoppedRecordingLogText), "stdout:\n%s", stopped.Stdout)
	s.requireRestReleasesOnce(t)
}

// isWarned reports whether a warning carries the text.
func isWarned(events []harness.Event, text string) bool {
	return slices.ContainsFunc(events, func(event harness.Event) bool {
		return event.Str("level") == "warn" && strings.Contains(event.Str("message"), text)
	})
}

// TestStalledReleaseWithASelfRecordingPackage: the shape of this repository's
// own release. One package recorded itself in its publish stage and one waits
// for finalize when the run stalls. The release commit names only the second,
// and both end with a tag and a GitHub release.
func TestStalledReleaseWithASelfRecordingPackage(t *testing.T) {
	s := newStoppedRelease(t, holdLater)
	s.recordCoreItself()
	s.subject = "chore(release): cli@0.1.0"
	stopped := s.repo.Release()
	require.Contains(t, stopped.Stdout, stoppedCapacityErrorText)
	s.requirePublishedAreRecorded(t, stopped)
	assert.Equal(t, "chore(release): core@0.1.0", s.repo.Git("log", "-1", "--format=%s", "core@0.1.0"))
	s.requireRestReleasesOnce(t)
}

// TestInterruptedClosingOfAStalledRelease: an interrupt that lands in postAll
// after the task graph stalled stops the hook. The records are written, and
// the closing webhook reports the interrupt.
func TestInterruptedClosingOfAStalledRelease(t *testing.T) {
	started := filepath.Join(t.TempDir(), "closing")
	s := newStoppedRelease(t, holdLater, func(cfg *models.File) {
		cfg.Scripts["closing"] = models.Script{"touch " + harness.ShQuote(started) + "; sleep " + stoppedClosingHookSeconds}
		cfg.Run = &models.RunConfig{PostAll: []string{"closing"}}
	})
	proc := s.repo.StartRelease()
	require.Eventually(t, func() bool {
		_, err := os.Stat(started)
		return err == nil
	}, stoppedStartTimeout, stoppedStartPollInterval, "postAll never started")
	proc.Signal(os.Interrupt)
	stopped := proc.Wait()
	require.Contains(t, stopped.Stdout, stoppedCapacityErrorText)
	s.requirePublishedAreRecorded(t, stopped)
	assert.Equal(t, "interrupted", s.outcomes.find(t, stoppedFinishedEventName)["status"])
}

// TestInterruptedSlotWaitLeavesEarlierPublicationsRecorded: an interrupt that
// ends a wait for the local slot is an interrupt like any other, and the
// completed publications keep their records.
func TestInterruptedSlotWaitLeavesEarlierPublicationsRecorded(t *testing.T) {
	s := newStoppedRelease(t, holdLater)
	proc := s.repo.StartRelease()
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(s.started)
		return err == nil && strings.TrimSpace(string(data)) != ""
	}, stoppedStartTimeout, stoppedStartPollInterval, "no later build started")
	proc.Signal(os.Interrupt)
	stopped := proc.Wait()
	s.requirePublishedAreRecorded(t, stopped)
	assert.Equal(t, "interrupted", s.outcomes.find(t, stoppedFinishedEventName)["status"])
	assert.False(t, isWarned(stopped.Events, stoppedRecordingLogText), "the interrupt is reported once")
	s.requireRestReleasesOnce(t)
}

// TestKilledReleaseSettlesSelfRecordedAndPendingReceiptsTogether: a package
// whose publish stage runs `dispat commit --tag --push` has its tag on the
// remote before the run writes its receipt. A run killed before finalize
// leaves that tag beside its receipt, and a sibling with a receipt alone. The
// next run removes the first receipt, records the sibling from the second
// (W246), and releases what remains without a second upload.
func TestKilledReleaseSettlesSelfRecordedAndPendingReceiptsTogether(t *testing.T) {
	s := newStoppedRelease(t, failLater)
	require.NoError(t, os.Remove(s.marker))
	s.recordCoreItself()

	s.registry.killDuring(t, "docs")
	killed := s.repo.Release()
	output := "stdout:\n" + killed.Stdout + "\nstderr:\n" + killed.Stderr
	require.NotZero(t, killed.Code, output)
	before := remoteRefs(t, s.repo, s.remote)
	require.Contains(t, before, "refs/tags/core@0.1.0", output)
	require.NotContains(t, before, "refs/tags/cli@0.1.0", output)
	require.Subset(t, receiptsOn(before), []string{"cli@0.1.0", "core@0.1.0"}, output)

	useFreshMachine(t)
	tagPushes := harness.NewGitFault(t, harness.GitFault{Pattern: "*push*refs/tags/core@0.1.0*", Nth: receiptCountingNth})
	next := harness.Clone(t, s.remote).CommandEnv(tagPushes.Env(), "release")
	require.Zero(t, next.Code, "stdout:\n%s\nstderr:\n%s", next.Stdout, next.Stderr)
	assert.Zero(t, tagPushes.Matches(), "a finished release tag is not written again")
	assert.True(t, harness.IsCodePresentForPackage(next.Events, "W246", "cli"), "stdout:\n%s", next.Stdout)
	assert.False(t, harness.IsCodePresentForPackage(next.Events, "W246", "core"), "core was recorded already")
	removals := slices.DeleteFunc(slices.Clone(next.Events), func(event harness.Event) bool {
		return !isWarned([]harness.Event{event}, receiptRemovedLogText)
	})
	require.Len(t, removals, 1, "one warning per removed receipt\nstdout:\n%s", next.Stdout)
	assert.Equal(t, "core@0.1.0", removals[0].Str("tag"))
	assert.Contains(t, removals[0].Str("message"), "dispat github --since all")
	after := remoteRefs(t, s.repo, s.remote)
	assert.Equal(t, before["refs/tags/core@0.1.0"], after["refs/tags/core@0.1.0"], "the tag was not rewritten")
	assert.Empty(t, receiptsOn(after))
	for _, name := range []string{"cli", "core", "docs", "wiki"} {
		assert.Contains(t, after, "refs/tags/"+name+"@0.1.0")
		assert.Equal(t, 1, s.registry.uploads(t, name+"@0.1.0"), name)
	}
}

// TestStoppedDistributedReleaseRecordsWhatPublished: the first node of a
// distributed run that can no longer write its coordination ledger stops the
// task graph. The publication it completed before that is a fact of the source
// repository, and it is recorded there while the unsettled coordination state
// stays for reconciliation.
func TestStoppedDistributedReleaseRecordsWhatPublished(t *testing.T) {
	useFreshMachine(t)
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.IsBuildWaitingPublish = models.StageRelationOf(true)
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true}
	})
	rig.commitTo("everything moved", "assets", "docs", "ui")
	rig.repo.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: "*push*dispat-ledger-*",
		ArmAfter: "*push*refs/dispat/receipts/assets@*", Onward: true, Nth: 1})
	res := rig.repo.CommandEnv(append(rig.env(), fault.Env()...), "release", "--return-endpoint", rig.returnURL)
	stopAll(t, workers)

	require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.Equal(t, 1, fault.Matches(), "the ledger write after the publication failed")
	require.NotEmpty(t, remoteRecord(t, rig.origin, "assets@1.1.0"), "stdout:\n%s", res.Stdout)
	refs := remoteRefs(t, rig.repo, rig.origin)
	assert.Empty(t, receiptsOn(refs), "the record replaced the receipt")
	assert.True(t, isWarned(executionEvents(res), unsettledRecordingLogText), "stdout:\n%s", res.Stdout)
	assert.NotContains(t, refs, "refs/tags/ui@1.1.0")
	assert.Equal(t, "chore(release): assets@1.1.0",
		rig.repo.Git("log", "-1", "--format=%s", refs["refs/heads/"+harness.DefaultBranch]))
	assert.True(t, remoteHoldsLock(t, rig.origin), "the unsettled coordination state keeps the release lock")
}

// TestStoppedDistributedReleaseWithNothingPublishedRecordsNothing: the same
// ledger failure while the first package prepares. The run reports it and
// leaves no commit, tag or receipt behind.
func TestStoppedDistributedReleaseWithNothingPublishedRecordsNothing(t *testing.T) {
	useFreshMachine(t)
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.IsBuildWaitingPublish = models.StageRelationOf(true)
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true}
		cfg.Scripts["arm"] = models.Script{"git rev-parse --verify -q arm-ledger-fault || true"}
		space := cfg.Spaces["libs"]
		space.Flow.BeforeSign = []string{"arm"}
		cfg.Spaces["libs"] = space
	})
	rig.commitTo("everything moved", "assets", "docs", "ui")
	rig.repo.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	head := rig.repo.Git("rev-parse", "HEAD")
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: "*push*dispat-ledger-*",
		ArmAfter: "*arm-ledger-fault*", Onward: true, Nth: 1})
	res := rig.repo.CommandEnv(append(rig.env(), fault.Env()...), "release", "--return-endpoint", rig.returnURL)
	stopAll(t, workers)

	require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.NotZero(t, fault.Matches(), "a ledger write failed after the run started its tasks")
	assert.Contains(t, res.Stdout, "task graph stalled")
	assert.False(t, isWarned(executionEvents(res), unsettledRecordingLogText), "nothing is there to record")
	refs := remoteRefs(t, rig.repo, rig.origin)
	assert.Equal(t, head, refs["refs/heads/"+harness.DefaultBranch])
	assert.Equal(t, head, rig.repo.Git("rev-parse", "HEAD"))
	assert.Empty(t, receiptsOn(refs))
	assert.NotContains(t, refs, "refs/tags/assets@1.1.0")
	assert.False(t, rig.repo.IsTagged("assets@1.1.0"))
}

// TestReceiptBesideALocalOnlyTagIsKept: with release commits, a tag that only
// this checkout holds is no evidence of a finished record, even at the
// receipt's own target. The run says which side lacks the tag, keeps the
// receipt and publishes nothing.
func TestReceiptBesideALocalOnlyTagIsKept(t *testing.T) {
	useFreshMachine(t)
	reg := newFileRegistry(t)
	r, remote := durabilityRepo(t, reg, &models.CommitConfig{Enabled: models.Bool(true), Push: true})
	planned := r.Git("rev-parse", "HEAD")
	writeReceiptByHand(t, r, "core", "0.1.0", planned)
	r.Git("tag", "-a", "-m", "only in this checkout", "core@0.1.0")

	res := r.Release()
	require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Contains(t, res.Stdout, "commit "+planned+", but the remote has no such tag")
	assert.Contains(t, res.Stdout, "verify the tag and push it")
	refs := remoteRefs(t, r, remote)
	assert.Equal(t, []string{"core@0.1.0"}, receiptsOn(refs))
	assert.NotContains(t, refs, "refs/tags/core@0.1.0")
	assert.Zero(t, reg.uploads(t, "core@0.1.0"))
	assert.Zero(t, reg.uploads(t, "ui@0.1.0"))
}

// TestReceiptBesideAMovedLocalTagIsKept: the remote tag names the receipt's
// target and the checkout's own tag does not. With `commit.verify` off nothing
// earlier compares the two, so the settlement itself has to keep the receipt.
func TestReceiptBesideAMovedLocalTagIsKept(t *testing.T) {
	useFreshMachine(t)
	reg := newFileRegistry(t)
	r, remote := durabilityRepo(t, reg, &models.CommitConfig{
		Enabled: models.Bool(true), Push: true, Verify: models.Bool(false),
	})
	planned := r.Git("rev-parse", "HEAD")
	writeReceiptByHand(t, r, "core", "0.1.0", planned)
	r.Git("tag", "-a", "-m", "the finished record", "core@0.1.0")
	r.Git("push", "-q", "origin", "refs/tags/core@0.1.0")
	r.CommitEmpty("chore: a later commit")
	r.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	r.Git("tag", "-f", "-a", "-m", "moved in this checkout", "core@0.1.0")
	moved := r.Git("rev-parse", "HEAD")

	res := r.Release()
	refs := remoteRefs(t, r, remote)
	assert.Equal(t, []string{"core@0.1.0"}, receiptsOn(refs), "stdout:\n%s", res.Stdout)
	assert.NotZero(t, res.Code)
	assert.Contains(t, res.Stdout, "the local tag core@0.1.0 names "+moved)
	assert.Contains(t, res.Stdout, "repair the local tag, or remove refs/dispat/receipts/core@0.1.0")
	assert.Zero(t, reg.uploads(t, "core@0.1.0"))
	assert.Zero(t, reg.uploads(t, "ui@0.1.0"))
}
