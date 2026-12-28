//go:build !tinygo

package mining

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const (
	ownJobClaimError           = "Sonic miner cannot claim its own job"
	unconfirmedAssignmentError = "Sonic has no confirmed assignment for this operator"
	insufficientHistoryError   = "Sonic miner has insufficient completed tasks for the requested pool"
	unavailableHistoryError    = "Sonic miner history unavailable"
	uncheckedJournalMessage    = "Sonic journal not checked at start; the first operation that journals reports why"
	unboundJournalFormat       = "the Sonic journal %s holds %d job records written before it was bound to a marketplace; the first marketplace that writes to it takes them: finish those jobs with their marketplace first"
	settledByOtherPartyMessage = "Sonic job settled by the other party"
	// Values are the job id and its status.
	unacceptableStatusFormat = "Sonic job %s is %s, not open: nothing to accept"
)

const (
	chainPolicyError      = "Sonic participation requires local chain, signer and positive gas limit settings"
	jobCommitmentError    = "Sonic offer differs from the signed Git task or is no longer funded and open"
	invalidWorkError      = "Sonic job has invalid partition, attempt, duration, reputation or quorum"
	commissionLimitError  = "Sonic marketplace commission must fit the configured maximumCommission"
	evidenceMismatchError = "Sonic failure evidence differs from the miner's signed outcome"
	// Values are formatted Sonic amounts.
	insufficientStakeFormat = "bonded job locks %s of stake and this miner has %s free: deposit with dispat miner stake deposit"
	maxCommissionPercent    = 100
	basisPointsPerPercent   = 100
	maxJobAttempts          = 64
)

type marketplace struct {
	client       *sonic.Client
	gasBudget    string
	rewardBudget *big.Int
	// allowShallowPool offers or accepts bonded jobs whatever the juror pool; log reports that risk.
	allowShallowPool bool
	log              zerolog.Logger
}

func (market *marketplace) Close() { market.client.Close() }

func OpenChain(ctx context.Context, cfg *models.MarketplaceConfig, log zerolog.Logger) (Chainx, error) {
	if cfg == nil || cfg.Sonic == nil || cfg.Rewards == nil {
		return nil, errors.New(chainPolicyError)
	}
	ceilingBasisPoints := int64(maxCommissionPercent * basisPointsPerPercent)
	if ceiling := cfg.Rewards.MaximumCommission; ceiling != "" {
		percent, ok := strings.CutSuffix(ceiling, "%")
		value, err := strconv.Atoi(percent)
		if !ok || err != nil || value < 0 || value > maxCommissionPercent {
			return nil, errors.New(commissionLimitError)
		}
		ceilingBasisPoints = int64(value * basisPointsPerPercent)
	}
	budget, err := parseOrDefault(cfg.Rewards.MaximumPerRun, zeroReward)
	if err != nil {
		return nil, err
	}
	client, err := connect(ctx, *cfg.Sonic, cfg.Rewards.MaximumGasPerRun, log)
	if err != nil {
		return nil, err
	}
	// Compare the configured ceiling with the fee the deployed escrow charges, not with this build's estimate.
	deployed, err := client.CommissionBasisPoints(ctx)
	if err == nil && deployed.Cmp(big.NewInt(ceilingBasisPoints)) > 0 {
		err = errors.New(commissionLimitError)
	}
	if err != nil {
		client.Close()
		return nil, err
	}
	allowShallow := cfg.Bonded != nil && cfg.Bonded.AllowShallowPool
	return &marketplace{client: client, rewardBudget: budget, allowShallowPool: allowShallow, log: log}, nil
}

func MinerChain(ctx context.Context, cfg *models.MinerConfig, log zerolog.Logger) (Chainx, error) {
	if cfg == nil || cfg.Sonic == nil || cfg.Economics == nil {
		return nil, errors.New(chainPolicyError)
	}
	client, err := connect(ctx, minerNetwork(cfg), cfg.Economics.MaximumGasPerAttempt, log)
	if err != nil {
		return nil, err
	}
	return &marketplace{client: client, gasBudget: cfg.Economics.MaximumGasPerAttempt, allowShallowPool: cfg.Economics.AllowShallowJuryPool, log: log}, nil
}

