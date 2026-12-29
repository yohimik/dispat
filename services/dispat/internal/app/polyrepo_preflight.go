// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// The record preflight of a composed release (CCME SPEC.md §27.7, §27.11):
// every repository's commit, push and branch settings held against what this
// plan will ask of them, once, before any hook, build or publish command.
//
// Each of these settings used to be checked where it is first needed, which is
// just before one package publishes or right after it: a fleet whose third
// repository could not push its release commit published the first two and
// then stopped. Everything the checks read is known once the plan is: which
// repositories release, which of them write a release commit, which write a
// control checkpoint, and which repositories each settlement route commits in.
// The plan is computed under the fleet locks, so this runs under them too; a
// refusal gives them back with nothing built or published.
//
// The checks where each record is written stay where they are. They now guard
// only against something that changed after this preflight.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/globx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	recordPreflightUnfetchableCode = "E340"
	recordPreflightRefusalLogText  = "refusing to release: the fleet's record settings cannot carry out this plan"
	recordPreflightPassedLogText   = "fleet record settings can carry out this plan"
	// recordProblemKeySeparator joins the fields one problem is told apart by;
	// a repository name cannot contain it.
	recordProblemKeySeparator = "\x00"
)

// recordProblem is one reason a repository's record settings cannot carry out
// the plan: the diagnostic code when one applies, the repository, the setting
// to change and what is wrong.
type recordProblem struct {
	code       string
	repository string
	setting    string
	text       string
}

func (p recordProblem) key() string {
	return strings.Join([]string{p.code, p.repository, p.setting}, recordProblemKeySeparator)
}

func (p recordProblem) err() error {
	message := fmt.Sprintf("repository %s %s; change %s", p.repository, p.text, p.setting)
	if p.code == "" {
		return errors.New(message)
	}
	return config.WithDiagnostic(p.code, fmt.Errorf("%s: %s", p.code, message))
}

// repositoryRecordPolicy is what the preflight knows about one repository.
type repositoryRecordPolicy struct {
	isCommitEnabled  bool
	isPushEnabled    bool
	isTagPushEnabled bool
	// branch is the branch a release commit is pushed to, settled for this
	// run: empty when the checkout is detached and states no commit.branch.
	branch string
	// verificationBranch is the branch a peer's remote is asked about before
	// a fleet link pins one of its revisions; empty when none is known.
	verificationBranch string
	// isOwnCommitPolicy is set when the repository's commit policy is written
	// in its own configuration rather than in the control file.
	isOwnCommitPolicy bool
	// isInheritedCommitPolicy is set for a central source with no commit
	// override: it reads the control file's whole commit object.
	isInheritedCommitPolicy bool
	isControl               bool
	// branchRefusal is why run.allowBranch refuses this checkout, empty when
	// it allows it or the repository is not one this run releases from.
	branchRefusal string
}

// commitSetting names one key of the commit policy a repository reads: the
// control file's own `commit`, a central source's override, or the commit
// object of the repository's own configuration. A source that inherits the
// control's policy can be fixed in either place, so both are named, the
// shared one first.
func (p repositoryRecordPolicy) commitSetting(name, key string) string {
	switch {
	case p.isControl:
		return "commit." + key
	case p.isOwnCommitPolicy:
		return "commit." + key + " in " + name + "'s own configuration"
	case p.isInheritedCommitPolicy:
		return "commit." + key + ", or repositoryOverrides." + name + ".commit." + key
	default:
		return "repositoryOverrides." + name + ".commit." + key
	}
}

// releaseRecordNeed is what one releasing package asks of the repositories
// that record it.
type releaseRecordNeed struct {
	pkg   string
	owner string
	// isSourceCommit is set when the owner writes a release commit for it.
	isSourceCommit bool
	// isCheckpoint is set when the control repository commits a checkpoint
	// for it.
	isCheckpoint bool
	// route is its settlement route in a linked fleet, nil when it has none.
	route *recordRoute
	// routeErr is why its route cannot be planned at all.
	routeErr error
}

// recordRoute is one package's settlement route: every repository on it, and
// each hop where one repository records a revision of the next.
type recordRoute struct {
	repositories []string
	hops         []recordHop
}

