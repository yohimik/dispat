// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const testNativeSetArtifact = "test-native-review"

func manifestSetFixture(t *testing.T) (setManifestRecord, setArtifact, *bondedDeploymentTestReaderV1) {
	t.Helper()
	approved, reader := newBondedDeploymentFixtureV1(t)
	timing := approved.terms
	treasury := timing.treasury
	// The P2 test reader only models the eight existing roles. Add a ninth
	// independent runtime and confirmed creation for this private test catalog.
	reader.code[treasury] = []byte{0x60, 0x01}
	header := reader.headers[bondedV1TestCreationBlock]
	tx := types.NewTx(&types.LegacyTx{Nonce: 99, Data: []byte{0x60}})
	reader.receipts[tx.Hash()] = &types.Receipt{
		Status: types.ReceiptStatusSuccessful, ContractAddress: treasury, TxHash: tx.Hash(), BlockNumber: header.Number,
		BlockHash: header.Hash(), TransactionIndex: 99,
	}
	reader.transactions[header.Hash()][99] = tx
	direct := map[string]bondedCreationV1{
		"marketplace": approved.marketplace, "jury": approved.jury, "settlement": approved.settlement,
		"admission": approved.admission, "timeoutCharge": approved.timeoutCharge, "treasury": {address: treasury, transaction: tx.Hash()},
	}
	parts := make(map[string]setContract)
	for name, creation := range direct {
		receipt := reader.receipts[creation.transaction]
		parts[name] = setContract{creation.address, crypto.Keccak256Hash(reader.code[creation.address]), receipt.BlockNumber.String(),
			receipt.BlockHash, creation.transaction, "direct", ""}
	}
	for name, address := range map[string]common.Address{"escrow": approved.escrow, "reputation": approved.reputation, "stake": approved.stake} {
		child := parts["marketplace"]
		child.Address = address
		child.RuntimeCodeHash = crypto.Keccak256Hash(reader.code[address])
		child.Mechanism, child.Parent = "constructor", "marketplace"
		parts[name] = child
	}
	artifact := nativeVersionedSetArtifact(crypto.Keccak256Hash(reader.code[treasury]))
	decimals := uint8(18)
	return setManifestRecord{
		setNetwork:      setNetwork{"sonic", approved.chainID.String(), approved.genesis},
		ProtocolVersion: bondedTimeoutProtocolVersionV1, ArtifactID: testNativeSetArtifact, Status: "stable",
		Asset: setAsset{Kind: "native", Symbol: "S", Decimals: &decimals}, Contracts: parts, Edges: artifact.edges,
		Terms: setTerms{treasury, &timing.commissionKind, timing.commissionValue.String(), timing.packedTiming.String(),
			&timing.chargeBps, &timing.committerShareBps, timing.bondedTerms},
	}, artifact, reader
}

func putManifestSet(t *testing.T, files fstest.MapFS, version uint64, records ...setManifestRecord) {
	t.Helper()
	raw, err := json.Marshal(setManifest{1, version, records})
	require.NoError(t, err)
	files[fmt.Sprintf("%s/v%d.json", setCatalogDir, version)] = &fstest.MapFile{Data: raw}
}

