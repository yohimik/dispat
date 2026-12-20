// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// strictDecodingUnknownField is a field no reader of this release knows.
const strictDecodingUnknownField = "laterField"

// strictDecodingRow places the unknown field, or none for the control.
type strictDecodingRow struct {
	name        string
	isInEvent   bool
	isUnchanged bool
}

var strictDecodingRows = []strictDecodingRow{
	{name: "record"}, {name: "event", isInEvent: true}, {name: "control", isUnchanged: true}}

// withUnknownField re-encodes a signed JSON document with a field added at
// the top level or inside its event, or unchanged.
func withUnknownField(t *testing.T, document []byte, row strictDecodingRow) []byte {
	t.Helper()
	var fields map[string]any
	require.NoError(t, json.Unmarshal(document, &fields))
	switch {
	case row.isUnchanged:
	case row.isInEvent:
		event, ok := fields["event"].(map[string]any)
		require.True(t, ok, "the record carries an event")
		event[strictDecodingUnknownField] = true
	default:
		fields[strictDecodingUnknownField] = true
	}
	encoded, err := json.Marshal(fields)
	require.NoError(t, err)
	return encoded
}

// TestLedgerReadersRefuseAnUnknownFieldInARecordOrItsEvent: the ledger's last
// record is replaced by a signed twin that carries one field this release
// does not know, in the record or in its event. A cold reader, a restarted
// first node and the retained feed each refuse the ledger; the twin
// re-encoded without the field passes them all.
func TestLedgerReadersRefuseAnUnknownFieldInARecordOrItsEvent(t *testing.T) {
	for _, row := range strictDecodingRows {
		t.Run(row.name, func(t *testing.T) {
			fixture, persist, binding, _ := newChoreographyLedgerFixture(t)
			head, err := persist.LedgerHead(t.Context())
			require.NoError(t, err)
			mailbox := fixture.mailbox
			tree, err := mailbox.readTree(t.Context(), head.OID)
			require.NoError(t, err)
			document, err := mailbox.Read(t.Context(), ChainTip{OID: head.OID, Kind: tree.kind,
				document: tree.document, signature: tree.signature}, returnReplyLimit)
			require.NoError(t, err)
			parents, err := mailbox.plumbing.CommitParents(t.Context(), head.OID)
			require.NoError(t, err)
			twin, err := mailbox.commitMessage(t.Context(), choreographyLedgerKind,
				withUnknownField(t, document, row), parents, nil)
			require.NoError(t, err)
			require.NoError(t, fixture.git.PushAtomicAdvances(t.Context(), fixture.endpoint,
				[]gitx.BranchAdvance{{Branch: FormatChoreographyLedgerBranch(binding.Run),
					ExpectedOld: head.OID, OID: twin}}))

			cold, err := NewGitChoreographyPersist(persist.opts)
			require.NoError(t, err)
			_, coldErr := cold.LedgerHead(t.Context())
			restarted, err := NewGitChoreographyPersist(persist.opts)
			require.NoError(t, err)
			options := choreographyFixtureBrokerOptions(restarted)
			_, recoveryErr := RecoverFirstNodeBroker(t.Context(), options)
			_, feedErr := OpenRetainedChoreographyFeed(t.Context(), RetainedChoreographyFeedOptions{
				Mailbox: mailbox, Binding: binding, BootstrapOID: persist.opts.BootstrapOID,
				MaxDocumentBytes: returnReplyLimit, MaxTagBytes: returnReplyLimit})
			if row.isUnchanged {
				require.NoError(t, coldErr)
				require.NoError(t, recoveryErr)
				require.NoError(t, feedErr)
				return
			}
			assert.Error(t, coldErr, "cold ledger reader")
			assert.Error(t, recoveryErr, "restarted first node")
			assert.Error(t, feedErr, "retained feed")
		})
	}
}

