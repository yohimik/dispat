// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// TestPrefetchedMessageTreesEqualWhatReadTreeReads: trees read through one
// batch reader are the trees ls-tree gives readTree, message by message,
// including a message that carries output beside its folder, on the store's
// running shared reader; once prefetched,
// reading them back starts no git process, and a commit that is not a message
// is left uncached for readTree.
func TestPrefetchedMessageTreesEqualWhatReadTreeReads(t *testing.T) {
	f := newMailboxFixture(t)
	blob := gitx.NewPlumbing(f.git).HashObject(t.Context(), strings.NewReader("output\n"))
	var oids []string
	for index, kind := range []MessageKind{MessageReservation, MessageSlot, MessageResult} {
		var carried []gitx.TreeEntry
		if index == 2 {
			carried = []gitx.TreeEntry{{Mode: gitx.TreeModeFile, Type: "blob", OID: blob, Name: "artifact"}}
		}
		oid, err := f.mailbox.commitMessage(t.Context(), kind, []byte(`{"n":`+string(rune('0'+index))+`}`), nil, carried)
		require.NoError(t, err)
		oids = append(oids, oid)
	}
	expected := map[string]transportTree{}
	reference := f.second(t)
	for _, oid := range oids {
		reference.mailbox.plumbing = f.git
		tree, err := reference.mailbox.readTree(t.Context(), oid)
		require.NoError(t, err)
		expected[oid] = tree
	}
	plain := gitx.NewPlumbing(f.git).CommitTree(t.Context(),
		gitx.NewPlumbing(f.git).MakeTree(t.Context(), []gitx.TreeEntry{{Mode: gitx.TreeModeFile, Type: "blob", OID: blob, Name: "x"}}),
		nil, "snapshot")

	before := gitx.GitInvocations()
	f.mailbox.prefetchMessageTrees(t.Context(), append(oids, plain))
	assert.Equal(t, before, gitx.GitInvocations(), "the trees are read on the store's running shared reader")
	before = gitx.GitInvocations()
	for _, oid := range oids {
		tree, err := f.mailbox.readTree(t.Context(), oid)
		require.NoError(t, err)
		assert.Equal(t, expected[oid], tree)
	}
	assert.Equal(t, before, gitx.GitInvocations(), "prefetched trees are read without a git process")
	var generation uint64
	_, found := f.mailbox.cachedTree(t.Context(), plain, &generation)
	assert.False(t, found, "a commit that is not a message is left to readTree")
}
