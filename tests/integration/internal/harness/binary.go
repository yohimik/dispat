// Package harness is the black-box test support library for the integration
// suite: it builds the real dispat binary (never the internal cli.Run entry
// point — this module deliberately cannot import services/dispat/internal/*,
// which is the point: it exercises dispat exactly as a user's shell does),
// drives it against disposable git repositories, and gives tests structured
// ways to read back what happened — parsed JSON log events and, where a
// script's timing rather than its mere ordering matters, nanosecond-resolution
// timelines recorded by the tsmark helper (see cmd/tsmark).
package harness

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// binaries is the once-per-test-run build cache. One release run through the
// real binary is not fast enough to pay a `go build` per test case, and every
// test wants the same two binaries anyway, so the first caller builds and
// everyone else reuses the result.
var binaries struct {
	once           sync.Once
	dir            string // the temp build dir, removed by CleanupBinaries
	dispat, tsmark string
	err            error
}

// CleanupBinaries removes the once-per-run build directory. The sync.Once
// cache outlives any single test, so no t.Cleanup can own the directory; the
// test package's TestMain calls this after m.Run() instead, and a build that
// never happened is a no-op.
func CleanupBinaries() {
	if binaries.dir != "" {
		_ = os.RemoveAll(binaries.dir)
	}
}

// Build compiles the dispat CLI (from services/dispat) and the tsmark timing
// helper (from this module's cmd/tsmark) once and returns their paths,
// failing the test if the build failed.
func Build(t testing.TB) (dispatBin, tsmarkBin string) {
	t.Helper()
	binaries.once.Do(func() {
		binaries.dispat, binaries.tsmark, binaries.err = build()
	})
	if binaries.err != nil {
		t.Fatalf("building test binaries: %v", binaries.err)
	}
	return binaries.dispat, binaries.tsmark
}

// coverDir is the value of DISPAT_COVERDIR: when set, the dispat binary is
// built with coverage instrumentation and every invocation writes its
// counters there (via GOCOVERDIR), so the black-box suite contributes to the
// repository's coverage profile — the flows only this suite exercises would
// otherwise count for nothing. Empty (the default) means a plain build.
// Convert the counters afterwards with
//
//	go tool covdata textfmt -i="$DISPAT_COVERDIR" -o=cover-integration.out
func coverDir() string { return os.Getenv("DISPAT_COVERDIR") }

// prebuiltBin is the value of DISPAT_TEST_BINARY: a dispat binary to drive
// instead of building one from the working tree. The release's tests stage
// sets it to run the smoke suite against the exact artefact its build stage
// exported (see services/dispat/Dockerfile's test stage) — a fresh native
// build passing says nothing about the cross-compiled bytes that ship. Empty (the default)
// means the suite builds its own, as it always has.
func prebuiltBin() string { return os.Getenv("DISPAT_TEST_BINARY") }

// prebuiltVersionedDir is the value of DISPAT_TEST_VERSIONED_BINARY_DIR. Its
// files are named dispat-<version>, one for every BuildVersioned request. It
// accompanies DISPAT_TEST_BINARY so self-update tests exercise binaries made
// by the same toolchain instead of quietly compiling their candidates with Go.
func prebuiltVersionedDir() string { return os.Getenv("DISPAT_TEST_VERSIONED_BINARY_DIR") }

// compiler is the tool used for every from-source dispat build. Empty selects
// Go; an explicit value such as tinygo selects that compiler for both the plain
// binary and every version-stamped self-update binary. The test runner and
// tsmark helper still build with Go.
func compiler() string {
	if name := os.Getenv("DISPAT_TEST_COMPILER"); name != "" {
		return name
	}
	return "go"
}

func compilerKind() (string, error) {
	name := filepath.Base(compiler())
	switch name {
	case "go", "tinygo":
		return name, nil
	default:
		return "", fmt.Errorf("DISPAT_TEST_COMPILER must name go or tinygo, got %q", compiler())
	}
}

// IsTinyGo reports whether the harness was explicitly told to build dispat
// with TinyGo. Callers use this for platform expectations that differ between
// the Go and TinyGo runtimes. A prebuilt binary alone is deliberately opaque;
// set DISPAT_TEST_COMPILER=tinygo alongside it when its runtime matters.
func IsTinyGo() bool {
	kind, err := compilerKind()
	return err == nil && kind == "tinygo"
}

const tinyGoStackSizeArgument = "-stack-size=1MB"

// tinyGoBuildArgs are the flags of every TinyGo build of dispat the suite
// drives: the release's size flags, and two compile jobs so a build's memory
// stays bounded. services/dispat/Dockerfile builds the self-update fixtures
// with the same flags, which TestTinyFixtureStageBuildsTheFixtureVersions
// holds it to.
var tinyGoBuildArgs = []string{"-opt=z", "-no-debug", tinyGoStackSizeArgument, "-p", "2"}

// tinyGoBuildEnv bounds the compiler process itself the same way: two threads
// and a 6 GiB Go heap limit.
var tinyGoBuildEnv = []string{"GOMAXPROCS=2", "GOMEMLIMIT=6GiB"}

