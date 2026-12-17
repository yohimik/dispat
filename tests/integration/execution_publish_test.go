// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, fifth part: workers build and validate while the orchestrator
// publishes, records, and keeps release credentials outside worker mailboxes.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	executionPublishRunStoppingEventKind    = "run-stopping"
	executionPublishInertCancelledEventKind = "inert-cancelled"
)

// The probes a publication leaves: which node ran the hook, the command and
// the orchestrator-side tail. The third field is the node, so that
// executionProbeValues answers "where did this stage run" by package.
const (
	executionPublishProbe = `printf '%s %s %s\n' probe-publish "$DISPAT_PACKAGE" ` +
		`"${DISPAT_EXECUTION_NODE:-orchestrator}" >> "$DISPAT_IT_EXECUTION_LOG"`
	executionPrePublishProbe = `printf '%s %s %s\n' probe-prepublish "$DISPAT_PACKAGE" ` +
		`"${DISPAT_EXECUTION_NODE:-orchestrator}" >> "$DISPAT_IT_EXECUTION_LOG"`
	executionPostPublishProbe = `printf '%s %s %s\n' probe-postpublish "$DISPAT_PACKAGE" ` +
		`"${DISPAT_EXECUTION_NODE:-orchestrator}" >> "$DISPAT_IT_EXECUTION_LOG"`
)

// The orchestrator must see the worker's admitted build outputs before it
// starts the publish script.
const executionRemotePublishScript = `test -d dist && test -n "$(ls -A dist)" && ` +
	executionPublishProbe

// newExecutionOrchestratedPublishRig delegates build while keeping all
// publish hooks and the publish command on the orchestrator.
func newExecutionOrchestratedPublishRig(t *testing.T, adjust ...func(*models.File)) *executionRig {
	t.Helper()
	return newExecutionOutputWorkspace(t, append([]func(*models.File){
		executionOrchestratedPublish}, adjust...)...)
}

func executionOrchestratedPublish(cfg *models.File) {
	cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	cfg.Scripts["publish"] = models.Script{executionRemotePublishScript}
	cfg.Scripts["prepublish"] = models.Script{executionPrePublishProbe}
	cfg.Scripts["postpublish"] = models.Script{executionPostPublishProbe}
	space := cfg.Spaces["libs"]
	space.Flow.BeforePublish = []string{"prepublish"}
	space.Flow.PostPublish = []string{"postpublish"}
	cfg.Spaces["libs"] = space
}

// executionAuthorizations finds any obsolete worker publication authorizations.
func executionAuthorizations(res harness.RunResult) []harness.Event {
	var issued []harness.Event
	for _, event := range executionEvents(res) {
		if event.Str("message") == "publication authorized" {
			issued = append(issued, event)
		}
	}
	return issued
}

// Worker builds and tests complete before the orchestrator publishes.
func TestExecutionWorkerBuildAndTestPublishOnTheOrchestrator(t *testing.T) {
	rig := newExecutionOutputWorkspace(t, func(cfg *models.File) {
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Scripts["test"] = models.Script{`printf '%s %s %s\n' probe-test "$DISPAT_PACKAGE" ` +
			`"${DISPAT_EXECUTION_NODE:-orchestrator}" >> "$DISPAT_IT_EXECUTION_LOG"`}
		space := cfg.Spaces["libs"]
		space.Flow.Test = []string{"test"}
		cfg.Spaces["libs"] = space
		cfg.Scripts["publish"] = models.Script{executionRemotePublishScript}
	})
	watch := newExecutionBranchWatch(t, rig)
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	published := executionProbeValues(rig, "publish")
	tested := executionProbeValues(rig, "test")
	placed := rig.nodesByPackage()
	for _, name := range executionWorkspacePackages {
		assert.Equal(t, executionOrchestratorLabel, published[name],
			"%s published here under the default: %v", name, rig.runs())
		assert.Contains(t, []string{executionNode, executionSecondNode}, placed[name],
			"%s still built on a node", name)
		assert.Contains(t, []string{executionNode, executionSecondNode}, tested[name],
			"%s ran its test on a node", name)
	}
	assigned := watch.seen()
	assert.Empty(t, executionPublishBranches(assigned),
		"no publish assignment was ever offered to a mailbox: %v", assigned)
	assert.Empty(t, executionAuthorizations(res), "and nothing had to be authorized")
	assert.Len(t, rig.repo.TagList(), len(executionWorkspacePackages))
	stopAll(t, workers)
}

// executionPublishBranches is the coordination branches of a run that carry a
// publication, told apart by the kind label every branch name embeds.
func executionPublishBranches(branches []string) []string {
	var publishing []string
	for _, branch := range branches {
		if strings.Contains(branch, "-"+executionPublishKind+"-") {
			publishing = append(publishing, branch)
		}
	}
	return publishing
}

// executionPublishKind is the word a publish branch is labelled with.
const executionPublishKind = "publish"

