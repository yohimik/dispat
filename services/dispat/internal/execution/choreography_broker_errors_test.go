// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	brokerErrorsRoot          = "complete-root"
	brokerErrorsEpoch         = "complete-event"
	brokerErrorsHead          = "ledger-head"
	brokerErrorsFirst         = "first"
	brokerErrorsWorker        = "worker"
	brokerErrorsBuild         = "build"
	brokerErrorsPack          = "pack"
	brokerErrorsCompile       = "compile"
	brokerErrorsCore          = "core"
	brokerErrorsTools         = "tools"
	brokerErrorsPackInputs    = "pack-inputs"
	brokerErrorsCompileInputs = "compile-inputs"
	brokerErrorsFirstAuth     = "0123456789abcdef0123456789abcdef"
	brokerErrorsWorkerAuth    = "11111111111111111111111111111111"
	brokerErrorsPlatform      = "linux/amd64"
	brokerErrorsClaimOID      = "claim-oid"
	brokerErrorsResultOID     = "result-oid"
	brokerErrorsDurableOID    = "durable-oid"
	brokerErrorsOtherOID      = "other-oid"
	brokerErrorsCancelOID     = "cancel-oid"
	brokerErrorsAssignment    = "assignment-oid"
	brokerErrorsDecisionOID   = "decision-oid"
	brokerErrorsBlockedOID    = "blocked-oid"
	brokerErrorsPreparedOID   = "prepared-oid"
	brokerErrorsFinalOID      = "build-final"
	brokerErrorsProposal      = "proposal"
	brokerErrorsResultDigest  = "result-digest"
	brokerErrorsPendingOID    = "pending-oid"
	brokerErrorsOutcomeBranch = "outcome-branch"
	brokerErrorsProvider      = "provider"
	brokerErrorsDependency    = "dependency"
	brokerErrorsOtherRun      = "other-run"
	brokerErrorsBadKey        = "!"
	brokerErrorsFailed        = "failed"
	brokerErrorsBadDigest     = "not-hex"
	brokerErrorsReservation   = "-reservation"
	brokerErrorsBudget        = 4
	brokerErrorsNodeCapacity  = 2
	brokerErrorsWeight        = 1
	brokerErrorsHeavyWeight   = 5
	brokerErrorsFirstAttempt  = 1
	brokerErrorsPayloadHex    = 64
	brokerErrorsOddDuration   = 1500 * time.Millisecond
	brokerErrorsLate          = "late"
	brokerErrorsEndpoint      = "https://late.example:8443"
	brokerErrorsBootstrap     = "bootstrap-oid"
	brokerErrorsAlgorithm     = "v1"
	brokerErrorsRequest       = "join-request"
	brokerErrorsOS            = "linux"
	brokerErrorsArch          = "amd64"
	brokerErrorsMissingTask   = "missing"
	brokerErrorsJoinSeedByte  = 7
)

var (
	brokerErrorsCause    = errors.New("broker test: injected failure")
	brokerErrorsStopErr  = errors.New("broker test: stop not written")
	brokerErrorsPickupID = strings.Repeat("c", choreographyPickupIDHexChars)
)

// brokerErrorsPolicy is the shared package outcome evaluator, failing the
// step a row names.
type brokerErrorsPolicy struct {
	validateErr error
	applyErr    error
	skipErr     error
	skip        bool
	blocker     string
}

func (p *brokerErrorsPolicy) ValidateOutcome(string, string) error { return p.validateErr }
func (p *brokerErrorsPolicy) ApplyOutcome(string, string) error    { return p.applyErr }
func (p *brokerErrorsPolicy) ShouldSkip(string) (bool, string, error) {
	return p.skip, p.blocker, p.skipErr
}

// brokerErrorsPersist answers the broker's persistence calls with what a row
// sets: an injected error, or a receipt built from the request.
type brokerErrorsPersist struct {
	ChoreographyPersistable
	binding       ChoreographyRunBinding
	lookupErr     error
	lookup        *ChoreographyReceipt
	lookupEcho    bool
	headErr       error
	claimErr      error
	claimOID      string
	claims        int
	refusalErr    error
	refusals      []string
	stopErr       error
	stops         int
	resultErr     error
	resultOID     string
	ackErr        error
	ackAccepted   bool
	ackPickup     string
	decisionErr   error
	decisionOID   string
	blockedErr    error
	cancelReceipt ChoreographyCancellationReceipt
	frames        int
	joinLookupErr error
	joinErr       error
	joinReceipt   ChoreographyJoinReceipt
	joins         int
}

func (p *brokerErrorsPersist) LookupJoinReceipt(context.Context, ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error) {
	return ChoreographyJoinReceipt{}, false, p.joinLookupErr
}

func (p *brokerErrorsPersist) PersistJoin(context.Context, ChoreographyJoinProposal) (ChoreographyJoinReceipt, error) {
	p.joins++
	return p.joinReceipt, p.joinErr
}

func (p *brokerErrorsPersist) LookupReceipt(_ context.Context, q ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	if p.lookupErr != nil {
		return ChoreographyReceipt{}, false, p.lookupErr
	}
	if p.lookupEcho {
		return ChoreographyReceipt{ChoreographyRunBinding: q.ChoreographyRunBinding, Kind: q.Kind, Task: q.Task,
			Attempt: q.Attempt, Node: q.Node, Branch: q.Branch, ProposalID: q.ProposalID,
			ProposalDigest: q.ProposalDigest, OID: brokerErrorsDurableOID, Accepted: true}, true, nil
	}
	if p.lookup != nil {
		return *p.lookup, true, nil
	}
	return ChoreographyReceipt{}, false, nil
}

func (p *brokerErrorsPersist) LedgerHead(context.Context) (ChoreographyEventCursor, error) {
	return ChoreographyEventCursor{OID: brokerErrorsHead, Sequence: 1}, p.headErr
}

func (p *brokerErrorsPersist) StopClaims(context.Context) (ChoreographyEventCursor, error) {
	p.stops++
	return ChoreographyEventCursor{}, p.stopErr
}

func (p *brokerErrorsPersist) PersistClaim(_ context.Context, proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
	p.claims++
	if p.claimErr != nil {
		return ChoreographyReceipt{}, p.claimErr
	}
	digest, err := ChoreographyProposalDigest(proposal)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	return ChoreographyReceipt{ChoreographyRunBinding: p.binding, Kind: choreographyClaimKind,
		Task: proposal.Task, Attempt: proposal.Attempt, Node: proposal.Node, Branch: proposal.Branch,
		ProposalID: proposal.ProposalID, ProposalDigest: digest, OID: p.claimOID, Accepted: true}, nil
}

func (p *brokerErrorsPersist) PersistRefusal(_ context.Context, proposal ChoreographyClaimProposal, reason string) (ChoreographyReceipt, error) {
	if p.refusalErr != nil {
		return ChoreographyReceipt{}, p.refusalErr
	}
	p.refusals = append(p.refusals, reason)
	return ChoreographyReceipt{ChoreographyRunBinding: p.binding, Kind: choreographyClaimKind, Task: proposal.Task,
		OID: proposal.ExpectedOID, Refused: true, RefusalReason: reason}, nil
}

func (p *brokerErrorsPersist) PersistResult(_ context.Context, proposal ChoreographyResultProposal, _ *os.File) (ChoreographyReceipt, error) {
	if p.resultErr != nil {
		return ChoreographyReceipt{}, p.resultErr
	}
	digest, err := ChoreographyProposalDigest(proposal)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	return ChoreographyReceipt{ChoreographyRunBinding: p.binding, Kind: choreographyResultKind, Task: proposal.Task,
		Attempt: proposal.Attempt, Node: proposal.Node, Branch: proposal.Branch, ProposalID: proposal.ProposalID,
		ProposalDigest: digest, OID: p.resultOID, Accepted: true}, nil
}

