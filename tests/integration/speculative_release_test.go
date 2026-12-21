//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 60, continued: speculative version frames (SPEC 19.2a). A consumer
// whose only reason to release is a changed provider, under a `build` or
// `none` relation, versions and builds over the provider's planned version
// while the provider publishes, because the provider's failure blocks it
// anyway. Its publication still follows the provider's record. What is proven
// here is the order on success, and that every way the provider can fail
// leaves nothing of the consumer published, recorded or pushed, while a
// consumer with a cause of its own and the `publish` relation keep waiting.
//
// The order is gated, not slept: the provider's publish waits for a file the
// consumer's build creates, so "the consumer built while the provider
// published" is something the run did or could not do. Under a graph that
// holds the consumer's version frame behind the provider's record the gate
// times out and the timeline assertions fail.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// speculationRig is the fixture: `core` in a space of its own, whose relation
// is the one under test, and its consumers `cli` and `ui` in a space that
// reconciles manifests natively, so each consumer's version frame picks up
// `core`'s version. `docs` sits beside them with nothing to do with `core`.
type speculationRig struct {
	repo     *harness.Repo
	remote   string
	registry string
	failFile string
}

type speculationOptions struct {
	relation *models.StageRelation
	commit   *models.CommitConfig
	// gate names the consumer whose build start core's publish waits for.
	gate           string
	revertOnFail   bool
	appsVersioning string
	// uncertain makes core's publish fail in a way adoption cannot settle
	// (E228): the destination may still complete the request.
	uncertain bool
	// consumerBuild runs in the consumers' build after it opened the gate.
	consumerBuild string
}

const speculationGateIterations = "200"

func speculationGateWait(path string) string {
	return "i=0; while [ ! -f " + harness.ShQuote(path) + " ] && [ $i -lt " + speculationGateIterations +
		" ]; do sleep 0.05; i=$((i+1)); done"
}

