// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestSyncLockDiscardedOutputs(t *testing.T) {
	const malformed = `test -f "$DISPAT_OUTPUT" && printf '%s\n' 'VALID=value' 'not an export' > "$DISPAT_OUTPUT"`
	modes := []struct {
		name string
		run  func(context.Context, *App, *plan.Plan) error
	}{
		{"standalone", func(ctx context.Context, a *App, p *plan.Plan) error {
			return a.syncLock(ctx, p, p.Order)
		}},
		{"closing", func(ctx context.Context, a *App, p *plan.Plan) error {
			results := map[string]*release.Result{}
			for _, name := range p.Order {
				results[name] = &release.Result{Status: release.StatusPublished, IsSyncLockRun: true}
			}
			return a.rerunSyncLocks(ctx, closingRecord{plan: p, results: results})
		}},
	}
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			t.Run("malformed line warns and the next package runs", func(t *testing.T) {
				app, p, logs := discardedSyncLockFixture(t, malformed)
				require.NoError(t, mode.run(t.Context(), app, p))
				marker, err := os.ReadFile(filepath.Join(p.Releases["second"].Pkg.Dir, "second-ran"))
				require.NoError(t, err)
				require.Equal(t, "ran", string(marker))

				type outputWarning struct {
					Level   string `json:"level"`
					Message string `json:"message"`
					Package string `json:"package"`
					Stage   string `json:"stage"`
					Error   string `json:"error"`
				}
				var warnings []outputWarning
				for _, row := range bytes.Split(bytes.TrimSpace(logs.Bytes()), []byte("\n")) {
					var event outputWarning
					require.NoError(t, json.Unmarshal(row, &event))
					if event.Level == "warn" && event.Message == "script outputs invalid (not fatal)" {
						warnings = append(warnings, event)
					}
				}
				require.Len(t, warnings, 1, logs.String())
				require.Equal(t, "first", warnings[0].Package)
				require.Equal(t, "syncLock", warnings[0].Stage)
				require.Contains(t, warnings[0].Error, `line 2:`)
				require.Contains(t, warnings[0].Error, `"not an export"`)
			})
			t.Run("command exit remains fatal", func(t *testing.T) {
				app, p, logs := discardedSyncLockFixture(t, malformed+" && exit 19")
				require.ErrorContains(t, mode.run(t.Context(), app, p), "exit status 19")
				require.NoFileExists(t, filepath.Join(p.Releases["second"].Pkg.Dir, "second-ran"))
				require.NotContains(t, logs.String(), "script outputs invalid (not fatal)")
			})
			t.Run("unreadable output file remains fatal", func(t *testing.T) {
				app, p, logs := discardedSyncLockFixture(t, `rm "$DISPAT_OUTPUT"`)
				require.ErrorIs(t, mode.run(t.Context(), app, p), os.ErrNotExist)
				require.NoFileExists(t, filepath.Join(p.Releases["second"].Pkg.Dir, "second-ran"))
				require.NotContains(t, logs.String(), "script outputs invalid (not fatal)")
			})
		})
	}
}

func discardedSyncLockFixture(t *testing.T, firstCommand string) (*App, *plan.Plan, *bytes.Buffer) {
	t.Helper()
	logs := new(bytes.Buffer)
	a := &App{cfg: &config.File{Shell: []string{"sh", "-c"}}, log: zerolog.New(logs)}
	p := &plan.Plan{
		Order:    []string{"first", "second"},
		Releases: map[string]*plan.Release{},
	}
	commands := []string{firstCommand, `printf '%s' ran > second-ran`}
	for i, name := range p.Order {
		p.Releases[name] = &plan.Release{Pkg: &model.Package{
			Name: name,
			Dir:  t.TempDir(),
			Space: &model.Space{
				AutoVersion: &model.AutoVersion{SyncLock: []string{commands[i]}},
			},
		}}
	}
	return a, p, logs
}
