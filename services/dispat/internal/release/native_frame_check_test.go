// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/yohimik/kit/pkg/clock"
)

// TestNativeFrameCheckSettledPackages: a package whose outcome settled,
// published, failed, skipped or cancelled, is settled for the check after a
// native frame; a package still on its way, and one the run does not release,
// is not.
func TestNativeFrameCheckSettledPackages(t *testing.T) {
	r := &run{Executor: NewExecutor(clock.System{}, Executor{}), results: map[string]*Result{
		"pending":   {Name: "pending"},
		"published": {Name: "published", Status: StatusPublished},
		"failed":    {Name: "failed", Status: StatusFailed},
		"skipped":   {Name: "skipped", Status: StatusSkipped, Blocked: true},
		"cancelled": {Name: "cancelled", Status: StatusCancelled},
	}}

	for name, isSettled := range map[string]bool{
		"pending": false, "published": true, "failed": true, "skipped": true, "cancelled": true, "absent": false,
	} {
		assert.Equal(t, isSettled, r.isSettled(name), name)
	}
}