func TestVersionedSetCatalogRefusesMalformedAndRehearsalInput(t *testing.T) {
	const path = setCatalogDir + "/v1.json"
	tests := []struct {
		name   string
		mutate func(setManifestRecord, fstest.MapFS) []excludedSetAddress
		want   string
	}{
		{"unknown schema", func(_ setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			fs[path].Data = bytes.Replace(fs[path].Data, []byte(`"schemaVersion":1`), []byte(`"schemaVersion":2`), 1)
			return nil
		}, "schemaVersion"},
		{"duplicate JSON member", func(_ setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			fs[path].Data = bytes.Replace(fs[path].Data, []byte(`"schemaVersion":1`), []byte(`"schemaVersion":1,"schemaVersion":1`), 1)
			return nil
		}, "duplicate JSON field"},
		{"wrong-case field", func(_ setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			fs[path].Data = bytes.Replace(fs[path].Data, []byte(`"schemaVersion":1`), []byte(`"SchemaVersion":1`), 1)
			return nil
		}, "unknown JSON field"},
		{"null field", func(_ setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			fs[path].Data = bytes.Replace(fs[path].Data, []byte(`"commissionKind":0`), []byte(`"commissionKind":null`), 1)
			return nil
		}, "null is not valid"},
		{"rehearsal marker", func(_ setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			fs[path].Data = bytes.Replace(fs[path].Data, []byte(`"schemaVersion":1`), []byte(`"schemaVersion":1,"rehearsalOnly":true`), 1)
			return nil
		}, "rehearsalOnly"},
		{"second JSON value", func(_ setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			fs[path].Data = append(fs[path].Data, []byte("{}")...)
			return nil
		}, "trailing JSON"},
		{"filename disagrees", func(_ setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			fs[setCatalogDir+"/v2.json"] = fs[path]
			delete(fs, path)
			return nil
		}, "setVersion"},
		{"duplicate network and asset", func(row setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			putManifestSet(t, fs, 1, row, row)
			return nil
		}, "duplicate network/asset"},
		{"ambiguous market across versions", func(row setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			putManifestSet(t, fs, 2, row)
			return nil
		}, "ambiguous marketplace"},
		{"excluded test address", func(row setManifestRecord, _ fstest.MapFS) []excludedSetAddress {
			return []excludedSetAddress{{row.setNetwork, row.Contracts["marketplace"].Address}}
		}, "test marketplace"},
		{"unknown role", func(row setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			row.Contracts["other"] = row.Contracts["stake"]
			delete(row.Contracts, "stake")
			putManifestSet(t, fs, 1, row)
			return nil
		}, "stake contract evidence"},
		{"missing link", func(row setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			row.Edges = row.Edges[1:]
			putManifestSet(t, fs, 1, row)
			return nil
		}, "artifact edges"},
		{"creation pin differs from parent", func(row setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			escrow := row.Contracts["escrow"]
			escrow.CreationBlock = "1"
			row.Contracts["escrow"] = escrow
			putManifestSet(t, fs, 1, row)
			return nil
		}, "escrow constructor"},
		{"noncanonical chain ID", func(row setManifestRecord, fs fstest.MapFS) []excludedSetAddress {
			row.ChainID = "0" + row.ChainID
			putManifestSet(t, fs, 1, row)
			return nil
		}, "chainId"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row, artifact, _ := manifestSetFixture(t)
			files := fstest.MapFS{}
			putManifestSet(t, files, 1, row)
			excluded := tc.mutate(row, files)
			catalog, err := loadVersionedSetCatalog(files, map[string]setArtifact{row.ArtifactID: artifact}, excluded)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, catalog)
		})
	}
}

