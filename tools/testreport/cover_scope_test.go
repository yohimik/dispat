package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestCoverageExclusionsArePinned: the list decides what the release figure is
// about, so a change to it is a change to the measure and has to be made here
// on purpose, never in passing.
func TestCoverageExclusionsArePinned(t *testing.T) {
	want := []string{
		"services/dispat/internal/sonic/bindings",
		"services/dispat/internal/sonic/sonictest",
		"tools",
	}
	var got []string
	for _, exclusion := range coverageExclusions {
		got = append(got, exclusion.Prefix)
		if strings.TrimSpace(exclusion.Reason) == "" {
			t.Errorf("exclusion %s gives no reason", exclusion.Prefix)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("coverageExclusions = %q, want exactly %q", got, want)
	}
}

// TestEveryCoverageExclusionNamesAPackage: a prefix that matches no package
// is a typo or a moved folder, and the next folder to land under the
// misspelled path would leave the figures without anybody deciding it should.
func TestEveryCoverageExclusionNamesAPackage(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Skipf("no workspace above this test to hold the exclusions to: %v", err)
	}
	for _, exclusion := range coverageExclusions {
		dir := filepath.Join(root, filepath.FromSlash(exclusion.Prefix))
		found, err := holdsGoPackage(dir)
		if err != nil {
			t.Errorf("exclusion %s: %v", exclusion.Prefix, err)
			continue
		}
		if !found {
			t.Errorf("exclusion %s matches no Go package under %s", exclusion.Prefix, dir)
		}
	}
}

// holdsGoPackage reports whether a folder or any folder under it holds a
// non-test Go file, which is what a coverage profile would name.
func holdsGoPackage(dir string) (bool, error) {
	errFound := errors.New("found")
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if !entry.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			return errFound
		}
		return nil
	})
	if errors.Is(err, errFound) {
		return true, nil
	}
	return false, err
}

// TestNoCoverageExclusionHidesAProductionModule: an exclusion is for a folder
// inside a module, or for a module that ships nothing. One that covered a
// released module whole would empty its row and the inventory check with it.
func TestNoCoverageExclusionHidesAProductionModule(t *testing.T) {
	for _, exclusion := range coverageExclusions {
		for _, module := range productionModules {
			if exclusion.IsMatch(module) {
				t.Errorf("exclusion %s covers the whole production module %s", exclusion.Prefix, module)
			}
		}
	}
}

func TestCoverageExclusionMatchesOnASegmentBoundary(t *testing.T) {
	exclusion := coverageExclusion{Prefix: "services/dispat/internal/sonic/sonictest"}
	for _, tc := range []struct {
		pkg  string
		want bool
	}{
		{"services/dispat/internal/sonic/sonictest", true},
		{"services/dispat/internal/sonic/sonictest/fakesonic", true},
		{"services/dispat/internal/sonic/sonictestkit", false},
		{"services/dispat/internal/sonic", false},
	} {
		if got := exclusion.IsMatch(tc.pkg); got != tc.want {
			t.Errorf("IsMatch(%q) = %v, want %v", tc.pkg, got, tc.want)
		}
	}
}

// excludedBlocks are one block in each excluded group, as a profile names
// them, and one block next to them that stays counted.
const (
	bindingsBlock  = "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/Escrow.go:1.1,2.2"
	sonictestBlock = "github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest/node.go:1.1,2.2"
	fakesonicBlock = "github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest/fakesonic/main.go:1.1,2.2"
	sonicBlock     = "github.com/yohimik/dispat/services/dispat/internal/sonic/client.go:1.1,2.2"
)

