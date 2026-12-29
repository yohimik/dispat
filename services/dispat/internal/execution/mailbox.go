// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// One endpoint, read and written as a mailbox.
//
// Everything a party does to a coordination branch happens here: create it,
// advance it, see what has moved, read what a tip carries, and close it
// again. The Git operations themselves are gitx's; what this file owns is the
// protocol's use of them, which is what neither party should be writing twice.
//
// Four properties are worth stating because they are the reason for the
// shape of the code rather than an accident of it. Every write is one
// compare-and-swap push, so a lost race is answered by re-reading rather than
// by retrying. A push whose outcome git could not report is settled by reading
// the remote, never by pushing again: the chain of one attempt is strictly
// linear, so the object this party wrote is either the tip, an ancestor of the
// tip, or not on the branch at all. Every read resolves an exact object id and
// then reads from that object, never from a ref whose tip can still move
// (§28.4). And every document is read with a stated ceiling, because a mailbox
// is written to by other machines.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

// transportx is what a mailbox needs of a Git remote: the compare-and-swap
// pushes, the poll, the fetch into a private namespace and the batched close.
//
// It is declared here, at the consumer, rather than taken from gitx, because
// this is the list of operations the protocol actually depends on: a fake
// standing in for it in a test has to answer these and nothing else, and a
// method added to gitx for somebody else cannot silently become part of what
// a mailbox may do.
type transportx interface {
	PushCreate(ctx context.Context, remote, oid, branch string) error
	PushCreateAtomic(ctx context.Context, remote string, refs []gitx.CreateRef) error
	PushAdvance(ctx context.Context, remote, oid, branch, expectedOld string) error
	PushAtomicAdvances(ctx context.Context, remote string, refs []gitx.BranchAdvance) error
	ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error)
	ListRemoteHeadsExact(ctx context.Context, remote string, branches []string) ([]gitx.RemoteHead, error)
	FetchRefs(ctx context.Context, remote string, branches []string) error
	DeleteRemoteBranchesLease(ctx context.Context, remote string, leases []gitx.BranchLease) ([]gitx.BranchOutcome, error)
	DeleteLocalTransportRefs(ctx context.Context, branches []string) error
	ResolveFetchedCommit(ctx context.Context, localRef, wantOID string, maxDepth int) error
	ResolveFetchedCommitTip(ctx context.Context, localRef, wantOID string, maxDepth int) (string, error)
	ResolveCommit(ctx context.Context, rev string) (string, error)
}

// GitMailbox is one endpoint together with the local object store the
// messages of that endpoint are written and read in.
//
// The two are separate on purpose. An orchestrator's store is the repository
// it is releasing, where transport objects are unreachable garbage the moment
// their refs are deleted; a serving node's store is a bare cache of its own,
// which is dispensable and can be thrown away between two messages. Neither
// ever grows a local branch: the only refs a mailbox writes locally are the
// fetched ones under refs/dispat-transport/, and they are deleted on close.
type GitMailbox struct {
	endpoint string
	remote   transportx
	plumbing *gitx.LocalGitx
	signer   *Signer
	log      zerolog.Logger
	maxDepth int
	// memo makes one mailbox serve several goroutines: a run dispatches its
	// tasks concurrently while one poller watches for their replies, and a
	// serving node answers a task while its own poll goes on. It guards the
	// three maps below and nothing else, and it is never held across a git
	// invocation: a push of a task's outputs can take as long as the outputs
	// are large, and a poll, a withdrawal or the read of an authorization
	// that expires in two minutes must not wait behind it. Pushes, listings,
	// object writes and reads are safe to run at once; what is not is two
	// writers of this store's own transport refs, which refs orders.
	memo     sync.Mutex
	observed map[string]string
	// quarantined are the branches whose objects this party could not fetch,
	// remembered so that the warning they produce is written once rather than
	// on every tick. A quarantined branch is still polled: what is refused is
	// the attempt to read it, and a branch that moves again is tried again.
	quarantined map[string]bool
	// fetched are the branches this process fetched into the transport
	// namespace, which are the local refs it removes again: on close, and as
	// soon as a poll finds the branch gone from the remote.
	fetched map[string]bool
	// store is the transport-ref state every mailbox of the same store
	// shares: one writer at a time, and which fetched refs another mailbox
	// still holds (see mailboxStoreState).
	store     *mailboxStoreState
	fetchSize int
	documents mailboxObjectCache[mailboxDocumentKey, mailboxSignedDocument]
	trees     mailboxObjectCache[string, transportTree]

	// onVanished hears the branches a poll found gone. Only a serving node
	// sets it, before its poll starts, and only its poll goroutine observes.
	onVanished func([]string)
}

// maxChainDepth bounds how far below a fetched ref's tip an object may sit
// and still be read as part of that attempt. A v2 task's first-parent chain
// begins with a reservation, then assignment, claim and result (or a legacy
// ready/go and cancellation path); carrier parents are deliberately excluded.
const maxChainDepth = 8

const (
	choreographyMailboxMissingCarrierOID          = ""
	choreographyMailboxNoCarrierParents           = 0
	choreographyMailboxFirstParentIndex           = 0
	choreographyMailboxFinalParentOffset          = 1
	choreographyMailboxMinimumAttempt             = 1
	choreographyMailboxReservationRootParentCount = 0
	choreographyMailboxBootstrapParentCount       = 1
	choreographyMailboxHistoryPhasesPerAttempt    = 6
	choreographyMailboxCarrierSeen                = true
	choreographyMailboxProbeNeedsCarriersError    = "execution: pinned probe needs source carriers"
	choreographyMailboxRepeatedProbeCarrierError  = "execution: repeated or missing probe carrier"
	choreographyMailboxBootstrapDuplicateError    = "execution: bootstrap duplicates a source snapshot"
	choreographyMailboxCarrierSetMismatchError    = "execution: probe carriers differ from signed snapshots"
	choreographyMailboxSourceParentOrderError     = "execution: probe source parents are out of order"
	choreographyMailboxBootstrapParentOrderError  = "execution: probe bootstrap parent is out of order"
	choreographyMailboxUnsignedProbeCarrierError  = "execution: probe carrier is unsigned"
	mailboxNoStepsCount                           = 0
	mailboxNoStepsError                           = "execution: a chain of messages needs at least one"
)

const (
	// abandonedRefLockAge is how old a ref lock in a node's own cache has to
	// be before the node calls it abandoned: git holds a ref's lock for as
	// long as writing that one ref takes, and a git this process ended is gone
	// within gitx's wait delay of being told to stop.
	abandonedRefLockAge = 10 * time.Second

	mailboxBranchesLogField                = "branches"
	mailboxRefsLogField                    = "refs"
	mailboxAbandonedRefLocksRemovedMessage = "ref locks an ended process left in this node's cache were removed"
	mailboxAbandonedRefLocksFailedMessage  = "the ref locks an ended process left in this node's cache could " +
		"not all be removed"
	mailboxRetiredLockFilesRemovedMessage = "the worktree removal lock file an earlier version took in this node's cache was removed"
	mailboxRetiredLockFilesFailedMessage  = "the worktree removal lock file an earlier version took in this node's cache could not be removed"
	mailboxAbandonedRefLocksRetryMessage  = "the fetch met ref locks an ended process left; it is made once more"
)

// NewGitMailbox opens a mailbox on one endpoint, with git as both the
// transport and the local object store.
//
// The two roles are one argument because they are one repository: the objects
// a push sends are the objects the local store holds, and handing the
// protocol two different repositories would be handing it a store whose
// contents nothing guarantees.
func NewGitMailbox(endpoint string, git *gitx.LocalGitx, signer *Signer, log zerolog.Logger) *GitMailbox {
	// Every protocol object is read by exact ID, again and again over a run:
	// keep those answers instead of starting a git process for each.
	if git != nil {
		git.RememberImmutableObjects()
	}
	return &GitMailbox{
		endpoint:    endpoint,
		remote:      git,
		plumbing:    git,
		signer:      signer,
		log:         log,
		maxDepth:    maxChainDepth,
		observed:    map[string]string{},
		quarantined: map[string]bool{},
		fetched:     map[string]bool{},
		store:       mailboxStoreFor(git),
		fetchSize:   gitx.MaxTransportBatch,
	}
}

// PrepareAssignment writes one assignment into the local object store and
// answers the commit it will travel as. Nothing leaves this machine.
//
// Preparing and offering are two steps so that the caller can make the
// commit its own before anybody else can see it: the branch is registered with
// the poller, bound to this object and recorded for cleanup before the push,
// so a node quick enough to claim between the push and the next line is still
// heard, and a push whose outcome is unknown still leaves a ref this run
// closes.
func (m *GitMailbox) PrepareAssignment(ctx context.Context, message *Assignment) (string, error) {
	document, err := json.Marshal(message)
	if err != nil {
		return "", fmt.Errorf("execution: writing the assignment document: %w", err)
	}
	return m.commitMessage(ctx, MessageAssignment, document, nil, nil)
}

