// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupReaderKeepsScriptAndFlowNamesIndependent(t *testing.T) {
	for _, fixture := range []struct{ format, document string }{
		{"json", `{
			"scripts":{"checks":{"group":["test:unit","lint"]},"test:unit":["prepare","check"],"lint":"lint command"},
			"run":{"beforeAll":"CHECKS"},
			"spaces":{"libs":{"path":"pkgs","flow":{"build":"lint","alpha":"lint","beta":"lint",
				"checks":{"group":["alpha","beta"]},"beforeBuild":"checks"}}}
		}`},
		{"yaml", `scripts:
  checks: {group: ["test:unit", lint]}
  test:unit: [prepare, check]
  lint: lint command
run: {beforeAll: CHECKS}
spaces:
  libs:
    path: pkgs
    flow:
      build: lint
      alpha: lint
      beta: lint
      checks: {group: [alpha, beta]}
      beforeBuild: checks
`},
		{"toml", `[scripts]
"test:unit" = ["prepare", "check"]
lint = "lint command"
[scripts.checks]
group = ["test:unit", "lint"]
[run]
beforeAll = "CHECKS"
[spaces.libs]
path = "pkgs"
[spaces.libs.flow]
build = "lint"
alpha = "lint"
beta = "lint"
checks = { group = ["alpha", "beta"] }
beforeBuild = "checks"
`},
	} {
		t.Run(fixture.format, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "pkgs", "core"), 0o755))
			path := filepath.Join(root, "dispat."+fixture.format)
			require.NoError(t, os.WriteFile(path, []byte(fixture.document), 0o644))
			cfg, err := Load(path, nil)
			require.NoError(t, err)
			want := []string{"prepare", "check", "lint command"}
			require.Equal(t, want, cfg.Commands(cfg.Run.BeforeAll))
			require.Equal(t, []string{"alpha", "beta"}, cfg.Spaces["libs"].Flow.Groups["checks"].Members)
			packages, _, _, err := DiscoverPackages(cfg, root)
			require.NoError(t, err)
			require.Len(t, packages, 1)
			require.Equal(t, want, packages[0].Space.BeforeBuildScript)
		})
	}
}

func TestScriptGroupLayeredReplacement(t *testing.T) {
	root := writeRawFile(t, `{
		"scripts":{"checks":{"group":["top","leaf"]},"top":"root","leaf":"root leaf","build":"make"},
		"flow":{"build":"build","beforeBuild":"checks"},
		"autoVersion":{"syncLock":"checks"},
		"spaces":{
			"plain":{"path":"other"},
			"libs":{"path":"libs","scripts":{"CHECKS":"space command"},
				"packages":{"middle":{"scripts":{"Checks":{"group":["leaf","top"]}}}}}
		},
		"packages":{"first":{"scripts":{"CHECKS":"root package"}},"middle":{"scripts":{"checks":"old"}}}
	}`, "other/base", "libs/first", "libs/middle", "libs/third", "libs/fourth", "libs/sibling", "libs/second")
	space := `{
		"scripts":{"Checks":{"group":["leaf","second"],"settle":"all"},"leaf":"space leaf","second":"space second"},
		"packages":{
			"third":{"scripts":{"CHECKS":"folder package"}},
			"fourth":{"scripts":{"checks":"replaced"}}
		}
	}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "libs", "dispat.json"), []byte(space), 0o644))
	packageFile := `{"scripts":{"cHeCkS":{"group":["second","LEAF"]},"Leaf":["package start","package end"]}}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "libs", "fourth", "dispat.json"), []byte(packageFile), 0o644))
	packages, err := discoverPackages(t, root)
	require.NoError(t, err)
	byName := packagesByName(packages)
	require.Len(t, byName, 7)
	for name, ordered := range map[string][]string{
		"base":    {"root", "root leaf"},
		"first":   {"root package"},
		"middle":  {"space leaf", "root"},
		"third":   {"folder package"},
		"fourth":  {"space second", "package start", "package end"},
		"sibling": {"space leaf", "space second"},
		"second":  {"space leaf", "space second"},
	} {
		require.Contains(t, byName, name)
		space := byName[name].Space
		require.Equal(t, ordered, space.BeforeBuildScript, name)
		require.NotNil(t, space.AutoVersion)
		require.Equal(t, ordered, space.AutoVersion.SyncLock, name)
	}
	require.Same(t, byName["sibling"].Space, byName["second"].Space)
}

