package integration

// Area 9: the script frames. Every stage dispat runs sits inside a frame of
// hooks, and the frames nest: nine per-package hooks around the version,
// build and publish stages, the announce frame after a publish, the two
// outcome scripts a failure or a skip fires, the once-per-space login gate,
// and the run-level bracket around the whole thing.
//
// The claim these tests exist for is *authority*, not mere ordering. A hook
// before the point of no return may fail its package; one after it may only
// warn, because the release is already out and reporting it as failed would
// revert a folder, skip consumers and un-publish nothing. The same split
// decides where revertOnFail applies and where a login failure lands. None of
// it is observable without running real processes in a real order, which is
// why it lives here rather than in a unit suite.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// TestHooksLoginOncePerSpaceAcrossSpaces: two spaces referencing the exact
// same login script text still log in once *each* — configuration.md is
// explicit that credentials belong to the space, not the script. The cli
// package's own end-to-end test covers only the single-space case (two
// packages, one login); this is the shape that would catch a login gate
// accidentally keyed by script text instead of by space.
func TestHooksLoginOncePerSpaceAcrossSpaces(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(2)
	cfg.Scripts = map[string]models.Script{
		"build":   {"echo building"},
		"publish": {"echo publishing"},
		"login":   {r.TsmarkScript("login.log", "$DISPAT_SPACE", 0)},
	}
	withLogin := &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"}, Login: []string{"login"}}
	cfg.Spaces = map[string]models.SpaceConfig{
		"spaceA": {Path: models.PathList{"packages/a"}, Flow: withLogin},
		"spaceB": {Path: models.PathList{"packages/b"}, Flow: withLogin},
	}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages/a", "a1")
	r.SeedPackage("packages/a", "a2")
	r.SeedPackage("packages/b", "b1")
	r.Commit("feat(a1,a2,b1): bootstrap three packages across two spaces")

	r.ReleaseOK()

	tl := r.Timeline("login.log")
	require.Len(t, tl, 2, "one login per space — not per publish, not one for the whole run: %v", tl)
	names := map[string]bool{}
	for _, iv := range tl {
		names[iv.Label] = true
	}
	// A map key keeps the case its file wrote, so $DISPAT_SPACE reports the
	// space exactly as the config spelled it.
	assert.True(t, names["spaceA"] && names["spaceB"], "each space logs in under its own name: %v", tl)
}

// assertRanIn checks that a script recording its working directory with `pwd`
// ran in want. Both sides go through EvalSymlinks first: a shell's `pwd`
// reports the resolved path, and macOS puts the test's temporary directory
// behind the /var -> /private/var symlink, so the two spellings of one folder
// would otherwise differ.
func assertRanIn(t *testing.T, want, cwdFile string) {
	t.Helper()
	got, err := os.ReadFile(cwdFile)
	require.NoError(t, err, "the script left no record of its working directory")
	resolved, err := filepath.EvalSymlinks(want)
	require.NoError(t, err)
	assert.Equal(t, resolved, strings.TrimSpace(string(got)))
}

// TestHooksLoginRunsInTheSpaceFolder: the login is the one script that
// belongs to the space rather than to a package, so the folder it runs in has
// to be the space's own — not the folder of whichever member's publish
// happened to reach the gate first. A login script reading a local file (a
// netrc, a credentials JSON, a certificate) sees the same folder on every
// run only if that is true.
//
// The script writes its working directory into a file *in* that directory,
// so where the file lands is the assertion.
func TestHooksLoginRunsInTheSpaceFolder(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(2)
	cfg.Scripts = map[string]models.Script{
		"build":   {"echo building"},
		"publish": {"echo publishing"},
		"login":   {"pwd > login-cwd.txt"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages/libs"}, Flow: &models.SpaceFlowConfig{
			Build: []string{"build"}, Publish: []string{"publish"}, Login: []string{"login"}}},
	}
	r.WriteConfigModel(cfg)
	// Two members, so the gate is genuinely raced: with the folder taken from
	// a member, either one could have supplied it.
	r.SeedPackage("packages/libs", "a")
	r.SeedPackage("packages/libs", "b")
	r.Commit("feat(a,b): two members racing one login")

	r.ReleaseOK()

	assertRanIn(t, r.Path("packages", "libs"), r.Path("packages", "libs", "login-cwd.txt"))
	// Neither member's folder may hold one: that is the failure mode where the
	// winner of the race decided the directory.
	assert.NoFileExists(t, r.Path("packages", "libs", "a", "login-cwd.txt"))
	assert.NoFileExists(t, r.Path("packages", "libs", "b", "login-cwd.txt"))
}

