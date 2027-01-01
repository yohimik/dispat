// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	groupWinnerCommand   = "winning member"
	groupWriterCommand   = "late writer"
	groupFollowerCommand = "following command"
	groupBoundaryCommand = "next stage"
	groupRefusalCommand  = "failed publication"
)

type groupSuccessorProbe struct {
	writerStarted chan struct{}
	follower      chan struct{}
	writerEnded   atomic.Bool
	boundaryOK    atomic.Bool
}

func (p *groupSuccessorProbe) run(ctx context.Context, _, command string) error {
	switch command {
	case groupWinnerCommand:
		select {
		case <-p.writerStarted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	case groupWriterCommand:
		close(p.writerStarted)
		select {
		case <-p.follower:
			p.writerEnded.Store(true)
			return errors.New("late member fails after its work")
		case <-ctx.Done():
			return ctx.Err()
		}
	case groupFollowerCommand:
		close(p.follower)
		return nil
	case groupBoundaryCommand:
		if !p.writerEnded.Load() {
			return errors.New("crossed the stage boundary while a member still wrote")
		}
		p.boundaryOK.Store(true)
		return nil
	case groupRefusalCommand:
		return errors.New("publisher refused the attempt")
	}
	return nil
}

func TestReleaseGroupSuccessorRunsAtSettlementWithinGuard(t *testing.T) {
	for _, key := range []string{"beforeBuild", "onFail", "login", "syncLock", "publish.adoptPublished.verify"} {
		t.Run(key, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), groupLaneTestTimeout)
			defer cancel()
			members := []model.ScriptMember{{Name: "win", Commands: []string{groupWinnerCommand}},
				{Name: "late", Commands: []string{groupWriterCommand}}}
			args := []string{groupWinnerCommand, groupWriterCommand, groupFollowerCommand}
			space := &model.Space{Name: "libs", StageScriptGroups: map[string][]model.ScriptSpan{
				key: {{Members: members, Settle: model.SettleAny}, {Commands: args[2:]}},
			}}
			want := StatusPublished
			switch key {
			case "beforeBuild":
				space.StageScriptGroups[key] = space.StageScriptGroups[key][:1]
				space.BeforeBuildScript = args[:2]
				space.BuildScript = args[2:]
				space.TestScript = []string{groupBoundaryCommand}
			case "onFail":
				space.BuildScript = []string{groupRefusalCommand}
				space.OnFailScript = args
				want = StatusFailed
			case "login":
				space.LoginScript = args
				space.PublishScript = []string{groupBoundaryCommand}
			case "syncLock":
				space.AutoVersion = &model.AutoVersion{Manifests: model.ScopeNone, SyncLock: args, SyncLockConcurrency: 2}
				space.BuildScript = []string{groupBoundaryCommand}
			case "publish.adoptPublished.verify":
				space.PublishScript = []string{groupRefusalCommand}
				space.AdoptPublished.VerifyScript = args
				space.PostPublishScript = []string{groupBoundaryCommand}
			}
			p, _ := shellPlan(t, space)
			probe := &groupSuccessorProbe{writerStarted: make(chan struct{}), follower: make(chan struct{})}
			e := newExecutor(execSpec{Build: 2, Publish: 2})
			e.Runner = groupLaneRunner(probe.run)
			result := e.Run(ctx, p)["core"]
			require.Equal(t, want, result.Status, "%v", result.Err)
			if key == "onFail" {
				require.True(t, probe.writerEnded.Load(), "the failed package waits for the outcome hook drain")
			} else {
				require.True(t, probe.boundaryOK.Load())
			}
		})
	}
}

func TestReleaseOrdinaryFailureHookStartsAtGroupSettlement(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), groupLaneTestTimeout)
	defer cancel()
	space := &model.Space{Name: "libs", BuildScript: []string{groupRefusalCommand, groupWriterCommand},
		OnFailScript: []string{groupFollowerCommand},
		StageScriptGroups: map[string][]model.ScriptSpan{"build": {{Members: []model.ScriptMember{
			{Name: "fail", Commands: []string{groupRefusalCommand}}, {Name: "late", Commands: []string{groupWriterCommand}},
		}}}}}
	p, _ := shellPlan(t, space)
	probe := &groupSuccessorProbe{writerStarted: make(chan struct{}), follower: make(chan struct{})}
	e := newExecutor(execSpec{Build: 2, Publish: 1})
	e.Runner = groupLaneRunner(func(ctx context.Context, dir, command string) error {
		if command == groupRefusalCommand {
			select {
			case <-probe.writerStarted:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return probe.run(ctx, dir, command)
	})
	result := e.Run(ctx, p)["core"]
	require.Equal(t, StatusFailed, result.Status)
	require.ErrorContains(t, result.Err, "publisher refused the attempt")
	require.True(t, probe.writerEnded.Load(), "failure hook released the late writer before task return")
}
