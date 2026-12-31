// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func TestFlowGroupPlacementReportsTheAuthoredKeyOnce(t *testing.T) {
	for _, row := range []struct {
		name, key, target, want string
	}{
		{"typo", "before", "biuld", `flow.checks.before names "biuld"`},
		{"self", "after", "checks", `flow.checks.after names "checks"`},
		{"shared members", "before", "audits", `flow.checks.before names "audits"`},
	} {
		t.Run(row.name, func(t *testing.T) {
			pkgs, err := loadRawFlow(t, map[string]any{
				"build": "build", "unit": "check", "lint": "lint",
				"checks": map[string]any{"group": []string{"unit", "lint"}, row.key: row.target},
				"audits": map[string]any{"group": []string{"lint", "unit"}},
			})
			require.NoError(t, err)
			err = CheckStageGraphs(pkgs)
			var refused *StageGraphError
			require.ErrorAs(t, err, &refused)
			require.Equal(t, model.CodeStageUnknown, refused.DiagnosticCode())
			require.Equal(t, "execution-configuration", refused.DiagnosticCategory())
			require.Len(t, refused.Diagnostics, 2)
			for i, member := range []string{"lint", "unit"} {
				diagnostic := refused.Diagnostics[i]
				want := row.target
				if row.name != "typo" {
					want = member
				}
				require.Equal(t, member, diagnostic.Stage)
				require.Equal(t, []string{want}, diagnostic.Names)
			}
			require.Equal(t, 1, strings.Count(err.Error(), row.want), err.Error())
			require.NotContains(t, err.Error(), "flow.unit.")
			require.NotContains(t, err.Error(), "flow.lint.")
		})
	}
}

func TestFlowGroupPlacementPreservesIndependentDeclarations(t *testing.T) {
	pkgs, err := loadRawFlow(t, map[string]any{
		"build": "build", "unit": "check", "scan": "check",
		"lint":   map[string]any{"after": "missing", "parallel": "checks"},
		"checks": map[string]any{"group": []string{"unit", "lint"}, "before": []string{"missing", "missing"}},
		"audits": map[string]any{"group": []string{"lint", "scan"}, "after": "missing"},
	})
	require.NoError(t, err)
	err = CheckStageGraphs(pkgs)
	require.Error(t, err)
	for _, want := range []string{
		`flow.lint.after names "missing"`, `flow.lint.parallel names "checks"`,
		`flow.checks.before names "missing"`, `flow.audits.after names "missing"`,
	} {
		require.Equal(t, 1, strings.Count(err.Error(), want), err.Error())
	}
	require.NotContains(t, err.Error(), "flow.lint.before")
	require.NotContains(t, err.Error(), "flow.scan.after")
	require.NotContains(t, err.Error(), "flow.unit.before")
}

func TestFlowGroupPlacementIsReportedForEachPackage(t *testing.T) {
	const document = `{
	  "scripts":{"work":"echo working"},
	  "spaces":{"libs":{"path":"pkgs","flow":{
	    "build":"work","lint":"work","unit":"work",
	    "checks":{"group":["lint","unit"],"after":"missing"}
	  }}}
	}`
	pkgs, err := discoverPackages(t, writeRawFile(t, document, "pkgs/core", "pkgs/other"))
	require.NoError(t, err)
	err = CheckStageGraphs(pkgs)
	require.Error(t, err)
	require.Equal(t, 2, strings.Count(err.Error(), `flow.checks.after names "missing"`), err.Error())
	require.Contains(t, err.Error(), `package "core": flow.checks.after`)
	require.Contains(t, err.Error(), `package "other": flow.checks.after`)
}
