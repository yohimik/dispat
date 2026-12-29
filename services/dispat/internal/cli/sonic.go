//go:build !tinygo

package cli

import (
	"context"
	"errors"
	"math/big"
	"strconv"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	public "github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	missingSonicConfig      = "configure the Sonic marketplace, chain ID and RPC environment variable for this command"
	invalidSonicArguments   = "invalid Sonic command or arguments. See dispat miner --help or dispat marketplace --help"
	missingSonicBudget      = "marketplace fund requires a positive amount within the configured maximumPerRun budget"
	sonicMinerCommand       = "miner"
	sonicMarketplaceCommand = "marketplace"
	sonicFundCommand        = "fund"
	sonicRefundCommand      = "refund"
	sonicJobsCommand        = "jobs"
	sonicStatusCommand      = "status"
	sonicBalanceCommand     = "balance"
	sonicEarningsCommand    = "earnings"
	sonicReputationCommand  = "reputation"
	sonicWithdrawCommand    = "withdraw"
	sonicDefaultMatchCount  = 1
	// Paid work runs only on miners the project pinned unless openMarket admits bonded miners.
	pinnedTrustMode = "pinned miners only"
	bondedTrustMode = "bonded open market"
)

func validSonicAction(command, action string, count int) bool {
	switch command {
	case sonicMinerCommand:
		switch action {
		case sonicJobsCommand, sonicStatusCommand, sonicEarningsCommand, sonicReputationCommand, sonicWithdrawCommand:
			return count <= 1
		}
	case sonicMarketplaceCommand:
		switch action {
		case sonicJobsCommand, sonicBalanceCommand, sonicWithdrawCommand:
			return count <= 1
		case sonicEstimateCommand:
			return count <= 2
		case sonicFundCommand:
			return count == 2
		case sonicRefundCommand:
			return count == 1
		}
	}
	return false
}

// runSonic takes a nil cfg only for an estimate run outside any project.
func runSonic(ctx context.Context, args []string, cfg *config.File, log zerolog.Logger) error {
	return runSonicCommand(ctx, sonicInvocation{args: args}, cfg, log)
}

func runSonicCommand(ctx context.Context, inv sonicInvocation, cfg *config.File, log zerolog.Logger) error {
	args := inv.args
	if len(args) <= sonicActionIndex {
		return errors.New(invalidSonicArguments)
	}
	command, action, params := args[0], args[sonicActionIndex], args[sonicActionIndex+1:]
	var project *public.MarketplaceConfig
	if cfg != nil && cfg.Execution != nil {
		project = cfg.Execution.Decentralized
	}
	if isBondedGroup(command, action) {
		return runBonded(ctx, inv, cfg, project, log)
	}
	if inv.reward != "" || !validSonicAction(command, action, len(params)) {
		return errors.New(invalidSonicArguments)
	}
	if command == sonicMarketplaceCommand && action == sonicEstimateCommand {
		return estimateSonic(project, params, log)
	}
	if cfg == nil {
		return errors.New(invalidSonicArguments)
	}
	options, err := sonicOptions(cfg, project, command)
	if err != nil {
		return err
	}
	options.Log = log
	client, err := sonic.NewClient(ctx, options)
	if err != nil {
		return err
	}
	defer client.Close()
	if command == sonicMarketplaceCommand && action == sonicFundCommand {
		if project.Rewards == nil {
			return errors.New(missingSonicBudget)
		}
		amount, err := public.ParseSonicAmount(params[1])
		if err != nil {
			return err
		}
		maximum, err := public.ParseSonicAmount(project.Rewards.MaximumPerRun)
		if err != nil || amount.Sign() <= 0 || amount.Cmp(maximum) > 0 {
			return errors.New(missingSonicBudget)
		}
		job, err := client.Job(ctx, params[0])
		if err != nil {
			return err
		}
		hash, err := client.Fund(sonic.WithBudget(ctx, job.Run, maximum), job.ID, amount)
		if err == nil {
			logbridge.FromZerolog(log).Info("Sonic escrow funded",
				logger.Str("transaction", hash),
				logger.Str("amount", params[1]),
			)
		}
		return err
	}

	var value string
	if len(params) == 1 {
		value = params[0]
	}
	switch action {
	case sonicRefundCommand:
		job, err := client.Job(ctx, value)
		if err != nil {
			return err
		}
		ctx = sonic.WithBudget(ctx, job.Run, nil)
		switch job.Status {
		case "open":
			if uint64(time.Now().Unix()) < job.ExpiresAt {
				return errors.New("Sonic job is still active")
			}
			hash, err := client.Expire(ctx, common.HexToHash(job.ID))
			if err != nil {
				return err
			}
			logbridge.FromZerolog(log).Info("Sonic financial deadline reconciled",
				logger.Str("transaction", hash),
				logger.Str("job", job.ID),
			)
		case "cancelled", "expired", "silenced":
		default:
			return errors.New("Sonic settlement already accepted")
		}
		hash, err := client.Refund(ctx, job.ID)
		if err == nil {
			logbridge.FromZerolog(log).Info("Sonic contribution credited to sponsor",
				logger.Str("transaction", hash),
				logger.Str("job", job.ID),
			)
		}
		return err
	case sonicJobsCommand, sonicStatusCommand:
		if value != "" {
			job, err := client.Job(ctx, value)
			if err != nil {
				return err
			}
			logSonicJob(log, job)
			return nil
		}
		jobs, err := client.Jobs(ctx)
		if err != nil {
			return err
		}
		for _, job := range jobs {
			logSonicJob(log, job)
		}
		logbridge.FromZerolog(log).Info("Recent Sonic marketplace jobs",
			logger.Int("jobs", len(jobs)),
		)
		return nil
	case sonicBalanceCommand, sonicEarningsCommand, sonicReputationCommand:
		account, err := client.Account(ctx, value)
		if err != nil {
			return err
		}
		logbridge.FromZerolog(log).Info("Sonic account",
			logger.Str("wallet", account.Address),
			logger.Str("credit", sonic.FormatAmount(account.CreditWei)),
			logger.Uint64("minerScore", uint64(account.MinerScore)),
			logger.Uint64("completedTasks", account.CompletedTasks),
			logger.Uint64("clientScore", uint64(account.ClientScore)),
		)
		return nil
	case sonicWithdrawCommand:
		if value == "" && command == sonicMinerCommand {
			value = cfg.Miner.PayoutWallet
		}
		hash, err := client.Withdraw(ctx, value)
		if err == nil {
			logbridge.FromZerolog(log).Info("Sonic withdrawal confirmed",
				logger.Str("transaction", hash),
			)
		}
		return err
	}
	return errors.New(invalidSonicArguments)
}

