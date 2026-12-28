// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The return channel carries proposals to the first node. A proposal is not
// an authorization to run: only a persisted, signed claim receipt is one.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

const (
	returnClaimPath                                              = "/dispat/choreography/v1/claim"
	returnResultPath                                             = "/dispat/choreography/v1/result"
	returnReceiptPath                                            = "/dispat/choreography/v1/receipt"
	returnProbePath                                              = "/dispat/choreography/v1/probe"
	returnAckPath                                                = "/dispat/choreography/v1/ack"
	returnEventsPath                                             = "/dispat/choreography/v1/events"
	returnEventsWaitPath                                         = "/dispat/choreography/v1/events/wait"
	returnProbeKind                                  MessageKind = "choreography-probe-reply"
	returnAckKind                                    MessageKind = "choreography-ack-proposal"
	returnClaimKind                                  MessageKind = "choreography-claim-proposal"
	returnResultKind                                 MessageKind = "choreography-result-proposal"
	returnQueryKind                                  MessageKind = "choreography-receipt-query"
	returnReplyKind                                  MessageKind = "choreography-receipt"
	returnEventsKind                                 MessageKind = "choreography-event-query"
	returnPageKind                                   MessageKind = "choreography-event-page"
	returnEventsWaitKind                             MessageKind = "choreography-event-wait"
	choreographyProtocolMissingField                             = ""
	choreographyProtocolFirstAttempt                             = 1
	choreographyProtocolMinimumLeaseWeight                       = 1
	choreographyProtocolNoPayloadBytes               int64       = 0
	choreographyProtocolPayloadDigestHexChars                    = sha256.Size * 2
	choreographyProtocolClaimKeySizeError                        = "execution: claim identity private key has invalid size"
	choreographyProtocolClaimKeyEncodingError                    = "execution: late member claim lacks valid node identity encoding"
	choreographyProtocolClaimSignatureError                      = "execution: late member claim signature differs from pinned node identity"
	choreographyProtocolClaimIncompleteError                     = "execution: incomplete choreography claim proposal"
	choreographyProtocolContinuationBindsInputsError             = "execution: a continuation proposal binds an input identity only its claim may bind"
	choreographyProtocolResultIncompleteError                    = "execution: incomplete or oversized choreography result proposal"
	choreographyProtocolPayloadDigestError                       = "execution: invalid choreography payload digest"
	choreographyProtocolUnsupportedProposalError                 = "execution: unsupported choreography proposal"
)

const (
	ChoreographyRefusalCapacity       = "capacity"
	ChoreographyRefusalNodeCapacity   = "capacity-node"
	ChoreographyRefusalBudgetCapacity = "capacity-budget"
	ChoreographyRefusalBusy           = "busy"
	ChoreographyRefusalNotReady       = "not-ready"
	ChoreographyRefusalStale          = "stale-epoch"
	ChoreographyRefusalTerminal       = "terminal"
	ChoreographyRefusalSealed         = "sealed"
	ChoreographyRefusalStopping       = "stopping"
	// ChoreographyRefusalBindingsMismatch refuses a pinned-input claim whose
	// node derived complete bindings that differ from the first node's (§28.3).
	ChoreographyRefusalBindingsMismatch = "bindings-mismatch"
)

// ChoreographyProbePath is the preflight route the first node serves before
// any task ref or broker exists. The app composes it with the task handler.
const ChoreographyProbePath = returnProbePath

const (
	ChoreographyClaimReceiptKind  = choreographyClaimKind
	ChoreographyResultReceiptKind = choreographyResultKind
)

// ChoreographyRunBinding is the pinned identity every node independently
// checks before proposing or persisting work. The graph digest names the
// locally reconstructed task graph; no task graph file is transported.
type ChoreographyRunBinding struct {
	Run         string `json:"run"`
	Generation  string `json:"generation"`
	PlanDigest  string `json:"planDigest"`
	GraphDigest string `json:"graphDigest"`
}

func (b ChoreographyRunBinding) valid() bool {
	return b.Run != choreographyProtocolMissingField && b.Generation != choreographyProtocolMissingField && b.PlanDigest != choreographyProtocolMissingField && b.GraphDigest != choreographyProtocolMissingField
}

