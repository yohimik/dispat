// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSharedTreeBlobReadRefusesMalformedFramesAndStopsTheStream(t *testing.T) {
	const content = "test"
	oid := malformedTreeTestBlobID
	valid := fmt.Sprintf("%s blob %d\n%s\n", oid, len(content), content)
	for _, test := range []struct {
		name, damage, message string
		cause                 error
	}{
		{name: "object too large to skip", damage: oid + " blob 100\n", cause: ErrTransportLimit},
		{name: "short blob", damage: oid + " blob 4\nte", cause: io.EOF},
		{name: "blob byte in place of the frame delimiter", damage: strings.TrimSuffix(valid, "\n") + "X", message: "no terminating newline"},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := malformedTreeTestReader(valid + test.damage)
			size, err := reader.readBlobPast(oid, int64(len(content)))
			require.NoError(t, err)
			require.EqualValues(t, len(content), size)
			size, err = reader.readBlobPast(oid, int64(len(content)))
			require.Zero(t, size)
			if test.cause != nil {
				require.ErrorIs(t, err, test.cause)
			} else {
				require.ErrorContains(t, err, test.message)
			}
			size, err = reader.readBlobPast(oid, int64(len(content)))
			require.ErrorIs(t, err, ErrTransportLimit)
			require.Zero(t, size)
		})
	}
}

func TestSharedTreeBlobReadKeepsAnObjectBoundaryAfterMissingBlob(t *testing.T) {
	oid := malformedTreeTestBlobID
	reader := malformedTreeTestReader(oid + " missing\n" + oid + " blob 4\ntest\n")
	size, err := reader.readBlobPast(oid, 4)
	require.ErrorIs(t, err, ErrObjectMissing)
	require.Zero(t, size)
	size, err = reader.readBlobPast(oid, 4)
	require.NoError(t, err)
	require.EqualValues(t, 4, size)
}
