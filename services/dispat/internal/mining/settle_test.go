//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

const (
	turnJobID      = "0x7700"
	clientName     = "client"
	turnLifetime   = time.Hour
	fakePollTick   = 2 * time.Second
	steppedSeconds = 120
	// contractMaximumAssignments is DispatVerification.MAXIMUM_ASSIGNMENTS: at most three matching ranks.
	contractMaximumAssignments = 3
	// minerRoundTransactions are a miner's claim, commit and reveal.
	minerRoundTransactions = 3
	// silentWindowSeconds passes a committed miner's one-minute disclosure window on the fake chain.
	silentWindowSeconds = 62
)

// testStart is where a test's fake clock starts: the real clock, so the real-clock deadline of a delivery, the
// job's expiry plus the grace, is always an hour and more ahead of it, whatever the date the tests run on.
func testStart() time.Time { return time.Now().Truncate(time.Second) }

// fakeClock is a clock a test moves by hand.
type fakeClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *fakeClock) set(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = at
}

// acceptance is one accept call: who made it and when on the fake clock.
type acceptance struct {
	by string
	at time.Time
}

// turnChain is one job's settlement shared by its client and its miners on a fake clock: each read of the job
// moves the clock on by tick, and the client accepts once the clock reaches clientAt (never when zero).
type turnChain struct {
	roundChain
	fakeClock
	tick       time.Duration
	status     string
	paid       [32]byte
	acceptable bool
	clientAt   time.Time
	accepts    []acceptance
	// onSettlement, when set, is called at every read of the job.
	onSettlement func()
	// reads counts the reads of the job; readErrs fails the reads it numbers (from 1), after moving the clock.
	reads    int
	readErrs map[int]error
	// unacceptable, when set, reports the times at which the quorum reads as not acceptable.
	unacceptable func(time.Time) bool
}

func newTurnChain(start time.Time) *turnChain {
	return &turnChain{fakeClock: fakeClock{at: start}, tick: fakePollTick, status: jobStatusOpen, acceptable: true}
}

func (c *turnChain) Settlement(context.Context, string) (string, [32]byte, error) {
	if c.onSettlement != nil {
		c.onSettlement()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(c.tick)
	c.reads++
	if err := c.readErrs[c.reads]; err != nil {
		return "", [32]byte{}, err
	}
	if !c.clientAt.IsZero() && !c.at.Before(c.clientAt) {
		c.acceptLocked(clientName, [32]byte{5})
	}
	return c.status, c.paid, nil
}

func (c *turnChain) IsAcceptable(context.Context, string, [32]byte) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.unacceptable != nil && c.unacceptable(c.at) {
		return false, nil
	}
	return c.acceptable && c.status == jobStatusOpen, nil
}

func (c *turnChain) acceptLocked(by string, hash [32]byte) {
	if c.status != jobStatusOpen {
		return
	}
	c.accepts = append(c.accepts, acceptance{by, c.at})
	c.status, c.paid = jobStatusAccepted, hash
}

func (c *turnChain) acceptances() []acceptance {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]acceptance(nil), c.accepts...)
}

// minerView is one miner's side of a turnChain: its rank, whether it can read it, and its own accept calls.
type minerView struct {
	*turnChain
	name           string
	rank, matching int
	rankErr        error
	acceptErrs     []error
	// unlistedReads is how many rank reads answer that this miner is not listed before it is; rankReads counts them.
	unlistedReads, rankReads int
}

func (v *minerView) SettlementRank(context.Context, string, [32]byte) (SettlementRank, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.rankReads++
	if v.rankErr != nil {
		return SettlementRank{}, v.rankErr
	}
	if v.rankReads <= v.unlistedReads {
		return SettlementRank{Rank: -1, Matching: v.matching}, nil
	}
	return SettlementRank{Rank: v.rank, Matching: v.matching, IsListed: true}, nil
}

func (v *minerView) readsOfRank() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.rankReads
}

func (v *minerView) Accept(_ context.Context, _ string, hash [32]byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.acceptErrs) > 0 {
		err := v.acceptErrs[0]
		v.acceptErrs = v.acceptErrs[1:]
		return err
	}
	v.acceptLocked(v.name, hash)
	return nil
}

