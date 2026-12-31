# CCME design history

## 2026-09-06: CCME 3.0.0 design disclosure

The project author, Semen Fediukovich (yohimik), proposed publishing two specification additions ahead of their implementation:

- Git remains the default version-control backend. Shareable trusted shell commands can adapt other backends through defined request/response formats while preserving complete history, deterministic ordering, immutable release records and ownership-safe locks.
- An explicit `rollback(scope)` commit directive requests withdrawal of an identified published version. A package or space provides the rollback handler. Missing handlers are preflight errors; completion is recorded separately without deleting release history or reusing versions.

The normative contracts are [VCS-PROTOCOL.md](./VCS-PROTOCOL.md) and [ROLLBACK.md](./ROLLBACK.md). The versioned release tag and Git history identify the exact disclosed text. This dated entry records the design and authorship statement; it is not a claim that dispat implements either feature, that the design has been experimentally validated, or that publication grants exclusive rights.

The parser remains on its existing implementation line under an explicit release hold. The current runtime and its measurements must continue to cite the specification/behavior they actually implement. Future implementation and experimental validation should be recorded as separate dated entries.


## 2026-09-09: Authoring validation boundary

The specification clarifies the relationship between optional commit-message validation and CCME 3's VCS adapters.
Creating a source revision is distinct from writing an immutable release record. Git-specific authoring arguments are
not adapter requests, and validation must account for native editor, hook and cleanup effects. This is an informative
clarification, with no grammar, release-plan, adapter capability or full-engine conformance change. It does not claim
that external adapter support or rollback has been implemented.


## 2026-09-21: Distributed execution profile draft

