//go:build !tinygo

package mining

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const (
	chainPolicyError     = "Sonic participation requires local chain, signer and positive gas limit settings"
	jobCommitmentError   = "Sonic offer differs from the signed Git task or is no longer funded and open"
	invalidWorkError     = "Sonic job has invalid partition, attempt, duration, reputation or quorum"
	commissionLimitError = "Sonic marketplace commission is 35% and must fit the configured maximum"
	maxCommissionPercent = 100
	commissionPercent    = 35
	maxJobAttempts       = 64
)

type marketplace struct {
	client       *sonic.Client
	gasBudget    string
	rewardBudget *big.Int
}

func (market *marketplace) Close() { market.client.Close() }

func OpenChain(ctx context.Context, cfg *models.MarketplaceConfig, log zerolog.Logger) (Chainx, error) {
	if cfg == nil || cfg.Sonic == nil || cfg.Rewards == nil {
		return nil, errors.New(chainPolicyError)
	}
	if ceiling := cfg.Rewards.MaximumCommission; ceiling != "" {
		percent, ok := strings.CutSuffix(ceiling, "%")
		value, err := strconv.Atoi(percent)
		if !ok || err != nil || value < commissionPercent || value > maxCommissionPercent {
			return nil, errors.New(commissionLimitError)
		}
	}
	budget, err := parseOrDefault(cfg.Rewards.MaximumPerRun, zeroReward)
	if err != nil {
		return nil, err
	}
	client, err := connect(ctx, *cfg.Sonic, cfg.Rewards.MaximumGasPerRun, log)
	if err != nil {
		return nil, err
	}
	return &marketplace{client: client, rewardBudget: budget}, nil
}

func MinerChain(ctx context.Context, cfg *models.MinerConfig, log zerolog.Logger) (Chainx, error) {
	if cfg == nil || cfg.Sonic == nil || cfg.Economics == nil {
		return nil, errors.New(chainPolicyError)
	}
	network := *cfg.Sonic
	if cfg.SignerEnv != "" {
		network.SignerEnv = cfg.SignerEnv
	}
	client, err := connect(ctx, network, cfg.Economics.MaximumGasPerAttempt, log)
	if err != nil {
		return nil, err
	}
	return &marketplace{client: client, gasBudget: cfg.Economics.MaximumGasPerAttempt}, nil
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
	if work.ID == "" || work.Run == "" || work.Task == "" || work.Index < 0 || work.Index >= work.Count || int64(work.Index) > math.MaxUint32 || work.Attempt < 1 || work.Attempt > maxJobAttempts || work.ExpiresAt <= 0 || terms.TimeoutSeconds <= 0 || terms.MinimumReputation < 0 || terms.MinimumReputation > maximumReputationPoints || terms.Matches < 1 || terms.Matches > terms.MaximumMiners || terms.MaximumMiners > 3 || terms.Matches == 1 && terms.MaximumMiners != 1 {
		return sonic.JobSpec{}, errors.New(invalidWorkError)
	}
	gross, err := models.ParseSonicAmount(terms.Reward)
	if err != nil {
		return sonic.JobSpec{}, err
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
	}, nil
}

func (market *marketplace) Open(ctx context.Context, work Work) (string, error) {
	spec, err := jobSpec(work)
	if err != nil {
		return "", err
	}
	ctx = sonic.WithBudget(ctx, common.Hash(spec.Run).Hex(), market.rewardBudget)
	id, _, err := market.client.OpenJob(ctx, spec)
	return id, err
}

func matchesJob(spec sonic.JobSpec, job sonic.Job) bool {
	return job.Status == "open" && job.Recipe == common.Hash(spec.Recipe).Hex() && job.Policy == common.Hash(spec.Policy).Hex() &&
		job.Run == common.Hash(spec.Run).Hex() && job.Task == common.Hash(spec.Task).Hex() &&
		spec.Reward.Cmp(job.RewardWei) == 0 && job.Partition == spec.Partition && job.Attempt == spec.Attempt &&
		job.ExpiresAt == spec.ExpiresAt && job.TimeoutSeconds == spec.Timeout && job.MinimumReputation == spec.MinimumReputation &&
		job.Matches == spec.Matches && job.MaximumMiners == spec.MaximumMiners
}

func (market *marketplace) Inspect(ctx context.Context, work Work) (Offer, string, error) {
	spec, err := jobSpec(work)
	if err != nil {
		return Offer{}, "", err
	}
	job, err := market.client.Job(ctx, work.JobID)
	if err != nil {
		return Offer{}, "", err
	}
	if !matchesJob(spec, job) {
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
		return Offer{}, "", errors.New("Sonic miner cannot claim its own job")
	}
	if err := checkCompleted(miner.CompletedTasks, work.MinimumCompletedJobs); err != nil {
		return Offer{}, "", err
	}
	terms := work.Terms
	terms.ClientScore = int(client.ClientScore)
	terms.MinerScore = int(miner.MinerScore)
	// Calculate eligibility against a local worst case. The client cannot advertise discounted gas.
	terms.EstimatedGas = market.gasBudget
	return terms, miner.Address, nil
}

func (market *marketplace) Claim(ctx context.Context, id string) error {
	_, err := market.client.Claim(sonic.WithBudget(ctx, id, nil), common.HexToHash(id))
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
	_, err := market.client.CommitResult(sonic.WithBudget(ctx, id, nil), sonic.Result{JobID: common.HexToHash(id), Digest: digest, Salt: salt})
	return err
}

func (market *marketplace) Reveal(ctx context.Context, id string, digest, salt [32]byte) error {
	_, err := market.client.Reveal(sonic.WithBudget(ctx, id, nil), sonic.Result{JobID: common.HexToHash(id), Digest: digest, Salt: salt})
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

func (market *marketplace) Accept(ctx context.Context, id string, digest [32]byte) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.Accept(sonic.WithBudget(ctx, job.Run, market.rewardBudget), common.HexToHash(id), digest)
	return err
}

func (market *marketplace) verifyAssignment(ctx context.Context, id, wallet string) (int64, error) {
	const phaseExecuting = 2
	assignment, err := market.client.Assignment(ctx, common.HexToHash(id), wallet)
	if err != nil {
		return 0, err
	}
	if assignment.Phase != phaseExecuting || assignment.Deadline > math.MaxInt64 {
		return 0, errors.New("Sonic has no confirmed assignment for this operator")
	}
	return int64(assignment.Deadline), nil
}

func (market *marketplace) reportFailure(ctx context.Context, id string, digest [32]byte) error {
	_, err := market.client.ReportFailure(sonic.WithBudget(ctx, id, nil), common.HexToHash(id), digest)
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
		return errors.New("Sonic miner has insufficient completed tasks for the requested pool")
	}
	return nil
}

func verifyMinerHistory(ctx context.Context, chain Chainx, wallet string, minimum int) error {
	if minimum == 0 {
		return nil
	}
	market, ok := chain.(*marketplace)
	if !ok {
		return errors.New("Sonic miner history unavailable")
	}
	miner, err := market.client.Account(ctx, wallet)
	if err != nil {
		return err
	}
	return checkCompleted(miner.CompletedTasks, minimum)
}
