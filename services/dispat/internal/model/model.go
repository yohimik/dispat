// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

// Package model holds the domain types shared across the tool.
package model

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yohimik/dispat/pkg/ccme"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/ignore"
)

// Versioning is a space's versioning mode: how the versions of the space's
// packages relate to each other.
type Versioning string

const (
	// VersioningIndependent computes every package's version from its own
	// history alone. The default and the zero value.
	VersioningIndependent Versioning = "independent"
	// VersioningFixed keeps every package of the space on one shared version:
	// a change to any package releases every package of the space at the same
	// next version, computed as if the whole space were one package (single
	// prerelease train included). Commit and file scopes still decide which
	// changelog entries a package receives; a package released only to keep
	// the versions aligned gets a single "no changes" changelog entry.
	VersioningFixed Versioning = "fixed"
	// VersioningFixedSparse computes the space version exactly like
	// VersioningFixed, but a package with no changes of its own keeps its
	// previous version and is not released; changed packages release at the
	// shared version.
	VersioningFixedSparse Versioning = "fixedSparse"
	// VersioningFixedMajorMinor shares the major and minor across the group:
	// a minor or major release moves every member to the same next version,
	// while patch releases stay each package's own.
	VersioningFixedMajorMinor Versioning = "fixedMajorMinor"
	// VersioningFixedMajorMinorSparse shares the major and minor exactly like
	// VersioningFixedMajorMinor, but a package with no changes of its own
	// keeps its previous version instead of riding along.
	VersioningFixedMajorMinorSparse Versioning = "fixedMajorMinorSparse"
	// VersioningFixedMajor shares the major alone: a major release moves every
	// member to the same next version, while minor and patch releases stay
	// each package's own.
	VersioningFixedMajor Versioning = "fixedMajor"
	// VersioningFixedMajorSparse shares the major exactly like
	// VersioningFixedMajor, but a package with no changes of its own keeps its
	// previous version instead of riding along.
	VersioningFixedMajorSparse Versioning = "fixedMajorSparse"
	// VersioningNone keeps the space's packages outside the release flow
	// entirely: they are never versioned, tagged, changelogged or published.
	// They exist to run scripts, and may depend on releasable packages, while
	// a releasable package must not depend on them.
	VersioningNone Versioning = "none"
)

// SharedVersioningDepth is the depth at which a group shares the whole
// version: MAJOR, MINOR and PATCH all held in common. It is the maximum a
// SharedDepth can reach, and the planner reads it rather than a bare 3.
const SharedVersioningDepth = 3

// SharedDepth is how many leading version components the mode keeps equal
// across a versioning group: 3 for fixed (the whole version), 2 for
// fixedMajorMinor, 1 for fixedMajor, 0 for independent and for any
// unrecognised value.
//
// It is the one number the planner needs from a mode. Everything else about
// partial sharing follows from it: a bump reaching the shared depth moves the
// whole group, a smaller one is the package's own business, and a member
// joining the group adopts the leading components and zeroes the rest.
func (v Versioning) SharedDepth() int {
	switch v {
	case VersioningFixed, VersioningFixedSparse:
		return SharedVersioningDepth
	case VersioningFixedMajorMinor, VersioningFixedMajorMinorSparse:
		return 2
	case VersioningFixedMajor, VersioningFixedMajorSparse:
		return 1
	default:
		return 0
	}
}

// IsSparse reports whether a member with no changes of its own stays at its
// previous version instead of riding along when the group's shared part moves.
func (v Versioning) IsSparse() bool {
	switch v {
	case VersioningFixedSparse, VersioningFixedMajorMinorSparse, VersioningFixedMajorSparse:
		return true
	default:
		return false
	}
}

// IsShared reports whether the mode versions its package as part of a group,
// which is exactly the modes that hold some leading part of the version in
// common.
func (v Versioning) IsShared() bool { return v.SharedDepth() > 0 }

// IsReleasable reports whether the mode's packages take part in the release
// flow at all. Only VersioningNone says no: its packages exist to run
// scripts and are never versioned, tagged or published.
func (v Versioning) IsReleasable() bool { return v != VersioningNone }

// Sharing is one axis of a versioning group's rule beside its mode: whether
// the group's members also hold their prerelease counter, or the channel they
// sit on, in common.
//
// The zero value reads as SharingFixed, which is what a group declared as a
// bare mode has always done, so a configuration that names neither axis plans
// exactly as it did before the axes existed.
type Sharing string

const (
	// SharingFixed holds the axis in common across the group.
	SharingFixed Sharing = public.SharingFixed
	// SharingIndependent leaves the axis to each member.
	SharingIndependent Sharing = public.SharingIndependent
)

// IsIndependent reports whether the axis belongs to each member rather than
// to the group.
func (s Sharing) IsIndependent() bool { return s == SharingIndependent }

// IsShared is IsIndependent's complement, written out because the planner
// reads the question both ways round and a negated call at the point of use
// reads as a double negative.
func (s Sharing) IsShared() bool { return !s.IsIndependent() }

