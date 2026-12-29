//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	discoveryBlocksPerPage      = 32
	discoveryReferenceSeparator = "/"
	discoveryEventCursor        = "events"
	discoveryJobCursor          = "jobs"
	discoveryAnchorParts        = 2
	discoveryCursorParts        = 5
	discoveryHeightPart         = 1
	discoveryAnchorHashPart     = 2
	discoveryBlockHashPart      = 3
	discoveryLogIndexPart       = 4
	discoveryIndexRadix         = 10
	discoveryJobTopic           = 1
	discoveryWordBytes          = 32
	discoveryPoolWords          = 4
	discoveryPoolTargetWord     = 1
	discoveryPoolBalanceWord    = 2
	discoveryPoolStateWord      = 3
	discoveryEscrowOpen         = 1
	discoveryMethodBytes        = 4
	discoveryPoolSignature      = "pools(bytes32)"
	discoveryCallMethod         = "eth_call"
	discoveryDestinationKey     = "to"
	discoveryInputKey           = "input"
	discoveryRevertedCode       = "evm-revert"
	discoveryRevertedMessage    = "Sonic operation reverted in its canonical block"
	discoveryScopeError         = "Sonic discovery reference does not identify this deployment"
	discoveryAnchorError        = "Sonic discovery anchor does not identify a canonical block"
	discoveryCursorError        = "Sonic discovery cursor does not match the page history and anchor"
	discoveryLimitError         = "Sonic discovery page limit is outside the supported range"
	discoveryHistoryError       = "Sonic discovery returned inconsistent block history"
	discoveryLogError           = "Sonic discovery returned an inconsistent marketplace log"
	discoveryJobError           = "Sonic discovery returned inconsistent job or escrow terms"
	discoveryOperationError     = "Sonic operation does not match a transaction in this deployment"
	discoveryReadError          = "Sonic canonical discovery read is unavailable"
	discoveryStateReadError     = "Sonic canonical block-hash state read is unavailable"
)

const (
	discoveryMissingStatus uint8 = iota
	discoveryOpenStatus
	discoveryAcceptedStatus
	discoveryCancelledStatus
	discoveryExpiredStatus
	discoveryChallengeableStatus
	discoveryDisputedStatus
	discoverySilencedStatus
)

type discoveryEventShape struct {
	phase  marketplace.JobPhase
	topics int
	words  int
}

var (
	discoveryOpenedTopic = crypto.Keccak256Hash([]byte("JobOpened(bytes32,address,bytes32)"))
	discoveryEventShapes = map[common.Hash]discoveryEventShape{
		discoveryOpenedTopic: {phase: marketplace.JobOpen, topics: 4},
		crypto.Keccak256Hash([]byte("JobAccepted(bytes32,bytes32)")):             {phase: marketplace.JobSettled, topics: 3},
		crypto.Keccak256Hash([]byte("JobCancelled(bytes32)")):                    {phase: marketplace.JobCancelled, topics: 2},
		crypto.Keccak256Hash([]byte("JobExpired(bytes32)")):                      {phase: marketplace.JobExpired, topics: 2},
		crypto.Keccak256Hash([]byte("JobDisputed(bytes32,address)")):             {phase: marketplace.JobDisputed, topics: 3},
		crypto.Keccak256Hash([]byte("JobChallengeable(bytes32,bytes32,uint64)")): {phase: marketplace.JobChallengeable, topics: 3, words: 1},
		crypto.Keccak256Hash([]byte("JobSilenced(bytes32,bytes32,uint64)")):      {phase: marketplace.JobSilenced, topics: 3, words: 1},
	}
)

type marketplaceDiscoveryRPCx interface {
	HeaderByNumber(context.Context, *big.Int) (*types.Header, error)
	HeaderByHash(context.Context, common.Hash) (*types.Header, error)
	FilterLogs(context.Context, ethereum.FilterQuery) ([]types.Log, error)
	TransactionReceipt(context.Context, common.Hash) (*types.Receipt, error)
	TransactionByHash(context.Context, common.Hash) (*types.Transaction, bool, error)
	TransactionInBlock(context.Context, common.Hash, uint) (*types.Transaction, error)
}

