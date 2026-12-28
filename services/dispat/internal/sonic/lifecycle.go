//go:build !tinygo

package sonic

import (
	"context"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	emptyResultError = "Sonic result requires a nonzero digest and salt"
)

type JobSpec = bindings.MarketTypesJobSpec
type Assignment = bindings.DispatVerificationAssignment

type Result struct {
	JobID, Digest, Salt [32]byte
}

// OpenJob returns the deterministic job ID and transaction hash. The exact
// offer, including its financial terms, must survive a coordinator restart.
func (c *Client) OpenJob(ctx context.Context, spec JobSpec) (string, string, error) {
	sender, err := c.wallet("")
	if err != nil {
		return "", "", err
	}
	if spec.Reward == nil || spec.Reward.Sign() < 0 || spec.Reward.BitLen() > 256 {
		return "", "", errors.New(invalidAmountError)
	}
	data, err := c.jobs.TryPackOpenJob(spec)
	if err != nil {
		return "", "", err
	}
	// The selector precedes a static tuple identical to Solidity's abi.encode(spec).
	id := crypto.Keccak256Hash(common.BigToHash(c.chainID).Bytes(), common.BytesToHash(c.market.Bytes()).Bytes(), common.BytesToHash(sender.Bytes()).Bytes(), data[4:])
	// A first node that stops after this point finds the funded job again on its next start.
	if err := c.writeJobRecord(ctx, id, openedRecordSuffix, spec.ExpiresAt); err != nil {
		return "", "", err
	}
	hash, err := c.send(ctx, payment{c.market, data, spec.Reward})
	return id.Hex(), hash, err
}

func (c *Client) Claim(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackClaim(id))
}

func (c *Client) ReleaseClaim(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackReleaseClaim(id))
}

func (c *Client) Confirm(ctx context.Context, id [32]byte, miner string) (string, error) {
	address, err := parseAddress(miner)
	if err != nil {
		return "", err
	}
	return c.submit(ctx, c.jobs.PackConfirm(id, address))
}

func (c *Client) Assignment(ctx context.Context, id [32]byte, miner string) (Assignment, error) {
	address, err := parseAddress(miner)
	if err != nil {
		return Assignment{}, err
	}
	return readContract(ctx, c, c.market, c.jobs.PackGetAssignment(id, address), c.jobs.UnpackGetAssignment)
}

func (c *Client) IsFunded(ctx context.Context, id [32]byte) (bool, error) {
	return readContract(ctx, c, c.escrow, c.rewards.PackIsFunded(id), c.rewards.UnpackIsFunded)
}

// CommitResult journals the salt and digest before signing, so a restarted
// miner can still reveal; PendingReveals lists them until ForgetReveal.
func (c *Client) CommitResult(ctx context.Context, result Result) (string, error) {
	if result.Digest == ([32]byte{}) || result.Salt == ([32]byte{}) {
		return "", errors.New(emptyResultError)
	}
	miner, err := c.wallet("")
	if err != nil {
		return "", err
	}
	unlock, err := c.lockRevealPreparation(ctx, miner)
	if err != nil {
		return "", err
	}
	defer unlock()
	digest := c.resultCommitment(result, miner)
	if err := c.rememberReveal(ctx, result); err != nil {
		return "", err
	}
	return c.submit(ctx, c.jobs.PackCommitResult(result.JobID, digest))
}

func (c *Client) resultCommitment(result Result, miner common.Address) common.Hash {
	input := c.jobs.PackComputeCommitment(result.JobID, miner, result.Digest, result.Salt)
	return crypto.Keccak256Hash(common.BigToHash(c.chainID).Bytes(), common.BytesToHash(c.market.Bytes()).Bytes(), input[4:])
}

func (c *Client) Seal(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackSeal(id))
}

func (c *Client) Reveal(ctx context.Context, result Result) (string, error) {
	hash, err := c.submit(ctx, c.jobs.PackReveal(result.JobID, result.Digest, result.Salt))
	if err != nil {
		return hash, err
	}
	return hash, c.ForgetReveal(ctx, result.JobID)
}

func (c *Client) Accept(ctx context.Context, id, digest [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackAccept(id, digest))
}

func (c *Client) Expire(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackExpire(id))
}

func (c *Client) Cancel(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackCancel(id))
}

func (c *Client) TimeoutAssignment(ctx context.Context, id [32]byte, miner string) (string, error) {
	address, err := parseAddress(miner)
	if err != nil {
		return "", err
	}
	return c.submit(ctx, c.jobs.PackTimeoutAssignment(id, address))
}

func (c *Client) submit(ctx context.Context, data []byte) (string, error) {
	return c.send(ctx, payment{c.market, data, new(big.Int)})
}

func (c *Client) ReportFailure(ctx context.Context, id, evidence [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackReportFailure(id, evidence))
}
