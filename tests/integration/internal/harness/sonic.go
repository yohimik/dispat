// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// fakeSonicPackage is the loopback Sonic node the bonded scenarios drive the binary against.
	fakeSonicPackage = "services/dispat/internal/sonic/sonictest/fakesonic"
	// BondedRefusedLDFlag builds dispat as a release that ships bonded mode refused.
	BondedRefusedLDFlag = "-X github.com/yohimik/dispat/services/dispat/internal/mining.bondedModeOverride=refused"
	// BondedPacedLDFlag builds dispat whose bonded duty loops pause 200 ms, not 30 s, between passes.
	BondedPacedLDFlag = "-X github.com/yohimik/dispat/services/dispat/internal/mining.dutyPaceOverride=200ms"
	// PinnedGracedLDFlag adds to BondedPacedLDFlag a first node that waits 4 s, not minutes, past a miner's deadline
	// for its claim and after a payout for the deliveries.
	PinnedGracedLDFlag = BondedPacedLDFlag + " -X github.com/yohimik/dispat/services/dispat/internal/mining.graceOverride=4s"
	// SettlementFallbackLDFlag adds to BondedPacedLDFlag miners that wait 4 s, not 30 s, after the last reveal
	// before they settle a job its client has not, and 2 s more per rank.
	SettlementFallbackLDFlag = BondedPacedLDFlag + " -X github.com/yohimik/dispat/services/dispat/internal/mining.settlementFallbackOverride=" +
		SettlementFallback
	// SettlementFallback is the miners' fallback delay of a SettlementFallbackLDFlag build.
	SettlementFallback   = "4s"
	fakeSonicChainIDFlag = "-chain-id"
	fakeSonicStartLimit  = 30 * time.Second
	fakeSonicCallLimit   = 10 * time.Second
)

var fakeSonicBuild struct {
	once      sync.Once
	path, err string
}

var variants struct {
	sync.Mutex
	byFlag map[string]string
}

// goTool is the go command of the toolchain running the tests: the fake chain and the variant builds need a
// standard Go build whatever compiler builds dispat.
func goTool() string { return filepath.Join(runtime.GOROOT(), "bin", "go") }

// BuildVariant compiles dispat with extra linker flags, once per flag set, the way Build does otherwise.
func BuildVariant(t testing.TB, ldflags string) string {
	t.Helper()
	Build(t)
	variants.Lock()
	defer variants.Unlock()
	if path, ok := variants.byFlag[ldflags]; ok {
		return path
	}
	root, err := monorepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(binaries.dir, fmt.Sprintf("dispat-variant-%d", len(variants.byFlag)))
	args := []string{"-ldflags", ldflags}
	if coverDir() != "" {
		args = append(args, "-cover", "-covermode=atomic", "-coverpkg="+productionCoverpkg())
	}
	if raceBuild() {
		args = append(args, "-race")
	}
	if err := goBuild(goTool(), out, filepath.Join(root, "services", "dispat"), args...); err != nil {
		t.Fatalf("building dispat with %s: %v", ldflags, err)
	}
	if variants.byFlag == nil {
		variants.byFlag = map[string]string{}
	}
	variants.byFlag[ldflags] = out
	return out
}

// fakeSonicBuildArgs instruments the fake node like dispat under DISPAT_COVERDIR: sonictest and fakesonic live in
// the services/dispat module, so the integration denominator must hold their blocks. Otherwise it is a plain build,
// also in the race and TinyGo lanes, where DISPAT_COVERDIR is unset or refused.
func fakeSonicBuildArgs() []string {
	if coverDir() == "" {
		return nil
	}
	return []string{"-cover", "-covermode=atomic", "-coverpkg=" + productionCoverpkg()}
}

// fakeSonicEnv points an instrumented fake node at the coverage folder; it writes its counters when main returns,
// which it does once the harness closes its stdin.
func fakeSonicEnv() []string {
	if dir := coverDir(); dir != "" {
		return []string{"GOCOVERDIR=" + dir}
	}
	return nil
}

// FakeSonic is a running loopback Sonic node that keeps the state of the stake vault, the jury and bonded jobs.
// Tests steer it through its fake_ JSON-RPC namespace.
type FakeSonic struct {
	URL string
	t   testing.TB
}

// StartFakeSonic builds the node once and starts one for the test; it stops when the test ends.
func StartFakeSonic(t testing.TB) *FakeSonic {
	t.Helper()
	return startFakeSonic(t)
}

// StartFakeSonicOnChain is StartFakeSonic for a node that reports another chain id: a second network.
func StartFakeSonicOnChain(t testing.TB, chainID uint64) *FakeSonic {
	t.Helper()
	return startFakeSonic(t, fakeSonicChainIDFlag, strconv.FormatUint(chainID, 10))
}

func startFakeSonic(t testing.TB, args ...string) *FakeSonic {
	t.Helper()
	Build(t)
	fakeSonicBuild.once.Do(func() {
		root, err := monorepoRoot()
		if err != nil {
			fakeSonicBuild.err = err.Error()
			return
		}
		out := filepath.Join(binaries.dir, "fakesonic")
		if err := goBuild(goTool(), out, filepath.Join(root, filepath.FromSlash(fakeSonicPackage)), fakeSonicBuildArgs()...); err != nil {
			fakeSonicBuild.err = err.Error()
			return
		}
		fakeSonicBuild.path = out
	})
	if fakeSonicBuild.err != "" {
		t.Fatalf("building the fake Sonic node: %s", fakeSonicBuild.err)
	}
	cmd := exec.Command(fakeSonicBuild.path, args...)
	cmd.Env = append(inheritedEnv(), fakeSonicEnv()...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(fakeSonicStartLimit):
			_ = cmd.Process.Kill()
		}
	})
	lines := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		lines <- strings.TrimSpace(line)
		_, _ = io.Copy(io.Discard, stdout)
	}()
	select {
	case url := <-lines:
		if !strings.HasPrefix(url, "http://127.0.0.1:") {
			t.Fatalf("fake Sonic node did not report its URL: %q", url)
		}
		return &FakeSonic{URL: url, t: t}
	case <-time.After(fakeSonicStartLimit):
		t.Fatal("fake Sonic node did not start")
	}
	return nil
}

// Call sends one fake_ or eth_ request and decodes its result into result, which may be nil.
func (f *FakeSonic) Call(result any, method string, params ...any) {
	f.t.Helper()
	if params == nil {
		params = []any{}
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		f.t.Fatal(err)
	}
	client := http.Client{Timeout: fakeSonicCallLimit}
	response, err := client.Post(f.URL, "application/json", bytes.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	defer response.Body.Close()
	var reply struct {
		Result json.RawMessage
		Error  *struct{ Message string }
	}
	if err := json.NewDecoder(response.Body).Decode(&reply); err != nil {
		f.t.Fatal(err)
	}
	if reply.Error != nil {
		f.t.Fatalf("%s: %s", method, reply.Error.Message)
	}
	if result != nil {
		if err := json.Unmarshal(reply.Result, result); err != nil {
			f.t.Fatalf("%s result: %v", method, err)
		}
	}
}

// Methods lists the transactions the node applied, as "contract.method".
func (f *FakeSonic) Methods() []string {
	var methods []string
	f.Call(&methods, "fake_methods")
	return methods
}
