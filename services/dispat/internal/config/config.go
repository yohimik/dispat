// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

// Package config loads and validates the monorepo configuration file and
// discovers the packages living inside the configured spaces.
//
// The configuration model itself — the structs a config file decodes into —
// is public, in the pkg/models module, so external tooling can author
// configurations as typed values; this package aliases those types and owns
// everything that needs the rest of the CLI: loading, validation, defaulting
// and workspace discovery.
package config

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
	"github.com/yohimik/dispat/pkg/ccme"
	public "github.com/yohimik/dispat/pkg/models"
	lib "github.com/yohimik/kit/pkg/config"

	"github.com/yohimik/dispat/services/dispat/internal/cond"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/globx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

// The configuration model, aliased from the public package so the rest of the
// CLI keeps importing internal/config alone.
type (
	File                     = public.File
	Script                   = public.Script
	RunConfig                = public.RunConfig
	EntryFormatConfig        = public.EntryFormatConfig
	AuthorsConfig            = public.AuthorsConfig
	SectionConfig            = public.SectionConfig
	CommitRefsConfig         = public.CommitRefsConfig
	EntryLine                = public.EntryLine
	ChangelogConfig          = public.ChangelogConfig
	GitHubConfig             = public.GitHubConfig
	CommitConfig             = public.CommitConfig
	SpaceConfig              = public.SpaceConfig
	SpaceFile                = public.SpaceFile
	PathList                 = public.PathList
	StageRelation            = public.StageRelation
	PublishConfig            = public.PublishConfig
	AdoptPublishedConfig     = public.AdoptPublishedConfig
	SpaceFlowConfig          = public.SpaceFlowConfig
	PackageConfig            = public.PackageConfig
	VersionGroupConfig       = public.VersionGroupConfig
	AutoVersionConfig        = public.AutoVersionConfig
	AutoSignConfig           = public.AutoSignConfig
	AutoVersionReplaceConfig = public.AutoVersionReplaceConfig
	DependencyConfig         = public.DependencyConfig
	Dependencies             = public.Dependencies
	ProviderList             = public.ProviderList
	AliasTagConfig           = public.AliasTagConfig
	WebhookConfig            = public.WebhookConfig
	WebhookHeader            = public.WebhookHeader
	RepositoryOverrideConfig = public.RepositoryOverrideConfig
	RepositoryBaselineConfig = public.RepositoryBaselineConfig
	RepositoryLinkConfig     = public.RepositoryLinkConfig

	ParserConfig            = public.ParserConfig
	ParserPropagationConfig = public.ParserPropagationConfig
	ParserLimitsConfig      = public.ParserLimitsConfig
)

// Providers builds a package's dependency list out of plain provider names.
var Providers = public.Providers

// Values of the commitErrors key; see the public package for semantics.
const (
	CommitErrorsWarn  = public.CommitErrorsWarn
	CommitErrorsError = public.CommitErrorsError
)

// Versioning values of a space; see the public package for semantics.
const (
	VersioningIndependent           = public.VersioningIndependent
	VersioningFixed                 = public.VersioningFixed
	VersioningFixedSparse           = public.VersioningFixedSparse
	VersioningFixedMajorMinor       = public.VersioningFixedMajorMinor
	VersioningFixedMajorMinorSparse = public.VersioningFixedMajorMinorSparse
	VersioningFixedMajor            = public.VersioningFixedMajor
	VersioningFixedMajorSparse      = public.VersioningFixedMajorSparse
	VersioningNone                  = public.VersioningNone
)

// versioningNames lists every accepted versioning value in the order error
// messages spell them: the default first, then the shared modes from the most
// shared to the least, then none, which shares nothing and releases nothing.
// It is the single list normalizeVersioning matches against and every
// "want ..." message is rendered from, so a mode can never be accepted by one
// and omitted by the other.
var versioningNames = []string{
	VersioningIndependent,
	VersioningFixed,
	VersioningFixedSparse,
	VersioningFixedMajorMinor,
	VersioningFixedMajorMinorSparse,
	VersioningFixedMajor,
	VersioningFixedMajorSparse,
	VersioningNone,
}

// Sharing values of a versioning group's counter and channels axes; see the
// public package for semantics.
const (
	SharingFixed       = public.SharingFixed
	SharingIndependent = public.SharingIndependent
)

// sharingNames lists the accepted values of a sharing axis, the default
// first, for the same reason versioningNames does: one list is matched
// against and rendered from, so an axis cannot be accepted by one and omitted
// by the other.
var sharingNames = []string{SharingFixed, SharingIndependent}

// sharedVersioningNames lists the modes a versionGroups declaration accepts:
// versioningNames without the independent default, which shares nothing.
func sharedVersioningNames() []string {
	out := make([]string, 0, len(versioningNames)-1)
	for _, name := range versioningNames {
		if model.Versioning(name).IsShared() {
			out = append(out, name)
		}
	}
	return out
}

// quotedNames renders a list of accepted values for an error message as
// `"a", "b" or "c"`.
func quotedNames(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = strconv.Quote(name)
	}
	if len(quoted) < 2 {
		return strings.Join(quoted, "")
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " or " + quoted[len(quoted)-1]
}

// DefaultNonPackageScopes returns the scopes exempt from the unknown-include
// error by default. "release" is dispat's own release-commit scope.
func DefaultNonPackageScopes() []string { return public.DefaultNonPackageScopes() }

// scriptRefs returns every script reference field of the space, labelled for
// error messages, so validation and resolution never disagree about the list.
func scriptRefs(s *SpaceConfig) map[string][]string {
	refs := flowStageRefs(s.Flow)
	for field, list := range map[string][]string{
		"flow.build":                    s.Flow.Build,
		"flow.test":                     s.Flow.Test,
		"flow.publish":                  s.Flow.Publish,
		"flow.version":                  s.Flow.Version,
		"flow.propagate":                s.Flow.Propagate,
		"flow.sign":                     s.Flow.Sign,
		"flow.login":                    s.Flow.Login,
		"flow.announce":                 s.Flow.Announce,
		"flow.beforeAll":                s.Flow.BeforeAll,
		"flow.beforeSign":               s.Flow.BeforeSign,
		"flow.postSign":                 s.Flow.PostSign,
		"flow.beforeVersion":            s.Flow.BeforeVersion,
		"flow.postVersion":              s.Flow.PostVersion,
		"flow.beforePropagate":          s.Flow.BeforePropagate,
		"flow.postPropagate":            s.Flow.PostPropagate,
		"flow.beforeBuild":              s.Flow.BeforeBuild,
		"flow.postBuild":                s.Flow.PostBuild,
		"flow.beforeTest":               s.Flow.BeforeTest,
		"flow.postTest":                 s.Flow.PostTest,
		"flow.beforePublish":            s.Flow.BeforePublish,
		"flow.postPublish":              s.Flow.PostPublish,
		"flow.beforeAnnounce":           s.Flow.BeforeAnnounce,
		"flow.postAnnounce":             s.Flow.PostAnnounce,
		"flow.onFail":                   s.Flow.OnFail,
		"flow.onSkip":                   s.Flow.OnSkip,
		"publish.adoptPublished.verify": adoptVerifyRefs(s.Publish),
	} {
		refs[field] = list
	}
	return refs
}

// adoptVerifyRefs are the script names a level's publish.adoptPublished
// names, nil when it names none.
func adoptVerifyRefs(publish *PublishConfig) []string {
	if publish == nil || publish.AdoptPublished == nil {
		return nil
	}
	return publish.AdoptPublished.Verify
}

// runHookRefs returns the run-level hook references, labelled for error
// messages.
func runHookRefs(c *File) map[string][]string {
	return map[string][]string{
		"run.beforeAll":    c.Run.BeforeAll,
		"run.postAll":      c.Run.PostAll,
		"run.beforeCommit": c.Run.BeforeCommit,
		"run.afterCommit":  c.Run.AfterCommit,
		"run.postCommit":   c.Run.PostCommit,
		"run.beforePush":   c.Run.BeforePush,
		"run.afterPush":    c.Run.AfterPush,
	}
}

var validLevels = map[string]bool{
	"trace": true, "debug": true, "info": true, "warn": true, "error": true,
}

// scriptScope is where a script reference may resolve: the names in view,
// plus the sentence an error uses to say where the name was looked for.
// Keeping the two together is what stops a resolution site and its error
// message from describing different sets of names.
type scriptScope struct {
	public.ScriptBindings
	hint string
}

// packageScope is the scope a package's references resolve in: the file's
// scripts overlaid with the space's, then the package's. sc arrives already
// merged, so its own map carries both of the lower two levels and this only
// has to add the top one underneath.
func packageScope(c *File, sc SpaceConfig) scriptScope {
	return scriptScope{
		ScriptBindings: overlayScriptBindings(
			public.ScriptBindings{Scripts: c.Scripts, Groups: c.ScriptGroups},
			public.ScriptBindings{Scripts: sc.Scripts, Groups: sc.ScriptGroups}),
		hint: "no scripts entry in the package, its space or the top level",
	}
}

// rootScope is the scope of the run hooks: they execute once at the
// repository root, with no package in view, so only the file's scripts are.
func rootScope(c *File) scriptScope {
	return scriptScope{
		ScriptBindings: public.ScriptBindings{Scripts: c.Scripts, Groups: c.ScriptGroups},
		hint:           "no top-level scripts entry",
	}
}

// commands resolves a sequence of script references into the shell commands
// they name, preserving order. Unknown references were rejected by check, so
// resolution cannot silently drop one.
//
// A reference contributes every command its script binds, so the two levels of
// ordering — the references, and the commands inside each — flatten into the
// one order the sequence runs in.
func (s scriptScope) commands(refs []string) []string {
	if len(refs) == 0 {
		return nil
	}
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if cmds, ok := s.Script(ref); ok {
			out = append(out, cmds...)
		}
	}
	return out
}