type marketplaceDiscovery struct {
	deployment           marketplace.DeploymentRef
	asset                marketplace.AssetRef
	market, escrow       common.Address
	firstBlock, lookback uint64
	chainID              *big.Int
	jobs                 *bindings.Marketplace
	rpc                  marketplaceDiscoveryRPCx
	call                 func(context.Context, any, string, ...any) error
	ancestry             marketplaceDiscoveryAncestry
}

var _ marketplace.Discoveryx = (*marketplaceDiscovery)(nil)

func newMarketplaceDiscovery(client *Client, deployment marketplace.DeploymentRef, asset marketplace.AssetRef) *marketplaceDiscovery {
	return &marketplaceDiscovery{deployment: deployment, asset: asset, market: client.market, escrow: client.escrow,
		firstBlock: client.cfg.FirstBlock, lookback: client.miningTiming().DiscoveryLookbackBlocks, chainID: client.chainID, jobs: client.jobs, rpc: client.rpc, call: client.rpc.Client().CallContext}
}

type marketplaceDiscoveryPage struct {
	anchor     *types.Header
	firstBlock uint64
	kind       string
	cursor     marketplace.CursorRef
	limit      int
}

// Only headers linked to this anchor enter the bounded cache. A cold cursor walks
// from the supplied anchor so an arbitrary cursor cannot choose a different fork.
type marketplaceDiscoveryAncestry struct {
	mu      sync.Mutex
	anchor  common.Hash
	headers map[uint64]*types.Header
}

func (ancestry *marketplaceDiscoveryAncestry) start(anchor *types.Header, height uint64) *types.Header {
	ancestry.mu.Lock()
	defer ancestry.mu.Unlock()
	if ancestry.anchor != anchor.Hash() {
		return anchor
	}
	if header := ancestry.headers[height]; header != nil {
		return header
	}
	if height < anchor.Number.Uint64() {
		if child := ancestry.headers[height+1]; child != nil {
			return child
		}
	}
	return anchor
}

func (ancestry *marketplaceDiscoveryAncestry) remember(anchor common.Hash, header *types.Header) {
	ancestry.mu.Lock()
	defer ancestry.mu.Unlock()
	if ancestry.anchor != anchor {
		ancestry.anchor = anchor
		ancestry.headers = make(map[uint64]*types.Header)
	}
	ancestry.headers[header.Number.Uint64()] = header
}

type marketplaceDiscoveryPosition struct {
	height uint64
	block  common.Hash
	// Zero means the block has not been read. Otherwise resume just after index-1.
	index uint64
}

func (discovery *marketplaceDiscovery) Jobs(ctx context.Context, request marketplace.PageRequest) (marketplace.JobPage, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	page, err := discovery.openPage(ctx, request, discoveryJobCursor)
	if err != nil {
		return marketplace.JobPage{}, err
	}
	logs, next, err := discovery.readPage(ctx, page)
	if err != nil {
		return marketplace.JobPage{}, err
	}
	jobs := make([]marketplace.Job, 0, len(logs))
	for _, log := range logs {
		job, err := discovery.readJob(ctx, log.Topics[discoveryJobTopic], page.anchor.Hash())
		if err != nil {
			return marketplace.JobPage{}, err
		}
		jobs = append(jobs, job)
	}
	if err := discovery.verifyCanonical(ctx, page.anchor); err != nil {
		return marketplace.JobPage{}, err
	}
	return marketplace.JobPage{Snapshot: discovery.snapshot(page), Next: next, Jobs: jobs}, nil
}

