// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	groupLaneFirstCommand = "primary publish"
	groupLaneLateCommand  = "late publish"
	groupLaneHookCommand  = "preparing hook"
	groupLaneHookContents = "data written by beforePublish"
	groupLaneLateContents = "data written by late publish member"
	groupLaneBudget       = 4
	groupLaneTestTimeout  = 3 * time.Second
)

func groupLanePlan(names ...string) *plan.Plan {
	p := lanePlan(names...)
	space := p.Releases[names[0]].Pkg.Space
	space.PublishScript = []string{groupLaneFirstCommand, groupLaneLateCommand}
	space.StageScriptGroups = map[string][]model.ScriptSpan{
		"publish": {{Settle: model.SettleAny, Members: []model.ScriptMember{
			{Name: "primary", Commands: []string{groupLaneFirstCommand}},
			{Name: "late", Commands: []string{groupLaneLateCommand}},
		}}},
	}
	return p
}

type groupLaneRunner func(context.Context, string, string) error

func (run groupLaneRunner) Run(ctx context.Context, dir, command string, _ []string, _, _ io.Writer) error {
	return run(ctx, dir, command)
}

// groupLaneAudit sees the actual grouped command window, rechecks, and tag
// operations. Its late map is set by the final action of each late member.
type groupLaneAudit struct {
	mu      sync.Mutex
	dir     string
	late    map[string]bool
	started []string
	ended   []string
	checks  map[string][]string
	tags    []string
	errors  []string
}

func (a *groupLaneAudit) PublicationCommandStarted(rel *plan.Release) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.started = append(a.started, rel.Pkg.Name)
}

func (a *groupLaneAudit) PublicationCommandEnded(_ context.Context, rel *plan.Release) {
	a.mu.Lock()
	defer a.mu.Unlock()
	name := rel.Pkg.Name
	if !a.late[name] {
		a.errors = append(a.errors, "command ended before late member: "+name)
	}
	a.ended = append(a.ended, name)
}

func (a *groupLaneAudit) recheck(_ context.Context, rel *plan.Release, overlapping []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.ended) != len(a.started) || len(a.tags) != 0 {
		a.errors = append(a.errors, "revalidation did not observe the drained groups before tagging")
	}
	for _, name := range a.started {
		data, err := os.ReadFile(filepath.Join(a.dir, name))
		if err != nil || string(data) != groupLaneLateContents {
			a.errors = append(a.errors, "revalidation missed the late member write: "+name)
		}
	}
	a.checks[rel.Pkg.Name] = overlapping
	return nil
}

func (a *groupLaneAudit) CreateTag(_ context.Context, name, _, _ string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.checks) != len(a.started) {
		a.errors = append(a.errors, "tagging preceded overlapping revalidations")
	}
	a.tags = append(a.tags, name)
	return nil
}

func (*groupLaneAudit) FindTag(context.Context, string) (gitx.Tag, bool, error) {
	return gitx.Tag{}, false, nil
}

func (*groupLaneAudit) TagExists(context.Context, string) (bool, error) { return false, nil }

func (*groupLaneAudit) ResolveCommit(_ context.Context, rev string) (string, error) {
	return rev, nil
}

func TestGroupedPublishSharesOwnerLaneThroughMemberDrain(t *testing.T) {
	p := groupLanePlan("a", "b")
	ctx, cancel := context.WithTimeout(t.Context(), groupLaneTestTimeout)
	defer cancel()
	audit := &groupLaneAudit{dir: t.TempDir(), late: make(map[string]bool), checks: make(map[string][]string)}
	primaries := map[string]chan struct{}{"a": make(chan struct{}), "b": make(chan struct{})}
	wait := func(ctx context.Context, gate <-chan struct{}) error {
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	runner := groupLaneRunner(func(ctx context.Context, dir, command string) error {
		if command == groupLaneFirstCommand {
			close(primaries[dir])
		}
		for _, pkg := range p.Order {
			if err := wait(ctx, primaries[pkg]); err != nil {
				return err
			}
		}
		if command != groupLaneLateCommand {
			return nil
		}
		if err := os.WriteFile(filepath.Join(audit.dir, dir), []byte(groupLaneLateContents), 0o600); err != nil {
			return err
		}
		audit.mu.Lock()
		audit.late[dir] = true
		audit.mu.Unlock()
		return errors.New("late member fails after its last write")
	})
	e := laneExecutor(nil, groupLaneBudget, true)
	e.Runner, e.Tagger = runner, audit
	e.PublicationCommands, e.AfterPublicationCommand = audit, audit.recheck
	e.BeforePublish = func(context.Context, *plan.Release, []string) error { return nil }
	results := e.Run(ctx, p)

	for _, name := range p.Order {
		require.Equal(t, StatusPublished, results[name].Status, "%s: %v", name, results[name].Err)
	}
	require.ElementsMatch(t, p.Order, audit.started)
	require.ElementsMatch(t, p.Order, audit.ended)
	require.Equal(t, map[string][]string{"a": {"b"}, "b": {"a"}}, audit.checks)
	require.Empty(t, audit.errors)
	require.ElementsMatch(t, []string{"a@1.0.1", "b@1.0.1"}, audit.tags)
}

func TestGroupedPublishDowngradesAfterPreparingHook(t *testing.T) {
	const name = "a"
	p := groupLanePlan(name)
	p.Releases[name].Pkg.Space.BeforePublishScript = []string{groupLaneHookCommand}
	e := laneExecutor(nil, 1, true)
	e.Tagger = nil
	hookOutput := filepath.Join(t.TempDir(), "prepared")
	var commands []string
	e.Runner = groupLaneRunner(func(_ context.Context, _ string, command string) error {
		commands = append(commands, command)
		lanes := e.PublishLanes
		lanes.mu.Lock()
		lane := lanes.lanes[ownerLaneSingleHistoryGroup(p.Releases[name])]
		lanes.mu.Unlock()
		lane.mu.Lock()
		defer lane.mu.Unlock()
		if command == groupLaneHookCommand {
			if lane.writer != nil && lane.writer.pkg == name && len(lane.readers) == 0 {
				return os.WriteFile(hookOutput, []byte(groupLaneHookContents), 0o600)
			}
			return errors.New("beforePublish ran without exclusive access")
		}
		for holder := range lane.commanding {
			if holder.pkg == name && lane.writer == nil && lane.readers[holder] {
				return nil
			}
		}
		return fmt.Errorf("%q ran without a shared command hold", command)
	})
	e.BeforePublish = func(context.Context, *plan.Release, []string) error {
		data, err := os.ReadFile(hookOutput)
		if err != nil {
			return err
		}
		if string(data) != groupLaneHookContents {
			return errors.New("publication validated before the preparing write")
		}
		return nil
	}
	result := e.Run(t.Context(), p)[name]
	require.Equal(t, StatusPublished, result.Status, "%v", result.Err)
	require.Equal(t, []string{groupLaneHookCommand, groupLaneFirstCommand, groupLaneLateCommand}, commands)
}