func (p *brokerErrorsPersist) PersistAck(_ context.Context, proposal ChoreographyAckProposal) (ChoreographyReceipt, error) {
	if p.ackErr != nil {
		return ChoreographyReceipt{}, p.ackErr
	}
	digest, err := ChoreographyProposalDigest(proposal)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	return ChoreographyReceipt{ChoreographyRunBinding: p.binding, Kind: MessageAck, Task: proposal.Task,
		Attempt: proposal.Attempt, Node: proposal.Node, Branch: proposal.Branch, ProposalID: proposal.ProposalID,
		ProposalDigest: digest, OID: brokerErrorsDurableOID, Accepted: p.ackAccepted, PickupID: p.ackPickup}, nil
}

func (p *brokerErrorsPersist) PersistDecision(context.Context, ChoreographyDecision) (string, error) {
	return p.decisionOID, p.decisionErr
}

func (p *brokerErrorsPersist) PersistBlocked(context.Context, ChoreographyBlockedOutcome) (string, error) {
	return brokerErrorsBlockedOID, p.blockedErr
}

func (p *brokerErrorsPersist) PersistCancel(context.Context, ChoreographyCancellation) (ChoreographyCancellationReceipt, error) {
	return p.cancelReceipt, nil
}

func (p *brokerErrorsPersist) PersistFrameReady(context.Context, ChoreographyFrameReadyRequest) error {
	p.frames++
	return nil
}

type brokerErrorsFixture struct {
	broker     *FirstNodeBroker
	persist    *brokerErrorsPersist
	policy     *brokerErrorsPolicy
	resolved   ChoreographyTaskBindings
	resolveErr error
	fatal      []error
}

func brokerErrorsBinding() ChoreographyRunBinding {
	return ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
}

func brokerErrorsSpec(t *testing.T, task, pkg, inputs string, template bool) (ChoreographyTaskSpec, []ChoreographyCompiledTemplate) {
	t.Helper()
	binding := brokerErrorsBinding()
	spec := ChoreographyTaskSpec{Task: task, Package: pkg, Kind: string(KindBuild),
		Branch: FormatChoreographyTaskBranch(binding.Run, task), ReservationOID: task + brokerErrorsReservation,
		InputsDigest: inputs, Budget: ChoreographyBudgetBuild, Weight: brokerErrorsWeight, Placement: PlacementWorker,
		EligibleNodes: []string{brokerErrorsFirst, brokerErrorsWorker}}
	if !template {
		return spec, nil
	}
	compiled := ChoreographyCompiledTemplate{Task: task, Kind: KindBuild, Weight: brokerErrorsWeight}
	digest, err := DigestChoreographyCompiledTemplate(compiled)
	require.NoError(t, err)
	spec.TemplateDigest = digest
	return spec, []ChoreographyCompiledTemplate{compiled}
}

func brokerErrorsBuildDigest(t *testing.T) string {
	t.Helper()
	digest, err := ChoreographyReadyInputsDigest(brokerErrorsBinding(), brokerErrorsBuild, nil)
	require.NoError(t, err)
	return digest
}

func brokerErrorsOptions(t *testing.T, persist ChoreographyPersistable, policy ChoreographyOutcomePolicyx) FirstNodeBrokerOptions {
	t.Helper()
	build, _ := brokerErrorsSpec(t, brokerErrorsBuild, brokerErrorsCore, brokerErrorsBuildDigest(t), false)
	pack, packTemplates := brokerErrorsSpec(t, brokerErrorsPack, brokerErrorsTools, brokerErrorsPackInputs, true)
	compile, compileTemplates := brokerErrorsSpec(t, brokerErrorsCompile, brokerErrorsCore, brokerErrorsCompileInputs, true)
	compile.Predecessors = []string{brokerErrorsBuild}
	return FirstNodeBrokerOptions{Binding: brokerErrorsBinding(), GraphRootOID: brokerErrorsRoot,
		InitialMembershipEpochOID: brokerErrorsEpoch, FirstNode: brokerErrorsFirst,
		Tasks:     []ChoreographyTaskSpec{build, pack, compile},
		Templates: append(packTemplates, compileTemplates...),
		Members: []ChoreographyRuntimeNode{
			{Name: brokerErrorsFirst, First: true, Capacity: brokerErrorsNodeCapacity, Platform: brokerErrorsPlatform, AuthorityID: brokerErrorsFirstAuth},
			{Name: brokerErrorsWorker, Capacity: brokerErrorsNodeCapacity, Platform: brokerErrorsPlatform, AuthorityID: brokerErrorsWorkerAuth}},
		NodeCapacity:  map[string]int{brokerErrorsFirst: brokerErrorsNodeCapacity, brokerErrorsWorker: brokerErrorsNodeCapacity},
		Budgets:       map[string]int{ChoreographyBudgetBuild: brokerErrorsBudget},
		OutcomePolicy: policy, Persist: persist}
}

func brokerErrorsNew(t *testing.T) *brokerErrorsFixture {
	t.Helper()
	fx := &brokerErrorsFixture{persist: &brokerErrorsPersist{binding: brokerErrorsBinding(), claimOID: brokerErrorsClaimOID,
		resultOID: brokerErrorsResultOID, decisionOID: brokerErrorsDecisionOID, ackAccepted: true},
		policy: &brokerErrorsPolicy{}}
	opts := brokerErrorsOptions(t, fx.persist, fx.policy)
	opts.ResolveBindings = func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		return fx.resolved, fx.resolveErr
	}
	opts.OnFatalBinding = func(err error) { fx.fatal = append(fx.fatal, err) }
	broker, err := NewFirstNodeBroker(opts)
	require.NoError(t, err)
	broker.executionStarted = true
	fx.broker = broker
	return fx
}

func (fx *brokerErrorsFixture) task(name string) *indexedChoreographyTask {
	return fx.broker.tasks[name]
}

func (fx *brokerErrorsFixture) claimed(name string) *indexedChoreographyTask {
	task := fx.task(name)
	task.claim, task.owner, task.tip = brokerErrorsClaimOID, brokerErrorsWorker, brokerErrorsClaimOID
	fx.broker.used[ChoreographyBudgetBuild] = brokerErrorsWeight
	fx.broker.nodeUsed[brokerErrorsWorker] = brokerErrorsWeight
	return task
}

func brokerErrorsSealClaim(t *testing.T, p *ChoreographyClaimProposal) {
	t.Helper()
	p.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: p.Run, Task: p.Task, Attempt: p.Attempt, PickupID: p.PickupID})
	if p.TemplateDigest == "" {
		return
	}
	digest, err := DigestChoreographyTaskBindings(p.Bindings)
	require.NoError(t, err)
	p.BindingsDigest = digest
}

func (fx *brokerErrorsFixture) claim(t *testing.T, name string) ChoreographyClaimProposal {
	t.Helper()
	spec := fx.task(name).spec
	p := ChoreographyClaimProposal{ChoreographyRunBinding: brokerErrorsBinding(), Task: name, Attempt: brokerErrorsFirstAttempt,
		Node: brokerErrorsWorker, Branch: spec.Branch, ExpectedOID: spec.ReservationOID, ExpectedLedgerOID: brokerErrorsHead,
		GraphRootOID: brokerErrorsRoot, MembershipEpochOID: brokerErrorsEpoch, CapacityAuthorityID: brokerErrorsWorkerAuth,
		LeaseWeight: brokerErrorsWeight, InputsDigest: spec.InputsDigest, TemplateDigest: spec.TemplateDigest,
		ProposalID: brokerErrorsProposal}
	if spec.TemplateDigest != "" {
		p.PickupID = brokerErrorsPickupID
	}
	brokerErrorsSealClaim(t, &p)
	return p
}

type brokerErrorsClaimRow struct {
	name    string
	task    string
	setup   func(*brokerErrorsFixture)
	edit    func(*testing.T, *ChoreographyClaimProposal)
	want    string
	causes  []error
	refusal string
	// contains is a cause the error names only in its text.
	contains string
	// writes says the claim reached persistence before it was refused.
	writes bool
	check  func(*testing.T, *brokerErrorsFixture)
}

