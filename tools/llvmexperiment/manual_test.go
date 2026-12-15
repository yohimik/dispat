package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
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
	for _, tool := range []string{nxTool, lernaTool} {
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
			if tool == nxTool && !slices.Contains(command.Args, item.Name+":"+buildScriptName) || tool == lernaTool && !slices.Contains(command.Args, item.Name) {
				t.Fatalf("executor %s did not receive exactly its selected backend: %+v", node.Name, command.Args)
			}
		}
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