// TestEventPageWithAnUnknownFieldIsRefused: a node reads a signed feed page
// that carries one field this release does not know, on the page or in an
// event, as no page at all; the same page without the field is read.
func TestEventPageWithAnUnknownFieldIsRefused(t *testing.T) {
	for _, row := range strictDecodingRows {
		t.Run(row.name, func(t *testing.T) {
			signer, err := NewSigner(choreographyReturnHTTPTestWrongSecret)
			require.NoError(t, err)
			page := ChoreographyEventPage{Events: []ChoreographyEvent{{Sequence: 1, Kind: ChoreographyExecutionStarted,
				Task: choreographyRunTaskID, TaskOID: strings.Repeat("a", 40)}},
				Cursor: ChoreographyEventCursor{OID: strings.Repeat("b", 40), Sequence: 1},
				Head:   ChoreographyEventCursor{OID: strings.Repeat("b", 40), Sequence: 1}}
			encoded, err := json.Marshal(page)
			require.NoError(t, err)
			var fields map[string]any
			require.NoError(t, json.Unmarshal(encoded, &fields))
			switch {
			case row.isUnchanged:
			case row.isInEvent:
				fields["events"].([]any)[0].(map[string]any)[strictDecodingUnknownField] = true
			default:
				fields[strictDecodingUnknownField] = true
			}
			reply, err := json.Marshal(fields)
			require.NoError(t, err)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(returnSignatureHeader, signer.Sign(returnPageKind, reply))
				_, _ = w.Write(reply)
			}))
			t.Cleanup(server.Close)
			pinned := sha256.Sum256(server.Certificate().Raw)
			client, err := NewChoreographyReturnClient(ReturnClientOptions{BaseURL: server.URL,
				PinnedCertSHA256: hex.EncodeToString(pinned[:]), Signer: signer, Binding: testReturnBinding(),
				MaxResultBytes: choreographyReturnHTTPTestMaximumDocumentBytes})
			require.NoError(t, err)
			t.Cleanup(func() { client.Close() })
			read, err := client.PollEvents(t.Context(), ChoreographyEventRequest{
				ChoreographyRunBinding: testReturnBinding(), Node: "node-a", MaxEvents: returnMinimumEventPageSize})
			if row.isUnchanged {
				require.NoError(t, err)
				assert.Equal(t, page.Events, read.Events)
				return
			}
			assert.Error(t, err)
		})
	}
}

// writeNamedClaimsTransaction is writeNamedClaimTransaction with a claim of
// each proposal, in order, after the consumer's preparation.
func (f settlementTransactionFixture) writeNamedClaimsTransaction(t *testing.T,
	proposals ...ChoreographyClaimProposal) {
	t.Helper()
	f.broker.mu.Lock()
	terminal := f.broker.tasks[f.build.Task].tip
	inputs, err := f.broker.readyInputsDigest(f.broker.tasks[f.consumer.Task])
	f.broker.mu.Unlock()
	require.NoError(t, err)
	settlement, isSettled, err := f.persist.prepareTaskPackageSettlementMutation(t.Context(),
		ChoreographyTaskPackageSettlement{TaskID: f.build.Task, TerminalOID: terminal,
			PackageOutcome: resultSettlementBuiltOutcome})
	require.NoError(t, err)
	require.False(t, isSettled)
	prepared, _, err := f.persist.prepareFrameReadyMutation(t.Context(), ChoreographyFrameReadyRequest{
		TaskID: f.consumer.Task, Attempt: 1, TaskOID: f.consumer.ReservationOID,
		PreparedInputOID: f.carrierOID, InputsDigest: inputs})
	require.NoError(t, err)
	mutations := []choreographyLedgerMutation{settlement, prepared}
	for index, proposal := range proposals {
		claim, _, err := f.persist.prepareClaimMutation(t.Context(), proposal)
		require.NoError(t, err)
		// The writer refuses a claim that does not end a settlement
		// transaction; the later ones are named by hand below it.
		claim.IsContinuation = index == 0
		mutations = append(mutations, claim)
	}
	g := f.persist
	g.mu.Lock()
	defer g.mu.Unlock()
	pending, err := g.prepareLedgerTransactionLocked(t.Context(), mutations)
	require.NoError(t, err)
	first := len(mutations) - len(proposals)
	for index := first + 1; index < len(mutations); index++ {
		named := pending.mutations[index]
		require.NotZero(t, named.Event.Sequence)
		named.Event.SettlementLedgerOID = pending.newLedgers[0]
		pending.mutations[index] = named
		pending.newLedgers[index], err = g.commitLedgerEvent(t.Context(), named, pending.newLedgers[index-1])
		require.NoError(t, err)
	}
	refs, err := pending.refAdvances(g.opts.Ledger.Branch)
	require.NoError(t, err)
	require.NoError(t, g.pushLedgerTransactionLocked(t.Context(), pending, refs))
}

