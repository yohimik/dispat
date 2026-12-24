package config

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	lib "github.com/yohimik/kit/pkg/config"
)

// The write-back contract: only the top-level dependencies key changes, every
// other byte survives, and the previous file is copied to .backup first.

func writeConfigFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func applyConfigEdit(path string, keyPath []string, value any) error {
	return lib.ApplyEdits(context.Background(), path, []Edit{{KeyPath: keyPath, Value: value}})
}

func applyConfigEdits(path string, edits []Edit) error {
	return lib.ApplyEdits(context.Background(), path, edits)
}

func TestApplyDependenciesJSONPreservesEverythingElse(t *testing.T) {
	// Odd but valid: 4-space indent, unsorted keys, and a script named
	// "dependencies" — a nested decoy the splice must not touch.
	src := `{
    "spaces": {"libs": {"path": "pkgs"}},
    "dependencies": {
        "app": ["old"]
    },
    "scripts": {"dependencies": "echo decoy", "build": "make"}
}
`
	path := writeConfigFile(t, "dispat.json", src)
	deps := Dependencies{
		{Consumer: "app", Provider: "core"},
		{Consumer: "app", Provider: "tools", Kind: "devDependencies", Keep: true},
	}
	require.NoError(t, applyConfigEdit(path, []string{"dependencies"}, deps))

	got := readFile(t, path)
	assert.Contains(t, got, `"spaces": {"libs": {"path": "pkgs"}},`, "untouched head")
	assert.Contains(t, got, `"scripts": {"dependencies": "echo decoy", "build": "make"}`,
		"nested decoy key untouched")
	assert.Contains(t, got, `"app": [`, "written as the object keyed by consumer")
	assert.Contains(t, got, `"core"`, "a plain edge is the bare provider name")
	assert.Contains(t, got, `"kind": "devDependencies"`)
	assert.Contains(t, got, `"keep": true`)
	assert.NotContains(t, got, `"old"`)
	assert.Equal(t, src, readFile(t, path+BackupSuffix), "backup is the previous bytes")

	// The rewritten file is still a loadable config.
	cfg, err := Load(path, nil)
	require.NoError(t, err)
	require.Len(t, cfg.Dependencies, 2)
	assert.True(t, cfg.Dependencies[1].Keep)
}

func TestApplyDependenciesJSONPreservesOverrideBlocks(t *testing.T) {
	// The splice touches only the top-level dependencies key, so the
	// versionGroups map and a space's packages overrides — nested structures
	// the compute command knows nothing about — survive byte for byte.
	src := `{
    "versionGroups": {"platform": {"versioning": "fixed"}},
    "spaces": {"libs": {"path": "pkgs"}},
    "packages": {"core": {"revertOnFail": false, "dependencies": ["util"]}},
    "dependencies": {}
}
`
	path := writeConfigFile(t, "dispat.json", src)
	require.NoError(t, applyConfigEdit(path, []string{"dependencies"}, Dependencies{{Consumer: "app", Provider: "core"}}))
	got := readFile(t, path)
	assert.Contains(t, got, `"versionGroups": {"platform": {"versioning": "fixed"}},`)
	assert.Contains(t, got, `"packages": {"core": {"revertOnFail": false, "dependencies": ["util"]}}`)
	assert.Contains(t, got, `"app": [`)
}

func TestApplyStringListJSONNestedPath(t *testing.T) {
	// A packages entry's dependencies list is a nested key; the splice must
	// hit exactly that list and leave the root list and the entry's other
	// keys alone.
	src := `{
    "spaces": {"libs": {"path": "pkgs"}},
    "packages": {"core": {"revertOnFail": false, "dependencies": ["old", "util"]}},
    "dependencies": {"app": ["core"]}
}
`
	path := writeConfigFile(t, "dispat.json", src)
	require.NoError(t, applyConfigEdit(path, []string{"packages", "core", "dependencies"}, []string{"util"}))
	got := readFile(t, path)
	assert.NotContains(t, got, `"old"`)
	assert.Contains(t, got, `"revertOnFail": false`)
	assert.Contains(t, got, `"dependencies": {"app": ["core"]}`,
		"root list untouched")
	assert.Equal(t, src, readFile(t, path+BackupSuffix))

	var cfg map[string]any
	require.NoError(t, json.Unmarshal([]byte(got), &cfg), "result is valid JSON")
	entry := cfg["packages"].(map[string]any)["core"].(map[string]any)
	assert.Equal(t, []any{"util"}, entry["dependencies"])

	// Emptying the list with a typed nil slice keeps the key as [] rather than
	// null; an untyped nil is a null.
	require.NoError(t, applyConfigEdit(path, []string{"packages", "core", "dependencies"}, []string(nil)))
	require.NoError(t, json.Unmarshal([]byte(readFile(t, path)), &cfg))
	entry = cfg["packages"].(map[string]any)["core"].(map[string]any)
	assert.Equal(t, []any{}, entry["dependencies"])

	require.NoError(t, applyConfigEdit(path, []string{"packages", "core", "dependencies"}, nil))
	require.NoError(t, json.Unmarshal([]byte(readFile(t, path)), &cfg))
	entry = cfg["packages"].(map[string]any)["core"].(map[string]any)
	assert.Contains(t, entry, "dependencies")
	assert.Nil(t, entry["dependencies"])
}

