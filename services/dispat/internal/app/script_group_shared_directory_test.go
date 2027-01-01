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
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestLocalScriptGroupSharesLiveWritesBeforeEitherMemberEnds(t *testing.T) {
	written, replaced := make(chan struct{}), make(chan struct{})
	var live string
	work := localGroupFixture(t, func(ctx context.Context, dir, cmd string, _ []string) error {
		assert.Equal(t, live, dir)
		path := filepath.Join(dir, "shared")
		switch cmd {
		case "prepare":
			assert.NoError(t, os.WriteFile(path, []byte("first"), 0o600))
			close(written)
			select {
			case <-replaced:
			case <-ctx.Done():
				return ctx.Err()
			}
			data, err := os.ReadFile(path)
			assert.NoError(t, err)
			assert.Equal(t, "second", string(data))
		case "two --watch":
			select {
			case <-written:
			case <-ctx.Done():
				return ctx.Err()
			}
			data, err := os.ReadFile(path)
			assert.NoError(t, err)
			assert.Equal(t, "first", string(data))
			assert.NoError(t, os.WriteFile(path, []byte("second"), 0o600))
			close(replaced)
		case "one --watch":
		default:
			return errors.New("unexpected command")
		}
		return nil
	})
	live = work.covered["a"].Pkg.Dir
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	report, err := work.app.runSweep(ctx, work.pl, []string{"a"}, work, sweepOptions{Budget: 2})
	require.NoError(t, err)
	require.Equal(t, 1, report.Ran)
	data, err := os.ReadFile(filepath.Join(live, "shared"))
	require.NoError(t, err)
	require.Equal(t, "second", string(data))
}

func TestScriptGroupExecKeepsSelectedDirectoryAfterFailure(t *testing.T) {
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
	  "first":"pwd -P > first-dir && echo first > shared && exit 7",
	  "late":"pwd -P > late-dir && grep -qx first shared && echo second > shared",
	  "checks":{"group":["first","late"]}
	}}`), &cfg))
	app := execRepo(t, &cfg)
	in := LocationPath("packages/core")
	code, err := app.Exec(t.Context(), ExecOptions{Dir: app.root, In: &in, Script: "checks"})
	require.NoError(t, err)
	require.Equal(t, 7, code)
	dir := filepath.Join(app.root, "packages", "core")
	physical, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	for name, want := range map[string]string{"first-dir": physical + "\n", "late-dir": physical + "\n", "shared": "second\n"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		require.Equal(t, want, string(data), name)
	}
}
