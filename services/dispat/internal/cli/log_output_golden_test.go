// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

func TestReleasedLogFormatsGolden(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	oldTime, oldZone := zerolog.TimestampFunc, time.Local
	time.Local = time.UTC
	zerolog.TimestampFunc = func() time.Time {
		return time.Date(2026, 12, 25, 10, 20, 30, 123456700, time.UTC)
	}
	t.Cleanup(func() {
		zerolog.TimestampFunc, time.Local = oldTime, oldZone
	})
	for _, format := range []string{"json", "pretty"} {
		t.Run(format, func(t *testing.T) {
			var output bytes.Buffer
			native := newLogger("trace", format, &output)
			renderRepresentativeLogs(native, false)
			want, err := os.ReadFile(filepath.Join("testdata", "released-logs."+format))
			require.NoError(t, err)
			require.Equal(t, string(want), output.String(), "CLI output")

			output.Reset()
			renderRepresentativeLogs(native, true)
			require.Equal(t, string(want), output.String(), "kit output through the CLI sink")
		})
	}
}

func renderRepresentativeLogs(native zerolog.Logger, isBridged bool) {
	const remote = "https://fixture:synthetic-token@example.invalid/repo?secret=fixture#private"
	safeRemote := gitx.RedactEndpoint(remote)
	cause := errors.New("ref lock is still held")
	if isBridged {
		log := logbridge.FromZerolog(native)
		log.Trace("git", logger.Strs("args", []string{"fetch", safeRemote}), logger.Duration("took", 1500*time.Microsecond), logger.Int("outBytes", 12))
		log.Debug("kept the local object", logger.Str("object", "beef"), logger.Bool("present", true))
		log.Error("could not update ref", logger.Err(cause), logger.Str("ref", "refs/heads/main"))
	} else {
		native.Trace().Strs("args", []string{"fetch", safeRemote}).Dur("took", 1500*time.Microsecond).Int("outBytes", 12).Msg("git")
		native.Debug().Str("object", "beef").Bool("present", true).Msg("kept the local object")
		native.Error().Err(cause).Str("ref", "refs/heads/main").Msg("could not update ref")
	}
	logSonicNetwork(native, &config.File{SonicNetworks: []models.SonicNetworkSelection{
		{Block: config.ProjectSonicBlock, Name: "local", ConfiguredName: "default",
			ChainID: 14601, Marketplace: "0x00000000000000000000000000000000000000aa", IsOverridden: true},
	}}, cmdRun)
}
