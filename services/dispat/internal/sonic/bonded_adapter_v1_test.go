//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"bytes"
	"context"
	"math/big"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

type bondedV1RegistryTestBackend struct {
	*bondedDeploymentTestReaderV1
}

func (r bondedV1RegistryTestBackend) FilterLogs(context.Context, ethereum.FilterQuery) ([]types.Log, error) {
	r.t.Fatal("deployment selection unexpectedly requested event history")
	return nil, nil
}

func (r bondedV1RegistryTestBackend) TransactionByHash(context.Context, common.Hash) (*types.Transaction, bool, error) {
	r.t.Fatal("deployment selection unexpectedly requested a standalone transaction")
	return nil, false, nil
}

func (r bondedV1RegistryTestBackend) SendTransaction(context.Context, *types.Transaction) error {
	r.t.Fatal("deployment selection or proposal signing sent a transaction")
	return nil
}

func bondedV1RegistryTestRecord(record bondedDeploymentRecordV1) BondedV1Deployment {
	creation := func(c bondedCreationV1) BondedV1Creation {
		return BondedV1Creation{Address: c.address, TxHash: c.transaction}
	}
	return BondedV1Deployment{
		ChainID: record.chainID.Uint64(), Genesis: record.genesis,
		Marketplace: creation(record.marketplace), Jury: creation(record.jury),
		Settlement: creation(record.settlement), Admission: creation(record.admission),
		TimeoutCharge: creation(record.timeoutCharge), Escrow: record.escrow,
		Reputation: record.reputation, Stake: record.stake, Treasury: record.terms.treasury,
		CommissionKind: record.terms.commissionKind, CommissionValue: new(big.Int).Set(record.terms.commissionValue),
		BondedTiming: new(big.Int).Set(record.terms.packedTiming), ChargeBps: record.terms.chargeBps,
		CommitterShareBps: record.terms.committerShareBps, BondedTerms: record.terms.bondedTerms,
	}
}

