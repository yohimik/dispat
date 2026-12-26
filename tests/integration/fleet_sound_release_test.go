package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	soundAPI            = "api"
	soundSDK            = "sdk"
	soundWeb            = "web"
	soundAPIPackage     = "api-pkg"
	soundSDKPackage     = "sdk-pkg"
	soundWebPackage     = "web-pkg"
	soundSDKPath        = ".links/sdk"
	soundWebPath        = ".links/sdk/.links/web"
	soundTagSuffix      = "-pkg@0.1.0"
	soundMarker         = "ran"
	soundExitFailure    = 1
	soundLockCode       = "E336"
	soundCycleCode      = "E200"
	soundSingleCode     = "W331"
	soundInitialVersion = "0.1.0"
	soundStatus         = "status"
	soundHead           = "HEAD"
	soundLinkPrefix     = ".links/"
	soundRoot           = "."
	soundCommitSubject  = "chore: configure fleet publication"
	soundBranchRef      = "refs/heads/" + harness.DefaultBranch
	soundBuild          = "echo build >> "
	soundPublish        = "echo publish >> "
	soundLockLimit      = 20 * time.Second
	soundLockPoll       = 20 * time.Millisecond
	soundFaultIndex     = 1
	soundHold           = true
	soundPush           = true
	soundAll            = "*"
	soundMarkerMode     = 0o600
)

func newSoundFleet(t *testing.T, names ...string) (*choreographyFleet, string) {
	t.Helper()
	fleet := newChoreographyFleet(t, names...)
	marker := filepath.Join(t.TempDir(), soundMarker)
	for _, name := range names {
		fleet.writeConfig(name, func(cfg *models.File) {
			cfg.Commit.Push = soundPush
			cfg.Scripts = releaseFlow(soundBuild+shellQuote(marker), soundPublish+shellQuote(marker))
			switch name {
			case soundSDK:
				cfg.Dependencies = models.Dependencies{{Consumer: soundSDKPackage, Provider: soundAPIPackage}}
			case soundWeb:
				cfg.Dependencies = models.Dependencies{{Consumer: soundWebPackage, Provider: soundSDKPackage}}
			}
		})
		fleet.peer(name).Commit(soundCommitSubject)
		fleet.push(name)
	}
	return fleet, marker
}

func checkSoundRemotes(t *testing.T, fleet *choreographyFleet, suffix string) {
	t.Helper()
	for _, name := range fleet.names {
		remote := fleet.peer(name).remote
		require.False(t, remoteHoldsLock(t, remote))
		tags := bareGit(t, remote, "tag", "--list")
		if suffix == "" {
			require.Empty(t, tags)
			continue
		}
		require.Equal(t, name+suffix, strings.TrimSuffix(tags, "\n"))
	}
}

func TestFleetSoundOneMemberFleetReleasesUnderItsLock(t *testing.T) {
	fleet, _ := newSoundFleet(t, soundAPI)
	for range 2 {
		result := releaseLocked(fleet.peer(soundAPI).Repo)
		require.Zero(t, result.Code, diagnosticText(result))
		require.Equal(t, []string{soundAPI}, composedRepositories(result))
		requireNoDiagnostic(t, result, soundSingleCode)
		checkSoundRemotes(t, fleet, soundTagSuffix)
	}
}

func TestFleetSoundLinkedLockRefusedOnOneRemoteLeavesNoLock(t *testing.T) {
	fleet, marker := newSoundFleet(t, soundAPI, soundSDK)
	fleet.link(soundAPI, soundSDK)
	remote := fleet.peer(soundSDK).remote
	rejectPushes(t, remote)
	entry := fleet.peer(soundAPI).Repo
	result := releaseLocked(entry)
	require.Equal(t, soundExitFailure, result.Code, diagnosticText(result))
	requireDiagnostic(t, result, soundLockCode)
	checkSoundRemotes(t, fleet, "")
	require.NoFileExists(t, marker)
	require.Empty(t, entry.TagList())
	require.Empty(t, tagsIn(entry, soundSDKPath))
	require.NoError(t, os.Remove(filepath.Join(remote, "hooks", "pre-receive")))
	result = releaseLocked(entry)
	require.Zero(t, result.Code, diagnosticText(result))
	checkSoundRemotes(t, fleet, soundTagSuffix)
	require.Equal(t, 2, strings.Count(readAbs(t, marker), "publish"))
}