// TestHooksLoginOfAStandalonePackageRunsInItsOwnFolder: a standalone package
// is its own space, so the space folder the login runs in is the package's
// own folder. The parent it happens to sit in belongs to nobody — it may hold
// unrelated packages, or nothing at all — and a login running there would
// read the wrong credentials file or none.
//
// The login reaches the package through the root `flow`, which is the only
// route it has: flow.login cannot be written on a package entry.
func TestHooksLoginOfAStandalonePackageRunsInItsOwnFolder(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(1)
	cfg.Scripts = map[string]models.Script{
		"build":   {"echo building"},
		"publish": {"echo publishing"},
		"login":   {"pwd > login-cwd.txt"},
	}
	cfg.Flow = &models.SpaceFlowConfig{
		Build: []string{"build"}, Publish: []string{"publish"}, Login: []string{"login"}}
	cfg.Packages = map[string]models.PackageConfig{"cli": {Path: "tools/cli"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("tools", "cli")
	r.Commit("feat(cli): a standalone package with a login")

	r.ReleaseOK()
	require.True(t, r.IsTagged("cli@0.1.0"), "tags: %v", r.TagList())

	assertRanIn(t, r.Path("tools", "cli"), r.Path("tools", "cli", "login-cwd.txt"))
	assert.NoFileExists(t, r.Path("tools", "login-cwd.txt"),
		"the package's parent is not a space folder and the login has no business in it")
}

// TestHooksLoginFailureIsolatedToItsSpace: a failing login fails every
// publish in *its* space — none of them could have succeeded without it —
// but must not touch an unrelated space's publishes.
func TestHooksLoginFailureIsolatedToItsSpace(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(2)
	cfg.Scripts = map[string]models.Script{
		"build":      {"echo building"},
		"publish":    {"echo publishing"},
		"bad-login":  {"exit 1"},
		"good-login": {"echo ok"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"broken": {Path: models.PathList{"packages/broken"}, Flow: &models.SpaceFlowConfig{
			Build: []string{"build"}, Publish: []string{"publish"}, Login: []string{"bad-login"}}},
		"fine": {Path: models.PathList{"packages/fine"}, Flow: &models.SpaceFlowConfig{
			Build: []string{"build"}, Publish: []string{"publish"}, Login: []string{"good-login"}}},
	}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages/broken", "b1")
	r.SeedPackage("packages/broken", "b2")
	r.SeedPackage("packages/fine", "f1")
	r.Commit("feat(b1,b2,f1): bootstrap both spaces")

	res := r.Release()
	require.Equal(t, 1, res.Code, "the broken space's login failure must fail its packages\nstdout:\n%s", res.Stdout)
	assert.Zero(t, r.TagCount("b1@"))
	assert.Zero(t, r.TagCount("b2@"))
	assert.True(t, r.IsTagged("f1@0.1.0"), "the unrelated space must still publish; tags: %v", r.TagList())
}

// TestHooksOnFailAndOnSkipOutcomeScripts covers the outcome scripts end to
// end in one failing run over three packages: provider fails its beforePublish gate,
// consumer is skipped because of it, bystander publishes. onFail must run
// once for provider with the failure specifics (DISPAT_FAILED_STAGE,
// DISPAT_ERROR), onSkip once for consumer with the blame
// (DISPAT_BLOCKED_BY), and neither for the package that published. onFail
// is wired as a two-command sequence whose first command fails, proving the
// warn-only rule the docs state: the rest of the sequence still runs, and
// the failing outcome script changes nothing about the run's outcome.
func TestHooksOnFailAndOnSkipOutcomeScripts(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(1)
	cfg.Scripts = map[string]models.Script{
		"build":            {"echo building"},
		"publish":          {"echo publishing"},
		"publication-gate": {`[ "$DISPAT_PACKAGE" != "provider" ]`},
		"boom":             {"exit 1"},
		"record-fail":      {`env | grep '^DISPAT_' > "../../onfail-$DISPAT_PACKAGE.env"`},
		"record-skip":      {`env | grep '^DISPAT_' > "../../onskip-$DISPAT_PACKAGE.env"`},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages"}, Flow: &models.SpaceFlowConfig{
			Build:         []string{"build"},
			BeforePublish: []string{"publication-gate"},
			Publish:       []string{"publish"},
			OnFail:        []string{"boom", "record-fail"},
			OnSkip:        []string{"record-skip"},
		}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "consumer", Provider: "provider"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "provider")
	r.SeedPackage("packages", "consumer")
	r.SeedPackage("packages", "bystander")
	r.Commit("feat(provider,bystander)^: provider will fail its publish")

	res := r.Release()
	require.Equal(t, 1, res.Code, "provider's prepublication failure must fail the run\nstdout:\n%s", res.Stdout)
	assert.True(t, r.IsTagged("bystander@0.1.0"), "the unrelated package still publishes; tags: %v", r.TagList())
	assert.Zero(t, r.TagCount("provider@"))
	assert.Zero(t, r.TagCount("consumer@"))

	// onFail ran for the failed provider — reaching record-fail even though
	// boom, the sequence's first command, exited 1 (warn-only sequences run
	// to the end) — with the failure specifics in its environment.
	failEnv, err := os.ReadFile(r.Path("onfail-provider.env"))
	require.NoError(t, err, "onFail must run for the failed package")
	assert.Contains(t, string(failEnv), "DISPAT_STAGE=onFail")
	assert.Contains(t, string(failEnv), "DISPAT_FAILED_STAGE=publish")
	assert.Contains(t, string(failEnv), "DISPAT_ERROR=")
	assert.Contains(t, string(failEnv), "DISPAT_PACKAGE=provider")

	// onSkip ran for the blocked consumer, naming the provider to blame.
	skipEnv, err := os.ReadFile(r.Path("onskip-consumer.env"))
	require.NoError(t, err, "onSkip must run for the skipped package")
	assert.Contains(t, string(skipEnv), "DISPAT_STAGE=onSkip")
	assert.Contains(t, string(skipEnv), "DISPAT_BLOCKED_BY=provider")

	// Neither outcome script fires for any other combination: a skipped
	// package did not fail, a failed one was not skipped, and a published
	// one was neither.
	assert.NoFileExists(t, r.Path("onskip-provider.env"))
	assert.NoFileExists(t, r.Path("onfail-consumer.env"))
	assert.NoFileExists(t, r.Path("onfail-bystander.env"))
	assert.NoFileExists(t, r.Path("onskip-bystander.env"))
}

// TestHooksRevertOnFailAppliesAfterBeforeAllOnSkip covers the
// documented but easy-to-miss half of revertOnFail: "the same rollback runs
// when a package is skipped after an earlier stage already modified
// files." The consumer's beforeAll hook dirties its folder and leaves a
// marker; the provider's beforePublish gate waits for that marker and fails, so
// the consumer is skipped at version admission after real damage, and
// revertOnFail must still clean its folder up. The marker is what makes the
// order a fact rather than a likelihood: without it a provider that failed
// before the consumer's beforeAll hook ran would leave nothing to revert and
// the test would pass on a folder nobody touched.
func TestHooksRevertOnFailAppliesAfterBeforeAllOnSkip(t *testing.T) {
	r := harness.New(t)
	marks := t.TempDir()
	mutated := filepath.Join(marks, "consumer")
	cfg := harness.BaseFile(1)
	cfg.Scripts = map[string]models.Script{
		"build": {"echo building"},
		// Bounded, so a consumer whose beforeAll hook never runs fails the
		// assertion below instead of holding the run open.
		"refuse-publish": {"attempts=0; while [ ! -e " + harness.ShQuote(mutated) + " ] && [ \"$attempts\" -lt 600 ]; " +
			"do attempts=$((attempts + 1)); sleep 0.05; done; exit 1"},
		"mutate":  {"echo dirty >> main.txt && echo extra > extra.txt && : > " + harness.ShQuote(mutated)},
		"publish": {"echo publishing"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"provider": {Path: models.PathList{"packages/provider"}, Flow: &models.SpaceFlowConfig{
			Build: []string{"build"}, BeforePublish: []string{"refuse-publish"}, Publish: []string{"publish"}}},
		"consumer": {Path: models.PathList{"packages/consumer"}, RevertOnFail: models.Bool(true), Flow: &models.SpaceFlowConfig{
			BeforeAll: []string{"mutate"}, Build: []string{"build"}, Publish: []string{"publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "consumer", Provider: "provider"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages/provider", "provider")
	r.SeedPackage("packages/consumer", "consumer")
	r.Commit("feat(provider)^: reaches its one consumer, but fails to publish")

	res := r.Release()
	require.Equal(t, 1, res.Code, "provider's prepublication failure must fail the run\nstdout:\n%s", res.Stdout)
	require.FileExists(t, mutated, "the consumer's beforeAll hook ran before the provider failed")
	assert.Zero(t, r.TagCount("provider@"))
	assert.Zero(t, r.TagCount("consumer@"))
	assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", "consumer"), "consumer must be reported blocked")

	dir := r.Path("packages", "consumer", "consumer")
	data, err := os.ReadFile(filepath.Join(dir, "main.txt"))
	require.NoError(t, err)
	assert.Equal(t, "consumer\n", string(data), "the beforeAll edit to the tracked file must be reverted")
	assert.NoFileExists(t, filepath.Join(dir, "extra.txt"), "the beforeAll untracked file must be removed")
}

// skippedConsumerRepo is a provider whose first beforePublish gate fails and consumers
// whose beforeAll hook edits their folder, a tracked file and an untracked
// one, before the provider's failure skips them: the publication gate waits
// until every consumer's edit is made. Nothing sets revertOnFail;
// isCommitEnabled decides whether the run makes a release commit. The markers
// that order the two, and make the provider fail only once, live outside the
// repository.
func skippedConsumerRepo(t *testing.T, isCommitEnabled bool, consumers ...string) (*harness.Repo, string) {
	t.Helper()
	r := harness.New(t)
	marks := t.TempDir()
	failedMark := harness.ShQuote(filepath.Join(marks, "provider-failed"))
	cfg := harness.BaseFile(len(consumers) + 1)
	cfg.Scripts = map[string]models.Script{
		"build": {"echo building"},
		"refuse-publish-once": {"if [ ! -e " + failedMark + " ]; then " + waitForMarks(marks, consumers...) +
			"touch " + failedMark + "; exit 1; fi"},
		"mutate":  {"echo dirty >> main.txt && echo extra > extra.txt && : > " + harness.ShQuote(marks) + `/"$DISPAT_PACKAGE"`},
		"publish": {"echo publishing"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"provider": {Path: models.PathList{"packages/provider"}, Flow: &models.SpaceFlowConfig{
			Build: []string{"build"}, BeforePublish: []string{"refuse-publish-once"}, Publish: []string{"publish"}}},
		"consumers": {Path: models.PathList{"packages/consumers"}, Flow: &models.SpaceFlowConfig{
			BeforeAll: []string{"mutate"}, Build: []string{"build"}, Publish: []string{"publish"}}},
	}
	for _, consumer := range consumers {
		cfg.Dependencies = append(cfg.Dependencies, models.DependencyConfig{Consumer: consumer, Provider: "provider"})
		r.SeedPackage("packages/consumers", consumer)
	}
	if isCommitEnabled {
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true)}
	}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages/provider", "provider")
	r.Commit("feat(provider)^: reaches its consumers, but fails to publish once")
	return r, marks
}

// waitForMarks is bounded shell text that fails if a package never writes its
// marker, rather than holding the integration shard open indefinitely.
func waitForMarks(marks string, packages ...string) string {
	var waits strings.Builder
	for _, name := range packages {
		path := harness.ShQuote(filepath.Join(marks, name))
		waits.WriteString("attempts=0; while [ ! -e " + path + " ] && [ \"$attempts\" -lt 400 ]; do " +
			"attempts=$((attempts + 1)); sleep 0.05; done; test -e " + path + " || exit 97; ")
	}
	return waits.String()
}

// assertConsumerFolderRestored checks that a skipped consumer's folder is
// exactly as the last commit left it.
func assertConsumerFolderRestored(t *testing.T, r *harness.Repo, consumer string) {
	t.Helper()
	dir := r.Path("packages", "consumers", consumer)
	data, err := os.ReadFile(filepath.Join(dir, "main.txt"))
	require.NoError(t, err)
	assert.Equal(t, consumer+"\n", string(data), "%s: the beforeAll edit to the tracked file is restored", consumer)
	assert.NoFileExists(t, filepath.Join(dir, "extra.txt"), "%s: the beforeAll untracked file is removed", consumer)
	assert.Empty(t, r.Git("status", "--porcelain", "--", "packages/consumers/"+consumer),
		"%s: nothing of the skipped release is left in the folder", consumer)
}

// TestHooksCommitModeRestoresASkippedConsumer: in commit mode a consumer
// skipped after its beforeAll hook ran has its folder restored without
// revertOnFail. The run proved the folder clean before it started, so every
// edit in it is one for a version that did not publish, and the release commit
// never stages it. Left in place, those edits made the next release refuse to
// start over pre-existing local changes; restored, the retry releases both.
func TestHooksCommitModeRestoresASkippedConsumer(t *testing.T) {
	r, marks := skippedConsumerRepo(t, true, "consumer")

	res := r.Release()
	require.Equal(t, 1, res.Code, "the provider's prepublication failure fails the run\nstdout:\n%s", res.Stdout)
	require.FileExists(t, filepath.Join(marks, "consumer"), "the beforeAll edit preceded provider failure")
	assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", "consumer"), "the consumer is reported blocked")
	assert.Zero(t, r.TagCount("consumer@"))
	assertConsumerFolderRestored(t, r, "consumer")

	retry := r.Release()
	require.Equal(t, 0, retry.Code, "the retry starts and releases\nstdout:\n%s", retry.Stdout)
	assert.NotContains(t, retry.Stdout, "pre-existing local changes")
	assert.True(t, r.IsTagged("provider@0.1.0"), "tags: %v", r.TagList())
	assert.Equal(t, 1, r.TagCount("consumer@"), "the consumer catches up; tags: %v", r.TagList())
}

// TestHooksCommitModeRestoresSkippedConsumersConcurrently: consumers skipped
// by one provider failure are admitted, and restored, from their own tasks at
// the same moment. Their restores share one checkout, so they take the
// repository's mutation lock in turn instead of racing on Git's index lock.
func TestHooksCommitModeRestoresSkippedConsumersConcurrently(t *testing.T) {
	consumers := []string{"alpha", "beta", "gamma"}
	r, marks := skippedConsumerRepo(t, true, consumers...)

	res := r.Release()
	require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
	assert.NotContains(t, res.Stdout, "index.lock", "no restore collided with another")
	assert.NotContains(t, res.Stdout, "reverting package folder failed")
	for _, consumer := range consumers {
		require.FileExists(t, filepath.Join(marks, consumer), "%s edited before provider failure", consumer)
		assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", consumer), "%s is reported blocked", consumer)
		assertConsumerFolderRestored(t, r, consumer)
	}
}

// TestHooksSkippedConsumerKeepsItsEditsWithoutReleaseCommits: without release
// commits nothing proved the folder clean before the run, so a skipped
// consumer's folder is left exactly as its stages left it, as it always was.
func TestHooksSkippedConsumerKeepsItsEditsWithoutReleaseCommits(t *testing.T) {
	r, marks := skippedConsumerRepo(t, false, "consumer")

	res := r.Release()
	require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
	require.FileExists(t, filepath.Join(marks, "consumer"), "the beforeAll edit preceded provider failure")
	assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", "consumer"))
	dir := r.Path("packages", "consumers", "consumer")
	data, err := os.ReadFile(filepath.Join(dir, "main.txt"))
	require.NoError(t, err)
	assert.Equal(t, "consumer\ndirty\n", string(data), "the tracked edit stays")
	assert.FileExists(t, filepath.Join(dir, "extra.txt"), "the untracked file stays")
}

// TestHooksSkippedNestedParentLeavesItsPublishedChildAlone: a skipped package
// whose folder holds another package's folder is not restored by the commit
// mode default, because restoring it would reach the child's release edits.
// The child publishes beside it, and its changelog reaches the release commit.
func TestHooksSkippedNestedParentLeavesItsPublishedChildAlone(t *testing.T) {
	r := harness.New(t)
	marks := t.TempDir()
	cfg := harness.BaseFile(2)
	cfg.Scripts = map[string]models.Script{
		"build": {"echo building"},
		"fail":  {waitForMarks(marks, "outer") + "exit 1"},
		"mutate": {`if [ "$DISPAT_PACKAGE" = outer ]; then echo extra > extra.txt && : > ` +
			harness.ShQuote(filepath.Join(marks, "outer")) + `; fi`},
		"publish": {"echo publishing"},
	}
	cfg.Flow = &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"}}
	cfg.Spaces = map[string]models.SpaceConfig{
		"provider": {Path: models.PathList{"packages/provider"}, Flow: &models.SpaceFlowConfig{
			Build: []string{"build"}, BeforePublish: []string{"fail"}, Publish: []string{"publish"}}},
		"libs": {Path: models.PathList{"packages/libs"}, Flow: &models.SpaceFlowConfig{
			BeforeAll: []string{"mutate"}, Build: []string{"build"}, Publish: []string{"publish"}}},
	}
	cfg.Packages = map[string]models.PackageConfig{"inner": {Path: "packages/libs/outer/inner"}}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "outer", Provider: "provider"}}
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true)}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages/provider", "provider")
	r.SeedPackage("packages/libs", "outer")
	r.WriteFile("packages/libs/outer/inner/main.txt", "inner\n")
	r.Commit("feat(provider)^: reaches outer, but fails to publish")
	r.WriteFile("packages/libs/outer/inner/main.txt", "inner\nchanged\n")
	r.Commit("feat(inner): a change of the nested package's own")

	res := r.Release()
	require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
	require.FileExists(t, filepath.Join(marks, "outer"), "the beforeAll edit preceded provider failure")
	assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", "outer"), "outer is reported blocked")
	require.True(t, r.IsTagged("inner@0.1.0"), "tags: %v", r.TagList())
	assert.FileExists(t, r.Path("packages", "libs", "outer", "extra.txt"),
		"the parent holding a published child is not restored")
	assert.Contains(t, r.Git("show", "HEAD:packages/libs/outer/inner/CHANGELOG.md"), "0.1.0",
		"the child's changelog reaches the release commit")
}

// TestHooksScriptOutputsCarryAcrossStagesAndHooks pins the whole
// DISPAT_OUTPUT accumulation contract through the real binary, hooks
// included: a beforeBuild *hook* export reaches the build and publish, the
// build's export reaches the publish, and on the failing package the onFail
// outcome script receives both the hook's export and what the failing build
// exported right before dying.
func TestHooksScriptOutputsCarryAcrossStagesAndHooks(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(1)
	cfg.Scripts = map[string]models.Script{
		"hook-export": {`echo "HOOK_MARK=hook-$DISPAT_PACKAGE" >> "$DISPAT_OUTPUT"`},
		"build": {`if [ "$DISPAT_PACKAGE" = "bad" ]; then` +
			` echo "BUILD_MARK=pre-fail" >> "$DISPAT_OUTPUT"; exit 1; fi;` +
			` echo "BUILD_MARK=built" >> "$DISPAT_OUTPUT"`},
		"publish":     {`env | grep '^DISPAT_OUTPUT' | sort > "../../publish-$DISPAT_PACKAGE.env"`},
		"record-fail": {`env | grep '^DISPAT_OUTPUT' | sort > "../../onfail-$DISPAT_PACKAGE.env"`},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages"}, Flow: &models.SpaceFlowConfig{
			BeforeBuild: []string{"hook-export"},
			Build:       []string{"build"},
			Publish:     []string{"publish"},
			OnFail:      []string{"record-fail"},
		}},
	}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "good")
	r.SeedPackage("packages", "bad")
	r.Commit("feat(good,bad): one will fail its build")

	res := r.Release()
	require.Equal(t, 1, res.Code, "bad's build failure must fail the run\nstdout:\n%s", res.Stdout)
	assert.True(t, r.IsTagged("good@0.1.0"), "the independent good package still publishes")
	assert.Zero(t, r.TagCount("bad@"))

	// The hook's export and the build's export both reached good's publish.
	pub, err := os.ReadFile(r.Path("publish-good.env"))
	require.NoError(t, err)
	assert.Contains(t, string(pub), "DISPAT_OUTPUT_HOOK_MARK=hook-good\n", "a hook export carries forward")
	assert.Contains(t, string(pub), "DISPAT_OUTPUT_BUILD_MARK=built\n", "a stage export carries forward")
	assert.Contains(t, string(pub), "DISPAT_OUTPUTS=HOOK_MARK BUILD_MARK\n", "the listing names both, in export order")

	// The failed package's onFail sees the hook's export and what the build
	// exported before it died.
	fail, err := os.ReadFile(r.Path("onfail-bad.env"))
	require.NoError(t, err, "onFail must run for the failed package")
	assert.Contains(t, string(fail), "DISPAT_OUTPUT_HOOK_MARK=hook-bad\n")
	assert.Contains(t, string(fail), "DISPAT_OUTPUT_BUILD_MARK=pre-fail\n",
		"a failed script still surrenders what it exported before failing")
}

