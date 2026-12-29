// Package cli is the command-line controller: it parses flags and commands,
// loads the configuration, builds the logger, and delegates the actual work
// to the app package, mapping its results onto process exit codes.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/spf13/pflag"
	"github.com/yohimik/kit/pkg/clock"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/pkg/writer"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/selfupdate"
	"github.com/yohimik/kit/pkg/logger"
)

const computeDockerAction = "docker"

// Commands accepted by Run.
const (
	cmdRelease     = "release"     // build and publish changed packages (default)
	cmdStatus      = "status"      // only print the graph and new versions
	cmdRun         = "run"         // run a script inside each changed package that has it
	cmdInit        = "init"        // write a starter config file; needs no config or git
	cmdPreview     = "preview"     // print one package's pending release notes
	cmdCompute     = "compute"     // derive the graph and the baselines from manifests
	cmdDiagnostics = "diagnostics" // diagnose one commit message, without repository discovery
	cmdRecover     = "recover"     // retire the retained locator of a stopped run
	cmdSemver      = "semver"      // parse or build one semantic version without a workspace
	// cmdChoreographer serves the tasks an orchestrator addressed to this node. It
	// is the one command that starts nothing and finishes nothing: it reads
	// the node-startup settings of the config file, so it needs neither
	// packages nor a git repository, and it never plans.
	cmdMiner         = "miner"
	cmdMarketplace   = "marketplace"
	cmdChoreographer = "choreographer"

	// The shell helpers, which run one script rather than sweeping a
	// selection: a condition picks the script for one, the configuration
	// names it for the other, and the third runs one script per item of a
	// list. All three propagate the script's own exit code.
	cmdIf   = "if"   // run one of several scripts, chosen by an env condition
	cmdFor  = "for"  // run a script once per item of a list
	cmdExec = "exec" // run one declared script here, for a named subject

	// The standalone step commands, exposing the release pipeline's native
	// steps to custom flows. Like every command word (and unlike --version),
	// each permanently shadows a run script of the same name: `dispat
	// changelog` is never `dispat run changelog`.
	cmdChangelog    = "changelog"    // write pending changelog entries now
	cmdAutoversion  = "autoversion"  // native manifest reconciliation, plus syncLock
	cmdAutowriter   = "autowriter"   // the writer's edits, over the whole selection
	cmdAutoreplacer = "autoreplacer" // literal replacements, over the whole selection
	cmdCommit       = "commit"       // per-package release commit (--tag, --push)
	cmdGithub       = "github"       // per-package GitHub release, published now
	cmdTrigger      = "trigger"      // raise a webhook event from inside a script

	// The manifest commands, exposing the pkg/scanner and pkg/writer
	// libraries directly. Like init, they need no config file and no git
	// repository: they only ever look at the files they are pointed at.
	cmdScanner  = "scanner"  // read what a folder's manifests declare
	cmdWriter   = "writer"   // edit manifests in place, format-preserving
	cmdReplacer = "replacer" // replace literal text in any file, no parsing

	// cmdSelfUpdate is about the binary rather than about any repository, so
	// like init and the manifest commands it needs no config and no git.
	cmdSelfUpdate = "self-update"
	// cmdInstall is self-update pointed at somebody else's releases: it
	// installs a tool from any GitHub repository, and needs no config and no
	// git for the same reason.
	cmdInstall = "install"
)

// manifestCommand reports the commands that need neither a config file nor a
// git repository: they read and write only the files named on the command
// line, which is what makes them usable on any checkout.
func manifestCommand(cmd string) bool {
	return cmd == cmdScanner || cmd == cmdWriter || cmd == cmdReplacer
}

// sweepCommand reports the commands that cover a set of packages and execute
// something in each of them, which is the group that reads --on-error, --since
// and --consumers.
func sweepCommand(cmd string) bool {
	switch cmd {
	case cmdRun, cmdAutowriter, cmdAutoreplacer, cmdChangelog, cmdAutoversion, cmdCommit, cmdGithub:
		return true
	}
	return false
}