// check verifies that every labelled script reference is non-empty and
// resolves in the scope, so validation and command resolution can never
// disagree about a list. prefix locates the owner in the error ("space
// \"libs\": "). Fields are checked in name order, so a config with several
// mistakes always reports the same one first.
func (s scriptScope) check(refs map[string][]string, prefix string) error {
	fields := make([]string, 0, len(refs))
	for field := range refs {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	for _, field := range fields {
		for _, ref := range refs[field] {
			if ref == "" {
				return fmt.Errorf("%s%s contains an empty script reference", prefix, field)
			}
			if key, group, grouped := public.FoldLookup(s.Groups, ref); grouped {
				if err := s.checkGroup(key, group, prefix); err != nil {
					return err
				}
				continue
			}
			if _, _, ok := public.FoldLookup(s.Scripts, ref); !ok {
				return fmt.Errorf("%s%s references unknown script %q (%s)", prefix, field, ref, s.hint)
			}
		}
	}
	return nil
}

// checkSpaceRefs verifies every script reference a space-shaped config makes
// (its flow entries and its autoVersion.syncLock, under whichever name the
// block was written) against the scope of the package it was merged for. It
// runs per package, not per space, because a package may be the level that
// defines the script its space's flow names.
func (s scriptScope) checkSpaceRefs(label string, sc SpaceConfig) error {
	if err := s.ValidateGroups(); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	// Only a use in this package requires a complete group. A run may
	// select different members of the same declaration in each package.
	for _, name := range sortedKeys(sc.Flow.Stages) {
		entry := sc.Flow.Stages[name]
		if entry.Group != nil {
			if err := s.checkGroupAt(scriptFlowPrefix+name, inlineFlowScriptGroup(entry), label+": "); err != nil {
				return err
			}
		}
	}
	if err := s.check(scriptRefs(&sc), label+": "); err != nil {
		return err
	}
	av, key := resolveAutoVersionSetting(sc)
	if av == nil {
		return nil
	}
	return s.check(map[string][]string{key + ".syncLock": av.SyncLock}, label+": ")
}

// checkScriptValues rejects the ways a scripts map itself can be unusable, at
// whichever level holds it: a nameless entry, a name bound to no command at
// all, and a blank command inside a sequence.
//
// An empty array is the "no command at all" case rather than a way of clearing
// an inherited name — a name that resolves to nothing is what a missing name
// already is, said less clearly — so it reads as the same mistake as `""` and
// gets the same message. A blank command among several is reported by index,
// because "scripts[\"build\"] is empty" would be false of the entry the reader
// then goes and looks at.
func checkScriptValues(label string, scripts map[string]Script) error {
	for name, cmds := range scripts {
		if name == "" {
			return fmt.Errorf("%s: scripts contains an empty script name", label)
		}
		if len(cmds) == 0 {
			return fmt.Errorf("%s: scripts[%q] is empty", label, name)
		}
		for i, cmd := range cmds {
			if strings.TrimSpace(cmd) != "" {
				continue
			}
			if len(cmds) == 1 {
				return fmt.Errorf("%s: scripts[%q] is empty", label, name)
			}
			return fmt.Errorf("%s: scripts[%q][%d] is empty", label, name, i)
		}
	}
	return nil
}

// Load reads and validates the configuration file. When flags is non-nil the
// "concurrency", "log-level" and "log-format" flags override the file, but only
// where the caller actually passed one: an unset flag carries a default, and a
// default is not an instruction. Defaults applied afterwards: concurrency 0
// means the number of CPUs, logLevel defaults to "info", logFormat to
// "pretty".
// defaultFileNames are the config file names the CLI looks for, in order,
// when --config is not explicitly set: the file `dispat init` writes under
// each of its formats. The first that exists wins.
var defaultFileNames = []string{"dispat.json", "dispat.yaml", "dispat.yml", "dispat.toml"}

// ExplicitFile is the configuration file a --config flag names: the name
// itself when it is absolute, joined to root otherwise. Whether the file
// exists is the load's question, which names the path when it does not.
func ExplicitFile(root, name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(root, name)
}

// ResolveFile is ResolveConfigFile without the parsed tree, for a caller that
// only needs to know which file and which root.
func ResolveFile(root, name string, explicit bool) (path, resolvedRoot string, err error) {
	found, err := ResolveConfigFile(root, name, explicit)
	return found.Path, found.Root, err
}

// ResolvedFile is the configuration file a command loads, the monorepo root
// it establishes, and the tree the ascent already parsed it into, which
// LoadResolvedControl reads instead of the file.
type ResolvedFile struct {
	Path string
	Root string
	tree *tree
}

// readTree is the parsed file, read now when the ascent did not parse it: an
// explicit file, or one that could not be read, whose error is the one to
// report.
func (f ResolvedFile) readTree() (*tree, error) {
	if f.tree != nil {
		return f.tree, nil
	}
	return readTree(f.Path)
}

// ResolveConfigFile returns the configuration file to load and the monorepo
// root it establishes. An explicitly named file is used as-is, relative to
// root — a typo there must fail loudly, not fall back to a different file —
// while the default resolves to the first of
// defaultFileNames that exists in root or, failing that, in any parent
// directory up to the filesystem root: the ascent is what lets the CLI run
// from inside a package folder, with the config's own directory becoming the
// effective monorepo root.
//
// A space folder and a package folder may both carry a dispat config file of
// their own — their override layers — so what a found file declares decides
// whether the ascent ends there:
//
//	declares spaces      a monorepo root; the ascent stops
//	cannot be read       likewise, because a broken root config must fail in
//	                     Load rather than be silently skipped
//	declares packages    a root candidate, remembered, and the ascent goes on:
//	                     a space folder's file declares packages too
//	neither              a package folder's file; remembered as the weakest
//	                     fallback, and the ascent goes on
//
// A remembered candidate is only displaced by a spaces-declaring ancestor
// that owns it: the ancestor's space paths decide, so a space folder's file
// yields to the root above it while a repository whose only config declares
// packages stays its own root. When no file on the way up declares either
// key, the nearest file found is returned anyway: the "at least one space or
// package" error it produces names the real mistake. When nothing is found,
// the error says so and names every candidate tried.
func ResolveConfigFile(root, name string, explicit bool) (ResolvedFile, error) {
	if explicit {
		return ResolvedFile{Path: ExplicitFile(root, name), Root: root}, nil
	}
	found, err := loader.ResolveTree(context.Background(), root, dispatResolver())
	if errors.Is(err, lib.ErrNoConfig) {
		// The library names the directory and the candidates; dispat names
		// itself and says what to do about it.
		return ResolvedFile{}, noConfigError{root: root}
	}
	if err != nil {
		return ResolvedFile{}, err
	}
	return ResolvedFile{Path: found.Path, Root: found.Root, tree: found.Tree}, nil
}

// dispatResolver is what the ascent is asked about a dispat repository: the
// four names, the folder's own .dispatexclude, `spaces` as the mark of a root
// and `packages` as the mark of a candidate, and a root's space paths as what
// claims a candidate's folder.
func dispatResolver() lib.Resolver {
	return lib.Resolver{
		Names: defaultFileNames,
		Candidates: func(dir string) ([]string, error) {
			names, err := configCandidates(dir)
			if err != nil {
				return nil, fmt.Errorf("config: %s: %s: %w", dir, DispatexcludeName, err)
			}
			return names, nil
		},
		Classify: lib.MarkerClassify([]string{"spaces"}, []string{"packages"}),
		Owns:     lib.FolderOwner("spaces", "path"),
	}
}

// noConfigError is the ascent finding nothing, in dispat's own words: the
// directory it started in, the four names it looked for, and the command that
// writes one.
type noConfigError struct{ root string }

func (e noConfigError) Error() string {
	return fmt.Sprintf(
		"config: no dispat config file found in %s or any parent directory (tried %s); run `dispat init` to create one",
		e.root, strings.Join(defaultFileNames, ", "))
}

func (e noConfigError) Unwrap() error { return lib.ErrNoConfig }

// schemaHint is what an unknown key is told besides its own name.
//
// A key the loader has no field for is usually a typo, and kit/pkg/config says so
// on its own. The other cause it cannot know about is a config written for a
// newer dispat than the one reading it: the key exists, in a schema this
// binary predates, and the file is right while the binary is behind. The hint
// belongs here rather than in the generic loader, which knows nothing about
// dispat's releases or how one updates.
const schemaHint = "; if the key is not a typo it may belong to a newer config schema than this dispat, " +
	"which `dispat self-update --check` reports on"

// withSchemaHint appends the newer-schema hint to an unknown-key failure and
// leaves every other error exactly as it was, wrapping so errors.Is and
// errors.As still reach what the loader reported.
func withSchemaHint(err error) error {
	if err == nil || !errors.Is(err, lib.ErrUnknownKey) {
		return err
	}
	if renamed := renamedMiningKey(err); renamed != "" {
		return fmt.Errorf(renamedMiningKeyErrorFormat, err, renamed)
	}
	return fmt.Errorf("%w%s", err, schemaHint)
}

func Load(path string, flags *pflag.FlagSet) (*File, error) {
	return load(ResolvedFile{Path: path}, flags, false)
}

// LoadControl is Load for the CLI's control file. cliImports permits an
// otherwise empty control config because repeatable --configs supplies all
// package declarations after this file has been decoded.
func LoadControl(path string, flags *pflag.FlagSet, cliImports bool) (*File, error) {
	return load(ResolvedFile{Path: path}, flags, cliImports)
}

// LoadResolvedControl is LoadControl for the file ResolveConfigFile found,
// decoding the tree the ascent parsed rather than reading the file and its
// references again.
func LoadResolvedControl(found ResolvedFile, flags *pflag.FlagSet, cliImports bool) (*File, error) {
	return load(found, flags, cliImports)
}

func load(found ResolvedFile, flags *pflag.FlagSet, cliImports bool) (*File, error) {
	path := found.Path
	t, err := found.readTree()
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := refuseRemovedExecutionKeys(t.Root); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := validateRawExecutionRunOn(t.Root); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}

	// The keys a package entry may never hold are refused by name, at every
	// map that holds entries, before decoding drops them into an unknown-key
	// error that could not say why. Asked of the tree rather than of the
	// settings map, because that is where the keys the file wrote still are.
	if err := refusePackageEntryKeys("packages", rawEntries(t.Root, "packages")); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	for _, sn := range sortedKeys(rawEntries(t.Root, "spaces")) {
		if err := refusePackageEntryKeys(fmt.Sprintf("spaces[%q]: packages", sn),
			rawEntries(t.Root, "spaces", sn, "packages")); err != nil {
			return nil, fmt.Errorf("config: %w", err)
		}
	}

	var cfg File
	// The decoder rejects unknown keys, catching config typos early, and takes
	// the shorthands the language admits: a scalar concurrency lifts into its
	// pair, a {consumer: provider(s)} object expands into dependency edges, and
	// a bare record line becomes a full entry.
	if err := decodeRootConfig(t.Settings(loader, flagOverrides(flags)), &cfg); err != nil {
		return nil, fmt.Errorf("config: invalid format in %s: %w", path, withSchemaHint(err))
	}
	cfg.HasLegacyLimits = hasLegacyLimits(t.Root)
	cfg.SourceFiles = t.Files
	if err := appendCommandLineWorkers(&cfg, flags); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := validate(&cfg, cliImports); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := selectSonicNetworks(&cfg, flags); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return &cfg, nil
}