// TestHooksRunLevelHooks: the run-level hook frame end to end against a
// real remote — every hook fires in phase order in the monorepo root, postAll
// sees the run outcome and the workspace listing, and a quiet second run
// keeps the commit and push hooks off because their phases never happen.
func TestHooksRunLevelHooks(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["hook"] = models.Script{"echo $DISPAT_STAGE >> hooks.log"}
	cfg.Scripts["dump"] = models.Script{"env | grep '^DISPAT_' > postall.env"}
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true}
	cfg.Run = &models.RunConfig{
		BeforeAll:    []string{"hook"},
		PostAll:      []string{"hook", "dump"},
		BeforeCommit: []string{"hook"},
		AfterCommit:  []string{"hook"},
		PostCommit:   []string{"hook"},
		BeforePush:   []string{"hook"},
		AfterPush:    []string{"hook"},
	}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")

	r.AddBareRemote()
	r.Commit("feat(core): first release")

	r.ReleaseOK()

	data, err := os.ReadFile(r.Path("hooks.log"))
	require.NoError(t, err)
	assert.Equal(t, "beforeAll\npostAll\nbeforeCommit\nafterCommit\npostCommit\nbeforePush\nafterPush\n",
		string(data), "the hooks bracket their phases in order")

	env, err := os.ReadFile(r.Path("postall.env"))
	require.NoError(t, err)
	assert.Contains(t, string(env), "DISPAT_PUBLISHED_PACKAGES=CORE")
	assert.Contains(t, string(env), "DISPAT_RESULT_CORE_STATUS=published")
	assert.Contains(t, string(env), "DISPAT_RESULT_CORE_NEW_VERSION=0.1.0")
	assert.Contains(t, string(env), "DISPAT_WORKSPACE_CORE_VERSION=0.1.0")
	assert.Contains(t, string(env), "DISPAT_FAILED_PACKAGES=\n")
	assert.Contains(t, string(env), "DISPAT_STAGE=postAll")

	// A second run releases nothing: postAll still reports the (empty) run,
	// but the commit and push hooks are no-ops without a publish.
	r.Remove("hooks.log")
	r.ReleaseOK()
	data, err = os.ReadFile(r.Path("hooks.log"))
	require.NoError(t, err)
	assert.Equal(t, "beforeAll\npostAll\n", string(data),
		"commit and push hooks must not run when nothing published")
	env, err = os.ReadFile(r.Path("postall.env"))
	require.NoError(t, err)
	assert.Contains(t, string(env), "DISPAT_UNPLANNED_PACKAGES=CORE",
		"a package with nothing to release is reported as unplanned")
}

