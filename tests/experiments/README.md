# Release experiments

These experiments exercise partial releases against disposable Git repositories and a real local npm registry.
The faults cover a rejected package upload, a concurrent branch update, and a consumer failure after its provider
publishes. Each protocol records the clone, remote Git refs, and registry state after every step, and counts what the
tool needed to finish a release its first run left partial. dispat runs as either a shipped binary or an explicitly
identified candidate; comparison tools use pinned versions.

A fourth experiment injects no fault: it times each tool's plan and release against the lower bound of the dispat
theorem, and sets each tool's plan beside dispat's.

The runs are records first and verdicts second. For dispat the expectations decide the exit code; for lerna, nx,
changesets and Turborepo they are recorded either way, so a row that reads "3/5" is a description of that tool, not a
failure of the run.

The measured results are published with the documentation site at
[dispat.dev/internals/experiments/](https://dispat.dev/internals/experiments/), from the experiments release selected by the documentation plan.

## Release records

The `experiments` package publishes `tests/experiments/v{version}` after the planned Alpine image is available.
It writes a manifest and three archives for the release, mode and build campaigns. Shared input changes, including
a new Alpine image, measure all three. Other input changes can carry forward an unaffected campaign's exact bytes.
The manifest names its original measuring release. Docs verifies and installs all three before generating its report.

Use `fix(experiments)^` when a harness change should also release docs. Use `fix(dispat-alpine)^` for an Alpine
change, or `fix(dispat)+2` when a service change publishes a new image. A docs-only change reuses the already published
release. The first records release uses `Release-As: 0.1.0-rc.1`.

A retry on the same runner can use the completed sealed bundle. A released set of assets with identical bytes needs
no upload. When only some assets reached GitHub, reconcile the original release with the identical sealed files and
verify the complete set before retrying docs. If the record tag already exists, use the scoped
`dispat github --since all` repair with the original version, tag and asset exports.

## What runs

```
run.sh <experiment> <tool> [scenario]
```

| Experiment    | The fault                                                                                         | Scenarios                                                                                                    |
|---------------|---------------------------------------------------------------------------------------------------|--------------------------------------------------------------------------------------------------------------|
| `orphan`      | The registry answers 502 to `cli`'s upload while `core`, `ui` and `api` publish.                  | none                                                                                                         |
| `midrelease`  | A colleague's commit lands on `origin/main` right before the tool's own first push of the branch. | `clean` (touches `api`, no overlap); `conflict` (edits `core/package.json` next to the version line)         |
| `propagation` | `core` publishes, then `cli` fails; the fault is removed without another source change.           | `build` (`cli`'s build script fails), `publish` (the registry refuses `cli`'s upload), `build-distributed`, `deselected`, `held`, `deferred` and `deferred-build`, described below; every scenario runs under every tool |
| `timing`      | none: the tool's plan command and its documented release, both timed.                              | `six` (the six-package fixture), `wide` (the wide fixture, `--wide`), both with the pending minor to `core`  |

Tools: `lerna` 10.1.3, `nx` 24.2.1, `changesets` 3.2.0, `turbo` 2.11.17, `dispat` at the version the image was built
from; `bun` 1.5.0 and `pnpm` 12.30.1, the package managers Turborepo runs a mode cell's scripts with besides npm. Turborepo has no version or publish command. Its
[Publishing libraries](https://turborepo.dev/docs/guides/publishing-libraries) guide publishes with Changesets after
building through turbo, from one root script, `turbo run build lint test && changeset version && changeset publish`,
and recommends that Changesets commit what `changeset version` writes. The `turbo` cells run that flow: the fixture is
the changesets one plus a `turbo.json` whose `build` task depends on `^build` and outputs `dist/**`, as in the guide,
a `publish-packages` script with the three commands (the fixture has no lint or test task), `"commit": true` in the
Changesets configuration, and no `prepack`. The protocols run the script's commands as three steps and stop where
`&&` would. Turborepo's strict environment mode hands a task only the variables `turbo.json` names, so the build task
passes through the three variables the timing build writes its record with; they enter no hash. The cache stays on, as
the guide has it, under the ignored `.turbo`.

The fixture is six packages: `cli`, `ui` and `api` depend on `core`; `theme` and `docs` depend on `ui`. All start at
1.0.0, tagged `<name>@1.0.0`, published to a registry that starts inside the container, and pushed to a bare origin
beside the clone. The orphan and midrelease fixtures begin with one pending minor change to `core`, committed the way
each tool reads it: a conventional commit, or a changeset file for changesets. Dependencies are tilde ranges, so this
minor reaches `core`'s consumers under every tool. The propagation fixtures instead use a patch, described below. Every
commit is dated from a fixed clock, so two runs of one cell produce the same shas and two transcripts diff against
each other.

The baseline tags are annotated. `git describe` ignores a lightweight tag, and lerna reads its previous release
through `git describe`, so a lightly tagged baseline is a baseline lerna cannot see: it then reports no previous
release, assumes every package changed, and the fixture rather than the tool decides what a run releases.

Every package carries one `build` script, which writes its `dist` output from its source. The propagation fixtures run
it where each tool documents a build: dispat's build stage through the fixture's `dispat.yaml`, nx's
`release.version.preVersionCommand` (`npx nx run-many -t build`), the `prepack` script that `lerna publish` and
`changeset publish` run for every package they pack, and the `turbo run build` that opens Turborepo's script. A build
failure there is therefore one fault observed through five tools rather than five faults that happen to share a name.
The orphan and midrelease fixtures run no build under lerna, nx or changesets; Turborepo's script builds in every
experiment, because the build is its first command. The nx fixture ignores `.nx`, where nx keeps its cache and workspace
data, as `nx init` sets a workspace up.

### The propagation cells

The `build` and `publish` cells use a patch to `core` that remains inside the consumers' `~1.0.0` range, so semver
alone asks for no consumer release at all. dispat receives `fix(core)^: correct reader`, whose caret is explicit
propagation intent; lerna and nx receive the plain `fix(core): correct reader` and decide for themselves. Nothing is
forced on their side. changesets receives explicit patch entries for `core`, `cli`, `ui` and `api`, which request the
same direct-consumer release set without pretending it reads the caret syntax. Turborepo's flow receives the same
entries, because Changesets versions for it.

The fault is armed before the first run, and the first run is each tool's own documented release: `dispat release`;
`lerna version --conventional-commits` and then `lerna publish from-git`; `nx release`; `changeset version`, a commit
of what it wrote and then `changeset publish`; Turborepo's script, `turbo run build`, `changeset version`, which
commits, and `changeset publish`. Nothing is published by hand and no tool is handed an order: every
package a tool planned is attempted by that tool. The `build` scenario fails `cli`'s build script, which leaves
`/fault-fired` behind when it runs; the `publish` scenario lets the build pass and has the registry refuse `cli`'s
upload. A cell whose fault never fired is not a record, and the harness fails it rather than writing a verdict.

Where each tool builds decides what its first run publishes, and the records show it. dispat's fixture sets
`isBuildWaitingPublish: true` on `core`, which holds every consumer's build until the provider is published, and the
protocol reads that order back out of the run's log. lerna runs every package's `prepack` before it publishes any, so
one failed build publishes nothing. nx runs its pre-version command before it versions, so one failed build versions
and publishes nothing. changesets publishes the packages it finds missing side by side, so the provider and the other
consumers publish while `cli` fails. Turborepo's script builds every package before `changeset version`, so one failed
build versions and publishes nothing. Under a refused upload, every tool's first run publishes the provider.

The release sets differ as well. dispat releases `core` and its three declared consumers, and writes each consumer's
range up to the provider it was released with. lerna and nx release all six: they bump every transitive dependent of a
changed package, `theme` and `docs` included, although `~1.0.0` already accepted `core@1.0.1`.

The fault is then removed with no commit and no new release intent, and the catch-up is each tool's documented response.
For a failed build, dispat can run the release again. After an external publish request receives an error, dispat
retains its release lock because the request might still be in flight; a fresh release is fenced until an operator
proves and reconciles that exact destination outcome. The experiment records that safe non-convergence and does not
remove the lock. lerna's response is `lerna changed` and then `lerna publish from-package`, which publishes whatever the
registry is missing; when that refuses the working tree its own failed publish left rewritten, the protocol checks the
manifests out by hand and runs it again. nx's is `nx release --dry-run`, then `nx release publish` for what the first
run versioned or `nx release` again when it versioned nothing, and a push by hand when the release left its commit on
the clone alone. nx 23.1.2 left one; nx 24.2.1 commits, tags and pushes on its own. changesets' is `changeset status`,
`changeset publish` again, and the push changesets never makes. Turborepo's guide documents no recovery, so its row asks
`changeset status` and runs the same script again, then pushes. Changesets 3.2.0's `changeset version` exits 1 when no
changeset is pending, so a script whose first run already versioned stops there; the protocol then runs
`changeset publish` alone, the command the script did not reach and Changesets' own recovery, which `lib/recovery.jq`
counts as a second run.

The further scenarios take the same catch-up through the other ways a consumer comes to be owed its provider. Every
tool runs each of them. dispat's protocol is described first; the other tools follow under the same intent, each
through its own nearest mechanism:

- `build-distributed` is the `build` fault with every build on a worker node, `build-a`, started in the container.
  The fixture sets `runOnly: [choreographer, orchestrator]`, names the signing secret's variable, and preauthorizes `build-a`
  in `execution.choreographers`. The choreographer reads the fixture's origin as its mailbox, while the first node serves an HTTPS
  return endpoint inside the isolated container. The log names `build-a` in the task outcome of `cli`'s build.
- `deselected` has no fault: the first run is `dispat release --package core,ui,api`, so `cli` sits the provider's
  release out, and the next full run must find what it is owed from the provider's release alone.
- `held` has no fault: an empty `release(cli): hold` commit with `Release-As: none` precedes the fix, so the first run
  ships `core` while `cli` is held (`W154`). The operator's resume, an empty `release(cli): resume` commit with
  `Release-As: auto`, is a manual step of the first phase, and the catch-up follows it.
- `deferred` gives `cli` a fix of its own and disables its build. When the registry refuses `core`, dispat retains the
  lock. Its version task waits for `core`'s record, so `cli` cannot publish against an unsettled provider.
- `deferred-build` keeps `cli`'s build configured. `cli` has a fix of its own, so its version task has the same
  provider-record dependency, and neither version nor build starts while `core`'s refused upload remains unsettled.
  The proxy answers the refused upload immediately; a gate waiting for `cli/dist/index.js`, which the other tools'
  protocols use, would be impossible under this graph.

lerna, nx, changesets and Turborepo's flow run the same scenarios this way. Where a tool has no mechanism for the
operator's intent, the protocol runs its ordinary documented release and says so in the transcript.

| Scenario            | lerna                                                                                 | nx                                                                         | changesets                                                                          | Turborepo's flow                                                                     |
|---------------------|---------------------------------------------------------------------------------------|----------------------------------------------------------------------------|-------------------------------------------------------------------------------------|--------------------------------------------------------------------------------------|
| `build-distributed` | the `build` protocol: lerna has no worker of its own                                  | the `build` protocol: nx distributes tasks only through Nx Cloud, which the image disables | the `build` protocol: changesets has no worker                                      | the `build` protocol: Turborepo has no distributed executor                          |
| `deselected`        | `lerna version` takes no package selection, so the first run is unselected            | `nx release --projects core,ui,api`                                        | `changeset version --ignore cli`, with `cli`'s entry in a changeset of its own      | the script's `changeset version` takes `--ignore cli`, as under changesets           |
| `held`              | `cli` is marked `"private": true` and every version step passes `--no-private`        | `release.projects` is `["*", "!cli"]`                                      | the configuration's `ignore` is `["cli"]`, with `cli`'s entry in a changeset of its own | as changesets                                                                        |
| `deferred`          | the provider's run is `lerna publish from-package`, which takes no selection          | the provider's run selects `--projects core,ui,api`                        | the provider's run is `changeset publish`, which takes no selection                 | the provider's run is the script again, which takes no selection                     |
| `deferred-build`    | as `deferred`, with `cli`'s build                                                     | as `deferred`, with `cli`'s build                                          | as `deferred`, with `cli`'s build                                                   | as `deferred`, with `cli`'s build                                                    |

A hold is a committed edit, `chore(release): hold cli`, and the resume is a manual step of the first phase that
reverses it as `chore(release): resume cli`. A changeset that names an ignored package beside others is refused, so in
`deselected` and `held` the changesets fixture asks for the same four patches in two files. In `deferred`, `cli` has a
fix of its own committed as `fix(cli): repair command` (and a changeset for changesets) and no build script, because
these tools run every build script they find; `deferred-build` keeps it. After the first run, a `deselected` or `held`
catch-up is the tool's own release again. In the `deferred` cells, dispat instead retains its lock after an uncertain
external upload and records a fenced retry; the other tools run their documented recovery commands. nx publishes
with `nx release publish` instead whenever a version it tagged is missing from the registry. The shared fault is
preserved, while each verdict states what that tool actually established.

### The timing cells

The timing protocol is the same under every tool: the fixture with its pending minor to `core`, the baseline
publication and an observation, then `query:plan`, the tool's own plan command, and the release, then an observation
and the figures.

| Tool         | `query:plan`                                                                          | The release (`run`, or `run-<part>` per command)                               | Relation  |
|--------------|---------------------------------------------------------------------------------------|--------------------------------------------------------------------------------|-----------|
| `dispat`     | `dispat status --log-format json`                                                     | `dispat release --log-format json`                                             | `build`   |
| `lerna`      | `lerna version --conventional-commits --yes --no-git-tag-version --no-push` in a scratch clone taken just before it, since lerna has no dry run | `lerna version --conventional-commits --yes`, `lerna publish from-git --yes` | `build` |
| `nx`         | `nx release --dry-run`, which also runs the pre-version command and so every build   | `nx release --yes`, and the push of a commit it leaves on the clone, if any    | `none`    |
| `changesets` | `changeset status --verbose`                                                          | `changeset version`, the commit, `changeset publish`, the push                 | `publish` |
| `turbo`      | `changeset status --verbose`: Turborepo plans no versions, and `turbo run build --dry=json` lists tasks, not the packages a release ships | `turbo run build`, `changeset version`, which commits, `changeset publish`, the push | `build` |

The planning time is the `plan` step's duration, and the makespan runs from the start of the first release step to the
end of the last. `lib/plan.py` reads the plan step's output into `plan.json` as
`{packages: {package: next version}, told}`, where `told` is what the tool read of the pending change: the pending
changesets' front matter for changesets and Turborepo's flow, the subject of the commit at the clone's head for the
others. dispat's own `releasing` count on its `release plan ready` line is held against the packages read, and a
mismatch is refused.

The tasks are builds and publications, the same two kinds under every tool, and none of them is read from a tool's
log. Every package's build script holds for `BUILD_HOLD_MS` and then appends `{package, task: "build", start, end}` in
wall-clock seconds to the file `EXPERIMENT_TIMING` names, which `lib/common.sh` sets to `timing.jsonl` in the cell's
folder. The proxy appends `{package, task: "upload", start, end, status}` for every upload it forwards, and that upload
is the publication's task for every tool: lerna publishes in-process through libnpmpublish, and the upload is the one
point every tool's publication passes through. `lib/npm-shim`, built like the git shim, stands first on `PATH` for
each release step and appends `{package, task: "publish", start, end, exit}` around every `npm publish` it forwards,
reading the package from the manifest of the folder the publish names, or of its working directory when it names none.
Those processes are reported beside the tasks, with their own package's build cut out (changesets' `prepack` runs
inside one), and are no part of Wk or Lk. The shim stands in `/work/node_modules/.bin` during the step: nx runs npm
under npm-run-path, which puts every `node_modules/.bin` above the working directory and then node's own folder ahead
of `PATH`. No tool's versioning, commit, tags or push is a task under any tool.

`lib/timing.py` computes the figures into `timing.json`, in the vocabulary of the dispat theorem (CCME SPEC.md
§13.11), from the records inside the release's span:

| Field              | What it is                                                                                         |
|--------------------|----------------------------------------------------------------------------------------------------|
| `planningSeconds`  | the `plan` step's duration; `planBuilds` counts and sums the builds that ran inside it             |
| `makespanSeconds`  | the release's span, first release step's start to last release step's end                         |
| `idleSeconds`      | the part of the makespan no task was running in                                                    |
| `work`             | Wk, every build's and upload's duration summed                                                     |
| `criticalPath`     | Lk, the longest precedence chain, with `criticalChain` naming its tasks                            |
| `parallelism`      | s as observed: the most tasks running at one instant, not the theorem's slot count                 |
| `bound`            | max(Lk, Wk / s)                                                                                    |
| `ratio`            | makespan over bound                                                                                |
| `relation`         | the build readiness relation the protocol declares, `publish`, `build` or `none` (§19.2a)          |
| `observedRelation` | the strongest relation every consumer build in the records honoured, from `consumerBuilds`         |
| `observedCriticalPath`, `observedCriticalChain` | Lk and its chain under `observedRelation`, only where that differs from `relation` |
| `violations`       | every edge of the declared precedence whose later task started before the earlier one had ended     |
| `tasks`            | per kind, `build`, `publish` (the uploads) and `npmPublish`: count, total, median, max and failed  |
| `taskTimes`        | every build and upload: package, kind, start after the release's start, and duration               |
| `untimed`, `unknown`, `straddling` | shipped packages without a build or an accepted upload, record packages outside the graph, and records crossing the release's edge |

The precedence runs over the dependency graph the clone's manifests declare: every package builds before it
publishes, a provider publishes before its consumer, and a consumer's build waits for its providers' publications
under `publish`, their builds under `build` and nothing under `none`; a package that ran no task of a kind passes its
providers through. The relation is declared per tool in its protocol, from that tool's configuration: dispat's fixture
leaves `isBuildWaitingPublish` at its default, `false`; `lerna publish` packs every package, running `prepack`, in
dependency order before it publishes any; the nx fixture declares no `dependsOn` for the build target its
pre-version command runs; `changeset publish` publishes in chunks of the dependency graph and npm runs `prepack`
inside each `npm publish`; Turborepo's build task depends on `^build`, and every build ends before Changesets versions
anything. The records are held to it edge by edge, within the 50 ms the step and record clocks may
differ by.

Before the 1.11 speculative version frames, dispat's `observedRelation` read `publish`, because a consumer's version
frame waited for the provider's record; a consumer in the plan only through its provider's propagation now versions
and builds after the provider's build, so the timing shapes record `build`, the declared relation (§19.2a). Older
records still show `publish`, and for them `timing.py` keeps Lk under the observed relation beside the declared one,
which the report puts right after the release span. The difference was the graph dispat ran, not overhead.

The wide fixture (`fixture.py <root> <flavour> --wide`, with `fixture.py --packages wide` printing its names) is
`core`, a chain of `WIDE_CHAIN` packages `chain1`, `chain2`, ... each depending on the one before it, and `WIDE_LEAVES`
leaves `leaf01`, `leaf02`, ... depending on `core`, tilde ranges throughout, baselined and published like the six.
`common.sh` exports the wide names as `EXPERIMENT_PACKAGES` for the wide cells, and the fixture refuses a list that is
not its shape. Its pending change is `feat(core)^^` for dispat, every transitive consumer, which is what lerna and nx
release on their own; the six keeps `feat(core)^`, direct consumers only, and changesets gets `core: minor` alone in
both scenarios.

Every timing cell holds every tool to the same sentences: the plan named the packages it would release, the release
exited 0, it shipped every package the plan named at the version it named and nothing else, every package that
shipped is consistent, and the release honoured every edge of the precedence it was measured under. A cell whose
records hold no build or no upload of the release, miss a shipped package's build or accepted upload, name a package
outside the graph or straddle the release's span is not a record and fails. The report sets each tool's plan beside
the dispat cell's plan of the same scenario and records agreement or the differences.

The campaign runs the timing cells after every other cell, one at a time, so no other cell shares the host with one.

### The build experiments

The build experiments time one workload built twice, for two backends or architectures, by two executors, once per
tool and mode. Every cell runs on the host that started it: there is no cloud machine and no remote executor. Each
cell is one container from the workload's image, `dispat-experiments-llvm` or `dispat-experiments-linux-kernel`, which
is the experiments image above plus the workload's toolchain and pinned source. Inside it a coordinator and two
executor processes each work in a checkout of their own.

| Tool         | Mode             | What runs                                                                                             |
|--------------|------------------|-------------------------------------------------------------------------------------------------------|
| `dispat`     | `compilation`, `interpretation`, `hybrid` | `dispat run build` on the coordinator with both executors as choreographers, in that distribution mode |
| `nx`         | `manual-split`   | the harness gives each executor one backend and runs `nx run <package>:build` there                  |
| `lerna`      | `manual-split`   | the harness gives each executor one backend and runs `lerna run build --scope <package>` there       |
| `turbo`      | `manual-split`   | the harness gives each executor one backend and runs `turbo run build --filter=<package>` there, uncached, with `--env-mode=loose` and telemetry off, as in the mode cells |
| `changesets` | `distributed`    | nothing: Changesets has no build executor, so the record is `unsupported` with no duration           |

`manual-split` is the harness's assignment, not the tool's scheduling. Nx and Lerna distribute tasks only through Nx
Cloud, and Turborepo has no distributed executor, so `manual-split` is its one mode. Its fixture adds a
`packageManager` field to the workspace manifest and a `turbo.json` with one uncached `build` task; the Nx and Lerna
fixtures are unchanged. Their native `distributed` mode remains available by hand: it needs `NX_CLOUD_ACCESS_TOKEN` and
`EXPERIMENTS_NX_CLOUD_ID` in the caller's environment, with `NX_CLOUD_API` and `NX_CLOUD_ENCRYPTION_KEY` for a custom
endpoint, and records `blocked` with no duration without them. No release passes those credentials.

```sh
# every cell of one workload, one at a time, into coverage/experiments/
EXPERIMENTS_BUILD_WORKLOAD=llvm EXPERIMENTS_BUILD_PROFILE=smoke \
  dispat exec build-experiments --for pkg:experiments --in pkg:experiments

# one cell, once the image is built
EXPERIMENTS_BUILD_WORKLOAD=llvm TOOL=dispat DISTRIBUTION_MODE=hybrid \
  dispat exec build-cell --for pkg:experiments --in pkg:experiments
```

`build-image` builds the workload's image under a buildx cache scope of its own, `experiments-llvm` or
`experiments-linux-kernel`, so a later run replays the toolchain and source layers. It uses the docker driver of the
current context, because that is the builder that can start from the experiments image the same script loaded. In
Actions the cache needs that daemon's containerd image store, which the release job turns on. `build-cells` prints the
campaign, `<tool> <mode>` per line, and `build-experiments` runs it: it removes the workload's previous records, reads
the image's source once so that no cell is the one that pays for a cold page cache, runs each cell alone, and hands
the records back to the caller's user however it ends. A failed dispat cell stops the campaign and fails it. A failed
Nx, Lerna, Turborepo or Changesets cell is a record of that tool and the campaign continues.

| Variable                     | Default | Meaning                                              |
|------------------------------|---------|------------------------------------------------------|
| `EXPERIMENTS_BUILD_WORKLOAD` | none    | `llvm` or `linux-kernel`                             |
| `EXPERIMENTS_BUILD_PROFILE`  | `full`  | `full` or `smoke`                                    |
| `EXPERIMENTS_BUILD_TIMEOUT`  | `4h`    | the limit of one cell, from its start to its verdict |
| `EXPERIMENTS_BUILD_JOBS`     | `2`     | Ninja or Make jobs on each of the two executors      |
| `EXPERIMENTS_BUILD_CPUS`     | `4`     | the container's CPU quota for the whole cell         |
| `EXPERIMENTS_BUILD_REPETITIONS` | `1`  | rounds of every cell; each round runs every cell once |

The records land beside the release experiments' records, as `<workload>-<profile>-<mode>-<tool>-<trial>-r<n>/`, with
the console of every repetition appended to `<workload>-<profile>-<mode>-<tool>.log`. `build-experiments` runs the
cells in rounds, every cell once per round, so a host that warms up or slows down shifts every cell alike. The report
sets a summary per tool and mode above the cells: completed trials of all trials, and the elapsed time's median,
range and count. A failed, blocked or unsupported trial counts as a trial with no duration. Each cell writes `verdict.json`, `observations.jsonl` and
`transcript.txt`; the verdict's `llvm` or `linuxKernel` object records availability, workload, source revision,
resource budget, executor names, duration and artifact digests. The release experiments' sweep clears the whole
artifacts folder before it reruns, so run the build experiments after it when both are wanted in one folder.

The LLVM `full` profile configures and builds LLVM core twice, once with X86 and once with AArch64. Each
configuration builds the default `all` target, including its tools and libraries. Clang and other subprojects,
runtimes, tests, examples, benchmarks, and documentation are disabled equally. The source is
[LLVM 20.1.8](https://github.com/llvm/llvm-project/commit/87f0227cb60147a26a1eeb4fb06e3b505e9c7261), pinned by full
commit and checked again before each task. Both configurations begin with a new build directory. This measures
two independent complete backend builds, not the subdivision of one Ninja graph into remote compiler invocations.
The `smoke` profile builds only `llvm-cxxfilt` and `llvm-size` in both configurations. It is real LLVM compilation
of a subset: its records say so and it is never reported as a full build.

The kernel `full` profile builds [Linux 6.18.59](https://git.kernel.org/pub/scm/linux/kernel/git/stable/linux.git/commit/?id=1253a6aa5d104312bf0992afacc15220ae35bdf9)
with `allmodconfig` for `x86_64` and `arm64`, both cross-compiled on an amd64 host, and builds `vmlinux`, the boot
image and every configured module. The `smoke` profile uses `defconfig` and builds no modules.

Source checkout and toolchain installation happen in the image, outside the measurement. Timing includes executor
startup, registration, scheduling, configuration, compilation, output transport, and coordinator verification. The
verdict's `startup` object splits the part before the first build, both in seconds after the clock started:
`executorsReadySeconds`, when the coordinator's log reported the last executor ready, by the harness's receive time,
and `firstTaskStartSeconds`, the earliest task manifest's start of its configure-and-build operation. A
`manual-split` cell has no readiness report, because the harness starts each executor with its task, and says so in
`reason`.

`manual-split` is the harness's fixed assignment: no scheduling, no transport beyond a file copy and no
verification by the tool. It is a lower bound for this two-task graph, B plus each tool's start, not a scheduler that
competes with dispat's. The report labels it that way.
Returned manifests must identify this run and two distinct executors, and the coordinator checks executable digests,
versions and, for LLVM, a demangling result. Full LLVM builds return five representative binaries from each
configuration rather than every library; the work still builds the complete configured target. Every task's
committed input carries a fresh run identity, and no compiler cache is installed, so no earlier build can satisfy a
measurement. `tools/llvmexperiment` implements the protocol.

The documentation release runs the LLVM `smoke` campaign as a stage of the docs package, on the GitHub-hosted runner
that runs the release. The [docs package's configuration](../../packages/docs/dispat.yaml) holds the settings and
the reasoning behind them: a full LLVM or kernel campaign does not fit in one release job. It runs one repetition of
each LLVM cell, and the mode campaign below, three repetitions per mode, as a stage between the release and the build
experiments.

### The mode cells

The mode cells show how dispat's three distribution modes differ when task time is held fixed. Every task is
`llvmexperiment hold <kind>`: it waits for the cell's hold, leaves its output where the tool expects one, and appends
`{package, kind, version, node, host, pid, start, end}` to the cell's record file. A publication writes a file rather
than uploading, so no registry is part of what a cell measures. The cells record what each mode does. They gate on no
time difference: in this release compilation does the least work, interpretation adds a plan and a frame check on
every node, and hybrid runs as compilation does while withholding the command text of first-only, publish and record
steps from the executors.

```
llvmexperiment modes --cell <wide|chain|release|narrow|skew|long|ladder|chains> \
  --tool <dispat|nx|lerna|turbo|changesets> [--mode <mode>] [--runner <direct|npm|bun|pnpm>] \
  [--delivery <harness|remote-cache>] [--repetitions 3]
```

| Cell      | Fixture                                                                                              | dispat                    | Nx, Lerna, Turborepo                        | Changesets    |
|-----------|------------------------------------------------------------------------------------------------------|---------------------------|---------------------------------------------|---------------|
| `wide`    | 16 independent packages, builds held 250 ms, root budget 16                                          | all three modes, `local`  | `manual-split`, eight packages per executor; `local` | `unsupported` |
| `chain`   | 12 packages in a chain, builds held 100 ms, root budget 12                                           | all three modes, `local`  | `serial`, the chain on one executor; `local` | `unsupported` |
| `release` | a 6-package chain release, consumer builds wait for the provider's publication, a first-only sign step per package, builds and publications held 100 ms | all three modes, `local` | `unsupported`: no distributed release executor that gates builds on publications | `unsupported` |
| `narrow`  | `wide` with a root budget of 3                                                                       | all three modes, `local`  | as `wide`                                   | `unsupported` |
| `skew`    | 16 independent packages, the first 2 builds held 4 s and the other 14 held 100 ms, root budget 16    | all three modes, `local`  | `manual-split` (halves by package order), `best-split` (longest first onto the less loaded executor; a split by turns gives each executor the same packages, so it is not run again), `local` | `unsupported` |
| `long`    | 8 independent packages, builds held 2 s, root budget 8                                               | all three modes, `local`  | `manual-split`, four packages per executor; `local` | `unsupported` |
| `ladder`  | 5 levels of 2 packages, each depending on both packages of the level before, builds held 1 s       | all three modes, `local`  | `waves` (a level at a time, one package per executor, a stop after each level), `serial`, `local` | `unsupported` |

Every cell has two executors with one slot each and an orchestrator that runs no build. A dispat cell runs all three
modes and `local` in one container, `--repetitions` rounds of them, each round in rotated order so no mode always runs
first.

`skew`, `long` and `ladder` are the shapes in which a coordinator can pay for itself, set beside the static splits
a user writes without one. A package that holds for its own time states it in its manifest as
`experimentBuildHoldMilliseconds`, which the held task reads before the cell's single duration. `waves` gives the
target no dependency, because the harness orders the levels and a tool told of the dependency would build the
provider again on the executor that runs the consumer.

`--mode` runs one mode the tool has in the cell: a dispat distribution mode or `local` for dispat, a split or `local`
for the others.

Nx, Lerna and Turborepo have no distributed executor of their own, so each runs the same static splits, one
`nx run-many`, `lerna run` or `turbo run build` per executor checkout with one slot. Their build target is the same:
uncached outside reading C, and in a dependent cell waiting for its providers' builds (`dependsOn: ["^build"]`) except in `waves`.
Turborepo's fixture is the workspace manifest with a `packageManager` field, which Turborepo refuses to run without,
and a `turbo.json` holding that one task; it writes no `nx.json` or `lerna.json`, and the Nx and Lerna fixtures are
unchanged. It has no lockfile, which Turborepo reports as a warning and uses only to hash dependencies for its cache.
`turbo run` takes `--cache=local:,remote:`, `--env-mode=loose`, because Turborepo otherwise hands a task only the
variables `turbo.json` names and the held task reads its record file and hold from the environment, and
`--ui=stream --log-order=stream`. The harness sets `TURBO_TELEMETRY_DISABLED=1`, and Turborepo uses no daemon
for `turbo run`.

A row is a mode and a runner, what starts each held task. The campaign runs two readings of the comparison:

| Runner   | Each task runs as                                                        | Tools                     | Reading |
|----------|--------------------------------------------------------------------------|---------------------------|---------|
| `npm`    | `npm run build` of the package's `build` script, which holds              | every tool                | A: the same command line for every tool |
| `direct` | the hold command itself: dispat's script through `sh -c`, Nx's and Lerna's `nx:run-commands` target | dispat, Nx, Lerna | B: the tool's cheapest start |
| `bun`    | `bun run build`, from a `packageManager` of `bun@1.5.0`                  | Turborepo                 | B: Turborepo's cheapest start |
| `pnpm`   | `pnpm run build`, from `pnpm@12.30.1` and a `pnpm-workspace.yaml`        | Turborepo, by hand        | neither |

Every tool's own default keeps the rows recorded before runners were: `direct` for dispat, `npm` for the others.
Turborepo always starts a task through a package manager, so `bun`, whose `bun run` of an empty script starts in about
1 ms against npm's 47 ms and pnpm's 7 ms in the experiments image, is its cheapest start. dispat's `npm` fixture
writes the same workspace manifest as Nx's and Lerna's, gives every package the hold as its `build` script, and runs
`npm run build` as each package's dispat script, so npm finds the same workspace for every tool. dispat starts that
command through `sh -c`, which Turborepo does not, and that shell is the one difference left in reading A. Nx's and
Lerna's `direct` fixture keeps the `build` script, which Lerna selects packages by, and gives the package an
`nx:run-commands` target that runs the hold in the package's folder, so neither starts npm. A row named by its mode
and runner keeps its evidence in `runs/<mode>-<runner>-r<n>/`; a tool's default runner keeps `runs/<mode>-r<n>/`, and a
remote-cache row adds `-remote-cache` before `-r<n>`.

The campaign runs dispat's `npm` rows for compilation in every cell the tools share and for all three modes in
`wide`, and Nx's `direct` and Turborepo's `bun` rows for the splits that were each tool's fastest and its `local` run:
`manual-split` in `wide` and `long`, `serial` in `chain`, `best-split` in `skew`, `waves` in `ladder` and
`best-split` in `chains`. The other splits lose by more than a second, more than the package manager's
starts on their critical executor. Lerna runs its tasks through Nx, so its `direct` rows would repeat Nx's; `--runner
direct` runs them by hand. The release and narrow cells keep each tool's default runner.

Readings A and B make the command line equal, not the work: their Nx, Lerna and Turborepo executors are cloned before
the window and the harness copies their outputs to the first checkout, while dispat's nodes receive the source and
return every output inside it. A row also records its delivery, how the source reached the executors and the outputs
the first checkout:

| Delivery       | Source and outputs                                                                          | Rows                          | Reading |
|----------------|---------------------------------------------------------------------------------------------|-------------------------------|---------|
| `harness`      | executors cloned before the window; the harness copies the outputs after each wave            | Nx, Lerna and Turborepo splits | A or B, by runner |
| `remote-cache` | each executor clones inside the window; outputs through the tool's remote cache, restored by a run on the first checkout | Turborepo `bun`, Nx `direct`, in the split that was each tool's fastest; others by hand | C |
| `mailbox`      | dispat's mailbox and return endpoint inside the window                                      | every distributed dispat row  | C, and A or B by runner |
| `none`         | one checkout, nothing to deliver                                                            | every `local` row             | A or B |

The campaign runs reading C as `manual-split` in `wide` and `long`, `serial` in `chain`, `best-split` in `skew` and
`chains` and `waves` in `ladder`: the fastest distributed split of reading B for both tools. That split is not always
the tool's fastest run: Nx's `local` was as fast or faster in every cell, and Turborepo's through bun in four. A
`local` run has nothing to deliver, so it stands in reading C as it is, and a tool's figure in any reading is its
fastest split or its `local` run, whichever is faster (`fastestRun` in the docs plugin). `--delivery remote-cache` runs every distributed mode that way by hand, with
`--runner` for Turborepo's `npm` row or Lerna. A remote-cache row runs, inside the window:

1. on each executor, `git clone -q --single-branch --no-tags <origin> <empty folder>` from the origin dispat's nodes
   use as their mailbox, named by its path on the same host, then a link to the image's tools, as on a machine that
   has run its install;
2. the executor's share as in reading B with the cache at the tool's defaults, local and remote, read and written:
   `turbo run build` without `--cache=local:,remote:`, `nx run-many` without `--skip-nx-cache` and without
   `NX_SKIP_NX_CACHE`; every task misses the empty cache, runs and uploads its outputs;
3. on the first checkout, which holds the source before the window as dispat's first node does, `turbo run build`
   at Turborepo's default concurrency, `nx run-many -t build --parallel=3` (Nx's default, in place of the fixture's
   `parallel: 1`) or `lerna run build`, over every package: every task is a cache hit and its outputs are restored.

The window closes when that run has exited and every task left one record. A task the restore run misses runs again
and records twice, which fails the repetition, and the cache's record must show one accepted upload and one served
download per package, or the repetition fails. This is the event at which dispat's window closes too: the first
checkout's own process has exited and holds every output. Each executor exits before the restore starts, since the
restore finds only what the executors uploaded; dispat's nodes are long-lived and are stopped after the window, which
favours dispat by the time from the last build's end to the restore run's start. A remote-cache row that times out
once runs no further repetition in its cell, so a hung client costs one run timeout per row. The fixture caches the build in reading C alone: each package's
`turbo.json` entry (`p01#build`) names `$TURBO_ROOT$/artifacts/p01/**`, since the held build writes at the root and
Turborepo caches outside the package only through `$TURBO_ROOT$`, and the Nx target sets `cache: true`. Every machine
gets its own `HOME`, `XDG_CONFIG_HOME` and `XDG_CACHE_HOME`, because Nx 24 keeps its local cache under the home.

The remote cache is the harness's own HTTP server on `127.0.0.1`, started before the window, empty, one per
repetition, closed after it. It stores each artifact as a file under the repetition's folder, renamed into place once
every declared byte has arrived (an Nx upload is linked into place, so the first of two uploads of a hash is kept),
and implements the routes the pinned clients use: Turborepo's status, artifact `GET`, `HEAD` (in the specification,
not sent by Turborepo 2.11.17) and `PUT` and usage events under `/v8/artifacts` ([Remote Cache API](https://turborepo.dev/docs/openapi)), and
Nx's `GET` and `PUT` of `/v1/cache/{hash}`, with 409 for a stored hash ([self-hosted cache
specification](https://nx.dev/docs/kb/self-hosted-caching)), behind a bearer token, the repetition's secret.
Turborepo finds it through `TURBO_API`, `TURBO_TOKEN` and `TURBO_TEAM`, Nx and Lerna through
`NX_SELF_HOSTED_REMOTE_CACHE_SERVER` and `NX_SELF_HOSTED_REMOTE_CACHE_ACCESS_TOKEN`. No hosted service, account or
licence is used. Every cache setting stays at the tool's default: Turborepo gzips its artifacts and signs none
(`remoteCache.signature` is off by default, so no `TURBO_REMOTE_CACHE_SIGNATURE_KEY`), with no preflight; Nx's
self-hosted cache has no signature setting. What still differs: dispat signs its graph and ledger, checks every output
against them and flushes the mailbox, while neither cache signs and the server flushes nothing; the cache is plain
HTTP and dispat's return endpoint HTTPS, both on loopback; the splits are still the harness's, `best-split` with
every duration known; and a clone by path links Git's objects as dispat reads its mailbox in place, where a network
would cost both more. Also unequal, each with the side it favours: the harness is the comparison tools' free
coordinator, starting each executor, wave and the restore run the moment the step before exits (Nx and Turborepo,
most in `ladder`); each executor's exit and Turborepo's last uploads are inside the window while dispat's nodes are
stopped after it (dispat); artifacts are a few hundred bytes, moved up and down by a cache where dispat returns an
output once, so reading C measures round trips, not bytes (neither, at this size); the cache is up before the window
while dispat's return endpoint starts inside it (Nx and Turborepo); Nx and Lerna run with `NX_DAEMON=false`,
`NX_TUI=false` and `CI=true` in every reading (neither on a CI machine; a daemon could start Nx's later `ladder` waves
sooner); and dispat's timed repetitions run at its default log level, untraced, as every tool does, with debug lines
and Git traces only in its untimed evidence repetitions.

Every row of a sweep is held to one result: each package's output in the first checkout with the content its build
wrote, whoever delivered it.

`local` is the same fixture on one machine with each tool's own scheduler and the two executors' slots together:
`dispat run build` or `dispat release` with no `execution` object, no `runOnly` placement and a root budget of 2
(`concurrency: [2]` in the release), `nx run-many -t build --parallel=2`, `lerna run build --concurrency=2` and
`turbo run build --concurrency=2`, the last three in one executor's checkout. It is the baseline a distributed run has
to beat to be worth its coordination, and it compares the four tools' local schedulers on identical held tasks. Its builds may run on any node, and it
fixes no distributed plan, so the plan-digest check leaves it out. A package-script fixture's commands differ, so its
plan digest is compared only with the other modes run through the same runner.
Every repetition rebuilds the fixture at the same path with the same commit dates, so every run starts from the same
commits and configuration, and each process gets its own `XDG_CONFIG_HOME`, so no node-slot journal outlives a run.
Each repetition has a limit of its own (`--run-timeout`, two minutes); a repetition that reaches it is a `timeout`
trial with no duration.

The narrow cell is the shape in which a distributed `dispat run` used to stall: a root budget below the task count.
The campaign runs it for dispat alone, since the other tools' fixed split never meets a root budget. A stall shows as
a `timeout` trial and fails the campaign.

After its timed repetitions, each dispat row runs one evidence repetition, `runs/<row>-evidence1/`, kept in the
record's `evidence` list: the first node at `--log-level debug` and every dispat process with `GIT_TRACE2_EVENT`. It
is not timed. The summary takes no time figure from it and every counted column from it; a record without evidence
repetitions takes its counts from the timed ones, which before these repetitions ran at debug level with tracing. A
failed evidence repetition fails the cell.

Each repetition keeps its evidence in `runs/<mode>-r<n>/` (or `runs/<mode>-<runner>-r<n>/`): the coordinator's and executors' logs with the harness's
receive time in seconds before each line, `records.jsonl`, `window.json`, the origin's refs before and after,
`graph-root.json` (the signed graph every executor fetches), `ledger-events.jsonl` (the kind, task and node of every
signed ledger event) and, in an evidence repetition, `git-processes.json` (Git processes per role and subcommand,
reduced from `GIT_TRACE2_EVENT`). A remote-cache row keeps `cache-requests.json`, every request the cache answered with its status,
bytes and times after the window opened, the restore run's log as `coordinator.log`, and in each executor's log the
harness's lines where its clone started and ended. The verdict's `modes` object holds every repetition's figures, each read back from that folder:

| Field                     | What it is                                                                                         |
|---------------------------|----------------------------------------------------------------------------------------------------|
| `runner`, `delivery`      | per mode: what started each task, and how the source and outputs were delivered; a record without them ran the tool's default runner and the delivery its tool and mode had |
| `wallSeconds`             | the window, from before the executors start to the coordinator's exit and the check that every task left its record; executor shutdown is outside it |
| `firstTaskStartSeconds`   | the first build's start after the window opened, per repetition                                     |
| `executorsReadySeconds`   | the receive time of the coordinator's last `worker ready` line; dispat only                         |
| `hopSeconds`              | per consumer of a chain, its build's start minus the end of what it waits for: the provider's build, or its publication in the release |
| `orderViolations`         | every chain or release edge the records contradict                                                 |
| `planDigest`              | the coordinator's `plan fixed` digest                                                              |
| `counts.gitProcesses`, `gitProcessesPerTask` | Git processes per role, Git's own helpers included, and over the held tasks    |
| `counts.refsCreated`      | origin refs the run added, by kind                                                                 |
| `counts.plansComputed`    | `release plan ready` lines per role                                                                |
| `counts.preparationEvents` | `frame-ready` events on the ledger: the orchestrator's signed preparation of a task's inputs      |
| `counts.claimProposals`   | the claim proposals the coordinator's log shows decided: each `claim accepted` or `claim refused` proposal once, and each continuation |
| `counts.continuationProposals` | the continuations among them: `continuation admitted at the package settlement transaction's tip` or `continuation refused` lines, one proposal where a refusal follows its own admission |
| `counts.proposalsPerAcceptedClaim` | `claimProposals` / the ledger's accepted claims; at least 1, since every accepted claim was proposed, and the report refuses a record below it |
| `counts.effectCommandBytes` | the command text of the tasks only the first node runs, as the graph carrier holds it            |
| `counts.interpretedSegmentTasks` | tasks the carrier labels with hybrid's interpreted segment                                  |

Each mode's `summary` holds every figure's median, range and sample count over its completed repetitions, and how
many it excluded; its counted columns come from the evidence repetitions where the mode has any. The report recomputes the counts and the window's spread from the repetitions and refuses a
summary that differs, a failed or timed-out repetition with a duration, and an unsupported cell that ran a mode.

Campaigns recorded before this release show the first build start at one of two distant values in every mode: a
node put a task whose first claim was refused while the orchestrator prepared its inputs at the end of its ready
queue, so a run started either early or after one pass over all its ready tasks. A node now proposes such a task
again first. Every repetition's value is still kept and shown, so a return of the spread is visible.

A dispat cell passes when every repetition of every mode completed with every task recorded once and every build on a
named executor, every run through one runner fixed the same plan digest, a chain ran in order, and, in the release, hybrid carried no
effect command bytes, every publication followed its build and every consumer build its provider's publication, and
every first-only step ran on the orchestrator. A slower mode is a record, never a failure.

```sh
# every mode cell, one at a time, into coverage/experiments/
dispat exec mode-experiments --for pkg:experiments --in pkg:experiments

# one cell, once the image is built
MODE_CELL=release TOOL=dispat dispat exec mode-cell --for pkg:experiments --in pkg:experiments
```

`mode-image` builds `dispat-experiments-modes`, the experiments image plus the harness and `testreport`
(`Dockerfile.modes`). `mode-experiments` ends by reading its records with that `testreport`, by the rules the
documentation release's report applies, and fails when it refuses one, naming every refused record.
`mode-cells` prints the campaign, `<cell> <tool>` per line, the only place the mode cells are listed.
`EXPERIMENTS_MODES_SCOPE` chooses how much of it: `full`, the default, is every line; `gate` is every dispat line, every
line that records `unsupported`, and Nx, Lerna and Turborepo in `wide` and `chain` only, which still run every reading of
the comparison through the harness.
`EXPERIMENTS_MODES_REPETITIONS` (three) and `EXPERIMENTS_MODES_CPUS` (four) set a cell's repetitions and CPU quota.
The records land as `modes-<cell>-<tool>-<trial>/`, with the console in `modes-<cell>-<tool>.log`. A failed dispat cell
fails the campaign after every cell is recorded; a failed Nx, Lerna or Turborepo cell is a record of that tool. The release
experiments' cache ignores the `llvm-`, `linux-kernel-` and `modes-` folders, which every release measures again. The
release experiments' sweep clears the whole artifacts folder, so run the mode cells after it when both are wanted in one
folder.

`candidate-modes` is the campaign on an unpublished candidate, the form both workflows run. It takes the candidate
variables below and `EXPERIMENTS_EVIDENCE`, a folder for the identity record (`candidate-record`), the cell list and
the image description, which it writes whatever the campaign ends with, and it exits with the campaign's status. It
runs the `gate` scope unless `EXPERIMENTS_MODES_SCOPE` is set, because both lanes that run it have 45 minutes; the
documentation release runs `mode-experiments` itself, the full campaign it publishes. The
release runs it in the `modes` lane of its test matrix, beside the release experiments' lane, and the tests workflow in
the `mode-experiments` job; a failed dispat mode cell fails either, and in the release it blocks publication.

### The catch-up

Every step a protocol runs is typed, `step <kind>:<name> <command...>`: `release` is one of the tool's own release
commands, `manual` is anything done by hand (a commit, a push, a checkout, a reset, a publish or build outside the
tool), and `query` is a read-only question such as `dispat status`, `lerna changed`, `nx release --dry-run` or
`changeset status`. A step without a kind ends the run before its command runs. `catch_up` moves the protocol from the
`initial` phase into the `catch-up` phase once the fault is gone, and every step is appended to `steps.jsonl` as
`{step, exit, kind, phase, seconds}`.

`lib/recovery.jq` summarises the catch-up phase into the verdict's `recovery` object:

| Field             | What it says                                                                                    |
|-------------------|-------------------------------------------------------------------------------------------------|
| `runs`            | uninterrupted passes of the tool's own commands; a manual step or a failed command ends one     |
| `releaseCommands` | the tool's own release commands                                                                 |
| `manualCommands`  | the steps done by hand                                                                          |
| `converged`       | whether the release ended settled                                                               |

A query is never counted. A release ended settled when the last observation has every package consistent or at its
baseline, the clone clean and level with its origin, and the tool's own next plan empty. The next plan is the tool's
answer to the last question of the catch-up: `dispat status --require-release` exits 3, `lerna changed` exits 1 and
lists no package, nx writes no new version, and changesets lists no package to bump. A protocol without a catch-up
phase writes no `recovery`, and the report reads it as not measured: the midrelease protocols are typed but measure
none, the orphan protocols measure the recovery after the refused upload, and every propagation protocol measures its
catch-up.

The build-fault propagation cells ask whether the provider shipped, the consumer was withheld, and the next release
finished the consumer without republishing the provider. The registry-refusal cells ask a different safety question:
whether dispat reports `E228`, retains its remote release lock, and refuses a fresh release with `E336` before any
second upload or tag. Their `recovery.converged` value remains false. Compared tools still run their ordinary
commands under the same injected fault; their verdicts describe what happened rather than gating the campaign.

### The colleague's push

The colleague is a second clone of the origin. A shim placed first on `PATH` for the duration of the tool's release
command records every git call the tool makes, and fires the colleague's commit and push once, right before the first
`git push` that is neither the release lock's nor a commit. dispat's push of its release lock precedes the plan and is
excluded by name, and so are its pushes of publication receipts, which accompany each publish; a `git commit` never fires the injection, because the shim reads the git subcommand rather than the
whole command line.

The interleaving is therefore a point in each tool's own sequence rather than a timer, the same every time and the
same for every tool. Where in the release that point falls differs by tool, and that difference is part of the record:

- **lerna** commits and tags, then pushes the branch and the tags together, and publishes afterwards.
- **nx** commits and tags, then pushes the branch and the tags in one atomic push, and publishes afterwards with
  `nx release publish`. nx 23.1.2 pushed before it committed or tagged, and left the version bumps staged in the index
  when the push was refused.
- **changesets** makes no push of its own: it versions, commits, publishes and tags, and the push is the operator's,
  so the injection fires on the command the protocol runs rather than on anything the tool does.
- **Turborepo's flow** builds, then Changesets versions and commits, publishes and tags; the push is the operator's, as
  under changesets.
- **dispat** publishes first and pushes the branch last. Each package's publication receipt reaches origin the moment
  the package publishes, so when the branch refuses the push the release exists on the registry, in this clone, and as
  one receipt per package on origin. The dispat cell asserts that order from the recorded git calls, and that no receipt
  is left once the tags are on origin.

After the tool's run, the experiment performs the recovery an operator is left with, `git pull --rebase` and
`git push --follow-tags` for the tools that leave a refused push behind (taking the release's side of a conflict), and
then asks each tool what it would release next: `lerna changed`, `nx release --dry-run`, `changeset status`,
`dispat status`. For dispat it then runs the release again from the same clone.

dispat's orphan fixture opts `cli` into `revertOnFail`, but that worktree rule cannot prove a refused registry upload
has ceased. The protocol verifies that earlier successful packages remain durable, `cli` has no new tag, `E228`
retains the remote lock, and a fresh release is fenced with `E336` without another upload. The fixture does not
remove the lock or claim automatic recovery from an uncertain external publication.

### What is observed

After every step, `lib/observe.py` reads the clone, the origin and the registry and joins them into one state per
package:

| State        | Meaning                                                                            |
|--------------|------------------------------------------------------------------------------------|
| `consistent` | the registry's version is tagged on origin and the tag is reachable from `main`    |
| `orphan`     | a tag names a version the registry does not hold                                   |
| `unpushed`   | the tag exists in the local clone only                                             |
| `dangling`   | the tag is on origin but outside `main`'s ancestry                                 |
| `unrecorded` | the registry serves a version no tag names                                         |
| `baseline`   | nothing beyond the fixture's 1.0.0                                                 |

The `dangling` state is what a rebase after a refused push produces: the release commit is rewritten, the tags stay on
the original, and the next plan of a tag-driven tool sees everything as changed again.

Each package's row also carries the manifest the clone's working tree holds at that moment, its version and its
dependency ranges. The registry says what shipped and the tags say what was recorded; neither says what the checkout
now claims about its providers, and a reconciled range or a rolled back version rewrite is visible nowhere else. That
reading is what the propagation cells assert their range claims from.

The origin's row lists dispat's publication receipts, `refs/dispat/receipts/<tag>`, beside its tags. A receipt stands in
for a release tag that waits for the release commit, and a finished release leaves none, which every dispat cell
asserts after its last release.

Nothing is written into the repositories under test. The observer builds a scratch bare repository beside the fixture
at each observation and fetches both sides into it under separate ref namespaces, so the origin's refs and the clone's
are distinguishable and neither the clone nor the origin is touched. An observer that fetched into the clone would
give the next `git pull --rebase` of a recovery a fetch it never performed.

The registry is read through the fault proxy's own decision log as well: every request, the package it names, and the
status it ended in. The count of accepted uploads behind "the provider was published once" is read from it, counting
from the line the baseline publication ended at, and so is the refusal that proves a publish fault fired. A refusal
the protocol gated names its gate in the same line, `DENY PUT /core (package core) after <path> -> 502`, or says the
gate timed out.

## Running

The experiments are the `experiments` package's scripts in the root `dispat.yaml`, and the results land in
`coverage/experiments/<cell>/` at the repository root, beside the coverage profiles a test run leaves. Nothing under
this folder is written to: a run is reproduced, not kept.

```sh
# every cell, four at a time, into coverage/experiments/
EXPERIMENTS_DISPAT_VERSION=1.7.1 dispat exec experiments --for pkg:experiments --in pkg:experiments

# one cell, the by-hand form
EXPERIMENT=midrelease TOOL=dispat SCENARIO=conflict \
  dispat exec experiment --for pkg:experiments --in pkg:experiments

# the table, to the terminal and to a job summary
dispat exec summary --for pkg:experiments --in pkg:experiments

# every campaign cell, one `<experiment> <tool> [scenario]` per line
dispat exec cells --for pkg:experiments --in pkg:experiments
```

`build` takes the version from `EXPERIMENTS_DISPAT_VERSION`, or the newest `docker/dispat-alpine/v*` tag when it is
unset. To measure an unpublished candidate, set `EXPERIMENTS_DISPAT_ARTIFACT` to its executable and
`EXPERIMENTS_DISPAT_ID` to an explicit identity such as a full commit plus build target. Candidate mode records that
identity and the executable's computed SHA-256 in every verdict; shipped-image mode remains the default. `EXPERIMENTS_ARTIFACTS` moves the
artifacts folder, `EXPERIMENTS_JOBS` sets how many cells run at once (four), and `EXPERIMENTS_EXPECT=0` records a dispat
cell without gating on its verdict.

The release's parallel test matrix runs the standard campaign against the checkout binary before publication.
Its artifact retains the source revision, workflow run and attempt, binary identity and SHA-256, declared cells, recorded results and image metadata. A failed candidate campaign blocks publication. These candidate records stay separate from
the published-image records used by the docs package's experiment stage.

The release workflow restores the newest published-image records for the current harness. The docs package's `experiment` stage
reuses them only when the experiments image id is identical, the manifest names the exact current cell list, every
verdict and observation stream parses, and every dispat verdict passed. The image id covers the published native
binary, pinned comparison tools and harness. A version or protocol change therefore reruns every cell, as does
any missing, corrupt, partial or failed record. Only the release workflow writes the records the site is built from;
a run by hand, with `dispat exec experiments`, measures any released version.

The campaign is whatever `cells` prints and nothing else counts it. The sweep pipes that list into `xargs`, the
cache manifest stores it verbatim, and the report's headline counts the records
it found. A cell added to `cells` is therefore a cell every one of them runs, with no number to update anywhere.

New timing cells also retain `executionMeasurement` beside the existing `timing` figures. Before the first release
command, the producer captures package dependencies, the selected plan, readiness configuration and source inputs.
Its graph is explicitly an analysis projection of build and registry-upload operations, with unselected operations
retained as virtual dependency relays. It is not a native executor graph and lists omitted work.

The additional records use unrounded local monotonic durations. The shared `execution-measurement` command derives
and validates the formulas; the producer does not duplicate them. Nominal work arithmetic assumes compatible
reported seconds and records that relative clock-rate uncertainty is unknown. Unmapped task span, overlap and
unestablished resource capacity remain null with reasons. The older wall-clock `timing` fields keep their existing
meaning and rounding. Other experiment cells do not acquire reconstructed measurements.

Every new timing run has a unique directory under `execution-measurements/<trial UUID>/`, containing the captured
inputs, raw task and step records, environment, digests and derivation output. Set `EXPERIMENT_REPETITION` to a
positive repetition number when invoking a container. The campaign keeps these directories when it replaces the
current cell results, so reruns and failed trials do not overwrite earlier evidence.

Underneath, one cell is one container:

```sh
docker buildx build --file tests/experiments/Dockerfile \
  --build-arg DISPAT_VERSION=1.7.1 --build-context measurement-source=./tools \
  --load -t dispat-experiments tests/experiments
docker run --rm -v "$PWD/coverage/experiments:/artifacts" dispat-experiments midrelease dispat conflict
```

The binary under test is copied out of the published `yohimik/dispat-alpine:<version>` image, so the experiments run
the exact bytes a release shipped and never a build of the checkout. The other tools are installed into the image from
a committed lockfile at their pinned versions; no phase installs anything over the experiment registry.

Each run leaves `coverage/experiments/<experiment>[-<scenario>]-<tool>/` with the transcript, every step's output and
`steps.jsonl`, one observation per step, every failed expectation's own output, the registry's and the proxy's logs,
the git calls the tool made (`git-calls.log`, one JSON object per line, with the injection marked), the worker's log
for the distributed cell, `recovery.json` when a catch-up phase ran, and `verdict.json`. A timing cell adds
`timing.jsonl` (the build, upload and `npm publish` records), `timing.json` (the figures, also the verdict's `timing`
object) and `plan.json` (the plan read from `step-plan.log` and what the tool was told, also the verdict's `plan`
object). Every step in `steps.jsonl` carries its wall-clock `started` and `ended` besides its `seconds`. Mount the folder over `/exp`
(`-v "$PWD/tests/experiments:/exp:ro"`) to iterate on the scripts without rebuilding.

## Layout

```
Dockerfile         the runtime: dispat from its image, the other tools, verdaccio, python
tools/             the compared tools' manifest and lockfile, installed with npm ci
run.sh             entrypoint: one experiment, one tool, one fresh registry
lib/common.sh      typed steps, observe, assert, verdict; the registry and the fault; the colleague and the shim
lib/recovery.jq    the catch-up summary a verdict carries
lib/fixture.py     the six-package and wide fixtures in one flavour per tool
lib/observe.py     the state reader, through a scratch observer repository
lib/git-shim       the recording, injecting git
lib/npm-shim       the npm that times every publish it forwards
lib/plan.py        a tool's plan, read from its plan command's output
lib/timing.py      a timing cell's figures
lib/failproxy.py   the 502-injecting reverse proxy in front of verdaccio, with gated refusals
lib/cache.sh       the validation of a persisted campaign
Dockerfile.modes   the mode cells' image: the experiments image plus tools/llvmexperiment and tools/testreport
orphan/<tool>.sh   the orphan protocol per tool: dispat, lerna, nx, changesets and turbo
midrelease/<tool>.sh
propagation/<tool>.sh
timing/<tool>.sh
```

The harness's own tests run in the `shellcheck` target of `Dockerfile.gotest` (`dispat exec shellcheck`). The shell
ones run beside shellcheck over every script here: `lib/recovery-test.sh` holds the catch-up summary to each way a
catch-up can go, `lib/cache-test.sh` holds the campaign cache to what it may reuse, and `lib/npm-shim-test.sh` holds
the npm shim to what it times. The Python ones run in the step after it, which gives git the identity the fixture
commits with: `lib/fixture-test.py` holds each flavour to what it is told and where it builds,
`lib/failproxy-test.py` holds the proxy to its decisions and its gate, and `lib/plan-test.py` and
`lib/timing-test.py` hold the plan readings and the figures to recorded outputs and hand-made records.
