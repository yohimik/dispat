package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

// Every repetition rebuilds the fixture at the same path with the same
// commit dates, so every run of a cell starts from byte-identical commits and
// configuration, and a plan digest that differs between modes is the modes'.
const (
	modesPackagePrefix            = "p"
	modesPackageNameWidth         = 2
	modesPackageVersion           = "1.0.0"
	modesProviderRange            = "^1.0.0"
	modesFixtureName              = "dispat-mode-experiment"
	modesCoordinatorName          = "modes-coordinator"
	modesNodeNamePrefix           = "modes-node-"
	modesSpaceName                = "libs"
	modesSpacePath                = "packages"
	modesCommitDate               = "2026-01-01T00:00:00Z"
	modesCommitAuthor             = "Mode experiment"
	modesCommitEmail              = "experiments@dispat.dev"
	modesScaffoldMessage          = "chore: prepare the mode experiment"
	modesChangeMessageFormat      = "feat(%s): change every package"
	modesChangeFileName           = "main.txt"
	modesHoldCommandFormat        = "llvmexperiment hold %s"
	modesPrepareScriptName        = "prepare"
	modesConfigurationFileName    = "dispat.json"
	modesPublishedDirectory       = "published"
	modesRecordsFileName          = "records.jsonl"
	modesTaskTimeoutSeconds       = 600
	modesPreflightTimeoutSeconds  = 120
	modesWorkerIdleTimeoutSeconds = 3600
	modesReleaseBudgetFactor      = 2
	modesExecutionKey             = "execution"
	modesPlacementKey             = "runOnly"
	modesBudgetKey                = "concurrency"
	modesPackagesKey              = "packages"
	turboConfigurationFileName    = "turbo.json"
	// turboPackageTaskFormat is a root turbo.json key for one package's task,
	// and turboRootOutputFormat its output below the repository root: the
	// held build writes to artifacts/<package>/ at the root, outside the
	// package, which Turborepo caches only through $TURBO_ROOT$.
	turboPackageTaskFormat = "%s#%s"
	turboRootOutputFormat  = "$TURBO_ROOT$/" + artifactsDirectory + "/%s/**"
	nodeModulesName        = "node_modules"
	// homeDirectoryFormat is each machine's own home in a remote-cache row:
	// Nx keeps its local cache under the home, so the checkouts of one host
	// would otherwise share one cache no two machines share.
	homeDirectoryFormat = "%s-home"
	// Turborepo refuses a workspace whose manifest names no package manager.
	// It reads the name to choose how it runs scripts and does not compare the
	// version with the npm it finds; this is the npm of the experiments image.
	turboPackageManager = "npm@10.9.9"
	// The other package managers Turborepo can run a script with, at the
	// versions the experiments image installs beside it.
	turboBunPackageManager  = "bun@1.5.0"
	turboPnpmPackageManager = "pnpm@12.30.1"
	// pnpm reads its workspace from its own file, not the manifest.
	pnpmWorkspaceFileName = "pnpm-workspace.yaml"
	pnpmWorkspaceContent  = "packages:\n  - " + modesSpacePath + "/*\n"
	// modesPackageScriptCommand is the command line every comparison tool
	// starts a task with by default, and dispat's package-script rows too.
	modesPackageScriptCommand = "npm run " + buildScriptName
	nxCommandsExecutor        = "nx:run-commands"
	nxProjectRootToken        = "{projectRoot}"
)

// turboPackageManagers is the packageManager field each Turborepo runner
// writes: Turborepo reads it to choose the command it runs a script with.
var turboPackageManagers = map[string]string{npmRunner: turboPackageManager, bunRunner: turboBunPackageManager, pnpmRunner: turboPnpmPackageManager}

type modesFixture struct {
	Root        string
	Coordinator string
	Origin      string
	OriginURL   string
	Records     string
	Published   string
	Packages    []string
	Nodes       []nodeFixture
}

func modesPackageName(index int) string {
	return fmt.Sprintf("%s%0*d", modesPackagePrefix, modesPackageNameWidth, index+1)
}