// PreparePinnedProbe makes the initial planning snapshots direct parents of
// the signed probe. A v3 probe also carries its signed bootstrap as the last
// parent. The first parent remains a source commit for the probe chain.
func (m *GitMailbox) PreparePinnedProbe(ctx context.Context, message *Assignment, parents []string) (string, error) {
	if message == nil || message.Kind != KindProbe || message.PinnedInputs == nil || len(parents) == choreographyMailboxNoCarrierParents {
		return choreographyMailboxMissingCarrierOID, fmt.Errorf(choreographyMailboxProbeNeedsCarriersError)
	}
	want := make(map[string]bool, len(message.PinnedInputs.Repositories))
	for _, repo := range message.PinnedInputs.Repositories {
		if repo.Snapshot == choreographyMailboxMissingCarrierOID || want[repo.Snapshot] {
			return choreographyMailboxMissingCarrierOID, fmt.Errorf(choreographyMailboxRepeatedProbeCarrierError)
		}
		want[repo.Snapshot] = choreographyMailboxCarrierSeen
	}
	if message.BootstrapOID != choreographyMailboxMissingCarrierOID {
		if want[message.BootstrapOID] {
			return choreographyMailboxMissingCarrierOID, fmt.Errorf(choreographyMailboxBootstrapDuplicateError)
		}
		want[message.BootstrapOID] = choreographyMailboxCarrierSeen
	}
	if len(want) != len(parents) {
		return choreographyMailboxMissingCarrierOID, fmt.Errorf(choreographyMailboxCarrierSetMismatchError)
	}
	for index, repo := range message.PinnedInputs.Repositories {
		if parents[index] != repo.Snapshot {
			return choreographyMailboxMissingCarrierOID, fmt.Errorf(choreographyMailboxSourceParentOrderError)
		}
	}
	if message.BootstrapOID != choreographyMailboxMissingCarrierOID && parents[len(parents)-choreographyMailboxFinalParentOffset] != message.BootstrapOID {
		return choreographyMailboxMissingCarrierOID, fmt.Errorf(choreographyMailboxBootstrapParentOrderError)
	}
	for _, oid := range parents {
		if !want[oid] {
			return choreographyMailboxMissingCarrierOID, fmt.Errorf(choreographyMailboxUnsignedProbeCarrierError)
		}
	}
	document, err := json.Marshal(message)
	if err != nil {
		return choreographyMailboxMissingCarrierOID, err
	}
	return m.commitMessage(ctx, MessageAssignment, document, parents, nil)
}

// PrepareAssignmentOnReservation binds the selected task to its existing
// reservation and carries its exact source snapshots and admitted input
// results as secondary parents. The push of this assignment transports all
// reachable objects without creating snapshot or relay refs later in a run.
func (m *GitMailbox) PrepareAssignmentOnReservation(ctx context.Context, message *Assignment, reservationOID string) (string, error) {
	if message == nil || reservationOID == "" {
		return "", fmt.Errorf("execution: assignment and reservation are required")
	}
	carriers, err := assignmentCarrierOIDs(message)
	if err != nil {
		return "", err
	}
	for _, carrier := range carriers {
		if carrier == reservationOID {
			return "", fmt.Errorf("execution: a carrier duplicates the reservation")
		}
	}
	document, err := json.Marshal(message)
	if err != nil {
		return "", fmt.Errorf("execution: writing the assignment document: %w", err)
	}
	return m.commitMessage(ctx, MessageAssignment, document, append([]string{reservationOID}, carriers...), nil)
}

// PrepareSlotNotice writes one signed dispatch-index value. Initial notices
// have no parent; every later notice extends that slot's first-parent chain.
func (m *GitMailbox) PrepareSlotNotice(ctx context.Context, notice *SlotNotice, previousOID string) (string, error) {
	if notice == nil {
		return "", fmt.Errorf("execution: a slot notice is required")
	}
	parents := []string(nil)
	if previousOID != "" {
		parents = []string{previousOID}
	}
	document, err := json.Marshal(notice)
	if err != nil {
		return "", fmt.Errorf("execution: writing the slot notice: %w", err)
	}
	return m.commitMessage(ctx, MessageSlot, document, parents, nil)
}

// Activation is the exact pair of refs one transaction makes visible: a
// reserved task becomes an assignment as its selected node's fixed slot
// points at that assignment. Neither ref may be overwritten from another
// observed value.
type Activation struct {
	TaskBranch     string
	ReservationOID string
	AssignmentOID  string
	SlotBranch     string
	SlotOldOID     string
	SlotNewOID     string
}

// ActivateReserved moves both task and dispatch slot in one remote atomic
// push. A lost response is settled by reading both refs: the task may already
// have advanced to Claim or Result, but the slot must hold the exact signed
// notice this call prepared. No branch is pushed again after an unknown
// outcome.
func (m *GitMailbox) ActivateReserved(ctx context.Context, activation Activation) error {
	refs := []gitx.BranchAdvance{
		{Branch: activation.TaskBranch, OID: activation.AssignmentOID, ExpectedOld: activation.ReservationOID},
		{Branch: activation.SlotBranch, OID: activation.SlotNewOID, ExpectedOld: activation.SlotOldOID},
	}
	err := m.remote.PushAtomicAdvances(ctx, m.endpoint, refs)
	if err != nil {
		taskLanded, taskReadErr := m.readOwnPush(ctx, activation.TaskBranch, activation.AssignmentOID)
		slotTip, slotReadErr := m.readRemoteTip(ctx, activation.SlotBranch)
		if taskReadErr != nil || slotReadErr != nil || !taskLanded || slotTip != activation.SlotNewOID {
			resolution := pushUnknown
			if taskReadErr == nil && slotReadErr == nil &&
				(errors.Is(err, gitx.ErrLeaseRejected) || errors.Is(err, gitx.ErrRemoteRefused)) {
				resolution = pushNotLanded
			}
			return &messagePushError{
				cause:      fmt.Errorf("execution: activating %s and %s: %w", activation.TaskBranch, activation.SlotBranch, err),
				resolution: resolution, oid: activation.AssignmentOID,
			}
		}
	}
	m.rememberObserved(activation.TaskBranch, activation.AssignmentOID)
	m.rememberObserved(activation.SlotBranch, activation.SlotNewOID)
	return nil
}

// assignmentCarrierOIDs is the sorted set of commits an assignment declares
// as its complete source/input envelope. Duplicated references need just one
// Git parent, but an empty object id cannot name a carried input.
func assignmentCarrierOIDs(message *Assignment) ([]string, error) {
	seen := map[string]bool{}
	for _, repository := range message.Repositories {
		if repository.Snapshot == "" {
			return nil, fmt.Errorf("execution: a repository has no snapshot")
		}
		seen[repository.Snapshot] = true
	}
	for _, input := range message.Inputs {
		if input.Commit == "" {
			return nil, fmt.Errorf("execution: an input has no result commit")
		}
		seen[input.Commit] = true
	}
	carriers := make([]string, 0, len(seen))
	for oid := range seen {
		carriers = append(carriers, oid)
	}
	sort.Strings(carriers)
	return carriers, nil
}

// VerifiedCarriers is an authenticated assignment with its exact direct input
// parents indexed for repeated result reads. Its maps never change after the
// initial verification.
type VerifiedCarriers struct {
	Assignment Assignment
	mailbox    *GitMailbox
	inputs     map[string]struct{}
}

