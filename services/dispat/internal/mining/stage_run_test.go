//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func fixtureStageGroup(mode string, first, second []string) []model.ScriptSpan {
	return []model.ScriptSpan{{Settle: mode, Members: []model.ScriptMember{
		{Name: "first", Commands: first}, {Name: "second", Commands: second},
	}}}
}

func fixtureGroupedMinedFrame(mode string) release.StageFrame {
	return release.StageFrame{
		BeforeSpans:  fixtureStageGroup(model.SettleAll, []string{"before-one"}, []string{"before-two"}),
		CommandSpans: fixtureStageGroup(mode, []string{"fail", "must-not-run"}, []string{"after-failure"}),
		AfterSpans:   fixtureStageGroup(model.SettleAll, []string{"post-one"}, []string{"post-two"}),
	}
}

func fixtureGroupedMineWork(mode string) Work {
	frame := fixtureGroupedMinedFrame(mode)
	return Work{
		ID: "0123456789abcdef0123456789abcdef", Run: "release", Task: "fixture:build",
		Directory: ".", Count: 1, Attempt: 1, ExpiresAt: 1800000000,
		Listings: []string{"DISPAT_PACKAGE=fixture", "DISPAT_STAGE=build"},
		Outputs:  []string{"dist"}, Terms: Offer{Reward: "5 S", GroupReward: "5 S",
			TimeoutSeconds: 30, MaximumMiners: 1, Matches: 1, IsPrivate: true},
		BeforeSpans: frame.BeforeSpans, CommandSpans: frame.CommandSpans, AfterSpans: frame.AfterSpans,
	}
}

func TestGroupedMinedReleaseRecipeBindsEachPhase(t *testing.T) {
	base := fixtureGroupedMineWork(model.SettleAny)
	spec, err := jobSpec(base)
	require.NoError(t, err)
	require.False(t, spec.Bonded)
	for _, phase := range []string{"before", "command", "after"} {
		t.Run(phase, func(t *testing.T) {
			changed := fixtureGroupedMineWork(model.SettleAny)
			switch phase {
			case "before":
				changed.BeforeSpans[0].Members[0].Commands[0] = "different-before"
			case "command":
				changed.CommandSpans[0].Settle = model.SettleRace
			case "after":
				changed.AfterSpans[0].Members[1].Commands[0] = "different-after"
			}
			got, err := jobSpec(changed)
			require.NoError(t, err)
			require.NotEqual(t, spec.Recipe, got.Recipe)
			require.Equal(t, spec.Policy, got.Policy)
			require.Equal(t, spec.Task, got.Task)
			require.Equal(t, spec.Reward, got.Reward)
		})
	}
}

func TestGroupedMinedReleaseOwnsItsFrameBytes(t *testing.T) {
	frame := release.StageFrame{Before: []string{"ordinary before"},
		CommandSpans: fixtureStageGroup(model.SettleAny, []string{"first"}, []string{"second"})}
	work := Work{Task: "fixture:build", Count: 1, Listings: []string{"DISPAT_STAGE=build"}}
	require.NoError(t, work.setGroupedStage(frame))
	before, err := json.Marshal(work.offerBody())
	require.NoError(t, err)
	frame.Before[0] = "changed ordinary command"
	frame.CommandSpans[0].Settle = model.SettleRace
	frame.CommandSpans[0].Members[0].Name = "changed member"
	frame.CommandSpans[0].Members[0].Commands[0] = "changed group command"
	after, err := json.Marshal(work.offerBody())
	require.NoError(t, err)
	require.Equal(t, before, after)
}

type fixtureMinedStageRunner struct {
	root     string
	mu       sync.Mutex
	seen     []string
	captures map[string]string
	failure  string
}

func (r *fixtureMinedStageRunner) Run(_ context.Context, dir, command string, env []string, _, _ io.Writer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if dir != r.root {
		return errors.New("stage changed checkout")
	}
	r.seen = append(r.seen, command)
	if command == r.failure {
		return script.ErrProcessGroupUnsettled
	}
	if r.captures == nil {
		r.captures = make(map[string]string)
	}
	for _, entry := range env {
		path, ok := strings.CutPrefix(entry, "DISPAT_OUTPUT=")
		if !ok {
			continue
		}
		if filepath.Dir(path) != filepath.Dir(dir) {
			return errors.New("output file left the monitored assignment")
		}
		r.captures[command] = path
		if err := os.WriteFile(path, []byte("NO_RETURN=value\n"), 0o600); err != nil {
			return err
		}
	}
	if command == "fail" || command == "must-not-run" {
		return errors.New("member command failed")
	}
	return os.WriteFile(filepath.Join(dir, "dist", command), []byte(command), 0o600)
}