// TestExecutionPublishWithALoginStaysOnTheOrchestrator: giving a space a login
// script is what pins its publishes to the machine the release was started on.
// The login runs here, once, the publish frame runs here in the checkout the
// verified build outputs were installed into, and nothing about the
// authentication travels: no login command, no login export, no publish
// assignment at all.
func TestExecutionPublishWithALoginStaysOnTheOrchestrator(t *testing.T) {
	rig := newExecutionOutputWorkspace(t, func(cfg *models.File) {
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Scripts["publish"] = models.Script{executionRemotePublishScript}
		cfg.Scripts["login"] = models.Script{
			`printf '%s %s %s\n' probe-login space "${DISPAT_EXECUTION_NODE:-orchestrator}" ` +
				`>> "$DISPAT_IT_EXECUTION_LOG"`}
		space := cfg.Spaces["libs"]
		space.Flow.Login = []string{"login"}
		cfg.Spaces["libs"] = space
	})
	watch := newExecutionBranchWatch(t, rig)
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, executionOrchestratorLabel,
		executionProbeValue(t, rig, "login", "space"), "the login ran here")
	assert.Equal(t, 1, executionProbeCount(rig, "login"), "and once for the whole space")
	published := executionProbeValues(rig, "publish")
	placed := rig.nodesByPackage()
	for _, name := range executionWorkspacePackages {
		assert.Equal(t, executionOrchestratorLabel, published[name],
			"%s published here beside its login: %v", name, rig.runs())
		assert.Contains(t, []string{executionNode, executionSecondNode}, placed[name],
			"%s was still built on a node", name)
	}
	assigned := watch.seen()
	assert.Empty(t, executionPublishBranches(assigned),
		"no publish branch was ever created: %v", assigned)
	assert.Len(t, rig.repo.TagList(), len(executionWorkspacePackages))
	stopAll(t, workers)
}

// executionProbeCount is how many lines one probe recorded in total.
func executionProbeCount(rig *executionRig, probe string) int {
	recorded := 0
	for _, run := range rig.runs() {
		if run.Node == executionProbePrefix+probe {
			recorded++
		}
	}
	return recorded
}

// TestExecutionBuildsOverlapWhilePublicationSerializesPerOwner: the two halves
// of the profile's scheduling promise in one run. Builds of independent
// packages overlap on two machines, because that is what a pool is for; the
// publications of one repository never overlap, because a repository's
// publications and the records they produce are one lane whichever machine
// runs the commands.
func TestExecutionBuildsOverlapWhilePublicationSerializesPerOwner(t *testing.T) {
	var timed *harness.Repo
	rig := newExecutionOutputWorkspaceWith(t, func(repo *harness.Repo) string {
		timed = repo
		return executionOutputBuild + " && " +
			repo.TsmarkScript("builds.log", "$DISPAT_PACKAGE", executionStageWindow)
	}, executionOrchestratedPublish, func(cfg *models.File) {
		cfg.Scripts["publish"] = models.Script{executionRemotePublishScript + " && " +
			timed.TsmarkScript("publications.log", "$DISPAT_PACKAGE", executionPublishWindow)}
		// The setting-off scenario, stated: an explicit false keeps the lane whole.
		cfg.Execution.OverlapPublications = false
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	builds := rig.repo.Timeline("builds.log")
	harness.AssertOverlaps(t, harness.Find(t, builds, "ui"), harness.Find(t, builds, "docs"))
	publications := rig.repo.Timeline("publications.log")
	require.Len(t, publications, len(executionWorkspacePackages), "every package published")
	harness.AssertConcurrencyBudget(t, publications, 1)
	stopAll(t, workers)
}

// executionPublishWindow is how long an orchestrator publication holds its lane.
// It is shorter than the build window because four of them are serialized by
// construction and the claim is that they do not overlap, not that they are
// slow.
const executionPublishWindow = 2 * time.Second

// TestExecutionRelevantNativeChangeWithholdsPublication: a commit made while
// the run is going, inside a folder this package's build read, withholds its
// publication. The artefact was built from something the repository no longer
// holds, so the run refuses to name it a release of that repository and asks
// for a new plan.
func TestExecutionRelevantNativeChangeWithholdsPublication(t *testing.T) {
	rig := newExecutionOrchestratedPublishRig(t, executionCommitDuringTheRun(
		filepath.Join("packages", "ui", "extra.txt"), "ui"))
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.True(t, harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, "ui"),
		"the package whose inputs moved is withheld with the integrity code\nstdout:\n%s", res.Stdout)
	assert.Contains(t, executionFailedStages(res), "publish")
	assert.NotContains(t, executionProbeValues(rig, "publish"), "ui",
		"and its publish command never ran anywhere: %v", rig.runs())
	assert.False(t, rig.repo.IsTagged("ui@0.1.0"), "nothing of it was recorded")
	assert.True(t, rig.repo.IsTagged("assets@0.1.0"), "the package that published first still did")
	stopAll(t, workers)
}

// A consumer's own folder can stay untouched while its provider changes.
// The late provider commit still invalidates the artefact the worker built.
// The hook waits until app's build finishes before committing, which also
// proves ui and docs finished: app's build waits for both of their builds.
func TestExecutionChangedProviderWithholdsDependentPublications(t *testing.T) {
	runChangedProviderWithholdsDependentPublications(t, executionPublicationsChained)
}

// Whether the scenario's publications of one repository run as one chain
// (the default) or may overlap (execution.overlapPublications): the chain
// fixes which of ui and docs is checked first.
const (
	executionPublicationsChained     = true
	executionPublicationsOverlapping = false
)

// runChangedProviderWithholdsDependentPublications is the changed-provider
// scenario with the scenario's own adjustments on top.
func runChangedProviderWithholdsDependentPublications(t *testing.T, isChained bool, adjust ...func(*models.File)) {
	t.Helper()
	rig := newExecutionOrchestratedPublishRig(t, append([]func(*models.File){executionCommitDuringTheRun(
		filepath.Join("packages", "assets", "late-input.txt"), "app")}, adjust...)...)
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
		WaitForDiagnostic(90*time.Second, func() {
			t.Logf("changed-provider signed ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
		})

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.True(t, rig.repo.IsTagged("assets@0.1.0"), "the provider published before its hook changed the checkout")
	withheld := func(name string) bool {
		return harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, name)
	}
	if isChained {
		assert.True(t, withheld("docs"),
			"docs' pre-publish check must identify the changed provider input\nstdout:\n%s", res.Stdout)
	} else {
		assert.True(t, withheld("docs") || withheld("ui"),
			"a pre-publish check must identify the changed provider input\nstdout:\n%s", res.Stdout)
	}
	var stopping bool
	inertCancelled := make(map[string]bool)
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Kind == executionPublishRunStoppingEventKind {
			stopping = true
		}
		if event.Kind == executionPublishInertCancelledEventKind {
			inertCancelled[event.Package] = true
		}
	}
	require.True(t, stopping, "the relevant native change fences later claims in the signed ledger")
	if isChained {
		assert.True(t, inertCancelled["ui"], "ui's unclaimed native effect ends with signed inert cancellation")
	} else {
		for _, name := range []string{"ui", "docs"} {
			assert.True(t, withheld(name) || inertCancelled[name],
				"%s is withheld by its own check or ends with signed inert cancellation", name)
		}
	}
	for _, name := range []string{"ui", "docs", "app"} {
		assert.NotContains(t, executionProbeValues(rig, "publish"), name,
			"%s's publish command never ran", name)
		assert.False(t, rig.repo.IsTagged(name+"@0.1.0"))
	}
	stopAll(t, workers)
}

