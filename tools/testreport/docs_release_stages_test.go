package main

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	docsReleaseConfigPath           = "../../packages/docs/dispat.yaml"
	experimentsConfigPath           = "../../tests/experiments/dispat.yaml"
	docsReleaseBuildStage           = "build"
	docsReleaseDownloadStage        = "download"
	docsReleaseExperimentStage      = "experiment"
	docsReleaseMeasureStage         = "measure"
	docsReleaseModesStage           = "modes"
	docsReleaseModeExperiments      = "mode-experiments"
	docsReleaseModeCampaign         = "dispat exec mode-experiments --for pkg:experiments --in pkg:experiments"
	docsReleaseModeOutput           = "REPORT_MODE_EXPERIMENTS="
	docsReleaseModeOutputReference  = "${DISPAT_OUTPUT_REPORT_MODE_EXPERIMENTS:-}"
	docsReleaseRepetitionsSetting   = "EXPERIMENTS_BUILD_REPETITIONS"
	docsReleaseModeRepetitions      = "EXPERIMENTS_MODES_REPETITIONS"
	docsReleaseReportStage          = "report"
	docsReleaseBeforeBuildHook      = "beforeBuild"
	docsReleaseSizesScript          = "binary-sizes"
	docsReleaseExperimentsScript    = "experiments"
	docsReleaseBuildExperiments     = "build-experiments"
	docsReleaseReportScript         = "test-report"
	docsReleaseDelegatedCampaign    = "dispat exec build-experiments --for pkg:experiments --in pkg:experiments"
	docsReleaseBuildOutput          = "REPORT_BUILD_EXPERIMENTS="
	docsReleaseBuildOutputReference = "${DISPAT_OUTPUT_REPORT_BUILD_EXPERIMENTS:-}"
	docsReleaseWorkloadSetting      = "EXPERIMENTS_BUILD_WORKLOAD"
	docsReleaseProfileSetting       = "EXPERIMENTS_BUILD_PROFILE"
	docsReleaseTimeoutSetting       = "EXPERIMENTS_BUILD_TIMEOUT"
	docsReleaseJobsSetting          = "EXPERIMENTS_BUILD_JOBS"
	docsReleaseCPUsSetting          = "EXPERIMENTS_BUILD_CPUS"
	docsReleaseWorkload             = "llvm"
	docsReleaseProfile              = "smoke"
	docsReleaseExecutorCount        = 2
	docsReleaseMaximumCellDuration  = time.Hour
	docsReleaseCacheStepName        = "Restore release experiment records"
	docsReleaseCachePathKey         = "path"
	docsReleaseExperimentsPath      = "coverage/experiments/*"
	docsReleaseRunIDInput           = "run-id"
	docsReleaseExperimentsEnvPrefix = "EXPERIMENTS_"
	docsReleaseActionsPermission    = "actions"
	docsReleaseStageErrorFormat     = "docs flow stage %s runs %q before %v labelled %q, want %q before %v with a label"
	docsReleaseParallelErrorFormat  = "docs flow stage %s must state that it runs beside %v, got %v"
	docsReleaseSettingErrorFormat   = "docs env %s = %q, want %s"
	docsReleaseScriptErrorFormat    = "%s script %s must not carry %q"
)

// docsReleaseCellExclusions are the build experiments' cell prefixes the
// release's record cache leaves out.
var docsReleaseCellExclusions = []string{"!coverage/experiments/llvm-*", "!coverage/experiments/linux-kernel-*", "!coverage/experiments/modes-*"}

// docsReleaseRetiredCommands are the spellings of the cross-run campaign
// selection and import this release no longer has.
var docsReleaseRetiredCommands = []string{"select-build-campaigns", "import-build-campaigns", "llvmexperiment select", "import-campaigns"}

type docsReleaseStage struct {
	Script   string    `yaml:"script"`
	Before   yaml.Node `yaml:"before"`
	Parallel yaml.Node `yaml:"parallel"`
	Label    string    `yaml:"label"`
}

type docsReleaseConfig struct {
	Env     map[string]string    `yaml:"env"`
	Scripts map[string]string    `yaml:"scripts"`
	Flow    map[string]yaml.Node `yaml:"flow"`
}

