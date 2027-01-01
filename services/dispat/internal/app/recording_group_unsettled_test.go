// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestRootRecordingKeepsOrderAndWarnsForLateUnsettledGroupMember(t *testing.T) {
	for _, tc := range []struct {
		name        string
		interruptAt string
	}{
		{name: "live"},
		{name: "interrupted before release commit", interruptAt: "commitLate"},
		{name: "interrupted before push", interruptAt: "pushLate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enabled := true
			cfg := &config.File{BuildConcurrency: 1, Commit: &config.CommitConfig{Enabled: &enabled, Push: true},
				Run: &config.RunConfig{
					BeforeCommit: []string{"commitGroup"}, AfterCommit: []string{"afterCommit"},
					BeforePush: []string{"pushGroup"}, AfterPush: []string{"afterPush"},
				},
				Scripts: map[string]config.Script{
					"commitOK": {"commitOK"}, "commitLate": {"commitLate"}, "afterCommit": {"afterCommit"},
					"pushOK": {"pushOK"}, "pushLate": {"pushLate"}, "afterPush": {"afterPush"},
				},
				ScriptGroups: map[string]public.ScriptGroupConfig{
					"commitGroup": {Members: []string{"commitOK", "commitLate"}, Settle: "any"},
					"pushGroup":   {Members: []string{"pushOK", "pushLate"}, Settle: "any"},
				},
			}
			root, a := guardRepo(t, cfg)
			remote := addRecordBareRemote(t, root, "origin")
			initial := recordGit(t, root, "rev-parse", "HEAD")
			pkgDir := filepath.Join(root, "pkg")
			require.NoError(t, os.MkdirAll(pkgDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "CHANGELOG.md"), []byte("# core\n"), 0o644))
			var logs bytes.Buffer
			var mu sync.Mutex
			var commands []string
			var prematureCommit, pushBeforeCommit bool
			run, cancel := context.WithCancel(t.Context())
			defer cancel()
			runner := rootGroupCommand(func(ctx context.Context, command string) error {
				mu.Lock()
				commands = append(commands, command)
				mu.Unlock()
				if command == "commitLate" {
					head, err := a.git.HeadSHA(ctx)
					if err != nil {
						return err
					}
					prematureCommit = head != initial
				}
				if command == "pushLate" {
					head, err := a.git.HeadSHA(ctx)
					if err != nil {
						return err
					}
					pushBeforeCommit = head == initial
				}
				if command == tc.interruptAt {
					cancel()
					<-ctx.Done()
				}
				if command == "commitLate" || command == "pushLate" {
					return fmt.Errorf("%s: %w", command, script.ErrProcessGroupUnsettled)
				}
				return nil
			})
			hooks := &runHooks{cfg: cfg, runner: runner, root: root, log: zerolog.New(zerolog.SyncWriter(&logs))}
			recordCtx, stopRecording := detachRecording(run)
			defer stopRecording()
			observed, stopObserving := newRecordHooks(recordCtx, run)
			defer stopObserving()
			rel := &plan.Release{Pkg: &model.Package{Name: "core", Dir: pkgDir, Space: &model.Space{Name: "libs"}},
				Channel: "stable", Next: ccme.Version{Minor: 1}, Bump: ccme.BumpMinor, NewWork: true}
			pl := &plan.Plan{Order: []string{"core"}, Releases: map[string]*plan.Release{"core": rel}}
			results := map[string]*release.Result{"core": {Name: "core", Status: release.StatusPublished}}
			crit := &criticals{}

			a.finalize(recordCtx, finalizer{remote: "origin", hooks: hooks, crit: crit, observed: observed}, pl, results)

			require.Zero(t, crit.len(), "%v", crit.err())
			require.False(t, prematureCommit)
			head := recordGit(t, root, "rev-parse", "HEAD")
			require.NotEqual(t, initial, head)
			require.Equal(t, head, recordGit(t, remote, "rev-parse", "refs/heads/main"))
			require.Equal(t, head, recordGit(t, remote, "rev-parse", rel.TagName()+"^{commit}"))
			wantWarnings := []string{"beforeCommit"}
			switch tc.interruptAt {
			case "commitLate":
				require.ErrorIs(t, run.Err(), context.Canceled)
				require.Equal(t, []string{"commitOK", "commitLate"}, commands)
			case "pushLate":
				require.ErrorIs(t, run.Err(), context.Canceled)
				require.Equal(t, []string{"commitOK", "commitLate", "afterCommit", "pushOK", "pushLate"}, commands)
				require.False(t, pushBeforeCommit)
				wantWarnings = append(wantWarnings, "beforePush")
			default:
				require.NoError(t, run.Err())
				require.Equal(t, []string{"commitOK", "commitLate", "afterCommit", "pushOK", "pushLate", "afterPush"}, commands)
				require.False(t, pushBeforeCommit)
				wantWarnings = append(wantWarnings, "beforePush")
			}
			seen := make(map[string]bool)
			for _, line := range bytes.Split(bytes.TrimSpace(logs.Bytes()), []byte{'\n'}) {
				if len(line) == 0 {
					continue
				}
				var entry struct{ Level, Stage, Error string }
				require.NoError(t, json.Unmarshal(line, &entry), "%s", line)
				if entry.Level == "warn" && strings.Contains(entry.Error, script.ErrProcessGroupUnsettled.Error()) {
					seen[entry.Stage] = true
				}
			}
			for _, stage := range wantWarnings {
				require.True(t, seen[stage], "missing unsettled warning at %s: %s", stage, logs.String())
			}
		})
	}
}
