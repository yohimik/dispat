// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// unreachedPeerMessage is the warning a composition gives a roster peer no
// link reaches.
const unreachedPeerMessage = "W334: roster peer is not part of this run: no fleet link reaches it from this repository, so nothing in it is planned, locked or released; run dispat compute to link it"

// TestWorkspaceLogWarnsAboutARosterPeerNoLinkReaches: started on the unlinked
// side of a one-sided link, the run composes its own repository alone, and
// the peer it leaves out is named at warning level with the command that
// repairs it.
func TestWorkspaceLogWarnsAboutARosterPeerNoLinkReaches(t *testing.T) {
	workspace := &config.Workspace{
		ControlRoot: "/w/sdk",
		Repositories: []config.Repository{{
			Name: "sdk", Root: "/w/sdk", Entry: true, Imported: true,
			Config: &config.File{Repository: "sdk", Repositories: []config.RepositoryLinkConfig{{Name: "api"}}},
		}},
	}

	line := firstLine(logLines(t, workspace), unreachedPeerMessage)

	require.NotNil(t, line, "the peer left out is reported")
	assert.Equal(t, "warn", line["level"])
	assert.Equal(t, "W334", line["code"])
	assert.Equal(t, "api", line["repository"])
	assert.Equal(t, "sdk", line["entry"])
	assert.Equal(t, []any{"sdk"}, line["namedBy"])
}

// TestWorkspaceLogIsQuietWhenEveryRosterPeerIsReached: a fleet whose links
// reach its whole roster gives no such warning.
func TestWorkspaceLogIsQuietWhenEveryRosterPeerIsReached(t *testing.T) {
	roster := func(name, peer string) *config.File {
		return &config.File{Repository: name, Repositories: []config.RepositoryLinkConfig{{Name: peer}}}
	}
	workspace := &config.Workspace{
		ControlRoot: "/w/api",
		Repositories: []config.Repository{
			{Name: "api", Root: "/w/api", Entry: true, Imported: true, Config: roster("api", "sdk"),
				Links: map[string]string{"sdk": ".links/sdk"}},
			{Name: "sdk", Root: "/w/api/.links/sdk", Imported: true, Linker: "api", Config: roster("sdk", "api"),
				Links: map[string]string{"api": ".links/api"}},
		},
	}

	assert.Nil(t, firstLine(logLines(t, workspace), unreachedPeerMessage))
}
