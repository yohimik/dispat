// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// crossRepositoryEdge is api-pkg depending on sdk-pkg, declared in api's
// own configuration, as a fresh fleet states it before any link exists.
func crossRepositoryEdge() []config.DeclaredDependency {
	return []config.DeclaredDependency{{
		DependencyConfig: config.DependencyConfig{Consumer: "api-pkg", Provider: "sdk-pkg", Kind: "dependencies"},
		Source:           config.DepSource{KeyPath: []string{"dependencies"}, Index: -1},
	}}
}

// TestDiffEdgesKeepsAProviderAnUnlinkedRosterPeerMayHold: on a fresh fleet the
// provider lives in a roster peer this checkout cannot read yet, so its
// absence proves nothing and no removal is proposed.
func TestDiffEdgesKeepsAProviderAnUnlinkedRosterPeerMayHold(t *testing.T) {
	a := computeFleet(t, fleetPeer("api", []string{"sdk"}, nil))
	present := map[string]bool{"api-pkg": true}

	sugs := a.diffEdges(nil, present, present, crossRepositoryEdge())

	assert.Empty(t, sugs, "a provider of a peer not yet composed is not proved gone")
	assert.Equal(t, []string{"sdk"}, a.uncomposedRosterPeers())
}

// TestDiffEdgesRemovesAProviderOnceEveryRosterPeerIsComposed: with the whole
// roster composed, a provider nobody holds is gone, and the removal is
// proposed as it always was.
func TestDiffEdgesRemovesAProviderOnceEveryRosterPeerIsComposed(t *testing.T) {
	a := computeFleet(t,
		fleetPeer("api", []string{"sdk"}, map[string]string{"sdk": ".links/sdk"}),
		fleetPeer("sdk", []string{"api"}, map[string]string{"api": ".links/api"}))
	present := map[string]bool{"api-pkg": true}

	sugs := a.diffEdges(nil, present, present, crossRepositoryEdge())

	require.Len(t, sugs, 1)
	assert.Equal(t, actionRemove, sugs[0].action)
	assert.Contains(t, sugs[0].detail, `package "sdk-pkg" no longer exists`)
	assert.Empty(t, a.uncomposedRosterPeers())
}

// TestUncomposedRosterPeersIsEmptyOutsideALinkedFleet: a single repository
// has no roster, so nothing can hide a provider from it.
func TestUncomposedRosterPeersIsEmptyOutsideALinkedFleet(t *testing.T) {
	a := computeFleet(t)
	a.workspace = nil

	assert.Empty(t, a.uncomposedRosterPeers())
}