// String spells the axis as configuration writes it, with the zero value
// rendered as the default it means rather than as nothing at all: a log line
// saying an axis is empty tells a reader less than one saying it is fixed.
func (s Sharing) String() string {
	if s == "" {
		return string(SharingFixed)
	}
	return string(s)
}

// StageRelation is a space's resolved `isBuildWaitingPublish`: what the
// consumers of its packages wait for, and what one of its packages failing
// does to them. The ladder has already answered by the time a Space exists, so
// this is a value rather than a pointer and every reader asks it a question
// instead of re-deriving a default.
//
// The zero value is the relation a workspace that never states the key is
// under: a consumer waits for the provider's build, and a failed provider
// leaves a consumer's own release reason standing.
type StageRelation struct {
	// Build is what a consumer's version and build stage waits for.
	Build public.StageWait
	// IsBlocking is whether a package of this space that failed or was skipped
	// skips its consumers whatever release reason they carry of their own.
	IsBlocking bool
}

// NewStageRelation resolves a configured relation onto the two values every
// reader asks about. It is the one place an unstated isBlocking is filled in
// with what its wait implies, so no reader downstream has to know that only
// `publish` blocks unasked. Nil-safe: a ladder nobody wrote the key on
// resolves to the default relation.
func NewStageRelation(configured *public.StageRelation) StageRelation {
	return StageRelation{
		Build:      configured.ResolveBuildWait(),
		IsBlocking: configured.IsProviderBlocking(),
	}
}

// IsBuildWaitingBuild reports whether a consumer's first task waits for this
// provider's build. It is the question the task graph asks first, and the one
// a `none` relation answers no to: nothing the provider builds reaches the
// consumer's build, so there is nothing for it to wait for.
func (r StageRelation) IsBuildWaitingBuild() bool { return r.Build != public.StageWaitNone }

// IsBuildWaitingPublish reports whether a consumer's first task waits for this
// provider's publish as well. It implies IsBuildWaitingBuild, because a
// provider publishes what it built.
func (r StageRelation) IsBuildWaitingPublish() bool { return r.Build == public.StageWaitPublish }

// IsDefault reports whether this is the relation every space has until a
// configuration says otherwise. It exists so the resolved-package log line can
// stay the line it always was for a workspace that never states the key, and
// name the relation exactly where one was stated.
func (r StageRelation) IsDefault() bool {
	return r.Build != public.StageWaitNone && !r.IsBuildWaitingPublish() && !r.IsBlocking
}

// Space groups packages that share build and publish behaviour. A package
// whose configuration overrides its space's carries its own Space value — a
// derived copy with the overrides applied — so every consumer of Space reads
// per-package behaviour without knowing overrides exist; Name always stays
// the configured space's name.
// AliasTag is one resolved alias tag: the template a release is additionally
// written under, whether it moves, which channels it applies to, and whether
// it may overwrite a ref that already exists.
//
// Aliases are write-only. Nothing parses one, so none of them can ever become
// a package's baseline; discovery refuses a configuration where one could be
// read back as some package's release tag.
type AliasTag struct {
	Format   string
	Moving   bool
	Channels []string
	Force    bool
}

// AdoptPublished is a package's resolved policy for a destination that
// already holds the planned version.
type AdoptPublished struct {
	IsDisabled   bool
	VerifyScript []string
}

