// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"errors"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

var legacyMiningTiming = legacyProfile.MiningTiming()

// The optional views avoid requiring timing methods on the existing marketplace
// ports. Only a connected runtime supplies policy for live chain observations.
type miningTimingx interface {
	MiningTiming() chainprofile.MiningTiming
}

type miningTimingFactoryx interface {
	MiningTimingFor(marketapi.Connection) (chainprofile.MiningTiming, error)
}

func miningTimingOf(backend any) chainprofile.MiningTiming {
	if source, ok := backend.(miningTimingx); ok {
		return source.MiningTiming()
	}
	return legacyMiningTiming
}

func networkConnection(config models.SonicConfig, limit string) marketapi.Connection {
	return marketapi.Connection{
		ChainID: config.ChainID, Marketplace: config.Marketplace, RPCEnv: config.RPCEnv,
		SignerEnv: config.SignerEnv, GasLimit: limit,
	}
}

func (s *Session) postingTiming(cfg *models.MarketplaceConfig) (chainprofile.MiningTiming, error) {
	// Repository overrides of the prepared config preserve its network.
	// Use a single local resolution across every partition and task.
	s.timingOnce.Do(func() {
		if source, ok := s.factory.(miningTimingFactoryx); ok && cfg != nil && cfg.Sonic != nil && cfg.Rewards != nil {
			s.plannedTiming, s.timingErr = source.MiningTimingFor(networkConnection(*cfg.Sonic, cfg.Rewards.MaximumGasPerRun))
			return
		}
		s.plannedTiming = legacyMiningTiming
	})
	return s.plannedTiming, s.timingErr
}

func (s *Session) checkPostingTiming() error {
	planned, err := s.postingTiming(s.cfg)
	if err != nil {
		return err
	}
	if planned != miningTimingOf(s.chain) {
		return errors.New("marketplace timing differs from offer preparation")
	}
	return nil
}
