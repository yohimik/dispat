// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalScriptGroupPreservesReadOnlyFilesThroughDrain(t *testing.T) {
	for _, outcome := range []string{"success", "failure", "interrupt"} {
		t.Run(outcome, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			const hidden = ".npmrc"
			const contents = "fixture-only\n"
			dirs := make(chan string, 2)
			work := localGroupFixture(t, func(_ context.Context, dir, command string, _ []string) error {
				if command != "prepare" && command != "two --watch" {
					return nil
				}
				// runPlan places each package under libs/<name>.
				dirs <- dir
				root := filepath.Dir(filepath.Dir(dir))
				data, err := os.ReadFile(filepath.Join(root, "readonly", hidden))
				assert.NoError(t, err)
				assert.Equal(t, contents, string(data))
				if command == "prepare" {
					switch outcome {
					case "failure":
						return errors.New("member failed")
					case "interrupt":
						cancel()
						return ctx.Err()
					}
				}
				return nil
			})
			dir := filepath.Join(work.app.root, "readonly")
			require.NoError(t, os.Mkdir(dir, 0700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, hidden), []byte(contents), 0600))
			t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
			require.NoError(t, os.Chmod(dir, 0555))
			before, err := os.Stat(dir)
			require.NoError(t, err)
			report, err := work.app.runSweep(ctx, work.pl, work.pl.Order, work, sweepOptions{Budget: 1})
			if outcome == "interrupt" {
				require.ErrorIs(t, err, context.Canceled)
				require.Len(t, dirs, 1)
			} else {
				require.NoError(t, err)
				require.Len(t, dirs, 2)
				if outcome == "failure" {
					require.Equal(t, []string{"a"}, report.FailedPackages)
				} else {
					require.Zero(t, report.Failed)
				}
			}
			close(dirs)
			for cwd := range dirs {
				require.Equal(t, work.covered["a"].Pkg.Dir, cwd)
			}
			after, err := os.Stat(dir)
			require.NoError(t, err)
			require.Equal(t, before.Mode(), after.Mode())
			data, err := os.ReadFile(filepath.Join(dir, hidden))
			require.NoError(t, err)
			require.Equal(t, contents, string(data))
		})
	}
}
