// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/kit/pkg/logger"
)

func TestCLIConfigErrorLogGolden(t *testing.T) {
	for _, test := range []struct {
		name         string
		err          error
		command      string
		message      string
		jsonFields   string
		prettyFields string
	}{
		{
			name: "unclassified refusal", err: errors.New("bad input"),
			message:      "invalid configuration",
			jsonFields:   `"error":"bad input"`,
			prettyFields: `error="bad input"`,
		},
		{
			name: "workspace diagnostic", err: config.WithDiagnostic(config.DiagnosticIdentity, errors.New("bad repository")),
			message:      "invalid polyrepo workspace",
			jsonFields:   `"error":"bad repository","code":"E339"`,
			prettyFields: `error="bad repository" code=E339`,
		},
		{
			name: "command refusal", command: "release",
			err:          execution.NewDiagnostic(execution.CodeAuthority, execution.CategoryAuthority, "worker forbidden"),
			message:      "refusing the command",
			jsonFields:   `"error":"worker forbidden","code":"E226","category":"execution-authority","command":"release"`,
			prettyFields: `error="worker forbidden" category=execution-authority code=E226 command=release`,
		},
		{
			name: "wrapped work identity precedes command", command: "release",
			err: fmt.Errorf("config: %w", execution.NewIdentifiedDiagnostic(
				execution.Identity{Run: "run-7", Worker: "worker-2", Task: "ui:build", Attempt: 3},
				execution.CodeAuthority, execution.CategoryAuthority, "worker forbidden")),
			message:      "refusing the command",
			jsonFields:   `"error":"config: worker forbidden","code":"E226","category":"execution-authority","run":"run-7","worker":"worker-2","task":"ui:build","attempt":3,"command":"release"`,
			prettyFields: `error="config: worker forbidden" attempt=3 category=execution-authority code=E226 command=release run=run-7 task=ui:build worker=worker-2`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, format := range []string{"json", "pretty"} {
				t.Run(format, func(t *testing.T) {
					var output bytes.Buffer
					var writer io.Writer = &output
					want := `{"level":"error",` + test.jsonFields + `,"message":"` + test.message + `"}` + "\n"
					if format == "pretty" {
						writer = zerolog.ConsoleWriter{Out: &output, NoColor: true, PartsExclude: []string{zerolog.TimestampFieldName}}
						want = "ERR " + test.message + " " + test.prettyFields + "\n"
					}
					var extra []logger.Field
					if test.command != "" {
						extra = append(extra, logger.Str("command", test.command))
					}
					logConfigError(zerolog.New(writer), test.err, test.message, extra...)
					require.Equal(t, want, output.String())
				})
			}
		})
	}
}
