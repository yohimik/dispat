// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"errors"
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"math"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func (client *runtimeClient) Deployment() marketplace.DeploymentRef {
	return marketplace.DeploymentRef{
		Network: marketplace.NetworkRef{Backend: "sonic", Token: client.chainID.String()},
		Token:   client.market.Hex(),
	}
}

func (client *runtimeClient) PaymentAsset() marketplace.AssetRef {
	return client.profileAsset()
}

func (client *runtimeClient) Inspect(ctx context.Context, job marketplace.JobRef) (marketplace.Job, error) {
	hash, err := client.scopedJobHash(job)
	if err != nil {
		return marketplace.Job{}, err
	}
	entry, err := readContract(ctx, client.Client, client.market, client.jobs.PackGetJob(hash), client.jobs.UnpackGetJob)
	if err != nil {
		return marketplace.Job{}, err
	}
	phases := [...]marketplace.JobPhase{
		"", marketplace.JobOpen, marketplace.JobSettled, marketplace.JobCancelled, marketplace.JobExpired,
		marketplace.JobChallengeable, marketplace.JobDisputed, marketplace.JobSilenced,
	}
	if entry.Status == 0 || int(entry.Status) >= len(phases) {
		return marketplace.Job{}, classifyRuntimeError(ErrUnknownJob)
	}
	spec := entry.Spec
	if spec.Reward == nil || spec.ExpiresAt > math.MaxInt64 || spec.Timeout > uint64(math.MaxInt64/int64(time.Second)) ||
		spec.ChallengeWindow > math.MaxInt || spec.DisclosureWindow > math.MaxInt || uint64(spec.Partition) > uint64(math.MaxInt) {
		return marketplace.Job{}, fmt.Errorf("Sonic marketplace returned invalid job terms for %s", job.Token)
	}
	reward, err := marketplace.NewAmount(client.PaymentAsset(), spec.Reward.String())
	if err != nil {
		return marketplace.Job{}, err
	}
	mode := marketplace.Pinned
	if spec.Bonded {
		mode = marketplace.Bonded
	}
	result := marketplace.Job{
		Ref: job, Sponsor: marketplace.AccountRef{Deployment: job.Deployment, Token: entry.Client.Hex()}, Phase: phases[entry.Status],
		Spec: marketplace.JobSpec{
			Mode: mode, Recipe: spec.Recipe, Reward: reward, ExpiresAt: time.Unix(int64(spec.ExpiresAt), 0),
			ExecutionTimeout: time.Duration(spec.Timeout) * time.Second, Matches: int(spec.Matches), MaximumWorkers: int(spec.MaximumMiners),
			Work: marketplace.WorkCommitment{Run: spec.Run, Task: spec.Task, Policy: spec.Policy, Partition: int(spec.Partition), Attempt: int(spec.Attempt)},
			Policy: marketplace.JobPolicy{MinimumReputation: int(spec.MinimumReputation), StakeMultiple: int(spec.StakeMultiple),
				ChallengeSeconds: int(spec.ChallengeWindow), DisclosureSeconds: int(spec.DisclosureWindow)},
		},
	}
	if result.Phase != marketplace.JobOpen {
		return result, nil
	}
	result.FullyFunded, err = client.Client.IsFunded(ctx, hash)
	if err != nil {
		return marketplace.Job{}, err
	}
	if result.FullyFunded {
		result.AmountFunded = reward
	}
	return result, nil
}

// Assignment readers accept only references issued in this deployment.
var _ marketplace.JobReaderx = (*runtimeClient)(nil)

func (client *runtimeClient) scopedJobHash(job marketplace.JobRef) (common.Hash, error) {
	if job.Deployment != client.Deployment() {
		return common.Hash{}, errors.New("Sonic job reference belongs to another deployment")
	}
	hash, err := parseHash(job.Token)
	if err != nil {
		return common.Hash{}, err
	}
	if hash.Hex() != job.Token {
		return common.Hash{}, errors.New("Sonic job reference is not canonical")
	}
	return hash, nil
}

func (client *runtimeClient) Signer() (marketplace.AccountRef, error) {
	address, err := client.Client.Address()
	if err != nil {
		return marketplace.AccountRef{}, err
	}
	return marketplace.AccountRef{Deployment: client.Deployment(), Token: address}, nil
}

func (client *runtimeClient) AvailableStake(ctx context.Context, account marketplace.AssetAccount) (marketplace.Amount, error) {
	if account.Account.Deployment != client.Deployment() || account.Asset != client.PaymentAsset() {
		return marketplace.Amount{}, errors.New("Sonic stake account or asset belongs to another deployment or network")
	}
	wallet, err := parseAddress(account.Account.Token)
	if err != nil {
		return marketplace.Amount{}, err
	}
	if wallet.Hex() != account.Account.Token {
		return marketplace.Amount{}, errors.New("Sonic stake account reference is not canonical")
	}
	status, err := client.Client.StakeStatus(ctx, wallet.Hex())
	if err != nil {
		return marketplace.Amount{}, err
	}
	return marketplace.NewAmount(account.Asset, status.FreeWei.String())
}

func (client *runtimeClient) RequiredStake(ctx context.Context, job marketplace.JobRef, rank int) (marketplace.Amount, error) {
	hash, err := client.scopedJobHash(job)
	if err != nil {
		return marketplace.Amount{}, err
	}
	lock, err := client.Client.StakeFor(ctx, hash, rank)
	if err != nil {
		return marketplace.Amount{}, err
	}
	return marketplace.NewAmount(client.PaymentAsset(), lock.String())
}
