package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/spf13/pflag"
	public "github.com/yohimik/dispat/pkg/models"
	configlib "github.com/yohimik/kit/pkg/config"

	"github.com/yohimik/dispat/pkg/manifest"
	"github.com/yohimik/dispat/pkg/writer"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/app"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/dispat/services/dispat/internal/install"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/dispat/services/dispat/internal/selfupdate"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/workspaceenv"
	"github.com/yohimik/kit/pkg/logger"
)

// runner carries what one invocation's phases share: the parsed command line,
// where output goes, the bootstrap logger every pre-config refusal uses, and
// the update check that outlives the command it ran beside.
//
// The phases below are ordered by how much they need to know, and each one
// runs only once everything before it has agreed there is a command to run.
// The flags decide first, because a usage mistake must never cost the reader
// a configuration error first; then the commands that read no config file;
// then the config; then everything that needs it. Splitting them apart is
// what makes that order visible instead of implied by a thousand lines of
// sequence.
type runner struct {
	fs        *pflag.FlagSet
	o         *options
	inv       invocation
	stdout    io.Writer
	stderr    io.Writer
	boot      zerolog.Logger
	workspace *config.Workspace
	// interrupts gives every command that does real work its interruptible
	// context.
	interrupts *processInterrupts

	// checkCtx bounds the background update check; update is Run's, so a
	// phase that starts the check writes through the pointer and Run's
	// deferred print still sees it.
	checkCtx context.Context
	update   *notice

	// scheduler is the clock Run made, which every wait below measures on.
	scheduler clock.Schedulerx

	// What the flag-only phase parsed for the commands that asked for it.
	repository    install.Repository
	write         writeRequest
	reps          []writer.Replacement
	execOpts      app.ExecOptions
	ifBranches    []app.Branch
	ifIn          *app.Location
	ifFile        *fileTest
	forOpts       app.ForOptions
	forDomain     app.ForDomain
	forIn         *app.Location
	gitCommitArgs []string
	gitAuthoring  bool
}

// fileTest is an if invocation whose leading condition is --file or --dir. The
// path is kept rather than answered in the flag phase because a relative path
// resolves where the chosen script runs, and that folder may take an --in, or
// even a configuration, to know.
type fileTest struct {
	path    string
	wantDir bool
}

// usage prints one command's help on the error stream.
func (r *runner) usage(cmd string) { printCommandUsage(r.stderr, r.fs, cmd) }

// logger builds the run logger from the flags alone, for the commands that
// never reach a config file to take a level or a format from.
func (r *runner) logger() zerolog.Logger {
	return newLogger(orDefault(*r.o.logLevel, "info"), orDefault(*r.o.logFormat, "pretty"), r.stdout)
}

// versionOrHelp answers the two questions that must be answerable without a
// config file, a git repository or a valid command line.
func (r *runner) versionOrHelp() (int, bool) {
	if r.isDispatVersionAsked() {
		*r.update = r.startUpdateCheck(orDefault(*r.o.logFormat, "pretty"), true)
		r.update.status = true
		fmt.Fprintln(r.stdout, logo)
		fmt.Fprintln(r.stdout, "\n"+versionLine())
		if isVerboseVersion(orDefault(*r.o.logLevel, "info")) {
			fmt.Fprintln(r.stdout, treasuryLine())
		}
		return 0, true
	}
	if *r.o.showHelp {
		// Before the arity checks: `dispat writer --help` should help rather
		// than complain that it was given no manifests. With no command word
		// at all, the program help.
		if word := commandWord(r.fs.Args()); word != "" {
			r.usage(word)
		} else {
			r.fs.Usage()
		}
		return 0, true
	}
	return 0, false
}

// isDispatVersionAsked reports whether --version asks for dispat's own
// version. On preview it names a release instead. An explicit false keeps the
// meaning it had while the flag was a boolean.
func (r *runner) isDispatVersionAsked() bool {
	if !r.fs.Changed("version") || commandWord(r.fs.Args()) == cmdPreview {
		return false
	}
	asked, err := strconv.ParseBool(*r.o.version)
	return err != nil || asked
}

// refuseForeignFlags refuses a flag that belongs to another command.
//
// pflag knows one flag set, so every flag parses for every command word, and a
// flag the command does not read used to be accepted and then ignored. That is
// how `dispat install acme/tool --tag 1.2.0` came to mean commit's boolean
// --tag with a stray `1.2.0` beside it, and to be reported as "install takes
// one repository": the reader is told about the argument they did not type
// instead of the flag they did. Refusing it here says which command owns the
// flag, and the command line either means what it says or does not run.
//
// It runs after the version and the help, which must answer whatever else was
// typed, and before the arity checks, whose errors are the ones the mistake
// hides behind. The command's own list from the table is what it is measured
// against, so the flags a command's help offers are exactly the flags it takes.
func (r *runner) refuseForeignFlags() (int, bool) {
	// Everything after `--` belongs to a script and was never parsed as a flag,
	// so the command word is read from the positional arguments alone.
	rest := r.fs.Args()
	if dash := r.fs.ArgsLenAtDash(); dash >= 0 && dash <= len(rest) {
		rest = rest[:dash]
	}
	cmd := commandWord(rest)
	if cmd == "" {
		cmd = cmdRelease // a bare `dispat` is a release
	}
	c, ok := lookupCommand(cmd)
	if !ok {
		// commandWord answers with a table entry or the run shorthand, so this
		// is unreachable; refusing nothing is the safe reading of a word the
		// table lost.
		return 0, false
	}
	allowed := make(map[string]bool, len(c.flags)+len(globalFlags)+len(updateCheckFlags))
	for _, list := range [][]string{c.flags, globalFlags, updateCheckFlags} {
		for _, name := range list {
			allowed[name] = true
		}
	}

	// Visit walks the flags the caller actually set, in lexical order, so a
	// command line with two foreign flags always reports them the same way
	// round.
	var foreign []*pflag.Flag
	r.fs.Visit(func(f *pflag.Flag) {
		if !allowed[f.Name] {
			foreign = append(foreign, f)
		}
	})
	if len(foreign) == 0 {
		return 0, false
	}
	for _, f := range foreign {
		logbridge.FromZerolog(r.boot).Error(foreignFlagRefusal(cmd, f.Name),
			logger.Str("flag", "--"+f.Name),
			logger.Str("command", cmd),
		)
	}
	// One usage block for the command, however many flags were refused: the
	// list of what it does take is the same answer to all of them.
	r.usage(cmd)
	return 2, true
}

// foreignFlagRefusal is what one refused flag is told: that it is not this
// command's, whose it is, and where the answer the caller wanted lives.
//
// Naming the owner is the whole point — a flag typed on the wrong command is
// almost always a flag remembered from the right one — so a handful of owners
// are listed and a flag half the commands share is left to that command's own
// help, which is shorter than reading nine command names.
func foreignFlagRefusal(cmd, name string) string {
	text := fmt.Sprintf("--%s is not %s %s flag", name, article(cmd), cmd)
	owners := flagOwners(name)
	if len(owners) == 0 || len(owners) > 3 {
		text += fmt.Sprintf("; run dispat %s --help for its flags", cmd)
	} else {
		text += "; it belongs to " + namedCommands(owners)
	}
	if hint := foreignFlagHints[foreignFlag{cmd: cmd, flag: name}]; hint != "" {
		text += hint
	}
	return text
}

// article is the one the command word takes. Seven of them begin with a vowel
// (install, init, if, exec and the three auto- commands), and "not a install
// flag" reads as a bug in the sentence rather than a mistake in the command
// line.
func article(word string) string {
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an"
	}
	return "a"
}

// namedCommands writes a short list of commands the way a sentence would.
func namedCommands(names []string) string {
	spelled := make([]string, len(names))
	for i, n := range names {
		spelled[i] = "dispat " + n
	}
	if len(spelled) == 1 {
		return spelled[0]
	}
	return strings.Join(spelled[:len(spelled)-1], ", ") + " or " + spelled[len(spelled)-1]
}

// foreignFlag is one command and one flag it does not take.
type foreignFlag struct{ cmd, flag string }

// foreignFlagHints add what the owner alone does not say: where the answer the
// caller was reaching for actually is on this command. Only the mistakes worth
// anticipating are here — a hint for every pair would be a second command
// table, and a wrong guess is worse than none.
var foreignFlagHints = map[foreignFlag]string{
	// The mistake the refusal was written for: --tag is commit's, and install's
	// own way of asking for one version is --release.
	{cmd: cmdInstall, flag: "tag"}:    "; pin a version with --release",
	{cmd: cmdSelfUpdate, flag: "tag"}: "; pin a version with --release",
	// A tag is what records the version, so commit has no way to pass over
	// one it could not create or push.
	{cmd: cmdCommit, flag: "ignore-errors"}: "; a tag commit could not create or push always fails it",
}

