package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	inputsCurrentDirectory            = "."
	inputsGoExtension                 = ".go"
	inputsUnclassifiedErrorFormat     = "%s is classified %d times; add it to exactly one of measuredCampaignHarnessFileNames or releaseCampaignFileNames"
	inputsStaleClassificationFormat   = "classified file %s does not exist in tools/llvmexperiment"
	inputsMeasuredPathErrorFormat     = "isMeasured(%q) = %t, want %t"
	inputsReceiptErrorFormat          = "receipt lost the checkout, measured source, digest or walk evidence: %+v"
	inputsOutputErrorFormat           = "workflow outputs = %q, want %q"
	inputsSummaryErrorFormat          = "summary %q omits %q"
	inputsDigestErrorFormat           = "digest equality %t for %s, want %t"
	inputsUnmeasuredEntryFormat       = "100644 blob %040x\ttests/experiments/README.md\x00100644 blob %040x\tservices/dispat/cli_test.go\x00"
	inputsEntryOutputErrorFormat      = "entry point outputs = %q, %v; want the selected pair and its measured revision"
	inputsFixtureDigest               = "abababababababababababababababababababababababababababababababab"
	inputsFixtureEquivalentCount      = 3
	inputsFixtureExaminedCount        = 2
	inputsFixtureSkipReason           = "no successful full LLVM and Linux kernel campaign pair exists"
	inputsFixtureReplyDirectory       = "replies"
	inputsFixtureRevisionsFile        = "revisions"
	inputsFixtureListingFile          = "listing"
	inputsFixtureSearchPathFormat     = "%s:/usr/bin:/bin"
	inputsFixtureEndpointReplacements = "/?&="
	inputsFixtureEndpointReplacement  = "_"
	inputsFixtureGHScript             = `#!/bin/sh
set -eu
name=$(printf '%s' "$2" | tr '/?&=' '____')
cat "$(dirname "$0")/replies/$name"
`
	inputsFixtureGitScript = `#!/bin/sh
set -eu
directory=$(dirname "$0")
case "$1" in
  rev-parse) echo false ;;
  rev-list) cat "$directory/revisions" ;;
  ls-tree) cat "$directory/listing" ;;
  *) exit 64 ;;
esac
`
)

func TestCampaignHarnessFilesAreClassified(t *testing.T) {
	entries, err := os.ReadDir(inputsCurrentDirectory)
	if err != nil {
		t.Fatal(err)
	}
	measured, release := listMeasuredCampaignHarnessFiles(), listReleaseCampaignFiles()
	present := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != inputsGoExtension || strings.HasSuffix(name, measuredInputGoTestSuffix) {
			continue
		}
		filePath := path.Join(measuredInputCampaignHarnessRoot, name)
		present = append(present, filePath)
		count := len(slices.DeleteFunc(slices.Concat(measured, release), func(classified string) bool { return classified != filePath }))
		if count != campaignSingleRevisionCount {
			t.Errorf(inputsUnclassifiedErrorFormat, filePath, count)
		}
	}
	for _, classified := range slices.Concat(measured, release) {
		if !slices.Contains(present, classified) {
			t.Errorf(inputsStaleClassificationFormat, classified)
		}
	}
}

