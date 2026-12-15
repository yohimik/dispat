package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

// The measured inputs are every repository path that decides what a build
// campaign of build-experiments.yml measures and how. A release may reuse a
// campaign measured at an ancestor only while all of them are byte-identical.
const (
	measuredInputDispatServiceRoot      = "services/dispat"
	measuredInputDispatModulesRoot      = "pkg"
	measuredInputWorkspaceFile          = "go.work"
	measuredInputWorkspaceSumFile       = "go.work.sum"
	measuredInputIntegrationModuleFile  = "tests/integration/go.mod"
	measuredInputIntegrationSumFile     = "tests/integration/go.sum"
	measuredInputToolsModuleFile        = "tools/go.mod"
	measuredInputToolsSumFile           = "tools/go.sum"
	measuredInputExperimentHarnessRoot  = "tests/experiments"
	measuredInputCloudAdapterRoot       = "tools/llvmcloud"
	measuredInputCampaignHarnessRoot    = "tools/llvmexperiment"
	measuredInputMeasurementLibraryRoot = "tools/internal/executionmeasurement"
	measuredInputMeasurementCommandRoot = "tools/measurement"
	measuredInputCampaignWorkflowFile   = campaignWorkflowPath

	measuredInputMarkdownExtension            = ".md"
	measuredInputGoTestSuffix                 = "_test.go"
	measuredInputTestDataDirectoryName        = "testdata"
	measuredInputPathSeparator                = "/"
	measuredInputFileNameSeparator            = " "
	measuredInputListingFieldSeparator        = "\t"
	measuredInputListingEntrySeparator        = "\x00"
	measuredInputListingMetadataCount         = 3
	measuredInputListingModeIndex             = 0
	measuredInputListingObjectIndex           = 2
	measuredInputListingPartCount             = 2
	measuredInputListingMetadataIndex         = 0
	measuredInputListingPathIndex             = 1
	measuredInputCanonicalEntryFormat         = "%s %s\t%s\n"
	measuredInputListingMalformedErrorMessage = "measured input listing is malformed"
	measuredInputMalformedErrorFormat         = "measured input listing entry %q is not \"<mode> <type> <object>\\t<path>\": %w"
	measuredInputMissingPathErrorFormat       = "measured input %s is absent at checkout %s; the measured input manifest names a path the checkout no longer has"

	// Campaign-side files run inside the campaign image (`llvmexperiment run`
	// and `build`) or collect its report (`collect`), so they are measured.
	measuredCampaignHarnessFileNames = "build.go cloud.go collect.go collect_hardware.go collect_kernel.go " +
		"collect_kernel_evidence.go collect_measurement.go execute.go fixture.go kernel.go kernel_errors.go " +
		"kernel_verify.go main.go manual.go measurement.go process_unix.go process_windows.go remote.go " +
		"task_evidence.go workload.go"
	// Release-side files only select, validate and import finished campaigns at
	// release time. Measuring them would let this selector invalidate the very
	// campaigns it selects.
	releaseCampaignFileNames = "import.go import_cleanup.go import_cloud.go import_docker.go import_evidence.go " +
		"import_files.go selection.go selection_api.go selection_candidates.go selection_history.go selection_inputs.go"
)

var errMeasuredInputListingMalformed = errors.New(measuredInputListingMalformedErrorMessage)

// The roots are what build-experiments.yml reads: the dispat build of
// services/dispat through go.work, whose module graph takes in every workspace
// module's requirements; tools/llvmcloud; tests/experiments/Dockerfile with its
// harness context and the measurement command it builds from tools; and
// Dockerfile.llvm and Dockerfile.kernel, whose own .dockerignore files admit
// only tools/go.mod, tools/go.sum, tools/llvmexperiment and
// tools/internal/executionmeasurement. tools/testreport only renders the job
// summary, which the importer neither reads nor keeps.
func listMeasuredInputRoots() []string {
	return []string{
		measuredInputDispatServiceRoot, measuredInputDispatModulesRoot, measuredInputWorkspaceFile, measuredInputWorkspaceSumFile,
		measuredInputIntegrationModuleFile, measuredInputIntegrationSumFile, measuredInputToolsModuleFile, measuredInputToolsSumFile,
		measuredInputExperimentHarnessRoot, measuredInputCloudAdapterRoot, measuredInputCampaignHarnessRoot,
		measuredInputMeasurementLibraryRoot, measuredInputMeasurementCommandRoot, measuredInputCampaignWorkflowFile,
	}
}