// TestExecutionUnrelatedNativeChangeKeepsResult: the same commit outside every
// folder the package was built from changes nothing. A release moves the
// repository constantly — every changelog it writes is a change to a package
// folder — and a check that withheld a publication for any movement at all
// would withhold every publication of every run.
func TestExecutionUnrelatedNativeChangeKeepsResult(t *testing.T) {
	rig := newExecutionOrchestratedPublishRig(t, executionCommitDuringTheRun(
		filepath.Join("elsewhere", "note.txt")))
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.ElementsMatch(t,
		[]string{"assets@0.1.0", "ui@0.1.0", "docs@0.1.0", "app@0.1.0"}, rig.repo.TagList())
	published := executionProbeValues(rig, "publish")
	for _, name := range executionWorkspacePackages {
		assert.Equal(t, executionOrchestratorLabel, published[name],
			"%s published on the orchestrator although unrelated content moved", name)
	}
	stopAll(t, workers)
}

// executionCommitDuringTheRun makes the first package's postPublish hook
// commit a file, which is the one way a fixture can move the repository from
// inside the run: postPublish runs on the orchestrator, in its checkout,
// between one package's publication and the next one's.
//
// The path is stated from the repository root, so the hook leaves its own
// folder first: a stage script runs in its package's folder, and a relative
// path that meant one thing to the reader and another to the shell would make
// every claim here a claim about the wrong folder.
// A named build is awaited before the commit when the claim needs a definite
// old input snapshot; without that barrier it may legitimately build later.
func executionCommitDuringTheRun(path string, waitForBuild ...string) func(*models.File) {
	return func(cfg *models.File) {
		wait := ""
		for _, name := range waitForBuild {
			marker := "probe-inputs " + name + " "
			wait += fmt.Sprintf(`for attempt in $(seq 1 300); do
  grep -Fq %q "$DISPAT_IT_EXECUTION_LOG" && break
  sleep 0.1
done
grep -Fq %q "$DISPAT_IT_EXECUTION_LOG" || exit 9
`, marker, marker)
		}
		cfg.Scripts["postpublish"] = models.Script{
			executionPostPublishProbe,
			fmt.Sprintf(`[ "$DISPAT_PACKAGE" != assets ] || {
cd "$(git rev-parse --show-toplevel)" &&
%s
mkdir -p "$(dirname %q)" &&
printf 'changed\n' > %q &&
git add -- %q &&
git -c user.name=fixture -c user.email=fixture@example.com commit -q -m "chore: a change made during the run" -- %q
}`, wait, path, path, path, path),
		}
	}
}

// executionOriginEnv identifies the fixture's bare remote to hook scripts.
const executionOriginEnv = "DISPAT_IT_EXECUTION_ORIGIN"

// executionLockCode reports a lost or unreadable release lock.
const executionLockCode = "E336"