func TestFleetSoundLinkedEntriesContendForTheLock(t *testing.T) {
	fleet, marker := newSoundFleet(t, soundAPI, soundSDK, soundWeb)
	fleet.link(soundAPI, soundSDK)
	fleet.link(soundSDK, soundWeb)
	fleet.follow(soundAPI, soundSDK)
	first, second := fleet.peer(soundAPI).Repo, fleet.peer(soundWeb).Repo
	fleet.materialize(first, soundSDKPath, soundWeb)
	fleet.materialize(second, soundSDKPath, soundAPI)
	last := "*-C " + filepath.Join(canonicalRoot(t, first), soundWebPath) + " *push*refs/tags/" + lockTag + "*"
	hold := harness.NewGitFault(t, harness.GitFault{ArmAfter: last, Pattern: soundAll, Nth: soundFaultIndex, Hold: soundHold})
	proc := first.StartReleaseEnv(append(hold.Env(), harness.LockEnabled...))
	defer hold.Resume()
	require.Eventually(t, func() bool { return hold.IsHeld() && remoteHoldsLock(t, fleet.peer(soundWeb).remote) }, soundLockLimit, soundLockPoll)
	locks := map[string]string{}
	for _, name := range fleet.names {
		locks[name] = lockObject(t, fleet.peer(name).remote)
	}
	refused := releaseLocked(second)
	require.Equal(t, soundExitFailure, refused.Code, diagnosticText(refused))
	requireDiagnostic(t, refused, soundLockCode)
	for name, object := range locks {
		remote := fleet.peer(name).remote
		require.Equal(t, object, lockObject(t, remote))
		require.Empty(t, bareGit(t, remote, "tag", "--list", "*@*"))
	}
	require.NoFileExists(t, marker)
	hold.Resume()
	result := proc.Wait()
	require.Zero(t, result.Code, diagnosticText(result))
	checkSoundRemotes(t, fleet, soundTagSuffix)
	published := readAbs(t, marker)
	second.Git("pull", "--ff-only", "origin", harness.DefaultBranch)
	fleet.refresh(soundWeb, soundSDK)
	fleet.materialize(second, soundSDKPath, soundAPI)
	// The losing checkout predates the winning release. Bring each
	// repository to the published head and fetch its release tags.
	for _, path := range []string{soundRoot, soundSDKPath, soundSDKPath + "/" + soundLinkPrefix + soundAPI} {
		second.Git("-C", path, "fetch", "--tags", "origin", harness.DefaultBranch)
		second.Git("-C", path, "merge", "--ff-only", "FETCH_HEAD")
	}
	result = releaseLocked(second)
	require.Zero(t, result.Code, diagnosticText(result))
	checkSoundRemotes(t, fleet, soundTagSuffix)
	require.Equal(t, published, readAbs(t, marker))
}

func TestFleetSoundLinkedCycleIsRefusedNamingItsEdges(t *testing.T) {
	fleet, marker := newSoundFleet(t, soundAPI, soundSDK)
	fleet.writeConfig(soundAPI, func(cfg *models.File) {
		cfg.Dependencies = models.Dependencies{{Consumer: soundAPIPackage, Provider: soundSDKPackage}}
		cfg.Commit.Push = soundPush
		cfg.Scripts = releaseFlow(soundBuild+shellQuote(marker), soundPublish+shellQuote(marker))
	})
	entry := fleet.peer(soundAPI)
	entry.Commit("chore: close the dependency cycle")
	fleet.push(soundAPI)
	fleet.link(soundAPI, soundSDK)
	before := soundState(entry.Repo, []string{soundRoot, soundSDKPath})
	for _, args := range [][]string{{soundStatus}, {"release"}} {
		result := entry.Command(args...)
		require.Equal(t, soundExitFailure, result.Code, diagnosticText(result))
		requireDiagnostic(t, result, soundCycleCode)
		require.Contains(t, diagnosticText(result), soundAPIPackage)
		require.Contains(t, diagnosticText(result), soundSDKPackage)
		require.Equal(t, before, soundState(entry.Repo, []string{soundRoot, soundSDKPath}))
		require.NoFileExists(t, marker)
		checkSoundRemotes(t, fleet, "")
	}
}

