package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const (
	historyFixtureCheckout          = "1111111111111111111111111111111111111111"
	historyFixtureParent            = "2222222222222222222222222222222222222222"
	historyFixtureGrandparent       = "3333333333333333333333333333333333333333"
	historyFixtureGreatGrandparent  = "4444444444444444444444444444444444444444"
	historyFixtureRevisionFormat    = "%040x"
	historyFixtureObjectFormat      = "%040x"
	historyFixtureBaseVariant       = 1
	historyFixtureChangedVariant    = 2
	historyFixtureEntryFormat       = "100644 blob %s\t%s\x00"
	historyFixtureChangedPathIndex  = 0
	historyFixtureRevisionSeparator = "\n"
	historyFixtureShallowAnswer     = "true\n"
	historyFixtureCompleteAnswer    = "false\n"
	historyFixtureUnknownAnswer     = "maybe\n"
	historyFixtureMalformedListing  = "100644 blob\x00"
	historyFixturePathlessListing   = "100644 blob abc\t\x00"
	historyFixtureMetadataListing   = "100644 abc\tservices/dispat/main.go\x00"
	historyFixtureUppercaseRevision = "ABCDEFABCDEFABCDEFABCDEFABCDEFABCDEFABCD"
	historyFixtureUnknownCommand    = "unexpected git command %v"
	historyFixtureNullByte          = '\x00'
	historyFixtureGitErrorText      = "fixture git failure"
	historyFixtureLLVMRunBase       = 500
	historyFixtureKernelRunBase     = 600
	historyFixtureRunStride         = 10
	historyFixtureNoRunID           = 0
	historyFixtureDebugPrefix       = "debug: "
	historyFixtureSkippedMarker     = "skipped"
	historyFixtureRootMarker        = "root commit"
	historyFixtureChangeMarker      = "the measured inputs change at"

	historySelectedRevisionErrorFormat  = "selected revision %q, want %q (error %v)"
	historyExaminedErrorFormat          = "examined %d of %d equivalent revisions, want %d of %d"
	historyUnexpectedRequestErrorFormat = "selection queried revision %s beyond the evidence it may use: %v"
	historyErrorKindErrorFormat         = "error %v, want missing pair %t, bound %t"
	historyMissingSkipLogErrorFormat    = "debug log omits skipped candidates: %q"
	historyQuietLogErrorFormat          = "debug lines were written without RUNNER_DEBUG: %q"
	historyWalkErrorFormat              = "walk = %+v, %v; want %d revisions, differing %q, bound %t"
	historyFailureErrorFormat           = "history failure %v does not name %q"
	historyBudgetErrorMessage           = "metadata budget admitted more than its bound"
	historyDiagnosticsErrorMessage      = "git diagnostics were not bounded or stalled the writer"
	historyOutputLimitErrorMessage      = "git output exceeded its bound"
	historyGitRunnerErrorFormat         = "git runner error %v does not keep the cause %v"
	historyLogWriteErrorMessage         = "a failing debug writer was ignored"

	historyCaseExactCheckout     = "exact checkout chosen"
	historyCaseEquivalentParent  = "equivalent ancestor chosen"
	historyCaseSingleWorkload    = "single workload candidate skipped"
	historyCaseStopsAtChange     = "walk stops at first change"
	historyCaseInvalidEvidence   = "invalid evidence fails closed"
	historyCaseRootWithoutPair   = "root reached without pair"
	historyCaseRootCheckout      = "checkout is the root commit"
	historyCaseShallow           = "shallow"
	historyCaseUnknownShallow    = "unknown shallow answer"
	historyCaseShallowFailure    = "shallow check failure"
	historyCaseMissingHistory    = "missing history"
	historyCaseForeignHead       = "history starts elsewhere"
	historyCaseMalformedRevision = "malformed revision"
	historyCaseListingFailure    = "listing failure"
	historyCaseMalformedListing  = "malformed listing"
	historyCasePathlessListing   = "listing without path"
	historyCaseMetadataListing   = "listing without type"
	historyCaseMissingRoot       = "manifest root missing at checkout"
	historyCaseAncestorFailure   = "ancestor listing failure"
)

