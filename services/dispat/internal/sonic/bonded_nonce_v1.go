//go:build !tinygo

package sonic

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

const bondedV1NonceHistoryLimit = 16
const bondedV1NoncePassTimeout = 2 * time.Second

type bondedV1NonceInputs struct {
	// Reprice proposes a fee-only candidate or nil when the price is unchanged.
	// Nil uses FX-8 market checks when the adapter has an RPC client.
	reprice func(context.Context, *types.Transaction, *ecdsa.PrivateKey, *big.Int) (*types.Transaction, error)
	nonceAt func(context.Context, common.Address, common.Hash) (uint64, error)
}

type bondedV1NonceCandidate struct {
	Signed      []byte
	Reserved    bool
	AttemptHead common.Hash
}

type bondedV1NonceState struct {
	Original   common.Hash
	Spending   *bondedV1IntentSpending
	Candidates []bondedV1NonceCandidate
	Outcome    bondedV1NonceOutcome
}

type bondedV1NonceOutcome struct {
	Winner    common.Hash
	Receipt   *bondedV1ReceiptPosition
	UnknownAt *BondedV1Checkpoint
}

type bondedV1NoncePass struct {
	view       bondedV1View
	send       bondedV1Send
	intent     bondedV1SignedIntent
	path, file string
	state      bondedV1NonceState
	family     []*types.Transaction
}

