// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/kit/pkg/clock"
)

const (
	planningValidationForeignRepository = "outside-roster"
	planningValidationConfigFile        = "dispat.json"
	planningValidationPackBytes         = 1 << 20
)

func planningValidationPeerOptions(f peerSweepFixture, parent string) peerReleasePlanningOptions {
	return peerReleasePlanningOptions{Clock: clock.System{}, Inputs: f.inputs, Binding: f.binding,
		SemanticGraphDigest: f.graphDigest, SourceDirs: map[string]string{"": f.root},
		MaxPackBytes: planningValidationPackBytes, Log: zerolog.Nop(), CheckoutDir: parent}
}

func requirePlanningValidationEmptyCheckout(t *testing.T, parent string) {
	t.Helper()
	entries, err := os.ReadDir(parent)
	require.NoError(t, err)
	require.Empty(t, entries, "refused planning must remove the private checkout")
}

func TestPinnedPlanningMaterializationCleansUpAfterIdentityRefusal(t *testing.T) {
	const (
		tagName        = "core/v1.0.0"
		childDirectory = "child"
	)
	f := newPeerSweepFixture(t)
	head, anchor := f.inputs.Repositories[0].PlannedHead, f.inputs.SinceAnchor.OID
	fixtureGit(t, f.root, "tag", "-a", "-m", "pinned release", tagName, head)
	tag := recordGit(t, f.root, "rev-parse", "refs/tags/"+tagName)
	for _, row := range []struct {
		name string
		want string
		edit func(*planningMaterializationOptions)
	}{
		{name: "duplicate repository after first imported snapshot", want: "repeated planning repository", edit: func(o *planningMaterializationOptions) {
			copy := o.repositories[0]
			copy.Path = childDirectory
			o.repositories = append(o.repositories, copy)
		}},
		{name: "checkout path escapes workspace", want: pinnedPlanningCheckoutPathEscapeErrorText, edit: func(o *planningMaterializationOptions) {
			o.repositories[0].Path = "../" + childDirectory
		}},
		{name: "child checkout would need a tracked file as its parent", want: "creating planning repository", edit: func(o *planningMaterializationOptions) {
			copy := o.repositories[0]
			copy.Name, copy.Path = childDirectory, planningValidationConfigFile+"/"+childDirectory
			o.sourceDirs[copy.Name] = f.root
			o.repositories = append(o.repositories, copy)
		}},
		{name: "wrong planned HEAD exists but is not the snapshot parent", want: "expected only planned HEAD " + anchor, edit: func(o *planningMaterializationOptions) {
			o.repositories[0].PlannedHead = anchor
		}},
		{name: "revision anchor lacks a commit identity", want: pinnedPlanningSinceAnchorCommitAbsentErrorText, edit: func(o *planningMaterializationOptions) {
			o.sinceAnchor = &execution.PinnedSinceAnchor{}
		}},
		{name: "revision anchor object is missing from the source", want: "importing pinned --since anchor", edit: func(o *planningMaterializationOptions) {
			o.sinceAnchor = &execution.PinnedSinceAnchor{OID: strings.Repeat("d", len(head))}
		}},
		{name: "revision anchor belongs to a repository outside the roster", want: pinnedPlanningSinceAnchorUnknownRepositoryErrorText, edit: func(o *planningMaterializationOptions) {
			o.sinceAnchor = &execution.PinnedSinceAnchor{Repository: planningValidationForeignRepository, OID: anchor}
		}},
		{name: "native ref names no signed repository", want: pinnedPlanningRefsUnknownRepositoryErrorText, edit: func(o *planningMaterializationOptions) {
			o.refs = []execution.PinnedNativeRef{{Repository: planningValidationForeignRepository, Name: tagName, Object: tag, Peeled: head}}
		}},
		{name: "annotated tag peels to a different commit", want: "has a different peeled object", edit: func(o *planningMaterializationOptions) {
			o.refs = []execution.PinnedNativeRef{{Name: tagName, Object: tag, Peeled: anchor}}
		}},
		{name: "declared root repository is absent", want: "root planning repository", edit: func(o *planningMaterializationOptions) {
			o.rootRepository = planningValidationForeignRepository
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			parent := t.TempDir()
			options := planningMaterializationOptions{repositories: slices.Clone(f.inputs.Repositories),
				sourceDirs: map[string]string{"": f.root}, parentDir: parent, log: zerolog.Nop()}
			row.edit(&options)
			workspace, err := materializePlanningInputs(t.Context(), options)
			require.ErrorContains(t, err, row.want)
			require.Nil(t, workspace)
			requirePlanningValidationEmptyCheckout(t, parent)
			require.Equal(t, head, recordGit(t, f.root, "rev-parse", "HEAD"))
		})
	}
}