func listMeasuredCampaignHarnessFiles() []string {
	return joinCampaignHarnessPaths(measuredCampaignHarnessFileNames)
}

func listReleaseCampaignFiles() []string {
	return joinCampaignHarnessPaths(releaseCampaignFileNames)
}

func joinCampaignHarnessPaths(fileNames string) []string {
	paths := strings.Split(fileNames, measuredInputFileNameSeparator)
	for i, fileName := range paths {
		paths[i] = path.Join(measuredInputCampaignHarnessRoot, fileName)
	}
	return paths
}

type campaignInputManifest struct {
	Roots         []string
	RequiredPaths []string
	ReleaseFiles  map[string]struct{}
}

type campaignMeasuredInputs struct {
	Digest string
	Paths  []string
}

func newCampaignInputManifest() campaignInputManifest {
	manifest := campaignInputManifest{
		Roots:         listMeasuredInputRoots(),
		RequiredPaths: slices.Concat(listMeasuredInputRoots(), listMeasuredCampaignHarnessFiles()),
		ReleaseFiles:  make(map[string]struct{}),
	}
	for _, releaseFile := range listReleaseCampaignFiles() {
		manifest.ReleaseFiles[releaseFile] = struct{}{}
	}
	return manifest
}

func (manifest campaignInputManifest) isMeasured(candidate string) bool {
	if !slices.ContainsFunc(manifest.Roots, func(root string) bool { return isPathWithin(candidate, root) }) {
		return false
	}
	if _, isReleaseFile := manifest.ReleaseFiles[candidate]; isReleaseFile {
		return false
	}
	if strings.EqualFold(path.Ext(candidate), measuredInputMarkdownExtension) || strings.HasSuffix(candidate, measuredInputGoTestSuffix) {
		return false
	}
	return !slices.Contains(strings.Split(candidate, measuredInputPathSeparator), measuredInputTestDataDirectoryName)
}

func isPathWithin(candidate, root string) bool {
	return candidate == root || strings.HasPrefix(candidate, root+measuredInputPathSeparator)
}

// readListing reads `git ls-tree -r -z --full-tree` output and digests the
// mode, object ID and path of every measured file in listing order.
func (manifest campaignInputManifest) readListing(listing []byte) (campaignMeasuredInputs, error) {
	canonical := bytes.Buffer{}
	inputs := campaignMeasuredInputs{}
	for _, entry := range strings.Split(string(listing), measuredInputListingEntrySeparator) {
		if entry == campaignSelectionEmptyText {
			continue
		}
		parts := strings.SplitN(entry, measuredInputListingFieldSeparator, measuredInputListingPartCount)
		if len(parts) != measuredInputListingPartCount || parts[measuredInputListingPathIndex] == campaignSelectionEmptyText {
			return campaignMeasuredInputs{}, fmt.Errorf(measuredInputMalformedErrorFormat, entry, errMeasuredInputListingMalformed)
		}
		metadata := strings.Fields(parts[measuredInputListingMetadataIndex])
		if len(metadata) != measuredInputListingMetadataCount {
			return campaignMeasuredInputs{}, fmt.Errorf(measuredInputMalformedErrorFormat, entry, errMeasuredInputListingMalformed)
		}
		filePath := parts[measuredInputListingPathIndex]
		if !manifest.isMeasured(filePath) {
			continue
		}
		canonical.WriteString(fmt.Sprintf(measuredInputCanonicalEntryFormat, metadata[measuredInputListingModeIndex], metadata[measuredInputListingObjectIndex], filePath))
		inputs.Paths = append(inputs.Paths, filePath)
	}
	digest := sha256.Sum256(canonical.Bytes())
	inputs.Digest = hex.EncodeToString(digest[:])
	return inputs, nil
}

func (manifest campaignInputManifest) requirePresence(inputs campaignMeasuredInputs, revision string) error {
	for _, required := range manifest.RequiredPaths {
		if !slices.ContainsFunc(inputs.Paths, func(filePath string) bool { return isPathWithin(filePath, required) }) {
			return fmt.Errorf(measuredInputMissingPathErrorFormat, required, revision)
		}
	}
	return nil
}