func turnWork(start time.Time) Work {
	return Work{ID: nonce(), JobID: turnJobID, ExpiresAt: start.Add(turnLifetime).Unix()}
}

// deliverOnTheFakeClock runs a miner's delivery whose every poll moves the fake clock on by one tick.
func deliverOnTheFakeClock(t *testing.T, view *minerView, job Work, log zerolog.Logger, settling *settlingJobs) error {
	t.Helper()
	box, _ := localMailbox(t)
	paid := paidDelivery{chain: view, box: box, job: job, ref: job.ID + "/outcome/x", hash: [32]byte{5}, ciphertext: []byte("sealed"), log: log,
		settling: settling, poll: time.Nanosecond, now: view.now}
	return paid.deliver(t.Context())
}

func debugLog(logs *bytes.Buffer) zerolog.Logger { return zerolog.New(logs).Level(zerolog.DebugLevel) }

func TestAMinerLeavesAnAcceptableQuorumToTheJobsClient(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	chain.clientAt = start.Add(10 * time.Second)
	var logs bytes.Buffer
	view := &minerView{turnChain: chain, name: "miner", matching: 1}
	require.NoError(t, deliverOnTheFakeClock(t, view, turnWork(start), debugLog(&logs), nil))
	require.Equal(t, []acceptance{{clientName, start.Add(10 * time.Second)}}, chain.acceptances(), "the client settles; the miner sends nothing")
	require.Equal(t, 1, strings.Count(logs.String(), deferredSettlementMessage), "the decision is logged once")
	require.NotContains(t, logs.String(), fallbackSettlementMessage)
}

func TestAMinerSettlesAtItsFallbackWhenTheClientNeverDoes(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	var logs bytes.Buffer
	view := &minerView{turnChain: chain, name: "miner", matching: 1}
	require.NoError(t, deliverOnTheFakeClock(t, view, turnWork(start), debugLog(&logs), nil))
	accepts := chain.acceptances()
	require.Len(t, accepts, 1)
	require.Equal(t, "miner", accepts[0].by)
	// The first read of the job moves the clock one tick: the quorum is first seen acceptable there.
	seen := start.Add(fakePollTick)
	require.False(t, accepts[0].at.Before(seen.Add(settlementFallbackDelay)), "not before the fallback delay")
	require.True(t, accepts[0].at.Before(seen.Add(settlementFallbackDelay+fakePollTick)), "at the first poll after it")
	require.Contains(t, logs.String(), `"level":"info"`)
	require.Contains(t, logs.String(), fallbackSettlementMessage)
	require.Contains(t, logs.String(), `"waited":30000`)
	require.Equal(t, 1, view.readsOfRank(), "a rank once read is not read again at the next polls")
	require.Equal(t, 1, strings.Count(logs.String(), `"job":"`+turnJobID+`"`+`,"rank"`), "the job is named once per line")
}

// A miner that cannot read its rank for the whole job, with its client gone, still settles: as the last rank,
// about a minute after it first saw the quorum acceptable, not at the expiry.
func TestAMinerThatCannotReadItsRankSettlesAsTheLastRank(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	view := &minerView{turnChain: chain, name: "miner", rankErr: errors.New("getRound unavailable")}
	require.NoError(t, deliverOnTheFakeClock(t, view, turnWork(start), zerolog.Nop(), nil))
	accepts := chain.acceptances()
	require.Len(t, accepts, 1)
	seen := start.Add(fakePollTick)
	last := seen.Add(settlementFallbackDelay + lastSettlementRank*settlementRankStep)
	require.False(t, accepts[0].at.Before(last), "it waits as long as the last rank")
	require.True(t, accepts[0].at.Before(last.Add(fakePollTick)), "and no longer")
}

func TestADeliveryHoldsItsJobForTheDutySweepUntilItEnds(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	chain.clientAt = start.Add(10 * time.Second)
	settling := newSettlingJobs()
	var isHeld []bool
	chain.onSettlement = func() { isHeld = append(isHeld, settling.isHeld(turnJobID)) }
	view := &minerView{turnChain: chain, name: "miner", matching: 1}
	require.NoError(t, deliverOnTheFakeClock(t, view, turnWork(start), zerolog.Nop(), settling))
	require.NotEmpty(t, isHeld)
	for _, held := range isHeld {
		require.True(t, held, "the sweep sees the job held while the assignment settles it")
	}
	require.False(t, settling.isHeld(turnJobID), "released once the delivery ends")
}

