//go:build !tinygo

package mining

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

// Why the duty sweep leaves a disputed job this miner was paid for unappealed.
const (
	appealWithoutDelivery = "no delivery of this miner is journaled for the job"
	appealAlreadySent     = "this node already appealed"
	appealUnruled         = "the case is not ruled"
	appealNoConviction    = "the ruling does not convict the digest this miner committed"
	appealWindowClosed    = "the appeal window has closed by this machine's clock"
)

const (
	// DispatJury.JUROR_LOCK_MULTIPLE: a seat locks this many fees.
	jurorLockMultiple      = 11
	missingInputsError     = "no announced offer for this bonded job hashes to its recipe"
	invalidReexecutionWork = "bonded offer has no valid project, source, directory or platform"
	// Back off by one extra duty interval after repeated unresolved claim polls.
	jurorClaimRetryIntervals = 2
	// Duty ticks are an interval plus the sweep's work apart, so a window of two
	// intervals before claim close always holds a tick that polls.
	jurorFinalClaimPollIntervals = 2
)

var errMissingInputs = errors.New(missingInputsError)

func rememberBonded(ctx context.Context, chain Chainx, job Work) error {
	bonded, ok := chain.(bondedChainx)
	if !ok {
		return errors.New(unbondedChainError)
	}
	location, err := offerLocation(job)
	if err != nil {
		return err
	}
	return bonded.UpdateBonded(ctx, job.JobID, func(record *bondedRecord) { record.Location = location })
}

// rememberDelivery keeps a bonded outcome until its digest is paid: the duty sweep delivers it after finalize or a
// jury's verdict, never before, so a client cannot keep work it then gets refunded for.
func rememberDelivery(ctx context.Context, chain Chainx, box *mailbox, job Work, ref string, hash [32]byte, ciphertext []byte) error {
	bonded, ok := chain.(bondedChainx)
	if !ok {
		return errors.New(unbondedChainError)
	}
	location, err := offerLocation(job)
	if err != nil {
		return err
	}
	return bonded.UpdateBonded(ctx, job.JobID, func(record *bondedRecord) {
		record.Location = location
		record.Delivery = &bondedDelivery{Project: box.source, ArtifactsRepository: box.artifacts, Ref: ref, Hash: hash, Ciphertext: ciphertext}
	})
}

// rememberMirror journals the source mirror that holds a bonded job's source commit, for the duty to announce.
func rememberMirror(ctx context.Context, chain Chainx, job Work, mirror string) error {
	bonded, ok := chain.(bondedChainx)
	if !ok {
		return errors.New(unbondedChainError)
	}
	return bonded.UpdateBonded(ctx, job.JobID, func(record *bondedRecord) { record.Mirror = mirror })
}

// rememberPinnedDelivery journals a pinned outcome before its commitment: a miner restarted before the payout
// reveals the journaled commitment and its duty sweep delivers this outcome once the contract paid its digest.
func rememberPinnedDelivery(ctx context.Context, chain Chainx, box *mailbox, job Work, ref string, hash [32]byte, ciphertext []byte) error {
	journal, ok := chain.(bondedChainx)
	if !ok {
		return errors.New(unbondedChainError)
	}
	delivery := &bondedDelivery{Project: box.source, ArtifactsRepository: box.artifacts, Ref: ref, Hash: hash, Ciphertext: ciphertext}
	return journal.RememberBonded(ctx, job.JobID, bondedRecord{Delivery: delivery})
}

// forgetPinnedDelivery drops the journaled outcome of a pinned job this process delivered itself.
func forgetPinnedDelivery(ctx context.Context, chain Chainx, job Work) error {
	journal, ok := chain.(bondedChainx)
	if !ok {
		return errors.New(unbondedChainError)
	}
	return journal.ForgetBonded(ctx, job.JobID)
}

// sampleReexecution re-executes a bonded job for the first node with the default miner limits.
func sampleReexecution(ctx context.Context, work Work) ([32]byte, error) {
	limits, _, err := capacity(&models.MinerConfig{})
	if err != nil {
		return [32]byte{}, err
	}
	return reexecute(ctx, work, nil, limits, zerolog.Nop())
}

