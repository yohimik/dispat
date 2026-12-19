// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distributed execution: the run's own writers of a package's
// folder are told from anybody else by what they state (CCME §28.3, §28.6).
// The native step of a version group member's frame registers what it
// writes; the frame's scripts register nothing; and a publication command is
// known by its window, from the revalidation before it to its end. Every
// scenario is ordered by file gates, so none depends on scheduling.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// folderRegistrationFirstNodeCapacity is the first node's slots in these
// scenarios: enough for every publication frame that waits at a gate beside
// the frames and publications it waits for.
const folderRegistrationFirstNodeCapacity = 4

// foreignWriterWait bounds how long the writer that is none of the run's
// waits for its gate.
const foreignWriterWait = 60 * time.Second

// startForeignWriter is a writer that is none of the run's: once the file
// gate exists it writes path and then creates done. Its error, if any,
// arrives on the channel once it has finished.
func startForeignWriter(gate, path, done string) <-chan error {
	finished := make(chan error, 1)
	go func() {
		deadline := time.Now().Add(foreignWriterWait)
		for {
			if _, err := os.Stat(gate); err == nil {
				break
			}
			if time.Now().After(deadline) {
				finished <- os.ErrDeadlineExceeded
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err := os.WriteFile(path, []byte("foreign\n"), 0o644); err != nil {
			finished <- err
			return
		}
		finished <- os.WriteFile(done, nil, 0o644)
	}()
	return finished
}

// groupFrameCase is one shape of `a`'s version frame: whether something
// that is none of the run's writes `a`'s folder while the frame runs,
// whether a script of the frame writes there, and whether git checks the
// manifests out with CRLF line ends and stores them with LF ones.
type groupFrameCase struct {
	name      string
	isForeign bool
	isScript  bool
	isCRLF    bool
	written   string
}

// TestExecutionGroupFrameRegistersOnlyItsNativeStep: vector 19g ordered by
// gates. `a` and `b` share a fixed version group, and `b` consumes `a` under
// a relation its build does not wait for, so it publishes after `a`. `b`'s
// build is dispatched first, since `p`'s publication waits for it to start and
// `a`'s version frame for `p`'s record, so `b` is checked after `a`'s frame
// has written `a`'s folder. What the frame's native step writes there is its
// own
// registered write: nothing is reported and every package is recorded. A
// file that something else writes into `a`'s folder while the frame runs,
// held at the frame's prepublication hook until it has, is reported against
// `b`, and so is a file a script of the frame writes there, which registers
// nothing; neither report names the native step's own write. Where the
// manifests are checked out with CRLF line ends, the step's write is
// registered as git stores it, after the conversion, and is still its own.
func TestExecutionGroupFrameRegistersOnlyItsNativeStep(t *testing.T) {
	for _, scenario := range []groupFrameCase{
		{name: "the native step's write"},
		{name: "the native step's write, CRLF manifests", isCRLF: true},
		{name: "a write by something else while the frame runs", isForeign: true, written: "foreign.txt"},
		{name: "a write by a script of the frame", isScript: true, written: "script.txt"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			runGroupFrameRegistration(t, scenario)
		})
	}
}

// runGroupFrameRegistration is one case of
// TestExecutionGroupFrameRegistersOnlyItsNativeStep.
func runGroupFrameRegistration(t *testing.T, scenario groupFrameCase) {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	gate := t.TempDir()
	quoted := func(name string) string { return harness.ShQuote(filepath.Join(gate, name)) }
	beforeVersion, postVersion := "true", "true"
	if scenario.isForeign {
		beforeVersion = `[ "$DISPAT_PACKAGE" != a ] || { touch ` + quoted("a.frame") + ` && ` +
			lockLossWait("[ -f "+quoted("foreign.done")+" ]") + `; }`
	}
	if scenario.isScript {
		postVersion = `[ "$DISPAT_PACKAGE" != a ] || printf 'script\n' > script.txt`
	}
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{
		"build":         {executionRecordingScript + ` && { [ "$DISPAT_PACKAGE" != b ] || touch ` + quoted("b.building") + `; }`},
		"gate":          {lockLossWait("[ -f " + quoted("b.building") + " ]")},
		"beforeversion": {beforeVersion},
		"postversion":   {postVersion},
		"publish":       {"echo publishing"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"core": {Path: models.PathList{"packages/core"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
				Publish: []string{"publish"}}},
		"apps": {Path: models.PathList{"packages/apps"}, Versioning: models.VersioningFixed,
			IsBuildWaitingPublish: &models.StageRelation{Build: models.StageWaitNone},
			AutoVersion:           &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow: &models.SpaceFlowConfig{BeforeVersion: []string{"beforeversion"},
				PostVersion: []string{"postversion"}, Build: []string{"build"}, Publish: []string{"publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "a", Provider: "p"}, {Consumer: "b", Provider: "a"}}
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv:   executionSecretEnv,
		Concurrency: models.Int(folderRegistrationFirstNodeCapacity),
		Workers:     []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:    &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.WriteConfigModel(cfg)
	manifests := map[string]string{
		"packages/core/p/package.json": `{"name": "@acme/p", "version": "1.0.0"}`,
		"packages/apps/a/package.json": `{"name": "@acme/a", "version": "1.0.0", "dependencies": {"@acme/p": "workspace:*"}}`,
		"packages/apps/b/package.json": `{"name": "@acme/b", "version": "1.0.0"}`,
	}
	for path, manifest := range manifests {
		if scenario.isCRLF {
			manifest = strings.ReplaceAll(manifest, ", ", ",\r\n ") + "\r\n"
		}
		repo.WriteFile(path, manifest)
	}
	if scenario.isCRLF {
		repo.WriteFile(".gitattributes", "*.json text eol=crlf\n")
	}
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"p", "a", "b"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	repo.WriteFile("packages/apps/a/own.txt", "own\n")
	repo.Commit("fix(a): a change of its own")
	repo.WriteFile("packages/core/p/change.txt", "change\n")
	repo.Commit("feat(p)^: the group follows its provider")
	var foreign <-chan error
	if scenario.isForeign {
		foreign = startForeignWriter(filepath.Join(gate, "a.frame"),
			repo.Path("packages", "apps", "a", "foreign.txt"), filepath.Join(gate, "foreign.done"))
	}
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 2)

	res := rig.release()

	stopAll(t, workers)
	if foreign != nil {
		require.NoError(t, <-foreign)
	}
	if scenario.written == "" {
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
			"the native step's write is its own\nstdout:\n%s", res.Stdout)
		for _, tag := range []string{"p@1.1.0", "a@1.0.1", "b@1.0.1"} {
			assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
		}
		return
	}
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.True(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
		"a write nobody registered is reported\nstdout:\n%s", res.Stdout)
	assert.Contains(t, res.Stdout, "changed after it was built (packages/apps/a/"+scenario.written+")",
		"it alone: the native step's registered write is not among the changes")
	assert.False(t, repo.IsTagged("b@1.0.1"), "b is withheld; tags: %v", repo.TagList())
}

// commandWindowCase is one shape of `x`'s and `y`'s gated scripts and of
// what happens in `x`'s folder.
type commandWindowCase struct {
	name            string
	scripts         map[string]commandWindowScripts
	isOverlap       bool
	isOrdered       bool
	isForeign       bool
	isReported      bool
	isEndUncaptured bool
}

// TestExecutionPublicationCommandWindowTakesItsOwnFolder: `x` and `y` share
// a fixed version group, so each is built from the other's folder. When `y`
// is built from `x`'s folder after `x`'s command wrote a file there, and its
// revalidation runs while that command still runs, nothing is reported:
// every path of `x`'s folder is the command's until it ends, and then what it
// left (vector 19g's G3 trace). Where `y` publishes after `x` and was built
// before `x`'s command, a file something else writes into `x`'s folder while
// that command runs is not detected, which §28.6 states, and one that `x`'s
// postPublish hook writes once the command has ended is reported against `y`,
// also where the capture at the command's end failed, on a file the command
// left that nobody may read: the window then takes nothing.
func TestExecutionPublicationCommandWindowTakesItsOwnFolder(t *testing.T) {
	built := lockLossWait("[ -f {y.built} ]")
	for _, scenario := range []commandWindowCase{
		{name: "a build that read the folder after the command wrote", isOverlap: true,
			scripts: map[string]commandWindowScripts{
				"x": {publish: `printf 'published\n' > published.txt && touch {x.wrote} && ` +
					lockLossWait("[ -f {y.publishing} ]")},
				"y": {all: lockLossWait("[ -f {x.wrote} ]"), publish: "touch {y.publishing}"}}},
		{name: "a write by something else while the command runs", isOrdered: true, isForeign: true,
			scripts: map[string]commandWindowScripts{
				"x": {hold: built, publish: "touch {x.publishing} && " + lockLossWait("[ -f {foreign.done} ]")}}},
		{name: "a write by something else after the command ended", isOrdered: true, isReported: true,
			scripts: map[string]commandWindowScripts{
				"x": {hold: built, post: `printf 'after\n' > foreign.txt`}}},
		{name: "a write after the command ended, its end not captured", isOrdered: true, isReported: true,
			isEndUncaptured: true, scripts: map[string]commandWindowScripts{
				"x": {hold: built, publish: `: > locked.tmp && chmod 000 locked.tmp`,
					post: `rm -f locked.tmp && printf 'after\n' > foreign.txt`}}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			runCommandWindow(t, scenario)
		})
	}
}

// runCommandWindow is one case of
// TestExecutionPublicationCommandWindowTakesItsOwnFolder.
func runCommandWindow(t *testing.T, scenario commandWindowCase) {
	t.Helper()
	if scenario.isEndUncaptured && os.Geteuid() == 0 {
		t.Skip("root reads a file without permissions, so the capture at the command's end cannot fail on one")
	}
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	gate := t.TempDir()
	var dependencies []models.DependencyConfig
	if scenario.isOrdered {
		dependencies = []models.DependencyConfig{{Consumer: "y", Provider: "x"}}
	}
	cfg := commandWindowConfig(gate, mailbox, scenario.scripts, dependencies, scenario.isOverlap)
	writeCommandWindowWorkspace(repo, cfg, []string{"x", "y"})
	var foreign <-chan error
	if scenario.isForeign {
		foreign = startForeignWriter(filepath.Join(gate, "x.publishing"),
			repo.Path("packages", "apps", "x", "foreign.txt"), filepath.Join(gate, "foreign.done"))
	}
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 2)

	res := rig.release()

	stopAll(t, workers)
	if foreign != nil {
		require.NoError(t, <-foreign)
	}
	if !scenario.isReported {
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
			"nothing is reported\nstdout:\n%s", res.Stdout)
		for _, tag := range []string{"x@1.0.1", "y@1.0.1"} {
			assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
		}
		return
	}
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	if scenario.isEndUncaptured {
		assert.Contains(t, res.Stdout, "what the publication command left in its folder could not be captured")
	}
	assert.True(t, harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, "y"),
		"a write after the command ended is reported\nstdout:\n%s", res.Stdout)
	assert.Contains(t, res.Stdout, "changed after it was built (packages/apps/x/foreign.txt)")
	assert.False(t, repo.IsTagged("y@1.0.1"), "tags: %v", repo.TagList())
}

