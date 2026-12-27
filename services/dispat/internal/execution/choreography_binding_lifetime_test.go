// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	bindingLifetimeProducer = "assets:build"
	bindingLifetimeConsumer = "client:build"
	bindingLifetimeGate     = "client:gate"
	bindingLifetimeAsset    = "ASSET"
	bindingLifetimeReceipt  = "provider-receipt"
	bindingLifetimeResult   = "provider-result"
	bindingLifetimeTerminal = "provider-terminal"
)

func TestBindingCacheTemporarySettlementLeavesCommittedStateUntouched(t *testing.T) {
	terminal := ChoreographyEvent{Sequence: 1, LedgerOID: "terminal-ledger", Kind: ChoreographyTerminal,
		Task: bindingLifetimeProducer, Package: "assets", TaskOID: bindingLifetimeTerminal, Attempt: 1,
		Succeeded: true, ResultReceiptOID: bindingLifetimeReceipt, OutputOID: bindingLifetimeResult}
	reader := &bindingCacheEventReader{events: []ChoreographyEvent{
		terminal, {Sequence: 2, LedgerOID: "frame-ledger", Kind: ChoreographyFrameReady,
			Task: bindingLifetimeConsumer, PreparedInputOID: "client-prepared"},
	}}
	cache, err := NewChoreographyBindingCache(ChoreographyBindingCacheOptions{
		Binding: brokerErrorsBinding(), LedgerRootOID: "root", Reader: reader,
		Mailbox: &GitMailbox{}, MaxDocumentBytes: 1 << 20,
		Tasks: []ChoreographyTaskSpec{
			{Task: bindingLifetimeProducer, Package: "assets", Kind: KindBuild},
			{Task: bindingLifetimeConsumer, Package: "client", Predecessors: []string{bindingLifetimeProducer}},
		},
		OutputContexts:        map[string]ChoreographyBindingOutputContext{bindingLifetimeProducer: {Package: "assets"}},
		OutcomePackagesByTask: map[string][]string{bindingLifetimeConsumer: {"assets"}},
		Accumulate:            func(_ string, _ map[string][]plan.Output, own []plan.Output) ([]plan.Output, error) { return own, nil },
	})
	require.NoError(t, err)
	cache.accepted[bindingLifetimeReceipt] = choreographyAcceptedBindingResult{
		oid: bindingLifetimeResult, result: Result{Exports: []ExportedValue{{Name: bindingLifetimeAsset, Value: "approved"}}},
	}

	settlement := ChoreographyEvent{Kind: ChoreographyTaskPackageSettled,
		Task: terminal.Task, Package: terminal.Package, TaskOID: terminal.TaskOID, PriorTaskOID: terminal.TaskOID, Attempt: terminal.Attempt}
	badSettlement := settlement
	badSettlement.PriorTaskOID = "different-terminal"
	badSettlement.PackageOutcome = "failed"
	state, err := cache.State(withChoreographyPendingSettlement(t.Context(), badSettlement), bindingLifetimeConsumer)
	require.EqualError(t, err, choreographyBindingTaskSettlementPredecessorError)
	require.Zero(t, state)
	require.Empty(t, cache.outcomes)

	state, err = cache.State(withChoreographyPendingSettlement(t.Context(), settlement), bindingLifetimeConsumer)
	require.NoError(t, err)
	require.Equal(t, "client-prepared", state.PreparedInputOID)
	require.Equal(t, []plan.Output{{Name: bindingLifetimeAsset, Value: "approved"}},
		state.PredecessorOutputs[bindingLifetimeProducer])
	state.PredecessorOutputs[bindingLifetimeProducer][0].Value = "edited by caller"
	state, err = cache.State(t.Context(), bindingLifetimeConsumer)
	require.ErrorContains(t, err, "no signed logical finality")
	require.Zero(t, state)

	settlement.Sequence, settlement.LedgerOID = 3, "settlement-ledger"
	reader.events = append(reader.events, settlement)
	state, err = cache.State(t.Context(), bindingLifetimeConsumer)
	require.NoError(t, err)
	require.Equal(t, []plan.Output{{Name: bindingLifetimeAsset, Value: "approved"}},
		state.PredecessorOutputs[bindingLifetimeProducer])

	reader.events = append(reader.events, ChoreographyEvent{Sequence: 4, LedgerOID: "invalidation-ledger",
		Kind: ChoreographyInputInvalidation, AffectedTasks: []string{bindingLifetimeConsumer}})
	state, err = cache.State(t.Context(), bindingLifetimeConsumer)
	require.NoError(t, err)
	require.Empty(t, state.PreparedInputOID)
	require.Equal(t, []string{bindingLifetimeResult}, state.PredecessorTaskOIDs)
	require.Equal(t, []plan.Output{{Name: bindingLifetimeAsset, Value: "approved"}},
		state.PredecessorOutputs[bindingLifetimeProducer])
}