type Space struct {
	Name string
	// Repository identifies the owning repository in a composed workspace.
	// Empty is the legacy single-repository identity.
	Repository string
	RepoRoot   string
	// GroupIdentity is the repository-qualified identity used internally by
	// the planner for an imported repository's local version group. The
	// authored VersionGroup stays unchanged for selectors, scripts and output.
	// Empty means VersionGroupName is already the planner identity.
	GroupIdentity string
	// Path of the space's primary folder — the first configured path —
	// relative to the monorepo root. A space may spread over several folders;
	// every direct sub-folder of each is a package, unless a .dispatexclude
	// file in that folder excludes it. The full list lives in the
	// configuration; the domain carries only the primary, because that is
	// the one folder space-level behaviour anchors to.
	Path string
	// Dir is the primary folder resolved against the monorepo root: where
	// the space's own scripts run. The login is the one script that belongs
	// to the space rather than to a package, so it needs a folder no
	// member's location can decide — see the login gate in internal/release.
	//
	// A standalone package is its own space, so its Dir is its package
	// folder. That is what makes this field worth carrying: the parent of a
	// member is a space folder for a space package and one level too high
	// for a standalone one, so it cannot be derived from a package.
	Dir string
	// Versioning is how versions relate across the space's packages; the zero
	// value means VersioningIndependent.
	Versioning Versioning
	// VersionGroup is the shared-versioning group key the planner groups by:
	// the referenced versionGroups entry (or another space's group) when
	// configuration names one, the space's own name otherwise. The zero
	// value means the space's own group. Only read when Versioning is
	// shared.
	VersionGroup string
	// CounterSharing and ChannelSharing are the group's other two sharing
	// axes, carried here beside the mode for the same reason the mode is:
	// every member needs the whole rule, and a package resolves its copy
	// through the group it joined. Both are the group's, never the member's,
	// so every member of one group carries the same pair. Only read when
	// Versioning is shared.
	CounterSharing Sharing
	ChannelSharing Sharing
	// Scripts is the effective script map of the package this Space was
	// derived for: the file's scripts, overlaid with the space's, overlaid
	// with the package's, keyed by the name the nearest layer that declared it
	// wrote and holding the commands each name binds — one, or a sequence run
	// in order. Script resolves a name against it, folding.
	// It is what every script name resolves through — the flow entries below
	// were resolved from it, and `dispat run <name>` looks the name up here,
	// executing its commands inside each changed package that has one, in
	// topological order, with the package's full DISPAT_* environment.
	Scripts           map[string]public.Script
	ScriptGroups      map[string]public.ScriptGroupConfig
	StageScriptGroups map[string][]ScriptSpan
	// Env is the static environment of this package's scripts: the
	// configuration's env layers (top level, space, space folder file, package
	// overrides) merged key by key and flattened to sorted KEY=value pairs,
	// keys spelled exactly as the file wrote them. Script execution places
	// these before the computed DISPAT_* variables — so a static key can never
	// shadow a computed one — and expands $NAME references in the values
	// against the computed set and the process environment.
	Env []string
	// ProviderRelation is what this space imposes on the consumers of its
	// packages: what their version and build stage waits for, and whether one
	// of this space's packages failing skips them unconditionally. See
	// StageRelation; the zero value is the relation the key's `false` has
	// always named.
	ProviderRelation StageRelation
	// RevertOnFail: when true, all local changes inside the package folder
	// are rolled back (tracked files restored, untracked files removed) if
	// the package fails during its version, build or publish stage.
	RevertOnFail            bool
	AdoptPublished          AdoptPublished
	PublishOrderKinds       []DepKind
	PublishOrderKindsSet    bool
	PublishBlockingKinds    []DepKind
	PublishBlockingKindsSet bool
	// BuildScript, PublishScript and VersionScript are sequences of resolved
	// shell commands (not script names) executed in order inside the package
	// folder. Any of them may be empty: the corresponding pipeline stage still
	// runs (with tags, changelogs and ordering intact) but executes no shell
	// command. A failing command stops its sequence and fails the stage.
	// VersionScript runs right before a consumer's build, only when the
	// consumer is released because of provider updates — its job is syncing
	// manifests (package.json, go.mod, ...) to the new provider versions.
	BuildScript   []string
	PublishScript []string
	VersionScript []string
	// TestScript is the optional test stage's command sequence, run after
	// the build and before the publish: its job is checking what the build
	// produced. Any of its three sequences gives the package a test stage;
	// with none of them the package has no test stage at all.
	TestScript []string
	// VersionStage is the name the version stage runs under, which is the key
	// that configured it: `propagate` for flow.propagate, autoPropagate or a
	// propagate hook, `version` otherwise. It is what DISPAT_STAGE, the
	// failed stage, the events and the hook names report; the stage itself is
	// the same stage under either name.
	VersionStage VersionStage
	// SignScript is the optional sign stage's command sequence: the first
	// stage of a package's release, before the version stage and the build,
	// whose job is writing the package's own version. Any of the three sign
	// sequences, or AutoSign, gives the package a sign stage; with none of
	// them the package has no sign stage at all.
	SignScript []string
	// LoginScript runs once per space, before the first publish of any of the
	// space's packages; every other publish of the space waits for it. Its
	// job is authentication (npm login, docker login, ...), which is why it is
	// per space and not per package, and why a failure fails every publish in
	// the space: none of them could have succeeded.
	LoginScript []string
	// AnnounceScript is a fourth per-package stage, run after a successful
	// publish (and its postPublish hook). Its job is pushing the release out
	// to update channels — a Slack message, a Discord webhook, a docs feed —
	// which is why it receives the release-notes variables
	// (DISPAT_BREAKING_CHANGES / DISPAT_FEATURES / DISPAT_FIXES) alongside the
	// full stage environment, and why the whole frame — both hooks included —
	// only warns on failure: the release is out, and a failed announcement
	// must not report it as unpublished.
	AnnounceScript []string
	// The hooks. Each is a sequence of resolved commands run around a stage of
	// every package in the space; an empty hook is a no-op. The Before*/Post*
	// hooks up to BeforePublish fail the package's release when they fail —
	// they exist to gate it. PostPublish runs after a successful publish and
	// only warns: the release is out, failing the package would misreport it.
	BeforeAllScript      []string // before the package's first stage
	BeforeSignScript     []string
	PostSignScript       []string
	BeforeVersionScript  []string
	PostVersionScript    []string
	BeforeBuildScript    []string
	PostBuildScript      []string
	BeforeTestScript     []string
	PostTestScript       []string
	BeforePublishScript  []string
	PostPublishScript    []string
	BeforeAnnounceScript []string // warn-only, like the announce stage they bracket
	PostAnnounceScript   []string
	// The outcome scripts. OnFailScript runs once when a package of the space
	// fails at any stage (version, build, publish — a failing hook, recorder
	// or tag included); OnSkipScript runs once when the package is skipped
	// because a provider failed or was skipped. Both observe an outcome that
	// has already settled, so they only warn on failure, and both receive the
	// full package environment plus the specifics: DISPAT_FAILED_STAGE and
	// DISPAT_ERROR for a failure, DISPAT_BLOCKED_BY for a skip.
	OnFailScript []string
	OnSkipScript []string
	// TagFormat is the release tag template for this space, e.g.
	// "{name}@{version}" or "services/{name}@v{version}". Empty means the
	// repository default. It lives on the space rather than the repository
	// because the convention usually follows the toolchain a group of
	// packages ships with, and a monorepo mixing two of them is the case
	// worth supporting.
	TagFormat string
	// AliasTags are the extra tags each release of this space is written
	// under, resolved through the same override ladder as TagFormat. They are
	// only ever written: nothing reads a tag back through them.
	AliasTags []AliasTag
	// BuildOutputs are the paths a successful build of this package produces
	// and its consumers, or its own publish stage, need, resolved through the
	// same ladder as AliasTags and replaced whole by the nearest level that
	// stated any. They are literal paths relative to the package folder,
	// slash-separated, and usually ignored by Git, which is the whole reason
	// they have to be declared rather than discovered. Empty means the
	// package's build leaves nothing anyone else has to see.
	BuildOutputs []string
	// BuildPlatforms are the node platforms allowed to run this package's
	// build and publish, in Go's GOOS/GOARCH spelling. Empty means any node,
	// so a workspace that never says otherwise places its work anywhere.
	BuildPlatforms []string
	// RunOnly is where this package's build and publish frames may be placed,
	// resolved through the same ladder as BuildPlatforms. nil is the level
	// nobody stated, which reads as "both" through the nil-safe resolvers, so
	// a workspace that never says otherwise is placed wherever there is room.
	RunOnly  *public.RunOnly
	Runtime  *public.Runtime  `json:"runtime,omitempty"`
	Runtimes *public.Runtimes `json:"runtimes,omitempty"`
	Mining   *public.Mining   `json:"mining,omitempty"`
	// AutoVersion is the space's resolved native manifest-rewriting policy
	// for the version stage; nil means the feature is off and manifest
	// syncing stays the VersionScript's job alone.
	AutoVersion *AutoVersion
	// AutoSign is the space's resolved sign-stage policy: the native write of
	// each package's own version. nil means off. When it is on, AutoVersion
	// never writes the own version (its WriteVersion is false), so the sign
	// stage is the one writer of it.
	AutoSign *AutoSign
	// UserStages are the stages the flow defines beyond the built-in ones,
	// resolved to commands, sorted by name. Each runs under its own name, with
	// its before and post hooks, and is placed the way the build is unless the
	// order puts it after the records.
	UserStages []UserStage
	// StageLabels are the display names the flow gives stages, keyed by the
	// name the stage runs under. DISPAT_STAGE and the hook names keep the
	// stage name; the logs, the events and the summary show the label.
	StageLabels map[string]string
	// StageGraph is the package graph of §13.11: every stage the package has,
	// the record included, and the precedence edges the flow's constraints,
	// the default chain and the engine's own needs resolve to. Empty for a
	// space built by hand, which runs its stages in the default chain, and
	// for a package whose configuration no order realises, whose refusals
	// StageRefusals carries.
	StageGraph StageGraph
	// StageRefusals are the diagnostics the package's configuration was
	// refused with, in the order §19.2a gives them; nil when StageGraph was
	// resolved. They are carried rather than returned so that every package
	// of the workspace is read before the first is refused, and the refusals
	// are reported by package name.
	StageRefusals []StageDiagnostic
}

