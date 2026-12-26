// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	bindingCacheErrorsLedgerRoot = "ledger-root"
	bindingCacheErrorsLedgerOID  = "ledger-event"
	bindingCacheErrorsOtherOID   = "other-event"
	bindingCacheErrorsTaskOID    = "task-oid"
	bindingCacheErrorsOutputOID  = "output-oid"
	bindingCacheErrorsMissing    = "missing"
	bindingCacheErrorsMaxBytes   = 1 << 20
	bindingCacheErrorsSequence   = 1
)

type bindingCacheErrorsReader struct {
	page ChoreographyEventPage
	err  error
}

func (r *bindingCacheErrorsReader) ReadEvents(context.Context, ChoreographyEventCursor, int) (ChoreographyEventPage, error) {
	return r.page, r.err
}

func bindingCacheErrorsOptions(t *testing.T, reader ChoreographyBindingEventReaderx) ChoreographyBindingCacheOptions {
	t.Helper()
	opts := brokerErrorsOptions(t, &brokerErrorsPersist{}, &brokerErrorsPolicy{})
	return ChoreographyBindingCacheOptions{Binding: brokerErrorsBinding(), LedgerRootOID: bindingCacheErrorsLedgerRoot,
		Reader: reader, Mailbox: &GitMailbox{}, MaxDocumentBytes: bindingCacheErrorsMaxBytes, Tasks: opts.Tasks,
		Accumulate: func(string, map[string][]plan.Output, []plan.Output) ([]plan.Output, error) { return nil, nil }}
}

func bindingCacheErrorsEvent(kind ChoreographyEventKind) ChoreographyEvent {
	return ChoreographyEvent{Kind: kind, Task: brokerErrorsBuild, TaskOID: bindingCacheErrorsTaskOID,
		LedgerOID: bindingCacheErrorsLedgerOID, Sequence: bindingCacheErrorsSequence}
}

func bindingCacheErrorsPage(events ...ChoreographyEvent) ChoreographyEventPage {
	cursor := ChoreographyEventCursor{OID: bindingCacheErrorsLedgerRoot}
	if len(events) > 0 {
		cursor = ChoreographyEventCursor{OID: bindingCacheErrorsLedgerOID, Sequence: bindingCacheErrorsSequence}
	}
	return ChoreographyEventPage{Events: events, Cursor: cursor, Head: cursor}
}

func TestBindingCacheErrorsConstructionRefused(t *testing.T) {
	opts := bindingCacheErrorsOptions(t, &bindingCacheErrorsReader{})
	opts.Accumulate = nil
	_, err := NewChoreographyBindingCache(opts)
	require.EqualError(t, err, choreographyBindingMissingPolicyError)
	opts = bindingCacheErrorsOptions(t, &bindingCacheErrorsReader{})
	opts.Tasks = append(opts.Tasks, opts.Tasks[0])
	_, err = NewChoreographyBindingCache(opts)
	require.EqualError(t, err, choreographyBindingDuplicateTaskError)
}

func TestBindingCacheErrorsFeedRefusedAtEachStep(t *testing.T) {
	withEvent := func(kind ChoreographyEventKind, edit func(*ChoreographyEvent)) ChoreographyEventPage {
		event := bindingCacheErrorsEvent(kind)
		if edit != nil {
			edit(&event)
		}
		return bindingCacheErrorsPage(event)
	}
	rows := []struct {
		name  string
		page  ChoreographyEventPage
		err   error
		task  string
		want  string
		cause error
	}{
		{name: "feed unreadable", err: brokerErrorsCause, cause: brokerErrorsCause},
		{name: "empty page that claims more", page: ChoreographyEventPage{More: true,
			Cursor: ChoreographyEventCursor{OID: bindingCacheErrorsLedgerRoot}}, want: choreographyBindingInvalidCursorError},
		{name: "event without a ledger commit", page: withEvent(ChoreographyFrameReady, func(e *ChoreographyEvent) { e.LedgerOID = "" }),
			want: choreographyBindingSkippedEpochError},
		{name: "terminal of an unknown task", page: withEvent(ChoreographyTerminal, func(e *ChoreographyEvent) { e.Task = bindingCacheErrorsMissing }),
			want: fmt.Sprintf(choreographyBindingUnknownTaskErrorFormat, bindingCacheErrorsMissing)},
		{name: "terminal output without a result", page: withEvent(ChoreographyTerminal, func(e *ChoreographyEvent) { e.OutputOID = bindingCacheErrorsOutputOID }),
			want: fmt.Sprintf(choreographyBindingInvalidResultErrorFormat, brokerErrorsBuild, "")},
		{name: "no-claim settlement without an expiry", page: withEvent(ChoreographyNoClaimPackageSettled, nil),
			want: choreographyBindingNoClaimPredecessorError},
		{name: "task settlement without a terminal", page: withEvent(ChoreographyTaskPackageSettled, nil),
			want: choreographyBindingTaskSettlementPredecessorError},
		{name: "cursor beyond the event tail", page: func() ChoreographyEventPage {
			page := withEvent(ChoreographyFrameReady, nil)
			page.Cursor.OID, page.Head.OID = bindingCacheErrorsOtherOID, bindingCacheErrorsOtherOID
			return page
		}(), want: choreographyBindingCursorTailError},
		{name: "invalidation then an absent task", page: withEvent(ChoreographyInputInvalidation, func(e *ChoreographyEvent) {
			e.AffectedTasks = []string{brokerErrorsBuild}
		}), task: bindingCacheErrorsMissing, want: fmt.Sprintf(choreographyBindingAbsentTaskErrorFormat, bindingCacheErrorsMissing)},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			cache, err := NewChoreographyBindingCache(bindingCacheErrorsOptions(t, &bindingCacheErrorsReader{page: row.page, err: row.err}))
			require.NoError(t, err)
			task := brokerErrorsBuild
			if row.task != "" {
				task = row.task
			}
			state, err := cache.State(t.Context(), task)
			require.Equal(t, ChoreographyVerifiedBindingState{}, state)
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.EqualError(t, err, row.want)
			}
		})
	}
}
