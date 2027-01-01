// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	random "math/rand/v2"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"golang.org/x/crypto/nacl/box"
)

const (
	unreadableArtifactsRepositoryFormat = "cannot read artifacts repository: %w"
	minerAdmissionFormat                = "miner admission: %w"
	unmatchedQuorumError                = "no matching miner quorum, settlement disputed"
	unmatchedGitQuorumFormat            = "no matching miner quorum: the results of %d miners disagree"
	missedAssignmentFormat              = "miner %s (key %s) sent no usable result for assignment %s of task %q: %w; %d of %d required results arrived"
	unfilledAdmissionFormat             = "only %d of %d required miners claimed task %q before the admission deadline"
	unreplacedMinerFormat               = "%w; no other miner claimed the task before the admission deadline"
	reputationFloorFormat               = "miners proposed, but no proposal met the reputation floor of minReputation %d%s before the admission deadline (%d skipped)"
	completedJobsFloorFormat            = " and minimumCompletedJobs %d"
	belowFloorFormat                    = "%w; proposals below the reputation floor of minReputation %d%s were skipped (%d)"
	belowFloorMessage                   = "skipped a miner proposal below the reputation floor"
	allBelowFloorMessage                = "every miner proposal was below the reputation floor"
	minerReplacementFormat              = "miner replacement: %w"
	unresolvedSettlementFormat          = "unresolved financial settlement for %s: %w"
	unresolvedBondedSettlementFormat    = "unresolved bonded settlement for %s: %w"
	gitOnlyRoundMessage                 = "free task for pinned miners runs over Git alone: no Sonic job is opened and no transaction is sent"
)

var (
	errUnclaimed      = errors.New("no miner claimed the task before the admission deadline")
	errSettledFailure = errors.New("miner reported command failure")
	errSilentMiner    = errors.New("confirmed miner published no outcome before its deadline")
	errMissedDeadline = missedDeadlineError{}
)

const (
	// A miner publishes its outcome right after the commit transaction; allow for Git propagation.
	outcomeGrace           = 2 * time.Minute
	verifiedSuffix         = "/verified"
	unverifiedFailureError = "miner failure claim does not carry the evidence of the run it sealed"
	// Paid miners release their artifacts after settlement; wait this long for the first good delivery.
	deliveryTimeout           = 10 * time.Minute
	undeliveredArtifactsError = "no paid miner delivered artifacts that match the accepted digest"
	// Escrow recovery after a failed job is finalization: it must outlive the run's cancellation.
	releaseTimeout = 3 * time.Minute
)

type round struct {
	factory         marketapi.Factoryx
	approvalStarted bool
	*mailbox
	log      zerolog.Logger
	chain    Chainx
	job      Work
	advert   string
	secret   *[32]byte
	keys     map[string]string
	admitted []assignment
	// dropped holds the keys of Git-only miners whose seat was given up: they are not admitted again.
	dropped []string
	// belowFloor counts the Git-only proposals skipped for the reputation floor.
	belowFloor int
	seen       map[string]bool
	// delivery outlives the job deadline: a quorum paid at expiry still delivers its artifacts.
	delivery context.Context
	// deliveryWindow is how long paid miners have to deliver; zero means deliveryTimeout.
	deliveryWindow time.Duration
	// sample decides whether a bonded payout is re-executed; reexecute runs it. Both are nil for pinned jobs.
	sample    func() bool
	reexecute func(context.Context, Work) ([32]byte, error)
	// finalPollInterval overrides the profile's bonded poll in tests.
	finalPollInterval time.Duration
	// firstSeen is when this node first saw each Git-only outcome, by ref name and commit.
	firstSeen map[outcomeRef]time.Time
}

type outcomeRef struct{ name, commit string }

type assignment struct {
	key, oid, wallet, name string
	deadline               time.Time
	result                 outcome
	hash                   [32]byte
}

