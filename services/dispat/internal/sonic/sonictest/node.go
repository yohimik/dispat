//go:build !tinygo

// Package sonictest is a loopback Sonic node that keeps the state of the stake vault, the jury, the marketplace
// with its escrow and its reputation, for tests that drive the real client and, through cmd/fakesonic, the real
// binary. It follows the contracts' rules closely enough to refuse what they refuse; Foundry and Anvil remain the
// reference for the money they move. Known differences: it emits only the events the client reads or a test
// counts, and the reputation's per-counterparty day is measured from the last scoring time, which a rewind moves,
// rather than by calendar day.
package sonictest

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	// ChainID is the chain a node reports unless NewOnChain names another.
	ChainID          = 146
	estimatedGas     = 60000
	gasPriceWei      = 10
	latestBlockTag   = "latest"
	pendingBlockTag  = "pending"
	revertedFormat   = revertedPrefix + ": %s"
	revertedPrefix   = "execution reverted"
	unknownCallError = "fake Sonic node: unexpected contract call"
)

var (
	// The contracts sit at fixed addresses so tests can name them.
	MarketAddress     = common.HexToAddress("0x00000000000000000000000000000000000a0001")
	StakeAddress      = common.HexToAddress("0x00000000000000000000000000000000000a0002")
	JuryAddress       = common.HexToAddress("0x00000000000000000000000000000000000a0003")
	EscrowAddress     = common.HexToAddress("0x00000000000000000000000000000000000a0004")
	ReputationAddress = common.HexToAddress("0x00000000000000000000000000000000000a0005")
	// SettlementAddress is the linked DispatBondedSettlement library.
	SettlementAddress = common.HexToAddress("0x00000000000000000000000000000000000a0006")
	// TreasuryAddress receives the escrow's commission.
	TreasuryAddress = common.HexToAddress("0x00000000000000000000000000000000000a0007")
)

// Node is the loopback chain. Its clock is the wall clock: tests move a job or a case through time with Rewind,
// which shifts every recorded time into the past, because the client compares deadlines with time.Now.
type Node struct {
	mu sync.Mutex
	// chainID is the chain this node reports, signs transactions for and binds job ids and commitments to.
	chainID  uint64
	contract map[common.Address]*abi.ABI
	head     uint64
	// times holds every block's timestamp.
	times    map[uint64]uint64
	balances map[common.Address]*big.Int
	nonces   map[common.Address]uint64
	logs     []types.Log
	receipts map[common.Hash]*types.Receipt
	txs      map[common.Hash]*types.Transaction
	// sent lists the applied transactions as "contract.method" from sender, oldest first.
	sent []Sent
	jobs map[common.Hash]*Job
	// lastAttempt is DispatMarketplace.lastAttempt: the latest job of each partition of a client's run and task.
	lastAttempt map[common.Hash]common.Hash
	// commissionRemainder is DispatEscrow.commissionRemainder: the sub-wei commission carried within a task group.
	commissionRemainder map[common.Hash]*big.Int
	vault               vault
	// reputation is DispatReputation, which only the marketplace writes.
	reputation reputation
	// escrowCredits are DispatEscrow.credits: payouts, refunds and the treasury's commission.
	escrowCredits map[common.Address]*big.Int
	// wiring holds the addresses each contract reports for the others; codes the runtime code of each address.
	wiring map[string]common.Address
	codes  map[common.Address][]byte
	// answers replaces what a read of "address.method" returns, for a contract whose constants differ.
	answers map[string][]any
	cases   map[common.Hash]*juryCase
	// reservations is the juror bond open bonded jobs hold.
	reservations reservationBook
	// failing names a "contract.method" every estimate of which reverts, to test a refused transaction.
	failing string
	// failingFrom, when set, limits failing to transactions from this sender.
	failingFrom common.Address
	// lateBlocks mines that many blocks before the next transaction of a "contract.method" lands, after its
	// estimate passed: a transaction that waited in the mempool.
	lateBlocks map[string]uint64
	// reads counts the answered and failed reads of each "contract.method".
	reads map[string]int
	// withholding names a "contract.method" whose mined transactions get no receipt until released, as a node
	// that mined a transaction whose sender was killed before it read the receipt; withheld holds those receipts.
	withholding string
	withheld    map[common.Hash]*types.Receipt
	// controls hold, break and record single signed transactions, for the settlement races.
	controls settlementControls
	// history is how state read at an earlier block is answered.
	history pastState
	// requests counts the HTTP requests of clients, the tests' own fake_ calls left out.
	requests clientRequests
	// mempool holds the nonce and price rules a test turns on.
	mempool mempool
}

