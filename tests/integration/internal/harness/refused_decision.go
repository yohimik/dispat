// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package harness

import "time"

const (
	// RefusedDecisionSpan is how long the first node of a RefusedDecisionSpanLDFlag build lets its store refuse
	// the decision on a node's claim before the run stops, in place of 30 s.
	RefusedDecisionSpan = 2 * time.Second
	// RefusedDecisionSpanLDFlag builds dispat whose first node stops a run once its store has refused the
	// decision on a claim for RefusedDecisionSpan.
	RefusedDecisionSpanLDFlag = "-X github.com/yohimik/dispat/services/dispat/internal/execution.refusedClaimDecisionSpanOverride=2s"
	// ImmediateRefusedDecisionLDFlag builds dispat whose first node stops a run at the first refusal of a claim's
	// decision that repeats one, however soon it comes.
	ImmediateRefusedDecisionLDFlag = "-X github.com/yohimik/dispat/services/dispat/internal/execution.refusedClaimDecisionSpanOverride=1ns"
)

// UseBinary has every later invocation in the repository run bin, a build of BuildVariant, in place of the
// suite's own build.
func (r *Repo) UseBinary(bin string) { r.dispatBin = bin }
