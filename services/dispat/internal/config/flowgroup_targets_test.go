// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func TestFlowGroupTargetsResolveAfterInheritance(t *testing.T) {
	const rootConfig = `{
		"scripts":{"ok":"echo ok"},
		"flow":{
			"build":"ok", "start":{"before":"inputs"},
			"fetch":"ok", "scan":"ok", "lint":"ok", "unit":"ok", "docs":"ok", "pack":"ok",
			"inputs":{"group":["scan","fetch"]},
			"checks":{"group":["unit","lint"],"after":"inputs"},
			"reports":{"group":["pack","docs"]}
		},
		"spaces":{"libs":{"path":"pkgs","flow":{
			"checks":{"group":["unit","lint"],"after":"inputs","before":"reports"}
		}}},
		"packages":{"core":{"flow":{"review":{"after":"reports"}}}}
	}`
	for _, fixture := range []struct {
		name string
		body string
	}{
		{"dispat.json", `{"flow":{"fetch":{"after":"version"},"inputs":{"group":["fetch","build"]},"finish":{"after":["reports","lint"]}}}`},
		{"dispat.yaml", `flow:
  fetch: {after: version}
  inputs: {group: [fetch, build]}
  finish: {after: [reports, lint]}
`},
		{"dispat.toml", `[flow.fetch]
after = "version"
[flow.inputs]
group = ["fetch", "build"]
[flow.finish]
after = ["reports", "lint"]
`},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			root := writeRawFile(t, rootConfig, "pkgs/core", "pkgs/other")
			writeSpaceRaw(t, root, "pkgs", map[string]any{
				"flow": map[string]any{"summary": map[string]any{"after": "checks"}},
			})
			path := filepath.Join(root, "pkgs/core", fixture.name)
			require.NoError(t, os.WriteFile(path, []byte(fixture.body), 0o600))
			pkgs, err := discoverPackages(t, root)
			require.NoError(t, err)
			require.NoError(t, CheckStageGraphs(pkgs))
			core := coreOf(t, pkgs).StageGraph
			other := packagesByName(pkgs)["other"].Space.StageGraph
			for _, name := range []string{"inputs", "checks", "reports"} {
				require.False(t, core.IsNode(name))
			}
			require.Equal(t, []string{"version", "start"}, core.Predecessors("build"))
			require.Equal(t, []string{"version", "start"}, core.Predecessors("fetch"))
			for _, name := range []string{"unit", "lint"} {
				require.Equal(t, []string{"version", "build", "fetch"}, core.Predecessors(name))
				require.Equal(t, []string{"version", "fetch", "scan"}, other.Predecessors(name))
			}
			for _, name := range []string{"docs", "pack"} {
				require.Equal(t, []string{"version", "build", "lint", "unit"}, core.Predecessors(name))
			}
			require.Equal(t, []string{"version", "docs", "lint", "pack"}, core.Predecessors("finish"))
			require.Equal(t, []string{"version", "lint", "unit"}, core.Predecessors("summary"))
			require.Equal(t, []string{"version", "docs", "pack"}, core.Predecessors("review"))
			require.False(t, other.IsNode("review"))
			require.False(t, other.IsNode("finish"))
		})
	}
}

func TestFlowGroupTargetsDropAbsentBuiltIns(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		flow := map[string]any{
			"build":    "build",
			"optional": map[string]any{"group": []string{"test", "publish"}},
			"checks":   map[string]any{"group": []string{"lint", "scan"}, "after": "optional"},
			"lint":     "lint",
			"scan":     "check",
			"report":   map[string]any{"after": "optional"},
		}
		want := []string{"version", "build"}
		if enabled {
			flow["test"] = "check"
			want = []string{"version", "test"}
		}
		pkgs, err := loadRawFlow(t, flow)
		require.NoError(t, err)
		require.NoError(t, CheckStageGraphs(pkgs))
		graph := coreOf(t, pkgs).StageGraph
		for _, stage := range []string{"lint", "scan", "report"} {
			require.Equal(t, want, graph.Predecessors(stage), "test enabled %t, stage %s", enabled, stage)
		}
		require.Equal(t, enabled, graph.IsNode("test"))
		require.False(t, graph.IsNode("publish"))
	}
}

func TestFlowGroupTargetsUseOrdinaryStageChecks(t *testing.T) {
	for _, row := range []struct {
		name  string
		key   string
		value map[string]any
		code  string
		want  string
	}{
		{"unknown", "checks", map[string]any{"group": []string{"scan", "lint"}, "after": "missing"},
			model.CodeStageUnknown, `flow.lint.after names "missing"`},
		{"parallel", "docs", map[string]any{"parallel": "checks"},
			model.CodeStageUnknown, `flow.docs.parallel names "checks"`},
		{"self", "checks", map[string]any{"group": []string{"scan", "lint"}, "before": "checks"},
			model.CodeStageUnknown, "flow.scan.before names the stage itself"},
		{"member", "lint", map[string]any{"after": "checks"},
			model.CodeStageUnknown, "flow.lint.after names the stage itself"},
		{"cycle", "docs", map[string]any{"after": "checks", "before": "checks"},
			model.CodeStageCycle, "docs, lint, scan lie on a cycle"},
		{"ordered pair", "docs", map[string]any{"after": "checks", "parallel": "scan"},
			model.CodeStageParallelRelated, "docs and scan as parallel"},
	} {
		t.Run(row.name, func(t *testing.T) {
			flow := map[string]any{
				"build": "build", "lint": "lint", "scan": "check",
				"checks": map[string]any{"group": []string{"scan", "lint"}},
			}
			flow[row.key] = row.value
			pkgs, err := loadRawFlow(t, flow)
			require.NoError(t, err)
			err = CheckStageGraphs(pkgs)
			require.ErrorContains(t, err, row.want)
			require.Equal(t, row.code, DiagnosticCode(err))
		})
	}
}
