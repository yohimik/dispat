package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/selfupdate"
)

const (
	installFixtureTag      = "v1.4.0"
	installFixtureAsset    = "tool-linux-amd64"
	installFixtureName     = "tool"
	installFixturePipe     = "exit 9"
	installFixtureContents = "existing"
	installFixtureMode     = 0o755
	installOptionEnabled   = true
	installExistingMessage = "already installed"
	installFailureMessage  = "install failed"
	installPipeMessage     = "asset piped"
	installPathField       = "path"
	installTagField        = "tag"
)

func TestInstallJSONRecognizesExistingBytesWithoutADownload(t *testing.T) {
	source, requests := toolRepo(t, "", installFixtureTag, installFixtureAsset)
	opts, out := instOpts(t, source)
	opts.JSON = installOptionEnabled
	path := filepath.Join(opts.BinDir, installFixtureName)
	require.NoError(t, os.WriteFile(path, []byte(toolBody), installFixtureMode))
	pending, err := Install(t.Context(), *opts)
	require.NoError(t, err)
	require.False(t, pending)
	record := jsonEvent(t, out.String(), installExistingMessage)
	require.Equal(t, path, record[installPathField])
	require.Equal(t, installFixtureTag, record[installTagField])
	require.Zero(t, requests.public)
	require.Zero(t, requests.api)
	require.NoFileExists(t, selfupdate.BackupPath(path))
}

func TestInstallFailedPipePreservesTheExistingTool(t *testing.T) {
	opts, out := instOpts(t, toolReleases(t, installFixtureTag, installFixtureAsset))
	opts.JSON = installOptionEnabled
	opts.Pipe = installFixturePipe
	path := filepath.Join(opts.BinDir, installFixtureName)
	require.NoError(t, os.WriteFile(path, []byte(installFixtureContents), installFixtureMode))
	pending, err := Install(t.Context(), *opts)
	require.Error(t, err)
	require.False(t, pending)
	require.Contains(t, out.String(), installFailureMessage)
	require.NotContains(t, out.String(), installPipeMessage)
	require.Equal(t, installFixtureContents, readFile(t, path))
	require.NoFileExists(t, selfupdate.BackupPath(path))
}