func (r *round) perform(ctx context.Context, admission time.Duration) (_ outcome, failure error) {
	var empty outcome
	if err := r.job.checkGroupedStage(); err != nil {
		return empty, err
	}
	if len(r.job.Listings) != 0 && r.job.Terms.IsBonded {
		return empty, errors.New(bondedListingError)
	}
	// Probe only this job's refs: listing every evidence ref fails once a repository holds thousands.
	if _, err := r.list(ctx, r.artifacts, r.job.refRoot()+"/*"); err != nil {
		return empty, fmt.Errorf(unreadableArtifactsRepositoryFormat, err)
	}
	public, secret, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return empty, err
	}
	r.secret = secret
	r.job.Recipient = *public
	t := r.job.Terms
	r.job.ExpiresAt = time.Now().Add(t.lifetimeFor(admission, miningTimingOf(r.chain).Job)).Unix()
	r.delivery = ctx
	ctx, cancel := context.WithDeadline(ctx, time.Unix(r.job.ExpiresAt, 0))
	defer cancel()
	if r.chain == nil {
		r.log.Debug().Msg(gitOnlyRoundMessage)
	} else {
		r.job.JobID, err = r.chain.Open(ctx, r.job)
		if err != nil {
			return empty, err
		}
		defer func() {
			if failure != nil {
				r.release(ctx)
			}
		}()
	}
	r.advert, err = r.publish(ctx, r.source, r.job.offerRef(), r.job.offerBody())
	if err != nil {
		return empty, err
	}
	defer r.retire(ctx)
	defer r.prune(ctx)
	r.log.Info().Str("job", r.job.JobID).Str("offer", r.advert).Msg("opened miner assignment")
	r.seen = map[string]bool{}
	// A seat given up over Git alone is one fewer for a disagreement.
	for needed := t.Matches; needed+len(r.dropped) <= t.MaximumMiners; needed++ {
		first := len(r.admitted)
		wait, stop := context.WithTimeout(ctx, admission)
		err = r.admit(wait, needed)
		if err != nil && errors.Is(wait.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			err = r.unfilled(needed, err)
		}
		stop()
		if err != nil {
			return empty, fmt.Errorf(minerAdmissionFormat, err)
		}
		if err = r.receiveAll(ctx, first, needed, admission); err != nil {
			return empty, err
		}
		for _, candidate := range r.admitted {
			matches := 0
			for _, other := range r.admitted {
				if candidate.hash == other.hash {
					matches++
				}
			}
			if matches >= t.Matches {
				return r.settle(ctx, candidate)
			}
		}
		r.log.Warn().Int("miners", needed).Msg("independent miner results disagree")
		if r.chain != nil && t.IsBonded {
			return empty, r.escalate(ctx)
		}
		if r.chain != nil && needed < t.MaximumMiners {
			// The contract opens a slot beyond the quorum only for a disagreement the client records.
			if err := r.chain.RecordDisagreement(ctx, r.job.JobID); err != nil {
				return empty, err
			}
		}
	}
	if r.chain == nil {
		return empty, fmt.Errorf(unmatchedGitQuorumFormat, len(r.admitted))
	}
	return empty, errors.New(unmatchedQuorumError)
}

// unfilled says how far admission got when its deadline passed. Only a task no miner was approved for is
// unclaimed, and may fall back to local work.
func (r *round) unfilled(needed int, cause error) error {
	floor, completed := r.job.Terms.MinimumReputation, ""
	if r.job.MinimumCompletedJobs > 0 {
		completed = fmt.Sprintf(completedJobsFloorFormat, r.job.MinimumCompletedJobs)
	}
	switch {
	case !r.approvalStarted && r.belowFloor == 0:
		return errUnclaimed
	case !r.approvalStarted:
		r.log.Warn().Int("proposals", r.belowFloor).Int("minReputation", floor).Int("minimumCompletedJobs", r.job.MinimumCompletedJobs).Msg(allBelowFloorMessage)
		return unclaimedError{fmt.Errorf(reputationFloorFormat, floor, completed, r.belowFloor)}
	}
	err := fmt.Errorf(unfilledAdmissionFormat, len(r.admitted), needed, r.job.Task)
	if r.belowFloor > 0 {
		err = fmt.Errorf(belowFloorFormat, err, floor, completed, r.belowFloor)
	}
	return unfilledAdmissionError{error: err, cause: cause}
}

// Preserve admission's original error classification while giving the user the claimed and required counts.
type unfilledAdmissionError struct {
	error
	cause error
}

func (e unfilledAdmissionError) Unwrap() error { return e.cause }

// unclaimedError is admission that approved no miner, for a reason more precise than errUnclaimed's.
type unclaimedError struct{ error }

func (e unclaimedError) Is(target error) bool {
	return target == errUnclaimed
}

// A fresh listing after the deadline could count late results and extend a finished round.
func (r *round) unanswered(missed assignment, cause error) error {
	arrived := 0
	for _, a := range r.admitted {
		if a.oid == missed.oid {
			continue
		}
		if a.hash != ([32]byte{}) || r.hasObservedTimelyOutcome(a) {
			arrived++
		}
	}
	return fmt.Errorf(missedAssignmentFormat, missed.name, shortKey(missed.key), shortObject(missed.oid), r.job.Task, cause, arrived, r.job.Terms.Matches)
}

// shortKey is the start of a miner's public key: enough to tell pinned keys apart in an error.
func shortKey(key string) string {
	return key[:min(len(key), 8)]
}

func shortObject(oid string) string {
	return oid[:min(len(oid), 12)]
}

// Only the coordinator can remove its own exact offer. Leave all signed
// decisions and results reachable for independent reconciliation.
func (r *round) retire(ctx context.Context) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	name := r.job.offerRef()
	ref := branchRoot + name
	_, err := r.git(cleanup, nil, "push", "--force-with-lease="+ref+":"+r.advert, r.source, ":"+ref)
	if err != nil {
		refs, readErr := r.list(cleanup, r.source, name)
		if readErr != nil || refs[name] != "" {
			r.log.Error().Err(errors.Join(err, readErr)).Str("offer", r.advert).Msg("offer cleanup requires reconciliation")
		}
	}
}

