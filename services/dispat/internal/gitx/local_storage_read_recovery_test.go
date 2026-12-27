// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalHeadsStayUnavailableUntilTheCurrentRepositorySettingsCanBeRead(t *testing.T) {
	ctx := t.Context()
	f := newWriteFixture(t)
	const branch = "storage-recovery"
	const ref = "refs/heads/" + branch
	f.seed(t, map[string]string{ref: f.first})
	remote, reason, _ := openLocalRemote(ctx, &LocalGitx{Dir: f.root}, f.bare)
	require.NotNil(t, remote, reason)
	expect := []RemoteHead{{Name: branch, OID: f.first}}
	heads, err := remote.listHeads(ctx, ref)
	require.NoError(t, err)
	require.Equal(t, expect, heads)

	configs := []struct{ name, path, reason string }{
		{"checkout settings", filepath.Join(f.root, ".git", "config"), "this checkout could not be described"},
		{"remote settings", filepath.Join(f.bare, "config"), "reading the settings of"},
	}
	for _, cfg := range configs {
		t.Run(cfg.name, func(t *testing.T) {
			config := cfg.path
			original, err := os.ReadFile(config)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, os.WriteFile(config, original, 0o644)) })
			require.NoError(t, os.WriteFile(config, []byte("[incomplete-section"), 0o644))

			heads, err := remote.listHeads(ctx, ref)
			require.ErrorContains(t, err, cfg.reason)
			require.Empty(t, heads)
			heads, err = remote.listHeadsExact(ctx, []string{ref})
			require.ErrorContains(t, err, cfg.reason)
			require.Empty(t, heads)

			require.NoError(t, os.WriteFile(config, original, 0o644))
			heads, err = remote.listHeadsExact(ctx, []string{ref})
			require.NoError(t, err)
			require.Equal(t, expect, heads)
		})
	}
}

func TestLocalHeadListingsNeverReturnPartialResultsAfterDamage(t *testing.T) {
	root, _ := initRepo(t)
	commit := revParseHead(t, root)
	const branch = "storage-review"
	const ref = "refs/heads/" + branch
	row := strings.Join([]string{commit, "commit", ref}, localRemoteListingFieldSeparator)
	tag := strings.Join([]string{commit, "commit", "refs/tags/" + branch}, localRemoteListingFieldSeparator)
	chunks := []string{tag + "\n" + row[:len(commit)/2], row[len(commit)/2:] + "\n"}

	t.Run("a complete ref split across writes", func(t *testing.T) {
		listing := &localHeadListing{patterns: []string{branch}, scanner: &remoteHeadScanner{}}
		for _, chunk := range chunks {
			n, err := io.WriteString(listing, chunk)
			require.NoError(t, err)
			require.Equal(t, len(chunk), n)
		}
		heads, err := completeLocalHeadListing(listing, nil, root, "list storage heads")
		require.NoError(t, err)
		require.Equal(t, []RemoteHead{{Name: branch, OID: commit}}, heads)
	})
	for _, tc := range []struct {
		name, tail, message string
		wantLimit           bool
	}{
		{name: "unterminated ref", tail: row, message: localRemoteMidEntryErrorText},
		{name: "malformed ref", tail: "invalid\n", message: localRemoteMalformedEntryText},
		{name: "oversized pending ref", tail: strings.Repeat("x", MaxTreeEntryBytes+1), wantLimit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listing := &localHeadListing{patterns: []string{branch}, scanner: &remoteHeadScanner{}}
			_, err := io.WriteString(listing, row+"\n")
			require.NoError(t, err)
			_, writeErr := io.WriteString(listing, tc.tail)
			heads, err := completeLocalHeadListing(listing, writeErr, root, "list storage heads")
			require.Empty(t, heads)
			if tc.wantLimit {
				require.ErrorIs(t, err, ErrTransportLimit)
			} else {
				require.ErrorContains(t, err, tc.message)
			}
		})
	}
}

func TestWholeObjectCopyRefusesToResumeAfterAnIncompleteObject(t *testing.T) {
	const body = "data"
	oid := malformedTreeTestBlobID
	header := oid + " blob 4\n"
	good := header + body + "\n"
	for _, tc := range []struct {
		name, frame, message string
		err                  error
	}{
		{name: "partial body", frame: header + "da", message: "reading the 4 bytes of " + oid, err: io.ErrUnexpectedEOF},
		{name: "missing newline", frame: header + body, message: "has no terminating newline"},
		{name: "wrong newline", frame: header + body + "!", message: "has no terminating newline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := malformedTreeTestReader(good + tc.frame)
			kind, data, err := reader.readWholeObject(oid, 4)
			require.NoError(t, err)
			require.Equal(t, "blob", kind)
			require.Equal(t, body, string(data))
			kind, data, err = reader.readWholeObject(oid, 4)
			require.ErrorContains(t, err, tc.message)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			}
			require.Empty(t, kind)
			require.Empty(t, data)
			_, data, err = reader.readWholeObject(oid, 4)
			require.ErrorIs(t, err, ErrTransportLimit)
			require.Empty(t, data)

			retry := malformedTreeTestReader(good)
			kind, data, err = retry.readWholeObject(oid, 4)
			require.NoError(t, err)
			require.Equal(t, "blob", kind)
			require.Equal(t, body, string(data))
		})
	}
}

func TestRefFilesDoNotHideARefWithAnUnreadableStorageObstruction(t *testing.T) {
	f := newTransportFixture(t)
	const ref = "refs/heads/storage/latest"
	const neighbor = "refs/heads/peer"
	runGit(t, f.root, "push", "-q", f.bare, f.first+":"+ref, f.second+":"+neighbor)
	runGit(t, f.bare, "pack-refs", "--all")
	reader := newRefFileReader(f.bare)
	known := map[string]string{ref: f.first, neighbor: f.second}
	got, err := reader.listRefs("refs/heads/", isEveryRefWanted)
	require.NoError(t, err)
	for name, oid := range known {
		require.Equal(t, oid, got[name])
	}
	// A symlink under a nested ref directory hands the whole listing to Git,
	// even though separate valid refs were already packed.
	loose := filepath.Join(f.bare, filepath.FromSlash(ref))
	require.NoError(t, os.MkdirAll(filepath.Dir(loose), 0o755))
	oldTarget := filepath.Join(t.TempDir(), "branch-contents")
	require.NoError(t, os.WriteFile(oldTarget, []byte(f.second+"\n"), 0o600))
	require.NoError(t, os.Symlink(oldTarget, loose))
	got, err = reader.listRefs("refs/heads/", isEveryRefWanted)
	require.ErrorIs(t, err, errRefFilesLeftToGit)
	require.ErrorContains(t, err, ref)
	require.Empty(t, got)
	got, err = reader.readRefs([]string{ref, neighbor}, false)
	require.ErrorIs(t, err, errRefFilesLeftToGit)
	require.Empty(t, got)
	require.NoError(t, os.Remove(loose))

	// A storage error is distinct from an absent packed-ref file.
	packed := filepath.Join(f.bare, refFilesPackedFileName)
	saved := packed + ".saved"
	require.NoError(t, os.Rename(packed, saved))
	require.NoError(t, os.Symlink(filepath.Base(packed), packed))
	got, err = reader.listRefs("refs/heads/", isEveryRefWanted)
	require.ErrorContains(t, err, refFilesPackedFileName)
	require.Empty(t, got)
	require.NoError(t, os.Remove(packed))
	require.NoError(t, os.Rename(saved, packed))
	got, err = reader.readRefs([]string{ref, neighbor}, false)
	require.NoError(t, err)
	require.Equal(t, known, got)
}
