// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const stageOfferTestID = "0123456789abcdef0123456789abcdef"
const stageOfferTestSpans = `[{"members":[{"name":"early","commands":["false"]},{"name":"later","commands":["true"]}],"settle":"any"}]`

func signedStageOfferBody(t *testing.T, work Work, fields string) json.RawMessage {
	t.Helper()
	flat, err := json.Marshal(work)
	require.NoError(t, err)
	return json.RawMessage(strings.TrimSuffix(string(flat), "}") + fields + "}")
}

func TestGroupedMinedV2AcceptsItsExactCanonicalFrame(t *testing.T) {
	box, _ := localMailbox(t)
	base := Work{ID: stageOfferTestID, Task: "fixture:build", Count: 1, Listings: []string{"DISPAT_STAGE=build"}}
	for _, key := range []string{"beforeSpans", "commandSpans", "afterSpans"} {
		t.Run(key, func(t *testing.T) {
			// Use a fresh ref in each row. This body is in released Work field
			// order and appends exactly the single new, populated field.
			work := base
			work.ID = nonce()
			ref := work.offerRef()
			body := signedStageOfferBody(t, work, `,"`+key+`":`+stageOfferTestSpans)
			grouped := json.RawMessage(`{"Version":2,"Work":` + string(body) + `}`)
			oid, err := box.publish(t.Context(), box.source, ref, grouped)
			require.NoError(t, err)
			got, key, err := box.readOffer(t.Context(), ref, oid)
			require.NoError(t, err)
			require.Equal(t, box.identity(), key)
			wire, err := json.Marshal(got.offerBody())
			require.NoError(t, err)
			require.JSONEq(t, string(grouped), string(wire))
			require.Equal(t, string(grouped), string(wire), "the grouped body is still canonical")
		})
	}
}

func TestGroupedMinedV2RejectsAValidlySignedRawOffer(t *testing.T) {
	box, _ := localMailbox(t)
	work := Work{ID: stageOfferTestID, Task: "fixture:build", Count: 1}
	ref := work.offerRef()
	body := signedStageOfferBody(t, work, `,"commandSpans":`+stageOfferTestSpans)
	oid, err := box.publish(t.Context(), box.source, ref, body)
	require.NoError(t, err)
	_, _, err = box.readOffer(t.Context(), ref, oid)
	require.ErrorContains(t, err, "grouped mining offer requires version 2")
}

func TestGroupedMinedV2RejectsFlatShadowAndMissingListings(t *testing.T) {
	box, _ := localMailbox(t)
	for _, row := range []struct {
		name     string
		commands []string
		listings []string
	}{
		{name: "flat shadow", commands: []string{"flat"}, listings: []string{"DISPAT_STAGE=build"}},
		{name: "no listings"},
		{name: "no signed stage", listings: []string{"DISPAT_PACKAGE=fixture"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			work := Work{ID: nonce(), Task: "fixture:build", Count: 1, Commands: row.commands, Listings: row.listings}
			ref := listingRefPrefix + work.ID + listingOfferSuffix
			body := signedStageOfferBody(t, work, `,"commandSpans":`+stageOfferTestSpans)
			grouped := json.RawMessage(`{"Version":2,"Work":` + string(body) + `}`)
			oid, err := box.publish(t.Context(), box.source, ref, grouped)
			require.NoError(t, err)
			_, _, err = box.readOffer(t.Context(), ref, oid)
			require.ErrorIs(t, err, errInvalidListings)
		})
	}
}