func TestVersionedSetCatalogRejectsInvalidFilesAndFields(t *testing.T) {
	const path = setCatalogDir + "/v1.json"
	for _, tc := range []struct {
		name  string
		files fstest.MapFS
		want  string
	}{
		{"missing catalog directory", fstest.MapFS{}, "read versioned Sonic sets"},
		{"noncanonical filename", fstest.MapFS{setCatalogDir + "/v01.json": {}}, "invalid Sonic set filename"},
		{"wrong root", fstest.MapFS{path: {Data: []byte(`[]`)}}, "unexpected array"},
		{"wrong field shape", fstest.MapFS{path: {Data: []byte(`{"schemaVersion":{}}`)}}, "unexpected object"},
		{"bad object key", fstest.MapFS{path: {Data: []byte(`{true:1}`)}}, "object member name must be a string"},
		{"truncated deployment", fstest.MapFS{path: {Data: []byte(`{"deployments":[`)}}, "unexpected end of JSON input"},
		{"null deployment", fstest.MapFS{path: {Data: []byte(`{"deployments":[null]}`)}}, "null is not valid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalog, err := loadVersionedSetCatalog(tc.files, nil, nil)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, catalog)
		})
	}
	for _, tc := range []struct {
		name   string
		mutate func(*setManifestRecord)
		want   string
	}{
		{"unknown status", func(row *setManifestRecord) { row.Status = "approved" }, "unknown deployment status"},
		{"unknown artifact", func(row *setManifestRecord) { row.ArtifactID = "unknown" }, "unknown or unsupported artifact"},
		{"protocol mismatch", func(row *setManifestRecord) { row.ProtocolVersion++ }, "unknown or unsupported artifact"},
		{"missing asset symbol", func(row *setManifestRecord) { row.Asset.Symbol = "" }, "asset requires symbol and decimals"},
		{"wrong native decimals", func(row *setManifestRecord) { *row.Asset.Decimals = 6 }, "invalid asset identity or metadata"},
		{"missing contract", func(row *setManifestRecord) { delete(row.Contracts, "stake") }, "missing or unknown contract roles"},
		{"wrong direct mechanism", func(row *setManifestRecord) {
			treasury := row.Contracts["treasury"]
			treasury.Mechanism = "constructor"
			row.Contracts["treasury"] = treasury
		}, "invalid treasury direct creation"},
		{"treasury mismatch", func(row *setManifestRecord) { row.Terms.Treasury[0] ^= 1 }, "treasury contract disagrees with terms"},
		{"negative immutable value", func(row *setManifestRecord) { row.Terms.CommissionValue = "-1" }, "invalid immutable terms"},
		{"unknown commission kind", func(row *setManifestRecord) { *row.Terms.CommissionKind = 9 }, "commission kind 9"},
		{"wrong terms digest", func(row *setManifestRecord) { row.Terms.BondedTerms[0] ^= 1 }, bondedTimeoutTermsMismatchErrorV1},
		{"different same-length link graph", func(row *setManifestRecord) {
			row.Edges = append([]setEdge(nil), row.Edges...)
			row.Edges[0].To = "jury"
		}, "artifact edges"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row, artifact, _ := manifestSetFixture(t)
			tc.mutate(&row)
			files := fstest.MapFS{}
			putManifestSet(t, files, 1, row)
			catalog, err := loadVersionedSetCatalog(files, map[string]setArtifact{testNativeSetArtifact: artifact}, nil)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, catalog)
		})
	}
}

func moveManifestMarket(row setManifestRecord, marker byte) setManifestRecord {
	parts := make(map[string]setContract, len(row.Contracts))
	for role, part := range row.Contracts {
		if role == "marketplace" {
			part.Address[0] = marker
		}
		parts[role] = part
	}
	row.Contracts = parts
	return row
}

