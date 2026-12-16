// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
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
	e.BeforePublish = func(_ context.Context, rel *plan.Release, _ []string) error {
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

// lateWriteRunner runs two overlapping publish commands: first's ends as soon
// as second's has started, and second's then waits lateWriteDelay before it
// writes into one of first's relevant inputs and ends (vector 19b).
type lateWriteRunner struct {
	first, second string
	secondStarted chan struct{}
	firstEnded    chan struct{}
	mu            sync.Mutex
	isWritten     bool
}

// lateWriteDelay is how long the second command still runs after the first
// ended before it writes: long enough that a revalidation taken right after
// the first command would already have run.
const lateWriteDelay = 50 * time.Millisecond

func newLateWriteRunner(first, second string) *lateWriteRunner {
	return &lateWriteRunner{first: first, second: second,
		secondStarted: make(chan struct{}), firstEnded: make(chan struct{})}
}

func (r *lateWriteRunner) Run(_ context.Context, dir, command string, _ []string, _, _ io.Writer) error {
	if command != laneProbePublishCommand {
		return nil
	}
	switch dir {
	case r.first:
		<-r.secondStarted
		close(r.firstEnded)
	case r.second:
		close(r.secondStarted)
		<-r.firstEnded
		time.Sleep(lateWriteDelay)
		r.mu.Lock()
		r.isWritten = true
		r.mu.Unlock()
	}
	return nil
}

func (r *lateWriteRunner) hasWritten() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.isWritten
}

func TestOwnerLaneRecheckSeesAWriteThatLandsAfterItsOwnCommandEnded(t *testing.T) {
	probe := newLaneProbe()
	runner := newLateWriteRunner("a", "b")
	p := lanePlan("a", "b")
	e := laneExecutor(probe, 2, true)
	e.Runner = runner
	e.AfterPublicationCommand = func(_ context.Context, rel *plan.Release, overlapped []string) error {
		if rel.Pkg.Name == runner.first && runner.hasWritten() {
			return fmt.Errorf("E234 stand-in: %s", strings.Join(overlapped, ","))
		}
		return nil
	}
	results := e.Run(t.Context(), p)

	require.Equal(t, StatusPublished, results["a"].Status, "%v", results["a"].Err)
	require.Equal(t, StatusPublished, results["b"].Status, "%v", results["b"].Err)
	require.Len(t, results["a"].Critical, 1,
		"a's revalidation waits for b's command to end, so it sees the write b made after a's command ended")
	assert.Contains(t, results["a"].Critical[0].Error(), publicationInputChangedDiagnosticCode)
	assert.ElementsMatch(t, []string{"a@1.0.1", "b@1.0.1"}, probe.recorded, "no record is withheld")
}

func TestOwnerLaneLockLostDuringOverlapStartsNoNewCommandAndRecordsTheOneInFlight(t *testing.T) {
	probe := newLaneProbe()
	p := lanePlan("a", "b")
	e := laneExecutor(probe, 2, true)
	inFlight := make(chan struct{})
	var once sync.Once
	e.BeforePublish = func(_ context.Context, rel *plan.Release, _ []string) error {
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

// TestOwnerLaneEntrySaysWhyAPublicationDidNotShare: each publication's debug
// line says how it entered its owner's lane and why: a beforePublish hook
// makes it exclusive, and a publication that writes nothing first shares.
func TestOwnerLaneEntrySaysWhyAPublicationDidNotShare(t *testing.T) {
	probe := newLaneProbe()
	p := lanePlan("a", "b")
	withOwnHook(p, "a")
	e := laneExecutor(probe, 2, true)
	var logs strings.Builder
	var mu sync.Mutex
	e.Log = zerolog.New(zerolog.SyncWriter(&lockedWriter{mu: &mu, w: &logs})).Level(zerolog.DebugLevel)
	results := e.Run(t.Context(), p)
	require.Equal(t, StatusPublished, results["a"].Status)
	require.Equal(t, StatusPublished, results["b"].Status)
	entries := map[string]map[string]any{}
	mu.Lock()
	defer mu.Unlock()
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var fields map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &fields))
		if fields["message"] == executorLaneEntryLogMessage {
			entries[fields["package"].(string)] = fields
		}
	}
	require.Len(t, entries, 2, "one entry line per publication")
	assert.Equal(t, "exclusive", entries["a"][ownerLaneModeLogKey])
	assert.Equal(t, executorLaneReasonHook, entries["a"][executorLaneEntryReasonLogKey])
	assert.Equal(t, "shared", entries["b"][ownerLaneModeLogKey])
	assert.Equal(t, executorLaneReasonNoWrite, entries["b"][executorLaneEntryReasonLogKey])
}