// Sent is one applied transaction.
type Sent struct {
	Method string
	From   common.Address
	Value  *big.Int
}

// New starts an empty chain at block 100.
func New() *Node { return NewOnChain(ChainID) }

// NewOnChain is New for another chain id, as a second network beside the first.
func NewOnChain(chainID uint64) *Node {
	n := &Node{chainID: chainID, contract: map[common.Address]*abi.ABI{}, head: 100, balances: map[common.Address]*big.Int{}, nonces: map[common.Address]uint64{},
		receipts: map[common.Hash]*types.Receipt{}, txs: map[common.Hash]*types.Transaction{}, jobs: map[common.Hash]*Job{}, lastAttempt: map[common.Hash]common.Hash{}, commissionRemainder: map[common.Hash]*big.Int{}, cases: map[common.Hash]*juryCase{}, reservations: newReservationBook(), vault: newVault(), reputation: newReputation(),
		times: map[uint64]uint64{}, escrowCredits: map[common.Address]*big.Int{}, wiring: deployedWiring(), codes: deployedCodes(), answers: map[string][]any{}, reads: map[string]int{}, controls: newSettlementControls(), mempool: newMempool()}
	for block := range n.head + 1 {
		n.times[block] = n.now() - (n.head - block)
	}
	for address, metadata := range map[common.Address]*struct{ ABI string }{
		MarketAddress: {bindings.MarketplaceMetaData.ABI}, StakeAddress: {bindings.StakeMetaData.ABI}, JuryAddress: {bindings.JuryMetaData.ABI},
		EscrowAddress: {bindings.EscrowMetaData.ABI}, ReputationAddress: {bindings.ReputationMetaData.ABI},
	} {
		parsed, err := abi.JSON(strings.NewReader(metadata.ABI))
		if err != nil {
			panic(err)
		}
		n.contract[address] = &parsed
	}
	return n
}

// Handler serves the eth namespace for the client and the fake namespace for tests in another process.
func (n *Node) Handler() (http.Handler, error) {
	server := rpc.NewServer()
	if err := server.RegisterName("eth", &ethService{n}); err != nil {
		return nil, err
	}
	if err := server.RegisterName("fake", &adminService{n}); err != nil {
		return nil, err
	}
	return countingHandler{counter: &n.requests, next: server}, nil
}

// Serve starts an HTTP server on loopback; the caller closes it.
func (n *Node) Serve() (*httptest.Server, error) {
	handler, err := n.Handler()
	if err != nil {
		return nil, err
	}
	return httptest.NewServer(handler), nil
}

func (n *Node) now() uint64 { return uint64(time.Now().Unix()) - n.controls.clockBehind }

// Head is the latest block.
func (n *Node) Head() uint64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.head
}

// Mine adds empty blocks.
func (n *Node) Mine(blocks uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for range blocks {
		n.advance()
	}
}

// advance mines one block at the current time.
func (n *Node) advance() {
	n.head++
	n.times[n.head] = n.now()
}

// Fund credits a wallet's balance.
func (n *Node) Fund(account common.Address, wei *big.Int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.balance(account).Add(n.balance(account), wei)
}

// Balance is a wallet's balance outside the contracts.
func (n *Node) Balance(account common.Address) *big.Int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return new(big.Int).Set(n.balance(account))
}

func (n *Node) balance(account common.Address) *big.Int {
	if n.balances[account] == nil {
		n.balances[account] = new(big.Int)
	}
	return n.balances[account]
}

