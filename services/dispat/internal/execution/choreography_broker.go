// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The first node persists a choreographer's already selected task; it does
// not choose tasks for choreographers. The in-memory graph is an index over
// immutable pinned inputs. Each accepted terminal event touches its outgoing
// edges once, so readiness work is O(V+E), excluding transport and Git.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	choreographyBrokerZeroCancelResponseDuration                                 time.Duration = 0
	choreographyFailurePartPrelude                                                             = "prelude"
	choreographyFailurePartInputs                                                              = "inputs"
	choreographyFailurePartFrame                                                               = "frame"
	choreographyFailurePartSnapshot                                                            = "snapshot"
	choreographyFailurePartPlacement                                                           = "placement"
	choreographyFailureDigestHexSize                                                           = sha256.Size * 2
	choreographyPreparedIdentityMismatchError                                                  = "execution: claim prepared input differs from signed ready-frame identity"
	choreographyResolvedPreparedMismatchFormat                                                 = "execution: task %q prepared input differs from first-node state: proposed %q, resolved %q"
	choreographyResolvedPredecessorMismatchFormat                                              = "execution: task %q predecessor result identities differ from first-node state: proposed %q, resolved %q"
	choreographyNoAcceptedResultOutputOID                                                      = ""
	choreographyBrokerAbsentState                                                              = ""
	choreographyBrokerNoTasks                                                                  = 0
	choreographyBrokerNoTaskWeight                                                             = 0
	choreographyBrokerFirstEligibleNodeIndex                                                   = 0
	choreographyBrokerNoEligibleNodes                                                          = 0
	choreographyBrokerNoPredecessors                                                           = 0
	choreographyBrokerNoQueueEntries                                                           = 0
	choreographyBrokerFirstQueueIndex                                                          = 0
	choreographyBrokerNextQueueIndex                                                           = 1
	choreographyBrokerNoGraphVisits                                                            = 0
	choreographyBrokerNoBindings                                                               = 0
	choreographyBrokerFirstAttempt                                                             = 1
	choreographyBrokerOneEligibleNode                                                          = 1
	choreographyBrokerMinimumCapacitySlots                                                     = 1
	choreographyBrokerMinimumTaskWeight                                                        = 1
	choreographyBrokerNoClaimableEdges                                                         = 0
	choreographyBrokerLocalFailureValid                                                        = true
	choreographyBrokerLocalFailureInvalid                                                      = false
	choreographyBrokerTaskTerminal                                                             = true
	choreographyBrokerTaskSucceeded                                                            = true
	choreographyBrokerTaskFrameReady                                                           = true
	choreographyBrokerTaskFrameUnready                                                         = false
	choreographyBrokerRunStopping                                                              = true
	choreographyBrokerSignedRefusal                                                            = true
	choreographyBrokerNodeEligible                                                             = true
	choreographyBrokerNodeIneligible                                                           = false
	choreographyBrokerReceiptNotFound                                                          = false
	choreographyBrokerPackageDead                                                              = true
	choreographyBrokerPackageSettlementPending                                                 = true
	choreographyBrokerPackageLive                                                              = false
	choreographyBrokerOutcomeFailed                                                            = "failed"
	choreographyBrokerOutcomeSkipped                                                           = "skipped"
	choreographyBrokerOutcomeCancelled                                                         = "cancelled"
	choreographyBrokerOutcomeRecordBlocked                                                     = "record-blocked"
	choreographyBrokerFatalChoreographyInputBindingError                                       = "execution: fatal choreography input binding"
	choreographyBrokerResultWonTheCancellationRaceError                                        = "execution: result won the cancellation race"
	choreographyBrokerTaskAlreadyFinalBeforeCancellationError                                  = "execution: logical task finality won the cancellation race"
	choreographyBrokerCancellationDoesNotNameAnActiveClaimError                                = "execution: cancellation does not name an active claim"
	choreographyBrokerCancellationHasNoDurableTaskRefError                                     = "execution: cancellation has no durable task ref"
	choreographyBrokerIncompleteFirstNodeBrokerConfigurationError                              = "execution: incomplete first-node broker configuration"
	choreographyBrokerInvalidStageBudgetError                                                  = "execution: invalid stage budget"
	choreographyBrokerInvalidNodeCapacityError                                                 = "execution: invalid node capacity"
	choreographyBrokerAdmittedNodeNamedHasInconsistentSignedCapacityErrorFormat                = "execution: admitted node %q has inconsistent signed capacity"
	choreographyBrokerDuplicateCompiledTemplateNamedErrorFormat                                = "execution: duplicate compiled template %q"
	choreographyBrokerPackageTaskNamedHasNoSharedOutcomePolicyErrorFormat                      = "execution: package task %q has no shared outcome policy"
	choreographyBrokerInvalidIndexedTaskNamedErrorFormat                                       = "execution: invalid indexed task %q"
	choreographyBrokerDuplicateIndexedTaskNamedErrorFormat                                     = "execution: duplicate indexed task %q"
	choreographyBrokerTaskNamedCannotFitNodeNamedErrorFormat                                   = "execution: task %q cannot fit node %q"
	choreographyBrokerInvalidPredecessorNamedOfNamedErrorFormat                                = "execution: invalid predecessor %q of %q"
	choreographyBrokerIndexedTaskGraphHasACycleError                                           = "execution: indexed task graph has a cycle"
	choreographyBrokerClaimDiffersFromPinnedRunOrCompleteGraphRootError                        = "execution: claim differs from pinned run or complete graph root"
	choreographyBrokerClaimLeaseIdentityDiffersFromTheExactTaskAttemptError                    = "execution: claim lease identity differs from the exact task attempt"
	choreographyBrokerDurableClaimReceiptHasAnotherExactProposalIdentityError                  = "execution: durable claim receipt has another exact proposal identity"
	choreographyBrokerClaimIsOutsideTheSignedRunGraphOrAdmittedNodeError                       = "execution: claim is outside the signed run, graph or admitted node"
	choreographyBrokerClaimBelongsToAnotherPinnedRunError                                      = "execution: claim belongs to another pinned run"
	choreographyBrokerClaimNamesAnotherCompleteCompiledGraphRootError                          = "execution: claim names another complete compiled graph root"
	choreographyBrokerResolvedInputsDifferFromSignedPredecessorFinalityError                   = "execution: resolved inputs differ from signed predecessor finality"
	choreographyBrokerResolvedInputDigestIsEmptyError                                          = "execution: resolved input digest is empty"
	choreographyBrokerClaimDoesNotMatchTheIndexedTaskError                                     = "execution: claim does not match the indexed task"
	choreographyBrokerClaimSuppliesUnverifiedCompiledTemplateOrFilledInputsError               = "execution: claim supplies unverified compiled template or filled inputs"
	choreographyBrokerClaimSExactInputIdentityDigestDiffersError                               = "execution: claim's exact input identity digest differs"
	choreographyBrokerClaimOmitsSignedPredecessorIdentitiesError                               = "execution: claim omits signed predecessor identities"
	choreographyBrokerClaimPredecessorNamedIsNotLogicallyFinalErrorFormat                      = "execution: claim predecessor %q is not logically final"
	choreographyBrokerClaimPredecessorNamedNamesAnotherSignedResultErrorFormat                 = "execution: claim predecessor %q names another signed result"
	choreographyBrokerFatalBindingCauseFormat                                                  = "%w: %w"
	choreographyBrokerPersistenceReturnedAMismatchedClaimError                                 = "execution: persistence returned a mismatched claim"
	choreographyBrokerNodeNamedHasNoCurrentAdmittedAuthorityErrorFormat                        = "execution: node %q has no current admitted authority"
	choreographyBrokerJoinDiffersFromPinnedCompleteGraphError                                  = "execution: join differs from pinned complete graph"
	choreographyBrokerJoiningNodeIsOutsideLateAdmissionPolicyError                             = "execution: joining node is outside late admission policy"
	choreographyBrokerSettledJoinReceiptHasAnotherCapacityAuthorityError                       = "execution: settled join receipt has another capacity authority"
	choreographyBrokerJoinReceiptQueryDiffersFromBrokerIdentityError                           = "execution: join receipt query differs from broker identity"
	choreographyBrokerInputPredecessorIsNotFinalError                                          = "execution: input predecessor is not final"
	choreographyBrokerTaskInputIdentityHasNoBrokerError                                        = "execution: task input identity has no broker"
	choreographyBrokerTaskNamedIsNotReadyForExactInputIdentityErrorFormat                      = "execution: task %q is not ready for exact input identity"
	choreographyBrokerReadyFrameHasNoExactInputIdentityError                                   = "execution: ready frame has no exact input identity"
	choreographyBrokerTaskNamedCannotPublishAReadyFrameErrorFormat                             = "execution: task %q cannot publish a ready frame"
	choreographyBrokerReadyFrameDiffersFromSignedPredecessorInputsError                        = "execution: ready frame differs from signed predecessor inputs"
	choreographyBrokerResultPayloadIsMissingError                                              = "execution: result payload is missing"
	choreographyBrokerCompiledPickupIdentityRequiredError                                      = "execution: compiled executable claim requires an exact pickup identity"
	choreographyBrokerResultBelongsToAnotherPinnedRunError                                     = "execution: result belongs to another pinned run"
	choreographyBrokerProposalIdReusedForAnotherResultError                                    = "execution: proposal ID reused for another result"
	choreographyBrokerPersistedResultRequiresRunStateReconciliationError                       = "execution: persisted result requires run-state reconciliation"
	choreographyBrokerResultDoesNotAnswerTheActiveClaimError                                   = "execution: result does not answer the active claim"
	choreographyBrokerPersistenceReturnedAMismatchedResultError                                = "execution: persistence returned a mismatched result"
	choreographyBrokerInvalidCancellationAcknowledgementError                                  = "execution: invalid cancellation acknowledgement"
	choreographyBrokerReusedAcknowledgementIdentityError                                       = "execution: reused acknowledgement identity"
	choreographyBrokerAcknowledgementHasNoActiveAttemptError                                   = "execution: acknowledgement has no active attempt"
	choreographyBrokerPersistedAcknowledgementDiffersError                                     = "execution: persisted acknowledgement differs"
	choreographyBrokerInvalidAttemptDecisionError                                              = "execution: invalid attempt decision"
	choreographyBrokerPersistenceReturnedNoDecisionCommitError                                 = "execution: persistence returned no decision commit"
	choreographyBrokerLocalAuthorityOutcomeIsNotAdmissibleError                                = "execution: local authority outcome is not admissible"
	choreographyBrokerPackageOutcomeHasNoSharedEvaluatorError                                  = "execution: package outcome has no shared evaluator"
	choreographyBrokerBlockedTaskIsNotAdmissibleError                                          = "execution: blocked task is not admissible"
	choreographyBrokerLocalFailureHasNoInertDelegatedTaskError                                 = "execution: local failure has no inert delegated task"
	choreographyBrokerInvalidLocalFailureEvidenceError                                         = "execution: invalid local failure evidence"
	choreographyBrokerPreparedTaskNamesAnotherFailureCauseError                                = "execution: prepared task names another failure cause"
	choreographyBrokerBlockedTaskNamesAnotherSettledPackageError                               = "execution: blocked task names another settled package"
	choreographyBrokerBlockedTaskNamesAnotherPreparedProviderError                             = "execution: blocked task names another prepared provider"
	choreographyBrokerBlockedTaskHasNoSharedOutcomeEvaluatorError                              = "execution: blocked task has no shared outcome evaluator"
	choreographyBrokerBlockedTaskDiffersFromSharedSkipPolicyError                              = "execution: blocked task differs from shared skip policy"
	choreographyBrokerReceiptQueryBelongsToAnotherRunError                                     = "execution: receipt query belongs to another run"
	choreographyBrokerReceiptQueryNamesAnotherTaskRefError                                     = "execution: receipt query names another task ref"
)

// ErrChoreographyBindingFatal means trusted effective-input resolution failed
// after exact graph readiness. The broker signs RunStopping before returning it.
var ErrChoreographyBindingFatal = errors.New(choreographyBrokerFatalChoreographyInputBindingError)

