//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"context"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	journalReadOnlyMode = 0o500
	journalWritableMode = 0o700
	journalRecordMode   = 0o600
)

// dutyReadMethods are the JSON-RPC reads a duty loop makes.
var dutyReadMethods = []string{"eth_call", "eth_getLogs", "eth_blockNumber", "eth_getBlockByNumber"}

// requireEveryDroppedReadIsReported drops each call of each read method the action makes, one run at a time, and
// requires the loop to report the endpoint's fault, as its error or in a log line, never to pass over it.
func (f *bondedFake) requireEveryDroppedReadIsReported(logs *bytes.Buffer, action func() error) {
	f.t.Helper()
	for _, method := range dutyReadMethods {
		for skip := 0; ; skip++ {
			f.faults.Fail(method, skip)
			logs.Reset()
			err := action()
			if !f.faults.IsFired() {
				f.faults.Clear()
				require.NoError(f.t, err, "%s with no dropped call", method)
				break
			}
			isReported := err != nil && strings.Contains(err.Error(), sonictest.FaultMessage) || strings.Contains(logs.String(), sonictest.FaultMessage)
			require.True(f.t, isReported, "dropped %s call %d is neither returned nor logged: %v\n%s", method, skip, err, logs.String())
		}
	}
}

// TestAJurorReportsEveryDroppedReadInEveryPhaseOfACase drops each chain read of the juror's duty loop in turn while
// a case moves through its claim, commit, reveal, ruling and closing, and requires each to be reported; the case
// still ends with the juror's vote revealed and the case resolved.
func TestAJurorReportsEveryDroppedReadInEveryPhaseOfACase(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(12))
	var logs bytes.Buffer
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.New(&logs))
	defer d.work.stop()
	d.decide = func(context.Context, marketapi.JobView, marketapi.RoundView, uint64, zerolog.Logger) ([32]byte, error) {
		return [32]byte(common.HexToHash("0xbad")), nil
	}
	serve := func() error { return d.serveJury(t.Context()) }
	id := common.HexToHash("0x7a1")
	seatedCase(t, f, d, id, fastRunSeconds)
	f.requireEveryDroppedReadIsReported(&logs, serve)
	f.node.Rewind(claimWindowSeconds)
	f.requireEveryDroppedReadIsReported(&logs, serve)
	require.Eventually(t, func() bool { require.NoError(t, serve()); return countSent(f.node, "jury.commitVote", juror) == 1 }, reexecutionWait, growthPoll)
	f.node.Rewind(fastCommitWindowSeconds)
	f.requireEveryDroppedReadIsReported(&logs, serve)
	require.Equal(t, 1, countSent(f.node, "jury.revealVote", juror))
	f.node.Rewind(revealWindowSeconds)
	f.requireEveryDroppedReadIsReported(&logs, serve)
	f.node.Rewind(appealWindowSeconds)
	f.requireEveryDroppedReadIsReported(&logs, serve)
	require.NoError(t, serve())
	require.Equal(t, 1, countSent(f.node, "market.resolve", juror))
	require.Empty(t, d.cases)
}

// TestTheMinerDutyWarnsWhenItsJournalCannotBeWrittenOrRead: a read-only journal folder leaves a disputed job's
// inputs unannounced and an ended job's record in place, each with a warning, and the next pass after the folder is
// writable again does both; a corrupt record stops the pass with a warning instead of acting on half a journal.
func TestTheMinerDutyWarnsWhenItsJournalCannotBeWrittenOrRead(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	var logs bytes.Buffer
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{}, zerolog.New(&logs))
	defer d.work.stop()
	disputed, ended := common.HexToHash("0x7b1"), common.HexToHash("0x7b2")
	disputedJob(t, f, disputed, common.HexToAddress("0xc1"), miner, common.HexToAddress("0x02"))
	f.node.AddJob(sonictest.JobOptions{ID: ended, Client: common.HexToAddress("0xc1"), Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusCancelled})
	for _, id := range []common.Hash{disputed, ended} {
		require.NoError(t, market.RememberBonded(t.Context(), id.Hex(), bondedRecord{Location: "dispat-offer:e30"}))
	}
	journal := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "dispat", "sonic")
	require.NoError(t, os.Chmod(journal, journalReadOnlyMode))
	t.Cleanup(func() { require.NoError(t, os.Chmod(journal, journalWritableMode)) })
	d.sweep(t.Context())
	require.Contains(t, logs.String(), "bonded job inputs not announced to its jury")
	require.Contains(t, logs.String(), "bonded job record not removed")
	require.Contains(t, logs.String(), "permission denied")
	require.Zero(t, countSent(f.node, "market.announceInputs", miner))

	require.NoError(t, os.Chmod(journal, journalWritableMode))
	logs.Reset()
	d.sweep(t.Context())
	require.Equal(t, 1, countSent(f.node, "market.announceInputs", miner))
	records, err := market.BondedRecords(t.Context())
	require.NoError(t, err)
	require.Equal(t, map[string]bondedRecord{disputed.Hex(): {Location: "dispat-offer:e30", Announced: true}}, records)

	paths, err := filepath.Glob(filepath.Join(journal, "*"+miner.Hex()+"-"+disputed.Hex()+".bonded"))
	require.NoError(t, err)
	require.Len(t, paths, 1)
	require.NoError(t, os.WriteFile(paths[0], []byte("{"), journalRecordMode))
	logs.Reset()
	d.sweep(t.Context())
	require.Contains(t, logs.String(), "journaled bonded jobs not read")
	require.Equal(t, 1, countSent(f.node, "market.announceInputs", miner), "nothing is acted on from a corrupt journal")
}