// providersOf is what a package depends on: the package before it in a
// chain or in its chain of the chains cell, every package of the level before
// it in a ladder, or nothing.
func providersOf(cell modesCell, index int) []string {
	switch {
	case cell.Shape == chainShape && index > 0:
		return []string{modesPackageName(index - 1)}
	case cell.Shape == chainsShape:
		for _, unit := range chainUnitsOf(cell) {
			for position, member := range unit {
				if member == index && position > 0 {
					return []string{modesPackageName(unit[position-1])}
				}
			}
		}
		return nil
	case cell.Shape == ladderShape && index >= ladderWidthCount:
		first := (index/ladderWidthCount - 1) * ladderWidthCount
		providers := []string{}
		for offset := range ladderWidthCount {
			providers = append(providers, modesPackageName(first+offset))
		}
		return providers
	}
	return nil
}

func newModesFixture(root string, cell modesCell) modesFixture {
	fixture := modesFixture{Root: root, Coordinator: filepath.Join(root, "coordinator"), Origin: filepath.Join(root, "origin.git"),
		Records: filepath.Join(root, modesRecordsFileName), Published: filepath.Join(root, modesPublishedDirectory)}
	fixture.OriginURL = "file://" + fixture.Origin
	for index := range cell.TaskCount {
		fixture.Packages = append(fixture.Packages, modesPackageName(index))
	}
	for index := range cell.ExecutorCount {
		name := modesNodeNamePrefix + strconv.Itoa(index+1)
		fixture.Nodes = append(fixture.Nodes, nodeFixture{Name: name, Root: filepath.Join(root, name), State: filepath.Join(root, name+"-state")})
	}
	return fixture
}

// modesFixtureRequest names the fixture one repetition runs: the cell, the
// tool and its mode, where the comparison tools are installed and where the
// fixture's Git output goes.
type modesFixtureRequest struct {
	Root     string
	Cell     modesCell
	Tool     string
	Mode     string
	Runner   string
	Delivery string
	Tools    string
	Output   io.Writer
}

// isRemoteCacheRow reports whether a fixture's row delivers its source and
// outputs through the tool's remote cache.
func isRemoteCacheRow(request modesFixtureRequest) bool {
	return request.Delivery == remoteCacheDelivery
}

// prepareModesFixture removes whatever the previous repetition left at root
// and writes the cell's repository, origin and executor checkouts again.
func prepareModesFixture(ctx context.Context, request modesFixtureRequest) (modesFixture, error) {
	cell, tool := request.Cell, request.Tool
	fixture := newModesFixture(request.Root, cell)
	if err := os.RemoveAll(request.Root); err != nil {
		return fixture, err
	}
	if err := os.MkdirAll(fixture.Coordinator, directoryMode); err != nil {
		return fixture, err
	}
	if err := writeModesPackages(fixture, request); err != nil {
		return fixture, err
	}
	if err := writeModesConfiguration(fixture, request); err != nil {
		return fixture, err
	}
	if err := commitModesFixture(ctx, fixture, cell, request.Output); err != nil {
		return fixture, err
	}
	if tool == dispatTool {
		return fixture, writeModesNodeConfigurations(fixture)
	}
	if isRemoteCacheRow(request) {
		return fixture, prepareRemoteCacheMachines(fixture, request.Tools)
	}
	for _, node := range fixture.Nodes {
		if err := runCommand(ctx, command{Dir: request.Root, Name: "git", Args: []string{"clone", "-q", fixture.OriginURL, node.Root}, Output: request.Output}); err != nil {
			return fixture, err
		}
		if err := os.Symlink(request.Tools, filepath.Join(node.Root, nodeModulesName)); err != nil {
			return fixture, err
		}
	}
	return fixture, nil
}

// prepareRemoteCacheMachines gives the first checkout the tools, as a
// machine that has run its install, and every machine a home of its own. The
// executors' folders stay absent: each clones the source inside the window.
func prepareRemoteCacheMachines(fixture modesFixture, tools string) error {
	if err := os.Symlink(tools, filepath.Join(fixture.Coordinator, nodeModulesName)); err != nil {
		return err
	}
	for _, home := range machineHomes(fixture) {
		if err := os.MkdirAll(home, directoryMode); err != nil {
			return err
		}
	}
	return nil
}

// machineHomes is the home of each machine of a remote-cache row, the first
// checkout's under its role and each executor's under its name.
func machineHomes(fixture modesFixture) map[string]string {
	homes := map[string]string{coordinatorRole: filepath.Join(fixture.Root, fmt.Sprintf(homeDirectoryFormat, coordinatorRole))}
	for _, node := range fixture.Nodes {
		homes[node.Name] = filepath.Join(fixture.Root, fmt.Sprintf(homeDirectoryFormat, node.Name))
	}
	return homes
}