func brokerErrorsResealed(edit func(*ChoreographyClaimProposal)) func(*testing.T, *ChoreographyClaimProposal) {
	return func(t *testing.T, p *ChoreographyClaimProposal) {
		edit(p)
		brokerErrorsSealClaim(t, p)
	}
}

func brokerErrorsCompileReady(fx *brokerErrorsFixture) { fx.task(brokerErrorsCompile).remaining = 0 }

func brokerErrorsClaimRows() []brokerErrorsClaimRow {
	preds := func(oids ...string) func(*testing.T, *ChoreographyClaimProposal) {
		return brokerErrorsResealed(func(p *ChoreographyClaimProposal) { p.Bindings.PredecessorResultOIDs = oids })
	}
	return []brokerErrorsClaimRow{
		{name: "incomplete proposal", task: brokerErrorsBuild,
			edit: func(_ *testing.T, p *ChoreographyClaimProposal) { p.Node = "" }, want: choreographyProtocolClaimIncompleteError},
		{name: "late join key unreadable", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) {
				fx.broker.joinPolicy.Authorized = []ChoreographyAuthorizedNode{{Name: brokerErrorsWorker, LateJoin: true, IdentityPublicKey: brokerErrorsBadKey}}
			}, want: choreographyProtocolClaimKeyEncodingError},
		{name: "durable receipt of another proposal", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.persist.lookup = &ChoreographyReceipt{Kind: MessageAck} },
			want:  choreographyBrokerDurableClaimReceiptHasAnotherExactProposalIdentityError},
		{name: "compiled task without a pickup", task: brokerErrorsPack,
			edit: brokerErrorsResealed(func(p *ChoreographyClaimProposal) { p.PickupID = "" }),
			want: choreographyBrokerCompiledPickupIdentityRequiredError},
		{name: "claim before execution start", task: brokerErrorsBuild,
			setup:   func(fx *brokerErrorsFixture) { fx.broker.executionStarted = false },
			refusal: ChoreographyRefusalNotReady},
		{name: "input resolution fails", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) {
				fx.task(brokerErrorsBuild).inputsDigest = ""
				fx.broker.resolveInputs = func(context.Context, string) (string, error) { return "", brokerErrorsCause }
			}, causes: []error{brokerErrorsCause}},
		{name: "resolved inputs differ", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) {
				fx.task(brokerErrorsBuild).inputsDigest = ""
				fx.broker.resolveInputs = func(context.Context, string) (string, error) { return brokerErrorsOtherOID, nil }
			}, want: choreographyBrokerResolvedInputsDifferFromSignedPredecessorFinalityError},
		{name: "terminal task", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.task(brokerErrorsBuild).terminal = true }, refusal: ChoreographyRefusalTerminal},
		{name: "skip policy fails", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.policy.skipErr = brokerErrorsCause }, causes: []error{brokerErrorsCause}},
		{name: "skipped package", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.policy.skip = true }, refusal: ChoreographyRefusalNotReady},
		{name: "pickup already claimed", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) {
				fx.task(brokerErrorsBuild).pickups = map[string]*indexedChoreographyPickup{brokerErrorsPickupID: {id: brokerErrorsPickupID}}
			},
			edit: brokerErrorsResealed(func(p *ChoreographyClaimProposal) { p.PickupID = brokerErrorsPickupID }),
			want: choreographyBrokerDurableClaimReceiptHasAnotherExactProposalIdentityError},
		{name: "ledger head unreadable", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.persist.headErr = brokerErrorsCause }, causes: []error{brokerErrorsCause}},
		{name: "bindings digest differs", task: brokerErrorsPack,
			edit: func(_ *testing.T, p *ChoreographyClaimProposal) { p.BindingsDigest = brokerErrorsOtherOID },
			want: choreographyBrokerClaimSExactInputIdentityDigestDiffersError},
		{name: "predecessor identities omitted", task: brokerErrorsCompile, setup: brokerErrorsCompileReady,
			want: choreographyBrokerClaimOmitsSignedPredecessorIdentitiesError},
		{name: "predecessor not final", task: brokerErrorsCompile, setup: brokerErrorsCompileReady,
			edit: preds(brokerErrorsOtherOID),
			want: fmt.Sprintf(choreographyBrokerClaimPredecessorNamedIsNotLogicallyFinalErrorFormat, brokerErrorsBuild)},
		{name: "predecessor names another result", task: brokerErrorsCompile,
			setup: func(fx *brokerErrorsFixture) {
				brokerErrorsCompileReady(fx)
				build := fx.task(brokerErrorsBuild)
				build.terminal, build.tip = true, brokerErrorsFinalOID
			},
			edit: preds(brokerErrorsOtherOID),
			want: fmt.Sprintf(choreographyBrokerClaimPredecessorNamedNamesAnotherSignedResultErrorFormat, brokerErrorsBuild)},
		{name: "binding resolution fails and stop fails", task: brokerErrorsPack,
			setup: func(fx *brokerErrorsFixture) {
				fx.resolveErr, fx.persist.stopErr = brokerErrorsCause, brokerErrorsStopErr
			}, causes: []error{ErrChoreographyBindingFatal, brokerErrorsStopErr}, contains: brokerErrorsCause.Error(),
			check: func(t *testing.T, fx *brokerErrorsFixture) {
				require.False(t, fx.broker.stopping, "an unwritten stop does not stop the run in memory")
				require.Empty(t, fx.fatal)
			}},
		{name: "binding resolution fails and refusal fails", task: brokerErrorsPack,
			setup: func(fx *brokerErrorsFixture) {
				fx.resolveErr, fx.persist.refusalErr = brokerErrorsCause, brokerErrorsStopErr
			}, causes: []error{ErrChoreographyBindingFatal, brokerErrorsStopErr}, contains: brokerErrorsCause.Error(),
			check: func(t *testing.T, fx *brokerErrorsFixture) {
				require.True(t, fx.broker.stopping)
				require.Len(t, fx.fatal, 1)
				require.ErrorIs(t, fx.fatal[0], ErrChoreographyBindingFatal)
				require.ErrorContains(t, fx.fatal[0], brokerErrorsCause.Error())
			}},
		{name: "prepared input not ready", task: brokerErrorsPack,
			setup:   func(fx *brokerErrorsFixture) { fx.task(brokerErrorsPack).spec.NeedsPreparedInput = true },
			refusal: ChoreographyRefusalNotReady},
		{name: "prepared input differs from the frame", task: brokerErrorsPack,
			setup: func(fx *brokerErrorsFixture) {
				task := fx.task(brokerErrorsPack)
				task.spec.NeedsPreparedInput, task.frameReady, task.preparedInputOID = true, true, brokerErrorsPreparedOID
			}, want: choreographyPreparedIdentityMismatchError},
		{name: "resolved prepared input differs", task: brokerErrorsPack,
			setup: func(fx *brokerErrorsFixture) {
				task := fx.task(brokerErrorsPack)
				task.frameReady, task.preparedInputOID = true, brokerErrorsPreparedOID
			},
			edit: brokerErrorsResealed(func(p *ChoreographyClaimProposal) { p.Bindings.PreparedInputOID = brokerErrorsPreparedOID }),
			want: fmt.Sprintf(choreographyResolvedPreparedMismatchFormat, brokerErrorsPack, brokerErrorsPreparedOID, "")},
		{name: "resolved predecessors differ", task: brokerErrorsPack,
			setup: func(fx *brokerErrorsFixture) { fx.resolved.PredecessorResultOIDs = []string{brokerErrorsOtherOID} },
			want:  fmt.Sprintf(choreographyResolvedPredecessorMismatchFormat, brokerErrorsPack, []string(nil), []string{brokerErrorsOtherOID})},
		{name: "claim binding moved", task: brokerErrorsBuild,
			setup:   func(fx *brokerErrorsFixture) { fx.persist.claimErr = errChoreographyClaimBindingMoved },
			refusal: ChoreographyRefusalStale, writes: true},
		{name: "atomic refusal and stop fails", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) {
				fx.persist.claimErr, fx.persist.stopErr = errChoreographyAtomicRefused, brokerErrorsStopErr
			}, causes: []error{errChoreographyAtomicRefused, brokerErrorsStopErr}, writes: true,
			check: func(t *testing.T, fx *brokerErrorsFixture) {
				require.ErrorIs(t, fx.broker.fault, brokerErrorsStopErr, "later admissions stop on the latched fault")
				require.Len(t, fx.fatal, 1)
			}},
		{name: "persisted claim has no commit", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.persist.claimOID = "" },
			want:  choreographyBrokerPersistenceReturnedAMismatchedClaimError, writes: true,
			check: func(t *testing.T, fx *brokerErrorsFixture) { require.Empty(t, fx.task(brokerErrorsBuild).claim) }},
	}
}

