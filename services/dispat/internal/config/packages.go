package config

// Per-package configuration and versioning groups. A space package's
// effective configuration is its space's, overlaid with up to two override
// layers — its top-level `packages` entry, then the package folder's own
// dispat config file — most local winning field by field; a standalone
// package (a `packages` entry with a path) starts from a synthetic base
// instead of a space. The merge produces an ordinary space-shaped config,
// validated with the same helpers as a space, so a package can never express
// something a space cannot.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	public "github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/services/dispat/internal/globx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

// DispatexcludeName is the per-folder ignore file: one pattern per line,
// matched against the names in the folder it sits in. In a space folder the
// patterns mark direct sub-folders that are not packages; in any folder they
// also mark config file names dispat must not pick up, which is how a folder
// holding both dispat.json and dispat.yaml says which one is real. Blank
// lines and #-comments are skipped; "*" in a pattern matches any run of
// characters.
const DispatexcludeName = ".dispatexclude"

// configCandidates returns the config files present in dir, in the
// defaultFileNames precedence order, minus the names the folder's own
// .dispatexclude excludes. It is the single probe ResolveFile, loadSpaceFile
// and loadPackageFile share, so the three can never disagree about which file
// a folder offers.
//
// The ignore file is only read when the folder actually holds a config file:
// a folder with nothing to pick has nothing to exclude, and the ascent walks
// folders that are none of dispat's business.
func configCandidates(dir string) ([]string, error) {
	var present []string
	for _, cand := range defaultFileNames {
		if _, err := os.Stat(filepath.Join(dir, cand)); err == nil {
			present = append(present, cand)
		}
	}
	if len(present) == 0 {
		return nil, nil
	}
	patterns, err := loadExclude(dir)
	if err != nil {
		return nil, err
	}
	if len(patterns) == 0 {
		return present, nil
	}
	kept := present[:0:0]
	for _, cand := range present {
		if !excludedName(patterns, cand) {
			kept = append(kept, cand)
		}
	}
	return kept, nil
}

// validateVersionGroups normalizes the declared groups in place and rejects
// the declaration mistakes: a versioning mode that does not share (a group
// exists to share versions), a name a space already holds (group and space
// names share one namespace, because a versionGroup reference may name
// either), and a sharing rule that cannot be honoured.
func validateVersionGroups(c *File) error {
	for name, g := range c.VersionGroups {
		if name == "" {
			return errors.New("versionGroups: group name must not be empty")
		}
		// One namespace means one namespace whatever the two files capitalise:
		// a `Libs` space and a `libs` group are the same name to every
		// reference that could reach either.
		if taken, ok := foldKey(c.Spaces, name); ok {
			return fmt.Errorf("versionGroups[%q]: the space %q has the same name; group and space names share one namespace",
				name, taken)
		}
		label := fmt.Sprintf("versionGroups[%q]", name)
		// The object form is the only way to state an axis, so an axis beside
		// an absent mode is an object that left out the one key carrying what
		// the group shares at all.
		if g.Versioning == "" && (g.Counter != "" || g.Channels != "") {
			return fmt.Errorf("%s: versioning: semver is required beside counter and channels", label)
		}
		mode, ok := normalizeVersioning(g.Versioning)
		if !ok || !model.Versioning(mode).IsShared() {
			// A mode that shares nothing shares no counter and no channel
			// either, so the axes need no separate refusal here: there is no
			// group for them to be an axis of.
			return fmt.Errorf("versionGroups[%q]: versioning %q is invalid (a group exists to share versions; want %s)",
				name, g.Versioning, quotedNames(sharedVersioningNames()))
		}
		counter, err := normalizeSharing(label, "counter", g.Counter)
		if err != nil {
			return err
		}
		channels, err := normalizeSharing(label, "channels", g.Channels)
		if err != nil {
			return err
		}
		// One counter counts one train, and a train runs on one channel, so a
		// group cannot hold the counter in common while its members sit
		// wherever their own directives put them.
		if counter != SharingIndependent && channels == SharingIndependent {
			return fmt.Errorf(
				"%s: versioning: channels %q needs counter %q; one shared counter cannot span two channels",
				label, SharingIndependent, SharingIndependent)
		}
		g.Versioning, g.Counter, g.Channels = mode, counter, channels
		c.VersionGroups[name] = g
	}
	return nil
}

// resolveVersionGroup resolves a versionGroup reference onto the group key
// and the whole versioning rule it stands for: a declared versionGroups
// entry, or a space whose own versioning is shared (its implicit group). The
// lookup is case-insensitive, like every other name in the configuration.
//
// The key it answers with is the map's own, not the reference's: two packages
// reaching one group through `Libs` and `libs` have to land in the same
// bucket, and the space whose implicit group this may be is keyed by the
// spelling its own entry carries.
//
// An implicit group has no declaration to carry sharing axes, so its rule is
// the mode alone and the axes are their defaults.
func resolveVersionGroup(c *File, ref string) (key string, rule VersionGroupConfig, err error) {
	if name, g, ok := public.FoldLookup(c.VersionGroups, ref); ok {
		return name, g, nil
	}
	if name, s, ok := public.FoldLookup(c.Spaces, ref); ok {
		if s.VersionGroup != "" {
			return "", rule, fmt.Errorf("versionGroup %q: space %q is itself a member of group %q; name that group directly",
				ref, name, s.VersionGroup)
		}
		// A space that states no mode of its own versions by the root's, so
		// that is the mode its implicit group shares.
		mode := s.Versioning
		if mode == "" {
			mode = c.Versioning
		}
		if !model.Versioning(mode).IsShared() {
			if mode == "" {
				mode = VersioningIndependent
			}
			return "", rule, fmt.Errorf("versionGroup %q: space %q does not version as a group (its versioning is %q)",
				ref, name, mode)
		}
		return name, VersionGroupConfig{Versioning: mode}, nil
	}
	return "", rule, fmt.Errorf("versionGroup %q matches no versionGroups entry and no space", ref)
}

// spaceVersioning is a space's resolved versioning: the semver mode, the key
// of the group it versions under, and the group's two sharing axes. A space
// versioning under its own implicit group shares only what its mode says, so
// its axes are the defaults.
type spaceVersioning struct {
	mode     string
	group    string
	counter  model.Sharing
	channels model.Sharing
}

// resolveSpaceVersioning returns the effective versioning of a validated
// space-shaped config: the referenced group's rule when one is named, the
// config's own mode under the space's implicit group otherwise.
func resolveSpaceVersioning(c *File, spaceName string, sc SpaceConfig) (spaceVersioning, error) {
	if sc.VersionGroup == "" {
		return spaceVersioning{mode: sc.Versioning, group: spaceName}, nil
	}
	group, rule, err := resolveVersionGroup(c, sc.VersionGroup)
	if err != nil {
		return spaceVersioning{}, err
	}
	return spaceVersioning{
		mode:     rule.Versioning,
		group:    group,
		counter:  model.Sharing(rule.Counter),
		channels: model.Sharing(rule.Channels),
	}, nil
}

