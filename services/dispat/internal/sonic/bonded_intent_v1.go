//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"reflect"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	bondedV1ClaimOperation      = "claim"
	bondedV1ActivateOperation   = "activate"
	bondedV1NonceGuardSuffix    = ".v1-active"
	bondedV1SignerBindingSuffix = ".v1-binding"
	bondedV1ReceiptSuffix       = ".v1-receipt-"
)

type bondedV1IntentKey struct {
	Job        BondedV1JobRef
	Miner      common.Address
	Generation uint64
	Operation  string
}

type bondedV1Send struct {
	key         bondedV1IntentKey
	input       []byte
	sourceClaim common.Hash
	expectedTx  common.Hash
	check       func(context.Context, bondedV1View) error
}

type bondedV1SignedIntent struct {
	Key         bondedV1IntentKey
	SourceClaim common.Hash
	Signed      []byte
	Spending    *bondedV1IntentSpending `json:",omitempty"`
	Receipt     *bondedV1ReceiptPosition
}

// Keep the authorization in the V1 intent so legacy companion cleanup
// cannot discard it.
type bondedV1IntentSpending struct {
	Nonce      uint64
	Gas, Value *big.Int
	GasCap     *big.Int
	Budgeted   bool
	Scope      *spendingScope `json:",omitempty"`
}

type bondedV1ReceiptPosition struct {
	BlockHash   common.Hash
	BlockNumber uint64
	TxIndex     uint
	Status      uint64
}

// Claim reserves the designated generation or reads its exact durable send.
func (a *BondedV1Adapter) Claim(ctx context.Context, request BondedV1ClaimRequest) (BondedV1Claim, error) {
	if request.Generation == 0 || request.Proposal == (common.Hash{}) {
		return BondedV1Claim{}, errBondedV1Claim
	}
	intent := bondedV1Send{
		key:   bondedV1IntentKey{request.Job, request.Miner, request.Generation, bondedV1ClaimOperation},
		input: a.market.PackClaimBonded(request.Job.JobID, request.Proposal, request.IsReplacement), expectedTx: request.TxHash,
		check: func(ctx context.Context, view bondedV1View) error {
			admission, err := view.admission(ctx, request.attempt())
			if err != nil {
				return err
			}
			if admission.Generation == math.MaxUint64 || request.Generation != admission.Generation+1 || !admission.allowsClass(request.IsReplacement) ||
				(admission.Phase != PhaseMissing && !(admission.Phase == PhaseReserved && admission.Deadline <= view.at.Timestamp)) {
				return fmt.Errorf("%w: a new reservation is not available for this generation and class", errBondedV1Claim)
			}
			return nil
		},
	}
	view, hash, err := a.sendIntent(ctx, intent)
	request.TxHash = hash
	if err != nil {
		return BondedV1Claim{Request: request}, err
	}
	claim, err := view.claim(ctx, request)
	if err != nil {
		return BondedV1Claim{Request: request}, err
	}
	return claim, nil
}

// Activate sends the exact authorized V1 call or reconciles its saved intent.
func (a *BondedV1Adapter) Activate(ctx context.Context, request BondedV1ReadinessRequest) (BondedV1Activation, error) {
	r := request.Claim
	if r.Generation == 0 || r.TxHash == (common.Hash{}) || len(request.Signature) != crypto.SignatureLength {
		return BondedV1Activation{}, errBondedV1Readiness
	}
	intent := bondedV1Send{
		key: bondedV1IntentKey{r.Job, r.Miner, r.Generation, bondedV1ActivateOperation}, sourceClaim: r.TxHash, expectedTx: request.ActivationTxHash,
		input: a.market.PackActivateBonded(r.Job.JobID, request.contractTuple(), request.Signature),
		check: func(ctx context.Context, view bondedV1View) error { return view.verifyReadiness(ctx, request) },
	}
	view, hash, err := a.sendIntent(ctx, intent)
	if err != nil {
		return BondedV1Activation{TxHash: hash}, err
	}
	activation, err := view.activation(ctx, request, hash)
	if err != nil {
		return BondedV1Activation{TxHash: hash}, err
	}
	return activation, nil
}

