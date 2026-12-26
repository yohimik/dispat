package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	runIdentityErrorsEndpoint = "https://127.0.0.1:43881"
	runIdentityErrorsListen   = "127.0.0.1:43881"
)

// runIdentityErrorsApp is a distributed App whose run has started. With
// isRepository false its root holds no Git repository.
func runIdentityErrorsApp(t *testing.T, isRepository bool) *App {
	t.Helper()
	root := t.TempDir()
	if isRepository {
		fixtureGit(t, root, "init", "-q")
	}
	a := newTestApp(root, &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}, zerolog.Nop())
	a.startExecutionRun()
	return a
}

func runIdentityErrorsRunsDir(a *App) string {
	return filepath.Join(a.root, ".git", firstRunJournalApplicationDirectoryName, firstRunJournalRunsDirectoryName)
}

func TestRunIdentityErrorsPrepareRefusesWithoutADurableNewIdentity(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	tests := []struct {
		name         string
		isRepository bool
		endpoint     string
		prepare      func(t *testing.T, a *App)
		want         string
	}{
		{"no endpoint", true, "", nil, firstRunInvalidReturnIdentityErrorText},
		{"no run", true, runIdentityErrorsEndpoint, func(_ *testing.T, a *App) { a.runID = "" },
			firstRunInvalidReturnIdentityErrorText},
		{"identity already prepared", true, runIdentityErrorsEndpoint, func(_ *testing.T, a *App) {
			a.returnJournal = &firstRunJournal{}
		}, firstRunInvalidReturnIdentityErrorText},
		{"plain http endpoint", true, "http://127.0.0.1:43881", nil, "first-node return listen address is invalid"},
		{"no repository", false, runIdentityErrorsEndpoint, nil, "resolving private Git directory for first-node identity"},
		{"shared journal directory", true, runIdentityErrorsEndpoint, func(t *testing.T, a *App) {
			require.NoError(t, os.MkdirAll(runIdentityErrorsRunsDir(a), firstRunJournalPrivateDirectoryMode))
			require.NoError(t, os.Chmod(filepath.Dir(runIdentityErrorsRunsDir(a)), runJournalErrorsSharedDirMode))
		}, "is not owner-only"},
		{"identity file of the same run exists", true, runIdentityErrorsEndpoint, func(t *testing.T, a *App) {
			dir := filepath.Join(runIdentityErrorsRunsDir(a), a.runID)
			require.NoError(t, os.MkdirAll(dir, firstRunJournalPrivateDirectoryMode))
			require.NoError(t, os.WriteFile(filepath.Join(dir, firstRunJournalIdentityFileName), nil, firstRunJournalPrivateFileMode))
		}, "already has an identity; resume or reconcile it"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			a := runIdentityErrorsApp(t, test.isRepository)
			if test.prepare != nil {
				test.prepare(t, a)
			}
			prior := a.returnJournal
			err := a.prepareFirstRunIdentity(t.Context(), test.endpoint, runIdentityErrorsListen)
			require.ErrorContains(t, err, test.want)
			require.Same(t, prior, a.returnJournal, "a refused identity is never installed")
			if test.isRepository && a.runID != "" && prior == nil {
				_ = os.Chmod(filepath.Dir(runIdentityErrorsRunsDir(a)), firstRunJournalPrivateDirectoryMode)
				journal, err := openFirstRunJournal(filepath.Join(a.root, ".git"), a.runID)
				require.NoError(t, err, "the refused preparation released its locks")
				require.NoError(t, journal.close())
			}
		})
	}
}

func TestRunIdentityErrorsPrepareIsANoOpForALocalRun(t *testing.T) {
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	require.NoError(t, a.prepareFirstRunIdentity(t.Context(), "", ""))
	require.Nil(t, a.returnJournal)
	require.NoError(t, a.finishFirstRunIdentity(true))
}

func TestRunIdentityErrorsReopenRefusesAnUnreadableRetainedRun(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	_, _, err := reopenActiveFirstRunIdentity(t.Context(), nil)
	require.ErrorContains(t, err, firstRunMissingGitStoreErrorText)

	missing := &gitx.LocalGitx{Dir: t.TempDir()}
	_, _, err = reopenActiveFirstRunIdentity(t.Context(), missing)
	require.Error(t, err, "a directory without a repository has no private journal")

	a := runIdentityErrorsApp(t, true)
	journal, identity, err := reopenActiveFirstRunIdentity(t.Context(), a.git)
	require.NoError(t, err)
	require.Nil(t, journal, "no active run is nothing to reopen")
	require.Empty(t, identity.Run)

	base := runIdentityErrorsRunsDir(a)
	require.NoError(t, os.MkdirAll(base, firstRunJournalPrivateDirectoryMode))
	active := filepath.Join(base, firstRunJournalActiveLocatorFileName)
	require.NoError(t, os.WriteFile(active, []byte(a.runID), runJournalErrorsSharedMode))
	require.NoError(t, os.Chmod(active, runJournalErrorsSharedMode))
	_, _, err = reopenActiveFirstRunIdentity(t.Context(), a.git)
	require.ErrorContains(t, err, firstRunJournalUnsafeActiveLocatorErrorText)

	require.NoError(t, os.Chmod(active, firstRunJournalPrivateFileMode))
	runDir := filepath.Join(base, a.runID)
	require.NoError(t, os.Mkdir(runDir, runJournalErrorsSharedDirMode))
	require.NoError(t, os.Chmod(runDir, runJournalErrorsSharedDirMode))
	_, _, err = reopenActiveFirstRunIdentity(t.Context(), a.git)
	require.ErrorContains(t, err, "is not owner-only")

	require.NoError(t, os.Chmod(runDir, firstRunJournalPrivateDirectoryMode))
	journal, _, err = reopenActiveFirstRunIdentity(t.Context(), a.git)
	require.ErrorIs(t, err, os.ErrNotExist, "an active run without its identity cannot be adopted")
	require.Nil(t, journal)
	reopened, err := openFirstRunJournal(filepath.Join(a.root, ".git"), a.runID)
	require.NoError(t, err, "the refused reopen released its locks")
	require.NoError(t, reopened.close())
}
