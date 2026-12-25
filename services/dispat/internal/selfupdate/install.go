package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/httpx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	// maxAsset bounds the download. The binary is about 15 MiB; this is the
	// point past which the answer is not a dispat release.
	maxAsset = 256 << 20
	// downloadTimeout is the default client's timeout. It covers the whole
	// transfer, so it is generous: a slow link is not a failure.
	downloadTimeout = 10 * time.Minute
	// smokeTimeout bounds the "does the new binary run" check.
	smokeTimeout = 30 * time.Second
	// maxRefusalBody bounds how much of a refused download's body is drained
	// before the connection goes back to the pool. An error page is small;
	// nothing past this is worth reading to keep a connection.
	maxRefusalBody = 4 << 10
)

// Validatorx inspects a downloaded file before an installer commits to it.
//
// It is a strategy rather than a step because the two callers can trust
// different things: replacing dispat with dispat can insist the new binary
// runs and reports the version the release promised, and installing an
// unknown tool can insist on nothing at all, since a foreign binary need not
// answer --version and one downloaded for another platform cannot run here.
type Validatorx interface {
	Validate(ctx context.Context, path string) error
}

// VersionValidator runs the downloaded binary and requires its output to name
// the version that was asked for. A file that downloaded intact can still be
// the wrong thing entirely, and finding that out after the swap means finding
// it out with no working binary left.
type VersionValidator struct {
	Want string
	// scheduler bounds the run. Only NewVersionValidator sets it.
	scheduler clock.Schedulerx
}

// errValidatorWithoutClock is a VersionValidator built outside NewVersionValidator.
var errValidatorWithoutClock = errors.New("selfupdate: the version validator has no clock: give NewVersionValidator one")

// errInstallerWithoutClock is an Installer built as a literal outside NewInstaller.
var errInstallerWithoutClock = errors.New("selfupdate: the installer has no clock: give NewInstaller one")

// NewVersionValidator returns settings as a VersionValidator that bounds the
// run on scheduler. A nil scheduler panics with errValidatorWithoutClock.
func NewVersionValidator(scheduler clock.Schedulerx, settings VersionValidator) VersionValidator {
	if scheduler == nil {
		panic(errValidatorWithoutClock)
	}
	settings.scheduler = scheduler
	return settings
}

// Validate runs path and reports what it found, if anything is wrong with it.
func (v VersionValidator) Validate(ctx context.Context, path string) error {
	if v.scheduler == nil {
		return errValidatorWithoutClock
	}
	return smokeTest(ctx, v.scheduler, path, v.Want)
}

// Installer puts a downloaded release asset in a binary's place.
type Installer struct {
	InstallerSettings

	log *logger.Logger
	// scheduler measures the download's timeout and dates the backup. Only
	// NewInstaller sets it, so an installer assembled without a clock refuses
	// to fetch anything.
	scheduler clock.Schedulerx
}

// InstallerSettings is what NewInstaller builds an Installer from. It holds
// no state of the installer's own, so it is safe to pass and copy by value.
type InstallerSettings struct {
	// Exe is the binary to replace. Empty means the running one. A path
	// nothing occupies yet is a first install rather than a replacement.
	Exe    string
	Client *http.Client // default: a 10m-timeout client
	// Validator is what the downloaded file has to satisfy before anything is
	// moved. Nil accepts whatever arrived, which is all an installer can do
	// for a binary it knows nothing about.
	Validator Validatorx
	// Command is the command word this installer's failures name. Empty is
	// "selfupdate"; see commandOr.
	Command string
	// Token, when set, sends the download to Asset.APIURL with the same
	// bearer credential Source uses for the listing, which is what a private
	// repository's asset needs. See download.
	Token string
	// Log is converted to kit's logger once, by NewInstaller: set it in the
	// settings, since a later assignment is not seen.
	Log zerolog.Logger
}

// NewInstaller returns an installer built from settings that reads the time
// on scheduler and logs through settings.Log, converted to kit's logger. A
// nil scheduler panics with errInstallerWithoutClock: there is no error to
// return.
func NewInstaller(scheduler clock.Schedulerx, settings InstallerSettings) *Installer {
	if scheduler == nil {
		panic(errInstallerWithoutClock)
	}
	return &Installer{InstallerSettings: settings, log: logbridge.FromZerolog(settings.Log), scheduler: scheduler}
}

// what names this installer in the errors it returns.
func (i *Installer) what() string { return commandOr(i.Command) }

// logger answers Log as a kit logger, converted on first use. An installer
// is built as a literal, so there is no constructor to convert it in.
func (i *Installer) logger() *logger.Logger {
	return i.log
}

func (i *Installer) exe() (string, error) {
	if i.Exe != "" {
		return i.Exe, nil
	}
	return Executable()
}

func (i *Installer) client() *http.Client {
	if i.Client != nil {
		return i.Client
	}
	return &http.Client{Timeout: downloadTimeout}
}

