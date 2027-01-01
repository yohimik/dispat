package integration

// Goal 15: the standalone step commands. `dispat changelog`, `dispat commit`
// and `dispat autoversion` expose the pipeline's native steps to custom
// flows, and the release stage skips work they already did: a pre-written
// changelog entry is a W226 skip, a pre-created tag at the release commit a
// W223 skip. The central claim is the ordering fix the commands exist for:
// a changelog written by a stage script before the per-package commit lands
// inside the tagged tree.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestStandaloneChangelogWritesAndIsIdempotent(t *testing.T) {
	r := singlePackageRepo(t, echoBuild)
	r.Commit("feat(core): first feature")

	res := r.Command("changelog", "--package", "core")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	log := r.Path("packages", "core", "CHANGELOG.md")
	data, err := os.ReadFile(log)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(data), "## core@0.1.0 ("))
	assert.Contains(t, string(data), "first feature")
	assert.Empty(t, r.TagList(), "the changelog command releases nothing")

	// A second invocation is a W226 skip and changes nothing.
	res = r.Command("changelog", "--package", "core")
	require.Equal(t, 0, res.Code)
	assert.True(t, harness.IsCodePresentForPackage(res.Events, "W226", "core"))
	after, err := os.ReadFile(log)
	require.NoError(t, err)
	assert.Equal(t, string(data), string(after), "a repeated write is byte-identical")

	// The release finds the entry present and skips its own write: still
	// exactly one header, and the release itself proceeds normally.
	r.ReleaseOK()
	final, err := os.ReadFile(log)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(final), "## core@0.1.0 ("))
	assert.Equal(t, 1, r.TagCount("core@"))

	// An unknown package is an error; a known but unreleasing one is not.
	assert.Equal(t, 1, r.Command("changelog", "--package", "ghost").Code)
	assert.Equal(t, 0, r.Command("changelog", "--package", "core").Code, "converged package: a logged no-op")
}

func TestStandaloneStepsInsideAReleaseFlow(t *testing.T) {
	// The dogfood flow: beforePublish runs the nested `dispat changelog` and
	// `dispat commit --tag`, so the changelog lands inside the tagged commit
	// (the fix under test), and the outer run's own recorder and tagging
	// find the work done: W226 and W223, zero errors.
	r := singlePackageRepo(t, echoBuild)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["step-changelog"] = models.Script{r.DispatCommand("changelog")}
	cfg.Scripts["step-commit"] = models.Script{r.DispatCommand("commit", "--tag")}
	cfg.Spaces["libs"] = models.SpaceConfig{Path: models.PathList{"packages"}, Flow: &models.SpaceFlowConfig{
		Build: []string{"build"}, Publish: []string{"publish"},
		BeforePublish: []string{"step-changelog", "step-commit"},
	}}
	r.WriteConfigModel(cfg)
	r.Commit("feat(core): flowing feature")

	res := r.ReleaseOK()
	assert.True(t, harness.IsCodePresentForPackage(res.Events, "W226", "core"), "the recorder skipped the pre-written entry")
	assert.True(t, harness.IsCodePresent(res.Events, "W223"), "tagging skipped the pre-created tag")
	assert.Equal(t, 1, r.TagCount("core@"))

	// THE fix: the tagged tree contains the changelog entry, because the
	// stage script wrote it before the per-package commit was pinned.
	shown := r.Git("show", "core@0.1.0:packages/core/CHANGELOG.md")
	assert.Contains(t, shown, "## core@0.1.0 (")
	assert.Contains(t, shown, "flowing feature")

	// The per-package release commit carries the default message and is what
	// the tag points at.
	assert.Equal(t, "chore(release): core@0.1.0", r.Git("log", "-1", "--format=%s", "core@0.1.0^{commit}"))

	// Convergence: the next run releases nothing and creates nothing new.
	quiet := r.ReleaseOK()
	assert.Equal(t, 1, r.TagCount("core@"))
	assert.False(t, harness.IsCodePresent(quiet.Events, "W223"), "a converged run tags nothing, so it skips nothing")
}