// TestHooksRunLevelHookFailureSemantics: one flowing scenario for the two
// failure modes of the run-level hooks. A failing warn-only hook (postAll)
// does not fail the run and the rest of its sequence still executes; the
// gating beforeAll, by contrast, aborts the run before any release work.
func TestHooksRunLevelHookFailureSemantics(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["boom"] = models.Script{"exit 1"}
	cfg.Scripts["hook"] = models.Script{"echo $DISPAT_STAGE >> hooks.log"}
	cfg.Run = &models.RunConfig{PostAll: []string{"boom", "hook"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.Commit("feat(core): first release")

	res := r.ReleaseOK() // a failing run hook must not fail the run
	assert.Contains(t, res.Stdout, "postAll script failed (not fatal)")
	assert.True(t, r.IsTagged("core@0.1.0"), "the release went out regardless; tags: %v", r.TagList())
	data, err := os.ReadFile(r.Path("hooks.log"))
	require.NoError(t, err)
	assert.Equal(t, "postAll\n", string(data), "the sequence continued past the failure")

	// Rewire beforeAll to the failing script: the next release must abort
	// before any work, leaving the pending fix unreleased and untagged.
	cfg.Run = &models.RunConfig{BeforeAll: []string{"boom"}}
	r.WriteConfigModel(cfg)
	r.Commit("fix(core): never released")

	res = r.Release()
	require.Equal(t, 1, res.Code, "a failing beforeAll must abort the run\nstdout:\n%s", res.Stdout)
	assert.Contains(t, res.Stdout, "beforeAll hook failed")
	assert.False(t, r.IsTagged("core@0.1.1"), "nothing may be tagged after the gate refused; tags: %v", r.TagList())
}

// hookLog builds the scripts map wiring every per-package stage hook (all
// nine), the three stages and announce to one appending log line each, so a
// scenario can read back exactly what fired and in which order.
func hookLog() map[string]models.Script {
	names := []string{
		"beforeAll", "beforeVersion", "postVersion", "beforeBuild", "postBuild",
		"beforePublish", "postPublish", "beforeAnnounce", "postAnnounce",
		"build", "publish", "version", "announce",
	}
	scripts := make(map[string]models.Script, len(names))
	for _, n := range names {
		scripts[n] = models.Script{"echo " + n + ":$DISPAT_PACKAGE >> ../../hooks.log"}
	}
	return scripts
}

// hookFlow references every hookLog script from its flow slot.
func hookFlow() *models.SpaceFlowConfig {
	return &models.SpaceFlowConfig{
		Build: []string{"build"}, Publish: []string{"publish"}, Version: []string{"version"},
		Announce:      []string{"announce"},
		BeforeAll:     []string{"beforeAll"},
		BeforeVersion: []string{"beforeVersion"}, PostVersion: []string{"postVersion"},
		BeforeBuild: []string{"beforeBuild"}, PostBuild: []string{"postBuild"},
		BeforePublish: []string{"beforePublish"}, PostPublish: []string{"postPublish"},
		BeforeAnnounce: []string{"beforeAnnounce"}, PostAnnounce: []string{"postAnnounce"},
	}
}

// hookSequence returns hooks.log's entries for one package, in file order.
func hookSequence(t *testing.T, r *harness.Repo, pkg string) []string {
	t.Helper()
	data, err := os.ReadFile(r.Path("hooks.log"))
	require.NoError(t, err)
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if name, p, ok := strings.Cut(line, ":"); ok && p == pkg {
			out = append(out, name)
		}
	}
	return out
}

// TestHooksAllStageHooksFireInOrder exercises the full per-package hook
// frame — every one of the nine hooks plus the announce stage — on a
// provider/consumer pair. The provider runs the plain frame; the consumer,
// bumped because of the provider, additionally runs the version stage with
// its two hooks. Order is asserted per package: the frame's shape is a
// per-package promise, interleaving across packages is the scheduler's
// business.
func TestHooksAllStageHooksFireInOrder(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(1)
	cfg.Scripts = hookLog()
	cfg.Spaces = map[string]models.SpaceConfig{"libs": {Path: models.PathList{"packages"}, Flow: hookFlow()}}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "app", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.SeedPackage("packages", "app")
	r.Commit("feat(core)^: propagate to the consumer")

	r.ReleaseOK()
	assert.Equal(t, []string{
		"beforeAll", "beforeBuild", "build", "postBuild",
		"beforePublish", "publish", "postPublish",
		"beforeAnnounce", "announce", "postAnnounce",
	}, hookSequence(t, r, "core"), "the provider's frame")
	assert.Equal(t, []string{
		"beforeAll", "beforeVersion", "version", "postVersion",
		"beforeBuild", "build", "postBuild",
		"beforePublish", "publish", "postPublish",
		"beforeAnnounce", "announce", "postAnnounce",
	}, hookSequence(t, r, "app"), "the consumer adds the version stage inside the same frame")
}

// TestHooksStageHookAuthoritySplit pins the documented split: hooks up to
// beforePublish gate the release (their failure fails the package), while
// postPublish and the whole announce frame observe a release that is already
// out and may only warn.
func TestHooksStageHookAuthoritySplit(t *testing.T) {
	t.Run("post_publish_and_announce_only_warn", func(t *testing.T) {
		r := harness.New(t)
		cfg := harness.BaseFile(1)
		cfg.Scripts = map[string]models.Script{
			"build": {echoBuild}, "publish": {"echo publishing"},
			"boom": {"exit 1"},
		}
		cfg.Spaces = map[string]models.SpaceConfig{"libs": {Path: models.PathList{"packages"}, Flow: &models.SpaceFlowConfig{
			Build: []string{"build"}, Publish: []string{"publish"},
			PostPublish: []string{"boom"}, BeforeAnnounce: []string{"boom"},
			Announce: []string{"boom"}, PostAnnounce: []string{"boom"},
		}}}
		r.WriteConfigModel(cfg)
		r.SeedPackage("packages", "core")
		r.Commit("feat(core): ship it")

		r.ReleaseOK() // exit 0 despite four failing warn-only sequences
		assert.True(t, r.IsTagged("core@0.1.0"),
			"the release is out; observers failing must not unreport it: %v", r.TagList())
	})

	t.Run("gating_hooks_fail_the_package", func(t *testing.T) {
		r := harness.New(t)
		cfg := harness.BaseFile(1)
		cfg.Scripts = map[string]models.Script{
			"build": {echoBuild}, "publish": {"echo publishing"},
			"boom": {"exit 1"}, "onfail": {"echo onFail:$DISPAT_FAILED_STAGE >> ../../hooks.log"},
		}
		cfg.Spaces = map[string]models.SpaceConfig{"libs": {Path: models.PathList{"packages"}, Flow: &models.SpaceFlowConfig{
			Build: []string{"build"}, Publish: []string{"publish"},
			PostBuild: []string{"boom"}, OnFail: []string{"onfail"},
		}}}
		r.WriteConfigModel(cfg)
		r.SeedPackage("packages", "core")
		r.Commit("feat(core): doomed")

		res := r.Release()
		assert.NotZero(t, res.Code, "a failing gating hook fails the run")
		assert.Empty(t, r.TagList(), "nothing may be tagged")
		data, err := os.ReadFile(r.Path("hooks.log"))
		require.NoError(t, err)
		assert.Contains(t, string(data), "onFail:build",
			"onFail observes the failure with the stage that carried it")
	})
}

// TestHooksRunLevelHooksAreTheReleasesOwn pins the boundary the run-level
// hooks live on: they belong to `dispat release`'s phases, and the step
// commands do not fire them.
//
// The distinction is not arbitrary. A run hook exists to give an operator a
// seam into a moment dispat chooses: inside a release, dispat decides when the
// commit happens, so it offers `beforeCommit`. A flow that calls
// `dispat commit` itself already owns that moment and brackets it by writing
// the line before and the line after.
//
// Firing them from the step command would also break the "once per run"
// promise the whole `run` object rests on. `beforePublish` runs per package,
// and the documented flow nests `dispat commit --tag --push` there, so a
// release of N packages would fire each commit hook N times from inside
// itself and once more from its own finalize, with no way for the script to
// tell which firing it was looking at.
func TestHooksRunLevelHooksAreTheReleasesOwn(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["hook"] = models.Script{"echo $DISPAT_STAGE >> hooks.log"}
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true}
	cfg.Run = &models.RunConfig{
		BeforeAll:    []string{"hook"},
		PostAll:      []string{"hook"},
		BeforeCommit: []string{"hook"},
		AfterCommit:  []string{"hook"},
		PostCommit:   []string{"hook"},
		BeforePush:   []string{"hook"},
		AfterPush:    []string{"hook"},
	}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.AddBareRemote()
	r.Commit("feat(core): first release")
	// Something for the commit to stage, so the phase runs in full rather
	// than taking the clean-folder no-op.
	r.WriteFile("packages/core/generated.txt", "written by a version stage\n")

	// The step command does the whole commit phase: the release commit, the
	// annotated tag and the push.
	res := r.Command("commit", "--tag", "--push")
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.True(t, r.IsTagged("core@0.1.0"), "the work really happened; tags: %v", r.TagList())
	assert.Contains(t, r.Git("log", "-1", "--format=%s"), "chore(release): core@0.1.0")

	assert.NoFileExists(t, r.Path("hooks.log"),
		"a step command fires no run-level hook, not even the ones bracketing what it just did")

	// The same configuration, through the command the hooks belong to: every
	// one of them fires, so the silence above is about the invocation and not
	// about the config being wrong.
	r.CommitEmpty("feat(core): more work")
	r.ReleaseOK()

	data, err := os.ReadFile(r.Path("hooks.log"))
	require.NoError(t, err, "the release fires them")
	assert.Equal(t, "beforeAll\npostAll\nbeforeCommit\nafterCommit\npostCommit\nbeforePush\nafterPush\n",
		string(data), "each exactly once, bracketing its own phase")
}