func TestScriptGroupMemberLookupUsesEffectivePackage(t *testing.T) {
	const source = `{
		"scripts":{"build":"make","checks":{"group":["unit","build"]}},
		"spaces":{"libs":{"path":"pkgs","flow":{"build":"build","beforeBuild":"checks"}}},
		"packages":{"core":{"scripts":{"unit":"core unit"}}}
	}`
	t.Run("provided only by package", func(t *testing.T) {
		packages, err := discoverPackages(t, writeRawFile(t, source, "pkgs/core"))
		require.NoError(t, err)
		require.Len(t, packages, 1)
		require.Equal(t, []string{"core unit", "make"}, packages[0].Space.BeforeBuildScript)
	})
	t.Run("unresolved in sibling", func(t *testing.T) {
		_, err := discoverPackages(t, writeRawFile(t, source, "pkgs/core", "pkgs/missing"))
		require.ErrorContains(t, err, `package "missing"`)
		require.ErrorContains(t, err, `references unknown script "unit"`)
		require.ErrorContains(t, err, "checks")
	})
	t.Run("nested after merge", func(t *testing.T) {
		root := writeRawFile(t, source, "pkgs/core")
		writePackageRaw(t, root, "pkgs/core", map[string]any{
			"scripts": map[string]any{"UNIT": map[string]any{"group": []string{"lint", "build"}}, "lint": "echo lint"},
		})
		_, err := discoverPackages(t, root)
		require.ErrorContains(t, err, `package "core"`)
		require.ErrorContains(t, err, `"unit" is not an ordinary script of this package`)
	})
	t.Run("root hook cannot borrow package member", func(t *testing.T) {
		root := writeRawFile(t, `{
			"scripts":{"checks":{"group":["unit","build"]},"build":"make"},
			"run":{"beforeAll":"checks"},
			"spaces":{"libs":{"path":"pkgs","scripts":{"unit":"space unit"},"flow":{"build":"build"}}}
		}`, "pkgs/core")
		_, err := Load(filepath.Join(root, "dispat.json"), nil)
		require.ErrorContains(t, err, `references unknown script "unit"`)
		require.ErrorContains(t, err, "no top-level scripts entry")
	})
}

func TestScriptGroupRejectsStagePlacementKeys(t *testing.T) {
	for _, test := range []struct {
		name, placement, key string
	}{
		{"external release stages", `"before":"build","after":"publish"`, "after"},
		{"missing target", `"after":"absent"`, "after"},
		{"another group sharing a member", `"after":"audits"`, "after"},
		{"own group", `"before":"CHECKS"`, "before"},
		{"member before", `"before":"LiNt"`, "before"},
		{"member after", `"after":["publish","unit"]`, "after"},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := `{
				"scripts":{"unit":"echo unit","lint":"echo lint","package":"echo publish",
					"audits":{"group":["lint","package"]},"checks":{"group":["UNIT","lint"],` + test.placement + `}},
				"spaces":{"libs":{"path":"pkgs","flow":{"build":"checks","publish":"package"}}}
			}`
			_, err := Load(writeConfigFile(t, "dispat.json", source), nil)
			require.ErrorContains(t, err, "scripts.checks."+test.key)
			require.ErrorContains(t, err, `unknown key "`+test.key+`"`)
			require.ErrorContains(t, err, "group and settle")
		})
	}

	pkgs, err := discoverPackages(t, writeRawFile(t, `{
		"scripts":{"unit":"echo unit","lint":"echo lint","package":"echo publish",
			"audits":{"group":["lint","package"]},"checks":{"group":["UNIT","lint"]}},
		"spaces":{"libs":{"path":"pkgs","flow":{"build":"checks","publish":"package"}}}
	}`, "pkgs/core"))
	require.NoError(t, err)
	require.NoError(t, CheckStageGraphs(pkgs))
	graph := coreOf(t, pkgs).StageGraph
	require.Equal(t, []string{"version", "build", "publish"}, graph.Stages())
	require.True(t, graph.IsBefore("build", "publish"))
}

func TestScriptGroupEmptySpaceDefersMemberLookup(t *testing.T) {
	const source = `{
		"scripts":{"checks":{"group":["packageOnly","lint"]},"lint":"make lint"},
		"spaces":{"libs":{"path":"pkgs","flow":{"build":"checks"}}}
	}`
	root := writeRawFile(t, source, "pkgs")
	packages, err := discoverPackages(t, root)
	require.NoError(t, err)
	require.Empty(t, packages)
}
