// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	schedulingRecoveryProvider = "provider"
	schedulingRecoveryConsumer = "consumer"
	schedulingRecoveryNode     = "worker"
	schedulingRecoveryFinish   = "provider:build"
	schedulingRecoveryNext     = "consumer:build"
)

func TestSweepPackagePolicyRetainsItsFirstOutcomeAndSelectsTheNextTask(t *testing.T) {
	provider := ChoreographyPackagePolicy{Package: schedulingRecoveryProvider, Mode: KindRun, OnError: packagePolicySkipOnError}
	consumer := ChoreographyPackagePolicy{Package: schedulingRecoveryConsumer, Mode: KindRun, OnError: packagePolicyContinueOnError,
		Direct: []string{schedulingRecoveryProvider}}
	evaluator, err := NewChoreographyPackageOutcomeEvaluator([]ChoreographyPackagePolicy{provider, provider})
	require.ErrorContains(t, err, schedulingRecoveryProvider)
	require.Nil(t, evaluator)
	evaluator, err = NewChoreographyPackageOutcomeEvaluator([]ChoreographyPackagePolicy{provider, consumer})
	require.NoError(t, err)
	require.ErrorContains(t, evaluator.ApplyOutcome("other-package", packagePolicyFailedOutcome), "is absent")
	require.ErrorContains(t, evaluator.ApplyOutcome(schedulingRecoveryProvider, "unfinished"), "invalid outcome")
	require.Empty(t, evaluator.outcomes)
	require.NoError(t, evaluator.ApplyOutcome(schedulingRecoveryProvider, packagePolicyFailedOutcome))
	require.ErrorContains(t, evaluator.ApplyOutcome(schedulingRecoveryProvider, packagePolicyPublishedOutcome), "changed settled outcome")
	require.Equal(t, packagePolicyFailedOutcome, evaluator.outcomes[schedulingRecoveryProvider])

	tasks := []ChoreographyTaskSpec{{Task: schedulingRecoveryNext, Package: schedulingRecoveryConsumer, Kind: KindRun,
		Weight: 1, EligibleNodes: []string{schedulingRecoveryNode}}}
	opts := ChoreographyFrontierOptions{Binding: brokerErrorsBinding(), Node: schedulingRecoveryNode, Tasks: tasks}
	invalid := consumer
	invalid.OnError = "unfinished"
	broken, err := NewChoreographyPackageOutcomeEvaluator([]ChoreographyPackagePolicy{provider, invalid})
	require.NoError(t, err)
	frontier, err := NewChoreographyFrontier(opts)
	require.NoError(t, err)
	require.NoError(t, frontier.AttachOutcomePolicy(broken))
	task, found, err := frontier.SelectReady()
	require.ErrorContains(t, err, schedulingRecoveryConsumer)
	require.Zero(t, task)
	require.False(t, found)
	_, _, err = frontier.SelectReady()
	require.EqualError(t, err, frontierQuarantinedError)

	frontier, err = NewChoreographyFrontier(opts)
	require.NoError(t, err)
	require.NoError(t, frontier.AttachOutcomePolicy(evaluator))
	task, found, err = frontier.SelectReady()
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, schedulingRecoveryNext, task.Spec.Task)
}

type schedulingRecoveryPolicy struct {
	brokerErrorsPolicy
}

func (p *schedulingRecoveryPolicy) ShouldSkip(pkg string) (bool, string, error) {
	return pkg == schedulingRecoveryProvider, "failed-input", nil
}

