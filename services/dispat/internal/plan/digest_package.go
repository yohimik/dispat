// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

// One package's contribution to the plan digest: the policy that decides what
// it releases and which commands release it, the versions planning computed,
// and the units behind them.
//
// The split from digest.go is by subject rather than by size. That file owns
// the document and the rules the whole document obeys; this one owns the
// per-package reading of a resolved package and its Release, which is where
// the in-or-out decision has to be made field by field.

import (
	"sort"
	"strconv"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

type digestPackage struct {
	Name       string `json:"name"`
	Repository string `json:"repository"`
	Folder     string `json:"folder"`
	Source     string `json:"source"`

	Space          string `json:"space"`
	Versioning     string `json:"versioning"`
	VersionGroup   string `json:"versionGroup"`
	CounterSharing string `json:"counterSharing"`
	ChannelSharing string `json:"channelSharing"`

	TagFormat      string              `json:"tagFormat"`
	AliasFormats   []digestAliasFormat `json:"aliasFormats"`
	Commands       digestCommands      `json:"commands"`
	VersionStage   string              `json:"versionStage"`
	Stages         []digestStage       `json:"stages"`
	StageGraph     digestStageGraph    `json:"stageGraph"`
	Env            []string            `json:"env"`
	BuildOutputs   []string            `json:"buildOutputs"`
	BuildPlatforms []string            `json:"buildPlatforms"`
	AutoVersion    *digestAutoVersion  `json:"autoVersion"`
	AutoSign       *digestAutoSign     `json:"autoSign"`

	Current        string `json:"current"`
	Baseline       string `json:"baseline"`
	HasBaseline    bool   `json:"hasBaseline"`
	IsTagged       bool   `json:"tagged"`
	IsFromInitials bool   `json:"fromInitials"`
	StableCommit   string `json:"stableCommit"`
	BaselineCommit string `json:"baselineCommit"`

	OwnBump         string `json:"ownBump"`
	PropagatedBump  string `json:"propagatedBump"`
	Bump            string `json:"bump"`
	Channel         string `json:"channel"`
	BaselineChannel string `json:"baselineChannel"`
	ChannelFrom     string `json:"channelFrom"`
	Next            string `json:"next"`

	HasNewWork    bool `json:"newWork"`
	IsHeld        bool `json:"held"`
	IsPinned      bool `json:"pinned"`
	IsDeselected  bool `json:"deselected"`
	IsCatchUp     bool `json:"catchUp"`
	IsChannelOnly bool `json:"channelOnly"`
	IsFixedRide   bool `json:"fixedRide"`

	DueTo   []string       `json:"dueTo"`
	Updates []digestUpdate `json:"updates"`

	TagName   string            `json:"tagName"`
	AliasTags []digestAliasTag  `json:"aliasTags"`
	Units     []digestUnit      `json:"units"`
	Fresh     []digestUnit      `json:"freshUnits"`
	Corrects  []digestCorrected `json:"corrects"`
}

// digestCommands is every resolved command sequence a release of the package
// would run, hooks included. The command TEXT is semantic: a package built by
// a different command is a different plan even when every version in it is
// the same, which is exactly what a worker executing the plan has to agree
// about.
type digestCommands struct {
	ScriptGroups map[string][]digestScriptSpan `json:"scriptGroups,omitempty"`

	Sign      []string `json:"sign"`
	Version   []string `json:"version"`
	Build     []string `json:"build"`
	Test      []string `json:"test"`
	Publish   []string `json:"publish"`
	Login     []string `json:"login"`
	Announce  []string `json:"announce"`
	BeforeAll []string `json:"beforeAll"`

	BeforeSign     []string `json:"beforeSign"`
	PostSign       []string `json:"postSign"`
	BeforeVersion  []string `json:"beforeVersion"`
	PostVersion    []string `json:"postVersion"`
	BeforeBuild    []string `json:"beforeBuild"`
	PostBuild      []string `json:"postBuild"`
	BeforeTest     []string `json:"beforeTest"`
	PostTest       []string `json:"postTest"`
	BeforePublish  []string `json:"beforePublish"`
	PostPublish    []string `json:"postPublish"`
	BeforeAnnounce []string `json:"beforeAnnounce"`
	PostAnnounce   []string `json:"postAnnounce"`

	OnFail []string `json:"onFail"`
	OnSkip []string `json:"onSkip"`
}

// digestStage is one stage the flow defines: its name and every command it
// runs, hooks included, which are semantic for the reason the built-in
// commands are. Its label is absent, like every other display name: a label
// changes how the run is read and nothing about what it releases.
type digestStage struct {
	Name       string   `json:"name"`
	Commands   []string `json:"commands"`
	BeforeHook []string `json:"beforeHook"`
	PostHook   []string `json:"postHook"`
}

// digestStageGraph is the package graph of §13.11: its stages in the stage
// order, which of them gate the release, and the edges between them. The
// graph decides which commands run before which and whether a stage gates
// the release or observes it, so a flow that moves a stage is a different
// plan.
type digestStageGraph struct {
	Stages []digestStageNode `json:"stages"`
	Edges  []digestStageEdge `json:"edges"`
}

type digestStageNode struct {
	Name     string `json:"name"`
	IsGating bool   `json:"gating"`
}

type digestStageEdge struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

type digestAliasFormat struct {
	Format   string   `json:"format"`
	IsMoving bool     `json:"moving"`
	IsForced bool     `json:"force"`
	Channels []string `json:"channels"`
}

type digestAliasTag struct {
	Name     string `json:"name"`
	IsForced bool   `json:"force"`
}

type digestUpdate struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
	Tag  string `json:"tag"`
}

