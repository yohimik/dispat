// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func configuredLocalSettle(t *testing.T, mode string, runner localGroupRunner) *scriptWork {
	t.Helper()
	work := localGroupFixture(t, runner)
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{"lint":{"group":["first","second"],"settle":"`+mode+`"},"first":"one","second":"two"}}`), &cfg))
	space := work.covered["a"].Pkg.Space
	space.Scripts, space.ScriptGroups = cfg.Scripts, cfg.ScriptGroups
	return work
}

func TestLocalGroupSettleReleasesBeforeLateFailure(t *testing.T) {
	for _, mode := range []string{"any", "race"} {
		t.Run(mode, func(t *testing.T) {
			ready, consumed := make(chan struct{}), make(chan struct{})
			var log bytes.Buffer
			late := false
			work := configuredLocalSettle(t, mode, func(ctx context.Context, dir, cmd string, env []string) error {
				switch cmd {
				case "one --watch":
					assert.NoError(t, os.WriteFile(filepath.Join(dir, "result"), []byte("late"), 0600))
					close(ready)
					select {
					case <-consumed:
					case <-ctx.Done():
						return ctx.Err()
					}
					assert.NoError(t, os.WriteFile(filepath.Join(dir, "result"), []byte("after consumer"), 0600))
					late = true
					assert.NoError(t, localGroupWrite(env, "ignored"))
					return errors.New("late fault")
				case "two --watch":
					select {
					case <-ready:
					case <-ctx.Done():
						return ctx.Err()
					}
					assert.NoError(t, os.WriteFile(filepath.Join(dir, "result"), []byte("winner"), 0600))
					return localGroupWrite(env, "winner")
				case "run lint --watch":
					data, err := os.ReadFile(filepath.Join(dir, "../a/result"))
					assert.NoError(t, err)
					assert.Equal(t, "winner", string(data))
					close(consumed)
					return nil
				default:
					return errors.New("unexpected command")
				}
			})
			work.app.log = zerolog.New(zerolog.SyncWriter(&log))
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			report, err := work.app.runSweep(ctx, work.pl, work.pl.Order, work, sweepOptions{Budget: 2})
			require.NoError(t, err)
			require.Equal(t, 2, report.Ran)
			require.True(t, late)
			require.Contains(t, log.String(), "late fault")
			require.Contains(t, log.String(), `"level":"warn"`)
			for _, rel := range work.covered {
				require.Equal(t, []plan.Output{{Name: "CHOICE", Value: "winner", Source: "a:run:second"}}, rel.Outputs)
			}
			data, err := os.ReadFile(filepath.Join(work.covered["a"].Pkg.Dir, "result"))
			require.NoError(t, err)
			require.Equal(t, "after consumer", string(data))
		})
	}
}

func TestLocalGroupSettleOneSlotKeepsBothWritesAndOnlyDecidingExport(t *testing.T) {
	for _, tc := range []struct {
		mode   string
		want   string
		failed int
	}{{"any", "two --watch", 0}, {"race", "one --watch", 1}} {
		t.Run(tc.mode, func(t *testing.T) {
			var calls []string
			work := configuredLocalSettle(t, tc.mode, func(_ context.Context, dir, cmd string, env []string) error {
				calls = append(calls, cmd)
				assert.NoError(t, os.WriteFile(filepath.Join(dir, "result"), []byte(cmd), 0600))
				assert.NoError(t, localGroupWrite(env, cmd))
				if cmd == "one --watch" {
					return errors.New("first failure")
				}
				return nil
			})
			report, err := work.app.runSweep(t.Context(), work.pl, []string{"a"}, work, sweepOptions{Budget: 1, OnError: OnErrorContinue})
			require.NoError(t, err)
			require.Equal(t, tc.failed, report.Failed)
			require.Equal(t, []string{"one --watch", "two --watch"}, calls)
			rel := work.covered["a"]
			data, err := os.ReadFile(filepath.Join(rel.Pkg.Dir, "result"))
			require.NoError(t, err)
			require.Equal(t, "two --watch", string(data))
			require.Len(t, rel.Outputs, 1)
			require.Equal(t, tc.want, rel.Outputs[0].Value)
		})
	}
}

func TestLocalGroupSettleAnyExhaustionKeepsDeclarationOrder(t *testing.T) {
	work := configuredLocalSettle(t, "any", nil)
	rel := work.covered["a"]
	g := &localScriptGroup{
		sweep:  &sweep{app: work.app, groups: newLocalScriptGroups(work, 2), onError: OnErrorContinue},
		frozen: rel, members: rel.Pkg.Space.ScriptGroup("lint"), finished: make(chan localScriptResult, 2),
	}
	for _, i := range []int{1, 0} {
		name := g.members[i].Name
		require.NoError(t, os.WriteFile(filepath.Join(rel.Pkg.Dir, name), []byte("partial"), 0600))
		g.finished <- localScriptResult{index: i, outputs: []plan.Output{{Name: "CHOICE", Value: name}}, err: errors.New(name + " fault")}
	}
	err := g.settle(t.Context(), rel)
	g.sweep.groups.drain.Wait()
	require.ErrorContains(t, err, "first fault")
	require.ErrorContains(t, err, "second fault")
	require.Less(t, strings.Index(err.Error(), "first fault"), strings.Index(err.Error(), "second fault"))
	require.Empty(t, rel.Outputs)
	for _, name := range []string{"first", "second"} {
		require.FileExists(t, filepath.Join(rel.Pkg.Dir, name))
	}
}