func TestApplyStringListJSONMissingNestedKeyErrors(t *testing.T) {
	path := writeConfigFile(t, "dispat.json", `{"packages": {"core": {}}}`)
	err := applyConfigEdit(path, []string{"packages", "app", "dependencies"}, []string{"x"})
	require.Error(t, err, "nested paths are only edited, never created")
	_, statErr := os.Stat(path + BackupSuffix)
	assert.True(t, os.IsNotExist(statErr), "failure writes nothing")
}

func TestApplyStringListYAMLNestedPath(t *testing.T) {
	src := `# config
packages:
  core:
    revertOnFail: false # keep me
    dependencies:
      - old
      - util
dependencies:
  app:
    - core
`
	path := writeConfigFile(t, "dispat.yaml", src)
	require.NoError(t, applyConfigEdit(path, []string{"packages", "core", "dependencies"}, []string{"util"}))
	got := readFile(t, path)
	assert.Contains(t, got, "# config")
	assert.Contains(t, got, "# keep me")
	assert.NotContains(t, got, "- old")
	assert.Contains(t, got, "app:", "root list untouched")
}

func TestApplyStringListTOMLRefuses(t *testing.T) {
	path := writeConfigFile(t, "dispat.toml", "[packages.core]\ndependencies = [\"old\"]\n")
	err := applyConfigEdit(path, []string{"packages", "core", "dependencies"}, []string{"util"})
	assert.ErrorIs(t, err, ErrTOMLEdit)

	snippet, err := RenderKeyTOML([]string{"packages", "core", "dependencies"}, []string{"util"})
	require.NoError(t, err)
	assert.Contains(t, snippet, "[packages]")
	assert.Contains(t, snippet, "'util'")
}

func TestPrepareKeysWritesNothing(t *testing.T) {
	// The prepare half renders and validates without touching the disk: a
	// multi-file edit prepares every file first, so a refusal found late
	// cannot leave the earlier files already rewritten.
	src := "{\n  \"dependencies\": {}\n}\n"
	path := writeConfigFile(t, "dispat.json", src)
	p, err := PrepareKeys(path, []Edit{{KeyPath: []string{"dependencies"},
		Value: Dependencies{{Consumer: "a", Provider: "b"}}}})
	require.NoError(t, err)
	assert.Equal(t, src, readFile(t, path), "prepare must not write")
	assert.NoFileExists(t, path+BackupSuffix)

	require.NoError(t, p.Commit())
	assert.Contains(t, readFile(t, path), `"a"`)
	assert.Equal(t, src, readFile(t, path+BackupSuffix), "the backup is the pre-edit bytes")

	// A TOML refusal surfaces at prepare, before anything could be written.
	toml := writeConfigFile(t, "dispat.toml", "[packages.core]\n")
	_, err = PrepareKeys(toml, []Edit{{KeyPath: []string{"x"}, Value: 1}})
	assert.ErrorIs(t, err, ErrTOMLEdit)
	assert.NoFileExists(t, toml+BackupSuffix)
}

func TestApplyDependenciesJSONAppendsMissingKey(t *testing.T) {
	src := "{\n  \"scripts\": {\"b\": \"make\"}\n}\n"
	path := writeConfigFile(t, "dispat.json", src)
	require.NoError(t, applyConfigEdit(path, []string{"dependencies"}, Dependencies{{Consumer: "a", Provider: "b"}}))
	got := readFile(t, path)
	assert.Contains(t, got, `"scripts": {"b": "make"},`)
	var cfg map[string]any
	require.NoError(t, json.Unmarshal([]byte(got), &cfg), "result is valid JSON")
	assert.Len(t, cfg["dependencies"], 1)
}

