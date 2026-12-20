//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// TestTheClientDutyAppealsAnUpheldChallengeOnlyOnWhatItRead: every read the client duty's appeal decision rests
// on is dropped in turn; a pass that lost one reports it and appeals nothing, a refused appeal is an error, and
// the pass that reads everything appeals.
func TestTheClientDutyAppealsAnUpheldChallengeOnlyOnWhatItRead(t *testing.T) {
	f := newBondedFake(t)
	ctx := t.Context()
	client, clientAddress := f.projectDesk("CLIENT", "50 S")
	jurorConfig, jurorAddress := f.minerConfig("JUROR")
	juror := openMinerDesk(t, jurorConfig)
	f.node.Bond(jurorAddress, sonictest.Wei(6))
	id, paid := common.HexToHash("0x0a9"), common.HexToHash("0x0b")
	f.challengeableJob(id, clientAddress, paid, common.HexToAddress("0x01"), common.HexToAddress("0x02"))
	_, err := client.Challenge(ctx, id.Hex(), "")
	require.NoError(t, err)
	f.node.Mine(6)
	_, err = juror.Draw(ctx, id.Hex())
	require.NoError(t, err)
	_, err = juror.ClaimSeats(ctx, id.Hex(), zerolog.Nop())
	require.NoError(t, err)
	f.node.Rewind(claimWindowSeconds)
	_, err = juror.Seat(ctx, id.Hex())
	require.NoError(t, err)
	_, err = juror.Vote(ctx, id.Hex(), paid.Hex())
	require.NoError(t, err)
	f.node.Rewind(fastCommitWindowSeconds)
	_, err = juror.Vote(ctx, id.Hex(), "")
	require.NoError(t, err)
	f.node.Rewind(revealWindowSeconds)
	_, err = juror.Rule(ctx, id.Hex())
	require.NoError(t, err)

	var logs bytes.Buffer
	log := zerolog.New(&logs)
	ruled := len(f.node.Methods())
	f.node.Fail("jury.appeal")
	client.market.sweepClient(ctx, log)
	require.Contains(t, logs.String(), `"level":"error"`)
	require.Contains(t, logs.String(), "ruling that upholds a digest this client's re-execution disputes not appealed")
	f.node.Fail("")
	for skip := 0; ; skip++ {
		logs.Reset()
		f.faults.Fail("eth_call", skip)
		client.market.sweepClient(ctx, log)
		if !f.faults.IsFired() {
			break
		}
		require.Regexp(t, `"level":"(warn|error)"`, logs.String(), "dropped read %d is reported", skip)
		require.Len(t, f.node.Methods(), ruled, "dropped read %d: nothing is appealed on a missing answer", skip)
	}
	f.faults.Clear()
	require.Equal(t, "jury.appeal", f.node.Methods()[len(f.node.Methods())-1], "the pass that read everything appeals")
	require.Contains(t, logs.String(), "appealed a ruling that upholds a digest this client's re-execution disputes")
}