func TestStandaloneCommitPushAndNothingToCommit(t *testing.T) {
	r := singlePackageRepo(t, echoBuild)
	r.Commit("feat(core): pushable feature")
	remote := r.AddBareRemote()
	r.Git("push", "-q", "origin", "HEAD:main")

	// A clean folder commits nothing but --tag still records the release at
	// HEAD, and --push delivers branch and tag with the configured identity.
	res := r.Command("commit", "--package", "core", "--tag", "--push", "--name", "release bot", "--email", "bot@dispat.test")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	assert.Equal(t, 1, r.TagCount("core@"))
	assert.Equal(t, "tag", r.Git("cat-file", "-t", "core@0.1.0"), "the release tag is annotated")
	assert.Equal(t, "release bot", r.Git("for-each-ref", "--format=%(taggername)", "refs/tags/core@0.1.0"))
	remoteTags := r.Git("ls-remote", "--tags", remote)
	assert.Contains(t, remoteTags, "core@0.1.0")

	// Re-running converges before any git work: the tag advanced the
	// baseline, so the package is no longer releasing and the command is a
	// clean no-op. (The W223 tag-exists skip belongs to the in-flow case,
	// where the outer run's plan predates the tag.)
	res = r.Command("commit", "--package", "core", "--tag")
	require.Equal(t, 0, res.Code)
	assert.Equal(t, 1, r.TagCount("core@"))
}

// TestStandaloneCommitTagWritesTheAliasTags: a space that publishes alias
// tags gets them from `dispat commit --tag` as from a release: the release tag
// and its alias at the same commit, both pushed.
func TestStandaloneCommitTagWritesTheAliasTags(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	space := cfg.Spaces["libs"]
	space.AliasTags = []models.AliasTagConfig{{Format: "{name}-v{major}", Moving: true}}
	cfg.Spaces["libs"] = space
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.Commit("feat(core): a feature worth an alias")
	remote := r.AddBareRemote()
	r.Git("push", "-q", "origin", "HEAD:main")

	res := r.Command("commit", "--package", "core", "--tag", "--push")
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	release := r.Git("rev-parse", "core@0.1.0^{commit}")
	assert.Equal(t, release, r.Git("rev-parse", "core-v0^{commit}"), "the alias names the release commit")
	remoteTags := r.Git("ls-remote", "--tags", remote)
	assert.Contains(t, remoteTags, "refs/tags/core@0.1.0")
	assert.Contains(t, remoteTags, "refs/tags/core-v0", "the alias is pushed with the release tag")
}

// TestStandaloneCommitStopsAtAFailedCommit: `dispat commit --tag` records the
// release on the commit it makes. When Git cannot make that commit the step
// fails naming it, and no tag is written for a commit that does not exist.
func TestStandaloneCommitStopsAtAFailedCommit(t *testing.T) {
	r := singlePackageRepo(t, echoBuild)
	r.Commit("feat(core): a feature")
	r.WriteFile("packages/core/CHANGELOG.md", "## 0.1.0\n")
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: "*commit --only *"})

	res := r.CommandEnv(fault.Env(), "commit", "--package", "core", "--tag")
	assert.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	combined := res.Stdout + res.Stderr
	assert.Contains(t, combined, "release commit failed")
	assert.Contains(t, combined, harness.GitFaultMarker)
	assert.Equal(t, 1, fault.Matches())
	assert.Zero(t, r.TagCount("core@"), "no tag names a commit that was never made")
}

func TestStandaloneCommitExportsPinWhenDispatOutputSet(t *testing.T) {
	r := singlePackageRepo(t, echoBuild)
	r.Commit("feat(core): pinned feature")
	out := r.Path("outputs.txt")

	res := r.CommandEnv([]string{"DISPAT_OUTPUT=" + out}, "commit", "--package", "core")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	head := r.Git("rev-parse", "HEAD")
	assert.Contains(t, string(data), "PACKAGE_CORE="+head,
		"the commit pin reaches the outer run through DISPAT_OUTPUT")
}

func TestStandaloneCommitFolderNarrowing(t *testing.T) {
	// Invoked from inside a package folder the command narrows to it; from
	// the root it covers every releasing package in dependency order.
	r := linkedRepo(t, "core", "app", echoBuild)
	r.Commit("feat(core,app): both change")

	res := r.CommandAt("packages/app", "commit", "--tag")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	assert.Equal(t, 1, r.TagCount("app@"), "narrowed to the invoking folder's package")
	assert.Equal(t, 0, r.TagCount("core@"))

	res = r.Command("commit", "--tag")
	require.Equal(t, 0, res.Code)
	assert.Equal(t, 1, r.TagCount("core@"), "from the root, every releasing package")
}

