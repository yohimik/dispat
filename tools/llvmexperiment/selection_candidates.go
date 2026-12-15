package main

import (
	"context"
	"errors"
	"fmt"
	"io"
)

const (
	campaignMetadataMaximumRequestsCount   = 400
	campaignDebugEnvironmentName           = "RUNNER_DEBUG"
	campaignDebugEnabledValue              = "1"
	campaignSingleRevisionCount            = 1
	campaignMetadataBudgetErrorFormat      = "GitHub campaign metadata request %q exceeds the selection budget of %d requests"
	campaignCandidateSkippedDebugFormat    = "debug: campaign candidate %s skipped: %v\n"
	campaignWalkDifferingDebugFormat       = "debug: measured inputs of %s differ from checkout %s; campaigns at it and older revisions are not candidates\n"
	campaignWalkRootDebugFormat            = "debug: first-parent history of checkout %s ends at its root commit\n"
	campaignWalkBoundDebugFormat           = "debug: candidate walk from checkout %s reached its bound of %d revisions\n"
	campaignWalkCandidatesDebugFormat      = "debug: %d candidate revisions share measured inputs sha256 %s with checkout %s\n"
	campaignSelectionBoundErrorFormat      = "no campaign pair exists in the %d newest first-parent revisions from checkout %s that share its measured inputs (sha256 %s); older revisions were not examined because the walk reached its bound"
	campaignSelectionCandidatesErrorFormat = "%w for %s at checkout %s or any of its %d first-parent ancestors that share its measured inputs (sha256 %s); %s"
	campaignWalkRootDescription            = "the history ends at the root commit"
	campaignWalkDifferingDescriptionFormat = "the measured inputs change at %s"
)

type campaignSkippedCandidate struct {
	Revision string `json:"revision"`
	Reason   string `json:"reason"`
}

type campaignSelectionRecord struct {
	Selection               campaignSelection
	CheckoutRevision        string
	MeasuredInputsDigest    string
	EquivalentRevisionCount int
	ExaminedRevisionCount   int
	SkippedCandidates       []campaignSkippedCandidate
}

type campaignSelectionLog struct {
	Output         io.Writer
	IsDebugEnabled bool
}

type campaignCandidateSelection struct {
	Source  campaignSelectionSource
	Request campaignMetadataRequest
	History campaignHistory
	Log     campaignSelectionLog
}

func (log campaignSelectionLog) writeDebug(format string, arguments ...any) error {
	if !log.IsDebugEnabled {
		return nil
	}
	_, err := fmt.Fprintf(log.Output, format, arguments...)
	return err
}

// newCampaignMetadataBudget bounds the GitHub requests of the whole candidate
// walk, which the per-listing page bounds alone do not.
func newCampaignMetadataBudget(request campaignMetadataRequest, maximumRequestsCount int) campaignMetadataRequest {
	requestsCount := campaignEmptyCount
	return func(ctx context.Context, endpoint string) ([]byte, error) {
		if requestsCount >= maximumRequestsCount {
			return nil, fmt.Errorf(campaignMetadataBudgetErrorFormat, endpoint, maximumRequestsCount)
		}
		requestsCount++
		return request(ctx, endpoint)
	}
}

// selectNewestEquivalentPair takes both reports from the newest candidate
// revision that has a complete pair: the importer validates both manifests
// against one measured source revision. A candidate without a pair is
// skipped; any other failure ends selection without falling back.
func (selection campaignCandidateSelection) selectNewestEquivalentPair(ctx context.Context) (campaignSelectionRecord, error) {
	equivalent, err := selection.History.listEquivalentRevisions(ctx, selection.Source.Revision)
	if err != nil {
		return campaignSelectionRecord{}, err
	}
	if err := selection.describeWalk(equivalent); err != nil {
		return campaignSelectionRecord{}, err
	}
	request := newCampaignMetadataBudget(selection.Request, campaignMetadataMaximumRequestsCount)
	record := campaignSelectionRecord{CheckoutRevision: selection.Source.Revision, MeasuredInputsDigest: equivalent.Digest,
		EquivalentRevisionCount: len(equivalent.Revisions)}
	for _, revision := range equivalent.Revisions {
		record.ExaminedRevisionCount += campaignSingleRevisionCount
		selector := campaignSelector{Source: campaignSelectionSource{Repository: selection.Source.Repository, Revision: revision}, Request: request}
		selected, err := selector.selectPair(ctx)
		if errors.Is(err, errCampaignPairMissing) {
			record.SkippedCandidates = append(record.SkippedCandidates, campaignSkippedCandidate{Revision: revision, Reason: err.Error()})
			if err := selection.Log.writeDebug(campaignCandidateSkippedDebugFormat, revision, err); err != nil {
				return campaignSelectionRecord{}, err
			}
			continue
		}
		if err != nil {
			return campaignSelectionRecord{}, err
		}
		record.Selection = selected
		return record, nil
	}
	return campaignSelectionRecord{}, selection.describeMissingPair(equivalent)
}

func (selection campaignCandidateSelection) describeWalk(equivalent campaignEquivalentRevisions) error {
	checkout := selection.Source.Revision
	if err := selection.Log.writeDebug(campaignWalkCandidatesDebugFormat, len(equivalent.Revisions), equivalent.Digest, checkout); err != nil {
		return err
	}
	if equivalent.IsBoundReached {
		return selection.Log.writeDebug(campaignWalkBoundDebugFormat, checkout, campaignCandidateMaximumCount)
	}
	if equivalent.DifferingRevision != campaignSelectionEmptyText {
		return selection.Log.writeDebug(campaignWalkDifferingDebugFormat, equivalent.DifferingRevision, checkout)
	}
	return selection.Log.writeDebug(campaignWalkRootDebugFormat, checkout)
}

func (selection campaignCandidateSelection) describeMissingPair(equivalent campaignEquivalentRevisions) error {
	checkout := selection.Source.Revision
	if equivalent.IsBoundReached {
		return fmt.Errorf(campaignSelectionBoundErrorFormat, len(equivalent.Revisions), checkout, equivalent.Digest)
	}
	ancestorsCount := len(equivalent.Revisions) - campaignSingleRevisionCount
	return fmt.Errorf(campaignSelectionCandidatesErrorFormat, errCampaignPairMissing, selection.Source.Repository, checkout,
		ancestorsCount, equivalent.Digest, describeWalkEnd(equivalent))
}

func describeWalkEnd(equivalent campaignEquivalentRevisions) string {
	if equivalent.DifferingRevision == campaignSelectionEmptyText {
		return campaignWalkRootDescription
	}
	return fmt.Sprintf(campaignWalkDifferingDescriptionFormat, equivalent.DifferingRevision)
}