// validateRecords checks the record-line lists of every layer that may carry
// them: the two top-level objects and every package override, in the root
// config and inside each space. In-folder files are checked where they are
// loaded, alongside everything else those files say.
func validateRecords(c *File) error {
	if err := validateRecordObjects("changelog", "github", c.Changelog, c.GitHub); err != nil {
		return err
	}
	for _, name := range sortedKeys(c.Packages) {
		po := c.Packages[name]
		label := fmt.Sprintf("packages[%q]", name)
		if err := validateRecordObjects(label+": changelog", label+": github", po.Changelog, po.GitHub); err != nil {
			return err
		}
	}
	for _, sn := range sortedSpaceNames(c) {
		for _, name := range sortedKeys(c.Spaces[sn].Packages) {
			po := c.Spaces[sn].Packages[name]
			label := fmt.Sprintf("spaces[%q]: packages[%q]", sn, name)
			if err := validateRecordObjects(label+": changelog", label+": github", po.Changelog, po.GitHub); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateRecordObjects checks one layer's changelog and github objects, each
// under the label naming where in the file it sits.
func validateRecordObjects(clLabel, ghLabel string, cl *ChangelogConfig, gh *GitHubConfig) error {
	if cl != nil {
		if err := validateEntryLines(clLabel, "fileTitle", cl.FileTitle); err != nil {
			return err
		}
		// The file title is written once and matched against on the next
		// release, so a title that varies by channel would be prepended again
		// every time the channel moved.
		for i, l := range cl.FileTitle {
			if len(l.Channels) > 0 {
				return fmt.Errorf("%s: fileTitle[%d]: channels is not allowed here: the title is written once "+
					"and matched on the next release, so it must not vary from one release to the next", clLabel, i)
			}
		}
		if err := validateChannels(clLabel, cl.Channels); err != nil {
			return err
		}
		if cl.EntrySpacing != nil {
			if n := *cl.EntrySpacing; n < public.MinEntrySpacing || n > public.MaxEntrySpacing {
				return fmt.Errorf("%s: entrySpacing must be between %d and %d, got %d",
					clLabel, public.MinEntrySpacing, public.MaxEntrySpacing, n)
			}
		}
		if err := validateEntryFormat(clLabel, cl.EntryFormatConfig); err != nil {
			return err
		}
	}
	if gh != nil {
		if err := validateChannels(ghLabel, gh.Channels); err != nil {
			return err
		}
		if err := validateEntryFormat(ghLabel, gh.EntryFormatConfig); err != nil {
			return err
		}
	}
	return nil
}

// validateChannels refuses a channel restriction naming nothing. Which names
// exist is a property of the repository's tags rather than of the config, so a
// name dispat has never seen is accepted and simply never matches.
func validateChannels(label string, channels []string) error {
	for _, ch := range channels {
		if strings.TrimSpace(ch) == "" {
			return fmt.Errorf("%s: channels must not contain an empty name", label)
		}
	}
	return nil
}

func validateEntryFormat(label string, f EntryFormatConfig) error {
	if err := validateEntryLines(label, "header", f.Header); err != nil {
		return err
	}
	if err := validateEntryLines(label, "footer", f.Footer); err != nil {
		return err
	}
	if err := validateAuthors(label, f.Authors); err != nil {
		return err
	}
	if err := validateCommitRefs(label, f.CommitRefs); err != nil {
		return err
	}
	if err := validateNoChangesText(label, f.NoChangesText); err != nil {
		return err
	}
	_, err := resolveSections(label, f.Sections)
	return err
}

// commitRefsPlacements are the values the placement key accepts, and the
// error message's own source, exactly as the authors enums are.
var commitRefsPlacements = []string{"off", "suffix"}

// validateCommitRefs refuses a commitRefs object naming a placement the
// renderer cannot do. The link and the format are free text — a template is
// whatever the operator's forge wants — so only the closed set is checked.
func validateCommitRefs(label string, c *CommitRefsConfig) error {
	if c == nil {
		return nil
	}
	if c.Placement != "" && !slices.Contains(commitRefsPlacements, c.Placement) {
		return fmt.Errorf("%s: commitRefs.placement: unknown value %q (want one of %s)",
			label, c.Placement, strings.Join(commitRefsPlacements, ", "))
	}
	return nil
}

// validateNoChangesText refuses a sentence carrying the horizontal rule
// `dispat self-update` cuts release notes at. An entry whose content sat below
// the cut would print as nothing at all after an update, which is a failure
// nobody would think to look for in a changelog setting.
//
// The rule is refused wherever it appears, not only at the head: the cut takes
// everything from the first rule down, so a sentence that opens on a line of
// prose and closes under a rule loses its closing half exactly as a sentence
// written entirely below one loses all of it. A multi-line noChangesText is
// ordinary — a line and the link under it — so this is not a theoretical
// shape.
func validateNoChangesText(label, text string) error {
	if strings.HasPrefix(strings.TrimSpace(text), "---") {
		return fmt.Errorf(
			"%s: noChangesText must not begin with \"---\": that is where `dispat self-update` cuts a release's notes, "+
				"so the sentence would never be shown", label)
	}
	for _, line := range strings.Split(text, "\n") {
		rule := strings.TrimSpace(line)
		if !isRule(rule) {
			continue
		}
		return fmt.Errorf(
			"%s: noChangesText must not contain the horizontal rule %q: that is where `dispat self-update` cuts a "+
				"release's notes, so nothing from that line down would ever be shown", label, rule)
	}
	return nil
}

// isRule reports a thematic break: three or more of `-`, `*` or `_`, spaces
// aside, and nothing else on the line.
//
// It is self-update's own reading of a rule, spelled again here rather than
// shared, so that the configuration refuses exactly the lines the notes parser
// would cut at. A rule one of them sees and the other does not is a release
// note published with its own content below the fold.
func isRule(line string) bool {
	line = strings.ReplaceAll(line, " ", "")
	if len(line) < 3 {
		return false
	}
	switch line[0] {
	case '-', '*', '_':
	default:
		return false
	}
	return strings.Count(line, string(line[0])) == len(line)
}

// resolveSections validates one destination's `sections` list and resolves it
// onto the render order: the elements as written, then every built-in the list
// omitted, appended in the default relative order.
//
// Nothing is ever dropped by omission. A list is how sections are ordered and
// how custom ones are added; taking a built-in out of the record would take
// released work with it, so a `sections` naming only "features" still renders
// the fixes below it.
func resolveSections(label string, list []SectionConfig) ([]model.RecordSection, error) {
	if len(list) == 0 {
		return nil, nil
	}
	out := make([]model.RecordSection, 0, len(list)+len(model.DefaultSectionOrder()))
	seenBuiltin := make(map[string]bool, len(list))
	claimed := make(map[string]int, len(list))
	for i, s := range list {
		at := fmt.Sprintf("%s: sections[%d]", label, i)
		title := strings.TrimSpace(s.Title)
		if len(s.Types) == 0 {
			// No types: the element names a built-in. A custom section with
			// nothing to claim would select the bump-keyed grouping's leftovers,
			// which is what the built-ins already are.
			key := strings.ToLower(title)
			if !slices.Contains(model.DefaultSectionOrder(), key) {
				return nil, fmt.Errorf(
					"%s: %q is not a built-in section (want one of %s); a custom section needs a types list",
					at, s.Title, strings.Join(model.DefaultSectionOrder(), ", "))
			}
			if s.Bump != "" {
				return nil, fmt.Errorf("%s: bump belongs to a custom section: the built-in %q takes its bump "+
					"from the commit types themselves", at, key)
			}
			if seenBuiltin[key] {
				return nil, fmt.Errorf("%s: the built-in section %q is listed twice", at, key)
			}
			seenBuiltin[key] = true
			out = append(out, model.RecordSection{Builtin: key})
			continue
		}
		if title == "" {
			return nil, fmt.Errorf("%s: title is required: a section with no heading has nowhere to render", at)
		}
		section := model.RecordSection{Title: title, Bump: s.Bump}
		if section.Bump != "" {
			if _, ok := ccme.ParseBump(section.Bump); !ok {
				return nil, fmt.Errorf("%s: bump: unknown value %q (want none, patch, minor or major)", at, section.Bump)
			}
		}
		for j, raw := range s.Types {
			t := strings.ToLower(strings.TrimSpace(raw))
			if t == "" {
				return nil, fmt.Errorf("%s: types[%d]: a commit type must not be empty", at, j)
			}
			if prev, dup := claimed[t]; dup {
				return nil, fmt.Errorf("%s: types[%d]: the type %q is already claimed by sections[%d]; "+
					"a commit belongs to one section", at, j, t, prev)
			}
			claimed[t] = i
			section.Types = append(section.Types, t)
		}
		out = append(out, section)
	}
	// The built-ins the list left out come after the ones it named, in the
	// order they render by default.
	for _, key := range model.DefaultSectionOrder() {
		if !seenBuiltin[key] {
			out = append(out, model.RecordSection{Builtin: key})
		}
	}
	return out, nil
}

// The values the three authors enums accept. Each list is the error message's
// own source, so a rejected value can never be told a set of alternatives the
// validator does not actually admit.
var (
	authorsPlacements = []string{"off", "inline", "section", "both"}
	authorsFormats    = []string{"fullname", "username"}
	authorsCommits    = []string{"ccme", "all"}
)

// validateAuthors refuses an authors object naming something the renderer
// cannot do. The three keys are closed sets, unlike a channel name, so a value
// outside them is a mistake that would otherwise render nothing and say
// nothing about why.
func validateAuthors(label string, a *AuthorsConfig) error {
	if a == nil {
		return nil
	}
	if err := validateAuthorsEnum(label, "placement", a.Placement, authorsPlacements); err != nil {
		return err
	}
	if err := validateAuthorsEnum(label, "format", a.Format, authorsFormats); err != nil {
		return err
	}
	if err := validateAuthorsEnum(label, "commits", a.Commits, authorsCommits); err != nil {
		return err
	}
	for _, key := range []struct {
		name     string
		patterns []string
	}{{"include", a.Include}, {"exclude", a.Exclude}} {
		for i, p := range key.patterns {
			if strings.TrimSpace(p) == "" {
				return fmt.Errorf("%s: authors.%s[%d]: pattern must not be empty", label, key.name, i)
			}
		}
	}
	return nil
}

// ValidateAuthorsEnum checks one of the three authors enums against its
// allowed values, naming the key the way the configuration spells it. It is
// exported so the `changelog` and `github` commands reject a bad flag in the
// same words the config file would be rejected in.
func ValidateAuthorsEnum(key, value string) error {
	switch key {
	case "placement":
		return validateAuthorsEnum("authors", key, value, authorsPlacements)
	case "format":
		return validateAuthorsEnum("authors", key, value, authorsFormats)
	case "commits":
		return validateAuthorsEnum("authors", key, value, authorsCommits)
	}
	return nil
}

func validateAuthorsEnum(label, key, value string, allowed []string) error {
	if value == "" {
		return nil
	}
	if slices.Contains(allowed, value) {
		return nil
	}
	return fmt.Errorf("%s: authors.%s: unknown value %q (want one of %s)",
		label, key, value, strings.Join(allowed, ", "))
}

// validateEntryLines refuses a line carrying only filters. Such an entry
// selects packages and then writes nothing to them, which is always a mistake
// rather than a way of writing nothing.
func validateEntryLines(label, key string, lines []EntryLine) error {
	for i, l := range lines {
		if len(l.Line) == 0 {
			return fmt.Errorf("%s: %s[%d]: line is required: an entry with nothing to write writes nothing",
				label, key, i)
		}
		if err := validateChannels(fmt.Sprintf("%s: %s[%d]", label, key, i), l.Channels); err != nil {
			return err
		}
	}
	return nil
}

// stringList reads the config's recurring "one name or an array of names"
// shape: a record line's text.
func stringList(v any) ([]string, bool) {
	switch x := v.(type) {
	case string:
		return []string{x}, true
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// resolveParser maps the config's `parser` object onto a ccme.Config. Unset
// fields stay at their zero values, which ccme documents as "the
// specification default" — an absent parser object is exactly the parser
// dispat always built. The result is validated by actually constructing a
// parser, so a bad value fails the load rather than the first release.
func resolveParser(p *public.ParserConfig) (ccme.Config, error) {
	cfg := ccme.Config{
		Separator:            p.Separator,
		StrictTypes:          p.StrictTypes,
		Lenient:              p.Lenient,
		MaxDescriptionLength: p.MaxDescriptionLength,
		AllowedChannels:      p.AllowedChannels,
		MessageLevelTrailers: p.MessageLevelTrailers,
		IssueTrailers:        p.IssueTrailers,
		Limits: ccme.Limits{
			UnitsPerMessage:   p.Limits.UnitsPerMessage,
			ScopeTermsPerUnit: p.Limits.ScopeTermsPerUnit,
			MessageBytes:      p.Limits.MessageBytes,
		},
	}
	if len(p.Types) > 0 {
		cfg.Types = make(map[string]ccme.Bump, len(p.Types))
		for name, raw := range p.Types {
			bump, ok := ccme.ParseBump(raw)
			if !ok {
				return cfg, fmt.Errorf("parser: types[%q]: unknown bump %q (want none, patch, minor or major)", name, raw)
			}
			// The parser matches a commit's type byte for byte, and a commit
			// writes its type in lower case, so the table it is handed is keyed
			// that way whatever the config file capitalised. The config's own
			// map keeps the spelling its author chose; this is the one place the
			// two meet, and folding here is what keeps `types: {Feat: minor}`
			// a rule about `feat:` commits.
			cfg.Types[strings.ToLower(name)] = bump
		}
	}
	if p.Propagation.Bump != "" {
		prop, ok := ccme.ParsePropagate(p.Propagation.Bump)
		if !ok {
			return cfg, fmt.Errorf("parser: propagation.bump: unknown value %q", p.Propagation.Bump)
		}
		cfg.Propagation.Bump = prop
	}
	var err error
	if cfg.Propagation.Depth, err = parseDepth(p.Propagation.Depth); err != nil {
		return cfg, fmt.Errorf("parser: propagation.depth: %w", err)
	}
	if cfg.Propagation.ChannelDepth, err = parseDepth(p.Propagation.ChannelDepth); err != nil {
		return cfg, fmt.Errorf("parser: propagation.channelDepth: %w", err)
	}
	if p.Propagation.Kinds != nil {
		cfg.Propagation.Kinds = make([]ccme.DependencyKind, 0, len(p.Propagation.Kinds))
		for _, raw := range p.Propagation.Kinds {
			kind, ok := ccme.ParseDependencyKind(raw)
			if !ok {
				return cfg, fmt.Errorf("parser: propagation.kinds: unknown kind %q", raw)
			}
			cfg.Propagation.Kinds = append(cfg.Propagation.Kinds, kind)
		}
	}
	cfg.Propagation.Channel = p.Propagation.Channel

	if _, err := ccme.NewParser(cfg); err != nil {
		return cfg, fmt.Errorf("parser: %w", err)
	}
	return cfg, nil
}

// parseDepth reads a config depth: "" keeps the default (0), "all" or "*" is
// the transitive closure, anything else a non-negative edge count. Weak
// decoding turns a numeric config value into its decimal string, so both
// `depth: 1` and `depth: "all"` load.
func parseDepth(raw string) (ccme.Depth, error) {
	switch raw {
	case "":
		return 0, nil
	case "all", "*":
		return ccme.DepthAll, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("want a non-negative number or %q, got %q", "all", raw)
	}
	return ccme.Depth(n), nil
}

// normalizeVersioning resolves a space's versioning value case-insensitively
// onto the canonical constants; ok is false for an unknown value. An absent
// value is the independent default.
func normalizeVersioning(raw string) (string, bool) {
	if raw == "" {
		return VersioningIndependent, true
	}
	low := strings.ToLower(raw)
	for _, name := range versioningNames {
		if low == strings.ToLower(name) {
			return name, true
		}
	}
	return "", false
}

// normalizeSharing resolves one sharing axis case-insensitively, the way
// normalizeVersioning resolves a mode. An absent value stays absent rather
// than becoming the default it means: writing the default into the
// declaration would turn "said nothing" into "said fixed", and a config
// dispat rewrote would grow an object around a group written as a mode.
func normalizeSharing(label, axis, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	low := strings.ToLower(raw)
	for _, name := range sharingNames {
		if low == strings.ToLower(name) {
			return name, nil
		}
	}
	return "", fmt.Errorf("%s: versioning.%s %q is invalid (want %s)",
		label, axis, raw, quotedNames(sharingNames))
}

// fillOptional replaces nil optional sub-objects with their zero values. The
// pointers exist for marshalling — an unset object is an absent key rather
// than "{}" — not for behaviour: nil and the zero struct mean the same thing,
// so filling them lets validation and everything after it dereference freely.
func fillOptional(c *File) {
	if c.Changelog == nil {
		c.Changelog = &ChangelogConfig{}
	}
	if c.GitHub == nil {
		c.GitHub = &GitHubConfig{}
	}
	if c.Commit == nil {
		c.Commit = &CommitConfig{}
	}
	if c.Run == nil {
		c.Run = &RunConfig{}
	}
	if c.Parser == nil {
		c.Parser = &ParserConfig{}
	}
	if c.Parser.Propagation == nil {
		c.Parser.Propagation = &ParserPropagationConfig{}
	}
	if c.Parser.Limits == nil {
		c.Parser.Limits = &ParserLimitsConfig{}
	}
	for name, s := range c.Spaces {
		if s.Flow == nil {
			s.Flow = &SpaceFlowConfig{}
			c.Spaces[name] = s
		}
	}
}

// validate checks the loaded configuration and resolves its defaulted values
// in place. Each concern lives in its own helper; the order only matters in
// that everything is validated before Discover consumes any of it.
func validate(c *File, allowEmpty bool) error {
	fillOptional(c)
	if len(c.Spaces) == 0 && len(c.Packages) == 0 && len(c.Configs) == 0 && !allowEmpty {
		return errors.New("at least one space or package is required")
	}
	if err := validatePackageEntries(c); err != nil {
		return err
	}
	if err := refuseSynonymKeys("", c.AutoVersion, c.AutoPropagate, c.Flow); err != nil {
		return err
	}
	if err := validateRecords(c); err != nil {
		return err
	}
	if err := validateVersionGroups(c); err != nil {
		return err
	}
	if err := validateConcurrency(c); err != nil {
		return err
	}
	if err := validateLogging(c); err != nil {
		return err
	}
	if err := validateWebhooks(c); err != nil {
		return err
	}
	if err := validateExecution(c); err != nil {
		return err
	}
	if err := validateRunOutputs(c); err != nil {
		return err
	}
	if err := validateLinkedConfiguration(c); err != nil {
		return err
	}
	if err := validateRootKeys(c); err != nil {
		return err
	}
	if err := validateEnvs(c); err != nil {
		return err
	}
	if err := validateSpaces(c); err != nil {
		return err
	}
	if err := validateRootScripts(c); err != nil {
		return err
	}
	if err := validateCommitInclude(c); err != nil {
		return err
	}
	if err := resolveInitials(c); err != nil {
		return err
	}
	return resolveParserConfig(c)
}

// validateRootKeys validates the root's own keys and fills their defaults:
// commitErrors, nonPackageScopes, tagFormat, versioning, aliasTags, the build
// keys and run.allowBranch.
func validateRootKeys(c *File) error {
	if c.CommitErrors == "" {
		c.CommitErrors = CommitErrorsWarn
	}
	if c.CommitErrors != CommitErrorsWarn && c.CommitErrors != CommitErrorsError {
		return fmt.Errorf("unknown commitErrors %q (want %q or %q)",
			c.CommitErrors, CommitErrorsWarn, CommitErrorsError)
	}
	if c.NonPackageScopes == nil {
		c.NonPackageScopes = DefaultNonPackageScopes()
	}
	if c.TagFormat == "" {
		c.TagFormat = string(gitx.DefaultTagFormat)
	}
	// The root's own versioning is normalised here rather than only where it
	// lands, so a typo is reported against the key that holds it even in a
	// config whose every space overrides it.
	if c.Versioning != "" {
		mode, ok := normalizeVersioning(c.Versioning)
		if !ok {
			return fmt.Errorf("versioning %q is invalid (want %s)", c.Versioning, quotedNames(versioningNames))
		}
		c.Versioning = mode
	}
	if err := validateAliasTags("aliasTags", c.AliasTags); err != nil {
		return err
	}
	if err := validateBuildKeys("", buildArtifactNames{c.BuildArtifacts, c.BuildOutputs}, c.BuildPlatforms); err != nil {
		return err
	}
	if err := gitx.TagFormat(c.TagFormat).Validate(); err != nil {
		return err
	}
	for _, pattern := range c.Run.AllowBranch {
		if pattern == "" {
			return errors.New("run.allowBranch contains an empty pattern")
		}
	}
	return nil
}

// validateEnvs validates the root's env and every space's.
func validateEnvs(c *File) error {
	if err := validateEnv("env", c.Env); err != nil {
		return err
	}
	for _, name := range sortedSpaceNames(c) {
		if err := validateEnv(fmt.Sprintf("space %q: env", name), c.Spaces[name].Env); err != nil {
			return err
		}
	}
	return nil
}

// validateSpaces validates and normalizes every space, then checks the
// versionGroup references between them.
func validateSpaces(c *File) error {
	for _, name := range sortedSpaceNames(c) {
		stated := c.Spaces[name].Versioning
		validated, err := validateSpace(name, c.Spaces[name])
		if err != nil {
			return err
		}
		if err := validateSpacePackages(fmt.Sprintf("spaces[%q]: packages", name), validated.Packages); err != nil {
			return err
		}
		// Validation normalizes, and normalizing an absent versioning yields
		// the default. Keeping that here would turn "said nothing" into "said
		// independent" before the root defaults are folded in, and the root
		// could never state a mode again. The default belongs at the bottom
		// of the ladder, which is where discovery applies it.
		if stated == "" {
			validated.Versioning = ""
		}
		c.Spaces[name] = validated
	}
	// versionGroup references can only be checked once every space's
	// versioning is normalized: a reference may name another space's
	// implicit group.
	for name, s := range c.Spaces {
		if s.VersionGroup == "" {
			continue
		}
		if _, _, err := resolveVersionGroup(c, s.VersionGroup); err != nil {
			return fmt.Errorf("space %q: %w", name, err)
		}
	}
	return nil
}

// validateRootScripts validates the root's scripts, the hooks that name them,
// the root dependencies and the shell.
func validateRootScripts(c *File) error {
	if err := checkScriptValues("config", c.Scripts); err != nil {
		return err
	}
	if err := rootScope(c).ValidateGroups(); err != nil {
		return err
	}
	if err := rootScope(c).check(runHookRefs(c), ""); err != nil {
		return err
	}
	if err := validateObjectDeps("dependencies", c.Dependencies); err != nil {
		return err
	}
	if len(c.Shell) > 0 && c.Shell[0] == "" {
		return errors.New("shell: first element (the interpreter) must not be empty")
	}
	return nil
}

// validateCommitInclude checks the commit.include paths, which are staged
// relative to the monorepo root: anything absolute or escaping the root
// would stage files outside the repository.
func validateCommitInclude(c *File) error {
	for i, p := range c.Commit.Include {
		if p == "" || filepath.IsAbs(p) {
			return fmt.Errorf("commit.include[%d]: %q must be a repository-relative path", i, p)
		}
		if clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(p))); clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("commit.include[%d]: %q escapes the repository root", i, p)
		}
	}
	return nil
}

// resolveParserConfig resolves the parser configuration, folding in the
// bumps custom sections declare.
func resolveParserConfig(c *File) error {
	parserCfg, err := resolveParser(c.Parser)
	if err != nil {
		return err
	}
	if err := foldSectionBumps(c, &parserCfg); err != nil {
		return err
	}
	c.ResolvedParser = parserCfg
	return nil
}

// foldSectionBumps merges the bumps custom sections declare into the parser's
// type table, so declaring the section that renders a type is enough to make
// commits of that type release at all.
//
// The parser is one table for the whole repository while sections are per
// package and per destination, so the fold runs across every layer of the root
// file and refuses a type two of them give different bumps. Agreeing
// declarations are fine: a space and its package restating the same section is
// how the two destinations of one package are kept in step.
//
// Only explicit declarations conflict. A section may give a type the
// specification already knows a different bump for — `docs` rendered under a
// "Documentation" section that releases a patch is a deliberate override, not
// a mistake — so the table starts as ccme's own defaults and only what
// `parser.types` and other sections stated is held to agreement.
func foldSectionBumps(c *File, cfg *ccme.Config) error {
	declared := make(map[string]string, len(c.Parser.Types))
	for name := range c.Parser.Types {
		declared[strings.ToLower(name)] = "parser.types"
	}
	fold := func(label string, formats ...EntryFormatConfig) error {
		for _, f := range formats {
			for _, s := range f.Sections {
				bump, ok := ccme.ParseBump(s.Bump)
				if s.Bump == "" || !ok {
					continue // absent, or already refused by resolveSections
				}
				for _, raw := range s.Types {
					t := strings.ToLower(strings.TrimSpace(raw))
					if t == "" {
						continue
					}
					if where, explicit := declared[t]; explicit && cfg.Types[t] != bump {
						return fmt.Errorf(
							"%s: sections: the commit type %q is declared as %q here and as %q by %s; "+
								"a commit type has one bump for the whole repository",
							label, t, bump, cfg.Types[t], where)
					}
					if cfg.Types == nil {
						// A non-nil table replaces ccme's wholesale, so the
						// declarations are folded onto a copy of the defaults
						// rather than onto nothing: a repository that declares
						// one section must not lose `feat` and `fix` with it.
						cfg.Types = ccme.DefaultTypes()
					}
					cfg.Types[t] = bump
					declared[t] = label
				}
			}
		}
		return nil
	}
	if err := fold("changelog/github", formatsOf(c.Changelog, c.GitHub)...); err != nil {
		return err
	}
	for _, name := range sortedKeys(c.Packages) {
		po := c.Packages[name]
		if err := fold(fmt.Sprintf("packages[%q]", name), formatsOf(po.Changelog, po.GitHub)...); err != nil {
			return err
		}
	}
	for _, sn := range sortedSpaceNames(c) {
		s := c.Spaces[sn]
		if err := fold(fmt.Sprintf("spaces[%q]", sn), formatsOf(s.Changelog, s.GitHub)...); err != nil {
			return err
		}
		for _, name := range sortedKeys(s.Packages) {
			po := s.Packages[name]
			label := fmt.Sprintf("spaces[%q]: packages[%q]", sn, name)
			if err := fold(label, formatsOf(po.Changelog, po.GitHub)...); err != nil {
				return err
			}
		}
	}
	return nil
}

// formatsOf is the entry-format half of one layer's two record objects, absent
// objects dropped. It exists so the fold above reads as one line per layer.
func formatsOf(cl *ChangelogConfig, gh *GitHubConfig) []EntryFormatConfig {
	var out []EntryFormatConfig
	if cl != nil {
		out = append(out, cl.EntryFormatConfig)
	}
	if gh != nil {
		out = append(out, gh.EntryFormatConfig)
	}
	return out
}

// refuseFolderSectionBumps rejects a `sections` bump written in a folder's own
// config file.
//
// The bump merges into the commit parser, which is built once for the whole
// run from the root file alone: an in-folder file is read later, during
// discovery, and a type it declared there would render under its section
// without ever becoming releasable. Refusing it says where the declaration
// belongs rather than leaving the operator with a section nothing ever reaches.
func refuseFolderSectionBumps(path string, formats ...EntryFormatConfig) error {
	for _, f := range formats {
		for i, s := range f.Sections {
			if s.Bump == "" {
				continue
			}
			return fmt.Errorf(
				"%s: sections[%d]: bump cannot be set in a folder's own config file: the commit parser is built once "+
					"for the whole repository, so declare the bump under `parser.types` or in the root config's sections",
				path, i)
		}
	}
	return nil
}

// validateConcurrency resolves the scalar-or-pair concurrency value onto the
// two stage budgets, defaulting 0 (and absence) to the number of CPUs.
func validateConcurrency(c *File) error {
	var build, publish int
	switch len(c.Concurrency) {
	case 0: // not configured: default both
	case 1:
		build, publish = c.Concurrency[0], c.Concurrency[0]
	case 2:
		build, publish = c.Concurrency[0], c.Concurrency[1]
	default:
		return fmt.Errorf("concurrency accepts at most two values [build, publish], got %v", c.Concurrency)
	}
	if build < 0 || publish < 0 {
		return fmt.Errorf("concurrency values must be >= 0, got %v", c.Concurrency)
	}
	if build == 0 {
		build = runtime.NumCPU()
	}
	if publish == 0 {
		publish = runtime.NumCPU()
	}
	c.BuildConcurrency, c.PublishConcurrency = build, publish
	return nil
}

// validateLogging defaults and checks logLevel and logFormat.
func validateLogging(c *File) error {
	if c.LogLevel == "" {
		c.LogLevel = "info"
	}
	if !validLevels[c.LogLevel] {
		return fmt.Errorf("unknown logLevel %q (want trace, debug, info, warn or error)", c.LogLevel)
	}
	if c.LogFormat == "" {
		c.LogFormat = "pretty"
	}
	if c.LogFormat != "pretty" && c.LogFormat != "json" {
		return fmt.Errorf("unknown logFormat %q (want pretty or json)", c.LogFormat)
	}
	return nil
}

// validateWebhooks checks the top-level webhooks list; the space and package
// lists go through validateWebhookList with their own position labels, from
// validateSpace and validatePackageLayer.
func validateWebhooks(c *File) error {
	return validateWebhookList("webhooks", c.Webhooks)
}

// validateWebhookList checks one level's webhook list on its own and
// normalizes each entry's method in place. Webhooks only observe a release,
// but their declarations are refused as strictly as anything else: an
// endpoint that never fires because of a misspelled event name is a promise
// silently broken. where names the list's position in the file.
func validateWebhookList(where string, hooks []WebhookConfig) error {
	names := map[string]int{}
	for i, w := range hooks {
		label := fmt.Sprintf("%s[%d]", where, i)
		if w.URL == "" {
			return fmt.Errorf("%s: url is required", label)
		}
		u, err := url.Parse(w.URL)
		if err != nil {
			return fmt.Errorf("%s: url %q is invalid: %w", label, w.URL, err)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return fmt.Errorf("%s: url %q must use http or https", label, w.URL)
		}
		if u.Host == "" {
			return fmt.Errorf("%s: url %q has no host", label, w.URL)
		}
		method := strings.ToUpper(w.Method)
		if method == "" {
			method = "POST"
		}
		if method != "POST" && method != "PUT" && method != "PATCH" {
			return fmt.Errorf("%s: method %q is invalid (want POST, PUT or PATCH)", label, w.Method)
		}
		hooks[i].Method = method
		for j, ev := range w.Events {
			if !public.IsKnownWebhookPattern(ev) {
				return fmt.Errorf("%s: events[%d]: unknown event %q (want %s, a wildcard like \"*\" or \"package.*\", or a script-raised name like \"script.deployed\")",
					label, j, ev, quotedNames(public.WebhookEvents()))
			}
		}
		// The env gate parses under the same grammar `dispat if` uses, and is
		// checked here for the same reason every condition is checked at its
		// source: one that silently never matched would look exactly like a
		// webhook that never fired.
		if w.Env != "" {
			if _, err := cond.ParseCondition(w.Env); err != nil {
				return fmt.Errorf("%s: env: %w", label, err)
			}
		}
		for j, h := range w.Headers {
			if h.Name == "" {
				return fmt.Errorf("%s: headers[%d]: name is required", label, j)
			}
			if strings.ContainsAny(h.Name, " :") {
				return fmt.Errorf("%s: headers[%d]: name %q must not contain spaces or colons", label, j, h.Name)
			}
		}
		if w.Timeout < 0 {
			return fmt.Errorf("%s: timeout must be >= 0, got %d", label, w.Timeout)
		}
		// The format's tokens are checked against the payload vocabulary at
		// load: a template naming a field the payload never carries would
		// otherwise render an empty hole on every delivery, forever.
		var badField string
		public.ExpandWebhookFormat(w.Format, func(field string) string {
			if badField == "" && !public.IsKnownWebhookFormatField(field) {
				badField = field
			}
			return ""
		})
		if badField != "" {
			return fmt.Errorf("%s: format: unknown field {%s} (want %s)",
				label, badField, quotedNames(public.WebhookFormatFields()))
		}
		if w.Name != "" {
			if prev, dup := names[w.Name]; dup {
				return fmt.Errorf("%s: name %q is already used by webhooks[%d]", label, w.Name, prev)
			}
			names[w.Name] = i
		}
	}
	return nil
}

// validateLinkedConfiguration checks the identity-owned configuration of a linked fleet.
// A repository identity selects linked composition. A roster without an
// identity is refused so it cannot be silently interpreted as central policy.
func validateLinkedConfiguration(c *File) error {
	if !c.IsLinked() {
		if len(c.Repositories) > 0 {
			return WithDiagnostic(DiagnosticIdentity, fmt.Errorf(
				"repositories requires `repository`: this repository's own identity, which its peers link it under"))
		}
		return nil
	}
	if strings.TrimSpace(c.Repository) == "" {
		return WithDiagnostic(DiagnosticIdentity, fmt.Errorf(
			"linked configuration requires `repository`: this repository's own identity, which its peers link it under"))
	}
	// A linked fleet is a polyrepository fleet: its packages belong to
	// the repository holding them and release under that repository's own
	// records. Stating the identity states that, so the flag follows it and
	// nobody has to write both. An explicit `--polyrepo=false` still clears it,
	// which is how one peer is released on its own.
	c.Polyrepo = true
	if err := validateRepositoryIdentity("repository", c.Repository); err != nil {
		return err
	}
	// The central keys have no owner in a linked fleet. Refusing
	// them is a safety boundary rather than tidiness: a fleet with no control
	// repository cannot honour policy written for one, and silently dropping
	// it would release under a policy nobody stated.
	if len(c.Configs) > 0 {
		return WithDiagnostic(DiagnosticComposition, fmt.Errorf(
			"linked configuration composes through fleet links and cannot import `configs`; every peer carries its own configuration"))
	}
	for _, name := range sortedKeys(c.RepositoryOverrides) {
		if c.RepositoryOverrides[name].Commit != nil {
			return WithDiagnostic(DiagnosticComposition, fmt.Errorf(
				"repositoryOverrides[%q]: commit policy belongs to repository %q's own linked configuration",
				name, name))
		}
	}
	for i := range c.RepositoryBaselines {
		if strings.EqualFold(c.RepositoryBaselines[i].Repository, ControlRepository) {
			return WithDiagnostic(DiagnosticComposition, fmt.Errorf(
				"repositoryBaselines[%d]: repository %q is the central control identity, which a linked fleet has no participant for",
				i, c.RepositoryBaselines[i].Repository))
		}
	}
	return validateRepositoryRoster(c)
}

// validateRepositoryRoster checks the peers a linked repository names:
// one entry per peer, none of them this repository, and a link path that stays
// inside the repository declaring it.
func validateRepositoryRoster(c *File) error {
	seen := make(map[string]int, len(c.Repositories))
	for i := range c.Repositories {
		entry := &c.Repositories[i]
		where := fmt.Sprintf("repositories[%d]", i)
		if err := validateRepositoryIdentity(where+": name", entry.Name); err != nil {
			return err
		}
		if strings.EqualFold(entry.Name, c.Repository) {
			return WithDiagnostic(DiagnosticIdentity, fmt.Errorf(
				"%s: name %q is this repository; the roster names the other peers of the fleet", where, entry.Name))
		}
		fold := globx.Fold(entry.Name)
		if previous, duplicate := seen[fold]; duplicate {
			return WithDiagnostic(DiagnosticIdentity, fmt.Errorf(
				"%s: name %q repeats repositories[%d] (identities are compared without case)", where, entry.Name, previous))
		}
		seen[fold] = i
		if err := validateLinkPath(where, entry.Path); err != nil {
			return err
		}
	}
	return nil
}

// validateRepositoryIdentity checks one fleet identity. The character set is
// what a `.gitmodules` name, a filesystem path and a log field can all carry
// unambiguously, and the central control identity stays reserved because
// the workspace environment hands it to nested commands as a fixed word.
func validateRepositoryIdentity(where, name string) error {
	if !repositoryIdentity.MatchString(name) {
		return WithDiagnostic(DiagnosticIdentity, fmt.Errorf(
			"%s: %q is not a repository identity (letters, digits, dot, underscore and hyphen)", where, name))
	}
	if strings.EqualFold(name, ControlRepository) {
		return WithDiagnostic(DiagnosticIdentity, fmt.Errorf(
			"%s: %q is reserved for the central control repository", where, name))
	}
	return nil
}

// repositoryIdentity is the whole vocabulary of a fleet identity.
var repositoryIdentity = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// validateLinkPath checks where a roster entry puts its link: a
// repository-relative path that cannot reach outside the repository that
// declares it. An empty path takes the default, DefaultLinkPath.
func validateLinkPath(where, path string) error {
	if path == "" {
		return nil
	}
	if filepath.IsAbs(path) || strings.HasPrefix(path, "/") {
		return WithDiagnostic(DiagnosticIdentity, fmt.Errorf(
			"%s: path %q must be relative to the repository root", where, path))
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return WithDiagnostic(DiagnosticIdentity, fmt.Errorf(
			"%s: path %q escapes the repository root", where, path))
	}
	return nil
}

// validateSpace checks one space — path, tag format, versioning mode,
// scripts — and returns it with its versioning value normalized. What the
// space's flow references is not checked here: a reference resolves in a
// package's scope, which discovery knows and this does not, so
// checkSpaceRefs owns that check.
func validateSpace(name string, s SpaceConfig) (SpaceConfig, error) {
	return validateSpaceAs(fmt.Sprintf("space %q", name), s)
}

// validateSpaceAs is validateSpace under an explicit error label, so the
// same checks validate a package's merged override config ("space "libs":
// package "core"") — an override is space-shaped and held to space rules.
func validateSpaceAs(label string, s SpaceConfig) (SpaceConfig, error) {
	if s.Flow != nil {
		if err := s.Flow.ValidateStageGroups(); err != nil {
			return s, fmt.Errorf("%s: %w", label, err)
		}
	}
	if err := validateSpacePath(label, s.Path); err != nil {
		return s, err
	}
	if err := validateAliasTags(label+": aliasTags", s.AliasTags); err != nil {
		return s, err
	}
	if err := validateWebhookList(label+": webhooks", s.Webhooks); err != nil {
		return s, err
	}
	if err := validateBuildKeys(label, buildArtifactNames{s.BuildArtifacts, s.BuildOutputs}, s.BuildPlatforms); err != nil {
		return s, err
	}
	if err := validateSrc(label, s.Src); err != nil {
		return s, err
	}
	if err := validateWeights(label, s.Concurrency); err != nil {
		return s, err
	}
	if err := validateRecordObjects(label+": changelog", label+": github", s.Changelog, s.GitHub); err != nil {
		return s, err
	}
	if s.TagFormat != "" {
		if err := gitx.TagFormat(s.TagFormat).Validate(); err != nil {
			return s, fmt.Errorf("%s: %w", label, err)
		}
	}
	// Checked before normalization, which erases the difference between an
	// absent versioning and an explicit "independent" — only the former may
	// accompany a group reference.
	if s.VersionGroup != "" && s.Versioning != "" {
		return s, fmt.Errorf("%s: versioning and versionGroup are mutually exclusive (the group's versioning is authoritative)", label)
	}
	if err := refuseSynonymKeys(label+": ", s.AutoVersion, s.AutoPropagate, s.Flow); err != nil {
		return s, err
	}
	// Beside a group reference the absent versioning stays absent. Normalizing
	// it would write the default next to the reference, and this same function
	// validates the next level down — a package's merged override — where the
	// pair it had just created would be refused as a contradiction nobody
	// wrote. Nothing downstream needs a value here either: the group's own
	// mode is what resolveSpaceVersioning answers with, and a layer stating a
	// versioning of its own supersedes the reference before it is read.
	if s.VersionGroup == "" {
		versioning, ok := normalizeVersioning(s.Versioning)
		if !ok {
			return s, fmt.Errorf("%s: unknown versioning %q (want %s)",
				label, s.Versioning, quotedNames(versioningNames))
		}
		s.Versioning = versioning
	}
	if err := checkScriptValues(label, s.Scripts); err != nil {
		return s, err
	}
	if av, key := resolveAutoVersionSetting(s); av != nil {
		if err := validateAutoVersion(label, key, av); err != nil {
			return s, err
		}
	}
	if err := validateAutoSign(label, s.AutoSign); err != nil {
		return s, err
	}
	return s, nil
}

// validateSpacePath checks a space's folder list: at least one folder, each
// one repository-relative, no folder twice, and no folder inside another —
// nested folders would make a package belong to the space through two paths
// at once. The repository root itself (".") stays legal, as it always was for
// a single-folder space, and the overlap rule then simply forbids listing
// anything next to it.
func validateSpacePath(label string, paths public.PathList) error {
	if len(paths) == 0 {
		return fmt.Errorf("%s: path is required", label)
	}
	cleaned := make([]string, len(paths))
	for i, p := range paths {
		if p == "" {
			return fmt.Errorf("%s: path[%d] must not be empty", label, i)
		}
		if filepath.IsAbs(p) {
			return fmt.Errorf("%s: path %q must be a repository-relative path", label, p)
		}
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(p)))
		if clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("%s: path %q escapes the repository root", label, p)
		}
		cleaned[i] = clean
	}
	for i, a := range cleaned {
		for _, b := range cleaned[:i] {
			if a == b {
				return fmt.Errorf("%s: path %q is declared more than once", label, paths[i])
			}
			inner, outer := a, b
			if len(inner) < len(outer) {
				inner, outer = outer, inner
			}
			if outer == "." || strings.HasPrefix(inner, outer+"/") {
				return fmt.Errorf(
					"%s: paths %q and %q overlap (one contains the other), so a folder would belong to the space twice",
					label, b, a)
			}
		}
	}
	return nil
}

