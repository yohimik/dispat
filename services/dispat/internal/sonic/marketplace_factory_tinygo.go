// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build tinygo

package sonic

import (
	"context"
	"errors"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type MarketplaceFactory struct{}

func (MarketplaceFactory) Connect(context.Context, marketplace.Connection, zerolog.Logger) (marketplace.Runtimex, error) {
	return nil, errors.New("Sonic marketplace execution requires the standard Go build of dispat")
}

func (MarketplaceFactory) CheckJournal(context.Context, marketplace.Connection, zerolog.Logger) error {
	return nil
}

func (MarketplaceFactory) IsProposalValid(string, string, string, string, string) bool { return false }
