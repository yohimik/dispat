# CCME mathematics

This document holds the mathematics of the CCME specification in [SPEC.md](./SPEC.md): the convergence proof of
release retries, the cost model, storage ledger and lower bounds of the planner, the definitions of dispat theory, the
cyclic and undirected graph extensions, the dispat theorem for a fixed task graph and where its guarantees stop, the
recovery and replay results, the acyclicity and realisability proofs for configured stage graphs, the dispat
algorithm, the discovery and expected completion-time results, dynamic worker creation and distributed termination,
and the polyrepository and linked peer topology results. Its text was moved from SPEC.md unchanged apart from
cross-references and one-line context notes. Its paragraphs are numbered, and the specification cites them as MATH.md
§N; a section sign alone (§) refers to a section of SPEC.md. Further mathematical results about the model are in
[FINDINGS.md](./FINDINGS.md), related theory models in [THEORIES.md](./THEORIES.md), and established results by others
in [RELATED-WORK.md](./RELATED-WORK.md). Clauses 1 to 5 are the clauses of MATH.md §8, *The dispat theorem (bounds for
a fixed task graph)*. This document is informative and adds no conformance requirement (§17.1).

## Contents

- [1. Restricted convergence of release retries](#1-restricted-convergence-of-release-retries)
- [2. Planning cost model](#2-planning-cost-model)
  - [2.1 Phase costs](#21-phase-costs)
  - [2.2 Window storage](#22-window-storage)
  - [2.3 Marker pass: correctness and cost](#23-marker-pass-correctness-and-cost)
  - [2.4 Pass restricted to the pending union](#24-pass-restricted-to-the-pending-union)
  - [2.5 Unbounded single-source walks on a chain](#25-unbounded-single-source-walks-on-a-chain)
- [3. Space and lower bounds](#3-space-and-lower-bounds)
- [4. Planning bounds, inputs and outputs](#4-planning-bounds-inputs-and-outputs)
- [5. dispat theory: distributed task execution in CCME](#5-dispat-theory-distributed-task-execution-in-ccme)
- [6. Cyclic graph extension: determined intent and once-per-task execution](#6-cyclic-graph-extension-determined-intent-and-once-per-task-execution)
- [7. Undirected graph extension: an order attaining minimum completion time](#7-undirected-graph-extension-an-order-attaining-minimum-completion-time)
  - [7.1 Canonical bidirectional encoding and property transfer (informative)](#71-canonical-bidirectional-encoding-and-property-transfer-informative)
- [8. The dispat theorem (bounds for a fixed task graph)](#8-the-dispat-theorem-bounds-for-a-fixed-task-graph)
- [9. Observer-history sufficiency](#9-observer-history-sufficiency)
- [10. Forward-recovery necessity (the saga class)](#10-forward-recovery-necessity-the-saga-class)
- [11. Conditional recovery sufficiency](#11-conditional-recovery-sufficiency)
- [12. Idempotent replay under stable inputs](#12-idempotent-replay-under-stable-inputs)
- [13. Correctness across the three layers](#13-correctness-across-the-three-layers)
- [14. Earliest starts with unlimited compatible capacity](#14-earliest-starts-with-unlimited-compatible-capacity)
- [15. Configured stage graphs: acyclicity and realisability](#15-configured-stage-graphs-acyclicity-and-realisability)
  - [15.1 Lemma: the package graph is acyclic](#151-lemma-the-package-graph-is-acyclic)
  - [15.2 Sufficiency of conditions 1 to 4](#152-sufficiency-of-conditions-1-to-4)
- [16. The compiled plan](#16-the-compiled-plan)
- [17. The dispat algorithm](#17-the-dispat-algorithm)
- [18. Interpretation and hybrid: semantic simulation and cost](#18-interpretation-and-hybrid-semantic-simulation-and-cost)
- [19. Complexity scope: P versus NP](#19-complexity-scope-p-versus-np)
- [20. Discovery and acquisition requirement, including compiled plans](#20-discovery-and-acquisition-requirement-including-compiled-plans)
- [21. Two-phase task-time corollary](#21-two-phase-task-time-corollary)
- [22. Combined discovery-and-execution critical-path formula](#22-combined-discovery-and-execution-critical-path-formula)
- [23. Expected completion-time objective](#23-expected-completion-time-objective)
- [24. Dynamic worker creation and distributed termination (informative)](#24-dynamic-worker-creation-and-distributed-termination-informative)
- [25. Polyrepository traversal bounds](#25-polyrepository-traversal-bounds)
- [26. Linked peer topology](#26-linked-peer-topology)
  - [26.1 Classical minimum-edge theorem (informative)](#261-classical-minimum-edge-theorem-informative)
  - [26.2 Trees assembled from stars and chains (informative)](#262-trees-assembled-from-stars-and-chains-informative)
  - [26.3 A valid transfer theorem needs closure](#263-a-valid-transfer-theorem-needs-closure)
  - [26.4 Minimum link count of a fleet](#264-minimum-link-count-of-a-fleet)
  - [26.5 Completing a linear forest](#265-completing-a-linear-forest)
  - [26.6 Repair-round cost](#266-repair-round-cost)
- [27. Execution readiness cost](#27-execution-readiness-cost)

## 1. Restricted convergence of release retries

G4, G6, H2 and the retry invariant are those of §13.7c. This is the potential argument behind the bound G6 states.

The potential consisting of unconsumed first-success tokens plus outstanding delivery incidences starts at
`n + K` and never increases. A package's first success consumes its token; each later success consumes at
least one still-outstanding incidence by the premise and G4.

In particular, fixed shared prerelease counters (§13.9a) can violate the progress premise. Take two independent
non-sparse members `A` and `B` on a shared `1.1.0-rc.0` train with stable baselines `1.0.0`, then a fresh
`fix(A,B)` at the fixed `HEAD`. If only `A` succeeds on every run, `B` retains fresh work; the fixed-counter
group keeps engaging, and `A` publishes `rc.1`, then rides `rc.2`, `rc.3`, and so on while `B` keeps failing. Every run has a successful
publication but the plan never empties. No propagation edge or `E201` case is needed. A shared counter's
convergence therefore needs successful settlement of the lagging members, not merely success somewhere
in the group.

## 2. Planning cost model

The symbols are those of the notation in SPEC.md §13.11.

### 2.1 Phase costs

| Phase                      | Literal transcription | Achievable            | Note                                        |
|----------------------------|-----------------------|-----------------------|---------------------------------------------|
| Load workspace (§13.1)     | `O(P + E)`            | `O(P + E)`            |                                             |
| Load tags (§13.2)          | `O(T log T + M)`      | `O(T + M)`            | Running maximum per package; hash `(package, version)` for `E191`. One inventory can still require many matches |
| Pending windows (§13.3)    | **`O((P + Ow) · (H + A) + Jo)`** | `O((H + A) · bw(m) + Jo + Iw)` | One marker pass; `O((k + 1) · (H + A) + Jo + Iw)` with a walk per boundary. Owed-window masks require all their boundaries |
| Parse and resolve (§13.4)  | `O(N + R + I)`        | `O(N + R + I)`        | Lexing and resolution have different cache keys |
| Corrections (§13.4b)       | repeated ancestry and scope scans | `O(H + Fc + Jcorr + wildcards · I + Oout)` | Indexed ancestry charged above; count package/target probes even with no wildcards |
| Cancellation predicates (§13.5, §9.2) | a cancel scan per query | `O(Ic + (Pc + Jc) · bw(cancels))` | Build per-package cancel masks; ancestry charged above; diagnostic attribution adds its own work |
| Direct bumps (§13.6)       | `O(U + I)`            | `O(U + I)`            | Consume resolved incidences                 |
| Holds (§13.6a)             | `O(U + I)`            | `O(U + I)`            | Consume resolved incidences                 |
| Propagation (§13.7) graph walks | **`O(U · (P + E))`** | input-dependent    | Reuse walks only when full inputs match     |
| Propagation materialisation| repeated set unions | `O(Zv + Z)` | In-place indexed insertion; only unique required output has the lower bound `Ω(Z)` |
| per-target predicates      | **`O(D · (S + Σ))`**  | `O(D + S + Σ)`        | Per unit. Hoist `resolvableBy`, `resolve()` |
| Channel resolution (§13.8) | **`O(P · U)`**        | `O(U + I + P)`        | Invert unit-to-package incidences           |
| Versions/plan (§13.9–10)   | repeated member/record scans | `O(P + I + Z + Oout)` | Consume already-built aggregates/provenance; scan each disjoint version group once |
| Publish order (§19.2)      | `O(P² + E)`           | `O(E + P log P)`      | Scanning the ready set for the least name; a comparison heap instead |
| Blocking closure (§19.3)   | **`O(P · (P + E))`**  | `O(P + E)` per run    | A walk per planned package; one multi-source reverse traversal instead. Scanning stored admitted causes for §19.3 is separate, `O(P + I + Z)`, including propagated provenance |
| Build readiness (§19.2a)   | `O(P · (P + E))`      | `O(P + E)`            | Retain build and publish relay nodes per nonbuilding package and bounded mode-labeled edges per package edge. Eliminating relays can create `Theta(P²)` direct building-pair edges even when `E = O(P)` |
| Expand named stage groups | `O(sum(S_p + Cg_p + C_p))` | `O(sum(S_p + Cg_p + C_p))` | Given the ordinary stage order, index each group's remaining members in that order. Scan ordinary placements and group declarations once, skipping groups with no member left. Read only the indexed members of each group target, then emit the expanded placements and one assertion per pair of members of each source group. The stage order row below uses the expanded constraints. |
| Stage order (configured)   | `O(sum(S_p · (S_p + C_p)))` | `O(sum((S_p + C_p) · ceil(S_p / wordSize)))` | A walk from every stage to find cycles and related `parallel` pairs; one depth-first search for the strongly connected components instead, which finds every stage on a cycle, then one reach bitset per task of the package graph, the union of its successors' sets in reverse topological order, and one bit test per `parallel` pair. Default, required, publication and record edges number `O(S_p)`, and `A_p` takes one traversal. A package typically has a few stages, and then each set is one word. Condition 4 is one such search over the packages, `O(P + E)` per workspace |
| Polyrepository snapshots (§27) | repeated control scans | `O(G + sum(Hq + Aq))` input walk | Index control gitlinks once; walk each source snapshot once |
| Polyrepository windows (§27) | `O((P + Ow) · sum(Hq + Aq) + Jo)` | `O(sum((Hq + Aq) · bw(mq)) + Jo + Iw)` | One marker pass per repository; `O(sum(Kq · (Hq + Aq)) + Jo + Iw)` with a walk per boundary |
| Publication input closure (§27.2) | `O(P · (P + E + V))` | `O((P + E + V) · ceil(Q / wordSize))` | Condense the augmented graph, then one bitset union per edge |
| Link evidence (§27.11)     | `O(X · (Q + Y))`, `X · Y` tree reads | `O(Q + X · Y)`, `B` tree reads | Root the link tree once; read each `(repository, revision)` tree once |
| Link settlement (§27.11)   | one commit per route hop | one commit per recording repository | Merge a package's routes into one tree: at most `Q - 1` commits, 2 in a star |
| Record comparison (§13.2)  | `O(T)` per repository | `O(T)` per repository | One inventory read under the lock; one ancestry question per record the input lacks |
| Task graph and readiness (§28.3) | `O(Tk · (Tk + Dk))` | `O(Tk + Dk)` | Rescanning every task after each completion; indegree counters decrement each successor once |
| Placement (§28.2)          | `O(Tk · Wn)`          | `O(Tk · Wn)`          | The node scan is charged for every task; indexed compatible free slots can trade additional state for fewer probes |
| Output transfer (§28.5) | `O(Tk · Osets)` | `O(Osets · Wn)` | Unique first `(set, node)` fetches |
| Event readiness (§28.4) | `O(Fr(Tk + Dk))` | `O(Fr + Dk)` | Apply each event and successor edge once. |

The bold rows highlight common multiplicative costs; corrections, cancellation, provenance and retained indexes can
also dominate. Each must be charged even when its final result is empty. Window classes safely share history reachability work. Propagation traversal is reusable
only under the stricter conditions of SPEC.md §13.11; predicate hoisting and channel incidence inversion remain safe independently.
The output-transfer row counts distinct first verified fetches, including first-node result admission, not
repeat fetches after cache loss or recovery. Copying one cached set into several private task checkouts,
transferred bytes and retry traffic are separate costs. The terminal-feed row counts in-memory event
application for an explicit graph. It does not bound Git polling,
network round trips, bytes transferred or restart replay latency. A verified cursor avoids a graph-wide scan
on each terminal event; no per-tick network bound follows from the number of live refs alone.

### 2.2 Window storage

Storing `W(P)` as an explicit set per package costs `O(P · C)` **memory**. A dense representation over every reachable
history index uses `k + 1` bitsets of `H` bits: one for each distinct boundary commit plus the no-baseline window class.
Alternatively, after the pending union is known, a representation indexed only by its `C` commits uses
`O((k + 1) · C)` bits, but computing that union and each membership still requires reachability over `H + A`. A sparse
representation costs in `Iw`, the actual membership incidences. Ordinary fresh-window admission is a pair of membership
lookups; owed-window masks and the delivery test retain their additional costs. None turns the history traversal itself into `O(C)`.

### 2.3 Marker pass: correctness and cost

This is the correctness argument and the cost of the pass that *Ancestry: one marker pass, not one walk per question* in SPEC.md §13.11 describes.

`c` is
an ancestor-or-self of `x` exactly when `c` is `x` or some child of `c` is an ancestor-or-self of `x`, so when the pass
ends, bit `x` of `mask(c)` is set exactly when `c ∈ reach(x)`. The pass costs `O((H + A) · ceil(m / wordSize))` word
operations for `m > 0`, with `O(H + A)` indexing/traversal overhead also when `m = 0`; a walk per marker
costs `O(m · (H + A))`. Dense rows occupy `H · ceil(m / wordSize)` words, including word padding.
Transposed per-marker columns occupy `m · ceil(H / wordSize)` words. These have the same `H · m` logical bits,
but neither layout is universally optimal. Retaining both layouts adds their space costs. A transpose that enumerates
every set bit adds `Θ(H · m)` scalar work on a chain with many markers, losing the stated word-parallel saving.
Keep row masks when queries need one ancestry bit, or charge the chosen transpose algorithm separately.

### 2.4 Pass restricted to the pending union

For mask rows of commits in the pending union, the pass need not leave that union. A window is closed under
descendants. For a marker inside the union, every path from it down to another union commit stays inside it.
For a reachable marker outside the union, no union commit is its ancestor, so its bit is clear on every union commit.
With indexed induced parent adjacency, a pass over the union sets exactly the full-pass bits for its commits in
`O((C + Ac) · bw(m))`, where `Ac` counts parent edges inside the union. Building that adjacency from raw parent
lists adds `O(C + Au)` work with constant-time indexed union membership; `Au` counts all parent entries of union
commits, including edges leaving the union. Index construction is charged separately. Correction and revert checks
can query a target outside the union; their ancestry queries or a full-history pass have separate costs.

### 2.5 Unbounded single-source walks on a chain

An unbounded single-source walk
is a preprocessing option, not a cost-free answer to a shallow query: on a chain of `P` packages, one depth-one unit
per package needs `Θ(P)` total reached-target work, while computing and retaining every unbounded source walk takes
`Θ(P²)` time and target entries.

## 3. Space and lower bounds

Memory is counted in machine words below, except input/output byte buffers. With indexed
inputs retained, a conservative storage ledger is:

| Representation | Retained or auxiliary space | Qualification |
|----------------|-----------------------------|---------------|
| Package/history adjacency | `O(P + E + H + A)` | Input indexes; not repeated per package |
| Parsed messages and resolved incidences | `O(N + U + I)` | Byte buffers plus unit/incidence records; cached resolution has its own key |
| Dense history marker rows | `O(H · ceil(m / wordSize))` | Plus history traversal state; zero markers need no rows |
| Explicit package windows | `O(Iw)` | Optional materialisation; shared boundary indexes can avoid it |
| Owed-window exclusion masks | `O(Ow · bw(k))` | Optional dense masks; shared or sparse sets can reduce storage; their construction and query work is in `Jo` |
| Cancel masks | `O(Pc · ceil(cancels / wordSize))` | Plus scoped-package lookup and diagnostic state |
| One propagation BFS | `O(P)` auxiliary | On top of shared adjacency; retained walk caches have a separate budget |
| Direct channel candidates | `O(P + I)` as lists, or `O(P)` summaries | Summaries require the §13.8 deferred-output rule; diagnostics/provenance storage is additional |
| Contribution/provenance records | `O(Z)` | Streaming can reduce retention only if subsequent phases and output permit it |
| Heap publish order / blocking membership | `O(P)` auxiliary | Shared graph excluded; all-cause/path diagnostics add output-sized storage |
| Publication input closure bitsets | `O(P · ceil(Q / wordSize))` | Shared SCC sets may reduce actual storage; expanded lists cost up to `O(P · Q)` |
| Link evidence cache | number of retained pins plus keys | `B` counts trees, not their entries or bytes; dense hub revisions can be large |
| Configured stage graphs | `O(sum(S_p · ceil(S_p / wordSize) + C_p))` | One adjacency and one reach bitset per stage, freed after planning; the compiled task graph keeps its own edges |
| Named stage groups | `O(sum(Cg_p))` | Retained declarations and membership index. The expanded names are already counted in the configured stage graphs. |

No implementation should add every alternative in this ledger by default. Account for peak simultaneously live
allocations, construction scratch space, immutable input buffers, retained output and cache keys. Batching marker
computation limits scratch space but does not bound all retained marker columns, and eviction changes recomputation
cost. Tree reads, decoding and output bytes remain separate from in-memory lookup counts.

Linear scanning is worst-case time-optimal when every input byte must be inspected; explicit output needs time at
least its size. A single adjacency-list traversal and blocked-membership closure have tight worst-case linear scan
bounds. The publish heap matches the comparison-sorting lower bound for unsorted names. These are conditional,
phase-specific statements. Neither `Ω(Z)` output work nor a dense `H × m` or `P × Q` representation proves that every
instance requires that representation or that the complete planner is jointly time- and space-optimal. Correction,
reachability, scope and cache choices retain input-dependent tradeoffs.

## 4. Planning bounds, inputs and outputs

`plan.Compute` is the whole CCME planner, not the task graph compiler.
It reads the fixed workspace, tag inventory and applicable history, resolves units and scopes, runs the channel
and bump phases, and emits the semantic plan. Let `Bin` count primitive items and bytes in a supplied segment
that the contract requires validating in full, with no trusted index or certificate. Let `Yout` count
primitive entries and bytes in the required plan output under the same access model.
`Yout` includes `P` order and release entries, the `E` provider references when the API retains them, and any
explicitly emitted provenance and diagnostic entries. Full validation reads each position under this
contract and costs `Omega(Bin)` inspections. Independently, on a common base input where each counted
position is pivotal to its required output, leaving any position unread gives an indistinguishable input
with a different required answer. Mere potential relevance on
different inputs does not imply this bound. Writing the required output costs `Omega(Yout)`.
An indexed adapter can avoid reading irrelevant old history.

The workspace-order subproblem has a sharper conditional optimum. Suppose all `P` package declarations and `E`
listed edges are validated, package names are opaque comparison keys in arbitrary order, and the output gives
the byte-wise least available topological order plus the explicit provider references. Reading the declarations
and writing those references costs `Omega(P + E)`. With `E = 0`, the required order sorts `P` arbitrary names,
so comparison sorting costs `Omega(P log P)`. An adjacency-list Kahn pass with a comparison heap reads each
edge once and handles each package once, giving `O(P + E + P log P)` time and `O(P)` auxiliary words beyond
the retained graph and output. The two lower bounds and this upper bound match in the worst case for that
subproblem. Supplied name ranks or byte-wise radix operations change the sorting model.

For the remaining planner, summing the applicable achievable rows of MATH.md §2.1 gives a conditional upper account
only after charging actual propagation traversals, unsuccessful probes, cache construction, adapter reads,
identifier comparisons and output bytes. Full byte validation of all `N` relevant pending message bytes
takes `Omega(N)` byte reads; validating every entry of a supplied tag inventory takes `Omega(T)` reads;
explicit provenance output takes
`Omega(Z)` writes when `Z` entries are required. None of these proves a matching lower bound for marker
matrices, every propagation walk, correction probes or peak auxiliary memory. In particular, `R`, `Jcorr`,
`Jc`, `Jo` and `Zv` include candidates or mask words examined by a chosen method, not mandatory output sizes. A sum of phase
upper bounds does not become a joint minimum merely because some phases separately match lower bounds.

For a concrete representation limit, take a linear history `c_0, ..., c_P`, `P` independent packages,
and a distinct stable baseline for `p_i` at `c_{i-1}`. Commit `c_i` has one direct unit scoped only to `p_i`.
Give all commits the same author and use no propagation or corrections. In a word RAM with
`w = Theta(log(P + 1))` bits, interned package and commit identities occupy one word. There are
`Theta(P)` relevant primitive input and output entries: one release and one unit
per package, with one author identity in each release. The `P` pending windows are distinct suffixes.
A method materializing one `Theta(P)`-bit set per suffix retains `Theta(P²)` bits. Scanning every suffix
separately for its author also takes `Theta(P²)` visits although author output has `Theta(P)` entries.
A chain-rank index stores one boundary rank per package, tests window membership in constant time, and
shares the one-author aggregate in `O(P)` words, or `O(P log P)` bits, and `O(P)` work for these
window and author subphases. Actual identifier strings and commit metadata bytes are charged separately.
This is a gap for those methods on this family, not a universal planner lower bound. The dated implementation
using them is identified in DESIGN-HISTORY.md. Comparison sorting of unsorted package names and other
planner phases retain their separately charged costs even on this family.

These comparisons are against specified methods, not against every possible planner. A method scanning
all `P` package candidates at each extraction to select the least ready name, while processing edges once,
takes `Theta(P² + E)`. A heap takes `O(E + P log(P + 1))`. With `E = O(P)`, the heap method is
asymptotically smaller as `P` grows. With `E = Theta(P²)`, reading the explicit edges can dominate both.
For windows, an adaptive method can first verify in `O(C + Au)` time that each repository's materialized
pending union is a chain, assuming constant-time indexed union membership. Building that index is charged
separately if it is not already present. `Au` counts all parent entries of union commits, including parents
outside the union. It can use rank intervals on such a chain and a general DAG method otherwise. If the
fallback already scans those same parent lists, verification adds only a linear pass to its bound.
The strict saving above is for the chain family's window and author subphases with the shared aggregate.
The implementation dated in DESIGN-HISTORY.md did not use this rank fast path. The subsequent single-history
implementation uses verified rank intervals and a shared author-prefix scan; the stated full-planner limits still
apply, and composed histories retain their general path. No workload distribution is specified,
so these worst-case and family comparisons make no average-case planner claim.

## 5. dispat theory: distributed task execution in CCME

**dispat theory: distributed task execution in CCME.** The name denotes the semantic planner of §13, the
fixed task-graph and authority rules of §28, the conditional task-time bounds below, and the durable-effect
recovery obligations of §§19 and 28.6. It applies to a single-package repository, a monorepo, the control and
source repositories of §27, and a linked repository family. Those topologies change how the pinned input is
assembled and how much planning and transport cost it incurs; they do not change a fixed graph's work and span
inequalities. A graph is fixed and finite for one run even when a node learns an external outcome only at runtime.
An unknown outcome selects a specified edge or status in that graph; it does not authorize discovery of arbitrary
new tasks. Hybrid execution (§28.3) compiles the known nonpush command paths and interprets first-only effect
decisions as their prerequisites settle. This is a specialization of pinned inputs followed by runtime decisions,
in the lineage of [partial evaluation](https://studwww.itu.dk/people/sestoft/pebook/); it does not claim to invent
hybrid compilation or to eliminate the first node's durable authority.

"Fully determined" has several different mathematical meanings here. Fixed valid history, configuration,
repository inventory and policy determine one semantic `Plan(input)` and one canonical task graph (§17.2).
If the complete initial execution state, all task outcomes, exact output bytes and exports, durations,
node eligibility, the full ordered external input and event stream (including native and destination
observations, membership, message delivery, crashes, restarts and recovery observations), and a total
decision order are also fixed, a deterministic transition function determines one canonical execution trace.
Deterministic scripts and effects can supply fixed output values from pinned inputs and predecessor outputs,
conditional on that fixed external stream; they do not fix the stream.
Fixing only status and duration does not fix a trace: two scripts can succeed at the same time yet produce different
bytes. The tie rule defines a trace but need not minimize its makespan. With unlimited compatible capacity,
the componentwise earliest start vector is unique and attains the exact minimum task makespan `Lk`, as
proved below. The scalar optimal makespan can be unique as a value
while many schedules attain it. A fixed ready priority can select one schedule without selecting one algorithm:
a heap and a balanced tree can implement the same priority (the example in *Comparison with named execution methods* in [FINDINGS.md](./FINDINGS.md)). With finite or overlapping capacities, the graph
does not in general determine a unique minimizing schedule, and the bound below is an asymptotic order and factor,
not an exact optimum or a theorem of unique implementation. Failure and external effects need the separate
recovery premises below; no statistical rarity assumption removes a counterexample.

One computational algorithm realizes the mode-independent planning contract, with §28.3 providing its normative
execution detail. First, pin and authenticate the exact history, configuration, release-record inventory and
repository identities for the chosen topology; reject an incoherent snapshot. The first node computes
`Plan(input)` and compiles its complete task graph, including virtual relay and outcome edges. In interpretation,
each other node recomputes those same functions from the pinned envelope. Index each vertex, its incoming
count and outgoing edges, and the signed terminal outcome of each direct predecessor. In compilation,
the first node initializes every node-neutral task descriptor and task ref; a node reads the compiled graph and
selects a locally ready eligible command without semantic replanning. In interpretation, each node recomputes
the same plan and graph before selecting. In either case the first node checks exact inputs, policy, capacity
and current ledger epoch before accepting the node's proposed claim. In hybrid, use compiled pickup for known
nonpush commands and interpret first-only effect decisions, passing only accepted outcomes across their
shared graph. On a logical terminal event, update that task and each outgoing edge once; a retry event reopens
the same logical task without discharging an edge. The first node alone persists claims, results, publication,
records and recovery decisions. It derives the next invocation's residual plan from new immutable records.
This is a valid algorithm across repository families because repository identity is part of every pinned key.
For an explicit graph, each node's initial indexing and one replay of all terminal events cost
`O(Tk + Dk + Fr)` under constant-time indexed updates; actual edge updates cost `O(Dk)` per node over one
complete run. With `Wn` independently interpreting nodes, aggregate indexing can cost
`O(Wn(Tk + Dk + Fr))`, plus separately counted claim, refusal, retry, membership and late-join events.
This counts one initialization per node; the `Qint` account below also counts independent restarts.
Sorting ready choices, compatibility search,
repeated independent planning, Git operations, bytes and effect settlement retain their separately charged
costs. In particular, interpreting
the same plan on `Wn` nodes can repeat planning work; it is not an end-to-end minimum-work claim.

## 6. Cyclic graph extension: determined intent and once-per-task execution

**Cyclic graph extension: determined intent and once-per-task execution.** A cyclic package relation graph
can determine release intent without determining a feasible publication order. The following extension makes
that distinction explicit. It evaluates the intent functions before execution-acyclicity validation, setting
aside §13.1's `E200` gate and the corresponding configured-stage checks for this mathematical extension only.
It does not permit a conforming implementation to accept a workspace those checks reject. A full
CCME plan includes the publication order (§13.10, §19.2); the *intent projection* here contains the per-package
bumps, channels, intended versions and admitted causes before that order is requested.

1. **Intent determinacy on a finite cyclic graph.** Fix any finite directed package graph, the exact input
   snapshots, configuration, version groups, baselines, release and withdrawal inventories, corrected commit
   units, scopes, holds and directive precedence. Assume the other input checks pass and
   `propagation.respectRanges: false`, the default. Then the §9.2, §13.8, §13.9 and §13.9a calculations yield a
   unique intent projection even when the package graph has cycles. If a subsequent version guard rejects
   that projection, determinacy does not turn it into an admissible release.

   *Proof.* Each unit supplies its original source set once. For each axis, the §9.2 multi-source breadth-first
   traversal seeds `seen` with that set, discovers each other reached package once at its shortest distance,
   and terminates after finitely many vertices and edges. A cycle cannot create another unit, enlarge the
   specified depth or return a contribution to its own source. The channel phase reads only fixed unit,
   baseline and ledger inputs; the total precedence rule of §13.8 selects one channel vector. The bump phase
   reads that completed vector and fixed delivery evidence; each admitted contribution is fixed, bumps fold
   by `max`, and cause sets fold by union. The version and disjoint group calculations consume those fixed
   aggregates and baselines. This is a composition of finite deterministic computations, not repeated
   propagation of newly computed bumps around a cycle. Each package's final intent is emitted once, after
   all of its contributions have been considered; discovery on the first walk does not finalize its intent.
   A policy whose range admission depends on the same-run intended versions introduces an additional
   dependency between these calculations. This proof does not cover that feedback merely by enabling
   `respectRanges`; a separately specified effective resolution rule and determinacy proof are required.

   A traversal costs `O(P + E)` in the worst case **per directive-bearing unit per axis**, not once for the
   whole planner. With `U_chan` channel units and `U_bump` bump units, these traversals cost at most
   `O((U_chan + U_bump)(P + E))`. Source-specific distances, admission and delivery queries, provenance,
   history, sorting, version arithmetic and output retain their separately charged §13.11 costs. In
   particular, one package can receive contributions from many units while still having one final intent.

2. **Cyclic input closure without repeated task execution.** The repository-set closure used in §27.2 also
   has a constructive extension to a finite cyclic relation graph. Orient an arc `p -> q` when `p` reads `q`;
   add one node for each nonempty shared group, with bidirectional arcs joining it to its members. Package
   nodes have their repository owner sets `O_p`, and each group node has the empty owner set. For every node,
   the equations are `X_p = O_p union (union over p -> q of X_q)`. Their least solution is the owners reachable
   from each node, including itself. It satisfies the equations, and any solution must contain every
   reachable owner by induction on path length, so this **least** solution is unique. Other, larger fixed
   points can exist; this is not a uniqueness theorem for arbitrary cyclic equations.

   Compute strongly connected components once, take each component's owner union, and evaluate the
   condensation DAG in reverse topological order. Members of a component reach one another, so they have
   the same closure; each component's set is evaluated once after the sets it reads. With the indexed group
   representation of the publication input closure in SPEC.md §13.11, the bound remains
   `O((P + E + V) ceil(Q / wordSize))`, including bitset unions, with the storage and name-expansion costs
   in that passage and in the storage ledger of MATH.md §3. These are computations of input sets, not executions of the package tasks represented by the
   graph. Condensing a component does not by itself execute its members or solve arbitrary task equations.

3. **Each task once when the effective prerequisites are acyclic.** Let a finite relation graph describe
   tasks and their data references; this graph may be cyclic. Supply a fixed execution contract that
   distinguishes inputs already initialized and pinned before this run from inputs produced by this run.
   Construct an effective prerequisite graph `H` containing every required same-run output dependency and
   every other ordering obligation. Assume `H` is acyclic, each listed task terminates and becomes enabled
   with its required inputs when its predecessors complete, sufficient compatible execution capacity is
   available for a serial execution, and the run is failure-free. Then there is an execution that
   runs every task exactly once: use a topological order of `H`, dispatch each task once, and record its
   completion. Induction along that order proves all inputs are available and all tasks complete. Vertices
   whose outcome gates select a skip are outside this every-task-executes premise; a skipped task may be
   logically terminal without having run. Under deterministic task functions and complete ordering of
   conflicting effects, the same induction gives determined outputs from the pinned inputs. Any external
   observations must also be fixed for that claim.

   For example, in a cyclic pair `A <-> B`, intended version strings can be known before either package's
   manifest is prepared. If preparing each manifest reads only those strings and its pinned source, both
   preparation tasks can run once without waiting for the other's prepared output. Conversely, if building
   each package requires the other's fresh build output, those are real same-run prerequisite edges and the
   premise fails. A feedback edge may instead read a validated previous-epoch output if the declared
   contract gives it that meaning. Every task then runs once **per epoch**, with initial values supplied
   before the first epoch; it does not compute a same-run fixed point or run just once across all epochs.
   No required input may be silently replaced by an old value or an ignored back edge.

   The task-time theorem below applies to `H`, using its work, span and the same resource premises, regardless
   of cycles in the descriptive relation graph. Charge input preparation, validation, transfer and any
   additional tasks explicitly. The claim is one execution of each task in this failure-free model, not
   exactly-once physical attempts or external effects across crashes. The existing §19 and §28 recovery,
   readiness and output-admission rules still apply.

4. **Limit for genuine prerequisite cycles.** If every edge of a directed cycle requires the predecessor's
   terminal completion before the successor starts, no task on that cycle can be the first to start. In the
   duration model, summing `S_next >= S_i + d_i` around the cycle also gives `0 >= sum(d_i)`, contradicting
   any positive total duration. All-zero durations remove that algebraic contradiction but do not supply
   the first terminal event required by readiness. A visited set avoids repeated traversal; it cannot supply
   a missing input. Thus determined intent alone does not imply once-only execution of an arbitrary cyclic
   prerequisite graph.

   Publication adds a distinct obligation. Suppose the intended releases are `A@2` and `B@2`, each requires
   the other's new version, and neither exists at the destination. The intent is determined, but publishing
   either first exposes an unresolved reference if the run stops before publishing the second. A later
   successful recovery may repair availability; determinacy does not guarantee it. Treating the strongly
   connected component as one publication task is valid only under a separately supplied contract with
   feasible internal preparation and an actual atomic visibility/finalization primitive for all required
   artifacts and authoritative records. An atomic record update alone does not make registry artifacts
   appear atomically. Component work, preparation and transaction costs must be charged, and any internal
   solver must be specified and proved to terminate; contraction proves none of these properties. Current
   CCME provides no such general cyclic publication primitive: `E200`, configured-stage `E233`, and the
   actual task graph's acyclicity requirement remain in force.

## 7. Undirected graph extension: an order attaining minimum completion time

**Undirected graph extension: an order attaining minimum completion time.** Let `G = (V, E)` be any finite
loopless undirected graph. Its bidirectional representation replaces each edge `{i, j}` by the two labeled
relation arcs `i -> j` and `j -> i`, using `|V|` vertices and `2|E|` arcs. This preserves adjacency and
reachability; the strongly connected components are exactly the original connected components. The cyclic
intent and input-closure results above therefore apply under their stated planning premises. It does not
follow that both arcs are execution prerequisites: that interpretation makes even one positive-duration
edge infeasible, by the preceding cycle proof. Self-loops require their own semantics and are excluded here.

### 7.1 Canonical bidirectional encoding and property transfer (informative)

**Canonical bidirectional encoding and property transfer (informative).** Restrict here to finite simple
loopless graphs on a fixed labeled vertex set `V`. Define

`B(G) = (V, A)`, where `A = {(u,v), (v,u) : {u,v} in E}`.

There is exactly one such symmetric adjacency digraph: membership of every possible ordered pair is
fixed by membership of its unordered edge, with no orientation choice. Conversely, for any simple
loopless digraph `D` whose arcs satisfy `(u,v) in A iff (v,u) in A`, let `U(D)` contain one undirected
edge `{u,v}` for each reciprocal pair. Then `U(B(G)) = G` and `B(U(D)) = D`, directly from the edge
definitions. These identities prove a bijection between the two graph classes. They do not assert
a unique drawing, vertex labeling, serialization or choice among other directed encodings. Parallel
edges, self-loops and extra attributes need explicitly specified identity and preservation conventions.

For any property `P` of undirected graphs, define its translated property on symmetric digraphs by
`P_bid(D) := P(U(D))`. The inverse identity proves `P(G) iff P_bid(B(G))`; it is this translation that
allows a theorem to transfer. In particular, each undirected path can be traversed in either direction
in `B(G)`, and every directed path projects to an undirected path. Thus connectivity corresponds to
mutual directed reachability, unweighted shortest-path distances agree, and
`indegree_B(v) = outdegree_B(v) = degree_G(v)`. Edge count instead becomes `|A| = 2|E|`.
These are structural correspondences, not equalities of physical work or communication cost.

Using the same word for a different directed property is not this translation. An undirected tree
with an edge is acyclic, yet `B(G)` has the directed cycle `u -> v -> u` for that edge. The transferred
tree property says that `U(D)` is a tree, not that `D` is a directed acyclic graph. Similarly, symmetric
adjacency does not confer directional effect authority or make both arcs hard runtime prerequisites.
The declared relation/conflict semantics and the execution acyclicity rules remain unchanged.

For the execution extension, give each undirected edge an explicit **either-order conflict** meaning:
its endpoint tasks cannot overlap, but either may run first. This is the distinction between precedence and
non-overlap constraints illustrated by
[OR-Tools' job-shop model](https://developers.google.com/optimization/scheduling/job_shop).
Writing `S_i` for a start time and `d_i` for its duration, an edge requires
`S_i + d_i <= S_j OR S_j + d_j <= S_i`, not both inequalities. Store that symmetric relation as two arcs
if useful, but select an allowed direction before using it as a prerequisite. A communication edge with no
timing constraint imposes neither inequality. An edge requiring a particular fresh output remains a hard
prerequisite in its required direction; this extension does not permit reversing it.

*Minimum-completion theorem.* Fix `n = |V|` enabled, terminating tasks with positive finite rational
durations `d_i` known exactly, a positive integer `s` of identical compatible slots, and an optional hard
prerequisite DAG `H` on the same vertices. Every task runs nonpreemptively once on one slot, each slot runs
at most one task at a time, and every conflict edge has the either-order meaning above. All necessary
same-run input dependencies and fixed effect orders are included in `H`; all other required inputs are
initialized and pinned. Each task becomes enabled when its predecessors complete. Assume a failure-free
run, zero transfer and scheduling overhead, and no additional capacity, placement, release-time or deadline
constraints. The objective is makespan, `T = max_i(S_i + d_i)` with starts `S_i >= 0`: when all tasks have
finished, not the sum of their completion times. Then a feasible schedule executing each task once exists,
and some such schedule attains the global minimum `T*`. A fixed tie rule can select one optimal execution
order and slot assignment. The optimum value is determined; the optimal order need not be unique.

*Construction.* For `n >= 1`, put `s0 = min(s, n)`. At most `n` slots can be occupied by a schedule of `n`
tasks, so identical slots can be relabeled into `1..s0` without changing any start or finish. Enumerate every
total order `pi` extending `H` and every assignment `a` of tasks to these `s0` labeled slots. Orient each
undirected conflict edge from its earlier endpoint in `pi` to its later endpoint. For each slot, link
consecutive tasks assigned to that slot in their `pi` order. Add the original
edges of `H` and call the resulting graph `D(pi, a)`. Every edge points forward in `pi`, so this is a DAG.
Its earliest start times are

```
S_i(pi, a) = max({0} union {S_j(pi, a) + d_j : j -> i in D(pi, a)})
T(pi, a)   = max_i(S_i(pi, a) + d_i)
T*         = min over pi extending H and a of T(pi, a)
```

The recurrence is evaluated in `pi` order. It respects every hard prerequisite, serializes each slot and
every conflict pair, and runs each task once. Tasks on different slots may overlap when no constraint
prevents it; `pi` is an order for choosing the constraints, not a requirement to serialize all tasks.
A topological order of `H` with every task on one slot proves the candidate set is nonempty. For no tasks,
define the empty schedule to have makespan zero.

*Optimality proof.* Take any feasible schedule, relabeling its occupied slots into `1..s0`. Order its tasks by
nondecreasing start time, breaking ties by a fixed task identifier. Positive durations ensure that tasks
related by a hard prerequisite, a conflict or a shared slot cannot tie in start time. This order extends
`H`, and the schedule satisfies every inequality of the corresponding `D(pi, a)`. Topological induction
in the recurrence shows that each constructed earliest start is no later than that schedule's start.
The constructed makespan is therefore no greater. Conversely, every constructed schedule is feasible.
There are at most `n! s0^n <= n! s^n` candidates, so their minimum is attained and is no greater than the
makespan of any feasible schedule. This proves the displayed `T*` is the exact global optimum for these inputs and
constraints, not just an infimum or a work/span lower bound. For each candidate, `T(pi, a)` is the weighted
longest-path length of its augmented DAG; the minimization chooses those ordering edges as well as the slots.

*Equivalent minimum-critical-path formulation.* Let `Dset` contain the candidate DAGs `D(pi, a)` above.
For `n = 0`, let it contain the empty DAG. Each candidate is a **spanning** DAG: every task remains,
including tasks isolated in the conflict graph. Then

```
L(D) = max over directed paths p in D of sum_{i in p}(d_i)
T*   = min over D in Dset of L(D)
```

Include single-vertex paths, and use zero for the empty graph. The inner maximum is the critical path of
one fixed execution DAG; the outer minimum selects the admissible DAG with the smallest such value.
Thus an optimal execution chooses the least critical-path weight across candidates, not a shortest route
through one DAG. Paths describe timing constraints; they are not alternative routes that let execution
skip tasks. A task shared by several paths still executes once.

The selected conflict arcs form a DAG subgraph of the bidirectional relation graph. The complete candidate
also retains every hard prerequisite and adds the slot-order edges, so it need not be a subgraph of the
original relation graph alone. Only these admissible candidates participate in the minimum: deleting a
required task, conflict constraint or hard edge to obtain a shorter path is not an allowed optimization.
The time minimization holds task identities and any already determined release intent fixed; it does not
choose versions or admitted causes. A conforming CCME release plan must separately pass its normal
validation. The same known-duration and resource premises remain necessary.

*What is unique and what this costs.* Fix a total order on task identifiers and slot labels. Among the
candidates attaining `T*`, choose the lexicographically first pair `(pi, a)`; the recurrence then gives
one canonical optimal schedule. This is a specified selection rule, not intrinsic uniqueness. Two unit
tasks joined by one conflict edge have minimum time 2, with either order optimal. Choosing an arbitrary
orientation is not generally optimal: for the path `A -- B -- C` with unit durations, two slots and no
hard edges, the orientation `A -> B -> C` takes 3, while running `A` and `C` together before `B` takes 2,
which is minimal because either conflict edge requires two consecutive units of time.

With `m = |E|` and `h` hard edges, streaming this enumeration takes at most
`O(n! s0^n (n + m + h))` arithmetic operations for `n >= 1`. It retains `O(n + m + h)` graph/index entries
and `O(n)` exact rational values, including a best candidate rather than every candidate; their bit storage
is charged separately. Slot chains use an array of `s0 <= n` last-task entries, so indexing them does not
require storage proportional to an arbitrarily large `s`. Exact rational arithmetic and identifier
comparisons also have their bit-operation costs. This is a finite offline construction,
not an efficient-optimality result or a lower bound on all algorithms. The optimizer computes candidate
schedules without executing the tasks; only the selected schedule executes each task once. It does not
obtain the optimal order by rerunning tasks to measure alternatives. Hidden durations admit an optimum
after their values are fixed, but this construction does not identify it before execution without those
values. Zero-duration terminal events require the separate readiness conventions above and are outside
this positive-duration proof. Crashes and external publication still require the existing recovery rules.

The undirected theorem optimizes under the explicitly declared conflict semantics. It does not make
arbitrary mutually waiting tasks executable, provide atomic cyclic publication, or change `E200`, `E233`
or the current executor's actual-DAG requirement. Once a candidate's ordering constraints have been chosen,
the fixed-DAG bounds below apply under their corresponding resource premises. They do not by themselves
perform the minimization over candidates.

## 8. The dispat theorem (bounds for a fixed task graph)

**The dispat theorem (bounds for a fixed task graph).** Here the task graph is the effective prerequisite
graph, a finite directed acyclic graph; the cyclic extension above permits cycles in descriptive relations,
not in these hard execution prerequisites.
There is no fixed upper limit on its task, edge or node counts; `Tk`, `Dk` and `Wn` remain input parameters,
and constants in asymptotic claims do not depend on them.
Each vertex `i` has a nonnegative realized duration `d_i`, making this a vertex-weighted DAG; a unit-weight DAG
with every `d_i = 1` is a special case. Its vertices and precedence edges are fixed before execution. Exact
durations may be known before task selection in an offline information model, or hidden until completion in a
nonanticipating online model. An estimate or bound on duration is not an exact `d_i`. For a fixed history,
configuration and inventory, §17.2 determines one semantic release plan and hence one task graph under
the execution policy: package stages, sign, version, syncLock, build, test, publication and record tasks, and the
edges of §19.2, §19.2a and §28.5. Let `R` name its publications, records and withdrawals whose effects require
durable recovery evidence. This does not identify a unique schedule, representation or executor. A command sweep
(§28.10) also compiles to a graph. Write `Wk = sum(d_i)` for its task work and `Lk` for the greatest sum of
nonnegative durations on a precedence chain. A modeled record task's duration is included in `d_i`; extra
protocol latency not represented by a task is outside the graph. The following bounds concern failure-free task
makespan. The lower bounds, work-conserving list guarantees and ideal earliest-start minimum apply pathwise to
each realized duration vector under their resource premises, whether or not its weights were known in advance.
Optional placement-dependent edge delays are modeled separately below; they are not silently included in `d_i`.
For arbitrary finite DAGs, the exact global task-time minimum `T = Lk` compares schedules of one already
compiled graph with fixed durations, zero overhead and enough compatible capacity to start every
ready task immediately. A finite one-pool capacity yields the factor and asymptotic bound of clause 2,
not a general exact optimum. Known weights can inform finite-capacity priorities; the stated list bound does
not prove exact finite-resource optimality or select a unique algorithm. Semantic planning, graph compilation,
scheduler bookkeeping memory and recovery have separate costs and no global minimum claim here.
The zero transfer and scheduling time and immediate zero-duration closure used below are ideal schedule premises,
not a wall-clock deadline or instantaneous cancellation guarantee for the §28 executor.

1. **Lower bounds.** Suppose every positive-duration task consumes one of `s` identical slots throughout its
   execution, where `s` is a positive integer. Every schedule has makespan at least
   `B = max(Lk, Wk / s)`: a chain is sequential, and `s` slots complete at most `s` units of work per unit
   time. More explicitly, assign each task's whole duration to the one slot it occupies. By the pigeonhole
   principle, some slot receives at least `Wk / s` work; that slot executes its assigned tasks serially, so
   `T >= Wk / s`. Independently, precedence forces `T >= Lk`. These are lower bounds: a scheduler can delay a
   ready task arbitrarily, so the graph alone gives no finite upper bound without dispatch assumptions.
   If records instead use a separate positive integer capacity `m_rec`, take no node slot, and hold an
   owner's lane exclusively through each record and the writes that prepare its publication (§28.2, §28.6), let
   `Wslot` be slot-task work, `Wrec` record work, `m_p` the publish budget, and `x_i`, `p_i`, `r_i` the exclusive
   preparation, publication and record durations for one owner's packages. An exclusive span of an owner overlaps
   nothing of that owner and its publications overlap only each other, at most `m_p` at a time, so the owner's
   exclusive spans and its publication time are disjoint and the owner term is
   `O = sum(x_i + r_i) + max(max(p_i), sum(p_i) / m_p)`. Where publications are serialized whole, as §27.2 requires
   and as §28.6 requires unless the implementation overlaps the commands, each whole publication is exclusive and
   `O = sum(x_i + p_i + r_i)`. `O` is a lower bound, not the least makespan. Where a publication's shared span
   follows its preparing writes by a downgrade that admits no writer, as in the lane of *Records and capacity*
   in SPEC.md §13.11, two publications that both have a preparing write never overlap: if the later shared span began inside
   the earlier one, the later preparation, which ends where its shared span begins, would overlap the earlier shared
   span, and two that begin together would have overlapping preparations. Their publication times then add, and
   the owner term of such a lane is
   `O' = sum(x_i + r_i) + max(max(p_i), sum(p_i) / m_p, sum of p_i over the publications with x_i > 0)`.
   Where every publication has a preparing write, `O'` is the serial `sum(x_i + p_i + r_i)`: such an owner gains
   nothing from overlap. Without the downgrade only `O` holds: preparations made before any command starts let
   the commands overlap. When these are the only positive-duration task types, every schedule has makespan at least
   `Bcap = max(Lk, Wslot / s, Wrec / m_rec, max over owners of O)`, with `O'` in place of `O` under such a lane.
   Each capacity and each owner lane supplies a separate work lower bound. If each record unit reserves recording
   capacity before its publication and holds it through its record, as *Records and capacity* in SPEC.md §13.11 specifies,
   `Wunit / m_rec` strengthens the bound, where `Wunit = sum(x_i + p_i + r_i)` over all record units, taking
   `x_i = p_i = 0` for a unit with no publication. This reservation bound follows from the time those units hold that capacity.
   `Wk / s` is not a bound when records consume time without consuming a slot. A run-wide stage limit can also
   supply `W_j / m_j` for work `W_j` charged to its `m_j` slots. Summed node capacity `n` gives `s = n` as a valid
   aggregate slot divisor. If every positive-duration slot task draws on exactly one run-wide stage limit,
   `s = min(n, sum(m_j))` is also valid. Each resource `r` with positive integer capacity `m_r` supplies the
   lower bound `occupied_work(r) / m_r`. Stage, node, recording and owner resources overlap in the distributed
   executor, so their maximum
   is a lower bound, not a matching schedule theorem. Work confined to a compatible subset of nodes, divided by
   that subset's capacity, can strengthen the aggregate node bound.
2. **One-pool list scheduling.** Assume `s` is a positive integer, every positive-duration task occupies exactly
   one of its interchangeable slots throughout, tasks are nonpreemptive, transfer and scheduling take no time,
   no owner lane or other capacity binds, and the schedule is work-conserving: a slot is idle only when no ready
   task can use it. Every ready zero-duration task or relay and its resulting zero-time closure also complete
   immediately, before time advances. Then
   `T <= Wk / s + (1 - 1/s) Lk <= (2 - 1/s) B`.
   Choose a task that finishes last. Trace backward by repeatedly choosing its latest-finishing immediate
   predecessor, stopping at a source. This schedule-dependent chain has duration at most `Lk`. Whenever none of
   its tasks is running before the last task finishes, its next unstarted task is ready: every predecessor of that
   task has finished no later than the chosen predecessor. Work conservation fills all `s` slots then. During
   chain execution at most `s - 1` slots are idle, so total idle slot-time is at most `(s - 1) Lk`. Since
   `sT = Wk + idle slot-time`, the inequality follows. This proves asymptotically optimal task makespan,
   `T = Theta(Wk / s + Lk)` for positive total work, under these premises. With all durations zero, task makespan
   is zero while graph processing still costs `Theta(Tk + Dk)` in the explicit scan model.
   The factor is sharp over arbitrary work-conserving list priorities. For `s >= 2`, let `s(s - 1)` independent
   unit jobs precede one independent duration-`s` job in the priority. The list finishes at `2s - 1`; an offline
   schedule runs the long job on one slot and `s` units on each other slot, finishing at `s`. Here
   `Wk / s = Lk = s`, so the ratio is `2 - 1/s`. This does not rule out better algorithms or priorities.
   Also, three independent unit jobs on two slots have `B = 3/2` but optimum 2: the lower bound need not be met.
3. **Disjoint stage budgets.** Suppose every positive-duration task draws on exactly one of `q` disjoint,
   interchangeable stage pools, pool `j` has a positive integer `m_j` of slots, these are the only binding
   capacities, and transfers, scheduling and unmodeled record overhead take no time. Every ready zero-duration
   task or relay and its resulting zero-time closure complete immediately, before time advances. A schedule
   that never idles a pool slot while a task for that pool is ready satisfies
   `T <= Lk + sum_j(W_j / m_j) <= (q + 1) max(Lk, max_j(W_j / m_j))`.
   Use the same last-finishing predecessor chain. At a time when no chain task runs, the next chain task is ready,
   so its pool is full. Charge that interval to the full pool. The total time chargeable to pool `j` is at most
   `W_j / m_j`; chain-running time is at most `Lk`. For one build and one publication pool this gives the
   within-three-times bound in *Build readiness* in [FINDINGS.md](./FINDINGS.md). This is a constant factor only when `q` is fixed.
   Placement restrictions, overlapping capacities, owner lanes, separate recording capacity and transfer time
   fall outside this proof. `Bcap` remains a lower bound where its stated capacity model applies. No factor
   against it follows here.
4. **Vertical and horizontal scaling.** Fix the graph and baseline durations. Let positive integers `h` and `c`
   count identical machines and compatible task slots per machine, so `s = h c`. Let a faster machine provide a
   measured uniform per-task speed factor `v >= 1`, giving every task duration `d_i / v`. Under clause 2's
   one-pool premises,
   `Wk(v) = Wk / v`, `Lk(v) = Lk / v`, and every schedule has task makespan at least
   `B(h, c, v) = (1 / v) max(Lk, Wk / (h c))`.
   The list schedule finishes within
   `(1 / v) [Wk / (h c) + (1 - 1 / (h c)) Lk]`, so its task makespan is
   `Theta((Wk / (h c) + Lk) / v)` for positive work. The constants do not depend on `h`, `c` or task count.
   A bigger machine (vertical scaling) can increase `c`, `v`, or both. Adding machines (horizontal scaling)
   increases `h`. Extra cores do not shorten a fixed chain unless its tasks also run faster. An upgrade that
   does not accelerate a task, such as an I/O-bound task, supplies no such `v` for it.
   This uniform `v` and `c` model does not imply unlimited vertical speedup: one physical machine has finite
   usable slots, and attainable per-task gains depend on its hardware and the workload. Unaccelerated serial
   work, memory waits and I/O waits still contribute to a critical path; the `Lk / v` formula applies only
   when the upgrade accelerates every modeled task by that factor.

   On a chain `Wk = Lk`, every task waits for its predecessor. The chain lower bound and immediate dispatch
   both give exact task makespan `Lk / v`, independent of `h` and `c`: only faster execution of its tasks helps.
   For `n` independent equal-duration tasks of baseline duration `d > 0`, each slot can finish at most
   `floor(Tv / d)` tasks by time `T`. Hence `T >= (d / v) ceil(n / (h c))`, attained by filling all slots in
   successive batches. These tasks benefit from both faster tasks and more machines or slots, until packing
   and the one-task span limit remain. No fixed upper bound on `n` is assumed.

   If node membership instead varies during execution, let `s(t)` be the nonnegative number of compatible
   one-task slots actually admitted at time `t`. Any schedule that performs total slot work `Wslot` by `T`
   satisfies `Wslot <= integral_0^T s(t) dt`, and precedence still gives `T >= Lk` when modeled durations
   do not change. These are lower bounds only. Join delay, eligibility subsets, task packing, owner lanes,
   validation and transport can leave admitted slots idle; clauses 2 and 4 supply no matching upper bound
   or unique best online join schedule. A late node cannot improve work already completed or a fixed chain.

   For positive `Lk`, `Wk / Lk` is the slot count at which the work term of `B(h, c, v)` ceases to exceed span;
   it is a lower-bound threshold, not an exact runtime cap. More slots can still shorten a schedule that misses
   the bound. Under separate stage, recording and owner capacities, their load terms can dominate. A configured
   order shortens span only by removing a constraint on an actual longest chain; unordered stages need not be
   on such a chain or able to overlap through their surrounding dependencies.

   There is a sufficient, possibly conservative, saturation point in the same ideal one-pool model. Let `w`
   be the width of the task precedence poset, the greatest number of pairwise incomparable tasks. If
   `h c >= w`, every ready task can start immediately, including zero-duration relays: the running tasks
   together with the ready, unstarted tasks form an antichain and hence occupy at most `w` slots.
   Earliest-start execution then takes exactly `Lk / v`. This does not identify the smallest saturating slot
   count. It assumes zero transfer and setup time and does not extend to restricted placement or the
   distributed resource model.

   To include transport, fix a placement `P` and assign each precedence edge `e = (i, j)` a nonnegative
   minimum mandatory delay `tau_e(P)` after `i` completes and before `j` can start, excluding scheduler wait
   and time counted in task durations. For task duration `d_i / v`, let `Ltau(P)` be the greatest, over directed
   paths, of the sum of their task durations and edge delays. Write `T_run` for elapsed time from run start,
   before any counted task or mandatory transfer, through the last task completion. The start-time constraints
   give `T_run >= Ltau(P)`
   for every schedule using `P`. If all required transfers on one shared bottleneck carry `V(P)` bytes at
   aggregate rate at most `R > 0` and complete within the measured run, also `T_run >= V(P) / R`. These are
   separate lower bounds: their maximum is valid, but their sum need not be, since transfer and execution can
   overlap. Thus `min_P max(Ltau(P), V(P) / R)` lower-bounds the best schedule over admissible placements when
   the same bottleneck condition holds for each `P`. Adding optional, unused, cost-free machines cannot increase
   the best makespan when every old placement remains admissible. A strict slowdown therefore needs a mandatory cost
   or a changed admissible-placement rule.

   One exact case makes that condition explicit. Take a positive integer `n` of independent tasks of equal
   duration `d > 0`. Let positive integers `h` and `c` count identical machines and interchangeable slots
   per machine, respectively, with uniform speed `v`. Require a serialized
   control transfer of duration `a > 0` to each of the `h - 1` additional admitted machines, all before
   any task starts, whether or not that machine receives work. With no other overhead, the minimum end-to-end
   makespan is `T_run(h) = a(h - 1) + (d / v) ceil(n / (h c))`: the transfer is serial, and filling slots in
   batches attains the compute term. For `h >= ceil(n / c)`, the compute term is `d / v`, so
   `T_run(h + 1) - T_run(h) = a > 0`. More generally, if mandatory nonoverlapping overhead `C(h)` precedes
   task execution and the optimal task time is `T_task(h)`, the minimum run time is `C(h) + T_task(h)`.
   Adding machines then slows that optimum exactly when
   `C(h + 1) - C(h) > T_task(h) - T_task(h + 1)`. Without those decomposition premises, this comparison is
   not an end-to-end formula and no universal best machine count follows.

5. **Recovery is a separate property.** The failure-free inequalities do not bound a run across failures,
   retries, outages or reconciliation. §19.1 and §19.3 require durable publication records and failure blocking;
   §17.2 recomputes a later plan from the records. A publication and its record are separate writes, so there
   is no general guarantee that the effect and record are atomic across those systems. Before a dependent that
   waits for publication or recording proceeds, or success is reported, the record is made durable. Section 19.4
   reconciles a published version whose record was lost in the intervening crash window when identity can be
   verified. Withdrawal uses the separate records
   and recovery rules of §26; no time bound for it follows here. A moved branch is joined while the
   release record stays attached to its original commit (§19.1, §27.7). These rules preserve the specified
   release semantics, but the work-span proof neither makes a saga the unique executor nor proves a bound on
   recovery time or durable history size.

**Where the guarantees stop.** Clauses 2 and 3 guarantee constant factors in two regimes: one pool of
interchangeable slots, and a fixed number of disjoint stage pools, in each case with no owner lane binding.
*Owner lanes: where efficient execution stops* in [FINDINGS.md](./FINDINGS.md) states where these guarantees end.
Without concurrent records of different owners, as under the one-at-a-time reading of §19.3, a serial order is
exactly optimal in the model of that section. With concurrent records, and with records given a capacity of their
own (M1 and M2 there), in the model of that section a fixed number of owner lanes keeps a constant factor against
`Bcap`. The owner-lane inapproximability theorem, stated alongside the clauses above, shows that with unboundedly many
owners no constant factor holds against `Bcap`, none is attainable in polynomial time unless `P = NP`, and none online
when durations are hidden. Against the optimum with concurrent records, the lane disciplines that §28.6 and *Records
and capacity* (§13.11) name, and the one-at-a-time order of §19.3, are slower by a factor that grows with the number
of owners. None
of these results changes a clause above: each concerns a regime that clauses 2 and 3 exclude by their premises.
Established results behind the clauses are listed in *Known results behind the dispat theorem and its limits* in
[RELATED-WORK.md](./RELATED-WORK.md).

## 9. Observer-history sufficiency

**Observer-history sufficiency.** Fix the validated run inputs, an initial coordination state `S_0`, a
deterministic replay transition `F`, and one durable, fenced append authority. Let it admit verified
coordination events `e_1, ..., e_m`, assigning a strictly increasing durable sequence and binding each event
to its exact accepted state and applicable run, epoch, task and attempt identities. For the §28 profile,
the exact signed tips, companion ledger and event index supply these bindings and settlement rules.
Assume a peer authenticates one contiguous prefix, rejects conflicting records at the same identity,
and applies each accepted event once. Define `S_j = F(S_(j-1), e_j)`.
Every peer replaying the same prefix obtains the same `S_j`: the initial states agree, and induction on
`j` preserves agreement because the next event and transition are identical. No cross-node physical-clock
comparison appears in this proof. A durable sequence is sufficient for this order; the observer may also
attach readings of its own monotonic clock for elapsed-time measurements. A counter orders events but
does not itself measure seconds. Exact recorded clock-dependent decisions and other external inputs
must be included whenever replay depends on them; a partial log does not determine a full physical trace.
The replay induction is the standard state machine replication principle ([RELATED-WORK.md](./RELATED-WORK.md#distributed-systems-results-behind-the-observer-and-recovery-statements)); what is specific to dispat is the
binding of each event to run, epoch, task and attempt identities, not the induction.

This is the observer's acceptance order. A remote event can occur first and be reported last. Merely
appending reports as they arrive does not even guarantee their source causal order: a report for a
send can arrive after the report for its receive. To preserve specified causal prerequisites in the
accepted transition order, admission requires their verified predecessor evidence first; an early report
can wait or be recorded as pending evidence without prematurely admitting its claimed outcome. Concurrent
eligible reports can receive either serialization order. A later report never retroactively changes an
already accepted prefix. The log does not prove that every remote event was observed, that a signed
statement is true, or that an external destination committed its claimed effect. Those facts retain their
separate verification and recovery requirements. Logical or vector clocks can also carry causal information
among peers; a single observer is a sufficient architecture here, not the only possible causal-history design.

Passing a verified prefix, or a missing suffix after an authenticated checkpoint sufficient for the same
replay state, lets another node recover that ordered view. Peers at different prefix lengths may have
different current states. Eventual agreement on a given finite prefix additionally requires its retention,
eventual delivery and successful replay; there is no instantaneous agreement during a partition. A
checkpoint must preserve the evidence needed for subsequent authorization and recovery, not just a count.
The §28 profile's required signed-root replay and unread-event retention remain unchanged; this observation
does not introduce a checkpoint shortcut into that protocol. Observer restart or handoff needs durable
continuity and fencing of the former authority. In §28, same-generation recovery also retains the signing
authority and TLS key/certificate pin; loss requires aborting and fencing the old generation, settling
outstanding effects and bootstrapping a new one. Copying a log to another node alone cannot authorize two
independent writers or settle an external effect whose outcome is unknown.

Elapsed time between two observations on one monotonic clock may include intervening execution, queueing and
communication. It is not automatically the remote task's execution time. That measurement needs local
start/end readings on the executing node, or an explicit cross-clock uncertainty model, with clock-rate
accuracy stated for physical-time claims. A timeout records the observer's decision to suspect or stop
admission; it does not prove a remote process stopped, a queued request cannot commit, or physical effects
occurred exactly once (§28.3 through §28.7). These results concern information and ordering. They are not consequences
of the work/span inequality and establish no fastest observer, minimum log size or bounded recovery time.

The optional [WolframScript checks](./verify-math.wls) verify the displayed capacity and scaling algebra,
enumerate one-pool DAG/list schedules with one to four vertices, and check the stated sharp and packing examples.
They also compare the chain-window scan formulas with measured counts recorded on 2026-10-25, and check example
laws of the expected completion-time objective below by exact sums and integrals. The finite cases and examples
supplement the proofs above; they do not prove the claims for arbitrary DAGs or establish uniqueness or
global planner optimality. WolframScript is not required for dispat's regular build or test suite.

## 10. Forward-recovery necessity (the saga class)

**Forward-recovery necessity (the saga class).** Here a saga-style protocol means one that preserves completed
irreversible effects, obtains durable evidence of their verified outcomes, gates work on the effects it actually
requires, and derives later work from that evidence. Assume a publication can commit at an independent destination
and cannot be undone, its canonical CCME release record is a separate immutable write, no transaction atomically
commits both systems, and a crash erases volatile run state. Correct recovery never records an absent publication
as completed and never blindly repeats a non-idempotent publication. Conditional progress is possible when
destinations eventually respond, required tasks eventually succeed, and uncertain outcomes can be verified or
safely deduplicated. Under these assumptions, every correct CCME recovery has the saga-class invariants:

There are two separate necessity arguments. **Crash indistinguishability:** if the external effect is attempted
before its local record, a crash can leave the same surviving local state whether the destination committed or
did not commit. No algorithm reading only that state can safely choose both retry and skip: retry may duplicate
the first history, while skip loses the second. A verified destination identity, atomic destination receipt or
deduplicated request distinguishes or safely merges the histories. Reversing the writes does not solve it:
a record written before an uncommitted effect falsely certifies publication. This argument needs no probability
claim and holds for one task, so adding more schedulers or nodes cannot remove it.

**Delayed-attempt indistinguishability:** even after an authoritative absence read, an older accepted request may
still be in flight. Two executions can give that same read; in one the old request later commits, in the other it
never does. A fresh non-idempotent request after the read duplicates only the former. A settled or fenced old
attempt, or destination deduplication of the stable request identity, is therefore necessary for safe retry under
asynchronous delivery. This argument does not rely on a process crash. It explains why an HTTP `404` at one
instant is not proof that an older proposal can never land (§28.4). Together the arguments establish necessary
observable evidence and ordering, not that every effect can be made safely retryable.
Both arguments are instances of the standard uncertain-outcome problem ([RELATED-WORK.md](./RELATED-WORK.md#distributed-systems-results-behind-the-observer-and-recovery-statements)); what is specific to dispat is
their application to a publication and its separate release record.

For an irreversible external task, call the modeled admission *crash-ready* when it has a stable request or
artefact identity, a durable path for the canonical record, and a declared way to settle an uncertain attempt.
That way can use destination-side deduplication or an atomic receipt, or authoritative identity verification
after the prior attempt is settled or fenced (§28.6). Before dispatch, the modeled executor checks these
capabilities. The check cannot prove future destination availability or the semantics of an arbitrary script.
Starting a task without such a contract admits a **recovery-ambiguity anomaly** if a crash occurs around
the effect and record writes: a committed
effect and an uncommitted effect can leave identical surviving local evidence, with no supported safe path to
retry, adopt or finish. The executor can withhold new effects and report uncertainty, but cannot claim
conditional progress or safe takeover while a prior attempt remains unresolved.
This is an informative anomaly description, not a new diagnostic number or a claim that an engine already
performs this check.

* A record written before publication can survive a crash without its effect. The next plan would treat an
  unpublished version as released (§13.3), so the canonical record follows a verified effect (§19.1).
* A publication followed by its record has a crash window. After a crash, two histories can have the same local
  durable state and no tag: in one the destination accepted the version, and in the other it did not. Blind
  retry can duplicate the first effect or be refused by an immutable destination; blind skip loses the second.
  A destination receipt or deduplication that is atomic with its effect, or authoritative identity verification
  and adoption (§19.4), resolves the uncertainty. An absence response alone does not authorize retry while an
  older request may still arrive: that attempt first needs settlement or fencing, or destination deduplication
  (§28.6). If a registry already holds the version but identity cannot be established, §19.4 raises `E198`.
  An unverified existence check cannot justify adoption, since the existing artefact may be foreign.
* A completed irreversible publication remains part of the next state. Deleting its record or treating a
  withdrawal as an undo would contradict that state; §26 treats withdrawal as a separate effect. The durable
  record is made before work that requires that publication proceeds or the run reports success. A durable
  record write is evidence of itself, so no recursive record per record task is needed.
* On provider failure, §19.3 blocks consumers with no independent cause and the consumers whose every cause
  is still owed by failed or blocked providers. A consumer with its own cause can proceed after reconciling to
  what actually published. A later invocation recomputes from immutable records (§17.2), so it neither blindly
  replays completed effects nor trusts an old plan after the durable state changes.

The first bullet is a false-record counterexample; the second uses indistinguishable post-crash histories.
The latter two follow from irreversibility and the specified dependency semantics. Any implementation that
uses destination-side deduplication, receipts,
an outbox, or a different scheduler can satisfy the same observable invariants. Thus saga-style forward recovery
is necessary as a semantic class under these assumptions, while no particular saga algorithm is unique. Given
a fixed finite graph, stable inputs, fair dispatch and retry, settlement of uncertain attempts, and a crash-free
interval in which every required pre-record stage, tracked effect and canonical record succeeds, topological
induction completes the remaining release obligations through their records in that invocation. Across invocations,
§13.7c G6 governs convergence of recomputed residual plans and permits extra catch-up releases. Post-record
stages in `A_p` are not resumed by the next release plan. Their effects need an independent durable replay
contract if completion after a crash is required. Arbitrary crashes or unverifiable outcomes supply no
completion-time or retry-work bound, and this argument
establishes no minimum auxiliary memory.

## 11. Conditional recovery sufficiency

**Conditional recovery sufficiency.** Assume an exact durable attempt identity, a destination operation that
deduplicates that identity or can verify its settled effect, an immutable canonical record written only after
that verification and before a success terminal or dependent admission, and a durable task decision bound
to that record. A verified interim publication receipt can stand in only for the specific dependency gates
§19.4 permits until the final tag is written. Induct over accepted decisions.
Initially no record asserts an absent effect. A completed non-effect task changes no publication record; a
verified publication may add only its matching record before its success decision; an uncertain attempt
blocks conflicting work until it is settled or fenced. Each transition preserves record soundness and
prevents a second unverified effect at
the same identity. On restart, replaying exact records and decisions reconstructs the same invariant; it does
not depend on volatile completion memory. If the finite residual graph is fairly retried and an eventual
crash-free interval lets every required task, effect verification and record write succeed, topological
induction completes every eligible remaining obligation. This proves safety and conditional discharge,
not exactly-once physical execution of arbitrary shell commands, completion under perpetual failures,
or a unique saga implementation. Classic compensations are unnecessary for effects this profile cannot undo.

## 12. Idempotent replay under stable inputs

**Idempotent replay under stable inputs.** Fix the source revision, resolved configuration, toolchain, environment,
task inputs and their identities. Suppose each build or stage is a deterministic function of those inputs and of
its predecessors' outputs. Topological induction then gives the same output bytes and digest on every attempt:
sources repeat, and a task repeats when its predecessors do. A deterministic plan alone does not prove this for
scripts that read clocks, randomness, mutable network data or unrecorded environment. Those inputs need pinning
or the task needs a separate repeatability contract before identical rebuilding can be claimed.
An artifact digest does not make an unrelated webhook, charge or other external script effect idempotent;
each such effect needs its own stable request identity and destination deduplication or settled outcome.

For a publication, bind a fixed key `K = (owner, package, version)` to the planned source and artefact digest `J`.
Let `F_{K,J}(x)` be the destination state after a permitted request. If `K` is absent, bind it to `J`.
If `K` already names `J`, leave the state unchanged and report verified success. If it names different content,
refuse. A destination can provide
this as an idempotent conditional put or atomic request deduplication. An immutable destination that refuses a
second put can implement the same effective transition through authoritative identity verification and adoption
(§19.4). For absent or matching state at an immutable key, `F_{K,J}(F_{K,J}(x)) = F_{K,J}(x)`.
A mismatch is refused, never silently skipped. The equation does not authorize retry across an intervening
conflicting writer. A prior in-flight request is settled or fenced before an absence result authorizes retry,
unless the destination deduplicates it
(§28.6). A bare existence check is insufficient.
This idempotence, and its failure across an intervening writer, are standard ([RELATED-WORK.md](./RELATED-WORK.md#distributed-systems-results-behind-the-observer-and-recovery-statements)); what is specific to dispat
is the binding of the key `K` to the planned digest `J`.

The canonical tag has the analogous create-only transition at the planned commit: absent becomes that tag,
matching existing tag is already complete, and a different tag is refused, never rewritten (§19.1). If a crash
occurs before an effect attempt starts, rebuild and request the same `K, J`. If an attempt may have started,
settle or fence it, or rely on destination deduplication. After publication but before its record, verify the
same effect and write the tag; skip the put if the destination already holds verified `J`. After a durable
tag, the next plan skips that completed package. Induction over any finite sequence of crashes preserves each
verified effect and tag identity for a fixed attempted `(K, J)`. With fair retries, stable inputs, settled attempts
and eventual successful effect and record writes, replay of that identity is safe. Under §13.7c's retry invariant
and G6's additional finite-debt and eventual-progress premises, G6 gives an empty non-held forward plan after
bounded successful-progress runs. The sequence can include catch-up
releases, so its records need not equal those of an all-successful first run. Replay-protected pre-record obligations
complete before their tags; completion of post-record or untracked side effects does not follow. After partial
success, new valid records change the inventory and discharge completed units. The next run derives a residual
plan; it does not replay an unchanged full plan. Repeated builds and identical
effect requests are safe under these premises, but arbitrarily many crashes can add unbounded work and time.
This is an informative replay contract, not a claim that arbitrary external commands already satisfy it.

## 13. Correctness across the three layers

**Correctness across the three layers.** Within each invocation, fix one source, configuration and record
inventory snapshot for every layer. If `Compute` emits the unique semantic plan of §13, task compilation
preserves exactly its stage and dependency precedences, and the executor admits irreversible effects only
with the evidence and replay contract above, then every durable
completed record describes an effect allowed by that plan. Induct on task precedences: a task starts only after
its required predecessors, and a recorded irreversible task has a verified effect with the planned identity.
After a crash, a later invocation reads the updated record inventory. If other inputs remain fixed and the
retry invariant of §13.7c holds, immutable records discharge completed units and §17.2 derives the residual
plan from verified state. Under the stated fairness and eventual-success premises, the retry invariant and
G6's finite-debt progress premises,
§13.7c G6 gives an empty non-held forward plan, possibly after catch-up records. This composition establishes
record soundness and discharge of eligible obligations, not equality with an all-successful first-run record set.
Post-record effects require their own durable replay contract for a completion claim. Planner work, graph
construction, failure-free task time and retry work have separate accounts. Optimality of one phase would not
make their sum or auxiliary memory jointly minimal.

## 14. Earliest starts with unlimited compatible capacity

**Earliest starts with unlimited compatible capacity.** For any finite compiled DAG, take time zero as the origin
and make every source task available then. Suppose every task has a fixed nonnegative duration and can hold its
own compatible slot through completion. Dispatch, transfer and other capacities add no
delay. A zero-duration task releases its successors immediately. Define the earliest start of task `i` by
`E_i = max(E_j + d_j)` over its immediate predecessors `j`, with the empty maximum zero. Starting task `i` at
`E_i` is feasible: a topological traversal computes the values, and every predecessor finishes by `E_i`.
Event-driven dispatch realizes these starts without knowing
durations beforehand: by induction, each final predecessor completion makes its successor ready at `E_i`.
Conversely, induction in that same order shows that every feasible schedule starts `i` no earlier than `E_i`:
each predecessor starts no earlier than its own `E_j` and finishes no earlier than `E_j + d_j`. Thus `E` is the
unique componentwise earliest-start vector, and starting
every ready task immediately realizes it. Its makespan is `max_i(E_i + d_i) = Lk`, the global minimum among
precedence-feasible schedules of this fixed graph. For an empty graph, define the maximum over tasks and its
makespan as zero. This characterizes the
maximal-parallel policy for arbitrary finite task counts, without a configured
task-count cap. It does not make the makespan-optimal schedule unique: independent tasks of durations 3 and 1
finish by time 3 if both start at zero, and also if the shorter task starts at time 1. It does not select a
unique graph representation or executor. With finite slots or other binding capacities, readiness alone does
not decide which competing task starts first, and clause 2 gives the stated bound rather than exact `Lk`.

The same exact result has a second proof through path constraints, independent of the event-dispatch induction.
For each edge `j -> i`, feasibility requires `S_i >= S_j + d_j`, and each source has `S_i >= 0`.
Summing these inequalities along any source-to-`i` path shows that `S_i` is at least that path's duration before
`i`. Taking the maximum over paths gives `S_i >= E_i`. Conversely, define `E_i` as that path maximum.
Every edge inequality then holds, so with one compatible slot per ready task all tasks can start at `E_i`.
The latest finish is exactly the maximum weighted path, `Lk`. Thus longest-path feasibility and the
componentwise lower bound meet at one vector. This max-plus constraint proof and the event induction establish
the same observable optimum by different routes. Neither proves a unique program or a finite-capacity optimum.

## 15. Configured stage graphs: acyclicity and realisability

The stage, package-graph and realisability definitions are those of *Configured stages in the compiled plan* in SPEC.md §13.11.

### 15.1 Lemma: the package graph is acyclic

*Lemma.* If `E_p` is acyclic, so is `G_p`. `A_p` is closed under reachability in `E_p`: a stage that a stage of `A_p`
reaches is reached from `publish`, and is not `publish` itself since `E_p` is acyclic, or is reached from the `announce`
that begins `A_p`. No added edge leaves `A_p` either, since a publication edge starts outside `A_p` and a record edge
starts at `publish`, at a stage outside `A_p` or at `rec_p`. A path that enters `A_p` therefore stays in it. A cycle
through `rec_p` leaves it into `A_p` and would have to return along an edge into `rec_p`, which starts at `publish` or
outside `A_p`. A cycle through a publication edge `s -> publish` and not through `rec_p` leaves `publish` along an edge
of `E_p`, since no added edge other than `publish -> rec_p` starts there. That edge enters `A_p`, and the cycle cannot
return to `s`, which lies outside it. Any other cycle lies in `E_p`.

### 15.2 Sufficiency of conditions 1 to 4

With conditions 1 to 4, the transitive closure of each `G_p` realises the configuration of `p`, and the base task graph
is acyclic. By condition 2 and the lemma `G_p` is acyclic, so its transitive closure is a strict partial order that
contains `G_p`, and by condition 3 it leaves every `parallel` pair incomparable. For the plan, map each task to its
package. Every cross-package edge runs from a task of a provider to a task of a consumer that reaches the provider in
the graph of condition 4 by a path of at least one edge: the publication-order and record edges along the edge kinds of
§13.1, and the readiness edges and the provider builds of §28.5 along build dependencies that are not `none`,
each taken
over the whole graph and so through packages outside the plan as well. A cycle of tasks that uses a cross-package edge
therefore maps to a closed walk of at least one edge in that graph, which contains a cycle, against condition 4. A cycle
that uses none lies in one `G_p`. The same projection shows that no path between two stages of `p` leaves `p`, so the
order the base task graph puts on `S_p ∪ {rec_p}` is the closure of `G_p`, which realises the configuration of `p`.

## 16. The compiled plan

*The compiled plan.* The plan of the dispat theorem is the union over the planned packages of their package graphs with
the cross-package edges, and its `R` holds the publications and the records. For a realisable configuration whose
complete plan task graph also passes the acyclicity check, the structural premises hold: the tasks are finite,
every dependency is known before the first task starts, and the
precedence relation is acyclic. The clauses hold with `Lk` the longest chain of the whole task graph, `rec_p` included.
Where every task that takes time takes a slot, clause 1's bound is `max(Lk, Wk / s)`. Under the capacities of §28.2 and
§28.6 the separate resource terms of clause 1 apply, including `Wunit / m_rec` for reserved record units. Clause 2's
factor is claimed
only on that clause's whole premise: slots are interchangeable, transfers cost nothing, every task that takes time
draws on one pool of `s` slots, and no owner lane binds. Two corollaries follow.

1. **An edge no data needs never makes the plan faster.** Hold the configurations of the other packages fixed, and
   compare the realisable configurations of `p` that serve `D_p` and share `S_p`, the scripts and their durations, the
   cross-package edges and the post-publication set `A_p`. Assume this comparison class is nonempty and its
   complete plan graphs pass the acyclicity check. For example, data requirements containing `build -> version`
   conflict with required `version -> build`, leaving no such configuration to optimize.
   The publication and record edges depend only on `S_p` and
   `A_p`, so they are one set `F_p` for all of them, and `G_p = E_p ∪ F_p` is monotone in `E_p`.
   When the closure of one
   configuration's `E_p` contains another's, so does the closure of its `G_p`, and so does that of the whole plan, since
   the cross-package edges are shared. Every execution the larger order admits the smaller admits too, under the same
   capacities, so the fastest under the larger is no faster. An edge added to `E_p` with `A_p` left as it was therefore
   never shortens the fastest execution, and it can lengthen it: two stages of duration 1 that share no data end
   together at 1 unordered and at 2 ordered, with two free slots. `A_p` is held fixed because moving a stage after the
   publication changes which edges the publication adds, so two configurations with different `A_p` are not comparable
   by containment.

   Let `K` be the transitive closure of `D_p`, `R_p`, the publication and record edges and, where `p` has no
   publish stage and `A_p` is not empty, the edges from the `announce` that begins `A_p` to every other stage of `A_p`,
   which every compared configuration has in the closure of its `E_p`. The closure of every compared `G_p` contains `K`,
   so a compared configuration whose `G_p` has the closure `K` is the fastest of them. One exists. Restrict `K` to
   `S_p`, let `T` be the transitive reduction of that restriction, and let the configuration state every edge `s -> t`
   of `T` as `t` in `before(s)` and `s` in `after(t)`, leaving out the side that is the `announce` beginning `A_p`. `K`
   is acyclic, since it lies in the closure of a compared `G_p`. `R_p`, which lies in `K`, relates every stage to
   `version` or `build`, and a stage that a finite order relates to another has an edge in its reduction, so every stage
   has an edge in `T`, and every stage but that `announce` places itself and has no default edge into it. The `announce`
   keeps its default edges `x -> announce`. Each such `x` lies outside `A_p`: a compared configuration has the same
   default edges and puts every stage of `A_p` after the `announce`, so an `x` in `A_p` would close a cycle in it. Hence
   `x -> rec_p -> announce` is in `K`. `E_p` is then `T` with `R_p` and those default edges, all in `K`, and its closure
   is `K` restricted to `S_p`. Its post-publication set is the compared `A_p`: `K` puts every stage of `A_p` after
   `publish`, or after that `announce`, and no other stage, since every other stage precedes `publish` or `rec_p` by
   `F_p` and `K` is acyclic. Its `G_p` is `E_p ∪ F_p`, whose closure is `K`, so it serves `D_p`. It meets conditions 1
   to 3, since its constraints name other stages of `S_p`, its `E_p` is acyclic and it states no `parallel` pair, and
   condition 4 is shared. The transitive reduction of `K` on `S_p`, stated as constraints, thus gives an `E_p` that
   reaches it.

   `parallel` adds no edge and asserts that two stages stay unordered, which condition 3 checks: it is how a
   configuration states independence.
2. **Node capacity affects the work bound; order affects span.** The configured order changes neither tasks nor durations,
   so `Wslot`, `Wunit`, `Wrec`, each stage load and each owner's term `O` are fixed. `Lk` cannot rise when an actual
   precedence edge is removed, since every chain of the smaller order was a chain of the larger one. Let `n` be
   summed node capacity and keep the graph, task durations, stage limits, recording capacity, owner lanes and node
   compatibility fixed while varying interchangeable node slots. Define
   `B0 = max(Lk, max_j(W_j / m_j), Wunit / m_rec, max over owners of O)`,
   omitting terms for capacities absent from the model. The resource-load lower bound then contains
   `B(n) = max(B0, Wslot / n)`. If `B0 > 0`, the aggregate node-work term ceases to dominate at
   `n = Wslot / B0`. This is a knee of that lower bound, not a point where actual execution necessarily reaches
   `B0`. In the one-pool case `B0 = Lk`, giving the threshold of clause 4. If `B0 = 0`, all modeled task
   durations are zero and only graph and scheduler work remains. Compatibility restrictions or newly added
   nodes with different capabilities can change other lower-bound terms, so summed capacity alone supplies no
   universal fleet scaling threshold.

   Above the knee `Wslot / n` still decreases, while `B(n)` stays at `B0`; more nodes can shorten a schedule
   that misses the bound. Removing configured order can lower the span term only if an actual longest chain
   becomes shorter. It lowers `B(n)` only if no unchanged resource term remains as large. One owner with ten
   packages, each with `p_i + r_i = 10`, whose publications are serialized whole, and `Lk = 12` has a lower bound of
   at least 100 from its lane, regardless of stage order. Where §28.6 lets its commands overlap within a publish
   budget of ten, with `p_i = 9`, `r_i = 1` and no preparing write, its owner term is 19. With overlapping capacities no constant-factor schedule bound is claimed.

## 17. The dispat algorithm

**The dispat algorithm.** The execution model is a distributed executor of a compiled plan. It knows tasks and
precedence before dispatch; it may know exact task durations in advance or observe them at completion. Its recovery
protocol is stated separately from the failure-free makespan result. One implementation can use these six steps.

1. **Fix inputs.** Take the release locks (§13.2, §28.3), then fix history at `HEAD`, configuration, record inventory
   and receipts for the semantic plan (§17.2). If relying on identical rebuilds, also capture the task inputs,
   toolchain and environment identities required by the replay contract above.
2. **Compile the graph.** Compute §13's release plan, then create package stage tasks, the precedence edges of
   §19.2, §19.2a and §28.5, and one indegree counter per task. The table and ledger of MATH.md §2.1 and §3 account for planning.
   Once an explicit graph is built, its readiness scan costs `O(Tk + Dk)` and `O(Tk)` auxiliary words beyond the
   graph. A configured-stage engine first checks that its graph is realisable. Before task effects, the first
   node creates every required node-neutral task ref and the signed event root. Interpreting nodes instead
   recompute the same plan and graph from pinned inputs; this repeats planning work, not semantic choices.
3. **Pick up ready work.** Each node indexes accepted terminal events and decrements each outgoing edge once.
   With free durable capacity, it selects a zero-indegree, policy-eligible task from the compiled descriptor
   or independently recomputed graph and proposes one exact claim to the first node. The first checks
   readiness, inputs, membership and budgets, then atomically persists that claim or a signed refusal without
   substituting another task. An admitted late node joins the same frontier without adding a task vertex.
   A deterministic priority resolves a ready-set tie; completion and join timing can still change event order.
   A comparison heap for priority adds `O(Tk log Tk)` comparisons per node; compatibility and placement
   search, input transfer, leases and membership changes add their stated costs. Work conservation under
   actual resource constraints is a policy at accepted claim boundaries. The factor in clause 2
   applies only when its one-pool premises hold; clause 3 applies to disjoint stage pools under its premises.
4. **Make effects durable.** Before admitting an irreversible external effect, check its stable identity, durable
   record path and outcome resolution mechanism as the crash-ready condition above defines. If that contract is
   absent, refuse dispatch and report the recovery-ambiguity anomaly. Persist the release records required by
   §19.1 before
   dependents that wait for an effect proceed or success is reported. A durable record write is evidence of
   itself, not a task needing another recursive record.
   External publication can precede its record; §19.4 handles that uncertain interval by identity verification.
   Failed providers block consumers under §19.3.
5. **Resume from evidence.** A later run recomputes the plan from durable records (§17.2). It reconciles an
   already-published version when §19.4 can verify identity and refuses an ambiguous outcome. Under the replay
   contract it can rebuild the same bytes, retry a settled or deduplicated request, and skip a verified existing
   effect or matching tag. Repeated task work, reconciliation, outage time and new external writes are outside
   the failure-free bound.
6. **Join a moved branch.** When unrelated commits arrive after the planned `HEAD`, retain the release record on
   its original commit and join the arrived history under §19.1 and §27.7.

The readiness mechanism is linear in the explicit graph size, provided its task and edge counts include every
pass-through vertex and edge. Total executor overhead is not generally linear: priority, placement, transfer,
compatibility checks, durable writes and graph preparation have separate costs. The failure-free one-pool theorem
proves a matching constant-factor task-makespan bound without knowing durations. The distributed resource model
has additional node, stage, recording and owner constraints. Clause 1 supplies lower bounds for it, but no
constant-factor upper bound or universal minimum auxiliary memory follows from those bounds.

A task discovered during execution is absent from the fixed compiled graph and needs a newly defined plan before
these bounds apply to it. A configured stage whose effect is not declared irreversible stays outside `R`. If it
precedes the package record and the run stops before that record, a later run can repeat it. A stage after the
record is not resumed by the next release plan. An effect that cannot safely be repeated needs the publication
or post-publication recovery policy described in *Configured stages in the compiled plan* (SPEC.md §13.11).

The theorem is informative and changes no conformance obligation (§17.2). The following passages and [FINDINGS.md](./FINDINGS.md) apply its
premises to the distribution modes, build readiness and distributed placement.

## 18. Interpretation and hybrid: semantic simulation and cost

**Interpretation and hybrid: semantic simulation and cost.** Fix pinned semantic inputs `I`. Every mode
derives the same `Plan(I)` and a corresponding finite typed task graph (§28.3). Compare different modes
through a graph isomorphism that preserves logical task identities, virtual gates, edge types, placement
rules and first-node effect authority. Their policy digests, carrier OIDs, task refs and signed attempt OIDs
may differ. Pair authoritative accepted event prefixes by mapping those run-specific objects to corresponding
logical tasks, typed outcomes and effective input values. Compare matching claim/attempt ledger, membership,
budget, node-eligibility and capacity-authority state under that mapping. The projection concerns semantic
readiness and eligible logical claim or effect-stage admission, not pending peer-ref confirmation or a
physical command start.

Within one interpretation run, every node computing from the complete pinned envelope obtains identical
plan and graph digests. Induct on its exact accepted event prefix `H`: initially task identities, predecessor
counters and gate types match. Each accepted event has a signed type and exact identity. Its deterministic
update changes the same indexed counters or typed predicates on each replica; a failed attempt before a
terminal decision discharges no edge, and a raw result does not discharge a settled-outcome gate. Hence
replicas at the same `H` compute the same abstract ready set, signed outcomes and logical admission choices
for the same authority inputs. Across modes, representation-only events leave this projection unchanged;
paired typed claim, attempt, capacity, terminal, settlement, input or membership events advance corresponding
states. This stuttering simulation concerns accepted semantic events, not identical mode-specific ref or
receipt bytes.
The equal-prefix induction uses the proof pattern of
[Schneider's state-machine tutorial](https://www.cs.cornell.edu/fbs/publications/ibmFault.sm.pdf).
This use of the proof pattern does not establish consensus, replicated first-node authority or deterministic
external command outcomes without matched observations.

Hybrid gives a structural proof for its partition. Classify each executable vertex by §28.3's compiled
nonpush or interpreted effect segment, preserving its independent placement and effect authority. Keep
every task, virtual gate and typed edge, including edges crossing either way. A compiled descriptor is the
residual of pinned rules: after its gates settle, typed holes receive exact signed predecessor Result, output
and prepared-state OIDs within that run, corresponding to the same logical input values across modes.
Induct over a topological order of the paired graphs. Sources have corresponding pinned inputs; matching
predecessor outcomes and effective inputs give the next vertex the same typed gates and eligible logical
request. The actual publish, adopt or reconcile branch also needs the same external destination observation
to compare outcomes; equal graph gates alone do not supply it. Cross-partition alternations may recur on a
chain, with no global two-phase barrier. Neither segment adds unknown tasks, infers an external effect from
a command reply, or transfers first-node native publication and recording authority.

Equal pinned inputs alone do not fix task outputs, joins, transport order, failure timing, start times or a
wall-clock trace. On each failure-free fixed-graph realization with vertex weights known in advance or
hidden, the work/span lower bounds and conditional list guarantees above apply pathwise only under their
resource premises. Repeated planning, admission, transport, owner lanes, recovery and online joins are
outside the ideal `T = Lk` equality. Both modes retain durable effect evidence, late-attempt exclusion and
forward-recovery premises; deterministic interpretation alone neither settles an external effect nor makes
a retry safe.

For a specified full-replication implementation, let `Qint` count independent interpretation
initializations, including late joins and cold restarts, not only simultaneous nodes. Let instance `r` do
planner work `P_r`, graph-construction work `G_r` and apply `F_r` logical terminal events, from catch-up or
live delivery, once. Under constant-time indexed updates, its graph indexing and terminal-event work is
`O(Tk + Dk + F_r)`, charging each outgoing edge once per logical terminal. Aggregate work is the sum over
instances of `P_r + G_r + O(Tk + Dk + F_r)`; claim, refusal, retry, membership, eligibility search,
cryptography, payload, transport and recovery costs are separate. If each instance independently
materializes every explicit vertex and edge, graph records alone require `Omega(Qint(Tk + Dk))` aggregate
inspection or writing. Each retained adjacency copy occupies `Theta(Tk + Dk)` words; `a` simultaneous
independent copies occupy `Theta(a(Tk + Dk))`, apart from auxiliary readiness counters, output payloads,
the signed durable log and effect records. Hybrid avoids semantic replanning for compiled pickup but still
indexes its graph and evaluates first-only effects as their gates settle. Shared caches, succinct
representations and replay strategies change these accounts; no universal fastest mode or joint
auxiliary-memory minimum follows.

## 19. Complexity scope: P versus NP

**Complexity scope: P versus NP.** Let `m` be the input bit length of a decision instance, distinct from
the task and edge counts `Tk` and `Dk`. `P` contains decision languages solvable in deterministic time
polynomial in `m`; `NP` contains those with polynomial-length certificates checkable in polynomial time.
`P` is contained in `NP`, and whether that inclusion is strict remains open
([Cook, *The P versus NP Problem*](https://www.claymath.org/wp-content/uploads/2022/06/pvsnp.pdf)).
The dispat bounds start with a finite weighted DAG. They do not bound uniform graph construction, graph
or output bit size, per-task algorithmic cost or the number of processors. A DAG for one terminating
computation is not a uniform efficient solver; even a completed execution trace can be drawn as a DAG without
having an effective way to construct that graph before execution.

Computability follows under stronger constructive premises. Suppose one total effective constructor maps
every encoded instance to a finite explicit DAG with effective task descriptions, typed outcome rules and a
designated output map. Suppose each enabled task reached under those rules is a deterministic computable
program that halts with finite output on its admitted inputs; input transfer, skip/outcome propagation and
output extraction are computable and terminate on reached finite data; and the extracted finite answer is
correct for every encoded instance.
In the pure no-crash model, evaluating enabled tasks in topological order terminates and computes that
answer by induction over the finite DAG.
This gives an algorithm, not a polynomial-time bound or a unique implementation. A one-vertex graph
labelled `decide Halting` lacks that vertex implementation: the Halting Problem is undecidable
([Cook, §2](https://www.claymath.org/wp-content/uploads/2022/06/pvsnp.pdf)). A unique yes/no truth value
or earliest-start vector alone does not supply uniform effective graph construction and executable tasks.
No uniform total implementation with those premises can decide every decision problem.

A fixed graph can have known vertices and edges but unknown task durations or outcomes; the bounds use their
realized values. Under the ideal earliest-start premises above, immediate dispatch attains `Lk` for every
realized duration vector without knowing future task times. That ideal optimum exists for the realized graph
regardless of advance knowledge. Typed outcome gates use accepted evidence when they settle, rather than
forecasts of every future outcome. Full advance knowledge does not make clause 2's finite-resource list bound
exact, and gathering information has its own cost, so profiling is neither universally required nor beneficial.
Discovering new vertices or edges during execution instead leaves that fixed-graph premise
and needs a newly pinned plan before the bounds apply. A discovery or profiling run contributes its own
work and elapsed time. Drawing a finite DAG from its completed trace afterward gives no uniform advance
construction or polynomial cost. Reusing an exact pinned plan requires matching its complete planning inputs;
reusing a task output or effect as authority also requires matching semantic inputs, valid provenance and
relevant observations. A learned method may generalize with separate validation.
If two admitted cases have identical available inputs and observations before a decision, yet require
disjoint correct next actions or outputs, a deterministic procedure correct on both must obtain a
distinguishing observation; otherwise it makes the same choice.
At least one execution run follows only when execution is the sole way to obtain that observation.
No universal one-run or `P` versus `NP` claim follows.

## 20. Discovery and acquisition requirement, including compiled plans

**Discovery and acquisition requirement, including compiled plans.** Separate semantic discovery or
construction of a plan from acquisition of an already constructed representation. A compiler can perform
semantic discovery earlier and preserve its result in code, a graph, an index or a signed descriptor.
Before using that result, an executor needs sufficient information for the decision it is making,
including whatever identity, completeness and authority checks its contract requires. That information
can already be present in trusted initial state or be acquired incrementally; compilation does not make
every consumer repeat semantic discovery. The fixed-graph scheduling bounds condition on the graph and
required inputs being available. They do not account for acquiring them merely by bounding task work.

The information requirement has a direct indistinguishability proof. Fix an exact deterministic procedure,
its initial state, allowed observations and a decision that must be correct for every admitted input.
Suppose two inputs remain consistent with everything it has observed but require disjoint correct
decisions. Any committed decision made before distinguishing information is obtained is identical on
both inputs, so it cannot be correct on both. A procedure that must eventually decide must therefore
obtain enough information to exclude such ambiguity before committing that decision. This applies to a
compiled representation just as to an uncompiled input; a trusted cached summary changes the available
initial information. Waiting or refusing is not a solution to a contract that also requires completion.
The result concerns required information, not a requirement to execute a task to learn it or to inspect
every part of a file before any task can start.

Fresh necessary information acquisition has nonzero time under a positive-latency model. If the ambiguity
just described remains in the initial state, at least one distinguishing acquisition step is required.
If every such step has latency at least `delta > 0` and is initiated no earlier than the start of the
measured discovery interval, acquisition cannot complete sooner than `delta` after that interval starts.
Parallel acquisition does not remove this lower bound. Better representations, indexes, reuse and
parallelism can reduce discovery cost within the declared resource and access model; they do not make
a required positive-latency step instantaneous. Additional discovery in a later invocation can be zero
when sufficient trusted information is already available: its earlier acquisition remains in the
end-to-end account. Zero-overhead discovery in an ideal scheduling model is an abstraction, not a
physical zero-time measurement. No positive universal latency constant or attained minimum over all
possible machines follows without further model restrictions.

## 21. Two-phase task-time corollary

**Two-phase task-time corollary.** Let a task's measured interval start before its required fresh
acquisition, and require all that acquisition to finish before execution begins. Let the finite nonempty
required acquisition activities finish at actual times `d_i` measured from that origin, with none started
before it. Their join time is `D = max_i d_i`, including any dependencies and contention. Define `E` as the
elapsed interval from that join to task completion, including dispatch wait and execution.
Then completion time is exactly `T = D + E = max_i d_i + E`. This follows because
the join occurs when the last required activity finishes and the second phase begins at that join.
If at least one required acquisition has positive latency and execution includes positive-time work,
then `D > 0`, `E > 0` and `T > 0`. These are premises for a nontrivial fresh two-phase task, not universal
properties of cached lookups, skipped tasks or zero-duration virtual gates. Under resource contention,
the `d_i` are completion times in the joint acquisition schedule, not isolated activity durations.
The same definition covers dependent or staggered acquisition as the whole phase's makespan.
If acquisition and execution overlap instead, model their precedence and resource constraints together;
with unlimited compatible capacity and the earlier earliest-start premises, total time is the weighted
critical path of that combined DAG. Charge shared acquisition once rather than duplicating it per
consumer. Optimizing `T` can improve either phase, but the design minimizing their sum need not minimize
each separately when both use a shared resource budget. A maximum over input cases also cannot generally
be split: `max_x (D(x) + E(x)) <= max_x D(x) + max_x E(x)`, with equality requiring compatible maximizers
when those maxima exist. Thus this corollary supplies a specific timing contract, not a universal
two-positive-terms decomposition of every possible task.

## 22. Combined discovery-and-execution critical-path formula

**Combined discovery-and-execution critical-path formula.** The shorthand `T = max(D + E)` has an
exact meaning when its maximum ranges over complete dependency paths in a fixed finite timed DAG `H`.
For this notation, give each vertex `v` finite nonnegative duration `w_v = d_v + e_v`, where `d_v`
accounts for discovery/acquisition and `e_v` for the remaining modeled work, including execution and
explicitly charged overhead or wait. Each vertex is one nonpreemptive sequential stage; represent overlapping
activities by separate vertices with their actual dependencies, and represent nonzero edge delays by
explicit delay vertices. Retain every required task and shared
acquisition activity. Assume the fixed resource choices and ordering constraints are encoded so that
earliest starts are feasible, with no omitted capacity or compatibility restriction, initial release delay or other wait.
For a directed path `p`, write `D_p = sum_{v in p} d_v` and `E_p = sum_{v in p} e_v`. Then

`T(H) = max_{p in Paths(H)} (D_p + E_p)`.

Include single-vertex paths and define the value for the empty graph as zero. The proof is topological
induction: earliest completion satisfies `F_v = w_v + max({0} union {F_u : u -> v})`, so `F_v` equals
the longest weighted path ending at `v`. Maximizing over all endpoints gives the displayed formula.
Sequential work adds along a path; parallel branches combine by maximum at their join. Shared work
can occur in several path expressions without executing more than once or being charged twice on a
single path. Omitting resource constraints or delays generally leaves only a critical-path lower bound.
An unnecessarily idle schedule need not attain the earliest-start value.

The maximum is not over individual task durations: two dependent unit tasks take two units, although
their largest individual duration is one. Nor may the expression generally be replaced by
`max_p D_p + max_p E_p`, since the maximizing paths can differ. Under the earlier finite admissible
candidate and minimum-completion premises, the optimal-plan formulation remains
`T* = min_{H in H_adm} max_{p in Paths(H)} (D_p + E_p)`, where each candidate preserves all required
work and constraints. This notation does not prove that dispat's chosen plan attains that optimum,
make unknown durations available in advance, or change any execution-mode or release-authority rule.

## 23. Expected completion-time objective

**Expected completion-time objective.** Fix a finite nonempty set `Pi` of admissible strategies that
preserve the same required work, correctness obligations and resource constraints, and fix the workload
and environment probability model used to compare them. Choose a strategy `pi in Pi` before outcomes
are realized. A strategy may be a nonanticipating policy: its decisions may depend on information
already available to it, but not on future outcomes. Its outcome distribution is induced by that strategy
and the fixed probability model; distributions are not independent optimization variables.

For each strategy, the fixed probability model and that strategy induce a probability space
`(Omega_pi, F_pi, P_pi)` of complete execution histories. Each `omega in Omega_pi` is one complete possible
execution, represented by a finite timed DAG `H_pi(omega)` measured from a common origin; `F_pi` is its
sigma-algebra of events, which are sets of histories, and the map `H_pi` is measurable. Require measurable finite
nonnegative `d_v` and `e_v`, stage durations `w_v = d_v + e_v`, and the preceding combined-DAG premises.
The graph must account for all required discovery, execution, planning, transfer, coordination, initial
delays, resource ordering and waits. Its earliest starts must realize the represented execution; any
additional policy idling must be represented explicitly. Thus the preceding path formula gives the history's
modeled completion time `C_pi(omega) = T(H_pi(omega))`, not merely a lower bound obtained by omitting elapsed
time. `C_pi` is measurable and nonnegative.

Require `E[C_pi] < infinity` for every admissible strategy, where `E[.]` denotes expectation under `P_pi`.
The expected completion-time objective is

`T = min_{pi in Pi} ∫_{Omega_pi} C_pi(omega) dP_pi(omega) = min_{pi in Pi} E[C_pi]`.

`C_pi` is measured in seconds and `P_pi` is dimensionless, so the integral and `T` have units of seconds.
The probability measure may be discrete, deterministic, continuous or mixed; this form covers every case
without a density. The finite nonempty strategy set and finite expectations ensure that the minimum exists.
The strategies are compared only through their own expectations, so no joint law of different strategies'
histories is needed. The minimum remains outside the expectation: this chooses one admissible strategy before
outcomes are realized, not the best strategy separately for each realized outcome of the fixed model. Where
that model is one probability space on which every strategy's completion time is defined,
`min_{pi in Pi} E[C_pi] >= E[min_{pi in Pi} C_pi]`, and the inequality can be strict. This objective neither
asserts that dispat attains the minimum nor changes the preceding scheduling premises or any execution-mode
or release-authority rule.

For each strategy, the integral is a classical expectation. `P_pi` is a probability measure: it is real,
nonnegative and has total mass one. Disjoint sets of histories contribute additively, and no amplitudes or
interference between histories are defined, so writing the expectation as an integral over histories does not
make it a quantum path integral.
It is a stochastic minimum-completion-time objective. Choosing, among admissible alternatives, one that
minimizes a functional resembles variational principles in physics only by analogy; a connection to quantum
path integrals is conceptual, not an equivalence established by this formula.

The same objective has an equivalent summary in discovery and execution time. Fix a measurable tie-breaking
rule that selects one longest path `p_pi(omega)` in each nonempty graph. Define
`D_pi(omega) = sum_{v in p_pi(omega)} d_v` and `E_pi(omega) = sum_{v in p_pi(omega)} e_v` on that same
selected path. For the empty graph set `D_pi = E_pi = C_pi = 0`. Then `D_pi + E_pi = C_pi` for every history.
These variables are path sums, not totals over parallel work, and their two maxima are not selected
separately. Selecting the realized longest path retrospectively defines the measured variables; it gives no
future information to the policy.

Let `nu_pi` be the joint probability law of `(D_pi, E_pi)` on `[0,infinity)^2`: the image of `P_pi` under
`omega -> (D_pi(omega), E_pi(omega))`. It summarizes the histories while preserving their completion times.
Because `D_pi + E_pi = C_pi` for every history, the change of variables gives

`∬_{[0,infinity)^2} (D + E) d nu_pi(D,E) = ∫_{Omega_pi} C_pi(omega) dP_pi(omega)`.

No independence between discovery and execution is assumed. In the further special case where every joint law
admits a density `f_pi` with respect to `dD dE`, `f_pi >= 0`, `∬_{[0,infinity)^2} f_pi(D,E) dD dE = 1`, and
the same objective can be written

`T = min_{pi in Pi} ∬_{[0,infinity)^2} (D + E) f_pi(D,E) dD dE`.

With both coordinates measured in seconds, the joint density has units `seconds^-2`, so this integral also
has units of seconds. A deterministic or other law without such a density uses either of the forms above.

For a scoped input lower bound, use a fresh query model with `R` independently addressable records and no
trusted summary. If, at a base input, each record can be changed alone to an admitted input requiring a
different exact decision, every record must be queried on that base input: otherwise the unchanged
transcript also fits one of those variants. This gives `Omega(R)` record queries in that model. For example,
let `r` independent input bits specify the presence of edges `u_i -> v_i` on `2r` known vertices, with no
other edges. The complete initial ready set changes when any one bit changes. Computing that whole set
requires all `r` bit queries, although the known sources `u_i` can be admitted without those queries.
Similarly, a contract requiring a fresh full inspection of `Breq` encoded bytes charges that byte volume;
it does not follow merely from the representation having `Breq` bytes. A byte-at-a-time reader needs
`Omega(Breq)` accesses, while a reader accessing at most `w` bits per operation needs at least
`Omega(ceil(8 Breq / w))` accesses for that inspection. These are aggregate access-work or volume bounds,
not elapsed-time bounds independent of parallel readers, bandwidth or storage. Newly materializing all
vertices and edges of an explicit graph also requires `Omega(Tk + Dk)` fixed-size record writes when one
operation writes only a bounded number of records; packed or implicit representations use their own
size and access model. Decoding, validation and indexing have their own costs and may share passes.

Consequently, obtaining a compiled program does not universally require loading the whole file into
physical memory before execution. Demand paging can keep only needed information resident
([Linux memory-management concepts](https://docs.kernel.org/admin-guide/mm/concepts.html)); streaming,
validated indexes and retained state can likewise supply a required subset. Unknown incoming edges
cannot simply be treated as absent when declaring a task ready: a complete predecessor description or
other sufficient validated evidence must justify that decision. A contract demanding complete graph
validation before effects imposes a stronger barrier than admission of one independently certified task.
Charge acquisition and validation where they occur, including preprocessing, transfers and actual
initializations or restarts; reuse can amortize earlier work. When acquisition overlaps task execution,
their times cannot simply be added. An additive startup term requires a preceding nonoverlapping phase.

For dispat, the CLI `compute` command discovers package/dependency relationships and proposes or writes
configuration repairs; its printed result is not the compiled release task graph consumed by the executor.
Release planning acquires the pinned workspace inputs, computes the semantic `Plan(input)`, and compiles
the task graph. In compilation, the first node constructs the graph and task descriptors, while pickup
nodes acquire and verify the signed representation required by §28. In interpretation, nodes acquire
the pinned envelope and rederive the plan and graph, including the required digest comparisons. The
specified hybrid model retains acquisition obligations across its compiled and interpreted portions.
This is a cost and information clarification, not an implementation claim for hybrid or a relaxation of
§28's complete-plan, preflight, task-reference and authority requirements. Discovery, transport and
validation remain charged even when scheduling an already available graph is efficient.

## 24. Dynamic worker creation and distributed termination (informative)

**Dynamic worker creation and distributed termination (informative).** An authorized node can start
additional processes or request provisioned machines, and those workers can in turn create workers or
delegate work. Provisioning consumes resources and time; it does not create physical capacity without
an available provider. A machine, a semantic task and one activation of a task are different objects.
Reusing a machine or traversing a cyclic communication network need not repeat a completed semantic task.
Conversely, creating more machines supplies neither a speedup nor a termination guarantee by itself.

For nonempty work that requires an execution action, at least one compatible execution-capable node
must perform work. A bootstrap that starts workers is itself work on an admitted node or an explicitly
accounted external provisioner. One node suffices only when the task contract permits sequential execution
and that node has the required capabilities and resources; this is not a universal minimum-time claim.
There need not be an actively executing node at every instant before completion: all workers can be idle
while a queued task, a message in transit or a provisioning request can cause later work. The invariant
needed for termination reasoning is that such unfinished obligations remain accounted, not that the
instantaneous number of busy processors stays positive.

Consider a separate closed dynamic-work model, with a finite set of initial activation obligations and
no later external submissions. An obligation includes any work, message, deferred callback, retry or
provisioning action that can cause further computational activity. Its transfer between a sender,
transport and receiver preserves the same obligation; a newly generated activation is a child of the
activation that generated it. Account for every child before retiring its parent's responsibility for it,
so transfer or creation cannot temporarily erase unfinished work. This is an abstract conservation
requirement, not an assertion that a local counter or a non-atomic scan implements it.

*A sufficient finiteness condition.* Assign each initial or generated activation a nonnegative integer
rank. Each activation generates finitely many children, all of strictly smaller rank. Then the entire
activation forest is finite. By induction on rank, a rank-zero activation has no children; a rank-`k`
activation has finitely many child subtrees, each finite by the induction hypothesis, so its own subtree
is finite. A finite union over the initial roots proves the claim. In particular, if there are `r` roots,
all root ranks are at most `h` and each activation has at most `b` children, the number of activations is
at most `r * sum_{j=0}^h b^j`, with the `j=0` term equal to one, including when `b=0`. Worker creations
count among these activations; they are not an additional unbounded source of work. This is a sufficient
condition, not a claim that every terminating computation must supply these ranks or this uniform bound.

*Eventual termination and its detection.* Finiteness alone gives no progress guarantee. Additionally
require fair service and adequate compatible capacity, deadlock-free waits, and eventual delivery or
conclusive settlement of every outstanding message and provisioning request. Each activation's own
protocol must perform only finitely many internal steps and transfers and reach settlement once its
children have settled and each required communication or provisioning request has either completed or
been conclusively resolved, with failure handled by the protocol. Finitely many steps per transfer is
insufficient: one rank-zero obligation could otherwise circulate between two workers forever. Retries
and failure recovery must obey these lifecycle and finite-generation conditions; an unresolved external
effect cannot be discarded merely because its worker stopped. Parents waiting on children must not hold
all capacity needed by those children. Induction on rank now proves settlement: rank-zero activations
have no children, and each higher-rank activation has finitely many children that eventually settle,
after which its own protocol settles. Since there are finitely many activations, eventually none remains.
A terminal failure is settled work only when it cannot generate an unaccounted late effect or retry.
Termination does not establish successful results.

In this closed model, computational termination means every local work queue is empty, every worker is
passive for this computation, and no in-flight message, callback, pending creation or unresolved operation
can reactivate it or produce a late effect relevant to the declared outcome. This is a stable condition:
a next work event or such an effect would require either an outstanding
obligation or a forbidden new external submission. Independent observations of idle workers do not prove
that condition. For example, a delayed work message can arrive after every worker was observed idle.
Likewise, without a finiteness condition, each worker can create one successor and stop, producing an
infinite chain although each individual worker finishes. Loss of a node or silence is not evidence that
its outstanding work was settled; machines can remain powered on after the computation terminates.

The classical foundation is Dijkstra and Scholten, *Termination detection for diffusing computations*,
[Information Processing Letters 11(1), 1–4 (1980)](https://doi.org/10.1016/0020-0190(80)90021-6), with an
[author manuscript and correctness proof](https://www.cs.utexas.edu/~EWD/transcriptions/EWD06xx/EWD687a.html).
Their signalling scheme accounts for delegated work and detects the termination of a finite diffusing
computation; it does not prove that arbitrary recursive spawning terminates. The ranked activation proof
above supplies a separate sufficient finiteness premise for the dynamic-work model. A deployment with
dynamic membership still needs a termination detector whose accounting and failure assumptions cover it.

## 25. Polyrepository traversal bounds

With the notation of SPEC.md §13.11, input traversal is realistically `O(G + sum(Hq + Aq))` before distinct-boundary window
work, and window reachability is `O(sum((Hq + Aq) * bw(mq)) + Jo + Iw)` with one marker pass per repository,
or `O(sum(Kq * (Hq + Aq)) + Jo + Iw)` with a walk per boundary. `Jo` includes the additional owed-window boundary and
mask work; ordinary single-boundary windows do not incur it. Parsing, scope
incidences, propagation, provenance, sorting, and output retain their separate `N`, `R`, `I`, `Z`, and `Oout` costs.
This profile makes no globally linear end-to-end claim and permits no synthetic ancestry shortcut.

## 26. Linked peer topology

The fleet, its links and `Q` are those of the linked peer topology in SPEC.md §27.11.

### 26.1 Classical minimum-edge theorem (informative)

**Classical minimum-edge theorem (informative).** A finite connected simple undirected graph with
`n >= 1` vertices has at least `n - 1` edges. The minimum is attained, and equality holds exactly for trees.
This is an established graph-theory result, not a new dispat theorem; see the connected-graph and tree
results in [MIT's Mathematics for Computer Science](https://ocw.mit.edu/courses/6-042j-mathematics-for-computer-science-spring-2015/mit6_042js15_textbook.pdf).

Here is a strong-induction proof of the lower bound. For `n = 1`, zero edges suffice and fewer are impossible.
Assume the bound for every positive vertex count below `n`, and take any connected graph on `n > 1` vertices.
Delete a vertex `v` and its incident edges. Let the remaining connected components have sizes
`n_1, ..., n_k`, where `k >= 1` and `sum(n_i) = n - 1`. By the induction hypothesis their internal edges
number at least `sum(n_i - 1) = n - 1 - k`. The original graph's connectivity requires at least one edge
from `v` to each component, hence at least `k` incident edges. These edge sets are disjoint, so the original
graph has at least `(n - 1 - k) + k = n - 1` edges. Deleting an arbitrary vertex need not leave a connected
graph; accounting for all components is what makes this induction valid.

Attainability also follows by induction: start with one vertex and zero edges, then attach each new vertex
to one existing vertex by one edge. Each step preserves connectivity and acyclicity and adds one to both
the vertex and edge counts. Conversely, if a connected graph with `n - 1` edges contained a cycle, removing
one cycle edge would preserve connectivity and contradict the proved lower bound. Thus equality implies
it is a tree. Every tree with more than one vertex has a leaf: an endpoint of a longest simple path has no
additional neighbour, since that would either extend the path or create a cycle. Removing that leaf and
its one edge leaves a tree. Induction from the one-vertex tree therefore gives exactly `n - 1` edges for
every tree, completing the equality characterization.

### 26.2 Trees assembled from stars and chains (informative)

**Trees assembled from stars and chains (informative).** A star `K_(1,k)` consists of a center and
`k >= 0` leaves; `K_(1,0)` is the singleton. A chain is a simple path. These are useful tree shapes,
but not the only trees. Every finite nonempty tree can nevertheless be assembled from such pieces:
choose a root and, for each vertex with children, take the star containing that vertex and its children.
Each edge has exactly one parent endpoint, so these child-stars partition the edges. They may share
vertices; this is not a partition into disjoint vertex sets. Starting with the root, attach each
child-star at its already present center and introduce its children as fresh vertices, processing
parents before children. Connectivity and acyclicity are preserved at every step, and all vertices
and edges are eventually present. The singleton case needs no edge attachment.

Equivalently, attach one fresh leaf by one edge at a time. The leaf-removal proof above shows that
every finite tree has such a construction, and each attached `K2` is both a path and a star. Longer
chains can group maximal runs with degree-two internal vertices; their endpoints are leaves or
branching vertices when the tree has more than one vertex. Neither a choice of root nor this description
claims a unique star decomposition or reduces every tree to one star or one chain.

### 26.3 A valid transfer theorem needs closure

*A valid transfer theorem needs closure.* Let `P` be a graph property invariant under relabeling.
If `P(K1)` holds and attaching a fresh leaf to any vertex of any finite tree satisfying `P` preserves
`P`, then `P` holds for every finite tree. Induct on the vertex count: remove a leaf from a tree with
more than one vertex, apply the induction hypothesis to the smaller tree, then reattach that leaf
using the closure premise. A stronger sufficient premise is that `P(K1)` and `P(K2)` hold and `P` is
preserved by identifying one vertex of each of two otherwise disjoint trees satisfying `P`.
That one-vertex gluing preserves the tree class and includes each leaf attachment. Forests additionally
need closure under disjoint union; adding edges that close cycles is outside this tree induction.

Truth on all stars and all chains alone is insufficient. For example, the property "at most one
vertex has degree at least three" holds for every star and every path. Identify one leaf of each of
two otherwise disjoint three-leaf stars `K_(1,3)`. The resulting seven-vertex tree has two degree-three
centers, so the property fails after a one-vertex gluing even though it holds on both pieces.
The missing hypothesis is precisely closure under composition. Shared vertices can change degree,
distance, load, resource contention and failure behavior; local proofs must account for these effects.

For an example that does compose, the identity `|E| = |V| - 1` is preserved by one-vertex gluing:
edge counts add and vertex counts add minus one. Its singleton and `K2` bases therefore give the
tree edge-count result by induction. This does not transfer star hop bounds, chain scheduling bounds
or runtime correctness to other trees without their own closure proofs. In particular, the requested
`chain` topology remains a path with endpoint-only joins and branch/cycle refusal; a mathematical
decomposition grants no permission to flatten an existing branching topology or change its semantics.

### 26.4 Minimum link count of a fleet

For this fleet, substitute `n = Q` and count each two-sided peer link once. Representing each undirected
edge by two directed arcs gives `2(Q - 1)` arcs for a tree, not two independent links or two execution
prerequisites. This proves the minimum link count used in §27.9; it does not select a unique tree or
minimize hop distance, weighted latency or failure risk. Those require their own objectives and constraints.

### 26.5 Completing a linear forest

For a fixed known linear forest on `Q >= 1` identities with `k` components, each component is a path with
one free endpoint if it is a singleton and two otherwise. A complete path needs exactly `k - 1` new
undirected links, giving `(Q - k) + (k - 1) = Q - 1` total. Join a free endpoint of one component to a free
endpoint of another, then repeat. Each join reduces the component count by one without making any degree
greater than two; the result is a connected acyclic graph of maximum degree two, hence a path. This
establishes both feasibility when the necessary endpoints and checkouts are available and minimum edge
count. Missing reverse declarations change no graph edge. Every complete path with `Q` vertices has
unweighted diameter `Y = Q - 1`, including `Y = 0` for one repository. In comparison, a compatible star
has `Y = 2` for `Q >= 3`. Neither shape is intrinsically the fastest physical topology.

### 26.6 Repair-round cost

For one fixed repair round, graph traversal and degree checks take `O(Q + E_link)` work for `Q` known
identities and `E_link` known links; deterministic identity ordering may take `O(Q log Q)` comparisons.
`--write` may recompose and repeat for multiple joining edges or newly discovered identities. These
per-round bounds do not include configuration parsing, Git operations, or a linear end-to-end guarantee.

## 27. Execution readiness cost

This is the readiness cost that SPEC.md §28.7 refers to.

For an already supplied explicit graph of `n` vertices and `e` edges, one adjacency-list construction and
one logical-terminal readiness drain inspect `Theta(n + e)` required records and do `O(n + e)` work.
With one initialization on each of `q` nodes, graph indexing and that drain cost `O(q(n + e))` in aggregate.
If node `r` additionally processes `F_r` coordination events, include `O(sum_r F_r)` even without task retries:
one long task can coexist with arbitrarily many membership, claim-refusal or capacity events.
Event payloads, verification and eligibility searches carry their actual costs.
Restarts and repeated initialization use the `Qint` account in MATH.md §18; interpretation additionally repeats
semantic planning.
Semantic `Plan(input)`, sorting, Git history and record discovery, transport, publication,
retries and recovery are separate costs. These bounds neither establish a fastest implementation nor a wall-time gain.
