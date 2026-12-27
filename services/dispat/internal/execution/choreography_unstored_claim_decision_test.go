// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	unstoredDecisionFirstNode     = "first"
	unstoredDecisionPeer          = "peer"
	unstoredDecisionLedgerHead    = "ledger-head"
	unstoredDecisionGraphRoot     = "complete-root"
	unstoredDecisionStaleLedger   = "older-ledger"
	unstoredDecisionOtherTip      = "another-tip"
	unstoredDecisionReceiptOID    = "settled-claim"
	unstoredDecisionPreparedInput = "prepared-input"
	unstoredDecisionOtherBindings = "another-bindings-digest"
	unstoredDecisionStore         = "/repository/.git"
	unstoredDecisionObject        = "89abcdef0123456789abcdef0123456789abcdef"
	unstoredDecisionStoreReason   = "gitx: writing the blob object 0123456789abcdef0123456789abcdef01234567 into objects: not a directory"
	unstoredDecisionStopText      = "has no durable receipt after persistence error"
	// unstoredDecisionVerdictLookup is the ordinal of the receipt lookup that
	// judges a failed write in one submission: the claim's replay check is the
	// first.
	unstoredDecisionVerdictLookup = 2
	unstoredDecisionHeldWeight    = 1
	unstoredDecisionNoCapacity    = 0
	unstoredDecisionPendingEdges  = 1
	unstoredDecisionPackage       = "core"
	unstoredDecisionChanged       = "predecessor"
	unstoredDecisionOtherProposal = "another-proposal"
	// unstoredDecisionPoll is how often a node submits an unsettled claim
	// again at the fastest, minimumPollInterval.
	unstoredDecisionPoll = minimumPollInterval
	// unstoredDecisionRounds is how many rounds the rotation tests submit.
	unstoredDecisionRounds = 20
)

// unstoredDecisionStart is when every fixture's clock starts.
var unstoredDecisionStart = time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)

// unstoredDecisionOutages are the passing refusals of the store a run must
// outlast as main does: each is shorter than refusedClaimDecisionSpan.
var unstoredDecisionOutages = []time.Duration{100 * time.Millisecond, 300 * time.Millisecond,
	time.Second, 6 * time.Second, 20 * time.Second}

// unstoredDecisionSkippingPolicy skips every package, as a failed
// dependency of each does.
type unstoredDecisionSkippingPolicy struct{}

func (unstoredDecisionSkippingPolicy) ValidateOutcome(string, string) error { return nil }

func (unstoredDecisionSkippingPolicy) ApplyOutcome(string, string) error { return nil }

func (unstoredDecisionSkippingPolicy) ShouldSkip(string) (bool, string, error) {
	return true, unstoredDecisionPackage, nil
}

// newUnstoredDecisionStoreRefusal is a write the first node's own object
// store refused, as gitx reports it.
func newUnstoredDecisionStoreRefusal() error {
	return &gitx.ObjectStoreRefusalError{Store: unstoredDecisionStore, Object: unstoredDecisionObject,
		Err: errors.New(unstoredDecisionStoreReason)}
}

// unstoredDecisionPersist refuses the decision writes a case names, and
// answers receipt lookups as the case says from the judging one on.
type unstoredDecisionPersist struct {
	acceptedCallbackPersist
	claimErr     error
	refusalErr   error
	stopErr      error
	frameErr     error
	lookupErr    error
	isFound      bool
	claimCalls   int
	refusalCalls int
	lookups      int
	// reasons are the refusals asked for, in order.
	reasons []string
	// changed, when set, is the dependency that moved since every claim's
	// bound position, in a run that judges claims by their dependencies.
	changed string
}

// claimErrOrNil is the acceptance's error a case names, if any.
func (p *unstoredDecisionPersist) claimErrOrNil() error {
	if p == nil {
		return nil
	}
	return p.claimErr
}

func (p *unstoredDecisionPersist) JudgeClaimBinding(context.Context, ChoreographyClaimProposal) (choreographyClaimVerdict, error) {
	return choreographyClaimVerdict{Changed: p.changed, Scoped: p.changed != ""}, nil
}

func (p *unstoredDecisionPersist) LookupReceipt(context.Context, ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	p.lookups++
	if p.lookups < unstoredDecisionVerdictLookup {
		return ChoreographyReceipt{}, false, nil
	}
	if p.lookupErr != nil {
		return ChoreographyReceipt{}, false, p.lookupErr
	}
	if p.isFound {
		return ChoreographyReceipt{OID: unstoredDecisionReceiptOID}, true, nil
	}
	return ChoreographyReceipt{}, false, nil
}

func (p *unstoredDecisionPersist) PersistClaim(ctx context.Context, proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
	p.claimCalls++
	if p.claimErr != nil {
		return ChoreographyReceipt{}, p.claimErr
	}
	return p.acceptedCallbackPersist.PersistClaim(ctx, proposal)
}

func (p *unstoredDecisionPersist) PersistRefusal(ctx context.Context, proposal ChoreographyClaimProposal,
	reason string) (ChoreographyReceipt, error) {
	p.refusalCalls++
	p.reasons = append(p.reasons, reason)
	if p.refusalErr != nil {
		return ChoreographyReceipt{}, p.refusalErr
	}
	return p.acceptedCallbackPersist.PersistRefusal(ctx, proposal, reason)
}

func (p *unstoredDecisionPersist) StopClaims(ctx context.Context) (ChoreographyEventCursor, error) {
	if p.stopErr != nil {
		return ChoreographyEventCursor{}, p.stopErr
	}
	return p.acceptedCallbackPersist.StopClaims(ctx)
}

func (p *unstoredDecisionPersist) PersistFrameReady(context.Context, ChoreographyFrameReadyRequest) error {
	return p.frameErr
}

// unstoredDecisionTemplate is how the fixture's task is compiled: not at all,
// or with a template whose bindings the first node resolves.
type unstoredDecisionTemplate struct {
	isCompiled    bool
	resolveErr    error
	preparedInput string
	isPrepared    bool
	isPinned      bool
}

// unstoredDecisionFixture is a started broker of one task either node may
// claim, with its logs.
type unstoredDecisionFixture struct {
	broker   *FirstNodeBroker
	persist  *unstoredDecisionPersist
	logs     *bytes.Buffer
	spec     ChoreographyTaskSpec
	binding  ChoreographyRunBinding
	template unstoredDecisionTemplate
	fatal    []error
	clock    *clock.Mock
}