// Version is the dispat version `--version` reports. Releases stamp it at
// build time from the release tag:
//
//	go build -ldflags "-X github.com/yohimik/dispat/services/dispat/internal/cli.Version=$DISPAT_VERSION"
//
// It is a flag, not a command, because a bare word after `dispat` is the run
// shorthand — a `version` command would shadow a run script named after the
// version stage.
//
// It is declared without an initialiser, and that is load-bearing rather than
// a style choice: TinyGo's -X applies only to a string variable declared with
// no value, and silently ignores the flag for one declared with a value, so a
// `var Version = "dev"` would leave every TinyGo build reporting a local build
// however it was stamped. Under gc the two spellings are the same binary:
// selfupdate.Describe reads the empty string and "dev" alike as the local
// build, and every reader goes through it.
var Version string

// versionLine is what --version reports: the version, and the platform the
// binary was built for. The platform is there because "dispat 1.4.0" alone
// does not say which of the release's binaries is running, and that is the
// first thing a bug report needs. A binary the Go toolchain installed says so
// in the same parenthesis, because that is what decides how it is updated.
//
// The version itself is the ldflags-injected value when a release build set
// one, otherwise the module version the toolchain stamped in (`go install
// .../services/dispat@v1.2.3` records v1.2.3 with no ldflags involved),
// otherwise the "dev" of a plain local build; see selfupdate.Describe.
func versionLine() string {
	build := selfupdate.Describe(Version)
	return "dispat " + build.Version + " (" + build.Platform(runtime.GOOS, runtime.GOARCH) + ")"
}

const (
	treasuryLinePrefix = "treasury wallet: "
	treasuryNone       = "none"
	treasuryNoneTinyGo = "none (a TinyGo build has no Sonic client)"
)

// isVerboseVersion is whether --version also names the build's treasury wallet: at log level debug or trace.
func isVerboseVersion(level string) bool {
	parsed, err := zerolog.ParseLevel(level)
	return err == nil && parsed <= zerolog.DebugLevel
}

