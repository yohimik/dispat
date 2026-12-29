package config

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildArtifactAliasesApplyAtEveryConfigLevel(t *testing.T) {
	for _, shape := range []struct {
		name  string
		model func() (any, fields)
	}{
		{"root", func() (any, fields) { v := new(File); return v, fileFields(v) }},
		{"space entry", func() (any, fields) { v := new(SpaceConfig); return v, spaceConfigFields(v) }},
		{"space file", func() (any, fields) { v := new(SpaceFile); return v, spaceFileFields(v) }},
		{"package", func() (any, fields) { v := new(PackageConfig); return v, packageConfigFields(v) }},
	} {
		t.Run(shape.name, func(t *testing.T) {
			for _, key := range []string{"buildArtifacts", "buildOutputs"} {
				model, table := shape.model()
				require.NoError(t, decodeObject(map[string]any{key: []any{}}, "scope", table))
				data, err := json.Marshal(model)
				require.NoError(t, err)
				var read map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(data, &read))
				require.Equal(t, "[]", string(read["buildArtifacts"]))
				require.Equal(t, "[]", string(read["buildOutputs"]))
			}
			_, table := shape.model()
			require.NoError(t, decodeObject(map[string]any{
				"buildArtifacts": []any{"dist", "lib"}, "buildOutputs": []any{"dist", "lib"},
			}, "scope", table))
			_, table = shape.model()
			err := decodeObject(map[string]any{
				"buildArtifacts": []any{"dist", "lib"}, "buildOutputs": []any{"lib", "dist"},
			}, "scope", table)
			require.ErrorContains(t, err, "scope.buildArtifacts")
			require.ErrorContains(t, err, "scope.buildOutputs")
		})
	}
}

func TestRunArtifactAliasesKeepOrderedRootsAndRemainRootOnly(t *testing.T) {
	var root File
	require.NoError(t, decodeRootConfig(map[string]any{
		"runArtifacts": map[string]any{"test": []any{"coverage", "report"}},
		"runOutputs":   map[string]any{"test": []any{"coverage", "report"}},
	}, &root))
	require.Equal(t, root.RunOutputs, root.RunArtifacts)
	require.Equal(t, []string{"coverage", "report"}, root.RunArtifacts["test"])
	require.ErrorContains(t, decodeRootConfig(map[string]any{
		"runArtifacts": map[string]any{"test": []any{"coverage", "report"}},
		"runOutputs":   map[string]any{"test": []any{"report", "coverage"}},
	}, &File{}), "runArtifacts and runOutputs")
	require.ErrorContains(t, decodePackageConfig(map[string]any{
		"runArtifacts": map[string]any{"test": []any{"coverage"}},
	}, &PackageConfig{}), "runArtifacts")
}

func TestBuildArtifactsLoadFromFormatsAndResolvedReferences(t *testing.T) {
	for ext, body := range map[string]string{
		"json": `{"buildArtifacts":["dist"]}`,
		"yaml": "buildArtifacts: [dist]\n",
		"toml": `buildArtifacts = ["dist"]`,
	} {
		t.Run(ext, func(t *testing.T) {
			file := writeFile(t, t.TempDir(), "dispat."+ext, body)
			resolved, err := LoadControl(file, nil, true)
			require.NoError(t, err)
			require.Equal(t, []string{"dist"}, resolved.BuildArtifacts)
			require.Equal(t, resolved.BuildArtifacts, resolved.BuildOutputs)
		})
	}
	dir := t.TempDir()
	writeFile(t, dir, "artifact-layer.json", `{"buildArtifacts":["dist"]}`)
	file := writeFile(t, dir, "dispat.json", `{"$ref":"./artifact-layer.json","buildOutputs":["lib"]}`)
	_, err := Load(filepath.Clean(file), nil)
	require.ErrorContains(t, err, "buildArtifacts")
	require.ErrorContains(t, err, "buildOutputs")
}