func newUnstoredDecisionFixture(t *testing.T, persist *unstoredDecisionPersist,
	template unstoredDecisionTemplate) *unstoredDecisionFixture {
	t.Helper()
	binding := ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
	inputsDigest, err := ChoreographyReadyInputsDigest(binding, "build", nil)
	require.NoError(t, err)
	spec := ChoreographyTaskSpec{Task: "build", Kind: string(KindBuild), Branch: FormatChoreographyTaskBranch(binding.Run, "build"),
		ReservationOID: "reservation", InputsDigest: inputsDigest, Budget: ChoreographyBudgetBuild, Weight: 1,
		Placement: PlacementAnyNode}
	persist.binding, persist.root, persist.head = binding, unstoredDecisionGraphRoot, unstoredDecisionLedgerHead
	fixture := &unstoredDecisionFixture{persist: persist, logs: &bytes.Buffer{}, binding: binding, template: template,
		clock: clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: unstoredDecisionStart}})}
	options := FirstNodeBrokerOptions{Binding: binding, GraphRootOID: persist.root,
		InitialMembershipEpochOID: "initial-epoch", FirstNode: unstoredDecisionFirstNode,
		Members: []ChoreographyRuntimeNode{
			{Name: unstoredDecisionFirstNode, First: true, Capacity: 1, Platform: "linux/amd64", AuthorityID: "0123456789abcdef0123456789abcdef"},
			{Name: unstoredDecisionPeer, Capacity: 1, Platform: "linux/amd64", AuthorityID: "11111111111111111111111111111111"}},
		NodeCapacity: map[string]int{unstoredDecisionFirstNode: 1, unstoredDecisionPeer: 1},
		Budgets:      map[string]int{ChoreographyBudgetBuild: 1}, Persist: persist,
		OnFatalBinding: func(err error) { fixture.fatal = append(fixture.fatal, err) },
		Clock:          fixture.clock,
		Log:            zerolog.New(fixture.logs).Level(zerolog.DebugLevel)}
	if template.isCompiled {
		compiled := ChoreographyCompiledTemplate{Task: spec.Task, Kind: KindBuild, Weight: 1}
		spec.TemplateDigest, err = DigestChoreographyCompiledTemplate(compiled)
		require.NoError(t, err)
		spec.NeedsPreparedInput = template.isPrepared
		if template.isPinned {
			spec.InputIdentity = ChoreographyInputIdentityPinned
		}
		options.Templates = []ChoreographyCompiledTemplate{compiled}
		options.ResolveBindings = func(context.Context, string, string) (ChoreographyTaskBindings, error) {
			return ChoreographyTaskBindings{PreparedInputOID: template.preparedInput}, template.resolveErr
		}
	}
	options.Tasks = []ChoreographyTaskSpec{spec}
	b, err := NewFirstNodeBroker(options)
	require.NoError(t, err)
	b.executionStarted = true
	fixture.broker, fixture.spec = b, spec
	return fixture
}

// proposal is node's claim of the fixture's task at ledger.
func (f *unstoredDecisionFixture) proposal(t *testing.T, node, ledger string) ChoreographyClaimProposal {
	t.Helper()
	authority := "11111111111111111111111111111111"
	if node == unstoredDecisionFirstNode {
		authority = "0123456789abcdef0123456789abcdef"
	}
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding, Task: f.spec.Task, Attempt: 1,
		Node: node, Branch: f.spec.Branch, ExpectedOID: f.spec.ReservationOID, ExpectedLedgerOID: ledger,
		GraphRootOID: unstoredDecisionGraphRoot, MembershipEpochOID: "initial-epoch", CapacityAuthorityID: authority,
		LeaseIntentID: nodeSlotLeaseID(NodeSlotIntent{Run: f.binding.Run, Task: f.spec.Task, Attempt: 1}), LeaseWeight: 1,
		InputsDigest: f.spec.InputsDigest, ProposalID: "proposal-" + node + "-" + ledger}
	if !f.template.isCompiled {
		return proposal
	}
	bindingsDigest, err := DigestChoreographyTaskBindings(ChoreographyTaskBindings{})
	require.NoError(t, err)
	proposal.PickupID = NewChoreographyPickupID()
	proposal.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: f.binding.Run, Task: f.spec.Task, Attempt: 1,
		PickupID: proposal.PickupID})
	proposal.TemplateDigest, proposal.BindingsDigest = f.spec.TemplateDigest, bindingsDigest
	if f.template.isPinned {
		proposal.FrameBindingsDigest = unstoredDecisionOtherBindings
	}
	return proposal
}

// lines are the fixture's log lines with message.
func (f *unstoredDecisionFixture) lines(t *testing.T, message string) []map[string]any {
	t.Helper()
	var found []map[string]any
	scanner := bufio.NewScanner(bytes.NewReader(f.logs.Bytes()))
	for scanner.Scan() {
		var line map[string]any
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &line))
		if line[zerolog.MessageFieldName] == message {
			found = append(found, line)
		}
	}
	return found
}

// submit submits proposal as its node does, its lookups counted from one.
func (f *unstoredDecisionFixture) submit(ctx context.Context, proposal ChoreographyClaimProposal) error {
	f.persist.lookups = 0
	_, err := f.broker.AcceptClaim(ctx, proposal)
	return err
}

// submitThroughTheSpan submits proposal as its node does while the store
// refuses its decision: once, again half a span later and again when the
// store has refused it for the span. It answers the last submission's error.
func (f *unstoredDecisionFixture) submitThroughTheSpan(ctx context.Context, proposal ChoreographyClaimProposal) error {
	_ = f.submit(ctx, proposal)
	f.clock.Advance(refusedClaimDecisionSpan / 2)
	_ = f.submit(ctx, proposal)
	f.clock.Advance(refusedClaimDecisionSpan - refusedClaimDecisionSpan/2)
	return f.submit(ctx, proposal)
}

// submitRefusedThroughTheSpan is submitThroughTheSpan of a claim whose
// refusals before the span end nothing: neither the first, which is warned
// of, nor the one half a span later, which is noted at debug.
func (f *unstoredDecisionFixture) submitRefusedThroughTheSpan(t *testing.T, ctx context.Context,
	proposal ChoreographyClaimProposal) error {
	t.Helper()
	for _, wait := range []time.Duration{refusedClaimDecisionSpan / 2, refusedClaimDecisionSpan - refusedClaimDecisionSpan/2} {
		err := f.submit(ctx, proposal)
		require.True(t, gitx.IsObjectStoreRefusal(err), "%v", err)
		require.False(t, isUnstoredClaimDecisionStop(err), "a refusal before the span does not stop the run: %v", err)
		require.NoError(t, f.broker.fault, "a refusal before the span does not stop the run")
		require.Empty(t, f.lines(t, unstoredClaimDecisionLogMessage))
		f.clock.Advance(wait)
	}
	return f.submit(ctx, proposal)
}

// assertRefusalWarned: the store's first refusal of the decision on proposal
// was warned of once, naming the task, the node, the store and the object.
func (f *unstoredDecisionFixture) assertRefusalWarned(t *testing.T, proposal ChoreographyClaimProposal) {
	t.Helper()
	warnings := f.lines(t, refusedClaimDecisionLogMessage)
	require.Len(t, warnings, 1, "the first refusal is warned of once")
	assert.Equal(t, zerolog.LevelWarnValue, warnings[0][zerolog.LevelFieldName])
	assert.InDelta(t, durationLogValue(refusedClaimDecisionSpan), warnings[0][claimDecisionSpanLogField], 0,
		"the warning names the span")
	assert.Equal(t, proposal.Task, warnings[0][ChoreographyTaskLogField])
	assert.Equal(t, proposal.Node, warnings[0][ChoreographyWorkerLogField])
	assert.Equal(t, unstoredDecisionStore, warnings[0][claimDecisionStoreLogField])
	assert.Equal(t, unstoredDecisionObject, warnings[0][claimDecisionObjectLogField])
	assert.Contains(t, warnings[0][zerolog.ErrorFieldName], unstoredDecisionStoreReason)
}

