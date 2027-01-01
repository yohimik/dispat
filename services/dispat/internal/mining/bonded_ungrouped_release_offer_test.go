//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

var errObserveUngroupedBondedOpening = errors.New("observed ungrouped bonded job before any chain operation")

type observeUngroupedBondedOpening struct {
	Chainx
	opened []Work
}

func (c *observeUngroupedBondedOpening) Open(_ context.Context, work Work) (string, error) {
	c.opened = append(c.opened, work)
	return "", errObserveUngroupedBondedOpening
}

// The same test can run on rc.23 without adding or changing any product source.
func TestUngroupedBondedReleaseOfferKeepsLegacyBytes(t *testing.T) {
	repo, _ := localMailbox(t)
	t.Setenv("GIT_AUTHOR_DATE", "@1700000000 +0000")
	t.Setenv("GIT_COMMITTER_DATE", "@1700000000 +0000")
	ctx := t.Context()
	image := "fixture.invalid/image@sha256:" + strings.Repeat("a", 64)
	declaration := fmt.Sprintf(`{"scripts":{"build":["printf first","printf second"]},"runtime":{"type":"docker","image":%q}}`, image)
	require.NoError(t, os.WriteFile(filepath.Join(repo.dir, "dispat.json"), []byte(declaration), 0o600))
	_, err := repo.git(ctx, nil, "add", "--", "dispat.json")
	require.NoError(t, err)
	_, err = repo.git(ctx, nil, "commit", "-qm", "fixture")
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
	session.run = "fixture-release"
	manifest := "fixture.invalid/image@sha256:" + strings.Repeat("b", 64)
	session.images.Store(image, func() (imagePins, error) { return imagePins{image, manifest}, nil })
	task := Task{Name: "fixture:build", Dir: repo.dir, Commands: []string{"printf first", "printf second"},
		Runtime:  &models.Runtime{Type: models.RuntimeDocker, Image: image},
		Listings: []string{"DISPAT_PACKAGE=fixture", "DISPAT_STAGE=build"}, Outputs: []string{"dist"}}
	require.ErrorIs(t, session.Execute(ctx, task), errObserveUngroupedBondedOpening)
	require.Len(t, chain.opened, 1)
	work := chain.opened[0]
	require.True(t, work.Terms.IsBonded)
	require.Equal(t, []string{"printf first", "printf second"}, work.Commands)
	require.Empty(t, work.Listings)
	require.Equal(t, int64(1700000000), work.SourceDateEpoch)
	require.Equal(t, 1, work.Count)
	require.Zero(t, work.Index)
	f1RequireLegacyBondedBytes(t, work)

	// Freeze only the values the posting path reasonably changes on each run.
	// The commands, source, image, policies and selected offer shape are actual output.
	// Verify the actual posting platform, then compare the amd64 fixture on every host.
	require.Equal(t, script.MinerPlatform, work.Platform)
	work.Platform = "linux/amd64"
	work.ID = "fixture-partition"
	work.Recipient = [32]byte{1, 2, 3}
	work.ExpiresAt = 1700600000
	encoded := f1RequireLegacyBondedBytes(t, work)
	t.Logf("legacy-bonded-offer-sha256=%x", sha256.Sum256(encoded))
	require.Equal(t, "51e50a8e6144a54de17b621d272f0df9e27205584ea95cd94c4b2232c76ba027",
		fmt.Sprintf("%x", sha256.Sum256(encoded)))
}

func f1RequireLegacyBondedBytes(t *testing.T, work Work) []byte {
	t.Helper()
	location, err := offerLocation(work)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(location, offerLocationPrefix))
	encoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(location, offerLocationPrefix))
	require.NoError(t, err)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &fields))
	for _, forbidden := range []string{"Work", "work", "version", "Listings", "beforeSpans", "commandSpans", "afterSpans"} {
		require.NotContains(t, fields, forbidden)
	}
	var decoded Work
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Equal(t, work.Commands, decoded.Commands)
	require.Equal(t, work.Terms, decoded.Terms)
	spec, err := jobSpec(work)
	require.NoError(t, err)
	require.True(t, spec.Bonded)
	require.Equal(t, sha256.Sum256(encoded), spec.Recipe)
	return encoded
}