// receiveAll reads the outcomes of the miners admitted since first. On Sonic, a
// miner that stays silent past its deadline is timed out and replaced while
// admission is still possible. Over Git alone, a miner that misses its deadline
// or returns no usable result gives up its seat to the next proposing miner,
// while the offer has a seat left.
func (r *round) receiveAll(ctx context.Context, first, needed int, admission time.Duration) error {
	for i := first; i < len(r.admitted); {
		err := r.receive(ctx, &r.admitted[i])
		if err == nil {
			i++
			continue
		}
		if r.chain == nil {
			if err := r.replace(ctx, i, needed, admission, err); err != nil {
				return err
			}
			continue
		}
		if !errors.Is(err, errSilentMiner) {
			return err
		}
		silent := r.admitted[i]
		if err := r.chain.TimeoutAssignment(ctx, r.job.JobID, silent.wallet); err != nil {
			return errors.Join(errSilentMiner, err)
		}
		r.log.Warn().Str("assignment", silent.oid).Msg("replacing a silent miner")
		r.admitted = slices.Delete(r.admitted, i, i+1)
		wait, stop := context.WithTimeout(ctx, admission)
		err = r.admit(wait, needed)
		stop()
		if err != nil {
			return fmt.Errorf(minerReplacementFormat, errors.Join(errSilentMiner, err))
		}
	}
	return nil
}

// replace gives up the Git-only seat of the miner at i, which earns nothing, and
// admits the next proposing miner. Seats given up count against the offer's
// maximum miners, and the round's own deadline still bounds the whole task.
func (r *round) replace(ctx context.Context, i, needed int, admission time.Duration, cause error) error {
	missed := r.admitted[i]
	if ctx.Err() != nil || len(r.admitted)+len(r.dropped) >= r.job.Terms.MaximumMiners {
		return r.unanswered(missed, cause)
	}
	r.log.Warn().Err(cause).Str("assignment", missed.oid).Str("miner", missed.name).Msg("replacing a miner that returned no usable result")
	r.dropped = append(r.dropped, missed.key)
	r.admitted = slices.Delete(r.admitted, i, i+1)
	wait, stop := context.WithTimeout(ctx, admission)
	defer stop()
	if err := r.admit(wait, needed); err != nil {
		if errors.Is(wait.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf(unreplacedMinerFormat, r.unanswered(missed, cause))
		}
		return fmt.Errorf(minerReplacementFormat, errors.Join(r.unanswered(missed, cause), err))
	}
	return nil
}

// release returns the escrow of a job that failed. It runs after the job
// context may be done, so it uses a bounded detached context.
func (r *round) release(ctx context.Context) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	released, err := r.chain.Release(cleanup, r.job.JobID, true)
	if err != nil {
		r.log.Error().Err(err).Str("job", r.job.JobID).Msg("Sonic escrow of a failed job requires a refund")
		return
	}
	if !released {
		r.log.Warn().Str("job", r.job.JobID).Msg("Sonic escrow stays locked until the job expires")
		return
	}
	r.log.Info().Str("job", r.job.JobID).Msg("Sonic escrow of a failed job refunded")
}

// prune deletes this job's working refs once the job is over; only the signed
// decision under /verified stays. Evidence refs would otherwise grow without
// bound in the artifacts repository.
func (r *round) prune(ctx context.Context) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	for _, remote := range []string{r.artifacts, r.source} {
		refs, err := r.list(cleanup, remote, r.job.refRoot()+"/*", r.job.refRoot()+"/*/*")
		if err != nil {
			r.log.Warn().Err(err).Msg("mining evidence not pruned")
			continue
		}
		deletions := []string{"push", remote}
		for name := range refs {
			if name == r.job.refRoot()+verifiedSuffix || name == r.job.offerRef() {
				continue
			}
			deletions = append(deletions, ":"+branchRoot+name)
		}
		if len(deletions) == len([]string{"push", remote}) {
			continue
		}
		if _, err := r.git(cleanup, nil, deletions...); err != nil {
			r.log.Warn().Err(err).Msg("mining evidence not pruned")
		}
	}
}

type candidate struct {
	proposal
	key, id string
	score   int
}

type minerScorex interface {
	MinerScore(context.Context, string) (int, error)
}

