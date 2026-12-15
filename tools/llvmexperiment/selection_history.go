package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	campaignGitCommandName                  = "git"
	campaignGitTimeoutDuration              = 30 * time.Second
	campaignGitMaximumOutputBytes           = 16 * 1024 * 1024
	campaignGitMaximumDiagnosticBytes       = 4 * 1024
	campaignGitShallowCheckArgument         = "rev-parse"
	campaignGitShallowCheckFlag             = "--is-shallow-repository"
	campaignGitShallowAnswer                = "true"
	campaignGitCompleteAnswer               = "false"
	campaignGitRevisionListCommand          = "rev-list"
	campaignGitFirstParentFlag              = "--first-parent"
	campaignGitMaximumCountFlagFormat       = "--max-count=%d"
	campaignGitTreeListCommand              = "ls-tree"
	campaignGitRecursiveFlag                = "-r"
	campaignGitNullTerminatedFlag           = "-z"
	campaignGitFullTreeFlag                 = "--full-tree"
	campaignGitPathSeparatorArgument        = "--"
	campaignGitArgumentSeparator            = " "
	campaignCheckoutRevisionIndex           = 0
	campaignFirstAncestorIndex              = 1
	campaignCandidateMaximumCount           = 100
	campaignHistoryProbeCount               = campaignCandidateMaximumCount + 1
	campaignGitCommandErrorFormat           = "git %s did not succeed (%s): %w"
	campaignGitOutputTooLargeErrorMessage   = "git output exceeded the campaign selection byte limit"
	campaignHistoryShallowErrorFormat       = "checkout history is shallow; campaign selection walks the first-parent history of %s and needs a full checkout (actions/checkout fetch-depth: 0)"
	campaignHistoryShallowAnswerErrorFormat = "git reported an unknown shallow-repository state %q"
	campaignHistoryMissingErrorFormat       = "first-parent history of checkout %s is unavailable: %w"
	campaignHistoryRevisionErrorFormat      = "first-parent history of checkout %s names %q instead of the checkout or a full lowercase revision"
	campaignMeasuredInputsErrorFormat       = "measured inputs of revision %s cannot be listed: %w"
	campaignHistoryUnavailableErrorMessage  = "campaign selection history is unavailable"
)

var errCampaignHistoryUnavailable = errors.New(campaignHistoryUnavailableErrorMessage)

type campaignGitCommand func(context.Context, []string) ([]byte, error)

type campaignHistory struct {
	Git      campaignGitCommand
	Manifest campaignInputManifest
}

type campaignEquivalentRevisions struct {
	Revisions         []string
	Digest            string
	DifferingRevision string
	IsBoundReached    bool
}

type campaignGitOutput struct {
	Content      bytes.Buffer
	MaximumBytes int
}

func (output *campaignGitOutput) Write(content []byte) (int, error) {
	if len(content) > output.MaximumBytes-output.Content.Len() {
		return campaignEmptyCount, errors.New(campaignGitOutputTooLargeErrorMessage)
	}
	return output.Content.Write(content)
}

// campaignGitDiagnostics keeps the head of git's stderr and accepts the rest,
// so a verbose failure can never stall the child process on a full pipe.
type campaignGitDiagnostics struct {
	Content bytes.Buffer
}

func (diagnostics *campaignGitDiagnostics) Write(content []byte) (int, error) {
	retained := min(len(content), max(campaignGitMaximumDiagnosticBytes-diagnostics.Content.Len(), campaignEmptyCount))
	diagnostics.Content.Write(content[:retained])
	return len(content), nil
}

func newCampaignHistory(git campaignGitCommand) campaignHistory {
	return campaignHistory{Git: git, Manifest: newCampaignInputManifest()}
}

func runCampaignGit(ctx context.Context, arguments []string) ([]byte, error) {
	gitContext, cancel := context.WithTimeout(ctx, campaignGitTimeoutDuration)
	defer cancel()
	output := campaignGitOutput{MaximumBytes: campaignGitMaximumOutputBytes}
	diagnostics := campaignGitDiagnostics{}
	command := exec.CommandContext(gitContext, campaignGitCommandName, arguments...)
	command.Stdout, command.Stderr = &output, &diagnostics
	command.WaitDelay = commandWaitDelay
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf(campaignGitCommandErrorFormat, strings.Join(arguments, campaignGitArgumentSeparator),
			strings.TrimSpace(diagnostics.Content.String()), errors.Join(gitContext.Err(), err))
	}
	return output.Content.Bytes(), nil
}

