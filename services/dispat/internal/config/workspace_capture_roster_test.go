package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMaterializedWorkspaceRequiresEveryRepository(t *testing.T) {
	control, source := t.TempDir(), t.TempDir()
	privateControl, privateSource := t.TempDir(), t.TempDir()
	configPath := filepath.Join(source, "dispat.json")
	require.NoError(t, os.WriteFile(configPath, []byte("{}"), 0o600))
	workspace := Workspace{
		ControlRoot: control,
		Repositories: []Repository{
			{Name: "control", Root: control, Control: true},
			{Name: "source", Root: source, ConfigPath: configPath, Imported: true},
		},
	}

	t.Run("complete roster", func(t *testing.T) {
		got, err := workspace.MaterializedRoots(map[string]string{"control": privateControl, "source": privateSource})
		require.NoError(t, err)
		require.Equal(t, privateControl, got.ControlRoot)
		require.Equal(t, privateSource, got.Repositories[1].Root)
		require.Equal(t, filepath.Join(privateSource, "dispat.json"), got.Repositories[1].ConfigPath)
		require.True(t, got.Repositories[1].Imported)
		require.Equal(t, control, workspace.ControlRoot)
		require.Equal(t, configPath, workspace.Repositories[1].ConfigPath)
	})

	for _, tc := range []struct {
		name  string
		roots map[string]string
		want  string
	}{
		{"incomplete roster", map[string]string{"control": privateControl}, "does not cover every workspace repository"},
		{"unknown substitute", map[string]string{"control": privateControl, "different": privateSource}, `omits repository "source"`},
		{"relative root", map[string]string{"control": privateControl, "source": "relative"}, `omits repository "source"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := workspace.MaterializedRoots(tc.roots)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, got)
		})
	}

	t.Run("missing source configuration", func(t *testing.T) {
		missing := filepath.Join(source, "missing.json")
		broken := Workspace{ControlRoot: control, Repositories: []Repository{
			workspace.Repositories[0],
			{Name: "source", Root: source, ConfigPath: missing, Imported: true},
		}}
		got, err := broken.MaterializedRoots(map[string]string{"control": privateControl, "source": privateSource})
		require.ErrorContains(t, err, `resolving planning configuration of "source"`)
		require.ErrorIs(t, err, os.ErrNotExist)
		require.Nil(t, got)
	})
}

func TestMaterializedWorkspaceRejectsUnresolvableOriginalRoot(t *testing.T) {
	control, source := t.TempDir(), t.TempDir()
	sourceConfig := filepath.Join(source, "dispat.json")
	require.NoError(t, os.WriteFile(sourceConfig, []byte("{}"), 0o600))
	brokenSource := filepath.Join(source, "missing-checkout")
	workspace := &Workspace{ControlRoot: control, Repositories: []Repository{
		{Name: "control", Root: control, Control: true},
		{Name: "source", Root: brokenSource, ConfigPath: sourceConfig, Imported: true},
	}}
	got, err := workspace.MaterializedRoots(map[string]string{"control": t.TempDir(), "source": t.TempDir()})
	require.ErrorContains(t, err, `resolving planning repository "source"`)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Nil(t, got)
}

func TestWorkspaceDiscoveryRejectsConfigurationOutsideCapturedSources(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	outside := filepath.Join(t.TempDir(), "shared.json")
	require.NoError(t, os.WriteFile(outside, []byte("{}"), 0o600))
	control, imported := filepath.Join(root, "control"), filepath.Join(root, "source")
	require.NoError(t, os.MkdirAll(filepath.Join(control, "pkg"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(imported, "sdk"), 0o755))
	workspaceGit(t, control, "init", "-b", "main")
	workspaceGit(t, imported, "init", "-b", "main")
	controlPath, importedPath := filepath.Join(control, "dispat.json"), filepath.Join(imported, "dispat.json")
	writeJSON(t, controlPath, File{Packages: map[string]PackageConfig{"pkg": {Path: "pkg"}}})
	writeJSON(t, importedPath, File{Packages: map[string]PackageConfig{"sdk": {Path: "sdk"}}})
	controlConfig, err := Load(controlPath, nil)
	require.NoError(t, err)
	importedConfig, err := Load(importedPath, nil)
	require.NoError(t, err)
	workspace := &Workspace{ControlRoot: control, Repositories: []Repository{
		{Name: "control", Root: control, Control: true, Config: controlConfig},
		{Name: "source", Root: imported, Imported: true, Config: importedConfig},
	}}

	pkgs, _, _, err := DiscoverWorkspacePackagesWithin(controlConfig, control, workspace, root)
	require.NoError(t, err)
	require.Len(t, pkgs, 2)
	require.Equal(t, "control", packagesByName(pkgs)["pkg"].Repository)
	require.Equal(t, "source", packagesByName(pkgs)["sdk"].Repository)

	for _, tc := range []struct {
		name   string
		config *File
	}{
		{"control reference", controlConfig},
		{"imported reference", importedConfig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := tc.config.SourceFiles
			tc.config.SourceFiles = append(append([]string(nil), original...), outside)
			t.Cleanup(func() { tc.config.SourceFiles = original })
			pkgs, deps, excluded, err := DiscoverWorkspacePackagesWithin(controlConfig, control, workspace, root)
			requireWorkspaceDiagnostic(t, err, DiagnosticExecution)
			require.ErrorContains(t, err, outside)
			require.ErrorContains(t, err, "escapes captured sources")
			require.Empty(t, pkgs)
			require.Empty(t, deps)
			require.Empty(t, excluded)
		})
	}
}

func TestWorkspaceFolderPolicyResolvesRepeatedAliasesByTheirOwner(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	control, source := filepath.Join(root, "control"), filepath.Join(root, "source")
	for _, dir := range []string{control, source} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "pkg"), 0o755))
		workspaceGit(t, dir, "init", "-b", "main")
	}
	workspace := &Workspace{ControlRoot: control, Repositories: []Repository{
		{Name: "control", Root: control, Control: true},
		{Name: "source", Root: source, Imported: true},
	}}
	policy := newWorkspaceFolderPolicy(workspace, &workspace.Repositories[0], &gitRootMemo{byDir: map[string]string{}})
	for _, tc := range []struct {
		name   string
		target string
		want   bool
	}{
		{"owned", filepath.Join(control, "pkg"), true},
		{"foreign", filepath.Join(source, "pkg"), false},
		{"missing", filepath.Join(control, "missing-pkg"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			alias := filepath.Join(control, tc.name)
			require.NoError(t, os.Symlink(tc.target, alias))
			require.Equal(t, tc.want, policy.allow(tc.target))
			require.Equal(t, tc.want, policy.allow(alias))
			require.Equal(t, tc.want, policy.allow(alias))
		})
	}
}
