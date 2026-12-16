// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	laneProbePublishCommand = "publish"
	laneProbeHookCommand    = "before-publish"
	laneProbeCommandDelay   = 40 * time.Millisecond
	laneProbeRecordDelay    = 10 * time.Millisecond
)

// laneProbe is a runner and a tagger that watch one owner's publication lane
// from the outside: what runs at the same time as what. A violation is any
// moment a hook or a record shares with a publication command, or two
// records share.
type laneProbe struct {
	mu         sync.Mutex
	commands   map[string]bool
	hooks      int
	records    int
	maxCommand int
	violations []string
	recorded   []string
	started    map[string]time.Time
	hooked     map[string]bool
	// commandDelay and recordDelay are how long a publish command and one
	// record take.
	commandDelay time.Duration
	recordDelay  time.Duration
	maxRecords   int
}

func newLaneProbe() *laneProbe {
	return &laneProbe{commands: make(map[string]bool), started: make(map[string]time.Time),
		hooked: make(map[string]bool), commandDelay: laneProbeCommandDelay, recordDelay: laneProbeRecordDelay}
}

func (p *laneProbe) Run(_ context.Context, dir, command string, _ []string, _, _ io.Writer) error {
	p.mu.Lock()
	switch command {
	case laneProbePublishCommand:
		if p.hooks > 0 || p.records > 0 {
			p.violations = append(p.violations, "publish "+dir+" started beside a hook or a record")
		}
		p.commands[dir] = true
		p.started[dir] = time.Now()
		p.maxCommand = max(p.maxCommand, len(p.commands))
	case laneProbeHookCommand:
		if len(p.commands) > 0 {
			p.violations = append(p.violations, fmt.Sprintf("hook of %s ran beside publish %v", dir, p.commands))
		}
		p.hooks++
	}
	p.mu.Unlock()
	time.Sleep(p.commandDelay)
	p.mu.Lock()
	defer p.mu.Unlock()
	switch command {
	case laneProbePublishCommand:
		delete(p.commands, dir)
	case laneProbeHookCommand:
		p.hooks--
		p.hooked[dir] = true
	}
	return nil
}

func (p *laneProbe) CreateTag(_ context.Context, name, _ string, _ string) error {
	p.mu.Lock()
	if len(p.commands) > 0 || p.hooks > 0 || p.records > 0 {
		p.violations = append(p.violations, fmt.Sprintf("record %s beside commands %v, hooks %d, records %d",
			name, p.commands, p.hooks, p.records))
	}
	p.records++
	p.maxRecords = max(p.maxRecords, p.records)
	p.mu.Unlock()
	time.Sleep(p.recordDelay)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.records--
	p.recorded = append(p.recorded, name)
	return nil
}

func (p *laneProbe) FindTag(context.Context, string) (gitx.Tag, bool, error) {
	return gitx.Tag{}, false, nil
}

func (p *laneProbe) TagExists(context.Context, string) (bool, error) { return false, nil }

func (p *laneProbe) ResolveCommit(_ context.Context, rev string) (string, error) { return rev, nil }

// laneExecutor runs plan p on one owner lane, as a distributed single
// history does with execution.overlapPublications.
func laneExecutor(probe *laneProbe, publish int, isOverlapping bool) *Executor {
	e := newExecutor(execSpec{Build: 4, Publish: publish})
	e.Runner = probe
	e.Tagger = probe
	e.PublishGroup = ownerLaneSingleHistoryGroup
	if isOverlapping {
		e.PublishLanes = NewOwnerLanes()
	}
	return e
}

// lanePlan is n independent packages whose publish is the probe's command.
func lanePlan(names ...string) *plan.Plan {
	p := mkPlan(planSpec{Names: names})
	p.Releases[names[0]].Pkg.Space.BuildScript = nil
	p.Releases[names[0]].Pkg.Space.PublishScript = []string{laneProbePublishCommand}
	return p
}

// withOwnHook gives one package a space of its own whose beforePublish hook
// is the probe's hook command.
func withOwnHook(p *plan.Plan, name string) {
	space := *p.Releases[name].Pkg.Space
	space.Name = name + "-space"
	space.BeforePublishScript = []string{laneProbeHookCommand}
	p.Releases[name].Pkg.Space = &space
}

func TestOwnerLaneOverlapsCommandsWithinTheBudgetAndSerializesRecords(t *testing.T) {
	probe := newLaneProbe()
	p := lanePlan("a", "b", "c")
	results := laneExecutor(probe, 2, true).Run(t.Context(), p)

	for _, name := range []string{"a", "b", "c"} {
		require.Equal(t, StatusPublished, results[name].Status, "%s: %v", name, results[name].Err)
	}
	assert.Empty(t, probe.violations)
	assert.Equal(t, 2, probe.maxCommand, "a publish budget of 2 runs two of three commands at once, never three")
	assert.ElementsMatch(t, []string{"a@1.0.1", "b@1.0.1", "c@1.0.1"}, probe.recorded)
}

