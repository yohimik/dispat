// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	coordinatorErrorsEndpoint    = "https://git.example/coordination.git"
	coordinatorErrorsOther       = "https://git.example/other.git"
	coordinatorErrorsLocal       = "first"
	coordinatorErrorsPeer        = "peer"
	coordinatorErrorsMode        = "compilation"
	coordinatorErrorsAuthorityID = "00112233445566778899aabbccddeeff"
	coordinatorErrorsLimit       = 1 << 20
)

func TestCoordinatorErrorsCanonicalMailboxRefusesAnotherAuthority(t *testing.T) {
	tests := []struct {
		name        string
		coordinator func() *Coordinator
		mailbox     *GitMailbox
		endpoint    string
		want        string
	}{
		{name: "no coordinator", coordinator: func() *Coordinator { return nil },
			mailbox: &GitMailbox{endpoint: coordinatorErrorsEndpoint}, endpoint: coordinatorErrorsEndpoint,
			want: coordinatorCanonicalMailboxUnavailableError},
		{name: "mailbox of another endpoint", coordinator: func() *Coordinator { return &Coordinator{} },
			mailbox: &GitMailbox{endpoint: coordinatorErrorsOther}, endpoint: coordinatorErrorsEndpoint,
			want: coordinatorCanonicalMailboxUnavailableError},
		{name: "set after bootstrap", coordinator: func() *Coordinator { return &Coordinator{BootstrapOID: "bootstrap"} },
			mailbox: &GitMailbox{endpoint: coordinatorErrorsEndpoint}, endpoint: coordinatorErrorsEndpoint,
			want: coordinatorCanonicalMailboxUnavailableError},
		{name: "peer link names another endpoint",
			coordinator: func() *Coordinator {
				return &Coordinator{Links: []Link{{Name: coordinatorErrorsPeer, Endpoint: coordinatorErrorsOther}}}
			},
			mailbox: &GitMailbox{endpoint: coordinatorErrorsEndpoint}, endpoint: coordinatorErrorsEndpoint,
			want: `worker "peer" names a different coordination endpoint`},
		{name: "local name taken by a peer mailbox",
			coordinator: func() *Coordinator {
				return &Coordinator{Local: LocalNode{Name: coordinatorErrorsLocal},
					mailboxes: map[string]*GitMailbox{coordinatorErrorsLocal: {endpoint: coordinatorErrorsEndpoint}}}
			},
			mailbox: &GitMailbox{endpoint: coordinatorErrorsEndpoint}, endpoint: coordinatorErrorsEndpoint,
			want: coordinatorMailboxCollisionError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := test.coordinator()
			require.ErrorContains(t, c.SetCanonicalChoreographyMailbox(test.endpoint, test.mailbox), test.want)
			if c != nil && test.want != coordinatorMailboxCollisionError {
				require.Empty(t, c.CanonicalEndpoint, "a refused mailbox is not adopted")
			}
		})
	}
}

func TestCoordinatorErrorsCanonicalMailboxIsAdoptedOnce(t *testing.T) {
	c := &Coordinator{Local: LocalNode{Name: coordinatorErrorsLocal},
		Links: []Link{{Name: coordinatorErrorsPeer, Endpoint: coordinatorErrorsEndpoint}}}
	mailbox := &GitMailbox{endpoint: coordinatorErrorsEndpoint}
	require.NoError(t, c.SetCanonicalChoreographyMailbox(coordinatorErrorsEndpoint, mailbox))
	require.Equal(t, coordinatorErrorsEndpoint, c.CanonicalEndpoint)
	require.Same(t, mailbox, c.mailboxes[coordinatorErrorsLocal])
	require.NoError(t, c.SetCanonicalChoreographyMailbox(coordinatorErrorsEndpoint, mailbox), "the same mailbox again is no collision")
}

func TestCoordinatorErrorsJoinReportMeetsTheRunsFloor(t *testing.T) {
	report := func() *NodeReport {
		return &NodeReport{Protocol: ChoreographyProtocolVersion, OS: "linux", Arch: "amd64", Capacity: 1,
			AuthorityID: coordinatorErrorsAuthorityID, Limits: TransferLimits{MaxFiles: coordinatorErrorsLimit,
				MaxBytes: coordinatorErrorsLimit, MaxManifestBytes: coordinatorErrorsLimit, MaxPackBytes: coordinatorErrorsLimit}}
	}
	tests := []struct {
		name   string
		report func() *NodeReport
		want   string
	}{
		{name: "no report", report: func() *NodeReport { return nil }, want: coordinatorLateJoinPlatformError},
		{name: "no platform", want: coordinatorLateJoinPlatformError,
			report: func() *NodeReport { r := report(); r.Arch = ""; return r }},
		{name: "another protocol", want: "a node that does not implement the same protocol cannot be sent work",
			report: func() *NodeReport { r := report(); r.Protocol = ProtocolVersion - 1; return r }},
		{name: "no capacity", want: "reports a capacity of 0",
			report: func() *NodeReport { r := report(); r.Capacity = 0; return r }},
		{name: "no slot authority", want: coordinatorMissingSlotAuthorityError,
			report: func() *NodeReport { r := report(); r.AuthorityID = "short"; return r }},
		{name: "smaller pack ceiling", want: "is 1 and this run's is 1048576",
			report: func() *NodeReport { r := report(); r.Limits.MaxPackBytes = 1; return r }},
	}
	c := &Coordinator{Mode: coordinatorErrorsMode, Limits: TransferLimits{MaxFiles: coordinatorErrorsLimit,
		MaxBytes: coordinatorErrorsLimit, MaxManifestBytes: coordinatorErrorsLimit, MaxPackBytes: coordinatorErrorsLimit}}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorContains(t, c.CheckChoreographyJoinReport(test.report()), test.want)
		})
	}
	require.NoError(t, c.CheckChoreographyJoinReport(report()))
	var missing *Coordinator
	require.ErrorContains(t, missing.CheckChoreographyJoinReport(report()), coordinatorLateJoinPlatformError)
}
