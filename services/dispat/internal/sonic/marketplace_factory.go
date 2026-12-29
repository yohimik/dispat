// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"errors"
	"math/big"
	"strconv"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

const (
	runtimeSettingsError    = "Sonic participation requires local chain, signer and positive gas limit settings"
	uncheckedJournalMessage = "Sonic journal not checked at start; the first operation that journals reports why"
	unboundJournalFormat    = "the Sonic journal %s holds %d job records written before it was bound to a marketplace; the first marketplace that writes to it takes them: finish those jobs with their marketplace first"
)

// MarketplaceFactory selects the Sonic implementation at the composition root.
type MarketplaceFactory struct {
	// Profiles opts in to explicit, verified deployment selection.
	Profiles *chainprofile.AddressBook
}

var _ marketplace.Factoryx = MarketplaceFactory{}

func (factory MarketplaceFactory) Connect(ctx context.Context, connection marketplace.Connection, log zerolog.Logger) (marketplace.Runtimex, error) {
	var gas *big.Int
	var err error
	entry, err := factory.resolveProfile(connection)
	if err != nil {
		return nil, err
	}
	if factory.Profiles == nil {
		gas, err = models.ParseSonicAmount(connection.GasLimit)
	} else {
		display := sonicAssetDisplay(entry.Deployment.Ref.Network, entry.Profile.GasAsset, entry.Profile.Economics.MaxBits)
		amount, parseErr := display.Parse(connection.GasLimit)
		if parseErr != nil {
			return nil, parseErr
		}
		gas, _ = new(big.Int).SetString(amount.BaseUnits(), 10)
	}
	if err != nil || gas.Sign() <= 0 || connection.SignerEnv == "" {
		return nil, errors.New(runtimeSettingsError)
	}
	client, err := NewClient(ctx, Config{
		ChainID: connection.ChainID, Marketplace: connection.Marketplace, RPCEnv: connection.RPCEnv,
		SignerEnv: connection.SignerEnv, MaximumGasWei: gas, Log: log,
	})
	if err != nil {
		return nil, err
	}
	runtime := &runtimeClient{Client: client, profile: entry.Profile}
	if factory.Profiles != nil {
		if err := runtime.verifyMarketplaceProfile(ctx, entry); err != nil {
			client.Close()
			return nil, err
		}
		client.timing = entry.Profile.MiningTiming()
		runtime.discovery = newMarketplaceDiscovery(client, runtime.Deployment(), runtime.PaymentAsset())
	}
	return runtime, nil
}

// MiningTimingFor resolves the local address book without connecting to an
// endpoint. Connect resolves the same record and verifies it before using it.
func (factory MarketplaceFactory) MiningTimingFor(connection marketplace.Connection) (chainprofile.MiningTiming, error) {
	entry, err := factory.resolveProfile(connection)
	if err != nil {
		return chainprofile.MiningTiming{}, err
	}
	return entry.Profile.MiningTiming(), nil
}

func (factory MarketplaceFactory) resolveProfile(connection marketplace.Connection) (chainprofile.Entry, error) {
	legacy := chainprofile.LegacySonic()
	if factory.Profiles == nil {
		return chainprofile.Entry{Profile: legacy}, nil
	}
	market, err := parseAddress(connection.Marketplace)
	if err != nil {
		return chainprofile.Entry{}, err
	}
	deployment := marketplace.DeploymentRef{
		Network: marketplace.NetworkRef{Backend: chainprofile.Sonic, Token: strconv.FormatUint(connection.ChainID, 10)},
		Token:   market.Hex(),
	}
	entry, found := factory.Profiles.Lookup(deployment)
	if !found {
		return chainprofile.Entry{}, errors.New("Sonic marketplace is absent from the explicit address book")
	}
	if entry.Deployment.ProtocolVersion != verifiedLegacyProtocol || entry.Network.Finality != verifiedLegacyFinality {
		return chainprofile.Entry{}, errors.New("Sonic marketplace profile has an unsupported deployment or finality policy")
	}
	seed := entry.Profile.Seed
	if seed.Source != legacy.Seed.Source || seed.DelayBlocks != legacy.Seed.DelayBlocks ||
		seed.LookupBlocks != legacy.Seed.LookupBlocks || seed.Deadline != legacy.Seed.Deadline ||
		seed.ClaimWindow != legacy.Seed.ClaimWindow || seed.CommitWindow != legacy.Seed.CommitWindow ||
		seed.RevealWindow != legacy.Seed.RevealWindow || seed.AppealWindow != legacy.Seed.AppealWindow {
		return chainprofile.Entry{}, errors.New("Sonic marketplace profile does not match the legacy jury's timing")
	}
	// These client settings were not required by the original address book.
	// An omitted setting takes the registered protocol version's default.
	if entry.Profile.Timing.ReceiptPollInterval == 0 {
		entry.Profile.Timing.ReceiptPollInterval = legacy.Timing.ReceiptPollInterval
	}
	if entry.Profile.Timing.DutyLookbackBlocks == 0 {
		entry.Profile.Timing.DutyLookbackBlocks = legacy.Timing.DutyLookbackBlocks
	}
	if entry.Profile.Timing.DutyLookbackBlocks < legacy.Timing.DutyLookbackBlocks {
		return chainprofile.Entry{}, errors.New("Sonic marketplace profile shortens the legacy jury evidence lookback")
	}
	if entry.Profile.Timing.DiscoveryLookbackBlocks == 0 {
		entry.Profile.Timing.DiscoveryLookbackBlocks = legacy.Timing.DiscoveryLookbackBlocks
	}
	// The catalog declares a supported legacy version, whose checked code
	// defines one set of job windows for every verified legacy deployment.
	entry.Profile.JobTiming = legacy.JobTiming
	return entry, nil
}

func (MarketplaceFactory) CheckJournal(ctx context.Context, connection marketplace.Connection, log zerolog.Logger) error {
	unbound, err := CheckJournal(ctx, Config{ChainID: connection.ChainID, Marketplace: connection.Marketplace, SignerEnv: connection.SignerEnv})
	var refusal *ForeignJournalError
	if errors.As(err, &refusal) {
		return err
	}
	if err != nil {
		log.Debug().Err(err).Msg(uncheckedJournalMessage)
		return nil
	}
	if unbound.Records > 0 {
		log.Warn().Uint64("chainId", connection.ChainID).Str("signer", unbound.Signer.Hex()).
			Msgf(unboundJournalFormat, unbound.Dir, unbound.Records)
	}
	return nil
}

func (MarketplaceFactory) IsProposalValid(offer, name, key, account, signature string) bool {
	return IsValidProposal(offer, name, key, account, signature)
}

// runtimeClient keeps Sonic's receipt, journal and contract codecs behind the
// Git task port. Methods whose signatures already match the port reuse Client.
type runtimeClient struct {
	*Client
	profile   chainprofile.Profile
	discovery marketplace.Discoveryx
}

var _ marketplace.Runtimex = (*runtimeClient)(nil)

func (*runtimeClient) WithBudget(ctx context.Context, scope string, max *big.Int) context.Context {
	return WithBudget(ctx, scope, max)
}

type runtimeError struct{ cause, kind error }

func (err runtimeError) Error() string   { return err.cause.Error() }
func (err runtimeError) Unwrap() []error { return []error{err.cause, err.kind} }

func classifyRuntimeError(err error) error {
	switch {
	case errors.Is(err, ErrUnknownJob):
		return runtimeError{err, marketplace.ErrUnknownJob}
	case errors.Is(err, ErrRejectedEstimate):
		return runtimeError{err, marketplace.ErrRejectedEstimate}
	default:
		return err
	}
}