// UserStage is one stage a flow defines: its name, its commands and the two
// hooks that bracket it.
type UserStage struct {
	Name     string
	Commands []string
	// BeforeHook and PostHook are the resolved `before<Name>` and
	// `post<Name>` entries.
	BeforeHook []string
	PostHook   []string
}

// Title is the stage name as it appears inside its hook names.
func (s UserStage) Title() string { return public.FlowStageTitle(s.Name) }

// FindUserStage answers the user stage of this name, if the flow defines one.
func (s *Space) FindUserStage(name string) (UserStage, bool) {
	for _, stage := range s.UserStages {
		if stage.Name == name {
			return stage, true
		}
	}
	return UserStage{}, false
}

// VersionStage is the name a package's version stage runs under. The stage
// has two names because it is two descriptions of one job: it propagates the
// versions a package takes from its providers into the package's files.
type VersionStage string

// The two names of the version stage. The zero value reads as StageVersion,
// so a space built by hand keeps the name every release has used.
const (
	StageVersion   VersionStage = "version"
	StagePropagate VersionStage = "propagate"
)

// String is the stage name as DISPAT_STAGE carries it.
func (s VersionStage) String() string {
	if s == "" {
		return string(StageVersion)
	}
	return string(s)
}

// Title is the stage name as it appears inside a hook name: "beforeVersion"
// or "beforePropagate".
func (s VersionStage) Title() string {
	name := s.String()
	return strings.ToUpper(name[:1]) + name[1:]
}