func TestApplyDependenciesJSONEmptyObject(t *testing.T) {
	path := writeConfigFile(t, "dispat.json", "{}\n")
	require.NoError(t, applyConfigEdit(path, []string{"dependencies"}, Dependencies{{Consumer: "a", Provider: "b"}}))
	var cfg map[string]any
	require.NoError(t, json.Unmarshal([]byte(readFile(t, path)), &cfg))
	assert.Len(t, cfg["dependencies"], 1)
}

func TestApplyDependenciesYAMLKeepsComments(t *testing.T) {
	src := `# the monorepo config
scripts:
  build: make # the build
dependencies:
  app:
    - old
spaces:
  libs:
    path: pkgs
`
	path := writeConfigFile(t, "dispat.yaml", src)
	require.NoError(t, applyConfigEdit(path, []string{"dependencies"}, Dependencies{{Consumer: "app", Provider: "core"}}))
	got := readFile(t, path)
	assert.Contains(t, got, "# the monorepo config")
	assert.Contains(t, got, "# the build")
	assert.Contains(t, got, "- core")
	assert.NotContains(t, got, "- old")
	assert.Contains(t, got, "path: pkgs")
	assert.Equal(t, src, readFile(t, path+BackupSuffix))
}

func TestApplyDependenciesYAMLAppendsMissingKey(t *testing.T) {
	path := writeConfigFile(t, "dispat.yaml", "scripts:\n  b: make\n")
	require.NoError(t, applyConfigEdit(path, []string{"dependencies"}, Dependencies{{Consumer: "a", Provider: "b", Kind: "peerDependencies"}}))
	got := readFile(t, path)
	assert.Contains(t, got, "dependencies:")
	assert.Contains(t, got, "kind: peerDependencies")
}

func TestApplyDependenciesNoChangeWritesNothing(t *testing.T) {
	src := "{\n  \"dependencies\": {\n    \"a\": [\n      \"b\"\n    ]\n  }\n}"
	path := writeConfigFile(t, "dispat.json", src)
	require.NoError(t, applyConfigEdit(path, []string{"dependencies"}, Dependencies{{Consumer: "a", Provider: "b"}}))
	_, err := os.Stat(path + BackupSuffix)
	assert.True(t, os.IsNotExist(err), "no change, no backup, no write")
}

func TestApplyDependenciesTOMLRefuses(t *testing.T) {
	path := writeConfigFile(t, "dispat.toml", "[scripts]\nb = \"make\"\n")
	err := applyConfigEdit(path, []string{"dependencies"}, Dependencies{{Consumer: "a", Provider: "b"}})
	assert.ErrorIs(t, err, ErrTOMLEdit)
	_, statErr := os.Stat(path + BackupSuffix)
	assert.True(t, os.IsNotExist(statErr), "refusal writes nothing")

	snippet, err := RenderDependenciesTOML(Dependencies{
		{Consumer: "a", Provider: "b", Kind: "devDependencies", Keep: true},
	})
	require.NoError(t, err)
	assert.Contains(t, snippet, "[[dependencies.a]]", "the table is keyed by consumer")
	assert.Contains(t, snippet, "provider = 'b'")
	assert.Contains(t, snippet, "kind = 'devDependencies'")
	assert.Contains(t, snippet, "keep = true")
	assert.NotContains(t, snippet, "consumer = ", "the consumer is the key, not a field")
}

func TestApplyRefusesWhatItCannotEditSafely(t *testing.T) {
	// The editor rewrites the user's own config file, so every input it does
	// not fully understand has to come back as an error with the file
	// untouched. A silent no-op would leave `compute --write` claiming a
	// change it never made; a partial write would corrupt the config.
	deps := Dependencies{{Consumer: "web", Provider: "core"}}

	t.Run("a format with no in-place editor", func(t *testing.T) {
		path := writeConfigFile(t, "dispat.ini", "[deps]\n")
		require.Error(t, applyConfigEdit(path, []string{"dependencies"}, deps))
		assert.Equal(t, "[deps]\n", readFile(t, path))
		assert.NoFileExists(t, path+BackupSuffix, "a refused edit writes no backup either")
	})

	t.Run("a file that is not there", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "dispat.json")
		require.Error(t, applyConfigEdit(missing, []string{"dependencies"}, deps))
	})

	t.Run("a config that is not an object", func(t *testing.T) {
		path := writeConfigFile(t, "dispat.json", `["not", "an", "object"]`)
		err := applyConfigEdit(path, []string{"dependencies"}, deps)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "top level is not an object")
	})

	t.Run("a config that is not JSON at all", func(t *testing.T) {
		path := writeConfigFile(t, "dispat.json", "{ this is not json")
		require.Error(t, applyConfigEdit(path, []string{"dependencies"}, deps))
		assert.Equal(t, "{ this is not json", readFile(t, path))
	})

	t.Run("an ancestor that is not an object", func(t *testing.T) {
		// packages.web is a string here, so descending into it would mean
		// replacing a value the caller never looked at.
		path := writeConfigFile(t, "dispat.json", `{"packages": {"web": "not-an-object"}}`)
		err := applyConfigEdit(path, []string{"packages", "web", "dependencies"}, []string{"core"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "is not an object")
	})
}

