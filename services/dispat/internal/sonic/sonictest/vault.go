//go:build !tinygo

package sonictest

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

type checkpoint struct {
	since uint64
	bond  *big.Int
}

// vault is DispatStake: free, locked and unbonding stake, juror bonds with their releasing part, and the pots.
type vault struct {
	free, locked, unbonding, credits, bond, releasing, seatLocked map[common.Address]*big.Int
	unbondingAt, releaseAt                                        map[common.Address]*uint64
	history                                                       map[common.Address][]checkpoint
	totalHistory                                                  []checkpoint
	totalBonded, totalReleasing                                   *big.Int
	pots                                                          map[common.Hash]*big.Int
	burned                                                        *big.Int
}

func newVault() vault {
	balances := func() map[common.Address]*big.Int { return map[common.Address]*big.Int{} }
	return vault{free: balances(), locked: balances(), unbonding: balances(), credits: balances(), bond: balances(), releasing: balances(),
		seatLocked: balances(), unbondingAt: map[common.Address]*uint64{}, releaseAt: map[common.Address]*uint64{},
		history: map[common.Address][]checkpoint{}, totalBonded: new(big.Int), totalReleasing: new(big.Int),
		pots: map[common.Hash]*big.Int{}, burned: new(big.Int)}
}

func amount(values map[common.Address]*big.Int, account common.Address) *big.Int {
	if values[account] == nil {
		values[account] = new(big.Int)
	}
	return values[account]
}

func at(times map[common.Address]*uint64, account common.Address) uint64 {
	if times[account] == nil {
		return 0
	}
	return *times[account]
}

func (v *vault) pot(id common.Hash) *big.Int {
	if v.pots[id] == nil {
		v.pots[id] = new(big.Int)
	}
	return v.pots[id]
}

func valueBefore(changes []checkpoint, block uint64) *big.Int {
	value := new(big.Int)
	for _, change := range changes {
		if change.since < block {
			value = change.bond
		}
	}
	return new(big.Int).Set(value)
}

func (v *vault) bondBefore(account common.Address, block uint64) *big.Int {
	return valueBefore(v.history[account], block)
}

// lockableBond is the bond a seat can still lock: the bond plus the part that is releasing.
func (v *vault) lockableBond(account common.Address) *big.Int {
	return new(big.Int).Add(amount(v.bond, account), amount(v.releasing, account))
}

func record(changes []checkpoint, block uint64, value *big.Int) []checkpoint {
	if len(changes) > 0 && changes[len(changes)-1].since == block {
		changes[len(changes)-1].bond = new(big.Int).Set(value)
		return changes
	}
	return append(changes, checkpoint{since: block, bond: new(big.Int).Set(value)})
}

// setBond is DispatStake.setBond: the account's and the total's checkpoints at this block.
func (n *Node) setBond(account common.Address, bond *big.Int) {
	v := &n.vault
	v.totalBonded.Add(v.totalBonded, bond).Sub(v.totalBonded, amount(v.bond, account))
	v.bond[account] = new(big.Int).Set(bond)
	v.history[account] = record(v.history[account], n.head, bond)
	v.totalHistory = record(v.totalHistory, n.head, v.totalBonded)
	n.emit(StakeAddress, "JurorBonded", account, new(big.Int).Set(bond))
}

func (n *Node) lockStake(account common.Address, wei *big.Int) {
	v := &n.vault
	amount(v.free, account).Sub(amount(v.free, account), wei)
	amount(v.locked, account).Add(amount(v.locked, account), wei)
}

func (n *Node) unlockStake(account common.Address, wei *big.Int) {
	if wei == nil || wei.Sign() == 0 {
		return
	}
	v := &n.vault
	amount(v.locked, account).Sub(amount(v.locked, account), wei)
	amount(v.free, account).Add(amount(v.free, account), wei)
}

func (n *Node) slashStake(account common.Address, wei *big.Int, id common.Hash) {
	if wei.Sign() == 0 {
		return
	}
	amount(n.vault.locked, account).Sub(amount(n.vault.locked, account), wei)
	n.vault.pot(id).Add(n.vault.pot(id), wei)
}

// seatLockable is DispatStake.lockSeat's check as DispatJury.claimSeat calls it: the seat lock, or the whole free bond
// when less is free but at least the absence charge (ABSENCE_MULTIPLE fees); evicted is the account's own seat the
// claim unseats first.
func (v *vault) seatLockable(account common.Address, evicted, lock *big.Int) (*big.Int, error) {
	free := new(big.Int).Sub(v.lockableBond(account), amount(v.seatLocked, account))
	taken := minimum(free.Add(free, evicted), new(big.Int).Set(lock))
	floor := new(big.Int).Mul(new(big.Int).Div(lock, big.NewInt(jurorLockMultiple)), big.NewInt(absenceMultiple))
	if taken.Sign() <= 0 || taken.Cmp(floor) < 0 {
		return nil, reverted(invalidAmount)
	}
	return taken, nil
}

func (v *vault) lockSeat(account common.Address, wei *big.Int) {
	amount(v.seatLocked, account).Add(amount(v.seatLocked, account), wei)
}

func (v *vault) unlockSeat(account common.Address, wei *big.Int) {
	amount(v.seatLocked, account).Sub(amount(v.seatLocked, account), wei)
}