func (discovery *marketplaceDiscovery) Events(ctx context.Context, request marketplace.PageRequest) (marketplace.EventPage, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	page, err := discovery.openPage(ctx, request, discoveryEventCursor)
	if err != nil {
		return marketplace.EventPage{}, err
	}
	logs, next, err := discovery.readPage(ctx, page)
	if err != nil {
		return marketplace.EventPage{}, err
	}
	events := make([]marketplace.Event, 0, len(logs))
	for _, log := range logs {
		job := marketplace.JobRef{Deployment: discovery.deployment, Token: log.Topics[discoveryJobTopic].Hex()}
		operation := marketplace.OperationRef{Deployment: discovery.deployment, Token: log.TxHash.Hex()}
		events = append(events, marketplace.Event{Job: job, Phase: discoveryEventShapes[log.Topics[0]].phase, Operation: operation})
	}
	if err := discovery.verifyCanonical(ctx, page.anchor); err != nil {
		return marketplace.EventPage{}, err
	}
	return marketplace.EventPage{Snapshot: discovery.snapshot(page), Next: next, Events: events}, nil
}

func (discovery *marketplaceDiscovery) openPage(ctx context.Context, request marketplace.PageRequest, kind string) (marketplaceDiscoveryPage, error) {
	if request.Deployment != discovery.deployment || discovery.asset.Network != discovery.deployment.Network {
		return marketplaceDiscoveryPage{}, errors.New(discoveryScopeError)
	}
	if request.Limit <= 0 || request.Limit > maximumRecentJobs {
		return marketplaceDiscoveryPage{}, errors.New(discoveryLimitError)
	}
	if request.After != (marketplace.CursorRef{}) && request.Anchor == (marketplace.AnchorRef{}) {
		return marketplaceDiscoveryPage{}, errors.New(discoveryCursorError)
	}
	anchor, err := discovery.resolveAnchor(ctx, request.Anchor)
	if err != nil {
		return marketplaceDiscoveryPage{}, err
	}
	firstBlock := discovery.firstBlock
	height := anchor.Number.Uint64()
	lookback := discovery.lookback
	if lookback == 0 {
		lookback = legacyMiningTiming.DiscoveryLookbackBlocks
	}
	if height >= lookback {
		firstBlock = max(firstBlock, height-lookback+1)
	}
	return marketplaceDiscoveryPage{anchor: anchor, firstBlock: firstBlock, cursor: request.After, kind: kind, limit: request.Limit}, nil
}

func (discovery *marketplaceDiscovery) resolveAnchor(ctx context.Context, ref marketplace.AnchorRef) (*types.Header, error) {
	if ref == (marketplace.AnchorRef{}) {
		return discovery.canonicalHeader(ctx, nil)
	}
	if ref.Deployment != discovery.deployment {
		return nil, errors.New(discoveryScopeError)
	}
	parts := strings.Split(ref.Token, discoveryReferenceSeparator)
	if len(parts) != discoveryAnchorParts {
		return nil, errors.New(discoveryAnchorError)
	}
	height, ok := discoveryIndex(parts[0])
	hash, err := parseHash(parts[discoveryHeightPart])
	if !ok || err != nil || hash.Hex() != parts[discoveryHeightPart] {
		return nil, errors.New(discoveryAnchorError)
	}
	header, err := discovery.canonicalHeader(ctx, new(big.Int).SetUint64(height))
	if err != nil {
		return nil, err
	}
	if header.Hash() != hash {
		return nil, errors.New(discoveryAnchorError)
	}
	return header, nil
}

func (discovery *marketplaceDiscovery) canonicalHeader(ctx context.Context, height *big.Int) (*types.Header, error) {
	header, err := discovery.rpc.HeaderByNumber(ctx, height)
	if err != nil {
		return nil, fmt.Errorf(causeFormat, discoveryAnchorError, endpointCause(err))
	}
	if header == nil || header.Number == nil || !header.Number.IsUint64() || (height != nil && header.Number.Cmp(height) != 0) {
		return nil, errors.New(discoveryAnchorError)
	}
	return header, nil
}

func (discovery *marketplaceDiscovery) verifyCanonical(ctx context.Context, anchor *types.Header) error {
	header, err := discovery.canonicalHeader(ctx, anchor.Number)
	if err != nil {
		return err
	}
	if header.Hash() != anchor.Hash() {
		return errors.New(discoveryAnchorError)
	}
	return nil
}