func TestRenderTOMLFallbacks(t *testing.T) {
	// A TOML config is refused for in-place editing, so the command prints a
	// paste-ready block instead. It has to be valid TOML carrying exactly the
	// fields the config model reads back.
	want := Dependencies{
		{Consumer: "api", Provider: "core", Kind: "devDependencies", Keep: true},
		{Consumer: "web", Provider: "core"},
	}
	block, err := RenderDependenciesTOML(want)
	require.NoError(t, err)
	assert.Contains(t, block, "[[dependencies.web]]")
	assert.NotContains(t, block, "keep = false", "a false keep is left out, as the model reads it")

	// Pasted back, the block has to load as exactly what was rendered — and
	// through the real decoder, not a struct tag that happens to line up:
	// string matching would pass on a block dispat cannot read.
	var doc map[string]any
	require.NoError(t, toml.Unmarshal([]byte(block), &doc))
	back, err := public.NormalizeDependencies(doc["dependencies"])
	require.NoError(t, err)
	assert.Equal(t, want, back, "consumers come back sorted, each provider in declared order")

	nested, err := RenderKeyTOML([]string{"packages", "web", "dependencies"}, []string{"core", "utils"})
	require.NoError(t, err)
	var nestedBack map[string]map[string]map[string][]string
	require.NoError(t, toml.Unmarshal([]byte(nested), &nestedBack))
	assert.Equal(t, []string{"core", "utils"}, nestedBack["packages"]["web"]["dependencies"])
}

// TestApplyKeysOneWritePerFile: two keys of one file go through a single
// call, so the backup is the file as it stood before either edit. Two
// separate calls would save the first edit's output as the "previous" copy.
func TestApplyKeysOneWritePerFile(t *testing.T) {
	src := `{
  "spaces": {"libs": {"path": "pkgs"}},
  "dependencies": []
}
`
	path := writeConfigFile(t, "dispat.json", src)
	require.NoError(t, applyConfigEdits(path, []Edit{
		{KeyPath: []string{"dependencies"}, Value: Dependencies{{Consumer: "web", Provider: "core"}}},
		{KeyPath: []string{"initials"}, Value: map[string]string{"core": "1.4.2"}},
	}))

	got := readFile(t, path)
	assert.Contains(t, got, `"web": [`)
	assert.Contains(t, got, `"initials": {`)
	assert.Contains(t, got, `"core": "1.4.2"`)
	assert.Equal(t, src, readFile(t, path+BackupSuffix), "one backup, from before both edits")

	cfg, err := Load(path, nil)
	require.NoError(t, err)
	require.Len(t, cfg.Dependencies, 1)
	assert.Equal(t, "1.4.2", cfg.InitialVersions["core"].String())
}

// TestApplyKeysNoOps: an empty edit set and an edit whose value re-renders
// to the bytes already there both leave the file, and the backup, alone.
func TestApplyKeysNoOps(t *testing.T) {
	src := `{
  "initials": {
    "core": "1.0.0"
  }
}
`
	path := writeConfigFile(t, "dispat.json", src)

	require.NoError(t, applyConfigEdits(path, nil))
	require.NoError(t, applyConfigEdits(path, []Edit{
		{KeyPath: []string{"initials"}, Value: map[string]string{"core": "1.0.0"}},
	}))
	assert.Equal(t, src, readFile(t, path))
	_, statErr := os.Stat(path + BackupSuffix)
	assert.True(t, os.IsNotExist(statErr), "an edit that changes nothing writes nothing")
}

