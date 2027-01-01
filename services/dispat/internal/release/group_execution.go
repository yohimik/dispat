// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"sync"
	"sync/atomic"

	"github.com/yohimik/dispat/services/dispat/internal/script"
)

// GroupExecution shares execution slots and joins late group members across a
// frame's sequences. A single owner starts the sequences and joins remaining
// members before handing off the checkout. Use NewGroupExecution to make a
// scope before assigning it to a Sequence.
type GroupExecution struct {
	slots     chan struct{}
	drains    sync.WaitGroup
	unsettled atomic.Bool
}

// NewGroupExecution makes at least one group member slot available to a frame.
func NewGroupExecution(parallelism int) *GroupExecution {
	return &GroupExecution{slots: make(chan struct{}, max(1, parallelism))}
}

// Wait joins work remaining from completed sequences. Call after the frame
// stops starting sequences, or at a boundary before starting the next one.
func (g *GroupExecution) Wait() {
	if g != nil {
		g.drains.Wait()
	}
}

// IsUnsettled reports whether any command failed to prove that its processes
// stopped. After Wait this includes every late member, whatever won settlement.
func (g *GroupExecution) IsUnsettled() bool {
	return g != nil && g.unsettled.Load()
}

func (g *GroupExecution) drainError() error {
	g.Wait()
	if g.IsUnsettled() {
		return script.ErrProcessGroupUnsettled
	}
	return nil
}