// validatePackageEntries checks the top-level packages map on its own: keys
// must be named, and a standalone entry's path must stay inside the
// repository. The repository root itself (".") is inside it, so a
// single-package repository names its one package there, exactly as a space
// may be rooted at the repository; what such a package owns is then the
// ordinary longest-prefix rule, and the rules its folder cannot honour are
// refused where the package is built (see rootpackage.go). Whether a key
// without a path matches a package folder needs the folders on disk and is
// checked in discovery instead.
func validatePackageEntries(c *File) error {
	for name, po := range c.Packages {
		if name == "" {
			return errors.New("packages: package name must not be empty")
		}
		if po.Path == "" {
			continue
		}
		if filepath.IsAbs(po.Path) {
			return fmt.Errorf("packages[%q]: path %q must be a repository-relative path", name, po.Path)
		}
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(po.Path)))
		if clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("packages[%q]: path %q escapes the repository root", name, po.Path)
		}
	}
	return nil
}

// overlayScripts writes one layer of scripts over another and answers with the
// result, the nearer layer winning.
//
// A plain map write would not be enough. Each layer keeps the case its own file
// wrote, so a space declaring `build` and a package declaring `Build` are two
// keys of one merged map, and a lookup that folds would find whichever the
// runtime handed it first. The nearer layer's entry replaces the one it
// overrides, spelling included, which is the same rule a key beside a `$ref`
// follows: the nearer file decides both the value and the name.
func overlayScripts(base, over map[string]Script) map[string]Script {
	merged := make(map[string]Script, len(base)+len(over))
	for k, v := range base {
		merged[k] = v
	}
	for k, v := range over {
		if existing, found := foldKey(merged, k); found && existing != k {
			delete(merged, existing)
		}
		merged[k] = v
	}
	return merged
}

// collectPackageDeps appends one package layer's providers to the declared-edge
// list: the consumer is the package itself, and whatever else each entry says
// — its kind, its keep — travels with it. The source's Index is filled per
// entry.
func collectPackageDeps(declared []DeclaredDependency, pkg string, src DepSource, providers ProviderList) ([]DeclaredDependency, error) {
	for i, p := range providers {
		src.Index = i
		if strings.TrimSpace(p.Provider) == "" {
			return nil, fmt.Errorf("%s: provider name must not be empty", src.Label())
		}
		if strings.EqualFold(p.Provider, pkg) {
			return nil, fmt.Errorf("%s: package %q cannot depend on itself", src.Label(), pkg)
		}
		p.Consumer = pkg
		declared = append(declared, DeclaredDependency{DependencyConfig: p, Source: src})
	}
	return declared, nil
}

// validateObjectDeps checks what one `dependencies` object can get wrong on
// its own, before any package is known: an edge missing an endpoint, and a
// package depending on itself. label names the object, since the root file
// and every space each have one.
func validateObjectDeps(label string, deps Dependencies) error {
	for i, d := range deps {
		if d.Consumer == "" || d.Provider == "" {
			return fmt.Errorf("%s[%d]: consumer and provider are required", label, i)
		}
		if strings.EqualFold(d.Consumer, d.Provider) {
			return fmt.Errorf("%s[%d]: package %q cannot depend on itself", label, i, d.Consumer)
		}
	}
	return nil
}

// collectObjectDeps appends one `dependencies` object's edges to the declared
// list. The consumer travels with each edge already — the object is keyed by
// it — so all this adds is where the entry sits, which is what `dispat
// compute` needs to edit the exact key that holds it.
//
// src carries the File, KeyPath and Space of the object; Index, Key and
// KeyIndex are filled in per entry. One helper serves the root object and
// every space's, so the two can never disagree about how an entry is located.
func collectObjectDeps(declared []DeclaredDependency, deps Dependencies, src DepSource) []DeclaredDependency {
	if len(declared) == 0 {
		declared = make([]DeclaredDependency, 0, len(deps))
	}
	perConsumer := make(map[string]int, len(deps))
	for i, d := range deps {
		src.Index = i
		src.Key = d.Consumer
		src.KeyIndex = perConsumer[d.Consumer]
		declared = append(declared, DeclaredDependency{DependencyConfig: d, Source: src})
		perConsumer[d.Consumer]++
	}
	return declared
}

// packageEntryKeys are the keys a `packages` entry may never hold. A package
// entry configures one package, so it holds neither spaces nor packages of
// its own; the decoder would refuse them as unknown keys, and naming them
// here says why and points at the levels that do take them.
var packageEntryKeys = []string{"spaces", "packages"}

// refusePackageEntryKeys walks a raw `packages` map straight from the config
// reader — before decoding, which is the only moment the offending key still
// exists — and rejects an entry holding one of packageEntryKeys. label names
// the map for the error; keys arrive lowercased, like every config map key.
func refusePackageEntryKeys(label string, entries map[string]any) error {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names) // one config, one first error
	for _, name := range names {
		fields, ok := entries[name].(map[string]any)
		if !ok {
			continue
		}
		for _, refused := range packageEntryKeys {
			if _, bad := fields[refused]; bad {
				return fmt.Errorf(
					"%s[%q]: %s cannot be set on a package entry: an entry configures one package, so it holds no spaces or packages of its own; declare them in the root config or in a space folder's config file",
					label, name, refused)
			}
		}
	}
	return nil
}

// rawEntries reads a raw map value out of a lowered tree, at the key path
// given. Anything that is not a map of objects yields nothing: decoding is
// what reports a malformed shape, in its own words.
func rawEntries(raw map[string]any, keyPath ...string) map[string]any {
	// Every step folds: the tree holds the keys the file wrote, and this walk
	// is spelled with the language's own lowercase names.
	cur, _ := lookupFold(raw, keyPath[0])
	for _, key := range keyPath[1:] {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, _ = lookupFold(m, key)
	}
	m, _ := cur.(map[string]any)
	return m
}

// validateSpacePackages checks a space's own `packages` map: every entry is
// held to the same rules as a top-level one, and none of them may carry a
// `path` — a space configures the packages inside its folder, and cannot move
// one elsewhere.
func validateSpacePackages(label string, entries map[string]PackageConfig) error {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if name == "" {
			return fmt.Errorf("%s: package name must not be empty", label)
		}
		entryLabel := fmt.Sprintf("%s[%q]", label, name)
		if entries[name].Path != "" {
			return fmt.Errorf("%s: %s", entryLabel, pathRefused("a space's packages entry"))
		}
		if err := validatePackageLayer(entryLabel, entries[name]); err != nil {
			return err
		}
	}
	return nil
}