// versionLDFlag stamps the version a build reports, exactly as the release
// build in services/dispat/Dockerfile does.
const versionLDFlag = "-X github.com/yohimik/dispat/services/dispat/internal/cli.Version="

// SelfUpdateFixtureVersions are the versions a test may ask BuildVersioned
// for. The TinyGo gate builds exactly these once, in the tiny-fixtures stage of
// services/dispat/Dockerfile, and hands them to every shard through
// DISPAT_TEST_VERSIONED_BINARY_DIR, so a version outside this list fails every
// run rather than only the gate that has no fixture for it.
var SelfUpdateFixtureVersions = []string{"1.0.0", "1.1.0", "1.2.0", "1.2.0-rc.1"}

func compilerBuildArgs() []string {
	if IsTinyGo() {
		return slices.Clone(tinyGoBuildArgs)
	}
	return nil
}

// go test -race instruments the test process, but not subprocesses built by
// this harness. The race pass sets this flag so every dispat binary it drives
// is instrumented too.
func raceBuild() bool { return os.Getenv("DISPAT_TEST_RACE") == "1" }

// productionCoverpkg is every first-party production module the CLI is made
// from. Keep this explicit: ./... from services/dispat only instruments the
// CLI module and silently leaves the public libraries out of the integration
// denominator. pkg/config is not one: the CLI reads its configuration through
// kit, and a pattern no built package depends on makes the build warn. Leaving
// it out silences that warning for the binaries built here only; the test
// process, which covers pkg/config for the public-API tests, still prints it
// for the black-box package, as before.
func productionCoverpkg() string {
	if configured := os.Getenv("DISPAT_COVERPKG"); configured != "" {
		return configured
	}
	return strings.Join([]string{
		"github.com/yohimik/dispat/services/dispat/...",
		"github.com/yohimik/dispat/pkg/ccme/...",
		"github.com/yohimik/dispat/pkg/manifest/...",
		"github.com/yohimik/dispat/pkg/models/...",
		"github.com/yohimik/dispat/pkg/scanner/...",
		"github.com/yohimik/dispat/pkg/writer/...",
	}, ",")
}

func validateBuildSelection() error {
	prebuilt := prebuiltBin() != ""
	versioned := prebuiltVersionedDir() != ""
	kind, err := compilerKind()
	if err != nil {
		return err
	}
	// The fixture directory may be named beside DISPAT_TEST_COMPILER: the
	// directory supplies every versioned binary (versionedBuildSelection asks
	// it first), and the compiler only declares the runtime those binaries
	// and the prebuilt one were made by, which IsTinyGo reports.
	if versioned && !prebuilt {
		return errors.New("DISPAT_TEST_VERSIONED_BINARY_DIR requires DISPAT_TEST_BINARY")
	}
	if (prebuilt || kind == "tinygo") && coverDir() != "" {
		return errors.New("TinyGo/prebuilt dispat tests and DISPAT_COVERDIR are mutually exclusive: the selected binaries have no Go coverage instrumentation")
	}
	if (prebuilt || kind == "tinygo") && raceBuild() {
		return errors.New("TinyGo/prebuilt dispat tests and DISPAT_TEST_RACE=1 are mutually exclusive: the selected binaries have no Go race instrumentation")
	}
	return nil
}

func build() (dispat, tsmark string, err error) {
	if err := validateBuildSelection(); err != nil {
		return "", "", err
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return "", "", fmt.Errorf("go toolchain not found on PATH: %w", err)
	}
	dir, err := os.MkdirTemp("", "dispat-it-bin-")
	if err != nil {
		return "", "", err
	}
	binaries.dir = dir

	// atomic matches the unit profiles, so the text profiles concatenate into
	// one. The package set spans every production module used by the CLI.
	var coverArgs []string
	if coverDir() != "" {
		coverArgs = []string{"-cover", "-covermode=atomic", "-coverpkg=" + productionCoverpkg()}
	}
	if raceBuild() {
		coverArgs = append(coverArgs, "-race")
	}
	if pre := prebuiltBin(); pre != "" {
		dispat, err = filepath.Abs(pre)
		if err != nil {
			return "", "", fmt.Errorf("resolving DISPAT_TEST_BINARY: %w", err)
		}
		if info, statErr := os.Stat(dispat); statErr != nil || info.IsDir() {
			return "", "", fmt.Errorf("DISPAT_TEST_BINARY is not a runnable file: %s", dispat)
		}
	} else {
		// Only a from-source build needs the workspace: the CLI lives in a
		// sibling module go.work stitches in. The prebuilt path deliberately
		// never asks — the release build's test stage has no go.work at all,
		// which is exactly the published module's own build environment.
		root, rootErr := monorepoRoot()
		if rootErr != nil {
			return "", "", rootErr
		}
		compilerBin, lookupErr := exec.LookPath(compiler())
		if lookupErr != nil {
			return "", "", fmt.Errorf("dispat compiler %q not found on PATH: %w", compiler(), lookupErr)
		}
		dispat = filepath.Join(dir, "dispat")
		coverArgs = append(coverArgs, compilerBuildArgs()...)
		if err := goBuild(compilerBin, dispat, filepath.Join(root, "services", "dispat"), coverArgs...); err != nil {
			return "", "", fmt.Errorf("building dispat: %w", err)
		}
	}
	tsmark = filepath.Join(dir, "tsmark")
	if err := goBuild(goBin, tsmark, filepath.Join(moduleRoot(), "cmd", "tsmark")); err != nil {
		return "", "", fmt.Errorf("building tsmark: %w", err)
	}
	return dispat, tsmark, nil
}

