// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"math/big"
)

func (client *runtimeClient) Accept(ctx context.Context, id string, digest [32]byte) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Accept(ctx, hash, digest))
}

func (client *runtimeClient) ActiveMiners(ctx context.Context, id string) ([]string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return nil, err
	}
	return client.Client.ActiveMiners(ctx, hash)
}

func (client *runtimeClient) AnnounceInputs(ctx context.Context, id string, location string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.AnnounceInputs(ctx, hash, location))
}

func (client *runtimeClient) Announcements(ctx context.Context, id string, from, to uint64) ([]string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return nil, err
	}
	return client.Client.Announcements(ctx, hash, from, to)
}

func (client *runtimeClient) Appeal(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Appeal(ctx, hash))
}

func (client *runtimeClient) BestTickets(ctx context.Context, id string, round uint8, seatLockWei *big.Int, seats int) ([]uint64, error) {
	hash, err := parseHash(id)
	if err != nil {
		return nil, err
	}
	return client.Client.BestTickets(ctx, hash, round, seatLockWei, seats)
}

func (client *runtimeClient) Cancel(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Cancel(ctx, hash))
}

func (client *runtimeClient) Challenge(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Challenge(ctx, hash))
}

func (client *runtimeClient) ChallengeEnd(ctx context.Context, id string) (uint64, error) {
	hash, err := parseHash(id)
	if err != nil {
		return 0, err
	}
	return client.Client.ChallengeEnd(ctx, hash)
}

func (client *runtimeClient) Claim(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Claim(ctx, hash))
}

func (client *runtimeClient) ClaimSeat(ctx context.Context, id string, ticket uint64) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.ClaimSeat(ctx, hash, ticket))
}

func (client *runtimeClient) CloseCase(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.CloseCase(ctx, hash))
}

func (client *runtimeClient) CommitVote(ctx context.Context, id string, round uint8, digest [32]byte) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.CommitVote(ctx, hash, round, digest))
}

func (client *runtimeClient) Commitments(ctx context.Context, id string) (int, error) {
	hash, err := parseHash(id)
	if err != nil {
		return 0, err
	}
	return client.Client.Commitments(ctx, hash)
}

func (client *runtimeClient) Confirm(ctx context.Context, id string, miner string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Confirm(ctx, hash, miner))
}

func (client *runtimeClient) Contribution(ctx context.Context, id string) (*big.Int, error) {
	hash, err := parseHash(id)
	if err != nil {
		return nil, err
	}
	return client.Client.Contribution(ctx, hash)
}

func (client *runtimeClient) CreatedBlock(ctx context.Context, id string) (uint64, error) {
	hash, err := parseHash(id)
	if err != nil {
		return 0, err
	}
	return client.Client.CreatedBlock(ctx, hash)
}

func (client *runtimeClient) Dispute(ctx context.Context, id string, miner string, evidence [32]byte) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Dispute(ctx, hash, miner, evidence))
}

func (client *runtimeClient) Draw(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Draw(ctx, hash))
}

func (client *runtimeClient) Escalate(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Escalate(ctx, hash))
}

func (client *runtimeClient) ExcuseFailure(ctx context.Context, id string, miner string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.ExcuseFailure(ctx, hash, miner))
}

func (client *runtimeClient) Expire(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Expire(ctx, hash))
}

func (client *runtimeClient) Finalize(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Finalize(ctx, hash))
}

func (client *runtimeClient) ForgetBonded(ctx context.Context, id string) error {
	hash, err := parseHash(id)
	if err != nil {
		return err
	}
	return client.Client.ForgetBonded(ctx, hash)
}

func (client *runtimeClient) ForgetOpened(ctx context.Context, id string) error {
	hash, err := parseHash(id)
	if err != nil {
		return err
	}
	return client.Client.ForgetOpened(ctx, hash)
}

func (client *runtimeClient) ForgetReveal(ctx context.Context, id string) error {
	hash, err := parseHash(id)
	if err != nil {
		return err
	}
	return client.Client.ForgetReveal(ctx, hash)
}

func (client *runtimeClient) ForgetUncommittedReveal(ctx context.Context, id string) error {
	hash, err := parseHash(id)
	if err != nil {
		return err
	}
	return client.Client.ForgetUncommittedReveal(ctx, hash)
}

func (client *runtimeClient) ForgetVote(ctx context.Context, id string) error {
	hash, err := parseHash(id)
	if err != nil {
		return err
	}
	return client.Client.ForgetVote(ctx, hash)
}

func (client *runtimeClient) FreshTickets(ctx context.Context, id string, round uint8, wallet string, count *big.Int) (uint64, error) {
	hash, err := parseHash(id)
	if err != nil {
		return 0, err
	}
	return client.Client.FreshTickets(ctx, hash, round, wallet, count)
}

func (client *runtimeClient) IsAcceptable(ctx context.Context, id string, digest [32]byte) (bool, error) {
	hash, err := parseHash(id)
	if err != nil {
		return false, err
	}
	return client.Client.IsAcceptable(ctx, hash, digest)
}

func (client *runtimeClient) IsDisclosable(ctx context.Context, id string) (bool, error) {
	hash, err := parseHash(id)
	if err != nil {
		return false, err
	}
	return client.Client.IsDisclosable(ctx, hash)
}

func (client *runtimeClient) IsFunded(ctx context.Context, id string) (bool, error) {
	hash, err := parseHash(id)
	if err != nil {
		return false, err
	}
	return client.Client.IsFunded(ctx, hash)
}

func (client *runtimeClient) MatchingMiners(ctx context.Context, id string, digest [32]byte) ([]string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return nil, err
	}
	return client.Client.MatchingMiners(ctx, hash, digest)
}

func (client *runtimeClient) RecordDisagreement(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.RecordDisagreement(ctx, hash))
}

func (client *runtimeClient) RememberBonded(ctx context.Context, id string, record json.RawMessage) error {
	hash, err := parseHash(id)
	if err != nil {
		return err
	}
	return client.Client.RememberBonded(ctx, hash, record)
}

func (client *runtimeClient) ReportFailure(ctx context.Context, id string, evidence [32]byte) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.ReportFailure(ctx, hash, evidence))
}

func (client *runtimeClient) Resolve(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Resolve(ctx, hash))
}

func (client *runtimeClient) RevealVote(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.RevealVote(ctx, hash))
}

func (client *runtimeClient) RevealedVotes(ctx context.Context, id string, from, to uint64) (map[uint8]map[string][32]byte, error) {
	hash, err := parseHash(id)
	if err != nil {
		return nil, err
	}
	return client.Client.RevealedVotes(ctx, hash, from, to)
}

func (client *runtimeClient) Rule(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Rule(ctx, hash))
}

func (client *runtimeClient) Seal(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Seal(ctx, hash))
}

func (client *runtimeClient) SeatJury(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.SeatJury(ctx, hash))
}

func (client *runtimeClient) Seats(ctx context.Context, id string, round uint8) ([]string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return nil, err
	}
	return client.Client.Seats(ctx, hash, round)
}

func (client *runtimeClient) TimeoutAssignment(ctx context.Context, id string, miner string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.TimeoutAssignment(ctx, hash, miner))
}

func (client *runtimeClient) UpdateBonded(ctx context.Context, id string, update func(json.RawMessage) (json.RawMessage, error)) error {
	hash, err := parseHash(id)
	if err != nil {
		return err
	}
	return client.Client.UpdateBonded(ctx, hash, update)
}