// ErrChoreographyResultWon asks a recovering first node to reread the signed
// ledger: a Result was accepted before its exact Cancel task CAS could land.
var ErrChoreographyResultWon = errors.New(choreographyBrokerResultWonTheCancellationRaceError)

// ErrChoreographyTaskAlreadyFinal asks a lagging observer to consume the
// signed terminal event rather than cancel an obsolete pickup identity.
var ErrChoreographyTaskAlreadyFinal = errors.New(choreographyBrokerTaskAlreadyFinalBeforeCancellationError)

// ChoreographyTaskSpec is one task independently reconstructed by every
// participant. The first node also binds it to the precreated Git task ref.
type ChoreographyTaskSpec struct {
	Task                       string
	Package                    string
	Kind                       string
	Stage                      string
	Recording                  bool
	Branch                     string
	ReservationOID             string
	InputsDigest               string
	Virtual                    bool
	LocalAuthority             bool
	ExecutorOwned              bool
	HybridSegment              string `json:"hybridSegment,omitempty"`
	OperationPolicyDigest      string `json:"operationPolicyDigest,omitempty"`
	RetryAfterUncertainAttempt bool   `json:"retryAfterUncertainAttempt,omitempty"`
	MaxAttempts                int    `json:"maxAttempts,omitempty"`
	NeedsPreparedInput         bool
	InputIdentity              string `json:"inputIdentity,omitempty"`
	Budget                     string
	Weight                     int
	Placement                  Placement
	Platforms                  []string
	TemplateDigest             string
	Predecessors               []string
	PreparedProviders          []string
	EligibleNodes              []string
}

// ChoreographyPersistable is the sole Git-writing capability. Only the first
// node constructs one; a non-first choreographer receives a return client.
// PersistClaim and PersistResult settle unknown push outcomes by exact ref
// reads and return a receipt only after the corresponding commit is durable.
// PersistDecision records retry or finality on that same task ref before the
// indexed graph or capacity ledger changes.
type ChoreographyPersistable interface {
	PersistCancel(context.Context, ChoreographyCancellation) (ChoreographyCancellationReceipt, error)
	PersistClaim(context.Context, ChoreographyClaimProposal) (ChoreographyReceipt, error)
	PersistRefusal(context.Context, ChoreographyClaimProposal, string) (ChoreographyReceipt, error)
	PersistResult(context.Context, ChoreographyResultProposal, *os.File) (ChoreographyReceipt, error)
	PersistAck(context.Context, ChoreographyAckProposal) (ChoreographyReceipt, error)
	PersistDecision(context.Context, ChoreographyDecision) (string, error)
	PersistLocalOutcome(context.Context, ChoreographyLocalOutcome) (string, error)
	PersistBlocked(context.Context, ChoreographyBlockedOutcome) (string, error)
	PersistFrameReady(context.Context, ChoreographyFrameReadyRequest) error
	PersistJoin(context.Context, ChoreographyJoinProposal) (ChoreographyJoinReceipt, error)
	LookupJoinReceipt(context.Context, ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error)
	LookupReceipt(context.Context, ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error)
	ReadEvents(context.Context, ChoreographyEventCursor, int) (ChoreographyEventPage, error)
	LedgerHead(context.Context) (ChoreographyEventCursor, error)
	StopClaims(context.Context) (ChoreographyEventCursor, error)
}

// ChoreographyDecision is made by the first node's release/task policy after
// an attempt result has been checked. Retry keeps the logical task live;
// terminal success admits it to successors. Failure never releases a
// successor by accident.
type ChoreographyDecision struct {
	ChoreographyRunBinding
	Task       string
	Branch     string
	Attempt    int
	Node       string
	ResultOID  string
	OfferedOID string
	Retry      bool
	// Unclaimed settles an offered assignment that lost the queue deadline
	// before any Claim. A retry names the offered Assignment in ResultOID;
	// a final exhausted attempt names its pre-hook Cancel fence there and
	// identifies that original Assignment in OfferedOID.
	Unclaimed      bool
	Succeeded      bool
	PackageOutcome string
}

// ChoreographyCancellation is the first node's exact revocation of an
// accepted compiled attempt. The task ref must still name ClaimOID; a Result
// that wins that CAS is handled as a result, never as an acknowledged stop.
type ChoreographyCancellation struct {
	ChoreographyRunBinding
	Task                   string
	Branch                 string
	Attempt                int
	Node                   string
	AssignmentOID          string
	ClaimOID               string
	CancelReplyDeadlineUTC string
}

// ChoreographyCancellationReceipt repeats the deadline in the exact signed
// Cancel. An unresolved push retry must reuse that original deadline.
type ChoreographyCancellationReceipt struct {
	OID                    string
	CancelReplyDeadlineUTC string
}

// ChoreographyLocalOutcome is asserted only by the first node after its
// native publish/record path has settled. The effect digest binds exact
// publication and record evidence outside the coordination repository.
type ChoreographyLocalOutcome struct {
	ChoreographyRunBinding
	Task           string                          `json:"task"`
	Node           string                          `json:"node"`
	ClaimOID       string                          `json:"claimOid"`
	EffectDigest   string                          `json:"effectDigest"`
	EffectEvidence ChoreographyLocalEffectEvidence `json:"effectEvidence"`
	Succeeded      bool                            `json:"succeeded"`
	PackageOutcome string                          `json:"packageOutcome,omitempty"`
}

// ChoreographyBlockedOutcome is emitted after the shared release outcome
// evaluator decides that an unclaimed task must be skipped. It carries the
// exact settled package outcome only when that package has reached finality.
type ChoreographyBlockedOutcome struct {
	ChoreographyRunBinding
	Task           string                            `json:"task"`
	Attempt        int                               `json:"attempt"`
	ExpectedOID    string                            `json:"expectedOid,omitempty"`
	Package        string                            `json:"package"`
	BlockedBy      string                            `json:"blockedBy"`
	PackageOutcome string                            `json:"packageOutcome,omitempty"`
	LocalFailure   *ChoreographyLocalFailureEvidence `json:"localFailure,omitempty"`
}

// ChoreographyLocalFailureEvidence is the first node's signed attestation of
// an actual pre-claim error after its local outcome hooks have settled. It
// never contains the error text, paths, or credentials.
type ChoreographyLocalFailureEvidence struct {
	Part           string `json:"part"`
	ErrorSHA256    string `json:"errorSha256"`
	ReservationOID string `json:"reservationOid"`
}

func validChoreographyLocalFailure(e *ChoreographyLocalFailureEvidence, reservationOID string) bool {
	if e == nil || e.ReservationOID == choreographyBrokerAbsentState || e.ReservationOID != reservationOID ||
		!validSlotHex(e.ErrorSHA256, choreographyFailureDigestHexSize) {
		return choreographyBrokerLocalFailureInvalid
	}
	switch e.Part {
	case choreographyFailurePartPrelude, choreographyFailurePartInputs,
		choreographyFailurePartFrame, choreographyFailurePartSnapshot,
		choreographyFailurePartPlacement:
		return choreographyBrokerLocalFailureValid
	default:
		return choreographyBrokerLocalFailureInvalid
	}
}

// FirstNodeBrokerOptions supplies the independently compiled graph and
// capacities. Capacity is a weighted slot budget, not a task-count limit.
type FirstNodeBrokerOptions struct {
	Binding                   ChoreographyRunBinding
	GraphRootOID              string
	InitialMembershipEpochOID string
	JoinPolicy                ChoreographyJoinPolicy
	FirstNode                 string
	Tasks                     []ChoreographyTaskSpec
	Templates                 []ChoreographyCompiledTemplate
	Members                   []ChoreographyRuntimeNode
	NodeCapacity              map[string]int
	Budgets                   map[string]int
	// ClaimsAhead is the run's signed bootstrap field that admits claims
	// held ahead (choreography_claim_ahead_broker.go).
	ClaimsAhead            bool
	ResolveInputs          func(context.Context, string) (string, error)
	ResolveBindings        func(context.Context, string, string) (ChoreographyTaskBindings, error)
	OnClaimAccepted        func(ChoreographyTaskSpec, ChoreographyTaskBindings)
	OnFatalBinding         func(error)
	ValidateJoinReport     func(*NodeReport) error
	VerifyNodeJoin         func(context.Context, ChoreographyJoinProposal) error
	OutcomePolicy          ChoreographyOutcomePolicyx
	Persist                ChoreographyPersistable
	CancelResponseDuration time.Duration
	// DecisionDuration bounds an unstored decision on a task. Without it
	// or Clock there is no decision wait.
	DecisionDuration time.Duration
	// Clock times the store-refusal stop, the decision wait and the
	// admission-bound warning. The store-refusal stop uses the system
	// clock when this is absent.
	Clock clock.Schedulerx
	// Log receives the broker's decisions; the zero logger discards them.
	Log zerolog.Logger
}

type indexedChoreographyTask struct {
	spec                     ChoreographyTaskSpec
	remaining                int
	children                 []string
	attempt                  int
	tip                      string
	claim                    string
	cancel                   string
	queueFence               string
	queueOffered             string
	result                   string
	resultOutputOID          string
	offeredNode              string
	owner                    string
	inputsDigest             string
	preparedBlockedBy        string
	terminal                 bool
	succeeded                bool
	pendingNoClaim           bool
	pendingInertCancel       bool
	pendingPackageSettlement bool
	frameReady               bool
	preparedInputOID         string
	warnedWaitingForNode     bool
	readyAt                  time.Time
	retryReadyOID            string
	pickups                  map[string]*indexedChoreographyPickup
	// sharePreviousClaim is the number of the claim the owner held before
	// this task's: a continuation's share counts from it.
	sharePreviousClaim uint64
}

type indexedChoreographyPickup struct {
	id                     string
	attempt                int
	node                   string
	claimOID               string
	assignmentOID          string
	leaseIntentID          string
	resultReceiptOID       string
	resultOutputOID        string
	cancelOID              string
	cancelReplyDeadlineUTC string
	contactLost            bool
	settled                bool
	settlementDigest       string
	deadlineUTC            string
}

// choreographyPredecessorIdentity retains the accepted raw Result for a
// settled executable predecessor. Native and other no-Result terminals use
// their exact signed terminal task OID.
func choreographyPredecessorIdentity(resultOutputOID, terminalTaskOID string) string {
	if resultOutputOID != choreographyNoAcceptedResultOutputOID {
		return resultOutputOID
	}
	return terminalTaskOID
}

// CancelClaim writes the exact signed Cancel before the first node treats a
// timed-out command as stopped. Capacity remains charged until Ack or Result
// is followed by a durable decision.
func (b *FirstNodeBroker) CancelClaim(ctx context.Context,
	c ChoreographyCancellation) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.settlementApplyFence.err; err != nil {
		return choreographyBrokerAbsentState, err
	}
	task := b.tasks[c.Task]
	if c.ChoreographyRunBinding == b.binding && task != nil && task.terminal &&
		c.Branch == task.spec.Branch {
		return choreographyBrokerAbsentState, ErrChoreographyTaskAlreadyFinal
	}
	if task != nil && task.result != choreographyBrokerAbsentState && task.claim == c.ClaimOID &&
		task.spec.Branch == c.Branch && task.attempt == c.Attempt {
		return choreographyBrokerAbsentState, ErrChoreographyResultWon
	}
	if c.ChoreographyRunBinding != b.binding || task == nil || task.terminal ||
		c.Branch != task.spec.Branch || c.Attempt != task.attempt ||
		c.Node != task.owner || c.ClaimOID != task.claim ||
		c.AssignmentOID == choreographyBrokerAbsentState || task.result != choreographyBrokerAbsentState || task.claim == choreographyBrokerAbsentState {
		return choreographyBrokerAbsentState, fmt.Errorf(choreographyBrokerCancellationDoesNotNameAnActiveClaimError)
	}
	if task.cancel != choreographyBrokerAbsentState {
		return task.cancel, nil
	}
	deadline := time.Now().UTC().Add(b.cancelResponseDuration)
	if deadline.Year() > choreographyPickupLastUTCYear {
		return choreographyBrokerAbsentState, fmt.Errorf(choreographyBrokerInvalidCancellationAcknowledgementError)
	}
	c.CancelReplyDeadlineUTC = deadline.Format(time.RFC3339Nano)
	receipt, err := b.persist.PersistCancel(ctx, c)
	if err != nil {
		return choreographyBrokerAbsentState, err
	}
	if receipt.OID == choreographyBrokerAbsentState || receipt.CancelReplyDeadlineUTC == choreographyBrokerAbsentState {
		return choreographyBrokerAbsentState, fmt.Errorf(choreographyBrokerCancellationHasNoDurableTaskRefError)
	}
	task.cancel, task.tip = receipt.OID, receipt.OID
	for _, pickup := range task.pickups {
		if pickup.claimOID == c.ClaimOID {
			pickup.cancelOID = receipt.OID
			pickup.cancelReplyDeadlineUTC = receipt.CancelReplyDeadlineUTC
			break
		}
	}
	return receipt.OID, nil
}