// digestCorrected is the record a unit restates (§7.4, §13.10), carried
// because a correction changes what the release publishes about itself and
// nothing else in the document says so.
type digestCorrected struct {
	Commit  string   `json:"commit"`
	Index   int      `json:"index"`
	Targets []string `json:"targets"`
}

// digestAutoVersion is the resolved manifest-rewriting policy. It decides
// which declarations the version stage writes and which commands refresh the
// lockfile afterwards, so it changes what a release produces.
type digestAutoVersion struct {
	Manifests      string              `json:"manifests"`
	Replace        []digestReplaceRule `json:"replace"`
	Kinds          []string            `json:"kinds"`
	Only           []string            `json:"only"`
	IsOnlyUpdated  bool                `json:"onlyUpdated"`
	IsNameMatching bool                `json:"nameSubstring"`
	Match          []string            `json:"match"`
	Range          string              `json:"range"`
	IsWritingOwn   bool                `json:"writeVersion"`
	SyncLock       []string            `json:"syncLock"`
}

// digestAutoSign is the resolved own-version policy of the sign stage. It
// decides which manifests carry the release's version, so it changes what a
// release produces.
type digestAutoSign struct {
	Manifests string `json:"manifests"`
}

type digestReplaceRule struct {
	Files []string `json:"files"`
	Find  string   `json:"find"`
	Write string   `json:"write"`
}