// AutoSign is a space's resolved autoSign policy: which of a package's
// manifests the sign stage scans for the package's own version field.
type AutoSign struct {
	// Manifests is the scan's scope: the package's root manifests or every
	// manifest under it. Only the package's own manifests are written either
	// way. ScopeNone is never resolved here.
	Manifests ManifestScope
}

// Script resolves one of the package's effective scripts by name, matching
// case-insensitively. The map keeps the case each layer's file wrote, and the
// name reaching here comes from somewhere else again — a command line, a flow
// entry, another file's autoVersion.syncLock — so the two are never asked to
// agree on capitals.
func (s *Space) Script(name string) (public.Script, bool) {
	return public.ScriptBindings{Scripts: s.Scripts, Groups: s.ScriptGroups}.Script(name)
}

// ManifestScope is how much of a package the parsing strategy covers.
type ManifestScope string

// The three manifest scopes. ScopeNone turns the parsing strategy off, which
// leaves the replace rules and syncLock as the whole of the version stage.
const (
	ScopeRoot ManifestScope = "root"
	ScopeAll  ManifestScope = "all"
	ScopeNone ManifestScope = "none"
)

// AutoVersion is a space's resolved autoVersion policy: which declarations
// the version stage rewrites natively (§9.4) and what it writes.
//
// Two strategies live here and either may be off. The parsing one reads the
// package's manifests and rewrites the declarations naming a workspace
// provider; the replacing one replaces literal text in whatever files the
// rules point at, parsing nothing. With both off the block still schedules a
// version task, which is how a space asks for syncLock and nothing else.
type AutoVersion struct {
	// Manifests is the parsing strategy's scope: the package's root
	// manifests, every manifest under it, or none at all.
	Manifests ManifestScope
	// Replace are the resolved literal replacement rules; empty means the
	// replacing strategy is off.
	Replace []ReplaceRule
	// Kinds are the manifest fields eligible for rewriting; always fully
	// populated (all four kinds when the config named none).
	Kinds map[DepKind]bool
	// Only restricts rewriting to declarations of these provider packages;
	// nil means every workspace provider. The names are folded, so a lookup
	// folds the provider's name too.
	Only map[string]bool
	// OnlyUpdated restricts rewriting to declarations naming a provider this
	// run releases. Without it a declaration that had fallen behind a provider
	// released earlier catches up too (W197), which is usually what a release
	// wants and is not always what a standalone invocation does. Only is an
	// allowlist of packages; this is a question about the run.
	OnlyUpdated bool
	// NameSubstring additionally matches a declared name onto the package
	// whose folder name equals its last /- or :-separated segment, for
	// packages whose manifests declare no name the workspace can learn.
	NameSubstring bool
	// Match are the declared-range globs eligible for rewriting; empty means
	// any. A range matching none of the globs — a hand-pinned version — is
	// left alone.
	Match []string
	// Range is the write policy: "caret" (also the empty default), "tilde",
	// "exact", a {version} template, or a verbatim literal.
	Range string
	// WriteVersion also rewrites the package's own manifest version field.
	WriteVersion bool
	// SyncLock are resolved shell commands run inside the package folder
	// after its manifests changed, between version and build.
	SyncLock []string
	// SyncLockConcurrency is the space's vote for the run-wide syncLock
	// budget; 0 means the default of 1.
	SyncLockConcurrency int
}

// ReplaceRule is one resolved literal replacement: which files it applies to
// and the templated text it looks for and writes.
type ReplaceRule struct {
	Files       []string
	Find, Write string
}

// IsReconciling reports whether either strategy has work to do. When it does
// not, the version stage still runs and syncLock still runs with it: a space
// asking only for a lock-file refresh has no manifest change to key off, so
// gating on one would mean it never fired. Nil-safe.
func (a *AutoVersion) IsReconciling() bool {
	return a != nil && (a.Manifests != ScopeNone || len(a.Replace) > 0)
}

