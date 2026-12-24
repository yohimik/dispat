package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	manualTestTrialID         = "manual-trial"
	manualTestManifestContent = "{\"task\":\"manual\"}\n"
	manualTestRetiredMode     = "manual-gcp-split"
)

var manualTestBackends = []string{"X86", "AArch64"}

func TestManualSplitRunsOneExplicitPackagePerLocalExecutor(t *testing.T) {
	t.Setenv(cloudTokenEnvironmentName, "")
	t.Setenv(cloudIDEnvironmentName, "")
	for _, tool := range []string{nxTool, lernaTool, turboTool} {
		if _, err := parseOptions([]string{"--tool", tool, "--mode", manualTestRetiredMode}); err == nil {
			t.Fatalf("%s accepted the retired cloud split mode", tool)
		}
		settings, err := parseOptions([]string{"--tool", tool, "--mode", manualSplitMode})
		if err != nil {
			t.Fatal(err)
		}
		if status, reason := availability(settings); status != "" {
			t.Fatalf("the local manual split must not require Nx Cloud or a remote machine: %s %s", status, reason)
		}
		for index, backend := range manualTestBackends {
			node := nodeFixture{Name: nodeNamePrefix + backend, Root: filepath.Join(t.TempDir(), backend), EvidenceDir: filepath.Join(t.TempDir(), backend+"-evidence")}
			item := taskForBackend(settings, manualTestTrialID, backend)
			command := manualNodeCommand(settings, node, item, nil, io.Discard)
			if command.Name != tool || command.Dir != node.Root || !slices.Contains(command.Env, "NX_NO_CLOUD=true") ||
				!slices.Contains(command.Env, "NX_AGENT_NAME="+node.Name) || !slices.Contains(command.Env, taskEvidenceEnvironment+"="+node.EvidenceDir) {
				t.Fatalf("executor %d uses the wrong identity, evidence folder or Cloud mode: %+v", index, command)
			}
			if tool == nxTool && !slices.Contains(command.Args, item.Name+":"+buildScriptName) || tool == lernaTool && !slices.Contains(command.Args, item.Name) ||
				tool == turboTool && !slices.Contains(command.Args, turboFilterFlagPrefix+item.Name) {
				t.Fatalf("executor %s did not receive exactly its selected backend: %+v", node.Name, command.Args)
			}
			if tool == turboTool && !slices.Contains(command.Args, turboCacheDisabledFlag) || tool == turboTool && !slices.Contains(command.Args, turboLooseEnvironmentFlag) ||
				tool == turboTool && !slices.Contains(command.Env, turboTelemetryDisabledEnvironment) {
				t.Fatalf("Turborepo executor %s may use its cache, filter the task's environment or report usage: %+v", node.Name, command)
			}
		}
	}
}

// Turborepo has no distributed executor of its own, so the harness's split is
// the one mode it runs.
func TestTurborepoRunsOnlyTheManualSplit(t *testing.T) {
	for _, mode := range []string{distributedMode, compilationMode} {
		if _, err := parseOptions([]string{"--tool", turboTool, "--mode", mode}); err == nil {
			t.Fatalf("Turborepo accepted mode %s", mode)
		}
	}
}

// The Turborepo fixture adds what Turborepo needs, a package manager and an
// uncached build task, and the Nx and Lerna fixtures stay as they were.
func TestTurborepoFixtureAddsOnlyWhatTurborepoNeeds(t *testing.T) {
	read := func(tool string) (string, bool) {
		settings, err := parseOptions([]string{"--tool", tool, "--mode", manualSplitMode, "--source", t.TempDir(), "--trial-id", "fixture"})
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		data := fixture{Root: root}
		for _, backend := range manualTestBackends {
			data.Tasks = append(data.Tasks, taskForBackend(settings, manualTestTrialID, backend))
		}
		if err := writeFixtureConfiguration(data, settings); err != nil {
			t.Fatal(err)
		}
		manifest, err := os.ReadFile(filepath.Join(root, "package.json"))
		if err != nil {
			t.Fatal(err)
		}
		turbo, err := os.ReadFile(filepath.Join(root, turboConfigurationFileName))
		if err == nil && !strings.Contains(string(turbo), `"cache": false`) {
			t.Fatalf("the Turborepo build task may be cached: %s", turbo)
		}
		return string(manifest), err == nil
	}
	turboManifest, hasTurbo := read(turboTool)
	if !hasTurbo || !strings.Contains(turboManifest, `"packageManager": "`+turboPackageManager+`"`) {
		t.Fatalf("the Turborepo fixture lacks turbo.json or a package manager: %s", turboManifest)
	}
	for _, tool := range []string{nxTool, lernaTool} {
		if manifest, hasTurbo := read(tool); hasTurbo || strings.Contains(manifest, "packageManager") {
			t.Fatalf("the %s fixture carries Turborepo's settings: %s", tool, manifest)
		}
	}
}