// OpenCarriedAssignment verifies the signed assignment and its exact carrier
// parents once. Its first parent must be a signed reservation for the same
// run, task, attempt, generation, plan and branch. The returned view may read
// each declared result without repeating the parent walk for every input.
func (m *GitMailbox) OpenCarriedAssignment(ctx context.Context, assignmentOID string, maxBytes int64) (*VerifiedCarriers, error) {
	parents, err := m.plumbing.CommitParents(ctx, assignmentOID)
	if err != nil || len(parents) == 0 {
		return nil, &Rejection{Reason: ReasonChain}
	}
	tree, err := m.readTree(ctx, assignmentOID)
	if err != nil {
		return nil, err
	}
	if tree.kind != MessageAssignment {
		return nil, &Rejection{Reason: ReasonChain}
	}
	document, err := m.Read(ctx, ChainTip{OID: assignmentOID, Kind: tree.kind, document: tree.document, signature: tree.signature}, maxBytes)
	if err != nil {
		return nil, err
	}
	var assignment Assignment
	if err := json.Unmarshal(document, &assignment); err != nil {
		return nil, &Rejection{Reason: ReasonUnreadable}
	}
	want, err := assignmentCarrierOIDs(&assignment)
	if err != nil {
		return nil, &Rejection{Reason: ReasonChain}
	}
	got := append([]string(nil), parents[1:]...)
	sort.Strings(got)
	if len(got) != len(want) {
		return nil, &Rejection{Reason: ReasonChain}
	}
	for i := range got {
		if got[i] != want[i] || got[i] == parents[0] {
			return nil, &Rejection{Reason: ReasonChain}
		}
	}
	reservationOID := parents[choreographyMailboxFirstParentIndex]
	if assignment.Protocol == ChoreographyProtocolVersion {
		// A retry offer extends the same logical task branch after its signed
		// decision. Follow only the bounded first-parent attempt history.
		for steps := choreographyMailboxNoCarrierParents; steps < models.MaximumExecutionMaxAttempts*choreographyMailboxHistoryPhasesPerAttempt; steps++ {
			prior, err := m.readTree(ctx, reservationOID)
			if err != nil {
				return nil, err
			}
			if prior.kind == MessageReservation {
				break
			}
			if prior.kind != choreographyDecisionKind && prior.kind != choreographyClaimKind &&
				prior.kind != choreographyResultKind && prior.kind != MessageAck &&
				prior.kind != MessageCancel && prior.kind != MessageAssignment {
				return nil, &Rejection{Reason: ReasonChain}
			}
			priorBytes, err := m.Read(ctx, ChainTip{OID: reservationOID, Kind: prior.kind,
				document: prior.document, signature: prior.signature}, maxBytes)
			if err != nil {
				return nil, err
			}
			var identity struct {
				Run, Generation, PlanDigest, Task, Branch string
				Attempt                                   int
			}
			if json.Unmarshal(priorBytes, &identity) != nil ||
				identity.Run != assignment.Run || identity.Generation != assignment.Generation ||
				identity.PlanDigest != assignment.PlanDigest || identity.Task != assignment.Task ||
				identity.Branch != assignment.Branch || identity.Attempt < choreographyMailboxMinimumAttempt ||
				identity.Attempt > assignment.Attempt {
				return nil, &Rejection{Reason: ReasonChain}
			}
			ancestors, err := m.plumbing.CommitParents(ctx, reservationOID)
			if err != nil || len(ancestors) == choreographyMailboxNoCarrierParents {
				return nil, &Rejection{Reason: ReasonChain}
			}
			reservationOID = ancestors[choreographyMailboxFirstParentIndex]
		}
	}
	reservationTree, err := m.readTree(ctx, reservationOID)
	if err != nil {
		return nil, err
	}
	if reservationTree.kind != MessageReservation {
		return nil, &Rejection{Reason: ReasonChain}
	}
	reservationParents, err := m.plumbing.CommitParents(ctx, reservationOID)
	if err != nil || assignment.Protocol != ChoreographyProtocolVersion && len(reservationParents) != choreographyMailboxReservationRootParentCount ||
		assignment.Protocol == ChoreographyProtocolVersion && len(reservationParents) != choreographyMailboxBootstrapParentCount {
		return nil, &Rejection{Reason: ReasonChain}
	}
	reservationBytes, err := m.Read(ctx, ChainTip{OID: reservationOID, Kind: reservationTree.kind, document: reservationTree.document, signature: reservationTree.signature}, maxBytes)
	if err != nil {
		return nil, err
	}
	var reservation Reservation
	if err := json.Unmarshal(reservationBytes, &reservation); err != nil {
		return nil, &Rejection{Reason: ReasonUnreadable}
	}
	if reservation.Header.Run != assignment.Header.Run ||
		reservation.Header.PlanDigest != assignment.Header.PlanDigest ||
		reservation.Header.Task != assignment.Header.Task ||
		(assignment.Protocol != ChoreographyProtocolVersion && reservation.Header.Attempt != assignment.Header.Attempt) ||
		reservation.Header.Kind != assignment.Header.Kind ||
		reservation.Header.Protocol != assignment.Header.Protocol ||
		reservation.Header.Generation != assignment.Header.Generation ||
		reservation.Header.Branch != assignment.Header.Branch || reservation.Header.Node != "" {
		return nil, &Rejection{Reason: ReasonChain}
	}
	if assignment.Protocol == ChoreographyProtocolVersion {
		if reservation.BootstrapOID == choreographyMailboxMissingCarrierOID || reservationParents[choreographyMailboxFirstParentIndex] != reservation.BootstrapOID ||
			!validChoreographyAttemptLimit(reservation.MaxAttempts) || assignment.Attempt > reservation.MaxAttempts {
			return nil, &Rejection{Reason: ReasonChain}
		}
		if assignment.BootstrapOID != reservation.BootstrapOID || assignment.GraphDigest == choreographyMailboxMissingCarrierOID ||
			assignment.Weight <= choreographyMailboxNoCarrierParents {
			return nil, &Rejection{Reason: ReasonChain}
		}
	}
	inputs := make(map[string]struct{}, len(assignment.Inputs))
	for _, input := range assignment.Inputs {
		inputs[input.Commit] = struct{}{}
	}
	return &VerifiedCarriers{Assignment: assignment, mailbox: m, inputs: inputs}, nil
}

// VerifyAssignmentCarriers authenticates the assignment and checks its exact
// direct carrier parents. Call OpenCarriedAssignment when reading many inputs.
func (m *GitMailbox) VerifyAssignmentCarriers(ctx context.Context, assignmentOID string, maxBytes int64) (*Assignment, error) {
	view, err := m.OpenCarriedAssignment(ctx, assignmentOID, maxBytes)
	if err != nil {
		return nil, err
	}
	return &view.Assignment, nil
}

// ReadCarriedResult reads an input result only when its commit is a direct
// secondary parent of the authenticated assignment. Mere local object
// existence or reachability through another history is insufficient.
func (m *GitMailbox) ReadCarriedResult(ctx context.Context, assignmentOID, resultOID string, maxBytes int64) ([]byte, error) {
	view, err := m.OpenCarriedAssignment(ctx, assignmentOID, maxBytes)
	if err != nil {
		return nil, err
	}
	return view.ReadResult(ctx, resultOID, maxBytes)
}

// ReadResult reads a signed result only when this verified assignment
// declared it as an input. OpenCarriedAssignment already proved that every
// declared input is an exact direct parent.
func (v *VerifiedCarriers) ReadResult(ctx context.Context, resultOID string, maxBytes int64) ([]byte, error) {
	if _, declared := v.inputs[resultOID]; !declared {
		return nil, &Rejection{Reason: ReasonChain}
	}
	tree, err := v.mailbox.readTree(ctx, resultOID)
	if err != nil {
		return nil, err
	}
	if tree.kind != MessageResult {
		return nil, &Rejection{Reason: ReasonUnreadable}
	}
	return v.mailbox.Read(ctx, ChainTip{OID: resultOID, Kind: tree.kind, document: tree.document, signature: tree.signature}, maxBytes)
}

// Offer creates a branch at a prepared commit, create-only, and answers what
// became of it once the remote has been asked.
//
// Create-only is what makes two orchestrators offering the same name produce
// exactly one winner, and it is also why nothing here retries: a name that is
// taken is a name this run did not choose, and 128 bits of randomness say
// that did not happen. A push that reported no outcome is read back rather
// than pushed again. The error is the push's own, and nil only for an offer
// that landed on the first answer.
func (m *GitMailbox) Offer(ctx context.Context, branch, oid string) (pushResolution, error) {
	err := m.remote.PushCreate(ctx, m.endpoint, oid, branch)
	if err == nil {
		// Remembered as observed at the value this run put there, so the next
		// poll reports the branch only once the other side has moved it.
		m.rememberObserved(branch, oid)
		if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug("assignment created",
				logger.Str("branch", branch),
				logger.Str("commit", oid))
		}
		return pushLanded, nil
	}
	resolution := m.resolveOwnPush(ctx, branch, oid, err)
	if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("the assignment push did not answer cleanly",
			logger.Err(err),
			logger.Str("branch", branch),
			logger.Str("commit", oid),
			logger.Str("resolution", resolution.String()))
	}
	return resolution, fmt.Errorf("execution: offering %s: %w", branch, err)
}

// Advance writes the next message of a branch this party may write, under a
// lease over the value it believes the branch holds.
//
// A push that did not report success is settled by reading the remote and
// never by pushing again: a message this party wrote may already be the tip,
// or sit under whatever the other party wrote on top of it, and either way it
// landed. A message that provably did not land, and one whose fate the reads
// could not establish, come back as a messagePushError saying which.
func (m *GitMailbox) Advance(ctx context.Context, branch, expectedOld string, kind MessageKind,
	document []byte, carried []gitx.TreeEntry) (string, error) {
	oid, err := m.commitMessage(ctx, kind, document, []string{expectedOld}, carried)
	if err != nil {
		return "", err
	}
	if err := m.pushAdvance(ctx, branch, expectedOld, oid, kind); err != nil {
		return "", err
	}
	return oid, nil
}

// MessageStep is one message of a chain AdvanceChain writes.
type MessageStep struct {
	Kind     MessageKind
	Document []byte
}

// AdvanceChain writes several messages of a branch this party may write,
// each on top of the one before, and moves the branch to the last of them
// in one push under a lease over expectedOld. It answers each message's
// commit. The branch never holds the earlier messages alone; a reader sees
// the chain whole or not at all, and a push that did not report success is
// settled as Advance settles one.
func (m *GitMailbox) AdvanceChain(ctx context.Context, branch, expectedOld string, steps []MessageStep) ([]string, error) {
	if len(steps) == mailboxNoStepsCount {
		return nil, fmt.Errorf(mailboxNoStepsError)
	}
	oids := make([]string, 0, len(steps))
	parent := expectedOld
	for _, step := range steps {
		oid, err := m.commitMessage(ctx, step.Kind, step.Document, []string{parent}, nil)
		if err != nil {
			return nil, err
		}
		oids = append(oids, oid)
		parent = oid
	}
	if err := m.pushAdvance(ctx, branch, expectedOld, parent, steps[len(steps)-1].Kind); err != nil {
		return nil, err
	}
	return oids, nil
}

// pushAdvance moves branch from expectedOld to the message oid this party
// wrote.
func (m *GitMailbox) pushAdvance(ctx context.Context, branch, expectedOld, oid string, kind MessageKind) error {
	if err := m.remote.PushAdvance(ctx, m.endpoint, oid, branch, expectedOld); err != nil {
		resolution := m.resolveOwnPush(ctx, branch, oid, err)
		if resolution != pushLanded {
			return &messagePushError{
				cause:      fmt.Errorf("execution: advancing %s to %s: %w", branch, kind, err),
				resolution: resolution, oid: oid,
			}
		}
		if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug("the update landed although its push did not say so",
				logger.Err(err),
				logger.Str("branch", branch),
				logger.Str("commit", oid))
		}
	}
	// The value this party wrote, and never a tip the settling read found: a
	// message the other party put on top of it is still to be delivered.
	m.rememberObserved(branch, oid)
	if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("coordination branch advanced",
			logger.Str("branch", branch),
			logger.Str("commit", oid),
			logger.Str(messageKindLogField, string(kind)))
	}
	return nil
}