func TestTheHeldSetKeysAJobByTheHashItNames(t *testing.T) {
	settling := newSettlingJobs()
	release := settling.hold("0X00AB")
	for _, id := range []string{"0xab", "ab", "0x" + strings.Repeat("0", 62) + "ab", "AB"} {
		require.True(t, settling.isHeld(id), id)
	}
	require.False(t, settling.isHeld("0xabc"))
	release()
	require.False(t, settling.isHeld("0xab"))
}

// stepSettlers runs one settle step of each online miner per second of the fake clock, from start, until the job
// is no longer open or seconds have passed.
func stepSettlers(t *testing.T, chain *turnChain, settlers []*fallbackSettler, start time.Time, seconds int) {
	t.Helper()
	chain.tick = 0
	for second := range seconds {
		chain.set(start.Add(time.Duration(second) * time.Second))
		if status, _, _ := chain.Settlement(t.Context(), turnJobID); status != jobStatusOpen {
			return
		}
		for _, settler := range settlers {
			settler.report(settler.settle(t.Context()))
		}
	}
}

func rankedSettlers(chain *turnChain, job Work, log zerolog.Logger, ranks ...int) []*fallbackSettler {
	var settlers []*fallbackSettler
	for _, rank := range ranks {
		view := &minerView{turnChain: chain, name: "rank" + string(rune('0'+rank)), rank: rank, matching: contractMaximumAssignments}
		settler := newFallbackSettler(view, job, [32]byte{5}, log)
		settler.now = chain.now
		settlers = append(settlers, settler)
	}
	return settlers
}

func TestMatchingMinersSettleOneAfterAnotherByRank(t *testing.T) {
	start := testStart()
	delay, step := settlementDelays()
	for _, tc := range []struct {
		name   string
		online []int
		want   acceptance
	}{
		{name: "rank 0 settles first", online: []int{2, 0, 1}, want: acceptance{"rank0", start.Add(delay)}},
		{name: "rank 1 follows one step later when rank 0 is gone", online: []int{2, 1}, want: acceptance{"rank1", start.Add(delay + step)}},
		{name: "rank 2 follows two steps later", online: []int{2}, want: acceptance{"rank2", start.Add(delay + 2*step)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := newTurnChain(start)
			stepSettlers(t, chain, rankedSettlers(chain, turnWork(start), zerolog.Nop(), tc.online...), start, steppedSeconds)
			require.Equal(t, []acceptance{tc.want}, chain.acceptances(), "exactly one acceptance, by the first online rank")
		})
	}
}

func TestNearTheExpiryEveryMinerSettlesWhateverItsRank(t *testing.T) {
	start := testStart()
	job := turnWork(start)
	expiry := time.Unix(job.ExpiresAt, 0)
	seen := expiry.Add(-40 * time.Second)
	at, isNearExpiry := fallbackAt(seen, lastSettlementRank, expiry)
	require.True(t, isNearExpiry)
	require.Equal(t, expiry.Add(-settlementExpiryMargin), at, "the last rank would wait past the expiry")
	at, isNearExpiry = fallbackAt(start, lastSettlementRank, expiry)
	require.False(t, isNearExpiry)
	require.Equal(t, start.Add(settlementFallbackDelay+lastSettlementRank*settlementRankStep), at)

	chain := newTurnChain(seen)
	stepSettlers(t, chain, rankedSettlers(chain, job, zerolog.Nop(), lastSettlementRank), seen, steppedSeconds)
	require.Equal(t, []acceptance{{"rank2", expiry.Add(-settlementExpiryMargin)}}, chain.acceptances(), "settled before the expiry, not after it")
}

