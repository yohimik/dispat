//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const transportChildFault = "DISPAT_TRANSPORT_CHILD_FAULT"

func installTransportChildGit(t *testing.T, body string) {
	t.Helper()
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	script := "#!/bin/sh\n" + body + "\nexec \"$DISPAT_TRANSPORT_CHILD_REAL_GIT\" \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755))
	t.Setenv("DISPAT_TRANSPORT_CHILD_REAL_GIT", git)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestTransportCarriedCommitRequiresCompleteGitObjectCheck(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	tree := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD^{tree}"))
	refs := runGit(t, f.root, "for-each-ref")
	count := strings.TrimSpace(runGit(t, f.root, "count-objects"))
	installTransportChildGit(t, `
case "$*" in
*'cat-file --batch-check')
    case "$DISPAT_TRANSPORT_CHILD_FAULT" in
    status) cat >/dev/null; exit 7 ;;
    short) IFS= read -r tree; cat >/dev/null; printf '%s tree 1\n' "$tree"; exit 0 ;;
    size) IFS= read -r tree; cat >/dev/null; printf '%s tree -1\n' "$tree"; exit 0 ;;
    long-line) cat >/dev/null; awk 'BEGIN { for (i=0;i<131072;i++) printf "x"; printf "\n" }'; exit 0 ;;
    extra)
        "$DISPAT_TRANSPORT_CHILD_REAL_GIT" "$@" || exit $?
        printf 'extra\n'; exit 0 ;;
    esac ;;
*'hash-object -t commit -w --stdin')
    case "$DISPAT_TRANSPORT_CHILD_FAULT" in
    write) cat >/dev/null; exit 9 ;;
    empty-identity) cat >/dev/null; exit 0 ;;
    esac ;;
esac`)
	for _, tc := range []struct{ fault, reason string }{
		{"status", "validating carried commit objects"},
		{"short", "ended before every object was verified"},
		{"size", "has an invalid size"},
		{"long-line", "the carried commit object answer exceeds"},
		{"extra", "returned an extra object"},
		{"write", "writing the carried transport commit"},
		{"empty-identity", "returned no object id"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			t.Setenv(transportChildFault, tc.fault)
			p := NewPlumbing(f.git)
			commit := p.CommitTreeCarried(ctx, tree, []string{f.second, f.first}, "commit-child-recovery")
			require.Empty(t, commit)
			require.ErrorContains(t, p.Err(), tc.reason)
			require.Equal(t, count, strings.TrimSpace(runGit(t, f.root, "count-objects")))
			require.Equal(t, refs, runGit(t, f.root, "for-each-ref"))
		})
	}
	p := NewPlumbing(f.git)
	commit := p.CommitTreeCarried(ctx, tree, []string{f.second, f.first}, "commit-child-recovery")
	require.NoError(t, p.Err())
	require.NotEmpty(t, commit)
	parents, err := f.git.CommitParents(ctx, commit)
	require.NoError(t, err)
	require.Equal(t, []string{f.second, f.first}, parents)
	gotTree, err := f.git.CommitTreeOID(ctx, commit)
	require.NoError(t, err)
	require.Equal(t, tree, gotTree)
	require.Equal(t, refs, runGit(t, f.root, "for-each-ref"))
}

