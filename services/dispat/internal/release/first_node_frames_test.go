// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	firstNodeFrameCount           = 8
	firstNodeSlotPollInterval     = time.Millisecond
	firstNodeFrameDuration        = 2 * time.Millisecond
	firstNodeVersionCommandPrefix = "version "
	firstNodeProviderName         = "core"
)

// pollingNodeSlot is a first node of capacity one whose slot is taken the
// way a durable node slot is: by trying, and trying again after a poll
// interval. polls counts the retries of the version frames alone.
type pollingNodeSlot struct {
	mu       sync.Mutex
	held     bool
	polls    int
	versions map[string]bool
}

func (s *pollingNodeSlot) lifecycle(ctx context.Context, taskID string) (func(context.Context, string) error, error) {
	for {
		s.mu.Lock()
		if !s.held {
			s.held = true
			s.mu.Unlock()
			return func(context.Context, string) error {
				s.mu.Lock()
				s.held = false
				s.mu.Unlock()
				return nil
			}, nil
		}
		if s.versions[taskID] {
			s.polls++
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(firstNodeSlotPollInterval):
		}
	}
}

// newFirstNodeFrameRun is a compiled-shaped run of firstNodeFrameCount
// consumers of one provider whose version frames are all ready at once, on a first node of
// capacity one, with builds delegated and FirstNodeConcurrency as given.
func newFirstNodeFrameRun(concurrency int) (*Executor, *plan.Plan, *fakeRunner, *pollingNodeSlot) {
	names := []string{firstNodeProviderName}
	deps := make(map[string][]string, firstNodeFrameCount)
	for index := range firstNodeFrameCount {
		name := fmt.Sprintf("p%d", index)
		names = append(names, name)
		deps[name] = []string{firstNodeProviderName}
	}
	p := mkPlan(planSpec{Names: names, Deps: deps})
	p.Releases[firstNodeProviderName].Pkg.Space.VersionScript = []string{"version"}
	runner := &fakeRunner{delay: firstNodeFrameDuration}
	slot := &pollingNodeSlot{versions: make(map[string]bool, firstNodeFrameCount)}
	for name := range deps {
		slot.versions[taskGraphID(task{pkg: name, kind: taskVersion})] = true
	}
	e := newExecutor(execSpec{Runner: runner, Tagger: &fakeTagger{}, Changelog: &fakeChangelog{},
		Build: firstNodeFrameCount, Publish: 1})
	e.Remote = &fakeRemote{}
	e.BeginFirstOnlyTask = func(context.Context, string) (func(context.Context, bool, PackageOutcome) error, error) {
		return func(context.Context, bool, PackageOutcome) error { return nil }, nil
	}
	e.BlockFirstOnlyTask = func(context.Context, string, string, PackageOutcome) error { return nil }
	e.BeginLocalAuthorityTask = func(context.Context, string) error { return nil }
	e.BlockLocalAuthorityTask = func(context.Context, string, string, PackageOutcome) error { return nil }
	e.LocalAuthoritySettled = func(context.Context, string, *plan.Release, bool, PackageOutcome) error { return nil }
	e.LocalTaskLifecycle = slot.lifecycle
	e.FirstNodeConcurrency = concurrency
	return e, p, runner, slot
}

// versionFrameOrder is the packages in the order their version frames ran.
func versionFrameOrder(runner *fakeRunner) []string {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	var order []string
	for _, event := range runner.events {
		if name, isVersion := strings.CutPrefix(event, firstNodeVersionCommandPrefix); isVersion {
			order = append(order, name)
		}
	}
	return order
}

// countOutOfOrderStarts is how many frames started after a frame that became
// ready later, the packages' plan order being their ready order here.
func countOutOfOrderStarts(order []string) int {
	count := 0
	for index, name := range order {
		for _, later := range order[:index] {
			if later > name {
				count++
				break
			}
		}
	}
	return count
}

// TestFirstNodeFramesStartInReadyOrder: on a first node of capacity one, the
// version frames that are ready together start one at a time in the order
// they became ready, which is the plan's order, rather than in whatever order
// their polls for the node's slot land.
func TestFirstNodeFramesStartInReadyOrder(t *testing.T) {
	e, p, runner, _ := newFirstNodeFrameRun(1)

	results := e.Run(t.Context(), p)

	for name, result := range results {
		require.Equal(t, StatusPublished, result.Status, "%s: %v", name, result.Err)
	}
	order := versionFrameOrder(runner)
	require.Len(t, order, firstNodeFrameCount)
	assert.True(t, slices.IsSorted(order), "version frames ran in ready order: %v", order)
}

// BenchmarkFirstNodeFrameStarts runs firstNodeFrameCount version frames that
// are ready together on a first node of capacity one, with the frames held to
// the node's capacity (on) and all started at once (off, the behaviour of a
// zero FirstNodeConcurrency). out-of-order-starts counts frames that started
// after a frame that became ready later; slot-polls counts the retries of a
// frame waiting for the slot.
func BenchmarkFirstNodeFrameStarts(b *testing.B) {
	for _, mode := range []struct {
		name        string
		concurrency int
	}{{name: "off", concurrency: 0}, {name: "on", concurrency: 1}} {
		b.Run(mode.name, func(b *testing.B) {
			outOfOrder, polls, runs := 0, 0, 0
			for b.Loop() {
				e, p, runner, slot := newFirstNodeFrameRun(mode.concurrency)
				e.Run(context.Background(), p)
				outOfOrder += countOutOfOrderStarts(versionFrameOrder(runner))
				slot.mu.Lock()
				polls += slot.polls
				slot.mu.Unlock()
				runs++
			}
			b.ReportMetric(float64(outOfOrder)/float64(runs), "out-of-order-starts/op")
			b.ReportMetric(float64(polls)/float64(runs), "slot-polls/op")
		})
	}
}
