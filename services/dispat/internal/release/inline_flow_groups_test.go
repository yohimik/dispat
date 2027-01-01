// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func inlineFlowRuntimePlan(t *testing.T, document string, scripts map[string]string, names ...string) *plan.Plan {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		require.NoError(t, os.MkdirAll(filepath.Join(root, "pkgs", name), 0o755))
	}
	var raw map[string]any
	require.NoError(t, json.Unmarshal([]byte(document), &raw))
	raw["scripts"] = scripts
	data, err := json.Marshal(raw)
	require.NoError(t, err)
	configPath := filepath.Join(root, "dispat.json")
	require.NoError(t, os.WriteFile(configPath, data, 0o644))
	file, err := config.Load(configPath, nil)
	require.NoError(t, err)
	packages, _, _, err := config.DiscoverPackages(file, root)
	require.NoError(t, err)
	require.Len(t, packages, len(names))
	p := &plan.Plan{Order: names, Releases: map[string]*plan.Release{}, Providers: map[string][]string{}}
	for _, pkg := range packages {
		p.Releases[pkg.Name] = &plan.Release{
			Pkg: pkg, Current: ccme.Version{Major: 1}, Next: ccme.Version{Major: 1, Patch: 1},
			OwnBump: ccme.BumpPatch, Bump: ccme.BumpPatch, NewWork: true,
		}
	}
	return p
}

func TestInlineLoginRunsOnceAndBothPublishesWait(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events")
	p := inlineFlowRuntimePlan(t, `{"spaces":{"libs":{"path":"pkgs","flow":{
		"login":{"group":["prepare","verify"],"settle":"all"},"publish":"push"}}}}`, map[string]string{
		"prepare": fmt.Sprintf(`printf 'prepare\n' >> %q; echo ready > login-state`, logPath),
		// Members start together, so verify waits for what prepare writes
		// rather than assuming it is already there.
		"verify": fmt.Sprintf(`i=0; until test "$(cat login-state 2>/dev/null)" = ready; do `+
			`i=$((i+1)); test "$i" -lt 500 || exit 1; sleep 0.01; done; printf 'verify\n' >> %q`, logPath),
		"push": fmt.Sprintf(`printf 'publish\n' >> %q`, logPath),
	}, "a", "b")
	e := newExecutor(execSpec{Build: 2, Publish: 2})
	e.Runner = &script.ShellRunner{}
	results := e.Run(t.Context(), p)
	for _, name := range p.Order {
		require.Equal(t, StatusPublished, results[name].Status, "%s: %v", name, results[name].Err)
	}
	data, err := os.ReadFile(logPath)
	require.NoError(t, err)
	require.Equal(t, []string{"prepare", "verify", "publish", "publish"}, strings.Fields(string(data)))
}

func TestInlinePublishAdoptsAfterQueuedUpload(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events")
	registry := filepath.Join(t.TempDir(), "registry")
	p := inlineFlowRuntimePlan(t, `{"spaces":{"libs":{"path":"pkgs","flow":{
		"publish":{"group":["primary","mirror"],"settle":"race"},"onFail":"failed"},
		"publish":{"adoptPublished":{"verify":"verify"}}}}}`, map[string]string{
		"primary": fmt.Sprintf(`printf 'first\n' >> %q; exit 23`, logPath),
		"mirror":  fmt.Sprintf(`printf 'upload\n' >> %q; touch %q; touch late-file`, logPath, registry),
		"verify":  fmt.Sprintf(`printf 'verify\n' >> %q; test -f %q`, logPath, registry),
		"failed":  fmt.Sprintf(`printf 'onFail\n' >> %q`, logPath),
	}, "core")
	e := newExecutor(execSpec{Build: 1, Publish: 1})
	e.Runner = &script.ShellRunner{}
	result := e.Run(t.Context(), p)["core"]
	require.Equal(t, StatusPublished, result.Status, "%v", result.Err)
	data, err := os.ReadFile(logPath)
	require.NoError(t, err)
	require.Equal(t, "first\nupload\nverify\n", string(data))
	require.FileExists(t, filepath.Join(p.Releases["core"].Pkg.Dir, "late-file"))
}
