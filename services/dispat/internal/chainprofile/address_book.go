// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package chainprofile

import (
	"fmt"
	"slices"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

// Network identifies one chain as authenticated by its backend. Endpoints and credentials are configured separately.
type Network struct {
	Ref                             marketplace.NetworkRef
	Genesis, Finality               string
	History, Code, Events, Receipts bool
	GasAsset                        Asset
	Timing                          Timing
	Seed                            Seed
}

type Deployment struct {
	// Ref.Token is the canonical marketplace reference validated by the backend.
	Ref                             marketplace.DeploymentRef
	ProtocolVersion                 string
	Escrow, Reputation, Stake, Jury string
	Creation                        string
	PaymentAsset                    Asset
	Economics                       Economics
}

type Entry struct {
	Network    Network
	Deployment Deployment
	Profile    Profile
}

type AddressBook struct {
	entries map[marketplace.DeploymentRef]Entry
}

// NewAddressBook validates the declared records before selecting from them. The backend still needs to authenticate
// genesis, addresses, creation, and the deployment's runtime code on the selected network before a paid operation.
func NewAddressBook(networks []Network, deployments []Deployment) (*AddressBook, error) {
	type assetKey struct {
		network marketplace.NetworkRef
		id      string
	}
	assets := make(map[assetKey]Asset)
	byNetwork := make(map[marketplace.NetworkRef]Network, len(networks))
	for _, n := range networks {
		if err := n.validate(); err != nil {
			return nil, fmt.Errorf("network %q: %w", n.Ref.Token, err)
		}
		if _, exists := byNetwork[n.Ref]; exists {
			return nil, fmt.Errorf("duplicate network %q", n.Ref.Token)
		}
		byNetwork[n.Ref] = n
		assets[assetKey{n.Ref, n.GasAsset.ID}] = n.GasAsset
	}
	type selector struct {
		network marketplace.NetworkRef
		version string
		asset   string
	}
	versions := make(map[selector]bool, len(deployments))
	book := &AddressBook{entries: make(map[marketplace.DeploymentRef]Entry, len(deployments))}
	for _, d := range deployments {
		n, known := byNetwork[d.Ref.Network]
		if !known {
			return nil, fmt.Errorf("deployment %q names unknown network %q", d.Ref.Token, d.Ref.Network.Token)
		}
		if err := d.validate(); err != nil {
			return nil, fmt.Errorf("deployment %q: %w", d.Ref.Token, err)
		}
		if _, exists := book.entries[d.Ref]; exists {
			return nil, fmt.Errorf("duplicate deployment %q", d.Ref.Token)
		}
		key := selector{n.Ref, d.ProtocolVersion, d.PaymentAsset.ID}
		if versions[key] {
			return nil, fmt.Errorf("duplicate deployment for network %q, version %q and asset %q",
				n.Ref.Token, d.ProtocolVersion, d.PaymentAsset.ID)
		}
		versions[key] = true
		p := Profile{GasAsset: n.GasAsset, PaymentAsset: d.PaymentAsset, Timing: n.Timing, Seed: n.Seed, Economics: d.Economics}
		if err := p.Validate(); err != nil {
			return nil, fmt.Errorf("deployment %q profile: %w", d.Ref.Token, err)
		}
		asset := assetKey{n.Ref, d.PaymentAsset.ID}
		if previous, found := assets[asset]; found && previous != d.PaymentAsset {
			return nil, fmt.Errorf("network %q asset %q has conflicting metadata across deployments",
				n.Ref.Token, d.PaymentAsset.ID)
		}
		assets[asset] = d.PaymentAsset
		book.entries[d.Ref] = Entry{Network: n, Deployment: d, Profile: p}.clone()
	}
	return book, nil
}

func (n Network) validate() error {
	if !identifier(n.Ref.Backend) || !identifier(n.Ref.Token) || !identifier(n.Genesis) || !identifier(n.Finality) {
		return fmt.Errorf("need canonical backend, network ID, genesis and finality policy")
	}
	if !n.History || !n.Code || !n.Events || !n.Receipts {
		return fmt.Errorf("RPC must support historical reads, code, events and receipts")
	}
	if err := n.GasAsset.validate(); err != nil {
		return err
	}
	if err := n.Timing.validate(); err != nil {
		return err
	}
	return n.Seed.validate(n.Timing)
}

func (d Deployment) validate() error {
	if !identifier(d.ProtocolVersion) || !identifier(d.Creation) {
		return fmt.Errorf("need protocol version and authenticated creation reference")
	}
	seen := map[string]bool{}
	for _, peer := range []string{d.Ref.Token, d.Escrow, d.Reputation, d.Stake, d.Jury} {
		if !identifier(peer) || seen[peer] {
			return fmt.Errorf("need canonical, distinct marketplace and peer references")
		}
		seen[peer] = true
	}
	return nil
}

func (b *AddressBook) Lookup(ref marketplace.DeploymentRef) (Entry, bool) {
	entry, found := b.entries[ref]
	return entry.clone(), found
}

func (e Entry) clone() Entry {
	e.Network.Timing.Windows = slices.Clone(e.Network.Timing.Windows)
	e.Profile.Timing.Windows = slices.Clone(e.Profile.Timing.Windows)
	for i, ranks := range e.Deployment.Economics.RankBPS {
		e.Deployment.Economics.RankBPS[i] = slices.Clone(ranks)
		e.Profile.Economics.RankBPS[i] = slices.Clone(e.Profile.Economics.RankBPS[i])
	}
	return e
}
