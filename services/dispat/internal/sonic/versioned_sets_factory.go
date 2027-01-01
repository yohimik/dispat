// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"errors"
	"fmt"
	"github.com/ethereum/go-ethereum/common"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

// versionedSetVerificationFactory is confined to private verification. Its
// inherited runtime methods remain the ordinary released Sonic methods.
type versionedSetVerificationFactory struct {
	MarketplaceFactory
	catalog  *versionedSetCatalog
	reader   bondedDeploymentReaderV1
	selector setSelector
	state    *setSelectionState
	log      zerolog.Logger
}

var _ marketplace.Factoryx = versionedSetVerificationFactory{}
var _ marketplace.VersionedDeploymentVerifierx = versionedSetVerificationFactory{}

func (f versionedSetVerificationFactory) VerifyVersionedDeployment(ctx context.Context) ([]marketplace.DeploymentCheck, error) {
	if f.catalog == nil {
		return nil, errors.New("Sonic versioned verification requires an injected catalog")
	}
	selected, checkpoint, err := f.catalog.verifySet(ctx, f.reader, f.selector)
	if err != nil {
		return nil, err
	}
	if f.selector.version == 0 && f.selector.address == (common.Address{}) {
		if change, notify := f.state.record(setSelectionKey{selected.setNetwork, selected.Asset.Address}, selected.version); notify {
			f.log.Info().Str("network", selected.ChainID).Str("genesis", selected.GenesisHash.Hex()).Str("asset", selected.Asset.Kind).
				Uint64("previousSetVersion", change.previous).Uint64("setVersion", change.current).Msg("verified Sonic contract set changed")
		}
	}
	return []marketplace.DeploymentCheck{{
		Name:     fmt.Sprintf("Sonic set v%d at %s (verified at block %d, %s)", selected.version, selected.market(), checkpoint.BlockNumber, checkpoint.BlockHash),
		Expected: selected.ArtifactID,
		Found:    selected.ArtifactID,
		IsPassed: true,
	}}, nil
}