// canonicalPackage reads one planned package into the document.
//
// The absent fields are as deliberate as the present ones. Build and publish
// weights, the space's build-waits-publish ordering and its revert policy say
// how the run is scheduled and what it does about a failure, not what it
// releases; Outputs are exported at run time; Sources, WaitingFor and the
// author maps are derived from DueTo, the deselection marks and the commits
// already recorded here; and the package's absolute folder never appears,
// only its position inside its own repository.
func canonicalPackage(name string, release *Release, root string) digestPackage {
	pkg, space := release.Pkg, release.Pkg.Space
	base := pkg.RepoRoot
	if base == "" {
		base = root
	}
	out := digestPackage{
		Name:           name,
		Repository:     pkg.Repository,
		Folder:         relativeFolder(base, pkg.Dir),
		Source:         pkg.Src,
		Space:          space.Name,
		Versioning:     string(space.Versioning),
		VersionGroup:   pkg.VersionGroupIdentity(),
		CounterSharing: string(space.CounterSharing),
		ChannelSharing: string(space.ChannelSharing),
		TagFormat:      string(release.TagFormat()),
		AliasFormats:   canonicalAliasFormats(space.AliasTags),
		Commands:       canonicalCommands(space),
		VersionStage:   space.VersionStage.String(),
		Stages:         canonicalUserStages(space.UserStages),
		StageGraph:     canonicalStageGraph(space.StageGraph),
		Env:            append([]string(nil), space.Env...),
		BuildOutputs:   append([]string(nil), space.BuildOutputs...),
		BuildPlatforms: append([]string(nil), space.BuildPlatforms...),
		AutoVersion:    canonicalAutoVersion(space.AutoVersion),
		AutoSign:       canonicalAutoSign(space.AutoSign),

		Current:        release.Current.String(),
		Baseline:       release.Baseline.String(),
		HasBaseline:    release.HasBaseline,
		IsTagged:       release.Tagged,
		IsFromInitials: release.FromInitials,
		StableCommit:   release.StableCommit,
		BaselineCommit: release.BaselineCommit,

		OwnBump:         release.OwnBump.String(),
		PropagatedBump:  release.PropagatedBump.String(),
		Bump:            release.Bump.String(),
		Channel:         release.Channel,
		BaselineChannel: release.BaselineChannel,
		ChannelFrom:     release.ChannelFrom,
		Next:            release.Next.String(),

		HasNewWork:    release.NewWork,
		IsHeld:        release.Held,
		IsPinned:      release.Pinned,
		IsDeselected:  release.Deselected,
		IsCatchUp:     release.CatchUp,
		IsChannelOnly: release.ChannelOnly,
		IsFixedRide:   release.FixedRide,

		DueTo:   sortedCopy(release.DueTo),
		Updates: canonicalUpdates(release.Updates),
		TagName: release.TagName(),
		Units:   canonicalUnits(release, release.Units),
		Fresh:   canonicalUnits(release, release.FreshUnits),
	}
	for _, alias := range release.AliasTags() {
		out.AliasTags = append(out.AliasTags, digestAliasTag{Name: alias.Name, IsForced: alias.Force})
	}
	out.Corrects = canonicalCorrects(release)
	return out
}

type digestScriptSpan struct {
	Commands []string             `json:"commands,omitempty"`
	Members  []model.ScriptMember `json:"members,omitempty"`
	Settle   string               `json:"settle,omitempty"`
}

func canonicalScriptGroups(groups map[string][]model.ScriptSpan) map[string][]digestScriptSpan {
	if len(groups) == 0 {
		return nil
	}
	out := make(map[string][]digestScriptSpan, len(groups))
	for key, spans := range groups {
		var canonical []digestScriptSpan
		if spans != nil {
			canonical = make([]digestScriptSpan, len(spans))
		}
		for i, span := range spans {
			mode := span.Settle
			if mode == model.SettleAll {
				mode = ""
			}
			canonical[i] = digestScriptSpan{Commands: span.Commands, Members: span.Members, Settle: mode}
		}
		out[key] = canonical
	}
	return out
}

func canonicalCommands(space *model.Space) digestCommands {
	return digestCommands{
		ScriptGroups:   canonicalScriptGroups(space.StageScriptGroups),
		Sign:           append([]string(nil), space.SignScript...),
		Version:        append([]string(nil), space.VersionScript...),
		Build:          append([]string(nil), space.BuildScript...),
		Test:           append([]string(nil), space.TestScript...),
		Publish:        append([]string(nil), space.PublishScript...),
		Login:          append([]string(nil), space.LoginScript...),
		Announce:       append([]string(nil), space.AnnounceScript...),
		BeforeAll:      append([]string(nil), space.BeforeAllScript...),
		BeforeSign:     append([]string(nil), space.BeforeSignScript...),
		PostSign:       append([]string(nil), space.PostSignScript...),
		BeforeVersion:  append([]string(nil), space.BeforeVersionScript...),
		PostVersion:    append([]string(nil), space.PostVersionScript...),
		BeforeBuild:    append([]string(nil), space.BeforeBuildScript...),
		PostBuild:      append([]string(nil), space.PostBuildScript...),
		BeforeTest:     append([]string(nil), space.BeforeTestScript...),
		PostTest:       append([]string(nil), space.PostTestScript...),
		BeforePublish:  append([]string(nil), space.BeforePublishScript...),
		PostPublish:    append([]string(nil), space.PostPublishScript...),
		BeforeAnnounce: append([]string(nil), space.BeforeAnnounceScript...),
		PostAnnounce:   append([]string(nil), space.PostAnnounceScript...),
		OnFail:         append([]string(nil), space.OnFailScript...),
		OnSkip:         append([]string(nil), space.OnSkipScript...),
	}
}