[Section 28](./SPEC.md#28-distributed-task-and-release-execution) defines an optional execution profile for single,
specified and discovered Git histories. One orchestrator acquires every participating repository's lock before
planning; workers execute identity-bound tasks under the same configuration schema without release-initiation
authority. Shared manifest and lockfile preparation precedes parallel builds. Verified output bytes, including
ignored JS build products, move between dependent tasks through temporary Git branches or referenced immutable
bundles. Transport commits remain outside native release ancestry; ordinary source records preserve recovery.

The profile specifies capacity limits, publication fencing and reconciliation, output admission and conformance cases.
It is unimplemented and unmeasured: this draft does not establish a performance improvement, execute its conformance
vectors, change the message grammar or lift the parser hold. Implementation and experimental validation require separate
evidence. Version markers remain owned by the specification release process. The entry of 2026-09-22 records the
implementation.


## 2026-09-21: Record authority under the lock

An audit of the release transaction found that taking the release lock before planning serializes runs without
isolating them: a checkout that lacks release records its remote already holds plans a released version again, under
a lock it holds legitimately. [Section 13.2](./SPEC.md#132-load-tags) now requires a write-capable run to compare the
authoritative store's release records with its planning input under the lock, as `E196` or `E191`, and
[section 19.1](./SPEC.md#191-tagging) makes a release tag create-only. The Git mapping of
[VCS-PROTOCOL.md](./VCS-PROTOCOL.md#5-git-default-mapping) states how the built-in driver restores the snapshot
condition Git's push does not give it. Section 28 gains the same rule for an orchestrator, the treatment of a record
whose publication was authorized before a lock was lost, the evidence an operator needs before removing an abandoned
lock, and an optional time bound on publication authorizations. Section 13.11 gains informative cost rows for the
execution profile, and section 27.11 states which of the equally small link proposals a minimal topology should
prefer. No message grammar changes.


## 2026-09-22: Distributed execution implemented

The dispat release engine implements the execution profile of [section
28](./SPEC.md#28-distributed-task-and-release-execution) in every history mode. Its transport is the Git mailbox of
section 28.4: an orchestrator and its workers share a Git repository, every message is a signed tree on a branch named
`dispat-worker-<node>-<date>-<kind>-<random>`, every transition is one compare-and-swap ref update, and a worker polls;
nothing connects to a worker. The node settings are `execution.role`, `execution.concurrency`, `execution.workers`
(orchestrator), `execution.name` and `execution.endpoint` (worker), `execution.secretEnv`, `execution.timeouts` and
`execution.transfer`. A package or space declares what its build leaves behind (`buildOutputs`), where its outputs run
(`buildPlatforms`) and where its stages may be placed (`runOnly: both`, `worker` or `orchestrator`, one value or a build
and publish pair). The orchestrator is one more node of the pool, chosen last. Builds and publications run on workers; a
publication is delegated only by an explicit `runOnly`; a space that logs in to its registry publishes on the
orchestrator, and a file asking otherwise is refused at load. A package placed on the orchestrator is exempt from the
workers' platform check. A provider the run does not release is prepared once per run under the non-release environment
when a consumer reads its outputs. Outputs travel as result trees on the branches (section 28.5); there is no bundle
service, and vector 17 is the mode in use. Every log line and webhook event names its sending node. Failures carry the
six categories of section 28.9 beside the engine's own codes `E225` to `E229` and `W244`; the existing `E220` to `E222`,
`E335` and `E336` carry `native-recording-or-lock` as their class; the field is attached where a distributed run loses
its lock, and not yet at the older recording and lock sites, which is a departure to be closed by attaching it there.

Not implemented, so the conditional vectors do not apply: reuse of verified outputs across runs (vector 20) and the
rollback profile of section 26 (vector 26). Departures from the profile as written: the platform check of section 28.2
runs before dispatch for the packages a run releases and, for a prepared provider, at its placement, where an
unsatisfiable platform fails the provider's consumers. Coordination and recording were measured on Linux nodes against
the LLVM monorepo: a probe answers in about 4 seconds, an assignment is claimed 3 seconds after it is written on a warm
node and 37 seconds on a cold one, and a result is noticed within 5 seconds. A cold worker fetches the snapshot branch
before it can read its first assignment, so its first claim comes minutes after a warm worker's; placement takes the
first free slot, so a pool of unequal nodes waits for its slowest. The first transport of a snapshot that descends from
the planned head carries that repository's whole history, 7.3 million objects for LLVM, and takes 17 to 20 minutes from
a small orchestrator, and it is paid again on every run because cleanup removes every ref. That cost belongs to a
mailbox that starts empty: a mailbox that already holds the repository's objects, the repository's own remote for one,
receives no history, which is what the engine does where the remote is used as the mailbox. Section 28.4 now also
permits a durable mailbox ref or a history-free snapshot, and neither is implemented. Two same-hardware pairs were
measured on 2026-09-22 on the Linux kernel v7.3-rc4 (commit 93f51579, fork branch codex/kernel-parity at c699bf3d,
dispat f0c9e959), each once with one c3-standard-22 node alone (Xeon Platinum 8481C, 11 cores) and once with that node
plus one t2d-standard-8 worker, under the same recipe and per-cell settings: the hexagon group (defconfig, tinyconfig,
allnoconfig) took 122.62 s alone and 92.22 s with the worker building allnoconfig, 95.89 s on a second paired trial; the
m68k_nommu group (five cells) took 138.01 s alone and 115.48 s with the worker building one cell, 115.61 s on a second
paired trial. Kernel sources were warm and compiled outputs cold on every run; a paired release moved about 512 KB of
exported source and no build outputs, and paid the 3 to 8 s of preflight a single node never pays; every run produced
the same revision, toolchain identities and case lines under the recipe's own comparison. The single node ran once per
group, so variability was not measured; the worker is a slower machine of another family, so each pair is one node
against that node plus a second, slower one; and the single-node m68k_nommu figure includes 58 to 66 s of source-lease
contention on two of its cells, the same five cells having measured 128.17 s outside the engine. What the pairs show is
the placement of independent cells on a second node, which is all these groups have to distribute; they do not exercise
the transfer of dependent outputs that section 28.7 names as the profile's required gain. That fixture is the LLVM pair,
measured on 2026-09-22 on the fork yohimik/llvm-project, branch dispat-gce at d8fb8408 (the same tree as the
orchestrator's 6c1a5fcd, whose revision the single-node products embed), recipe .ci/dispat/build.py with LLVM_FAST=1,
LLVM_SKIP_CHECKS=1, 14 build jobs, 2 link jobs and an uncompressed bundle, five packages from 24.0.0 to 24.1.0: llvm for
X86 and llvm-aarch64 from the same sources, lld and polly consuming llvm's outputs, and a bundle of the three X86 trees
built on the orchestrator with no declared outputs; Ubuntu 24.04.5, g++ 13.3.0, cmake 3.28.3, ninja 1.11.1, dispat
1.11.0-rc.4+main.272772cb. One repetition each, by GNU time from invocation to exit: on one n2-custom-14 node alone (7
cores, two build slots) 41 min 12 s, the two heavy builds sharing the node for about 39 min, lld and polly 2 min 16 s,
the bundle 18 s; on an e2-standard-4 orchestrator with two such workers, the mailbox being the orchestrator's bare
origin, 27 min 49 s: llvm in 22 min 8 s on one worker and llvm-aarch64 in 23 min 22 s on the other, each including its
result push, then lld in 1 min 47 s and polly in 2 min 13 s on the opposite workers once llvm's outputs had reached
them, and the bundle in 32 s on the orchestrator. Sources were warm on every node and outputs cold on both sides. llvm's
declared outputs, 1.4 GB in 2647 files, were pushed once and fetched by two consumers and the orchestrator,
llvm-aarch64's about the same, lld's 420 MB and polly's 22 MB likewise; the bundle's 1.85 GB never travelled. The bundle
step verified every provider's receipt against the installed tree, so the transported bytes are what the workers built,
and the two sides' products differ only in what the recipe embeds about its checkout: the compiled-in revision and the
build-id derived from it, the repository string, and RPATH and source paths; libLLVMCore.a, which embeds none of these,
is byte-identical, and byte identity throughout needs LLVM_APPEND_VC_REV off, a file prefix map and a relative RPATH,
which this recipe does not set. What the pair shows is the profile's required mechanism at work on a real dependent
graph: lld and polly consumed llvm's outputs on nodes that never built llvm. It is one repetition per side, so
variability is unmeasured; the distributed side had two build nodes against one; and the two heavy builds are one
project for two targets, a fair matrix but not two projects. The seven other attempts were no measurement: two failed on
the fork's fingerprint of umask-dependent modes, since corrected to the executable bit and link targets; one planned
from the initial versions because the clone lacked its tags; one was interrupted by a fixture change; one failed its
bundle on an orchestrator without a C++ compiler; one failed its bundle on a transport defect, captured outputs passing
through Git's text conversion, which rewrote CRLF pairs inside three libraries, fixed on dispat's main at 9f649f88 by
hashing and indexing captured outputs with no filter; and one is the negative case section 28.7 predicts: a fixture of
one heavy package with two small consumers took 26 min 47 s distributed against 20 min 16 s on one node, because moving
a 1.4 GB install tree to consumers that build in two minutes cannot pay for itself. No speedup of the profile or of the
engine is claimed beyond what these pairs measured. Sections 28.1, 28.2, 28.4, 28.5, 28.6, 28.8 and 28.9 gained the
rules this implementation showed to be missing: local execution captured like a worker's, unclaimed work outside
capacity, an unreadable tip not counted as seen, outermost-first materialization, the phase a cancelled attempt stopped
in, revocation limited to unadmitted branches, and the summary shape of a prepared provider.


## 2026-09-22: Delivery discharges a propagated contribution

A consumer with a change of its own proceeds past a provider whose publication failed (section 19.3). Under the former
admission rule, "the target has not released past the unit's commit", such a consumer was never planned again once the
provider published, and stayed on the provider's old version without a diagnostic: the orphan of section 13.7a, reached
from the consumer's side. The bump axis now admits a contribution until the source has delivered it (section 13.4a): the
target has released at or after a release of that source carrying the commit. Every contribution admitted before remains
admitted; the only new admissions are targets that released past a commit before their source did, on a cause of their
own or while the source was held, and those now receive the release as an ordinary catch-up. The channel axis keeps the
window test. Section 19.5 reconciles a proceeding consumer to what its providers have published, never to a planned
version that did not publish. Vectors 80b, 80d and 82b1 pin the rule; sections 9.2, 13.7a, 13.7b and 13.7c are restated
in its terms. Plans change only in histories where a consumer got ahead of a provider, where the former rule lost a
release the guarantees of section 13.7c promised. The rule was completed the same day from the implementation: a window
per consumer over what its provider released after the consumer last saw it keeps the debt visible once the provider has
released (section 13.3), and a provider is released at the baseline commit of a consumer it still owes only in a run
that releases the consumer after it, `E201` otherwise (section 19.3), because two releases on one commit have no order.
A review of the text on 2026-09-23 against a technical report closed six more gaps: the owed window is taken per
reachable pair and is the whole history for a consumer older than its provider's first release; a source owes only
targets that depend on it within the unit's depth, in section 9.2 and the audit of section 13.7b alike; a consumer whose
every cause is owed by a provider that failed in the run is not republished, whatever the edge kind; an exact
`Release-As` is a cause of its own; G6 counts one catch-up per proceeded consumer; and the stable branch of section 13.9
takes a graduation's version from section 11.5. The conformance row written for the second of these found that the
reference engine had attributed a unit's whole source set to every dependent its walk reached, so a consumer of one of
two packages a unit was written over was owed by the other and could be released again on its account; the engine was
corrected in the same candidate, and the row stays as its fence. The dispat engine implements the delivery admission and
the reconciliation of a proceeding consumer; the owed windows and `E201` are not yet implemented, and a consumer that
sits out the run in which its provider releases the owed commit is therefore still stranded in that engine, which its
release notes list as a departure.


## 2026-09-23: Command sweeps on workers

The dispat engine now delegates a command sweep, its `run` command, to worker nodes under [section
28.10](./SPEC.md#2810-command-sweeps), so that its own release workflow can run the full test suite on a machine the
pipeline creates for the run. A sweep takes no release lock: its messages carry a generation derived from the run
identity alone, the plan digest is the whole plan with an empty release selection, equal to the one a read-only
invocation reports, and the refusals of a release with links (worker authority, a worker-role file, a lock bypass, a
missing secret) apply to it unchanged. The task carries the script's commands, the computed and the unresolved
environment and no hooks, on a coordination branch of kind `run`. Execution links may be given on the invocation and are
validated as the file's are; a read-only invocation with links reports the digest and neither probes nor assigns. Sweep
output roots are declared at the root of the entry configuration only and resolve against each package's own repository;
nothing merges until every task has answered, conflicts are found by comparing the manifests before any install, every
set that names a disputed path is withheld, each set installs all or nothing, an interrupted sweep merges nothing, and
an absent root is admitted as an empty set. Two departures remain: a sweep task placed on the orchestrator itself writes
the checkout directly and is not captured, so a conflict between it and a delegated task is not detected, which vector
32 requires; and a node that predates the `run` kind is not refused at preflight, as section 28.2 requires, but leaves
the assignment unclaimed until its deadline. A package restricted to workers now refuses a local sweep as it refuses a
local release. The same work found and corrected a defect in the build transport: a build placed again after a failed
attempt had its outputs checked against the first attempt's identity and refused. The workflow then ran end to end on
2026-09-23: every package's tests as one sweep of seventeen tasks from a clean checkout, on a c3-standard-8 the pipeline
created and deleted, seventeen ran and none failed, coverage of every task merged back, 16 minutes of wall time; no
single-node run of the same sweep was timed beside it, so this is a record of use, not a measurement.


## 2026-09-24: Delivery by tags and ancestry

The provider receipt of CCME 3.1.0-rc.4 is withdrawn. That candidate had every consumer release record name the
provider tags it observed, as `release <tag> dispat-seen-v1:<payload>` in the tag message, and read delivery from that
record. Delivery is again read from tags and ancestry alone ([section 13.4a](./SPEC.md#134a-source-packages)): a source
has delivered a commit to a target when some release of the source carries the commit and the target's baseline reaches
that release. The one state ancestry cannot order, two releases on one commit, is kept from arising unseen by `E201`
([section 19.3](./SPEC.md#193-partial-failure)) rather than recorded, and a debt that the source's later release left
in no ordinary window stays visible through the owed windows of [section 13.3](./SPEC.md#133-pending-window). A tag
written with a receipt remains an ordinary release tag: its message is text the engine does not read, whatever the
payload says and whether or not it decodes.

The dispat engine implements both, which closes the departure recorded on 2026-09-22. An owed window is taken for every
pair of a provider and a consumer the provider reaches over `propagation.kinds`, not only for the edges, and is read
only where it reaches further back than the union of the ordinary windows, so a history in which no consumer got ahead
of its provider reads nothing more. `E201` refuses, before anything is published, a run that would release a provider
at the baseline commit of a consumer it still owes without releasing that consumer after it, and names both remedies:
the consumer in the same run, or the provider after a new commit. A consumer that fails after its provider published on
its baseline commit is reported with the one remedy left, an exact `Release-As` at the version the run planned (section
8.6). The refusal is conservative whenever the consumer's baseline is the head the run starts from: in commit mode the
provider's tag usually lands on a release commit past that head, but a run cannot know before it publishes whether that
commit will be empty. The same work found that a member of a shared-version group that got ahead of its provider was
masked out of the group's freshness test, so the member caught up alone while the rest of its group stayed behind; the
group now moves as one.

## 2026-09-24: The repository is the mailbox

The dispat engine now states the choice section 28.4 leaves to an implementation: the mailbox is the repository's own
remote by default. A worker link with no endpoint, in `execution.workers` or as `--worker name` on the invocation,
reaches the push URL of the remote the release takes its lock on, which in a composed workspace is the entry
repository's, and the worker names that repository as its own endpoint. A snapshot that descends from the planned head
therefore carries no history the remote does not already hold, and cleanup that removes every ref of a run costs the
next run nothing. An endpoint a link states remains an override for coordination that has to live elsewhere, and the
relay between mailboxes is unchanged. The push URL is held to the endpoint rules of section 28.2 when a run that
dispatches starts, before any lock: one that carries a credential is refused under `execution-configuration`, and a
release checks it again at the destination its lock was taken on. With the repository as the mailbox, the transport
credentials of section 28.4 are credentials that can write the repository; the engine does not narrow them itself, and
its documentation requires the host's branch and tag rules to keep them from release branches, release tags and the lock
tag. The engine's own release gives its worker machine an installation token of a GitHub App minted for the run, an
identity those rules can tell apart from the release job's. The same candidate records the run identity on a `run` line
of the release lock tag, the place section 28.6 requires; verifies ownership before the first worker probe, as section
28.3 requires before dispatch; bounds each read of a lock and retries a failed one before a run stops for it; and reads
the lock back before every publication of a release that delegates nothing as well.

## 2026-10-25: The dispat theorem

Section 13.11 now gives a scoped theorem for the failure-free task makespan of a compiled directed acyclic graph.
Its exact general minimum `T = Lk` compares schedules of one compiled DAG with fixed durations, zero overhead
and enough compatible capacity to start every ready task immediately.
Finite one-pool capacity has a factor and asymptotic bound, not a general exact optimum. Full planning,
compilation, scheduler bookkeeping memory and recovery have no global minimum claim from this theorem.
A fixed history, configuration, inventory and execution policy determine one semantic plan, but not one schedule
or implementation. With identical interchangeable slots and zero scheduling and transfer time, the span `Lk` and
slot work `Wk / s` lower-bound every schedule. A work-conserving list schedule finishes within
`Wk / s + (1 - 1/s) Lk`: trace the latest-finishing predecessor chain backward from a last-finishing task;
when no task on that chain runs, all slots are busy. Thus the task makespan is asymptotically optimal under the
stated model. For disjoint stage pools the analogous chain argument gives `Lk + sum(W_j / m_j)`, including the
within-three-times build and publication case. The count of pools matters in that factor. Distributed execution
also has node compatibility, transfers, record-unit reservations and owner lanes; the theorem gives valid
resource-load lower bounds but no general matching factor for that full model.
The one-pool factor is sharp for arbitrary work-conserving list priorities: put `s(s - 1)` independent unit jobs
before one independent duration-`s` job. That list takes `2s - 1`; placing the long job on one slot and `s`
units on each other slot finishes in `s`, with `Wk / s = Lk = s`. A different priority can do better.
Three independent unit jobs on two slots also show `B = 3/2` while the exact optimum is 2.

For sufficient compatible capacity to run every ready task through completion, the earliest-start recurrence
`E_i = max(E_j + d_j)` over predecessors has one solution on any finite DAG. A topological induction proves
both its feasibility and that no task can start earlier in another feasible schedule. Dispatching every ready
task immediately therefore has a unique earliest-start vector and finishes at span `Lk`, regardless of how
large the finite task graph is. Other schedules can attain the same makespan by delaying tasks with slack;
this characterization does not imply a unique executor or remove finite-capacity placement choices.

The stronger online result assumes enough compatible capacity for immediate starts. Before a task starts,
its duration is unobserved and can independently be any finite nonnegative value without an upper bound.
If a deterministic nonanticipating policy delays ready task `i` from `R_i` to `S_i > R_i`, let
`P_i` and `Q_i` be longest weighted prefixes and suffixes around `i`. Change only its unseen duration to
`M` larger than the sum of all other durations. The policy has the same observations before `S_i`, while
the new span is `P_i + M + Q_i` and its finish is at least `S_i + M + Q_i`, strictly later. Therefore a
policy exactly fastest for every duration assignment has the unique ASAP start vector. This does not cover
known-zero tasks or known bounded durations. It also does not imply uniqueness at asymptotic order: starting
task `i` at `2E_i` is feasible online and finishes within `2Lk`, while delaying tasks with `E_i > 0`.

The new comparison corollary names its baselines. Indegree events take `O(n + e)` graph work, while an
algorithm rescanning every vertex and edge after every completion takes `Theta(n(n + e))` by definition.
Sequential execution takes `s` versus 1 for `s` independent unit tasks on `s` slots. With `s = k`, a
chain `z_1 -> ... -> z_k` of unit tasks and a duration-`k` leaf `b_i` after each `z_i` has only
`n = 2k`, `e = 2k - 1`, and span `2k`. Immediate dispatch finishes at `2k`; edge-depth barriers take
`1 + k²`, an unbounded ratio. For `s²` independent tasks statically assigned before durations are known,
some worker owns at least `s`; making those `s` tasks long gives static time at least `s`, while dynamic
work-conserving dispatch finishes before `2 + 1/s²` under the stated short-task durations. The latter
comparison does not cover duration-aware placement or stealing. The one-pool list bound holds on every
finite instance, so for fixed `s` it also gives
`E[T_list] <= (2 - 1/s) E[Topt]` under any distribution with finite expected optimum. It proves no
strict average advantage or unique scheduler. Planning work, placement, transfers and retry time stay
outside these ideal task-time comparisons.

The scaling claim now uses `h` identical machines, `c` compatible slots each, and measured uniform per-task
speedup `v`. It gives the lower bound `(1/v) max(Lk, Wk/(h c))` and the matching one-pool list-schedule order
`Theta((Wk/(h c) + Lk)/v)`. A chain finishes in exactly `Lk/v`, independent of machine and slot count. For `n`
independent equal-duration tasks of baseline duration `d`, the exact time is `(d/v) ceil(n/(h c))`: slot load
gives the lower bound and full batches attain it. A bigger machine may add faster tasks, more slots, or both;
more machines add slots. Faster tasks shorten both cases, while extra slots shorten the independent case.
The claim assumes that fixed task durations scale uniformly. Stage, record, owner, transfer and compatibility
limits retain their separate terms.

The explicit task graph occupies `Theta(Tk + Dk)` words if retained as adjacency lists. Its indegree and ready
state add `O(Tk)` words, and each task and edge can be processed once. That is a conditional graph-input and
readiness bound. Priority and placement add their own work, and no universal minimum auxiliary-memory bound is
claimed. A binary heap and a balanced search tree can implement the same deterministic ready priority with the
same asymptotic time and space bounds, so the proposed uniqueness of the executor is false even when semantic
output and priority agree. The ratio `Wk / Lk` marks when the aggregate work lower bound reaches the span, not
when runtime becomes exactly `Lk`; task packing can leave a gap.

The full `plan.Compute` cost is distinct from task graph compilation. Full validation of an explicit
workspace segment, relevant pending message bytes or a supplied tag inventory has an input-reading lower bound;
writing the required `Plan` entries and diagnostics has an output lower bound. Under opaque comparison names,
an unsorted independent workspace makes the least-name order a sort, giving `Omega(P log P)` comparisons;
a heap with one adjacency pass matches `O(P + E + P log P)` for that subproblem. These premises do not
make the full planner jointly optimal. Propagation traversals, ancestry markers, correction probes and
cache state have input-dependent costs with no matching universal auxiliary-memory lower bound.
An ancestry pass restricted to the pending union computes only rows for its commits; correction or revert targets
outside that union require separately charged ancestry work.

A concrete family shows why the implementation at commit `74a7fdcd` is not fastest on every input. In a
linear history `c_0, ..., c_P`, give each independent package `p_i` a distinct baseline at `c_{i-1}` and
one direct unit at `c_i` scoped only to itself. Give all commits one author. With interned identifiers
in a word RAM of `w = Theta(log(P + 1))` bits, input and `Plan` output have `Theta(P)` primitive entries;
actual strings and commit metadata bytes are charged separately. Each pending window is a different suffix.
`services/dispat/internal/plan/windows.go` materializes a bitset per boundary through the `commitSet` of
`services/dispat/internal/plan/ancestry.go`, retaining `Theta(P²)` bits. Beyond the fixed marker budget,
the per-boundary fallback can repeat `Theta(P²)` history listing work. Independently,
`services/dispat/internal/plan/authors.go` scans each suffix for attribution, `Theta(P²)` visits although
each release emits one author. On this verified chain, boundary ranks and a shared author aggregate answer
these window and author questions in `O(P)` words, or `O(P log P)` bits, and `O(P)` work. Other planner
phases retain their costs.
This establishes a family-specific gap in the dated
planner, not a lower bound for arbitrary history DAGs or a claim about every future algorithm.

The planner comparison is likewise conditional. Scanning all `P` candidates at each least-ready extraction,
while processing edges once, costs `Theta(P² + E)`; a heap costs `O(E + P log(P + 1))`.
Sparse `E = O(P)` gives a strict order saving; dense `E = Theta(P²)` makes edge reads dominate both.
A proposed adaptive method could verify each repository's materialized pending union is a chain in
`O(C + Au)` time with constant-time indexed union membership, charging index construction separately.
`Au` counts all parent entries of union commits, including edges leaving the union.
It could use rank windows and a shared suffix author aggregate there, with a general DAG fallback.
This adds a linear pass when the fallback already scans those same parent lists and saves window and author
work on the one-author chain family. The engine at `0e495797` does not implement the rank fast path.
No input distribution is asserted, so these are worst-case or stated-family comparisons.

The later single-history implementation detects a verified chain and stores its marker ancestry and pending
windows as intervals. For changed releasable packages it scans the largest pending prefix once for author identities,
then copies each release's author lists so their exported slices remain independent. It keeps the general DAG and
composed-history paths, and falls back when a prerelease baseline cannot be located in the union. The dated
counterexample above remains evidence about the earlier engine; the later improvement addresses its window and
author subphases, without establishing an optimal bound for all of `plan.Compute`.

At `0e495797`, the fixed-stage task compiler read `Plan.Providers` and returned an explicit task scheduler graph.
Those retained input and output representations occupy `Theta(P + E + Tk + Dk)` words when both coexist;
their sizes do not give an auxiliary bookkeeping lower bound. Under indexed relations, constant-time map
access and policy calls, graph construction has an upper account
`O(P + E + Tk + Dk + Pr log(Pr + 1))` for `Pr` releasing packages, including changed-name and relay-list sorts.
That scheduler can sort newly ready batches when relay nodes exist, so its readiness path is not
the table's achievable linear path. A restricted streaming readiness problem does have an exact `n`-bit
lower bound: after a gate completes, each of `n` targets is ready according to whether its independent
source finished earlier. The same read-only graph admits all subsets through durations learned only from
one-pass completion events. With no event replay or external query, and every mutable completion annotation
counted as scheduler RAM, the `2^n` subsets need `n` bits. A bitmap attains the
bound on that family. In `w`-bit words this is `Omega(n/w)`, not `Omega(n)`.

Durable recovery is separate from failure-free scheduling. Publication and its record are two writes against
independent systems, with no general atomicity or undo. A record written first can claim an absent effect.
If the effect happens first, a crash before the record leaves the same local durable state as a crash before
the effect. Blind retry can duplicate an effect or meet an immutable-version refusal; blind skip loses an
unperformed effect. An absence query is also insufficient while an earlier request may still arrive. A retry
needs that request settled or fenced, or destination deduplication. Section 19.4 permits identity-verified
adoption; its `E198` applies when an existing version cannot be identified, not to every uncertain outcome.

The informative executor checks crash readiness before dispatching an irreversible external task: stable effect
identity, a durable record path and a supported way to settle an uncertain attempt. Such a
capability check cannot prove future availability or arbitrary script behavior. Dispatch without the contract
can expose a recovery-ambiguity anomaly after a crash: surviving evidence may not distinguish effect from no
effect. Withholding new work can preserve safety but cannot promise completion or safe takeover before the old
attempt settles. This adds no diagnostic number and
claims no implementation already performs the check. Completed effects are retained, records become durable
before work that requires them or success reporting, and §19.3 applies its blocking and own-cause rules. The
next plan is recomputed from immutable records under §17.2. These are necessary observable invariants of a
saga-style forward-recovery class under the stated crash model, not a unique implementation or a minimum
auxiliary memory footprint. Conditional completion needs fair dispatch, settled attempts, stable inputs and an
eventual crash-free interval in which required pre-record stages, effects and records succeed. Arbitrary failures
have no elapsed-time or retry-work bound. This addition is informative; it changes no conformance obligation.
Within one invocation, induction covers release obligations through canonical records. Across invocations,
§13.7c G6 governs recomputed residual plans and can require extra catch-up releases. Post-record stages are not
resumed after a tagged package is skipped. They need their own durable replay contract for completion after a crash.

An idempotent replay result now states separate premises. Fixed source, configuration, task inputs, toolchain and
environment identities plus deterministic tasks give the same artifact bytes and digest on rebuild; plan
determinism alone does not constrain clocks, randomness, mutable networks or other scripts. A fixed
owner/package/version key bound to source and digest is installed once, adopted only after identity verification,
or rejected on mismatch. The effective immutable-key transition satisfies
`F_{K,J}(F_{K,J}(x)) = F_{K,J}(x)` when the destination
offers atomic request deduplication or the previous attempt is settled and its content verified. An in-flight
request cannot be retried from an absence snapshot alone. The create-only canonical tag likewise accepts a
matching existing identity and never rewrites a different one. Crash cases before effect, between effect and
record, and after record therefore replay the same request, verify/adopt it, or skip it, respectively. New valid
records discharge completed work into a residual plan; they do not leave the whole plan unchanged. Repeated
builds and safe requests preserve each fixed verified publication and immutable tag identity, while arbitrarily
many failures give no total-work bound. Other external effects need their own idempotency contracts.
The record set need not equal that of an all-successful first run, and post-record or untracked side effects have
no completion guarantee from this replay proof.

The plan, task graph and durable-effect arguments compose within one fixed input snapshot: the semantic plan
determines allowed work, graph edges enforce its predecessors, and verified immutable records let a later
invocation discharge completed effects from an updated record inventory. Other inputs stay fixed and the
retry invariant of §13.7c applies to convergence claims. Fair retries and eventual success of required tasks,
effects and records let G6 discharge the eligible non-held forward plan, possibly after catch-up records.
This proves record soundness and conditional discharge, not equality to a crash-free record set. Post-record
effects need their own replay contract.
Planning, compilation, scheduling and recovery retain separate time and memory accounts; this composition proves
no joint asymptotic minimum.

## 2026-10-25: Configured stages in the compiled plan

Section 13.11 now states the graph a configured stage joins. A package's stages are a function of its configuration and
of its publish target, fixed at `HEAD`: `version` and `build` always, `publish` unless the target is `none`, the other
built-in stages where configured, and the user stages its flow names. The login that runs once per space is no stage. A
stage a plan does not run stays in the graph at duration zero, so whether a configuration is accepted never depends on
the plan. An entry is a script name or an object whose `before`, `after` and `parallel` constraints each name a stage or
a list, an empty list stating nothing, and a nearer level replaces the whole entry. A level that states both `version`
and `propagate` stays refused when the configuration loads. A name of a built-in stage the package lacks is dropped, and
so is the whole entry of such a stage, so one configuration serves every target. A stage places itself only when a
`before` or `after` name survives that drop, and otherwise keeps its default place. Any other name that is no stage of
the package is refused, and so is a name of the stage that carries it.

A default edge runs into a stage that does not place itself, from the stages of the greatest rank below it, with every
user stage ranked with `tests`. The section gives the consequences as examples: `tests` stays after `build` when `build`
is constrained, `announce` stays after `publish` when `publish` is constrained, an `announce` placed after `build` gates
the publication, a stage that states only `parallel` keeps its place, and, where the package states no constraints, user
stages run beside `tests`. A stage placed after a stage that does not place itself closes a cycle with that stage's
default edges when it is or reaches one of their sources, so `tests` or a user stage placed after `publish` needs
`publish` to place itself; the section says so where it advises placing a stage after the publication. The preparing
stages precede every other stage, and the build precedes the publication. The publication then waits for every stage not
placed after it, and the record is a task of its own that follows the publication, with the stages after the publication
following the record. A package whose target is `none` is recorded after every stage but an `announce` that does not
place itself and what it reaches. A configuration that places such a package's build after that `announce` has it
recorded before it builds, and a failed build then only reports; it is acyclic only where the package has a stage ranked
with `tests` and the build reaches none of them. A lemma proves that these edges add no cycle. Section 19.1's bullet on
target `none` now says that the tag is written once the package's stages before its record have completed. That is a
patch under section 17.3, which defines one by the plan alone: it changes when a record is written and no plan. It does
change conformance for an implementation that runs a build or tests for such a package and tagged it after the manifest
write, since its tag now waits for them.

A stage's failure falls in one of three cases. A stage before the record fails the package, as a failed build does, and
a resumed run runs it again. A stage of the post-publication set starts only once the record is written, and the
next release plan does not resume it. A stage unordered with the record only reports, and it is run again only
when a run stops
before the record; the publication and record edges leave no stage of an accepted configuration in this case. A
configured stage is outside the unrecoverable set, since its effect is not declared irreversible, so a stage whose
effect cannot be repeated belongs in the publish stage or in the post-publication set. Within a package a stage relies
only on the exports of the stages that reach it, and reading any other export is a race the plan does not order. Between
packages every stage of a consumer other than `sign` and `version` counts as its build and waits for what the relation
of section 19.2a names, and a provider's record precedes the publication of every consumer that reaches it over
`publish.orderKinds`. Blocking stays section 19.3's: a consumer with no cause of its own is blocked, one with a cause of
its own proceeds, and a stage that reads a build that never happened fails at that stage for want of its input.

A configuration is realisable when every package meets three conditions, constraints that name stages of the package
other than the stage that carries them, an acyclic stage graph and no `parallel` pair the package graph orders, and the
workspace meets a fourth: the graph of packages over the edge kinds of section 13.1, `propagation.kinds` and
`publish.orderKinds`, and the build dependencies that are not `none` is acyclic. The second and third are necessary,
given the first, for an order that realises the configuration, the first and fourth are premises, and with all four the
closure of each package graph realises its configuration and the base task graph is acyclic. The fourth refuses a cycle
through a build dependency whose kind is outside the edge kinds of section 13.1, which a task graph can survive; section
19.2a's bullet on cycles now says so. A cycle over the edge kinds of section 13.1 alone is already `E200`, so that is
the only cycle the fourth condition meets. Its known cost is the test fixture of section 13.1: a fixture that depends at
runtime on the library whose tests read the fixture's build is accepted by section 13.1 and refused by an implementation
that offers configured stages, even where no flow is configured. A `parallel` constraint between `publish` and a stage
not placed after it is refused, since the publication waits for that stage, and one between `publish` and a stage placed
after it is refused too, since the publication reaches that stage. A configuration that is not realisable is refused
before any effect, whether or not the package is planned, and alike for a release, read-only planning and a command
sweep. Step 2 of the dispat algorithm compiles the package graphs with their cross-package edges once it finds the
configuration realisable, and the compiled plan's unrecoverable set holds the publications and the records.

The compiled plan's task list names `syncLock`. The revised theorem distinguishes the one-pool idealization
from the distributed resource model. Its aggregate slot lower bound uses the summed node capacity, or the
smaller sum of run-wide stage limits when every positive-duration task draws on one such limit. Each stage's own
work over its slots is another lower bound. Where records use a separate capacity and owner publications and
records are serialized, record work and each owner's work also bound makespan. The specified protocol reserves
recording capacity for a whole publication-and-record unit, so its full duration over that capacity gives a
stronger lower bound. These overlapping constraints have no general upper factor in the theorem. Its stage
budget upper bound assumes disjoint pools, no other binding capacities and zero transfer and scheduler time.
The build readiness case has two such pools. The scaling threshold applies to the aggregate slot lower-bound
term only; stage, record and owner terms may dominate, and actual task packing may leave a gap.

An implementation that gives records a capacity of their own and serializes an owner's publications and records takes a
record unit's recording capacity, then its owner lanes, in the stable order of section 27.7 where there are several, and
only then offers its publication for a slot; a record unit is a publication with its record, or a record alone. Where
record units acquire capacity and owner lanes in one order, no wait cycle forms. Two corollaries follow. Among
configurations with the
same stages, scripts, durations, cross-package edges and stages after the publication, an edge no data dependency needs
never shortens the fastest execution and can lengthen it. The fastest states as constraints the transitive reduction, on
the package's stages, of the closure of the data dependencies, required stage edges, publication and record edges,
and, without a
publish stage, the order its `announce` puts on the stages after it. Once summed node capacity reaches slot work
over span, more nodes cannot lower that aggregate term. Configured parallelism can lower the span term only when
removing an actual chain constraint, and can lower the full lower bound only if no unchanged resource term remains
as large. The cost table gains a row for checking a configured order and the ledger a line for its
adjacency.

Section 19.1's clarification aside, the normative passages are in sections 19.2a and 28.5. Section 19.2a requires an
implementation that lets a configuration add or order stages to keep the publication order and the readiness relation,
to treat a failed stage before the record as a failure of the package, and to refuse a configuration that is not
realisable before any effect. The refusal emits one diagnostic for each carrying stage and stated name against the first
condition, one for each package naming every stage on a cycle, one for each `parallel` pair the package graph relates,
counted once whichever member states it, and one for the workspace naming the packages on a cycle, under the
`execution-configuration` identifier of section 28.9. The diagnostics of the first three conditions are ordered by
package name first, as section 17.2 requires, and the workspace's comes after them. No section 16 number is allocated,
since the categories of section 28.9 are outcome classes and not allocations of new numbers, and `W194` keeps its
condition. Section 28.5 makes the command task of every stage, a user stage and `announce` included, take node capacity
and a stage budget where one applies, as a build does, with the implementation documenting which budget a stage that
section 28.2 does not name draws on. It makes a user stage whose exports a later stage reads a producer of an admitted
output set, which can be empty. It states a stage's inputs: from its own package the admitted sets of the stages that
reach it in the package graph, an output set reaching no stage its producer does not reach, and from another package the
provider's build output under `build`, the published artefact under `publish` and nothing under `none`. No grammar,
release plan or diagnostic number changes, and outside the section 19.1 bullet nothing changes for an implementation
that does not offer configured stages. For an implementation that runs neither builds nor tests, those are stages of
duration zero, so its tag still follows the manifest write.

The subsequent configured-stage implementation indexes stage and task adjacency, but a chain of `k`
output-producing stages can place `Theta(k²)` ancestor identities in task descriptors. This is auxiliary
bookkeeping beyond the explicit graph. Admitted output bytes, manifest entries and relays are charged to
their actual sizes. Weighted stage budgets retain their documented heavy-head queue rule, which may leave
slots idle and does not meet the one-pool work-conserving premise.
The implementation uses `E233` for a mixed build-order cycle after the `E200` publication and
propagation check. The publication and blocking edge selections are resolved per consumer package;
their omission uses the section 14 defaults, while an explicit empty list selects no edges.

The implemented base graph proof does not cover plan-specific provider outcome waits. The executor now adds those
waits only where the selected release needs them: blocking providers before the record, pending causes for a
consumer without an independent cause, and changed update providers before a version frame that reads selected
provider versions. It checks the full task graph for `E233` before dispatch. Pass-through nodes retain waits across
unreleasing providers without materialising every provider-consumer pair. Cyclic unreleasing components with no
changed provider do not create a task cycle. A placed `flow.publish` object also keeps a commandless publication
boundary and its constraints; this implements script-configured flow placement, not the full target selection model
of section 13.10a.

The distributed stage implementation captures a source baseline before the first task. Before preparing a package,
it replaces that package's declared output roots with their pinned source contents, then freezes those roots after
native preparation. This gives an idempotent preparation write the same provenance as a new write, while stale ignored
files do not become graph inputs. Each placed producer task starts from that baseline plus only its admitted
predecessor output sets. Local producers use private materialisations, and worker stages remap paths
between the task checkout and the canonical package root. Input snapshot scans, output manifests and transfers are
charged by their actual entries and bytes; this engine does not inherit a graph-only linear runtime bound.

At the time of that design, before the configured-stage implementation, the engine ran a fixed stage chain. A
`flow` entry is a list of script names, and an unknown `flow` key is refused. A package's stages run in the fixed chain
`sign`, `version`, `syncLock`, `build`, `tests` and `publish`, each where present, and `build` and `publish` run for
every releasing package. Provider waits attach to a package's first task, so a consumer whose first task is `sign` or
`version` waits longer than section 19.2a requires. The engine has no publish target of its own: a package with nothing
to publish still runs a publish task, which runs no publish script of its own but passes the space's login gate where a
login is configured. Where tags are written as each package publishes, the package is recorded in that task's tail after
its build and tests, and `announce` runs inside the publish task after the record, so a consumer waits through it. With
a release commit or a composed workspace the tail writes the release recorders and runs `announce`, and the tag is
written when the run finalizes, after every package. A provider that failed at any stage, or was skipped, blocks a
consumer with no cause of its own, and blocks one with a cause of its own too where the provider's space makes its
relation blocking.

## 2026-10-25: Publication receipts and verified adoption in the current engine

The current single-history release path pushes one per-package publication receipt before optional recorders or
dependent publication. In tag-only mode it then creates and pushes the tag; in release-commit mode finalization pushes
the branch and required release tags and deletes their receipts in one atomic remote update, with optional aliases
following separately. A local prepared marker binds same-checkout retry to the receipt object and exact tag target.
Before that marker is written, a stopped run with a later local release commit records the receipt's original target
and replans; it does not infer that the later commit is a publication record. A refused atomic update leaves remote
receipts in place, and a lost reply is checked against the remote branch, tags and receipt refs. A required record
failure leaves the package published with an incomplete record and blocks its dependents.

An ambiguous publication without a receipt is adopted only after an explicitly configured verify script or npm
`dist.integrity` proves that the destination holds the built artefact; a different or unverified identity is refused
with `E198`. A same-head receipt retry requires the rebuilt pre-publish identity to match and restores an exported
package commit target from the receipt. These are scoped single-history release capabilities. Arbitrary shell
publish commands and post-record tasks do not acquire general exactly-once or crash-safe behavior from them.

## 2026-10-25: Optional WolframScript checks for the task-time theorem

The optional `verify-math.wls` checks the algebra in §13.11, exhaustively evaluates 9,826 small
duration/slot/priority schedules on all 75 topologically numbered DAGs with one to four vertices, and
compares the chain-window scan formulas with measured `AuthorScans/op` counts for 64, 128 and 256 packages.
Its finite enumeration is a computational check of the written proof, not a proof for arbitrary DAGs or a
claim of unique or globally optimal scheduling. The regular test suite does not require WolframScript.

## 2026-10-26: Canonical test stage name

The optional release gate appeared as `tests` in the published `services/dispat/v1.11.0-rc.7` prerelease. The
configured-stage implementation names that built-in stage `test`, with `flow.test`, `flow.beforeTest` and
`flow.postTest`, and uses `test` in graph constraints, task names and `DISPAT_STAGE`. The old prerelease stage
spelling and hooks are refused at configuration load with migration guidance, so `flow.tests` cannot silently
become a user stage. Stable 1.10.0 exposed `scripts.tests` and `dispat run tests` as an ordinary script name;
those remain valid. User-defined stage names are recommended verbs such as `scan`, `lint` and `deploy`, without
an English-language validity check. The 2026-10-25 entries above retain the stage names used by those designs.

## 2026-10-26: Centralized publication in distributed runs

One orchestrator fixes each release plan, owns its lock set, admits worker results and performs the publish stage,
native release Git writes and record finalization. Workers verify assigned plan and snapshot identities, execute
eligible build, test and user stages, and return outputs; they do not replan or receive publication authority.
`runOnly: [worker, orchestrator]` delegates build-side work. Scalar `runOnly: worker` and any pair placing publish on a
worker are refused with `E225`; current workers also refuse signed legacy publish assignments before claim. Existing
mailbox refs remain coordination data rather than release records.

This changes the earlier worker-publisher design recorded above. The worker Ready/Go gate, worker publication
authorization, `E228` outcome and publisher-specific retained-lock path are not active release behavior. An
orchestrator's local publish command can still fail after a destination accepted an artifact. A command error does not
retain the lock or prove absence at the destination; verified adoption or a demonstrably safe repeatable publisher is
needed before retry under §19.4. Opaque publishers without that evidence require operator reconciliation.

## 2026-10-26: Upfront task reservations and fixed worker dispatch slots

The distributed Git mailbox protocol now uses signed, node-neutral task reservations. After preflight and task-graph
compilation, the orchestrator prepares every allowed attempt of each worker-eligible logical task and initializes a
fixed set of notice slots for each worker before starting a package frame. Per-worker slot count is the smaller of
reported capacity and tasks eligible on that worker. Bounded atomic batches must all settle. A refused later batch
cleans earlier refs and starts no package frame. Endpoint aliases receive the same prepared reservation object ID.

The orchestrator still chooses a compatible worker when a task becomes ready. One atomic ref update activates that
task's reserved attempt and one slot notice. Workers poll only their own notice and probe refs, verify the signed
assignment and exact source and predecessor result carrier parents, then execute without replanning. Source and
result objects travel as assignment parents rather than through runtime snapshot or relay refs. Local preparation,
version, signing and publication remain on the orchestrator and need no reserved task branch. The earlier
node-addressed task and snapshot/relay branch scheme described in the 2026-10-25 entries is historical.

Let `E_t` be the distinct physical mailbox endpoints carrying task `t`, `A = sum_t |E_t|`, and worker `i` have
reported capacity `c_i` and `Q_i` eligible tasks. With three allowed attempts, this protocol initializes
`3A + sum_i min(c_i, Q_i)` physical task and slot refs. On one shared mailbox, `A = Q` for `Q` eligible logical tasks.
Different URLs for the same physical endpoint address the same refs and reuse exact prepared object IDs. This count
excludes preflight probes, native release refs and Git objects; it does not establish a universal lower bound on
scheduling time, memory or transport. Makespan depends on capacity, dependencies, task durations and transport costs.

## 2026-10-26: Scoped node-player execution game

Section 13.11 now casts the ideal fixed-DAG earliest-start theorem as a game with the orchestrator and each worker
as separate players sharing task-makespan payoff. Under one online placement policy that sustains every immediate
start, zero coordination costs and hidden independently variable durations, all immediate starts attain the span
lower bound and form a pure Nash equilibrium by direct pathwise inequalities. Treating durations as an optional
adversarial environment gives a zero-regret saddle. The proof does not invoke a finite-game existence theorem.
Universal exactness determines observable online start times, not a unique program or equilibrium: the section
gives an inefficient weak equilibrium with two pinned workers. Binding capacity, transport, release effects and
recovery remain outside this ideal game and keep their separate bounds.

## 2026-10-26: Three specified distribution modes before their implementation

The revised §28 specifies `compilation`, `interpretation` and `hybrid` over one pinned semantic plan and task graph.
The first node is the orchestrator for one run and can execute eligible ordinary work. Other nodes are
choreographers. Only the orchestrator may perform engine-managed Git pushes, publication and native recording.
Compilation lets it select and assign ready work. Interpretation has every participating node derive the plan and
indexed graph from the same pinned inputs and propose eligible ready work; the first node verifies and persists
claims without selecting a different peer task. Hybrid compiles nonpush command placement and interprets
first-node effect decisions, including publication and records. The partitions exchange exact accepted outcomes
in both directions.
The three policies change selection and placement, not the semantic plan or release authority.

This is a specification milestone, not an implementation or performance claim. The RC.9 candidate retains
the earlier compiled worker Git-mailbox protocol described above; it does not conform to revised §28.
The isolated RC.10 implementation is unfinished; `compilation` and `interpretation` are its targets.
`hybrid` is a later RC.11 target. The public name
changes (`dispat choreographer`, `execution.choreographers`, `runOnly: choreographer`) and first-only coordination
pushes take effect only in an implementation that passes the revised §28 conformance vectors. Earlier entries keep
the names and behavior of the designs they record. Neither repeated planning on interpretation nodes nor the
mode label changes §13.11's phase-specific lower bounds into a global time, memory or communication minimum.

## 2026-10-26: Scope and lineage of dispat theory

Section 13.11 now names dispat theory as the CCME combination of deterministic semantic planning, one pinned
finite task graph, conditional parallel task-time bounds, and durable recovery of external effects. It covers
single-package repositories, monorepos, control-and-source repositories and linked families without treating
their different discovery, history and transport costs as one constant. The graph remains finite in compilation,
interpretation and hybrid mode. Hybrid specializes known nonpush command paths and evaluates first-only external
outcomes under pinned rules at runtime; it is not discovery of an unbounded new graph or a novel claim to
hybrid compilation. The revised text cites the primary Kahn, Graham, Lamport, Garcia-Molina and Salem,
partial-evaluation, and Blumofe and Leiserson sources for the relevant prior methods and limits.
It also contrasts Lee and Messerschmitt's statically scheduled synchronous dataflow with runtime ready-task
claims, and Murthy, Bhattacharyya and Lee's graph-specific buffer optimum with this executor's distinct
auxiliary-state question.

The clarification separates four kinds of uniqueness. Fixed valid inputs and policy have one semantic plan;
a deterministic total decision rule plus fixed task outputs and external observations has one canonical trace;
unlimited compatible capacity has one
componentwise earliest-start vector; and neither fact yields a unique program or a unique makespan-optimal
finite-capacity schedule. The exact span result now has both an event induction and a path-constraint proof.
Finite one-pool list scheduling retains only its conditional factor and asymptotic order. Recovery has two
necessity arguments, post-crash indistinguishability and delayed in-flight requests, with separate conditional
progress premises. Classic compensating sagas and CCME forward recovery are related but have different
guarantees. No rare-case exception can make the constructed counterexamples disappear.

## 2026-10-26: Elastic choreographer admission in all three modes

Section 28 now requires a signed, replayable late-join path in compilation, interpretation and hybrid mode.
An initially absent but authorized node can add capacity after a run starts. Its membership receipt changes
only future eligibility and available capacity; it cannot revise the pinned history, semantic plan or finite
graph, and no joining node gains engine-managed Git-push authority. Under the revised specification,
compilation and hybrid nodes pick
eligible ready work from complete node-neutral descriptors initialized before execution; interpretation
first recomputes the pinned semantic plan and graph. In every mode the first node validates and persists exact
claims without substituting a different task or node. The initial roster may contain only the first node if
the authenticated return listener and admission policy are ready.
Every executable task, including first-only native publication and recording, has its canonical task ref
initialized before effects; virtual gates retain graph identities without commands. A signed complete-graph
carrier closes the initialization batches before joins and claims. Claim, refusal, package settlement and
terminal events let a cold node rebuild its indexed frontier without per-poll ref scans.
An absent configured node is validated when it joins; a previously unnamed node additionally needs a
run-pinned enrollment trust policy. A signed epoch, exact request identity, bounded slot initialization,
physical capacity authority and terminal proof protect against duplicate joins and displaced claims.
The specification adds conformance vectors for each mode, lost replies, invalid admission, drain and restart.

The earlier central-assignment account in the 2026-10-26 modes entry records its draft milestone; this later
clarification supersedes that selection rule for the current §28 compilation and hybrid contracts. The
fixed-capacity makespan theorem does not cover online membership changes. This is an ordered-view
design related to dynamic process membership, not an assertion that dispat implements virtual synchrony or
has an optimal online scheduler. At this date the implementation has not demonstrated the new late-join
vectors; no RC.9 or RC.10 conformance claim follows from publishing this text.
The dated branchless local-outcome and central-offer implementation paths need migration before they satisfy
this revised contract.

## 2026-10-26: Hybrid distribution-mode name

The `hybrid` distribution mode replaces the earlier `mixed` name. Its task placement, authority and
outcome-gate rules are unchanged. The CLI value is `--distribution-mode=hybrid`.

## 2026-10-26: Horizontal scaling with transport costs

Section 13.11 distinguishes the work/span lower-bound crossover `Wk / Lk` from an exact saturation point.
Under ideal one-pool assumptions, poset width is a sufficient slot count for earliest-start execution at
`Lk / v`. For a fixed placement, precedence edges with communication delay give a transport-augmented path
lower bound; mandatory bytes on one shared bottleneck give a separate rate bound. The bounds are combined by
maximum because their delays can overlap. An exact finite-task example includes serialized, mandatory control
transfer to every added machine before task execution. Once all independent tasks fit in one batch, each added
machine strictly raises end-to-end makespan by its transfer cost. Optional idle machines with no cost retain the old
placement and cannot worsen the optimum. The example supplies no universal machine-count threshold for the
distributed executor or for its compilation, interpretation and hybrid modes.
The same clause notes that vertical scaling has finite per-machine capacity and workload-dependent task gains;
unaccelerated serial work, memory waits and I/O waits still contribute to a critical path.

## 2026-10-26: Zero-time readiness and uncertain publication

Section 13.11's one-pool and disjoint-pool list bounds require immediate completion of ready zero-duration
tasks and their zero-time closure. Delaying a slot-free relay could violate those bounds despite work
conservation on positive-duration slots. The canonical trace condition also fixes the complete initial
execution state and full ordered external input and event stream, including crash, restart and recovery
observations; deterministic scripts alone do not fix those events. Section 19.4 treats
an absent or unanswered destination query as a run failure, without treating it as a fence for an in-flight
publication. Retry requires settled or fenced prior attempts or stable-key destination deduplication.

## 2026-10-26: Operational cancellation is asynchronous

Section 13.11's zero-time scheduling premises remain an ideal abstraction. Section 28 now distinguishes
durable cancel intent from verified terminal cancellation: an accepted command can still start, write local
output or leave transport and external effects in flight after the request. Signed identities, epochs and
event order establish causality without synchronized wall clocks; timeouts do not prove quiescence. Late
evidence is reconciled, capacity stays charged while execution remains possible, and relevant effects retain
release exclusion until settled or fenced; stable-key deduplication permits only an exact-request retry while
the old outcome remains pending. Operational cancellation neither rolls back
effects nor means the `cancel` commit unit of §10. Section 28.7 measures elapsed intervals on one monotonic
clock, with explicit uncertainty needed for cross-node timestamp comparisons. Conformance vectors cover the
late start, late result, delayed upload and clock-skew races.

## 2026-10-26: Known and hidden task durations in the theorem

The fixed finite task graph is vertex-weighted by nonnegative realized durations; unit weights are one case.
Exact durations known before selection and durations learned only at completion are two information models
for the same graph. The work/span lower bounds, list-scheduling guarantees and ideal earliest-start optimum
hold pathwise for either model under their stated resource premises. Known weights can guide finite-capacity
priorities without making the stated list guarantee an exact optimum or a unique algorithm. The online
universal-start and node-player game claims retain their hidden-duration premises; estimates are not exact
weights, and placement-dependent transfer delays retain their separate model.

## 2026-10-27: Interpretation and hybrid semantic simulation

Section 13.11 now compares interpretation replicas at one exact accepted event prefix and compares modes
through a mapping of typed graphs, semantic events and authority state. Mode-specific digests, refs and OIDs
need not match. An event-prefix induction gives interpretation the same abstract readiness and eligibility;
a graph-order induction gives hybrid corresponding gates when compiled descriptors receive exact signed
inputs and interpreted effects retain first-node authority. Cross-partition dependencies may alternate along
a chain. The argument compares semantic states, not wall-clock traces or external effect outcomes without
matching destination observations, and preserves the existing recovery premises.
A strategy and payoff preserving bijection suffices to transfer an ideal-game Nash profile between modes.

The cost account counts full independent interpretation initializations, including late joins and restarts,
separately from simultaneous graph replicas. It charges planning, graph construction, indexed replay,
retained graph state, auxiliary counters, payloads and durable evidence to their respective phases.
Weighted task-time bounds remain pathwise and conditional on resources; the argument establishes no fastest
distribution mode or joint memory minimum. The mode-specific §28 runtime contract is unchanged.

## 2026-10-27: Complexity scope of the task-graph theorem

Section 13.11 now distinguishes the input bit length used by `P` and `NP` from the size, work and span of
an already supplied task DAG. Uniform effective construction, terminating tasks and output extraction yield
a serial algorithm, whereas graph existence or a unique answer alone does not. The illustrated brute-force
SAT graph gets short ideal span by constructing exponentially many tasks and using exponentially many slots;
an opaque solver task instead leaves its effective solving cost inside its duration. These are costs of that
construction, not lower bounds for every SAT algorithm. A uniform polynomial-size and polynomial-cost
task-graph family correctly deciding SAT would imply `P = NP` by serial simulation, but the theorem supplies
no such family and does not prove strict `P` versus `NP` separation.
No strict solving-versus-verification cost gap is established. Saga recovery addresses external effects and
crashes, not pure decision computation or the P-versus-NP question.
Parity supplies a direct equal-cost example in a fresh exact bit-query model without a cached result:
solving and checking an untrusted proposed bit both need `Theta(n)` input queries. The slot-work pigeonhole
bound charges a chosen DAG, not all algorithms.
For an exact deterministic function output, rerunning a solver and comparing a candidate within a charged
output bound gives a checker with no greater asymptotic cost than that solver. This allows equality and
does not extend to arbitrary search witnesses or settle `P` versus `NP`.
Known graph structure may coexist with hidden durations or outcomes; new runtime vertices or edges require a
new pinned plan and charge discovery work. A distinguishing execution run is necessary only if no other
permitted observation separates cases that demand different correct next actions.
The ideal earliest-start bound is attained without prior duration knowledge; profiling is not universally
necessary or beneficial, and known weights do not make the finite-resource list bound exact.
An additional informative online-discovery comparison uses three known unit roots, two slots and one
hidden unit child. Every deterministic online policy has one fixed instance taking at least 3 while an
offline schedule takes 2. A finite parent-revealed forest with unlimited slots instead attains its realized
span by immediate dispatch, provided each completion discloses all children. Neither example changes the
fixed-graph contract of a CCME run.

## 2026-10-27: Cyclic release intent and once-per-task execution

Section 13.11 extends intent determinacy to finite cyclic package relation graphs with frozen inputs and
the default range policy. Unit-local breadth-first propagation terminates with its source-seeded visited
set; it never creates new units from propagated changes. Channel resolution precedes bump aggregation and
version computation, so the resulting intent is determined without a topological package order. Each final
intent is emitted after all contributions, not on first discovery. Traversal work remains per unit and axis,
with provenance and other planning costs charged separately. Same-run range feedback needs its own proof.
The repository input-set equations have a unique least solution computed once per strongly connected
component; this does not claim uniqueness for arbitrary fixed-point equations or execute package tasks.

The execution extension distinguishes cyclic descriptive references from effective same-run prerequisites.
Initialized pinned inputs can make the effective graph acyclic, allowing each terminating task to execute
once in a failure-free run with the existing weighted bounds. Declared previous-epoch feedback permits
once per epoch, not a same-run fixed point. A true completion-before-start cycle has no first enabled task,
even if durations are zero. Predetermined versions likewise do not make partially published cyclic registry
references safe. An atomic component publication requires feasible preparation and a real destination
visibility/finalization primitive; SCC contraction supplies neither. These theoretical extensions preserve
the current E200/E233 checks, actual task-graph acyclicity and external-effect recovery rules.

## 2026-10-27: Undirected conflicts and minimum completion time

Section 13.11 now separates the bidirectional representation of an undirected relation from two mandatory
execution prerequisites. Under explicit either-order conflict semantics, every finite loopless graph has
a schedule running each enabled task once, with any fixed hard prerequisites retained in a separate DAG.
For positive known rational durations and identical slots, a finite enumeration of task orders and slot
assignments constructs an attained global minimum makespan. Each candidate is an augmented DAG whose
earliest-start schedule respects both the conflicts and the slots. Any feasible schedule induces a candidate
that finishes no later, proving completeness of the search. A fixed tie rule selects one canonical optimizer;
the optimal order is not inherently unique. Planning alternatives does not execute the underlying tasks.

The theorem charges the potentially factorial/exponential search and exact arithmetic separately from
task execution. It does not establish an efficient optimizer, an optimal order with hidden durations, or
execution of true bidirectional hard dependencies. Zero-duration event semantics, recovery and atomic
publication retain their separate premises, and runtime cycle rejection is unchanged.

## 2026-10-27: Minimum critical path across execution DAGs

The undirected scheduling theorem now states its equivalent min-max form: choose the admissible spanning
execution DAG with the least longest weighted path. This is not shortest-path routing through one graph.
Every candidate retains every task and hard prerequisite, selects a direction for each conflict and adds
slot-order edges. Only the conflict orientation is necessarily a subgraph of the bidirectional relation;
the complete execution DAG can contain additional constraints. Task identities and determined release
intent stay fixed, normal plan validation is still required, and shared path membership never means
executing a task more than once.

## 2026-10-27: Word operations and useful parallel capacity

Section 13.11 applies the work/span bounds to a fixed finite DAG of unit-cost word operations inside a task.
Word width, stored words and concurrent operation slots have distinct meanings. Extra operation slots cannot
shorten an unchanged sequential chain, while wider words or different instructions can change the work and
span of a multiword computation. The model tick is not a universal physical CPU cycle; real instruction,
memory and communication costs remain explicit, and nested parallelism must share actual resources.

The ideal optimum is nonincreasing in optional free capacity and reaches its span by the poset-width bound.
A least saturating slot count therefore exists, but all larger counts tie for that ideal completion time.
An actual best resource configuration is relative to a stated feasible set and elapsed-time cost model;
mandatory overhead or changed resource behavior can make excess capacity slower. No unique hardware optimum,
one-word-per-clock physical speed limit or lower bound across all algorithms is claimed. Runtime semantics,
release behavior and the existing mathematical check script are unchanged.

## 2026-10-27: Joint device and compiler comparison for the same task

Section 13.11 defines a joint design by its algorithm, compiler, instruction and word semantics, processor,
memory and scheduling policy, all solving the same task with the same required outputs, accuracy and effects.
A finite nonempty feasible design set has an attained minimum time under a declared resource-vector budget.
A positive-weight resource tie rule then selects a Pareto-undominated design: no competing design in that
class is no slower and uses no more of any resource, with a strict improvement somewhere. This distinguishes
minimum time under a budget from minimum resource use, unique architecture and per-instance superiority.

Changing the compiler or architecture can change the operation DAG and costs, so a bound for one fixed DAG
does not certify superiority over every design. Such a claim requires a bound covering the entire admissible
class and an attaining design, or an exact complete finite comparison. Experimental comparisons pin the same
task and initial information, charge shared resources and preparation consistently, disclose configuration,
and repeat measurements with uncertainty. They can identify the best tested designs or refute an optimality
claim, but do not exclude every untested device. No new hardware experiment or implementation is claimed.

## 2026-10-27: Physical-clock limits and observer event histories

Section 13.11 separates exact physical-clock knowledge from causal order and deterministic replay. With
unknown initial offsets and unconstrained message-delay asymmetry, shifting one node's finite execution
and compensating its offset preserves all local transcripts while changing its relative physical time.
Thus message observations alone cannot guarantee exact synchronization in that model. Approximate
synchronization remains possible with stated timing bounds or external time information.

One durable, fenced observer can order verified accepted transitions and pass their authenticated history
to peers. Replay induction gives equal coordination state at equal prefixes without comparing physical
clocks. Arrival order need not preserve remote occurrence or causal order; prerequisite evidence must gate
the transitions that depend on it. Late reports do not rewrite the accepted history, and a signed report
does not by itself prove an external effect. Retention, delivery, recovery and authority continuity remain
explicit assumptions. Local elapsed measurements and remote runtime are distinct, and timeout alone proves
neither quiescence nor exactly-once effects. Existing §28 signed-root replay, deadlines, wire fields and
fencing rules are unchanged. This is a scoped theoretical clarification, not a new runtime implementation
or clock-synchronization experiment.

## 2026-10-28: Classical minimum-edge bound by induction

Section 27.11 records the established theorem that a connected simple undirected graph on `n >= 1` vertices
needs at least `n - 1` edges, with equality exactly for trees, and cites a standard textbook treatment.
A strong-induction proof accounts for every component left after deleting a vertex; separate leaf-based
inductions establish attainability and the edge count of every tree. The result explains the existing
`Q - 1` fleet-link count. A two-sided link counts once even when represented by two directed arcs.
Minimum link count does not establish a unique topology, least latency or resilience. No new mathematical
priority, runtime behavior, implementation or experiment is claimed.

## 2026-10-28: Minimal topology requires a chain

Section 27.11 now defines `compute --topology minimal` as a spanning path over the known enabled fleet,
preserving all existing links. This replaces the previous centre-joining rule: joining component centres
can reduce hop diameter, but it does not ensure a chain. `--topology star` remains the explicit entry-hub shape. These are supported canonical
choices, not the only mathematical trees. The classical `Q - 1` minimum-edge theorem still applies to
both; a complete path has maximum degree two and diameter `Q - 1`, while a star has diameter two for
`Q >= 3`. Neither shape is asserted to minimize physical latency or failure risk.

For a known linear forest, joining free endpoints reduces its component count one at a time and yields
a path after `k - 1` joins. An existing cycle or degree-three branch cannot be repaired by adding links
while preserving existing edges. A preview proposes at most one new join per round; in minimal mode,
`--write` initializes missing checkouts, applies a writable join, recomposes, and checks the newly visible
fleet before the next join. Further roster work is listed for another safe configuration edit; `--write`
reports incomplete repair while suggestions remain. Interactive mode displays newly discovered work but
requires fresh explicit acceptance. Missing access or an undiscovered branch limits what can be certified. Per-round graph work is linear in the
known vertices and links, with identity ordering and repeated Git repair rounds charged separately.
Both topology modes defer a new forward link until its owner roster names the peer, so composition can
recognize it. Missing URLs, unresolved checkout initialization, and withheld reverse declarations leave
`--write` incomplete with a nonzero result and staged edits retained for review.
This entry describes the specification choice; it claims no new version, hold, publication or measured
performance result.

## 2026-10-28: Information acquisition remains necessary for compiled plans

Section 13.11 separates semantic discovery and compilation from acquiring and validating an existing
representation. An indistinguishability argument requires enough information before a decision when
otherwise compatible inputs require disjoint correct decisions. Scoped record-query, byte-inspection
and explicit-materialization bounds state their access units and exclude uncharged trusted summaries.
They do not require every program byte or the entire graph to be loaded before any execution: demand
loading, certified subsets, retained state and overlapping acquisition have their stated premises.
Preprocessing and reuse move or amortize costs rather than implying repeated semantic discovery at
every node. Fresh necessary acquisition takes positive time under a positive-latency model; improvements
can minimize its cost within that model, while retained information can eliminate additional discovery
in a later invocation. The dispat example distinguishes CLI `compute` configuration repair from semantic planning
and runtime task-graph compilation, and preserves every mode's pinned-input and authority obligations.
This is an informative theorem clarification, with no new runtime behavior, experiment or publication.

## 2026-10-28: Two-phase discovery and execution time

Section 13.11 adds the explicit barrier case `T = max_i d_i + E`: required acquisition starts no earlier
than the measured origin, `d_i` are actual completion times, and execution waits for their join.
The post-join interval `E` includes dispatch wait. Positive acquisition and execution work imply positive
phase times under the stated latency model. Actual acquisition completion times include contention;
overlap instead requires the combined precedence/resource model. Shared costs, joint resource optimization
and worst-case maxima retain their separate accounting. This does not turn skipped tasks, retained
information or virtual gates into mandatory positive-time phases, and changes no runtime behavior.

## 2026-10-28: Reuse frequency and compilation break-even

Section 13.11 states a conditional amortization result for interpretation and compilation of the same
semantic workload. Preparation plus per-use costs yields an exact break-even inequality by subtraction;
constant positive per-use savings give the least reuse count that repays extra preparation. Infrequent
use can favor lower setup cost and frequent use can favor reusable compiled work, but neither follows
from frequency alone. The objective minimizes total cost, not discovery time in isolation or its maximum.
Loading, validity checks, cache invalidation, changed inputs and resource budgets remain charged.
The text distinguishes a sequential average from overlapping wall-clock execution, and a compiled graph
from an optimal finite-resource schedule. An illustrative numerical example is not a benchmark.
Existing tiered compilation supplies context; no new adaptive runtime policy is claimed. CCME run
identity, residual planning and irreversible-effect authority still prevent blindly replaying a prior plan.
The practical rule measures and compares the full discovery-and-execution account on the same task and
resources, with preparation, reuse, cache state and measurement variability disclosed. Such measurements
establish improvements among tested candidates under the stated conditions rather than a global optimum.

## 2026-10-28: Classical foundations for staging and amortization

Section 13.11 now cites Tarjan's amortized-analysis framework, Jones, Gomard and Sestoft's specialization
semantics and Futamura's first projection, and Lotker, Patt-Shamir and Rawitz's two-option ski-rental
model. The references support different claims: cost accounting, semantic preservation across stages,
and paying an upfront switching cost for a smaller recurring rate. They do not imply that either
discovery or execution time should be maximized, or that compilation finds a universally optimal DAG.
The adaptive switch cost is distinguished from the difference between two upfront setup costs.
The compiled average `C_C/N + L + E` approaches `L + E`; execution dominates only when recurring overhead
and amortized preparation are small relative to execution. A stated epsilon
bound makes the limit precise. The amendment adds no runtime feature or benchmark and preserves the
existing invalidation, input identity, authority and effect-recovery obligations.

## 2026-10-28: Strictly diminishing average cost from valid reuse

Section 13.11 proves that, for one fixed positive preparation cost and constant recurring cost,
each additional valid reuse decreases the sequential average by `C/[N(N+1)]`. Direct subtraction
proves positivity; the ratio `N/(N+2)` and an epsilon bound prove strictly diminishing gains tending
to zero. The original compilation cost and next-invocation latency remain unchanged. Zero setup
cost, invalidation, additional optimization work and varying recurring costs retain their separate
accounting. The exact average-cost gap need not be visible at finite measurement resolution.
This is a mathematical clarification with no new runtime feature or release-authority behavior.

## 2026-10-28: Discovery-plus-execution critical-path notation

Section 13.11 gives `T = max(D + E)` an explicit path domain: the longest path sum of discovery/acquisition
and remaining execution/overhead costs in a fixed finite timed DAG with feasible earliest starts.
A topological induction proves the equality. Required resource ordering and delays stay in the model;
overlapping activities use separate vertices. Unmodeled constraints leave a lower bound, and selecting
an optimal admissible plan retains the earlier outer minimum. The notation preserves every task and
does not claim globally optimal scheduling or a new runtime behavior.

## 2026-10-28: Worker generation and distributed termination

Section 13.11 adds a separate dynamic-work model in which authorized workers can create workers or
delegate work. A finite root set, finite branching and strictly decreasing natural ranks imply a finite
activation forest by induction. Fair, deadlock-free progress and finite activation lifecycles after
child settlement are separate premises; finite per-hop work alone permits endless forwarding.
Completion requires empty local queues, passive workers and no pending
messages, callbacks, provisioning or uncertain operations that can create more work; locally idle
workers alone do not establish it. A nonempty execution needs at least one compatible node, but no
processor must remain continuously busy while work is waiting or in transit. The cited Dijkstra–Scholten
termination detector provides classical context, not a guarantee that arbitrary recursive spawning ends.
Worker joins still preserve a CCME run's pinned task graph; new semantic tasks need a new plan. The
extension changes no runtime behavior, publication authority, hardware capacity or exactly-once guarantee.

## 2026-10-28: Planned departures, crash recovery and permanent cessation

Section 13.11 distinguishes a planned node shutdown from an unexpected crash and separates both from
the outcome of the computation. A safe departure settles or durably hands off obligations; another
authorized node may recover interrupted work only with adequate state, capabilities and safe effect
handling. A transition induction proves that an empty set of available work/recovery actors is absorbing
when every work or restoration step requires a surviving actor and no independent restart, external
intervention or autonomous late effect is possible. Permanent cessation can leave unfinished work and
therefore does not establish settled termination or success. Supervisors, reboot timers, pending
provisioning and later operator recovery are explicit counterexamples to the unconditional last-worker
claim. A finite silence interval cannot distinguish a crash from a delayed live node in an asynchronous
model. Failure-detector and crash-recovery literature provides context; no failover implementation,
universal liveness guarantee, replay permission or new release authority is claimed.

## 2026-10-28: Shared candidates, parallel checks and bounded reward games

Section 13.11 proves the fork-join verification identity: after producing one identified candidate,
independent checks on adequate compatible resources finish in the maximum of their branch times.
Preparation, distribution, aggregation and constrained resources remain charged. Acceptance requires
a sound correctness contract; the result neither resolves P versus NP nor promises physical exactly-once
execution or a universal solve-versus-check gap.
The section also distinguishes integer game rewards from elapsed-time improvements. A bounded global
integer potential and finitely bounded non-progress ticks imply finite ticking; strict unilateral
improvement with a complete finite stopping search ends at a pure Nash equilibrium. Actual completion
still requires settled obligations, and a no-tick profile is an equilibrium only when no unilateral
deviation pays. Arbitrary positive rewards, zero-reward loops and diminishing positive real gains do
not establish termination. Monderer and Shapley's potential-game result supplies classical context.
This is an informative proof extension, with no reward system, optimizer or runtime behavior change.

## 2026-10-28: Symmetric graph encoding and tree composition

Sections 13.11 and 27.11 prove the canonical correspondence between a fixed labeled simple loopless
undirected graph and the symmetric digraph obtained by replacing every edge with its two opposite arcs.
Properties transfer through the explicit inverse map; directed acyclicity does not transfer, since
each represented edge forms a directed two-cycle. The text distinguishes this structural encoding
from runtime prerequisites, effect authority, drawings and storage conventions.
Every finite tree can be assembled from child-stars or successive leaf attachments, but a property
known for stars and chains extends to all trees only with a suitable composition proof. Leaf-attachment
closure supplies the induction; two three-leaf stars glued at one leaf give a counterexample to
unrestricted transfer. The edge-count identity composes, whereas arbitrary degree, timing or runtime
claims need separate premises. No topology algorithm, minimal-chain requirement or runtime behavior changes.

## 2026-10-28: Two-node durable completion handoff

Section 13.11 specifies an informative planned-completion policy with two distinct verifying nodes
available until a complete persistent completion record is safely handed off and acknowledged. The
writer persists the record and runs every required check; the reader loads that exact committed record
and independently reruns every check. Ordered-stage induction proves the conditional handoff safety
claim, with storage durability, complete obligation accounting, sound checks and existing authority as
explicit premises. Successful finite storage/communication, accepting finite checks and fair service give
successful progress. Verification attestations and the handoff receipt separately bind the immutable payload.
The two-node condition ends at handoff, as explicitly clarified; it is neither a universal minimum for
termination nor a crash-tolerance or expected-time theorem. One surviving node may subsequently provision
more nodes under its authority and resource contract, as separately accounted activity that does not
reopen the completed epoch. Parallel checking does not remove persistence/read barriers or guarantee
independent errors. Chandy–Lamport snapshot and Pillai et al. crash-consistency references distinguish
global-state and storage obligations. This adds no runtime replication, provisioning or release authority.

## 2026-10-28: Processes, threads and scaling of a common task model

Section 13.11 treats process-executed and thread-executed work as the same kind of abstract task, while
preserving their different memory, resource and failure semantics. A task/slot correspondence that preserves
all dependencies, costs and resource constraints maps feasible schedules in both directions without changing
makespan. Sequential paths and parallel work therefore obey the same conditional bounds in either model.
Internally parallel processes require an explicit subgraph or their actual resource demand; process,
thread and core counts cannot be multiplied as independent capacity. Hardware scaling is orthogonal:
processes can use vertical multicore capacity, and multiple hosts can each run threaded processes. Explicit
examples separate local capacity, remote capacity and mandatory setup, so neither process-horizontal nor
thread-vertical placement is universally best. Platform documentation supplies mechanism examples, not a
benchmark or optimality theorem. The clarification adds no runtime executor or deployment behavior and does
not substitute two execution containers for the distinct-node and authority premises of durable handoff.

## 2026-10-28: Task and artifact definitions with per-artifact continuation gates

The terminology and section 13.11 define a task activation represented by a process, thread or composite
process grouping threads, and an artifact as identified task output with the content and metadata needed
by consumers. Internal parallelism and resource demands remain explicit. The two-node policy covers every artifact used to continue computation, including intermediate outputs.
Each immutable artifact version therefore requires durable writer commit and checks, independent readback
and all checks on a distinct node, and an authorized durable acknowledgment before dependent continuation.
Consumers wait for every required input and materialize exact admitted versions atomically. Topological
induction establishes checked continuation under soundness, integrity, completeness, storage and authority
premises; it does not assert global completion or arbitrary task correctness. Changed artifacts and scope
require new gates; one surviving node can continue after handoff, but the next artifact synchronization
again requires two nodes. Final completion separately accounts for all global obligations. The policy is
informative and does not change the current single-node runtime contract or implement replication.

## 2026-10-28: Distributed-system entities and productive finite-task streams

Tasks represent process/thread work, artifacts carry input/output data, and nodes run tasks and pipeline
artifacts. Section 13.11 makes node identity, capacity, authority and failure
boundaries explicit, including the distinction between an OS environment and hardware capacity. External
input artifacts receive the same two-node gate with actual source/import provenance, rather than an
invented producing task. A finite-task contract is separate from arbitrary process termination.
A productive ongoing service can complete every finite prefix of finite task batches under successful
finite stages, fair adequate capacity, admitted inputs, two-node gates and sustainable state/resources.
Induction proves prefix progress; a separate execution-level non-Zeno condition rules out infinitely many
modeled task, gate, admission or batch start/completion events in bounded time. Restricting only batch
completions could hide infinitely many earlier events inside unfinished batches. This does not finish an
infinite object or change the finite pinned-run contract.
The proposed only-all-node-loss stopping claim requires a restricted policy that maintains every progress
premise while any actor survives and excludes planned stops and independent restoration after total loss.
Finite workload completion, planned shutdown, blocked inputs, deadlock, resource exhaustion and loss of the
second verifier refute the unrestricted claim. Permanent cessation remains distinct from completed work.
The clarification is informative; it adds no runtime feature, authority or empirical performance result.

## 2026-10-28: Two entity kinds and nodes composed of artifacts

The execution theory now has two distinct primitive entity kinds: tasks and artifacts. A task can be
captured in code, descriptions, checkpoints or other artifacts without becoming equal to its representation.
Restoration creates or resumes an activation under explicit state, identity, effect and recovery conditions.
A node is a derived artifact group providing a task execution environment under explicit realization
premises. Its versioned manifest and binding records are artifacts that identify runtime, configuration,
state, operational identity and actual authorized resources. A group cannot create capacity or authority merely by describing
them. Shared or different artifact sets do not determine whether two verifying nodes are distinct, and
overlapping assemblies charge the same underlying resource pools. Consumed environment artifacts retain
their continuation gates. A candidate's own bounded verification reads precede its admission and grant
no downstream-use authority; the verifiers' other inputs remain admitted. An established initial
configuration is a premise, not a self-verifying bootstrap.
A representation lemma maps execution traces in both directions when semantics, gates, costs, capacities,
authority and failure/restoration transitions are preserved. Fairness and non-Zeno premises remain necessary
for the existing infinite-stream conclusions. Process/thread composition, finite tasks and the two-node
handoff policy retain their earlier conditions. This informative clarification does not implement a runtime
or change the concrete execution profile, and makes no hardware or performance claim.

## 2026-10-28: State recording, unresolved choices and capture time

Section 13.11 distinguishes recording a task's finite description, state or history from the task itself.
Closed deterministic execution, including a fixed-state pseudorandom generator, has a determined trace;
unknown state and open entropy, external inputs or scheduling choices are separate sources of uncertainty.
Two admissible histories with the same capture and different required results show why that capture alone
cannot determine both. A deterministic transition induction specifies when a consistent checkpoint and
complete ordered choice/input log determine a later modeled state. It does not promise the exact crash-time
machine state, arbitrary process capture, or safe repetition of external effects. Recording newly produced
values, including random outcomes, incurs the actual observation, persistence, transfer and checking work.
A positive persistence bound requires newly transferred bytes and a finite bandwidth premise; overlap and
already-available artifacts prevent a universal additive latency claim. The existing two-node continuation,
candidate-checking, authority and recovery rules remain in force. This informative clarification adds no
runtime feature, hardware measurement or claim that task/artifact distinctness proves universal unpredictability.

## 2026-10-28: Clock uncertainty, race-source prior art and conditional entropy

The distributed-clock discussion separates inability to infer exact offsets from generation of random
noise. Three concurrent nodes with fixed clock offsets, event schedules, delivery rules and a deterministic
observer provide a counterexample; adding more deterministic nodes preserves it. The proposed induction
therefore needs source premises beyond node count. A finite conditional-probability induction gives a
joint min-entropy lower bound when each sample has an explicit unpredictability bound given all earlier
samples and declared side information. Correlated samples do not automatically add entropy. A preimage
argument shows that fixed deterministic conditioning cannot increase total min-entropy; compression may
increase the rate per output bit, and extra random inputs require joint analysis. Teh, Alawida and Samsudin's
2020 race-condition and chaotic-map paper is attributed as prior art, without claiming reproduction or
inheriting its security results. NIST entropy-source guidance is a separate assessment reference. Existing
task/artifact separation, capture costs, two-node admission, authority and recovery conditions remain in
force. This informative clarification makes no runtime, hardware or cryptographic validation claim.

## 2026-10-29: Varying hardware timing and recorded entropy premises

The clock discussion now addresses nonconstant drift, execution duration and message delay explicitly.
A deterministic model with changing positive clock rates and changing positive delays shows why those
qualitative conditions alone still do not imply entropy; it is not asserted as a physical hardware model.
An explicit quantization example shows that even nondegenerate analog noise can produce a constant
recorded symbol. A sufficient measurement lemma bounds each symbol's conditional probability, including
its observation rule and prior history. A bounded conditional density and bounded support-intersection
length of each quantizer bin provide one derivation; saturation, tails and postselection need their own
valid bounds. The existing conditional induction then bounds joint recorded entropy, without inferring
independence from node count or guaranteeing entropy after arbitrary processing. NIST source assessment
guidance supports keeping the physical source justification separate from the mathematical implication.
This informative clarification establishes no hardware noise law or measured entropy rate and preserves
all capture, continuation, authority and recovery requirements.

## 2026-10-29: Hybrid task ownership and mode-independent attempts

Sections 28.2 through 28.4 clarify that the signed attempt limit and repeat-safety/finality rules apply
to command pickups in every distribution mode. A lost reply retains the existing pickup identity; a
permitted successor has a distinct persisted identity and cannot discharge edges before logical finality.
Hybrid binds each task's segment and pinned operation policy in the signed graph. A task mixing preparation
with a native effect is interpreted as a whole unless the fixed graph already separates those operations.
First-only nonpush preparation may be interpreted conservatively; compiling it requires the specified
write-set and prepared-input contract. Lazy effect evaluation retains typed gates and durable intent before
effects. Vectors 52 and 53 exercise these boundaries. This completes the implementation contract without
asserting that a particular binary implements hybrid or that one execution mode is faster.

## 2026-10-29: Mathematical audit and convergence limits

The propagation prose now distinguishes channel freshness from source delivery on the bump axis, preserves
already-published contributions when a source is later held, and limits the tag-position screen to a chosen
provider tag that actually carries the contribution. Equal baseline tags do not exclude fresh pending work.
The cycle rationale retains `E200` as an ordering policy without claiming every cyclic declaration is
unreleaseable. The configured-stage corollaries explicitly require a feasible comparison class and an acyclic
complete task graph, including plan-specific outcome edges.

G6 now states a finite-debt potential and its progress premises. The former unconditional `n + m` count
does not cover fixed-counter group rides: one member can publish a new prerelease on every retry while
another retains fresh work and keeps failing. A disposable two-package Git fixture, using a CLI built from
`e0cce942a8de50fe3447cc8976d2b1e7a6b9cdd2`, reproduced five such plans at one unchanged source head,
recording only the first member's hypothetical successes with local tags. This is planner evidence and an
arbitrarily extendable mathematical counterexample, not an external publication experiment. The corrected
bound counts first successes and newly discharged source-delivery incidences; unsuccessful attempts and
fixed-counter rides without that progress have no finite bound from G6.

The distributed cost account separately charges coordination events, which can grow while the task graph
stays fixed. Hybrid classification excludes its common claim/result bookkeeping, and a sweep generation
isolates coordination without fencing arbitrary trusted-script effects. These clarifications preserve the
existing readiness, authority and external-effect recovery obligations.

Proof review covered the propagation and closure calculations, conditional planner costs, graph and
scheduling results, configured stages, mode simulation, recovery, artifact continuation, clock/entropy and
reuse accounting. Independent exact finite checks passed for 377,253 one-pool schedules, 125,751 disjoint-pool
schedules, 22,140 chain-readiness cases and 1,590 small undirected optimum comparisons; 61,440 graph/source
cases, 4,096 owner closures and 26,704 connected six-vertex graphs; and 45,786 rational reuse and probability
checks. Their finite domains supplement the proofs and do not establish implementation-wide correctness.
Wolfram Alpha confirmed selected algebraic identities in the browser. The local Wolfram CLI was unavailable
because activation failed, so this audit does not report a successful run of `verify-math.wls`.
Both specification and agent-guide consistency and disposable release-lifecycle suites passed with the
CLI built from the audited base. No production release or performance measurement is asserted here.

## 2026-10-29: Exact interpreted-policy references

The hybrid descriptor contract permits an indirect digest reference instead of duplicated command bytes,
while requiring that reference to bind the complete selected pinned policy. Source object identities alone
can contain several configuration entry files with different native policies; semantic plan and structural
graph digests need not distinguish those selections. Configuration provenance and relevant nonsecret
invocation and destination settings are therefore bound too, with bootstrap agreement and an acyclic hash
construction. Result, output and prepared-input bindings remain separate. This clarifies the existing exact
policy requirement; it does not certify an implementation's snapshot capture or effect recovery.

## 2026-10-29: Measured experiment inputs and separate formula results

Section 28.7 and the experiment measurement profile separate retained graph/resource inputs, measured task
and enclosing intervals, and derived bounds/ratios. The additive `executionMeasurement` report contract keeps
the standard observed-overlap ratio unchanged and distinguishes it from an evidenced task-capacity bound.
Missing clocks, durations, capacity or model premises remain explicit. An outer two-request LLVM workload
is separate from its executor graph and inner compiler DAG; Ninja jobs are not outer task slots. Reports
retain per-task evidence, timing boundaries, topology, repetitions and failures without claiming a measured
speedup or completed conformance from the new schema. This specifies reporting before its implementation;
it does not change execution, release authority, recovery or the task-graph formulas.

## 2026-10-29: Clock evidence for cross-host formula reporting

The measurement profile now permits explicitly nominal work/span arithmetic when local monotonic durations
are available but relative clock-rate error is not calibrated. It separates that descriptive arithmetic
from reference-clock bounds. Optional causally bracketed endpoints need no constant-rate assumption;
optional affine probe constraints retain their whole-trial rate assumption rather than treating finite
probes as proof of no drift. Duration and formula enclosures retain uncertainty and undefined denominators.
This clarification supplies reporting semantics before multi-host collection; it asserts no GCP measurement,
hardware calibration, successful full LLVM build or performance improvement.

## 2026-10-29: Formula applicability and modeled interval selection

The measurement profile makes missing evidence distinct from an established model violation, including
precedence, failed/retried schedules, undefined ratios and unsupported upper-bound calculations. Known
violations remain visible when other inputs are missing. Modeled task spans and overlap select the graph's
accepted operation intervals; retaining omitted phases does not extend those quantities. Readers cross-check
comparable interval evidence against precedence and slot ceilings and preserve structural validation on
incomplete trials. These reporting clarifications precede producer/validator fixes and assert no completed
experiment campaign or implementation-wide conformance.

## 2026-10-30: Further ledger and window premises

The retry guarantees distinguish an unpublished package's stable planned version from a consumer's later catch-up
version. They require consumer boundaries to preserve ancestry and exclude the equal-commit `E201` ambiguity, in which
a later provider record can make an earlier consumer release appear to have incorporated it. Source contributions,
rather than consumer releases per unit, are the objects of ledger delivery. The finite-debt potential and progress
premises of G6 remain in force, including their distinction between new progress and repeated shared-counter rides.
Repeatability on unchanged inputs is stated separately from convergence after recorded work changes those inputs.

An owed window retains all incomparable provider-release boundaries reached by its consumer. Complexity accounting
charges the discovery of those boundaries, exclusion-mask construction and queries, and propagated provenance even
when few final memberships survive. A whole-history owed window prevents the boundary-based early stop. Scope-cache
reuse retains repository-local resolution context, and bump-admission vectors distinguish source delivery from channel
freshness. The distributed work-to-span threshold explicitly excludes zero span. These clarifications preserve the
existing release computation, execution contracts and published version declarations.

## 2026-12-16: Speculative version frames

The configured-stage implementation of 2026-10-25 made every version frame that consumes a changed provider version
wait for that provider's record, which gave every consumer the `publish` relation in duration, although stable 1.10
and the configuration reference let a consumer's version and build follow the provider's build. Section 19.2a now
lets such a frame read the provider's planned version where the provider's failure would block the consumer anyway:
in a run in which that provider alone fails, section 19.3 blocks the consumer. Without a rebuild that is the widest
sound condition, since a consumer that the provider's failure leaves unblocked proceeds past it. A consumer owed a
contribution by a second provider that the failure does not block therefore waits. The condition defers to section
19.3 on which contributions count as a cause of the consumer's own: a later wording of this date glossed that
"a contribution that reaches the consumer only through a failed or blocked package is no cause of its own", which,
applied over an edge outside `publish.blockingKinds` as in vector 79, blocks a consumer that the reading of section
19.3's `run()` lets publish. The engine read that case the gloss's way until the owner's ruling of 2026-12-17
(below): in vector 79's shape with the plan from `feat(core)^^` it blocked `docs-site` when `ui` failed and let its
frame speculate on `ui`; it now lets `docs-site` publish, and its frame waits for `ui`'s record. The first wording
also let a frame speculate wherever "the provider's relation is blocking", a term the specification does not define;
read as a blocking edge kind it let a frame speculate for a consumer that section 19.3 lets proceed, and the
independent checks of this date removed it. The provider's failure then blocks the consumer with `W194` and
nothing built over the planned version is published, so no rebuild is needed and vector 80b is unchanged. A consumer
with a cause of its own still waits unless the implementation rebuilds it and every consumer that built over it,
and section 13.11 bounds that rework. Vectors 80f to 80i state the cases. The dispat engine rebuilds nothing. It
speculates where the consumer has no fresh change, channel change or Release-As of its own, every provider version it
picks up is that provider's, and no contribution it is owed reaches it without passing that provider where the
consumer depends on it over `publish.blockingKinds`, so that the provider's failure blocks it under section 19.3
as ruled on 2026-12-17 (before the ruling it counted every contribution reaching the consumer only through that
provider as the provider's); it leaves a consumer waiting where a second provider's version would itself be blocked
by the failure, and it also speculates where the provider's space sets `isBlocking: true` and the edge is a
selected blocking edge: that setting blocks such a consumer whatever its own causes, the engine's departure from
section 19.3 recorded on 2026-10-25, so the frame is sound under the engine's own blocking. With that setting the
engine also blocks case (2) of vector 80f, which is the same departure, not a conforming configuration. Measured on one shared
4-CPU VM, five runs each, the timing fixtures' local release fell from 1.68 to 1.45 s (six) and from 8.93 to 8.24 s
(wide). That measurement emulated speculation by removing the version frame's work, not only its wait, so it is an
estimate from above and not a measurement of the engine as built. The optional WolframScript checks gained the
speculative and rework graphs. Their timing spans, 1.60 to 1.39 s (six) and 4.00 to 3.16 s (wide), are model values
from the medians of one package's build, 0.59 s, and publication, 0.21 s, measured in the same fixtures, with
unlimited slots; they are not measurements.

A correction of this date bounds where a frame may speculate. The engine restores a blocked consumer's folder only
where the run owns it, never at the repository root or where the folder holds another package's, and a published
package's release commit stages its whole folder; so in release-commit mode a blocked consumer nested in a published
package had its manifest edit, naming a provider version that never shipped, committed and pushed, and at the
repository root the edit stayed in the working tree and the retry refused it. Section 19.2a now states the bound:
what a speculative stage wrote must not reach the record of another package, and an implementation that cannot take
those writes back when the consumer is blocked or cancelled keeps the consumer's stage waiting for the provider's
record (vector 80i). The engine speculates only where the consumer's folder is not its repository's root and neither
holds nor lies in another package's folder, a rule over package folders alone, so every node derives the same graph.
Restoring exactly the files a frame wrote was not taken: other packages' version, syncLock and build stages write the
same shared folders at the same time, so no record of one frame's writes is exact there. Later wording of section
19.2a gives the reason for each direction and calls a folder that holds another package's one that contains it.

## 2026-12-16: Overlapping publication commands within an owner

The dispat engine serialized one owner's publications in a distributed run as a chain of whole publish tasks in the
compiled graph, as section 28.6 required: it serialized publication and recording within one owner, including a
single-history monorepo, so this change relaxes the specification as well as the engine. Section 28.6 keeps that
serialization as the default and names what has to stay serial in every case: every write to the shared checkout that
belongs to publication (the installation of admitted output sets, publication hooks and native records) and the record
transactions. An implementation may let one owner's publication commands overlap within the publish budget, where no
such write falls between a command's own revalidation and its end. The revalidation only reads, so a publication with
no preparing write enters the lane shared; one with a preparing write takes it exclusively and downgrades after its
revalidation, so no writer comes between the check and the command. Because nothing keeps an arbitrary command inside
its own package, a revalidation after the command reports a changed relevant input outside the overlapping packages'
folders as an `io-integrity` failure of a recorded publication: detection rather than prevention, which is why the
engine ships the overlap behind an opt-in setting. The engine runs that revalidation once it holds the lane
exclusively again, which is after every command that overlapped it has ended, so a stray write that lands after the
package's own command ended is still detected; section 28.6 and vector 19b now say so. Section 28.6 also requires it
to run before the owner's next publication write or command, so that a sibling's record or hook, or a later command,
is never reported against a publication whose command saw nothing wrong (vector 19e). The engine hands the lane to
every waiting revalidation before any record or preparation, grants no new shared hold while a writer waits, and
counts two publications as overlapping where their shared holds met, from the grant or downgrade to the end of the
command; section 28.6 now bars new spans, not commands, while a revalidation waits, since barring commands deadlocks a
publication that has revalidated and waits to start (checkers A and C found that wording in the round-3 text; the
engine never had it, as its lane tests under a budget below the count show). A publish task takes its budget slot
before the lane and holds it until its record ends, the slot-first discipline that section 13.11 now states beside the
slot-last one, which the liveness argument covered before. Under the slot-first discipline the least end of commands
of 1, 2 and 1 units with records of 1 at a budget of 2 is 6 in the lane of section 13.11, with or without the
revalidation order, since a waiting record already holds new shared spans back. Without that preference for writers
it is 6 with or without the order where the slot is held until the record ends, the engine's choice, and where it is
released when the command ends the order raises it from 5 to 6. Measured with that benchmark at each budget (commands 1,
1 and 2 units of 20 ms, records 1 unit, 20 iterations, three runs each): at a budget of 1 the model gives 7 and the
engine took 8.48 to 8.68 units with one command at a time; at 2, model 6, measured 7.24 to 7.29 units with two commands
at once for 1.28 to 1.30 units; at 3, model 5, measured 5.98 to 6.08 units with three at once and two or more together
for 1.30 to 1.31 units. Commands do overlap at a budget of 2. Every budget runs above its model, by 1.48 to 1.68 units
at 1, 1.24 to 1.29 at 2 and 0.98 to 1.08 at 3: the overhead of the benchmark's lane and hooks at a 20 ms unit, which
falls as more of the work runs at once, so it is not a fixed cost. Commands overlap where the publish budget and the
orchestrator's `execution.concurrency` are both at least 2 and two publications with no preparing write are ready at the
same time; a third starts only after an earlier task's command and record have both ended. A fleet keeps the whole-task
serialization of section 27.2, whose records create commits. Section 13.11 states the owner term with exclusive
preparation and record durations and the floor `max(p_i) + sum(r_i)` for overlapping commands, and vector 19 gains 19a.
The optional WolframScript checks gained the owner-lane schedules; the owner runs them, since they were not executed
where they were written. The design predicted the three consumer publications of the distributed timing fixture to fall
from about 0.87 s to about 0.45 s, from the measured publication median of 0.21 s and a record duration of 0.08 s that
the design assumed and did not measure. That model has no preparing write. Measured on one shared 4-CPU VM (compilation,
one choreographer, `execution.concurrency: 4` on both nodes, from the first consumer's publish start to the last
consumer's publication), the span fell from 0.80 to 0.51 s (median of five runs each) when the engine change was made,
and from 0.76 to 0.56 s (three runs each) in the independent check of this date. With `buildOutputs` declared on the
three consumers, so that each installs admitted output sets before its revalidation, no two of their commands overlapped
in any run and the span went from 0.81 to 0.71 s (three and four runs); that smaller gain comes from publishing
whichever consumer is ready first rather than in plan order. Section 13.11's term `O'` states why: under the engine's
lane two publications with preparing writes never overlap.

## 2026-12-16: Pinned input identity in interpretation, and the modes' implementation status

Section 28.3 lets interpretation take a task's prepared input identity from the pinned source snapshots of its
input closure when the fixed graph contains no native writer: every node derives it from the signed bootstrap, the
first node signs no preparation event for it, and each claim binds the digest of the node's independently derived
complete bindings, which the first node compares with its own derivation before any claim is persisted. A graph
with a native writer keeps the signed preparation event, and its claims bind no such digest. A native writer is a
task whose fixed placement requires the first node's checkout (version, sign, syncLock and shared-file preparation,
publication, record, and any stage placed on the first node), so whether a graph has one is a property of the
signed graph, every release has one, and the pinned identity serves command sweeps. The first wording left the term
undefined, bound the digest on every proposal, named the refusal's class only in the vector and gave the refusal no
end, and the independent checks of this date corrected that. A refused claim is never recorded, so the task stays
ready for another node; the refused node proposes nothing more in that run, which the engine does (it quarantines
the run). A task that every admitted eligible node has been refused reaches the no-claim failure after the admission
deadline under the rule; the first node does not count a node it refused this way as eligible, also after a
restart that replays the refusal from the ledger. Section 28.3 now also states that every interpretation bootstrap names the
protocol version, which the engine signs for every interpretation run, whatever its graph. Predecessor results stay bound outside the snapshot, as before, and the digest
covers them. Vectors 54 (an older choreographer refuses the protocol) and 55 are added; the §13.11 account and the
compilation reuse break-even are unchanged, because the rule removes per-task preparation events and adds no
quantity they bound.

Implementation status of the dispat release candidate built on this date, recorded as §28.1 requires:

- Compilation signs one first-node preparation event per delegated task and runs first-only frames on the first
  node; it also signs the first-only frames' command bytes, which no peer executes.
- Hybrid interprets every first-only task conservatively and otherwise behaves as compilation. It differs from
  compilation only in withholding first-only command text from peers.
- Interpretation re-derives the plan, graph and ready frames on every node; the first node's own picker reuses the
  plan it fixed from the pinned materialization. The engine signs bootstrap protocol 4 for every interpretation run
  and implements the pinned input identity above under it in a graph without a native writer; an older
  choreographer refuses protocol 4 before effects;
  compilation and hybrid keep protocol 3 and their signed bytes. A run is read with the protocol its retained
  bootstrap signs.
- Deferring canonical task references to each task's first transition is designed and not implemented; every mode
  still creates one task reference per executable task before dispatch.

Measurements on this candidate (two one-slot nodes, zero-length tasks) found interpretation no slower than
compilation in wall time at 16 and 64 tasks within the noise of the shared machine, and faster at 2 tasks; its
first pickup stays later because every node plans. That is implementation evidence, not a speed guarantee.

## 2026-12-16: Claims refused only when something they depend on changed

Section 28.3 refused every claim proposal whose expected ledger epoch was not the current head, so any ledger write
between a node's read of the feed and its proposal fenced it: another node's claim of another task, an unrelated
terminal, or a preparation event for another task. Measured on the dispat engine with two one-slot nodes and sixteen
independent tasks, a node needed 2.25 to 2.44 proposals per accepted claim, 20 to 23 refusals per run, all of them
stale refusals of a task the same node then claimed; with four nodes about 40 of 53 refusals were of that kind, and a
command sweep needed about 2.6 proposals per accepted claim at 64 packages and 2.4 at 512. Each refusal cost a round
trip of 30 to 40 ms and about 29 Git processes on the first node, serialized there.

Section 28.3 now names a claim's dependencies: every signed event that names its task except a claim refusal, every
membership event that names its node except a join refusal, and every run-level event. In a run that signs the rule
an orchestrator that holds the run's lock admits a proposal bound to an earlier position of the run that no
dependency event follows and that passes validation, and after lock loss it decides nothing new; a conservative
decline would be written, would move the head past the positions other nodes read, and, two nodes declining each
other in turn, could admit nothing. It validates the proposal against the current state as before, charges capacity
and budget one admission at a time, and compare-and-swaps on the current head, so its admissions are the claims the
earlier rule would admit after the node refreshed its feed. Under the earlier rule a refusal of a proposal bound to
the head was fenced by any later ledger write; under this one it is not, so every refusal that is not stale is
written to the ledger, whatever position the proposal is bound to, and answered only once the event is durable: a
reply sent first and lost with the process would leave a refusal the restarted orchestrator cannot find. The refusal
event binds the proposal's identity, its ID and the digest of its exact fields, and the orchestrator finds a
proposal delivered again by that identity among its claims and written refusals before it judges anything: an
admitted proposal whose receipt was lost gets its receipt, though its own claim is a dependency event after its
bound position, and a written refusal stays final when the state would now admit the proposal. A proposal ID names
one proposal of its task; one reused with other fields gets no signed answer, and a reader rejects a claim under an ID that an
earlier claim or refusal of its task binds with another digest. In a run that signs the rule every refusal that is
not stale is therefore a ledger write, where the earlier rule gave an unwritten stale refusal followed by the node's
second proposal. A stale refusal is final without an event, because the dependency event that made it stale stays
after the bound position; a preparation the first node signs at its decision is written before its answer and is
that event, and a position that is not one of the ledger is an object identifier of a signed record that no proposer
can compute before it is signed, so it never becomes one. A claim refusal is not a dependency: as one, it would make
another node's proposal for the same task stale with nothing changed. A join refusal changes no admitted state
either, and as a dependency it would let a refused request naming a node stale that node's proposals. A
pinned-identity refusal changes only whether its node counts as eligible for the admission deadline, and a proposal
that node sent before it is decided on its own. The positions at which each dependency last changed and the index of
claims and refusals are a function of the signed ledger, so an orchestrator that restarts must rebuild both by the
replay it makes before deciding a proposal; every refusal a previous process derived is derived again and every
written one found again. An earlier draft let an orchestrator that did not rebuild them refuse as stale every
proposal bound before its first write after the restart instead. That contradicted the written decline of a proposal
no dependency event follows and the vector's restart case, and, its floor including the restart head, kept a quiet
run from moving, so the rebuild is required and no restart event is signed. A reader also checks that no earlier
refusal event binds a claim's proposal: under the earlier rule a refusal moved the head past the proposal's bound
position, and under this one it does not. A node settles a proposal whose reply it lost by the first dependency
event after its bound position, which admits the proposal when it is its own claim and otherwise overtakes it, or by
a refusal event that binds it. The rule must be signed in the bootstrap, because every reader that verifies a ledger
under the earlier rule rejects a claim whose bound position is not its event's parent. Vector 56 is added. The
optional WolframScript checks gained a finite model of the rule, whose decision includes the identity lookup:
scripted schedules for the cases of vector 56, an exhaustive search whose properties use one canonical reading of
the dependency list (a proposal it says must be refused as stale is, one no dependency event follows and that passes
validation is admitted, a decline is written, an admitted proposal delivered again gets its receipt and one refused
in writing that refusal, a written refusal is an event and names a reason the current state gives, no proposal is
refused in writing twice, a reader accepts every admitted claim, the node's feed rule never settles an admitted
proposal as refused, no state exceeds a capacity or the budget), reader cases for each of the reader's tests, and
twenty-four deliberately broken variants, among them restarts that forget marks, refusals or claims, the restart
floor of the earlier draft, a lookup made only among refusals, by task and node, or after the stale test, and a rule
that declines in writing every proposal bound to an earlier position. Each variant is rejected by two schedules,
again by the schedules with each property that rejected it switched off, and by the search; the comment names, for
the thirteen that reach no safety or permanence property, the consequence outside the model (a wrong signed answer,
a lease held, lost progress) or that the difference is conventional. The counts of states and outcomes are asserted;
the same model in Python, kept with the checks' results outside the repository, counts the same ones.

Alternatives rejected: relaxing the replay check without a bootstrap signal, which lets a node of an older release
join and then fail only when it retires the run; keeping the earlier rule and the measured refusals; and enabling the
rule only when every node reports the orchestrator's build string, which development builds share and which covers
neither a late joiner nor a later reconciliation of the run.

Implementation status of the dispat engine on this date, replacing the bootstrap protocols stated in the status of
the pinned-input entry above: every mode signs bootstrap protocol 5, which carries this rule and, in
interpretation, protocol 4's pinned input identity; a choreographer, late joiner or later reconciliation by a release
that does not implement protocol 5 refuses the run before effects. A run signed with protocol 3 or 4 is still read,
retired and reconciled with the earlier rule. On 2026-12-17 four corrections followed from the review of the rule:
a node that restarts settles a proposal by the refusal event that binds it, which under protocol 5 is no
dependency and had left the lease held until the next dependency event; a reader rejects a claim of a proposal an
earlier refusal binds; a proposal ID reused with other fields after a refusal gets no signed answer, as after a
claim; and a join refusal is no dependency (the engine writes none). A reader also rejects a claim under a proposal ID
that an earlier claim or refusal of its task binds with another digest. The proposer's rule had said that a node gives
a proposal ID to no other proposal at all, while the lookup and the reader compare IDs only within a task; it now
says the same. The engine's IDs are a digest over the run, task, attempt and the state the proposal reads, so they
are distinct across tasks anyway, and an ID meets no other task's in any index. "After lock loss only a proposal it
decided before gets a signed answer" left open whether a stale refusal, which writes no event, is repeated. The
engine's lookup derives it from the replayed ledger before any lock check, so a proposal bound to a ledger position
that a dependency event follows is refused as stale after lock loss whether or not it was decided before, while one
bound to a position the ledger does not hold reaches the decision, which needs the lock, and gets no answer. Both
readings were safe, since the ledger alone determines such a refusal; the text now states the engine's.

## 2026-12-17: Contributions past a failed optional dependency

Section 19.3 counted as a cause of a package's own "a contribution from a provider that is neither failed nor
blocked", and its `run()` blocked a package only where a failed or blocked package lay in its closure over
`publish.blockingKinds`, leaving `ownCauses` undefined. Vector 79 said that a consumer whose optional dependency fails
is not blocked, without stating its plan. The readings disagreed where a contribution reaches its consumer through a
failed or blocked package over an edge outside `publish.blockingKinds`: in vector 79's shape with the plan from
`feat(core)^^`, `docs-site` is in the plan for `core`'s contribution, `core` published, and the contribution reaches
`docs-site` through `ui`, which failed. Vector 70 and row 91 block `@acme/theme`, whose edge to `ui` is of a blocking
kind, as `run()` and the engine did. The dispat engine also blocked `docs-site`: it counted a contribution that reaches the
consumer only through a dead provider as that provider's, and let `docs-site`'s version frame speculate on `ui`.

Three answers were put to the owner. (A) A contribution is no cause of the consumer's own when its source failed or
was blocked, or when it reaches the consumer only through failed or blocked packages the consumer depends on over
`publish.blockingKinds`: `docs-site` publishes. (B) A contribution that reaches the consumer only through any failed
or blocked package is no cause, the engine's reading: `docs-site` is blocked, vector 79 needs a plan in which it has a
cause of its own, and `publish.blockingKinds` alone then decides no blocking outcome. (C) The prose as written, every
contribution from a source that published a cause: `@acme/theme` in vector 70 and row 91 would publish against a
`ui` that never did.

The owner chose A. It keeps the role section 19.3 gives `publish.blockingKinds`: a failure propagates over the kinds
it selects and over no other, as vector 79 and row 100 already said, so a failed optional dependency leaves its
dependent the dependency's published version, which installs, and what came to the dependent from further up still
arrives. B would let a failure propagate over every kind wherever a contribution passes the failed package, and C
over none, which would publish `@acme/theme` in vector 70 with a cause that never reached it.
A is recorded as a correction (`fix`) rather than a new rule: it is the reading under which vector 79 and row 100
already held, and the other readings contradicted one of the vectors or left `run()` undefined.

Section 19.3 now lists the causes: a fresh direct bump, an applicable exact `Release-As`, a channel change not
propagated from a failed or blocked package, the version of a live direct provider the package picks up, and a
contribution that survives, one whose source is live and which has a path over `propagation.kinds` passing no failed
or blocked package the package depends on over `publish.blockingKinds`, transitively and through every package.
`run()` defines `ownCauses` so and blocks a package with none left where a blocking dependency died or a cause was
lost, which keeps the earlier rule that a package whose every cause was lost is blocked whatever the edge kinds. The
picked-up version was the engine's cause already, and the prose's "contribution from a provider ..., including one
that published in an earlier run"; it stays its own kind, so a package that picks up a live provider's new version
publishes when another contribution is cut, whatever brought that provider into the plan. Where every change reaches
every package below it, as in the earlier model, this changes no outcome below four packages; with propagation depth
it does at three, and section 19.3 now states that case: with `theme -> ui -> core`, the default depth of 0 and
`feat(core)^^: x` and `feat(ui): y`, `core` fails, `ui` publishes for its own change and `theme` proceeds on `ui`'s
new version, which the earlier model, tracing every cause to a source, blocked. (This entry first said the cause
changed nothing below four packages; checker A found the depth case. In A's model, where each source's depth is 0, 1,
2 or unbounded, the cause decides 80 cases at three packages and 33,760 at four; in checker C's, with depths 0, 1 or
unbounded measured along shortest paths, 52 and 31,624.) Vector 79 states its plan and both
runs, vectors 70 and 80h and rows 91 and 100 say why, and section 13.11 separates the closure, `O(P + E)` per run,
from the path question, `O(P + E)` per package left with no cause of another kind. A picked-up version counts only once
its provider has published: the engine already holds a package whose every cause comes from packages releasing in the
run until each of them has an outcome, whatever the kind of the edge, so one picked up over `devDependencies`, which
`publish.orderKinds` leaves unordered, is counted only once it is out (checker C's question, answered by the text and
the configuration reference since).

The engine changed where it reads the rule. The plan records the edges `propagation.kinds` selects. Where no provider
version a package picks up survives, the section 19.3 kernel walks those edges back from the package to a live source
it is owed, passing dead packages other than those in its blocking closure. The speculation index asks the same
question with only the provider failed, so `docs-site`'s frame waits for `ui`'s record and `docs-site` publishes
naming `ui`'s baseline; over a `dependencies` edge it is still blocked. The signed package policy of a distributed
run carries each package's propagation providers, so a peer decides alike, and a peer of an earlier release refuses
the graph because the logical digest it recomputes differs. The kernel was checked against the rule on every
workspace of up to four packages, the speculation index for soundness there, and vector 79 and its counterpart over a
`dependencies` edge end to end. In the second run of vector 79 `docs-site` is not in the plan, since `core` delivered
its contribution to it in the first; `ui` releases as a catch-up and `@acme/theme`, which `ui`'s failure blocked,
after it (the end-to-end fixture has no `@acme/theme`, so there `ui` releases alone). The optional WolframScript checks
name this reading, "kinds", as the normative one, add the picked-up version to it and check it on vectors 70 and 79,
rows 91 and 100 and the four-package case; "run" and "path" stay as non-normative comparisons.

Alternatives rejected: B and C above, and A without the picked-up version, which would block a package that has a
new version of a live provider to ship.

## 2026-12-17: A span without a command, what the revalidations compare, and the run's own folder writers

Section 28.6 ended a publication's span only with its command, and a revalidation waited for every overlapping
publication to end its command. A publication that never runs one, withheld by its revalidation before the command,
failed, cancelled or stopped, therefore kept its span open by the letter: every revalidation it overlapped waited for
ever, and with the bar on new spans the owner's lane stopped (checkers A and C, stuck states under every slot
discipline). Sections 13.11 and 28.6 now end the span where the publication leaves its shared hold without a command,
which frees its slot where it holds one; the engine already did so, since its publish task releases its lane hold and
its budget slot whenever it ends. The clause saying where a span begins now agrees with the lane: a publication with a
preparing write revalidates under the exclusive hold, and its span begins at the downgrade after that revalidation.
Section 28.6 also states what the two revalidations compare, as the engine does: the one before the command compares
the relevant inputs with what the build read, the one after it with what the first read; the files a record writes
are left out because a provider's record writes them after its consumers' builds read its folder; and a revalidation
that runs while another publication's command runs reads that command's folder as it was when the command started.

Vector 19e said that C starts at 2. Under the lane of section 13.11, which grants no new shared hold while a writer
waits, C's span waits for A's revalidation and then for A's and B's records, so C starts at 4 under either slot
discipline; 2 held only where nothing but the revalidation order held C back and the slot was released at the
command's end. The three end at 6 in every case. A timed model of the lane, with releases and the order of waiting
writers, gives 4 and 6 for every discipline.

The engine's agent made three of the run's own writes of a package folder trusted, as the package's publication command
already was: the restoration of the folder of a package that failed or was blocked, which a consumer proceeding past
it under section 19.3 had been withheld for in a distributed run, and the sign or version frame of a member of a
version group, which nothing orders before its siblings' builds and which had withheld an already published sibling and
split the group. Sections 28.3 and 28.6 state the rule, and vectors 19f and 19g show both cases. Vector 19e said that a
write by C's version frame during A's command is reported where A's command overlapped another, so the same legitimate
write failed a run or passed it depending on scheduling. Under the rule it is C's own in every revalidation, whether or
not A's command overlapped another; a write into C's folder by anything else is still reported. The engine's
revalidation after an overlapped command did not apply the rule then; the engine's next round made it do so, and the
entry below replaces the captures that rule rested on.

The optional WolframScript checks split the span-lane check into six parts, each well within the time bound under
Mathics, and pruned the enumeration to test the gating and an unrecorded slot before placing records; they add a case
where spans open before the commands and the bar on spans, not on commands, decides, and a publication withheld after
its revalidation whose span ends where it leaves. The section 19.3 model gains a set of owed pairs, so a propagation
depth can be stated, and pins the picked-up version at three packages with depth and over an optional edge at four.
Two `\[Equivalent]` operators became `Equivalent`, which Mathics parses.

## 2026-12-17: Trusted folder writes by registration, and what a revalidation compares in a command's folder

The rule of the entry above recognised the run's own writes of a package folder from two captures of the folder, one
as the writer found it and one as it left it. Checkers A and C showed that a write by anything else that lands while
such a writer runs, on one of its paths or another, is then taken for the writer's and reported by nothing, for the
restoration, the group member's frame and the publication command alike; that a revalidation between the writer's
write and its closing capture reports the legitimate write; that reading a running command's folder as it was when the
command started misreports a build that read the folder after the command wrote; and that a revalidation after a
command left the folders of overlapping publications out, so a write there after their commands ended went unseen.
Holding the folder exclusively while a trusted writer runs would close the first two, at the cost of ordering every
restoration and frame against the owner's commands, which the overlap of commands exists to avoid; it was not taken.

A restoration and a frame's native step know what they will write before they write it, so section 28.3 now has them
register each path and the content they will leave there, an absent file included, before their first write. A check
takes a path for theirs only where it holds what was registered, or, while the registration is open, what was expected
before it; any other content is foreign whenever it landed, and a foreign write the writer then overwrote leaves
nothing to report. What a frame's scripts write is not registered, so a group member whose version frame runs scripts
withholds a sibling built from its folder again, as before the engine's round 4. A publication command is a script, so
section 28.6 keeps attributing to it what changes in its package's folder from its revalidation before the command to
the end of the command, and states that a write landing there meanwhile, by another command or anything else, is not
detected. Outside that window the folder is compared: a revalidation takes the paths the command changed, or every path
where its build read the folder after the command's revalidation, for the command's until it ends and then expects what
the command left; the revalidation after a command compares the folders of the publications that overlapped it by the
same rule rather than leaving them out, and it compares the files records write as well, since no record lands between
a command's two revalidations, so the reason for leaving them out of the first does not arise there. A model of one
folder of two paths, read at any moment, with a command, a frame and a restoration in turn, one foreign write anywhere
and a check at every moment after the read, gives exactly the persisting foreign writes under these rules on 856 time
lines, and misreports under captures, under the folder read as at the command's start and with the folder left out
after the command; the optional WolframScript checks gained that model.

Vector 19f states that `docs`'s build
reads `ui`'s build under the `build` relation and consumes no version of `ui`, which is why it needs no rebuild when
`ui` fails, as vector 80b's consumer needs none. A publication that leaves its hold without a command frees its
recording capacity and the lane as well as its slot. The optional WolframScript checks pin the picked-up version's
two remaining conditions: the provider must be planned, and the plan comes from the owed pairs, not from reachability.

The engine changes this entry asks for are its next round's: registrations for restorations and native frame steps in
place of captures, the command window in every revalidation, including the folders of overlapping publications after a
command, and record files compared after a command.

## 2026-12-17: A blocked consumer's build placed on a node, and the graph a node decides over

Section 19.3 computes a package's blocking closure over the whole workspace graph, packages the run does not release
included (#104). The first node's executor walks the plan's graph; a node and the first node's shared evaluator
walk the package policies signed into the graph root. A computed plan holds a release for every workspace package, its
unreleased ones included, so those policies already carried every edge the walk can cross, and the two agreed. A plan
built by hand that named a package only in its edges did not: a consumer blocked through such a package was blocked by
the executor and let through by the evaluator. The signed policies now include every package the plan's graph names,
with its edges and without a release of its own, which leaves the policies of a computed plan unchanged. Section 28
states that the signed graph carries those edges.

A consumer whose delegated build was placed while its provider was alive, and which the shared evaluator then blocked
before any node claimed the build, ended `failed`, with the error that the compiled task was blocked, where a run
without nodes skips it with `W194` at its next admission. Nothing of its work ran, and section 19.3's decision is a
block, so it is now settled as the block it is: skipped with `W194` naming the provider, the `package.skipped` event
and its `onSkip` script, and the signed Blocked terminal carrying the skipped outcome. Section 28 says so beside the
sentence on no-claim blocked outcomes.

The two equivalences among the optional WolframScript checks of section 13.11, the work/span crossover and the
exact improvement of one more host, are written with `And`, `Or` and `Not` rather than `Equivalent`, which means the
same in Wolfram and which Mathics's `FullSimplify` leaves unevaluated.

## 2026-12-17: A cycle through devDependencies, and the window of a publication command

Section 19.3 makes a dependent with no cause of its own that survives every failure wait for the outcome of every
package whose version it would count, whatever the kind of the edge. Checker C found, and checker A counted in 2,976 of
100,980 plans of up to three packages, that this meets the publication order head on along a cycle that runs through
`devDependencies`, which section 13.1 allows: `lib` depends on `core`, `testutils` on `lib`, and `lib` dev-depends on
`testutils`, and the plan from `feat(core)^^` makes `lib` wait for `testutils`, which the order puts after `lib`. The
engine did not hang: the plan check of section 13.11 refused the ordinary release as `E233` before dispatch, here and
distributed, and with the default `build` relation the workspace itself was refused, because the two builds wait for
each other. A provider on a cycle with its dependent that no edge of the publication or propagation order puts first
now supplies the dependent no picked-up version in that run, and the dependent does not wait for it: it publishes
first, keeps the version that provider published before the run, and takes up the new one at its next release. Section
9.4 names this as the one exception to reconciling every workspace dependency to its end-of-run version, section 13.1
says what a package on such a cycle does and that its builds still need the `none` relation on the dev provider's
space, section 13.11 says that the waits for a picked-up version, a contribution or a channel can no longer close a
cycle, and #99d states the case. The waits that remain run between cycles of the workspace graph or along the
publication order, so they cannot close one. The WolframScript normative reading gained the vector and a conjunct for
checker C's second case: a picked-up version counts whatever brought its provider into the plan, also where the only
source that provider is owed has failed.

Section 28 said that the signed graph carries the edges over `publish.blockingKinds` and `propagation.kinds`, while
section 19.3 also reads a package's direct providers over every kind and the versions it picks up. The signed package
policies already carried both; the sentence now says so, and that the outcome waits are edges of the signed task graph
that nodes follow rather than decide.

Section 28.6 attributed to a publication command what changes in its folder from its revalidation to its end, but its
blind-spot sentence spoke only of the time the command runs, and it did not say what happens to a publication that
passes its revalidation and then leaves without its command. The engine opens the window when the command starts, with
the revalidation's capture as its base, and opens none for a publication that leaves. The text now says exactly that:
a revalidation made between the command's revalidation and its start compares the folder as any other, one made after
the start takes for the command's whatever changed since the revalidation, so a write landing before the command starts
can end up in its artefact, and a publication that leaves without its command has no window. The WolframScript folder
block gained the revalidation as an event of its own, publications that leave without their command and foreign
reverts after a registration closes: 1,655 time lines, all exact, against five new falsifications.

The engine's next round made three changes that the text now states. Every capture of the checkout taken while a
publication command runs reads that command's folder as the command's revalidation captured it, and a command starts
only once a capture in progress has ended; a revalidation that would report a path there reads it in the working tree,
and a path the command changed is the command's, so a file a pack step creates and removes in its own folder fails no
other capture or check. This is the command window as section 28.6 has it, read at a different moment, and the folder
block's command that creates and deletes a file twice is exact on its 944 time lines. Where the folder cannot be
captured at the command's end, the window closes taking nothing and the folder is compared as any other, the command's
own writes included, which is exact on 500 more; leaving that window open, as before, misses a foreign write landing
after the end on 104 of the 105 time lines where the specification reports that write (on 112 of the 113 where it
reports anything after the end, counting eight reverts that hide the command's own output), all but a revert to the
content the command's revalidation captured, made after a read that followed the end.
A registered native write is registered as the repository stores it at its path, its clean filters and line-ending
conversion applied, which section 28.3 now says.

## 2026-12-19: Giving up only the picked-up versions that close a cycle, and what a close and a build's read keep

The previous entry gave up a picked-up version wherever its provider lay on a cycle with the dependent outside the
publication order and no edge of that order put the provider first. That rule was structural: checker C found 132 of
118,588 outcomes at three packages where it blocked a package that the earlier text published, although no wait would
have closed a cycle there, and checker A found that two packages that dev-depend on each other, each with a fix of its
own, gave up both versions where one sufficed. The rule also left open, against sections 9.4 and 19.5, whether a
dependency given up was reconciled to its old version or to its new one when it happened to publish first. Section 19.3
now gives a version up only where one of the waits it causes, the dependent's version stage waiting for the provider's
record or, for a dependent without a cause of its own, its record waiting for that record, lies on a cycle with the rest
of the run's order: the publication and propagation orders, the blocking kinds, the build waits of the provider
relation and the other waits that remain. Versions are given up one at a time in the plan's order, those of dependents
with a cause of their own first, for as long as such a wait closes a cycle and the order does not already put the
provider first by a path of its own edges (checker C's Y2: a path, not a direct edge). A dependent that gives a version
up keeps the provider's version from before the run whenever the provider publishes, so the answer no longer depends on
timing; sections 9.4 and 19.5 and the reconciliation comment of section 19.3's pseudocode say so. The engine computes
the same greedy rule over its plan's version, build and record nodes, and a distributed run without lanes now chains a
publish group's records in an order of the graph built so far rather than the bare plan order, which closed a cycle in
checker C's case.

On checker C's model, extended with the version-stage and record waits: no cycle among the 19,278 plans of three
packages, nor among the 411,885 of four packages with up to two `devDependencies` edges; no outcome differs from the
earlier text wherever that text formed no cycle. Of the 43,760 picked-up versions at up to three packages, the
structural rule gave up 12,892, 12,388 of them where the earlier text's record waits closed no cycle. The new rule's
count depends on the waits it is given (corrected after checker C's round 11, Z1): with record waits alone, as the
WolframScript reading models it, it gives up 312, none where the earlier text had no cycle; with the version-stage
wait as well, every dependent having a version stage that reads versions, it gives up 11,014 with the take-back pass
of the entry after next (11,154 without it), none where the earlier text with those waits had no cycle but 10,518
(10,658) where its record waits alone closed none, since two packages that dev-depend on each other and both change
already close one (checker A's case). Keyed by provider instead of by dependent it would also give up 11,014 (11,426
without the pass), a different set in 968 plans (1,240); the dependents' order is the one stated (#99e). The engine counts a version-stage
wait even where a speculative version frame (section 19.2a) would read the version without waiting, an
over-approximation section 19.3 now allows explicitly; such a version may be given up although speculation would
have kept it: where every frame would speculate, that costs the 10,702 of the 43,760 versions that the 11,014 give
up beyond the 312 (10,842 without the take-back pass; corrected after checker C's round 12, N1). The WolframScript reading of section 19.3 gained four conjuncts with `devDependencies` edges, checker C's
case among them, with forward `devDependencies` edges and one that closes no cycle, which the reading's domain had left
out: they kill three mutants that passed every release check before (no pickup over a `devDependencies` edge,
contributions carried over one, and a failed provider over one blocking). Section 15's #99a and vector 100a now say that the cycle is no `E200`
but that its builds still need the `none` relation on one provider's space, refused otherwise as `E233`, the code the
plan check uses as well.

Two cases of the folder block did not follow section 28.3. A registered writer's close kept admitting its registered
content on a path it had written before the build's read, so a foreign write that put that content back after the
close went unreported; the text was right, and the block now admits the registered content after the close only where
the writer wrote the path after the read, or where the build read that content. And a build that read while a command
ran read the folder live in the block, while the capture rule reads it as the command's revalidation captured it; the
block now follows the capture rule, which matters only once that command's end is not captured. A family of 878 time
lines with two foreign writes, the second of the registered content or a revert, joins the four: 3,977 time lines and
21,617 checks, all exact, with two more falsifications. An independent model, which replays each time line without
the foreign writes, agrees with the block's rule and truth at every check.

Section 28.6 now states which changed paths a revalidation compares: a path belongs to the package with the deepest
folder that holds it and is compared only where that package is relevant to the checked one; a path no package folder
holds is compared for every package, and so is one a `commit.include` entry names more precisely than its holder's
folder, a pattern counting as the root. Ahead preparation reads the same paths, so a writer confined to an irrelevant
package's folder holds no preparation back. Section 11.4's rule that a breaking change arriving mid-train moves the
whole train, the counter reset, and every member of an engaged shared-version group with it, had no check; the
WolframScript now pins the section's table, every train on `rc` at up to three stable baselines, and the group case,
against four falsifications.

## 2026-12-19: A cancel a prerelease was cut with outlives the prerelease's tag

`contracts/sonic` released `0.1.0-rc.0` while a breaking unit in its window was cancelled for it; once that tag
existed, the next plan counted the unit again and moved the train to `1.0.0-rc.0`, although nothing breaking had
arrived. The engine followed section 13.4a: `discharged(P, C) = C not in Wfresh(P)` treats every commit a prerelease
tag contains as work the package released, and a cancel cannot reach released work. That reads "released past C" as
"released the work in C", which fails for a unit the prerelease was computed without. The definition now says that a
prerelease of the train shipped `C` only where its tag contains `C` without containing a cancel that discards `C` for
the package; section 10.3 says that a discarded unit stays discarded for as long as it is in the pending window, and
#52a states the case. The engine asks the same question of every prerelease tag of the train, so a cancel between
two prereleases still cannot retract what the first one published.

The text was also inconsistent with itself on the other half. Section 10.5, #52 and `W171` let a cancel discard units
a published prerelease carries, while sections 10.3, 13.4a and 13.5a, the engine and its documentation made such a
cancel a no-op (`W170`), because discarding them puts the train's next version below the prereleases it already
published (`E195`) for work that is public. Section 10.5 and #52 now follow the rest: a prerelease's units are
released, the cancel discards only what is still pending, and `W171` is reserved and no longer emitted. On the
repository's own `rc` branch only `sol`'s plan changes, from `1.0.0-rc.0` to `0.1.0-rc.1`.

The WolframScript prerelease block gained the cancel against a train: over every history of up to four units, cancels
and tags, cutting a prerelease never changes which units count; #52 and #52a; and a breaking unit after the tag still
moves the train. The literal `Wfresh` reading fails it, and an independent replay agrees on 19,531 histories. It also
pins how sections 12.5 and 12.6 read for major zero, which the engine does not implement (a listed deviation): a
breaking change on a `0.y` train with a stable `0.y` baseline moves the train to the next minor, and a package that
was never released stable keeps the target `initialVersion` whatever its bump, so for it the train does not move; the
engine moves it to `1.0.0`.

## 2026-12-19: External executors, and the runtime of a frame

Section 28.1 said there was no second worker product, while `dispat miner` runs command tasks for an orchestrator
over Git refs outside the section 28 ledger. Section 28.1 now confines that sentence to its own nodes and admits
external executors through another transport, never together with choreographers. Section 28.11 states the optional
profile as far as it is settled: the orchestrator's sole authority, the signed offer and the single committed tree it
fixes, signed evidence under a reserved ref namespace, pinned identities and the approval's deadline, the verification
of a result and the narrow local fallback. Settlement, rewards, quorums and reputation are named as outside the
specification, because that mechanism is still changing. The planning envelope of section 28.3 now fixes the runtime of
every command-bearing part of a frame, a host or an image by digest, a mutable tag resolved once by the orchestrator,
and makes it part of the frame's identity, as the assignment frame already carries it. Vectors 57 and 58 cover the
refusals.

## 2026-12-19: A breaking change moves every prerelease train, also at major zero and with no stable release

The owner's rule is that a breaking change arriving mid prerelease train moves the whole train. Checkers A and C found
two places where the text did not. A package never released stable has the virtual baseline `0.0.0`, and sections
12.5 and 13.9 gave it the target `initialVersion` whatever its bump, so `0.1.0-rc.2` plus a breaking unit gave
`0.1.0-rc.3`. And a depth-1 version group at major zero under `preserveMajorZero` remaps `major` to `minor`, which moves
no part of its shared prefix, so the group did not engage: the breaking member went to `0.4.0-rc.0` alone. Section 11.4
now keeps `initialVersion` for the first prerelease, a breaking unit in the first window included (#63, #75), and moves
the train once a breaking unit arrives after that first prerelease: to `applyBump(initialVersion, major)` under section
12.6, the next minor with `preserveMajorZero` and `1.0.0` without it, counter reset; a further breaking unit continues
that train. Section 13.9a engages a group whose members are on a prerelease train when a member's breaking unit
arrives, also where section 12.6 remaps it below the shared prefix, so every member moves (#155, #156). Section 11.4
now also lists exactly where a breaking unit moves nothing: a train already at the target it implies, a unit a cancel
discarded before any prerelease carried it, a package the unit does not reach, and a package that does not take the
version (a held or sparse member, an exact `Release-As`).

The engine applies neither `initialVersion` nor `preserveMajorZero`, a listed deviation: its first version comes from
`0.0.0` by ordinary bumps. For a breaking unit arriving mid-train it moves a never-released package to `1.0.0` and a
depth-1 group at major zero with every member to `1.0.0`, which is what the text now says for an implementation
without `preserveMajorZero`; tests pin both. On the repository's `rc` branch `contracts/sonic` carries a genuine
breaking unit after `0.1.0-rc.0` and plans `1.0.0-rc.0`; with `preserveMajorZero` the text would give `0.2.0-rc.0`.
The WolframScript block gained the case of a package never released stable, over every train of up to four events,
both ways, against the earlier text, a first cut that moves and a target moved by every breaking unit, and the depth-1
group, against members versioned alone. The constant conjunct of the earlier major-zero check is gone.

## 2026-12-19: A cancel never revives a unit through a stable release, and the order in which versions are given up

Round 11 kept a cancel in effect past a prerelease cut with it, but `discharged` still counted a unit as released once
the package had released past its commit on the stable line, so the next plan at the same `HEAD` after a stable release
cut with the cancel bumped the package's consumers by the cancelled unit, against section 13.5a, vector 44b and #134.
`discharged` now asks of every release tag, stable or prerelease, read by ancestry, whether it shipped the unit before
a cancel, and the engine does the same; a cancelled unit is no contribution after any later release. A cancel's barrier
over units a prerelease carried keeps them and now reports `W171`, also where it discards other, pending units, so a
partial cancel on a train is not silent; vector 45, section 10.3's consequences and the purposes of section 10.1 say
so. Section 13.5a states that a propagated contribution a prerelease carried is released too, which the engine already
counted toward the train.

Section 19.3 now says exactly how picked-up versions are given up: by dependent in section 19.2's order and, for one
dependent, by provider in that order (#99e; 968 of 19,278 plans at three packages differ by key with the take-back
pass below, 1,240 without it), while the run's
fixed edges, publication, propagation, blocking and build waits, do not already lead from the provider's record to the
waiting step, which settles the three readings of "that order" and section 13.11's sentence for a blocking kind
outside the publication order. Versions given up are taken back at the end wherever their waits then close no cycle,
which removes the case of both versions given up where one sufficed (#99f); the engine does both. The engine counts a
version stage's wait even where its frame would speculate, an over-approximation section 19.3 now allows and the
corrected counts above measure. Records an owner chains in advance follow a topological order of the task graph,
normatively. Section 28.6 defines a package's shared inputs as the `commit.include` paths and reads the ahead
preparation's exception for the lock file the same way as the comparison (vector 59). Section 28.3 names the build
definition among the refused forms correctly, makes an explicit host the same frame as no runtime, and makes a node
without runtimes refuse one; section 28.11 states the outcome of a task an executor never answers, the repository the
executor writes and why an executor's outputs carry no trust the project has not given. `E233` has a row in section 16.

## 2026-12-19: A moved train stays moved, and the engaged members of a group

Checkers C and A found that the rule of the entry before last let a depth-1 group at major zero under
`preserveMajorZero` fall back: after the move to `0.4.0-rc.0`, a member that had only ridden computed its next fix from
its own window, `0.3.1-rc.0`, below the prerelease it had published (`E195`), and the graduation fell below it too
(`E185`), because a depth-1 group's line at major zero is `0.0.0` and nothing engaged the group again. Section 13.9a now
counts one component further for a depth-1 group whose train has moved the minor at major zero: while the highest
member baseline is a prerelease with major `0` and a minor above the highest stable member baseline, the line keeps
that minor, so every member that took the move stays on it and the group graduates at the moved core (#155a). Depth 2
and 3 and groups without `preserveMajorZero`, the engine's side, were never affected; the engine keeps the whole group
on `1.0.0-rc.N` and graduates it at `1.0.0`, and at `2.0.0` from a `1.3.x` train, which an integration test now runs
through the rider's fix and the graduation. The group's moved target is computed from the highest stable baseline of
the engaged members, the members whose baselines are prereleases of the train; a member resting on a stable version is
not pulled onto it. A breaking unit is a surviving `major`, direct or propagated; the first prerelease tags of a
package that cut two first prereleases on parallel branches are both first. `W171` names what a cancel keeps of the
window that a release shipped, a merged branch's stable one included; `W170` remains for a cancel with nothing left at
all, in section 13.4a and 13.5a's table as in section 10.5. Section 19.3 says that the versions given up are
irreducible but not always the fewest, and that two implementations that differ in counting a speculative frame's wait
may publish different ranges. The four dev-edge conjuncts reported in round 12 were lost: the edit was never
applied, and the check that passed ran on the unchanged block; they are added now. The WolframScript zero-group check
runs the second step, both ways of `preserveMajorZero` and mixed baselines; the source check compares with a replay,
negative cases included; the never-stable check adds the first-window case of #156.

## 2026-12-19: The folder a package holds

Verification pass 4 (F4-KEEP-1) ran a package `inner` whose folder lies in `host`'s while `host`'s publication command
ran. Section 28.6 says that a changed path belongs to the package with the deepest folder that holds it, but its
sentences on a command's window spoke only of the command's folder, and the engine read them as the whole folder:
every capture taken while the command ran kept that folder as the command's revalidation read it, nested package
folders included, and every check took a path there for the command's. For a package at the repository root that was
the whole repository. `inner`'s version frame wrote its manifest while `host`'s command ran, and `inner` was built from
a snapshot without its version edit (`E227`); with `host`'s command waiting for `inner`'s publication, `inner` was
published and tagged before `E234` reported it. Section 28.6 now states once that wherever it speaks of a package's
folder as written, kept or taken by its writers, it is the folder the package holds, without the folders of the
packages nested in it, which a capture reads as any other package's and no window takes for the command's. Section
28.3's capture sentence names that folder, section 19.2a's argument for keeping a nested speculative stage waiting
no longer rests on the outer command's window, and vector 19h states the nested case. The engine defines the held
folder once (`execution.HeldFolder`), and the integration test `TestExecutionNestedPackageFolderIsNotTheHostCommands`
runs both orders, overlap on and off, a root host and three levels. The WolframScript folder checks had one folder and
modelled no nesting; a check of a host and a nested package now enumerates the nested package's frame and build and a
foreign write around the host's command, with the whole folder kept and taken as its negative control.

## 2026-12-19: Where a polyrepo tag is read for a cancel, and the dev-cycle checks

Section 13.4a's `shippedBy` read every release tag of a package by ancestry but did not say in which history. The
engine first read a polyrepo package's tags only at its stable and published boundaries, then only in the
repositories its windows cover; both refused a train with `E195` when a unit that `beta.0` shipped was cancelled
afterwards, in the package's source or in the control repository. The section now says that a tag is read in the
history of the unit's repository: at its own commit where that repository owns the package, otherwise at the revision
of that repository the release incorporated, as section 27.6 proves a consumer's boundary, and not at all where
nothing proves one. A member of a version group reads its own tags alone, wherever its siblings live; the polyrepo
fixture has a single package, so no test runs that case. Vector 29 of section 27.10 states the control-repository
case. The WolframScript section 19.3 checks had no version stage and no build wait, so the give-up order of #99e and
the take-back pass of #99f were pinned only by engine unit tests; a check now plans them, the first pass for
dependents with a cause of their own and the manifest-order case, and two checks run every case of two packages and
the three-package cases with every dev pickup and build or none relations for the two properties section 19.3
states: the waits kept close no cycle of their own and no version given up can be taken back alone. Ordering by
provider, one pass for every dependent and no take-back pass each misplan a vector, and the last fails both
properties. Checker B could break no conjunct of the normative-reading check alone with the line on a provider
depended on only over a dev edge; it is the only line that fails where dev edges count as blocking in the bad set,
which the comment now says.

## 2026-12-19: Runtimes bound by protocol version

Section 28.3's requirement that a node without runtimes refuse a frame naming one bound no earlier binary, which
decodes such a frame and runs it on its host. The engine now ties runtimes to coordination protocol 5, the first whose
readers run them and which every earlier reader refuses before any effect: a frame that names an image or a build
definition is bound only under a bootstrap of protocol 5 or later, and an assignment offered under an earlier protocol
refuses it and releases its slot. Section 28.3 and vector 57 state that rule.

## 2026-12-19: Settlement transactions and a continuation claim for the distributed hand-off

A chain hop of a distributed run cost about 185 ms on the measurement VM, and seven durable writes lay on it in
sequence: the node's output ref, the Result's acceptance, the terminal, the package settlement, the successor's
preparation, the claim, and the node's pending ref. Each write of the first node cost 12 to 17 ms. Two rules of
coordination protocol 5, still unreleased, shorten it; an earlier reader refuses a protocol 5 run before any effect,
so no new protocol number is needed.

Section 28.4 now lets several consecutive transitions share one same-repository transaction, each remaining its own
signed event whose parent is the previous record of the chain, pushed atomically with a lease on every ref, visible
all or nothing, decided by one listing where the push's outcome is unknown (refs partly moved latch the fault) and
advancing nothing where a lease is refused. Every ref at its prior object settles that a transaction did not land
only after a definitive refusal: after a lost reply the receiving side may still complete the push, so the
transaction stays pending, the fault latched, and only the same commits may land; a ref already at the transaction's
new object is not lease-checked, so a retry of the same push completes it.

A final Result is settled in two such transactions. The first design put the acceptance, the terminal, the package
settlement, the preparations it makes ready and the continuation into one, and was rejected when the engine was
built: the package settlement carries the outcome of output admission and the release executor's status for the
package, both known only once the Result's outputs are installed in the first node's checkout, and the outputs may be
installed only once the acceptance is durable, so no chain could hold both the acceptance and the settlement. The
first transaction is the acceptance and the terminal; then the outputs are installed and admitted and the outcome
settled exactly as with single writes; the second, the package settlement transaction, is the settlement, the
preparations of the tasks it makes ready, only where the task succeeded with admitted outputs and no package fails
or is blocked, and at most one continuation claim. A refused second transaction writes the settlement alone. One
sentence changed: "A terminal event becomes visible only after attempt retry/finality and result durability settle;
a raw failed attempt cannot release a successor." now reads "A terminal event becomes visible only once attempt
retry/finality is decided and the Result's output is durable and verified; it MAY become visible in the same atomic
ledger transaction as the Result's acceptance, never before it. A raw failed attempt cannot release a successor."
The output's durability is verified before the first transaction is built and the terminal is visible no earlier
than the acceptance, so nothing a reader relied on moves.

Section 28.3 gains the continuation claim. A proposal of the same node accompanies the Result's submission, in a
form the implementation chooses so that a first node that does not decide continuations still reads the Result (the
engine sends it beside the Result document, which is decoded strictly). It is decided after every proposal that
reached the first node before the Result, at the tip of the package settlement transaction, by the ordinary claim
rule with only that transaction's events exempt from the stale test, naming only the one task the transaction makes
ready or the node's deterministic share, with an input identity that the first node binds in the claim (below). Four
consequences of the split are stated: the acceptance and terminal name the finished task and are no dependency of
the continuation; its capacity is read at the second transaction, since the terminal released the slot in the first
and a proposal decided in between may take it, which then refuses the continuation as over capacity; a continuation
refused when the first node's bounded hold of the answer ends is refused by a ledger event made durable before the
answer, so no later package settlement transaction can carry it; and where the terminal does not decide its package
alone there is no second transaction and the continuation is refused. Two sentences changed: "so the claim event's
parent is the head it was admitted at" is followed by "For a continuation claim written inside a package settlement
transaction (§28.4), the head it was admitted at is the previous record of that transaction's chain."; and the
reader rule "no dependency event lies between them" adds "(for a continuation claim, none between that position and
the package settlement it names, which its transaction's later events up to the claim, all preparations, follow)". A
continuation's own preparation lies between its bound position and its claim, so a reader that could not identify
the transaction would refuse a claim the first node admitted, and a node that lost its answer would read that
preparation as overtaking its proposal; the claim names the package settlement, the first event of its transaction,
and that is the only thing that distinguishes a transaction on replay.

A continuation cannot be built exactly as an ordinary proposal, as the first version of this entry said. An ordinary
signed proposal binds its input identity: the ready inputs digest, computed from the predecessors' terminal commits,
and for a compiled task the bindings to the predecessors' results and to the prepared input. The node sends its
continuation with its Result, before the first transaction writes the finished task's terminal and before the second
writes the successor's preparation: the terminal does not exist yet, and the proposal is signed, so the first node
cannot fill the values in either. Only a task already ready and prepared before the Result could be proposed in
full, exactly the case with no gain on a chain. A continuation therefore leaves its input identity unbound under a
signed continuation marker; the first node binds the identity in the claim from signed state at the second
transaction's tip; a reader derives the inputs digest itself from the predecessors' terminals for a claim that names
its settlement transaction, and only for such a claim; the prepared input is bound in the assignment, and the node
verifies both before it confirms its pending ref. The two forms are kept apart in both directions: an ordinary
proposal without its identity is refused, a continuation document is never admitted by the ordinary claim path, a
claim that names a settlement transaction carries a continuation document and one that names none does not. The
sentence "built exactly as an ordinary proposal and bound to the node's feed position before it sent the Result" now
reads "bound to the node's feed position before it sent the Result", followed by the rule above. The reason a
refused continuation signs is informative: one refused at the second transaction's tip is written after that
transaction, whose preparation follows its bound position, so it may be signed as stale; a continuation whose
outcome is not yet known, as while the second push's outcome is unknown, may be answered as unsettled, and the node
submits again; an undecided proposal for the same task that reached the first node earlier makes the continuation
refused as busy.

A node whose slots are all in use could never send a continuation: the finishing task's lease is released only at
finality, after the Result's answer, so a one-slot node never has room for the intent the continuation binds.
Section 28.3 now lets that intent take over the weight of the finishing lease while the same node still holds it,
the finishing command has ended with no process left and the Result is prepared; the node's used capacity grows only
by the excess of the successor's weight, the shared weight is counted once in every count of the slots, the
reopening of the slot ledger after a crash included, releasing either lease frees only what the other does not hold,
and no two commands run on shared weight. Rejected: releasing the finishing lease when the Result is sent, which
would free the slot while the Result's outcome and its retries are still undecided, and counting the shared weight
twice, which refuses the hand-over on every node without a spare slot. The engine side of the hand-over was not yet
built when the rule was written.

Continuations and the claim's reference to its settlement transaction ship inside coordination protocol 5, never
released: an earlier release refuses a protocol 5 bootstrap, and intermediate development builds are no supported
pairing. Ledger and feed readers decode records, events and pages strictly, so section 28.3 now says that any later
addition to an event needs a new protocol version.

Rejected: one transaction for the whole hand-off (above); a continuation for any ready task, which lets a busy node
take an idle node's share of a fork; deciding Results ahead of proposals that arrived earlier, which lets a
continuation beat another node's earlier proposal; exempting every event after the continuation's bound position
from its stale test, which admits proposals the ordinary rule refuses; and a speculative start of the successor
before its claim (the design note's B3), which was not approved and is not stated. The WolframScript block was
re-derived for two transactions: nodes of one slot under every interleaving, with every outcome of both pushes in a
pair and a chain (213 and 408 states, 77 and 157 observable ledgers), a join (837 states), a fork for one node, a
free task beside a held one for fairness, and one node that claims a free task between its two transactions for
capacity (442 states). Every invariant holds, at every replay prefix and between the two transactions, every Result
recovers from a crash before, between and after them, and each of ten broken rules is rejected. A Python port gives
the same state counts for the pair, chain and join models; it was written from the WolframScript, so it is not
independent. The input identity was then added to the model: every claim binds the identity of its predecessors'
terminals, which a reader derives for a claim that names its transaction; with every form a node may send, an
ordinary proposal without its identity, a continuation document sent to the ordinary path and a continuation built
as an ordinary proposal, the pair model has 651 states and 119 observable ledgers, a reader refuses each of 206
claims whose identity was changed and each of 98 whose document was swapped for the other form, and the chain and
join models bind the derived identity in every claim. A node-side model of the lease hand-over covers six
configurations of slots and weights, a crash and reopening at every state, finality before and after the
continuation's answer, and every answer; the used capacity always equals the weight held, shared weight counted
once, within the slots. Each of five broken identity rules and two broken lease rules is rejected.

The engine was then built and tested against this text, and where it found the text short, section 28.3 changed. "A
claim that names a settlement transaction MUST carry a continuation document, and a claim that names none MUST NOT; a
reader refuses either otherwise." now says "a reader of the claim's document refuses either otherwise, and a node
settles its continuation only by a claim that names a package settlement transaction it has read": a node's feed
reader never reads other nodes' claim documents, so the document test cannot be what a node relies on, and the node's
own rule is what keeps a claim of its task that names no package settlement, an ordinary claim among them, from
settling its continuation. The busy rule named only an undecided earlier proposal for the continuation's own task.
The engine found that an earlier proposal of another task, still undecided while the package settlement transaction
was built, could lose the node's capacity or the run budget to a continuation that reached the first node after it,
against the arrival order the paragraph states; the continuation is now refused as busy also where such a proposal
needs node capacity or run budget that admitting the continuation would leave short, and with room for both it is
admitted.

Two refusals were added. A continuation MUST NOT name a task with a virtual predecessor: a virtual task has no
terminal in the ledger, so no reader derives the inputs digest the first node would bind, and every reader would
refuse a claim the first node wrote. Nor a task whose input identity is the pinned source snapshot set: its proposal
binds the node's own derivation of the task's bindings, which a continuation leaves unbound, so the first node could
bind nothing the node had derived. The first node refuses both and writes no claim. The ordinary claim rule's "it is
unclaimed and eligible for the node" now reads "it is unclaimed, not offered to another node, and eligible for the
node", which the engine already enforced for every proposal. A consequence the engine work reported and the text
leaves as it is: in interpretation without a native-writer task every task's input identity is pinned, so no
continuation is admitted there.

Section 28.3 also states the hold of a node's feed read for preparations, which the text did not mention. The first
node signed the execution start before it started preparing the tasks without predecessors, and only a task's end
counted as an event that makes a preparation due, so a node whose held read returned the start proposed such a task
before its preparation and was refused as stale, a second round trip for its first task. The execution start now
makes those tasks ready for the hold, within the same bound, and a read from a position after the start is not held
for them (vector 56).

The model gains the arrival order of a continuation against an earlier ordinary proposal, by an enumeration of its
own: 1800 configurations of slots, budget, weights and of the proposal's task, node and budget, in each of the six
orders of the two arrivals and two decisions. A proposal that arrived first gets what it gets when decided before the
continuation, and with room for both, in 17 configurations, both are admitted; the busy rule for the same task alone,
without its node half, without its budget half, and a rule that refuses a continuation for any earlier undecided
proposal are each rejected. Virtual predecessors and pinned input identities are not in the model, whose tasks all
have terminals and prepared inputs; the engine's tests pin those refusals. The join model's single check took 151 s
of the 180 s each check may take under Mathics; it is now five checks over one breadth-first exploration, by level,
which together hold its 837 states and 363 observable ledgers once each and test each as before.

The engine then built the lease hand-over, and what it found changed section 28.3 three more times. A node whose
first node stopped while it held the answer could never settle its Result: in the engine test that kills the first
node while it writes the package settlement transaction, the node, which never got the answer, ended with its Result
unsettled although the ledger had accepted it. The first node answers a Result only once its acceptance is durable,
and with settlement transactions the acceptance and the attempt's terminal land together, so the signed ledger
already holds the answer. A node MAY now settle its Result from the ledger, by the acceptance and the decision of its
attempt that follows it and names it, and its continuation by the claim or the refusal event that binds it; it treats
the continuation as not admitted only once the ledger holds the whole package settlement transaction without a claim,
or shows that none follows the terminal, or the run is sealed, because only that transaction can carry the claim.
Releasing the continuation at the terminal was rejected: the claim is written after the terminal. Requiring the
decision as well as the acceptance is stricter than the first node's own answer where the two are written singly;
that costs waiting, never a wrong receipt.

The share rule counted every task a settlement makes ready. A release build's settlement makes ready only its
package's publication, a first-only stage the first node runs itself, so the rule required the continuation to name
the publication, which no node can claim, and no continuation from a release build could ever be admitted. Only tasks
a node can claim are now counted; first-only and virtual tasks are not. The first node also admits the node's share
where exactly one claimable task is made ready. A node whose feed has not yet shown that the readied task's other
predecessors ended does not see that task as ready and names its share, which is its own as for any ordinary pick, so
admitting the share closes that lag without taking an idle node's share. A node names the readied task where its feed
shows it, and sends no continuation whose task's preparation is neither in the ledger nor in the settlement, which
the first node would refuse.

A refusal that the first node decided when its hold ended was written under the request's context, which the node's
disconnect cancelled, so the refusal was lost and a later package settlement transaction could admit a claim for a
node that never got the answer. The text already required that refusal: where the hold ends first the continuation is
refused, by an event durable before the answer, so that no later package settlement transaction carries the claim,
whether or not the node still waits. Only the engine changed, writing the refusal under a bounded context of its own,
and vector 62 now states the case of a node that restarts during the hold.

As built, the hand-over keeps both leases as ordinary lease records with their real weights, and a record beside them
names the pair; every count of the node's slots subtracts the smaller of the two weights once per record, and
releasing either lease removes the record with it. A lease takes part in one hand-over at a time, which section 28.3
now names among the hand-over's conditions, so a chain hands over one hop at a time and no weight is shared twice.
The slot ledger's format is the implementation's, and the specification does not describe it. dispat's slot ledger
carries a new summary version while it holds a hand-over record and its earlier version again once the last record is
gone, so an earlier release, which does not know the new version, refuses such a ledger before it counts or runs
anything, instead of counting the shared weight twice or freeing it twice, and serves on the ledger again once the
hand-over has settled. An integration test runs the previous release candidate on a ledger with a hand-over and
checks both, the ledger's bytes unchanged by the refusal.

The model gains both rules. Over the pair model with every outcome of both transactions (213 states, 77 observable
ledgers), a node settles its Result from the ledger exactly where the ledger shows its acceptance and the terminal
that names it, never one the ledger does not accept; in every state of that model where the first node may stop,
every Result whose acceptance is durable can be settled, because the model writes the acceptance and the terminal in
one transaction, and a continuation is decided once its package settlement is in the ledger; and
in every state where the first node may still admit a continuation, the node's ledger rule still holds it. Releasing
the continuation at the terminal breaks the last; settling on the acceptance alone breaks only the rule's own
condition, since the decision is the conservative half. The run seal is not in the model. The share rule is checked
by an enumeration of its own, because every task of the explored models is claimable: 256 configurations of what a
settlement makes ready (no, one or two claimable tasks, with or without a first-only and a virtual task), of the
tasks already ready, of the finishing node and of a node feed that lags. The first node admits only a claimable task,
a task already ready only as the node's own share, and the task the node names in every configuration without lag,
the 12 release-build configurations included, and with lag wherever the node's share agrees with the first node's.
The earlier either-or rule over every task made ready admits no continuation in a release-build configuration,
admitting any ready task takes another node's share, and the either-or rule over claimable tasks refuses a lagging
node's share.

## 2026-12-20: Corrections from the third check of the hand-off text

The busy rule of section 28.3 was written per proposal: a continuation was refused where "a proposal that reached it
earlier is still undecided ... or needs node capacity or run budget that admitting the continuation would leave
short". Read that way, two earlier proposals that each leave room for the continuation, but not together, let the
continuation in and one of them lose its claim, against the arrival order the paragraph states. The engine always
summed the undecided earlier proposals, and the text now says so: the proposals that reached the first node earlier
and are still undecided "together need" the capacity. The model's arrival-order check had one earlier proposal and
could not tell the two readings apart; an enumeration with two earlier proposals (80 configurations, 30 schedules)
now passes with the summed rule and fails with the per-proposal reading in 13 configurations, and vector 61 gains the
case. The arrival order is kept for ordinary proposals only, as the engine and the model keep it: two continuations
for the same task are decided at their own package settlement transactions, so the one written first is claimed and
the other is refused, whichever reached the first node first. That costs the later continuation a refusal and never
a second claim, and the text now says so in one clause instead of promising an order it does not keep.

The same paragraph said a continuation is decided "only after" every ordinary proposal that reached the first node
before the Result. The first node decides it at the tip of the package settlement transaction, while such proposals
may still be undecided, as though after them: it never takes the task, node capacity or run budget that they need, and
the share is computed with their tasks still unclaimed. A later correction of this date says so, and vectors 61 and 62
say "decided" where a refusal signed as stale writes no event.

The share rule said a continuation "never takes an idle node's share". That holds for the share alternative only:
the share never gives a continuation a task that it assigns to another node and not to the continuation's node (where
fewer tasks are ready than nodes, several nodes' shares name one task). The other alternative, the one claimable task
the settlement makes ready, may be another node's share at the tip: in the model's share enumeration, 40 pairs of a
configuration and an admitted task are exactly that. It is harmless, because no node could propose that task before
the transaction that settles the continuation's own Result, and the text now claims only that. The model's share
check restated the naming rule and could not fail under it. It is replaced by a property checked over the two-node
fork that the block defined and never used: within its first nine levels (375 states, task 1's package settlement
reached in every state), none of the 40 admitted continuations takes a task the share assigns to another node and not
to its own, unless its transaction makes that task alone ready; a continuation naming any ready task breaks it. The
one-node fork is dropped.

Design history said that "in every state where the first node may stop, every Result whose acceptance is durable can
be settled". That holds only where the acceptance and the terminal are written in one transaction, as the model writes
them. Where the first node writes them singly, its fallback after a refused transaction, and stops between the
acceptance and the decision of the attempt, the ledger shows the acceptance alone, and the node cannot settle its
Result from it: it keeps the prepared Result and its lease and submits again until a recovered first node answers, or
until recovery closes the run. That is a liveness gap of the singly written fallback, which costs waiting and never a
wrong receipt or a second command; the sentence above now says what it covers. An earlier build read only one page of
32 events after the acceptance, so in a busy run, where the two events were written singly, the decision was never
found; the node now reads to the head.

Four sentences of section 28.3 were sharpened against the engine. The ledger "shows that none follows its Result's
terminal" where that terminal carries its package's outcome itself or its task has no package: the engine's frontier
marks the package settled at such a terminal, and only there, so a node and a recovering first node judge it alike.
The model has no such terminal (every task in it has its own package settlement) and does not check it. A node reads
the claim at a ledger head at least as new as the one that showed it the package settlement, as the engine does by
reading its frontier before it looks the claim up, so a page that ends inside the package settlement transaction
never releases a continuation that the transaction claims. A node that finds a granted continuation's identity wrong
does not run the task, and the engine reports the attempt as failed before its inputs under `io-integrity`; the text
said only that it "reports the mismatch", and now says that the task's retry rule then decides, so that without an
attempt left the task fails. A hold of the answer that ends while a package settlement transaction carrying the claim
is pending, or before the refusal is durable, ends in the unsettled answer, not a refusal. Vector 62 described a
first node that restarts and answers the resubmission; the command line's recovery closes an interrupted run instead,
and the vector now allows both: either way the ledger holds at most one acceptance, terminal and package settlement
for the Result and at most one claim, and no command runs twice.

The rule that a later field needs a new protocol version named records, events and pages, which ledger and feed
readers decode strictly. The run's other documents, its bootstrap, assignments and the frames they carry, notices and
acknowledgements, are decoded by earlier readers without refusing a field they do not know; such a reader ignores the
field, which is why a frame's runtime is bound under protocol 5 rather than added to the frame. Section 28.3 now says
both, so the reason for a new version is stated for the documents it concerns. Protocol 4, the interpretation
protocol that carries the pinned input identity, is now named once where the text spoke of "a coordination protocol
version that carries this pinned identity". A later correction of this date lists the documents completely, as
the engine decodes them: earlier readers also decode strictly the claim, Result and acknowledgement proposals, the
decisions and receipts, the join and drain requests and the graph and prepared carriers, and decode leniently the
bootstrap, the assignments and their frames, the reservations, notices and acknowledgements; a Result, acknowledgement
or cancel message is decoded strictly where a ledger reader verifies an attempt's finality by it.

The text said a reader checks that a continuation's claim is the last event of its package settlement transaction and
names its first event. Readers check that the claim names a package settlement, that only preparations lie between
the two, and that no dependency event of the claim's own lies between its bound position and that settlement; that the
claim is the transaction's last event and that the transaction was one push are not in the ledger, and no reader
checks them. A correction of this date says so, and says what that leaves to trust: a faulty first node could attach
a continuation to another Result's package settlement, or write a transaction's events singly, and readers would
accept the claim, while the node's own check fails and it reports the attempt as failed before its inputs, within the
trust a node already places in the first node. The same correction says what a node that reads the ledger for an
unanswered Result does: where it reaches the head first, the Result stays unsettled and the node submits it again;
where it reaches the run's seal first, the attempt was decided by an event that does not name the acceptance, and the
node does not settle the Result from the ledger. A lease granted to a continuation whose identity the node finds wrong
is released at the finality of the attempt the node reports as failed.

The held feed read was bounded only by "a bounded time the implementation documents". dispat holds only a read that
asks to wait for new events, for at most 150 ms after the feed holds an event past the read's position, and then
answers it with every event after that position, a stop or a cancel included. The text now says that much: only such
a read is held, the bound counts from the moment the feed has an event for it, and the answer hides none of the
events. It does not say that a position is held at most once: dispat holds each read request on its own, and a node
that reads the answer reads on from a later position, which is what keeps it from being held again at the same one.
Vector 56's held read now says that its first proposal is judged on the current state only where the preparations
are written within the bound and no other dependency event follows them. A later correction of this date counts the
bound from the moment the first node handling the read finds that the feed holds an event after its position, as
dispat does, and answers with the events after that position as many as a page holds: the hold still hides none,
since the node reads on from the end of the page.

Section 19.3 said that the versions given up are taken back "in the same order", after a sentence that names two
orders: the passes, dependents with a cause of their own first, and within each pass §19.2's order of dependents and,
for one dependent, of its providers. The engine and the model take back in the second alone, one §19.2 order over all
pickups, the two passes taken together. The readings differ: with packages 1, 2 and 3 in that order, only 2 with a
cause of its own, every version stage reading versions, 3's space building its consumers under `build`, and pickups 1
← 2, 1 ← 3, 2 ← 1, 2 ← 3 and 3 ← 1 (the dependent first), all five are given up; taken back by dependent, 2 ← 1 and 3
← 1 stay given up, taken back pass by pass, 1 ← 2 and 3 ← 1 do, and both outcomes are irreducible (checker B counted
16 such cases of 33,344 with two and three packages). The text now names the engine's order, and the model pins the
case, with a take-back in the order of the passes as its falsification. The model's exhaustive checks hold under any
take-back order (they test that the take-back exists, not its order); the order rests on the pinned cases.

Section 28.6 defined the folder a package holds by the deepest package folder that holds a path, which ties where two
packages have the same folder, and by the folders "lying strictly within" it, which leaves neither out. dispat has a
rule the text lacked: packages that share one folder hold it together (`ResolveHeldFolders`). Section 28.6 now says
so: each of them holds that folder, without the folders of the packages nested in it, and a path in it belongs to
each, so it is compared wherever either is relevant. Vector 19h gains the case, and now says that neither package
provides for the other, which its outcome assumes. The folder model has one package per folder and the nested block
two; a time line with two packages of one folder is not modelled.

Section 13.4a reads a polyrepository release tag for `C` only at a revision §27.6 proves, and said nothing where §27.6
proves none, although §27.6 otherwise fails with `E333` rather than guess. That is deliberate and now stated: such a
tag is evidence that a release shipped `C`, not a boundary the plan applies, so the plan leaves it out (dispat's
`releaseTagCommits` does the same). It is a limit: a release that did ship `C` with no checkpoint or explicit tuple
for `C`'s repository reads as not having shipped it, so a later cancel of `C` for `P` discards `C` as a source and
may leave `P` a baseline its window does not explain (`E195`). Recording the revision of every repository a release
incorporates avoids it. Failing with `E333` instead would refuse every cancel in such a workspace, including the many
whose units no release shipped.

## 2026-12-20: A continuation that is not valid never costs its Result

Section 28.3 did not say what the first node does with a continuation that is not a valid continuation of the Result
it accompanies: another node's proposal, one that names the finished task itself, or one that binds its input
identity. The engine accepts the Result as without a continuation and writes no claim
(`acceptResultDecliningContinuation`), so a misdirected or malformed continuation never costs a node its finished
work. Section 28.3 now states that rule: the Result is accepted and decided as without a continuation, the first node
refuses the continuation through the ledger where the proposal is otherwise the node's valid proposal, and otherwise
answers it as a first node that does not decide continuations. It also permits what the engine's receipt lookup
already does: a node MAY settle its continuation as refused where the ledger shows that the claim binding it proposed
can no longer be admitted, a stale refusal derived from the ledger with no event written; the entry of 2026-12-21, "A
second review of the hand-off against the engine", restricts that reading to a ledger head. Vector 61 shows both
cases. The unit tests `TestContinuationEntryAcceptsTheResultAndDeclinesAnInvalidContinuation` and
`TestContinuationAnsweredAsUndecidedReachesTheNodeAsNotDecided` check them; the pair model has no second sender of a
continuation and does not.

A correction of the same day narrowed the refusal to what the engine does. The first node refuses through the ledger
only a continuation that names the finished task and is otherwise this node's valid continuation, as vector 61 said;
any other one it cannot validate as this node's continuation of the Result, a task the run does not have included,
it answers as a first node that does not decide continuations. That refusal is signed as stale and derived from the
ledger, since the Result's acceptance and terminal name the finished task and follow the continuation's bound
position, so no refusal event is written. A valid continuation that the ordinary claim rule does not admit, such as
one for a first-only task, is decided and refused at the package settlement transaction's tip, and a continuation is
considered only with the accepted Result it accompanied: one that accompanies a Result the first node refuses is
dropped with that Result. Vector 61 gains the unknown task and the refused Result.

## 2026-12-21: The share leaves out a node held up by a longer task

Section 28.3 let the implementation document the share of the ready tasks among the nodes, and dispat took it among
every node that may run the tasks: the first of them took the head of the order, the second the entry half way down.
A node kept that place while it ran a long task. In the measured skew cell (two 4-second builds sorted before fourteen
0.1-second ones, two one-slot executors) the second long build was the busy node's share, and the other node ran every
short build first: the second long build started 3.3 to 3.7 seconds late in every run, 0.65 seconds slower than the
release before the held start read, which had started it at once only by the order its first proposals happened to
take.

The share is now taken among the nodes that may run the tasks less every node held up: a draining node, and a node
whose admitted claims not yet final leave less of its capacity than the first task in the order needs and to which no
claim was admitted after the claim the continuation's node held before the finished task's. The node choosing always
counts, so a node that hands its finished task's slot to its continuation counts that slot. Leaving out every node
without room was tried first and rejected: two nodes finishing short tasks in turn each saw the other busy and both
named the head, and a feed one claim behind turned that into a refused continuation on almost every hand-off (12 of 15
in the integration test). Counting from the claim before the finished task's tolerates that lag: a node busy with a
task begun after it is still counted, and the nodes keep their places. The price is that the second long task starts
after two short tasks rather than one. With three or more nodes, two choosing nodes with different previous claims
can disagree on a third node held up between them and meet on one task; that costs one refusal, as a lagging feed
does, and never a second claim.

The share decides only which task a node proposes first and which task a continuation may name; an ordinary proposal
of any ready task is decided as before, so no ready task is left without a node that may claim it, and a node with
room always has an entry. Nothing in a document changes and readers do not check the share, so no protocol marker is
needed: a node of the earlier protocol 5 builds against a first node with this rule names a share the first node may
refuse, and proposes as usual; released binaries are refused protocol 5 runs already. The model's new block checks
over 2,400 configurations that the entry is defined and is the head where no other node counts, and in a simulation
of two one-slot nodes whose simultaneous choices see one claim behind that nodes finishing in turn never meet on a
task while the second long task starts at step 2 and the run ends at step 10. Its controls fail: a node that does not
count itself, the share among every node (second long task at step 6, end at 12), and leaving out every node without
room or counting from the last claim (nodes in turn meet three times). Vector 61 gains the held-up case.

## 2026-12-21: A second review of the hand-off against the engine

A node MAY settle a continuation as refused where the ledger shows that its claim can no longer be admitted. The text
did not say where the ledger is read. A node's feed can return a page that ends inside a package settlement
transaction, after the preparation of the continuation's task and before its claim; the preparation is then a
dependency that follows the bound position and no claim is visible yet, so the rule would refuse a continuation that
the next page shows claimed. That claim would have no runner: the first node's pickup deadline releases it and the
attempt is lost, which with one attempt fails the task and its package. dispat derives the refusal only by looking
the claim up at a ledger head, and a transaction is one push, so no head ends inside it; the text now restricts the
rule to such a read, as it already restricted the release. In the pair model the rule, read at heads, refuses no
continuation in the 12 states where the first node may still admit one, and read from the 8 prefixes that end just
before a continuation's claim it refuses all 8.

## 2026-12-21: What the share's guarantee covers

Section 28.3 ended the share rule with "a task is so never kept for a node that runs a task begun before the
continuation's node began the last two tasks it ran, and two nodes that finish tasks of one length in turn are not
both sent to one task by a feed that lags one claim behind". A review against dispat's frontier found both halves
false beyond two one-slot nodes. With three one-slot nodes, two of them finishing in turn see a third, busy with a
long task, differently: one counts it, the other, one claim behind, leaves it out, and both name one task. With a
node of two slots the node finishing its second task counts from its own claim one step earlier and leaves out a
one-slot node the other counts. A node of two slots finishing an older task counts from the claim before that task,
not before its latest one, so it can keep the head for a node that runs a task older than its last two. On a node's
first finished task there is no earlier claim, and every node that was admitted a claim counts.

The text now states the sentence as a consequence for one-slot nodes only, with its limit: with a third node or a
node of several slots two nodes can be sent to one task, which costs one refusal and never a second claim, since the
first node admits one claim of a task. It defines what was left to reading: the claim counted from is the latest
claim admitted to the continuation's node before the finished task's claim, an earlier attempt of the same task
included, and where there is none a node to which any claim was admitted is not held up; a claim holds a node's
capacity while its charge is not released, which a contact loss does not do (the frontier released it there until
this round, and now charges each pickup as the first node does); the nodes counted are the signed executors of the
first task in the share's order, a listed executor that never joined included, and the continuation's node; and the
share's order puts prepared tasks alone where there are any, the longest chain of tasks first, then the name.

The model's share block models one node's choice: a static check over three nodes and a simulation of two one-slot
nodes. It does not model the first node, so not the agreement of the two shares at the tip; a unit test of dispat
feeds one event list to a node's frontier and to the first node's replay and compares what each node is charged and
whether it counts, through a contact loss, an older pickup's terminal, a pickup settlement and a retry. Nor does it
model a third node or a node of several slots, the cases above; the block's label now says that it checks one node's
choice. The skew integration test now also bounds the refused continuations at seven: the rule refuses one to five,
and leaving out every node without room refused nine to thirteen.

## 2026-12-21: A Result whose attempt the ledger decided without it

A node that got no answer for its Result read the ledger only after that Result's acceptance. Where the ledger held no
acceptance, because the attempt of the node's pickup was decided by another receipt of it, such as an earlier Result
or an acknowledgement, the node submitted the Result until its report budget ended and kept the pickup's lease until
its next start, and a restart kept it too where the ledger held no accepted effect of the pickup. Section 28.4 already
releases a pickup's lease by its exact signed finality; it now says that this is the terminal or retry-ready event of
the pickup's attempt whichever receipt it names, so the node stops submitting and releases the lease by that event,
also after a restart. A seal is still no evidence: the run is sealed only once every admitted claim is decided, so the
pickup's own decision precedes it and is the evidence. Where the ledger accepted from the pickup an effect other than
the one its decision names, only a faulty first node wrote both, and the node keeps the lease and says how the
operator frees it: check that no process of the task is left, then stop the node and remove its node-state folder.

## 2026-12-21: The completion-time objective over execution histories

Section 13.11 stated the expected completion-time objective as an integral of `D + E` against the joint law of
discovery and execution time on the selected longest path, and then in density form. The home page showed the density
form, which needs a law that real executions rarely have: a run served from the cache, a fixed delay or a finite set of
outcomes puts mass on points, and no joint density represents it. The primary statement is now one integral of the
completion time over complete execution histories, `min_{pi in Pi} ∫_{Omega_pi} C_pi(omega) dP_pi(omega)`. It holds for
discrete, deterministic, continuous and mixed laws alike, and `omega` now means one complete execution, whose timed DAG
is `H_pi(omega)`. The premises, the finite strategy set and the minimum outside the expectation are unchanged. Each
strategy has its own space of histories, so the section says that no joint law of different strategies is needed, and
compares the objective with the expected minimum only where one probability space carries every completion time.

The joint law stays as an equivalent summary. It is the image of the measure on histories, and since `D + E` is the
completion time of every history, both integrals are equal by a change of variables; the density form is its special
case where a density exists. The summary keeps the completion times and drops the rest of a history.

An integral over histories can be mistaken for a quantum path integral, so the section says that each is a classical
expectation: probabilities add, and no amplitudes or interference are defined. The resemblance to variational
principles in physics is an analogy. The optional WolframScript checks gained six checks of example laws (finite
histories, an independent and a dependent density, a law with an atom, the place of the minimum and the shared path)
and one arithmetic illustration of additivity against amplitudes. They pass in Mathics 9.0.0, run as a separate block,
and were not run in Wolfram.

## 2026-12-22: A receipt beside a release tag that is already finished

Section 19.4 removes a receipt once its release tag is in the authoritative store, but its first settlement case stated
that removal only for tag-only mode, and for release-commit mode only the retention of a local tag at a later commit.
The engine read the silence as a refusal of every tagged receipt in release-commit mode. A package whose publish stage
commits, tags and pushes itself has its tag in the store before its receipt is written, so a run stopped before
finalization leaves both, and every later run from a checkout holding the tag then refused to start.

The first case now gives release-commit mode three exclusive alternatives. With no prepared finalization or equivalent
evidence for the receipt, a tag whose local and remote peeled targets both equal the receipt's tag target removes the
receipt, and that tag is not written again. The authority is the verified remote tag, which the section already calls a
stable precondition; a local tag alone still is none. A valid finalization that covers every receipt of its planned head
and binds the receipt to the target the local tag names removes it through its own retry, provided the store holds no
such tag or holds it at that target; where the receipt names an exported commit, only that commit can be the target.
Every finalization for the receipt, durable evidence included, has to meet these conditions. Everything else retains the
receipt and starts no further publication. That includes a tag at the receipt's target beside a finalization that names
another target, is incomplete or cannot be verified: such a finalization is refused rather than ignored. Where it is a
local prepared one, a fresh checkout does not hold it and settles the receipt from the tag.

A removal that fails or is not reached leaves the receipt for the next run, and a finalization whose retry fails also
stops further publication. The removal drops the last sign that the run which wrote the receipt may have left other
writes undone, so the implementation should say so. The fourth case now says that it covers any other receipt, as the
third does, so a tagged receipt matches only the first. No conformance vector changes.

## 2026-12-25: The inert task branches while preflight is pending

Section 28.4 had the first node create the inert task branches "after the fixed graph is known and before the first
package frame", and dispat read that as after preflight: it pushed the branches, the fixed-size dispatch refs, the
signed ledger root with its roster and the graph root in one initialization once every node had answered its probe. On
the first node of a measured start, the probes are offered at 68 ms and answered by 120 ms, and the initialization then
takes another 38 ms before the run starts; part of it is the push of one branch per task, which needs nothing the probe
replies carry. The fixed graph and every reservation it names are known before the probes are offered.

Section 28.2 now permits the first node to create the inert branches and the fixed-size dispatch and index refs while
preflight is pending, and keeps everything that carries a frame or decides membership after a passed preflight: the
signed roster, the graph root, which holds the commands, the initialization-complete event and every participation
notice. No node claims or receives a task's commands before every initially admitted node has passed, which is what the
preflight sentence protects. The refs pushed early were already observable to a node of an earlier release, as the
empty slots before their notices, and such a node does not read task branches before a notice, so no protocol marker is
needed and the early refs authorize nothing (section 28.4 already says so of an inert branch). That a node of an earlier
release answers its probe the same way with the early refs present is an argument from reading its code; no test runs
an earlier release against them.

What is new is a run refused with refs left and no ledger. Section 28.4 now says that such a run has accepted no claim,
and that once every push of its inert refs has ended, the first node deletes the ones it created at their exact OIDs and
reports any whose push may still land. A push that has started is waited for, not stopped: a stopped push can still
land after the close has read the mailbox, and the close would then leave refs it did not report. A refused run that
had already attempted the ledger create is the same case only when the mailbox refused that create and an exact read
shows neither the ledger nor the graph root; an ambiguous create, or a read that cannot tell, keeps every ref for exact
recovery, as before.

A crash of the first node now leaves one kind of state that the order before the rule could not: no recorded ledger
root, with inert refs on the mailbox. Before the rule the ledger root was recorded first and the inert refs were pushed
with the ledger, so inert refs always came with a recorded root. The next run in the same checkout still starts from
the new kind, because the journal arms admission only after the notices, and so only with a recorded ledger root: it
finds the run's admission inert, deletes the run's authenticated probes, then settles the unstarted release lock and
starts, and the inert refs stay for the operator to delete, as after a crash during the probe round before the rule.
The probes go first so that no other run can take the lock while they still stand in front of its own probe.

dispat pushes the task branches and the slot roots in bounded atomic batches once the last probe is offered, beside the
reservation roots it already wrote then, and records them as owned refs before the push. After a passed preflight it
compares the reservations it pushed with the ones the fixed graph and the signed roster need, and refuses the run
before any notice where they differ or one is missing, since a pushed ref is never rewritten; then it writes the ledger
root, the graph root, the initialization-complete event and the notices as before. A refused preflight waits for the
early push within the close bound and deletes the probe refs and the early refs through the same leased cleanup, and
the next run starts without reconciliation; where the bound ends first, it reports the refs that may still land.
Vector 64 states the refused preflight, the refused ledger create and the passed preflight with two nodes.

The optional WolframScript checks gained an enumeration of one start with two nodes: every interleaving of the probe
replies (passed, failed or never sent), the early push (in flight, landed, refused, or ambiguous with refs able to land
later), the ledger create (landed, refused or ambiguous), one crash of the first node and the close of a refused run,
which waits for a push in flight. The order before this rule, modelled as dispat ran it (the ledger root recorded, then
one batch of the inert refs, the ledger and the graph root, and a close that keeps everything once that batch was
attempted; 75 states, 40 terminal), and the order with it (329 states, 174 terminal) hold every property: no notice
before a passed preflight, a settled push and a signed roster; no claim by a node that did not pass or before admission
is armed; no task text or roster before preflight passed; no initialization-complete event before the inert refs
settled; no closed run that leaves a ref it does not report; a closed run whose ledger exists keeps its refs; a closed
run with no ledger, no unsettled create and a settled push leaves no ref; admission armed only with a recorded ledger
root. The crash kinds are the ones the paragraph above names. Eight controls fail: notices once the early refs land,
the roster signed then, the graph root pushed with them, a close that keeps them after a refused preflight,
initialization-complete before they settle, a close that keeps them after a refused ledger create, a close that stops a
push in flight, and admission armed at preflight. The check does not model a third node, a second run on the same
mailbox (every branch is named by its run), a late join, the contents of a reservation, a ledger create that lands
after the close, the exact read after a refused create (taken as true; dispat keeps the refs where it cannot tell),
nodes of an earlier release, or anything about timing: what the rule saves is measured, not derived. Nor does it
model the next run itself (its deletion of the dead run's probes and its settlement of the release locks are checked
by dispat's code and tests only), a close whose bound ends while the push is in flight, the fallback where the early
push does not happen and the order before the rule runs (dispat's crash kinds are the union of the two orders, which
still adds only the kind above), a crash with the push in flight whose refs land afterwards (it leaves a kind already
in the set), or a create reported refused that lands anyway (the exact read is not exercised). The enumeration
passes in Mathics3 10.0.1, run as a block of its own; it has not been run in Wolfram.

## 2026-12-26: The chain topology is named chain

Section 27.11 and its conformance vectors now name the default link topology of `compute` `chain`; it was named
`minimal`. The shape it requires is a chain, a spanning path over the known enabled fleet. "Minimal" described a
property, the fewest links that connect the fleet, which the `star` topology has as well, so the old name did not say
which shape a fleet gets. Behaviour is unchanged: the topology still preserves existing links, joins path components
only at free endpoints, refuses a cycle or a branch, and proposes one joining edge per repair round. The earlier entries
keep the name they were written with.

## 2026-12-27: A roster member no link reaches is reported as W334

A linked composition walks the fleet links from the entry, so a roster member no link reaches from there takes no part
in the run, and nothing said so. A release started on the unlinked side of a one-sided link composed that repository
alone and could release a provider without reaching its consumer; only a configuration computation noticed. Section
27.11 now lists a third recoverable finding, `W334`: a roster member that some composed repository names and that no
fleet link from the entry reaches, unless it is excluded through `repositoryOverrides` or a link finding already names
it. It is reported once per member, with the rosters that name it, and the run continues. The registry in section 16
has the row, and conformance vector 34 covers the one-sided link from both ends. `verify-math.wls` models fleets as
link graphs, takes the reached set as the closure from the entry and checks the unreached set on five fleets and on
every two-sided link graph over four repositories with full rosters: a connected one reports none from any entry.

## 2026-12-27: A bare ssh account in a link URL is accepted

Section 27.11 refused any link URL carrying user information, because `.gitmodules` is committed and pushed. That also
refused `ssh://git@host/path` and `git@host:path`, the usual spellings of an ssh remote, where the user part names the
account that logs in and holds no secret. The rule now refuses what could be a credential: any password, any user part
of an `http` or `https` URL or of any other scheme but `ssh`, a value that states a scheme but cannot be parsed, and an
scp-form value with a password. A bare ssh account and a local path are accepted, and the refusal does not repeat the
password. Conformance vector 24 says both halves. `verify-math.wls` models the rule as a predicate over the scheme, the
user part, the password, whether the value parses, the scp form and a local path; it checks the whole table of 34 rows
and the twelve cases the implementation's test pins, and shows that the earlier reading refuses the bare account in both
spellings.

## 2026-12-27: The mathematical checks count their passes and run whole in Mathics

`verify-math.wls` stopped at its first FAIL and in Mathics 3 10.0.1 never reached its end, so each check was run as a
separate copy. Mathics counts every evaluation of a variable whose value is not a literal against `$IterationLimit`,
resets the count only once per top-level statement, and past the default 4096 abandons the whole statement, printing
only `$IterationLimit::itlim`. A check inside such a statement prints neither PASS nor FAIL. The settlement, input
identity, continuation claim, settlement from the ledger and share blocks (from f4508bc3 on) and the claim admission
block (8bde8a03, 6ebd0fd5) were run in Mathics with a raised iteration limit that was never in the file, so the
committed file printed no PASS line for them at the default limit; run with only the limit raised, all 31 of the
settlement to join model checks pass. No claim was false. The limit is now raised at the top of the file, with the
reason. Every check that passes is counted, a failing check is reported and the run goes on, and the last statement
counts the checks in the file's own text: it prints the final line only when every one passed, and otherwise the
number passed and exits non-zero. A check made to hit a tiny iteration limit turns the run red. No check changed.

## 2026-12-27: Sign certificates for the symbolic checks

Twelve checks of `verify-math.wls` used `FullSimplify` with assumptions or `Reduce`, which Mathics cannot decide: the
weighted slot capacity, the work and span lower bounds, the Graham step and expression, uniform-speed scaling, the
work/span crossover, the serial setup tail, the exact improvement of one more host, the shared bottleneck bound, the
transfer-delay path bound, and the one-provider savings under build and none. Each now states the same claim for every
real value in its domain by sign certificates: the claim is split into cases, each written as a substitution by
nonnegative or positive parameters, and over a common denominator a rational function of such parameters with no
negative coefficient is nonnegative everywhere; a Max or Min is resolved only where one argument is certified to
dominate. The comments say why the cases cover the domain. Beside each, except the two savings, which the existing
integer-grid check already decides again, an exact grid evaluates the claim as written. Mathics's `Expand` does not
merge equal ceiling terms, so the improvement check names each ceiling first. The checks pass in Mathics 3 10.0.1,
and a mutated statement fails for each. No claim changed.

## 2026-12-27: Every mathematical check reports through one guard

The bounded DAG enumeration and four claim admission checks in `verify-math.wls` now use the same counted guard as
all other checks. A statement abandoned before its assertion can no longer leave an unconditional pass behind. The
three-run check counts a pass only when all runs complete and, at full depth, their state and outcome counts match the
Python mirror. The expected count comes from the source's check calls. A source read or count failure exits non-zero.
No mathematical claim changed. Focused checks in Mathics 10.0.1 passed, including controls for the abandoned statements
and the unreadable source. Wolfram was outside the verification scope.

## 2026-12-27: A negative control for the shared bottleneck bound

The shared bottleneck check in `verify-math.wls` (block 17) keeps its two sign certificates and exact grid. It now also
checks an overlapping schedule in which elapsed time bounds the work divided by rate and the span separately, while
their sum exceeds elapsed time. The claim is unchanged. The check passed in Mathics 10.0.1, and replacing the maximum
with the sum failed. Wolfram was outside the verification scope.

## 2026-12-27: Independent time bounds for long finite enumerations

The bounded list-scheduling check partitions its DAGs. Blocks 24, 26 and 42 partition the release graphs and
settlements by package count, edge set and own causes. Waiting depends on the failure set and the graph, while the
work and span comparisons share identical settlements. Block 43 partitions the owner durations by publication and
slot counts. It and the other owner makespan checks reject incompatible command and preparation placements before
placing records. If the earliest possible record ends already exceed recording capacity, later records cannot make
that placement feasible. The actual record choices still face exclusivity and capacity, with capacity checked where
occupancy can increase. No claim changed. Focused cases passed in Mathics 10.0.1. Wolfram was outside the verification
scope.

## 2026-12-27: Explicit devDependencies cycle checks in Mathics

The two devDependencies enumerations in `verify-math.wls` (blocks 39 and 40) now evaluate each case explicitly,
in bounded batches, because Mathics can crash when `AllTrue` calls the nested local cycle evaluator. The same 576
two-package and 512 three-package cases passed in Mathics 10.0.1. The no-take-back variant failed both enumerations
and the controls for ordering and take-back still passed. No claim changed. Wolfram was outside the verification
scope.

## 2026-12-27: Bounded batches in the claim admission search

The claim admission search in `verify-math.wls` gives each consecutive batch of 64 states and each depth's
visited-set update a 170-second bound. Mathics timed out when the bound covered a whole configuration.
Each depth still expands the same ordered frontier, so the first rejection witness and the state and outcome
counts are preserved. The six-level B search and focused witness and evaluator-failure checks passed in Mathics
10.0.1. No claim changed. The checks have yet to run in Wolfram.

## 2026-12-27: Bounded batches for the trusted folder writer checks

The five trusted folder writer enumerations in `verify-math.wls` now construct their timelines under a bound and
evaluate them in consecutive batches of at most 64. Each batch keeps the original 180-second ceiling, and the
check confirms the same ordered partition and counts of 1,130, 525, 944, 500 and 878 before traversing it. A
missing, malformed or unfinished batch fails its original assertion. The timeline lists are local to each
enumeration. The checks establish the same claims and retain the existing controls and final count. All six
focused folder checks passed in Mathics 10.0.1. Wolfram execution is pending.

## 2026-12-27: Claim search scratch values in Mathics

The claim admission enumeration in `verify-math.wls` releases scratch state when a call completes or unwinds.
The successor builder still uses fresh names for its mutable lists, with their values scoped to the call.
The search releases each raw successor layer after its visited-set update. Focused Mathics 10.0.1 probes
matched the original ordered states, outcome counts and first rejection witnesses. Failure controls verified
that aborts, timeouts and evaluator messages propagate. No claim changed. The focused checks passed in
Mathics 10.0.1. Wolfram and the full-depth replay are pending.

## 2026-12-27: Configurable limits for the mathematical verifier

`verify-math.wls` reads `DISPAT_MATHICS_TIMEOUT_SECONDS` as a positive decimal
integer. An explicit value governs every timed guard. The default is 180
seconds, with the existing 170-second bounds for claim search batches and
visited-set updates. The bounded-width assertion now reports its inner
`$TimedOut` result directly. Focused Mathics 10.0.1 checks covered matching
results with the variable unset, an explicit override and forced timeouts.
The mathematical claims and enumeration are unchanged. Wolfram execution is
pending.

## 2026-12-26: A claim held ahead

In `compilation` a node's next task started 42 to 61 ms after its previous build ended (89 ms in the ladder cell),
where a single-machine scheduler takes 7 to 11 ms. Most of that time lies between the end of one command and the
grant of the next claim: the outputs are captured, the Result is packed and sent, the first node accepts it and settles
the package, and only then is the continuation decided and answered. The continuation already overlaps the claim with
the Result; it cannot overlap it with the command, because the first node decides it at the package settlement.

Section 28.3 now lets a node whose capacity is all held by running commands propose one claim more, its claim held
ahead, decided and persisted as any claim while the command runs, and start its command as soon as the running
command ends. Its lease intent takes over the running attempt's lease weight, as the continuation's hand-over does, but
before that command has ended; the start, not the reservation, waits for the end. Section 28.2's charge rule gains
its one exception: the claim held ahead is admitted beyond the node's capacity and counted apart until the next
release of another claim of that node of at least its weight carries it. A throwaway prototype measured the reach:
in the wide cell the time from one build's end to the next build's start fell from a median of 37.3 to 9.8 ms, in the
long cell from 45.8 to 8.2 ms, on one machine with five runs of each.

Several forms were rejected. A capacity of one more claim for every node, counted as an ordinary charge, would let
the ledger charge a node beyond its admitted capacity, and a run beyond its budget, at positions every replaying reader
checks; counting the claim apart, and admitting it only where another charged claim of the node can carry it, keeps
the charge within capacity at every ledger position.
The run budget is not exceeded at all: a claim held ahead fits it as any claim, so a run whose budget is binding
gains nothing. A marker in the proposal would tell the first node that a claim is meant to be held ahead, but
proposals and ledger events are decoded strictly by earlier readers, so it would need a new coordination protocol and
lose mixed versions; the first node instead infers it from the capacity, which a conforming node never exceeds
otherwise, and the bootstrap signs that the run admits it in a field earlier readers ignore. An earlier first node
that resumes such a run refuses its replay at the claim held ahead before deciding anything. A claim held ahead of a
task that depends on the running task, as in the chain and ladder cells, would gain about 14 ms per hand-off there, but
its input identity is known only after the Result is accepted, so the claim would need a binding by a later signed
event and a second protocol change; it is not specified.

Which task a node claims ahead decides whether the schedule gets worse, and the first node does not check it: it is
the node's private ready-task selection. Naming the node's own share entry sends the busy node the second long task in
the skew cell (3.3 s later at zero cost); claiming ahead where the running task's settlement readies a task that waits
only for it takes a long chain's next task away from its node (chains 1.25 s later); claiming ahead from a pool
smaller than its takers leaves another node nothing (chains 0.5 s later). The rule takes all three conditions: no task
the node may claim waits only for the running task, the pool holds at least as many entries as the share's takers,
and the node names the entry the share gives the last taker. In a model of the six measured shapes with zero costs it
completes every shape no later than without claims held ahead. It is not never-worse in general: on random graphs with
durations drawn from 0.1 to 4 s it completes later in about 40 % of graphs at zero cost, 2 to 4 % on average with
costs, because a claim held ahead commits a task before the node is known to run its current task long, which the
held-up rule learns only later. A stricter pool condition removes that loss on average and most of the gain in the
long cell with it.

The model's new block enumerates every interleaving of a node that runs one task and claims another ahead, a second
node that may claim the same task, a first-node crash between deciding and persisting, a run stop and a crash of the
node at every step: at most one command on the node, one persisted claim of the task, the ordinary charge within the
slot, no command without the node's own claim or after its Cancel, and the task's end reachable from every state. Its
controls fail: a start that does not wait for the running command, a restarted node that starts its claim without a
pending ref, a first node that does not check that the task is unclaimed, a start that does not read the task ref
again, and a node without the share's condition. A second part replays the six shapes with and without claims held
ahead, and each dropped condition delays the shape named above. Both pass in Mathics 10.0.1 run as a separate block,
and have not been run in Wolfram. Vector 63 is new.

## 2026-12-25: The share leaves out a node continuing its own chain

The share of section 28.3 counted a node without room whenever a claim was admitted to it after the choosing node's
claim before its last. A node that runs a chain through continuations is admitted such a claim with every task of the
chain, so it kept counting, and the executor that sorts first took the head of the order in every share. It never took
that head: each of its continuations named the one task its settlement made ready. In the measured chains cell (chains
of 1, 2, 4 and 8 builds of 750 ms beside four builds of 250 ms, two one-slot executors) the second executor therefore
took its place half way down the order: it ran two short builds before the 4-build chain and the 750 ms build last,
while the first executor, done with its chain, waited. The order lost 80 ms of the window on the measuring machine and
170 ms on the CI runner, against 9 to 51 ms in the other cells.

This narrows the exception of the 2026-12-21 entry "The share leaves out a node held up by a longer task", which
counts a node without room that was admitted a claim after the choosing node's claim before its last, so that a feed
one claim behind keeps two nodes in their places. That exception stands, except for a node whose own continuation can
name the next task of its chain: a node is now also held up when the task of its latest admitted claim, of that
claim's attempt and without its package settlement at the tip, would make ready exactly one task that a node can claim
and that the node may run, and the weight its claims still charge, or that task's weight where it is more, leaves no
room for the first task: its own continuation can name that one task. Counting the task until its package settlement,
its weight included after its terminal released it, keeps the first node and a node whose feed has not yet read the
terminal in agreement while the continuing node hands its slot over. An admitted continuation is the last event of the
package settlement transaction, so no feed reads the settlement of a continuing node's task without its next claim. A
feed that lags behind a package settlement transaction that carries no continuation of the node whose task it settles,
where that task would make ready one task the node may run, can still disagree on that node, which costs one refusal
and never a second claim. Reading only the latest claim keeps the rule a function of what the share already reads, the
claim numbers, and of the signed graph; a node of several slots whose other slots run other work is held up only while
it has no room.

The model in the notes of this change compares the two rules by simulation: the six mode cells on two and three
one-slot nodes, the slot cases of the documentation, and 300 generated graphs of chains, independent tasks, fan-ins
and diamond ladders. The new rule changes only the chains cell among the cells (106 to 177 ms sooner), and none of the
slot cases. Over the generated graphs it is on average 0.6 to 3.3 percent faster and closer to the lower bound in
every configuration; it is slower beyond what renaming the tasks alone changes in 3 to 15 of 300 graphs, against 53 to
66 the other way. Those graphs have a short chain sorted before a long task that has fewer tasks behind it: the order
counts tasks, not seconds, and the old rule hid that only where its half-way place happened to fall on the long task.
The share decides only what a node proposes first and what a continuation may name; ordinary proposals are decided as
before, and readers do not check the share, so no protocol marker is needed. A node of an earlier build beside a first
node with this rule names a share the first node may refuse, and proposes as usual. The model extends the share block
of 2026-12-21 with a continuing flag on each other node, and over its 2,400 static configurations, each other node
continuing or not, the entry stays defined, is unchanged where no node is continuing, and counts a continuing node
exactly where it has room. A new block plays the cells under both rules: the old rule reproduces the measured order of
the chains cell and leaves the head to a node only continuing its chain at three decisions; the new rule never does.
Vector 61 gains the case that tells the two rules apart.

## 2026-12-27: A fleet whose records cannot become fetchable is refused before publication (E340)

Section 27.7 required that a control checkpoint advance a source's gitlink only after the source's release is
reachable from its remote, and a pushed fleet link likewise pins a peer revision its remote must hold, but it checked
both only where each record is written: after the package was published. A control repository that pushes checkpoints
over a source that keeps its release records local published the source's package and then failed with `E335`, and so
did a pushing parent that pinned a peer that never pushes its branch. Both outcomes were known from the settings and
the plan before anything ran. A preflight now refuses them first, and the refusal needed a code: `E335` means "failed
after publication", and `E333` and `E337` mean a missing boundary and a missing branch.

The rule now checks, once the plan is known and before any hook, build or publish command, that every record a pushed
gitlink will name can become durable where its remote holds it, and refuses the plan with the new `E340` otherwise:
for a checkpoint, a source that pushes neither its commit nor its tags; for a fleet link, a peer that does not push its
branch or names no branch to verify the revision against. Nothing is published, tagged or pushed before the check; the
refusal names the repository, the setting to change, the repository that would push the pointer and the package. The
late checks remain and report `E335` only for something that changed after the check.

A new code rather than a widened `E335`, for what a reader of the code needs: `E335` tells a user and a script that a
package is published and its record needs repair, and its bucket says so; a refusal before publication needs a
configuration change and no repair. Folding both into one code would make a script that filters on `E335` treat a
refused configuration as a half-finished release. `E340` is polyrepository-scoped, as the plan cannot be carried out at
all. The missing verification branch is part of `E340`, because the late check would fail on it after publication in
the same way.

Unchanged: `E337` before publication for a detached push without a branch, the order of records, and every late check.

`verify-math.wls` checks the rule as a truth table over the record settings and the plan, for a control repository with
one source (256 rows) and for a linked parent with one peer (512 rows): exactly the rows that the earlier preflight
refused or that failed after publication are refused, each problem with one code, no refused row publishes, and every
row that failed with `E335` after publication is refused before it with `E340`. Its controls show the earlier example
that published and then failed, and that a widened `E335` would name both a refusal with nothing published and a
failure after publication. They pass in Mathics 10.0.1 run as a separate block and have not been run in Wolfram.
Vectors 30 of §27.10 and 35 of §27.12 are new.

## 2026-12-27: A ledger holds one settlement of a task, and a repeat is read as one

Section 28.4 said that each node applies each event once and that a reader replaying the ledger reaches the same state
as the events written one by one, but it did not say whether a ledger may hold two settlement records of one task, nor
how such a ledger is read. Two records with the same content are two events with their own sequences, so "once" did
not cover them. The dispat first node could write a second package settlement of an inert-cancelled task when the
first write landed and applying its outcome to memory then failed, and a reader that applied both would settle the
outcome twice, and for a repeated pickup settlement release a slot twice.

The rule now says that the ledger holds at most one settlement of each kind for a task attempt (one pickup settlement
per pickup, one package-outcome settlement per outcome to settle), that a first node must not append a second, and that
where its write may have landed while its own state was not updated it reads the ledger before writing again. A reader
that meets a second settlement treats one identical to the first, apart from sequence, parent and record identity, as a
repeat already applied, and refuses one that differs under `io-integrity`, stopping its replay there; a first node that
meets it latches the fault of an unresolved write and makes no new decision. Refusing an identical repeat instead
would make every ledger an earlier release candidate may have written unreadable, although it says nothing new;
accepting a differing one would let the later record silently decide the outcome. No numbered code is added: §28.9's
categories are the required outcome classes and allocate no numbers.

Unchanged: the at-most-once effect rules, the settlement transactions and their replay, and every other event kind.

`verify-math.wls` replays every ledger of up to three tasks (each with a claim, a pickup settlement that releases its
slot and a package settlement that discharges its edges) with any one settlement repeated at any later position: an
identical repeat reaches the state of the ledger without it, a differing one is always refused, and a writer that reads
before it retries never appends one. Its controls fail as expected: a reader that applies both records releases the slot
or discharges the edges twice, and a writer that retries without reading appends the repeat. They pass in Mathics
10.0.1 run as a separate block and have not been run in Wolfram. Vector 65 is new.

## 2026-12-27: An admitted node that never answers stops counting as eligible

Section 28.3 kept a ready task queued past the admission deadline while an eligible node occupied its capacity.
An admitted node that lost access to its slot notice or return route could neither claim nor drain. In testing
the release still held the lock after 45 seconds. There was no timer or log entry for the wait.

The first node now applies the signed admission window (`execution.timeouts.admission`). It measures from the
latest of the node's first admission in this run, the first node's latest start, task readiness, the latest
signed release of run budget, and the node's latest sign of life in this run. An accepted attempt without exact
finality keeps its node live for this rule. The first node keeps the times in memory without adding a message,
Git command or durable write to the claim and hand-off path. The bound is one window of unbroken first-node
running time after the latest applicable anchor. A first node that restarts more often than one window never
reaches the bound. There is no wall-time bound across restarts.

A sign of life is an accepted Claim, Result or acknowledgement that changed durable run state. The first
admission is its own anchor, once per node and run. A drain, exact replay, receipt query, refusal, feed read
or probe cannot keep the task waiting. An exact join replay returns its original receipt and a refused proposal
may itself have a signed record. Renewing on either would let repeating traffic postpone expiry indefinitely.
A later signed change of capacity or endpoint resets neither anchor. One node could alternate two values
indefinitely while never claiming, even if only increases renewed the window. A capacity revision also frees
no run-budget charge. Section 28.4 releases those charges on exact settlement of bounded attempts. A local
lease freed after a refusal does not release run budget.

A finite graph and bounded attempts give finitely many durable Claims, Results, acknowledgements and run-budget
releases. The initially named roster and bounded enrollment give finitely many first admissions. Each task enters
readiness a bounded number of times, including retry-ready transitions on bounded attempts. Once those anchors
stop advancing, the first node can reach the bound in a full admission window of unbroken running time. A ready
task still without a claim or durable offer then expires if no eligible node holds an accepted attempt without
exact finality and the first node can persist the expiry. The ordinary finality and fencing rules settle attempts
and offers.

At or after the bootstrap deadline, a held task gets one warning naming the task, each node it waits for and
how long it has been since each node's last sign of life or first admission. Expiry produces the ordinary signed
no-claim terminal with no numbered code (§28.9). Dependent tasks are blocked under the graph's policy. The ledger
holds the ordinary no-claim event. A later proposal for the expired task is refused as not ready. The node stays
admitted and can claim another task still open under the ordinary rule. A node occupied by another run that
cannot claim within this run's window can now see its task expire. A longer admission window extends the wait.

The admission window governs ready tasks that have no accepted claim. The separate decision wait
(`execution.timeouts.decision`) starts when the first node fails to store a decision. A durable store for the
same task and decision kind clears that wait. Its expiry stops the run, while no-claim expiry ends the affected
task and applies the graph's ordinary blocking policy. These timeouts can be configured independently.

Vector 41 uses the five anchors and exercises an admission at tick 2 of a three-tick window. In the model,
a slower peer can claim at tick 4 and a silent peer's task expires at tick 5. The checks cover fast, slow, silent
and returning nodes, a budget release after readiness, first-node restart, exact attempt protection, a late claim
refusal and a single start per task. The controls remove the bound, count from execution start or readiness alone,
or renew on replay, refusal or signed membership revisions. The block passes in Mathics 10.0.1 and has not been
run in Wolfram.

## 2026-12-27: A run-on claim shortens a same-node dependency hand-off

In compilation, a successor on the same node waits for the first node to accept its predecessor's Result and
answer the continuation claim. A claim held ahead applies to an independent task whose input identity is
already known. Run-on covers the plain precedence edge whose producer is still running.

Section 28.3 adds `execution.runOn`, true by default. A compilation run with compatible initial nodes signs
coordination protocol 6. The node can obtain a durable run-on claim for a successor while its predecessor runs
its last allowed attempt. The grant binds the predecessor's pickup and omits the input digest. The
node waits for exit status zero, verifies that the predecessor's processes have stopped, captures its output
and prepares its exact Result. It then binds that Result in the successor's pending ref and can start the
successor. Any consumed predecessor output is verified against the exact manifest and may be used only as a
provisional input in the successor's isolated checkout. The first node still checks the exact predecessor Result
and derived inputs before admitting the successor's Result. Offers, output refs and consumption by another task
wait for the accepting terminal and positive admission of required outputs. With the key false, in interpretation
or hybrid, or with an incompatible initial node,
the run uses the previous claim protocol.

Only a plain precedence edge can use run-on. Outcome gates need their signed package settlement. First-only
tasks, native writers, publications and records cannot use it. A successor can share only its predecessor's
existing lease weight, with both attempts charged to run budget. The shared portion remains charged until both
attempts settle. A heavier predecessor releases its unshared surplus at its own finality. Another run-on along
the same chain requires both acceptance of the first edge's exact predecessor Result and admission of the consumed
outputs. This prevents a third command from reading the provisional output of a second command whose own input
is still provisional.

If the predecessor's Result is refused or a required output set is rejected after acceptance, the first node
records the successor's cancellation. A later package or hook failure after positive admission follows the
ordinary typed dependency and failure policy. The node verifies
stop and fencing. A failed ref from an existing pending ref may record cancellation evidence without predecessor
acceptance. A successor with no pending ref creates neither ref. The node acknowledges the Cancel without a
Result. The operator sees the
cancellation of the speculative attempt and the task outcome required by the ordinary graph policy, such as a
task blocked by its predecessor's failure. Nothing produced by the void attempt is admitted or installed as the
task's output. Cancellation cannot reverse effects outside the checkout. Operators with commands for which such
effects are unacceptable after a refused predecessor can set `execution.runOn` to false.

In the ideal hand-off comparison, let P be the end of predecessor capture and Result preparation, C the time the
node confirms the granted run-on claim, T the predecessor's Result send plus acceptance wait, and H the same
pending-ref delay on both paths. The ordinary start is P + T + H and the run-on start is max(P, C) + H. Their
difference is T minus max(0, C - P). The full saving T follows exactly when the node has confirmed the run-on
claim by P. A late confirmation consumes part or all of the saving. Within the full-saving condition, delaying
the successor's prepared Result until its predecessor's acceptance and required output admission does not make
the successor's Result later than in the ordinary path if the output disposition is complete by the modeled
answer. A separate admission delay beyond that answer is outside the comparison.

Vector 66 covers exact Result gating, refusal and cancellation, shared weight, restart and the disabled setting.
It also covers an independent slot on B running a separate task gated by task 2 of A's four-task chain.
`verify-math.wls` builds nine finite reachable state sets for chains of two through four tasks on A, all with
the dependent task on B. The checks cover safe offers, reads, acceptance and starts, equivalence with a separate
ordinary-rule transition relation when disabled, and finality of every modelled execution with at most one
executing-node crash and at most one unpersisted decision lost at first-node restart. A separate control repeats
that loss and reaches a cycle. The protocol does not cap first-node restarts.

The other controls remove the offer gate, the void, the preceding acceptance required for a deeper run-on or
the successful exit required for a start, or let the disabled path claim early. The checks reject a mismatched
pending ref, pickup, terminal Result or derived digest. They exercise a subsequent run-on along the accepted
chain, refusal of a start after a nonzero exit, the continuation alternative and release of unshared weight.
The hand-off check uses 1,296
exact duration tuples, including late decisions. A separate void check shows that withholding failed-ref
cancellation evidence until predecessor acceptance strands an attempt whose predecessor was refused.
These checks pass in Mathics 10.0.1 and have not been run
in Wolfram.

## 2026-12-27: The run-on model checks its cases in batches

The run-on reachability checks apply the 180-second ceiling to each breadth-first level. The safety checks
and the 1,296-case timing comparison use consecutive batches of at most 64 cases and verify that the
batches reconstruct the original case list in order. The original cases, assertions and negative controls
all pass in Mathics 10.0.1. The specification claims are unchanged. The batched checks have not been run
in Wolfram.

## 2026-12-27: Run-on termination depends on progress

Section 28.3 now cites the progress conditions in §13.11 beside the run-on termination claim. The finite
model checks termination with at most one executing-node crash and, independently, at most one unpersisted
decision lost at a first-node restart. Its unlimited-loss cycle is a negative control. The protocol has no
restart limit. The unchanged model passed all 35 assertions in Mathics 10.0.1.

## 2026-12-27: A decision the first node cannot store stalls for a bounded time

Section 28.3 says that a disconnected first node stalls new claims and admission, and said nothing of how long. When
the first node's store or the coordination repository kept failing while it decided a node's Claim, continuation Claim
or Result, without refusing a write for good, for example a listing of a task branch that kept failing or a store that
stopped answering, each attempt was answered as unsettled. The run neither finished nor failed, and a node that
stopped submitting, as one does after its report window, did not end it either.

Section 28.3 now bounds that stall by `execution.timeouts.decision`, counted from the first failure to store a decision
for the task and kind. Failures include reads and writes of the first node's store or the coordination repository
needed to decide the proposal. A refusal or stale-proposal answer defined by the protocol starts no wait. Only a new
durable decision of the same kind for the same task clears the deadline. The node's resubmission or another node's
proposal can produce that decision. A later lookup can also establish that the exact operation first reported as
failed actually stored the decision. Replaying a receipt already durable before that operation leaves the deadline
unchanged. The earliest outstanding deadline ends the run
even if no further attempt arrives. Once the run stops admitting claims it follows the cancellation bound. The first
node's own Claims and Results count as any node's.

Vector 67 and the mathematical check distinguish a fresh durable decision from its reply and receipt replay. The check
uses two tasks, all three decision kinds and a three-tick window. It checks the original deadlines of overlapping waits,
expiry without another request and stopping admission before expiry. Receipt lookups and replays leave a later Result's
deadline armed, including replays from the same kind. The controls demonstrate how moving a deadline on retries,
clearing it for another task or kind, or treating a same-kind replay as fresh can hide a timeout. The model ends at the admission outcome. Shutdown, cancellation, failures
within a single in-flight storage operation and restart behavior follow their own rules. The block passes in Mathics
10.0.1 and has not been run in Wolfram.

## 2026-12-28: A durable dependency can settle a decision wait

Section 28.3 already lets the ledger determine an exact stale refusal without a separate refusal event. A
store failure can open a decision wait and a later signed no-claim terminal can make the waiting Claim stale.
When the dependency event becomes durable after the wait begins and determines the exact refusal, it is the
fresh decision for that wait, even if the node sends no further request.

The check behind vector 67 uses a Claim and a continuation Claim, with evidence that either follows the
proposal's bound ledger position or leaves it undecided. It also checks evidence durable before the wait and
preserves the independent deadlines of another task and another kind.

## 2026-12-27: Retire a stopped checkout after reconciliation

A run may stop without its normal signed seal and leave its checkout unable to plan again. Sections 28.4 and 28.6
allow an authenticated operator to retire that checkout after reconciling the old generation. The proof covers the
exact signed stop, independently settled pickups, quiescence of first-node work, all affected native outcomes under
§19.4, and each original capacity lease. Destination absence while an old request can still land leaves the locks
held. A published exact artifact requires its matching authoritative native record. Retirement uses a protected
local proof and preserves the existing feed and outcomes.

Vector 68 orders a durable proof, exact conditional returns of the complete repository lock set and retirement of
the locator. The VCS protocol admits this authenticated operator recovery. The finite check models a native claim,
two pickups, two leases and two locks. It separates storage from its reply and checks both terminal paths after
cuts. Recovery reaches a fresh plan from the authoritative release records in both cases. Its controls let an
absent read replace a fence, a terminal settle a different pickup, a ref name identify a different lock, or locator
retirement precede proof. They also let process death, a different checkout or one lease's disposition clear
another lease. Each control exhibits a violating trace.

## 2026-12-28: Name both positions for a choreographer build

Section 28.2 now uses `runOnly: [choreographer, orchestrator]` to restrict eligible build-side tasks to
non-first nodes. A scalar `runOnly` applies to both build and publication, so scalar `choreographer`
is refused before dispatch as already specified by §28.6 and vector 13. The finite placement check
compares all three scalar values and all nine ordered pairs against that rule.

## 2026-12-31: Named stage groups

Section 13.11 now lets a flow name a group of stages that may run at once, with one placement for all of them, as
in `checks: {group: [unit, integration], before: build}`. The group is shorthand: it defines no stage, script, hook
or label, and its key names no vertex. After the ordinary entries resolve, absent built-ins drop from its members
and targets, its `before` and `after` are copied to each remaining member and one `parallel` assertion is added
for each pair of remaining members. The ordinary realisability conditions and diagnostics then decide the graph.
A stage or group can name a group in `before` or `after`. The name stands for all its remaining
members, even when that leaves no target. A stage's `parallel` still names stages only.
Declaration refusals are limited to the entry's shape: a member list of fewer than two distinct stages, an unknown
member, a hook, the record or another group as member, a field other than `group`, `before` and `after`, and a key
that collides with a built-in, reserved, hook or stage name. A member that keeps its own placement, a stage in two
groups and a preparing stage as member are accepted, and an inconsistent result is refused by the existing cycle
and incomparability checks. `C_p` counts the generated names and `Cg_p` the declarations read; MATH.md §§2.1 and 3
add the expansion's time and storage.

The finite checks count the expansion, its handling of absent built-ins and sole members, whole-declaration
replacement, the shape rules and the graph verdicts for own placements, overlapping groups and preparing members.
A negative control asserting only adjacent pairs misses a pair and breaks the count.
Further checks expand group targets: a group before another and the other after it give the same four edges,
an empty target leaves the default place, and self-reference, cycles and ordered pairs meet the ordinary checks.
A negative control expanding a target to its first member only misses two of the four edges.