// TestApplyKeysFormats: YAML gains the absent key and keeps its comments,
// TOML refuses whatever the edit says, an unknown extension is an error, and
// a failing second edit leaves the file untouched because nothing is written
// until every splice succeeded.
func TestApplyKeysFormats(t *testing.T) {
	t.Run("yaml", func(t *testing.T) {
		src := "# config\nspaces:\n  libs:\n    path: pkgs # keep me\n"
		path := writeConfigFile(t, "dispat.yaml", src)
		require.NoError(t, applyConfigEdits(path, []Edit{
			{KeyPath: []string{"initials"}, Value: map[string]string{"core": "1.4.2"}},
		}))
		got := readFile(t, path)
		assert.Contains(t, got, "# config")
		assert.Contains(t, got, "# keep me")
		assert.Contains(t, got, "core: 1.4.2")

		err := applyConfigEdits(path, []Edit{{KeyPath: []string{"packages", "gone", "dependencies"}, Value: []string{"core"}}})
		assert.ErrorContains(t, err, "not found", "a nested path YAML does not carry is a caller bug")
	})

	t.Run("toml", func(t *testing.T) {
		path := writeConfigFile(t, "dispat.toml", "[initials]\ncore = \"1.0.0\"\n")
		err := applyConfigEdits(path, []Edit{{KeyPath: []string{"initials"}, Value: map[string]string{"core": "2.0.0"}}})
		assert.ErrorIs(t, err, ErrTOMLEdit)
	})

	t.Run("unknown format", func(t *testing.T) {
		path := writeConfigFile(t, "dispat.ini", "x=1\n")
		err := applyConfigEdits(path, []Edit{{KeyPath: []string{"initials"}, Value: map[string]string{}}})
		assert.ErrorContains(t, err, "unknown config format")
	})

	t.Run("missing file", func(t *testing.T) {
		err := applyConfigEdits(filepath.Join(t.TempDir(), "absent.json"), []Edit{
			{KeyPath: []string{"initials"}, Value: map[string]string{}},
		})
		assert.True(t, os.IsNotExist(err))
	})

	t.Run("second edit fails", func(t *testing.T) {
		src := `{"dependencies": []}`
		path := writeConfigFile(t, "dispat.json", src)
		err := applyConfigEdits(path, []Edit{
			{KeyPath: []string{"dependencies"}, Value: Dependencies{{Consumer: "web", Provider: "core"}}},
			{KeyPath: []string{"packages", "gone", "dependencies"}, Value: []string{"core"}},
		})
		require.Error(t, err)
		assert.Equal(t, src, readFile(t, path), "the first splice is discarded with the second's failure")
		_, statErr := os.Stat(path + BackupSuffix)
		assert.True(t, os.IsNotExist(statErr))
	})
}

