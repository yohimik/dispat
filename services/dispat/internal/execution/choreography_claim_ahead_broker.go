// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "github.com/yohimik/kit/pkg/logger"

// Claims held ahead (SPEC §28.2, §28.3). In a compilation run whose
// bootstrap signs them, a node whose capacity is all held by running
// commands may propose one claim more and start its command as soon as one
// of those commands ends. The proposal is an ordinary one, so the first node
// tells it apart only by its capacity: a claim the node's admitted capacity
// does not hold is admitted as held ahead where no claim of that node is held
// ahead already and a claim of that node of at least its weight is charged on
// its capacity. Such a claim is counted apart until the first release of
// another claim of the node of at least its weight; it is then charged on the
// weight that release frees. The charge on a node's capacity therefore never
// exceeds it, at every ledger position, and every reader that replays the
// ledger rebuilds the same charges. The run budget is checked as for any
// claim.

const (
	choreographyClaimAheadAdmittedMessage = "claim admitted ahead of the node's running task; counted apart until the node's next release"
	choreographyClaimAheadReleasedMessage = "released claim held ahead"
	choreographyClaimAheadMovedMessage    = "moved the claim held ahead onto the node's capacity"
	choreographyReleasedTaskLogField      = "releasedTask"
)

// choreographyClaimAhead is the claim of a node counted apart from its
// capacity: the task and claim commit it names and its weight.
type choreographyClaimAhead struct {
	task   string
	claim  string
	weight int
}

// isClaimAheadAdmissibleLocked answers whether a claim of weight by node
// that its admitted capacity does not hold may be admitted as held ahead.
func (b *FirstNodeBroker) isClaimAheadAdmissibleLocked(node string, weight int) bool {
	if !b.claimsAhead || b.nodeUsed[node] > b.nodeCaps[node] {
		return false
	}
	if _, held := b.claimsHeldAhead[node]; held {
		return false
	}
	for _, task := range b.tasks {
		if task.owner == node && task.claim != choreographyBrokerAbsentState && task.spec.Weight >= weight {
			return true
		}
	}
	return false
}

// chargeNodeClaimLocked charges an admitted claim on its node: on the node's
// capacity where it fits, and otherwise apart, as the node's claim held
// ahead, which the caller has found admissible.
func (b *FirstNodeBroker) chargeNodeClaimLocked(node string, task *indexedChoreographyTask, claim string) {
	if b.nodeUsed[node]+task.spec.Weight <= b.nodeCaps[node] {
		b.nodeUsed[node] += task.spec.Weight
		return
	}
	if b.claimsHeldAhead == nil {
		b.claimsHeldAhead = make(map[string]choreographyClaimAhead)
	}
	b.claimsHeldAhead[node] = choreographyClaimAhead{task: task.spec.Task, claim: claim, weight: task.spec.Weight}
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyClaimAheadAdmittedMessage,
			logger.Str(ChoreographyRunLogField, b.binding.Run),
			logger.Str(ChoreographyTaskLogField, task.spec.Task),
			logger.Str(ChoreographyWorkerLogField, node))
	}
}

// releaseNodeClaimLocked releases a claim's charge on its node. The node's
// claim held ahead frees nothing of its capacity when it is released itself,
// and takes over the weight that the release of another claim of the node
// of at least its weight frees.
func (b *FirstNodeBroker) releaseNodeClaimLocked(node string, task *indexedChoreographyTask, claim string) {
	ahead, held := b.claimsHeldAhead[node]
	switch {
	case held && ahead.task == task.spec.Task && ahead.claim == claim:
		delete(b.claimsHeldAhead, node)
		b.logClaimAheadRelease(node, ahead.task, task.spec.Task, choreographyClaimAheadReleasedMessage)
	case held && task.spec.Weight >= ahead.weight:
		delete(b.claimsHeldAhead, node)
		b.nodeUsed[node] -= task.spec.Weight - ahead.weight
		b.logClaimAheadRelease(node, ahead.task, task.spec.Task, choreographyClaimAheadMovedMessage)
	default:
		b.nodeUsed[node] -= task.spec.Weight
	}
}

func (b *FirstNodeBroker) logClaimAheadRelease(node, aheadTask, releasedTask, message string) {
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(message,
			logger.Str(ChoreographyRunLogField, b.binding.Run),
			logger.Str(ChoreographyTaskLogField, aheadTask),
			logger.Str(ChoreographyWorkerLogField, node),
			logger.Str(choreographyReleasedTaskLogField, releasedTask))
	}
}
