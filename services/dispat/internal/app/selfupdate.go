package app

// The `dispat self-update` command: dispat replacing its own binary with one
// downloaded from its GitHub releases, and the notice every other command can
// print on its way out when a newer one is available.
//
// Like the manifest commands, this reads no config file and needs no git
// repository — it is about the binary, not about the repository the binary is
// pointed at — so it is package-level rather than a method on App. It renders
// the same two ways they do: a report on Out for a terminal, structured events
// through Log when the run asked for JSON.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/selfupdate"
	"github.com/yohimik/kit/pkg/logger"
)

// errSelfUpdateWithoutClock is SelfUpdate's refusal of options with no Clock.
var errSelfUpdateWithoutClock = errors.New("app: the self-update options have no clock: set their Clock")

// SelfUpdateOptions is one `dispat self-update` invocation.
type SelfUpdateOptions struct {
	// Clock is what every download, version check and backup date is
	// measured on. Required: SelfUpdate refuses to run without one.
	Clock clock.Schedulerx
	// Build is what the running binary knows about itself.
	Build selfupdate.Build
	// Source is where the replacement comes from.
	Source selfupdate.Source
	// Release names an exact version to install instead of the latest one.
	Release string
	// Check reports what the same invocation would do and changes nothing.
	Check bool
	// Force installs the selected release even when it is not newer, which is
	// how a damaged binary is repaired and how a prerelease line is left.
	Force bool
	// Rollback restores the backup instead of downloading anything.
	Rollback bool
	// GOOS and GOARCH are the platform the binary is for. Fields rather than
	// runtime constants so a test can ask for a platform it is not running.
	GOOS, GOARCH string
	// JSON renders events through Log instead of the report.
	JSON bool
	// Out receives the report.
	Out io.Writer
	// Log carries the events in JSON mode and the failures in both.
	Log zerolog.Logger
}

// SelfUpdate performs, or merely reports, one self-update.
//
// pending is whether the same invocation without Check would change the
// binary, which is the one question Check answers and the only thing that
// decides its exit code. It is false whenever the command actually did the
// work, so an ordinary run never looks like a failed gate.
func SelfUpdate(ctx context.Context, opts SelfUpdateOptions) (pending bool, err error) {
	if opts.Clock == nil {
		return false, errSelfUpdateWithoutClock
	}
	if opts.Rollback {
		return rollback(ctx, opts)
	}
	if opts.Build.Origin == selfupdate.OriginDev {
		err := errors.New("this is a local build, with no released version to compare against")
		logbridge.FromZerolog(opts.Log).Error("self-update is for release binaries",
			logger.Err(err),
		)
		return false, err
	}

	rel, err := resolve(ctx, opts)
	if err != nil {
		logbridge.FromZerolog(opts.Log).Error("self-update failed",
			logger.Err(err),
		)
		return false, err
	}
	change := isBinaryChange(opts, rel)

	// The notes are read off the response that already chose the release, so
	// what the user is told afterwards describes the release that was selected
	// rather than whatever a second call might return. It happens here, before
	// the asset is even looked up, let alone downloaded.
	//
	// Only when something would change: the notes of the release already
	// running answer no question, and reporting that it carries none would be
	// noise about a release nobody asked about.
	var notes selfupdate.Notes
	if change {
		notes = readNotes(opts, rel)
	}

	if opts.Check {
		report(opts, rel, notes, change)
		if change && opts.Build.Origin == selfupdate.OriginRelease {
			reportBackupSlot(opts)
		}
		return change, nil
	}
	if !change {
		reportUpToDate(opts, rel)
		return false, nil
	}
	exe, backup, err := installRelease(ctx, opts, rel)
	if err != nil {
		return false, err
	}
	reportInstalled(opts, installedUpdate{rel: rel, notes: notes, exe: exe, backup: backup})
	return false, nil
}

// isBinaryChange is whether this invocation would change the binary, which
// is the whole of what --check answers. Nothing downgrades on its own: only
// naming a version, or forcing the install, reaches a release that is not
// newer.
func isBinaryChange(opts SelfUpdateOptions, rel selfupdate.Release) bool {
	cur, _ := ccme.ParseVersion(opts.Build.Version) // Describe only reports parseable versions
	switch {
	case opts.Force:
		return true
	case opts.Release != "":
		return rel.Version.Compare(cur) != 0
	default:
		return rel.Version.Compare(cur) > 0
	}
}