// Package is a single releasable folder inside a space.
type Package struct {
	Name string
	Dir  string // folder in which scripts run
	// Repository and RepoRoot identify where this package's history, scripts,
	// edits and release records belong. Both are empty in legacy workspaces.
	Repository string
	RepoRoot   string
	// Src narrows which of the package's files count as changes to it: a
	// Dir-relative path, empty for the whole folder. See ScopeDir.
	Src   string
	Space *Space
	// BuildWeight and PublishWeight are the stage-budget slots the package's
	// tasks occupy, always >= 1; 1 is the ordinary cost. A weight reaching
	// the stage's budget makes the package run that stage alone.
	BuildWeight   int
	PublishWeight int
	// Changelog and GitHub are the package's resolved record policies: the
	// top-level configuration overlaid with the package's override, so the
	// recorders read the package alone.
	Changelog ChangelogSpec
	GitHub    GitHubSpec
	// Webhooks is the package's effective webhook list, settled by the same
	// ladder: the nearest level that stated one, whole. The validated config
	// entries are the policy — nothing about them needs re-deriving — so
	// they are carried as they are.
	Webhooks []public.WebhookConfig
	// ManifestNames are the manifest names the configuration states this
	// package is known by, for the packages whose files declare none the
	// workspace can learn. They outrank a declared name and feed the one
	// index `dispat compute` and auto-versioning share.
	// OwnScripts are the scripts this package declares for itself, across its
	// four override layers (its top-level entry, its space's entry, the space
	// folder's file and its own folder's file) and *without* the space's or
	// the top level's. Space.Scripts is the layered map every resolution uses;
	// this is the narrower question "did this package say so itself", which is
	// what `dispat exec --for pkg:<name>` answers without --fallback. Kept here
	// because the layer fold already computes it and nothing else can: two of
	// the four layers live in files only discovery reads.
	OwnScripts      map[string]public.Script
	OwnScriptGroups map[string]public.ScriptGroupConfig
	ManifestNames   []string
	// Ignore keeps some of the package's own files from counting as changes
	// to it: the compiled patterns of every level that declared any, weakest
	// first. Empty for a package nobody wrote a pattern for, which is most of
	// them. See ScopeDir for the other half of the narrowing.
	Ignore ignore.Chain
}

// IsCounted reports whether a changed file at the given absolute,
// slash-separated path counts as a change to this package. The caller has
// already established that the file sits under ScopeDir; this is the second
// question, and the only one the package's own patterns answer.
func (p *Package) IsCounted(file string) bool { return !p.Ignore.IsIgnored(file) }

// ScopeDir is the folder a changed file must sit under to count as a change
// to this package: Dir narrowed by Src when the package declares one, and
// Dir itself otherwise. It is the only place the narrowing lives, so
// everything that resolves ownership by path agrees on it.
func (p *Package) ScopeDir() string {
	if p.Src == "" {
		return p.Dir
	}
	return filepath.Join(p.Dir, filepath.FromSlash(p.Src))
}

// VersionGroupName names the versioning group the package belongs to, or ""
// when its versioning is independent. The group is a package's third address,
// beside its name and its folder: the planner moves a group's versions
// together, a selection can be pointed at one, and both have to agree on which
// packages are in it. Nil-safe.
func (p *Package) VersionGroupName() string {
	if p == nil || p.Space == nil || !p.Space.Versioning.IsShared() {
		return ""
	}
	if p.Space.VersionGroup != "" {
		return p.Space.VersionGroup
	}
	return p.Space.Name // the zero value means the space's own group
}

// VersionGroupIdentity is the planner key for a shared version group. An
// imported config's groups are repository-local even when another imported
// config uses the same authored name; centrally declared groups deliberately
// retain their ordinary cross-repository identity.
func (p *Package) VersionGroupIdentity() string {
	if name := p.VersionGroupName(); name != "" {
		if p.Space.GroupIdentity != "" {
			return p.Space.GroupIdentity
		}
		return name
	}
	return ""
}

// EntryLine is one block of record text with the filters deciding which
// packages it is written for — the resolved counterpart of the config's line
// shorthands, which have all been expanded into this one shape by the time it
// gets here. Filters are case-insensitive glob patterns; empty means "every
// package".
type EntryLine struct {
	Line    []string
	Package []string
	Space   []string
	Group   []string
	// Channels restricts the line to the releases whose channel they admit;
	// empty means every release.
	Channels []string
}

// RecordFormat customises how a release entry renders — the resolved
// counterpart of the config's entry-format options, shared by the changelog
// file and the GitHub release body. Empty fields mean the renderer defaults.
type RecordFormat struct {
	// RepositoryResolved prevents a source repository's absent coordinates
	// from falling back to the control repository's CI environment.
	RepositoryResolved bool
	DateFormat         string
	BreakingTitle      string
	FeaturesTitle      string
	FixesTitle         string
	DependenciesTitle  string
	// ReleaseName names the release: the GitHub release's name, or a
	// sub-header in a changelog entry. Empty means the destination's own
	// default (the tag on GitHub, nothing in a file).
	ReleaseName string
	// Header and Footer bracket the sections of every entry.
	Header []EntryLine
	Footer []EntryLine

	// The resolved authors policy, flattened from the config's nested
	// `authors` object. Flat and by value so that two packages saying the same
	// thing produce the same policy key; see writeKey.
	//
	// AuthorsPlacement is "off" (the renderer default), "inline", "section" or
	// "both"; AuthorsFormat "fullname" or "username"; AuthorsCommits "ccme"
	// (the entry's own lines) or "all" (every commit in the window).
	AuthorsPlacement string
	AuthorsFormat    string
	AuthorsCommits   string
	// AuthorsInclude and AuthorsExclude filter the authors by glob; include
	// first, exclude wins.
	AuthorsInclude []string
	AuthorsExclude []string
	AuthorsTitle   string

	// Sections is the whole order of the entry's sections, built-ins and
	// custom ones together, resolved from the config's `sections` list. Empty
	// means the default order.
	Sections []RecordSection

	// DependencyLink turns a dependency line into a link: empty or LinkOff for
	// the plain line, LinkAuto for the derived forge URL, anything else a
	// template.
	DependencyLink string
	// NoChangesText replaces the sentence an entry with no sections carries;
	// empty keeps the built-in sentences.
	NoChangesText string

	// The resolved commit-reference policy, flattened from the config's nested
	// `commitRefs` object for the same reason the authors policy is: two
	// packages saying the same thing must produce the same policy key.
	//
	// CommitRefsPlacement is "off" (the renderer default) or "suffix";
	// CommitRefsFormat the reference text; CommitRefsLink empty, LinkOff,
	// LinkAuto or a URL template.
	CommitRefsPlacement string
	CommitRefsFormat    string
	CommitRefsLink      string

	// The forge coordinates LinkAuto derives its URLs from: the recording
	// package's own github owner, repo and API URL, copied here at resolution
	// time so the renderer needs no configuration of its own. They are filled
	// for the changelog format too, which borrows the package's github
	// coordinates because a changelog has none.
	LinkOwner  string
	LinkRepo   string
	LinkAPIURL string
}