// assertStoppedAfter: err is the run's stop on proposal, logged once at
// error with the store and the object, whatever else was refused before.
func (f *unstoredDecisionFixture) assertStoppedAfter(t *testing.T, err error, proposal ChoreographyClaimProposal) {
	t.Helper()
	require.True(t, isUnstoredClaimDecisionStop(err), "%v", err)
	require.ErrorIs(t, err, f.broker.fault)
	stops := f.lines(t, unstoredClaimDecisionLogMessage)
	require.Len(t, stops, 1, "the stop is logged once")
	assert.Equal(t, proposal.Node, stops[0][ChoreographyWorkerLogField])
	assert.Equal(t, unstoredDecisionStore, stops[0][claimDecisionStoreLogField])
	assert.Equal(t, unstoredDecisionObject, stops[0][claimDecisionObjectLogField])
}

// durationLogValue is how a duration field reads in a log line.
func durationLogValue(duration time.Duration) float64 {
	return float64(duration) / float64(zerolog.DurationFieldUnit)
}

// assertStopped: err is the run's stop on proposal, naming the task, the
// node, the store, the message's commit, how long the store refused and the
// store's refusal in its text, the fault every task wait reads, and the stop
// is logged once at error with the store's reason.
func (f *unstoredDecisionFixture) assertStopped(t *testing.T, err error, proposal ChoreographyClaimProposal) {
	t.Helper()
	require.True(t, gitx.IsObjectStoreRefusal(err), "%v", err)
	require.True(t, isUnstoredClaimDecisionStop(err), "%v", err)
	assert.Contains(t, err.Error(), fmt.Sprintf("claim of task %q by node %q %s", proposal.Task, proposal.Node,
		unstoredDecisionStopText), "the stop has the shape of the first node's own claim's")
	assert.Contains(t, err.Error(), unstoredDecisionStoreReason)
	assert.Contains(t, err.Error(), fmt.Sprintf("store %q refused the message of commit %s for %s",
		unstoredDecisionStore, unstoredDecisionObject, refusedClaimDecisionSpan))
	require.True(t, isUnstoredClaimDecisionStop(f.broker.fault), "every task wait reads the fault")
	require.ErrorIs(t, err, f.broker.fault)
	stops := f.lines(t, unstoredClaimDecisionLogMessage)
	require.Len(t, stops, 1, "the stop is logged once")
	assert.Equal(t, zerolog.LevelErrorValue, stops[0][zerolog.LevelFieldName])
	assert.Equal(t, proposal.Task, stops[0][ChoreographyTaskLogField])
	assert.Equal(t, proposal.Node, stops[0][ChoreographyWorkerLogField])
	assert.Contains(t, stops[0][zerolog.ErrorFieldName], unstoredDecisionStoreReason)
	assert.Equal(t, unstoredDecisionStore, stops[0][claimDecisionStoreLogField])
	assert.Equal(t, unstoredDecisionObject, stops[0][claimDecisionObjectLogField])
	assert.InDelta(t, durationLogValue(refusedClaimDecisionSpan), stops[0][claimDecisionRefusedLogField], 0)
	f.assertRefusalWarned(t, proposal)
	repeats := f.lines(t, repeatedClaimDecisionLogMessage)
	require.Len(t, repeats, 2, "each repeated refusal is noted")
	for _, repeat := range repeats {
		assert.Equal(t, zerolog.LevelDebugValue, repeat[zerolog.LevelFieldName])
		assert.Equal(t, unstoredDecisionStore, repeat[claimDecisionStoreLogField])
		assert.Equal(t, unstoredDecisionObject, repeat[claimDecisionObjectLogField])
	}
	assert.InDelta(t, durationLogValue(refusedClaimDecisionSpan/2), repeats[0][claimDecisionRefusedLogField], 0)
}

// TestChoreographyUnstoredWorkerClaimDecisionStopsTheRun: a node's claim
// whose decision write the first node's own store refused, and still refused
// when the node submitted it again refusedClaimDecisionSpan later, while the
// receipt lookup proves that nothing was decided, ends the run with the first node's own claim's stop: a
// fault naming the task, the node and the store's reason, which wakes every
// task wait and refuses the same proposal again without a write. The first
// refusal is warned of, each repeat noted at debug and the stop logged
// once, at error, each with the store and the object.
func TestChoreographyUnstoredWorkerClaimDecisionStopsTheRun(t *testing.T) {
	for name, row := range map[string]struct {
		persist *unstoredDecisionPersist
		ledger  string
	}{
		"an acceptance": {persist: &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal()},
			ledger: unstoredDecisionLedgerHead},
		"a refusal": {persist: &unstoredDecisionPersist{refusalErr: newUnstoredDecisionStoreRefusal()},
			ledger: unstoredDecisionStaleLedger},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newUnstoredDecisionFixture(t, row.persist, unstoredDecisionTemplate{})
			wake := fixture.broker.EligibilityWake()
			proposal := fixture.proposal(t, unstoredDecisionPeer, row.ledger)

			err := fixture.submitRefusedThroughTheSpan(t, t.Context(), proposal)

			fixture.assertStopped(t, err, proposal)
			select {
			case <-wake:
			default:
				t.Fatal("the task waits were woken")
			}
			writes := row.persist.claimCalls + row.persist.refusalCalls
			_, again := fixture.broker.AcceptClaim(t.Context(), proposal)
			require.ErrorIs(t, again, err)
			assert.Equal(t, writes, row.persist.claimCalls+row.persist.refusalCalls,
				"the same proposal is refused again without a write")
		})
	}
}

// unstoredDecisionJudgedSite is one place a node's claim's decision is
// written that a refusal of the store is judged at.
type unstoredDecisionJudgedSite struct {
	persist  *unstoredDecisionPersist
	template unstoredDecisionTemplate
	ledger   string
	prepare  func(*FirstNodeBroker, *ChoreographyClaimProposal)
	reasons  []string
	isFatal  bool
}