func TestVersionedSetSelectionQualifiesNetworkAssetAndLifecycle(t *testing.T) {
	row, artifact, reader := manifestSetFixture(t)
	files := fstest.MapFS{}
	putManifestSet(t, files, 2, row)
	stable := moveManifestMarket(row, 0x91)
	putManifestSet(t, files, 10, stable)
	candidate := moveManifestMarket(row, 0x92)
	candidate.Status = "candidate"
	putManifestSet(t, files, 11, candidate)
	retired := moveManifestMarket(row, 0x93)
	retired.Status = "retired"
	putManifestSet(t, files, 12, retired)
	token := moveManifestMarket(row, 0x94)
	token.ArtifactID = "test-token-review"
	tokenAddress := common.Address{0x95}
	tokenCodeHash := common.Hash{0x95}
	tokenDecimals := uint8(6)
	token.Asset = setAsset{"erc20", "S", &tokenDecimals, tokenAddress, tokenCodeHash} // Same symbol cannot change the native default.
	tokenPart := token.Contracts["marketplace"]
	tokenPart.Address, tokenPart.RuntimeCodeHash = tokenAddress, tokenCodeHash
	tokenPart.CreationTransaction = common.Hash{0x96}
	token.Contracts["token"] = tokenPart
	tokenArtifact := setArtifact{protocol: artifact.protocol, assetKind: "erc20", roles: map[string]string{"token": ""}, edges: artifact.edges}
	for role, parent := range artifact.roles {
		tokenArtifact.roles[role] = parent
	}
	putManifestSet(t, files, 13, token)
	artifacts := map[string]setArtifact{row.ArtifactID: artifact, token.ArtifactID: tokenArtifact}
	excluded := []excludedSetAddress{{row.setNetwork, common.Address{0xee}}}
	catalog, err := loadVersionedSetCatalog(files, artifacts, excluded)
	require.NoError(t, err)
	_, _, err = catalog.verifySet(t.Context(), reader, setSelector{network: row.setNetwork, address: excluded[0].address})
	require.ErrorContains(t, err, excluded[0].address.Hex())
	require.ErrorContains(t, err, "is excluded")
	_, _, err = catalog.verifySet(t.Context(), reader, setSelector{network: setNetwork{Backend: "other"}, address: excluded[0].address})
	require.ErrorContains(t, err, "unknown or inconsistent")
	_, _, err = catalog.verifySet(t.Context(), nil, setSelector{network: row.setNetwork})
	require.ErrorContains(t, err, "unverified or unsupported")

	t.Run("qualified token structure", func(t *testing.T) {
		files := fstest.MapFS{}
		candidate := token
		candidate.Asset.Decimals = new(uint8)
		*candidate.Asset.Decimals = 8
		putManifestSet(t, files, 13, candidate)
		_, err := loadVersionedSetCatalog(files, artifacts, nil)
		require.ErrorContains(t, err, "invalid asset identity or metadata")

		*candidate.Asset.Decimals = 18
		candidate.Asset.RuntimeCodeHash[0] ^= 1
		putManifestSet(t, files, 13, candidate)
		_, err = loadVersionedSetCatalog(files, artifacts, nil)
		require.ErrorContains(t, err, "token contract disagrees with asset identity")
	})

	defaultSelection := setSelector{network: row.setNetwork}
	for _, tc := range []struct {
		name    string
		request setSelector
		version uint64
	}{
		{"numeric default", defaultSelection, 10},
		{"stable exact", setSelector{network: row.setNetwork, version: 2}, 2},
		{"candidate exact", setSelector{network: row.setNetwork, version: 11}, 11},
		{"retired with historical qualification", setSelector{network: row.setNetwork, version: 12, historical: true, address: retired.Contracts["marketplace"].Address}, 12},
		{"retired current refused", setSelector{network: row.setNetwork, version: 12}, 0},
		{"asset by address", setSelector{network: row.setNetwork, asset: tokenAddress}, 13},
		{"unknown asset", setSelector{network: row.setNetwork, asset: common.Address{0x98}}, 0},
		{"unknown version", setSelector{network: row.setNetwork, version: 9}, 0},
		{"explicit older stable address", setSelector{network: row.setNetwork, address: row.Contracts["marketplace"].Address}, 2},
		{"conflicting address and version", setSelector{network: row.setNetwork, version: 10, address: row.Contracts["marketplace"].Address}, 0},
		{"same chain ID different genesis", setSelector{network: setNetwork{"sonic", row.ChainID, common.Hash{9}}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected, err := catalog.selectSet(tc.request)
			if tc.version == 0 {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.version, selected.version)
		})
	}
	_, _, err = catalog.verifySet(t.Context(), reader, setSelector{network: row.setNetwork, asset: tokenAddress})
	require.ErrorContains(t, err, "unverified or unsupported artifact")
	t.Run("rejects an empty checkpoint from the injected verifier", func(t *testing.T) {
		tokenArtifact.verify = func(context.Context, bondedDeploymentReaderV1, versionedSet) (BondedV1Checkpoint, error) {
			return BondedV1Checkpoint{}, nil
		}
		catalog, err := loadVersionedSetCatalog(files, map[string]setArtifact{row.ArtifactID: artifact, token.ArtifactID: tokenArtifact}, nil)
		require.NoError(t, err)
		_, _, err = catalog.verifySet(t.Context(), reader, setSelector{network: row.setNetwork, asset: tokenAddress})
		require.ErrorContains(t, err, "unverified checkpoint")
	})
	t.Run("propagates an error from the injected token verifier", func(t *testing.T) {
		stubError := errors.New("injected token verification failed")
		tokenArtifact.verify = func(context.Context, bondedDeploymentReaderV1, versionedSet) (BondedV1Checkpoint, error) {
			return BondedV1Checkpoint{}, stubError
		}
		catalog, err := loadVersionedSetCatalog(files, map[string]setArtifact{row.ArtifactID: artifact, token.ArtifactID: tokenArtifact}, nil)
		require.NoError(t, err)
		_, _, err = catalog.verifySet(t.Context(), reader, setSelector{network: row.setNetwork, asset: tokenAddress})
		require.ErrorIs(t, err, stubError)
	})
}

