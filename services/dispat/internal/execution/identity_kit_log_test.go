// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"fmt"
	"io"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

func TestExecutionKitIdentityLogMatchesLegacy(t *testing.T) {
	for _, format := range []string{"json", "pretty"} {
		t.Run(format, func(t *testing.T) {
			for _, identity := range []Identity{
				{Run: "run-7", Worker: "worker-2", Task: "ui:build", Attempt: 3},
				{Task: "ui:build", Attempt: -1},
				{},
			} {
				err := fmt.Errorf("wrapped: %w", NewIdentifiedDiagnostic(identity, CodeAuthority, CategoryAuthority, "refused"))
				var output bytes.Buffer
				var writer io.Writer = &output
				if format == "pretty" {
					writer = zerolog.ConsoleWriter{Out: &output, NoColor: true, PartsExclude: []string{zerolog.TimestampFieldName}}
				}
				native := zerolog.New(writer).With().Str("node", "reporter").Logger()
				AttachIdentity(native.Error().Str("before", "preserved"), err).
					Str("after", "preserved").Msg("work refused")
				want := output.String()

				output.Reset()
				fields := AppendIdentityFields([]logger.Field{logger.Str("before", "preserved")}, err)
				fields = append(fields, logger.Str("after", "preserved"))
				logbridge.FromZerolog(native).Error("work refused", fields...)
				require.Equal(t, want, output.String(), "identity %+v", identity)
			}
		})
	}
}