// FirstNodeBroker validates a proposal against an indexed graph and budgets,
// then asks its Git backend to persist before issuing a receipt. Its mutex
// serializes competing claims and decisions, not script execution.
type FirstNodeBroker struct {
	log zerolog.Logger
	mu  sync.Mutex
	// afterClaimAccepted, when set before frames start, is called after each
	// claim AcceptClaim answers as accepted, a replayed receipt included,
	// once it has released mu. A continuation's claim, accepted with its
	// Result's settlement, does not pass through it.
	afterClaimAccepted func()
	// readAheadTokens holds one token for each Result being read ahead.
	readAheadTokens chan struct{}
	// readiesPreparation names, once execution starts with a preparer to
	// come or once the preparer has started, the events that can make a
	// task ready that the preparer prepares ahead. It is fixed by the graph
	// and read without the broker mutex.
	readiesPreparation atomic.Pointer[choreographyPreparationReadiers]
	// executionStartSequence is the ledger sequence of the execution start
	// this broker signed; zero after a restart.
	executionStartSequence uint64
	nativeInputLane        sync.RWMutex
	binding                ChoreographyRunBinding
	graphRootOID           string
	joinPolicy             ChoreographyJoinPolicy
	templates              map[string]ChoreographyCompiledTemplate
	members                map[string]ChoreographyRuntimeNode
	memberEpoch            map[string]string
	draining               map[string]bool
	firstNode              string
	clock                  clock.Schedulerx
	memberActivity         map[string]choreographyMemberActivity
	firstNodeStartedAt     time.Time
	initialTasksReadyAt    time.Time
	budgetReleasedAt       time.Time
	replaying              bool
	tasks                  map[string]*indexedChoreographyTask
	nodeCaps               map[string]int
	nodeUsed               map[string]int
	// claimsAhead is whether the run admits claims held ahead, and
	// claimsHeldAhead each node's claim counted apart from its capacity
	// (choreography_claim_ahead_broker.go).
	claimsAhead     bool
	claimsHeldAhead map[string]choreographyClaimAhead
	// shareClaimCount numbers the admitted claims in ledger order, and
	// shareLastClaim holds each node's latest: the share leaves out a node
	// held up by a long task (SPEC §28.3).
	shareClaimCount    uint64
	shareLastClaim     map[string]uint64
	budgets            map[string]int
	used               map[string]int
	budgetWake         chan struct{}
	resolveInputs      func(context.Context, string) (string, error)
	resolveBindings    func(context.Context, string, string) (ChoreographyTaskBindings, error)
	onClaimAccepted    func(ChoreographyTaskSpec, ChoreographyTaskBindings)
	onFatalBinding     func(error)
	validateJoinReport func(*NodeReport) error
	verifyNodeJoin     func(context.Context, ChoreographyJoinProposal) error
	outcomePolicy      ChoreographyOutcomePolicyx
	packageState       map[string]string
	// finallyRefused names the nodes this run refused for good (§28.3); see
	// choreography_no_claim_expiry.go.
	finallyRefused         map[string]bool
	sealed                 bool
	stopping               bool
	signedStop             bool
	cancelResponseDuration time.Duration
	executionStarted       bool
	admissionDeadlineUTC   string
	invalidated            bool
	fault                  error
	// refusedDecisions are the node claims whose decision write the store
	// refused, with the time of the first refusal; a refusal that comes a
	// span after the first ends the run.
	refusedDecisions     refusedClaimDecisions
	persist              ChoreographyPersistable
	settlementApplyFence choreographySettlementApplyFence
	// preparation is the ahead preparer's state, while RunReadyPreparation
	// runs.
	preparation *choreographyReadyPreparation
	// resultValidators are the coordinator's output checks of the tasks it
	// waits for; a Result a task's check passes is decided with its
	// acceptance (see choreography_result_settlement_broker.go).
	resultValidators map[string]func(Result) error
	// continuations are the continuation proposals that accompany Result
	// submissions, by the Result they came with, until they are answered; claim
	// arrivals are the ordinary proposals being decided, by task and in the
	// order they took the broker mutex (choreography_continuation_broker.go).
	continuations map[choreographyContinuationResult]*choreographyPendingContinuation
	// settling are the continuations of accepted Results that wait for
	// their T2; a later Result waits for them (awaitEarlierSettlements). It
	// has a lock of its own, so a Result that waits for none never takes
	// the broker's before its turn.
	settling       choreographySettlingContinuations
	claimArrivals  map[uint64]choreographyClaimArrival
	arrivalCounter uint64
	pathLengths    map[string]int
	// bindingResolutions counts the claims from the start of their binding
	// resolution to their decision. Once resolutionsStopped is set none
	// starts, and each end wakes budgetWake, so the close can wait for them
	// before it seals (choreography_close_resolutions.go).
	bindingResolutions int
	resolutionsStopped bool
	// onResolutionsStopped is called, when set, once the close has stopped
	// binding resolutions and before it waits for them: a test's seam to
	// hold a resolution exactly until then.
	onResolutionsStopped func()

	// decisionWaits are the tasks whose decision the first node failed to
	// store, bounded by execution.timeouts.decision; see
	// choreography_decision_wait.go. They have a lock of their own.
	decisionWaits decisionWaits
}

func NewFirstNodeBroker(opts FirstNodeBrokerOptions) (*FirstNodeBroker, error) {
	if err := validateChoreographyRetryPolicy(opts.JoinPolicy, opts.Tasks); err != nil {
		return nil, err
	}
	if opts.CancelResponseDuration == choreographyBrokerZeroCancelResponseDuration {
		opts.CancelResponseDuration = taskReportTimeout
	}
	if opts.CancelResponseDuration < time.Second ||
		opts.CancelResponseDuration > time.Duration(maxChoreographyAdmissionSeconds)*time.Second ||
		opts.CancelResponseDuration%time.Second != choreographyBrokerZeroCancelResponseDuration {
		return nil, fmt.Errorf(choreographyBrokerIncompleteFirstNodeBrokerConfigurationError)
	}
	if !opts.Binding.valid() || opts.GraphRootOID == choreographyBrokerAbsentState || opts.InitialMembershipEpochOID == choreographyBrokerAbsentState ||
		opts.Persist == nil || len(opts.Tasks) == choreographyBrokerNoTasks {
		return nil, fmt.Errorf(choreographyBrokerIncompleteFirstNodeBrokerConfigurationError)
	}
	b := &FirstNodeBroker{log: opts.Log, binding: opts.Binding, graphRootOID: opts.GraphRootOID,
		clock: opts.Clock, memberActivity: make(map[string]choreographyMemberActivity, len(opts.Members)),
		cancelResponseDuration: opts.CancelResponseDuration,
		joinPolicy:             opts.JoinPolicy, templates: make(map[string]ChoreographyCompiledTemplate, len(opts.Templates)),
		members: make(map[string]ChoreographyRuntimeNode), memberEpoch: make(map[string]string),
		draining:  make(map[string]bool),
		firstNode: opts.FirstNode, tasks: make(map[string]*indexedChoreographyTask, len(opts.Tasks)),
		nodeCaps: make(map[string]int, len(opts.NodeCapacity)), nodeUsed: make(map[string]int),
		claimsAhead: opts.ClaimsAhead,
		budgets:     make(map[string]int, len(opts.Budgets)), used: make(map[string]int),
		resolveInputs: opts.ResolveInputs, resolveBindings: opts.ResolveBindings,
		onClaimAccepted:    opts.OnClaimAccepted,
		onFatalBinding:     opts.OnFatalBinding,
		validateJoinReport: opts.ValidateJoinReport,
		verifyNodeJoin:     opts.VerifyNodeJoin,
		outcomePolicy:      opts.OutcomePolicy,
		packageState:       make(map[string]string), persist: opts.Persist,
		budgetWake:      make(chan struct{}),
		readAheadTokens: make(chan struct{}, choreographyReadAheadMaximumCount)}
	b.refusedDecisions.init(opts.Clock)
	b.decisionWaits.init(opts.DecisionDuration, opts.Clock, b.expireDecisionWait)
	for name, capacity := range opts.Budgets {
		if name == choreographyBrokerAbsentState || capacity < choreographyBrokerMinimumCapacitySlots {
			return nil, fmt.Errorf(choreographyBrokerInvalidStageBudgetError)
		}
		b.budgets[name] = capacity
	}
	for node, capacity := range opts.NodeCapacity {
		if node == choreographyBrokerAbsentState || capacity < choreographyBrokerMinimumCapacitySlots {
			return nil, fmt.Errorf(choreographyBrokerInvalidNodeCapacityError)
		}
		b.nodeCaps[node] = capacity
	}
	b.firstNodeStartedAt = b.choreographyNow()
	for _, member := range opts.Members {
		if member.Name == choreographyBrokerAbsentState || member.Capacity < choreographyBrokerMinimumCapacitySlots || b.members[member.Name].Name != choreographyBrokerAbsentState ||
			member.Capacity != b.nodeCaps[member.Name] {
			return nil, fmt.Errorf(choreographyBrokerAdmittedNodeNamedHasInconsistentSignedCapacityErrorFormat, member.Name)
		}
		b.members[member.Name] = member
		b.memberActivity[member.Name] = choreographyMemberActivity{admittedAt: b.firstNodeStartedAt}
		b.memberEpoch[member.Name] = opts.InitialMembershipEpochOID
	}
	for _, template := range opts.Templates {
		if template.Task == choreographyBrokerAbsentState || b.templates[template.Task].Task != choreographyBrokerAbsentState {
			return nil, fmt.Errorf(choreographyBrokerDuplicateCompiledTemplateNamedErrorFormat, template.Task)
		}
		b.templates[template.Task] = template
	}
	for _, spec := range opts.Tasks {
		if spec.Package != choreographyBrokerAbsentState && opts.OutcomePolicy == nil {
			return nil, fmt.Errorf(choreographyBrokerPackageTaskNamedHasNoSharedOutcomePolicyErrorFormat, spec.Task)
		}
		if spec.Task == choreographyBrokerAbsentState || (spec.LocalAuthority && spec.Virtual) ||
			(spec.ExecutorOwned && (spec.Virtual || spec.Placement != PlacementOrchestrator)) ||
			(spec.Kind == KindStage && spec.Stage == choreographyBrokerAbsentState) ||
			(spec.Kind != KindStage && spec.Stage != choreographyBrokerAbsentState) ||
			(spec.Virtual && (spec.Branch != choreographyBrokerAbsentState || spec.ReservationOID != choreographyBrokerAbsentState ||
				spec.Budget != choreographyBrokerAbsentState || spec.Weight != choreographyBrokerNoTaskWeight || len(spec.EligibleNodes) != choreographyBrokerNoEligibleNodes)) ||
			(spec.LocalAuthority && (spec.Branch == choreographyBrokerAbsentState || spec.ReservationOID == choreographyBrokerAbsentState ||
				spec.Budget == choreographyBrokerAbsentState || spec.Weight < choreographyBrokerMinimumTaskWeight || len(spec.EligibleNodes) != choreographyBrokerOneEligibleNode ||
				spec.EligibleNodes[choreographyBrokerFirstEligibleNodeIndex] != opts.FirstNode)) ||
			(!spec.Virtual &&
				(!strings.HasPrefix(spec.Branch, reservationBranchPrefix) || spec.ReservationOID == choreographyBrokerAbsentState ||
					spec.Budget == choreographyBrokerAbsentState || spec.Weight < choreographyBrokerMinimumTaskWeight)) {
			return nil, fmt.Errorf(choreographyBrokerInvalidIndexedTaskNamedErrorFormat, spec.Task)
		}
		if _, exists := b.tasks[spec.Task]; exists {
			return nil, fmt.Errorf(choreographyBrokerDuplicateIndexedTaskNamedErrorFormat, spec.Task)
		}
		for _, node := range spec.EligibleNodes {
			if b.nodeCaps[node] < spec.Weight || b.budgets[spec.Budget] < spec.Weight {
				return nil, fmt.Errorf(choreographyBrokerTaskNamedCannotFitNodeNamedErrorFormat, spec.Task, node)
			}
		}
		b.tasks[spec.Task] = &indexedChoreographyTask{spec: spec, remaining: len(spec.Predecessors),
			attempt: choreographyBrokerFirstAttempt, tip: spec.ReservationOID, inputsDigest: spec.InputsDigest}
	}
	// Build reverse adjacency and reject cycles once, before a proposal can
	// consume capacity. The runtime updates only children of completed tasks.
	indegree := make(map[string]int, len(b.tasks))
	for name, task := range b.tasks {
		for _, predecessor := range task.spec.Predecessors {
			parent := b.tasks[predecessor]
			if parent == nil || predecessor == name {
				return nil, fmt.Errorf(choreographyBrokerInvalidPredecessorNamedOfNamedErrorFormat, predecessor, name)
			}
			// The shared scheduler can state the same dependency edge more
			// than once. Each edge contributes one indegree unit and must be
			// discharged once; a set here would diverge from that graph.
			parent.children = append(parent.children, name)
		}
		indegree[name] = task.remaining
	}
	queue := make([]string, choreographyBrokerNoQueueEntries, len(b.tasks))
	for name, count := range indegree {
		if count == choreographyBrokerNoPredecessors {
			queue = append(queue, name)
		}
	}
	visited := choreographyBrokerNoGraphVisits
	for len(queue) > choreographyBrokerNoQueueEntries {
		name := queue[choreographyBrokerFirstQueueIndex]
		queue = queue[choreographyBrokerNextQueueIndex:]
		visited++
		for _, child := range b.tasks[name].children {
			indegree[child]--
			if indegree[child] == choreographyBrokerNoPredecessors {
				queue = append(queue, child)
			}
		}
	}
	if visited != len(b.tasks) {
		return nil, fmt.Errorf(choreographyBrokerIndexedTaskGraphHasACycleError)
	}
	for _, task := range b.tasks {
		if task.spec.Virtual && task.remaining == choreographyBrokerNoClaimableEdges {
			if err := b.completeVirtual(task); err != nil {
				return nil, err
			}
		}
	}
	if ledger, ok := b.persist.(interface{ bindDecisionDependencyWaits(*FirstNodeBroker) }); ok {
		ledger.bindDecisionDependencyWaits(b)
	}
	return b, nil
}