// reexecute runs a bonded job's offer in the pinned Docker runtime, from the project's public sources, and
// returns the digest an honest miner commits. A failing run yields the digest of a failure, which differs
// from any success.
func reexecute(ctx context.Context, work Work, mirrors []string, limits minerCapacity, log zerolog.Logger) (_ [32]byte, failure error) {
	if ValidateURL(work.Project) != nil || !filepath.IsLocal(work.Directory) || work.Platform != script.MinerPlatform || work.Terms.TimeoutSeconds <= 0 {
		return [32]byte{}, errors.New(invalidReexecutionWork)
	}
	dir, err := os.MkdirTemp("", "dispat-reexecute-*")
	if err != nil {
		return [32]byte{}, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			failure = errors.Join(failure, errStorageCleanup, err)
		}
	}()
	ctx, finish, err := watchStorage(ctx, dir, limits.storage)
	if err != nil {
		return [32]byte{}, err
	}
	defer func() {
		if err := finish(); err != nil {
			failure = errors.Join(failure, err)
		}
	}()
	checkStorage := func() error { _, err := remainingStorage(ctx, dir, limits.storage); return err }
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return [32]byte{}, err
	}
	box, err := newMailbox(ctx, dir, models.MinerRepository{URL: work.Project}, key)
	if err != nil {
		return [32]byte{}, err
	}
	var manifests manifestCache
	if err := manifests.verify(ctx, work); err != nil {
		return [32]byte{}, err
	}
	root, err := box.materializeFrom(ctx, work.Source, work.JobID, mirrors)
	if err != nil {
		return [32]byte{}, err
	}
	task, err := prepareRun(ctx, root, work, limits.MinerLimits, log)
	if err != nil {
		return [32]byte{}, err
	}
	attempt, stop := context.WithTimeout(ctx, time.Duration(work.Terms.TimeoutSeconds)*time.Second)
	defer stop()
	result, err := task.run(attempt, "reexecution-"+nonce(), checkStorage)
	if err != nil {
		return [32]byte{}, err
	}
	if !result.Success {
		result.Artifacts = nil
	}
	return result.digest(work)
}

type jurorClaimRetry struct {
	round    uint8
	claimEnd uint64
	after    time.Time
}

// duty keeps the bonded jobs this node staked on moving to their end and, for a juror, serves its seats.
type duty struct {
	market  *marketplace
	limits  minerCapacity
	log     zerolog.Logger
	isJuror bool
	// identityKeyEnv names the miner's Git signing key, used to deliver held results.
	identityKeyEnv string
	// cases are the juries this juror sits on.
	cases map[string]bool
	// revealed and claimed hold round + 1 once that round's vote was revealed or its tickets claimed.
	revealed, claimed map[string]uint8
	claimRetries      map[string]jurorClaimRetry
	appealed          map[string]bool
	// appealReasons holds why the sweep last left a disputed job unappealed, so each reason is traced once.
	appealReasons map[string]string
	// work runs this juror's re-executions beside the loop; decide is the re-execution it runs, verdict outside tests.
	work   *reexecutions
	decide func(context.Context, marketapi.JobView, marketapi.RoundView, uint64, zerolog.Logger) ([32]byte, error)
	// settling holds the jobs a live assignment of this process settles; settlers are the fallback settlers of the
	// open journaled pinned jobs the sweep settles itself, after a restart.
	settling *settlingJobs
	settlers map[string]*fallbackSettler
	// now is time.Now outside tests.
	now func() time.Time
}

func newDuty(market *marketplace, limits minerCapacity, cfg *models.MinerConfig, log zerolog.Logger) *duty {
	d := &duty{market: market, limits: limits, log: log, isJuror: cfg.Juror, identityKeyEnv: cfg.IdentityKeyEnv, cases: map[string]bool{},
		revealed: map[string]uint8{}, claimed: map[string]uint8{}, appealed: map[string]bool{}, appealReasons: map[string]string{}, work: newReexecutions(cfg.JuryReexecutions),
		settlers: map[string]*fallbackSettler{}, now: time.Now}
	d.decide = d.verdict
	return d
}

