package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A timed repetition runs dispat as every other tool runs: at its default
// level, untraced. Only an evidence repetition asks for debug lines and Git
// traces, and only dispat's rows run one.
func TestOnlyEvidenceRepetitionsRunDispatAtDebugWithGitTracing(t *testing.T) {
	cell, _ := describeModesCell(wideCellName)
	fixture := modesFixture{Root: t.TempDir()}
	for _, isEvidence := range []bool{false, true} {
		execution := modesExecution{Fixture: fixture, Request: modesRepetition{IsEvidence: isEvidence,
			Settings: modesOptions{Cell: cell, ReturnEndpoint: defaultModesReturnEndpoint}, Row: modesRow{Mode: compilationMode, Runner: directRunner}}}
		args := strings.Join(coordinatorArgs(execution), " ")
		trace := traceEnvironment(execution, coordinatorRole)
		if isDebug := strings.Contains(args, "--log-level debug"); isDebug != isEvidence {
			t.Errorf("evidence %v: the coordinator runs %q", isEvidence, args)
		}
		if !strings.Contains(args, "--log-format json") {
			t.Errorf("evidence %v: the coordinator's lines are not JSON: %q", isEvidence, args)
		}
		if isTraced := len(trace) == 1 && strings.HasPrefix(trace[0], "GIT_TRACE2_EVENT="); isTraced != isEvidence || (!isEvidence && len(trace) != 0) {
			t.Errorf("evidence %v: the trace environment is %q", isEvidence, trace)
		}
	}
	if evidenceRepetitionsOf(dispatTool) != modesEvidenceRepetitions {
		t.Error("dispat's rows run no evidence repetition")
	}
	for _, tool := range []string{nxTool, lernaTool, turboTool, changesetsTool} {
		if evidenceRepetitionsOf(tool) != 0 {
			t.Errorf("%s runs an evidence repetition it has no use for", tool)
		}
	}
}

// The summary's time figures are the timed repetitions' alone; its counted
// columns are the evidence repetitions' where the row has them, and a record
// without any keeps reading them from the timed ones.
func TestEvidenceRepetitionsCarryTheCountsAndNoTime(t *testing.T) {
	timed := []modeRun{completedRun(3, "plan", 0), completedRun(4, "plan", 0), completedRun(5, "plan", 0)}
	for index := range timed {
		timed[index].Repetition = index + 1
		timed[index].Counts.GitProcessesPerTask = map[string]float64{}
	}
	proposals := 1.5
	traced := completedRun(9, "plan", 0)
	traced.Counts.GitProcessesPerTask = map[string]float64{coordinatorRole: 7}
	traced.Counts.ProposalsPerClaim = &proposals
	summary := summarizeRecord(modeRecord{Mode: compilationMode, Runs: timed, Evidence: []modeRun{traced}})
	if summary.Samples != len(timed) || summary.WallSeconds == nil || summary.WallSeconds.Median != 4 || summary.WallSeconds.Maximum != 5 {
		t.Fatalf("the evidence repetition entered the time figures: %+v", summary.WallSeconds)
	}
	if summary.CoordinatorGitPerTask == nil || summary.CoordinatorGitPerTask.Median != 7 || summary.ProposalsPerClaim == nil || summary.ProposalsPerClaim.Median != proposals {
		t.Fatalf("the counted columns are not the evidence repetition's: %+v", summary)
	}
	older := summarizeRecord(modeRecord{Mode: compilationMode, Runs: timed})
	if older.CoordinatorGitPerTask != nil || older.EffectCommandBytes == nil || older.EffectCommandBytes.Samples != len(timed) {
		t.Fatalf("a record without evidence repetitions did not keep its own counts: %+v", older)
	}
	nodes := map[string]bool{modesNodeNamePrefix + "1": true}
	failed := modeRun{Repetition: 1, Status: failedStatus, Reason: "stalled"}
	cell, _ := describeModesCell(wideCellName)
	result := modesResult{RepetitionsPlanned: len(timed), Modes: []modeRecord{{Mode: compilationMode, Runs: timed, Evidence: []modeRun{failed}}}}
	if areChecksHeld(modesChecks(cell, dispatTool, result)) || !areRunsComplete(timed, nodes) {
		t.Fatal("a failed evidence repetition passed the cell")
	}
}

// A timed repetition is untraced, so it has no Git process counts and still
// measures; an evidence repetition without them is refused.
func TestOnlyAnEvidenceRepetitionNeedsGitProcessCounts(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{refsBeforeFileName, refsAfterFileName} {
		if err := os.WriteFile(filepath.Join(directory, name), nil, fileMode); err != nil {
			t.Fatal(err)
		}
	}
	window := modesWindow{Nodes: []string{modesNodeNamePrefix + "1"}}
	counts, err := readModeCounts(directory, window, 1, false)
	if err != nil || len(counts.GitProcesses) != 0 {
		t.Fatalf("an untraced timed repetition was refused or counted Git: %+v, %v", counts, err)
	}
	if _, err := readModeCounts(directory, window, 1, true); err == nil {
		t.Fatal("an evidence repetition without Git process counts was read")
	}
}
