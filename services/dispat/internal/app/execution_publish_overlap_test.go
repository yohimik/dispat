// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// pinnedInvocationBeforeOverlap is the invocation document as a binary that
// predates execution.overlapPublications decodes it.
type pinnedInvocationBeforeOverlap struct {
	Concurrency          []int               `json:"concurrency,omitempty"`
	ConcurrencySet       bool                `json:"concurrencySet,omitempty"`
	EffectiveConcurrency []int               `json:"effectiveConcurrency,omitempty"`
	Polyrepo             bool                `json:"polyrepo,omitempty"`
	PolyrepoSet          bool                `json:"polyrepoSet,omitempty"`
	QuietParser          bool                `json:"quietParser,omitempty"`
	QuietParserSet       bool                `json:"quietParserSet,omitempty"`
	Imports              []json.RawMessage   `json:"imports,omitempty"`
	IgnoredTags          []string            `json:"ignoredTags,omitempty"`
	IgnoredByRepo        map[string][]string `json:"ignoredTagsByRepository,omitempty"`
}

func decodeBeforeOverlap(document []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.DisallowUnknownFields()
	var invocation pinnedInvocationBeforeOverlap
	return decoder.Decode(&invocation)
}

func TestReleaseInvocationIsUnchangedWithoutPublicationOverlap(t *testing.T) {
	for name, execution := range map[string]*config.ExecutionConfig{
		"absent":         nil,
		"explicit false": {OverlapPublications: false},
	} {
		t.Run(name, func(t *testing.T) {
			a := &App{cfg: &config.File{BuildConcurrency: 7, PublishConcurrency: 5, Execution: execution}}
			sweep, err := a.pinnedInvocation()
			require.NoError(t, err)
			release, err := a.pinnedReleaseInvocation()
			require.NoError(t, err)
			require.Equal(t, string(sweep), string(release), "the signed document stays byte for byte")
			require.NoError(t, decodeBeforeOverlap(release), "an older peer still reads it")
		})
	}
}

func TestReleaseInvocationCarriesPublicationOverlapAndAnOlderPeerRefusesIt(t *testing.T) {
	a := &App{cfg: &config.File{BuildConcurrency: 7, PublishConcurrency: 5,
		Execution: &config.ExecutionConfig{OverlapPublications: true}}}
	release, err := a.pinnedReleaseInvocation()
	require.NoError(t, err)
	decoded, err := parsePinnedInvocation(release)
	require.NoError(t, err)
	require.True(t, decoded.OverlapPublications)
	require.Equal(t, []int{7, 5}, decoded.EffectiveConcurrency)
	require.Error(t, decodeBeforeOverlap(release),
		"a peer that cannot compile this graph refuses the run before any effect")

	sweep, err := a.pinnedInvocation()
	require.NoError(t, err)
	require.NoError(t, decodeBeforeOverlap(sweep), "a sweep has no publication lane and never names the setting")
}

func TestPeerTakesPublicationOverlapFromThePinnedInvocation(t *testing.T) {
	peerOwn := &config.File{Execution: &config.ExecutionConfig{OverlapPublications: true}}
	pinPeerPublicationOverlap(peerOwn, pinnedSemanticInvocation{})
	require.False(t, peerOwn.Execution.IsPublicationOverlapAllowed(), "the first node decides, not the peer's file")

	unset := &config.File{}
	pinPeerPublicationOverlap(unset, pinnedSemanticInvocation{})
	require.Nil(t, unset.Execution, "an off setting adds nothing to the peer's configuration")
	pinPeerPublicationOverlap(unset, pinnedSemanticInvocation{OverlapPublications: true})
	require.True(t, unset.Execution.IsPublicationOverlapAllowed())
}

func TestPublicationLanesOnlyForADistributedSingleHistoryThatAsks(t *testing.T) {
	off := &App{cfg: &config.File{}, log: zerolog.Nop()}
	require.Nil(t, off.resolvePublishLanes(nil))
	on := &App{cfg: &config.File{Execution: &config.ExecutionConfig{OverlapPublications: true}}, log: zerolog.Nop()}
	require.NotNil(t, on.resolvePublishLanes(nil))
	fleet := &App{cfg: on.cfg, workspace: &config.Workspace{}, log: zerolog.Nop()}
	require.Nil(t, fleet.resolvePublishLanes(nil), "a fleet keeps its whole-task serialization")
	require.Nil(t, on.resolvePublishLanes(&workspaceRecorder{}))
}

func TestOverlappedRecheckLeavesOutTheOverlappingPackagesOwnFolders(t *testing.T) {
	root := t.TempDir()
	release := func(name string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Dir: filepath.Join(root, "packages", name)}}
	}
	pl := &plan.Plan{Releases: map[string]*plan.Release{
		"app": release("app"), "web": release("web"), "core": release("core")}}
	inputs := (&App{cfg: &config.File{}}).newRelevantInputs(pl, nil, nil)
	kept := inputs.excludeOverlappingFolders(root, pl.Releases["app"], []string{"web"}, []string{
		"packages/app/dist/app.tgz", "packages/web/index.js", "packages/core/index.js",
		"packages/webapp/index.js", "shared.lock",
	})
	require.Equal(t, []string{"packages/core/index.js", "packages/webapp/index.js", "shared.lock"}, kept)
}

// TestRevalidationBesideRunningCommandsKeepsTheirFoldersAsTheyStarted: the
// check before a publication command reads the folder of each package whose
// command runs as the capture that package's own check accepted right before
// its command. A running package of another repository, or one with no
// accepted capture, keeps nothing, so its folder is read as it is.
func TestRevalidationBesideRunningCommandsKeepsTheirFoldersAsTheyStarted(t *testing.T) {
	root := t.TempDir()
	release := func(name, repository string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Repository: repository,
			Dir: filepath.Join(root, "packages", name)}}
	}
	pl := &plan.Plan{Releases: map[string]*plan.Release{
		"docs": release("docs", "mono"), "ui": release("ui", "mono"),
		"web": release("web", "mono"), "tool": release("tool", "other")}}
	inputs := (&App{cfg: &config.File{}, log: zerolog.Nop()}).newRelevantInputs(pl, nil, nil)
	inputs.checked["ui"] = "ui-check-capture"
	inputs.checked["tool"] = "tool-check-capture"

	kept := inputs.resolveKeptFolders(root, pl.Releases["docs"], []string{"tool", "ui", "web"})

	require.Equal(t, []execution.KeptFolder{{Path: "packages/ui", Snapshot: "ui-check-capture"}}, kept)
	require.Empty(t, inputs.resolveKeptFolders(root, pl.Releases["docs"], nil), "beside no command nothing is kept")
}
