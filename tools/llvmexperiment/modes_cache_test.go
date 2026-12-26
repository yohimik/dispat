package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	cacheTestToken     = "token"
	cacheTestTurboHash = "6469d7bc54e619de"
	cacheTestNxHash    = "9287317186221169317"
	cacheTestArtifact  = "artifact bytes"
)

func cacheRequest(t *testing.T, method, url, token, body string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(content)
}

// TestRemoteCacheServesWhatTurborepoAndNxSend: the requests the pinned
// clients send are answered as their specifications say. Turborepo reads its
// status, misses, uploads with 202 and reads the artifact back; Nx misses,
// uploads with 200, is told 409 when it uploads the hash again and reads the
// artifact back. A request without the token, an unsafe hash and an unknown
// route are refused, every request is recorded, and close ends the server.
func TestRemoteCacheServesWhatTurborepoAndNxSend(t *testing.T) {
	directory := t.TempDir()
	cache, err := startRemoteCache(directory, cacheTestToken)
	if err != nil {
		t.Fatal(err)
	}
	turbo, nx := cache.URL()+turboArtifactsPath+"/", cache.URL()+nxArtifactsPath+"/"
	for _, expected := range []struct {
		method, url, token, body string
		status                   int
		content                  string
	}{
		{http.MethodGet, cache.URL() + turboStatusPath + "?slug=" + modesFixtureName, cacheTestToken, "", http.StatusOK, remoteCacheStatusBody},
		{http.MethodGet, turbo + cacheTestTurboHash + "?slug=" + modesFixtureName, cacheTestToken, "", http.StatusNotFound, ""},
		{http.MethodPut, turbo + cacheTestTurboHash, cacheTestToken, cacheTestArtifact, http.StatusAccepted, remoteCacheUploadBody},
		{http.MethodHead, turbo + cacheTestTurboHash, cacheTestToken, "", http.StatusOK, ""},
		{http.MethodGet, turbo + cacheTestTurboHash, cacheTestToken, "", http.StatusOK, cacheTestArtifact},
		{http.MethodPost, cache.URL() + turboEventsPath, cacheTestToken, `[{"event":"HIT"}]`, http.StatusOK, ""},
		{http.MethodGet, nx + cacheTestNxHash, cacheTestToken, "", http.StatusNotFound, ""},
		{http.MethodPut, nx + cacheTestNxHash, cacheTestToken, cacheTestArtifact, http.StatusOK, remoteCacheUploadBody},
		{http.MethodPut, nx + cacheTestNxHash, cacheTestToken, "other", http.StatusConflict, ""},
		{http.MethodGet, nx + cacheTestNxHash, cacheTestToken, "", http.StatusOK, cacheTestArtifact},
		{http.MethodGet, turbo + cacheTestTurboHash, "", "", http.StatusUnauthorized, remoteCacheTokenMissingText},
		{http.MethodGet, turbo + cacheTestTurboHash, "wrong", "", http.StatusUnauthorized, remoteCacheTokenMissingText},
		{http.MethodGet, turbo + "..%2Fescape", cacheTestToken, "", http.StatusBadRequest, ""},
		{http.MethodGet, cache.URL() + "/v2/user", cacheTestToken, "", http.StatusNotFound, ""},
	} {
		status, content := cacheRequest(t, expected.method, expected.url, expected.token, expected.body)
		if status != expected.status || expected.content != "" && content != expected.content {
			t.Errorf("%s %s answered %d %q, want %d %q", expected.method, expected.url, status, content, expected.status, expected.content)
		}
	}
	stored, err := os.ReadFile(filepath.Join(directory, cacheTestNxHash))
	if err != nil || string(stored) != cacheTestArtifact {
		t.Errorf("the Nx artifact was replaced or lost: %q %v", stored, err)
	}
	if err := cache.close(); err != nil {
		t.Fatalf("closing the cache failed: %v", err)
	}
	requests := cache.recorded()
	if len(requests) != 14 || requests[2].Method != http.MethodPut || requests[2].Bytes != int64(len(cacheTestArtifact)) || requests[2].End < requests[2].Start {
		t.Errorf("the cache recorded %+v", requests)
	}
	if _, err := http.Get(cache.URL() + turboStatusPath); err == nil {
		t.Error("the cache still answers after close")
	}
}