// validateAutoVersion checks an autoVersion object's own values under the
// owner's error label and the key the object was written under (autoVersion
// or autoPropagate). The `only` names need the discovered packages and are
// checked in Discover instead; syncLock's references need a package's scope
// and are checked in checkSpaceRefs.
func validateAutoVersion(label, key string, av *public.AutoVersionConfig) error {
	prefix := label + ": " + key + ": "
	switch av.Manifests {
	case "", "root", "all", "none":
	default:
		return fmt.Errorf(`%smanifests: unknown value %q (want "root", "all" or "none")`, prefix, av.Manifests)
	}
	for i, r := range av.Replace {
		at := fmt.Sprintf("%sreplace[%d]: ", prefix, i)
		if len(r.Files) == 0 {
			return fmt.Errorf("%sfiles is required: a rule with nothing to apply to writes nothing", at)
		}
		for _, g := range r.Files {
			if g == "" {
				return fmt.Errorf("%sfiles: empty glob", at)
			}
			if _, err := filepath.Match(g, ""); err != nil {
				return fmt.Errorf("%sfiles: invalid pattern %q: %w", at, g, err)
			}
		}
		if r.Find == "" {
			return fmt.Errorf("%sfind is required: an empty pattern matches everywhere", at)
		}
		if r.Write == "" {
			return fmt.Errorf("%swrite is required: use find alone only when there is something to write", at)
		}
	}
	for _, k := range av.Kinds {
		if _, err := DepKind(k); err != nil {
			return fmt.Errorf("%skinds: %w", prefix, err)
		}
	}
	for _, m := range av.Match {
		if _, err := filepath.Match(m, ""); err != nil {
			return fmt.Errorf("%smatch: invalid pattern %q: %w", prefix, m, err)
		}
	}
	switch av.NameMatch {
	case "", "exact", "substring":
	default:
		return fmt.Errorf(`%snameMatch: unknown value %q (want "exact" or "substring")`, prefix, av.NameMatch)
	}
	if av.SyncLockConcurrency < 0 {
		return fmt.Errorf("%ssyncLockConcurrency must be >= 0, got %d", prefix, av.SyncLockConcurrency)
	}
	return nil
}