func newSpeculationRig(t *testing.T, opts speculationOptions) *speculationRig {
	t.Helper()
	r := harness.New(t)
	dir := t.TempDir()
	rig := &speculationRig{repo: r, registry: filepath.Join(dir, "registry"), failFile: filepath.Join(dir, "fail-core")}
	rig.remote = r.AddBareRemote()
	registry := harness.ShQuote(rig.registry)
	upload := `printf '%s\n' "$DISPAT_PACKAGE@$DISPAT_NEW_VERSION" >> ` + registry
	// core's failure is its beforePublish gate: a verified failure before any
	// request reaches the destination, so the run goes on to settle its
	// consumers rather than stopping on an unknown outcome.
	coreGate := "if [ -f " + harness.ShQuote(rig.failFile) + " ]; then exit 1; fi"
	if opts.gate != "" {
		coreGate = speculationGateWait(filepath.Join(dir, "built-"+opts.gate)) + "; " + coreGate
	}
	corePublish := upload
	if opts.uncertain {
		corePublish = "exit 7"
	}
	consumerBuild := "touch " + harness.ShQuote(dir) + `/built-"$DISPAT_PACKAGE"`
	if opts.consumerBuild != "" {
		consumerBuild += "; " + opts.consumerBuild
	}
	cfg := harness.BaseFile(4)
	cfg.Scripts = map[string]models.Script{
		"core-build": {r.TsmarkScript("timeline.log", "core-build", 200*time.Millisecond)},
		"core-gate": {r.TsmarkCommandScript(harness.TsmarkCommandOptions{
			LogFile: "timeline.log", Label: "core-prepublish", Sleep: 100 * time.Millisecond, Command: coreGate})},
		"core-publish": {r.TsmarkCommandScript(harness.TsmarkCommandOptions{
			LogFile: "timeline.log", Label: "core-publish", Sleep: 200 * time.Millisecond, Command: corePublish})},
		"app-build": {r.TsmarkCommandScript(harness.TsmarkCommandOptions{
			LogFile: "timeline.log", Label: "$DISPAT_PACKAGE-build", Sleep: 300 * time.Millisecond,
			Command: consumerBuild})},
		"app-publish": {upload, r.TsmarkScript("timeline.log", "$DISPAT_PACKAGE-publish", 0)},
		"verify":      {"exit 3"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"core": {Path: models.PathList{"packages/core"}, IsBuildWaitingPublish: opts.relation,
			Flow: &models.SpaceFlowConfig{Build: []string{"core-build"}, BeforePublish: []string{"core-gate"},
				Publish: []string{"core-publish"}}},
		"apps": {Path: models.PathList{"packages/apps"}, Versioning: opts.appsVersioning,
			RevertOnFail: models.Bool(opts.revertOnFail),
			AutoVersion:  &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow:         &models.SpaceFlowConfig{Build: []string{"app-build"}, Publish: []string{"app-publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{
		{Consumer: "cli", Provider: "core"}, {Consumer: "ui", Provider: "core"},
	}
	cfg.Commit = opts.commit
	if opts.uncertain {
		cfg.Publish = &models.PublishConfig{AdoptPublished: &models.AdoptPublishedConfig{Verify: []string{"verify"}}}
	}
	r.WriteConfigModel(cfg)
	r.WriteFile("packages/core/core/package.json", `{"name": "@acme/core", "version": "0.0.0"}`)
	for _, name := range []string{"cli", "ui"} {
		r.WriteFile("packages/apps/"+name+"/package.json", `{"name": "@acme/`+name+
			`", "version": "0.0.0", "dependencies": {"@acme/core": "workspace:*"}}`)
	}
	r.WriteFile("packages/apps/docs/package.json", `{"name": "@acme/docs", "version": "0.0.0"}`)
	r.Commit("chore: lay out the workspace")
	r.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	return rig
}

// change commits one edit inside a package's folder under message.
func (s *speculationRig) change(space, name, message string) {
	s.repo.WriteFile(filepath.Join("packages", space, name, "change.txt"), message+"\n")
	s.repo.Commit(message)
}

func (s *speculationRig) uploads(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(s.registry)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(data)
}

func (s *speculationRig) manifest(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(s.repo.Path("packages", "apps", name, "package.json"))
	require.NoError(t, err)
	return string(data)
}

// blockedReason is the reason the W194 line gave for one package.
func blockedReason(events []harness.Event, pkg string) string {
	for _, event := range events {
		if event.Code() == "W194" && event.Package() == pkg {
			return event.Str("reason")
		}
	}
	return ""
}

// TestReleaseSpeculativeConsumerBuildsBeforeProviderPublishes: a consumer in
// the plan only through the provider's propagation builds while the provider
// publishes, publishes after the provider's record, and names the version
// the provider published.
func TestReleaseSpeculativeConsumerBuildsBeforeProviderPublishes(t *testing.T) {
	for name, relation := range map[string]*models.StageRelation{
		"build": models.StageRelationOf(false),
		"none":  {Build: models.StageWaitNone},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newSpeculationRig(t, speculationOptions{relation: relation, gate: "cli",
				commit: &models.CommitConfig{Push: true}})
			rig.change("core", "core", "feat(core)^: the consumers follow the provider")
			rig.repo.ReleaseOK()

			tl := rig.repo.Timeline("timeline.log")
			corePrepublish := harness.Find(t, tl, "core-prepublish")
			corePublish := harness.Find(t, tl, "core-publish")
			for _, consumer := range []string{"cli", "ui"} {
				build := harness.Find(t, tl, consumer+"-build")
				assert.Truef(t, build.Start.Before(corePrepublish.End),
					"%s built at %s, after core's publication frame had passed its gate at %s",
					consumer, build.Start, corePrepublish.End)
				harness.AssertSequential(t, corePublish, harness.Find(t, tl, consumer+"-publish"))
				assert.Contains(t, rig.manifest(t, consumer), `"@acme/core": "^0.1.0"`)
			}
			for _, tag := range []string{"core@0.1.0", "cli@", "ui@"} {
				assert.Contains(t, remoteRefs(t, rig.repo, rig.remote), "refs/tags/"+tagPrefixRef(t, rig, tag))
			}
		})
	}
}

// tagPrefixRef resolves a tag prefix to the one tag carrying it.
func tagPrefixRef(t *testing.T, rig *speculationRig, prefix string) string {
	t.Helper()
	for _, tag := range rig.repo.TagList() {
		if strings.HasPrefix(tag, prefix) {
			return tag
		}
	}
	t.Fatalf("no tag starts with %s: %v", prefix, rig.repo.TagList())
	return ""
}

// TestReleaseSpeculativeConsumerBlockedWhenProviderPublishFails: the provider
// fails after both consumers built over its planned version. Each consumer is
// blocked with W194 saying its build was speculative; nothing of it is
// uploaded, tagged or pushed; the pushed release commit of an unrelated
// package carries none of its manifest edits; its folder is restored; and the
// next run releases everything at the planned versions.
func TestReleaseSpeculativeConsumerBlockedWhenProviderPublishFails(t *testing.T) {
	for name, opts := range map[string]speculationOptions{
		"release commit":              {commit: &models.CommitConfig{Enabled: models.Bool(true), Push: true}},
		"tags only with revertOnFail": {commit: &models.CommitConfig{Push: true}, revertOnFail: true},
	} {
		t.Run(name, func(t *testing.T) {
			opts.relation, opts.gate = models.StageRelationOf(false), "cli"
			rig := newSpeculationRig(t, opts)
			rig.change("apps", "docs", "fix(docs): an unrelated correction")
			rig.change("core", "core", "feat(core)^: the consumers follow the provider")
			require.NoError(t, os.WriteFile(rig.failFile, nil, 0o644))

			res := rig.repo.Release()
			require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
			for _, consumer := range []string{"cli", "ui"} {
				assert.Contains(t, blockedReason(res.Events, consumer), "had already built over core's planned version",
					"stdout:\n%s", res.Stdout)
				assert.NotContains(t, rig.uploads(t), consumer+"@", "nothing of the consumer is published")
				assert.Zero(t, rig.repo.TagCount(consumer+"@"))
				assert.Contains(t, rig.manifest(t, consumer), `"@acme/core": "workspace:*"`,
					"the speculative manifest edit is restored")
				pushed := bareGit(t, rig.remote, "show", "refs/heads/"+harness.DefaultBranch+
					":packages/apps/"+consumer+"/package.json")
				assert.Contains(t, pushed, `"@acme/core": "workspace:*"`, "no pushed commit carries the edit")
			}
			harness.Find(t, rig.repo.Timeline("timeline.log"), "cli-build")
			assert.Contains(t, remoteRefs(t, rig.repo, rig.remote), "refs/tags/"+tagPrefixRef(t, rig, "docs@"),
				"an independent package still ships")
			assert.Zero(t, rig.repo.TagCount("core@"))

			require.NoError(t, os.Remove(rig.failFile))
			retry := rig.repo.Release()
			require.Zero(t, retry.Code, "stdout:\n%s", retry.Stdout)
			for _, consumer := range []string{"cli", "ui"} {
				assert.Equal(t, 1, strings.Count(rig.uploads(t), consumer+"@"), "registry:\n%s", rig.uploads(t))
				assert.Equal(t, 1, rig.repo.TagCount(consumer+"@"))
			}
			assert.True(t, rig.repo.IsTagged("core@0.1.0"))
		})
	}
}

// TestReleaseSpeculativeConsumerBlockedWhenProviderRecordFails: the provider
// publishes but the remote refuses its tag. It stays published with an
// incomplete record, and both consumers, which had versioned over its planned
// version, are blocked until a later run records it.
func TestReleaseSpeculativeConsumerBlockedWhenProviderRecordFails(t *testing.T) {
	rig := newSpeculationRig(t, speculationOptions{relation: models.StageRelationOf(false),
		commit: &models.CommitConfig{Push: true}})
	hookPath := filepath.Join(rig.remote, "hooks", "update")
	require.NoError(t, os.WriteFile(hookPath,
		[]byte("#!/bin/sh\ncase \"$1\" in refs/tags/core@*) exit 1 ;; esac\n"), 0o755))
	rig.change("core", "core", "feat(core)^: the consumers follow the provider")

	res := rig.repo.Release()
	require.NotZero(t, res.Code, "stdout:\n%s", res.Stdout)
	assert.Equal(t, 1, strings.Count(rig.uploads(t), "core@0.1.0"), "the provider is published")
	for _, consumer := range []string{"cli", "ui"} {
		assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", consumer), "stdout:\n%s", res.Stdout)
		assert.Contains(t, blockedReason(res.Events, consumer), "incomplete release records")
		assert.NotContains(t, rig.uploads(t), consumer+"@")
		assert.NotContains(t, remoteRefs(t, rig.repo, rig.remote), "refs/tags/"+consumer+"@0.0.1")
	}
}

// TestReleaseSpeculativeSiblingShipsWhenTheOtherConsumerFails: two consumers
// speculate on one provider and one of them fails its own build. The other
// and the provider still release.
func TestReleaseSpeculativeSiblingShipsWhenTheOtherConsumerFails(t *testing.T) {
	rig := newSpeculationRig(t, speculationOptions{relation: models.StageRelationOf(false),
		commit:        &models.CommitConfig{Push: true},
		consumerBuild: `if [ "$DISPAT_PACKAGE" = ui ]; then exit 1; fi`})
	rig.change("core", "core", "feat(core)^: the consumers follow the provider")

	res := rig.repo.Release()
	require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
	assert.True(t, rig.repo.IsTagged("core@0.1.0"))
	assert.Equal(t, 1, rig.repo.TagCount("cli@"), "tags: %v", rig.repo.TagList())
	assert.Zero(t, rig.repo.TagCount("ui@"))
	assert.Contains(t, rig.uploads(t), "cli@")
	assert.False(t, harness.IsCodePresentForPackage(res.Events, "W194", "cli"))
}

// TestReleaseOwnCauseConsumerStillWaitsForProviderRecord: a consumer with a
// change of its own proceeds past a failed provider (vector 80b), so its
// version frame waits for the provider's outcome and never writes the
// planned version that did not ship.
func TestReleaseOwnCauseConsumerStillWaitsForProviderRecord(t *testing.T) {
	rig := newSpeculationRig(t, speculationOptions{relation: models.StageRelationOf(false),
		commit: &models.CommitConfig{Push: true}})
	rig.change("apps", "cli", "fix(cli): a change of its own")
	rig.change("core", "core", "feat(core)^: the consumers follow the provider")
	require.NoError(t, os.WriteFile(rig.failFile, nil, 0o644))

	res := rig.repo.Release()
	require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
	tl := rig.repo.Timeline("timeline.log")
	harness.AssertSequential(t, harness.Find(t, tl, "core-prepublish"), harness.Find(t, tl, "cli-build"))
	assert.False(t, harness.IsCodePresentForPackage(res.Events, "W194", "cli"), "stdout:\n%s", res.Stdout)
	assert.Equal(t, 1, rig.repo.TagCount("cli@"), "tags: %v", rig.repo.TagList())
	assert.NotContains(t, rig.manifest(t, "cli"), "0.1.0", "the published manifest never names the version that did not ship")
	assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", "ui"), "ui has no cause of its own")
}

// TestReleasePublishRelationConsumerNeverSpeculates: under `publish` the
// consumer's build reads the provider's publication, so its version frame and
// build wait for the provider's record exactly as before.
func TestReleasePublishRelationConsumerNeverSpeculates(t *testing.T) {
	rig := newSpeculationRig(t, speculationOptions{relation: models.StageRelationOf(true),
		commit: &models.CommitConfig{Push: true}})
	rig.change("core", "core", "feat(core)^: the consumers follow the provider")
	rig.repo.ReleaseOK()

	tl := rig.repo.Timeline("timeline.log")
	for _, consumer := range []string{"cli", "ui"} {
		harness.AssertSequential(t, harness.Find(t, tl, "core-publish"), harness.Find(t, tl, consumer+"-build"))
	}
}

// TestReleaseSpeculativeVersionGroupBlockedWithProvider: consumers sharing a
// fixed version group speculate exactly where the cascade blocks them. When
// the provider fails, no member publishes, and none names the provider's
// planned version anywhere it could ship.
func TestReleaseSpeculativeVersionGroupBlockedWithProvider(t *testing.T) {
	rig := newSpeculationRig(t, speculationOptions{relation: models.StageRelationOf(false), gate: "cli",
		appsVersioning: models.VersioningFixed, commit: &models.CommitConfig{Enabled: models.Bool(true), Push: true}})
	rig.change("core", "core", "feat(core)^: the consumers follow the provider")
	require.NoError(t, os.WriteFile(rig.failFile, nil, 0o644))

	res := rig.repo.Release()
	require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
	for _, consumer := range []string{"cli", "ui"} {
		assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", consumer), "stdout:\n%s", res.Stdout)
		assert.NotContains(t, rig.uploads(t), consumer+"@")
		assert.NotContains(t, rig.manifest(t, consumer), "0.1.0")
		assert.Zero(t, rig.repo.TagCount(consumer+"@"))
	}
	assert.Zero(t, rig.repo.TagCount("core@"))
}

// TestReleaseSpeculationFollowsHoldsAndSelection: a held consumer and a
// deselected consumer are not releasing, so neither builds; the consumer that
// remains still speculates.
func TestReleaseSpeculationFollowsHoldsAndSelection(t *testing.T) {
	for name, release := range map[string]func(r *harness.Repo) harness.RunResult{
		"Release-As: none": func(r *harness.Repo) harness.RunResult {
			r.CommitEmpty("release(ui): not yet\n\nRelease-As: none")
			return r.ReleaseOK()
		},
		"--package": func(r *harness.Repo) harness.RunResult { return r.ReleaseOK("--package", "core,cli") },
	} {
		t.Run(name, func(t *testing.T) {
			rig := newSpeculationRig(t, speculationOptions{relation: models.StageRelationOf(false), gate: "cli",
				commit: &models.CommitConfig{Push: true}})
			rig.change("core", "core", "feat(core)^: the consumers follow the provider")
			release(rig.repo)

			tl := rig.repo.Timeline("timeline.log")
			assert.True(t, harness.Find(t, tl, "cli-build").Start.Before(harness.Find(t, tl, "core-prepublish").End))
			for _, interval := range tl {
				assert.NotEqual(t, "ui-build", interval.Label, "a consumer that does not release never builds")
			}
			assert.Zero(t, rig.repo.TagCount("ui@"))
			assert.Equal(t, 1, rig.repo.TagCount("cli@"))
		})
	}
}

// TestReleaseUncertainProviderPublicationWithholdsSpeculativeConsumer: the
// provider's publish ends with an outcome adoption cannot settle (E228) while
// a consumer's speculative build runs. The run keeps the release lock, the
// consumer's build process is stopped, and nothing of the consumer is
// published, tagged or pushed.
func TestReleaseUncertainProviderPublicationWithholdsSpeculativeConsumer(t *testing.T) {
	pidDir := t.TempDir()
	rig := newSpeculationRig(t, speculationOptions{relation: models.StageRelationOf(false), gate: "cli",
		uncertain: true, commit: &models.CommitConfig{Enabled: models.Bool(true), Push: true},
		consumerBuild: `echo $$ > ` + harness.ShQuote(pidDir) + `/"$DISPAT_PACKAGE".pid; exec sleep 30`})
	rig.change("core", "core", "feat(core)^: the consumers follow the provider")
	head := bareGit(t, rig.remote, "rev-parse", "refs/heads/"+harness.DefaultBranch)

	env := append(append([]string{}, harness.LockEnabled...), executionNodeHomeEnv(t, t.TempDir())...)
	res := rig.repo.StartReleaseEnv(env, "release").WaitFor(90 * time.Second)
	require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Contains(t, res.Stdout+res.Stderr, "E228")
	assert.True(t, remoteHoldsLock(t, rig.remote), "the uncertain publication retains release exclusion")
	for _, name := range []string{"core@", "cli@", "ui@"} {
		assert.Zero(t, rig.repo.TagCount(name), "tags: %v", rig.repo.TagList())
	}
	assert.Empty(t, rig.uploads(t))
	assert.Equal(t, head, bareGit(t, rig.remote, "rev-parse", "refs/heads/"+harness.DefaultBranch),
		"no release commit is pushed")
	for _, consumer := range []string{"cli", "ui"} {
		pid, err := os.ReadFile(filepath.Join(pidDir, consumer+".pid"))
		if consumer != "cli" && os.IsNotExist(err) {
			continue
		}
		require.NoError(t, err, "cli's speculative build was running when the provider's publication ended")
		process, err := strconv.Atoi(strings.TrimSpace(string(pid)))
		require.NoError(t, err)
		assert.Error(t, syscall.Kill(process, 0), "%s's speculative build process was stopped", consumer)
	}
}

// TestExecutionSpeculativeConsumerBuildsOnAChoreographerBeforeProviderRecord:
// the same order on two machines. The consumer's build is placed on a
// choreographer and runs while the provider's publication frame, on the
// orchestrator, waits for it at a gate; a graph that held the consumer's
// version frame behind the provider's record would fail that gate. The
// consumer still publishes on the orchestrator after the provider's record.
func TestExecutionSpeculativeConsumerBuildsOnAChoreographerBeforeProviderRecord(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "cli-build.gate")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	mark := func(label string) string { return repo.TsmarkScript("timeline.log", label, 0) }
	cfg := harness.BaseFile(3, 3)
	cfg.Scripts = map[string]models.Script{
		"core-build": {executionRecordingScript, mark("core-build")},
		// The build is marked before it opens the gate: a gate that passed then
		// proves the mark is older, however late the next command is spawned.
		"app-build": {executionRecordingScript, mark("$DISPAT_PACKAGE-build"), `touch "$` + executionGateEnv + `"`},
		"core-gate": {repo.TsmarkCommandScript(harness.TsmarkCommandOptions{LogFile: "timeline.log",
			Label: "core-prepublish", Command: `i=0; while [ ! -f "$` + executionGateEnv + `" ] && [ $i -lt ` +
				speculationGateIterations + ` ]; do sleep 0.05; i=$((i+1)); done; [ -f "$` + executionGateEnv + `" ]`})},
		"publish": {mark("$DISPAT_PACKAGE-publish")},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"core": {Path: models.PathList{"packages/core"},
			Flow: &models.SpaceFlowConfig{Build: []string{"core-build"}, BeforePublish: []string{"core-gate"},
				Publish: []string{"publish"}}},
		"apps": {Path: models.PathList{"packages/apps"},
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow:        &models.SpaceFlowConfig{Build: []string{"app-build"}, Publish: []string{"publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "cli", Provider: "core"}}
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv: executionSecretEnv,
		Workers:   []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:  &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/core/core/package.json", `{"name": "@acme/core", "version": "1.0.0"}`)
	repo.WriteFile("packages/apps/cli/package.json",
		`{"name": "@acme/cli", "version": "1.0.0", "dependencies": {"@acme/core": "workspace:*"}}`)
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"core", "cli"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	repo.WriteFile("packages/core/core/change.txt", "speculation\n")
	repo.Commit("feat(core)^: the consumer follows the provider")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkersHolding([]string{executionNode}, 2, executionGateEnv+"="+gate)

	res := rig.release(executionGateEnv + "=" + gate)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, executionNode, rig.nodesByPackage()["cli"], "the consumer built on the choreographer: %v", rig.runs())
	tl := repo.Timeline("timeline.log")
	assert.True(t, harness.Find(t, tl, "cli-build").Start.Before(harness.Find(t, tl, "core-prepublish").End),
		"the consumer built before the provider's publication frame passed its gate")
	harness.AssertSequential(t, harness.Find(t, tl, "core-publish"), harness.Find(t, tl, "cli-publish"))
	assert.True(t, repo.IsTagged("core@1.1.0"), "tags: %v", repo.TagList())
	assert.True(t, repo.IsTagged("cli@1.0.1"), "tags: %v", repo.TagList())
	stopAll(t, workers)
}
