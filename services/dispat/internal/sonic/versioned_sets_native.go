// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"fmt"
	"strconv"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

func nativeVersionedSetArtifact(treasuryTemplate common.Hash) setArtifact {
	return setArtifact{
		protocol: bondedTimeoutProtocolVersionV1, assetKind: "native",
		roles: map[string]string{
			"marketplace": "", "settlement": "", "admission": "", "timeoutCharge": "", "jury": "", "treasury": "",
			"escrow": "marketplace", "reputation": "marketplace", "stake": "marketplace",
		},
		edges: []setEdge{
			{"marketplace", bondedV1SettlementLink, "settlement"},
			{"marketplace", bondedV1AdmissionLink, "admission"},
			{"marketplace", bondedV1ChargeLink, "timeoutCharge"},
			{"admission", bondedV1SettlementLink, "settlement"},
			{"admission", bondedV1ChargeLink, "timeoutCharge"},
			{"marketplace", "escrow", "escrow"},
			{"marketplace", "reputation", "reputation"},
			{"marketplace", "stake", "stake"},
			{"marketplace", "jury", "jury"},
			{"escrow", "marketplace", "marketplace"},
			{"escrow", "treasury", "treasury"},
			{"reputation", "marketplace", "marketplace"},
			{"stake", "marketplace", "marketplace"},
			{"stake", "jury", "jury"},
			{"jury", "marketplace", "marketplace"},
			{"jury", "stake", "stake"},
		},
		verify: func(ctx context.Context, reader bondedDeploymentReaderV1, set versionedSet) (BondedV1Checkpoint, error) {
			return verifyNativeVersionedSet(ctx, reader, set, treasuryTemplate)
		},
	}
}

type setContractPin struct {
	role string
	setContract
}

type pinnedSetReader struct {
	bondedDeploymentReaderV1
	runtime  map[common.Address]setContractPin
	creation map[common.Hash]setContractPin
}

func (r pinnedSetReader) CodeAtHash(ctx context.Context, address common.Address, block common.Hash) ([]byte, error) {
	pin, ok := r.runtime[address]
	if !ok {
		return nil, fmt.Errorf("no approved runtime pin for %s", address)
	}
	code, err := r.bondedDeploymentReaderV1.CodeAtHash(ctx, address, block)
	if err != nil {
		return nil, err
	}
	if len(code) == 0 || crypto.Keccak256Hash(code) != pin.RuntimeCodeHash {
		return nil, fmt.Errorf("%s raw runtime differs from the manifest", pin.role)
	}
	return code, nil
}

func (r pinnedSetReader) TransactionReceipt(ctx context.Context, transaction common.Hash) (*types.Receipt, error) {
	pin, ok := r.creation[transaction]
	if !ok {
		return nil, fmt.Errorf("no approved creation pin for %s", transaction)
	}
	receipt, err := r.bondedDeploymentReaderV1.TransactionReceipt(ctx, transaction)
	if err != nil {
		return nil, err
	}
	if receipt == nil || receipt.BlockNumber == nil || receipt.BlockNumber.String() != pin.CreationBlock ||
		receipt.BlockHash != pin.CreationBlockHash {
		return nil, fmt.Errorf("%s creation block or hash differs from the manifest", pin.role)
	}
	return receipt, nil
}

func verifyNativeVersionedSet(ctx context.Context, reader bondedDeploymentReaderV1, set versionedSet, treasuryTemplate common.Hash) (BondedV1Checkpoint, error) {
	if treasuryTemplate == (common.Hash{}) {
		return BondedV1Checkpoint{}, fmt.Errorf("no reviewed treasury template for artifact %q", set.ArtifactID)
	}
	chain, _ := strconv.ParseUint(set.ChainID, 10, 64) // Checked while loading.
	terms, err := set.nativeTerms()
	if err != nil {
		return BondedV1Checkpoint{}, err
	}
	direct := func(role string) BondedV1Creation {
		part := set.Contracts[role]
		return BondedV1Creation{Address: part.Address, TxHash: part.CreationTransaction}
	}
	approved := BondedV1Deployment{
		ChainID: chain, Genesis: set.GenesisHash,
		Marketplace: direct("marketplace"), Jury: direct("jury"), Settlement: direct("settlement"),
		Admission: direct("admission"), TimeoutCharge: direct("timeoutCharge"),
		Escrow: set.Contracts["escrow"].Address, Reputation: set.Contracts["reputation"].Address, Stake: set.Contracts["stake"].Address,
		Treasury: terms.treasury, CommissionKind: terms.commissionKind, CommissionValue: terms.commissionValue,
		BondedTiming: terms.packedTiming, ChargeBps: terms.chargeBps, CommitterShareBps: terms.committerShareBps, BondedTerms: terms.bondedTerms,
	}
	pinned := pinnedSetReader{bondedDeploymentReaderV1: reader, runtime: make(map[common.Address]setContractPin), creation: make(map[common.Hash]setContractPin)}
	for role, part := range set.Contracts {
		pin := setContractPin{role, part}
		pinned.runtime[part.Address] = pin
		if part.Mechanism == "direct" {
			pinned.creation[part.CreationTransaction] = pin
		}
	}
	// The released treasury template has no constructor patch ranges. Check its
	// reviewed artifact separately from the address-specific pin.
	treasury := func(ctx context.Context, checkpoint bondedClaimCheckpointV1) error {
		code, err := pinned.CodeAtHash(ctx, terms.treasury, checkpoint.blockHash)
		if err != nil {
			return bondedDeploymentReadErrorV1("treasury runtime", err)
		}
		if crypto.Keccak256Hash(code) != treasuryTemplate {
			return fmt.Errorf("%w: treasury runtime differs from the reviewed template", errBondedDeploymentIdentityV1)
		}
		_, err = verifyBondedCreationV1(ctx, pinned, checkpoint, direct("treasury").verifierRecord())
		return err
	}
	verified, err := verifyBondedDeploymentWithEvidenceV1(ctx, pinned, approved.verifierRecord(), treasury)
	if err != nil {
		return BondedV1Checkpoint{}, err
	}
	return BondedV1Checkpoint{BlockNumber: verified.checkpoint.blockNumber, BlockHash: verified.checkpoint.blockHash}, nil
}