// validateFlags is everything the flags alone decide, before any config is
// loaded, so a usage mistake never first costs the user a config error. It
// fills in write and reps for the commands whose flags carry a request.
func (r *runner) validateFlags() (int, bool) {
	cmd := r.inv.cmd
	if cmd == cmdRecover {
		return r.validateRetirementRun()
	}
	if code, done := r.validateWorkerLinks(); done {
		return code, true
	}
	if !execution.DistributionMode(*r.o.distributionMode).IsValid() {
		logbridge.FromZerolog(r.boot).Error(unsupportedDistributionModeErrorText,
			logger.Str(distributionModeFlagName, *r.o.distributionMode),
		)
		return invalidInvocationExitCode, invocationValidationCompleteState
	}
	if _, err := app.ValidateReturnAddress(*r.o.returnEndpoint, *r.o.returnListen); err != nil {
		logbridge.FromZerolog(r.boot).Error(invalidReturnChannelAddressErrorText,
			logger.Err(err),
		)
		return invalidInvocationExitCode, invocationValidationCompleteState
	}
	if r.fs.Changed("runtime") && ((cmd != cmdRun && cmd != cmdExec) || (*r.o.runtimeType != public.RuntimeOS && *r.o.runtimeType != public.RuntimeDocker)) {
		logbridge.FromZerolog(r.boot).Error("--runtime accepts os or docker for run and exec only")
		return invalidInvocationExitCode, invocationValidationCompleteState
	}
	// The topology's own value is checked before what Docker pins allow, so a
	// retired spelling is answered with its pointer on every form of compute.
	if cmd == cmdCompute {
		normalized, err := app.NormalizeComputeTopology(*r.o.computeTopology)
		if err != nil || normalized != *r.o.computeTopology {
			logbridge.FromZerolog(r.boot).Error("unknown --topology value (want chain or star)",
				logger.Err(err),
				logger.Str("topology", *r.o.computeTopology),
			)
			return invalidInvocationExitCode, invocationValidationCompleteState
		}
	}
	if r.inv.computeDocker && *r.o.computeTopology != app.ComputeTopologyChain {
		logbridge.FromZerolog(r.boot).Error("--topology cannot change Docker image pins")
		return invalidInvocationExitCode, invocationValidationCompleteState
	}
	if cmd == cmdCompute && *r.o.computeInit && r.isComputeInitCombined() {
		logbridge.FromZerolog(r.boot).Error(computeInitAloneErrorText)
		return invalidInvocationExitCode, invocationValidationCompleteState
	}
	if sweepCommand(cmd) && !app.IsValidOnError(*r.o.onError) {
		if bridge := logbridge.FromZerolog(r.boot); bridge.IsEnabled(logger.LevelError) {
			bridge.Error(fmt.Sprintf("unknown --on-error value (want %q or %q)",
				app.OnErrorSkip, app.OnErrorContinue),
				logger.Str("on-error", *r.o.onError),
			)
		}
		return 2, true
	}
	if cmd == cmdAutoversion || cmd == cmdAutowriter {
		if !validManifestScope(*r.o.avManifests, cmd == cmdAutoversion) {
			logbridge.FromZerolog(r.boot).Error(manifestScopeHint(cmd == cmdAutoversion),
				logger.Str("manifests", *r.o.avManifests),
			)
			return 2, true
		}
	}
	if cmd == cmdAutowriter && *r.o.wrLinkLocal && *r.o.wrUnlinkLocal {
		// One walk cannot both write and remove the same directive, and
		// guessing which was meant is worse than saying so.
		logbridge.FromZerolog(r.boot).Error("--link-local and --unlink-local ask for opposite things; pick one")
		r.usage(cmd)
		return 2, true
	}
	if cmd == cmdScanner {
		if *r.o.scVerifyUnlinked && *r.o.scVerifyLinked {
			// The gates assert opposite states of the same tree; both at once
			// can never pass.
			logbridge.FromZerolog(r.boot).Error("--verify-unlinked and --verify-linked ask for opposite things; pick one")
			r.usage(cmd)
			return 2, true
		}
		for _, forbid := range *r.o.scForbidRange {
			for _, require := range *r.o.scRequireRange {
				if forbid == require {
					logbridge.FromZerolog(r.boot).Error("the same pattern cannot be forbidden and required at once",
						logger.Str("pattern", forbid),
					)
					r.usage(cmd)
					return 2, true
				}
			}
		}
	}
	if cmd == cmdWriter && *r.o.wrDropLinks && len(*r.o.wrLink) > 0 {
		// One invocation cannot both place redirects and sweep them all away.
		logbridge.FromZerolog(r.boot).Error("--drop-links and --link ask for opposite things; pick one")
		r.usage(cmd)
		return 2, true
	}
	if cmd == cmdInstall {
		if code, done := r.validateInstall(); done {
			return code, true
		}
	}
	if cmd == cmdSelfUpdate && *r.o.suRollback {
		// A rollback downloads nothing, so every flag that chooses something
		// to download contradicts it.
		for _, name := range []string{"release", "prerelease", "force"} {
			if r.fs.Changed(name) {
				if bridge := logbridge.FromZerolog(r.boot); bridge.IsEnabled(logger.LevelError) {
					bridge.Error(fmt.Sprintf("--rollback restores the kept binary and downloads nothing, so --%s means nothing beside it", name))
				}
				r.usage(cmd)
				return 2, true
			}
		}
	}
	if cmd == cmdWriter || cmd == cmdAutowriter {
		var ok bool
		if r.write, ok = parseWriteRequest(cmd, r.o, r.usage, r.boot); !ok {
			return 2, true
		}
	}
	if cmd == cmdAutoreplacer {
		var err error
		if r.reps, err = parseReplaceSpecs(*r.o.rpReplace); err != nil {
			logbridge.FromZerolog(r.boot).Error("invalid replacement",
				logger.Err(err),
			)
			return 2, true
		}
		if len(r.reps) == 0 {
			logbridge.FromZerolog(r.boot).Error("autoreplacer needs something to write: --replace 'find=>write'")
			r.usage(cmd)
			return 2, true
		}
		if len(*r.o.rpFiles) == 0 {
			// A rule with no globs selects nothing, and writing nothing
			// silently is how a typo hides.
			logbridge.FromZerolog(r.boot).Error("autoreplacer needs files to look in: --files '**/*.gradle'")
			r.usage(cmd)
			return 2, true
		}
	}
	return 0, false
}

// runIf performs the `if` command, which reads no config file and starts no
// update check: a condition is about the environment or the filesystem, not
// about the repository it is standing in, and this is glue that may run dozens
// of times in one script, where a GitHub request per call and a notice on
// stdout would both be wrong.
//
// Two things can change that, and both are opt-in. An --in naming something a
// configuration defines (pkg:, space:, root) has to be looked up, and
// --changed asks about the repository itself, so either makes the phase defer
// and runConfigured performs the command once the file is loaded. A path or
// cwd is a folder the command line already spelled in full, and a file test is
// answered by the filesystem alone, so everything else still runs with nothing
// read. Asking about the repository costs finding out, and asking nothing
// still costs nothing.
func (r *runner) runIf() (int, bool) {
	if r.inv.cmd != cmdIf {
		return 0, false
	}
	lead, code := r.ifLeadCondition()
	if code != 0 {
		return code, true
	}
	branches, ok := parseBranches(lead, r.o, r.usage, r.boot)
	if !ok {
		return 2, true
	}
	in, ok := helperIn(r.o, r.boot)
	if !ok {
		return 2, true
	}
	r.ifBranches = branches
	r.ifIn = in
	if *r.o.ifChanged || (in != nil && in.IsDeferred()) {
		return 0, false
	}
	dir := r.resolveHelperDir()
	if in != nil {
		// Neither kind left needs the configuration, so no App is built to
		// resolve them: a path and cwd are answered by the command line alone.
		var err error
		if dir, err = app.PlainDir(*in, dir); err != nil {
			logbridge.FromZerolog(r.boot).Error("invalid --in",
				logger.Err(err),
			)
			return 1, true
		}
	}
	return r.runIfIn(dir), true
}