// lockedWriter serializes writes to w.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// orderProbe records, per package, the order of its check, command start
// and end, revalidation and record, for runs whose publish budget is below
// the number of publications.
type orderProbe struct {
	*laneProbe
	mu     sync.Mutex
	events []string
}

func (o *orderProbe) note(event string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.events = append(o.events, event)
}

func (o *orderProbe) Run(ctx context.Context, dir, command string, args []string, stdout, stderr io.Writer) error {
	if command == laneProbePublishCommand {
		o.note("start " + dir)
		defer o.note("end " + dir)
	}
	return o.laneProbe.Run(ctx, dir, command, args, stdout, stderr)
}

func (o *orderProbe) CreateTag(ctx context.Context, name, message, target string) error {
	o.note("record " + strings.Split(name, "@")[0])
	return o.laneProbe.CreateTag(ctx, name, message, target)
}

// ownerLaneBudgetBound bounds a run whose publications must all complete.
const ownerLaneBudgetBound = 10 * time.Second

// TestOwnerLaneCompletesUnderAPublishBudgetBelowThePublicationCount: two
// publications under a budget of 1 and three under a budget of 2 all
// complete within a bound, every publication in the order check, command,
// revalidation where a command overlapped it, record, and no more commands at
// once than the budget. The budget slot is taken before the lane and held to
// the end of the record, so a publication waiting for a slot holds no lane.
func TestOwnerLaneCompletesUnderAPublishBudgetBelowThePublicationCount(t *testing.T) {
	for _, shape := range []struct {
		names  []string
		budget int
	}{{[]string{"a", "b"}, 1}, {[]string{"a", "b", "c"}, 2}} {
		t.Run(fmt.Sprintf("%d publications, budget %d", len(shape.names), shape.budget), func(t *testing.T) {
			probe := &orderProbe{laneProbe: newLaneProbe()}
			e := laneExecutor(probe.laneProbe, shape.budget, true)
			e.Runner, e.Tagger = probe, probe
			e.BeforePublish = func(_ context.Context, rel *plan.Release, _ []string) error {
				probe.note("check " + rel.Pkg.Name)
				return nil
			}
			e.AfterPublicationCommand = func(_ context.Context, rel *plan.Release, _ []string) error {
				probe.note("recheck " + rel.Pkg.Name)
				return nil
			}
			ctx, cancel := context.WithTimeout(t.Context(), ownerLaneBudgetBound)
			defer cancel()
			results := e.Run(ctx, lanePlan(shape.names...))
			require.NoError(t, ctx.Err(), "every publication completed within the bound")
			for _, name := range shape.names {
				require.Equal(t, StatusPublished, results[name].Status, "%s: %v", name, results[name].Err)
				order := []string{}
				for _, event := range probe.events {
					if strings.HasSuffix(event, " "+name) {
						order = append(order, strings.TrimSuffix(event, " "+name))
					}
				}
				expected := []string{"check", "start", "end", "record"}
				if slices.Contains(order, "recheck") {
					expected = []string{"check", "start", "end", "recheck", "record"}
				}
				assert.Equal(t, expected, order, "%s's steps in the engine's order: %v", name, probe.events)
			}
			assert.LessOrEqual(t, probe.maxCommand, shape.budget)
			assert.Empty(t, probe.violations)
		})
	}
}