func TestPeerPlanningRejectsMisboundConfigAndRemoteRoster(t *testing.T) {
	f := newPeerSweepFixture(t)
	for _, row := range []struct {
		name string
		want string
		edit func(*execution.PinnedRunInputs)
	}{
		{name: "control config path escapes captured repository", want: pinnedPlanningConfigPathEscapeErrorText, edit: func(in *execution.PinnedRunInputs) {
			in.ConfigFiles[0].Path = "../" + planningValidationConfigFile
		}},
		{name: "mapped control config cannot be loaded", want: "loading captured control config", edit: func(in *execution.PinnedRunInputs) {
			in.ConfigFiles[0].Path = "."
		}},
		{name: "signed config roster repeats a source", want: pinnedPlanningConfigProvenanceMismatchErrorText, edit: func(in *execution.PinnedRunInputs) {
			in.ConfigFiles = append(in.ConfigFiles, in.ConfigFiles[0])
		}},
		{name: "remote coordinate names no captured repository", want: "pinned coordinate names unknown repository", edit: func(in *execution.PinnedRunInputs) {
			in.RepositoryCoordinates = []execution.PinnedRepositoryCoordinate{{Repository: planningValidationForeignRepository}}
		}},
		{name: "remote coordinate repeated", want: "repeated pinned repository coordinate", edit: func(in *execution.PinnedRunInputs) {
			in.RepositoryCoordinates = []execution.PinnedRepositoryCoordinate{{}, {}}
		}},
		{name: "single checkout must not acquire fleet coordinates", want: pinnedPlanningSingleRepositoryCoordinatesUnexpectedErrorText, edit: func(in *execution.PinnedRunInputs) {
			in.RepositoryCoordinates = []execution.PinnedRepositoryCoordinate{{}}
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			parent := t.TempDir()
			options := planningValidationPeerOptions(f, parent)
			options.Inputs.ConfigFiles = slices.Clone(options.Inputs.ConfigFiles)
			row.edit(&options.Inputs)
			peer, err := openPeerPlanningEnvironment(t.Context(), options)
			require.ErrorContains(t, err, row.want)
			require.Nil(t, peer)
			requirePlanningValidationEmptyCheckout(t, parent)
		})
	}
}

func TestPeerSweepRefusesAlteredSignedInputsAndDiscardsCheckout(t *testing.T) {
	const altered = "altered"
	f := newPeerSweepFixture(t)
	for _, row := range []struct {
		name        string
		want        string
		editOptions func(*peerReleasePlanningOptions)
		editSelect  func(*pinnedPlanningSelection)
		cause       error
		mismatch    bool
	}{
		{name: "plan identity", want: pinnedPlanningPeerSweepPlanMismatchErrorText, mismatch: true,
			editOptions: func(o *peerReleasePlanningOptions) { o.Binding.PlanDigest = altered }},
		{name: "semantic graph identity", want: pinnedPlanningPeerSweepGraphMismatchErrorText, mismatch: true,
			editOptions: func(o *peerReleasePlanningOptions) { o.SemanticGraphDigest = altered }},
		{name: "operation policy", want: pinnedPlanningPeerSweepPolicyMismatchErrorText, mismatch: true,
			editOptions: func(o *peerReleasePlanningOptions) {
				o.Inputs.Options = json.RawMessage(`{"initials":{"core":"9.0.0"}}`)
			}},
		{name: "script absent from captured config", want: "captured sweep script", editSelect: func(s *pinnedPlanningSelection) { s.Script = altered }},
		{name: "selected directory did not exist in captured config", cause: fs.ErrNotExist, editSelect: func(s *pinnedPlanningSelection) { s.Dir = altered }},
		{name: "unsafe argument digest", want: pinnedPlanningSweepArgumentsDigestAbsentErrorText, editSelect: func(s *pinnedPlanningSelection) { s.ArgsSHA256 = altered }},
		{name: "revision has no carrier", want: pinnedPlanningSweepRevisionCarrierAbsentErrorText,
			editOptions: func(o *peerReleasePlanningOptions) { o.Inputs.SinceAnchor = nil }},
		{name: "revision differs from its carrier", want: pinnedPlanningSweepRevisionMismatchErrorText,
			editSelect: func(s *pinnedPlanningSelection) { s.Since = altered }},
		{name: "covered packages out of canonical order", want: pinnedPlanningSweepCoverageNoncanonicalErrorText,
			editSelect: func(s *pinnedPlanningSelection) { s.Covered = []string{"z", "a"} }},
	} {
		t.Run(row.name, func(t *testing.T) {
			parent := t.TempDir()
			options := planningValidationPeerOptions(f, parent)
			if row.editOptions != nil {
				row.editOptions(&options)
			}
			if row.editSelect != nil {
				var selected pinnedPlanningSelection
				require.NoError(t, json.Unmarshal(options.Inputs.Selection, &selected))
				row.editSelect(&selected)
				document, err := json.Marshal(selected)
				require.NoError(t, err)
				options.Inputs.Selection = document
			}
			peer, err := recomputePeerSweep(t.Context(), options)
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.ErrorContains(t, err, row.want)
			}
			require.Nil(t, peer)
			if row.mismatch {
				require.True(t, execution.IsInterpretedMismatch(err))
			}
			requirePlanningValidationEmptyCheckout(t, parent)
		})
	}
}