// pushResolution is what a push this party made turned out to be once the
// remote had been asked: on the branch, provably not on it, or unknown.
type pushResolution int

const (
	pushLanded pushResolution = iota + 1
	pushNotLanded
	pushUnknown
)

// String names a resolution in a log line.
func (r pushResolution) String() string {
	switch r {
	case pushLanded:
		return "landed"
	case pushNotLanded:
		return "not-landed"
	default:
		return "unknown"
	}
}

// messagePushError is a message this party wrote whose push did not land, or
// whose landing could not be established. A local failure preparing the
// message is a plain error and never this type: no push happened.
//
// The resolution is the whole point. A message that provably never became the
// branch's value can be answered as if it was never written; one whose fate
// is unknown may already be what the other party is acting on, and even a
// branch later removed or reset does not say otherwise. The object id is kept
// so that a caller can recognise the message if it surfaces later.
type messagePushError struct {
	cause      error
	resolution pushResolution
	oid        string
}

func (e *messagePushError) Error() string { return e.cause.Error() }
func (e *messagePushError) Unwrap() error { return e.cause }

// ownPushReadPauses are the waits between the reads that settle a push whose
// outcome git could not report. A refusal gets one read; an unknown outcome
// gets three, because a push the network delayed can land after its client
// gave up, and the second and third reads are what see it.
var ownPushReadPauses = []time.Duration{time.Second, 2 * time.Second}

// resolveOwnPush settles one push this party made by reading the remote, and
// never pushes anything.
//
// A read finds the branch at the object (landed), with the object on the
// tip's first-parent chain (landed, and the other party already answered
// it), or elsewhere. A coordination chain is strictly linear, an assignment a
// root and every later message a single parent over the lease it was written
// under, so ancestry is the whole of the question. A definitive refusal whose
// tip does not descend from the object did not land; everything else, an
// unreadable remote included, is unknown.
//
// It never writes the memo. A tip found here is not a tip this party has
// handled: the poll has to deliver it, and remembering it here would make the
// poll skip it.
func (m *GitMailbox) resolveOwnPush(ctx context.Context, branch, oid string, pushErr error) pushResolution {
	isRefused := errors.Is(pushErr, gitx.ErrLeaseRejected) || errors.Is(pushErr, gitx.ErrRemoteRefused)
	reads := 1 + len(ownPushReadPauses)
	if isRefused {
		reads = 1
	}
	for read := 0; read < reads; read++ {
		if read > 0 && !pauseContext(ctx, ownPushReadPauses[read-1]) {
			break
		}
		isLanded, err := m.readOwnPush(ctx, branch, oid)
		if err != nil {
			if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug("the remote could not be read to settle a push",
					logger.Err(err),
					logger.Str("branch", branch),
					logger.Str("commit", oid))
			}
			continue
		}
		if isLanded {
			return pushLanded
		}
		if isRefused {
			return pushNotLanded
		}
	}
	return pushUnknown
}

// readOwnPush is one read of the remote on behalf of resolveOwnPush: whether
// the object is the branch's tip or on its first-parent chain.
func (m *GitMailbox) readOwnPush(ctx context.Context, branch, oid string) (bool, error) {
	tip, err := m.readRemoteTip(ctx, branch)
	if err != nil || tip == "" {
		return false, err
	}
	if tip == oid {
		return true, nil
	}
	if err := m.fetchRefs(ctx, []string{branch}); err != nil {
		return false, err
	}
	err = m.remote.ResolveFetchedCommit(ctx, gitx.TransportRefPrefix+branch, oid, m.maxDepth)
	if errors.Is(err, gitx.ErrCommitNotOnRef) {
		return false, nil
	}
	return err == nil, err
}

// readRemoteTip is where one branch sits on the remote, and the empty string
// for a branch the remote does not advertise.
func (m *GitMailbox) readRemoteTip(ctx context.Context, branch string) (string, error) {
	step := findJoinReadStep(ctx)
	if tip, found := step.tip(branch); found {
		return tip, nil
	}
	tip, err := m.listRemoteTip(ctx, branch)
	if err == nil {
		step.rememberTip(branch, tip)
	}
	return tip, err
}

// listRemoteTip is readRemoteTip's listing.
func (m *GitMailbox) listRemoteTip(ctx context.Context, branch string) (string, error) {
	heads, err := m.remote.ListRemoteHeads(ctx, m.endpoint, "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("execution: reading %s: %w", branch, err)
	}
	for _, head := range heads {
		if head.Name == branch {
			return head.OID, nil
		}
	}
	return "", nil
}

// readRemoteTips is where each of a few branches sits on the remote, read
// in one listing, with the empty string for a branch the remote does not
// advertise. One branch is read as readRemoteTip reads it.
func (m *GitMailbox) readRemoteTips(ctx context.Context, branches []string) (map[string]string, error) {
	tips := make(map[string]string, len(branches))
	if len(branches) == mailboxSingleBranchCount {
		tip, err := m.readRemoteTip(ctx, branches[0])
		tips[branches[0]] = tip
		return tips, err
	}
	step := findJoinReadStep(ctx)
	if step.areTipsKnown(branches) {
		for _, branch := range branches {
			tips[branch], _ = step.tip(branch)
		}
		return tips, nil
	}
	heads, err := m.remote.ListRemoteHeadsExact(ctx, m.endpoint, branches)
	if err != nil {
		return nil, fmt.Errorf("execution: reading %d branches: %w", len(branches), err)
	}
	for _, branch := range branches {
		tips[branch] = ""
	}
	for _, head := range heads {
		tips[head.Name] = head.OID
	}
	for _, branch := range branches {
		step.rememberTip(branch, tips[branch])
	}
	return tips, nil
}

// pauseContext waits for one pause and reports whether the context let it
// finish.
func pauseContext(ctx context.Context, pause time.Duration) bool {
	timer := time.NewTimer(pause)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// Observe polls the mailbox once and answers the branches whose tip is new or
// has moved since the last poll, their objects already fetched.
//
// One ls-remote per poll, whatever the mailbox holds, and a memo of what each
// branch was last seen at: an idle node with a hundred stale branches in its
// mailbox costs one invocation per tick and fetches nothing. Fetching is
// batched because a fetch names its refs on a command line, and a mailbox
// with more branches than one batch is fetched over several polls rather than
// in one unbounded invocation.
//
// isWanted, when it is given, decides before anything is fetched which of the
// moved branches this caller has any use for. An orchestrator watching a
// shared mailbox is interested in its own attempts and nothing else: another
// run's output trees are not fetched into its store, and a branch it does not
// want is not remembered either, so that it is reported the moment it becomes
// wanted. A branch the remote no longer advertises is forgotten, and its
// fetched ref is removed.
func (m *GitMailbox) Observe(ctx context.Context, pattern string, isWanted func(string) bool) ([]gitx.RemoteHead, error) {
	heads, err := m.remote.ListRemoteHeads(ctx, m.endpoint, pattern)
	if err != nil {
		return nil, fmt.Errorf("execution: polling %s: %w", gitx.RedactURL(m.endpoint), err)
	}
	moved, vanished := m.resolveMoved(pattern, heads, isWanted)
	return m.fetchMoved(ctx, moved, vanished)
}

// ObserveManyExact polls a bounded set of active task refs with one remote
// listing and one batched fetch. Unlike a namespace poll it never scans the
// inert reservation refs preallocated for other tasks or nodes. Each named
// ref keeps Observe's memo, retry, quarantine and vanished-ref behavior.
func (m *GitMailbox) ObserveManyExact(ctx context.Context, branches []string) ([]gitx.RemoteHead, error) {
	if len(branches) == 0 {
		return nil, nil
	}
	if len(branches) > gitx.MaxTransportBatch {
		return nil, fmt.Errorf("execution: %d exact refs exceed a transport batch: %w",
			len(branches), gitx.ErrTransportLimit)
	}
	heads, err := m.remote.ListRemoteHeadsExact(ctx, m.endpoint, branches)
	if err != nil {
		return nil, fmt.Errorf("execution: polling %d exact refs on %s: %w",
			len(branches), gitx.RedactURL(m.endpoint), err)
	}
	moved, vanished := m.resolveMovedExact(branches, heads)
	return m.fetchMoved(ctx, moved, vanished)
}

// fetchMoved is the common object/memo phase after either a wildcard or an
// exact listing has selected the changed refs and the refs now absent.
func (m *GitMailbox) fetchMoved(ctx context.Context, moved []gitx.RemoteHead, vanished []string) ([]gitx.RemoteHead, error) {
	m.dropVanished(ctx, vanished)
	if len(moved) > m.fetchSize {
		moved = moved[:m.fetchSize]
	}
	if len(moved) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(moved))
	for _, head := range moved {
		names = append(names, head.Name)
	}
	if err := m.fetchRefs(ctx, names); err != nil {
		return m.fetchSeparately(ctx, moved, err)
	}
	m.memo.Lock()
	defer m.memo.Unlock()
	for _, head := range moved {
		m.observed[head.Name] = head.OID
		delete(m.quarantined, head.Name)
	}
	return moved, nil
}

