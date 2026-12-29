// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
	"slices"
	"time"
)

const (
	choreographyWaitingForEligibleNodesMessage = "eligible nodes keep the unclaimed task waiting past the admission deadline"
	choreographyWaitingForEligibleNodesField   = "eligibleNodes"
	choreographyWaitingUnknownActivityAge      = "at least %s since first-node restart"
	choreographyWaitingFirstNodeIndex          = 0
	choreographyLivenessReplaying              = true
	choreographyLivenessReplayComplete         = false
	choreographyLivenessNoAcceptedWeight       = 0
	choreographyWarningRecorded                = true
)

type choreographyMemberActivity struct {
	admittedAt     time.Time
	lastAcceptedAt time.Time
}

type choreographyWaitingNode struct {
	Node              string `json:"node"`
	SinceLastActivity string `json:"sinceLastActivity"`
}

func (b *FirstNodeBroker) choreographyNow() time.Time {
	if b.clock != nil {
		return b.clock.Now()
	}
	return time.Now()
}

func (b *FirstNodeBroker) noteMemberActivityLocked(node string) {
	activity := b.memberActivity[node]
	activity.lastAcceptedAt = b.choreographyNow()
	b.memberActivity[node] = activity
}

// Only durable graph and capacity transitions update these anchors. On
// recovery they are at or before firstNodeStartedAt.
func (b *FirstNodeBroker) dischargeEdgeLocked(task *indexedChoreographyTask) {
	task.remaining--
	if task.remaining == choreographyBrokerNoClaimableEdges && b.executionStarted && !b.replaying {
		task.readyAt = b.choreographyNow()
	}
}

func (b *FirstNodeBroker) releaseChoreographyBudgetLocked(task *indexedChoreographyTask, node, claimOID string) {
	b.used[task.spec.Budget] -= task.spec.Weight
	b.releaseNodeClaimLocked(node, task, claimOID)
	b.budgetReleasedAt = b.choreographyNow()
}

// Only a signed RetryReady can open a fresh no-claim window for a later
// attempt. A contact-loss transition keeps the unresolved pickup charged.
func (b *FirstNodeBroker) reopenForSignedRetryLocked(task *indexedChoreographyTask) {
	task.attempt++
	task.retryReadyOID = task.tip
	if !b.replaying {
		task.readyAt = b.choreographyNow()
	}
}

func (task *indexedChoreographyTask) hasSignedRetryBase() bool {
	return task.attempt > choreographyNoClaimFirstAttempt &&
		task.attempt <= task.spec.EffectiveMaxAttempts() &&
		task.retryReadyOID != choreographyNoClaimNoIdentity && task.tip == task.retryReadyOID
}

// The cutoff is the latest end of any eligible idle node's window, even
// after the window has elapsed. A busy node instead waits for settlement.
func (b *FirstNodeBroker) waitingExpiryNodesLocked(task *indexedChoreographyTask,
	now time.Time) ([]string, time.Time) {
	window := time.Duration(b.joinPolicy.AdmissionDurationSeconds) * time.Second
	common := laterChoreographyAnchor(b.firstNodeStartedAt, b.initialTasksReadyAt, task.readyAt, b.budgetReleasedAt)
	var eligible []string
	var recheckAt time.Time
	var waitsForSettlement bool
	for node := range b.members {
		if !b.isNoClaimEligibleLocked(task.spec, node) {
			continue
		}
		// Only accepted nonvirtual attempts carry positive run weight. It
		// stays charged after contact loss and before an exact settlement.
		if b.nodeUsed[node] > choreographyLivenessNoAcceptedWeight {
			eligible = append(eligible, node)
			waitsForSettlement = true
			continue
		}
		activity := b.memberActivity[node]
		until := laterChoreographyAnchor(common, activity.admittedAt, activity.lastAcceptedAt).Add(window)
		recheckAt = laterChoreographyAnchor(recheckAt, until)
		if now.Before(until) {
			eligible = append(eligible, node)
		}
	}
	if waitsForSettlement {
		// Every exact release already wakes the observer.
		recheckAt = time.Time{}
	}
	slices.Sort(eligible)
	return eligible, recheckAt
}

func laterChoreographyAnchor(instants ...time.Time) time.Time {
	var latest time.Time
	for _, instant := range instants {
		if instant.After(latest) {
			latest = instant
		}
	}
	return latest
}

// The liveness timer is separate from the indexed event read. Moving it
// after a join or budget release must not restart that read.
func (b *FirstNodeBroker) admissionRecheckTimer(deadline time.Time) (<-chan time.Time, func()) {
	if deadline.IsZero() {
		return nil, func() {}
	}
	delay := deadline.Sub(b.choreographyNow())
	if b.clock != nil {
		timer := b.clock.NewTimer(delay)
		return timer.Channel(), func() { timer.Stop() }
	}
	timer := time.NewTimer(delay)
	return timer.C, func() { timer.Stop() }
}

func (b *FirstNodeBroker) warnWaitingForNodesLocked(task *indexedChoreographyTask, nodes []string, now time.Time) {
	if task.warnedWaitingForNode {
		return
	}
	task.warnedWaitingForNode = choreographyWarningRecorded
	members := make([]choreographyWaitingNode, len(nodes))
	for index, node := range nodes {
		activity := b.memberActivity[node]
		last := activity.lastAcceptedAt
		if last.IsZero() {
			last = activity.admittedAt
		}
		age := fmt.Sprintf(choreographyWaitingUnknownActivityAge, now.Sub(b.firstNodeStartedAt))
		if !last.IsZero() {
			age = now.Sub(last).String()
		}
		members[index] = choreographyWaitingNode{Node: node, SinceLastActivity: age}
	}
	if outputLog := executionLogger(b.log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
		outputLog.Warn(choreographyWaitingForEligibleNodesMessage,
			logger.Str(ChoreographyRunLogField, b.binding.Run),
			logger.Str(ChoreographyTaskLogField, task.spec.Task),
			logger.Any(choreographyWaitingForEligibleNodesField, members))
	}
}
