// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
)

const (
	choreographyLocalLeaseMissingIdentity  = ""
	choreographyLocalLeaseMinimumWeight    = 1
	choreographyLocalLeaseNotReusable      = false
	choreographyLocalLeaseUnavailableError = "execution: first-local outcome lease is unavailable"
)

// HasStoppedFirstLocalStage reports whether a package outcome hook can reuse
// a first-node physical slot that a stopped stage of the package still holds.
// None does: the first node claims a compiled task as every node does, and
// the task's signed terminal releases that slot before the Executor asks. The
// answer is therefore no once the node slot authority can be read; a failure
// to read it is still the Executor's to report.
func (c *Coordinator) HasStoppedFirstLocalStage(ctx context.Context, pkg string,
	requiredWeight int, slots *NodeSlotAuthority) (bool, error) {
	if c == nil || c.choreographyBroker == nil || slots == nil || pkg == choreographyLocalLeaseMissingIdentity || requiredWeight < choreographyLocalLeaseMinimumWeight {
		return choreographyLocalLeaseNotReusable, fmt.Errorf(choreographyLocalLeaseUnavailableError)
	}
	if _, err := slots.Held(ctx); err != nil {
		return choreographyLocalLeaseNotReusable, err
	}
	return choreographyLocalLeaseNotReusable, nil
}