// Sent lists the applied transactions.
func (n *Node) Sent() []Sent {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]Sent(nil), n.sent...)
}

// Methods lists the applied transactions' "contract.method" names.
func (n *Node) Methods() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	methods := make([]string, len(n.sent))
	for i, sent := range n.sent {
		methods[i] = sent.Method
	}
	return methods
}

// Fail makes every estimate of the "contract.method" revert; an empty name clears it.
func (n *Node) Fail(method string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.failing, n.failingFrom = method, common.Address{}
}

// FailFrom makes every estimate of the "contract.method" from one sender revert, as a miner that cannot reach the
// chain at that step; an empty name clears it.
func (n *Node) FailFrom(method string, from common.Address) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.failing, n.failingFrom = method, from
}

// WithholdReceipts keeps the receipts of the "contract.method"'s mined transactions back until ReleaseReceipts.
func (n *Node) WithholdReceipts(method string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.withholding = method
	if n.withheld == nil {
		n.withheld = map[common.Hash]*types.Receipt{}
	}
}

// ReleaseReceipts answers every withheld receipt from now on and withholds no more.
func (n *Node) ReleaseReceipts() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for hash, receipt := range n.withheld {
		n.receipts[hash] = receipt
	}
	n.withholding, n.withheld = "", nil
}

// Delay mines blocks before the next transaction of the "contract.method" lands, after its estimate passed.
func (n *Node) Delay(method string, blocks uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.lateBlocks == nil {
		n.lateBlocks = map[string]uint64{}
	}
	n.lateBlocks[method] = blocks
}

// Rewind moves every recorded time of the chain the given seconds into the past.
func (n *Node) Rewind(seconds uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	back := func(at *uint64) {
		if *at > seconds {
			*at -= seconds
		}
	}
	for block, at := range n.times {
		n.times[block] = at - min(at, seconds)
	}
	for _, job := range n.jobs {
		back(&job.DisclosedAt)
		back(&job.SettledAt)
		back(&job.Spec.ExpiresAt)
	}
	for _, job := range n.jobs {
		back(&job.ClosedAt)
		for _, a := range job.Assignments {
			back(&a.Deadline)
		}
	}
	n.reputation.rewind(back)
	for _, account := range n.vault.unbondingAt {
		back(account)
	}
	for _, account := range n.vault.releaseAt {
		back(account)
	}
	for _, c := range n.cases {
		back(&c.AppealEnd)
		for _, r := range c.rounds {
			if r == nil {
				continue
			}
			back(&r.SeedDeadline)
			back(&r.ClaimEnd)
			back(&r.CommitEnd)
			back(&r.RevealEnd)
		}
	}
}

func reverted(reason string) error { return fmt.Errorf(revertedFormat, reason) }

// emit appends a log of the event at the current head; indexed arguments become topics.
func (n *Node) emit(address common.Address, name string, values ...any) {
	event, isDeclared := n.contract[address].Events[name]
	if !isDeclared {
		return
	}
	topics := []common.Hash{event.ID}
	var data []any
	for i, input := range event.Inputs {
		if !input.Indexed {
			data = append(data, values[i])
			continue
		}
		word, err := abi.Arguments{{Type: input.Type}}.Pack(values[i])
		if err != nil {
			panic(err)
		}
		topics = append(topics, common.BytesToHash(word))
	}
	packed, err := event.Inputs.NonIndexed().Pack(data...)
	if err != nil {
		panic(err)
	}
	n.logs = append(n.logs, types.Log{Address: address, Topics: topics, Data: packed, BlockNumber: n.head, Index: uint(len(n.logs))})
}

// call is one decoded contract call.
type call struct {
	from  common.Address
	to    common.Address
	value *big.Int
	name  string
	args  []any
	input []byte
}