// ChoreographyClaimProposal names one already selected ready task. Node is
// the selecting choreographer, which may be the first node itself. The first
// node checks the proposal against its indexed graph and exact task ref.
type ChoreographyClaimProposal struct {
	ChoreographyRunBinding
	Task                string                   `json:"task"`
	Attempt             int                      `json:"attempt"`
	Node                string                   `json:"node"`
	Branch              string                   `json:"branch"`
	ExpectedOID         string                   `json:"expectedOid"`
	ExpectedLedgerOID   string                   `json:"expectedLedgerOid"`
	GraphRootOID        string                   `json:"graphRootOid"`
	MembershipEpochOID  string                   `json:"membershipEpochOid"`
	CapacityAuthorityID string                   `json:"capacityAuthorityId"`
	LeaseIntentID       string                   `json:"leaseIntentId"`
	LeaseWeight         int                      `json:"leaseWeight"`
	PickupID            string                   `json:"pickupId,omitempty"`
	IdentitySignature   string                   `json:"identitySignature,omitempty"`
	InputsDigest        string                   `json:"inputsDigest"`
	TemplateDigest      string                   `json:"templateDigest,omitempty"`
	BindingsDigest      string                   `json:"bindingsDigest,omitempty"`
	Bindings            ChoreographyTaskBindings `json:"bindings,omitempty"`
	// FrameBindingsDigest is the digest of the complete bindings the node
	// derived itself for a pinned-input task; it is empty for every other
	// task, so earlier protocols never carry it.
	FrameBindingsDigest string `json:"frameBindingsDigest,omitempty"`
	ProposalID          string `json:"proposalId"`
	// Continuation marks a proposal that accompanies its node's Result
	// submission (§28.3). Its input identity (inputsDigest, bindingsDigest,
	// bindings) is left unbound, because the predecessor's terminal and the
	// preparation it derives from are written after the node sent it; the
	// first node binds that identity in the claim from signed state, and
	// such a document is never admitted as an ordinary proposal.
	Continuation     bool `json:"continuation,omitempty"`
	resolvedBindings *ChoreographyTaskBindings
	// boundInputsDigest is the inputs digest the first node binds in a
	// continuation's claim; it is never part of the signed document.
	boundInputsDigest string
}

// ChoreographyClaimSignableBytes binds the node key to the entire immutable
// claim, including its durable local lease and membership epoch.
func ChoreographyClaimSignableBytes(p ChoreographyClaimProposal) ([]byte, error) {
	p.IdentitySignature = choreographyProtocolMissingField
	p.resolvedBindings = nil
	return json.Marshal(p)
}

func SignChoreographyClaimProposal(p *ChoreographyClaimProposal, key ed25519.PrivateKey) error {
	if p == nil || len(key) != ed25519.PrivateKeySize {
		return fmt.Errorf(choreographyProtocolClaimKeySizeError)
	}
	document, err := ChoreographyClaimSignableBytes(*p)
	if err != nil {
		return err
	}
	p.IdentitySignature = base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, document))
	return nil
}

func VerifyChoreographyClaimIdentity(policy ChoreographyJoinPolicy, p ChoreographyClaimProposal) error {
	allowed, found := policy.AuthorizedNode(p.Node)
	if !found || !allowed.LateJoin {
		return nil
	}
	key, keyErr := base64.RawURLEncoding.DecodeString(allowed.IdentityPublicKey)
	signature, signatureErr := base64.RawURLEncoding.DecodeString(p.IdentitySignature)
	if keyErr != nil || signatureErr != nil || len(key) != ed25519.PublicKeySize ||
		len(signature) != ed25519.SignatureSize {
		return fmt.Errorf(choreographyProtocolClaimKeyEncodingError)
	}
	document, err := ChoreographyClaimSignableBytes(p)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(key), document, signature) {
		return fmt.Errorf(choreographyProtocolClaimSignatureError)
	}
	return nil
}