// minerNetwork is the miner's Sonic network, signed with miner.signerEnv when that is set.
func minerNetwork(cfg *models.MinerConfig) models.SonicConfig {
	network := *cfg.Sonic
	if cfg.SignerEnv != "" {
		network.SignerEnv = cfg.SignerEnv
	}
	return network
}

// checkMinerJournal checks a Sonic miner's journal before it serves; a miner without the marketplace keeps none.
func checkMinerJournal(ctx context.Context, cfg *models.MinerConfig, log zerolog.Logger) error {
	if cfg.Sonic == nil || cfg.Economics == nil {
		return nil
	}
	return checkJournal(ctx, minerNetwork(cfg), log)
}

// checkJournal reads the signer's Sonic journal when a command that journals starts, so a journal another
// marketplace on the chain still holds stops the command with its refusal before anything is signed, rather than
// failing each job at its first record. It writes nothing, so a command that then opens no job leaves the journal
// as it found it. Only that refusal stops it: a missing key or an unreadable journal stopped no command before it
// opened a job, and the first operation that journals still reports it. A journal an earlier build wrote before the
// binding passes with one warning: the first marketplace that writes to it takes its job records.
func checkJournal(ctx context.Context, network models.SonicConfig, log zerolog.Logger) error {
	unbound, err := sonic.CheckJournal(ctx, sonic.Config{ChainID: network.ChainID, Marketplace: network.Marketplace, SignerEnv: network.SignerEnv})
	var refusal *sonic.ForeignJournalError
	if errors.As(err, &refusal) {
		return err
	}
	if err != nil {
		log.Debug().Err(err).Msg(uncheckedJournalMessage)
		return nil
	}
	if unbound.Records > 0 {
		log.Warn().Uint64("chainId", network.ChainID).Str("signer", unbound.Signer.Hex()).
			Msgf(unboundJournalFormat, unbound.Dir, unbound.Records)
	}
	return nil
}

func connect(ctx context.Context, cfg models.SonicConfig, limit string, log zerolog.Logger) (*sonic.Client, error) {
	gas, err := models.ParseSonicAmount(limit)
	if err != nil || gas.Sign() <= 0 || cfg.SignerEnv == "" {
		return nil, errors.New(chainPolicyError)
	}
	return sonic.NewClient(ctx, sonic.Config{ChainID: cfg.ChainID, Marketplace: cfg.Marketplace, RPCEnv: cfg.RPCEnv, SignerEnv: cfg.SignerEnv, MaximumGasWei: gas, Log: log})
}

func jobSpec(work Work) (sonic.JobSpec, error) {
	terms := work.Terms
	if time.Duration(terms.TimeoutSeconds)*time.Second > maximumJobTimeout {
		return sonic.JobSpec{}, errors.New(jobBoundsError)
	}
	if work.ID == "" || work.Run == "" || work.Task == "" || work.Index < 0 || work.Index >= work.Count || int64(work.Index) > math.MaxUint32 || work.Attempt < 1 || work.Attempt > maxJobAttempts || work.ExpiresAt <= 0 || terms.TimeoutSeconds <= 0 || terms.MinimumReputation < 0 || terms.MinimumReputation > maximumReputationPoints || terms.Matches < 1 || terms.Matches > terms.MaximumMiners || terms.MaximumMiners > 3 || terms.Matches == 1 && terms.MaximumMiners != 1 {
		return sonic.JobSpec{}, errors.New(invalidWorkError)
	}
	gross, err := models.ParseSonicAmount(terms.Reward)
	if err != nil {
		return sonic.JobSpec{}, err
	}
	window := time.Duration(terms.ChallengeWindowSeconds) * time.Second
	disclosure := time.Duration(terms.DisclosureWindowSeconds) * time.Second
	if terms.IsBonded && (gross.Cmp(minimumBondedReward) < 0 || disclosure < minimumDisclosureWindow || disclosure > maximumDisclosureWindow || terms.Matches < 2 || terms.MaximumMiners != terms.Matches || terms.MinimumReputation != 0 ||
		terms.StakeMultiple < minimumStakeMultiple || terms.StakeMultiple > maximumStakeMultiple || window < minimumChallengeWindow || window > maximumChallengeWindow) ||
		!terms.IsBonded && (terms.StakeMultiple != 0 || terms.ChallengeWindowSeconds != 0 || terms.DisclosureWindowSeconds != 0) {
		return sonic.JobSpec{}, errors.New(invalidWorkError)
	}
	work.JobID = ""
	recipe, err := json.Marshal(work)
	if err != nil {
		return sonic.JobSpec{}, err
	}
	policy, err := json.Marshal(terms)
	if err != nil {
		return sonic.JobSpec{}, err
	}
	return sonic.JobSpec{
		Run: sha256.Sum256([]byte(work.Run)), Task: sha256.Sum256([]byte(work.Task)), Recipe: sha256.Sum256(recipe), Policy: sha256.Sum256(policy),
		Partition: uint32(work.Index), Attempt: uint8(work.Attempt), Timeout: uint64(terms.TimeoutSeconds), ExpiresAt: uint64(work.ExpiresAt),
		MinimumReputation: uint8(terms.MinimumReputation), Matches: uint8(terms.Matches), MaximumMiners: uint8(terms.MaximumMiners), Reward: gross,
		Bonded: terms.IsBonded, StakeMultiple: uint8(terms.StakeMultiple), ChallengeWindow: uint64(terms.ChallengeWindowSeconds),
		DisclosureWindow: uint64(terms.DisclosureWindowSeconds),
	}, nil
}