func serveDuty(ctx context.Context, cfg *models.MinerConfig, limits minerCapacity, settling *settlingJobs, log zerolog.Logger, factories ...marketapi.Factoryx) error {
	if cfg.Sonic == nil || cfg.Economics == nil {
		return nil
	}
	chain, err := MinerChain(ctx, cfg, log, factories...)
	if err != nil {
		return err
	}
	defer chain.Close()
	d := newDuty(chain.(*marketplace), limits, cfg, log)
	d.settling = settling
	defer d.work.stop()
	if d.isJuror {
		log.Info().Msg("serving jury duty for bonded jobs")
	}
	for {
		d.sweep(ctx)
		d.challengeSilenced(ctx)
		if d.isJuror {
			if err := d.serveJury(ctx); err != nil {
				log.Warn().Err(err).Msg("jury duty interrupted, retrying")
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(paced(d.market.MiningTiming().DutyInterval)):
		}
	}
}

// sweep finalizes, escalates, expires and resolves the journaled bonded jobs: none of these steps may depend
// on a counterparty.
func (d *duty) sweep(ctx context.Context) {
	records, err := d.market.BondedRecords(ctx)
	if err != nil {
		d.log.Warn().Err(err).Msg("journaled bonded jobs not read")
		return
	}
	// settling lists the journaled jobs that are not final; every other settler is dropped at the sweep's end,
	// whichever way its job ended or left the journal.
	settling := map[string]bool{}
	defer func() {
		for id := range d.settlers {
			if !settling[id] {
				delete(d.settlers, id)
			}
		}
	}()
	for id, record := range records {
		log := d.log.With().Str("job", id).Logger()
		job, err := d.market.client.Job(ctx, id)
		if err == nil && job.Status == jobStatusAccepted && record.Delivery != nil && job.Result == record.Delivery.Hash {
			if err := d.deliver(ctx, *record.Delivery); err != nil {
				log.Warn().Err(err).Bool("bonded", job.Bonded).Msg("paid journaled artifacts not yet delivered")
				continue
			}
			log.Info().Bool("bonded", job.Bonded).Msg("delivered paid journaled artifacts")
		}
		if errors.Is(err, marketapi.ErrUnknownJob) || err == nil && (job.Status == jobStatusAccepted || job.Status == jobStatusCancelled || job.Status == jobStatusExpired) {
			if err == nil {
				log.Info().Str("status", job.Status).Bool("bonded", job.Bonded).Msg("journaled job final, its record removed")
			}
			if err := d.market.ForgetBonded(ctx, id); err != nil {
				log.Warn().Err(err).Msg("bonded job record not removed")
			}
			delete(d.appealed, id)
			delete(d.appealReasons, id)
			continue
		}
		settling[id] = true
		if err != nil {
			log.Warn().Err(err).Msg("bonded job not read")
			continue
		}
		if job.Status == jobStatusOpen && !job.Bonded && record.Delivery != nil {
			d.settleFallback(ctx, id, job, record.Delivery.Hash, log)
		}
		hash := id
		if job.Status == jobStatusDisputed && record.Delivery == nil {
			d.leaveUnappealed(hash, log, appealWithoutDelivery, nil)
		}
		if job.Status == jobStatusDisputed && record.Delivery != nil && d.appealConviction(ctx, hash, job, record.Delivery.Hash, log) {
			// The appeal jury fetches the inputs again: announce them for it too.
			if err := d.announceInputs(ctx, id, record); err != nil {
				log.Warn().Err(err).Msg("bonded job inputs not announced to its appeal jury")
			}
		}
		if job.Status == jobStatusDisputed && !record.Announced {
			d.announce(ctx, id, record, log)
		}
		d.advance(ctx, id, log)
	}
}

// settleFallback settles a journaled pinned job whose client has not, by the rule a live assignment follows, so a
// miner restarted after its reveal is still paid before the expiry: it counts from the first acceptable sweep after
// the restart. A job a live assignment of this process settles is left to it, and an elapsed one to advance, which
// expires it.
func (d *duty) settleFallback(ctx context.Context, id string, job marketapi.JobView, hash [32]byte, log zerolog.Logger) {
	if d.settling.isHeld(id) || !d.now().Before(time.Unix(int64(job.ExpiresAt), 0)) {
		return
	}
	settler := d.settlers[id]
	if settler == nil {
		settler = newFallbackSettler(d.market, Work{JobID: id, ExpiresAt: int64(job.ExpiresAt)}, hash, log)
		settler.now = d.now
		d.settlers[id] = settler
	}
	settler.report(settler.settle(ctx))
}

// announce publishes a disputed job's inputs to its jury once and journals that it did.
func (d *duty) announce(ctx context.Context, id string, record bondedRecord, log zerolog.Logger) {
	if err := d.announceInputs(ctx, id, record); err != nil {
		log.Warn().Err(err).Msg("bonded job inputs not announced to its jury")
		return
	}
	log.Info().Bool("sourceMirror", record.Mirror != "").Msg("announced a disputed bonded job's inputs to its jury")
	// The record read at the start of the sweep may be stale: the miner's assignment journals its delivery
	// meanwhile, and writing that copy back would drop it.
	if err := d.market.UpdateBonded(ctx, id, func(current *bondedRecord) { current.Announced = true }); err != nil {
		log.Warn().Err(err).Msg("announcement of a bonded job's inputs not journaled")
	}
}

// announceInputs announces the job's offer and, when this miner mirrored its source, the mirror: a client that
// withholds its repository cannot leave the jury without inputs.
func (d *duty) announceInputs(ctx context.Context, id string, record bondedRecord) error {
	if err := d.market.AnnounceInputs(ctx, id, record.Location); err != nil {
		return err
	}
	if record.Mirror == "" {
		return nil
	}
	return d.market.AnnounceInputs(ctx, id, sourceLocation(record.Mirror))
}

// challengeSilenced looks at the jobs this miner committed to and never disclosed. When such a job was ended by the
// silence rule and the disclosers' digest differs from the one this miner's double run produced, it challenges that
// digest inside the window, so a wrong discloser is not paid from its lock.
func (d *duty) challengeSilenced(ctx context.Context) {
	client := d.market.client
	pending, err := client.PendingReveals(ctx)
	if err != nil {
		d.log.Warn().Err(err).Msg("journaled Sonic reveals not read")
		return
	}
	for _, result := range pending {
		id := result.JobID
		log := d.log.With().Str("job", id).Logger()
		job, err := client.Job(ctx, id)
		if err != nil {
			log.Warn().Err(err).Msg("job of a journaled commitment not read")
			continue
		}
		if job.Status != jobStatusSilenced {
			continue
		}
		end, err := client.ChallengeEnd(ctx, result.JobID)
		if err != nil {
			log.Warn().Err(err).Msg("challenge window of a silenced job not read")
			continue
		}
		if job.Result != result.Digest && uint64(time.Now().Unix()) < end {
			if _, err := client.Challenge(d.market.budget(ctx, job), result.JobID); err != nil {
				log.Error().Err(err).Msg("the disclosers' digest that differs from this miner's result was not challenged")
				continue
			}
			log.Warn().Msg("challenged the disclosers' digest of a job this miner left silent")
		}
		if err := client.ForgetReveal(ctx, result.JobID); err != nil {
			log.Warn().Err(err).Msg("journaled reveal not removed")
		}
	}
}

// appealConviction appeals a first-round conviction of the digest this miner committed after its own double run
// agreed: without the honest side's appeal a third of the jury's tickets would make a false challenge pay.
func (d *duty) appealConviction(ctx context.Context, id string, job marketapi.JobView, committed [32]byte, log zerolog.Logger) (isAppealed bool) {
	if d.appealed[id] {
		d.leaveUnappealed(id, log, appealAlreadySent, nil)
		return false
	}
	current, err := d.market.client.Case(ctx, id)
	if err != nil {
		log.Warn().Err(err).Msg("case of a disputed bonded job this miner was paid for not read")
		return false
	}
	isConviction := current.Paid == committed && current.FirstVerdict != committed
	switch {
	case current.Phase != marketapi.CaseRuled:
		d.leaveUnappealed(id, log, appealUnruled, &current)
		return false
	case !isConviction:
		d.leaveUnappealed(id, log, appealNoConviction, &current)
		return false
	case uint64(time.Now().Unix()) >= current.AppealEnd:
		d.leaveUnappealed(id, log, appealWindowClosed, &current)
		return false
	}
	if _, err := d.market.client.Appeal(d.market.budget(ctx, job), id); err != nil {
		log.Error().Err(err).Msg("conviction of this miner's reproduced result not appealed")
		return false
	}
	d.appealed[id] = true
	log.Warn().Msg("appealed a conviction of this miner's reproduced result")
	return true
}

// leaveUnappealed traces at debug why the sweep leaves a disputed job unappealed, once per change of reason, with
// the case values it compared when it read the case.
func (d *duty) leaveUnappealed(id string, log zerolog.Logger, reason string, current *marketapi.CaseView) {
	if d.appealReasons[id] == reason {
		return
	}
	d.appealReasons[id] = reason
	event := log.Debug().Str("reason", reason)
	if current != nil {
		event = event.Uint8("phase", uint8(current.Phase)).Uint8("round", current.Round).Uint64("appealEnd", current.AppealEnd).
			Int64("now", time.Now().Unix()).Str("paid", wireDigest(current.Paid)).Str("firstVerdict", wireDigest(current.FirstVerdict))
	}
	event.Msg("disputed bonded job not appealed by this miner")
}

// deliver publishes a held bonded outcome to the client's artifacts repository, signed by the miner's identity.
func (d *duty) deliver(ctx context.Context, delivery bondedDelivery) (failure error) {
	key, err := signingKey(d.identityKeyEnv)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "dispat-delivery-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			failure = errors.Join(failure, err)
		}
	}()
	box, err := newMailbox(ctx, dir, models.MinerRepository{URL: delivery.Project, ArtifactsRepository: delivery.ArtifactsRepository}, key)
	if err != nil {
		return err
	}
	_, err = box.publish(ctx, box.artifacts, delivery.Ref, delivery.Ciphertext)
	return err
}