// advanceBondedV1Nonce is an injection-only entry point. The ordinary V1
// writer reads this history under the same signer lock. Legacy sends do not
// call refuseBondedV1Pending and do not consult the V1 active guard.
// Lock acquisition and reconciliation each allow two seconds, for up to
// four seconds in total subject to the caller's earlier deadline.
func (a *BondedV1Adapter) advanceBondedV1Nonce(ctx context.Context, send bondedV1Send,
	inputs bondedV1NonceInputs) (bondedV1NonceOutcome, error) {
	if err := a.validJob(send.key.Job); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	key, err := a.client.signer()
	if err != nil {
		return bondedV1NonceOutcome{}, err
	}
	if crypto.PubkeyToAddress(key.PublicKey) != send.key.Miner || inputs.nonceAt == nil || send.check == nil {
		return bondedV1NonceOutcome{}, errBondedV1Transaction
	}
	wait, stopWaiting := context.WithTimeout(ctx, bondedV1NoncePassTimeout)
	path, unlock, err := a.lockSigner(wait, send.key.Miner)
	if err == nil {
		defer unlock()
		err = wait.Err()
		deadline, _ := wait.Deadline()
		if err == nil && !time.Now().Before(deadline) {
			err = context.DeadlineExceeded
		}
	}
	stopWaiting()
	if err != nil {
		return bondedV1NonceOutcome{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, bondedV1NoncePassTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	if err := a.bindSignerLocked(path); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	if err := refuseLegacyPendingV1(path); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	journal, err := readBondedV1IntentJournal(path, send.key)
	if err != nil {
		return bondedV1NonceOutcome{}, err
	}
	if !journal.hasActive || journal.hasReceipt || journal.active.Key != send.key {
		return bondedV1NonceOutcome{}, errBondedV1Transaction
	}
	view, err := a.admissionView(ctx, bondedV1Attempt{job: send.key.Job, miner: send.key.Miner})
	if err != nil {
		return bondedV1NonceOutcome{}, err
	}
	pass := bondedV1NoncePass{view: view, send: send, intent: journal.active, path: path,
		file: journal.receiptPath + ".nonce"}
	if err := pass.load(); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	return pass.advance(ctx, key, inputs)
}

func (p *bondedV1NoncePass) load() error {
	if err := p.readSignedFamily(); err != nil {
		return err
	}
	if p.state.Spending == nil {
		return nil
	}
	return p.validateHistorySpending()
}

// readHistory authenticates the signed family from one local read. The
// active transaction has already been checked while holding the signer lock.
func (p *bondedV1NoncePass) readHistory(original *types.Transaction) error {
	p.family = []*types.Transaction{original}
	state, present, err := readBondedV1Record[bondedV1NonceState](p.file)
	if err != nil {
		return err
	}
	p.state = state
	if !present {
		p.state.Original = original.Hash()
		return nil
	}
	if p.state.Original != original.Hash() || p.state.Spending == nil ||
		len(p.state.Candidates) > bondedV1NonceHistoryLimit ||
		(p.state.Outcome.Winner == (common.Hash{})) != (p.state.Outcome.Receipt == nil) ||
		(p.state.Outcome.Receipt != nil && p.state.Outcome.UnknownAt != nil) {
		return errBondedV1Transaction
	}
	for i, entry := range p.state.Candidates {
		if !entry.Reserved && (i != len(p.state.Candidates)-1 || entry.AttemptHead != (common.Hash{})) {
			return errBondedV1Transaction
		}
		candidateIntent := p.intent
		candidateIntent.Signed = entry.Signed
		match := p.send
		match.expectedTx = common.Hash{}
		next, err := match.signed(candidateIntent)
		if err != nil {
			return err
		}
		if !isBondedV1FeeBump(p.family[len(p.family)-1], next) {
			return errBondedV1Transaction
		}
		p.family = append(p.family, next)
	}
	return nil
}

// readOrdinaryIntent keeps an already accepted family member as an
// operation handle, but chooses only the latest candidate or the saved winner.
func (p *bondedV1NoncePass) readOrdinaryIntent(settled bool) (*types.Transaction, error) {
	if settled {
		return p.send.signed(p.intent)
	}
	if err := p.readSignedFamily(); err != nil {
		return nil, err
	}
	winner := p.state.Outcome.Winner
	if winner != (common.Hash{}) {
		for _, tx := range p.family {
			if tx.Hash() == winner {
				return tx, nil
			}
		}
		return nil, errBondedV1Transaction
	}
	return p.family[len(p.family)-1], nil
}

func (p *bondedV1NoncePass) readSignedFamily() error {
	match := p.send
	match.expectedTx = common.Hash{}
	original, err := match.signed(p.intent)
	if err != nil {
		return err
	}
	if err := p.readHistory(original); err != nil {
		return err
	}
	if p.send.expectedTx == (common.Hash{}) {
		return nil
	}
	for _, tx := range p.family {
		if tx.Hash() == p.send.expectedTx {
			return nil
		}
	}
	_, err = p.send.signed(p.intent)
	return err
}

func (p *bondedV1NoncePass) validateHistorySpending() error {
	original := p.family[0]
	record := &pendingRecord{path: p.path, current: journaledTransaction{tx: original}}
	for _, tx := range p.family[1:] {
		record.replaced = append(record.replaced, journaledTransaction{tx: tx})
	}
	client := p.view.adapter.client
	scope, err := client.bondedV1IntentScope(record, p.intent, original)
	if err != nil {
		return err
	}
	expected := intentNonceSpending(original, scope)
	if !reflect.DeepEqual(expected, p.state.Spending) {
		return errors.New(invalidSpendingScope)
	}
	if scope == nil {
		if err := noBondedV1Budget(client, record, original); err != nil {
			return err
		}
	} else if err := p.validateChargedHistory(original, scope); err != nil {
		return err
	}
	p.intent.Spending = expected
	return nil
}

func (p *bondedV1NoncePass) validateChargedHistory(original *types.Transaction, scope *spendingScope) error {
	if len(p.state.Candidates) == 0 {
		return nil
	}
	latest := len(p.state.Candidates)
	total, err := readSpendingBudget(budgetFilename(p.path, scope.Budget))
	if err != nil {
		return err
	}
	charged := p.family[latest]
	if !p.state.Candidates[latest-1].Reserved && total.LastTransaction == p.family[latest-1].Hash() {
		charged = p.family[latest-1]
	}
	// A legacy original debit may predate LastNonce, but can only
	// authorize the first candidate before it has been reserved.
	if latest == 1 && !p.state.Candidates[0].Reserved && charged == original && total.LastNonce == nil &&
		total.Gas.Cmp(gasCeiling(original)) >= 0 && total.Reward.Cmp(original.Value()) >= 0 &&
		total.Gas.Cmp(scope.GasWei) <= 0 {
		return nil
	}
	last := total.LastNonce
	if total.LastTransaction != charged.Hash() || last == nil || last.Nonce != original.Nonce() ||
		last.Anchor != original.Hash() || last.Gas.Cmp(gasCeiling(charged)) < 0 ||
		last.Reward.Cmp(charged.Value()) < 0 || total.Gas.Cmp(scope.GasWei) > 0 {
		return errors.New(invalidSpendingJournal)
	}
	return nil
}

func isBondedV1FeeBump(old, next *types.Transaction) bool {
	return next != nil && next.Protected() && next.ChainId().Cmp(old.ChainId()) == 0 &&
		next.Nonce() == old.Nonce() && next.Type() == old.Type() && next.Gas() == old.Gas() &&
		sameOperation(old, next) && reflect.DeepEqual(old.AccessList(), next.AccessList()) &&
		next.GasFeeCap().Cmp(bump(old.GasFeeCap())) >= 0 && next.GasTipCap().Cmp(bump(old.GasTipCap())) >= 0
}

func (p *bondedV1NoncePass) advance(ctx context.Context, key *ecdsa.PrivateKey,
	inputs bondedV1NonceInputs) (bondedV1NonceOutcome, error) {
	winner, shallow, err := p.confirmed(ctx)
	if err != nil {
		return bondedV1NonceOutcome{}, err
	}
	if shallow {
		return bondedV1NonceOutcome{}, errBondedV1ReceiptAhead
	}
	prior := p.state.Outcome
	if prior.Receipt != nil {
		if winner.Receipt == nil || prior.Winner != winner.Winner || *prior.Receipt != *winner.Receipt {
			return bondedV1NonceOutcome{}, fmt.Errorf("%w: saved V1 nonce winner changed", errBondedDeploymentCanonicalV1)
		}
		return prior, nil
	}
	if winner.Receipt != nil {
		return p.saveOutcome(ctx, winner)
	}
	original := p.family[0]
	if prior.UnknownAt != nil {
		header, err := p.view.adapter.checkpointHeader(ctx, *prior.UnknownAt)
		if err != nil {
			return bondedV1NonceOutcome{}, err
		}
		if header.Time != prior.UnknownAt.Timestamp || prior.UnknownAt.BlockNumber > p.view.at.BlockNumber {
			return bondedV1NonceOutcome{}, errBondedDeploymentCanonicalV1
		}
		nonce, err := inputs.nonceAt(ctx, p.send.key.Miner, prior.UnknownAt.BlockHash)
		if err != nil {
			return bondedV1NonceOutcome{}, bondedDeploymentReadErrorV1("V1 recorded signer nonce", err)
		}
		if nonce <= original.Nonce() {
			return bondedV1NonceOutcome{}, errBondedV1Transaction
		}
		return prior, nil
	}
	nonce, err := inputs.nonceAt(ctx, p.send.key.Miner, p.view.at.BlockHash)
	if err != nil {
		return bondedV1NonceOutcome{}, bondedDeploymentReadErrorV1("V1 confirmed signer nonce", err)
	}
	if nonce > original.Nonce() {
		return p.saveOutcome(ctx, bondedV1NonceOutcome{UnknownAt: &p.view.at})
	}
	if nonce != original.Nonce() {
		return bondedV1NonceOutcome{}, errBondedV1Unconfirmed
	}
	if err := p.send.check(ctx, p.view); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	if _, err := p.view.adapter.checkpointHeader(ctx, p.view.at); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	return bondedV1NonceOutcome{}, p.advanceCandidate(ctx, key, inputs.reprice)
}

func (p *bondedV1NoncePass) confirmed(ctx context.Context) (bondedV1NonceOutcome, bool, error) {
	var outcome bondedV1NonceOutcome
	var shallow bool
	for _, tx := range p.family {
		inclusion, err := p.view.inclusion(ctx, tx.Hash())
		switch {
		case errors.Is(err, errBondedV1ReceiptAhead):
			shallow = true
		case errors.Is(err, errBondedV1Unconfirmed):
		case err != nil:
			return bondedV1NonceOutcome{}, false, err
		default:
			r := inclusion.receipt
			if outcome.Receipt != nil || !inclusion.matches(p.send.key.Job.Marketplace, p.send.key.Miner, p.send.input) ||
				(r.Status != types.ReceiptStatusFailed && r.Status != types.ReceiptStatusSuccessful) {
				return bondedV1NonceOutcome{}, false, errBondedV1Transaction
			}
			outcome = bondedV1NonceOutcome{Winner: tx.Hash(),
				Receipt: &bondedV1ReceiptPosition{r.BlockHash, r.BlockNumber.Uint64(), r.TransactionIndex, r.Status}}
		}
	}
	return outcome, shallow, nil
}

func (p *bondedV1NoncePass) saveOutcome(ctx context.Context, outcome bondedV1NonceOutcome) (bondedV1NonceOutcome, error) {
	if _, err := p.view.adapter.checkpointHeader(ctx, p.view.at); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	if err := p.captureSpending(); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	return p.writeOutcome(outcome)
}

// writeOutcome is also used after ordinary reconciliation validates a
// receipt. The history already carries the original spending authority.
func (p *bondedV1NoncePass) writeOutcome(outcome bondedV1NonceOutcome) (bondedV1NonceOutcome, error) {
	p.state.Outcome = outcome
	if err := writeBondedV1Record(p.file, p.state); err != nil {
		return bondedV1NonceOutcome{}, err
	}
	return outcome, nil
}

func (p *bondedV1NoncePass) captureSpending() error {
	a := p.view.adapter
	original := p.family[0]
	record := &pendingRecord{path: p.path, current: journaledTransaction{tx: original}}
	scope, err := a.client.bondedV1IntentScope(record, p.intent, original)
	if err != nil {
		return err
	}
	if scope == nil {
		if err := noBondedV1Budget(a.client, record, original); err != nil {
			return err
		}
	}
	saved := intentNonceSpending(original, scope)
	p.state.Spending, p.intent.Spending = saved, saved
	return nil
}

func noBondedV1Budget(client *Client, record *pendingRecord, original *types.Transaction) error {
	observed, err := client.pendingSpendingScope(record, original)
	if err != nil {
		return err
	}
	if observed != nil {
		return errors.New(invalidSpendingScope)
	}
	return nil
}

func intentNonceSpending(original *types.Transaction, scope *spendingScope) *bondedV1IntentSpending {
	saved := &bondedV1IntentSpending{Nonce: original.Nonce(), Gas: gasCeiling(original), Value: original.Value()}
	if scope != nil {
		pinned := *scope
		pinned.Transaction = common.Hash{}
		saved.Scope, saved.GasCap, saved.Budgeted = &pinned, pinned.GasWei, true
	}
	return saved
}

func (p *bondedV1NoncePass) advanceCandidate(ctx context.Context, key *ecdsa.PrivateKey,
	reprice func(context.Context, *types.Transaction, *ecdsa.PrivateKey, *big.Int) (*types.Transaction, error)) error {
	a := p.view.adapter
	latest := p.family[len(p.family)-1]
	count := len(p.state.Candidates)
	if count != 0 && p.state.Candidates[count-1].AttemptHead == (common.Hash{}) {
		return p.reserveAndBroadcast(ctx, latest)
	}
	if count != 0 && p.state.Candidates[count-1].AttemptHead == p.view.at.BlockHash {
		return errBondedV1Unconfirmed
	}
	known, pending, err := a.backend.TransactionByHash(ctx, latest.Hash())
	if err != nil && !errors.Is(err, ethereum.NotFound) {
		return bondedDeploymentReadErrorV1("V1 pending nonce candidate", err)
	}
	if err == nil && (known == nil || known.Hash() != latest.Hash() || !pending) {
		return errBondedV1Unconfirmed
	}
	if reprice == nil && a.client.rpc != nil && a.client.isUnderPriced(ctx, latest) {
		reprice = a.client.reprice
	}
	if reprice != nil && count < bondedV1NonceHistoryLimit {
		if err := p.captureSpending(); err != nil {
			return err
		}
		if a.client.cfg.MaximumGasWei == nil || a.client.cfg.MaximumGasWei.Sign() <= 0 {
			return errors.New(gasCapError)
		}
		next, err := reprice(ctx, latest, key, a.client.spendingGasCap(p.state.Spending.Scope))
		if err != nil {
			return err
		}
		if next != nil {
			if !isBondedV1FeeBump(latest, next) {
				return errBondedV1Transaction
			}
			raw, err := next.MarshalBinary()
			if err != nil {
				return err
			}
			match := p.send
			match.expectedTx = common.Hash{}
			signed := p.intent
			signed.Signed = raw
			if _, err := match.signed(signed); err != nil {
				return err
			}
			p.state.Candidates = append(p.state.Candidates, bondedV1NonceCandidate{Signed: raw})
			// A crash after the debit can still recover both exact hashes.
			if err := writeBondedV1Record(p.file, p.state); err != nil {
				return err
			}
			return p.reserveAndBroadcast(ctx, next)
		}
	}
	if count != 0 && errors.Is(err, ethereum.NotFound) {
		return p.reserveAndBroadcast(ctx, latest)
	}
	return errBondedV1Unconfirmed
}

func (p *bondedV1NoncePass) reserveAndBroadcast(ctx context.Context, candidate *types.Transaction) error {
	a := p.view.adapter
	entry := &p.state.Candidates[len(p.state.Candidates)-1]
	if !entry.Reserved {
		// The requested hash has already been checked against the family.
		match := p.send
		match.expectedTx = common.Hash{}
		if err := a.client.reserveBondedV1Intent(p.path, match, p.intent, candidate); err != nil {
			return err
		}
		entry.Reserved = true
	}
	if _, err := a.checkpointHeader(ctx, p.view.at); err != nil {
		return err
	}
	entry.AttemptHead = p.view.at.BlockHash
	if err := writeBondedV1Record(p.file, p.state); err != nil {
		return err
	}
	return bondedV1BroadcastOutcome(candidate.Hash(), a.backend.SendTransaction(ctx, candidate))
}