// Fetch downloads the asset into dir and answers the file it wrote.
//
// The file is staged in dir rather than in the system temp folder for two
// reasons: a rename out of it must not cross a filesystem, and a directory
// that cannot be written to should cost a refusal rather than fifteen
// megabytes. On every failure the staged file is removed; on success it
// belongs to the caller, to move, to read or to delete.
//
// target is the file the download is destined for. Only its extension is read,
// and it matters on Windows: the staged file keeps it, because Windows will
// not execute a file that carries none, and both the version check and the
// pipe run what was staged.
func (i *Installer) Fetch(ctx context.Context, a Asset, dir, target string) (path string, err error) {
	if i.scheduler == nil {
		return "", errInstallerWithoutClock
	}
	tmp, err := os.CreateTemp(dir, tempPattern(target, "download"))
	if err != nil {
		return "", fmt.Errorf("%s: %s: %w (%v)", i.what(), dir, ErrNotWritable, err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			i.removeFailedDownload(tmpName)
		}
	}()

	if err = i.download(ctx, a, tmp); err != nil {
		tmp.Close()
		return "", err
	}
	if err = tmp.Close(); err != nil {
		return "", fmt.Errorf("%s: %s: %w", i.what(), tmpName, err)
	}
	if log := i.logger(); log.IsEnabled(logger.LevelDebug) {
		log.Debug(i.what()+": asset downloaded and verified", logger.Str("asset", a.Name), logger.Str("staged", tmpName))
	}
	return tmpName, nil
}

// Install downloads the asset, satisfies itself that what arrived is the
// binary it asked for, and puts it in place. It answers where the outgoing
// binary was kept, which is empty when the path held nothing to keep.
//
// Nothing is moved until every download and validation check has passed. A
// replacement failure then restores the working binary; the typed
// ErrPreviousBackupCleanup is the exception that reports an installed binary
// whose older rollback copy could not be discarded. A backup's place that
// something other than a file occupies is refused before the download, so the
// refusal names its remedy and costs no transfer.
func (i *Installer) Install(ctx context.Context, a Asset) (backup string, err error) {
	exe, err := i.exe()
	if err != nil {
		return "", fmt.Errorf("%s: locating the running binary: %w", i.what(), err)
	}
	if err := CheckBackupSlot(exe); err != nil {
		return "", fmt.Errorf("%s: %w", i.what(), err)
	}
	dir := filepath.Dir(exe)

	tmpName, err := i.Fetch(ctx, a, dir, exe)
	if err != nil {
		if errors.Is(err, ErrNotWritable) {
			return "", fmt.Errorf("%w; re-run with the rights to replace %s", err, exe)
		}
		return "", err
	}
	defer func() {
		// Remove a failed download; if permissions changed after Fetch, the
		// warning names the retained file so the operator can remove it.
		if err != nil {
			i.removeFailedDownload(tmpName)
		}
	}()

	// The replacement inherits the mode of the binary it replaces, so an
	// install that was deliberately group-only stays that way rather than
	// being widened to whatever the umask allows. Owner-execute is the one
	// bit forced on, because the next step runs the file; the binary being
	// replaced is running, so in practice its mode already carries it. A path
	// nothing occupies yet has no mode to inherit and takes 0755.
	mode := os.FileMode(0o755)
	if info, statErr := os.Stat(exe); statErr == nil {
		mode = info.Mode().Perm() | 0o100
	}
	if err = os.Chmod(tmpName, mode); err != nil {
		return "", fmt.Errorf("%s: %s: %w", i.what(), tmpName, err)
	}
	if i.Validator != nil {
		if err = i.Validator.Validate(ctx, tmpName); err != nil {
			return "", err
		}
	}
	return Replace(i.scheduler, exe, tmpName)
}

func (i *Installer) removeFailedDownload(path string) {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		i.logger().Warn(i.what()+": could not remove staged download after failure",
			logger.Err(err), logger.Str("staged", path))
	}
}

// download streams the asset into f, checking as it goes that what arrives is
// the size the release advertised and hashes to the digest it published.
//
// Without a token the request goes to the public download URL and carries no
// Authorization header: that URL redirects to object storage, and a public
// asset needs no credentials. With a token it goes to the asset's API
// endpoint asking for application/octet-stream, which is the address that
// answers when the repository is not public. The redirect from there to
// object storage is safe because Go strips the Authorization header when a
// redirect changes hosts.
//
// A listing that named no API endpoint leaves the public URL as the only
// address there is, so a token alone does not move the download: an older
// GitHub Enterprise release sends no per-asset "url" field, and its public
// URL is what serves the bytes.
//
// An endpoint that refuses is tried once more on the public URL with no
// credential. A token that reads the listing and not the assets is a real
// shape (a fine-grained token, a proxy in front of the API), and before the
// endpoint existed that install simply worked; refusing it now would be a
// regression dressed as security. Nothing is trusted any harder for it: the
// size and the digest gate the bytes either way, and if both addresses fail
// the refusal names the status the endpoint gave, because that is the one a
// reader has to act on.
func (i *Installer) download(ctx context.Context, a Asset, f *os.File) error {
	authed := i.Token != "" && a.APIURL != ""
	if !authed {
		return i.fetch(ctx, a, f, a.URL, false)
	}
	err := i.fetch(ctx, a, f, a.APIURL, true)
	if err == nil || !errors.Is(err, errBadStatus) {
		return err
	}
	i.logger().Warn(i.what()+": the release API would not serve this asset; trying the public download URL",
		logger.Str("asset", a.Name), logger.Err(err))
	// The staged file may hold whatever the endpoint answered with, so the
	// second attempt starts from an empty one rather than appending to it.
	if rewindErr := truncate(f); rewindErr != nil {
		return fmt.Errorf("%s: %s: %w", i.what(), a.Name, rewindErr)
	}
	if second := i.fetch(ctx, a, f, a.URL, false); second != nil {
		// Both causes stay in the chain: the fallback may have failed because
		// the run was cancelled, and a caller asking that question must not
		// be answered with the API refusal alone.
		return errors.Join(fmt.Errorf("%w; the public download URL then failed too", err), second)
	}
	return nil
}

