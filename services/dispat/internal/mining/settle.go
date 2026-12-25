package mining

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	// settlementFallbackDelay is how long a miner leaves an acceptable quorum to the job's client, counted from the
	// first time this process found it acceptable. The client reads the job every pollInterval and its acceptance
	// confirms within seconds on Sonic, so this leaves it many attempts; it stays far below the deadline buffer and
	// the delivery window, so a miner whose client is gone is still paid well inside the job.
	settlementFallbackDelay = 30 * time.Second
	// settlementRankStep is how much longer each further matching miner waits than the one before it: long enough
	// for that miner's acceptance to confirm, so the next one reads the job paid and sends nothing.
	settlementRankStep = 15 * time.Second
	// settlementExpiryMargin is how long before the job's expiry every miner settles whatever its rank: the contract
	// accepts only before the expiry, and one transaction needs this long to land.
	settlementExpiryMargin = 20 * time.Second
	// lastSettlementRank is the rank of the last of DispatVerification.MAXIMUM_ASSIGNMENTS matching miners: a miner
	// that cannot read its rank waits as long as that one.
	lastSettlementRank        = 2
	deferredSettlementMessage = "Sonic settlement left to the job's client"
	fallbackSettlementMessage = "settling Sonic job as fallback: its client has not"
	unsettledMessage          = "Sonic settlement not yet possible"
	failedFallbackMessage     = "Sonic fallback settlement failed; retrying at the next poll"
	unrevealedMinerMessage    = "Sonic quorum acceptable without this miner's reveal; not settling it"
	// maxWarnedFailures is how many distinct failures of one job warn after its fallback time. A job fails in a few
	// distinct ways (unreachable endpoint, refused estimate, budget, a status), but a reverted transaction or a node
	// message names a new hash or request id each time: past this many, repeats are debug and the set stops growing.
	maxWarnedFailures = 5
	// hashHexDigits is the length of a 32-byte hash in hex, without its 0x prefix.
	hashHexDigits = 64
)

// settlementFallbackOverride shortens settlementFallbackDelay in a build whose linker sets it
// (-X github.com/yohimik/dispat/services/dispat/internal/mining.settlementFallbackOverride=2s), so a test of the
// built binary reaches a miner's fallback settlement in seconds; the rank step becomes half of it. Like
// dutyPaceOverride it can only shorten the wait.
var settlementFallbackOverride string

// settlementDelays are the fallback delay and the rank step to wait instead of the constants.
func settlementDelays() (delay, step time.Duration) {
	shorter, err := time.ParseDuration(settlementFallbackOverride)
	if err != nil || shorter <= 0 || shorter >= settlementFallbackDelay {
		return settlementFallbackDelay, settlementRankStep
	}
	return shorter, shorter / 2
}

// SettlementRank is a miner's place among the miners that revealed the same digest, in the order the contract pays
// them, as every miner of the job reads it from the chain. Matching is carried for the log lines only.
type SettlementRank struct {
	Rank, Matching int
	// IsListed is false when the signer has not revealed this digest: it has nothing to be paid for.
	IsListed bool
}

// fallbackAt is when a miner of rank settles a quorum first found acceptable at seen and still unsettled: after the
// fallback delay and one rank step per miner ahead of it, and near the expiry whatever its rank. Both times are on
// this process's clock.
func fallbackAt(seen time.Time, rank int, expiresAt time.Time) (at time.Time, isNearExpiry bool) {
	delay, step := settlementDelays()
	at = seen.Add(delay + time.Duration(rank)*step)
	latest := expiresAt.Add(-settlementExpiryMargin)
	if at.After(latest) {
		return latest, true
	}
	return at, false
}

// fallbackSettler settles a miner's quorum only when the job's client has not: the client settles first, and the
// matching miners follow one after another, so under normal conditions one acceptance is sent per job. Once it has
// seen the quorum acceptable it always has a time to settle at: a rank it cannot read counts as the last one.
type fallbackSettler struct {
	chain Chainx
	job   Work
	hash  [32]byte
	// log carries the job's id.
	log zerolog.Logger
	// now is time.Now outside tests.
	now func() time.Time
	// seen is the first time this process found the quorum acceptable; zero until then.
	seen time.Time
	// rank is read until a read succeeds; nil until then.
	rank *SettlementRank
	// deferredUntil is the fallback time last logged, so the decision is logged once per change.
	deferredUntil time.Time
	// isDue is set once this miner's fallback time has passed; isAnnounced once the fallback was logged at info;
	// isUnlistedAnnounced once an unlisted read past the last rank's time was logged at info.
	isDue, isAnnounced, isUnlistedAnnounced bool
	// warned holds the failures already warned of after the fallback time, so each distinct one warns once.
	warned map[string]bool
}