// validatePackageLayer checks what can be wrong with one override layer on
// its own, before it is merged.
func validatePackageLayer(label string, po PackageConfig) error {
	if po.Flow != nil && (po.Flow.Login != nil || hasStageObject(po.Flow, public.FlowStageLogin)) {
		return fmt.Errorf("%s: flow.login cannot be overridden per package: login runs once per space, in the space's own folder, gating every publish of the space", label)
	}
	if err := refuseContradictoryKeys(label, po); err != nil {
		return err
	}
	if err := validateWeights(label, po.Concurrency); err != nil {
		return err
	}
	if err := validateEnv(label+": env", po.Env); err != nil {
		return err
	}
	if err := validateWebhookList(label+": webhooks", po.Webhooks); err != nil {
		return err
	}
	if err := validateBuildKeys(label, buildArtifactNames{po.BuildArtifacts, po.BuildOutputs}, po.BuildPlatforms); err != nil {
		return err
	}
	return validateSrc(label, po.Src)
}

// refuseContradictoryKeys refuses one layer stating two keys that the merge
// folds into one value, so that the value it would keep is never a choice
// nobody made. It runs on each layer before the merge, which is the only moment
// both keys of a pair still exist: the merge keeps one of them.
//
// Versioning and versionGroup are one axis, and a layer naming a group takes
// its versioning from that group, so a layer stating both contradicts itself.
// The synonyms are the other pairs: see refuseSynonymKeys.
func refuseContradictoryKeys(label string, layer PackageConfig) error {
	if layer.Versioning != "" && layer.VersionGroup != "" {
		return fmt.Errorf("%s: versioning and versionGroup are mutually exclusive (the group's versioning is authoritative)", label)
	}
	return refuseSynonymKeys(label+": ", layer.AutoVersion, layer.AutoPropagate, layer.Flow)
}

// refuseSynonymKeys refuses one object stating both names of one setting: the
// version stage is also called the propagate stage, and each key naming it has
// a twin. A pair is one value, so an object stating both would ask the merge to
// keep one of them and drop the other without a word. prefix locates the object
// in the error ("space \"libs\": "), and is empty for the root file.
func refuseSynonymKeys(prefix string, autoVersion, autoPropagate *AutoVersionConfig, flow *SpaceFlowConfig) error {
	if autoVersion != nil && autoPropagate != nil {
		return fmt.Errorf("%sautoVersion and autoPropagate are mutually exclusive (they are two names for one setting)", prefix)
	}
	if flow == nil {
		return nil
	}
	for _, pair := range []struct {
		canonical, synonym   string
		isCanonical, isAlias bool
	}{
		{"flow.version", "flow.propagate",
			flow.Version != nil || hasStageObject(flow, "version"), flow.Propagate != nil || hasStageObject(flow, "propagate")},
		{"flow.beforeVersion", "flow.beforePropagate", flow.BeforeVersion != nil, flow.BeforePropagate != nil},
		{"flow.postVersion", "flow.postPropagate", flow.PostVersion != nil, flow.PostPropagate != nil},
	} {
		if pair.isCanonical && pair.isAlias {
			return WithDiagnostic(DiagnosticExecution, fmt.Errorf("%s%s and %s are mutually exclusive (they are two names for one entry)",
				prefix, pair.canonical, pair.synonym))
		}
	}
	return nil
}

// hasStageObject reports whether a flow wrote a stage entry in its object
// form, which states the stage as surely as its script list does.
func hasStageObject(flow *SpaceFlowConfig, name string) bool {
	_, isStated := stageObject(flow, name)
	return isStated
}

// fieldOf is the typed script list of one built-in stage entry.
func fieldOf(flow *SpaceFlowConfig, name string) *[]string {
	switch name {
	case public.FlowStageBuild:
		return &flow.Build
	case public.FlowStageTest:
		return &flow.Test
	case public.FlowStagePublish:
		return &flow.Publish
	case public.FlowStageSign:
		return &flow.Sign
	case public.FlowStageLogin:
		return &flow.Login
	default:
		return &flow.Announce
	}
}

// validateWeights checks a stage-budget weight: at most a [build, publish]
// pair, and nothing negative. The same shape is written at the space level and
// at every package layer, so the two are held to one rule.
func validateWeights(label string, weights []int) error {
	if len(weights) > 2 {
		return fmt.Errorf("%s: concurrency accepts at most two values [build, publish], got %v", label, weights)
	}
	for _, v := range weights {
		if v < 0 {
			return fmt.Errorf("%s: concurrency values must be >= 0, got %v", label, weights)
		}
	}
	return nil
}

// validateSrc checks a package's `src` path shape: a folder inside the
// package, named relative to it. The check is shape only — that the folder
// exists is checked once the package's location is known, in discovery.
func validateSrc(label, src string) error {
	if src == "" {
		return nil
	}
	if filepath.IsAbs(src) {
		return fmt.Errorf("%s: src %q must be a path relative to the package folder", label, src)
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(src)))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%s: src %q leaves the package folder; it narrows the package, it cannot move it", label, src)
	}
	if clean == "." {
		return fmt.Errorf("%s: src %q is the package folder itself; leave src unset to cover all of it", label, src)
	}
	return nil
}