func (b *FirstNodeBroker) completeVirtual(first *indexedChoreographyTask) error {
	queue := []*indexedChoreographyTask{first}
	for len(queue) > choreographyBrokerNoQueueEntries {
		task := queue[choreographyBrokerFirstQueueIndex]
		queue = queue[choreographyBrokerNextQueueIndex:]
		if task.terminal {
			continue
		}
		if task.spec.Kind != string(KindPrepare) && task.spec.Package != choreographyBrokerAbsentState &&
			b.packageDead(task.spec.Package) {
			task.terminal = choreographyBrokerTaskTerminal
		} else if task.preparedBlockedBy != choreographyBrokerAbsentState {
			task.terminal = choreographyBrokerTaskTerminal
		} else if task.spec.Kind != string(KindPrepare) && task.spec.Package != choreographyBrokerAbsentState && b.outcomePolicy != nil {
			skip, _, err := b.outcomePolicy.ShouldSkip(task.spec.Package)
			if err != nil {
				return err
			}
			if skip || b.packageDead(task.spec.Package) {
				task.terminal = choreographyBrokerTaskTerminal
				if b.packageState[task.spec.Package] == choreographyBrokerAbsentState {
					if err := b.applyPackageOutcome(task.spec.Package, choreographyBrokerOutcomeSkipped); err != nil {
						return err
					}
				}
			} else {
				task.terminal, task.succeeded = choreographyBrokerTaskTerminal, choreographyBrokerTaskSucceeded
			}
		} else {
			task.terminal, task.succeeded = choreographyBrokerTaskTerminal, choreographyBrokerTaskSucceeded
		}
		for _, childName := range task.children {
			child := b.tasks[childName]
			if blocker := task.preparedBlockedBy; blocker != choreographyBrokerAbsentState &&
				choreographyPreparedProviderFor(child.spec, blocker) &&
				(child.preparedBlockedBy == choreographyBrokerAbsentState || blocker < child.preparedBlockedBy) {
				child.preparedBlockedBy = blocker
			}
			b.dischargeEdgeLocked(child)
			if child.spec.Virtual && child.remaining == choreographyBrokerNoClaimableEdges {
				queue = append(queue, child)
			}
		}
	}
	return nil
}