// TestHooksSignFrameFiresFirst: a space with a sign stage runs the sign frame
// first in every package's frame, after beforeAll and before the version stage
// and the build, and each hook reports its runtime name. The version stage is
// configured under its propagate keys here, so the stage and its hooks report
// themselves under that name.
func TestHooksSignFrameFiresFirst(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(1)
	cfg.Scripts = hookLog()
	for _, name := range []string{"beforeSign", "sign", "postSign", "beforeVersion", "version", "postVersion"} {
		cfg.Scripts[name] = models.Script{"echo $DISPAT_STAGE:$DISPAT_PACKAGE >> ../../hooks.log"}
	}
	flow := hookFlow()
	flow.Version, flow.BeforeVersion, flow.PostVersion = nil, nil, nil
	flow.Propagate = []string{"version"}
	flow.BeforePropagate, flow.PostPropagate = []string{"beforeVersion"}, []string{"postVersion"}
	flow.Sign, flow.BeforeSign, flow.PostSign = []string{"sign"}, []string{"beforeSign"}, []string{"postSign"}
	cfg.Spaces = map[string]models.SpaceConfig{"libs": {Path: models.PathList{"packages"}, Flow: flow}}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "app", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.SeedPackage("packages", "app")
	r.Commit("feat(core)^: propagate to the consumer")

	r.ReleaseOK()
	assert.Equal(t, []string{
		"beforeAll", "beforeSign", "sign", "postSign",
		"beforeBuild", "build", "postBuild",
		"beforePublish", "publish", "postPublish",
		"beforeAnnounce", "announce", "postAnnounce",
	}, hookSequence(t, r, "core"), "the provider's frame")
	assert.Equal(t, []string{
		"beforeAll", "beforeSign", "sign", "postSign",
		"beforePropagate", "propagate", "postPropagate",
		"beforeBuild", "build", "postBuild",
		"beforePublish", "publish", "postPublish",
		"beforeAnnounce", "announce", "postAnnounce",
	}, hookSequence(t, r, "app"), "the consumer's version stage follows its sign stage")
}