func TestBrokerErrorsClaimRefusedAtEachStep(t *testing.T) {
	for _, row := range brokerErrorsClaimRows() {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			if row.setup != nil {
				row.setup(fx)
			}
			p := fx.claim(t, row.task)
			if row.edit != nil {
				row.edit(t, &p)
			}
			receipt, err := fx.broker.AcceptClaim(t.Context(), p)
			switch {
			case row.refusal != "":
				require.NoError(t, err)
				require.True(t, receipt.Refused)
				require.Equal(t, row.refusal, receipt.RefusalReason)
				require.Equal(t, []string{row.refusal}, fx.persist.refusals)
			case len(row.causes) > 0:
				for _, cause := range row.causes {
					require.ErrorIs(t, err, cause)
				}
				require.ErrorContains(t, err, row.contains)
				require.Equal(t, ChoreographyReceipt{}, receipt)
			default:
				require.EqualError(t, err, row.want)
				require.Equal(t, ChoreographyReceipt{}, receipt)
			}
			if !row.writes {
				require.Zero(t, fx.persist.claims, "a refused proposal writes no claim")
			}
			require.Zero(t, fx.broker.used[ChoreographyBudgetBuild], "a refused proposal charges no capacity")
			if row.check != nil {
				row.check(t, fx)
			}
		})
	}
}

func brokerErrorsPayload(t *testing.T) *os.File {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "payload"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func (fx *brokerErrorsFixture) result(t *testing.T, name string) ChoreographyResultProposal {
	t.Helper()
	spec := fx.task(name).spec
	return ChoreographyResultProposal{ChoreographyRunBinding: brokerErrorsBinding(), Task: name, Attempt: brokerErrorsFirstAttempt,
		Node: brokerErrorsWorker, Branch: spec.Branch, ClaimOID: brokerErrorsClaimOID, InputsDigest: spec.InputsDigest,
		ProposalID: brokerErrorsProposal, ResultDigest: brokerErrorsResultDigest,
		PayloadSHA256: strings.Repeat("0", brokerErrorsPayloadHex)}
}

func brokerErrorsWithPickup(t *testing.T, p *ChoreographyResultProposal) {
	t.Helper()
	pending, err := FormatChoreographyPendingBranch(ChoreographyPickupIdentity{Run: p.Run, Task: p.Task, Node: p.Node, PickupID: brokerErrorsPickupID})
	require.NoError(t, err)
	p.PickupID, p.PendingBranch, p.PendingOID, p.OutcomeBranch = brokerErrorsPickupID, pending, brokerErrorsPendingOID, brokerErrorsOutcomeBranch
}

func (fx *brokerErrorsFixture) pickup(name, resultOID string) *indexedChoreographyPickup {
	pickup := &indexedChoreographyPickup{id: brokerErrorsPickupID, attempt: brokerErrorsFirstAttempt, node: brokerErrorsWorker,
		claimOID: brokerErrorsClaimOID, resultReceiptOID: resultOID}
	fx.task(name).pickups = map[string]*indexedChoreographyPickup{brokerErrorsPickupID: pickup}
	return pickup
}

func TestBrokerErrorsResultRefusedOrReconciled(t *testing.T) {
	rows := []struct {
		name   string
		task   string
		pickup bool
		setup  func(*brokerErrorsFixture)
		edit   func(*ChoreographyResultProposal)
		want   string
		cause  error
		check  func(*testing.T, *brokerErrorsFixture, ChoreographyReceipt)
	}{
		{name: "result of another run", task: brokerErrorsBuild,
			edit: func(p *ChoreographyResultProposal) { p.Run = brokerErrorsOtherRun },
			want: choreographyBrokerResultBelongsToAnotherPinnedRunError},
		{name: "receipt lookup fails", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.persist.lookupErr = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "proposal id reused", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.persist.lookup = &ChoreographyReceipt{Kind: choreographyClaimKind} },
			want:  choreographyBrokerProposalIdReusedForAnotherResultError},
		{name: "durable result restores the claimed task", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.claimed(brokerErrorsBuild); fx.persist.lookupEcho = true },
			check: func(t *testing.T, fx *brokerErrorsFixture, receipt ChoreographyReceipt) {
				require.Equal(t, brokerErrorsDurableOID, receipt.OID)
				task := fx.task(brokerErrorsBuild)
				require.Equal(t, brokerErrorsDurableOID, task.result)
				require.Equal(t, brokerErrorsDurableOID, task.tip)
				require.Equal(t, brokerErrorsResultDigest, task.resultOutputOID)
			}},
		{name: "durable result disagrees with the run state", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) {
				fx.claimed(brokerErrorsBuild).result = brokerErrorsOtherOID
				fx.persist.lookupEcho = true
			}, want: choreographyBrokerPersistedResultRequiresRunStateReconciliationError},
		{name: "durable pickup result without the pickup", task: brokerErrorsBuild, pickup: true,
			setup: func(fx *brokerErrorsFixture) { fx.persist.lookupEcho = true },
			want:  choreographyBrokerPersistedResultRequiresRunStateReconciliationError},
		{name: "durable pickup result restores the pickup", task: brokerErrorsBuild, pickup: true,
			setup: func(fx *brokerErrorsFixture) {
				fx.claimed(brokerErrorsBuild)
				fx.pickup(brokerErrorsBuild, "")
				fx.persist.lookupEcho = true
			},
			check: func(t *testing.T, fx *brokerErrorsFixture, receipt ChoreographyReceipt) {
				require.Equal(t, brokerErrorsDurableOID, receipt.OID)
				require.Equal(t, brokerErrorsDurableOID, fx.task(brokerErrorsBuild).pickups[brokerErrorsPickupID].resultReceiptOID)
				require.Equal(t, brokerErrorsDurableOID, fx.task(brokerErrorsBuild).result)
			}},
		{name: "durable pickup result differs", task: brokerErrorsBuild, pickup: true,
			setup: func(fx *brokerErrorsFixture) {
				fx.pickup(brokerErrorsBuild, brokerErrorsOtherOID)
				fx.persist.lookupEcho = true
			}, want: choreographyBrokerPersistedResultRequiresRunStateReconciliationError},
		{name: "compiled result without a pickup", task: brokerErrorsPack,
			want: choreographyBrokerCompiledPickupIdentityRequiredError},
		{name: "result without a claim", task: brokerErrorsBuild,
			want: choreographyBrokerResultDoesNotAnswerTheActiveClaimError},
		{name: "result store fails", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.claimed(brokerErrorsBuild); fx.persist.resultErr = brokerErrorsCause },
			cause: brokerErrorsCause,
			check: func(t *testing.T, fx *brokerErrorsFixture, _ ChoreographyReceipt) {
				require.Empty(t, fx.task(brokerErrorsBuild).result)
			}},
		{name: "persisted result has no commit", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.claimed(brokerErrorsBuild); fx.persist.resultOID = "" },
			want:  choreographyBrokerPersistenceReturnedAMismatchedResultError,
			check: func(t *testing.T, fx *brokerErrorsFixture, _ ChoreographyReceipt) {
				require.Empty(t, fx.task(brokerErrorsBuild).result)
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			if row.setup != nil {
				row.setup(fx)
			}
			p := fx.result(t, row.task)
			if row.pickup {
				brokerErrorsWithPickup(t, &p)
			}
			if row.edit != nil {
				row.edit(&p)
			}
			receipt, err := fx.broker.AcceptResult(t.Context(), p, brokerErrorsPayload(t))
			switch {
			case row.cause != nil:
				require.ErrorIs(t, err, row.cause)
			case row.want != "":
				require.EqualError(t, err, row.want)
			default:
				require.NoError(t, err)
			}
			if row.check != nil {
				row.check(t, fx, receipt)
			}
		})
	}
}

