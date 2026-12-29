package plan

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestBuildArtifactSpellingPreservesThePlanDigest(t *testing.T) {
	file := filepath.Join(t.TempDir(), "dispat.json")
	calculate := func(body string) string {
		require.NoError(t, os.WriteFile(file, []byte(body), 0600))
		cfg, err := config.LoadControl(file, nil, true)
		require.NoError(t, err)
		return digestOf(t, "/r", func(options *Options) {
			options.Packages[0].Space.BuildOutputs = cfg.BuildOutputs
		}, map[string]string{"": "0000000000000000000000000000000000000000"})
	}
	legacy := calculate(`{"buildOutputs":["dist"]}`)
	require.Equal(t, legacy, calculate(`{"buildArtifacts":["dist"]}`))
	require.NotEqual(t, legacy, calculate(`{"buildArtifacts":["different"]}`))
}