// ifLeadCondition validates the flags that can carry if's leading condition
// and builds it. Exactly one source may speak — the positional condition,
// --changed, --file or --dir — because two answers to "what does the first
// --then guard" would leave one of them silently ignored. The non-zero exit
// code reports a refusal, already logged.
//
// --changed and the file tests return a placeholder resolved false: the real
// answer takes a folder, or a whole configuration, that this phase does not
// have yet. The placeholder keeps the chain's shape, so the pairing checks
// still run before anything is read.
func (r *runner) ifLeadCondition() (app.Condition, int) {
	sources := 0
	for _, set := range []bool{r.inv.condSet, *r.o.ifChanged, r.fs.Changed("file"), r.fs.Changed("dir")} {
		if set {
			sources++
		}
	}
	if sources == 0 {
		logbridge.FromZerolog(r.boot).Error("if requires a condition: NAME, !NAME, NAME=value, NAME!=value, NAME~glob, NAME!~glob, --changed, or a file test (--file/-f, --dir/-d)")
		r.usage(cmdIf)
		return app.Condition{}, 2
	}
	if sources > 1 {
		logbridge.FromZerolog(r.boot).Error("if takes one leading condition; pick one of the positional condition, --changed, --file and --dir")
		r.usage(cmdIf)
		return app.Condition{}, 2
	}
	if !*r.o.ifChanged {
		// The window flags describe the --changed selection; beside any other
		// condition they would be silently ignored, which is how a gate that
		// never fires gets written.
		for _, name := range []string{"package", "space", "group", "since", "consumers"} {
			if r.fs.Changed(name) {
				if bridge := logbridge.FromZerolog(r.boot); bridge.IsEnabled(logger.LevelError) {
					bridge.Error(fmt.Sprintf("--%s narrows the --changed selection and means nothing without --changed", name))
				}
				r.usage(cmdIf)
				return app.Condition{}, 2
			}
		}
	}
	switch {
	case r.inv.condSet:
		c, err := app.ParseCondition(r.inv.cond)
		if err != nil {
			logbridge.FromZerolog(r.boot).Error("invalid condition",
				logger.Err(err),
			)
			return app.Condition{}, 2
		}
		return c, 0
	case *r.o.ifChanged:
		return app.ResolvedCondition("--changed", false), 0
	}
	path, wantDir, flag := *r.o.clFile, false, "--file"
	if r.fs.Changed("dir") {
		path, wantDir, flag = *r.o.ifDir, true, "--dir"
	}
	if path == "" {
		if bridge := logbridge.FromZerolog(r.boot); bridge.IsEnabled(logger.LevelError) {
			bridge.Error(fmt.Sprintf("%s names no path", flag))
		}
		r.usage(cmdIf)
		return app.Condition{}, 2
	}
	r.ifFile = &fileTest{path: path, wantDir: wantDir}
	return app.ResolvedCondition(flag+" "+path, false), 0
}

// runIfIn performs `if` in the resolved folder. Both callers reach the command
// through here, so the options it runs with are written once — including the
// file tests, which wait for this moment because dir is what a relative path
// resolves against.
func (r *runner) runIfIn(dir string) int {
	log := r.logger()
	if r.ifFile != nil {
		cond := app.FileCondition(dir, r.ifFile.path, r.ifFile.wantDir)
		r.ifBranches[0].Cond = cond
		if bridge := logbridge.FromZerolog(log); bridge.IsEnabled(logger.LevelDebug) {
			bridge.Debug("file condition evaluated",
				logger.Str("condition", cond.Spec),
				logger.Str("dir", dir),
				logger.Bool("held", cond.IsMatch(os.Getenv)),
			)
		}
	}
	ctx, stop := r.interrupts.interruptibleContext()
	defer stop()
	code, err := app.RunIf(ctx, app.IfOptions{
		Branches: r.ifBranches, Else: *r.o.ifElse, OnFailure: *r.o.onFailure,
		Lookup: os.Getenv, Dir: dir,
		Stdout: r.stdout, Stderr: r.stderr, Log: log,
	})
	if err != nil {
		return 1
	}
	return code
}

// runFor performs `dispat for` for the one shape that needs nothing read: a
// literal list, in a folder the command line already spelled in full. Every
// other source names something only a configuration can resolve — which
// packages exist, which of them changed — so the phase settles the usage
// questions, records what it parsed and defers, exactly as `if` does for
// --changed and a named --in. No path here starts an update check: a loop is
// glue, and glue in a script must not cost a GitHub request.
func (r *runner) runFor() (int, bool) {
	if r.inv.cmd != cmdFor {
		return 0, false
	}
	domain, code := r.forSource()
	if code != 0 {
		return code, true
	}
	in, ok := helperIn(r.o, r.boot)
	if !ok {
		return 2, true
	}
	r.forDomain, r.forIn = domain, in
	r.forOpts = app.ForOptions{
		Scripts: *r.o.forDo, KeepGoing: *r.o.forKeepGoing, RequireItems: *r.o.forRequire,
		OnFailure: *r.o.onFailure, Stdout: r.stdout, Stderr: r.stderr,
	}
	if domain != "" || (in != nil && in.IsDeferred()) {
		return 0, false
	}
	dir := r.resolveHelperDir()
	if in != nil {
		// Neither kind left needs the configuration, so no App is built to
		// resolve them: a path and cwd are answered by the command line alone.
		var err error
		if dir, err = app.PlainDir(*in, dir); err != nil {
			logbridge.FromZerolog(r.boot).Error("invalid --in",
				logger.Err(err),
			)
			return 1, true
		}
	}
	ctx, stop := r.interrupts.interruptibleContext()
	defer stop()
	return r.runForItems(ctx, dir, literalItems(r.inv.items), nil, r.logger()), true
}

// forSource validates the flags that can name a loop's list and reports which
// of them spoke, "" for a literal list. The non-zero exit code reports a
// refusal, already logged.
//
// Exactly one source may speak, because two lists would leave one of them
// silently unvisited. The one composition that is not two sources is the same
// one `if --changed` allows: under a window, -p/-s/-g narrow it rather than
// naming a list of their own, which is why they are counted only when no window
// flag is present.
func (r *runner) forSource() (app.ForDomain, int) {
	o := r.o
	if len(*o.forDo) == 0 {
		logbridge.FromZerolog(r.boot).Error("for needs at least one --do: the script each item runs")
		r.usage(cmdFor)
		return "", 2
	}
	if *o.ifChanged && *o.forUnchanged {
		logbridge.FromZerolog(r.boot).Error("--changed and --unchanged are the two halves of one window; pick one")
		r.usage(cmdFor)
		return "", 2
	}
	window := *o.ifChanged || *o.forUnchanged || r.fs.Changed("since")
	named := 0
	for _, terms := range [][]string{*o.pkgFilter, *o.spaceFilter, *o.groupFilter} {
		if len(terms) > 0 {
			named++
		}
	}
	if len(r.inv.items) > 0 && (window || named > 0) {
		logbridge.FromZerolog(r.boot).Error("for takes a list of items or a flag naming one, not both",
			logger.Strs("items", r.inv.items),
		)
		r.usage(cmdFor)
		return "", 2
	}
	if !window {
		if named > 1 {
			logbridge.FromZerolog(r.boot).Error("for iterates over one kind of thing; pick one of --package, --space and --group, or add --changed, --unchanged or --since, under which they narrow the window instead")
			r.usage(cmdFor)
			return "", 2
		}
		if *o.consumers {
			logbridge.FromZerolog(r.boot).Error("--consumers expands a changed window and means nothing without --changed, --unchanged or --since")
			r.usage(cmdFor)
			return "", 2
		}
	}
	switch {
	case *o.forUnchanged:
		return app.ForUnchanged, 0
	case window:
		// --changed, or a bare --since, which is how `dispat run` already spells
		// the same window.
		return app.ForChanged, 0
	case len(*o.pkgFilter) > 0:
		return app.ForPackages, 0
	case len(*o.spaceFilter) > 0:
		return app.ForSpaces, 0
	case len(*o.groupFilter) > 0:
		return app.ForGroups, 0
	}
	return "", 0 // the positional list, empty or not
}

// runForItems performs the loop over a resolved list. Both callers reach the
// command through here, so the options it runs with are written once.
func (r *runner) runForItems(ctx context.Context, dir string, items []app.ForItem,
	runner script.Runnerx, log zerolog.Logger) int {
	opts := r.forOpts
	opts.Items, opts.Dir, opts.Runner, opts.Log = items, dir, runner, log
	code, err := app.RunFor(ctx, opts)
	if err != nil {
		return 1
	}
	return code
}

// literalItems is the positional list as typed: words with nothing to describe
// them beyond themselves.
func literalItems(values []string) []app.ForItem {
	items := make([]app.ForItem, 0, len(values))
	for _, value := range values {
		items = append(items, app.ForItem{Value: value})
	}
	return items
}

