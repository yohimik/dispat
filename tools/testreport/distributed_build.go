package main

import (
	"bufio"
	"fmt"
	"math"
	"regexp"
)

const (
	buildCompletedStatus   = "completed"
	buildFailedStatus      = "failed"
	buildBlockedStatus     = "blocked"
	buildUnsupportedStatus = "unsupported"
	buildExecutorCount     = 2
	buildNotMeasuredText   = "not measured"
	buildFullProfile       = "full"
	buildSmokeProfile      = "smoke"
)

var buildRevisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var buildDigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// DistributedBuild retains the common provenance and outcome of a two-executor build.
type DistributedBuild struct {
	Status          string            `json:"status"`
	Reason          string            `json:"reason,omitempty"`
	Mode            string            `json:"mode"`
	Profile         string            `json:"profile"`
	SourceRevision  string            `json:"sourceRevision"`
	Topology        string            `json:"topology"`
	ExecutorCount   int               `json:"executorCount"`
	JobsPerExecutor int               `json:"jobsPerExecutor"`
	TimeoutSeconds  *float64          `json:"timeoutSeconds,omitempty"`
	BuildTargets    []string          `json:"buildTargets"`
	Backends        []string          `json:"backends"`
	Cache           string            `json:"cache"`
	Seconds         *float64          `json:"seconds,omitempty"`
	Repetition      int               `json:"repetition,omitempty"`
	Startup         *BuildStartup     `json:"startup,omitempty"`
	Nodes           []string          `json:"nodes"`
	Artifacts       []BuildArtifact   `json:"artifacts"`
	Platform        string            `json:"platform,omitempty"`
	ToolVersions    map[string]string `json:"toolVersions,omitempty"`
	BinaryID        string            `json:"binaryId,omitempty"`
	BinarySHA256    string            `json:"binarySha256,omitempty"`
}

// BuildStartup splits what a build cell's window holds before its first
// build: executor startup and readiness, then scheduling to the first task
// start, both as seconds after the window opened. Absent from every record
// written before the harness measured it.
type BuildStartup struct {
	ExecutorsReadySeconds *float64 `json:"executorsReadySeconds,omitempty"`
	FirstTaskStartSeconds *float64 `json:"firstTaskStartSeconds,omitempty"`
	Reason                string   `json:"reason,omitempty"`
	Boundary              string   `json:"boundary"`
}