// candidates reads the new proposals of this poll. On Sonic it orders them by
// the miner's on-chain score, then by name: map order is random, so many
// cheap identities of one operator would otherwise win seats by chance.
func (r *round) candidates(ctx context.Context, refs map[string]string) []candidate {
	var found []candidate
	for ref, id := range refs {
		if r.seen[id] {
			continue
		}
		var p proposal
		key, err := r.read(ctx, r.artifacts, ref, id, &p)
		if err != nil || p.Offer != r.advert || p.Name == "" {
			r.seen[id] = true
			continue
		}
		c := candidate{proposal: p, key: key, id: id}
		if scorer, ok := r.chain.(minerScorex); ok && p.Wallet != "" {
			if c.score, err = scorer.MinerScore(ctx, p.Wallet); err != nil {
				continue
			}
		}
		found = append(found, c)
	}
	slices.SortFunc(found, func(a, b candidate) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.Name, b.Name)
	})
	return found
}

// A first miner can answer while the admission window is still open for another seat.
// Read those outcomes with the proposals so timely results are visible during that wait.
func (r *round) listProposals(ctx context.Context) (map[string]string, error) {
	patterns := []string{r.job.refRoot() + "/pending/*"}
	if r.chain == nil {
		for _, a := range r.admitted {
			patterns = append(patterns, r.job.refRoot()+outcomeInfix+a.oid)
		}
	}
	refs, err := r.list(ctx, r.artifacts, patterns...)
	if err != nil {
		return nil, err
	}
	if len(patterns) > 1 {
		now := time.Now()
		for _, name := range patterns[1:] {
			if commit := refs[name]; commit != "" {
				r.rememberOutcome(outcomeRef{name: name, commit: commit}, now)
				delete(refs, name)
			}
		}
	}
	return refs, nil
}

const (
	admissionPollReserve     = 2
	admissionPollDivisor     = 4
	minimumAdmissionPollWait = 100 * time.Millisecond
)