func (n *Node) decode(from, to common.Address, value *big.Int, input []byte) (call, error) {
	contract := n.contract[to]
	if contract == nil || len(input) < 4 {
		return call{}, errors.New(unknownCallError)
	}
	method, err := contract.MethodById(input)
	if err != nil {
		return call{}, err
	}
	args, err := method.Inputs.Unpack(input[4:])
	if err != nil {
		return call{}, err
	}
	if value == nil {
		value = new(big.Int)
	}
	return call{from: from, to: to, value: value, name: method.Name, args: args, input: input}, nil
}

func (n *Node) contractName(address common.Address) string {
	switch address {
	case MarketAddress:
		return "market"
	case StakeAddress:
		return "stake"
	case JuryAddress:
		return "jury"
	case EscrowAddress:
		return "escrow"
	}
	return "reputation"
}

// Reads counts the reads of a "contract.method", answered or not.
func (n *Node) Reads(method string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.reads[method]
}

// view answers a read.
func (n *Node) view(c call) ([]byte, error) {
	n.reads[n.contractName(c.to)+"."+c.name]++
	method := n.contract[c.to].Methods[c.name]
	values, err := n.read(c)
	if err != nil {
		return nil, err
	}
	return method.Outputs.Pack(values...)
}

// apply validates a transaction and, when isCommitted, makes its changes and records it.
func (n *Node) apply(c call, isCommitted bool) error {
	name := n.contractName(c.to) + "." + c.name
	if name == n.failing && (n.failingFrom == common.Address{} || n.failingFrom == c.from) {
		return reverted("NotReady()")
	}
	if blocks := n.lateBlocks[name]; isCommitted && blocks > 0 {
		delete(n.lateBlocks, name)
		for range blocks {
			n.advance()
		}
	}
	commit, err := n.prepare(c)
	if err != nil || !isCommitted {
		return err
	}
	if n.balance(c.from).Cmp(c.value) < 0 {
		return errors.New("insufficient funds for transfer")
	}
	n.balance(c.from).Sub(n.balance(c.from), c.value)
	n.openBlock()
	commit()
	n.sent = append(n.sent, Sent{Method: name, From: c.from, Value: c.value})
	return nil
}

func parseBlock(tag string, head uint64) (uint64, error) {
	if tag == "" || tag == latestBlockTag || tag == pendingBlockTag || tag == "safe" || tag == "finalized" {
		return head, nil
	}
	return strconv.ParseUint(strings.TrimPrefix(tag, "0x"), 16, 64)
}

type ethService struct{ n *Node }

type callArgs struct {
	From  *common.Address `json:"from"`
	To    *common.Address `json:"to"`
	Input hexutil.Bytes   `json:"input"`
	Data  hexutil.Bytes   `json:"data"`
	Value *hexutil.Big    `json:"value"`
}

func (a callArgs) decoded(n *Node) (call, error) {
	input := a.Input
	if len(input) == 0 {
		input = a.Data
	}
	var from common.Address
	if a.From != nil {
		from = *a.From
	}
	if a.To == nil {
		return call{}, errors.New(unknownCallError)
	}
	return n.decode(from, *a.To, (*big.Int)(a.Value), input)
}

func (s *ethService) ChainId() hexutil.Uint64 { return hexutil.Uint64(s.n.chainID) }

func (s *ethService) BlockNumber() hexutil.Uint64 { return hexutil.Uint64(s.n.Head()) }

func (s *ethService) GasPrice() *hexutil.Big {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	return (*hexutil.Big)(s.n.suggestedPrice())
}

func (s *ethService) MaxPriorityFeePerGas() *hexutil.Big {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	if tip := s.n.mempool.suggestedTip; tip != nil {
		return (*hexutil.Big)(new(big.Int).Set(tip))
	}
	return nil
}

func (s *ethService) GetCode(address common.Address, tag string) (hexutil.Bytes, error) {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	if code, isKnown := s.n.codes[address]; isKnown {
		return s.n.codeAt(code, tag)
	}
	return s.n.codeAt([]byte{1}, tag)
}

// GetTransactionCount answers the pending count, mempool included, for the pending tag, and the confirmed nonce for
// any other.
func (s *ethService) GetTransactionCount(account common.Address, tag string) hexutil.Uint64 {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	if tag != pendingBlockTag {
		return hexutil.Uint64(s.n.mempool.mined[account])
	}
	return hexutil.Uint64(s.n.nonces[account])
}

