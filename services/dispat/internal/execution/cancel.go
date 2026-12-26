// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// What this party writes onto an attempt's branch after the assignment, and
// the reasons a node's slot is held once an attempt has stopped answering
// (CCME §28.2, §28.6).

import (
	"errors"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// The reasons a node's slot is held and the node taken out of the pool. They
// are an enum because the line that reports one is read by an operator looking
// for which machine to go and look at, and by a CI filter that has to tell a
// killed worker from a run that was interrupted.
const (
	// LeakTaskDeadline is an attempt that did not report within the run's own
	// wait. The work may still be running there, so the slot is not free.
	LeakTaskDeadline = "task-deadline"
	// LeakTransport is an attempt whose branch could not be written or read at
	// all, so nothing is known about what the node is doing.
	LeakTransport = "transport"
)

// errQueueExpired is the one failure of a dispatched attempt that is not a
// failure of its task: an assignment that waited out the run's own wait
// without anybody claiming it, and was then revoked. It is a sentinel because
// the caller's reaction is to place the task again rather than to report
// anything, and because that reaction must not be triggered by a failure that
// merely reads like this one.
var errQueueExpired = errors.New("execution: the assignment was revoked before any node claimed it")

// formatOrchestratorHeader is the header of everything this party writes onto
// an attempt's branch after the assignment itself.
func (c *Coordinator) formatOrchestratorHeader(kind, task string, attempt int,
	node, branch string) Header {
	return Header{
		Protocol: ProtocolVersion, Kind: kind, Run: c.Run,
		PlanDigest: c.PlanDigest, Task: task, Attempt: attempt,
		Generation: c.Generation, Node: node, Branch: branch,
		IssuedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

// forgetOwnedRef drops one ref from the set this run closes at the end,
// because it is already gone.
func (c *Coordinator) forgetOwnedRef(node, branch string) {
	node = c.ownerNode(node, branch)
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := make([]gitx.BranchLease, 0, len(c.owned[node]))
	for _, lease := range c.owned[node] {
		if lease.Branch == branch {
			continue
		}
		kept = append(kept, lease)
	}
	c.owned[node] = kept
}
