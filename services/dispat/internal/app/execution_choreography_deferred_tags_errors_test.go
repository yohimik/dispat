package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	deferredTagsErrorsRemote    = "origin"
	deferredTagsErrorsBranch    = "main"
	deferredTagsErrorsLightTag  = "light@1.0.0"
	deferredTagsErrorsWrongTag  = "wrong@1.0.0"
	deferredTagsErrorsAbsentTag = "absent@1.0.0"
)

// deferredTagsErrorsRepo is a repository on main with one pushed commit
// head, an annotated release tag pushed with it, an annotated tag with a
// foreign message, a lightweight tag, and a later local-only commit.
type deferredTagsErrorsRepo struct {
	app       *App
	rel       *plan.Release
	tag       string
	object    string
	unpushed  string
	head      string
	localOnly string
}

func deferredTagsErrorsFixture(t *testing.T) deferredTagsErrorsRepo {
	t.Helper()
	root, bare := t.TempDir(), t.TempDir()
	fixtureGit(t, bare, "init", "-q", "--bare")
	fixtureGit(t, root, "init", "-q", "-b", deferredTagsErrorsBranch)
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "commit", "-q", "--allow-empty", "-m", "fix(core): first")
	rel := &plan.Release{Pkg: &model.Package{Name: "core"}, Next: ccme.Version{Major: 1}}
	tag := rel.TagName()
	fixtureGit(t, root, "tag", "-a", tag, "-m", "release "+tag)
	fixtureGit(t, root, "tag", "-a", deferredTagsErrorsWrongTag, "-m", "something else")
	fixtureGit(t, root, "tag", deferredTagsErrorsLightTag)
	fixtureGit(t, root, "remote", "add", deferredTagsErrorsRemote, bare)
	fixtureGit(t, root, "push", "-q", deferredTagsErrorsRemote, deferredTagsErrorsBranch, tag)
	head := recordGit(t, root, "rev-parse", "HEAD")
	object := recordGit(t, root, "rev-parse", "refs/tags/"+tag)
	unpushed := recordGit(t, root, "rev-parse", "refs/tags/"+deferredTagsErrorsWrongTag)
	fixtureGit(t, root, "commit", "-q", "--allow-empty", "-m", "fix(core): local only")
	localOnly := recordGit(t, root, "rev-parse", "HEAD")
	a := newTestApp(root, &config.File{}, zerolog.Nop())
	return deferredTagsErrorsRepo{app: a, rel: rel, tag: tag, object: object, unpushed: unpushed, head: head, localOnly: localOnly}
}