type modesPackageManifest struct {
	Name         string                `json:"name"`
	Version      string                `json:"version"`
	Private      bool                  `json:"private"`
	Workspaces   []string              `json:"workspaces,omitempty"`
	Scripts      map[string]string     `json:"scripts,omitempty"`
	Dependencies map[string]string     `json:"dependencies,omitempty"`
	NX           *modesProjectSettings `json:"nx,omitempty"`
	// BuildHoldMilliseconds is this package's own build duration, read by
	// the held task, where the cell gives packages different durations.
	BuildHoldMilliseconds *int `json:"experimentBuildHoldMilliseconds,omitempty"`
	// PackageManager is written for Turborepo alone, so the other tools'
	// fixtures stay byte for byte what they were.
	PackageManager string `json:"packageManager,omitempty"`
}

type modesProjectSettings struct {
	Targets map[string]modesTargetSettings `json:"targets"`
}

type modesTargetSettings struct {
	Executor  string            `json:"executor,omitempty"`
	Options   map[string]string `json:"options,omitempty"`
	Cache     bool              `json:"cache"`
	DependsOn []string          `json:"dependsOn,omitempty"`
	Outputs   []string          `json:"outputs,omitempty"`
}

// turboConfiguration is the turbo.json of a Turborepo fixture: the one build
// task, never cached, with the same dependencies as the Nx target.
type turboConfiguration struct {
	Tasks map[string]turboTaskSettings `json:"tasks"`
}

type turboTaskSettings struct {
	Cache     bool     `json:"cache"`
	DependsOn []string `json:"dependsOn,omitempty"`
	Outputs   []string `json:"outputs,omitempty"`
}

// buildDependencies is what a comparison tool's build target waits for: the
// providers' builds in a dependent shape. In waves the harness orders the
// levels itself, so the target names no dependency the tool would otherwise
// build again on the executor that runs the consumer.
func buildDependencies(cell modesCell, mode string) []string {
	if !isDependentShape(cell) || mode == wavesMode {
		return nil
	}
	return []string{"^" + buildScriptName}
}

// modesTarget is the build target Nx and Lerna read: cached only in a
// remote-cache row, whose outputs reach the first checkout through the cache.
func modesTarget(request modesFixtureRequest) modesTargetSettings {
	return modesTargetSettings{Outputs: []string{"{workspaceRoot}/" + artifactsDirectory + "/{projectName}"},
		DependsOn: buildDependencies(request.Cell, request.Mode), Cache: isRemoteCacheRow(request)}
}

// isNxConfigured reports whether a tool reads the Nx project settings: Nx,
// and Lerna, which runs its tasks through Nx.
func isNxConfigured(tool string) bool {
	return tool == nxTool || tool == lernaTool
}

// isPackageScriptRun reports whether a fixture's tasks start through a
// package script, which every runner but direct does.
func isPackageScriptRun(request modesFixtureRequest) bool {
	return runnerOf(request) != directRunner
}

// runnerOf is the request's runner, the tool's default when none is named.
func runnerOf(request modesFixtureRequest) string {
	if request.Runner == "" {
		return defaultRunnerOf(request.Tool)
	}
	return request.Runner
}

// projectTarget is the build target one package's manifest declares to Nx:
// the shared one, and for the direct runner Nx's run-commands executor with
// the hold command run in the package's folder, the folder a package script
// runs in.
func projectTarget(request modesFixtureRequest) modesTargetSettings {
	target := modesTarget(request)
	if !isPackageScriptRun(request) {
		target.Executor = nxCommandsExecutor
		target.Options = map[string]string{"command": fmt.Sprintf(modesHoldCommandFormat, holdBuildKind), "cwd": nxProjectRootToken}
	}
	return target
}