func TestVirtualPackagesDoNotReleaseConsumersWhenOutcomeRecordingFails(t *testing.T) {
	const root = "unowned-root"
	const provider = "provider:virtual"
	const bridge = "provider:bridge"
	fault := errors.New("virtual package outcome could not be recorded")
	policy := &schedulingRecoveryPolicy{brokerErrorsPolicy: brokerErrorsPolicy{applyErr: fault}}
	frontierTasks := []ChoreographyTaskSpec{
		{Task: root, Virtual: true},
		{Task: provider, Virtual: true, Package: schedulingRecoveryProvider, Predecessors: []string{root}},
		{Task: bridge, Virtual: true, Package: schedulingRecoveryProvider, Predecessors: []string{provider}},
		{Task: schedulingRecoveryNext, Package: schedulingRecoveryConsumer, Weight: 1,
			EligibleNodes: []string{schedulingRecoveryNode}, Predecessors: []string{bridge}},
	}
	opts := ChoreographyFrontierOptions{Binding: brokerErrorsBinding(), Node: schedulingRecoveryNode, Tasks: frontierTasks}
	frontier, err := NewChoreographyFrontier(opts)
	require.NoError(t, err)
	require.Equal(t, frontierTerminal, frontier.tasks[root].state)
	require.NotEqual(t, frontierTerminal, frontier.tasks[provider].state)

	require.ErrorIs(t, frontier.AttachOutcomePolicy(policy), fault)
	require.Equal(t, 1, frontier.tasks[schedulingRecoveryNext].remaining)
	require.Empty(t, frontier.packageStatus)
	_, found, err := frontier.SelectReady()
	require.EqualError(t, err, frontierQuarantinedError)
	require.False(t, found)

	brokerOpts := brokerErrorsOptions(t, &brokerErrorsPersist{}, policy)
	brokerOpts.Tasks = append(brokerOpts.Tasks, frontierTasks[1])
	brokerOpts.Tasks[len(brokerOpts.Tasks)-1].Predecessors = nil
	broker, err := NewFirstNodeBroker(brokerOpts)
	require.ErrorIs(t, err, fault)
	require.Nil(t, broker)

	policy.applyErr = nil
	broker, err = NewFirstNodeBroker(brokerOpts)
	require.NoError(t, err)
	require.Equal(t, packagePolicySkippedOutcome, broker.packageState[schedulingRecoveryProvider])
	policyTasks := []ChoreographyTaskSpec{
		{Task: "after-publish", Virtual: true, Package: schedulingRecoveryProvider},
		{Task: "ready-independent", Predecessors: []string{"after-publish"}},
	}
	broker.tasks[policyTasks[0].Task] = &indexedChoreographyTask{spec: policyTasks[0], children: []string{policyTasks[1].Task}}
	broker.tasks[policyTasks[1].Task] = &indexedChoreographyTask{spec: policyTasks[1], remaining: 1}
	broker.completeVirtual(broker.tasks[policyTasks[0].Task])
	require.False(t, broker.tasks[policyTasks[0].Task].succeeded)
	require.Zero(t, broker.tasks[policyTasks[1].Task].remaining)
}

func TestContinuationSelectionCanBeReturnedWithoutSkippingOtherReadyWork(t *testing.T) {
	finish := ChoreographyTaskSpec{Task: schedulingRecoveryFinish, Package: schedulingRecoveryProvider, Kind: KindBuild,
		ReservationOID: "provider-tip", Weight: 1, EligibleNodes: []string{schedulingRecoveryNode}}
	next := ChoreographyTaskSpec{Task: schedulingRecoveryNext, Package: schedulingRecoveryConsumer, Kind: KindBuild,
		ReservationOID: "consumer-tip", Weight: 1, Predecessors: []string{finish.Task}, EligibleNodes: []string{schedulingRecoveryNode}}
	opts := ChoreographyFrontierOptions{Binding: brokerErrorsBinding(),
		Node: schedulingRecoveryNode, Tasks: []ChoreographyTaskSpec{finish, next}}
	frontier, err := NewChoreographyFrontier(opts)
	require.NoError(t, err)
	frontier.graphRootOID = "root"
	frontier.initialized, frontier.started = true, true
	require.NoError(t, frontier.AttachOutcomePolicy(&brokerErrorsPolicy{}))

	pick, sole, found := frontier.ContinuationTarget(finish.Task, func(string) bool { return true })
	require.True(t, found)
	require.True(t, sole)
	require.Equal(t, next.Task, pick)
	require.Empty(t, frontier.ContinuationTipOID("finished-somewhere-else"))
	require.Equal(t, next.ReservationOID, frontier.ContinuationTipOID(pick))
	selected, err := frontier.SelectContinuation(pick)
	require.NoError(t, err)
	require.Equal(t, next.Task, selected.Spec.Task)
	require.Equal(t, 1, selected.Attempt)
	again, err := frontier.SelectContinuation(pick)
	require.EqualError(t, err, frontierContinuationStateError)
	require.Zero(t, again)

	frontier.ReturnContinuation("finished-somewhere-else")
	frontier.ReturnContinuation(pick)
	require.Zero(t, frontier.tasks[pick].putBackCount)
	// A continuation may reserve its target before the last predecessor
	// settles. Moving it to the front cannot grant it before that edge clears.
	_, err = frontier.SelectContinuation(pick)
	require.NoError(t, err)
	require.NoError(t, frontier.RequeueStaleNext(pick))
	require.Equal(t, pick, frontier.ready[0])
	require.Zero(t, frontier.tasks[pick].putBackCount)
	require.Equal(t, 1, frontier.tasks[pick].remaining)
	selected, found, err = frontier.SelectReady()
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, finish.Task, selected.Spec.Task)

}