func (d *duty) advance(ctx context.Context, id string, log zerolog.Logger) {
	step, err := d.market.Advance(ctx, id)
	if err != nil {
		log.Warn().Err(err).Str("step", step).Msg("bonded job step not confirmed")
		return
	}
	if step != "" {
		log.Info().Str("step", step).Msg("moved a bonded job on")
	}
}

func (d *duty) serveJury(ctx context.Context) error {
	client := d.market.client
	head, err := client.Head(ctx)
	if err != nil {
		return err
	}
	state, err := client.DutyState(ctx)
	if err != nil {
		return err
	}
	for _, id := range state.Cases {
		d.cases[id] = true
	}
	from := state.Next
	if from == 0 || from > head+1 {
		lookback := d.market.MiningTiming().DutyLookbackBlocks
		from = head - min(head, lookback)
	}
	if from <= head {
		seeded, err := client.SeededCases(ctx, from, head)
		if err != nil {
			return err
		}
		// A ticket holder records the seed of every case it could sit on, seated or not: a seed nobody draws
		// within a day lapses the round.
		opened, err := client.OpenedCases(ctx, from, head)
		if err != nil {
			return err
		}
		for _, round := range append(seeded, opened...) {
			d.cases[round.JobID] = true
		}
		state.Next = head + 1
	}
	// The cases are journaled before they are served, so a restart between finding a case and claiming or
	// voting in it still serves it.
	if err := d.saveDuty(ctx, client, state.Next); err != nil {
		return err
	}
	votes, err := client.PendingVotes(ctx)
	if err != nil {
		return err
	}
	journaled := map[string]marketapi.VoteRecord{}
	for _, vote := range votes {
		journaled[vote.JobID] = vote
		d.cases[vote.JobID] = true
	}
	for id := range d.cases {
		vote, hasVote := journaled[id]
		done, err := d.judge(ctx, id, head, vote, hasVote)
		if err != nil {
			d.log.Warn().Err(err).Str("job", id).Msg("jury seat not served")
			continue
		}
		if done {
			d.work.forget(id)
			delete(d.cases, id)
			delete(d.revealed, id)
			delete(d.claimed, id)
			delete(d.claimRetries, id)
			if err := client.ForgetVote(ctx, id); err != nil {
				return err
			}
		}
	}
	return d.saveDuty(ctx, client, state.Next)
}