func TestOwnerLaneOffKeepsCommandsSerial(t *testing.T) {
	probe := newLaneProbe()
	p := lanePlan("a", "b", "c")
	results := laneExecutor(probe, 3, false).Run(t.Context(), p)

	for _, name := range []string{"a", "b", "c"} {
		require.Equal(t, StatusPublished, results[name].Status, "%s: %v", name, results[name].Err)
	}
	assert.Empty(t, probe.violations)
	assert.Equal(t, 1, probe.maxCommand, "without the setting the publication chain stays whole")
	assert.Equal(t, []string{"a@1.0.1", "b@1.0.1", "c@1.0.1"}, probe.recorded, "records in plan order")
}

func TestOwnerLaneHookNeverOverlapsACommandOfItsOwner(t *testing.T) {
	for range 3 {
		probe := newLaneProbe()
		p := lanePlan("a", "b", "c", "d")
		withOwnHook(p, "b")
		withOwnHook(p, "d")
		results := laneExecutor(probe, 4, true).Run(t.Context(), p)

		for _, name := range []string{"a", "b", "c", "d"} {
			require.Equal(t, StatusPublished, results[name].Status, "%s: %v", name, results[name].Err)
		}
		assert.Empty(t, probe.violations)
	}
}

func TestOwnerLaneRevalidatesEveryPublicationAfterItsHookAndBeforeItsCommand(t *testing.T) {
	probe := newLaneProbe()
	p := lanePlan("a", "b", "c")
	withOwnHook(p, "b")
	e := laneExecutor(probe, 3, true)
	var mu sync.Mutex
	checks := map[string]int{}
	e.BeforePublish = func(_ context.Context, rel *plan.Release) error {
		mu.Lock()
		defer mu.Unlock()
		checks[rel.Pkg.Name]++
		probe.mu.Lock()
		defer probe.mu.Unlock()
		if _, running := probe.started[rel.Pkg.Name]; running {
			return errors.New("checked after its own command started")
		}
		if rel.Pkg.Name == "b" && !probe.hooked["b"] {
			return errors.New("checked before its beforePublish hook ended")
		}
		return nil
	}
	results := e.Run(t.Context(), p)

	for _, name := range []string{"a", "b", "c"} {
		require.Equal(t, StatusPublished, results[name].Status, "%s: %v", name, results[name].Err)
	}
	assert.Equal(t, map[string]int{"a": 1, "b": 1, "c": 1}, checks, "one fresh check per publication")
	assert.Empty(t, probe.violations)
}

func TestOwnerLaneLockLostDuringOverlapStartsNoNewCommandAndRecordsTheOneInFlight(t *testing.T) {
	probe := newLaneProbe()
	p := lanePlan("a", "b")
	e := laneExecutor(probe, 2, true)
	inFlight := make(chan struct{})
	var once sync.Once
	e.BeforePublish = func(_ context.Context, rel *plan.Release) error {
		if rel.Pkg.Name == "a" {
			once.Do(func() { close(inFlight) })
			return nil
		}
		<-inFlight
		// a's check passed and its command is now in flight.
		time.Sleep(laneProbeCommandDelay / 4)
		return ErrLockLost
	}
	results := e.Run(t.Context(), p)

	require.Equal(t, StatusPublished, results["a"].Status, "%v", results["a"].Err)
	assert.Equal(t, StatusFailed, results["b"].Status)
	assert.Contains(t, probe.recorded, "a@1.0.1", "the publication in flight is still recorded")
	assert.NotContains(t, probe.started, "b", "no publication starts after the lock is gone")
}

func TestOwnerLaneInputChangedDuringOverlapIsACriticalOfARecordedPublication(t *testing.T) {
	probe := newLaneProbe()
	p := lanePlan("a", "b")
	e := laneExecutor(probe, 2, true)
	var mu sync.Mutex
	rechecked := map[string][]string{}
	e.AfterPublicationCommand = func(_ context.Context, rel *plan.Release, overlapped []string) error {
		mu.Lock()
		defer mu.Unlock()
		rechecked[rel.Pkg.Name] = overlapped
		probe.mu.Lock()
		defer probe.mu.Unlock()
		if len(probe.commands) > 0 {
			return errors.New("rechecked while a command of the owner still ran")
		}
		if rel.Pkg.Name == "a" {
			return fmt.Errorf("E234 stand-in: %s", strings.Join(overlapped, ","))
		}
		return nil
	}
	results := e.Run(t.Context(), p)

	require.Equal(t, StatusPublished, results["a"].Status)
	require.Equal(t, StatusPublished, results["b"].Status)
	assert.Equal(t, map[string][]string{"a": {"b"}, "b": {"a"}}, rechecked)
	require.Len(t, results["a"].Critical, 1)
	assert.Contains(t, results["a"].Critical[0].Error(), publicationInputChangedDiagnosticCode)
	assert.Empty(t, results["b"].Critical)
	assert.ElementsMatch(t, []string{"a@1.0.1", "b@1.0.1"}, probe.recorded, "no record is withheld")
	assert.True(t, slices.Contains(probe.recorded, "a@1.0.1"))
}