// reportUpToDate says the running binary is already the release selected.
func reportUpToDate(opts SelfUpdateOptions, rel selfupdate.Release) {
	if opts.JSON {
		logbridge.FromZerolog(opts.Log).Info("already on the latest release",
			logger.Str("version", opts.Build.Version),
			logger.Str("latest", rel.Version.String()),
		)
		return
	}
	fmt.Fprintf(opts.Out, "dispat %s is already the latest release (%s)\n", opts.Build.Version, rel.Tag)
	fmt.Fprintln(opts.Out, "install it again anyway with --force")
}

// installRelease replaces the running binary with the release's asset for
// this platform, and returns the binary's path (empty when it cannot be
// resolved) and the backup of the binary it replaced.
func installRelease(ctx context.Context, opts SelfUpdateOptions, rel selfupdate.Release) (string, string, error) {
	// A go install build is replaced by another go install: rewriting the
	// file the Go toolchain owns would work exactly until the next one.
	if opts.Build.Origin == selfupdate.OriginGoInstall {
		err := fmt.Errorf("this dispat was installed with go install; update it with: %s",
			selfupdate.GoInstallCommand)
		logbridge.FromZerolog(opts.Log).Error("self-update cannot replace a go install build",
			logger.Err(err),
		)
		return "", "", err
	}

	asset, ok := rel.Asset(opts.GOOS, opts.GOARCH)
	if !ok {
		err := fmt.Errorf("%s carries no %s: it has %s", rel.Tag,
			selfupdate.AssetName(opts.GOOS, opts.GOARCH), strings.Join(rel.AssetNames(), ", "))
		logbridge.FromZerolog(opts.Log).Error("no binary for this platform",
			logger.Err(err),
		)
		return "", "", err
	}

	if !opts.JSON {
		fmt.Fprintf(opts.Out, "downloading %s (%s)\n", asset.Name, humanBytes(asset.Size))
	}
	installer := selfupdate.NewInstaller(opts.Clock, selfupdate.InstallerSettings{
		Client:    opts.Source.Client,
		Validator: selfupdate.NewVersionValidator(opts.Clock, selfupdate.VersionValidator{Want: rel.Version.String()}),
		Token:     opts.Source.Token,
		Log:       opts.Log,
	})
	backup, err := installer.Install(ctx, asset)
	if errors.Is(err, selfupdate.ErrPreviousBackupCleanup) {
		logbridge.FromZerolog(opts.Log).Warn("update installed, but the older rollback copy could not be cleaned up",
			logger.Err(err),
			logger.Str("backup", backup),
		)
		err = nil
	}
	if err != nil {
		logbridge.FromZerolog(opts.Log).Error("self-update failed",
			logger.Err(err),
		)
		return "", "", err
	}
	exe, exeErr := selfupdate.Executable()
	if exeErr != nil {
		// The install already succeeded through its own path resolution; only
		// this report cannot say where the binary lives, and telling the user
		// it was installed "at " nowhere would be a lie.
		exe = ""
		logbridge.FromZerolog(opts.Log).Warn("installed, but the binary's own path cannot be resolved",
			logger.Err(exeErr),
		)
	}
	return exe, backup, nil
}

// installedUpdate is what an installed update reports: the release, its
// notes, where the binary is and where the replaced one was kept.
type installedUpdate struct {
	rel         selfupdate.Release
	notes       selfupdate.Notes
	exe, backup string
}

// reportInstalled reports an installed update, as one event in JSON mode and
// as the report otherwise.
func reportInstalled(opts SelfUpdateOptions, u installedUpdate) {
	if opts.JSON {
		log := logbridge.FromZerolog(opts.Log)
		if log.IsEnabled(logger.LevelInfo) {
			fields := []logger.Field{logger.Str("version", u.rel.Version.String()), logger.Str("tag", u.rel.Tag)}
			if u.exe != "" {
				fields = append(fields, logger.Str("path", u.exe))
			}
			fields = append(fields, logger.Str("backup", u.backup))
			log.Info("update installed", appendNotesFields(fields, opts, u.rel, u.notes)...)
		}
		return
	}
	if u.exe != "" {
		fmt.Fprintf(opts.Out, "installed dispat %s at %s\n", u.rel.Version.String(), u.exe)
	} else {
		fmt.Fprintf(opts.Out, "installed dispat %s\n", u.rel.Version.String())
	}
	if u.backup != "" {
		fmt.Fprintf(opts.Out, "the previous binary is at %s, removed on its own after a week\n", u.backup)
		fmt.Fprintf(opts.Out, "put it back with \"dispat self-update --rollback\"\n")
	}
	writeNotes(opts, u.rel, u.notes)
	// The macOS warning stays last. It is the one line that asks the reader to
	// go and do something, and burying it under the changelog would be the
	// same as not printing it.
	if note := selfupdate.MacNote(opts.GOOS, u.exe); u.exe != "" && note != "" {
		fmt.Fprint(opts.Out, note)
	}
}