func TestVersionedSetCatalogSnapshotsArtifactTable(t *testing.T) {
	row, artifact, reader := manifestSetFixture(t)
	files := fstest.MapFS{}
	putManifestSet(t, files, 1, row)
	artifacts := map[string]setArtifact{row.ArtifactID: artifact}
	catalog, err := loadVersionedSetCatalog(files, artifacts, nil)
	require.NoError(t, err)

	replacementError := errors.New("replaced verifier was called")
	replacement := artifact
	replacement.verify = func(context.Context, bondedDeploymentReaderV1, versionedSet) (BondedV1Checkpoint, error) {
		return BondedV1Checkpoint{}, replacementError
	}
	artifacts[row.ArtifactID] = replacement

	selected, checkpoint, err := catalog.verifySet(t.Context(), reader, setSelector{network: row.setNetwork})
	require.NoError(t, err)
	require.Equal(t, uint64(1), selected.version)
	require.Equal(t, reader.checkpoint, checkpoint.BlockHash)
}

func TestVersionedSetVerificationPinsChainEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*setManifestRecord, *setArtifact, *bondedDeploymentTestReaderV1)
		want   string
	}{
		{"verified", func(*setManifestRecord, *setArtifact, *bondedDeploymentTestReaderV1) {}, ""},
		{"manifest raw hash", func(row *setManifestRecord, _ *setArtifact, _ *bondedDeploymentTestReaderV1) {
			jury := row.Contracts["jury"]
			jury.RuntimeCodeHash[0] ^= 1
			row.Contracts["jury"] = jury
		}, "DispatJury runtime"},
		{"independent reviewed template", func(row *setManifestRecord, _ *setArtifact, reader *bondedDeploymentTestReaderV1) {
			jury := row.Contracts["jury"]
			code := reader.code[jury.Address]
			code[0] ^= 1
			jury.RuntimeCodeHash = crypto.Keccak256Hash(code)
			row.Contracts["jury"] = jury
		}, "DispatJury runtime hash"},
		{"missing treasury template", func(_ *setManifestRecord, artifact *setArtifact, _ *bondedDeploymentTestReaderV1) {
			*artifact = nativeVersionedSetArtifact(common.Hash{})
		}, "no reviewed treasury template"},
		{"missing treasury raw code", func(row *setManifestRecord, _ *setArtifact, reader *bondedDeploymentTestReaderV1) {
			delete(reader.code, row.Terms.Treasury)
		}, "treasury runtime"},
		{"missing creation receipt", func(row *setManifestRecord, _ *setArtifact, reader *bondedDeploymentTestReaderV1) {
			delete(reader.receipts, row.Contracts["jury"].CreationTransaction)
		}, "creation receipt"},
		{"unavailable receipt", func(_ *setManifestRecord, _ *setArtifact, reader *bondedDeploymentTestReaderV1) {
			reader.failRead = "receipt"
		}, "creation receipt"},
		{"pinned treasury template", func(_ *setManifestRecord, artifact *setArtifact, _ *bondedDeploymentTestReaderV1) {
			*artifact = nativeVersionedSetArtifact(common.Hash{0x99})
		}, "treasury runtime differs from the reviewed template"},
		{"manifest creation block", func(row *setManifestRecord, _ *setArtifact, _ *bondedDeploymentTestReaderV1) {
			jury := row.Contracts["jury"]
			jury.CreationBlockHash[0] ^= 1
			row.Contracts["jury"] = jury
		}, "creation receipt"},
		{"changed checkpoint", func(_ *setManifestRecord, _ *setArtifact, reader *bondedDeploymentTestReaderV1) {
			reader.shouldReorg = true
		}, "changed during verification"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row, artifact, reader := manifestSetFixture(t)
			tc.mutate(&row, &artifact, reader)
			files := fstest.MapFS{}
			putManifestSet(t, files, 7, row)
			catalog, err := loadVersionedSetCatalog(files, map[string]setArtifact{row.ArtifactID: artifact}, nil)
			require.NoError(t, err)
			set, checkpoint, err := catalog.verifySet(t.Context(), reader, setSelector{network: row.setNetwork})
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
				require.Zero(t, set)
				require.Zero(t, checkpoint)
				return
			}
			require.NoError(t, err)
			require.EqualValues(t, 7, set.version)
			require.Equal(t, reader.checkpoint, checkpoint.BlockHash)
		})
	}
}