type campaignHistoryFixture struct {
	Revisions []string
	Variants  map[string]int
	Listings  map[string][]byte
	Failures  map[string]error
	Shallow   []byte
	Calls     [][]string
}

type campaignRevisionCampaigns struct {
	Revision    string
	LLVMRunID   int64
	KernelRunID int64
}

type campaignCandidateCase struct {
	Name              string
	Variants          []int
	Campaigns         []campaignRevisionCampaigns
	Mutate            func(*testing.T, *campaignSelectionFixture)
	SelectedRevision  string
	ExaminedCount     int
	EquivalentCount   int
	IsPairMissing     bool
	UnqueriedRevision string
}

func newCampaignHistoryFixture(revisions []string, variants []int) *campaignHistoryFixture {
	fixture := &campaignHistoryFixture{Revisions: revisions, Variants: make(map[string]int), Listings: make(map[string][]byte),
		Failures: make(map[string]error), Shallow: []byte(historyFixtureCompleteAnswer)}
	for i, revision := range revisions {
		fixture.Variants[revision] = variants[i]
		fixture.Listings[revision] = makeMeasuredListing(variants[i])
	}
	return fixture
}

func makeMeasuredListing(variant int) []byte {
	listing := bytes.Buffer{}
	for i, filePath := range newCampaignInputManifest().RequiredPaths {
		object := fmt.Sprintf(historyFixtureObjectFormat, historyFixtureBaseVariant)
		if i == historyFixtureChangedPathIndex {
			object = fmt.Sprintf(historyFixtureObjectFormat, variant)
		}
		fmt.Fprintf(&listing, historyFixtureEntryFormat, object, filePath)
	}
	return listing.Bytes()
}

func makeHistoryRevision(index int) string {
	return fmt.Sprintf(historyFixtureRevisionFormat, index+historyFixtureBaseVariant)
}

func (fixture *campaignHistoryFixture) run(ctx context.Context, arguments []string) ([]byte, error) {
	fixture.Calls = append(fixture.Calls, arguments)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	command := arguments[campaignCheckoutRevisionIndex]
	if err, exists := fixture.Failures[command]; exists {
		return nil, err
	}
	switch command {
	case campaignGitShallowCheckArgument:
		return fixture.Shallow, nil
	case campaignGitRevisionListCommand:
		count := min(len(fixture.Revisions), campaignHistoryProbeCount)
		return []byte(strings.Join(fixture.Revisions[:count], historyFixtureRevisionSeparator) + historyFixtureRevisionSeparator), nil
	case campaignGitTreeListCommand:
		revision := arguments[slices.Index(arguments, campaignGitPathSeparatorArgument)-campaignSingleRevisionCount]
		if err, exists := fixture.Failures[revision]; exists {
			return nil, err
		}
		return fixture.Listings[revision], nil
	}
	return nil, fmt.Errorf(historyFixtureUnknownCommand, arguments)
}

func (fixture *campaignSelectionFixture) setRevisionCampaigns(t *testing.T, campaigns campaignRevisionCampaigns) {
	t.Helper()
	fixture.Selector.Source.Revision = campaigns.Revision
	runs := []campaignWorkflowRun{}
	for _, workload := range []struct {
		RunID  int64
		Prefix string
	}{{campaigns.LLVMRunID, campaignLLVMArtifactPrefix}, {campaigns.KernelRunID, campaignKernelArtifactPrefix}} {
		if workload.RunID == historyFixtureNoRunID {
			continue
		}
		run := fixture.makeRun(workload.RunID)
		runs = append(runs, run)
		fixture.setArtifacts(t, run, []campaignWorkflowArtifact{fixture.makeArtifact(run, workload.Prefix)})
		fixture.setAttempt(t, run, run)
	}
	fixture.setRuns(t, runs)
}