// resolveMovedExact applies the same memo comparison as a wildcard poll but
// forgets only refs this exact request named. A missing active task ref must
// never make a different run's cached ref disappear.
func (m *GitMailbox) resolveMovedExact(branches []string, heads []gitx.RemoteHead) ([]gitx.RemoteHead, []string) {
	wanted := make(map[string]bool, len(branches))
	for _, branch := range branches {
		wanted[branch] = true
	}
	m.memo.Lock()
	defer m.memo.Unlock()
	present := make(map[string]bool, len(heads))
	moved := make([]gitx.RemoteHead, 0, len(heads))
	for _, head := range heads {
		if !wanted[head.Name] {
			continue
		}
		present[head.Name] = true
		if m.observed[head.Name] != head.OID {
			moved = append(moved, head)
		}
	}
	var vanished []string
	for _, branch := range branches {
		if present[branch] {
			continue
		}
		delete(m.observed, branch)
		if m.fetched[branch] {
			vanished = append(vanished, branch)
		}
	}
	return moved, vanished
}

// resolveMoved compares one listing with the memo: the wanted branches whose
// tip is not the one last seen, and the fetched branches the pattern covers
// that the remote no longer advertises.
func (m *GitMailbox) resolveMoved(pattern string, heads []gitx.RemoteHead,
	isWanted func(string) bool) ([]gitx.RemoteHead, []string) {
	m.memo.Lock()
	defer m.memo.Unlock()
	present := make(map[string]bool, len(heads))
	moved := make([]gitx.RemoteHead, 0, len(heads))
	for _, head := range heads {
		present[head.Name] = true
		if m.observed[head.Name] == head.OID {
			if outputLog := executionLogger(m.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
				outputLog.Trace("coordination branch unchanged",
					logger.Str("branch", head.Name))
			}
			continue
		}
		if isWanted != nil && !isWanted(head.Name) {
			continue
		}
		moved = append(moved, head)
	}
	// A branch the mailbox no longer advertises is forgotten, so that a name
	// closed and later reused is not mistaken for one this node already saw.
	// Only the branches this listing could have named are asked about: a poll
	// of one branch says nothing about any other.
	for branch := range m.observed {
		if !present[branch] && isBranchListed(pattern, branch) {
			delete(m.observed, branch)
		}
	}
	var vanished []string
	for branch := range m.fetched {
		if !present[branch] && isBranchListed(pattern, branch) {
			vanished = append(vanished, branch)
		}
	}
	return moved, vanished
}

// isBranchListed reports whether a listing made with pattern would have named
// branch: the pattern is a ref, or a ref prefix ending in one wildcard.
func isBranchListed(pattern, branch string) bool {
	ref := "refs/heads/" + branch
	if prefix, isPrefix := strings.CutSuffix(pattern, "*"); isPrefix {
		return strings.HasPrefix(ref, prefix)
	}
	return ref == pattern
}

// dropVanished removes the fetched refs of branches the remote no longer
// holds. A failure is a leftover in a private namespace, retried by the next
// poll that finds the branch still gone, and never a failed poll.
func (m *GitMailbox) dropVanished(ctx context.Context, vanished []string) {
	if len(vanished) == 0 {
		return
	}
	if m.onVanished != nil {
		m.onVanished(vanished)
	}
	if err := m.deleteLocalRefs(ctx, vanished); err != nil {
		if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug("the fetched refs of closed coordination branches were not removed",
				logger.Err(err),
				logger.Int("branches", len(vanished)))
		}
	}
}

// fetchSeparately fetches one branch at a time after the batch failed, and
// answers the ones whose objects are here.
//
// The batch is the whole reason this exists. A fetch names every moved branch
// in one invocation, so a single ref nobody can fetch (a branch deleted
// between the poll and the fetch, an object a sender never pushed, a relay
// copied from an endpoint this party cannot read) fails the invocation and
// with it every other branch of the same tick. A node whose namespace holds
// one such ref would then never see any of its work again, which is a stall
// rather than a refusal. So the second attempt asks per branch: the ones that
// answer are handed on, and the ones that do not are left where they are, with
// one warning each rather than one per tick.
func (m *GitMailbox) fetchSeparately(ctx context.Context, moved []gitx.RemoteHead,
	batch error) ([]gitx.RemoteHead, error) {
	if err := ctx.Err(); err != nil {
		// The batch was cut short because the poll is stopping: that says
		// nothing about any branch, so none is quarantined or reported.
		return nil, err
	}
	if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("the batched fetch failed, so the branches are fetched one at a time",
			logger.Err(batch),
			logger.Int("branches", len(moved)))
	}
	fetched := make([]gitx.RemoteHead, 0, len(moved))
	for _, head := range moved {
		if err := m.fetchRefs(ctx, []string{head.Name}); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				// Likewise for one branch: a fetch the stopping poll
				// interrupted leaves the branch to be read next time.
				return fetched, ctxErr
			}
			m.quarantineBranch(head, err)
			// The ref advertised this object, but its bytes were not fetched.
			// A transient transport failure can heal without any ref movement;
			// leave it eligible for a later poll. The quarantine bit still keeps
			// the warning to one per failing tip.
			m.Reconsider(head.Name)
			continue
		}
		m.memo.Lock()
		m.observed[head.Name] = head.OID
		delete(m.quarantined, head.Name)
		m.memo.Unlock()
		fetched = append(fetched, head)
	}
	if len(fetched) == 0 && ctx.Err() == nil && len(moved) == 1 {
		// One branch moved and it is the one that cannot be read: the caller
		// gets the failure rather than an empty poll, so a mailbox that is
		// actually unreachable is still reported as such.
		return nil, fmt.Errorf("execution: fetching %s: %w", moved[0].Name, batch)
	}
	return fetched, nil
}

// quarantineBranch remembers an unreadable branch and says so once.
//
// A watcher containing a handler panic leaves the tip observed until it moves.
// A caller whose fetch failed calls Reconsider afterward instead: that tip
// was never verified and may become fetchable without moving.
func (m *GitMailbox) quarantineBranch(head gitx.RemoteHead, err error) {
	m.memo.Lock()
	defer m.memo.Unlock()
	m.observed[head.Name] = head.OID
	if m.quarantined[head.Name] {
		if outputLog := executionLogger(m.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace("the coordination branch is still unreadable",
				logger.Err(err),
				logger.Str("branch", head.Name),
				logger.Str("commit", head.OID))
		}
		return
	}
	m.quarantined[head.Name] = true
	if outputLog := executionLogger(m.log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
		outputLog.Warn("a coordination branch could not be fetched or handled; this fault is logged once",
			logger.Err(err),
			logger.Str("branch", head.Name),
			logger.Str("commit", head.OID),
			logger.Str("code", CodeTransportRetained),
			logger.Str("category", CategoryTransportCleanup))
	}
}

// Reconsider forgets what one branch was last seen at, so that the next poll
// reports it again although nothing on it has moved.
//
// It exists for the one thing a node does with work it cannot take right now:
// a full node leaves the assignment exactly where the orchestrator put it, and
// without this the memo would make "unchanged since the last poll" mean
// "already dealt with" for the rest of the process's life, so queued work
// would wait for a push nobody is going to make.
func (m *GitMailbox) Reconsider(branch string) {
	m.memo.Lock()
	defer m.memo.Unlock()
	delete(m.observed, branch)
}

// rememberObserved records the value this party wrote to a branch, so that
// the poll reports the branch only once somebody else moves it.
func (m *GitMailbox) rememberObserved(branch, oid string) {
	m.memo.Lock()
	defer m.memo.Unlock()
	m.observed[branch] = oid
}

// Fetch brings named coordination branches into this node's store without
// going through the poll, which is what a task does with the extra input
// states its assignment named: they are branches nobody advertises to this
// node's pattern and they are needed before a single command runs.
func (m *GitMailbox) Fetch(ctx context.Context, branches []string) error {
	if len(branches) == 0 {
		return nil
	}
	if err := m.fetchRefs(ctx, branches); err != nil {
		return fmt.Errorf("execution: fetching %d input states: %w", len(branches), err)
	}
	return nil
}

// fetchRefs fetches branches into the transport namespace, one writer of it at
// a time, and remembers them as this process's to remove. A fetch that failed
// may still have written some of them, so they are remembered either way.
func (m *GitMailbox) fetchRefs(ctx context.Context, branches []string) error {
	step := findJoinReadStep(ctx)
	if step.isFetched(branches) {
		return nil
	}
	if err := m.fetchRefsFromRemote(ctx, branches); err != nil {
		return err
	}
	step.rememberFetched(branches)
	return nil
}

// fetchRefsFromRemote is fetchRefs' fetch.
func (m *GitMailbox) fetchRefsFromRemote(ctx context.Context, branches []string) error {
	if err := m.holdRefs(ctx); err != nil {
		return err
	}
	defer m.releaseRefs()
	err := m.remote.FetchRefs(ctx, m.endpoint, branches)
	if err != nil && len(m.removeAbandonedRefLocks(ctx, branches).Removed) > 0 {
		if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(mailboxAbandonedRefLocksRetryMessage,
				logger.Err(err),
				logger.Strs(mailboxBranchesLogField, branches))
		}
		err = m.remote.FetchRefs(ctx, m.endpoint, branches)
	}
	m.memo.Lock()
	held := make([]string, 0, len(branches))
	for _, branch := range branches {
		if !m.fetched[branch] {
			held = append(held, branch)
		}
		m.fetched[branch] = true
	}
	m.memo.Unlock()
	m.store.hold(held)
	return err
}

// fetchRefBatches fetches every branch in as few fetches as the transport's
// batch limit allows.
func (m *GitMailbox) fetchRefBatches(ctx context.Context, branches []string) error {
	for batch := range slices.Chunk(branches, gitx.MaxTransportBatch) {
		if err := m.fetchRefs(ctx, batch); err != nil {
			return err
		}
	}
	return nil
}

