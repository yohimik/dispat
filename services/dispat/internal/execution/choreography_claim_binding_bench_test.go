// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const claimBindingBenchMaximumProposals = 8

// BenchmarkClaimBindingProposals: two peers read one feed position and
// propose different ready tasks; the first node decides them in order, and a
// refused peer refreshes and proposes again. It reports proposals and
// first-node Git processes per accepted claim under the earlier rule
// (protocol 3) and the dependency rule (protocol 5).
func BenchmarkClaimBindingProposals(b *testing.B) {
	for _, run := range []struct {
		name     string
		protocol int
	}{{"protocol-3", ChoreographyProtocolVersion}, {"protocol-5", ChoreographyDependencyScopedProtocolVersion}} {
		b.Run(run.name, func(b *testing.B) {
			var proposals, claims, invocations int64
			for range b.N {
				b.StopTimer()
				f := newClaimBindingFixture(b, run.protocol, 2)
				pending := []ChoreographyClaimProposal{f.proposal(b, claimBindingPeerA, "a"),
					f.proposal(b, claimBindingPeerB, "b")}
				before := gitx.GitInvocations()
				b.StartTimer()
				for attempt := 0; len(pending) > 0 && attempt < claimBindingBenchMaximumProposals; attempt++ {
					proposal := pending[0]
					pending = pending[1:]
					proposals++
					receipt, err := f.broker.AcceptClaim(b.Context(), proposal)
					if err != nil {
						b.Fatal(err)
					}
					if receipt.Accepted {
						claims++
						continue
					}
					b.StopTimer()
					pending = append(pending, f.proposal(b, proposal.Node, proposal.Task))
					b.StartTimer()
				}
				b.StopTimer()
				invocations += int64(gitx.GitInvocations() - before)
				if len(pending) != 0 {
					b.Fatalf("%d proposals were never accepted", len(pending))
				}
				b.StartTimer()
			}
			b.ReportMetric(float64(proposals)/float64(claims), "proposals/claim")
			b.ReportMetric(float64(invocations)/float64(claims), "git-invocations/claim")
		})
	}
}
