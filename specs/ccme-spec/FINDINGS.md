# CCME mathematical findings

This document holds further mathematical results derived about the dispat model, each with its proof, that go beyond
what the program specification in [SPEC.md](./SPEC.md) relies on: online start policies, comparisons with named
execution methods, reuse amortization, unknown graphs, parallel verification, build readiness, distributed
placement, and owner lanes with the owner-lane inapproximability theorem, which marks where the positive clauses of
the dispat theorem stop. Its text up to *Distributed execution* was moved from SPEC.md §13.11 unchanged apart from
cross-references between the documents; *Owner lanes* was added after the move, and its exact checks for small cases
are in [verify-inapproximability.wls](./verify-inapproximability.wls). The
proofs the program relies on are in [MATH.md](./MATH.md), related theory models in [THEORIES.md](./THEORIES.md),
and established results by others in [RELATED-WORK.md](./RELATED-WORK.md). A section sign (§) refers to a section of
[SPEC.md](./SPEC.md). Clauses 1 to 5 are the clauses of *The dispat theorem (bounds for a fixed task graph)* in
[MATH.md](./MATH.md). This document is informative and adds no conformance requirement (§17.1).

## Contents

- [When immediate dispatch is the only universally exact online start policy](#when-immediate-dispatch-is-the-only-universally-exact-online-start-policy)
- [Comparison with named execution methods](#comparison-with-named-execution-methods)
- [Reuse frequency and interpretation/compilation amortization](#reuse-frequency-and-interpretationcompilation-amortization)
  - [Corollary: diminishing gain from each additional reuse](#corollary-diminishing-gain-from-each-additional-reuse)
- [Unknown graph as a separate online model](#unknown-graph-as-a-separate-online-model)
- [One candidate, parallel verification (informative)](#one-candidate-parallel-verification-informative)
- [Build readiness: what a weaker relation can and cannot buy](#build-readiness-what-a-weaker-relation-can-and-cannot-buy)
- [Distributed execution: what placement can and cannot buy](#distributed-execution-what-placement-can-and-cannot-buy)
- [Owner lanes: where efficient execution stops](#owner-lanes-where-efficient-execution-stops)
  - [Common model for owner lanes](#common-model-for-owner-lanes)
  - [Without concurrent records: the serial order is exact](#without-concurrent-records-the-serial-order-is-exact)
  - [The owner-lane inapproximability theorem](#the-owner-lane-inapproximability-theorem)
  - [Chain-of-bottlenecks lower bound](#chain-of-bottlenecks-lower-bound)
  - [Boundary of efficient execution](#boundary-of-efficient-execution)
  - [Remarks on the positive side](#remarks-on-the-positive-side)
  - [Candidates for a specialised result (informative)](#candidates-for-a-specialised-result-informative)
  - [Open questions on owner lanes](#open-questions-on-owner-lanes)

## When immediate dispatch is the only universally exact online start policy

**When immediate dispatch is the only universally exact online start policy.** Strengthen the model of *Earliest starts with unlimited compatible capacity* in [MATH.md §14](./MATH.md#14-earliest-starts-with-unlimited-compatible-capacity):
before each task starts, its duration is unobserved and may independently be any finite nonnegative value,
with no upper bound, even when its realized value is zero. The deterministic dispatcher does not use future
durations. Enough compatible slots exist to start every newly ready task immediately and keep every running task
through completion. A policy is universally exact when it finishes at `Lk` for every assignment of these
durations on every finite DAG. Immediate dispatch
is universally exact by the recurrence of that model. Conversely, suppose such a policy delays task `i` from its
actual readiness `R_i` to a later start `S_i`. Let `P_i` be the greatest duration of a path ending just before
`i`, and `Q_i` the greatest duration of a path starting just after `i`. Feasibility gives `R_i >= P_i`.
Keep every other duration fixed and choose the unobserved duration of `i` to be
`M > sum_{j != i} d_j`. The policy is nonanticipating, so before it starts `i` it sees the same completions
and still starts `i` at `S_i`. The new span is `P_i + M + Q_i`: a path through `i` attains it, while any
path avoiding `i` is shorter than `M`. The policy finishes no earlier than `S_i + M + Q_i`, which is
strictly greater than the span. This contradicts universal exactness. Thus every universally exact
nonanticipating policy has the same earliest-start vector `E`. The claim concerns starts, not a unique
algorithm, node assignment, durable protocol or makespan-optimal schedule on one duration assignment.
It also does not force immediate dispatch of a task whose zero duration is known in advance, or apply when
durations have known bounds that permit harmless delay.

Even under unlimited capacity, asymptotic optimality does not force this exact start policy. An online policy
can compute `E_i` when the last predecessor finishes and start task `i` at `2E_i`. Inductively its
predecessors finish by `2E_i`, so those starts are feasible without knowing `d_i` in advance. It finishes
by `max_i(2E_i + d_i) <= 2Lk`, yet delays tasks with `E_i > 0`. This is another counterexample to a
unique algorithm attaining the minimum asymptotic order.

## Comparison with named execution methods

**Comparison with named execution methods.** Under clause 2's identical-slot, zero-overhead model, a
completion-counter list scheduler processes each of `n = Tk` vertices and `e = Dk` edges once, using
`O(n + e)` graph work and `O(n)` auxiliary words beyond its explicit adjacency input. A method that
rescans all `n` vertices and `e` edges after each of `n` completions spends `Theta(n(n + e))` work by its
definition. On a chain with `e = n - 1`, this is `Theta(n²)` against `Theta(n)` event-counter work.
Actual sorted ready batches, placement and transport add their separately stated costs.

With `n = s` independent unit-duration tasks and `s` interchangeable slots, sequential execution takes
`s` units of task time; immediate list dispatch takes 1. The separation grows only when `s` grows.
A level-barrier method can be worse even with a linear-size graph. For `k >= 2`, take `s = k`, a chain
`z_1 -> ... -> z_k` of unit-duration tasks, and one duration-`k` leaf `b_i` after each `z_i`.
This graph has `n = 2k`, `e = 2k - 1`, and span `Lk = 2k`. Immediate dispatch starts `b_i` at time `i`;
at most `k` tasks overlap, and the final `b_k` finishes at `2k`, exactly the span. Barriers by edge depth
take 1 for the first level, `k` for each of the next `k - 1` levels, and `k` for the last leaf level:
`T_barrier = 1 + (k - 1)k + k = k² + 1`. Their task-time ratio is `Theta(k)` on this family.

A static nonstealing assignment fixed before durations are known also has an unbounded worst-case gap.
Take `s >= 2` and `n = s²` independent tasks on `s` one-slot nodes. Some node receives at least `s` tasks.
Give `s` of its tasks duration 1 and every other task duration `epsilon = 1/s³`. Its completion time
is at least `s`. A dynamic work-conserving list has `Wk < s + 1/s`, `Lk = 1`, and by clause 2 finishes
before `2 + 1/s²`. This says nothing against static placement that knows durations or permits stealing.

For every finite DAG and duration vector satisfying clause 2, the same bound holds pathwise against the
optimal offline makespan `Topt`: `T_list <= (2 - 1/s) Topt`. For fixed `s`, taking expectations under any
workload distribution with finite `E[Topt]` gives
`E[T_list] <= (2 - 1/s) E[Topt]`. This is distribution-free constant-factor control, not a claim of
strict expected superiority. Other work-conserving list schedulers share it; the examples prove
separations from the named rescanning, sequential, barrier and nonstealing methods under their premises.

The graph input and scheduler state have distinct space accounts. A retained explicit adjacency-list task graph
occupies `Theta(Tk + Dk)` words under that representation. Indegree counters, a ready queue and in-flight leases
use `O(Tk + Wn)` auxiliary words, apart from compatibility and output-set metadata whose sizes depend on their
inputs. Retaining both the explicit graph and a `Wn`-entry node directory gives
`Theta(Tk + Dk + Wn)` resident words for those chosen structures and conventional bookkeeping. This matches
their required representation size; it supplies no universal auxiliary-memory lower bound.
Each edge can be processed once, for `O(Tk + Dk)` readiness work. If every explicit task and edge must be
inspected, this scan matches the `Omega(Tk + Dk)` input-reading lower bound for that phase. No universal
`Omega(Tk)` auxiliary-word bound or minimum-memory executor follows: a different input representation, streaming,
recomputation or succinct bookkeeping changes the space model. Deterministic ready priority can cost
`O(Tk log Tk)` comparisons with a heap, and the placement scan in the table of MATH.md §2.1 costs `O(Tk · Wn)`; neither is included
in the linear readiness claim. Durable records and task payloads are accounted for separately. Multiple executors
can attain the same asymptotic task-time bound while using different state and different schedules.

If a configured-stage compiler materializes every producing ancestor's identity in each task descriptor,
a chain of `k` producing stages writes `Theta(k²)` such identities even though its graph has `O(k)` edges.
Validation and transfer of admitted output sets also cost at least the entries and bytes actually processed.
Those costs are outside the failure-free task-duration and linear readiness bounds above.

The task compiler and scheduler are separate algorithms. Given a materialized provider graph with `P`
packages and `E` edges, and a required materialized compiled graph with `Tk` vertices and `Dk` edges,
retaining both costs `Theta(P + E + Tk + Dk)` words under those explicit representations. Writing the
compiled graph takes `Omega(Tk + Dk)` time. If the compiler also validates every supplied provider edge,
reading them adds `Omega(P + E)` in the worst case. A linear adjacency construction attains their sum when
input order and stage relations are already indexed. A fixed-stage compiler that sorts changed names and
reached relay lists, as the dated implementation in DESIGN-HISTORY.md does, has the following upper account.
Let `Pr` count releasing packages. With expected constant-time map access and constant-time policy calls,
construction costs `O(P + E + Tk + Dk + Pr log(Pr + 1))`. Sorting newly ready batches in a relay graph
can add `O(Tk log(Tk + 1))` comparisons to incremental readiness. The linear readiness entry of the table of MATH.md §2.1 is
an achievable implementation bound, not an exact cost of that sorting path. The represented graph
lower bound counts input and output structures. It does not establish minimum auxiliary bookkeeping memory,
nor does it cover configured-stage constraint validation, placement or recovery.

There is one restricted auxiliary-space lower bound. Take `n` independent sources `a_i`, one independent
gate `g`, and targets `b_i` with edges `a_i -> b_i` and `g -> b_i`. Start the sources and gate at time zero
with unlimited slots. Give `g` duration 1 and independently give each `a_i` duration `1/2` or 2 as a runtime
outcome. The same immutable input graph is used for every choice, and durations are learned only from the
one-pass completion events. No target
is ready before `g` finishes. Immediately after it finishes, `b_i` is ready exactly when `a_i` was short.
All `2^n` ready subsets occur. Assume the supplied graph is read-only and the scheduler reads each completion
only once, keeps no accessible event log or external status oracle, and must answer readiness at the gate
event. Count every mutable completion annotation or overlay as auxiliary scheduler state, even if stored in
borrowed graph fields; immutable input and write-only output are excluded. Distinguishable state for all
subsets then needs at least `n` auxiliary bits. An `n`-bit completion bitmap and one gate bit attain
`O(n)` bits with `O(n)` total update and enumeration work on this family. For word size `w`, the
lower bound is `Omega(n / w)` words, not `Omega(n)` words. Replaying durable evidence, querying nodes,
changing the output timing or changing the graph representation changes this model. The result proves no
universal auxiliary-word minimum for the full executor or planner.

For example, on a fixed explicit graph with distinct task names, one executor can select the least ready name
with a binary heap and another with a balanced search tree. Both implement the same name priority, use `O(Tk)`
auxiliary words beyond the graph, spend `O(Tk log Tk + Dk)` on readiness and priority, and are work-conserving
under clause 2's model. Both therefore attain its asymptotically optimal task makespan. They are different
algorithms even when they choose the same tasks. If the policy permits either ready task, FIFO and LIFO queues
give different work-conserving schedules with the same bounds. With two slots and independent tasks `A`, `B`,
`C` of durations 3, 2, 1 offered in that order, FIFO finishes at 3 and LIFO at 4. The heap/tree example still
applies when the ready priority is fixed. These counterexamples rule out a theorem that only one algorithm has
those asymptotic time and memory bounds.

## Reuse frequency and interpretation/compilation amortization

**Reuse frequency and interpretation/compilation amortization.** Upfront discovery and optimization can
be an investment in repeated execution. The objective is to minimize the total cost for the intended
uses and resource budget, not to maximize discovery time. Compare two correct strategies, interpreted
`I` and compiled `C`, for the same sequence of `N >= 1` requested computations, with the same correctness,
observable effects, allowed initial information and cost units. This is a general strategy comparison;
the names alone do not imply particular costs or override CCME's mode requirements.

In a sequential elapsed-time account with preparation preceding the measured uses and no uncharged
overlap, let `C_I` and `C_C` be the initial preparation costs. Let `R_{I,j}` and `R_{C,j}` be the remaining
cost of use `j`, including required acquisition, validity checks, binding, execution and other work in
scope. Charge profiling, search, compilation, loading, transport, recovery, invalidation and recompilation
where they occur, without omission or double counting. A reused immutable artifact must remain valid;
any changed input or environment that defeats reuse adds its required fresh preparation cost.
Then, by partitioning each strategy's work into preparation and its sequential uses,

`T_I(N) = C_I + sum_j R_{I,j}` and `T_C(N) = C_C + sum_j R_{C,j}`.

Subtracting proves that compilation has strictly lower total time exactly when
`sum_j (R_{I,j} - R_{C,j}) > C_C - C_I`; equality gives a tie. For constant per-use costs `r_I > r_C`
and extra preparation `DeltaC = C_C - C_I >= 0`, the condition is
`N > DeltaC / (r_I - r_C)`. The least winning positive integer reuse count is
`floor(DeltaC / (r_I - r_C)) + 1`. Counts with `N < DeltaC / (r_I - r_C)` favor interpretation;
equality ties; counts above that threshold favor compilation. If `r_I <= r_C` with
`DeltaC >= 0`, compilation never wins strictly. Even a single use can favor compilation when its
execution saving exceeds its extra preparation. Thus rarity or frequency alone does not establish
which strategy is best. For fixed valid preparation and constant per-use cost, the average is
`C/N + r`, approaching `r` as `N` grows; repeated invalidation prevents amortizing one setup forever.

### Corollary: diminishing gain from each additional reuse

**Corollary: diminishing gain from each additional reuse.** Let a fixed finite preparation cost
`C > 0` be paid once for the same compiled artifact, which remains valid for every counted use.
Let every use have the same finite recurring cost `r >= 0`, including all required acquisition,
checks, binding and execution, in the sequential nonoverlapping account above. For integer `N >= 1`,
the average cost of the first `N` uses is `A_N = (C + N r)/N = C/N + r`. Therefore

`Delta_N = A_N - A_{N+1} = C(1/N - 1/(N+1)) = C/[N(N+1)] > 0`.

This proves that each additional reuse strictly lowers the average. Moreover,
`Delta_{N+1}/Delta_N = N/(N+2) < 1`, so these gains strictly decrease. They approach zero:
for any `epsilon > 0`, an integer `N > sqrt(C/epsilon)` gives
`0 < Delta_N < C/N^2 < epsilon`. Thus `Delta_N -> 0` and `A_N -> r`, while the gain stays
positive for every finite `N` under these premises. If `C = 0`, all these gains are zero instead.
The total preparation cost remains `C` and the next use still costs `r`; the decrease is in the
historical average, not in the time already spent compiling or in the latency of the next invocation.
This arithmetic does not guarantee improvement from a new optimization attempt: an unsuccessful
attempt can yield zero execution-time saving while adding preparation cost. Fresh preparation,
invalidation or varying recurring costs require the general cost sum above. The positive gap is an
exact model quantity; a measurement with finite resolution need not distinguish it. This result
neither permits replaying prior release authority nor introduces runtime caching or optimization.

For the particular compiled strategy, split constant recurring cost into execution `E` and all remaining
per-use cost `L`, including required loading/acquisition, validation, binding and dispatch, with sequential
nonoverlapping accounting. Its average over `N`
uses is `A_C(N) = C_C/N + L + E`. With fixed finite preparation, valid reuse and `E > 0`,
`A_C(N)/E = 1 + L/E + C_C/(N E)` tends to `1 + L/E`. Thus execution dominates the recurring total
when both `L/E` and `C_C/(N E)` are small. For any `epsilon > 0`, the conditions
`L <= epsilon E/2` and `N >= 2 C_C/(epsilon E)` imply `A_C(N) <= (1 + epsilon) E`.
This is a conditional approximation to execution time, not a universal maximum-execution-time law.
Fixed nonnegligible `L` remains in the limit. Compilation can move work dependent on static inputs
into preparation, while dynamic inputs, required checks and residual commands remain at runtime.
Loading need not read the entire binary into RAM, and compilation alone proves neither minimal loading
cost nor minimal residual execution time. The cost of an ahead-of-time binary belongs to its producer
even if a consumer's timing interval starts afterward.

For example, in illustrative time units let `C_I = 0`, `C_C = 12`, `r_I = 5` and `r_C = 2`.
The strategies tie at four uses; compilation wins from five uses onward. Zero `C_I` means no separately
charged initial phase, not zero discovery: its per-use discovery is included in `r_I`. These are model
numbers, not measurements. For changing inputs use the actual per-use sum. A statistical average needs
a specified workload and finite expectations; do not replace an expected variable-length sum by a
product of averages without the assumptions that justify it. For overlapping preparation, concurrent
requests or throughput objectives, compare the combined precedence/resource schedules rather than
treating this sequential sum as their wall-clock makespan. Retained code/index storage and other resource
costs remain part of feasibility even when time is the objective.

The practical improvement rule is to measure and compare the complete discovery-and-execution account
for the same task, correctness contract and resource budget. Report initial preparation, per-use costs,
reuse count and cache state, including the acquisition and validation needed to make a retained result
usable. In the barrier model this is discovery plus post-join execution time; with overlap, measure
the actual combined interval. Charge measurement or optimization work to the deployment account when
it is required to choose or prepare that deployment. Repeat measurements and disclose variability.
A lower measured total identifies an improvement among the tested candidates under those conditions,
not a proof of global optimality or of a benefit on every untested workload. Years of operational use
are empirical evidence, not by themselves a mathematical proof: a proved claim still needs explicit
premises and a valid derivation, and its application needs those premises to hold for the implementation.

A practical adaptive policy may initially interpret or profile and compile repeatedly used portions
when estimated future savings justify the additional preparation. Existing
[HotSpot tiered compilation](https://docs.oracle.com/en/java/javase/24/vm/java-hotspot-virtual-machine-performance-enhancements.html)
illustrates profiling and compilation together; it does not establish this comparison for every workload
or implement an adaptive policy in dispat. More search need not find a better schedule. Finding a DAG or
compiling descriptors does not by itself solve the minimum-critical-path optimization of [MATH.md §7](./MATH.md#7-undirected-graph-extension-an-order-attaining-minimum-completion-time): preserve all
required tasks and constraints, and count any optimizer's cost. Exact finite-resource optimality still
needs its separate premises; a fixed compiled schedule may cease to be optimal when durations or resources
change. Compilation need not preserve the same low-level algorithm, only the required semantics.

For CCME, interpreting peers still acquire pinned inputs and rederive the semantic plan and graph;
compiled peers still acquire and verify their signed representation. Reusable code, templates or indexes
can reduce repeated work, but a previous release's plan, claims or signed graph cannot simply authorize a
new invocation. Revalidate the relevant inputs and run identity, derive the current residual plan from
durable records, and obey the current authority and effect-recovery rules. A successful publication can
change precisely the records and heads on which planning depends. This corollary neither allows replay
of an irreversible effect nor claims a new runtime cache, optimizer or automatic mode-selection feature.

## Unknown graph as a separate online model

**Unknown graph as a separate online model.** Suppose roots `A`, `B` and `C` are known at time zero, each
takes one unit on either of two nonpreemptive slots, and one unit task `D` depends on exactly one root.
The identity of `D` and its parent is revealed only when that parent finishes. These are three fixed
DAG instances, not a graph changed by the adversary during execution. Before time 1 no root can finish,
so any deterministic online policy behaves identically on them. At most two roots start before time 1;
choose the fixed instance whose parent starts at or after 1. That parent ends no earlier than 2 and `D`
ends no earlier than 3. An offline scheduler starts that parent and another root at zero, then `D` and
the remaining root at 1, finishing at 2. Thus hidden graph structure can defeat universal exactness
with finite slots, without proving that every algorithm must discover its whole graph first.

For a different class, take a finite rooted forest whose complete root set is known. Each child's sole
prerequisite is its parent, and each complete child list is revealed immediately when that parent finishes.
With unlimited compatible slots and zero dispatch and discovery overhead, start each ready root or child
immediately.
Induction gives each node's start as the sum of its ancestors' nonnegative durations, so task makespan
equals the realized weighted root-to-leaf span even though the forest was unknown initially. Resolve
zero-duration child cascades immediately. Safe admission needs every incoming dependency known for the
task. Declaring completion needs every discovered task terminal with its full child list disclosed. This is an
informative online-discovery model, not a mutable-graph promise for a CCME run; discovered work needs a
new pinned plan before the fixed-graph bounds of [MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph) apply.

## One candidate, parallel verification (informative)

**One candidate, parallel verification (informative).** Fix one immutable input `x` and one finite
candidate `y` for a declared correctness relation. A solver produces `y` once, taking time `S`, with
any required shared acquisition and preparation included before the verification phase. Let `k >= 1`
independent terminating verifiers receive that same identified input and candidate. Suppose their
branches begin together, have enough compatible capacity and no shared bottleneck or inter-verifier
dependency. Let `v_i >= 0` be branch `i`'s duration, including its required transfer, dispatch and checks.
If the policy waits for all results, the verification phase takes

`T_verify = max_{1 <= i <= k} v_i`.

Each branch finishes at its start plus `v_i`, so all results are available exactly when the last branch
finishes. With a final decision/aggregation stage of duration `a >= 0`, the end-to-end barrier model is
`T = S + max_i v_i + a`. If branch starts have offsets `r_i >= 0` from the verification-phase origin,
replace the maximum by `max_i(r_i + v_i)`. These are fork-join instances of `T(H) = max_p(D_p + E_p)`
under its feasible-earliest-start premises. Limited slots, shared transfer capacity, dependent checks
or overlapping solve/check stages require their actual combined graph and resource constraints.
Early rejection or another decision policy can finish before all checks; that is a different stopping
condition. Work includes the sum of all branch costs even when their elapsed time is a maximum.

Concurrency supplies no correctness guarantee. The joint acceptance predicate must be sound for the
declared relation: acceptance must imply that `y` is a correct candidate for `x`; require completeness
as well when the contract promises acceptance of every valid candidate. Different algorithms can
check different obligations, but their names or parallel execution do not prove soundness or independent
errors. A supplied SAT assignment can be verified without each checker searching for it again; an
invalid assignment does not establish unsatisfiability, and checking feasibility need not certify
optimality. The polynomial-certificate definition of `NP` concerns checking a supplied witness for a
yes-instance, not a polynomial bound on finding it or on checking every kind of claimed answer
([Cook, §1](https://www.claymath.org/wp-content/uploads/2022/06/pvsnp.pdf)).

Thus one successful solver result can serve many checks without repeating that solver as a logical
prerequisite. This is a permitted reuse pattern, not a universal requirement to solve only once, a
physical exactly-once guarantee or a claim that every checker is cheaper than solving. Reuse requires
the same inputs, result identity and validity contract; retries, lost results, changed inputs and
uncertain external effects retain their existing recovery and authority rules. An unbounded verifier
population or exponential parallel work is not free in standard polynomial bit-cost accounting.
Neither this maximum-time identity nor solve-once reuse settles `P = NP` or `P != NP`.

For a SAT formula of encoded length `m` with `k` variables, a supplied `k`-bit assignment can be checked
in `poly(m)` bit time. One explicit brute-force DAG has `2^k` verifier leaves and `2^k - 1` binary OR gates,
hence `2^(k+1) - 1` vertices and `2^(k+1) - 2` edges. Its assignment labels
take `Omega(k 2^k)` bits when each label is stored explicitly; construction and serial evaluation take at
least `Omega(2^k)` work regardless. With `2^k` ideal slots, zero overhead and parallel leaf checks, its
span can be `poly(m) + O(k)` while its graph, total work and processor demand are exponential in `k`.
Under binary-index variable names, a family mentioning each variable once has `m = Theta(k log k)`, already
making these costs superpolynomial in `m`. A single opaque `solve SAT` vertex supplies no speedup theorem;
the cost of its effective solver belongs in that vertex's duration.
These are costs of this exhaustive construction, not lower bounds for all SAT algorithms.
The span `Lk` bounds schedules of this chosen DAG, not every algorithm or graph representation for SAT.
Proving `P != NP` would require an NP language with no deterministic polynomial-time solver; this
brute-force graph does not exclude a different solver.

Conversely, suppose a uniform polynomial-time compiler emitted, for every SAT instance, a polynomial-bit-size
explicit DAG with deterministic effective task algorithms of uniformly polynomial bit cost, no oracle or
uncharged external service, polynomial-size intermediate values and a yes/no result readable in polynomial
time that correctly decides satisfiability for every input. Serial topological simulation would then decide
SAT in polynomial time.
Since SAT is NP-complete, that conditional construction would imply `P = NP`; the dispat theorem does not
supply it. These arguments establish no strict asymptotic separation between solving and certificate checking.
A direct counterexample to a universal strict solve-versus-check gap is parity in the fresh exact
deterministic bit-query model, with no trusted cached parity or oracle. On `n` input bits, computing their
XOR and checking an untrusted proposed parity bit both take `Theta(n)` queries:
if either procedure leaves one input bit unread, flipping it reverses the correct answer or check result;
one XOR scan gives the matching upper bound. The pigeonhole slot-work bound charges one chosen DAG's work,
not all solver and checker algorithms without a separate lower-bound argument.
For one exact function output `y = f(x)`, a deterministic checker can rerun a solver of worst-case bit cost
`C(n)` and compare a proposed `y` of length `ell`, taking `O(C(n) + ell)` in the same bit-cost model. If
candidates obey a declared output bound `b(n) = O(C(n))`, this gives a checker with `V(n) = O(C(n))` and
permits equal solve and check costs. This weak asymptotic comparison is not a pointwise time inequality,
the definition of verification, or a claim about arbitrary witnesses when several outputs are valid.
Saga recovery concerns crashes and non-atomic external effects, not pure decision computation; a local
verifier with no such effects needs no saga. Recovery is not a unique protocol or a P-versus-NP lower bound:
arbitrarily many failures can add unbounded time, while bounded or absent recovery overhead need not change
an asymptotic class.

## Build readiness: what a weaker relation can and cannot buy

**Build readiness: what a weaker relation can and cannot buy.** Let `b_i` and `p_i` be the build and publication
durations of package `i`. First suppose only those tasks take positive time, every ready task starts immediately
because slots are unlimited, and no transfer or other capacity binds. Task makespan then equals the longest path
of the graph of §19.2a. A weaker relation never lengthens the best makespan, since it removes constraints.
On a
chain of `n` packages, each consuming the one before it, under one relation throughout: `publish` gives
`sum(b_i + p_i)`; `build` gives the greatest over `k` of `b_1 + … + b_k + p_k + … + p_n`; `none` gives the greatest
over `k` of `b_k + p_k + … + p_n`. With equal durations these are `n · (b + p)`, `max(n · b + p, b + n · p)` and
`b + n · p`: `build` saves `(n - 1) · min(b, p)` over `publish`, and `none` saves a further
`max(0, (n - 1) · (b - p))`, only where builds outlast publications. For one provider `0` and consumers `i`,
the three are
`b_0 + p_0 + max(b_i + p_i)`, `b_0 + max(max(b_i, p_0) + p_i)` and `max(max(b_i, b_0 + p_0) + p_i)`. For providers `i`
of one consumer `c` they are `max(b_i + p_i) + b_c + p_c`, `max(max(b_i) + b_c, max(b_i + p_i)) + p_c` and
`max(b_c, max(b_i + p_i)) + p_c`. Where one owner's publications are serialized whole (§27.2, or §28.6 without
overlap) in the order `1 … n`, every relation gives the greatest over `k` of `e_k + p_k + … + p_n`, with `e_k` the
instant the build of `k` ends: the floor is `sum(p_i)` whatever the relation, and a weaker relation only lowers the
`e_k`. Where §28.6 lets the commands overlap, with records `r_i`, no preparing write, every publication ready at
once, a publish budget of at least `n` and, where record units reserve recording capacity, at least `n` recording
capacities, the owner's publications and records end at `max(p_i) + sum(r_i)`, since every record excludes every
command of the owner. A smaller budget or recording capacity can only lengthen this: with a recording capacity of
1 no two record units overlap and the owner's whole `sum(p_i + r_i)` is serial, and with commands of 2, records of
1 and three publications, a budget of 2 ends at 7, above the owner term 6 (vector 19c). With preparing writes the
lane of *Records and capacity* (SPEC.md §13.11) runs their publications one at a time, as the term `O'` of clause 1 states. §28.6's
order lengthens some schedules further: no new span begins while a revalidation waits, so where a publication takes
its slot before its span begins, a slot freed by an ended command is not refilled until every span that
overlapped it has ended. That refilling is what the order removes; `O` and `O'` remain lower bounds, and with equal
commands the `sum(p_i) / m_p` term is still attained (four unit commands with unit records at a budget of 2 end at
6 = `O`). Commands of 1, 2 and 1, records of 1 and a budget of 2 end at 6 under the slot-first discipline, whether
the slot is held until the command ends or until the record ends, against `O` = 5. Under the slot-last discipline
a publication can hold its span while it waits for a slot, overlaps the commands that end meanwhile and starts when a
slot frees, so 5 is reachable there; where the third becomes ready only when the first command ends, as in vector
19e, both disciplines end at 6.

These durations assume that a consumer's version frame is speculative where §19.2a lets it be. A frame that waits
for its provider's record puts that consumer under `publish` for this computation, whatever its declared relation.
One provider and one consumer then differ by `min(b_1, p_0)` where the edge is declared `build`, by
`min(b_1, b_0 + p_0)` where it is declared `none`, and not at all under `publish`, where the frame waits either way.
Where an implementation rebuilds consumers (§19.2a), let `R` be the rebuilt consumers, each rebuild following that
consumer's first build and the settled outcome of its provider: the task work grows by `sum over R of b_c`, and the
longest chain grows by at most the greatest sum of `b_c` over the members of `R` on one path of the package graph,
since §19.2a rebuilds the consumers of a rebuilt consumer too. A run with a rebuild can end later than one that
waited: under `build`, a provider of `(b, p) = (1, 1)` that fails, and a consumer of `(2, 1)` with a cause of its
own, end at 6 rebuilt and at 5 waiting. Without a failure no rebuild runs and the bounds above hold unchanged. These
are unlimited-slot results. Under budgets, as for the relations below, a speculative frame never lengthens the best
schedule but can lengthen one that starts ready tasks greedily: three packages, `1 → 0` under `build`, builds of 1,
publications of 1, 1 and 2, one build slot and two publication slots, end at 4 waiting and at 5 speculative when
ready tasks start in package order, because `1`'s early build takes the slot `2`'s build would have had.

Under budgets of `m_b` build slots and `m_p` publication slots, write `Wb = sum(b_i)`, `Wp = sum(p_i)` and `Lk` for the
longest path. By the dispat theorem, applied per stage, no schedule beats `max(Lk, Wb / m_b, Wp / m_p)`. Where builds
and publications are the only tasks that take time, the two budgets are the only capacities that bind, no owner lane
binds and records take no time of their own, a placement that never idles a slot of a stage while a task of that stage
is ready and that completes every ready zero-duration task or relay and its resulting zero-time closure immediately
finishes within `Lk + Wb / m_b + Wp / m_p`. Trace the latest-finishing predecessor chain backward from
the last task. Whenever no task of that chain runs, its next task is ready and its stage pool is full. Chain time
is at most `Lk`, and the full-pool intervals are charged to their respective pool loads. This is clause 3's
two-budget case, within three
times the best possible, and it is not claimed tight for this shape of graph. The unlimited-slot result
does not carry over: under budgets a weaker relation can lengthen such a schedule, although never the best one. With two
build slots and one publication slot, packages `(b, p) = (2, 3)`, `(1, 2)` consuming the first, and an unrelated
`(8, 3)` finish at 11 under `build` and at 12 under `none` when ready tasks start in package order, the consumer's
before the unrelated one, because the consumer's early build takes the slot the long build would have had. This is
Graham's scheduling anomaly, and it is why §19.2a promises a happens-before relation and no duration.

## Distributed execution: what placement can and cannot buy

**Distributed execution: what placement can and cannot buy.** First fix each task's duration across its eligible
nodes. Let `Wslot` be the work of slot-taking command tasks, `Lk` the longest precedence-chain duration, and `n`
the summed node capacity. Every such task takes a node slot
(§28.2, §28.5), so `max(Lk, Wslot / n)` is a lower bound. If every positive-duration slot task takes exactly one
run-wide stage budget, the aggregate divisor can be tightened to `s = min(n, sum(m_j))`; each stage also gives
`W_j / m_j`. The recording capacity reserves entire record units under the protocol of *Records and capacity* (SPEC.md §13.11), giving
`Wunit / m_rec`, and each owner lane gives its own term `O` of clause 1, `sum(x_i + p_i + r_i)` where its
publications are serialized whole. The maximum of these terms is a valid lower bound. A set of tasks confined by compatibility to a subset of nodes can strengthen it further. These resource
loads can dominate even when the aggregate slot term reaches the chain duration. If duration depends on the assigned
node, these occupancy bounds apply to an observed schedule's realized durations, but fixed `Wslot` and `Lk` no
longer lower-bound every alternative placement without a speed model.

On clause 2's whole one-pool premise, where slots are interchangeable, transfers and scheduling cost nothing,
every positive-duration task draws on the same `s` slots and no other capacity binds, a work-conserving placement
finishes within `Wk / s + (1 - 1/s) Lk`. Distributed runs need not satisfy that premise: nodes differ in platform
and speed, budgets and owner lanes bind, and transfers delay consumers. Clause 3 covers only disjoint stage pools
without those further constraints. For the full distributed resource model this section claims lower bounds but no
matching upper factor; §28.7 measures actual time. On a fixed chain no extra node reduces span. Under the one-pool
premise with `Lk > 0`, `s = Wk / Lk` marks only the point where the aggregate work lower bound ceases to dominate. Packing can
leave task makespan above `Lk`: four independent tasks of durations 10, 7, 7 and 6 on three slots can end at 13,
although `Lk = 10`. More slots can shorten such a schedule even above that threshold.
Clause 4 gives a separate sufficient saturation condition using poset width, and a placement-dependent transport
span bound. Mandatory setup or transport can make an enlarged run slower after compute time stops falling;
optional idle capacity alone cannot worsen the optimal run.

## Owner lanes: where efficient execution stops

**Owner lanes: where efficient execution stops.** The dispat theorem proves constant factors in two regimes: one pool of interchangeable slots (clause 2), and a fixed number `q` of disjoint stage pools (clause 3). Its clause 1 lower bound `Bcap` also covers owner lanes and a separate recording capacity, but clause 3 says: "No factor against it follows here.". The owner-lane inapproximability theorem below is stated alongside the theorem's positive clauses. It shows that, under the model stated next, this gap cannot be closed in general, and it locates the line in several regimes: against `Bcap`, for polynomial-time computation, for online execution with hidden durations, and for the lane disciplines the specification names. Other regimes remain open, as listed at the end.

Throughout I1–I4, the comparator permits simultaneous records of different owners under §19.3 (M1). A particular instance or discipline may still force serial execution. *Without concurrent records* below compares schedules under a separate global serial constraint. See `verify-inapproximability.wls` for the original finite checks.

### Common model for owner lanes

**Common model for owner lanes.** Every result of the theorem below assumes M1 and M2. Neither is required by [SPEC.md](./SPEC.md); both are permitted by it.

- **M1: records of different owners may run concurrently.** For the publishing sequence of §19.2, §19.3 makes publishing strictly one at a time the normative reading and permits an implementation to publish concurrently if it preserves the same happens-before relation. §27.7 makes the combined publish sequence of a polyrepository run the dependency-first sequence of §19.2 across all repositories, and §27.2 lets packages with different owners retain their normal publication concurrency.
  - Under the one-at-a-time reading, all publications and records run in one total order. That case is settled exactly below.
  - This permission defines the feasible schedules for the comparator, even if none can exploit it on a given instance.
  - §28.6 keeps every write that belongs to publication and every record transaction serial. This is read per owner, as the sentence that opens the rule says: "Within one owner, including a single-history monorepo, it serializes publication and recording".
  - That publication and its hooks run on the orchestrator (§28.6) places them on one node but does not by itself serialise records.
- **M2: records have a capacity of their own.** *Records and capacity* (§13.11) opens conditionally: "Where an implementation gives records a capacity of their own and serializes one owner's records and the writes that prepare its publications". M2 assumes such an implementation, with recording capacity `m_rec`.
- **Readiness rule for a record-only unit.** *Records and capacity* (§13.11) puts recording capacity before the owner lanes under *slot last*. A record-only unit has no publication task to specify the timing under *slot first*. Here each positive record requests one recording token when its predecessors finish. It may have to wait. It requests its owner lane on grant and holds the token from grant through completion, including any wait for that lane. When every antichain of positive records fits, grant at readiness. In the remaining cases, a free schedule may choose which requests to admit and when, subject to that limit. These are assumptions of the scheduling model.

*Tasks.* The task graph is the effective prerequisite graph of the dispat theorem, a finite DAG with nonnegative durations `d_i`. Every positive-duration task is a record task `rec_p` of a *record-only unit*: one with no publication, so that `x_p = p_p = 0` and `r_p = d_{rec_p}` in the notation of *Records and capacity*. The record holds its owner's lane exclusively for its whole duration (clause 1, §28.6). A zero-duration record closes immediately without a token or lane. The positive records in the constructions take 1 or `ε`. Every other task (`version`, `build`, `test`, configured stages, joins) has duration zero and closes immediately, under the zero-duration convention of clauses 2 and 3. The slot, stage and node capacities are any positive integers, and they never bind because every slot task has duration zero. Tasks are nonpreemptive.

*Precedence across owners.* This follows *Cross-package edges* (§13.11). Where a consumer `C` reaches a provider `P` in the graph of `publish.orderKinds`, `rec_P` precedes `C`'s publish: "Where either package has no publish stage, its record stands in for it." Between two record-only units, a dependency over a kind in `publish.orderKinds`, directly or through a path of packages, therefore makes `rec_C` wait for `rec_P`. Through the combined sequence of §27.7 that holds also across repositories.
- An owner is read as one repository. This is a reading, supported by §27.2, which serialises packages in one repository and lets packages with different owners keep their concurrency. Several owners therefore need the polyrepository profile of §27.
- The constructions assume control-repository checkpoints are disabled. §27.7 makes them optional, so no shared control-repository write couples the owners.

*The optimum.* `T*` is the minimum makespan subject to precedence, owner lanes and recording capacity. A free schedule may idle and choose each lane order. A serial topological execution is feasible with at least one token. Eliminate zero-duration tasks by preserving reachability among positive records and reinsert them at readiness. When capacity can bind, fix a feasible schedule's execution order on each lane and its order of holders on each distinct token. Each token grant waits for precedence readiness and the previous holder's finish. Each start waits for its grant and the previous finish on its lane. The resulting constraints on positive records are acyclic because each predecessor must finish before the next start. Taking these events as early as the constraints permit therefore gives a feasible schedule no later in any finish, by induction. With sufficient capacity for immediate admission, use the same argument with lane orders and precedence alone. There are finitely many assignments and orders, so a minimum exists. I4 imposes additional restrictions.

**Lemma 0 (integer starts for unit records).** Suppose every positive duration equals 1, and `m_rec` is at least the number of record units. Then some optimal schedule has integer starts.

*Proof.* Preserve reachability through immediately closing zero-duration tasks and consider the positive records. Replace every start `s_j` by its floor. Each required order on a lane or by precedence satisfies `s_{j'} >= s_j + 1`, hence `floor(s_{j'}) >= floor(s_j) + 1`. Every positive finish is no later. Reinsert the zero-duration tasks at readiness. Capacity suffices even for simultaneous requests. ∎

The same argument applies verbatim to unit-length Unique-Machine Precedence Scheduling (clause I2), with machines in place of lanes. So whether that problem allows real-valued or only integer starts does not change its optimum. The exhaustive solvers of the checks rely on Lemma 0. It is checked on 12 schedules, with a control at duration 1/2. The lemma assumes the stated capacity, even though a smaller capacity can suffice on particular instances.

### Without concurrent records: the serial order is exact

**Without concurrent records: the serial order is exact.** Keep the common model but drop M1: records of different owners never run at the same time, as under the normative one-at-a-time reading of §19.3. Records of one owner are serial in any case (§28.6). Let `Wrec` be the summed record work. Then on every instance `T* = Wrec`, which equals `Bcap` computed with `m_rec = 1`. Every schedule that runs one record at a time, in an order that follows the graph, and never leaves the records idle while one is ready, attains it. Such a schedule is found online and in polynomial time.

*Proof.* Serial execution requires at least `Wrec` time. Whenever no record runs and some positive work remains, a minimal unfinished record is ready after closure of the zero-duration tasks. Choose a topological order and start its next record without delay. When all antichains fit, every ready record has a token. Otherwise grant in the chosen order as capacity allows, so the next record has a token or can receive one. This execution takes exactly `Wrec`, as does every feasible execution without idle time while positive work remains. For effective capacity one, `Wrec/m_rec = Wrec` and every other named term is at most `Wrec`. ∎

Consequences:
- Clauses I2 and I3 below do not apply without M1: the problem they show hard is then solved exactly by any such order.
- I4(a) and I4(b) lose their gap under a global serial constraint if grants are compatible with the discipline and a permitted record always starts without delay. Grant at readiness when all antichains fit. Otherwise choose grants compatible with the prescribed order, for example by admitting in a selected topological order for the fixed discipline. For arrival order, serve an eligible queue head whenever possible. With one token and a prescribed order A before B, admitting B alone can block A.
- In this serial comparison the effective recording capacity is one. Keeping the nominal divisor `k` in I1's formulas would still give `Bcap = k` and `T* = k²`. It would omit the global serial constraint from the work bound.
- Checked on the instances of I1, I4(a), I4(b), I4(c) and a compiled instance of I2, with the control that concurrent records beat `Wrec`.

### The owner-lane inapproximability theorem

**The owner-lane inapproximability theorem.** Under M1 and M2, in the common model, the following hold.

**I1. No constant factor against `Bcap` (no complexity assumption).** For every integer `k >= 1` there is an instance with `k` owners, `k²` unit record-only units and `m_rec = k` on which the duration-based `Bcap` of clause 1 equals `k` and the free M1 optimum `T*` equals `k²`. The ratio is unbounded as the number of owners grows.

The scope is the maximum of `Lk` and the named duration-based terms `Wslot/s`, `Wrec/m_rec` and the owner terms `O` or `O'`. The same value holds on this instance if we include `Wunit/m_rec`, every `W_j/m_j` for slot work and the node-slot term. The general resource expression `occupied_work(r)/m_r` can give a larger value when it counts time spent waiting with a reservation.

*Instance.* Layer `i = 1..k` consists of `k` record-only units `u_{i,1..k}` in the repository of owner `i`, each with record duration 1. Every unit of layer `i+1` depends on every unit of layer `i`, over a kind in `publish.orderKinds`. All other tasks have duration zero.

*Terms.*
- `Lk = k`. A chain contains at most one record per layer, and `rec_{u_{1,1}} → … → rec_{u_{k,1}}` is a chain of length `k`.
- `Wslot = 0`. So `Wslot/s = 0`, every stage term `W_j/m_j` is `0`, and the node term is `0`.
- `Wrec = k²`, so `Wrec/m_rec = k`.
- `Wunit = Σ(x + p + r) = k²`, so `Wunit/m_rec = k`.
- Owner `i` has `x = p = 0` and `Σ r = k`, so `O_i = O'_i = k + max(0, 0/m_p, 0) = k`.

So `Bcap = k`, and adding `Wunit/m_rec` leaves it at `k`.

*Optimum.* No record of layer `i+1` starts before every record of layer `i` has finished. The `k` records of layer `i` share one lane, so the window from first start to last finish in layer `i` lasts at least `k`. The windows are disjoint and ordered, so `T* >= k²`.

Running each layer's records back to back, one layer after the other, is feasible and finishes at `k²`:
- At most one record runs at a time.
- At most the `k` units of the current layer are ready and unfinished at once, so `m_rec = k` suffices even with reservation from readiness.

So `T* = k²`. ∎

*What I1 says and does not say.* `Bcap` is a valid lower bound: it certifies that no schedule beats it. I1 shows that it cannot also certify that some schedule comes within a constant factor of it.
- Each owner contributes `k` units of execution. Precedence puts those execution windows in series even though M1 permits overlap between owners.
- At immediate admission the `j`-th finish in a layer is at least `j` after release. The layer therefore consumes at least `k(k+1)/2` token-time units. Back-to-back execution attains this. Over all `k` layers, minimum actual token-time divided by `k` is `k(k+1)/2`, already 3 at `k = 2`.
- With `m_rec = k` every request can be granted at readiness. At `k-1` tokens for `k >= 2`, a grant must wait, but execution need not wait longer. In fact for `1 <= m_rec <= k`, admit in lane order as tokens become available. Within each layer grant job `j` at offset `max(0,j-m_rec)` and start it at `j-1`. The optimum stays `k²`, the named bound becomes `k²/m_rec` and the ratio is `m_rec`. At capacity one the bound is exact.
- The original exhaustive checks cover `k = 2, 3, 4`, the two independent lane-order solvers cover `k = 2, 3`, and the chain bound gives `k²`. Peak readiness in the displayed schedule is `k`. This peak measures demand for immediate grants.

**I2. No polynomial-time constant-factor approximation of `T*` (assumes `P ≠ NP`).**

*Hypotheses.* M1 and M2. An unbounded number of owners. Arbitrary precedence among their records. Free choice of each lane's order, so the problem is over all feasible schedules, not over a discipline of I4. Polynomial time. `P ≠ NP`.

*Statement.* Consider the scheduling problem of the common model. Its input is the task graph, owners, durations and `m_rec`; its output is a schedule. For no constant `γ > 1` is there a polynomial-time algorithm that returns, on every instance, a feasible schedule of makespan at most `γ T*`, unless `P = NP`. Unit record durations, `x = p = 0`, and non-binding slots and `m_rec` already suffice.

*Source.* Guruswami, Ren and Tang (2026, see [RELATED-WORK.md](./RELATED-WORK.md)) define *Unique-Machine Precedence Scheduling* (UMPS) in their Definition 2.1. It has machines `M`, jobs `J`, a DAG precedence relation, and a map `σ: J → M` giving each job its unique eligible machine. Jobs have processing times, jobs on one machine do not overlap, and the objective is `C_max`.
- Their Theorem 1.2 reads: "For any constant γ>1, γ-approximating unit-length UMPS is NP-hard."
- Their Theorem 1.3 reads: "Assume NP⊈DTIME(n^{polylog(n)}). For some constant γ>0, unit-length UMPS has no polynomial-time (log N)^γ-approximation, where N is the instance size." By the reduction below, the same sentence transfers to the common model, with `N` the size of the UMPS instance.
- Lemma 0 settles real-valued against integer starts for unit UMPS.
- **UNVERIFIED BY EYE.** The following were read only through a summarising fetch of the paper's HTML page: that Definition 2.1 allows a machine to wait while a job is available; that the hardness comes from a gap reduction (their Theorem 3.1), with the yes and no values given there; and therefore that the value version also holds (no polynomial-time algorithm returns a number in `[T*, γ T*]`). The value version is stated here only as conditional on that reading. I2 as stated does not depend on the first reading. For unit jobs with integer starts, moving an available job into an idle step of its machine finishes nothing later, so requiring a machine to run an available job leaves the optimum unchanged. A schedule returned for the compiled instance becomes such a UMPS schedule, no longer, by Lemma 0 and these moves.

*Lemma (reduction).* Given a unit UMPS instance `(M, J, ≺, σ)`, build the following:
- one repository owner `o_m` for each machine `m`;
- for each job `j`, one record-only unit `u_j` in the repository of `o_{σ(j)}`, with record duration 1;
- for each pair `j ≺ j'` of the relation (or of its transitive reduction), a dependency of `u_{j'}` on `u_j` over a kind in `publish.orderKinds`, and no other dependencies;
- every other duration 0, and `m_rec = |J|`.

The construction takes time linear in the instance. The record precedence of the compiled graph is exactly the transitive closure of `≺`:
- *Cross-package edges* relates `rec_P` and `rec_C` exactly when `C` reaches `P`.
- The zero-duration stage tasks add only precedences implied by that.
- The plan passes its acyclicity check (condition 4 of *Realisability* in §13.11, and `E233`) because `≺` is acyclic.

*Equal optima.*
- (⇒) Take a feasible UMPS schedule `s`. Start `rec_{u_j}` at `s(j)`, and every zero-duration task at the latest finish of its predecessors.
  - Precedence holds because `s` respects `≺` and hence its closure.
  - Two records of one owner come from jobs of one machine, which do not overlap.
  - At most `|J| = m_rec` units hold recording capacity.
  - The makespans are equal.
- (⇐) Take a feasible schedule of the common model, and set `s(j)` to `rec_{u_j}`'s start.
  - The lanes make jobs of one machine disjoint.
  - The record precedence contains `≺`.
  - The makespans are equal.

So `T*` equals the UMPS optimum. An algorithm meeting I2's bound for the common model would meet it for unit UMPS. ∎ Checked on all 512 instances with four unit jobs on two machines: a breadth-first UMPS solver and a lane-order solver applied to the compiled graph, with each job's zero-duration version and build tasks and its cross-package edges, give equal optima. On 8 five-job instances the two solvers agree on the abstract model without stage tasks.

*What I2 says and does not say.*
- I2 concerns the optimization problem over all feasible schedules, which is the quantity `Bcap` bounds from below.
- It does not contradict clauses 2 and 3, whose regimes have no binding owner lane, or a fixed number of pools.
- It says nothing about:
  - typical release graphs;
  - instances whose lanes are totally ordered by precedence;
  - a bounded number of owners;
  - exponential-time exact search on small instances (finite search over the schedules of *The optimum* is exact).
- The disciplines the specification names do not choose lane orders freely (clause I4). So I2 bears on an implementation only to the extent that it would choose orders: no polynomial-time order-choosing rule approaches `T*` within a constant on every instance, unless `P = NP`.

**I3. No constant competitive ratio online with hidden durations (no complexity assumption).**

*Hypotheses.* M1 and M2. The nonanticipating information model of the dispat theorem: the graph and owners are known before execution, and each duration is known only when its task completes. The scheduler is nonpreemptive, and may idle and grant each lane in any order. `m_rec` is at least the number of units. The number of owners is unbounded.

*Statement.* For every integer `k >= 2` and every deterministic nonanticipating scheduler, there is a duration vector with entries in `{1, ε}`, where `ε = 1/k²`, on the fixed graph of `N = k(k^k - 1)/(k - 1)` record units, on which the scheduler's makespan is at least `k²`. A run that never finishes costs `+∞`. Every active-path instance below has clairvoyant optimum `T* = 2k - 1`.

So the ratio exceeds `k/2` and has no finite upper bound as the number of owners grows. Along these sizes it is `Ω(log N / log log N)`. A randomised scheduler chooses a deterministic nonanticipating policy independently of the input. For every such scheduler and every `k >= 2` some fixed active-path instance has `E[T] >= (k² + 2k - 1)/2`. Dividing by `2k - 1` gives an expected ratio greater than `k/4`.

*Instance family.* Groups are indexed by words `w` over `{1..k}` of length `0..k-1`, so there are `(k^k - 1)/(k - 1)` of them.
- Group `G_w` has `k` record-only units `t_{w,1..k}`, in the repository of its own owner `o_w`.
- For `|w| < k - 1`, every unit of the child group `G_{wc}` depends on `t_{w,c}` and on nothing else.
- `m_rec = N`.
- Durations are 1 or `ε`, as fixed below.

The record dependencies form an out-forest.

*Deterministic adversary.* If the scheduler fails to finish on any active-path instance, that instance suffices. Otherwise the scheduler finishes on all such inputs. Choose the root group active. In each active non-leaf group choose the child of the last unit to finish as the sole active child. All descendants of an inactive group are inactive. Active groups have durations 1 and inactive groups have durations `ε`.

This decision is available in time:
- The units of `G_{wc}` cannot start before `t_{w,c}` completes.
- One lane serialises `G_w`, and its durations are positive, so no two of its units complete together.
- In an active non-leaf group `G_w`, the child `G_{wc}` is active exactly when no sibling of `t_{w,c}` remains unfinished at its completion. Decide this before any same-time child start. Until the last completion, every as-yet-unfinished sibling still permits an active continuation.

At each stage a supported completion of the partial path exists. If progress toward the next required completion stopped forever, fixing any consistent remaining path would give the same observations forever, contradicting termination on that input. Thus the rule determines a full path. Replaying its fixed duration vector gives the same starts and finishes by nonanticipation, including the same information from elapsed time.

*Online lower bound.* Let `A_1, …, A_k` be the active groups by depth, and `τ_ℓ` the time `A_ℓ`'s units become ready, with `τ_1 = 0`. Those units run one at a time with duration 1, so the last of them finishes no earlier than `τ_ℓ + k`. That last completion makes `A_{ℓ+1}` ready, so `τ_{ℓ+1} >= τ_ℓ + k`. `A_k`'s last unit therefore finishes no earlier than `k²`. Idling and any lane order only delay these events.

*Offline schedule.* Let `a_ℓ` be the unit of `A_ℓ` whose child is `A_{ℓ+1}`, for `ℓ < k`.
- Start `a_ℓ` at `ℓ - 1`, and the other `k - 1` units of `A_ℓ` back to back after it. Run `A_k`'s units back to back from `k - 1`. Every active unit finishes by `2k - 1`.
- An inactive group starts when its parent unit finishes, and runs its `k` units of length `ε` back to back on its own lane.
- A branch leaving the active path after level `ℓ < k` starts by `ℓ - 1 + k` and traverses at most `k - ℓ` inactive groups. Its last finish is at most `ℓ - 1 + k + (k - ℓ)k ε = 2k - 1 - (k - ℓ)(1 - 1/k) < 2k - 1`.
- Distinct groups use distinct lanes, and `m_rec = N`, so the schedule is feasible.

Conversely, the last active group requires `k - 1` successive unit completions before release, then `k` units of execution on one lane. Hence `T* = 2k - 1` and `T_online / T* >= k²/(2k - 1) > k/2`. ∎

This argument bounds each inactive branch separately. Their total work need not be small because their groups have distinct owners and ample recording capacity.

*Randomised form.* Draw the `k - 1` active-child labels independently and uniformly in advance, independently of the scheduler's random tape. If some fixed supported input has positive probability of noncompletion, its expected cost is infinite. Otherwise, since the support is finite, almost every tape yields a deterministic scheduler that finishes on every supported input. Fix such a tape.

Until the critical unit `a_ℓ` of `A_ℓ` completes, the scheduler's observations are the same whichever not-yet-completed unit of `A_ℓ` is critical:
- every unit of `A_ℓ` takes 1;
- everything below a completed non-critical unit is inactive and reports `ε`;
- nothing below `a_ℓ` can have started.

Condition on the preceding active labels. List the next unit the scheduler starts in this group under the common history of all remaining choices. Remove its label and repeat on the supported histories in which it was noncritical, until one label remains. Each next choice exists by termination and is common by indistinguishability. This defines a permutation independently of the current draw. The actual order through the critical unit is the corresponding prefix. Thus its rank is uniform on `{1..k}`.
- Hence `E[τ_{ℓ+1} - τ_ℓ] >= (k + 1)/2`.
- Adding `k` for the last group gives `E[T_online] >= (k - 1)(k + 1)/2 + k = (k² + 2k - 1)/2`.
- Averaging over tapes and the finite support gives a fixed instance with expected cost at least `(k² + 2k - 1)/2`. Its optimum is `2k - 1`. ∎

*Checks.* For `k = 2, 3` the deterministic and randomised bounds are checked against six tested policies: three fixed priorities, two that depend on the observed history, and one that idles. The proofs cover every nonanticipating policy; the tests do not.

*Relation to the existing online result.* *When immediate dispatch is the only universally exact online start policy* (above) assumes enough compatible slots to start every ready task immediately; there immediate dispatch attains `Lk` on every duration vector. I3 keeps that assumption for slots and recording capacity, and adds exclusive owner lanes. On I3's instances `Lk = k` exactly: a chain meets at most one unit per group, and only the chain along the active groups collects `k` units of duration 1. No nonanticipating policy is within any constant factor of the optimum. So the exactness result does not extend, even approximately, to owner lanes with hidden durations. Online scheduling with precedence constraints has been studied before, for example by Azar and Epstein (2002); see [RELATED-WORK.md](./RELATED-WORK.md).

**I4. The lane disciplines the specification names (no complexity assumption).** For the three families assume M2 with enough tokens for all units and immediate grants at readiness. Compare each discipline to the free M1 optimum. Exact times assume that every permitted next record starts without delay once it is ready, admitted and its resources are free. For (c) the single global position must also be free. With extra idle time the displayed discipline times on these families are lower bounds. The explicit capacity-one control uses queued grants.

- (a) *A serial order fixed before the run.* By §28.6, where the serial order of an owner's records is fixed before the run, as a distributed run without lanes fixes it, it follows a topological order of the run's task graph, ties broken by the order of §19.2. §19.2 breaks ties byte-wise by name.
- (b) *The dispat engine's reader-writer lane, in arrival order.* The argument of *Records and capacity* and the term `O'` of clause 1 assume one protocol, the dispat engine's. Under it, "Waiting writers are granted the lane in the order revalidations, records, preparations, and in arrival order within each".
- (c) *The normative one-at-a-time reading of §19.3*: every publication and record in one total order, across owners.

On the following families, (a) and (b) can take arbitrarily large multiples of the M1 optimum. Under a global serial constraint, a feasible non-idling execution of (c) attains `Wrec`. Its factor `k` below compares that time with the optimum when §19.3 permits concurrency.

- *(a)* For every `k >= 2`: take `k` groups of `k` unit record-only units, group `i` in owner `i`. Every unit of group `i+1` depends on the byte-wise last-named unit `c_i` of group `i`.
  - The topological order with name ties runs group `i`'s other `k - 1` units before `c_i`. So `c_i` finishes `k` after group `i` becomes ready, and the run takes `k²`.
  - Running `c_i` first in each group finishes at `2k - 1`. That is optimal, because group `k` cannot start before `k - 1`.
  - The ratio is `k²/(2k - 1)`. Checked for `k = 2, 3` by exhaustive search, and for `k = 4` by the explicit schedule and the lower-bound argument, with the control that naming `c_i` first lets the same rule attain `2k - 1`.
- *(b)* For every `k >= 3`: take `k` levels. Level `i` has owner `A_i`, with `k - 1` filler units and a critical unit `v_i`, and a helper owner `H_i` with one unit `h_i`. All are unit records. The fillers and `h_i` depend on `v_{i-1}`, and `v_i` depends on `h_i`.
  - Write `τ_1 = 0` and let `τ_i` for `i > 1` be the finish of `v_{i-1}`. All fillers request `A_i` at `τ_i`. The helper starts on `H_i` then, so `v_i` arrives at `τ_i + 1`. Every filler has earlier priority, including one entering service at that instant. Thus `v_i` finishes at `τ_i + k` under every tie rule, giving makespan `k²`.
  - Running one filler, then `v_i`, then the rest gives `3k - 2`. The ratio is at least `k²/(3k - 2)`.
  - Checked for `k = 3..6` under three tie rules, together with the explicit `3k - 2` schedule. The control removes the helper: when `v_i` arrives together with the fillers, a tie rule that prefers it escapes `k²`.
- *(c)* For every `k >= 2`, take one independent unit record on each of `k` owners. Global serial execution without delay takes `k = Wrec`. With M1 and `m_rec >= k`, all start at zero and `T* = 1`. Checked for `k = 2..5`. With one token, all request at zero, grants follow one another and even the M1 optimum is `k`.

*What I4 says.* In (a) the order is fixed. In (b) only the order of simultaneous arrivals is free. In (c) everything is serial. On these three disciplines an unbounded factor against the M1 optimum `T*` holds without any complexity assumption, as the number of owners grows.
- I4(b) assumes that a record-only unit joins its lane's queue when it becomes ready.
- An implementation that may hold back a ready record, or grant a lane in a freely chosen order, is outside (b). I2 and I3 apply to it.
- The instances of I3 and I4(a) have record dependencies that form out-forests.

### Chain-of-bottlenecks lower bound

**Chain-of-bottlenecks lower bound.** Let `S_1, …, S_t` be nonempty task sets such that, for each `i < t`, every task of `S_{i+1}` is a transitive successor of every task of `S_i`. For each set `S`, let `λ(S)` be a quantity that bounds from below the length of the window from first start to last finish of `S`'s tasks, in every feasible schedule. The following are admissible:
- the greatest duration in `S`;
- the longest chain inside `S`;
- `occupied_work_S(r)/m_r` for each resource `r`;
- where `S` contains, with any task of a record unit, every task of that unit, also the owner terms `O` or `O'` and `Wunit/m_rec` computed from the units in `S`. The closure is needed because those terms count whole units.

Then every schedule has makespan at least `Σ_i λ(S_i)`.

*Proof.* Let `a_i` be the first start and `b_i` the last finish of `S_i`. Then `b_i - a_i >= λ(S_i)`. Every task of `S_{i+1}` starts after every task of `S_i` finishes, so `a_{i+1} >= b_i`. Hence `T >= b_t - a_1 >= Σ_i (b_i - a_i) >= Σ_i λ(S_i)`. ∎

Special cases and status:
- With `t = 1` and `S_1` all tasks, the bound gives `Bcap`'s capacity terms. With singletons along a chain it gives `Lk`.
- On I1's instance, the layers give `k²`, which equals `T*` (checked for `k = 2, 3, 4`). It is also checked with equality on two other instances: one with a zero-duration join and a task in no set, one with non-unit durations. A control shows that without the ordering hypothesis the sum can exceed `T*`.
- With the `λ` listed above, the bound is not tight in general: three independent unit tasks on two slots give `3/2` against an optimum of `2` (clause 2). As defined, `λ(S)` could even be the exact optimum of `S`; the remark is about the listed `λ`.
- No efficient way to choose the best family of sets is claimed. If the value version holds (see I2, UNVERIFIED BY EYE), then unless `P = NP` no polynomial-time computable quantity is within a constant factor of `T*` on every instance.

### Boundary of efficient execution

**Boundary of efficient execution.** Here `q` counts disjoint stage pools and `q_o` counts owners whose lanes bind. Rows 1 to 3 and the upper bound of row 4 use their own premises. The lower bound of row 4 and rows 5 to 8 compare under M1 and M2. A restricted discipline may still be serial. Without M1 the free serial optimum in the common model is `Wrec`, with effective recording capacity one.

| Regime | Information | Result |
|---|---|---|
| One pool of `s` interchangeable slots, no lane binds | offline or online | `T <= Wk/s + (1 - 1/s) Lk <= (2 - 1/s) B` (clause 2) |
| `q` disjoint pools, no lane binds | offline or online | `T <= Lk + Σ W_j/m_j` (clause 3); also `T <= Σ W_j/m_j + (1 - 1/max m_j) Lk` (Remark B1) |
| Each owner's exclusive spans totally ordered by precedence; records draw on `m_rec` only, which does not bind | offline or online | lanes add no constraint; clause 3 applies with the records as one more pool (Remark B2(ii)) |
| `q_o` owner lanes read as one-slot pools; records draw on nothing else that binds | offline or online | `T <= Lk + Σ_j W_j/m_j + Σ_o W_o <= (q + q_o + 1) Bcap` (Remark B2(iii)); against `Bcap`, a factor `q_o` is unavoidable under M1 and M2 (I1) |
| Unboundedly many owners, arbitrary record precedence, free lane order | offline, polynomial time | no constant factor against `T*` unless `P = NP` (I2) |
| Owner lanes with unboundedly many owners, durations hidden until completion, out-forest dependencies suffice | online | no constant competitive ratio, deterministic or randomised (I3) |
| The disciplines (a), (b), (c) of I4, with unboundedly many owners | either | unbounded factor against `T*` as the number of owners grows (I4) |
| Owner lanes with unboundedly many owners, any information | any | no constant factor against `Bcap` (I1) |

Open here, between these rows:
- polynomial-time offline approximation when the record dependencies form a forest. Online and the fixed order of §28.6 are already settled negatively on out-forests, by I3 and I4(a);
- a polynomial-time algorithm whose factor against `T*` grows more slowly than `q + q_o + 1` (for example logarithmically in `q_o`), on all instances or on a restricted class;
- bounded duration uncertainty;
- shared publication spans under the downgrade, that is, publications with `p > 0` instead of record-only units;
- record dependencies only within an owner, when slot tasks also take positive time. With every slot task of duration zero and `m_rec` non-binding, the owners do not interact. Each lane run in any topological order without idling finishes at its own record work, so `T* = max_o W_o = Bcap` exactly;
- a lower bound that is within a constant of `T*` on the tractable classes.

The hardness of I2 uses an unbounded `q_o`. The lower bound of I3 uses `q_o` exponential in `k`. Remark B2(iii) applies to its instances, and a non-idling schedule can be run online, so any instance on which a non-idling schedule exceeds `ρ T*` has `q_o >= ρ - q - 1`. Ratios of I3's kind therefore need at least linearly many owners; whether linearly many suffice, rather than exponentially many, is not settled here.

### Remarks on the positive side

**Remarks on the positive side.** The following sharpen clause 3 and mark where owner lanes keep a constant factor.

**Remark B1 (a sharper clause 3).** Under clause 3's premises, a schedule that never idles a pool slot while a task for that pool is ready satisfies `T <= Σ_j W_j/m_j + (1 - 1/M) Lk`, where `M = max_j m_j`. For `q = 2`, this is at most `(3 - 1/M) max(Lk, W_1/m_1, W_2/m_2)`.

*Proof.* Take clause 3's last-finishing predecessor chain. At each time, either a chain task runs, or the next chain task is ready and its pool is full. Let `I_j` be the total time the chain is not running and the next chain task belongs to pool `j`, and let `C_j` be the total time a chain task of pool `j` runs. These sets partition `[0, T]`.
- During `I_j`, pool `j` is full.
- During `C_j`, at least the chain task occupies one of pool `j`'s slots.

So `W_j >= m_j I_j + C_j`, that is, `I_j <= (W_j - C_j)/m_j`. Then

`T = Σ_j (I_j + C_j) <= Σ_j W_j/m_j + Σ_j C_j (1 - 1/m_j) <= Σ_j W_j/m_j + (1 - 1/M) Σ_j C_j`,

and `Σ_j C_j <= Lk`. ∎

Checks and status:
- With `q = 1` this is clause 2.
- It is checked on 6144 two-pool schedules: three variants of durations and priority, with every DAG on 4 tasks.
- It is attained with equality by Graham's family placed in one pool. The coefficient reduced by `1/10` fails there.
- The ratio `3 - 1/max(m_1, m_2)` agrees with one attributed to Canon et al. (2020). That attribution is unverified ([RELATED-WORK.md](./RELATED-WORK.md)).

**Remark B2 (where lanes do not destroy the constant).**

- (i) If no lane binds, clauses 2 and 3 apply as stated.
- (ii) Suppose each owner's exclusive spans are totally ordered by precedence. Then no two are ever eligible at the same time, so the lane adds no constraint that precedence does not already impose. Suppose also that records draw only on `m_rec`, holding it only for their own duration, and `m_rec` does not bind. Then clause 3 applies to the stage pools with the records as one more pool: `T <= Lk + Σ_j W_j/m_j + Wrec/m_rec`. Under the reservation from readiness of *Records and capacity*, "does not bind" means that `m_rec` is at least the number of units that can be ready at once.
- (iii) Read each owner lane as a pool of one slot. Assume:
  - each record draws on its lane alone (`m_rec` does not bind, and no publication command competes for a slot);
  - the stage pools are disjoint;
  - the schedule never leaves a lane or a pool slot idle while a task for it is ready.

  The lane of *Records and capacity* meets the last point for its writers: with record-only units there are no shared holders, so a free lane is granted to a waiting writer. Clause 3's proof then applies verbatim with `q + q_o` pools:

  `T <= Lk + Σ_j W_j/m_j + Σ_o W_o <= (q + q_o + 1) Bcap`,

  where `W_o` is owner `o`'s record work. So a fixed number of owners keeps a constant factor, even against `Bcap`. I1 shows that the dependence on `q_o` cannot be removed against `Bcap`. For `k >= 2` its instance has `q_o = k` and `T* = q_o Bcap`. The bound is checked on 1728 schedules with one 2-slot pool and two lanes. None of those small schedules exceeds `2 Bcap` (checked). As a control, I1 with `k = 3` read as three one-slot pools with `q = 0` gives `2 Bcap = 6 < T = 9 = 3 Bcap < 12`. Equality holds only between the two upper bounds `Lk + Σ_o W_o = 12 = (q_o + 1) Bcap`.

### Candidates for a specialised result (informative)

**Candidates for a specialised result (informative).** These dispat statements combine classical tools in a model specific to dispat. No literature search done here establishes their priority or novelty. They are candidates for a closer prior-art review, not claims.

- The owner term `O'` of clause 1 under the reader-writer lane with downgrade. Publications that both have a preparing write never overlap, so their publication times add.
- The build/publish readiness table of §19.2a and the gain `(n - 1) min(b, p)` of a weaker relation (*Build readiness: what a weaker relation can and cannot buy*, above).
- Expressibility of the least restrictive valid release graph. The transitive reduction of `K` on `S_p`, stated as configuration constraints, is a realisable configuration whose closure is exactly `K` (*The compiled plan*, corollary 1, in [MATH.md §16](./MATH.md#16-the-compiled-plan)).
- Uniqueness of the start vector of immediate dispatch among universally exact nonanticipating policies under unlimited compatible capacity (*When immediate dispatch is the only universally exact online start policy*, above), and its failure under owner lanes (I3).
- The gap results I1, I3 and I4 for the owner-lane and recording-capacity model, and the reduction of I2 from unit UMPS. The reduction is direct; the hardness is Guruswami, Ren and Tang's.

### Open questions on owner lanes

**Open questions on owner lanes.** Each question assumes M1 and M2; without M1 the problem is solved exactly.

1. Is there a polynomial-time constant-factor approximation against `T*` when the record dependencies form a forest? The online and fixed-order versions are settled negatively on out-forests by I3 and I4(a). Other candidate classes: bounded width per owner, and a bounded number of records per owner.
2. Is there a lower bound, polynomial-time computable on a restricted class, that is within a constant of `T*` there? For example, the chain-of-bottlenecks bound over a family of sets that can be found efficiently.
3. With bounded duration uncertainty (a known ratio `ρ` between the upper and lower bound of each duration), what competitive ratio is attainable with owner lanes, as a function of `ρ` and `q_o`? For hidden durations, Remark B2(iii) already forces `q_o >= ρ - q - 1` on any instance where a non-idling schedule exceeds the ratio `ρ`, so at least linearly many owners; only whether the exponential count of I3 can be brought down to a linear one is open.
4. For which polynomial-time algorithm class, if any, does the factor against `T*` grow more slowly than `q + q_o + 1`, for example polylogarithmically in `q_o`? Under its assumption, Theorem 1.3 of Guruswami, Ren and Tang rules out a factor `(log q_o)^γ` for its constant `γ`, since `q_o` is at most the instance size; it does not rule out every polylogarithmic factor.
5. Can a publication and recording protocol be designed so that the instances of I2 and I3 cannot arise? Ordering an owner's records by a critical-path priority from known durations would fix I4(a) and I4(b)'s examples. If the problem stays as hard as I2 states, it cannot be a constant-factor rule in general unless `P = NP`. Running records one at a time removes the instances entirely, at the price of the factor of I4(c).