// AcceptClaim is the same path for a remote choreographer and for first-node
// local work. The caller chooses a task; the broker only checks eligibility.
func (b *FirstNodeBroker) AcceptClaim(ctx context.Context, p ChoreographyClaimProposal) (claimReceipt ChoreographyReceipt, claimErr error) {
	key := decisionWaitKey{task: p.Task, kind: decisionWaitKindClaim}
	failure := decisionFailure{key: key, node: p.Node}
	isDecisionObserved := false
	observeDecision := func() {
		isDecisionObserved = true
		if claimErr != nil {
			failure.ctx, failure.err = ctx, claimErr
			b.noteDecisionFailure(failure)
		} else if claimReceipt.Accepted && failure.absentProposalDigest != choreographyBrokerAbsentState {
			b.settleDecisionWait(key, claimReceipt)
		}
	}
	defer func() {
		if !isDecisionObserved {
			observeDecision()
		}
		if claimErr == nil {
			b.logClaimDecision(p, claimReceipt)
			b.forgetRefusedClaimDecision(p)
			if claimReceipt.Accepted && b.afterClaimAccepted != nil {
				b.afterClaimAccepted()
			}
		}
	}()
	ctx = withLedgerReadStep(ctx)
	if err := p.validate(); err != nil {
		return ChoreographyReceipt{}, err
	}
	if p.Continuation {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerContinuationOutsideItsResultError)
	}
	if err := validateChoreographySignedPickupID(b.joinPolicy, b.taskSpec(p.Task), p.PickupID); err != nil {
		return ChoreographyReceipt{}, err
	}
	if p.ChoreographyRunBinding != b.binding || p.GraphRootOID != b.graphRootOID {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimDiffersFromPinnedRunOrCompleteGraphRootError)
	}
	if err := VerifyChoreographyClaimIdentity(b.joinPolicy, p); err != nil {
		return ChoreographyReceipt{}, err
	}
	if p.LeaseIntentID != nodeSlotLeaseID(NodeSlotIntent{Run: p.Run, Task: p.Task, Attempt: p.Attempt, PickupID: p.PickupID}) {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimLeaseIdentityDiffersFromTheExactTaskAttemptError)
	}
	query, err := FormatClaimReceiptQuery(p)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	failure.claimQuery = query
	// Exact durable replay takes precedence over current membership, readiness
	// and capacity. A later drain or finality cannot undo an accepted attempt.
	failure.lookupGeneration = b.decisionWaits.generation.Load()
	if old, found, err := b.persist.LookupReceipt(ctx, query); err != nil {
		return ChoreographyReceipt{}, err
	} else if found {
		if old.Kind != choreographyClaimKind || old.ProposalDigest != query.ProposalDigest ||
			old.Task != p.Task || old.Attempt != p.Attempt || old.Node != p.Node ||
			old.Branch != p.Branch || old.GraphRootOID != p.GraphRootOID {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerDurableClaimReceiptHasAnotherExactProposalIdentityError)
		}
		if old.Accepted {
			b.mu.Lock()
			task := b.tasks[p.Task]
			if task != nil && p.PickupID != choreographyBrokerAbsentState {
				if task.pickups == nil {
					task.pickups = make(map[string]*indexedChoreographyPickup)
				}
				if task.pickups[p.PickupID] == nil {
					task.pickups[p.PickupID] = &indexedChoreographyPickup{
						id: p.PickupID, attempt: p.Attempt, node: p.Node,
						claimOID: old.OID, assignmentOID: old.AssignmentOID,
						leaseIntentID: p.LeaseIntentID, deadlineUTC: old.PickupDeadlineUTC}
				}
			}
			if task != nil && task.claim == choreographyBrokerAbsentState && task.tip == p.ExpectedOID &&
				task.attempt == p.Attempt && task.remaining == choreographyBrokerNoClaimableEdges && !task.terminal {
				task.claim, task.tip, task.owner = old.OID, old.OID, p.Node
				// Only a push of unknown outcome leaves a written claim
				// unrecorded, and its fault stops every later admission,
				// so this claim is still numbered after every claim before
				// it in the ledger and before any after it.
				b.noteShareClaimLocked(task, p.Node)
				b.used[task.spec.Budget] += task.spec.Weight
				b.chargeNodeClaimLocked(p.Node, task, old.OID)
			}
			b.mu.Unlock()
		}
		if old.Refused && old.RefusalReason == ChoreographyRefusalStale {
			b.logLookupStaleClaim(ctx, p)
		}
		b.recoverDecisionWait(query, old)
		return old, nil
	}
	failure.absentProposalDigest = query.ProposalDigest
	b.nativeInputLane.RLock()
	defer b.nativeInputLane.RUnlock()
	// Dynamic environment and source bindings can require Git/object reads.
	// Resolve them outside the broker mutex, then recheck the exact task and
	// ledger epoch under that mutex before the remote CAS.
	b.mu.Lock()
	arrival := b.noteClaimArrivalLocked(p)
	defer b.forgetClaimArrival(arrival)
	precheckTask := b.tasks[p.Task]
	if p.ChoreographyRunBinding != b.binding || p.GraphRootOID != b.graphRootOID ||
		precheckTask == nil || !b.nodeEligible(precheckTask.spec, p.Node) {
		b.mu.Unlock()
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimIsOutsideTheSignedRunGraphOrAdmittedNodeError)
	}
	if !precheckTask.spec.ExecutorOwned && precheckTask.spec.TemplateDigest != choreographyBrokerAbsentState &&
		p.PickupID == choreographyBrokerAbsentState {
		b.mu.Unlock()
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerCompiledPickupIdentityRequiredError)
	}
	if !b.executionStarted {
		defer b.mu.Unlock()
		defer observeDecision()
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalNotReady)
	}
	needsBindings := precheckTask != nil && precheckTask.spec.TemplateDigest != choreographyBrokerAbsentState
	resolver := b.resolveBindings
	isResolving := needsBindings && resolver != nil && b.startBindingResolutionLocked()
	b.mu.Unlock()
	// Given back here only if the resolver panicked, which net/http recovers:
	// otherwise the decision below gives it back, under its lock.
	isCounted := isResolving
	defer func() {
		if isCounted {
			b.endBindingResolution()
		}
	}()
	var resolved ChoreographyTaskBindings
	var resolveErr error
	if isResolving {
		started := time.Now()
		resolved, resolveErr = resolver(ctx, p.Task, p.Node)
		NewClaimBindingStepTrace(b.log, p.Run, p.Task).Finish(claimBindingStepTotal, started)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Record durability before another Claim can fail and before logs or
	// callbacks can suspend the response.
	defer observeDecision()
	if isResolving {
		isCounted = false
		defer b.endBindingResolutionLocked()
	}
	// Forgotten before the mutex is released: a continuation judged in
	// between must not count a proposal already decided as undecided.
	defer delete(b.claimArrivals, arrival)
	if b.fault != nil {
		return ChoreographyReceipt{}, b.fault
	}
	// Once the close stopped resolutions, a claim without a stop fence is
	// not decided: unresolved, it would be decided on bindings nobody
	// resolved, and resolved, its answer may be the close's own teardown
	// of the baselines, not a fault of the task's inputs.
	if needsBindings && resolver != nil && b.resolutionsStopped && !b.stopping {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimArrivedWhileClosingError)
	}
	if p.ChoreographyRunBinding != b.binding {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimBelongsToAnotherPinnedRunError)
	}
	if p.GraphRootOID != b.graphRootOID {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimNamesAnotherCompleteCompiledGraphRootError)
	}
	verdict, judged, err := b.judgeClaimBinding(ctx, p)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	if judged && !verdict.IsAdmissible() {
		b.logStaleClaim(p, verdict)
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalStale)
	}
	task := b.tasks[p.Task]
	if task != nil {
		if err := b.ensureReadyInputsDigestLocked(ctx, task); err != nil {
			return ChoreographyReceipt{}, err
		}
	}
	if task == nil || p.Branch != task.spec.Branch || p.Attempt != task.attempt ||
		!b.nodeEligible(task.spec, p.Node) ||
		p.MembershipEpochOID != b.memberEpoch[p.Node] ||
		p.CapacityAuthorityID != b.members[p.Node].AuthorityID ||
		p.LeaseWeight != task.spec.Weight ||
		(task.offeredNode != choreographyBrokerAbsentState && p.Node != task.offeredNode) ||
		p.InputsDigest != task.inputsDigest {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimDoesNotMatchTheIndexedTaskError)
	}
	if !b.executionStarted || task.remaining != choreographyBrokerNoClaimableEdges {
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalNotReady)
	}
	if b.stopping {
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalStopping)
	}
	if b.sealed || b.packageDead(task.spec.Package) || task.preparedBlockedBy != choreographyBrokerAbsentState || task.terminal {
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalTerminal)
	}
	if b.outcomePolicy != nil && task.spec.Kind != string(KindPrepare) && task.spec.Package != choreographyBrokerAbsentState {
		skip, _, err := b.outcomePolicy.ShouldSkip(task.spec.Package)
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		if skip {
			return b.refuseClaimLocked(ctx, p, ChoreographyRefusalNotReady)
		}
	}
	if task.claim != choreographyBrokerAbsentState || p.ExpectedOID != task.tip {
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalBusy)
	}
	if p.PickupID != choreographyBrokerAbsentState && task.pickups[p.PickupID] != nil {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerDurableClaimReceiptHasAnotherExactProposalIdentityError)
	}
	if b.used[task.spec.Budget]+task.spec.Weight > b.budgets[task.spec.Budget] {
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalBudgetCapacity)
	}
	if b.nodeUsed[p.Node]+task.spec.Weight > b.nodeCaps[p.Node] && !b.isClaimAheadAdmissibleLocked(p.Node, task.spec.Weight) {
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalNodeCapacity)
	}
	if !judged {
		head, err := b.persist.LedgerHead(ctx)
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		if p.ExpectedLedgerOID != head.OID {
			return b.refuseClaimLocked(ctx, p, ChoreographyRefusalStale)
		}
	}
	if task.spec.TemplateDigest != choreographyBrokerAbsentState {
		if p.TemplateDigest != task.spec.TemplateDigest || resolver == nil ||
			len(p.Bindings.Repositories) != choreographyBrokerNoBindings || len(p.Bindings.Inputs) != choreographyBrokerNoBindings ||
			len(p.Bindings.Exports) != choreographyBrokerNoBindings || len(p.Bindings.Env) != choreographyBrokerNoBindings {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimSuppliesUnverifiedCompiledTemplateOrFilledInputsError)
		}
		identityDigest, err := DigestChoreographyTaskBindings(p.Bindings)
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		if identityDigest != p.BindingsDigest {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimSExactInputIdentityDigestDiffersError)
		}
		if len(p.Bindings.PredecessorResultOIDs) != len(task.spec.Predecessors) {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimOmitsSignedPredecessorIdentitiesError)
		}
		for index, name := range task.spec.Predecessors {
			parent := b.tasks[name]
			if parent == nil || !parent.terminal {
				return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimPredecessorNamedIsNotLogicallyFinalErrorFormat, name)
			}
			expected := choreographyPredecessorIdentity(parent.resultOutputOID, parent.tip)
			if p.Bindings.PredecessorResultOIDs[index] != expected {
				return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerClaimPredecessorNamedNamesAnotherSignedResultErrorFormat, name)
			}
		}
		if resolveErr != nil {
			fatal := fmt.Errorf(choreographyBrokerFatalBindingCauseFormat, ErrChoreographyBindingFatal, resolveErr)
			_, stopErr := b.persist.StopClaims(ctx)
			if stopErr != nil {
				return ChoreographyReceipt{}, b.stopOnUnstoredFatalStopLocked(ctx, p, fatal, stopErr)
			}
			b.stopping = choreographyBrokerRunStopping
			b.wakeBudgetWaiters()
			if b.onFatalBinding != nil {
				b.onFatalBinding(fatal)
			}
			receipt, refuseErr := b.refuseClaimLocked(ctx, p, ChoreographyRefusalStopping)
			if refuseErr != nil {
				return ChoreographyReceipt{}, errors.Join(fatal, refuseErr)
			}
			return receipt, fatal
		}
		if task.spec.IsInputIdentityPinned() {
			if refused, receipt, err := b.verifyPinnedClaimBindings(ctx, p, resolved); refused || err != nil {
				return receipt, err
			}
		} else if p.FrameBindingsDigest != choreographyBrokerAbsentState {
			return ChoreographyReceipt{}, fmt.Errorf(pinnedBindingFrameDigestUnexpectedError)
		}
		if task.spec.NeedsPreparedInput && !task.frameReady && resolved.PreparedInputOID != choreographyBrokerAbsentState {
			if err := b.persist.PersistFrameReady(ctx, ChoreographyFrameReadyRequest{
				TaskID: p.Task, Attempt: task.attempt, TaskOID: task.tip,
				PreparedInputOID: resolved.PreparedInputOID, InputsDigest: task.inputsDigest}); err != nil {
				b.latchFrameReadyCASFailure(err)
				return ChoreographyReceipt{}, b.stopOnUnstoredClaimDecisionLocked(ctx, p, err)
			}
			task.frameReady, task.preparedInputOID = choreographyBrokerTaskFrameReady, resolved.PreparedInputOID
			return b.refuseClaimLocked(ctx, p, ChoreographyRefusalNotReady)
		}
		if task.spec.NeedsPreparedInput && (!task.frameReady || task.preparedInputOID == choreographyBrokerAbsentState) {
			return b.refuseClaimLocked(ctx, p, ChoreographyRefusalNotReady)
		}
		if p.Bindings.PreparedInputOID != task.preparedInputOID {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyPreparedIdentityMismatchError)
		}
		if resolved.PreparedInputOID != p.Bindings.PreparedInputOID {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyResolvedPreparedMismatchFormat,
				p.Task, p.Bindings.PreparedInputOID, resolved.PreparedInputOID)
		}
		if !slices.Equal(resolved.PredecessorResultOIDs, p.Bindings.PredecessorResultOIDs) {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyResolvedPredecessorMismatchFormat,
				p.Task, p.Bindings.PredecessorResultOIDs, resolved.PredecessorResultOIDs)
		}
		p.resolvedBindings = &resolved
	}
	receipt, err := b.persist.PersistClaim(ctx, p)
	if errors.Is(err, errChoreographyClaimBindingMoved) {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyClaimBindingMovedMessage,
				logger.Str(ChoreographyRunLogField, p.Run),
				logger.Str(ChoreographyTaskLogField, p.Task),
				logger.Str(ChoreographyWorkerLogField, p.Node))
		}
		return b.refuseClaimLocked(ctx, p, ChoreographyRefusalStale)
	}
	if err != nil {
		if errors.Is(err, errChoreographyAtomicRefused) {
			if b.onFatalBinding != nil {
				b.onFatalBinding(err)
			}
			if _, stopErr := b.persist.StopClaims(ctx); stopErr != nil {
				b.fault = errors.Join(err, stopErr)
				b.wakeBudgetWaiters()
				return ChoreographyReceipt{}, b.fault
			}
			b.stopping = choreographyBrokerRunStopping
			b.wakeBudgetWaiters()
			return b.refuseClaimLocked(ctx, p, ChoreographyRefusalStopping)
		}
		if errors.Is(err, gitx.ErrPushUnknown) || errors.Is(err, errChoreographyAtomicUnresolved) {
			// The exact task and ledger CAS may still land after readback.
			// Keep its pending identity and every physical lease fenced, but
			// wake task observers so the run fails boundedly instead of waiting
			// for a task event that cannot safely be synthesized.
			b.fault = err
			b.wakeBudgetWaiters()
		}
		return ChoreographyReceipt{}, b.stopOnUnstoredClaimDecisionLocked(ctx, p, err)
	}
	if !receipt.Accepted || receipt.Kind != choreographyClaimKind || receipt.ChoreographyRunBinding != b.binding || receipt.Task != p.Task ||
		receipt.Attempt != p.Attempt || receipt.Node != p.Node || receipt.Branch != p.Branch ||
		receipt.ProposalID != p.ProposalID || receipt.ProposalDigest != query.ProposalDigest || receipt.OID == choreographyBrokerAbsentState {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistenceReturnedAMismatchedClaimError)
	}
	task.claim = receipt.OID
	task.tip = receipt.OID
	task.owner = p.Node
	b.noteShareClaimLocked(task, p.Node)
	if p.PickupID != choreographyBrokerAbsentState {
		if task.pickups == nil {
			task.pickups = make(map[string]*indexedChoreographyPickup)
		}
		task.pickups[p.PickupID] = &indexedChoreographyPickup{
			id: p.PickupID, attempt: p.Attempt, node: p.Node,
			claimOID: receipt.OID, assignmentOID: receipt.AssignmentOID,
			leaseIntentID: p.LeaseIntentID, deadlineUTC: receipt.PickupDeadlineUTC}
	}
	b.used[task.spec.Budget] += task.spec.Weight
	b.chargeNodeClaimLocked(p.Node, task, receipt.OID)
	b.noteMemberActivityLocked(p.Node)
	if judged && !verdict.IsAtHead() {
		b.logLaterHeadAdmission(p, verdict)
	}
	if p.resolvedBindings != nil && b.onClaimAccepted != nil {
		b.onClaimAccepted(task.spec, *p.resolvedBindings)
	}
	return receipt, nil
}

// MembershipEpoch is the signed ledger epoch at which a node acquired its
// current capacity authority. Claims pin both values.
func (b *FirstNodeBroker) MembershipEpoch(node string) (string, ChoreographyRuntimeNode, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	member := b.members[node]
	epoch := b.memberEpoch[node]
	if member.Name == choreographyBrokerAbsentState || epoch == choreographyBrokerAbsentState || b.draining[node] {
		return choreographyBrokerAbsentState, ChoreographyRuntimeNode{}, fmt.Errorf(choreographyBrokerNodeNamedHasNoCurrentAdmittedAuthorityErrorFormat, node)
	}
	return epoch, member, nil
}

