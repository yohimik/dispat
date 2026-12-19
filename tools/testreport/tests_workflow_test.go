// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	testsWorkflowPath               = "../../.github/workflows/tests.yml"
	testsWorkflowModesJob           = "mode-experiments"
	testsWorkflowLaneJob            = "test-lane"
	testsWorkflowAggregateJob       = "test"
	testsWorkflowModesCommand       = "dispat exec candidate-modes --for pkg:experiments --in pkg:experiments"
	testsWorkflowSelection          = `dispat if --changed --since "$(sh scripts/ci-base.sh)"`
	testsWorkflowModesResult        = "${{ needs['mode-experiments'].result }}"
	testsWorkflowParallelError      = "the candidate mode campaign must be a job of its own beside the test lanes, not a lane or a step of one"
	testsWorkflowSelectionError     = "the mode campaign must run the candidate on this checkout under the lanes' CI window"
	testsWorkflowAggregateError     = "the aggregate Tests job must require the mode campaign as it requires the lanes"
	testsWorkflowCandidateArtifact  = "EXPERIMENTS_DISPAT_ARTIFACT"
	testsWorkflowCandidateBinary    = "${{ runner.temp }}/dispat-fresh/dispat"
	testsWorkflowCandidateIdentity  = "EXPERIMENTS_DISPAT_ID"
	testsWorkflowModesEvidenceName  = "EXPERIMENTS_EVIDENCE"
	isTestsWorkflowRequirementFound = true
	testsWorkflowChainJob           = "chain-tests"
	testsWorkflowChainCommand       = "dispat exec chain-tests"
	testsWorkflowChainResult        = "${{ needs['chain-tests'].result }}"
	testsWorkflowChainParallelError = "the local-chain tests must be a job of their own beside the test lanes, not a lane or a step of one"
	testsWorkflowChainSelectError   = "the local-chain tests must run under the lanes' CI window"
	testsWorkflowChainRequiredError = "the aggregate Tests job must require the local-chain tests as it requires the lanes"
)

// TestTestsWorkflowRunsTheModeCampaignBesideTheLanes pins the owner's layout
// of the tests workflow: the candidate mode campaign is a parallel job, it
// selects by the same CI window as the lanes, and the aggregate job fails
// when it does.
func TestTestsWorkflowRunsTheModeCampaignBesideTheLanes(t *testing.T) {
	content, err := os.ReadFile(testsWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var workflow releaseWorkflowDefinition
	if err := yaml.Unmarshal(content, &workflow); err != nil {
		t.Fatal(err)
	}
	modes, isPresent := workflow.Jobs[testsWorkflowModesJob]
	if !isPresent || len(releaseWorkflowDependencies(t, modes)) != releaseWorkflowNoDependencyCount {
		t.Fatal(testsWorkflowParallelError)
	}
	for _, step := range workflow.Jobs[testsWorkflowLaneJob].Steps {
		if strings.Contains(step.Run, testsWorkflowModesCommand) {
			t.Fatal(testsWorkflowParallelError)
		}
	}
	isSelected := false
	for _, step := range modes.Steps {
		if !strings.Contains(step.Run, testsWorkflowModesCommand) {
			continue
		}
		if !strings.Contains(step.Run, testsWorkflowSelection) || step.ContinueOnError ||
			step.Env[testsWorkflowCandidateArtifact] != testsWorkflowCandidateBinary ||
			step.Env[testsWorkflowCandidateIdentity] == releaseWorkflowEmptyValue ||
			step.Env[testsWorkflowModesEvidenceName] == releaseWorkflowEmptyValue {
			t.Fatal(testsWorkflowSelectionError)
		}
		isSelected = isTestsWorkflowRequirementFound
	}
	if !isSelected {
		t.Fatal(testsWorkflowSelectionError)
	}
	aggregate := workflow.Jobs[testsWorkflowAggregateJob]
	dependencies := releaseWorkflowDependencies(t, aggregate)
	isRequired := false
	for _, step := range aggregate.Steps {
		for _, value := range step.Env {
			isRequired = isRequired || value == testsWorkflowModesResult
		}
	}
	if !slices.Contains(dependencies, testsWorkflowModesJob) || !slices.Contains(dependencies, testsWorkflowLaneJob) || !isRequired {
		t.Fatal(testsWorkflowAggregateError)
	}
}

// TestTestsWorkflowRunsTheLocalChainTestsBesideTheLanes pins the local-chain
// gate the same way: a parallel job selected by the lanes' CI window, whose
// failure fails the aggregate job.
func TestTestsWorkflowRunsTheLocalChainTestsBesideTheLanes(t *testing.T) {
	content, err := os.ReadFile(testsWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var workflow releaseWorkflowDefinition
	if err := yaml.Unmarshal(content, &workflow); err != nil {
		t.Fatal(err)
	}
	chain, isPresent := workflow.Jobs[testsWorkflowChainJob]
	if !isPresent || len(releaseWorkflowDependencies(t, chain)) != releaseWorkflowNoDependencyCount {
		t.Fatal(testsWorkflowChainParallelError)
	}
	for _, step := range workflow.Jobs[testsWorkflowLaneJob].Steps {
		if strings.Contains(step.Run, testsWorkflowChainCommand) {
			t.Fatal(testsWorkflowChainParallelError)
		}
	}
	isSelected := false
	for _, step := range chain.Steps {
		if !strings.Contains(step.Run, testsWorkflowChainCommand) {
			continue
		}
		if !strings.Contains(step.Run, testsWorkflowSelection) || step.ContinueOnError {
			t.Fatal(testsWorkflowChainSelectError)
		}
		isSelected = isTestsWorkflowRequirementFound
	}
	if !isSelected {
		t.Fatal(testsWorkflowChainSelectError)
	}
	aggregate := workflow.Jobs[testsWorkflowAggregateJob]
	isRequired := false
	for _, step := range aggregate.Steps {
		for _, value := range step.Env {
			isRequired = isRequired || value == testsWorkflowChainResult
		}
	}
	if !slices.Contains(releaseWorkflowDependencies(t, aggregate), testsWorkflowChainJob) || !isRequired {
		t.Fatal(testsWorkflowChainRequiredError)
	}
}
