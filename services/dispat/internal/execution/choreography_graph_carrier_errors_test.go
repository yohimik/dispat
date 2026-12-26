// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	graphCarrierErrorsLimitBytes = 1 << 20
	graphCarrierErrorsTinyLimit  = 1
	graphCarrierErrorsOther      = "graph-carrier-errors-other"
)

func TestGraphCarrierErrorsValidationNamesTheBrokenRule(t *testing.T) {
	f := newGraphCarrierFixture(t, false)
	rows := []struct {
		name   string
		mutate func(*ChoreographyGraphCarrier)
		want   string
	}{
		{name: "no tasks", mutate: func(c *ChoreographyGraphCarrier) { c.Tasks = nil }, want: graphCarrierIncompleteErrorMessage},
		{name: "repeated task", mutate: func(c *ChoreographyGraphCarrier) { c.Tasks = append(c.Tasks, c.Tasks[0]) },
			want: "execution: compiled graph carrier repeats task \"core:build\""},
		{name: "task on another branch", mutate: func(c *ChoreographyGraphCarrier) {
			c.Tasks = []ChoreographyTaskSpec{c.Tasks[0]}
			c.Tasks[0].Branch = graphCarrierErrorsOther
		}, want: "execution: compiled task \"core:build\" lacks its exact root or template"},
		{name: "virtual task with a branch", mutate: func(c *ChoreographyGraphCarrier) {
			c.Tasks = append([]ChoreographyTaskSpec{}, c.Tasks[0],
				ChoreographyTaskSpec{Task: "gate", Virtual: true, Branch: graphCarrierErrorsOther})
		}, want: "execution: virtual task \"gate\" has executable state"},
		{name: "manifest digest", mutate: func(c *ChoreographyGraphCarrier) { c.ManifestDigest = graphCarrierErrorsOther },
			want: graphCarrierManifestMismatchErrorMessage},
		{name: "graph digest outside the descriptor", mutate: func(c *ChoreographyGraphCarrier) {
			c.GraphDigest = graphCarrierErrorsOther
			logical, manifest, err := digestChoreographyGraphCarrier(*c)
			require.NoError(t, err)
			c.LogicalDescriptorDigest, c.ManifestDigest = logical, manifest
		}, want: graphCarrierLogicalMismatchErrorMessage},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			carrier := f.carrier
			carrier.Tasks = append([]ChoreographyTaskSpec{}, f.carrier.Tasks...)
			row.mutate(&carrier)
			require.EqualError(t, validateChoreographyGraphCarrier(carrier), row.want)
		})
	}
	require.NoError(t, validateChoreographyGraphCarrier(f.carrier), "the rows never changed the fixture's carrier")
}

// graphCarrierErrorsReplaceRoot moves the canonical graph root branch to a
// commit signed with the given kind, document and parents.
func graphCarrierErrorsReplaceRoot(t *testing.T, f graphCarrierFixture, kind MessageKind,
	document []byte, parents []string) {
	t.Helper()
	oid, err := f.endpoint.mailbox.commitMessage(t.Context(), kind, document, parents, nil)
	require.NoError(t, err)
	require.NoError(t, f.endpoint.git.PushAtomicAdvances(t.Context(), f.endpoint.endpoint, []gitx.BranchAdvance{
		{Branch: FormatChoreographyGraphRootBranch(f.binding.Run), ExpectedOld: f.root, OID: oid}}))
}

// graphCarrierErrorsAppendInit advances the ledger past its root with one
// signed commit standing in for initialization completion.
func graphCarrierErrorsAppendInit(t *testing.T, f graphCarrierFixture, kind MessageKind,
	document []byte, parents []string) {
	t.Helper()
	oid, err := f.endpoint.mailbox.commitMessage(t.Context(), kind, document, parents, nil)
	require.NoError(t, err)
	require.NoError(t, f.endpoint.git.PushAtomicAdvances(t.Context(), f.endpoint.endpoint, []gitx.BranchAdvance{
		{Branch: FormatChoreographyLedgerBranch(f.binding.Run), ExpectedOld: f.ledgerRoot, OID: oid}}))
}

func graphCarrierErrorsInitRecord(t *testing.T, f graphCarrierFixture, mutate func(*choreographyLedgerRecord)) []byte {
	t.Helper()
	event := ChoreographyEvent{Sequence: 1, Kind: ChoreographyInitializationComplete,
		Task: choreographyRunTaskID, TaskOID: f.root, GraphRootOID: f.root}
	record := choreographyLedgerRecord{ChoreographyRunBinding: f.binding, Sequence: 1, Event: &event}
	mutate(&record)
	document, err := json.Marshal(record)
	require.NoError(t, err)
	return document
}

