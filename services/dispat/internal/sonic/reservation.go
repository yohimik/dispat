//go:build !tinygo

package sonic

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

const (
	// poolReservationSeats is DispatJury.POOL_SEATS: the seat locks of 11 juror fees a funded bonded job reserves.
	poolReservationSeats = 16
	// reservationLockMultiple is DispatJury.JUROR_LOCK_MULTIPLE: a seat lock is this many juror fees.
	reservationLockMultiple = 11
	// Values: what open bonded jobs reserve, the bond that backs new jobs, this job's reservation.
	// Values: the capacity refusal, the rejected estimate.
	refusedFundingFormat = "%w: %w"
	poolCapacityFormat   = "the juror pool's capacity is exhausted (ShallowPool): open bonded jobs reserve %s of the %s of juror bond that can back a new job (bond held before the job's creation outside its client, and not being released), and this job needs %s more, 176 juror fees; the pool must hold 8.8 times the rewards of all open bonded jobs. Wait until open bonded jobs end, lower the reward, or post the work as pinned jobs"
)

// CapacityRequest names what DispatJury.admit measures for one bonded job: its client, its juror fee and the block
// it was or will be created in.
type CapacityRequest struct {
	Client       string
	FeeWei       *big.Int
	CreatedBlock uint64
}

// PoolCapacity is DispatJury.admit's measure when a bonded job becomes fully funded: the job reserves NeedWei, and
// both the bond held before its creation block outside its client (FrozenWei) and the bond nobody asked to release
// (BondedWei) must cover every open job's reservation (ReservedWei) with it.
type PoolCapacity struct {
	FrozenWei, BondedWei, ReservedWei, NeedWei *big.Int
}

// BackingWei is the bond that can back reservations: the smaller of the two measures.
func (p PoolCapacity) BackingWei() *big.Int {
	if p.FrozenWei.Cmp(p.BondedWei) < 0 {
		return new(big.Int).Set(p.FrozenWei)
	}
	return new(big.Int).Set(p.BondedWei)
}

// IsAdmitted reports whether DispatJury.admit would reserve the job.
func (p PoolCapacity) IsAdmitted() bool {
	total := new(big.Int).Add(p.ReservedWei, p.NeedWei)
	return p.BackingWei().Cmp(total) >= 0
}

// Check refuses, in words, a job DispatJury.admit would refuse.
func (p PoolCapacity) Check() error {
	if p.IsAdmitted() {
		return nil
	}
	return fmt.Errorf(poolCapacityFormat, FormatAmount(p.ReservedWei), FormatAmount(p.BackingWei()), FormatAmount(p.NeedWei))
}

// Reserved is DispatJury.reserved: the juror bond every open funded bonded job holds.
func (c *Client) Reserved(ctx context.Context) (*big.Int, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	return readContract(ctx, c, c.jury, c.court.PackReserved(), c.court.UnpackReserved)
}

// Reservation is DispatJury.reservations: the juror bond one job holds, zero once it ended or while unfunded.
func (c *Client) Reservation(ctx context.Context, id [32]byte) (*big.Int, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	return readContract(ctx, c, c.jury, c.court.PackReservations(id), c.court.UnpackReservations)
}

// ReleasableBond is what DispatStake.releaseJurorBond can still return to anyone: the pool's lockable bond (bonded
// and releasing) above the jury's reservations, zero when they hold all of it.
func (c *Client) ReleasableBond(ctx context.Context) (*big.Int, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	bonded, err := readContract(ctx, c, c.stake, c.vault.PackTotalBonded(), c.vault.UnpackTotalBonded)
	if err != nil {
		return nil, err
	}
	releasing, err := readContract(ctx, c, c.stake, c.vault.PackTotalReleasing(), c.vault.UnpackTotalReleasing)
	if err != nil {
		return nil, err
	}
	reserved, err := c.Reserved(ctx)
	if err != nil {
		return nil, err
	}
	spare := bonded.Add(bonded, releasing).Sub(bonded, reserved)
	if spare.Sign() < 0 {
		return new(big.Int), nil
	}
	return spare, nil
}

// PoolCapacity measures what DispatJury.admit measures for a job.
func (c *Client) PoolCapacity(ctx context.Context, request CapacityRequest) (PoolCapacity, error) {
	client, err := c.wallet(request.Client)
	if err != nil {
		return PoolCapacity{}, err
	}
	if err = c.bonded(ctx); err != nil {
		return PoolCapacity{}, err
	}
	block := new(big.Int).SetUint64(request.CreatedBlock)
	total, err := readContract(ctx, c, c.stake, c.vault.PackTotalBondedBefore(block), c.vault.UnpackTotalBondedBefore)
	if err != nil {
		return PoolCapacity{}, err
	}
	own, err := readContract(ctx, c, c.stake, c.vault.PackBondBefore(client, block), c.vault.UnpackBondBefore)
	if err != nil {
		return PoolCapacity{}, err
	}
	bonded, err := readContract(ctx, c, c.stake, c.vault.PackTotalBonded(), c.vault.UnpackTotalBonded)
	if err != nil {
		return PoolCapacity{}, err
	}
	reserved, err := c.Reserved(ctx)
	if err != nil {
		return PoolCapacity{}, err
	}
	need := new(big.Int).Mul(request.FeeWei, big.NewInt(poolReservationSeats*reservationLockMultiple))
	return PoolCapacity{FrozenWei: total.Sub(total, own), BondedWei: bonded, ReservedWei: reserved, NeedWei: need}, nil
}

// explainRefusedFunding says why a funding the chain refused would fail when it is the pool's capacity: the
// funding that completes a bonded job reserves its juror bond or is refused (ShallowPool). It returns nil when the
// capacity does not explain the refusal or cannot be read.
func (c *Client) explainRefusedFunding(ctx context.Context, id common.Hash) error {
	job, err := c.Job(ctx, id.Hex())
	if err != nil || !job.Bonded {
		return nil
	}
	fee, err := c.JurorFee(ctx, id)
	if err != nil {
		return nil
	}
	created, err := c.CreatedBlock(ctx, id)
	if err != nil {
		return nil
	}
	capacity, err := c.PoolCapacity(ctx, CapacityRequest{Client: job.Client, FeeWei: fee, CreatedBlock: created})
	if err != nil {
		return nil
	}
	if refusal := capacity.Check(); refusal != nil {
		return fmt.Errorf(refusedFundingFormat, refusal, ErrRejectedEstimate)
	}
	return nil
}
