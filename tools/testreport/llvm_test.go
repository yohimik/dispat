package main

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
)

func llvmFixture() *LLVMBuild {
	seconds := 123.456
	return &LLVMBuild{LLVMVersion: "20.1.8", DistributedBuild: DistributedBuild{
		Status: buildCompletedStatus, Mode: "hybrid", Profile: "full",
		SourceRevision: strings.Repeat("a", 40), Topology: "two executor processes, one host", Cache: "cold",
		ExecutorCount: 2, JobsPerExecutor: 2, BuildTargets: []string{"all"}, Backends: []string{"X86", "AArch64"},
		Seconds: &seconds, Nodes: []string{"node-1", "node-2"},
		Artifacts: []LLVMArtifact{
			{Package: "x86", Path: "llvm-size", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "x86", Path: "llvm-cxxfilt", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "arm", Path: "llvm-size", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "arm", Path: "llvm-cxxfilt", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "x86", Path: "llc", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "x86", Path: "opt", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "x86", Path: "llvm-config", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "arm", Path: "llc", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "arm", Path: "opt", SHA256: strings.Repeat("b", 64), Bytes: 123},
			{Package: "arm", Path: "llvm-config", SHA256: strings.Repeat("b", 64), Bytes: 123},
		},
	}}
}

func TestLLVMMeasurementRequiresDistributedEvidence(t *testing.T) {
	if err := validateLLVM(llvmFixture()); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*LLVMBuild){
		func(record *LLVMBuild) { record.Seconds = nil },
		func(record *LLVMBuild) { record.Nodes[1] = record.Nodes[0] },
		func(record *LLVMBuild) { record.Artifacts = nil },
		func(record *LLVMBuild) { record.SourceRevision = "main" },
		func(record *LLVMBuild) { record.Artifacts[0].SHA256 = "not-a-digest" },
		func(record *LLVMBuild) { record.Status = buildBlockedStatus; record.Reason = "missing credentials" },
	} {
		record := llvmFixture()
		mutate(record)
		if err := validateLLVM(record); err == nil {
			t.Fatalf("accepted unsupported measurement: %+v", record)
		}
	}
}