func testPreparedGroupedMine(t *testing.T, root string, work Work, runner script.Runnerx) preparedRun {
	t.Helper()
	require.NoError(t, work.checkGroupedStage())
	listings, err := script.NewMinerListings(work.Listings)
	require.NoError(t, err)
	parts, err := buildGroupedMiningStage(work, listings, func(script.MinerListings) (script.Runnerx, error) {
		return runner, nil
	})
	require.NoError(t, err)
	return preparedRun{root: root, workdir: root, job: work, stage: parts, groupedRunner: release.RunMinedStage}
}

func TestGroupedMinedReleaseSettlesInsideOnePreparedStage(t *testing.T) {
	for _, row := range []struct {
		mode    string
		success bool
	}{
		{mode: model.SettleAll},
		{mode: model.SettleAny, success: true},
		{mode: model.SettleRace},
	} {
		t.Run(row.mode, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "source")
			require.NoError(t, os.Mkdir(root, 0o700))
			require.NoError(t, os.Mkdir(filepath.Join(root, "dist"), 0o700))
			runner := &fixtureMinedStageRunner{root: root}
			frame := testPreparedGroupedMine(t, root, fixtureGroupedMineWork(row.mode), runner)
			result, err := frame.run(t.Context(), "one-approved-stage", func() error { return nil })
			require.NoError(t, err)
			require.Equal(t, row.success, result.Success)
			want := []string{"before-one", "before-two", "fail", "after-failure"}
			if row.success {
				want = append(want, "post-one", "post-two")
			}
			require.Equal(t, want, runner.seen, "one reserved slot, one checkout and each selected member once")
			require.Len(t, runner.captures, len(want))
			require.NotEqual(t, runner.captures["fail"], runner.captures["after-failure"])
			for _, path := range runner.captures {
				require.NoFileExists(t, path)
			}
			if !row.success {
				require.Empty(t, result.Artifacts, "the released miner returns declared files only on success")
				return
			}
			var paths []string
			for _, file := range result.Artifacts {
				paths = append(paths, file.Path)
				require.Equal(t, filepath.Base(file.Path), string(file.Data))
			}
			require.ElementsMatch(t, []string{"dist/before-one", "dist/before-two", "dist/after-failure",
				"dist/post-one", "dist/post-two"}, paths)
		})
	}
}

func TestGroupedMinedReleaseBeforeAndPostHooksSettle(t *testing.T) {
	for _, phase := range []string{"before", "post"} {
		for _, mode := range []string{model.SettleAll, model.SettleAny, model.SettleRace} {
			t.Run(phase+"/"+mode, func(t *testing.T) {
				root := filepath.Join(t.TempDir(), "source")
				require.NoError(t, os.Mkdir(root, 0o700))
				require.NoError(t, os.Mkdir(filepath.Join(root, "dist"), 0o700))
				work := fixtureGroupedMineWork(mode)
				work.BeforeSpans = []model.ScriptSpan{{Commands: []string{"plain-before"}}}
				work.CommandSpans = []model.ScriptSpan{{Commands: []string{"plain-build"}}}
				work.AfterSpans = []model.ScriptSpan{{Commands: []string{"plain-post"}}}
				hook := fixtureStageGroup(mode, []string{"fail"}, []string{"after-failure"})
				want := []string{"fail", "after-failure"}
				if phase == "before" {
					work.BeforeSpans = hook
					if mode == model.SettleAny {
						want = append(want, "plain-build", "plain-post")
					}
				} else {
					work.AfterSpans = hook
					want = append([]string{"plain-before", "plain-build"}, want...)
				}
				runner := &fixtureMinedStageRunner{root: root}
				frame := testPreparedGroupedMine(t, root, work, runner)
				result, err := frame.run(t.Context(), "one-approved-stage", func() error { return nil })
				require.NoError(t, err)
				require.Equal(t, mode == model.SettleAny, result.Success)
				require.Equal(t, want, runner.seen)
			})
		}
	}
}