// Before its fallback time a miner's failures are the client's turn and stay at debug. After it, every failure
// delays the miner's money: each distinct one warns once, and its repeats stay at debug.
func TestAFallbackThatKeepsFailingWarnsOncePerDistinctError(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	var logs bytes.Buffer
	refused, unreachable := errors.New("estimate refused"), errors.New("endpoint unreachable")
	settler := rankedSettlers(chain, turnWork(start), debugLog(&logs), 0)[0]
	settler.chain.(*minerView).acceptErrs = []error{refused, refused, refused, unreachable, unreachable}
	settler.report(errors.New("not yet acceptable"))
	stepSettlers(t, chain, []*fallbackSettler{settler}, start, steppedSeconds)
	require.Len(t, chain.acceptances(), 1, "it settles once the failures pass")
	require.Equal(t, 2, strings.Count(logs.String(), `"level":"warn"`))
	require.Equal(t, 1, strings.Count(logs.String(), `"level":"warn","error":"estimate refused"`))
	require.Equal(t, 1, strings.Count(logs.String(), `"level":"warn","error":"endpoint unreachable"`))
	require.Equal(t, 1, strings.Count(logs.String(), `"level":"debug","error":"not yet acceptable"`), "before the fallback time a failure is debug")
	require.Equal(t, 1, strings.Count(logs.String(), `"level":"info"`), "the fallback itself is announced once")
}

// A miner reads its rank again after every unlisted answer, so a stale read heals at the next poll, and neither
// those reads nor polls in which the quorum read as not acceptable restart its wait.
func TestAMinerThatReadsItselfUnlistedReadsItsRankAgain(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	seen := start.Add(fakePollTick)
	chain.unacceptable = func(at time.Time) bool {
		// Between the unlisted reads at seen and seen + 2 s and those from seen + 14 s on.
		return !at.Before(seen.Add(4*time.Second)) && at.Before(seen.Add(14*time.Second))
	}
	chain.onSettlement = stopAfter(chain, start.Add(5*time.Minute))
	var logs bytes.Buffer
	const unlisted = 5
	view := &minerView{turnChain: chain, name: "miner", rank: 1, matching: 2, unlistedReads: unlisted}
	require.NoError(t, deliverOnTheFakeClock(t, view, turnWork(start), debugLog(&logs), nil))
	at := seen.Add(settlementFallbackDelay + settlementRankStep)
	accepts := chain.acceptances()
	require.Len(t, accepts, 1, "it settles once a read lists it")
	require.Equal(t, "miner", accepts[0].by)
	require.False(t, accepts[0].at.Before(at), "as rank 1, counted from the first acceptable poll")
	require.True(t, accepts[0].at.Before(at.Add(fakePollTick)), "the wait was not restarted")
	require.Equal(t, unlisted, strings.Count(logs.String(), unrevealedMinerMessage))
	require.Equal(t, unlisted+1, view.readsOfRank(), "read at every unlisted poll, then once")
}

// A miner that still reads itself unlisted past the last rank's time says so once at info, and never settles.
func TestAMinerThatStaysUnlistedSaysOnceWhyItDoesNotSettle(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	chain.onSettlement = stopAfter(chain, start.Add(5*time.Minute))
	var logs bytes.Buffer
	view := &minerView{turnChain: chain, name: "miner", matching: 2, unlistedReads: int(time.Hour / fakePollTick)}
	require.ErrorContains(t, deliverOnTheFakeClock(t, view, turnWork(start), debugLog(&logs), nil), unpaidResultError)
	require.Empty(t, chain.acceptances())
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	info := -1
	for index, line := range lines {
		require.Contains(t, line, unrevealedMinerMessage, "every poll reads it unlisted")
		if strings.Contains(line, `"level":"info"`) {
			require.Equal(t, -1, info, "one info line")
			info = index
		}
	}
	require.Greater(t, len(lines), 100)
	// Poll n reads the job at start + n ticks; the first, at seen, finds the quorum acceptable. The info line
	// comes at the first poll at or past the last rank's time, not before.
	seen := start.Add(fakePollTick)
	last := seen.Add(settlementFallbackDelay + lastSettlementRank*settlementRankStep)
	require.Equal(t, int(last.Sub(seen)/fakePollTick), info, "logged at the last rank's time")
}

