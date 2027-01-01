import {DemoScene} from '@site/src/components/DemoScene';

# Spaces

A space groups packages that share build and publish settings. Set `path` to one folder or a list of folders. Each
direct subfolder becomes a package named after that folder, unless [`.dispatexclude`](#dispatexclude) excludes it.

Start with [stages and hooks](#stages-and-hooks) to choose what runs, then
[the provider relation](#the-provider-relation) to control dependency ordering.
Use [`versioning`](#versioning) when packages need to share a version.

For an exception affecting one package, add a [`packages` entry](./packages.md). For a package outside every space,
use a [standalone entry](./packages.md#standalone-packages-path).

A space may be rooted at the repository itself with `path: .` (or `path: ./`), in which case its packages are the
repository's top-level folders. The same rules decide what a package is there: hidden folders are skipped, and a
[`.dispatexclude`](#dispatexclude) at the top of the repository names the folders that are not packages. Nothing may
be listed beside the root, because every other folder is already inside it and no folder may belong to one space
twice. A space rooted there is not a narrowing either: running a command at the top of the repository still covers
every package.

## Space options

| Key                     | Type                     | Required   | Description                                                                                                                                                                                                                                                                                                                                                                             |
|-------------------------|--------------------------|------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `path`                  | string or `[string, ...]` | yes        | One folder, or a list of folders, relative to the root, `.` included. Every direct sub-folder of every listed folder is a package named after it (hidden folders are skipped, and [`.dispatexclude`](#dispatexclude) excludes more). Package names must be unique across all spaces and across the folders of one space. Listed folders must not repeat or contain one another, so a space rooted at the repository lists nothing beside it. The first folder is the space's primary one. The [login script](#flowlogin) runs there, and [`dispat exec --in space:`](../cli/exec.md) resolves there.                                                    |
| `isBuildWaitingPublish` | bool or object           | no (false) | What the consumers of this space's packages wait for, and what a failed package of this space does to them. `false` (the default) lets a consumer build as soon as the provider is built; `true` holds its version and build stages until the provider is *published*. The object form adds a third relation and lets the failure rule be stated separately. See [The provider relation](#the-provider-relation). Under all three a consumer's own publish waits for the provider's publish. |
| `publish`               | object                   | no         | Publication policy inherited from the root through the space and package. `orderKinds` selects manifest edges that order records; `blockingKinds` selects edges that can propagate a failed provider. `adoptPublished` controls identity-verified adoption of an already published version. |
| `revertOnFail`          | bool                     | no (false) | When `true`, dispat rolls back all local changes inside the package folder if the package fails at any stage, or is skipped after its version stage already modified files. Tracked files are restored from HEAD, and untracked files are removed. With [release commits](./records.md#commit) enabled, a skipped package's folder is restored this way whether or not the setting is on, unless the folder is the repository root or holds another package's folder. A failed package keeps this setting's rule, except that its tracked files are restored when the release commit's shared `commit.include` paths are re-synchronized. See [What a failed run leaves in the working tree](../reference/releasing/recovery.md#what-a-failed-run-leaves-in-the-working-tree). |
| `publish`               | object                   | no         | What a release does beyond running the publish stage: whether a version the destination already holds is adopted as this release, and how its identity is checked. See [`publish`](#publish). |
| `flow`                  | object                   | no         | What the space runs at which stage. See the table below.                                                                                                                                                                                                                                                                                                                                |
| `tagFormat`             | string                   | no         | Overrides the repository-wide [`tagFormat`](./versions.md#tagformat) for this space.                                                                                                                                                                                                                                                                                                    |
| `versioning`            | string                   | no         | How much of the version the space's packages hold in common. Valid values are `independent` (default), `fixed`, `fixedSparse`, `fixedMajorMinor`, `fixedMajorMinorSparse`, `fixedMajor`, `fixedMajorSparse` or `none`. See [`versioning`](#versioning). This is mutually exclusive with `versionGroup`.                                                                                                                  |
| `versionGroup`          | string                   | no         | Joins the space's packages to a shared-versioning group by name. This names a top-level [`versionGroups`](#versioning-groups) entry, or another space whose own versioning is shared. The group's versioning mode is authoritative, so a space naming one must not set `versioning` itself.                                                                                                        |
| `scripts` | map name → command, command list or script group | no | Named scripts and groups for this space’s packages. They override file definitions by name. See [Scripts and dispat run](#scripts-and-dispat-run). |
| `autoVersion`           | object                   | no         | Native manifest rewriting at the version stage. dispat itself reconciles declared workspace ranges and the package's own version, in every [manifest format it reads](../editing/manifests.md#supported-formats), before any `flow.version` script. Absent means off. See [`autoVersion`](./autoversion.md).                                                                                 |
| `autoPropagate`         | object                   | no         | `autoVersion` under the propagate stage's name, with the same options. A space states one of the two, and a level stating either replaces both. See [Two names for one block](./autoversion.md#two-names-for-one-block). |
| `autoSign`              | object                   | no         | The sign stage's native write of each package's own version into its own manifests, before the version stage and the build. With it on, `autoVersion` writes dependency ranges and replace rules alone. Absent means off. See [`autoSign`](./autosign.md). |
| `env`                   | map name → value         | no         | Fixed environment variables for every script of the space's packages, its login script included. These merge over the top-level map key by key. See [Static env](./env.md).                                                                                                                                                                                                     |
| `custom`                | object                   | no         | Free-form data dispat never reads. See [`custom`](./custom.md).                                                                                                                                                                                                                                                                                                                   |
| `changelog`             | object                   | no         | Changelog options for this space's packages. These overlay the top-level object field by field, and a package's own overlay sits on top. See [`changelog`](./records.md#changelog).                                                                                                                            |
| `github`                | object                   | no         | GitHub release options for this space's packages, overlaying the top-level object field by field. See [`github`](./records.md#github).                                                                                                                                                                  |
| `src`                   | string                   | no         | Scope folder for this space's packages, resolved against each package's own folder. See [What counts as a change](./change-scope.md#src-only-this-folder-is-the-package).                                                                                                                              |
| `ignore`                | array of strings         | no         | Change-scope ignore patterns for this space's packages, added to the repository's. See [What counts as a change](./change-scope.md#ignore-everything-except-these).                                                                                                                                    |
| `buildArtifacts`          | array of strings         | no         | The folders this space's builds leave behind, as literal slash-separated paths relative to each package folder, ignored files included. They are what [distributed execution](../distributed-execution.md#build-artifacts-as-inputs) captures from the node that built them and installs on the nodes that consume them. A level replaces the list whole, and an explicit empty list opts out. A root is installed by replacing the folder it names, so it may not be the package folder itself, may not sit inside another root, and may not hold another package's folder. Nothing else about a release reads the key. |
| `buildPlatforms`        | array of strings         | no         | The node platforms this space's builds may run on, as `os/arch` in Go's spelling (`linux/amd64`). Empty or absent means any node. With `runOnly: both`, a compatible orchestrator or choreographer can build the package. A choreographer-only build can wait for an authorized late join. For work eligible for delegation, preflight refuses with `E225` if no eligible node matches and the work cannot wait for late admission. |
| `runOnly`               | string or `[string, string]` | no     | Placement as one value or a `[build, publish]` pair. Build accepts `both` (the default), `choreographer` or `orchestrator`; publish accepts `both` or `orchestrator` and always runs on the orchestrator, with or without `flow.login`. Scalar `choreographer` is refused; use `[choreographer, orchestrator]`. See [Where a stage runs](../distributed-execution.md#where-a-stage-runs). |
| `concurrency`           | int or `[int, int]`      | no         | Stage-budget **weight** for this space's packages. This has the same meaning as a package's own weight and not the top-level budget. See [Package weights](./packages.md#package-weights-concurrency).                                                                                                                  |
| `dependencies`          | map consumer → providers | no         | Consumer → provider edges written next to the space they describe, in the same shape as the top-level [`dependencies`](./dependencies.md). Every edge must touch this space. See [the space's `dependencies`](#the-spaces-dependencies).                                                                                                                                          |
| `packages`              | map name → entry         | no         | Per-package configuration for this space's own packages, in the same entry shape as the top-level [`packages`](./packages.md) map. See [the space's `packages` map](#the-spaces-packages-map).                                                                                                                                                                                          |

You can write every option except `path`, `packages` and `dependencies` at the top level. That value becomes the
default for every space. See [Where a setting can live](./README.md#where-a-setting-can-live). A space inherits the
top-level value unless it states its own.

Put settings for one package in a `packages` map, either inside the space or at the root. Settings directly on the
space apply to all its packages. To keep space-wide settings beside the code, use a
[space configuration file](#the-space-configuration-file).

## Stages and hooks

The space's `flow` object configures stages, hooks and [named stage groups](#named-stage-groups).
For a stage or hook, pass a script name or an array of names. See the [sequence rules](./scripts.md).
For each name dispat checks the running package's `scripts`, then the space's, then the file's.
Writing `flow.build: build` can mean a single shared command or a different command per package, depending on where you write `build`. See
[`scripts` and `dispat run`](#scripts-and-dispat-run). A stage entry also accepts an object that names the scripts
under `script` and gives the stage a `label` and a place in the order (see [the order of the
stages](#the-order-of-the-stages)). You can define [stages of your own](#stages-of-your-own) alongside the
built-in stages.

In the animation below, three packages in two spaces walk the same stages, each with only the hooks its own `flow`
sets and one login per space.

<DemoScene name="hooks" />

A releasing package follows the order below by default. The table includes built-in writes alongside scripts so you
can see exactly when files, tags, and records change. Every package has a version stage and a build; the other stages
are present where configured. A group never enables an absent stage.

| # | Key | Kind | Runs |
|---|-----|------|------|
| 1 | `beforeAll` | hook | Before the package's first stage, whichever that is. This is its sign stage when it has one, then its version stage when it has one, or its build otherwise. Fails the package's release. |
| 2 | `beforeSign` | hook | Before the sign stage. Fails the release. |
| 3 | *(native signing)* | - | Not a script. When the space sets [`autoSign`](./autosign.md), dispat writes the package's own version into its own manifests here, before any `sign` script. |
| 4 | `sign` | stage | Own-version stage command(s). Runs only for a package whose space sets [`autoSign`](./autosign.md) or any of `sign`, `beforeSign` and `postSign`; a package without them has no sign stage at all. |
| 5 | `postSign` | hook | After the sign stage. Fails the release. |
| 6 | `beforeVersion` or `beforePropagate` | hook | Before the version stage. Fails the release. |
| 7 | *(native reconciliation)* | - | Not a script. When the space sets [`autoVersion`](./autoversion.md), dispat rewrites the manifests itself here, before any `version` script. |
| 8 | `version` or `propagate` | stage | Manifest-sync stage command(s). Runs for every package that picks a version up from a provider moving in this run, and for every releasing package when the space has [`autoVersion`](./autoversion.md). |
| 9 | `postVersion` or `postPropagate` | hook | After the version stage. Fails the release. |
| 10 | `autoVersion.syncLock` | stage | Lock-file regeneration (`npm install`), between the version and the build. Lives on [`autoVersion`](./autoversion.md), not on `flow`. Runs only where the sign or version stage actually changed a manifest. |
| 11 | `beforeBuild` | hook | Before the build stage. Fails the release. |
| 12 | `build` | stage | Build stage command(s). Every package has a build stage; one with no `build` entry runs no command there. |
| 13 | `postBuild` | hook | After the build stage. Fails the release. |
| 14 | `beforeTest` | hook | Before the test stage. Fails the release. |
| 15 | `test` | stage | Command(s) checking what the build produced. The stage exists where the flow sets `test`, `beforeTest` or `postTest` or places `test` explicitly. |
| 16 | `postTest` | hook | After the test stage. Fails the release. |
| - | *(your stages)* | stage | [Stages the flow defines](#stages-of-your-own) sit here by default, where the test sits, unordered with the test and with each other, each inside its `before<Name>` and `post<Name>` hooks. A constraint moves one anywhere between the preparing stages and the announce. |
| 17 | `login` | stage | Authentication command(s). Runs once **per space**, before that space's first publish. Every other publish of the space waits on it. See [`flow.login`](#flowlogin). |
| 18 | `beforePublish` | hook | Before the publish stage, after the login. The last **hook** that can still stop a release. Fails the release. |
| 19 | `publish` | stage | Publish stage command(s). Still gating. A failed publish can still leave the package published through [verified adoption](#publish). Runs for a package whose flow sets `publish`, `beforePublish` or `postPublish`, or places `publish` with `before` or `after`; a package without them is recorded right after its last stage instead (see [the order of the stages](#the-order-of-the-stages)). |
| 20 | *(records and tag)* | - | Not a script. Writes the changelog entry, the GitHub release and the annotated tag. Reached only once the publish **succeeded**, which is the point of no return. From here nothing can fail the package. |
| 21 | `postPublish` | hook | After a successful publish. Only **warns**. |
| 22 | `beforeAnnounce` | hook | Before the announce stage. Only **warns**, and does not stop the announce. |
| 23 | `announce` | stage | Pushing the release out to update channels, with the release-notes variables. Only **warns**. Runs for a package whose flow sets any of `announce`, `beforeAnnounce` and `postAnnounce`. |
| 24 | `postAnnounce` | hook | After the announce stage. Only **warns**. |
| - | `onFail` | outcome | Instead of the rest. Runs once when the package **fails** at a gating stage or hook, after any `revertOnFail` rollback. Late group members in build, test or user stages can still write in the folder. Warn-only. See below. |
| - | `onSkip` | outcome | Instead of the rest. Runs once when the package is **skipped** because a provider failed. Warn-only. See below. |

Steps 1 to 19 are the **gating** half. If the package fails there, nothing is tagged or recorded, `revertOnFail`
applies, and `onFail` runs instead of the rest. A failed publish can still lead to a tag and record if
[adoption](#publish) verifies the published artifact.

After step 19 succeeds, the artifact has been published and the package stays `published`. Failures in steps 21–24
only warn, and later hooks still run. A tag or record failure at step 20 is
[critical](../internals/architecture.md#after-the-point-of-no-return): dispat reports it without claiming the already
published artifact was rolled back.

The version stage is also called the propagate stage, and each of its three keys has a twin: `flow.propagate`,
`flow.beforePropagate` and `flow.postPropagate` are `flow.version`, `flow.beforeVersion` and `flow.postVersion`. A pair
is one entry, so a level stating either spelling replaces both inherited values, and one object stating both is
refused. The key that configured the stage names it at runtime. Under `flow.propagate` `DISPAT_STAGE` carries
`propagate`, and its hooks carry `beforePropagate` and `postPropagate`; under `flow.version` they carry `version`,
`beforeVersion` and `postVersion`, as they always have. The failed stage, the events and the log use the same name. See
[Two names for one block](./autoversion.md#two-names-for-one-block) for the order in which the keys decide.

The sign stage exists only where it is configured. A package gets one when its space sets
[`autoSign`](./autosign.md) or any of `flow.sign`, `flow.beforeSign` and `flow.postSign`, and it is then the package's
first stage: `beforeAll` runs before it, and it waits for the package's providers the way the version stage does when
it comes first. It shares the build budget with the version stage and the build, and it runs on the machine the
release was started on. A package without that configuration runs exactly the stages it always did.

Give a package a test stage with `flow.test`, `flow.beforeTest` or `flow.postTest`, or place `test` explicitly
with `before` or `after`. By default it runs after the build and before publication. It reads the build’s
[exports][group-exports] and gates the release. If you change its place, the graph determines which exports
it sees and whether it gates. It shares the build budget. Before the records it follows the build’s
[placement rules][test-placement].

Use `test`, `beforeTest` and `postTest` in the flow. The prerelease names `tests`, `beforeTests` and `postTests`
are refused there. A stage constraint that names `tests` must use `test` too.
`dispat run tests` still runs the script named `tests`.

### Inline script groups

Put `group` under a built-in stage key to run several named scripts inside that one stage.
Use this form with `sign`, `version` (or its alias `propagate`), `build`, `test`, `publish`
and `announce`. [Login](#flowlogin) also accepts an inline group.

The members are ordinary scripts resolved in the package’s effective script configuration.
List at least two distinct scripts. A script group cannot be a member. Use either `script` or
`group` to supply the stage’s commands. The stage keeps its identity and hooks, which run
once for the stage. `label`, `before`, `after` and `parallel` describe the stage as a whole,
so a placement constraint names a stage or stage group under the usual rules.

Set `settle` on the inline entry. The default `all` fails on the first failure and passes
when every member passes. `any` passes on the first success and fails if every member fails.
`race` takes the first member outcome. Every selected member still runs, including members
that start after the result is fixed. [Settlement rules](./scripts.md#choosing-a-settlement-rule)

Local members use the working directory a single script in that stage would use. Their
file writes are visible as they happen, including writes after settlement. Coordinate any
writes to the same path in your scripts. Values returned through `DISPAT_OUTPUT` or
`DISPAT_ARTIFACT` follow the settlement rule. A late return does not replace a value already
passed to a successor. A path value can still point to a file whose contents change.

**One test stage.** In this example, `unit` and `integration` are script names. The `test`
stage follows `build` and precedes `publish`. Its `parallel` constraint names the separate
`scan` stage. `beforeTest` and `postTest` each belong to the one test stage.

```yaml
scripts:
  build-demo: "echo build"
  before-checks: "echo before test"
  unit: "echo unit > unit.txt"
  integration: "echo integration > integration.txt"
  after-checks: "echo after test"
  scan: "echo scan"
  publish-demo: "echo publish"
spaces:
  demo:
    path: packages
    flow:
      build: build-demo
      beforeTest: before-checks
      test:
        group: [unit, integration]
        settle: all
        label: Package checks
        after: build
        before: publish
        parallel: scan
      postTest: after-checks
      scan: { script: scan, after: build, before: publish }
      publish: publish-demo
```

**One login for the space.** Put a login group in the file or a space, where an ordinary
login can be set. A login group accepts `group` and `settle`. It keeps the existing login
gate, runs once for the repository and space in a run, and uses the space’s primary folder.
The initiating package supplies the effective script lookup. A nearer login declaration
replaces the whole binding, whether it uses a group or a list.

```yaml
scripts:
  check-session: "echo session checked"
  check-registry: "echo registry checked"
  publish-demo: "echo publish"
spaces:
  demo:
    path: packages
    flow:
      login: { group: [check-session, check-registry], settle: any }
      publish: publish-demo
```

**A fresh name still groups stages.** Here `flow.checks` groups the `unit` and `lint`
stages before `build`. Each stage has its own script and stage lifecycle. The script named
`checks` is available to `dispat run checks`. The two flow stages use `unit` and `lint`.

```yaml
scripts:
  unit: "echo unit"
  lint: "echo lint"
  checks: "echo standalone checks"
  compile: "echo build"
spaces:
  demo:
    path: packages
    flow:
      unit: unit
      lint: lint
      checks: { group: [unit, lint], before: build }
      build: compile
```

### The order of the stages

#### Named stage groups

Use a named group to put several checks in the same place. In this example the checks can run together.
The build waits for both.

```yaml
scripts:
  'test:unit': 'echo "$DISPAT_STAGE"'
  'test:integration': 'echo "$DISPAT_STAGE"'
  build: echo build
  publish: echo publish
flow:
  build: build
  publish: publish
  unit: 'test:unit'
  integration: 'test:integration'
  checks: { group: [unit, integration], before: build }
```

Here `unit` and `integration` are [stage names](#stages-of-your-own). The names with colons are scripts.
The two commands print `unit` and `integration`, in either order. Each has its own hooks, log lines, events
and failure reporting. `checks` names the configuration entry only. No stage or command runs under that
name. If you also define a script called `checks`, `dispat run checks` runs that script.

A fresh name under `flow` still names a group of stages, even if a script has the same name.

A group says that no member waits for another. Available slots, eligible machines, provider readiness
and other dependencies decide whether they actually overlap. You can say the same thing with ordinary
entries. Keep the scripts above and replace the flow with this one.

```yaml
flow:
  build: build
  publish: publish
  unit: { script: 'test:unit', before: build }
  integration: { script: 'test:integration', before: build, parallel: unit }
```

#### Choosing a place

Use `before` and `after` on a stage or a group. Each accepts a stage name, a group name or a list of both.
A group name stands for **every remaining member**. For example, add these entries to the first flow and
define the three scripts they reference.

```yaml
flow:
  coverage: coverage
  summary: summary
  reports: { group: [coverage, summary], after: checks }
  review: { script: review, before: reports }
```

Each report waits for both checks and for `review`, in any completion order. Likewise, `after: checks` on
a single stage makes it wait for both checks. A group can refer to a group declared later. dispat uses its
members without copying the target group's own placement. `compute --write` keeps the group name.

- `parallel` on an ordinary stage accepts only stages. It checks each named stage against the one carrying
  the constraint. A group checks **every pair** among its members. Neither form moves a stage by itself.
- A group needs a list of at least two distinct stage names. A scalar, an empty list, a single name or any
  repeated member is a configuration error. Define user stages in the flow, even if a script has the same
  name. Built-ins can be members. `version` and `propagate` count as the same stage.
  A package drops absent built-ins from member lists and placement targets. One remaining member keeps the
  group's placement. With no remaining members, the group states nothing, even as a target. Listing `test`
  in a group never enables it.
- Use only `group`, `before` and `after` in the entry. Give it a fresh [stage name](#stages-of-your-own).
  Built-in and reserved names and hook keys are unavailable. A name cannot clash with another group or a
  stage, even by case alone. Use the exact spelling of each member. Unknown stages, hooks, `record` and
  other groups cannot be members.
- A stage can belong to several groups and keep its own `before`, `after` and `parallel`. The graph checks
  the constraints together. If two groups share a member, each still checks only its own pairs.
- Preparing stages can be members. For instance, a group can name `syncLock` when `autoVersion.syncLock`
  already gives the package that stage. Each preparing stage must precede every non-preparing stage, so
  pairing one of each fails the order check.

#### Defaults, publication and records

The default order is `sign → version → syncLock → build → test → publish → announce`. Omit the stages the
package lacks. Every package has `version` (also spelled `propagate`) and `build`. The preparing stages
`sign`, `version` and `autoVersion.syncLock` precede all other stages. The build always precedes publication.
Stages of your own share the rank of `test`. By default, they wait for the build and may run beside one
another and the test.

A stage with any remaining `before` or `after` target gives up its incoming default edges. Every other stage
keeps its edges from all stages at the nearest lower rank present. For example, moving `build` leaves the
default `build → test` edge intact. Putting a check before the build means it cannot rely on the build’s output.

Every other stage the publish does not reach runs before publication. The records follow publication, and every
stage the publish reaches runs after those records. To move both checks there, replace these two entries
in the first flow.

```yaml
flow:
  publish: { script: publish, after: build }
  checks: { group: [unit, integration], after: publish }
```

Placing `publish` explicitly removes its default wait for the checks. Otherwise each would wait for the
other side. On a package without publication, the record follows every stage except an `announce` in its
default place and the stages that follow it. A commandless build still participates.

A stage before the record **gates** the package. Failure blocks publication and recording. The usual
`revertOnFail`, `onFail` and consumer blocking rules apply. A stage after the record runs on the orchestrator.
Its failure warns and blocks its dependants, leaving the recorded outcome intact. An `announce` explicitly
placed before publication gates like any other stage.

A script's exports through `DISPAT_ARTIFACT` (alias `DISPAT_OUTPUT`) reach only stages downstream in the
graph. Group members never receive each other's exports, even if they finish one at a time. A stage
downstream of both merges exports in stage order, by rank then name. If both write the same name, the
later entry wins. Use separate paths for files the commands write to a shared working directory.

#### Inheriting a group

A nearer level replaces the whole entry it names. This applies from the workspace through the space,
its configuration file, the `packages` entry and the package file. With the first flow at the root, this
space keeps both stage definitions and changes the checks to run **after** the build.

```yaml
spaces:
  libs:
    path: packages
    flow:
      checks: { group: [unit, integration], after: build }
```

The earlier `before: build` is gone. Restate all members you want to keep. An omitted member retains its
ordinary stage entry and loses the placement and pair constraints contributed by that group.
Keep the same kind of entry under a name throughout the inheritance path. A stage, including one created
by a hook, cannot double as a group. When you replace an ordinary stage, restate any scripts, label and
constraints you want to keep. Its hooks have their own entries.

#### Checking the result

Run `dispat status` before releasing. A bad group declaration is a configuration error. For a valid
declaration the engine checks the expanded stage order of every package, including those outside the
release. A release, a status check and a command sweep all refuse an impossible order. A group's
placement can trigger any of the first three errors below. For example, if you mistype `build` as
`biuld` in the first group, dispat reports `flow.checks.before` once for that unknown target.

| Code | What to check |
| --- | --- |
| `E230` | A target is unknown, `parallel` names a group, or a stage names itself after expansion. Check for a group naming itself or a member naming its own group. |
| `E231` | An order loops back on itself. Check default edges as well as explicit placements. |
| `E232` | A path orders a pair that should be unordered. Check indirect paths and the publication and record edges. A present `publish` cannot be unordered with any other present member. |
| `E233` | The workspace execution dependencies or the final plan’s tasks form a cycle. |

Stage diagnostics use `execution-configuration`. Within each package the first failing condition decides
which diagnostics you see. Pairs appear once, in stage order. The resolved plan has a further cycle check
before dispatch, including any provider outcome waits needed for version preparation.
See [a stage order the engine cannot run][group-errors] and CCME §13.11.

Use the group form only after all tools that read the configuration understand it. Keep the ordinary form
when sharing a flow with readers that support the individual constraints alone.

### Stages of your own

An ordinary flow entry outside the built-in stages, hooks, named groups and reserved keys defines a stage.
Use ASCII letters, starting with a lower-case letter. A verb such as `scan`, `lint` or `deploy` works well.

```yaml
scripts:
  scan: trivy fs dist
  fetch-db: ./fetch-vulnerability-db.sh
flow:
  build: build
  scan: { script: scan, label: "Security scan" }   # after the build and before the publish, beside the test
  beforeScan: fetch-db
  publish: publish
```

Your stage gets `before<Name>` and `post<Name>` hooks, such as `beforeScan` and `postScan`. A hook alone
defines the stage it brackets. This also reserves that stage name against use as a group. Scripts see
`DISPAT_STAGE=scan` and hooks see their own names. The events, log and failure summary use the stage key.
If you give the stage a `label`, it appears alongside that key in logs, the event's `label` field and the
summary. Your stage shares the build budget. Before the records it follows the build's placement.
See [stages of your own in distributed execution][group-placement].
`dispat run scan` still runs the script named `scan`.

[group-exports]: ../reference/environment.md#script-artifacts
[test-placement]: ../distributed-execution.md#the-test-stage
[group-placement]: ../distributed-execution.md#stages-of-your-own
[group-errors]: ../reference/plan-errors.md#a-stage-order-the-engine-cannot-run

All script references are optional. A stage without a script still runs and preserves ordering, skip semantics,
statuses, tags and release records. It just executes no shell command. An unconfigured hook is a no-op. Scripts run
through the configured `shell` (default `/bin/sh -c`) with the package folder as the working directory.

Hooks bracket each stage and receive its environment, with `DISPAT_STAGE` set to the hook’s own name.
A failing hook before publication gates the release just like a failing stage. The `postPublish` hook
only warns. The hooks of `announce` follow its place in the graph, so by default they warn after the
record. When a version stage skips because none of its providers supplied a version, its hooks skip too.

### `flow.login`

Authentication is a property of the space rather than of any one package. The login runs **once per space and run**.
The space's first publish triggers it. Every other publish of the space waits until it finishes, and it is never re-run
within the run. Two spaces referencing the same script still log in once each, because credentials and registries
belong to the space.

A failing login fails the publish of every package in the space, because none of them could succeed without it. Other
spaces are unaffected.

The login runs in the space's primary folder, the first entry of its `path`. A script reading a local file sees the
same folder on every run, wherever the triggering package lives. It gets the space-scoped environment: `DISPAT_SPACE`,
`DISPAT_STAGE=login`, the [workspace listing](../reference/environment.md#workspace-data) and `DISPAT_ARTIFACT`. There
are no package variables, because the triggering package is a scheduling accident.

What it [exports](../reference/environment.md#script-artifacts) is space-scoped too. Every package of the space receives
the login's exports from its publish stage onward, sourced `<space>:login`.

### `flow.announce`

Use `flow.announce` to send a Slack message, notify a webhook, or update a documentation feed after publishing. It runs
after the publish script, release records, tag, and `flow.postPublish` have completed.

This stage is the natural consumer of the release-notes and channel variables. It gets them alongside the full stage
environment. The [release-notes variables](../reference/environment.md#release-notes-data) are
`DISPAT_BREAKING_CHANGES`, `DISPAT_FEATURES` and `DISPAT_FIXES`. The channel variables are `DISPAT_CHANNEL`,
`DISPAT_OLD_CHANNEL` and `DISPAT_IS_PRERELEASE`. Read them to decide where and how to announce.

It has the same hook structure as the other stages (`flow.beforeAnnounce` / `flow.postAnnounce`) but none of their
authority. The release is already out. An error in the stage or either hook only warns, and the package stays
published. No failure among the three sequences stops the others from running. dispat skips the frame entirely when the
publish failed, because there is nothing to announce.

### `flow.onFail` and `flow.onSkip`

These two outcome scripts are the failure-side counterparts of the announce stage. `flow.onFail` runs once when a
package of the space fails at a gating stage or hook. A record or tag failure after publishing does not run it.
It runs after the package status settles and after any `revertOnFail` rollback. In build, test and user stages, late
group members can still be writing in the same working directory when `onFail` runs.
`flow.onSkip` runs once when the package is skipped because a provider failed or was skipped. Both observe an outcome
that has already happened, so an error in either only warns. Both receive the full package environment (`DISPAT_STAGE`
is `onFail` / `onSkip`) plus the specifics:

| Variable              | Set for  | Meaning                                                 |
|-----------------------|----------|---------------------------------------------------------|
| `DISPAT_FAILED_STAGE` | `onFail` | The stage that failed: `sign`, `version` or `propagate`, `syncLock`, `build`, `test` or `publish`. |
| `DISPAT_ERROR`        | `onFail` | The error message of the failing command or operation.  |
| `DISPAT_BLOCKED_BY`   | `onSkip` | The provider whose failure caused the skip.             |

Neither runs for a package that published. That job belongs to `flow.postPublish` and the announce frame. The run-level
[run outcome listing](../reference/environment.md#run-outcome-data) carries the same information for every package at
once.

## Publication edge kinds

`publish.orderKinds` chooses which manifest dependency fields put a provider's release record before a
consumer's. Its default is `[dependencies, peerDependencies, optionalDependencies]`. The default
`publish.blockingKinds` is `[dependencies, peerDependencies]`: an optional provider may fail without
blocking a consumer, although a successful optional provider is still ordered first. Such a consumer still needs a
reason to release: its own commits, or a change from a package behind the optional provider, which reaches it past the
failure and is released against the optional provider's published version. A consumer whose only reason was the
optional provider's own change is skipped with `W194`, because it has nothing left to release.
A consumer whose every release reason comes from packages releasing in this run also waits for the outcome of each of
them before dispat decides whether it publishes, over any kind of edge, `devDependencies` included, so a version it
releases to pick up has really been published.
Where such a wait would wait for itself, as when a test utility that depends on a library is also in the library's
`devDependencies` and the library has no reason of its own, the library gives that version up for the run: it keeps the
version the utility published before the run, whenever the utility publishes, and takes up the new one at its next
release. dispat gives up only the versions whose waits would close such a cycle, first those of packages with a reason
of their own, in plan order by the package taking the version and then by its providers, and at the end takes back
every version whose waits no longer close one. The builds of such a cycle wait for each other, and the plan is refused with `E233`,
unless the utility's space builds its consumers under `build: none`.

```yaml
publish:
  orderKinds: [dependencies, peerDependencies, optionalDependencies]
  blockingKinds: [dependencies, peerDependencies]
```

These lists inherit from the root through the space and package; the nearest stated list replaces the
inherited list. An explicit `[]` selects no edges. Each dependency uses the consumer package's resolved
selection. The E200 acyclicity check uses the union of `propagation.kinds` and these publication edges.
Build dependencies still follow the provider relation below; a build-only edge can therefore make a
configured stage order unrealizable even when E200's publication and propagation graph is acyclic.

## `publish`

A publication and its release tag are two writes to two systems, and a run can stop between them. The next run plans
the same version, and a registry that keeps every version it accepted refuses the upload. Without a rule, every run
after that fails the same way. `publish.adoptPublished` is that rule.

When a package's publish command fails, dispat asks whether the destination already holds the planned version, and
whether what it holds is the artefact this run would have published:

- **It is this run's artefact.** The version is adopted: dispat warns `W196`, records the package as published and
  writes its tag. Nothing is uploaded again.
- **It is another artefact, or its identity cannot be established.** The package fails with `E198`, its tag is not
  written, and the run starts no further publication. Tagging it would enrol an artefact this repository may not have
  produced. Packages already published keep their records. The refused upload's outcome is not settled, so the run
  reports `E198` inside `E228` and keeps its release lock, as
  [recovery](../reference/releasing/recovery.md#when-the-destination-already-holds-the-version) shows.
- **The destination does not hold the version, or cannot be asked.** The publish failure is reported inside `E228`
  the same way, and the lock stays held until you have checked the destination.

| Value | Effect |
|-------|--------|
| absent or `true` | Adoption is on. With no verify script, only the built-in npm check below can establish identity. |
| `false` | Adoption is off: dispat never asks, and a refused publish is reported inside `E228` like any other publish failure. Use it for a destination that cannot answer the question. |
| `{verify: <script> or [<script>, ...]}` | The named scripts answer the question. |
| `{enabled: false, verify: ...}` | Off, with the scripts named. |

A level states `adoptPublished` whole, so a package can turn adoption off for itself with `publish: {adoptPublished:
false}`.

### Publishing with a script group

A script group used for `publish` follows JavaScript’s `Promise.all` by default. It settles on the first failure, but never stops or skips a selected member. With `concurrency: 1`, a queued upload can start after an earlier member fails. If a later command must not start after a failure, use a sequence (an array of scripts). Both forms below use these scripts:

```yaml
scripts:
  preflight: npm run check-release
  upload: npm publish
```

| Configuration | Group | Sequence |
| --- | --- | --- |
| Add to `scripts` | `publish-tasks: { group: [preflight, upload] }` | Use the two scripts directly. |
| Set under `flow` | `publish: publish-tasks` | `publish: [preflight, upload]` |
| If `preflight` fails with one slot | The group fails. The selected `upload` still starts when its slot is available. If it uploads the planned artifact and adoption verifies the match, the package is recorded as published and tagged. | The sequence fails at `preflight` and does not start `upload`. |

Settlement fixes the group’s result. Local members continue writing in the same working directory. Dispat keeps the publication window open until every member has ended. It then closes the window, retakes the lane for writes and reconciles the stage once. The existing adoption check, tag and record, or failure handling such as revert and `onFail`, run only after that point. A group failure can therefore yield a published package through verified adoption. With adoption off or no verified match, the existing publication failure and recovery rules apply. [Recovery](../reference/releasing/recovery.md#when-the-destination-already-holds-the-version)

The publish group follows the same JavaScript rules as elsewhere: `Promise.all`, `Promise.any` or `Promise.race`, selected by `settle` on the script group. No rule stops or skips a member. A `race` lost to a failure can still be adopted after another member’s verified upload. When `any` or `race` settles successfully, the tag still waits for late members to finish and a late failure is a warning. A sequence remains the form that blocks a later command when an earlier command fails. [Settlement rules](./scripts.md#choosing-a-settlement-rule)

### The verify script

A verify script runs in the package folder with the environment the publish had: every `DISPAT_*` variable, the
`DISPAT_ARTIFACT_*` values the build and the publish exported, and `DISPAT_STAGE=adoptPublished`. Its exit status is the
answer:

| Exit | Means |
|------|-------|
| `0` | The destination holds this version, and it is this run's artefact. |
| `3` | The destination does not hold this version. |
| anything else | The destination holds this version, and it is another artefact or its identity cannot be established. |

Make the script compare a content identity, never a name. A digest the build exported is the usual one:

```yaml
spaces:
  images:
    path: images
    scripts:
      verify-image: |
        set -eu
        held=$(crane digest "$IMAGE:$DISPAT_NEW_VERSION") || exit 3
        [ "$held" = "$DISPAT_ARTIFACT_INTEGRITY" ]
    publish:
      adoptPublished:
        verify: verify-image
```

This example answers `3` for every failure of `crane digest`. A script that can tell a missing image from an
unreachable registry should answer any other non-zero exit for the second, which refuses rather than reports an
ordinary failure.

### The built-in npm check

With no verify script, dispat checks an npm package itself when two things hold: the package's scripts exported an
`INTEGRITY` value in npm's Subresource Integrity spelling (`sha512-…`), and the folder's `package.json` names the
package. It runs `npm view <name>@<version> dist.integrity` in the package folder, so npm's own configuration chooses
the registry and the credentials, and compares the answer with the exported value. An explicit `E404` means the
version is not held. A successful empty answer cannot prove absence or identity and is refused with `E198`. An npm
that cannot reach the registry leaves the publish failure as it is, with a warning.

Export the integrity from the tarball the publish uploads, so the value is the identity of the bytes that left:

```yaml
scripts:
  build: |
    set -eu
    npm pack --json > pack.json
    printf 'INTEGRITY=%s\n' "$(jq -r '.[0].integrity' pack.json)" >> "$DISPAT_ARTIFACT"
  publish: npm publish "$(jq -r '.[0].filename' pack.json)"
```

Export `INTEGRITY` from build or another repeatable stage before publish when receipt recovery is needed. A retry of
a pending receipt skips the publish script, so an identity exported only by that script cannot be recomputed for the
same-head receipt check and the record is refused rather than guessed.

See [A run stopped between a publication and its record](../reference/releasing/recovery.md#a-run-stopped-between-a-publication-and-its-record)
for when this check runs and what it recovers.

## The provider relation

Set `isBuildWaitingPublish` on the **provider's** space. It controls when consumers can start work and whether a
provider failure blocks them. Use the object form to configure those two choices separately:

```yaml
spaces:
  infra:
    path: infra
    isBuildWaitingPublish:
      build: none        # none | build | publish
      isBlocking: true   # optional; false unless stated, see below
```

`build` says what a consumer's build stages wait for. A consumer's version stage waits for the provider's release
record under `publish`, and under `build` and `none` only where it must (see
[a version stage over a planned version](#a-version-stage-over-a-planned-version)). `build` is required in the object
form and matched exactly, so `Publish` is refused rather than guessed at. `isBlocking` says what a package of this space that failed or
was skipped does to a consumer that has a release reason of its own.

| `build`   | The consumer's build waits for | The consumer's publish waits for | A failed provider          |
|-----------|--------------------------------|----------------------------------|----------------------------|
| `none`    | nothing of the provider        | the provider's publish           | skips it only if every reason it is in the plan is that failure (default) |
| `build`   | the provider's build           | the provider's publish           | skips it only if every reason it is in the plan is that failure (default) |
| `publish` | the provider's publish         | the provider's publish           | skips it (always)          |

The boolean form is shorthand: `false` means `{build: build}` and `true` means `{build: publish}`. If dispat rewrites
the configuration, it preserves that shorthand.

Choose the relation by what the consumer's build actually reads:

- `publish` when the consumer resolves the provider from a registry: a lock file regenerated against the new version,
  an image built `FROM` a published one, an installer that downloads a release asset.
- `build` when the consumer reads what the provider's build left in the workspace. This is the default.
- `none` when the consumer's build reads nothing the provider's build or publication produces, and only the
  deployments must follow one another: infrastructure before the application deployed onto it, a schema migration
  before the service that reads it.

The animation below shows all three: an image built `FROM` a published one, a Go module resolved from its published
version, and an npm SDK built from its provider's workspace.

<DemoScene name="order" />

`none` is a declaration dispat cannot check. It is never inferred and is never a default: a consumer whose build in
fact reads the provider and says otherwise will build against whatever was there before.

A consumer with a release reason of its own proceeds past a provider that failed or was skipped: `isBlocking` is
`false` unless stated, under `none` as under `build`. Write `isBlocking: true` where a release of the consumer alone is
never meaningful, and the provider's failure skips every consumer whatever work it carries. Under `publish` it is
`true` and may not be written any other way, because the consumer's build takes the provider's publish as input and
no work of the consumer's own can substitute for an input that never existed.

Where a release executes its builds on other machines, the relation travels with the run's resolved configuration and
a node never states one of its own. A provider whose relation is `none` contributes no build artifacts to a consumer's
build task there, which is the same statement as the local one: the declaration is that the consumer's build reads
nothing of it.

### A version stage over a planned version

A consumer whose version stage writes a provider's version into its manifests, through `autoVersion` or a
`flow.version` script, can run that stage before the provider has published, over the version the plan gave the
provider. dispat does this only where the provider's failure would skip the consumer anyway:

- the provider's relation is `build` or `none`,
- the consumer's folder is not its repository's root, holds no other package's folder and lies in no other package's
  folder, and
- the provider is a blocking provider of the consumer (its space sets `isBlocking: true` and the edge is one
  `publish.blockingKinds` selects, or any direct provider when none is selected), or the consumer is in the plan only
  because of this provider: it has no commits of its own, no channel change, no other provider version to pick up and
  no change that reaches it past this provider. A change from further up that passes this provider over an edge kind
  `publish.blockingKinds` does not select, such as `optionalDependencies`, survives the provider's failure, so that
  consumer's version stage waits.

Such a consumer then builds as the relation allows, so under `build` it builds while the provider publishes. Its
publish still waits for the provider's publish and record. If the provider fails, is skipped or cannot record its
release, the consumer is skipped with `W194`, and the reason says that it had already versioned or built over the
provider's planned version. Nothing it built is published. With release commits its folder is restored, as every
skipped package's folder that the run owns is; without release commits only `revertOnFail` restores it, and otherwise
its edits stay in the working tree. The next run releases it against the version the provider publishes.

Every other consumer's version stage waits for the provider's release record: under `publish`; for a consumer with a
release reason of its own, which proceeds past a failed provider and so must write the version that actually shipped,
including a consumer that also picks up another provider's version and so still releases if this one fails;
and for a consumer at the repository root or in a folder that holds or lies in another package's folder. dispat never
restores the root or a folder holding another package, and a published package's release commit stages its whole
folder, so an edit over a planned version that never shipped could otherwise stay in the working tree or reach the
pushed release commit. Its manifests then name the provider's published version, or its previous one if the provider failed. Run
with `logLevel: debug` to see, for each consumer and provider, whether the version stage started before the record and
why.

A step of the consumer's build that resolves the provider from a registry, such as a lock file regenerated in
`syncLock` against the new version, needs `{build: publish}` on the provider. Under `build` that step runs before the
provider is published and fails. See
[when a provider fails or is skipped](../concepts.md#when-a-provider-fails-or-is-skipped).

## `versioning`

Choose how much of the version packages share, and whether unchanged members release when that shared version moves.
The table below is the reference; [Shared versions](../reference/releasing/versioning.md) walks through examples.

| Value                     | Shares          | Effect                                                                                                                                                                                                                             |
|---------------------------|-----------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `independent` *(default)* | nothing         | Every package's version is computed from its own history alone. This is the behaviour described everywhere else in this documentation.                                                                                                     |
| `fixed`                   | the whole version | One shared version for the whole space. A change to any member (by commit scope or changed files) releases every member at the same next version.                                                                                  |
| `fixedSparse`             | the whole version | The shared version is computed exactly like `fixed`. A member with no changes of its own keeps its previous version and is not released. Changed members release at the shared version, aligning to it the moment they change. |
| `fixedMajorMinor`         | `MAJOR.MINOR`   | Patch releases stay each package's own and move nobody else. A minor or major release moves the whole group to one shared next version, riding unchanged members as `fixed` does.                                                  |
| `fixedMajorMinorSparse`   | `MAJOR.MINOR`   | The same, with `fixedSparse` assignment. An unchanged member keeps its previous version and adopts the shared major and minor on its own next release.                                                                             |
| `fixedMajor`              | `MAJOR`         | Minor and patch releases stay each package's own. Only a major release moves the whole group, riding unchanged members as `fixed` does.                                                                                            |
| `fixedMajorSparse`        | `MAJOR`         | The same, with `fixedSparse` assignment. An unchanged member keeps its previous version and adopts the shared major on its own next release.                                                                                       |
| `none`                    | not applicable  | The space's packages are never released. They have no versions, tags, changelogs or publishes. They exist to run scripts, and a changed package sits in the default [`dispat run`](../cli/run.md) window. See [Packages that never release](../reference/releasing/versioning.md#packages-that-never-release-none). |

A `none` space cannot join or form a versioning group. A releasable package cannot declare a dependency on a `none`
package. Such a provider never has a version for auto-versioning to write, so dispat refuses the configuration at load.
The reverse direction is fine. A `none` package may depend on releasable packages, for example through a permanent
[local link](../editing/manifests.md). Release-only settings on a `none` space load without error and never take
effect. These include `tagFormat`, `aliasTags`, `webhooks`, publish stages, changelog and GitHub blocks.

A space with shared versioning is a versioning group whose name is the space's own. Read about the general mechanism
under [Versioning groups](#versioning-groups). That section covers groups that cut across the filesystem. Everything
there holds for any group, whichever way its members joined.

Group behaviour requires a full page to explain. [Shared versions](../reference/releasing/versioning.md) works through
what moves a group and what stays a single package's business. It explains how the shared version is computed. It shows
what a prerelease train and an exact `Release-As` do to a group, how a sparse member rejoins, and what the log shows.

Two things belong here because they are about the space rather than the group. A ride is a **full release at the
execution level**. The member's version, build and publish scripts, its hooks, its tag and its records all run. Only
its changelog entry says it had no changes of its own. Dependency edges stay **package-scoped** whichever mode is in
force. A provider propagating into one member bumps that member. That member then carries its group along if the bump
reaches the shared part. Only the member with provider updates runs a version task.

## Versioning groups

Version relationships do not always follow the filesystem. Two folders that build differently might live in different
spaces but still want one version. One space might hold packages of several release cadences. The top-level
`versionGroups` map declares such groups by name. Spaces and packages join a group by naming it in their `versionGroup`
key.

```json
{
  "versionGroups": {
    "platform": {
      "versioning": "fixed"
    }
  },
  "spaces": {
    "libs": {
      "path": "packages",
      "versionGroup": "platform"
    },
    "apps": {
      "path": "apps"
    }
  },
  "packages": {
    "shell": {
      "versionGroup": "platform"
    }
  }
}
```

Here every package of `libs` plus the single `shell` package version together as group `platform`. The rest of `apps`
stays independent.

A declaration carries one key: `versioning`. You can set this to any of the shared modes. `independent` is invalid
there, because a group exists to share versions. The declaration's mode is authoritative for everyone who joins. This
makes `versionGroup` and `versioning` mutually exclusive on the same space or package. A member cannot contradict its
group. A declared group nobody joins is inert configuration, like a disabled block.

### The sharing axes

`versioning` also accepts an object. A mode says how much of the version the members hold in common; the object says
what else they hold in common with it.

```json
{
  "versionGroups": {
    "platform": {
      "versioning": {
        "semver": "fixedMajorMinor",
        "counter": "independent",
        "channels": "independent"
      }
    }
  }
}
```

| Key        | Values                                  | Default | Meaning                                                                                      |
|------------|-----------------------------------------|---------|----------------------------------------------------------------------------------------------|
| `semver`   | any shared mode                         | required | How much of the version the group holds in common. The same value the scalar form carries.   |
| `counter`  | `fixed`, `independent`                  | `fixed` | Whether the members also hold one prerelease counter in common.                               |
| `channels` | `fixed`, `independent`                  | `fixed` | Whether the members also sit on one channel in common.                                        |

Both axes default to `fixed`, so `"versioning": "fixedMajorMinor"` and
`"versioning": {"semver": "fixedMajorMinor"}` mean exactly the same thing. Nobody's plan changes until they opt in.
[Shared versions](../reference/releasing/versioning.md#counters-and-channels) works through what each setting does to a
release, a retry and a graduation.

Three combinations are valid and one is refused:

| `counter`     | `channels`    | Result                                                                               |
|---------------|---------------|----------------------------------------------------------------------------------------|
| `fixed`       | `fixed`       | The whole group runs one prerelease train on one channel. The default.                 |
| `independent` | `fixed`       | Each member counts its own prereleases; the train's channel is still the group's.      |
| `independent` | `independent` | Each member counts its own prereleases and sits on its own channel.                    |
| `fixed`       | `independent` | Refused at load: one shared counter cannot span two channels.                           |

The axes belong to a `versionGroups` entry. A space, a package or the root file states a mode and nothing else, so an
object written at one of those levels is refused with a message pointing at the group. A space that versions as a group
of its own therefore carries the defaults; declare the group by name to state the axes.

A group shares the version, not its spelling. Each member keeps its own [`tagFormat`](./versions.md#tagformat) and
[alias tags](./alias-tags.md). One group release might tag `lib1-v1.2.0` in one space and `app1@1.2.0` in another.

The joining rules:

- Set `versionGroup` on a space to join all its packages. Set it on a single package through a top-level
  [`packages` entry](./packages.md) or an [in-folder config file](./packages.md#in-folder-configuration-files). The
  [most local layer wins](./packages.md#package-options).
- The reference may also name another space whose own `versioning` is shared. This joins that space's implicit group. A
  space that joined a declared group has no group of its own to reference. You must name the declared group directly.
  Group and space names share one namespace, so dispat rejects a declaration shadowing a space name. An unknown
  reference is an error. This offers the same typo protection as an unknown dependency endpoint.
- A member's assignment mode is its own. A `fixed` space and a `fixedSparse` package can join the same group. dispat
  computes the shared version once. Each member then follows its own mode to ride along or stay behind when unchanged.
  The computation reads every member's published version, sparse ones included. A sparse member can decide where the
  group lands without releasing anything itself. See
  [joining with a versioning of its own](../reference/releasing/versioning.md#joining-with-a-versioning-of-its-own).
- The *depth* belongs to the group, not the member. There is one shared version to compute. Members asking for
  different depths resolve to the deepest any of them asked for. Sharing the major and minor also shares the major. You
  can reach this state by overriding one package's `versioning` without changing its group. dispat reports the
  resolution as `W237`.

Group diagnostics name the group. These include `W234` rides, `W235` competing pins, `W236` channel conflicts, and
`W237` mixed depths. The synthetic package they are raised against is `group:<name>`, and for a group local to one
repository of a polyrepository workspace `group:<name> of repository <repository>`.

## `scripts` and `dispat run`

A script name can bind one command, a list of commands, or a [script group](./scripts.md#script-groups). Use the same `scripts` key at the file, space and package levels.

```yaml
scripts:
  build: "npm run build"
  publish: "npm publish --access public"
  audit: "npm audit --omit=dev"          # every package has this one
  verify:                                # several commands, run in order
    - npm run lint
    - npm run test

spaces:
  libs:
    path: packages
    flow: { build: build, publish: publish }
    scripts:
      lint: "npm run lint"               # only this space's packages have it
      preview: "echo \"$DISPAT_PACKAGE -> $DISPAT_NEW_VERSION\""

packages:
  core:
    scripts:
      lint: "npm run lint -- --strict"   # core's own lint, replacing the space's
      bench: "npm run bench"             # only core has it
```

When dispat needs the commands behind a name, it asks the package that is about to run it. It looks in three places in
order:

1. the package's own `scripts`,
2. its space's `scripts`,
3. the file's `scripts`.

The first hit wins for each name. Redefining `lint` for `core` replaces its whole definition and leaves `audit` and `preview` alone. An inherited group containing `lint` uses that override in `core`. This lookup applies to package stages and hooks, `autoVersion.syncLock` and `dispat run`. [How exec finds a script](../cli/exec.md#finding-the-script)

A script group `scripts.checks` and a stage group `flow.checks` can coexist. With `flow: { build: checks }`, the group members run as scripts inside one build. The build keeps its label, place and gates and runs its hooks once. By default the group follows JavaScript’s `Promise.all`. The first member failure settles its result immediately. A group never stops or skips a selected member, even in `publish`, where an upload can start after another member fails and the package can still be adopted as published. Use an array of scripts when a later command must not start after an earlier one failed. [Publish example](#publish)

A named script group can also use `settle: any` or `settle: race`, following JavaScript’s `Promise.any` and `Promise.race`. [Settlement rules](./scripts.md#choosing-a-settlement-rule)

Put `before` and `after` on the flow stage or named stage group. A group under `scripts` accepts only `group` and `settle`.

Local members use the stage’s ordinary working directory. Settlement fixes the group’s result, and members keep writing to that directory. In `build`, `test` and user stages, revert and `onFail` may run while late members are still working. Those commands can affect the same files or the same external services. If only one slot is available, a queued member and `onFail` cannot overlap, and their relative order is unspecified.

For `publish` and the preparing work in `sign`, `version`/`propagate` and `autoVersion.syncLock`, settlement fixes the result immediately. The stage starts irreversible bookkeeping after every member ends and reconciles once. The preparation snapshot uses the live directory after the last member ends and includes late edits. A gating `announce` keeps its guard until every writer ends.

A group's members can start together within the stage task's reserved slots. Hooks and failure handling inside the stage can become eligible at settlement. A separate stage waits until the current task returns after its late members have ended. See [group execution order](./scripts.md#execution-order-and-failures).

### Running one of them: `dispat run`

Run `dispat run <name>` to compute the plan. dispat then runs that script or group inside every changed package that provides it, in
dependency order. `dispat <name>` is the same thing whenever `<name>` is not a command name. Nothing is released or
tagged. A covered package without the name does nothing. A name no level defines is an error, and what a selection that
resolves the name nowhere does depends on whether you named it; read the rule in [The run command](../cli/run.md).

Package selection is a shared subject across commands. This covers which packages run, how `--package` / `--space` /
`--group` and the invocation folder narrow the target, and what `--since` and `--consumers` do to the window. Read
about it in [The run command](../cli/run.md).


## The space's `packages` map

A space can configure its own packages. Key them by folder name:

```json
{
  "spaces": {
    "libs": {
      "path": "packages",
      "flow": { "build": "build", "publish": "publish" },
      "packages": {
        "core": { "revertOnFail": true },
        "reports": { "flow": { "build": "build-reports" } }
      }
    }
  }
}
```

Every entry is exactly a [package entry](./packages.md#package-options). It follows the same merge rules, with two
restrictions based on where it is written:

- **The key must name a folder of this space.** A key matching nothing fails the load. This is the same class of typo
  as an unknown dependency endpoint. dispat refuses a key naming a folder this space [excluded](#dispatexclude) and
  spells the exclusion out. Configure a package of another space through that space or the top-level map.
- **`path` is not allowed.** A space package's location is its folder. Only the top-level map declares a package
  somewhere else, through a [standalone entry](./packages.md#standalone-packages-path).

An entry here and a top-level entry can name the same package. The space's entry is the nearer statement, so it wins
where the two disagree. The top-level entry still supplies what the space leaves unset. Read the full order in
[the override ladder](./packages.md#the-override-ladder).

## The space's `dependencies`

A space declares the edges of its own packages. Key them by consumer exactly as the top-level object does. Every edge
must touch the space. See [Where an edge can be written](./dependencies.md#where-an-edge-can-be-written).


## The space configuration file

A space folder can carry a dispat config file of its own. It uses the same names and formats the root config resolves
through (`dispat.json`, `dispat.yaml`, `dispat.yml`, `dispat.toml`). The first match wins. Its top-level object is the
space. You can write everything the root file's `spaces` entry could say about it, said again and nearer. A space
listing several folders can carry one file in each. They load in the order the folders are listed. A later file
overrides an earlier one's values under the same merge rules.

```json
// packages/dispat.json
{
  "tagFormat": "libs/{name}@{version}",
  "flow": { "build": "build-libs" },
  "packages": {
    "core": { "revertOnFail": true }
  }
}
```

The file replaces what it names and inherits the rest, field by field. This follows the same merge rules a package
override uses. `flow` merges entry by entry, and `scripts` merges name by name. `autoVersion` replaces wholesale. A
boolean written here overrides the root file's value in either direction. This file is only a layer, never a
declaration. The space still has to exist in the root config, because that is where its `path` and its name live.

dispat refuses two keys:

- **`path`**, because the file sits in a space folder. The folders the space spans are already settled. A file able to
  redefine them could point a space somewhere it is not.
- **`spaces`**, because a file declaring spaces is a monorepo root of its own. Leave a nested or vendored repository
  out of the root config rather than half-merging it.

Like every other layer, the file may not state `versioning` and `versionGroup` together. The two are one axis, so the
pair is a contradiction, and the error names the file.

`packages` is the one map key the file may hold. It is a layer of its own. It sits nearer than the space's `packages`
map in the root file, and still under the package's own folder file. You can also write `dependencies` here. It adds to
what the root file's space entry declares rather than replacing it. It follows the same rule: every edge must touch the
space.

Running the CLI from inside such a space keeps working. A space file declares `packages`. A monorepo of standalone
packages declares the same thing, so the two look alike. Resolution settles it by asking the root above whether it
claims the folder. If it does, the file was a space layer and the root is the config. If nothing above claims it, the
folder is a root in its own right.

## `.dispatexclude`

Create `.dispatexclude` in a space folder to list direct subfolders that should not become packages, such as scratch
areas, fixtures, or a vendored repository:

```
# not packages
sandbox
tmp-*
```

Write one pattern per line. dispat skips blank lines and `#` comments. `*` matches any run of characters, using the
same glob the scope terms and `autoVersion.match` use. Each space folder carries its own file. An excluded folder is
invisible to discovery. It is never released, and `compute` or `autoVersion` never scan it. Its name is an unknown
scope in commits. dispat rejects a [`packages` entry](./packages.md) naming one and spells the exclusion out.

This file decides **what is a package**. You might want to keep some of a package's own files from counting as changes
to it, without taking the folder away. Use [`.dispatignore` and `ignore`](./change-scope.md) instead.

### Choosing between two config files

The same patterns also hide **config file names**. This is how a folder holding more than one of them says which is
real:

```
# packages/core/.dispatexclude
dispat.json
```

With that file in place, `packages/core/dispat.yaml` is the package's configuration. dispat ignores the generated
`dispat.json` next to it. The rule holds in every folder dispat looks for a config in. It always applies to that folder
alone:

| Folder            | What the exclude file decides                                               |
|-------------------|-----------------------------------------------------------------------------|
| repository root   | Which file is the root config, before the search climbs to the parents.     |
| a space folder    | Which file is the [space configuration file](#the-space-configuration-file). |
| a package folder  | Which file is the package's [in-folder layer](./packages.md#in-folder-configuration-files). |

Hiding every candidate is not an error. The folder simply has nothing to say. A package or space folder falls back to
what it inherits. At the repository root, it means no config was found at all. The error names every name tried.

Watch out for broad patterns. Patterns do not know what they are matching, so a pattern written for a folder can reach
a config file too. `dispat*`, meant for a `dispat-sandbox` folder, also hides `dispat.json`. Name the folders you mean,
or keep the folder patterns specific enough not to collide.

Pass an explicit `--config` to bypass filters. Naming an ignored file loads it.
