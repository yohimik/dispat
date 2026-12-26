// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"sort"

	"github.com/yohimik/dispat/services/dispat/internal/globx"
)

// UnreachedPeer is a roster member a linked composition did not reach, which
// is reported as W334: some composed repository names it, and no fleet link
// from this entry leads to it, so nothing in it is planned, locked or
// released by this run.
type UnreachedPeer struct {
	Name string
	// NamedBy lists the composed repositories whose roster names the peer.
	NamedBy []string
}

// UnreachedRosterPeers answers the roster members a linked composition left
// out, in folded-identity order. A peer the run excluded through
// repositoryOverrides is not one of them, and neither is one a link finding
// already names: that finding is the more exact report. Outside a linked
// fleet every participant is composed and the answer is empty.
func (w *Workspace) UnreachedRosterPeers() []UnreachedPeer {
	if !w.IsLinked() {
		return nil
	}
	accounted := make(map[string]bool, len(w.Repositories))
	for i := range w.Repositories {
		accounted[globx.Fold(w.Repositories[i].Name)] = true
	}
	for _, repository := range w.DisabledRepositories() {
		accounted[globx.Fold(repository.Name)] = true
	}
	for _, finding := range w.LinkFindings() {
		accounted[globx.Fold(finding.Peer)] = true
	}
	byFold := map[string]*UnreachedPeer{}
	for i := range w.Repositories {
		repository := &w.Repositories[i]
		if repository.Config == nil {
			continue
		}
		for _, entry := range repository.Config.Repositories {
			key := globx.Fold(entry.Name)
			if accounted[key] {
				continue
			}
			peer, seen := byFold[key]
			if !seen {
				peer = &UnreachedPeer{Name: entry.Name}
				byFold[key] = peer
			}
			peer.NamedBy = append(peer.NamedBy, repository.Name)
		}
	}
	peers := make([]UnreachedPeer, 0, len(byFold))
	for _, peer := range byFold {
		peers = append(peers, *peer)
	}
	sort.Slice(peers, func(i, j int) bool { return globx.Fold(peers[i].Name) < globx.Fold(peers[j].Name) })
	return peers
}