func TestBindingCacheRetriesProjectionThroughVirtualDependencies(t *testing.T) {
	reader := &bindingCacheEventReader{}
	provider := ChoreographyTaskSpec{Task: bindingLifetimeProducer, Kind: KindBuild}
	gate := ChoreographyTaskSpec{Task: bindingLifetimeGate, Virtual: true, Predecessors: []string{provider.Task}}
	consumer := ChoreographyTaskSpec{Task: bindingLifetimeConsumer, Predecessors: []string{gate.Task}}
	fault := errors.New("provider output projection unavailable")
	var calls int
	cache, err := NewChoreographyBindingCache(ChoreographyBindingCacheOptions{
		Binding: brokerErrorsBinding(), LedgerRootOID: "root", Reader: reader, Mailbox: &GitMailbox{},
		MaxDocumentBytes: 1 << 20, Tasks: []ChoreographyTaskSpec{provider, gate, consumer},
		Accumulate: func(task string, _ map[string][]plan.Output, _ []plan.Output) ([]plan.Output, error) {
			require.Equal(t, provider.Task, task)
			calls++
			if calls == 1 {
				return nil, fault
			}
			return []plan.Output{{Name: bindingLifetimeAsset, Value: "ready"}}, nil
		},
	})
	require.NoError(t, err)
	got, err := cache.State(t.Context(), consumer.Task)
	require.ErrorContains(t, err, provider.Task)
	require.Zero(t, got)
	require.Zero(t, calls)

	reader.events = append(reader.events, ChoreographyEvent{Sequence: 1, LedgerOID: "terminal-ledger",
		Kind: ChoreographyTerminal, Task: provider.Task, TaskOID: bindingLifetimeTerminal, Succeeded: true})
	got, err = cache.State(t.Context(), consumer.Task)
	require.ErrorIs(t, err, fault)
	require.Zero(t, got)
	require.Empty(t, cache.outputMemo)

	got, err = cache.State(t.Context(), consumer.Task)
	require.NoError(t, err)
	require.Contains(t, got.PredecessorOutputs, gate.Task)
	require.Len(t, got.PredecessorTaskOIDs, 1)
	require.Empty(t, got.PredecessorTaskOIDs[0], "a virtual dependency has no materialized task result")
	require.Equal(t, []plan.Output{{Name: bindingLifetimeAsset, Value: "ready"}}, cache.outputMemo[provider.Task])
	again, err := cache.State(t.Context(), consumer.Task)
	require.NoError(t, err)
	require.Equal(t, got, again)
	require.Equal(t, 2, calls)
}

