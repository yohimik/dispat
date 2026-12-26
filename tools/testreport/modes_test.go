package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The four cells under testdata/modes-experiments are records the harness
// wrote on dispat main@5cd90742, one repetition each: a dispat release cell
// in all three modes, an Nx manual split of the wide cell, Lerna's
// unsupported release, and a dispat cell whose only repetition timed out.
const (
	modeFixtures         = "testdata/modes-experiments"
	modeReleaseCell      = "modes-release-dispat-43c55555bb9a6508a8cd3534640f2bd5"
	modeTimedOutCell     = "modes-wide-dispat-950fbb689c632458cb0316e6779f03bb"
	modeUnsupportedCell  = "modes-release-lerna-fb27487b942fd549ab2cb9020aae391f"
	modeNxSplitCell      = "modes-wide-nx-47f9fbd2517c03ffdc3869235074509b"
	modeReleaseEffectRow = "| release | dispat | hybrid | the hold command, through sh -c (B: dispat's cheapest start) | dispat's mailbox inside the window | 1 / 1 | 6.067s (n=1) | r1 2.703s | 1.100s (n=1) |"
)

func TestReadExperimentsReadsModeCells(t *testing.T) {
	campaign, err := readExperiments(modeFixtures)
	if err != nil {
		t.Fatal(err)
	}
	if len(campaign.Cells) != 4 || holding(campaign.Cells) != 0 {
		t.Fatalf("got %d cells, %d counted with the release experiments", len(campaign.Cells), holding(campaign.Cells))
	}
	release := campaign.Cells[0]
	if release.ID != modeReleaseCell || release.Modes == nil || len(release.Modes.Modes) != 3 || !release.Passed {
		t.Fatalf("the release cell lost its modes: %+v", release)
	}
	var markdown strings.Builder
	if err := writeExperimentsMarkdown(&markdown, campaign); err != nil {
		t.Fatal(err)
	}
	text := markdown.String()
	for _, want := range []string{
		modeReleaseEffectRow, "| 6 | 1.26 | 0 | 17 | completed |", "| 6 | 1.26 | 306 | 0 | completed |",
		"| wide | nx | manual-split (the harness's fixed assignment: no scheduling, transport or verification; a lower bound for this graph) | npm run build (A: the same command line for every tool) | the harness: executors cloned before the window, outputs copied to the first checkout after it | 1 / 1 | 3.437s (n=1)",
		"| n/a | n/a | completed |", "| release | lerna | none | not measured | not measured | 0 / 0 | not measured |",
		"| wide | dispat | hybrid | the hold command, through sh -c (B: dispat's cheapest start) | dispat's mailbox inside the window; every output returned to the first node and verified (C) | 0 / 1 | not measured |",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the mode table does not carry %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "| "+modeReleaseCell+" |") {
		t.Error("a mode cell is in the release experiments' table")
	}
}

func readModeVerdict(t *testing.T, cell string) map[string]any {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(modeFixtures, cell, "verdict.json"))
	if err != nil {
		t.Fatal(err)
	}
	var verdict map[string]any
	if err := json.Unmarshal(content, &verdict); err != nil {
		t.Fatal(err)
	}
	return verdict
}

func modeRunOf(verdict map[string]any, mode int) map[string]any {
	modes := verdict["modes"].(map[string]any)["modes"].([]any)
	return modes[mode].(map[string]any)["runs"].([]any)[0].(map[string]any)
}