// resolveHelperDir keeps a nested helper in its invocation folder. Inherited
// workspace context changes which configuration it reads, not where cwd is.
func (r *runner) resolveHelperDir() string {
	if r.o.nestedWorkspace {
		return "."
	}
	return *r.o.root
}

// prepareExec validates exec's flags and builds its options. The command
// itself needs the config, so it runs later; only its usage checks belong
// here, for the same reason every other command's do.
func (r *runner) prepareExec() (int, bool) {
	if r.inv.cmd != cmdExec {
		return 0, false
	}
	subj, ok := execSubject(r.o, r.boot)
	if !ok {
		return 2, true
	}
	from, ok := execScriptFrom(r.o, r.boot)
	if !ok {
		return 2, true
	}
	in, ok := helperIn(r.o, r.boot)
	if !ok {
		return 2, true
	}
	if !checkExecEnv(r.o, subj, r.usage, r.boot) {
		return 2, true
	}
	r.execOpts = app.ExecOptions{
		Script: r.inv.script, Subject: subj, ScriptFrom: from, In: in,
		Fallback: *r.o.execFallback, Env: *r.o.execEnv, OnFailure: *r.o.onFailure,
		Args: r.inv.args, Dir: r.resolveHelperDir(), Stdout: r.stdout, Stderr: r.stderr,
	}
	return 0, false
}

// runPreConfig performs the commands that read no config file: init, because
// it is what creates one; self-update, because it is about the binary rather
// than any repository it might be standing in; and the three manifest
// commands, which read nothing but the files named on the command line. The
// diagnostics command likewise avoids repository discovery, but may load the
// one configuration file the caller explicitly names.
func (r *runner) runPreConfig() (int, bool) {
	cmd := r.inv.cmd
	if cmd == cmdInit || cmd == cmdInstall || manifestCommand(cmd) {
		// These have no updateCheck option to consult, so the environment
		// variable is the whole of their opt-out. self-update is left out on
		// purpose: it reports the answer itself.
		*r.update = r.startUpdateCheck(orDefault(*r.o.logFormat, "pretty"), true)
	}
	switch {
	case cmd == cmdInit:
		return r.runInit(), true
	case cmd == cmdSelfUpdate:
		return r.runSelfUpdate(), true
	case cmd == cmdInstall:
		return r.runInstall(), true
	case cmd == cmdDiagnostics:
		return r.runDiagnostics(), true
	case cmd == cmdSemver:
		return r.runSemver(), true
	case manifestCommand(cmd):
		return r.runManifests(), true
	}
	return 0, false
}

// runDiagnostics validates the literal positional message without consulting
// Git, discovering a config, scanning manifests, running scripts or starting
// the update check. A config participates only when the caller explicitly
// named it; ResolveFile's explicit path rule makes a relative name relative to
// --root, and Load retains normal reference resolution and validation.
func (r *runner) runDiagnostics() int {
	requestedLevel := orDefault(*r.o.logLevel, "info")
	if requestedLevel != "trace" && requestedLevel != "debug" && requestedLevel != "info" &&
		requestedLevel != "warn" && requestedLevel != "error" {
		logbridge.FromZerolog(r.boot).Error("unknown --log-level value (want trace, debug, info, warn or error)",
			logger.Str("log-level", *r.o.logLevel),
		)
		return 2
	}
	if format := orDefault(*r.o.logFormat, "pretty"); format != "pretty" && format != "json" {
		logbridge.FromZerolog(r.boot).Error("unknown --log-format value (want pretty or json)",
			logger.Str("log-format", *r.o.logFormat),
		)
		return 2
	}
	cfg := &config.File{}
	format := orDefault(*r.o.logFormat, "pretty")
	level := requestedLevel
	if r.fs.Changed("config") {
		config.UseLogger(r.boot)
		var err error
		cfg, err = config.Load(config.ExplicitFile(*r.o.root, *r.o.cfgName), r.fs)
		if err != nil {
			logbridge.FromZerolog(r.boot).Error("invalid configuration",
				logger.Err(err),
			)
			return 1
		}
		format = cfg.LogFormat
		level = cfg.LogLevel
	}
	// Diagnostics are the requested output. Clamp only levels quieter than a
	// warning; trace and debug retain the validator's successful summary.
	if level == "error" {
		level = "warn"
	}
	log := newLogger(level, format, r.stdout)
	if err := app.New(app.Settings{Clock: r.scheduler, Root: *r.o.root, Config: cfg, Log: log}).ValidateCommitMessage([]byte(r.inv.diagnosticMessage)); err != nil {
		return 1
	}
	return 0
}

// runWorker performs `dispat choreographer`: it loads the node's configuration and
// serves until the process is signalled or the node goes idle.
//
// The configuration is loaded as a node's rather than as a release's, so a
// file holding an execution object and nothing else is a complete one. What
// a serving node needs from it is validated by the app, which reports every
// missing setting by name.
//
// Both ways of stopping exit 0. A release that was interrupted exits 1
// because it left work undone; a serving command that was asked to stop has
// done exactly what it was asked, and a CI job that starts a node beside a
// release must not fail because the node it started ended cleanly.
func (r *runner) runWorker(found config.ResolvedFile) int {
	cfg, err := config.LoadResolvedNode(found, r.fs)
	if err != nil {
		logConfigError(r.boot, err).Msg("invalid configuration")
		return 1
	}
	// A serving node says which node it is on every line it writes, before it
	// has decided whether it can serve at all: the refusals below are the
	// first thing an operator reads off a machine they have just configured,
	// and a refusal that does not name the node is a refusal they have to
	// guess the owner of.
	log := execution.ResolveSender(cfg.Execution, true, os.Environ()).
		Attach(newLogger(cfg.LogLevel, cfg.LogFormat, r.stdout))
	// The same refusal every other command gets, reached here because a
	// serving node never travels through dispatch: a process executing
	// somebody else's task may not start serving work of its own.
	if code, isRefused := r.refuseWorkerAuthority(log); isRefused {
		return code
	}
	ctx, stop := r.interrupts.interruptibleContext()
	defer stop()
	if err := app.New(app.Settings{Clock: r.scheduler, Root: found.Root, Config: cfg, Log: log}).ServeTasks(ctx, app.WorkerOptions{
		StateDir:    *r.o.workerStateDir,
		IdleTimeout: time.Duration(*r.o.workerIdleTimeout) * time.Second,
		Version:     selfupdate.Describe(Version).Version,
	}); err != nil {
		return 1
	}
	return 0
}

func (r *runner) runInit() int {
	name, err := app.InitConfig(*r.o.root, *r.o.initFormat)
	if err != nil {
		logbridge.FromZerolog(r.boot).Error("init failed",
			logger.Err(err),
		)
		return 1
	}
	fmt.Fprintf(r.stdout, "created %s\n", name)
	return 0
}

func (r *runner) runSelfUpdate() int {
	format := orDefault(*r.o.logFormat, "pretty")
	log := newLogger(orDefault(*r.o.logLevel, "info"), format, r.stdout)
	ctx, stop := r.interrupts.interruptibleContext()
	defer stop()
	src := updateSource(r.scheduler, r.o, r.fs)
	src.Prerelease = *r.o.suPrerelease
	src.Log = log
	pending, err := app.SelfUpdate(ctx, app.SelfUpdateOptions{
		Clock: r.scheduler,
		Build: selfupdate.Describe(Version), Source: src, Release: *r.o.suRelease,
		Check: *r.o.check, Force: *r.o.suForce, Rollback: *r.o.suRollback,
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		JSON: format == "json", Out: r.stdout, Log: log,
	})
	if err != nil {
		return 1
	}
	// --check exits 1 when the same invocation without it would change the
	// binary, which is the gate a CI job puts in front of an update.
	if *r.o.check && pending {
		return 1
	}
	return 0
}

