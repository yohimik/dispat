// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	invalidationErrorsRepository = "repository"
	invalidationErrorsCursor     = "cursor-oid"
	invalidationErrorsSHA1Hex    = 40
	invalidationErrorsClaimOID   = "claim-event-oid"
)

var (
	invalidationErrorsOld = strings.Repeat("a", invalidationErrorsSHA1Hex)
	invalidationErrorsNew = strings.Repeat("b", invalidationErrorsSHA1Hex)
)

// invalidationErrorsPages serves one fixed ledger page and nothing else.
type invalidationErrorsPages struct {
	*brokerErrorsPersist
	page    ChoreographyEventPage
	readErr error
}

func (p *invalidationErrorsPages) ReadEvents(context.Context, ChoreographyEventCursor, int) (ChoreographyEventPage, error) {
	return p.page, p.readErr
}

// invalidationErrorsPersist adds the accepted-claim source reader and the
// invalidation write.
type invalidationErrorsPersist struct {
	*invalidationErrorsPages
	source      string
	sourceErr   error
	persistErr  error
	invalidated int
}

func (p *invalidationErrorsPersist) ReadAcceptedClaimSourceSnapshot(context.Context, ChoreographyEvent, string) (string, error) {
	return p.source, p.sourceErr
}

func (p *invalidationErrorsPersist) PersistInputInvalidation(context.Context, ChoreographyInputInvalidationRequest) error {
	p.invalidated++
	return p.persistErr
}

func invalidationErrorsPage(events ...ChoreographyEvent) ChoreographyEventPage {
	return ChoreographyEventPage{Events: events,
		Cursor: ChoreographyEventCursor{OID: invalidationErrorsCursor, Sequence: uint64(len(events))}}
}

func invalidationErrorsClaim() ChoreographyEvent {
	return ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: brokerErrorsBuild, TaskOID: invalidationErrorsClaimOID}
}

func invalidationErrorsResult() ChoreographyEvent {
	return ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: brokerErrorsBuild, TaskOID: brokerErrorsResultOID,
		PriorTaskOID: invalidationErrorsClaimOID}
}

func invalidationErrorsFixture(t *testing.T, reader bool, page ChoreographyEventPage) (*brokerErrorsFixture, *invalidationErrorsPersist) {
	t.Helper()
	fx := brokerErrorsNew(t)
	pages := &invalidationErrorsPages{brokerErrorsPersist: fx.persist, page: page}
	if !reader {
		fx.broker.persist = pages
		return fx, nil
	}
	persist := &invalidationErrorsPersist{invalidationErrorsPages: pages}
	fx.broker.persist = persist
	return fx, persist
}

func invalidationErrorsRequest() ChoreographyInputInvalidationRequest {
	return ChoreographyInputInvalidationRequest{ChoreographyRunBinding: brokerErrorsBinding(), GraphRootOID: brokerErrorsRoot,
		OldPreparedOID: invalidationErrorsOld, NewPreparedOID: invalidationErrorsNew, AffectedTasks: []string{brokerErrorsBuild}}
}

func TestInputInvalidationErrorsAcceptedSourceSnapshot(t *testing.T) {
	var absent *FirstNodeBroker
	_, found, err := absent.AcceptedSourceSnapshot(t.Context(), invalidationErrorsRepository, brokerErrorsCore)
	require.False(t, found)
	require.EqualError(t, err, invalidInputChangeError)
	rows := []struct {
		name   string
		reader bool
		page   ChoreographyEventPage
		edit   func(*invalidationErrorsPersist)
		want   string
		cause  error
	}{
		{name: "no source reader", page: invalidationErrorsPage(), want: invalidInputNoPersistError},
		{name: "ledger unreadable", reader: true, page: invalidationErrorsPage(),
			edit: func(p *invalidationErrorsPersist) { p.readErr = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "page without a cursor", reader: true, page: ChoreographyEventPage{}, want: invalidInputLedgerError},
		{name: "claim source unreadable", reader: true, page: invalidationErrorsPage(invalidationErrorsClaim()),
			edit: func(p *invalidationErrorsPersist) { p.sourceErr = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "result without a claim source", reader: true, page: invalidationErrorsPage(invalidationErrorsResult())},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx, persist := invalidationErrorsFixture(t, row.reader, row.page)
			if row.edit != nil {
				row.edit(persist)
			}
			oid, found, err := fx.broker.AcceptedSourceSnapshot(t.Context(), invalidationErrorsRepository, brokerErrorsCore)
			require.Empty(t, oid)
			require.False(t, found)
			switch {
			case row.cause != nil:
				require.ErrorIs(t, err, row.cause)
			case row.want != "":
				require.EqualError(t, err, row.want)
			default:
				require.NoError(t, err)
			}
		})
	}
}