func TestBondedV1RegistryBindsApprovedDeployment(t *testing.T) {
	t.Run("approved records and canonical checkpoints", func(t *testing.T) {
		want, reader := newBondedDeploymentFixtureV1(t)
		record := bondedV1RegistryTestRecord(want)
		foreignChain, foreignMarket := record, record
		foreignChain.ChainID++
		foreignMarket.Marketplace.Address[0] ^= 1
		client := &Client{chainID: new(big.Int).Set(want.chainID), market: want.marketplace.address}
		for _, invalid := range []*Client{
			nil, {},
			{chainID: new(big.Int), market: client.market},
			{chainID: new(big.Int).Lsh(big.NewInt(1), 64), market: client.market},
		} {
			_, err := selectBondedV1(invalid, BondedV1Registry{record})
			require.ErrorIs(t, err, errBondedV1Selection)
		}
		_, err := NewBondedV1Adapter(t.Context(), client, BondedV1Registry{record})
		require.ErrorIs(t, err, errBondedV1Selection)
		_, err = selectBondedV1(client, BondedV1Registry{foreignChain, foreignMarket})
		require.ErrorIs(t, err, errBondedV1Selection)
		_, err = selectBondedV1(client, BondedV1Registry{record, record})
		require.ErrorIs(t, err, errBondedV1Selection)
		require.Zero(t, reader.checkpointRead)

		registry := BondedV1Registry{foreignChain, record, foreignMarket}
		adapter, err := selectBondedV1(client, registry)
		require.NoError(t, err)
		registry[1].Genesis[0] ^= 1
		registry[1].CommissionValue.Add(registry[1].CommissionValue, big.NewInt(1))
		registry[1].BondedTiming.SetUint64(0)
		require.Equal(t, want, adapter.approved)
		require.Equal(t, BondedV1JobRef{ChainID: want.chainID.Uint64(), Genesis: want.genesis,
			Version: 1, Marketplace: want.marketplace.address}, adapter.identity)
		adapter.backend = bondedV1RegistryTestBackend{reader}
		checkpoint, err := adapter.checkpoint(t.Context())
		require.NoError(t, err)
		require.Equal(t, BondedV1Checkpoint{BlockNumber: bondedV1TestConfirmed, BlockHash: reader.checkpoint,
			Timestamp: reader.headers[bondedV1TestConfirmed].Time}, checkpoint)
		reader.checkpointRead = 0
		reader.shouldReorg = true
		_, err = adapter.checkpoint(t.Context())
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)

		registry[1] = bondedV1RegistryTestRecord(want)
		registry[1].Genesis[0] ^= 1
		unapproved, err := selectBondedV1(client, registry)
		require.NoError(t, err)
		unapproved.backend = bondedV1RegistryTestBackend{reader}
		_, err = unapproved.checkpoint(t.Context())
		require.ErrorContains(t, err, "genesis")
	})

	t.Run("wallet proposal is qualified and immutable", func(t *testing.T) {
		want, reader := newBondedDeploymentFixtureV1(t)
		const signerEnv = "DISPAT_TEST_NATIVE_V1_PROPOSAL_SIGNER"
		secret := common.HexToHash("0x31").Hex()
		key, err := crypto.HexToECDSA(secret[2:])
		require.NoError(t, err)
		t.Setenv(signerEnv, secret)
		client := &Client{
			cfg:     Config{SignerEnv: signerEnv, JournalDir: filepath.Join(t.TempDir(), "journal")},
			chainID: new(big.Int).Set(want.chainID), market: want.marketplace.address,
		}
		adapter, err := selectBondedV1(client, BondedV1Registry{bondedV1RegistryTestRecord(want)})
		require.NoError(t, err)
		adapter.backend = bondedV1RegistryTestBackend{reader}
		job := adapter.identity
		job.JobID = common.Hash{1}
		body := common.Hash{2}
		signer := crypto.PubkeyToAddress(key.PublicKey)
		signature, err := adapter.SignProposal(job, body)
		require.NoError(t, err)
		require.Len(t, signature, crypto.SignatureLength)
		require.Contains(t, []byte{27, 28}, signature[crypto.RecoveryIDOffset])
		saved := bytes.Clone(signature)
		require.True(t, IsValidBondedV1Proposal(job, signer, body, signature))
		require.Equal(t, saved, signature)
		replayed, err := adapter.SignProposal(job, body)
		require.NoError(t, err)
		require.Equal(t, signature, replayed)

		path := client.journalFile(client.cfg.JournalDir, signer.Hex()+".pending") + bondedV1SignerBindingSuffix
		binding, present, err := readBondedV1Record[BondedV1JobRef](path)
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, adapter.identity, binding)
		foreign := bondedV1RegistryTestRecord(want)
		foreign.Marketplace.Address[0] ^= 1
		foreign.Escrow = crypto.CreateAddress(foreign.Marketplace.Address, 1)
		foreign.Reputation = crypto.CreateAddress(foreign.Marketplace.Address, 2)
		foreign.Stake = crypto.CreateAddress(foreign.Marketplace.Address, 3)
		otherClient := &Client{cfg: client.cfg, chainID: new(big.Int).Set(client.chainID), market: foreign.Marketplace.Address}
		otherAdapter, err := selectBondedV1(otherClient, BondedV1Registry{foreign})
		require.NoError(t, err)
		otherAdapter.backend = bondedV1RegistryTestBackend{reader}
		foreignJob := otherAdapter.identity
		foreignJob.JobID = job.JobID
		refused, err := otherAdapter.SignProposal(foreignJob, body)
		require.ErrorIs(t, err, errBondedV1Selection)
		require.ErrorContains(t, err, "signer is bound to another V1 deployment")
		require.Empty(t, refused)
		binding, present, err = readBondedV1Record[BondedV1JobRef](path)
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, adapter.identity, binding)

		for _, mutate := range []func(*BondedV1JobRef){
			func(other *BondedV1JobRef) { other.ChainID++ },
			func(other *BondedV1JobRef) { other.Genesis[0] ^= 1 },
			func(other *BondedV1JobRef) { other.Marketplace[0] ^= 1 },
			func(other *BondedV1JobRef) { other.Version++ },
			func(other *BondedV1JobRef) { other.JobID = common.Hash{} },
		} {
			other := job
			mutate(&other)
			require.False(t, IsValidBondedV1Proposal(other, signer, body, signature))
			_, err := adapter.SignProposal(other, body)
			require.ErrorIs(t, err, errBondedV1Selection)
		}
		job.JobID[0]++
		require.False(t, IsValidBondedV1Proposal(job, signer, body, signature))
		job.JobID[0]--
		require.False(t, IsValidBondedV1Proposal(job, common.Address{}, body, signature))
		require.False(t, IsValidBondedV1Proposal(job, common.Address{3}, body, signature))
		require.False(t, IsValidBondedV1Proposal(job, signer, common.Hash{4}, signature))
		require.False(t, IsValidBondedV1Proposal(job, signer, body, signature[:crypto.RecoveryIDOffset]))
		for _, id := range []byte{0, 29} {
			changed := bytes.Clone(signature)
			changed[crypto.RecoveryIDOffset] = id
			require.False(t, IsValidBondedV1Proposal(job, signer, body, changed))
		}
		_, err = adapter.SignProposal(job, common.Hash{})
		require.ErrorIs(t, err, errBondedV1Claim)
		t.Setenv(signerEnv, "")
		_, err = adapter.SignProposal(job, body)
		require.ErrorContains(t, err, invalidSignerError)
	})

	t.Run("admission endpoints and replacement vacancy", func(t *testing.T) {
		// Part 2's native trace: H=10, T=120, J=5, Q=10, D=600,
		// L=15, R=45. Hence E=136, W=197, S=670 and C=255.
		terms := [bondedTimeoutTimingSlotCountV1]uint64{10, 5, 10, 15, 45, 120}
		for _, trace := range []struct {
			name                  string
			now, expires          uint64
			hasFirst              bool
			admissions, vacancies uint8
			original, replacement bool
		}{
			{"precommit last opening tick", 120, 1256, false, 1, 1, true, false},
			{"precommit one tick less remaining", 121, 1256, false, 1, 1, false, false},
			{"all original seats used before the first commitment", 120, 1256, false, 3, 1, false, false},
			{"checkpoint precedes first commitment", 254, 1256, true, 1, 1, false, false},
			{"first commitment tick", 255, 1256, true, 1, 1, true, true},
			{"last original tick", 270, 1256, true, 1, 1, true, true},
			{"one tick after original cutoff", 271, 1256, true, 1, 1, false, true},
			{"last replacement tick exactly fits", 451, 1256, true, 1, 1, false, true},
			{"last replacement tick one second short", 451, 1255, true, 1, 1, false, false},
			{"last replacement tick with no vacancy", 451, 1256, true, 1, 0, false, false},
			{"pairing cutoff despite enough remaining time", 452, 1257, true, 1, 1, false, false},
			{"job already expired", 1257, 1256, true, 1, 1, false, false},
		} {
			t.Run(trace.name, func(t *testing.T) {
				window := bondedV1AdmissionWindow{
					terms: terms,
					spec: v1.MarketTypesJobSpec{Timeout: 120, DisclosureWindow: 600, ExpiresAt: trace.expires,
						MaximumMiners: 3},
					state: v1.DispatBondedAdmissionV1State{ExecutionSeconds: 136, PairingSeconds: 197,
						OriginalAdmissions: trace.admissions, Vacancies: trace.vacancies},
					now: trace.now, hasFirst: trace.hasFirst,
				}
				if trace.hasFirst {
					window.state.FirstCommitAt = 255
				}
				original, replacement := window.classes()
				require.Equal(t, trace.original, original)
				require.Equal(t, trace.replacement, replacement)
			})
		}
	})
}