func TestCampaignInputManifestClassifiesPaths(t *testing.T) {
	manifest := newCampaignInputManifest()
	for candidate, isMeasured := range map[string]bool{
		"services/dispat/internal/cli/root.go":            true,
		"services/dispat/go.mod":                          true,
		"pkg/models/release.go":                           true,
		"go.work":                                         true,
		"go.work.sum":                                     true,
		"tools/go.mod":                                    true,
		"tests/integration/go.sum":                        true,
		"tests/experiments/dispat.yaml":                   true,
		"tests/experiments/Dockerfile.llvm.dockerignore":  true,
		"tools/llvmcloud/provision.go":                    true,
		"tools/llvmexperiment/collect.go":                 true,
		"tools/llvmexperiment/main.go":                    true,
		"tools/internal/executionmeasurement/derive.go":   true,
		"tools/measurement/main.go":                       true,
		".github/workflows/build-experiments.yml":         true,
		"tools/llvmexperiment/selection.go":               false,
		"tools/llvmexperiment/import.go":                  false,
		"tools/llvmexperiment/selection_inputs.go":        false,
		"tools/llvmexperiment/selection_test.go":          false,
		"services/dispat/internal/cli/testdata/plan.json": false,
		"services/dispat/CHANGELOG.md":                    false,
		"tests/experiments/README.MD":                     false,
		"tests/integration/release_test.go":               false,
		"tools/testreport/main.go":                        false,
		".github/workflows/release.yml":                   false,
		"pkgs/other.go":                                   false,
		"go.work.other":                                   false,
		"packages/docs/docs/internals/experiments.mdx":    false,
		"specs/agent-guide/README.md":                     false,
	} {
		if manifest.isMeasured(candidate) != isMeasured {
			t.Errorf(inputsMeasuredPathErrorFormat, candidate, !isMeasured, isMeasured)
		}
	}
	base, err := manifest.readListing(makeMeasuredListing(historyFixtureBaseVariant))
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		Listing     []byte
		IsUnchanged bool
	}{
		{Listing: append(makeMeasuredListing(historyFixtureBaseVariant), fmt.Sprintf(inputsUnmeasuredEntryFormat, historyFixtureBaseVariant, historyFixtureChangedVariant)...), IsUnchanged: true},
		{Listing: makeMeasuredListing(historyFixtureChangedVariant), IsUnchanged: false},
	} {
		inputs, err := manifest.readListing(scenario.Listing)
		if err != nil || (inputs.Digest == base.Digest) != scenario.IsUnchanged {
			t.Fatalf(inputsDigestErrorFormat, inputs.Digest == base.Digest, scenario.Listing, scenario.IsUnchanged)
		}
	}
}