func (a *BondedV1Adapter) prepareTransaction(ctx context.Context, key *ecdsa.PrivateKey, input []byte) (*types.Transaction, error) {
	opts := bind.NewKeyedTransactor(key, a.client.chainID)
	opts.Context, opts.NoSend = ctx, true
	tx, err := a.market.Instance(a.client.rpc, a.identity.Marketplace).RawTransact(opts, input)
	if err != nil {
		return nil, fmt.Errorf(rejectedEstimateFormat, ErrRejectedEstimate, endpointCause(err))
	}
	return tx, nil
}

func (a *BondedV1Adapter) lockSigner(ctx context.Context, sender common.Address) (string, func(), error) {
	// The legacy marketplace journal and the nonce guard have distinct locks.
	// Check the legacy view first and release its lock before taking the nonce lock.
	if err := a.client.readSignerJournal(ctx, func(j signerJournal) error {
		if j.sender != sender {
			return fmt.Errorf("%w: configured signer changed", errBondedV1Transaction)
		}
		return nil
	}); err != nil {
		return "", nil, err
	}
	path, err := a.client.journalPath(sender.Hex() + ".pending")
	if err != nil {
		return "", nil, err
	}
	file, err := fsx.OpenLockFile(path+".lock", recordFileMode)
	if err != nil {
		return "", nil, err
	}
	if err := lockJournal(ctx, file); err != nil {
		file.Close()
		return "", nil, err
	}
	return path, func() { file.Close() }, nil
}

func (a *BondedV1Adapter) bindSigner(ctx context.Context, key *ecdsa.PrivateKey) error {
	path, unlock, err := a.lockSigner(ctx, crypto.PubkeyToAddress(key.PublicKey))
	if err != nil {
		return err
	}
	defer unlock()
	return a.bindSignerLocked(path)
}

func (a *BondedV1Adapter) bindSignerLocked(path string) error {
	file := path + bondedV1SignerBindingSuffix
	binding, present, err := readBondedV1Record[BondedV1JobRef](file)
	if err != nil {
		return err
	}
	if !present {
		return writeBondedV1Record(file, a.identity)
	}
	if binding != a.identity {
		return fmt.Errorf("%w: signer is bound to another V1 deployment", errBondedV1Selection)
	}
	return nil
}

func (a *BondedV1Adapter) sendIntent(ctx context.Context, send bondedV1Send) (bondedV1View, common.Hash, error) {
	ctx, cancel := context.WithTimeout(ctx, transactionTimeout)
	defer cancel()
	if err := a.validJob(send.key.Job); err != nil {
		return bondedV1View{}, common.Hash{}, err
	}
	key, err := a.client.signer()
	if err != nil {
		return bondedV1View{}, common.Hash{}, err
	}
	if crypto.PubkeyToAddress(key.PublicKey) != send.key.Miner {
		return bondedV1View{}, common.Hash{}, fmt.Errorf("%w: signer is not the designated miner", errBondedV1Transaction)
	}
	path, unlock, err := a.lockSigner(ctx, send.key.Miner)
	if err != nil {
		return bondedV1View{}, common.Hash{}, err
	}
	defer unlock()
	if err := a.bindSignerLocked(path); err != nil {
		return bondedV1View{}, common.Hash{}, err
	}
	journal, err := readBondedV1IntentJournal(path, send.key)
	if err != nil {
		return bondedV1View{}, common.Hash{}, err
	}
	intent, present, err := journal.intent(send.key)
	if err != nil {
		return bondedV1View{}, common.Hash{}, err
	}
	var tx *types.Transaction
	var hash common.Hash
	var nonce bondedV1NoncePass
	if present {
		nonce = bondedV1NoncePass{send: send, intent: intent, path: path, file: journal.receiptPath + ".nonce"}
		tx, err = nonce.readOrdinaryIntent(journal.hasReceipt)
		if err != nil {
			return bondedV1View{}, common.Hash{}, err
		}
		hash = tx.Hash()
	} else if send.expectedTx != (common.Hash{}) {
		return bondedV1View{}, send.expectedTx, fmt.Errorf("%w: no local intent for the supplied transaction", errBondedV1Transaction)
	}
	view, err := a.admissionView(ctx, bondedV1Attempt{job: send.key.Job, miner: send.key.Miner})
	if err != nil {
		return bondedV1View{}, hash, err
	}
	if !present {
		tx, intent, err = view.prepareIntent(ctx, journal, bondedV1Prepare{send, key, path})
		if err != nil {
			return view, common.Hash{}, err
		}
		journal.hasActive, journal.active = true, intent
	}
	replay := bondedV1Replay{send: send, journal: journal, intent: intent, tx: tx, path: path, fresh: !present}
	if len(nonce.state.Candidates) != 0 || nonce.state.Outcome != (bondedV1NonceOutcome{}) {
		nonce.view = view
		replay.nonce = &nonce
	}
	err = view.reconcileIntent(ctx, replay)
	return view, tx.Hash(), err
}