// siblingContinuationProposal is node-a's continuation for the build's
// second consumer, which needs no prepared input.
func (f settlementTransactionFixture) siblingContinuationProposal(t *testing.T,
	sibling ChoreographyTaskSpec) ChoreographyClaimProposal {
	t.Helper()
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding, Task: sibling.Task,
		Attempt: 1, Node: "node-a", Branch: sibling.Branch, ExpectedOID: sibling.ReservationOID,
		PickupID: NewChoreographyPickupID(), ProposalID: "sibling-continuation", Continuation: true}
	completeChoreographyFixtureClaim(t, f.persist, &proposal)
	proposal.Bindings, proposal.BindingsDigest = ChoreographyTaskBindings{}, ""
	f.broker.mu.Lock()
	buildTip := f.broker.tasks[f.build.Task].tip
	f.broker.mu.Unlock()
	var err error
	proposal.boundInputsDigest, err = ChoreographyReadyInputsDigest(f.binding, sibling.Task,
		[]ChoreographyInputFinality{{Task: f.build.Task, OID: buildTip, Succeeded: true}})
	require.NoError(t, err)
	proposal.resolvedBindings = &ChoreographyTaskBindings{}
	require.NoError(t, proposal.validate())
	return proposal
}

// TestLedgerReadersRefuseASecondNamedClaimInOneTransaction: a package
// settlement transaction carries at most one continuation claim. A forged
// transaction that ends with two claims naming it is refused by every
// reader; the second claim alone is accepted.
func TestLedgerReadersRefuseASecondNamedClaimInOneTransaction(t *testing.T) {
	for _, row := range []struct {
		name      string
		isBoth    bool
		isRefused bool
	}{{name: "two claims", isBoth: true, isRefused: true}, {name: "the second claim alone"}} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixtureOf(t, []ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
				{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"},
					NeedsPreparedInput: true},
				{Task: "sibling:build", Package: "sibling", Predecessors: []string{"core:build"}}})
			sibling := f.siblingContinuationProposal(t, f.persist.opts.Tasks[2])
			if !row.isBoth {
				f.writeNamedClaimsTransaction(t, sibling)
				reader, err := NewGitChoreographyPersist(f.persist.opts)
				require.NoError(t, err)
				_, err = reader.LedgerHead(t.Context())
				require.NoError(t, err)
				return
			}
			f.writeNamedClaimsTransaction(t, f.continuationProposal(t), sibling)
			reader, err := NewGitChoreographyPersist(f.persist.opts)
			require.NoError(t, err)
			_, err = reader.LedgerHead(t.Context())
			assert.ErrorContains(t, err, choreographyClaimReplayIdentityError, "cold ledger reader")
			restarted, err := NewGitChoreographyPersist(f.persist.opts)
			require.NoError(t, err)
			opts := f.opts
			opts.Persist = restarted
			_, err = RecoverFirstNodeBroker(t.Context(), opts)
			assert.ErrorContains(t, err, choreographyClaimReplayIdentityError, "restarted first node")
			_, err = OpenRetainedChoreographyFeed(t.Context(), RetainedChoreographyFeedOptions{
				Mailbox: f.persist.opts.Mailbox, Binding: f.binding, BootstrapOID: f.persist.opts.BootstrapOID,
				MaxDocumentBytes: returnReplyLimit, MaxTagBytes: returnReplyLimit})
			assert.ErrorContains(t, err, choreographyClaimReplayIdentityError, "retained feed")
		})
	}
}