// validateInstall is everything `dispat install`'s flags decide on their
// own, and where the repository is parsed: a mistyped URL is a usage mistake
// and belongs beside the others, before a single request is made.
func (r *runner) validateInstall() (int, bool) {
	if *r.o.suRollback {
		// A rollback restores what is already installed, so every flag that
		// chooses something to download contradicts it. --as and --bin-dir do
		// not: they are what says which tool is being restored.
		for _, name := range []string{"release", "prerelease", "force", "asset", "pipe", "tag-prefix"} {
			if r.fs.Changed(name) {
				if bridge := logbridge.FromZerolog(r.boot); bridge.IsEnabled(logger.LevelError) {
					bridge.Error(fmt.Sprintf(
						"--rollback restores the kept binary and downloads nothing, so --%s means nothing beside it", name))
				}
				r.usage(cmdInstall)
				return 2, true
			}
		}
		if r.inv.repository == "" && *r.o.instName == "" {
			// Neither says which tool to restore, and guessing is worse than
			// asking.
			logbridge.FromZerolog(r.boot).Error("--rollback needs to know which tool: name the repository, or name the file with --as")
			r.usage(cmdInstall)
			return 2, true
		}
	}
	for _, name := range []string{"owner", "repo"} {
		// The repository is the argument, so these two would be read and
		// then silently overwritten, which is how a flag that never fires
		// gets written into a script.
		if r.fs.Changed(name) {
			if bridge := logbridge.FromZerolog(r.boot); bridge.IsEnabled(logger.LevelError) {
				bridge.Error(fmt.Sprintf("install takes its repository as an argument, so --%s means nothing beside it", name))
			}
			r.usage(cmdInstall)
			return 2, true
		}
	}
	if err := install.ValidName(*r.o.instName); *r.o.instName != "" && err != nil {
		logbridge.FromZerolog(r.boot).Error("invalid --as",
			logger.Err(err),
		)
		r.usage(cmdInstall)
		return 2, true
	}
	if err := install.ValidatePattern(*r.o.instAsset); err != nil {
		logbridge.FromZerolog(r.boot).Error("invalid --asset",
			logger.Err(err),
		)
		r.usage(cmdInstall)
		return 2, true
	}
	if r.inv.repository == "" {
		if !*r.o.suRollback {
			logbridge.FromZerolog(r.boot).Error("install requires a repository: dispat install https://github.com/owner/repo")
			r.usage(cmdInstall)
			return 2, true
		}
		// A rollback with only --as: there is no repository to parse, and the
		// zero value carries no owner into anything that would use one.
		return 0, false
	}
	repo, err := install.ParseRepository(r.inv.repository)
	if err != nil {
		logbridge.FromZerolog(r.boot).Error("invalid repository",
			logger.Err(err),
		)
		r.usage(cmdInstall)
		return 2, true
	}
	r.repository = repo
	return 0, false
}

// runInstall performs `dispat install`. Its logger comes from the flags
// alone, like every other command that reaches no config file.
func (r *runner) runInstall() int {
	format := orDefault(*r.o.logFormat, "pretty")
	log := newLogger(orDefault(*r.o.logLevel, "info"), format, r.stdout)
	ctx, stop := r.interrupts.interruptibleContext()
	defer stop()

	src := updateSource(r.scheduler, r.o, r.fs)
	src.Owner, src.Repo = r.repository.Owner, r.repository.Repo
	// The repository's own host decides the endpoint unless --api-url named
	// one, which is what makes a GitHub Enterprise URL work with nothing else
	// typed.
	if !r.fs.Changed("api-url") {
		src.APIURL = r.repository.APIURL()
	}
	// The conventional GITHUB_TOKEN is only ever sent to github.com. Here the
	// host comes from an argument rather than from a flag the operator set on
	// purpose, so a repository URL naming any other host would otherwise be
	// enough to make dispat hand somebody's github.com credentials to it.
	// --token-env is how a token is sent to an endpoint deliberately.
	if src.APIURL != "" && !r.fs.Changed("token-env") {
		if src.Token != "" {
			if bridge := logbridge.FromZerolog(log); bridge.IsEnabled(logger.LevelDebug) {
				bridge.Debug("install: the endpoint is not github.com, so GITHUB_TOKEN is not sent; name one with --token-env",
					logger.Str("api", src.APIURL),
				)
			}
		}
		src.Token = ""
	}
	src.Command = install.Command
	src.TagPrefix = *r.o.instTagPrefix
	src.AnyTag = *r.o.instTagPrefix == ""
	src.Prerelease = *r.o.suPrerelease
	src.Log = log

	pending, err := app.Install(ctx, app.InstallOptions{
		Clock:      r.scheduler,
		Repository: r.repository, Source: src, Release: *r.o.suRelease,
		Asset: *r.o.instAsset, BinDir: *r.o.instBinDir, Name: *r.o.instName, Pipe: *r.o.instPipe,
		Check: *r.o.check, Force: *r.o.suForce, Rollback: *r.o.suRollback,
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		JSON: format == "json", Out: r.stdout, Err: r.stderr, Log: log,
	})
	if err != nil {
		return 1
	}
	// --check exits 1 when the same invocation without it would install
	// something, which is the gate a provisioning script puts in front of an
	// install it does not want to repeat.
	if *r.o.check && pending {
		return 1
	}
	return 0
}

// runManifests performs scanner, replacer and writer: the manifest libraries
// themselves, pointed at the files named on the command line. Their logger
// comes from the flags alone, since there is no config file behind them.
func (r *runner) runManifests() int {
	log := r.logger()
	ctx, stop := r.interrupts.interruptibleContext()
	defer stop()
	switch r.inv.cmd {
	case cmdScanner:
		if app.ScanManifests(ctx, app.ScanOptions{
			Root: *r.o.root, Dir: r.inv.dir, RootOnly: *r.o.scanRootOnly, Strict: *r.o.strict,
			VerifyUnlinked: *r.o.scVerifyUnlinked, VerifyLinked: *r.o.scVerifyLinked,
			ForbidRanges: *r.o.scForbidRange, RequireRanges: *r.o.scRequireRange,
			JSON: *r.o.logFormat == "json", Out: r.stdout, Log: log,
		}) != nil {
			return 1
		}
	case cmdReplacer:
		reps, err := parseReplaceSpecs(*r.o.rpReplace)
		if err != nil {
			logbridge.FromZerolog(r.boot).Error("invalid replacement",
				logger.Err(err),
			)
			return 2
		}
		if len(reps) == 0 {
			logbridge.FromZerolog(r.boot).Error("replacer needs something to write: --replace 'find=>write'")
			r.usage(r.inv.cmd)
			return 2
		}
		if app.ReplaceFiles(ctx, app.ReplaceOptions{
			Root: *r.o.root, Paths: r.inv.paths, Replacements: reps, Strict: *r.o.strict,
			JSON: *r.o.logFormat == "json", Out: r.stdout, Log: log,
		}) != nil {
			return 1
		}
	default:
		format := manifest.Format(*r.o.wrManifestFormat)
		if format != "" && format != manifest.FormatAqua {
			logbridge.FromZerolog(r.boot).Error("unknown --manifest-format value (want aqua)",
				logger.Str("format", string(format)),
			)
			return 2
		}
		if app.WriteManifests(ctx, app.WriteOptions{
			Root: *r.o.root, Paths: r.inv.paths, Version: r.write.version,
			Format: format,
			Build:  r.write.build,
			Edits:  r.write.edits, Links: r.write.links, DropLinks: r.write.dropLinks,
			Strict: *r.o.strict,
			JSON:   *r.o.logFormat == "json", Out: r.stdout, Log: log,
		}) != nil {
			return 1
		}
	}
	return 0
}