// recordHop is one fleet link a settlement may write. isRecorded is set when
// the parent's head already pins the child's current head.
type recordHop struct {
	parent, child string
	isRecorded    bool
}

// recordPolicyPlan is the whole input of the preflight.
type recordPolicyPlan struct {
	repositories map[string]repositoryRecordPolicy
	// control names the control repository when it writes checkpoints.
	control  string
	releases []releaseRecordNeed
}

// recordProblems lists every problem the plan meets, each once, sorted by
// repository. It reads no Git and touches nothing, so a table of policies
// tests it.
func recordProblems(in recordPolicyPlan) []recordProblem {
	found := make(map[string]recordProblem)
	add := func(p recordProblem) {
		if _, isSeen := found[p.key()]; !isSeen {
			found[p.key()] = p
		}
	}
	isWriting := make(map[string]bool, len(in.repositories))
	for _, need := range in.releases {
		if need.isSourceCommit {
			isWriting[need.owner] = true
		}
	}
	for _, need := range in.releases {
		owner := in.repositories[need.owner]
		if need.isSourceCommit && owner.isPushEnabled && owner.branch == "" {
			add(detachedPushProblem(need.owner, owner, "a release commit for "+need.pkg))
		}
		if need.isCheckpoint && in.control != "" {
			addCheckpointProblems(add, in, need, owner)
		}
		if need.routeErr != nil {
			code := config.DiagnosticCode(need.routeErr)
			if code == "" {
				code = config.DiagnosticBoundary
			}
			add(recordProblem{code: code, repository: need.owner, setting: "the fleet links or repositoryBaselines",
				text: "cannot settle the fleet links of " + need.pkg + ": " + need.routeErr.Error()})
		}
		if need.route != nil && owner.isCommitEnabled {
			addRouteProblems(add, in, need, isWriting)
		}
	}
	for name, policy := range in.repositories {
		if policy.branchRefusal != "" {
			add(recordProblem{repository: name,
				setting: "run.allowBranch, or " + policy.commitSetting(name, "branch") + " for a detached checkout",
				text:    "is refused by its branch guard: " + policy.branchRefusal})
		}
	}
	problems := make([]recordProblem, 0, len(found))
	for _, p := range found {
		problems = append(problems, p)
	}
	sort.Slice(problems, func(i, j int) bool {
		if problems[i].repository != problems[j].repository {
			return problems[i].repository < problems[j].repository
		}
		return problems[i].key() < problems[j].key()
	})
	return problems
}

// detachedPushProblem is §27.7's E337: a detached repository that must push a
// branch and states none.
func detachedPushProblem(name string, policy repositoryRecordPolicy, what string) recordProblem {
	return recordProblem{code: "E337", repository: name, setting: policy.commitSetting(name, "branch"),
		text: "is detached and must push " + what + ", but names no branch to push it to"}
}

// addCheckpointProblems checks what a control checkpoint for one release
// needs: a branch to push it on, and a source release the source's own remote
// will hold, because a pushed control branch must never name a revision
// nobody can fetch.
func addCheckpointProblems(add func(recordProblem), in recordPolicyPlan, need releaseRecordNeed, owner repositoryRecordPolicy) {
	control := in.repositories[in.control]
	if !control.isPushEnabled {
		return
	}
	if control.branch == "" {
		add(detachedPushProblem(in.control, control, "a control checkpoint for "+need.pkg))
	}
	if !owner.isPushEnabled && !owner.isTagPushEnabled {
		add(recordProblem{code: recordPreflightUnfetchableCode, repository: need.owner, setting: owner.commitSetting(need.owner, "push"),
			text: "does not push its release records, but repository " + in.control +
				" pushes a checkpoint naming its release of " + need.pkg +
				"; nobody could fetch the revision that checkpoint pins"})
	}
}

