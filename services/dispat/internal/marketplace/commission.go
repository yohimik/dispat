// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import "math/big"

// CommissionKind identifies the base a deployment uses to compute its fee.
type CommissionKind string

const (
	CommissionPercentOfTotal CommissionKind = "percent-of-total"
	CommissionExtraRelative  CommissionKind = "extra-relative"
	CommissionExtraAbsolute  CommissionKind = "extra-absolute"
)

// CommissionTerms keeps the fee kind and its exact deployment value together.
// Percent of total and extra relative use basis points. Extra absolute uses
// the settlement asset's smallest units. The caller owns Value.
type CommissionTerms struct {
	Kind  CommissionKind
	Value *big.Int
}