// deleteLocalRefs gives fetched branches back to the transport namespace, one
// writer of it at a time, and forgets them. A ref another mailbox of the same
// store still holds is left for that mailbox, which deletes it when it gives
// it back; the others are deleted.
func (m *GitMailbox) deleteLocalRefs(ctx context.Context, branches []string) error {
	if err := m.holdRefs(ctx); err != nil {
		return err
	}
	defer m.releaseRefs()
	m.memo.Lock()
	isHeld := maps.Clone(m.fetched)
	m.memo.Unlock()
	deletable := m.store.release(branches, func(branch string) bool { return isHeld[branch] })
	if len(deletable) > mailboxStoreNoHolders {
		if err := m.remote.DeleteLocalTransportRefs(ctx, deletable); err != nil {
			// The holds were given back; the refs stay this mailbox's to
			// delete on its next attempt.
			m.store.hold(heldBranches(branches, isHeld))
			return err
		}
	}
	m.memo.Lock()
	for _, branch := range branches {
		delete(m.fetched, branch)
	}
	m.memo.Unlock()
	return nil
}

// heldBranches are the named branches the mailbox held.
func heldBranches(branches []string, isHeld map[string]bool) []string {
	held := make([]string, 0, len(branches))
	for _, branch := range branches {
		if isHeld[branch] {
			held = append(held, branch)
		}
	}
	return held
}

// holdRefs waits for the transport namespace, or for the context to end.
func (m *GitMailbox) holdRefs(ctx context.Context) error {
	select {
	case m.store.writers <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("execution: waiting for the transport refs: %w", ctx.Err())
	}
}

func (m *GitMailbox) releaseRefs() { <-m.store.writers }

// removeAbandonedRefLocks removes the ref locks an ended process left in the
// store of a serving node, those of branches' transport refs or, with none
// named, every one (see gitx's RemoveAbandonedRefLocks), and answers what it
// did. The caller holds the store's refs. Nothing is removed from a store the
// node did not claim, or once the caller's context ended.
//
// A lock is abandoned once it is older than abandonedRefLockAge: no git of
// this process is writing the refs while the caller holds them, no other
// process uses the node's cache (worker.lock), and a git an earlier process
// left running holds a ref's lock for no longer than writing that ref takes.
// A removal is an info line naming the refs: it happens only after a process
// died while it updated them, and an operator tracing a failed ref update
// needs to know the file went.
func (m *GitMailbox) removeAbandonedRefLocks(ctx context.Context, branches []string) gitx.RefLockSweep {
	if m.plumbing == nil || !m.store.isOwnedStore() || ctx.Err() != nil {
		return gitx.RefLockSweep{}
	}
	sweep, err := m.plumbing.RemoveAbandonedRefLocks(ctx, branches, time.Now().Add(-abandonedRefLockAge))
	if err != nil {
		if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(mailboxAbandonedRefLocksFailedMessage,
				logger.Err(err))
		}
	}
	if len(sweep.Removed) > 0 {
		if outputLog := executionLogger(m.log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
			outputLog.Info(mailboxAbandonedRefLocksRemovedMessage,
				logger.Strs(mailboxRefsLogField, sweep.Removed))
		}
	}
	return sweep
}

// claimStore records that a serving node owns the mailbox's store, removes
// every ref lock an ended process left in it and the lock files an earlier
// version left there, and answers when the youngest ref lock it left as too
// young was made, zero when it left none. It is how a node that took its
// state folder over starts.
func (m *GitMailbox) claimStore(ctx context.Context) (time.Time, error) {
	m.store.own()
	m.removeRetiredLockFiles()
	return m.sweepAbandonedRefLocks(ctx)
}

// removeRetiredLockFiles removes the lock files an earlier version took in
// the node's claimed store and this one no longer takes. No other process
// uses the node's cache (worker.lock), so none holds a lock on them.
func (m *GitMailbox) removeRetiredLockFiles() {
	if m.plumbing == nil {
		return
	}
	isRemoved, err := m.plumbing.RemoveRetiredLockFiles()
	switch {
	case err != nil:
		if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(mailboxRetiredLockFilesFailedMessage,
				logger.Err(err))
		}
	case isRemoved:
		if outputLog := executionLogger(m.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(mailboxRetiredLockFilesRemovedMessage)
		}
	}
}

// sweepAbandonedRefLocks removes every ref lock an ended process left in the
// node's claimed store, and answers when the youngest lock it left as too
// young was made, zero when it left none.
func (m *GitMailbox) sweepAbandonedRefLocks(ctx context.Context) (time.Time, error) {
	if err := m.holdRefs(ctx); err != nil {
		return time.Time{}, err
	}
	defer m.releaseRefs()
	return m.removeAbandonedRefLocks(ctx, nil).LastKept, nil
}

// awaitAbandonedRefLocks waits until a lock made at lastKept is abandoned,
// for at most abandonedRefLockAge also when the lock is dated ahead, then
// sweeps the store again. It answers the context's error when the context
// ended first, nil otherwise, whether or not the sweep found a lock: the
// git that held one may have removed it itself meanwhile.
func (m *GitMailbox) awaitAbandonedRefLocks(ctx context.Context, lastKept time.Time) error {
	wait := min(max(time.Until(lastKept.Add(abandonedRefLockAge)), 0), abandonedRefLockAge)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
	}
	if _, err := m.sweepAbandonedRefLocks(ctx); err != nil {
		return err
	}
	return ctx.Err()
}

// Forget drops what the memo remembers, which is what a node does when the
// object store behind it has been rebuilt: the tips are still where they
// were, but the objects they name are no longer here to be read.
func (m *GitMailbox) Forget() {
	m.memo.Lock()
	defer m.memo.Unlock()
	clear(m.observed)
	// A branch that could not be fetched into the store that has just been
	// thrown away is a branch nobody has tried to fetch into this one, and a
	// ref that store held is gone with it.
	clear(m.quarantined)
	m.store.release(slices.Collect(maps.Keys(m.fetched)), func(string) bool { return true })
	clear(m.fetched)
	m.documents.forget()
	m.trees.forget()
}

// Inspect resolves an observed tip to the message it carries and to the step
// that produced it.
//
// The object is proven to be on the fetched ref's first-parent chain before
// anything is read from it, so a tip that moved between the poll and the
// fetch cannot make this node read somebody else's object. What comes back
// describes the chain and holds the blobs of the message, which is everything
// the state machine and the acceptance rules need.
func (m *GitMailbox) Inspect(ctx context.Context, head gitx.RemoteHead) (ChainTip, error) {
	localRef := gitx.TransportRefPrefix + head.Name
	if err := m.remote.ResolveFetchedCommit(ctx, localRef, head.OID, m.maxDepth); err != nil {
		return ChainTip{}, fmt.Errorf("execution: resolving %s on %s: %w", head.OID, head.Name, err)
	}
	return m.readChainTip(ctx, head.Name, head.OID)
}

// readChainTip is one commit read as a step of a chain: what it carries, and
// what its first parent carried.
func (m *GitMailbox) readChainTip(ctx context.Context, branch, oid string) (ChainTip, error) {
	tip := ChainTip{Branch: branch, OID: oid}
	carried, err := m.readTree(ctx, oid)
	if err != nil {
		return ChainTip{}, err
	}
	tip.Kind, tip.document, tip.signature = carried.kind, carried.document, carried.signature
	tip.isProtocol = carried.isProtocol
	parents, err := m.plumbing.CommitParents(ctx, oid)
	if err != nil {
		return ChainTip{}, fmt.Errorf(mailboxParentReadErrorFormat, oid, err)
	}
	if len(parents) == mailboxRootParentCount {
		return tip, nil
	}
	parent := parents[mailboxFirstParentIndex]
	previous, err := m.readTree(ctx, parent)
	if err != nil {
		return ChainTip{}, err
	}
	tip.Previous, tip.PreviousOID = previous.kind, parent
	return tip, nil
}

