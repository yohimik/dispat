package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const fleetCleanupTestFailure = "the fixture refuses the release lock deletion"

func TestFleetLockRefusalLogsCleanupResults(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ambiguous bool
		message   string
	}{
		{name: "remote tag is already held", message: "fleet release lock acquisition failed"},
		{name: "ambiguous push destination", ambiguous: true, message: "unable to create the fleet release lock tag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, logs := newFleetCleanupLogFixture(t)
			first, second, refused := w.byName["first"], w.byName["second"], w.byName["third"]
			firstRemote := recordGit(t, first.repo.Root, "remote", "get-url", "origin")
			secondRemote := recordGit(t, second.repo.Root, "remote", "get-url", "origin")
			refusedRemote := recordGit(t, refused.repo.Root, "remote", "get-url", "origin")
			denyFleetLockDeletion(t, firstRemote)
			ref := "refs/tags/" + release.LockTagName
			if tc.ambiguous {
				recordGit(t, refused.repo.Root, "remote", "set-url", "--add", "--push", "origin", refusedRemote)
				recordGit(t, refused.repo.Root, "remote", "set-url", "--add", "--push", "origin", secondRemote)
			} else {
				recordGit(t, refused.repo.Root, "push", "origin", "HEAD:"+ref)
			}
			unlock, err := w.acquire(t.Context())
			require.Nil(t, unlock)
			require.Error(t, err)
			require.Equal(t, "E336", config.DiagnosticCode(err))
			require.NotEmpty(t, recordGit(t, first.repo.Root, "ls-remote", "origin", ref))
			require.Empty(t, recordGit(t, second.repo.Root, "ls-remote", "origin", ref))
			require.ErrorContains(t, err, fleetCleanupTestFailure)

			event := findFleetCleanupRefusal(t, logs, tc.message)
			require.Equal(t, zerolog.LevelErrorValue, event["level"])
			require.Equal(t, "third", event["repository"])
			require.Equal(t, float64(2), event["order"])
			require.Equal(t, float64(1), event["cleanupSucceeded"])
			require.NotContains(t, event, "released")
			require.Equal(t, []any{"first"}, event["cleanupFailedRepositories"])
			require.Contains(t, event["error"], fleetCleanupTestFailure)
			if tc.ambiguous {
				require.NotContains(t, event, "repositories")
				require.NotContains(t, event, "remotes")
			} else {
				require.Equal(t, []any{"third"}, event["repositories"])
				require.Equal(t, []any{refusedRemote}, event["remotes"])
			}
		})
	}
}

func newFleetCleanupLogFixture(t *testing.T) (*workspaceRecorder, *bytes.Buffer) {
	t.Helper()
	cfg := &config.File{Commit: &config.CommitConfig{}, Run: &config.RunConfig{}}
	_, app := guardRepo(t, cfg)
	var logs bytes.Buffer
	app.log = zerolog.New(&logs)
	app.workspace = &config.Workspace{}
	for _, name := range []string{"first", "second", "third"} {
		root, _ := guardRepo(t, cfg)
		remote := t.TempDir()
		recordGit(t, remote, "init", "--bare", "-q")
		recordGit(t, root, "remote", "add", "origin", remote)
		app.workspace.Repositories = append(app.workspace.Repositories, config.Repository{
			Name: name, Root: root, Config: cfg, Commit: cfg.Commit,
		})
	}
	return app.newWorkspaceRecorder(), &logs
}

func denyFleetLockDeletion(t *testing.T, remote string) {
	t.Helper()
	hook := []byte("#!/bin/sh\n" +
		"if [ \"$1\" = refs/tags/" + release.LockTagName + " ] && [ -z \"$(printf '%s' \"$3\" | tr -d 0)\" ]; then\n" +
		"  echo '" + fleetCleanupTestFailure + "' >&2\n" +
		"  exit 1\n" +
		"fi\n")
	require.NoError(t, os.WriteFile(filepath.Join(remote, "hooks", "update"), hook, 0o755))
}

func findFleetCleanupRefusal(t *testing.T, logs *bytes.Buffer, message string) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(logs)
	var events []map[string]any
	for decoder.More() {
		var event map[string]any
		require.NoError(t, decoder.Decode(&event))
		if event["message"] == message && event["code"] == "E336" {
			events = append(events, event)
		}
	}
	require.Len(t, events, 1)
	return events[0]
}