func TestGroupedMinedReleaseCannotMaskUnsettledOrStorageFailures(t *testing.T) {
	storageErr := errors.New("fixture storage exceeded")
	for _, want := range []error{script.ErrProcessGroupUnsettled, storageErr} {
		t.Run(want.Error(), func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "source")
			require.NoError(t, os.MkdirAll(filepath.Join(root, "dist"), 0o700))
			work := fixtureGroupedMineWork(model.SettleRace)
			work.BeforeSpans, work.AfterSpans = nil, nil
			work.CommandSpans = fixtureStageGroup(model.SettleRace, []string{"winner"}, []string{"late"})
			runner := &fixtureMinedStageRunner{root: root}
			if want == script.ErrProcessGroupUnsettled {
				runner.failure = "late"
			}
			frame := testPreparedGroupedMine(t, root, work, runner)
			result, err := frame.run(t.Context(), "one-approved-stage", func() error {
				if want == storageErr && len(runner.seen) == 2 {
					return storageErr
				}
				return nil
			})
			require.ErrorIs(t, err, want)
			require.Equal(t, []string{"winner", "late"}, runner.seen)
			require.Empty(t, result.Artifacts)
			require.False(t, result.Success)
		})
	}
}

func TestGroupedMinedReleaseRefusesInvalidDirectBoundaries(t *testing.T) {
	base := fixtureGroupedMineWork(model.SettleAny)
	for _, test := range []struct {
		name   string
		change func(*Work)
	}{
		{name: "privileged phase", change: func(w *Work) {
			w.Listings, w.Task = []string{"DISPAT_STAGE=publish"}, "fixture:publish"
		}},
		{name: "stage override", change: func(w *Work) { w.Listings = []string{"DISPAT_STAGE=test"} }},
		{name: "Buildx marker", change: func(w *Work) {
			w.CommandSpans = fixtureStageGroup(model.SettleAny, []string{models.BuildCommand}, []string{"true"})
		}},
		{name: "folded duplicate", change: func(w *Work) {
			w.CommandSpans = []model.ScriptSpan{{Members: []model.ScriptMember{
				{Name: "s", Commands: []string{"echo 1"}}, {Name: "ſ", Commands: []string{"echo 2"}},
			}}}
		}},
		{name: "blank command", change: func(w *Work) {
			w.CommandSpans = fixtureStageGroup(model.SettleAny, []string{" "}, []string{"true"})
		}},
		{name: "bonded group", change: func(w *Work) { w.Terms.IsBonded = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			work := base
			test.change(&work)
			_, err := jobSpec(work)
			require.Error(t, err)
			_, err = prepareRun(t.Context(), filepath.Join(t.TempDir(), "missing"), work, script.MinerLimits{}, zerolog.Nop())
			require.Error(t, err)
			require.False(t, os.IsNotExist(err), "frame validation precedes checkout preparation")
		})
	}
	plain := Work{ID: base.ID, Run: base.Run, Task: base.Task, Commands: []string{"flat"},
		Count: base.Count, Attempt: base.Attempt, ExpiresAt: base.ExpiresAt, Terms: base.Terms}
	spec, err := jobSpec(plain)
	require.NoError(t, err)
	job := marketapi.JobView{ID: "0x" + strings.Repeat("a", 64), Recipe: wireDigest(spec.Recipe), Policy: wireDigest(spec.Policy)}
	legacy, err := offerLocation(plain)
	require.NoError(t, err)
	_, err = announcedOfferFor(legacy, job, legacyMiningTiming.Job)
	require.NoError(t, err)
	shadow := signedStageOfferBody(t, plain, `,"commandSpans":`+stageOfferTestSpans)
	raw := offerLocationPrefix + base64.RawURLEncoding.EncodeToString(shadow)
	for _, allow := range []bool{false, true} {
		_, err = decodeAnnouncedOffer(raw, job, legacyMiningTiming.Job, allow)
		require.ErrorContains(t, err, invalidOfferError)
	}
	base.Terms.IsBonded = false
	spec, err = jobSpec(base)
	require.NoError(t, err)
	job.Recipe, job.Policy = wireDigest(spec.Recipe), wireDigest(spec.Policy)
	location, err := offerLocation(base)
	require.NoError(t, err)
	_, err = announcedOfferFor(location, job, legacyMiningTiming.Job)
	require.ErrorContains(t, err, invalidOfferError)
	decoded, err := decodeAnnouncedOffer(location, job, legacyMiningTiming.Job, true)
	require.NoError(t, err)
	got, err := json.Marshal(decoded.CommandSpans)
	require.NoError(t, err)
	want, err := json.Marshal(base.CommandSpans)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))
}