// listEquivalentRevisions walks the first-parent history from the checkout,
// newest first, and stops at the first revision whose measured inputs differ
// from the checkout's. First parents are the branch's own sequence of heads;
// a merged side branch's commits are never candidates, and the merge itself
// is compared like any other commit.
func (history campaignHistory) listEquivalentRevisions(ctx context.Context, checkout string) (campaignEquivalentRevisions, error) {
	if err := history.requireCompleteHistory(ctx, checkout); err != nil {
		return campaignEquivalentRevisions{}, err
	}
	revisions, err := history.listFirstParentRevisions(ctx, checkout)
	if err != nil {
		return campaignEquivalentRevisions{}, err
	}
	checkoutInputs, err := history.readMeasuredInputs(ctx, checkout)
	if err != nil {
		return campaignEquivalentRevisions{}, err
	}
	if err := history.Manifest.requirePresence(checkoutInputs, checkout); err != nil {
		return campaignEquivalentRevisions{}, err
	}
	equivalent := campaignEquivalentRevisions{Revisions: []string{checkout}, Digest: checkoutInputs.Digest}
	for _, revision := range revisions[campaignFirstAncestorIndex:] {
		inputs, err := history.readMeasuredInputs(ctx, revision)
		if err != nil {
			return campaignEquivalentRevisions{}, err
		}
		if inputs.Digest != equivalent.Digest {
			equivalent.DifferingRevision = revision
			return equivalent, nil
		}
		if len(equivalent.Revisions) == campaignCandidateMaximumCount {
			equivalent.IsBoundReached = true
			return equivalent, nil
		}
		equivalent.Revisions = append(equivalent.Revisions, revision)
	}
	return equivalent, nil
}

func (history campaignHistory) requireCompleteHistory(ctx context.Context, checkout string) error {
	content, err := history.Git(ctx, []string{campaignGitShallowCheckArgument, campaignGitShallowCheckFlag})
	if err != nil {
		return fmt.Errorf(campaignHistoryMissingErrorFormat, checkout, errors.Join(errCampaignHistoryUnavailable, err))
	}
	answer := strings.TrimSpace(string(content))
	if answer == campaignGitShallowAnswer {
		return fmt.Errorf(campaignHistoryShallowErrorFormat, checkout)
	}
	if answer != campaignGitCompleteAnswer {
		return fmt.Errorf(campaignHistoryShallowAnswerErrorFormat, answer)
	}
	return nil
}

func (history campaignHistory) listFirstParentRevisions(ctx context.Context, checkout string) ([]string, error) {
	content, err := history.Git(ctx, []string{campaignGitRevisionListCommand, campaignGitFirstParentFlag,
		fmt.Sprintf(campaignGitMaximumCountFlagFormat, campaignHistoryProbeCount), checkout})
	if err != nil {
		return nil, fmt.Errorf(campaignHistoryMissingErrorFormat, checkout, errors.Join(errCampaignHistoryUnavailable, err))
	}
	revisions := strings.Fields(string(content))
	if len(revisions) == campaignEmptyCount || len(revisions) > campaignHistoryProbeCount || revisions[campaignCheckoutRevisionIndex] != checkout {
		return nil, fmt.Errorf(campaignHistoryRevisionErrorFormat, checkout, content)
	}
	for _, revision := range revisions {
		if !campaignRevisionExpression.MatchString(revision) {
			return nil, fmt.Errorf(campaignHistoryRevisionErrorFormat, checkout, revision)
		}
	}
	return revisions, nil
}

func (history campaignHistory) readMeasuredInputs(ctx context.Context, revision string) (campaignMeasuredInputs, error) {
	arguments := append([]string{campaignGitTreeListCommand, campaignGitRecursiveFlag, campaignGitNullTerminatedFlag, campaignGitFullTreeFlag,
		revision, campaignGitPathSeparatorArgument}, history.Manifest.Roots...)
	listing, err := history.Git(ctx, arguments)
	if err != nil {
		return campaignMeasuredInputs{}, fmt.Errorf(campaignMeasuredInputsErrorFormat, revision, err)
	}
	inputs, err := history.Manifest.readListing(listing)
	if err != nil {
		return campaignMeasuredInputs{}, fmt.Errorf(campaignMeasuredInputsErrorFormat, revision, err)
	}
	return inputs, nil
}
