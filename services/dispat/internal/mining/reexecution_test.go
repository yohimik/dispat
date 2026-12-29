//go:build !tinygo && !windows

package mining

import (
	"context"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"runtime"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const reexecutionWait = 5 * time.Second

const (
	// A slow case's run outlasts every window of a fast case's round; the fast one's commit window ends an hour
	// and a minute after its claims.
	slowRunSeconds          = 7200
	fastRunSeconds          = 60
	claimWindowSeconds      = 3601
	fastCommitWindowSeconds = 3661
	revealWindowSeconds     = 3601
	appealWindowSeconds     = 86401
)

func TestReexecutionsRunBesideTheCallerBoundedAndStopWithoutLeaks(t *testing.T) {
	before := runtime.NumGoroutine()
	w := newReexecutions(1)
	release := make(chan struct{})
	slow := reexecutionKey{job: (common.Hash{1}).Hex()}
	queued := reexecutionKey{job: (common.Hash{2}).Hex()}
	started := make(chan struct{})
	w.start(t.Context(), slow, time.Now().Add(time.Hour), time.Hour, func(ctx context.Context) ([32]byte, error) {
		close(started)
		select {
		case <-release:
			return [32]byte{7}, nil
		case <-ctx.Done():
			return [32]byte{}, ctx.Err()
		}
	})
	// Runs take a free slot in no set order, so the slow run must hold the only slot before the next one starts.
	select {
	case <-started:
	case <-time.After(reexecutionWait):
		t.Fatal("the slow run did not start")
	}
	ran := make(chan struct{})
	w.start(t.Context(), queued, time.Now().Add(time.Hour), time.Minute, func(context.Context) ([32]byte, error) {
		close(ran)
		return [32]byte{8}, nil
	})
	require.Equal(t, time.Hour+time.Minute, w.backlog(), "both runs wait or run")
	exists, done, _, _ := w.result(queued)
	require.True(t, exists)
	require.False(t, done, "one slot: the second run waits for the first")
	close(release)
	require.Eventually(t, func() bool { _, done, digest, _ := w.result(queued); return done && digest == [32]byte{8} }, reexecutionWait, time.Millisecond)
	<-ran
	// The slow run frees its slot before it records its digest, so the queued run can be done first.
	require.Eventually(t, func() bool { _, done, _, _ := w.result(slow); return done }, reexecutionWait, time.Millisecond)
	_, _, digest, err := w.result(slow)
	require.NoError(t, err)
	require.Equal(t, [32]byte{7}, digest)
	require.Zero(t, w.backlog())
	w.forget(slow.job)
	exists, _, _, _ = w.result(slow)
	require.False(t, exists, "a forgotten case can run again")
	cut := reexecutionKey{job: (common.Hash{3}).Hex()}
	w.start(t.Context(), cut, time.Now().Add(time.Hour), time.Hour, func(ctx context.Context) ([32]byte, error) {
		<-ctx.Done()
		return [32]byte{}, ctx.Err()
	})
	w.stop()
	_, done, _, err = w.result(cut)
	require.True(t, done, "stop cancels a running re-execution and waits for it")
	require.ErrorIs(t, err, context.Canceled)
	// Polled by hand: require.Eventually counts its own goroutines.
	deadline := time.Now().Add(reexecutionWait)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	require.LessOrEqual(t, runtime.NumGoroutine(), before, "no goroutine outlives stop")
}

func TestReexecutionPastItsDeadlineIsCancelled(t *testing.T) {
	w := newReexecutions(1)
	defer w.stop()
	key := reexecutionKey{job: (common.Hash{4}).Hex()}
	w.start(t.Context(), key, time.Now().Add(50*time.Millisecond), time.Hour, func(ctx context.Context) ([32]byte, error) {
		<-ctx.Done()
		return [32]byte{}, ctx.Err()
	})
	require.Eventually(t, func() bool { _, done, _, err := w.result(key); return done && err == context.DeadlineExceeded }, reexecutionWait, time.Millisecond)
}

// seatedCase opens a disputed job with the given task timeout and walks its first round to voting with the juror
// seated, through the juror's own loop.
func seatedCase(t *testing.T, f *bondedFake, d *duty, id common.Hash, timeoutSeconds uint64) {
	t.Helper()
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	for _, miner := range miners {
		f.node.Deposit(miner, sonictest.Wei(100))
	}
	f.node.AddJob(sonictest.JobOptions{ID: id, Client: common.HexToAddress("0xc1"), Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(2)),
		Status: sonictest.StatusChallengeable, Result: common.HexToHash("0xbad"), DisclosedAgo: 60, TimeoutSecond: timeoutSeconds, ExpiresIn: 2 * 86400})
	watcher, _ := f.projectDesk("WATCHER", "50 S")
	_, err := watcher.Challenge(t.Context(), id.Hex(), "")
	require.NoError(t, err)
	f.node.Mine(6)
	require.NoError(t, d.serveJury(t.Context()))
	require.NoError(t, d.serveJury(t.Context()))
}

