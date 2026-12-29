//go:build !tinygo && !windows

package mining

import (
	"context"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// openJobExpirySeconds passes the expiry the fake gives an open job by default, an hour after it opened.
const openJobExpirySeconds = 3601

// deskStep is one case command a person can type, refused in words while the case is elsewhere.
type deskStep struct {
	name string
	send func(ctx context.Context, desk *Desk, id string) error
}

func deskSteps() []deskStep {
	discard := func(_ string, err error) error { return err }
	return []deskStep{
		{"finalize", func(ctx context.Context, d *Desk, id string) error { return discard(d.Finalize(ctx, id)) }},
		{"escalate", func(ctx context.Context, d *Desk, id string) error { return discard(d.Escalate(ctx, id)) }},
		{"expire", func(ctx context.Context, d *Desk, id string) error { return discard(d.Expire(ctx, id)) }},
		{"draw", func(ctx context.Context, d *Desk, id string) error { return discard(d.Draw(ctx, id)) }},
		{"claim", func(ctx context.Context, d *Desk, id string) error {
			_, err := d.ClaimSeats(ctx, id, zerolog.Nop())
			return err
		}},
		{"seat", func(ctx context.Context, d *Desk, id string) error { return discard(d.Seat(ctx, id)) }},
		{"vote", func(ctx context.Context, d *Desk, id string) error { return discard(d.Vote(ctx, id, NoInputsVote)) }},
		{"rule", func(ctx context.Context, d *Desk, id string) error { return discard(d.Rule(ctx, id)) }},
		{"appeal", func(ctx context.Context, d *Desk, id string) error { return discard(d.Appeal(ctx, id)) }},
		{"close", func(ctx context.Context, d *Desk, id string) error { return discard(d.CloseCase(ctx, id)) }},
		{"resolve", func(ctx context.Context, d *Desk, id string) error { return discard(d.Resolve(ctx, id)) }},
	}
}

// requireRefusals sends every step but the allowed ones and requires each refusal to name the job's state, and
// that none of them reached the chain.
func requireRefusals(t *testing.T, f *bondedFake, desk *Desk, id common.Hash, refusals map[string]string) {
	t.Helper()
	before := len(f.node.Methods())
	for _, step := range deskSteps() {
		want, isRefused := refusals[step.name]
		if !isRefused {
			continue
		}
		err := step.send(t.Context(), desk, id.Hex())
		require.Error(t, err, step.name)
		require.Contains(t, err.Error(), want, step.name)
	}
	require.Len(t, f.node.Methods(), before, "no refused step reached the chain")
}

func TestEveryCaseStepRefusesAJobInAnotherStateAndNamesIt(t *testing.T) {
	f := newBondedFake(t)
	ctx := t.Context()
	client, clientAddress := f.projectDesk("CLIENT", "50 S")
	jurorConfig, jurorAddress := f.minerConfig("JUROR")
	juror := openMinerDesk(t, jurorConfig)
	miner, minerAddress := f.minerDesk("MINER")
	f.node.Bond(jurorAddress, sonictest.Wei(6))
	id := common.HexToHash("0x5e")
	f.challengeableJob(id, clientAddress, common.HexToHash("0x0b"), minerAddress, common.HexToAddress("0x02"))
	job := "job " + id.Hex() + " is "
	disputedOnly := job + "challengeable; this step needs it disputed"
	requireRefusals(t, f, client, id, map[string]string{
		"escalate": job + "challengeable; this step needs it open", "expire": job + "challengeable; this step needs it open",
		"draw": disputedOnly, "claim": disputedOnly, "seat": disputedOnly, "vote": disputedOnly, "rule": disputedOnly,
		"appeal": disputedOnly, "close": disputedOnly, "resolve": disputedOnly,
	})

	_, err := client.Challenge(ctx, id.Hex(), "")
	require.NoError(t, err)
	phase := func(current, wanted string) string {
		return "the case of job " + id.Hex() + " is " + current + "; this step needs it " + wanted
	}
	requireRefusals(t, f, client, id, map[string]string{
		"finalize": job + "disputed; this step needs it challengeable or silenced",
		"claim":    phase("seeding", "claiming"), "seat": phase("seeding", "claiming"), "vote": phase("seeding", "voting"),
		"rule": phase("seeding", "voting"), "appeal": phase("seeding", "ruled"), "close": phase("seeding", "ruled"),
		"resolve": phase("seeding", "final"),
	})

	f.node.Mine(6)
	_, err = juror.Draw(ctx, id.Hex())
	require.NoError(t, err)
	requireRefusals(t, f, miner, id, map[string]string{
		"draw": phase("claiming", "seeding"), "claim": noTicketsError, "vote": phase("claiming", "voting"),
	})
	_, err = juror.ClaimSeats(ctx, id.Hex(), zerolog.Nop())
	require.NoError(t, err)
	f.node.Rewind(claimWindowSeconds)
	_, err = client.Seat(ctx, id.Hex())
	require.NoError(t, err)
	requireRefusals(t, f, juror, id, map[string]string{"rule": "waits until", "claim": phase("voting", "claiming")})
	requireRefusals(t, f, miner, id, map[string]string{"vote": noSeatError})
	_, err = juror.Vote(ctx, id.Hex(), common.HexToHash("0x0c").Hex())
	require.NoError(t, err)

	f.node.Rewind(fastCommitWindowSeconds)
	stranger := openDeskElsewhere(t, jurorConfig)
	requireRefusals(t, f, stranger, id, map[string]string{"vote": "no vote of this signer is journaled for job " + id.Hex()})
	f.node.Rewind(revealWindowSeconds)
	requireRefusals(t, f, juror, id, map[string]string{"vote": "closed this step at"})
	_, err = client.Rule(ctx, id.Hex())
	require.NoError(t, err)

	requireRefusals(t, f, juror, id, map[string]string{
		"appeal":  "this wallet sat in the first round of job " + id.Hex() + " and cannot appeal it",
		"resolve": phase("ruled", "final"),
	})
	f.node.Rewind(appealWindowSeconds)
	requireRefusals(t, f, miner, id, map[string]string{"appeal": "closed this step at"})
	_, err = client.CloseCase(ctx, id.Hex())
	require.NoError(t, err)
	requireRefusals(t, f, client, id, map[string]string{"close": phase("final", "ruled")})
	report, err := client.Case(ctx, id.Hex())
	require.NoError(t, err)
	require.Equal(t, "resolve", report.Next)
	_, err = client.Resolve(ctx, id.Hex())
	require.NoError(t, err)
}

func openMinerDesk(t *testing.T, cfg *models.MinerConfig) *Desk {
	t.Helper()
	desk, err := OpenMinerDesk(t.Context(), cfg, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(t, err)
	t.Cleanup(desk.Close)
	return desk
}

// openDeskElsewhere opens a signer as another machine would: a configuration folder without its journal.
func openDeskElsewhere(t *testing.T, cfg *models.MinerConfig) *Desk {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	return openMinerDesk(t, cfg)
}

func TestAnOpenJobIsExpiredOnlyAfterItsExpiryAndEscalatedOnlyWhenDigestsDisagree(t *testing.T) {
	f := newBondedFake(t)
	ctx := t.Context()
	client, clientAddress := f.projectDesk("CLIENT", "50 S")
	id := common.HexToHash("0x0e")
	f.node.OpenJob(sonictest.JobOptions{ID: id, Client: clientAddress, Reward: (*hexutil.Big)(sonictest.Wei(2))})
	_, err := client.Expire(ctx, id.Hex())
	require.ErrorContains(t, err, "job "+id.Hex()+" expires at ")
	_, err = client.Escalate(ctx, id.Hex())
	require.ErrorContains(t, err, notEscalatableError)
	report, err := client.Case(ctx, id.Hex())
	require.NoError(t, err)
	require.Equal(t, nothingDueStep, report.Next)
	f.node.Rewind(openJobExpirySeconds)
	report, err = client.Case(ctx, id.Hex())
	require.NoError(t, err)
	require.Equal(t, "expire", report.Next)
	_, err = client.Expire(ctx, id.Hex())
	require.NoError(t, err)
	require.Equal(t, "market.expire", f.node.Methods()[len(f.node.Methods())-1])
}
