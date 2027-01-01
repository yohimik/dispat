// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestLocalGroupSettleOverrideSelectsOnlyForThisRun(t *testing.T) {
	for _, tc := range []struct {
		configured, override string
		wantFailed           int
	}{
		{"any", "race", 1},
		{"any", "all", 1},
		{"all", "any", 0},
	} {
		t.Run(tc.configured+" to "+tc.override, func(t *testing.T) {
			var calls []string
			work := configuredLocalSettle(t, tc.configured, func(_ context.Context, _, cmd string, _ []string) error {
				calls = append(calls, cmd)
				if cmd == "one --watch" {
					return errors.New("first failure")
				}
				return nil
			})
			work.settle = tc.override
			report, err := work.app.runSweep(t.Context(), work.pl, []string{"a"}, work, sweepOptions{Budget: 1})
			require.NoError(t, err)
			require.Equal(t, tc.wantFailed, report.Failed)
			require.Equal(t, []string{"one --watch", "two --watch"}, calls)
			require.Equal(t, tc.configured, work.covered["a"].Pkg.Space.ScriptGroupSettle("lint"))
		})
	}
}

func TestExecScriptGroupSuccessfulRaceDrainsInPlace(t *testing.T) {
	const document = `{"scripts":{"one":"a","two":"b","three":"c","join":{"group":["one","two","three"],"settle":"all"}}}`
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(document), &cfg))
	a := execRepo(t, &cfg)
	lateFailure := exitErr(t, 7)
	var calls, dirs []string
	runner := localGroupRunner(func(_ context.Context, dir, cmd string, _ []string) error {
		calls = append(calls, cmd)
		dirs = append(dirs, dir)
		path := filepath.Join(dir, "edited")
		if cmd != "a" {
			prior, err := os.ReadFile(path)
			assert.NoError(t, err)
			assert.Equal(t, map[string]string{"b": "a", "c": "b"}[cmd], string(prior))
		}
		assert.NoError(t, os.WriteFile(path, []byte(cmd), 0600))
		if cmd == "b" {
			return lateFailure
		}
		return nil
	})
	code, err := a.Exec(t.Context(), ExecOptions{
		Dir: a.root, Script: "join", Settle: "race", Runner: runner, OnFailure: "unexpected",
	})
	require.NoError(t, err)
	require.Zero(t, code)
	require.Equal(t, []string{"a", "b", "c"}, calls)
	require.Equal(t, []string{a.root, a.root, a.root}, dirs)
	data, err := os.ReadFile(filepath.Join(a.root, "edited"))
	require.NoError(t, err)
	require.Equal(t, "c", string(data))
}
