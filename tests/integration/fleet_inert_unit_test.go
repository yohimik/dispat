package integration

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	inertAPI           = "api"
	inertSDK           = "sdk"
	inertWarningCode   = "W131"
	inertRemedy        = "only moved fleet links"
	inertConfig        = "nonPackageScopes: [release, links]"
	inertExample       = "chore(links): follow sdk"
	inertLinkSubject   = "chore(links): link "
	inertConfigSubject = "chore(release): declare the links scope"
	inertReleaseScope  = "release"
	inertLinkScope     = "links"
	inertMessageKey    = "message"
	inertLinkPrefix    = ".links/"
	inertExpectedCount = 3
)

func TestFleetInertUnitNamesTheLinkRemedy(t *testing.T) {
	fleet := newChoreographyFleet(t, inertAPI, inertSDK)
	fleet.link(inertAPI, inertSDK)
	result := fleet.peer(inertAPI).StatusOK()
	requireDiagnostic(t, result, inertWarningCode)
	var warnings []string
	for _, event := range result.Events {
		if event.Code() != inertWarningCode {
			continue
		}
		message := event.Str(inertMessageKey)
		require.Contains(t, message, inertRemedy)
		require.Contains(t, message, inertConfig)
		require.Contains(t, message, inertExample)
		warnings = append(warnings, message)
	}
	require.Len(t, warnings, inertExpectedCount)
}

func TestFleetInertUnitSilencedByADeclaredScope(t *testing.T) {
	fleet := newChoreographyFleet(t, inertAPI, inertSDK)
	for _, name := range fleet.names {
		fleet.writeConfig(name, func(cfg *models.File) { cfg.NonPackageScopes = []string{inertReleaseScope, inertLinkScope} })
		fleet.peer(name).Commit(inertConfigSubject)
		fleet.push(name)
	}
	link := func(from, to string) {
		peer := fleet.peer(from)
		peer.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", "--name", to, "-b", harness.DefaultBranch, "--", fleet.peer(to).remote, inertLinkPrefix+to)
		peer.Commit(inertLinkSubject + to)
		fleet.push(from)
	}
	link(inertAPI, inertSDK)
	link(inertSDK, inertAPI)
	fleet.refresh(inertAPI, inertSDK)
	fleet.peer(inertAPI).Commit(inertExample)
	fleet.push(inertAPI)
	result := fleet.peer(inertAPI).StatusOK()
	requireNoDiagnostic(t, result, inertWarningCode)
	require.NotContains(t, result.Stdout+result.Stderr, inertWarningCode)
}