func TestStandaloneAutoversionReconcilesAndSyncLocks(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["mark-lock"] = models.Script{"echo locked >> ../../lock.log"}
	cfg.Spaces["libs"] = models.SpaceConfig{Path: models.PathList{"packages"}, Flow: buildPublish(),
		AutoVersion: &models.AutoVersionConfig{SyncLock: []string{"mark-lock"}}}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "web", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.WriteFile("packages/core/package.json", `{"name": "core", "version": "0.0.0"}`)
	r.SeedPackage("packages", "web")
	r.WriteFile("packages/web/package.json", `{"name": "web", "version": "0.0.0", "dependencies": {"core": "^0.0.0"}}`)
	r.Commit("feat(core,web): bootstrap")

	res := r.Command("autoversion")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	web, err := os.ReadFile(r.Path("packages", "web", "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(web), `"core": "^0.1.0"`, "the range reconciled to the planned version")
	assert.Contains(t, string(web), `"version": "0.1.0"`, "the own version advanced")
	lock, err := os.ReadFile(r.Path("lock.log"))
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(string(lock), "locked"), "syncLock ran once per changed package")

	// Idempotence: nothing left to rewrite, no syncLock re-run.
	res = r.Command("autoversion")
	require.Equal(t, 0, res.Code)
	lock, err = os.ReadFile(r.Path("lock.log"))
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(string(lock), "locked"), "unchanged manifests regenerate nothing")
	assert.Empty(t, r.TagList(), "autoversion releases nothing")
}

func TestStandaloneChangelogOverrideFlags(t *testing.T) {
	// Every config value the command consumes is also a flag overriding it
	// for the invocation.
	r := singlePackageRepo(t, echoBuild)
	r.Commit("feat(core): flagged feature")
	// The heading is dated by the invocation; a fixed year fails every January.
	before := time.Now().UTC()
	res := r.Command("changelog", "--package", "core", "--file", "HISTORY.md",
		"--file-title", "# History", "--date-format", "2006", "--release-name", "${DISPAT_TAG} shipped")
	after := time.Now().UTC()
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	data, err := os.ReadFile(r.Path("packages", "core", "HISTORY.md"))
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(data), "# History\n"))
	s := string(data)
	headingBefore := "## core@0.1.0 (" + before.Format("2006") + ")"
	headingAfter := "## core@0.1.0 (" + after.Format("2006") + ")"
	assert.True(t, strings.Contains(s, headingBefore) || strings.Contains(s, headingAfter),
		"the overridden date layout applies:\n%s", s)
	assert.Contains(t, string(data), "### core@0.1.0 shipped", "the flagged release name is interpolated")
	assert.NoFileExists(t, r.Path("packages", "core", "CHANGELOG.md"))
}