func (market *marketplace) Open(ctx context.Context, work Work) (string, error) {
	spec, err := jobSpec(work)
	if err != nil {
		return "", err
	}
	if time.Until(time.Unix(work.ExpiresAt, 0)) > maximumJobLifetime {
		return "", errors.New(jobBoundsError)
	}
	if spec.Bonded {
		if err := market.client.CheckDeployment(ctx); err != nil {
			return "", err
		}
		client, err := market.client.Address()
		if err != nil {
			return "", err
		}
		if _, err := market.checkPool(ctx, spec.Reward, 0, market.allowShallowPool, market.log, client); err != nil {
			return "", err
		}
		if err := market.checkPostingReserve(ctx, spec); err != nil {
			return "", err
		}
	}
	ctx = sonic.WithBudget(ctx, common.Hash(spec.Run).Hex(), market.rewardBudget)
	id, _, err := market.client.OpenJob(ctx, spec)
	return id, err
}

func matchesJob(id string, spec sonic.JobSpec, job sonic.Job) bool {
	return job.ID == id && job.Status == jobStatusOpen && job.Recipe == common.Hash(spec.Recipe).Hex() && job.Policy == common.Hash(spec.Policy).Hex() &&
		job.Run == common.Hash(spec.Run).Hex() && job.Task == common.Hash(spec.Task).Hex() &&
		spec.Reward.Cmp(job.RewardWei) == 0 && job.Partition == spec.Partition && job.Attempt == spec.Attempt &&
		job.ExpiresAt == spec.ExpiresAt && job.TimeoutSeconds == spec.Timeout && job.MinimumReputation == spec.MinimumReputation &&
		job.Matches == spec.Matches && job.MaximumMiners == spec.MaximumMiners && job.Bonded == spec.Bonded &&
		job.StakeMultiple == spec.StakeMultiple && job.ChallengeWindowSeconds == spec.ChallengeWindow
}

func (market *marketplace) Inspect(ctx context.Context, work Work) (Offer, string, error) {
	if err := checkJobID(work.JobID); err != nil {
		return Offer{}, "", err
	}
	spec, err := jobSpec(work)
	if err != nil {
		return Offer{}, "", err
	}
	job, err := market.client.Job(ctx, work.JobID)
	if err != nil {
		return Offer{}, "", err
	}
	if !matchesJob(work.JobID, spec, job) {
		return Offer{}, "", errors.New(jobCommitmentError)
	}
	funded, err := market.client.IsFunded(ctx, common.HexToHash(work.JobID))
	if err != nil {
		return Offer{}, "", err
	}
	if !funded {
		return Offer{}, "", errors.New(jobCommitmentError)
	}
	client, err := market.client.Account(ctx, job.Client)
	if err != nil {
		return Offer{}, "", err
	}
	miner, err := market.client.Account(ctx, "")
	if err != nil {
		return Offer{}, "", err
	}
	if miner.Address == client.Address {
		return Offer{}, "", errors.New(ownJobClaimError)
	}
	if err := checkCompleted(miner.CompletedTasks, work.MinimumCompletedJobs); err != nil {
		return Offer{}, "", err
	}
	terms := work.Terms
	if spec.Bonded {
		if err := market.client.CheckDeployment(ctx); err != nil {
			return Offer{}, "", err
		}
		if err := market.checkStake(ctx, work.JobID); err != nil {
			return Offer{}, "", err
		}
		created, err := market.client.CreatedBlock(ctx, common.HexToHash(work.JobID))
		if err != nil {
			return Offer{}, "", err
		}
		report, err := market.checkPool(ctx, spec.Reward, created, market.allowShallowPool, market.log, job.Client, miner.Address)
		if err != nil {
			return Offer{}, "", err
		}
		if err := market.checkAppealReserve(ctx, spec.Reward); err != nil {
			return Offer{}, "", err
		}
		terms.ClientWallet, terms.DependableJurorBondWei = job.Client, report.DependableWei()
	}
	terms.ClientScore = int(client.ClientScore)
	terms.ClientCompletedTasks, terms.ClientDisputes = client.ClientCompletedTasks, client.ClientDisputes
	terms.MinerScore = int(miner.MinerScore)
	// Calculate eligibility against a local worst case. The client cannot advertise discounted gas.
	terms.EstimatedGas = market.gasBudget
	return terms, miner.Address, nil
}

