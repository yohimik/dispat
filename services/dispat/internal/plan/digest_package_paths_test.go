// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func TestDigestCanonicalizesSetsAndCopiesOrderedRules(t *testing.T) {
	const (
		first = "alpha"
		last  = "zulu"
		file  = "manifest"
	)
	names := []string{last, first}
	sorted := []string{first, last}
	policy := &model.AutoVersion{
		Match: names, SyncLock: names,
		Only:    map[string]bool{last: true, first: true},
		Kinds:   map[model.DepKind]bool{model.KindPeerDependencies: true, model.KindDevDependencies: true, model.KindOptionalDependencies: false},
		Replace: []model.ReplaceRule{{Files: names, Find: first, Write: last}},
	}
	got := canonicalAutoVersion(policy)
	aliases := canonicalAliasFormats([]model.AliasTag{{Format: file, Channels: names, Force: true, Moving: true}})
	require.Equal(t, []string{last, first}, names)
	names[0] = file
	require.Equal(t, sorted, got.Only)
	require.Equal(t, []string{model.KindDevDependencies.String(), model.KindPeerDependencies.String()}, got.Kinds)
	require.Equal(t, []string{last, first}, got.Match)
	require.Equal(t, got.Match, got.SyncLock)
	require.Equal(t, []digestReplaceRule{{Files: got.Match, Find: first, Write: last}}, got.Replace)
	require.Equal(t, []digestAliasFormat{{Format: file, Channels: sorted, IsForced: true, IsMoving: true}}, aliases)
}
