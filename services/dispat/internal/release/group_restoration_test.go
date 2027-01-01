// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	groupRestorationOriginal = "tracked contents"
	groupRestorationLate     = "late writer contents"
	groupRestorationFile     = "lockfile"
	groupRestorationFail     = "fail while the writer is running"
	groupRestorationWrite    = "write after the test releases the writer"
	groupRestorationSibling  = "wait for an independent sibling stage"
	groupRestorationHook     = "inspect the contents in onFail"
)

type groupRestorationReverter struct {
	calls atomic.Int32
}

func (r *groupRestorationReverter) RevertDir(_ context.Context, dir string) error {
	r.calls.Add(1)
	return os.WriteFile(filepath.Join(dir, groupRestorationFile), []byte(groupRestorationOriginal), 0o600)
}

func TestReleaseRestoresAfterPackageGroupWriters(t *testing.T) {
	for _, tc := range []struct {
		name      string
		revert    bool
		withHook  bool
		isSibling bool
	}{
		{name: "failure without onFail", revert: true},
		{name: "failure with onFail", revert: true, withHook: true},
		{name: "different sibling settles the outcome", revert: true, withHook: true, isSibling: true},
		{name: "non-restoring failure hook starts at settlement", withHook: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				space := &model.Space{Name: "libs", RevertOnFail: tc.revert,
					BuildScript: []string{groupRestorationFail, groupRestorationWrite},
					StageScriptGroups: map[string][]model.ScriptSpan{"build": {{Members: []model.ScriptMember{
						{Name: "fail", Commands: []string{groupRestorationFail}},
						{Name: "write", Commands: []string{groupRestorationWrite}},
					}}}},
				}
				if tc.withHook {
					space.OnFailScript = []string{groupRestorationHook}
				}
				if tc.isSibling {
					space.UserStages = []model.UserStage{{Name: "lint", Commands: []string{groupRestorationSibling}}}
					space.PublishScript = []string{"unused publish"}
					space.StageGraph = graphOf(t, spec("version"), spec("build"), spec("publish"),
						spec("lint", after("version"), parallel("build")))
				}
				p, root := shellPlan(t, space)
				file := filepath.Join(root, groupRestorationFile)
				require.NoError(t, os.WriteFile(file, []byte("edited before failure"), 0o600))
				lateStarted, releaseLate := make(chan struct{}), make(chan struct{})
				lateWrite := make(chan error, 1)
				siblingStarted, releaseSibling := make(chan struct{}), make(chan struct{})
				var hookContents atomic.Value
				hookContents.Store("")
				reverter := &groupRestorationReverter{}
				e := newExecutor(execSpec{Build: 3, Publish: 1})
				e.Reverter = reverter
				// Run-owned status alone must not postpone a non-restoring failure.
				e.IsRunOwnedFolder = func(*plan.Release) bool { return true }
				e.Runner = groupLaneRunner(func(_ context.Context, _, command string) error {
					switch command {
					case groupRestorationFail:
						<-lateStarted
						if tc.isSibling {
							<-siblingStarted
						}
						return errors.New(groupRestorationFail)
					case groupRestorationWrite:
						close(lateStarted)
						<-releaseLate
						err := os.WriteFile(file, []byte(groupRestorationLate), 0o600)
						lateWrite <- err
						return err
					case groupRestorationSibling:
						close(siblingStarted)
						<-releaseSibling
					case groupRestorationHook:
						data, err := os.ReadFile(file)
						hookContents.Store(string(data))
						return err
					}
					return nil
				})
				done := make(chan *Result, 1)
				go func() { done <- e.Run(t.Context(), p)["core"] }()
				synctest.Wait()
				if tc.isSibling {
					select {
					case <-siblingStarted:
					default:
						t.Error("the independent sibling did not start")
					}
					close(releaseSibling)
					synctest.Wait()
				}
				assert.Zero(t, reverter.calls.Load(), "an active writer must finish before restoration")
				if tc.revert {
					assert.Empty(t, hookContents.Load(), "onFail that sees restored contents also waits")
				} else {
					assert.Equal(t, "edited before failure", hookContents.Load(), "ordinary onFail runs while the writer waits")
				}
				close(releaseLate)
				result := <-done
				select {
				case err := <-lateWrite:
					require.NoError(t, err, "late member must complete its actual write")
				default:
					t.Fatal("late member did not write")
				}
				require.Equal(t, StatusFailed, result.Status, "%v", result.Err)
				require.ErrorContains(t, result.Err, groupRestorationFail)
				data, err := os.ReadFile(file)
				require.NoError(t, err)
				if tc.revert {
					require.EqualValues(t, 1, reverter.calls.Load())
					require.Equal(t, groupRestorationOriginal, string(data))
					if tc.withHook {
						require.Equal(t, groupRestorationOriginal, hookContents.Load())
					} else {
						require.Empty(t, hookContents.Load())
					}
				} else {
					require.Zero(t, reverter.calls.Load())
					require.Equal(t, groupRestorationLate, string(data))
				}
			})
		})
	}
}