// AdmitNode adds one preauthorized late identity at the exact ledger epoch.
// It holds the same broker lock as claims and stopping; Git persistence then
// serializes the admission with those transitions on the ledger ref.
func (b *FirstNodeBroker) AdmitNode(ctx context.Context, p ChoreographyJoinProposal) (ChoreographyJoinReceipt, error) {
	if err := p.validate(); err != nil {
		return ChoreographyJoinReceipt{}, err
	}
	if p.ChoreographyRunBinding != b.binding || p.GraphRootOID != b.graphRootOID {
		return ChoreographyJoinReceipt{}, fmt.Errorf(choreographyBrokerJoinDiffersFromPinnedCompleteGraphError)
	}
	query, err := FormatChoreographyJoinReceiptQuery(p)
	if err != nil {
		return ChoreographyJoinReceipt{}, err
	}
	if err := VerifyChoreographyJoinIdentity(b.joinPolicy, p); err != nil {
		return b.refuseUnadmittedJoin(ctx, p, query.RequestDigest, choreographyJoinRefusalIdentity)
	}
	if b.verifyNodeJoin != nil {
		if err := b.verifyNodeJoin(ctx, p); err != nil {
			return b.refuseUnadmittedJoin(ctx, p, query.RequestDigest, choreographyJoinRefusalIdentity)
		}
	}
	if b.validateJoinReport != nil {
		if err := b.validateJoinReport(&p.Report); err != nil {
			return b.refuseUnadmittedJoin(ctx, p, query.RequestDigest, choreographyJoinRefusalReport)
		}
	}
	if old, found, err := b.persist.LookupJoinReceipt(ctx, query); err != nil {
		return ChoreographyJoinReceipt{}, err
	} else if found {
		return old, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fault != nil {
		return ChoreographyJoinReceipt{}, b.fault
	}
	if b.stopping || b.sealed || b.members[p.Node].Name != choreographyBrokerAbsentState {
		head, err := b.persist.LedgerHead(ctx)
		if err != nil {
			return ChoreographyJoinReceipt{}, err
		}
		reason := choreographyJoinRefusalAlreadyAdmitted
		if b.stopping || b.sealed {
			reason = choreographyJoinRefusalStopping
		}
		return ChoreographyJoinReceipt{ChoreographyRunBinding: p.ChoreographyRunBinding,
			BootstrapOID: p.BootstrapOID, GraphRootOID: p.GraphRootOID,
			Node: p.Node, RequestID: p.RequestID, RequestDigest: query.RequestDigest,
			Refused: choreographyBrokerSignedRefusal, Reason: reason, Cursor: head}, nil
	}
	allowed, found := b.joinPolicy.AuthorizedNode(p.Node)
	if !found || !allowed.LateJoin || allowed.CoordinationEndpoint != p.Endpoint {
		return ChoreographyJoinReceipt{}, fmt.Errorf(choreographyBrokerJoiningNodeIsOutsideLateAdmissionPolicyError)
	}
	receipt, err := b.persist.PersistJoin(ctx, p)
	if err != nil {
		return ChoreographyJoinReceipt{}, err
	}
	if receipt.Accepted {
		if receipt.Member.Name != p.Node || receipt.Member.AuthorityID != p.Report.AuthorityID ||
			receipt.Member.Capacity != p.Report.Capacity || receipt.Cursor.OID == choreographyBrokerAbsentState {
			return ChoreographyJoinReceipt{}, fmt.Errorf(choreographyBrokerSettledJoinReceiptHasAnotherCapacityAuthorityError)
		}
		b.members[p.Node] = receipt.Member
		b.memberActivity[p.Node] = choreographyMemberActivity{admittedAt: b.choreographyNow()}
		b.memberEpoch[p.Node] = receipt.Cursor.OID
		b.nodeCaps[p.Node] = receipt.Member.Capacity
		b.wakeBudgetWaiters()
	}
	return receipt, nil
}

func (b *FirstNodeBroker) refuseUnadmittedJoin(ctx context.Context, p ChoreographyJoinProposal,
	digest, reason string) (ChoreographyJoinReceipt, error) {
	head, err := b.persist.LedgerHead(ctx)
	if err != nil {
		return ChoreographyJoinReceipt{}, err
	}
	return ChoreographyJoinReceipt{ChoreographyRunBinding: p.ChoreographyRunBinding,
		BootstrapOID: p.BootstrapOID, GraphRootOID: p.GraphRootOID,
		Node: p.Node, RequestID: p.RequestID, RequestDigest: digest,
		Refused: choreographyBrokerSignedRefusal, Reason: reason, Cursor: head}, nil
}

func (b *FirstNodeBroker) LookupJoinReceipt(ctx context.Context, query ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error) {
	if query.ChoreographyRunBinding != b.binding || query.GraphRootOID != b.graphRootOID {
		return ChoreographyJoinReceipt{}, choreographyBrokerReceiptNotFound, fmt.Errorf(choreographyBrokerJoinReceiptQueryDiffersFromBrokerIdentityError)
	}
	return b.persist.LookupJoinReceipt(ctx, query)
}

func (b *FirstNodeBroker) nodeEligible(spec ChoreographyTaskSpec, name string) bool {
	member := b.members[name]
	if member.Name == choreographyBrokerAbsentState || b.draining[name] || member.Capacity < spec.Weight ||
		!isPlatformCompatible(member.Platform, spec.Platforms) {
		return choreographyBrokerNodeIneligible
	}
	switch spec.Placement {
	case PlacementOrchestrator:
		return member.First
	case PlacementWorker:
		return !member.First
	case PlacementAnyNode:
		return choreographyBrokerNodeEligible
	default:
		return slices.Contains(spec.EligibleNodes, name)
	}
}

// IsEligibleNodeAdmitted checks stable signed placement. No-claim expiry
// additionally judges each admitted node’s liveness for the exact task.
func (b *FirstNodeBroker) IsEligibleNodeAdmitted(taskID string) bool {
	if b == nil {
		return choreographyBrokerNodeIneligible
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	task := b.tasks[taskID]
	if task == nil {
		return choreographyBrokerNodeIneligible
	}
	for node := range b.members {
		if b.isNoClaimEligibleLocked(task.spec, node) {
			return choreographyBrokerNodeEligible
		}
	}
	return choreographyBrokerNodeIneligible
}

// ensureReadyInputsDigestLocked fixes a ready task's signed input digest
// once, after checking it against the inputs the first node resolves.
func (b *FirstNodeBroker) ensureReadyInputsDigestLocked(ctx context.Context, task *indexedChoreographyTask) error {
	if task.inputsDigest != choreographyBrokerAbsentState || task.remaining != choreographyBrokerNoClaimableEdges {
		return nil
	}
	digest, err := b.readyInputsDigest(task)
	if err != nil {
		return err
	}
	if b.resolveInputs != nil {
		provided, err := b.resolveInputs(ctx, task.spec.Task)
		if err != nil {
			return err
		}
		if provided != digest {
			return fmt.Errorf(choreographyBrokerResolvedInputsDifferFromSignedPredecessorFinalityError)
		}
	}
	if digest == choreographyBrokerAbsentState {
		return fmt.Errorf(choreographyBrokerResolvedInputDigestIsEmptyError)
	}
	task.inputsDigest = digest
	return nil
}

func (b *FirstNodeBroker) readyInputsDigest(task *indexedChoreographyTask) (string, error) {
	predecessors := make([]ChoreographyInputFinality, choreographyBrokerNoPredecessors, len(task.spec.Predecessors))
	for _, name := range task.spec.Predecessors {
		parent := b.tasks[name]
		if parent == nil || !parent.terminal {
			return choreographyBrokerAbsentState, fmt.Errorf(choreographyBrokerInputPredecessorIsNotFinalError)
		}
		predecessors = append(predecessors, ChoreographyInputFinality{
			Task: name, OID: parent.tip, Succeeded: parent.succeeded})
	}
	return ChoreographyReadyInputsDigest(b.binding, task.spec.Task, predecessors)
}

// ExpectedInputIdentity exposes only signed immediate-predecessor identities
// to the first node's ready-frame registration and local picker.
func (b *FirstNodeBroker) ExpectedInputIdentity(taskID string) (string, []string, error) {
	if b == nil {
		return choreographyBrokerAbsentState, nil, fmt.Errorf(choreographyBrokerTaskInputIdentityHasNoBrokerError)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	task := b.tasks[taskID]
	if task == nil || task.remaining != choreographyBrokerNoClaimableEdges || task.terminal {
		return choreographyBrokerAbsentState, nil, fmt.Errorf(choreographyBrokerTaskNamedIsNotReadyForExactInputIdentityErrorFormat, taskID)
	}
	digest, err := b.readyInputsDigest(task)
	if err != nil {
		return choreographyBrokerAbsentState, nil, err
	}
	ids := make([]string, choreographyBrokerNoQueueEntries, len(task.spec.Predecessors))
	for _, name := range task.spec.Predecessors {
		parent := b.tasks[name]
		id := choreographyPredecessorIdentity(parent.resultOutputOID, parent.tip)
		ids = append(ids, id)
	}
	return digest, ids, nil
}

// MarkFrameReady signs a ledger-only wake after the first node has prepared
// the dynamic frame needed to validate an exact peer claim.
func (b *FirstNodeBroker) MarkFrameReady(ctx context.Context, taskID, preparedInputOID, inputsDigest string) error {
	if b == nil || inputsDigest == choreographyBrokerAbsentState {
		return fmt.Errorf(choreographyBrokerReadyFrameHasNoExactInputIdentityError)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.settlementApplyFence.err; err != nil {
		return err
	}
	task := b.tasks[taskID]
	if task == nil || task.terminal || task.remaining != choreographyBrokerNoClaimableEdges || task.claim != choreographyBrokerAbsentState ||
		task.spec.Virtual || task.spec.TemplateDigest == choreographyBrokerAbsentState {
		return fmt.Errorf(choreographyBrokerTaskNamedCannotPublishAReadyFrameErrorFormat, taskID)
	}
	expected, err := b.readyInputsDigest(task)
	if err != nil {
		return err
	}
	if expected != inputsDigest {
		return fmt.Errorf(choreographyBrokerReadyFrameDiffersFromSignedPredecessorInputsError)
	}
	if task.frameReady && task.preparedInputOID != preparedInputOID {
		return fmt.Errorf(choreographyPreparedIdentityMismatchError)
	}
	if task.spec.NeedsPreparedInput && preparedInputOID == choreographyBrokerAbsentState {
		return fmt.Errorf(choreographyPreparedIdentityMismatchError)
	}
	if err := b.persist.PersistFrameReady(ctx, ChoreographyFrameReadyRequest{
		TaskID: taskID, Attempt: task.attempt, TaskOID: task.tip,
		PreparedInputOID: preparedInputOID, InputsDigest: inputsDigest}); err != nil {
		b.latchFrameReadyCASFailure(err)
		return err
	}
	task.frameReady, task.preparedInputOID = choreographyBrokerTaskFrameReady, preparedInputOID
	return nil
}

// A failed atomic ready-frame write cannot be inferred from an absent event.
// Keep uncertain CAS state and wake observers instead of waiting for admission.
func (b *FirstNodeBroker) latchFrameReadyCASFailure(err error) {
	if errors.Is(err, errChoreographyAtomicUnresolved) ||
		errors.Is(err, errChoreographyAtomicRefused) {
		b.fault = err
		b.wakeBudgetWaiters()
	}
}

// AcceptResult imports bytes and records an attempt result. It deliberately
// retains capacity and predecessor counters until the first node persists a
// retry/finality decision; Result alone is not a logical task outcome.
func (b *FirstNodeBroker) AcceptResult(ctx context.Context, p ChoreographyResultProposal, payload *os.File) (ChoreographyReceipt, error) {
	ctx = withLedgerReadStep(ctx)
	if payload == nil || p.validate(p.PayloadBytes) != nil {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerResultPayloadIsMissingError)
	}
	if err := validateChoreographySignedPickupID(b.joinPolicy, b.taskSpec(p.Task), p.PickupID); err != nil {
		return ChoreographyReceipt{}, err
	}
	ctx, endReadAhead := b.startResultReadAhead(ctx, p, payload)
	defer endReadAhead()
	b.awaitEarlierSettlements(ctx, p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.settlementApplyFence.err; err != nil {
		return ChoreographyReceipt{}, err
	}
	if p.ChoreographyRunBinding != b.binding {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerResultBelongsToAnotherPinnedRunError)
	}
	query, err := FormatResultReceiptQuery(p)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	key := decisionWaitKey{task: p.Task, kind: decisionWaitKindResult}
	if old, found, err := b.persist.LookupReceipt(ctx, query); err != nil {
		b.noteDecisionFailure(decisionFailure{ctx: ctx, key: key, node: p.Node, err: err})
		return ChoreographyReceipt{}, err
	} else if found {
		if old.Kind != choreographyResultKind || old.ProposalDigest != query.ProposalDigest || old.Task != p.Task || old.Attempt != p.Attempt ||
			old.Node != p.Node || old.Branch != p.Branch {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerProposalIdReusedForAnotherResultError)
		}
		task := b.tasks[p.Task]
		if p.PickupID != choreographyBrokerAbsentState {
			if task == nil || task.pickups[p.PickupID] == nil ||
				task.pickups[p.PickupID].claimOID != p.ClaimOID {
				return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistedResultRequiresRunStateReconciliationError)
			}
			pickup := task.pickups[p.PickupID]
			if pickup.resultReceiptOID == choreographyBrokerAbsentState {
				pickup.resultReceiptOID, pickup.resultOutputOID = old.OID, p.ResultDigest
				b.wakeBudgetWaiters()
			}
			if pickup.resultReceiptOID != old.OID {
				return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistedResultRequiresRunStateReconciliationError)
			}
			if task.claim == p.ClaimOID {
				task.result, task.resultOutputOID = old.OID, p.ResultDigest
			}
			b.recoverDecisionWait(query, old)
			return old, nil
		}
		if task != nil && task.result == choreographyBrokerAbsentState && task.claim == p.ClaimOID &&
			task.attempt == p.Attempt && task.owner == p.Node {
			task.result, task.resultOutputOID = old.OID, p.ResultDigest
			if p.PickupID == choreographyBrokerAbsentState {
				task.tip = old.OID
			}
		}
		if task == nil || task.result != old.OID {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistedResultRequiresRunStateReconciliationError)
		}
		b.recoverDecisionWait(query, old)
		return old, nil
	}
	task := b.tasks[p.Task]
	if task != nil && !task.spec.ExecutorOwned &&
		task.spec.TemplateDigest != choreographyBrokerAbsentState &&
		p.PickupID == choreographyBrokerAbsentState {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerCompiledPickupIdentityRequiredError)
	}
	if p.PickupID != choreographyBrokerAbsentState {
		pickup := (*indexedChoreographyPickup)(nil)
		if task != nil {
			pickup = task.pickups[p.PickupID]
		}
		if pickup == nil || pickup.resultReceiptOID != choreographyBrokerAbsentState ||
			pickup.cancelOID != choreographyBrokerAbsentState ||
			pickup.claimOID != p.ClaimOID || pickup.attempt != p.Attempt ||
			pickup.node != p.Node || p.Branch != task.spec.Branch ||
			p.InputsDigest != task.inputsDigest {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerResultDoesNotAnswerTheActiveClaimError)
		}
		receipt, settlement, err := b.persistPickupResult(ctx, task, pickup, p, payload)
		if err != nil {
			b.noteDecisionFailure(decisionFailure{ctx: ctx, key: key, node: p.Node, err: err,
				absentProposalDigest: query.ProposalDigest, lookupGeneration: b.decisionWaits.generation.Load()})
			return ChoreographyReceipt{}, err
		}
		if !receipt.Accepted || receipt.Kind != choreographyResultKind ||
			receipt.ProposalDigest != query.ProposalDigest || receipt.PickupID != p.PickupID ||
			receipt.OID == choreographyBrokerAbsentState {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistenceReturnedAMismatchedResultError)
		}
		pickup.resultReceiptOID, pickup.resultOutputOID = receipt.OID, p.ResultDigest
		b.noteMemberActivityLocked(p.Node)
		b.wakeBudgetWaiters()
		b.settleDecisionWait(key, receipt)
		if task.claim == p.ClaimOID {
			task.result, task.resultOutputOID = receipt.OID, p.ResultDigest
		}
		if settlement.decisionOID != choreographyBrokerAbsentState {
			settlement.decision.ResultOID = receipt.OID
			if err := b.applyPickupDecision(task, pickup, settlement.decision, settlement.decisionOID); err != nil {
				return ChoreographyReceipt{}, err
			}
		}
		return receipt, nil
	}
	if task == nil || task.terminal || task.result != choreographyBrokerAbsentState || task.claim == choreographyBrokerAbsentState || task.cancel != choreographyBrokerAbsentState ||
		p.Branch != task.spec.Branch || p.InputsDigest != task.inputsDigest ||
		p.Attempt != task.attempt || p.ClaimOID != task.claim || p.Node != task.owner {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerResultDoesNotAnswerTheActiveClaimError)
	}
	receipt, err := b.persist.PersistResult(ctx, p, payload)
	if err != nil {
		b.noteDecisionFailure(decisionFailure{ctx: ctx, key: key, node: p.Node, err: err,
			absentProposalDigest: query.ProposalDigest, lookupGeneration: b.decisionWaits.generation.Load()})
		return ChoreographyReceipt{}, err
	}
	if !receipt.Accepted || receipt.Terminal || receipt.Kind != choreographyResultKind || receipt.ChoreographyRunBinding != b.binding ||
		receipt.Task != p.Task || receipt.Attempt != p.Attempt || receipt.Node != p.Node ||
		receipt.Branch != p.Branch || receipt.ProposalID != p.ProposalID || receipt.ProposalDigest != query.ProposalDigest || receipt.OID == choreographyBrokerAbsentState {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistenceReturnedAMismatchedResultError)
	}
	task.result = receipt.OID
	task.resultOutputOID = p.ResultDigest
	b.noteMemberActivityLocked(p.Node)
	if p.PickupID == choreographyBrokerAbsentState {
		task.tip = receipt.OID
	}
	b.settleDecisionWait(key, receipt)
	return receipt, nil
}