// unstoredDecisionJudgedSites are every place a node's claim's decision is
// written that a refusal of the store is judged at, by name.
func unstoredDecisionJudgedSites() map[string]unstoredDecisionJudgedSite {
	return map[string]unstoredDecisionJudgedSite{
		"node capacity": {reasons: []string{ChoreographyRefusalNodeCapacity},
			prepare: func(b *FirstNodeBroker, _ *ChoreographyClaimProposal) {
				b.nodeCaps[unstoredDecisionPeer] = unstoredDecisionNoCapacity
			}},
		"budget capacity": {reasons: []string{ChoreographyRefusalBudgetCapacity},
			prepare: func(b *FirstNodeBroker, _ *ChoreographyClaimProposal) {
				b.used[ChoreographyBudgetBuild] = unstoredDecisionHeldWeight
			}},
		"a moved task": {reasons: []string{ChoreographyRefusalBusy},
			prepare: func(_ *FirstNodeBroker, p *ChoreographyClaimProposal) { p.ExpectedOID = unstoredDecisionOtherTip }},
		"a stopping run": {reasons: []string{ChoreographyRefusalStopping},
			prepare: func(b *FirstNodeBroker, _ *ChoreographyClaimProposal) { b.stopping = choreographyBrokerRunStopping }},
		"a terminal task": {reasons: []string{ChoreographyRefusalTerminal},
			prepare: func(b *FirstNodeBroker, _ *ChoreographyClaimProposal) { b.tasks["build"].terminal = true }},
		"an unready task": {reasons: []string{ChoreographyRefusalNotReady},
			prepare: func(b *FirstNodeBroker, _ *ChoreographyClaimProposal) {
				b.tasks["build"].remaining = unstoredDecisionPendingEdges
			}},
		"a stale epoch": {reasons: []string{ChoreographyRefusalStale}, ledger: unstoredDecisionStaleLedger},
		"a claim before the run's start": {reasons: []string{ChoreographyRefusalNotReady},
			prepare: func(b *FirstNodeBroker, _ *ChoreographyClaimProposal) { b.executionStarted = false }},
		"bindings that differ": {reasons: []string{ChoreographyRefusalBindingsMismatch},
			template: unstoredDecisionTemplate{isCompiled: true, isPinned: true}},
		"the stop after a refused atomic claim": {reasons: []string{ChoreographyRefusalStopping}, isFatal: true,
			persist: &unstoredDecisionPersist{claimErr: fmt.Errorf("claim: %w", errChoreographyAtomicRefused),
				refusalErr: newUnstoredDecisionStoreRefusal()}},
		"the stop of a fatal binding": {isFatal: true,
			template: unstoredDecisionTemplate{isCompiled: true, resolveErr: newUnstoredDecisionStoreRefusal()},
			persist:  &unstoredDecisionPersist{stopErr: newUnstoredDecisionStoreRefusal()}},
		"the refusal after a fatal binding's stop": {reasons: []string{ChoreographyRefusalStopping}, isFatal: true,
			template: unstoredDecisionTemplate{isCompiled: true, resolveErr: errors.New("pinned source unavailable")}},
		"a prepared input's ready frame": {
			template: unstoredDecisionTemplate{isCompiled: true, isPrepared: true, preparedInput: unstoredDecisionPreparedInput},
			persist:  &unstoredDecisionPersist{frameErr: newUnstoredDecisionStoreRefusal()}},
		"a prepared input not yet resolved": {reasons: []string{ChoreographyRefusalNotReady},
			template: unstoredDecisionTemplate{isCompiled: true, isPrepared: true}},
		"a dependency that moved since the claim's position": {reasons: []string{ChoreographyRefusalStale},
			persist: &unstoredDecisionPersist{changed: unstoredDecisionChanged,
				refusalErr: newUnstoredDecisionStoreRefusal()}},
		"a package that is skipped": {reasons: []string{ChoreographyRefusalNotReady},
			prepare: func(b *FirstNodeBroker, _ *ChoreographyClaimProposal) {
				b.outcomePolicy = unstoredDecisionSkippingPolicy{}
				b.tasks["build"].spec.Package = unstoredDecisionPackage
			}},
		"a binding that moved while the claim was written": {reasons: []string{ChoreographyRefusalStale},
			persist: &unstoredDecisionPersist{claimErr: fmt.Errorf("claim: %w", errChoreographyClaimBindingMoved),
				refusalErr: newUnstoredDecisionStoreRefusal()}},
	}
}

// newUnstoredDecisionSiteFixture is the fixture of site with the claim its
// peer submits there.
func newUnstoredDecisionSiteFixture(t *testing.T, site unstoredDecisionJudgedSite) (*unstoredDecisionFixture,
	ChoreographyClaimProposal) {
	t.Helper()
	persist := site.persist
	if persist == nil {
		persist = &unstoredDecisionPersist{refusalErr: newUnstoredDecisionStoreRefusal()}
	}
	fixture := newUnstoredDecisionFixture(t, persist, site.template)
	ledger := site.ledger
	if ledger == "" {
		ledger = unstoredDecisionLedgerHead
	}
	proposal := fixture.proposal(t, unstoredDecisionPeer, ledger)
	if site.prepare != nil {
		site.prepare(fixture.broker, &proposal)
	}
	return fixture, proposal
}

// TestChoreographyEveryRefusalOfAClaimIsJudged: each refusal that decides a
// node's claim, and each write the decision makes first, ends the run when
// the first node's own store refuses it in the claim's first submission and
// still refuses it refusedClaimDecisionSpan later: the refusals for capacity, budget,
// a busy or moved task, a stopping, terminal or unready run, a stale epoch,
// a claim before the run's start, bindings that differ from the first node's,
// a dependency that moved since the claim's position, a skipped package, a
// prepared input not yet resolved and a binding that moved while the claim
// was written; the stopping refusal after a refused atomic claim; the stop a
// fatal input binding writes and the refusal after it; and the ready frame a
// prepared input writes.
func TestChoreographyEveryRefusalOfAClaimIsJudged(t *testing.T) {
	for name, row := range unstoredDecisionJudgedSites() {
		t.Run(name, func(t *testing.T) {
			fixture, proposal := newUnstoredDecisionSiteFixture(t, row)
			persist := fixture.persist

			err := fixture.submitRefusedThroughTheSpan(t, t.Context(), proposal)

			fixture.assertStopped(t, err, proposal)
			assert.Equal(t, slices.Concat(row.reasons, row.reasons, row.reasons), persist.reasons,
				"the refusal that was refused, in each submission")
			if row.isFatal {
				return
			}
			assert.Empty(t, fixture.fatal, "no fatal binding was reported")
		})
	}
}