func TestStandaloneAutoversionPolicyFlags(t *testing.T) {
	// Policy flags override the space's block for the invocation, and force
	// the defaults onto a space that has no block at all.
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1) // no autoVersion block on the space
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "web", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.WriteFile("packages/core/package.json", `{"name": "core", "version": "0.0.0"}`)
	r.SeedPackage("packages", "web")
	r.WriteFile("packages/web/package.json", `{"name": "web", "version": "0.0.0", "dependencies": {"core": "^0.0.0"}}`)
	r.Commit("feat(core,web): bootstrap")

	// Without flags, the no-block space reconciles nothing.
	res := r.Command("autoversion")
	require.Equal(t, 0, res.Code)
	web, err := os.ReadFile(r.Path("packages", "web", "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(web), `"core": "^0.0.0"`, "no policy, no rewrite")

	// A policy flag forces the defaults plus the override: tilde ranges,
	// no own-version write.
	res = r.Command("autoversion", "--range", "tilde", "--write-version=false", "--sync-lock=false")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	web, err = os.ReadFile(r.Path("packages", "web", "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(web), `"core": "~0.1.0"`, "the overridden range policy applies")
	assert.Contains(t, string(web), `"version": "0.0.0"`, "own-version write disabled by flag")

	// --manifests is the one policy flag with a closed set of values, so it is
	// also the one that can be misspelled. Both spellings are accepted and
	// anything else is a usage error, checked after the config loads.
	for _, value := range []string{"root", "all"} {
		res = r.Command("autoversion", "--manifests", value, "--sync-lock=false")
		assert.Equal(t, 0, res.Code, "--manifests %s: stderr:\n%s", value, res.Stderr)
	}
	res = r.Command("autoversion", "--manifests", "several")
	assert.Equal(t, 2, res.Code, "an unknown --manifests value is a usage error")
}

func TestStandaloneCommitMessageAndIncludeFlags(t *testing.T) {
	r := singlePackageRepo(t, echoBuild)
	r.WriteFile("shared.lock", "regenerated\n")
	r.Commit("feat(core): flagged commit")
	r.WriteFile("shared.lock", "regenerated again\n") // dirty include path
	r.WriteFile("packages/core/generated.txt", "artifact\n")

	res := r.Command("commit", "--package", "core", "--message-format", "release: {packages} at {tags}", "--include", "shared.lock")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	assert.Equal(t, "release: core at core@0.1.0", r.Git("log", "-1", "--format=%s"))
	shown := r.Git("show", "--stat", "--format=", "HEAD")
	assert.Contains(t, shown, "shared.lock", "the include path is staged alongside the folder")
	assert.Contains(t, shown, "generated.txt")
}

func TestStandaloneChangelogRespectsDisabledConfig(t *testing.T) {
	r := singlePackageRepo(t, echoBuild)
	cfg := libsConfig(echoBuild, 1)
	cfg.Changelog = &models.ChangelogConfig{Enabled: models.Bool(false)}
	r.WriteConfigModel(cfg)
	r.Commit("feat(core): quiet feature")
	res := r.Command("changelog", "--package", "core")
	require.Equal(t, 0, res.Code, "a disabled changelog is a clean no-op")
	assert.NoFileExists(t, r.Path("packages", "core", "CHANGELOG.md"))
}

func TestStandaloneAutoversionFlagOverridesExistingBlock(t *testing.T) {
	// A flag override starts from the space's own block, replacing only the
	// flagged field: the block's writeVersion stays in force while the range
	// policy changes for the invocation.
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Spaces["libs"] = models.SpaceConfig{Path: models.PathList{"packages"}, Flow: buildPublish(),
		AutoVersion: &models.AutoVersionConfig{}}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "web", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.WriteFile("packages/core/package.json", `{"name": "core", "version": "0.0.0"}`)
	r.SeedPackage("packages", "web")
	r.WriteFile("packages/web/package.json", `{"name": "web", "version": "0.0.0", "dependencies": {"core": "^0.0.0"}}`)
	r.Commit("feat(core,web): bootstrap")

	res := r.Command("autoversion", "--range", "exact", "--sync-lock=false")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	web, err := os.ReadFile(r.Path("packages", "web", "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(web), `"core": "0.1.0"`, "exact range from the flag")
	assert.Contains(t, string(web), `"version": "0.1.0"`, "the block's writeVersion default still applies")
}

func TestStandaloneCommitPushWithoutRemoteFails(t *testing.T) {
	r := singlePackageRepo(t, echoBuild)
	r.Commit("feat(core): unpushable")
	res := r.Command("commit", "--package", "core", "--tag", "--push")
	assert.Equal(t, 1, res.Code, "pushing without a remote fails loudly")
	assert.Equal(t, 1, r.TagCount("core@"), "the local work before the push still happened")
}

// TestStandaloneCommitTagRefusesAProviderAtItsConsumersCommit is SPEC 19.3's
// E201 for a hand-built pipeline: the consumer proceeded at the commit its
// provider failed on (vector 80d), and `dispat commit --tag` for the provider
// alone would tag it where the consumer's tag already sits, where ancestry
// could never tell that the consumer came first. It is refused before any
// commit or tag, and covering the consumer too tags both. A nested invocation
// inside a run that releases both is left to that run, which asked the
// question of its whole selection before anything ran.
func TestStandaloneCommitTagRefusesAProviderAtItsConsumersCommit(t *testing.T) {
	t.Run("the provider alone is refused", func(t *testing.T) {
		r := admissionProceeded(t, admissionShape{})
		head := r.Git("rev-parse", "HEAD")
		refused := r.Command("commit", "--tag", "--package", "core")
		require.Equal(t, 1, refused.Code, "stdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
		report := admissionEvent(refused.Events, "E201", "cli")
		require.NotNil(t, report, "E201 names the consumer; stdout:\n%s", refused.Stdout)
		assert.Equal(t, "core", report.Str("provider"))
		assert.Equal(t, "commit and tag cli in the same invocation (--package core,cli), or tag core after a new commit",
			report.Str("remedy"))
		assert.Zero(t, r.TagCount("core@0.2.0"), "tags: %v", r.TagList())
		assert.Equal(t, head, r.Git("rev-parse", "HEAD"), "nothing was committed")

		both := r.Command("commit", "--tag", "--package", "core,cli")
		require.Equal(t, 0, both.Code, "stdout:\n%s\nstderr:\n%s", both.Stdout, both.Stderr)
		assert.Equal(t, 1, r.TagCount("core@0.2.0"), "tags: %v", r.TagList())
		assert.Equal(t, 1, r.TagCount("cli@0.2.1"), "tags: %v", r.TagList())
	})

	t.Run("a nested invocation follows its run", func(t *testing.T) {
		bin, _ := harness.Build(t)
		r := admissionProceeded(t, admissionShape{}, func(cfg *models.File) {
			cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true),
				Name: "admission-test", Email: "admission@example.com"}
			publish := cfg.Scripts["core-publish"]
			cfg.Scripts["core-publish"] = append(publish, bin+" commit --tag")
		})
		res := r.CommandEnv([]string{admissionProviderOK + "=1"}, "release")
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.False(t, harness.IsCodePresent(res.Events, "E201"), "stdout:\n%s", res.Stdout)
		assert.Equal(t, 1, r.TagCount("core@0.2.0"), "tags: %v", r.TagList())
		assert.Equal(t, 1, r.TagCount("cli@0.2.1"), "tags: %v", r.TagList())
		assertAdmissionSettled(t, r)
	})
}

// TestStandaloneGithubPublishesFromAStageScript: the github step command in
// an announce stage. The build stage exports DISPAT_EXPORT_GITHUB with the
// files to attach; the announce script runs `dispat github`, which reads
// that export out of its own environment (the stage handed it over), creates
// the release for the one package DISPAT_PACKAGE names, and attaches the
// files. This is the flow the command exists for: the release goes out from
// the flow's own stage rather than at the end of the run.
func TestStandaloneGithubPublishesFromAStageScript(t *testing.T) {
	type upload struct{ name, body string }
	type ghRelease struct {
		TagName string `json:"tag_name"`
		Body    string `json:"body"`
	}
	var mu sync.Mutex
	var uploads []upload
	var created [][]byte
	// Created tags are remembered, exactly as githubFake remembers them: the
	// wired step and the run's recorder both cover this release, and the
	// second of them must find it already there (W224) the way it would on
	// GitHub, with the uploaded assets listed so the reconcile pass sees them.
	published := map[string]bool{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if _, tag, isLookup := strings.Cut(req.URL.Path, "/releases/tags/"); isLookup && req.Method == http.MethodGet {
			if decoded, err := url.PathUnescape(tag); err == nil {
				tag = decoded
			}
			if !published[tag] {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			assets := make([]string, 0, len(uploads))
			for _, u := range uploads {
				assets = append(assets, `{"name": "`+u.name+`", "state": "uploaded"}`)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"upload_url": "` + srv.URL + `/uploads{?name,label}", "assets": [` +
				strings.Join(assets, ", ") + `]}`))
			return
		}
		switch {
		case req.Method == http.MethodGet:
			w.WriteHeader(http.StatusOK)
		case req.URL.Path == "/uploads":
			body, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			uploads = append(uploads, upload{name: req.URL.Query().Get("name"), body: string(body)})
			w.WriteHeader(http.StatusCreated)
		default:
			data, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			created = append(created, data)
			var release ghRelease
			if json.Unmarshal(data, &release) == nil && release.TagName != "" {
				published[release.TagName] = true
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"upload_url": "` + srv.URL + `/uploads{?name,label}"}`))
		}
	}))
	defer srv.Close()

	r := harness.New(t)
	cfg := harness.BaseFile(1)
	cfg.Scripts = map[string]models.Script{
		"build": {`echo binary-bytes > app.bin` +
			` && echo "DISPAT_EXPORT_GITHUB=$PWD/app.bin" >> "$DISPAT_OUTPUT"`},
		"publish": {"echo publishing"},
		// Rendered through DispatCommand so the stage runs the binary under
		// test: a bare `dispat` resolves through the caller's PATH, which in
		// CI is the workflow's bootstrap driver rather than this build.
		"announce": {r.DispatCommand("github")},
	}
	cfg.Spaces = map[string]models.SpaceConfig{"libs": {Path: models.PathList{"packages"}, Flow: &models.SpaceFlowConfig{
		Build: []string{"build"}, Publish: []string{"publish"}, Announce: []string{"announce"}}}}
	// The run's own recorder stays off, so every release seen here came from
	// the step command inside the stage.
	cfg.GitHub = &models.GitHubConfig{
		Enabled: models.Bool(false), Owner: "acme", Repo: "mono",
		APIURL: srv.URL, TokenEnv: "DISPAT_IT_TOKEN",
	}
	cfg.Packages = map[string]models.PackageConfig{
		"core": {GitHub: &models.GitHubConfig{Enabled: models.Bool(true)}},
	}
	r.WriteConfigModel(cfg)
	t.Setenv("DISPAT_IT_TOKEN", "tkn")
	r.SeedPackage("packages", "core")
	r.SeedPackage("packages", "utils")
	r.Commit("feat(core,utils): first release of both")

	r.ReleaseOK()

	releases := decodeAll[ghRelease](t, created)
	require.Len(t, releases, 1, "only the package whose policy is enabled is released")
	assert.Equal(t, "core@0.1.0", releases[0].TagName)
	assert.Contains(t, releases[0].Body, "### Features")
	assert.Contains(t, releases[0].Body, "first release of both")
	require.Len(t, uploads, 1, "the export named one file to attach")
	assert.Equal(t, "app.bin", uploads[0].name)
	assert.Equal(t, "binary-bytes\n", uploads[0].body)
}

// TestStandaloneGithubSelection: the github command selects packages exactly
// like the other step commands — an unknown term is an error, a package the
// plan is not releasing is a logged no-op — and without an opt-in it
// publishes nothing at all, the same rule the run's recorder follows.
func TestStandaloneGithubSelection(t *testing.T) {
	srv, bodies := githubFake(t)

	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.GitHub = &models.GitHubConfig{
		Enabled: models.Bool(true), Owner: "acme", Repo: "mono",
		APIURL: srv.URL, TokenEnv: "DISPAT_IT_TOKEN",
	}
	r.WriteConfigModel(cfg)
	t.Setenv("DISPAT_IT_TOKEN", "tkn")
	r.SeedPackage("packages", "core")
	r.SeedPackage("packages", "quiet")
	r.Commit("feat(core): only core has work")

	// No export and no allPackages: nothing has opted in, so nothing is
	// published, and that is a success rather than an error.
	res := r.Command("github", "--package", "core")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	assert.Empty(t, bodies(), "without an opt-in the command publishes nothing")

	// The export in the caller's own environment is the opt-in.
	res = r.CommandEnv([]string{"DISPAT_EXPORT_GITHUB="}, "github", "--package", "core")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	assert.Len(t, bodies(), 1, "the exported opt-in publishes the release")

	// A package the plan is not releasing is a logged no-op, not a failure.
	res = r.CommandEnv([]string{"DISPAT_EXPORT_GITHUB="}, "github", "--package", "quiet")
	assert.Equal(t, 0, res.Code)
	assert.Len(t, bodies(), 1)
	assert.Contains(t, res.Stdout, "outside the window, nothing to do")

	// An unknown term is an error, and a positional argument a usage error.
	assert.Equal(t, 1, r.Command("github", "--package", "ghost").Code)
	assert.Equal(t, 2, r.Command("github", "core").Code)
}

// TestStandaloneGithubFailures: the github step's error paths. A release on a
// channel the policy does not record on publishes nothing and says so; a
// package whose token cannot be resolved is a logged record failure rather
// than a quiet nothing, because a step the flow asked for must not pass
// unnoticed when it could not run; and an API that rejects the up-front
// verification fails before any release is created. Each failure is E222 and
// exits 0 by default; --ignore-errors=false makes it exit 1.
func TestStandaloneGithubFailures(t *testing.T) {
	t.Run("a channel that records nothing", func(t *testing.T) {
		srv, bodies := githubFake(t)
		r := harness.New(t)
		cfg := libsConfig(echoBuild, 1)
		cfg.GitHub = &models.GitHubConfig{
			Enabled: models.Bool(true), AllPackages: models.Bool(true), Channels: []string{"stable"},
			Owner: "acme", Repo: "mono", APIURL: srv.URL, TokenEnv: "DISPAT_IT_TOKEN",
		}
		r.WriteConfigModel(cfg)
		t.Setenv("DISPAT_IT_TOKEN", "tkn")
		r.SeedPackage("packages", "core")
		r.Commit("feat(core)%beta: a beta")

		res := r.Command("github", "--package", "core")
		assert.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
		assert.Empty(t, bodies(), "a policy recording on the stable line alone holds the beta back here too")
		assert.Contains(t, res.Stdout, "the release's channel is not in github.channels",
			"the skip states its reason")
	})

	t.Run("no token", func(t *testing.T) {
		srv, bodies := githubFake(t)
		r := harness.New(t)
		cfg := libsConfig(echoBuild, 1)
		cfg.GitHub = &models.GitHubConfig{
			Enabled: models.Bool(true), AllPackages: models.Bool(true),
			Owner: "acme", Repo: "mono", APIURL: srv.URL, TokenEnv: "DISPAT_IT_MISSING_TOKEN",
		}
		r.WriteConfigModel(cfg)
		r.SeedPackage("packages", "core")
		r.Commit("feat(core): first release")

		res := r.Command("github", "--package", "core")
		assert.Equal(t, 0, res.Code, "stdout:\n%s", res.Stdout)
		assert.True(t, harness.IsCodePresentForPackage(res.Events, "E222", "core"),
			"an unresolvable target is a record failure, stdout:\n%s", res.Stdout)
		res = r.Command("github", "--package", "core", "--ignore-errors=false")
		assert.Equal(t, 1, res.Code, "an unresolvable target fails the step it was asked for")
		assert.Contains(t, res.Stdout+res.Stderr, "DISPAT_IT_MISSING_TOKEN")
		assert.Empty(t, bodies())
	})

	t.Run("verification refused", func(t *testing.T) {
		var created int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Method == http.MethodPost {
				created++
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
		}))
		defer srv.Close()

		r := harness.New(t)
		cfg := libsConfig(echoBuild, 1)
		cfg.GitHub = &models.GitHubConfig{
			Enabled: models.Bool(true), AllPackages: models.Bool(true),
			Owner: "acme", Repo: "mono", APIURL: srv.URL, TokenEnv: "DISPAT_IT_TOKEN",
		}
		r.WriteConfigModel(cfg)
		t.Setenv("DISPAT_IT_TOKEN", "wrong")
		r.SeedPackage("packages", "core")
		r.Commit("feat(core): first release")

		res := r.Command("github", "--package", "core", "--ignore-errors=false")
		assert.Equal(t, 1, res.Code)
		assert.Contains(t, res.Stdout+res.Stderr, "github verification failed")
		assert.Zero(t, created, "verification fails before any release is created")
	})

	t.Run("the api rejects the creation", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			switch {
			case githubTagProbe(w, req, nil):
			case req.Method == http.MethodGet:
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Validation Failed"}`))
			}
		}))
		defer srv.Close()

		r := harness.New(t)
		cfg := libsConfig(echoBuild, 1)
		cfg.GitHub = &models.GitHubConfig{
			Enabled: models.Bool(true), AllPackages: models.Bool(true),
			Owner: "acme", Repo: "mono", APIURL: srv.URL, TokenEnv: "DISPAT_IT_TOKEN",
		}
		r.WriteConfigModel(cfg)
		t.Setenv("DISPAT_IT_TOKEN", "tkn")
		r.SeedPackage("packages", "core")
		r.Commit("feat(core): first release")

		res := r.Command("github", "--package", "core", "--ignore-errors=false")
		assert.Equal(t, 1, res.Code)
		assert.Contains(t, res.Stdout+res.Stderr, "github release failed")
	})
}