// TestStringMapAt: the initials map comes back spelled the way the file
// spells it, in every format, because the loaded config cannot be written
// back without renaming the user's keys.
func TestStringMapAt(t *testing.T) {
	t.Run("json keeps the author's case", func(t *testing.T) {
		path := writeConfigFile(t, "dispat.json", `{"initials": {"@acme/Core": "1.4.2", "Web": "2.0.0"}}`)
		got, err := StringMapAt(path, []string{"initials"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"@acme/Core": "1.4.2", "Web": "2.0.0"}, got)

		// The key path itself is matched the way the splicing writers match
		// theirs, so a config spelling it "Initials" resolves too.
		got, err = StringMapAt(path, []string{"INITIALS"})
		require.NoError(t, err)
		assert.Len(t, got, 2)
	})

	t.Run("yaml and toml", func(t *testing.T) {
		yamlPath := writeConfigFile(t, "dispat.yaml", "initials:\n  core: 1.4.2\n  web: \"2.0.0\"\n")
		got, err := StringMapAt(yamlPath, []string{"initials"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"core": "1.4.2", "web": "2.0.0"}, got)

		tomlPath := writeConfigFile(t, "dispat.toml", "[initials]\ncore = \"1.4.2\"\n")
		got, err = StringMapAt(tomlPath, []string{"initials"})
		require.NoError(t, err, "TOML is unwritable, but its current entries are still readable")
		assert.Equal(t, map[string]string{"core": "1.4.2"}, got)
	})

	t.Run("absent key is not an error", func(t *testing.T) {
		path := writeConfigFile(t, "dispat.json", `{"spaces": {}}`)
		got, err := StringMapAt(path, []string{"initials"})
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("nested path", func(t *testing.T) {
		path := writeConfigFile(t, "dispat.json", `{"spaces": {"libs": {"tagFormats": {"core": "{name}@{version}"}}}}`)
		got, err := StringMapAt(path, []string{"spaces", "libs", "tagFormats"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"core": "{name}@{version}"}, got)
	})

	t.Run("wrong shapes", func(t *testing.T) {
		list := writeConfigFile(t, "dispat.json", `{"initials": ["core"]}`)
		_, err := StringMapAt(list, []string{"initials"})
		assert.ErrorContains(t, err, "is not an object")

		nested := writeConfigFile(t, "dispat.json", `{"initials": {"core": {"version": "1.0.0"}}}`)
		_, err = StringMapAt(nested, []string{"initials"})
		assert.ErrorContains(t, err, "is not a string")

		broken := writeConfigFile(t, "dispat.json", `{"initials":`)
		_, err = StringMapAt(broken, []string{"initials"})
		assert.Error(t, err)

		_, err = StringMapAt(writeConfigFile(t, "dispat.ini", "x=1\n"), []string{"initials"})
		assert.ErrorContains(t, err, "dispat reads json, yaml and toml config files")

		_, err = StringMapAt(filepath.Join(t.TempDir(), "absent.json"), []string{"initials"})
		assert.ErrorIs(t, err, fs.ErrNotExist)
	})
}

// TestResolveEditFollowsARef: a key written in a referenced file is edited
// there, with the rest of the path, so the reference survives the write.
func TestResolveEditFollowsARef(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "packages.json", `{"core": {"dependencies": ["util"]}}`)
	path := writeFile(t, dir, "dispat.json", `{"packages": {"$ref": "./packages.json"}}`)

	file, inner, err := ResolveEdit(path, []string{"packages", "core", "dependencies"})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "packages.json"), file)
	assert.Equal(t, []string{"core", "dependencies"}, inner)
}

// TestResolveEditFollowsARefChain: a fragment referencing a fragment is
// followed to the file that holds the key, however many hops that takes.
func TestResolveEditFollowsARefChain(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "deps.json", `{"web": ["core"]}`)
	writeFile(t, dir, "packages.json", `{"core": {"dependencies": {"$ref": "./deps.json"}}}`)
	path := writeFile(t, dir, "dispat.json", `{"packages": {"$ref": "./packages.json"}}`)

	file, inner, err := ResolveEdit(path, []string{"packages", "core", "dependencies"})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "deps.json"), file)
	assert.Empty(t, inner, "the key is the reference, so the file holds the value alone")
}

// TestResolveEditPrefersTheKeyBesideTheRef: a key written beside a reference
// overrides what the reference brought in, so that is where the edit lands.
func TestResolveEditPrefersTheKeyBesideTheRef(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "packages.json", `{"core": {"dependencies": ["util"]}}`)
	path := writeFile(t, dir, "dispat.json",
		`{"packages": {"$ref": "./packages.json", "core": {"dependencies": ["local"]}}}`)

	file, inner, err := ResolveEdit(path, []string{"packages", "core", "dependencies"})
	require.NoError(t, err)
	assert.Equal(t, path, file, "the nearer layer holds the key")
	assert.Equal(t, []string{"packages", "core", "dependencies"}, inner)
}

// TestResolveEditRefusesAComposedKey: a key whose value is a reference *and*
// the keys beside it comes from two files at once, so there is nowhere to
// write it and the error says what to change.
func TestResolveEditRefusesAComposedKey(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "deps.json", `{"web": ["core"]}`)
	path := writeFile(t, dir, "dispat.json",
		`{"dependencies": {"$ref": "./deps.json", "api": ["core"]}}`)

	_, _, err := ResolveEdit(path, []string{"dependencies"})
	require.ErrorIs(t, err, ErrRefEdit)
	assert.Contains(t, err.Error(), "write dependencies beside the $ref")
}

// TestResolveEditRefusesAMergedKey: a key merged from several referenced files
// is held by no one of them, so the edit is refused with the ways out rather
// than written to whichever file happens to be first.
func TestResolveEditRefusesAMergedKey(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "base.json", `{"web": ["core"]}`)
	writeFile(t, dir, "extra.json", `{"api": ["core"]}`)
	path := writeFile(t, dir, "dispat.json", `{"dependencies": {"$ref": ["./base.json", "./extra.json"]}}`)

	_, _, err := ResolveEdit(path, []string{"dependencies"})
	require.ErrorIs(t, err, ErrMultiRefEdit)
	assert.Contains(t, err.Error(), "write dependencies beside the $ref, or point the $ref at a single file")
}