// TestExecutionOverlappedCommandComparesTheOtherFoldersAfterwards: `x`'s
// command overlaps `y`'s. Once `x`'s command has started, something else
// writes a file into `y`'s folder, or the changelog of `z`, a third member of
// their group, which publishes after `y`; `y` is built only once it has. The
// write lands after `x`'s revalidation and outside `y`'s window, since `y`'s
// own revalidation came later and its command did not write it, so the
// revalidation after `x`'s command, which compares `y`'s folder and the record
// files with what `x`'s revalidation read, reports it against `x` with E234
// (vector 19g's G4 trace): both are published and recorded, and the run
// fails. `z`, built from `y`'s folder before that write, is withheld before
// its command; a write into its own changelog is not, since the check before a
// command leaves the record files out.
func TestExecutionOverlappedCommandComparesTheOtherFoldersAfterwards(t *testing.T) {
	for _, scenario := range []struct {
		name        string
		written     string
		isZWithheld bool
	}{
		{name: "a file in the overlapping publication's folder", written: "packages/apps/y/foreign.txt",
			isZWithheld: true},
		{name: "the record file of a package it was built from", written: "packages/apps/z/CHANGELOG.md"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := harness.New(t)
			mailbox := executionMailbox(t)
			gate := t.TempDir()
			cfg := commandWindowConfig(gate, mailbox, map[string]commandWindowScripts{
				"x": {publish: "touch {x.publishing} && " + lockLossWait("[ -f {y.publishing} ]")},
				"y": {all: lockLossWait("[ -f {foreign.done} ]"), publish: "touch {y.publishing}"},
			}, []models.DependencyConfig{{Consumer: "z", Provider: "y"}}, true)
			writeCommandWindowWorkspace(repo, cfg, []string{"x", "y", "z"})
			foreign := startForeignWriter(filepath.Join(gate, "x.publishing"),
				repo.Path(filepath.FromSlash(scenario.written)), filepath.Join(gate, "foreign.done"))
			rig := newExecutionRigOver(t, repo, mailbox)
			workers := rig.startWorkers([]string{executionNode}, 2)

			res := rig.release()

			stopAll(t, workers)
			require.NoError(t, <-foreign)
			require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.True(t, harness.IsCodePresentForPackage(executionEvents(res), publishOverlapInputChangedCode, "x"),
				"the write is reported after x's command\nstdout:\n%s", res.Stdout)
			assert.Contains(t, res.Stdout, "overlapped the publication commands of y ("+scenario.written+")")
			for _, tag := range []string{"x@1.0.1", "y@1.0.1"} {
				assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
			}
			assert.Equal(t, !scenario.isZWithheld, repo.IsTagged("z@1.0.1"), "tags: %v", repo.TagList())
			assert.Equal(t, scenario.isZWithheld,
				harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, "z"),
				"z, built from y's folder before the write, is withheld before its command, and its own "+
					"changelog is no change to what its build read\nstdout:\n%s", res.Stdout)
		})
	}
}

