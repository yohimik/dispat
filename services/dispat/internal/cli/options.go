package cli

import (
	"github.com/spf13/pflag"

	"github.com/yohimik/dispat/services/dispat/internal/app"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const settleFlagName = model.SettleKey

// options holds a pointer to every declared flag's value. Grouping them
// keeps Run about dispatch rather than about forty local variables, and it
// is the list the command table in usage.go names by flag name — the two
// together are the whole flag surface.
type options struct {
	// nestedWorkspace is set only when the enclosing script context restored
	// every workspace flag. Explicit invocation flags never inherit run pins.
	nestedWorkspace bool

	// global
	root, cfgName       *string
	configs             *[]string
	polyrepo            *bool
	envFiles            *[]string
	logLevel, logFormat *string
	quietParser         *bool
	version             *string
	showHelp            *bool

	// run
	onError, since, runtimeType, settle *string
	consumers, ignoreOrder              *bool

	// selection, shared by every package-selecting command
	pkgFilter, spaceFilter, groupFilter *[]string

	// init
	initFormat *string

	// miner and marketplace: the reward a juror pool or a juror position is measured for
	sonicReward *string
	// miner, marketplace, release and run: the entry of a named sonic block this invocation uses
	sonicNetwork *string

	retirementRunIDs *[]string

	// preview
	pvChangelog, pvGithub *bool

	// compute
	computeTopology                  *string
	computeWrite, computeInteractive *bool
	computeInit                      *bool

	// self-update
	suRelease                         *string
	suForce, suPrerelease, suRollback *bool

	// install, which shares --release, --prerelease, --force and --rollback
	// with self-update: the same four questions about the same kind of
	// release, asked of another repository.
	instAsset, instBinDir, instName, instPipe, instTagPrefix *string

	// check is compute's CI gate and self-update's "would this change
	// anything": one flag, because it answers the same question for both.
	check *bool

	// commit
	commitTag, commitPush, commitNoForce                                *bool
	commitName, commitEmail, commitRemote, commitMessage, commitTagName *string
	commitInclude                                                       *[]string

	// github
	ghOwner, ghRepo, ghAPIURL, ghTokenEnv, ghTarget *string
	ghDraft                                         *bool

	// changelog
	clFile, clFileTitle, clDateFormat *string

	// shared by the changelog and github step commands
	releaseName *string
	// the authors entry-format options, shared by the same two commands
	authors, authorsFormat, authorsCommits, authorsTitle *string
	authorsInclude, authorsExclude                       *[]string
	// whether a record the same two commands could not write fails them
	ignoreErrors *bool

	// autoversion and autowriter
	avRange, avManifests                    *string
	avMatch                                 *[]string
	avNoReplace, avWriteVersion, avSyncLock *bool
	onlyUpdated                             *bool

	// if
	ifThen, ifElif *[]string
	ifElse         *string
	ifChanged      *bool
	ifDir          *string

	// for, which shares --changed and the selection flags with if
	forDo                                  *[]string
	forKeepGoing, forUnchanged, forRequire *bool

	// exec
	execFor, execScriptFrom, execEnv *string
	execFallback                     *bool

	// shared by the two shell helpers
	onFailure *string
	helperIn  *string

	// scanner, writer, replacer
	scanRootOnly                           *bool
	scVerifyUnlinked, scVerifyLinked       *bool
	scForbidRange, scRequireRange          *[]string
	wrSetVersion, wrSetBuild               *string
	wrManifestFormat                       *string
	wrSet, wrLink                          *[]string
	wrSetLocal, wrLinkLocal, wrUnlinkLocal *bool
	wrDropLinks                            *bool
	rpReplace                              *[]string
	rpFiles                                *[]string
	strict                                 *bool

	// semver build
	semverPrerelease, semverBuildMetadata *string

	// release and status: the CI gate that turns an empty plan into a failure.
	requireRelease *bool

	// release, run and status: the choreographer links this invocation adds to the
	// entry configuration's own, for a machine a pipeline has just created.
	choreographers               *[]string
	distributionMode             *string
	returnEndpoint, returnListen *string

	// choreographer: where the node keeps what it may not lose, and how long it
	// serves with nothing to do.
	workerStateDir    *string
	workerIdleTimeout *int
}

// declareFlags declares every flag on fs and records the pointers. It is
// separate from Run so that the flag surface can be built — and checked
// against the command table — without running a command.
func declareFlags(fs *pflag.FlagSet) *options {
	o := &options{}
	o.declareGlobalFlags(fs)
	o.declareSelectionFlags(fs)
	o.declareSetupFlags(fs)
	o.declareInstallFlags(fs)
	o.declareCommitFlags(fs)
	o.declareGitHubFlags(fs)
	o.declareEntryFlags(fs)
	o.declareAutoVersionFlags(fs)
	o.declareHelperFlags(fs)
	o.declareManifestFlags(fs)
	o.declareSemverFlags(fs)
	o.declareSonicFlags(fs)
	o.declareReleaseFlags(fs)
	o.retirementRunIDs = fs.StringArray(retireRunFlag, nil, "recover retire-run: the original run ID from the retained checkout")
	o.declareHelpFlags(fs)
	return o
}

func (o *options) declareSonicFlags(fs *pflag.FlagSet) {
	o.sonicReward = fs.String("reward", "", "miner and marketplace pool, miner juror status: the gross reward the juror pool or the tickets are measured for, for example '10 S'")
	o.sonicNetwork = fs.String(config.NetworkFlag, "", "miner, marketplace, release and run: use this entry of the sonic block's networks instead of its configured network, for example testnet")
}

func (o *options) declareSemverFlags(fs *pflag.FlagSet) {
	o.semverPrerelease = fs.String("pre-release", "", "semver build: dot-separated prerelease identifiers")
	o.semverBuildMetadata = fs.String("build-metadata", "", "semver build: dot-separated build identifiers")
}

// declareGlobalFlags declares the global flags every command reads: the root,
// the configuration files, the environment files, the concurrency override and
// the logging overrides.
func (o *options) declareGlobalFlags(fs *pflag.FlagSet) {
	o.root = fs.String("root", ".", "repository root folder: the monorepo, the control repository or the linked fleet repository the command runs in")
	o.cfgName = fs.String("config", "dispat.json",
		"config file, a path relative to --root or an absolute path; when not set, the first of dispat.json, dispat.yaml, dispat.yml, dispat.toml that exists")
	o.configs = fs.StringArray("configs", nil,
		"import a repository-local config, relative to the control repository root (repeatable; imports imply --polyrepo)")
	o.polyrepo = fs.Bool("polyrepo", false,
		"control repository: treat its submodules as source repositories with their own histories and release records (--polyrepo=false keeps pointer history); in a linked fleet the links are followed without it, and --polyrepo=false releases this repository alone")
	o.envFiles = fs.StringArray("env-file", nil,
		"read environment variables from this file instead of ./.env (repeatable, later files win); variables the environment already sets are kept")
	fs.IntSlice("concurrency", nil, "override the configured concurrency: one value for both stages, or build,publish (e.g. 4,2); dispat run uses the build value")
	o.logLevel = fs.String("log-level", "", "override the configured logLevel (trace, debug, info, warn, error)")
	o.logFormat = fs.String("log-format", "", "override the configured logFormat (pretty, json)")
	o.quietParser = fs.Bool("quiet-parser", false,
		"hide the commit-message parser's diagnostics; --quiet-parser=false shows them again when parser.quiet is set")
}

// declareSelectionFlags declares the flags of `dispat run` and the package
// selection every package-selecting command shares.
func (o *options) declareSelectionFlags(fs *pflag.FlagSet) {
	o.settle = fs.String(settleFlagName, "", "override the script group rule (all, any or race)")
	o.runtimeType = fs.String("runtime", "", "override command runtime for run or exec (os or docker)")
	o.ignoreOrder = fs.Bool(ignoreOrderFlagName, false, ignoreOrderUsageText)
	o.onError = fs.String("on-error", app.OnErrorSkip,
		"what a failed package does to its dependents (skip or continue)")
	o.since = fs.String("since", "",
		"select the packages the commits since the git revision address (scopes first, changed files for scopeless commits; e.g. HEAD~1, origin/main, a tag; 'all' selects every package) instead of the release window")
	o.consumers = fs.Bool("consumers", false,
		"additionally run every package that transitively depends on a selected one, so downstream consumers are re-run with the change")
	o.pkgFilter = fs.StringSliceP("package", "p", nil,
		"narrow to the named packages (repeatable and comma-separated; '*' globs, so -p '*' is every package and -p '@acme/*' a prefix); without it, the package folder the command was invoked from")
	o.spaceFilter = fs.StringSliceP("space", "s", nil,
		"narrow to every package of the named spaces (repeatable, comma-separated, '*' globs); a standalone package belongs to no space, so --package is the only way to name one")
	o.groupFilter = fs.StringSliceP("group", "g", nil,
		"narrow to every package of the named versioning groups (repeatable, comma-separated, '*' globs); a group is a versionGroups entry or a space that versions as one, so it may cross spaces")
}

// computeInitFlagName is compute's flag that only initializes a linked
// fleet's links; compute's other flags are refused beside it.
const (
	computeInitFlagName       = "init"
	computeInitAloneErrorText = "--init only initializes the links of a linked fleet; it takes no other compute flag, no package selection and no docker action"
)

// computeFlagsBesideInit are the compute flags that change what compute
// suggests or writes, none of which --init does.
var computeFlagsBesideInit = append([]string{"write", "interactive", "check", "topology"}, selectionFlags...)

// isComputeInitCombined reports whether --init was given beside anything that
// would make compute do more than initialize links.
func (r *runner) isComputeInitCombined() bool {
	if r.inv.computeDocker {
		return true
	}
	for _, name := range computeFlagsBesideInit {
		if r.fs.Changed(name) {
			return true
		}
	}
	return false
}

// declareSetupFlags declares the flags of init, preview and compute, and
// --check, which compute, self-update and install share.
func (o *options) declareSetupFlags(fs *pflag.FlagSet) {
	o.initFormat = fs.String("format", "json",
		"config file format (json, yaml or toml)")
	o.pvChangelog = fs.Bool("changelog", false,
		"preview the changelog entry body (the default when neither --changelog nor --github is given)")
	o.pvGithub = fs.Bool("github", false,
		"preview the GitHub release body, under the github entry format; beside --changelog, both are printed")
	o.computeTopology = fs.String("topology", app.ComputeTopologyChain, "repository link topology for compute: chain extends existing paths into a chain and refuses branches; star links every repository to the entry")
	o.computeWrite = fs.Bool("write", false,
		"apply every suggestion to the config file")
	o.computeInteractive = fs.BoolP("interactive", "i", false,
		"confirm each suggestion before applying it")
	o.computeInit = fs.Bool(computeInitFlagName, false,
		"linked fleet: initialize every fleet link the entry reaches, nested links included, and check each out at its branch tip; nothing else is changed (run it after a clone, in CI too)")
	o.check = fs.Bool("check", false,
		"report only, changing nothing, and exit 1 when there is something to do: for compute, config suggestions; for self-update, a release it would install; for install, a file the destination does not already hold (CI gate)")
}

// declareInstallFlags declares the flags of self-update and of install, which
// asks the same questions of another repository's releases.
func (o *options) declareInstallFlags(fs *pflag.FlagSet) {
	o.suRelease = fs.String("release", "",
		"self-update and install: install exactly this version instead of the latest one, downgrades included")
	o.suForce = fs.Bool("force", false,
		"self-update: install the selected release even when it is not newer, which repairs a damaged binary and leaves a prerelease line; install: install it even when the destination already carries it")
	o.suPrerelease = fs.Bool("prerelease", false,
		"self-update and install: consider prereleases too; ordering still decides, so a released 1.1.0 still wins over 1.1.0-rc.1")
	o.suRollback = fs.Bool("rollback", false,
		"self-update and install: put the binary the last install replaced back, without downloading anything")
	o.instAsset = fs.String("asset", "",
		"install: which of the release's files to install, by name or glob; {os}, {arch}, {version}, {tag} and {name} are expanded (e.g. 'gh_{version}_{os}_{arch}.tar.gz'). A release carrying exactly one file needs none")
	o.instBinDir = fs.String("bin-dir", "",
		"install: the folder to install into; without it $DISPAT_BIN_DIR, then /usr/local/bin when it is writable, then ~/.local/bin")
	o.instName = fs.String("as", "",
		"install: what to call the installed tool; without it the repository's own name (--name is the commit committer)")
	o.instPipe = fs.String("pipe", "",
		"install: hand the verified file to this command's standard input instead of installing it, run in --bin-dir, which is how an archive is unpacked ('tar -xz') or a release's install script run ('sh'); $DISPAT_ASSET names the same file by path")
	o.instTagPrefix = fs.String("tag-prefix", "v",
		"install: what a release tag carries before its version; empty considers every tag whose whole name is a version")
}

// declareCommitFlags declares the flags of the commit step command.
func (o *options) declareCommitFlags(fs *pflag.FlagSet) {
	o.commitTag = fs.Bool("tag", false,
		"also create the annotated release tag at the resulting commit; an identical existing tag is skipped")
	o.commitPush = fs.Bool("push", false,
		"push the branch, and with --tag the tag(s)")
	o.commitNoForce = fs.Bool("no-force", false,
		"turn commit.force off: leave a tag the repository or the remote already carries as it is")
	o.commitName = fs.String("name", "",
		"override the commit.name committer identity")
	o.commitEmail = fs.String("email", "",
		"override the commit.email committer identity")
	o.commitRemote = fs.String("remote", "",
		"override the commit.remote push target")
	o.commitTagName = fs.String("tag-name", "",
		"name the annotated tag instead of computing it (pass $DISPAT_TAG from a release stage); one package only")
	o.commitMessage = fs.String("message-format", "",
		"override the commit.messageFormat template ({tags}, {packages})")
	o.commitInclude = fs.StringSlice("include", nil,
		"override the commit.include extra staged paths")
}

// declareGitHubFlags declares the flags of the github step command.
func (o *options) declareGitHubFlags(fs *pflag.FlagSet) {
	o.ghOwner = fs.String("owner", "",
		"override the github.owner repository owner")
	o.ghRepo = fs.String("repo", "",
		"override the github.repo repository name")
	o.ghAPIURL = fs.String("api-url", "",
		"override the github.apiUrl API endpoint (for GitHub Enterprise)")
	o.ghTokenEnv = fs.String("token-env", "",
		"override the github.tokenEnv variable the token is read from")
	o.ghTarget = fs.String("target", "",
		"create the tag at this commit or branch (target_commitish); only safe once the commit is on the remote")
	o.ghDraft = fs.Bool("draft", false,
		"override github.draft: create the release as a draft for a human to publish (--draft=false publishes it)")
}

// declareEntryFlags declares the flags of the changelog step command and the
// entry-format flags it shares with the github step command.
func (o *options) declareEntryFlags(fs *pflag.FlagSet) {
	o.clFile = fs.StringP("file", "f", "",
		"changelog: override the changelog.file name; if: the leading condition holds when this path exists and is a regular file")
	o.clFileTitle = fs.String("file-title", "",
		"override the changelog.fileTitle with this single line")
	o.clDateFormat = fs.String("date-format", "",
		"override the changelog.dateFormat entry date layout")
	o.releaseName = fs.String("release-name", "",
		"override the releaseName: the GitHub release's name, or the sub-header of a changelog entry ($VAR and ${VAR} are expanded)")
	o.authors = fs.String("authors", "",
		"override authors.placement, where the commit authors appear in the entry: off, inline (a \"(by ...)\" suffix per line), section (a list of its own) or both")
	o.authorsFormat = fs.String("authors-format", "",
		"override authors.format, how one author is written: fullname or username (the local part of the email)")
	o.authorsCommits = fs.String("authors-commits", "",
		"override authors.commits, which commits the authors section counts: ccme (the ones behind the entry's lines) or all (every commit in the window)")
	o.authorsInclude = fs.StringSlice("authors-include", nil,
		"override authors.include: only authors matching one of these case-insensitive globs are listed (matched against the full name, the username and the email)")
	o.authorsExclude = fs.StringSlice("authors-exclude", nil,
		"override authors.exclude: authors matching one of these globs are dropped, after --authors-include has been applied")
	o.authorsTitle = fs.String("authors-title", "",
		"override authors.title, the heading of the authors section")
	// On by default because these records follow a publication: a flow that
	// forgot the flag would otherwise report a published package as failed
	// and skip its consumers. A tag stays dispat commit's, and still fails.
	o.ignoreErrors = fs.Bool("ignore-errors", true,
		"changelog and github: exit 0 when a record could not be written, which is still logged as an error (E222) and named in the summary; --ignore-errors=false exits 1")
}

// declareAutoVersionFlags declares the flags of autoversion and autowriter.
func (o *options) declareAutoVersionFlags(fs *pflag.FlagSet) {
	o.avRange = fs.String("range", "",
		"override the autoVersion.range write policy")
	o.avMatch = fs.StringSlice("match", nil,
		"override the autoVersion.match range globs")
	o.avManifests = fs.String("manifests", "",
		"which of a package's manifests are rewritten: root (the ones in the package folder), all (every manifest under it) or, for autoversion alone, none; empty takes autoVersion.manifests")
	o.onlyUpdated = fs.Bool("only-updated", false,
		"rewrite only the declarations naming a package this run updates, leaving a range that had fallen behind a provider released earlier as it is")
	o.avNoReplace = fs.Bool("no-replace", false,
		"skip the autoVersion.replace rules for this invocation")
	o.avWriteVersion = fs.Bool("write-version", true,
		"override autoVersion.writeVersion")
	o.avSyncLock = fs.Bool("sync-lock", true,
		"run the space's syncLock scripts for changed packages")
}

// declareHelperFlags declares the flags of the shell helpers: if, for and
// exec, and the two they share.
func (o *options) declareHelperFlags(fs *pflag.FlagSet) {
	o.ifThen = fs.StringArray("then", nil,
		"the script a condition runs when it holds; repeatable, paired in order with the leading condition and each --elif")
	o.ifElif = fs.StringArray("elif", nil,
		"another condition, tried when every earlier one was false; repeatable, each needing its own --then")
	o.ifElse = fs.String("else", "",
		"the script to run when no condition held; without it, nothing matching runs nothing and exits 0")
	o.ifChanged = fs.Bool("changed", false,
		"the changed packages: the release window, or what --since addresses, expanded downstream by --consumers and then narrowed by --package/--space/--group; if: the leading condition holds when the selection is non-empty; for: iterate over it")
	o.ifDir = fs.StringP("dir", "d", "",
		"if: the leading condition holds when this path exists and is a folder; a relative path resolves where the chosen script runs, after --in")
	o.forDo = fs.StringArray("do", nil,
		"for: the script to run for each item; repeatable, run in order per item and stopping at the first one that fails")
	o.forKeepGoing = fs.Bool("keep-going", false,
		"for: run the remaining items after one fails; the exit code is still the first failure's")
	o.forUnchanged = fs.Bool("unchanged", false,
		"for: iterate over the packages the --changed window leaves out, narrowed by the same --since/--consumers/--package/--space/--group")
	o.forRequire = fs.Bool("require-items", false,
		"for: exit 1 when the iteration is empty, so a CI stage whose point is that the list held something fails instead of passing quietly")
	o.execFor = fs.String("for", "",
		"run the script of this level, in its environment: pkg:<name>, space:<name>, root or cwd (the package or space the invocation stands in); one exact name, no globs")
	o.execFallback = fs.Bool("fallback", false,
		"resolve the script name the way dispat run does, falling back from the package to its space to the top level, instead of the named level alone")
	o.execScriptFrom = fs.String("script-from", "",
		"take the script text from somewhere other than the subject: pkg:<name>, space:<name>, root or cwd; the environment still comes from the subject")
	o.execEnv = fs.String("env", app.EnvScopeStatic,
		"what the subject adds to the environment: static (its declared env), dispat (the DISPAT_* release variables, which computes a plan) or both")
	o.onFailure = fs.String("on-failure", "",
		"run this script when the chosen script fails, and exit with the failure script's code instead of the failed script's")
	o.helperIn = fs.String("in", "",
		"run the script in this folder: a path, or pkg:<name>, space:<name>, root or cwd; without it the script runs where the invocation stands (a folder actually called root or cwd is written ./root)")
}

// declareManifestFlags declares the flags of scanner, writer and the
// replacers, and --strict, which release and status share.
func (o *options) declareManifestFlags(fs *pflag.FlagSet) {
	o.scanRootOnly = fs.Bool("root-only", false,
		"read only the manifests sitting directly in the folder, without descending")
	o.scVerifyUnlinked = fs.Bool("verify-unlinked", false,
		"scanner: fail when any manifest still carries a local-link directive, exactly what --link-local can inject (a go.mod replace, a Cargo patch, a uv source, a pubspec override, an npm file: override)")
	o.scVerifyLinked = fs.Bool("verify-linked", false,
		"scanner: fail when no manifest in the selection carries a local-link directive, proving a link step actually landed")
	o.scForbidRange = fs.StringArray("forbid-range", nil,
		"scanner: fail for every declared dependency range matching this pattern, literal text with * as a wildcard (repeatable)")
	o.scRequireRange = fs.StringArray("require-range", nil,
		"scanner: fail when no declared dependency range matches this pattern; each pattern is asked on its own (repeatable)")
	o.wrSetVersion = fs.String("set-version", "",
		"rewrite each manifest's own version field to this version")
	o.wrManifestFormat = fs.String("manifest-format", "",
		"writer: parse arbitrary imported file names as this format (aqua)")
	o.wrSetBuild = fs.String("set-build", "",
		"writer: write each manifest's build counter (CFBundleVersion, android:versionCode, CURRENT_PROJECT_VERSION, Gradle versionCode, a pubspec version's + suffix, Unity's bundle version codes, Godot's version/code, an Unreal plugin's Version and Android StoreVersion)")
	o.wrSet = fs.StringArray("set", nil,
		"set one dependency's declared range, [kind:]name=range (repeatable)")
	o.wrLink = fs.StringArray("link", nil,
		"point a dependency at a local folder, name=path; an empty path removes the redirect (repeatable)")
	o.wrSetLocal = fs.Bool("set-local", false,
		"set every declared workspace dependency to its provider's version, spelled by --range; no name has to be typed")
	o.wrLinkLocal = fs.Bool("link-local", false,
		"point every declared workspace dependency at the provider's folder; remove them again with --unlink-local before publishing")
	o.wrUnlinkLocal = fs.Bool("unlink-local", false,
		"remove the local folder redirect from every declared workspace dependency")
	o.wrDropLinks = fs.Bool("drop-links", false,
		"writer: remove every local-link directive the named manifests carry, no names needed")
	o.rpReplace = fs.StringArray("replace", nil,
		"replace literal text in the named files, find=>write (repeatable, applied in order)")
	o.rpFiles = fs.StringArray("files", nil,
		"autoreplacer: which files of each covered package to rewrite, as globs relative to its folder (repeatable)")
	o.strict = fs.Bool("strict", false,
		"turn a tolerated finding into a failure: for release and status, a selection the plan cannot release as it stands (a package waiting for its providers, a split versioning group), refused before anything is published; for scanner, a manifest that failed to parse; for writer, an edit the manifest does not declare; for replacer, a replacement that matched nothing; for autowriter, an edit that matched no manifest anywhere")
}

// declareReleaseFlags declares the flags of release, run, status and
// choreographer: the release gate, peer links, mode and return channel.
func (o *options) declareReleaseFlags(fs *pflag.FlagSet) {
	o.requireRelease = fs.Bool("require-release", false,
		"release and status: exit 3 when the plan releases nothing, apart from exit 1's failures, so a CI stage whose point is that this run publishes something fails instead of passing quietly (a held, withheld or unselected package does not count)")
	o.choreographers = fs.StringArray(config.WorkerFlag, nil,
		linkedWorkerUsageText)
	o.distributionMode = fs.String(distributionModeFlagName, compiledDistributionModeName, distributionModeUsageText)
	o.returnEndpoint = fs.String(returnEndpointFlagName, returnAddressDefaultText, returnEndpointUsageText)
	o.returnListen = fs.String(returnListenFlagName, returnAddressDefaultText, returnListenUsageText)
	o.workerStateDir = fs.String("state-dir", "",
		"choreographer: the folder this node keeps its object cache and its record of answered work in; without it, dispat/worker under the user cache directory")
	o.workerIdleTimeout = fs.Int("idle-timeout", 0,
		"choreographer: stop after this many seconds with nothing claimed and nothing in flight (0 serves until the process is signalled)")
}

// declareHelpFlags declares --version and --help, declared last.
func (o *options) declareHelpFlags(fs *pflag.FlagSet) {
	// One flag with two readings, because --version already printed dispat's
	// own version on every command when preview came to need a release. Its
	// bare form is "latest", so `preview --version` needs no value.
	o.version = fs.String("version", "",
		"print the dispat version and exit; on preview, render the notes of this past `release` instead of the pending ones: a version of the selected package, its full tag, or latest (the bare form)")
	fs.Lookup("version").NoOptDefVal = app.LatestRelease
	// Declaring help is what makes it a flag rather than pflag's own
	// interception, which fires during Parse — before the command word has
	// been read — and is why help used to be the whole program's, whatever
	// command was asked for.
	o.showHelp = fs.BoolP("help", "h", false,
		"print help for the command and exit")
}

// authorOptions collects the six authors flags into the overlay the changelog
// and github step commands both take. They are one struct rather than six
// fields on each command's options because the two commands override exactly
// the same entry-format object, and splitting them would let the two drift.
func (o *options) authorOptions() app.AuthorOptions {
	return app.AuthorOptions{
		Placement: *o.authors,
		Format:    *o.authorsFormat,
		Commits:   *o.authorsCommits,
		Include:   *o.authorsInclude,
		Exclude:   *o.authorsExclude,
		Title:     *o.authorsTitle,
	}
}
