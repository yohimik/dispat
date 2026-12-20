//go:build !tinygo && !windows

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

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