// runConfigured loads the configuration and performs everything that needs
// it: exec straight after the load, and every package-selecting command once
// the selection and the application are built.
func (r *runner) runConfigured() int {
	// An explicit --config is used as-is; the default falls back through the
	// known config file names: in --root first, then ascending its parents, so
	// the CLI works from inside a package folder with the config's own
	// directory as the effective monorepo root. `dispat init --format yaml`
	// and a plain `dispat status` compose without flags either way.
	// The loader's own events — every directory the ascent tried, every file a
	// $ref pulled in — go to the boot logger, which is the one that exists
	// while the configuration is still being found: the configured logger is
	// built from the file about to be read.
	config.UseLogger(r.boot)
	found, err := config.ResolveConfigFile(*r.o.root, *r.o.cfgName, r.fs.Changed("config"))
	if err != nil {
		if r.gitAuthoring && !r.fs.Changed("config") && errors.Is(err, configlib.ErrNoConfig) {
			return r.authorCommitWithoutConfig()
		}
		if r.isOfflineEstimate() && !r.fs.Changed("config") && errors.Is(err, configlib.ErrNoConfig) {
			return r.estimateWithoutConfig()
		}
		logbridge.FromZerolog(r.boot).Error("config file not found",
			logger.Err(err),
		)
		return 1
	}
	if r.inv.cmd == cmdMiner || r.inv.cmd == cmdMarketplace {
		cfg, err := config.LoadResolvedNode(found, r.fs)
		if err != nil {
			logConfigError(r.boot, err).Msg("invalid configuration")
			return 1
		}
		log := newLogger(cfg.LogLevel, cfg.LogFormat, r.stdout)
		if code, refused := r.refuseWorkerAuthority(log); refused {
			return code
		}
		if err := checkSonicNetwork(cfg, r.inv.cmd, r.sonicNetworkRequest()); err != nil {
			logbridge.FromZerolog(log).Error("marketplace command failed",
				logger.Err(err),
			)
			return 1
		}
		logSonicNetwork(log, cfg, r.inv.cmd)
		ctx, stop := r.interrupts.interruptibleContext()
		defer stop()
		if r.inv.cmd == cmdMiner && len(r.inv.args) == 1 {
			err = mining.Serve(ctx, cfg.Miner, log, sonic.MarketplaceFactory{})
		} else {
			err = runSonicCommand(ctx, sonicInvocation{args: r.inv.args, reward: *r.o.sonicReward}, cfg, log)
		}
		if err != nil {
			logbridge.FromZerolog(log).Error("marketplace command failed",
				logger.Err(err),
			)
			return 1
		}
		return 0
	}
	if r.inv.cmd == cmdChoreographer {
		// A serving node reads the node-startup settings of this file and
		// nothing else: it plans nothing, so it composes no workspace, needs
		// no package and needs no git repository at the root. It stops here
		// for that reason and not as an optimisation.
		return r.runWorker(found)
	}
	cfgPath, resolvedRoot := found.Path, found.Root
	cfg, err := config.LoadResolvedControl(found, r.fs, len(*r.o.configs) > 0)
	if err != nil {
		logConfigError(r.boot, err).Msg("invalid configuration")
		return 1
	}
	if err := r.checkRunSonicNetwork(cfg); err != nil {
		logbridge.FromZerolog(r.boot).Error("invalid configuration",
			logger.Err(err),
		)
		return 1
	}
	// Who this process is, now that the file has said so, and on everything
	// the command builds from here: the run logger below, and the loader's
	// own events, which are still being written while the workspace is
	// composed. A configuration that states no execution object answers the
	// zero sender, and both loggers stay exactly the loggers they were.
	sender := execution.ResolveSender(cfg.Execution, false, os.Environ())
	config.UseLogger(sender.Attach(r.boot))
	// Config imports add to the control file's list. They are intentionally
	// resolved later, from resolvedRoot, while paths authored in a config are
	// resolved from the declaring file.
	if !r.applyPolyrepoFlag(cfg) {
		return 2
	}
	standalone := cfg.IsLinked() && !cfg.Polyrepo
	pins, pinResolver, isRead := r.readEnclosingPins(resolvedRoot, cfgPath)
	if !isRead {
		return 1
	}
	// The interruptible context of everything below, opened here rather than
	// at each command because composition itself can wait: validating a live
	// pin reads again, for a few seconds, while the enclosing release is
	// between committing a source revision and publishing it, and that wait
	// has to stop when the operator does.
	ctx, stop := r.interrupts.interruptibleContext()
	defer stop()
	compose := config.ComposeWorkspaceWithPinResolver
	if r.inv.cmd == cmdCompute {
		// compute repairs the fleet, so it has to be able to read one that
		// does not compose: a missing link is the finding it acts on.
		compose = config.ComposeWorkspaceForRepair
	}
	var workspace *config.Workspace
	if r.isAuthoringCommit() {
		// Authoring a commit checks a message against this repository's own
		// parser settings and runs git commit here; nothing in it reads
		// another repository, so a fresh clone whose fleet links were never
		// initialized can still commit.
		if bridge := logbridge.FromZerolog(r.boot); bridge.IsEnabled(logger.LevelDebug) {
			bridge.Debug("authoring a commit reads no fleet; workspace composition skipped",
				logger.Str("root", resolvedRoot),
			)
		}
	} else if workspace, err = compose(ctx, cfg, cfgPath, resolvedRoot, *r.o.configs, pins, pinResolver); err != nil {
		logConfigError(r.boot, err).Msg("invalid polyrepo workspace")
		return 1
	}
	r.workspace = workspace
	if r.fs.Changed("quiet-parser") {
		// The config states the repository's habit; the flag states this
		// invocation's, in both directions: --quiet-parser=false brings the
		// parser's findings back for one run without editing the config.
		cfg.Parser.Quiet = *r.o.quietParser
		if workspace != nil {
			workspace.SetParserQuietOverride(*r.o.quietParser)
		}
	}
	log := sender.Attach(newLogger(cfg.LogLevel, cfg.LogFormat, r.stdout))
	command := configuredCommand{config: cfg, root: resolvedRoot, path: cfgPath, log: log}
	r.logConfiguration(command)
	logRunSonicNetwork(log, cfg, r.inv.cmd, r.sonicNetworkRequest())
	migrationLog := log
	if r.inv.cmd == cmdExec {
		migrationLog = sender.Attach(newLogger(cfg.LogLevel, cfg.LogFormat, r.stderr))
		r.execOpts.RuntimeLog = &migrationLog
	}
	if cfg.HasLegacyLimits {
		logbridge.FromZerolog(migrationLog).Warn("Unitless execution limits are deprecated. Add time or byte units such as 60s and 4GB.")
	}
	if standalone && !r.isAuthoringCommit() {
		// The escape hatch, said out loud: the fleet this repository belongs to
		// is not composed, so nothing outside it is planned, locked or recorded.
		logbridge.FromZerolog(log).Info("fleet links skipped by --polyrepo=false; releasing this repository alone",
			logger.Str("repository", cfg.Repository),
		)
	}
	logWorkspaceComposition(log, r.workspace)

	switch r.inv.cmd {
	case cmdExec:
		return r.runConfiguredExec(ctx, command)
	case cmdIf:
		return r.runConfiguredIf(ctx, command)
	case cmdFor:
		return r.runConfiguredFor(ctx, command)
	}

	// Now that the configuration has spoken, the check can start: a run that
	// switched it off must make no request at all, which means not making one
	// before the option has been read.
	*r.update = r.startUpdateCheck(cfg.LogFormat, cfg.IsUpdateCheckEnabled())

	return r.dispatch(ctx, command)
}

// isAuthoringCommit reports a `dispat commit` standing in for `git commit`,
// as opposed to the per-package release commit step.
func (r *runner) isAuthoringCommit() bool {
	return r.inv.cmd == cmdCommit && r.gitAuthoring
}

// sonicNetworkRequest is this invocation's --network.
func (r *runner) sonicNetworkRequest() sonicNetworkRequest {
	return sonicNetworkRequest{name: *r.o.sonicNetwork, isRequested: r.fs.Changed(config.NetworkFlag)}
}

// checkRunSonicNetwork refuses a release's or a run's --network that no named network answers. Other commands
// that load this configuration do not take the flag.
func (r *runner) checkRunSonicNetwork(cfg *config.File) error {
	if r.inv.cmd != cmdRelease && r.inv.cmd != cmdRun {
		return nil
	}
	return checkSonicNetwork(cfg, r.inv.cmd, r.sonicNetworkRequest())
}

// isOfflineEstimate reports a `dispat marketplace estimate`, which quotes a
// reward split from its arguments alone and so needs no project.
func (r *runner) isOfflineEstimate() bool {
	return r.inv.cmd == cmdMarketplace && len(r.inv.args) > sonicActionIndex && r.inv.args[sonicActionIndex] == sonicEstimateCommand
}

func (r *runner) estimateWithoutConfig() int {
	log := newLogger(orDefault(*r.o.logLevel, "info"), orDefault(*r.o.logFormat, "pretty"), r.stdout)
	if err := checkSonicNetwork(nil, r.inv.cmd, r.sonicNetworkRequest()); err != nil {
		logbridge.FromZerolog(log).Error("marketplace command failed",
			logger.Err(err),
		)
		return 1
	}
	if err := runSonic(context.Background(), r.inv.args, nil, log); err != nil {
		logbridge.FromZerolog(log).Error("marketplace command failed",
			logger.Err(err),
		)
		return 1
	}
	return 0
}

// authorCommitWithoutConfig is `dispat commit` standing in for `git commit`
// in a repository with no dispat configuration: the commit is authored under
// the default log settings and whatever --log-level and --log-format say.
func (r *runner) authorCommitWithoutConfig() int {
	root, rootErr := filepath.Abs(*r.o.root)
	if rootErr != nil {
		logbridge.FromZerolog(r.boot).Error("cannot resolve repository root",
			logger.Err(rootErr),
		)
		return 1
	}
	ctx, stop := r.interrupts.interruptibleContext()
	defer stop()
	log := newLogger(orDefault(*r.o.logLevel, "info"), orDefault(*r.o.logFormat, "pretty"), r.stdout)
	defaults := &config.File{LogLevel: orDefault(*r.o.logLevel, "info"), LogFormat: orDefault(*r.o.logFormat, "pretty")}
	if authorErr := app.New(app.Settings{Clock: r.scheduler, Root: root, Config: defaults, Log: log}).AuthorCommit(ctx, r.gitCommitArgs, r.stdout, r.stderr); authorErr != nil {
		logbridge.FromZerolog(log).Error("git commit failed",
			logger.Err(authorErr),
		)
		return 1
	}
	return 0
}