func (discovery *marketplaceDiscovery) anchorRef(header *types.Header) marketplace.AnchorRef {
	token := header.Number.String() + discoveryReferenceSeparator + header.Hash().Hex()
	return marketplace.AnchorRef{Deployment: discovery.deployment, Token: token}
}

func (discovery *marketplaceDiscovery) snapshot(page marketplaceDiscoveryPage) marketplace.Snapshot {
	// Only scanning the whole prefix establishes completeness. A configured starting point is a search bound.
	return marketplace.Snapshot{Anchor: discovery.anchorRef(page.anchor), IsHistoryComplete: page.firstBlock == 0}
}

func discoveryIndex(token string) (uint64, bool) {
	value, err := strconv.ParseUint(token, discoveryIndexRadix, 64)
	return value, err == nil && strconv.FormatUint(value, discoveryIndexRadix) == token
}

func (discovery *marketplaceDiscovery) readPosition(page marketplaceDiscoveryPage) (marketplaceDiscoveryPosition, error) {
	anchorHash := page.anchor.Hash()
	if page.cursor == (marketplace.CursorRef{}) {
		return marketplaceDiscoveryPosition{height: page.anchor.Number.Uint64(), block: anchorHash}, nil
	}
	parts := strings.Split(page.cursor.Token, discoveryReferenceSeparator)
	if page.cursor.Deployment != discovery.deployment || len(parts) != discoveryCursorParts ||
		parts[0] != page.kind || parts[discoveryAnchorHashPart] != anchorHash.Hex() {
		return marketplaceDiscoveryPosition{}, errors.New(discoveryCursorError)
	}
	height, okHeight := discoveryIndex(parts[discoveryHeightPart])
	index, okIndex := discoveryIndex(parts[discoveryLogIndexPart])
	block, err := parseHash(parts[discoveryBlockHashPart])
	if !okHeight || height < page.firstBlock || height > page.anchor.Number.Uint64() || !okIndex ||
		err != nil || block.Hex() != parts[discoveryBlockHashPart] {
		return marketplaceDiscoveryPosition{}, errors.New(discoveryCursorError)
	}
	return marketplaceDiscoveryPosition{height: height, block: block, index: index}, nil
}

func (discovery *marketplaceDiscovery) cursorRef(page marketplaceDiscoveryPage, position marketplaceDiscoveryPosition) marketplace.CursorRef {
	token := strings.Join([]string{page.kind, strconv.FormatUint(position.height, discoveryIndexRadix), page.anchor.Hash().Hex(),
		position.block.Hex(), strconv.FormatUint(position.index, discoveryIndexRadix)}, discoveryReferenceSeparator)
	return marketplace.CursorRef{Deployment: discovery.deployment, Token: token}
}

func (discovery *marketplaceDiscovery) parent(ctx context.Context, child *types.Header) (*types.Header, error) {
	header, err := discovery.rpc.HeaderByHash(ctx, child.ParentHash)
	if err != nil {
		return nil, fmt.Errorf(causeFormat, discoveryHistoryError, endpointCause(err))
	}
	if header == nil || header.Number == nil || !header.Number.IsUint64() ||
		header.Number.Uint64() != child.Number.Uint64()-1 || header.Hash() != child.ParentHash {
		return nil, errors.New(discoveryHistoryError)
	}
	return header, nil
}

