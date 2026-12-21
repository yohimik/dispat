//go:build !tinygo

package sonic

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	corruptJournalText       = "{"
	legacyDutyBlockText      = "7"
	legacyDutyBlock          = 7
	readOnlyJournalMode      = 0o500
	writableJournalMode      = 0o700
	journalTestRecordMode    = 0o600
	journalTestBudgetScope   = "run"
	journalTestDepositWei    = 1
	journalTestBudgetLimitWS = 100
)

// TestCorruptOrUnreadableCursorsAreRefusedInWords: the juror pool, turnout and duty cursors, and the spending
// journal, refuse a corrupt file in words and pass on any other read failure, and never start again from scratch.
func TestCorruptOrUnreadableCursorsAreRefusedInWords(t *testing.T) {
	node, url := fakeChain(t)
	c, address := fakeWallet(t, node, url, "CURSORS")
	ctx := t.Context()
	node.Bond(address, sonictest.Wei(6))
	_, err := c.JurorPool(ctx)
	require.NoError(t, err)
	_, err = c.Turnout(ctx)
	require.NoError(t, err)
	require.NoError(t, c.SaveDutyState(t.Context(), DutyState{Next: 5, Cases: [][32]byte{{1}}}))
	pool, err := c.journalPath(c.stake.Hex() + ".pool")
	require.NoError(t, err)
	turnout, err := c.journalPath(c.jury.Hex() + ".turnout")
	require.NoError(t, err)
	duty, err := c.dutyPath()
	require.NoError(t, err)
	reads := map[string]func() error{
		pool:    func() error { _, err := c.JurorPool(ctx); return err },
		turnout: func() error { _, err := c.Turnout(ctx); return err },
		duty:    func() error { _, err := c.DutyState(t.Context()); return err },
	}
	for path, read := range reads {
		require.NoError(t, os.WriteFile(path, []byte(corruptJournalText), journalTestRecordMode))
		require.EqualError(t, read(), cursorUnavailableError, filepath.Base(path))
		require.NoError(t, os.Remove(path))
		require.NoError(t, os.Mkdir(path, writableJournalMode))
		require.Error(t, read(), "%s that cannot be read as a file", filepath.Base(path))
		require.NoError(t, os.Remove(path))
	}
	require.NoError(t, os.WriteFile(duty, []byte(legacyDutyBlockText), journalTestRecordMode))
	state, err := c.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{Next: legacyDutyBlock}, state, "an earlier build's bare block number still reads")

	pending, err := c.journalPath(address.Hex() + ".pending")
	require.NoError(t, err)
	budget := pending + "." + crypto.Keccak256Hash([]byte(journalTestBudgetScope)).Hex() + ".budget"
	require.NoError(t, os.WriteFile(budget, []byte(corruptJournalText), journalTestRecordMode))
	_, err = c.RewardSpent(journalTestBudgetScope)
	require.EqualError(t, err, invalidSpendingJournal)
	_, err = c.DepositStake(WithBudget(ctx, journalTestBudgetScope, sonictest.Wei(journalTestBudgetLimitWS)), sonictest.Wei(journalTestDepositWei))
	require.EqualError(t, err, invalidSpendingJournal, "nothing is signed against a budget that cannot be read")
	require.Empty(t, node.Methods())
}

// TestAJournalThatCannotBeWrittenRefusesBeforeAnythingIsSigned: with the journal folder read-only, records and
// cursors are refused with the file system's error, and no transaction is signed without its record.
func TestAJournalThatCannotBeWrittenRefusesBeforeAnythingIsSigned(t *testing.T) {
	node, url := fakeChain(t)
	c, address := fakeWallet(t, node, url, "READONLY")
	ctx := t.Context()
	node.Bond(address, sonictest.Wei(6))
	id := common.HexToHash("0x0f5")
	require.NoError(t, c.RememberBonded(t.Context(), id, []byte(`{}`)))
	require.NoError(t, os.Chmod(c.cfg.JournalDir, readOnlyJournalMode))
	t.Cleanup(func() { require.NoError(t, os.Chmod(c.cfg.JournalDir, writableJournalMode)) })
	require.ErrorIs(t, c.SaveDutyState(t.Context(), DutyState{Next: 1}), os.ErrPermission)
	require.ErrorIs(t, c.RememberBonded(t.Context(), id, []byte(`{}`)), os.ErrPermission)
	require.ErrorIs(t, c.ForgetBonded(t.Context(), id), os.ErrPermission)
	_, err := c.JurorPool(ctx)
	require.ErrorIs(t, err, os.ErrPermission, "the pool cursor is written after its read")
	_, err = c.Turnout(ctx)
	require.ErrorIs(t, err, os.ErrPermission)
	_, err = c.DepositStake(ctx, sonictest.Wei(journalTestDepositWei))
	require.Error(t, err)
	_, err = c.DepositStake(WithBudget(ctx, journalTestBudgetScope, sonictest.Wei(journalTestBudgetLimitWS)), sonictest.Wei(journalTestDepositWei))
	require.ErrorIs(t, err, os.ErrPermission)
	require.Empty(t, node.Methods(), "nothing signed without its journal")
	require.NoError(t, os.Chmod(c.cfg.JournalDir, writableJournalMode))
	jobs, err := c.BondedJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, jobs, 1, "the record the refused removal left is still there")
}