func (d *duty) saveDuty(ctx context.Context, client marketapi.Runtimex, next uint64) error {
	state := marketapi.DutyProgress{Next: next}
	for id := range d.cases {
		state.Cases = append(state.Cases, id)
	}
	slices.Sort(state.Cases)
	return client.SaveDutyState(ctx, state)
}

// judge serves one case: it claims the signer's winning tickets while claims are open, re-executes and commits
// when it holds a seat, reveals the journaled vote, and moves the case on like anyone may. It reports when the
// case no longer concerns this juror.
func (d *duty) judge(ctx context.Context, id string, head uint64, vote marketapi.VoteRecord, hasVote bool) (bool, error) {
	client := d.market.client
	hex := id
	log := d.log.With().Str("job", hex).Logger()
	job, err := client.Job(ctx, hex)
	if errors.Is(err, marketapi.ErrUnknownJob) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if job.Status != jobStatusDisputed {
		return true, nil
	}
	current, err := client.Case(ctx, id)
	if err != nil {
		return false, err
	}
	r, err := client.JuryRound(ctx, id, current.Round)
	if err != nil {
		return false, err
	}
	wallet, err := client.Address()
	if err != nil {
		return false, err
	}
	clock := d.now
	if clock == nil {
		clock = time.Now
	}
	checkedAt := clock()
	now := uint64(checkedAt.Unix())
	ctx = d.market.budget(ctx, job)
	phase := current.Phase
	if phase == marketapi.CaseSeeding {
		isHolder, err := d.holdsTicket(ctx, id, wallet, current)
		if err != nil || !isHolder {
			return !isHolder && !hasVote, err
		}
		d.advance(ctx, hex, log)
		return false, nil
	}
	if phase == marketapi.CaseClaiming && now < r.ClaimEnd && d.claimed[id] != current.Round+1 {
		if d.market.isAppealBarred(current, wallet) {
			// The appellant has no seat to claim in its appeal: its tickets would only waste estimates.
			d.claimed[id] = current.Round + 1
			return !hasVote || vote.Round != current.Round, nil
		}
		if !d.fits(current, r, job, now) {
			log.Info().Uint8("round", current.Round).Uint64("timeoutSeconds", job.TimeoutSeconds).Dur("backlog", d.work.backlog()).
				Msg("no jury seat claimed: re-executing this job after the runs already queued would not finish before the commit deadline")
			d.claimed[id] = current.Round + 1
			return !hasVote || vote.Round != current.Round, nil
		}
		retry := d.claimRetries[id]
		sameWindow := retry.round == current.Round && retry.claimEnd == r.ClaimEnd
		interval := paced(d.market.MiningTiming().DutyInterval)
		lastPoll := time.Unix(int64(r.ClaimEnd), 0).Add(-jurorFinalClaimPollIntervals * interval)
		if !sameWindow || !checkedAt.Before(retry.after) || !checkedAt.Before(lastPoll) {
			lock := new(big.Int).Mul(current.Fee, big.NewInt(jurorLockMultiple))
			seats := jurySize
			if current.Round == 1 {
				seats = appealSize
			}
			tickets, err := client.BestTickets(ctx, id, current.Round, lock, seats)
			if err != nil {
				return false, err
			}
			allReverted, isSeated := len(tickets) > 0, false
			for _, ticket := range tickets {
				if _, err := client.ClaimSeat(ctx, id, ticket); err != nil {
					log.Debug().Err(err).Uint64("ticket", ticket).Msg("winning ticket not seated")
					allReverted = allReverted && errors.Is(err, marketapi.ErrContractReverted)
					continue
				}
				isSeated = true
				log.Info().Uint8("round", current.Round).Uint64("ticket", ticket).Msg("claimed a jury seat")
				d.work.reserve(reexecutionKey{job: id, round: current.Round}, time.Duration(job.TimeoutSeconds)*time.Second)
			}
			if isSeated || allReverted {
				d.claimed[id] = current.Round + 1
				delete(d.claimRetries, id)
			} else {
				// Leave the first retry available on the next tick.
				after := time.Time{}
				if sameWindow {
					after = clock().Add(jurorClaimRetryIntervals * interval)
				}
				if d.claimRetries == nil {
					d.claimRetries = make(map[string]jurorClaimRetry)
				}
				d.claimRetries[id] = jurorClaimRetry{round: current.Round, claimEnd: r.ClaimEnd, after: after}
			}
		}
	}
	seated, err := client.Seats(ctx, id, current.Round)
	if err != nil {
		return false, err
	}
	isSeated := slices.Contains(seated, wallet)
	if phase == marketapi.CaseVoting && isSeated {
		switch {
		case now < r.CommitEnd && (!hasVote || vote.Round != current.Round):
			digest, isReady, err := d.verdictFor(ctx, id, job, current.Round, r, head, now, log)
			if err != nil || !isReady {
				return false, err
			}
			if _, err := client.CommitVote(ctx, id, current.Round, digest); err != nil {
				return false, err
			}
			log.Info().Uint8("round", current.Round).Msg("committed a juror vote")
		case now >= r.CommitEnd && now < r.RevealEnd && hasVote && vote.Round == current.Round && d.revealed[id] != current.Round+1:
			if _, err := client.RevealVote(ctx, id); err != nil {
				return false, err
			}
			d.revealed[id] = current.Round + 1
			log.Info().Uint8("round", current.Round).Msg("revealed a juror vote")
		}
	}
	d.advance(ctx, hex, log)
	// Past its claims, a round where this juror holds no seat and has no vote to reveal is no longer its duty.
	return phase >= marketapi.CaseVoting && !isSeated && !hasVote, nil
}

