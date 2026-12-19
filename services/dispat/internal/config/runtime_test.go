// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuntimeImageUsesTheRuntimeReferenceRule(t *testing.T) {
	digest := "@sha256:" + strings.Repeat("a", 64)
	for _, image := range []string{"node:24", "registry.example:5000/team/node:24" + digest, "moby/buildkit" + digest} {
		_, err := readRuntime(map[string]any{"image": image}, "runtime")
		require.NoError(t, err, image)
		_, err = readRuntime(map[string]any{"build": map[string]any{"image": image}}, "runtime")
		require.NoError(t, err, image)
	}
	for _, image := range []string{"-registry:5000/node:24", "-registry:5000/node" + digest, "node@sha256:bad", "https://registry/node", "Node"} {
		_, err := readRuntime(map[string]any{"image": image}, "runtime")
		require.ErrorContains(t, err, "runtime.image must name a Docker image", image)
		_, err = readRuntime(map[string]any{"build": map[string]any{"image": image}}, "runtime")
		require.ErrorContains(t, err, "runtime.image must name a Docker image", image)
	}
}