// TestTheMinerDutyReportsEveryDroppedRead drops each chain read of a miner's pass over its silenced commitments and
// its bonded jobs, and requires each to be reported; the challenge and the announcement are still sent once.
func TestTheMinerDutyReportsEveryDroppedRead(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	var logs bytes.Buffer
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{}, zerolog.New(&logs))
	defer d.work.stop()
	disputed := common.HexToHash("0x7c1")
	disputedJob(t, f, disputed, common.HexToAddress("0xc1"), miner, common.HexToAddress("0x02"))
	delivery := &bondedDelivery{Hash: [32]byte(common.HexToHash("0xbad"))}
	require.NoError(t, market.RememberBonded(t.Context(), disputed.Hex(), bondedRecord{Location: "dispat-offer:e30", Delivery: delivery}))
	silenced := common.HexToHash("0x7c2")
	f.node.AddJob(sonictest.JobOptions{ID: silenced, Client: common.HexToAddress("0xc1"), Miners: []common.Address{common.HexToAddress("0x02")}, Reward: (*hexutil.Big)(sonictest.Wei(2)),
		Status: sonictest.StatusSilenced, Result: common.HexToHash("0xbad"), DisclosedAgo: 60})
	_, err := market.client.CommitResult(t.Context(), marketapi.PendingResult{JobID: silenced.Hex(), Digest: common.HexToHash("0x900d"), Salt: common.HexToHash("0x5a17")})
	require.Error(t, err, "a silenced job takes no commitment")
	pending, err := market.client.PendingReveals(t.Context())
	require.NoError(t, err)
	require.Len(t, pending, 1, "the commitment was journaled before it was signed")
	f.requireEveryDroppedReadIsReported(&logs, func() error {
		d.challengeSilenced(t.Context())
		return nil
	})
	require.Equal(t, 1, countSent(f.node, "market.challenge", miner), "the silenced job's differing digest is challenged once")
	f.requireEveryDroppedReadIsReported(&logs, func() error {
		d.sweep(t.Context())
		return nil
	})
	require.Equal(t, 1, countSent(f.node, "market.announceInputs", miner), "announced once, after every dropped read")
	pending, err = market.client.PendingReveals(t.Context())
	require.NoError(t, err)
	require.Empty(t, pending)
}

// TestTheClientDutyReportsEveryDroppedRead drops each chain read of a client's pass over its opened and challenged
// jobs, before and after the job expired, and requires each to be reported and the job still settled.
func TestTheClientDutyReportsEveryDroppedRead(t *testing.T) {
	f := newBondedFake(t)
	var logs bytes.Buffer
	client, _ := f.projectDesk("CLIENT", "50 S")
	_, jurorAddress := f.minerDesk("JUROR")
	f.node.Bond(jurorAddress, sonictest.Wei(44))
	own := common.HexToHash("0x900d")
	opened := openGrowthJob(t, client.market, 1)
	require.NoError(t, client.market.RememberBonded(t.Context(), opened.Hex(), bondedRecord{Location: "dispat-offer:e30", Challenged: (*[32]byte)(&own)}))
	sweep := func() error {
		client.market.sweepClient(t.Context(), zerolog.New(&logs))
		return nil
	}
	f.requireEveryDroppedReadIsReported(&logs, sweep)
	f.node.Rewind(2 * 3600)
	f.requireEveryDroppedReadIsReported(&logs, sweep)
	require.NoError(t, sweep())
	ids, err := client.market.client.OpenedJobs(t.Context())
	require.NoError(t, err)
	require.Empty(t, ids, "the expired job is settled after every dropped read")
}

// TestTheAppealReserveRefusesAJobWhenAHeldJobCannotBeRead: the reserve counts an appeal bond for every bonded job
// the miner still holds; a held job that cannot be read refuses the new job instead of leaving its bond uncounted.
func TestTheAppealReserveRefusesAJobWhenAHeldJobCannotBeRead(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	held := common.HexToHash("0x7d1")
	f.challengeableJob(held, common.HexToAddress("0xc1"), common.HexToHash("0xbad"), miner, common.HexToAddress("0x02"))
	require.NoError(t, market.RememberBonded(t.Context(), held.Hex(), bondedRecord{Location: "dispat-offer:e30"}))
	reads := f.requireEveryDroppedCallFails("eth_call", func() error { return market.checkAppealReserve(t.Context(), sonictest.Wei(2)) })
	require.Positive(t, reads, "the held job is read")
}