func TestBrokerErrorsAckRefusedAtEachStep(t *testing.T) {
	contactLost := func(fx *brokerErrorsFixture, resultOID string) {
		pickup := fx.pickup(brokerErrorsBuild, resultOID)
		pickup.cancelOID, pickup.contactLost = brokerErrorsCancelOID, true
	}
	cancelled := func(fx *brokerErrorsFixture) {
		fx.claimed(brokerErrorsBuild).cancel = brokerErrorsCancelOID
	}
	rows := []struct {
		name  string
		setup func(*brokerErrorsFixture)
		edit  func(*ChoreographyAckProposal)
		want  string
		cause error
	}{
		{name: "incomplete ack", edit: func(p *ChoreographyAckProposal) { p.AssignmentOID = "" },
			want: choreographyBrokerInvalidCancellationAcknowledgementError},
		{name: "receipt lookup fails", setup: func(fx *brokerErrorsFixture) { fx.persist.lookupErr = brokerErrorsCause },
			cause: brokerErrorsCause},
		{name: "ack identity reused", setup: func(fx *brokerErrorsFixture) { fx.persist.lookup = &ChoreographyReceipt{Kind: choreographyClaimKind} },
			want: choreographyBrokerReusedAcknowledgementIdentityError},
		{name: "lost pickup already answered", setup: func(fx *brokerErrorsFixture) { contactLost(fx, brokerErrorsResultOID) },
			want: choreographyBrokerAcknowledgementHasNoActiveAttemptError},
		{name: "lost pickup ack not written", setup: func(fx *brokerErrorsFixture) {
			contactLost(fx, "")
			fx.persist.ackErr = brokerErrorsCause
		}, cause: brokerErrorsCause},
		{name: "lost pickup ack differs", setup: func(fx *brokerErrorsFixture) {
			contactLost(fx, "")
			fx.persist.ackAccepted = false
		}, want: choreographyBrokerPersistedAcknowledgementDiffersError},
		{name: "ack not written", setup: func(fx *brokerErrorsFixture) {
			cancelled(fx)
			fx.persist.ackErr = brokerErrorsCause
		}, cause: brokerErrorsCause},
		{name: "ack names an unknown pickup", setup: func(fx *brokerErrorsFixture) {
			cancelled(fx)
			fx.persist.ackPickup = brokerErrorsPickupID
		}, want: choreographyBrokerPersistedAcknowledgementDiffersError},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			if row.setup != nil {
				row.setup(fx)
			}
			p := ChoreographyAckProposal{ChoreographyRunBinding: brokerErrorsBinding(), Task: brokerErrorsBuild,
				Attempt: brokerErrorsFirstAttempt, Node: brokerErrorsWorker, Branch: fx.task(brokerErrorsBuild).spec.Branch,
				CancelOID: brokerErrorsCancelOID, AssignmentOID: brokerErrorsAssignment, ProposalID: brokerErrorsProposal}
			if row.edit != nil {
				row.edit(&p)
			}
			receipt, err := fx.broker.AcceptAck(t.Context(), p)
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.EqualError(t, err, row.want)
			}
			require.Equal(t, ChoreographyReceipt{}, receipt)
			task := fx.task(brokerErrorsBuild)
			require.NotEqual(t, brokerErrorsDurableOID, task.result, "a refused ack records no result")
			for _, pickup := range task.pickups {
				require.NotEqual(t, brokerErrorsDurableOID, pickup.resultReceiptOID)
			}
		})
	}
}

func TestBrokerErrorsDecisionStopsAtTheFailingStep(t *testing.T) {
	rows := []struct {
		name      string
		setup     func(*brokerErrorsFixture)
		outcome   string
		succeeded bool
		want      string
		cause     error
		check     func(*testing.T, *brokerErrorsFixture)
	}{
		{name: "outcome refused", outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture) { fx.policy.validateErr = brokerErrorsCause }, cause: brokerErrorsCause,
			check: func(t *testing.T, fx *brokerErrorsFixture) {
				require.Equal(t, brokerErrorsResultOID, fx.task(brokerErrorsBuild).result)
				require.Equal(t, brokerErrorsWeight, fx.broker.used[ChoreographyBudgetBuild])
			}},
		{name: "decision not written", outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture) { fx.persist.decisionErr = brokerErrorsCause }, cause: brokerErrorsCause,
			check: func(t *testing.T, fx *brokerErrorsFixture) {
				require.Equal(t, brokerErrorsWeight, fx.broker.used[ChoreographyBudgetBuild])
				require.False(t, fx.task(brokerErrorsBuild).terminal)
			}},
		{name: "decision without a commit", outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture) { fx.persist.decisionOID = "" },
			want:  choreographyBrokerPersistenceReturnedNoDecisionCommitError,
			check: func(t *testing.T, fx *brokerErrorsFixture) {
				require.Equal(t, brokerErrorsWeight, fx.broker.used[ChoreographyBudgetBuild])
			}},
		{name: "outcome not applied", outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture) { fx.policy.applyErr = brokerErrorsCause }, cause: brokerErrorsCause,
			check: func(t *testing.T, fx *brokerErrorsFixture) {
				require.True(t, fx.task(brokerErrorsBuild).terminal, "the written decision stays final")
				require.Empty(t, fx.broker.packageState[brokerErrorsCore])
			}},
		{name: "success waits for package settlement", succeeded: true,
			check: func(t *testing.T, fx *brokerErrorsFixture) {
				task := fx.task(brokerErrorsBuild)
				require.True(t, task.terminal)
				require.True(t, task.pendingPackageSettlement)
				require.Equal(t, brokerErrorsDecisionOID, task.tip)
				require.Zero(t, fx.broker.used[ChoreographyBudgetBuild])
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			fx.claimed(brokerErrorsBuild).result = brokerErrorsResultOID
			if row.setup != nil {
				row.setup(fx)
			}
			err := fx.broker.DecideAttempt(t.Context(), ChoreographyDecision{ChoreographyRunBinding: brokerErrorsBinding(),
				Task: brokerErrorsBuild, Branch: fx.task(brokerErrorsBuild).spec.Branch, Attempt: brokerErrorsFirstAttempt,
				ResultOID: brokerErrorsResultOID, PackageOutcome: row.outcome, Succeeded: row.succeeded})
			switch {
			case row.cause != nil:
				require.ErrorIs(t, err, row.cause)
			case row.want != "":
				require.EqualError(t, err, row.want)
			default:
				require.NoError(t, err)
			}
			row.check(t, fx)
		})
	}
}

