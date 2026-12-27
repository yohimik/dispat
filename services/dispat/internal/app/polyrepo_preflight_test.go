// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// pushing is a repository that commits and pushes its releases to main.
func pushing() repositoryRecordPolicy {
	return repositoryRecordPolicy{isCommitEnabled: true, isPushEnabled: true, branch: "main", verificationBranch: "main"}
}

// detached is a repository that commits and pushes, checked out detached with
// no commit.branch.
func detached() repositoryRecordPolicy {
	return repositoryRecordPolicy{isCommitEnabled: true, isPushEnabled: true}
}

// local is a repository that commits and pushes nothing.
func local() repositoryRecordPolicy {
	return repositoryRecordPolicy{isCommitEnabled: true, branch: "main", verificationBranch: "main"}
}

// problemSummary is what one row asserts of a problem: the code, the
// repository and the setting to change.
type problemSummary struct{ code, repository, setting string }

func summarize(problems []recordProblem) []problemSummary {
	out := make([]problemSummary, 0, len(problems))
	for _, p := range problems {
		out = append(out, problemSummary{code: p.code, repository: p.repository, setting: p.setting})
	}
	return out
}

func TestRecordProblemsTableOfPolicies(t *testing.T) {
	rows := []struct {
		name string
		in   recordPolicyPlan
		want []problemSummary
	}{
		{
			name: "every repository can push what it writes",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"control": {isControl: true, isCommitEnabled: true, isPushEnabled: true, branch: "main"}, "sdk": pushing()},
				control:      "control",
				releases:     []releaseRecordNeed{{pkg: "sdk", owner: "sdk", isSourceCommit: true, isCheckpoint: true}},
			},
		},
		{
			name: "every detached source with no branch is named, not the first alone",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"sdk": pushing(), "api": detached(), "web": detached()},
				releases: []releaseRecordNeed{
					{pkg: "sdk", owner: "sdk", isSourceCommit: true},
					{pkg: "api", owner: "api", isSourceCommit: true},
					{pkg: "web", owner: "web", isSourceCommit: true},
				},
			},
			want: []problemSummary{
				{"E337", "api", "repositoryOverrides.api.commit.branch"},
				{"E337", "web", "repositoryOverrides.web.commit.branch"},
			},
		},
		{
			name: "a detached source that writes no commit pushes its tag without a branch",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"api": detached()},
				releases:     []releaseRecordNeed{{pkg: "api", owner: "api"}},
			},
		},
		{
			name: "two packages of one repository report it once",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"api": detached()},
				releases:     []releaseRecordNeed{{pkg: "a", owner: "api", isSourceCommit: true}, {pkg: "b", owner: "api", isSourceCommit: true}},
			},
			want: []problemSummary{{"E337", "api", "repositoryOverrides.api.commit.branch"}},
		},
		{
			name: "a detached control repository that pushes a checkpoint",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"control": {isControl: true, isCommitEnabled: true, isPushEnabled: true}, "sdk": pushing()},
				control:      "control",
				releases:     []releaseRecordNeed{{pkg: "sdk", owner: "sdk", isSourceCommit: true, isCheckpoint: true}},
			},
			want: []problemSummary{{"E337", "control", "commit.branch"}},
		},
		{
			name: "a pushed checkpoint naming a source that pushes nothing",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"control": {isControl: true, isCommitEnabled: true, isPushEnabled: true, branch: "main"}, "sdk": local()},
				control:      "control",
				releases:     []releaseRecordNeed{{pkg: "sdk", owner: "sdk", isSourceCommit: true, isCheckpoint: true}},
			},
			want: []problemSummary{{"E340", "sdk", "repositoryOverrides.sdk.commit.push"}},
		},
		{
			name: "a source that pushes its tags alone gives the checkpoint a fetchable tag",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"control": {isControl: true, isCommitEnabled: true, isPushEnabled: true, branch: "main"}, "sdk": {isTagPushEnabled: true}},
				control:      "control",
				releases:     []releaseRecordNeed{{pkg: "sdk", owner: "sdk", isCheckpoint: true}},
			},
		},
		{
			name: "a checkpoint control keeps local needs nothing from the source remote",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"control": {isControl: true, isCommitEnabled: true, branch: "main"}, "sdk": local()},
				control:      "control",
				releases:     []releaseRecordNeed{{pkg: "sdk", owner: "sdk", isSourceCommit: true, isCheckpoint: true}},
			},
		},
		{
			name: "a route through a repository with release commits disabled",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"api": local(), "sdk": {isOwnCommitPolicy: true, branch: "main", verificationBranch: "main"}},
				releases: []releaseRecordNeed{{pkg: "api-pkg", owner: "api", isSourceCommit: true,
					route: &recordRoute{repositories: []string{"api", "sdk"}, hops: []recordHop{{parent: "api", child: "sdk"}}}}},
			},
			want: []problemSummary{{"E333", "sdk", "commit.enabled in sdk's own configuration, or repositoryBaselines"}},
		},
		{
			name: "a consumer with release commits disabled records no evidence and is not refused",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"api": {isTagPushEnabled: true}, "sdk": {}},
				releases: []releaseRecordNeed{{pkg: "api-pkg", owner: "api",
					route: &recordRoute{repositories: []string{"api", "sdk"}, hops: []recordHop{{parent: "api", child: "sdk"}}}}},
			},
		},
		{
			name: "a detached consumer pushing a new fleet link",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"web": detached(), "api": pushing()},
				releases: []releaseRecordNeed{{pkg: "web-pkg", owner: "web",
					route: &recordRoute{repositories: []string{"api", "web"}, hops: []recordHop{{parent: "web", child: "api"}}}}},
			},
			want: []problemSummary{{"E337", "web", "repositoryOverrides.web.commit.branch"}},
		},
		{
			name: "a detached hub whose links already pin what it would record settles nothing",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"web": pushing(), "api": detached(), "sdk": pushing()},
				releases: []releaseRecordNeed{{pkg: "web-pkg", owner: "web", isSourceCommit: true,
					route: &recordRoute{repositories: []string{"api", "sdk", "web"},
						hops: []recordHop{{parent: "web", child: "api", isRecorded: true}, {parent: "api", child: "sdk", isRecorded: true}}}}},
			},
		},
		{
			name: "a detached hub whose child writes a release commit must push the new link",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"web": pushing(), "api": detached(), "sdk": pushing()},
				releases: []releaseRecordNeed{
					{pkg: "sdk-pkg", owner: "sdk", isSourceCommit: true},
					{pkg: "web-pkg", owner: "web", isSourceCommit: true,
						route: &recordRoute{repositories: []string{"api", "sdk", "web"},
							hops: []recordHop{{parent: "web", child: "api", isRecorded: true}, {parent: "api", child: "sdk", isRecorded: true}}}},
				},
			},
			want: []problemSummary{
				{"E337", "api", "repositoryOverrides.api.commit.branch"},
				{"E340", "api", "repositoryOverrides.api.commit.branch, or a branch in the fleet roster"},
			},
		},
		{
			name: "a pushed link to a provider that does not push its release commit",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"api": pushing(), "sdk": local()},
				releases: []releaseRecordNeed{
					{pkg: "sdk-pkg", owner: "sdk", isSourceCommit: true},
					{pkg: "api-pkg", owner: "api", isSourceCommit: true,
						route: &recordRoute{repositories: []string{"api", "sdk"}, hops: []recordHop{{parent: "api", child: "sdk", isRecorded: true}}}},
				},
			},
			want: []problemSummary{{"E340", "sdk", "repositoryOverrides.sdk.commit.push"}},
		},
		{
			name: "a link kept local may pin a provider commit that stays local",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"api": local(), "sdk": local()},
				releases: []releaseRecordNeed{
					{pkg: "sdk-pkg", owner: "sdk", isSourceCommit: true},
					{pkg: "api-pkg", owner: "api", isSourceCommit: true,
						route: &recordRoute{repositories: []string{"api", "sdk"}, hops: []recordHop{{parent: "api", child: "sdk"}}}},
				},
			},
		},
		{
			name: "a pushed link to a peer with no branch to verify against",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"api": pushing(), "sdk": {isCommitEnabled: true, isOwnCommitPolicy: true}},
				releases: []releaseRecordNeed{{pkg: "api-pkg", owner: "api", isSourceCommit: true,
					route: &recordRoute{repositories: []string{"api", "sdk"}, hops: []recordHop{{parent: "api", child: "sdk"}}}}},
			},
			want: []problemSummary{{"E340", "sdk", "commit.branch in sdk's own configuration, or a branch in the fleet roster"}},
		},
		{
			name: "a route that cannot be planned",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"api": pushing()},
				releases:     []releaseRecordNeed{{pkg: "api-pkg", owner: "api", routeErr: errors.New("no chain of fleet links")}},
			},
			want: []problemSummary{{"E333", "api", "the fleet links or repositoryBaselines"}},
		},
		{
			name: "a branch guard refusing a repository the run releases from",
			in: recordPolicyPlan{
				repositories: map[string]repositoryRecordPolicy{"sdk": {branchRefusal: "HEAD is detached"}},
			},
			want: []problemSummary{{"", "sdk", "run.allowBranch, or repositoryOverrides.sdk.commit.branch for a detached checkout"}},
		},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			got := summarize(recordProblems(row.in))
			if len(row.want) == 0 {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, row.want, got)
		})
	}
}

