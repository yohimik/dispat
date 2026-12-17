// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestFirstNodeWaitsAreMeasuredOnce: a first node frame's wait runs from
// when it first became ready to when it starts, a later readiness question
// does not move it, and it is answered for once.
func TestFirstNodeWaitsAreMeasuredOnce(t *testing.T) {
	waits := newFirstNodeWaits()
	frame := task{pkg: "a", kind: taskVersion}
	waits.ready(frame)
	time.Sleep(3 * firstNodeFrameWaitThreshold)
	waits.ready(frame)

	waited, isWaited := waits.start(frame)
	_, isAgain := waits.start(frame)
	waits.ready(frame)
	_, isAfterEnd := waits.start(frame)

	assert.True(t, isWaited)
	assert.GreaterOrEqual(t, waited, 3*firstNodeFrameWaitThreshold)
	assert.False(t, isAgain, "a frame's wait is answered once")
	assert.False(t, isAfterEnd, "a question about a started frame records nothing")
	_, isUnknown := waits.start(task{pkg: "b", kind: taskVersion})
	assert.False(t, isUnknown)
}
