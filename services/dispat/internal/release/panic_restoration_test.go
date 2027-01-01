// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	panicRestorationWinner  = "complete the group winner"
	panicRestorationWriter  = "write from the late group member"
	panicRestorationPanic   = "panic after the group settles"
	panicRestorationSibling = "write from the independent sibling"
	panicRestorationOnFail  = "unexpected panic outcome hook"
)

type panicRestorationReverter func(context.Context, string) error

func (restore panicRestorationReverter) RevertDir(ctx context.Context, dir string) error {
	return restore(ctx, dir)
}

func TestPanicRestorationWaitsForPackageWriters(t *testing.T) {
	for _, tc := range []struct {
		name         string
		isSibling    bool
		siblingFirst bool
		unsettled    bool
		revert       bool
		group        bool
		physical     bool
	}{
		{name: "panic after its own group settles", revert: true, group: true},
		{name: "sibling retires after the panic member writes", isSibling: true, revert: true, group: true},
		{name: "last sibling retires while the panic member still writes", isSibling: true, siblingFirst: true, revert: true, group: true},
		{name: "late process cannot be proved stopped", unsettled: true, revert: true, group: true},
		{name: "without a group", revert: true},
		{name: "reuses existing local capacity", revert: true, physical: true},
		{name: "without requested restoration", group: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				space := &model.Space{Name: "libs", RevertOnFail: tc.revert,
					BuildScript: []string{panicRestorationPanic}, OnFailScript: []string{panicRestorationOnFail}}
				if tc.group {
					space.BuildScript = []string{panicRestorationWinner, panicRestorationWriter, panicRestorationPanic}
					space.StageScriptGroups = map[string][]model.ScriptSpan{"build": {
						{Settle: model.SettleAny, Members: []model.ScriptMember{
							{Name: "winner", Commands: []string{panicRestorationWinner}},
							{Name: "writer", Commands: []string{panicRestorationWriter}},
						}},
						{Commands: []string{panicRestorationPanic}},
					}}
				}
				if tc.isSibling {
					space.UserStages = []model.UserStage{{Name: "lint", Commands: []string{panicRestorationSibling}}}
					space.PublishScript = []string{"unused publish"}
					space.StageGraph = graphOf(t, spec("version"), spec("build"), spec("publish"),
						spec("lint", after("version"), parallel("build")))
				}
				p, root := shellPlan(t, space)
				file := filepath.Join(root, groupRestorationFile)
				require.NoError(t, os.WriteFile(file, []byte("edited before panic"), 0o600))
				writerStarted, releaseWriter := make(chan struct{}), make(chan struct{})
				siblingStarted, releaseSibling := make(chan struct{}), make(chan struct{})
				writes := make(chan error, 2)
				var sawPanic, sawHook, sawRevert atomic.Bool
				var reserved atomic.Int32
				e := newExecutor(execSpec{Build: 3, Publish: 1})
				var released atomic.Int32
				if tc.physical {
					e.LocalTaskLifecycle = func(_ context.Context, id string) (func(context.Context, string) error, error) {
						return func(context.Context, string) error {
							if id == taskGraphID(task{pkg: "core", kind: taskBuild}) {
								assert.True(t, sawRevert.Load(), "restore must precede physical release")
								released.Add(1)
							}
							return nil
						}, nil
					}
				}
				e.LocalOutcomeHookLifecycle = func(ctx context.Context, pkg, hook string) (func(context.Context, string) error, error) {
					reserved.Add(1)
					assert.NoError(t, ctx.Err(), "panic cleanup must still be able to reserve capacity")
					assert.Equal(t, "core", pkg)
					assert.Empty(t, hook, "restoring after panic runs no outcome hook")
					return func(context.Context, string) error { return nil }, nil
				}
				e.Reverter = panicRestorationReverter(func(ctx context.Context, dir string) error {
					sawRevert.Store(true)
					assert.NoError(t, ctx.Err())
					deadline, ok := ctx.Deadline()
					assert.True(t, ok)
					assert.Equal(t, panicRevertTimeout, time.Until(deadline))
					return os.WriteFile(filepath.Join(dir, groupRestorationFile), []byte(groupRestorationOriginal), 0o600)
				})
				e.Runner = groupLaneRunner(func(_ context.Context, _, command string) error {
					switch command {
					case panicRestorationWinner:
						<-writerStarted
					case panicRestorationWriter:
						close(writerStarted)
						<-releaseWriter
						err := os.WriteFile(file, []byte(groupRestorationLate), 0o600)
						writes <- err
						if tc.unsettled {
							return script.ErrProcessGroupUnsettled
						}
						return err
					case panicRestorationPanic:
						if tc.isSibling {
							<-siblingStarted
						}
						sawPanic.Store(true)
						panic(panicRestorationPanic)
					case panicRestorationSibling:
						close(siblingStarted)
						<-releaseSibling
						err := os.WriteFile(file, []byte("last sibling contents"), 0o600)
						writes <- err
						return err
					case panicRestorationOnFail:
						sawHook.Store(true)
					}
					return nil
				})
				type completion struct {
					result *Result
					err    error
				}
				done := make(chan completion, 1)
				go func() {
					results, err := e.runWithCompiledGraph(t.Context(), p, nil)
					done <- completion{results["core"], err}
				}()
				synctest.Wait()
				assert.True(t, sawPanic.Load(), "the stage must already have panicked")
				if tc.siblingFirst {
					close(releaseSibling)
					synctest.Wait()
					require.NoError(t, <-writes)
					assert.False(t, sawRevert.Load(), "retirement of the sibling must join the earlier task's group")
				}
				if tc.group {
					assert.False(t, sawRevert.Load(), "the late writer still owns the file")
					close(releaseWriter)
					synctest.Wait()
					require.NoError(t, <-writes)
				}
				if tc.isSibling && !tc.siblingFirst {
					assert.False(t, sawRevert.Load(), "the sibling is still in flight")
					close(releaseSibling)
					synctest.Wait()
					require.NoError(t, <-writes)
				}
				got := <-done
				require.NotNil(t, got.result)
				require.Equal(t, StatusFailed, got.result.Status)
				require.ErrorContains(t, got.result.Err, panicRestorationPanic)
				require.False(t, sawHook.Load())
				data, err := os.ReadFile(file)
				require.NoError(t, err)
				if tc.unsettled {
					require.ErrorIs(t, got.err, script.ErrProcessGroupUnsettled)
				}
				if tc.revert && !tc.unsettled {
					require.True(t, sawRevert.Load())
					if tc.physical {
						require.Zero(t, reserved.Load())
						require.EqualValues(t, 1, released.Load())
					} else {
						require.EqualValues(t, 1, reserved.Load())
					}
					require.Equal(t, groupRestorationOriginal, string(data))
				} else {
					require.False(t, sawRevert.Load())
					require.Zero(t, reserved.Load())
					require.Equal(t, groupRestorationLate, string(data))
				}
			})
		})
	}
}
