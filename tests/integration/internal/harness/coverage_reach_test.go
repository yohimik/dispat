package harness

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	// repositoryModulePrefix turns a repository-relative package such as fakeSonicPackage into its import path.
	repositoryModulePrefix = "github.com/yohimik/dispat/"
	// publicAPICoverpkg is the module the public-API test process covers on top of productionCoverpkg, as the
	// test-integration-normal stage of Dockerfile.gotest passes it.
	publicAPICoverpkg = "github.com/yohimik/dispat/pkg/config/..."
	// integrationSuitePattern is every package of this suite; their test binaries are the public-API test process.
	integrationSuitePattern = "github.com/yohimik/dispat/tests/integration/..."
	// listedPackageFormat names a package once per line, and only when it holds non-test Go files, which is
	// when it has blocks in a unit profile.
	listedPackageFormat = "{{if .GoFiles}}{{.ImportPath}}{{end}}"
	// linkedPackageFormat names every package a build links, a test variant under its plain import path.
	linkedPackageFormat = "{{.ImportPath}}"
	// testVariantSeparator starts the " [x.test]" suffix go list gives a package compiled for a test binary.
	testVariantSeparator = " "
)

// TestEveryMeasuredPackageIsLinkedIntoAnInstrumentedBuild holds the integration denominator to the unit inventory.
// The coverage gate (`testreport coverage`, run on every release over the merged fragments) refuses a non-test
// package of a production module that the unit profiles hold and the integration profile does not, whatever the
// minimum: "integration denominator omits production packages or blocks". The integration profile holds only what
// the instrumented dispat and fake Sonic binaries and this suite's test binaries link, so a package nothing but unit
// tests import passes every push and fails the release. This check fails the push instead.
func TestEveryMeasuredPackageIsLinkedIntoAnInstrumentedBuild(t *testing.T) {
	clearBuildSelectionEnv(t)
	t.Setenv("DISPAT_COVERPKG", "")
	measured := goList(t, listedPackageFormat, append(strings.Split(productionCoverpkg(), ","), publicAPICoverpkg)...)
	linked := map[string]bool{}
	for _, pkg := range goList(t, linkedPackageFormat, "-deps", dispatModule, repositoryModulePrefix+fakeSonicPackage) {
		linked[pkg] = true
	}
	for _, pkg := range goList(t, linkedPackageFormat, "-deps", "-test", integrationSuitePattern) {
		linked[pkg] = true
	}
	require.NotEmpty(t, measured)
	require.True(t, linked[dispatModule], "go list names no package of the dispat binary")

	var unlinked []string
	for _, pkg := range measured {
		if !linked[pkg] {
			unlinked = append(unlinked, pkg)
		}
	}
	require.Empty(t, unlinked, "these packages are measured by the unit suites but linked into no instrumented build, "+
		"so the release coverage gate refuses them; link them into a binary the harness instruments, or move what "+
		"only tests use into _test.go files")
}

// goList runs go list -e from the workspace root and returns the import paths it prints, each once, with test
// variants folded into their package.
func goList(t *testing.T, format string, args ...string) []string {
	t.Helper()
	root, err := monorepoRoot()
	require.NoError(t, err)
	cmd := exec.Command(goTool(), append([]string{"list", "-e", "-f", format}, args...)...)
	cmd.Dir = root
	cmd.Env = inheritedEnv()
	out, err := cmd.Output()
	require.NoError(t, err, "go list %s", strings.Join(args, " "))
	var pkgs []string
	for line := range strings.Lines(string(out)) {
		pkg, _, _ := strings.Cut(strings.TrimSpace(line), testVariantSeparator)
		if pkg != "" {
			pkgs = append(pkgs, pkg)
		}
	}
	slices.Sort(pkgs)
	return slices.Compact(pkgs)
}
