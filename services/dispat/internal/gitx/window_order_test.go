// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	orderWindow   = time.Second
	orderBound    = 3 * orderWindow
	orderSpacing  = orderWindow / 2
	orderOffset   = 200 * time.Millisecond
	orderRemovals = 5
)

func TestClosingRemovalsDelayOneFetchForSeveralWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setRemovalWindows(t, orderBound, orderWindow)
		admission := newTestWorktreeAdmission()
		dir := t.TempDir()
		leave, err := admission.admit(t.Context(), dir, admissionFetch, zerolog.Nop())
		require.NoError(t, err)
		defer leave()
		var removals [orderRemovals]removalAdmission
		for i := range removals {
			if i > 0 {
				<-time.After(orderSpacing)
			}
			removals[i] = admitRemovalInBackground(admission, dir)
			synctest.Wait()
		}
		<-time.After(orderOffset)
		began := time.Now()
		waiting := enterInBackground(admission, dir, admissionFetch)
		for _, removal := range removals {
			synctest.Wait()
			require.Empty(t, waiting)
			require.ErrorIs(t, <-removal.refused, context.DeadlineExceeded)
		}
		synctest.Wait()
		release, entered := isEnteredNow(waiting)
		require.True(t, entered)
		release()
		require.Equal(t, orderBound-orderOffset, time.Since(began))
	})
}
