// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// linkedRepository is one composed peer of a linked workspace, with the
// roster its configuration states.
func linkedRepository(name string, entry bool, roster ...string) Repository {
	cfg := &File{Repository: name}
	for _, peer := range roster {
		cfg.Repositories = append(cfg.Repositories, RepositoryLinkConfig{Name: peer})
	}
	return Repository{Name: name, Config: cfg, Imported: true, Entry: entry}
}

// TestUnreachedRosterPeersNamesWhatNoLinkReaches: a peer some roster names
// and the walk never entered is reported once, with every roster naming it.
func TestUnreachedRosterPeersNamesWhatNoLinkReaches(t *testing.T) {
	workspace := &Workspace{Repositories: []Repository{
		linkedRepository("sdk", true, "api", "web"),
		linkedRepository("web", false, "API", "sdk"),
	}}

	assert.Equal(t, []UnreachedPeer{{Name: "api", NamedBy: []string{"sdk", "web"}}},
		workspace.UnreachedRosterPeers())
}

// TestUnreachedRosterPeersLeavesOutWhatIsAlreadyAccountedFor: a composed
// peer, one the run excluded and one a link finding already names are not
// reported again.
func TestUnreachedRosterPeersLeavesOutWhatIsAlreadyAccountedFor(t *testing.T) {
	workspace := &Workspace{
		Repositories: []Repository{
			linkedRepository("api", true, "sdk", "web", "docs"),
			linkedRepository("sdk", false, "api", "web", "docs"),
		},
		Findings: []LinkFinding{{Code: DiagnosticRepositoryInvalid, Repository: "api", Peer: "docs"}},
	}
	workspace.disabled = []DisabledRepository{{Name: "web"}}

	assert.Empty(t, workspace.UnreachedRosterPeers())
}

// TestUnreachedRosterPeersIsEmptyOutsideALinkedFleet: a single repository and
// a control fleet have no roster to fall short of.
func TestUnreachedRosterPeersIsEmptyOutsideALinkedFleet(t *testing.T) {
	var none *Workspace
	assert.Empty(t, none.UnreachedRosterPeers())
	control := &Workspace{Repositories: []Repository{{Name: ControlRepository, Control: true, Entry: true}}}
	assert.Empty(t, control.UnreachedRosterPeers())
}
