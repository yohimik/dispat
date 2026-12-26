package app

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/workspaceenv"
)

const (
	nativeAdmissionErrorsPackage    = "lib"
	nativeAdmissionErrorsOwner      = "source"
	nativeAdmissionErrorsOther      = "control"
	nativeAdmissionErrorsVersion    = "1.2.0"
	nativeAdmissionErrorsOIDLength  = 40
	nativeAdmissionErrorsSnapshotID = "E330"
)

func nativeAdmissionErrorsOID(fill string) string {
	return strings.Repeat(fill, nativeAdmissionErrorsOIDLength)
}

// nativeAdmissionErrorsGuard is a guard whose plan releases lib 1.2.0 from
// source, and which lets source and control act for it.
func nativeAdmissionErrorsGuard() (*workspaceSnapshotGuard, *plan.Release) {
	rel := &plan.Release{Pkg: &model.Package{Name: nativeAdmissionErrorsPackage, Repository: nativeAdmissionErrorsOwner},
		Next: ccme.Version{Major: 1, Minor: 2}}
	return &workspaceSnapshotGuard{
		nativePlan: map[string]*plan.Release{nativeAdmissionErrorsPackage: rel},
		nativeOwners: map[string]map[string]bool{nativeAdmissionErrorsPackage: {
			nativeAdmissionErrorsOwner: true, nativeAdmissionErrorsOther: true}},
	}, rel
}