type bondedV1Prepare struct {
	send bondedV1Send
	key  *ecdsa.PrivateKey
	path string
}

func (view bondedV1View) prepareIntent(ctx context.Context, journal bondedV1IntentJournal, preparation bondedV1Prepare) (*types.Transaction, bondedV1SignedIntent, error) {
	a := view.adapter
	if err := refuseLegacyPendingV1(preparation.path); err != nil {
		return nil, bondedV1SignedIntent{}, err
	}
	if a.client.cfg.MaximumGasWei == nil || a.client.cfg.MaximumGasWei.Sign() <= 0 {
		return nil, bondedV1SignedIntent{}, errors.New(gasCapError)
	}
	if err := preparation.send.check(ctx, view); err != nil {
		return nil, bondedV1SignedIntent{}, err
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return nil, bondedV1SignedIntent{}, err
	}
	tx, err := a.prepare(ctx, preparation.key, preparation.send.input)
	if err != nil {
		return nil, bondedV1SignedIntent{}, err
	}
	if bondedV1GasCeiling(tx).Cmp(a.client.cfg.MaximumGasWei) > 0 {
		return nil, bondedV1SignedIntent{}, errors.New(gasCapError)
	}
	raw, err := tx.MarshalBinary()
	if err != nil {
		return nil, bondedV1SignedIntent{}, err
	}
	budget := WithBudget(ctx, preparation.send.key.Job.JobID.Hex(), nil)
	scope, err := a.client.signingScope(budget)
	if err != nil {
		return nil, bondedV1SignedIntent{}, err
	}
	charge := transactionCharge(tx)
	intent := bondedV1SignedIntent{Key: preparation.send.key, SourceClaim: preparation.send.sourceClaim, Signed: raw,
		Spending: &bondedV1IntentSpending{Nonce: tx.Nonce(), Gas: charge.Gas, Value: charge.Reward, GasCap: scope.GasWei, Budgeted: true, Scope: scope}}
	if _, err := preparation.send.signed(intent); err != nil {
		return nil, bondedV1SignedIntent{}, err
	}
	if err := writeBondedV1Record(journal.activePath, intent); err != nil {
		return nil, bondedV1SignedIntent{}, err
	}
	return tx, intent, nil
}

type bondedV1Replay struct {
	send    bondedV1Send
	journal bondedV1IntentJournal
	intent  bondedV1SignedIntent
	tx      *types.Transaction
	path    string
	fresh   bool
	nonce   *bondedV1NoncePass
}