// holdsTicket reports whether the wallet's bond buys a ticket in the case's round: its bond before the job was
// created, at most what it can still lock, covers a seat lock, and it did not sit in the first round of an appeal.
func (d *duty) holdsTicket(ctx context.Context, id string, wallet string, current marketapi.CaseView) (bool, error) {
	client := d.market.client
	before, err := client.BondBefore(ctx, wallet, current.CreatedBlock)
	if err != nil {
		return false, err
	}
	lockable, err := client.LockableBond(ctx, wallet)
	if err != nil {
		return false, err
	}
	count := new(big.Int).Div(minimum(before, lockable), new(big.Int).Mul(current.Fee, big.NewInt(jurorLockMultiple)))
	if count.Sign() == 0 || d.market.isAppealBarred(current, wallet) {
		return false, nil
	}
	fresh, err := client.FreshTickets(ctx, id, current.Round, wallet, count)
	return fresh > 0, err
}

// isAppealBarred reports the wallet DispatJury.claimSeat refuses in an appeal whatever its ticket: the appellant.
// Its other tickets than those that sat in the first round may sit (sonic.Client.BestTickets leaves those out).
func (market *marketplace) isAppealBarred(current marketapi.CaseView, wallet string) bool {
	return current.Round == 1 && strings.EqualFold(current.Appellant, wallet)
}

