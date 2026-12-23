// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	probeLockTestWait  = 10 * time.Second
	probeLockTestQuiet = 200 * time.Millisecond
)

// TestProbeRepliesOfDifferentNodesAreAnsweredAtOnce: a reply holds only its
// own node's probe branch, so a second node's reply does not wait behind it,
// while a second copy of the same node's reply does.
func TestProbeRepliesOfDifferentNodesAreAnsweredAtOnce(t *testing.T) {
	coordinator := &Coordinator{Log: zerolog.Nop()}
	releaseFirst := coordinator.lockProbeReplies("node-a")
	releaseOther := coordinator.lockProbeReplies("node-b")
	releaseOther()

	held, found := coordinator.probeReplies.Load("node-a")
	require.True(t, found)
	require.False(t, held.(*sync.Mutex).TryLock(), "a second reply of node-a waits for the first")
	releaseFirst()
	require.True(t, held.(*sync.Mutex).TryLock(), "node-a's replies go on once the first is answered")
	held.(*sync.Mutex).Unlock()
}

// heldPushTransport stops every advance push of one mailbox until released,
// and says when the first one is held.
type heldPushTransport struct {
	transportx
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (h *heldPushTransport) PushAdvance(ctx context.Context, remote, oid, branch, expectedOld string) error {
	h.once.Do(func() { close(h.entered) })
	select {
	case <-h.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return h.transportx.PushAdvance(ctx, remote, oid, branch, expectedOld)
}

// probeReplyAnswer is what one AcceptProbeReply call answered.
type probeReplyAnswer struct {
	receipt ChoreographyReceipt
	err     error
}

// probeLockFixture is a run with two nodes, each with a mailbox of its own
// and an offered probe.
type probeLockFixture struct {
	coordinator *Coordinator
	mailboxes   map[string]*mailboxFixture
	replies     map[string]ChoreographyProbeReply
}

func newProbeLockFixture(t *testing.T, nodes ...string) *probeLockFixture {
	t.Helper()
	binding := ChoreographyRunBinding{Run: "run-1", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
	limits := TransferLimits{MaxFiles: 10, MaxBytes: 1024, MaxManifestBytes: 1 << 20}
	fixture := &probeLockFixture{mailboxes: map[string]*mailboxFixture{}, replies: map[string]ChoreographyProbeReply{}}
	links := make([]Link, 0, len(nodes))
	mailboxes := map[string]*GitMailbox{}
	for _, node := range nodes {
		mailbox := newMailboxFixture(t)
		fixture.mailboxes[node] = mailbox
		mailboxes[node] = mailbox.mailbox
		links = append(links, Link{Name: node, Endpoint: mailbox.endpoint})
	}
	signer := fixture.mailboxes[nodes[0]].signer
	coordinator := NewCoordinator(binding.Run, binding.PlanDigest, binding.Generation,
		LocalNode{Name: "first", Capacity: 1}, links, mailboxes, signer, Timeouts{}, limits, zerolog.Nop())
	coordinator.GraphDigest = binding.GraphDigest
	coordinator.ReturnEndpoint = "https://first.invalid"
	coordinator.ReturnCertSHA256 = "pinned"
	fixture.coordinator = coordinator
	for _, node := range nodes {
		mailbox := fixture.mailboxes[node].mailbox
		branch := FormatBranch(node, KindProbe, time.Now())
		assignment := &Assignment{Header: Header{Protocol: ProtocolVersion, Kind: KindProbe, Run: binding.Run,
			PlanDigest: binding.PlanDigest, Task: PreflightTask, Attempt: 1, Generation: binding.Generation,
			Node: node, Branch: branch, IssuedAt: time.Now().UTC().Format(time.RFC3339)},
			ReturnEndpoint: coordinator.ReturnEndpoint, ReturnCertSHA256: coordinator.ReturnCertSHA256,
			GraphDigest: binding.GraphDigest, Limits: limits}
		oid, err := mailbox.PrepareAssignment(t.Context(), assignment)
		require.NoError(t, err)
		coordinator.recordOwnedRef(t.Context(), ownedRefStep{node: node, branch: branch, oid: oid})
		_, err = mailbox.Offer(t.Context(), branch, oid)
		require.NoError(t, err)
		fixture.replies[node] = ChoreographyProbeReply{ChoreographyRunBinding: binding, Node: node, Branch: branch,
			AssignmentOID: oid, Report: NodeReport{Protocol: ProtocolVersion, Dispat: "1.11.0", OS: "linux",
				Arch: "amd64", Capacity: 2, Limits: limits}}
	}
	return fixture
}

// hold makes every advance push of the node's mailbox wait for its release.
func (f *probeLockFixture) hold(node string) *heldPushTransport {
	mailbox := f.mailboxes[node].mailbox
	held := &heldPushTransport{transportx: mailbox.remote, entered: make(chan struct{}), release: make(chan struct{})}
	mailbox.remote = held
	return held
}

// accept answers the node's reply in its own goroutine.
func (f *probeLockFixture) accept(ctx context.Context, node string) <-chan probeReplyAnswer {
	answered := make(chan probeReplyAnswer, 1)
	go func() {
		receipt, err := f.coordinator.AcceptProbeReply(ctx, f.replies[node])
		answered <- probeReplyAnswer{receipt: receipt, err: err}
	}()
	return answered
}

func awaitProbeAnswer(t *testing.T, answered <-chan probeReplyAnswer, what string) probeReplyAnswer {
	t.Helper()
	select {
	case answer := <-answered:
		require.NoError(t, answer.err, what)
		return answer
	case <-time.After(probeLockTestWait):
		t.Fatalf("%s: no answer", what)
	}
	return probeReplyAnswer{}
}

// TestProbeReplyOfAnotherNodeIsAnsweredWhileOneIsInItsMailboxWrite: while
// one node's reply is held inside its own mailbox write, another node's reply
// is persisted and answered; the held one completes once its write goes on.
func TestProbeReplyOfAnotherNodeIsAnsweredWhileOneIsInItsMailboxWrite(t *testing.T) {
	fixture := newProbeLockFixture(t, "node-a", "node-b")
	held := fixture.hold("node-a")
	first := fixture.accept(t.Context(), "node-a")
	select {
	case <-held.entered:
	case <-time.After(probeLockTestWait):
		t.Fatal("node-a's reply never reached its mailbox write")
	}

	other := awaitProbeAnswer(t, fixture.accept(t.Context(), "node-b"), "node-b while node-a is held")
	require.Equal(t, MessageResult, other.receipt.Kind)

	close(held.release)
	answered := awaitProbeAnswer(t, first, "node-a after its release")
	require.Equal(t, MessageResult, answered.receipt.Kind)
	for node, answer := range map[string]probeReplyAnswer{"node-a": answered, "node-b": other} {
		head, err := fixture.mailboxes[node].mailbox.Reread(t.Context(), fixture.replies[node].Branch)
		require.NoError(t, err)
		require.Equal(t, answer.receipt.OID, head.OID, "%s's branch ends at its answered result", node)
	}
}

// TestProbeRepliesOfOneNodeAreAnsweredOneAfterTheOther: a second reply of the
// same node waits while the first is in its mailbox write, then answers the
// result the first wrote instead of writing another.
func TestProbeRepliesOfOneNodeAreAnsweredOneAfterTheOther(t *testing.T) {
	fixture := newProbeLockFixture(t, "node-a")
	held := fixture.hold("node-a")
	first := fixture.accept(t.Context(), "node-a")
	select {
	case <-held.entered:
	case <-time.After(probeLockTestWait):
		t.Fatal("node-a's reply never reached its mailbox write")
	}
	second := fixture.accept(t.Context(), "node-a")
	select {
	case answer := <-second:
		t.Fatalf("a second reply of node-a was answered while the first was in its write: %+v", answer)
	case <-time.After(probeLockTestQuiet):
	}

	close(held.release)
	answered := awaitProbeAnswer(t, first, "the first reply")
	again := awaitProbeAnswer(t, second, "the second reply")
	require.Equal(t, answered.receipt.OID, again.receipt.OID, "the second reply answers the first one's result")
	head, err := fixture.mailboxes["node-a"].mailbox.Reread(t.Context(), fixture.replies["node-a"].Branch)
	require.NoError(t, err)
	require.Equal(t, answered.receipt.OID, head.OID)
}