func executionPublishedPackages(rig *executionRig) []string {
	published := executionProbeValues(rig, "publish")
	names := make([]string, 0, len(published))
	for name := range published {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

const executionTokenEnv = "DISPAT_IT_EXECUTION_TOKEN"

// The orchestrator keeps its publication secret out of worker mailboxes and logs.
func TestExecutionSecretNeverReachesMailboxOrLogs(t *testing.T) {
	rig := newExecutionOrchestratedPublishRig(t, func(cfg *models.File) {
		cfg.LogLevel = "trace"
		cfg.Env = map[string]string{"REGISTRY_TOKEN": "$" + executionTokenEnv}
		cfg.Scripts["publish"] = models.Script{executionRemotePublishScript +
			` && test "$REGISTRY_TOKEN" = "$DISPAT_IT_EXECUTION_TOKEN"`}
	})
	keep := newExecutionMailboxSnapshot(t, rig)
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release(executionTokenEnv + "=" + executionOrchestratorSecret)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	for _, name := range executionWorkspacePackages {
		assert.Equal(t, executionOrchestratorLabel, executionProbeValues(rig, "publish")[name],
			"%s published using the orchestrator's token", name)
	}
	assert.NotContains(t, res.Stdout, executionOrchestratorSecret,
		"the orchestrator never printed the value it resolved nothing with")
	assert.NotContains(t, res.Stderr, executionOrchestratorSecret)
	bodies := keep.objects()
	assert.NotEmpty(t, bodies, "the run did write objects into the mailbox")
	for _, body := range bodies {
		assert.NotContains(t, body, executionOrchestratorSecret,
			"no object this run wrote into the mailbox carries the value")
	}
	for _, reply := range stopAll(t, workers) {
		assert.NotContains(t, reply.Stdout, executionOrchestratorSecret,
			"and no node printed it either")
		assert.NotContains(t, reply.Stderr, executionOrchestratorSecret)
	}
}

// executionOrchestratorSecret is a value only the machine that starts the
// release has, so finding it anywhere else is finding it somewhere it was
// carried to.
const executionOrchestratorSecret = "orchestrator-only-secret-value"

// executionMailboxSnapshot keeps every object a run writes into a mailbox,
// because a finished run deletes the branches that named them.
//
// seen belongs to the watch goroutine until done is closed, and to whoever
// reads it after that: objects stops the watch before it reads, so the two
// never touch the map at once.
type executionMailboxSnapshot struct {
	t       *testing.T
	mailbox string
	stop    chan struct{}
	halt    sync.Once
	done    chan struct{}
	seen    map[string]string
}

// newExecutionMailboxSnapshot starts watching a mailbox and keeps the body of
// every transport blob it ever advertises.
func newExecutionMailboxSnapshot(t *testing.T, rig *executionRig) *executionMailboxSnapshot {
	t.Helper()
	keep := &executionMailboxSnapshot{t: t, mailbox: rig.mailbox,
		stop: make(chan struct{}), done: make(chan struct{}), seen: map[string]string{}}
	go keep.watch()
	t.Cleanup(keep.finish)
	return keep
}

// finish stops the watch after its last collection and waits for it. It is
// safe to call more than once: the scenario calls it through objects, and the
// cleanup calls it again for a scenario that never asked.
func (k *executionMailboxSnapshot) finish() {
	k.halt.Do(func() { close(k.stop) })
	<-k.done
}

// watch copies every blob reachable from a coordination branch until the
// scenario stops it.
func (k *executionMailboxSnapshot) watch() {
	defer close(k.done)
	for {
		select {
		case <-k.stop:
			k.collect()
			return
		case <-time.After(50 * time.Millisecond):
			k.collect()
		}
	}
}

// collect reads what the mailbox advertises right now.
//
// Every read is allowed to fail and is simply skipped: the run this is
// watching deletes its own branches as it finishes with them, so a ref listed
// one moment and gone the next is the ordinary case rather than a fault, and a
// watch that failed the test for it would be failing it for the thing it is
// there to observe.
func (k *executionMailboxSnapshot) collect() {
	listed := executionReadMailbox(k.mailbox, "for-each-ref", "--format=%(refname)", "refs/heads/")
	if listed == "" {
		return
	}
	for _, ref := range strings.Split(listed, "\n") {
		for _, line := range strings.Split(executionReadMailbox(k.mailbox, "ls-tree", "-r", ref), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 3 || k.seen[fields[2]] != "" {
				continue
			}
			k.seen[fields[2]] = executionReadMailbox(k.mailbox, "cat-file", "-p", fields[2])
		}
	}
}

// executionReadMailbox runs one read against a mailbox and answers nothing at
// all when it fails, which is what a watch of a repository somebody else is
// deleting branches in has to do with a failure.
func executionReadMailbox(mailbox string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", mailbox}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// objects is every blob body this watch kept. It ends the watch first, so the
// answer includes a last look at the mailbox and nothing writes to the map
// while it is read.
func (k *executionMailboxSnapshot) objects() []string {
	k.finish()
	bodies := make([]string, 0, len(k.seen))
	for _, body := range k.seen {
		bodies = append(bodies, body)
	}
	return bodies
}

// A local publication failure leaves the failed package unrecorded and lets
// independent packages continue after workers supplied their build outputs.
func TestExecutionOrchestratorPublishFailureKeepsLocalSemantics(t *testing.T) {
	for name, row := range map[string]struct {
		scripts              func(*models.File)
		uncertainPublication bool
	}{
		"the publish command exits non-zero": {
			uncertainPublication: true,
			scripts: func(cfg *models.File) {
				cfg.Scripts["publish"] = models.Script{executionRemotePublishScript +
					` && { [ "$DISPAT_PACKAGE" != ui ] || exit 7; }`}
			},
		},
		"the beforePublish hook fails locally": {
			scripts: func(cfg *models.File) {
				cfg.Scripts["prepublish"] = models.Script{executionPrePublishProbe +
					` && { [ "$DISPAT_PACKAGE" != ui ] || exit 3; }`}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newExecutionOrchestratedPublishRig(t, func(cfg *models.File) {
				space := cfg.Spaces["libs"]
				space.Flow.OnFail = []string{"onfail"}
				cfg.Spaces["libs"] = space
				cfg.Scripts["onfail"] = models.Script{executionOnFailScript}
				row.scripts(cfg)
			})
			workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

			res := rig.release()

			require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.False(t, rig.repo.IsTagged("ui@0.1.0"), "nothing of the failed package was recorded")
			assert.True(t, rig.repo.IsTagged("docs@0.1.0"), "an unrelated package still released")
			if row.uncertainPublication {
				assert.True(t, harness.IsCodePresent(res.Events, executionPublicationUnknownCode),
					"a failed external command leaves its destination outcome unsettled\nstdout:\n%s", res.Stdout)
				assert.True(t, remoteHoldsLock(t, rig.origin), "release exclusion remains while publication may finish")
				assert.NotContains(t, executionProbedPackages(rig, "onfail"), "ui",
					"an unsettled publication does not run its failure hook")
			} else {
				assert.Contains(t, executionFailedStages(res), "publish",
					"the package failed at its prepublication gate\nstdout:\n%s", res.Stdout)
				assert.Equal(t, executionOrchestratorLabel,
					executionProbeValue(t, rig, "onfail", "ui"), "its outcome script ran here")
				assert.False(t, remoteHoldsLock(t, rig.origin), "a definitive prepublication failure releases exclusion")
			}
			assert.Empty(t, executionAuthorizations(res),
				"orchestrator publication needs no worker authorization\nstdout:\n%s", res.Stdout)
			stopAll(t, workers)
		})
	}
}

// The local publish command's exports reach the orchestrator's recorders and
// postPublish hook after the workers' build outputs have been admitted.
func TestExecutionPublishExportsReachTheRecorders(t *testing.T) {
	server, bodies := githubFake(t)
	defer server.Close()
	rig := newExecutionOrchestratedPublishRig(t, func(cfg *models.File) {
		cfg.GitHub = &models.GitHubConfig{
			Enabled: models.Bool(true), APIURL: server.URL,
			Owner: "acme", Repo: "fixture", TokenEnv: executionGitHubTokenEnv,
		}
		cfg.Scripts["publish"] = models.Script{executionRemotePublishScript + ` && ` +
			`printf 'DISPAT_EXPORT_GITHUB=\n' >> "$DISPAT_OUTPUT" && ` +
			`printf 'PUBLISHED_AT=%s\n' "${DISPAT_EXECUTION_NODE:-orchestrator}" >> "$DISPAT_OUTPUT"`}
		cfg.Scripts["postpublish"] = models.Script{
			`printf '%s %s %s\n' probe-postpublish "$DISPAT_PACKAGE" ` +
				`"${DISPAT_OUTPUT_PUBLISHED_AT:-none}" >> "$DISPAT_IT_EXECUTION_LOG"`}
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release(executionGitHubTokenEnv + "=token")

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	published := executionProbeValues(rig, "publish")
	exported := executionProbeValues(rig, "postpublish")
	for _, name := range executionWorkspacePackages {
		assert.Equal(t, published[name], exported[name],
			"%s's postPublish hook read the variable its publisher exported", name)
	}
	assert.Len(t, bodies(), len(executionWorkspacePackages),
		"the orchestrator's own recorder created one release per opted-in package")
	stopAll(t, workers)
}

// executionReleaseTags are the tags a run created as records of a release,
// which is every tag except the exclusion itself.
//
// The release lock is a tag rather than a record, so a scenario asserting
// that nothing was recorded must exclude it from the tag list.
func executionReleaseTags(rig *executionRig) []string {
	var records []string
	for _, tag := range rig.repo.TagList() {
		if strings.HasPrefix(tag, "dispat-release-lock") {
			continue
		}
		records = append(records, tag)
	}
	return records
}

// executionGitHubTokenEnv is the variable the fixture's GitHub recorder reads
// its token from, in the suite's own namespace.
const executionGitHubTokenEnv = "DISPAT_IT_EXECUTION_GH_TOKEN"

// executionProbedPackages is every package one of the fixture's probes fired
// for, sorted, so that a claim about which commands ran is a claim about a set.
func executionProbedPackages(rig *executionRig, probe string) []string {
	var names []string
	for _, run := range rig.runs() {
		if run.Node == executionProbePrefix+probe {
			names = append(names, run.Package)
		}
	}
	return names
}

// publishedInputsFirstNodeCapacity is the first node's slots in
// TestExecutionPublishedPackageInputsAreNotCheckedAgain.
const publishedInputsFirstNodeCapacity = 2

// TestExecutionPublishedPackageInputsAreNotCheckedAgain: `b` is published
// and recorded first, and its announce stage then writes a file into its own
// folder. `z` has a fix of its own and picks up `p`'s version, so its version
// frame waits for `p`'s record and runs after that write. `b`'s folder is
// among the inputs of `b`'s accepted build, but nothing of this run uses that
// build any more, so the check after `z`'s version frame neither reports `b`
// nor stops the run: every package is tagged and the run exits 0.
func TestExecutionPublishedPackageInputsAreNotCheckedAgain(t *testing.T) {
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	announced := filepath.Join("packages", "apps", "b", "announced.txt")
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{
		"build":    {executionRecordingScript},
		"announce": {`[ "$DISPAT_PACKAGE" != b ] || printf 'announced\n' > announced.txt`},
		"gate":     {lockLossWait("[ -f " + harness.ShQuote(repo.Path(announced)) + " ]")},
		"publish":  {"echo publishing"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"core": {Path: models.PathList{"packages/core"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
				Publish: []string{"publish"}}},
		"apps": {Path: models.PathList{"packages/apps"},
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"},
				Announce: []string{"announce"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "z", Provider: "p"}}
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	// Two slots here, so b's announce stage need not wait for the slot p's
	// publication frame holds while its gate waits for that stage.
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv:   executionSecretEnv,
		Concurrency: models.Int(publishedInputsFirstNodeCapacity),
		Workers:     []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:    &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/core/p/package.json", `{"name": "@acme/p", "version": "1.0.0"}`)
	repo.WriteFile("packages/apps/z/package.json",
		`{"name": "@acme/z", "version": "1.0.0", "dependencies": {"@acme/p": "workspace:*"}}`)
	repo.WriteFile("packages/apps/b/package.json", `{"name": "@acme/b", "version": "1.0.0"}`)
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"p", "z", "b"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	repo.WriteFile("packages/apps/b/own.txt", "own\n")
	repo.WriteFile("packages/apps/z/own.txt", "own\n")
	repo.Commit("fix(b,z): changes of their own")
	repo.WriteFile("packages/core/p/change.txt", "change\n")
	repo.Commit("feat(p)^: z follows its provider")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 2)

	res := rig.release()

	stopAll(t, workers)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
		"a published package's inputs are not checked again\nstdout:\n%s", res.Stdout)
	for _, tag := range []string{"b@1.0.1", "p@1.1.0", "z@1.0.1"} {
		assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
	}
	written, err := os.ReadFile(repo.Path(announced))
	require.NoError(t, err, "b's announce stage ran")
	assert.Equal(t, "announced\n", string(written))
}

// failedInputsFirstNodeCapacity is the first node's slots in
// TestExecutionFailedPackageInputsAreNotCheckedAgain: one for p's publication
// frame, whose gate waits for b to settle, and one for b's publication frame
// and then its failure hook.
const failedInputsFirstNodeCapacity = 2

// TestExecutionFailedPackageInputsAreNotCheckedAgain: `b`'s build is
// accepted, and its beforePublish hook then writes into a file of its own
// folder and fails, so `b` fails with its publication never started and its
// failure hook runs. `z` has a fix of its own and picks up `p`'s version, and
// `p`'s gate waits for `b`'s failure hook, so `z`'s version frame runs after
// `b` failed. `b`'s folder is among the inputs of `b`'s accepted build, but
// nothing of this run uses that build any more, so the check after `z`'s
// version frame neither reports `b` nor stops the run: `p` and `z` are
// tagged, and the run exits 1 for `b`'s own failure alone.
func TestExecutionFailedPackageInputsAreNotCheckedAgain(t *testing.T) {
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	settled := filepath.Join(t.TempDir(), "b-settled")
	own := filepath.Join("packages", "apps", "b", "own.txt")
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{
		"build":   {executionRecordingScript},
		"hook":    {`[ "$DISPAT_PACKAGE" != b ] || { printf 'hooked\n' >> own.txt && exit 1; }`},
		"settled": {"printf 'settled\n' > " + harness.ShQuote(settled)},
		"gate":    {lockLossWait("[ -f " + harness.ShQuote(settled) + " ]")},
		"publish": {"echo publishing"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"core": {Path: models.PathList{"packages/core"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
				Publish: []string{"publish"}}},
		"apps": {Path: models.PathList{"packages/apps"},
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"hook"},
				Publish: []string{"publish"}, OnFail: []string{"settled"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "z", Provider: "p"}}
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv:   executionSecretEnv,
		Concurrency: models.Int(failedInputsFirstNodeCapacity),
		Workers:     []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:    &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/core/p/package.json", `{"name": "@acme/p", "version": "1.0.0"}`)
	repo.WriteFile("packages/apps/z/package.json",
		`{"name": "@acme/z", "version": "1.0.0", "dependencies": {"@acme/p": "workspace:*"}}`)
	repo.WriteFile("packages/apps/b/package.json", `{"name": "@acme/b", "version": "1.0.0"}`)
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"p", "z", "b"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	repo.WriteFile(own, "own\n")
	repo.WriteFile("packages/apps/z/own.txt", "own\n")
	repo.Commit("fix(b,z): changes of their own")
	repo.WriteFile("packages/core/p/change.txt", "change\n")
	repo.Commit("feat(p)^: z follows its provider")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 2)

	res := rig.release()

	stopAll(t, workers)
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
		"a failed package's inputs are not checked again\nstdout:\n%s", res.Stdout)
	assert.NotContains(t, res.Stdout, "publication is withheld")
	for _, tag := range []string{"p@1.1.0", "z@1.0.1"} {
		assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
	}
	assert.False(t, repo.IsTagged("b@1.0.1"), "b failed at its beforePublish hook")
	written, err := os.ReadFile(repo.Path(own))
	require.NoError(t, err)
	assert.Equal(t, "own\nhooked\n", string(written), "b's hook wrote into its folder before it failed")
	_, err = os.Stat(settled)
	require.NoError(t, err, "b's failure hook ran")
}

// skippedInputsFirstNodeCapacity is the first node's slots in
// TestExecutionSkippedPackageInputsAreNotCheckedAgain: one for p's
// publication frame, whose gate waits for b's skip hook, one for f's, whose
// gate fails, and one for b's skip hook.
const skippedInputsFirstNodeCapacity = 3

// executionBlockedCode is the warning a package skipped behind a failed
// provider carries.
const executionBlockedCode = "W194"

// TestExecutionSkippedPackageInputsAreNotCheckedAgain: `b` releases only
// because it picks up `f`'s version, so `f`'s failure would withhold it: its
// version frame runs over `f`'s planned version and its build is accepted; `f`'s
// beforePublish gate then fails, so `b` is skipped with W194 and its skip
// hook writes into a file of its own folder. `z` has a fix of its own and
// picks up `p`'s version, and `p`'s gate waits for `b`'s skip hook, so `z`'s
// version frame runs after `b` was skipped. `b`'s folder is among the inputs
// of `b`'s accepted build, but nothing of this run uses that build any more,
// so the check after `z`'s version frame neither reports `b` nor stops the
// run: `p` and `z` are tagged, and the run exits 1 for `f`'s failure alone.
func TestExecutionSkippedPackageInputsAreNotCheckedAgain(t *testing.T) {
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	settled := filepath.Join(t.TempDir(), "b-settled")
	own := filepath.Join("packages", "apps", "b", "own.txt")
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{
		"build": {executionRecordingScript},
		"gate": {`if [ "$DISPAT_PACKAGE" = f ]; then ` +
			lockLossWait(`grep -q ' b ' "$`+executionBuildLogEnv+`"`) + `; exit 1; fi`,
			lockLossWait("[ -f " + harness.ShQuote(settled) + " ]")},
		"skipped": {`[ "$DISPAT_PACKAGE" != b ] || { printf 'hooked\n' >> own.txt && ` +
			"printf 'settled\\n' > " + harness.ShQuote(settled) + "; }"},
		"publish": {"echo publishing"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"core": {Path: models.PathList{"packages/core"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
				Publish: []string{"publish"}}},
		"apps": {Path: models.PathList{"packages/apps"},
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"},
				OnSkip: []string{"skipped"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "z", Provider: "p"}, {Consumer: "b", Provider: "f"}}
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv:   executionSecretEnv,
		Concurrency: models.Int(skippedInputsFirstNodeCapacity),
		Workers:     []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:    &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/core/p/package.json", `{"name": "@acme/p", "version": "1.0.0"}`)
	repo.WriteFile("packages/core/f/package.json", `{"name": "@acme/f", "version": "1.0.0"}`)
	repo.WriteFile("packages/apps/z/package.json",
		`{"name": "@acme/z", "version": "1.0.0", "dependencies": {"@acme/p": "workspace:*"}}`)
	repo.WriteFile("packages/apps/b/package.json",
		`{"name": "@acme/b", "version": "1.0.0", "dependencies": {"@acme/f": "workspace:*"}}`)
	repo.WriteFile(own, "own\n")
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"p", "f", "z", "b"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	repo.WriteFile("packages/apps/z/own.txt", "own\n")
	repo.Commit("fix(z): a change of its own")
	repo.WriteFile("packages/core/f/change.txt", "change\n")
	repo.Commit("feat(f)^: b releases only for its provider")
	repo.WriteFile("packages/core/p/change.txt", "change\n")
	repo.Commit("feat(p)^: z follows its provider")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 2)

	res := rig.release()

	stopAll(t, workers)
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	events := executionEvents(res)
	assert.True(t, harness.IsCodePresentForPackage(events, executionBlockedCode, "b"),
		"b is skipped behind its failed provider\nstdout:\n%s", res.Stdout)
	assert.False(t, harness.IsCodePresent(events, executionIntegrityCode),
		"a skipped package's inputs are not checked again\nstdout:\n%s", res.Stdout)
	assert.NotContains(t, res.Stdout, "publication is withheld")
	for _, tag := range []string{"p@1.1.0", "z@1.0.1"} {
		assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
	}
	assert.Equal(t, 0, repo.TagCount("b@1.0.1")+repo.TagCount("f@1.1.0"), "tags: %v", repo.TagList())
	written, err := os.ReadFile(repo.Path(own))
	require.NoError(t, err)
	assert.Equal(t, "own\nhooked\n", string(written), "b's skip hook wrote into its folder")
	_, err = os.Stat(settled)
	require.NoError(t, err, "b's skip hook ran")
}

// The first node's own result pack: the git command that writes it, the
// first push of a task's claim (the first node's own claims are the first
// task refs it pushes, so the exports before it are not a task's result),
// and the name of the file the pack is written to.
const (
	executionLocalResultPackCommandPattern = "*pack-objects --stdout --revs*"
	executionLocalResultPackArmPattern     = "*push*refs/heads/dispat-task-*"
	executionLocalResultPackFileGlob       = "dispat-local-result-*"
	executionLocalResultPackTempFolder     = "tmp"
	executionLocalResultPackWait           = 60 * time.Second
	executionLocalResultPackPoll           = 50 * time.Millisecond
)

// TestExecutionFirstNodeKeepsItsResultPackOutOfTheCheckout: the first node
// hands the result of a task it runs itself, here a version frame, to its own
// broker as a pack file. While it writes that file, held inside the git
// command that writes it, the file is in the process's temporary folder and
// the checkout being released holds no such file: no capture of the checkout
// (a build's preparation, the check of a package at the repository root or
// under an included root) can read it, and a run killed meanwhile leaves
// nothing in the checkout. The release then publishes as usual.
func TestExecutionFirstNodeKeepsItsResultPackOutOfTheCheckout(t *testing.T) {
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	temporary := filepath.Join(t.TempDir(), executionLocalResultPackTempFolder)
	require.NoError(t, os.MkdirAll(temporary, 0o700))
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{"build": {executionRecordingScript}, "publish": {"echo publishing"}}
	cfg.Spaces = map[string]models.SpaceConfig{
		"apps": {Path: models.PathList{"packages"},
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow:        &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "c", Provider: "a"}}
	cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Concurrency: models.Int(failedInputsFirstNodeCapacity),
		Workers:     []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:    &models.ExecutionTimeoutsConfig{Preflight: 30}}
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/a/package.json", `{"name": "@acme/a", "version": "1.0.0"}`)
	repo.WriteFile("packages/c/package.json",
		`{"name": "@acme/c", "version": "1.0.0", "dependencies": {"@acme/a": "workspace:*"}}`)
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"a", "c"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
		repo.WriteFile(filepath.Join("packages", name, "own.txt"), "own\n")
	}
	repo.Commit("fix(a,c): changes of their own")
	rig := newExecutionRigOver(t, repo, mailbox)
	pack := harness.NewGitFault(t, harness.GitFault{Pattern: executionLocalResultPackCommandPattern,
		ArmAfter: executionLocalResultPackArmPattern, Nth: 1, Hold: true})
	defer pack.Resume()
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)

	started := rig.repo.StartReleaseEnv(rig.env(append(pack.Env(), "TMPDIR="+temporary)...),
		"release", "--return-endpoint", rig.returnURL)
	isHeld := assert.Eventually(t, pack.IsHeld, executionLocalResultPackWait, executionLocalResultPackPoll,
		"the first node writes the result pack of a task it ran itself")
	inCheckout, checkoutErr := filepath.Glob(rig.repo.Path(executionLocalResultPackFileGlob))
	inTemporary, temporaryErr := filepath.Glob(filepath.Join(temporary, executionLocalResultPackFileGlob))
	pack.Resume()
	res := started.Wait()

	worker.stop(t)
	require.NoError(t, errors.Join(checkoutErr, temporaryErr))
	require.True(t, isHeld)
	require.Len(t, append(inCheckout, inTemporary...), 1, "the held command writes the first node's result pack")
	assert.Empty(t, inCheckout, "the result pack is written outside the checkout being released")
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.True(t, rig.repo.IsTagged("a@1.0.1"), "tags: %v", rig.repo.TagList())
	assert.True(t, rig.repo.IsTagged("c@1.0.1"), "tags: %v", rig.repo.TagList())
}

// TestExecutionCommitIncludeHoldingPackageFoldersWithholdsNothing: a
// commit.include path that holds the package folders (the folder they share,
// or the repository root) reaches every package's folder. What a check of a
// package's relevant inputs compares there is the shared files outside every
// package folder that its build captured (§28.6), not another package's
// folder. `a` publishes once `b` was built, so `a`'s record writes `a`'s
// changelog after `b`'s build read the include; `c` picks up `a`'s version,
// so `c`'s version frame writes `c`'s manifest after that too, and `b`'s
// publication waits for that frame, so the check after the frame compares
// `b`'s accepted build. Neither write withholds `b` or fails `c`, and every
// package is published, as a local release of the same plan, which has no
// such check, publishes them. A shared file under the include that something
// else writes once `b` was built is still a changed input: `b` is withheld
// with E227 naming that file alone, after `a` was published.
func TestExecutionCommitIncludeHoldingPackageFoldersWithholdsNothing(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		include string
		shared  string
		foreign bool
	}{
		{name: "the package folders' folder", include: "packages", shared: "packages/shared.json"},
		{name: "the repository root", include: ".", shared: "shared.json"},
		{name: "a shared file in the package folders' folder written by something else", include: "packages",
			shared: "packages/shared.json", foreign: true},
		{name: "a shared file at the repository root written by something else", include: ".",
			shared: "shared.json", foreign: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := harness.New(t)
			mailbox := executionMailbox(t)
			gates := t.TempDir()
			gated := func(name string) string { return harness.ShQuote(filepath.Join(gates, name)) }
			cfg := harness.BaseFile(4, 4)
			bGate := lockLossWait(`grep -q '"1.0.1"' ../c/package.json`)
			if scenario.foreign {
				bGate += " && touch " + gated("b.checking") + " && " + lockLossWait("[ -f "+gated("foreign.done")+" ]")
			}
			gate := `[ "$DISPAT_PACKAGE" != a ] || { ` +
				lockLossWait(`grep -q ' b ' "$`+executionBuildLogEnv+`"`) + `; }; [ "$DISPAT_PACKAGE" != b ] || { ` +
				bGate + "; }"
			cfg.Scripts = map[string]models.Script{
				"build":   {executionRecordingScript},
				"gate":    {gate},
				"publish": {"echo publishing"},
			}
			cfg.Spaces = map[string]models.SpaceConfig{
				"apps": {Path: models.PathList{"packages"},
					AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
					Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
						Publish: []string{"publish"}}},
			}
			cfg.Dependencies = []models.DependencyConfig{{Consumer: "c", Provider: "a"}}
			cfg.Commit = &models.CommitConfig{Include: []string{scenario.include}}
			cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
			cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
				Concurrency: models.Int(failedInputsFirstNodeCapacity),
				Workers:     []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
				Timeouts:    &models.ExecutionTimeoutsConfig{Preflight: 30}}
			repo.WriteConfigModel(cfg)
			repo.WriteFile("packages/a/package.json", `{"name": "@acme/a", "version": "1.0.0"}`)
			repo.WriteFile("packages/b/package.json", `{"name": "@acme/b", "version": "1.0.0"}`)
			repo.WriteFile("packages/c/package.json",
				`{"name": "@acme/c", "version": "1.0.0", "dependencies": {"@acme/a": "workspace:*"}}`)
			repo.WriteFile(scenario.shared, "{}\n")
			repo.Commit("chore: lay out the workspace")
			for _, name := range []string{"a", "b", "c"} {
				tagExecutionBaseline(repo, name, executionPrepareBaseline)
				repo.WriteFile(filepath.Join("packages", name, "own.txt"), "own\n")
			}
			repo.Commit("fix(a,b,c): changes of their own")
			var foreign <-chan error
			if scenario.foreign {
				foreign = startForeignWriter(filepath.Join(gates, "b.checking"),
					repo.Path(strings.Split(scenario.shared, "/")...), filepath.Join(gates, "foreign.done"))
			}
			rig := newExecutionRigOver(t, repo, mailbox)
			workers := rig.startWorkers([]string{executionNode}, 2)

			res := rig.release()

			stopAll(t, workers)
			if foreign != nil {
				require.NoError(t, <-foreign)
			}
			if !scenario.foreign {
				require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
				assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
					"another package's own writes are no change to what this package was built from\nstdout:\n%s",
					res.Stdout)
				for _, tag := range []string{"a@1.0.1", "b@1.0.1", "c@1.0.1"} {
					assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
				}
				return
			}
			require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.True(t, harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, "b"),
				"a shared file written after b's build is a changed input\nstdout:\n%s", res.Stdout)
			assert.Contains(t, res.Stdout, "1 file(s) this package's build read changed after it was built ("+
				scenario.shared+")")
			assert.False(t, repo.IsTagged("b@1.0.1"), "tags: %v", repo.TagList())
			assert.True(t, repo.IsTagged("a@1.0.1"), "a published before b's check; tags: %v", repo.TagList())
		})
	}
}
