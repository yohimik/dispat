// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

// A first node that stops in its probe round leaves its probe branches on
// the coordination mailbox. A node polling its branches finds such a probe
// and answers it first, over the return address the next run of the same
// checkout binds again with another pin, and can miss that run's probe for
// longer than its preflight waits. The next run retires the probes of a run
// it can prove is over: one whose journal it reopened under the checkout's
// gate, so no process of that run is left, and whose probe is an authentic
// assignment of that run's bootstrap. Anything else on the mailbox is left
// as it was found.
const (
	probeRetirePattern          = "refs/heads/" + branchPrefix + "*"
	probeRetireNoBranchesCount  = 0
	probeRetireRetiredMessage   = "probe branches of a run that is over were deleted"
	probeRetireRetainedMessage  = "a probe branch of a run that is over could not be deleted"
	probeRetireSkippedMessage   = "a branch named as a probe is not this run's authentic probe: it is left"
	probeRetireBranchesLogField = "branches"
	probeRetireBranchLogField   = "branch"
	probeRetireRunLogField      = "run"
	probeRetireMissingIdentity  = ""
	probeRetireIdentityError    = "execution: retiring a run's probes needs its run and bootstrap"
	probeRetireListErrorFormat  = "execution: listing probe branches on %s: %w"
	probeRetireFetchErrorFormat = "execution: fetching %d probe branches: %w"
	probeRetireTimedMessage     = "probe branches of a run that is over were read and settled"
	probeRetireReadLogField     = "read"
)

// probeBranchSuffix is what follows `dispat-worker-<node>-` in a probe
// branch's name, exactly as FormatBranch writes it: the date and the random
// suffix. A name that only starts with the node's prefix may belong to a
// node whose name extends this one.
var probeBranchSuffix = regexp.MustCompile(`^[0-9]{8}-` + KindProbe + `-[0-9a-f]{32}$`)

// isProbeBranchOf reports whether branch is named as a probe of node.
func isProbeBranchOf(branch, node string) bool {
	rest, isPrefixed := strings.CutPrefix(branch, FormatBranchPrefix(node))
	return isPrefixed && probeBranchSuffix.MatchString(rest)
}

// OverRunProbes names a run that is over and the mailbox its probes were
// offered on.
type OverRunProbes struct {
	Mailbox      *GitMailbox
	Run          string
	BootstrapOID string
	// Nodes are the nodes the run could have probed, from its signed
	// bootstrap: only branches named as their probes are read.
	Nodes []string
	// MaxDocumentBytes bounds the read of each probe's signed assignment.
	MaxDocumentBytes int64
}

// RetiredProbes is what became of the probe branches of a run that is over:
// those deleted at the exact tips they were read at, and those still present.
type RetiredProbes struct {
	Deleted  []string
	Retained []string
}

// RetireOverRunProbes deletes, at the exact tips it read them at, the probe
// branches whose root is an authentic probe assignment of the named run and
// bootstrap. The caller proves the run is over; this proves the branches are
// that run's. Every branch named as a probe of one of the run's nodes is
// read, one transport batch at a time; a branch of any other name is never
// fetched. What a batch fetched is removed from the local store with it,
// whether the batch could be read or not.
func RetireOverRunProbes(ctx context.Context, opts OverRunProbes) (RetiredProbes, error) {
	if opts.Mailbox == nil || opts.Run == probeRetireMissingIdentity || opts.BootstrapOID == probeRetireMissingIdentity {
		return RetiredProbes{}, fmt.Errorf(probeRetireIdentityError)
	}
	started := time.Now()
	m := opts.Mailbox
	heads, err := m.remote.ListRemoteHeads(ctx, m.endpoint, probeRetirePattern)
	if err != nil {
		return RetiredProbes{}, fmt.Errorf(probeRetireListErrorFormat, gitx.RedactURL(m.endpoint), err)
	}
	named := make([]gitx.RemoteHead, 0, len(heads))
	for _, head := range heads {
		if opts.isNodeProbe(head.Name) {
			named = append(named, head)
		}
	}
	var retired RetiredProbes
	var failures []error
	for start := 0; start < len(named); start += gitx.MaxTransportBatch {
		batch := named[start:min(start+gitx.MaxTransportBatch, len(named))]
		deleted, retained, err := opts.retireBatch(ctx, batch)
		retired.Deleted = append(retired.Deleted, deleted...)
		retired.Retained = append(retired.Retained, retained...)
		if err != nil {
			failures = append(failures, err)
		}
	}
	closeErr := errors.Join(failures...)
	if len(retired.Deleted) > probeRetireNoBranchesCount {
		if outputLog := executionLogger(m.log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
			outputLog.Info(probeRetireRetiredMessage,
				logger.Strs(probeRetireBranchesLogField, retired.Deleted),
				logger.Str(probeRetireRunLogField, opts.Run))
		}
	}
	if len(retired.Retained) > probeRetireNoBranchesCount || closeErr != nil {
		if outputLog := executionLogger(m.log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(probeRetireRetainedMessage,
				logger.Err(closeErr),
				logger.Strs(probeRetireBranchesLogField, retired.Retained),
				logger.Str(probeRetireRunLogField, opts.Run))
		}
	}
	if outputLog := executionLogger(m.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(probeRetireTimedMessage,
			logger.Int(probeRetireReadLogField, len(named)),
			logger.Duration(ChoreographyTookLogField, time.Since(started)),
			logger.Str(probeRetireRunLogField, opts.Run))
	}
	return retired, closeErr
}

