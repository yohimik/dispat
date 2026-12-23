// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The first node makes the loose object folders of its own store and of the
// canonical mailbox beside the run, and Close waits for that to end before it
// touches the mailbox.
func TestTheFirstNodeMakesItsObjectFoldersAheadAndCloseWaitsForIt(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	c := &Coordinator{Log: zerolog.Nop()}
	c.makeObjectFoldersAhead(fixture.mailbox)
	require.NotNil(t, c.stopObjectFolders)
	c.objectFolders.Wait()
	for _, store := range []string{fixture.store, fixture.endpoint} {
		for _, folder := range []string{"00", "7f", "ff"} {
			require.DirExists(t, filepath.Join(store, "objects", folder))
		}
	}
	c.stopObjectFoldersAhead()
	require.Nil(t, c.stopObjectFolders)
	c.stopObjectFoldersAhead()
	entries, err := os.ReadDir(filepath.Join(fixture.store, "objects"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(entries), 256)
}
