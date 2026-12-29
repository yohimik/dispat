// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package chainprofile

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func addressBookRecord() (Network, Deployment) {
	p := explicitProfile()
	n := Network{
		Ref:     marketplace.NetworkRef{Backend: Sonic, Token: "14601"},
		Genesis: "fixture-genesis", Finality: "fixture-confirmed-head", History: true, Code: true, Events: true, Receipts: true,
		GasAsset: p.GasAsset, Timing: p.Timing, Seed: p.Seed,
	}
	d := Deployment{
		Ref: marketplace.DeploymentRef{Network: n.Ref, Token: "fixture-market"}, ProtocolVersion: "1",
		Escrow: "escrow", Reputation: "reputation", Stake: "stake", Jury: "jury", Creation: "authenticated-fixture-creation",
		PaymentAsset: p.PaymentAsset, Economics: p.Economics,
	}
	return n, d
}

func TestAddressBookScopesEntriesAndOwnsItsValues(t *testing.T) {
	network, deployment := addressBookRecord()
	other := network
	other.Ref.Token = "14602"
	other.Genesis = "other-fixture-genesis"
	other.GasAsset = Asset{ID: "native", Symbol: "TEST", Decimals: 6}
	anotherDeployment := deployment
	anotherDeployment.Ref.Network = other.Ref
	anotherDeployment.PaymentAsset = other.GasAsset
	book, err := NewAddressBook([]Network{network, other}, []Deployment{deployment, anotherDeployment})
	require.NoError(t, err)
	network.Timing.Windows[0].Name = "changed"
	deployment.Economics.RankBPS[0][0] = 0
	first, ok := book.Lookup(deployment.Ref)
	require.True(t, ok)
	require.Equal(t, "accept", first.Network.Timing.Windows[0].Name)
	require.Equal(t, uint16(10000), first.Deployment.Economics.RankBPS[0][0])
	first.Profile.Timing.Windows[0].Name = "changed"
	first.Profile.Economics.RankBPS[0][0] = 0
	again, ok := book.Lookup(deployment.Ref)
	require.True(t, ok)
	require.Equal(t, "accept", again.Profile.Timing.Windows[0].Name)
	require.Equal(t, uint16(10000), again.Profile.Economics.RankBPS[0][0])
	second, ok := book.Lookup(anotherDeployment.Ref)
	require.True(t, ok)
	require.Equal(t, other.Genesis, second.Network.Genesis)
	require.Equal(t, other.GasAsset, second.Profile.PaymentAsset)
	_, ok = book.Lookup(marketplace.DeploymentRef{Network: other.Ref, Token: "unregistered-market"})
	require.False(t, ok)
}

func TestAddressBookRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, failure string
		change        func([]Network, []Deployment) ([]Network, []Deployment)
	}{
		{"network ID absent", "network ID", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ns[0].Ref.Token = ""
			return ns, ds
		}},
		{"RPC lacks event history", "RPC must support", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ns[0].Events = false
			return ns, ds
		}},
		{"gas metadata missing", "asset needs", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ns[0].GasAsset.Symbol = ""
			return ns, ds
		}},
		{"network lacks window", "authority-bearing", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ns[0].Timing.Windows = nil
			return ns, ds
		}},
		{"network lacks retention", "proof must outlast", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ns[0].Seed.ProofRetention = 0
			return ns, ds
		}},
		{"duplicate network ref", "duplicate network", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			return append(ns, ns[0]), ds
		}},
		{"unknown network", "unknown network", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			return nil, ds
		}},
		{"no creation reference", "authenticated creation", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ds[0].Creation = ""
			return ns, ds
		}},
		{"peer used for two roles", "distinct marketplace and peer", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ds[0].Stake = ds[0].Jury
			return ns, ds
		}},
		{"duplicate market reference", "duplicate deployment", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			return ns, append(ds, ds[0])
		}},
		{"duplicate network version asset selector", "duplicate deployment for network", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			other := ds[0]
			other.Ref.Token = "other-market"
			return ns, append(ds, other)
		}},
		{"same network asset changes decimals across versions", "conflicting metadata across deployments", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ds[0].PaymentAsset = Asset{ID: "token", Symbol: "TEST", Decimals: 6}
			other := ds[0]
			other.Ref.Token = "other-market"
			other.ProtocolVersion = "another-version"
			other.PaymentAsset.Decimals = 18
			return ns, append(ds, other)
		}},
		{"deployment fee falls below its asset floor", "worst-case commission", func(ns []Network, ds []Deployment) ([]Network, []Deployment) {
			ds[0].Economics.CommissionBPS = 5000
			return ns, ds
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, d := addressBookRecord()
			ns, ds := tc.change([]Network{n}, []Deployment{d})
			_, err := NewAddressBook(ns, ds)
			require.ErrorContains(t, err, tc.failure)
		})
	}
}