// LinkAuto is the link value that asks for a URL derived from the package's
// own forge coordinates rather than written out as a template.
const LinkAuto = "auto"

// LinkOff is the written form of an unlinked line: the record renders the
// plain text it renders when nothing is configured. It exists because an
// omitted key inherits, so a package under a space that turned linking on has
// no other way to turn it off — and "off" left to the template branch would
// publish the word itself as the URL.
const LinkOff = "off"

// The built-in section keys, in the order an entry renders them when nothing
// is configured. They are what a `sections` list names a built-in by.
const (
	SectionBreaking     = "breaking"
	SectionFeatures     = "features"
	SectionFixes        = "fixes"
	SectionDependencies = "dependencies"
)

// DefaultSectionOrder is the order sections render in when the configuration
// says nothing, and the order the built-ins a `sections` list omitted are
// appended in. It is the single source of both, so a section can never be
// ordered one way by default and another way by omission.
func DefaultSectionOrder() []string {
	return []string{SectionBreaking, SectionFeatures, SectionFixes, SectionDependencies}
}

// RecordSection is one entry of a resolved section order: a built-in named by
// key, or a custom section claiming commit types of its own.
type RecordSection struct {
	// Builtin is the built-in key this entry names, empty for a custom
	// section. The two are mutually exclusive by construction: validation
	// refuses an element that is neither.
	Builtin string
	// Title heads a custom section. A built-in takes its title from the
	// format's own breakingTitle/featuresTitle/fixesTitle/dependenciesTitle
	// instead, so the same configured word heads it wherever it is ordered.
	Title string
	// Types are the lowercased commit types the custom section claims.
	Types []string
	// Bump is the version bump those types carry, merged into the parser's
	// type table at load; empty when the section states none.
	Bump string
}

// IsChannelAdmitted reports whether a channel restriction admits a release on
// channel. An empty restriction admits every release. "stable" is the stable
// line and "*" any prerelease channel; anything else is a channel name,
// compared the case-insensitive way channel names are compared everywhere.
func IsChannelAdmitted(channels []string, channel string) bool {
	if len(channels) == 0 {
		return true
	}
	for _, c := range channels {
		if c == ccme.ChannelAnyPrerelease {
			if channel != ccme.ChannelStable {
				return true
			}
			continue
		}
		if strings.EqualFold(c, channel) {
			return true
		}
	}
	return false
}

// ChangelogSpec is a package's resolved changelog policy.
type ChangelogSpec struct {
	Enabled bool
	// Channels restricts which releases get an entry; empty means every
	// release. ["stable"] keeps the file a record of stable releases alone.
	Channels []string
	File     string // empty means the writer default (CHANGELOG.md)
	// FileTitle heads the file; an empty list means the writer default.
	FileTitle []EntryLine
	// EntrySpacing is how many blank lines separate one entry from the entry
	// below it. Resolved, so 0 never reaches the writer.
	EntrySpacing int
	Format       RecordFormat
}

// IsRecorded reports whether a release on this policy is written at all: enabled,
// and on a channel the policy admits. The caller passes the release's resolved
// channel rather than the release, so the domain model stays free of the
// planner's types.
func (s ChangelogSpec) IsRecorded(channel string) bool {
	return s.Enabled && IsChannelAdmitted(s.Channels, channel)
}

// GitHubSpec is a package's resolved GitHub-release policy. Owner/Repo may
// be empty here: the runtime fallback to $GITHUB_REPOSITORY stays with the
// releaser resolution, which is where "unresolvable" is an outcome.
type GitHubSpec struct {
	Enabled bool
	// Channels restricts which releases are created; empty means every
	// release. ["stable"] keeps the releases page a list of stable releases
	// alone, while the prereleases are still tagged and still published.
	Channels []string
	// AllPackages creates a release for every published package, even without
	// the DISPAT_EXPORT_GITHUB export (which then only adds assets).
	AllPackages bool
	// Draft creates the release as a draft, left for a human to publish. A
	// draft has no tag ref, so nothing that looks a release up by its tag
	// sees it until it is published.
	Draft    bool
	Owner    string
	Repo     string
	APIURL   string // empty means the public GitHub API
	TokenEnv string // empty means GITHUB_TOKEN
	Format   RecordFormat
}

