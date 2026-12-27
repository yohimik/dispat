// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

const bootstrapTestPaddedJSONNull = " \t null \n "

func TestChoreographyBootstrapRejectsNullPinnedInputs(t *testing.T) {
	fixture := newBootstrapErrorsFixture(t)
	mailbox := fixture.mailbox.mailbox
	rows := []struct {
		name  string
		field func(*PinnedRunInputs) *json.RawMessage
	}{
		{name: "selection", field: func(inputs *PinnedRunInputs) *json.RawMessage { return &inputs.Selection }},
		{name: "options", field: func(inputs *PinnedRunInputs) *json.RawMessage { return &inputs.Options }},
	}
	for _, row := range rows {
		t.Run(row.name+" reader", func(t *testing.T) {
			bootstrap := fixture.bootstrap()
			*row.field(&bootstrap.PinnedInputs) = nil
			document, err := json.Marshal(bootstrap)
			require.NoError(t, err)
			oid, err := mailbox.commitMessage(t.Context(), choreographyBootstrapKind, document, []string{fixture.snapshot}, nil)
			require.NoError(t, err)

			read, err := mailbox.ReadChoreographyBootstrap(t.Context(), oid, bootstrapErrorsLimitBytes, bootstrapErrorsLimitBytes)

			var rejection *Rejection
			require.ErrorAs(t, err, &rejection)
			require.Equal(t, ReasonUnreadable, rejection.Reason)
			require.Equal(t, RunBootstrap{}, read)
		})

		t.Run(row.name+" writer", func(t *testing.T) {
			bootstrap := fixture.bootstrap()
			*row.field(&bootstrap.PinnedInputs) = json.RawMessage(bootstrapTestPaddedJSONNull)
			options := ChoreographyBootstrapOptions{Bootstrap: bootstrap,
				MaxDocumentBytes: bootstrapErrorsLimitBytes, MaxTagBytes: bootstrapErrorsLimitBytes}

			oid, err := mailbox.PrepareChoreographyBootstrap(t.Context(), options)

			require.EqualError(t, err, bootstrapIncompleteErrorText)
			require.Empty(t, oid)
		})
	}
}