func TestBindingCacheRecoversAfterOutputContextsAreRestored(t *testing.T) {
	ctx := t.Context()
	reader := &bindingCacheEventReader{events: []ChoreographyEvent{{
		Sequence: 1, LedgerOID: "output-ledger", Kind: ChoreographyTerminal,
		Task: bindingLifetimeProducer, TaskOID: bindingLifetimeTerminal, Succeeded: true,
		ResultReceiptOID: bindingLifetimeReceipt, OutputOID: bindingLifetimeResult,
	}}}
	root := t.TempDir()
	cache, err := NewChoreographyBindingCache(ChoreographyBindingCacheOptions{
		Binding: brokerErrorsBinding(), LedgerRootOID: "root", Reader: reader, Mailbox: &GitMailbox{},
		MaxDocumentBytes: 1 << 20, Tasks: []ChoreographyTaskSpec{
			{Task: bindingLifetimeProducer, Package: "assets", Kind: KindBuild},
			{Task: bindingLifetimeConsumer, Package: "client", Predecessors: []string{bindingLifetimeProducer}},
		},
		Accumulate:     func(_ string, _ map[string][]plan.Output, own []plan.Output) ([]plan.Output, error) { return own, nil },
		OutputContexts: make(map[string]ChoreographyBindingOutputContext),
	})
	require.NoError(t, err)
	signed := ExportedValue{Name: bindingLifetimeAsset, Source: bindingLifetimeProducer,
		DeclaredPath: &ExportedDeclaredPath{Package: "assets", Root: "dist", Relative: "artifact.bin"}}
	cache.accepted[bindingLifetimeReceipt] = choreographyAcceptedBindingResult{oid: bindingLifetimeResult,
		result: Result{Header: Header{Protocol: ChoreographyProtocolVersion}, Exports: []ExportedValue{signed},
			Outputs: &OutputManifest{Digest: "artifact-digest"}}}
	state, err := cache.State(ctx, bindingLifetimeConsumer)
	require.ErrorContains(t, err, bindingLifetimeAsset)
	require.Zero(t, state)
	require.Empty(t, cache.outputMemo)

	cache.opts.OutputContexts[bindingLifetimeProducer] = ChoreographyBindingOutputContext{
		Package: "assets", SourceRoot: root, Roots: []string{"wrong-root"},
	}
	state, err = cache.State(ctx, bindingLifetimeConsumer)
	require.ErrorContains(t, err, bindingLifetimeAsset)
	require.Zero(t, state)
	require.Empty(t, cache.outputMemo)

	cache.opts.OutputContexts[bindingLifetimeProducer] = ChoreographyBindingOutputContext{
		Package: "assets", SourceRoot: root, Roots: []string{"dist"},
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	require.NoError(t, err)
	output := plan.Output{Name: bindingLifetimeAsset, Value: filepath.Join(resolvedRoot, "dist", "artifact.bin"),
		Source: bindingLifetimeProducer}
	state, err = cache.State(ctx, bindingLifetimeConsumer)
	require.NoError(t, err)
	require.Equal(t, []plan.Output{output}, state.PredecessorOutputs[bindingLifetimeProducer])
	require.Equal(t, signed, state.VerifiedCarriedExports[output].Signed)
	require.Equal(t, bindingLifetimeResult, state.VerifiedCarriedExports[output].Output.ResultOID)
	require.Equal(t, []ExportedValue{signed}, cache.accepted[bindingLifetimeReceipt].result.Exports)
}

func TestBindingImportFailureLeavesEveryDestinationAvailableForRetry(t *testing.T) {
	var bindings ChoreographyTaskBindings
	imported, seen := make(map[string]bool), make(map[choreographyInputDestination]bool)
	input := AssignmentInput{Task: bindingLifetimeProducer, Package: "assets",
		Commit: bindingLifetimeResult, Digest: "manifest", Path: "client/source"}
	fault := errors.New("local object import rejected")
	var attempts int
	sourceDir, err := filepath.Abs(t.TempDir())
	require.NoError(t, err)
	options := choreographyVerifiedInputAppend{Bindings: &bindings, Input: input,
		Imported: imported, Seen: seen, SourceDir: sourceDir,
		ImportCommit: func(_ context.Context, source, object string) error {
			require.Equal(t, sourceDir, source)
			require.Equal(t, bindingLifetimeResult, object)
			attempts++
			if attempts == 1 {
				return fault
			}
			return nil
		},
	}
	require.ErrorIs(t, appendVerifiedChoreographyInput(t.Context(), options), fault)
	require.Empty(t, bindings.Inputs)
	require.Empty(t, imported)
	require.Empty(t, seen)

	require.NoError(t, appendVerifiedChoreographyInput(t.Context(), options))
	options.Input.Path = "client/test"
	require.NoError(t, appendVerifiedChoreographyInput(t.Context(), options))
	require.NoError(t, appendVerifiedChoreographyInput(t.Context(), options))
	require.Equal(t, 2, attempts)
	require.Equal(t, []AssignmentInput{input, options.Input}, bindings.Inputs)
}