func makeCompleteCampaigns(revision string, index int64) campaignRevisionCampaigns {
	return campaignRevisionCampaigns{Revision: revision, LLVMRunID: historyFixtureLLVMRunBase + index*historyFixtureRunStride,
		KernelRunID: historyFixtureKernelRunBase + index*historyFixtureRunStride}
}

func (fixture *campaignSelectionFixture) hasQueriedRevision(revision string) bool {
	return slices.ContainsFunc(fixture.Requests, func(endpoint string) bool { return strings.Contains(endpoint, revision) })
}

func listCampaignCandidateCases() []campaignCandidateCase {
	revisions := []string{historyFixtureCheckout, historyFixtureParent, historyFixtureGrandparent, historyFixtureGreatGrandparent}
	return []campaignCandidateCase{
		{Name: historyCaseExactCheckout, Variants: []int{historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureBaseVariant},
			Campaigns:        []campaignRevisionCampaigns{makeCompleteCampaigns(revisions[0], 0), makeCompleteCampaigns(revisions[1], 1)},
			SelectedRevision: historyFixtureCheckout, ExaminedCount: 1, EquivalentCount: 4, UnqueriedRevision: historyFixtureParent},
		{Name: historyCaseEquivalentParent, Variants: []int{historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureChangedVariant, historyFixtureChangedVariant},
			Campaigns:        []campaignRevisionCampaigns{{Revision: revisions[0]}, makeCompleteCampaigns(revisions[1], 1)},
			SelectedRevision: historyFixtureParent, ExaminedCount: 2, EquivalentCount: 2, UnqueriedRevision: historyFixtureGrandparent},
		{Name: historyCaseSingleWorkload, Variants: []int{historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureChangedVariant},
			Campaigns: []campaignRevisionCampaigns{{Revision: revisions[0]},
				{Revision: revisions[1], LLVMRunID: historyFixtureLLVMRunBase + historyFixtureRunStride*3}, makeCompleteCampaigns(revisions[2], 2)},
			SelectedRevision: historyFixtureGrandparent, ExaminedCount: 3, EquivalentCount: 3, UnqueriedRevision: historyFixtureGreatGrandparent},
		{Name: historyCaseStopsAtChange, Variants: []int{historyFixtureBaseVariant, historyFixtureChangedVariant, historyFixtureBaseVariant, historyFixtureBaseVariant},
			Campaigns:     []campaignRevisionCampaigns{{Revision: revisions[0]}, makeCompleteCampaigns(revisions[1], 1), makeCompleteCampaigns(revisions[2], 2)},
			ExaminedCount: 1, EquivalentCount: 1, IsPairMissing: true, UnqueriedRevision: historyFixtureParent},
		{Name: historyCaseInvalidEvidence, Variants: []int{historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureBaseVariant},
			Campaigns: []campaignRevisionCampaigns{makeCompleteCampaigns(revisions[0], 0), makeCompleteCampaigns(revisions[1], 1)},
			Mutate: func(t *testing.T, fixture *campaignSelectionFixture) {
				fixture.Selector.Source.Revision = historyFixtureCheckout
				run := fixture.makeRun(historyFixtureLLVMRunBase)
				artifact := fixture.makeArtifact(run, campaignLLVMArtifactPrefix)
				isExpired := selectionFixtureIsExpired
				artifact.IsExpired = &isExpired
				fixture.setArtifacts(t, run, []campaignWorkflowArtifact{artifact})
			},
			UnqueriedRevision: historyFixtureParent},
		{Name: historyCaseRootWithoutPair, Variants: []int{historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureBaseVariant},
			Campaigns: []campaignRevisionCampaigns{{Revision: revisions[0]}, {Revision: revisions[1]}, {Revision: revisions[2], KernelRunID: historyFixtureKernelRunBase},
				{Revision: revisions[3]}},
			ExaminedCount: 4, EquivalentCount: 4, IsPairMissing: true},
	}
}