// TestHooksRefuseAMalformedExport: an export line dispat cannot read would
// otherwise silently drop the export, so it is an error of its own. A line
// that is not NAME=value, a name inside the reserved DISPAT_ namespace (which
// would redefine a computed variable a consumer reads), a line with no name,
// and an export file the script removed each fail the package before the
// point of no return, and nothing is tagged. After it, in the announce frame
// where nothing can be taken back, the same line is a warning and the release
// stands.
func TestHooksRefuseAMalformedExport(t *testing.T) {
	for _, row := range []struct {
		name   string
		script string
		// announce runs the script as the announce hook, after the publish,
		// instead of as the build.
		announce bool
		want     string
	}{
		{name: "a line that is not NAME=value", script: `echo 'this line exports nothing' >> "$DISPAT_OUTPUT"`,
			want: "DISPAT_ARTIFACT line 1"},
		{name: "a name inside the reserved namespace", script: `echo "DISPAT_VERSION=9.9.9" >> "$DISPAT_OUTPUT"`,
			want: "DISPAT_VERSION=9.9.9"},
		{name: "a line with no name at all", script: `echo "=orphaned" >> "$DISPAT_OUTPUT"`, want: "=orphaned"},
		{name: "an export file the script removed", script: `rm -f "$DISPAT_OUTPUT"`},
		{name: "an announce hook past the point of no return", script: `echo 'this line exports nothing' >> "$DISPAT_OUTPUT"`,
			announce: true, want: "script outputs invalid"},
	} {
		t.Run(row.name, func(t *testing.T) {
			r := singlePackageRepo(t, row.script)
			if row.announce {
				cfg := libsConfig(echoBuild, 1)
				cfg.Scripts["announce"] = models.Script{row.script}
				cfg.Spaces["libs"] = models.SpaceConfig{
					Path: models.PathList{"packages"},
					Flow: &models.SpaceFlowConfig{
						Build: []string{"build"}, Publish: []string{"publish"},
						Announce: []string{"announce"},
					},
				}
				r.WriteConfigModel(cfg)
			}
			r.Commit("feat(core): bootstrap")

			res := r.Release()
			assert.Contains(t, res.Stdout, row.want, "the refusal quotes what it could not read")
			if row.announce {
				assert.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
				assert.True(t, r.IsTagged("core@0.1.0"),
					"the release is past the point where anything can be taken back; tags: %v", r.TagList())
				return
			}
			assert.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.Zero(t, r.TagCount("core@"), "the package failed before its tag; tags: %v", r.TagList())
		})
	}
}

// TestHooksBeforeAllFailureEndsThePackageBeforeItsFirstStage: beforeAll is
// the one hook that runs before a package has a stage at all, so its failure
// has to end the package there — no version, no build, no publish, no tag —
// while the packages around it release. The outcome hook still observes the
// failure, and the stage it names is the one the package never reached.
func TestHooksBeforeAllFailureEndsThePackageBeforeItsFirstStage(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(markerBuild, 1)
	cfg.Scripts["gate"] = models.Script{`[ "$DISPAT_PACKAGE" != gated ]`}
	cfg.Scripts["note-fail"] = models.Script{`echo "$DISPAT_PACKAGE $DISPAT_FAILED_STAGE" >> ../../onfail.log`}
	cfg.Spaces["libs"] = models.SpaceConfig{
		Path: models.PathList{"packages"},
		Flow: &models.SpaceFlowConfig{
			Build:     []string{"build"},
			Publish:   []string{"publish"},
			BeforeAll: []string{"gate"},
			OnFail:    []string{"note-fail"},
		},
	}
	r.WriteConfigModel(cfg)
	seedIndependentPackages(r, []string{"gated", "sound"})

	res := r.Release()
	assert.NotEqual(t, 0, res.Code, "a package that failed fails the run; stdout:\n%s", res.Stdout)
	assert.Contains(t, res.Stdout, "beforeAll hook failed")

	assert.False(t, r.IsTagged("gated@0.1.0"), "tags: %v", r.TagList())
	assert.True(t, r.IsTagged("sound@0.1.0"), "the package beside it is unaffected; tags: %v", r.TagList())
	assert.Equal(t, 1, buildRuns(r), "only the sound package reached a build")

	onfail, err := os.ReadFile(r.Path("onfail.log"))
	require.NoError(t, err, "onFail observes a failure that settled before any stage")
	assert.Equal(t, "gated build\n", string(onfail),
		"the stage named is the first one this package had, the one it never entered")
}