// mergePackageOverride overlays one override layer onto a space-shaped
// config. Versioning and versionGroup are one axis — a layer setting either
// supersedes both inherited values — flow merges entry by entry, scripts
// name by name, and autoVersion replaces wholesale: its empty fields already
// carry meaning relative to their siblings (no kinds means all four), so an
// overlay could never express them against a non-empty base.
func mergePackageOverride(sc SpaceConfig, po PackageConfig) SpaceConfig {
	if po.IsBuildWaitingPublish != nil {
		sc.IsBuildWaitingPublish = po.IsBuildWaitingPublish
	}
	if po.RevertOnFail != nil {
		sc.RevertOnFail = po.RevertOnFail
	}
	sc.Publish = mergePublish(sc.Publish, po.Publish)
	if po.TagFormat != "" {
		sc.TagFormat = po.TagFormat
	}
	// A nearer list replaces the inherited one whole rather than adding to it,
	// which is the only way a package can drop an alias its space declared.
	if po.AliasTags != nil {
		sc.AliasTags = po.AliasTags
	}
	// Webhooks replace on the same terms as aliasTags: a stated list is the
	// whole list, so a package can drop an endpoint its space declared, and
	// an explicit empty list is how a level opts out entirely.
	if po.Webhooks != nil {
		sc.Webhooks = po.Webhooks
	}
	// The two build keys replace on those same terms, and for the same
	// reason twice over: a package inside a space that declares `dist` may
	// produce nothing at all, and a package built only on one platform must
	// be able to narrow a list its space stated rather than add to it.
	if paths := (buildArtifactNames{po.BuildArtifacts, po.BuildOutputs}).paths(); paths != nil {
		sc.BuildOutputs, sc.BuildArtifacts = paths, paths
	}
	if po.BuildPlatforms != nil {
		sc.BuildPlatforms = po.BuildPlatforms
	}
	// The placement replaces as a pair rather than a half at a time: a level
	// that states where this package publishes has stated where it builds as
	// well, and half an inherited pair beside half a stated one would be a
	// value no level ever wrote.
	if po.Runtime != nil {
		sc.Runtime = po.Runtime
	}
	sc.Mining = mergeMining(sc.Mining, po.Mining)
	sc.Runtimes = mergeRuntimes(sc.Runtimes, po.Runtimes)
	if po.RunOnly != nil {
		sc.RunOnly = po.RunOnly
	}
	if po.Versioning != "" {
		sc.Versioning = po.Versioning
		sc.VersionGroup = ""
	}
	if po.VersionGroup != "" {
		sc.VersionGroup = po.VersionGroup
		sc.Versioning = ""
	}
	if po.Flow != nil {
		sc.Flow = mergeFlow(sc.Flow, po.Flow)
	}
	if len(po.Scripts)+len(po.ScriptGroups) > 0 {
		bindings := overlayScriptBindings(
			public.ScriptBindings{Scripts: sc.Scripts, Groups: sc.ScriptGroups},
			public.ScriptBindings{Scripts: po.Scripts, Groups: po.ScriptGroups})
		sc.Scripts, sc.ScriptGroups = bindings.Scripts, bindings.Groups
	}
	sc.Env = MergeEnv(sc.Env, po.Env)
	// autoVersion and autoPropagate are one setting under two names, so a
	// layer stating either replaces both, the way versioning and versionGroup
	// do. Keeping the key the layer wrote is what lets every later message
	// name it truthfully.
	if po.AutoVersion != nil || po.AutoPropagate != nil {
		sc.AutoVersion, sc.AutoPropagate = po.AutoVersion, po.AutoPropagate
	}
	// autoSign replaces whole, like autoVersion: `{enabled: false}` is how a
	// level switches off a block it inherits.
	if po.AutoSign != nil {
		sc.AutoSign = po.AutoSign
	}
	// The record policies overlay field by field, so a level can flip enabled
	// and keep the titles it inherited, or point at another repository and
	// keep the token it inherited.
	if po.Changelog != nil {
		base := sc.Changelog
		if base == nil {
			base = &ChangelogConfig{}
		}
		sc.Changelog = overlayChangelog(base, po.Changelog)
	}
	if po.GitHub != nil {
		base := sc.GitHub
		if base == nil {
			base = &GitHubConfig{}
		}
		sc.GitHub = overlayGitHub(base, po.GitHub)
	}
	if po.Src != "" {
		sc.Src = po.Src
	}
	if po.Concurrency != nil {
		sc.Concurrency = po.Concurrency
	}
	return sc
}

// boolValue reads a tri-state option that has reached the bottom of the
// ladder with nobody having set it: nil means the default, which for the
// space-shaped boolean is false.
func boolValue(b *bool) bool { return b != nil && *b }

// mergePublish overlays each stated policy field; adoption replaces whole.
func mergePublish(base, over *PublishConfig) *PublishConfig {
	if over == nil {
		return base
	}
	var out PublishConfig
	if base != nil {
		out = *base
	}
	if over.OrderKinds != nil {
		out.OrderKinds = over.OrderKinds
	}
	if over.BlockingKinds != nil {
		out.BlockingKinds = over.BlockingKinds
	}
	if over.AdoptPublished != nil {
		out.AdoptPublished = over.AdoptPublished
	}
	return &out
}

// rootDefaults renders the root file's space-shaped keys as the base of the
// ladder every space and every standalone package is folded through. Making
// the root a layer rather than a special case is what lets one merge function
// answer "who said this last" at every level.
//
// It carries only the keys whose sole path to a package is this fold.
// `env` and `scripts` are deliberately absent: each already reaches a package
// through a path that carries meaning the fold would flatten — script
// references resolve per scope, and packageExtras keeps the narrower "did the
// package itself say so" that the layered maps cannot. Anything added to the
// root file belongs in one pile or the other, never both.
func rootDefaults(c *File) SpaceConfig {
	paths := buildArtifactNames{c.BuildArtifacts, c.BuildOutputs}.paths()
	return SpaceConfig{
		IsBuildWaitingPublish: c.IsBuildWaitingPublish,
		RevertOnFail:          c.RevertOnFail,
		Publish:               c.Publish,
		Flow:                  c.Flow,
		TagFormat:             c.TagFormat,
		AliasTags:             c.AliasTags,
		Webhooks:              c.Webhooks,
		BuildOutputs:          paths,
		BuildArtifacts:        paths,
		BuildPlatforms:        c.BuildPlatforms,
		RunOnly:               c.RunOnly,
		Runtime:               c.Runtime, Runtimes: c.Runtimes, Mining: c.Mining,
		Versioning:    c.Versioning,
		AutoVersion:   c.AutoVersion,
		AutoPropagate: c.AutoPropagate,
		AutoSign:      c.AutoSign,
		Changelog:     c.Changelog,
		GitHub:        c.GitHub,
		Src:           c.Src,
	}
}

// spaceAsOverride reduces a space entry to the override layer it now is, so
// the root defaults underneath it merge through the same function every other
// layer uses. `path` and the space's own maps are not part of the merge:
// `path` is the space's identity rather than an overridable value, and
// `packages` and `dependencies` are layers of their own.
func spaceAsOverride(sc SpaceConfig) PackageConfig {
	paths := buildArtifactNames{sc.BuildArtifacts, sc.BuildOutputs}.paths()
	return PackageConfig{
		IsBuildWaitingPublish: sc.IsBuildWaitingPublish,
		RevertOnFail:          sc.RevertOnFail,
		Publish:               sc.Publish,
		Flow:                  sc.Flow,
		TagFormat:             sc.TagFormat,
		AliasTags:             sc.AliasTags,
		Webhooks:              sc.Webhooks,
		BuildOutputs:          paths,
		BuildArtifacts:        paths,
		BuildPlatforms:        sc.BuildPlatforms,
		RunOnly:               sc.RunOnly,
		Runtime:               sc.Runtime, Runtimes: sc.Runtimes, Mining: sc.Mining,
		Versioning:    sc.Versioning,
		VersionGroup:  sc.VersionGroup,
		Scripts:       sc.Scripts,
		ScriptGroups:  sc.ScriptGroups,
		AutoVersion:   sc.AutoVersion,
		AutoPropagate: sc.AutoPropagate,
		AutoSign:      sc.AutoSign,
		Env:           sc.Env,
		Custom:        sc.Custom,
		Changelog:     sc.Changelog,
		GitHub:        sc.GitHub,
		Src:           sc.Src,
		Concurrency:   sc.Concurrency,
	}
}

