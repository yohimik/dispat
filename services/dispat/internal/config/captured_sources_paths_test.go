package config

import (
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestCapturedConfigurationRejectsBothKindsOfEscape(t *testing.T) {
	const file = "settings"
	const alias = "alias"
	const missing = "missing"
	const escaped = "escapes captured sources"
	const mode = 0o600
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	child := filepath.Join(root, file)
	require.NoError(t, os.WriteFile(child, nil, mode))
	outside := filepath.Join(t.TempDir(), file)
	require.NoError(t, os.WriteFile(outside, nil, mode))
	link := filepath.Join(root, alias)
	require.NoError(t, os.Symlink(outside, link))
	require.NoError(t, ValidateCapturedSources("", []string{outside}))
	require.NoError(t, ValidateCapturedSources(root, []string{child}))
	for _, bad := range []string{outside, link} {
		err := ValidateCapturedSources(root, []string{child, bad})
		require.ErrorContains(t, err, escaped)
		require.ErrorContains(t, err, bad)
	}
	absent := filepath.Join(root, missing)
	require.ErrorIs(t, ValidateCapturedSources(root, []string{absent}), os.ErrNotExist)
	require.ErrorIs(t, ValidateCapturedSources(absent, nil), os.ErrNotExist)
}
