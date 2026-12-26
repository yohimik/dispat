// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/pkg/scanner"
	"github.com/yohimik/dispat/pkg/writer"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	writerLibrary  = "library"
	writerConsumer = "consumer"
	writerUnknown  = "remote"
	writerOther    = "other"
	writerVersion  = "2.0.0"
	writerMajor    = 2
	writerMode     = 0o600
	writerDirMode  = 0o700
	writerPath     = "package.json"
	writerMod      = "go.mod"
	writerExact    = "exact"
)

func TestVersionOverridesNeverChangeTheSpaceDefault(t *testing.T) {
	const all = "all"
	policy := &model.AutoVersion{WriteVersion: true, Replace: []model.ReplaceRule{{Find: writerOther}}}
	space := &model.Space{AutoVersion: policy}
	rel := &plan.Release{Pkg: &model.Package{Space: space}}
	require.Same(t, policy, AutoVersionOptions{}.policy()(rel))
	disabled := false
	override := AutoVersionOptions{Range: writerExact, Match: []string{writerLibrary}, Manifests: all, WriteVersion: &disabled, NoReplace: true, OnlyUpdated: true}
	got := override.policy()(rel)
	require.Equal(t, writerExact, got.Range)
	require.Equal(t, override.Match, got.Match)
	require.Equal(t, model.ScopeAll, got.Manifests)
	require.False(t, got.WriteVersion)
	require.Nil(t, got.Replace)
	require.True(t, got.OnlyUpdated)
	require.True(t, policy.WriteVersion)
	require.NotEmpty(t, policy.Replace)
	require.False(t, policy.OnlyUpdated)
	space.AutoVersion = nil
	require.True(t, effectivePolicy(space).WriteVersion)
	space.AutoSign = &model.AutoSign{}
	require.False(t, effectivePolicy(space).WriteVersion)
}

func TestDerivedEditsUseTheProviderBaselineAndRespectExplicitChoices(t *testing.T) {
	const (
		wanted   = "v2.0.0"
		relative = "../library"
		child    = "./other"
		warning  = "derived links skip package.json"
		missing  = "names no package"
	)
	root := t.TempDir()
	var output bytes.Buffer
	a := &App{root: root, log: zerolog.New(&output), scan: scanner.New()}
	lib := &plan.Release{Pkg: &model.Package{Name: writerLibrary, Dir: filepath.Join(root, writerLibrary)}, HasBaseline: true, Baseline: ccme.Version{Major: writerMajor}}
	consumer := &plan.Release{Pkg: &model.Package{Name: writerConsumer, Dir: filepath.Join(root, writerConsumer)}}
	pl := &plan.Plan{Releases: map[string]*plan.Release{writerLibrary: lib, writerConsumer: consumer}}
	w, err := a.newWriterWork(t.Context(), pl, nil, AutoWriterOptions{})
	require.NoError(t, err)
	require.True(t, w.nothingToWrite())
	w.setLocal, w.linkLocal = true, true
	w.names = map[string]string{writerLibrary: writerLibrary, writerConsumer: writerConsumer}
	w.dirs = map[string]string{lib.Pkg.Dir: writerLibrary}
	version, err := w.expand(w.names, writerLibrary, VersionPlaceholder)
	require.NoError(t, err)
	require.Equal(t, writerVersion, version)
	_, err = w.expand(w.names, writerUnknown, VersionPlaceholder)
	require.ErrorContains(t, err, missing)
	manifest := scanner.Manifest{Path: writerMod, Ecosystem: scanner.EcosystemGoMod, Deps: []scanner.DeclaredDep{{Name: writerLibrary}, {Name: writerConsumer}, {Name: writerUnknown}}}
	edits, links := w.derive(consumer, manifest)
	require.Equal(t, []writer.Edit{{Name: writerLibrary, Range: wanted}}, edits)
	require.Equal(t, []writer.Link{{Name: writerLibrary, Path: relative}}, links)
	require.Equal(t, child, localPath(root, writerMod, filepath.Join(root, writerOther)))
	w.explicitSet[writerLibrary] = true
	w.explicitLink[writerLibrary] = true
	edits, links = w.derive(consumer, manifest)
	require.Empty(t, edits)
	require.Empty(t, links)
	w.explicitLink = nil
	w.explicitSet = nil
	w.onlyUpdated = true
	edits, links = w.derive(consumer, manifest)
	require.Empty(t, edits)
	require.Empty(t, links)
	w.onlyUpdated = false
	w.unlinkLocal, w.linkLocal = true, false
	manifest.Deps = nil
	manifest.Indirect = []scanner.DeclaredDep{{Name: writerOther, LocalPath: relative}, {Name: writerUnknown}}
	edits, links = w.derive(consumer, manifest)
	require.Empty(t, edits)
	require.Equal(t, []writer.Link{{Name: writerOther}}, links)
	manifest.Ecosystem = scanner.EcosystemNpm
	for range writerMajor {
		_, links = w.derive(consumer, manifest)
		require.Empty(t, links)
	}
	require.Equal(t, 1, strings.Count(output.String(), warning))
}

func TestManifestSweepRecordsOnlyTheOwnerAndSurfacesMissingEdits(t *testing.T) {
	const (
		src     = "{\"name\":\"consumer\",\"version\":\"1.0.0\",\"dependencies\":{\"library\":\"1\"}}\n"
		stale   = "1 edit(s) matched no manifest"
		invalid = "unknown manifest scope"
		updated = "\"library\":\"2.0.0\""
	)
	root := t.TempDir()
	child := filepath.Join(root, writerOther)
	require.NoError(t, os.Mkdir(child, writerDirMode))
	for _, dir := range []string{root, child} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, writerPath), []byte(src), writerMode))
	}
	a := &App{root: root, log: zerolog.Nop(), scan: scanner.New()}
	consumer := &plan.Release{Pkg: &model.Package{Name: writerConsumer, Dir: root}}
	other := &plan.Release{Pkg: &model.Package{Name: writerOther, Dir: child}}
	pl := &plan.Plan{Order: []string{writerOther, writerConsumer}, Releases: map[string]*plan.Release{writerConsumer: consumer, writerOther: other}}
	_, err := a.newWriterWork(t.Context(), pl, pl.Order, AutoWriterOptions{Manifests: writerUnknown})
	require.ErrorContains(t, err, invalid)
	w, err := a.newWriterWork(t.Context(), pl, pl.Order, AutoWriterOptions{Manifests: string(model.ScopeAll), JSON: true, Edits: []writer.Edit{{Name: writerLibrary, Range: writerVersion}, {Name: writerUnknown, Range: writerVersion}}})
	require.NoError(t, err)
	mans, err := w.manifests(t.Context(), consumer)
	require.NoError(t, err)
	require.Len(t, mans, 1)
	require.Equal(t, writerPath, mans[0].Path)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, w.write(ctx, consumer, mans, w.edits), context.Canceled)
	require.Empty(t, w.changedPackages())
	require.NoError(t, w.write(t.Context(), consumer, mans, w.edits))
	require.Equal(t, writeTally{applied: 1, missing: 1}, w.tally())
	require.Equal(t, []string{writerConsumer}, w.changedPackages())
	require.ErrorContains(t, w.stale(), stale)
	data, err := os.ReadFile(filepath.Join(root, writerPath))
	require.NoError(t, err)
	require.Contains(t, string(data), updated)
	data, err = os.ReadFile(filepath.Join(child, writerPath))
	require.NoError(t, err)
	require.Equal(t, src, string(data))
}