func soundState(entry *harness.Repo, paths []string) []string {
	var state []string
	for _, path := range paths {
		state = append(state, entry.Git("-C", path, "rev-parse", soundHead), entry.Git("-C", path, soundStatus, "--porcelain"), entry.Git("-C", path, "tag", "--list"))
	}
	return state
}

func TestFleetSoundPreviewVersionIsRefusedInAComposedWorkspace(t *testing.T) {
	check := func(t *testing.T, entry *harness.Repo, pkg string, paths []string) {
		entry.ReleaseOK()
		before := soundState(entry, paths)
		result := entry.Command("preview", "-p", pkg, "--version", soundInitialVersion)
		require.Equal(t, soundExitFailure, result.Code, diagnosticText(result))
		require.Contains(t, diagnosticText(result), "--version")
		require.Contains(t, diagnosticText(result), "composed workspace")
		require.Equal(t, before, soundState(entry, paths))
	}
	t.Run("linked", func(t *testing.T) {
		check(t, crossRepositoryFleet(t).peer(soundAPI).Repo, soundAPIPackage, []string{soundRoot, soundSDKPath})
	})
	t.Run("control", func(t *testing.T) {
		entry, _, _, _ := lockedFleet(t, "echo building")
		check(t, entry, "a", []string{soundRoot, "sources/a", "sources/z"})
	})
}

func TestFleetSoundSinceARevisionAbsentFromTheEntryIsRefused(t *testing.T) {
	fleet := newChoreographyFleet(t, soundAPI, soundSDK)
	marker := filepath.Join(t.TempDir(), soundMarker)
	for _, name := range fleet.names {
		fleet.writeConfig(name, func(cfg *models.File) {
			cfg.Scripts["tests"] = models.Script{"echo $DISPAT_PACKAGE >> " + shellQuote(marker)}
		})
		fleet.peer(name).Commit("chore: add a test marker")
		fleet.push(name)
	}
	fleet.link(soundAPI, soundSDK)
	entry := fleet.peer(soundAPI)
	revision := entry.Git("-C", soundSDKPath, "rev-parse", soundHead)
	entry.ReleaseOK()
	paths := []string{soundRoot, soundSDKPath}
	before := soundState(entry.Repo, paths)
	for _, ref := range []string{revision, soundSDK + soundTagSuffix} {
		result := entry.RunScript("tests", "--since", ref)
		require.NotZero(t, result.Code, diagnosticText(result))
		require.NoFileExists(t, marker)
		require.Equal(t, before, soundState(entry.Repo, paths))
	}
}

func TestFleetSoundDivergedPeerIsRefusedBeforePublishing(t *testing.T) {
	fleet, marker := newSoundFleet(t, soundAPI, soundSDK)
	fleet.link(soundAPI, soundSDK)
	entry := fleet.peer(soundAPI)
	fleet.workOnly(soundSDK, "fix(sdk-pkg): remote change")
	entry.Git("-C", soundSDKPath, "checkout", "-q", "-B", harness.DefaultBranch)
	entry.WriteFile(filepath.Join(soundSDKPath, "local.txt"), "local")
	entry.Git("-C", soundSDKPath, "add", "local.txt")
	commitLinked(entry, soundSDKPath, "fix(sdk-pkg): local change")
	tips := map[string]string{}
	for _, name := range fleet.names {
		tips[name] = bareGit(t, fleet.peer(name).remote, "rev-parse", soundBranchRef)
	}
	result := releaseLocked(entry.Repo)
	require.Equal(t, soundExitFailure, result.Code, diagnosticText(result))
	require.Contains(t, diagnosticText(result), soundSDK)
	require.NoFileExists(t, marker)
	checkSoundRemotes(t, fleet, "")
	require.Empty(t, entry.TagList())
	require.Empty(t, tagsIn(entry.Repo, soundSDKPath))
	for name, tip := range tips {
		require.Equal(t, tip, bareGit(t, fleet.peer(name).remote, "rev-parse", soundBranchRef))
	}
}