// readNotes turns the selected release's body into something printable, and
// says at debug level how much of it was understood.
//
// It cannot fail. A body dispat makes nothing of leaves the link to carry the
// answer, which is why the warning below is a warning and not an error: the
// update itself is unaffected either way.
func readNotes(opts SelfUpdateOptions, rel selfupdate.Release) selfupdate.Notes {
	if log := appLogAt(opts.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug("self-update: release notes fetched",
			logger.Str("tag", rel.Tag),
			logger.Int("bytes", len(rel.Body)),
		)
	}
	notes := selfupdate.ParseNotes(rel.Body)
	if notes.IsEmpty() {
		logbridge.FromZerolog(opts.Log).Warn("the release carries no notes dispat can read; linking the changelog instead",
			logger.Str("tag", rel.Tag),
		)
		return notes
	}
	if log := appLogAt(opts.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug("self-update: release notes parsed",
			logger.Str("tag", rel.Tag),
			logger.Int("sections", len(notes.Sections)),
			logger.Int("items", notes.Items()),
			logger.Bool("truncated", notes.Truncated),
		)
	}
	return notes
}

// appendNotesFields adds what changed to a JSON event: the rendered notes, when
// there are any, and the changelog link either way. The same two things the
// report prints, as fields, so a machine reading the log learns what a person
// reading the terminal does.
func appendNotesFields(fields []logger.Field, opts SelfUpdateOptions, rel selfupdate.Release,
	notes selfupdate.Notes) []logger.Field {
	if body := notes.Render(rel.Version.String()); body != "" {
		fields = append(fields, logger.Str("notes", body))
	}
	if url := opts.Source.ChangelogURL(rel); url != "" {
		fields = append(fields, logger.Str("changelog", url))
	}
	return fields
}

// writeNotes prints what changed and where the rest of it is. It is the
// report's half of the pair; JSON runs use appendNotesFields instead, and both
// callers have already chosen between the two before reaching here.
//
// A release with nothing readable still gets its link, because "here is where
// to look" is a better answer than silence.
func writeNotes(opts SelfUpdateOptions, rel selfupdate.Release, notes selfupdate.Notes) {
	if body := notes.Render(rel.Version.String()); body != "" {
		fmt.Fprintf(opts.Out, "\n%s", body)
	}
	if url := opts.Source.ChangelogURL(rel); url != "" {
		fmt.Fprintf(opts.Out, "\nfull changelog: %s\n", url)
	}
}

// resolve picks the release to install: the one named, or the highest the
// source offers.
func resolve(ctx context.Context, opts SelfUpdateOptions) (selfupdate.Release, error) {
	if opts.Release != "" {
		return opts.Source.At(ctx, opts.Release)
	}
	rel, err := opts.Source.Latest(ctx)
	if errors.Is(err, selfupdate.ErrNoRelease) && !opts.Source.Prerelease {
		return selfupdate.Release{}, fmt.Errorf("%w (--prerelease considers the prereleases too)", err)
	}
	return rel, err
}