func (discovery *marketplaceDiscovery) readPage(ctx context.Context, page marketplaceDiscoveryPage) ([]types.Log, marketplace.CursorRef, error) {
	position, err := discovery.readPosition(page)
	if err != nil {
		return nil, marketplace.CursorRef{}, err
	}
	header := discovery.ancestry.start(page.anchor, position.height)
	anchorHash := page.anchor.Hash()
	for header.Number.Uint64() > position.height {
		header, err = discovery.parent(ctx, header)
		if err != nil {
			return nil, marketplace.CursorRef{}, err
		}
	}
	discovery.ancestry.remember(anchorHash, header)
	if header.Hash() != position.block {
		return nil, marketplace.CursorRef{}, errors.New(discoveryCursorError)
	}
	results := make([]types.Log, 0, page.limit)
	for scanned := 0; scanned < discoveryBlocksPerPage && position.height >= page.firstBlock; scanned++ {
		logs, err := discovery.readBlockLogs(ctx, header, page.kind)
		if err != nil {
			return nil, marketplace.CursorRef{}, err
		}
		if position.index > 0 && !slices.ContainsFunc(logs, func(log types.Log) bool { return uint64(log.Index) == position.index-1 }) {
			return nil, marketplace.CursorRef{}, errors.New(discoveryCursorError)
		}
		for _, log := range logs {
			if uint64(log.Index) < position.index {
				continue
			}
			if len(results) == page.limit {
				return results, discovery.cursorRef(page, position), nil
			}
			results = append(results, log)
			position.index = uint64(log.Index) + 1
		}
		if position.height == page.firstBlock {
			break
		}
		position = marketplaceDiscoveryPosition{height: position.height - 1, block: header.ParentHash}
		if scanned+1 == discoveryBlocksPerPage || len(results) == page.limit {
			return results, discovery.cursorRef(page, position), nil
		}
		header, err = discovery.parent(ctx, header)
		if err != nil {
			return nil, marketplace.CursorRef{}, err
		}
		discovery.ancestry.remember(anchorHash, header)
	}
	return results, marketplace.CursorRef{}, nil
}

func (discovery *marketplaceDiscovery) readBlockLogs(ctx context.Context, header *types.Header, kind string) ([]types.Log, error) {
	topics := []common.Hash{discoveryOpenedTopic}
	if kind == discoveryEventCursor {
		topics = make([]common.Hash, 0, len(discoveryEventShapes))
		for topic := range discoveryEventShapes {
			topics = append(topics, topic)
		}
		slices.SortFunc(topics, func(first, second common.Hash) int { return first.Cmp(second) })
	}
	block := header.Hash()
	logs, err := discovery.rpc.FilterLogs(ctx, ethereum.FilterQuery{BlockHash: &block, Addresses: []common.Address{discovery.market}, Topics: [][]common.Hash{topics}})
	if err != nil {
		return nil, fmt.Errorf(causeFormat, discoveryReadError, endpointCause(err))
	}
	slices.SortFunc(logs, func(first, second types.Log) int { return cmp.Compare(first.Index, second.Index) })
	for i, log := range logs {
		if !discovery.validLog(header, log, kind) || (i > 0 && logs[i-1].Index == log.Index) {
			return nil, errors.New(discoveryLogError)
		}
	}
	return logs, nil
}

func (discovery *marketplaceDiscovery) validLog(header *types.Header, log types.Log, kind string) bool {
	if log.Removed || log.Address != discovery.market || log.BlockHash != header.Hash() ||
		log.BlockNumber != header.Number.Uint64() || log.TxHash == (common.Hash{}) || uint64(log.Index) == math.MaxUint64 || len(log.Topics) <= discoveryJobTopic {
		return false
	}
	topic := log.Topics[0]
	shape, ok := discoveryEventShapes[topic]
	return ok && (kind != discoveryJobCursor || topic == discoveryOpenedTopic) &&
		len(log.Topics) == shape.topics && len(log.Data) == shape.words*discoveryWordBytes && log.Topics[discoveryJobTopic] != (common.Hash{})
}

func (discovery *marketplaceDiscovery) callAt(ctx context.Context, anchor common.Hash, recipient common.Address, input []byte) ([]byte, error) {
	var output hexutil.Bytes
	args := map[string]any{discoveryDestinationKey: recipient, discoveryInputKey: hexutil.Bytes(input)}
	if err := discovery.call(ctx, &output, discoveryCallMethod, args, rpc.BlockNumberOrHashWithHash(anchor, true)); err != nil {
		return nil, fmt.Errorf(causeFormat, discoveryStateReadError, endpointCause(err))
	}
	return output, nil
}

