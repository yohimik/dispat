// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package execution

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

// SweepMemberID is both the ordinary task identity and a private policy key.
// No two leaves share a dead-package bit. The group retains package:run.
func SweepMemberID(pkg string, index int) string {
	return fmt.Sprintf("%s:run:%08d", pkg, index)
}

// SettledSweepMemberID binds the policy in the existing signed task list.
// All, including an explicit override to all, retains the original identity.
func SettledSweepMemberID(pkg string, index int, mode string) string {
	if mode == model.SettleAll {
		return SweepMemberID(pkg, index)
	}
	return fmt.Sprintf("%s:run:%s:%08d", pkg, mode, index)
}

// SweepMember identifies only canonical task names on independently indexed
// sweep leaves. A release stage with a similar name is never a sweep leaf.
func SweepMember(spec ChoreographyTaskSpec) (string, int, bool) {
	if spec.Kind == KindRun && spec.Package == spec.Task {
		if pkg, index, mode := parseSweepMember(spec.Task); mode != "" {
			return pkg, index, true
		}
	}
	return spec.Package, 0, false
}

func parseSweepMember(task string) (string, int, string) {
	const separator = ":run:"
	pos := strings.LastIndex(task, separator)
	if pos > 0 {
		pkg, tail := task[:pos], task[pos+len(separator):]
		mode := model.SettleAll
		if prefix, number, found := strings.Cut(tail, ":"); found {
			if prefix != model.SettleAny && prefix != model.SettleRace {
				return "", 0, ""
			}
			mode, tail = prefix, number
		}
		index, err := strconv.Atoi(tail)
		if err == nil && index >= 0 && SettledSweepMemberID(pkg, index, mode) == task {
			return pkg, index, mode
		}
	}
	return "", 0, ""
}

// SweepGroupOrder serializes admission, not execution. A task may already have
// returned when a different observer reads the earlier signed decision.
type SweepGroupOrder struct {
	done       map[string]chan struct{}
	mode       string
	decided    atomic.Bool
	unresolved atomic.Bool
}

func NewSweepGroupOrder(pkg string, count int, mode string) *SweepGroupOrder {
	order := &SweepGroupOrder{done: make(map[string]chan struct{}, count), mode: mode}
	for index := range count {
		order.done[SettledSweepMemberID(pkg, index, mode)] = make(chan struct{})
	}
	return order
}

// RejectUnsettledPrefix withholds provisional files when the group
// observer cannot verify a member needed to resolve this package.
func (order *SweepGroupOrder) RejectUnsettledPrefix() { order.unresolved.Store(true) }

// IsUnresolved reports that the signed prefix has no admissible decision.
func (order *SweepGroupOrder) IsUnresolved() bool { return order.unresolved.Load() }

// IsDecided reports whether an earlier terminal has already decided the package.
func (order *SweepGroupOrder) IsDecided() bool { return order.decided.Load() }

func decidesSweep(mode string, passed bool) bool {
	return mode == model.SettleRace || mode == model.SettleAny && passed || mode == model.SettleAll && !passed
}

// Finish follows publication to the group's observer channel. Only the next
// signed terminal may admit files after this point.
func (order *SweepGroupOrder) Finish(id string, failed bool) {
	if decidesSweep(order.mode, !failed) {
		order.decided.Store(true)
	}
	close(order.done[id])
}

// Each signed terminal has a ledger position. If the positions coincide,
// declaration order breaks the tie independently of the observer schedule.
type sweepPosition struct {
	sequence uint64
	index    int
}

func (p sweepPosition) before(next sweepPosition) bool {
	return p.sequence < next.sequence || p.sequence == next.sequence && p.index < next.index
}

func (order *SweepGroupOrder) wait(ctx context.Context, g *GitChoreographyPersist, id string) error {
	if g == nil {
		return fmt.Errorf(compiledStageWaitIdentityErrorFormat, id)
	}
	g.mu.Lock()
	terminal := func(task string) sweepPosition {
		for _, position := range g.taskEventPositionsLocked(task) {
			event := g.events[position]
			switch event.Kind {
			case ChoreographyTerminal, ChoreographyNoClaimExpired, ChoreographyInertCancelled, ChoreographyBlocked:
				_, index, _ := parseSweepMember(task)
				return sweepPosition{event.Sequence, index}
			}
		}
		return sweepPosition{}
	}
	var previous string
	var last sweepPosition
	if own := terminal(id); own.sequence != 0 {
		for other := range order.done {
			if at := terminal(other); at.sequence != 0 && last.before(at) && at.before(own) {
				last, previous = at, other
			}
		}
	}
	g.mu.Unlock()
	if previous == "" {
		return nil
	}
	select {
	case <-order.done[previous]:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// admittedSweepMembers derives the same decision live and after replay. A late
// native claim must not widen the prefix to include later sibling results.
func (c *ChoreographyBindingCache) admittedSweepMembers(id string) ([]string, error) {
	members := c.sweepMembers[id]
	fold := c.terminal[id]
	if len(members) == 0 || fold.Kind == ChoreographyBlocked {
		return nil, nil
	}
	pkg, _, mode := parseSweepMember(members[0])
	if mode == "" || formatSweepTaskName(pkg) != id {
		return nil, fmt.Errorf(choreographyBindingMissingFinalityErrorFormat, id)
	}
	var cutoff sweepPosition
	passed := mode == model.SettleAll
	for index, member := range members {
		if SettledSweepMemberID(pkg, index, mode) != member {
			return nil, fmt.Errorf(choreographyBindingMissingFinalityErrorFormat, member)
		}
		event := c.terminal[member]
		success := event.Succeeded && !c.rejectedOutputs[member]
		at := sweepPosition{event.Sequence, index}
		if event.Sequence != 0 && event.Sequence < fold.Sequence && decidesSweep(mode, success) &&
			(cutoff.sequence == 0 || at.before(cutoff)) {
			cutoff, passed = at, success
		}
	}
	if fold.Succeeded != passed || mode == model.SettleRace && cutoff.sequence == 0 {
		return nil, fmt.Errorf(choreographyBindingMissingFinalityErrorFormat, id)
	}
	var admitted []string
	for index, member := range members {
		event := c.terminal[member]
		at := sweepPosition{event.Sequence, index}
		if cutoff.sequence != 0 && (event.Sequence == 0 || cutoff.before(at)) {
			continue
		}
		if event.Sequence == 0 || event.Sequence >= fold.Sequence ||
			c.pendingNoClaim[member] || c.pendingTask[member] {
			return nil, fmt.Errorf(choreographyBindingMissingFinalityErrorFormat, member)
		}
		if mode == model.SettleAll || at == cutoff {
			admitted = append(admitted, member)
		}
	}
	return admitted, nil
}