func TestBrokerErrorsBlockedRefusedAtEachStep(t *testing.T) {
	badEvidence := &ChoreographyLocalFailureEvidence{Part: choreographyFailurePartInputs, ErrorSHA256: brokerErrorsBadDigest}
	rows := []struct {
		name    string
		setup   func(*brokerErrorsFixture)
		outcome ChoreographyBlockedOutcome
		want    string
		cause   error
		durable bool
	}{
		{name: "local failure without a failed package",
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsCore, LocalFailure: badEvidence},
			want:    choreographyBrokerLocalFailureHasNoInertDelegatedTaskError},
		{name: "local failure evidence invalid",
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsCore, PackageOutcome: brokerErrorsFailed, LocalFailure: badEvidence},
			want:    choreographyBrokerInvalidLocalFailureEvidenceError},
		{name: "prepared task names another cause",
			setup:   func(fx *brokerErrorsFixture) { fx.task(brokerErrorsBuild).spec.Kind = string(KindPrepare) },
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency},
			want:    choreographyBrokerPreparedTaskNamesAnotherFailureCauseError},
		{name: "settled package named by another",
			setup:   func(fx *brokerErrorsFixture) { fx.broker.packageState[brokerErrorsCore] = brokerErrorsFailed },
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency},
			want:    choreographyBrokerBlockedTaskNamesAnotherSettledPackageError},
		{name: "prepared provider named by another",
			setup:   func(fx *brokerErrorsFixture) { fx.task(brokerErrorsBuild).preparedBlockedBy = brokerErrorsProvider },
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency, PackageOutcome: brokerErrorsFailed},
			want:    choreographyBrokerBlockedTaskNamesAnotherPreparedProviderError},
		{name: "settled package with an outcome named by another",
			setup:   func(fx *brokerErrorsFixture) { fx.broker.packageState[brokerErrorsCore] = brokerErrorsFailed },
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency, PackageOutcome: brokerErrorsFailed},
			want:    choreographyBrokerBlockedTaskNamesAnotherSettledPackageError},
		{name: "no shared evaluator",
			setup:   func(fx *brokerErrorsFixture) { fx.broker.outcomePolicy = nil },
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency},
			want:    choreographyBrokerBlockedTaskHasNoSharedOutcomeEvaluatorError},
		{name: "skip policy fails",
			setup:   func(fx *brokerErrorsFixture) { fx.policy.skipErr = brokerErrorsCause },
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency}, cause: brokerErrorsCause},
		{name: "skip policy disagrees",
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency},
			want:    choreographyBrokerBlockedTaskDiffersFromSharedSkipPolicyError},
		{name: "outcome refused",
			setup: func(fx *brokerErrorsFixture) {
				fx.policy.skip, fx.policy.blocker, fx.policy.validateErr = true, brokerErrorsDependency, brokerErrorsCause
			},
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency, PackageOutcome: brokerErrorsFailed}, cause: brokerErrorsCause},
		{name: "outcome not applied",
			setup: func(fx *brokerErrorsFixture) {
				fx.policy.skip, fx.policy.blocker, fx.policy.applyErr = true, brokerErrorsDependency, brokerErrorsCause
			},
			outcome: ChoreographyBlockedOutcome{BlockedBy: brokerErrorsDependency, PackageOutcome: brokerErrorsFailed},
			cause:   brokerErrorsCause, durable: true},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			if row.setup != nil {
				row.setup(fx)
			}
			outcome := row.outcome
			outcome.ChoreographyRunBinding, outcome.Task, outcome.Package = brokerErrorsBinding(), brokerErrorsBuild, brokerErrorsCore
			err := fx.broker.AcceptBlocked(t.Context(), outcome)
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.EqualError(t, err, row.want)
			}
			task := fx.task(brokerErrorsBuild)
			require.Equal(t, row.durable, task.terminal, "only a written blocked event finishes the task")
			if !row.durable {
				require.Equal(t, task.spec.ReservationOID, task.tip)
			}
		})
	}
}

func TestBrokerErrorsCancelRefusedOrRepeated(t *testing.T) {
	rows := []struct {
		name   string
		setup  func(*brokerErrorsFixture)
		edit   func(*ChoreographyCancellation)
		want   string
		cause  error
		oid    string
		cancel string
	}{
		{name: "result already won", setup: func(fx *brokerErrorsFixture) { fx.task(brokerErrorsBuild).result = brokerErrorsResultOID },
			cause: ErrChoreographyResultWon},
		{name: "cancellation without an assignment", edit: func(c *ChoreographyCancellation) { c.AssignmentOID = "" },
			want: choreographyBrokerCancellationDoesNotNameAnActiveClaimError},
		{name: "cancellation already written", setup: func(fx *brokerErrorsFixture) { fx.task(brokerErrorsBuild).cancel = brokerErrorsCancelOID },
			oid: brokerErrorsCancelOID, cancel: brokerErrorsCancelOID},
		{name: "cancellation without a commit", want: choreographyBrokerCancellationHasNoDurableTaskRefError},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			fx.claimed(brokerErrorsBuild)
			if row.setup != nil {
				row.setup(fx)
			}
			c := ChoreographyCancellation{ChoreographyRunBinding: brokerErrorsBinding(), Task: brokerErrorsBuild,
				Branch: fx.task(brokerErrorsBuild).spec.Branch, Attempt: brokerErrorsFirstAttempt, Node: brokerErrorsWorker,
				AssignmentOID: brokerErrorsAssignment, ClaimOID: brokerErrorsClaimOID}
			if row.edit != nil {
				row.edit(&c)
			}
			oid, err := fx.broker.CancelClaim(t.Context(), c)
			switch {
			case row.cause != nil:
				require.ErrorIs(t, err, row.cause)
			case row.want != "":
				require.EqualError(t, err, row.want)
			default:
				require.NoError(t, err)
			}
			require.Equal(t, row.oid, oid)
			require.Equal(t, row.cancel, fx.task(brokerErrorsBuild).cancel)
		})
	}
}

func TestBrokerErrorsReadyFrameRefusedOrMarked(t *testing.T) {
	packDigest := func(t *testing.T) string {
		digest, err := ChoreographyReadyInputsDigest(brokerErrorsBinding(), brokerErrorsPack, nil)
		require.NoError(t, err)
		return digest
	}
	rows := []struct {
		name     string
		task     string
		setup    func(*brokerErrorsFixture)
		prepared string
		digest   func(*testing.T) string
		want     string
		marked   bool
	}{
		{name: "no input identity", task: brokerErrorsPack, digest: func(*testing.T) string { return "" },
			want: choreographyBrokerReadyFrameHasNoExactInputIdentityError},
		{name: "task without a template", task: brokerErrorsBuild, digest: packDigest,
			want: fmt.Sprintf(choreographyBrokerTaskNamedCannotPublishAReadyFrameErrorFormat, brokerErrorsBuild)},
		{name: "predecessor not final", task: brokerErrorsCompile, setup: brokerErrorsCompileReady, digest: packDigest,
			want: choreographyBrokerInputPredecessorIsNotFinalError},
		{name: "inputs differ", task: brokerErrorsPack, digest: func(*testing.T) string { return brokerErrorsOtherOID },
			want: choreographyBrokerReadyFrameDiffersFromSignedPredecessorInputsError},
		{name: "frame already ready with another input", task: brokerErrorsPack, prepared: brokerErrorsOtherOID,
			setup: func(fx *brokerErrorsFixture) {
				task := fx.task(brokerErrorsPack)
				task.frameReady, task.preparedInputOID = true, brokerErrorsPreparedOID
			}, digest: packDigest, want: choreographyPreparedIdentityMismatchError},
		{name: "prepared input missing", task: brokerErrorsPack,
			setup:  func(fx *brokerErrorsFixture) { fx.task(brokerErrorsPack).spec.NeedsPreparedInput = true },
			digest: packDigest, want: choreographyPreparedIdentityMismatchError},
		{name: "frame marked ready", task: brokerErrorsPack, prepared: brokerErrorsPreparedOID, digest: packDigest, marked: true},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			if row.setup != nil {
				row.setup(fx)
			}
			err := fx.broker.MarkFrameReady(t.Context(), row.task, row.prepared, row.digest(t))
			if row.marked {
				require.NoError(t, err)
				require.Equal(t, 1, fx.persist.frames)
				require.True(t, fx.task(row.task).frameReady)
				require.Equal(t, row.prepared, fx.task(row.task).preparedInputOID)
				return
			}
			require.EqualError(t, err, row.want)
			require.Zero(t, fx.persist.frames, "a refused frame writes nothing")
		})
	}
}