func TestFleetSoundChainAndStarPublishTheSameVersions(t *testing.T) {
	for _, hub := range []string{soundSDK, soundAPI} {
		t.Run(hub, func(t *testing.T) {
			fleet, marker := newSoundFleet(t, soundAPI, soundSDK, soundWeb)
			entry := fleet.peer(soundAPI)
			fleet.link(soundAPI, soundSDK)
			fleet.link(hub, soundWeb)
			if hub == soundSDK {
				fleet.follow(soundAPI, soundSDK)
				fleet.materialize(entry.Repo, soundSDKPath, soundWeb)
			}
			entry.ReleaseOK()
			checkSoundRemotes(t, fleet, soundTagSuffix)
			first := readAbs(t, marker)
			entry.ReleaseOK()
			checkSoundRemotes(t, fleet, soundTagSuffix)
			require.Equal(t, first, readAbs(t, marker))
		})
	}
}

func TestFleetSoundCredentialsNeverReachATraceLog(t *testing.T) {
	check := func(t *testing.T, entry *harness.Repo, path string) {
		entry.Git("-C", path, "remote", "set-url", "--push", "origin", "https://ci-bot:s3cr3t@127.0.0.1:1/acme/sdk.git")
		for _, action := range []string{soundStatus, "release"} {
			result := entry.CommandEnv(harness.LockEnabled, action, "--log-level", "trace")
			lines := result.Stdout + result.Stderr
			require.NotContains(t, lines, "s3cr3t")
			require.NotContains(t, lines, "ci-bot:")
			if action == "release" {
				require.NotZero(t, result.Code)
				require.Contains(t, lines, "REDACTED")
			}
			require.Empty(t, tagsIn(entry, path))
			require.Empty(t, entry.TagList())
		}
	}
	t.Run("linked", func(t *testing.T) { check(t, pushingFleet(t).peer(soundAPI).Repo, soundSDKPath) })
	t.Run("control", func(t *testing.T) { entry, _, _, _ := lockedFleet(t, "echo building"); check(t, entry, "sources/a") })
}

func TestFleetSoundComputeUnreachablePeerKeepsStagedWork(t *testing.T) {
	const missing = "web.git"
	const message = "chore: point web at its future remote"
	const modules = ".gitmodules"
	const directWeb = soundLinkPrefix + soundWeb
	const sdkSection = `[submodule "sdk"]`
	const webSection = `[submodule "web"]`
	const once = 1
	fleet := unlinkedFleet(t, soundAPI, soundSDK, soundWeb)
	api, web := fleet.peer(soundAPI), fleet.peer(soundWeb)
	remote := filepath.Join(t.TempDir(), missing)
	fleet.writeConfig(soundAPI, func(cfg *models.File) {
		for i, link := range cfg.Repositories {
			if link.Name == soundWeb {
				cfg.Repositories[i].URL = remote
			}
		}
	})
	api.Commit(message)
	head := api.Git("rev-parse", soundHead)
	compute := func() harness.RunResult {
		return api.CommandEnv(fileProtocolEnv(), "compute", "--topology", "star", "--write")
	}
	staged := func() []string { return strings.Fields(api.Git("diff", "--cached", "--name-only")) }
	failed := compute()
	require.Equal(t, soundExitFailure, failed.Code, diagnosticText(failed))
	require.Contains(t, failed.Stdout+failed.Stderr, soundWeb)
	require.Contains(t, staged(), modules)
	require.Contains(t, staged(), soundSDKPath)
	require.NotContains(t, staged(), directWeb)
	require.Equal(t, head, api.Git("rev-parse", soundHead))
	web.Git("init", "--bare", "--initial-branch", harness.DefaultBranch, remote)
	web.Git("push", remote, harness.DefaultBranch)
	retry := compute()
	require.Zero(t, retry.Code, diagnosticText(retry))
	require.Contains(t, staged(), soundSDKPath)
	require.Contains(t, staged(), directWeb)
	require.Equal(t, head, api.Git("rev-parse", soundHead))
	links := readAbs(t, api.Path(modules))
	require.Equal(t, once, strings.Count(links, sdkSection))
	require.Equal(t, once, strings.Count(links, webSection))
}