// canonicalUserStages flattens the stages the flow defines, which the space
// already holds in name order.
func canonicalUserStages(stages []model.UserStage) []digestStage {
	out := make([]digestStage, 0, len(stages))
	for _, stage := range stages {
		out = append(out, digestStage{
			Name:       stage.Name,
			Commands:   append([]string(nil), stage.Commands...),
			BeforeHook: append([]string(nil), stage.BeforeHook...),
			PostHook:   append([]string(nil), stage.PostHook...),
		})
	}
	return out
}

// canonicalStageGraph flattens the package's resolved stage graph, whose
// nodes and edges the resolver already orders.
func canonicalStageGraph(graph model.StageGraph) digestStageGraph {
	out := digestStageGraph{Stages: make([]digestStageNode, 0, len(graph.Nodes)),
		Edges: make([]digestStageEdge, 0, len(graph.Edges))}
	for _, node := range graph.Nodes {
		out.Stages = append(out.Stages, digestStageNode{Name: node.Name, IsGating: node.IsGating})
	}
	for _, edge := range graph.Edges {
		out.Edges = append(out.Edges, digestStageEdge{Before: edge.Before, After: edge.After})
	}
	return out
}

func canonicalAliasFormats(aliases []model.AliasTag) []digestAliasFormat {
	out := make([]digestAliasFormat, 0, len(aliases))
	for _, alias := range aliases {
		out = append(out, digestAliasFormat{
			Format: alias.Format, IsMoving: alias.Moving, IsForced: alias.Force,
			Channels: sortedCopy(alias.Channels),
		})
	}
	return out
}