// commandWindowScripts is one package's gated scripts: its beforeAll hook,
// what its build does besides recording itself, its prepublication hook, its
// publication command and its postPublish hook, with {name} standing for the file name name in the gate folder. An
// empty hook is not configured, since a publication hook takes the owner's
// lane on its own; an empty command is "true".
type commandWindowScripts struct {
	all     string
	build   string
	hold    string
	publish string
	post    string
}

// commandWindowConfig is the configuration of the x, y (and z) group with
// each package's gated scripts, its dependencies under a relation no build
// waits for, and the overlap of publication commands on or off.
func commandWindowConfig(gate, mailbox string, scripts map[string]commandWindowScripts,
	dependencies []models.DependencyConfig, isOverlap bool) models.File {
	expand := func(script string) string {
		for {
			start := strings.Index(script, "{")
			if start < 0 {
				return script
			}
			end := start + strings.Index(script[start:], "}")
			script = script[:start] + harness.ShQuote(filepath.Join(gate, script[start+1:end])) + script[end+1:]
		}
	}
	dispatch := func(pick func(commandWindowScripts) string) models.Script {
		body := `case "$DISPAT_PACKAGE" in`
		for name, script := range scripts {
			if command := pick(script); command != "" {
				body += "\n" + name + ") " + expand(command) + " ;;"
			}
		}
		return models.Script{body + "\n*) true ;;\nesac"}
	}
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{
		"build": {executionRecordingScript, dispatch(func(s commandWindowScripts) string { return s.build })[0] +
			` && { [ "$DISPAT_PACKAGE" != y ] || touch ` + harness.ShQuote(filepath.Join(gate, "y.built")) + `; }`},
		"all":     dispatch(func(s commandWindowScripts) string { return s.all }),
		"hold":    dispatch(func(s commandWindowScripts) string { return s.hold }),
		"publish": dispatch(func(s commandWindowScripts) string { return s.publish }),
		"post":    dispatch(func(s commandWindowScripts) string { return s.post }),
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"apps": {Path: models.PathList{"packages/apps"}, Versioning: models.VersioningFixed,
			IsBuildWaitingPublish: &models.StageRelation{Build: models.StageWaitNone},
			Flow: &models.SpaceFlowConfig{BeforeAll: []string{"all"}, Build: []string{"build"},
				Publish: []string{"publish"}}},
	}
	cfg.Packages = map[string]models.PackageConfig{}
	for name, script := range scripts {
		flow := &models.SpaceFlowConfig{}
		if script.hold != "" {
			flow.BeforePublish = []string{"hold"}
		}
		if script.post != "" {
			flow.PostPublish = []string{"post"}
		}
		cfg.Packages[name] = models.PackageConfig{Flow: flow}
	}
	cfg.Dependencies = dependencies
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv:           executionSecretEnv,
		Concurrency:         models.Int(folderRegistrationFirstNodeCapacity),
		OverlapPublications: isOverlap,
		Workers:             []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:            &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	return cfg
}

