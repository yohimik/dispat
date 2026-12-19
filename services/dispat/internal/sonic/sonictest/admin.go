//go:build !tinygo

package sonictest

import (
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// Wei is whole S in wei.
func Wei(s int64) *big.Int { return new(big.Int).Mul(big.NewInt(s), big.NewInt(1e18)) }

// JobOptions describe a bonded job to place on the chain.
type JobOptions struct {
	ID     common.Hash
	Client common.Address
	Miners []common.Address
	// Reward is the gross reward in wei.
	Reward           *hexutil.Big
	Status           uint8
	Result           common.Hash
	ChallengeSeconds uint64
	// DisclosedAgo places the disclosure this many seconds in the past.
	DisclosedAgo  uint64
	ExpiresIn     int64
	TimeoutSecond uint64
	Disagrees     bool
	StakeMultiple uint8
}

// AddJob places a bonded job created in a new block and locks each miner's stake for it from its free stake.
func (n *Node) AddJob(options JobOptions) {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.now()
	n.advance()
	job := &Job{Client: options.Client, Status: options.Status, Result: options.Result, Miners: options.Miners, CreatedBlock: n.head, Disagrees: options.Disagrees, Locks: map[common.Address]*big.Int{}}
	job.Spec = bindings.MarketTypesJobSpec{Reward: (*big.Int)(options.Reward), Matches: uint8(max(2, len(options.Miners))), Bonded: true, StakeMultiple: max(options.StakeMultiple, 9),
		ChallengeWindow: max(options.ChallengeSeconds, 3600), Timeout: max(options.TimeoutSecond, 60), ExpiresAt: uint64(int64(now) + max(options.ExpiresIn, 3600))}
	job.Spec.MaximumMiners = job.Spec.Matches
	if options.DisclosedAgo > 0 {
		job.DisclosedAt = now - options.DisclosedAgo
	}
	for rank, miner := range options.Miners {
		lock := stakeFor(job, int64(rank))
		job.Locks[miner] = lock
		amount(n.vault.locked, miner).Add(amount(n.vault.locked, miner), lock)
		free := amount(n.vault.free, miner)
		free.Sub(free, minimum(free, lock))
	}
	n.jobs[options.ID] = job
}

// Job returns a copy of a job.
func (n *Node) Job(id common.Hash) Job {
	n.mu.Lock()
	defer n.mu.Unlock()
	return *n.job(id)
}

// SetStatus changes a job's status, for a transition the fake does not model (disclosure, silence).
func (n *Node) SetStatus(id common.Hash, status uint8, disclosedAgo uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	job := n.job(id)
	job.Status = status
	if disclosedAgo > 0 {
		job.DisclosedAt = n.now() - disclosedAgo
	}
}

// Disclose makes an open job challengeable: the miners disclosed the result the given seconds ago.
func (n *Node) Disclose(id common.Hash, result common.Hash, miners []common.Address, disclosedAgo uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	job := n.job(id)
	job.Status, job.Result, job.Miners, job.DisclosedAt = StatusChallengeable, result, miners, n.now()-disclosedAgo
}

// Bond places stake bonded as a juror before the current block.
func (n *Node) Bond(account common.Address, wei *big.Int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.advance()
	amount(n.vault.bond, account).Add(amount(n.vault.bond, account), wei)
	bond := new(big.Int).Set(amount(n.vault.bond, account))
	n.vault.history[account] = append(n.vault.history[account], checkpoint{since: n.head, bond: bond})
	n.emit(StakeAddress, "JurorBonded", account, bond)
}

// Deposit places free stake.
func (n *Node) Deposit(account common.Address, wei *big.Int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	amount(n.vault.free, account).Add(amount(n.vault.free, account), wei)
}

// StakeOf is an account's free, locked and unbonding stake, credits, bond and seat locks.
type StakeOf struct{ Free, Locked, Unbonding, Credits, Bond, SeatLocked *hexutil.Big }

func (n *Node) Stake(account common.Address) StakeOf {
	n.mu.Lock()
	defer n.mu.Unlock()
	v := &n.vault
	c := func(values map[common.Address]*big.Int) *hexutil.Big {
		return (*hexutil.Big)(new(big.Int).Set(amount(values, account)))
	}
	return StakeOf{c(v.free), c(v.locked), c(v.unbonding), c(v.credits), c(v.bond), c(v.seatLocked)}
}

// Case returns a case and its rounds' seats.
func (n *Node) Case(id common.Hash) (bindings.DispatJuryCase, [][]bindings.DispatJurySeat) {
	n.mu.Lock()
	defer n.mu.Unlock()
	current := n.cases[id]
	if current == nil {
		return bindings.DispatJuryCase{}, nil
	}
	var seats [][]bindings.DispatJurySeat
	for _, r := range current.rounds {
		if r != nil {
			seats = append(seats, append([]bindings.DispatJurySeat{}, r.seats...))
		}
	}
	return current.DispatJuryCase, seats
}

// Vote records a seated juror's revealed vote directly, for the other seats of a jury.
func (n *Node) Vote(id common.Hash, juror common.Address, digest common.Hash) {
	n.mu.Lock()
	defer n.mu.Unlock()
	current := n.cases[id]
	r := current.rounds[current.Round]
	r.votes[juror] = &vote{commitment: digest, digest: digest}
	n.emit(JuryAddress, "VoteRevealed", [32]byte(id), current.Round, juror, [32]byte(digest))
}

// Seat seats a juror directly with the given key, for the other seats of a jury.
func (n *Node) Seat(id common.Hash, juror common.Address, key common.Hash) {
	n.mu.Lock()
	defer n.mu.Unlock()
	current := n.cases[id]
	r := current.rounds[current.Round]
	amount(n.vault.seatLocked, juror).Add(amount(n.vault.seatLocked, juror), current.seatLock())
	at := len(r.seats)
	for at > 0 && new(big.Int).SetBytes(r.seats[at-1].Key[:]).Cmp(key.Big()) > 0 {
		at--
	}
	r.seats = append(r.seats[:at], append([]bindings.DispatJurySeat{{Juror: juror, Key: key}}, r.seats[at:]...)...)
}

// adminService exposes the same controls as the fake_ RPC namespace to a test in another process.
type adminService struct{ n *Node }

func (s *adminService) AddJob(options JobOptions) { s.n.AddJob(options) }

func (s *adminService) SetStatus(id common.Hash, status uint8, disclosedAgo uint64) {
	s.n.SetStatus(id, status, disclosedAgo)
}

func (s *adminService) Disclose(id common.Hash, result common.Hash, miners []common.Address, disclosedAgo uint64) {
	s.n.Disclose(id, result, miners, disclosedAgo)
}

func (s *adminService) Rewind(seconds uint64) { s.n.Rewind(seconds) }

func (s *adminService) Mine(blocks uint64) { s.n.Mine(blocks) }

func (s *adminService) Fund(account common.Address, wei *hexutil.Big) {
	s.n.Fund(account, (*big.Int)(wei))
}

func (s *adminService) Bond(account common.Address, wei *hexutil.Big) {
	s.n.Bond(account, (*big.Int)(wei))
}

func (s *adminService) Deposit(account common.Address, wei *hexutil.Big) {
	s.n.Deposit(account, (*big.Int)(wei))
}

func (s *adminService) Methods() []string { return s.n.Methods() }

// Wallet funds the wallet of a hex private key and returns its address, for a test that has no secp256k1.
func (s *adminService) Wallet(key string, wei *hexutil.Big) (common.Address, error) {
	private, err := crypto.HexToECDSA(strings.TrimPrefix(key, "0x"))
	if err != nil {
		return common.Address{}, err
	}
	address := crypto.PubkeyToAddress(private.PublicKey)
	s.n.Fund(address, (*big.Int)(wei))
	return address, nil
}

func (s *adminService) Fail(method string) { s.n.Fail(method) }

func (s *adminService) Stake(account common.Address) StakeOf { return s.n.Stake(account) }

func (s *adminService) Job(id common.Hash) Job { return s.n.Job(id) }

func (s *adminService) Case(id common.Hash) bindings.DispatJuryCase {
	current, _ := s.n.Case(id)
	return current
}

func (s *adminService) Seat(id common.Hash, juror common.Address, key common.Hash) {
	s.n.Seat(id, juror, key)
}

func (s *adminService) Vote(id common.Hash, juror common.Address, digest common.Hash) {
	s.n.Vote(id, juror, digest)
}

func minimum(a, b *big.Int) *big.Int {
	if a.Cmp(b) < 0 {
		return a
	}
	return b
}
