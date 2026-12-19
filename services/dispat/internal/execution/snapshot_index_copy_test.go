// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestIndexCopyHoldsOneIndexWithItsTime: the copy of the index carries the
// time of the bytes it holds. An index git replaces by renaming a new file
// over it while it is copied leaves the copy the old index's bytes with the
// old index's time; one rewritten in place between the reading of its time
// and its bytes is reported changed, so the copy is taken again, since the
// rewritten bytes under the time read before them would make a racily clean
// entry look older than its index.
func TestIndexCopyHoldsOneIndexWithItsTime(t *testing.T) {
	written := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	rewritten := written.Add(time.Second)
	for _, tc := range []struct {
		name      string
		rewrite   func(t *testing.T, real string)
		isChanged bool
	}{
		{name: "left alone", rewrite: func(*testing.T, string) {}},
		{name: "replaced by a rename", rewrite: func(t *testing.T, real string) {
			next := real + ".lock"
			require.NoError(t, os.WriteFile(next, []byte("new index"), 0o644))
			require.NoError(t, os.Chtimes(next, rewritten, rewritten))
			require.NoError(t, os.Rename(next, real))
		}},
		{name: "rewritten in place", isChanged: true, rewrite: func(t *testing.T, real string) {
			require.NoError(t, os.WriteFile(real, []byte("new index"), 0o644))
			require.NoError(t, os.Chtimes(real, rewritten, rewritten))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			folder := t.TempDir()
			real, path := filepath.Join(folder, "index"), filepath.Join(folder, "copy")
			require.NoError(t, os.WriteFile(real, []byte("old index"), 0o644))
			require.NoError(t, os.Chtimes(real, written, written))

			isChanged, err := copyIndexOnce(real, path, func() { tc.rewrite(t, real) })

			require.NoError(t, err)
			assert.Equal(t, tc.isChanged, isChanged)
			if tc.isChanged {
				return
			}
			content, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, "old index", string(content))
			info, err := os.Stat(path)
			require.NoError(t, err)
			assert.True(t, info.ModTime().Equal(written), "the copy's time %s is the old index's", info.ModTime())
		})
	}
}
