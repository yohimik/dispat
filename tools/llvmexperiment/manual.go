package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const manualArtifactsMissingErrorFormat = "manual split executor %s has no artifacts for %s: %w"

// manualNodeCommand runs one backend on one executor through the tool's own
// task runner. The split is the harness's assignment, not the tool's
// scheduling: neither Nx nor Lerna distributes tasks without Nx Cloud, and
// Turborepo has no distributed executor.
func manualNodeCommand(settings options, node nodeFixture, item task, environment []string, output io.Writer) command {
	request := command{Dir: node.Root, Name: settings.Tool, Env: peerEnvironment(node, environment), Output: output}
	request.Env = append(request.Env, "NX_AGENT_NAME="+node.Name)
	request.Env = append(request.Env, "NX_NO_CLOUD=true", "NX_SKIP_NX_CACHE=true", "NX_CLOUD_DISTRIBUTED_EXECUTION=false")
	switch settings.Tool {
	case nxTool:
		request.Args = []string{"run", item.Name + ":" + buildScriptName, "--parallel=1", "--skip-nx-cache", "--output-style=stream"}
	case turboTool:
		request.Env = append(request.Env, turboTelemetryDisabledEnvironment)
		request.Args = []string{"run", buildScriptName, turboFilterFlagPrefix + item.Name, turboConcurrencyFlagPrefix + "1",
			turboCacheDisabledFlag, turboLooseEnvironmentFlag, turboStreamInterfaceFlag, turboStreamLogOrderFlag, turboUpdateNotifierFlag}
	default:
		request.Args = []string{"run", buildScriptName, "--scope", item.Name, "--concurrency=1", "--stream"}
	}
	return request
}

// collectManualArtifacts brings each executor's returned files into the
// coordinator's checkout, where the same verification as every other mode
// reads them. A file that already exists there is refused rather than
// replaced, so a stale tree can never stand in for this run's output.
func collectManualArtifacts(data fixture) error {
	for index, node := range data.Nodes {
		item := data.Tasks[index]
		from := filepath.Join(node.Root, artifactsDirectory, item.Name)
		to := filepath.Join(data.Root, artifactsDirectory, item.Name)
		if _, err := os.Stat(from); err != nil {
			return fmt.Errorf(manualArtifactsMissingErrorFormat, node.Name, item.Name, err)
		}
		if err := os.MkdirAll(to, directoryMode); err != nil {
			return err
		}
		for _, name := range workloadOutputs(item.Workload, item.Profile) {
			if _, err := copyArtifact(filepath.Join(from, name), filepath.Join(to, name)); err != nil {
				return err
			}
		}
		if err := copyManifest(filepath.Join(from, manifestFileName), filepath.Join(to, manifestFileName)); err != nil {
			return err
		}
	}
	return nil
}

func copyManifest(source, destination string) error {
	content, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return err
	}
	_, writeError := file.Write(content)
	return errors.Join(writeError, file.Close())
}
