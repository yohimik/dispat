//go:build tinygo

package mining

import (
	"context"
	"errors"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
)

const unsupportedSonicError = "Sonic marketplace execution requires the standard Go build of dispat"

func OpenChain(context.Context, *models.MarketplaceConfig, zerolog.Logger) (Chainx, error) {
	return nil, errors.New(unsupportedSonicError)
}
func MinerChain(context.Context, *models.MinerConfig, zerolog.Logger) (Chainx, error) {
	return nil, errors.New(unsupportedSonicError)
}

func verifyProposal(proposal, string) bool { return false }

func verifyMinerHistory(context.Context, Chainx, string, int) error {
	return errors.New(unsupportedSonicError)
}

func resumeReveals(context.Context, *models.MinerConfig, zerolog.Logger) error { return nil }

func checkMinerJournal(context.Context, *models.MinerConfig, zerolog.Logger) error { return nil }

func checkJournal(context.Context, models.SonicConfig, zerolog.Logger) error { return nil }

func rememberBonded(context.Context, Chainx, Work) error { return errors.New(unsupportedSonicError) }

func rememberMirror(context.Context, Chainx, Work, string) error {
	return errors.New(unsupportedSonicError)
}

func rememberDelivery(context.Context, Chainx, *mailbox, Work, string, [32]byte, []byte) error {
	return errors.New(unsupportedSonicError)
}

func rememberPinnedDelivery(context.Context, Chainx, *mailbox, Work, string, [32]byte, []byte) error {
	return errors.New(unsupportedSonicError)
}

func forgetPinnedDelivery(context.Context, Chainx, Work) error {
	return errors.New(unsupportedSonicError)
}

func serveDuty(context.Context, *models.MinerConfig, minerCapacity, *settlingJobs, zerolog.Logger) error {
	return nil
}

func sampleReexecution(context.Context, Work) ([32]byte, error) {
	return [32]byte{}, errors.New(unsupportedSonicError)
}
