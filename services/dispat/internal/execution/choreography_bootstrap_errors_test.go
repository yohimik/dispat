// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	bootstrapErrorsLimitBytes   = 1 << 20
	bootstrapErrorsPinBytes     = 32
	bootstrapErrorsMaxAttempts  = 2
	bootstrapErrorsBadProtocol  = 99
	bootstrapErrorsTinyLimit    = 1
	bootstrapErrorsMissingOID   = "0123456789012345678901234567890123456789"
	bootstrapErrorsSourceName   = "source"
	bootstrapErrorsRefName      = "v1.0.0"
	bootstrapErrorsReturnURL    = "https://localhost:8383"
	bootstrapErrorsPlainReturn  = "http://localhost:8383"
	bootstrapErrorsFormatMarker = "%"
)

type bootstrapErrorsFixture struct {
	mailbox  *mailboxFixture
	planned  string
	snapshot string
	blob     string
}

func newBootstrapErrorsFixture(t *testing.T) bootstrapErrorsFixture {
	t.Helper()
	fixture := newMailboxFixture(t)
	plumbing := gitx.NewPlumbing(fixture.git)
	tree := plumbing.MakeTree(t.Context(), nil)
	planned := plumbing.CommitTree(t.Context(), tree, nil, "planned")
	snapshot := plumbing.CommitTree(t.Context(), tree, []string{planned}, "snapshot")
	blob := plumbing.HashObject(t.Context(), strings.NewReader("bootstrap errors blob"))
	require.NoError(t, plumbing.Err())
	return bootstrapErrorsFixture{mailbox: fixture, planned: planned, snapshot: snapshot, blob: blob}
}

// bootstrap is a valid compilation bootstrap with one source repository.
func (f bootstrapErrorsFixture) bootstrap() *RunBootstrap {
	return &RunBootstrap{Protocol: ChoreographyProtocolVersion, Mode: "compilation",
		ChoreographyRunBinding: ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"},
		AlgorithmVersion:       ChoreographyGraphAlgorithmVersion,
		JoinPolicy: ChoreographyJoinPolicy{AdmissionDurationSeconds: 60,
			Authorized: []ChoreographyAuthorizedNode{{Name: "first", CoordinationEndpoint: f.mailbox.endpoint}}},
		CoordinationEndpoint: f.mailbox.endpoint, ReturnEndpoint: bootstrapErrorsReturnURL,
		ReturnCertSHA256: hex.EncodeToString(make([]byte, bootstrapErrorsPinBytes)),
		PinnedInputs: PinnedRunInputs{Repositories: []AssignmentRepository{{
			Snapshot: f.snapshot, PlannedHead: f.planned}},
			Selection: []byte(`{"command":"release"}`), Options: []byte(`{"strict":false}`)}}
}

func bootstrapErrorsPrefix(format string) string {
	return strings.Split(format, bootstrapErrorsFormatMarker)[0]
}