// writeCommandWindowWorkspace lays out the group, tags its baseline and
// gives each member a fix of its own.
func writeCommandWindowWorkspace(repo *harness.Repo, cfg models.File, names []string) {
	repo.WriteConfigModel(cfg)
	for _, name := range names {
		repo.WriteFile("packages/apps/"+name+"/package.json", `{"name": "@acme/`+name+`", "version": "1.0.0"}`)
	}
	repo.Commit("chore: lay out the workspace")
	for _, name := range names {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
		repo.WriteFile("packages/apps/"+name+"/own.txt", "own\n")
	}
	repo.Commit("fix: changes of their own")
}

// publicationChurnScript is `x`'s publication command while something reads
// the checkout: it keeps creating and removing files in its own folder, as
// `npm pack` does with its tarball and `cargo publish` with target/package,
// or holds there a file nobody else may read, until `until` exists.
func publicationChurnScript(isUnreadable bool, until string) string {
	if isUnreadable {
		return `: > locked.tmp && chmod 000 locked.tmp && touch {x.churning} && ` + lockLossWait("[ -f "+until+" ]") +
			` && rm -f locked.tmp`
	}
	// The loops stop with the command, however it ends, and reuse a few
	// names, so a killed run leaves neither a loop nor a heap of files.
	return `( i=0; while [ ! -f {churn.stop} ] && kill -0 $$ 2>/dev/null; do
  : > churn.$((i % 64)).tmp; i=$((i+1)); done ) &
( while [ ! -f {churn.stop} ] && kill -0 $$ 2>/dev/null; do rm -f churn.*.tmp; done ) &
touch {x.churning} && ( ` + lockLossWait("[ -f "+until+" ]") + ` )
status=$?
touch {churn.stop}
wait
rm -f churn.*.tmp
exit $status`
}

