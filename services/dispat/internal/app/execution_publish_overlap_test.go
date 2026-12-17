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

// TestRelevantPathsLeaveRecordsOutOnlyBeforeACommand: the check before a
// publication command leaves out the record files of the packages it
// compares, which a provider's record writes after its consumers' builds read
// its folder; the check after an overlapped command compares them, since no
// record lands between the two; and a package of another repository is in
// neither.
func TestRelevantPathsLeaveRecordsOutOnlyBeforeACommand(t *testing.T) {
	root := t.TempDir()
	release := func(name, repository string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Repository: repository,
			Dir: filepath.Join(root, "packages", name), Changelog: model.ChangelogSpec{Enabled: true},
			Space: &model.Space{}}}
	}
	pl := &plan.Plan{Releases: map[string]*plan.Release{"app": release("app", "mono"),
		"core": release("core", "mono"), "tool": release("tool", "other")},
		Providers: map[string][]string{"app": {"core", "tool"}}}
	inputs := (&App{cfg: &config.File{}, log: zerolog.Nop()}).newRelevantInputs(pl, nil, nil)

	paths := inputs.resolveRelevantPaths(root, pl.Releases["app"])

	require.Equal(t, []string{"packages/app", "packages/core", ":(exclude)packages/app/CHANGELOG.md",
		":(exclude)packages/core/CHANGELOG.md"}, paths.formatPathspecs(compiledRelevantRecordsLeftOut))
	require.Equal(t, []string{"packages/app", "packages/core"}, paths.formatPathspecs(compiledRelevantRecordsCompared))
}