func writeModesPackages(fixture modesFixture, request modesFixtureRequest) error {
	cell, tool := request.Cell, request.Tool
	for index, name := range fixture.Packages {
		directory := filepath.Join(fixture.Coordinator, modesSpacePath, name)
		if err := os.MkdirAll(directory, directoryMode); err != nil {
			return err
		}
		manifest := modesPackageManifest{Name: name, Version: modesPackageVersion, Private: true}
		for _, provider := range providersOf(cell, index) {
			if manifest.Dependencies == nil {
				manifest.Dependencies = map[string]string{}
			}
			manifest.Dependencies[provider] = modesProviderRange
		}
		if len(cell.BuildHoldsMilliseconds) > 0 {
			hold := buildHoldOf(cell, index)
			manifest.BuildHoldMilliseconds = &hold
		}
		// Lerna runs only a package that has the script, and then runs the
		// target Nx resolves for it, so a direct Nx or Lerna fixture keeps the
		// script beside the run-commands target that replaces it.
		if tool != dispatTool || isPackageScriptRun(request) {
			manifest.Scripts = map[string]string{buildScriptName: fmt.Sprintf(modesHoldCommandFormat, holdBuildKind)}
		}
		if isNxConfigured(tool) {
			manifest.NX = &modesProjectSettings{Targets: map[string]modesTargetSettings{buildScriptName: projectTarget(request)}}
		}
		if err := writeJSON(filepath.Join(directory, holdManifestFileName), manifest); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(directory, modesChangeFileName), []byte(name+"\n"), fileMode); err != nil {
			return err
		}
	}
	return nil
}

func writeModesConfiguration(fixture modesFixture, request modesFixtureRequest) error {
	cell := request.Cell
	if err := os.WriteFile(filepath.Join(fixture.Coordinator, ".gitignore"), []byte("node_modules/\n.nx/\nartifacts/\n"), fileMode); err != nil {
		return err
	}
	if request.Tool != dispatTool {
		return writeComparisonConfiguration(fixture, request)
	}
	configuration := modesSweepConfiguration(fixture, cell)
	if cell.IsRelease {
		configuration = modesReleaseConfiguration(fixture, cell)
	}
	if request.Mode == localMode {
		configuration = localModesConfiguration(configuration, cell)
	}
	if isPackageScriptRun(request) {
		if err := writeWorkspaceManifest(fixture, ""); err != nil {
			return err
		}
		configuration = packageScriptConfiguration(configuration)
	}
	return writeJSON(filepath.Join(fixture.Coordinator, modesConfigurationFileName), configuration)
}

// packageScriptConfiguration starts every build through the package's own
// script, `npm run build`, the command line the comparison tools start each
// task with, in place of the hold command itself.
func packageScriptConfiguration(configuration map[string]any) map[string]any {
	packages, _ := configuration[modesPackagesKey].(map[string]any)
	for _, entry := range packages {
		if settings, isMap := entry.(map[string]any); isMap {
			settings["scripts"] = map[string]string{buildScriptName: modesPackageScriptCommand}
		}
	}
	return configuration
}

// writeWorkspaceManifest writes the workspace's root manifest, naming the
// package manager where Turborepo needs it. dispat's package-script fixture
// writes the same manifest as Nx's and Lerna's, so npm finds the same
// workspace above each package for every tool.
func writeWorkspaceManifest(fixture modesFixture, packageManager string) error {
	return writeJSON(filepath.Join(fixture.Coordinator, holdManifestFileName), modesPackageManifest{
		Name: modesFixtureName, Version: modesPackageVersion, Private: true, Workspaces: []string{modesSpacePath + "/*"},
		PackageManager: packageManager,
	})
}

// localModesConfiguration is the same fixture on one machine: no execution
// object, no placement, and the executors' slots as the root budget, so the
// local run has the capacity the distributed one has and nothing else differs.
func localModesConfiguration(configuration map[string]any, cell modesCell) map[string]any {
	delete(configuration, modesExecutionKey)
	delete(configuration, modesPlacementKey)
	configuration[modesBudgetKey] = countLocalSlots(cell)
	if cell.IsRelease {
		configuration[modesBudgetKey] = []int{countLocalSlots(cell)}
	}
	packages, _ := configuration[modesPackagesKey].(map[string]any)
	for _, entry := range packages {
		if settings, isMap := entry.(map[string]any); isMap {
			delete(settings, modesPlacementKey)
		}
	}
	return configuration
}

