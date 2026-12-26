// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "errors"

// unansweredProbeError is a probe whose reply the first node did not take:
// its return failed or the receipt refused it. It concerns that probe's run
// alone, so the node goes on to the other branches of its mailbox, as it
// does for a notice it cannot serve, and the error is still reported.
type unansweredProbeError struct {
	err error
}

func (e *unansweredProbeError) Error() string { return e.err.Error() }

func (e *unansweredProbeError) Unwrap() error { return e.err }

// isUnansweredProbe reports whether err is a probe whose reply was not taken.
func isUnansweredProbe(err error) bool {
	var unanswered *unansweredProbeError
	return errors.As(err, &unanswered)
}
