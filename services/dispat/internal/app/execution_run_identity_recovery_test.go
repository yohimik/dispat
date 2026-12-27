//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestFirstRunCertificateFailureAbandonsOnlyItsUnwrittenLocator(t *testing.T) {
	a := runIdentityErrorsApp(t, true)
	ctx := t.Context()
	// The endpoint has a usable host and port but a Unicode U-label is
	// not representable in the certificate's IA5String DNS name.
	const endpoint = "https://münchen.invalid:43881"
	bind, err := ValidateReturnAddress(endpoint, runIdentityErrorsListen)
	require.NoError(t, err)
	require.Equal(t, runIdentityErrorsListen, bind)
	run := a.runID
	require.ErrorContains(t, a.prepareFirstRunIdentity(ctx, endpoint, bind), "creating first-node return identity")
	require.Nil(t, a.returnJournal)
	base := runIdentityErrorsRunsDir(a)
	require.NoFileExists(t, filepath.Join(base, firstRunJournalActiveLocatorFileName))
	require.NoFileExists(t, filepath.Join(base, run, firstRunJournalIdentityFileName))

	require.NoError(t, a.prepareFirstRunIdentity(ctx, runIdentityErrorsEndpoint, runIdentityErrorsListen))
	t.Cleanup(func() { _ = a.returnJournal.close() })
	id, err := a.returnJournal.read()
	require.NoError(t, err)
	require.Equal(t, run, id.Run)
	require.Equal(t, runIdentityErrorsEndpoint, id.Endpoint)
	require.NotEmpty(t, id.CertPin)
	active, err := os.ReadFile(filepath.Join(base, firstRunJournalActiveLocatorFileName))
	require.NoError(t, err)
	require.Equal(t, run, string(active))
}

func TestPriorFirstRunReconciliationRequiresGitForDistributedRuns(t *testing.T) {
	root := t.TempDir()
	ctx := t.Context()
	local := newTestApp(root, &config.File{}, zerolog.Nop())
	require.NoError(t, local.reconcilePriorFirstRun(ctx))
	distributed := newTestApp(root, &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}, zerolog.Nop())
	_, want := distributed.git.GitDir(ctx)
	require.Error(t, want)
	require.EqualError(t, distributed.reconcilePriorFirstRun(ctx), want.Error())
	require.NoDirExists(t, filepath.Join(root, ".git"))
}