// TestRemoteCacheKeepsNoTruncatedUpload: an upload whose body ends before
// its declared length leaves no artifact a later read could return, and no
// temporary file.
func TestRemoteCacheKeepsNoTruncatedUpload(t *testing.T) {
	directory := t.TempDir()
	cache, err := startRemoteCache(directory, cacheTestToken)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.close()
	connection, err := net.Dial("tcp", strings.TrimPrefix(cache.URL(), "http://"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(connection, "PUT %s/%s HTTP/1.1\r\nHost: cache\r\nAuthorization: Bearer %s\r\nContent-Length: 100\r\n\r\npartial",
		turboArtifactsPath, cacheTestTurboHash, cacheTestToken)
	connection.(*net.TCPConn).CloseWrite()
	bufio.NewReader(connection).ReadString('\n')
	connection.Close()
	if status, _ := cacheRequest(t, http.MethodGet, cache.URL()+turboArtifactsPath+"/"+cacheTestTurboHash, cacheTestToken, ""); status != http.StatusNotFound {
		t.Errorf("a truncated upload is readable: %d", status)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 0 {
		t.Errorf("a truncated upload left %v: %v", entries, err)
	}
}

// TestReadingCRunsEachToolsFastestSplitThroughItsRemoteCache: the campaign
// adds, per shared cell, the remote-cache row of the split reading B found
// fastest, through Turborepo's bun and Nx's direct start; Lerna and dispat
// get none, a requested runner keeps the harness's rows alone, and a
// requested remote cache runs every distributed mode with the tool's
// campaign runner, or Lerna's default, never local. The row's evidence names
// its delivery.
func TestReadingCRunsEachToolsFastestSplitThroughItsRemoteCache(t *testing.T) {
	for _, name := range []string{wideCellName, chainCellName, skewCellName, longCellName, ladderCellName, chainsCellName} {
		cell, _ := describeModesCell(name)
		for tool, runners := range map[string][]string{turboTool: {bunRunner}, nxTool: {directRunner}, lernaTool: nil, dispatTool: nil} {
			modes, _ := modesFor(cell, tool, "")
			delivered := []modesRow{}
			for _, row := range modesRowsFor(modesRowsSelection{Cell: cell, Tool: tool, Modes: modes}) {
				if row.Delivery == remoteCacheDelivery {
					delivered = append(delivered, row)
				}
			}
			want := []modesRow{}
			for _, runner := range runners {
				want = append(want, modesRow{Mode: deliveredModes[name], Runner: runner, Delivery: remoteCacheDelivery})
			}
			if !slices.Equal(delivered, want) || len(runners) > 0 && !slices.Contains(modes, deliveredModes[name]) {
				t.Errorf("%s %s: remote-cache rows %v, want %v", name, tool, delivered, want)
			}
		}
	}
	skew, _ := describeModesCell(skewCellName)
	modes := comparisonModesOf(skew)
	if rows := modesRowsFor(modesRowsSelection{Cell: skew, Tool: turboTool, Modes: modes, Runner: npmRunner}); slices.ContainsFunc(rows, isRemoteCacheRowOf) {
		t.Errorf("a requested runner ran remote-cache rows: %v", rows)
	}
	if rows := modesRowsFor(modesRowsSelection{Cell: skew, Tool: turboTool, Modes: modes, Delivery: harnessDelivery}); slices.ContainsFunc(rows, isRemoteCacheRowOf) {
		t.Errorf("the harness's delivery ran remote-cache rows: %v", rows)
	}
	byHand := modesRowsFor(modesRowsSelection{Cell: skew, Tool: lernaTool, Modes: modes, Delivery: remoteCacheDelivery})
	want := []modesRow{{manualSplitMode, npmRunner, remoteCacheDelivery}, {roundRobinMode, npmRunner, remoteCacheDelivery}, {bestSplitMode, npmRunner, remoteCacheDelivery}}
	if !slices.Equal(byHand, want) {
		t.Errorf("lerna by hand ran %v, want %v", byHand, want)
	}
	npm := modesRowsFor(modesRowsSelection{Cell: skew, Tool: turboTool, Modes: []string{bestSplitMode}, Runner: npmRunner, Delivery: remoteCacheDelivery})
	if !slices.Equal(npm, []modesRow{{bestSplitMode, npmRunner, remoteCacheDelivery}}) {
		t.Errorf("turbo npm by hand ran %v", npm)
	}
	if name := rowName(turboTool, modesRow{bestSplitMode, bunRunner, remoteCacheDelivery}); name != "best-split-bun-remote-cache" {
		t.Errorf("a remote-cache row keeps its evidence as %s", name)
	}
	if name := rowName(lernaTool, modesRow{bestSplitMode, npmRunner, remoteCacheDelivery}); name != "best-split-remote-cache" {
		t.Errorf("a default runner's remote-cache row keeps its evidence as %s", name)
	}
	settings, err := parseModesOptions([]string{"--cell", skewCellName, "--tool", nxTool, "--mode", bestSplitMode, "--delivery", remoteCacheDelivery})
	if err != nil || settings.Mode != bestSplitMode || settings.Delivery != remoteCacheDelivery {
		t.Fatalf("a remote-cache split was refused: %+v %v", settings, err)
	}
}

func isRemoteCacheRowOf(row modesRow) bool {
	return row.Delivery == remoteCacheDelivery
}

// TestRemoteCacheFixtureCachesEveryPackagesOutput: a remote-cache row's
// fixture caches the build with each package's root output in turbo.json and
// in the Nx target, gives the first checkout its tools and every machine its
// own home, and clones no executor: each clones inside the window. The
// harness's rows stay uncached.
func TestRemoteCacheFixtureCachesEveryPackagesOutput(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	chain, _ := describeModesCell(chainCellName)
	prepare := func(tool, delivery, runner string) modesFixture {
		fixture, err := prepareModesFixture(context.Background(), modesFixtureRequest{Root: filepath.Join(t.TempDir(), modesRunDirectoryName),
			Cell: chain, Tool: tool, Mode: serialMode, Runner: runner, Delivery: delivery, Tools: t.TempDir(), Output: io.Discard})
		if err != nil {
			t.Fatal(err)
		}
		return fixture
	}
	turbo := prepare(turboTool, remoteCacheDelivery, bunRunner)
	var configuration turboConfiguration
	if err := readJSON(filepath.Join(turbo.Coordinator, turboConfigurationFileName), &configuration); err != nil {
		t.Fatal(err)
	}
	if len(configuration.Tasks) != len(turbo.Packages)+1 || !configuration.Tasks[buildScriptName].Cache {
		t.Errorf("the cached turbo.json holds %+v", configuration.Tasks)
	}
	for _, name := range turbo.Packages {
		task := configuration.Tasks[name+"#"+buildScriptName]
		if !task.Cache || !slices.Equal(task.Outputs, []string{"$TURBO_ROOT$/artifacts/" + name + "/**"}) || !slices.Equal(task.DependsOn, []string{"^build"}) {
			t.Errorf("%s caches %+v", name, task)
		}
	}
	for _, fixture := range []modesFixture{turbo, prepare(nxTool, remoteCacheDelivery, directRunner)} {
		for _, node := range fixture.Nodes {
			if _, err := os.Lstat(node.Root); err == nil {
				t.Errorf("executor %s holds a checkout before the window", node.Name)
			}
		}
		if _, err := os.Lstat(filepath.Join(fixture.Coordinator, nodeModulesName)); err != nil {
			t.Errorf("the first checkout has no tools: %v", err)
		}
		status, err := exec.Command("git", "-C", fixture.Coordinator, "status", "--porcelain", "--untracked-files=no").Output()
		if err != nil || len(status) != 0 {
			t.Errorf("the first checkout is not the commit it restores into: %q %v", status, err)
		}
		for machine, home := range machineHomes(fixture) {
			if information, err := os.Stat(home); err != nil || !information.IsDir() {
				t.Errorf("machine %s has no home: %v", machine, err)
			}
		}
	}
	nx := prepare(nxTool, remoteCacheDelivery, directRunner)
	var manifest modesPackageManifest
	if err := readJSON(filepath.Join(nx.Coordinator, modesSpacePath, nx.Packages[1], holdManifestFileName), &manifest); err != nil {
		t.Fatal(err)
	}
	if target := manifest.NX.Targets[buildScriptName]; !target.Cache || target.Executor != nxCommandsExecutor || len(target.Outputs) != 1 {
		t.Errorf("the cached Nx target is %+v", target)
	}
	var nxConfiguration struct {
		TargetDefaults map[string]modesTargetSettings `json:"targetDefaults"`
	}
	if err := readJSON(filepath.Join(nx.Coordinator, "nx.json"), &nxConfiguration); err != nil || !nxConfiguration.TargetDefaults[buildScriptName].Cache {
		t.Errorf("nx.json leaves the build uncached: %+v %v", nxConfiguration, err)
	}
	harness := prepare(nxTool, harnessDelivery, directRunner)
	if err := readJSON(filepath.Join(harness.Coordinator, modesSpacePath, harness.Packages[1], holdManifestFileName), &manifest); err != nil || manifest.NX.Targets[buildScriptName].Cache {
		t.Errorf("the harness's Nx target is cached: %+v %v", manifest.NX.Targets, err)
	}
}

// TestRemoteCacheRowsRunWithTheCacheAtItsDefaults: a remote-cache executor
// runs its assignment without the flag and variable that turn the cache off,
// the first checkout runs every package with each tool's default concurrency,
// the tools are pointed at the cache by their documented variables, and each
// machine has its own home.
func TestRemoteCacheRowsRunWithTheCacheAtItsDefaults(t *testing.T) {
	node := nodeFixture{Name: modesNodeNamePrefix + "1", Root: "/work/run/" + modesNodeNamePrefix + "1"}
	assignment := comparisonAssignment{Node: node, Packages: []string{"p01", "p03"}, Slots: slotsPerExecutorCount}
	turbo := comparisonCommand(turboTool, assignment, remoteCacheDelivery)
	want := []string{"run", buildScriptName, "--concurrency=1", "--env-mode=loose", "--ui=stream", "--log-order=stream",
		"--no-update-notifier", "--filter=p01", "--filter=p03"}
	if !slices.Equal(turbo.Args, want) {
		t.Errorf("turbo runs %v, want %v", turbo.Args, want)
	}
	for _, tool := range []string{nxTool, lernaTool} {
		if command := comparisonCommand(tool, assignment, remoteCacheDelivery); slices.Contains(command.Args, nxSkipCacheFlag) {
			t.Errorf("%s skips the cache: %v", tool, command.Args)
		}
	}
	if command := comparisonCommand(nxTool, assignment, harnessDelivery); !slices.Contains(command.Args, nxSkipCacheFlag) {
		t.Errorf("the harness's Nx run reads the cache: %v", command.Args)
	}
	for tool, args := range map[string][]string{
		turboTool: {"run", buildScriptName, "--env-mode=loose", "--ui=stream", "--log-order=stream", "--no-update-notifier"},
		nxTool:    {"run-many", "-t", buildScriptName, "--parallel=3", "--output-style=stream"},
		lernaTool: {"run", buildScriptName, "--stream"},
	} {
		if command := restoreCommand(tool, "/work/run/coordinator"); command.Name != tool || command.Dir != "/work/run/coordinator" || !slices.Equal(command.Args, args) {
			t.Errorf("%s restores with %s %v in %s, want %v", tool, command.Name, command.Args, command.Dir, args)
		}
	}
	if environment := modesEnvironment(modesFixture{}, modesCell{}, "secret", remoteCacheDelivery); slices.Contains(environment, nxSkipCacheEnvironment) {
		t.Errorf("a remote-cache row skips the Nx cache: %v", environment)
	}
	if environment := modesEnvironment(modesFixture{}, modesCell{}, "secret", harnessDelivery); !slices.Contains(environment, nxSkipCacheEnvironment) {
		t.Errorf("a harness row reads the Nx cache: %v", environment)
	}
	cache := &remoteCacheServer{Token: "secret", listener: listenerAt(t)}
	defer cache.listener.Close()
	turboEnvironment := remoteCacheEnvironment(turboTool, cache)
	if !slices.Equal(turboEnvironment, []string{"TURBO_API=" + cache.URL(), "TURBO_TOKEN=secret", "TURBO_TEAM=" + modesFixtureName}) {
		t.Errorf("turbo reaches its cache through %v", turboEnvironment)
	}
	for _, tool := range []string{nxTool, lernaTool} {
		if environment := remoteCacheEnvironment(tool, cache); !slices.Equal(environment, []string{"NX_SELF_HOSTED_REMOTE_CACHE_SERVER=" + cache.URL(),
			"NX_SELF_HOSTED_REMOTE_CACHE_ACCESS_TOKEN=secret"}) {
			t.Errorf("%s reaches its cache through %v", tool, environment)
		}
	}
	cell, _ := describeModesCell(wideCellName)
	fixture := newModesFixture("/work/run", cell)
	first, second := machineEnvironment(fixture, node.Name), machineEnvironment(fixture, modesNodeNamePrefix+"2")
	if first[0] == second[0] || !strings.HasPrefix(first[0], "HOME=/work/run/") {
		t.Errorf("two machines share a home: %v %v", first, second)
	}
}

func listenerAt(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", remoteCacheListenAddress)
	if err != nil {
		t.Fatal(err)
	}
	return listener
}

// TestCoordinatorOutputsAreCheckedByContent: every row is held to each
// package's output in the coordinator's checkout with the content its build
// wrote; a missing or different output fails the repetition.
func TestCoordinatorOutputsAreCheckedByContent(t *testing.T) {
	cell, _ := describeModesCell(wideCellName)
	fixture := newModesFixture(t.TempDir(), cell)
	for _, name := range fixture.Packages {
		directory := filepath.Join(fixture.Coordinator, artifactsDirectory, name)
		if err := os.MkdirAll(directory, directoryMode); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, holdOutputFileName), []byte(heldOutputContent(name)), fileMode); err != nil {
			t.Fatal(err)
		}
	}
	if err := verifyCoordinatorOutputs(fixture); err != nil {
		t.Fatalf("every output in place failed: %v", err)
	}
	tampered := filepath.Join(fixture.Coordinator, artifactsDirectory, fixture.Packages[3], holdOutputFileName)
	if err := os.WriteFile(tampered, []byte("p01\n"), fileMode); err != nil {
		t.Fatal(err)
	}
	if err := verifyCoordinatorOutputs(fixture); err == nil || !strings.Contains(err.Error(), fixture.Packages[3]) {
		t.Fatalf("a wrong output passed: %v", err)
	}
	if err := os.Remove(tampered); err != nil {
		t.Fatal(err)
	}
	if err := verifyCoordinatorOutputs(fixture); err == nil {
		t.Fatal("a missing output passed")
	}
}
