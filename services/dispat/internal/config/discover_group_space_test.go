// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupedSpaceChecksItsOwnPublishPolicy(t *testing.T) {
	for _, row := range []struct {
		name      string
		directory string
		member    string
		policy    string
	}{
		{"empty", "pkgs", "scan", "orderKinds"},
		{"overridden", "pkgs/core", "scan", "blockingKinds"},
		{"empty with missing member", "pkgs", "local", "blockingKinds"},
		{"member supplied by override", "pkgs/core", "local", "orderKinds"},
		{"inherited", "pkgs/other", "scan", "orderKinds"},
	} {
		t.Run(row.name, func(t *testing.T) {
			space := map[string]any{
				"path":    "pkgs",
				"publish": map[string]any{row.policy: []string{"typo"}},
				"flow": map[string]any{
					"build": "ok", "lint": "ok", "scan": "ok",
					"checks": map[string]any{"group": []string{"lint", row.member}},
				},
			}
			root := writeRawRepo(t, map[string]any{
				"scripts": map[string]string{"ok": "echo ok"},
				"spaces":  map[string]any{"libs": space},
			}, row.directory)
			if row.directory == "pkgs/core" {
				writePackageRaw(t, root, row.directory, map[string]any{
					"publish": map[string]any{row.policy: []string{"dependencies"}},
					"flow":    map[string]string{"local": "ok"},
				})
			}
			_, err := discoverPackages(t, root)
			require.ErrorContains(t, err, `space "libs": publish.`+row.policy+`: unknown dependency kind "typo"`)
		})
	}
}

func TestGroupedSpaceResolvesMembersInEachPackage(t *testing.T) {
	const document = `{
		"scripts":{"ok":"echo ok"},
		"spaces":{"libs":{"path":"pkgs","flow":{
			"build":"ok", "lint":"localScript", "checks":{"group":["lint","local"]},
			"summary":{"after":"checks"}
		}}}
	}`
	t.Run("package supplies the stage and script", func(t *testing.T) {
		root := writeRawFile(t, document, "pkgs/core")
		writePackageRaw(t, root, "pkgs/core", map[string]any{
			"scripts": map[string]string{"localScript": "echo local"},
			"flow":    map[string]string{"local": "ok"},
		})
		pkgs, err := discoverPackages(t, root)
		require.NoError(t, err)
		require.NoError(t, CheckStageGraphs(pkgs))
		require.Equal(t, []string{"version", "lint", "local"}, coreOf(t, pkgs).StageGraph.Predecessors("summary"))
	})
	t.Run("empty space loads like a plain flow", func(t *testing.T) {
		const plain = `{
			"scripts":{"ok":"echo ok"},
			"spaces":{"libs":{"path":"pkgs","flow":{
				"build":"ok", "summary":{"after":"local"}
			}}}
		}`
		for name, raw := range map[string]string{"group": document, "plain": plain} {
			root := writeRawFile(t, raw, "pkgs")
			pkgs, err := discoverPackages(t, root)
			require.NoError(t, err, name)
			require.Empty(t, pkgs, name)
		}
	})
	t.Run("package with no override must resolve the member", func(t *testing.T) {
		root := writeRawFile(t, document, "pkgs/core")
		writeSpaceRaw(t, root, "pkgs", map[string]any{
			"scripts": map[string]string{"localScript": "echo local"},
		})
		_, err := discoverPackages(t, root)
		require.ErrorContains(t, err, `space "libs": package "core":`)
		require.ErrorContains(t, err, `checks.group: "local" is not an ordinary stage`)
	})
}