func TestPreparedDiscoveryRecoversWithoutDiscardingAnyConsumer(t *testing.T) {
	const data = "data"
	const shared = "workspace"
	const later = "zeta"
	const other = "alpha"
	pkg := &model.Package{Name: data, BuildWeight: 1, Space: &model.Space{}}
	frame := &PreparedProvider{Request: release.StageRequest{Release: &plan.Release{Pkg: pkg}}}
	stages := []release.ReservationStage{
		{Release: &plan.Release{Pkg: &model.Package{Name: later}}, Descriptor: release.Stage{Name: "test", Inputs: release.InputsProviderOutputs}},
		{Release: &plan.Release{Pkg: &model.Package{Name: other}}, Descriptor: release.Stage{Name: "test", Inputs: release.InputsProviderOutputs}},
		{Release: &plan.Release{Pkg: &model.Package{Name: other}}, Descriptor: release.Stage{Name: "build", Inputs: release.InputsProviderOutputs}},
	}
	fault := errors.New("provider plan unavailable")
	var status string
	discovery := ChoreographyPreparedDiscovery{
		Inputs: func(consumer string) []InputPackage {
			switch consumer {
			case other, later:
				return []InputPackage{{Package: data, IsPrepared: true}, {Package: shared, IsPrepared: true}}
			case shared:
				return []InputPackage{{Package: data, IsPrepared: true}}
			}
			return nil
		},
		Prepare: func(pkg string) (*PreparedProvider, error) {
			if pkg == data {
				return frame, nil
			}
			switch status {
			case "offline":
				return nil, fault
			case "incomplete":
				return &PreparedProvider{}, nil
			default:
				return &PreparedProvider{Request: release.StageRequest{Release: &plan.Release{
					Pkg: &model.Package{Name: shared, BuildWeight: 1, Space: &model.Space{}},
				}}}, nil
			}
		},
	}
	status = "offline"
	tasks, err := DiscoverChoreographyPreparedTasks(stages, discovery)
	require.ErrorIs(t, err, fault)
	require.Empty(t, tasks)
	status = "incomplete"
	tasks, err = DiscoverChoreographyPreparedTasks(stages, discovery)
	require.EqualError(t, err, fmt.Sprintf(choreographyPreparedMissingPackageFormat, shared))
	require.Empty(t, tasks)

	status = "ready"
	tasks, err = DiscoverChoreographyPreparedTasks(stages, discovery)
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	require.Equal(t, data, tasks[0].Package)
	require.Equal(t, []ChoreographyPreparedConsumer{{Task: formatPrepareTask(shared)}, {Package: other, Stage: "build"},
		{Package: other, Stage: "test"}, {Package: later, Stage: "test"}}, tasks[0].Consumers)
	require.Equal(t, shared, tasks[1].Package)
	require.Equal(t, tasks[0].Consumers[1:], tasks[1].Consumers)
}
