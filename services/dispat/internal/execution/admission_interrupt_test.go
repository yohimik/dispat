// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// outputsRejectedMessage is the warning every refused output set is logged
// with, and that no interrupted admission may write.
const outputsRejectedMessage = "outputs rejected"

// requireInterruptedNotRejected holds an admission that a cancellation
// stopped to the cancellation: a debug line that says so, and nothing said
// against the set.
func requireInterruptedNotRejected(t *testing.T, err error, log string) {
	t.Helper()
	require.ErrorIs(t, err, context.Canceled)
	assert.NotContains(t, err.Error(), "cannot be")
	assert.NotContains(t, log, outputsRejectedMessage)
	assert.NotContains(t, log, CodeIntegrity)
	assert.Contains(t, log, admissionInterruptedMessage)
}

// TestInterruptedLocalCaptureRejectsNothing: a run cancelled while this
// machine captures what its own frame produced reports the cancellation. It
// used to log "outputs rejected" with the integrity code and no reason.
func TestInterruptedLocalCaptureRejectsNothing(t *testing.T) {
	admissions := newStageAdmissions(t)
	admissions.write(t, "dist/value.txt", "new\n", 0o644)
	admissions.coordinator.dispatch.Inputs = func(string) []InputPackage { return nil }
	request := admissions.request(StageBuild)
	request.Dir = admissions.pkgDir
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := admissions.coordinator.admitLocalOutputs(ctx, "core:build", request)

	requireInterruptedNotRejected(t, err, admissions.log.String())
	assert.Nil(t, admissions.coordinator.outputs.find("core"))
}

// TestInterruptedSweepAdmissionRejectsNothing: a run cancelled while a
// sweep's set is checked reports the cancellation on a debug line, never the
// refusal's warning. The summary keeps the word the task's settlement
// records, rejected, which OutputsRejected and the distributed execution page
// define as covering a set the run's end stopped. A set that breaks a rule is
// still refused with the warning, whatever became of the run.
func TestInterruptedSweepAdmissionRejectsNothing(t *testing.T) {
	admit := func(t *testing.T, forge bool) (*stageAdmissions, error) {
		admissions := newStageAdmissions(t)
		admissions.writeAtRoot(t, "coverage/a.out", "a\n")
		manifest, err := admissions.captureSweep(t, []string{"coverage"})
		require.NoError(t, err)
		if forge {
			manifest.Digest = "forged"
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err = admissions.coordinator.admitSweepOutputs(ctx, "core:run", 1,
			Result{Header: Header{Node: "build-a"}, Status: StatusSucceeded, Outputs: manifest}, "", nil,
			SweepTask{Roots: []string{"coverage"}, Request: admissions.request(KindRun)})
		return admissions, err
	}

	t.Run("a valid set", func(t *testing.T) {
		admissions, err := admit(t, false)

		requireInterruptedNotRejected(t, err, admissions.log.String())
		assert.Contains(t, err.Error(), "the outputs core:run reported are not admitted")
		outcome, _ := admissions.coordinator.sweepOutputs.resolveOutcome("core:run")
		assert.Equal(t, OutputsRejected, outcome,
			"a set the run's end stopped while it was checked is summarized as rejected, as its settlement records")
	})
	t.Run("a set that breaks a rule", func(t *testing.T) {
		admissions, err := admit(t, true)

		assert.Equal(t, ReasonOutputDigest, OutputFaultReason(err))
		assert.Contains(t, admissions.log.String(), outputsRejectedMessage)
		outcome, _ := admissions.coordinator.sweepOutputs.resolveOutcome("core:run")
		assert.Equal(t, OutputsRejected, outcome)
	})
}

// TestInterruptedSweepMergeRejectsNothing: a run cancelled while a sweep's
// admitted sets are merged logs the cancellation once per set, never a
// refusal, and both sets stay admitted, as the sets of a sweep interrupted
// before its merge do.
func TestInterruptedSweepMergeRejectsNothing(t *testing.T) {
	f := newSweepMergeFixture(t)
	f.admitFiles(t, "a:run", map[string]string{"a.out": "a\n"})
	f.admitFiles(t, "b:run", map[string]string{"b.out": "b\n"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	log := zerolog.New(zerolog.MultiLevelWriter(cancellingLog{text: "object reader opened", cancel: cancel}, f.log)).
		Level(zerolog.TraceLevel)
	f.git.Log, f.coordinator.Log = log, log

	err := f.coordinator.MergeSweepOutputs(ctx)

	requireInterruptedNotRejected(t, err, f.log.String())
	assert.Contains(t, err.Error(), "were admitted and not merged, the merge was interrupted")
	for _, task := range []string{"a:run", "b:run"} {
		outcome, _ := f.coordinator.sweepOutputs.resolveOutcome(task)
		assert.Equal(t, OutputsAdmitted, outcome, task)
	}
}