// spaceBase folds the root file's defaults under one space entry, producing
// the space configuration everything downstream reads. The entry keeps its
// own maps, which are layers rather than merged values.
func spaceBase(c *File, sc SpaceConfig) SpaceConfig {
	merged := mergePackageOverride(rootDefaults(c), spaceAsOverride(sc))
	merged.Path = sc.Path
	merged.Packages = sc.Packages
	merged.Dependencies = sc.Dependencies
	// The default is applied once nobody above has stated a mode, which is
	// the only point where "nobody" is known. A group reference is the other
	// way to say it, and stating both is what validation refuses, so the
	// default may not fill one in beside the other.
	if merged.Versioning == "" && merged.VersionGroup == "" {
		merged.Versioning = VersioningIndependent
	}
	return merged
}

// spaceOverride reduces a space folder's file to the space-shaped override it
// is, so the merge a package entry already goes through serves the space
// layer too. Its `packages` map is not part of the merge: it is a layer of
// its own, applied per package.
func spaceOverride(f SpaceFile) PackageConfig {
	paths := buildArtifactNames{f.BuildArtifacts, f.BuildOutputs}.paths()
	return PackageConfig{
		IsBuildWaitingPublish: f.IsBuildWaitingPublish,
		RevertOnFail:          f.RevertOnFail,
		Publish:               f.Publish,
		Flow:                  f.Flow,
		TagFormat:             f.TagFormat,
		AliasTags:             f.AliasTags,
		Webhooks:              f.Webhooks,
		BuildOutputs:          paths,
		BuildArtifacts:        paths,
		BuildPlatforms:        f.BuildPlatforms,
		RunOnly:               f.RunOnly,
		Runtime:               f.Runtime, Runtimes: f.Runtimes, Mining: f.Mining,
		Versioning:    f.Versioning,
		VersionGroup:  f.VersionGroup,
		Scripts:       f.Scripts,
		ScriptGroups:  f.ScriptGroups,
		AutoVersion:   f.AutoVersion,
		AutoPropagate: f.AutoPropagate,
		AutoSign:      f.AutoSign,
		Env:           f.Env,
		Custom:        f.Custom,
		Changelog:     f.Changelog,
		GitHub:        f.GitHub,
		Src:           f.Src,
		Concurrency:   f.Concurrency,
	}
}

// overrideLayer is one layer of a package's configuration: the entry itself,
// the label errors about it carry, and where its dependency declarations
// live. The layers are applied in order, nearest the package last.
type overrideLayer struct {
	po    PackageConfig
	label string
	src   DepSource
}

// applyLayers folds every present override layer onto a space-shaped base,
// in order, and returns the merged configuration together with the
// package-only knobs, whether any layer set an autoVersion block under either
// of its names, and the dependency declarations the layers contribute.
//
// One loop serves both kinds of package: a space package folds its four
// layers onto its space, a standalone package folds its two onto a synthetic
// base. The base's own `packages` map is dropped, because the result
// describes one package and a package holds no packages.
func applyLayers(c *File, base SpaceConfig, pkg string, layers []overrideLayer,
	declared []DeclaredDependency) (SpaceConfig, *packageExtras, bool, []DeclaredDependency, error) {
	ex := &packageExtras{}
	autoVersioned := false
	base.Packages = nil
	for _, l := range layers {
		if err := validatePackageLayer(l.label, l.po); err != nil {
			return base, ex, autoVersioned, declared, err
		}
		if err := validateMiningRule(marketFor(c), l.po.Mining, false); err != nil {
			return base, ex, autoVersioned, declared, fmt.Errorf("%s: %w", l.label, err)
		}
		base = mergePackageOverride(base, l.po)
		ex.apply(l.po)
		autoVersioned = autoVersioned || l.po.AutoVersion != nil || l.po.AutoPropagate != nil
		var err error
		if declared, err = collectPackageDeps(declared, pkg, l.src, l.po.Dependencies); err != nil {
			return base, ex, autoVersioned, declared, err
		}
	}
	return base, ex, autoVersioned, declared, nil
}

// mergeFlow overlays flow entries one by one: a nil entry inherits, a
// non-nil one — the explicit empty array included — replaces, which is how
// an override clears an inherited stage. A stage entry is one value in both
// its forms, so a layer that writes a stage key in either form replaces the
// whole inherited entry, scripts, label and constraints alike (§13.11).
//
// The version stage's entries have a second name each (propagate), and a pair
// is one entry: a layer stating either spelling replaces both inherited values,
// so at most one of the two is set once the ladder has merged.
//
// Login is merged like any other entry, and stays a space-level key by
// validation rather than by omission: validatePackageLayer refuses it on a
// package layer, so the only layers that can carry one here are the root
// defaults, the space entry and the space folder's own file — the three that
// speak for a whole space.
func mergeFlow(base, over *SpaceFlowConfig) *SpaceFlowConfig {
	var out SpaceFlowConfig
	// Load fills every space's flow in, but discovery also serves callers that
	// build a config by hand, and an absent object means the same as an empty
	// one.
	if base != nil {
		out = *base
	}
	pick := func(dst *[]string, src []string) {
		if src != nil {
			*dst = src
		}
	}
	pickPair := func(dst, dstSynonym *[]string, src, srcSynonym []string) {
		if src != nil || srcSynonym != nil {
			*dst, *dstSynonym = src, srcSynonym
		}
	}
	// A stage entry is restated when the layer wrote its key in either form:
	// the whole inherited entry then goes, its object half included, and the
	// version pair goes together under both spellings.
	restated := make(map[string]bool)
	for _, stage := range []struct {
		name string
		list []string
	}{
		{public.FlowStageBuild, over.Build}, {public.FlowStageTest, over.Test},
		{public.FlowStagePublish, over.Publish}, {public.FlowStageSign, over.Sign},
		{public.FlowStageAnnounce, over.Announce}, {public.FlowStageLogin, over.Login},
	} {
		if stage.list != nil || hasStageObject(over, stage.name) {
			restated[stage.name] = true
			*fieldOf(&out, stage.name) = stage.list
		}
	}
	if over.Version != nil || over.Propagate != nil ||
		hasStageObject(over, public.FlowStageVersion) || hasStageObject(over, public.FlowStagePropagate) {
		restated[public.FlowStageVersion], restated[public.FlowStagePropagate] = true, true
		out.Version, out.Propagate = over.Version, over.Propagate
	}
	out.Stages = replaceStages(out.Stages, over.Stages, restated)
	out.StageHooks = overlayStageHooks(out.StageHooks, over.StageHooks)
	if len(over.Groups) != 0 {
		out.Groups = make(map[string]public.StageGroupConfig, len(out.Groups)+len(over.Groups))
		if base != nil {
			for key, group := range base.Groups {
				out.Groups[key] = group
			}
		}
		for key, group := range over.Groups {
			out.Groups[key] = group
		}
	}
	pick(&out.BeforeAll, over.BeforeAll)
	pick(&out.BeforeSign, over.BeforeSign)
	pick(&out.PostSign, over.PostSign)
	pickPair(&out.BeforeVersion, &out.BeforePropagate, over.BeforeVersion, over.BeforePropagate)
	pickPair(&out.PostVersion, &out.PostPropagate, over.PostVersion, over.PostPropagate)
	pick(&out.BeforeBuild, over.BeforeBuild)
	pick(&out.PostBuild, over.PostBuild)
	pick(&out.BeforeTest, over.BeforeTest)
	pick(&out.PostTest, over.PostTest)
	pick(&out.BeforePublish, over.BeforePublish)
	pick(&out.PostPublish, over.PostPublish)
	pick(&out.BeforeAnnounce, over.BeforeAnnounce)
	pick(&out.PostAnnounce, over.PostAnnounce)
	pick(&out.OnFail, over.OnFail)
	pick(&out.OnSkip, over.OnSkip)
	return &out
}