// TestStandaloneStepsTakeTheWindowFlags: the step commands cover packages the
// way `dispat run` does, so --since, --consumers and --on-error mean here what
// they mean there.
//
// The pitfall this pins is the one every flow meets sooner or later: a step
// command plans afresh every time, so once `dispat commit --tag` has tagged a
// package the recomputed plan no longer releases it, and the next step over
// the same package covers nothing at all. --since all is what puts it back on
// the table.
func TestStandaloneStepsTakeTheWindowFlags(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 2)
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "web", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.Commit("chore: set the repository up")
	r.SeedPackage("packages", "core")
	r.SeedPackage("packages", "web")
	r.Commit("feat(core,web): bootstrap")

	// --since picks the window: what the last commit addressed.
	res := r.Command("changelog", "--since", "HEAD~1")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	assert.FileExists(t, r.Path("packages", "core", "CHANGELOG.md"))
	assert.FileExists(t, r.Path("packages", "web", "CHANGELOG.md"))

	// --consumers reaches web from core.
	r.Remove("packages/web/CHANGELOG.md")
	res = r.Command("changelog", "--package", "core", "--consumers")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	assert.FileExists(t, r.Path("packages", "web", "CHANGELOG.md"), "the consumer was pulled in")

	// --on-error parses and is validated on every sweeping command.
	assert.Equal(t, 0, r.Command("changelog", "--on-error", "continue").Code)
	assert.Equal(t, 2, r.Command("changelog", "--on-error", "explode").Code)

	// The pitfall: commit --tag, and the package stops being on the window.
	res = r.Command("commit", "--package", "core", "--tag")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	require.True(t, r.IsTagged("core@0.1.0"), "tags: %v", r.TagList())

	res = r.Command("autoversion", "--package", "core")
	require.Equal(t, 0, res.Code, "a package with nothing pending is a no-op, not a failure")
	assert.Contains(t, res.Stdout, "outside the window, nothing to do")

	res = r.Command("autoversion", "--package", "core", "--since", "all")
	require.Equal(t, 0, res.Code, "stderr:\n%s", res.Stderr)
	assert.NotContains(t, res.Stdout, "outside the window",
		"--since all puts the released package back on the table")
}