// One failed read of the job does not end a miner's wait: it reads again, and settles at the unchanged time.
func TestOneFailedReadOfTheJobDoesNotEndTheMinersWait(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	chain.readErrs = map[int]error{8: errors.New("endpoint did not answer")}
	settling := newSettlingJobs()
	var isHeld []bool
	chain.onSettlement = func() { isHeld = append(isHeld, settling.isHeld(turnJobID)) }
	var logs bytes.Buffer
	view := &minerView{turnChain: chain, name: "miner", matching: 1}
	require.NoError(t, deliverOnTheFakeClock(t, view, turnWork(start), debugLog(&logs), settling))
	accepts := chain.acceptances()
	require.Len(t, accepts, 1)
	seen := start.Add(fakePollTick)
	require.False(t, accepts[0].at.Before(seen.Add(settlementFallbackDelay)))
	require.True(t, accepts[0].at.Before(seen.Add(settlementFallbackDelay+fakePollTick)), "at its unchanged time")
	require.Equal(t, 1, strings.Count(logs.String(), `"level":"debug","error":"endpoint did not answer"`))
	for _, held := range isHeld {
		require.True(t, held, "the sweep never takes the job over")
	}
}

// A read that keeps failing is bounded by the delivery's deadline, as before: then the failure is returned and the
// job is released to the sweep.
func TestAJobReadThatKeepsFailingEndsAtTheDeliveryDeadline(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	failure := errors.New("endpoint did not answer")
	chain.onSettlement = func() {
		chain.mu.Lock()
		defer chain.mu.Unlock()
		chain.readErrs = map[int]error{chain.reads + 1: failure}
	}
	settling := newSettlingJobs()
	box, _ := localMailbox(t)
	job := turnWork(start)
	view := &minerView{turnChain: chain, name: "miner", matching: 1}
	paid := paidDelivery{chain: view, box: box, job: job, ref: job.ID + "/outcome/x", hash: [32]byte{5}, ciphertext: []byte("sealed"),
		log: zerolog.Nop(), settling: settling, poll: time.Millisecond, now: view.now}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, paid.deliver(ctx), failure)
	require.Empty(t, chain.acceptances())
	require.False(t, settling.isHeld(turnJobID))
}

// A failure that names a new hash at every attempt warns only up to the cap; the rest is debug.
func TestAFallbackWarnsOfAtMostAFewDistinctFailures(t *testing.T) {
	start := testStart()
	chain := newTurnChain(start)
	var logs bytes.Buffer
	settler := rankedSettlers(chain, turnWork(start), debugLog(&logs), 0)[0]
	var failures []error
	for attempt := range 4 * maxWarnedFailures {
		failures = append(failures, errors.New("Sonic transaction 0x"+strings.Repeat(string(rune('a'+attempt)), 4)+" reverted"))
	}
	settler.chain.(*minerView).acceptErrs = failures
	stepSettlers(t, chain, []*fallbackSettler{settler}, start, steppedSeconds)
	require.Len(t, chain.acceptances(), 1, "it settles once the failures pass")
	require.Equal(t, maxWarnedFailures, strings.Count(logs.String(), `"level":"warn"`))
	require.Len(t, settler.warned, maxWarnedFailures, "the set of warned failures stops growing")
	require.Equal(t, 3*maxWarnedFailures, strings.Count(logs.String(), `"level":"debug","error":"Sonic transaction`))
}

// stopAfter ends the job, as its expiry would, once the fake clock passes stop: a test whose miner never settles
// still ends.
func stopAfter(chain *turnChain, stop time.Time) func() {
	return func() {
		chain.mu.Lock()
		defer chain.mu.Unlock()
		if chain.at.After(stop) {
			chain.status = jobStatusExpired
		}
	}
}

// The release build waits the full delay; the override only shortens it, and halves it for each rank.
func TestTheSettlementFallbackOverrideOnlyShortensTheDelay(t *testing.T) {
	require.Empty(t, settlementFallbackOverride, "only a linker flag sets the override, and the release build passes none")
	delay, step := settlementDelays()
	require.Equal(t, []time.Duration{30 * time.Second, 15 * time.Second}, []time.Duration{delay, step})
	previous := settlementFallbackOverride
	t.Cleanup(func() { settlementFallbackOverride = previous })
	for value, want := range map[string][2]time.Duration{
		"2s": {2 * time.Second, time.Second}, "1m": {settlementFallbackDelay, settlementRankStep}, "0s": {settlementFallbackDelay, settlementRankStep},
		"-1s": {settlementFallbackDelay, settlementRankStep}, "soon": {settlementFallbackDelay, settlementRankStep},
	} {
		settlementFallbackOverride = value
		delay, step := settlementDelays()
		require.Equal(t, want, [2]time.Duration{delay, step}, value)
	}
}

