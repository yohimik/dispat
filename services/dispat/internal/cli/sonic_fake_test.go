//go:build !tinygo && !windows

package cli

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// openJobExpirySeconds passes the expiry the fake gives an open job by default, an hour after it opened.
const openJobExpirySeconds = 3601

// TestTheSonicEscrowCommandsMoveOnlyWhatTheJobAllows drives `dispat marketplace fund|refund|jobs|balance` and
// `dispat miner status|withdraw` against the fake chain: a fund above the run budget and a refund of a job that is
// still active or was paid are refused before signing, an elapsed job is expired and refunded, and the reads print
// what the chain holds.
func TestTheSonicEscrowCommandsMoveOnlyWhatTheJobAllows(t *testing.T) {
	c := newBondedCLI(t)
	open, paid := common.HexToHash("0x0f1"), common.HexToHash("0x0f2")
	c.node.OpenJob(sonictest.JobOptions{ID: open, Client: c.project, Reward: (*hexutil.Big)(sonictest.Wei(4)), Deposited: (*hexutil.Big)(sonictest.Wei(1))})
	c.node.AddJob(sonictest.JobOptions{ID: paid, Client: c.project, Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusAccepted})

	_, err := c.run("marketplace", "fund", open.Hex(), "60 S")
	require.EqualError(t, err, missingSonicBudget, "above rewards.maximumPerRun")
	out, err := c.run("marketplace", "fund", open.Hex(), "1 S")
	require.NoError(t, err)
	require.Contains(t, out, `"amount":"1 S","message":"Sonic escrow funded"`)
	_, err = c.run("marketplace", "refund", open.Hex())
	require.EqualError(t, err, "Sonic job is still active")
	_, err = c.run("marketplace", "refund", paid.Hex())
	require.EqualError(t, err, "Sonic settlement already accepted")
	signed := len(c.node.Methods())

	c.node.Rewind(openJobExpirySeconds)
	out, err = c.run("marketplace", "refund", open.Hex())
	require.NoError(t, err)
	require.Contains(t, out, "Sonic financial deadline reconciled")
	require.Contains(t, out, "Sonic contribution credited to sponsor")
	require.Equal(t, []string{"market.expire", "escrow.refund"}, c.node.Methods()[signed:])
	require.Equal(t, sonictest.Wei(2).String(), c.node.Stake(c.project).EscrowCredits.ToInt().String(), "both deposits are credited")

	out, err = c.run("marketplace", "jobs", open.Hex())
	require.NoError(t, err)
	require.Contains(t, out, `"job":"`+open.Hex()+`","client":"`+c.project.Hex()+`","status":"expired"`)
	out, err = c.run("miner", "status")
	require.NoError(t, err)
	require.Contains(t, out, "Recent Sonic marketplace jobs")
	out, err = c.run("marketplace", "balance")
	require.NoError(t, err)
	require.Contains(t, out, `"wallet":"`+c.project.Hex()+`","credit":"2 S"`)
	_, err = c.run("miner", "withdraw")
	require.ErrorContains(t, err, "rejected during estimation", "the miner has no credit to withdraw")
	out, err = c.run("marketplace", "withdraw")
	require.NoError(t, err)
	require.Contains(t, out, "Sonic withdrawal confirmed")
}

// TestAReleasingJurorBondIsShownWithItsDate: after `juror unbond` the stake and juror reports both say when the
// releasing bond comes back, and a command with an unreadable reward or no signer configuration is refused before
// the chain.
func TestAReleasingJurorBondIsShownWithItsDate(t *testing.T) {
	c := newBondedCLI(t)
	c.node.Deposit(c.miner, sonictest.Wei(20))
	_, err := c.run("miner", "juror", "bond", "4 S")
	require.NoError(t, err)
	signed := len(c.node.Methods())
	_, err = c.run("miner", "juror", "bond", "5 S", "--reward=many")
	require.Error(t, err)
	require.Len(t, c.node.Methods(), signed, "a reward that does not parse refuses the command before the bond is sent")
	out, err := c.run("miner", "juror", "unbond")
	require.NoError(t, err)
	require.Contains(t, out, "juror bond cut to zero: new jobs no longer count it")
	out, err = c.run("miner", "stake", "status")
	require.NoError(t, err)
	require.Contains(t, out, `"releasingBond":"4 S"`)
	require.Contains(t, out, `"releaseAt":`)
	out, err = c.run("miner", "juror", "status")
	require.NoError(t, err)
	require.Contains(t, out, "juror bond releasing: seats of jobs created before the cut can still lock it")

	c.cfg.Execution.Decentralized.Sonic = nil
	_, err = c.run("marketplace", "duty")
	require.EqualError(t, err, missingSonicConfig)
	_, err = c.run("marketplace", "stake", "status")
	require.EqualError(t, err, missingSonicConfig)
	c.cfg.Miner.Sonic = nil
	_, err = c.run("miner", "stake", "status")
	require.EqualError(t, err, missingSonicConfig)
}