// TestExecutionPublicationCommandChurnFailsNoCapture: while `x`'s
// publication command churns files in its own folder, or holds one nobody
// else may read, `y`, a member of its group, is built from the checkout and,
// with overlap on, revalidated before its own command. Every capture keeps
// `x`'s folder as `x`'s check read it, which the window rule takes for the
// command's anyway, so no capture fails and nothing is reported: both are
// recorded, with overlap on and off. Where `y` was dispatched before the
// churn, its revalidation before its command is the one capture beside it
// (pass 2's F-LANE-3).
func TestExecutionPublicationCommandChurnFailsNoCapture(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		isOverlap    bool
		isUnreadable bool
		isBuiltFirst bool
	}{
		{name: "churn, overlap on", isOverlap: true},
		{name: "churn, overlap off"},
		{name: "an unreadable file, overlap on", isOverlap: true, isUnreadable: true},
		{name: "an unreadable file, overlap off", isUnreadable: true},
		{name: "churn beside a revalidation alone, overlap on", isOverlap: true, isBuiltFirst: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := harness.New(t)
			mailbox := executionMailbox(t)
			gate := t.TempDir()
			// With overlap on, x's command ends once y's has started, so y's
			// revalidation ran during the churn; with it off, once y is built.
			until, yPublish := "{y.publishing}", "touch {y.publishing}"
			if !scenario.isOverlap {
				until, yPublish = "{y.built}", "true"
			}
			x := commandWindowScripts{publish: publicationChurnScript(scenario.isUnreadable, until)}
			y := commandWindowScripts{all: lockLossWait("[ -f {x.churning} ]"), publish: yPublish}
			if scenario.isBuiltFirst {
				// y's build has started, so it was dispatched, before x
				// churns, and ends during the churn: its revalidation is the
				// capture of it that runs beside the churn.
				x.publish = lockLossWait("[ -f {y.building} ]") + " && " + x.publish
				y = commandWindowScripts{build: "touch {y.building} && " + lockLossWait("[ -f {x.churning} ]"),
					publish: yPublish}
			}
			cfg := commandWindowConfig(gate, mailbox, map[string]commandWindowScripts{"x": x, "y": y},
				nil, scenario.isOverlap)
			writeCommandWindowWorkspace(repo, cfg, []string{"x", "y"})
			rig := newExecutionRigOver(t, repo, mailbox)
			workers := rig.startWorkers([]string{executionNode}, 2)

			res := rig.release()

			stopAll(t, workers)
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
				"no capture failed for the running command's folder\nstdout:\n%s", res.Stdout)
			for _, tag := range []string{"x@1.0.1", "y@1.0.1"} {
				assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
			}
		})
	}
}