// TestHooksVersionScriptsSkippedWhenEveryProviderDied: a consumer's version
// stage exists to sync its manifests to the versions its providers just
// published. With its own changes to release it is not skipped when a provider
// fails, but there is then nothing for the stage to sync to, so its scripts and
// their hooks do not run at all rather than run against a version nobody
// published. The same fixture with the provider alive is what proves the skip
// is about the dead provider and not about the configuration.
func TestHooksVersionScriptsSkippedWhenEveryProviderDied(t *testing.T) {
	linked := func(t *testing.T) *harness.Repo {
		t.Helper()
		r := harness.New(t)
		// One slot: the consumer's version task waits for no provider, so it
		// is only behind the provider's build in the queue, and starts once
		// that build has failed. That is what makes the skip deterministic.
		cfg := libsConfig(failIfMarker, 1)
		cfg.Scripts["stamp"] = models.Script{`echo "$DISPAT_PACKAGE" >> ../../version-ran.log`}
		cfg.Scripts["before-stamp"] = models.Script{`echo "$DISPAT_PACKAGE before" >> ../../version-ran.log`}
		cfg.Spaces["libs"] = models.SpaceConfig{
			Path: models.PathList{"packages"},
			Flow: &models.SpaceFlowConfig{
				Build:         []string{"build"},
				Publish:       []string{"publish"},
				Version:       []string{"stamp"},
				BeforeVersion: []string{"before-stamp"},
			},
		}
		cfg.Dependencies = []models.DependencyConfig{{Consumer: "web", Provider: "core"}}
		r.WriteConfigModel(cfg)
		r.SeedPackage("packages", "core")
		r.SeedPackage("packages", "web")
		r.Commit("feat(core,web): both packages change in their own right")
		return r
	}

	t.Run("the provider published, so the stage has something to sync to", func(t *testing.T) {
		r := linked(t)
		r.ReleaseOK()

		ran, err := os.ReadFile(r.Path("version-ran.log"))
		require.NoError(t, err)
		assert.Contains(t, string(ran), "web before", "the hook bracketing the stage ran")
		assert.Contains(t, string(ran), "web\n", "and the stage's own script with it")
	})

	t.Run("every provider died, so the stage has nothing to sync to", func(t *testing.T) {
		r := linked(t)
		// core's build fails, so its publish never happens and the version it
		// was going to hand web is never real.
		r.WriteFile("packages/core/FAIL", "")

		res := r.Release()
		assert.NotEqual(t, 0, res.Code, "stdout:\n%s", res.Stdout)
		assert.Contains(t, res.Stdout, "no successfully updated providers, skipping scripts")
		assert.False(t, r.IsTagged("core@0.1.0"), "tags: %v", r.TagList())
		assert.True(t, r.IsTagged("web@0.1.0"),
			"a consumer with changes of its own still releases; tags: %v", r.TagList())
		assert.False(t, harness.IsCodePresent(res.Events, "W194"), "nothing is blocked: %s", res.Stdout)
		assert.NoFileExists(t, r.Path("version-ran.log"),
			"the stage's scripts and their hooks are exactly what the dead provider skips")
	})
}

// TestHooksStageOutputTruncatesAnOverlongLine: the head of the line is logged
// with a marker saying it was cut, everything up to the next newline is
// dropped rather than logged as a line of its own, and the stage's later
// output still arrives. A line that never ends at all is dropped on the flush.
func TestHooksStageOutputTruncatesAnOverlongLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script is a unix pipeline")
	}
	const marker = "[line truncated: longer than 1 MiB]"

	t.Run("the rest of the line is dropped and the stage carries on", func(t *testing.T) {
		r := singlePackageRepo(t, megabyteOfX("x")+
			"; echo ' TAIL-OF-THE-LONG-LINE'; echo 'an ordinary line after it'")
		r.Commit("feat(core): bootstrap")

		res := r.ReleaseOK()
		assert.Contains(t, res.Stdout, marker)
		assert.Contains(t, res.Stdout, "an ordinary line after it",
			"the stream recovers at the next newline")
		assert.NotContains(t, res.Stdout, "TAIL-OF-THE-LONG-LINE",
			"the tail belongs to the line that was already cut")
		assert.True(t, r.IsTagged("core@0.1.0"), "tags: %v", r.TagList())
	})

	t.Run("a line that never ends is dropped on the flush", func(t *testing.T) {
		r := singlePackageRepo(t, megabyteOfX("y"))
		r.Commit("feat(core): bootstrap")

		res := r.ReleaseOK()
		assert.Contains(t, res.Stdout, marker)
		assert.True(t, r.IsTagged("core@0.1.0"), "tags: %v", r.TagList())
	})
}

// megabyteOfX writes a megabyte and a bit of one character to standard
// output with no newline anywhere in it: a progress bar rewriting itself, a
// minified bundle, a base64 blob. The buffer behind a stage's output stream
// would otherwise grow without bound for the whole life of the command.
func megabyteOfX(char string) string {
	return "head -c 1200000 /dev/zero | tr '\\0' " + char
}

// testsHookLog is hookLog with the test frame wired in as well: the tests
// stage's own script and its two hooks, each appending its runtime name.
func testsHookLog() map[string]models.Script {
	scripts := hookLog()
	for _, name := range []string{"beforeTest", "test", "postTest"} {
		scripts[name] = models.Script{"echo $DISPAT_STAGE:$DISPAT_PACKAGE >> ../../hooks.log"}
	}
	return scripts
}

// testsHookFlow is hookFlow with the test frame referenced from its slots.
func testsHookFlow() *models.SpaceFlowConfig {
	flow := hookFlow()
	flow.Test, flow.BeforeTest, flow.PostTest = []string{"test"}, []string{"beforeTest"}, []string{"postTest"}
	return flow
}

// TestHooksTestFrameFiresBetweenBuildAndPublish: a space configuring the
// test stage runs beforeTest, test and postTest after the build frame and
// before the publish frame, in a provider's frame and a consumer's alike, and
// each reports its runtime name.
func TestHooksTestFrameFiresBetweenBuildAndPublish(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(1)
	cfg.Scripts = testsHookLog()
	cfg.Spaces = map[string]models.SpaceConfig{"libs": {Path: models.PathList{"packages"}, Flow: testsHookFlow()}}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "app", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.SeedPackage("packages", "app")
	r.Commit("feat(core)^: reach the consumer")

	r.ReleaseOK()
	assert.Equal(t, []string{
		"beforeAll", "beforeBuild", "build", "postBuild",
		"beforeTest", "test", "postTest",
		"beforePublish", "publish", "postPublish",
		"beforeAnnounce", "announce", "postAnnounce",
	}, hookSequence(t, r, "core"), "the provider's frame")
	assert.Equal(t, []string{
		"beforeAll", "beforeVersion", "version", "postVersion",
		"beforeBuild", "build", "postBuild",
		"beforeTest", "test", "postTest",
		"beforePublish", "publish", "postPublish",
		"beforeAnnounce", "announce", "postAnnounce",
	}, hookSequence(t, r, "app"), "the consumer's frame")
	assert.ElementsMatch(t, []string{"core@0.1.0", "app@0.0.1"}, r.TagList())
}