// TestChoreographyUnjudgedWorkerClaimDecisionRetries: a failed decision write
// that is not this process's store refusing it, or whose outcome is not
// proven absent, leaves the claim unsettled for its node to submit again, and
// the run goes on: a store error that is no refusal, a remote read that
// failed inside a refusal, another proposal's transaction still pending, an
// atomic push the mailbox refused, a refusal whose request ended, a refusal
// that lasts while the lookup cannot answer or finds the receipt after all,
// and a refusal whose push or CAS outcome is unknown. An unknown push of an
// acceptance keeps its own fault, and the first node's own claim is judged by
// its own path. A request that ended and the first node's own claim are
// submitted through the span and never warned of as a refusal. None of them
// logs the stop.
func TestChoreographyUnjudgedWorkerClaimDecisionRetries(t *testing.T) {
	for name, row := range map[string]struct {
		persist   *unstoredDecisionPersist
		node      string
		ledger    string
		isEnded   bool
		isFaulted bool
		// isRepeated submits the claim through the span, as its node does
		// after a refusal of the store, so that the last refusal is judged.
		isRepeated bool
		// isResubmitted submits the claim through the span, though no
		// refusal of it is judged.
		isResubmitted bool
	}{
		"a store error that is no refusal": {persist: &unstoredDecisionPersist{claimErr: errors.New(unstoredDecisionStoreReason)}},
		"a failed read of the task ref": {persist: &unstoredDecisionPersist{refusalErr: fmt.Errorf(
			choreographyGitRefusalTaskRefUnreadableCauseErrorFormat, errors.New("ls-remote: connection reset"))},
			ledger: unstoredDecisionStaleLedger},
		"another proposal's pending transaction": {persist: &unstoredDecisionPersist{
			refusalErr: errors.New(choreographyLedgerPendingCASErr)}, ledger: unstoredDecisionStaleLedger},
		"a refused atomic push of a refusal": {persist: &unstoredDecisionPersist{
			refusalErr: fmt.Errorf("refusal: %w", errChoreographyAtomicRefused)}, ledger: unstoredDecisionStaleLedger},
		"a refusal whose request ended": {persist: &unstoredDecisionPersist{refusalErr: newUnstoredDecisionStoreRefusal()},
			ledger: unstoredDecisionStaleLedger, isEnded: true, isResubmitted: true},
		"an acceptance whose request ended": {persist: &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal()},
			isEnded: true, isResubmitted: true},
		"the lookup cannot answer": {persist: &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal(),
			lookupErr: errors.New("listing failed")}, isRepeated: true},
		"the receipt is found": {persist: &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal(), isFound: true},
			isRepeated: true},
		"the write ran out": {persist: &unstoredDecisionPersist{claimErr: fmt.Errorf("write: %w", context.DeadlineExceeded)}},
		"the push is unknown": {persist: &unstoredDecisionPersist{claimErr: fmt.Errorf("push: %w", gitx.ErrPushUnknown)},
			isFaulted: true},
		"the CAS is unresolved": {persist: &unstoredDecisionPersist{claimErr: fmt.Errorf("cas: %w", errChoreographyAtomicUnresolved)},
			isFaulted: true},
		"the first node's own": {persist: &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal()},
			node: unstoredDecisionFirstNode, isResubmitted: true},
		"the refusal's push is unknown": {persist: &unstoredDecisionPersist{refusalErr: fmt.Errorf("push: %w", gitx.ErrPushUnknown)},
			ledger: unstoredDecisionStaleLedger},
		"the refusal's CAS is unresolved": {persist: &unstoredDecisionPersist{refusalErr: fmt.Errorf("cas: %w", errChoreographyAtomicUnresolved)},
			ledger: unstoredDecisionStaleLedger},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newUnstoredDecisionFixture(t, row.persist, unstoredDecisionTemplate{})
			ledger, node := row.ledger, row.node
			if ledger == "" {
				ledger = unstoredDecisionLedgerHead
			}
			if node == "" {
				node = unstoredDecisionPeer
			}
			proposal := fixture.proposal(t, node, ledger)
			wanted := row.persist.claimErr
			if wanted == nil {
				wanted = row.persist.refusalErr
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if row.isEnded {
				cancel()
			}

			var err error
			switch {
			case row.isRepeated:
				err = fixture.submitRefusedThroughTheSpan(t, ctx, proposal)
				require.Len(t, fixture.lines(t, repeatedClaimDecisionLogMessage), 2, "the lasting refusal is judged")
				unjudged := fixture.lines(t, unjudgedClaimDecisionLogMessage)
				require.Len(t, unjudged, 1, "the claim that stays unsettled is noted")
				assert.Equal(t, zerolog.LevelDebugValue, unjudged[0][zerolog.LevelFieldName])
			case row.isResubmitted:
				err = fixture.submitThroughTheSpan(ctx, proposal)
			default:
				err = fixture.submit(ctx, proposal)
			}
			if !row.isRepeated {
				assert.Empty(t, fixture.lines(t, refusedClaimDecisionLogMessage), "no refusal of the store is judged")
			}

			require.ErrorIs(t, err, wanted)
			assert.False(t, isUnstoredClaimDecisionStop(err), "%v", err)
			assert.NotContains(t, err.Error(), unstoredDecisionStopText)
			assert.Empty(t, fixture.lines(t, unstoredClaimDecisionLogMessage), "the run goes on")
			if row.isFaulted {
				assert.ErrorIs(t, fixture.broker.fault, wanted, "the unknown outcome keeps its own fault")
				return
			}
			require.NoError(t, fixture.broker.fault)
			row.persist.claimErr, row.persist.refusalErr = nil, nil
			row.persist.lookupErr, row.persist.isFound, row.persist.lookups = nil, false, 0
			receipt, err := fixture.broker.AcceptClaim(t.Context(), proposal)
			require.NoError(t, err)
			assert.Equal(t, ledger == unstoredDecisionLedgerHead, receipt.Accepted, "the claim submitted again is decided")
			assert.NotEmpty(t, receipt.OID, "the decision submitted again is stored")
		})
	}
}

// TestChoreographyFatalBindingWhoseStopIsNotRefusedRetries: a node's claim
// whose input binding failed because the store refused the prepared input,
// while the stop the binding writes fails for another reason, is not judged,
// also when its node submits it again: only the stop's own failure decides,
// and an unknown push of it is no refusal of the store.
func TestChoreographyFatalBindingWhoseStopIsNotRefusedRetries(t *testing.T) {
	stopErr := fmt.Errorf("stop: %w", gitx.ErrPushUnknown)
	persist := &unstoredDecisionPersist{stopErr: stopErr}
	fixture := newUnstoredDecisionFixture(t, persist,
		unstoredDecisionTemplate{isCompiled: true, resolveErr: newUnstoredDecisionStoreRefusal()})
	proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)

	first := fixture.submit(t.Context(), proposal)
	err := fixture.submitThroughTheSpan(t.Context(), proposal)

	require.ErrorIs(t, first, stopErr)
	require.ErrorIs(t, err, ErrChoreographyBindingFatal)
	require.ErrorIs(t, err, stopErr)
	assert.False(t, isUnstoredClaimDecisionStop(err), "%v", err)
	require.NoError(t, fixture.broker.fault)
	assert.Empty(t, fixture.lines(t, unstoredClaimDecisionLogMessage), "the run is not stopped as an unstored decision")
	assert.Empty(t, fixture.lines(t, refusedClaimDecisionLogMessage), "no refusal of the store was noted")
}

// TestChoreographyFatalStopJudgesOnlyItsOwnError: the judgment of a fatal
// binding's stop reads the stop's own failure only, even when the binding's
// failure wraps a refusal of the store: refused through the span, such a
// binding with a stop whose push is unknown neither warns of a refusal nor
// stops the run.
func TestChoreographyFatalStopJudgesOnlyItsOwnError(t *testing.T) {
	fixture := newUnstoredDecisionFixture(t, &unstoredDecisionPersist{}, unstoredDecisionTemplate{})
	proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)
	fatal := fmt.Errorf("binding: %w", newUnstoredDecisionStoreRefusal())
	stopErr := fmt.Errorf("stop: %w", gitx.ErrPushUnknown)
	fixture.broker.mu.Lock()
	first := fixture.broker.stopOnUnstoredFatalStopLocked(t.Context(), proposal, fatal, stopErr)
	fixture.clock.Advance(refusedClaimDecisionSpan)
	second := fixture.broker.stopOnUnstoredFatalStopLocked(t.Context(), proposal, fatal, stopErr)
	fault := fixture.broker.fault
	fixture.broker.mu.Unlock()

	require.ErrorIs(t, first, stopErr)
	require.ErrorIs(t, second, stopErr)
	assert.False(t, isUnstoredClaimDecisionStop(second), "%v", second)
	require.NoError(t, fault)
	assert.Empty(t, fixture.lines(t, refusedClaimDecisionLogMessage), "the binding's own refusal is not judged")
}