// A failed or timed-out trial is never a zero-duration success, a summary
// never describes trials that are not in the record, and a mode the tool
// does not have is refused.
func TestModeCellsRefuseImpossibleRecords(t *testing.T) {
	for name, change := range map[string]func(map[string]any){
		"a completed run without a window":   func(v map[string]any) { delete(modeRunOf(v, 0), "wallSeconds") },
		"a completed run with no tasks":      func(v map[string]any) { modeRunOf(v, 1)["tasks"] = []any{} },
		"a first build outside its window":   func(v map[string]any) { modeRunOf(v, 2)["firstTaskStartSeconds"] = 99.0 },
		"a repetition outside the plan":      func(v map[string]any) { modeRunOf(v, 0)["repetition"] = 2.0 },
		"a failed run that carries a window": func(v map[string]any) { modeRunOf(v, 0)["status"] = "failed"; modeRunOf(v, 0)["reason"] = "x" },
		"a summary of other trials": func(v map[string]any) {
			v["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["summary"].(map[string]any)["samples"] = 3.0
		},
		"a window spread of other trials": func(v map[string]any) {
			summary := v["modes"].(map[string]any)["modes"].([]any)[1].(map[string]any)["summary"].(map[string]any)
			summary["wallSeconds"].(map[string]any)["median"] = 1.0
		},
		"a dispat mode the engine does not have": func(v map[string]any) {
			v["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["mode"] = "manual-split"
		},
		"a pass over a failed cell": func(v map[string]any) {
			v["modes"].(map[string]any)["status"] = "failed"
			v["modes"].(map[string]any)["reason"] = "x"
		},
		"fewer proposals than claims": func(v map[string]any) {
			modeRunOf(v, 0)["counts"].(map[string]any)["proposalsPerAcceptedClaim"] = 0.5
		},
		"a negative count": func(v map[string]any) {
			modeRunOf(v, 0)["counts"].(map[string]any)["effectCommandBytes"] = -1.0
		},
		"a mode result in another experiment": func(v map[string]any) { v["experiment"] = "llvm" },
	} {
		t.Run(name, func(t *testing.T) {
			verdict := readModeVerdict(t, modeReleaseCell)
			change(verdict)
			dir := t.TempDir()
			writeModeCell(t, dir, modeReleaseCell, verdict)
			if _, err := readExperiments(dir); err == nil {
				t.Fatal("the impossible mode record was accepted")
			}
		})
	}
	timedOut := readModeVerdict(t, modeTimedOutCell)
	modeRunOf(timedOut, 0)["wallSeconds"] = 0.0
	dir := t.TempDir()
	writeModeCell(t, dir, modeTimedOutCell, timedOut)
	if _, err := readExperiments(dir); err == nil {
		t.Fatal("a timed-out trial was read as a zero-duration success")
	}
	unsupported := readModeVerdict(t, modeUnsupportedCell)
	unsupported["modes"].(map[string]any)["modes"] = []any{map[string]any{"mode": "serial", "runs": []any{}, "summary": map[string]any{}}}
	dir = t.TempDir()
	writeModeCell(t, dir, modeUnsupportedCell, unsupported)
	if _, err := readExperiments(dir); err == nil {
		t.Fatal("an unsupported cell that ran a mode was accepted")
	}
}

// A local run is a mode of every tool that runs a cell, and the table says
// that it is one machine and no distribution, so it is never read as a fourth
// distribution mode.
func TestALocalRunIsReadAndLabelledAsNoDistribution(t *testing.T) {
	verdict := readModeVerdict(t, modeReleaseCell)
	modes := verdict["modes"].(map[string]any)["modes"].([]any)
	modes[2].(map[string]any)["mode"] = "local"
	dir := t.TempDir()
	writeModeCell(t, dir, modeReleaseCell, verdict)
	campaign, err := readExperiments(dir)
	if err != nil {
		t.Fatal(err)
	}
	var markdown strings.Builder
	if err := writeExperimentsMarkdown(&markdown, campaign); err != nil {
		t.Fatal(err)
	}
	if want := "| release | dispat | local (one machine, the tool's own scheduler, the executors' two slots together: no distribution) | the hold command, through sh -c (B: dispat's cheapest start) | one checkout: nothing to deliver | 1 / 1 |"; !strings.Contains(markdown.String(), want) {
		t.Fatalf("the mode table does not carry %q:\n%s", want, markdown.String())
	}
}

// The static splits the new cells set beside dispat read as the harness's
// own plans, never as a scheduler competing with dispat's.
func TestStaticSplitsAreReadAndLabelledAsTheHarnesss(t *testing.T) {
	for mode, label := range map[string]string{
		"round-robin": "round-robin (the harness deals packages to the executors in turn",
		"best-split":  "best-split (the harness splits by the known durations, longest first",
		"waves":       "waves (the harness runs one level at a time",
	} {
		verdict := readModeVerdict(t, modeReleaseCell)
		verdict["tool"] = "nx"
		verdict["modes"].(map[string]any)["cell"].(map[string]any)["name"] = "skew"
		modes := verdict["modes"].(map[string]any)["modes"].([]any)
		verdict["modes"].(map[string]any)["modes"] = []any{modes[0]}
		modes[0].(map[string]any)["mode"] = mode
		dir := t.TempDir()
		writeModeCell(t, dir, modeReleaseCell, verdict)
		campaign, err := readExperiments(dir)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		var markdown strings.Builder
		if err := writeExperimentsMarkdown(&markdown, campaign); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(markdown.String(), "| skew | nx | "+label) {
			t.Errorf("the mode table does not label %s as the harness's: %s", mode, markdown.String())
		}
	}
}

// A record whose accepted claims were not all proposed names the numbers it
// compared, so a miscount is told apart from a lost proposal without the
// evidence folder. The counts are the release run's: one ordinary proposal
// for the twelve claims of a chain, its eleven continuations left out.
func TestAMissingProposalNamesTheComparedCounts(t *testing.T) {
	verdict := readModeVerdict(t, modeReleaseCell)
	counts := modeRunOf(verdict, 0)["counts"].(map[string]any)
	counts["claimsAccepted"], counts["claimProposals"], counts["proposalsPerAcceptedClaim"] = 12, 1, 1.0/12
	dir := t.TempDir()
	writeModeCell(t, dir, modeReleaseCell, verdict)
	_, err := readExperiments(dir)
	want := "(1 proposals decided, not measured of them continuations, over 12 accepted claims)"
	if err == nil || !strings.Contains(err.Error(), "repetition 1: fewer than one proposal per accepted claim: ") ||
		!strings.Contains(err.Error(), want) {
		t.Fatalf("the refusal does not name what it compared: %v", err)
	}
}

// One reading names every refused record, and every repetition refused in it:
// a campaign takes hours, so a report that stopped at the first would need
// another campaign to show the second.
func TestEveryRefusedRecordIsNamed(t *testing.T) {
	dir := t.TempDir()
	first, second := readModeVerdict(t, modeReleaseCell), readModeVerdict(t, modeReleaseCell)
	delete(modeRunOf(first, 0), "wallSeconds")
	modeRunOf(first, 2)["counts"].(map[string]any)["proposalsPerAcceptedClaim"] = 0.5
	second["experiment"] = "llvm"
	writeModeCell(t, dir, "modes-a-dispat-1", first)
	writeModeCell(t, dir, "modes-b-dispat-1", second)
	writeModeCell(t, dir, "modes-c-dispat-1", readModeVerdict(t, modeReleaseCell))
	writeCell(t, dir, "orphan-dispat", `{"tool": nope}`, "")
	campaign, err := readExperiments(dir)
	if err == nil || len(campaign.Cells) != 0 {
		t.Fatalf("refused records produced a campaign of %d cells", len(campaign.Cells))
	}
	text := err.Error()
	for _, want := range []string{"4 problems in 3 refused records:",
		"modes-a-dispat-1/verdict.json: mode compilation: repetition 1: a completed repetition has no finite positive window",
		"modes-a-dispat-1/verdict.json: mode hybrid: repetition 1: fewer than one proposal per accepted claim",
		"modes-b-dispat-1/verdict.json: a mode experiment requires", "orphan-dispat/verdict.json: "} {
		if !strings.Contains(filepath.ToSlash(text), want) {
			t.Errorf("the refusal does not name %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "modes-c-dispat-1") {
		t.Errorf("the refusal names a sound record:\n%s", text)
	}
}

// A rule every record breaks prints a bounded list and how many it left out.
func TestALongRefusalIsBounded(t *testing.T) {
	dir := t.TempDir()
	for index := range refusalListLimit + 3 {
		writeCell(t, dir, fmt.Sprintf("orphan-%03d", index), `{"tool": nope}`, "")
	}
	_, err := readExperiments(dir)
	if err == nil {
		t.Fatal("malformed records were accepted")
	}
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != refusalListLimit+2 || lines[len(lines)-1] != "  and 3 more" {
		t.Fatalf("the refusal has %d lines and ends in %q", len(lines), lines[len(lines)-1])
	}
}

func writeModeCell(t *testing.T, dir, cell string, verdict map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, cell), 0o755); err != nil {
		t.Fatal(err)
	}
	content, err := json.Marshal(verdict)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, cell, "verdict.json"), content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A dispat mode cell whose only repetition timed out is a record of that:
// it is read, rendered with no duration, and counted as zero of one trials.
func TestATimedOutModeCellIsARecord(t *testing.T) {
	campaign, err := readExperiments(modeFixtures)
	if err != nil {
		t.Fatal(err)
	}
	var timedOut Cell
	for _, cell := range campaign.Cells {
		if cell.ID == modeTimedOutCell {
			timedOut = cell
		}
	}
	if timedOut.Modes == nil || timedOut.Passed || timedOut.Modes.Status != modesFailedStatus {
		t.Fatalf("the timed-out cell is not a failed record: %+v", timedOut)
	}
	run := timedOut.Modes.Modes[0].Runs[0]
	if run.Status != modesTimeoutStatus || run.WallSeconds != nil || run.Reason == "" {
		t.Fatalf("the timed-out run carries a duration or lost its reason: %+v", run)
	}
	var plain strings.Builder
	out := bufio.NewWriter(&plain)
	writeModesPlain(out, timedOut)
	out.Flush()
	if !strings.Contains(plain.String(), "0 / 1 trials, window not measured, first build r1 not measured") {
		t.Fatalf("the plain rendering hides the timeout: %s", plain.String())
	}
}

func TestSpreadIsTheMedianAndRange(t *testing.T) {
	if newSpread(nil) != nil {
		t.Fatal("no samples made a spread")
	}
	spread := newSpread([]float64{9, 7, 8, 10})
	if spread.Median != 8.5 || spread.Min != 7 || spread.Max != 10 || spread.Samples != 4 {
		t.Fatalf("spread = %+v", spread)
	}
	if spreadSeconds(spread) != "8.500s [7.000–10.000] (n=4)" || spreadSeconds(newSpread([]float64{2})) != "2.000s (n=1)" {
		t.Fatalf("spread renders as %q", spreadSeconds(spread))
	}
}

// The first build start is listed per repetition: a bimodal start hidden
// behind a median of three would read as a property of the mode.
func TestFirstStartIsListedPerRepetition(t *testing.T) {
	early, late := 1.586, 4.695
	mode := ModeRecord{Mode: "compilation", Runs: []ModeRun{
		{Repetition: 3, FirstTaskStartSeconds: &late}, {Repetition: 1, FirstTaskStartSeconds: &early}, {Repetition: 2},
	}}
	if got := firstStartsOf(mode); got != "r1 1.586s, r2 not measured, r3 4.695s" {
		t.Fatalf("first starts = %q", got)
	}
}

// Turborepo runs the harness's static splits as Nx and Lerna do: its record
// reads and renders like theirs, and a dispat mode in it is refused.
func TestTurboRecordsReadAsTheHarnesssSplits(t *testing.T) {
	verdict := readModeVerdict(t, modeNxSplitCell)
	verdict["tool"] = "turbo"
	dir := t.TempDir()
	writeModeCell(t, dir, "modes-wide-turbo-a", verdict)
	campaign, err := readExperiments(dir)
	if err != nil {
		t.Fatal(err)
	}
	var markdown strings.Builder
	if err := writeExperimentsMarkdown(&markdown, campaign); err != nil {
		t.Fatal(err)
	}
	if want := "| wide | turbo | manual-split (the harness's fixed assignment"; !strings.Contains(markdown.String(), want) {
		t.Fatalf("the mode table does not carry %q:\n%s", want, markdown.String())
	}
	verdict["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["mode"] = "compilation"
	writeModeCell(t, dir, "modes-wide-turbo-a", verdict)
	if _, err := readExperiments(dir); err == nil || !strings.Contains(err.Error(), `turbo does not run in mode "compilation"`) {
		t.Fatalf("a dispat mode in a turbo record was not refused: %v", err)
	}
}

// A row names what started each task, so rows that ran the same command line
// are told apart from rows that ran each tool's cheapest start. A record
// written before runners were recorded reads as the tool's default; a runner
// the tool lacks, or the same mode and runner twice, is refused.
func TestRunnersAreReadLabelledAndChecked(t *testing.T) {
	release := readModeVerdict(t, modeReleaseCell)
	modes := release["modes"].(map[string]any)["modes"].([]any)
	modes[1].(map[string]any)["mode"] = "compilation"
	modes[1].(map[string]any)["runner"] = "npm"
	split := readModeVerdict(t, modeNxSplitCell)
	split["tool"] = "turbo"
	split["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["runner"] = "bun"
	dir := t.TempDir()
	writeModeCell(t, dir, modeReleaseCell, release)
	writeModeCell(t, dir, "modes-wide-turbo-a", split)
	campaign, err := readExperiments(dir)
	if err != nil {
		t.Fatal(err)
	}
	var markdown strings.Builder
	if err := writeExperimentsMarkdown(&markdown, campaign); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| release | dispat | compilation | the hold command, through sh -c (B: dispat's cheapest start) | dispat's mailbox inside the window | 1 / 1 |",
		"| release | dispat | compilation | npm run build (A: the same command line for every tool) | dispat's mailbox inside the window | 1 / 1 |",
		"| wide | turbo | manual-split (the harness's fixed assignment: no scheduling, transport or verification; a lower bound for this graph) | bun run build (B: Turborepo's cheapest start) |",
	} {
		if !strings.Contains(markdown.String(), want) {
			t.Errorf("the mode table does not carry %q:\n%s", want, markdown.String())
		}
	}
	for name, change := range map[string]func(map[string]any){
		"a runner the tool lacks": func(v map[string]any) {
			v["modes"].(map[string]any)["modes"].([]any)[1].(map[string]any)["runner"] = "bun"
		},
		"one mode and runner twice": func(v map[string]any) {
			v["modes"].(map[string]any)["modes"].([]any)[1].(map[string]any)["runner"] = "direct"
		},
	} {
		t.Run(name, func(t *testing.T) {
			verdict := readModeVerdict(t, modeReleaseCell)
			verdict["modes"].(map[string]any)["modes"].([]any)[1].(map[string]any)["mode"] = "compilation"
			change(verdict)
			dir := t.TempDir()
			writeModeCell(t, dir, modeReleaseCell, verdict)
			if _, err := readExperiments(dir); err == nil {
				t.Fatal("the impossible runner was accepted")
			}
		})
	}
}

// A row names how its source and outputs were delivered, so the remote-cache
// rows of reading C are told apart from the harness's split of the same
// mode and runner. A record written before deliveries were recorded reads as
// the delivery its tool and mode had; a remote cache for dispat or a local
// run, a delivery the tool lacks, or one row recorded twice is refused.
func TestDeliveriesAreReadLabelledAndChecked(t *testing.T) {
	split := readModeVerdict(t, modeNxSplitCell)
	split["tool"] = "turbo"
	modes := split["modes"].(map[string]any)["modes"].([]any)
	delivered := map[string]any{}
	content, err := json.Marshal(modes[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, &delivered); err != nil {
		t.Fatal(err)
	}
	modes[0].(map[string]any)["runner"] = "bun"
	delivered["runner"], delivered["delivery"] = "bun", "remote-cache"
	split["modes"].(map[string]any)["modes"] = append(modes, delivered)
	nx := readModeVerdict(t, modeNxSplitCell)
	nx["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["delivery"] = "remote-cache"
	dir := t.TempDir()
	writeModeCell(t, dir, "modes-wide-turbo-a", split)
	writeModeCell(t, dir, "modes-wide-nx-b", nx)
	campaign, err := readExperiments(dir)
	if err != nil {
		t.Fatal(err)
	}
	var markdown strings.Builder
	if err := writeExperimentsMarkdown(&markdown, campaign); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| bun run build (B: Turborepo's cheapest start) | the harness: executors cloned before the window, outputs copied to the first checkout after it | 1 / 1 |",
		"| bun run build | each executor clones inside the window; outputs through Turborepo's remote cache, restored by a run on the first checkout (C) | 1 / 1 |",
		"| npm run build | each executor clones inside the window; outputs through Nx's remote cache, restored by a run on the first checkout (C) | 1 / 1 |",
	} {
		if !strings.Contains(markdown.String(), want) {
			t.Errorf("the mode table does not carry %q:\n%s", want, markdown.String())
		}
	}
	for name, change := range map[string]func(map[string]any){
		"a remote cache for dispat": func(v map[string]any) {
			v["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["delivery"] = "remote-cache"
		},
		"a remote cache for a local run": func(v map[string]any) {
			record := v["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)
			record["mode"], record["delivery"] = "local", "remote-cache"
		},
		"the harness's copy for dispat": func(v map[string]any) {
			v["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["delivery"] = "harness"
		},
		"one mode, runner and delivery twice": func(v map[string]any) {
			records := v["modes"].(map[string]any)["modes"].([]any)
			records[1].(map[string]any)["mode"] = records[0].(map[string]any)["mode"]
			records[1].(map[string]any)["delivery"] = "mailbox"
		},
	} {
		t.Run(name, func(t *testing.T) {
			verdict := readModeVerdict(t, modeReleaseCell)
			change(verdict)
			dir := t.TempDir()
			writeModeCell(t, dir, modeReleaseCell, verdict)
			if _, err := readExperiments(dir); err == nil {
				t.Fatal("the impossible delivery was accepted")
			}
		})
	}
	t.Run("a mailbox for nx", func(t *testing.T) {
		verdict := readModeVerdict(t, modeNxSplitCell)
		verdict["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["delivery"] = "mailbox"
		dir := t.TempDir()
		writeModeCell(t, dir, modeNxSplitCell, verdict)
		if _, err := readExperiments(dir); err == nil {
			t.Fatal("a mailbox for nx was accepted")
		}
	})
}

// TestEvidenceRepetitionsAreCheckedAndKeptOutOfTheWindow: a record's untimed
// evidence repetitions are validated as repetitions are, a repeated or
// impossible one is refused, and none of them moves the window figure.
func TestEvidenceRepetitionsAreCheckedAndKeptOutOfTheWindow(t *testing.T) {
	withEvidence := func(t *testing.T, change func(evidence map[string]any)) map[string]any {
		t.Helper()
		verdict := readModeVerdict(t, modeReleaseCell)
		record := verdict["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)
		content, err := json.Marshal(record["runs"].([]any)[0])
		if err != nil {
			t.Fatal(err)
		}
		evidence := map[string]any{}
		if err := json.Unmarshal(content, &evidence); err != nil {
			t.Fatal(err)
		}
		evidence["wallSeconds"] = 99.0
		change(evidence)
		record["evidence"] = []any{evidence}
		return verdict
	}
	dir := t.TempDir()
	writeModeCell(t, dir, modeReleaseCell, withEvidence(t, func(map[string]any) {}))
	campaign, err := readExperiments(dir)
	if err != nil {
		t.Fatalf("a record with an evidence repetition was refused: %v", err)
	}
	var markdown strings.Builder
	if err := writeExperimentsMarkdown(&markdown, campaign); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(markdown.String(), "99.000s") {
		t.Errorf("the evidence repetition entered the window:\n%s", markdown.String())
	}
	for name, change := range map[string]func(map[string]any){
		"below the first":     func(evidence map[string]any) { evidence["repetition"] = 0 },
		"failed with no word": func(evidence map[string]any) { evidence["status"] = "failed" },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeModeCell(t, dir, modeReleaseCell, withEvidence(t, change))
			if _, err := readExperiments(dir); err == nil {
				t.Fatal("an impossible evidence repetition was accepted")
			}
		})
	}
	t.Run("an empty delivery reads as absent", func(t *testing.T) {
		verdict := readModeVerdict(t, modeReleaseCell)
		verdict["modes"].(map[string]any)["modes"].([]any)[0].(map[string]any)["delivery"] = ""
		dir := t.TempDir()
		writeModeCell(t, dir, modeReleaseCell, verdict)
		if _, err := readExperiments(dir); err != nil {
			t.Fatalf("an empty delivery was refused: %v", err)
		}
	})
}
