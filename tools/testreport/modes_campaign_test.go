package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	modesCampaignCallsEnvironment   = "MODES_CAMPAIGN_CALLS"
	modesCampaignCellEnvironment    = "MODES_CAMPAIGN_CELL_EXIT"
	modesCampaignReportEnvironment  = "MODES_CAMPAIGN_REPORT_EXIT"
	modesCampaignReportMark         = "--entrypoint testreport dispat-experiments-modes "
	modesCampaignReadOnlyMount      = ":/artifacts:ro "
	modesCampaignContainerArtifacts = "/artifacts"
	// The stubs stand in for the commands the script calls, record each call
	// and answer with the exit status the scenario asks for.
	modesCampaignDispatStub = `#!/bin/sh
echo "dispat $* cell=${MODE_CELL:-} tool=${TOOL:-}" >> "$MODES_CAMPAIGN_CALLS"
case "$2" in
  mode-cells) printf 'wide nx\nnarrow dispat\n' ;;
  mode-cell) [ "$TOOL" != dispat ] || exit "$MODES_CAMPAIGN_CELL_EXIT" ;;
esac
`
	modesCampaignDockerStub = `#!/bin/sh
echo "docker $*" >> "$MODES_CAMPAIGN_CALLS"
case "$*" in
  *"--entrypoint testreport"*) exit "$MODES_CAMPAIGN_REPORT_EXIT" ;;
esac
`
	modesCampaignGitStub = "#!/bin/sh\npwd\n"
)

// runModesCampaign runs the campaign script as the experiments package
// carries it and answers its calls and whether it succeeded.
func runModesCampaign(t *testing.T, cellExit, reportExit string) ([]string, bool) {
	t.Helper()
	script := readDocsReleaseConfig(t, experimentsConfigPath).Scripts[docsReleaseModeExperiments]
	if script == "" {
		t.Fatal("the experiments package has no mode campaign script")
	}
	bin, work := t.TempDir(), t.TempDir()
	for name, stub := range map[string]string{"dispat": modesCampaignDispatStub, "docker": modesCampaignDockerStub, "git": modesCampaignGitStub} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	calls := filepath.Join(work, "calls")
	command := exec.Command("sh", "-c", script)
	command.Dir = work
	command.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"EXPERIMENTS_ARTIFACTS="+filepath.Join(work, "records"), modesCampaignCallsEnvironment+"="+calls,
		modesCampaignCellEnvironment+"="+cellExit, modesCampaignReportEnvironment+"="+reportExit)
	output, err := command.CombinedOutput()
	content, readErr := os.ReadFile(calls)
	if readErr != nil {
		t.Fatalf("the campaign called nothing: %v\n%s", readErr, output)
	}
	return strings.Split(strings.TrimSpace(string(content)), "\n"), err == nil
}

// The campaign reads its records by the report's rules after its last cell,
// whatever the cells did, and a refusal fails it: a cell that completed with
// a record the report refuses once passed two lanes and failed the last stage
// of the release.
func TestModeCampaignReadsItsRecordsByTheReportsRules(t *testing.T) {
	var arguments []string
	for _, row := range []struct {
		name, cellExit, reportExit string
		isPassing                  bool
	}{
		{"sound records", "0", "0", true},
		{"a refused record", "0", "1", false},
		{"a failed dispat cell", "1", "0", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			calls, isPassing := runModesCampaign(t, row.cellExit, row.reportExit)
			if isPassing != row.isPassing {
				t.Fatalf("the campaign passed: %v, want %v\n%s", isPassing, row.isPassing, strings.Join(calls, "\n"))
			}
			report := slices.IndexFunc(calls, func(call string) bool { return strings.Contains(call, modesCampaignReportMark) })
			lastCell := slices.IndexFunc(calls, func(call string) bool { return strings.HasSuffix(call, "cell=narrow tool=dispat") })
			if lastCell < 0 || report < lastCell || !strings.Contains(calls[report], modesCampaignReadOnlyMount) {
				t.Fatalf("the records are not read, read-only, after the last cell:\n%s", strings.Join(calls, "\n"))
			}
			_, after, _ := strings.Cut(calls[report], modesCampaignReportMark)
			arguments = strings.Fields(after)
		})
	}
	// The arguments the script passes, given to the command they name.
	if len(arguments) < 2 || arguments[0] != experimentsDirName || arguments[len(arguments)-1] != modesCampaignContainerArtifacts {
		t.Fatalf("the campaign runs testreport with %q", arguments)
	}
	read := func(dir string) error {
		return experiments(append(slices.Clone(arguments[1:len(arguments)-1]), dir), io.Discard)
	}
	dir := t.TempDir()
	if err := read(dir); err != nil {
		t.Fatalf("a campaign without records was refused: %v", err)
	}
	verdict := readModeVerdict(t, modeReleaseCell)
	writeModeCell(t, dir, modeReleaseCell, verdict)
	writeCell(t, dir, "orphan-dispat", `{"tool": nope}`, "")
	if err := read(dir); err != nil {
		t.Fatalf("a sound mode record beside another campaign's was refused: %v", err)
	}
	modeRunOf(verdict, 0)["counts"].(map[string]any)["proposalsPerAcceptedClaim"] = 0.5
	writeModeCell(t, dir, modeReleaseCell, verdict)
	if err := read(dir); err == nil {
		t.Fatal("the campaign's own command accepts the record the report refuses")
	}
}

// The image the campaign runs carries the report tool it is read with.
func TestModeImageCarriesTheReportTool(t *testing.T) {
	image, err := os.ReadFile("../../tests/experiments/Dockerfile.modes")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"COPY tools/testreport ./testreport", "-o /testreport ./testreport",
		"COPY --from=harness /llvmexperiment /testreport /usr/local/bin/"} {
		if !strings.Contains(string(image), want) {
			t.Errorf("the mode image does not carry %q", want)
		}
	}
}
