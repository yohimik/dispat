// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Worker stage inputs, deadlines and rejection of legacy publication tasks.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAWorkerRefusesPublication: even signed legacy messages have no effect.
func TestAWorkerRefusesPublication(t *testing.T) {
	worker := &Worker{Node: "build-a", Seen: newSeenSetForTest(t)}
	branch := "dispat-worker-build-a-20260922-publish-abc"
	header := Header{Protocol: ProtocolVersion, Kind: KindPublish, Run: "run-1",
		Node: "build-a", Branch: branch, IssuedAt: time.Now().UTC().Format(time.RFC3339)}

	assert.Equal(t, ReasonPermit,
		worker.checkAssignment(Assignment{Header: header}, ChainTip{Branch: branch}))
	assert.Equal(t, ReasonPermit, worker.checkAssignment(
		Assignment{Header: header, Permits: AssignmentPermits{Publish: true}},
		ChainTip{Branch: branch}), "even a legacy publication permit is refused")
	header.Kind = KindBuild
	assert.Empty(t, worker.checkAssignment(Assignment{Header: header}, ChainTip{Branch: branch}),
		"a build needs no permit: running its commands is the whole of what it does")
	assert.Equal(t, ReasonPermit, worker.checkAssignment(
		Assignment{Header: header, Permits: AssignmentPermits{NativeRefs: true}}, ChainTip{Branch: branch}))
	header.Kind = KindStage
	assert.Equal(t, ReasonPermit, worker.checkAssignment(
		Assignment{Header: header, Stage: StagePublish}, ChainTip{Branch: branch}),
		"a generic stage cannot name the built-in publication stage")
}

// newSeenSetForTest opens a seen-set in a folder of the test's own.
func newSeenSetForTest(t *testing.T) *SeenSet {
	t.Helper()
	seen, err := LoadSeenSet(t.TempDir()+"/seen.json", time.Now())
	require.NoError(t, err)
	return seen
}

// TestAnOutputConsumerPrefersTheProducerNode: the preference is a preference. The
// named node wins while it has room, and a busy one is passed over rather than
// waited for, because waiting trades a certain delay for a possible copy.
func TestAnOutputConsumerPrefersTheProducerNode(t *testing.T) {
	pool := newTestPool(linuxNode(1), linuxNode(1))

	first, err := pool.AcquireNear(t.Context(), nil, PlacementWorker, "b-node")
	require.NoError(t, err)
	assert.Equal(t, "b-node", first.Node, "the node the package was built on took it")

	second, err := pool.AcquireNear(t.Context(), nil, PlacementWorker, "b-node")
	require.NoError(t, err)
	assert.Equal(t, "a-node", second.Node, "and a busy preference is passed over, not waited for")
}