func TestAJurorServesOtherCasesWhileARunIsSlowAndCommitsWhenItEnds(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(12))
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	defer d.work.stop()
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	d.decide = func(ctx context.Context, job marketapi.JobView, _ marketapi.RoundView, _ uint64, _ zerolog.Logger) ([32]byte, error) {
		started <- struct{}{}
		select {
		case <-release:
			return [32]byte(common.HexToHash("0x900d")), nil
		case <-ctx.Done():
			return [32]byte{}, ctx.Err()
		}
	}
	slow, other := common.HexToHash("0x21"), common.HexToHash("0x22")
	seatedCase(t, f, d, slow, 60)
	require.Positive(t, countSent(f.node, "jury.claimSeat", juror))
	f.node.Rewind(3601)
	require.NoError(t, d.serveJury(t.Context()))
	require.NoError(t, d.serveJury(t.Context()))
	<-started
	claims := countSent(f.node, "jury.claimSeat", juror)
	seatedCase(t, f, d, other, 60)
	require.Greater(t, countSent(f.node, "jury.claimSeat", juror), claims, "the slow run does not stop the next case's seed and claims")
	require.Zero(t, countSent(f.node, "jury.commitVote", juror), "nothing is committed before the run ends")
	close(release)
	require.Eventually(t, func() bool {
		require.NoError(t, d.serveJury(t.Context()))
		return countSent(f.node, "jury.commitVote", juror) == 1
	}, reexecutionWait, 20*time.Millisecond, "the loop commits the finished run's digest on its next pass")
}

func TestAJurorDoesNotClaimASeatWhoseRunCannotFinishAfterItsBacklog(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(12))
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	defer d.work.stop()
	d.decide = func(ctx context.Context, _ marketapi.JobView, _ marketapi.RoundView, _ uint64, _ zerolog.Logger) ([32]byte, error) {
		<-ctx.Done()
		return [32]byte{}, ctx.Err()
	}
	long, next := common.HexToHash("0x31"), common.HexToHash("0x32")
	seatedCase(t, f, d, long, 80000)
	f.node.Rewind(3601)
	require.NoError(t, d.serveJury(t.Context()))
	require.NoError(t, d.serveJury(t.Context()))
	require.Equal(t, 80000*time.Second, d.work.backlog(), "the long run is queued")
	claims := countSent(f.node, "jury.claimSeat", juror)
	seatedCase(t, f, d, next, 80000)
	require.Equal(t, claims, countSent(f.node, "jury.claimSeat", juror), "a second 80000 s run would end past its commit deadline")
}

func TestAJurorRunsAFailedReexecutionAgainAndVotesNoInputsAtTheCommitMargin(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(6))
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	defer d.work.stop()
	calls := make(chan struct{}, 8)
	d.decide = func(context.Context, marketapi.JobView, marketapi.RoundView, uint64, zerolog.Logger) ([32]byte, error) {
		calls <- struct{}{}
		return [32]byte{}, errMissingInputs
	}
	caseHash := common.HexToHash("0x41")
	id := caseHash.Hex()
	seatedCase(t, f, d, caseHash, 60)
	f.node.Rewind(3601)
	require.NoError(t, d.serveJury(t.Context()))
	require.NoError(t, d.serveJury(t.Context()))
	<-calls
	require.Eventually(t, func() bool { _, done, _, _ := d.work.result(reexecutionKey{job: id}); return done }, reexecutionWait, time.Millisecond)
	require.NoError(t, d.serveJury(t.Context()))
	<-calls
	require.Zero(t, countSent(f.node, "jury.commitVote", juror), "a failed run is started again, not voted on, while time remains")
	// 60 s of task plus the hour's margin: past 3061 s the commit margin of ten minutes has begun.
	f.node.Rewind(3061)
	require.NoError(t, d.serveJury(t.Context()))
	require.Equal(t, 1, countSent(f.node, "jury.commitVote", juror), "at the commit margin the juror votes NO_INPUTS")
}

