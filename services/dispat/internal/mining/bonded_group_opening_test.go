//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func TestBondedGroupedReleaseOfferCannotReachJobOpening(t *testing.T) {
	repo, _ := localMailbox(t)
	ctx := t.Context()
	image := "fixture.invalid/image@sha256:" + strings.Repeat("a", 64)
	config := fmt.Sprintf(`{"scripts":{"build":["printf first","printf second"]},"runtime":{"type":"docker","image":%q}}`, image)
	require.NoError(t, os.WriteFile(filepath.Join(repo.dir, "dispat.json"), []byte(config), 0o600))
	_, err := repo.git(ctx, nil, "add", "--", "dispat.json")
	require.NoError(t, err)
	_, err = repo.git(ctx, nil, "commit", "-qm", "grouped offer fixture")
	require.NoError(t, err)
	_, err = repo.git(ctx, nil, "remote", "add", "origin", repo.source)
	require.NoError(t, err)
	cfg := &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{
		Enabled: true, Releases: true, Visibility: "public", OpenMarket: true, Sonic: &models.SonicConfig{},
		Rewards:      &models.RewardConfig{PerTask: "5 S", MaximumPerRun: "1000 S"},
		Verification: &models.Verification{RequiredMatches: 2, MaximumMiners: 2},
	}}
	session := NewSession(repo.dir, cfg, zerolog.Nop(), true)
	require.NotNil(t, session)
	chain := &observeUngroupedBondedOpening{}
	session.once.Do(func() { session.key, session.chain = repo.private, chain })
	session.images.Store(image, func() (imagePins, error) { return imagePins{image, image}, nil })
	ordinary := Task{Name: "fixture:build", Dir: repo.dir, Commands: []string{"printf first", "printf second"},
		Runtime: &models.Runtime{Type: models.RuntimeDocker, Image: image}, Outputs: []string{"dist"},
		Rule: models.Mining{Placement: "miner"}, Listings: []string{"DISPAT_PACKAGE=fixture", "DISPAT_STAGE=build"}}
	grouped := ordinary
	grouped.Commands = nil
	grouped.Frame = &model.StageFrame{CommandSpans: []model.ScriptSpan{{Members: []model.ScriptMember{
		{Name: "first", Commands: []string{"printf first"}},
		{Name: "second", Commands: []string{"printf second"}},
	}}}}
	require.ErrorIs(t, session.Execute(ctx, grouped), errGroupedOfferVersion)
	require.Empty(t, chain.opened, "the chain's actual opening entry point was never called")

	require.ErrorIs(t, session.Execute(ctx, ordinary), errObserveUngroupedBondedOpening)
	require.Len(t, chain.opened, 1, "an otherwise equivalent flat task reaches the opening witness")
	require.True(t, chain.opened[0].Terms.IsBonded)
}
