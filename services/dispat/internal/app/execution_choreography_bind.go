package app

import (
	"context"
	"fmt"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const fatalChoreographyBindingLogMessage = "signed compiled task binding failed"

type choreographyBindOptions struct {
	Coordinator         *execution.Coordinator
	ReturnChannel       *runReturnChannel
	Tasks               []execution.ChoreographyTaskSpec
	Templates           []execution.ChoreographyCompiledTemplate
	PackagePolicies     []execution.ChoreographyPackagePolicy
	SemanticGraphDigest string
	Budgets             []execution.ChoreographyRuntimeBudget
	OutcomePolicy       execution.ChoreographyOutcomePolicyx
	// ResolveBindingsFactory starts from the exact signed ledger root after
	// complete graph publication. It may replay accepted results on demand.
	ResolveBindingsFactory func(*execution.GitChoreographyPersist, string) (
		func(context.Context, string, string) (execution.ChoreographyTaskBindings, error), error)
}

// initializeAndBindChoreography is the first-node handoff after preflight.
// It publishes the one canonical task/ledger batch, settles exact readback,
// then gives the HTTPS return handler a broker. Before the last step every
// task request receives a bounded refusal, so no frame can race an inert ref.
func (a *App) initializeAndBindChoreography(ctx context.Context,
	opts choreographyBindOptions) (*execution.FirstNodeBroker, error) {
	c := opts.Coordinator
	if c == nil || opts.ReturnChannel == nil || a.returnJournal == nil ||
		len(opts.Tasks) == choreographyNoEntriesCount || len(opts.Budgets) == choreographyNoEntriesCount {
		return nil, fmt.Errorf(choreographyIncompleteRuntimeErrorText)
	}
	// Before broker attachment, a failed initial batch can have an ambiguous
	// remote effect. The active run locator stays until exact reconciliation or
	// a bound broker has durably stopped and sealed all accepted attempts.
	a.choreographyRetained = choreographyRetainedRunState
	initializationStarted := time.Now()
	initialized, err := c.InitializeChoreographyTasks(ctx, execution.ChoreographyInitialization{
		BootstrapOID: c.BootstrapOID, Tasks: opts.Tasks, Templates: opts.Templates,
		PackagePolicies: opts.PackagePolicies, SemanticGraphDigest: opts.SemanticGraphDigest,
		Budgets: opts.Budgets,
		OnPreparedLedger: func(ledger execution.ChoreographyLedgerReservation) error {
			return a.returnJournal.recordLedgerRoot(ledger.OID)
		},
	})
	if err != nil {
		return nil, taskInitializationFailure(err)
	}
	a.logChoreographyGraphInitialized(c, initialized.Tasks, time.Since(initializationStarted))
	if err := c.RegisterCompiledChoreographyResults(initialized.Templates); err != nil {
		return nil, err
	}
	mailbox, err := c.ChoreographyMailbox()
	if err != nil {
		return nil, err
	}
	verifyFirst, err := a.choreographyFirstCheck(c, initialized.Ledger.OID)
	if err != nil {
		return nil, err
	}
	persist, err := execution.NewGitChoreographyPersist(execution.GitChoreographyOptions{
		Binding: execution.ChoreographyRunBinding{Run: c.Run, Generation: c.Generation,
			PlanDigest: c.PlanDigest, GraphDigest: c.GraphDigest},
		Mailbox: mailbox, VerifyFirst: verifyFirst,
		VerifyResult: c.VerifyChoreographyResult, MaxPackBytes: c.Limits.MaxPackBytes,
		Ledger: initialized.Ledger, BootstrapOID: c.BootstrapOID,
		InitializationCompleteOID: initialized.InitializationCompleteOID,
		GraphRootOID:              c.GraphRootOID, Templates: initialized.Templates,
		ReturnEndpoint: c.ReturnEndpoint, ReturnCertSHA256: c.ReturnCertSHA256,
		JoinPolicy: c.JoinPolicy, AlgorithmVersion: c.AlgorithmVersion,
		Tasks: initialized.Tasks, OnRefAdvance: c.ChoreographyRefAdvanced,
		IsLedgerWriter:    true,
		BootstrapProtocol: c.BootstrapProtocol(),
	})
	if err != nil {
		return nil, err
	}
	if opts.ResolveBindingsFactory == nil {
		return nil, fmt.Errorf(choreographyMissingInputResolverErrorText)
	}
	resolveBindings, err := opts.ResolveBindingsFactory(persist, initialized.Ledger.OID)
	if err != nil {
		return nil, err
	}
	nodeCapacity := make(map[string]int)
	for _, node := range c.ChoreographyNodes() {
		if node.Name == choreographyAbsentIdentityText || node.Capacity <= choreographyNoCapacityCount || node.AuthorityID == choreographyAbsentIdentityText {
			return nil, fmt.Errorf(choreographyMissingNodeSlotAuthorityErrorText)
		}
		nodeCapacity[node.Name] = node.Capacity
	}
	budgets := make(map[string]int, len(opts.Budgets))
	for _, budget := range opts.Budgets {
		if budget.Name == choreographyAbsentIdentityText || budget.Capacity <= choreographyNoCapacityCount {
			return nil, fmt.Errorf(choreographyInvalidRetainedBudgetErrorText)
		}
		budgets[budget.Name] = budget.Capacity
	}
	repositoryByTask := make(map[string]string, len(opts.Templates))
	for _, template := range opts.Templates {
		if template.Package != nil {
			repositoryByTask[template.Task] = template.Package.Repository
		}
	}
	broker, err := execution.NewFirstNodeBroker(execution.FirstNodeBrokerOptions{
		Binding: execution.ChoreographyRunBinding{Run: c.Run, Generation: c.Generation,
			PlanDigest: c.PlanDigest, GraphDigest: c.GraphDigest},
		GraphRootOID: c.GraphRootOID, InitialMembershipEpochOID: initialized.InitializationCompleteOID,
		JoinPolicy: c.JoinPolicy,
		FirstNode:  c.Local.Name,
		Tasks:      initialized.Tasks, Templates: initialized.Templates,
		Members: c.ChoreographyNodes(), NodeCapacity: nodeCapacity, Budgets: budgets,
		ClaimsAhead:     c.IsClaimAheadEnabled(),
		ResolveBindings: resolveBindings,
		OnFatalBinding: func(bindingErr error) {
			logbridge.FromZerolog(c.Log).Error(fatalChoreographyBindingLogMessage,
				logger.Err(bindingErr),
			)
		},
		OnClaimAccepted: func(spec execution.ChoreographyTaskSpec,
			bindings execution.ChoreographyTaskBindings) {
			c.CacheAcceptedChoreographyBuildSnapshot(spec, bindings, repositoryByTask[spec.Task])
		},
		ValidateJoinReport: c.CheckChoreographyJoinReport,
		OutcomePolicy:      opts.OutcomePolicy, Persist: persist,
		CancelResponseDuration: c.Timeouts.Cancel,
		DecisionDuration:       c.Timeouts.Decision,
		Clock:                  a.clk,
		Log:                    a.log,
	})
	if err != nil {
		return nil, err
	}
	if err := a.returnJournal.armChoreographyAdmission(); err != nil {
		return nil, err
	}
	if err := c.AttachChoreography(ctx, persist, broker); err != nil {
		return nil, err
	}
	a.choreographyBound = choreographyBoundRuntimeState
	if err := a.bindTaskReturnHandler(c, broker, opts.ReturnChannel); err != nil {
		return nil, err
	}
	a.logChoreographyRunStarted(c)
	return broker, nil
}