func TestCampaignCandidateSelectionChoosesNewestEquivalentCompletePair(t *testing.T) {
	revisions := []string{historyFixtureCheckout, historyFixtureParent, historyFixtureGrandparent, historyFixtureGreatGrandparent}
	for _, scenario := range listCampaignCandidateCases() {
		t.Run(scenario.Name, func(t *testing.T) {
			fixture := newCampaignSelectionFixture(t)
			for _, campaigns := range scenario.Campaigns {
				fixture.setRevisionCampaigns(t, campaigns)
			}
			if scenario.Mutate != nil {
				scenario.Mutate(t, fixture)
			}
			history := newCampaignHistoryFixture(revisions, scenario.Variants)
			log := bytes.Buffer{}
			selection := campaignCandidateSelection{Source: campaignSelectionSource{Repository: selectionFixtureRepository, Revision: historyFixtureCheckout},
				Request: fixture.Selector.Request, History: newCampaignHistory(history.run), Log: campaignSelectionLog{Output: &log, IsDebugEnabled: true}}
			record, err := selection.selectNewestEquivalentPair(t.Context())
			if record.Selection.LLVM.Run.Revision != scenario.SelectedRevision || record.Selection.Kernel.Run.Revision != scenario.SelectedRevision ||
				(scenario.SelectedRevision != campaignSelectionEmptyText) != (err == nil) {
				t.Fatalf(historySelectedRevisionErrorFormat, record.Selection.LLVM.Run.Revision, scenario.SelectedRevision, err)
			}
			if err == nil && (record.ExaminedRevisionCount != scenario.ExaminedCount || record.EquivalentRevisionCount != scenario.EquivalentCount ||
				len(record.SkippedCandidates) != scenario.ExaminedCount-campaignSingleRevisionCount || record.CheckoutRevision != historyFixtureCheckout ||
				record.MeasuredInputsDigest == campaignSelectionEmptyText) {
				t.Fatalf(historyExaminedErrorFormat, record.ExaminedRevisionCount, record.EquivalentRevisionCount, scenario.ExaminedCount, scenario.EquivalentCount)
			}
			if err != nil && errors.Is(err, errCampaignPairMissing) != scenario.IsPairMissing {
				t.Fatalf(historyErrorKindErrorFormat, err, scenario.IsPairMissing, false)
			}
			if scenario.UnqueriedRevision != campaignSelectionEmptyText && fixture.hasQueriedRevision(scenario.UnqueriedRevision) {
				t.Fatalf(historyUnexpectedRequestErrorFormat, scenario.UnqueriedRevision, fixture.Requests)
			}
			if scenario.ExaminedCount > campaignSingleRevisionCount && !strings.Contains(log.String(), historyFixtureSkippedMarker) {
				t.Fatalf(historyMissingSkipLogErrorFormat, log.String())
			}
		})
	}
}

func TestCampaignCandidateSelectionFailsWhenTheWalkBoundIsReached(t *testing.T) {
	revisions := make([]string, campaignHistoryProbeCount)
	variants := make([]int, campaignHistoryProbeCount)
	for i := range revisions {
		revisions[i], variants[i] = makeHistoryRevision(i), historyFixtureBaseVariant
	}
	fixture := newCampaignSelectionFixture(t)
	for _, revision := range revisions {
		fixture.setRevisionCampaigns(t, campaignRevisionCampaigns{Revision: revision})
	}
	history := newCampaignHistoryFixture(revisions, variants)
	selection := campaignCandidateSelection{Source: campaignSelectionSource{Repository: selectionFixtureRepository, Revision: revisions[campaignCheckoutRevisionIndex]},
		Request: fixture.Selector.Request, History: newCampaignHistory(history.run), Log: campaignSelectionLog{Output: &bytes.Buffer{}, IsDebugEnabled: true}}
	_, err := selection.selectNewestEquivalentPair(t.Context())
	if err == nil || errors.Is(err, errCampaignPairMissing) || !strings.Contains(err.Error(), fmt.Sprint(campaignCandidateMaximumCount)) ||
		fixture.hasQueriedRevision(revisions[campaignCandidateMaximumCount]) {
		t.Fatalf(historyErrorKindErrorFormat, err, false, true)
	}
}