// BuildArtifact identifies a returned file verified by the coordinator.
type BuildArtifact struct {
	Package string `json:"package"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Bytes   int64  `json:"bytes"`
}

func validateDistributedBuild(result *DistributedBuild, workload string) (map[string]map[string]BuildArtifact, error) {
	if !buildRevisionPattern.MatchString(result.SourceRevision) || result.Topology == "" || result.Cache == "" {
		return nil, fmt.Errorf("%s build source, topology or cache policy is missing or invalid", workload)
	}
	if result.BinarySHA256 != "" && !buildDigestPattern.MatchString(result.BinarySHA256) {
		return nil, fmt.Errorf("%s experiment Dispat binary SHA-256 is invalid", workload)
	}
	if result.TimeoutSeconds != nil && !isPositiveBuildDuration(*result.TimeoutSeconds) {
		return nil, fmt.Errorf("%s experiment timeout must be a finite positive number when recorded", workload)
	}
	if result.Repetition < 0 {
		return nil, fmt.Errorf("%s build repetition %d is negative", workload, result.Repetition)
	}
	if result.ExecutorCount != buildExecutorCount || result.JobsPerExecutor < 1 || len(result.BuildTargets) == 0 || len(result.Backends) != buildExecutorCount {
		return nil, fmt.Errorf("%s build workload or executor budget is invalid", workload)
	}
	if result.Profile != buildFullProfile && result.Profile != buildSmokeProfile {
		return nil, fmt.Errorf("%s profile %q is invalid", workload, result.Profile)
	}
	if result.Mode != "compilation" && result.Mode != "interpretation" && result.Mode != "hybrid" && result.Mode != "distributed" && result.Mode != "manual-split" {
		return nil, fmt.Errorf("%s distribution mode %q is invalid", workload, result.Mode)
	}
	switch result.Status {
	case buildCompletedStatus:
		if result.Seconds == nil || !isPositiveBuildDuration(*result.Seconds) {
			return nil, fmt.Errorf("completed %s build has no finite positive duration", workload)
		}
		if len(result.Nodes) != buildExecutorCount || result.Nodes[0] == "" || result.Nodes[0] == result.Nodes[1] || result.Nodes[1] == "" {
			return nil, fmt.Errorf("completed %s build lacks two distinct executors", workload)
		}
		if err := validateBuildStartup(result.Startup, *result.Seconds); err != nil {
			return nil, fmt.Errorf("%s build startup: %w", workload, err)
		}
	case buildFailedStatus, buildBlockedStatus, buildUnsupportedStatus:
		if result.Reason == "" || result.Seconds != nil || result.Startup != nil {
			return nil, fmt.Errorf("unmeasured %s build must explain its status and omit the duration and startup", workload)
		}
	default:
		return nil, fmt.Errorf("%s build status %q is invalid", workload, result.Status)
	}
	packages := map[string]map[string]BuildArtifact{}
	for _, item := range result.Artifacts {
		if item.Package == "" || item.Path == "" || item.Bytes <= 0 || !buildDigestPattern.MatchString(item.SHA256) {
			return nil, fmt.Errorf("%s artifact %q has invalid identity, size or SHA-256", workload, item.Path)
		}
		if packages[item.Package] == nil {
			packages[item.Package] = map[string]BuildArtifact{}
		}
		if _, exists := packages[item.Package][item.Path]; exists {
			return nil, fmt.Errorf("%s artifact %s/%s is duplicated", workload, item.Package, item.Path)
		}
		packages[item.Package][item.Path] = item
	}
	return packages, nil
}

func isPositiveBuildDuration(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func buildOutcome(result *DistributedBuild) string {
	if result.Reason != "" {
		return result.Status + ": " + result.Reason
	}
	return result.Status
}

func buildSeconds(result *DistributedBuild) string {
	if result.Seconds == nil {
		return buildNotMeasuredText
	}
	return seconds(*result.Seconds)
}

// validateBuildStartup refuses offsets outside the window they are offsets
// in, and a missing readiness without its reason.
func validateBuildStartup(startup *BuildStartup, window float64) error {
	if startup == nil {
		return nil
	}
	if startup.Boundary == "" {
		return fmt.Errorf("startup has no boundary")
	}
	for _, offset := range []*float64{startup.ExecutorsReadySeconds, startup.FirstTaskStartSeconds} {
		if offset != nil && (math.IsNaN(*offset) || *offset < 0 || *offset > window) {
			return fmt.Errorf("startup offset %v lies outside the window of %v", *offset, window)
		}
	}
	if startup.ExecutorsReadySeconds == nil && startup.Reason == "" {
		return fmt.Errorf("startup records no executor readiness and no reason")
	}
	return nil
}

// buildRepetition is a record's repetition; records written before the
// harness numbered repetitions were each its only one.
func buildRepetition(result *DistributedBuild) int {
	if result.Repetition == 0 {
		return 1
	}
	return result.Repetition
}

func buildStartupOffset(value *float64) string {
	if value == nil {
		return buildNotMeasuredText
	}
	return seconds(*value)
}

// buildModeLabel names the harness's own assignment for what it is, so it is
// never read as a scheduler competing with dispat's.
func buildModeLabel(mode string) string {
	if mode == "manual-split" {
		return "manual-split (the harness's fixed assignment: no scheduling, transport or verification; a lower bound for this graph)"
	}
	return mode
}

// buildSummary is one tool and mode of one workload over its repetitions.
type buildSummary struct {
	Tool, Mode, Profile string
	Trials, Completed   int
	Seconds             *Spread
	FirstTaskStart      *Spread
	ExecutorsReady      *Spread
}

// summarizeBuilds groups records by tool, mode and profile, in the order
// they first appear, and summarizes only completed records: a failed,
// blocked or unsupported trial counts as a trial with no duration.
func summarizeBuilds(tools []string, results []*DistributedBuild) []buildSummary {
	order := []string{}
	groups := map[string]*buildSummary{}
	values := map[string][3][]float64{}
	for index, result := range results {
		key := tools[index] + "\x00" + result.Mode + "\x00" + result.Profile
		if groups[key] == nil {
			order = append(order, key)
			groups[key] = &buildSummary{Tool: tools[index], Mode: result.Mode, Profile: result.Profile}
		}
		group := groups[key]
		group.Trials++
		if result.Status != buildCompletedStatus || result.Seconds == nil {
			continue
		}
		group.Completed++
		collected := values[key]
		collected[0] = append(collected[0], *result.Seconds)
		if result.Startup != nil {
			collected[1] = appendBuildOffset(collected[1], result.Startup.FirstTaskStartSeconds)
			collected[2] = appendBuildOffset(collected[2], result.Startup.ExecutorsReadySeconds)
		}
		values[key] = collected
	}
	summaries := []buildSummary{}
	for _, key := range order {
		group := groups[key]
		group.Seconds, group.FirstTaskStart, group.ExecutorsReady = newSpread(values[key][0]), newSpread(values[key][1]), newSpread(values[key][2])
		summaries = append(summaries, *group)
	}
	return summaries
}

func appendBuildOffset(values []float64, value *float64) []float64 {
	if value == nil {
		return values
	}
	return append(values, *value)
}

func writeBuildSummaryMarkdown(out *bufio.Writer, workload string, tools []string, results []*DistributedBuild) {
	summaries := summarizeBuilds(tools, results)
	if len(summaries) == 0 {
		return
	}
	fmt.Fprintf(out, "\n| %s summary | mode | profile | completed / trials | elapsed, median [min–max] | executors ready | first task start |\n", workload)
	fmt.Fprintln(out, "|---|---|---|---|---|---|---|")
	for _, summary := range summaries {
		fmt.Fprintf(out, "| %s | %s | %s | %d / %d | %s | %s | %s |\n", escapePipes(summary.Tool), escapePipes(buildModeLabel(summary.Mode)),
			escapePipes(summary.Profile), summary.Completed, summary.Trials, spreadSeconds(summary.Seconds),
			spreadSeconds(summary.ExecutorsReady), spreadSeconds(summary.FirstTaskStart))
	}
}
