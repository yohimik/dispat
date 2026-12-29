// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

// A node answers the probes it finds in the order of their names, so a probe
// another run left for it, one this run cannot prove is over, can keep it
// from this run's probe for the whole preflight wait. Such a refusal names
// those branches beside the usual explanation.
const (
	probeLeftoverListTimeout   = 10 * time.Second
	probeLeftoverSeparator     = ", "
	probeLeftoverNoneCount     = 0
	probeLeftoverErrorFormat   = "%w; the mailbox also holds unanswered probe branches of another run for this node (%s): a node answers its probes in the order of their names, so one of them may have kept it from this run's probe; where no first node of that run is still running, delete them"
	probeLeftoverListedMessage = "listing the node's other probe branches failed"
	probeLeftoverWorkerField   = "worker"
)

// explainLeftoverProbes adds to explanation, the refusal of a node that
// timed out, the probes of another run its mailbox holds for that node and
// that nobody answered yet, whose tip is still the assignment. It answers
// explanation alone when the timeout is not the cause, when there are none,
// or when they cannot be read. The branches are read through a mailbox of
// their own, whose fetched refs are removed once read, so the run's own
// mailbox is left as it was.
func (c *Coordinator) explainLeftoverProbes(ctx context.Context, node string, err, explanation error) error {
	if !errors.Is(err, context.DeadlineExceeded) {
		return explanation
	}
	mailbox := c.mailboxes[node]
	if mailbox == nil || mailbox.plumbing == nil {
		return explanation
	}
	listCtx, cancel := context.WithTimeout(ctx, probeLeftoverListTimeout)
	defer cancel()
	heads, listErr := mailbox.remote.ListRemoteHeads(listCtx, mailbox.endpoint, FormatBranchPattern(node))
	if listErr != nil {
		if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(probeLeftoverListedMessage,
				logger.Err(listErr),
				logger.Str(probeLeftoverWorkerField, node))
		}
		return explanation
	}
	owned := c.ownedBranchSet()
	var candidates []gitx.RemoteHead
	for _, head := range heads {
		if isProbeBranchOf(head.Name, node) && !owned[head.Name] {
			candidates = append(candidates, head)
		}
	}
	if len(candidates) == probeLeftoverNoneCount {
		return explanation
	}
	reader := NewGitMailbox(mailbox.endpoint, mailbox.plumbing, mailbox.signer, c.Log)
	reader.remote = mailbox.remote
	leftovers := reader.unansweredProbes(listCtx, candidates)
	if len(leftovers) == probeLeftoverNoneCount {
		return explanation
	}
	return fmt.Errorf(probeLeftoverErrorFormat, explanation, strings.Join(leftovers, probeLeftoverSeparator))
}

// unansweredProbes names those of heads whose tip is still the probe's
// assignment, one transport batch at a time, and removes every ref it
// fetched.
func (m *GitMailbox) unansweredProbes(ctx context.Context, heads []gitx.RemoteHead) []string {
	var unanswered []string
	fetched := make([]gitx.BranchLease, 0, len(heads))
	for start := 0; start < len(heads); start += gitx.MaxTransportBatch {
		batch := heads[start:min(start+gitx.MaxTransportBatch, len(heads))]
		branches := make([]string, 0, len(batch))
		for _, head := range batch {
			branches = append(branches, head.Name)
			fetched = append(fetched, gitx.BranchLease{Branch: head.Name, ExpectedOld: head.OID})
		}
		if err := m.Fetch(ctx, branches); err != nil {
			if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(probeLeftoverListedMessage,
					logger.Err(err))
			}
			continue
		}
		for _, head := range batch {
			if tip, err := m.Inspect(ctx, head); err == nil && tip.Kind == MessageAssignment {
				unanswered = append(unanswered, head.Name)
			}
		}
	}
	if err := m.forgetFetched(ctx, fetched); err != nil {
		if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(probeLeftoverListedMessage,
				logger.Err(err))
		}
	}
	return unanswered
}

// ownedBranchSet names every branch this run owns, on every node's mailbox.
func (c *Coordinator) ownedBranchSet() map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	owned := map[string]bool{}
	for _, leases := range c.owned {
		for _, lease := range leases {
			owned[lease.Branch] = true
		}
	}
	return owned
}