func (market *marketplace) Claim(ctx context.Context, id string) error {
	_, err := market.client.Claim(sonic.WithBudget(ctx, canonicalJobID(id), nil), common.HexToHash(id))
	return err
}

func (market *marketplace) Confirm(ctx context.Context, id, wallet string) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.Confirm(sonic.WithBudget(ctx, job.Run, market.rewardBudget), common.HexToHash(id), wallet)
	return err
}

func (market *marketplace) Commit(ctx context.Context, id string, digest, salt [32]byte) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	if job.Bonded {
		if err := market.checkCommitStake(ctx, id); err != nil {
			return err
		}
	}
	_, err = market.client.CommitResult(sonic.WithBudget(ctx, canonicalJobID(id), nil), sonic.Result{JobID: common.HexToHash(id), Digest: digest, Salt: salt})
	return err
}

func (market *marketplace) Reveal(ctx context.Context, id string, digest, salt [32]byte) error {
	_, err := market.client.Reveal(sonic.WithBudget(ctx, canonicalJobID(id), nil), sonic.Result{JobID: common.HexToHash(id), Digest: digest, Salt: salt})
	return err
}

func (market *marketplace) Seal(ctx context.Context, id string) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.Seal(sonic.WithBudget(ctx, job.Run, market.rewardBudget), common.HexToHash(id))
	return err
}

// Accept settles the job with digest. The client and its miners may all settle, so a job the other party already
// settled with this digest is success: nothing is sent for it, and a transaction that lost the race to it is
// success too. Every other failure is returned as it is.
func (market *marketplace) Accept(ctx context.Context, id string, digest [32]byte) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	if isSettledWith(job, digest) {
		market.log.Debug().Str("job", id).Bool("sent", false).Msg(settledByOtherPartyMessage)
		return market.forgetSettled(ctx, job)
	}
	if job.Status != jobStatusOpen {
		return fmt.Errorf(unacceptableStatusFormat, id, job.Status)
	}
	_, err = market.client.Accept(market.budget(ctx, job), common.HexToHash(id), digest)
	if err != nil {
		after, readErr := market.client.Job(ctx, id)
		if readErr != nil || !isSettledWith(after, digest) {
			return err
		}
		// A transaction the estimate refused was never signed: only a mined revert cost gas.
		market.log.Debug().Str("job", id).Bool("sent", !errors.Is(err, sonic.ErrRejectedEstimate)).Err(err).Msg(settledByOtherPartyMessage)
		job = after
	}
	return market.forgetSettled(ctx, job)
}

// ForgetOpened drops the client's record of a job it opened once the job is settled, whoever settled it.
func (market *marketplace) ForgetOpened(ctx context.Context, id string) error {
	return market.client.ForgetOpened(ctx, common.HexToHash(id))
}

// forgetSettled drops the opened record of a settled pinned job. A bonded job only becomes challengeable here: its
// escrow stays journaled until it is final.
func (market *marketplace) forgetSettled(ctx context.Context, job sonic.Job) error {
	if job.Bonded {
		return nil
	}
	return market.ForgetOpened(ctx, job.ID)
}