func readDocsReleaseConfig(t *testing.T, path string) docsReleaseConfig {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config docsReleaseConfig
	if err := yaml.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}
	return config
}

func decodeDocsReleaseNames(t *testing.T, node yaml.Node) []string {
	t.Helper()
	if node.Kind == 0 {
		return nil
	}
	if node.Kind == yaml.ScalarNode {
		return []string{node.Value}
	}
	var names []string
	if err := node.Decode(&names); err != nil {
		t.Fatal(err)
	}
	return names
}

func decodeDocsReleaseStage(t *testing.T, config docsReleaseConfig, name string) docsReleaseStage {
	t.Helper()
	node, isPresent := config.Flow[name]
	if !isPresent || node.Kind != yaml.MappingNode {
		t.Fatalf("docs flow has no placed stage %s", name)
	}
	var stage docsReleaseStage
	if err := node.Decode(&stage); err != nil {
		t.Fatal(err)
	}
	return stage
}

func TestDocsReleaseMeasuresBuildExperimentsInItsOwnStage(t *testing.T) {
	config := readDocsReleaseConfig(t, docsReleaseConfigPath)
	if _, isPresent := config.Flow[docsReleaseBeforeBuildHook]; isPresent {
		t.Fatal("the site's inputs are stages of their own; a beforeBuild list would run them one after another")
	}
	for _, expected := range []struct {
		stage, script string
		before        []string
	}{
		{docsReleaseDownloadStage, docsReleaseSizesScript, []string{docsReleaseBuildStage}},
		{docsReleaseExperimentStage, docsReleaseExperimentsScript, []string{docsReleaseModesStage}},
		{docsReleaseModesStage, docsReleaseModeExperiments, []string{docsReleaseMeasureStage}},
		{docsReleaseMeasureStage, docsReleaseBuildExperiments, []string{docsReleaseReportStage}},
		{docsReleaseReportStage, docsReleaseReportScript, []string{docsReleaseBuildStage}},
	} {
		stage := decodeDocsReleaseStage(t, config, expected.stage)
		before := decodeDocsReleaseNames(t, stage.Before)
		if stage.Script != expected.script || !slices.Equal(before, expected.before) || stage.Label == "" {
			t.Errorf(docsReleaseStageErrorFormat, expected.stage, stage.Script, before, stage.Label, expected.script, expected.before)
		}
	}
	download := decodeDocsReleaseStage(t, config, docsReleaseDownloadStage)
	parallel := decodeDocsReleaseNames(t, download.Parallel)
	for _, name := range []string{docsReleaseExperimentStage, docsReleaseModesStage, docsReleaseMeasureStage, docsReleaseReportStage} {
		if !slices.Contains(parallel, name) {
			t.Errorf(docsReleaseParallelErrorFormat, docsReleaseDownloadStage, name, parallel)
		}
	}
	measure := config.Scripts[docsReleaseBuildExperiments]
	if !strings.Contains(measure, docsReleaseDelegatedCampaign) || !strings.Contains(measure, docsReleaseBuildOutput) {
		t.Error("the build experiments stage must run the harness's campaign and export the cells it recorded")
	}
	if !strings.Contains(config.Scripts[docsReleaseBuildStage], docsReleaseBuildOutputReference) {
		t.Error("the site build must check the report for the build experiments' cells")
	}
	modes := config.Scripts[docsReleaseModeExperiments]
	if !strings.Contains(modes, docsReleaseModeCampaign) || !strings.Contains(modes, docsReleaseModeOutput) {
		t.Error("the mode experiments stage must run the harness's campaign and export the cells it recorded")
	}
	if !strings.Contains(config.Scripts[docsReleaseBuildStage], docsReleaseModeOutputReference) {
		t.Error("the site build must check the report for the mode experiments' cells")
	}
	for name, script := range config.Scripts {
		for _, retired := range docsReleaseRetiredCommands {
			if strings.Contains(script, retired) {
				t.Errorf(docsReleaseScriptErrorFormat, docsReleaseConfigPath, name, retired)
			}
		}
	}
}