// TestAJurorAloneSeatsVotesRulesAndClosesACaseWhileAnotherCasesRunIsSlow is C1 and C4 of the R5 economics review:
// with nobody else acting, a juror whose re-execution of one case is still running seats the jury of another case
// at the end of its claims, commits, reveals, rules, closes and resolves it, each on the pass after it is due.
func TestAJurorAloneSeatsVotesRulesAndClosesACaseWhileAnotherCasesRunIsSlow(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(12))
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true, JuryReexecutions: 2}, zerolog.Nop())
	defer d.work.stop()
	slow, fast := common.HexToHash("0x51"), common.HexToHash("0x52")
	started := make(chan struct{}, 1)
	d.decide = func(ctx context.Context, job marketapi.JobView, _ marketapi.RoundView, _ uint64, _ zerolog.Logger) ([32]byte, error) {
		if job.ID != slow.Hex() {
			return [32]byte(common.HexToHash("0xbad")), nil
		}
		started <- struct{}{}
		<-ctx.Done()
		return [32]byte{}, ctx.Err()
	}
	seatedCase(t, f, d, slow, slowRunSeconds)
	seatedCase(t, f, d, fast, fastRunSeconds)
	f.node.Rewind(claimWindowSeconds)
	serve := func() {
		t.Helper()
		require.NoError(t, d.serveJury(t.Context()))
	}
	serve()
	require.Equal(t, 2, countSent(f.node, "jury.seatJury", juror), "the juror seats both juries itself")
	serve()
	select {
	case <-started:
	case <-time.After(reexecutionWait):
		t.Fatal("the slow case's run did not start")
	}
	require.Eventually(t, func() bool { serve(); return countSent(f.node, "jury.commitVote", juror) == 1 }, reexecutionWait, 20*time.Millisecond)
	f.node.Rewind(fastCommitWindowSeconds)
	serve()
	require.Equal(t, 1, countSent(f.node, "jury.revealVote", juror))
	f.node.Rewind(revealWindowSeconds)
	serve()
	require.Equal(t, 1, countSent(f.node, "jury.rule", juror))
	exists, done, _, _ := d.work.result(reexecutionKey{job: slow.Hex()})
	require.True(t, exists && !done, "the slow case's run is still going")
	f.node.Rewind(appealWindowSeconds)
	serve()
	serve()
	require.Equal(t, 1, countSent(f.node, "jury.close", juror))
	require.Equal(t, 1, countSent(f.node, "market.resolve", juror))
}

// TestAJurorCountsTheRunsOfSeatsItClaimedButHasNotStarted pins a bug: the claim's fit check counted only runs
// already queued, and runs start once a jury is seated, so a juror with one slot claimed two cases of one claim
// window whose runs could not both finish, and the second voted NO_INPUTS at its commit margin.
func TestAJurorCountsTheRunsOfSeatsItClaimedButHasNotStarted(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(12))
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	defer d.work.stop()
	seatedCase(t, f, d, common.HexToHash("0x61"), slowRunSeconds)
	claims := countSent(f.node, "jury.claimSeat", juror)
	require.Positive(t, claims)
	require.Equal(t, slowRunSeconds*time.Second, d.work.backlog(), "the claimed seat's run is owed before it starts")
	seatedCase(t, f, d, common.HexToHash("0x62"), fastRunSeconds)
	require.Equal(t, claims, countSent(f.node, "jury.claimSeat", juror), "a 60 s run after the 7200 s one owed would end past its commit deadline")
}
