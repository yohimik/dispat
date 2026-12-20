// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync"
)

// joinReadStep coalesces the remote reads of one node joining a run. Reading
// the graph carrier and the ledger root lists and fetches the run's ledger
// branch four times and its graph branch once, each a listing and a fetch of
// its own; within the step each branch is listed once and fetched once at
// that tip, and the graph and ledger branches are listed and fetched
// together. Nothing outlives the step, and a reader that has to see a newer
// tip (the graph carrier's coherence retry) forgets the branch first.
type joinReadStep struct {
	mu      sync.Mutex
	tips    map[string]string
	fetched map[string]string
}

type joinReadStepKey struct{}

// withJoinReadStep starts one join's read step on ctx. Only reads may run
// under it: a writer reading its own push back must see the remote.
func withJoinReadStep(ctx context.Context) context.Context {
	return context.WithValue(ctx, joinReadStepKey{}, &joinReadStep{tips: map[string]string{}, fetched: map[string]string{}})
}

func findJoinReadStep(ctx context.Context) *joinReadStep {
	step, _ := ctx.Value(joinReadStepKey{}).(*joinReadStep)
	return step
}

func (s *joinReadStep) tip(branch string) (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tip, found := s.tips[branch]
	return tip, found
}

// areTipsKnown reports whether the step has read every branch already.
func (s *joinReadStep) areTipsKnown(branches []string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, branch := range branches {
		if _, found := s.tips[branch]; !found {
			return false
		}
	}
	return true
}

func (s *joinReadStep) rememberTip(branch, tip string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tips[branch] = tip
}

// isFetched reports whether every branch was fetched in this step at the tip
// the step read for it.
func (s *joinReadStep) isFetched(branches []string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, branch := range branches {
		tip, known := s.tips[branch]
		if !known || tip == "" || s.fetched[branch] != tip {
			return false
		}
	}
	return true
}

func (s *joinReadStep) rememberFetched(branches []string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, branch := range branches {
		if tip, known := s.tips[branch]; known {
			s.fetched[branch] = tip
		}
	}
}

// forget makes the next read of the branch in this step list the remote.
func (s *joinReadStep) forget(branch string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tips, branch)
	delete(s.fetched, branch)
}

// primeJoinReadStep lists the given branches together and fetches the ones
// that exist with one fetch, for the reads of the step that follow.
func (m *GitMailbox) primeJoinReadStep(ctx context.Context, branches []string) error {
	step := findJoinReadStep(ctx)
	if step == nil {
		return nil
	}
	tips, err := m.readRemoteTips(ctx, branches)
	if err != nil {
		return err
	}
	present := make([]string, 0, len(branches))
	for _, branch := range branches {
		step.rememberTip(branch, tips[branch])
		if tips[branch] != "" {
			present = append(present, branch)
		}
	}
	if len(present) == 0 {
		return nil
	}
	if err := m.fetchRefs(ctx, present); err != nil {
		return err
	}
	step.rememberFetched(present)
	return nil
}