// fits reports whether a seat's re-execution, queued after the runs already waiting, can finish before the round's
// commit deadline: there is no honest vote for a run that ran out of time, so such a seat is not claimed.
func (d *duty) fits(current marketapi.CaseView, r marketapi.RoundView, job marketapi.JobView, now uint64) bool {
	commitEnd := r.ClaimEnd + current.VotingSeconds
	start := max(now, r.ClaimEnd) + uint64(d.work.backlog()/time.Second)
	return start+job.TimeoutSeconds+uint64(d.market.MiningTiming().Job.JurorCommitMargin/time.Second) <= commitEnd
}

// verdictFor is the digest a seated juror commits, once its re-execution beside the loop finished. It reports
// isReady false while the run is queued or running. A run that failed is started again with the announcements seen
// by then; at the commit margin without a digest the juror votes NO_INPUTS, which upholds a challenged digest and
// is neutral in an escalation.
func (d *duty) verdictFor(ctx context.Context, id string, job marketapi.JobView, round uint8, r marketapi.RoundView, head, now uint64, log zerolog.Logger) (_ [32]byte, isReady bool, _ error) {
	key := reexecutionKey{job: id, round: round}
	exists, done, digest, err := d.work.result(key)
	if done && err == nil {
		return digest, true, nil
	}
	if now+uint64(d.market.MiningTiming().Job.JurorCommitMargin/time.Second) > r.CommitEnd {
		d.work.forget(id)
		if errors.Is(err, errMissingInputs) || !exists {
			log.Warn().Msg("no announced offer hashes to the recipe, voting NO_INPUTS")
			return noInputsDigest, true, nil
		}
		log.Error().Err(err).Msg("re-execution did not succeed before the commit deadline, voting NO_INPUTS")
		return noInputsDigest, true, nil
	}
	if exists && !done {
		return [32]byte{}, false, nil
	}
	if done {
		log.Warn().Err(err).Msg("re-execution of a disputed bonded job failed, running it again")
		d.work.forget(id)
	}
	first, err := d.market.client.JuryRound(ctx, id, 0)
	if err != nil {
		return [32]byte{}, false, err
	}
	deadline := time.Unix(int64(r.CommitEnd), 0).Add(-d.market.MiningTiming().Job.JurorCommitMargin)
	d.work.start(ctx, key, deadline, time.Duration(job.TimeoutSeconds)*time.Second, func(ctx context.Context) ([32]byte, error) {
		return d.decide(ctx, job, first, head, log)
	})
	return [32]byte{}, false, nil
}