// TestBootstrapErrorsPrepareRefusesEveryInvalidInput writes no bootstrap
// commit for an input that fails one check, and says which check failed.
func TestBootstrapErrorsPrepareRefusesEveryInvalidInput(t *testing.T) {
	fixture := newBootstrapErrorsFixture(t)
	refTo := func(object, peeled string) PinnedNativeRef {
		return PinnedNativeRef{Repository: "", Name: bootstrapErrorsRefName, Object: object, Peeled: peeled}
	}
	rows := []struct {
		name   string
		mutate func(*RunBootstrap, *ChoreographyBootstrapOptions)
		want   string
	}{
		{name: "coordination endpoint", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) { b.CoordinationEndpoint = "" },
			want: bootstrapErrorsPrefix(bootstrapCoordinationEndpointInvalidErrorFormat)},
		{name: "algorithm version", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) { b.AlgorithmVersion = "" },
			want: bootstrapAlgorithmVersionMissingErrorText},
		{name: "join policy", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) { b.JoinPolicy.Authorized = nil },
			want: joinPolicyEmptyAuthorizedErrorMessage},
		{name: "attempt policy", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) {
			b.JoinPolicy.MaxAttempts = bootstrapErrorsMaxAttempts
		}, want: choreographyRetryPolicyMismatchError},
		{name: "return endpoint", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) { b.ReturnEndpoint = bootstrapErrorsPlainReturn },
			want: bootstrapReturnEndpointInvalidErrorText},
		{name: "tls pin", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) { b.ReturnCertSHA256 = "zz" },
			want: bootstrapTlsPinInvalidErrorText},
		{name: "repeated source", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) {
			source := b.PinnedInputs.Repositories[0]
			source.Name = bootstrapErrorsSourceName
			b.PinnedInputs.Repositories = []AssignmentRepository{source, source}
		}, want: bootstrapSourceInvalidErrorText},
		{name: "since anchor without source store", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) {
			b.PinnedInputs.SinceAnchor = &PinnedSinceAnchor{OID: fixture.planned}
		}, want: bootstrapSinceAnchorIncompleteErrorText},
		{name: "since anchor import", mutate: func(b *RunBootstrap, o *ChoreographyBootstrapOptions) {
			b.PinnedInputs.SinceAnchor = &PinnedSinceAnchor{OID: bootstrapErrorsMissingOID}
			o.SinceSourceDir = filepath.Join(t.TempDir(), "missing.git")
		}, want: bootstrapErrorsPrefix(bootstrapSinceAnchorImportErrorFormat)},
		{name: "since source without anchor", mutate: func(_ *RunBootstrap, o *ChoreographyBootstrapOptions) {
			o.SinceSourceDir = fixture.mailbox.store
		}, want: bootstrapSinceAnchorUnexpectedErrorText},
		{name: "native ref without object", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) {
			b.PinnedInputs.NativeRefs = []PinnedNativeRef{refTo("", "")}
		}, want: bootstrapNativeRefInvalidErrorText},
		{name: "native ref without tag source", mutate: func(b *RunBootstrap, _ *ChoreographyBootstrapOptions) {
			b.PinnedInputs.NativeRefs = []PinnedNativeRef{refTo(fixture.snapshot, "")}
		}, want: bootstrapTagSourceInventoryIncompleteErrorText},
		{name: "tag source of another object", mutate: func(b *RunBootstrap, o *ChoreographyBootstrapOptions) {
			b.PinnedInputs.NativeRefs = []PinnedNativeRef{refTo(fixture.snapshot, "")}
			o.TagSources = []ChoreographyTagSource{{Name: bootstrapErrorsRefName, Object: fixture.planned, SourceDir: fixture.mailbox.store}}
		}, want: bootstrapTagSourceMismatchErrorText},
		{name: "tag source store without the object", mutate: func(b *RunBootstrap, o *ChoreographyBootstrapOptions) {
			b.PinnedInputs.NativeRefs = []PinnedNativeRef{refTo(bootstrapErrorsMissingOID, "")}
			o.TagSources = []ChoreographyTagSource{{Name: bootstrapErrorsRefName, Object: bootstrapErrorsMissingOID,
				SourceDir: fixture.mailbox.store}}
		}, want: "execution: inspecting pinned tag " + bootstrapErrorsRefName},
		{name: "lightweight tag claims a peeled target", mutate: func(b *RunBootstrap, o *ChoreographyBootstrapOptions) {
			b.PinnedInputs.NativeRefs = []PinnedNativeRef{refTo(fixture.snapshot, fixture.planned)}
			o.TagSources = []ChoreographyTagSource{{Name: bootstrapErrorsRefName, Object: fixture.snapshot,
				Peeled: fixture.planned, SourceDir: fixture.mailbox.store}}
		}, want: bootstrapTagTargetMismatchErrorText},
		{name: "tag source without native ref", mutate: func(_ *RunBootstrap, o *ChoreographyBootstrapOptions) {
			o.TagSources = []ChoreographyTagSource{{Name: bootstrapErrorsRefName, Object: fixture.snapshot}}
		}, want: bootstrapTagSourceUnexpectedErrorText},
		{name: "document limit", mutate: func(_ *RunBootstrap, o *ChoreographyBootstrapOptions) {
			o.MaxDocumentBytes = bootstrapErrorsTinyLimit
		}, want: bootstrapDocumentLimitErrorText},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			bootstrap := fixture.bootstrap()
			opts := ChoreographyBootstrapOptions{Bootstrap: bootstrap,
				MaxDocumentBytes: bootstrapErrorsLimitBytes, MaxTagBytes: bootstrapErrorsLimitBytes}
			row.mutate(bootstrap, &opts)
			oid, err := fixture.mailbox.mailbox.PrepareChoreographyBootstrap(t.Context(), opts)
			require.ErrorContains(t, err, row.want)
			require.Empty(t, oid)
			require.Empty(t, bootstrap.TagClosurePacks, "a refused bootstrap carries no closure pack")
		})
	}
	var missing *GitMailbox
	require.Empty(t, missing.ObjectStoreDir())
	require.Equal(t, fixture.mailbox.store, fixture.mailbox.mailbox.ObjectStoreDir())
}