func TestDocsReleaseBuildExperimentSettingsFitTheRunner(t *testing.T) {
	settings := readDocsReleaseConfig(t, docsReleaseConfigPath).Env
	if settings[docsReleaseWorkloadSetting] != docsReleaseWorkload {
		t.Errorf(docsReleaseSettingErrorFormat, docsReleaseWorkloadSetting, settings[docsReleaseWorkloadSetting], docsReleaseWorkload)
	}
	if settings[docsReleaseProfileSetting] != docsReleaseProfile {
		t.Errorf(docsReleaseSettingErrorFormat, docsReleaseProfileSetting, settings[docsReleaseProfileSetting], docsReleaseProfile)
	}
	timeout, err := time.ParseDuration(settings[docsReleaseTimeoutSetting])
	if err != nil || timeout <= 0 || timeout > docsReleaseMaximumCellDuration {
		t.Errorf(docsReleaseSettingErrorFormat, docsReleaseTimeoutSetting, settings[docsReleaseTimeoutSetting], "a positive duration of at most an hour")
	}
	for _, name := range []string{docsReleaseRepetitionsSetting, docsReleaseModeRepetitions} {
		if repetitions, err := strconv.Atoi(settings[name]); err != nil || repetitions < 1 {
			t.Errorf(docsReleaseSettingErrorFormat, name, settings[name], "a positive repetition count")
		}
	}
	jobs, jobsErr := strconv.Atoi(settings[docsReleaseJobsSetting])
	cpus, cpusErr := strconv.Atoi(settings[docsReleaseCPUsSetting])
	if jobsErr != nil || cpusErr != nil || jobs < 1 || jobs*docsReleaseExecutorCount > cpus {
		t.Errorf("both executors' build jobs must fit the cell's CPU limit: jobs %q, CPUs %q", settings[docsReleaseJobsSetting], settings[docsReleaseCPUsSetting])
	}
}

func TestReleaseMeasuresItsOwnExperimentsWithoutSelectingOtherRuns(t *testing.T) {
	harness := readDocsReleaseConfig(t, experimentsConfigPath)
	for name, script := range harness.Scripts {
		for _, retired := range docsReleaseRetiredCommands {
			if strings.Contains(name, retired) || strings.Contains(script, retired) {
				t.Errorf(docsReleaseScriptErrorFormat, experimentsConfigPath, name, retired)
			}
		}
	}
	release := readReleaseWorkflow(t).Jobs[releaseWorkflowPublishJob]
	if _, isPresent := release.Permissions[docsReleaseActionsPermission]; isPresent {
		t.Error("the release job reads no other run's artifacts and needs no actions permission")
	}
	for name := range release.Env {
		if strings.HasPrefix(name, docsReleaseExperimentsEnvPrefix) {
			t.Errorf("the release job still carries campaign selection variable %s", name)
		}
	}
	isCacheChecked := false
	for _, step := range release.Steps {
		if _, isPresent := step.With[docsReleaseRunIDInput]; isPresent {
			t.Errorf("release step %s downloads another run's artifacts", step.Uses)
		}
		for name := range step.Env {
			if strings.HasPrefix(name, docsReleaseExperimentsEnvPrefix) {
				t.Errorf("a release step still carries campaign selection variable %s", name)
			}
		}
		for _, retired := range docsReleaseRetiredCommands {
			if strings.Contains(step.Run, retired) {
				t.Errorf("a release step still runs %q", retired)
			}
		}
		if !strings.Contains(step.With[docsReleaseCachePathKey], docsReleaseExperimentsPath) {
			continue
		}
		isCacheChecked = true
		for _, exclusion := range docsReleaseCellExclusions {
			if !strings.Contains(step.With[docsReleaseCachePathKey], exclusion) {
				t.Errorf("%s must leave the build experiments' cells out with %s", docsReleaseCacheStepName, exclusion)
			}
		}
	}
	if !isCacheChecked {
		t.Errorf("the release has no %s step over %s", docsReleaseCacheStepName, docsReleaseExperimentsPath)
	}
}