func TestTheFallbackStaysWellInsideTheJobsWindows(t *testing.T) {
	latest := settlementFallbackDelay + lastSettlementRank*settlementRankStep
	require.Equal(t, contractMaximumAssignments-1, lastSettlementRank)
	require.Greater(t, settlementFallbackDelay, 10*pollInterval, "the client gets many attempts first")
	require.Less(t, latest, deadlineBuffer/2, "the last rank settles well inside the job's buffer")
	require.Less(t, latest, deliveryGrace/2)
	require.Greater(t, settlementRankStep, 5*time.Second, "an acceptance confirms between two ranks")
}

// frozenAt is a clock that never moves: a miner on it never reaches its fallback time.
func frozenAt(at time.Time) func() time.Time { return func() time.Time { return at } }

// On the stateful fake chain, with every party online, the client's acceptance is the only settlement
// transaction: the miners read the job paid before their fallback time. Nothing in the settlement reads logs.
func TestUnderNormalConditionsAJobGetsExactlyOneSettlementTransaction(t *testing.T) {
	j := newRaceJob(t, 2)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	localMailbox(t)
	start := testStart()
	miners := make(chan error, len(j.miners))
	for _, miner := range j.miners {
		job := Work{ID: nonce(), JobID: j.id.Hex(), ExpiresAt: start.Add(raceLifetime).Unix()}
		paid := paidDelivery{chain: miner, box: roundPeer(t), job: job, ref: job.ID + "/outcome/" + nonce(), hash: digest, ciphertext: []byte("sealed"),
			log: zerolog.Nop(), poll: time.Millisecond, now: frozenAt(start)}
		go func() { miners <- paid.deliver(t.Context()) }()
	}
	// The client settles as soon as the quorum is acceptable, while its miners already poll.
	require.NoError(t, j.client.Accept(t.Context(), j.id.Hex(), digest))
	for range j.miners {
		require.NoError(t, <-miners)
	}
	require.Equal(t, 1, j.accepts())
	require.Equal(t, minerRoundTransactions, j.race.sentBy(j.wallets[0]), "each miner sent only its claim, commit and reveal")
	require.Equal(t, minerRoundTransactions, j.race.sentBy(j.wallets[1]))
	require.Empty(t, j.opened(t))
	require.Zero(t, j.race.callsOf(getLogsMethod), "settlement reads no logs")
}

// settler is miner i's fallback settler on the clock.
func (j *raceJob) settler(i int, digest common.Hash, clock *fakeClock, log zerolog.Logger) *fallbackSettler {
	job := Work{ID: nonce(), JobID: j.id.Hex(), ExpiresAt: clock.now().Add(raceLifetime).Unix()}
	settler := newFallbackSettler(j.miners[i], job, digest, log)
	settler.now = clock.now
	return settler
}

// With the client gone, the first matching miner settles once its fallback time has passed, and the second reads
// the job paid.
func TestWithTheClientOfflineTheFirstRankSettlesAlone(t *testing.T) {
	j := newRaceJob(t, 2)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	start := testStart()
	clock := &fakeClock{at: start}
	first, second := j.settler(0, digest, clock, zerolog.Nop()), j.settler(1, digest, clock, zerolog.Nop())
	step := func(at time.Duration, settlers ...*fallbackSettler) {
		clock.set(start.Add(at))
		for _, settler := range settlers {
			require.NoError(t, settler.settle(t.Context()))
		}
	}
	step(0, second, first)
	require.Zero(t, j.accepts(), "both first see the quorum acceptable and wait")
	step(settlementFallbackDelay-time.Second, second, first)
	require.Zero(t, j.accepts())
	step(settlementFallbackDelay, second, first)
	require.Equal(t, 1, j.accepts())
	step(settlementFallbackDelay+settlementRankStep, second)
	require.Equal(t, 1, j.accepts())
	require.Equal(t, minerRoundTransactions+1, j.race.sentBy(j.wallets[0]), "rank 0 sent the acceptance")
	require.Equal(t, minerRoundTransactions, j.race.sentBy(j.wallets[1]), "rank 1 waited a step longer and then found the job paid")
	require.Zero(t, j.race.callsOf(getLogsMethod), "settlement reads no logs")
}

