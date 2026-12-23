// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// outputListingCounter counts the git commands of a store that list one tree.
type outputListingCounter struct {
	tree     string
	listings atomic.Int64
}

func (c *outputListingCounter) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte(`"ls-tree"`)) && bytes.Contains(line, []byte(c.tree)) {
		c.listings.Add(1)
	}
	return len(line), nil
}

// outputResultFixture is a first node that awaits one Result with a declared
// output, and that Result as its node returns it.
type outputResultFixture struct {
	store    *gitx.LocalGitx
	broker   *FirstNodeBroker
	proposal ChoreographyResultProposal
	pack     *os.File
	manifest *OutputManifest
	// validate holds a manifest to what the first node expects of the Result.
	validate func(context.Context, *gitx.LocalGitx, *OutputManifest) error
}

func newOutputResultFixture(t testing.TB) outputResultFixture {
	t.Helper()
	fixture, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: "0123456789abcdef0123456789abcdef",
			AdmissionSeconds: choreographyTestAdmissionSeconds,
			Tasks:            []ChoreographyTaskSpec{{Task: "build"}}, OutputRoots: []string{"dist"}})
	validate := func(ctx context.Context, store *gitx.LocalGitx, manifest *OutputManifest) error {
		_, err := ValidateOutputs(ctx, store, manifest, OutputExpectation{Run: binding.Run,
			PlanDigest: binding.PlanDigest, Generation: binding.Generation, Task: spec.Task, Attempt: 1,
			Roots: []string{"dist"}, Limits: testLimits})
		return err
	}
	persist.opts.VerifyResult = func(ctx context.Context, _ ChoreographyResultProposal, result Result, store *gitx.LocalGitx) error {
		return validate(ctx, store, result.Outputs)
	}
	broker, err := RecoverFirstNodeBroker(t.Context(), choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task, Attempt: 1,
		Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: "listings-claim"}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)

	const body = "verified build output\n"
	plumbing := gitx.NewPlumbing(fixture.git)
	blob := plumbing.HashObject(t.Context(), strings.NewReader(body))
	dist := plumbing.MakeTree(t.Context(), []gitx.TreeEntry{{Mode: gitx.TreeModeFile, Type: "blob", OID: blob, Name: "a.txt"}})
	outputs := plumbing.MakeTree(t.Context(), []gitx.TreeEntry{{Mode: gitx.TreeModeDir, Type: "tree", OID: dist, Name: "dist"}})
	require.NoError(t, plumbing.Err())
	manifest := &OutputManifest{Protocol: ProtocolVersion, Run: binding.Run, PlanDigest: binding.PlanDigest,
		Generation: binding.Generation, Task: spec.Task, Attempt: 1, Node: "node-a", Package: "pkg",
		Platform: Platform{OS: "linux", Arch: "amd64", Dispat: "test"}, Roots: []string{"dist"},
		Entries: []ManifestEntry{{Path: "dist/a.txt", Type: EntryFile, Mode: EntryModeFile,
			Size: int64(len(body)), SHA256: digestOf(body)}},
		Files: 1, Bytes: int64(len(body)), OutputTree: outputs}
	manifest.Digest = CalculateManifestDigest(manifest)
	proposal, pack := prepareChoreographyFixturePickupResult(t, fixture, choreographyFixturePickupResult{
		Claim: claim, Accepted: accepted, ProposalID: "listings-result",
		Result: Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindBuild, Run: binding.Run,
			Generation: binding.Generation, PlanDigest: binding.PlanDigest, Task: spec.Task, Attempt: 1,
			Node: "node-a", Branch: spec.Branch}, Status: StatusSucceeded, Outputs: manifest},
		Outputs: []gitx.TreeEntry{{Mode: gitx.TreeModeDir, Type: "tree", OID: outputs, Name: outputsDir}}})
	return outputResultFixture{store: fixture.git, broker: broker, proposal: proposal, pack: pack,
		manifest: manifest, validate: validate}
}

// BenchmarkResultOutputListings measures how often the first node asks git to
// list the output tree of one Result, from its acceptance to the admission of
// its outputs.
func BenchmarkResultOutputListings(b *testing.B) {
	var listings int64
	for range b.N {
		b.StopTimer()
		f := newOutputResultFixture(b)
		counter := &outputListingCounter{tree: f.manifest.OutputTree}
		f.store.Log = zerolog.New(counter).Level(zerolog.TraceLevel)
		b.StartTimer()

		receipt, err := f.broker.AcceptResult(b.Context(), f.proposal, f.pack)
		require.NoError(b, err)
		require.True(b, receipt.Accepted)
		require.NoError(b, f.validate(b.Context(), f.store, f.manifest), "the admission of the outputs")

		b.StopTimer()
		listings += counter.listings.Load()
		b.StartTimer()
	}
	b.ReportMetric(float64(listings)/float64(b.N), "tree-listings/result")
}
