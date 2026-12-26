// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/yohimik/kit/pkg/clock"
)

// TestFirstNodeWaitsAreMeasuredOnce: a first node frame's wait runs from
// when it first became ready to when it starts, a later readiness question
// does not move it, and it is answered for once.
func TestFirstNodeWaitsAreMeasuredOnce(t *testing.T) {
	clk := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)}})
	waits := newFirstNodeWaits(clk)
	frame := task{pkg: "a", kind: taskVersion}
	waits.ready(frame)
	clk.Advance(3 * firstNodeFrameWaitThreshold)
	waits.ready(frame)

	waited, isWaited := waits.start(frame)
	_, isAgain := waits.start(frame)
	waits.ready(frame)
	_, isAfterEnd := waits.start(frame)

	assert.True(t, isWaited)
	assert.Equal(t, 3*firstNodeFrameWaitThreshold, waited, "the wait is measured on its clock")
	assert.False(t, isAgain, "a frame's wait is answered once")
	assert.False(t, isAfterEnd, "a question about a started frame records nothing")
	_, isUnknown := waits.start(task{pkg: "b", kind: taskVersion})
	assert.False(t, isUnknown)
}

// TestFirstNodeTurnsOrderOnTheirClock: a publication waits behind a frame
// that became ready before it, and not behind one that became ready after it,
// by the instants their clock read.
func TestFirstNodeTurnsOrderOnTheirClock(t *testing.T) {
	clk := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)}})
	turns := newFirstNodeTurns(clk)
	earlyFrame, publication := task{pkg: "a", kind: taskVersion}, task{pkg: "b", kind: taskPublish}
	turns.frameReady(earlyFrame)
	clk.Advance(time.Millisecond)
	turns.publicationReady(publication)
	assert.True(t, turns.isEarlierFrameWaiting(publication), "the frame became ready first")

	turns = newFirstNodeTurns(clk)
	turns.publicationReady(publication)
	clk.Advance(time.Millisecond)
	turns.frameReady(earlyFrame)
	assert.False(t, turns.isEarlierFrameWaiting(publication), "the frame became ready after the publication")
}
