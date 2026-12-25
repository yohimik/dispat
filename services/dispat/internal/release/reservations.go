// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import "github.com/yohimik/dispat/services/dispat/internal/plan"

// ReservationStage is a compiled task that may need a worker attempt. Its
// execution inputs are intentionally absent until predecessors finish.
type ReservationStage struct {
	TaskID     string
	Release    *plan.Release
	Descriptor Stage
}