func modesExecutionSettings(fixture modesFixture) map[string]any {
	choreographers := []map[string]string{}
	for _, node := range fixture.Nodes {
		choreographers = append(choreographers, map[string]string{"name": node.Name, "endpoint": fixture.Origin})
	}
	return map[string]any{"name": modesCoordinatorName, "concurrency": 1, "secretEnv": secretEnvironmentName,
		"timeouts":       map[string]int{"preflight": modesPreflightTimeoutSeconds, "task": modesTaskTimeoutSeconds},
		"choreographers": choreographers}
}

// modesSweepConfiguration mirrors the LLVM fixture: builds only on the
// choreographers, one slot on the orchestrator, the root budget the cell names.
func modesSweepConfiguration(fixture modesFixture, cell modesCell) map[string]any {
	packages := map[string]any{}
	for index, name := range fixture.Packages {
		entry := map[string]any{"path": modesSpacePath + "/" + name,
			"scripts": map[string]string{buildScriptName: fmt.Sprintf(modesHoldCommandFormat, holdBuildKind)}}
		if providers := providersOf(cell, index); len(providers) > 0 {
			entry["dependencies"] = providers
		}
		packages[name] = entry
	}
	return map[string]any{"concurrency": cell.Budget, "versioning": versioningNone, "logFormat": "json", "updateCheck": false,
		"runOnly": []string{choreographerPlacement, orchestratorPlacement}, "packages": packages,
		"runOutputs": map[string][]string{buildScriptName: {artifactsDirectory}}, "execution": modesExecutionSettings(fixture)}
}

// modesReleaseConfiguration is a chain release whose consumer builds wait for
// their provider's publication, with a first-only sign step on every package
// and a publish that writes a file.
func modesReleaseConfiguration(fixture modesFixture, cell modesCell) map[string]any {
	packages := map[string]any{}
	for index, name := range fixture.Packages {
		entry := map[string]any{"runOnly": []string{choreographerPlacement, orchestratorPlacement}}
		if providers := providersOf(cell, index); len(providers) > 0 {
			entry["dependencies"] = providers
		}
		packages[name] = entry
	}
	flow := map[string][]string{holdBuildKind: {buildScriptName}, holdPublishKind: {holdPublishKind}}
	scripts := map[string]string{buildScriptName: fmt.Sprintf(modesHoldCommandFormat, holdBuildKind),
		holdPublishKind: fmt.Sprintf(modesHoldCommandFormat, holdPublishKind)}
	if cell.HasFirstOnlyStep {
		flow[holdSignKind] = []string{modesPrepareScriptName}
		scripts[modesPrepareScriptName] = fmt.Sprintf(modesHoldCommandFormat, holdSignKind)
	}
	return map[string]any{"concurrency": []int{cell.Budget * modesReleaseBudgetFactor}, "logFormat": "json", "updateCheck": false,
		"github": map[string]bool{"enabled": false}, "scripts": scripts,
		"spaces":   map[string]any{modesSpaceName: map[string]any{"path": modesSpacePath, "flow": flow, "isBuildWaitingPublish": cell.IsPublishGated}},
		"packages": packages, "execution": modesExecutionSettings(fixture)}
}

func writeComparisonConfiguration(fixture modesFixture, request modesFixtureRequest) error {
	if request.Tool == turboTool {
		return writeTurboConfiguration(fixture, request)
	}
	if err := writeWorkspaceManifest(fixture, ""); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(fixture.Coordinator, "nx.json"), map[string]any{"parallel": 1,
		"targetDefaults": map[string]modesTargetSettings{buildScriptName: modesTarget(request)}}); err != nil {
		return err
	}
	return writeJSON(filepath.Join(fixture.Coordinator, "lerna.json"), map[string]any{"version": "independent", "useNx": true})
}

// writeTurboConfiguration writes what Turborepo needs and nothing of the
// other tools: the workspace manifest naming the package manager of the
// runner, pnpm's workspace file for pnpm, and a turbo.json whose build task
// is never cached, or in a remote-cache row is cached with each package's
// output. No lockfile is written: Turborepo warns that it has none and uses
// it only to hash dependencies, which no machine of a row has either.
func writeTurboConfiguration(fixture modesFixture, request modesFixtureRequest) error {
	runner := runnerOf(request)
	if err := writeWorkspaceManifest(fixture, turboPackageManagers[runner]); err != nil {
		return err
	}
	if runner == pnpmRunner {
		if err := os.WriteFile(filepath.Join(fixture.Coordinator, pnpmWorkspaceFileName), []byte(pnpmWorkspaceContent), fileMode); err != nil {
			return err
		}
	}
	return writeJSON(filepath.Join(fixture.Coordinator, turboConfigurationFileName), turboConfigurationOf(fixture, request))
}