// AcceptAck records that the selected choreographer stopped after observing
// the exact Cancel commit. Capacity remains fenced until first-node policy
// explicitly decides whether this attempt is retryable.
func (b *FirstNodeBroker) AcceptAck(ctx context.Context, p ChoreographyAckProposal) (ChoreographyReceipt, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.settlementApplyFence.err; err != nil {
		return ChoreographyReceipt{}, err
	}
	if p.ChoreographyRunBinding != b.binding || p.Task == choreographyBrokerAbsentState || p.Attempt < choreographyBrokerFirstAttempt || p.ProposalID == choreographyBrokerAbsentState ||
		p.Node == choreographyBrokerAbsentState || p.Branch == choreographyBrokerAbsentState || p.CancelOID == choreographyBrokerAbsentState || p.AssignmentOID == choreographyBrokerAbsentState {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerInvalidCancellationAcknowledgementError)
	}
	query, err := FormatAckReceiptQuery(p)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	if old, found, err := b.persist.LookupReceipt(ctx, query); err != nil {
		return ChoreographyReceipt{}, err
	} else if found {
		if old.Kind != MessageAck || old.ProposalDigest != query.ProposalDigest || old.Branch != p.Branch || old.Node != p.Node || old.Task != p.Task ||
			old.Attempt != p.Attempt {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerReusedAcknowledgementIdentityError)
		}
		return old, nil
	}
	task := b.tasks[p.Task]
	if task != nil && task.spec.Branch == p.Branch {
		for _, pickup := range task.pickups {
			if pickup.cancelOID != p.CancelOID || pickup.attempt != p.Attempt ||
				pickup.node != p.Node || !pickup.contactLost {
				continue
			}
			if pickup.resultReceiptOID != choreographyBrokerAbsentState || pickup.settled {
				return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerAcknowledgementHasNoActiveAttemptError)
			}
			receipt, persistErr := b.persist.PersistAck(ctx, p)
			if persistErr != nil {
				return ChoreographyReceipt{}, persistErr
			}
			if !receipt.Accepted || receipt.Kind != MessageAck ||
				receipt.PickupID != pickup.id || receipt.OID == choreographyBrokerAbsentState {
				return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistedAcknowledgementDiffersError)
			}
			pickup.resultReceiptOID = receipt.OID
			b.noteMemberActivityLocked(p.Node)
			b.wakeBudgetWaiters()
			return receipt, nil
		}
	}
	if task == nil || task.terminal || task.spec.Branch != p.Branch || task.attempt != p.Attempt ||
		task.owner != p.Node || task.claim == choreographyBrokerAbsentState || task.cancel == choreographyBrokerAbsentState ||
		p.CancelOID != task.cancel || task.result != choreographyBrokerAbsentState {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerAcknowledgementHasNoActiveAttemptError)
	}
	receipt, err := b.persist.PersistAck(ctx, p)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	if !receipt.Accepted || receipt.Kind != MessageAck || receipt.Task != p.Task || receipt.Attempt != p.Attempt ||
		receipt.Node != p.Node || receipt.Branch != p.Branch || receipt.ProposalID != p.ProposalID || receipt.ProposalDigest != query.ProposalDigest || receipt.OID == choreographyBrokerAbsentState {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistedAcknowledgementDiffersError)
	}
	if receipt.PickupID != choreographyBrokerAbsentState {
		pickup := task.pickups[receipt.PickupID]
		if pickup == nil || pickup.claimOID != task.claim ||
			pickup.cancelOID != p.CancelOID || pickup.resultReceiptOID != choreographyBrokerAbsentState {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyBrokerPersistedAcknowledgementDiffersError)
		}
		pickup.resultReceiptOID = receipt.OID
	}
	task.result, task.tip, task.resultOutputOID = receipt.OID, receipt.OID, choreographyNoAcceptedResultOutputOID
	b.noteMemberActivityLocked(p.Node)
	return receipt, nil
}

// DecideAttempt is first-node policy, after validating the imported result.
// A retry starts at the next attempt on the same branch. Every logical
// finality releases precedence edges once; the shared package outcome rule
// separately determines which newly ready descendants require Blocked.
func (b *FirstNodeBroker) DecideAttempt(ctx context.Context, d ChoreographyDecision) error {
	ctx = withLedgerReadStep(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.settlementApplyFence.err; err != nil {
		return err
	}
	task := b.tasks[d.Task]
	if task != nil {
		for _, pickup := range task.pickups {
			if pickup.resultReceiptOID == d.ResultOID {
				if task.terminal || !d.Succeeded && task.claim != pickup.claimOID {
					return b.settleLosingPickup(ctx, task, pickup, d)
				}
				return b.decidePickupAttempt(ctx, task, pickup, d)
			}
		}
	}
	if d.ChoreographyRunBinding != b.binding || task == nil || d.Branch != task.spec.Branch || task.result == choreographyBrokerAbsentState ||
		task.terminal || d.Attempt != task.attempt || d.ResultOID != task.result || d.Unclaimed ||
		d.Retry && (d.Succeeded || task.attempt >= task.spec.EffectiveMaxAttempts()) {
		return fmt.Errorf(choreographyBrokerInvalidAttemptDecisionError)
	}
	d.Node = task.owner
	if err := b.validatePackageOutcome(task.spec.Package, d.PackageOutcome); err != nil {
		return err
	}
	decisionOID, err := b.persist.PersistDecision(ctx, d)
	if err != nil {
		return err
	}
	if decisionOID == choreographyBrokerAbsentState {
		return fmt.Errorf(choreographyBrokerPersistenceReturnedNoDecisionCommitError)
	}
	b.releaseChoreographyBudgetLocked(task, task.owner, task.claim)
	b.wakeBudgetWaiters()
	task.claim, task.cancel, task.result, task.owner = choreographyBrokerAbsentState, choreographyBrokerAbsentState, choreographyBrokerAbsentState, choreographyBrokerAbsentState
	task.tip = decisionOID
	if d.Retry {
		b.reopenForSignedRetryLocked(task)
		task.resultOutputOID = choreographyNoAcceptedResultOutputOID
		task.offeredNode = choreographyBrokerAbsentState
		task.frameReady, task.preparedInputOID = choreographyBrokerTaskFrameUnready, choreographyBrokerAbsentState
		return nil
	}
	task.terminal, task.succeeded = choreographyBrokerTaskTerminal, d.Succeeded
	if err := b.applyLandedPackageOutcome(choreographyBrokerAbsentState, task, d.PackageOutcome); err != nil {
		return err
	}
	if task.spec.Package != choreographyBrokerAbsentState && d.PackageOutcome == choreographyBrokerAbsentState &&
		!task.spec.ExecutorOwned {
		task.pendingPackageSettlement = choreographyBrokerPackageSettlementPending
		return nil
	}
	return b.discharge(task)
}

// AcceptLocalOutcome admits a first-node-only effect after native
// publication/recording has settled. A raw script return is insufficient:
// the caller must name the accepted effect identity in EffectDigest.
func (b *FirstNodeBroker) AcceptLocalOutcome(ctx context.Context, outcome ChoreographyLocalOutcome) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.settlementApplyFence.err; err != nil {
		return err
	}
	task := b.tasks[outcome.Task]
	if outcome.ChoreographyRunBinding != b.binding || outcome.Task == choreographyBrokerAbsentState || outcome.Node == choreographyBrokerAbsentState ||
		outcome.EffectDigest == choreographyBrokerAbsentState || task == nil || !task.spec.LocalAuthority ||
		task.remaining != choreographyBrokerNoClaimableEdges || task.terminal || task.claim == choreographyBrokerAbsentState || task.owner != outcome.Node {
		return fmt.Errorf(choreographyBrokerLocalAuthorityOutcomeIsNotAdmissibleError)
	}
	if err := validateChoreographyLocalEffect(outcome, task.spec); err != nil {
		return err
	}
	if err := b.validatePackageOutcome(task.spec.Package, outcome.PackageOutcome); err != nil {
		return err
	}
	outcome.ClaimOID = task.claim
	decisionOID, err := b.persist.PersistLocalOutcome(ctx, outcome)
	if err != nil {
		return err
	}
	task.terminal, task.succeeded, task.tip = choreographyBrokerTaskTerminal, outcome.Succeeded, decisionOID
	b.releaseChoreographyBudgetLocked(task, outcome.Node, outcome.ClaimOID)
	task.claim = choreographyBrokerAbsentState
	if err := b.applyLandedPackageOutcome(choreographyBrokerAbsentState, task, outcome.PackageOutcome); err != nil {
		return err
	}
	if err := b.discharge(task); err != nil {
		return err
	}
	b.wakeBudgetWaiters()
	return nil
}

