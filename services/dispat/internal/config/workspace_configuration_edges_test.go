package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func TestWorkspaceParserQuietOverrideAppliesToAllParticipatingConfigurations(t *testing.T) {
	control, source := &File{}, &File{Parser: &ParserConfig{Quiet: false}}
	workspace := &Workspace{Repositories: []Repository{
		{Name: "control", Control: true, Config: control},
		{Name: "source", Imported: true, Config: source},
	}}
	workspace.SetParserQuietOverride(true)
	require.NotNil(t, control.Parser)
	require.True(t, control.Parser.Quiet)
	require.True(t, source.Parser.Quiet)

	workspace.SetParserQuietOverride(false)
	require.False(t, control.Parser.Quiet)
	require.False(t, source.Parser.Quiet)
}

func TestWorkspaceSpaceResolutionRequiresAConfiguredOwner(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	control := filepath.Join(root, "control")
	pkgs := filepath.Join(control, "pkgs")
	require.NoError(t, os.MkdirAll(pkgs, 0o755))
	workspaceGit(t, control, "init", "-b", "main")
	cfg := &File{Spaces: map[string]SpaceConfig{"workspace": {Path: PathList{"pkgs"}}}}
	writeJSON(t, filepath.Join(pkgs, "dispat.json"), map[string]string{"tagFormat": "folder-{name}@{version}"})
	workspace := &Workspace{Repositories: []Repository{{Name: "control", Root: control, Control: true, Config: cfg}}}

	spaces, err := ResolvedRepositorySpaceConfigsWithin(cfg, control, workspace, root)
	require.NoError(t, err)
	require.Equal(t, "folder-{name}@{version}", string(spaces["workspace"].TagFormat))

	missing := filepath.Join(root, "unlisted")
	spaces, err = ResolvedRepositorySpaceConfigsWithin(cfg, missing, workspace, root)
	require.ErrorContains(t, err, "space configuration has no owner")
	require.ErrorContains(t, err, missing)
	require.Empty(t, spaces)

	writeJSON(t, filepath.Join(pkgs, "dispat.json"), map[string]any{"tagFormat": []int{1}})
	all, err := ResolvedWorkspaceSpaceConfigs(workspace)
	require.ErrorContains(t, err, `space "workspace"`)
	require.ErrorContains(t, err, "tagFormat")
	require.Empty(t, all)
}

func TestWorkspacePackageOwnershipNamesMissingCanonicalPaths(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name string
		dir  string
		src  string
		want string
	}{
		{"missing package folder", filepath.Join(root, "absent"), "", `package "lib" path`},
		{"missing source folder", root, "absent", `package "lib" src path`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pkg := &model.Package{Name: "lib", Dir: tc.dir, Src: tc.src}
			workspace := &Workspace{ControlRoot: root, Repositories: []Repository{{Name: "control", Root: root, Control: true}}}
			owner, checkout, err := packageRepository(pkg, workspace, &gitRootMemo{byDir: map[string]string{}})
			requireWorkspaceDiagnostic(t, err, DiagnosticOwnershipInvalid)
			require.ErrorContains(t, err, tc.want)
			require.ErrorIs(t, err, os.ErrNotExist)
			require.Empty(t, owner)
			require.Empty(t, checkout)
			require.Equal(t, tc.dir, pkg.Dir)
		})
	}
}

func TestWorkspaceImportResolutionCannotSubstituteDifferentAuthoredList(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	nested := filepath.Join(root, "nested")
	require.NoError(t, os.MkdirAll(nested, 0o755))
	path := filepath.Join(root, "dispat.json")
	writeJSON(t, path, map[string]string{"$ref": "nested/config.json"})
	writeJSON(t, filepath.Join(nested, "config.json"), map[string][]string{"configs": {"authored.json"}})

	for _, values := range [][]string{{"other.json"}, {"first.json", "second.json"}} {
		got, err := workspaceImports(&File{Configs: values}, path, root, []string{"cli.json"})
		require.NoError(t, err)
		expected := make([]workspaceImport, 0, len(values)+1)
		for _, item := range append(append([]string(nil), values...), "cli.json") {
			expected = append(expected, workspaceImport{Path: item, Base: root})
		}
		require.Equal(t, expected, got)
	}

	got, err := workspaceImports(&File{Configs: []string{"authored.json"}}, path, root, nil)
	require.NoError(t, err)
	require.Equal(t, []workspaceImport{{Path: "authored.json", Base: nested}}, got)
}

func TestWorkspaceImportReferenceCyclesRetainTheOriginatingDiagnostic(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name string
		body any
	}{
		{"root object loop", map[string]string{"$ref": "dispat.json"}},
		{"list document loop", map[string]any{"configs": map[string]string{"$ref": "loop.json"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, "dispat.json")
			writeJSON(t, path, tc.body)
			writeJSON(t, filepath.Join(root, "loop.json"), map[string]string{"$ref": "loop.json"})

			got, err := workspaceImports(&File{}, path, root, nil)
			require.ErrorContains(t, err, "resolve configs declaration")
			require.ErrorContains(t, err, "$ref nesting is more than")
			require.Empty(t, got)
		})
	}
}