// isSettledWith reports whether the job paid digest, or, bonded, holds digest for its challenge window.
func isSettledWith(job sonic.Job, digest [32]byte) bool {
	isSettled := job.Status == jobStatusAccepted || job.Bonded && job.Status == jobStatusChallengeable
	return isSettled && job.Result == digest
}

// budget charges a client's transaction to its run budget, and a miner's to its per-job gas budget and bonds.
func (market *marketplace) budget(ctx context.Context, job sonic.Job) context.Context {
	if market.rewardBudget == nil {
		// A miner pays no reward. In a bonded job it may bond one challenge of a wrong discloser and one appeal of
		// a false conviction, and nothing more.
		var bonds *big.Int
		if job.Bonded && job.RewardWei != nil {
			bonds = clientBondReserve(job.RewardWei)
		}
		return sonic.WithBudget(ctx, job.ID, bonds)
	}
	return sonic.WithBudget(ctx, job.Run, market.rewardBudget)
}

// RecoverOpened refunds the jobs an earlier first node opened and left funded. A job still running is left alone:
// it may belong to another process with the same signer, so only its expiry releases it.
func (market *marketplace) RecoverOpened(ctx context.Context, log zerolog.Logger) {
	ids, err := market.client.OpenedJobs(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("earlier Sonic jobs not recovered")
		return
	}
	for _, id := range ids {
		job := common.Hash(id).Hex()
		released, err := market.Release(ctx, job, false)
		if err != nil {
			log.Warn().Err(err).Str("job", job).Msg("earlier Sonic job not recovered")
			continue
		}
		if released {
			log.Info().Str("job", job).Msg("recovered the escrow of an earlier Sonic job")
			continue
		}
		log.Debug().Str("job", job).Msg("earlier Sonic job still running")
	}
}

func (market *marketplace) IsDisclosable(ctx context.Context, id string) (bool, error) {
	return market.client.IsDisclosable(ctx, common.HexToHash(id))
}

func (market *marketplace) IsAcceptable(ctx context.Context, id string, digest [32]byte) (bool, error) {
	return market.client.IsAcceptable(ctx, common.HexToHash(id), digest)
}

// SettlementRank reads this signer's rank among the miners that revealed digest, in the order the contract pays
// them.
func (market *marketplace) SettlementRank(ctx context.Context, id string, digest [32]byte) (SettlementRank, error) {
	wallet, err := market.client.Address()
	if err != nil {
		return SettlementRank{}, err
	}
	matching, err := market.client.MatchingMiners(ctx, common.HexToHash(id), digest)
	if err != nil {
		return SettlementRank{}, err
	}
	rank := slices.Index(matching, wallet)
	return SettlementRank{Rank: rank, Matching: len(matching), IsListed: rank >= 0}, nil
}

// ExcuseFailure releases a miner whose on-chain failure evidence is the digest of the signed outcome the client read.
func (market *marketplace) ExcuseFailure(ctx context.Context, id, wallet string, evidence [32]byte) error {
	assignment, err := market.client.Assignment(ctx, common.HexToHash(id), wallet)
	if err != nil {
		return err
	}
	if sonic.AssignmentPhase(assignment.Phase) != sonic.PhaseFailed || assignment.Commitment != evidence {
		return errors.New(evidenceMismatchError)
	}
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.ExcuseFailure(sonic.WithBudget(ctx, job.Run, market.rewardBudget), common.HexToHash(id), wallet)
	return err
}

func (market *marketplace) RecordDisagreement(ctx context.Context, id string) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.RecordDisagreement(market.budget(ctx, job), common.HexToHash(id))
	return err
}

func (market *marketplace) MinerScore(ctx context.Context, wallet string) (int, error) {
	account, err := market.client.Account(ctx, wallet)
	return int(account.MinerScore), err
}

func (market *marketplace) Commitments(ctx context.Context, id string) (int, error) {
	return market.client.Commitments(ctx, common.HexToHash(id))
}

// Settlement reports whether the job is still open, and the digest it paid once accepted.
func (market *marketplace) Settlement(ctx context.Context, id string) (string, [32]byte, error) {
	job, err := market.client.Job(ctx, id)
	return job.Status, job.Result, err
}

