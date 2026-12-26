package scanner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	importRootFile     = "aqua.yaml"
	importAliasFile    = "alias.yaml"
	importExternalFile = "external.yaml"
	importMissingFile  = "gone.yaml"
	importBadFile      = "broken.yml"
	importFolder       = "extra"
	importFileMode     = 0o600
	importDirMode      = 0o700
	importEmpty        = "packages: []"
	importInvalid      = "packages: ["
	importEscapes      = "escapes scanned directory"
	importMalformed    = "malformed aqua import"
)

func TestAquaImportsRetainOwnedManifestsWhenSiblingsFail(t *testing.T) {
	const content = `packages:
  - import: '../outside.yml'
  - import: '['
  - import: '*.yaml'
  - import: 'broken.yml'
  - import: 'extra'
`
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), importExternalFile)
	original := filepath.Join(root, importRootFile)
	require.NoError(t, os.WriteFile(original, []byte(content), importFileMode))
	require.NoError(t, os.WriteFile(outside, []byte(importEmpty), importFileMode))
	require.NoError(t, os.WriteFile(filepath.Join(root, importBadFile), []byte(importInvalid), importFileMode))
	require.NoError(t, os.Mkdir(filepath.Join(root, importFolder), importDirMode))
	require.NoError(t, os.Symlink(original, filepath.Join(root, importAliasFile)))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, importExternalFile)))
	require.NoError(t, os.Symlink(filepath.Join(root, "absent"), filepath.Join(root, importMissingFile)))
	manifest := Manifest{Path: importRootFile, Ecosystem: EcosystemAqua}
	inputs := []Manifest{manifest}
	for _, name := range []string{importAliasFile, importMissingFile, importExternalFile} {
		inputs = append(inputs, Manifest{Path: name, Ecosystem: EcosystemAqua})
	}
	found, failures := scanAquaImports(t.Context(), root, inputs)
	require.Equal(t, []Manifest{manifest}, found)
	err := errors.Join(failures...)
	require.ErrorIs(t, err, os.ErrNotExist)
	for _, part := range []string{importMalformed, importEscapes, importExternalFile, importMissingFile, importBadFile} {
		require.ErrorContains(t, err, part)
	}
}

func TestAquaImportWalkStopsAtCancellationAndRejectsUnreadableRoots(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, importRootFile)
	require.NoError(t, os.WriteFile(file, []byte(importInvalid), importFileMode))
	inputs := []Manifest{{Path: importRootFile, Ecosystem: EcosystemAqua}}
	_, failures := scanAquaImports(t.Context(), root, inputs)
	require.ErrorContains(t, errors.Join(failures...), importRootFile)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, failures = scanAquaImports(ctx, root, inputs)
	require.ErrorIs(t, errors.Join(failures...), context.Canceled)
	_, err := readManifest(root)
	require.ErrorIs(t, err, errNotAFile)
	_, err = readManifest(filepath.Join(root, importMissingFile))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = ScanRoot(t.Context(), file)
	require.ErrorContains(t, err, importRootFile)
}
func TestOversizedManifestCannotHideBehindAnImport(t *testing.T) {
	const content = "packages: [{import: extra.yaml}]"
	const extra = "extra.yaml"
	const excess = 1
	root := t.TempDir()
	original := filepath.Join(root, importRootFile)
	require.NoError(t, os.WriteFile(original, []byte(content), importFileMode))
	f, err := os.Create(filepath.Join(root, extra))
	require.NoError(t, err)
	require.NoError(t, f.Truncate(maxManifestBytes+excess))
	require.NoError(t, f.Close())
	_, failures := scanAquaImports(t.Context(), root, []Manifest{{Path: importRootFile, Ecosystem: EcosystemAqua}})
	require.ErrorIs(t, errors.Join(failures...), ErrManifestTooLarge)
	require.NoError(t, os.Truncate(original, maxManifestBytes+excess))
	_, err = Scan(t.Context(), root)
	require.ErrorIs(t, err, ErrManifestTooLarge)
	require.ErrorContains(t, err, importRootFile)
}
