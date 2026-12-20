//go:build !tinygo

package sonictest

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

// reservationBook is DispatJury.reservations and DispatJury.reserved: the juror bond each fully funded open bonded
// job holds for both of its rounds, and their sum.
type reservationBook struct {
	jobs  map[common.Hash]*big.Int
	total *big.Int
}

func newReservationBook() reservationBook {
	return reservationBook{jobs: map[common.Hash]*big.Int{}, total: new(big.Int)}
}

func (b *reservationBook) of(id common.Hash) *big.Int {
	if b.jobs[id] == nil {
		return new(big.Int)
	}
	return new(big.Int).Set(b.jobs[id])
}

// admission is one DispatJury.admit call: the job's client, juror fee and creation block, and what the same
// transaction already reserved for earlier jobs of a batch.
type admission struct {
	client       common.Address
	fee          *big.Int
	createdBlock uint64
	pending      *big.Int
}

// admit is DispatJury.admit, the one place the fake decides admission: a job reserves POOL_SEATS seat locks, and
// both the bond held before its creation block outside its client and the bond nobody asked to release must cover
// every reservation with this one. It returns the job's reservation.
func (n *Node) admit(request admission) (*big.Int, error) {
	need := new(big.Int).Mul(request.fee, big.NewInt(poolSeats*jurorLockMultiple))
	total := new(big.Int).Add(n.reservations.total, request.pending)
	total.Add(total, need)
	frozen := new(big.Int).Sub(valueBefore(n.vault.totalHistory, request.createdBlock), n.vault.bondBefore(request.client, request.createdBlock))
	if frozen.Cmp(total) < 0 || n.vault.totalBonded.Cmp(total) < 0 {
		return nil, reverted(shallowPool)
	}
	return need, nil
}

// admitFunded is DispatMarketplace.reserve for a job whose funding completes on its own: only a bonded job reserves.
func (n *Node) admitFunded(job *Job) (*big.Int, error) {
	if !job.Spec.Bonded {
		return nil, nil
	}
	return n.admit(admission{client: job.Client, fee: jurorFee(job), createdBlock: job.CreatedBlock, pending: new(big.Int)})
}

// reserve records an admitted job's reservation; a nil reservation (a pinned job) records nothing.
func (n *Node) reserve(id common.Hash, need *big.Int) {
	if need == nil {
		return
	}
	b := &n.reservations
	b.jobs[id] = new(big.Int).Set(need)
	b.total.Add(b.total, need)
	n.emit(JuryAddress, "SeatsReserved", [32]byte(id), new(big.Int).Set(need), new(big.Int).Set(b.total))
}

// release is DispatJury.release and the first step of settleJurors; a job without a reservation changes nothing.
func (n *Node) release(id common.Hash) {
	b := &n.reservations
	held := b.jobs[id]
	if held == nil {
		return
	}
	delete(b.jobs, id)
	b.total.Sub(b.total, held)
	n.emit(JuryAddress, "SeatsReleased", [32]byte(id), held, new(big.Int).Set(b.total))
}
