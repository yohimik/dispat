import {DemoScene} from '@site/src/components/DemoScene';
import DistributionModesStatus from './_distribution-modes-status.mdx';

# Distributed execution

Use workers to run parts of a release on other machines. The first node is the **orchestrator**. It also
executes eligible tasks, and it alone advances canonical task and ledger refs, publishes artifacts, and writes
release records. Other **choreographers** execute eligible work, create their own pending and outcome Git branches,
and return claim and result requests to the orchestrator over the authenticated non-Git channel.

`--distribution-mode=compilation` is the default and the supported mode; `hybrid` and `interpretation` are
[experimental in 1.11](#choosing-a-mode). The orchestrator computes the plan and graph,
creates an inert branch for every executable logical task before work starts, and publishes a signed readiness feed.
Workers select eligible ready tasks from that graph. In `interpretation`, every admitted node independently derives
the same semantic plan and graph from the pinned input, verifies both digests, and chooses locally ready work.
In `hybrid`, choreographers pick up compiled nonpush commands while the first node evaluates native preparation,
publication and recording policy after exact prerequisites settle. The signed task graph binds the partition and
operation policy, retaining dependency gates in both directions. The orchestrator validates and persists each
exact proposal in every mode. An accepted signed claim and a
confirmed remote pending ref permit the command to start. A missing input, different digest, or missing required
attestation refuses execution before any claim. All modes use the same signed attempt limits and recovery rules.

Run the same dispat version on every node because, in `interpretation`, a worker quarantines the run locally
if a prepared task has a releasing provider and only one node in the worker–orchestrator pair has the fix
for provider listings. Nodes must also agree on the artifact environment: mixed versions can derive different
prepared frame digests or leave canonical values stale on a worker that only understands the older names.

To try it, [configure the nodes](#configuring-the-nodes), [start a worker](#starting-a-worker), then choose
[where stages run](#where-a-stage-runs) and [which build artifacts travel](#build-artifacts-as-inputs). Read the
[security section](#security-what-distributed-execution-exposes-and-how-to-contain-it) before sharing a pool or using
a public repository as its mailbox. For a stalled or uncertain run, go to [recovery](#locks-failure-and-recovery).

With no `execution` object or an empty `choreographers` list, releases still run on one machine. The same node pool can
also run [`dispat run` scripts](#running-scripts-on-workers) without releasing anything.

Distributed first-node and worker processes currently require Linux or macOS. Their shared weighted node-slot
journal needs verified owner-only storage and durable directory updates; Windows distributed execution is refused
before task effects. Local execution without worker links and without explicit shared node capacity remains
available on Windows.

## When to choose it

Workers are useful when several long builds can run independently, or when a release needs platforms the
current machine cannot build for. Look at the dependency graph: more nodes help only while several tasks are ready.

For short builds, start with one machine. Each delegated task transfers a source snapshot, prepares a checkout and
sends artifacts back. That setup can take longer than the build itself.

|                                          | One machine                                     | Orchestrator and workers                           |
|------------------------------------------|-------------------------------------------------|-----------------------------------------------------------|
| Where build commands run                 | the machine the release was started on          | a worker, or the orchestrator when eligible        |
| Where publish commands run               | the machine the release was started on          | the orchestrator                                         |
| Where release locks and records live      | one machine                                     | the orchestrator alone                                    |
| Where the plan is derived                 | the first node                                  | the first node in compilation; every admitted node in interpretation, from identical pinned input |
| What a build product travels as          | a folder in the checkout                        | a verified manifest and bytes returned to the orchestrator |
| What has to exist beforehand             | the checkout                                    | a shared signing secret and a fixed authorization policy; late workers may join while tasks run |
| What a lost machine costs                | the run                                         | the packages that node was working on                     |
| Extra failure to read                    | none                                            | a claim, return-channel or Git coordination failure        |

Measure your own graph, machines and transfer time before assuming that a larger pool will shorten the release. On tasks
of 100 ms to 2 s, the [mode cells](./internals/experiments.mdx#distribution-modes) with the binary of commit 3ea54315
show a distributed dispat run about 0.5 seconds behind Turborepo's run of a fixed hand-made split of the same tasks over
the same two executors, whether every tool starts each task with the same `npm run build` or each with its cheapest
start. With `npm run build` for every tool, dispat is ahead of Nx's and Lerna's runs in five of the six cells and
behind Nx's in the sixth; with each tool's cheapest start, it is behind them too. The split has no scheduling, transport or
verification, and the cells' mailbox is on the same host as the nodes, read and written in place. How much depends on
the machines and the dispat version, so read the figures the cells record for the revision you run. A pool can pay off
only where the builds are long enough to outweigh that coordination.

### Choosing a mode

`--distribution-mode` chooses how the nodes agree on the work. All three run the same plan, take the same locks and
publish on the orchestrator.

<DistributionModesStatus />

- **`compilation`** (the default) does the least work on every node. The orchestrator plans once and signs the graph;
  the other nodes verify it and run their tasks. Choose it unless you need what one of the others adds.
- **`hybrid`** (experimental) runs as compilation does and keeps the command text of first-only, publish and record
  steps away from the other nodes. In the release cell, 306 bytes of such command text reached the peers in
  compilation and in interpretation, and none in hybrid. A `dispat run` sweep has no such steps, so in hybrid it runs
  exactly as in compilation. Choose it when those commands should not be readable on build machines.
- **`interpretation`** (experimental) makes every node derive the plan and the graph from the pinned inputs itself and
  check every task frame, so no node acts on a graph it did not derive. That costs work on every node: each executor
  plans too, its first task starts 0.01 to 0.06 seconds later than in compilation, and the executors start 1.2 to 1.5
  times as many Git processes per task, while the first node starts fewer in every cell but `release`. In `wide`, for
  example, the executors started 8.1 Git processes per task against 6.4, and the first node 5.5 against 7.8. These are
  the [mode cells](#which-mode-for-which-workload) at commit 084e7d5f. Choose it when each node must verify the run
  independently, not for speed. A node checks out the pinned inputs to plan them as soon as it has answered the run's
  probe, after it verified the probe's signature and objects. Code its own Git configuration names, such as a
  `core.hooksPath` post-checkout hook or a smudge filter like git-lfs, can run in that private checkout, also for a
  run the node then never joins. No claim is made there and no task command starts.

The animation below runs one release in each mode with an orchestrator and two choreographers.

<DemoScene name="distribution" />

### Which mode for which workload

The mode cells hold every task for a fixed time, so they show what each mode adds and what a distributed run costs
beside a static split of the same tasks. The table is the run of commit 084e7d5f on an arm64 Mac under Docker, with two
one-slot executors: the median of three repetitions per mode and tool, one campaign. Every node named the mailbox by its
absolute path on that host, so dispat read and wrote it [in place](./configuration/execution.md#endpoint), without
`git push`, `git fetch` or `git ls-remote`. A mailbox reached over `https`, `ssh` or `file://` starts a Git process for
each coordination read and write, and a hosted one adds a network round trip to each; the table does not include that
cost. The dispat columns hold for a mailbox read in place only, and so do the Git process counts, hand-off times and
times to the first build quoted from these cells. The Nx, Lerna and Turborepo columns use no mailbox. It ran Nx 24.1.1,
Lerna 10.1.3 and Turborepo 2.11.17. The Nx and Lerna column gives their runs of the fixed splits the harness writes for
each cell. The Turborepo column gives its fixed splits too, and its run on one machine where that was its fastest.
The rows did not run the same command line: dispat ran each task's hold command directly, and Nx, Lerna and Turborepo
ran it as `npm run build`, which starts npm for every task. The [second table](#the-same-command-line-for-every-tool)
compares like for like.

| Workload | compilation | hybrid (experimental) | interpretation (experimental) | Nx, Lerna split | Turborepo | Choose |
|---|---|---|---|---|---|---|
| 16 independent builds of 250 ms (`wide`) | 2.87 s | 2.86 s | 3.06 s | 3.42 s, 3.54 s (eight per executor) | 2.71 s (eight per executor) | compilation |
| 12 builds of 100 ms in a chain (`chain`) | 2.09 s | 2.10 s | 2.19 s | 2.84 s, 2.96 s (the chain on one executor) | 2.07 s on one machine; 2.07 s (the chain on one executor) | compilation |
| `wide` with a root budget of 3 (`narrow`) | 2.84 s | 2.87 s | 3.05 s | no cell | no cell | compilation |
| a 6-package chain release whose builds wait for their provider's publication (`release`) | 2.27 s | 2.24 s | 2.60 s | no cell | no cell | compilation; hybrid (experimental) also keeps publish commands off the executors |
| 2 builds of 4 s among 14 of 100 ms (`skew`) | 5.42 s | 5.43 s | 5.59 s | by turns 5.96 s, 6.06 s; knowing durations 5.92 s, 6.07 s; by package order 9.87 s, 9.96 s | knowing durations 5.29 s; by turns 5.29 s; by package order 9.23 s | compilation |
| 8 independent builds of 2 s (`long`) | 8.52 s | 8.55 s | 8.63 s | 8.90 s, 8.90 s (four per executor) | 8.35 s on one machine; 8.35 s (four per executor) | compilation |
| 5 levels of 2 builds of 1 s (`ladder`) | 5.62 s | 5.62 s | 5.82 s | level by level 6.73 s, 7.37 s; serial 11.80 s, 11.81 s | 5.44 s on one machine; level by level 5.53 s; serial 10.87 s | compilation |
| chains of 1, 2, 4 and 8 builds of 750 ms beside 4 builds of 250 ms (`chains`) | 7.31 s | 7.25 s | 7.40 s | knowing durations 7.74 s, 7.90 s; by turns 9.99 s, 10.17 s; level by level 11.27 s, 12.62 s; by package order 13.69 s, 13.89 s | knowing durations 6.94 s; by turns 9.04 s; level by level 9.20 s; by package order 12.54 s | compilation |

The [LLVM build](./internals/experiments.mdx#llvm-distributed-build) was not measured again at this commit. At commit
48dea18d, `smoke` profile, one run each, with the mailbox named by its `file://` URL, it took 211.5 s in compilation,
207.8 s in hybrid and 207.1 s in interpretation, against 231.2 s for Nx's split and 236.4 s for Lerna's, one backend
build per executor.

Compilation and hybrid are about equal: their medians are within 0.06 s of each other in every cell. Interpretation was
slower than compilation in every cell, by 0.09 s in `chains` to 0.33 s in `release`: every executor plans again, and a
hand-off in `chain` took 0.059 s against 0.052 s. In compilation the first build started 0.17 to 0.24 seconds after the
run began, and 0.34 seconds in `release`; in interpretation 0.19 to 0.27 seconds, and 0.40 seconds in `release`.

In that table all three modes finished before Nx's and Lerna's best run in every cell they ran, whether that run was a
split or on one machine, and Turborepo's best run was ahead in every cell it ran: by 0.02 s in `chain` to 0.37 s in
`chains` for compilation, and 0.31 s there for hybrid, and by 0.12 s to 0.46 s for interpretation. Nx's, Lerna's and
Turborepo's runs paid an npm start for every task there and dispat's did not, so the margins to Nx and Lerna are
smaller with the same command line, as below. The splits are the harness's own fixed assignment, as the
[experiments page](./internals/experiments.mdx#distribution-modes) describes: they do no scheduling, transport or
verification. The harness orders dependent levels across executors for them, nothing moves a task off an executor
that is held up, and the best splits need every task's duration in advance.

#### The same command line for every tool

The mode cells now run every comparison in two readings, which the [experiments
page](./internals/experiments.mdx#what-each-row-runs) describes. In reading A every tool starts each task with
`npm run build` of the package's script. In reading B each tool starts the same hold command the cheapest way it
supports: dispat runs it as the package's script through `sh -c`, Turborepo through `bun run build`, because it always
starts a task through a package manager, and Nx and Lerna through Nx's `nx:run-commands` executor. The table is the
binary of commit 3ea54315 on the same arm64 Mac under Docker, compilation, two executors with one slot each, the
median of ten repetitions per row in two passes, the rows of each tool interleaved in one container. Each tool's column
is its fastest run of the cell, split or on one machine; Turborepo's fastest was its split in every cell but `ladder`,
and `long` in reading A, where it was its run on one machine.

| Workload | A: dispat | A: Turborepo | A: Nx | A: Lerna | B: dispat | B: Turborepo | B: Nx | B: Lerna |
|---|---|---|---|---|---|---|---|---|
| `wide` | 3.20 s | 2.74 s | 3.32 s | 3.47 s | 2.72 s | 2.15 s | 2.33 s | 2.49 s |
| `chain` | 2.60 s | 2.10 s | 2.77 s | 2.94 s | 1.99 s | 1.42 s | 1.58 s | 1.76 s |
| `skew` | 5.86 s | 5.34 s | 6.00 s | 6.15 s | 5.36 s | 4.83 s | 5.00 s | 5.17 s |
| `long` | 8.79 s | 8.30 s | 8.82 s | 8.84 s | 8.51 s | 8.08 s | 8.26 s | 8.40 s |
| `ladder` | 6.02 s | 5.38 s | 5.90 s | 6.04 s | 5.72 s | 5.08 s | 5.27 s | 5.44 s |
| `chains` | 7.91 s | 6.97 s | 8.05 s | 8.30 s | 7.26 s | 6.40 s | 6.62 s | 6.86 s |

dispat was behind Turborepo in every cell in both readings: by 0.46 s to 0.63 s in reading A and 0.43 s to 0.64 s in
reading B, and in `chains` by 0.94 s and 0.85 s, where the order dispat took the chains in varied between repetitions.
In reading A it finished before Nx and Lerna in every cell but `ladder`, where it finished after Nx; in `long` its lead
on Nx was 0.03 s, less than the difference between the two passes. In reading B it finished after both in every cell.
npm added 0.28 s to 0.66 s to dispat's runs and 0.23 s to 0.67 s to Turborepo's, about 50 to 75 ms per task on an
executor for both, so the package manager explains neither the gap to Turborepo nor its size. The gap is dispat's
coordination: its first build started 0.19 s to 0.27 s after the run began, and 0.33 s in `chains`, against 0.02 s for
Turborepo through bun, and each later task on an executor started 42 to 61 ms after the one before it ended, and 89 ms
in `ladder`, against 7 to 11 ms on Turborepo's splits. Hybrid and interpretation were measured through both runners in `wide` and
`long` only, once: both were behind Turborepo in both readings.

In both readings the Nx, Lerna and Turborepo executors' checkouts are cloned before the run starts and the harness
copies their outputs to the first checkout, while dispat's nodes receive the source and return every output inside
the run. A third reading, C, has Turborepo and Nx clone the source inside the run and deliver the outputs through
their own remote cache, as the [experiments page](./internals/experiments.mdx#what-each-row-runs) describes. Its first
measurement, on the same Mac, added a small fraction of the gap to Turborepo's and Nx's runs and left dispat behind
Turborepo in every cell. Against Nx's reading C split dispat was ahead in `long` and `ladder` and slightly behind in the
other four. A run on one machine delivers nothing, so each tool's reading C figure is the faster of its split and that
run. The delivery does not explain the gap. The figures of reading C follow a full campaign.

This table replaces one measured at commit 48dea18d, the median of nine repetitions from three campaigns, where `wide`
took 4.43 s in compilation and lost to Nx's and Lerna's splits by about a second. That run named the mailbox by its
`file://` URL, so the change from it includes the move to a mailbox read in place as well as the engine's changes.
Several changes between 48dea18d and 084e7d5f were timed one by one on the test VM, a 4-vCPU arm64 Linux VM. The figures
below are VM differences, not Mac times: for each change, the median difference between interleaved pairs of runs of the
build without it and the build with it, in compilation, and in how many pairs the build with it was faster. Each change
was paired against its own baseline, so the rows do not add up exactly, and the other commits between the two were not
timed on the VM. The table above includes all of them.

| Change, VM pairs | `wide` | `chain` | `narrow` | `release` | `skew` | `long` | `ladder` | `chains` |
|---|---|---|---|---|---|---|---|---|
| a held-up executor leaves the [share](#which-ready-task-a-node-proposes) | +0.01 s (3/10) | +0.02 s (2/8) | +0.02 s (2/8) | -0.01 s (7/11) | -1.41 s (13/14) | +0.01 s (4/10) | -0.02 s (5/9) | +0.02 s (3/9) |
| fewer Git listings and fetches when a claim, a Result and its receipts are read | -0.22 s (10/10) | -0.27 s (10/10) | -0.16 s (7/7) | -0.17 s (7/7) | -0.18 s (7/7) | -0.11 s (7/7) | -0.11 s (7/7) | -0.14 s (6/7) |
| one shared reader for each Git store's small objects | -0.14 s (7/9) | -0.12 s (8/10) | -0.11 s (4/4) | -0.64 s (4/4) | -0.10 s (4/4) | not paired | not paired | +0.01 s (2/4) |
| a settlement [prepares the one task it readies](#a-finished-task-hands-its-slot-to-the-next-one) at the preparation limit | +0.05 s (2/7) | +0.02 s (3/7) | not paired | -0.09 s (6/7) | +0.02 s (6/12) | not paired | +0.03 s (2/6) | -0.31 s (5/7) |

The share rule for held-up executors took 1.41 s off `skew` on the VM in compilation, 1.52 s in hybrid and 2.06 s in
interpretation. The `release` difference of the shared reader is inflated by one slow run of the build without it. A
difference of a few hundredths of a second, in either direction, is within the pairs' spread.

### When to distribute, and which mode

A distributed run pays a fixed start, about the time to the first build above, and a hand-off for every task: the
first node admits each result and each claim one at a time, so when several executors finish together, each waits for
the others' admissions. A static split by Nx, Lerna or Turborepo pays its tool's start and a smaller cost per task,
and nothing else. These consequences follow, and the mode cells measure each:

- **Even durations, independent tasks.** A split written evenly by hand pays no coordination per task. dispat's
  extra cost is a fixed amount per task on each executor, whatever the task's duration, so it does not catch up with a
  tool that starts as quickly; it only becomes a smaller share of a longer run. In `wide` and `long` (8 builds of 2
  seconds), Turborepo's fastest run finished 0.46 s and 0.49 s before compilation with `npm run build` for both, and
  0.56 s and 0.43 s before it with each tool's cheapest start.
- **Uneven durations.** A split by package order can put the long tasks on one executor while the other idles.
  dispat's executors claim tasks as they free up, so the long tasks spread out, but dispat does not know task
  durations: where the long tasks fall in its claim order decides how evenly they spread. The `skew` cell (2 builds of
  4 seconds among 14 of 100 ms) sets dispat beside the split by package order, the split by turns, and the best split
  a user who knows every duration could write.
- **Dependent levels.** Without a coordinator, a graph whose packages each wait for a whole level before them runs
  either on one executor or level by level, with a stop after each level. dispat starts each consumer as soon as its
  providers end. The `ladder` cell (5 levels of 2 builds of 1 second) sets dispat beside both.
- **Chains of different lengths.** A run lasts at least as long as its longest chain. dispat's executors start the
  longest chain first, counted in tasks, as described in
  [which ready task a node proposes](#which-ready-task-a-node-proposes); a static split keeps each chain on one
  executor and has to balance them by hand. The `chains` cell (chains of 1, 2, 4 and 8 builds of 750 ms beside 4
  builds of 250 ms) sets dispat beside the splits by package order, by turns and by known durations.

In the run of commit 084e7d5f [above](#which-mode-for-which-workload), where dispat ran each hold directly and the
other tools through `npm run build`, dispat's distributed run finished before every run of Nx and Lerna, and after
Turborepo's fastest run in every cell Turborepo ran. With the [same command line for every
tool](#the-same-command-line-for-every-tool), at 3ea54315, it finished after Turborepo's fastest run in every cell, and
before Nx's and Lerna's in every cell but `ladder`, where Nx's finished first; with each tool's cheapest start, after
every tool's in every cell. The 084e7d5f figures:

- **Against Nx and Lerna.** `wide`: 2.87 s in compilation against 3.42 s and 3.54 s for their splits, and 3.36 s and
  3.50 s on one machine. `ladder`: 5.62 s against 6.73 s and 7.37 s level by level, and 5.93 s and 6.14 s on one
  machine. `chains`: 7.31 s against 7.74 s and 7.90 s for the splits that know every duration. The LLVM build at
  commit 48dea18d: 211.5 s against 231.2 s and 236.4 s, one run each.
- **Against Turborepo.** `chain`: 2.09 s against 2.07 s. `wide`: 2.87 s against 2.71 s. `skew`: 5.42 s against 5.29 s
  for its split knowing durations. `long`: 8.52 s against 8.35 s. `ladder`: 5.62 s against 5.44 s on one machine and
  5.53 s level by level. `chains`: 7.31 s, and 7.25 s in hybrid, against 6.94 s for its split that knows every
  duration, while every other Turborepo run of `chains` took longer, from 8.57 s on one machine to 12.54 s by package
  order.

The reason is the hand-off: each finished task costs two ledger transactions on the first node before the next task
is decided, and a split pays nothing of the kind. A hand-off took 0.05 s in `chain` and 0.09 s in `ladder` in
compilation, which counts on tasks of 100 to 250 ms; Turborepo's split took 4 to 11 ms between two tasks when it
started them through bun, and about 60 ms more through npm. In `long`, dispat's run at 3ea54315 was 0.49 s, 6 %,
behind Turborepo's with `npm run build` for both, and with builds of minutes, as in the LLVM build, the hand-off is
lost in the build time.

A release itself is faster with dispat, on one machine: in the
[`timing` cells](./internals/experiments.mdx#planning-and-release-time), the release span, from the first release
command to the end of the last, was 1.57 s for six packages against 2.48 s for
Changesets, 4.28 s for Nx and 4.77 s for Lerna, and 5.26 s for 41 packages against 9.52 s, 20.4 s and 28.5 s,
medians of three runs on the same Mac at commit 48dea18d.

In every cell the `local` row runs the same fixture on one machine with the executors' slots together. All the cells
run on one host, so the executors add no capacity. At 084e7d5f dispat's `local` row, its tasks run directly, was the
fastest of every tool's runs in every cell but `chains`, against the other tools' rows through `npm run build`. There,
Turborepo's split that knows every duration (6.94 s) and dispat's compilation (7.31 s) and hybrid (7.25 s) runs
finished before it (7.39 s). dispat's `local` row was not measured through `npm run build`, so no like-for-like
reading of it exists. Distribute when the executors add capacity or platforms the first
machine lacks, and the graph is uneven or levelled rather than evenly split.

Choose the mode for what it adds, not for speed: compilation is the default, hybrid runs as compilation does and keeps
first-only, publish and record commands off the executors, and interpretation makes every node plan again, which cost
0.09 s to 0.33 s in every cell. Hybrid was within 0.06 s of compilation in every cell. Hybrid and interpretation are
experimental in 1.11.

The [experiments page](./internals/experiments.mdx#distribution-modes) has the full figures for each cell and
revision.

### Recommended layout with one orchestrator

Run one release job as the orchestrator and start its workers beside it. Every node can run eligible build,
test and custom stages before the records. The orchestrator performs the publish stage and pushes canonical
coordination and release refs. Keep registry and release-write credentials there. Workers need a Git credential
that can create their own pending and outcome branches, read access to exact pinned inputs, the shared execution
signing secret, and access to the authenticated return channel; build commands may need separate credentials for
private inputs.

The orchestrator plans the run, compiles the graph in compilation mode, checks locks, validates and persists claims and results,
prepares native source state, authorizes publication, and writes native Git and release records. Run-level hooks
and stages after the records run there. Coordination and preparation consume time; adding nodes helps only when the graph
has ready work and transfer costs leave room for a gain.

## Orchestrator and worker responsibilities

All nodes use the same binary, with different authority for one run:

**The orchestrator owns publication.** It locks the repositories, commits the pinned planning input, verifies the
agreed plan and graph identity, persists task claims and results, runs publication, writes release records and runs
the run-level hooks. It executes eligible build and validation tasks.

**A worker executes work.** It verifies the signed compiled task graph and exact inputs, chooses compatible ready
work within its physical capacity, and requests an exact claim. It runs a task only after
the orchestrator confirms that the authoritative claim landed and the worker confirms its pending branch's
exact remote OID from that accepted task tip. It pushes a signed output or failed branch descended from that pending tip, then returns the
result for the orchestrator to verify and settle.
A stage and its surrounding hooks form a **frame**, which always runs together on one node.

The `dispat choreographer` command serves a node; it does not initiate a release. Processes running under a task's
authority cannot initiate one. A build script therefore cannot start a second release of the repository it builds.

## Configuring the nodes

Configure `execution` on the orchestrator and each worker. The orchestrator's peer list needs the node names:

```yaml title="dispat.yaml on the orchestrator"
runOnly: [choreographer, orchestrator]

execution:
  concurrency: 2
  secretEnv: DISPAT_EXECUTION_SECRET
  choreographers:
    - name: build-a
    - name: build-b
      lateJoin: true
      identityPublicKey: <base64url-ed25519-public-key>
  timeouts:
    preflight: 60s
    admission: 10m
    task: 1h
    cancel: 60s
```

```yaml title="dispat.worker.yaml on a worker node"
execution:
  name: build-a
  endpoint: git@github.com:acme/project.git
  secretEnv: DISPAT_EXECUTION_SECRET
  concurrency: 2
```

The [`execution` reference](./configuration/execution.md) lists every key and default. For this setup, check three
details:

`build-a` must pass preflight before any task begins. `build-b` may join while tasks are already running.
Configure `build-b` with `identityKeyEnv` naming the secret store variable that holds its matching base64url
Ed25519 private seed. Its identity is authorized by the signed bootstrap and its independent signature;
its capabilities and capacity are verified before its
first claim. A worker-only task can wait for an eligible late worker until the signed admission deadline; unrelated
ready work continues. The deadline cannot release an accepted or uncertain claim.

Start a remote-node run with an HTTPS return endpoint reachable by every worker, for example:

```sh
dispat release --distribution-mode=compilation \
  --return-endpoint=https://orchestrator.example:8443
```

`--return-listen=host:port` overrides the local bind address when it differs from the advertised URL. Distributed runs
require the return endpoint with remote workers; a local-only run needs no listener. The Git `endpoint`
in the configuration is a repository URL and cannot substitute for this HTTPS address.
The orchestrator includes its advertised return URL and exact TLS leaf SHA-256 in signed per-run bootstrap data.
A worker reads and verifies that data before sending a claim or result; it needs no separate return URL
in its configuration.

- **Only the startup root selects execution policy.** Space, package, package-folder and imported settings do not
  supply it. A linked peer may have its own `execution`, but the combined run ignores it and logs that at debug level.
  A transferred checkout cannot choose the receiving machine's role.
- **A node's name is its identity in the transport.** The name is written into the branches addressed to it, and the
  worker's `execution.name` has to be the `name` of the orchestrator's link to it.
- **Endpoints contain no credentials.** Supported forms are `https`, `ssh` and `file` URLs, absolute paths and
  scp-like `host:path`. Unauthenticated `http` and `git`, and URLs carrying user information, are refused. Use Git's
  credential helper or `http.extraheader` on the orchestrator instead. The same rule applies when an omitted endpoint
  resolves to the release remote's push URL: a token in that URL fails with `E225` before locking (CCME §28.2).

### The coordination repository

The coordination repository holds authoritative task refs. The orchestrator alone advances those refs. Without an
explicit `endpoint`, it uses the push URL of `commit.remote`, falling back to `origin`; in a composed workspace,
this is the entry repository's remote. A worker fetches pinned inputs and coordination state, creates its own
pickup branches there, and returns claim and result requests through the authenticated non-Git channel.

Task reservations live under `refs/heads/dispat-task-*`, reusable worker notices under
`refs/heads/dispat-slot-*`, and preflight probes under `refs/heads/dispat-worker-*`. Completed task branches
remain as signed records of their finished work, including tasks that produced no files. A worker creates an
immutable `dispat-pending-*` branch for each physical pickup and a descendant `dispat-output-*` or
`dispat-failed-*` branch for its result. These branches have unique pickup IDs; a retry after failure or lost contact
uses a new pickup while an uncertain old lease stays charged until its exact finality is known. The first verified
success settles the logical task. Using the source
repository avoids retransferring objects the remote already has; it receives only the task's changes.

Using the repository itself has consequences worth knowing before the first run:

- **Whatever travels is readable by whoever can read the repository.** Source snapshots, build artifacts, the values
  scripts export and the command text of every delegated stage are pushed to it, so on a public repository they are
  public. A snapshot is the working tree as the orchestrator had it, which includes files that are untracked and not
  ignored and commits that were never pushed, and a host keeps an object fetchable by its id for a while after the
  branch that carried it is deleted.
- **The host's ref rules keep publication under one authority.** Workers need Git write access for their own
  `dispat-pending-*`, `dispat-output-*` and `dispat-failed-*` refs. Protect canonical task and ledger refs,
  release branches, tags and the lock tag from worker credentials on the Git host. A repository-wide contents-write
  token does not by itself restrict which refs its holder can push. On GitHub, use
  [branch and tag rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)
  to restrict creation and updates of the protected refs for the worker App identity.
- **The host's size limits apply.** GitHub warns about a file over 50 MB, rejects a file over 100 MB and rejects a push
  over 2 GB, and one task's artifact set travels in one push. `transfer.maxBytes` bounds what dispat sends; the host's
  limits bound what it accepts.
- **A composed workspace uses the entry repository.** The histories of the peers a task reads are pushed to the entry
  repository's remote, because that is where the node reads them from.

Set `endpoint` to use a different coordination repository. Several workers can share one, and the
orchestrator makes their exact predecessor objects available before granting work.

For a custom mailbox, a supported self-hosted Git server in the same data center as the orchestrator and workers can
reduce transport latency. Point each applicable worker link and node configuration at that `endpoint`; measure
transfer time with the actual repository and artifacts. The mailbox is coordination storage, not a release record.

A coordination repository on the machine the nodes run on can be named by its absolute path. dispat then reads and
writes it in place, without `git push`, `git fetch` or `git ls-remote`, and with the same leases and outcomes. An
exact listing reads the ref files without starting a process. A hook or a setting either side would apply, a large
transfer, or a repository of another user sends the operation back to the Git transport. Objects written in place stay
loose until maintenance packs them. A `file://` URL keeps the Git transport. See
[`endpoint`](./configuration/execution.md#endpoint).

A separate mailbox initially has none of the source objects, so its first task transfers the source's reachable
history. See [transfer costs](#what-to-watch-for) before choosing that layout for a large repository.

### The signing secret

Every message is signed with a shared secret. `execution.secretEnv` names the environment variable each node reads.
Put only that variable name in the configuration; supply the secret through the node's environment.

The secret is symmetric. Every node holding it can sign any message, so it is the trust boundary of the whole pool:
see [the security section](#security-what-distributed-execution-exposes-and-how-to-contain-it) before sharing one
secret across machines of different trust levels.

## Starting a worker

A worker runs [`dispat choreographer`](./cli/choreographer.md). It needs its configuration file, the signing secret in its
environment, and whatever its build commands need:

```sh
export DISPAT_EXECUTION_SECRET="$(cat /run/secrets/dispat-execution)"
dispat choreographer --config dispat.worker.yaml --state-dir /var/lib/dispat/worker --idle-timeout 900
```

Workers need read access to exact pinned Git inputs and an authenticated return channel to the orchestrator.
Git polling does not carry claims or results.

For its first three seconds a worker polls its mailbox every 250 milliseconds, because a worker started beside its run
is usually polled before the run's probe exists. In its first two seconds while it holds no run yet, and for two seconds
after it answers a run's probe while it waits for that run's notice, it polls every 50 milliseconds instead, because
noticing what the orchestrator just wrote is then the next step of the run. After that, an idle worker polls once every
five seconds. When the mailbox is an absolute path to a bare repository on the worker's machine, a worker that holds no
run, or waits for the notice of a run it was probed for, also looks at the mailbox's ref files between polls, a tenth of
the poll period apart and never less than 5 or more than 250 milliseconds, and polls at once when a branch moved. These
looks start no process. An idle worker therefore sees a probe or a run within 250 milliseconds instead of five seconds,
and a worker in its 50-millisecond rhythm within 5. The first four polls started this way that find nothing for the
worker change nothing. Each one after them doubles the time between looks, until it reaches the poll period and the poll
rhythm alone decides. The worker's next probe, task or shorter poll period resets it. A worker on a mailbox that other
runs keep moving therefore polls a few times more and then no more often than its rhythm. A local mailbox with 1024
entries or more under `refs/heads`, or with a symbolic link there, is not watched this way and keeps the poll rhythm
alone. The worker warns `the mailbox is not stamped: polls keep their own rhythm` with the `reason`, once, and again
when the reason comes back after the mailbox was watched for ten minutes or more. A mailbox kept across runs gains
branches with every task, because a run's task, ledger and slot branches stay after it ends, so a pool that reuses one
reaches that bound. Run `git pack-refs --all` in the mailbox between runs: it moves the branches into `packed-refs`, and
the watch resumes at the worker's next poll. A remote mailbox keeps the poll rhythm alone. While it holds a run that can
still offer it a task and has a free slot, it asks the orchestrator to hold its event request for up to 900 milliseconds
and answer as soon as the next signed event is durable, so a task that becomes ready is claimed without waiting for a
poll. The orchestrator holds at most two such requests per worker and 64 in all for a run. It answers a request beyond
that at once, like an ordinary read, and logs `a held event request was answered at once: the listener holds as many as
it may` at debug. A worker whose request comes back with nothing new in less than half the wait polls every 250
milliseconds and asks again on its next poll. An orchestrator from an earlier dispat answers that request with `404`;
the worker then polls every 250 milliseconds while the run can still offer it work. A worker whose slot waits for its
own task's signed outcome holds the same request, so the slot is free for the next task when the orchestrator signs that
outcome rather than on the next poll. On one machine, a task waiting for one of the node's `execution.concurrency` slots
takes it as soon as another task of the same process gives it back; a slot another process on the machine gives back is
found within 100 milliseconds.

At `--log-level trace`, every exchange on that channel is one line on the worker (`return exchange`) and one on the
orchestrator (`return exchange served`), with its path, status, bytes and duration. JSON log timestamps carry
fractions of a second.

With an explicit `endpoint`, a worker needs no existing source checkout or Git repository in its startup folder.
The signed compiled task template supplies commands, environment names and exact source states. The worker creates a
checkout for the work it accepts, while the claim is confirmed, unless git could run a program of the node during the
checkout: see [task checkouts](./cli/choreographer.md#--state-dir).
Without an endpoint, start it in the release repository's checkout. Otherwise, or if that checkout's push URL cannot
serve as a mailbox, startup fails with `E225`.

`--idle-timeout` exits with code `0` after the configured seconds with no claimed or in-flight work, measured from
the last activity. A task whose result could not be reported is not in flight: its slot stays held for the next start
and the worker still stops, but then exits with code `1`, because the unreported result is a failure of the node. Use
it for workers started for one release. `SIGINT` and `SIGTERM` wait for claimed work to finish,
then also exit with code `0`.

## Where a stage runs

Use `runOnly` to choose where a package's build stage can run. The publish stage always runs on the orchestrator.
Supply a value for both positions or a `[build, publish]` pair; the publish position accepts `both` or
`orchestrator`, which both mean orchestrator placement:

```yaml
runOnly: [choreographer, orchestrator]   # build on a worker, publish on the orchestrator

packages:
  ui:
    runOnly: [both, orchestrator] # build anywhere there is room, publish here
  signer:
    runOnly: orchestrator         # this build signs its artefact here
  linux-image:
    runOnly: [choreographer, both]       # worker build; publish still stays here
```

| Value          | What it means                                                                                     |
|----------------|---------------------------------------------------------------------------------------------------|
| `both`         | the default: a build is eligible on a compatible worker or the orchestrator; publish stays on the orchestrator |
| `choreographer`       | build may only be delegated; a run with no worker links is refused with `E225` before any stage runs |
| `orchestrator` | the stage may only run on the machine the release was started on                                   |

The setting follows the same override order as `buildArtifacts` and `buildPlatforms`: root, space, space-folder file,
package, then package-folder file. An override replaces the whole pair. Scalar `runOnly: choreographer` is refused because
it also sets the publish position to `choreographer`; migrate it to `runOnly: [choreographer, orchestrator]`.

Placement follows these rules:

- **A frame runs as one unit on one node.** There is one placement question per frame, not one per command.
- **The orchestrator also has build capacity under `both`.** It joins the pool with capacity
  `execution.concurrency`; the first node and admitted peers can claim compatible ready tasks. A build it keeps
  still captures and admits its declared artifacts.
- **Publication remains here.** `both` and `orchestrator` in the publish position have the same placement. A worker
  value in that position is refused when the configuration loads, whether or not the space has `flow.login`.
- **Pinning costs parallelism.** A frame pinned to the orchestrator waits for one of this machine's own slots, and a
  frame pinned to a worker waits for a compatible node even when this machine is free. A package pinned to the orchestrator is
  not held to the workers' platforms at preflight, which is what lets one machine sign what a pool of other
  architectures builds.

`buildPlatforms` is the other placement filter: the `os/arch` values in Go's spelling that a package's build may run
on, empty meaning any node. A preparation obeys the provider's own `runOnly` and `buildPlatforms`, not its
consumer's.

### The test stage

Configure [`flow.test`](./configuration/spaces.md#stages-and-hooks) or one of its hooks to run a test frame after
build and before publish. Tests check the build's output and use build placement rules:

- **It reads the build's `runOnly` value** with the build's meaning, and the same `buildPlatforms`. A space's login
  does not pin it, because a login is the publication's affair.
- **No node is asked for it first.** Once the build's artifacts are admitted, any node of the run that its `runOnly` value
  and `buildPlatforms` allow may claim it, the node that built the package among them.
- **The package's own admitted artifacts are installed first** on a node that did not build them, together with the
  provider artifacts its build was given, under the same checked input contract. The first node's own pickup installs
  them the same way, into the checkout it materializes for the task. A package that declares no `buildArtifacts` hands
  a node its sources alone, so declare what the test scripts read.
- **It produces no artifact set.** The admitted set stays the one the build reported. What its scripts export travels
  back in the signed result and reaches the publish, as a build's exports do.

The test runs as a separate `<package>:test` task and shares the build budget. Its task kind is `stage`; its `stage`
field supplies `DISPAT_STAGE` and the hook names. Build work keeps its existing `build` kind; publication is local
to the orchestrator.

Run the same dispat version on all nodes: a node whose release reads another bootstrap protocol or compiles another
task graph refuses the run before any task runs, as [one release per run](#one-release-per-run) describes.

### Stages of your own

A [stage the flow defines](./configuration/spaces.md#stages-of-your-own) travels like the test stage, under the
generic `stage` kind naming it, and follows the build's placement rules:

- **Before the release records** it reads the build's `runOnly` value with the build's meaning and the same
  `buildPlatforms`, holds a slot of the build budget, and runs as a `<package>:<stage>` task of its own. Where the
  build reaches it in the [package graph](./configuration/spaces.md#the-order-of-the-stages), it is given the package's
  own admitted artifacts, like the test stage; where it does not, it is given the providers' artifacts, like the build.
  Output sets travel along the graph's edges only, so a stage never reads what a stage beside it produced. It
  produces no artifact set of its own: the admitted set stays the build's, and what its scripts export travels back and
  reaches the stages after it.
- **After the release records** it never withholds the record: it runs on the orchestrator and only warns, as the
  announce stage does.

Two stages the flow leaves unordered are two tasks: they take two slots and may land on two nodes, which is how a
fleet runs every independent stage of a package at once. A stage you define sits beside the test stage by default, so a
package with test and two stages of its own fans out to three nodes once its build is admitted.

## How a run distributes tasks

A distributed release follows the local release stages, with these additional coordination steps:

1. **The locks come first.** Every participating repository's release lock is acquired in name order, before
   anything is planned. A run that would release without the lock is refused: see
   [the release lock](./reference/releasing/release-lock.md).
2. **The plan is fixed and named.** The plan is computed under the locks and hashed into a plan digest, logged once
   as `plan fixed`. Every message of the run states that digest, so a node can refuse work belonging to another
   planning of the same repository. `dispat status` fixes and prints the same digest without starting anything.
3. **Required workers are probed.** Each configured worker without `lateJoin: true` must answer preflight before
   task effects. Its answer establishes protocol, platform, capacity and transfer limits. A preauthorized late
   worker may be absent; it must pass signed admission by the finite `timeouts.admission` deadline.
4. **The finite graph is published.** Once every probe offer has finished or failed, the orchestrator writes the
   local reservation roots. While replies are pending, it can push the signed inert task refs and each node's empty
   notice slot. These refs carry no commands. After a passed preflight it signs the roster of the nodes that passed
   and publishes the graph root, initialization-complete event and node notices. Workers read commands only after
   every required worker has passed. Pushing the ledger and graph root separately adds up to one push, depending
   on how the refs fill the batches. If the early push never starts, graph initialization batches all refs together
   after preflight. If preflight refuses the run, cleanup stops any unsent batches, waits for an in-flight push and
   deletes owned refs at their exact OIDs. It reports refs it cannot settle or that may still land with W244.
   After a refused ledger create, cleanup deletes the inert refs only when an exact read finds both the ledger and
   the graph root absent. Task identity does not change when a late worker joins or a claim is retried. A failed
   initialization batch starts no package work. Local preparation, version, sign and publication do not create
   executable task refs.
5. **Ready tasks are claimed.** Admitted nodes discover compatible ready tasks from the same graph. The first
   accepted authenticated claim owns a task; the broker checks current membership, capacity, placement, budgets,
   source and predecessor objects before accepting it. The worker builds from exact pinned inputs, never from a
   moving ref tip. A late worker can claim a task that already existed before it joined.

What stays on the orchestrator:

| Work                                                          | Why it does not travel                                      |
|---------------------------------------------------------------|-------------------------------------------------------------|
| the sign and version stages and the manifest and lock-file preparation | they write the state every build of the run then consumes |
| the space login                                                | authentication must not travel                              |
| release commits, tags, changelogs, GitHub releases, records     | a worker is never granted the right to write a release ref  |
| `postPublish`, every stage after the records (`announce` by default), `onFail`, `onSkip` and every run-level hook | they observe the run, which exists here          |

What a worker runs: the build frame (`beforeBuild`, the build commands, `postBuild`), the test frame (`beforeTest`,
the test commands, `postTest`) where the package has one, and the frame of every [stage of your
own](#stages-of-your-own) before the records. The publish frame (`beforePublish`, the publish commands and its after
hook) runs on the orchestrator. A frame runs as one unit on one node, so its hooks see that node's files.

**Run budgets and node capacity are separate.** Root `concurrency` limits builds and publishes across the whole run;
adding workers does not multiply it. A task holds its stage slot while waiting for a node. `execution.concurrency`
limits the claimed tasks one node accepts across all runs using it. The orchestrator starts its own sign and version
stages no faster than its `execution.concurrency`, and stages that become ready together start in plan order, so the
package that publishes first is also versioned first and its build can take the first free worker slot. A
publication on the orchestrator does not take its slot ahead of a sign or version stage that became ready before it.

Ready work waits for a compatible free slot. A still-inert worker-only task with no admitted compatible worker at
the admission deadline ends with a signed no-claim outcome. That outcome is distinct from a command result, and
unrelated ready work continues while the task waits.

### When a claim is refused

A node proposes a task bound to the position of the signed feed it last read. The orchestrator first looks the
proposal up: a proposal it already decided gets the same answer again, its claim receipt or its recorded refusal, at
any later position and after the orchestrator restarts. This is how a node whose reply was lost learns the answer. A
proposal that reuses the ID of another proposal of the same task with different contents gets no signed answer at all.
Any other proposal the orchestrator refuses with `stale-epoch` only when something the claim depends on changed after
that position:

- another claim, preparation event, cancellation or decision for the same task;
- a membership change of the proposing node: it joined again, drained or changed capacity;
- a run-level event, such as the run stopping.

Another node's claim of another task, the end of an unrelated task, a preparation event for another task, a refusal
of another proposal (also of the same task), or a refused join does not refuse it. A proposal bound to a position the
orchestrator cannot find in the run's ledger is refused as stale. After a restart the orchestrator rebuilds what it
needs from the ledger it replays and judges a proposal bound to an earlier position the same way, by its
dependencies. Two nodes that read the feed at the same moment both get their tasks on their first proposal: while it
holds the run's lock, the orchestrator admits a proposal that nothing it depends on has changed for and that fits.
Capacity and run budgets are still charged one claim at a time against the current state: with room for one more
claim, the second proposal is refused with `capacity`. Every refusal that is not stale is recorded on the signed
ledger before the node gets its answer, so a node that restarts before the answer reaches it finds the refusal there
and frees the slot it held for the proposal. A refused node reads the newer events and proposes again. After the
orchestrator loses its lock it decides no new proposal: a proposal it admitted or refused on the ledger gets that answer
again, and one that something it depends on changed for is still refused as stale, since the ledger shows that; any
other proposal gets no answer.

The orchestrator's debug log says how it decided. `claim admitted at a later ledger head: nothing it depends on
changed` names the position the node read (`boundSequence`) and the current one (`headSequence`). `claim refused as
stale: something it depends on changed after its ledger position` names the `dependency`: `task`, `membership`, `run`
or `ledger-position`.

This rule is part of coordination protocol 5. In a run started by an earlier dispat, which signs protocol 3 or 4, the
orchestrator refuses every proposal that is not bound to the current position, as before.

### Preparing inputs ahead in compilation and hybrid

In `compilation` and `hybrid`, the orchestrator prepares each delegated task's source state: it snapshots its
checkout and signs a preparation event. It does so as soon as the task is ready, for as many ready tasks as the
admitted nodes that are not draining have slots, or the task's run budget allows when that is fewer, plus one, so a node's first proposal of a task is usually accepted. A task waits for an
unfinished first-node-only step that it does not precede only when that step can write a folder the task's inputs
are compared over: its package's folder, the folders of the providers its build reads and of its version group, and
the `commit.include` paths, less the folders inside them of packages its input check does not compare (below). An
include that is such a package's folder reads nothing, so `include: [packages]` holds no task back for a step that
writes only another package's folder. dispat takes a version, sign, publish or record step to write its own package's folder
and nothing else; a lock-file step, a `beforeAll` hook and any other stage placed on the orchestrator may write
anywhere and hold back every task that does not precede them. In a release, a package's build is therefore prepared
while other packages are still being versioned, published and recorded.

That assumption extends to the commands you give those steps: `beforeVersion` and `postVersion`, `beforeSign` and
`postSign`, and `beforePublish`, the publish commands and `postPublish`. A preparation does not wait for them. If
one of them writes another package's folder, or a `commit.include` path, after a task that reads it was prepared,
the task is built from a snapshot without that write, and the check before that package's publication finds the
write as a changed input and withholds the package with `E227`. Keep these commands to their own package's folder.

A node proposes prepared tasks first, in the order [below](#which-ready-task-a-node-proposes). A task proposed before
it is prepared, or while such a step can still change what it reads, is prepared when first proposed: the
orchestrator refuses that first proposal, and the node proposes again. When an event makes a task ready that the
orchestrator is about to prepare, it holds a node's feed read for up to 150 milliseconds until the preparation event
is signed, so the node reads both together and its first proposal of that task is accepted.

### Which ready task a node proposes

Every node starts the longest chain first. Each time a slot frees, a node looks at up to 64 ready tasks it may run,
the prepared ones only when any are prepared, and orders them by the number of tasks on the longest path from the task
to the end of the graph, the task included. The build of the package whose publication a repository records first
comes early this way. A task the node put back without a proposal, or after a refused claim, comes after the tasks of
the same length it has not tried yet. Remaining ties go by task name, so every node orders the same tasks the same
way, whatever order it learned of them in.

Nodes do not all take the first task. A node takes its share of the order. The first task names the executors it may
run on. Among the tasks that may run on exactly those executors, the node takes the one at its place in the sorted
list of those executors, scaled to the number of such tasks. With two executors, the first in name order takes the
head and the second the task half way down; each further slot of a node takes its share of what is left. The first
node counts only when it may run the task itself. A node that joined after the run started counts at the place its
name takes in the list. Two executors that count the same executors never propose the same task while there are at
least as many such tasks as executors.

An executor that is held up does not count. It is held up when the claims it still holds leave no room for the first
task of the order and no claim was given to it since the claim the choosing node held before its last one. For a
continuation, that is the claim the choosing node held before the task it just finished. A choosing node with no such
claim counts every executor that was given a claim. A claim holds its slot until the orchestrator records the task's
end, its retry or the settlement of its pickup; losing contact with a node does not free the slot. An executor on the
task's list that never joined the run counts. A draining executor does not count. The node choosing always counts,
also when it hands the slot of the task it just finished to the next one. With two one-slot executors, two long tasks
sorted first and short tasks after them, the second executor runs two or three short tasks while the first runs the
first long task, and then takes the second long task instead of every short task before it. It runs three when the
first executor's claim of the long task came after the second executor's first claim. Two one-slot executors that
finish tasks of one length in turn keep their places, even when one of them sees the other's newest claim a moment
late. With three or more executors, or an executor with several slots, two of them can disagree on whether another is
held up and propose one task; the orchestrator refuses one of the two proposals, which costs that node a round trip.

Taking the head on every node would be faster only when proposals cost nothing. Every node would propose the same
task at the same moment, and the orchestrator refuses all but one. Each refusal costs the refused node a round trip
before it proposes again. In a simulation of the claim order with a refusal costing 0.3 seconds, every node taking the
head made runs 8 % slower on average and up to three times as long.

dispat does not use task durations. No node can read a signed time for a task: the ledger records no start or end
times and is removed with the run. A duration would be each node's own estimate, and nodes whose estimates differ
order the tasks differently and propose the same task.

The order counts tasks, not seconds. Among tasks with the same count, a long task's place is set by its name, so it
can start last. In a simulation over 1,976 graphs and executor counts, this order was on average 3.4 % faster than
taking the share among all nodes of the run, but slower in 310 cases. The two worst were a random graph of 26 tasks
on 3 executors with 2 slots each, 40 % slower, where the one 6.4-second task had the same count as 20 short ones,
and 4 tasks of 2 seconds among 28 of 200 ms on 8 executors with 2 slots, 17 % slower. In compilation and hybrid a
node also chooses only among the tasks the orchestrator has prepared, and the orchestrator prepares ready tasks in
task-name order, so a long chain whose head sorts late can wait until it is prepared.

### A finished task hands its slot to the next one

A node that finishes a task in `compilation` or `hybrid` can start its next task without another proposal. The
orchestrator settles a finished task's result in two ledger transactions: the first accepts the result and decides the
task, the second settles the package and signs the preparation of the tasks that settlement makes ready. The node sends
the claim of its next task, a continuation, in the headers of the request that carries its result, and the orchestrator
decides it at the second transaction's tip, after any earlier proposal that competes for the same capacity, with the
checks of an ordinary proposal. The continuation names the one task the settlement makes ready that a node may claim,
which the second transaction prepares even when as many tasks as the [preparation
limit](#preparing-inputs-ahead-in-compilation-and-hybrid) allows are already prepared; otherwise it names the node's
share of the ready tasks, which the orchestrator computes from signed state as in [which ready task a node
proposes](#which-ready-task-a-node-proposes): prepared tasks first, then the longest chain counted in tasks, then the
task put back fewer times (the orchestrator counts no put-backs), then the task name, taken among the executors that are
not held up at the second transaction's tip. The node reserves the continuation as soon as the result's commit is
signed, while the result's pack is still being written and published, and sends it only with the result. It starts the
continuation's checkout at that moment too, at the finished task's source snapshots, unless adding it could run a
program the node's configuration names. The task starts in that checkout only when its claim binds exactly those
snapshots; otherwise the node logs `task checkout made at the continuation's reservation is made again` at debug with
`reason` and makes it again. A continuation that does not start removes it, and so does a node that stops while its
continuation is undecided. A node that is killed leaves it, and its restart keeps it while a slot is held. A checkout
made ahead that failed, as on such a folder, is removed and made again when the task starts, logged at debug as
`task checkout made ahead failed; the start makes it again`. A result
that is never sent (its pack cannot be written or published, or its report times out first) releases its
continuation's slot and intent at once, since nothing was proposed. A continuation sent whose answer was lost is
settled by its receipt, or, once the finished task's settlement is in the node's feed and the
orchestrator holds no receipt, by the signed ledger the node then reads: granted by its claim, or released as
unanswered where the settlement did not carry it. A node with a free slot reserves it for the continuation. A node whose slots are all taken, a one-slot node included, hands the finished task's slot to the continuation in its slot journal. A
build of independent packages in a release carries the next ready build the same way; a build that waits for its
provider's publication is made ready by that publication on the orchestrator and is proposed as usual. The orchestrator
holds the answer to a result that carries a continuation for up to 150 milliseconds, until the second transaction is
written. When the hold expires, or the task is not the node's to take, it refuses the continuation with `not-ready`. It
also refuses it when an ordinary proposal that reached it first needs the same task or capacity, or when a claim decided
between the two transactions took the freed slot. Such a refusal reads `stale-epoch` when the second transaction
prepared the task after the position the continuation was bound to. After any refusal the node proposes as usual. A
result can arrive while an earlier result with a continuation is being accepted or waits for its second transaction. It
then waits too, for up to 25 milliseconds. That transaction is written first, so the earlier node starts its next task
without waiting for the later result as well. It does not wait for a continuation that has waited for its second
transaction for more than 50 milliseconds, or that an earlier result already waited for until the bound. Interpretation
sends no continuation: every task's inputs are pinned to an identity the node derives before it proposes.

At debug level the node logs `continuation attached to the result` with how long its reservation took (`reserve`),
`result joined its continuation request` with how long the result then `waited` for it, `continuation takes over
the finished task's slot` when it hands the slot over, `continuation answered` with its `outcome` (`granted`, `refused`, `not decided` or `not sent`), then
`continuation claim verified against the signed feed` before it runs the task, or `continuation released; the node
proposes as usual`. The orchestrator logs `result accepted and decided in one transaction`, `continuation registered
with its Result`, and `continuation admitted at the package settlement transaction's tip` or `continuation refused` with
its `reason`, and `result waited for the package settlement transactions of earlier Results` with how long it `waited`
and, in `bounded`, whether the wait ended at its bound with a settlement still to come. A node whose result is never sent logs
`result was not sent; its reserved continuation is released`, and one whose continuation the
orchestrator holds no receipt for once the result's settlement is in the ledger without it logs `continuation left
unanswered: the first node holds no receipt and the signed ledger shows its result's settlement did not carry it`, or, where the
ledger holds its claim, `continuation granted by its claim in the signed ledger; the first node holds no receipt`.
Once its broker accepts the first claim, the orchestrator makes,
beside the run, the loose object folders that its own store and the coordination remote's store lack, so that most
settlements find their folders made (one that writes before a folder is made creates it as before), and logs `loose
object folders made ahead of the run's transactions` with how many it `made` and what `startedBy` it; a node does
the same for its cache and its mailbox when its first task command starts, and again after each idle compaction
of its cache, which removes the folders it empties (a compaction that finds them still being made waits for that
first). Neither makes them at start-up, so the start of a run, up to its first build, keeps the processor; the few
objects written before the first settlement, a claim and a node's pickup, make their own folders. A remote the object copy would not write into (an address rewrite, a namespace, another owner, a hook or setting) gets no folder. A refused
hand-over is a
warning: `handed-over continuation was not admitted; the finished task keeps its slot until its finality`. A node that
restarts with a hand-over in its slot journal warns `the node slot journal holds a lease hand-over left by an earlier
process; its shared weight is counted once until both leases settle`. A node whose result is not answered, because the
orchestrator stopped, settles it from the signed ledger once the acceptance and the decision of its attempt that names
it are there, and logs `result settled by its signed acceptance in the ledger; the first node did not answer` and, for
its continuation, `continuation settled from the signed ledger; the first node did not answer`. Until then it submits
the result again for as long as it reports it. When the ledger holds no acceptance of the result because the
orchestrator decided the attempt by another of the node's receipts, the node stops, releases the task's slot and warns
`the signed ledger decided this task's attempt without this node's result, so the node stopped submitting it and
released the task's slot; the result's artifacts are not used`; a node that restarts releases that slot the same way. If
the ledger accepted one receipt of the attempt and decided it by another, the node keeps the slot and its error says how
to free it, as for [a node that keeps capacity after a killed run](#a-node-keeps-capacity-after-a-killed-run). Without
an event that refuses its continuation, it settles the continuation as refused only where a ledger head shows that the
claim can no longer be admitted. A node of an earlier dispat, the previous release candidate included, does not
implement coordination protocol 5, so the run is refused with `E225` as described in [input identity in
interpretation](#input-identity-in-interpretation). An earlier dispat started on a slot journal that holds a hand-over
refuses it with `invalid node slot summary` and leaves the journal unchanged; it serves again once both tasks are
settled.

### A busy node claims its next task ahead

In `compilation`, a node whose slots are all taken by running commands proposes one claim more while one of those
commands runs, so that its next task starts as soon as that command ends rather than after its result is packed, sent,
accepted and settled. The proposal is an ordinary one. Its lease intent takes over the running task's lease weight in the
slot journal, as a continuation's does, so the node's used capacity does not grow. The orchestrator admits such a claim
beyond the node's capacity only where the run's signed bootstrap says it may, the node holds no other claim ahead, and
one of the node's claims of at least the task's weight can carry it; the run's budget is checked as for any claim. It
counts the claim apart until the node's next release of a claim of at least that weight, which then carries it, and
logs `claim admitted ahead of the node's running task; counted apart until the node's next release` at debug. Hybrid and
interpretation runs do not sign the field, and an orchestrator of an earlier dispat signs no bootstrap with it, so their
nodes propose no claim ahead.

The node makes the task's checkout as soon as the claim is granted, and creates its pending ref and starts its command
only once the running command has ended with no process of it left running. It reads the task ref again before that, so
a cancel that arrived meanwhile is acknowledged with no command started. When the running command left a process group
that is not known stopped, the claimed task does not run: it is reported failed before its inputs. Its deadline counts
from the grant, so the wait never extends it. The running task's result carries no continuation, since its slot is
already taken over. A node proposes at most one claim ahead of each running task, holds at most one at a time, and
proposes none while it drains. It names the task its [share](#which-ready-task-a-node-proposes) would give the node last
when the running task ends, among the executors that are not held up, only where there are at least as many prepared
ready tasks as executors to take them, and never while a task waits only on the running task. A node that restarts
before the claimed task's pending ref exists never starts it; the orchestrator decides that attempt as for any node
that died after its claim, and the node's slot journal keeps both leases, their shared weight counted once, until both
outcomes are signed, as for [a node that keeps capacity after a killed run](#a-node-keeps-capacity-after-a-killed-run).

At debug level the node logs `claim proposed ahead of the node's running task` with `aheadOf`, `claim held ahead granted;
its command starts when the running task's command ends`, and `the running task's command ended; the claim held ahead
starts` with `predecessorUnsettled`, or, where the claim is refused, `claim held ahead was not admitted; the running task
keeps its slot`.

### Input identity in interpretation

In `interpretation`, when the run's graph contains no first-node-only task, every node takes each task's source
state from the source snapshots the run pinned before planning, which the signed bootstrap names. No preparation event
is signed, and a node proposes each task once. Each claim carries a digest of the complete inputs the node derived:
source snapshots, provider results, exported values and environment. The orchestrator derives the same inputs from
the same signed data and refuses a claim whose digest differs, before the claim is recorded. Both sides then log
`claim refused: derived task bindings differ` with code `E227`, and the node proposes nothing more in that run.

A sweep has no first-node-only task, so an interpretation sweep always uses the pinned snapshots. A release with a
version, sign, lock-file or publish step keeps the preparation event, because those steps change the orchestrator's
checkout during the run. A file you edit in the checkout during an interpretation sweep does not reach its tasks:
they build the bytes the plan was computed from.

A node that plans a run and does not reproduce the signed graph logs `the run is quarantined on this node: its own
plan differs from the signed graph` once, with the run and both digests, and takes no task in that run. It does not
plan the run again on later polls.

Every run signs coordination protocol 5 in its bootstrap, in all three modes. It carries the claim rule of
[When a claim is refused](#when-a-claim-is-refused) and, in interpretation, the pinned input identity above, which
protocol 4 introduced. A choreographer of an earlier dispat reads a protocol 5 run as unreadable and never answers its
preflight, so the orchestrator refuses the run with `E225`: `choreographer <node> does not implement coordination
protocol 5`. Upgrade every node before you run. A run started by an earlier dispat keeps the protocol its bootstrap
names when a newer dispat resumes or retires it; a run started by this dispat cannot be resumed or retired by an
earlier one.

## Build artifacts as inputs

Build products are usually ignored by Git, so another machine cannot get them from a source checkout. Declare the
folders a build produces with `buildArtifacts`:

```yaml
buildArtifacts: [dist]

packages:
  assets:
    buildArtifacts: [dist, generated/types]
```

The setting follows the normal override order: root, space, space-folder file, package, then package-folder file.
Each override replaces the whole list. Paths are literal, relative to the package folder, and use `/` on every
platform. Ignored files are included; transferring an untracked `dist` is the purpose of this setting.
Before a package's preparation commands run, dispat resets its declared roots to the pinned source snapshot.
Tracked and other admitted source files remain; stale ignored files under those roots are removed. Preparation and
build commands can then produce ignored files for later stages. Keep source inputs that preparation does not create
outside ignored artifact roots, or track them in Git.

### What travels and how it is checked

A successful build captures its declared roots in a Git tree. Its signed result includes a manifest with each entry's
type, mode, size and SHA-256. The header binds the set to the run, plan, task attempt, ownership, source states,
package, version, platform and artifact sets used as inputs.

The orchestrator checks the manifest against the tree before accepting the artifacts. The consumer node checks them
again against its signed task's digest before installing any file.

A worker first creates a signed pending commit parented by the exact accepted task tip. It then creates a signed
output or failed commit parented by that pending tip; declared artifact bytes live at
`outputs/<declared-root>/...` on the outcome branch. The orchestrator verifies the branch and result before
advancing the assigned canonical task branch. Its completed tip carries the verified bytes and a signed task
decision. A task with no artifact files still gets a signed finished tip. The task tip records command finality;
package outcome and release publication settle separately after dependent work and any failure hooks.

### Installing the artifacts

Files are staged and verified, then each declared root replaces its destination by a rename. No task command starts
until all inputs are installed; installation is atomic at that task-input boundary.

Staging normally uses the checkout's private Git storage. If the rename into the checkout fails, as it can when a
linked worktree's Git storage is on another filesystem, dispat stages again in a private `0700` folder beside the
outermost checkout. This keeps the final operation a rename and keeps temporary files out of Git status and release
records. If the second rename fails, installation fails with that error.

Normal completion removes the staging folder. A killed process may leave `dispat-outputs-` folders in Git storage or
as hidden siblings of the checkout. A sweep can leave several at any point of the run: it stages up to 128 small
admitted output sets while it waits for its other tasks, and up to 128 more together during its merge. Remove
that run's folders only after confirming that no release or run using the checkout is active. dispat does not assume
another run's staging folder is abandoned.

### Rejected artifacts

An invalid artifact set fails its prerequisite with `E227` and blocks that prerequisite's consumers. The following are
rejected:

- A missing declared root, a manifest/tree mismatch, or totals that do not match the entries.
- An entry other than a file or symlink, a mode other than `0644` or `0755`, or two paths differing only by case.
- An absolute path, a path outside the declared roots, or one containing `..`, a `.git` component, a backslash, colon
  or NUL.
- A symlink target that is absolute or leaves its root.
- A platform mismatch, or a set exceeding `transfer.maxFiles`, `transfer.maxBytes` or `transfer.maxManifestBytes`.

The log uses a stable reason word instead of echoing task-produced text.

Tracked changes outside declared roots are counted and reported as `W244` stray writes. They are not accepted as
artifacts. Declare every path a consumer needs.

### Providers that are not releasing

If a consumer needs artifacts from a provider outside the release plan, the provider builds once as a `prepare` task.
It receives its current version and a bump of `none`, just as with `dispat run`. It gets no tag, changelog, record,
plan entry or event. The summary shows completed computation, accepted outputs and publication `none`.

This can rebuild a non-releasing package's `dist` in the orchestrator's checkout.

`isBuildWaitingPublish` also controls output transfer. With `{build: none}`, the consumer reads no provider artifacts,
so none travel across that edge. A provider reached only through `none` edges is not prepared. See
[the provider relation](./configuration/spaces.md#the-provider-relation) and the worked numbers in
[the terraform example](./examples/terraform.md). An edge that waits for publication still waits: a consumer that
installs its provider from a registry is ordered after the provider's publication exactly as it is on one machine.

## Publishing on the orchestrator

The orchestrator runs `beforePublish`, the publish commands and the stage's after hook in its checkout. It checks
the release lock and relevant inputs after `beforePublish` and before the irreversible command. A package's relevant
inputs are the folders of the packages its build could read (its own, its providers' and its version group's) and
the shared files outside every package folder; which files of a `commit.include` path count is said below. Verified
worker artifacts are admitted into that checkout before the publish frame starts. One repository's packages publish and
record in order; independent repositories retain their dependency-safe concurrency.

After each version, sign or lock-file stage, the orchestrator also checks the packages of that repository whose builds
it has accepted and whose publish command has not started; a changed input there stops the run before those packages
publish. A package whose publish command has started, or that is published, is not checked again, so a file its
announce stage or another later step writes into its folder stops nothing; a write during an overlapping publish
command is reported by the check after that command instead. Nor is a package that failed or was skipped, which has
nothing left to publish: a file its failing hook left in its folder stops nothing either, while a consumer that still
publishes checks that folder as one of its own inputs.

A package's input check compares the folders of the packages it reads: its own, those of the providers its build reads
and of its version group. It also compares the shared files its build read, the [`commit.include`](./configuration/records.md#commit)
paths among them. Every changed file belongs to the package with the deepest folder that holds it, so a package nested
inside another's folder owns its files, and the file is compared only where the check reads that package. A file that
no package folder holds, such as a workspace lock file at the root, is compared for every package. So is a file an
include names, by itself or by a folder of it, deeper than the folder of the package that holds it: an include of
`package-lock.json` keeps that file compared where the root package is not read. A pattern include counts as naming
the root. So `include: [packages]` or `include: ["."]` withholds no package for another package's record or version
edit.

A publish command may write files into its own package's folder, such as a temporary file it removes again or a file
it leaves behind. The orchestrator knows what the command did from its window: the checkout as the command's input check
read it, and as the command left it, captured once when it ends. While the command runs, every capture of the checkout,
for a build, an input check or the end of another publish command, reads that folder as the command's check read it
instead of walking it, so a command that keeps creating and removing files there, as `npm pack` does with its tarball
and `cargo publish` with `target/package`, makes no capture fail, and a consumer built meanwhile is built from the folder
as that check read it. Every other package's input check takes a file of that folder for the command's where the file on
disk differs from what the command's check read, and every file of it where its own build read the folder after that
check; once the command has ended, it expects those files to hold what the command left. So no consumer is withheld for
what a command wrote in its own folder, a consumer built while the command ran included. A change in that folder made by
anything else before the command's check or after the command ended is a changed input; one made while the command runs
cannot be told from the command's own and is not reported. The folders of other packages nested in the command's
folder, every other package's for a package at the repository root, are not the command's: captures read them from the
working tree, so a nested package versioned while the command runs is built from its own version, and their files are
compared as those packages' own. The window costs one extra capture of the checkout per publish command.

The restoration of a package's folder after the package failed or was skipped, under `revertOnFail` or in a folder the
run owns, states what it writes instead. Before it writes anything it registers every file it takes back, with the
content it restores, and every untracked file it removes. A consumer that proceeds past that package, such as one that
depends on it only under `optionalDependencies`, may have been built while the folder held the package's version edit.
Its input check takes a registered file that holds what the restoration registered as no change to what it was built
from, so it is published as it is on one machine, and its manifests still name only what the package has published. Any
other change in that folder, one made while the restoration ran included, is a changed input, unless the restoration
then overwrote it. A restoration costs no capture: git lists the folder's changed and untracked files in the checkout,
and reads the index once for every 512 changed files.

The members of a version group read each other's folders, because they release as one version, but nothing orders
one member's version stage before another member's build. A member whose version stage waits for a provider's record
can write its folder after another member was built from it. The stage's native step, the version edit `autoVersion`
or `autoSign` makes, registers each file with the bytes it will write before writing it, so the other member's input
check treats what the step wrote there as the step's own write and withholds nothing. A file the stage's scripts or
hooks write there registers nothing and is a changed input for the other member, and so is a file anything else writes
there while the stage runs. Each file the native step writes costs one `git hash-object`.

With [`execution.overlapPublications`](./configuration/execution.md#overlappublications) on, the publish commands of
one repository may run at once within the publish budget and the orchestrator's `concurrency`. The output
installation, the hooks and the records still run one at a time and never beside a publish command, and each command
still follows its own lock and input check, so packages that install build artifacts or run a `beforePublish` hook
never publish beside each other. A publish command that changes another package's build input, even after that
package's own command ended, is reported with `E234` once both are recorded. The check after a command compares the
folders of the commands that overlapped it under their windows, and the changelogs and other record files too, since
no record lands between a command's input check and the check after it: anything else written into such a folder
outside its command's window is reported with `E234`. It reads the registered writes of a restoration and of a
version group member's version stage as their own, so neither is reported. A fleet keeps one publication at a time per repository.

Keep registry credentials on the orchestrator. Configuration `env` values such as `$NPM_TOKEN` are expanded on the
machine that runs the command, so a publish secret need not reach a worker. A worker needs the shared
execution secret, read access to pinned Git inputs, Git write access for its own pickup branches and access to the
authenticated return channel, but no permission to update release refs. Custom stage scripts and their hooks are executable policy; keep publication commands out of stages
placed on workers when their credentials must exclude publication.

## Running scripts on workers

`dispat run` can run a script across the worker pool without releasing packages. Configure workers in
`execution.choreographers` or pass [`--choreographer`](#naming-a-worker-on-the-command-line).

A normal script creates one task per selected package. A script group creates one ordinary task per selected member. A task runs its script or member commands in the package folder. It receives `DISPAT_STAGE=run:<script>`, computed `DISPAT_*` values, unresolved configuration `env` pairs and values exported by providers earlier in a dependency-ordered sweep. The worker prepares the package’s source input closure and returns exported values for its consumers. The worker checks the verified output set backing a provider’s typed path export against the supplying task’s signed manifest and installs admitted files in its own checkout. Under `--on-error continue`, it can also install an admitted partial set from a failed provider. An unverified path into a provider’s private checkout is not portable.

A sweep task has no stage hooks and does not receive a provider’s build artifacts. Member sets supplied to one consumer for the same package must declare identical root lists. Declare shared roots on the group to deliver paths from members that would otherwise use different root lists, or installation fails with `E227`. With `--ignore-order`, the sweep does not pass scalar exports or files behind typed path exports between packages. [Run outputs and flags](./cli/run.md#running-on-worker-nodes)

```sh
dispat run tests --since all
```

### Placement and release locks

Placement uses the package's build `runOnly` setting. An eligible node with free capacity picks compatible ready
work from the signed compiled frontier. `orchestrator` stays local. `choreographer` requires an admitted worker or a
preauthorized compatible late worker before the admission deadline; otherwise the
sweep fails with `E225` before running scripts.

With local placement and no worker links, the sweep runs without a fixed plan, release lock, distributed summary or mailbox. Local group members share the working directory a single script would use. Their file writes remain live after the group settles.

A distributed sweep also takes no release lock. It records no releases and authorizes no locked publication.
Messages use a generation derived from the sweep's run identity rather than lock objects. A release of the same
repositories may run alongside it; neither waits for nor excludes the other.

A worker or a process under task authority still cannot start a distributed sweep (`E226`). A lock bypass with worker
links is refused (`E225`) because it declares that no coordination remote is available. Before work starts, the sweep
fixes and logs its plan as `plan fixed` and probes each required-at-start link. At the end, each `task outcome` line reports node,
computation, artifacts and exported-value count, followed by `run finished`.

### Returning files from a script

Files written by a delegated task stay on its worker unless `runArtifacts` declares them. In the startup root
configuration, name output folders per script, relative to each package's repository root:

```yaml
runArtifacts:
  tests: [coverage]
```

After a task finishes, the worker can capture those folders using the same manifest, validation and transfer limits as for build artifacts. The orchestrator verifies the sets and merges only admitted sets into its checkout after every task has answered:

- **The merge preserves other files.** Each file replaces only its own path. For example, ten package tasks can
  contribute ten profiles to one `coverage/` folder.
- **A set is merged whole or not at all.** Every file of one task's set is staged and verified before the first one is
  moved, and a move that fails puts back the files already moved.
- **Two tasks may not disagree about a path.** Two tasks writing one path with different bytes fail the sweep with
  `E227`, naming the path and both tasks, and neither task's set is merged, so the folder holds neither file at that
  path. Identical bytes are merged once.
- **A folder the script did not write is an empty set.** This is a deliberate difference from a build artifact root,
  whose absence fails the build: a script may have nothing to write for a package.
- **A task this machine ran itself captures nothing.** Under `both` the orchestrator takes a task when no worker has
  room, and that task writes into this checkout directly, as every task of a sweep without workers does. The rule
  about disagreeing paths is checked between the sets that travelled.
- **An interrupted sweep merges nothing.** Already accepted sets stay where they are, and the run reports that no
  merge occurred. It does not assemble a partial folder from only the tasks that answered.
- **A `task outcome` line says `artifacts=rejected` for a set that was refused or never checked.** A set the run's end
  stopped while it was being checked is not admitted, and is reported `rejected`, as the task's record says. The log
  tells the two apart: a refusal is a warning with `E227`, an interruption a debug line `output admission
  interrupted`. A set accepted before the run ended stays `admitted`, even when its merge was cut short.

If the merge fails, for example because the checkout cannot accept a file, `dispat run` fails and logs
`run artifacts could not be merged` at error level with the underlying cause. The task summary still follows, so the
failed merge is visible alongside the tasks that produced those artifacts.

A `runArtifacts` root cannot be a package folder, contain a package folder or overlap any package's `buildArtifacts`.
`dispat status` reports these conflicts with `E225`. The distinction matters because build output roots are replaced
whole, while sweep artifacts are merged file by file.

Like `execution`, `runArtifacts` is read only from the startup configuration. Use Git-ignored folders; tracked or
non-ignored files also travel to every task as part of its prepared source state.

### Naming a worker on the command line

For workers created by CI, use repeatable `--choreographer name` flags on `release`, `run` or `status`. They add links beside
`execution.choreographers` and use the release repository as their mailbox. Use `--choreographer name=endpoint` for a different
mailbox:

```sh
dispat run tests --since all --choreographer ci-worker-1
```

The link is held to every rule a configured one is: a node name, a credential-free endpoint when it states one, a name
no other link folds to, and a `secretEnv` the file names. A value that is not a node name alone, or leaves either half
of `name=endpoint` empty, is a usage error. The link is refused with `E226` under a task's authority because a task
cannot expand the run's node set. It is no part of the plan digest, and
`dispat status --choreographer` prints the digest a distributed run would carry, resolves no remote and reaches no node.

## Locks, failure and recovery

With workers configured, `unsafeDisableLock`, per-repository bypasses and `DISPAT_UNSAFE_DISABLE_LOCK` are all refused
with `E225`. One orchestrator owns the compiled plan and its lock set during the run. Another attempted release of an
overlapping repository is refused by those locks. For a failed build, the next run can build again. A local publish
script can return an error after its destination accepted the artifact. That error does not automatically retain the
lock or establish the external outcome. Before trying the same publication again, establish destination identity
under [recovery](./reference/releasing/recovery.md) or use a publisher whose retry is safe for that exact artifact.
An opaque command without either capability needs operator reconciliation.

### Lock checks during the run

The orchestrator reads every release lock from its remote before the first worker probe, task activation and every
publication, including local publishes. It never reuses a previous successful check.

If the lock is gone, the run stops with `E336`, admits no new claims and withdraws attempts in flight. A
publication that already completed is still recorded: a create-only record of an existing effect is not a new
publication. An orchestrator publish command that is still running when the run stops is stopped with it, with or
without [`overlapPublications`](./configuration/execution.md#overlappublications). Whether its artifact reached the
destination is unknown, so it is reported with `E228` and not recorded. The lock that would normally stay held for
it is already gone, so nothing holds another run back from that version. Check the destination for every version
reported with `E228` before you release again, from any machine.

A failed read does not prove the lock was lost. Each read is limited to fifteen seconds. Failures are retried after
one second and then two seconds, with a warning each time. After three failed reads, the run stops as it would for a
lost lock, but reports `unverified` instead of `lost` and returns the lock it still owns. An interruption during a
read is not treated as lock loss.

### A worker stops answering

A compute task that no node has claimed holds no node's slot. Once an attempt is claimed, passing its deadline removes
that node from the pool. Its slot is not reused and downstream packages are not attempted. A claimed task is never
retried on another node within the same run; the next run builds it again.

A slot becomes available again only after a result or an acknowledged cancellation. Silence alone does not: the task
may still be running.

### A node cannot read the run

Before a node takes a task of a run, it reads the run's signed task graph with its task roots, and the signed ledger
that the graph is checked against and that names the nodes the run admitted. If that read fails, the node warns `an
admitted node could not read the run's signed graph or ledger; the next poll reads it again`. The line names the run's
graph and ledger branches in `branches`, the failed Git call in `error`, and counts the failed reads in `attempt`. The
next poll reads them again, so one failed read costs one poll.

After three failed reads in a row, the node leaves the run with the signed drain any leaving node sends. It logs `the
admitted node drained after repeated failure to read the run's signed graph or ledger` at error level, and keeps
serving other runs. The run no longer counts the node, so another node takes its tasks. A task no other node can take
fails at the run's admission deadline (`execution.timeouts.admission`) with `no eligible node claimed the task before
its admission deadline`, and the run ends.

A node can only send a signed drain to a run it can reach. If it cannot read the run's notice on its slot ref or
reach the orchestrator, the node logs `the mailbox could not be served` at error level. A silent member with no
unresolved accepted attempt stops holding a ready, unclaimed task after its inactivity bound. A task still without
an eligible node can then expire under [`execution.timeouts.admission`](./configuration/execution.md#timeouts).
An unresolved accepted attempt still needs exact finality.

### The orchestrator cannot store a decision

The orchestrator writes every claim decision into its own Git store before it answers. If its store refuses that
write for a worker's claim, for example because the disk is full or read-only, nothing of the decision reached the
coordination repository. The orchestrator warns
`the store refused the decision on a node's claim; the node submits it again, and the run stops if the store still refuses it after the span`.
The warning names the `task`, the `worker` whose claim it was, the `store` and the `span`. Its `object` is the commit
of the message the orchestrator could not store. The object that failed and the store's reason are in `error`. The
orchestrator answers the claim as not settled, and the worker proposes the same claim on its next poll, at most five
seconds later.

A refusal that passes does not end the run. The run ends only when the store has refused the same claim for 30
seconds. Until then, each refusal of the claim is logged at debug with `refused_for`, how long the store has refused
it. If the store takes the write within those 30 seconds, for example because the disk was full for a few seconds,
the claim is decided and the run goes on. Refusals of different claims do not add up: each claim's 30 seconds start
at its own first refusal. A claim whose decision is found stored starts over.

When the worker proposes the claim 30 seconds or more after the first refusal and the store still refuses it, the
orchestrator looks the proposal up. When the lookup finds no decision, the run stops and the release exits `1`. No new
task starts. The orchestrator logs the stop once at error,
`the decision on a node's claim could not be stored; the run stops`, with the `task`, the `worker`, the `store`, the
`object`, `refused_for` and the store's reason in `error`. The run's error says
`has no durable receipt after persistence error` and names the store, the commit and how long the store refused it.
A worker's request answered after the stop is logged as the warning
`a proposal was not decided because the run has ended`.

A worker that stops proposing the claim before the 30 seconds pass, because it stopped or gave the claim up, does not
end the run this way. Such a run waits for its bound on a decision the orchestrator cannot store.

What the stopped run leaves depends on the store at its end:

- If the store still refuses writes when the run ends, the release keeps its release lock and its run identity. Its
  last lines are the errors `release cleanup retained its lock and evidence` and
  `first-node run identity remains for reconciliation`. Releasing again takes the steps below.
- If the store accepts writes again, an unsettled claim can still prevent sealing. Follow
  [After the run stops](#after-the-run-stops) for both outcomes.

Packages published before the stop stay published. Their tags are where the release writes them: on the remote when
it pushes its tags, otherwise in the stopped checkout. With `commit.enabled`, a tag is written into the same store, so
it can be refused too. That package is then published without a tag.

The orchestrator's own claim is judged without the 30 seconds. Its first failed decision whose lookup finds no
decision fails the claim with `has no durable receipt after persistence error`, without these log lines. When a
worker's task is still running, the run then waits for it, and ends at the latest when `timeouts.cancel` runs out, as
before.

The run stops the same way when the store refuses, for 30 seconds for the same claim, a write the decision makes
first. That is the ready frame of a prepared input, or the stop of the run that a failed input binding writes before it
refuses the claim, for example when the prepared input could not be written either. Refusals for every reason count,
including one before the run's execution started and the one after a refused atomic claim. The refusals of a claim
may be of different writes.

For a worker's claim, only a write the orchestrator's own store refused counts toward this stop. Every other failure
leaves the claim undecided: the orchestrator warns `a proposal was not settled; the node submits it again`, and the
worker proposes the same claim on its next poll, as it does while it cannot reach the orchestrator. These failures
are:

- a `git` process writing to the store that was ended by a signal, for example by the kernel when memory runs out,
  or that ran out of its own file descriptors or memory, or could not read its configuration;
- a read of the coordination repository that failed, such as the listing of a task branch;
- the push of a refusal whose outcome is not known, or that the repository refused;
- a decision that waits for another proposal whose push outcome is not known;
- a worker's request that ended before the write did;
- a lookup of the proposal that failed.

The push of an acceptance whose outcome is not known is different. It ends the run with its own error, as before.

A refused write of a worker's result, and of a claim of the next task that comes with a result, is not judged this
way: the result stays unsettled and the worker submits it again. None of these failures goes on for ever: the
[decision bound](#a-decision-that-stays-unstored) ends the run.

### A decision that stays unstored

A failure of the orchestrator's store or of the coordination repository in any read or write that is part of deciding
a node's claim, continuation claim or result opens a wait for that task and kind of decision. A protocol answer
such as a refusal or a stale claim opens no wait. The orchestrator warns once when a wait opens for a task and
kind, including when a Git object write was refused. The warning
`a decision on a task could not be stored; the run stops if none is stored within execution.timeouts.decision`
names the `task`, the `decisionKind`, the `worker`, the `store` and the cause in `error`. Further failures for that
task and kind are logged at debug and leave the original deadline in place.

A newly durable decision can resolve a failure for the same task and kind. A retry or another node can produce that
decision, including a recorded refusal. Looking up the exact receipt can confirm that a write reported as failed
actually stored the decision. A reply based on a decision already durable before the failure leaves the wait in place.

A delayed receipt can resolve an earlier failure while a later failure for the same task and kind is still pending.
The later failure keeps its own first timestamp. When a receipt resolves only part of the wait, the orchestrator logs
`a stored decision resolved part of the wait` at debug. When a receipt resolves the last pending failure, it logs
`a decision on the task was stored; its wait ends` once at info.

A signed dependency event for the task can also resolve a claim or continuation claim wait. The orchestrator must
verify that the event became durable after the failure opened the wait and makes that exact proposal stale. For
example, a later signed no-claim terminal can establish the stale refusal for a waiting claim. If the orchestrator
cannot establish the order of the write and the failure, the failure keeps its deadline. When the dependency resolves
only part of the wait, the orchestrator logs `a signed task dependency made a waiting proposal stale` at debug.
When it resolves the last pending failure, the orchestrator logs
`a signed task dependency made the proposal stale and ended its wait` once at info.

The run stops when a failure has remained unresolved for [`execution.timeouts.decision`](./configuration/execution.md#timeouts)
since its first occurrence, ten minutes by default. It stops at that deadline even if the worker has given up and
no further attempt arrives. The orchestrator logs
`no decision on a task could be stored within execution.timeouts.decision; the run stops` once at error, with the
`task`, the `decisionKind`, the `worker`, the `store`, the time `waited` and the last cause in `error`. The run's error
starts with `execution: no decision on task`. The release exits `1` and starts no new task, as after a refused write, and only one
of the two stops ends a run. A worker's request answered after the stop is logged as the warning
`a proposal was not decided because the run has ended`.

The orchestrator's own claims and results count as a worker's. The outcome of a task the orchestrator runs under its
own authority does not open a wait: a failure to store it stops the run at once.

A request that its sender ended does not count, for example when a worker goes away or the orchestrator shuts down.
A request's time limit counts only when it passes while a `git` process reads or writes the store or the coordination
repository. A result upload slower than [`execution.transfer.timeout`](./configuration/execution.md#transfer) is
answered as before and opens no wait. A write that the kernel blocks inside the orchestrator's own store delays the
stop until the write returns. A run that already stopped admitting claims is not stopped again by the bound: it ends
under [`execution.timeouts.cancel`](./configuration/execution.md#timeouts).

### After the run stops

Both stops end the run the same way, and what follows depends on whether the orchestrator can still seal the run.

If it cannot, because its store still refuses writes or another task's accepted claim has not settled, the release
keeps its release lock and its run identity. With a claim open it warns `W244`
`active claim must settle before run seal`, and that task's command may still be running on its node. Release again
with the steps below.

If it can, it seals the run and gives the lock back. Nodes may still serve the stopped run and answer from its old
return endpoint. A new run can refuse those answers with `return endpoint certificate differs from signed preflight`.
If a required node cannot pass preflight, the new run fails within
[`execution.timeouts.preflight`](./configuration/execution.md#timeouts). Stop and start the affected nodes before
releasing again.

The worker never runs a command for a claim that was not accepted. With no store, the orchestrator cannot sign the
run's end, so the worker keeps serving until it is stopped or its `--idle-timeout` elapses. It then exits `1` with
`worker could not settle its signed membership drain`. The slot it held for the proposal stays held after it restarts,
because no signed answer settles it. This retained proposal uses local capacity. For a new run, a node with no
unresolved accepted attempt can become silent for a ready, unclaimed task, and the admission rules can expire that
task. A release that keeps its lock and ends unsealed leaves its checkout refusing later releases with
`prior release has no normal signed run seal`.

To release again after a run that kept its lock:

1. Make the orchestrator's store take writes again, for example by freeing disk space.
2. On every node that served the run, check that no `dispat choreographer` for the node is running and that no
   process of the run's tasks is still alive. Preserve the node-slot state if you intend to retire and reuse the
   original checkout. For fresh-checkout recovery, follow the conditions for removing a stopped node's folder
   under `node-state` in [a killed run](#a-node-keeps-capacity-after-a-killed-run) before starting it again.
3. To reuse the original checkout, follow [Retire a stopped distributed release](./reference/releasing/recovery.md#retire-a-stopped-distributed-release).
   Keep the original journal and node-slot evidence available for that route. Leave each owned lock in place until
   the command records its atomic return. Deleting a lock first removes the exact lock the command needs when no
   return receipt exists. If you will release from a fresh checkout instead, follow
   [a lock a distributed run retained](./reference/releasing/release-lock.md#a-lock-a-distributed-run-retained)
   after confirming the old release process has ended.
4. For a fresh-checkout retry, if the release kept tags local, first reconcile those records. To make a local
   package tag visible to the fresh clone, push the tag the stopped run recorded, for example
   `git push origin refs/tags/alpha@0.1.0`. A fresh clone does not see a tag that stayed in the stopped checkout, so it
   releases that package again. A release that pushes its tags needs no such step. The new run skips the packages the
   stopped run already published and tagged. A package published without a tag is planned again at the same version:
   see [when the destination already holds the version](./reference/releasing/recovery.md#when-the-destination-already-holds-the-version).
5. After successful checkout retirement, you can release again from that checkout. If you used the fresh-checkout
   procedure, release from a fresh clone with the same configuration and signing secret and the nodes serving.
   The stopped run's branches remain in the coordination repository.

### A node keeps capacity after a killed run

A node that was stopped while it held a task keeps that slot charged after it restarts. Each node records its slots
under the user configuration folder, by node name: `$XDG_CONFIG_HOME/dispat/node-state` or
`~/.config/dispat/node-state` on Linux, and `~/Library/Application Support/dispat/node-state` on macOS. A slot is
released only when the node reads the task's signed outcome. A missing process, a timeout or a deleted branch does not
prove that the task's script stopped, so none of them frees it. A node still serving whose task ended and whose result could
then not be reported does not wait for a restart. It removes the task's checkout, warns `the node keeps the lease of a task whose
result could not be reported until the first node signs the task's end, or until the node stops`, and reads the run's
signed ledger for the task's outcome on each of its outcome events in the feed and at least every 15 seconds, once
for all such tasks and only when the ledger moved. It releases the slot once the signed outcome is there and logs
`the lease of a task whose result could not be reported was settled by its signed finality`. The task does not keep
the node busy: a node with `--idle-timeout` still stops when it has nothing else to do, logs `the node stopped
serving; the lease of a task whose result could not be reported stays held for its next start`, and its next start
reads the ledger again. Without an idle timeout the node keeps the slot until the outcome is signed or it is stopped.
Of the tasks of the serving process only that case is watched: a result left unreported after the node's handling of
the task panicked, the unreported outcome of a granted continuation that was not started, and a cancellation that
could not be acknowledged all wait for the node's next start.

The slots an earlier process left that the start did not release, including those it could not read the run of, are
watched the same way once the node's first poll has prepared its store. The node logs `the node watches the leases an
earlier process left held until the first node signs their end, or until the node stops` with their count in
`leases`, reads their runs' signed ledgers at least every 15 seconds and on their outcome events, and releases each
slot once its task's outcome, or for a claim that was never accepted its refusal or the event that keeps it from
being accepted, is signed, logging `a lease an earlier process left held was settled by its signed finality or
fence`. When it stops it logs `the node stopped serving; a lease an earlier process left held stays held for its next
start`. A node that holds no such slot reads nothing for them. The slot of a continuation an earlier process reserved
with its result, sent or not, is released this way once the run signs the event that keeps its claim from being
accepted, without waiting for another restart.

One slot no restart frees while the run lives: a task the earlier process had claimed and whose result it never
returned. The orchestrator cancels that attempt when it loses contact with the node, and only the node's
acknowledgement settles the cancellation, but a restarted node cannot prove that the earlier process's command and its
children stopped, so it does not send one. The slot stays charged after the run closes too. Once no process of that
task is left on the host, free it as in the second step below.

At start the node warns `unsettled node slots retain capacity until signed Git finality is readable`. The first pass
that finds ready work it cannot take warns `claim not proposed: recovered node capacity is still held by an unsettled
task of an earlier run`. While the slot stays held for the same cause, the node repeats that line at most once a
minute, and its `suppressedRepeats` field counts the passes it left out since the last line; a different cause is
logged at once. The line names the held run in `heldRun`, its task in `heldTask` and the coordination repository that
decides it in `heldRunMailbox`.

To free the slot, settle the held run:

1. If `heldRunMailbox` still exists, run the same command again from the checkout that started the held run, with the
   same signing secret and the node serving. The orchestrator reconciles its earlier run before it starts the new
   one, and the node releases the slot when it reads the signed outcome.
2. If that repository is gone, nothing can settle the task. Check that no `dispat choreographer` for that node name is
   running and that no process of the held task's script is still alive on the host. Then stop the node and remove
   that node's folder under `node-state`. The folder whose `slots.json` names the node is the one to remove:

```sh
grep -l '"node":"build-a"' ~/.config/dispat/node-state/*/slots.json
```

Removing a node's slot folder discards its record of every task it held. Do it only for a node with no live work.
Several nodes that share one account need distinct names, or they share one set of slots.

After the second recovery the node starts as a new member under the same name. A run that admitted it before, such as
a release that was waiting for the held slot, can no longer give it a task. If that run is still running, the node
leaves it as the member it admitted, with the signed drain any leaving node sends, and warns
`the run admitted this node as another member, so this node takes no task of it` once per start, naming that run in
`run`. The run then no longer counts the node: a task no other node can take fails at the run's admission deadline
(`execution.timeouts.admission`) with `no eligible node claimed the task before its admission deadline`, and the run
ends. If the node cannot reach the run's orchestrator, the `verify` field says so. For a ready, unclaimed task,
the orchestrator can stop counting that member once it is silent within the admission rules. An unresolved
accepted attempt still needs exact finality. The node serves every other run meanwhile. A run that has already ended
keeps its notice in the coordination repository; the node sets it aside without a warning, and the next release from
the same checkout, with
the node serving, runs as usual.

### An uncertain publication

Publication runs on the orchestrator. If its command returns an uncertain result, a transport task receipt cannot
settle it. Reconcile the destination's package, version and artifact identity using any durable publication
receipt before any retry, following [recovery](./reference/releasing/recovery.md). Worker task timeouts concern build
and validation work; they cannot leave an in-flight worker publisher.

### One release per run

Every node of a run must run the same dispat release, and the release that compiles a run also joins and retires
it. A release can compile a different task graph for the same plan, or change what its nodes exchange: speculative
version frames change the signed graph digest of every plan in which a consumer versions over its provider's planned
version, [`overlapPublications`](./configuration/execution.md#overlappublications) is part of the signed run inputs,
and a new choreography bootstrap protocol changes what every node reads before it claims work. A node whose
release reads another bootstrap protocol or compiles another task graph refuses the run before any task runs, for
example with `execution: peer task graph differs from the signed run`.

To upgrade, let the current run end, stop every choreographer, install the same release on the orchestrator and on
every node, and start them again. Check each node with `dispat --version`.

A distributed run that the orchestrator stopped after it was sealed is retired by the next `dispat release` or
`dispat run` in the same checkout, before that command starts its own run. The retirement recomputes the sealed run's
plan and graph. A newer release that compiles another graph for it refuses with `execution: retained release cannot
be independently replanned` (or `retained sweep` for `dispat run`) and starts nothing. Retire such a run with the
release that started it, before you upgrade:

1. From the checkout that started the run, run the same command again with the previous release's binary and the same
   signing secret. It retires the earlier run first, then runs that command's own work as usual.
2. Upgrade every node, then continue with the new release.

The reverse also holds. An earlier release asked to retire a sealed run that this release started refuses it before it
starts anything, with `execution: retained release bootstrap is not authentic` (or `retained sweep`) and `the message
was rejected (unreadable)`, because it does not implement protocol 5. Run the command again with this release's
binary: it retires the run, then does its own work.

If the orchestrator has already been upgraded, install the previous release on it with
`dispat self-update --release <previous version>`, run step 1, and update again. Do not remove the run's journal or
its coordination refs to get past the refusal: they are what proves which publications and records the sealed run
completed.

An earlier dispat could seal a completed run as aborted when the orchestrator ran a first-only task of a package
itself, such as a consumer's version step or a sign step. If that orchestrator stopped before it retired the run, the
next release from the checkout refused with `execution: prior release has no normal signed run seal`. Run the command
again with a release that can read the original graph and policy. When the sealed history satisfies normal run
finality, dispat logs `prior distributed run's aborted seal satisfies normal run finality` at info level. It then
verifies native effects and reconciles the run's slots and release locks before retiring the run. The subsequent
release plans from the ordinary release records. A run with incomplete finality is refused, and its journal and
coordination refs stay in place.

### A run that stopped before its seal

A release can keep its journal and release lock if the orchestrator stops before sealing. A publish command with an
unknown destination outcome also causes `E228` and leaves the lock held. The next release from that checkout refuses
before it starts a new run. If the signed ledger has open publication claims, the refusal lists their tasks. A claim
can be accepted before its publish command starts, so each listed destination needs to be checked.

```text
execution: prior release has no normal signed run seal: run 9175c6eb6fd107f3eda5f4a1e935fd3d has no signed seal,
with unknown destination outcome for publication task "beta:2:" (see E228); confirm that the run's work has stopped ...
```

A run with an aborted seal and incomplete finality is also refused. To recover:

1. Confirm that the orchestrator and choreographers have stopped working on the run.
2. Settle or fence every publication request the run may have started, then check whether its destination holds
   the exact package, version and artifact. A stopped process or an absent destination read does not fence an
   earlier upload.
   Keep release exclusion in place while any request can still complete or its outcome is uncertain. Follow the
   [publication recovery procedure](./reference/releasing/recovery.md#when-the-destination-already-holds-the-version)
   for incomplete records and any adoption through [`publish.adoptPublished`](./configuration/spaces.md#publish).
3. Keep the journal and signed refs. To reuse the original checkout, follow
   [Retire a stopped distributed release](./reference/releasing/recovery.md#retire-a-stopped-distributed-release).
   Leave each owned lock in place until the command records its atomic return. Deleting a lock first removes the
   exact lock the command needs when no return receipt exists. Leave any replacement lock in place.
4. For fresh-checkout recovery, once the effects are reconciled, follow
   [a lock a distributed run retained](./reference/releasing/release-lock.md#a-lock-a-distributed-run-retained)
   to clear only the old run's exact lock. If the old lock is already gone while a publication remains uncertain,
   keep other releases stopped until its outcome is settled. Verify any local-only tags in the original checkout
   and reconcile them through your release policy before retrying through the release workflow.

### Cleanup and leftover branches

Revoking an expired attempt or withdrawing one at shutdown waits at most `timeouts.cancel`. Closing coordination
branches uses that timeout clamped between 30 seconds and two minutes, and happens before release locks are returned.
An unresponsive mailbox can leave branches behind with `W244`; it does not prevent the run from returning locks that
are otherwise eligible for release. Local refs fetched by the run are removed regardless of remote cleanup success.

An internal coordination-branch failure is contained to that branch, node preflight or task. A completed run can
report leftover coordination refs with `W244` and still exit `0`; those refs are not release records.

An orchestrator that stopped while it waited for the probe answers, or after a passed preflight and before it signed
the roster, leaves its probe branches under `refs/heads/dispat-worker-*` and the inert task refs and empty notice
slots it had already created under `refs/heads/dispat-task-*` and `refs/heads/dispat-slot-*`, with no
`dispat-ledger-*` or `dispat-graph-*` branch. No node claimed anything from them, since a node acts only on a notice.
The next `dispat release` or `dispat run` in the same checkout attempts to retire the stopped run's probes before
settling its release locks. It tries to delete a probe at the tip it read only when the signed assignment names the
stopped run and its bootstrap. A missing signing key or a refused deletion can leave probes behind even when the
old lock is settled. Recovery leaves the inert task refs and notice slots in place. A node answers the probes it
finds in name order, so an unanswered probe earlier in that order can delay a new run's reply. Where a node misses
the preflight wait
beside such a probe that is still unanswered and that the run cannot prove is over, the refusal adds it to the usual
explanation: `the mailbox also holds unanswered probe branches of another run for this node (<branches>)`. Delete
those branches once no orchestrator of that run is still running.

For other branches from a crashed run, confirm that no process uses them and that their tips belong to the run's
authenticated chain before deleting them. Investigate unexpected or unauthenticated tips instead of treating them as
routine leftovers.

A machine that lost power, or a git process killed during a write, can leave a file `refs/heads/<branch>.lock` in the
mailbox. Every later write to that branch then fails with git's error `Unable to create '<path>.lock': File exists.` For
a mailbox named by its path, dispat warns when it had to stop its own git process while a transaction was open: `a ref
transaction session was stopped with a transaction open; a lock file it held may be left behind, which fails every write
of its ref until it is deleted: once no dispat or git process uses the repository, delete a <ref>.lock or
packed-refs.lock of these refs that is still there; a serving node removes those of its own cache itself once no git can
still hold them`. It gives the repository in `dir`, the branches of the transaction
in `refs`, and in `locks` the lock files it found still there. A process stopped with no transaction open held no lock:
that is the debug line `a ref transaction session was stopped before it ended`. A delete or a `git pack-refs` stopped
the same way can leave `packed-refs.lock`, which makes later deletes and packing fail the same way. Check that no dispat
or git process still uses the mailbox, then delete the `.lock` file.

## Security: what distributed execution exposes and how to contain it

Workers add machines and repositories that can affect a release. Source and commands pass through the mailbox,
the shared secret authorizes work, and files built elsewhere may become the published artifact. Check these seven
parts of the setup before activating work.

**1. The repository holds everything that travels.** Full source snapshots, untracked files that are not ignored and
unpushed commits included, the command text of every delegated stage, the computed `DISPAT_*` values of each stage,
the values scripts exported through `DISPAT_ARTIFACT` and the build artifacts themselves are all pushed to the repository
being released, or to the endpoint a link names instead, and a host keeps an object fetchable by its id for a while
after its branch is deleted.

Treat transferred data as readable by everyone with access to that repository. With a public mailbox, do not delegate
private inputs or artifacts. Keep unintended untracked, non-ignored files out of the orchestrator checkout. Use host
ref rules to protect release branches, tags and the lock tag from worker credentials.

Never export secrets through script artifacts or write them literally in `env` or commands. Use `$NAME`, which travels
as a reference and is expanded from the executing node's environment.

**2. The signing secret is shared and symmetric.** Every node holding the secret can sign any message. A compromised
worker, or anyone holding the secret with push access to the repository the messages travel through, can forge a
compiled task, which is command execution on every other node sharing that secret, and can forge a result, which is a
build output the orchestrator would admit.

All machines holding one secret belong to one trust zone. Use separate secrets for different trust levels, store them
in the CI secret store or equivalent, and rotate them when a worker is removed or suspected of compromise. Never
commit the secret. Per-link secrets are not implemented, so every holder must be trusted to the same level.

**3. Workers run what they are told.** A worker executes the commands of any authentic compatible task, with its own
environment and its own credentials. That is what a worker is for, and it means a signed task is as powerful as the
node it reaches.

Run workers on dedicated machines, preferably ephemeral ones, with least-privilege credentials:
Git credentials that read coordination and source refs and that dispat uses to create worker-owned pickup refs,
with host rules denying canonical and release writes. Give workers no release or registry credentials unless a
worker script itself needs another credential. Do not serve tasks on a shared machine or an untrusted runner.

**4. A worker's build output becomes a published artefact.** Artifacts are verified for integrity and origin, through
the digest, the signature and the identity in the manifest, and not for honesty. A compromised worker can return a
poisoned artefact that verifies perfectly.

Keep builds that require that trust on the trusted machine: `runOnly: orchestrator`, or the
`[build, publish]` pair form, for any package whose artefact is signed or shipped to users. Where builds are
reproducible, compare the output of two nodes. Sign artefacts on the orchestrator rather than on the node that built
them.

**5. Publication credentials.** The publish stage runs on the orchestrator, with or without a space login. Registry
and release-write credentials need not exist on workers. Give workers only the Git mailbox access and execution
secret required for authenticated claims, plus any separate credentials their build or validation scripts actually need.
Custom stage scripts and hooks are arbitrary commands; keeping publication credentials off workers also requires
keeping publication actions out of worker-placed scripts.

**6. Logs.** A worker's log holds the output of the scripts it ran, which is whatever those scripts print. Treat
worker logs exactly like CI logs: same retention, same access control, same care about what a build script echoes.

**7. Leftovers.** The coordination branches of a crashed run hold the same source, command text and artifacts as live
ones. Delete them once the run is over. A process that stops before cleanup can leave its lock; clear it through the
documented recovery order. A local publish script returning an error does not by itself retain the lock.

Before starting the pool, confirm:

- Everything that travels may be read by everyone who can read the repository being released, and the orchestrator's
  checkout holds no untracked file that is not ignored.
- Release branches, release tags and the lock tag are protected from worker credentials by the host's ref rules.
- The signing secret comes from a secret store, is shared only inside one trust zone, and is rotated when a worker
  leaves or is suspected.
- Workers run on dedicated, preferably ephemeral machines, with no release or registry credentials beyond what
  their own builds need; host rules deny their Git credential canonical and release ref writes.
- No secret is written literally in `env` or in a command, and no script exports one.
- Packages whose artefacts are signed or shipped to users are pinned with `runOnly: orchestrator`.
- Publishing and release Git writes stay on the orchestrator; worker credentials cannot write release refs.
- Worker logs are treated as CI logs.
- Coordination branches of failed runs are deleted, and a lock left by a stopped process is cleared only by the
  documented order.

[Worker nodes on Kubernetes](./examples/kubernetes-workers.md#secrets-and-isolation) adds the cluster-specific half
of this: namespaces, service account tokens, network policy and which Secrets a pool mounts.

## The coordination branches

A distributed compilation publishes one signed graph root and one inert `dispat-task-*` ref per executable logical
stage before any package frame starts. The root pins the run, ownership generation, plan and graph digests, algorithm,
compiled task templates, authorized worker identities, finite admission deadline, exact input objects and transfer
limits. A retry stays on the same logical task ref. Local preparation, signing, publication and release records remain
first-node operations. The signed `dispat-ledger-*` ref records membership, claims, results, decisions and capacity
changes; `dispat-slot-*` refs notify workers about the graph and ready work. These refs are retained after a sealed
run for exact receipt and finality recovery.

An authorized worker with `lateJoin: true` can start after the first task begins. Its admission window begins only
after successful global hooks and the signed execution-start event. It reads the graph notice from its
preauthorized slot, verifies the root, and sends a signed join proposal to the first node's pinned HTTPS return
endpoint. The first node verifies the identity, canonical coordination endpoint, platform, capability and capacity,
then signs admission in the ledger and initializes bounded node slots. A configured worker without `lateJoin: true`
must answer preflight before any task effect. A late join requires the entry's pinned Ed25519 public key and the
worker's matching private seed; the shared message secret or node name alone cannot add capacity. An eager
keyless worker cannot use the join route to replace its admitted capacity. A worker that has not been admitted
cannot claim work.

For this RC.9 cut, an admitted identity's endpoint, capacity and authority ID are fixed for the run. A change to
one of those values is signed-refused; there is no mutable-capacity administration command. New authorized late
workers add usable capacity. A worker shutdown can sign a drain, but an occupied lease remains charged until its
exact task finality is settled.

Each admitted node discovers compatible ready tasks from the same graph. The first node accepts a claim against
the exact task tip and ledger epoch, then records verified result and terminal decisions with its capacity changes.
A peer sends claims and results through the authenticated return channel and pushes only its own immutable pickup
branches; only the first node advances canonical coordination and release refs. Unknown push outcomes are resolved
by exact ref readback before any retry.
If the admission deadline passes while a worker-only task is still inert and no compatible peer has joined, the
first node records a signed no-claim terminal event. It does not invent a command result or expire an accepted claim.
Unrelated ready tasks continue using their available capacity.

Each message binds the protocol version, run, generation, plan and graph, task identity, exact source and predecessor
objects, permissions and deadline. It carries neither resolved secrets nor release write authority. Workers reject
messages with a bad signature, mismatched graph root, wrong node or run identity, stale ledger epoch or object closure,
or unsupported protocol. The worker's own state journal prevents replay after restart.

The bounds come from `execution.transfer`: `maxFiles` (default 20000), `maxBytes` (default 2 GiB),
`maxManifestBytes` (default 8 MiB), `maxPackBytes` (default 4 GiB) and `timeout` (default 1800 seconds).
`maxPackBytes` bounds returned Git packs separately from captured output bytes. `maxManifestBytes` bounds every
coordination document. `transfer.timeout` bounds input fetch and output transfer; `timeouts.task` bounds accepted
command execution, and `timeouts.admission` bounds entry of preauthorized late workers.

## Diagnostics

The distributed profile classifies diagnostic codes by outcome. The release error or refusal can log the class in
`category` beside the code. A local release can also report `E228` when a publication outcome is uncertain.

| Code   | Category                    | Means                                                                            |
|--------|-----------------------------|----------------------------------------------------------------------------------|
| `E225` | `execution-configuration`   | a configuration no distributed run could be executed under: an unknown role, a nonpositive capacity, a malformed or credential-carrying endpoint, a duplicated node name, a missing signing secret, a lock bypass beside workers, `commit.verify: false` beside workers on a release, a link with no endpoint whose release remote's push URL carries credentials or is not a Git remote a mailbox can use, a worker with no endpoint started outside a checkout whose release remote a mailbox can be, an unsatisfiable `buildPlatforms`, a worker publish placement (including scalar `runOnly: choreographer`), a worker build with no worker links, a node that failed preflight, overlapping `buildArtifacts`, or a `runArtifacts` root that is or holds a package folder or overlaps a build artifact root, a choreographer that does not implement the run's coordination protocol (5), or a node whose own plan of an interpretation run differs from the signed graph |
| `E226` | `execution-authority`       | work refused because of who asked: a release or a distributed sweep initiated on a worker or under a task's authority, a `--choreographer` link stated there, a claim that is not authentically this run's, or a write the task's authority does not extend to |
| `E227` | `io-integrity`              | input or output data that is missing, changed, incomplete, incompatible or escaping its declared roots, or two tasks of one sweep writing one path with different bytes. An identical repeat of a signed settlement is idempotent. A conflicting repeat for the same pickup, inert cancellation or package settlement receives `E227`. For a prerequisite failure, its consumers are blocked. In interpretation it also names a claim whose derived task inputs differ from the orchestrator's (`claim refused: derived task bindings differ`) |
| `E228` | `publication-unknown`       | a publication may still be in flight, with no verified destination outcome. Follow [publication recovery](./reference/releasing/recovery.md#when-the-destination-already-holds-the-version) before retrying. |
| `E234` | `io-integrity`              | with `overlapPublications`, a build input of a published package changed while its publish command ran beside another, or afterwards while that one still ran; the package is published and recorded, and the run fails |
| `E229` | `transport-cleanup`         | transport state the run could not leave in a safe place: an attempt that had to be fenced, or owned refs whose survival leaves an effect unresolved |
| `W244` | `transport-cleanup`         | the harmless half of the same subject: refs a completed run could not safely delete, writes a build made outside what it declared, and folders and files a node could not clean up, such as a task checkout. A run that is otherwise clean still exits `0`; inspect a retained ref before deleting it |

The `native-recording-or-lock` class covers `E220`, `E221`, `E222` and `E335` for tags or records,
and `E336` for locks. Some native lock log lines carry only the code.

A hook or script that fails on a worker is the package's own failure, as it is on one machine: the package fails at
its stage with no distributed code, and the message names the node and the command's exit status, such as
`the node build-a reported that a command of the build frame failed: exit status 4`. A frame that failed at its
inputs, at its artifacts or at its deadline keeps `E227`.

[Diagnostic codes](./reference/plan-errors.md#distributed-execution-diagnostics) gives the recovery for each one.

## What to watch for

- **A mailbox elsewhere pays for the repository's history.** A prepared input state descends from the planned head, so
  the repository being released, which already holds that history, receives only what a task changed. An `endpoint` that
  names another repository shares no objects with the source. Its first input-bearing task can send everything reachable
  from the planned head: for a very large repository, gigabytes and minutes. Signed task, ledger and slot refs remain
  after a sealed run for receipt recovery, and dispat does not remove them. In a mailbox named by its path they also
  count against the bound of its [change watch](#starting-a-worker).
- **The debug log says how a mailbox is reached.** Run a node with `--log-level debug` to see whether a mailbox named
  by its path is read and written in place, and why an operation went through `git push`, `git fetch` or
  `git ls-remote` instead; [`endpoint`](./configuration/execution.md#endpoint) lists the lines. A `pre-push` hook in
  the orchestrator's checkout, such as one husky or lefthook installs, sends every write of a path mailbox to
  `git push` with one warning, and `git push` runs the hook for every coordination push, whatever the mailbox.
- **A heterogeneous pool can wait for a slow claimant.** Once a compatible node claims work, its capacity stays
  occupied until signed finality. Prefer a homogeneous pool, or separate machine classes with `runOnly` and
  `buildPlatforms`.
- **A preempted or evicted worker retains its physical charge.** A run may retry after signed Cancel and its bounded
  reply grace only when `execution.retryAfterUncertainAttempt: true` asserts that its delegated commands are safe to
  repeat after an uncertain external effect, and an allowed attempt remains. The default is `false`. The old pickup
  remains charged until its exact signed finality; a late old outcome cannot replace the accepted winner. No second
  pickup begins merely because another worker is idle.
- **Every mode counts total pickups.** `execution.maxAttempts` defaults to `1` and allows at most `64` accepted
  pickups of one delegated logical task, including the first. A larger value permits sequential retry after a
  settled failed Result and required hooks; it does not assert that an uncertain external effect is safe to repeat.
  A first-node publication or native record is never repeated by this setting.
- **A run's coordination cost grows slowly with its task count.** Measured on 2026-12-16, before this release's
  changes to how a mailbox is read and written, with zero-length tasks on two one-slot workers, a root `concurrency`
  of 3 and a local `file://` mailbox: after the first 16 tasks, about 4.8 tasks per second at 64 packages, 3.0 at
  256, 2.3 at 512 and 2.2 at 1,024. The orchestrator then started 143 to 180 Git processes per task across those
  sizes. The [mode cells](#which-mode-for-which-workload) at commit 084e7d5f, with 16 tasks and a mailbox read in
  place, count 5.5 to 8.1 Git processes per task on each role in `wide`. Over the Git transport, each `git push` and
  `git ls-remote` gets slower as the mailbox gains branches, because the mailbox keeps one branch per task and two
  more per finished task. Each task's environment names every
  workspace package, so the orchestrator's memory grows faster than its task count: about 30 MB at 64 packages,
  150 MB at 512 and 400 MB at 1,024. Stopping a run signs an outcome for each task that never started, so the
  stop takes longer the more tasks are left: more than 30 s with about 250 of 512 left.
- **`dispat status` is how a pool is sized.** More workers help only while more builds are ready at once than there
  are slots. No run is shorter than its longest chain, and one repository's publications happen one after another.
- **A worker's task deadline is enforced by the node itself.** The orchestrator and worker use the same task bound.
  Before reporting completion or acknowledging cancellation, the worker stops and checks the process group it
  created for the command. If it cannot prove that group is gone, it retains the physical lease. This check cannot
  prove that a child which deliberately escaped the group or an external upload has stopped; task scripts must
  settle those effects before exiting.
- **Two workers must not share one state folder for one node name.** The second one to start refuses. Give each node
  its own `--state-dir`, and expect the folder to be disposable: everything in it is rebuilt. The owning worker's
  process id is in `worker.lock`; a worker that finds the id of a process that is gone, or its own id left by an
  earlier process, as a container's process 1 always is, takes the folder over, so a crashed worker restarts without
  anybody deleting a file.
- **Nested dispat commands on a worker are restricted.** Under a task's authority `release`, a bare `dispat`,
  `commit`, `github`, `changelog`, `autoversion`, `compute` and `choreographer` are refused with `E226`. Everything a build
  script legitimately uses stays allowed, including `exec`, `if`, `for`, `install`, `scanner`, `writer`, `replacer`,
  `autowriter` and `trigger`.
- **Stage events come from the orchestrator.** A delegated stage's events are raised on the orchestrator, which names
  the node that ran it in `worker`. Only a `dispat trigger` inside a delegated script is sent from the worker, so the
  endpoints such a script reaches, and the variables their headers and `secretEnv` read, have to exist on every node
  that script may run on.
- **The summary is the answer to "what happened where".** One line per task in plan order with its placement, and
  the four outcomes kept apart: computation, artifacts, publication and recording. A completed task is not a released
  package.

## See also

- [The `execution` object](./configuration/execution.md) for every key, default and refusal.
- [The worker command](./cli/choreographer.md) for the flags, the state folder and the exit behaviour.
- [The run command](./cli/run.md#running-on-worker-nodes) for a sweep executed on the pool.
- [Worker nodes on Kubernetes](./examples/kubernetes-workers.md) for a pool that exists for the length of one
  release.
- [dispat in CI](./reference/ci.md#worker-nodes-in-a-pipeline) for a pipeline that starts workers beside the release
  job.
- [The release lock](./reference/releasing/release-lock.md) for the lock a distributed run may retain.
- [Spaces](./configuration/spaces.md) and [packages](./configuration/packages.md) for `buildArtifacts`,
  `buildPlatforms`, `runOnly` and the provider relation.
- [Diagnostic codes](./reference/plan-errors.md#distributed-execution-diagnostics) for the recovery of each code
  above.
- [Architecture](./internals/architecture.md) for the stage seam, the coordinator and what is deliberately out of
  scope.
