// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestExecutionIdentityLogGolden(t *testing.T) {
	full := Identity{Run: "run-7", Worker: "worker-2", Task: "ui:build", Attempt: 3}
	identified := NewIdentifiedDiagnostic(full, CodeAuthority, CategoryAuthority, "refused")
	for _, test := range []struct {
		name         string
		err          error
		jsonFields   string
		prettyFields string
	}{
		{name: "nil"},
		{name: "plain error", err: errors.New("plain refusal")},
		{name: "diagnostic without work", err: NewDiagnostic(CodeAuthority, CategoryAuthority, "refused")},
		{
			name:         "full wrapped identity",
			err:          fmt.Errorf("wrapped: %w", identified),
			jsonFields:   `,"run":"run-7","worker":"worker-2","task":"ui:build","attempt":3`,
			prettyFields: "after=preserved attempt=3 before=preserved node=reporter run=run-7 task=ui:build worker=worker-2",
		},
		{
			name:         "partial identity omits zero values",
			err:          NewIdentifiedDiagnostic(Identity{Task: "ui:build"}, CodeAuthority, CategoryAuthority, "refused"),
			jsonFields:   `,"task":"ui:build"`,
			prettyFields: "after=preserved before=preserved node=reporter task=ui:build",
		},
		{
			name:         "negative attempt omitted",
			err:          NewIdentifiedDiagnostic(Identity{Worker: "worker-2", Attempt: -1}, CodeAuthority, CategoryAuthority, "refused"),
			jsonFields:   `,"worker":"worker-2"`,
			prettyFields: "after=preserved before=preserved node=reporter worker=worker-2",
		},
		{
			name:         "first carrier wins",
			err:          errors.Join(NewIdentifiedDiagnostic(Identity{Run: "first", Attempt: 1}, CodeAuthority, CategoryAuthority, "first"), identified),
			jsonFields:   `,"run":"first","attempt":1`,
			prettyFields: "after=preserved attempt=1 before=preserved node=reporter run=first",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			for _, format := range []string{"json", "pretty"} {
				t.Run(format, func(t *testing.T) {
					output.Reset()
					var writer io.Writer = &output
					want := `{"level":"error","node":"reporter","before":"preserved"` + test.jsonFields + `,"after":"preserved","message":"work refused"}` + "\n"
					if format == "pretty" {
						writer = zerolog.ConsoleWriter{Out: &output, NoColor: true, PartsExclude: []string{zerolog.TimestampFieldName}}
						fields := test.prettyFields
						if fields == "" {
							fields = "after=preserved before=preserved node=reporter"
						}
						want = "ERR work refused " + fields + "\n"
					}
					log := zerolog.New(writer).With().Str("node", "reporter").Logger()
					AttachIdentity(log.Error().Str("before", "preserved"), test.err).
						Str("after", "preserved").Msg("work refused")
					require.Equal(t, want, output.String())
				})
			}
		})
	}
}