// validateAutoSign checks an autoSign object's own values under the owner's
// error label. `none` is refused rather than accepted as a third scope: a sign
// stage scanning nothing writes nothing, and `enabled: false` already says so.
func validateAutoSign(label string, as *public.AutoSignConfig) error {
	if as == nil {
		return nil
	}
	switch as.Manifests {
	case "", "root", "all":
		return nil
	case "none":
		return fmt.Errorf(`%s: autoSign: manifests: "none" would write nothing; use "enabled": false to turn the block off`, label)
	default:
		return fmt.Errorf(`%s: autoSign: manifests: unknown value %q (want "root" or "all")`, label, as.Manifests)
	}
}

// resolveAutoSign maps a validated autoSign object onto the domain policy;
// nil (or enabled: false) resolves to nil, feature off.
func resolveAutoSign(as *public.AutoSignConfig) *model.AutoSign {
	if !as.IsEnabled() {
		return nil
	}
	if as.Manifests == "all" {
		return &model.AutoSign{Manifests: model.ScopeAll}
	}
	return &model.AutoSign{Manifests: model.ScopeRoot}
}

// resolveSpaceAutoVersion resolves the autoVersion block a space-shaped
// configuration carries, under whichever of its two names it was written,
// against the space's autoSign.
//
// The sign stage owns the package's own version. With autoSign enabled the
// block writes dependency ranges and replace rules alone, so its resolved
// WriteVersion is false; a block stating `writeVersion: true` beside it asks
// for two writers of one field and is refused, naming both keys. Without
// autoSign the block resolves exactly as it always has.
func resolveSpaceAutoVersion(label string, scope scriptScope, sc SpaceConfig) (*model.AutoVersion, error) {
	stated, key := resolveAutoVersionSetting(sc)
	resolved := resolveAutoVersion(scope, stated)
	if resolved == nil || !sc.AutoSign.IsEnabled() {
		return resolved, nil
	}
	if stated.WriteVersion != nil && *stated.WriteVersion {
		return nil, fmt.Errorf("%s: %s.writeVersion and autoSign both write the package's own version; the sign stage owns it, so leave writeVersion unset or false", label, key)
	}
	resolved.WriteVersion = false
	return resolved, nil
}

