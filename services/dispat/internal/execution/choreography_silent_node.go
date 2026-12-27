// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"slices"
	"time"
)

const (
	choreographyWaitingForEligibleNodesMessage = "eligible nodes keep the unclaimed task waiting past the admission deadline"
	choreographyWaitingForEligibleNodesField   = "eligibleNodes"
	choreographyWaitingUnknownActivityAge      = "at least %s since first-node restart"
	choreographyWaitingFirstNodeIndex          = 0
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

func (b *FirstNodeBroker) waitingExpiryNodesLocked(task *indexedChoreographyTask) []string {
	var eligible []string
	for node := range b.members {
		if b.isNoClaimEligibleLocked(task.spec, node) {
			eligible = append(eligible, node)
		}
	}
	slices.Sort(eligible)
	return eligible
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
	b.log.Warn().Str(ChoreographyRunLogField, b.binding.Run).Str(ChoreographyTaskLogField, task.spec.Task).
		Interface(choreographyWaitingForEligibleNodesField, members).Msg(choreographyWaitingForEligibleNodesMessage)
}
