// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"golang.org/x/crypto/nacl/box"
)

func TestPaidPartialAdmissionPreservesDeadlineCause(t *testing.T) {
	round := round{chain: &roundChain{}, approvalStarted: true, job: Work{Task: "build"}, admitted: []assignment{{oid: "confirmed"}}}
	err := round.unfilled(2, context.DeadlineExceeded)
	require.EqualError(t, err, `only 1 of 2 required miners claimed task "build" before the admission deadline`)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, errUnclaimed)
}

func TestGitQuorumErrorCountsOnlyOutcomesObservedInTime(t *testing.T) {
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	ctx := t.Context()
	deadline := time.Unix(100, 0)
	job := Work{ID: nonce(), Terms: Offer{Matches: 3, MaximumMiners: 3}, Task: "build"}
	missed := assignment{oid: "missed", deadline: deadline}
	onTime := assignment{oid: "on-time", deadline: deadline}
	late := assignment{oid: "late", deadline: deadline}
	onTimeRef, lateRef := job.ID+outcomeInfix+onTime.oid, job.ID+outcomeInfix+late.oid
	onTimeCommit, err := peer.publish(ctx, project.artifacts, onTimeRef, "outcome observed in time")
	require.NoError(t, err)
	lateCommit, err := peer.publish(ctx, project.artifacts, lateRef, "other outcome observed at the cutoff")
	require.NoError(t, err)
	round := round{mailbox: project, job: job, admitted: []assignment{missed, onTime, late}}
	round.rememberOutcome(outcomeRef{name: onTimeRef, commit: onTimeCommit}, deadline.Add(-time.Second))
	round.rememberOutcome(outcomeRef{name: lateRef, commit: lateCommit}, deadline)
	round.rememberOutcome(outcomeRef{name: lateRef + "@other", commit: lateCommit}, deadline.Add(-time.Second))
	err = round.replace(ctx, 0, job.Terms.Matches, time.Minute, errMissedDeadline)
	require.ErrorContains(t, err, "1 of 3 required results arrived")
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestFreeResultPushStopsAtAssignmentDeadline(t *testing.T) {
	checkFreeResultPushCancellation(t, false)
}

func TestFreeResultPushKeepsParentCancellation(t *testing.T) {
	checkFreeResultPushCancellation(t, true)
}

func checkFreeResultPushCancellation(t *testing.T, isParentCancelled bool) {
	t.Helper()
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	miner, mailbox, work := pickupFixture(t)
	public, _, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	work.Recipient = *public
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	pushStarted := filepath.Join(bin, "push-started")
	pushGate := filepath.Join(bin, "push-gate")
	require.NoError(t, exec.CommandContext(t.Context(), "mkfifo", pushGate).Run())
	t.Setenv("MINING_TEST_REAL_GIT", realGit)
	t.Setenv("MINING_TEST_PUSH_STARTED", pushStarted)
	t.Setenv("MINING_TEST_PUSH_GATE", pushGate)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(`#!/bin/sh
case "$*" in
 *' push '*'refs/heads/dispat-mining/'*'/outcome/'*)
   : > "$MINING_TEST_PUSH_STARTED"
   exec cat "$MINING_TEST_PUSH_GATE"
   ;;
esac
exec "$MINING_TEST_REAL_GIT" "$@"
`), 0o700))
	pickup := postPickup(t, mailbox, miner, work)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	done := make(chan struct{})
	var pickupErr error
	go func() {
		defer close(done)
		pickupErr = miner.pick(ctx, pickup)
	}()
	defer func() { cancel(); <-done }()
	var pending string
	require.Eventually(t, func() bool {
		refs, err := mailbox.list(ctx, mailbox.source, work.ID+"/pending/*")
		for _, commit := range refs {
			pending = commit
		}
		return err == nil && pending != ""
	}, 8*time.Second, 100*time.Millisecond)
	assignmentDuration := 8 * time.Second
	if isParentCancelled {
		assignmentDuration = time.Duration(work.Terms.TimeoutSeconds) * time.Second
	}
	_, err = mailbox.publish(ctx, mailbox.source, work.ID+"/assigned/"+pending, approval{
		Pending: pending, Deadline: time.Now().Add(assignmentDuration).Unix(),
	})
	require.NoError(t, err)
	if isParentCancelled {
		require.Eventually(t, func() bool {
			_, err := os.Stat(pushStarted)
			return err == nil
		}, assignmentDuration, 100*time.Millisecond)
		cancel()
	}
	<-done
	require.FileExists(t, pushStarted, "publication began before the assignment expired")
	if isParentCancelled {
		require.ErrorIs(t, pickupErr, context.Canceled)
	} else {
		require.EqualError(t, pickupErr, fmt.Sprintf(lateOutcomeFormat, pending))
	}
	refs, err := mailbox.list(t.Context(), mailbox.artifacts, work.ID+outcomeInfix+"*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestGitQuorumRemembersResultWhileAdmittingAnotherMiner(t *testing.T) {
	ctx := t.Context()
	project, _ := localMailbox(t)
	project.artifacts = filepath.Join(t.TempDir(), "artifacts.git")
	_, err := project.git(ctx, nil, "init", "--bare", "--quiet", project.artifacts)
	require.NoError(t, err)
	early, next := roundPeer(t), roundPeer(t)
	public, secret, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	job := Work{ID: nonce(), Recipient: *public, Terms: Offer{Matches: 2, MaximumMiners: 2, IsPrivate: true, TimeoutSeconds: 30}}
	advert := nonce()
	seat := assignment{key: early.identity(), oid: nonce(), deadline: time.Now().Add(time.Minute)}
	result := outcome{Offer: advert, Approval: seat.oid, Success: true}
	ciphertext, err := result.seal(*public)
	require.NoError(t, err)
	ref := job.ID + outcomeInfix + seat.oid
	commit, err := early.publish(ctx, project.artifacts, ref, ciphertext)
	require.NoError(t, err)
	_, err = next.publish(ctx, project.artifacts, job.ID+"/pending/"+nonce(), proposal{Offer: advert, Name: "next"})
	require.NoError(t, err)
	round := round{mailbox: project, job: job, advert: advert, secret: secret, log: zerolog.Nop(),
		admitted: []assignment{seat}, seen: map[string]bool{}, keys: map[string]string{"next": next.identity()}}
	require.NoError(t, round.admit(ctx, 2))
	require.Equal(t, next.identity(), round.admitted[1].key)
	require.True(t, round.hasObservedTimelyOutcome(seat), "admission observed the earlier miner's result")
	require.False(t, round.seen[commit], "an outcome is never processed as a proposal")
	// Put the cutoff between admission's observation and the outcome read without waiting on the clock.
	round.admitted[0].deadline = time.Now()
	require.NoError(t, round.receive(ctx, &round.admitted[0]))
	require.NotEmpty(t, round.admitted[0].hash)
}