func TestRecordProblemCarriesItsCodeAndNamesTheSetting(t *testing.T) {
	coded := recordProblem{code: "E337", repository: "api", setting: "commit.branch", text: "is detached"}.err()
	assert.Equal(t, "E337", config.DiagnosticCode(coded))
	assert.EqualError(t, coded, "E337: repository api is detached; change commit.branch")

	uncoded := recordProblem{repository: "sdk", setting: "commit.push", text: "does not push"}.err()
	assert.Empty(t, config.DiagnosticCode(uncoded))
	assert.EqualError(t, uncoded, "repository sdk does not push; change commit.push")

	for _, row := range []struct {
		name   string
		policy repositoryRecordPolicy
		want   string
	}{
		{name: "the control", policy: repositoryRecordPolicy{isControl: true}, want: "commit.branch"},
		{name: "an imported source", policy: repositoryRecordPolicy{isOwnCommitPolicy: true},
			want: "commit.branch in api's own configuration"},
		{name: "a source with an override", want: "repositoryOverrides.api.commit.branch"},
		{name: "a source inheriting the control's policy", policy: repositoryRecordPolicy{isInheritedCommitPolicy: true},
			want: "commit.branch, or repositoryOverrides.api.commit.branch"},
	} {
		assert.Equal(t, row.want, row.policy.commitSetting("api", "branch"), row.name)
	}
}