func (view bondedV1View) reconcileIntent(ctx context.Context, replay bondedV1Replay) error {
	a, tx, nonce := view.adapter, replay.tx, replay.nonce
	if nonce != nil && nonce.state.Outcome.UnknownAt != nil {
		return errBondedV1Unconfirmed
	}
	inclusion, err := view.inclusion(ctx, tx.Hash())
	if err == nil {
		if nonce == nil {
			return view.settleIntent(ctx, replay, inclusion)
		}
		// The nonce history owns settlement while its active guard is held.
		position, err := view.intentReceipt(ctx, replay.send, inclusion)
		if err != nil {
			return err
		}
		if saved := nonce.state.Outcome.Receipt; saved != nil {
			if position != *saved {
				return errBondedDeploymentCanonicalV1
			}
		} else if _, err := nonce.writeOutcome(bondedV1NonceOutcome{Winner: tx.Hash(), Receipt: &position}); err != nil {
			return err
		}
		return bondedV1IntentResult(inclusion.receipt)
	}
	if err != errBondedV1Unconfirmed || replay.intent.Receipt != nil {
		return err
	}
	if nonce != nil {
		if nonce.state.Outcome.Receipt != nil {
			return errBondedV1Unconfirmed
		}
		latest := nonce.state.Candidates[len(nonce.state.Candidates)-1]
		if latest.AttemptHead == view.at.BlockHash {
			return errBondedV1Unconfirmed
		}
	}
	known, _, err := a.backend.TransactionByHash(ctx, tx.Hash())
	if err == nil && known != nil && known.Hash() == tx.Hash() {
		return errBondedV1Unconfirmed
	}
	if !errors.Is(err, ethereum.NotFound) {
		return fmt.Errorf("%w: unable to reconcile pending transaction", errBondedDeploymentCanonicalV1)
	}
	if !replay.fresh {
		if err := replay.send.check(ctx, view); err != nil {
			return err
		}
	}
	if nonce != nil {
		if err := nonce.validateHistorySpending(); err != nil {
			return err
		}
		return nonce.reserveAndBroadcast(ctx, tx)
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return err
	}
	if err := a.client.reserveBondedV1Intent(replay.path, replay.send, replay.intent, tx); err != nil {
		if replay.fresh && canDiscardFreshBondedV1Intent(replay, err) {
			return errors.Join(err, removeJournal(replay.journal.activePath))
		}
		return err
	}
	if err := syncJournal(replay.path); err != nil {
		return err
	}
	if err := a.backend.SendTransaction(ctx, tx); err != nil {
		return fmt.Errorf("%w: broadcast outcome for %s is unknown", errBondedV1Unconfirmed, tx.Hash())
	}
	return errBondedV1Unconfirmed
}

// A reserve may report failure after its atomic rename. Keep the signed
// intent when the directory sync failed or the exact debit may be visible.
func canDiscardFreshBondedV1Intent(replay bondedV1Replay, reserveErr error) bool {
	var fileErr *os.PathError
	if errors.As(reserveErr, &fileErr) && fileErr.Path == filepath.Dir(replay.path) {
		return false
	}
	budget := crypto.Keccak256Hash([]byte(replay.intent.Key.Job.JobID.Hex()))
	total, err := readSpendingBudget(budgetFilename(replay.path, budget))
	if err == nil {
		return total.LastTransaction != replay.tx.Hash()
	}
	// The budget writer cannot leave its own invalid JSON: it atomically
	// renames a complete encoded expenditure after checking the old file.
	return errors.Is(err, os.ErrNotExist) || err.Error() == invalidSpendingJournal
}