func (p ChoreographyClaimProposal) validate() error {
	if !p.ChoreographyRunBinding.valid() || p.Task == choreographyProtocolMissingField || p.Attempt < choreographyProtocolFirstAttempt ||
		p.Node == choreographyProtocolMissingField || p.Branch == choreographyProtocolMissingField || p.ExpectedOID == choreographyProtocolMissingField || p.ExpectedLedgerOID == choreographyProtocolMissingField ||
		p.GraphRootOID == choreographyProtocolMissingField || p.ProposalID == choreographyProtocolMissingField ||
		p.MembershipEpochOID == choreographyProtocolMissingField || p.CapacityAuthorityID == choreographyProtocolMissingField ||
		p.LeaseIntentID == choreographyProtocolMissingField || p.LeaseWeight < choreographyProtocolMinimumLeaseWeight {
		return fmt.Errorf(choreographyProtocolClaimIncompleteError)
	}
	if err := p.validateInputIdentity(); err != nil {
		return err
	}
	if p.PickupID != choreographyProtocolMissingField {
		if err := (ChoreographyPickupIdentity{Run: p.Run, Task: p.Task,
			Node: p.Node, PickupID: p.PickupID}).validate(); err != nil {
			return err
		}
	}
	return nil
}

// claimInputsDigest is the inputs digest the claim binds: the proposal's own,
// or for a continuation the one the first node bound from signed state.
func (p ChoreographyClaimProposal) claimInputsDigest() string {
	if p.Continuation {
		return p.boundInputsDigest
	}
	return p.InputsDigest
}

// isInputsDigestBound answers whether a signed claim document agrees with
// the inputs digest another signed object binds for it: an ordinary proposal
// carries that digest itself; a continuation leaves it unbound, and its claim
// event binds the digest every reader derives from the ledger (§28.3).
func (p ChoreographyClaimProposal) isInputsDigestBound(digest string) bool {
	if p.Continuation {
		return p.InputsDigest == choreographyProtocolMissingField && digest != choreographyProtocolMissingField
	}
	return p.InputsDigest == digest
}

// isFormOf answers whether the document has the form its claim event
// requires: a continuation exactly where the claim names its settlement
// transaction (§28.3).
func (p ChoreographyClaimProposal) isFormOf(event ChoreographyEvent) bool {
	return p.Continuation == (event.SettlementLedgerOID != choreographyProtocolMissingField)
}

// validateInputIdentity requires an ordinary proposal to bind its input
// identity and a continuation to leave it to the claim, so neither form can
// pass for the other.
func (p ChoreographyClaimProposal) validateInputIdentity() error {
	if !p.Continuation {
		if p.InputsDigest == choreographyProtocolMissingField {
			return fmt.Errorf(choreographyProtocolClaimIncompleteError)
		}
		return nil
	}
	if p.InputsDigest != choreographyProtocolMissingField || p.BindingsDigest != choreographyProtocolMissingField ||
		p.FrameBindingsDigest != choreographyProtocolMissingField || !p.Bindings.isUnbound() {
		return fmt.Errorf(choreographyProtocolContinuationBindsInputsError)
	}
	return nil
}

// ChoreographyResultProposal binds streamed result objects to the claim the
// first node persisted. PayloadSHA256 and PayloadBytes are checked while the
// body is copied to bounded temporary storage, before it can be imported.
type ChoreographyResultProposal struct {
	ChoreographyRunBinding
	Task          string `json:"task"`
	Attempt       int    `json:"attempt"`
	Node          string `json:"node"`
	Branch        string `json:"branch"`
	ClaimOID      string `json:"claimOid"`
	InputsDigest  string `json:"inputsDigest"`
	PickupID      string `json:"pickupId,omitempty"`
	PendingBranch string `json:"pendingBranch,omitempty"`
	PendingOID    string `json:"pendingOid,omitempty"`
	OutcomeBranch string `json:"outcomeBranch,omitempty"`
	ProposalID    string `json:"proposalId"`
	ResultDigest  string `json:"resultDigest"`
	PayloadBytes  int64  `json:"payloadBytes"`
	PayloadSHA256 string `json:"payloadSha256"`
}

