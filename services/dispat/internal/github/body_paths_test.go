// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package github

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestReleaseNotesCutAtRuneBoundariesAndNeverLinkOutsideTheCheckout(t *testing.T) {
	const (
		prefix  = "β🌍"
		suffix  = "x"
		runes   = 2
		tag     = "api-v1"
		owner   = "team"
		repo    = "app"
		source  = "checkout"
		outside = "outside"
	)
	require.Equal(t, len(prefix), runeOffset(prefix+suffix, runes))
	require.Equal(t, len(prefix), runeOffset(prefix, runes+1))
	base := t.TempDir()
	r := new(Releaser)
	r.Root = filepath.Join(base, source)
	rel := &plan.Release{Pkg: &model.Package{Dir: filepath.Join(base, outside)}}
	line := r.continuationLine(rel, tag)
	require.Contains(t, line, tag)
	require.NotContains(t, line, outside)
	r.Owner, r.Repo, r.APIURL = owner, repo, DefaultAPIURL
	line = r.continuationLine(rel, tag)
	require.Contains(t, line, "/tree/"+tag)
	require.NotContains(t, line, outside)
}