func TestLLVMBlockedRowsNeverRenderZeroTimeOrSuccess(t *testing.T) {
	blocked := llvmFixture()
	blocked.Status, blocked.Reason, blocked.Seconds, blocked.Nodes, blocked.Artifacts = buildBlockedStatus, "missing cloud credentials", nil, nil, nil
	if err := validateLLVM(blocked); err != nil {
		t.Fatal(err)
	}
	cell := Cell{ID: "llvm-full-distributed-nx", Tool: "nx", LLVM: blocked}
	if holding([]Cell{cell, {Tool: "dispat", Passed: true, LLVM: llvmFixture()}}) != 0 {
		t.Fatal("LLVM availability or completion was counted as a release recovery expectation")
	}
	var output bytes.Buffer
	if err := writeExperimentsMarkdown(&output, Experiments{Cells: []Cell{cell}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "not measured") || !strings.Contains(output.String(), "blocked: missing cloud credentials") || strings.Contains(output.String(), "0.000s") {
		t.Fatalf("blocked tool was rendered as a timed result: %s", output.String())
	}
	if strings.Contains(output.String(), "| llvm-full-distributed-nx |") {
		t.Fatal("LLVM availability was included in the generic recovery expectations table")
	}
}

// The five LLVM smoke cells the candidate campaign recorded on the owner's
// Mac at main@5cd90742, one repetition each, before startup was recorded,
// plus a second hybrid repetition and a failed one added for this test.
func recordedSmokeBuilds() ([]string, []*DistributedBuild) {
	durations := []struct {
		tool, mode string
		seconds    float64
	}{{"lerna", "manual-split", 231.461986188}, {"nx", "manual-split", 233.517199316}, {"dispat", "compilation", 233.024264023},
		{"dispat", "interpretation", 229.250000645}, {"dispat", "hybrid", 238.105044525}, {"dispat", "hybrid", 236.0}}
	tools, results := []string{}, []*DistributedBuild{}
	for index, entry := range durations {
		seconds := entry.seconds
		result := &DistributedBuild{Status: buildCompletedStatus, Mode: entry.mode, Profile: buildSmokeProfile, Seconds: &seconds}
		if index == len(durations)-1 {
			ready, first := 1.1, 1.8
			result.Repetition = 2
			result.Startup = &BuildStartup{ExecutorsReadySeconds: &ready, FirstTaskStartSeconds: &first, Boundary: "test"}
		}
		tools, results = append(tools, entry.tool), append(results, result)
	}
	failed := &DistributedBuild{Status: buildFailedStatus, Reason: "executor stopped", Mode: "hybrid", Profile: buildSmokeProfile, Repetition: 3}
	return append(tools, "dispat"), append(results, failed)
}

func TestBuildSummaryCountsRepetitionsAndNeverTimesAFailure(t *testing.T) {
	tools, results := recordedSmokeBuilds()
	summaries := summarizeBuilds(tools, results)
	if len(summaries) != 5 {
		t.Fatalf("got %d groups, want one per tool and mode", len(summaries))
	}
	hybrid := summaries[4]
	if hybrid.Mode != "hybrid" || hybrid.Trials != 3 || hybrid.Completed != 2 || hybrid.Seconds.Samples != 2 ||
		hybrid.Seconds.Min != 236 || hybrid.Seconds.Max != 238.105044525 || hybrid.FirstTaskStart.Samples != 1 {
		t.Fatalf("hybrid summary = %+v", hybrid)
	}
	var markdown strings.Builder
	out := bufio.NewWriter(&markdown)
	writeBuildSummaryMarkdown(out, "LLVM", tools, results)
	out.Flush()
	for _, want := range []string{
		"| dispat | hybrid | smoke | 2 / 3 | 237.053s [236.000–238.105] (n=2) | 1.100s (n=1) | 1.800s (n=1) |",
		"| nx | manual-split (the harness's fixed assignment: no scheduling, transport or verification; a lower bound for this graph) | smoke | 1 / 1 | 233.517s (n=1) | not measured | not measured |",
	} {
		if !strings.Contains(markdown.String(), want) {
			t.Errorf("the summary does not carry %q:\n%s", want, markdown.String())
		}
	}
}

// Turborepo's split is a tool and mode of its own in the summary, beside Nx's
// and Lerna's, and never folded into either.
func TestBuildSummaryKeepsTurborepoSplitApart(t *testing.T) {
	turbo, nx := 241.5, 233.5
	tools := []string{"nx", "turbo"}
	results := []*DistributedBuild{
		{Status: buildCompletedStatus, Mode: "manual-split", Profile: buildSmokeProfile, Seconds: &nx},
		{Status: buildCompletedStatus, Mode: "manual-split", Profile: buildSmokeProfile, Seconds: &turbo},
	}
	var markdown strings.Builder
	out := bufio.NewWriter(&markdown)
	writeBuildSummaryMarkdown(out, "LLVM", tools, results)
	out.Flush()
	want := "| turbo | manual-split (the harness's fixed assignment: no scheduling, transport or verification; a lower bound for this graph) | smoke | 1 / 1 | 241.500s (n=1) |"
	if !strings.Contains(markdown.String(), want) {
		t.Fatalf("the summary does not carry %q:\n%s", want, markdown.String())
	}
}

func TestBuildStartupOutsideItsWindowIsRefused(t *testing.T) {
	inside, outside, negative := 1.0, 300.0, -1.0
	for name, startup := range map[string]*BuildStartup{
		"no boundary":           {ExecutorsReadySeconds: &inside},
		"after the window":      {FirstTaskStartSeconds: &outside, ExecutorsReadySeconds: &inside, Boundary: "b"},
		"before the window":     {ExecutorsReadySeconds: &negative, Boundary: "b"},
		"readiness unexplained": {FirstTaskStartSeconds: &inside, Boundary: "b"},
	} {
		if validateBuildStartup(startup, 233) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if validateBuildStartup(&BuildStartup{FirstTaskStartSeconds: &inside, Reason: "manual split", Boundary: "b"}, 233) != nil {
		t.Error("a manual split's explained absence of readiness was refused")
	}
}