// resolveAutoVersionSetting answers the autoVersion object a space-shaped
// configuration carries and the key it was written under. The two keys are one
// setting, and every layer states at most one of them (refuseSynonymKeys), so
// at most one is set here; an absent block answers nil under the canonical
// key.
func resolveAutoVersionSetting(sc SpaceConfig) (*public.AutoVersionConfig, string) {
	if sc.AutoPropagate != nil {
		return sc.AutoPropagate, "autoPropagate"
	}
	return sc.AutoVersion, "autoVersion"
}

// resolveVersionStage answers the name the version stage runs under: the key
// that configured it. The stage's own flow entry decides first, then the
// native block, then its hooks in the order they run, because each of those
// is a sentence about the stage and the entry is the one that names it most
// directly. The ladder leaves at most one key of each pair set, and a space
// that wrote no propagate key keeps the name `version` it always had.
func resolveVersionStage(sc SpaceConfig) model.VersionStage {
	flow := sc.Flow
	if flow == nil {
		flow = &SpaceFlowConfig{}
	}
	for _, pair := range []struct {
		canonical, synonym bool
	}{
		{flow.Version != nil || hasStageObject(flow, "version"), flow.Propagate != nil || hasStageObject(flow, "propagate")},
		{sc.AutoVersion != nil, sc.AutoPropagate != nil},
		{flow.BeforeVersion != nil, flow.BeforePropagate != nil},
		{flow.PostVersion != nil, flow.PostPropagate != nil},
	} {
		switch {
		case pair.synonym:
			return model.StagePropagate
		case pair.canonical:
			return model.StageVersion
		}
	}
	return model.StageVersion
}

// resolveFlowEntry answers the entry a pair of flow synonyms resolved to: the
// ladder leaves at most one of them set, and the stage runs whichever it is.
func resolveFlowEntry(canonical, synonym []string) []string {
	if synonym != nil {
		return synonym
	}
	return canonical
}

// resolveAutoVersion maps a validated autoVersion object onto the domain
// policy; nil (or enabled: false) resolves to nil, feature off. scope is the
// owning package's, which is where syncLock's references resolve.
func resolveAutoVersion(scope scriptScope, av *public.AutoVersionConfig) *model.AutoVersion {
	if !av.IsEnabled() {
		return nil
	}
	kinds := make(map[model.DepKind]bool, 4)
	if len(av.Kinds) == 0 {
		for _, k := range []model.DepKind{model.KindDependencies, model.KindDevDependencies,
			model.KindPeerDependencies, model.KindOptionalDependencies} {
			kinds[k] = true
		}
	} else {
		for _, raw := range av.Kinds {
			k, _ := DepKind(raw) // validated
			kinds[k] = true
		}
	}
	var only map[string]bool
	if len(av.Only) > 0 {
		// Folded, like every other selector: the list is written in a config
		// file and held against package names that come from folders, and the
		// two are not asked to agree on capitals. Discovery has already refused
		// two packages whose names fold together, so one entry means one
		// package.
		only = make(map[string]bool, len(av.Only))
		for _, name := range av.Only {
			only[globx.Fold(name)] = true
		}
	}
	manifests := model.ScopeRoot
	if av.Manifests != "" {
		manifests = model.ManifestScope(av.Manifests) // validated
	}
	var replace []model.ReplaceRule
	for _, r := range av.Replace {
		replace = append(replace, model.ReplaceRule{Files: r.Files, Find: r.Find, Write: r.Write})
	}
	return &model.AutoVersion{
		Manifests:           manifests,
		Replace:             replace,
		Kinds:               kinds,
		Only:                only,
		NameSubstring:       av.NameMatch == "substring",
		Match:               av.Match,
		Range:               av.Range,
		WriteVersion:        av.IsWriteVersionEnabled(),
		SyncLock:            scope.commands(av.SyncLock),
		SyncLockConcurrency: av.SyncLockConcurrency,
	}
}

// resolveInitials parses the initials map into versions.
func resolveInitials(c *File) error {
	if len(c.Initials) == 0 {
		return nil
	}
	c.InitialVersions = make(map[string]ccme.Version, len(c.Initials))
	for name, raw := range c.Initials {
		v, err := ccme.ParseVersion(raw)
		if err != nil {
			return fmt.Errorf("initials[%q]: invalid version %q: %w", name, raw, err)
		}
		c.InitialVersions[name] = v
	}
	return nil
}

// DepSource locates where a dependency edge was declared, so `dispat
// compute` can edit the exact file (and key) holding it.
type DepSource struct {
	// Repository identifies the configuration repository that owns this
	// declaration in a composed workspace. Empty is the legacy/root config.
	Repository string
	// File is the config file holding the declaration; empty means the
	// loaded root config itself.
	File string
	// KeyPath is the key path of the list inside that file, ending in
	// "dependencies" and preceded by a map name and a key for every level
	// above it: ["dependencies"] for a file's own list, ["packages", <key>,
	// "dependencies"] for a packages entry, and ["spaces", <space>,
	// "packages", <key>, "dependencies"] for a space's packages entry of the
	// root config.
	KeyPath []string
	// Index is the entry's position within the merged list. It is the edit
	// identity — which entry of the loaded config an edit is aimed at — and
	// deliberately not a position anyone can point to in a file.
	Index int
	// Key and KeyIndex are where the entry sits in a consumer-keyed
	// `dependencies` object: the consumer, and the position within that one
	// consumer's providers. Only a label uses them, and only an object list
	// has them — a package's own list is a plain array of provider names.
	Key      string
	KeyIndex int
	// Space names the space whose `dependencies` object holds the entry, and
	// is empty for every other source. It carries the membership rule the
	// space level is held to (see checkSpaceDependencies) and is what tells a
	// space folder file's object apart from a package folder file's list:
	// both are ["dependencies"] in a file of their own, and only the object
	// may be written back keyed by consumer.
	Space string
}

