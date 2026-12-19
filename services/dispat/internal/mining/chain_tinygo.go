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