// TestStandaloneCommitTagName: `--tag-name` names the annotated tag instead of
// computing it, which is what a step command running inside a release stage
// needs. It plans a second time, and a version shared by a fixed versioning
// group moves under it as soon as an earlier member of the same run tags;
// passing the outer run's $DISPAT_TAG keeps the two in agreement.
func TestStandaloneCommitTagName(t *testing.T) {
	repo := func(t *testing.T) *harness.Repo {
		t.Helper()
		r := harness.New(t)
		cfg := libsConfig(echoBuild, 1)
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true)}
		r.WriteConfigModel(cfg)
		r.SeedPackage("packages", "core")
		r.SeedPackage("packages", "app")
		r.Commit("feat(core,app): both change")
		return r
	}

	t.Run("names the tag and the commit", func(t *testing.T) {
		r := repo(t)
		// Something to stage, so the release commit is real and its message
		// can be read back.
		r.WriteFile("packages/core/CHANGELOG.md", "# Changelog\n")

		res := r.Command("commit", "--package", "core", "--tag", "--tag-name", "core@0.5.0")
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.True(t, r.IsTagged("core@0.5.0"), "the named tag is created; tags: %v", r.TagList())
		assert.False(t, r.IsTagged("core@0.1.0"), "the computed tag is not")
		assert.Contains(t, r.Git("log", "-1", "--format=%s"), "core@0.5.0",
			"the release commit message carries the named tag too")
	})

	t.Run("refuses to name one tag for several packages", func(t *testing.T) {
		r := repo(t)
		res := r.Command("commit", "--tag", "--tag-name", "whatever@1.0.0")
		require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
		assert.Contains(t, res.Stdout, "--tag-name names one tag")
		assert.False(t, r.IsTagged("whatever@1.0.0"), "nothing is written on refusal")
		assert.Equal(t, 0, r.TagCount("core@"), "the refusal comes before any git work")
	})

	t.Run("without it the tag is computed as before", func(t *testing.T) {
		r := repo(t)
		res := r.Command("commit", "--package", "core", "--tag")
		require.Equal(t, 0, res.Code, "stdout:\n%s", res.Stdout)
		assert.True(t, r.IsTagged("core@0.1.0"), "tags: %v", r.TagList())
	})
}