// Label renders the source for error messages and suggestion listings:
// `dependencies["app"][0]`, `packages["core"]: dependencies[0]`,
// `spaces["libs"]: packages["core"]: dependencies[0]`, or
// "packages/core/dispat.json: dependencies[0]".
//
// The root object is labelled by consumer rather than by position, because
// that is what a reader can find in the file: its `dependencies` is keyed by
// consumer, and Index counts the merged list, which the file never spells.
func (s DepSource) Label() string {
	if len(s.KeyPath) == 0 {
		return "dependencies"
	}
	var b strings.Builder
	if s.File != "" {
		b.WriteString(s.File)
		b.WriteString(": ")
	}
	// Every level above the list itself is a map name and the key inside it,
	// so the path renders the same way however deep it goes.
	for i := 0; i+1 < len(s.KeyPath); i += 2 {
		fmt.Fprintf(&b, "%s[%q]: ", s.KeyPath[i], s.KeyPath[i+1])
	}
	last := s.KeyPath[len(s.KeyPath)-1]
	if s.Key != "" {
		fmt.Fprintf(&b, "%s[%q][%d]", last, s.Key, s.KeyIndex)
	} else {
		fmt.Fprintf(&b, "%s[%d]", last, s.Index)
	}
	return b.String()
}

// IsRootList reports whether the source is the root config's own top-level
// `dependencies` list — the one place compute appends additions to.
func (s DepSource) IsRootList() bool {
	return s.File == "" && len(s.KeyPath) == 1 && s.Space == ""
}

// IsObjectList reports whether the source is a `dependencies` object keyed by
// consumer — the root file's own, or a space's — rather than a package's
// plain list of provider names. It is what an editor has to know to write the
// key back in the shape the loader reads.
func (s DepSource) IsObjectList() bool {
	return s.IsRootList() || s.Space != ""
}

// DeclaredDependency is one dependency edge with its declaration source. A
// package-level declaration is already normalized: the consumer is the
// declaring package and the kind is empty (the default).
type DeclaredDependency struct {
	DependencyConfig
	Source DepSource
}

// validateAliasTags checks one level's alias list on its own: each format has
// to render a name git accepts, and a moving alias has to be allowed to write
// over its own previous ref. Whether an alias collides with a real release tag
// needs the discovered packages and is checked in discovery instead.
func validateAliasTags(label string, aliases []AliasTagConfig) error {
	for i, a := range aliases {
		where := fmt.Sprintf("%s[%d]", label, i)
		if strings.TrimSpace(a.Format) == "" {
			return fmt.Errorf("%s: format is required", where)
		}
		if err := gitx.AliasFormat(a.Format).Validate(); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		// A moving alias exists to be re-pointed, and re-pointing is exactly
		// what force is. Accepting the pair would produce an alias that
		// silently stopped moving after its first release.
		if a.Moving && a.Force != nil && !*a.Force {
			return fmt.Errorf("%s: a moving alias cannot set force: false, since moving it means overwriting it", where)
		}
		for _, ch := range a.Channels {
			if strings.TrimSpace(ch) == "" {
				return fmt.Errorf("%s: channels must not contain an empty name", where)
			}
		}
	}
	return nil
}

