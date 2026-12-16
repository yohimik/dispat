// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// The carrier bytes and graph digests of this fixture as main@5cd90742
// computed them, before the pinned input identity existed.
const (
	goldenCompilationCarrierSHA256 = "3acbe8c38521b5451b9a502a51c610b4e8de7376bb58324810306e9b6d639b9f"
	goldenCompilationGraphDigest   = "dd7a84abd68d789c67dd0e12a57c6871def91a305621ea5710715565f46ec0c3"
	goldenHybridCarrierSHA256      = "22a1e97fde14b93e73ac00a1d0c55c14b0024f62ebca6343acfc256c18fbe0e6"
	goldenHybridGraphDigest        = "8935f4e12e4a542c320c392d0f4ca602065bdcac3ea3d52840f9e98dc4dfa90d"
)

func goldenGraphInventory(t *testing.T, mode DistributionMode) (string, string) {
	t.Helper()
	specs := []ChoreographyTaskSpec{
		{Task: "core:version", Package: "core", Kind: "version", ExecutorOwned: true,
			Budget: ChoreographyBudgetBuild, Weight: 1, Placement: PlacementOrchestrator, EligibleNodes: []string{"first"}},
		{Task: "core:build", Package: "core", Kind: KindBuild, NeedsPreparedInput: true,
			Budget: ChoreographyBudgetBuild, Weight: 2, Placement: PlacementAnyNode, Platforms: []string{"linux/amd64"},
			Predecessors: []string{"core:version"}, PreparedProviders: []string{"base"},
			EligibleNodes: []string{"first", "peer"}, TemplateDigest: "core-template"},
		{Task: "gate:build", Package: "gate", Kind: KindBuild, Virtual: true, Predecessors: []string{"core:build"}},
		{Task: "core:publish", Package: "core", Kind: "publish", ExecutorOwned: true, LocalAuthority: true,
			Recording: true, Budget: ChoreographyBudgetPublish, Weight: 1, Placement: PlacementOrchestrator,
			Predecessors: []string{"gate:build"}, EligibleNodes: []string{"first"}, MaxAttempts: 2,
			RetryAfterUncertainAttempt: true},
		{Task: "app:run", Package: "app", Kind: KindRun, NeedsPreparedInput: true, Budget: ChoreographyBudgetBuild,
			Weight: 1, Placement: PlacementWorker, EligibleNodes: []string{"peer"}, TemplateDigest: "app-template"},
	}
	templates := []ChoreographyCompiledTemplate{
		{Task: "core:build", Kind: KindBuild, Weight: 2, Script: "make", Outputs: []string{"dist"},
			Platforms: []string{"linux/amd64"}, DeadlineSeconds: 600},
		{Task: "app:run", Kind: KindRun, Weight: 1, Script: "sh ./build.sh", Outputs: []string{"artifacts"}},
	}
	policies := []ChoreographyPackagePolicy{{Package: "core", Providers: []string{"base"}, Updates: []string{"app"}}}
	binding := ChoreographyRunBinding{Run: "golden-run", Generation: "golden-generation",
		PlanDigest: "golden-plan", GraphDigest: "golden-graph"}
	inventory := ChoreographyLogicalGraphInventory{Binding: binding, AlgorithmVersion: "golden-algorithm",
		SemanticGraphDigest: "golden-semantic", Tasks: specs, Templates: templates, PackagePolicies: policies}
	if mode == DistributionHybrid {
		inputs := &PinnedRunInputs{
			Repositories: []AssignmentRepository{{Name: "repo", Path: ".", Snapshot: "snapshot", PlannedHead: "head"}},
			ConfigFiles:  []PinnedConfigFile{{Repository: "repo", Path: "dispat.yaml"}},
			Selection:    json.RawMessage(`{"command":"release"}`), Options: json.RawMessage(`{}`)}
		require.NoError(t, BindChoreographyHybridPolicy(inventory, inputs))
	}
	NewRunDistributionPolicy(mode).BindInputIdentity(specs)
	digest, err := DigestChoreographyLogicalGraph(inventory)
	require.NoError(t, err)
	document, err := json.Marshal(ChoreographyGraphCarrier{ChoreographyRunBinding: binding, BootstrapOID: "bootstrap",
		AlgorithmVersion: "golden-algorithm", SemanticGraphDigest: "golden-semantic",
		LogicalDescriptorDigest: "descriptor", ManifestDigest: "manifest",
		Tasks: specs, Templates: templates, PackagePolicies: policies})
	require.NoError(t, err)
	sum := sha256.Sum256(document)
	return hex.EncodeToString(sum[:]), digest
}

// TestCompilationAndHybridGraphCarrierBytesAreUnchanged: the signed graph
// carrier and the graph digest of compilation and hybrid are byte for byte
// those of main@5cd90742 after the run's distribution policy is bound, so a
// peer of either mode signs and verifies the same identities as before.
func TestCompilationAndHybridGraphCarrierBytesAreUnchanged(t *testing.T) {
	carrier, digest := goldenGraphInventory(t, DistributionCompilation)
	require.Equal(t, goldenCompilationCarrierSHA256, carrier)
	require.Equal(t, goldenCompilationGraphDigest, digest)
	carrier, digest = goldenGraphInventory(t, DistributionHybrid)
	require.Equal(t, goldenHybridCarrierSHA256, carrier)
	require.Equal(t, goldenHybridGraphDigest, digest)
}