// InspectChain answers the first-parent ancestors of an observed tip, oldest
// first, as far below it as one attempt's chain can reach.
//
// It exists because the tip of a coordination branch is not the only place an
// attempt's answer can be. A mailbox is writable by whoever can push to it, so
// anybody may put a commit of their own on top of an authentic result: the
// party waiting for that result would see a tip carrying nothing it can act on
// and wait out the whole task deadline, which turns one push into a lost
// attempt and a node taken out of the pool. Reading the chain instead makes
// the answer findable wherever on it the writer left it, while changing
// nothing about what is believed: every ancestor is held to the same
// signature, header and chain rules as a tip.
//
// The tip itself is not in the answer, because the caller has already tried
// it, and the walk is bounded by the same depth a fetched object is resolved
// within: an attempt is at most assignment, claim, ready, go and result.
func (m *GitMailbox) InspectChain(ctx context.Context, head gitx.RemoteHead) ([]ChainTip, error) {
	oids := make([]string, 0, m.maxDepth)
	err := m.plumbing.UseObjectReader(ctx, func(reader *gitx.ObjectReader) error {
		oids = oids[:0]
		for oid := head.OID; len(oids) < m.maxDepth; {
			parents, err := reader.CommitParents(oid)
			if err != nil {
				return err
			}
			if len(parents) == mailboxRootParentCount {
				return nil
			}
			parent := parents[mailboxFirstParentIndex]
			oids = append(oids, parent)
			oid = parent
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf(mailboxParentReadErrorFormat, head.OID, err)
	}
	ancestors := make([]ChainTip, 0, len(oids))
	for index := len(oids) - 1; index >= 0; index-- {
		tip, err := m.readChainTip(ctx, head.Name, oids[index])
		if err != nil {
			return nil, err
		}
		ancestors = append(ancestors, tip)
	}
	return ancestors, nil
}

// Reread answers where one branch sits on the remote right now, with its
// objects fetched, whatever the memo remembers.
//
// It is the poll's opposite and both are needed. Observe answers "what has
// moved since I last looked", which is the right question for a loop watching
// a whole namespace and the wrong one for a party waiting on a branch of its
// own: whichever goroutine polled first would have consumed the movement, and
// the waiter would wait for a push that already happened. This asks the remote
// about one branch and believes the answer, which is also what makes it the
// fence a publisher re-reads its own tip with immediately before the
// irreversible command (§28.6).
func (m *GitMailbox) Reread(ctx context.Context, branch string) (gitx.RemoteHead, error) {
	heads, err := m.remote.ListRemoteHeads(ctx, m.endpoint, "refs/heads/"+branch)
	if err != nil {
		return gitx.RemoteHead{}, fmt.Errorf("execution: re-reading %s: %w", branch, err)
	}
	for _, head := range heads {
		if head.Name != branch {
			continue
		}
		if err := m.fetchRefs(ctx, []string{branch}); err != nil {
			return gitx.RemoteHead{}, fmt.Errorf("execution: fetching %s: %w", branch, err)
		}
		// Remembered at what was just read, so the loop watching the whole
		// namespace does not report a movement this reader has already taken.
		m.rememberObserved(branch, head.OID)
		return head, nil
	}
	// A branch the remote no longer advertises: deleted under this party,
	// which is a state the caller decides about rather than a failure here.
	return gitx.RemoteHead{}, nil
}

// RereadTip asks the remote where one branch is and believes the answer, as
// Reread does, but fetches nothing and remembers nothing: it is the read of a
// caller that already holds the object it expects the branch to be at, and
// that rereads with Reread when the branch is anywhere else.
func (m *GitMailbox) RereadTip(ctx context.Context, branch string) (gitx.RemoteHead, error) {
	tip, err := m.listRemoteTip(ctx, branch)
	if err != nil || tip == "" {
		return gitx.RemoteHead{}, err
	}
	return gitx.RemoteHead{Name: branch, OID: tip}, nil
}

// fetchPresentBranch brings one branch into the transport namespace with
// one fetch, and answers false for a branch the remote does not advertise.
// The fetch is the read: git fetches the remote's current tip, so no listing
// precedes it. Only a failed fetch is followed by a listing, which tells a
// branch that is gone, a state the caller decides about, from a transport
// failure, which stays an error.
func (m *GitMailbox) fetchPresentBranch(ctx context.Context, branch string) (bool, error) {
	fetchErr := m.fetchRefs(ctx, []string{branch})
	if fetchErr == nil {
		return true, nil
	}
	tip, err := m.listRemoteTip(ctx, branch)
	if err != nil {
		return false, errors.Join(fetchErr, err)
	}
	if tip == "" {
		return false, nil
	}
	return false, fmt.Errorf("execution: fetching %s: %w", branch, fetchErr)
}

// transportTree is what one transport commit's tree holds: which message it
// carries, the blobs of that message, and whether the tree is this protocol's
// at all.
type transportTree struct {
	kind       MessageKind
	document   string
	signature  string
	isProtocol bool
}

// readTree answers which message a transport commit carries, and the blobs of
// the document and its signature. A commit carrying none is the source
// snapshot an assignment sits on, and answers the empty kind.
func (m *GitMailbox) readTree(ctx context.Context, oid string) (transportTree, error) {
	cached, generation, found, err := m.trees.find(ctx, oid)
	if err != nil {
		return transportTree{}, err
	}
	if found && isMailboxImmutableOID(oid) {
		return cached, nil
	}
	signatures := map[MessageKind]string{}
	carried := transportTree{}
	documents := 0
	visit := func(entry gitx.TreeEntry) error {
		name, isMessage := strings.CutPrefix(entry.Name, messageDir+"/")
		if !isMessage {
			return nil
		}
		carried.isProtocol = true
		if found, isDocument := strings.CutSuffix(name, ".json"); isDocument {
			carried.kind, carried.document, documents = MessageKind(found), entry.OID, documents+1
			return nil
		}
		if found, isSignature := strings.CutSuffix(name, ".sig"); isSignature {
			signatures[MessageKind(found)] = entry.OID
		}
		return nil
	}
	// A message tree is a handful of entries: the store's batch reader
	// answers it without a process. Anything it cannot answer is listed by
	// `ls-tree`, from a clean start.
	if !isMailboxImmutableOID(oid) || m.plumbing.WalkCommitTree(ctx, oid, visit) != nil {
		clear(signatures)
		carried, documents = transportTree{}, 0
		plumbing := gitx.NewPlumbing(m.plumbing)
		plumbing.ListTree(ctx, oid, visit)
		if err := plumbing.Err(); err != nil {
			return transportTree{}, fmt.Errorf("execution: listing the transport tree of %s: %w", oid, err)
		}
	}
	// Exactly one message, with its signature beside it. Anything else is not
	// a commit this protocol wrote, and guessing which of two documents was
	// meant is precisely the guess an attacker would be making it take.
	if documents != 1 || signatures[carried.kind] == "" {
		return transportTree{isProtocol: carried.isProtocol}, nil
	}
	carried.signature = signatures[carried.kind]
	m.rememberTree(oid, carried, generation)
	return carried, nil
}

// Read answers the verified document of an inspected tip, refusing anything
// larger than maxBytes before a byte of it is read.
//
// Verification happens here rather than in the caller so that no path exists
// on which a document is parsed before it is known to be authentic: what
// comes back is bytes this node's own secret signed, or a Rejection naming
// why they are not.
func (m *GitMailbox) Read(ctx context.Context, tip ChainTip, maxBytes int64) ([]byte, error) {
	if tip.Kind == "" {
		return nil, &Rejection{Reason: ReasonUnreadable}
	}
	key := mailboxDocumentKey{kind: tip.Kind, document: tip.document, signature: tip.signature}
	cached, generation, found, err := m.documents.find(ctx, key)
	if err != nil {
		return nil, err
	}
	if found {
		if int64(len(cached.document)) > maxBytes {
			return nil, &Rejection{Reason: ReasonOversize}
		}
		if !m.signer.IsSignatureValid(tip.Kind, cached.document, cached.signature) {
			return nil, &Rejection{Reason: ReasonSignature}
		}
		return bytes.Clone(cached.document), nil
	}
	// The shared reader outlives this read, so it does not see the caller's
	// cancellation: a cancelled read stops here.
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf(mailboxReadMessageErrorFormat, tip.Kind, tip.Branch, err)
	}
	// The store's shared reader checks every answer object by object (its
	// header naming the exact id, its length and its ending), and the
	// signature below decides whether the bytes are accepted; a read it cannot
	// answer is repeated on a reader of its own, which must then end cleanly.
	var document, signature bytes.Buffer
	err = m.plumbing.UseObjectReader(ctx, func(reader *gitx.ObjectReader) error {
		document.Reset()
		signature.Reset()
		if _, err := reader.ReadBlob(tip.document, &document, maxBytes); err != nil {
			return err
		}
		_, err := reader.ReadBlob(tip.signature, &signature, maxSignatureBytes)
		return err
	})
	if err != nil {
		if errors.Is(err, gitx.ErrTransportLimit) {
			return nil, &Rejection{Reason: ReasonOversize}
		}
		return nil, fmt.Errorf(mailboxReadMessageErrorFormat, tip.Kind, tip.Branch, err)
	}
	signatureText := strings.TrimSpace(signature.String())
	if !m.signer.IsSignatureValid(tip.Kind, document.Bytes(), signatureText) {
		return nil, &Rejection{Reason: ReasonSignature}
	}
	m.rememberDocument(key, document.Bytes(), signatureText, generation)
	return document.Bytes(), nil
}

// maxSignatureBytes bounds the signature blob. A signature is 64 hex
// characters and a newline at most, so the ceiling is small enough that a
// blob claiming to be one and being something else is refused at the read.
const maxSignatureBytes = 128

const mailboxReadMessageErrorFormat = "execution: reading the %s of %s: %w"
const mailboxParentReadErrorFormat = "execution: reading parents of transport commit %s: %w"
const mailboxRootParentCount = 0
const mailboxSingleBranchCount = 1
const mailboxFirstParentIndex = 0

// Close removes the coordination branches this party owns, in one push per
// batch, and takes the fetched refs out of the local store.
//
// It answers what became of each branch rather than one error. Every batch is
// attempted whatever became of the one before it, and the fetched refs are
// removed whatever became of the pushes. A lease the remote refused because
// the branch is already gone is a branch that is closed; one refused because
// the branch moved, or refused by a server rule, is reported as retained
// rather than retried; and a push that reported nothing is settled by reading
// the remote.
func (m *GitMailbox) Close(ctx context.Context, leases []gitx.BranchLease) ([]gitx.BranchOutcome, error) {
	outcomes, _, err := m.closeExact(ctx, leases)
	return outcomes, err
}

// closeExact is Close, and also names the branches its own delete removed at
// their exact leased OIDs, apart from those it only found absent afterwards.
func (m *GitMailbox) closeExact(ctx context.Context, leases []gitx.BranchLease) ([]gitx.BranchOutcome,
	map[string]bool, error) {
	outcomes := make([]gitx.BranchOutcome, 0, len(leases))
	var failures []error
	for start := 0; start < len(leases); start += gitx.MaxTransportBatch {
		end := min(start+gitx.MaxTransportBatch, len(leases))
		batch, err := m.remote.DeleteRemoteBranchesLease(ctx, m.endpoint, leases[start:end])
		if err != nil {
			failures = append(failures, fmt.Errorf("execution: closing %d coordination branches: %w", end-start, err))
			batch = formatUnknownOutcomes(leases[start:end])
		}
		outcomes = append(outcomes, batch...)
	}
	exact := make(map[string]bool, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.Result == gitx.BranchDeleted {
			exact[outcome.Branch] = true
		}
	}
	outcomes = m.settleDeletes(ctx, outcomes)
	if err := m.forgetFetched(ctx, leases); err != nil {
		failures = append(failures, err)
	}
	return outcomes, exact, errors.Join(failures...)
}

// localCleanupTimeout bounds the removal of this process's fetched refs on
// close. It is a local ref transaction, so the bound only has to outlast a
// busy disk.
const localCleanupTimeout = 30 * time.Second

// forgetFetched removes every ref this process fetched, the closed branches'
// and any other, and forgets what the memo held about the closed ones.
//
// It runs on a context of its own, detached from the caller's and bounded,
// because it is the one part of a close that needs nothing from the network:
// a close whose pushes ran out of time still leaves no transport ref behind in
// the repository being released.
func (m *GitMailbox) forgetFetched(ctx context.Context, leases []gitx.BranchLease) error {
	local, done := context.WithTimeout(context.WithoutCancel(ctx), localCleanupTimeout)
	defer done()
	m.memo.Lock()
	branches := make([]string, 0, len(leases)+len(m.fetched))
	named := make(map[string]bool, len(leases)+len(m.fetched))
	for _, lease := range leases {
		delete(m.observed, lease.Branch)
		named[lease.Branch] = true
		branches = append(branches, lease.Branch)
	}
	for branch := range m.fetched {
		if !named[branch] {
			branches = append(branches, branch)
		}
	}
	m.memo.Unlock()
	if len(branches) == 0 {
		return nil
	}
	sort.Strings(branches)
	if err := m.deleteLocalRefs(local, branches); err != nil {
		return fmt.Errorf("execution: forgetting %d fetched coordination branches: %w", len(branches), err)
	}
	return nil
}

// formatUnknownOutcomes is a batch the transport refused to attempt at all,
// answered branch by branch as nothing known.
func formatUnknownOutcomes(leases []gitx.BranchLease) []gitx.BranchOutcome {
	outcomes := make([]gitx.BranchOutcome, 0, len(leases))
	for _, lease := range leases {
		outcomes = append(outcomes, gitx.BranchOutcome{Branch: lease.Branch, Result: gitx.BranchUnknown})
	}
	return outcomes
}

// settleDeletes reads the remote for every delete that did not answer
// cleanly and turns the ones whose branch is gone into deletions.
//
// A stale lease gets one read, because git answers a lease over a ref that is
// already gone with the same refusal as a lease over a ref that moved. An
// unknown outcome gets three, as an unknown push does. A branch still there
// keeps the answer it had, which the caller reports as retained, and a
// refusal by a server rule is not read at all: the ref is still there by
// definition.
func (m *GitMailbox) settleDeletes(ctx context.Context, outcomes []gitx.BranchOutcome) []gitx.BranchOutcome {
	pending := func(outcome gitx.BranchOutcome, read int) bool {
		return outcome.Result == gitx.BranchUnknown || (outcome.Result == gitx.BranchStale && read == 0)
	}
	for read := 0; read <= len(ownPushReadPauses); read++ {
		var waiting []string
		for _, outcome := range outcomes {
			if pending(outcome, read) {
				waiting = append(waiting, outcome.Branch)
			}
		}
		if len(waiting) == 0 {
			break
		}
		if read > 0 && !pauseContext(ctx, ownPushReadPauses[read-1]) {
			break
		}
		present, err := m.readPresentBranches(ctx, waiting)
		if err != nil {
			if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug("the remote could not be read to settle a delete",
					logger.Err(err),
					logger.Int("branches", len(waiting)))
			}
			continue
		}
		for index, outcome := range outcomes {
			if pending(outcome, read) && !present[outcome.Branch] {
				outcomes[index].Result = gitx.BranchDeleted
			}
		}
	}
	return outcomes
}