// addRouteProblems checks one settlement route the way settling it would:
// every repository on it records commits (§27.11, all or nothing), every one
// that pushes a new link has a branch, and every link a pushing repository
// writes pins a revision its target's remote will hold.
func addRouteProblems(add func(recordProblem), in recordPolicyPlan, need releaseRecordNeed, isWriting map[string]bool) {
	for _, name := range need.route.repositories {
		if !in.repositories[name].isCommitEnabled {
			add(recordProblem{code: config.DiagnosticBoundary, repository: name,
				setting: in.repositories[name].commitSetting(name, "enabled") + ", or repositoryBaselines",
				text:    "has release commits disabled, but package " + need.pkg + " needs it to record a fleet link"})
		}
	}
	children := make(map[string][]recordHop)
	for _, hop := range need.route.hops {
		children[globx.Fold(hop.parent)] = append(children[globx.Fold(hop.parent)], hop)
	}
	settles := make(map[string]bool)
	var isSettling func(name string) bool
	isSettling = func(name string) bool {
		key := globx.Fold(name)
		if done, isKnown := settles[key]; isKnown {
			return done
		}
		settles[key] = false
		for _, hop := range children[key] {
			if !hop.isRecorded || isWriting[hop.child] || isSettling(hop.child) {
				settles[key] = true
			}
		}
		return settles[key]
	}
	for _, hop := range need.route.hops {
		parent := in.repositories[hop.parent]
		if !parent.isPushEnabled || !isSettling(hop.parent) {
			continue
		}
		if parent.branch == "" {
			add(detachedPushProblem(hop.parent, parent, "the fleet link package "+need.pkg+" records in it"))
		}
		child := in.repositories[hop.child]
		switch {
		case child.verificationBranch == "":
			add(recordProblem{code: recordPreflightUnfetchableCode, repository: hop.child,
				setting: child.commitSetting(hop.child, "branch") + ", or a branch in the fleet roster",
				text: "has no branch to verify the revision repository " + hop.parent +
					" pins for package " + need.pkg + " against"})
		case (isWriting[hop.child] || isSettling(hop.child)) && !child.isPushEnabled:
			add(recordProblem{code: recordPreflightUnfetchableCode, repository: hop.child, setting: child.commitSetting(hop.child, "push"),
				text: "does not push the commit it writes for this release, but repository " + hop.parent +
					" pushes a fleet link to it for package " + need.pkg + "; nobody could fetch the revision that link pins"})
		}
	}
}

// preflightRecordPlan verifies the fixed release paths before receipt recovery
// or execution can write any records for this plan.
func (w *workspaceRecorder) preflightRecordPlan(ctx context.Context, pl *plan.Plan) error {
	w.setLinkPlan(pl)
	if err := w.verifyPlannedHeads(pl); err != nil {
		w.app.logError("repository changed after workspace composition", err)
		return err
	}
	if err := w.verifyPushBranches(ctx, pl); err != nil {
		w.app.logError("source repository verification failed", err)
		return err
	}
	return w.checkRecordPolicy(ctx, pl)
}

// checkRecordPolicy runs the preflight over one plan and refuses it, in one
// error and one line, when any repository's settings cannot carry it out.
func (w *workspaceRecorder) checkRecordPolicy(ctx context.Context, pl *plan.Plan) error {
	in, err := w.recordPolicyPlan(ctx, pl)
	if err != nil {
		w.app.logError(recordPreflightRefusalLogText, err)
		return err
	}
	problems := recordProblems(in)
	if len(problems) == 0 {
		if log := appLogAt(w.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(recordPreflightPassedLogText,
				logger.Int("releases", len(in.releases)),
			)
		}
		return nil
	}
	errs := make([]error, 0, len(problems))
	var codes, repositories, settings []string
	for _, p := range problems {
		errs = append(errs, p.err())
		if p.code != "" && !slices.Contains(codes, p.code) {
			codes = append(codes, p.code)
		}
		if !slices.Contains(repositories, p.repository) {
			repositories = append(repositories, p.repository)
		}
		settings = append(settings, p.setting)
	}
	refusal := errors.Join(errs...)
	fields := []logger.Field{
		logger.Err(refusal),
		logger.Int("problems", len(problems)),
		logger.Strs("repositories", repositories),
		logger.Strs("settings", settings),
	}
	if len(codes) > 0 {
		fields = append(fields, logger.Str("code", codes[0]), logger.Strs("codes", codes))
	}
	logbridge.FromZerolog(w.app.log).Error(recordPreflightRefusalLogText, fields...)
	return refusal
}