// TestChoreographyFaultedRunKeepsItsFirstFault: a refused decision write in a
// run that already has a fault, such as one that a concurrent claim before
// the run's start wrote without the lock, keeps that fault, warns of no
// refusal and looks nothing up, also when it lasts past the span.
func TestChoreographyFaultedRunKeepsItsFirstFault(t *testing.T) {
	persist := &unstoredDecisionPersist{refusalErr: newUnstoredDecisionStoreRefusal()}
	fixture := newUnstoredDecisionFixture(t, persist, unstoredDecisionTemplate{})
	earlier := errors.New("an earlier fault")
	proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)
	fixture.broker.mu.Lock()
	fixture.broker.fault = earlier
	_, first := fixture.broker.refuseClaimLocked(t.Context(), proposal, ChoreographyRefusalNotReady)
	fixture.clock.Advance(refusedClaimDecisionSpan)
	_, err := fixture.broker.refuseClaimLocked(t.Context(), proposal, ChoreographyRefusalNotReady)
	fault := fixture.broker.fault
	fixture.broker.mu.Unlock()

	require.ErrorIs(t, first, persist.refusalErr)
	require.ErrorIs(t, err, persist.refusalErr)
	assert.False(t, isUnstoredClaimDecisionStop(err), "%v", err)
	assert.Same(t, earlier, fault, "the first fault stays")
	assert.Zero(t, persist.lookups, "nothing is looked up")
	assert.Empty(t, fixture.lines(t, unstoredClaimDecisionLogMessage))
	assert.Empty(t, fixture.lines(t, refusedClaimDecisionLogMessage), "no refusal is judged in a faulted run")
}

// TestChoreographyReturnWarnsOfARunThatEnded: a proposal answered after the
// run stopped on an unstored decision is warned of as not decided because
// the run has ended, and every other unsettled proposal as one its node
// submits again.
func TestChoreographyReturnWarnsOfARunThatEnded(t *testing.T) {
	handler := &choreographyReturnHandler{}
	stop := &unstoredClaimDecisionError{task: "build", node: unstoredDecisionPeer, cause: newUnstoredDecisionStoreRefusal()}

	assert.Equal(t, returnProposalAfterRunEndLogMessage, handler.resolveUnsettledLogMessage(stop))
	assert.Equal(t, returnProposalAfterRunEndLogMessage,
		handler.resolveUnsettledLogMessage(errors.Join(errors.New("fatal binding"), stop)))
	assert.Equal(t, returnProposalUnsettledLogMessage, handler.resolveUnsettledLogMessage(gitx.ErrPushUnknown))
}

// TestChoreographyFailedClaimDecisionVerdict: the receipt lookup decides a
// failed decision write: a failed lookup is unknown, an answer without the
// receipt proves nothing was written, and a found receipt is the decision.
func TestChoreographyFailedClaimDecisionVerdict(t *testing.T) {
	lookupErr := errors.New("listing failed")
	settled := ChoreographyReceipt{OID: unstoredDecisionReceiptOID}
	for name, row := range map[string]struct {
		receipt ChoreographyReceipt
		isFound bool
		err     error
		verdict claimDecisionVerdict
	}{
		"a failed lookup":     {err: lookupErr, verdict: claimDecisionUnknown},
		"no receipt":          {verdict: claimDecisionUnwritten},
		"a receipt after all": {receipt: settled, isFound: true, verdict: claimDecisionWritten},
	} {
		t.Run(name, func(t *testing.T) {
			verdict, receipt, err := judgeFailedClaimDecision(t.Context(),
				func(context.Context, ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
					return row.receipt, row.isFound, row.err
				}, ChoreographyReceiptQuery{})

			assert.Equal(t, row.verdict, verdict)
			assert.Equal(t, row.receipt, receipt)
			assert.ErrorIs(t, err, row.err)
		})
	}
}

// TestChoreographyOnceRefusedWorkerClaimDecisionIsDecidedAgain: a node's
// claim whose decision write the first node's store refused once, as a disk
// that is full for a moment does, stays unsettled with a warning naming the
// store and the object, looks nothing up and ends nothing. When the node
// submits it again and the store takes the write, the claim is decided.
func TestChoreographyOnceRefusedWorkerClaimDecisionIsDecidedAgain(t *testing.T) {
	for name, row := range map[string]struct {
		persist    *unstoredDecisionPersist
		ledger     string
		isAccepted bool
	}{
		"an acceptance": {persist: &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal()},
			ledger: unstoredDecisionLedgerHead, isAccepted: true},
		"a refusal": {persist: &unstoredDecisionPersist{refusalErr: newUnstoredDecisionStoreRefusal()},
			ledger: unstoredDecisionStaleLedger},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newUnstoredDecisionFixture(t, row.persist, unstoredDecisionTemplate{})
			proposal := fixture.proposal(t, unstoredDecisionPeer, row.ledger)

			_, first := fixture.broker.AcceptClaim(t.Context(), proposal)

			require.True(t, gitx.IsObjectStoreRefusal(first), "%v", first)
			assert.False(t, isUnstoredClaimDecisionStop(first), "%v", first)
			assert.NotContains(t, first.Error(), unstoredDecisionStopText)
			require.NoError(t, fixture.broker.fault, "one refusal does not stop the run")
			assert.Equal(t, 1, row.persist.lookups, "only the replay check looked the claim up")
			assert.Empty(t, fixture.lines(t, unstoredClaimDecisionLogMessage))
			fixture.assertRefusalWarned(t, proposal)
			row.persist.claimErr, row.persist.refusalErr = nil, nil
			receipt, err := fixture.broker.AcceptClaim(t.Context(), proposal)
			require.NoError(t, err)
			assert.Equal(t, row.isAccepted, receipt.Accepted, "the claim submitted again is decided")
			assert.NotEmpty(t, receipt.OID, "the decision submitted again is stored")
		})
	}
}

// TestChoreographyRefusalsOfDifferentClaimsDoNotAddUp: the store refusing
// the decision on one claim and, a span later, on another ends nothing: each
// claim's span starts at its own first refusal.
func TestChoreographyRefusalsOfDifferentClaimsDoNotAddUp(t *testing.T) {
	persist := &unstoredDecisionPersist{refusalErr: newUnstoredDecisionStoreRefusal()}
	fixture := newUnstoredDecisionFixture(t, persist, unstoredDecisionTemplate{})
	proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionStaleLedger)
	another := proposal
	another.ProposalID = unstoredDecisionOtherProposal

	first := fixture.submit(t.Context(), proposal)
	fixture.clock.Advance(refusedClaimDecisionSpan)
	second := fixture.submit(t.Context(), another)

	assert.False(t, isUnstoredClaimDecisionStop(first), "%v", first)
	assert.False(t, isUnstoredClaimDecisionStop(second), "%v", second)
	require.NoError(t, fixture.broker.fault)
	assert.Len(t, fixture.lines(t, refusedClaimDecisionLogMessage), 2, "each claim's first refusal is warned of")
	fixture.clock.Advance(refusedClaimDecisionSpan)
	fixture.assertStoppedAfter(t, fixture.submit(t.Context(), another), another)
}

