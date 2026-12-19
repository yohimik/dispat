package integration

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestComputeDockerPinsRuntimeDeclarations(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX registry stub")
	}
	r := harness.New(t)
	r.SeedPackage("packages", "web")
	r.SeedPackage("packages", "api")
	const project = "runtime: {image: registry.local:5000/base:1}\nspaces:\n  services:\n    path: packages\n    runtimes:\n      scripts:\n        lint:\n          $ref: lint.json\n"
	r.WriteFile("dispat.yaml", project)
	r.WriteFile("lint.json", `{"image":"node:24"}`)
	r.WriteFile("packages/dispat.yaml", "packages:\n  web:\n    runtime: {image: node:24}\n")
	const tomlConfig = "# Preserve build labels\n[runtimes.stages.build]\nbuild = { image = 'moby/buildkit:stable', target = 'test' }\n"
	r.WriteFile("packages/web/dispat.toml", tomlConfig)
	const apiConfig = `{"runtime":{"type":"os"}}`
	r.WriteFile("packages/api/dispat.json", apiConfig)
	digest := "sha256:" + strings.Repeat("a", 64)
	r.WriteFile("bin/docker", `#!/bin/sh
set -eu
test "$1 $2 $3" = "buildx imagetools inspect"
echo "$6" >> "$CALLS"
echo "$DIGEST"
`)
	require.NoError(t, os.Chmod(r.Path("bin/docker"), 0o755))
	env := []string{"PATH=" + r.Path("bin") + string(filepath.ListSeparator) + os.Getenv("PATH"), "CALLS=" + r.Path("calls"), "DIGEST=" + digest}
	read := func(name string) string {
		data, err := os.ReadFile(r.Path(name))
		require.NoError(t, err)
		return string(data)
	}
	preview := r.CommandEnv(env, "compute", "docker", "--package", "web")
	require.Equal(t, 0, preview.Code, preview.Stderr)
	require.NotContains(t, preview.Stdout, "registry.local")
	require.Contains(t, preview.Stdout, "node:24@"+digest)
	require.Contains(t, preview.Stdout, "moby/buildkit:stable@"+digest)
	require.Equal(t, 1, strings.Count(read("calls"), "node:24"))
	require.Equal(t, project, read("dispat.yaml"))
	require.Equal(t, 1, r.CommandEnv(env, "compute", "docker", "--check", "--write").Code)
	require.Equal(t, project, read("dispat.yaml"))
	applied := r.CommandEnv(env, "compute", "docker", "--write", "--space", "services")
	require.Equal(t, 0, applied.Code, applied.Stderr)
	require.Equal(t, project, read("dispat.yaml"))
	require.Equal(t, tomlConfig, read("packages/web/dispat.toml.backup"))
	require.Contains(t, read("packages/web/dispat.toml"), "moby/buildkit:stable@"+digest)
	require.Contains(t, read("packages/web/dispat.toml"), "# Preserve build labels")
	require.Contains(t, read("lint.json"), "node:24@"+digest)
	require.Contains(t, read("packages/dispat.yaml"), "node:24@"+digest)
	require.Equal(t, apiConfig, read("packages/api/dispat.json"))
	require.Equal(t, 1, r.CommandEnv(env, "compute", "docker", "--check").Code)
	declined := r.CommandInputEnv(env, "n\n", "compute", "docker", "--interactive")
	require.Equal(t, 0, declined.Code, declined.Stderr)
	require.Equal(t, project, read("dispat.yaml"))
	updated := r.CommandInputEnv(env, "yes\n", "compute", "docker", "--interactive")
	require.Equal(t, 0, updated.Code, updated.Stderr)
	require.Contains(t, read("dispat.yaml"), "registry.local:5000/base:1@"+digest)
	require.Contains(t, read("dispat.yaml"), "$ref: lint.json")
	require.Equal(t, 0, r.CommandEnv(env, "compute", "docker", "--check").Code)
	require.Equal(t, 1, r.CommandEnv(append(env, "DIGEST=sha256:"+strings.Repeat("b", 64)), "compute", "docker", "--check").Code)
	require.Equal(t, 2, r.CommandEnv(env, "compute", "docker", "--topology", "star").Code)
}