var errFixtureStageJobOpened = errors.New("stop after observing the paid job opening")

type fixtureStageOpeningChain struct {
	Chainx
	opened []Work
}

func (c *fixtureStageOpeningChain) Open(_ context.Context, work Work) (string, error) {
	c.opened = append(c.opened, work)
	return "", errFixtureStageJobOpened
}

func TestGroupedMinedReleaseOpensOneNonBondedJob(t *testing.T) {
	repo, _ := localMailbox(t)
	ctx := t.Context()
	_, err := repo.git(ctx, nil, "commit", "--allow-empty", "-qm", "fixture")
	require.NoError(t, err)
	_, err = repo.git(ctx, nil, "remote", "add", "origin", repo.source)
	require.NoError(t, err)
	cfg := &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{
		Enabled: true, Releases: true, Visibility: "private", Sonic: &models.SonicConfig{},
		MinerKeys: map[string]string{"fixture": repo.identity()},
		Rewards:   &models.RewardConfig{PerTask: "5 S", MaximumPerRun: "10 S"},
	}}
	session := NewSession(repo.dir, cfg, zerolog.Nop(), true)
	require.NotNil(t, session)
	chain := &fixtureStageOpeningChain{}
	session.once.Do(func() { session.key, session.chain = repo.private, chain })
	image := "fixture.invalid/image@sha256:" + strings.Repeat("a", 64)
	manifest := "fixture.invalid/image@sha256:" + strings.Repeat("b", 64)
	session.images.Store(image, func() (imagePins, error) { return imagePins{image, manifest}, nil })
	frame := fixtureGroupedMinedFrame(model.SettleAny)
	task := Task{Name: "fixture:build", Dir: repo.dir, Frame: &frame,
		Runtime:  &models.Runtime{Type: models.RuntimeDocker, Image: image},
		Listings: []string{"DISPAT_PACKAGE=fixture", "DISPAT_STAGE=build"}, Outputs: []string{"dist"}}
	require.ErrorIs(t, session.Execute(ctx, task), errFixtureStageJobOpened)
	require.Len(t, chain.opened, 1, "one posting attempt for the whole stage")
	work := chain.opened[0]
	require.Equal(t, 1, work.Count)
	require.Zero(t, work.Index)
	require.False(t, work.Terms.IsBonded)
	require.Equal(t, "5 S", work.Terms.GroupReward)
	require.Equal(t, "5 S", work.Terms.Reward)
	require.Equal(t, frame.BeforeSpans, work.BeforeSpans)
	require.Equal(t, frame.CommandSpans, work.CommandSpans)
	require.Equal(t, frame.AfterSpans, work.AfterSpans)

	// Ordinary sharding keeps its released partition count and reward split.
	task.Outputs = nil
	task.Rule.Shards = &models.Shards{Count: 2}
	grouped, err := session.prepare(ctx, task)
	require.NoError(t, err)
	require.Equal(t, 2, grouped.Count)
	require.Equal(t, "5 S", grouped.Terms.GroupReward)
	require.Equal(t, "2.5 S", grouped.Terms.Reward)
	grouped.Index = 1
	require.NoError(t, grouped.checkGroupedStage())
	grouped.Outputs = []string{"dist"}
	require.ErrorContains(t, grouped.checkGroupedStage(), unboundedShardsError)

	task.Frame, task.Commands = nil, []string{"ordinary"}
	ordinary, err := session.prepare(ctx, task)
	require.NoError(t, err)
	require.Equal(t, 2, ordinary.Count)
	require.Equal(t, "5 S", ordinary.Terms.GroupReward)
	require.Equal(t, "2.5 S", ordinary.Terms.Reward)
	require.Len(t, chain.opened, 1, "preparation has no posting effects")
}