// TestResolveEditFollowsAListOfOne: a list naming one file is that reference
// written the long way, and the edit lands in the file it names.
func TestResolveEditFollowsAListOfOne(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "packages.json", `{"core": {"dependencies": ["util"]}}`)
	path := writeFile(t, dir, "dispat.json", `{"packages": {"$ref": ["./packages.json"]}}`)

	file, inner, err := ResolveEdit(path, []string{"packages", "core", "dependencies"})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "packages.json"), file)
	assert.Equal(t, []string{"core", "dependencies"}, inner)
}

// TestResolveEditPrefersTheKeyBesideAMergedRef: the keys beside a reference are
// the nearest layer whether it names one file or several, so a key written
// there is edited there and the merge is never in the way.
func TestResolveEditPrefersTheKeyBesideAMergedRef(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "base.json", `{"core": {"dependencies": ["util"]}}`)
	writeFile(t, dir, "extra.json", `{"web": {"dependencies": ["core"]}}`)
	path := writeFile(t, dir, "dispat.json",
		`{"packages": {"$ref": ["./base.json", "./extra.json"], "core": {"dependencies": ["local"]}}}`)

	file, inner, err := ResolveEdit(path, []string{"packages", "core", "dependencies"})
	require.NoError(t, err)
	assert.Equal(t, path, file, "the nearer layer holds the key")
	assert.Equal(t, []string{"packages", "core", "dependencies"}, inner)
}

// TestResolveEditLeavesAPlainKeyAlone: a config with no reference in the way,
// and a key no file holds, come back exactly as they were asked for.
func TestResolveEditLeavesAPlainKeyAlone(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "dispat.json", `{"dependencies": {"web": ["core"]}}`)

	file, inner, err := ResolveEdit(path, []string{"dependencies"})
	require.NoError(t, err)
	assert.Equal(t, path, file)
	assert.Equal(t, []string{"dependencies"}, inner)

	file, inner, err = ResolveEdit(path, []string{"initials"})
	require.NoError(t, err)
	assert.Equal(t, path, file)
	assert.Equal(t, []string{"initials"}, inner)
}

// TestApplyKeysWritesAWholeDocument: the file a reference names holds the
// value and nothing else, so it is rewritten rather than spliced — in its own
// format, with its own indentation, and with the previous bytes backed up.
func TestApplyKeysWritesAWholeDocument(t *testing.T) {
	t.Run("json", func(t *testing.T) {
		dir := t.TempDir()
		fragment := writeFile(t, dir, "deps.json", "{\n    \"web\": [\n        \"old\"\n    ]\n}\n")

		require.NoError(t, applyConfigEdits(fragment, []Edit{{
			Value: Dependencies{{Consumer: "web", Provider: "core"}},
		}}))

		assert.Equal(t, "{\n    \"web\": [\n        \"core\"\n    ]\n}\n", readFile(t, fragment),
			"the file's own four-space indent")
		assert.Contains(t, readFile(t, fragment+BackupSuffix), "old")
	})

	t.Run("yaml", func(t *testing.T) {
		dir := t.TempDir()
		fragment := writeFile(t, dir, "deps.yaml", "web:\n  - old\n")

		require.NoError(t, applyConfigEdits(fragment, []Edit{{
			Value: Dependencies{{Consumer: "web", Provider: "core"}},
		}}))

		assert.Equal(t, "web:\n  - core\n", readFile(t, fragment))
	})

	t.Run("toml is refused", func(t *testing.T) {
		dir := t.TempDir()
		fragment := writeFile(t, dir, "deps.toml", "web = ['old']\n")

		err := applyConfigEdits(fragment, []Edit{{Value: Dependencies{{Consumer: "web", Provider: "core"}}}})
		assert.ErrorIs(t, err, ErrTOMLEdit)
		assert.Equal(t, "web = ['old']\n", readFile(t, fragment), "nothing written")
	})
}