// recordPolicyPlan reads what the preflight needs from the fleet and the plan.
// It runs after verifyPushBranches, which settled each push branch.
func (w *workspaceRecorder) recordPolicyPlan(ctx context.Context, pl *plan.Plan) (recordPolicyPlan, error) {
	in := recordPolicyPlan{repositories: make(map[string]repositoryRecordPolicy, len(w.ordered))}
	selected := w.selectedRepositories(pl)
	for _, r := range w.ordered {
		policy := repositoryRecordPolicy{
			isCommitEnabled: r.repo.Commit.IsEnabled(), isPushEnabled: r.repo.Commit.IsPushEnabled(),
			isTagPushEnabled: r.repo.Commit.IsTagPushEnabled(), branch: r.branch,
			isOwnCommitPolicy: r.repo.Imported && !r.repo.Control, isControl: r.repo.Control,
			isInheritedCommitPolicy: !r.repo.Imported && !r.repo.Control &&
				w.app.cfg.RepositoryOverrides[r.repo.Name].Commit == nil,
		}
		policy.verificationBranch, _ = w.verificationBranch(r)
		// The entry is judged whatever the plan selects, as a single
		// repository's guard is: it is where the release was started.
		if selected[r.repo.Name] || r.repo.Entry {
			if err := r.checkBranchAllowed(ctx); err != nil {
				policy.branchRefusal = err.Error()
			}
		}
		in.repositories[r.repo.Name] = policy
	}
	linked := w.app.workspace.IsLinked()
	control := w.byName[config.ControlRepository]
	if control != nil && !linked && control.repo.Commit.IsEnabled() {
		in.control = control.repo.Name
	}
	for _, rel := range pl.Releasing() {
		owner := w.byName[rel.Pkg.Repository]
		if owner == nil {
			return in, fmt.Errorf("missing repository owner for %s", rel.Pkg.Name)
		}
		need := releaseRecordNeed{pkg: rel.Pkg.Name, owner: owner.repo.Name}
		var err error
		if need.isSourceCommit, err = w.releaseCommitNeeded(ctx, owner, rel); err != nil {
			return in, err
		}
		if in.control != "" && !owner.repo.Control {
			if need.isCheckpoint, err = checkpointNeeded(ctx, control, owner, rel, need.isSourceCommit); err != nil {
				return in, err
			}
		}
		route, routeErr := w.planLinks(rel)
		switch {
		case routeErr != nil:
			need.routeErr = routeErr
		case route != nil:
			if need.route, err = recordRouteOf(ctx, route); err != nil {
				return in, err
			}
		}
		in.releases = append(in.releases, need)
	}
	return in, nil
}

// recordRouteOf turns a settlement route into its hops, reading whether each
// parent already pins its child's current head.
func recordRouteOf(ctx context.Context, route *settlePlan) (*recordRoute, error) {
	out := &recordRoute{repositories: route.order}
	var walk func(node *settleNode) error
	walk = func(node *settleNode) error {
		if len(node.children) == 0 {
			return nil
		}
		head, err := node.record.git.HeadSHA(ctx)
		if err != nil {
			return fmt.Errorf("repository %s: reading its head: %w", node.record.repo.Name, err)
		}
		paths := make([]string, 0, len(node.children))
		for _, child := range node.children {
			paths = append(paths, child.path)
		}
		recorded, err := node.record.git.GitlinksAtPaths(ctx, head, paths)
		if err != nil {
			return fmt.Errorf("repository %s: reading its fleet links: %w", node.record.repo.Name, err)
		}
		for _, child := range node.children {
			childHead, err := child.record.git.HeadSHA(ctx)
			if err != nil {
				return fmt.Errorf("repository %s: reading its head: %w", child.record.repo.Name, err)
			}
			out.hops = append(out.hops, recordHop{parent: node.record.repo.Name, child: child.record.repo.Name,
				isRecorded: recorded[child.path] == childHead})
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return out, walk(route.root)
}