// TestHooksTestFrameCarriesExports: what the build exports reaches the tests
// stage, and what the test stage exports reaches the publish, the way a
// build's export has always reached the publish.
func TestHooksTestFrameCarriesExports(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(`echo "ARTIFACT=core-$DISPAT_NEW_VERSION.tgz" >> "$DISPAT_OUTPUT"`, 1)
	cfg.Scripts["check"] = models.Script{
		`echo "$DISPAT_STAGE $DISPAT_OUTPUT_ARTIFACT" > ../../tests.txt && echo "TESTED=$DISPAT_OUTPUT_ARTIFACT" >> "$DISPAT_OUTPUT"`}
	cfg.Scripts["publish"] = models.Script{
		`echo "$DISPAT_OUTPUT_ARTIFACT $DISPAT_OUTPUT_TESTED $DISPAT_OUTPUT_SOURCE_TESTED" > ../../publish.txt`}
	space := cfg.Spaces["libs"]
	space.Flow.Test = []string{"check"}
	cfg.Spaces["libs"] = space
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.Commit("feat(core): first release")

	r.ReleaseOK()
	assert.Equal(t, "test core-0.1.0.tgz\n", readFile(t, r, "tests.txt"), "the build's export reached the test stage")
	assert.Equal(t, "core-0.1.0.tgz core-0.1.0.tgz core:test\n", readFile(t, r, "publish.txt"),
		"both exports reached the publish, the test stage's under its own source")
}

// TestHooksTestFailureGatesThePublish: a test stage that fails fails its
// package at the test stage before anything is published or tagged, onFail
// is told so, and a consumer owed nothing but the provider's propagation is
// skipped behind it.
func TestHooksTestFailureGatesThePublish(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["check"] = models.Script{`test "$DISPAT_PACKAGE" != core`}
	cfg.Scripts["publish"] = models.Script{`echo "$DISPAT_PACKAGE" >> ../../published.log`}
	cfg.Scripts["failed"] = models.Script{`echo "$DISPAT_PACKAGE:$DISPAT_FAILED_STAGE" >> ../../failed.log`}
	space := cfg.Spaces["libs"]
	space.Flow.Test, space.Flow.OnFail = []string{"check"}, []string{"failed"}
	cfg.Spaces["libs"] = space
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "app", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.SeedPackage("packages", "app")
	r.Commit("feat(core)^: reach the consumer")

	res := r.Release()
	assert.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
	assert.Empty(t, r.TagList(), "neither package is tagged")
	assert.NoFileExists(t, r.Path("published.log"), "nothing was published")
	assert.Equal(t, "core:test\n", readFile(t, r, "failed.log"))
	assert.Contains(t, res.Stdout, `"failedStage":"test"`)
	assert.Contains(t, res.Stdout, `"code":"W194"`, "the consumer is skipped behind its provider")
}

// TestHooksVersionStageRunsUnderItsConfiguredName: a version stage written as
// flow.propagate runs, fails and is reported as propagate, its onFail hook
// included, and the same stage written as flow.version keeps the name version.
func TestHooksVersionStageRunsUnderItsConfiguredName(t *testing.T) {
	for _, row := range []struct {
		key, stage string
	}{{"version", "version"}, {"propagate", "propagate"}} {
		t.Run(row.key, func(t *testing.T) {
			r := harness.New(t)
			cfg := libsConfig(echoBuild, 1)
			cfg.Scripts["sync"] = models.Script{`echo "$DISPAT_STAGE" > ../../stage.txt && exit 1`}
			cfg.Scripts["failed"] = models.Script{`echo "$DISPAT_FAILED_STAGE" > ../../failed.txt`}
			space := cfg.Spaces["libs"]
			if row.key == "propagate" {
				space.Flow.Propagate = []string{"sync"}
			} else {
				space.Flow.Version = []string{"sync"}
			}
			space.Flow.OnFail = []string{"failed"}
			cfg.Spaces["libs"] = space
			cfg.Dependencies = []models.DependencyConfig{{Consumer: "app", Provider: "core"}}
			r.WriteConfigModel(cfg)
			r.SeedPackage("packages", "core")
			r.SeedPackage("packages", "app")
			r.Commit("feat(core)^: reach the consumer")

			res := r.Release()
			assert.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
			assert.Equal(t, row.stage+"\n", readFile(t, r, "stage.txt"))
			assert.Equal(t, row.stage+"\n", readFile(t, r, "failed.txt"))
			assert.Contains(t, res.Stdout, `"failedStage":"`+row.stage+`"`)
			assert.True(t, r.IsTagged("core@0.1.0"), "the provider is unaffected: %v", r.TagList())
		})
	}
}

// TestHooksRunTestsRunsTheScriptNotTheStage: `dispat run tests` runs the script
// named tests, as it always has, whatever a flow's test stage names.
func TestHooksRunTestsRunsTheScriptNotTheStage(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["tests"] = models.Script{`echo script >> ../../ran.log`}
	cfg.Scripts["check"] = models.Script{`echo stage >> ../../ran.log`}
	space := cfg.Spaces["libs"]
	space.Flow.Test = []string{"check"}
	cfg.Spaces["libs"] = space
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.Commit("feat(core): first release")

	r.RunScriptOK("tests", "--since", "all")
	assert.Equal(t, "script\n", readFile(t, r, "ran.log"))
}

// TestHooksFailingBeforeAllStopsTheReleaseBeforeAnyPackagePublishes: run.beforeAll gates the whole release, the
// provider a consumer waits for included: with the gate failing nothing is built, published or tagged, and with it
// passing the provider and its consumer both release. The repository's own release checks its treasury wallet so.
func TestHooksFailingBeforeAllStopsTheReleaseBeforeAnyPackagePublishes(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(markerBuild, 1)
	cfg.Scripts["publish"] = models.Script{"echo published >> ../../publish.log"}
	cfg.Scripts["gate"] = models.Script{`[ -z "${RELEASE_GATE_REQUIRED:-}" ]`}
	cfg.Run = &models.RunConfig{BeforeAll: []string{"gate"}}
	cfg.Dependencies = models.Dependencies{{Consumer: "consumer", Provider: "provider"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "provider")
	r.SeedPackage("packages", "consumer")
	r.Commit("feat(provider,consumer): first release")

	res := r.CommandEnv([]string{"RELEASE_GATE_REQUIRED=true"}, "release")
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	failure := findEvent(t, res.Events, "beforeAll hook failed, refusing to release")
	assert.Equal(t, "error", failure.Str("level"))
	assert.Zero(t, buildRuns(r), "nothing is built")
	assert.NoFileExists(t, r.Path("publish.log"), "nothing is published, the provider included")
	assert.Empty(t, r.TagList(), "nothing is tagged")

	r.ReleaseOK()
	assert.Contains(t, r.TagList(), "provider@0.1.0")
	assert.Contains(t, r.TagList(), "consumer@0.1.0")
}
