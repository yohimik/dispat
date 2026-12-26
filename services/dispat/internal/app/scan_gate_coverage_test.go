// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestScannerCollectsEachLinkAndRangeFailureBeforeReturning(t *testing.T) {
	const (
		file         = "go.mod"
		linked       = "module example.com/consumer\n\ngo 1.23\n\nrequire example.com/lib v1.2.3\nreplace example.com/lib => ../lib\n"
		published    = "module example.com/consumer\n\ngo 1.23\n\nrequire example.com/lib v1.2.3\n"
		version      = "v1.*"
		missing      = "v2.*"
		mode         = 0o600
		linkError    = "1 local link(s) present"
		rangeError   = "1 range(s) match"
		missingError = "no declared range matches"
		noLink       = "no local link present"
		dependency   = "example.com/lib"
	)
	root := t.TempDir()
	path := filepath.Join(root, file)
	require.NoError(t, os.WriteFile(path, []byte(linked), mode))
	var log bytes.Buffer
	opts := ScanOptions{Root: root, RootOnly: true, Log: zerolog.New(&log), VerifyUnlinked: true, ForbidRanges: []string{version}, RequireRanges: []string{version, missing}}
	err := ScanManifests(t.Context(), opts)
	for _, failure := range []string{linkError, rangeError, missingError} {
		require.ErrorContains(t, err, failure)
	}
	for _, field := range []string{plan.CodeLinkPresent, plan.CodeRangeForbidden, plan.CodeRangeMissing, dependency, missing} {
		require.Contains(t, log.String(), field)
	}
	log.Reset()
	opts.VerifyUnlinked = false
	opts.VerifyLinked = true
	opts.ForbidRanges = []string{missing}
	opts.RequireRanges = []string{version}
	require.NoError(t, ScanManifests(t.Context(), opts))
	require.NotContains(t, log.String(), plan.CodeLinkAbsent)
	require.NoError(t, os.WriteFile(path, []byte(published), mode))
	require.ErrorContains(t, ScanManifests(t.Context(), opts), noLink)
	require.Contains(t, log.String(), plan.CodeLinkAbsent)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, ScanManifests(ctx, opts), context.Canceled)
}

func TestReleaseExportUsesTheLastStageValueOnlyForItsOwner(t *testing.T) {
	const (
		owner    = "library"
		other    = "consumer"
		output   = "outputs"
		previous = "old.zip"
		body     = plan.GitHubExport + "=first.zip\nOTHER=file\n" + plan.GitHubExport + "=a.zip  b.zip\ta.zip\n"
		clear    = plan.GitHubExport + "=\n"
		expected = "a.zip b.zip"
		ignored  = "belongs to a package this invocation does not cover"
		mode     = 0o600
	)
	path := filepath.Join(t.TempDir(), output)
	t.Setenv(plan.PackageEnvVar, owner)
	t.Setenv(plan.GitHubExport, previous)
	t.Setenv(release.OutputEnvVar, path)
	var log bytes.Buffer
	a := App{log: zerolog.New(&log)}
	targets := []string{other, owner}
	require.Equal(t, previous, a.readExport(targets).value)
	require.NoError(t, os.WriteFile(path, []byte(body), mode))
	export := a.readExport(targets)
	require.Equal(t, expected, export.value)
	require.True(t, export.covers(owner))
	require.False(t, export.covers(other))
	stale := a.readExport([]string{other})
	require.False(t, stale.present)
	require.Empty(t, stale.value)
	require.Contains(t, log.String(), ignored)
	require.NoError(t, os.WriteFile(path, []byte(clear), mode))
	t.Setenv(plan.PackageEnvVar, "")
	empty := a.readExport(targets)
	require.Empty(t, empty.value)
	require.True(t, empty.covers(other))
	require.True(t, empty.covers(owner))
}
