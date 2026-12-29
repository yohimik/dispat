// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestBuildArtifactConfigKeepsTheLegacyGoldenPlanDigest(t *testing.T) {
	// The fixture and golden predate buildArtifacts. All three accepted
	// encodings must still hash to exactly that version of the wire plan.
	const oldDigest = "672c13de5127526ea66ba250c5b582b086fb524df3b87eb1da2a9e0253491c89"
	for name, body := range map[string]string{
		"legacy":    `{"buildOutputs":["dist"]}`,
		"canonical": `{"buildArtifacts":["dist"]}`,
		"both":      `{"buildArtifacts":["dist"],"buildOutputs":["dist"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dispat.json")
			require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
			cfg, err := config.LoadControl(path, nil, true)
			require.NoError(t, err)
			actual := digestOf(t, "/r", func(options *Options) {
				options.Packages[0].Space.BuildOutputs = cfg.BuildOutputs
			}, map[string]string{"": "0000000000000000000000000000000000000000"})
			require.Equal(t, oldDigest, actual)
		})
	}
}