func TestDeferredTagsErrorsInventoryRefusesEveryIntentTheRepositoryDoesNotProve(t *testing.T) {
	repo := deferredTagsErrorsFixture(t)
	run := runJournalErrorsRun("a")
	exact := firstRunDeferredTag{Tag: repo.tag, Target: repo.head, Object: repo.object}
	pushed := exact
	pushed.ReceiptObject, pushed.ReceiptCommit = runJournalErrorsOID("1"), runJournalErrorsOID("2")
	pushed.Branch, pushed.BranchHead = deferredTagsErrorsBranch, repo.head
	lock := release.PreparedLockIdentity{Run: run, Remote: deferredTagsErrorsRemote}
	identityOf := func(intents ...firstRunDeferredTag) firstRunIdentity {
		identity := firstRunIdentity{Run: run, DeferredTags: map[string]firstRunDeferredTag{},
			PreparedLocks: map[string]release.PreparedLockIdentity{deferredTagSingleRepositoryKey: lock}}
		for _, intent := range intents {
			identity.DeferredTags[intent.Tag] = intent
		}
		return identity
	}
	with := func(intent firstRunDeferredTag, mutate func(*firstRunDeferredTag)) firstRunDeferredTag {
		mutate(&intent)
		return intent
	}
	require.NoError(t, repo.app.verifyDeferredTagInventory(t.Context(), deferredTagInventoryCheck{
		Identity: identityOf(exact), Expected: map[string]bool{repo.tag: true}, RequireSnapshot: true}))
	require.NoError(t, repo.app.verifyDeferredTagInventory(t.Context(), deferredTagInventoryCheck{
		Identity: identityOf(pushed), Push: true}))
	require.NoError(t, repo.app.verifyDeferredTagInventory(t.Context(), deferredTagInventoryCheck{
		Identity: identityOf(with(exact, func(i *firstRunDeferredTag) { i.Object = "" }))}),
		"an annotated release tag proves the crash cut before its object was journaled")

	noLock := identityOf(pushed)
	noLock.PreparedLocks = nil
	tests := []struct {
		name  string
		check deferredTagInventoryCheck
		want  string
	}{
		{"fewer outcomes than intents", deferredTagInventoryCheck{Identity: identityOf(exact), Expected: map[string]bool{}},
			deferredTagOutcomeSetMismatchError},
		{"pushed without a prepared destination", deferredTagInventoryCheck{Identity: noLock, Push: true},
			deferredTagMissingDestinationError},
		{"intent without a signed task", deferredTagInventoryCheck{Identity: identityOf(exact),
			Expected: map[string]bool{"other@1.0.0": true}}, "has no signed successful task"},
		{"intent without a target", deferredTagInventoryCheck{
			Identity: identityOf(with(exact, func(i *firstRunDeferredTag) { i.Target = "" }))}, "has no complete protected native intent"},
		{"snapshot required but no object", deferredTagInventoryCheck{RequireSnapshot: true,
			Identity: identityOf(with(exact, func(i *firstRunDeferredTag) { i.Object = "" }))}, "has no complete protected native intent"},
		{"tag absent", deferredTagInventoryCheck{
			Identity: identityOf(with(exact, func(i *firstRunDeferredTag) { i.Tag = deferredTagsErrorsAbsentTag }))},
			"reading deferred release tag " + deferredTagsErrorsAbsentTag + " object"},
		{"another object", deferredTagInventoryCheck{
			Identity: identityOf(with(exact, func(i *firstRunDeferredTag) { i.Object = runJournalErrorsOID("3") }))},
			"object differs from protected intent"},
		{"another target", deferredTagInventoryCheck{
			Identity: identityOf(with(exact, func(i *firstRunDeferredTag) { i.Target = repo.localOnly }))},
			"differs from protected target"},
		{"lightweight tag without an object", deferredTagInventoryCheck{
			Identity: identityOf(firstRunDeferredTag{Tag: deferredTagsErrorsLightTag, Target: repo.head})},
			"has no annotated object after pre-tag intent"},
		{"annotated tag of another release", deferredTagInventoryCheck{
			Identity: identityOf(firstRunDeferredTag{Tag: deferredTagsErrorsWrongTag, Target: repo.head})},
			"message differs from its prepared release identity"},
		{"pushed without receipt identity", deferredTagInventoryCheck{Push: true, Identity: identityOf(exact)},
			"has no prepared receipt and branch identity"},
		{"pushed tag absent from the remote", deferredTagInventoryCheck{Push: true,
			Identity: identityOf(with(pushed, func(i *firstRunDeferredTag) {
				i.Tag, i.Object = deferredTagsErrorsWrongTag, repo.unpushed
			}))}, "differs from exact local object and target"},
		{"remote branch without the release head", deferredTagInventoryCheck{Push: true,
			Identity: identityOf(with(pushed, func(i *firstRunDeferredTag) { i.BranchHead = repo.localOnly }))},
			"branch no longer contains prepared release head " + repo.localOnly},
		{"local tag naming a pushed receipt", deferredTagInventoryCheck{Identity: identityOf(pushed)},
			"unexpectedly names a pushed receipt or branch"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorContains(t, repo.app.verifyDeferredTagInventory(t.Context(), test.check), test.want)
		})
	}
}

func TestDeferredTagsErrorsRecordObjectRefusesWithoutAnExactProtectedTarget(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	repo := deferredTagsErrorsFixture(t)
	require.NoError(t, repo.app.recordDeferredTagObject(t.Context(), repo.rel), "no journal records nothing")

	journal, identity, _ := runJournalErrorsOpen(t)
	repo.app.returnJournal = journal
	require.ErrorContains(t, repo.app.recordDeferredTagObject(t.Context(), repo.rel), "has no protected target intent")

	require.NoError(t, journal.expectDeferredTag(repo.tag))
	require.NoError(t, journal.expectDeferredTag(deferredTagsErrorsAbsentTag))
	require.NoError(t, journal.prepareDeferredTags(map[string]firstRunDeferredTag{
		repo.tag:                    {Tag: repo.tag, Target: repo.localOnly},
		deferredTagsErrorsAbsentTag: {Tag: deferredTagsErrorsAbsentTag, Target: repo.head},
	}))
	require.ErrorContains(t, repo.app.recordDeferredTagObject(t.Context(), repo.rel), "target differs from protected intent")
	absent := &plan.Release{Pkg: &model.Package{Name: "absent"}, Next: ccme.Version{Major: 1}}
	require.Equal(t, deferredTagsErrorsAbsentTag, absent.TagName())
	require.ErrorContains(t, repo.app.recordDeferredTagObject(t.Context(), absent),
		"reading deferred release tag "+deferredTagsErrorsAbsentTag+" object")
	loaded, err := journal.read()
	require.NoError(t, err)
	require.Empty(t, loaded.DeferredTags[repo.tag].Object, "a refused observation is never journaled")
	require.Equal(t, identity.Run, loaded.Run)

	require.NoError(t, os.Remove(filepath.Join(journal.dir, firstRunJournalIdentityFileName)))
	require.ErrorIs(t, repo.app.recordDeferredTagObject(t.Context(), repo.rel), os.ErrNotExist)
}
