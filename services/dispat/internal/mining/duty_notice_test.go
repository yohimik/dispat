//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// TestClosingARunNamesEveryJobThatStillNeedsTheClientDuty is G3: a run that ends while a case is open on one of
// its jobs, whoever challenged, or while a payout can still be challenged, warns what to keep running and until
// when; a job without either needs nothing.
func TestClosingARunNamesEveryJobThatStillNeedsTheClientDuty(t *testing.T) {
	f := newBondedFake(t)
	client, _ := f.projectDesk("CLIENT", "50 S")
	_, jurorAddress := f.minerDesk("JUROR")
	f.node.Bond(jurorAddress, sonictest.Wei(80))
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	paid := common.HexToHash("0xbad")
	challengeable := openBondedJob(t, client.market, 2)
	f.node.Disclose(challengeable, paid, miners, 60)
	disputed := openBondedJob(t, client.market, 3)
	f.node.Disclose(disputed, paid, miners, 60)
	watcher, _ := f.projectDesk("WATCHER", "50 S")
	_, err := watcher.Challenge(t.Context(), disputed.Hex(), "")
	require.NoError(t, err)
	openBondedJob(t, client.market, 4)

	var logs bytes.Buffer
	session := &Session{chain: client.market, log: zerolog.New(&logs)}
	session.Close()
	end, err := client.market.client.ChallengeEnd(t.Context(), challengeable.Hex())
	require.NoError(t, err)
	_, rounds := f.node.Case(disputed)
	require.Empty(t, rounds[0], "nobody sits yet")
	current, err := client.market.client.Case(t.Context(), disputed.Hex())
	require.NoError(t, err)
	round, err := client.market.client.JuryRound(t.Context(), disputed.Hex(), current.Round)
	require.NoError(t, err)
	output := logs.String()
	require.Contains(t, output, `"level":"warn"`)
	require.Contains(t, output, fmt.Sprintf(challengeableDutyFormat, challengeable.Hex(), formatTime(end), challengeable.Hex()))
	require.Contains(t, output, fmt.Sprintf(openCaseDutyFormat, disputed.Hex(), formatTime(round.SeedDeadline), disputed.Hex()), "a day after a third wallet's challenge")
	require.Equal(t, 2, bytes.Count(logs.Bytes(), []byte("dispat marketplace duty")), "the open job needs no duty")
}

func TestTheCaseDutyRunsPastEveryDeadlineTheCaseHolds(t *testing.T) {
	const seedDeadline, revealEnd, appealEnd = 1000, 5000, 9000
	day := uint64(appealWindow.Seconds())
	require.Equal(t, uint64(seedDeadline), caseDutyEnd(marketapi.CaseView{}, marketapi.RoundView{SeedDeadline: seedDeadline}))
	require.Equal(t, revealEnd+day, caseDutyEnd(marketapi.CaseView{}, marketapi.RoundView{SeedDeadline: seedDeadline, RevealEnd: revealEnd}), "a first round's ruling may be appealed for a day")
	require.Equal(t, uint64(revealEnd), caseDutyEnd(marketapi.CaseView{Round: 1, AppealEnd: seedDeadline}, marketapi.RoundView{SeedDeadline: seedDeadline, RevealEnd: revealEnd}), "an appeal round ends with its reveals")
	require.Equal(t, uint64(appealEnd), caseDutyEnd(marketapi.CaseView{AppealEnd: appealEnd}, marketapi.RoundView{}))
}

// TestTheEndOfRunNoticeReportsADroppedRead drops each chain read of the end-of-run duty notice in turn: the run
// still ends, and the notice says that it could not tell which jobs need the client duty instead of naming none.
func TestTheEndOfRunNoticeReportsADroppedRead(t *testing.T) {
	f := newBondedFake(t)
	client, _ := f.projectDesk("CLIENT", "50 S")
	_, jurorAddress := f.minerDesk("JUROR")
	f.node.Bond(jurorAddress, sonictest.Wei(80))
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	disputed := openBondedJob(t, client.market, 3)
	f.node.Disclose(disputed, common.HexToHash("0xbad"), miners, 60)
	watcher, _ := f.projectDesk("WATCHER", "50 S")
	_, err := watcher.Challenge(t.Context(), disputed.Hex(), "")
	require.NoError(t, err)
	var logs bytes.Buffer
	f.requireEveryDroppedReadIsReported(&logs, func() error {
		client.market.reportPendingDuties(t.Context(), zerolog.New(&logs))
		return nil
	})
	require.Contains(t, logs.String(), disputed.Hex(), "with every read answered the notice names the job")
}