func TestCampaignHistoryStopsAtFirstChangeAndFollowsFirstParents(t *testing.T) {
	revisions := []string{historyFixtureCheckout, historyFixtureParent, historyFixtureGrandparent, historyFixtureGreatGrandparent}
	for _, scenario := range []struct {
		Name              string
		Revisions         []string
		Variants          []int
		RevisionCount     int
		DifferingRevision string
	}{
		{Name: historyCaseStopsAtChange, Revisions: revisions, Variants: []int{historyFixtureBaseVariant, historyFixtureBaseVariant, historyFixtureChangedVariant, historyFixtureBaseVariant},
			RevisionCount: 2, DifferingRevision: historyFixtureGrandparent},
		{Name: historyCaseRootWithoutPair, Revisions: revisions[:2], Variants: []int{historyFixtureBaseVariant, historyFixtureBaseVariant}, RevisionCount: 2},
		{Name: historyCaseRootCheckout, Revisions: revisions[:1], Variants: []int{historyFixtureBaseVariant}, RevisionCount: 1},
	} {
		t.Run(scenario.Name, func(t *testing.T) {
			fixture := newCampaignHistoryFixture(scenario.Revisions, scenario.Variants)
			walk, err := newCampaignHistory(fixture.run).listEquivalentRevisions(t.Context(), historyFixtureCheckout)
			if err != nil || len(walk.Revisions) != scenario.RevisionCount || walk.DifferingRevision != scenario.DifferingRevision || walk.IsBoundReached {
				t.Fatalf(historyWalkErrorFormat, walk, err, scenario.RevisionCount, scenario.DifferingRevision, false)
			}
			revisionList := fixture.Calls[campaignFirstAncestorIndex]
			if !slices.Contains(revisionList, campaignGitFirstParentFlag) || !slices.Contains(revisionList, fmt.Sprintf(campaignGitMaximumCountFlagFormat, campaignHistoryProbeCount)) {
				t.Fatalf(historyFixtureUnknownCommand, revisionList)
			}
		})
	}
}