// reserveBondedV1Intent charges an authenticated operation using the saved
// authority. Promoting or broadcasting a replacement is a separate step.
func (c *Client) reserveBondedV1Intent(path string, send bondedV1Send, intent bondedV1SignedIntent,
	candidate *types.Transaction) error {
	original, err := send.signed(intent)
	if err != nil {
		return err
	}
	record := &pendingRecord{path: path, current: journaledTransaction{path: path + bondedV1NonceGuardSuffix, tx: original}}
	changed := candidate.Hash() != original.Hash()
	if changed {
		feeChange := candidate.GasFeeCap().Cmp(original.GasFeeCap())
		tipChange := candidate.GasTipCap().Cmp(original.GasTipCap())
		sender, err := types.Sender(types.LatestSignerForChainID(original.ChainId()), candidate)
		if err != nil || sender != send.key.Miner || !candidate.Protected() || candidate.ChainId().Cmp(original.ChainId()) != 0 ||
			candidate.Nonce() != record.nonce() || !sameOperation(original, candidate) ||
			candidate.Type() != original.Type() || candidate.Gas() != original.Gas() ||
			feeChange < 0 || tipChange < 0 || (feeChange == 0 && tipChange == 0) ||
			!reflect.DeepEqual(candidate.AccessList(), original.AccessList()) {
			return fmt.Errorf("%w: replacement does not match the saved V1 intent", errBondedV1Transaction)
		}
	}
	scope, err := c.bondedV1IntentScope(record, intent, original)
	if changed && err != nil && err.Error() == ambiguousSpendingJournal {
		scope, err = c.recoverV1ChargedCandidateScope(record, intent, candidate)
	}
	if err != nil {
		return err
	}
	charge := transactionCharge(candidate)
	if c.cfg.MaximumGasWei == nil || c.cfg.MaximumGasWei.Sign() <= 0 ||
		charge.Gas.Cmp(c.spendingGasCap(scope)) > 0 {
		return errors.New(gasCapError)
	}
	if changed {
		charge.LastNonce.Anchor = original.Hash()
		if scope != nil {
			// A fee change requires that its original scoped debit exists.
			pinned := *scope
			pinned.Transaction = original.Hash()
			scope = &pinned
		}
	}
	if err := c.reserveSpending(path, charge, record, scope); err != nil {
		return err
	}
	if changed && scope == nil {
		c.cfg.Log.Warn().Str("transaction", original.Hash().Hex()).Msg(unbudgetedReplacementMessage)
	}
	return nil
}

// A budget-first interruption can leave LastTransaction naming a signed
// fee candidate that the old intent record does not contain. Recover only the
// exact authenticated candidate supplied by this call, anchored to the saved
// original, and use the standard lookup to reject duplicate ownership.
func (c *Client) recoverV1ChargedCandidateScope(record *pendingRecord, intent bondedV1SignedIntent,
	candidate *types.Transaction) (*spendingScope, error) {
	saved := intent.Spending
	if saved == nil || !saved.Budgeted || saved.Scope != nil {
		return nil, errors.New(ambiguousSpendingJournal)
	}
	budget := crypto.Keccak256Hash([]byte(intent.Key.Job.JobID.Hex()))
	total, err := readSpendingBudget(budgetFilename(record.path, budget))
	if err != nil {
		return nil, err
	}
	last := total.LastNonce
	if total.LastTransaction != candidate.Hash() || last == nil || last.Nonce != record.nonce() ||
		last.Anchor != record.current.tx.Hash() || last.Gas.Cmp(gasCeiling(candidate)) < 0 ||
		last.Reward.Cmp(candidate.Value()) < 0 {
		return nil, errors.New(ambiguousSpendingJournal)
	}
	known := *record
	known.replaced = []journaledTransaction{{tx: candidate}}
	scope, err := c.pendingSpendingScope(&known, record.current.tx)
	if err != nil {
		return nil, err
	}
	if scope == nil || scope.Budget != budget {
		return nil, errors.New(ambiguousSpendingJournal)
	}
	scope.GasWei, scope.RewardWei = saved.GasCap, nil
	return scope, nil
}