// TestChoreographyRefusalAfterAReadyFrameIsJudged: a claim whose prepared
// input's ready frame was written, and whose refusal as not ready the store
// then refused, has that refusal judged: it is warned of and remembered, so
// that a refusal of the same claim a span later ends the run.
func TestChoreographyRefusalAfterAReadyFrameIsJudged(t *testing.T) {
	persist := &unstoredDecisionPersist{refusalErr: newUnstoredDecisionStoreRefusal()}
	fixture := newUnstoredDecisionFixture(t, persist,
		unstoredDecisionTemplate{isCompiled: true, isPrepared: true, preparedInput: unstoredDecisionPreparedInput})
	proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)

	_, err := fixture.broker.AcceptClaim(t.Context(), proposal)

	require.True(t, gitx.IsObjectStoreRefusal(err), "%v", err)
	assert.Equal(t, []string{ChoreographyRefusalNotReady}, persist.reasons)
	assert.True(t, fixture.broker.tasks["build"].frameReady, "the ready frame was written")
	fixture.assertRefusalWarned(t, proposal)
	fixture.clock.Advance(refusedClaimDecisionSpan)
	noted := fixture.broker.refusedDecisions.noteRefusal(proposal.Node, proposal.ProposalID)
	assert.False(t, noted.isFirst, "the refusal is remembered for the claim's next submission")
	assert.True(t, noted.isLasting, "a refusal a span later lasts")
}

// newRefusedClaimDecisions is a memory on its own clock.
func newRefusedClaimDecisions() (*refusedClaimDecisions, *clock.Mock) {
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: unstoredDecisionStart}})
	refused := &refusedClaimDecisions{}
	refused.init(mock)
	return refused, mock
}

// unstoredDecisionNode is the name of the index-th node of a rotation.
func unstoredDecisionNode(index int) string { return fmt.Sprintf("node-%d", index) }

// TestRefusedClaimDecisionsKeepEveryClaimStillSubmitted: more nodes than the
// memory holds, each submitting its refused claim in turn round after round,
// never push out a claim whose node still submits it: every remembered claim
// is first refused once and lasts after the span, and a node with no room is
// answered as a first refusal without pushing anyone out.
func TestRefusedClaimDecisionsKeepEveryClaimStillSubmitted(t *testing.T) {
	refused, mock := newRefusedClaimDecisions()
	nodes := refusedClaimDecisionMemory + 1
	round := refusedClaimDecisionSpan / unstoredDecisionRounds
	firsts := make(map[int]int)
	for range unstoredDecisionRounds {
		for index := range nodes {
			noted := refused.noteRefusal(unstoredDecisionNode(index), unstoredDecisionOtherProposal)
			if noted.isFirst {
				firsts[index]++
			}
		}
		mock.Advance(round)
	}

	assert.Len(t, refused.byNode, refusedClaimDecisionMemory, "the memory stays bounded")
	for index := range refusedClaimDecisionMemory {
		require.Equal(t, 1, firsts[index], "node %d's claim is first refused once", index)
		noted := refused.noteRefusal(unstoredDecisionNode(index), unstoredDecisionOtherProposal)
		require.True(t, noted.isLasting, "node %d's claim lasts after the span", index)
	}
	assert.Equal(t, unstoredDecisionRounds, firsts[refusedClaimDecisionMemory], "the node with no room is not remembered")
}

// TestRefusedClaimDecisionsMakeRoomOfAClaimNoLongerSubmitted: a full memory
// takes a new node's claim once the claim refused last the longest ago was
// last refused a span ago, so its node no longer submits it, and leaves only
// that claim out.
func TestRefusedClaimDecisionsMakeRoomOfAClaimNoLongerSubmitted(t *testing.T) {
	refused, mock := newRefusedClaimDecisions()
	refused.noteRefusal(unstoredDecisionNode(0), unstoredDecisionOtherProposal)
	mock.Advance(unstoredDecisionPoll)
	for index := 1; index < refusedClaimDecisionMemory; index++ {
		refused.noteRefusal(unstoredDecisionNode(index), unstoredDecisionOtherProposal)
	}
	mock.Advance(refusedClaimDecisionSpan - unstoredDecisionPoll)
	newcomer := unstoredDecisionNode(refusedClaimDecisionMemory)

	refused.noteRefusal(newcomer, unstoredDecisionOtherProposal)

	assert.Len(t, refused.byNode, refusedClaimDecisionMemory)
	assert.Contains(t, refused.byNode, newcomer, "the new claim is remembered")
	assert.NotContains(t, refused.byNode, unstoredDecisionNode(0), "the claim refused last the longest ago was left out")
	assert.Contains(t, refused.byNode, unstoredDecisionNode(1), "a claim refused less than a span ago stays")
}

// TestRefusedClaimDecisionsKeepOneClaimPerNode: a node's new proposal takes
// the place of its earlier one and starts its own span, and forgetting
// another proposal of the node leaves the remembered one.
func TestRefusedClaimDecisionsKeepOneClaimPerNode(t *testing.T) {
	refused, mock := newRefusedClaimDecisions()
	refused.noteRefusal(unstoredDecisionPeer, unstoredDecisionOtherProposal)
	mock.Advance(refusedClaimDecisionSpan)

	noted := refused.noteRefusal(unstoredDecisionPeer, unstoredDecisionReceiptOID)
	refused.forget(unstoredDecisionPeer, unstoredDecisionOtherProposal)

	assert.True(t, noted.isFirst, "the node's new proposal is first refused")
	assert.Len(t, refused.byNode, 1)
	mock.Advance(refusedClaimDecisionSpan)
	assert.True(t, refused.noteRefusal(unstoredDecisionPeer, unstoredDecisionReceiptOID).isLasting)
}

// TestChoreographyPassingRefusalEndsNothing: at every judged site, a store
// that refuses the decision on a claim for less than the span, while its node
// submits it again at the fastest poll, ends nothing; when the store takes
// writes again the claim submitted again ends nothing either, as on main.
func TestChoreographyPassingRefusalEndsNothing(t *testing.T) {
	for name := range unstoredDecisionJudgedSites() {
		for _, outage := range unstoredDecisionOutages {
			t.Run(fmt.Sprintf("%s for %s", name, outage), func(t *testing.T) {
				fixture, proposal := newUnstoredDecisionSiteFixture(t, unstoredDecisionJudgedSites()[name])
				persist := fixture.persist
				acceptance := persist.claimErr
				recovered := fixture.clock.Now().Add(outage)
				for fixture.clock.Now().Before(recovered) {
					err := fixture.submit(t.Context(), proposal)
					require.False(t, isUnstoredClaimDecisionStop(err), "%v", err)
					fixture.clock.Advance(unstoredDecisionPoll)
				}
				persist.refusalErr, persist.stopErr, persist.frameErr = nil, nil, nil
				if gitx.IsObjectStoreRefusal(acceptance) {
					persist.claimErr = nil
				}

				err := fixture.submit(t.Context(), proposal)

				assert.False(t, isUnstoredClaimDecisionStop(err), "%v", err)
				assert.False(t, isUnstoredClaimDecisionStop(fixture.broker.fault), "%v", fixture.broker.fault)
				assert.Empty(t, fixture.lines(t, unstoredClaimDecisionLogMessage), "the run goes on")
				assert.Len(t, fixture.lines(t, refusedClaimDecisionLogMessage), 1, "the refusal is warned of once")
			})
		}
	}
}

