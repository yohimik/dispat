// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import "context"

// BondedV1x is an optional deployment-bound capability.
type BondedV1x interface {
	CommissionTerms(context.Context) (CommissionTerms, error)
}

// BondedV1Factoryx explicitly opens an approved V1 deployment.
type BondedV1Factoryx interface {
	ConnectBondedV1(context.Context, DeploymentRef) (BondedV1x, error)
}