func TestTransportTagCarrierRequiresCompleteReadAndWrite(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	store := &LocalGitx{Dir: f.bare}
	tag := writeExactTag(t, f.root, "child-transport-tag", f.second, "commit")
	const max = 1 << 20
	blob, size, err := store.ImportTagAsBlobFrom(ctx, f.root, tag, max)
	require.NoError(t, err)
	require.NoError(t, store.ImportCommitFrom(ctx, f.root, f.second))
	options := TagBlobRestoreOptions{BlobOID: blob, TagOID: tag, PeeledOID: f.second, MaxBytes: size}
	t.Setenv("TMPDIR", t.TempDir())
	staging := os.Getenv("TMPDIR")
	t.Setenv("DISPAT_TRANSPORT_CHILD_TAG", tag)
	installTransportChildGit(t, `
case "$*" in
*"cat-file -s $DISPAT_TRANSPORT_CHILD_TAG")
    case "$DISPAT_TRANSPORT_CHILD_FAULT" in
    missing-size) exit 7 ;;
    invalid-size) printf 'not-a-size\n'; exit 0 ;;
    esac ;;
*"cat-file tag $DISPAT_TRANSPORT_CHILD_TAG")
    case "$DISPAT_TRANSPORT_CHILD_FAULT" in
    read) printf 'child failed mid-tag\n'; exit 8 ;;
    truncated) printf 'object '; exit 0 ;;
    malformed-header) printf 'tree not-a-tag-target\n'; exit 0 ;;
    large-header) awk 'BEGIN { for (i=0;i<131072;i++) printf "x"; printf "\n" }'; exit 0 ;;
    esac ;;
*'hash-object -w --stdin')
    if [ "$DISPAT_TRANSPORT_CHILD_FAULT" = blob-write ]; then cat >/dev/null; exit 9; fi ;;
*'hash-object -t tag -w --stdin')
    if [ "$DISPAT_TRANSPORT_CHILD_FAULT" = tag-write ]; then cat >/dev/null; exit 9; fi ;;
esac`)
	for _, tc := range []struct{ fault, reason string }{
		{"missing-size", "sizing pinned tag"},
		{"invalid-size", "invalid byte count"},
		{"read", "reading pinned tag bytes"},
		{"truncated", "ended before"},
		{"blob-write", "hashing a transport blob"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			t.Setenv(transportChildFault, tc.fault)
			oid, n, err := store.ImportTagAsBlobFrom(ctx, f.root, tag, max)
			require.ErrorContains(t, err, tc.reason)
			require.Empty(t, oid)
			require.Zero(t, n)
			files, err := os.ReadDir(staging)
			require.NoError(t, err)
			require.Empty(t, files)
		})
	}
	for _, tc := range []struct{ fault, reason string }{
		{"read", "reading tag target"},
		{"malformed-header", "invalid immediate target"},
		{"large-header", "tag object header"},
	} {
		t.Run(tc.fault+" target", func(t *testing.T) {
			t.Setenv(transportChildFault, tc.fault)
			peeled, err := f.git.PeelObject(ctx, tag)
			require.ErrorContains(t, err, tc.reason)
			require.Empty(t, peeled)
		})
	}
	t.Run("write refused", func(t *testing.T) {
		t.Setenv(transportChildFault, "tag-write")
		n, err := store.RestoreTagFromBlob(ctx, options)
		require.ErrorContains(t, err, "restored tag object could not be written")
		require.Zero(t, n)
		_, err = store.ObjectType(ctx, tag)
		require.Error(t, err)
	})
	n, err := store.RestoreTagFromBlob(ctx, options)
	require.NoError(t, err)
	require.Equal(t, size, n)
	peeled, err := store.PeelObject(ctx, tag)
	require.NoError(t, err)
	require.Equal(t, f.second, peeled)
	require.Empty(t, runGit(t, f.bare, "for-each-ref"))
}

func TestTransportAtomicPushSettlesByExactRefsAfterPartialStatus(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	const left, right = "dispatch-left", "dispatch-right"
	remote := "file://" + f.bare
	require.NoError(t, f.git.PushCreate(ctx, f.bare, f.first, left))
	require.NoError(t, f.git.PushCreate(ctx, f.bare, f.first, right))
	t.Setenv("DISPAT_TRANSPORT_CHILD_REMOTE", f.bare)
	t.Setenv("DISPAT_TRANSPORT_CHILD_LEFT", f.first)
	t.Setenv("DISPAT_TRANSPORT_CHILD_RIGHT", f.second)
	installTransportChildGit(t, `
case "$*" in
*'push --atomic --porcelain --no-follow-tags '*)
    if [ "$DISPAT_TRANSPORT_CHILD_FAULT" = partial-push ]; then
        answer=$("$DISPAT_TRANSPORT_CHILD_REAL_GIT" "$@") || exit $?
        printf '%s\n' "$answer" | awk '/refs\/heads\/dispatch-left/ {print}'
        exit 0
    fi ;;
*'ls-remote --heads -- file://'*)
    while [ "$#" -gt 0 ] && [ "$1" != --heads ]; do shift; done
    shift 3
    case "$DISPAT_TRANSPORT_CHILD_FAULT" in
    listing-error) exit 7 ;;
    ambiguous)
        printf '%s\trefs/heads/dispatch-left\n%s\trefs/heads/dispatch-left\n' \
            "$DISPAT_TRANSPORT_CHILD_LEFT" "$DISPAT_TRANSPORT_CHILD_RIGHT"
        exit 0 ;;
    redundant)
        printf '%s\trefs/heads/dispatch-left\n%s\trefs/heads/dispatch-left\n%s\trefs/heads/unrelated\n' \
            "$DISPAT_TRANSPORT_CHILD_RIGHT" "$DISPAT_TRANSPORT_CHILD_RIGHT" "$DISPAT_TRANSPORT_CHILD_LEFT"
        exit 0 ;;
    esac
    exec "$DISPAT_TRANSPORT_CHILD_REAL_GIT" ls-remote --heads -- "$DISPAT_TRANSPORT_CHILD_REMOTE" "$@" ;;
esac`)
	updates := []BranchAdvance{{Branch: left, ExpectedOld: f.first, OID: f.second},
		{Branch: right, ExpectedOld: f.first, OID: f.second}}
	t.Run("nonliteral identity and invalid ref cannot update peers", func(t *testing.T) {
		pending := append([]BranchAdvance(nil), updates...)
		pending[1].OID = "HEAD"
		require.ErrorContains(t, f.git.PushAtomicAdvances(ctx, remote, pending), "invalid object id")
		pending[1] = updates[1]
		pending[1].Branch = "bad..branch"
		require.ErrorContains(t, f.git.PushAtomicAdvances(ctx, remote, pending), "coordination branch")
		require.Equal(t, f.first, f.remoteOID(t, "refs/heads/"+left))
		require.Equal(t, f.first, f.remoteOID(t, "refs/heads/"+right))
	})
	t.Run("transport confirms only one update", func(t *testing.T) {
		t.Setenv(transportChildFault, "partial-push")
		require.ErrorIs(t, f.git.PushAtomicAdvances(ctx, remote, updates), ErrPushUnknown)
	})
	t.Run("no conclusion from unavailable or conflicting listing", func(t *testing.T) {
		for _, tc := range []struct{ fault, reason string }{
			{"listing-error", "listing 2 exact refs"},
			{"ambiguous", "conflicting exact remote answers"},
		} {
			t.Run(tc.fault, func(t *testing.T) {
				t.Setenv(transportChildFault, tc.fault)
				heads, err := f.git.ListRemoteHeadsExact(ctx, remote, []string{left, right})
				require.ErrorContains(t, err, tc.reason)
				require.Empty(t, heads)
			})
		}
	})
	t.Run("redundant answers and unrelated refs never substitute for missing refs", func(t *testing.T) {
		t.Setenv(transportChildFault, "redundant")
		heads, err := f.git.ListRemoteHeadsExact(ctx, remote, []string{left, right, "absent"})
		require.NoError(t, err)
		require.Equal(t, []RemoteHead{{Name: left, OID: f.second}}, heads)
	})
	heads, err := f.git.ListRemoteHeadsExact(ctx, remote, []string{right, left})
	require.NoError(t, err)
	require.Equal(t, []RemoteHead{{Name: left, OID: f.second}, {Name: right, OID: f.second}}, heads)
}