// TestResolveEditBesideARootRef: a document that is itself a `$ref`. A key
// the one referenced file holds is written there, as the refs page documents;
// a key no referenced file holds is created beside the reference, in the file
// the user named, as dispat always did. A key one file of a list holds is
// written beside the list, and only a key several of them hold is refused as
// merged.
func TestResolveEditBesideARootRef(t *testing.T) {
	for _, tc := range []struct {
		name, root string
		keyPath    []string
		wantFile   string
		wantPath   []string
	}{
		{"a key the referenced file holds", `{"$ref": "./base.json"}`,
			[]string{"initials"}, "base.json", []string{"initials"}},
		{"a nested key the referenced file holds", `{"$ref": "./base.json"}`,
			[]string{"packages", "core", "dependencies"}, "base.json", []string{"packages", "core", "dependencies"}},
		{"a key held nowhere, beside another key", `{"$ref": "./base.json", "scripts": {"build": "b"}}`,
			[]string{"dependencies"}, "dispat.json", []string{"dependencies"}},
		{"a key held nowhere, the reference alone", `{"$ref": "./base.json"}`,
			[]string{"dependencies"}, "dispat.json", []string{"dependencies"}},
		{"a key one file of a list holds", `{"$ref": ["./base.json", "./extra.json"]}`,
			[]string{"initials"}, "dispat.json", []string{"initials"}},
		{"a key no file of a list holds", `{"$ref": ["./base.json", "./extra.json"]}`,
			[]string{"dependencies"}, "dispat.json", []string{"dependencies"}},
		{"a key written beside the reference", `{"$ref": "./base.json", "initials": {"web": "1.0.0"}}`,
			[]string{"initials"}, "dispat.json", []string{"initials"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "base.json",
				`{"initials": {"core": "1.0.0"}, "packages": {"core": {"dependencies": ["util"]}}}`)
			writeFile(t, dir, "extra.json", `{"packages": {"web": {"path": "web"}}}`)
			path := writeFile(t, dir, "dispat.json", tc.root)

			file, keyPath, err := ResolveEdit(path, tc.keyPath)
			require.NoError(t, err)
			assert.Equal(t, filepath.Join(dir, tc.wantFile), file)
			assert.Equal(t, tc.wantPath, keyPath)
		})
	}
}

// TestResolveEditRefusesAKeyARootRefListMerges: a key several files of the
// document's own `$ref` list hold is merged from them, so no one file can
// take the write and the edit is refused with the ways out.
func TestResolveEditRefusesAKeyARootRefListMerges(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "base.json", `{"initials": {"core": "1.0.0"}}`)
	writeFile(t, dir, "extra.json", `{"initials": {"web": "1.0.0"}}`)
	path := writeFile(t, dir, "dispat.json", `{"$ref": ["./base.json", "./extra.json"]}`)

	_, _, err := ResolveEdit(path, []string{"initials"})
	require.ErrorIs(t, err, ErrMultiRefEdit)
	assert.Contains(t, err.Error(), "write initials beside the $ref, or point the $ref at a single file")
}

// TestResolveEditBesideARootRefEdges: the reference is read the way the loader
// reads it. An absolute path is taken as written, a key is found whatever case
// the referenced file spells it in, and a reference that cannot be read is
// left to the loader to report rather than written beside. A list of one
// file names that file, so a key it holds is written there.
func TestResolveEditBesideARootRefEdges(t *testing.T) {
	t.Run("an absolute reference, a key held nowhere", func(t *testing.T) {
		dir := t.TempDir()
		base := writeFile(t, dir, "shared/base.json", `{"initials": {"core": "1.0.0"}}`)
		path := writeFile(t, dir, "dispat.json", fmt.Sprintf(`{"$ref": %q}`, base))

		file, keyPath, err := ResolveEdit(path, []string{"dependencies"})
		require.NoError(t, err)
		assert.Equal(t, path, file)
		assert.Equal(t, []string{"dependencies"}, keyPath)
	})
	t.Run("a key the referenced file spells in another case", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "base.json", `{"Initials": {"core": "1.0.0"}}`)
		path := writeFile(t, dir, "dispat.json", `{"$ref": "./base.json"}`)

		file, _, err := ResolveEdit(path, []string{"initials"})
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(dir, "base.json"), file)
	})
	t.Run("a reference that cannot be read", func(t *testing.T) {
		dir := t.TempDir()
		path := writeFile(t, dir, "dispat.json", `{"$ref": "./absent.json"}`)

		_, _, err := ResolveEdit(path, []string{"dependencies"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "absent.json")
	})
	t.Run("a list of one file holding the key", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "base.json", `{"initials": {"core": "1.0.0"}}`)
		path := writeFile(t, dir, "dispat.json", `{"$ref": ["./base.json"]}`)

		file, keyPath, err := ResolveEdit(path, []string{"initials"})
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(dir, "base.json"), file)
		assert.Equal(t, []string{"initials"}, keyPath)
	})
}
