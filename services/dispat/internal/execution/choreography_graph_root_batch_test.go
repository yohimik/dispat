// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// creationRecorder records every atomic create on the canonical endpoint.
type creationRecorder struct {
	transportx
	mu     sync.Mutex
	pushes [][]string
}

func (r *creationRecorder) PushCreateAtomic(ctx context.Context, endpoint string, refs []gitx.CreateRef) error {
	r.mu.Lock()
	branches := make([]string, 0, len(refs))
	for _, ref := range refs {
		branches = append(branches, ref.Branch)
	}
	r.pushes = append(r.pushes, branches)
	r.mu.Unlock()
	return r.transportx.PushCreateAtomic(ctx, endpoint, refs)
}

func TestGraphRootLandsWithTheTaskRefsItNames(t *testing.T) {
	f := newAheadFixture(t)
	recorder := &creationRecorder{transportx: f.mailbox.mailbox.remote}
	f.mailbox.mailbox.remote = recorder

	initialized := f.initialize(t)

	require.NotEmpty(t, recorder.pushes)
	initial := recorder.pushes[0]
	require.Contains(t, initial, initialized.Tasks[0].Branch)
	require.Contains(t, initial, FormatChoreographyGraphRootBranch("run"),
		"one atomic create holds the task refs and the root that enumerates them")
	for _, push := range recorder.pushes[1:] {
		require.NotContains(t, push, FormatChoreographyGraphRootBranch("run"))
	}
	require.Equal(t, f.coordinator.GraphRootOID, remoteChoreographyTip(t, f.mailbox, FormatChoreographyGraphRootBranch("run")))
}

func remoteChoreographyTip(t *testing.T, fixture *mailboxFixture, branch string) string {
	t.Helper()
	heads, err := fixture.mailbox.remote.ListRemoteHeads(t.Context(), fixture.endpoint, "refs/heads/"+branch)
	require.NoError(t, err)
	require.Len(t, heads, 1)
	return heads[0].OID
}

func TestBatchPutsItsLastRefsIntoTheFinalPush(t *testing.T) {
	refs := func(count int, prefix string) map[string]string {
		named := make(map[string]string, count)
		for index := range count {
			named[fmt.Sprintf("%s-%03d", prefix, index)] = "oid"
		}
		return named
	}
	for _, test := range []struct {
		name   string
		refs   int
		pushes []int
	}{
		{name: "room in the final push", refs: gitx.MaxTransportBatch + 3,
			pushes: []int{gitx.MaxTransportBatch, 4}},
		{name: "final push full", refs: 2 * gitx.MaxTransportBatch,
			pushes: []int{gitx.MaxTransportBatch, gitx.MaxTransportBatch, 1}},
		{name: "no other ref", refs: 0, pushes: []int{1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			batch := &endpointBatch{refs: refs(test.refs, "task"), last: map[string]string{"a-root": "root"}}

			pushes := batch.split()

			sizes := make([]int, 0, len(pushes))
			for _, push := range pushes {
				sizes = append(sizes, len(push))
			}
			require.Equal(t, test.pushes, sizes)
			final := pushes[len(pushes)-1]
			require.Equal(t, "a-root", final[len(final)-1].Branch, "the root is never ahead of a task ref")
			names := []string{}
			for _, push := range pushes[:len(pushes)-1] {
				for _, ref := range push {
					names = append(names, ref.Branch)
				}
			}
			require.True(t, slices.IsSorted(names))
			require.NotContains(t, names, "a-root")
		})
	}
}
