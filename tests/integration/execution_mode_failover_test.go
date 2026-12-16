// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: CCME §28.8 vector 43 in hybrid, on the
// contact-loss failover fixture the compiled and interpreted cases use.

import "testing"

// TestExecutionHybridTwoWorkersFailOverAfterSignedPickupContactLoss: in
// hybrid, with `maxAttempts: 2` and `retryAfterUncertainAttempt: true`, a
// second choreographer claims the compiled build only after the first
// node's signed Cancel grace and contact loss for the first pickup; the
// successor wins, the old pickup's later outcome cannot replace it, the old
// physical charge stays held until its own acknowledgement, and the package
// is published once.
func TestExecutionHybridTwoWorkersFailOverAfterSignedPickupContactLoss(t *testing.T) {
	testExecutionTwoWorkersFailOverAfterSignedPickupContactLoss(t, hybridDistributionModeName)
}