func TestCheckRecordPolicyReadsTheFleetAndThePlan(t *testing.T) {
	isOff := false
	t.Run("a detached source that would push a release commit", func(t *testing.T) {
		w, rel := recordFixture(t, true, false)
		source := w.byName["source"]
		source.repo.Commit.Push = true
		source.repo.Commit.Verify = &isOff
		recordGit(t, source.repo.Root, "checkout", "-q", "--detach")
		rel.Pkg.Changelog.Enabled = true
		pl := workspaceCommitPlan(t, w, rel)
		require.NoError(t, w.verifyPushBranches(t.Context(), pl))

		err := w.checkRecordPolicy(t.Context(), pl)
		require.Error(t, err)
		assert.Equal(t, "E337", config.DiagnosticCode(err))
		assert.Contains(t, err.Error(), "repository source is detached")
		assert.Contains(t, err.Error(), "repositoryOverrides.source.commit.branch")
	})

	t.Run("a pushed checkpoint naming a source that keeps its record local", func(t *testing.T) {
		w, rel := recordFixture(t, true, true)
		control := w.byName[config.ControlRepository]
		control.repo.Commit.Push = true
		control.repo.Commit.Verify = &isOff
		rel.Pkg.Changelog.Enabled = true
		pl := workspaceCommitPlan(t, w, rel)
		require.NoError(t, w.verifyPushBranches(t.Context(), pl))

		err := w.checkRecordPolicy(t.Context(), pl)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "repository source does not push its release records")
		assert.Contains(t, err.Error(), "repositoryOverrides.source.commit.push")
	})

	t.Run("settings that can carry the plan pass", func(t *testing.T) {
		w, rel := recordFixture(t, true, true)
		rel.Pkg.Changelog.Enabled = true
		pl := workspaceCommitPlan(t, w, rel)
		require.NoError(t, w.verifyPushBranches(t.Context(), pl))
		require.NoError(t, w.checkRecordPolicy(t.Context(), pl))
	})
}
