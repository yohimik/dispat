// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package script

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMinerListingValuesDoNotRelaxDockerEnvironmentGuards(t *testing.T) {
	listings, err := NewMinerListings([]string{
		"DISPAT_FEATURES=first\nsecond",
		"DISPAT_WORKSPACE_PRIVATE_KEY_NAME=private-key",
	})
	require.NoError(t, err)
	runtime := &DockerRuntime{limits: &MinerLimits{}}
	runtime.SetMinerListings(listings)
	t.Setenv("DISPAT_WORKSPACE_PRIVATE_KEY_NAME", "must not use the host value")
	t.Setenv("DISPAT_CONFIGURED_SECRET", "must stay in the host")

	got, err := runtime.environment([]string{"DISPAT_ASSIGNMENT_ID=fixture"})
	require.NoError(t, err)
	require.Equal(t, []dockerVariable{
		{name: "DISPAT_ASSIGNMENT_ID", value: "fixture"},
		{name: "DISPAT_WORKSPACE_PRIVATE_KEY_NAME", value: "private-key"},
	}, got.file)
	require.Equal(t, []string{"DISPAT_FEATURES=first\nsecond"}, got.client)
	for _, entry := range []string{
		"DISPAT_CONFIGURED_SECRET=secret",
		"DISPAT_WORKSPACE_PRIVATE_KEY_NAME=external",
		"DISPAT_FEATURES=external",
	} {
		_, err := runtime.environment([]string{entry})
		require.Error(t, err)
	}
	_, err = NewMinerListings([]string{"DISPAT_CONFIGURED_SECRET=secret"})
	require.Error(t, err)
}