func TestNativeAdmissionErrorsValidateRefusesEveryTransitionOutsideThePlan(t *testing.T) {
	guard, rel := nativeAdmissionErrorsGuard()
	head := nativeAdmissionErrorsOID("1")
	releaseTag := workspaceenv.NativeTagRef{Name: rel.TagName(), Object: nativeAdmissionErrorsOID("2"), Commit: head}
	valid := workspaceenv.NativeTransition{Kind: workspaceenv.NativeTransitionSourceRecord,
		Owner: nativeAdmissionErrorsOwner, Package: nativeAdmissionErrorsPackage, Version: nativeAdmissionErrorsVersion,
		PriorHead: nativeAdmissionErrorsOID("0"), NewHead: head, TagRequested: true,
		Tags: []workspaceenv.NativeTagRef{releaseTag}}
	require.NoError(t, guard.validateNativeTransition(nativeAdmissionErrorsOwner, valid))
	pending := valid
	pending.NewHead, pending.Tags = "", nil
	require.NoError(t, guard.validateNativeTransition(nativeAdmissionErrorsOwner, pending),
		"a pending attempt authorizes no Git state and needs no head")
	tagless := valid
	tagless.TagRequested, tagless.Tags = false, nil
	require.NoError(t, guard.validateNativeTransition(nativeAdmissionErrorsOwner, tagless))

	tests := []struct {
		name   string
		owner  string
		mutate func(*workspaceenv.NativeTransition)
		want   string
	}{
		{"package outside the plan", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) { p.Package = "other" },
			"not in the fixed release plan"},
		{"another version", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) { p.Version = "9.9.9" },
			"not in the fixed release plan"},
		{"owner off the route", "stranger", func(*workspaceenv.NativeTransition) {}, "not in the fixed release plan"},
		{"short prior head", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) { p.PriorHead = "abc" },
			"invalid source or incomplete required push"},
		{"required push incomplete", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) { p.PushRequired = true },
			"invalid source or incomplete required push"},
		{"source record by another owner", nativeAdmissionErrorsOther, func(*workspaceenv.NativeTransition) {},
			"source record names another repository owner"},
		{"settlement requesting a tag", nativeAdmissionErrorsOther, func(p *workspaceenv.NativeTransition) {
			p.Kind = workspaceenv.NativeTransitionLinkSettlement
		}, "fleet link settlement contains tag authority"},
		{"settlement carrying tags", nativeAdmissionErrorsOther, func(p *workspaceenv.NativeTransition) {
			p.Kind, p.TagRequested = workspaceenv.NativeTransitionLinkSettlement, false
		}, "fleet link settlement contains tag authority"},
		{"unknown kind", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) { p.Kind = "rewrite" },
			"unknown operation kind"},
		{"short recorded head", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) { p.NewHead = "abc" },
			"invalid recorded HEAD"},
		{"tagless with tags", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) { p.TagRequested = false },
			"tagless native transition contains tag authority"},
		{"foreign tag", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) {
			p.Tags = []workspaceenv.NativeTagRef{{Name: "foreign", Object: releaseTag.Object, Commit: head}}
		}, "foreign or mismatched tag object"},
		{"release tag marked moving", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) {
			moving := releaseTag
			moving.Moving = true
			p.Tags = []workspaceenv.NativeTagRef{moving}
		}, "foreign or mismatched tag object"},
		{"tag object not an id", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) {
			short := releaseTag
			short.Object = "abc"
			p.Tags = []workspaceenv.NativeTagRef{short}
		}, "foreign or mismatched tag object"},
		{"tag on another commit", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) {
			elsewhere := releaseTag
			elsewhere.Commit = nativeAdmissionErrorsOID("3")
			p.Tags = []workspaceenv.NativeTagRef{elsewhere}
		}, "foreign or mismatched tag object"},
		{"release tag omitted", nativeAdmissionErrorsOwner, func(p *workspaceenv.NativeTransition) { p.Tags = nil },
			"omitted its planned release tag"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			proof := valid
			test.mutate(&proof)
			err := guard.validateNativeTransition(test.owner, proof)
			require.ErrorContains(t, err, nativeAdmissionErrorsSnapshotID)
			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestNativeAdmissionErrorsAddRefsRefusesConflictingExactObjects(t *testing.T) {
	first := workspaceenv.NativeTagRef{Name: "lib@1.2.0", Object: nativeAdmissionErrorsOID("1"), Commit: nativeAdmissionErrorsOID("2")}
	second := first
	second.Object = nativeAdmissionErrorsOID("3")
	exact := map[string]workspaceenv.NativeTagRef{}
	require.NoError(t, addNativeRefs(exact, []workspaceenv.NativeTagRef{first, first}, false), "the same object twice agrees")
	require.ErrorContains(t, addNativeRefs(exact, []workspaceenv.NativeTagRef{second}, false), "conflicting exact objects for tag lib@1.2.0")
	require.ErrorContains(t, addNativeRefs(exact, []workspaceenv.NativeTagRef{second}, true), "conflicting exact objects",
		"an ordered step may move only a moving alias")
	require.ErrorContains(t, addNativeMap(exact, map[string]workspaceenv.NativeTagRef{second.Name: second}, true),
		"conflicting exact objects")
	require.Equal(t, first, exact[first.Name], "a refused conflict keeps the admitted object")
	moving := second
	moving.Moving = true
	require.NoError(t, addNativeRefs(exact, []workspaceenv.NativeTagRef{moving}, true))
	require.Equal(t, moving, exact[first.Name])
}

func TestNativeAdmissionErrorsWithoutPinsAdmitsNothing(t *testing.T) {
	guard, _ := nativeAdmissionErrorsGuard()
	result, err := guard.nativeAdmission(t.Context(), &repositoryRecord{}, nativeAdmissionErrorsOID("1"))
	require.NoError(t, err)
	require.False(t, result.headReached)
	require.Empty(t, result.exact)

	var pins *workspacePins
	records, err := pins.nativeTransitions(nativeAdmissionErrorsOwner)
	require.NoError(t, err)
	require.Empty(t, records)
	_, found, err := pins.nativeTransition(nativeAdmissionErrorsOwner, "token")
	require.NoError(t, err)
	require.False(t, found)
	revision, err := pins.nativeRevision(nativeAdmissionErrorsOwner)
	require.NoError(t, err)
	require.False(t, revision.Exists)
	require.Empty(t, pins.nativeScope().Root)
}

// nativeAdmissionErrorsStep is one completed native transition from prior to
// next, tagged with object as the release tag when object is set.
type nativeAdmissionErrorsStep struct {
	prior, next, object string
}

func TestNativeAdmissionErrorsRefusesAnInconsistentTransitionHistory(t *testing.T) {
	tests := []struct {
		name string
		// steps and head may name "A" (the accepted HEAD), "B" and "C" (two
		// real descendants of it) or a literal object id.
		steps []nativeAdmissionErrorsStep
		head  string
		want  string
	}{
		{"same-head records disagree on the tag", []nativeAdmissionErrorsStep{
			{"A", "A", nativeAdmissionErrorsOID("1")}, {"A", "A", nativeAdmissionErrorsOID("2")}},
			"A", "conflicting exact objects"},
		{"live head behind a completed step", []nativeAdmissionErrorsStep{{"A", "B", ""}},
			"A", "live HEAD reverted behind a completed native transition"},
		{"two steps from one head", []nativeAdmissionErrorsStep{{"A", "B", ""}, {"A", "C", ""}},
			"C", "native transitions fork from one accepted HEAD"},
		{"step to an unknown commit", []nativeAdmissionErrorsStep{{"A", nativeAdmissionErrorsOID("f"), ""}},
			"B", "not a forward source-history step"},
		{"steps that come back", []nativeAdmissionErrorsStep{{"A", "B", ""}, {"B", "C", ""}, {"C", "B", ""}},
			nativeAdmissionErrorsOID("e"), "native transitions form a HEAD cycle"},
		{"forward step retags an admitted tag", []nativeAdmissionErrorsStep{
			{"A", "A", nativeAdmissionErrorsOID("1")}, {"A", "B", nativeAdmissionErrorsOID("2")}},
			"B", "conflicting exact objects"},
		{"same-head record after a step retags", []nativeAdmissionErrorsStep{
			{"A", "B", nativeAdmissionErrorsOID("1")}, {"B", "B", nativeAdmissionErrorsOID("2")}},
			"B", "conflicting exact objects"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			w, rel, scope := nativeAdmissionFixture(t)
			source := w.byName[nativeAdmissionErrorsOwner]
			names := map[string]string{"A": source.expectedHead}
			recordGit(t, source.repo.Root, "commit", "--allow-empty", "-qm", "fix(lib): first native step")
			names["B"] = recordGit(t, source.repo.Root, "rev-parse", "HEAD")
			recordGit(t, source.repo.Root, "commit", "--allow-empty", "-qm", "fix(lib): second native step")
			names["C"] = recordGit(t, source.repo.Root, "rev-parse", "HEAD")
			resolve := func(name string) string {
				if oid, ok := names[name]; ok {
					return oid
				}
				return name
			}
			for _, step := range test.steps {
				proof := nativeTransitionFor(nativeTransitionSpec{release: rel, owner: nativeAdmissionErrorsOwner,
					priorHead: resolve(step.prior), tagRequested: step.object != ""})
				proof.Kind = workspaceenv.NativeTransitionSourceRecord
				token, err := workspaceenv.BeginNativeTransition(scope, proof)
				require.NoError(t, err)
				proof.NewHead = resolve(step.next)
				if step.object != "" {
					proof.Tags = []workspaceenv.NativeTagRef{{Name: rel.TagName(), Object: step.object, Commit: proof.NewHead}}
				}
				require.NoError(t, workspaceenv.CompleteNativeTransition(scope, token, proof))
			}
			result, err := w.snapshot.nativeAdmission(t.Context(), source, resolve(test.head))
			require.ErrorContains(t, err, nativeAdmissionErrorsSnapshotID)
			require.ErrorContains(t, err, test.want)
			require.False(t, result.headReached)
			require.Equal(t, names["A"], source.expectedHead, "a refused history never widens the accepted HEAD")
		})
	}
}