func (r *round) admit(ctx context.Context, count int) error {
	interval := miningTimingOf(r.chain).PollInterval
	deadline, hasDeadline := ctx.Deadline()
	for {
		if err := ctx.Err(); r.chain == nil && err != nil {
			return err
		}
		refs, err := r.listProposals(ctx)
		if err != nil {
			return err
		}
		for _, c := range r.candidates(ctx, refs) {
			p, key, id := c.proposal, c.key, c.id
			// A proposal counts as seen once weighed: one read while the quorum filled stays a candidate for the
			// slot a recorded disagreement opens later.
			r.seen[id] = true
			if len(r.job.Miners) > 0 && !slices.Contains(r.job.Miners, p.Name) {
				continue
			}
			if (len(r.keys) > 0 || r.job.Terms.IsPrivate) && r.keys[p.Name] != key {
				continue
			}
			if slices.ContainsFunc(r.admitted, func(a assignment) bool { return key == a.key || (a.wallet != "" && a.wallet == p.Wallet) }) || slices.Contains(r.dropped, key) {
				continue
			}
			if key == r.identity() {
				continue
			}
			if r.chain == nil {
				h, _, _, err := r.history(ctx, key)
				if err != nil {
					return err
				}
				if h.Score < r.job.Terms.MinimumReputation || h.Completed < r.job.MinimumCompletedJobs {
					r.belowFloor++
					r.log.Debug().Str("miner", p.Name).Int("reputation", h.Score).Int("completed", h.Completed).Int("minReputation", r.job.Terms.MinimumReputation).Int("minimumCompletedJobs", r.job.MinimumCompletedJobs).Msg(belowFloorMessage)
					continue
				}
			}
			if r.chain != nil {
				if !verifyProposal(p, key, r.factory) {
					continue
				}
				if err := verifyMinerHistory(ctx, r.chain, p.Wallet, r.job.MinimumCompletedJobs); err != nil {
					r.log.Debug().Err(err).Msg("miner does not meet completion requirement")
					continue
				}
				// A proposal without a live reservation costs its author nothing; never let it end admission.
				if err := r.chain.Confirm(ctx, r.job.JobID, p.Wallet); err != nil {
					r.log.Debug().Err(err).Str("miner", p.Name).Msg("miner proposal has no confirmable reservation")
					continue
				}
			}
			r.approvalStarted = true
			deadline := time.Now().Unix() + int64(r.job.Terms.TimeoutSeconds)
			oid, err := r.publish(ctx, r.source, r.job.refRoot()+"/assigned/"+id, approval{Pending: id, Deadline: deadline})
			if err != nil {
				return err
			}
			r.log.Info().Str("assignment", oid).Str("miner", p.Name).Bool(freeLogField, r.job.Terms.isFree()).Msg("assigned miner")
			r.admitted = append(r.admitted, assignment{key: key, oid: oid, wallet: p.Wallet, name: p.Name, deadline: time.Unix(deadline, 0)})
			if len(r.admitted) == count {
				return nil
			}
		}
		wait := interval
		if r.chain == nil && hasDeadline {
			// Leave time for another Git observation and for fetching any proposal it finds.
			if remaining := time.Until(deadline); remaining/admissionPollReserve < interval {
				wait = min(interval, max(minimumAdmissionPollWait, remaining/admissionPollDivisor))
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (r *round) receive(ctx context.Context, a *assignment) error {
	parent := ctx
	var ciphertext []byte
	if r.chain == nil {
		if err := r.awaitOutcome(ctx, *a, &ciphertext); err != nil {
			return err
		}
	} else {
		wait, cancel := context.WithDeadline(ctx, a.deadline.Add(graced(outcomeGrace)))
		defer cancel()
		ctx = wait
		if _, err := r.await(ctx, r.artifacts, r.job.refRoot()+claimInfix+a.oid, a.key, &ciphertext); err != nil {
			// The deadline can fall while a Git read of the evidence runs; that read then ends killed, not with
			// the context's error. The deadline decides, whichever error the read returned.
			if parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return deadlineError(true)
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	result, err := openSealedArtifacts(ciphertext, &r.job.Recipient, r.secret)
	if err != nil {
		return err
	}
	if result.Offer != r.advert || result.Approval != a.oid {
		return errors.New(badSignature)
	}
	if !result.Success {
		return r.excuse(parent, *a, result)
	}
	if r.chain != nil {
		// A Sonic claim states the digest; the artifacts arrive only after the contract paid it.
		if result.Digest == ([32]byte{}) || len(result.Artifacts) > 0 {
			return errors.New(badSignature)
		}
		a.result, a.hash = result, result.Digest
		return nil
	}
	if err = result.validate(r.job.Outputs); err != nil {
		return err
	}
	a.result = result
	a.hash, err = result.digest(r.job)
	return err
}

// awaitOutcome waits for a Git-only miner's outcome until its approval's deadline: no contract enforces that
// cutoff, so this node does. Each poll lists every outcome of the round and records when this node first saw each
// one. Outcomes are read one miner at a time, so one published in time while an earlier miner was awaited still
// counts, and one this node first saw after its deadline never does.
func (r *round) awaitOutcome(ctx context.Context, a assignment, into *[]byte) error {
	ref := r.job.refRoot() + outcomeInfix + a.oid
	wait, cancel := context.WithDeadline(ctx, a.deadline)
	defer cancel()
	listing := wait
	if wait.Err() != nil {
		// The deadline passed while an earlier miner was awaited: one look tells whether this outcome was seen in time.
		listing = ctx
	}
	for {
		refs, err := r.list(listing, r.artifacts, r.job.refRoot()+outcomeInfix+"*")
		if err == nil {
			now := time.Now()
			for name, commit := range refs {
				r.rememberOutcome(outcomeRef{name: name, commit: commit}, now)
			}
			if id := refs[ref]; id != "" && r.firstSeen[outcomeRef{name: ref, commit: id}].Before(a.deadline) {
				key, err := r.read(ctx, r.artifacts, ref, id, into)
				if err == nil && key != a.key {
					err = errors.New(badSignature)
				}
				return err
			}
		}
		// The deadline can fall while a listing runs; that listing then ends killed, not with the context's error.
		// The deadline decides, whichever error the listing returned.
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case wait.Err() != nil:
			return deadlineError(false)
		case err != nil:
			return err
		}
		select {
		case <-wait.Done():
		case <-time.After(miningTimingOf(r.chain).PollInterval):
		}
	}
}

func (r *round) rememberOutcome(ref outcomeRef, now time.Time) {
	if r.firstSeen == nil {
		r.firstSeen = map[outcomeRef]time.Time{}
	}
	if _, ok := r.firstSeen[ref]; !ok {
		r.firstSeen[ref] = now
	}
}

func (r *round) hasObservedTimelyOutcome(a assignment) bool {
	name := r.job.refRoot() + outcomeInfix + a.oid
	for ref, observed := range r.firstSeen {
		if ref.name == name && observed.Before(a.deadline) {
			return true
		}
	}
	return false
}

// missedDeadlineError is a Git-only assignment's passed deadline. It is still a context deadline: the read ran out of
// time.
type missedDeadlineError struct{}

func (missedDeadlineError) Error() string { return "its assignment deadline passed" }

func (missedDeadlineError) Is(target error) bool { return target == context.DeadlineExceeded }

// deadlineError is how a miner's passed deadline ends its outcome's read: on Sonic it is a silent miner, timed out
// and replaced; a Git-only approval has no contract to enforce its cutoff, and the read simply ran out of time.
func deadlineError(isSonic bool) error {
	if isSonic {
		return errSilentMiner
	}
	return errMissedDeadline
}

// excuse releases a miner whose signed failure outcome matches the evidence it
// reported on chain; an unmatched report times out like a missed deadline.
func (r *round) excuse(ctx context.Context, a assignment, result outcome) error {
	if r.chain == nil {
		return errSettledFailure
	}
	// Excuse only evidence this node has verified: the claim's evidence is the hash of the run it sealed,
	// and ExcuseFailure checks that the same hash is the one reported on chain.
	evidence, err := result.failureEvidence(r.job)
	if err != nil {
		return err
	}
	if result.Digest != evidence {
		return errors.Join(errSettledFailure, errors.New(unverifiedFailureError))
	}
	if err := r.chain.ExcuseFailure(ctx, r.job.JobID, a.wallet, evidence); err != nil {
		return errors.Join(errSettledFailure, err)
	}
	return errSettledFailure
}

func (r *round) settle(ctx context.Context, winner assignment) (outcome, error) {
	var empty outcome
	hash := winner.hash
	if r.chain != nil {
		if len(r.admitted) < r.job.Terms.MaximumMiners {
			if err := r.chain.Seal(ctx, r.job.JobID); err != nil {
				return empty, err
			}
		}
		if err := r.awaitPayment(ctx, hash); err != nil {
			return empty, fmt.Errorf(unresolvedSettlementFormat, r.job.JobID, err)
		}
		// A bonded payout is sampled, then final only after its window: miners deliver after that.
		if r.job.Terms.IsBonded {
			if err := r.check(ctx, hash); err != nil {
				return empty, err
			}
			if err := r.awaitFinal(ctx, hash); err != nil {
				return empty, fmt.Errorf(unresolvedBondedSettlementFormat, r.job.JobID, err)
			}
		}
	}
	// A bonded payout is final only after its window, long past the job's deadline: the proof is published on
	// the delivery's context like the collection, each Git command keeping its own bound.
	publication := ctx
	if r.job.Terms.IsBonded && r.delivery != nil {
		publication = r.delivery
	}
	proof, err := r.publish(publication, r.source, r.job.refRoot()+verifiedSuffix, hash)
	if err != nil {
		return empty, err
	}
	if r.chain == nil {
		for _, matching := range r.admitted {
			if matching.hash != hash {
				continue
			}
			if err := r.credit(ctx, matching.key, proof); err != nil {
				return empty, err
			}
		}
		r.log.Info().Str("gross", r.job.Terms.Reward).Int("miners", len(r.admitted)).Msg("accepted miner artifacts")
		return winner.result, nil
	}
	r.log.Info().Str("gross", r.job.Terms.Reward).Int("miners", len(r.admitted)).Msg("accepted miner artifacts")
	return r.collectPaid(ctx, hash)
}

// finalPoll paces awaitFinal: a challenge window lasts an hour or more.
func (r *round) finalPoll() time.Duration {
	if r.finalPollInterval != 0 {
		return r.finalPollInterval
	}
	return paced(miningTimingOf(r.chain).BondedPollInterval)
}

// awaitFinal finalizes an unchallenged bonded payout once its window has passed; anyone may, so a miner can be
// first. It outlives the run's deadline like the delivery does.
func (r *round) awaitFinal(ctx context.Context, hash [32]byte) error {
	if r.delivery != nil {
		ctx = r.delivery
	}
	bonded, ok := r.chain.(bondedChainx)
	if !ok {
		return errors.New(unbondedChainError)
	}
	for {
		status, paid, err := r.chain.Settlement(ctx, r.job.JobID)
		if err != nil {
			return err
		}
		if status == jobStatusAccepted && paid == hash {
			return nil
		}
		if status != jobStatusChallengeable {
			return errors.New(unpaidResultError)
		}
		if step, err := bonded.Advance(ctx, r.job.JobID); err != nil {
			r.log.Debug().Err(err).Str("step", step).Msg("bonded payout not yet final")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.finalPoll()):
		}
	}
}

// announce publishes the bonded offer on chain, so the jury can re-execute it.
func (r *round) announce(ctx context.Context) error {
	bonded, ok := r.chain.(bondedChainx)
	if !ok {
		return errors.New(unbondedChainError)
	}
	location, err := offerLocation(r.job)
	if err != nil {
		return err
	}
	return bonded.AnnounceInputs(ctx, r.job.JobID, location)
}

// check re-executes a bonded payout with the configured probability and challenges it when the digest
// differs. The challenge outlives the run: it bonds the jury's fees from the run budget.
func (r *round) check(ctx context.Context, hash [32]byte) error {
	if r.sample == nil || r.reexecute == nil || !r.sample() {
		r.log.Debug().Msg("bonded payout not sampled")
		return nil
	}
	// The sample runs on the delivery's context like awaitFinal: it ends at the re-execution's own bounds or at
	// shutdown, not at the job's deadline. Nothing ties it to the challenge window yet.
	reexecution := ctx
	if r.delivery != nil {
		reexecution = r.delivery
	}
	digest, err := r.reexecute(reexecution, r.job)
	if err != nil {
		r.log.Warn().Err(err).Msg("bonded payout sample could not run; the payout stays unchallenged")
		return nil
	}
	if digest == hash {
		r.log.Info().Msg("bonded payout sample matches the paid digest")
		return nil
	}
	finalization, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	// The jury re-executes the offer the client announces; a challenge without it would fail for want of evidence.
	if err := r.announce(finalization); err != nil {
		r.log.Error().Err(err).Msg("bonded offer not announced, payout left unchallenged")
		return errors.Join(errors.New(challengedResultError), err)
	}
	// The digest is journaled first, so this node's client duty appeals a ruling that upholds the paid digest
	// against it, also after a restart.
	location, err := offerLocation(r.job)
	if err == nil {
		err = r.chain.(bondedChainx).RememberBonded(finalization, r.job.JobID, bondedRecord{Location: location, Challenged: &digest})
	}
	if err != nil {
		r.log.Error().Err(err).Msg("bonded challenge not journaled, payout left unchallenged")
		return errors.Join(errors.New(challengedResultError), err)
	}
	if err := r.chain.(bondedChainx).Challenge(finalization, r.job.JobID); err != nil {
		r.log.Error().Err(err).Msg("Sonic challenge not recorded")
		return errors.Join(errors.New(challengedResultError), err)
	}
	r.log.Warn().Str("job", r.job.JobID).Msg("challenged a bonded payout whose re-execution differs")
	return errors.New(challengedResultError)
}

// escalate sends a bonded job whose results disagree to the jury. Anyone may, so the miners' duty loops and
// a later start of this node finish it when the job outlives this run.
func (r *round) escalate(ctx context.Context) error {
	failure := errors.New(disagreedBondedError)
	bonded, ok := r.chain.(bondedChainx)
	if !ok {
		return failure
	}
	if err := r.announce(ctx); err != nil {
		r.log.Warn().Err(err).Msg("bonded offer not announced; the miners' duty loops announce it")
	}
	for {
		// A miner's duty may escalate first: once the job left the open state the jury has it, whoever sent it.
		if status, _, err := r.chain.Settlement(ctx, r.job.JobID); err == nil && status != jobStatusOpen {
			r.log.Warn().Str("status", status).Msg("a disagreeing bonded job is with the jury")
			return failure
		}
		step, err := bonded.Advance(ctx, r.job.JobID)
		if err == nil && step != "" {
			r.log.Warn().Str("step", step).Msg("sent a disagreeing bonded job to the jury")
			return failure
		}
		select {
		case <-ctx.Done():
			return failure
		case <-time.After(miningTimingOf(r.chain).PollInterval):
		}
	}
}

// awaitPayment settles the quorum as soon as the contract allows. The client
// settles first and its miners only after their fallback delay, but a miner may
// still settle it first: anyone can, so an accepted job with this digest is
// success.
func (r *round) awaitPayment(ctx context.Context, hash [32]byte) error {
	for {
		status, paid, err := r.chain.Settlement(ctx, r.job.JobID)
		if err != nil {
			return err
		}
		// A bonded quorum is settled once it is challengeable: its payout waits for the window.
		if (status == jobStatusAccepted || status == jobStatusChallengeable && r.job.Terms.IsBonded) && paid == hash {
			r.forgetOpened(ctx)
			return nil
		}
		if status != jobStatusOpen {
			return errors.New(unpaidResultError)
		}
		ready, err := r.chain.IsAcceptable(ctx, r.job.JobID, hash)
		if err != nil {
			return err
		}
		if ready {
			if err := r.chain.Accept(ctx, r.job.JobID, hash); err != nil {
				r.log.Debug().Err(err).Msg("Sonic acceptance not confirmed, reading the job again")
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(miningTimingOf(r.chain).PollInterval):
		}
	}
}

// openedJournalx is a chain that journals the jobs its client opened until they are settled.
type openedJournalx interface {
	ForgetOpened(context.Context, string) error
}

// forgetOpened drops the opened record of a pinned job a miner settled: the client's own acceptance drops it, and
// without this it would stay until the next run recovers it. A bonded job stays journaled until it is final.
func (r *round) forgetOpened(ctx context.Context) {
	journal, ok := r.chain.(openedJournalx)
	if !ok || r.job.Terms.IsBonded {
		return
	}
	if err := journal.ForgetOpened(ctx, r.job.JobID); err != nil {
		r.log.Warn().Err(err).Str("job", r.job.JobID).Msg("settled Sonic job not removed from the opened jobs; the next run removes it")
	}
}

// collectPaid waits for the paid miners together and installs the first
// delivery whose artifacts hash to the paid digest. A miner that delivers other
// artifacts is disputed at once; when nobody delivers a valid result, every paid
// miner that let its whole window pass without delivering is disputed too.
func (r *round) collectPaid(ctx context.Context, hash [32]byte) (outcome, error) {
	if r.delivery != nil {
		ctx = r.delivery
	}
	window := r.deliveryWindow
	if window == 0 {
		window = graced(deliveryTimeout)
	}
	wait, cancel := context.WithTimeout(ctx, window)
	defer cancel()
	pending := map[string]assignment{}
	var patterns []string
	for _, a := range r.admitted {
		if a.hash == hash {
			pending[r.job.refRoot()+"/outcome/"+a.oid] = a
			patterns = append(patterns, r.job.refRoot()+"/outcome/"+a.oid)
		}
	}
	var invalid []disputed
	for len(pending) > 0 {
		refs, err := r.list(wait, r.artifacts, patterns...)
		if err != nil {
			break
		}
		for ref, id := range refs {
			a, ok := pending[ref]
			if !ok {
				continue
			}
			delete(pending, ref)
			result, evidence, err := r.delivered(wait, a, ref, id, hash)
			if err == nil {
				r.dispute(ctx, invalid)
				return result, nil
			}
			r.log.Warn().Err(err).Str("assignment", a.oid).Msg("paid miner delivered artifacts that differ from the paid digest")
			invalid = append(invalid, disputed{a, evidence})
		}
		select {
		case <-wait.Done():
			return outcome{}, r.undelivered(ctx, invalid, pending)
		case <-time.After(miningTimingOf(r.chain).PollInterval):
		}
	}
	return outcome{}, r.undelivered(ctx, invalid, pending)
}

type disputed struct {
	assignment
	evidence [32]byte
}

// undelivered disputes every paid miner once no valid delivery arrived: those
// that sent other artifacts and those that sent nothing during the whole window.
func (r *round) undelivered(ctx context.Context, invalid []disputed, silent map[string]assignment) error {
	missing := sha256.Sum256([]byte(undeliveredArtifactsError))
	for _, a := range silent {
		invalid = append(invalid, disputed{a, missing})
	}
	r.dispute(ctx, invalid)
	return errors.New(undeliveredArtifactsError)
}

// dispute records each dispute with its own bounded context: the delivery
// window may already be over, and a dispute is the finalization of a paid job.
func (r *round) dispute(ctx context.Context, miners []disputed) {
	if r.job.Terms.IsBonded && len(miners) > 0 {
		// A delivery is no evidence on chain for a bonded job: its stake answers for the digest, not the transfer.
		r.log.Warn().Int("miners", len(miners)).Msg("bonded miners did not deliver the paid artifacts")
		return
	}
	for _, m := range miners {
		finalization, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
		if err := r.chain.Dispute(finalization, r.job.JobID, m.wallet, m.evidence); err != nil {
			r.log.Error().Err(err).Str("assignment", m.oid).Msg("Sonic dispute not recorded")
		}
		cancel()
	}
}

func (r *round) delivered(ctx context.Context, a assignment, ref, id string, hash [32]byte) (outcome, [32]byte, error) {
	var ciphertext []byte
	key, err := r.read(ctx, r.artifacts, ref, id, &ciphertext)
	evidence := sha256.Sum256(ciphertext)
	if err != nil {
		return outcome{}, evidence, err
	}
	if key != a.key {
		return outcome{}, evidence, errors.New(badSignature)
	}
	result, err := openSealedArtifacts(ciphertext, &r.job.Recipient, r.secret)
	if err != nil {
		return outcome{}, evidence, err
	}
	if err := result.validate(r.job.Outputs); err != nil {
		return outcome{}, evidence, err
	}
	digest, err := result.digest(r.job)
	if err != nil {
		return outcome{}, evidence, err
	}
	if result.Offer != r.advert || result.Approval != a.oid || !result.Success || digest != hash {
		return outcome{}, evidence, errors.New(badSignature)
	}
	return result, evidence, nil
}

func (s *Session) partition(ctx context.Context, job Work) (outcome, error) {
	var empty outcome
	dir, err := os.MkdirTemp("", "dispat-job-*")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(dir)
	repo := models.MinerRepository{URL: job.Project, ArtifactsRepository: job.ArtifactsRepository}
	m, err := newMailbox(ctx, dir, repo, s.key)
	if err != nil {
		return empty, err
	}
	log := s.log.With().Str("run", job.Run).Str("task", job.Task).Int("partition", job.Index).Int("attempt", job.Attempt).Logger()
	r := round{factory: s.factory, mailbox: m, chain: s.chain, job: job, log: log, keys: s.cfg.MinerKeys}
	if job.Terms.IsBonded {
		bonded, err := parseBonded(s.cfg.Bonded, miningTimingOf(s.chain).Job)
		if err != nil {
			return empty, err
		}
		r.sample = func() bool { return random.Float64() < bonded.ChallengeProbability }
		r.reexecute = sampleReexecution
	}
	return r.perform(ctx, s.admission)
}

// freeLogField marks the log line of a task taken with no reward.
const freeLogField = "free"

// isFree reports whether the offer pays no reward. A malformed reward is not free: Eligible refuses it.
func (t Offer) isFree() bool {
	reward, err := models.ParseSonicAmount(t.Reward)
	return err == nil && reward.Sign() == 0
}