// applyMerged copies onto the package what its merged configuration and its
// own layers resolved to. Everything space-shaped is read off the merged
// config, which is where the whole ladder — root, space, space file, the
// package's own layers — has already settled it; only the two genuinely
// package-only answers come from the fold itself.
func applyMerged(pkg *model.Package, merged SpaceConfig, ex *packageExtras) {
	pkg.BuildWeight, pkg.PublishWeight = packageWeights(merged.Concurrency)
	pkg.Src = merged.Src
	pkg.Changelog = changelogSpec(merged.Changelog, merged.GitHub)
	pkg.GitHub = githubSpec(merged.GitHub)
	pkg.Webhooks = merged.Webhooks
	pkg.ManifestNames = ex.manifestNames
	pkg.OwnScripts, pkg.OwnScriptGroups = ex.own.Scripts, ex.own.Groups
}

// packageExtras carries the package-only override knobs — the keys that are
// not space-shaped — across the layers.
type packageExtras struct {
	manifestNames []string
	// ignore accumulates every layer's patterns rather than replacing, which
	// is the one merge rule this key has: the levels concatenate, so a nearer
	// layer adds to what it inherited and re-includes with "!" what it wants
	// back.
	ignore []string
	// own accumulates what the package itself declares, layer by layer
	// and without its space's or the top level's. mergePackageOverride folds
	// the same names into the layered map a resolution reads; this keeps the
	// narrower answer, which only the fold is in a position to know.
	own public.ScriptBindings
}

// apply folds one layer's package-only keys in.
func (ex *packageExtras) apply(po PackageConfig) {
	if len(po.Scripts)+len(po.ScriptGroups) > 0 {
		// Nearer layers come later, so overlaying is the same precedence
		// mergePackageOverride gives the layered map.
		ex.own = overlayScriptBindings(ex.own, public.ScriptBindings{Scripts: po.Scripts, Groups: po.ScriptGroups})
	}
	ex.ignore = append(ex.ignore, po.Ignore...)
	if len(po.ManifestNames) > 0 {
		// A list replaces rather than appends: the layer nearest the package
		// states what the package is called, and adding to an inherited list
		// could never take a name away again.
		ex.manifestNames = po.ManifestNames
	}
}

func overlayFormat(base, over EntryFormatConfig) EntryFormatConfig {
	if over.DateFormat != "" {
		base.DateFormat = over.DateFormat
	}
	if over.BreakingTitle != "" {
		base.BreakingTitle = over.BreakingTitle
	}
	if over.FeaturesTitle != "" {
		base.FeaturesTitle = over.FeaturesTitle
	}
	if over.FixesTitle != "" {
		base.FixesTitle = over.FixesTitle
	}
	if over.DependenciesTitle != "" {
		base.DependenciesTitle = over.DependenciesTitle
	}
	if over.ReleaseName != "" {
		base.ReleaseName = over.ReleaseName
	}
	// A list replaces rather than merges, for the same reason manifestNames
	// does: the layer nearest the package states what it writes, and adding to
	// an inherited list could never take a line away again. Selecting which
	// packages an inherited line reaches is what the line filters are for.
	if len(over.Header) > 0 {
		base.Header = over.Header
	}
	if len(over.Footer) > 0 {
		base.Footer = over.Footer
	}
	if over.DependencyLink != "" {
		base.DependencyLink = over.DependencyLink
	}
	if over.NoChangesText != "" {
		base.NoChangesText = over.NoChangesText
	}
	// The section order replaces whole, for the reason header and footer do:
	// the nearer layer states what the entry renders and in what order, and
	// appending to an inherited order could never take a section away or move
	// one earlier.
	if len(over.Sections) > 0 {
		base.Sections = over.Sections
	}
	base.Authors = overlayAuthors(base.Authors, over.Authors)
	base.CommitRefs = overlayCommitRefs(base.CommitRefs, over.CommitRefs)
	return base
}

// overlayCommitRefs folds one layer's commitRefs object onto what it
// inherited, field by field for the reason overlayAuthors does: a space that
// turns references on and a package that only changes the link template should
// not have to restate the rest. An empty string is the absence of a value,
// which is why "off" is spelled out as a placement — only a value can defeat a
// broader layer's "suffix".
func overlayCommitRefs(base, over *CommitRefsConfig) *CommitRefsConfig {
	if over == nil {
		return base
	}
	out := CommitRefsConfig{}
	if base != nil {
		out = *base
	}
	if over.Placement != "" {
		out.Placement = over.Placement
	}
	if over.Format != "" {
		out.Format = over.Format
	}
	if over.Link != "" {
		out.Link = over.Link
	}
	return &out
}

// overlayAuthors folds one layer's authors object onto what it inherited.
//
// The object overlays field by field rather than replacing whole, which is
// what makes the six keys independently inheritable: a space that turns
// attribution on and a package that only renames the section should not have
// to restate the other five. An empty string is the absence of a value — the
// reason "off" is spelled out as a placement rather than expressed by leaving
// the key out, since only a value can defeat a broader layer's "both". The two
// lists replace whole, for the same reason header and footer do: adding to an
// inherited list could never take a pattern away again.
func overlayAuthors(base, over *AuthorsConfig) *AuthorsConfig {
	if over == nil {
		return base
	}
	out := AuthorsConfig{}
	if base != nil {
		out = *base
	}
	if over.Placement != "" {
		out.Placement = over.Placement
	}
	if over.Format != "" {
		out.Format = over.Format
	}
	if over.Commits != "" {
		out.Commits = over.Commits
	}
	if over.Title != "" {
		out.Title = over.Title
	}
	if len(over.Include) > 0 {
		out.Include = over.Include
	}
	if len(over.Exclude) > 0 {
		out.Exclude = over.Exclude
	}
	return &out
}

