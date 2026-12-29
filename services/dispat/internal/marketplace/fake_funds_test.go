// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"context"
	"errors"
	"strconv"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type fixtureFunds marketplace.FundsSnapshot

var errFreeStake = errors.New("insufficient free stake for juror bond")

func (memory *memoryMarketplace) fundsAnchor() marketplace.AnchorRef {
	return marketplace.AnchorRef{Deployment: memory.deployment, Token: "funds/" + strconv.FormatUint(memory.fundsRevision, 10)}
}

func (memory *memoryMarketplace) fundsFor(ctx context.Context, key marketplace.AssetAccount) (fixtureFunds, error) {
	if err := memory.CheckDeployment(ctx, key.Account.Deployment); err != nil {
		return fixtureFunds{}, err
	}
	ledger, ok := memory.funds[key]
	if !ok {
		return fixtureFunds{}, errUnknown
	}
	return ledger, nil
}

func (memory *memoryMarketplace) saveFunds(key marketplace.AssetAccount, ledger fixtureFunds) {
	if memory.funds[key] != ledger {
		memory.funds[key] = ledger
		memory.fundsRevision++
	}
}

func (memory *memoryMarketplace) debitFunding(request marketplace.FundRequest) error {
	key := marketplace.AssetAccount{Account: request.Sponsor, Asset: request.Amount.Asset()}
	ledger, tracked := memory.funds[key]
	if !tracked {
		for account := range memory.funds {
			if account.Account == request.Sponsor {
				return errUnknown
			}
		}
		return nil
	}
	var err error
	ledger.WalletBalance, err = ledger.WalletBalance.Subtract(request.Amount)
	if err != nil {
		return err
	}
	memory.saveFunds(key, ledger)
	return nil
}

func (ledger *fixtureFunds) deposit(amount marketplace.Amount) error {
	var err error
	ledger.WalletBalance, err = ledger.WalletBalance.Subtract(amount)
	if err != nil {
		return err
	}
	ledger.FreeStake, err = ledger.FreeStake.Add(amount)
	return err
}

func (ledger *fixtureFunds) setBond(target marketplace.Amount) error {
	change, err := target.Compare(ledger.JurorBond)
	if err != nil {
		return err
	}
	if change <= 0 {
		lowered, err := ledger.JurorBond.Subtract(target)
		if err != nil {
			return err
		}
		ledger.ReleasingBond, err = ledger.ReleasingBond.Add(lowered)
		if err != nil {
			return err
		}
		ledger.JurorBond = target
		return nil
	}
	rise, err := target.Subtract(ledger.JurorBond)
	if err != nil {
		return err
	}
	reuse := ledger.ReleasingBond
	if comparison, err := rise.Compare(reuse); err != nil {
		return err
	} else if comparison < 0 {
		reuse = rise
	}
	need, err := rise.Subtract(reuse)
	if err != nil {
		return err
	}
	free, err := ledger.FreeStake.Subtract(need)
	if err != nil {
		return errFreeStake
	}
	releasing, err := ledger.ReleasingBond.Subtract(reuse)
	if err != nil {
		return err
	}
	ledger.FreeStake = free
	ledger.ReleasingBond = releasing
	ledger.JurorBond = target
	return nil
}

func (ledger *fixtureFunds) withdrawEscrow(amount marketplace.Amount) error {
	var err error
	ledger.EscrowCredit, err = ledger.EscrowCredit.Subtract(amount)
	if err != nil {
		return err
	}
	ledger.WalletBalance, err = ledger.WalletBalance.Add(amount)
	return err
}