// IsRecorded reports whether a release on this policy is created at all, the
// GitHub counterpart of ChangelogSpec.IsRecorded.
func (s GitHubSpec) IsRecorded(channel string) bool {
	return s.Enabled && IsChannelAdmitted(s.Channels, channel)
}

// Key identifies the releaser a policy needs: two packages whose specs share
// a Key share one GitHub releaser, resolved and verified once and reused for
// both. Everything a releaser is built from goes in, the entry format
// included, since it shapes every body the releaser sends.
//
// It exists because the spec carries line lists and so cannot be a map key
// itself. Values are quoted and separated by a byte no configuration can
// contain, so no two distinct policies can encode alike.
func (s GitHubSpec) Key() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%t\x00%q\x00%t\x00%t\x00%q\x00%q\x00%q\x00%q", s.Enabled, s.Channels, s.AllPackages,
		s.Draft, s.Owner, s.Repo, s.APIURL, s.TokenEnv)
	s.Format.writeKey(&b)
	return b.String()
}

// writeKey appends a format's contribution to a policy key.
//
// Every field of the format goes in, the authors policy included. Two packages
// releasing to one GitHub repository share a releaser when their keys match,
// and the releaser carries the format it renders every body with — so a field
// left out here would give one package the other's attribution, silently and
// only when the two happened to differ.
func (f RecordFormat) writeKey(b *strings.Builder) {
	fmt.Fprintf(b, "\x00%t", f.RepositoryResolved)
	fmt.Fprintf(b, "\x00%q\x00%q\x00%q\x00%q\x00%q\x00%q", f.DateFormat, f.BreakingTitle, f.FeaturesTitle,
		f.FixesTitle, f.DependenciesTitle, f.ReleaseName)
	fmt.Fprintf(b, "\x00%q\x00%q\x00%q\x00%q\x00%q\x00%q", f.AuthorsPlacement, f.AuthorsFormat,
		f.AuthorsCommits, f.AuthorsInclude, f.AuthorsExclude, f.AuthorsTitle)
	fmt.Fprintf(b, "\x00%q\x00%q\x00%q\x00%q\x00%q", f.DependencyLink, f.NoChangesText,
		f.CommitRefsPlacement, f.CommitRefsFormat, f.CommitRefsLink)
	fmt.Fprintf(b, "\x00%q\x00%q\x00%q", f.LinkOwner, f.LinkRepo, f.LinkAPIURL)
	writeLinesKey(b, f.Header)
	writeLinesKey(b, f.Footer)
	writeSectionsKey(b, f.Sections)
}

// writeSectionsKey appends a section order's contribution to a policy key, by
// the same rule writeLinesKey follows: the length first, so no arrangement of
// sections can encode as another's.
func writeSectionsKey(b *strings.Builder, sections []RecordSection) {
	fmt.Fprintf(b, "\x00%d", len(sections))
	for _, s := range sections {
		fmt.Fprintf(b, "\x00%q\x00%q\x00%q\x00%q", s.Builtin, s.Title, s.Types, s.Bump)
	}
}

func writeLinesKey(b *strings.Builder, lines []EntryLine) {
	fmt.Fprintf(b, "\x00%d", len(lines))
	for _, l := range lines {
		fmt.Fprintf(b, "\x00%q\x00%q\x00%q\x00%q\x00%q", l.Line, l.Package, l.Space, l.Group, l.Channels)
	}
}

// DepKind is the manifest dependency field a graph edge stands for (§8.4).
//
// Which fields imply "must be republished" is a property of the repository
// rather than of any one commit, so §8.4 gives units no override: the set of
// traversed kinds is fixed for the whole run. dispat has no manifest model —
// the kind comes from the edge's `kind` key in the configuration's
// dependencies list (default: a plain runtime dependency) — and a unit's
// propagation is filtered by kind exactly as the specification describes.
type DepKind string

// Dependency edge kinds. The zero value is KindDependencies, so an edge that
// says nothing is a runtime dependency.
const (
	KindDependencies         DepKind = ""
	KindDevDependencies      DepKind = "devDependencies"
	KindPeerDependencies     DepKind = "peerDependencies"
	KindOptionalDependencies DepKind = "optionalDependencies"
)

// String implements fmt.Stringer, spelling the zero value out.
func (k DepKind) String() string {
	if k == KindDependencies {
		return "dependencies"
	}
	return string(k)
}

// Dependency is a consumer -> provider relation between two packages.
type Dependency struct {
	Consumer string
	Provider string
	// Kind is the manifest field the edge stands for (§8.4). The zero value
	// is a plain runtime dependency, which is what configuration produces.
	Kind DepKind
}