// slashSeat is DispatStake.slashSeat: the releasing bond pays first, then the bond.
func (n *Node) slashSeat(account common.Address, lock, wei *big.Int, id common.Hash) {
	v := &n.vault
	amount(v.seatLocked, account).Sub(amount(v.seatLocked, account), lock)
	if wei.Sign() == 0 {
		return
	}
	releasing := minimum(new(big.Int).Set(amount(v.releasing, account)), wei)
	amount(v.releasing, account).Sub(amount(v.releasing, account), releasing)
	v.totalReleasing.Sub(v.totalReleasing, releasing)
	if rest := new(big.Int).Sub(wei, releasing); rest.Sign() > 0 {
		n.setBond(account, new(big.Int).Sub(amount(v.bond, account), rest))
	}
	v.pot(id).Add(v.pot(id), wei)
}

// payPot credits at most what the pot holds and returns what it paid.
func (n *Node) payPot(id common.Hash, account common.Address, wei *big.Int) *big.Int {
	paid := minimum(new(big.Int).Set(wei), new(big.Int).Set(n.vault.pot(id)))
	if paid.Sign() <= 0 {
		return new(big.Int)
	}
	n.vault.pot(id).Sub(n.vault.pot(id), paid)
	amount(n.vault.credits, account).Add(amount(n.vault.credits, account), paid)
	return paid
}

func (n *Node) burnPot(id common.Hash) {
	n.vault.burned.Add(n.vault.burned, n.vault.pot(id))
	n.vault.pots[id] = new(big.Int)
}

func (n *Node) prepareStake(c call) (func(), error) {
	v := &n.vault
	free := amount(v.free, c.from)
	now := n.now()
	switch c.name {
	case "deposit":
		if c.value.Sign() == 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			free.Add(free, c.value)
			n.emit(StakeAddress, "Deposited", c.from, c.value)
		}, nil
	case "requestWithdraw":
		requested := c.args[0].(*big.Int)
		if requested.Sign() == 0 || requested.Cmp(free) > 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			free.Sub(free, requested)
			amount(v.unbonding, c.from).Add(amount(v.unbonding, c.from), requested)
			due := now + unbondingSeconds
			v.unbondingAt[c.from] = &due
			n.emit(StakeAddress, "WithdrawalRequested", c.from, requested, due)
		}, nil
	case "withdraw":
		recipient := c.args[0].(common.Address)
		matured := new(big.Int)
		if now >= at(v.unbondingAt, c.from) {
			matured.Set(amount(v.unbonding, c.from))
		}
		paid := new(big.Int).Add(matured, amount(v.credits, c.from))
		if recipient == (common.Address{}) || paid.Sign() == 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			amount(v.unbonding, c.from).Sub(amount(v.unbonding, c.from), matured)
			v.credits[c.from] = new(big.Int)
			n.balance(recipient).Add(n.balance(recipient), paid)
			n.emit(StakeAddress, "Withdrawn", c.from, recipient, paid)
		}, nil
	case "setJurorBond":
		return n.prepareBond(c, free, now)
	case "releaseJurorBond":
		releasing := amount(v.releasing, c.from)
		if now < at(v.releaseAt, c.from) {
			return nil, reverted(notReady)
		}
		unlocked := new(big.Int).Sub(v.lockableBond(c.from), amount(v.seatLocked, c.from))
		released := minimum(minimum(new(big.Int).Set(releasing), unlocked), n.spareBond())
		if released.Sign() <= 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			releasing.Sub(releasing, released)
			v.totalReleasing.Sub(v.totalReleasing, released)
			free.Add(free, released)
			n.emit(StakeAddress, "JurorBondReleased", c.from, released)
		}, nil
	}
	return nil, errors.New(unexpectedMutation + " " + c.name)
}

// spareBond is what the pool's lockable bond holds above the jury's reservations: a released bond never takes it below.
func (n *Node) spareBond() *big.Int {
	lockable := new(big.Int).Add(n.vault.totalBonded, n.vault.totalReleasing)
	spare := lockable.Sub(lockable, n.reservations.total)
	if spare.Sign() < 0 {
		return new(big.Int)
	}
	return spare
}

// prepareBond is DispatStake.setJurorBond: a rise takes the releasing bond back first, a cut starts a release.
func (n *Node) prepareBond(c call, free *big.Int, now uint64) (func(), error) {
	v := &n.vault
	bond := c.args[0].(*big.Int)
	current := amount(v.bond, c.from)
	releasing := amount(v.releasing, c.from)
	if bond.Cmp(current) == 0 || bond.Sign() != 0 && bond.Cmp(minimumJurorBond) < 0 {
		return nil, reverted(invalidAmount)
	}
	if bond.Cmp(current) > 0 {
		rise := new(big.Int).Sub(bond, current)
		returning := minimum(new(big.Int).Set(releasing), rise)
		paid := new(big.Int).Sub(rise, returning)
		if paid.Cmp(free) > 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			free.Sub(free, paid)
			releasing.Sub(releasing, returning)
			v.totalReleasing.Sub(v.totalReleasing, returning)
			n.setBond(c.from, bond)
		}, nil
	}
	return func() {
		cut := new(big.Int).Sub(current, bond)
		releasing.Add(releasing, cut)
		v.totalReleasing.Add(v.totalReleasing, cut)
		due := now + releaseSeconds
		v.releaseAt[c.from] = &due
		n.emit(StakeAddress, "JurorBondReleasing", c.from, new(big.Int).Set(releasing), due)
		n.setBond(c.from, bond)
	}, nil
}
