package app

// `dispat autoreplacer` is `dispat replacer` pointed at a selection instead
// of a list of files: the same literal find/write pairs, applied to every
// package the plan picks, over the files each package's globs select.
//
// What makes it automatic rather than a wider `dispat replacer` is the fan-out.
// A --sub carrying {provider}, {providerVersion} or {providerPrevious} is
// rendered once per workspace package the covered package depends on, so one
// pattern keeps every hand-written coordinate in a monorepo in step without
// naming a single dependency. It is autoVersion.replace driven from flags
// rather than from config, and it runs the same engine.

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sync"

	"github.com/yohimik/dispat/pkg/scanner"
	"github.com/yohimik/dispat/pkg/writer"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// AutoReplacerOptions is one `dispat autoreplacer` invocation.
type AutoReplacerOptions struct {
	// Window is which packages the command covers: the release window or
	// --since, narrowed by the filter, expanded by --consumers. A package that
	// only consumes an updated provider is outside the window by definition,
	// so --consumers is usually what reaches the files that need this.
	Window WindowOptions
	// OnError is the failure policy for a failed package's dependents.
	OnError string
	// Replacements are the literal find/write pairs, applied to each file in order.
	// Either half may carry the placeholders.
	Replacements []writer.Replacement
	// Files are the globs selecting what each covered package offers up,
	// relative to its own folder.
	Files []string
	// OnlyUpdated narrows the fan-out to the providers this run releases.
	OnlyUpdated bool
	// Strict turns a replacement that matched nothing in any covered package
	// into a failed command.
	Strict bool
	// JSON renders one event per package through the log instead of a listing.
	JSON bool
	// Out receives the listing.
	Out io.Writer
}

// AutoReplacer applies the invocation's replacements to every covered
// package's files. Every package is swept in dependency order, exactly as
// `dispat run` sweeps scripts.
//
// Nothing here depends on a package releasing: rewriting the files of a package
// with no pending change is a perfectly good thing to ask for, which is why
// --since all reaches the whole monorepo.
func (a *App) AutoReplacer(ctx context.Context, opts AutoReplacerOptions) error {
	pl, err := a.stepPlan(ctx)
	if err != nil {
		return err
	}
	covered, err := a.coveredPackages(ctx, pl, opts.Window)
	if err != nil {
		logbridge.FromZerolog(a.log).Error("cannot replace",
			logger.Err(err),
		)
		return err
	}

	work := a.newReplacerWork(ctx, pl, opts)
	rep, drainErr := a.runSweep(ctx, pl, covered, work, sweepOptions{OnError: opts.OnError})

	files, occurrences := work.tally()
	if opts.JSON {
		logbridge.FromZerolog(a.log).Info("autoreplacer complete",
			logger.Int("packages", rep.Resolved),
			logger.Int("files", files),
			logger.Int("occurrences", occurrences),
		)
	} else {
		fmt.Fprintf(listing(opts.Out), "%d package(s): %d file(s), %d occurrence(s)\n",
			rep.Resolved, files, occurrences)
	}
	if drainErr != nil {
		logbridge.FromZerolog(a.log).Warn("autoreplacer interrupted",
			logger.Err(drainErr),
		)
		return drainErr
	}
	if rep.Failed > 0 {
		return fmt.Errorf("%d package(s) failed to replace", rep.Failed)
	}
	// The strict gate asks whether a replacement found its text, so it only
	// has an answer once something was opened. A selection the window emptied
	// tried nothing, and calling every pattern stale for that would turn
	// "nothing changed today" into a failure.
	if opts.Strict && rep.Resolved > 0 {
		return work.stale()
	}
	return nil
}

// replacerWork is `dispat autoreplacer`'s share of a sweep: one package's
// providers resolved, then its files rewritten.
//
// The rules are the same for every package, so they are built once. What
// differs per package is the facts the placeholders render against and the
// providers the fan-out covers, which is what resolve computes. The counts and
// which replacements ever matched are guarded by mu.
type replacerWork struct {
	app   *App
	pl    *plan.Plan
	rules []model.ReplaceRule
	names map[string]string // manifest name -> package name
	dirs  map[string]string // cleaned package folder -> package name

	onlyUpdated bool

	mu          sync.Mutex
	files       int
	occurrences int
	matched     map[int]bool // --sub index -> its text was found somewhere

	json bool
	out  io.Writer
}

// newReplacerWork resolves the invocation into the work a sweep can run. The
// workspace index is always needed: the fan-out is nothing but the question of
// which declarations name a package here.
func (a *App) newReplacerWork(ctx context.Context, pl *plan.Plan, opts AutoReplacerOptions) *replacerWork {
	names, dirs := release.WorkspaceNames(ctx, a.scan, pl, a.log)

	// One rule per --sub, all sharing the --files globs: the config form pairs
	// each rule with its own globs, and the command line has one set to give.
	rules := make([]model.ReplaceRule, 0, len(opts.Replacements))
	for _, s := range opts.Replacements {
		rules = append(rules, model.ReplaceRule{Files: opts.Files, Find: s.Find, Write: s.Write})
	}
	return &replacerWork{
		app: a, pl: pl, rules: rules, names: names, dirs: dirs,
		onlyUpdated: opts.OnlyUpdated,
		matched:     map[int]bool{},
		json:        opts.JSON, out: opts.Out,
	}
}

func (w *replacerWork) stage() string { return "autoreplacer" }

