package plan

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	moveAPIName        = "api"
	moveSDKName        = "sdk"
	moveControlName    = "control"
	moveRoot           = "/w"
	moveAPIRoot        = "/w/api"
	moveSDKRoot        = "/w/sdk"
	movePackagePath    = "/w/sdk/lib"
	moveLibraryName    = "lib"
	moveLinkPath       = ".links/sdk"
	moveReturnPath     = ".links/api"
	moveMetadataPath   = ".gitmodules"
	moveOtherPath      = "README.md"
	moveHeadID         = "r2"
	moveSourceID       = "a1"
	moveSubject        = "chore: follow sdk"
	moveScopedSubject  = "chore(nothing): follow sdk"
	moveQuietSubject   = "chore(links): follow sdk"
	moveReleaseScope   = "release"
	moveLinksScope     = "links"
	moveOrdinaryPrefix = "unit resolved to no package and is inert: "
	moveRemedyText     = "only moved fleet links"
	moveConfigText     = "nonPackageScopes: [release, links]"
	moveLinkEvidence   = true
	moveControlState   = true
	moveWarningCount   = 1
)

func requirePointerWarning(t *testing.T, plan *Plan, subject string) {
	t.Helper()
	var warnings []Diagnostic
	for _, d := range plan.Diagnostics {
		if d.Code == CodeInertUnit {
			warnings = append(warnings, d)
		}
	}
	require.Len(t, warnings, moveWarningCount)
	for _, warning := range warnings {
		require.Equal(t, LevelWarn, warning.Level)
		require.Empty(t, warning.Pkg)
		require.Contains(t, warning.Message, moveOrdinaryPrefix+subject)
		require.Contains(t, warning.Message, moveRemedyText)
		require.Contains(t, warning.Message, moveConfigText)
		require.Contains(t, warning.Message, moveQuietSubject)
	}
}

func computeLinkMove(t *testing.T, subject string, paths ...string) *Plan {
	t.Helper()
	api := newLinkedGit(moveHeadID, commit{sha: moveHeadID, message: subject, files: paths})
	sdk := newLinkedGit(moveSourceID)
	packages, dependencies := fleetPackages()
	plan, err := Compute(t.Context(), api, Options{Packages: packages, Dependencies: dependencies, LinkEvidence: moveLinkEvidence, Repositories: map[string]RepositoryHistory{
		moveAPIName: {Name: moveAPIName, Root: moveAPIRoot, Git: api, Links: map[string]string{moveSDKName: moveLinkPath}, NonPackageScopes: []string{moveReleaseScope, moveLinksScope}},
		moveSDKName: {Name: moveSDKName, Root: moveSDKRoot, Git: sdk, Linker: moveAPIName, Links: map[string]string{moveAPIName: moveReturnPath}},
	}})
	require.NoError(t, err)
	return plan
}

func TestInertLinkCommitNamesItsRemedy(t *testing.T) {
	for _, paths := range [][]string{{moveLinkPath}, {moveMetadataPath, moveLinkPath}} {
		requirePointerWarning(t, computeLinkMove(t, moveSubject, paths...), moveSubject)
	}
}

func TestInertControlPointerCommitNamesItsRemedy(t *testing.T) {
	const moveControlSubject = "chore: move sdk pointer"
	const moveControlID = "cccccccccccccccccccccccccccccccccccccccc"
	control := &composedControlGit{fakeGit: newFakeGit(), control: []gitx.ControlHistoryCommit{{SHA: moveControlID, Message: moveControlSubject, Files: []string{moveSDKName}}}}
	plan, err := Compute(t.Context(), control, Options{Packages: []*model.Package{{Name: moveLibraryName, Dir: movePackagePath, RepoRoot: moveSDKRoot, Repository: moveSDKName, Space: &model.Space{Name: moveSDKName}}},
		Repositories: map[string]RepositoryHistory{
			moveControlName: {Name: moveControlName, Root: moveRoot, Git: control, Control: moveControlState},
			moveSDKName:     {Name: moveSDKName, Root: moveSDKRoot, Path: moveSDKName, Git: newFakeGit()},
		}})
	require.NoError(t, err)
	requirePointerWarning(t, plan, moveControlSubject)
}

func TestInertOrdinaryCommitKeepsItsMessage(t *testing.T) {
	for _, paths := range [][]string{{moveMetadataPath}, {moveOtherPath}, {moveLinkPath, moveOtherPath}, nil} {
		plan := computeLinkMove(t, moveSubject, paths...)
		require.True(t, hasCode(plan, CodeInertUnit))
		for _, d := range plan.Diagnostics {
			if d.Code == CodeInertUnit {
				require.Equal(t, moveOrdinaryPrefix+moveSubject, d.Message)
			}
		}
	}
}

func TestInertScopedLinkCommitKeepsItsMessage(t *testing.T) {
	plan := computeLinkMove(t, moveScopedSubject, moveLinkPath)
	require.True(t, hasCode(plan, CodeUnknownInclude))
	for _, d := range plan.Diagnostics {
		require.NotContains(t, d.Message, moveRemedyText)
	}
}

func TestLinkCommitWithDeclaredScopeIsNotInert(t *testing.T) {
	plan := computeLinkMove(t, moveQuietSubject, moveLinkPath)
	require.False(t, plan.IsFatal())
	require.False(t, hasCode(plan, CodeInertUnit))
}
