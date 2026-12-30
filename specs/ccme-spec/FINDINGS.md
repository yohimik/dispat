# CCME mathematical findings

This document holds further mathematical results derived about the dispat model, each with its proof, that go beyond
what the program specification in [SPEC.md](./SPEC.md) relies on: online start policies, comparisons with named
execution methods, reuse amortization, unknown graphs, parallel verification, build readiness and distributed
placement. Its text was moved from SPEC.md §13.11 unchanged apart from cross-references between the documents. The
proofs the program relies on are in [PROOFS.md](./PROOFS.md), related theory models in [THEORIES.md](./THEORIES.md),
and established results by others in [RELATED-WORK.md](./RELATED-WORK.md). A section sign (§) refers to a section of
[SPEC.md](./SPEC.md). Clauses 1 to 5 are the clauses of *The dispat theorem (bounds for a fixed task graph)* in
[PROOFS.md](./PROOFS.md). This document is informative and adds no conformance requirement (§17.1).

## Contents

- [When immediate dispatch is the only universally exact online start policy](#when-immediate-dispatch-is-the-only-universally-exact-online-start-policy)
- [Comparison with named execution methods](#comparison-with-named-execution-methods)
- [Reuse frequency and interpretation/compilation amortization](#reuse-frequency-and-interpretationcompilation-amortization)
  - [Corollary: diminishing gain from each additional reuse](#corollary-diminishing-gain-from-each-additional-reuse)
- [Unknown graph as a separate online model](#unknown-graph-as-a-separate-online-model)
- [One candidate, parallel verification (informative)](#one-candidate-parallel-verification-informative)
- [Build readiness: what a weaker relation can and cannot buy](#build-readiness-what-a-weaker-relation-can-and-cannot-buy)
- [Distributed execution: what placement can and cannot buy](#distributed-execution-what-placement-can-and-cannot-buy)

## When immediate dispatch is the only universally exact online start policy

**When immediate dispatch is the only universally exact online start policy.** Strengthen the model of *Earliest starts with unlimited compatible capacity* in [PROOFS.md](./PROOFS.md):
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
`O(Tk log Tk)` comparisons with a heap, and the placement scan in the table of SPEC.md §13.11 costs `O(Tk · Wn)`; neither is included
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
can add `O(Tk log(Tk + 1))` comparisons to incremental readiness. The linear readiness entry of the table of SPEC.md §13.11 is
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
compiling descriptors does not by itself solve the minimum-critical-path optimization of [PROOFS.md](./PROOFS.md): preserve all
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
new pinned plan before the fixed-graph bounds of [PROOFS.md](./PROOFS.md) apply.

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