func (b *FirstNodeBroker) packageDead(pkg string) bool {
	return isChoreographyDeadOutcome(b.packageState[pkg])
}

func (b *FirstNodeBroker) applyPackageOutcome(pkg, outcome string) error {
	if outcome == choreographyBrokerAbsentState {
		return nil
	}
	if b.outcomePolicy != nil {
		if err := b.outcomePolicy.ApplyOutcome(pkg, outcome); err != nil {
			return err
		}
	}
	b.packageState[pkg] = outcome
	return nil
}

func (b *FirstNodeBroker) validatePackageOutcome(pkg, outcome string) error {
	if outcome == choreographyBrokerAbsentState {
		return nil
	}
	if b.outcomePolicy == nil {
		return fmt.Errorf(choreographyBrokerPackageOutcomeHasNoSharedEvaluatorError)
	}
	return b.outcomePolicy.ValidateOutcome(pkg, outcome)
}

func (b *FirstNodeBroker) discharge(task *indexedChoreographyTask) error {
	for _, child := range task.children {
		next := b.tasks[child]
		blocker := task.preparedBlockedBy
		if blocker == choreographyBrokerAbsentState && task.spec.Kind == string(KindPrepare) && !task.succeeded {
			blocker = task.spec.Package
		}
		if blocker != choreographyBrokerAbsentState &&
			choreographyPreparedProviderFor(next.spec, blocker) &&
			(next.preparedBlockedBy == choreographyBrokerAbsentState || blocker < next.preparedBlockedBy) {
			next.preparedBlockedBy = blocker
		}
		b.dischargeEdgeLocked(next)
		if next.spec.Virtual && next.remaining == choreographyBrokerNoClaimableEdges {
			if err := b.completeVirtual(next); err != nil {
				return b.latchSettlementApplyFailure(choreographyBrokerAbsentState, task.spec.Task, err)
			}
		}
	}
	return nil
}

// AcceptBlocked persists the shared evaluator's no-claim conclusion before
// releasing this task's outgoing precedence edges.
func (b *FirstNodeBroker) AcceptBlocked(ctx context.Context,
	outcome ChoreographyBlockedOutcome) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.settlementApplyFence.err; err != nil {
		return err
	}
	task := b.tasks[outcome.Task]
	if outcome.ChoreographyRunBinding != b.binding || task == nil || task.spec.Virtual ||
		task.spec.Package != outcome.Package || task.remaining != choreographyBrokerNoClaimableEdges || task.terminal ||
		task.claim != choreographyBrokerAbsentState || task.offeredNode != choreographyBrokerAbsentState || task.queueFence != choreographyBrokerAbsentState ||
		outcome.BlockedBy == choreographyBrokerAbsentState || outcome.LocalFailure == nil &&
		outcome.BlockedBy == outcome.Package && outcome.PackageOutcome == choreographyBrokerOutcomeFailed {
		return fmt.Errorf(choreographyBrokerBlockedTaskIsNotAdmissibleError)
	}
	if outcome.LocalFailure != nil {
		if task.spec.LocalAuthority || task.attempt != choreographyBrokerFirstAttempt ||
			task.tip != task.spec.ReservationOID || task.preparedBlockedBy != choreographyBrokerAbsentState ||
			outcome.BlockedBy != outcome.Package ||
			outcome.PackageOutcome != choreographyBrokerOutcomeFailed &&
				(outcome.PackageOutcome != choreographyBrokerAbsentState || b.packageState[outcome.Package] != choreographyBrokerOutcomeFailed) {
			return fmt.Errorf(choreographyBrokerLocalFailureHasNoInertDelegatedTaskError)
		}
		if outcome.LocalFailure.ReservationOID == choreographyBrokerAbsentState {
			outcome.LocalFailure.ReservationOID = task.spec.ReservationOID
		}
		if !validChoreographyLocalFailure(outcome.LocalFailure, task.spec.ReservationOID) {
			return fmt.Errorf(choreographyBrokerInvalidLocalFailureEvidenceError)
		}
	} else if task.spec.Kind == string(KindPrepare) && outcome.PackageOutcome == choreographyBrokerAbsentState {
		blocker := task.preparedBlockedBy
		if blocker == choreographyBrokerAbsentState {
			blocker = task.spec.Package
		}
		if outcome.BlockedBy != blocker {
			return fmt.Errorf(choreographyBrokerPreparedTaskNamesAnotherFailureCauseError)
		}
	} else if b.packageDead(outcome.Package) && outcome.PackageOutcome == choreographyBrokerAbsentState {
		if outcome.BlockedBy != outcome.Package {
			return fmt.Errorf(choreographyBrokerBlockedTaskNamesAnotherSettledPackageError)
		}
	} else if task.preparedBlockedBy != choreographyBrokerAbsentState {
		if outcome.BlockedBy != task.preparedBlockedBy {
			return fmt.Errorf(choreographyBrokerBlockedTaskNamesAnotherPreparedProviderError)
		}
	} else if b.packageDead(outcome.Package) {
		if outcome.BlockedBy != outcome.Package {
			return fmt.Errorf(choreographyBrokerBlockedTaskNamesAnotherSettledPackageError)
		}
	} else {
		if b.outcomePolicy == nil {
			return fmt.Errorf(choreographyBrokerBlockedTaskHasNoSharedOutcomeEvaluatorError)
		}
		skip, blocker, err := b.outcomePolicy.ShouldSkip(outcome.Package)
		if err != nil {
			return err
		}
		if !skip || blocker != outcome.BlockedBy {
			return fmt.Errorf(choreographyBrokerBlockedTaskDiffersFromSharedSkipPolicyError)
		}
	}
	if err := b.validatePackageOutcome(outcome.Package, outcome.PackageOutcome); err != nil {
		return err
	}
	outcome.Attempt = task.attempt
	outcome.ExpectedOID = task.tip
	blockedOID, err := b.persist.PersistBlocked(ctx, outcome)
	if err != nil {
		return err
	}
	task.terminal = choreographyBrokerTaskTerminal
	task.tip = blockedOID
	if err := b.applyLandedPackageOutcome(choreographyBrokerAbsentState, task, outcome.PackageOutcome); err != nil {
		return err
	}
	if err := b.discharge(task); err != nil {
		return err
	}
	b.wakeBudgetWaiters()
	return nil
}

func (b *FirstNodeBroker) LookupReceipt(ctx context.Context, q ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	if q.ChoreographyRunBinding != b.binding ||
		(q.Kind != choreographyClaimKind && q.Kind != choreographyResultKind && q.Kind != MessageAck) ||
		q.Task == choreographyBrokerAbsentState || q.Attempt < choreographyBrokerFirstAttempt ||
		q.Branch == choreographyBrokerAbsentState || q.Node == choreographyBrokerAbsentState || q.ProposalID == choreographyBrokerAbsentState || q.ProposalDigest == choreographyBrokerAbsentState {
		return ChoreographyReceipt{}, choreographyBrokerReceiptNotFound, fmt.Errorf(choreographyBrokerReceiptQueryBelongsToAnotherRunError)
	}
	if task := b.tasks[q.Task]; task == nil || task.spec.Branch != q.Branch {
		return ChoreographyReceipt{}, choreographyBrokerReceiptNotFound, fmt.Errorf(choreographyBrokerReceiptQueryNamesAnotherTaskRefError)
	}
	receipt, isFound, err := b.persist.LookupReceipt(ctx, q)
	if isFound && err == nil {
		b.recoverDecisionWait(q, receipt)
	}
	return receipt, isFound, err
}

// StopClaims publishes the durable admission fence while leaving active
// attempts able to return Results and Acks for explicit settlement.
func (b *FirstNodeBroker) StopClaims(ctx context.Context) (ChoreographyEventCursor, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.settlementApplyFence.err; err != nil {
		return ChoreographyEventCursor{}, err
	}
	cursor, err := b.persist.StopClaims(ctx)
	if err != nil {
		b.noteDecisionWaitStopRefusal(err)
		return ChoreographyEventCursor{}, err
	}
	b.stopping = choreographyBrokerRunStopping
	b.wakeBudgetWaiters()
	b.disarmDecisionWaits()
	return cursor, nil
}

// ReadEvents exposes only durable signed ledger changes. It does not derive
// readiness by rescanning the graph for a polling peer.
func (b *FirstNodeBroker) ReadEvents(ctx context.Context, cursor ChoreographyEventCursor,
	maxEvents int) (ChoreographyEventPage, error) {
	return b.persist.ReadEvents(ctx, cursor, maxEvents)
}

// logClaimDecision is how the first node decided one exact proposal. An
// error is returned to the caller instead, which reports it.
func (b *FirstNodeBroker) logClaimDecision(p ChoreographyClaimProposal, receipt ChoreographyReceipt) {
	if receipt.Accepted {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyClaimAcceptedMessage,
				logger.Str(ChoreographyRunLogField, p.Run),
				logger.Str(ChoreographyTaskLogField, p.Task),
				logger.Int(ChoreographyAttemptLogField, p.Attempt),
				logger.Str(ChoreographyWorkerLogField, p.Node),
				logger.Str(ChoreographyPickupLogField, p.PickupID),
				logger.Str(ChoreographyProposalLogField, p.ProposalID))
		}
		return
	}
	if receipt.Refused {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyClaimRefusedMessage,
				logger.Str(ChoreographyRunLogField, p.Run),
				logger.Str(ChoreographyTaskLogField, p.Task),
				logger.Int(ChoreographyAttemptLogField, p.Attempt),
				logger.Str(ChoreographyWorkerLogField, p.Node),
				logger.Str(ChoreographyReasonLogField, receipt.RefusalReason),
				logger.Str(ChoreographyProposalLogField, p.ProposalID))
		}
	}
}