func (c *Client) bondedV1IntentScope(record *pendingRecord, intent bondedV1SignedIntent,
	original *types.Transaction) (*spendingScope, error) {
	saved := intent.Spending
	if saved != nil {
		if saved.Nonce != original.Nonce() || saved.Gas == nil || saved.Gas.Cmp(gasCeiling(original)) != 0 ||
			saved.Value == nil || saved.Value.Cmp(original.Value()) != 0 || (!saved.Budgeted && saved.Scope != nil) ||
			(saved.Budgeted && (saved.GasCap == nil || saved.GasCap.Cmp(saved.Gas) < 0)) {
			return nil, errors.New(invalidSpendingScope)
		}
		if !saved.Budgeted {
			return nil, nil
		}
	}
	budget := crypto.Keccak256Hash([]byte(intent.Key.Job.JobID.Hex()))
	if saved != nil && saved.Scope != nil {
		scope := saved.Scope
		if scope.Budget != budget || scope.GasWei == nil || scope.GasWei.Cmp(saved.GasCap) != 0 || scope.RewardWei != nil ||
			scope.Transaction != (common.Hash{}) {
			return nil, errors.New(invalidSpendingScope)
		}
		return scope, nil
	}
	// Old or partially repaired records may lack the inline authorization.
	// Recover only the original job's authenticated charge. V1 sends no value.
	scope, err := c.pendingSpendingScope(record, original)
	if err != nil {
		return nil, err
	}
	if scope == nil {
		if saved != nil && saved.Budgeted {
			return nil, errors.New(invalidSpendingScope)
		}
		return nil, nil
	}
	if scope.Budget != budget {
		return nil, errors.New(invalidSpendingScope)
	}
	if saved != nil {
		scope.GasWei = saved.GasCap
	}
	scope.RewardWei = nil
	return scope, nil
}

func (view bondedV1View) settleIntent(ctx context.Context, replay bondedV1Replay, inclusion bondedV1Inclusion) error {
	position, err := view.intentReceipt(ctx, replay.send, inclusion)
	if err != nil {
		return err
	}
	if replay.intent.Receipt == nil || *replay.intent.Receipt != position {
		replay.intent.Receipt = &position
		if err := writeBondedV1Record(replay.journal.receiptPath, replay.intent); err != nil {
			return err
		}
	}
	if replay.journal.hasActive && replay.journal.active.Key == replay.intent.Key {
		if err := removeJournal(replay.journal.activePath); err != nil {
			return err
		}
	}
	return bondedV1IntentResult(inclusion.receipt)
}

func (view bondedV1View) intentReceipt(ctx context.Context, send bondedV1Send, inclusion bondedV1Inclusion) (bondedV1ReceiptPosition, error) {
	if !inclusion.matches(send.key.Job.Marketplace, send.key.Miner, send.input) {
		return bondedV1ReceiptPosition{}, fmt.Errorf("%w: mined transaction differs from the saved intent", errBondedV1Transaction)
	}
	if _, err := view.adapter.checkpointHeader(ctx, view.at); err != nil {
		return bondedV1ReceiptPosition{}, err
	}
	r := inclusion.receipt
	if r.Status != types.ReceiptStatusFailed && r.Status != types.ReceiptStatusSuccessful {
		return bondedV1ReceiptPosition{}, fmt.Errorf("%w: invalid receipt status", errBondedV1Transaction)
	}
	return bondedV1ReceiptPosition{r.BlockHash, r.BlockNumber.Uint64(), r.TransactionIndex, r.Status}, nil
}

func bondedV1IntentResult(receipt *types.Receipt) error {
	if receipt.Status != types.ReceiptStatusSuccessful {
		return fmt.Errorf("%w: signed transaction %s reverted", errBondedV1Transaction, receipt.TxHash)
	}
	return nil
}

func bondedV1GasCeiling(tx *types.Transaction) *big.Int {
	return new(big.Int).Mul(tx.GasFeeCap(), new(big.Int).SetUint64(tx.Gas()))
}

type bondedV1IntentJournal struct {
	activePath, receiptPath string
	active, receipt         bondedV1SignedIntent
	hasActive, hasReceipt   bool
}

