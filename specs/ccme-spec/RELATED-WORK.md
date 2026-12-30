# Related work

This document relates dispat's statements to established results by others: earlier computer science behind the
readiness scan, list scheduling, causal order, sagas, partial evaluation and dataflow scheduling, and the references
for the interpretation and compilation trade-off. Its text was moved from SPEC.md §13.11 unchanged apart from
cross-references between the documents. The program specification is [SPEC.md](./SPEC.md), the proofs it relies on are
in [PROOFS.md](./PROOFS.md), further mathematical results in [FINDINGS.md](./FINDINGS.md), and related theory models
in [THEORIES.md](./THEORIES.md). A section sign (§) refers to a section of [SPEC.md](./SPEC.md). Clauses 1 to 5 are
the clauses of *The dispat theorem (bounds for a fixed task graph)* in [PROOFS.md](./PROOFS.md). This document is
informative and adds no conformance requirement (§17.1).

## Contents

- [Connections to earlier computer science](#connections-to-earlier-computer-science)
- [Established mathematical references for this trade-off](#established-mathematical-references-for-this-trade-off)

## Connections to earlier computer science

**Connections to earlier computer science.** The readiness scan is the adjacency-list form of
[Kahn's topological elimination](https://doi.org/10.1145/368996.369025) (1962), and clause 2 is the
[Graham list-scheduling bound](https://doi.org/10.1002/j.1538-7305.1966.tb01709.x) (1966) with its
idle-time proof stated in [PROOFS.md](./PROOFS.md). [Lamport's happened-before relation](https://doi.org/10.1145/359545.359563)
(1978) explains why distributed acceptance and result events need a verifiable causal order rather than a
wall-clock guess; §28 uses one signed authority chain for that purpose, not Lamport clocks as its protocol.
[Simons, Lundelius Welch and Lynch's clock-synchronization overview](https://groups.csail.mit.edu/tds/papers/Lynch/lncs90-asilomar.pdf)
distinguishes asynchronous and partially synchronous timing models. The clock and observer-history argument
of [THEORIES.md](./THEORIES.md) and [PROOFS.md](./PROOFS.md) makes its own message-delay and authority assumptions explicit; it does not claim clock
synchronization is impossible under every model.
[Garcia-Molina and Salem's sagas](https://doi.org/10.1145/38713.38742) (1987) allow interleaved long-lived
transactions and compensating actions. CCME's irreversible publication uses forward recovery with verified
records and may have no compensation, so "saga class" here is an analogy with explicit assumptions, not a claim
of the original saga's all-or-compensated guarantee. The static-input/runtime-decision split in hybrid execution
has the earlier [partial-evaluation lineage](https://studwww.itu.dk/people/sestoft/pebook/).
[Lee and Messerschmitt's SDF work](https://ptolemy.berkeley.edu/publications/papers/87/staticscheduling/)
uses known token production and consumption rates to construct static single- or multiprocessor schedules.
dispat fixes a finite semantic DAG but lets eligible nodes claim ready tasks at runtime; it does not fix
their node mapping or start order at compilation. The static-schedule result therefore supplies lineage,
not a claim that dispat has a universally optimal planner.
[Murthy, Bhattacharyya and Lee](https://ptolemy.berkeley.edu/publications/papers/97/jointCodeDataMinimize/)
prove buffer-optimal single-appearance schedules for a specified well-ordered synchronous-dataflow class.
That result illustrates why a memory optimum needs a graph class and memory objective; it gives no
auxiliary-memory minimum for the CCME executor.
[Blumofe and Leiserson's work stealing](https://doi.org/10.1145/324133.324234) (1999) gives a different
work/span result for fully strict multithreaded computations; its expected bound is not a theorem for arbitrary
CCME graphs with publication, owner lanes and durable return traffic. These connections identify prior
mathematical tools and limits, not priority or novelty of a universal scheduling solution. None asserts
uniqueness of an executor or a universal auxiliary-space minimum.

## Established mathematical references for this trade-off

**Established mathematical references for this trade-off.** The accounting and specialization principles
of [FINDINGS.md](./FINDINGS.md) have established foundations; their application here is conditional on the stated cost and reuse
model, not a new universal law that either phase must be maximized.

1. **Amortized analysis.** R. E. Tarjan, *Amortized Computational Complexity* (1985),
   [§§1-2, pp. 306-308](https://www.math.u-szeged.hu/~hajnal/courses/MSc_AlgoBony/2021/Tarjan.pdf)
   ([DOI](https://doi.org/10.1137/0606031)), analyzes complete operation sequences without requiring
   a probability distribution. Its potential-method identity is
   `sum_i t_i = sum_i a_i + Phi_0 - Phi_N`, where
   `a_i = t_i + Phi_i - Phi_{i-1}`; it follows by telescoping. This supports the general accounting
   method. The setup-versus-reuse threshold of [FINDINGS.md](./FINDINGS.md) follows directly by subtraction, without needing
   a potential function or implying that compiled execution is always cheaper.
2. **Staging and partial evaluation.** N. D. Jones, C. K. Gomard and P. Sestoft,
   [*Partial Evaluation and Automatic Program Generation* (1993)](https://raspi.itu.dk/people/sestoft/pebook/pebook.html),
   §§1.1-1.4 and 4.3, formalize specialization: if a correct specializer terminates with
   `p_s = mix(p,s)`, then `p_s(d)` has the semantics of `p(s,d)` for admitted dynamic inputs `d`.
   Specializing an interpreter to a fixed source program gives the first Futamura projection, originating
   in Y. Futamura's [1971 paper](https://fi.ftmr.info/PE-Museum/PE-Original-English1971.pdf).
   This explains moving static-input work to preparation. The book's Chapter 6 separately studies
   speedup under particular language and specializer models: semantic preservation alone is no
   universal speedup bound or optimal-DAG theorem, and preparation remains charged here. Section 1.2.1
   (p. 5) explicitly compares specialization plus residual execution with unspecialized execution, and
   motivates reuse when static inputs change less often than dynamic ones.
3. **Rent-or-buy with a lower recurring rate.** Z. Lotker, B. Patt-Shamir and D. Rawitz,
   [*Ski rental with two general options* (2008)](https://doi.org/10.1016/j.ipl.2008.07.009),
   [§1 and Theorem 1.1](https://www.eng.biu.ac.il/~rawitzd/Papers/2slopes.pdf), study an upfront switching
   cost that reduces subsequent usage cost, including unknown usage duration. In its fixed-cost,
   one-way-switch model, let interpretation cost `r_I` per use, the cheaper mode cost `r_C < r_I`,
   and the incremental switch cost be `B > 0`. After removing the common `N r_C`, the two offline
   choices cost `N(r_I-r_C)` and `B`; their minimum gives the familiar break-even comparison.
   `B` need not equal `C_C-C_I` once interpretation has started: sunk setup, profiling and migration
   may differ. The paper's optimal randomized online result has its own premises; this specification
   does not import its competitive guarantee for varying costs, invalidation, overlapping work or CCME
   release authority.