// moduleRoot is this module's own folder — where cmd/tsmark lives — derived
// from this source file rather than from go.work, because tsmark must build
// wherever the module itself can: the workspace has a go.work, the release
// build's test stage does not, and tsmark belongs to both.
func moduleRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

// stamped caches the version-stamped builds, one per version, for the same
// reason binaries caches the plain one: a `go build` per test case is not a
// price a suite this size can pay twice.
var stamped struct {
	sync.Mutex
	byVersion map[string]string
}

// BuildVersioned compiles dispat with a version baked in, exactly the way
// services/dispat/Dockerfile does for a release, and returns the path.
//
// Some behaviour only exists on a released binary: it is the one that reports
// a real version, checks for updates, and can replace itself. An unstamped
// build says "dev", which is deliberately none of those things, so those
// scenarios need this.
func BuildVersioned(t testing.TB, version string) string {
	t.Helper()
	if !slices.Contains(SelfUpdateFixtureVersions, version) {
		t.Fatalf("BuildVersioned(%q): not in harness.SelfUpdateFixtureVersions %q; add it there and to the tiny-fixtures stage of services/dispat/Dockerfile",
			version, SelfUpdateFixtureVersions)
	}
	// The plain build owns the temp directory and its cleanup, so ask for it
	// first and put the stamped binaries alongside.
	Build(t)

	stamped.Lock()
	defer stamped.Unlock()
	if path, ok := stamped.byVersion[version]; ok {
		return path
	}
	prebuilt, compilerBin, err := versionedBuildSelection(version)
	if err != nil {
		t.Fatal(err)
	}
	if prebuilt != "" {
		if stamped.byVersion == nil {
			stamped.byVersion = map[string]string{}
		}
		stamped.byVersion[version] = prebuilt
		return prebuilt
	}
	root, err := monorepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(binaries.dir, "dispat-"+version)
	args := []string{"-ldflags", versionLDFlag + version}
	args = append(args, compilerBuildArgs()...)
	if coverDir() != "" {
		args = append(args, "-cover", "-covermode=atomic", "-coverpkg="+productionCoverpkg())
	}
	if raceBuild() {
		args = append(args, "-race")
	}
	if err := goBuild(compilerBin, out, filepath.Join(root, "services", "dispat"), args...); err != nil {
		t.Fatalf("building dispat %s: %v", version, err)
	}
	if stamped.byVersion == nil {
		stamped.byVersion = map[string]string{}
	}
	stamped.byVersion[version] = out
	return out
}

func versionedBuildSelection(version string) (prebuilt, compilerBin string, err error) {
	if dir := prebuiltVersionedDir(); dir != "" {
		out := filepath.Join(dir, "dispat-"+version)
		if info, statErr := os.Stat(out); statErr != nil || info.IsDir() {
			return "", "", fmt.Errorf("DISPAT_TEST_VERSIONED_BINARY_DIR has no runnable dispat-%s: %s", version, out)
		}
		return out, "", nil
	}
	if prebuiltBin() != "" && os.Getenv("DISPAT_TEST_COMPILER") == "" {
		return "", "", errors.New("BuildVersioned requires DISPAT_TEST_COMPILER or DISPAT_TEST_VERSIONED_BINARY_DIR when DISPAT_TEST_BINARY is set")
	}
	compilerBin, err = exec.LookPath(compiler())
	if err != nil {
		return "", "", fmt.Errorf("dispat compiler %q not found on PATH: %w", compiler(), err)
	}
	return "", compilerBin, nil
}

func goBuild(compilerBin, out, dir string, extraArgs ...string) error {
	args := append(append([]string{"build"}, extraArgs...), "-o", out, ".")
	cmd := exec.Command(compilerBin, args...)
	cmd.Dir = dir
	cmd.Env = inheritedEnv()
	if filepath.Base(compilerBin) == "tinygo" {
		cmd.Env = append(cmd.Env, tinyGoBuildEnv...)
	}
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s build in %s: %w\n%s", compilerBin, dir, err, b)
	}
	return nil
}

// monorepoRoot locates the directory holding go.work by walking up from this
// source file, so the build works regardless of the test binary's working
// directory (go test sets it to the package under test, which future
// subpackages of this module would otherwise get wrong).
func monorepoRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("harness: cannot determine caller for monorepoRoot")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("harness: go.work not found above %s", file)
		}
		dir = parent
	}
}
