// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build linux || darwin

package execution

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestClaimAheadWakesForTheLastRunningCommandSequence(t *testing.T) {
	for _, outcome := range []string{"returned", "unsettled process group", "panic"} {
		t.Run(outcome, func(t *testing.T) {
			scenario := newClaimAheadCapacityScenario(t)
			scenario.releaseOriginal(t)
			otherBinding := scenario.run.binding
			otherBinding.Run += "-other"
			const otherTask = "independent:build"
			lease := takeClaimAheadCapacitySlot(t, scenario.worker, otherBinding, otherTask, KindBuild)
			other := newClaimAheadCapacityTask(otherBinding, otherTask, KindBuild, "", strings.Repeat("c", 40), lease)
			other.markBetweenCommandSequences(true)
			t.Cleanup(scenario.worker.registerClaim(other))
			other.reportPhase(KindBuild, true)
			scenario.requireNoSelection(t)

			worker := scenario.worker
			select {
			case <-worker.pollNotifications():
			default:
				t.Fatal("expected the prior slot-return wake")
			}
			// Returning the build's result also signaled its continuation.
			// Consume that earlier wake before testing the command-start wake.
			select {
			case <-worker.feedNotifications():
			default:
				t.Fatal("expected the prior continuation wake")
			}

			const panicMessage = "command runner panicked"
			runner := claimAheadSequenceRunner(func() error {
				require.Equal(t, 1, len(worker.feedNotifications()), "starting the last sequence wakes the signed-feed picker")
				require.Zero(t, len(worker.pollNotifications()), "the command-start wake does not list the mailbox")
				require.Same(t, scenario.theme, worker.aheadPredecessor(scenario.run))
				switch outcome {
				case "unsettled process group":
					return script.ErrProcessGroupUnsettled
				case "panic":
					panic(panicMessage)
				default:
					return nil
				}
			})
			sequence := release.Sequence{Runner: runner, Dir: t.TempDir(), Stage: KindBuild,
				Commands: []string{"fixture"}, Log: worker.Log, FailFast: true}
			runSequence := func() error {
				_, err := worker.runClaimCommandSequence(t.Context(), other, sequence, otherTask)
				return err
			}
			switch outcome {
			case "unsettled process group":
				require.ErrorIs(t, runSequence(), script.ErrProcessGroupUnsettled)
			case "panic":
				require.PanicsWithValue(t, panicMessage, func() { _ = runSequence() })
			default:
				require.NoError(t, runSequence())
			}

			// The phase remains started and the process-group result is still
			// open at this seam. A predecessor chosen inside the sequence can
			// no longer hand over now that another slot left its sequence.
			_, _, started := other.readProgress()
			require.True(t, started)
			ended, _ := other.commandEndState()
			require.False(t, ended)
			require.False(t, worker.handOverRunningClaimSlot(scenario.theme))
			scenario.requireNoSelection(t)
			scenario.requireSlotUse(t, 2, 2)
		})
	}
}

type claimAheadSequenceRunner func() error

func (run claimAheadSequenceRunner) Run(_ context.Context, _, _ string, _ []string, _, _ io.Writer) error {
	return run()
}