func sonicOptions(cfg *config.File, project *public.MarketplaceConfig, command string) (sonic.Config, error) {
	var chain *public.SonicConfig
	var gas, signer string
	switch command {
	case sonicMinerCommand:
		if cfg.Miner != nil {
			chain = cfg.Miner.Sonic
			signer = cfg.Miner.SignerEnv
			if cfg.Miner.Economics != nil {
				gas = cfg.Miner.Economics.MaximumGasPerAttempt
			}
		}
	case sonicMarketplaceCommand:
		if project != nil {
			chain = project.Sonic
			if project.Rewards != nil {
				gas = project.Rewards.MaximumGasPerRun
			}
		}
	default:
		return sonic.Config{}, errors.New(invalidSonicArguments)
	}
	if chain == nil {
		return sonic.Config{}, errors.New(missingSonicConfig)
	}
	if signer == "" {
		signer = chain.SignerEnv
	}
	options := sonic.Config{RPCEnv: chain.RPCEnv, SignerEnv: signer, Marketplace: chain.Marketplace, ChainID: chain.ChainID}
	if gas != "" {
		maximum, err := public.ParseSonicAmount(gas)
		if err != nil {
			return sonic.Config{}, err
		}
		options.MaximumGasWei = maximum
	}
	return options, nil
}

func logSonicJob(log zerolog.Logger, job sonic.Job) {
	logbridge.FromZerolog(log).Info("Sonic marketplace offer",
		logger.Str("job", job.ID),
		logger.Str("client", job.Client),
		logger.Str("status", job.Status),
		logger.Str("gross", sonic.FormatAmount(job.RewardWei)),
		logger.Uint64("timeoutSeconds", job.TimeoutSeconds),
		logger.Uint64("minReputation", uint64(job.MinimumReputation)),
		logger.Uint64("matches", uint64(job.Matches)),
	)
}

func estimateSonic(project *public.MarketplaceConfig, args []string, log zerolog.Logger) error {
	var amount string
	// A project without a verification block runs one of one.
	matches := sonicDefaultMatchCount
	trustMode := pinnedTrustMode
	if project != nil && project.OpenMarket {
		trustMode = bondedTrustMode
	}
	if project != nil {
		if project.Rewards != nil {
			amount = project.Rewards.PerTask
		}
		if policy := project.Verification; policy != nil {
			if policy.RequiredMatches > 0 {
				matches = policy.RequiredMatches
			} else if policy.Mode == "single" {
				matches = 1
			}
		}
	}
	if len(args) > 0 {
		amount = args[0]
	}
	if len(args) == 2 {
		count, err := strconv.Atoi(args[1])
		if err != nil {
			return errors.New(invalidSonicArguments)
		}
		matches = count
	}
	gross, err := public.ParseSonicAmount(amount)
	if err != nil {
		return err
	}
	quote, err := sonic.Estimate(gross, matches)
	if err != nil {
		return err
	}
	ranked := make([]string, len(quote.RankedWei))
	for rank, payout := range quote.RankedWei {
		ranked[rank] = sonic.FormatAmount(payout)
	}
	fields := []logger.Field{
		logger.Str("gross", sonic.FormatAmount(gross)),
		logger.Str("commission", sonic.FormatAmount(quote.CommissionWei)),
		logger.Strs("rankedPayments", ranked),
		logger.Str("trustMode", trustMode),
	}
	if trustMode == bondedTrustMode && matches > 1 {
		bonded, err := mining.ParseBonded(project.Bonded)
		if err != nil {
			return err
		}
		locks, err := sonic.EstimateBonded(gross, matches, bonded.StakeMultiple)
		if err != nil {
			return err
		}
		fields = append(fields, logger.Strs("stakeLocks", formatAmounts(locks.LockWei)), logger.Strs("silentCharges", formatAmounts(locks.SilentChargeWei)))
	}
	logbridge.FromZerolog(log).Info("Sonic estimate before gas for a single successful job", fields...)
	return nil
}

// formatAmounts formats one amount per rank.
func formatAmounts(amounts []*big.Int) []string {
	formatted := make([]string, len(amounts))
	for rank, amount := range amounts {
		formatted[rank] = sonic.FormatAmount(amount)
	}
	return formatted
}
