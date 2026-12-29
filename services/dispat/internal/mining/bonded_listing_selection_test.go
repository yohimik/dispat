// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package mining

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

func TestBondedPreparationKeepsLegacyOfferWhenListingsAreAvailable(t *testing.T) {
	miningImageFixture(t)
	repo, _ := localMailbox(t)
	ctx := t.Context()
	command := "echo planned"
	image := "alpine@sha256:" + strings.Repeat("a", 64)
	config := "runtime: {type: docker, image: " + image + "}\nscripts: {verify: " + command + "}\n"
	require.NoError(t, os.WriteFile(filepath.Join(repo.dir, "dispat.yaml"), []byte(config), 0o600))
	for _, args := range [][]string{{"add", "dispat.yaml"}, {"commit", "-qm", "fixture"}, {"remote", "add", "origin", testMailboxURL}} {
		_, err := repo.git(ctx, nil, args...)
		require.NoError(t, err)
	}
	bonded := models.MarketplaceConfig{
		Enabled: true, Tasks: true, Releases: true, OpenMarket: true, Visibility: "public",
		Sonic:        &models.SonicConfig{},
		Verification: &models.Verification{RequiredMatches: 2, MaximumMiners: 2},
		Rewards:      &models.RewardConfig{PerTask: "5 S", MaximumPerRun: "72 S"},
		MinerKeys:    map[string]string{"builder": "test"},
	}
	task := Task{Name: "lib:verify", Dir: repo.dir, Commands: []string{command}, Outputs: []string{"dist"},
		Runtime: &models.Runtime{Type: models.RuntimeDocker, Image: image},
		Rule:    models.Mining{Timeout: "60s"}}
	listings := []string{"DISPAT_PACKAGE=lib", "DISPAT_STAGE=run:verify"}
	invalid := []string{"DISPAT_INTERNAL_WORKSPACE_OWNERS=not-a-listing"}

	for _, isRelease := range []bool{false, true} {
		session := NewSession(repo.dir, &models.ExecutionConfig{Decentralized: &bonded}, zerolog.Nop(), isRelease)
		legacy, err := session.prepare(ctx, task)
		require.NoError(t, err)
		require.True(t, legacy.Terms.IsBonded)
		require.Positive(t, legacy.SourceDateEpoch)
		legacy.ID = "0123456789abcdef0123456789abcdef"
		legacy.ExpiresAt = 12000
		wantBody, err := json.Marshal(legacy.offerBody())
		require.NoError(t, err)
		wantRecipe, err := jobSpec(legacy)
		require.NoError(t, err)
		wantLocation, err := offerLocation(legacy)
		require.NoError(t, err)
		require.Equal(t, legacy.ID+"/offer", legacy.offerRef())
		require.True(t, strings.HasPrefix(wantLocation, offerLocationPrefix))
		for _, values := range [][]string{listings, invalid} {
			withListings := task
			withListings.Listings = values
			prepared, err := session.prepare(ctx, withListings)
			require.NoError(t, err, "choose the bonded family before validating v2 listings")
			require.Nil(t, prepared.Listings)
			prepared.ID, prepared.ExpiresAt = legacy.ID, legacy.ExpiresAt
			actualBody, err := json.Marshal(prepared.offerBody())
			require.NoError(t, err)
			actualRecipe, err := jobSpec(prepared)
			require.NoError(t, err)
			actualLocation, err := offerLocation(prepared)
			require.NoError(t, err)
			require.Equal(t, legacy.offerRef(), prepared.offerRef())
			require.Equal(t, wantBody, actualBody)
			require.Equal(t, wantRecipe, actualRecipe)
			require.Equal(t, wantLocation, actualLocation)
		}
	}

	pinned := bonded
	pinned.Visibility = "private"
	free := pinned
	free.Sonic, free.Rewards = nil, nil
	for _, cfg := range []*models.MarketplaceConfig{&pinned, &free} {
		session := NewSession(repo.dir, &models.ExecutionConfig{Decentralized: cfg}, zerolog.Nop(), false)
		withListings := task
		withListings.Listings = listings
		prepared, err := session.prepare(ctx, withListings)
		require.NoError(t, err)
		require.False(t, prepared.Terms.IsBonded)
		require.Equal(t, listings, prepared.Listings)
		require.True(t, strings.HasSuffix(prepared.offerRef(), "/offer-v2"))
		withListings.Listings = invalid
		_, err = session.prepare(ctx, withListings)
		require.ErrorIs(t, err, errInvalidListings)
	}
}