// readPresentBranches is which of the named branches the remote advertises.
// A multi-ref cleanup reads the common prefix of legacy worker branches and
// v2 task/slot branches once. If that namespace exceeds the listing ceiling,
// it falls back to bounded exact reads of the refs being settled; a crowded
// mailbox must not turn a retained reservation into an apparent deletion.
func (m *GitMailbox) readPresentBranches(ctx context.Context, branches []string) (map[string]bool, error) {
	if len(branches) == 0 {
		return map[string]bool{}, nil
	}
	allDispat := true
	for _, branch := range branches {
		allDispat = allDispat && strings.HasPrefix(branch, "dispat-")
	}
	pattern := "refs/heads/dispat-*"
	if len(branches) == 1 {
		pattern = "refs/heads/" + branches[0]
	}
	var heads []gitx.RemoteHead
	var err error
	if allDispat || len(branches) == 1 {
		heads, err = m.remote.ListRemoteHeads(ctx, m.endpoint, pattern)
	}
	if (!allDispat && len(branches) > 1) || (errors.Is(err, gitx.ErrTransportLimit) && len(branches) > 1) {
		present := make(map[string]bool, len(branches))
		for _, branch := range branches {
			exact, exactErr := m.remote.ListRemoteHeads(ctx, m.endpoint, "refs/heads/"+branch)
			if exactErr != nil {
				return nil, fmt.Errorf("execution: reading coordination branch %s: %w", branch, exactErr)
			}
			for _, head := range exact {
				if head.Name == branch {
					present[branch] = true
				}
			}
		}
		return present, nil
	}
	if err != nil {
		return nil, fmt.Errorf("execution: reading %d coordination branches: %w", len(branches), err)
	}
	wanted := make(map[string]bool, len(branches))
	for _, branch := range branches {
		wanted[branch] = true
	}
	present := make(map[string]bool, len(branches))
	for _, head := range heads {
		if wanted[head.Name] {
			present[head.Name] = true
		}
	}
	return present, nil
}

// Withdraw deletes one coordination branch under a lease over the object this
// party believes it holds, and reports whether the branch is gone.
//
// It is the fence of §28.6 rather than a tidy-up, which is why it is a lease
// and not a force: a branch still at the object this run last wrote is a
// branch nobody has claimed or answered, so deleting it provably ends the
// attempt; a branch that has moved is one somebody is working on, and the
// delete must fail rather than take the work away from under them. A branch
// that is already gone is withdrawn as surely as one this call removed.
func (m *GitMailbox) Withdraw(ctx context.Context, branch, expectedOld string) (bool, error) {
	outcomes, err := m.remote.DeleteRemoteBranchesLease(ctx, m.endpoint,
		[]gitx.BranchLease{{Branch: branch, ExpectedOld: expectedOld}})
	if err != nil {
		return false, fmt.Errorf("execution: revoking %s: %w", branch, err)
	}
	for _, outcome := range m.settleDeletes(ctx, outcomes) {
		if outcome.Branch != branch || outcome.Result != gitx.BranchDeleted {
			continue
		}
		m.memo.Lock()
		delete(m.observed, branch)
		delete(m.quarantined, branch)
		m.memo.Unlock()
		if err := m.deleteLocalRefs(ctx, []string{branch}); err != nil {
			// The remote ref is gone, which is the whole of the fence; a
			// fetched ref left in this store is unreachable garbage.
			if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug("the fetched ref of a revoked branch was not removed",
					logger.Err(err),
					logger.Str("branch", branch))
			}
		}
		return true, nil
	}
	return false, nil
}

// commitMessage writes one message as a transport commit: the document, its
// signature, the `dispat` folder holding both, whatever else the message
// carries beside them, and the commit over all of it
// (gitx.WriteTransportMessage). An entry name never holds a path separator, so
// a carried entry cannot reach into the message's own folder.
//
// What a message carries beside itself is build output, and it travels in the
// same commit rather than in one of its own for one reason: a push sends the
// objects a commit needs, so one compare-and-swap push moves the report and
// the bytes it is about together or moves neither. Nothing is ever trusted for
// being in that tree: what a reader believes is the signed document, which
// names the tree by object id.
func (m *GitMailbox) commitMessage(ctx context.Context, kind MessageKind, document []byte,
	parents []string, carried []gitx.TreeEntry) (string, error) {
	return formatMessageCommit(ctx, m.plumbing, m.signer, kind, document, parents, carried)
}

// formatMessageCommit writes one protocol message into a local object store
// and answers the commit that carries it.
//
// It is a function of a store rather than a method of a mailbox because one
// writer has no mailbox at all: a build the run placed on the orchestrator
// produces a result its consumers read exactly as they read a worker's, and
// that result is written into the repository the outputs were captured in and
// relayed from there. Everything about the shape of the commit is the same,
// which is the point of it being one function.
func formatMessageCommit(ctx context.Context, git *gitx.LocalGitx, signer *Signer,
	kind MessageKind, document []byte, parents []string, carried []gitx.TreeEntry) (string, error) {
	oid, err := git.WriteTransportMessage(ctx, gitx.TransportMessage{Kind: string(kind), Folder: messageDir,
		Document: document, Signature: signer.Sign(kind, document), Parents: parents, Carried: carried})
	if err != nil {
		return "", fmt.Errorf("execution: writing the %s message: %w", kind, err)
	}
	return oid, nil
}