// errBadStatus marks the one download failure worth trying another address
// for: the server answered, and said no. A transport failure or a body that
// did not match what the release published is not something a second URL
// makes true.
var errBadStatus = errors.New("unexpected status")

// truncate empties the staged file so a retry writes from the beginning.
func truncate(f *os.File) error {
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err := f.Seek(0, 0)
	return err
}

// fetch performs one download attempt into f and runs every check on what
// arrived.
func (i *Installer) fetch(ctx context.Context, a Asset, f *os.File, url string, authed bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", i.what(), err)
	}
	if authed {
		req.Header.Set("Accept", "application/octet-stream")
		req.Header.Set("Authorization", "Bearer "+i.Token)
	}
	// The token itself is never logged; only the address it was sent to and
	// the fact that it was sent.
	if log := i.logger(); log.IsEnabled(logger.LevelDebug) {
		log.Debug(i.what()+": downloading the release asset", logger.Str("asset", a.Name), logger.Bool("authenticated", authed))
	}
	resp, err := httpx.Do(i.scheduler, i.client(), req)
	if err != nil {
		return fmt.Errorf("%s: downloading %s: %w", i.what(), a.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Drained before it is closed: this is the refusal the authenticated
		// attempt retries past, and an undrained body costs that retry a
		// fresh connection.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxRefusalBody))
		return fmt.Errorf("%s: downloading %s: %w %s", i.what(), a.Name, errBadStatus, resp.Status)
	}

	sum := sha256.New()
	n, err := io.Copy(f, io.LimitReader(io.TeeReader(resp.Body, sum), maxAsset+1))
	if err != nil {
		return fmt.Errorf("%s: downloading %s: %w", i.what(), a.Name, err)
	}
	if n > maxAsset {
		return fmt.Errorf("%s: %s is larger than %d bytes", i.what(), a.Name, int64(maxAsset))
	}
	if a.Size > 0 && n != a.Size {
		return fmt.Errorf("%s: %s is %d bytes, the release says %d: the download is incomplete",
			i.what(), a.Name, n, a.Size)
	}
	want, ok := strings.CutPrefix(a.Digest, "sha256:")
	if !ok {
		// Older GitHub Enterprise versions publish no digest. The size check
		// above is then the whole of what stands between a truncated transfer
		// and an install, which is worth saying out loud.
		i.logger().Warn(i.what()+": the release publishes no checksum for this asset; only its size is verified",
			logger.Str("asset", a.Name))
		return nil
	}
	if got := hex.EncodeToString(sum.Sum(nil)); !strings.EqualFold(got, want) {
		return fmt.Errorf("%s: %s hashes to %s, the release says %s: refusing to install it",
			i.what(), a.Name, got, want)
	}
	if log := i.logger(); log.IsEnabled(logger.LevelDebug) {
		log.Debug(i.what()+": checksum matches the release digest", logger.Str("asset", a.Name))
	}
	return nil
}

// smokeTest runs the binary before trusting it with the running one's place.
// A file that downloaded intact can still be the wrong thing entirely, and
// finding that out after the swap means finding it out with no dispat left.
func smokeTest(ctx context.Context, scheduler clock.Schedulerx, path, want string) error {
	ctx, cancel := scheduler.WithTimeout(ctx, smokeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	// The binary being tested is about to check for updates otherwise, which
	// is a network call nobody asked for in the middle of an install.
	cmd.Env = append(os.Environ(), "DISPAT_UPDATE_CHECK=0")
	// A binary that forks and leaves a child holding the output pipes would
	// otherwise hold the install open past the smoke-test deadline.
	script.SetProcessGroup(cmd)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("selfupdate: the downloaded binary does not run: %w", err)
	}
	matched := want == ""
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "dispat" && fields[1] == want {
			matched = true
			break
		}
	}
	if !matched {
		return fmt.Errorf("selfupdate: the downloaded binary reports a different version than %s", want)
	}
	return nil
}
