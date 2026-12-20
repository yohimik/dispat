//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// committedDeskCase seats a juror with a journaled, not yet revealed vote for the paid digest on a job the client
// challenged, and returns the client's and the juror's desks.
func committedDeskCase(t *testing.T, f *bondedFake, id, paid common.Hash) (client, juror *Desk) {
	t.Helper()
	ctx := t.Context()
	client, clientAddress := f.projectDesk("CLIENT", "50 S")
	jurorConfig, jurorAddress := f.minerConfig("JUROR")
	juror = openMinerDesk(t, jurorConfig)
	f.node.Bond(jurorAddress, sonictest.Wei(6))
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
	return client, juror
}

// TestNoDeskReportIsBuiltOnADroppedRead: the case, pool and juror reports a person decides on (to challenge,
// appeal, bond or release) fail when any read behind them is dropped, rather than show a zero as a fact.
func TestNoDeskReportIsBuiltOnADroppedRead(t *testing.T) {
	f := newBondedFake(t)
	ctx := t.Context()
	id := common.HexToHash("0x0ab")
	client, juror := committedDeskCase(t, f, id, common.HexToHash("0x0b"))
	gross := sonictest.Wei(2)
	reports := map[string]func() error{
		"case": func() error {
			_, err := client.Case(ctx, id.Hex())
			return err
		},
		"pool of a job": func() error {
			_, err := client.Pool(ctx, nil, id.Hex())
			return err
		},
		"pool of a reward": func() error {
			_, err := client.Pool(ctx, gross, "")
			return err
		},
		"juror": func() error {
			_, err := juror.Juror(ctx, gross)
			return err
		},
		"stake": func() error {
			_, err := juror.StakeStatus(ctx, "")
			return err
		},
	}
	for _, report := range reports {
		for _, method := range []string{"eth_call", "eth_getLogs", "eth_getBlockByNumber"} {
			f.requireEveryDroppedCallFails(method, report)
		}
	}
}

// TestACaseStepIsNotSentOnADroppedRead: a reveal reads the case, the seats and the journal first; a dropped read
// fails the command and signs nothing.
func TestACaseStepIsNotSentOnADroppedRead(t *testing.T) {
	f := newBondedFake(t)
	ctx := t.Context()
	id := common.HexToHash("0x0ac")
	_, juror := committedDeskCase(t, f, id, common.HexToHash("0x0b"))
	f.node.Rewind(fastCommitWindowSeconds)
	before := len(f.node.Methods())
	for skip := 0; ; skip++ {
		f.faults.Fail("eth_call", skip)
		_, err := juror.Vote(ctx, id.Hex(), "")
		if !f.faults.IsFired() {
			f.faults.Clear()
			require.NoError(t, err)
			break
		}
		require.ErrorContains(t, err, sonictest.FaultMessage)
		require.Len(t, f.node.Methods(), before, "dropped read %d signs nothing", skip)
	}
	require.Equal(t, "jury.revealVote", f.node.Methods()[len(f.node.Methods())-1])
}

// TestAJurorDutyPassRevealsOnlyOnWhatItRead: the juror's loop reads the head, the case, the round and the seats
// before it reveals; a pass that lost one of those reads reports it and signs nothing, a read lost after the reveal
// only delays moving the case on, and some pass reveals.
func TestAJurorDutyPassRevealsOnlyOnWhatItRead(t *testing.T) {
	f := newBondedFake(t)
	id := common.HexToHash("0x0ad")
	_, juror := committedDeskCase(t, f, id, common.HexToHash("0x0b"))
	var logs bytes.Buffer
	d := newDuty(juror.market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.New(&logs))
	defer d.work.stop()
	f.node.Rewind(fastCommitWindowSeconds)
	before := len(f.node.Methods())
	for skip := 0; len(f.node.Methods()) == before; skip++ {
		logs.Reset()
		f.faults.Fail("eth_call", skip)
		err := d.serveJury(t.Context())
		require.True(t, f.faults.IsFired(), "some pass reveals before the reads run out")
		if err != nil {
			require.ErrorContains(t, err, sonictest.FaultMessage)
			continue
		}
		require.Contains(t, logs.String(), sonictest.FaultMessage, "dropped read %d is reported", skip)
		if len(f.node.Methods()) > before {
			require.Contains(t, logs.String(), "bonded job step not confirmed", "the read dropped after the reveal is the case's next step")
		}
	}
	f.faults.Clear()
	require.Equal(t, []string{"jury.revealVote"}, f.node.Methods()[before:])
}