func (p ChoreographyResultProposal) validate(maxBytes int64) error {
	if !p.ChoreographyRunBinding.valid() || p.Task == choreographyProtocolMissingField || p.Attempt < choreographyProtocolFirstAttempt ||
		p.Node == choreographyProtocolMissingField || p.Branch == choreographyProtocolMissingField || p.ClaimOID == choreographyProtocolMissingField ||
		p.InputsDigest == choreographyProtocolMissingField || p.ProposalID == choreographyProtocolMissingField || p.ResultDigest == choreographyProtocolMissingField ||
		p.PayloadBytes < choreographyProtocolNoPayloadBytes || p.PayloadBytes > maxBytes {
		return fmt.Errorf(choreographyProtocolResultIncompleteError)
	}
	if _, err := hex.DecodeString(p.PayloadSHA256); err != nil || len(p.PayloadSHA256) != choreographyProtocolPayloadDigestHexChars {
		return fmt.Errorf(choreographyProtocolPayloadDigestError)
	}
	if p.PickupID != choreographyProtocolMissingField || p.PendingBranch != choreographyProtocolMissingField ||
		p.PendingOID != choreographyProtocolMissingField || p.OutcomeBranch != choreographyProtocolMissingField {
		pendingBranch, err := FormatChoreographyPendingBranch(ChoreographyPickupIdentity{
			Run: p.Run, Task: p.Task, Node: p.Node, PickupID: p.PickupID})
		if err != nil {
			return err
		}
		if p.PendingBranch != pendingBranch || p.PendingOID == choreographyProtocolMissingField ||
			p.OutcomeBranch == choreographyProtocolMissingField {
			return fmt.Errorf(choreographyProtocolResultIncompleteError)
		}
	}
	return nil
}

// ChoreographyReceipt is signed by the first node after its Git CAS settles.
// Accepted means the exact claim or result was persisted. A failed attempt's
// result does not by itself declare the logical task terminal.
type ChoreographyReceipt struct {
	ChoreographyRunBinding
	Kind              MessageKind `json:"kind"`
	Task              string      `json:"task"`
	Attempt           int         `json:"attempt"`
	Node              string      `json:"node"`
	ProposalID        string      `json:"proposalId"`
	ProposalDigest    string      `json:"proposalDigest"`
	Branch            string      `json:"branch"`
	OID               string      `json:"oid"`
	GraphRootOID      string      `json:"graphRootOid,omitempty"`
	AssignmentOID     string      `json:"assignmentOid,omitempty"`
	PickupID          string      `json:"pickupId,omitempty"`
	PickupDeadlineUTC string      `json:"pickupDeadlineUtc,omitempty"`
	Accepted          bool        `json:"accepted"`
	// Cursor is the exact signed accepted-event position. A peer starts its
	// finality wait here, never at the run's root or a later ledger head.
	Cursor ChoreographyEventCursor `json:"cursor,omitempty"`
	// Refused is definitive only with a signed FenceOID naming a durable
	// ledger epoch after the proposal's ExpectedLedgerOID. Pending/unknown
	// responses never set it.
	Refused       bool   `json:"refused,omitempty"`
	FenceOID      string `json:"fenceOid,omitempty"`
	FenceSequence uint64 `json:"fenceSequence,omitempty"`
	RefusalReason string `json:"refusalReason,omitempty"`
	CapacityScope string `json:"capacityScope,omitempty"`
	Budget        string `json:"budget,omitempty"`
	Terminal      bool   `json:"terminal"`
}

// ChoreographyReceiptQuery settles an unanswered response without repeating
// the streamed payload or authorizing a different participant to adopt it.
type ChoreographyReceiptQuery struct {
	ChoreographyRunBinding
	GraphRootOID      string      `json:"graphRootOid,omitempty"`
	Kind              MessageKind `json:"kind"`
	Task              string      `json:"task"`
	Attempt           int         `json:"attempt"`
	Branch            string      `json:"branch"`
	Node              string      `json:"node"`
	ProposalID        string      `json:"proposalId"`
	ProposalDigest    string      `json:"proposalDigest"`
	ExpectedOID       string      `json:"expectedOid,omitempty"`
	ExpectedLedgerOID string      `json:"expectedLedgerOid,omitempty"`
}

// ChoreographyEventRequest asks for the earliest as-yet-unapplied signed
// frontier changes after one exact durable ledger cursor.
type ChoreographyEventRequest struct {
	ChoreographyRunBinding
	Node      string                  `json:"node"`
	Cursor    ChoreographyEventCursor `json:"cursor"`
	MaxEvents int                     `json:"maxEvents"`
}