// Run is the program entry point; it returns the process exit code.
//
// What it does itself is the housekeeping that belongs to the process rather
// than to any command: parse the flags, prune a stale self-update backup,
// bracket the background update check so its notice prints last. The command
// line's phases are runner's, in dispatch.go, each one running only once
// everything before it has agreed there is a command to run.
func Run(args []string, stdout, stderr io.Writer) int {
	var scheduler clock.Schedulerx = clock.System{}
	interrupts := &processInterrupts{}
	if os.Getenv("DISPAT_INTERNAL_COMMIT_VALIDATE") != "" {
		return runCommitMessageValidator(commitHook{scheduler: scheduler, interrupts: interrupts}, args, stderr)
	}
	args, gitCommitArgs, gitAuthoring, err := splitGitCommitArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "dispat: %v\n", err)
		return 2
	}
	args = joinPreviewVersion(args)
	fs := pflag.NewFlagSet("dispat", pflag.ContinueOnError)
	fs.SetOutput(stderr)
	o := declareFlags(fs)
	fs.Usage = func() { printUsage(stderr, fs) }
	if err := fs.Parse(args); err != nil {
		// pflag's ContinueOnError mode returns the error without printing it,
		// so an unrecognized flag would otherwise exit 2 in total silence.
		fmt.Fprintf(stderr, "dispat: %v\n\n", err)
		fs.Usage()
		return 2
	}
	if positional := fs.Args(); len(positional) > 0 && positional[0] == "worker" {
		log := newLogger(orDefault(*o.logLevel, "info"), orDefault(*o.logFormat, "pretty"), stderr)
		logbridge.FromZerolog(log).Error("dispat worker was removed; use dispat choreographer to serve tasks, or dispat run worker to run a script named worker")
		return 2
	}
	if err := applyNestedWorkspace(fs, o); err != nil {
		fmt.Fprintf(stderr, "dispat: invalid nested workspace context: %v\n", err)
		return 2
	}

	// Housekeeping, before anything else and on every invocation: the copy a
	// self-update kept is deleted once it is a week old. With no backup
	// present, which is every run outside that week, this is one stat.
	if exe, err := selfupdate.Executable(); err == nil {
		selfupdate.PruneBackup(exe, scheduler.Now())
	}

	// The update check runs beside the command and is read on the way out.
	// Deferred in this order so the notice prints before the context that
	// carries it is cancelled.
	checkCtx, endCheck := context.WithCancel(context.Background())
	defer endCheck()
	var update notice
	defer func() { update.print(scheduler, stdout) }()
	// Deferred after the notice so it runs first: a Ctrl-C while the notice
	// waits for the check ends the process the default way.
	defer interrupts.close()

	bootSink := newLogger(orDefault(*o.logLevel, "info"), orDefault(*o.logFormat, "pretty"), stderr)
	r := &runner{
		fs: fs, o: o, stdout: stdout, stderr: stderr,
		checkCtx: checkCtx, update: &update, interrupts: interrupts, scheduler: scheduler,
		// Pre-config refusals are reported with a bootstrap logger. The config
		// file's own log settings are not known yet, but the flags are parsed,
		// so --log-format and --log-level already speak: a CI pipeline reading
		// JSON must see the config-not-found error as JSON too. The stream
		// stays stderr — these are diagnostics, not command output.
		bootSink: bootSink,
		bootLog:  logbridge.FromZerolog(bootSink),
	}
	r.gitCommitArgs, r.gitAuthoring = gitCommitArgs, gitAuthoring

	// The environment files come before every phase below, because dispat's
	// own variables are in them too: the update check reads DISPAT_UPDATE_CHECK
	// while printing the version, and the release lock reads its switch long
	// before any script runs.
	// What it read is reported through the flag-built logger, since no config
	// file has been found yet to state a level: this is a startup event, and
	// --log-level is the only thing that can have an opinion about it. A
	// failure goes to the bootstrap logger, like every other pre-config
	// refusal.
	if err := loadEnvFiles(*o.envFiles, r.logger()); err != nil {
		r.bootLog.Error("cannot read an environment file",
			logger.Err(err),
		)
		return 1
	}

	// Before anything else: the version and the help must both answer without
	// a config file, and the help before the arity checks.
	if code, done := r.versionOrHelp(); done {
		return code
	}

	// Then, before the arity checks: a flag belonging to another command. Its
	// errors are the ones a mis-parsed flag hides behind, so naming the flag has
	// to come first.
	if code, done := r.refuseForeignFlags(); done {
		return code
	}

	inv, badArgs := parseInvocation(fs.Args(), fs.ArgsLenAtDash(), r.usage, r.bootSink)
	if badArgs {
		return 2
	}
	r.inv = inv

	for _, phase := range []func() (int, bool){
		r.validateFlags, // what the flags alone decide
		r.runIf,         // the environment, without a repository
		r.runFor,        // a literal list, without a repository
		r.prepareExec,   // exec's usage checks, before its config
		r.runPreConfig,  // init, self-update and the manifest commands
	} {
		if code, done := phase(); done {
			return code
		}
	}
	return r.runConfigured()
}

const (
	nestedWorkspaceRootEnv    = "DISPAT_INTERNAL_WORKSPACE_ROOT"
	nestedWorkspaceConfigEnv  = "DISPAT_INTERNAL_WORKSPACE_CONFIG"
	nestedWorkspaceImportsEnv = "DISPAT_INTERNAL_WORKSPACE_CONFIGS"
)

// applyNestedWorkspace restores the composed control invocation carried by an
// owner-aware script runner. Explicit global flags still win, which lets a
// nested command intentionally point at another workspace.
func applyNestedWorkspace(fs *pflag.FlagSet, o *options) error {
	root := os.Getenv(nestedWorkspaceRootEnv)
	configPath := os.Getenv(nestedWorkspaceConfigEnv)
	rawImports := os.Getenv(nestedWorkspaceImportsEnv)
	if root == "" || configPath == "" || rawImports == "" {
		return nil
	}
	if fs.Changed("root") || fs.Changed("config") || fs.Changed("configs") || fs.Changed("polyrepo") {
		return nil
	}
	var imports []string
	if err := json.Unmarshal([]byte(rawImports), &imports); err != nil {
		return err
	}
	*o.root = root
	*o.cfgName = configPath
	*o.configs = append((*o.configs)[:0], imports...)
	*o.polyrepo = true
	if err := fs.Set("polyrepo", "true"); err != nil {
		return err
	}
	o.nestedWorkspace = true
	return nil
}