func TestGitQuorumDoesNotFallBackAfterUnclaimedRetry(t *testing.T) {
	project, _ := localMailbox(t)
	first, second := roundPeer(t), roundPeer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	done := make(chan struct{})
	cfg := &models.MarketplaceConfig{Scheduling: &models.Scheduling{Fallback: "local"},
		MinerKeys: map[string]string{"first": first.identity(), "second": second.identity()}}
	session := &Session{cfg: cfg, attempts: 2, key: project.private, admission: 8 * time.Second, log: zerolog.Nop()}
	job := Work{ID: nonce(), Project: testMailboxURL, Run: "test", Task: "build", Attempt: 1, Count: 1,
		Terms: Offer{IsPrivate: true, Matches: 2, MaximumMiners: 2, TimeoutSeconds: 20, Reward: zeroReward}}
	var attemptErr error
	go func() {
		defer close(done)
		_, attemptErr = session.attempt(ctx, job)
	}()
	defer func() { cancel(); <-done }()
	offer, advert := roundOffer(t, ctx, first, project.identity(), "")
	pending, err := first.publish(ctx, first.artifacts, offer.ID+"/pending/"+nonce(), proposal{Name: "first", Offer: advert})
	require.NoError(t, err)
	_, err = second.publish(ctx, second.artifacts, offer.ID+"/pending/"+nonce(), proposal{Name: "second", Offer: advert})
	require.NoError(t, err)
	var accepted approval
	id, err := first.await(ctx, first.source, offer.ID+"/assigned/"+pending, project.identity(), &accepted)
	require.NoError(t, err)
	ciphertext, err := (outcome{Offer: advert, Approval: id}).seal(offer.Recipient)
	require.NoError(t, err)
	_, err = first.publish(ctx, first.artifacts, offer.ID+outcomeInfix+id, ciphertext)
	require.NoError(t, err)
	retry, _ := roundOffer(t, ctx, first, project.identity(), advert)
	require.Equal(t, 2, retry.Attempt)
	<-done
	require.ErrorIs(t, attemptErr, errSettledFailure)
	require.ErrorContains(t, attemptErr, "no miner claimed the task before the admission deadline")
	require.False(t, session.IsLocalFallback(models.Mining{Placement: "preferMiner"}, attemptErr))
}