func TestCampaignHistoryRejectsUnusableHistory(t *testing.T) {
	gitFailure := errors.New(historyFixtureGitErrorText)
	for _, scenario := range []struct {
		Name    string
		Mutate  func(*campaignHistoryFixture)
		Message string
		Cause   error
	}{
		{Name: historyCaseShallow, Mutate: func(fixture *campaignHistoryFixture) { fixture.Shallow = []byte(historyFixtureShallowAnswer) }, Message: "fetch-depth: 0"},
		{Name: historyCaseUnknownShallow, Mutate: func(fixture *campaignHistoryFixture) { fixture.Shallow = []byte(historyFixtureUnknownAnswer) }, Message: "maybe"},
		{Name: historyCaseShallowFailure, Mutate: func(fixture *campaignHistoryFixture) { fixture.Failures[campaignGitShallowCheckArgument] = gitFailure },
			Message: historyFixtureCheckout, Cause: errCampaignHistoryUnavailable},
		{Name: historyCaseMissingHistory, Mutate: func(fixture *campaignHistoryFixture) { fixture.Failures[campaignGitRevisionListCommand] = gitFailure },
			Message: historyFixtureCheckout, Cause: gitFailure},
		{Name: historyCaseForeignHead, Mutate: func(fixture *campaignHistoryFixture) {
			fixture.Revisions = fixture.Revisions[campaignFirstAncestorIndex:]
		},
			Message: historyFixtureParent},
		{Name: historyCaseMalformedRevision, Mutate: func(fixture *campaignHistoryFixture) {
			fixture.Revisions = append(fixture.Revisions, historyFixtureUppercaseRevision)
		}, Message: historyFixtureUppercaseRevision},
		{Name: historyCaseListingFailure, Mutate: func(fixture *campaignHistoryFixture) { fixture.Failures[campaignGitTreeListCommand] = gitFailure },
			Message: historyFixtureCheckout, Cause: gitFailure},
		{Name: historyCaseAncestorFailure, Mutate: func(fixture *campaignHistoryFixture) { fixture.Failures[historyFixtureParent] = gitFailure },
			Message: historyFixtureParent, Cause: gitFailure},
		{Name: historyCaseMalformedListing, Mutate: func(fixture *campaignHistoryFixture) {
			fixture.Listings[historyFixtureCheckout] = []byte(historyFixtureMalformedListing)
		}, Message: historyFixtureCheckout, Cause: errMeasuredInputListingMalformed},
		{Name: historyCasePathlessListing, Mutate: func(fixture *campaignHistoryFixture) {
			fixture.Listings[historyFixtureCheckout] = []byte(historyFixturePathlessListing)
		}, Message: historyFixtureCheckout, Cause: errMeasuredInputListingMalformed},
		{Name: historyCaseMetadataListing, Mutate: func(fixture *campaignHistoryFixture) {
			fixture.Listings[historyFixtureCheckout] = []byte(historyFixtureMetadataListing)
		}, Message: historyFixtureCheckout, Cause: errMeasuredInputListingMalformed},
		{Name: historyCaseMissingRoot, Mutate: func(fixture *campaignHistoryFixture) {
			listing := fixture.Listings[historyFixtureCheckout]
			fixture.Listings[historyFixtureCheckout] = listing[bytes.IndexByte(listing, historyFixtureNullByte)+campaignSingleRevisionCount:]
		}, Message: measuredInputDispatServiceRoot},
	} {
		t.Run(scenario.Name, func(t *testing.T) {
			fixture := newCampaignHistoryFixture([]string{historyFixtureCheckout, historyFixtureParent}, []int{historyFixtureBaseVariant, historyFixtureBaseVariant})
			scenario.Mutate(fixture)
			_, err := newCampaignHistory(fixture.run).listEquivalentRevisions(t.Context(), historyFixtureCheckout)
			if err == nil || !strings.Contains(err.Error(), scenario.Message) || scenario.Cause != nil && !errors.Is(err, scenario.Cause) {
				t.Fatalf(historyFailureErrorFormat, err, scenario.Message)
			}
		})
	}
}

func TestCampaignHistoryHonoursCancellation(t *testing.T) {
	fixture := newCampaignHistoryFixture([]string{historyFixtureCheckout}, []int{historyFixtureBaseVariant})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := newCampaignHistory(fixture.run).listEquivalentRevisions(ctx, historyFixtureCheckout); !errors.Is(err, context.Canceled) {
		t.Fatalf(selectionCancellationErrorFormat, err)
	}
}

func TestCampaignMetadataBudgetBoundsTheWholeWalk(t *testing.T) {
	requestsCount := campaignEmptyCount
	request := newCampaignMetadataBudget(func(context.Context, string) ([]byte, error) {
		requestsCount++
		return nil, nil
	}, campaignSingleRevisionCount)
	if _, err := request(t.Context(), selectionFixtureRepository); err != nil {
		t.Fatal(err)
	}
	if _, err := request(t.Context(), selectionFixtureRepository); err == nil || requestsCount != campaignSingleRevisionCount {
		t.Fatal(historyBudgetErrorMessage)
	}
}

