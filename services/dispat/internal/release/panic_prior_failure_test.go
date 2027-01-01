// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	panicPriorFailurePackage     = "core"
	panicPriorFailureCommand     = "observe restored failure"
	panicPriorFailureSibling     = "lint"
	panicPriorFailureCapacityUse = 15 * time.Second
)

type panicPriorFailureObserver func(Event)

func (observe panicPriorFailureObserver) Event(ev Event) { observe(ev) }

func TestPanicRestoresAfterAnOrdinaryFailureIsOwed(t *testing.T) {
	for _, tc := range []struct {
		name         string
		panicLast    bool
		ordinaryOnly bool
		beforeOwe    bool
		interrupted  bool
	}{
		{name: "failure task retires first", panicLast: true},
		{name: "panicking task retires first"},
		{name: "panic arrives between failure status and the recorded obligation", beforeOwe: true},
		{name: "interrupting sibling owes restoration before panic settles", interrupted: true},
		{name: "ordinary failure keeps its live onFail", ordinaryOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, root := shellPlan(t, &model.Space{Name: "libs", RevertOnFail: true,
					OnFailScript: []string{panicPriorFailureCommand}})
				file := filepath.Join(root, groupRestorationFile)
				require.NoError(t, os.WriteFile(file, []byte("edited before failure"), 0o600))
				r := newRunFor(p, map[string]bool{panicPriorFailurePackage: true}, &fakeRunner{})
				graphCtx, stop := context.WithCancelCause(t.Context())
				defer stop(nil)
				r.stop = stop
				res := r.results[panicPriorFailurePackage]
				rel := p.Releases[panicPriorFailurePackage]
				build := &taskCtx{run: r, rel: rel, log: r.runLog,
					t: task{pkg: panicPriorFailurePackage, kind: taskBuild}, stage: Stage{Name: "build"},
					groupExecution: NewGroupExecution(1)}
				sibling := &taskCtx{run: r, rel: rel, log: r.runLog,
					t:     task{pkg: panicPriorFailurePackage, kind: taskUser, name: panicPriorFailureSibling},
					stage: Stage{Name: panicPriorFailureSibling}}
				releaseWriter := make(chan struct{})
				writerResult := make(chan error, 1)
				build.groupExecution.drains.Go(func() {
					<-releaseWriter
					writerResult <- os.WriteFile(file, []byte(groupRestorationLate), 0o600)
				})
				wantHook, wantStatus, wantStage := "onFail", StatusFailed, "build"
				if tc.interrupted {
					wantHook, wantStatus, wantStage = "", StatusCancelled, ""
					// Simulate the sibling reacting between containPanic's stop
					// call and its acquisition of the settlement lock.
					stop(errTaskPanicked)
				}
				var reserved, restored, hookCalls, released int
				var reservedAt time.Time
				var observedHook string
				r.LocalOutcomeHookLifecycle = func(ctx context.Context, pkg, hook string) (func(context.Context, string) error, error) {
					reserved++
					reservedAt = time.Now()
					assert.Equal(t, panicPriorFailurePackage, pkg)
					assert.Equal(t, wantHook, hook, "the original outcome still owns the hook rule")
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					time.Sleep(panicPriorFailureCapacityUse)
					return func(context.Context, string) error { released++; return nil }, nil
				}
				r.Reverter = panicRestorationReverter(func(ctx context.Context, dir string) error {
					restored++
					assert.NoError(t, ctx.Err())
					assert.Equal(t, panicPriorFailureCapacityUse, time.Since(reservedAt))
					if !tc.ordinaryOnly {
						deadline, hasDeadline := ctx.Deadline()
						assert.True(t, hasDeadline)
						assert.Equal(t, panicRevertTimeout, time.Until(deadline))
					}
					data, err := os.ReadFile(file)
					assert.NoError(t, err)
					assert.Equal(t, groupRestorationLate, string(data), "late writer finished before restoration")
					return os.WriteFile(filepath.Join(dir, groupRestorationFile), []byte(groupRestorationOriginal), 0o600)
				})
				r.Runner = groupLaneRunner(func(ctx context.Context, _, command string) error {
					assert.Equal(t, panicPriorFailureCommand, command)
					assert.NoError(t, ctx.Err())
					hookCalls++
					data, err := os.ReadFile(file)
					observedHook = string(data)
					return err
				})
				r.enter(panicPriorFailurePackage)
				r.enter(panicPriorFailurePackage)
				cause := errors.New("build failed before its sibling panicked")
				if tc.interrupted {
					cause = graphCtx.Err()
				}
				var finishRecordingFailure, failureOwed chan struct{}
				if tc.beforeOwe {
					failureRecorded := make(chan struct{})
					finishRecordingFailure, failureOwed = make(chan struct{}), make(chan struct{})
					r.Observer = panicPriorFailureObserver(func(ev Event) {
						if ev.Name == EventPackageFailed {
							close(failureRecorded)
							<-finishRecordingFailure
						}
					})
					go func() {
						defer close(failureOwed)
						build.failTask(graphCtx, res, cause, "test build failed")
					}()
					<-failureRecorded
					assert.Nil(t, r.outcomes[panicPriorFailurePackage])
				} else {
					build.failTask(graphCtx, res, cause, "test build failed")
					assert.Equal(t, wantHook, r.outcomes[panicPriorFailurePackage].hook)
				}
				assert.ErrorIs(t, res.Err, cause)
				if tc.interrupted {
					assert.True(t, r.outcomes[panicPriorFailurePackage].isInterrupted)
					assert.ErrorIs(t, context.Cause(graphCtx), errTaskPanicked)
				} else {
					assert.NoError(t, graphCtx.Err())
				}
				first, last := sibling, build
				if tc.panicLast {
					first, last = build, sibling
				}
				firstDone := make(chan struct{})
				retireFirst := func() {
					go func() {
						defer close(firstDone)
						first.finishTask(graphCtx, res)
					}()
					synctest.Wait()
					assert.Equal(t, 1, r.inFlight[panicPriorFailurePackage])
				}
				if tc.panicLast {
					retireFirst()
				}
				if !tc.ordinaryOnly {
					func() {
						defer sibling.containPanic(graphCtx, res)
						panic(panicPriorFailureSibling)
					}()
					assert.ErrorIs(t, context.Cause(graphCtx), errTaskPanicked)
					assert.Len(t, res.Critical, 1)
				}
				if tc.beforeOwe {
					close(finishRecordingFailure)
					<-failureOwed
					assert.Equal(t, wantHook, r.outcomes[panicPriorFailurePackage].hook)
				}
				if !tc.panicLast {
					retireFirst()
				}
				done := make(chan struct{})
				go func() {
					defer close(done)
					last.finishTask(graphCtx, res)
				}()
				synctest.Wait()
				assert.Zero(t, reserved, "capacity must not be reserved before the late writer ends")
				assert.Zero(t, restored)
				assert.Zero(t, hookCalls)
				close(releaseWriter)
				<-done
				<-firstDone
				require.NoError(t, <-writerResult)
				require.Equal(t, wantStatus, res.Status)
				require.Equal(t, wantStage, res.FailedStage)
				require.ErrorIs(t, res.Err, cause)
				require.Equal(t, 1, reserved)
				data, err := os.ReadFile(file)
				require.NoError(t, err)
				assert.NoError(t, r.outcomeErr)
				assert.Equal(t, 1, restored)
				assert.Equal(t, 1, released)
				assert.Equal(t, groupRestorationOriginal, string(data))
				if tc.ordinaryOnly {
					assert.Equal(t, 1, hookCalls)
					assert.Equal(t, groupRestorationOriginal, observedHook)
				} else {
					assert.Zero(t, hookCalls, "cancelling the graph still suppresses hook commands")
				}
			})
		})
	}
}
