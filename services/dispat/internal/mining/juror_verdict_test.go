//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"context"
	"errors"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// commitMarginRewindSeconds passes the commit margin of a seated 60 s case: its task plus the hour's margin.
const commitMarginRewindSeconds = 3061

// TestAJurorWhoseRunKeepsFailingVotesNoInputsAndSaysWhy: a re-execution that fails for another reason than
// missing inputs is retried while time remains; at the commit margin the juror commits NO_INPUTS and logs the
// failure as an error, since its seat then upholds the paid digest without having checked it.
func TestAJurorWhoseRunKeepsFailingVotesNoInputsAndSaysWhy(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(6))
	var logs bytes.Buffer
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.New(&logs))
	defer d.work.stop()
	broken := errors.New("the runtime refused the image")
	d.decide = func(context.Context, marketapi.JobView, marketapi.RoundView, uint64, zerolog.Logger) ([32]byte, error) {
		return [32]byte{}, broken
	}
	id := common.HexToHash("0x42")
	seatedCase(t, f, d, id, 60)
	f.node.Rewind(claimWindowSeconds)
	require.NoError(t, d.serveJury(t.Context()))
	require.NoError(t, d.serveJury(t.Context()))
	require.Eventually(t, func() bool { _, done, _, _ := d.work.result(reexecutionKey{job: id.Hex()}); return done }, reexecutionWait, time.Millisecond)
	f.node.Rewind(commitMarginRewindSeconds)
	require.NoError(t, d.serveJury(t.Context()))
	require.Equal(t, 1, countSent(f.node, "jury.commitVote", juror))
	observedVotes, err := market.client.PendingVotes(t.Context())
	votes := make([]sonic.PendingVote, len(observedVotes))
	for i, observed := range observedVotes {
		votes[i].JobID = common.HexToHash(observed.JobID)
		votes[i].Round = observed.Round
		votes[i].Digest = common.Hash(observed.Digest)
	}
	require.NoError(t, err)
	require.Len(t, votes, 1)
	require.Equal(t, sonic.NoInputs, votes[0].Digest)
	require.Contains(t, logs.String(), `"level":"error","job":"`+id.Hex()+`","error":"the runtime refused the image","message":"re-execution did not succeed before the commit deadline, voting NO_INPUTS"`)
}

// TestAJurorIgnoresAnnouncementsThatAreNotTheJobsOffer: only an announced offer that hashes to the job's recipe
// is re-executed; source mirrors and other announcements leave the juror without inputs.
func TestAJurorIgnoresAnnouncementsThatAreNotTheJobsOffer(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(6))
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	defer d.work.stop()
	id := common.HexToHash("0x43")
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	for _, miner := range miners {
		f.node.Deposit(miner, sonictest.Wei(100))
	}
	watcher, client := f.projectDesk("CLIENT", "50 S")
	f.node.AddJob(sonictest.JobOptions{ID: id, Client: client, Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(2)),
		Status: sonictest.StatusChallengeable, Result: common.HexToHash("0xbad"), DisclosedAgo: 60})
	_, err := watcher.Challenge(t.Context(), id.Hex(), "")
	require.NoError(t, err)
	for _, location := range []string{offerLocationPrefix + "e30", sourceLocation(mirrorURL), "https://example.org/offer"} {
		require.NoError(t, watcher.market.AnnounceInputs(t.Context(), id.Hex(), location))
	}
	f.node.Mine(6)
	require.NoError(t, d.serveJury(t.Context()))
	job, err := market.client.Job(t.Context(), id.Hex())
	require.NoError(t, err)
	round, err := market.client.JuryRound(t.Context(), id.Hex(), 0)
	require.NoError(t, err)
	head, err := market.client.Head(t.Context())
	require.NoError(t, err)
	_, err = d.verdict(t.Context(), job, round, head, zerolog.Nop())
	require.ErrorIs(t, err, errMissingInputs)
}