// resolve prepares one package's replacement. Every covered package has files
// to offer, so unlike the writer's sweep this one never resolves to nothing:
// whether the globs select anything is the walk's answer, not this one's.
func (w *replacerWork) resolve(ctx context.Context, rel *plan.Release) (task, error) {
	rep := release.Replacer{
		Dir:   rel.Pkg.Dir,
		Rules: w.rules,
		Facts: release.PackageFacts{
			Name:       rel.Pkg.Name,
			Version:    plannedVersion(rel),
			Previous:   rel.Previous().String(),
			Prerelease: rel.IsPrerelease(),
		},
		Providers: w.providers(ctx, rel),
		Owned:     w.ownedBy(rel),
		Log:       w.app.log.With().Str("package", rel.Pkg.Name).Str("stage", w.stage()).Logger(),
	}
	return func(ctx context.Context) error {
		report, err := rep.Run(ctx)
		if err != nil {
			return err
		}
		w.record(rel.Pkg.Name, report)
		return nil
	}, nil
}

// providers is the workspace packages this one declares, as the fan-out sees
// them.
//
// They come from the manifests rather than from the configured `dependencies`
// graph, which is the same index --link-local resolves against, so the two
// commands never disagree about which declarations are internal. Nothing is
// published on the strength of it, so an edge the config does not declare is
// not the warning here that it is during a release.
func (w *replacerWork) providers(ctx context.Context, rel *plan.Release) []release.ProviderFacts {
	mans, err := w.app.scan.ScanRoot(ctx, rel.Pkg.Dir)
	if err != nil {
		if log := appLogAt(w.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("some root manifests failed to parse",
				logger.Err(err),
				logger.Str("package", rel.Pkg.Name),
			)
		}
	}
	seen := map[string]bool{}
	var out []release.ProviderFacts
	for _, m := range mans {
		for _, d := range m.Deps {
			provider := w.names[d.Name]
			if provider == "" && d.LocalPath != "" {
				provider = scanner.ResolveLocalDir(w.dirs, rel.Pkg.Dir, m.Path, d.LocalPath)
			}
			if provider == "" || provider == rel.Pkg.Name || seen[provider] {
				continue
			}
			pr := w.pl.Releases[provider]
			if pr == nil {
				continue
			}
			if !pr.IsReleasable() {
				// A versioning "none" package is never released, so it has no
				// version to render: the 0.0.0 it carries in the plan is a
				// placeholder, not a baseline. Expanding a rule over it would
				// rewrite a real requirement down to that placeholder, exactly
				// as auto-versioning and `autowriter --set-local` refuse to.
				if log := appLogAt(w.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
					log.Debug("provider dropped from the fan-out: it is never released and has no version",
						logger.Str("package", rel.Pkg.Name),
						logger.Str("provider", provider),
					)
				}
				continue
			}
			if w.onlyUpdated && !pr.IsReleasing() {
				if log := appLogAt(w.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
					log.Debug("provider dropped from the fan-out: this run does not update it",
						logger.Str("package", rel.Pkg.Name),
						logger.Str("provider", provider),
					)
				}
				continue
			}
			seen[provider] = true
			// Both facts are read off the one version the rules render, the
			// way providerFacts reads them: the withheld version of a held
			// provider is not what this run writes, so it must not decide
			// whether the consumer is naming a prerelease either.
			version, releasing := plannedRelease(pr)
			out = append(out, release.ProviderFacts{
				Name:       provider,
				Version:    version.String(),
				Previous:   pr.Previous().String(),
				Releasing:  releasing,
				Prerelease: version.IsPrerelease(),
			})
		}
	}
	return out
}

// ownedBy is the nested-package guard: a package whose folder contains another
// package's folder must not rewrite that package's files, because its owner's
// own turn in the sweep will, and the two would otherwise write one file from
// two goroutines.
func (w *replacerWork) ownedBy(rel *plan.Release) func(string) bool {
	return func(relPath string) bool {
		folder := filepath.Dir(filepath.Join(rel.Pkg.Dir, filepath.FromSlash(relPath)))
		for {
			if owner, ok := w.dirs[filepath.Clean(folder)]; ok {
				return owner == rel.Pkg.Name
			}
			parent := filepath.Dir(folder)
			if parent == folder || len(parent) < len(filepath.Clean(rel.Pkg.Dir)) {
				return true
			}
			folder = parent
		}
	}
}

// record folds one package's outcome into the run-wide tally.
func (w *replacerWork) record(pkg string, rep release.ReplaceReport) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.files += rep.Files
	w.occurrences += rep.Occurrences
	for rule := range rep.Matched {
		w.matched[rule] = true
	}
	if rep.Files == 0 {
		return
	}
	if w.json {
		logbridge.FromZerolog(w.app.log).Info("files replaced",
			logger.Str("package", pkg),
			logger.Int("files", rep.Files),
		)
		return
	}
	fmt.Fprintf(listing(w.out), "%s\n  %d file(s) rewritten\n", pkg, rep.Files)
}

func (w *replacerWork) tally() (files, occurrences int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.files, w.occurrences
}

// stale is the --strict gate, asked across the whole sweep rather than per
// package: a replacement missing from one package's files is the ordinary case
// when one invocation covers twenty of them, while one no package anywhere
// carries is a pattern that has gone stale. It is the same rule `dispat
// replacer` applies to its replacements.
//
// The question is asked per --sub rather than per rendered text, because a
// template is what the operator wrote: a fan-out pattern matching for any one
// provider has done its job, and a converged re-run is answered by the probe
// the engine pairs with every replacement.
func (w *replacerWork) stale() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	var stale int
	for i, rule := range w.rules {
		if w.matched[i] {
			continue
		}
		logbridge.FromZerolog(w.app.log).Error("replacement matched nothing",
			logger.Str("find", rule.Find),
		)
		stale++
	}
	if stale == 0 {
		return nil
	}
	err := fmt.Errorf("%d replacement(s) matched nothing", stale)
	logbridge.FromZerolog(w.app.log).Error("replacements are not clean",
		logger.Err(err),
	)
	return err
}
