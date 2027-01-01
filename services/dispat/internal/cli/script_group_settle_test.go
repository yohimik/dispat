// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupSettleFlagScopeAndHelp(t *testing.T) {
	root := t.TempDir()
	for _, command := range []string{"run", "exec"} {
		t.Run(command, func(t *testing.T) {
			var out, logs bytes.Buffer
			require.Zero(t, Run([]string{command, "--help"}, &out, &logs))
			require.Contains(t, out.String()+logs.String(), "--settle")
			for _, mode := range []string{"all", "any", "race", "ANY", "first", ""} {
				logs.Reset()
				code := Run([]string{command, "test", "--root", root, "--settle=" + mode}, &out, &logs)
				if mode == "all" || mode == "any" || mode == "race" {
					require.Equal(t, 1, code, "missing config after valid flags, %s", logs.String())
				} else {
					require.Equal(t, 2, code, logs.String())
					require.Contains(t, logs.String(), "--settle")
				}
			}
			require.Equal(t, 1, Run([]string{command, "test", "--root", root, "--", "--settle=bad"}, &out, &logs))
		})
	}
	var out, logs bytes.Buffer
	require.Equal(t, 2, Run([]string{"status", "--root", root, "--settle=any"}, &out, &logs))
	require.Contains(t, logs.String(), "--settle")
}

func TestScriptGroupSettleExecFlagOverridesOnlyGroups(t *testing.T) {
	root := t.TempDir()
	// Pin one slot so the first declaration always decides race. The two-slot
	// completion and handler cases use latches in the application suite.
	const cfg = `{"concurrency":1,"spaces":{"libs":{"path":"packages","flow":{"build":"second"}}},"scripts":{"first":"exit 7","second":"exit 0","probe":{"group":["first","second"],"settle":"any"}}}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), []byte(cfg), 0600))
	for _, tc := range []struct {
		script, flag string
		code         int
	}{
		{"probe", "", 0}, {"probe", "all", 7}, {"probe", "race", 7}, {"probe", "any", 0}, {"first", "any", 7},
	} {
		var out, logs bytes.Buffer
		args := []string{"exec", tc.script, "--root", root}
		if tc.flag != "" {
			args = append(args, "--settle", tc.flag)
		}
		got := Run(args, &out, &logs)
		require.Equal(t, tc.code, got, "%v: %s", args, logs.String())
	}
}