// turboConfigurationOf is the one build task, and in a remote-cache row a
// task per package naming the output the held build writes at the root.
func turboConfigurationOf(fixture modesFixture, request modesFixtureRequest) turboConfiguration {
	dependencies := buildDependencies(request.Cell, request.Mode)
	isCached := isRemoteCacheRow(request)
	configuration := turboConfiguration{Tasks: map[string]turboTaskSettings{buildScriptName: {DependsOn: dependencies, Cache: isCached}}}
	if !isCached {
		return configuration
	}
	for _, name := range fixture.Packages {
		configuration.Tasks[fmt.Sprintf(turboPackageTaskFormat, name, buildScriptName)] = turboTaskSettings{Cache: true,
			DependsOn: dependencies, Outputs: []string{fmt.Sprintf(turboRootOutputFormat, name)}}
	}
	return configuration
}

func writeModesNodeConfigurations(fixture modesFixture) error {
	for _, node := range fixture.Nodes {
		if err := os.MkdirAll(node.Root, directoryMode); err != nil {
			return err
		}
		configuration := map[string]any{"concurrency": 1, "logFormat": "json", "updateCheck": false,
			"execution": map[string]any{"name": node.Name, "endpoint": fixture.Origin, "concurrency": slotsPerExecutorCount, "secretEnv": secretEnvironmentName}}
		if err := writeJSON(filepath.Join(node.Root, modesConfigurationFileName), configuration); err != nil {
			return err
		}
	}
	return nil
}

// commitModesFixture commits the scaffold and, for a release, the change
// every package releases, both at a fixed date, and pushes them to a bare
// origin that the coordinator tracks.
func commitModesFixture(ctx context.Context, fixture modesFixture, cell modesCell, output io.Writer) error {
	environment := []string{"GIT_AUTHOR_DATE=" + modesCommitDate, "GIT_COMMITTER_DATE=" + modesCommitDate,
		"GIT_AUTHOR_NAME=" + modesCommitAuthor, "GIT_COMMITTER_NAME=" + modesCommitAuthor,
		"GIT_AUTHOR_EMAIL=" + modesCommitEmail, "GIT_COMMITTER_EMAIL=" + modesCommitEmail}
	steps := [][]string{{"init", "-q", "--initial-branch=main"}, {"add", "."}, {"commit", "-qm", modesScaffoldMessage}}
	for _, args := range steps {
		if err := runCommand(ctx, command{Dir: fixture.Coordinator, Name: "git", Args: args, Env: environment, Output: output}); err != nil {
			return err
		}
	}
	if cell.IsRelease {
		for _, name := range fixture.Packages {
			path := filepath.Join(fixture.Coordinator, modesSpacePath, name, modesChangeFileName)
			if err := os.WriteFile(path, []byte(name+"\nchanged\n"), fileMode); err != nil {
				return err
			}
		}
		scopes := ""
		for index, name := range fixture.Packages {
			if index > 0 {
				scopes += ","
			}
			scopes += name
		}
		for _, args := range [][]string{{"add", "."}, {"commit", "-qm", fmt.Sprintf(modesChangeMessageFormat, scopes)}} {
			if err := runCommand(ctx, command{Dir: fixture.Coordinator, Name: "git", Args: args, Env: environment, Output: output}); err != nil {
				return err
			}
		}
	}
	for _, args := range [][]string{{"init", "-q", "--bare", "--initial-branch=main", fixture.Origin}, {"remote", "add", "origin", fixture.OriginURL}, {"push", "-q", "-u", "origin", "main"}} {
		if err := runCommand(ctx, command{Dir: fixture.Coordinator, Name: "git", Args: args, Env: environment, Output: output}); err != nil {
			return err
		}
	}
	return nil
}

// decodeHoldRecords reads the record file back, one task per line.
func decodeHoldRecords(content []byte) ([]holdRecord, error) {
	var records []holdRecord
	for _, line := range splitLines(content) {
		var record holdRecord
		if err := json.Unmarshal(line, &record); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}