func (discovery *marketplaceDiscovery) readJob(ctx context.Context, id, anchor common.Hash) (marketplace.Job, error) {
	output, err := discovery.callAt(ctx, anchor, discovery.market, discovery.jobs.PackGetJob(id))
	if err != nil {
		return marketplace.Job{}, err
	}
	entry, err := discovery.jobs.UnpackGetJob(output)
	if err != nil {
		return marketplace.Job{}, fmt.Errorf(causeFormat, discoveryJobError, err)
	}
	spec := entry.Spec
	if entry.Status == discoveryMissingStatus || entry.Status > discoverySilencedStatus || entry.Client == (common.Address{}) ||
		spec.Reward == nil || spec.Timeout > uint64(math.MaxInt64/int64(time.Second)) || spec.ExpiresAt > math.MaxInt64 ||
		spec.ChallengeWindow > math.MaxInt || spec.DisclosureWindow > math.MaxInt || uint64(spec.Partition) > uint64(math.MaxInt) {
		return marketplace.Job{}, errors.New(discoveryJobError)
	}
	reward, err := marketplace.NewAmount(discovery.asset, spec.Reward.String())
	if err != nil {
		return marketplace.Job{}, err
	}
	var funded marketplace.Amount
	var isFullyFunded bool
	if entry.Status == discoveryOpenStatus {
		balance, err := discovery.readPoolBalance(ctx, discoveryPoolRead{id: id, anchor: anchor, group: entry.GroupId, reward: spec.Reward})
		if err != nil {
			return marketplace.Job{}, err
		}
		funded, err = marketplace.NewAmount(discovery.asset, balance.String())
		if err != nil {
			return marketplace.Job{}, err
		}
		isFullyFunded = balance.Cmp(spec.Reward) == 0
	}
	mode := marketplace.Pinned
	if spec.Bonded {
		mode = marketplace.Bonded
	}
	return marketplace.Job{Ref: marketplace.JobRef{Deployment: discovery.deployment, Token: id.Hex()},
		Sponsor: marketplace.AccountRef{Deployment: discovery.deployment, Token: entry.Client.Hex()},
		Spec: marketplace.JobSpec{Mode: mode, Recipe: marketplace.Digest(spec.Recipe), Reward: reward,
			ExpiresAt: time.Unix(int64(spec.ExpiresAt), 0).UTC(), ExecutionTimeout: time.Duration(spec.Timeout) * time.Second,
			Matches: int(spec.Matches), MaximumWorkers: int(spec.MaximumMiners),
			Work: marketplace.WorkCommitment{Run: spec.Run, Task: spec.Task, Policy: spec.Policy, Partition: int(spec.Partition), Attempt: int(spec.Attempt)},
			Policy: marketplace.JobPolicy{MinimumReputation: int(spec.MinimumReputation), StakeMultiple: int(spec.StakeMultiple),
				ChallengeSeconds: int(spec.ChallengeWindow), DisclosureSeconds: int(spec.DisclosureWindow)}},
		Phase: discoveryJobPhase(entry.Status, isFullyFunded), AmountFunded: funded, FullyFunded: isFullyFunded}, nil
}

func discoveryJobPhase(status uint8, isFunded bool) marketplace.JobPhase {
	switch status {
	case discoveryAcceptedStatus:
		return marketplace.JobSettled
	case discoveryCancelledStatus:
		return marketplace.JobCancelled
	case discoveryExpiredStatus:
		return marketplace.JobExpired
	case discoveryDisputedStatus:
		return marketplace.JobDisputed
	case discoveryChallengeableStatus:
		return marketplace.JobChallengeable
	case discoverySilencedStatus:
		return marketplace.JobSilenced
	case discoveryOpenStatus:
		if !isFunded {
			return marketplace.JobFunding
		}
	}
	return marketplace.JobOpen
}

type discoveryPoolRead struct {
	id, anchor, group common.Hash
	reward            *big.Int
}