func TestRunOwnedSkipRestoresOnlyAfterProvenGroupDrain(t *testing.T) {
	for _, tc := range []struct {
		name       string
		unsettled  bool
		knownEarly bool
	}{
		{name: "writer ended"},
		{name: "uncertainty learned during the drain", unsettled: true},
		{name: "uncertainty known before task retirement", unsettled: true, knownEarly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, dir := shellPlan(t, &model.Space{Name: "libs", OnSkipScript: []string{"inspect skip"}})
				file := filepath.Join(dir, groupRestorationFile)
				require.NoError(t, os.WriteFile(file, []byte("edited before skip"), 0o600))
				r := newRunFor(p, map[string]bool{"core": true}, &fakeRunner{})
				r.IsRunOwnedFolder = func(*plan.Release) bool { return true }
				reverter := &groupRestorationReverter{}
				r.Reverter = reverter
				var observedSkip atomic.Value
				observedSkip.Store("")
				r.Runner = groupLaneRunner(func(_ context.Context, _, _ string) error {
					data, err := os.ReadFile(file)
					observedSkip.Store(string(data))
					return err
				})
				const pkg = "core"
				releaseLate := make(chan struct{})
				scope := NewGroupExecution(1)
				writeResult := make(chan error, 1)
				scope.unsettled.Store(tc.knownEarly)
				scope.drains.Go(func() {
					<-releaseLate
					writeResult <- os.WriteFile(file, []byte(groupRestorationLate), 0o600)
					if tc.unsettled {
						scope.unsettled.Store(true)
					}
				})
				// Retire the earlier logical task while its group remains live.
				r.enter(pkg)
				worker := &taskCtx{run: r, t: task{pkg: pkg, kind: taskBuild}, rel: p.Releases[pkg], groupExecution: scope}
				worker.finishTask(t.Context(), r.results[pkg])
				// The skip has no group of its own. It still owns a restoration.
				r.results[pkg].Status = StatusSkipped
				skip := &taskCtx{run: r, t: task{pkg: pkg, kind: taskPublish}, rel: p.Releases[pkg], log: r.runLog}
				done := make(chan struct{})
				go func() {
					defer close(done)
					r.reportBlocked(t.Context(), skip, admission{isStarted: true, blocker: "provider"})
				}()
				synctest.Wait()
				assert.Zero(t, reverter.calls.Load(), "skip must wait for the other task's group")
				assert.Empty(t, observedSkip.Load())
				if assert.True(t, r.mu.TryLock(), "restoration must not wait while holding the run mutex") {
					r.mu.Unlock()
				}
				close(releaseLate)
				<-done
				require.NoError(t, <-writeResult)
				data, err := os.ReadFile(file)
				require.NoError(t, err)
				if tc.unsettled {
					require.Zero(t, reverter.calls.Load())
					require.Empty(t, observedSkip.Load())
					require.ErrorIs(t, r.outcomeErr, script.ErrProcessGroupUnsettled)
					require.Equal(t, groupRestorationLate, string(data))
					return
				}
				require.EqualValues(t, 1, reverter.calls.Load())
				require.Equal(t, groupRestorationOriginal, string(data))
				require.Equal(t, groupRestorationOriginal, observedSkip.Load())
			})
		})
	}
}
