// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestExecutionReleasedLogFormatsGolden(t *testing.T) {
	oldTimestamp, oldFormat := zerolog.TimestampFunc, zerolog.TimeFieldFormat
	zerolog.TimestampFunc = func() time.Time {
		return time.Date(2026, 12, 25, 10, 20, 30, 123456700, time.UTC)
	}
	zerolog.TimeFieldFormat = time.RFC3339Nano
	t.Cleanup(func() {
		zerolog.TimestampFunc, zerolog.TimeFieldFormat = oldTimestamp, oldFormat
	})

	const json = `{"level":"trace","branch":"dispat-worker-node-20261225-snapshot-abc","commit":"abcd","time":"2026-12-25T10:20:30.1234567Z","message":"coordination branch inspected"}
{"level":"trace","branch":"dispat-worker-node-20261225-snapshot-abc","commit":"abcd","kind":"snapshot","time":"2026-12-25T10:20:30.1234567Z","message":"transport branch skipped"}
{"level":"info","run":"test-run","distributionMode":"compilation","late":true,"time":"2026-12-25T10:20:30.1234567Z","message":"choreographer joined run"}
{"level":"debug","run":"test-run","task":"core:1:","worker":"peer","error":"context canceled","time":"2026-12-25T10:20:30.1234567Z","message":"artifact admission interrupted"}
{"level":"warn","run":"test-run","task":"core:1:","worker":"peer","reason":"fixture-reason","code":"E227","category":"io-integrity","time":"2026-12-25T10:20:30.1234567Z","message":"artifacts rejected"}
`
	const human = `10:20:30 TRC coordination branch inspected branch=dispat-worker-node-20261225-snapshot-abc commit=abcd
10:20:30 TRC transport branch skipped branch=dispat-worker-node-20261225-snapshot-abc commit=abcd kind=snapshot
10:20:30 INF choreographer joined run distributionMode=compilation late=true run=test-run
10:20:30 DBG artifact admission interrupted error="context canceled" run=test-run task=core:1: worker=peer
10:20:30 WRN artifacts rejected category=io-integrity code=E227 reason=fixture-reason run=test-run task=core:1: worker=peer
`
	for _, format := range []struct {
		name string
		want string
	}{
		{name: "json", want: json},
		{name: "human", want: human},
	} {
		t.Run(format.name, func(t *testing.T) {
			var output bytes.Buffer
			var writer io.Writer = &output
			if format.name == "human" {
				writer = zerolog.ConsoleWriter{Out: writer, NoColor: true, TimeFormat: "15:04:05", TimeLocation: time.UTC}
			}
			log := zerolog.New(writer).Level(zerolog.TraceLevel).With().Timestamp().Logger()
			worker := Worker{Log: log}
			handled, err := worker.handle(context.Background(), gitx.RemoteHead{
				Name: "dispat-worker-node-20261225-snapshot-abc", OID: "abcd",
			})
			require.NoError(t, err)
			require.False(t, handled)
			worker.logRunJoined(&workerCompiledRun{
				binding:   ChoreographyRunBinding{Run: "test-run"},
				bootstrap: RunBootstrap{Mode: "compilation"},
			}, true)
			coordinator := Coordinator{Log: log, Run: "test-run"}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			err = coordinator.describeInterruptedAdmission(ctx, interruptedAdmission{
				task: "core:1:", node: "peer", errorFormat: admissionInterruptedErrorFormat,
				err: errors.New("wait stopped"),
			})
			require.ErrorIs(t, err, context.Canceled)
			require.Error(t, coordinator.refuseOutputSet("core:1:", "peer", "fixture-reason", errors.New("fixture refused")))
			require.Equal(t, format.want, output.String())
		})
	}
}

func TestExecutionDisabledLogDoesNotAllocate(t *testing.T) {
	for _, sample := range executionDisabledLogSamples() {
		t.Run(sample.name, func(t *testing.T) {
			require.Zero(t, testing.AllocsPerRun(1000, sample.emit))
		})
	}
}

func BenchmarkExecutionDisabledLog(b *testing.B) {
	for _, sample := range executionDisabledLogSamples() {
		b.Run(sample.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				sample.emit()
			}
		})
	}
}

func executionDisabledLogSamples() []struct {
	name string
	emit func()
} {
	log := zerolog.New(io.Discard).Level(zerolog.InfoLevel)
	trace := NewReadyFrameStepTrace(log, "test-run", "core:1:")
	started := time.Now()
	broker := FirstNodeBroker{log: log}
	proposal := ChoreographyClaimProposal{Run: "test-run", Task: "core:1:", Node: "peer"}
	verdict := choreographyClaimVerdict{Changed: ChoreographyDependencyTask}
	verdict.Binding.Sequence = 12
	verdict.Head.Sequence = 13
	return []struct {
		name string
		emit func()
	}{
		{name: "ready frame trace", emit: func() { trace.Finish(ReadyFrameStepFeedState, started) }},
		{name: "stale claim debug", emit: func() { broker.logStaleClaim(proposal, verdict) }},
	}
}