// splitGitCommitArgs keeps Git's flag grammar out of pflag. A message source,
// editor request or amend request after the commit command selects authoring;
// the complete suffix is then Git's argv and is preserved byte-for-byte.
func splitGitCommitArgs(args []string) ([]string, []string, bool, error) {
	command := commandArgumentIndex(args, cmdCommit)
	if command < 0 {
		return args, nil, false, nil
	}
	suffix := args[command+1:]
	authoring := false
	for i := 0; i < len(suffix); i++ {
		arg := suffix[i]
		if arg == "--" {
			break
		}
		selects, takesValue := gitAuthorOption(arg)
		if selects {
			authoring = true
		}
		if takesValue && !strings.Contains(arg, "=") && i+1 < len(suffix) {
			i++
			continue
		}
		if dispatCommitOptionTakesValue(arg) && i+1 < len(suffix) {
			i++
		}
	}
	if !authoring {
		return args, nil, false, nil
	}
	if err := validateAuthoringPrefix(args[:command]); err != nil {
		return nil, nil, false, err
	}
	var gitArgs, globals []string
	for i := 0; i < len(suffix); i++ {
		arg := suffix[i]
		if arg == "--" {
			gitArgs = append(gitArgs, suffix[i:]...)
			break
		}
		_, gitValue := gitAuthorOption(arg)
		if gitValue {
			gitArgs = append(gitArgs, arg)
			if !strings.Contains(arg, "=") && i+1 < len(suffix) {
				gitArgs = append(gitArgs, suffix[i+1])
				i++
			}
			continue
		}
		if globalFlagTakesValue(arg) && i+1 < len(suffix) {
			globals = append(globals, arg, suffix[i+1])
			i++
			continue
		}
		if globalFlagInline(arg) {
			globals = append(globals, arg)
			continue
		}
		switch arg {
		case "--tag", "--push", "--no-force", "--tag-name", "--message-format", "--include",
			"--remote", "--on-error", "--since", "--consumers", "--package", "-p", "--space", "-s", "--group", "-g":
			return nil, nil, false, fmt.Errorf("release-step flag %s cannot be combined with an authoring commit", arg)
		}
		gitArgs = append(gitArgs, arg)
	}
	parsed := append([]string{}, args[:command+1]...)
	parsed = append(parsed, globals...)
	return parsed, gitArgs, true, nil
}

func validateAuthoringPrefix(prefix []string) error {
	fs := pflag.NewFlagSet("dispat-authoring-prefix", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	declareFlags(fs)
	if err := fs.Parse(prefix); err != nil {
		return err
	}
	allowed := make(map[string]bool, len(globalFlags)+len(updateCheckFlags))
	for _, name := range append(append([]string{}, globalFlags...), updateCheckFlags...) {
		allowed[name] = true
	}
	var invalid string
	fs.Visit(func(flag *pflag.Flag) {
		if invalid == "" && !allowed[flag.Name] {
			invalid = "--" + flag.Name
		}
	})
	if invalid != "" {
		return fmt.Errorf("release-step flag %s cannot be combined with an authoring commit", invalid)
	}
	return nil
}

func dispatCommitOptionTakesValue(arg string) bool {
	switch arg {
	case "--name", "--email", "--remote", "--tag-name", "--message-format", "--include",
		"--on-error", "--since", "--package", "-p", "--space", "-s", "--group", "-g":
		return true
	}
	return false
}

func gitAuthorOption(arg string) (selects, takesValue bool) {
	if strings.HasPrefix(arg, "--") {
		name := strings.TrimPrefix(strings.SplitN(arg, "=", 2)[0], "--")
		switch name {
		case "message", "file", "reuse-message", "reedit-message":
			return true, true
		case "edit", "amend":
			return true, false
		case "author", "date", "template", "cleanup", "trailer", "fixup", "squash", "pathspec-from-file":
			return false, true
		}
		return false, false
	}
	if len(arg) < 2 || arg[0] != '-' {
		return false, false
	}
	for i := 1; i < len(arg); i++ {
		switch arg[i] {
		case 'm', 'F', 'C', 'c':
			return true, i == len(arg)-1
		case 't':
			return selects, i == len(arg)-1
		case 'e':
			selects = true
		case 'S', 'u':
			return selects, false
		}
	}
	return selects, false
}

func globalFlagTakesValue(arg string) bool {
	switch arg {
	case "--root", "--config", "--configs", "--env-file", "--concurrency", "--log-level", "--log-format":
		return true
	}
	return false
}

func globalFlagInline(arg string) bool {
	for _, name := range []string{"--root=", "--config=", "--configs=", "--env-file=", "--concurrency=", "--log-level=", "--log-format=", "--quiet-parser=", "--polyrepo="} {
		if strings.HasPrefix(arg, name) {
			return true
		}
	}
	return arg == "--help" || arg == "--version" || arg == "--quiet-parser" || arg == "--polyrepo"
}

// joinPreviewVersion rewrites preview's `--version VALUE` as
// `--version=VALUE`. pflag gives a flag with a bare form its value only
// through "=", and a separate value would otherwise be read as a stray
// argument to a command that takes none.
func joinPreviewVersion(args []string) []string {
	at := commandArgumentIndex(args, cmdPreview)
	if at < 0 {
		return args
	}
	joined := append([]string{}, args[:at+1]...)
	for i := at + 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(joined, args[i:]...)
		}
		if arg == "--version" && i+1 < len(args) && args[i+1] != "" && !strings.HasPrefix(args[i+1], "-") {
			joined = append(joined, "--version="+args[i+1])
			i++
			continue
		}
		joined = append(joined, arg)
	}
	return joined
}