// Expire ends an elapsed job: the contract pays a disclosed quorum or refunds the sponsors.
func (market *marketplace) Expire(ctx context.Context, id string) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.Expire(market.budget(ctx, job), common.HexToHash(id))
	return err
}

func (market *marketplace) Dispute(ctx context.Context, id, wallet string, evidence [32]byte) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.Dispute(sonic.WithBudget(ctx, job.Run, market.rewardBudget), common.HexToHash(id), wallet, evidence)
	return err
}

func (market *marketplace) TimeoutAssignment(ctx context.Context, id, wallet string) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.TimeoutAssignment(sonic.WithBudget(ctx, job.Run, market.rewardBudget), common.HexToHash(id), wallet)
	return err
}

// Release returns this client's deposit of a job that will not be accepted. It cancels only when isCancellable
// and no miner holds a slot, expires an elapsed job, and reports false while the escrow must keep waiting.
func (market *marketplace) Release(ctx context.Context, id string, isCancellable bool) (bool, error) {
	hash := common.HexToHash(id)
	job, err := market.client.Job(ctx, id)
	if errors.Is(err, sonic.ErrUnknownJob) {
		return true, market.client.ForgetOpened(ctx, hash)
	}
	if err != nil {
		return false, err
	}
	ctx = sonic.WithBudget(ctx, job.Run, market.rewardBudget)
	if job.Status == jobStatusSilenced {
		// The silence rule cancels the escrow at once: the sponsors take their deposit back while the
		// disclosers' compensation waits for the window.
		if _, err := market.refundDeposit(ctx, hash, id); err != nil {
			return false, err
		}
	}
	if job.Status == jobStatusChallengeable || job.Status == jobStatusDisputed || job.Status == jobStatusSilenced {
		// Anyone may move a bonded job on; the escrow is final only once it leaves these states.
		_, err := market.Advance(ctx, id)
		return false, err
	}
	if job.Status == jobStatusOpen {
		closed, err := market.close(ctx, job, isCancellable)
		if !closed || err != nil {
			return false, err
		}
		job.Status = jobStatusCancelled
	}
	if job.Status != jobStatusAccepted {
		if _, err := market.refundDeposit(ctx, hash, id); err != nil {
			return false, err
		}
	}
	return true, market.client.ForgetOpened(ctx, hash)
}

// refundDeposit takes the signer's contribution back from a cancelled escrow, once: the contribution the chain
// still holds is what makes it once, so a restart or a second loop asks again and finds nothing to take. It reports
// whether it took a deposit back.
func (market *marketplace) refundDeposit(ctx context.Context, hash common.Hash, id string) (bool, error) {
	deposit, err := market.client.Contribution(ctx, hash)
	if err != nil || deposit.Sign() == 0 {
		return false, err
	}
	_, err = market.client.Refund(ctx, id)
	return err == nil, err
}

func (market *marketplace) close(ctx context.Context, job sonic.Job, isCancellable bool) (bool, error) {
	hash := common.HexToHash(job.ID)
	if uint64(time.Now().Unix()) >= job.ExpiresAt {
		_, err := market.client.Expire(ctx, hash)
		return err == nil, err
	}
	if !isCancellable {
		return false, nil
	}
	active, err := market.client.ActiveMiners(ctx, hash)
	if err != nil || len(active) > 0 {
		return false, err
	}
	_, err = market.client.Cancel(ctx, hash)
	return err == nil, err
}