// TestCoverageCountsNothingAnExclusionNames: the bindings, the fake chain node
// and the tooling are read, accepted and left out of the combined, the unit
// and the integration figures alike, while the package beside them stays in.
// The report names each exclusion with what it removed, and keeps the old
// measure beside the new one.
func TestCoverageCountsNothingAnExclusionNames(t *testing.T) {
	dir := gateFolder(t, gateCommit, 0)
	write(t, filepath.Join(dir, "dispat.out"), "mode: atomic\n"+
		productionBlockFiles["dispat"]+":1.1,2.2 1 1\n"+
		bindingsBlock+" 40 1\n"+
		sonictestBlock+" 6 0\n"+
		sonicBlock+" 2 0\n")
	appendTo(t, filepath.Join(dir, "integration.out"),
		bindingsBlock+" 40 0\n"+sonictestBlock+" 6 1\n"+fakesonicBlock+" 3 1\n"+sonicBlock+" 2 0\n")

	cov, err := readCoverage(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 7 production blocks plus client.go's 2; the tools block, the 40
	// binding statements and the 9 fake-node ones are not counted.
	if cov.Total != (Stats{Covered: 7, Statements: 9, Percent: 77.8}) {
		t.Errorf("Total = %+v, want 7 of 9", cov.Total)
	}
	if cov.Integration != (Stats{Covered: 7, Statements: 9, Percent: 77.8}) {
		t.Errorf("Integration = %+v, want 7 of 9", cov.Integration)
	}
	if cov.Unit != (Stats{Covered: 7, Statements: 9, Percent: 77.8}) {
		t.Errorf("Unit = %+v, want 7 of 9", cov.Unit)
	}
	if cov.TotalWithEverything != (Stats{Covered: 57, Statements: 59, Percent: 96.6}) {
		t.Errorf("TotalWithEverything = %+v, want everything: 57 of 59", cov.TotalWithEverything)
	}
	if cov.IntegrationWithEverything != (Stats{Covered: 16, Statements: 58, Percent: 27.6}) {
		t.Errorf("IntegrationWithEverything = %+v, want 16 of 58", cov.IntegrationWithEverything)
	}
	want := []Exclusion{
		{Prefix: "services/dispat/internal/sonic/bindings", Reason: coverageExclusions[0].Reason,
			Total: Stats{Covered: 40, Statements: 40, Percent: 100}, Integration: Stats{Statements: 40}},
		{Prefix: "services/dispat/internal/sonic/sonictest", Reason: coverageExclusions[1].Reason,
			Total:       Stats{Covered: 9, Statements: 9, Percent: 100},
			Integration: Stats{Covered: 9, Statements: 9, Percent: 100}},
		{Prefix: "tools", Reason: coverageExclusions[2].Reason,
			Total: Stats{Covered: 1, Statements: 1, Percent: 100}},
	}
	if !slices.Equal(cov.Excluded, want) {
		t.Errorf("Excluded = %+v\nwant %+v", cov.Excluded, want)
	}
	for _, module := range cov.Modules {
		if module.Path == "tools" {
			t.Errorf("the tools module is still a row of the table: %+v", module)
		}
		for _, pkg := range module.Packages {
			if strings.Contains(pkg.Path, "sonic/bindings") || strings.Contains(pkg.Path, "sonictest") {
				t.Errorf("excluded package %s is still a row of the table", pkg.Path)
			}
		}
	}

	body, err := json.Marshal(cov)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"excluded":[{"prefix":"services/dispat/internal/sonic/bindings"`,
		`"totalWithEverything":{"statements":59`, `"integrationWithEverything":{"statements":58`} {
		if !strings.Contains(string(body), field) {
			t.Errorf("the report's JSON has no %s:\n%s", field, body)
		}
	}
}

// TestCoverageCommandPrintsWhatItLeftOut: the gate's own output says what the
// figures exclude, how many statements that is and why, beside the two figures
// with everything counted.
func TestCoverageCommandPrintsWhatItLeftOut(t *testing.T) {
	dir := gateFolder(t, gateCommit, 0)
	appendTo(t, filepath.Join(dir, "dispat.out"), bindingsBlock+" 40 1\n")
	var out strings.Builder
	if err := coverageCheck([]string{"-coverage", dir, "-commit", gateCommit,
		"-minimum-total", "100", "-minimum-integration", "100"}, &out); err != nil {
		t.Fatalf("a run whose only shortfall is excluded was refused: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"combined 7 7 100.0%\n",
		"unit 7 7 100.0%\n",
		"excluded services/dispat/internal/sonic/bindings 40 statements: " + coverageExclusions[0].Reason + "\n",
		"excluded services/dispat/internal/sonic/sonictest 0 statements: " + coverageExclusions[1].Reason + "\n",
		"excluded tools 1 statements: " + coverageExclusions[2].Reason + "\n",
		"combined-with-everything 48 48 100.0%\n",
		"integration-with-everything 7 7 100.0%\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("coverage printed:\n%s\nwant %q in it", got, want)
		}
	}
}

// TestIntegrationInventoryRequiresNothingExcluded: the fake chain node is
// linked only by the fake node's binary, so a run where its counters went
// missing must not fail the gate over statements no figure counts. The
// inventory still holds for the package whose name merely starts the same.
func TestIntegrationInventoryRequiresNothingExcluded(t *testing.T) {
	t.Run("an excluded package only the unit layer holds", func(t *testing.T) {
		dir := gateFolder(t, gateCommit, 0)
		appendTo(t, filepath.Join(dir, "dispat.out"), sonictestBlock+" 6 1\n"+bindingsBlock+" 40 1\n")
		var out strings.Builder
		if err := coverageCheck([]string{"-coverage", dir, "-commit", gateCommit,
			"-minimum-total", "95", "-minimum-integration", "95"}, &out); err != nil {
			t.Fatalf("the gate required an excluded package: %v", err)
		}
	})
	t.Run("a counted package only the unit layer holds", func(t *testing.T) {
		dir := gateFolder(t, gateCommit, 0)
		appendTo(t, filepath.Join(dir, "dispat.out"),
			"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictestkit/kit.go:1.1,2.2 5 1\n")
		var out strings.Builder
		err := coverageCheck([]string{"-coverage", dir, "-commit", gateCommit}, &out)
		if err == nil || !strings.Contains(err.Error(), "services/dispat/internal/sonic/sonictestkit (5 statements)") {
			t.Fatalf("gate = %v, want the counted package reported missing", err)
		}
	})
}

// appendTo adds lines to a fixture profile.
func appendTo(t *testing.T, name, lines string) {
	t.Helper()
	body, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	write(t, name, string(body)+lines)
}
