package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	choreographyEffectErrorsPlanDigest = "plan-digest"
	choreographyEffectErrorsNoRemote   = "nowhere"
)

func choreographyEffectErrorsEnabled(isEnabled bool) *bool { return &isEnabled }

func TestChoreographyEffectErrorsEvidenceRefusesWhatItCannotProve(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	coordinator := &execution.Coordinator{PlanDigest: choreographyEffectErrorsPlanDigest}
	deferred := &config.CommitConfig{Enabled: choreographyEffectErrorsEnabled(true)}
	deferredPush := &config.CommitConfig{Enabled: choreographyEffectErrorsEnabled(true), Push: true}
	tagPush := &config.CommitConfig{Push: true}
	tagPushNowhere := &config.CommitConfig{Push: true, Remote: choreographyEffectErrorsNoRemote}
	local := &config.CommitConfig{}
	tests := []struct {
		name    string
		commit  *config.CommitConfig
		prepare func(t *testing.T, a *App, repo deferredTagsErrorsRepo)
		request func(repo deferredTagsErrorsRepo) releaseEffectRequest
		want    string
	}{
		{"no coordinator", local, nil, func(repo deferredTagsErrorsRepo) releaseEffectRequest {
			return releaseEffectRequest{Kind: choreographyPublishStageName, Release: repo.rel, Succeeded: true}
		}, choreographyIncompleteEffectIdentityErrorText},
		{"a build is no release effect", local, nil, func(repo deferredTagsErrorsRepo) releaseEffectRequest {
			return releaseEffectRequest{Coordinator: coordinator, Kind: execution.KindBuild, Release: repo.rel, Succeeded: true}
		}, choreographyIncompleteEffectIdentityErrorText},
		{"deferred tag without a run journal", deferred, nil, nil, "has no protected run journal"},
		{"deferred tag already expected", deferred, func(t *testing.T, a *App, repo deferredTagsErrorsRepo) {
			journal, _, _ := runJournalErrorsOpen(t)
			require.NoError(t, journal.expectDeferredTag(repo.tag))
			a.returnJournal = journal
		}, nil, "was already expected"},
		{"deferred push without a receipt", deferredPush, func(t *testing.T, a *App, _ deferredTagsErrorsRepo) {
			journal, _, _ := runJournalErrorsOpen(t)
			a.returnJournal = journal
		}, nil, "has no exact durable publication receipt"},
		{"held receipt of another package", local, func(_ *testing.T, a *App, repo deferredTagsErrorsRepo) {
			a.receipts = &receiptLedger{held: map[string]gitx.Receipt{repo.tag: {Package: "other", Tag: repo.tag,
				Object: repo.object, Commit: repo.head}}}
		}, nil, "held publication receipt differs from"},
		{"prepared release of another receipt", local, func(_ *testing.T, a *App, repo deferredTagsErrorsRepo) {
			a.receipts = &receiptLedger{held: map[string]gitx.Receipt{repo.tag: {Package: repo.rel.Pkg.Name, Tag: repo.tag,
				Object: repo.object, Commit: repo.head}},
				prepared: map[string]gitx.PreparedRelease{repo.tag: {ReceiptObject: runJournalErrorsOID("9")}}}
		}, nil, "prepared release differs from held receipt"},
		{"pushed tag on an unknown remote", tagPushNowhere, nil, nil, "pushed tag core@1.0.0 cannot be read"},
		{"pushed tag absent from the remote", tagPush, func(t *testing.T, a *App, _ deferredTagsErrorsRepo) {
			fixtureGit(t, a.root, "push", "-q", deferredTagsErrorsRemote, ":refs/tags/core@1.0.0")
		}, nil, "has no exact native record"},
		{"local tag removed", local, func(t *testing.T, a *App, repo deferredTagsErrorsRepo) {
			fixtureGit(t, a.root, "tag", "-d", repo.tag)
		}, nil, "local release tag core@1.0.0 cannot be read"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := deferredTagsErrorsFixture(t)
			repo.app.cfg.Commit = test.commit
			if test.prepare != nil {
				test.prepare(t, repo.app, repo)
			}
			request := releaseEffectRequest{Coordinator: coordinator, Kind: choreographyPublishStageName,
				Release: repo.rel, Succeeded: true, Outcome: release.OutcomePublished}
			if test.request != nil {
				request = test.request(repo)
			}
			evidence, err := repo.app.releaseEffectEvidence(t.Context(), request)
			require.ErrorContains(t, err, test.want)
			require.Empty(t, evidence.TagObject, "a refused effect names no tag object")
		})
	}
}

func TestChoreographyEffectErrorsEvidenceNamesTheExactObjectsItProves(t *testing.T) {
	coordinator := &execution.Coordinator{PlanDigest: choreographyEffectErrorsPlanDigest}
	for _, commit := range []*config.CommitConfig{{Push: true}, {}} {
		repo := deferredTagsErrorsFixture(t)
		repo.app.cfg.Commit = commit
		evidence, err := repo.app.releaseEffectEvidence(t.Context(), releaseEffectRequest{Coordinator: coordinator,
			Kind: choreographyRecordStageName, Release: repo.rel, Succeeded: true})
		require.NoError(t, err)
		require.Equal(t, repo.object, evidence.TagObject)
		require.Equal(t, repo.head, evidence.TagTarget)
		require.Equal(t, choreographyEffectErrorsPlanDigest, evidence.PlanDigest)
	}
	repo := deferredTagsErrorsFixture(t)
	repo.app.cfg.Commit = &config.CommitConfig{Enabled: choreographyEffectErrorsEnabled(true)}
	evidence, err := repo.app.releaseEffectEvidence(t.Context(), releaseEffectRequest{Coordinator: coordinator,
		Kind: choreographyPublishStageName, Release: repo.rel})
	require.NoError(t, err, "a failed observation needs no journal")
	require.Equal(t, releaseEffectDeferredFinalizeMode, evidence.RecordingMode)
	require.Equal(t, choreographyFailedOutcomeName, evidence.Observation)

	repo.app.workspace = &config.Workspace{}
	_, err = repo.app.releaseEffectEvidence(t.Context(), releaseEffectRequest{Coordinator: coordinator,
		Kind: choreographyPublishStageName, Release: repo.rel})
	require.ErrorContains(t, err, "release effect has no source repository")
}