// ChoreographyEventWaitRequest asks the first node to hold an event request
// until its feed head passes the cursor or the wait elapses, whichever comes
// first. The answer is the same signed, read-only page an event request gets.
// It has a path and a message kind of its own, so a first node that predates
// it answers 404 and the node keeps polling.
type ChoreographyEventWaitRequest struct {
	ChoreographyEventRequest
	WaitMilliseconds int64 `json:"waitMilliseconds"`
}

// choreographyEventWaitMaximum bounds how long one event request is held. It
// is below one second, the shortest contact-loss, cancel-reply, admission or
// task deadline a configuration can state, so a held request can never be
// what makes such a deadline fire.
const choreographyEventWaitMaximum = 900 * time.Millisecond

// ChoreographyProbeReply answers a signed exact preflight assignment without
// giving the peer any Git push credential. The first node persists the probe
// claim and result before it accepts the node into this run's pool.
type ChoreographyProbeReply struct {
	ChoreographyRunBinding
	Node          string     `json:"node"`
	Branch        string     `json:"branch"`
	AssignmentOID string     `json:"assignmentOid"`
	Report        NodeReport `json:"report"`
}

// ChoreographyAckProposal acknowledges only the exact cancellation this
// choreographer observed. The first node CAS-pushes Ack after validation;
// a result/cancel race cannot be resolved by overwriting either state.
type ChoreographyAckProposal struct {
	ChoreographyRunBinding
	Task           string `json:"task"`
	Attempt        int    `json:"attempt"`
	Node           string `json:"node"`
	Branch         string `json:"branch"`
	CancelOID      string `json:"cancelOid"`
	AssignmentOID  string `json:"assignmentOid"`
	Phase          string `json:"phase,omitempty"`
	CommandStarted bool   `json:"commandStarted,omitempty"`
	ProposalID     string `json:"proposalId"`
}

// ChoreographyProposalDigest binds a proposal ID to every effective field.
// The JSON uses the protocol struct, so equivalent field order on the wire
// does not create a different logical proposal.
func ChoreographyProposalDigest(proposal any) (string, error) {
	switch proposal.(type) {
	case ChoreographyClaimProposal, ChoreographyResultProposal, ChoreographyAckProposal, ChoreographyDrainProposal:
	default:
		return choreographyProtocolMissingField, fmt.Errorf(choreographyProtocolUnsupportedProposalError)
	}
	document, err := json.Marshal(proposal)
	if err != nil {
		return choreographyProtocolMissingField, err
	}
	sum := sha256.Sum256(document)
	return hex.EncodeToString(sum[:]), nil
}

func FormatClaimReceiptQuery(p ChoreographyClaimProposal) (ChoreographyReceiptQuery, error) {
	digest, err := ChoreographyProposalDigest(p)
	return claimReceiptQuery(p, digest), err
}

func claimReceiptQuery(p ChoreographyClaimProposal, digest string) ChoreographyReceiptQuery {
	return ChoreographyReceiptQuery{ChoreographyRunBinding: p.ChoreographyRunBinding,
		GraphRootOID: p.GraphRootOID,
		Kind:         choreographyClaimKind, Task: p.Task, Attempt: p.Attempt, Branch: p.Branch,
		Node: p.Node, ProposalID: p.ProposalID, ProposalDigest: digest,
		ExpectedOID: p.ExpectedOID, ExpectedLedgerOID: p.ExpectedLedgerOID}
}

func FormatResultReceiptQuery(p ChoreographyResultProposal) (ChoreographyReceiptQuery, error) {
	digest, err := ChoreographyProposalDigest(p)
	return ChoreographyReceiptQuery{ChoreographyRunBinding: p.ChoreographyRunBinding,
		Kind: choreographyResultKind, Task: p.Task, Attempt: p.Attempt, Branch: p.Branch,
		Node: p.Node, ProposalID: p.ProposalID, ProposalDigest: digest}, err
}

func FormatAckReceiptQuery(p ChoreographyAckProposal) (ChoreographyReceiptQuery, error) {
	digest, err := ChoreographyProposalDigest(p)
	return ChoreographyReceiptQuery{ChoreographyRunBinding: p.ChoreographyRunBinding,
		Kind: MessageAck, Task: p.Task, Attempt: p.Attempt, Branch: p.Branch,
		Node: p.Node, ProposalID: p.ProposalID, ProposalDigest: digest}, err
}