func canonicalUpdates(updates []ProviderUpdate) []digestUpdate {
	out := make([]digestUpdate, 0, len(updates))
	for _, update := range updates {
		out = append(out, digestUpdate{
			Name: update.Name, From: update.From.String(), To: update.To.String(), Tag: update.Tag,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// canonicalAutoSign flattens the sign stage's policy.
func canonicalAutoSign(policy *model.AutoSign) *digestAutoSign {
	if policy == nil {
		return nil
	}
	return &digestAutoSign{Manifests: string(policy.Manifests)}
}

// canonicalAutoVersion flattens the policy, sorting the two sets it carries.
// They are maps, and a map is the one thing this document never serializes.
func canonicalAutoVersion(policy *model.AutoVersion) *digestAutoVersion {
	if policy == nil {
		return nil
	}
	out := &digestAutoVersion{
		Manifests:      string(policy.Manifests),
		IsOnlyUpdated:  policy.OnlyUpdated,
		IsNameMatching: policy.NameSubstring,
		Match:          append([]string(nil), policy.Match...),
		Range:          policy.Range,
		IsWritingOwn:   policy.WriteVersion,
		SyncLock:       append([]string(nil), policy.SyncLock...),
	}
	for _, rule := range policy.Replace {
		out.Replace = append(out.Replace, digestReplaceRule{
			Files: append([]string(nil), rule.Files...), Find: rule.Find, Write: rule.Write,
		})
	}
	for kind, isTraversed := range policy.Kinds {
		if isTraversed {
			out.Kinds = append(out.Kinds, kind.String())
		}
	}
	for provider := range policy.Only {
		out.Only = append(out.Only, provider)
	}
	sort.Strings(out.Kinds)
	sort.Strings(out.Only)
	return out
}

// canonicalCorrects records what each unit restates, keyed the way the rest
// of the document keys a unit: by its commit and its position in the message.
// The map itself is keyed by unit pointer and is read through the release's
// own units in plan order, never ranged over.
func canonicalCorrects(release *Release) []digestCorrected {
	out := make([]digestCorrected, 0, len(release.Corrects))
	for _, unit := range release.Units {
		targets := release.Corrects[unit]
		if len(targets) == 0 {
			continue
		}
		out = append(out, digestCorrected{
			Commit: release.UnitCommits[unit], Index: unit.Index, Targets: sortedCopy(targets),
		})
	}
	return out
}

// digestUnit is one surviving unit: where it was written, what it is, and the
// directives that decide what it does to the plan. The description and the
// body are not here, and they do not have to be: a message is part of its
// commit, so an edited one is a different commit and a different head.
type digestUnit struct {
	Commit     string           `json:"commit"`
	Index      int              `json:"index"`
	Type       string           `json:"type"`
	Bump       string           `json:"bump"`
	TypeBump   string           `json:"typeBump"`
	IsBreaking bool             `json:"breaking"`
	IsValid    bool             `json:"valid"`
	Directives digestDirectives `json:"directives"`
}

type digestDirectives struct {
	Propagate             string   `json:"propagate"`
	IsPropagateSet        bool     `json:"propagateSet"`
	Depth                 string   `json:"depth"`
	IsDepthSet            bool     `json:"depthSet"`
	PropagateScope        string   `json:"propagateScope"`
	IsPropagateScopeSet   bool     `json:"propagateScopeSet"`
	PropagateChannel      string   `json:"propagateChannel"`
	IsChannelPropagateSet bool     `json:"propagateChannelSet"`
	ChannelDepth          string   `json:"channelDepth"`
	IsChannelDepthSet     bool     `json:"channelDepthSet"`
	ChannelScope          string   `json:"propagateChannelScope"`
	IsChannelScopeSet     bool     `json:"propagateChannelScopeSet"`
	Channel               string   `json:"channel"`
	IsChannelSet          bool     `json:"channelSet"`
	ReleaseAs             string   `json:"releaseAs"`
	Kinds                 []string `json:"kinds"`
	Edits                 []string `json:"edits"`
	Deletes               []string `json:"deletes"`
}

// canonicalUnits flattens a unit list in plan order, which is the order the
// planner put them in and the order §11.6 gives meaning to.
func canonicalUnits(release *Release, units []*ccme.Unit) []digestUnit {
	out := make([]digestUnit, 0, len(units))
	for _, unit := range units {
		out = append(out, digestUnit{
			Commit:     release.UnitCommits[unit],
			Index:      unit.Index,
			Type:       unit.Header.Type,
			Bump:       unit.Bump.String(),
			TypeBump:   unit.TypeBump.String(),
			IsBreaking: unit.Breaking,
			IsValid:    unit.Valid,
			Directives: canonicalDirectives(unit.Directives),
		})
	}
	return out
}

func canonicalDirectives(directives ccme.Directives) digestDirectives {
	out := digestDirectives{
		Propagate:             string(directives.Propagate),
		IsPropagateSet:        directives.PropagateSet,
		Depth:                 strconv.Itoa(int(directives.Depth)),
		IsDepthSet:            directives.DepthSet,
		PropagateScope:        directives.PropagateScope.String(),
		IsPropagateScopeSet:   directives.PropagateScopeSet,
		PropagateChannel:      directives.PropagateChannel.String(),
		IsChannelPropagateSet: directives.PropagateChannelSet,
		ChannelDepth:          strconv.Itoa(int(directives.ChannelDepth)),
		IsChannelDepthSet:     directives.ChannelDepthSet,
		ChannelScope:          directives.PropagateChannelScope.String(),
		IsChannelScopeSet:     directives.PropagateChannelScopeSet,
		Channel:               directives.Channel.String(),
		IsChannelSet:          directives.ChannelSet,
	}
	if directives.ReleaseAs != nil {
		out.ReleaseAs = directives.ReleaseAs.Raw
	}
	for _, kind := range directives.Kinds {
		out.Kinds = append(out.Kinds, string(kind))
	}
	for _, target := range directives.Edits {
		out.Edits = append(out.Edits, target.Raw)
	}
	for _, target := range directives.Deletes {
		out.Deletes = append(out.Deletes, target.Raw)
	}
	return out
}