func TestInputInvalidationErrorsPackageInvalidationRefused(t *testing.T) {
	var absent *FirstNodeBroker
	require.EqualError(t, absent.InvalidatePackagePreparedInput(t.Context(), ChoreographyPreparedInputChange{}), invalidInputChangeError)
	rows := []struct {
		name   string
		reader bool
		page   ChoreographyEventPage
		edit   func(*invalidationErrorsPersist)
		want   string
		cause  error
		writes int
	}{
		{name: "ledger unreadable", reader: true, page: invalidationErrorsPage(),
			edit: func(p *invalidationErrorsPersist) { p.readErr = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "page that claims more", reader: true, page: ChoreographyEventPage{More: true,
			Cursor: ChoreographyEventCursor{OID: invalidationErrorsCursor}}, want: invalidInputLedgerError},
		{name: "no source reader", page: invalidationErrorsPage(invalidationErrorsClaim()), want: invalidInputNoPersistError},
		{name: "claim source unreadable", reader: true, page: invalidationErrorsPage(invalidationErrorsClaim()),
			edit: func(p *invalidationErrorsPersist) { p.sourceErr = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "no result used the old input", reader: true, page: invalidationErrorsPage(invalidationErrorsClaim(), invalidationErrorsResult()),
			edit: func(p *invalidationErrorsPersist) { p.source = invalidationErrorsNew }, want: invalidInputNoResultError},
		{name: "invalidation not written", reader: true, page: invalidationErrorsPage(invalidationErrorsClaim(), invalidationErrorsResult()),
			edit: func(p *invalidationErrorsPersist) {
				p.source, p.persistErr = invalidationErrorsOld, brokerErrorsCause
			}, cause: brokerErrorsCause, writes: 1},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx, persist := invalidationErrorsFixture(t, row.reader, row.page)
			if row.edit != nil {
				row.edit(persist)
			}
			err := fx.broker.InvalidatePackagePreparedInput(t.Context(), ChoreographyPreparedInputChange{
				Repository: invalidationErrorsRepository, Package: brokerErrorsCore,
				OldPreparedOID: invalidationErrorsOld, NewPreparedOID: invalidationErrorsNew})
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.EqualError(t, err, row.want)
			}
			if persist != nil {
				require.Equal(t, row.writes, persist.invalidated)
			}
			require.False(t, fx.broker.stopping, "an unwritten invalidation does not fence admission")
			require.False(t, fx.broker.invalidated)
		})
	}
}

func TestInputInvalidationErrorsDirectInvalidationRefused(t *testing.T) {
	rows := []struct {
		name   string
		reader bool
		setup  func(*brokerErrorsFixture)
		edit   func(*ChoreographyInputInvalidationRequest)
		want   string
	}{
		{name: "unsorted tasks", reader: true, edit: func(r *ChoreographyInputInvalidationRequest) {
			r.AffectedTasks = []string{brokerErrorsPack, brokerErrorsBuild}
		}, want: invalidInputChangeError},
		{name: "repeated task", reader: true, edit: func(r *ChoreographyInputInvalidationRequest) {
			r.AffectedTasks = []string{brokerErrorsBuild, brokerErrorsBuild}
		}, want: invalidInputChangeError},
		{name: "another graph root", reader: true, edit: func(r *ChoreographyInputInvalidationRequest) { r.GraphRootOID = brokerErrorsOtherOID },
			want: invalidInputTransitionError},
		{name: "already stopping", reader: true, setup: func(fx *brokerErrorsFixture) { fx.broker.stopping = true },
			want: invalidInputAlreadyStoppingError},
		{name: "unknown task", reader: true, edit: func(r *ChoreographyInputInvalidationRequest) {
			r.AffectedTasks = []string{brokerErrorsMissingTask}
		}, want: invalidInputChangeError},
		{name: "no invalidation store", want: invalidInputNoPersistError},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx, persist := invalidationErrorsFixture(t, row.reader, invalidationErrorsPage())
			if row.setup != nil {
				row.setup(fx)
			}
			request := invalidationErrorsRequest()
			if row.edit != nil {
				row.edit(&request)
			}
			require.EqualError(t, fx.broker.InvalidatePreparedInput(t.Context(), request), row.want)
			if persist != nil {
				require.Zero(t, persist.invalidated)
			}
			require.False(t, fx.broker.invalidated)
		})
	}
}
