// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"regexp"
	"time"
)

// workerRepeatedWarningInterval is how long a warning that keeps recurring for
// the same subject and cause stays quiet before it is logged again. A node
// polls as often as four times a second while it awaits work, so a cause that
// persists would otherwise fill the log with one identical line per poll.
const workerRepeatedWarningInterval = time.Minute

// workerSuppressedRepeatsLogField counts the identical warnings left out
// since the subject's last logged one.
const workerSuppressedRepeatsLogField = "suppressedRepeats"

// repeatedWarnings decides which recurrences of a warning are logged: the
// first for a subject, the first after its cause changes, and one per
// workerRepeatedWarningInterval while the cause stays the same. It is used
// only on the goroutine that selects work.
type repeatedWarnings struct {
	entries map[string]repeatedWarning
}

type repeatedWarning struct {
	cause      string
	loggedAt   time.Time
	suppressed int
}

// warningCauseObjectPattern and warningCauseNumberPattern find the parts of
// a cause's text that change from one recurrence to the next without
// changing the cause: object ids and digests, and counts or attempts.
var (
	warningCauseObjectPattern = regexp.MustCompile(`\b[0-9a-f]{7,}\b`)
	warningCauseNumberPattern = regexp.MustCompile(`[0-9]+`)
)

const (
	warningCauseObjectPlaceholder = "<object>"
	warningCauseNumberPlaceholder = "<n>"
)

// formatWarningCause is the identity of a cause: its text with object ids and
// numbers left out, so a cause that names the object or attempt it failed on
// is still the same cause on the next poll.
func formatWarningCause(cause string) string {
	stable := warningCauseObjectPattern.ReplaceAllString(cause, warningCauseObjectPlaceholder)
	return warningCauseNumberPattern.ReplaceAllString(stable, warningCauseNumberPlaceholder)
}

// admit reports whether this recurrence is logged, and how many identical
// ones were left out since the subject's last logged warning. Causes are
// compared by formatWarningCause.
func (r *repeatedWarnings) admit(subject, cause string, now time.Time) (bool, int) {
	if r.entries == nil {
		r.entries = map[string]repeatedWarning{}
	}
	cause = formatWarningCause(cause)
	entry, ok := r.entries[subject]
	if ok && entry.cause == cause && now.Sub(entry.loggedAt) < workerRepeatedWarningInterval {
		entry.suppressed++
		r.entries[subject] = entry
		return false, entry.suppressed
	}
	r.entries[subject] = repeatedWarning{cause: cause, loggedAt: now}
	return true, entry.suppressed
}

// retain forgets every subject isKept rejects. A caller whose subjects end,
// such as leases that are no longer held, calls it so the entries stay
// bounded by the subjects that still exist.
func (r *repeatedWarnings) retain(isKept func(string) bool) {
	for subject := range r.entries {
		if !isKept(subject) {
			delete(r.entries, subject)
		}
	}
}
