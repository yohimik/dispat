// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package models

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompatibilityAccessorsFollowExplicitAndInheritedPolicy(t *testing.T) {
	const (
		channel = "beta"
		pattern = "*"
		field   = "package"
		event   = "release.started"
		unknown = "unknown-field"
	)
	enabled, disabled := true, false
	for _, v := range []*bool{nil, &enabled, &disabled} {
		git := &GitHubConfig{AllPackages: v, Draft: v}
		commit := &CommitConfig{Push: v != nil && *v, Force: v, Verify: v}
		alias := AliasTagConfig{Force: v}
		version := &AutoVersionConfig{WriteVersion: v}
		cfg := &File{UpdateCheck: v}
		require.Equal(t, git.IsAllPackagesEnabled(), git.AllPackagesEnabled())
		require.Equal(t, git.IsDraftEnabled(), git.DraftEnabled())
		require.Equal(t, commit.IsPushEnabled(), commit.PushEnabled())
		require.Equal(t, commit.IsVerifyEnabled(), commit.VerifyEnabled())
		require.Equal(t, commit.IsForceEnabled(), commit.ForceEnabled())
		require.Equal(t, version.IsWriteVersionEnabled(), version.WriteVersionEnabled())
		require.Equal(t, cfg.IsUpdateCheckEnabled(), cfg.UpdateCheckEnabled())
		require.Equal(t, alias.IsApplicableTo(channel), alias.AppliesTo(channel))
		for _, fallback := range []bool{false, true} {
			require.Equal(t, alias.IsForceEnabled(fallback), alias.ForceEnabled(fallback))
		}
	}
	for _, name := range []string{pattern, field, event, unknown} {
		require.Equal(t, IsKnownWebhookPattern(name), KnownWebhookPattern(name))
		require.Equal(t, IsKnownWebhookFormatField(name), KnownWebhookFormatField(name))
		require.Equal(t, IsWebhookEventAdmitted(name, event), MatchWebhookEvent(name, event))
	}
}