// The build campaign is a script in the harness configuration; every line it
// prints is a cell the harness accepts, and each tool that splits builds by
// hand has its cell.
func TestBuildCampaignEnumeratesEveryTool(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "tests", "experiments", "dispat.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var configuration struct {
		Scripts map[string]string `yaml:"scripts"`
	}
	if err := yaml.Unmarshal(content, &configuration); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("sh", "-c", configuration.Scripts["build-cells"]).Output()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("build campaign line %q is not `<tool> <mode>`", line)
		}
		if _, err := parseOptions([]string{"--tool", fields[0], "--mode", fields[1]}); err != nil || seen[line] {
			t.Fatalf("build campaign line %q is unknown or repeated: %v", line, err)
		}
		seen[line] = true
	}
	for _, tool := range []string{nxTool, lernaTool, turboTool} {
		if !seen[tool+" "+manualSplitMode] {
			t.Errorf("the build campaign leaves out %s %s", tool, manualSplitMode)
		}
	}
	if !seen[changesetsTool+" "+distributedMode] {
		t.Errorf("the build campaign leaves out %s %s", changesetsTool, distributedMode)
	}
}

func TestManualSplitCollectsEachExecutorsOwnArtifacts(t *testing.T) {
	settings, err := parseOptions([]string{"--tool", nxTool, "--mode", manualSplitMode, "--profile", smokeProfile})
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	data := fixture{Root: filepath.Join(work, "coordinator")}
	for _, backend := range manualTestBackends {
		item := taskForBackend(settings, manualTestTrialID, backend)
		node := nodeFixture{Name: nodeNamePrefix + backend, Root: filepath.Join(work, backend)}
		data.Tasks, data.Nodes = append(data.Tasks, item), append(data.Nodes, node)
		returned := filepath.Join(node.Root, artifactsDirectory, item.Name)
		if err := os.MkdirAll(returned, directoryMode); err != nil {
			t.Fatal(err)
		}
		for _, name := range workloadOutputs(item.Workload, item.Profile) {
			if err := os.WriteFile(filepath.Join(returned, name), []byte(node.Name+name), executableFileMode); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(returned, manifestFileName), []byte(manualTestManifestContent), fileMode); err != nil {
			t.Fatal(err)
		}
	}
	if err := collectManualArtifacts(data); err != nil {
		t.Fatal(err)
	}
	for index, item := range data.Tasks {
		for _, name := range workloadOutputs(item.Workload, item.Profile) {
			content, err := os.ReadFile(filepath.Join(data.Root, artifactsDirectory, item.Name, name))
			if err != nil || string(content) != data.Nodes[index].Name+name {
				t.Fatalf("%s/%s did not come from its own executor: %q, %v", item.Name, name, content, err)
			}
		}
		info, err := os.Stat(filepath.Join(data.Root, artifactsDirectory, item.Name, manifestFileName))
		if err != nil || info.Mode().Perm() != fileMode {
			t.Fatalf("%s manifest was not copied as a plain file: %v, %v", item.Name, info, err)
		}
	}
	if err := collectManualArtifacts(data); !errors.Is(err, os.ErrExist) {
		t.Fatalf("a second collection replaced files already in the coordinator: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(data.Nodes[0].Root, artifactsDirectory)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(data.Root, artifactsDirectory)); err != nil {
		t.Fatal(err)
	}
	if err := collectManualArtifacts(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an executor that returned nothing was not refused: %v", err)
	}
}