func TestPinnedPlanningChecksConfigProvenanceEvenWhenValuesMatch(t *testing.T) {
	const (
		policyFile   = "policy.json"
		aliasFile    = "alias.json"
		policy       = `{"spaces":{"libs":{"path":"packages"}},"scripts":{"test":"echo checked"}}`
		brokenPolicy = "{"
	)
	live, captured := t.TempDir(), t.TempDir()
	liveConfig := filepath.Join(live, planningValidationConfigFile)
	capturedConfig := filepath.Join(captured, planningValidationConfigFile)
	writePlanningClosureRef(t, liveConfig, policyFile)
	writePlanningClosureFile(t, filepath.Join(live, policyFile), policy)
	writePlanningClosureFile(t, filepath.Join(captured, policyFile), policy)
	writePlanningClosureFile(t, filepath.Join(captured, aliasFile), policy)
	loaded, err := config.Load(liveConfig, nil)
	require.NoError(t, err)
	a := newTestApp(live, loaded, zerolog.Nop())
	workspace := &planningMaterialization{root: captured, repositories: map[string]string{"": captured}}

	for _, row := range []struct {
		name string
		want string
		edit func(*testing.T)
	}{
		{name: "malformed captured control config", want: "captured control config", edit: func(t *testing.T) {
			writePlanningClosureFile(t, capturedConfig, brokenPolicy)
		}},
		{name: "equivalent inline config elides original source", want: pinnedPlanningConfigReferenceListChangedErrorText, edit: func(t *testing.T) {
			writePlanningClosureFile(t, capturedConfig, policy)
		}},
		{name: "equivalent replacement changes original source identity", want: "captured config reference", edit: func(t *testing.T) {
			writePlanningClosureRef(t, capturedConfig, aliasFile)
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			row.edit(t)
			pinned, err := a.loadPinnedConfigurations(workspace, nil)
			require.ErrorContains(t, err, row.want)
			require.Nil(t, pinned)
		})
	}

	writePlanningClosureRef(t, capturedConfig, policyFile)
	pinned, err := a.loadPinnedConfigurations(workspace, nil)
	require.NoError(t, err)
	require.Len(t, pinned.SourceFiles, len(loaded.SourceFiles))
	require.Equal(t, filepath.Join(captured, policyFile), pinned.SourceFiles[len(pinned.SourceFiles)-1])
}

func TestPlanFromMaterializationKeepsLastPlanAfterSelectionRefusal(t *testing.T) {
	f := newPeerSweepFixture(t)
	loaded, err := config.Load(filepath.Join(f.root, planningValidationConfigFile), nil)
	require.NoError(t, err)
	a := newTestApp(f.root, loaded, zerolog.Nop())
	private, err := materializePlanningInputs(t.Context(), planningMaterializationOptions{
		repositories: f.inputs.Repositories, sourceDirs: map[string]string{"": f.root}, parentDir: t.TempDir(), log: zerolog.Nop(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.close()) })
	first, err := a.planFromMaterialization(t.Context(), private, nil)
	require.NoError(t, err)
	preparedHead := a.plannedHeads[""]
	require.Equal(t, f.inputs.Repositories[0].PlannedHead, preparedHead)
	selection := ReleaseOptions{}
	selection.Filter.Dir = t.TempDir()

	rejected, err := a.planFromMaterialization(t.Context(), private, &selection)

	require.ErrorContains(t, err, "escapes its repository")
	require.Nil(t, rejected)
	require.Equal(t, preparedHead, a.plannedHeads[""])
	require.Equal(t, filepath.Join(f.root, "packages", "core"), first.Releases["core"].Pkg.Dir)
}

func TestPeerPlanningRestoresExplicitParserPolicyAndRejectsAnUnmappedImport(t *testing.T) {
	f := newPeerSweepFixture(t)
	parent := t.TempDir()
	options := planningValidationPeerOptions(f, parent)
	invocation, err := parsePinnedInvocation(options.Inputs.Invocation)
	require.NoError(t, err)
	invocation.QuietParserSet, invocation.QuietParser = true, true
	invocation.PolyrepoSet, invocation.Polyrepo = true, false
	options.Inputs.Invocation, err = json.Marshal(invocation)
	require.NoError(t, err)
	peer, err := openPeerPlanningEnvironment(t.Context(), options)
	require.NoError(t, err)
	require.True(t, peer.app.cfg.Parser.Quiet)
	require.True(t, peer.app.planningInvocation.PolyrepoSet)
	require.NoError(t, peer.inputs.close())
	requirePlanningValidationEmptyCheckout(t, parent)

	invocation.Imports = []execution.PinnedConfigFile{{Repository: planningValidationForeignRepository, Path: planningValidationConfigFile}}
	options.Inputs.Invocation, err = json.Marshal(invocation)
	require.NoError(t, err)
	peer, err = openPeerPlanningEnvironment(t.Context(), options)
	require.EqualError(t, err, pinnedPlanningInvalidConfigRepositoryPathErrorText)
	require.Nil(t, peer)
	requirePlanningValidationEmptyCheckout(t, parent)
}