func (s *ethService) GetBalance(account common.Address, _ string) *hexutil.Big {
	return (*hexutil.Big)(s.n.Balance(account))
}

func (s *ethService) GetBlockByNumber(tag string, _ bool) (*types.Header, error) {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	number, err := parseBlock(tag, s.n.head)
	if err != nil || number > s.n.head {
		return nil, err
	}
	header := &types.Header{Number: new(big.Int).SetUint64(number), Difficulty: big.NewInt(1), Time: s.n.times[number], GasLimit: 30000000}
	if baseFee := s.n.mempool.baseFee; baseFee != nil {
		header.BaseFee = new(big.Int).Set(baseFee)
	}
	return header, nil
}

func (s *ethService) Call(args callArgs, _ any) (hexutil.Bytes, error) {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	c, err := args.decoded(s.n)
	if err != nil {
		return nil, err
	}
	return s.n.view(c)
}

func (s *ethService) EstimateGas(ctx context.Context, args callArgs, _ *string) (hexutil.Uint64, error) {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	c, err := args.decoded(s.n)
	if err != nil {
		return 0, err
	}
	if err := s.n.awaitEstimate(ctx, c); err != nil {
		return 0, err
	}
	return estimatedGas, s.n.apply(c, false)
}

func (s *ethService) SendRawTransaction(raw hexutil.Bytes) (common.Hash, error) {
	tx := new(types.Transaction)
	if err := tx.UnmarshalBinary(raw); err != nil {
		return common.Hash{}, err
	}
	return s.sendTransaction(tx)
}

func (s *ethService) sendTransaction(tx *types.Transaction) (common.Hash, error) {
	from, err := types.Sender(types.LatestSignerForChainID(new(big.Int).SetUint64(s.n.chainID)), tx)
	if err != nil || tx.To() == nil {
		return common.Hash{}, errors.New("invalid sender")
	}
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	c, err := s.n.decode(from, *tx.To(), tx.Value(), tx.Data())
	if err != nil {
		return common.Hash{}, err
	}
	return s.n.submit(tx, c)
}

func (s *ethService) GetTransactionReceipt(hash common.Hash) *types.Receipt {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	return s.n.receipts[hash]
}

func (s *ethService) GetTransactionByHash(hash common.Hash) *types.Transaction {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	return s.n.txs[hash]
}

type filterArgs struct {
	FromBlock string           `json:"fromBlock"`
	ToBlock   string           `json:"toBlock"`
	Address   []common.Address `json:"address"`
	Topics    [][]common.Hash  `json:"topics"`
}

func (s *ethService) GetLogs(filter filterArgs) ([]types.Log, error) {
	s.n.mu.Lock()
	defer s.n.mu.Unlock()
	s.n.controls.logQueries++
	from, err := parseBlock(filter.FromBlock, s.n.head)
	if err != nil {
		return nil, err
	}
	to, err := parseBlock(filter.ToBlock, s.n.head)
	if err != nil {
		return nil, err
	}
	logs := []types.Log{}
	for _, log := range s.n.logs {
		if log.BlockNumber < from || log.BlockNumber > to || len(filter.Address) > 0 && !containsAddress(filter.Address, log.Address) || !matchesTopics(filter.Topics, log.Topics) {
			continue
		}
		logs = append(logs, log)
	}
	return logs, nil
}

func containsAddress(addresses []common.Address, address common.Address) bool {
	for _, candidate := range addresses {
		if candidate == address {
			return true
		}
	}
	return false
}

func matchesTopics(filter [][]common.Hash, topics []common.Hash) bool {
	for i, alternatives := range filter {
		if len(alternatives) == 0 {
			continue
		}
		if i >= len(topics) {
			return false
		}
		isMatched := false
		for _, topic := range alternatives {
			isMatched = isMatched || topic == topics[i]
		}
		if !isMatched {
			return false
		}
	}
	return true
}
