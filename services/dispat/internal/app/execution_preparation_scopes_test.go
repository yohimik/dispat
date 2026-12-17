// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// The first node's ahead preparation compares what a task reads with what a
// native writer writes: a build reads the folders its package's relevance
// check compares and the shared includes, each less the folders of the
// packages it was not built from; a version, sign, publication or record task
// writes its package's folder; a writer that runs other commands is left
// unanswered and so writes everything.
func TestPreparationScopesNameWhatABuildReadsAndANativeWriterWrites(t *testing.T) {
	root := t.TempDir()
	release := func(name string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Dir: filepath.Join(root, "packages", name),
			Space: &model.Space{}}}
	}
	pl := &plan.Plan{Releases: map[string]*plan.Release{
		"core": release("core"), "ui": release("ui"), "api": release("api")},
		Providers: map[string][]string{"ui": {"core"}, "api": {"core"}}}
	a := &App{root: root, cfg: &config.File{Commit: &config.CommitConfig{Include: []string{"pnpm-lock.yaml"}}}}
	scopes := a.newRelevantInputs(pl, nil, &execution.Coordinator{GraphRootOID: "signed-root"}).newPreparationScopes()

	reads, ok := scopes.ResolveReadFolders(execution.ChoreographyTaskSpec{Package: "ui", Kind: execution.KindBuild})
	require.True(t, ok)
	require.ElementsMatch(t, []execution.ChoreographyFolder{
		{Repository: root, Path: "packages/ui"}, {Repository: root, Path: "packages/core"},
		{Repository: root, Path: "pnpm-lock.yaml"}}, reads)

	for _, kind := range []string{models.FlowStageVersion, models.FlowStageSign,
		choreographyPublishStageName, choreographyRecordStageName} {
		writes, ok := scopes.ResolveWriteFolders(execution.ChoreographyTaskSpec{Package: "api", Kind: kind})
		require.True(t, ok, kind)
		require.Equal(t, []execution.ChoreographyFolder{{Repository: root, Path: "packages/api"}}, writes, kind)
	}
	for _, kind := range []string{models.FlowStageSyncLock, "beforeAll", execution.KindStage} {
		_, ok := scopes.ResolveWriteFolders(execution.ChoreographyTaskSpec{Package: "api", Kind: kind})
		require.False(t, ok, "%s runs commands that may write anywhere", kind)
	}

	a.cfg.Commit.Include = []string{"packages/*/lock"}
	scopes = a.newRelevantInputs(pl, nil, &execution.Coordinator{GraphRootOID: "signed-root"}).newPreparationScopes()
	reads, ok = scopes.ResolveReadFolders(execution.ChoreographyTaskSpec{Package: "ui", Kind: execution.KindBuild})
	require.True(t, ok)
	require.Contains(t, reads, execution.ChoreographyFolder{Repository: root, Except: []string{"packages/api"}},
		"a pattern include reads the whole repository but the folders of packages ui was not built from")
	_, ok = scopes.ResolveReadFolders(execution.ChoreographyTaskSpec{Package: "unplanned", Kind: execution.KindBuild})
	require.False(t, ok, "a package the plan does not hold reads everything")

	a.cfg.Commit.Include = []string{"packages", "packages/api", "packages/api/generated.json"}
	scopes = a.newRelevantInputs(pl, nil, &execution.Coordinator{GraphRootOID: "signed-root"}).newPreparationScopes()
	reads, ok = scopes.ResolveReadFolders(execution.ChoreographyTaskSpec{Package: "ui", Kind: execution.KindBuild})
	require.True(t, ok)
	require.ElementsMatch(t, []execution.ChoreographyFolder{
		{Repository: root, Path: "packages/core"}, {Repository: root, Path: "packages/ui"},
		{Repository: root, Path: "packages", Except: []string{"packages/api"}},
		{Repository: root, Path: "packages/api/generated.json"}}, reads,
		"an include holding package folders leaves the irrelevant ones out, one that is such a folder reads "+
			"nothing, and one naming a file inside it reads that file")
}