func readBondedV1IntentJournal(path string, key bondedV1IntentKey) (bondedV1IntentJournal, error) {
	encoded, err := json.Marshal(key)
	if err != nil {
		return bondedV1IntentJournal{}, err
	}
	j := bondedV1IntentJournal{activePath: path + bondedV1NonceGuardSuffix, receiptPath: path + bondedV1ReceiptSuffix + crypto.Keccak256Hash(encoded).Hex()}
	j.active, j.hasActive, err = readBondedV1Record[bondedV1SignedIntent](j.activePath)
	if err != nil {
		return bondedV1IntentJournal{}, err
	}
	j.receipt, j.hasReceipt, err = readBondedV1Record[bondedV1SignedIntent](j.receiptPath)
	if err != nil {
		return bondedV1IntentJournal{}, err
	}
	if (j.hasActive && (len(j.active.Signed) == 0 || j.active.Receipt != nil)) ||
		(j.hasReceipt && (len(j.receipt.Signed) == 0 || j.receipt.Receipt == nil || j.receipt.Key != key)) {
		return bondedV1IntentJournal{}, fmt.Errorf("%w: malformed V1 intent journal", errBondedV1Transaction)
	}
	return j, nil
}

func (j bondedV1IntentJournal) intent(key bondedV1IntentKey) (bondedV1SignedIntent, bool, error) {
	if j.hasReceipt {
		if j.hasActive && j.active.Key == key && (j.active.SourceClaim != j.receipt.SourceClaim || !bytes.Equal(j.active.Signed, j.receipt.Signed)) {
			return bondedV1SignedIntent{}, false, fmt.Errorf("%w: active and settled V1 intents differ", errBondedV1Transaction)
		}
		return j.receipt, true, nil
	}
	if j.hasActive {
		if j.active.Key != key {
			return bondedV1SignedIntent{}, false, fmt.Errorf("%w: a different V1 transaction still holds the nonce", errBondedV1Transaction)
		}
		return j.active, true, nil
	}
	return bondedV1SignedIntent{}, false, nil
}

func (s bondedV1Send) signed(intent bondedV1SignedIntent) (*types.Transaction, error) {
	tx := new(types.Transaction)
	chain := new(big.Int).SetUint64(s.key.Job.ChainID)
	if intent.Key != s.key || intent.SourceClaim != s.sourceClaim || tx.UnmarshalBinary(intent.Signed) != nil ||
		!tx.Protected() || tx.ChainId().Cmp(chain) != 0 || (s.expectedTx != (common.Hash{}) && tx.Hash() != s.expectedTx) {
		return nil, fmt.Errorf("%w: saved V1 intent does not match the requested operation", errBondedV1Transaction)
	}
	sender, err := types.Sender(types.LatestSignerForChainID(chain), tx)
	if err != nil || !(bondedV1Inclusion{transaction: tx, sender: sender}).matches(s.key.Job.Marketplace, s.key.Miner, s.input) {
		return nil, fmt.Errorf("%w: saved signed calldata or signer differs", errBondedV1Transaction)
	}
	return tx, nil
}

func readBondedV1Record[T any](path string) (T, bool, error) {
	var record T
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return record, false, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return record, false, fmt.Errorf("%w: cannot read a private V1 journal record", errBondedV1Transaction)
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &record) != nil {
		return record, false, fmt.Errorf("%w: invalid private V1 journal record", errBondedV1Transaction)
	}
	return record, true, nil
}

func writeBondedV1Record(path string, record any) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := fsx.WriteFileAtomic(path, data, recordFileMode); err != nil {
		return err
	}
	return syncJournal(path)
}

func refuseLegacyPendingV1(path string) error {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("%w: a legacy Sonic transaction still holds the nonce", errBondedV1Transaction)
}

func refuseBondedV1Pending(path string) error {
	if _, err := os.Lstat(path + bondedV1NonceGuardSuffix); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("%w: a Sonic V1 transaction still holds the nonce", errBondedV1Transaction)
}