func TestBrokerErrorsConstructionRefusesInvalidOptions(t *testing.T) {
	duplicate := func(opts *FirstNodeBrokerOptions) { opts.Tasks = append(opts.Tasks, opts.Tasks[0]) }
	rows := []struct {
		name  string
		edit  func(*FirstNodeBrokerOptions)
		want  string
		cause error
	}{
		{name: "cancel response not whole seconds", edit: func(o *FirstNodeBrokerOptions) { o.CancelResponseDuration = brokerErrorsOddDuration },
			want: choreographyBrokerIncompleteFirstNodeBrokerConfigurationError},
		{name: "no persistence", edit: func(o *FirstNodeBrokerOptions) { o.Persist = nil },
			want: choreographyBrokerIncompleteFirstNodeBrokerConfigurationError},
		{name: "unnamed budget", edit: func(o *FirstNodeBrokerOptions) { o.Budgets[""] = brokerErrorsBudget },
			want: choreographyBrokerInvalidStageBudgetError},
		{name: "node without capacity", edit: func(o *FirstNodeBrokerOptions) { o.NodeCapacity[brokerErrorsOtherOID] = 0 },
			want: choreographyBrokerInvalidNodeCapacityError},
		{name: "member capacity differs", edit: func(o *FirstNodeBrokerOptions) { o.Members[1].Capacity = brokerErrorsWeight },
			want: fmt.Sprintf(choreographyBrokerAdmittedNodeNamedHasInconsistentSignedCapacityErrorFormat, brokerErrorsWorker)},
		{name: "duplicate template", edit: func(o *FirstNodeBrokerOptions) { o.Templates = append(o.Templates, o.Templates[0]) },
			want: fmt.Sprintf(choreographyBrokerDuplicateCompiledTemplateNamedErrorFormat, brokerErrorsPack)},
		{name: "package task without an evaluator", edit: func(o *FirstNodeBrokerOptions) { o.OutcomePolicy = nil },
			want: fmt.Sprintf(choreographyBrokerPackageTaskNamedHasNoSharedOutcomePolicyErrorFormat, brokerErrorsBuild)},
		{name: "task outside the reservation namespace", edit: func(o *FirstNodeBrokerOptions) { o.Tasks[0].Branch = brokerErrorsOtherOID },
			want: fmt.Sprintf(choreographyBrokerInvalidIndexedTaskNamedErrorFormat, brokerErrorsBuild)},
		{name: "duplicate task", edit: duplicate,
			want: fmt.Sprintf(choreographyBrokerDuplicateIndexedTaskNamedErrorFormat, brokerErrorsBuild)},
		{name: "task heavier than its node", edit: func(o *FirstNodeBrokerOptions) { o.Tasks[0].Weight = brokerErrorsHeavyWeight },
			want: fmt.Sprintf(choreographyBrokerTaskNamedCannotFitNodeNamedErrorFormat, brokerErrorsBuild, brokerErrorsFirst)},
		{name: "unknown predecessor", edit: func(o *FirstNodeBrokerOptions) { o.Tasks[1].Predecessors = []string{brokerErrorsOtherOID} },
			want: fmt.Sprintf(choreographyBrokerInvalidPredecessorNamedOfNamedErrorFormat, brokerErrorsOtherOID, brokerErrorsPack)},
		{name: "cyclic graph", edit: func(o *FirstNodeBrokerOptions) { o.Tasks[0].Predecessors = []string{brokerErrorsCompile} },
			want: choreographyBrokerIndexedTaskGraphHasACycleError},
		{name: "virtual task whose skip policy fails", edit: func(o *FirstNodeBrokerOptions) {
			o.OutcomePolicy = &brokerErrorsPolicy{skipErr: brokerErrorsCause}
			o.Tasks = append(o.Tasks, ChoreographyTaskSpec{Task: brokerErrorsOtherOID, Package: brokerErrorsTools,
				Kind: string(KindBuild), Virtual: true})
		}, cause: brokerErrorsCause},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			opts := brokerErrorsOptions(t, &brokerErrorsPersist{}, &brokerErrorsPolicy{})
			row.edit(&opts)
			broker, err := NewFirstNodeBroker(opts)
			require.Nil(t, broker)
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
				return
			}
			require.EqualError(t, err, row.want)
		})
	}
}

func TestBrokerErrorsAccessorsRefuseUnknownState(t *testing.T) {
	var absent *FirstNodeBroker
	_, _, err := absent.ExpectedInputIdentity(brokerErrorsBuild)
	require.EqualError(t, err, choreographyBrokerTaskInputIdentityHasNoBrokerError)
	require.False(t, absent.IsEligibleNodeAdmitted(brokerErrorsBuild))

	fx := brokerErrorsNew(t)
	_, _, err = fx.broker.ExpectedInputIdentity(brokerErrorsCompile)
	require.EqualError(t, err, fmt.Sprintf(choreographyBrokerTaskNamedIsNotReadyForExactInputIdentityErrorFormat, brokerErrorsCompile))
	brokerErrorsCompileReady(fx)
	_, _, err = fx.broker.ExpectedInputIdentity(brokerErrorsCompile)
	require.EqualError(t, err, choreographyBrokerInputPredecessorIsNotFinalError)
	require.False(t, fx.broker.IsEligibleNodeAdmitted(brokerErrorsMissingTask))

	fx.broker.draining[brokerErrorsWorker] = true
	_, _, err = fx.broker.MembershipEpoch(brokerErrorsWorker)
	require.EqualError(t, err, fmt.Sprintf(choreographyBrokerNodeNamedHasNoCurrentAdmittedAuthorityErrorFormat, brokerErrorsWorker))

	query := ChoreographyJoinReceiptQuery{ChoreographyRunBinding: brokerErrorsBinding(), GraphRootOID: brokerErrorsOtherOID}
	_, found, err := fx.broker.LookupJoinReceipt(t.Context(), query)
	require.False(t, found)
	require.EqualError(t, err, choreographyBrokerJoinReceiptQueryDiffersFromBrokerIdentityError)
	query.GraphRootOID = brokerErrorsRoot
	fx.persist.joinLookupErr = brokerErrorsCause
	_, _, err = fx.broker.LookupJoinReceipt(t.Context(), query)
	require.ErrorIs(t, err, brokerErrorsCause)

	_, found, err = fx.broker.LookupReceipt(t.Context(), ChoreographyReceiptQuery{ChoreographyRunBinding: brokerErrorsBinding(),
		Kind: choreographyClaimKind, Task: brokerErrorsBuild, Attempt: brokerErrorsFirstAttempt, Branch: brokerErrorsOtherOID,
		Node: brokerErrorsWorker, ProposalID: brokerErrorsProposal, ProposalDigest: brokerErrorsProposal})
	require.False(t, found)
	require.EqualError(t, err, choreographyBrokerReceiptQueryNamesAnotherTaskRefError)
}

func TestBrokerErrorsLocalOutcomeRefused(t *testing.T) {
	fx := brokerErrorsNew(t)
	outcome := ChoreographyLocalOutcome{ChoreographyRunBinding: brokerErrorsBinding(), Task: brokerErrorsBuild,
		Node: brokerErrorsFirst, EffectDigest: brokerErrorsResultDigest}
	require.EqualError(t, fx.broker.AcceptLocalOutcome(t.Context(), outcome), choreographyBrokerLocalAuthorityOutcomeIsNotAdmissibleError)
	task := fx.task(brokerErrorsBuild)
	task.spec.LocalAuthority, task.claim, task.owner = true, brokerErrorsClaimOID, brokerErrorsFirst
	require.EqualError(t, fx.broker.AcceptLocalOutcome(t.Context(), outcome), choreographyLocalEffectTaskOutcomeMismatchErrorText)
	require.False(t, task.terminal, "a refused local outcome leaves the task claimed")
	require.Equal(t, brokerErrorsClaimOID, task.claim)
}