// applyPolyrepoFlag lets --polyrepo state this invocation's mode, and turns
// polyrepo mode on for config imports, which require it. It reports false,
// already logged, when --polyrepo=false contradicts an import.
func (r *runner) applyPolyrepoFlag(cfg *config.File) bool {
	if r.fs.Changed("polyrepo") {
		cfg.Polyrepo = *r.o.polyrepo
	}
	if len(cfg.Configs)+len(*r.o.configs) > 0 {
		if r.fs.Changed("polyrepo") && !*r.o.polyrepo {
			logbridge.FromZerolog(r.boot).Error("--polyrepo=false conflicts with config imports, which require polyrepo mode")
			return false
		}
		cfg.Polyrepo = true
	}
	return true
}

// readEnclosingPins reads the run-scoped pins and the live pin resolver an
// enclosing release hands a nested command; a command that is not nested gets
// neither. isRead is false, already logged, when either cannot be read.
func (r *runner) readEnclosingPins(root, cfgPath string) (pins map[string][]string, resolver *config.LivePins, isRead bool) {
	if !r.o.nestedWorkspace {
		return nil, nil, true
	}
	env := os.Environ()
	pins, err := workspaceenv.Pins(root, cfgPath, env)
	if err != nil {
		logbridge.FromZerolog(r.boot).Error("cannot read enclosing release outputs",
			logger.Err(err),
		)
		return nil, nil, false
	}
	live, liveErr := workspaceenv.OpenLivePins(root, cfgPath, env)
	if liveErr != nil {
		logbridge.FromZerolog(r.boot).Error("cannot validate enclosing live pin context",
			logger.Err(liveErr),
		)
		return nil, nil, false
	}
	if live != nil {
		resolver = config.NewLivePins(r.scheduler, live.Pins)
	}
	return pins, resolver, true
}

// dispatch runs the selected package-selecting command. The application does
// the work and logs its own findings; the controller only maps the outcome
// onto an exit code.
func (r *runner) dispatch(ctx context.Context, command configuredCommand) int {
	cfg, root, cfgPath, log := command.config, command.root, command.path, command.log
	// A process executing somebody else's task may not start a release or
	// write a release record of its own, however it was invoked. This is the
	// one point every such command passes.
	if code, isRefused := r.refuseWorkerAuthority(log); isRefused {
		return code
	}
	o := r.o
	// The one selection every package-selecting command shares. Dir is --root
	// as the user spelled it, where they stood, and not the resolved monorepo
	// root the ascent just found: the difference between the two is exactly
	// what narrows a command to the folder it was invoked from.
	sel := filter.Filter{Packages: *o.pkgFilter, Spaces: *o.spaceFilter, Groups: *o.groupFilter, Dir: *o.root}
	// The one window every sweeping command shares: that selection, the
	// revision the run counts changes from, and the downstream expansion.
	window := app.WindowOptions{Filter: sel, Since: *o.since, Consumers: *o.consumers}

	a := app.New(app.Settings{Clock: r.scheduler, Root: root, Config: cfg, Workspace: r.workspace, Log: log})
	if r.inv.cmd == cmdRelease || r.inv.cmd == cmdRun {
		concurrency, err := r.fs.GetIntSlice(planningConcurrencyFlagName)
		if err != nil {
			logbridge.FromZerolog(log).Error(invalidPlanningConcurrencyErrorText,
				logger.Err(err),
			)
			return invalidInvocationExitCode
		}
		a.SetPlanningConfigInvocation(app.PlanningConfigInvocation{
			Concurrency: concurrency, ConcurrencySet: r.fs.Changed(planningConcurrencyFlagName),
			LogLevel: *o.logLevel, LogLevelSet: r.fs.Changed(planningLogLevelFlagName),
			LogFormat: *o.logFormat, LogFormatSet: r.fs.Changed(planningLogFormatFlagName),
			Polyrepo: *o.polyrepo, PolyrepoSet: r.fs.Changed(planningPolyrepoFlagName),
			QuietParser: *o.quietParser, QuietParserSet: r.fs.Changed(planningQuietParserFlagName),
			Workers:         append([]string(nil), (*o.choreographers)...),
			ImportedConfigs: append([]string(nil), (*o.configs)...),
			Network:         *o.sonicNetwork, NetworkSet: r.fs.Changed(config.NetworkFlag),
		})
	}
	if r.isAuthoringCommit() {
		gitDir, err := filepath.Abs(*o.root)
		if err != nil {
			logbridge.FromZerolog(log).Error("cannot resolve git working directory",
				logger.Err(err),
			)
			return 1
		}
		if err := app.New(app.Settings{Clock: r.scheduler, Root: gitDir, Config: cfg, Log: log}).AuthorCommit(ctx, r.gitCommitArgs, r.stdout, r.stderr); err != nil {
			logbridge.FromZerolog(log).Error("git commit failed",
				logger.Err(err),
			)
			return 1
		}
		return 0
	}
	// The release's own options, shared by the command that performs it and
	// the command that shows it in advance.
	relOpts := app.ReleaseOptions{Filter: sel, Strict: *o.strict, RequireRelease: *o.requireRelease,
		DistributionMode: public.DistributionMode(*o.distributionMode), ReturnEndpoint: *o.returnEndpoint,
		ReturnListen: *o.returnListen}
	switch r.inv.cmd {
	case cmdRecover:
		return r.runRetirement(ctx, a, log)
	case cmdStatus:
		// A clean plan that releases nothing is exit 3, apart from exit 1's
		// real failures, so a pipeline can gate on --require-release without
		// reading a broken configuration as "nothing to release".
		if err := a.Status(ctx, relOpts); err != nil {
			if errors.Is(err, app.ErrNothingToRelease) {
				return 3
			}
			return 1
		}
	case cmdRun:
		if a.RunScript(ctx, r.inv.script, app.RunOptions{Runtime: *o.runtimeType, OnError: *o.onError, Window: window, Args: r.inv.args,
			DistributionMode: public.DistributionMode(*o.distributionMode), ReturnEndpoint: *o.returnEndpoint,
			ReturnListen: *o.returnListen}) != nil {
			return 1
		}
	case cmdPreview:
		res, err := a.Preview(ctx, app.PreviewOptions{
			Filter: sel, Changelog: *o.pvChangelog, GitHub: *o.pvGithub, Version: *o.version})
		if err != nil {
			return 1
		}
		switch {
		case res.Notes != "":
			fmt.Fprint(r.stdout, res.Notes)
		case res.Scope == "":
			fmt.Fprintln(r.stdout, "no pending changes")
		default:
			fmt.Fprintf(r.stdout, "no pending changes for %s\n", res.Scope)
		}
	case cmdChangelog, cmdAutoversion, cmdAutowriter, cmdAutoreplacer, cmdCommit, cmdGithub:
		return r.dispatchStep(ctx, a, cfg, window)
	case cmdTrigger:
		if a.Trigger(ctx, r.inv.event, r.inv.progress, r.inv.message) != nil {
			return 1
		}
	case cmdCompute:
		if *o.computeInit {
			if a.InitFleetLinks(ctx, cfgPath, r.stdout) != nil {
				return 1
			}
			return 0
		}
		compute := a.Compute
		if r.inv.computeDocker {
			compute = a.ComputeDocker
		}
		open, err := compute(ctx, cfgPath, app.ComputeOptions{
			Write:       *o.computeWrite,
			Topology:    *o.computeTopology,
			Interactive: *o.computeInteractive,
			Check:       *o.check,
			Filter:      sel,
			In:          os.Stdin,
			Out:         r.stdout,
		})
		if err != nil {
			return 1
		}
		if *o.check && open > 0 {
			return 1
		}
	default:
		// The same mapping as status, so the two commands sharing
		// --require-release cannot disagree about what its refusal means.
		if _, err := a.Release(ctx, relOpts); err != nil {
			if errors.Is(err, app.ErrNothingToRelease) {
				return 3
			}
			return 1
		}
	}
	return 0
}

