// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"regexp"
	"slices"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	workerMailboxUnservedLogMessage        = "the mailbox could not be served"
	workerMailboxUnservedRepeatsLogMessage = "the mailbox could not be served again for the same cause"
	workerMailboxUnservedNoRepeats         = 0
	unservedMailboxCauseObjectPlaceholder  = "<object>"
	// unservedMailboxCauseMemory is how many causes of failed polls are
	// quieted each on its own at once.
	unservedMailboxCauseMemory = 8
)

// unservedMailboxCauseObjectPattern finds the object ids and digests in a
// failed poll's cause: a repeat of one cause may name the ledger head or the
// tip it read at the time, and that alone does not make it another cause.
// Every other part of the text is compared, so another task, HTTP status,
// address or count is another cause.
var unservedMailboxCauseObjectPattern = regexp.MustCompile(`\b(?:[0-9a-f]{40}|[0-9a-f]{64})\b`)

// formatUnservedMailboxCause is the identity of a failed poll's cause: its
// text with object ids and digests left out.
func formatUnservedMailboxCause(cause string) string {
	return unservedMailboxCauseObjectPattern.ReplaceAllString(cause, unservedMailboxCauseObjectPlaceholder)
}

// unservedMailboxLog quiets poll failures that keep their cause, such as a
// claim the first node leaves unsettled poll after poll, or a first node that
// no longer answers: a node polls as often as four times a second. The first
// failure of a cause is an error, and so is the first one after each
// workerRepeatedWarningInterval while the cause lasts, with the repeats left
// out since the last error in suppressedRepeats; the repeats in between are
// debug lines. Each of the last unservedMailboxCauseMemory causes is quieted
// on its own, so causes that alternate are each quieted too. A cause ends with
// a poll that succeeds or the node's stop, which end every cause, or when a
// newer cause leaves it out of the memory; one warning then counts its
// repeats not yet counted. Causes are compared by formatUnservedMailboxCause.
// Only the poll goroutine uses it.
type unservedMailboxLog struct {
	// causes are the causes that have not ended, the least recently failed
	// first.
	causes []*unservedMailboxCause
}

// unservedMailboxCause is one cause of failed polls that has not ended.
type unservedMailboxCause struct {
	cause    string
	last     error
	loggedAt time.Time
	repeats  int
}

// fail logs one failed poll at now.
func (l *unservedMailboxLog) fail(log zerolog.Logger, err error, now time.Time) {
	cause := formatUnservedMailboxCause(err.Error())
	for index, known := range l.causes {
		if known.cause == cause {
			l.causes = append(slices.Delete(l.causes, index, index+1), known)
			known.repeat(log, err, now)
			return
		}
	}
	if len(l.causes) == unservedMailboxCauseMemory {
		l.causes[0].settle(log)
		l.causes = slices.Delete(l.causes, 0, 1)
	}
	l.causes = append(l.causes, &unservedMailboxCause{cause: cause, last: err, loggedAt: now})
	if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(workerMailboxUnservedLogMessage,
			logger.Err(err))
	}
}

// settle ends every cause, and counts the repeats of each that had any.
func (l *unservedMailboxLog) settle(log zerolog.Logger) {
	for _, known := range l.causes {
		known.settle(log)
	}
	l.causes = nil
}

// repeat logs a failed poll of the cause: at debug until the interval since
// its last error has passed, then at error again with the count.
func (c *unservedMailboxCause) repeat(log zerolog.Logger, err error, now time.Time) {
	c.last = err
	if now.Sub(c.loggedAt) < workerRepeatedWarningInterval {
		c.repeats++
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(workerMailboxUnservedLogMessage,
				logger.Err(err))
		}
		return
	}
	if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(workerMailboxUnservedLogMessage,
			logger.Err(err),
			logger.Int(workerSuppressedRepeatsLogField, c.repeats))
	}
	c.loggedAt, c.repeats = now, workerMailboxUnservedNoRepeats
}

// settle counts the cause's repeats not yet counted, if it had any.
func (c *unservedMailboxCause) settle(log zerolog.Logger) {
	if c.repeats != workerMailboxUnservedNoRepeats {
		if outputLog := executionLogger(log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(workerMailboxUnservedRepeatsLogMessage,
				logger.Err(c.last),
				logger.Int(workerSuppressedRepeatsLogField, c.repeats))
		}
	}
}