func overlayChangelog(base, over *ChangelogConfig) *ChangelogConfig {
	out := *base
	if over.Enabled != nil {
		out.Enabled = over.Enabled
	}
	if len(over.Channels) > 0 {
		out.Channels = over.Channels
	}
	if over.File != "" {
		out.File = over.File
	}
	if len(over.FileTitle) > 0 {
		out.FileTitle = over.FileTitle
	}
	if over.EntrySpacing != nil {
		out.EntrySpacing = over.EntrySpacing
	}
	out.EntryFormatConfig = overlayFormat(out.EntryFormatConfig, over.EntryFormatConfig)
	return &out
}

func overlayGitHub(base, over *GitHubConfig) *GitHubConfig {
	out := *base
	if over.Enabled != nil {
		out.Enabled = over.Enabled
	}
	if len(over.Channels) > 0 {
		out.Channels = over.Channels
	}
	if over.Owner != "" {
		out.Owner = over.Owner
	}
	if over.Repo != "" {
		out.Repo = over.Repo
	}
	if over.APIURL != "" {
		out.APIURL = over.APIURL
	}
	if over.TokenEnv != "" {
		out.TokenEnv = over.TokenEnv
	}
	if over.AllPackages != nil {
		out.AllPackages = over.AllPackages
	}
	if over.Draft != nil {
		out.Draft = over.Draft
	}
	out.EntryFormatConfig = overlayFormat(out.EntryFormatConfig, over.EntryFormatConfig)
	return &out
}

// packageWeights resolves a package's concurrency override onto its stage
// weights. The shape was validated with the layer; absence and 0 mean 1,
// the ordinary cost — deliberately unlike the top-level key, where 0 means
// the number of CPUs, because a weight has no CPU reading.
func packageWeights(conc []int) (build, publish int) {
	build, publish = 1, 1
	switch len(conc) {
	case 1:
		build, publish = conc[0], conc[0]
	case 2:
		build, publish = conc[0], conc[1]
	}
	return max(1, build), max(1, publish)
}

// recordFormat maps the config entry-format options onto the resolved model.
// gh is the package's github policy, which the record borrows its forge
// coordinates from; the changelog destination has none of its own and links to
// the same repository the releases live in.
func recordFormat(f EntryFormatConfig, gh *GitHubConfig) model.RecordFormat {
	out := model.RecordFormat{
		DateFormat:        f.DateFormat,
		BreakingTitle:     f.BreakingTitle,
		FeaturesTitle:     f.FeaturesTitle,
		FixesTitle:        f.FixesTitle,
		DependenciesTitle: f.DependenciesTitle,
		ReleaseName:       f.ReleaseName,
		Header:            entryLines(f.Header),
		Footer:            entryLines(f.Footer),
		DependencyLink:    f.DependencyLink,
		NoChangesText:     f.NoChangesText,
	}
	// The section order was resolved and validated by validateEntryFormat,
	// which every layer that may carry one passes through; resolving it again
	// here can only reproduce that answer, so the error is discarded rather
	// than given a second, later, worse-placed report.
	out.Sections, _ = resolveSections("", f.Sections)
	// The nested objects flatten here: the resolved model is a value the
	// renderer and the releaser key both read field by field, and a pointer in
	// it would make two policies that say the same thing compare unequal.
	if a := f.Authors; a != nil {
		out.AuthorsPlacement = a.Placement
		out.AuthorsFormat = a.Format
		out.AuthorsCommits = a.Commits
		out.AuthorsInclude = a.Include
		out.AuthorsExclude = a.Exclude
		out.AuthorsTitle = a.Title
	}
	if r := f.CommitRefs; r != nil {
		out.CommitRefsPlacement = r.Placement
		out.CommitRefsFormat = r.Format
		out.CommitRefsLink = r.Link
	}
	if gh != nil {
		out.LinkOwner, out.LinkRepo, out.LinkAPIURL = gh.Owner, gh.Repo, gh.APIURL
	}
	return out
}

// entryLines maps a configured line list onto the resolved model. Nil stays
// nil so that "no lines" costs no allocation on the overwhelming majority of
// packages, which configure none.
func entryLines(lines []EntryLine) []model.EntryLine {
	if len(lines) == 0 {
		return nil
	}
	out := make([]model.EntryLine, len(lines))
	for i, l := range lines {
		out[i] = model.EntryLine{
			Line:     l.Line,
			Package:  l.Package,
			Space:    l.Space,
			Group:    l.Group,
			Channels: l.Channels,
		}
	}
	return out
}

// changelogSpec resolves a changelog config onto a package's record policy.
// Nil-safe like IsEnabled: DiscoverPackages accepts configs that skipped
// Load's optional-object filling.
func changelogSpec(cc *ChangelogConfig, gc *GitHubConfig) model.ChangelogSpec {
	if cc == nil {
		cc = &ChangelogConfig{}
	}
	return model.ChangelogSpec{
		Enabled:      cc.IsEnabled(),
		Channels:     cc.RecordChannels(),
		File:         cc.File,
		FileTitle:    entryLines(cc.FileTitle),
		EntrySpacing: cc.EntrySpacingOrDefault(),
		Format:       recordFormat(cc.EntryFormatConfig, gc),
	}
}

// githubSpec resolves a github config onto a package's record policy.
// Nil-safe, for the same reason as changelogSpec.
func githubSpec(gc *GitHubConfig) model.GitHubSpec {
	if gc == nil {
		gc = &GitHubConfig{}
	}
	return model.GitHubSpec{
		Enabled:     gc.IsEnabled(),
		Channels:    gc.RecordChannels(),
		AllPackages: gc.IsAllPackagesEnabled(),
		Draft:       gc.IsDraftEnabled(),
		Owner:       gc.Owner,
		Repo:        gc.Repo,
		APIURL:      gc.APIURL,
		TokenEnv:    gc.TokenEnv,
		Format:      recordFormat(gc.EntryFormatConfig, gc),
	}
}

// openFolderConfigWithin probes a folder for its in-folder dispat config file — the
// same names and formats the root config resolves through, minus what the
// folder's .dispatexclude excludes — and returns the document it holds, keys
// spelled as written. An absent file yields an empty path and a nil map, which
// every caller reads as "this folder says nothing".
func openFolderConfigWithin(dir, sourceRoot string) (map[string]any, string, error) {
	names, err := configCandidates(dir)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", DispatexcludeName, err)
	}
	if len(names) == 0 {
		return nil, "", nil
	}
	p := filepath.Join(dir, names[0])
	t, err := readTree(p)
	if err != nil {
		return nil, p, err
	}
	if err := ValidateCapturedSources(sourceRoot, t.Files); err != nil {
		return nil, p, err
	}
	if err := refuseRemovedExecutionKeys(t.Root); err != nil {
		return nil, p, err
	}
	return t.Root, p, nil
}

