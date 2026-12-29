import {DemoScene} from '@site/src/components/DemoScene';

# A control repository for many repositories

Use a control repository when one team coordinates releases across several Git repositories. It links the source
repositories as submodules and gives dispat one dependency graph. Each source keeps its own remote, ownership and
review process.

Choose where release decisions come from before writing the configuration:

| Mode | Release input | Where tags live | Use it when |
|---|---|---|---|
| [Source history](#source-history-mode) | Commits and tags in each source repository | In the source that owns the package | Source commits already describe what should release. |
| [Pointer history](#pointer-history-mode) | Control-repository commits that move submodule pointers | In the control repository | Sources do not use conventional commits, or the control team writes release decisions. |

For source history, start with [one control file](#one-control-file), then add
[imported configuration](#importing-source-configuration) if teams keep settings beside their code. For pointer
history, start with the [wrapper layout](#a-wrapper-folder) and its [configuration](#the-configuration).

If each repository should own its release policy and be able to start a combined release, use
[linked repositories](./choreographed-repositories.md) instead. That setup needs no control repository.

## Source-history mode

Set `polyrepo: true` or pass `--polyrepo` to read each linked source repository's own Git history. A non-empty
`configs` list or any `--configs` flag also enables the mode. dispat requires initialized submodules at the commits
pinned by the current control checkout and complete history in every repository.

Start the run from the control repository. It supplies the combined graph, shared release policy, locking and
directives that need to reach several repositories. Sources supply their package commits, tags and files. A source
needs a `dispat.yaml` only if you choose to import its configuration; the control file can declare its packages itself.

### One control file

This layout keeps every declaration central:

```text
platform/
  .gitmodules
  dispat.yaml
  sources/
    sdk/                 submodule named sdk-source
    api/                 submodule named api-source
    web/                 submodule named web-source
```

```yaml title="dispat.yaml"
polyrepo: true

spaces:
  libraries:
    path: sources/sdk/packages
  services:
    path:
      - sources/api/packages
      - sources/web/packages

dependencies:
  api: [sdk]
  web: [api]

commit:
  enabled: true
  push: true
  branch: main

repositoryOverrides:
  sdk-source:
    commit:
      enabled: true
      push: true
      branch: main
```

On CI every source is a detached submodule checkout, so each repository that pushes a release commit names the branch
it pushes to. `api-source` and `web-source` inherit the control's policy, `branch` included.

Package and space paths are relative to the control repository. dispat assigns each package to the Git repository
containing it, and all of the package must stay inside that repository.

This mode rejects a control-owned wrapper whose `src` or manifest path crosses into a source submodule: the history
and files would have different owners. The closest Git worktree containing both the package path and `src` must be
the assigned repository. A package inside an unlisted nested Git repository fails with `E331`; declare that
repository as a participating source first.

`.gitmodules` names are repository identities. In the example they are `sdk-source`, `api-source`, and `web-source`;
the reserved identity `control` refers to the control repository. URLs and mount paths can change without changing
that identity. Submodule names equal to `control`, including case variants such as `Control` or `CONTROL`, are
rejected with `E330` before the workspace is constructed.

### Importing source configuration

To keep package declarations in their source repositories, list the files to import explicitly:

```yaml title="dispat.yaml"
configs:
  - sources/sdk/release/dispat.yaml
  - sources/api/release/dispat.yaml
  - sources/web/release/dispat.yaml

dependencies:
  web: [api]
```

You can say the same for one run:

```sh
dispat --config dispat.yaml \
  --configs sources/sdk/release/dispat.yaml \
  --configs sources/api/release/dispat.yaml status
```

`--config` selects the one control file. `--configs` is repeatable and imports additional files. Paths in the control
file are relative to that file; flag paths start at the control root. Paths inside an imported file are local to the
source repository that owns it:

```yaml title="sources/api/release/dispat.yaml"
spaces:
  services:
    path: packages
```

An imported file becomes that source's configuration root. Its space files, in-folder package files and explicit
references then apply as they would in a local setup. Merely pointing a central declaration at a source folder does
not load those files. Import the source configuration when you want its local settings to apply.

Each imported source uses its own parser settings. Its `parser.quiet` controls whether that source's parser findings
are printed; `--quiet-parser` and `--quiet-parser=false` override every repository for the invocation. Diagnostics
identify their source repository alongside the commit. Quiet mode changes display only: the control configuration's
`commitErrors` policy still determines whether commit-message errors block the combined release.

Control-owned folders keep their ordinary configuration layers, `.dispatignore`, and `.dispatexclude` files. For a
centrally declared source path, those source-owned files do not change the central declaration or its change scope.
Import the source configuration explicitly when its local discovery policy should apply.

List every imported source at the control level. An imported source cannot use its own `configs` key to pull another
repository into the fleet; its ordinary `$ref` composition remains available inside that source.

Package names share one workspace namespace, so an imported `api` can satisfy a dependency declared centrally or in
another source. Spaces and version groups declared by an imported configuration remain local to their source. An
unqualified `--space services` or `--group platform` selects every matching local declaration across the fleet. A
fixed or partly shared space declared centrally keeps its ordinary monorepository identity across source owners. A
`versionGroups` entry declared in the control file can likewise version packages from several sources together.

You can mix this with source packages declared directly in the control file. Keep the declarations disjoint: importing
a second definition of the same package, or applying a `repositoryOverrides` commit policy to that imported source, is
a configuration conflict. Central participation still applies to an imported source; see
[Repository participation](#repository-participation).

### How commits reach packages

A source commit directly addresses only packages in that source. This applies to explicit names, globs, `*`, `.` and
changed-file attribution. From that initial set, `^`, `^^`, channel propagation and configured dependency propagation
can reach consumers anywhere in the combined graph.

A control commit can name packages across sources or use `*` for a fleet-wide hold, cancellation, channel transition
or release directive. dispat evaluates it against the source revisions pinned by that control commit.

Separate source histories have no reliable “newest” order. If two incomparable directives require one winner,
dispat fails instead of choosing by date. A later control directive can settle the choice against a known source
snapshot.

An applicable direct channel directive still takes precedence over propagated channels, even when the propagated
proposals come from incomparable source revisions. A directive that proposes no change, including an unmatched
transition, does not settle their conflict.

The control gitlink move itself is never a second source change in this mode. The source commit supplies release intent;
the pointer records which source snapshot the control revision observed.

### Optional providers

Use `external: true` for an edge whose provider is supplied only by some imported configurations:

```yaml
dependencies:
  api:
    - provider: sdk
      external: true
```

When `sdk` is absent, dispat reports and skips the edge. When it is present, the edge participates fully in validation,
cycle detection, propagation, release order, failure blocking, manifest reconciliation, `--consumers`, and scripts.
`dispat compute` preserves `external: true`; it does not erase the intent just because a provider is currently absent.
Only the provider-presence check is skipped: an invalid consumer, edge kind, or field still fails.

### When a boundary needs help

Within one source, a package's tags establish its stable and fresh pending windows. Across sources, dispat also
needs to know which provider revision a consumer release included.

A control release checkpoint proves that association only when all three conditions hold:

1. Its ordinary release-commit message names the exact consumer source tag.
2. That same commit moves the consumer gitlink to the commit behind the tag.
3. Its other gitlinks pin the provider revisions included in the release.

A matching pointer alone is not enough. Someone might add a tag to a commit that was pinned months ago, or leave the
consumer pointer unchanged while providers advance. dispat does not infer the association from dates. If the
checkpoint is missing, ambiguous or customized beyond what dispat can parse, state it explicitly:

```yaml
repositoryBaselines:
  - consumer: web
    releaseTag: web@2.4.0
    repository: api-source
    revision: 6f1a9f0d2b90c8f96a4d74dcb6568fd373b22c16
```

This says `web@2.4.0` incorporated `api-source` through that revision. `revision` resolves once to a full reachable
commit and is then tested by ancestry. Add one entry per consumer tag and source repository whose position cannot be
proven. Stable and prerelease tags need separate entries, and one consumer tag can have one tuple for each source
repository. Duplicate or conflicting entries with the same consumer, tag, and repository fail; list order and
timestamps never break a tie.

Tag-only releases are valid. They can make a later cross-repository boundary impossible to infer, in which case this
explicit tuple is the required recovery. It is configuration, not a new ledger or tag payload.

dispat resolves these boundaries only for repository histories that can affect the package. A consumer tag does not
need a control-repository boundary merely because the control repository exists. When no applicable control intent
affects that tagged package, a tag-only release remains usable. When an applicable explicit control directive must be
ordered across the tag, its control position needs the same ordinary checkpoint evidence or an explicit tuple with
`repository: control`; otherwise dispat reports `E333`.

### Repository commit policy

Source and control commits remain optional. dispat follows the effective `commit.enabled` value for each repository and
never creates an empty commit just to mark the run. With commits disabled, a successful package receives its normal tag
in the owning source repository, and with `push` on that tag is pushed to the source's remote. Such a tag-only release
records no gitlink transition, so the next release of a consumer in another repository needs an explicit
[`repositoryBaselines`](#when-a-boundary-needs-help) tuple, otherwise it reports `E333`.

Use `repositoryOverrides` when one source needs different commit behavior. Keys are exact `.gitmodules` names:

```yaml
commit:
  enabled: true
  push: false

repositoryOverrides:
  sdk-source:
    commit:
      enabled: true
      push: true
      remote: origin
      branch: main
```

Without `repositoryOverrides.sdk-source.commit`, the source inherits the entire control commit policy. With it, the
override replaces the whole object. Omitted fields use their normal defaults; for example, omitting `push` makes it
`false`. The two objects are not merged field by field.

Overrides apply to centrally configured sources. An imported source owns its commit policy in its imported root, so a
`commit` entry in `repositoryOverrides` for that same source is a configuration conflict rather than another override
layer. Participation stays centrally owned for every source, imported or not.

`commit.branch` names the existing branch that receives a release commit when a pinned source checkout is detached and
needs a branch push. A detached tag-only operation or local commit that pushes no branch does not need it. Branches are
never force-pushed.

Once the plan is known, and before any hook, build or publication, dispat verifies heads and push branches, then
checks record settings against the plan. The aggregate record policy refusal names the repositories and settings
that fail that check, such as a missing `commit.branch` for a required branch push (`E337`) or a source keeping
records local when a pushed control checkpoint needs them (`E340`). A configured `run.allowBranch` checks each
repository that will record and the entry even when it will record nothing. For a detached checkout, it checks
`commit.branch`. The earlier head and push-branch checks can refuse before that aggregate report. On refusal,
dispat attempts to return the acquired release locks. It still checks the exact records when writing them.

With `commit.push` enabled, dispat stops before publication with `E335` if two packages in the same repository
plan the same release tag. This also applies to tag-only pushes. Set
[`tagFormat`](./configuration/versions.md#tagformat) so the packages produce distinct tags.

When a source release writes files and commits them, dispat records and pushes that source result before moving the
control gitlink. A control commit can checkpoint the resulting gitlink transitions only after the source commit and
tags are reachable from the source remote. This prevents a control branch from pointing at a commit another checkout
cannot fetch. If control commits are disabled or no pointer changed, no checkpoint is forced.

Publication across the fleet is still non-atomic. Each successful package is tagged in its owner after publishing;
already recorded successes survive a failure, consumers of a failed provider stay blocked, and unrelated work may
continue. The next run reconstructs the remaining plan from the source tags reachable from each pinned head. A tag on a
source commit the control pin does not reach is not read. A recording error is reported separately and
never turns an unrecorded publish into a success.

A source with `commit.push` on gets a [publication receipt](./configuration/records.md#commit) on its remote as soon
as each of its packages publishes. Its release push atomically writes the tags and removes the receipt, including the
branch when release commits are enabled. A refused push leaves the receipt on the remote. If the receipt itself
cannot be written, the run reports `E335`, writes no record for that package and blocks its consumers.

With verification enabled and the authoritative receipt visible, the same checkout can retry a refused tag-only
push and finish its prepared tag without publishing the version again. If a refused branch push left the source
ahead of the control gitlink, a run from that checkout stops with `E330`. A fresh clone of the control repository
with every submodule at its pin can use the visible receipt to finish the record, as in [CI checkout](#ci-checkout).
It logs `W246` when it records the version at the receipt's commit. See
[when a record does not reach its remote](./choreographed-repositories.md#when-a-record-does-not-reach-its-remote)
for the retry conditions and the checks before clearing a stranded lock.

After interruption, dispat still records successful publications within its recording timeout. Source and control
commit/push hooks respect the interruption: running hooks are cancelled and later hooks are skipped while native
commits, tags, pushes, and required checkpoints finish.

If the source tag and revision were recorded but the control checkpoint commit failed, the error names the source,
full revision and tag. A rerun in the same checkout refuses the unpinned source. A fresh clone with every submodule at its pin, as in
[CI checkout](#ci-checkout), is refused too, because its gitlink still points before that revision: `E335` names the
package, the version and the recorded commit, because the source already records the version. The same refusal covers a fleet that commits in its
sources but not in the control repository: nothing moves the gitlink, so it has to be moved by hand. To repair it:

1. Inspect the source remote and confirm the recorded revision.
2. Commit or reconcile the control gitlink to that revision, or restore the source checkout to the intended committed
   pin.
3. Confirm that the control checkout and source pin agree before retrying.

Do not republish or force a checkpoint. dispat does not commit this repair for you, and consumers remain gated until
the pin agrees.

These steps cover a failed checkpoint commit only. Two other failures after publication need a different repair:

- **The source branch push was refused (`E335`).** If the refused push left the source ahead of the control gitlink,
  a rerun in that checkout stops with `E330` even after the remote accepts pushes again. Push the recorded source
  commit and its tag yourself, for example
  `git -C <source> push origin HEAD:<branch> <tag>`, then commit the control gitlink to that revision.
- **The control push was refused (`E335`).** The checkpoint commit exists locally and only its push is missing. Make
  the control remote accept the push, then rerun in the same checkout: the run pushes the waiting commits. A rerun
  while the remote still refuses publishes the next package and fails again.

The release lock covers the whole combined workspace, including active sources and standalone packages. Independent
per-repository locks do not make two fleet runs safe.

### Repository participation

`repositoryOverrides.<source>.enabled` states whether one source repository takes part in the run. An absent key means
`true`. An explicit `false` removes that repository's packages, commits, tags, baselines, scripts, records and locks
from the run. The exclusion is read from `.gitmodules` before any repository work, so a disabled source needs no
initialized checkout and is never inspected for history or pins, and an imported configuration under its path is not
loaded.

```yaml
repositoryOverrides:
  legacy-source:
    enabled: false
```

A space path inside a disabled source is excluded too. If all of a space's paths are excluded, the space and its
`packages` entries are dropped. The disabled source can therefore stay uninitialized while the rest of the fleet
releases.

Disabling a source does not transfer its files to the control repository. An explicit control package inside its path
is still refused as belonging to a nested repository. A space path discovers packages belonging to the folders'
owner; an explicit package path claims those files for the control repository. That is why the two declarations are
handled differently.

A required dependency on a package of a disabled repository is an error that names the excluded repository, because
that provider is no longer part of the composed workspace. A dependency declared `external: true` keeps the existing
skipped-provider behavior instead. A `repositoryBaselines` entry naming a disabled repository is refused for the same
reason.

A `repositoryOverrides` key that matches no `.gitmodules` name is refused whichever value it carries. A misspelled
exclusion would otherwise release the repository it was written to hold back.

The composition log names what participation decided before any repository work starts: `polyrepo workspace composed`
lists the participating repositories and the excluded ones, and one `repository excluded from the release` line follows
for each exclusion.

### Keeping the plan fixed during release

Before parsing history, dispat captures each participating head and relevant release tag. It checks every source head
against its control gitlink and keeps that exact revision as the initial planning boundary.

After all imported and control `beforeAll` hooks finish, dispat checks the whole fleet again. A changed head, relevant
tag or source pin fails with `E330` before package work starts. The plan cannot combine the earlier and later states.

dispat checks again after each package's `beforePublish` hook, immediately before its publish command. That check
covers:

- The package's repository and every repository reached through its transitive providers and shared version groups.
  This includes a fixed-group member in another source even without a dependency edge.
- The control repository, if the plan used an applicable explicit control directive, including a hold or cancellation,
  or if an enabled control checkpoint will record the package.

A change in an unrelated source does not stop this package. A relevant change fails it before publication, and normal
dependency rules stop its consumers from publishing from the stale plan.

A native dispat record step may intentionally advance the owning source during the same run. It must export the exact
full lowercase 40- or 64-hex source commit as
[`PACKAGE_<KEY>`](./reference/environment.md#script-artifacts); dispat admits only that package's exact commit and release
or alias tags. Direct `git commit` or `git tag` calls in build and hook scripts that do not export this exact commit pin can
cause `E330`. Use the native record and publish steps to produce the commit and export when a nested command must
advance release state.

The outer release shares accepted source pins with nested commands through private coordination data for that run.
This lets an already-running command validate a source revision recorded elsewhere in the same release. The
coordinator accepts exact source identities and full exported commits, is bound to the same control root and
configuration, and is deleted when the run ends.

This temporary data is not a baseline, release record, tag payload or recovery ledger. Later runs reconstruct state
from durable source tags and control checkpoints.

Packages in one source publish and record in a deterministic repository order. That ordering does not create
dependency failure edges; it only prevents two packages from observing a half-recorded source transition. Packages in
different repositories can still publish concurrently.

When locking is enabled, dispat acquires the remote release lock in every participating repository in exact
repository-name order and releases those locks in reverse. The reserved `control` identity is ordered like any other
name; it is not forced to the front. Within one dispat process, native Git transactions are serialized per repository:
a transaction that touches several worktrees takes them in canonical Git common-directory order, takes linked worktrees
of one repository once, and gives them back in reverse. Hooks and scripts run outside those transactions.

The control configuration owns the lock policy. Only its `unsafeDisableLock`, or the environment variable
`DISPAT_UNSAFE_DISABLE_LOCK`, can allow a source release without its lock. An imported source's `unsafeDisableLock`
is ignored; one warning names the setting and affected repositories. This keeps one source from weakening the fleet's
locking policy. In a [linked peer fleet](./choreographed-repositories.md), each peer instead owns its own lock setting.

The fleet lock coordinates dispat runs, and the per-repository serialization covers one process only. Neither can
exclude every process that can write the Git worktrees. Git's own lock files refuse a conflicting writer of the index
or of a ref, and every transaction re-proves the revision it records before it writes. The checks detect relevant
changes visible before publication; they do not make publication atomic with an arbitrary external writer after the
final check.

### Using `--since` across the fleet

When `--since` names a control revision, dispat reads the gitlinks at that revision and evaluates each source from its
then-pinned commit to its current pinned head:

```sh
dispat run tests --since origin/main --consumers
```

Each source commit is parsed once. The pointer transitions establish the source ranges and do not also count as package
changes. `--since all` keeps its usual meaning and selects every package.

Every command started at the control root sees the same combined workspace. Package scripts run in their package
folders, and nested hooks retain both the source repository context and the combined graph. A command started inside
an imported source's folder is different: it finds that source's own configuration and runs that repository alone,
with no fleet lock and no control checkpoint. Start every fleet command at the control root.
Nested release steps exclude the current run's tags only from their owning repositories when reconstructing the plan.
An identically named tag in another source remains that source's published baseline.

### CI checkout

Fetch full control and source history and initialize every submodule at its pinned commit:

```yaml
- uses: actions/checkout@v4
  with:
    fetch-depth: 0
    submodules: recursive
    token: ${{ secrets.FLEET_TOKEN }}
- run: dispat --polyrepo status --require-release
- run: dispat --polyrepo release
```

Use the same control file, imported files, flags, checkout, and credentials for the status gate and release. Private
submodules need a token that can read them. A shallow, missing, uninitialized, or unpinned source fails before a plan
can be trusted.

## Pointer-history mode

Leave `polyrepo` and `configs` unset to use the control repository's history alone. This mode is useful when linked
repositories do not carry conventional commits or when the control team wants to author every release decision. The
linked repositories need no dispat configuration, commit convention, or release job.

### The shape

```text
platform/                       the control repository
  dispat.yaml                   every configuration, in one file
  tools/sync.sh                 the script that moves the pointers
  libs/
    sdk/
      CHANGELOG.md              written here, by dispat
      src/                      submodule -> github.com/acme/sdk
  services/
    api/
      CHANGELOG.md
      src/                      submodule -> github.com/acme/api
    web/
      CHANGELOG.md
      src/                      submodule -> github.com/acme/web
```

The layout has three parts:

- **The control repository** is a normal dispat monorepo. `libs` and `services` are spaces, `sdk`, `api` and `web` are
  packages, and each package is a folder like any other.
- **The linked repositories** keep their existing source and workflow. They need no `dispat.yaml`, commit convention
  or dispat release job.
- **The pointer** is what a git submodule actually is: a single entry in the control repository recording which commit
  of the linked repository this checkout uses.

### Why it works

Git does not store a submodule's files in the parent repository. It stores one entry, at the submodule's path, holding
a commit hash. Move a linked repository forward by making an ordinary commit in the control repository that changes
exactly one path:

```console
$ git -C services/api/src fetch origin && git -C services/api/src checkout origin/main
$ git add services/api/src
$ git commit -m "feat(api): a health endpoint"
$ git show --name-only --format="%s" HEAD
feat(api): a health endpoint

services/api/src
```

The changed path, `services/api/src`, is inside the `api` package. dispat therefore treats this pointer move as a
change to `api`, just as it would a file edit. The commit supplies the version bump and changelog text, and normal
propagation and build ordering apply.

The animation below moves the `sdk` pointer, and `feat(sdk)^` releases `sdk` and its consumer `api` from the control
repository.

<DemoScene name="polyrepo" />

Scopes work the way they do everywhere else. The commit above did not need its `(api)` scope at all. A commit with no
scope is attributed to the packages whose folders it touched, so a bare `fix: pick up the latest api` reaches the same
package. Writing the scope is still worth it because it makes the log readable.

### What you get back

- **One dependency graph across repositories.** Declare an edge from `api` to `sdk` once in the control repository,
  whatever repositories the two live in.
- **Releases in topological order.** The library publishes before the service that consumes it, and unrelated packages
  publish in parallel.
- **Propagation.** Bump every repository that depends on a breaking change in one repository, in the same run.
- **A version, a changelog and a tag per linked repository**, all independent of each other.
- **One pipeline** instead of one per repository.
- **Selective work.** Run [`dispat run --since`](./cli/run.md) and [`dispat if --changed`](./cli/if.md) to narrow a job
  to the packages a pointer bump reached. The pipeline cost follows the change and not the size of the fleet.

Here, `api` depends on `sdk`, and a commit moves the `sdk` pointer. The `^`
[reach directive](./reference/commits.md) also requests releases for its direct consumers:

```console
$ git commit -m "feat(sdk)^: a retry policy for every client call"
$ dispat status
09:31:07 INF ● changed bump=minor channel=stable dueToProviders=[] ownCommits=1 package=sdk reason=direct space=libs version="0.0.0 -> 0.1.0"
09:31:07 INF ● changed bump=patch channel=stable dependsOn=["sdk"] dueToProviders=["sdk"] ownCommits=0 package=api reason="propagated from sdk" space=services version="0.0.0 -> 0.0.1"
09:31:07 INF unchanged channel=stable package=web space=services version=0.0.0
09:31:07 INF release plan ready held=0 packages=3 releasing=2
```

The plan releases `sdk` and `api`; `web` is unchanged.

### What stays separate, and why that is the point

The versions live in the control repository. The tags are its tags, the changelog files are its files, and its history
is the release history. The linked repositories keep their own history and their own tags untouched.

Source teams can keep their current pull-request and review process. They do not need to adopt dispat's commit
convention or configuration; the control team owns those decisions.

The tradeoff is in the release notes: **dispat sees the pointer-bump commit, not the source history behind it.** Its
message must describe the changes you want recorded. [Where the version comes from](#where-the-version-comes-from)
shows how to write that message by hand or generate it from the source log.

### Two layouts

Choose a wrapper if the control repository should commit changelogs and package configuration. Mounting the submodule
directly as a package is flatter, but generated files then belong to the source repository.

#### A wrapper folder

Make the package a folder the control repository owns, and place the submodule inside it, conventionally at `src`:

```text
services/api/            the package
  CHANGELOG.md           the control repository's file
  src/                   submodule -> github.com/acme/api
```

The wrapper matters because **a parent repository cannot commit files inside a submodule**. `git add services/api/src`
stages only the pointer. Edits inside the submodule stay in that source's working copy.

Put changelogs, package configuration and other release-generated files in the wrapper so the control release commit
can stage them:

```console
$ git show --stat HEAD
commit 4b30761ce873ec6b9608eea50b982be86e7de126

    chore(release): sdk@0.1.0, api@0.0.1, web@0.1.0

 libs/sdk/CHANGELOG.md     |  8 ++++++++
 services/api/CHANGELOG.md |  7 +++++++
 services/web/CHANGELOG.md | 15 +++++++++++++++
 3 files changed, 30 insertions(+)
```

Two things to know about a wrapper:

- The wrapper has no manifest of its own. Set [`autoVersion.manifests: "all"`](./configuration/autoversion.md) when you
  want the manifests inside the submodule reconciled. The default, `root`, looks only at the wrapper's own folder and
  finds nothing there.
- State the package name with [`manifestNames`](./configuration/packages.md) if a package needs to be known by the name
  its manifest uses rather than its folder name.

Optionally add `src: src` to the package. That narrows what counts as a change to the submodule pointer alone. Editing
the wrapper's own files does not trigger a release. The pointer still counts because its path is exactly the folder
`src` names.

#### The submodule as the package

Mount the submodule directly as the package folder:

```text
services/api/            submodule -> github.com/acme/api
```

This removes one folder level, with two consequences:

**The changelog would be written inside the linked repository.** dispat writes a package's changelog in the package
folder, which is now the submodule. The file is created in the linked repository's working copy, and no commit in the
control repository can pick it up:

```console
$ dispat release
09:31:07 INF summary channel=stable package=api status=published tag=api@0.1.0 took=0.4s version="0.0.0 -> 0.1.0"
$ git status --short
 ? services/api
$ git -C services/api status --short
?? CHANGELOG.md
```

The file exists, nothing tracks it, and the next checkout throws it away. This layout means setting
`changelog: {enabled: false}` and using the GitHub release as the record instead.

**A file in the linked repository can change dispat's behaviour.** dispat reads a `dispat.yaml` from a package's own
folder as a configuration layer. Under this layout that folder belongs to another team, who do not know they own a
dispat config file. dispat reads a file that happens to be named that way, and refuses outright one declaring `spaces`
or `packages`.

#### Choosing

|                                            | A wrapper folder                     | The submodule as the package        |
|--------------------------------------------|--------------------------------------|-------------------------------------|
| Where the changelog lands                  | the control repository, committed    | inside the submodule, uncommitted   |
| What the release commit can stage          | everything the release wrote         | the pointer only                    |
| Can a file in the linked repository affect dispat | no                            | yes, its own folder is a config layer |
| Extra folder to explain                    | yes, one per package                 | no                                  |
| Manifest discovery                         | needs `manifests: "all"`             | works by default                    |

Take the wrapper unless you have decided you do not want changelog files at all. The rest of this page uses it and
notes where the flat layout differs.

### The configuration

Write one file for the tree at the top of this page:

```yaml
scripts:
  npm-login: npm config set //registry.npmjs.org/:_authToken $NPM_TOKEN
  build: npm --prefix src ci && npm --prefix src run build
  publish: npm --prefix src publish --access public

spaces:
  libs:
    path: libs
    flow:
      login: [npm-login]
      build: [build]
      publish: [publish]
  services:
    path: services
    flow:
      login: [npm-login]
      build: [build]
      publish: [publish]

dependencies:
  api: [sdk]

commit:
  enabled: true
  push: true
```

`--prefix src` points npm at the submodule inside each wrapper. With the flat layout, use plain `npm ci` and
`npm publish` because commands already run in the submodule. The rest is an ordinary dispat configuration.

Set `commit.enabled` to write the release commit that carries the changelog entries. Set `commit.push` to send it and
the tags to the control repository's remote. The pointers themselves were committed earlier by whoever moved them.

### Where the version comes from

The pointer-bump commit supplies release intent. You can write it during review, have source CI request it, or generate
it from the source log. These approaches can be used together.

#### Someone moves the pointer

A person, or a bot such as Renovate, opens a pull request in the control repository. This pull request moves one
submodule forward and describes it:

```sh
git -C services/api/src fetch origin
git -C services/api/src checkout origin/main
git add services/api/src
git commit -m "feat(api): a health endpoint"
```

Start here if pointer updates are infrequent. A reviewer can check both the selected revision and the release message
without any additional tooling.

#### The linked repository asks for a release

The linked repository's own CI tells the control repository what happened on merge to its main branch. It sends a
`repository_dispatch` event carrying the package name and the bump it wants:

```yaml
- name: Ask the control repository to release
  run: |
    gh api repos/acme/platform/dispatches \
      --field event_type=bump \
      --field 'client_payload[package]=api' \
      --field 'client_payload[bump]=minor' \
      --field 'client_payload[summary]=a health endpoint'
  env:
    GH_TOKEN: ${{ secrets.PLATFORM_TOKEN }}
```

A workflow in the control repository receives it, moves the pointer, and commits `feat(api): a health endpoint`. This
is the only option that puts anything in the linked repository. It is a few lines that never mention dispat.

#### A sync job writes the commit

For frequent updates, a scheduled sync job can fetch each source and generate the pointer-bump message from its log.
The script below preserves conventional commit types and treats other subjects as fixes.

```sh title="tools/sync.sh"
#!/bin/sh
# Move one linked repository forward and write the commit dispat reads.
#
#   tools/sync.sh <package> <folder> [branch]
#
# Exits 0 without committing when the linked repository has not moved.
set -eu

name=$1
dir=$2
branch=${3:-main}

old=$(git rev-parse "HEAD:$dir")
git -C "$dir" fetch --quiet origin "$branch"
new=$(git -C "$dir" rev-parse FETCH_HEAD)

if [ "$old" = "$new" ]; then
	echo "$name: already up to date"
	exit 0
fi

git -C "$dir" checkout --quiet "$new"
git add "$dir"

# One dispat unit per upstream commit, units separated by a --- line. A
# conventional commit keeps its type and gets the package name as its scope;
# anything else becomes a fix, so it still lands in the changelog.
message=$(
	git -C "$dir" log --no-merges --reverse --format=%s "$old..$new" |
		awk -v name="$name" '
			NR > 1 { print "---" }
			{
				if (match($0, /^[a-z]+(\([^)]*\))?!?: /)) {
					header = substr($0, 1, RLENGTH)
					type = header
					sub(/[(!:].*$/, "", type)
					bang = (header ~ /!/) ? "!" : ""
					print type "(" name ")" bang ": " substr($0, RLENGTH + 1)
				} else {
					print "fix(" name "): " $0
				}
			}
		'
)

git commit --quiet --message "$message"
echo "$name: $(git rev-parse --short "$old") -> $(git rev-parse --short "$new")"
```

The part that makes this work is the `---` line. A dispat commit message can carry
[many units in one commit](./reference/commits.md), each with its own type and scope. A single pointer bump covering
three upstream commits becomes three units. It versions as if all three had been made in the control repository.

Here is the script against a linked repository whose team writes conventional commits sometimes and plain sentences the
rest of the time:

```console
$ ./tools/sync.sh web services/web/src
web: cc906dd -> 8ecceef
$ git log -1 --format=%B
feat(web): a keyboard shortcut menu
---
fix(web): fix broken links in the footer
---
perf(web): preload the hero image
```

The middle subject has no conventional type, so the script labels it as a fix. Review that fallback against your
release policy. It produces this plan and changelog:

```console
$ dispat status
09:31:07 INF unchanged channel=stable package=sdk space=libs version=0.1.0
09:31:07 INF unchanged channel=stable dependsOn=["sdk"] package=api space=services version=0.0.1
09:31:07 INF ● changed bump=minor channel=stable dueToProviders=[] ownCommits=3 package=web reason=direct space=services version="0.1.0 -> 0.2.0"
09:31:07 INF release plan ready held=0 packages=3 releasing=1
$ dispat preview --changelog
## web@0.2.0 (stable)

### Features

- a keyboard shortcut menu


### Fixes

- fix broken links in the footer

- preload the hero image
```

The generated control commit now carries all three upstream subjects into release planning and notes.

Run one job per package, or loop over them and let a single commit cover several packages. The units in one commit may
carry different scopes, so one sync commit can release the whole fleet.

#### Settings this implies

Configure three settings for a control repository that copies text from elsewhere, whichever way the message gets
written:

```yaml
parser:
  maxDescriptionLength: -1
  propagation:
    depth: 1

nonPackageScopes: [release, sync]
```

- `parser.maxDescriptionLength: -1` turns off the long-description warning. Upstream subject lines were not written to
  dispat's 100 character limit, and there is no point being told so on every release.
- `parser.propagation.depth: 1` makes a bump reach direct consumers without a `^` directive. Generated messages cannot
  decide the intended reach, so choose the default here. Use `all` for every transitive consumer, or keep the default
  `0` to require an explicit propagation request.
- `nonPackageScopes` should name whatever scope your own bookkeeping commits use. This ensures a `chore(sync):` commit
  is not reported as naming a package that does not exist. `release` is in the default list and must stay.
- The default `commitErrors: warn` lets the release continue if a generated unit cannot be parsed; that unit is
  excluded. Use a stricter policy only if you want such a message to block the release.

### Building and publishing

Run the build and publish commands centrally, or have the control repository wait for each source's existing pipeline.

#### The control repository builds

The `flow` in the control repository holds the build and publish commands. They run against the checked-out submodule.
This is the configuration shown above: `npm --prefix src ci`, `npm --prefix src publish`.

Everything in [Examples](./examples/README.md) applies unchanged because from dispat's point of view these are ordinary
packages in ordinary folders. `flow.login` runs once per space, so one registry login covers every package in it.
`DISPAT_NEW_VERSION` and the rest of the [script environment](./reference/environment.md) are there as usual.

Use this model when a few shared scripts can build and publish the repositories. Source repositories then need no
separate dispat release workflow.

#### The control repository triggers each pipeline

Compute the version and ordering in the control repository and then hand off if a linked repository has a build that
only it knows how to run:

```yaml
scripts:
  publish: |
    gh workflow run release.yml --repo acme/$DISPAT_PACKAGE \
      --field version=$DISPAT_NEW_VERSION
    gh run watch "$(gh run list --repo acme/$DISPAT_PACKAGE \
      --workflow release.yml --limit 1 --json databaseId --jq '.[0].databaseId')" \
      --repo acme/$DISPAT_PACKAGE --exit-status
```

The script must wait for the actual publication and return its result. Tags, changelogs and waiting consumers all
depend on that exit status; successfully dispatching a workflow is not enough.

The control repository still owns ordering, versions and records. Each source keeps its own pipeline, and the control
job waits for it to finish.

#### Making the release visible in the linked repository

The tag and the changelog live in the control repository, which is not where a user of the linked repository looks. Add
three optional settings, each independent of the others:

- **Put the GitHub release on the linked repository.** Set `github.owner` and `github.repo` as per-package overrides:

  ```yaml
  packages:
    api:
      github:
        owner: acme
        repo: api
  ```

  The release, its notes, and its assets then appear on `acme/api`, created with the same token.

- **Tag the linked repository too**, from a publish script:

  ```sh
  git -C src tag -a "v$DISPAT_NEW_VERSION" -m "v$DISPAT_NEW_VERSION"
  git -C src push origin "v$DISPAT_NEW_VERSION"
  ```

  Those tags are the linked repository's own. dispat never reads them, so they cannot confuse the version it computes.

- **Point dispat's own tag at a commit a script produced.** Write `PACKAGE_API=<hash>` to `$DISPAT_ARTIFACT` (the package
  name uppercased) if a release script creates a commit somewhere. This moves the tag and the GitHub release onto that
  commit instead of the release commit. See [script artifacts](./reference/environment.md#script-artifacts).

### Dependencies across repositories

Declare cross-repository dependencies in the control file using ordinary package names:

```yaml
dependencies:
  api: [sdk]
  web: [sdk]
```

You do not have to write them by hand. Run [`dispat compute`](./cli/compute.md) to read the manifests inside the
submodules and find the edges automatically:

```console
$ dispat compute
+ add     api -> sdk (dependencies)  services/api/src/package.json dependencies "@acme/sdk": "^0.0.0"

1 suggestion(s); apply all with --write, choose with --interactive
```

The scanner found the dependency in the submodule's `package.json` and proposed the corresponding release edge.

#### One caveat: writes inside a submodule

[Automatic version reconciliation](./configuration/autoversion.md) updates a consumer's manifest so its range points at
the provider's new version. Under a wrapper layout it needs `manifests: "all"` to see manifests inside the submodule at
all.

The updated manifest belongs to the source repository, so the control repository cannot commit it. The build sees the
edit, but you must decide whether to keep it only for that build or record it in the source:

- **Let it be a build-time edit.** Keep `autoVersion` on so the build resolves against the version being released. Let
  each linked repository update its own ranges the way it already does, usually with Renovate or Dependabot. This keeps
  the linked repositories in charge of their own manifests.
- **Push the edit back.** Have a publish script commit the manifest change in the submodule and push it:

  ```sh
  git -C src commit -am "chore: reconcile dependency ranges" && git -C src push origin HEAD:main
  ```

  Choose this when the manifests should be the source of truth and the linked repository has no bot of its own.

### Starting from versions already published

If the sources have already shipped, copy their current release versions into `initials`. The new control repository
has no release tags of its own from which to infer those baselines:

```yaml
initials:
  sdk: 2.3.1
  api: 1.8.0
  web: 0.14.2
```

The next release of `sdk` then continues from `2.3.1`. Run `dispat compute --write` to fill this block in from the
manifests it finds. [Adopting dispat](./examples/adopting.md) walks the whole procedure with transcripts.

### The release job

Configure the one pipeline the whole fleet needs. Check out the submodules, and fetch the complete history, because
dispat reads tags and commits:

```yaml
name: release
on:
  push:
    branches: [main]

jobs:
  release:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          submodules: recursive
          token: ${{ secrets.FLEET_TOKEN }}
      - uses: yohimik/dispat@v1
      - run: dispat release
        env:
          GITHUB_TOKEN: ${{ secrets.FLEET_TOKEN }}
          NPM_TOKEN: ${{ secrets.NPM_TOKEN }}
```

Two details are specific to this pattern. `submodules: recursive` is required. Without it, the package folders are
empty and nothing builds. `token` has to be a token that can read the linked repositories. The automatic `GITHUB_TOKEN`
is scoped to the repository running the job, so private submodules fail to clone with it.

In pointer-history mode, the [release lock](./reference/releasing/release-lock.md) is a tag on the control repository's
own remote. Source-history mode instead acquires that lock in every participating repository as described above. Two
runs of this job cannot overlap, and unrelated repositories outside the configured fleet are unaffected.

Add the sync job beside it if you are generating the bump commits:

```yaml
name: sync
on:
  schedule:
    - cron: '0 * * * *'
  workflow_dispatch:

jobs:
  sync:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          submodules: recursive
          token: ${{ secrets.FLEET_TOKEN }}
      - run: |
          git config user.name "dispat sync"
          git config user.email "sync@acme.example"
          ./tools/sync.sh sdk libs/sdk/src
          ./tools/sync.sh api services/api/src
          ./tools/sync.sh web services/web/src
          git push
```

The identity lines are not optional. A runner has no git user configured, and the script commits. The push lands on
`main`, which starts the release job above.

### What to watch for

- **The pointer-bump message is the release input.** Review its type, scope and notes; source history is not read
  automatically in this mode.
- **A checkout without submodules produces empty folders.** The pointers are in the history either way, so the plan
  comes out identical and nothing warns. The failure arrives later when a build finds nothing to build. Use
  `submodules: recursive` in every job, including the ones that only run `dispat run` or `dispat if`.
- **A shallow clone breaks the plan.** dispat counts commits since a tag, so the control repository needs its full
  history.
- **`revertOnFail` does not clean inside a submodule.** `git clean` refuses to descend into one. A failed package can
  leave the linked repository's working copy modified. This does not matter on an ephemeral CI runner. Reset the
  submodules at the start of the job on a long-lived runner.
- **A space `path` cannot point outside the repository.** Relative paths that escape the root are refused. This is
  exactly why the link is a submodule. It brings the code inside the checkout rather than reaching outside it.
- **A linked repository that is itself a dispat monorepo does not merge.** Put it in a wrapper where its config file is
  never read. Alternatively, exclude the folder with [`.dispatexclude`](./examples/layout.md). Do not mount it as a
  package and hope the two configurations agree.
- **Relative submodule URLs resolve against the control repository's remote.** `git submodule add ../api.git` can be
  useful when repositories share an owner. Use absolute URLs when that relationship would be unclear.

## See also

- [A choreographed fleet](./choreographed-repositories.md) for the same combined graph with no control repository.
- [Distributed execution](./distributed-execution.md) for running the builds of one release on several machines.
  Execution links are not fleet links: an `execution.choreographers` entry names a machine that runs commands, while a
  repository link names a history the plan reads. A composed workspace's repositories are read in one plan on the
  orchestrator whatever the pool looks like, and a linked repository's own `execution` object is never consulted.
- [One repository or many](./monorepo.md) for the underlying decision, and for what changes if you ever do merge the
  repositories properly.
- [Adopting dispat](./examples/adopting.md) for deriving the graph and the starting versions from manifests.
- [Keeping configuration beside the code](./examples/layout.md) for splitting a growing control repository into per
  space and per package files.
- [dependencies](./configuration/dependencies.md) and [the compute command](./cli/compute.md) for the edges.
- [Examples](./examples/README.md) for the build and publish commands of your ecosystem, all of which apply unchanged.

See [From one package to many](./examples/one-to-many.md) to add deliverables while preserving existing package identities and release history.