func TestBrokerErrorsDecisionRetryStartsTheNextAttempt(t *testing.T) {
	fx := brokerErrorsNew(t)
	task := fx.claimed(brokerErrorsBuild)
	task.result, task.offeredNode, task.frameReady = brokerErrorsResultOID, brokerErrorsWorker, true
	require.NoError(t, fx.broker.DecideAttempt(t.Context(), ChoreographyDecision{ChoreographyRunBinding: brokerErrorsBinding(),
		Task: brokerErrorsBuild, Branch: task.spec.Branch, Attempt: brokerErrorsFirstAttempt,
		ResultOID: brokerErrorsResultOID, Retry: true}))
	require.Equal(t, brokerErrorsFirstAttempt+1, task.attempt)
	require.False(t, task.terminal)
	require.Empty(t, task.offeredNode)
	require.False(t, task.frameReady)
	require.Equal(t, brokerErrorsDecisionOID, task.tip)
	require.Zero(t, fx.broker.used[ChoreographyBudgetBuild])
}

func brokerErrorsJoin(t *testing.T, fx *brokerErrorsFixture, lateJoin bool) ChoreographyJoinProposal {
	t.Helper()
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{brokerErrorsJoinSeedByte}, ed25519.SeedSize))
	public, ok := key.Public().(ed25519.PublicKey)
	require.True(t, ok)
	fx.broker.joinPolicy.Authorized = []ChoreographyAuthorizedNode{{Name: brokerErrorsLate, CoordinationEndpoint: brokerErrorsEndpoint,
		IdentityPublicKey: base64.RawURLEncoding.EncodeToString(public), LateJoin: lateJoin}}
	p := ChoreographyJoinProposal{ChoreographyRunBinding: brokerErrorsBinding(), BootstrapOID: brokerErrorsBootstrap,
		GraphRootOID: brokerErrorsRoot, AlgorithmVersion: brokerErrorsAlgorithm, Node: brokerErrorsLate,
		Endpoint: brokerErrorsEndpoint, RequestID: brokerErrorsRequest, ExpectedLedgerOID: brokerErrorsHead,
		Report: NodeReport{OS: brokerErrorsOS, Arch: brokerErrorsArch, Capacity: brokerErrorsNodeCapacity, AuthorityID: brokerErrorsWorkerAuth}}
	require.NoError(t, SignChoreographyJoinProposal(&p, key))
	return p
}

func TestBrokerErrorsJoinRefusedAtEachStep(t *testing.T) {
	rows := []struct {
		name     string
		lateJoin bool
		setup    func(*brokerErrorsFixture)
		edit     func(*ChoreographyJoinProposal)
		want     string
		cause    error
		reason   string
	}{
		{name: "incomplete proposal", lateJoin: true, edit: func(p *ChoreographyJoinProposal) { p.RequestID = "" },
			want: joinProposalIncompleteErrorMessage},
		{name: "another graph root", lateJoin: true, edit: func(p *ChoreographyJoinProposal) { p.GraphRootOID = brokerErrorsOtherOID },
			want: choreographyBrokerJoinDiffersFromPinnedCompleteGraphError},
		{name: "node identity refused", lateJoin: true,
			setup: func(fx *brokerErrorsFixture) {
				fx.broker.verifyNodeJoin = func(context.Context, ChoreographyJoinProposal) error { return brokerErrorsCause }
			}, reason: choreographyJoinRefusalIdentity},
		{name: "node report refused", lateJoin: true,
			setup: func(fx *brokerErrorsFixture) {
				fx.broker.validateJoinReport = func(*NodeReport) error { return brokerErrorsCause }
			},
			reason: choreographyJoinRefusalReport},
		{name: "receipt lookup fails", lateJoin: true,
			setup: func(fx *brokerErrorsFixture) { fx.persist.joinLookupErr = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "latched fault", lateJoin: true,
			setup: func(fx *brokerErrorsFixture) { fx.broker.fault = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "stopping and head unreadable", lateJoin: true,
			setup: func(fx *brokerErrorsFixture) { fx.broker.stopping, fx.persist.headErr = true, brokerErrorsCause },
			cause: brokerErrorsCause},
		{name: "node outside late admission", want: choreographyBrokerJoiningNodeIsOutsideLateAdmissionPolicyError},
		{name: "join not written", lateJoin: true,
			setup: func(fx *brokerErrorsFixture) { fx.persist.joinErr = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "settled join names another capacity", lateJoin: true,
			setup: func(fx *brokerErrorsFixture) {
				fx.persist.joinReceipt = ChoreographyJoinReceipt{Accepted: true, Cursor: ChoreographyEventCursor{OID: brokerErrorsHead},
					Member: ChoreographyRuntimeNode{Name: brokerErrorsLate, AuthorityID: brokerErrorsWorkerAuth, Capacity: brokerErrorsWeight}}
			}, want: choreographyBrokerSettledJoinReceiptHasAnotherCapacityAuthorityError},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			p := brokerErrorsJoin(t, fx, row.lateJoin)
			if row.setup != nil {
				row.setup(fx)
			}
			if row.edit != nil {
				row.edit(&p)
			}
			receipt, err := fx.broker.AdmitNode(t.Context(), p)
			switch {
			case row.reason != "":
				require.NoError(t, err)
				require.True(t, receipt.Refused)
				require.Equal(t, row.reason, receipt.Reason)
				require.Zero(t, fx.persist.joins, "a refused identity writes no join")
			case row.cause != nil:
				require.ErrorIs(t, err, row.cause)
			default:
				require.EqualError(t, err, row.want)
			}
			require.Empty(t, fx.broker.members[brokerErrorsLate].Name, "a refused join admits no member")
			require.Zero(t, fx.broker.nodeCaps[brokerErrorsLate])
		})
	}
}

// brokerErrorsSettlePersist adds the optional settlement and membership
// writes some broker transitions look for, each failing with settleErr.
type brokerErrorsSettlePersist struct {
	*brokerErrorsPersist
	settleErr  error
	lookupErr  error
	drained    ChoreographyDrainReceipt
	settlement int
}

func (p *brokerErrorsSettlePersist) PersistNoClaim(context.Context, ChoreographyNoClaimOutcome) (string, error) {
	p.settlement++
	return "", p.settleErr
}

func (p *brokerErrorsSettlePersist) LookupNoClaimPackageSettlement(context.Context, string, string) (string, bool, error) {
	return "", false, p.lookupErr
}

func (p *brokerErrorsSettlePersist) PersistNoClaimPackageSettlement(context.Context, string, string, string) error {
	p.settlement++
	return p.settleErr
}

func (p *brokerErrorsSettlePersist) PersistInertCancellation(context.Context, ChoreographyInertCancellation) (string, error) {
	p.settlement++
	return "", p.settleErr
}

func (p *brokerErrorsSettlePersist) PersistInertCancelSettlement(context.Context, string, string, string) error {
	p.settlement++
	return p.settleErr
}

func (p *brokerErrorsSettlePersist) PersistDrain(context.Context, ChoreographyDrainProposal, ChoreographyRuntimeNode) (ChoreographyDrainReceipt, error) {
	p.settlement++
	return p.drained, p.settleErr
}

func (p *brokerErrorsSettlePersist) LookupDrainReceipt(context.Context, ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
	return ChoreographyDrainReceipt{}, false, p.lookupErr
}

// settling swaps the fixture's persistence for one with the optional writes.
func (fx *brokerErrorsFixture) settling() *brokerErrorsSettlePersist {
	persist := &brokerErrorsSettlePersist{brokerErrorsPersist: fx.persist}
	fx.broker.persist = persist
	return persist
}
