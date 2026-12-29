// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMiningListingOffersKeepLegacyBytesAndAuthenticateVersionTwo(t *testing.T) {
	box, remote := localMailbox(t)
	ctx := t.Context()
	box.private = ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	work := Work{ID: "0123456789abcdef0123456789abcdef"}
	const legacyBody = `{"MinimumCompletedJobs":0,"MinimumCPU":0,"MinimumMemory":0,"Commands":null,"ArtifactsRepository":"","ID":"0123456789abcdef0123456789abcdef","Run":"","Task":"","Source":"","Image":"","Command":"","Directory":"","Project":"","JobID":"","Index":0,"Count":0,"Attempt":0,"Recipient":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0],"ExpiresAt":0,"Terms":{"Reward":"","GroupReward":"","TimeoutSeconds":0,"Matches":0,"MaximumMiners":0,"MinimumReputation":0,"MinerScore":0,"ClientScore":0,"ClientCompletedTasks":0,"ClientDisputes":0,"EstimatedGas":"","IsPrivate":false},"Platform":"","Manifest":"","Miners":null,"Outputs":null}`
	require.Equal(t, work.ID+"/offer", work.offerRef())
	legacyOID, err := box.publish(ctx, box.source, work.offerRef(), work.offerBody())
	require.NoError(t, err)
	legacy := listingTestEnvelope(t, box, legacyOID)
	require.Equal(t, legacyBody, string(legacy.Body))
	require.Equal(t, ed25519.Sign(box.private, []byte(work.ID+"/offer\x00"+legacyBody)), legacy.Signature)

	work.Listings = []string{"DISPAT_FEATURES=one=1\n<two>", "DISPAT_STAGE=run:check", "DISPAT_UPDATED_PACKAGES="}
	ref := "v2/" + work.ID + "/offer-v2"
	require.Equal(t, ref, work.offerRef())
	v2OID, err := box.publish(ctx, box.source, ref, work.offerBody())
	require.NoError(t, err)
	v2 := listingTestEnvelope(t, box, v2OID)
	require.Equal(t, `{"Version":2,"Work":`+strings.TrimSuffix(legacyBody, "}")+
		`,"Listings":["DISPAT_FEATURES=one=1\n\u003ctwo\u003e","DISPAT_STAGE=run:check","DISPAT_UPDATED_PACKAGES="]}}`, string(v2.Body))
	got, key, err := box.readOffer(ctx, ref, v2OID)
	require.NoError(t, err)
	require.Equal(t, box.identity(), key)
	require.Equal(t, work.Listings, got.Listings)
	legacyRefs, err := box.list(ctx, box.source, "*"+taskSuffix)
	require.NoError(t, err)
	require.Equal(t, map[string]string{work.ID + taskSuffix: legacyOID}, legacyRefs)

	tamperedBody := bytes.Replace(v2.Body, []byte("one=1"), []byte("one=2"), 1)
	require.False(t, ed25519.Verify(v2.Key, append([]byte(ref+"\x00"), tamperedBody...), v2.Signature))
	moved := "v2/1123456789abcdef0123456789abcdef/offer-v2"
	_, err = box.git(ctx, nil, "--git-dir="+remote, "update-ref", branchRoot+moved, v2OID)
	require.NoError(t, err)
	_, _, err = box.readOffer(ctx, moved, v2OID)
	require.ErrorContains(t, err, badSignature)

	for _, listings := range [][]string{
		{"DISPAT_FEATURES=one", "DISPAT_FEATURES=two"},
		{"DISPAT_INTERNAL_WORKSPACE_OWNERS=owner"},
		{"DISPAT_WORKSPACE_PACKAGE_PASSWORD=secret"},
		{"DISPAT_FEATURES=invalid\x00"},
		{"DISPAT_STAGE=test", "DISPAT_FEATURES=bad order"},
	} {
		require.ErrorIs(t, validateListings(listings), errInvalidListings)
	}
}

func listingTestEnvelope(t *testing.T, box *mailbox, oid string) envelope {
	t.Helper()
	raw, err := box.git(t.Context(), nil, "show", oid+":"+evidenceFile)
	require.NoError(t, err)
	var packet envelope
	require.NoError(t, json.Unmarshal([]byte(raw), &packet))
	return packet
}