// TestBootstrapErrorsReadRejectsEverySignedButInvalidBootstrap signs one
// bootstrap commit per row whose content breaks one rule, and reads it back:
// the signature alone never makes it trusted.
func TestBootstrapErrorsReadRejectsEverySignedButInvalidBootstrap(t *testing.T) {
	fixture := newBootstrapErrorsFixture(t)
	mailbox := fixture.mailbox.mailbox
	type signed struct {
		kind    MessageKind
		parents []string
		carried []gitx.TreeEntry
	}
	normal := func() signed { return signed{kind: choreographyBootstrapKind, parents: []string{fixture.snapshot}} }
	ref := func(object, peeled string) []PinnedNativeRef {
		return []PinnedNativeRef{{Name: bootstrapErrorsRefName, Object: object, Peeled: peeled}}
	}
	rows := []struct {
		name   string
		mutate func(*RunBootstrap, *signed)
		reason RejectReason
	}{
		{name: "another message kind", mutate: func(_ *RunBootstrap, s *signed) { s.kind = choreographyLedgerKind }, reason: ReasonChain},
		{name: "unknown protocol", mutate: func(b *RunBootstrap, _ *signed) { b.Protocol = bootstrapErrorsBadProtocol }, reason: ReasonUnreadable},
		{name: "unknown mode", mutate: func(b *RunBootstrap, _ *signed) { b.Mode = "bootstrap-errors-mode" }, reason: ReasonDistributionMode},
		{name: "no run", mutate: func(b *RunBootstrap, _ *signed) { b.Run = "" }, reason: ReasonUnreadable},
		{name: "algorithm version", mutate: func(b *RunBootstrap, _ *signed) { b.AlgorithmVersion = "" }, reason: ReasonChain},
		{name: "return endpoint", mutate: func(b *RunBootstrap, _ *signed) { b.ReturnEndpoint = bootstrapErrorsPlainReturn }, reason: ReasonChain},
		{name: "tls pin", mutate: func(b *RunBootstrap, _ *signed) { b.ReturnCertSHA256 = "zz" }, reason: ReasonChain},
		{name: "repeated source", mutate: func(b *RunBootstrap, _ *signed) {
			source := b.PinnedInputs.Repositories[0]
			source.Name = bootstrapErrorsSourceName
			b.PinnedInputs.Repositories = []AssignmentRepository{source, source}
		}, reason: ReasonChain},
		{name: "snapshot of another planned head", mutate: func(b *RunBootstrap, _ *signed) {
			b.PinnedInputs.Repositories[0].PlannedHead = fixture.snapshot
		}, reason: ReasonChain},
		{name: "since anchor of another repository", mutate: func(b *RunBootstrap, _ *signed) {
			b.PinnedInputs.SinceAnchor = &PinnedSinceAnchor{Repository: bootstrapErrorsSourceName, OID: fixture.planned}
		}, reason: ReasonChain},
		{name: "since anchor not in the store", mutate: func(b *RunBootstrap, _ *signed) {
			b.PinnedInputs.SinceAnchor = &PinnedSinceAnchor{OID: bootstrapErrorsMissingOID}
		}, reason: ReasonChain},
		{name: "native ref without object", mutate: func(b *RunBootstrap, _ *signed) {
			b.PinnedInputs.NativeRefs = ref("", "")
		}, reason: ReasonChain},
		{name: "closure pack without blob", mutate: func(b *RunBootstrap, _ *signed) {
			b.TagClosurePacks = []ChoreographyTagPackCarrier{{}}
		}, reason: ReasonChain},
		{name: "unexpected tree entry", mutate: func(_ *RunBootstrap, s *signed) {
			s.carried = []gitx.TreeEntry{{Mode: gitx.TreeModeFile, Type: "blob", OID: fixture.blob, Name: "extra"}}
		}, reason: ReasonChain},
		{name: "native ref object missing", mutate: func(b *RunBootstrap, _ *signed) {
			b.PinnedInputs.NativeRefs = ref(bootstrapErrorsMissingOID, "")
		}, reason: ReasonChain},
		{name: "native blob ref without closure pack", mutate: func(b *RunBootstrap, _ *signed) {
			b.PinnedInputs.NativeRefs = ref(fixture.blob, "")
		}, reason: ReasonChain},
		{name: "lightweight ref claims a peeled target", mutate: func(b *RunBootstrap, _ *signed) {
			b.PinnedInputs.NativeRefs = ref(fixture.snapshot, fixture.planned)
		}, reason: ReasonChain},
		{name: "parents differ from the carriers", mutate: func(_ *RunBootstrap, s *signed) { s.parents = nil }, reason: ReasonChain},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			bootstrap, commit := fixture.bootstrap(), normal()
			row.mutate(bootstrap, &commit)
			document, err := json.Marshal(bootstrap)
			require.NoError(t, err)
			oid, err := mailbox.commitMessage(t.Context(), commit.kind, document, commit.parents, commit.carried)
			require.NoError(t, err)
			read, err := mailbox.ReadChoreographyBootstrap(t.Context(), oid, bootstrapErrorsLimitBytes, bootstrapErrorsLimitBytes)
			var rejection *Rejection
			require.ErrorAs(t, err, &rejection)
			require.Equal(t, row.reason, rejection.Reason)
			require.Equal(t, RunBootstrap{}, read)
		})
	}
	_, err := mailbox.ReadChoreographyBootstrap(t.Context(), "", bootstrapErrorsLimitBytes, bootstrapErrorsLimitBytes)
	require.EqualError(t, err, bootstrapReadIncompleteErrorText)
	_, err = mailbox.ReadChoreographyBootstrap(t.Context(), bootstrapErrorsMissingOID, bootstrapErrorsLimitBytes, bootstrapErrorsLimitBytes)
	require.Error(t, err, "an absent commit cannot be read")
}
