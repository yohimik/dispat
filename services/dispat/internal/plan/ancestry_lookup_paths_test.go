package plan

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/globx"
)

const (
	ancestrySourceName     = "source"
	ancestryPeerName       = "peer"
	ancestryControlName    = "control"
	ancestryLinkPath       = ".links/source"
	ancestryPriorID        = "prior"
	ancestryHeadID         = "head"
	ancestryIntermediateID = "middle"
	ancestryFirstIndex     = 0
	ancestryLinkCount      = 1
	ancestryLookupCount    = 2
	ancestryLinkedState    = true
	ancestryErrorText      = "plan: ancestry query failed"
)

type unavailableAncestry struct {
	*fakeGit
	failure error
	queries int
}

func (g *unavailableAncestry) IsAncestor(context.Context, string, string) (bool, error) {
	g.queries++
	return false, g.failure
}

func TestAncestryWithoutGitFallsBackOncePerRepository(t *testing.T) {
	git := &unavailableAncestry{fakeGit: newFakeGit(), failure: gitx.ErrNoAncestry}
	cp := computation{git: git, ctx: t.Context(), linked: ancestryLinkedState, ancNoGit: map[string]bool{}, parents: map[string][]string{}}
	for _, repo := range []string{ancestrySourceName, ancestryPeerName} {
		prior, head, middle := historyKey(repo, ancestryPriorID), historyKey(repo, ancestryHeadID), historyKey(repo, ancestryIntermediateID)
		cp.parents[head] = []string{middle}
		cp.parents[middle] = []string{prior}
		require.True(t, cp.ancestorLookup(prior, head))
		require.False(t, cp.ancestorLookup(head, prior))
	}
	require.Equal(t, ancestryLookupCount, git.queries)
	require.NoError(t, cp.ancestryFailed())
}

func TestAncestryLookupRetainsTheFirstGitFailure(t *testing.T) {
	git := &unavailableAncestry{fakeGit: newFakeGit(), failure: assert.AnError}
	cp := computation{git: git, ctx: t.Context(), ancNoGit: map[string]bool{}}
	require.False(t, cp.ancestorLookup(ancestryPriorID, ancestryHeadID))
	git.failure = gitx.ErrNoAncestry
	require.False(t, cp.ancestorLookup(ancestryHeadID, ancestryPriorID))
	require.ErrorContains(t, cp.ancestryFailed(), ancestryErrorText)
	require.ErrorIs(t, cp.ancestryFailed(), assert.AnError)
	require.Equal(t, ancestryLinkCount, git.queries)
}

func TestAncestryAcrossRepositoriesAsksTheControlSnapshot(t *testing.T) {
	source := historyKey(ancestrySourceName, ancestryPriorID)
	control := historyKey(ancestryControlName, ancestryHeadID)
	cp := computation{controlRepo: ancestryControlName,
		histories:        map[string]RepositoryHistory{globx.Fold(ancestrySourceName): {Name: ancestrySourceName, Path: ancestryLinkPath}},
		controlPathIndex: map[string]int{ancestryLinkPath: ancestryFirstIndex}, controlPathCount: ancestryLinkCount,
		controlStates: map[string]*controlGitlinkState{ancestryHeadID: {links: updatePersistentLink(nil, ancestryFirstIndex, ancestryLinkCount, ancestryFirstIndex, ancestryPriorID)}}}
	require.False(t, cp.ancestorLookup(source, historyKey(ancestryPeerName, ancestryHeadID)))
	require.True(t, cp.ancestorLookup(source, control))
	delete(cp.controlStates, ancestryHeadID)
	require.False(t, cp.ancestorLookup(source, control))
}
