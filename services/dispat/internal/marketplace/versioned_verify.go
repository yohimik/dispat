// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import "context"

// VersionedDeploymentVerifierx is a verification-only capability supplied by
// an explicitly injected factory. Ordinary runtime factories do not implement it.
type VersionedDeploymentVerifierx interface {
	VerifyVersionedDeployment(context.Context) ([]DeploymentCheck, error)
}
