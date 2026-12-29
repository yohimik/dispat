import {DemoScene} from '@site/src/components/DemoScene';

# Architecture

Start here when you are working on dispat's source or tracing a release decision. The page follows a run from command
parsing through planning, execution, and recording.

- Use the [module map](#module-map) to find the code responsible for a feature.
- Read [planning](#planning) for release windows, propagation, and shared versions.
- Read [graph algorithms](#graph-algorithms) for task ordering and concurrency.
- Read [failure semantics](#failure-semantics) before changing error handling or recovery.
- See [testing](#testing) for where to add and run tests.

References like `§N.N` point into the separately versioned CCME specification, located at
[`specs/ccme-spec/SPEC.md`](https://github.com/yohimik/dispat/blob/main/specs/ccme-spec/SPEC.md). The specification document is licensed under
GPL-3.0-or-later. Quotations or adaptations of its text retain those terms.
This page is licensed under GPL-3.0-or-later. Source files that reference the GPL specification carry the same
license in their SPDX notices. The CCME parser and other source files without GPL material or substantive references
remain MIT. Official release binaries have a separate MIT grant; see the
[license policy](https://github.com/yohimik/dispat/blob/main/LICENSE).

## Runtime steps

Steps 1 and 2 run in the command-line controller, located in `internal/cli` behind the thin `main.go` of the dispat
binary. Everything from discovery onward runs in the `app` package's `Status` (steps 3 to 6) and `Release` (all steps).
You can call these same operations without a command line.

The `Release` function brackets planning and execution with the [release lock](../reference/releasing/release-lock.md).
After checking the Git repository and execution role, it pushes an annotated `dispat-release-lock` tag unforced to
`commit.remote` before planning. In a composed workspace it acquires every participating repository's lock before
planning. Normal cleanup deletes the owned locks from the remotes and clones under a detached context, so an interrupt
can still give them back. An authorized worker publication whose outcome cannot be established may instead retain its
repository's lock for operator recovery. If lock acquisition fails, the release stops before planning. Set
`unsafeDisableLock: true` in the config or `DISPAT_UNSAFE_DISABLE_LOCK=true` in the environment to skip the lock in a
local release; a distributed run refuses that bypass. The tag name is reserved in `internal/gitx`, so no tag format can
read it back as a release tag.

1. Parse the command line using pflag and dispatch one of the commands in the [CLI reference](../cli/README.md). An
   unknown command word acts as shorthand for `run`, like `dispat lint`.

   dispat reads your environment files (`./.env` or the file `--env-file` names) into the process environment before
   the phases start. It adds only what the environment does not already define. This happens first because dispat's own
   variables live there, including the update check's switch and the GitHub token.

   The controller runs its work in phases ordered by how much each needs to know. It refuses what the flags alone can
   refuse first, so a usage mistake never costs you a configuration error. Commands that read no config file run next,
   then the config loads, and finally everything that needs it runs. The commands that answer before loading any config
   are `init`, `self-update`, `install`, and the three manifest commands (`scanner`, `writer`, `replacer`). The `if`
   command joins them because a condition checks the environment rather than the repository.

   Run `init` to write a starter config and exit before anything else. It refuses a `--root` that is not a git
   repository root. The `run` command computes the plan and stops. It runs the script inside each changed package that
   has one over the dependency graph, using the build concurrency budget. dispat looks up the script in the package's
   `scripts`, then its space's, then the file's. The `--on-error` flag decides whether a failure skips the failed
   package's dependents.

   The shared `internal/filter` resolver decides which packages this covers in three steps. First it finds a window:
   the release window, what `--since <rev>` addresses (scopes first, then changed files for scopeless units per §6.2),
   or every package for `--since all`. Next, the `--package` / `--space` / `--group` terms narrow this window. The
   invocation folder stands in for any terms you did not type. Finally, `--consumers` expands the result downstream.

   Nothing below step 6 applies to the `run` command. The `preview` command computes the plan quietly with diagnostics
   but no graph. It prints the pending release notes for every pending package in publish order under the same filter,
   then stops. The `scanner` and `writer` commands also answer before any config loads. They expose the `pkg/scanner`
   and `pkg/writer` libraries directly (see [Manifest tools](../editing/manifests.md)). They read nothing but the paths
   named on the command line, making a monorepo root, a plan, and a git history beside the point.
2. Resolve the config file in `--root` or by ascending its parent directories. The config's own directory becomes the
   effective monorepo root. A folder's `.dispatexclude` chooses between candidate names. A file declaring `spaces` ends
   the ascent. A file declaring only `packages` yields to a root above claiming its folder as a space. This tells a
   space folder's file apart from a monorepo of standalone packages. A file declaring neither is a package's in-folder
   override and does not end the ascent.

   dispat parses the file using its own format's parser, so every key keeps the case you wrote it in. It replaces each
   `$ref` with the file it names relative to the file that wrote it, and refuses cycles with the chain. A copy of the
   result carries the flag bindings, and dispat's own decoder reads that copy into the model and validates it, folding
   a key to find the field it names, refusing any key the model has no field for, and refusing two keys of one object
   that differ only by case. Nothing is renamed on the way, so a map key reaches the model as its author wrote it.

   In source-history mode, workspace composition validates each initialized source head against its control gitlink and
   retains that exact commit as the plan's initial pin boundary. The later history load cannot silently replace it with
   a head that moved between composition and planning.
3. Discover packages across every direct sub-folder of each space path not excluded by the space's `.dispatexclude`.
   Package names must be unique across spaces, case included, because every name in dispat is matched
   case-insensitively. Discovery includes every standalone `packages` entry with a `path`.
   Per-package configuration resolves here through a seven-layer ladder. It reads the root file's own defaults, the
   space, the space folder's config file, then the top-level `packages` entry. It continues through the space's
   `packages` entry, the space file's `packages` entry, and the package folder's own file.

   Each configured package gets a derived space value carrying the merged configuration. A standalone package becomes a
   single-package space of its own. Everything downstream reads per-package behaviour without knowing these layers
   exist. dispat collects dependency declarations from every source (the root object, the entries, the in-folder files)
   into one merged list.
4. Build the dependency graph from the merged relations. dispat topologically sorts this graph. Cycles abort the run
   and print the named members.
5. Build the plan by resolving baselines, computing pending windows, and parsing their union. dispat applies
   corrections, cancellations, and holds before computing direct bumps. It runs the three propagation phases, then
   computes versions. Corrections rewrite the parsed stream in place. Every phase after them reads a stream it cannot
   distinguish from one authored that way. Every versioning group is versioned as one. This applies whether it is a
   space with its own shared mode or a declared `versionGroups` entry its members joined.
6. Print the diagnostics, then narrow the plan to your `--package` / `--space` / `--group` selection. The `plan.Narrow`
   function deselects every unselected releasing package. It withholds a selected package whose provider is releasing
   but unselected for the next run as `W230`. It reports a versioning group split by the selection as `W231`. dispat
   then prints the full graph with `old -> new` versions and channel transitions in publish order. It marks the
   deselected packages as such.

   Pass `--strict` to refuse a selection carrying either finding. This refusal happens after printing the graph and
   before any release work. The `status` command stops here.
7. Refuse to release when the plan has a repository-scoped error. dispat also refuses any error at all under
   `commitErrors: "error"`.
8. Verify remote and API access up front when `commit.push` or GitHub releases are enabled. dispat runs `git ls-remote`
   and `GET /repos/{owner}/{repo}` to fail fast before any release work starts. Set `commit.verify: false` to skip the
   git check.
9. Run the gating run-level `beforeAll` hooks. A failure here aborts the run before any release work begins. In
   source-history mode, revalidate every participating repository after all control and imported hooks finish. A
   relevant head, release-tag, or pin change is `E330` before the first package task.
10. Execute the task graph with per-stage concurrency budgets. This runs, per *releasing* package and excluding held
    packages, the stages of its package graph (CCME §13.11): a sign stage first for a package whose space configures
    one, a version stage for a package that picks up a provider's version or auto-versions, the build every package
    has, and the test, the stages the flow defines and the publish where the flow configures them, in the order the
    flow's constraints, the default chain and the engine's own edges resolve to. The version stage runs
    under the name its configuration gave it, `version` or `propagate`. The space's gating hooks bracket each stage
    (`beforeAll`, `beforeSign`/`postSign`, `beforeVersion`/`postVersion`, `beforeBuild`/`postBuild`,
    `beforeTest`/`postTest`, `before<Name>`/`post<Name>` for a defined stage, `beforePublish`). A space's `flow.login` runs once before
    its first publish. Every other publish in that space waits on it. Source-history mode revalidates a package's
    owner plus the transitive provider and shared-version-group repository closure after `beforePublish` and before its
    publish command. The same check includes control when applicable control intent was consulted or a checkpoint will
    participate. Packages from one repository publish and record in a deterministic order; packages from different
    repositories retain the ordinary concurrency budget. Exact source pins admitted by nested native records are shared
    through a private coordinator bound to the current run so already-running sibling commands can validate fresh state;
    this transient data is removed with the run and never becomes planning history.
11. After a successful publish with `commit.push` on, dispat pushes a publication receipt under
    `refs/dispat/receipts/<tag>` before optional recorders. In tag-only mode it then creates and pushes the local
    annotated tag, removing the receipt after the remote accepts the tag. In release-commit mode the tag waits for
    finalize. A failed required record leaves
    the package published with an incomplete record, blocks dependent publications and skips optional recorders and
    announce; it does not undo the publication. After a successful required record, changelog and GitHub recorders
    run, followed by the warn-only `postPublish` and announce hooks. A failed publish command first asks
    `publish.adoptPublished`: a verified matching artefact is adopted (`W196`), while a different or unverifiable
    artefact is refused (`E198`) and no later publication starts. Recording uses a detached context bounded at five
    minutes, so cancellation allows a record attempt to finish but cannot guarantee a remote will accept it.
    A package with no publish stage records after its last gating stage; configured observer stages follow the record.
12. Run the warn-only `postAll` hook. It receives the run outcome through the `DISPAT_RESULT_*` variables. From here
    the durable records run on a context of their own: the run's cancellation does not reach them, and an interrupt
    gives them five minutes from the moment it arrives. An uninterrupted run is not bounded by it. The hooks stay on
    the live run: an interrupt stops the hook that is running, `postAll` included, and no later hook starts.
    A task graph that stopped early, for example because a task never got a slot of `execution.concurrency`, goes
    through this step and the two after it like one that finished, and the run then fails with what stopped it. When
    a publication's outcome is unknown (`E228`), or a distributed run lost its coordination state, dispat writes the
    records of the packages it knows published, without hooks or a new `commit.include` synchronization.
13. Run the finalize phase when `commit` is enabled. When a package whose version or `syncLock` stage ran did not
    publish while another did, a single history first re-synchronizes the `commit.include` paths: the unpublished
    packages' tracked files and those paths go back to HEAD, leaving published folders and changelogs alone, and the
    published packages' `syncLock` scripts run again with an environment naming only what published
    (`release.SettledEnvs`). A re-synchronization that does not finish restores the paths again and leaves them out of
    the commit, with `E223`. dispat then makes one release commit staging all published packages, then places tags on
    that commit or on a package's exported `PACKAGE_<KEY>` commit. The push follows when `commit.push` is enabled. It
    writes local prepared-finalization markers before creating tags, then atomically pushes the branch and required
    release tags while deleting their receipts. A rejected atomic push retains all receipts; a lost response is
    checked against the remote refs. Optional aliases are pushed separately afterward. GitHub releases referencing
    the pushed tags come last. The warn-only commit and push hooks bracket these operations
    (`beforeCommit`/`afterCommit`, `postCommit` after tags, `beforePush`/`afterPush`). Every package here has
    published, so a required record failure leaves it published and reports a [critical](#after-the-point-of-no-return)
    while withholding an unsafe push. Every Git command of this phase runs on the recording context of step
    12, so an interrupt that arrives during `beforeCommit` or during the push stops the hook and leaves the commit, the
    tags and the push to finish. Recording that outlasts the grace is a critical (`E223`).
14. Print a per-package summary and the totals. dispat exits `1` if anything failed or if it recorded any critical.

## Planning

The planner reads history, reachable tags, the dependency graph, and configuration. It does not read wall-clock time
or a saved run outcome. For each package, it normally selects the highest version by SemVer precedence, including
prereleases; the stable baseline excludes prereleases.

If the newest reachable matching tag has an unparseable version, that tag supplies the history boundary and the
configured initial version supplies the version. With the same repository state and resolved configuration, the
planner makes the same decisions.

The animation below runs the same plan twice and then follows the commit parser through one message.

<DemoScene name="math" />

In source-history mode, the planner passes repository input closures to release validation as immutable, interned
bitsets in a shared repository order. Validation reuses those words and copies a set only when it must add an optional
control checkpoint. Planning drops its temporary repository-name lists before returning the plan, so those lists do
not remain reachable through the plan's ancestry callback.

For one Git history whose pending union has verified single-parent chain order, the planner stores ancestry and
pending windows as rank intervals. It scans the largest pending prefix among changed releasable packages once to
collect authors in newest-first order, then gives each release its own author slices. A prerelease's fresh authors
stop at its in-union baseline rank. A merged or composed history uses the general DAG path; an out-of-union
prerelease baseline uses the general attribution path. This saves window-index space and repeated author visits on
nested chain windows; other planning phases and explicit output still have their own costs.

### Pending and owed windows

A *pending window* contains commits from a package's last **stable** tag to `HEAD`. dispat uses it to decide whether a
commit still contributes to a release. The package whose window is checked depends on the question:

| Question                              | Window consulted |
|---------------------------------------|------------------|
| Does this unit bump `P` itself?       | `P`'s            |
| Does this unit set `P`'s own channel? | `P`'s            |
| Does this unit bump dependant `D`?    | **`D`'s**        |
| Does this unit re-channel `D`?        | **`D`'s**        |

Using the source's window for a consumer would lose releases after a partial publication. The provider's release
removes the commit from its own window while the consumer may still need it. Checking the target's window preserves
that ordinary catch-up.

A consumer may also have released its own work after the propagating commit while its provider failed or was held.
Section §13.4a then asks whether a provider release carries the commit and whether the consumer's release reached that
provider release.

If the provider later publishes while the consumer sits out, neither ordinary window may hold the commit. The planner
therefore also reads an *owed window* for each provider–consumer pair (§13.3): history after the newest provider release
that the consumer's baseline reaches. This includes transitive consumers. It is read only when it extends beyond the
ordinary windows, and does not itself admit a release. There is no repair pass, second traversal, or timestamp
comparison.

Ancestry cannot order two releases on the same commit. dispat refuses a run that would release a provider on an owed
consumer's baseline commit without releasing that consumer afterward (`E201`), before any hook runs. If the consumer
failed after the provider released there, the diagnostic gives the exact `Release-As` needed to deliver it.

On a prerelease train, the window deliberately spans commits the train's prereleases already published. This lets §11.4
recompute the train's target and a graduation's version over the whole train. But published work remains published. A
commit contained in the *baseline* tag (the highest version by SemVer precedence, including prereleases) still counts toward the bump and is discharged for
every question asking "is this still pending?". It cannot re-release the train, which prevents every run from emitting
`beta.1`, `beta.2` from the same content. A `Release-As` it carries is consumed, and a `cancel` cannot discard it
because a prerelease tag is a published tag. A commit a cancel inside that tag had discarded is the exception: the
prerelease was computed without it, so it is not discharged and the cancel keeps discarding it. This discharge extends to diagnostics. dispat does not re-warn a contained
channel directive as `W199` because the tag records that it worked. It does not re-judge contained propagated proposals
(`W200`/`W208`). A cancel discharged for every package it names is spent rather than misaimed, so `W170` stays for live
cancels only.

### Propagation phases

Propagation has three ordered phases. Keep them separate: phase 3 depends on phase 2's result.

1. **Channel axis**: Each unit's `Propagate-Channel*` directives propose a channel per package. dispat admits these
   against each target's window.
2. **Channel resolution**: Settle `channel(P)` for every package. A direct directive beats every propagated one
   regardless of age. Among equals, the newest commit wins, followed by the last unit in it. dispat builds candidates
   by pushing from units to the packages they resolve to, rather than rescanning the window once per package.
3. **Bump axis**: Each unit's `Propagate*` directives are admitted only where a source releases on a channel the target
   can resolve. This means `stable` or the target's own channel. A stable consumer is not bumped by a provider's beta
   release. That would be a republish with no content, and a stable package would ship declaring a prerelease
   dependency.

There is no circularity in the other direction. Phase 1 reads only the units and the packages' *baselines*, never a
value computed in this run. The channel axis admits a contribution only while its commit remains in the dependant's
fresh window. The bump axis admits it there as well, and beyond it for as long as the provider still owes the dependant
the commit: until a release of the provider carrying it is one the dependant's own release reached. The channel check
also rejects a proposal when the package is already on that channel.

Both axes share the traversal. It runs breadth-first from the unit's source packages with a single-visit, shortest-path
depth. dispat measures this from the originating source set and never re-bases on an intermediate. A package
republishing as a catch-up does not propagate onward. Across a retry, targets only shrink while the corrected sources,
traversal, and channel eligibility remain unchanged. If those inputs move, dispat surfaces any newly eligible targets
for review before publishing.

### Shared version computation

Packages with shared versioning are grouped by their resolved group key. This key is the space's
own name for a space with its own mode, or the declared `versionGroups` entry the space or package joined. A group may
span spaces. A mode carries one number called its *shared depth*. This defines how many leading version components the
group holds equal: 3 for `fixed`, 2 for `fixedMajorMinor`, 1 for `fixedMajor`, and 0 for `independent`. The group's
depth is the deepest any member declares. Sharing more implies sharing the prefix, and dispat reports a disagreement as
`W237`.

A declared group carries two further axes beside the depth: whether its members also hold one prerelease counter and
one channel in common. Both default to shared. The three of them are one value object built once per group, and every
question below is asked of it rather than re-derived: whether the group engages, whether a member is aligned, and what
floor a member computes under. A shared counter beside independent channels is refused at load, because one counter
counts one train and a train runs on one channel.

dispat versions each group as one virtual package after the per-package pipeline produces bumps, channels, and pins.
The group aggregates what the version computation reads. It reads the baselines of *every* member, including held ones,
so the shared version can never fall below a position a member already published. It also reads the bumps, new work,
and channel movements of the members that would release. dispat runs that through the ordinary §13.9 computation,
including pins, trains, and guards. This produces one shared next version, one prerelease train, and one pin per group.
The newest member pin wins. Its scope breadth is one by construction because the group holds one shared prefix.

**The engagement rule** makes a partial depth work: the group engages when a part of the version *it shares* moves. A
movement of the shared prefix is that under every setting, the move onto the next train included. Beyond it the axes
decide. A shared counter makes the whole train the group's, so its later prereleases and its graduation engage it too,
and at the full depth every movement does, because the group shares the whole version. An independent counter leaves
the train's own progress to each member and keeps only the channel; independent channels keep nothing else at all.
dispat admits a pin to the group computation under the same rule. A pin naming the prefix the group already carries is
left to its own package's `applyPin`. This ensures a member's local `Release-As` is never measured against the group's
aggregate.

**The channel a group moves on** comes only from the members that are themselves moving between channels. A channel is
derived from a baseline, so a member resting where its own tags put it proposes nothing: a sparse member left on stable
while the rest ride an rc does not graduate the group, and a rider left on rc after the rest graduated does not drag
them back. With independent channels the aggregate takes no proposals at all and decides only the core.

**The member target floor** is what lets a member compute a version its own window does not explain. A group member's
§11.4 target and §11.5 graduation version are raised to the core of the group's line before the E185 and E195 guards
read them. A ride carries none of the work that set the group's core and a failed leg carries only part of it, so
without the floor a retry computes a version below one the group already holds. The floor never reaches past the line,
so both guards keep their meaning. One exception: a member releasing on stable whose own baseline is stable takes no
floor while the line is a prerelease, because the group has published no stable version of that core.

When the group does not engage, every member goes through the ordinary per-member `versionOne` with that floor. An
alignment pass then keeps the invariant. A member releasing below the group's prefix adopts it, which is how a sparse
member's first change lands it on the shared part. A non-sparse member with nothing pending whose baseline lags is
released at the prefix with `W234`. Under an independent counter, a member holding the prefix is aligned whatever its
counter says, so a member one prerelease behind is neither caught up nor raised; the floor does the raising instead,
and it raises only the part the group shares. The one member the floor declines to lift, one on stable while the line
is a prerelease, is brought to the prefix by the alignment pass on the line's channel at its own counter, because the
floor cannot change a channel and staying below the prefix is excused by no axis.

Assignment is where sparseness shows. The mode is each member's own, so a joined group can mix them. A plain mode
releases every non-held member at the group version. It marks members with no cause of their own as rides using `W234`.
This is non-suppressible and writes a "no changes" changelog entry naming the shared part. A sparse mode assigns the
group version only to members with a cause of their own. With independent channels the assignment is each member's own
computation instead, floored at the group's new core and left on its own channel, with two safety rules: a ride by a
member on stable follows a prerelease group version onto that line, and a ride never graduates a member. Scope
resolution remains untouched either way, so each member keeps its *own* units for changelog and release notes.

dispat preserves two convergence properties. A quiet group whose members agree on the prefix releases nothing. A
non-sparse member left behind by a failed ride or a mid-life adoption is re-released on the next run. It releases at
exactly the group's published version under `fixed`, and at the start of its own line under a partial mode.

The group's aggregate measures each member's pending work against the tag holding the group's baseline rather than the
member's own. Work that tag already contains never moves the shared prefix a second time: a member whose leg failed
after another member published their shared work catches up at the version that carries it, as its own release rather
than a ride, and the member that published is not dragged into an empty re-release.

## Module map

Use this table to find a feature's implementation. Each package's doc comment provides more detail.

| Package              | Role                                                                                                                                                                                                         |
|----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `pkg/ccme`           | The commit-message parser: units, headers, directives, footers, scope terms, semver. Regex-free, single-pass, immutable; knows nothing of git or workspaces. Spec in [`SPEC.md`](https://github.com/yohimik/dispat/blob/main/specs/ccme-spec/SPEC.md). |
| `pkg/config`         | Deprecated in favour of `github.com/yohimik/kit/pkg/config`, which dispat now reads its configuration with (own module, kept for the programs that import it): json/yaml/toml into one tree, `$ref` composition, the upward root ascent, a reflection-free setter-table decode that keeps a key's written case and refuses unknown keys and two spellings of one name, env layering and ref-aware format-preserving edits. Knows nothing of dispat's own model. |
| `pkg/models`         | The public configuration model (own module): the structs a `dispat.json`/`.yaml` decodes into, so external tooling and the integration suite author configs as typed values.                                 |
| `pkg/manifest`       | Shared manifest vocabulary (own module): dependency kinds, the requirements-file name rule, PEP 503 normalisation; definitions the scanner and writer must apply identically.                                |
| `pkg/scanner`        | Deliberately lightweight manifest reader (own module): npm, Go, Cargo, Python, Composer, Maven, .NET, pub, RubyGems and the mobile formats parsed into one `Manifest` shape with declared names, versions, dependencies and local paths; bounded reads, partial results with joined errors. No lockfile resolution, no network. Exposed on its own as `dispat scanner`. |
| `pkg/writer`         | Format-preserving manifest writer (own module): byte-precise range and version rewrites for **every** manifest the scanner reads, atomic writes, and a result separating applied edits from ones deliberately left alone (a Maven property, a workspace inheritance). Exposed on its own as `dispat writer`. |
| `internal/cli`       | The command-line controller: flags, dispatch, exit-code mapping, logger construction.                                                                                                                        |
| `internal/app`       | The application layer: `Status`, `Release`, `RunScript`, `AutoWriter`, `AutoReplacer`, `Preview`, `Compute`, `ScanManifests`, `WriteManifests`, the step commands, the finalize phase and run-level hooks; wires every other package together. Its package *sweep* is the shared half of every command that covers a set of packages: the selection, the task graph, the concurrency budget and the skip cascade live there once, and each command supplies only what one package's work means. |
| `internal/config`    | Everything about dispat's configuration that is dispat's rather than configuration's: the fields tables, validation, package discovery, the space and per-package override merging, `.dispatexclude` over folder and config names, and the domain half of `compute --write`. Reading a file, following its `$ref`s, the root ascent and the decode itself are `github.com/yohimik/kit/pkg/config`'s; this layer supplies the model and the wording. |
| `internal/plan`      | The planner: windows, scopes, directives, propagation, channels, versioning groups; a pure function of history, graph and configuration. Plus `Narrow`, which restricts a computed plan to part of the graph for a filtered release (publish order withholds, versioning-group splits reported).                                                                     |
| `internal/graph`     | Deterministic topological sort and the generic `Scheduler`/`Drain` pump described below.                                                                                                                     |
| `internal/release`   | The executor: the task graph, stage frames, hooks, login gates, native auto-versioning, `DISPAT_*` environment rendering, script artifacts. Plus the release lock, the one-tag mutex a release takes on the remote before it plans.                                                                    |
| `internal/execution` | [Distributed execution](../distributed-execution.md): the coordination protocol and its signing, the Git mailbox, the node pool and placement, output manifests with their capture, verification and installation, the worker's serving loop, and the run summary. A task's artifact set of at most 256 regular files and 8 MiB, whose names hold only letters, digits, `-`, `_` and `.` and start with no dot, is captured in process; any other set through `git`. It knows nothing about releases: the release path hands it stage frames and asks it where they ran. |
| `internal/changelog` | Changelog rendering and the per-package record dispatcher.                                                                                                                                                   |
| `internal/github`    | The GitHub release recorder: REST calls, asset uploads, up-front verification, and the already-published probe that makes recording repeatable.                                                              |
| `internal/gitx`      | Git behind an interface: tags, baselines, commits, ancestry, tag formats; the CLI implementation shells out to `git`. A coordination mailbox named by its path is read and written in place (see [`endpoint`](../configuration/execution.md#endpoint)), and each store a distributed run coordinates through keeps one `git cat-file --batch` process for its small objects, ended after two idle seconds.                                                                                        |
| `internal/script`    | Shell script execution with process-group cancellation and bounded pipe waits. Traces the resolved shell, folder and command of everything it runs, which is the answer to "what did that stage actually execute". |
| `internal/selfupdate` | Replacing the running binary with one downloaded from a release: version resolution, checksum verification against the published sums, the kept backup and its expiry, and the background check that prints the notice on the way out. |
| `internal/model`     | Resolved domain types (`Space`, `Package`, `AutoVersion`, record specs) shared by config, plan and release.                                                                                                  |
| `internal/filter`    | The one selection resolver every package-selecting command shares, `release` and `status` included: `--package` / `--space` / `--group` terms, their globs, and the invocation folder that stands in for the first two.                              |
| `internal/globx`     | The one glob matcher scope terms, `autoVersion.match`, `.dispatexclude` and the selection terms share.                                                                                                        |
| `internal/ignore`    | The change-scope ignore rules: `ignore` patterns and `.dispatignore` files compiled into one chain per package (repository, space, package), asked once per changed file after ownership is decided. Built on `globx`, so there is still one glob dialect.                                                    |

## Graph algorithms

The dependency graph determines release order and propagation. The task graph expands releasing packages into stages
and schedules them within concurrency limits.

### Topological sort: the publish order

The `internal/graph.TopoSort` function uses Kahn's algorithm over package names with one refinement. The zero-in-degree
frontier is a **min-heap**. Ties always break alphabetically, so the same graph yields the same order on every machine
(§17.2). The heap makes the sort O (V log V + E): every package enters and leaves the heap once, and every edge is
relaxed once. dispat also reads reachable tags once and shares each history window between packages whose stable
tags point to the same commit. A package without a stable baseline requires the full reachable history.

```
    a     b        frontier = nodes with no pending providers: {a, b}
     \   / \       the heap pops alphabetically -> a, b, then c, d, then e
      c    d       every provider precedes every consumer
       \  /
        e          a cycle leaves nodes stranded with the frontier empty:
                   TopoSort returns a typed *CycleError naming them, which
                   the planner reports as E200 with the edges' manifest kinds
```

The cost is O (V log V + E): a heap operation per package on the way in and out, one relaxation per edge. dispat runs
this once per plan.

### The task graph: what a release actually schedules

Each releasing package contributes task nodes for its applicable stages. The `sign` node exists when the package's
space enables
[`autoSign`](../configuration/autosign.md) or configures any of `flow.sign`, `flow.beforeSign` and `flow.postSign`,
and it is the package's first node: it writes the package's own version before later stages run. A
package without that configuration has no `sign` node. The `version` node
exists when any provider of the package
moved in this run **or** its space auto-versions. Section §9.4 reconciles against every workspace dependency, so the
stage cannot be conditional on this run's updates. "Moved" means `Release.Updates`, which is deliberately wider than
`DueTo`. A provider releasing beside its consumer with no propagation between them still hands it a version to pick up.
Gating on `DueTo` made a scripted version stage and a native `autoVersion` block disagree about the same run. The
`syncLock` node exists when an autoVersion space configures the scripts. The `build` node always exists. The
`test`, `publish` and `announce` nodes, and a node per stage the flow defines, exist where the flow configures the
stage or one of its hooks; the edges among them are the package graph of CCME §13.11, resolved as the configuration
loads: the flow's constraints, the default chain for the stages that carry none, the preparing stages before every
other and the build before the publish, with the publication and record edges on top. A package with no `publish`
node has a `record` node that follows every stage before the record, which writes what the publish's tail writes, and
a package with a `beforeAll` hook runs it as a node before its first stages. A node's exports reach the nodes that
follow it in the graph and nothing beside it.

```
  core:   build ─────────────► publish
            │                    │ │
            │  (isBuildWaiting)──┘ │ (always)
            ▼                      ▼
  web:    version ─► syncLock ─► build ─► publish
```

(The two provider edges land on web's *first* task, its `version`, and on its `publish`. With a sign stage, web's
chain starts `sign ─► version`, and the first provider edge lands on `sign` instead. With a test stage, a package's
chain ends `build ─► test ─► publish`, and the publish edges are unchanged. Read the bullets below for the precise
rule.)

- What a consumer's **first** task (sign when present, then version, build otherwise) waits for on each changed
  provider is that provider's [relation](../configuration/spaces.md#the-provider-relation): nothing under
  `{build: none}`, the provider's `build` under `isBuildWaitingPublish: false`, and its `build` and its `publish` under
  `true`. The last covers the Docker case, where the consumer can only build after the base image is pushed; the first
  covers the deployment case, where nothing the provider builds reaches the consumer's build at all.
- Build order is taken over the **whole dependency graph** and then restricted to the packages that build, exactly as
  the publish order is. A provider reached only through a package with nothing to release still builds first, because
  the consumer can read it through that package. A `{build: none}` hop ends the constraint of every path through it:
  beyond it nothing is read.
- A consumer's `publish` **always** waits for its providers' publishes. Publishing against an unpublished provider
  version would be broken under any relation.
- Publish order is taken over the **whole dependency graph** as well, and no relation ends a path through it. A
  provider reached only through a package with nothing to release still publishes first, because the consumer resolves
  it through that package at install time whatever either build read. `{build: none}` says a build reads nothing of the
  provider, never that a publication may overtake it.
- When a changed provider fails or is skipped, its consumers are skipped unless they have a fresh release reason of
  their own. A provider under a blocking relation skips them unconditionally: under `publish` their builds consume the
  publish that never happened, and under `none` their publications are the whole of what was meant to follow it, so a
  reason of their own cannot proceed them either way.
- That cascade follows the same whole-graph reach as the publish order, so a provider that failed skips the consumers
  that reach it through packages with nothing to release. Each skipped package's `blockedBy` names the provider that
  actually failed rather than whatever stands between them.
- The `syncLock` node sits between `version` and `build` in a scheduling class of its own.

### Drain: the one scheduling pump

The `graph.Drain` function consumes a Scheduler with bounded parallelism. This is the incremental core of Kahn's
algorithm. One coordinating goroutine owns all scheduler state. Every ready node gets a goroutine of its own.
Completions come back over one channel and cascade new ready nodes.

```
   ready queues, one per class          budgets
   build:    [web:version, ...]   ◄──   sign/version/build share BuildConcurrency
   publish:  [core:publish]       ◄──   PublishConcurrency
   syncLock: [web:syncLock]       ◄──   min over the voting spaces (default 1)

   loop: launch while budgets allow ──► goroutine per node ──► done channel
         ▲                                                        │
         └── completion cascades newly-ready nodes ◄──────────────┘
```

Per-class queues ensure a stalled class never blocks another class's budget. A node occupies as many of its class's
slots as its package's configured weight. dispat clamps this per-package `concurrency` override to `[1, budget]`, so a
weight past the budget simply runs alone. A node that does not fit waits at the head of its queue, and nothing behind
it overtakes it. This head-of-line discipline makes a heavy node's wait finite instead of starvable. The syncLock node
keeps the ordinary cost of one. Its budget exists to serialise lock-file writers, not to price packages.

When a heavy head waits for enough slots, later ready light tasks leave spare slots unused. The weighted engine
therefore does not satisfy the work-conserving one-pool premise of the ideal task-makespan bound in CCME MATH.md §8.

There are no locks in the scheduling hot path. A mutex guards only the shared result map that handles skip decisions,
provider filtering, and the syncLock skip read. Every task finishes exactly once, including no-op completions for
packages already failed or skipped. This lets the counting terminate without special cases. A cancelled context stops
new launches, awaits in-flight nodes, and reports the rest as cancelled. dispat diagnoses a frontier that empties with
nodes remaining as a cycle instead of deadlocking.

Two things drain. The release executor drains over `(package, stage)` nodes and the budgets above. The *package sweep*
in `internal/app` drains over package names and one budget. Every command covering a set of packages runs on this
sweep, including `run`, `autowriter`, `autoreplacer`, and the four step commands. It decides who runs, in what order,
under which budget, and what a failure does to the dependents. A command supplies only a `packageWork`. Given one
package's release, it hands back the work to do or nothing when there is none. The `commit` and `github` commands
declare themselves serial because a repository has one index and one HEAD. The rest ride the build budget. Adding a
command that covers packages requires only one small file rather than a copy of the scheduling.

### The stage seam: where a frame may leave this machine

The task graph stays the same when work moves to other machines. Only build and test frames, and the
frames of the stages the flow defines before the records, can leave this machine: the sign, version and syncLock frames write the working tree every delegated frame is
snapshotted from, so they run on the orchestrator under the snapshot guard, as every manifest reconciliation must
(§28.3 of the specification). [Distributed
execution](../distributed-execution.md) adds no barrier nodes or edges. A stage frame is a task of the signed task
graph: the executor waits for whichever admitted node claims it, this one included, to report its result.

The stages are data. One ordered table describes sign, version, syncLock, build, test, publish and announce: each
stage's name and hook spelling, the budget its tasks hold, whether its frame stays on the orchestrator or is placed by
the build's `runOnly` value, what a node must install before it runs (nothing, the providers' artifacts, or the package's
own artifacts), and whether its artifacts are admitted. A stage the flow defines gets a descriptor of the same shape,
placed like the build, and every
position-dependent answer (whether the stage gates or observes, what a node installs for it) is decided once per
package in its stage plan, off the package graph. The seam is one call carrying the descriptor, so a stage added to
the table or defined by a flow is placed, transported, reported and gated the way the stages beside it are.

Three properties follow from putting the seam there. A run-wide stage budget is never multiplied by the number of
nodes, because a task holds its budget slot from the moment it is ready and asks for a node afterwards. The
orchestrator is a node of the same pool, so a frame pinned to it or placed on it for want of room takes the same path
as a delegated one, artifacts included. And the login gate is the seam's one exception: a space that authenticates
publishes on the orchestrator, so nothing about a login ever travels.

Publication is serialized per repository whenever nodes are configured, by setting the publish group a single history
would otherwise not need. The group is a chain of whole publish tasks in the compiled graph. With
`execution.overlapPublications` on a single history, the chain leaves the graph and the group becomes a reader-writer
lane held by the executor: output installation, hooks and records take it exclusively, and each package's check and
publish command take it shared, so commands overlap and nothing writes between a check and its command. The pinned
invocation carries the setting, so every node compiles the same graph. The lock, the plan, the tags and the records
stay where they were, on the machine the release was started on.

`dispat run` reaches the same coordinator from the package sweep rather than from the executor. With worker links the
task a sweep's `packageWork` hands back is a task of the signed task graph, a frame of the kind `run` with the script's
commands and nothing around them, which whichever admitted node claims it runs, this one included, so the sweep keeps its own order, budget and skip cascade and only the place a task
runs changes. A sweep takes no release lock: its messages are bound to a generation derived from its own run identity.
What its tasks declare they write under `runArtifacts` is admitted through the same validator as a build artifact set and
merged into the orchestrator's checkout once the drain is over, because a merge that ran as each task answered would
let arrival order decide a path two tasks disagree about.

The worker's answered-work record has one serving process, and `worker.lock` holds that process's id. A lock naming a
process that is gone is renamed aside, checked and replaced, and a lock naming a live process refuses the newcomer with
`E225`. On Linux and macOS the worker also holds an operating-system lock on `worker.lock.os` for its whole life, so
of two workers started together exactly one serves and neither waits. Processes started together can each finish a
takeover they read as a win, and an older dispat takes no operating-system lock, so a takeover of a stale lock, and
every claim where no operating-system lock exists, settles for a second and is trusted only if the lock still names
its process. A serving worker reads the lock again before each claim and
stops with `E225` when another process's id is there, and release removes the lock only while it names the releasing
process. The answered-work tuples remain for 48 hours after acceptance, covering the full validity of a message
accepted with an issue time up to 24 hours ahead of the worker's clock. Loading and recording both prune only older
tuples. A claim appends its tuple to `seen.json` in place, and the file is rewritten whole once it holds twice the live
tuples or whenever it is not the file the serving process last wrote. A process killed while appending leaves the
object without its closing brace; the next worker reads the tuples before the cut, drops a tuple whose value was
cut, and rewrites the file on its first claim. A dispat release older than the append cannot read such a file.

The HTTP calls used for GitHub records, webhooks and self-update keep their request deadline through response-body
reads and `Close`, not just through the response headers. TinyGo's transport can ignore cancellation; a timed-out
call returns to its caller, but its underlying network operation may remain blocked. A process-wide limit of 64 such
exchanges holds a slot until each operation actually ends, bounding stranded work and refusing new work at its own
deadline when no slot is available.

### Propagation: bounded BFS, three phases

Propagation (§9.2) walks the dependency graph outward from each unit's source packages. It moves along kind-filtered
edges and admits commits against each **target's own** pending window. dispat expands every package at most once per
phase. The walk remains O (V+E) whatever the directive's depth says. The symbols `^` (one edge), `+N`, and `^^`/`+*`
(the closure) only change where the expansion stops, never how often a node is visited.

```
   feat(core)^          feat(core)^^ / +*
   core ─► api          core ─► api ─► app        bumps merge by max();
     └──► cli             └──► cli                a package never re-propagates
        (depth 1:              (closure: api,     a bump it merely received
         api, cli)              cli, app)
```

The three phases (channel proposals, channel resolution, bump propagation) may not be merged. Phase 3 reads what phase
2 settled. Phase 1 reads only units and baselines, which makes the channel axis converge.

### Ancestry: three sources, memoised

Cancellation (§10.4) and prerelease-train containment ask "is commit a an ancestor of commit b?". The answer comes from
the strongest available source. dispat tries git itself (`merge-base --is-ancestor`), the commits' parent pointers
(BFS), or plain history order for linear fakes. It memoises every (a, b) answer on the computation. The same pair is
asked from several nested phases, and each uncached git answer spawns a subprocess.

```
   c1 ── c2 ── c3 ── c4      ancestor(c2, c4)?  git first;
           \                 parent-pointer BFS when git has
            └─ c5            no answer (ErrNoAncestry); history
                             rank as the linear-case fallback
```

A real git failure aborts planning rather than silently degrading to the weaker fallbacks. A wrong ancestry answer
changes which releases get cancelled or contained.

## Failure semantics

**Once the release work starts, one package error does not abort the run.** Run-wide checks include the
[release lock](../reference/releasing/release-lock.md), a blocked plan, the branch guard, the behind-remote check, the
remote and GitHub verification, the `beforeAll` hooks, and the source-history fleet revalidation after those hooks.
Those refuse while nothing has happened yet. From the first build script onward, the task graph continues: a package
can fail, its consumers can be skipped behind it, and independent packages still run. The finalize phase records what
published. Only an interrupt or a task's internal error stops the graph early, and even then dispat records what
already published.

Source-history mode also has a package-local refusal point after work begins. Immediately before a package's publish
command, dispat revalidates the repositories whose history supplies that package's plan. Relevant drift is `E330`: the
package fails before publishing, its consumers remain gated, and independent work continues. This catches Git changes
made by build or hook commands after planning without claiming that dispat can exclude arbitrary external writers.

**Once a package's publish succeeds, its status stays published.** Later failures affect recording and the run's exit
code, rather than undoing the publication.
See [After the point of no return](#after-the-point-of-no-return) below.

A failed script marks the package failed, but nothing aborts the run. The `Result.FailedStage` records where it failed
for the summary. At the start of every task, the package re-evaluates the skip rule. It skips if some changed provider
failed or was skipped AND the package has no fresh own commits, no channel change, and no successfully published
changed provider. A bump in the changeset its baseline has not published counts as fresh own commits, but own work an
earlier prerelease shipped on a prerelease train does not.

A consumer's terminal outcome is deterministic under every relation. Its publish always waits for its providers'
publishes, so a provider's publish failure is guaranteed to be seen at the latest there. With
`isBuildWaitingPublish: true`, provider outcomes are already final before the consumer's version stage. With `false`
or `{build: none}`, a consumer that the provider's failure would skip anyway (no release reason of its own, or a
blocking provider), in a folder that is not the repository root and neither holds nor lies in another package's
folder, versions over the provider's planned version without waiting for its record, and may spend a
version or build on a release that its publish then skips. This is the trade-off the weaker relations opt into. A
consumer with a reason of its own waits for the record before its version stage (`pickupSpeculation` in
`internal/release/stagerelation.go`, SPEC §19.2a). The version stage filters failed
or skipped providers out of the `DISPAT_UPDATED_*` variables. It skips its script entirely when it had providers to
pick up and none of them survive.

Failed or skipped consumers are not lost across runs. Nothing about this depends on tag creation times, because those
are not stable under merges, rebases, or equal timestamps. dispat uses them for reporting only. A commit propagates to
a dependant while the *dependant's* fresh window still contains it. A consumer that missed a run is simply still owed its
release. The `DueTo` field then contains an *unchanged* provider. It gets no task nodes, and the version stage passes
its released version. This case makes `Updates` a union of `DueTo` and this run's releasing providers rather than
either alone. A consumer that was never released while a provider has been is the same case, using the whole history as
its window. dispat labels such a release a catch-up and reports it with the origin's published version.

Admission is a release-ledger test. A successful baseline tag removes a contribution from the dependant's fresh
window, so dispat does not re-admit that ledger entry. A catch-up keeps its reviewed version and target set while its
baseline, corrected sources, traversal, and resolved channels remain unchanged. If those inputs change, the recomputed
plan may expose a finite follow-up; dispat must surface it for review before publishing.

dispat records a skipped package as *blocked* with the responsible dependency. It is never silently absent from the
summary. A package that was in the plan and produced nothing has to be accounted for.

A task that panics does not take the process with it. The executor contains the panic where the task starts and
turns it into that task's outcome: a package whose publish frame had not returned success fails at the stage the task
was running, with `internal error` and the panic's value as its reason (the stack is logged at debug level). A package
whose publish frame had returned success stays published, the panic becomes a critical of its record, and its
consumers are blocked as they are behind any incomplete record. The panic then stops the graph the way an interrupt
does: tasks in flight end cancelled and nothing new starts. The run itself is not interrupted, so `postAll`, the
finalize phase and the lock cleanup still run, and the run ends failed with exit `1`. No `onFail` or `onSkip` script
runs for a panicked package, and its folder is reverted only under the ordinary `revertOnFail` rule, on a bounded
context of its own.

For spaces with `revertOnFail: true`, a failing package has its folder rolled back via the `Reverter` interface. dispat
runs `git checkout -- <dir>` and `git clean -fd <dir>` using `gitx.CLI`. This restores tracked files from HEAD and
removes untracked files, scoped to the package folder. The same rollback runs when a package is skipped after its
version stage already modified files. In commit mode that skipped case applies without `revertOnFail` as well, to
every folder the run owns: the start-of-run check proved it clean, and it is neither the root of the repository that
owns it nor a folder holding another package's folder (`Executor.IsRunOwnedFolder`). Reverts in one checkout take the
repository's mutation lock in turn, because two `git checkout` processes there would race on its index lock. dispat
logs a revert error, but the package keeps its original failure status.
Nothing is ever reverted after a successful publish, for the reason the next section gives.

### After the point of no return

A successful publish script marks the point of no return: the artifact is on its registry. dispat then completes the
configured records, including the tag, changelog, GitHub release, release commit, and push.

Failure to complete one of those records is a **critical**. dispat logs its code, includes it in the summary, and
continues the remaining recording work. The command exits `1` so CI reports the incomplete release record.

| Code | What failed |
|-------|--------------------------------------------------|
| `E220` | A release tag could not be created |
| `E221` | A release tag already exists at a different commit |
| `E222` | A release record (changelog entry, GitHub release) could not be written |
| `E223` | The release commit could not be made, or its shared `commit.include` paths could not be re-synchronized and were left out of it |
| `E224` | The push failed |

The package stays `published` because its artifact is already available. Treating a record failure as a publish failure
would incorrectly roll back its folder, run `onFail`, and apply the ordinary failed-provider skip rules. Instead, the
package's summary reports the missing record so the operator can repair it.

Recording continues after a failure. A failed changelog write does not prevent the tag attempt, one package's tag
failure does not stop another's, and a failed push does not suppress the GitHub release attempts. Each failure is
reported in the final result.

The `E221` error is the one case that also declines to act. A tag already sitting at another commit is left exactly
where it is rather than moved onto this release. It is a record some earlier run made. With
[force](../configuration/records.md#force) on, a tag moved here would overwrite the copy on the remote, turning one
local mistake into everyone's.

## Design decisions

Interfaces decouple every side effect. This keeps the planner and executor unit-testable with in-memory fakes:

| Interface                 | Implementations                           | Used by |
|---------------------------|-------------------------------------------|---------|
| `gitx.Git`                | `gitx.CLI` (shells out to git)            | plan    |
| `script.Runner`           | `script.ShellRunner`                      | release |
| `release.Tagger`          | `gitx.CLI`                                | release |
| `release.Reverter`        | `gitx.CLI`                                | release |
| `release.ReleaseRecorder` | `changelog.FileWriter`, `github.Releaser` | release |

The `ReleaseRecorder` interface is the extension point for publishing release data anywhere. Both current
implementations render the same changelog sections using the shared `changelog.Format`. Zero-value fields fall back to
defaults. They differ only in the destination, choosing a file prepend versus a REST call. Recorders run in order after
each successful publish. A recorder error is a critical (`E222`), and the remaining recorders and the tag still follow.

Other choices:

- Versions live in git tags only, so you have no version files to commit.
- dispat reads reachable tags once and runs one `git log` per distinct stable baseline commit. Packages without a
  stable baseline share a full-history read. Different tags on the same commit share the same window.
- It shells out to the git binary to match CI byte-for-byte.
- Script output streams line-by-line into the structured logger, keeping parallel package logs attributable.
- Ordering is deterministic everywhere. dispat uses alphabetical tie-breaks in the toposort and sorted space iteration
  in discovery.

Some diagnostics cannot be suppressed because they explain outcomes the commit log alone
cannot account for. A **catch-up** and a **channel-only** release explain a package's *presence* in a plan. A
**blocked** package and a **suppressed propagation** explain an *absence*.

Discovery runs in O (packages) time. Planning takes O (U·(V+E)) graph work per propagation phase, one bounded walk per
unit, plus one tag inventory and one history read per distinct stable baseline commit. Execution adds O (V log V + E)
scheduling overhead on top of script runtime.

That bound is easy to lose in two places, and both are guarded by construction rather than by care. A package needs two
baselines, and asking for them separately runs the same tag query twice. The listing is the primitive, and both
baselines are selections over it. The propagation phase split costs a second pass over the *unit list* and a second set
of graph traversals. It does not cost a second pass over history. Commit walking, window computation, parsing, and
scope resolution all happen once before either phase runs. Going to the object store is the expensive part of a run. In
a repository running no prerelease train, no unit carries a channel directive at all, and the channel phase does
nothing.

## Deliberately out of scope

dispat implements the release computation. Some parts of the specification assume an engine that also reads package
manifests and knows about registries. The manifest half is native when a space opts into
[`autoVersion`](../configuration/autoversion.md), whose parsing strategy covers every format the scanner reads; the
registry half is delegated to the version and publish scripts. This keeps dispat language-agnostic:

| Not implemented                                             | Delegated to                                                                                                                                                                          |
|-------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Rewriting dependency ranges in manifests                    | native under [`autoVersion`](../configuration/autoversion.md) for every scanner-read format, npm and Go through the game engines ([Supported formats](../editing/manifests.md#supported-formats)), reported as W197/W203; indirections and versions no manifest holds: `replace` rules or `flow.version`, via the `DISPAT_WORKSPACE_*` variables |
| Manifest-vs-baseline version checks                         | native under `autoVersion`, or under `autoSign` where the sign stage owns the version (W192); otherwise nothing                                                                                                                                  |
| Publish targets, registries, adopting published versions    | `flow.publish`                                                                                                                                                                        |
| `initialVersion` / `preserveMajorZero` remapping            | current behaviour: first release from `0.0.0`, ordinary bumps, so a breaking unit in a never-released package's first cut gives `1.0.0`. A breaking unit arriving mid-train moves the train to `1.0.0` (or, at major zero, every group member with it), which is what §11.4 and §13.9a state for an engine without `preserveMajorZero` |
| Per-run safety limits (max packages, majors, channel moves) | (nothing; the exact-pin major-jump guard *is* enforced, with a default of 1)                                                                                                          |
| Post-run convergence verification                           | (nothing; re-run `status`)                                                                                                                                                            |
| `requireCodeownerFor`, the CODEOWNER gate on directives     | (nothing; the specification's own configuration for it is unmodelled, so no directive can be gated on approval)                                                                       |
| Rolling a published release back (§26)                      | (nothing; a release is corrected by releasing again, and a record is restated with [`Edits` or `Deletes`](../reference/corrections.md))                                                |
| Reusing a build output across runs                          | (nothing; every [distributed](../distributed-execution.md) run builds what it needs, and an artifact set is bound to the run, the plan and the attempt that produced it)                 |
| Registry reconciliation after an unknown publication (§19.4) | a later run can adopt a matching existing artifact when its destination provides identity evidence; an opaque local publish command cannot by itself prove its prior effect, and a worker task receipt cannot settle a publication |
| A bundle service beside the Git transport                   | (nothing; a coordination branch in a Git repository is the whole transport)                                                                                                          |
| Distributing the package sweeps other than `dispat run`       | (nothing; only eligible build and validation frames and a `dispat run` sweep's tasks are delegated)                                                                                                                   |

This has a consequence for the diagnostics registry. dispat never emits the specification codes that belong to these
registry-aware and audit-aware features. Errors like `E197` (publish-order violation), `E198` (registry identity
unverifiable), and `E199` (convergence check failed) assume an engine that queries registries and audits its own runs.
Warnings like `W195` (staleness audit) and `W196` (published version adopted from the registry) belong to the same
features. dispat implements and emits every other code of the registry, including the repository-scoped bucket (`E182`,
`E185`, `E191`, `E195`, `E196`, `E200`, `E233`) and the run-scoped `E201`, which refuses a run that would release a provider at
the baseline commit of a consumer it still owes and reports a consumer that failed after its provider was released
there. This includes the codes the registry leaves to the engine rather than to the parser. dispat raises `E210`-`E213`
and `W209`-`W215` here. These resolve an `Edits` or `Deletes` target against history and report what the correction did
(see [Correcting a record](../reference/corrections.md)). Read [Diagnostic codes](../reference/plan-errors.md) to see
what each of those six means and what to do about it.

The optional polyrepository Git profile adds its own implemented diagnostic family. `E330` rejects an invalid or
changed fleet repository snapshot, `E331` rejects ownership crossings and unlisted nested repositories, and `E332`
rejects composition and override conflicts,
`E333` reports a missing or ambiguous cross-repository boundary, or a control directive whose own gitlink snapshot pins
a source revision the active checkout of that source does not contain, and `E334` reports semantics that would require
an order between incomparable source revisions. Publication and coordination failures use `E335`, `E336`, and `E337`.
A fleet with no control repository adds two more: `E338` rejects links that do not form a tree, and `E339` rejects a
repository identity that cannot be trusted to name one participant. Its two recoverable findings are `W332`, a link
only one of its two repositories declares, and `W333`, a roster that does not name every member of the composed fleet.
An explicit unsafe lock bypass emits `W331`, naming every repository it applies to.
An absent provider explicitly declared with `external: true` emits `W330` and leaves that edge inactive for the current
snapshot. The [diagnostic reference](../reference/plan-errors.md#polyrepository-snapshot-and-recording-diagnostics)
gives the recovery for each code.

In the other direction, forty-one codes are dispat's own. They sit outside the specification's registry, attached to
features the specification predates or does not have. They are numbered from `W220` and `E215` upward. This clears the
registry, which ends at `W215` and `E213`. It also clears `W195`, which the specification reserves for the audit
feature above. `W196` and `E198` are the specification's own publish/tag reconciliation codes, which dispat implements
as `publish.adoptPublished`. The six codes of the distributed execution profile carry a second name beside the number, the
outcome category the specification's §28.9 requires, so a reader can switch on the class without knowing the numbers.

| Codes | Feature |
|------------------------|--------------------------------------------------|
| `W234`-`W237`          | [Versioning groups](../reference/releasing/versioning.md): a ride, and the three conflicts a shared version can produce |
| `W220`-`W222`, `W225` | Manifest-derived: an ambiguous manifest name, a rewritten dependency with no configured edge, a replace rule that matched nothing, one package's manifests declaring different versions for it |
| `W223`, `W224`, `W226` | A record that is already there: a release tag, a GitHub release, a changelog entry. What makes the [step commands](../reference/releasing/steps.md) re-runnable |
| `W227` | A `commit.include` path that names nothing on disk: the path is not staged, and the miss is reported so a typo cannot silently cost the release commit its artifact |
| `W228` | A [step command](../reference/releasing/steps.md) invoked inside a run whose own replan drifted from the run's `DISPAT_*` environment: the record is aligned to the run and the correction is reported |
| `E219` | A [step command](../reference/releasing/steps.md) inside a run it cannot align to, because the package is missing from its plan or the run's version renders a different tag. Nothing is written: a refused leg is re-runnable, a drifted record is not |
| `W229` | A wired `dispat github` running before the run's tag exists: GitHub would invent the tag at the default branch head, so the ordering is reported. The commit step belongs first |
| `W230`, `W231`         | [Releasing part of the graph](../reference/releasing/partial-releases.md): a package the publish order cannot reach yet, a selection splitting a versioning group |
| `W232`                 | An [alias tag](../configuration/alias-tags.md) that could not be written |
| `W233`                 | A [versioning group](../reference/releasing/versioning.md) whose members sit on different major versions, so the newest one decides where they all land |
| `W238`                 | A `Release-As` footer naming a package whose [versioning is `none`](../reference/releasing/versioning.md#packages-that-never-release-none): the directive moves nothing |
| `W239`                 | A [webhook](../configuration/webhooks.md) delivery that did not get through: the endpoint kept refusing, never answered, or the queue was full. Warn-only by design, like `W232`: a listener that missed a notification is never a reason to fail the release it was watching |
| `W240`                 | [Commit references](../configuration/records.md#naming-the-commit-behind-a-line) are configured but some entry lines have no commit id to point at, so those lines render without one. The planner has a sha for every commit a Git implementation reports one for; a window key that stands in for a missing sha names nothing a reader could open |
| `W241`                 | A configured [`noChangesText`](../configuration/records.md#what-an-entry-with-no-sections-says) that expanded to nothing, or to whitespace alone, so the entry carries the built-in line instead. The record is written and what it says is true, which is exactly why the substitution has to be reported: nothing in the file shows it happened |
| `W242`                 | The release push was refused because commits landed on the branch while the run was working, and the release recovered: it pulled them and merged them with its release commit rather than rewriting anything, so the tag still names the tree the run recorded. Warned rather than logged plainly because the branch the release went out on is not the one it was planned against, and the commits that arrived sit outside the tag's ancestry with no record of their own until the next run |
| `W243`                 | The release push was refused because commits landed on the branch while the run was working, and those commits changed the same content the release did. The release still completes: this release's side of every conflicting file is what the branch keeps, the other side is pushed to a `release-conflicts/...` branch of its own, and the changelog and the GitHub release both name the files and that branch. Somebody has to reconcile the two sides |
| `W245`                 | A GitHub release body over the API's limit of 125,000 characters. The recorder kept its whole entries up to 120,000 characters and closed the sections with a line naming the package's changelog at the tag. Warned rather than refused because GitHub's refusal would arrive after the tag is out, and the package would be failed for the length of its notes |
| `W246`                 | A package an earlier run published and recorded with a [publication receipt](../reference/releasing/recovery.md#a-run-stopped-between-a-publication-and-its-record) only: this run finishes its record without publishing it again |
| `E220`-`E224`          | [After the point of no return](#after-the-point-of-no-return): a tag, a record, the release commit or the push failing once a release is already out |
| `E215`-`E218`          | The [scanner command's gates](../editing/manifests.md): a local link still present under `--verify-unlinked`, none present under `--verify-linked`, a range `--forbid-range` matched, a range `--require-range` did not find |
| `E225`-`E227`, `E229`, `W244`  | [Distributed execution](../distributed-execution.md#diagnostics): a configuration no distributed run could be executed under (`E225`), work refused for who asked for it (`E226`), input or output data that cannot be used as it stands (`E227`), transport state the run could not leave in a safe place (`E229`), and the harmless half of that subject, leftover refs and writes outside the declared artifacts (`W244`) |

All of these codes follow the registry's numbering conventions and blast-radius rules. dispat documents them where
their features are. The auto-versioning narrations `W192`, `W197`, and `W203` are the specification's own §9.4/§12.4
codes.

## Testing

The workspace is a set of modules under `go.work` with no module at the root. You run tests per module using
`go test -C services/dispat ./...`, and the same for each `pkg/` module. Those are testify-based unit tests against
in-memory fakes. Every internal package and every `pkg/` module has its own suite.

The integration suite is catalogued claim by claim in the
[test plan](https://github.com/yohimik/dispat/blob/main/tests/integration/docs/test-plan.md). Its coverage matrix maps
each of its requirements onto the tests that prove it. The results are summarised per area in
[test results](./test-results.mdx). The unit suites have no equivalent catalogue. What they assert is stated in each
test's own name and doc comment. You can see what the whole suite reaches per package in [coverage](./coverage.mdx).

End-to-end behavior is tested in the black-box
[integration suite](https://github.com/yohimik/dispat/blob/main/tests/integration/README.md). This includes the
compiled binary, real git over a process boundary, exit codes, scheduling under real concurrency, and signal handling.
The suite builds the real binary and asserts on git state, JSON log events, and nanosecond execution timelines. The
`services/dispat` module itself hosts no end-to-end tests. Add tests that need the real binary, Git process, scheduler,
or signals to the integration suite.

The Sonic client's local-chain tests need an EVM. They skip unless `DISPAT_TEST_ANVIL` names an Anvil executable,
and start a disposable loopback chain of their own when it does. CI runs them with `dispat exec chain-tests`, in a
job of the tests workflow and a lane of the release, together with the contracts' Foundry suite and a check that the
committed Go bindings match the contracts. Any `services/dispat` package that reads `DISPAT_TEST_ANVIL` joins that
run.
