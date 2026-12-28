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
	docs := readDocsReleaseConfig(t, docsReleaseConfigPath)
	experiments := readDocsReleaseConfig(t, experimentsConfigPath)
	if _, present := docs.Flow[docsReleaseBeforeBuildHook]; present {
		t.Fatal("the site's inputs must run as named stages")
	}
	for _, expected := range []struct {
		config              docsReleaseConfig
		stage, script, next string
	}{
		{experiments, docsReleaseExperimentStage, "release-experiment-records", docsReleaseModesStage},
		{experiments, docsReleaseModesStage, "mode-experiment-records", docsReleaseMeasureStage},
		{experiments, docsReleaseMeasureStage, "build-experiment-records", "seal"},
		{experiments, "seal", "seal-experiment-records", "publish"},
		{docs, docsReleaseDownloadStage, docsReleaseSizesScript, docsReleaseBuildStage},
		{docs, "readExperiments", "experiment-records", docsReleaseReportStage},
		{docs, docsReleaseReportStage, docsReleaseReportScript, docsReleaseBuildStage},
	} {
		stage := decodeDocsReleaseStage(t, expected.config, expected.stage)
		before := decodeDocsReleaseNames(t, stage.Before)
		if stage.Script != expected.script || !slices.Equal(before, []string{expected.next}) || stage.Label == "" {
			t.Errorf(docsReleaseStageErrorFormat, expected.stage, stage.Script, before, stage.Label, expected.script, []string{expected.next})
		}
	}
	var start struct {
		After yaml.Node `yaml:"after"`
	}
	node := experiments.Flow[docsReleaseExperimentStage]
	if err := node.Decode(&start); err != nil {
		t.Fatal(err)
	}
	if after := decodeDocsReleaseNames(t, start.After); !slices.Equal(after, []string{docsReleaseBuildStage}) {
		t.Errorf("release experiments must start after image preparation, got %v", after)
	}
	for stage, script := range map[string]string{
		docsReleaseBuildStage: "prepare-experiment-records",
		"publish":             "publish-experiment-records",
	} {
		if experiments.Flow[stage].Value != script {
			t.Errorf("experiments flow stage %s must run %s, got %q", stage, script, experiments.Flow[stage].Value)
		}
	}
	download := decodeDocsReleaseStage(t, docs, docsReleaseDownloadStage)
	parallel := decodeDocsReleaseNames(t, download.Parallel)
	for _, name := range []string{"readExperiments", docsReleaseReportStage} {
		if !slices.Contains(parallel, name) {
			t.Errorf(docsReleaseParallelErrorFormat, docsReleaseDownloadStage, name, parallel)
		}
	}
	for _, name := range []string{docsReleaseExperimentsScript, docsReleaseModeExperiments, docsReleaseBuildExperiments} {
		if _, present := docs.Scripts[name]; present {
			t.Errorf("docs must get the %s cells through the release reader", name)
		}
	}
	for _, reference := range []string{
		"${DISPAT_OUTPUT_REPORT_EXPERIMENTS:-}", docsReleaseModeOutputReference, docsReleaseBuildOutputReference,
	} {
		if !strings.Contains(docs.Scripts[docsReleaseBuildStage], reference) {
			t.Errorf("the site build must check the report for the cells in %s", reference)
		}
	}
	for name, script := range docs.Scripts {
		for _, retired := range docsReleaseRetiredCommands {
			if strings.Contains(script, retired) {
				t.Errorf(docsReleaseScriptErrorFormat, docsReleaseConfigPath, name, retired)
			}
		}
	}
}

func TestDocsReleaseBuildExperimentSettingsFitTheRunner(t *testing.T) {
	driver, err := os.ReadFile("../../tests/experiments/lib/release-records.sh")
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]string{}
	for _, line := range strings.Split(string(driver), "\n") {
		export, found := strings.CutPrefix(line, "export ")
		if !found {
			continue
		}
		name, expression, found := strings.Cut(export, "=")
		if !found {
			continue
		}
		fallback, found := strings.CutPrefix(expression, "${"+name+"-")
		if found {
			settings[name] = strings.TrimSuffix(fallback, "}")
		}
	}
	packageSettings := readDocsReleaseConfig(t, experimentsConfigPath).Env
	for _, name := range []string{
		docsReleaseWorkloadSetting, docsReleaseProfileSetting, docsReleaseTimeoutSetting,
		docsReleaseJobsSetting, docsReleaseCPUsSetting, docsReleaseRepetitionsSetting, docsReleaseModeRepetitions,
	} {
		if _, present := packageSettings[name]; present {
			t.Errorf("release runner setting %s must not change direct campaign commands", name)
		}
	}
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
		for _, oldPath := range append([]string{docsReleaseExperimentsPath}, docsReleaseCellExclusions...) {
			if strings.Contains(step.With[docsReleaseCachePathKey], oldPath) {
				t.Errorf("release step %s still carries the %s cache path %s", step.Uses, docsReleaseCacheStepName, oldPath)
			}
		}
	}
	for operation, command := range map[string]string{
		"prepare-experiment-records": "prepare",
		"seal-experiment-records":    "seal",
		"verify-experiment-records":  "verify",
		"publish-experiment-records": "publish",
	} {
		want := "sh lib/release-records.sh " + command
		if harness.Scripts[operation] != want {
			t.Errorf("experiment records script %s = %q, want %q", operation, harness.Scripts[operation], want)
		}
	}
	driver, err := os.ReadFile("../../tests/experiments/lib/release-records.sh")
	if err != nil {
		t.Fatal(err)
	}
	shell := string(driver)
	for _, command := range []string{
		`decisions=$(records prepare`,
		`if printf '%s\n' "$decisions" | grep -q ' measure$'; then`,
		`records ready "$directory" "$operation" || status=$?`,
	} {
		if !strings.Contains(shell, command) {
			t.Errorf("experiment records must consult the reusable assets before a campaign: missing %s", command)
		}
	}
	sweep := strings.Index(shell, `package_exec "$sweep" || campaign_status=$?`)
	summary := strings.Index(shell, "package_exec summary || true")
	sweepResult := strings.Index(shell, `[ "$campaign_status" -eq 0 ] || exit "$campaign_status"`)
	stage := strings.Index(shell, `records stage "$directory" "$operation"`)
	if !strings.HasPrefix(shell, "#!/bin/sh\nset -eu\n") ||
		!strings.Contains(shell, `trap 'status=$?; if [ "$status" -ne 0 ]; then`) ||
		sweep < 0 || summary <= sweep || sweepResult <= summary || stage <= sweepResult {
		t.Error("a failed sweep must retain its exit through the summary and stop before staging campaign assets")
	}
	_, publish, found := strings.Cut(shell, "\n  publish)\n")
	if !found {
		t.Fatal("experiment records have no publish branch")
	}
	firstCheck := strings.Index(publish, `records compare "$directory/assets" || status=$?`)
	complete := strings.Index(publish, `already has the verified assets"; exit 0`)
	upload := strings.Index(publish, "dispat github --ignore-errors=false")
	finalCheck := strings.LastIndex(publish, `records compare "$directory/assets"`)
	if firstCheck < 0 || complete <= firstCheck || upload <= complete || finalCheck <= upload {
		t.Fatal("publishing must compare the existing assets, exit if they are complete, and verify any upload")
	}
}