// resumeReveals discloses the commitments a previous miner process journaled
// and did not reveal, so a restart between commit and reveal costs no points.
func resumeReveals(ctx context.Context, cfg *models.MinerConfig, log zerolog.Logger) error {
	if cfg.Sonic == nil || cfg.Economics == nil {
		return nil
	}
	chain, err := MinerChain(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer chain.Close()
	market := chain.(*marketplace)
	pending, err := market.client.PendingReveals(ctx)
	if err != nil {
		return err
	}
	wallet, err := market.client.Address()
	if err != nil {
		return err
	}
	for _, result := range pending {
		if err := market.resumeReveal(ctx, wallet, result); err != nil {
			log.Warn().Err(err).Str("job", common.Hash(result.JobID).Hex()).Msg("journaled Sonic reveal not completed")
		}
	}
	return nil
}

func (market *marketplace) resumeReveal(ctx context.Context, wallet string, result sonic.Result) error {
	id := common.Hash(result.JobID).Hex()
	job, err := market.client.Job(ctx, id)
	if errors.Is(err, sonic.ErrUnknownJob) {
		return market.client.ForgetReveal(ctx, result.JobID)
	}
	if err != nil {
		return err
	}
	assignment, err := market.client.Assignment(ctx, result.JobID, wallet)
	if err != nil {
		return err
	}
	if job.Status == jobStatusSilenced {
		// The duty loop may still challenge the disclosers' digest with this record.
		return nil
	}
	if job.Status == jobStatusOpen && sonic.AssignmentPhase(assignment.Phase) == sonic.PhaseExecuting {
		return market.client.ForgetUncommittedReveal(ctx, result.JobID)
	}
	if job.Status != jobStatusOpen || sonic.AssignmentPhase(assignment.Phase) != sonic.PhaseCommitted {
		return market.client.ForgetReveal(ctx, result.JobID)
	}
	wait, cancel := context.WithDeadline(ctx, time.Unix(int64(job.ExpiresAt), 0))
	defer cancel()
	if err := awaitDisclosure(wait, market, id); err != nil {
		return err
	}
	return market.Reveal(wait, id, result.Digest, result.Salt)
}

func (market *marketplace) verifyAssignment(ctx context.Context, id, wallet string) (int64, error) {
	assignment, err := market.client.Assignment(ctx, common.HexToHash(id), wallet)
	if err != nil {
		return 0, err
	}
	if sonic.AssignmentPhase(assignment.Phase) != sonic.PhaseExecuting || assignment.Deadline > math.MaxInt64 {
		return 0, errors.New(unconfirmedAssignmentError)
	}
	return int64(assignment.Deadline), nil
}

func (market *marketplace) reportFailure(ctx context.Context, id string, digest [32]byte) error {
	_, err := market.client.ReportFailure(sonic.WithBudget(ctx, canonicalJobID(id), nil), common.HexToHash(id), digest)
	return err
}

func (market *marketplace) signProposal(p proposal, key string) (string, error) {
	return market.client.SignProposal(p.Offer, p.Name, key)
}

func verifyProposal(p proposal, key string) bool {
	return sonic.IsValidProposal(p.Offer, p.Name, key, p.Wallet, p.WalletSignature)
}

func checkCompleted(completed uint64, minimum int) error {
	if minimum < 0 || completed < uint64(minimum) {
		return errors.New(insufficientHistoryError)
	}
	return nil
}

func verifyMinerHistory(ctx context.Context, chain Chainx, wallet string, minimum int) error {
	if minimum == 0 {
		return nil
	}
	market, ok := chain.(*marketplace)
	if !ok {
		return errors.New(unavailableHistoryError)
	}
	miner, err := market.client.Account(ctx, wallet)
	if err != nil {
		return err
	}
	return checkCompleted(miner.CompletedTasks, minimum)
}

// checkStake refuses a bonded job before claiming it when the miner's free stake cannot cover the lock of the
// best rank, the largest one: the contract would refuse the commitment after the work was done.
// checkCommitStake refuses a commitment the free stake cannot lock at the rank it would take: the contract
// would revert, and other bonded jobs may have locked stake since the claim.
func (market *marketplace) checkCommitStake(ctx context.Context, id string) error {
	rank, err := market.client.Commitments(ctx, common.HexToHash(id))
	if err != nil {
		return err
	}
	status, err := market.client.StakeStatus(ctx, "")
	if err != nil {
		return err
	}
	lock, err := market.client.StakeFor(ctx, common.HexToHash(id), rank)
	if err != nil {
		return err
	}
	if status.FreeWei.Cmp(lock) < 0 {
		return fmt.Errorf(insufficientStakeFormat, sonic.FormatAmount(lock), sonic.FormatAmount(status.FreeWei))
	}
	return nil
}

func (market *marketplace) checkStake(ctx context.Context, id string) error {
	status, err := market.client.StakeStatus(ctx, "")
	if err != nil {
		return err
	}
	lock, err := market.client.StakeFor(ctx, common.HexToHash(id), 0)
	if err != nil {
		return err
	}
	if status.FreeWei.Cmp(lock) < 0 {
		return fmt.Errorf(insufficientStakeFormat, sonic.FormatAmount(lock), sonic.FormatAmount(status.FreeWei))
	}
	return nil
}