// silentQuorumJob is a pinned job paying two of three miners that all committed the digest: the client recorded a
// disagreement to admit the third. Miners 0 and 2 reveal; miner 1 stays silent.
func silentQuorumJob(t *testing.T, digest common.Hash) *raceJob {
	t.Helper()
	j := newQuorumJob(t, 2, 3)
	join := func(i int) {
		require.NoError(t, j.miners[i].Claim(t.Context(), j.id.Hex()))
		require.NoError(t, j.client.Confirm(t.Context(), j.id.Hex(), j.wallets[i].Hex()))
		require.NoError(t, j.miners[i].Commit(t.Context(), j.id.Hex(), digest, common.HexToHash(raceSalt)))
	}
	join(0)
	join(1)
	require.NoError(t, j.client.RecordDisagreement(t.Context(), j.id.Hex()))
	join(2)
	for _, i := range []int{0, 2} {
		require.NoError(t, j.miners[i].Reveal(t.Context(), j.id.Hex(), digest, common.HexToHash(raceSalt)))
	}
	return j
}

// A quorum that becomes acceptable only when a silent miner's window ends still goes to the client first: the
// miners count from the moment they find it acceptable, not from the reveals a minute earlier.
func TestAQuorumAcceptableThroughATimeoutStillGoesToTheClientFirst(t *testing.T) {
	digest := common.HexToHash(raceDigest)
	j := silentQuorumJob(t, digest)
	start := testStart()
	clock := &fakeClock{at: start}
	var logs bytes.Buffer
	settlers := []*fallbackSettler{j.settler(0, digest, clock, debugLog(&logs)), j.settler(2, digest, clock, debugLog(&logs))}
	for _, settler := range settlers {
		require.NoError(t, settler.settle(t.Context()))
		require.True(t, settler.seen.IsZero(), "not acceptable while the silent miner's window runs")
	}
	j.f.node.Rewind(silentWindowSeconds)
	clock.set(start.Add(silentWindowSeconds * time.Second))
	for _, settler := range settlers {
		require.NoError(t, settler.settle(t.Context()))
	}
	require.Zero(t, j.accepts(), "the miners first see it acceptable now and leave it to the client")
	require.Equal(t, 2, strings.Count(logs.String(), deferredSettlementMessage))
	require.NoError(t, j.client.Accept(t.Context(), j.id.Hex(), digest))
	clock.set(clock.now().Add(steppedSeconds * time.Second))
	for _, settler := range settlers {
		require.NoError(t, settler.settle(t.Context()))
	}
	require.Equal(t, 1, j.accepts())
	require.Equal(t, minerRoundTransactions, j.race.sentBy(j.wallets[0]))
	require.Equal(t, minerRoundTransactions, j.race.sentBy(j.wallets[2]))
}

// A miner restarted before its own reveal landed sees the quorum of the others acceptable. Accepting it would time
// this miner out at its own expense, so its sweep sends nothing for it.
func TestARestartedMinerDoesNotSettleAQuorumWithoutItsOwnReveal(t *testing.T) {
	digest := common.HexToHash(raceDigest)
	j := silentQuorumJob(t, digest)
	silent := j.miners[1]
	box, _ := localMailbox(t)
	start := testStart()
	job := Work{ID: nonce(), JobID: j.id.Hex(), ExpiresAt: start.Add(raceLifetime).Unix()}
	require.NoError(t, rememberPinnedDelivery(t.Context(), silent, box, job, job.ID+"/outcome/x", digest, []byte("sealed")))
	j.f.node.Rewind(silentWindowSeconds)
	var logs bytes.Buffer
	d := newDuty(silent, minerCapacity{}, &models.MinerConfig{}, debugLog(&logs))
	clock := &fakeClock{at: start}
	d.now = clock.now
	for second := 0; second <= steppedSeconds; second += int(fakePollTick / time.Second) {
		clock.set(start.Add(time.Duration(second) * time.Second))
		d.sweep(t.Context())
	}
	require.Zero(t, j.accepts())
	require.Equal(t, 2, j.race.sentBy(j.wallets[1]), "the silent miner sent only its claim and commit")
	require.Contains(t, logs.String(), unrevealedMinerMessage)
}