func TestVersionedSetVerificationDoesNotFallBackOrAdvanceFailedState(t *testing.T) {
	row, artifact, reader := manifestSetFixture(t)
	files := fstest.MapFS{}
	putManifestSet(t, files, 2, moveManifestMarket(row, 0x91))
	putManifestSet(t, files, 10, row)
	catalog, err := loadVersionedSetCatalog(files, map[string]setArtifact{row.ArtifactID: artifact}, nil)
	require.NoError(t, err)
	var log bytes.Buffer
	key := setSelectionKey{network: row.setNetwork}
	state := &setSelectionState{last: map[setSelectionKey]uint64{key: 2}}
	factory := versionedSetVerificationFactory{catalog: catalog, reader: reader, selector: setSelector{network: row.setNetwork},
		state: state, log: zerolog.New(&log)}
	reader.failRead = "code"
	_, err = factory.VerifyVersionedDeployment(t.Context())
	require.ErrorContains(t, err, "set v10")
	require.EqualValues(t, 2, state.last[key])
	require.Empty(t, log.String())
	reader.failRead = ""
	for range 2 {
		checks, err := factory.VerifyVersionedDeployment(t.Context())
		require.NoError(t, err)
		require.Len(t, checks, 1)
		require.True(t, checks[0].IsPassed)
	}
	require.EqualValues(t, 10, state.last[key])
	require.Equal(t, 1, bytes.Count(log.Bytes(), []byte("verified Sonic contract set changed")))
	require.Contains(t, log.String(), `"previousSetVersion":2`)
	require.Contains(t, log.String(), `"setVersion":10`)
}

func TestVersionedSetVerificationFirstSelectionIsQuiet(t *testing.T) {
	row, artifact, reader := manifestSetFixture(t)
	files := fstest.MapFS{}
	putManifestSet(t, files, 7, row)
	catalog, err := loadVersionedSetCatalog(files, map[string]setArtifact{row.ArtifactID: artifact}, nil)
	require.NoError(t, err)
	var log bytes.Buffer
	state := &setSelectionState{}
	factory := versionedSetVerificationFactory{reader: reader, selector: setSelector{network: row.setNetwork},
		state: state, log: zerolog.New(&log)}
	_, err = factory.VerifyVersionedDeployment(t.Context())
	require.ErrorContains(t, err, "requires an injected catalog")
	require.Zero(t, reader.checkpointRead)
	factory.catalog = catalog
	_, err = factory.VerifyVersionedDeployment(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 7, state.last[setSelectionKey{network: row.setNetwork}])
	factory.state = nil
	_, err = factory.VerifyVersionedDeployment(t.Context())
	require.NoError(t, err)
	require.Empty(t, log.String())
}