// TestChoreographyLastingRefusalStopsAtTheFirstSubmissionAfterTheSpan: a
// store that refuses the decision on a claim for good, while its node submits
// it again at the fastest poll, ends nothing before the span and ends the run
// at the first submission after it, warning of the first refusal once and
// noting every other refusal at debug.
func TestChoreographyLastingRefusalStopsAtTheFirstSubmissionAfterTheSpan(t *testing.T) {
	persist := &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal()}
	fixture := newUnstoredDecisionFixture(t, persist, unstoredDecisionTemplate{})
	proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)
	deadline := fixture.clock.Now().Add(refusedClaimDecisionSpan)
	submissions := 0
	for fixture.clock.Now().Before(deadline) {
		err := fixture.submit(t.Context(), proposal)
		require.False(t, isUnstoredClaimDecisionStop(err), "%v", err)
		submissions++
		fixture.clock.Advance(unstoredDecisionPoll)
	}

	err := fixture.submit(t.Context(), proposal)

	fixture.assertStoppedAfter(t, err, proposal)
	assert.Len(t, fixture.lines(t, refusedClaimDecisionLogMessage), 1, "the first refusal is warned of once")
	assert.Len(t, fixture.lines(t, repeatedClaimDecisionLogMessage), submissions, "every other refusal is noted")
}

// TestChoreographyFoundReceiptClearsTheRefusals: a claim whose decision the
// store refused, and whose receipt is then found, by the lookup after the
// span or by a submission the store took, starts over: the store refusing it
// again later is a first refusal, warned of, which ends nothing.
func TestChoreographyFoundReceiptClearsTheRefusals(t *testing.T) {
	for name, settle := range map[string]func(*unstoredDecisionFixture, ChoreographyClaimProposal){
		"the lookup after the span": func(f *unstoredDecisionFixture, p ChoreographyClaimProposal) {
			f.clock.Advance(refusedClaimDecisionSpan)
			f.persist.isFound = true
			_ = f.submit(context.Background(), p)
			f.persist.isFound = false
		},
		"a submission the store took": func(f *unstoredDecisionFixture, p ChoreographyClaimProposal) {
			f.persist.refusalErr = nil
			_ = f.submit(context.Background(), p)
			f.persist.refusalErr = newUnstoredDecisionStoreRefusal()
			f.clock.Advance(refusedClaimDecisionSpan)
		},
	} {
		t.Run(name, func(t *testing.T) {
			persist := &unstoredDecisionPersist{refusalErr: newUnstoredDecisionStoreRefusal()}
			fixture := newUnstoredDecisionFixture(t, persist, unstoredDecisionTemplate{})
			proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionStaleLedger)
			_ = fixture.submit(t.Context(), proposal)

			settle(fixture, proposal)
			err := fixture.submit(t.Context(), proposal)

			assert.False(t, isUnstoredClaimDecisionStop(err), "%v", err)
			require.NoError(t, fixture.broker.fault)
			assert.Len(t, fixture.lines(t, refusedClaimDecisionLogMessage), 2, "the refusal after the receipt is a first one")
		})
	}
}

// TestChoreographyRotatingRefusedClaimsWarnOncePerClaim: claims of many
// nodes in turn, each refused round after round, are each warned of once and
// noted at debug after.
func TestChoreographyRotatingRefusedClaimsWarnOncePerClaim(t *testing.T) {
	fixture := newUnstoredDecisionFixture(t, &unstoredDecisionPersist{}, unstoredDecisionTemplate{})
	proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionStaleLedger)
	claims := make([]ChoreographyClaimProposal, unstoredDecisionRounds)
	for index := range claims {
		claims[index] = proposal
		claims[index].Node = unstoredDecisionNode(index)
	}
	round := refusedClaimDecisionSpan / unstoredDecisionRounds
	fixture.broker.mu.Lock()
	for range unstoredDecisionRounds {
		for _, claim := range claims {
			fixture.broker.noteClaimDecisionRefusalLocked(claim, newUnstoredDecisionStoreRefusal())
		}
		fixture.clock.Advance(round)
	}
	fixture.broker.mu.Unlock()

	assert.Len(t, fixture.lines(t, refusedClaimDecisionLogMessage), len(claims), "each claim is warned of once")
	assert.Len(t, fixture.lines(t, repeatedClaimDecisionLogMessage), len(claims)*(unstoredDecisionRounds-1))
}

// TestFirstNodesOwnClaimWithoutReceiptStopsTheRun: the first node's own
// claim whose decision write failed, while the receipt lookup finds no
// decision, ends with the no durable receipt error at once.
func TestFirstNodesOwnClaimWithoutReceiptStopsTheRun(t *testing.T) {
	persist := &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal()}
	fixture := newUnstoredDecisionFixture(t, persist, unstoredDecisionTemplate{})
	proposal := fixture.proposal(t, unstoredDecisionFirstNode, unstoredDecisionLedgerHead)

	_, err := acceptFirstLocalClaim(t.Context(), fixture.broker, proposal)

	require.ErrorIs(t, err, persist.claimErr)
	assert.Contains(t, err.Error(), fmt.Sprintf("first-local claim for task %q %s", proposal.Task, unstoredDecisionStopText))
	assert.Equal(t, 1, persist.claimCalls, "the claim was written once")
}

// TestFirstNodesOwnClaimWhoseLookupFailsSaysSo: the first node's own claim
// whose decision write failed, while the receipt lookup cannot answer, ends
// with the failed lookup's error at once, not as a written claim.
func TestFirstNodesOwnClaimWhoseLookupFailsSaysSo(t *testing.T) {
	lookupErr := errors.New("listing failed")
	persist := &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal(), lookupErr: lookupErr}
	fixture := newUnstoredDecisionFixture(t, persist, unstoredDecisionTemplate{})
	proposal := fixture.proposal(t, unstoredDecisionFirstNode, unstoredDecisionLedgerHead)

	_, err := acceptFirstLocalClaim(t.Context(), fixture.broker, proposal)

	require.ErrorIs(t, err, persist.claimErr)
	require.ErrorIs(t, err, lookupErr)
	assert.Contains(t, err.Error(), fmt.Sprintf("first-local claim for task %q has no verified receipt because lookup failed",
		proposal.Task))
	assert.Equal(t, 1, persist.claimCalls, "the claim was written once")
}