// refuseNestedRoot rejects a folder file declaring one of the keys only a
// monorepo root may declare. The folder holds a repository of its own, and a
// nested root must be ignored rather than half-merged; role and remedy name
// what the folder was being read as and how to take it out of the walk.
func refuseNestedRoot(raw map[string]any, path, role, remedy string, keys ...string) error {
	for _, key := range keys {
		if isSet(raw, key) {
			return fmt.Errorf(
				"%s declares %s, so the folder looks like a monorepo root of its own rather than a %s; %s, or remove the file",
				path, key, role, remedy)
		}
	}
	return nil
}

// loadPackageFile probes a package folder for its in-folder dispat config
// file and decodes it as a PackageConfig, the file's top-level object.
func loadPackageFile(dir string) (PackageConfig, string, error) {
	return loadPackageFileWithin(dir, "")
}

func loadPackageFileWithin(dir, sourceRoot string) (PackageConfig, string, error) {
	var pc PackageConfig
	raw, p, err := openFolderConfigWithin(dir, sourceRoot)
	if err != nil || raw == nil {
		return pc, p, err
	}
	if err := refuseNestedRoot(raw, p, "package",
		"exclude the folder with "+DispatexcludeName, "spaces", "packages"); err != nil {
		return pc, p, err
	}
	if err := decodePackageConfig(settings(raw), &pc); err != nil {
		return pc, p, fmt.Errorf("invalid format in %s: %w", p, withSchemaHint(err))
	}
	if pc.Path != "" {
		return pc, p, fmt.Errorf(
			"%s: %s", p, pathRefused("a package folder's config file"))
	}
	if err := refuseFolderSectionBumps(p, formatsOf(pc.Changelog, pc.GitHub)...); err != nil {
		return pc, p, err
	}
	return pc, p, nil
}

// loadSpaceFile probes a space folder for its in-folder dispat config file
// and decodes it as a SpaceFile, the space's own configuration overriding
// what the root file says about it. `path` has no field to land in — the
// folder the file sits in already is the space's path — so it is reported by
// name rather than as a bare unknown key.
func loadSpaceFile(dir string) (SpaceFile, string, error) {
	return loadSpaceFileWithin(dir, "")
}

func loadSpaceFileWithin(dir, sourceRoot string) (SpaceFile, string, error) {
	var sf SpaceFile
	raw, p, err := openFolderConfigWithin(dir, sourceRoot)
	if err != nil || raw == nil {
		return sf, p, err
	}
	if err := refuseNestedRoot(raw, p, "space folder",
		"drop the space from the root config", "spaces"); err != nil {
		return sf, p, err
	}
	if isSet(raw, "path") {
		return sf, p, fmt.Errorf("%s: %s", p, pathRefused("a space folder's config file"))
	}
	if err := refusePackageEntryKeys(p+": packages", rawEntries(raw, "packages")); err != nil {
		return sf, p, err
	}
	if err := decodeSpaceFile(settings(raw), &sf); err != nil {
		return sf, p, fmt.Errorf("invalid format in %s: %w", p, withSchemaHint(err))
	}
	// Before the merge, which keeps only one key of each pair: once merged,
	// a file stating both would silently lose one of them.
	if err := refuseContradictoryKeys(p, spaceOverride(sf)); err != nil {
		return sf, p, err
	}
	if err := refuseFolderSectionBumps(p, formatsOf(sf.Changelog, sf.GitHub)...); err != nil {
		return sf, p, err
	}
	return sf, p, nil
}

// pathRefused is the one sentence every layer that may not set `path` gives,
// so a space entry, a space file and a package file all explain the rule the
// same way.
func pathRefused(where string) string {
	return fmt.Sprintf(
		"path cannot be set in %s: a folder's location is the folder itself, and only a top-level packages entry declares a package elsewhere",
		where)
}

// excludedDir is a folder a space's .dispatexclude kept out of discovery, so an
// entry naming it can be told apart from an entry naming nothing at all.
type excludedDir struct{ space, name string }

// ExcludedDir names one folder a space's .dispatexclude dropped from
// discovery. Discovery returns the list so the caller can say so at debug: a
// package that silently vanishes from the workspace is the hardest absence to
// diagnose, because nothing else ever mentions it again.
type ExcludedDir struct{ Space, Name string }

// keyCheck proves that every key of a `packages` map matched exactly one
// folder. An unmatched key is the same class of typo as an unknown dependency
// endpoint; a key matching two folders (names differing only by case) has no
// single package to configure; a key naming an excluded folder gets the
// exclusion spelled out rather than the typo message.
type keyCheck struct {
	label      string                   // the map, as the error names it
	entries    map[string]PackageConfig // the keys to account for
	consumed   map[string][]string      // key -> folders it matched
	ignored    []excludedDir            // folders excluded by .dispatexclude
	missing    string                   // what a key matching nothing means
	standalone bool                     // entries with a path declare one, and match no folder
}

func (k keyCheck) run() error {
	keys := make([]string, 0, len(k.entries))
	for key := range k.entries {
		keys = append(keys, key)
	}
	sort.Strings(keys) // one config, one first error
	for _, key := range keys {
		if k.standalone && k.entries[key].Path != "" {
			continue
		}
		matches := k.consumed[key]
		if len(matches) > 1 {
			sort.Strings(matches)
			return fmt.Errorf("config: %s[%q] matches folders %s ambiguously (keys are matched case-insensitively)",
				k.label, key, strings.Join(matches, ", "))
		}
		if len(matches) == 1 {
			continue
		}
		for _, ig := range k.ignored {
			if strings.EqualFold(ig.name, key) {
				return fmt.Errorf("config: %s[%q]: folder %q in space %q is excluded by %s",
					k.label, key, ig.name, ig.space, DispatexcludeName)
			}
		}
		return fmt.Errorf("config: %s[%q] %s", k.label, key, k.missing)
	}
	return nil
}

// loadExclude reads a folder's .dispatexclude patterns; an absent file
// means none.
func loadExclude(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, DispatexcludeName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var patterns []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns, nil
}

// sameDir reports whether two paths name the same folder, by identity rather
// than by string, so a symlinked, relative or differently-cased path still
// matches itself. A path that cannot be stat'ed is nobody's twin.
func sameDir(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}

// excludedName reports whether a folder name matches one of the space's
// .dispatexclude patterns.
func excludedName(patterns []string, name string) bool {
	for _, p := range patterns {
		if globx.IsMatch(p, name) {
			return true
		}
	}
	return false
}