func commandArgumentIndex(args []string, wanted string) int {
	fs := pflag.NewFlagSet("dispat-command", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	declareFlags(fs)
	fs.SetInterspersed(false)
	if err := fs.Parse(args); err != nil {
		// The real parse reports the malformed prefix. Treating a token from
		// that prefix as a command here would be the dangerous alternative.
		return -1
	}
	rest := fs.Args()
	if len(rest) > 0 && rest[0] == wanted {
		return len(args) - len(rest)
	}
	return -1
}

// invocation is the parsed command line: which command runs and its
// positional arguments.
type invocation struct {
	cmd     string
	script  string // run and exec: the script name
	cond    string // if: the leading condition
	condSet bool   // if: a positional condition was given, even an empty one
	dir     string // scanner: the optional folder to scan
	// for: the literal items to iterate over, as typed. Empty is legal — an
	// empty list is an empty loop — so there is no "was one given" flag beside
	// it: whether a flag source spoke instead is the for phase's own check.
	items []string
	// install: the repository to install from, as it was typed. Parsed in
	// the flag phase, where every other usage mistake is caught.
	repository string
	paths      []string // writer and replacer: the files to edit
	args       []string // run and exec: what followed `--`, for the script
	// trigger: the raised event name, the progress value when the event is
	// progress, and the optional free-text message.
	event             string
	progress          *int
	message           string
	diagnosticMessage string // diagnostics: the commit message, preserved byte-for-byte
	computeDocker     bool
	semverAction      string
	semverValues      []string
}

// parseInvocation maps the positional arguments onto a command, validating
// each command's arity — all before any config is loaded, so a usage mistake
// costs nothing. bad reports an unusable command line (the usage exit, 2),
// already logged and, where it helps, followed by the usage text.
//
// dash is pflag's ArgsLenAtDash: -1 when no `--` was typed, otherwise the
// index in rest where the arguments after it begin. Only `run` and `exec`
// forward those to their script. Diagnostics uses them as literal input;
// other commands reject a nonempty suffix rather than silently ignoring it.
//
// Splitting on the dash before the arity checks is what lets both rules hold
// at once. The checks below still see positional arguments alone, so
// `dispat run lint core` remains the usage error it has always been — the
// selection is a flag — while `dispat run lint -- core` hands `core` to the
// script, because the operator said which one they meant.
func parseInvocation(rest []string, dash int, usage func(string), log zerolog.Logger) (inv invocation, bad bool) {
	inv = invocation{cmd: cmdRelease}
	var forwarded []string
	if dash >= 0 && dash <= len(rest) {
		forwarded, rest = rest[dash:], rest[:dash]
	}
	if len(rest) == 0 {
		if len(forwarded) > 0 {
			// `dispat -- something`: no command to forward to.
			logbridge.FromZerolog(log).Error("arguments after `--` need a command that forwards them: run or exec",
				logger.Strs("args", forwarded),
			)
			return inv, true
		}
		return inv, false
	}
	inv.cmd = rest[0]
	// Diagnostics takes one literal value rather than forwarding arguments.
	// `--` is still useful there when the message begins with a dash, so fold
	// its suffix back into the positional input before the general refusal.
	if inv.cmd == cmdDiagnostics && dash >= 0 {
		rest = append(rest, forwarded...)
		forwarded = nil
	}
	if len(forwarded) > 0 && !forwardsArgs(inv.cmd) {
		if bridge := logbridge.FromZerolog(log); bridge.IsEnabled(logger.LevelError) {
			bridge.Error(fmt.Sprintf("%s does not forward arguments; only run and exec pass what follows `--` to a script", inv.cmd),
				logger.Strs("args", forwarded),
			)
		}
		usage(commandWord(rest))
		return inv, true
	}
	inv.args = forwarded
	bad = inv.readPositionals(rest, usage, log)
	return inv, bad
}

// readPositionals checks the command's arity and records its positional
// arguments; rest starts with the command word. It reports whether the
// command line is unusable, already logged.
func (inv *invocation) readPositionals(rest []string, usage func(string), log zerolog.Logger) (bad bool) {
	switch inv.cmd {
	case cmdMiner, cmdMarketplace:
		inv.args = rest
	case cmdRelease, cmdStatus, cmdInit, cmdCompute, cmdSelfUpdate, cmdChoreographer:
		if inv.cmd == cmdCompute && len(rest) == 2 && rest[1] == computeDockerAction {
			inv.computeDocker = true
			return false
		}
		if len(rest) > 1 {
			logbridge.FromZerolog(log).Error("unexpected arguments",
				logger.Strs("args", rest[1:]),
			)
			return true
		}
	case cmdRecover:
		if len(rest) != 2 || rest[1] != retireRunAction {
			logbridge.FromZerolog(log).Error(retireRunUsageError)
			usage(inv.cmd)
			return true
		}
	case cmdDiagnostics:
		if len(rest) != 2 {
			logbridge.FromZerolog(log).Error("diagnostics requires exactly one commit-message argument")
			usage(inv.cmd)
			return true
		}
		inv.diagnosticMessage = rest[1]
	case cmdSemver:
		if len(rest) < 2 || (rest[1] == "parse" && len(rest) != 3) ||
			(rest[1] == "build" && len(rest) != 5) ||
			(rest[1] != "parse" && rest[1] != "build") {
			logbridge.FromZerolog(log).Error("semver takes parse <version> or build <major> <minor> <patch>")
			usage(inv.cmd)
			return true
		}
		inv.semverAction, inv.semverValues = rest[1], rest[2:]
	case cmdInstall:
		// One repository, or none: a rollback restores what is already
		// installed and has no releases to read, so it takes --as instead.
		if len(rest) > 2 {
			logbridge.FromZerolog(log).Error("install takes one repository: dispat install https://github.com/owner/repo",
				logger.Strs("args", rest[2:]),
			)
			usage(inv.cmd)
			return true
		}
		if len(rest) == 2 {
			inv.repository = rest[1]
		}
	case cmdRun:
		if len(rest) != 2 {
			logbridge.FromZerolog(log).Error("run requires exactly one argument: the script name (select packages with --package, --space or --group; pass arguments to the script after `--`)")
			usage(inv.cmd)
			return true
		}
		inv.script = rest[1]
	case cmdIf:
		// Zero arguments is legal here because the leading condition may come
		// from a flag instead (--changed, --file, --dir); whether one source
		// actually spoke is the if phase's own check.
		if len(rest) > 2 {
			logbridge.FromZerolog(log).Error("if takes at most one argument: the condition (or none, with --changed, --file or --dir)",
				logger.Strs("args", rest[2:]),
			)
			usage(inv.cmd)
			return true
		}
		if len(rest) == 2 {
			inv.cond, inv.condSet = rest[1], true
		}
	case cmdFor:
		// Any arity: the items are the list, and a list may be empty, because
		// the source may be a flag instead — or because an empty loop is what
		// the caller asked for. Which of the two it was is the for phase's check.
		inv.items = rest[1:]
	case cmdExec:
		if len(rest) != 2 {
			logbridge.FromZerolog(log).Error("exec requires exactly one argument: the script name (choose the subject with --for pkg:<name>, space:<name>, root or cwd; pass arguments to the script after `--`)")
			usage(inv.cmd)
			return true
		}
		inv.script = rest[1]
	case cmdPreview, cmdChangelog, cmdAutoversion, cmdAutowriter, cmdAutoreplacer, cmdCommit, cmdGithub:
		if len(rest) > 1 {
			if bridge := logbridge.FromZerolog(log); bridge.IsEnabled(logger.LevelError) {
				bridge.Error(fmt.Sprintf("%s takes no arguments (select packages with --package, --space or --group)", inv.cmd),
					logger.Strs("args", rest[1:]),
				)
			}
			usage(inv.cmd)
			return true
		}
	case cmdTrigger:
		return inv.readTrigger(rest, usage, log)
	case cmdScanner:
		if len(rest) > 2 {
			logbridge.FromZerolog(log).Error("scanner takes at most one argument: the folder to scan")
			usage(inv.cmd)
			return true
		}
		if len(rest) == 2 {
			inv.dir = rest[1] // no argument: scan --root itself
		}
	case cmdWriter:
		if len(rest) < 2 {
			logbridge.FromZerolog(log).Error("writer requires at least one manifest file to edit")
			usage(inv.cmd)
			return true
		}
		inv.paths = rest[1:]
	case cmdReplacer:
		if len(rest) < 2 {
			logbridge.FromZerolog(log).Error("replacer requires at least one file to edit")
			usage(inv.cmd)
			return true
		}
		inv.paths = rest[1:]
	default:
		// Not a command name: treat the word as a script, so `dispat lint` is
		// `dispat run lint`. A name nothing defines still fails cleanly
		// later, which also catches command typos.
		if len(rest) > 1 {
			logbridge.FromZerolog(log).Error("unexpected arguments",
				logger.Strs("args", rest[1:]),
			)
			usage(cmdRun) // the shorthand's own help, not the program's
			return true
		}
		inv.script, inv.cmd = inv.cmd, cmdRun
	}
	return false
}

// readTrigger reads `trigger <event> [message...]`, which raises
// script.<event>; `progress` is the one typed kind, whose first argument is
// its 0-100 value. It reports whether the command line is unusable.
func (inv *invocation) readTrigger(rest []string, usage func(string), log zerolog.Logger) (bad bool) {
	if len(rest) < 2 {
		logbridge.FromZerolog(log).Error("trigger requires an event: trigger <event> [message], or trigger progress <0-100> [message]")
		usage(inv.cmd)
		return true
	}
	word := rest[1]
	if !public.IsWebhookScriptWord(word) {
		logbridge.FromZerolog(log).Error("a triggered event is one word: a letter, then letters, digits, dashes or underscores",
			logger.Str("event", word),
		)
		usage(inv.cmd)
		return true
	}
	inv.event = public.WebhookScriptEvent(word)
	args := rest[2:]
	if word == "progress" {
		if len(rest) < 3 {
			logbridge.FromZerolog(log).Error("trigger progress requires its value: trigger progress <0-100> [message]")
			usage(inv.cmd)
			return true
		}
		pct, err := strconv.Atoi(rest[2])
		if err != nil || pct < 0 || pct > 100 {
			logbridge.FromZerolog(log).Error("trigger progress wants a whole number between 0 and 100",
				logger.Str("value", rest[2]),
			)
			usage(inv.cmd)
			return true
		}
		inv.progress = &pct
		args = rest[3:]
	}
	inv.message = strings.Join(args, " ")
	return false
}

// forwardsArgs reports whether a command word passes what follows `--` to the
// script it runs.
//
// Only the two commands whose whole job is running one named script do: `run`
// (in both spellings, so an unknown word — the run shorthand — counts) and
// `exec`. `if` is deliberately not among them: its branches are shell text the
// operator already writes in full, so there is nothing a forwarded argument
// would reach that the branch could not say itself. Neither are the release
// commands, where an argument typed at the terminal has no business entering a
// pipeline whose record is a tag.
func forwardsArgs(cmd string) bool {
	if _, known := lookupCommand(cmd); !known {
		return true // the run shorthand: `dispat lint -- --fix`
	}
	return cmd == cmdRun || cmd == cmdExec
}

// commandWord answers which command's help an invocation is asking for,
// without validating anything: the command word when the first argument is
// one, cmdRun when it is the run shorthand, and "" when there is no
// positional argument at all, which is a request for the program help.
func commandWord(rest []string) string {
	if len(rest) == 0 {
		return ""
	}
	if _, ok := lookupCommand(rest[0]); ok {
		return rest[0]
	}
	return cmdRun
}

// validManifestScope reports whether the --manifests value is one the command
// accepts. Both commands that read the flag take "root" and "all"; only
// auto-versioning takes "none", because switching the parsing strategy off is
// how a space asks for its replace rules alone, and a command whose whole job
// is writing manifests has no such reading.
func validManifestScope(value string, allowNone bool) bool {
	switch value {
	case "", "root", "all":
		return true
	case "none":
		return allowNone
	}
	return false
}

// manifestScopeHint is the refusal, spelling out the scopes that command has.
func manifestScopeHint(allowNone bool) string {
	if allowNone {
		return "unknown --manifests value (want root, all or none)"
	}
	return "unknown --manifests value (want root or all)"
}

// writeRequest is the parsed --set-version/--set/--link trio, which
// `dispat writer` and `dispat autowriter` spell the same way and differ over
// only in which files they apply it to.
type writeRequest struct {
	version   string
	build     string
	edits     []writer.Edit
	links     []writer.Link
	dropLinks bool
}

// parseWriteRequest reads the three flags into one request. A malformed spec
// and a request with nothing in it are both usage mistakes, reported here and
// answered with false.
//
// `dispat autowriter` can also derive its edits from the manifests, and an
// invocation asking for that has plenty to write without naming a single
// dependency, so the empty check lets those through.
func parseWriteRequest(cmd string, o *options, usage func(string), log zerolog.Logger) (writeRequest, bool) {
	edits, links, err := parseEditSpecs(*o.wrSet, *o.wrLink)
	if err != nil {
		logbridge.FromZerolog(log).Error("invalid edit",
			logger.Err(err),
		)
		return writeRequest{}, false
	}
	derived := cmd == cmdAutowriter && (*o.wrSetLocal || *o.wrLinkLocal || *o.wrUnlinkLocal)
	drop := cmd == cmdWriter && *o.wrDropLinks
	build := ""
	if cmd == cmdWriter {
		build = *o.wrSetBuild
	}
	if *o.wrSetVersion == "" && build == "" && len(edits) == 0 && len(links) == 0 && !derived && !drop {
		if bridge := logbridge.FromZerolog(log); bridge.IsEnabled(logger.LevelError) {
			bridge.Error(fmt.Sprintf("%s needs something to write: --set-version, --set or --link", cmd))
		}
		usage(cmd)
		return writeRequest{}, false
	}
	return writeRequest{version: *o.wrSetVersion, build: build, edits: edits, links: links, dropLinks: drop}, true
}

// orDefault answers with fallback when the flag was left at its empty
// "take it from the config" default and there is no config to take it from.
func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// loggerTimeFormatOnce sets zerolog's global time format once, where the
// logger is built: JSON log lines carry RFC 3339 timestamps with sub-second
// digits, because a run's coordination steps are milliseconds apart and
// whole seconds cannot order or time them. Once, because the format is read
// by every logger of the process and a later write would race with them.
var loggerTimeFormatOnce sync.Once

// newLogger builds the run logger at the configured level. Format "pretty"
// renders human-friendly console output; "json" emits machine-readable lines
// for CI pipelines.
func newLogger(level, format string, out io.Writer) zerolog.Logger {
	loggerTimeFormatOnce.Do(func() { zerolog.TimeFieldFormat = time.RFC3339Nano })
	lvl, err := zerolog.ParseLevel(level)
	if err != nil { // config validation makes this unreachable
		lvl = zerolog.InfoLevel
	}
	if format == "pretty" {
		out = zerolog.ConsoleWriter{Out: out, TimeFormat: "15:04:05"}
	}
	return zerolog.New(out).Level(lvl).With().Timestamp().Logger()
}
