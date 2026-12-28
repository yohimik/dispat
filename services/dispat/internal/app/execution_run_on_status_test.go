// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestStatusShowsConfiguredRunOn(t *testing.T) {
	for _, test := range []struct {
		name      string
		execution string
		want      string
	}{
		{name: "default", execution: `{"concurrency":1}`, want: `"runOn":true`},
		{name: "off", execution: `{"runOn":false}`, want: `"runOn":false`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "dispat.json")
			document := `{"packages":{"core":{"path":"pkg"}},"execution":` + test.execution + `}`
			require.NoError(t, os.Mkdir(filepath.Join(root, "pkg"), 0o755))
			require.NoError(t, os.WriteFile(path, []byte(document), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "pkg", "README.md"), []byte("core\n"), 0o644))
			fixtureGit(t, root, "init", "-q")
			fixtureGit(t, root, "config", "user.name", "Test")
			fixtureGit(t, root, "config", "user.email", "test@example.com")
			fixtureGit(t, root, "add", ".")
			fixtureGit(t, root, "commit", "-qm", "fix(core): first")
			cfg, err := config.Load(path, nil)
			require.NoError(t, err)
			var output bytes.Buffer
			a := newTestApp(root, cfg, zerolog.New(&output))
			require.NoError(t, a.Status(t.Context(), ReleaseOptions{}))
			require.Contains(t, output.String(), test.want)
		})
	}
}
