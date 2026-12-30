# Theories related to dispat

This document holds informative theory models built around dispat that are neither the program nor a bound on it:
processes and threads as tasks, word operations, joint processor and compiler design, clocks and entropy, a
node-player game, shutdown and failure, tasks, artifacts and nodes, the perfect distributed system profile, durable
handoff and integer rewards. The first three sections were informative parts of clause 4 of the dispat theorem. Its
text was moved from SPEC.md §13.11 unchanged apart from cross-references between the documents. The program
specification is [SPEC.md](./SPEC.md), the proofs it relies on are in [MATH.md](./MATH.md), further mathematical
results in [FINDINGS.md](./FINDINGS.md), and established results by others in [RELATED-WORK.md](./RELATED-WORK.md). A
section sign (§) refers to a section of [SPEC.md](./SPEC.md). Clauses 1 to 5 are the clauses of *The dispat theorem
(bounds for a fixed task graph)* in [MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph). This document is informative and adds no conformance
requirement (§17.1).

## Contents

- [Processes, threads and the common task abstraction (informative)](#processes-threads-and-the-common-task-abstraction-informative)
- [Word operations and useful capacity](#word-operations-and-useful-capacity)
- [Joint processor, compiler and device optimality for the same task](#joint-processor-compiler-and-device-optimality-for-the-same-task)
- [Distributed clocks and observer histories](#distributed-clocks-and-observer-histories)
- [Physical-clock limitation](#physical-clock-limitation)
- [Ideal clocks, energy conservation and determinism (informative)](#ideal-clocks-energy-conservation-and-determinism-informative)
- [Clock uncertainty and entropy](#clock-uncertainty-and-entropy)
- [A node-player execution game](#a-node-player-execution-game)
- [Planned shutdown, unexpected failure and loss of all executors (informative)](#planned-shutdown-unexpected-failure-and-loss-of-all-executors-informative)
- [Tasks, artifacts and two-node continuation (informative)](#tasks-artifacts-and-two-node-continuation-informative)
- [Nodes as artifact groups (informative)](#nodes-as-artifact-groups-informative)
- [Perfect distributed system: two concurrent checkers per logical node (informative)](#perfect-distributed-system-two-concurrent-checkers-per-logical-node-informative)
- [Distributed systems and indefinite finite-task streams (informative)](#distributed-systems-and-indefinite-finite-task-streams-informative)
- [Perfect distributed system start theorem (informative)](#perfect-distributed-system-start-theorem-informative)
- [Logical-node creation on a shared checker pair (informative)](#logical-node-creation-on-a-shared-checker-pair-informative)
- [Two-node durable completion handoff (informative)](#two-node-durable-completion-handoff-informative)
- [Integer rewards, ticks and a stopped equilibrium (informative)](#integer-rewards-ticks-and-a-stopped-equilibrium-informative)

## Processes, threads and the common task abstraction (informative)

   *Processes, threads and the common task abstraction (informative).* A task here is a declared computation
   activation with completion semantics, dependencies and a resource demand. It can be represented by a
   process or a thread, including a process that groups several threads; the task is not merely its
   operating-system identifier. Work executed by either can use the same kind of task vertex. A process may
   contain multiple threads, and either container may
   execute many tasks over its lifetime. Thus the abstraction covers both without identifying their
   memory, isolation, scheduling or failure semantics. A process with internally parallel work must expose
   the corresponding subgraph or charge its actual simultaneous resource demand; it cannot be counted as
   one one-slot sequential task while also counting its threads as free additional capacity. A coarse
   elapsed duration for such a composite is not its total processor work.

   Fix two implementations of the same task semantics, with a bijection of task vertices and usable slots
   preserving every dependency, duration, compatibility rule, capacity reservation and mandatory delay.
   Include setup, communication, synchronization, memory constraints and any other binding resource in
   this account, and assume the same admissible dispatch rules. Renaming corresponding tasks and slots
   in a feasible schedule preserves every start/finish constraint and resource occupancy interval, so
   gives a feasible schedule of exactly the same makespan in the other implementation. The inverse
   renaming gives the converse. Consequently their feasible makespan sets, and their optimal makespans
   whenever a minimum exists, are equal. This is a conditional schedule-equivalence proof, not a proof
   that replacing real threads with processes preserves these premises. In particular, data races,
   changed memory visibility, locks, serialization or extra transfers can invalidate the correspondence.

   Both implementations therefore inherit the sequential-path and parallel-work results when their
   respective premises hold. In the ideal one-pool case, `T >= max(Lk, Wk / s)` and clause 2's list bound
   use effective compatible execution slots, not the number of created process or thread objects.
   With unchanged durations, a chain remains sequential under either representation; independent work
   can run simultaneously under either when sufficient slots exist. Concurrency by interleaving on one
   slot is not simultaneous execution on several slots. Neither creating more threads nor creating more
   processes removes a dependency or a serialized shared resource. Preemption, dynamic blocking and
   hidden dependencies do not automatically satisfy the fixed nonpreemptive DAG premises. A finite
   execution may be refined into sequential stages with its actual order and resource constraints,
   but this does not supply an automatic static graph or a bound for arbitrary program behavior.

   Horizontal and vertical scaling describe the hardware deployment, rather than two exclusive kinds
   of task. Processes with explicit communication can be placed on different hosts; ordinary shared-memory
   threads within one process use that process's host resources. This makes processes a natural deployment
   boundary for horizontal expansion and threads a natural way to use local parallel capacity, but proves
   no universal "best" choice. Multiple processes can also use additional cores on one host. A hybrid
   deployment can add hosts containing threaded processes. If `h` identical hosts each supply `c` effective
   interchangeable slots, clause 4's `s = h c` applies to either arrangement only when its one-pool and
   transfer premises hold. Do not multiply process counts, thread counts and core counts as independent
   capacities for the same hardware. Local locks, interpreter restrictions, memory bandwidth, oversubscription,
   host placement and network transport remain charged or restrict the applicable capacity model.

   For example, two independent unit-duration tasks on one host with two compatible slots finish in
   one unit with either two single-threaded processes or two threads of one process, in the zero-overhead
   model. This is a process-based use of vertical capacity as well as a thread-based one. Two hosts with
   one slot each give the same ideal time; if that placement instead requires a unit of serialized setup
   before either task starts, it takes two units. Conversely, when one host is limited to one slot, two
   such tasks take two units locally, while two one-slot hosts with setup `a` satisfying `0 <= a < 1`
   take `1 + a < 2`, assuming no other costs. These are exact model examples, not measured performance.
   They show that locality, capacity and overhead, rather than the process/thread name, decide the result.
   A claim that one implementation is fastest must fix the workload, semantics, admissible alternatives,
   hardware/resource budget and full cost model, then establish the corresponding comparison. If setup
   overlaps computation, use the combined dependency/resource model rather than adding overlapping times.

   The Linux man-pages project's [pthreads(7)](https://www.man7.org/linux/man-pages/man7/pthreads.7.html)
   documents shared process memory and distinct thread stacks; its
   [sched(7)](https://www.man7.org/linux/man-pages/man7/sched.7.html) describes scheduling runnable threads.
   Python's [multiprocessing documentation](https://docs.python.org/3/library/multiprocessing.html)
   gives a concrete process-based mechanism for using multiple processors on one machine. These references
   illustrate execution mechanisms, not a universal performance ordering. This abstraction adds no new
   CCME thread executor, migration, provisioning or runtime scheduling policy. Task equivalence also does
   not establish distinct authorized nodes or independent failure domains: two threads or processes do
   not by themselves discharge the two-node durable-handoff premises below or any existing authority rule.

## Word operations and useful capacity

   *Word operations and useful capacity.* The same work/span bounds apply inside a task, after fixing its
   algorithm, input and primitive-operation model. Word width, stored word count and simultaneous word
   operations are different quantities. Fix a positive word width `b` and a specified set of operations on
   `O(1)` words of `b` bits, with enough address bits for the modeled memory. Let `Q_b` be the nonempty finite
   DAG of mandatory operations for that computation, including all data, memory-order and effect dependencies.
   Let `p >= 1` be an integer. Each operation runs nonpreemptively in one of `p` identical compatible operation
   slots for exactly one model tick and starts on an integer tick boundary. Sources are ready at tick zero,
   and communication, dispatch and unmodeled memory access add no delay.
   Required loads and stores are operations too. Let `W_b` count operations and `L_b` count operations on a
   longest path. For optimal tick count `T_opt(b, p)` and any work-conserving list schedule `T_list(b, p)`,
   `max(L_b, ceil(W_b / p)) <= T_opt(b, p) <= T_list(b, p) <= W_b / p + (1 - 1/p) L_b`.
   The lower bounds count sequential operations and total operation slots per tick; clause 2 proves the upper
   bound with unit durations. The empty computation takes zero model ticks and needs no saturation definition.
   This is a bound for the chosen computation, not a lower bound against every algorithm for its output.

   A chain of `k` such operations takes exactly `k` ticks for every `p`; `k` independent operations take
   exactly `ceil(k / p)` ticks optimally. Thus more simultaneous word operations cannot shorten an unchanged
   sequential chain. Wider words or different instructions can change `Q_b`, its work and its span: for example,
   a packed bitset OR on `N` bits uses `ceil(N / b)` word ORs, with loads, stores and other work also charged.
   Such a change can accelerate a task that previously used several words; it is not an exception to the bound
   for the old, fixed graph. Merely allocating more stored words supplies no operation-rate increase in this
   fixed model, although a different algorithm or memory behavior can change the applicable costs.

   One word operation per model tick is a cost convention, not a universal physical processor limit or a
   claim that every instruction completes in one hardware clock cycle. A real implementation must account
   for instruction latency, issue capacity, clock rate, memory bandwidth, cache misses and communication.
   Word width and the available primitive operations are explicit model parameters, not unlimited free work.
   A longer dependency chain cannot be shortened by extra slots at unchanged operation latencies; faster
   primitives or an equivalent computation with less work or span require a new cost account. If an inner
   computation changes a task's duration `d_i`, recompute the outer task graph's work `Wk` and span `Lk`.
   When word-level and task-level parallelism share processors or memory bandwidth, they share those
   capacities; their ideal bounds cannot be composed by granting each level the whole resource independently.

   Write `omega_b` for the width of the precedence poset of `Q_b`. Immediate dispatch with
   `p >= omega_b` attains `L_b`, by the same antichain argument as the task-level saturation bound of clause 4.
   Extra optional slots at zero cost preserve every old schedule, so `T_opt(b, p)` is nonincreasing in `p`.
   Consequently the smallest saturating count
   `p_sat(b) = min {p in {1, ..., omega_b} : T_opt(b, p) = L_b}` exists, and every `p >= p_sat(b)` has
   the same ideal optimum `L_b`. This defines the least capacity attaining that best time, not a uniquely
   fastest processor count or an efficient method to find it. `W_b / L_b` is only the work-bound threshold;
   it need not equal `p_sat(b)`. Below saturation insufficient parallel capacity can constrain time; above it
   extra free capacity gives a plateau, not an inherent slowdown.

   To choose an actual resource amount, specify a nonempty finite set `K` of feasible configurations and a
   finite modeled elapsed time `F(k)` for each, including the mandatory overheads and resource effects being
   compared. Then some `k_star` attains `min_{k in K} F(k)`, since a finite nonempty set of finite values has a
   minimum. Ties can be resolved by a declared resource-cost rule. Fixed measured values also have a minimum,
   but their minimum alone does not establish future runtime or optimality outside the tested configurations.
   Too much admitted capacity can be slower when mandatory overhead, contention or changed operation latency
   outweighs its compute saving, as in the serialized-setup example of clause 4. Without such costs, the best-time
   configurations can share a plateau. Performance improvements must be assessed within their stated
   dependency and resource bounds; those bounds do not guarantee every intermediate time is attainable or
   a universal best number of words, cores or machines.

## Joint processor, compiler and device optimality for the same task

   *Joint processor, compiler and device optimality for the same task.* A comparison fixes the task to be
   solved: the same input instance, or the same declared instance family and evaluation rule, with the same
   required outputs, numerical accuracy, observable effects and allowed initial information. Correct designs
   may use different algorithms, instructions and schedules to solve that task. They need not execute the
   same operation DAG, but cannot omit required results or effects. A joint design `z` includes the algorithm,
   compiler and options, instruction semantics and word representation, processor and memory architecture,
   admitted resources and scheduling policy. Word widths, operation meanings, primitive latencies and
   bandwidths have explicit costs in one declared physical or abstract comparison model. Defining an
   instruction to solve the whole task does not give its implementation zero cost. The largest word width,
   clock rate or core count chosen independently need not give the fastest feasible combination.

   Let `K` be a nonempty finite set of correct joint designs for this same task contract. Give each design a
   finite nonnegative elapsed-time metric `T(z)` and a finite nonnegative resource vector `R(z)` with fixed
   dimensions and units. The metric may be time for one specified instance or a declared aggregate over the
   instance family; an aggregate optimum need not be fastest on each individual instance. For a fixed budget
   vector `B`, let `K_B = {z in K : R_j(z) <= B_j for every resource j}` and assume `K_B` is nonempty. Then
   `T_star(B) = min_{z in K_B} T(z)` is attained. Among those time minimizers choose `z_star` minimizing
   `sum_j alpha_j R_j(z)`, with fixed positive weights `alpha_j` in stated compatible units. A declared total
   tie order can select one design if several remain. Both minima exist by finiteness; this supplies neither
   an efficient design search nor an intrinsically unique optimum.

   The selected design is Pareto-undominated within `K`: no correct competing `y` in `K` has
   `T(y) <= T(z_star)` and `R_j(y) <= R_j(z_star)` for every `j`, with at least one strict inequality.
   To prove this, such a `y` would also belong to `K_B`. Strictly smaller time contradicts the first minimum;
   equal time with a strictly smaller resource component contradicts the positive-weight second minimum.
   This expresses both "no faster solution within this resource budget" and, after the tie rule,
   "no equally fast solution using componentwise fewer resources" for the specified same task and class.
   Pareto efficiency alone is weaker than fastest under a budget. For example, with all other costs equal,
   designs taking `(1 second, 2 joules)` and `(2 seconds, 1 joule)` do not dominate each other. The first is
   faster under a two-joule budget; only the second meets a one-joule budget. These are illustrative values,
   not measurements or a claimed physical implementation. A best-time design can therefore trade resources
   against time rather than minimizing every resource independently.

   The work/span lower bound of clause 1 ([MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph)) applies to one fixed computation and resource model. A new compiler,
   algorithm, instruction set or device can change both the operation graph and its costs, so that bound
   alone cannot prove optimality against all such alternatives. A broader minimum-time certificate requires
   a lower bound `LB(task, B)` valid for every correct design in the declared admissible class under budget
   `B`, together with a feasible design attaining it. The two inequalities then prove its minimum time in
   that class. This does not also prove minimum resource use or a unique architecture. A complete finite
   class can instead be certified by exact exhaustive comparison under its cost model. Without such a class
   restriction or a separate attainment proof, the finite-set argument gives no best device over an
   unrestricted infinite design space. No hardware-independent lower bound or universal best compiler is
   established here.

   Experiments test these claims by solving the same task under a common protocol. Fix input bytes or the
   declared workload distribution, correctness and accuracy checks, allowed cached information, and the
   timing boundary from the agreed initial state through the required result and effects. Pin compiler and
   software versions and flags, disclose each hardware configuration, and control or report clock, thermal,
   cold/warm cache and JIT conditions. Single-task latency and throughput over many tasks are different
   objectives; choose one explicitly. Record each resource dimension separately, such as provisioned compute,
   memory bits, bandwidth, peak power and energy per solved task. Equal core counts or equal stored word
   counts at different word widths do not by themselves establish equal resources. Hidden accelerators,
   extra storage, communication or prior computation cannot be supplied free to one candidate.
   Include compilation, setup, profiling and precomputation in the end-to-end account, or explicitly report
   their separate costs and the number of uses over which they are amortized. A solution precomputed before
   timing is a different initial-information condition unless that preparation is accounted for equally.
   Repeat measurements, report their uncertainty and publish enough configuration and raw observations to
   reproduce the comparison. A reliably faster correct candidate within the budget refutes fastest-under-
   budget status; an established dominating candidate refutes Pareto status. Absence of such a candidate in
   finite noisy tests supports only "best tested" or "undominated among tested" under that protocol, not
   impossibility of an untested better device. The finite-set proof is about defined costs; measurement
   estimates alone do not prove exact ties or strict inequalities between the underlying costs.

## Distributed clocks and observer histories

**Distributed clocks and observer histories.** Physical time estimation, causal event order and agreement
on accepted state transitions are different properties. The following informative results explain the
existing §28 authority and replay rules; they do not replace its deadline or wire contracts.
*Observer-history sufficiency* in [MATH.md §9](./MATH.md#9-observer-history-sufficiency) completes this group.

## Physical-clock limitation

**Physical-clock limitation.** Consider nodes communicating only through messages, with unknown initial
clock offsets, no trusted common-time reference or known simultaneous start, and positive unknown message
delays whose directional asymmetry is unconstrained. There is no exact one-way-delay oracle.
Even grant perfect clock rates, `C_i(t) = t + theta_i`.
No algorithm can guarantee identification of every exact relative offset from a finite local transcript
in this model. To see this, take a finite execution and shift every event at one node by a sufficiently
small nonzero real-time amount `delta`, while replacing its offset by `theta_i - delta`. Its clock readings,
local event order, payloads and computation remain identical. Incoming message delays increase by `delta`
and outgoing delays decrease by `delta`; when crossing messages exist, choose its magnitude smaller than
their minimum delay in the finite execution, so every send still precedes its receive. With no crossing
messages there is no such restriction. Every other node has the same
local transcript as before, yet the true relative offset differs. The algorithm must give the same answer
in both executions and cannot be exactly right in both. Random choices fixed identically give the same
indistinguishability argument for a claimed guarantee on every execution. This excludes a guarantee of
exact physical synchronization inferred from those messages, not useful approximate synchronization or
logical clocks. Bounded clock drift, bounded delay uncertainty or a trusted time service can support
explicit error bounds. Such additional premises must be stated; freezing counters is not a physical
clock that tracks elapsed time.
The construction is the standard shifting technique of Lundelius and Lynch ([RELATED-WORK.md](./RELATED-WORK.md#distributed-systems-results-behind-the-observer-and-recovery-statements)); with unconstrained
asymmetry this passage states only the weaker conclusion, that exact offsets cannot be identified.

Unknown offsets and delivery delays also prevent reconstructing an exact physical order for all remote
events. For example, two independent nodes can each report local time 10. Their actual occurrence times
can be 10 and 30 in one execution, and 30 and 10 in another, by changing their offsets. Delay the reports
so the observer receives the same messages at its own times 100 and 101 in both executions. Its entire
observation is identical while the source occurrence order is reversed. Authentication of the reports
does not remove this timing ambiguity. Local program order and matching send-before-receive edges still
define a causal partial order; causally unrelated events need not have an inferable physical ordering.

## Ideal clocks, energy conservation and determinism (informative)

**Ideal clocks, energy conservation and determinism (informative).** In an abstract model with a declared
reference time `t`, grant every node the exact reading `C_i(t) = t`. Zero clock skew, zero message latency,
and zero charged time or energy for reading or synchronizing a clock are separate premises. A common-time
oracle changes the preceding unknown-offset model; it does not refute that model's impossibility result.
Conversely, that impossibility result does not establish a thermodynamic law or a universal impossibility
of synchronization. Neither perfect clock readings nor uncertain readings imply energy creation or the
presence or absence of random inputs.

For an explicit energy account, let `E_k` be all stored energy inside a declared system boundary, and let
`I_k, O_k >= 0` be total energy entering and leaving during step `k`, in the same units. Assume the separate
[first-law conservation premise](https://www1.grc.nasa.gov/beginners-guide-to-aeronautics/first-law-internal-energy/)
`E_(k+1) - E_k = I_k - O_k`. Include clock/control power, communication, reset costs, fuel and batteries,
heat, radiation and any matter-carried energy consistently in the boundary and transfers. Summing gives
`sum_(k<n)(O_k - I_k) = E_0 - E_n`. A repeatable cycle restoring all accounted internal resources has
`E_n = E_0`, hence zero net energy export; with zero input, its output is zero. More generally,
`E_n >= E_min` bounds net export by `E_0 - E_min`. Thus a first-kind perpetual-motion device delivering
positive work without energy input and without resource depletion contradicts this energy premise.
Restoring only a logical program state does not restore depleted energy stores. Continued motion without extracted work,
or operation supplied with external energy, is not such a device. Clock accuracy and synchronization
latency do not occur in the proof. Ideal clock labels attached to an energy-conserving system with no
energy-producing transition are already a countermodel to the proposed implication from perfect clocks
to energy creation; this is an abstract model, not a physical clock construction.

Exact clocks likewise do not determine task outcomes. As a stochastic countermodel, at the common time
`t = 1` a node emits an independently supplied bit `B`, with `P(B=0) = P(B=1) = 1/2`. Both outcomes have
identical clock readings but different outputs, with one bit of entropy absent side information. This
assumes a random-input model; it does not establish a physical entropy source. Conversely, fixed complete
initial state `s_0`, deterministic transitions `F` and a complete fixed input/choice sequence `u_k` give
one indexed trace `s_(k+1) = F(s_k, u_k)` by induction. Fix outcome-relevant event order and tie-breaking;
a timestamped trace additionally needs event times fixed or determined. This conditional determinacy
requires no perfect clock. Fixing realized random inputs determines their replay without removing
randomness from the unconditioned model. Deterministic pseudorandom outputs also remain possible, as
described under recorded state below. These separation results assert no zero-cost physical oracle,
energy-free computer, universal predictor or change to CCME's measurement and authority contracts.

## Clock uncertainty and entropy

**Clock uncertainty and entropy.** The physical-clock indistinguishability result above does not supply a
probability law or guarantee random noise. Consider three concurrent nodes with clocks
`C_i(t) = t + b_i`, where the distinct offsets `b_i` are fixed. Two nodes record events at fixed
periodic local times and deliver their records with fixed positive delays; the third applies a
deterministic synchronization procedure. Fix their initial states and all scheduling decisions.
Every report, race outcome and computed discrepancy is then determined, even when the observer cannot
infer the true offsets. A discrepancy may be nonzero or vary deterministically without containing fresh
entropy. This is an admissible counterexample to the claim that three separate clocks always generate
randomness. For any finite `n >= 3`, add nodes with fixed offsets, schedules and delivery rules: the joint
trace remains deterministic by transition induction. Node count alone therefore supplies neither the
three-node base case nor an induction step guaranteeing entropy. Unknown offsets, physical jitter,
algorithmic nondeterminism and adversarial unpredictability are distinct properties.

*Varying clock rates and delays.* Requiring those quantities to change does not supply the missing
probabilistic premise. In normalized time units, let
`C_i(t) = t + b_i + 0.01 sin(t+i)`, so its nonconstant rate lies in `[0.99, 1.01]`.
Let a message sent at time `t` have delay `d_ij(t) = 2 + 0.1 sin(t+i+j)` and a task starting then have
execution duration `e_i(t) = 1 + 0.1 cos(t+i)`. These positive, nonconstant delays lie in `[1.9, 2.1]`
and `[0.9, 1.1]`, respectively. With fixed initial state, deterministic event rules and tie-breaking,
the clocks, task completions, message arrivals and observer outputs are still determined. This is a
logical countermodel to the qualitative changing-rate/delay premises, not an assertion that physical
hardware follows these functions. Actual hardware may include stochastic timing effects; their existence,
conditional distribution and visibility in the recorded output require separate justification.

Even a stochastic physical quantity need not yield a random recorded value. In normalized measurement
units, a sample uniformly distributed in `[-0.01, 0.01]` rounds to zero with probability one when recorded
to the nearest integer. Shared variations can also be correlated across nodes or cancel in differences;
an observer can discard variation when computing its synchronization result. Thus nonzero analog noise,
different physical nodes and changing timings alone do not ensure positive entropy in the captured
artifact. Clock resolution, measurement rules and which outputs are retained belong to the source model.

Timing fluctuations in a physical implementation or competing thread accesses may serve as an entropy
source under a justified source and observation model. This is not limited to pseudorandom generators,
but it requires evidence beyond inability to synchronize clocks exactly. The broad idea predates this
project: Je Sen Teh, Moatsum Alawida and Azman Samsudin's 2020 paper,
[Generating True Random Numbers Based on Multicore CPU Using Race Conditions and Chaotic Maps](https://doi.org/10.1007/s13369-020-04552-0),
proposes collecting multicore thread-access race outcomes and postprocessing them with coupled chaotic
maps, as described in its [author-repository abstract](https://repository.adu.ac.ae/items/c0f7784b-56ae-4a18-809b-7006d415bb3f).
This repository does not reproduce that method or inherit its entropy or security claims. Neither that
example nor the clock-offset argument establishes a random-number generator for this execution model.

*Conditional entropy and an induction with explicit premises.* Let `X` be a finite-valued sample and
`Z` discrete observer or adversary side information. For a fixed `z` with `P(Z=z) > 0`, define
`H_inf(X | Z=z) = -log2 max_x P(X=x | Z=z)`. This is min-entropy for that fixed conditional distribution,
not an average over side information. A result known given `z` has zero such entropy, irrespective of
how difficult another observer finds synchronization. Deterministic unknown constants alone do not
provide a stochastic source model or a positive bound against an observer who knows them.

For finite-valued samples `X_1, ..., X_m`, suppose fixed bounds `h_i >= 0` satisfy
`max_x P(X_i=x | Z=z, X_1=x_1, ..., X_(i-1)=x_(i-1)) <= 2^(-h_i)` for every
positive-probability preceding sample prefix, at the fixed `z`. Then
`H_inf((X_1, ..., X_m) | Z=z) >= sum_i h_i`. Proof: the empty prefix has probability one. The
probability of a positive-probability prefix extended by one sample is the preceding prefix probability
times the conditional probability of that sample, so induction bounds it by
`2^(-sum_(i=1)^k h_i)` at length `k`. Zero-probability prefixes already satisfy the bound. Take the
largest probability at length `m` and apply `-log2`. Samples can come from multiple nodes, but the
conditional bounds are additional source premises; each new node need not supply one. Correlated or
repeated observations cannot be credited with fresh entropy merely by counting nodes or summing marginal
entropies. Later disclosures must also be included in the side information for any claim against them.
This is a finite mathematical statement, not evidence that physical samples satisfy those premises.

*A sufficient measurement model.* Let `V_k` be the real-valued timing quantity actually measured at
step `k`, and let `X_k = Q_k(V_k)` be its finite recorded symbol. The measurement rule may depend on
the fixed side information `z` and preceding recorded history; fix it for each such conditional case.
If every recorded symbol has conditional probability at most `p_k < 1` for every positive-probability
preceding history, the previous induction applies with `h_k = -log2 p_k > 0`. These are bounds on
recorded symbols, not on unmeasured physical fluctuations, and they must hold relative to the information
and control available to the observer or adversary in the claim.

One way to derive such a bound is a conditional density model. Suppose, for every such history, `V_k`
has a probability density bounded by `M_k > 0` on its conditional support `S_k`. Suppose each recorded
symbol's preimage under `Q_k`, intersected with `S_k`, has total length at most `Delta_k > 0`, with
`M_k Delta_k < 1`. Integrating the density over that preimage gives
`P(X_k=x | Z=z, X_<k) <= M_k Delta_k`; take `p_k = M_k Delta_k`. The product is dimensionless and
min-entropy is assigned to the discrete symbol, not to a dimensional density. The support and density
may depend on history, but the stated bounds must hold uniformly over the relevant histories. No
independence between nodes is needed once these conditional bounds are established.

This sufficient density model must include every possible output: a finite quantizer cannot cover the
whole real line with only finite-length preimages. Saturation or tail bins need separate probability
bounds if the support-intersection condition does not apply. Discarding or selecting samples changes
the conditional distribution, so a bound for the original samples is not automatically a bound for
the retained sequence. Correlation, sampling rate, environmental drift and available side information
must be reflected in whichever model justifies the bounds. Proving this implication does not establish
that a particular machine satisfies its premises, nor that a further processing step preserves them.

[NIST SP 800-90B, sections 3 and 4](https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-90B.pdf)
requires an account of the noise mechanism, a technical entropy argument, operating conditions and
assessment of digitized output, together with health tests. A finite observed trace or successful
statistical test alone cannot prove the uniform conditional bounds for every future history. The
mathematical implication and evidence supporting a physical source model remain separate obligations.
No particular hardware source, stochastic law or entropy bound is established by this specification.

For a fixed deterministic conditioner `Y=f(X)`, where `X` includes all variable inputs and state used
by the conditioner, each conditional output probability is the sum of its input preimage probabilities.
The output containing a most probable input therefore has probability at least as large as that input:
`H_inf(Y | Z=z) <= H_inf(X | Z=z)`. Deterministic chaotic processing does not evade this inequality.
Compression can improve entropy per output bit without creating total entropy: for a fair bit `B`
with no side information,
`(0,B)` and its projection `B` both have one bit of total min-entropy. Additional random seeds or evolving
state must be included in the joint input analysis. The induction's lower bound on the sample vector
does not automatically become a lower bound on a processed output; even a constant output map is possible.
[NIST SP 800-90B](https://csrc.nist.gov/pubs/sp/800/90/b/final) treats entropy-source design, assessment,
health testing and conditioning as explicit requirements. Statistical appearance or clock mismatch alone
does not establish source entropy, independence or cryptographic suitability.

The resulting observations remain subject to the recorded-state and capture-cost conditions below.
Recording a sample produces an artifact; it never turns the executing task into that artifact. Durable
capture, applicable two-node admission and authorized recovery remain required before downstream use.
Candidate readback/checks inside its own admission gate do not authorize such use; their other inputs
and execution environment remain admitted. This informative result adds no runtime entropy mechanism,
hardware experiment, cryptographic validation or change to the clock, authority or continuation contracts.

## A node-player execution game

**A node-player execution game.** Fix one finite task DAG and a finite set of compatible execution nodes.
The orchestrator and each choreographer are separate players. In compilation, nodes choose ready proposals
from first-node compiled descriptors without semantic replanning; the first checks and persists exact claims.
In interpretation, nodes derive the plan and graph themselves before choosing proposals. In hybrid, nodes
choose from compiled nonpush paths and the first interprets first-only effects.
These are nonanticipating legal policies over the same fixed graph; the mode changes neither its edges nor the
duration vector. An environment fixes arbitrary finite nonnegative
task durations before play. Each duration coordinate may be chosen separately, without a probability law, and is
learned only when that task completes.
This game uses the hidden-duration information model; evaluating payoff at a fixed realized vector does not
reveal future task durations to any player.
Admissible policies make legal decisions and eventually start every task for every finite duration vector.
Assume there exists one nonanticipating compatible-pickup policy that, on every duration history, can start
all newly ready tasks immediately while retaining slots for running tasks. There is no claim, communication,
transfer or additional publication or record overhead, and no crashes, retries or other binding resources.
Publication and record tasks represented in the DAG retain their chosen durations. Each play has finitely many
tasks, with no configured bound on their number.

For fixed durations `d`, give every execution player the same payoff `-(T(P,d) - Lk(d))`, where `P` is the joint
policy and `T` its task makespan. The recurrence of *Earliest starts with unlimited compatible capacity* in [MATH.md §14](./MATH.md#14-earliest-starts-with-unlimited-compatible-capacity) proves `T(P,d) >= Lk(d)` for every feasible profile.
The all-ASAP profile in which eligible nodes propose each newly ready task under the stated pickup policy,
the first accepts it without delay, and its executor starts immediately attains `T = Lk(d)`.
It is therefore a pure Nash equilibrium for
each fixed `d`: no unilateral deviation can raise any player's payoff above zero. It is also a global team
optimum under these premises because even a joint deviation cannot finish before `Lk(d)`. This is a direct
equilibrium proof for infinite policy spaces, not an application of
[Nash's finite-game existence theorem](https://doi.org/10.1073/pnas.36.1.48).

An optional robust outer game makes the environment an adversary with payoff
`r(P,d) = T(P,d) - Lk(d) >= 0` and gives each execution player payoff `-r`. For any duration vector `d*`,
`r(ASAP,d) = 0 = r(ASAP,d*) <= r(P,d*)` for all `P,d`. Thus `(ASAP,d*)` is directly a pure equilibrium of
the adversarial team game; the collapsed team-versus-environment zero-sum game has a saddle with minimax and
maximin value zero. The regret form also covers an empty or all-zero plan. When `Lk(d) > 0`, `T/Lk` gives the
same argument with value one. Nature is an optional outer adversary, not a substitute for the node players.

Equilibria need not be unique or efficient. For a fixed duration vector, take two independent unit tasks,
each eligible only on its own choreographer. Let both be accepted at time zero and both executors wait one
unit before starting. The makespan is two although `Lk = 1`. If either executor alone starts immediately, the
other task still finishes at time two; the orchestrator cannot reassign, duplicate or execute either pinned task.
This is an inefficient weak Nash equilibrium under the common payoff. The universal-exactness proof of [FINDINGS.md](./FINDINGS.md) instead
identifies the joint online start-time behavior required across every hidden unbounded duration vector. It does
not identify unique code, individual strategies, node mappings or an equilibrium profile. Binding capacity,
transport, failure and recovery costs of an actual CCME run lie outside this ideal game.

For interpretation and hybrid ([MATH.md §18](./MATH.md#18-interpretation-and-hybrid-semantic-simulation-and-cost)), suppose each player's admissible strategies have a bijection between
modes preserving every joint payoff and unilateral deviation for the fixed duration vector. A pure Nash
profile then transfers: an improving deviation in the image would map back to one in the source, a
contradiction. Typed-graph equivalence alone supplies no such bijection; differing admission or transport
costs can change the game. This makes no equilibrium claim for a real distributed run.

## Planned shutdown, unexpected failure and loss of all executors (informative)

**Planned shutdown, unexpected failure and loss of all executors (informative).** A node's lifecycle is
distinct from a computation's outcome. A planned shutdown follows an intentional protocol; an unexpected
crash may interrupt that protocol at any point. Neither label alone establishes global completion.
A safe planned departure closes or transfers admission and settles its outstanding obligations or hands
them to an authorized successor through recoverable records, preserving responsibility throughout the
handoff. It also resolves or fences its outstanding effect authority. Such a departure can preserve a
computation that continues elsewhere; the last worker may shut down after verified global settlement.
An intentional shutdown without these conditions can still abandon unfinished work.

After an unexpected failure, another authorized node may recover the unfinished computation from
accessible durable state or a justified reconstruction of that state. Recovering work does not require
recovering the same physical machine, and a surviving node alone does not guarantee recovery: it also
needs the required inputs, capabilities, resources, coordination quorum where applicable, and authority.
Lost irreplaceable state can make recovery impossible. Before reassignment, fence stale authority and
reconcile uncertain effects under the existing protocol; a crash does not show that an issued operation
failed or authorize repeating a publication. Recovery is an accounted obligation, not successful
settlement of the interrupted work. Eventual completion additionally requires the finite
generation and lifecycle assumptions of [MATH.md §24](./MATH.md#24-dynamic-worker-creation-and-distributed-termination-informative) and sufficient periods of service; infinitely repeated crashes
before useful progress need not terminate even when a replacement is always available.

*A closed-system cessation lemma.* Model the computation by discrete transitions. Let `A(s)` be the
set of available actors in state `s` that can execute its work or initiate recovery, including relevant
supervisors and provisioners; an idle but available actor belongs to `A(s)`. Assume every work step and
every creation or restoration of such an actor requires an actor already in `A(s)`. Exclude independent
restart mechanisms, later external intervention, and pending autonomous operations that could create
an actor or produce a computation-relevant effect without one. Then `A(s0) = empty` is absorbing with
respect to execution and recovery: no subsequent work step, restoration or such effect can occur.
Proof by induction on transitions: the base state has no actor; a work or restoration transition would
require an actor and is therefore disabled. Any remaining transition preserves the empty actor set and
cannot perform such work or effects by assumption. The induction proves the claim for every finite
continuation. In particular, an actual crash of the last available actor causes permanent cessation
under these premises. The conclusion concerns the modeled computation, not all activity in the world.

This cessation is not a proof of the settled termination defined in *Dynamic worker creation and distributed termination* in [MATH.md §24](./MATH.md#24-dynamic-worker-creation-and-distributed-termination-informative) or of successful completion.
For example, the last actor can crash with a durable task still queued: no further step is possible in
the closed model, but the obligation and missing result remain. If work was already settled, powering
off its last actor does not undo that settlement. Planned versus unexpected describes the departure;
settled, recoverable, or permanently stranded describes what remains of the computation.

The premises explain why the last currently running *worker* is insufficient. A surviving supervisor
can start a replacement; a reboot timer or a provisioning request already accepted by a provider can
restore capacity after the worker count reaches zero. Durable state can support later operator recovery,
and an issued remote operation can finish after its worker dies. These are excluded by the lemma or
must be included as actors and outstanding obligations. Zero busy workers is weaker still. Conversely,
one surviving actor is only a necessary resource for progress in this model, not a sufficient liveness
condition for every task or coordination protocol.

Actual failure must also be distinguished from suspicion. With unbounded message and scheduling delays,
any finite silence interval can arise either from a crash or from a live node whose next step or message
is delayed beyond that interval. An observer has the same received history in both cases, so silence
alone cannot certify which occurred. Chandra and Toueg's *Unreliable Failure Detectors for Reliable
Distributed Systems*, JACM 43(2), 225–267 (1996), formalizes failure-detector completeness and accuracy;
Aguilera, Chen and Toueg's *Failure Detection and Consensus in the Crash-Recovery Model* explicitly
studies recovery and storage assumptions (see the [authors' papers and abstracts](https://www.cs.cornell.edu/info/people/sam/FDpapers.html)).
These are separate models and premises, not a crash-tolerance guarantee supplied by the
Dijkstra–Scholten citation in [MATH.md §24](./MATH.md#24-dynamic-worker-creation-and-distributed-termination-informative). A detector for CCME must respect its actual failure, fencing and recovery
contract; this informative lemma implements no failover mechanism and grants no new release authority.

## Tasks, artifacts and two-node continuation (informative)

**Tasks, artifacts and two-node continuation (informative).** Fix the task boundaries of a finite pinned
semantic DAG. At that granularity a task activation may be a thread, a process, or a process grouping
threads as described above. A composite process retains its internal dependencies and simultaneous
resource demand; grouping does not make its parallel work free. A task's completion predicate states
which required internal threads, operations and effects have settled before its output is final.

An **artifact** is identified input or output data for a task, with the complete content and metadata
needed by its declared consumers: for example an input dataset, result value, file, output bundle or
checkpoint. An output may be the input of another task. For synchronization, fix a finite immutable
version with a manifest that binds the producing task and attempt, run and epoch,
input identities, content identity, format, compatibility and verification policy. Include required
transitively referenced objects. A reference alone is not the output bytes; an omitted required input
or mutable alias cannot be hidden by declaring a smaller manifest. Not every task needs a nonempty
output, and an artifact is not automatically a published package, release tag or completion record.
An external effect needs its own authoritative outcome/reconciliation evidence; a copied artifact does
not prove that an external destination committed that effect. An externally supplied initial input has
its actual source provenance and an authorized import/admission attempt, rather than a fictional producing
task. Before consuming it, the same policy uses an admission writer to persist the full immutable version
and run all checks, a distinct reader to read and recheck it, and the bound durable acknowledgment below.
For this case, source/import identity replaces producer/attempt identity; all other gate premises remain.
Identifying an input for import does not authorize consumption before this gate completes.

The declared **two-node artifact-continuation policy** applies to every artifact used to continue
computation, including external initial inputs and outputs crossing task boundaries, not just the final
completion artifact. Every artifact a task actually needs is in scope. If threads are separate tasks in
this model, their exchanged outputs are in scope too; temporary shared-memory operations wholly inside a
composite task are not automatically new task-boundary artifacts. An unfinished changing stream is not
one final immutable artifact: separately identify and gate each finite committed chunk if the consumer
contract permits chunked continuation.
This is an informative policy and conditional theorem, not a new conformance requirement or an assertion
that current single-node execution in §28 already implements two-node verification for every output.

For each artifact version `a`, use two distinct authorized compatible execution nodes, writer `W` and
reader `R`, available throughout its synchronization through acknowledged handoff. They need not both be
busy. Two thread/process identifiers or two aliases for the same node do not by themselves satisfy this
condition; the deployment's node identity and failure model remain explicit. Use these ordered stages:

1. After the producing activation meets its declared completion predicate, or the external input is
   fully acquired and identified for admission as a fixed version with its source/import identity,
   `W` commits the complete immutable artifact and manifest to persistent storage under the required
   durability and retention
   contract, waits for its durable acknowledgment, and runs every pinned required check on that exact
   committed version. Join all accepting results and durably retain an identity-bound writer attestation.
2. `R` independently reads the complete committed version and referenced contents, verifies identity,
   completeness, compatibility and writer evidence, and reruns every required check. An in-memory copy,
   a writer's success flag or a digest without the required bytes does not replace readback and checking.
3. After both check families accept, the existing authorized path durably records an acceptance and
   handoff acknowledgment bound to the artifact version, producer attempt, run/epoch and policy. `W`
   observes it before planned departure. A downstream task becomes eligible only after every required
   input artifact has such a valid acknowledged gate and all its other prerequisites hold. Its node
   retrieves and verifies the same admitted bytes and atomically materializes its complete input set
   before consuming it. Being a verifier confers no new publication, canonical-write or successor authority.

Attestations and acknowledgments are separate records bound to the immutable payload; they are not
recursive parts of their own verification input. Failed, missing, stale, interrupted or mismatched checks
or receipts do not open the gate. Receipt authenticity, content integrity, complete declared inputs,
sound checks, atomic input materialization, adequate retention and existing authority/fencing are premises.
The receipt stays valid only for its pinned identity and scope. One acknowledged immutable artifact may
serve several consumers within that scope without changing its content; each consumer still verifies its
actual inputs. A new version or changed relevant policy/input requires a new gate. Cross-run reuse requires
fresh admission under §28.5 and a gate bound to the current consuming run/epoch; an old receipt alone grants
no current authority. Preserve the original producer provenance and bind separate gate/admission records
to the current scope. No two independently
fault-tolerant storage copies, consensus or independence of checker errors follows merely from two nodes.

*Checked-continuation invariant.* Assume the initial inputs satisfy their declared admission contract
and the same gate, using source/import provenance for external inputs.
Induct over a topological order of the finite semantic task DAG. For a source, initial-input admission and
its other prerequisites establish its permitted inputs. For each later task, each incoming artifact gate
follows producer completion or identification for an authorized source/import attempt, then durable commit
and both accepting check families; all other prerequisites must also hold. Matching
identity and atomic materialization make the consumer read exactly those admitted checked versions;
sound acceptance supplies their declared artifact predicates. The induction gives this invariant for
every task that starts; the same rule gates its output before successors use it. It does not prove an
arbitrary task implementation correct, that every task starts, or that all global obligations have settled.
An artifact can be ready while unrelated work, provisioning, messages or external effects remain pending.
The final-completion policy below separately requires the complete global settlement record.

If there are finitely many required artifact versions, their producers finish with valid outputs, both
nodes are available for each gate, all required storage/communication/receipt operations succeed in finite
time, every check accepts in finite time and enabled stages receive fair service without deadlocked
resource reservations, each gate eventually opens. These are conditional progress premises, not a
universal two-node minimum or a guarantee under crashes, unsound checks or endless new artifacts. A missing
second node makes this policy wait or refuse dependent continuation; it is not proof that the computation
itself is impossible on one node. After a gate completes, one node can continue using the admitted artifact
or provision another node under its authority and resources. The next artifact handoff again needs two
available nodes; no perpetual two-node condition follows between completed handoffs. Planned departure
still respects any other handoffs or obligations involving that node and the storage-retention contract.

Charge persistence, readback, transfer, both check families, receipt operations and shared capacity in the
expanded execution graph. Each artifact gate is a prerequisite of its consumers; an independent artifact
gate or task may overlap it only when resources and dependencies permit. Parallel check maxima apply within
eligible check phases, not to the whole pipeline. Modeling these gates does not bypass the task DAG rule,
create new semantic work in a completed epoch, or replace §28.5's existing authenticated output transfer
and §28.6's authority/recovery rules. No runtime replication, thread executor or new hardware result is claimed.

## Nodes as artifact groups (informative)

**Nodes as artifact groups (informative).** This execution-theory model has two primitive entity kinds:

- A **task** is a declared computation activation represented by a thread or process. A process may group
  threads, with sequential, parallel or mixed internal work. Its internal dependencies and simultaneous
  resource demand remain part of the model. Horizontal and vertical scaling describe changes to the
  realized resources and placement; neither is determined or universally optimized by the process/thread label.
- An **artifact** is identified input or output for a task, including the content, metadata and provenance
  required by its declared use. An output can become another task's input. Runtime images, executable code,
  configuration, checkpoints and descriptions or authorized handles of resources can also be artifacts
  consumed by provisioning or execution tasks. Describing a resource does not supply or authorize it.

Tasks and artifacts are distinct entity kinds: write `T ∩ A = ∅` for the model's typed task and artifact
sets. A task's description, code, inputs, finite checkpoint or execution history can be **recorded as
artifacts**; the task itself never becomes an artifact. This is a representation relation, not entity equality:
even a complete capture of the declared finite task state is an artifact representing that state,
never the computation activation itself. Different activations or attempts may use the same
immutable code or captured state; sharing those bytes does not identify the tasks. A manifest
describing a group of threads is likewise distinct
from the composite task that performs their work. This distinction applies to these theory entities;
it does not rename serialized task descriptions used by the concrete execution protocol.

Restoring captured state creates or resumes a task activation under an explicit identity and recovery
contract. Any claim of equivalent continuation requires a consistent capture containing all required
state and inputs, compatible execution, and correct treatment of pending effects, dependencies, authority
and fencing. Artifact admission and two-node checking still apply, and a successful checkpoint alone
does not establish that contract or physically exactly-once effects. Code that has never executed, a
checkpoint awaiting restoration and a recorded completed execution are all artifacts without being an
active task. The model does not claim that arbitrary live processes can be fully captured or resumed.

*Recorded state, future choices and capture cost.* A captured state or history describes a declared
execution boundary; it is not the live activity of executing the task or an automatic record of every
future event. The task/artifact distinction holds even for a deterministic task. It does not imply that
finite states cannot be encoded or that a deterministic program's future cannot be represented or computed.

In a closed deterministic model with complete initial state and fixed transition rules, all future
inputs and scheduling choices must also be fixed or determined by those rules. Induction over the
transitions then gives one trace. A deterministic pseudorandom generator fits this case: its full state,
algorithm, relevant implementation semantics and call order determine its output sequence. Unknown state
or a seed omitted from a capture is missing information; it is not new nondeterminism in that complete
model. Fresh entropy, future messages, clock/device observations or unfixed scheduling choices that affect
the result are additional inputs or choices. If they remain open, the captured execution model is not
fully determined. A fixed software configuration alone does not fix those inputs. The
[Python random documentation](https://docs.python.org/3/library/random.html) distinguishes deterministic
pseudorandom generators with state capture/restore from operating-system-provided randomness; the
[Linux randomness interface documentation](https://man7.org/linux/man-pages/man7/random.7.html) describes
environmental entropy used to seed its generator. These examples do not establish a physical randomness
or cryptographic guarantee for the execution model.

*Artifact-only determination limit.* Suppose two admissible execution histories have the same captured
artifact `a`, but the next required result is `r_0` in one and `r_1 != r_0` in the other because a relevant
choice is absent from `a`. Any single-valued reconstruction `f(a)` returns the same value for both and
therefore cannot equal both results. Thus `a` alone does not uniquely determine that result. Guessing does
not give a guarantee of exact reconstruction in every admissible history. This is an information limitation
relative to the capture, not a theorem that every task is unpredictable, that every state capture is
incomplete, or that prediction must execute the original computation at its original cost. Even if a
future is determined, deriving and materializing its values may require computation; no universal lower
bound on that computation follows from the task/artifact type distinction.

For a replay claim, let the modeled transition be `s_(i+1) = F(s_i, u_i)`, deterministic once its complete
state and relevant input/choice `u_i` are supplied. A consistent checkpoint of `s_k` and an ordered,
complete, integrity-protected log of `u_k, ..., u_(m-1)`, together with matching transition semantics,
determine `s_m` by induction. Record outcome-relevant external observations and ordering choices.
Record random draws too, unless retained deterministic generator state, semantics and call order suffice
to derive those draws. The replay still executes
transitions as tasks; the checkpoint and log remain artifacts. Their availability, applicable two-node
admission, retention, authority and correct recovery/fencing are separate premises. Agreement of modeled
state is not by itself a guarantee of identical wall-clock behavior or safe repetition of external effects.
An unrecorded choice that is not otherwise determined cannot be recovered uniquely from the earlier
artifacts. Recovery establishes the state justified by the checkpoint and retained log, not automatically
the exact machine state at the instant of an unexpected failure.

Capturing a newly produced value is work. Account for any required observation, consistent snapshot,
serialization, durable write, transfer, readback, checks and acknowledgment as stages with real dependencies
and shared-resource demand. The new value must exist before its recorded bytes are committed; dependent
continuation still waits for the artifact gate. Candidate readback and checking within that gate do not
require the candidate's gate to have already opened and do not authorize downstream use. Their required
execution environment and other inputs remain admitted. The same rule applies to captured random outcomes.
If a required bottleneck must newly persist `b > 0` bytes and has service rate at most finite `R > 0` bytes per
unit time, that persistence interval is at least `b/R > 0`; a causal path containing it inherits that bound.
This lower bound assumes those bytes actually cross that bottleneck. It does not apply to merely naming
an already available artifact or to a model that deliberately abstracts the operation to zero cost.
Add stage times only where they are sequential; permitted overlap uses the expanded dependency graph and
capacity constraints. Capture can overlap unrelated computation, so positive capture work need not cause
an equal increase in total makespan. Neither a universal fixed capture delay nor cost-free capture follows.

A **node** is a derived group of artifacts providing an execution environment for tasks; it is not a
third primitive entity kind. Represent a node assembly by a finite versioned manifest `G` of identified
artifact versions and required references. The manifest and its binding records are themselves artifacts.
They specify the runtime/code, configuration, required state and the resource bindings needed by the
declared task class, including the operational node identity, compatible capacity, authority and failure
model. The group is usable only when its required artifacts are present and admitted, its bindings resolve
to actual available resources, and its execution and authority premises hold. A bag of inert files is
not, merely by being grouped, an available executor. A manifest's claim of capacity or authority must be
validated against the deployment; it does not create capacity, credentials or permission.

This is a representation of execution resources within the model, not a claim that physical hardware is
created by a data description. A machine, processor, OS-managed environment or device may realize the
assembly's declared bindings. The OS is not additional hardware capacity. A processor and its containing
machine, or overlapping assemblies, must charge shared physical capacity to the same resource pool.
Provisioning, mounting, loading, transfer, checking and teardown are actual tasks or accounted operations
with their own inputs, dependencies, costs and effects; grouping artifacts does not make them free.

Artifact membership does not define node distinctness. Two different manifests, versions, paths or
process/thread identifiers may describe the same operational node. Two active nodes may share immutable
runtime artifacts while having distinct authorized instance bindings. Disjoint artifact sets are neither
necessary nor sufficient for the two-node policy's distinct writer and reader. That policy still requires
two distinct available authorized compatible execution instances under the declared identity model;
independent failure domains or independent storage copies require additional premises. Updating an
assembly does not automatically create a new operational identity or a second unit of capacity. Preserve
§28's authenticated identities, authority, fencing, receipt scope and recovery rules when realizing a group.

Every artifact used by a provisioning or execution task to continue downstream computation remains
subject to the preceding continuation policy. Within a candidate artifact's own admission gate, the
writer and reader can perform the declared readback and checks on that candidate before its gate opens;
otherwise no gate could complete. Those bounded verification operations do not authorize downstream
use of the candidate. The verifiers' runtime, configuration and other required input artifacts are
already admitted under the applicable policy. A changed consumed version requires a new applicable gate;
a grouping label cannot hide an input or turn an old receipt into current authority.
The initial availability of admitted runtime assemblies and two authorized compatible verifiers is an
explicit initial-state premise. It is not derived
by making those same first verifiers check the artifacts needed for their own creation. Any construction
of that initial state needs a separately justified bootstrap contract and resources; this definition adds
no admission exemption or self-authorizing bootstrap. Subsequent provisioning and restoration must satisfy
the existing artifact gates and authority rules. A surviving node can provide another only when it can
actually obtain the admitted artifacts, authorized distinct instance bindings and adequate capacity.

*Representation lemma.* Fix a task/artifact execution model with declared operational nodes. Replace
each node reference by a manifest and binding records identifying exactly that node's realization. Assume
these records preserve all task semantics, artifact identities, readiness/gates, dependencies, durations,
resource-pool constraints, compatibility, availability, authority and allowed failure/restoration transitions.
If construction or transfer adds work, it must already be charged in both models. Decoding the records
recovers the original operational node and constraints; aliases decode to that same node, not an extra one.
Then the two presentations have the same feasible execution traces and makespans after encoding/decoding
references. Proof: corresponding initial states satisfy the same premises. For each step the enabling
conditions, resource use, duration and resulting task/artifact state agree by assumption. Induction maps
each finite trace forward; the inverse decoding gives the reverse map. Hence the finite-prefix safety
and scheduling statements transfer. Infinite progress transfers only when the correspondence also preserves
the stream theorem's fairness and non-Zeno premises. This is conditional representation equivalence, not
a speedup theorem or a proof that arbitrary artifact groups can run tasks. Missing runtime, stale authority,
unavailable capacity or counting two aliases as distinct nodes or independent capacity violate its premises.

## Perfect distributed system: two concurrent checkers per logical node (informative)

**Perfect distributed system: two concurrent checkers per logical node (informative).** Here "perfect
distributed system" names a declared ideal checking profile. Its logical service nodes are represented
by actual execution nodes under the artifact-group realization premises above. The name does not assert
unconditional correctness, fault tolerance or optimality, and the profile is stronger than requiring two
nodes only at artifact handoffs or two nodes somewhere in an ongoing service.

For each logical node `ell` and admitted membership epoch `e`, fix a finite required set `M_ell(e)` of
at least two distinct execution nodes. The default realization is exactly two; it minimizes the required
checker count under this rule, not every possible latency, cost or fault-tolerance objective. Let
`C_ell,e(s)` be the members of that fixed set that are actually authorized, compatible, running and
participating in the current checking and mutual-monitoring protocol in execution state `s`. Define
the represented logical node's activity by

`Active_ell(s) iff Enabled_ell(s) and C_ell,e(s) = M_ell(e)`,

where `Enabled_ell(s)` means its current membership is admitted and its service has not been disabled.
Here `e` denotes the current epoch of the particular logical node. Let `L(s)` contain exactly those
logical nodes whose activity predicate is true. It follows that

`for every s and ell in L(s): |C_ell,e(s)| >= 2`.

Thus one active logical node is always represented by at least two concurrently running checking nodes.
Running means live protocol participants with actual resource bindings and service, including legitimate
waits for inputs; an inert copy, a stored receipt or a standby that never participates does not count.
Their checking executions may overlap when dependencies and capacity permit. Concurrency does not mean
simultaneous instructions, equal start times or exact physical clocks. Distinctness uses operational
instance identities, not merely two manifests, threads or aliases, and does not imply independent failures.
The invariant covers actual states throughout the active interval, including replacement; periodically
observing two members or collecting two receipts does not prove continuous availability.

*Pair-activity lemma.* If any required member stops running or participating, then it is absent from
`C_ell,e(s)`, so that set differs from `M_ell(e)` and `Active_ell(s)` is false. In particular, a default
pair represents one active logical node only while both members participate. One surviving checker is
not an active realization of that logical node by itself. This is a consequence of the declared activity
definition, not a proof that the pair stays active despite failures. Extra standby members cannot
silently replace a missing required member in the same pinned decision.

Both members of the default pair continually run the mutual-monitoring protocol, exchanging authenticated
activity/progress evidence bound to their identities and current membership. "Continually" means an
ongoing scheduled protocol with actual service and permitted waits, not infinitely frequent probes.
The monitoring policy states its probe, response and expiry rules and charges their work and communication.
Actual activity is distinct from an observer's knowledge: a receipt proves neither that its sender is
still running now nor that a silent peer has crashed. The preceding failure-detection limitation applies.
Missing, expired or suspect evidence cannot supply positive current permission under that policy; a
conservative refusal can also occur while both peers are alive. Instantaneous, globally known inactivity
would require an additional observation/oracle premise, not just mutual heartbeats. Inactivity does not
simultaneously stop the survivor, revoke already-issued external effects or establish settled completion;
existing fencing, recovery and outstanding-effect accounting remain necessary.

For each proposed logical transition, pin the logical-node identity, preceding admitted state, complete
input identities, immutable candidate state/output bytes, run/epoch, membership and check-policy version.
The designated checking set is the complete required set `Q = M_ell(e)`, fixed before checking begins.
Each independently reads that same identified candidate and performs its required checks; no checker
may replace its checks by copying another's verdict. Checks without dependencies between them may run in parallel on adequate
capacity. Admission requires all designated checks and their authentic, identity-bound receipts to accept,
as well as all existing artifact, authority and effect gates. Rejection, absence, interruption, mismatch
or stale membership cannot authorize admission. Removing a nonresponding member does not turn the old
incomplete decision into success; a replacement decision needs a fresh authorized scope and its own checks.
The existing fenced admission authority selects at most one successor for each admitted predecessor;
parallel checks do not themselves supply that serialization or authority.

*Checked-node representation theorem.* Write `x` for the preceding logical state, `y` for the candidate
state/output and `u` for the complete pinned inputs and identity context. Assume each initial admitted
logical state satisfies its declared invariant `J`, and joint acceptance of the designated checks is
sound for a predicate `P(x, u, y)`: acceptance implies `P(x, u, y)`. Assume that `J(x)` and `P(x, u, y)` imply
`J(y)`, including any required output validity. Under the preceding identity, admission and realization
premises, every admitted logical state satisfies `J` and every admitted transition satisfies `P`.
Proof: the initial state establishes the base case. An admitted successor has the same identified
predecessor, inputs and candidate that the designated checkers accepted. Authentic receipts and joint
soundness establish `P`; preservation then establishes `J` for that successor. Induction along each
admitted state history proves the claim. Cross-node dependencies still require their actual artifact
gates. The proof concerns admitted states and declared predicates, not unchecked internal activity.
Two matching verdicts alone do not establish soundness: both checkers can share the same erroneous rule.

This profile retains the ordered commit, readback and acknowledgment stages of the artifact-continuation
policy. Parallel logical-transition checks do not remove those dependencies or permit consumption before
an artifact's gate opens. A realization may fill several roles only when their actual ordering, identity,
authority and capacity requirements hold. Charge all additional execution, checking, transfer, storage
and membership operations in the expanded graph; representation adds no free capacity or speedup.

Uninterrupted logical-node activity is a separate deployment premise with an explicit failure model.
Losing one required member makes the aggregate inactive, preserving the conditional two-checker invariant
while breaking uninterrupted availability. Planned replacement needs overlapping admitted members,
retained state and fenced membership changes. Resumption requires authorized recovery and revalidation;
a changed required set needs a newly admitted membership epoch, not deletion of a missing check from
an old decision. A guarantee of uninterrupted activity across failures needs adequate redundancy, fault
restrictions and recovery guarantees. Eventual admission also requires valid candidates, checks that
accept them in finite time, successful finite communication and storage, available designated members
and fair service. Soundness alone permits rejection or waiting
forever. Indefinite service additionally retains the following stream theorem's resource and non-Zeno
premises. This representation theorem alone does not establish cessation only after total node loss.

For `m` simultaneously active logical nodes, `sum_(ell in L(s)) |C_ell,e(s)| >= 2m` counts assignments.
Pairwise-disjoint checking sets imply at least `2m` distinct execution nodes. Without that extra condition,
the per-node lower bound alone gives no `2m` bound on distinct nodes. Shared sets can use fewer distinct
execution nodes, subject to all actual capacity and concurrency requirements;
one instance cannot be counted twice within a single logical node's set. The logical service layer and
its execution realizations are distinct levels of this model. It does not recursively require two new
nodes for every checker. Already admitted verifier runtimes and resources supply the explicit bootstrap
premise above; mutual checking cannot establish that premise from nothing. This informative theorem
implements no replication mechanism and changes no §28 conformance requirement. It supplies no perfect
failure detector, Byzantine agreement, energy source or removal of random inputs.

## Distributed systems and indefinite finite-task streams (informative)

**Distributed systems and indefinite finite-task streams (informative).** In this execution-theory
model, a distributed system consists of tasks and their input/output artifacts. Artifact groups provide
the nodes that execute tasks and pass admitted artifacts to dependent tasks, under the realization
premises above. A task activation can be a thread, a process with one or more threads, or a composite
represented by its internal task subgraph and actual resource demand. Sequential, parallel and mixed
execution all fit this model; grouping does not remove dependencies or multiply available capacity.

A pipeline can overlap tasks and artifact gates only where their actual dependencies and shared resources
allow it. A task consumes complete admitted inputs, performs its declared computation, and produces its
identified outputs; task completion and admission of those outputs are separate stages. Every consumed
artifact uses the preceding two-node policy, including source/import admission for an external input.
The final global completion record has the additional closed-admission and obligation-accounting premises
below. These theory definitions add no runtime backend, replication mechanism or new release authority.

*Finite task premise.* In the following model each admitted task has finite input/state and a finite
computation to its declared completion once its prerequisites and sufficient service are supplied.
Composite completion includes its required internal work and accounted effects; finitely many instructions
alone do not make an unbounded wait, retry or handoff finite. Successful finite storage, communication,
verification and settlement are separate premises. Finiteness is a contract to establish for this model,
not a theorem that arbitrary processes or threads halt. A long-running computation may instead expose
finite bounded-step activations with explicit continuation-state artifacts if pausing, resuming and all
relevant effects preserve its semantics. Completing such a slice does not mean its enclosing computation
has completed or produced a final answer; a nonterminating algorithm is not made terminating by slicing it.

*A productive stream theorem.* Consider a separate ongoing service, rather than one finite CCME run.
Let `B_1, B_2, ...` be an effective sequence of nonempty finite task batches. Each batch has a finite DAG
including its actual required operations and artifact gates. Its inputs come from finitely many earlier
batches or explicitly admitted external sources, with no dependency on a future batch; external inputs
needed by each batch become available after finite time. Finite batch size and preceding indices give
finite dependency ancestry for every fixed batch. Required task boundaries, inputs, effects and completion
predicates are fixed before that batch executes. A generator must produce and admit each next batch in
finite time when its preceding requirements have settled; merely naming an infinite set of tasks does
not supply an effective generator or usable input data.

Assume throughout the actual execution that each task finishes successfully with valid outputs after
finite service, each required artifact gate has two distinct authorized compatible nodes available through
handoff, and required storage, communication and receipt operations succeed in finite time. All pinned
checks accept in finite time. Tasks, gates, admission and any necessary replacement/provisioning receive
fair service with eventual compatible capacity, no deadlock and no unbounded retry or wait. These are
wall-clock progress premises as well as finite-work premises. They include enough state, storage, energy,
retention and authority for every finite prefix, and exclude planned cancellation or a terminal input
failure. Storage may be reused only after every consumer and recovery obligation permits reclamation;
an ever-growing archive requires correspondingly growing capacity. Two nodes need not remain continuously
available between completed gates, but a survivor must actually be able to obtain the second verifier for
each later gate. A surviving actor alone does not establish any of these conditions.

Then every finite prefix `B_1, ..., B_n` completes and admits its required outputs at some finite time
`t_n`. Proof: the first batch has finitely many admitted inputs and a finite acyclic expanded graph.
Topological induction, finite successful stages and the service premises complete its tasks and gates.
Suppose the first `n` batches have completed. The generator/admission for the next batch and its finite
external inputs become ready in finite time. Its earlier-batch inputs are available with the required
retention and current-scope admission; the same finite-graph argument completes batch `n + 1` and its gates.
Induction proves the claim for each natural `n` along the actual execution. Later batches may overlap
where allowed, but cannot starve a fixed earlier batch. The proof claims neither a uniform latency bound
nor a finite time at which the entire infinite service is completed.

For continuation over unbounded physical time, additionally exclude Zeno behavior throughout the execution:
only finitely many modeled task, artifact-gate, admission and batch start or completion events may occur
in any bounded wall-clock interval. In particular, batch completions are locally finite. This implies
that the first times `t_n` at which the first `n` batches are all complete are unbounded. The converse is
insufficient when batches can complete out of order: slowly finishing odd batches could hide infinitely
many even-batch completions in a bounded interval. Restricting only batch completions is also insufficient
for the whole execution: infinitely many early task or gate completions could be hidden in unfinished
batches whose last tasks finish later. Sequential batches with a common positive lower bound on elapsed
duration and finitely many modeled events per batch supply one sufficient non-Zeno model, but that
restriction is not required in general. Merely
positive finite durations are insufficient: sequential durations `2^-n`, for `n >= 1`, have prefix totals
`1 - 2^-n < 1`. That idealized summable-time construction is excluded, not a method of finishing infinite
work on a physical machine. With the execution-level non-Zeno premise, the theorem describes unboundedly
many completed finite batches and tasks over unbounded time. It does not compute a noncomputable sequence
or an arbitrary infinite object to completion. Fair progress can also coexist with an unbounded queue and
no uniform response bound.

## Perfect distributed system start theorem (informative)

**Perfect distributed system start theorem (informative).** Fix an already bootstrapped active logical
node whose required membership is the concurrently running pair `M = {a, b}`. Both runtimes, initial
state and authority are admitted under the preceding contracts. Either member is authorized to originate
a finite startup request through the existing admission path. The request pins a service/start-slot
identity, the current epoch, an effective stream generator with a finite description, its initial state,
the initial input/admission contract and the checking policy. It describes how finite work is generated;
it need not contain all future inputs and does not encode an arbitrary infinite dataset by naming it.

One member may be the sole request originator. A separately originated request from the other member is
not a prerequisite for trying to start the workload. Both members still independently check the same
pinned request and initial finite workload candidate, with `Q = M`, before authorized durable admission.
The initiator cannot substitute for the second checker or acquire new canonical-write/publication
authority by submitting a request. This starts a new workload on an existing checking service; the
bootstrap, monitoring and request construction are already computations. It is not a construction of
the first computation from an inactive or empty system.

Assume a valid request is submitted for an available start slot, both members remain participating,
the first nonempty finite-DAG batch is generated in finite time, and its initial inputs and compatible
capacity become available in finite time. Required delivery, artifact gates, accepting checks and
durable admission succeed in finite time. Enabled startup and execution
stages receive fair service without deadlock or cancellation. Then a request from either single member
suffices for the first finite batch to start in finite time. Proof: request construction, delivery,
checking, admission and first dispatch form a finite dependency graph with successful finite stages;
topological induction reaches the first start. If the generator and subsequent execution also satisfy
the productive-stream and execution-level non-Zeno premises, every finite batch prefix completes in
finite time and those completion times are unbounded. A mere attempt does not imply successful admission
or indefinite progress, and startup neither starts infinitely many tasks at once nor finishes an infinite
computation. Later batches retain their required pinned plans and admission epochs.

The existing serialized, fenced authority admits at most one startup for a given start slot and epoch.
Repeated requests naming the same candidate refer to that same decision; competing candidates need the
declared arbitration policy. An admitted startup is not a promise that a command or external effect is
physically executed exactly once; retries and uncertain outcomes retain their recovery rules. The
one-originator result supplies no leader-election or consensus algorithm. In a strictly request-triggered
initial state with no pending/admitted request, external trigger or automatic-start path, zero requests
cannot enable startup. Only in that declared model is one originator minimal. One initiator is sufficient
while two checking members remain required; a lone survivor does not satisfy this theorem's premises.

## Logical-node creation on a shared checker pair (informative)

**Logical-node creation on a shared checker pair (informative).** Extend this profile with an authorized
finite child-creation operation. An active logical node must be able to invoke that operation under its
declared provisioning contract; this capability and its resources are additional premises, not consequences
of having two members. Either member may originate the creation request, and both check it. The request
pins a new logical-node identity, initial state, runtime/configuration/input identities, resource bindings,
membership epoch, authority limits and a unique creation/start slot. Logical children may reuse the
parent's exact two checking instances, so `M_child = M_parent = {a, b}`. A child has its own admitted
logical state and decision scope; it is not another alias to count as additional execution capacity.

The already admitted pair checks and admits the child's required artifacts under an authorized creation
scope, prepares its finite logical context, and validates its initial state and membership before enabling
its service. These candidate checks do not require the child to be active beforehand. Reusing immutable
artifacts or the same pair does not reuse a parent receipt as current child authority; required fresh
admission and identity-bound checks remain. Both instances must actually participate in each child's
checking and mutual-monitoring protocol. Parent and child work share the same physical resource pools;
creation must preserve the service and outstanding obligations promised to the parent. A partial or
failed attempt does not justify declaring an active child. Uncertain admission or effects require
reconciliation: a reported error does not prove that no child became active. Actual recovery, cleanup
and effect obligations remain.

Assume valid authorized creation requests, both members remaining participants, retained inputs/state,
sufficient shared resources, successful finite preparation/checking/admission stages and fair service.
Then each requested child is admitted in finite
time by the same finite-stage argument as startup, and is active when its admitted membership is enabled
and both members participate. For recursive creation, require each admitted child to receive the explicit
capability and resources to invoke the same operation within its own authority. Given an effective sequence
of valid requests whose parents are already admitted, induction establishes each fixed finite prefix of
child admissions. Parentage alone grants no provisioning authority. Infinite creation additionally needs
per-prefix resource supply, fairness and execution-level non-Zeno behavior; it does not finish infinitely
many creations in finite time or silently extend a completed semantic plan.

For `n >= 1` simultaneously active logical nodes, including the original parent, all assigned exactly
the same pair, `sum_ell |M_ell| = 2n` counts memberships while `|union_ell M_ell| = 2` counts execution
instances. Logical contexts may share scheduled service; they cannot all claim the pair's full capacity
at once. Checking work, queueing, retained state, communication and energy remain charged, and retaining
ever more contexts may require ever more storage even while the instance count stays two. No uniform
response bound or speedup follows. If either required shared member becomes inactive, every logical node
depending on that pair is inactive under the pair-activity definition. Separate logical identities do not
provide independent failure domains. These theorems add no runtime node-creation or startup implementation.

*When does continuation cease?* Finite tasks alone do not prove that only loss of all nodes can stop a
system. A finite workload can complete with every node alive; an ongoing service can be intentionally
stopped; available nodes can wait forever on missing inputs, deadlock, lose storage or authority, or be
unable to supply the second verifier at the next artifact gate. Each example violates a specific
productive-stream premise. If a process never finishes its declared task, the finite-task premise itself
fails. Turning an unseeded prerequisite cycle into a pipeline does not resolve it.

A restricted only-total-loss corollary can be stated for a separately justified deployment policy.
Let `A(s)` include every available actor capable of work or restoration, as in the closed-system cessation
lemma above. Suppose the policy admits endlessly productive work, permits no planned stop, and preserves
all the progress and non-Zeno premises for every continuation in which `A(s)` never becomes empty. In
particular, any survivor must retain the authority, state and resources to restore the two-node gates;
this restoration property is an additional assumption, not supplied by node count. Exclude independent
restart and autonomous late effects after `A` becomes empty. If progress permanently ceases, `A` must
become empty at some finite time: otherwise the productive-stream theorem gives arbitrarily late completed
prefixes, contradicting cessation. Once empty, the earlier induction makes it absorbing. Only if the allowed
transitions make crashes the sole way to empty `A` can this be called cessation by unexpected total-node
loss. Planned total shutdown has the same absorbing result when allowed. This is a conditional model
corollary, not a universal distributed-systems theorem, and cessation with stranded work is not completion.

The distinction between safety and eventual progress is developed in Owicki and Lamport,
[*Proving Liveness Properties of Concurrent Programs*](https://lamport.org/pubs/liveness.pdf), especially
its introduction and fairness discussion. That reference supplies a framework for liveness reasoning,
not a guarantee that this deployment meets its premises. The stream theorem above is an induction over
finite prefixes. It does not contradict the finite ranked-activation termination theorem of [MATH.md §24](./MATH.md#24-dynamic-worker-creation-and-distributed-termination-informative), whose
closed finite-generation premise excludes this productive infinite stream. In CCME, new semantic work
still requires a new pinned plan and admission epoch; composing finite runs into a service never silently
widens a completed run, reuses an old receipt as current authority, or makes a cyclic hard-prerequisite
graph executable. No infinite runtime execution, hardware measurement or new scheduler is claimed.

*Persistent two-node service ("perfect mobile," informal terminology).* Here "perfect mobile" names an
ideal persistent computation service, not a thermodynamic machine or a claim of optimality. Under the
productive-stream and execution-level non-Zeno premises above, every finite prefix completes in finite
time and the prefix-completion times are unbounded. There is no final batch completing the infinite
service. This is a direct corollary of the batch induction, not a claim that arbitrary tasks terminate.
All necessary energy, state, inputs, capacity, authority and retention remain supplied for each prefix.

An ideal model witnessing this behavior keeps two authorized compatible nodes available, processes
successive finite batches and their checked handoffs, and allows at least one reference-time unit between
successive batch starts. Each batch has finitely many modeled events and finishes in finite time under
the stated premises; sequential service therefore satisfies non-Zeno behavior. The batches may compute
a deterministic sequence, so fresh randomness and exact cross-node clock synchronization are unnecessary.
Resource supply over every finite prefix is an assumption, not a construction from finite free resources
for all time. This externally supplied ideal execution is consistent with energy conservation above.

Continuous two-node availability is a stronger, separate deployment condition. Let `N(s)` count distinct
eligible available execution nodes, rather than busy processors or all recovery actors in `A(s)`. The
condition `N(s) >= 2` throughout an open service is not implied by the per-handoff two-node gate. One
crash from exactly two nodes leaves one survivor and refutes an unconditional continuous-two-node promise.
Planned departure can require an overlapping eligible replacement; unplanned losses need an explicit
fault restriction or sufficient redundancy and recovery guarantees. Changing logical membership or
declaring a logical shutdown does not make separated machines stop simultaneously.

The only-total-loss corollary above describes permanent cessation only under its additional policy and
closed-system assumptions: every continuation in which `A` never becomes empty preserves all
productive-stream and non-Zeno premises, and empty `A` admits no independent restart or autonomous late
effect. Under those premises, permanent cessation implies that `A` becomes empty at some finite time;
once empty, no later modeled work, restoration or computation-relevant effect occurs. This is an
eventual-cessation equivalence, not a claim that the last batch completion and total node loss have the
same timestamp. It accounts for every capable work/recovery actor, not only workers;
it neither promises that every prefix finishes before a finite total-loss event nor turns stranded work
into successful completion. Individual tasks can finish while the service and its nodes continue.
More nodes alone imply neither more entropy nor faster task completion: a serial critical path can
leave elapsed time unchanged, and additional coordination can add cost. Any scaling claim retains the
declared work, dependency, capacity and cost premises of the bounds of the dispat theorem in [MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph). This terminology adds no
runtime liveness guarantee, continuous replication requirement or perpetual-motion claim.

## Two-node durable completion handoff (informative)

**Two-node durable completion handoff (informative).** The per-artifact policy above includes intermediate
outputs; the following stronger finalization policy additionally establishes global settlement. A deployment
may require two distinct,
authorized, compatible verifying nodes for a planned completion handoff: a writer `W` and a reader `R`.
Both remain available from the start of finalization until the completion record has been safely handed
off and acknowledged. Available does not mean continuously busy. This is a requirement of this declared
handoff policy, not a universal lower bound for computational termination. The two-node requirement ends
at that handoff; one node or no nodes may remain afterward, subject to the declared storage-retention
contract. Here “planned” or “expected” termination names this intended protocol outcome, not a claim
about a stochastic expected stopping time.

Fix a finite, immutable completion payload and manifest `S` for one identified run and admission epoch.
Verification attestations and handoff receipts are separate durable records bound to `S` and the epoch;
they do not mutate `S` or become recursively required contents of their own verification input. “All data”
means every datum required by the declared completion, verification and recovery contract: inputs and
outputs, the task and result identities, terminal outcomes, the accepted event frontier, and evidence
accounting for messages, callbacks, provisioning, retries, leases and external effects. Include the
complete transitive contents of any referenced objects, with an unambiguous manifest and identity.
Unrelated machine memory need not be copied, but an omitted required object is not a complete record.
A digest identifies content under the stated integrity assumptions; it does not prove completeness or
the truth of the recorded claims. Close admission for this epoch and establish a consistent global
settlement record using the preceding obligation accounting and effect reconciliation/fencing rules.
A snapshot of local idle states, or of a changing set of files, cannot substitute for that evidence.

The storage contract must make an acknowledged committed record survive the writer's planned shutdown
and remain independently readable for the required retention period. Persist the content, manifest and
commit/finality metadata with the required ordering and atomicity before treating the record as durable.
A write-call return, a volatile cache or two machines alone does not establish that contract. Pin one
finite nonempty family of terminating checks and its versions and inputs. Their joint acceptance must
be sound for the declared completion predicate, including the required settlement evidence; require
completeness as well if the contract promises acceptance of every valid record.

Use the following ordered protocol:

1. `W` writes all of `S` to persistent storage and waits for the storage contract's durable commit
   acknowledgment. It runs every required check on that exact committed record, joining all check
   results, and durably records its successful verification bound to `S` and the epoch. A failed,
   missing, interrupted or mismatched check does not authorize a successful handoff.
2. `R` reads all of `S` and its referenced contents from the committed persistent representation,
   verifies the manifest, identity and writer evidence, and independently reruns every required check
   on that same record. It does not accept the writer's in-memory state or a claim that checks ran as a
   substitute for its own reads and checks. Both nodes may run their check branches in parallel when
   compatible capacity and the checks' dependencies permit; both joins are required.
3. After all reader checks accept, record the reader's acceptance and handoff acknowledgment durably,
   binding the same record, epoch and verification policy. The writer observes that exact acknowledged
   handoff before its planned departure. Recording uses the existing authorized writer/receipt path;
   being the second verifier does not confer canonical-write, publication or successor authority.

*Conditional safety and progress.* At each stage, retain the immutable record identity, complete
settlement evidence, closed admission and accessible durable contents. Induction over the ordered
stages shows that a successful handoff has the writer's complete durable record and both complete
accepting check families on that same record. Sound acceptance establishes the declared predicate;
the closed-epoch and fencing premises prevent a hidden obligation from invalidating it afterward.
The storage premise preserves the record through the writer's planned departure. This proves a safe
completion handoff under these premises; counting two nodes or duplicating unsound checks proves none
of them. If both nodes stay available, every required storage/communication/receipt operation succeeds
in finite time, every check accepts after finite time, and enabled stages receive fair service, the
finite protocol reaches its handoff for a valid record. Otherwise successful handoff is not guaranteed:
a crash, failed check or unavailable storage requires refusal or separately authorized recovery. Safety does not
imply termination under perpetual faults, and this is not a two-node consensus or crash-tolerance proof.

After handoff, one surviving node may start processes or request additional nodes if it has the required
authority, state, compatible capacity and provisioner access. One does not guarantee successful creation
or unlimited resources. That later provisioning is a separately accounted operation; a completed epoch
is not silently reopened. New semantic work requires a new admitted/pinned plan under CCME. A creation
request already pending and capable of reactivating the supposedly completed epoch would instead be an
outstanding obligation, preventing its completion claim. No requirement for two nodes continues merely
because of this completed handoff; a later artifact handoff under the policy above again requires its two
verifiers. No automatic replication or recursive-provisioning feature is implemented here.

All persistence, acquisition, transfer, checking and acknowledgment costs remain charged. The parallel
verification maximum of [FINDINGS.md](./FINDINGS.md) applies separately to each eligible check phase; the full ordered handoff
also includes its intervening persistence/read barriers and final acknowledgment. Overlapping phases or
contended capacity require their actual combined graph. The distinction between consistent global state
and local observations is developed by Chandy and Lamport, [*Distributed Snapshots: Determining Global
States of Distributed Systems*, TOCS 3(1), 63–75 (1985)](https://www.microsoft.com/en-us/research/publication/distributed-snapshots-determining-global-states-distributed-system/).
Persistence properties are a separate storage obligation; see Pillai et al., [*All File Systems Are Not
Created Equal: On the Complexity of Crafting Crash-Consistent Applications*, OSDI 2014](https://www.usenix.org/conference/osdi14/technical-sessions/presentation/pillai).
These references do not turn this informative policy into a new runtime implementation, hardware result,
physical exactly-once guarantee or transfer of release authority.

## Integer rewards, ticks and a stopped equilibrium (informative)

**Integer rewards, ticks and a stopped equilibrium (informative).** A node may be modeled as a player
and one local action as a tick. Its integer points are rewards assigned by declared game rules, not
automatically elapsed-time savings, remaining work or evidence that a compiler improved. This is a
separate model from the hidden-duration execution-policy game above.

*A bounded-progress tick lemma.* Fix a closed transition system with initial state `s0`. Suppose there
is a global integer potential `Phi(s)` with `Phi(s) <= B` for a fixed finite integer `B`. Every tick
leaves the potential unchanged or increases it; call a strictly increasing tick a progress tick.
Suppose at most `Z` non-progress ticks occur over any admitted play, for a fixed finite integer `Z >= 0`.
Then every play has at most

`B - Phi(s0) + Z`

ticks. After `q` progress ticks, induction gives `Phi >= Phi(s0) + q`, since a positive integer
increment is at least one. The upper bound gives `q <= B - Phi(s0)`; adding the other ticks proves
the claim. A finite number of non-progress ticks per play suffices for finiteness without a uniform
`Z` or this uniform numerical bound. All state-changing events must be included or preserve these
conditions: resets, new players, retries or newly admitted work cannot silently replenish the budget.
This bounds ticks, not wall-clock time. Eventual stopping in finite time additionally needs finite
tick durations and finite waits or conclusive settlement. Successful completion additionally needs
the obligation-settlement conditions above; a deadlocked or crashed system can stop with work pending.

*A potential-game specialization.* Fix a finite nonempty set of players and finite nonempty strategy
sets `X_i`, a joint profile `x`, and integer payoffs `u_i(x)`. Assume a global integer potential bounded
above by `B` such that every strictly profitable unilateral deviation satisfies

`u_i(x_i', x_-i) > u_i(x)  =>  Phi(x_i', x_-i) > Phi(x)`.

This is a generalized ordinal potential condition; it does not require payoff differences to equal
potential differences.
Commit only such improving deviations, one at a time, or in an order whose committed states each
satisfy that condition. Independently improving concurrent proposals evaluated against stale profiles
do not suffice. There are at most `B - Phi(x0)` committed improvements, by the tick lemma. If a
profitable deviation exists, require the policy to find and commit one after finitely many auxiliary
ticks; otherwise require it to establish that none exists and stop after finitely many auxiliary ticks.
For example, finite strategy sets and terminating payoff evaluations permit a complete finite search;
its time and work must still be charged. There are finitely many improvement phases and a final
search, so there are finitely many total ticks under this policy. At its final profile `x*`,

`u_i(x_i', x*_-i) <= u_i(x*)` for every player `i` and every `x_i' in X_i`.

This is exactly the definition of a pure Nash equilibrium. The proof establishes no global payoff
maximum, optimal compilation, polynomial search bound or unique equilibrium. The classical foundation
is Monderer and Shapley, [*Potential Games*, Games and Economic Behavior 14(1), 124–143 (1996)](https://doi.org/10.1006/game.1996.0044),
whose finite improvement property for finite ordinal potential games is proved in Lemma 2.3 and whose
Lemma 2.5 covers generalized ordinal potentials
([paper](https://people.csail.mit.edu/jrennie/trg/papers/monderer-potential-96.pdf)).

A profile in which all players choose to stop is a Nash equilibrium only when no player's unilateral
admissible strategy deviation can increase its payoff. For a simple closed example, give each player
one independent, finitely executable obligation and a completion bit `x_i in {0,1}`. Give every player
the common payoff `sum_i x_i`; a `0 -> 1` move requires actual settlement of that player's obligation.
Strict improvement permits at most one such move per player, and the all-completed profile has no
profitable deviation. After finite settlement and shutdown of auxiliary ticks, no player needs to
tick. This example assigns rewards to completion; it does not derive completion from arbitrary rewards.
Game equilibrium alone does not stop a background clock, polling loop or pending message. Global
quiescence still requires the closed-system accounting and no pending reactivation or late effects.

Integer rewards alone are insufficient: paying one point for each unrestricted tick permits an infinite
reward sequence, while zero-reward self-loops permit infinite ticking even at a weak equilibrium.
An individual player's payoff gain need not increase a bounded global potential. Failed optimization
attempts may have zero improvement and must be covered by the auxiliary-tick stopping rule. Positive
real improvements can also continue forever with finite total gain: the reuse decrement of [FINDINGS.md](./FINDINGS.md)
`C/[N(N+1)]` is positive for every finite `N` when `C > 0` and sums to `C`. It reduces a historical
average, not the original compilation time. Converting measured gains into integer points requires
an explicit scoring rule and does not itself establish strict bounded progress. This model adds no
runtime reward mechanism, optimizer, scheduler, failure detector or release authority.

For CCME, admitted worker joins change placement capacity while preserving the pinned finite semantic
graph and task IDs (§28). New semantic work requires a new pinned plan. The abstract extension does not
implement recursive provisioning, change release authority, guarantee physical exactly-once effects or
relax reconciliation of uncertain effects. To apply `T(H) = max_p(D_p + E_p)` to a finite realized activation
graph, include provisioning, discovery, communication and resource-order constraints and retain the
formula's feasible-earliest-start premises. Adding nodes alone does not establish those premises or
remove the existing work/span and resource bounds.