// TestGraphCarrierErrorsReadRefusesEveryInvalidCanonicalRoot changes one
// canonical object per row and reads the graph from a fresh peer: nothing
// is returned and the error says which object was wrong.
func TestGraphCarrierErrorsReadRefusesEveryInvalidCanonicalRoot(t *testing.T) {
	carrierDocument := func(f graphCarrierFixture, mutate func(*ChoreographyGraphCarrier)) []byte {
		carrier := f.carrier
		mutate(&carrier)
		document, err := json.Marshal(carrier)
		require.NoError(t, err)
		return document
	}
	rows := []struct {
		name    string
		finish  bool
		corrupt func(*testing.T, graphCarrierFixture)
		want    string
	}{
		{name: "root without the bootstrap parent", finish: true, corrupt: func(t *testing.T, f graphCarrierFixture) {
			graphCarrierErrorsReplaceRoot(t, f, choreographyGraphRootKind, carrierDocument(f, func(*ChoreographyGraphCarrier) {}), nil)
		}, want: graphRootBootstrapParentErrorMessage},
		{name: "root of another kind", finish: true, corrupt: func(t *testing.T, f graphCarrierFixture) {
			graphCarrierErrorsReplaceRoot(t, f, choreographyLedgerKind, carrierDocument(f, func(*ChoreographyGraphCarrier) {}),
				[]string{f.bootstrap})
		}, want: graphRootSignedContentErrorMessage},
		{name: "root with unknown fields", finish: true, corrupt: func(t *testing.T, f graphCarrierFixture) {
			graphCarrierErrorsReplaceRoot(t, f, choreographyGraphRootKind, []byte(`{"unknown":true}`), []string{f.bootstrap})
		}, want: "unknown field"},
		{name: "root carrier without tasks", finish: true, corrupt: func(t *testing.T, f graphCarrierFixture) {
			graphCarrierErrorsReplaceRoot(t, f, choreographyGraphRootKind,
				carrierDocument(f, func(c *ChoreographyGraphCarrier) { c.Tasks = nil }), []string{f.bootstrap})
		}, want: graphCarrierIncompleteErrorMessage},
		{name: "initialization with one parent", corrupt: func(t *testing.T, f graphCarrierFixture) {
			graphCarrierErrorsAppendInit(t, f, choreographyLedgerKind,
				graphCarrierErrorsInitRecord(t, f, func(*choreographyLedgerRecord) {}), []string{f.ledgerRoot})
		}, want: graphRootInitParentErrorMessage},
		{name: "initialization of another kind", corrupt: func(t *testing.T, f graphCarrierFixture) {
			graphCarrierErrorsAppendInit(t, f, choreographyDecisionKind,
				graphCarrierErrorsInitRecord(t, f, func(*choreographyLedgerRecord) {}), []string{f.ledgerRoot, f.root})
		}, want: graphRootInitKindErrorMessage},
		{name: "initialization with unknown fields", corrupt: func(t *testing.T, f graphCarrierFixture) {
			graphCarrierErrorsAppendInit(t, f, choreographyLedgerKind, []byte(`{"unknown":true}`), []string{f.ledgerRoot, f.root})
		}, want: "unknown field"},
		{name: "initialization of another sequence", corrupt: func(t *testing.T, f graphCarrierFixture) {
			graphCarrierErrorsAppendInit(t, f, choreographyLedgerKind,
				graphCarrierErrorsInitRecord(t, f, func(r *choreographyLedgerRecord) { r.Sequence = 2 }), []string{f.ledgerRoot, f.root})
		}, want: "execution: initialization-complete event differs from pinned graph root"},
		{name: "no initialization", corrupt: func(*testing.T, graphCarrierFixture) {}, want: graphRootInitEventAbsentErrorMessage},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			f := newGraphCarrierFixture(t, row.finish)
			row.corrupt(t, f)
			peer := f.endpoint.second(t)
			carrier, root, err := peer.mailbox.ReadChoreographyGraphCarrier(t.Context(), f.binding, f.bootstrap, graphCarrierErrorsLimitBytes)
			require.ErrorContains(t, err, row.want)
			require.Empty(t, root)
			require.Empty(t, carrier.Tasks)
		})
	}
}

func TestGraphCarrierErrorsReadRefusesMissingIdentityAndRoot(t *testing.T) {
	fixture := newMailboxFixture(t)
	binding := ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
	_, _, err := fixture.mailbox.ReadChoreographyGraphCarrier(t.Context(), binding, "bootstrap", 0)
	require.EqualError(t, err, graphRootReadIdentityErrorMessage)
	_, root, err := fixture.mailbox.ReadChoreographyGraphCarrier(t.Context(), binding, "bootstrap", graphCarrierErrorsLimitBytes)
	require.EqualError(t, err, graphRootAbsentErrorMessage)
	require.Empty(t, root)
}

func TestGraphCarrierErrorsPublicationRefusesUnpublishableRoots(t *testing.T) {
	var missing *Coordinator
	_, err := missing.prepareChoreographyGraphRoot(t.Context(), ChoreographyGraphRootPublication{})
	require.EqualError(t, err, graphRootPublishStateErrorMessage)

	f := newGraphCarrierFixture(t, false)
	coordinator := func(limit int64) *Coordinator {
		return &Coordinator{Run: f.binding.Run, Generation: f.binding.Generation, PlanDigest: f.binding.PlanDigest,
			GraphDigest: f.binding.GraphDigest, Mode: "compilation", AlgorithmVersion: f.carrier.AlgorithmVersion,
			CanonicalEndpoint: f.endpoint.endpoint, canonicalMailbox: f.endpoint.mailbox, BootstrapOID: f.bootstrap,
			Limits: TransferLimits{MaxManifestBytes: limit}}
	}
	publication := ChoreographyGraphRootPublication{Tasks: f.carrier.Tasks, Templates: f.carrier.Templates,
		SemanticGraphDigest: f.carrier.SemanticGraphDigest}
	_, err = coordinator(graphCarrierErrorsLimitBytes).prepareChoreographyGraphRoot(t.Context(),
		ChoreographyGraphRootPublication{SemanticGraphDigest: f.carrier.SemanticGraphDigest})
	require.EqualError(t, err, incompleteLogicalGraphError, "a publication without tasks has no logical digest")
	oid, err := coordinator(graphCarrierErrorsTinyLimit).prepareChoreographyGraphRoot(t.Context(), publication)
	require.EqualError(t, err, graphRootManifestBytesErrorMessage)
	require.Empty(t, oid)
	oid, err = coordinator(graphCarrierErrorsLimitBytes).prepareChoreographyGraphRoot(t.Context(), publication)
	require.NoError(t, err, "the same publication within the limit is written")
	require.NotEmpty(t, oid)
}
