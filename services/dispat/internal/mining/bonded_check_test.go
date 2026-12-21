//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// faultyBondedChain refuses the step of a client's challenge that a test names.
type faultyBondedChain struct {
	*bondedChain
	announceErr, rememberErr, challengeErr error
}

func (c *faultyBondedChain) AnnounceInputs(ctx context.Context, id, location string) error {
	if c.announceErr != nil {
		return c.announceErr
	}
	return c.bondedChain.AnnounceInputs(ctx, id, location)
}

func (c *faultyBondedChain) RememberBonded(ctx context.Context, id string, record bondedRecord) error {
	if c.rememberErr != nil {
		return c.rememberErr
	}
	return c.bondedChain.RememberBonded(ctx, id, record)
}

func (c *faultyBondedChain) Challenge(ctx context.Context, id string) error {
	if c.challengeErr != nil {
		return c.challengeErr
	}
	return c.bondedChain.Challenge(ctx, id)
}

// TestAChallengeOfADifferingSampleIsSentOnlyAnnouncedAndJournaled pins the order of the client's challenge: the
// jury needs the announced offer, and the duty needs the journaled digest to appeal, so a challenge is never sent
// without both; every failed step leaves the payout challenged in words and logged as an error.
func TestAChallengeOfADifferingSampleIsSentOnlyAnnouncedAndJournaled(t *testing.T) {
	refused := errors.New("refused by the endpoint")
	for _, tc := range []struct {
		name         string
		faults       faultyBondedChain
		message      string
		isChallenged bool
	}{
		{"announcement fails", faultyBondedChain{announceErr: refused}, "bonded offer not announced, payout left unchallenged", false},
		{"journal fails", faultyBondedChain{rememberErr: refused}, "bonded challenge not journaled, payout left unchallenged", false},
		{"challenge fails", faultyBondedChain{challengeErr: refused}, "Sonic challenge not recorded", false},
		{"challenge sent", faultyBondedChain{}, "challenged a bonded payout whose re-execution differs", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inner := &bondedChain{}
			r, _, hash := bondedRound(t, inner)
			chain := tc.faults
			chain.bondedChain = inner
			r.chain = &chain
			var logs bytes.Buffer
			r.log = zerolog.New(&logs)
			r.sample = func() bool { return true }
			r.reexecute = func(context.Context, Work) ([32]byte, error) { return [32]byte{9}, nil }
			err := r.check(t.Context(), hash)
			require.ErrorContains(t, err, challengedResultError)
			require.Contains(t, logs.String(), tc.message)
			if !tc.isChallenged {
				require.ErrorIs(t, err, refused)
				require.Contains(t, logs.String(), `"level":"error"`)
			}
			if tc.isChallenged || tc.name == "challenge fails" {
				require.Equal(t, [32]byte{9}, *inner.records[r.job.JobID].Challenged, "the digest is journaled before the challenge is signed")
			}
			require.Equal(t, tc.isChallenged, len(inner.challenged) == 1)
		})
	}
}

func TestAnUnsampledBondedPayoutIsNeitherReexecutedNorChallenged(t *testing.T) {
	chain := &bondedChain{}
	r, _, hash := bondedRound(t, chain)
	r.sample = func() bool { return false }
	r.reexecute = func(context.Context, Work) ([32]byte, error) {
		t.Fatal("an unsampled payout is not re-executed")
		return [32]byte{}, nil
	}
	require.NoError(t, r.check(t.Context(), hash))
	r.sample = nil
	require.NoError(t, r.check(t.Context(), hash), "a node that samples nothing configures no sampler")
	require.Empty(t, chain.announced)
	require.Empty(t, chain.challenged)
}