// sortedSpaceNames returns the configured space names in order, so validation
// and discovery always visit them the same way and a config with several
// mistakes always reports the same one first.
func sortedSpaceNames(c *File) []string {
	names := make([]string, 0, len(c.Spaces))
	for n := range c.Spaces {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// validateDependenciesForPlan turns declared edges into the active graph.
// excluded, when present, explains an endpoint a repository exclusion removed,
// so a dependency on a package of a repository this run left out names that
// repository instead of reading like a typo.
func validateDependenciesForPlan(pkgs []*model.Package, declared []DeclaredDependency,
	excluded func(name string) string) ([]model.Dependency, []model.Dependency, error) {
	remedy := func(name string) string {
		if excluded == nil {
			return ""
		}
		return excluded(name)
	}
	owner := make(map[string]string, len(pkgs))
	unversioned := make(map[string]bool)
	for _, p := range pkgs {
		owner[globx.Fold(p.Name)] = p.Name
		if p.Space != nil && !p.Space.Versioning.IsReleasable() {
			unversioned[globx.Fold(p.Name)] = true
		}
	}

	deps := make([]model.Dependency, 0, len(declared))
	var inactive []model.Dependency
	seenInactive := make(map[model.Dependency]bool)
	for _, d := range declared {
		consumer, consumerOK := owner[globx.Fold(d.Consumer)]
		if !consumerOK {
			return nil, nil, fmt.Errorf("config: %s: unknown consumer package %q%s", d.Source.Label(), d.Consumer, remedy(d.Consumer))
		}
		kind, err := DepKind(d.Kind)
		if err != nil {
			return nil, nil, fmt.Errorf("config: %s: %w", d.Source.Label(), err)
		}
		provider, providerOK := owner[globx.Fold(d.Provider)]
		if !providerOK && d.External {
			edge := model.Dependency{Consumer: consumer, Provider: d.Provider, Kind: kind}
			if !seenInactive[edge] {
				seenInactive[edge] = true
				inactive = append(inactive, edge)
			}
			continue
		}
		if !providerOK {
			return nil, nil, fmt.Errorf("config: %s: unknown provider package %q%s", d.Source.Label(), d.Provider, remedy(d.Provider))
		}
		if unversioned[globx.Fold(provider)] && !unversioned[globx.Fold(consumer)] {
			return nil, nil, fmt.Errorf(
				"config: %s: package %q cannot depend on %q: a space with versioning \"none\" is never released, so a releasable package cannot follow it",
				d.Source.Label(), d.Consumer, d.Provider)
		}
		deps = append(deps, model.Dependency{Consumer: consumer, Provider: provider, Kind: kind})
	}
	return deps, inactive, nil
}

// DiscoverPackages is Discover without the dependency-list validation: the
// packages that exist on disk plus every declared dependency edge with its
// source, whatever the declarations say. It exists for `dispat compute`,
// whose whole job includes suggesting the removal of edges naming packages
// that no longer exist — edges Discover must refuse.
//
// Discovery is also where a package's effective configuration settles: a
// folder excluded by the space's .dispatexclude is not a package at all, a
// package with overrides — a `packages` entry, an in-folder config file,
// or both — gets a derived Space of its own with the merged configuration,
// and a `packages` entry with a `path` becomes a standalone package outside
// every space, validated here because the override layers need the folders
// to exist.
func DiscoverPackages(c *File, root string) ([]*model.Package, []DeclaredDependency, []ExcludedDir, error) {
	return discoverPackagesWithin(c, root, "")
}

func discoverPackagesWithin(c *File, root, sourceRoot string) ([]*model.Package, []DeclaredDependency, []ExcludedDir, error) {
	pkgs, declared, excluded, err := discoverPackagesFromSources(c, root, allowAllFolderInputs, sourceRoot)
	if err != nil {
		return nil, nil, nil, err
	}
	// The sweep roots are asked here rather than with the other whole-set
	// checks, because in a composed workspace they are the entry's alone and
	// are asked once every repository's packages are known.
	if err := checkDeclaredRunRoots(c, pkgs, root); err != nil {
		return nil, nil, nil, err
	}
	return pkgs, declared, excluded, nil
}

func discoverPackagesFromSources(c *File, root string, folderInputs folderInputPolicy, sourceRoot string) ([]*model.Package, []DeclaredDependency, []ExcludedDir, error) {
	d, err := newDiscoveryWithin(c, root, folderInputs, sourceRoot)
	if err != nil {
		return nil, nil, nil, err
	}
	spaceNames := sortedSpaceNames(c) // deterministic discovery order
	for _, sn := range spaceNames {
		if err := d.scanSpace(sn); err != nil {
			return nil, nil, nil, err
		}
	}
	// The top-level map accounts for its keys against every folder discovered
	// above, which is what leaves the entries with a path as the standalone
	// ones below.
	if err := (keyCheck{
		label:      "packages",
		entries:    c.Packages,
		consumed:   d.consumed,
		ignored:    d.excluded,
		missing:    "matches no package folder (a standalone package needs a path)",
		standalone: true,
	}).run(); err != nil {
		return nil, nil, nil, err
	}
	if err := d.scanStandalone(); err != nil {
		return nil, nil, nil, err
	}
	if err := d.checkAll(spaceNames); err != nil {
		return nil, nil, nil, err
	}
	excluded := make([]ExcludedDir, 0, len(d.excluded))
	for _, e := range d.excluded {
		excluded = append(excluded, ExcludedDir{Space: e.space, Name: e.name})
	}
	return d.pkgs, d.declared, excluded, nil
}

// checkSpaceDependencies holds every edge declared in a space's own
// `dependencies` object to the rule that makes the level worth having: the
// edge has to touch the space it is written in, as consumer or as provider.
//
// A space is where the edges of its own packages belong, and a cross-space
// edge belongs to whichever of the two spaces its author thinks of as owning
// it. An edge between two packages of neither space is the one thing the
// level cannot express, because a reader looking for it would have no space
// to look in. That one goes in the root object.
//
// An edge naming no package at all is left alone: Discover reports the
// unknown endpoint in its own words, and `dispat compute` loads configs
// Discover would refuse precisely so it can suggest removing them. owner maps
// a package name to its space, empty for a standalone package.
func checkSpaceDependencies(declared []DeclaredDependency, owner map[string]string) error {
	for _, d := range declared {
		space := d.Source.Space
		if space == "" {
			continue
		}
		consumerSpace, consumerKnown := owner[d.Consumer]
		providerSpace, providerKnown := owner[d.Provider]
		if !consumerKnown && !providerKnown {
			continue
		}
		if consumerSpace == space || providerSpace == space {
			continue
		}
		return fmt.Errorf(
			"config: %s: neither consumer %q nor provider %q is a package of space %q; "+
				"an edge a space does not touch belongs in the root dependencies object",
			d.Source.Label(), d.Consumer, d.Provider, space)
	}
	return nil
}

// aliasSamples are the versions every alias is rendered for when checking what
// it can collide with: one stable, one prerelease. Two are enough because an
// alias's shape does not depend on the numbers, only on which placeholders it
// uses and whether the version carries a prerelease.
var aliasSamples = []ccme.Version{
	{Major: 1, Minor: 4, Patch: 2},
	{Major: 1, Minor: 4, Patch: 2, Prerelease: []string{"beta", "4"}},
}

// checkAliasTagsAreWriteOnly refuses a configuration where an alias tag could
// be read back as a release tag, or where two packages would fight over one
// alias name.
//
// The rule is about what a name can be read back as, not about what it looks
// like. An alias is written on every release and never parsed, and a moving
// one is always the newest tag by creation date, so a name that does parse as
// a release of some package would quietly become that package's released
// version: a bare "v1.4.2" beside a "v{version}" tagFormat is that case, and
// it stays refused.
//
// A name that merely has the shape is fine. "v1" beside "v{version}" carries
// the prefix and nothing a version can be read out of, which is precisely the
// single-repository convention GitHub composites are published under, so it is
// legal: the tag reading path recognises such a name as the package's own
// alias and leaves it out of the listing (see plan.WithoutAliasTags).
//
// The refusal is at load time rather than a warning because what it prevents
// is silent until a release has already gone wrong.
func checkAliasTagsAreWriteOnly(pkgs []*model.Package) error {
	all := renderAliasSamples(pkgs)
	if len(all) == 0 {
		return nil
	}
	// Against every package's release format, not just the alias owner's: a
	// tag is read back per package, so an alias of A that reads as a tag of B
	// corrupts B. Readable is ParseVersion rather than IsMatch: a name that
	// only has the shape carries no version and is skipped when the tags are
	// read, which is what makes the "v1" convention legal. The index asks only
	// the packages whose format could read a tag, so a root-level alias over
	// many packages is not one parse per package per tag.
	formats := make([]gitx.PackageTagFormat, len(pkgs))
	for i, p := range pkgs {
		formats[i] = gitx.PackageTagFormat{Package: p.Name, Format: gitx.TagFormat(p.Space.TagFormat).WithDefault()}
	}
	readers := gitx.NewReleaseReaderIndex(formats)
	for _, a := range all {
		i, readable := readers.FindFirstReader(a.tag)
		if !readable {
			continue
		}
		return fmt.Errorf(
			"config: package %q: alias tag %q would be read back as a release tag of package %q (tagFormat %q); "+
				"an alias must never be readable as a release tag, or it becomes that package's history",
			a.owner, a.tag, pkgs[i].Name, formats[i].Format)
	}
	// And against each other: two packages writing one name — a fixed group
	// whose members all declare "v{major}" — would force-move it between their
	// commits on every release.
	seen := make(map[string]string, len(all))
	for _, a := range all {
		if prev, taken := seen[a.tag]; taken && prev != a.owner {
			first, second := prev, a.owner
			if second < first {
				first, second = second, first
			}
			return fmt.Errorf(
				"config: packages %q and %q both write the alias tag %q; one name cannot record two packages",
				first, second, a.tag)
		}
		seen[a.tag] = a.owner
	}
	return nil
}

// renderedAlias is one alias tag rendered for one sample version, with the
// package that writes it.
type renderedAlias struct {
	tag   string
	owner string
}

// renderAliasSamples renders every package's aliases for every sample version,
// in package, alias and sample order, compiling each distinct format once.
func renderAliasSamples(pkgs []*model.Package) []renderedAlias {
	count := 0
	for _, p := range pkgs {
		count += len(p.Space.AliasTags) * len(aliasSamples)
	}
	all := make([]renderedAlias, 0, count)
	renderers := make(map[string]gitx.AliasRenderer)
	for _, p := range pkgs {
		for _, alias := range p.Space.AliasTags {
			renderer, compiled := renderers[alias.Format]
			if !compiled {
				renderer = gitx.AliasFormat(alias.Format).Renderer()
				renderers[alias.Format] = renderer
			}
			for _, v := range aliasSamples {
				all = append(all, renderedAlias{tag: renderer.Render(p.Name, v), owner: p.Name})
			}
		}
	}
	return all
}

// canonicaliseEndpoints rewrites every declared edge's endpoints to the exact
// name of the package they mean.
//
// The `dependencies` map is keyed by consumer, spelled however the file wrote
// it, so an edge may name "web" where the folder is "Web". Every name in the
// configuration is matched case-insensitively, and this is where an endpoint
// stops being the author's spelling and becomes the package's own, so that
// everything downstream compares names rather than capitals. A name matching
// two packages is ambiguous rather than arbitrarily assigned; discovery refuses
// such a pair before this runs, and `dispat compute` loads configs discovery
// would refuse.
//
// An endpoint matching no package is left exactly as it was written. Discover
// reports it as unknown, and `dispat compute` — which loads configs Discover
// would refuse — needs the author's own spelling to suggest removing it.
func canonicaliseEndpoints(declared []DeclaredDependency, pkgs []*model.Package) error {
	byFold := make(map[string][]string, len(pkgs))
	for _, p := range pkgs {
		fold := globx.Fold(p.Name)
		byFold[fold] = append(byFold[fold], p.Name)
	}
	resolve := func(name string, src DepSource) (string, error) {
		matches := byFold[globx.Fold(name)]
		switch len(matches) {
		case 0:
			return name, nil
		case 1:
			return matches[0], nil
		default:
			sort.Strings(matches)
			return "", fmt.Errorf("config: %s: %q matches packages %s ambiguously (names are matched case-insensitively)",
				src.Label(), name, strings.Join(matches, ", "))
		}
	}
	for i := range declared {
		consumer, err := resolve(declared[i].Consumer, declared[i].Source)
		if err != nil {
			return err
		}
		provider, err := resolve(declared[i].Provider, declared[i].Source)
		if err != nil {
			return err
		}
		declared[i].Consumer, declared[i].Provider = consumer, provider
	}
	return nil
}

// checkSrcFolders proves every declared `src` names a folder that is there.
// A misspelled one would silently narrow the package to nothing — no file
// could ever be under it — and the package would stop releasing without
// anything ever saying why, release after release.
func checkSrcFolders(pkgs []*model.Package) error {
	for _, p := range pkgs {
		if p.Src == "" {
			continue
		}
		switch fi, err := os.Stat(p.ScopeDir()); {
		case err != nil:
			return fmt.Errorf("config: package %q: src %q names no folder inside the package", p.Name, p.Src)
		case !fi.IsDir():
			return fmt.Errorf("config: package %q: src %q names a file, want a folder", p.Name, p.Src)
		}
	}
	return nil
}

// checkManifestNames proves no two packages state the same manifest name. A
// name a manifest merely declares twice is a warning at scan time (W220,
// nothing is derived from it), but a name two packages were *told* to answer
// to is a typo in the configuration, and letting it resolve to neither would
// silently turn the feature off for both.
func checkManifestNames(pkgs []*model.Package) error {
	stated := make(map[string]string)
	for _, p := range pkgs {
		for _, name := range p.ManifestNames {
			if name == "" {
				return fmt.Errorf("config: package %q: manifestNames: empty name", p.Name)
			}
			if prev, taken := stated[name]; taken {
				first, second := prev, p.Name
				if second < first {
					first, second = second, first
				}
				return fmt.Errorf(
					"config: manifestNames: %q is stated by both package %q and package %q; a manifest name identifies one package",
					name, first, second)
			}
			stated[name] = p.Name
		}
	}
	return nil
}

// buildSpace resolves one validated space-shaped configuration onto the
// domain Space: script references become shell commands through the package's
// scope (its scripts over the space's over the file's), the tag format falls
// back to the repository's, and the versioning mode and group key come from
// the config's own versioning or the group it references. label locates the
// owner in errors: the space itself, or the package whose merged override
// this is. The caller checked the same scope with checkSpaceRefs, so nothing
// here can silently resolve to nothing.
//
// dir is the space folder already resolved against the monorepo root: the
// space's own folder for a space, the package's folder for the standalone
// package that is its own space. Both callers have it; neither the config
// nor a member package can be asked for it afterwards.
func buildSpace(c *File, scope scriptScope, label, spaceName, dir string, sc SpaceConfig) (*model.Space, error) {
	versioning, err := resolveSpaceVersioning(c, spaceName, sc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	force := c.Commit.IsForceEnabled()
	resolvedAliases := make([]model.AliasTag, 0, len(sc.AliasTags))
	for _, a := range sc.AliasTags {
		resolvedAliases = append(resolvedAliases, model.AliasTag{
			Format: a.Format, Moving: a.Moving, Channels: a.Channels,
			Force: a.IsForceEnabled(force),
		})
	}
	// A typed caller may bypass the file parser, so the resolved package still
	// has to refuse a worker publication placement before any release starts.
	login := scope.flowCommands(sc.Flow, public.FlowStageLogin, sc.Flow.Login)
	if err := checkRunOnlyPublishPlacement(label, sc.RunOnly); err != nil {
		return nil, err
	}
	autoVersion, err := resolveSpaceAutoVersion(label, scope, sc)
	if err != nil {
		return nil, err
	}
	orderKinds, orderSet, err := resolvePublishKinds(label, "orderKinds", sc.Publish, false)
	if err != nil {
		return nil, err
	}
	blockingKinds, blockingSet, err := resolvePublishKinds(label, "blockingKinds", sc.Publish, true)
	if err != nil {
		return nil, err
	}
	// Check the space's own policy before group expansion, which can
	// depend on a stage supplied by a package.
	stageGraph, stageRefusals, err := resolveStageGraph(sc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	return &model.Space{
		Name: spaceName,
		Path: sc.Path.First(),
		Dir:  dir,
		// The env layers merge key by key, most local last. sc arrives already
		// carrying the space plus any package override layers — the same
		// invariant packageScope relies on — so only the top level is left to
		// put underneath.
		Env:                     EnvPairs(MergeEnv(c.Env, sc.Env)),
		ProviderRelation:        model.NewStageRelation(sc.IsBuildWaitingPublish),
		RevertOnFail:            boolValue(sc.RevertOnFail),
		AdoptPublished:          resolveAdoptPublished(scope, sc.Publish),
		PublishOrderKinds:       orderKinds,
		PublishOrderKindsSet:    orderSet,
		PublishBlockingKinds:    blockingKinds,
		PublishBlockingKindsSet: blockingSet,
		Versioning:              model.Versioning(versioning.mode),
		VersionGroup:            versioning.group,
		CounterSharing:          versioning.counter,
		ChannelSharing:          versioning.channels,
		Scripts:                 scope.Scripts,
		ScriptGroups:            scope.Groups,
		StageScriptGroups:       scope.stageScriptGroups(sc),
		BuildScript:             scope.flowCommands(sc.Flow, public.FlowStageBuild, sc.Flow.Build),
		PublishScript:           scope.flowCommands(sc.Flow, public.FlowStagePublish, sc.Flow.Publish),
		VersionScript:           scope.flowCommands(sc.Flow, resolveVersionStage(sc).String(), resolveFlowEntry(sc.Flow.Version, sc.Flow.Propagate)),
		LoginScript:             login,
		AnnounceScript:          scope.flowCommands(sc.Flow, public.FlowStageAnnounce, sc.Flow.Announce),
		BeforeAllScript:         scope.commands(sc.Flow.BeforeAll),
		BeforeVersionScript:     scope.commands(resolveFlowEntry(sc.Flow.BeforeVersion, sc.Flow.BeforePropagate)),
		PostVersionScript:       scope.commands(resolveFlowEntry(sc.Flow.PostVersion, sc.Flow.PostPropagate)),
		BeforeBuildScript:       scope.commands(sc.Flow.BeforeBuild),
		PostBuildScript:         scope.commands(sc.Flow.PostBuild),
		TestScript:              scope.flowCommands(sc.Flow, public.FlowStageTest, sc.Flow.Test),
		BeforeTestScript:        scope.commands(sc.Flow.BeforeTest),
		PostTestScript:          scope.commands(sc.Flow.PostTest),
		BeforePublishScript:     scope.commands(sc.Flow.BeforePublish),
		PostPublishScript:       scope.commands(sc.Flow.PostPublish),
		BeforeAnnounceScript:    scope.commands(sc.Flow.BeforeAnnounce),
		PostAnnounceScript:      scope.commands(sc.Flow.PostAnnounce),
		OnFailScript:            scope.commands(sc.Flow.OnFail),
		OnSkipScript:            scope.commands(sc.Flow.OnSkip),
		TagFormat:               sc.TagFormat,
		AliasTags:               resolvedAliases,
		BuildOutputs:            buildArtifactNames{sc.BuildArtifacts, sc.BuildOutputs}.paths(),
		BuildPlatforms:          sc.BuildPlatforms,
		RunOnly:                 sc.RunOnly,
		Runtime:                 sc.Runtime, Runtimes: sc.Runtimes, Mining: sc.Mining,
		AutoVersion:      autoVersion,
		SignScript:       scope.flowCommands(sc.Flow, public.FlowStageSign, sc.Flow.Sign),
		BeforeSignScript: scope.commands(sc.Flow.BeforeSign),
		PostSignScript:   scope.commands(sc.Flow.PostSign),
		AutoSign:         resolveAutoSign(sc.AutoSign),
		VersionStage:     resolveVersionStage(sc),
		UserStages:       resolveUserStages(scope, sc.Flow),
		StageLabels:      resolveStageLabels(sc),
		StageGraph:       stageGraph,
		StageRefusals:    stageRefusals,
	}, nil
}

func resolvePublishKinds(label, field string, policy *PublishConfig, blocking bool) ([]model.DepKind, bool, error) {
	if policy == nil {
		return nil, false, nil
	}
	selected := policy.OrderKinds
	if blocking {
		selected = policy.BlockingKinds
	}
	if selected == nil {
		return nil, false, nil
	}
	kinds := make([]model.DepKind, 0, len(*selected))
	seen := make(map[model.DepKind]bool, len(*selected))
	for _, name := range *selected {
		kind, err := DepKind(name)
		if err != nil {
			return nil, false, fmt.Errorf("%s: publish.%s: %w", label, field, err)
		}
		if !seen[kind] {
			seen[kind] = true
			kinds = append(kinds, kind)
		}
	}
	return kinds, true, nil
}

// DepKind maps a dependency edge's configured kind onto the model's. Empty
// means a plain runtime dependency (§8.4's zero value).
func DepKind(s string) (model.DepKind, error) {
	switch s {
	case "", "dependencies":
		return model.KindDependencies, nil
	case "devDependencies":
		return model.KindDevDependencies, nil
	case "peerDependencies":
		return model.KindPeerDependencies, nil
	case "optionalDependencies":
		return model.KindOptionalDependencies, nil
	}
	return "", fmt.Errorf(`unknown dependency kind %q (one of "dependencies", "devDependencies", "peerDependencies", "optionalDependencies")`, s)
}

// resolveAdoptPublished is a package's §19.4 policy with its verify script
// names resolved to the commands they bind. An unstated policy adopts, with
// only the built-in npm check to establish identity.
func resolveAdoptPublished(scope scriptScope, publish *PublishConfig) model.AdoptPublished {
	if publish == nil || publish.AdoptPublished == nil {
		return model.AdoptPublished{}
	}
	stated := publish.AdoptPublished
	return model.AdoptPublished{IsDisabled: !stated.IsEnabled(), VerifyScript: scope.commands(stated.Verify)}
}
