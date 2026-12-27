// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	messageRecoveryKind         = "assignment"
	messageRecoveryFolder       = "transport"
	messageRecoveryPayload      = "payload"
	messageRecoveryDocument     = "{\"kind\":\"assignment\"}"
	messageRecoverySignature    = "signature bytes"
	messageRecoveryInvalidOID   = "HEAD"
	messageRecoveryInvalidMode  = "160008"
	messageRecoveryObjectFormat = "%(objecttype) %(objectname)"
)

func TestTransportMessageRejectsMalformedCarriersBeforeWritingObjects(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	payload := strings.TrimSpace(runGit(t, f.root, "rev-parse", f.second+":"+captureRecoveryFile))
	message := TransportMessage{Kind: messageRecoveryKind, Folder: messageRecoveryFolder,
		Document: []byte(messageRecoveryDocument), Signature: messageRecoverySignature,
		Parents: []string{f.second},
		Carried: []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: payload, Name: messageRecoveryPayload}}}
	objects := func() []string {
		return strings.Fields(runGit(t, f.root, "cat-file", "--batch-all-objects", "--batch-check="+messageRecoveryObjectFormat))
	}
	before := objects()
	for _, tc := range []struct {
		name    string
		mutate  func(*TransportMessage)
		message string
	}{
		{name: "symbolic parent", mutate: func(m *TransportMessage) { m.Parents[0] = messageRecoveryInvalidOID },
			message: "invalid transport parent object id"},
		{name: "invalid carried object id", mutate: func(m *TransportMessage) { m.Carried[0].OID = messageRecoveryInvalidOID },
			message: fmt.Sprintf("tree entry %q has no valid object id", messageRecoveryPayload)},
		{name: "invalid carried mode", mutate: func(m *TransportMessage) { m.Carried[0].Mode = messageRecoveryInvalidMode },
			message: fmt.Sprintf("tree entry %q has mode %q", messageRecoveryPayload, messageRecoveryInvalidMode)},
		{name: "nested metadata kind", mutate: func(m *TransportMessage) { m.Kind = "nested/assignment" },
			message: "names more than one level"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invalid := message
			invalid.Parents = append([]string(nil), message.Parents...)
			invalid.Carried = append([]TreeEntry(nil), message.Carried...)
			tc.mutate(&invalid)
			oid, err := f.git.WriteTransportMessage(ctx, invalid)
			require.ErrorContains(t, err, tc.message)
			require.Empty(t, oid)
			require.Equal(t, before, objects())
		})
	}

	oid, err := f.git.WriteTransportMessage(ctx, message)
	require.NoError(t, err)
	parents, err := f.git.CommitParents(ctx, oid)
	require.NoError(t, err)
	require.Equal(t, message.Parents, parents)
	require.Equal(t, payload, strings.TrimSpace(runGit(t, f.root, "rev-parse", oid+":"+messageRecoveryPayload)))
	require.Equal(t, messageRecoveryDocument,
		runGit(t, f.root, "cat-file", "blob", oid+":"+messageRecoveryFolder+"/"+messageRecoveryKind+".json"))
}