// report is what --check prints, for every selection it can be given.
//
// It answers "what would I get", so it shows the notes as well as the version:
// deciding whether to update is exactly the moment the changelog is worth
// reading, and this is the invocation that changes nothing while you decide.
func report(opts SelfUpdateOptions, rel selfupdate.Release, notes selfupdate.Notes, change bool) {
	latest := rel.Version.String()
	if opts.JSON {
		log := logbridge.FromZerolog(opts.Log)
		if log.IsEnabled(logger.LevelInfo) {
			fields := []logger.Field{
				logger.Str("version", opts.Build.Version),
				logger.Str("latest", latest),
				logger.Str("tag", rel.Tag),
				logger.Bool("pending", change),
			}
			log.Info("update check", appendNotesFields(fields, opts, rel, notes)...)
		}
		return
	}
	fmt.Fprintf(opts.Out, "current   dispat %s (%s)\n", opts.Build.Version,
		opts.Build.Platform(opts.GOOS, opts.GOARCH))
	fmt.Fprintf(opts.Out, "available dispat %s (%s)\n", latest, rel.Tag)
	if !change {
		// Nothing to install is nothing to read about: the notes here would
		// describe the release already running.
		fmt.Fprintln(opts.Out, "\nnothing to install")
		return
	}
	writeNotes(opts, rel, notes)
	switch opts.Build.Origin {
	case selfupdate.OriginGoInstall:
		fmt.Fprintf(opts.Out, "\nupdate it with: %s\n", selfupdate.GoInstallCommand)
	default:
		fmt.Fprintln(opts.Out, "\ninstall it with: dispat self-update")
		if note := selfupdate.MacNote(opts.GOOS, ""); note != "" {
			fmt.Fprint(opts.Out, note)
		}
	}
}

// reportBackupSlot is the part of --check that looks at the disk: something
// other than a file standing where the backup is kept stops the install it
// just offered, so the blocker and its remedy are named before the download
// the install would otherwise spend finding out.
func reportBackupSlot(opts SelfUpdateOptions) {
	exe, err := selfupdate.Executable()
	if err != nil {
		return
	}
	blocked := selfupdate.CheckBackupSlot(exe)
	if blocked == nil {
		return
	}
	if opts.JSON {
		logbridge.FromZerolog(opts.Log).Warn("the update cannot be installed until the backup's place is cleared",
			logger.Err(blocked),
		)
		return
	}
	fmt.Fprintf(opts.Out, "\nself-update cannot install it yet: %v\n", blocked)
}

// rollback restores the kept binary, or reports that there is one to restore.
func rollback(ctx context.Context, opts SelfUpdateOptions) (bool, error) {
	exe, err := selfupdate.Executable()
	if err != nil {
		logbridge.FromZerolog(opts.Log).Error("self-update failed",
			logger.Err(err),
		)
		return false, err
	}
	if opts.Check {
		version, err := selfupdate.BackupVersion(ctx, opts.Clock, exe)
		if errors.Is(err, selfupdate.ErrNoBackup) {
			if opts.JSON {
				logbridge.FromZerolog(opts.Log).Info("no backup to roll back to",
					logger.Bool("pending", false),
				)
			} else {
				fmt.Fprintln(opts.Out, "there is no backup to roll back to")
			}
			return false, nil
		}
		if err != nil {
			logbridge.FromZerolog(opts.Log).Error("the backup cannot be used",
				logger.Err(err),
			)
			return false, err
		}
		if opts.JSON {
			logbridge.FromZerolog(opts.Log).Info("a backup is available",
				logger.Str("backup", version),
				logger.Bool("pending", true),
			)
		} else {
			fmt.Fprintf(opts.Out, "the backup at %s is dispat %s\n", selfupdate.BackupPath(exe), version)
			fmt.Fprintln(opts.Out, "\nrestore it with: dispat self-update --rollback")
		}
		return true, nil
	}

	from, to, err := selfupdate.Rollback(ctx, opts.Clock, exe)
	if err != nil {
		if errors.Is(err, selfupdate.ErrNoBackup) {
			err = fmt.Errorf("%w; a backup is kept for a week after an update, "+
				"and any version can be installed with --release <version>", err)
		}
		logbridge.FromZerolog(opts.Log).Error("rollback failed",
			logger.Err(err),
		)
		return false, err
	}
	if opts.JSON {
		logbridge.FromZerolog(opts.Log).Info("rolled back",
			logger.Str("from", from),
			logger.Str("version", to),
			logger.Str("path", exe),
		)
		return false, nil
	}
	fmt.Fprintf(opts.Out, "rolled back to dispat %s at %s\n", to, exe)
	fmt.Fprintf(opts.Out, "dispat %s is now the backup, so another --rollback returns to it\n", from)
	return false, nil
}

// humanBytes renders a download size the way a person reads one.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n/div >= unit && exp < 3 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGT"[exp])
}