func TestCampaignSelectionLogWritesDebugLinesOnlyWhenEnabled(t *testing.T) {
	quiet := bytes.Buffer{}
	if err := (campaignSelectionLog{Output: &quiet}).writeDebug(campaignCandidateSkippedDebugFormat, historyFixtureCheckout, errCampaignPairMissing); err != nil || quiet.Len() != campaignEmptyCount {
		t.Fatalf(historyQuietLogErrorFormat, quiet.String())
	}
	failure := errors.New(historyFixtureGitErrorText)
	if err := (campaignSelectionLog{Output: failingCampaignWriter{Failure: failure}, IsDebugEnabled: true}).writeDebug(campaignWalkRootDebugFormat, historyFixtureCheckout); !errors.Is(err, failure) {
		t.Fatal(historyLogWriteErrorMessage)
	}
	fixture := newCampaignSelectionFixture(t)
	fixture.setRevisionCampaigns(t, campaignRevisionCampaigns{Revision: historyFixtureCheckout})
	history := newCampaignHistoryFixture([]string{historyFixtureCheckout}, []int{historyFixtureBaseVariant})
	selection := campaignCandidateSelection{Source: campaignSelectionSource{Repository: selectionFixtureRepository, Revision: historyFixtureCheckout},
		Request: fixture.Selector.Request, History: newCampaignHistory(history.run), Log: campaignSelectionLog{Output: failingCampaignWriter{Failure: failure}, IsDebugEnabled: true}}
	if _, err := selection.selectNewestEquivalentPair(t.Context()); !errors.Is(err, failure) {
		t.Fatal(historyLogWriteErrorMessage)
	}
	log := bytes.Buffer{}
	selection.Log = campaignSelectionLog{Output: &log, IsDebugEnabled: true}
	if _, err := selection.selectNewestEquivalentPair(t.Context()); !errors.Is(err, errCampaignPairMissing) ||
		!strings.Contains(err.Error(), campaignWalkRootDescription) || !strings.HasPrefix(log.String(), historyFixtureDebugPrefix) || !strings.Contains(log.String(), historyFixtureRootMarker) {
		t.Fatalf(historyMissingSkipLogErrorFormat, log.String())
	}
	history = newCampaignHistoryFixture([]string{historyFixtureCheckout, historyFixtureParent}, []int{historyFixtureBaseVariant, historyFixtureChangedVariant})
	selection.History = newCampaignHistory(history.run)
	if _, err := selection.selectNewestEquivalentPair(t.Context()); !strings.Contains(fmt.Sprint(err), historyFixtureChangeMarker) {
		t.Fatalf(historyFailureErrorFormat, err, historyFixtureChangeMarker)
	}
}

type failingCampaignWriter struct {
	Failure error
}

func (writer failingCampaignWriter) Write([]byte) (int, error) {
	return campaignEmptyCount, writer.Failure
}

func TestRunCampaignGitBoundsOutputAndKeepsCauses(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := runCampaignGit(ctx, []string{campaignGitShallowCheckArgument, campaignGitShallowCheckFlag}); !errors.Is(err, context.Canceled) {
		t.Fatalf(historyGitRunnerErrorFormat, err, context.Canceled)
	}
	directory := t.TempDir()
	if _, err := runCampaignGit(t.Context(), []string{campaignGitRevisionListCommand, historyFixtureCheckout, campaignGitPathSeparatorArgument, directory}); err == nil ||
		!strings.Contains(err.Error(), campaignGitRevisionListCommand) {
		t.Fatalf(historyGitRunnerErrorFormat, err, campaignGitRevisionListCommand)
	}
	output := campaignGitOutput{MaximumBytes: campaignSingleRevisionCount}
	if _, err := output.Write([]byte(historyFixtureShallowAnswer)); err == nil || output.Content.Len() != campaignEmptyCount {
		t.Fatal(historyOutputLimitErrorMessage)
	}
	diagnostics := campaignGitDiagnostics{}
	oversized := bytes.Repeat([]byte(selectionFixtureOversizeByte), campaignGitMaximumDiagnosticBytes+campaignSingleRevisionCount)
	for range campaignHistoryProbeCount {
		if written, err := diagnostics.Write(oversized); err != nil || written != len(oversized) {
			t.Fatal(historyDiagnosticsErrorMessage)
		}
	}
	if diagnostics.Content.Len() != campaignGitMaximumDiagnosticBytes {
		t.Fatal(historyDiagnosticsErrorMessage)
	}
}
