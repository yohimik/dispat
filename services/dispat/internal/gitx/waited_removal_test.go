// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestWaitedRemovalCannotBePassedByASecondFetch(t *testing.T) {
	for name, order := range map[string]RemovalOrder{
		"default":            RemovalInOrder,
		"failed checkout":    RemovalBeforeRetry,
		"discarded checkout": RemovalOfDiscard,
		"local frame":        RemovalOfFrame,
		"history":            RemovalOfHistory,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				admission := newTestWorktreeAdmission()
				dir := t.TempDir()
				leave, err := admission.admit(t.Context(), dir, admissionFetch, zerolog.Nop())
				require.NoError(t, err)
				const capacity = 1
				removal := make(chan func(), capacity)
				ctx := context.WithoutCancel(WithRemovalOrder(t.Context(), order))
				go func() { removal <- enterAdmission(admission, ctx, dir, admissionRemove, zerolog.Nop()) }()
				synctest.Wait()
				next := enterInBackground(admission, dir, admissionFetch)
				synctest.Wait()
				require.Empty(t, removal)
				require.Empty(t, next)
				leave()
				synctest.Wait()
				end, entered := isEnteredNow(removal)
				require.True(t, entered)
				require.Empty(t, next)
				end()
				synctest.Wait()
				release, entered := isEnteredNow(next)
				require.True(t, entered)
				release()
			})
		})
	}
}
