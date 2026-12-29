// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestBootstrapLogOutputGolden(t *testing.T) {
	t.Setenv("DISPAT_INTERNAL_COMMIT_VALIDATE", "")
	t.Setenv("DISPAT_UPDATE_CHECK", "false")
	t.Setenv("NO_COLOR", "1")

	previousTimestamp, previousLocalZone := zerolog.TimestampFunc, time.Local
	time.Local = time.UTC
	zerolog.TimestampFunc = func() time.Time {
		return time.Date(2026, 12, 25, 10, 20, 30, 123456700, time.UTC)
	}
	t.Cleanup(func() {
		zerolog.TimestampFunc, time.Local = previousTimestamp, previousLocalZone
	})

	for _, test := range []struct {
		name   string
		format string
		args   []string
		stderr string
	}{
		{
			name:   "flag validation JSON",
			format: "json",
			args:   []string{"status", "--distribution-mode", "invented"},
			stderr: `{"level":"error","distribution-mode":"invented","time":"2026-12-25T10:20:30.1234567Z","message":"unsupported --distribution-mode value (this build supports compilation, interpretation and hybrid)"}` + "\n",
		},
		{
			name:   "flag validation pretty",
			format: "pretty",
			args:   []string{"status", "--distribution-mode", "invented"},
			stderr: "10:20:30 ERR unsupported --distribution-mode value (this build supports compilation, interpretation and hybrid) distribution-mode=invented\n",
		},
		{
			name:   "diagnostics validation JSON",
			format: "json",
			args:   []string{"diagnostics", "--log-level", "invented", "fix: sample"},
			stderr: `{"level":"error","log-level":"invented","time":"2026-12-25T10:20:30.1234567Z","message":"unknown --log-level value (want trace, debug, info, warn or error)"}` + "\n",
		},
		{
			name:   "diagnostics validation pretty",
			format: "pretty",
			args:   []string{"diagnostics", "--log-level", "invented", "fix: sample"},
			stderr: "10:20:30 ERR unknown --log-level value (want trace, debug, info, warn or error) log-level=invented\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := append([]string{"--root", t.TempDir(), "--log-format", test.format}, test.args...)
			var stdout, stderr bytes.Buffer
			require.Equal(t, 2, Run(args, &stdout, &stderr))
			require.Empty(t, stdout.String())
			require.Equal(t, test.stderr, stderr.String())
		})
	}
}