func newFallbackSettler(chain Chainx, job Work, hash [32]byte, log zerolog.Logger) *fallbackSettler {
	return &fallbackSettler{chain: chain, job: job, hash: hash, log: log, now: time.Now, warned: map[string]bool{}}
}

// settle asks the contract to pay a disclosed quorum once this miner's turn has come, and ends an elapsed job. A
// failure only means that someone else was first or the quorum is not ready; the next poll reads again.
func (s *fallbackSettler) settle(ctx context.Context) error {
	now := s.now()
	expiry := time.Unix(s.job.ExpiresAt, 0)
	if !now.Before(expiry) {
		return s.chain.Expire(ctx, s.job.JobID)
	}
	ready, err := s.chain.IsAcceptable(ctx, s.job.JobID, s.hash)
	if err != nil || !ready {
		return err
	}
	if s.seen.IsZero() {
		s.seen = now
	}
	rank := lastSettlementRank
	if s.rank == nil {
		read, err := s.chain.SettlementRank(ctx, s.job.JobID, s.hash)
		if err != nil {
			s.log.Debug().Err(err).Msg("Sonic settlement rank not read; waiting as the last rank")
		} else {
			s.rank = &read
		}
	}
	matching := 0
	if s.rank != nil {
		if !s.rank.IsListed {
			// The quorum is acceptable for this digest without this miner's reveal: accepting would time this
			// miner out. Read again: a reveal that just landed lists it. Past the last rank's time it is no
			// stale read any more, so the operator is told once why this miner does not settle.
			s.rank = nil
			event := s.log.Debug()
			if last, _ := fallbackAt(s.seen, lastSettlementRank, expiry); !now.Before(last) && !s.isUnlistedAnnounced {
				s.isUnlistedAnnounced = true
				event = s.log.Info()
			}
			event.Msg(unrevealedMinerMessage)
			return nil
		}
		rank, matching = s.rank.Rank, s.rank.Matching
	}
	at, isNearExpiry := fallbackAt(s.seen, rank, expiry)
	if now.Before(at) {
		if !at.Equal(s.deferredUntil) {
			s.deferredUntil = at
			s.log.Debug().Time("until", at).Int("rank", rank).Int("matching", matching).Bool("isRankRead", s.rank != nil).
				Bool("nearExpiry", isNearExpiry).Msg(deferredSettlementMessage)
		}
		return nil
	}
	s.isDue = true
	event := s.log.Debug()
	if !s.isAnnounced {
		s.isAnnounced = true
		event = s.log.Info()
	}
	event.Int("rank", rank).Int("matching", matching).Dur("waited", now.Sub(s.seen)).Bool("nearExpiry", isNearExpiry).
		Msg(fallbackSettlementMessage)
	return s.chain.Accept(ctx, s.job.JobID, s.hash)
}

// report logs a failed settle step: at debug while the client still has its turn, and once this miner's fallback
// time has passed, one warning per distinct failure, up to maxWarnedFailures of them, and debug for the rest.
func (s *fallbackSettler) report(err error) {
	if err == nil {
		return
	}
	if !s.isDue || s.warned[err.Error()] || len(s.warned) >= maxWarnedFailures {
		s.log.Debug().Err(err).Msg(unsettledMessage)
		return
	}
	s.warned[err.Error()] = true
	s.log.Warn().Err(err).Msg(failedFallbackMessage)
}

// settlingJobs counts, per job, the assignments of this process that drive the job's settlement, so the duty sweep
// leaves those jobs to them and one process never races itself. A nil set holds nothing.
type settlingJobs struct {
	mu   sync.Mutex
	held map[string]int
}

func newSettlingJobs() *settlingJobs { return &settlingJobs{held: map[string]int{}} }

// hold marks the job as settled by a live assignment until release is called.
func (s *settlingJobs) hold(id string) (release func()) {
	if s == nil {
		return func() {}
	}
	key := canonicalJobID(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held[key]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.held[key]--; s.held[key] <= 0 {
			delete(s.held, key)
		}
	}
}

// isHeld reports whether a live assignment of this process settles the job.
func (s *settlingJobs) isHeld(id string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.held[canonicalJobID(id)] > 0
}

// canonicalJobID writes a job id as the 32-byte hash it names, lower-case with its 0x prefix, as
// common.HexToHash(id).Hex() does, so one job is one key however its id was written.
func canonicalJobID(id string) string {
	digits := strings.ToLower(id)
	if strings.HasPrefix(digits, "0x") {
		digits = digits[2:]
	}
	if len(digits) > hashHexDigits {
		digits = digits[len(digits)-hashHexDigits:]
	}
	return "0x" + strings.Repeat("0", hashHexDigits-len(digits)) + digits
}