// verdict re-executes the newest announced offer that hashes to the recipe and returns the digest an honest miner
// commits; with no such offer it returns errMissingInputs.
func (d *duty) verdict(ctx context.Context, job marketapi.JobView, r marketapi.RoundView, head uint64, log zerolog.Logger) ([32]byte, error) {
	return d.verdictWithOfferReader(ctx, job, r, head, log, announcedOfferFor)
}

func (d *duty) verdictWithOfferReader(ctx context.Context, job marketapi.JobView, r marketapi.RoundView,
	head uint64, log zerolog.Logger, readOffer func(string, marketapi.JobView, chainprofile.JobTiming) (Work, error)) ([32]byte, error) {
	// Announcements come with the challenge or the escalation, a few blocks before the first seed block, or later.
	from := r.DrawBlock - min(r.DrawBlock, d.market.MiningTiming().DutyLookbackBlocks)
	locations, err := d.market.client.Announcements(ctx, job.ID, from, head)
	if err != nil {
		return [32]byte{}, err
	}
	mirrors := sourceMirrors(locations)
	for i := len(locations) - 1; i >= 0; i-- {
		if strings.HasPrefix(locations[i], sourceLocationPrefix) {
			continue
		}
		work, err := readOffer(locations[i], job, d.market.MiningTiming().Job)
		if err != nil {
			log.Debug().Err(err).Msg("ignored an announced offer")
			continue
		}
		log.Info().Int("sourceMirrors", len(mirrors)).Msg("re-executing a disputed bonded job")
		return reexecute(ctx, work, mirrors, d.limits, log)
	}
	return [32]byte{}, errMissingInputs
}