func (discovery *marketplaceDiscovery) readPoolBalance(ctx context.Context, read discoveryPoolRead) (*big.Int, error) {
	selector := crypto.Keccak256Hash([]byte(discoveryPoolSignature))
	input := append(selector[:discoveryMethodBytes:discoveryMethodBytes], read.id[:]...)
	output, err := discovery.callAt(ctx, read.anchor, discovery.escrow, input)
	if err != nil {
		return nil, err
	}
	if len(output) != discoveryPoolWords*discoveryWordBytes {
		return nil, errors.New(discoveryJobError)
	}
	target := new(big.Int).SetBytes(output[discoveryPoolTargetWord*discoveryWordBytes : discoveryPoolBalanceWord*discoveryWordBytes])
	balance := new(big.Int).SetBytes(output[discoveryPoolBalanceWord*discoveryWordBytes : discoveryPoolStateWord*discoveryWordBytes])
	state := new(big.Int).SetBytes(output[discoveryPoolStateWord*discoveryWordBytes:])
	if common.BytesToHash(output[:discoveryWordBytes]) != read.group || target.Cmp(read.reward) != 0 ||
		balance.Cmp(target) > 0 || !state.IsUint64() || state.Uint64() != discoveryEscrowOpen {
		return nil, errors.New(discoveryJobError)
	}
	return balance, nil
}

func (discovery *marketplaceDiscovery) Operation(ctx context.Context, ref marketplace.OperationRef) (marketplace.Evidence, error) {
	if ref.Deployment != discovery.deployment {
		return marketplace.Evidence{}, errors.New(discoveryScopeError)
	}
	hash, err := parseHash(ref.Token)
	if err != nil || hash.Hex() != ref.Token {
		return marketplace.Evidence{}, errors.New(discoveryOperationError)
	}
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	receipt, err := discovery.rpc.TransactionReceipt(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		tx, isPending, err := discovery.rpc.TransactionByHash(ctx, hash)
		if err != nil {
			return marketplace.Evidence{}, fmt.Errorf(causeFormat, discoveryOperationError, endpointCause(err))
		}
		if !isPending || !discovery.isOperation(tx, hash) {
			return marketplace.Evidence{}, errors.New(discoveryOperationError)
		}
		return marketplace.Evidence{Operation: ref, Stage: marketplace.OperationSubmitted}, nil
	}
	if err != nil {
		return marketplace.Evidence{}, fmt.Errorf(causeFormat, discoveryReadError, endpointCause(err))
	}
	if !isMinedReceipt(hash, receipt) || !receipt.BlockNumber.IsUint64() || len(receipt.PostState) != 0 ||
		(receipt.Status != types.ReceiptStatusFailed && receipt.Status != types.ReceiptStatusSuccessful) {
		return marketplace.Evidence{}, errors.New(discoveryOperationError)
	}
	header, err := discovery.canonicalHeader(ctx, receipt.BlockNumber)
	if err != nil {
		return marketplace.Evidence{}, err
	}
	if header.Hash() != receipt.BlockHash {
		return marketplace.Evidence{}, errors.New(discoveryAnchorError)
	}
	tx, err := discovery.rpc.TransactionInBlock(ctx, receipt.BlockHash, receipt.TransactionIndex)
	if err != nil {
		return marketplace.Evidence{}, fmt.Errorf(causeFormat, discoveryOperationError, endpointCause(err))
	}
	if !discovery.isOperation(tx, hash) {
		return marketplace.Evidence{}, errors.New(discoveryOperationError)
	}
	if err := discovery.verifyCanonical(ctx, header); err != nil {
		return marketplace.Evidence{}, err
	}
	result := marketplace.Evidence{Operation: ref, Stage: marketplace.OperationIncluded, Anchor: discovery.anchorRef(header)}
	if receipt.Status == types.ReceiptStatusFailed {
		result.Stage = marketplace.OperationRefused
		result.Refusal = marketplace.Refusal{Code: discoveryRevertedCode, Message: discoveryRevertedMessage}
	}
	// The legacy address book does not establish a finality policy for this evidence.
	return result, nil
}

func (discovery *marketplaceDiscovery) isOperation(tx *types.Transaction, hash common.Hash) bool {
	if tx == nil || tx.Hash() != hash || tx.To() == nil || !tx.Protected() || tx.ChainId().Cmp(discovery.chainID) != 0 {
		return false
	}
	destination := *tx.To()
	return destination == discovery.market || destination == discovery.escrow
}
