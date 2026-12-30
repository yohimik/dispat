package script

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBoundedStopObservationDoesNotWaitForBlockedProcReader(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, unblock := make(chan struct{}), make(chan struct{})
	defer func() {
		close(unblock)
		// Join the slot before ending this test so another invocation
		// cannot observe the released reader as still occupying it.
		stopObservationSlot <- struct{}{}
		<-stopObservationSlot
	}()
	result := make(chan stopObservation, 1)
	go func() {
		result <- boundedStopObservation(ctx, func(context.Context) stopObservation {
			close(started)
			<-unblock
			return stopObservation{coverage: "sampled"}
		})
	}()
	<-started
	cancel()
	require.Equal(t, "deadline-or-cancelled", (<-result).coverage)
	busy := boundedStopObservation(t.Context(), func(context.Context) stopObservation {
		return stopObservation{coverage: "started-unexpectedly"}
	})
	require.Equal(t, "observer-busy", busy.coverage)
}

func TestBoundedStopObservationDoesNotStartAfterDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancel()
	observation := boundedStopObservation(ctx, func(context.Context) stopObservation {
		t.Error("started proc scan past the deadline")
		return stopObservation{}
	})
	require.Equal(t, "deadline-or-cancelled", observation.coverage)
}

func TestStopProcObservationCapsRecordsAndExcludesReusedIdentity(t *testing.T) {
	root := t.TempDir()
	for i := 1; i <= stopProcMembers+2; i++ {
		require.NoError(t, os.Mkdir(filepath.Join(root, strconv.Itoa(i)), 0700))
	}
	matched := stopProcState{group: 23, state: "Z", start: 44}
	scan := stopProcScan{root: root, group: 23, read: func(string, int) (stopProcState, bool) {
		return matched, true
	}}
	sample := scan.observe(t.Context())
	require.Equal(t, "truncated", sample.coverage)
	require.Len(t, sample.members, stopProcMembers)

	var reads int
	scan.read = func(_ string, pid int) (stopProcState, bool) {
		if pid != 1 {
			return stopProcState{group: 24}, true
		}
		reads++
		return stopProcState{group: 23, state: "Z", start: uint64(reads)}, true
	}
	sample = scan.observe(t.Context())
	require.Equal(t, "partial", sample.coverage)
	require.Empty(t, sample.members)
	require.Equal(t, 2, reads)
}

func TestStopProcStatIgnoresPrivateCommandField(t *testing.T) {
	stat := "479 (confidential value ) ) ) Z 1 476" + strings.Repeat(" 0", 16) + " 42 0"
	state, ok := parseStopProcState(stat, 479)
	require.True(t, ok)
	require.Equal(t, stopProcState{group: 476, state: "Z", start: 42}, state)
	_, ok = parseStopProcState(stat, 480)
	require.False(t, ok)
	_, ok = parseStopProcState("479 (confidential) Z 1 476", 479)
	require.False(t, ok)
}