// isNodeProbe reports whether branch is named as a probe of one of the
// run's nodes.
func (opts OverRunProbes) isNodeProbe(branch string) bool {
	for _, node := range opts.Nodes {
		if isProbeBranchOf(branch, node) {
			return true
		}
	}
	return false
}

// retireBatch fetches one batch of probe-named branches, deletes those that
// are the run's authentic probes at the tips read, and removes from the
// local store every ref the batch fetched. A fetch that fails retires
// nothing of the batch, and its refs are removed all the same.
func (opts OverRunProbes) retireBatch(ctx context.Context, batch []gitx.RemoteHead) ([]string, []string, error) {
	m := opts.Mailbox
	branches := make([]string, 0, len(batch))
	for _, head := range batch {
		branches = append(branches, head.Name)
	}
	if err := m.Fetch(ctx, branches); err != nil {
		fetched := make([]gitx.BranchLease, 0, len(batch))
		for _, head := range batch {
			fetched = append(fetched, gitx.BranchLease{Branch: head.Name, ExpectedOld: head.OID})
		}
		return nil, nil, errors.Join(fmt.Errorf(probeRetireFetchErrorFormat, len(branches), err),
			m.forgetFetched(ctx, fetched))
	}
	leases := make([]gitx.BranchLease, 0, len(batch))
	for _, head := range batch {
		if !opts.isRunProbe(ctx, head) {
			if outputLog := executionLogger(m.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(probeRetireSkippedMessage,
					logger.Str(probeRetireBranchLogField, head.Name),
					logger.Str(probeRetireRunLogField, opts.Run))
			}
			continue
		}
		leases = append(leases, gitx.BranchLease{Branch: head.Name, ExpectedOld: head.OID})
	}
	outcomes, err := m.Close(ctx, leases)
	var deleted, retained []string
	for _, outcome := range outcomes {
		if outcome.Result == gitx.BranchDeleted {
			deleted = append(deleted, outcome.Branch)
			continue
		}
		retained = append(retained, outcome.Branch)
	}
	return deleted, retained, err
}

// isRunProbe reports whether the branch's root is an authentic probe
// assignment of the run and bootstrap. A tip a party wrote on top of it, the
// claim and result included, does not change whose probe it is.
func (opts OverRunProbes) isRunProbe(ctx context.Context, head gitx.RemoteHead) bool {
	m := opts.Mailbox
	root, err := m.Inspect(ctx, head)
	// A pinned probe's own parents are the run's sources, so the walk stops
	// at the assignment rather than at a root commit.
	for step := 0; err == nil && root.Kind != MessageAssignment && step < m.maxDepth; step++ {
		if root.PreviousOID == probeRetireMissingIdentity {
			return false
		}
		root, err = m.readChainTip(ctx, head.Name, root.PreviousOID)
	}
	if err != nil || root.Kind != MessageAssignment {
		return false
	}
	document, err := m.Read(ctx, root, opts.MaxDocumentBytes)
	if err != nil {
		return false
	}
	var assignment Assignment
	if err := json.Unmarshal(document, &assignment); err != nil {
		return false
	}
	return assignment.Kind == KindProbe && assignment.Task == PreflightTask && assignment.Run == opts.Run &&
		assignment.BootstrapOID == opts.BootstrapOID && assignment.Branch == head.Name
}