// TestExecutionRunningCommandFolderIsReadLiveForAnEarlierBuild: `y`'s build
// is dispatched with `x`'s folder, then something else writes a file there,
// and only then is `x` built and revalidated, so `x`'s check read the file
// and `y`'s build did not. `y`'s build ends once `x`'s command has started,
// so `y` is checked while that command runs, and its capture
// keeps `x`'s folder as `x`'s check read it, file included, so the check
// reads the file in the working tree: where `x`'s command has not changed
// it, the write was somebody else's, before the command, and `y` is withheld
// with E227 naming it; where the command has rewritten it, it is the
// command's, and both are published.
func TestExecutionRunningCommandFolderIsReadLiveForAnEarlierBuild(t *testing.T) {
	// x's command ends once y's has started, or, where y is withheld, a few
	// seconds after y's check could have run.
	waitForY := `i=0; until [ -f {y.publishing} ] || [ $i -ge 80 ]; do sleep 0.05; i=$((i+1)); done`
	for _, scenario := range []struct {
		name       string
		rewrite    string
		isReported bool
	}{
		{name: "the command left the file alone", rewrite: "true", isReported: true},
		{name: "the command rewrote the file", rewrite: `printf 'command\n' > foreign.txt`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := harness.New(t)
			mailbox := executionMailbox(t)
			gate := t.TempDir()
			cfg := commandWindowConfig(gate, mailbox, map[string]commandWindowScripts{
				"x": {all: lockLossWait("[ -f {foreign.done} ]"),
					publish: "touch {x.publishing} && " + scenario.rewrite + " && " + waitForY},
				"y": {build: "touch {y.building} && " + lockLossWait("[ -f {x.publishing} ]"),
					publish: "touch {y.publishing}"},
			}, nil, true)
			writeCommandWindowWorkspace(repo, cfg, []string{"x", "y"})
			foreign := startForeignWriter(filepath.Join(gate, "y.building"),
				repo.Path("packages", "apps", "x", "foreign.txt"), filepath.Join(gate, "foreign.done"))
			rig := newExecutionRigOver(t, repo, mailbox)
			workers := rig.startWorkers([]string{executionNode}, 2)

			res := rig.release()

			stopAll(t, workers)
			require.NoError(t, <-foreign)
			assert.True(t, repo.IsTagged("x@1.0.1"), "tags: %v", repo.TagList())
			if !scenario.isReported {
				require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
				assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
					"the command's own rewrite is taken for it\nstdout:\n%s", res.Stdout)
				assert.True(t, repo.IsTagged("y@1.0.1"), "tags: %v", repo.TagList())
				return
			}
			require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.True(t, harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, "y"),
				"a write before the command is reported\nstdout:\n%s", res.Stdout)
			assert.Contains(t, res.Stdout, "changed after it was built (packages/apps/x/foreign.txt)")
			assert.False(t, repo.IsTagged("y@1.0.1"), "tags: %v", repo.TagList())
		})
	}
}
