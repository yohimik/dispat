// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

// Package marketplace defines the chain-independent operations a marketplace
// exposes to its consumers. Backends own reference encodings and finality policy.
package marketplace

// NetworkRef identifies a network understood by a backend.
type NetworkRef struct {
	Backend string
	Token   string
}

// DeploymentRef identifies a marketplace deployment on a network.
type DeploymentRef struct {
	Network NetworkRef
	Token   string
}

// AssetRef identifies an asset on one network. Native gas and payment assets
// can have different references even when they use the same display symbol.
type AssetRef struct {
	Network NetworkRef
	Token   string
}

type scopedRef struct {
	Deployment DeploymentRef
	Token      string
}

// A reference's token is issued or canonically decoded by its backend.
// Consumers carry or persist it unchanged, and do not infer meaning from it.
type (
	JobRef        scopedRef
	AccountRef    scopedRef
	GenerationRef scopedRef
	CaseRef       scopedRef
	OperationRef  scopedRef
	IntentRef     scopedRef
	AnchorRef     scopedRef
	CursorRef     scopedRef
)

// Digest is the protocol's fixed-width artifact digest.
type Digest [32]byte
