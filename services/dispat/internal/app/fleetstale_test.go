// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// TestBehindRemoteErrorNamesTheRemedyItsCheckoutNeeds: a link checkout is
// refreshed with the fleet command from the entry; any other checkout is its
// operator's branch to update.
func TestBehindRemoteErrorNamesTheRemedyItsCheckoutNeeds(t *testing.T) {
	link := &behindRemoteError{repository: "web", branch: "main", entryRoot: "/w/api"}
	assert.Equal(t, "repository web is behind remote branch main; run `dispat compute --init` in /w/api to bring every fleet link to its branch tip", link.Error())
	entry := &behindRemoteError{repository: "api", branch: "main"}
	assert.Equal(t, "repository api is behind remote branch main; update the checkout before releasing", entry.Error())
	assert.Nil(t, joinStale(nil))
	assert.ErrorContains(t, joinStale([]*behindRemoteError{link, entry}), "repository api is behind")
}

// TestLinkCheckoutOfComparesAPeerWithTheBranchTheFleetStates: commit.branch
// first, then the roster's branch, and nothing for the entry.
func TestLinkCheckoutOfComparesAPeerWithTheBranchTheFleetStates(t *testing.T) {
	api := fleetPeer("api", []string{"sdk", "web"}, map[string]string{"sdk": ".links/sdk", "web": ".links/web"})
	api.Config.Repositories[0].Branch = "release"
	sdk := fleetPeer("sdk", []string{"api"}, map[string]string{"api": ".links/api"})
	sdk.Linker = "api"
	web := fleetPeer("web", []string{"api"}, map[string]string{"api": ".links/api"})
	web.Linker = "api"
	web.Commit = &config.CommitConfig{Branch: "trunk"}
	a := computeFleet(t, api, sdk, web)

	assert.Equal(t, linkCheckout{}, a.linkCheckoutOf(&a.workspace.Repositories[0]), "the entry is the operator's own")
	assert.Equal(t, linkCheckout{branch: "release", entryRoot: "/w/api"}, a.linkCheckoutOf(&a.workspace.Repositories[1]))
	assert.Equal(t, linkCheckout{branch: "trunk", entryRoot: "/w/api"}, a.linkCheckoutOf(&a.workspace.Repositories[2]))
}

// TestJoinStaleNamesEveryCheckoutThatStopsARun: stale checkouts and every
// check that could not be made come back together, none dropped.
func TestJoinStaleNamesEveryCheckoutThatStopsARun(t *testing.T) {
	stale := &behindRemoteError{repository: "web", branch: "main", entryRoot: "/w/api"}
	err := joinStale([]*behindRemoteError{stale}, errors.New("repository sdk: remote unreachable"),
		errors.New("repository app: remote unreachable"))
	require.Error(t, err)
	assert.ErrorContains(t, err, "repository web is behind remote branch main")
	assert.ErrorContains(t, err, "repository sdk: remote unreachable")
	assert.ErrorContains(t, err, "repository app: remote unreachable")
	var behind *behindRemoteError
	assert.ErrorAs(t, err, &behind)
	assert.EqualError(t, joinStale(nil, errors.New("repository sdk: remote unreachable")),
		"repository sdk: remote unreachable")
}
