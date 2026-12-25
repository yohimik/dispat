package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/script"
)

// errBackupVersionWithoutClock and errRollbackWithoutClock refuse a nil
// clock before any binary is run or moved.
var (
	errBackupVersionWithoutClock = errors.New("selfupdate: BackupVersion has no clock: pass the composition root's")
	errRollbackWithoutClock      = errors.New("selfupdate: Rollback has no clock: pass the composition root's")
)

// BackupVersion is the version the kept binary reports, or an error when
// there is no backup or it does not run. It is what --check answers with
// before a rollback, and what a rollback verifies before committing to one.
func BackupVersion(ctx context.Context, scheduler clock.Schedulerx, exe string) (string, error) {
	if scheduler == nil {
		return "", errBackupVersionWithoutClock
	}
	backup := BackupPath(exe)
	if err := CheckRestorableBackup(exe); err != nil {
		return "", err
	}
	ctx, cancel := scheduler.WithTimeout(ctx, smokeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, backup, "--version")
	cmd.Env = append(os.Environ(), "DISPAT_UPDATE_CHECK=0")
	// The same bound the install's own smoke test takes: a binary that leaves
	// a child holding the output pipes must not hold the wait open.
	script.SetProcessGroup(cmd)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("selfupdate: the backup at %s does not run: %w", backup, err)
	}
	return parseVersionOutput(string(out)), nil
}

// parseVersionOutput picks the version out of what `dispat --version` prints:
// the logo, a blank line, then "dispat <version> (<platform>)". An output
// that does not read that way answers "", which every caller treats as
// "cannot tell", never as a match.
func parseVersionOutput(out string) string {
	for _, line := range strings.Split(out, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "dispat ")
		if !ok {
			continue
		}
		if version, _, ok := strings.Cut(rest, " ("); ok {
			return version
		}
	}
	return ""
}

// Rollback restores the backup over the running binary.
//
// The backup is run before any of that, for the same reason a download is: a
// corrupt file must not be discovered after it is the only dispat left. The
// rotation itself is Restore's, which the install command shares. A backup a
// crashed update left parked is put back before the backup is looked for.
func Rollback(ctx context.Context, scheduler clock.Schedulerx, exe string) (from, to string, err error) {
	if scheduler == nil {
		return "", "", errRollbackWithoutClock
	}
	if exe == "" {
		if exe, err = Executable(); err != nil {
			return "", "", fmt.Errorf("selfupdate: locating the running binary: %w", err)
		}
	}
	recoverParkedBackups(BackupPath(exe), scheduler.Now())
	to, err = BackupVersion(ctx, scheduler, exe)
	if err != nil {
		return "", "", err
	}
	from = parseVersionOutput(runVersion(ctx, scheduler, exe))
	if err := Restore(scheduler, exe); err != nil {
		// A rotation that put the backup in place and then failed to keep the
		// replaced binary is a rollback that happened, so it is reported as
		// one, with the leg that did not.
		if errors.Is(err, ErrBackupNotKept) {
			return from, to, err
		}
		return "", "", err
	}
	return from, to, nil
}

// runVersion asks a binary what it is, tolerating everything: the answer is
// only ever used to narrate what a rollback did.
func runVersion(ctx context.Context, scheduler clock.Schedulerx, path string) string {
	ctx, cancel := scheduler.WithTimeout(ctx, smokeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = append(os.Environ(), "DISPAT_UPDATE_CHECK=0")
	// The same bound the install's own smoke test takes: a binary that leaves
	// a child holding the output pipes must not hold the wait open.
	script.SetProcessGroup(cmd)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	return string(out)
}
