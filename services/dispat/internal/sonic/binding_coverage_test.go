//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInvalidSignerBindingRemainsIntactAndCannotBeAdopted(t *testing.T) {
	const (
		chainID  = 17
		badOwner = `"not an address"`
		badJob   = "malformed"
		mode     = 0o600
	)
	_, err := CheckJournal(t.Context(), Config{Marketplace: badOwner})
	require.EqualError(t, err, unknownAddressError)
	journal := signerJournal{client: &Client{chainID: big.NewInt(chainID)}, dir: t.TempDir()}
	path := journal.file(journal.sender.Hex() + marketplaceBindingSuffix)
	require.NoError(t, os.WriteFile(path, []byte(badOwner), mode))
	require.ErrorContains(t, journal.bind(), path)
	current, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, badOwner, string(current))
	name := journal.recordPrefix() + badJob + openedRecordSuffix
	require.NoError(t, os.WriteFile(filepath.Join(journal.dir, name), nil, mode))
	ids, err := journal.records(openedRecordSuffix)
	require.NoError(t, err)
	require.Empty(t, ids)
	journal.dir = path
	_, err = journal.records(openedRecordSuffix)
	var readErr *os.PathError
	require.ErrorAs(t, err, &readErr)
	require.Equal(t, path, readErr.Path)
}