func TestTransportBlobDoesNotTreatPartialChildOutputAsComplete(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	const source = "literal build output that must survive a retry"
	p := NewPlumbing(f.git)
	oid := p.HashObject(ctx, strings.NewReader(source))
	require.NoError(t, p.Err())
	t.Setenv("DISPAT_TRANSPORT_CHILD_BLOB", oid)
	installTransportChildGit(t, `
case "$*" in
*"cat-file -s $DISPAT_TRANSPORT_CHILD_BLOB")
    case "$DISPAT_TRANSPORT_CHILD_FAULT" in
    blob-size) printf 'not-a-size\n'; exit 0 ;;
    negative-size) printf '%s\n' '-1'; exit 0 ;;
    esac ;;
*"cat-file blob $DISPAT_TRANSPORT_CHILD_BLOB")
    if [ "$DISPAT_TRANSPORT_CHILD_FAULT" = partial-blob ]; then printf 'literal'; exit 0; fi ;;
esac`)
	for _, tc := range []struct{ fault, reason, content string }{
		{"blob-size", "is not a number", ""},
		{"negative-size", "is negative", ""},
		{"partial-blob", "ended before its declared size", "literal"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			t.Setenv(transportChildFault, tc.fault)
			var written strings.Builder
			p := NewPlumbing(f.git)
			p.ReadBlob(ctx, oid, &written, int64(len(source)))
			require.ErrorContains(t, p.Err(), tc.reason)
			require.Equal(t, tc.content, written.String())
		})
	}
	var written strings.Builder
	p = NewPlumbing(f.git)
	p.ReadBlob(ctx, oid, &written, int64(len(source)))
	require.NoError(t, p.Err())
	require.Equal(t, source, written.String())
}

func TestTransportMessageRequiresSupportedFormatAndValidInnerEntries(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	const kind = "assignment"
	message := TransportMessage{Kind: kind, Folder: "coordination", Document: []byte(`{"ready":true}`),
		Signature: "fixture-signature", Parents: []string{f.second}}
	refs := runGit(t, f.root, "for-each-ref")
	count := strings.TrimSpace(runGit(t, f.root, "count-objects"))
	installTransportChildGit(t, `
case "$*" in *'rev-parse --show-object-format')
    if [ "$DISPAT_TRANSPORT_CHILD_FAULT" = unknown-format ]; then printf 'unknown-format\n'; exit 0; fi ;;
esac`)
	t.Run("unknown format is not cached", func(t *testing.T) {
		t.Setenv(transportChildFault, "unknown-format")
		oid, err := f.git.WriteTransportMessage(ctx, message)
		require.ErrorContains(t, err, "not supported")
		require.Empty(t, oid)
		require.Equal(t, count, strings.TrimSpace(runGit(t, f.root, "count-objects")))
	})
	t.Run("invalid message kind cannot write inner tree", func(t *testing.T) {
		broken := message
		broken.Kind = "nested/assignment"
		oid, err := f.git.WriteTransportMessage(ctx, broken)
		require.ErrorContains(t, err, "names more than one level")
		require.Empty(t, oid)
		require.Equal(t, count, strings.TrimSpace(runGit(t, f.root, "count-objects")))
	})
	oid, err := f.git.WriteTransportMessage(ctx, message)
	require.NoError(t, err)
	require.NotEmpty(t, oid)
	require.Equal(t, string(message.Document), runGit(t, f.root, "cat-file", "blob", oid+":coordination/assignment.json"))
	require.Equal(t, message.Signature, runGit(t, f.root, "cat-file", "blob", oid+":coordination/assignment.sig"))
	require.Equal(t, refs, runGit(t, f.root, "for-each-ref"))
}