func TestCampaignSelectionRecordRetainsBothRevisionsAndWalkEvidence(t *testing.T) {
	fixture := newCampaignSelectionFixture(t)
	selected, err := fixture.Selector.selectPair(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	record := campaignSelectionRecord{Selection: selected, CheckoutRevision: selectionFixtureOtherRevision, MeasuredInputsDigest: inputsFixtureDigest,
		EquivalentRevisionCount: inputsFixtureEquivalentCount, ExaminedRevisionCount: inputsFixtureExaminedCount,
		SkippedCandidates: []campaignSkippedCandidate{{Revision: selectionFixtureOtherRevision, Reason: inputsFixtureSkipReason}}}
	directory := t.TempDir()
	outputPath := filepath.Join(directory, selectionFixtureOutputName)
	if err := os.WriteFile(outputPath, []byte(selectionFixtureOutputBefore), fileMode); err != nil {
		t.Fatal(err)
	}
	if err := record.retainOutputs(campaignSelectionOutputPaths{Output: outputPath, Temporary: directory}); err != nil {
		t.Fatal(err)
	}
	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	expected := selectionFixtureOutputBefore + fmt.Sprintf(campaignOutputFormat, fixture.LLVM.ID, fixture.LLVM.Attempt, selected.LLVM.Artifact.ID,
		fixture.Kernel.ID, fixture.Kernel.Attempt, selected.Kernel.Artifact.ID) + fmt.Sprintf(campaignSourceRevisionOutputFormat, selectionFixtureRevision)
	if string(output) != expected {
		t.Fatalf(inputsOutputErrorFormat, output, expected)
	}
	content, err := os.ReadFile(filepath.Join(directory, campaignSelectionReceiptFileName))
	if err != nil {
		t.Fatal(err)
	}
	var receipt campaignSelectionReceipt
	if err := json.Unmarshal(content, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Revision != selectionFixtureRevision || receipt.CheckoutRevision != selectionFixtureOtherRevision ||
		receipt.MeasuredInputsDigest != inputsFixtureDigest || receipt.EquivalentRevisionCount != inputsFixtureEquivalentCount ||
		receipt.ExaminedRevisionCount != inputsFixtureExaminedCount || !slices.Equal(receipt.SkippedCandidates, record.SkippedCandidates) ||
		!slices.Equal(receipt.MeasuredInputRoots, listMeasuredInputRoots()) || receipt.Policy != campaignSelectionReceiptPolicy ||
		receipt.MaximumRequestsCount != campaignMetadataMaximumRequestsCount || receipt.MaximumCandidatesCount != campaignCandidateMaximumCount {
		t.Fatalf(inputsReceiptErrorFormat, receipt)
	}
	summary := bytes.Buffer{}
	if err := record.writeSummary(&summary); err != nil {
		t.Fatal(err)
	}
	for _, expectedText := range []string{selectionFixtureRevision, selectionFixtureOtherRevision, inputsFixtureDigest} {
		if !strings.Contains(summary.String(), expectedText) {
			t.Fatalf(inputsSummaryErrorFormat, summary.String(), expectedText)
		}
	}
	failure := failingCampaignWriter{Failure: os.ErrClosed}
	if record.writeSummary(failure) == nil || record.writeOutputs(failure) == nil {
		t.Fatal(historyLogWriteErrorMessage)
	}
	missingOutput := campaignSelectionOutputPaths{Output: filepath.Join(t.TempDir(), selectionFixtureOutputName), Temporary: t.TempDir()}
	if err := record.retainOutputs(missingOutput); err == nil {
		t.Fatal(selectionReceiptOutputFailureErrorMessage)
	}
}

func TestCampaignSelectionEntryPointPublishesMeasuredRevision(t *testing.T) {
	directory := t.TempDir()
	fixture := newCampaignSelectionFixture(t)
	replies := filepath.Join(directory, inputsFixtureReplyDirectory)
	if err := os.Mkdir(replies, directoryMode); err != nil {
		t.Fatal(err)
	}
	for endpoint, content := range fixture.Replies {
		name := endpoint
		for _, character := range strings.Split(inputsFixtureEndpointReplacements, campaignSelectionEmptyText) {
			name = strings.ReplaceAll(name, character, inputsFixtureEndpointReplacement)
		}
		if err := os.WriteFile(filepath.Join(replies, name), content, fileMode); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		campaignMetadataCommandName: inputsFixtureGHScript,
		campaignGitCommandName:      inputsFixtureGitScript,
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), executableFileMode); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string][]byte{
		inputsFixtureRevisionsFile: []byte(selectionFixtureRevision + historyFixtureRevisionSeparator),
		inputsFixtureListingFile:   makeMeasuredListing(historyFixtureBaseVariant),
	} {
		if err := os.WriteFile(filepath.Join(directory, name), content, fileMode); err != nil {
			t.Fatal(err)
		}
	}
	outputPath := filepath.Join(directory, selectionFixtureOutputName)
	if err := os.WriteFile(outputPath, []byte(selectionFixtureOutputBefore), fileMode); err != nil {
		t.Fatal(err)
	}
	t.Setenv(selectionFixturePathEnvironment, fmt.Sprintf(inputsFixtureSearchPathFormat, directory))
	t.Setenv(campaignRepositoryEnvironmentName, selectionFixtureRepository)
	t.Setenv(campaignRevisionEnvironmentName, selectionFixtureRevision)
	t.Setenv(campaignOutputEnvironmentName, outputPath)
	t.Setenv(campaignTemporaryEnvironmentName, directory)
	t.Setenv(campaignDebugEnvironmentName, campaignSelectionEmptyText)
	err := selectCampaigns(t.Context(), nil)
	output, readError := os.ReadFile(outputPath)
	if err != nil || readError != nil || !strings.HasSuffix(string(output), fmt.Sprintf(campaignSourceRevisionOutputFormat, selectionFixtureRevision)) {
		t.Fatalf(inputsEntryOutputErrorFormat, output, err)
	}
	if err := selectCampaigns(t.Context(), nil); err == nil {
		t.Fatal(selectionReceiptOverwriteErrorMessage)
	}
}