// dispatchStep runs one of the step commands a release flow calls from its
// scripts, over the window every sweeping command shares.
func (r *runner) dispatchStep(ctx context.Context, a *app.App, cfg *config.File, window app.WindowOptions) int {
	o := r.o
	switch r.inv.cmd {
	case cmdChangelog:
		if a.Changelog(ctx, app.ChangelogOptions{Window: window, OnError: *o.onError,
			File: *o.clFile, FileTitle: *o.clFileTitle, DateFormat: *o.clDateFormat,
			ReleaseName: *o.releaseName, Authors: o.authorOptions(),
			IgnoreErrors: *o.ignoreErrors}) != nil {
			return 1
		}
	case cmdAutoversion:
		opts := app.AutoVersionOptions{Window: window, OnError: *o.onError,
			Range: *o.avRange, Match: *o.avMatch, Manifests: *o.avManifests,
			OnlyUpdated: *o.onlyUpdated, SyncLock: *o.avSyncLock, NoReplace: *o.avNoReplace}
		if r.fs.Changed("write-version") {
			opts.WriteVersion = o.avWriteVersion
		}
		if a.AutoVersion(ctx, opts) != nil {
			return 1
		}
	case cmdAutowriter:
		if a.AutoWriter(ctx, app.AutoWriterOptions{
			Window: window, OnError: *o.onError, Version: r.write.version,
			Edits: r.write.edits, Links: r.write.links, Manifests: *o.avManifests,
			SetLocal: *o.wrSetLocal, Range: *o.avRange,
			LinkLocal: *o.wrLinkLocal, UnlinkLocal: *o.wrUnlinkLocal,
			OnlyUpdated: *o.onlyUpdated, SyncLock: *o.avSyncLock, Strict: *o.strict,
			JSON: cfg.LogFormat == "json", Out: r.stdout,
		}) != nil {
			return 1
		}
	case cmdAutoreplacer:
		if a.AutoReplacer(ctx, app.AutoReplacerOptions{
			Window: window, OnError: *o.onError,
			Replacements: r.reps, Files: *o.rpFiles,
			OnlyUpdated: *o.onlyUpdated, Strict: *o.strict,
			JSON: cfg.LogFormat == "json", Out: r.stdout,
		}) != nil {
			return 1
		}
	case cmdCommit:
		if a.Commit(ctx, app.CommitOptions{Window: window, OnError: *o.onError,
			Tag: *o.commitTag, Push: *o.commitPush, Name: *o.commitName, Email: *o.commitEmail,
			Remote: *o.commitRemote, Message: *o.commitMessage, TagName: *o.commitTagName,
			NoForce: *o.commitNoForce,
			Include: *o.commitInclude}) != nil {
			return 1
		}
	case cmdGithub:
		ghOpts := app.GitHubOptions{Window: window, OnError: *o.onError,
			Owner: *o.ghOwner, Repo: *o.ghRepo,
			APIURL: *o.ghAPIURL, TokenEnv: *o.ghTokenEnv, Target: *o.ghTarget,
			ReleaseName: *o.releaseName, Authors: o.authorOptions(),
			IgnoreErrors: *o.ignoreErrors}
		// Only a flag actually passed overrides the configured policy: the
		// default of a bool flag says nothing about what the configuration
		// holds, and --draft=false has to be able to mean it.
		if r.fs.Changed("draft") {
			ghOpts.Draft = o.ghDraft
		}
		if a.GitHub(ctx, ghOpts) != nil {
			return 1
		}
	}
	return 0
}

// validateWorkerLinks is what the `--choreographer` values decide before any file is
// read: each is a node name alone or name=endpoint, and a process holding
// choreographer authority names none at all.
//
// The shape is a usage mistake, like every other malformed flag value, and
// the value is never echoed because it may be an endpoint. The
// authority is a refusal with its own code rather than a usage mistake: a
// task executes what its assignment authorized, and a build script that
// named a pool of its own would be a node dispatching work, which is exactly
// what a `choreographers` list in a choreographer's file is refused for. Everything else a
// link is held to (the name, the endpoint, the uniqueness, the secret) is
// the configuration's, and is asked where the entry file is read.
func (r *runner) validateWorkerLinks() (int, bool) {
	if len(*r.o.choreographers) == 0 {
		return 0, false
	}
	for _, value := range *r.o.choreographers {
		if _, err := config.ParseWorkerLink(value); err != nil {
			logbridge.FromZerolog(r.boot).Error("invalid --choreographer",
				logger.Err(err),
			)
			r.usage(r.inv.cmd)
			return 2, true
		}
	}
	if !execution.IsWorkerAuthority(os.Environ()) {
		return 0, false
	}
	logConfigError(r.boot, execution.NewDiagnostic(execution.CodeAuthority, execution.CategoryAuthority,
		"--%s names a node this invocation would dispatch to, and this process runs under choreographer authority: "+
			"a task executes what its assignment authorized and dispatches nothing", config.WorkerFlag)).
		Str("command", r.inv.cmd).Msg("refusing the command")
	return 1, true
}

// refuseWorkerAuthority refuses the commands a process holding choreographer
// authority may not run, before the command does anything at all.
//
// A choreographer's task runs real build scripts, and those scripts run dispat: that
// is the point of the helpers. What they may not do is start a second release
// or write this release's records from inside a task the release authorized,
// because either one would be a run competing with the run that assigned the
// work. The refusal is the command line's rather than the release path's so
// that it costs nothing to reach and covers every command word at once.
func (r *runner) refuseWorkerAuthority(log zerolog.Logger) (int, bool) {
	if !execution.IsWorkerAuthority(os.Environ()) || !isRefusedUnderWorkerAuthority(r.inv.cmd) {
		return 0, false
	}
	logConfigError(log, execution.NewDiagnostic(execution.CodeAuthority, execution.CategoryAuthority,
		"%s cannot run under choreographer authority: a task executes what its assignment authorized and records no release of its own",
		r.inv.cmd)).Str("command", r.inv.cmd).Msg("refusing the command")
	return 1, true
}

// isRefusedUnderWorkerAuthority reports the command words a task may not run.
//
// The refused list is the release itself, including the bare invocation that
// is one, and every command that writes a native release ref: a tag, a
// release commit, a GitHub release, a changelog entry, a version write, a
// computed configuration. Serving is refused for a reason of its own: a task
// that started a node serving the same mailbox would give one node two
// processes racing over what it has already answered. Everything else stays
// allowed, because a build script legitimately reads the plan, runs a
// declared script, branches on a condition and edits manifests, and a choreographer
// that could not do those could not run a build at all.
//
// Raising a webhook event is allowed, and is the one word that left this
// list. It writes no ref and starts no release: it reports what a script is
// doing, from the stage that is doing it. Refusing it would have made moving
// a build to a choreographer a change in what the repository's receivers hear, which
// is exactly what a placement decision must not be.
func isRefusedUnderWorkerAuthority(command string) bool {
	switch command {
	case cmdRelease, cmdCommit, cmdGithub, cmdChangelog, cmdAutoversion, cmdCompute, cmdChoreographer, cmdRecover, cmdMarketplace, cmdMiner:
		return true
	}
	return false
}

// sameDir reports whether two paths name the same folder, resolved through
// symlinks so a macOS /tmp and its /private twin compare equal.
func sameDir(a, b string) bool {
	canon := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			p = resolved
		}
		return p
	}
	return canon(a) == canon(b)
}

// configScale is how much configuration a loaded file turned out to hold: the
// package entries it names, the scripts it binds and the webhooks it notifies,
// counted across every level of the root file that may declare one.
//
// It exists for the debug line alone, and for one question that line has to be
// able to answer: whether the file dispat read is the file the operator meant.
// A run that finds no work looks the same whether the configuration is empty
// or the repository simply has nothing to release, and three numbers tell
// those apart at a glance.
type configScale struct {
	packageEntries int
	scripts        int
	webhooks       int
}

// configScaleOf counts one loaded configuration. In-folder files are not
// included: they are read during discovery, after this line is written, and a
// count that grew later would describe a configuration nobody had yet.
func configScaleOf(cfg *config.File) configScale {
	s := configScale{
		packageEntries: len(cfg.Packages),
		scripts:        len(cfg.Scripts),
		webhooks:       len(cfg.Webhooks),
	}
	for _, entry := range cfg.Packages {
		s.scripts += len(entry.Scripts)
		s.webhooks += len(entry.Webhooks)
	}
	for _, space := range cfg.Spaces {
		s.packageEntries += len(space.Packages)
		s.scripts += len(space.Scripts)
		s.webhooks += len(space.Webhooks)
		for _, entry := range space.Packages {
			s.scripts += len(entry.Scripts)
			s.webhooks += len(entry.Webhooks)
		}
	}
	return s
}