// TestStandaloneStepCommandsSummariseForAPerson: the step commands are run by
// hand as often as by CI, and a run whose log format is the readable one
// prints its tally on standard output rather than logging it as a JSON line
// nobody asked for. The counts are the same either way; only where they go
// differs.
func TestStandaloneStepCommandsSummariseForAPerson(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"the writer sweep": {
			args: []string{"autowriter", "--set-version", "{version}", "--since", "all"},
			want: "applied",
		},
		"the replacer sweep": {
			args: []string{"autoreplacer", "--replace", "core: pinned=>core: {version}",
				"--files", "README.md", "--since", "all"},
			want: "occurrence(s)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := prettyStepRepo(t)
			res := r.Command(tc.args...)
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.Contains(t, res.Stdout, "package(s):", "the tally is printed, not logged")
			assert.Contains(t, res.Stdout, tc.want)
			// A version the sweep wrote is an applied edit: the summary must
			// not say "0 applied" beside the manifests it changed.
			assert.NotContains(t, res.Stdout, " 0 applied", "stdout:\n%s", res.Stdout)
			assert.Empty(t, res.Events, "a pretty run logs no JSON lines at all")
		})
	}
}

// prettyStepRepo is a workspace whose configured log format is the pretty
// one a person reads, which is what makes the step commands print a summary
// instead of logging one.
func prettyStepRepo(t *testing.T) *harness.Repo {
	t.Helper()
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.LogFormat = "pretty"
	cfg.Spaces["libs"] = autoVersionSpace(&models.AutoVersionConfig{Enabled: models.Bool(true)})
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "web", Provider: "core"}}
	r.WriteConfigModel(cfg)
	r.SeedPackage("packages", "core")
	r.SeedPackage("packages", "web")
	r.WriteFile("packages/core/package.json", `{"name": "@acme/core", "version": "0.0.0"}`)
	r.WriteFile("packages/web/package.json",
		`{"name": "@acme/web", "version": "0.0.0", "dependencies": {"@acme/core": "workspace:*"}}`)
	r.WriteFile("packages/web/README.md", "core: pinned\n")
	r.Commit("feat(core,web): bootstrap")
	return r
}