// TestAPayoutChallengedByAnotherIsNotFinalForThisRound pins awaitFinal: a payout that left the challengeable state
// for a jury is not this round's success, and a chain without the bonded steps cannot finalize at all.
func TestAPayoutChallengedByAnotherIsNotFinalForThisRound(t *testing.T) {
	chain := &bondedChain{}
	r, _, hash := bondedRound(t, chain)
	chain.status = jobStatusDisputed
	require.EqualError(t, r.awaitFinal(t.Context(), hash), unpaidResultError)
	chain.status, chain.accepted = jobStatusAccepted, [32]byte{9}
	require.EqualError(t, r.awaitFinal(t.Context(), hash), unpaidResultError, "accepted for another digest")
	r.chain = &roundChain{status: jobStatusChallengeable}
	require.EqualError(t, r.awaitFinal(t.Context(), hash), unbondedChainError)
	require.EqualError(t, r.announce(t.Context()), unbondedChainError)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r.chain = &bondedChain{roundChain: roundChain{status: jobStatusChallengeable, accepted: hash}, finalizeAfter: 100}
	require.ErrorIs(t, r.awaitFinal(ctx, hash), context.Canceled, "a cancelled wait ends")
}

// interruptedJournalChain records the state of the context a challenge is journaled with.
type interruptedJournalChain struct {
	*bondedChain
	journaled  bool
	journalErr error
}

func (c *interruptedJournalChain) RememberBonded(ctx context.Context, id string, record bondedRecord) error {
	if record.Challenged != nil {
		c.journaled, c.journalErr = true, ctx.Err()
	}
	return c.bondedChain.RememberBonded(ctx, id, record)
}

// TestAChallengeOfAnInterruptedRunIsJournaledOnTheDetachedContext pins that the challenge record is written with
// the finalization context that outlives the interrupt: the journal lock honours the caller's context, so the
// run's cancelled one would fail the write at once and leave the payout unchallenged.
func TestAChallengeOfAnInterruptedRunIsJournaledOnTheDetachedContext(t *testing.T) {
	inner := &bondedChain{}
	r, _, hash := bondedRound(t, inner)
	chain := &interruptedJournalChain{bondedChain: inner}
	r.chain = chain
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	r.sample = func() bool { return true }
	r.reexecute = func(context.Context, Work) ([32]byte, error) {
		interrupt()
		return [32]byte{9}, nil
	}
	err := r.check(ctx, hash)
	require.ErrorContains(t, err, challengedResultError)
	require.True(t, chain.journaled, "the differing digest is journaled")
	require.NoError(t, chain.journalErr, "the challenge is journaled with a context that outlives the interrupt")
	require.Len(t, inner.challenged, 1)
}

// TestABondedSampleOutlivesTheJobDeadline pins that the payout sample runs on the delivery's context: a payment
// that lands near the job's deadline still leaves the sample the challenge window to re-execute and challenge.
func TestABondedSampleOutlivesTheJobDeadline(t *testing.T) {
	chain := &bondedChain{}
	r, _, hash := bondedRound(t, chain)
	r.delivery = t.Context()
	deadline, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	<-deadline.Done()
	r.sample = func() bool { return true }
	var sampleErr error
	r.reexecute = func(ctx context.Context, _ Work) ([32]byte, error) {
		sampleErr = ctx.Err()
		return [32]byte{9}, nil
	}
	require.ErrorContains(t, r.check(deadline, hash), challengedResultError)
	require.NoError(t, sampleErr, "the sample does not end at the job's deadline")
	require.Len(t, chain.challenged, 1)
}

// TestABondedSampleCutByShutdownWarnsOnceAndDoesNotChallenge: a sample whose delivery context ends logs one
// warning and leaves the payout unchallenged.
func TestABondedSampleCutByShutdownWarnsOnceAndDoesNotChallenge(t *testing.T) {
	chain := &bondedChain{}
	r, _, hash := bondedRound(t, chain)
	var logs bytes.Buffer
	r.log = zerolog.New(&logs)
	delivery, shutdown := context.WithCancel(t.Context())
	shutdown()
	r.delivery = delivery
	r.sample = func() bool { return true }
	r.reexecute = func(ctx context.Context, _ Work) ([32]byte, error) { return [32]byte{}, ctx.Err() }
	require.NoError(t, r.check(t.Context(), hash))
	require.Equal(t, 1, bytes.Count(logs.Bytes(), []byte(`"level":"warn"`)), logs.String())
	require.Contains(t, logs.String(), "bonded payout sample could not run")
	require.Empty(t, chain.challenged)
	require.Empty(t, chain.announced)
}
