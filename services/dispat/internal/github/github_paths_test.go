// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package github

import (
	"bytes"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestSkippedGitHubReleaseDistinguishesDisabledAndFilteredChannels(t *testing.T) {
	const (
		pkg     = "sample"
		channel = "beta"
		debug   = "debug"
		info    = "info"
	)
	var output bytes.Buffer
	log := zerolog.New(&output)
	rel := &plan.Release{Pkg: &model.Package{Name: pkg}, Channel: channel}
	LogSkip(log, model.GitHubSpec{}, rel)
	require.Contains(t, output.String(), debug)
	require.Contains(t, output.String(), pkg)
	output.Reset()
	LogSkip(log, model.GitHubSpec{Enabled: true}, rel)
	require.Contains(t, output.String(), info)
	require.Contains(t, output.String(), channel)
	require.Contains(t, output.String(), pkg)
}

func TestInvalidGitHubRequestFailsBeforeTransport(t *testing.T) {
	const badURL = "://"
	const reason = "github:"
	const attempt = 1
	data, status, retry, err := new(Releaser).once(t.Context(), apiCall{URL: badURL}, attempt)
	require.ErrorContains(t, err, reason)
	require.Empty(t, data)
	require.Zero(t, status)
	require.Zero(t, retry)
}