// A miner restarted after its reveal settles its journaled pinned job from the duty sweep: it counts from the
// first acceptable sweep after the start, and leaves a job a live assignment of this process settles to it.
func TestARestartedMinerSettlesItsJournaledJobFromItsFirstAcceptableSweep(t *testing.T) {
	j := newRaceJob(t, 1)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	miner := j.miners[0]
	box, _ := localMailbox(t)
	start := testStart()
	job := Work{ID: nonce(), JobID: j.id.Hex(), ExpiresAt: start.Add(raceLifetime).Unix()}
	require.NoError(t, rememberPinnedDelivery(t.Context(), miner, box, job, job.ID+"/outcome/x", digest, []byte("sealed")))
	var logs bytes.Buffer
	clock := &fakeClock{at: start}
	duty := func() *duty {
		d := newDuty(miner, minerCapacity{}, &models.MinerConfig{}, debugLog(&logs))
		d.now = clock.now
		return d
	}
	duty().sweep(t.Context())
	require.Zero(t, j.accepts(), "the client still has its turn")
	clock.set(start.Add(settlementFallbackDelay + time.Second))
	restarted := duty()
	restarted.sweep(t.Context())
	require.Zero(t, j.accepts(), "a restart counts from its own first acceptable sweep")
	require.Equal(t, 2, strings.Count(logs.String(), deferredSettlementMessage))
	restarted.settling = newSettlingJobs()
	release := restarted.settling.hold(strings.ToUpper(j.id.Hex()[2:]))
	clock.set(clock.now().Add(settlementFallbackDelay))
	restarted.sweep(t.Context())
	require.Zero(t, j.accepts(), "a job a live assignment of this process settles is left to it")
	require.Len(t, restarted.settlers, 1, "its settler is kept while the job is open")
	release()
	restarted.sweep(t.Context())
	require.Equal(t, 1, j.accepts(), "the fallback time has passed")
	require.Contains(t, logs.String(), fallbackSettlementMessage)
	restarted.sweep(t.Context())
	require.Equal(t, 1, j.accepts(), "a paid job is not settled again")
	require.Empty(t, restarted.settlers, "a settled job's settler is dropped")
	require.NotContains(t, logs.String(), `"job":"`+j.id.Hex()+`","job"`, "the job is named once per line")
	require.Zero(t, j.race.callsOf(getLogsMethod), "settlement reads no logs")
}

// A pinned job whose record the assignment removed after delivering leaves no settler behind in the sweep.
func TestTheSweepDropsTheSettlerOfAJobThatLeftTheJournal(t *testing.T) {
	j := newRaceJob(t, 1)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	miner := j.miners[0]
	box, _ := localMailbox(t)
	job := Work{ID: nonce(), JobID: j.id.Hex(), ExpiresAt: testStart().Add(raceLifetime).Unix()}
	require.NoError(t, rememberPinnedDelivery(t.Context(), miner, box, job, job.ID+"/outcome/x", digest, []byte("sealed")))
	d := newDuty(miner, minerCapacity{}, &models.MinerConfig{}, zerolog.Nop())
	d.sweep(t.Context())
	require.Len(t, d.settlers, 1)
	require.NoError(t, forgetPinnedDelivery(t.Context(), miner, job))
	d.sweep(t.Context())
	require.Empty(t, d.settlers)
}

// openedChain records the opened records the client drops.
type openedChain struct {
	roundChain
	forgotten []string
}

func (c *openedChain) ForgetOpened(_ context.Context, id string) error {
	c.forgotten = append(c.forgotten, id)
	return nil
}

// A bonded job a miner settled leaves the client's opened record in place: only a final job drops it.
func TestTheClientForgetsTheOpenedRecordOfAPinnedJobOnly(t *testing.T) {
	for _, tc := range []struct {
		name     string
		isBonded bool
		status   string
		want     int
	}{
		{name: "pinned and accepted", status: jobStatusAccepted, want: 1},
		{name: "bonded and challengeable", isBonded: true, status: jobStatusChallengeable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := &openedChain{roundChain: roundChain{status: tc.status, accepted: [32]byte{5}}}
			r := &round{chain: chain, job: Work{JobID: "0x1", Terms: Offer{IsBonded: tc.isBonded}}, log: zerolog.Nop()}
			require.NoError(t, r.awaitPayment(t.Context(), [32]byte{5}))
			require.Len(t, chain.forgotten, tc.want)
		})
	}
}
