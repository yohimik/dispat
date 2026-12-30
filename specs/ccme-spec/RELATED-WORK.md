# Related work

This document relates dispat's statements to established results by others: earlier computer science behind the
readiness scan, list scheduling, causal order, sagas, partial evaluation and dataflow scheduling, the references
for the interpretation and compilation trade-off, and a map from the clauses of the dispat theorem and the owner-lane
inapproximability theorem to known results, with verified references. Its first two sections were moved from SPEC.md
§13.11 unchanged apart from cross-references between the documents; the map was added after the move. The program specification is [SPEC.md](./SPEC.md), the proofs it relies on are
in [MATH.md](./MATH.md), further mathematical results in [FINDINGS.md](./FINDINGS.md), and related theory models
in [THEORIES.md](./THEORIES.md). A section sign (§) refers to a section of [SPEC.md](./SPEC.md). Clauses 1 to 5 are
the clauses of *The dispat theorem (bounds for a fixed task graph)* in [MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph). This document is
informative and adds no conformance requirement (§17.1).

## Contents

- [Connections to earlier computer science](#connections-to-earlier-computer-science)
- [Established mathematical references for this trade-off](#established-mathematical-references-for-this-trade-off)
- [Known results behind the dispat theorem and its limits](#known-results-behind-the-dispat-theorem-and-its-limits)

## Connections to earlier computer science

**Connections to earlier computer science.** The readiness scan is the adjacency-list form of
[Kahn's topological elimination](https://doi.org/10.1145/368996.369025) (1962), and clause 2 is the
[Graham list-scheduling bound](https://doi.org/10.1002/j.1538-7305.1966.tb01709.x) (1966) with its
idle-time proof stated in [MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph). [Lamport's happened-before relation](https://doi.org/10.1145/359545.359563)
(1978) explains why distributed acceptance and result events need a verifiable causal order rather than a
wall-clock guess; §28 uses one signed authority chain for that purpose, not Lamport clocks as its protocol.
[Simons, Lundelius Welch and Lynch's clock-synchronization overview](https://groups.csail.mit.edu/tds/papers/Lynch/lncs90-asilomar.pdf)
distinguishes asynchronous and partially synchronous timing models. The clock and observer-history argument
of [THEORIES.md](./THEORIES.md) and [MATH.md](./MATH.md) makes its own message-delay and authority assumptions explicit; it does not claim clock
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

## Known results behind the dispat theorem and its limits

**Known results behind the dispat theorem and its limits.** The table relates the clauses of the dispat theorem, and
the owner-lane inapproximability theorem stated alongside it in [FINDINGS.md](./FINDINGS.md) (clauses I1 to I4), to
established results. M1 and M2 are the implementation assumptions stated there: records of different owners may run
concurrently, and records have a capacity of their own. Every bibliographic fact below (title, authors, venue, volume,
issue, pages, year, DOI) was checked against the Crossref REST API or the arXiv API on 2026-12-30, unless it is marked
unverified. Equation and theorem numbers inside papers were checked only where stated. "Bibliography only" means that
the reference was verified but its content was not read for this table.

| Dispat statement | Where | Established result it is or follows from | Novelty |
|---|---|---|---|
| `T >= max(Lk, Wk/s)` | clause 1 | Work and span lower bounds for precedence-constrained scheduling on `s` identical processors; see Graham (1966, 1969) and Brent (1974), bibliography only. The bound and its proof are as [MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph) states them. | none |
| Each capacity `r` gives `occupied_work(r)/m_r`, and their maximum is a lower bound | clause 1 | The same pigeonhole argument, applied per resource | direct corollary |
| `T_min = Lk` with unlimited compatible capacity, attained by earliest starts | *Earliest starts with unlimited compatible capacity* in [MATH.md §14](./MATH.md#14-earliest-starts-with-unlimited-compatible-capacity) | Critical Path Method: Kelley and Walker (1959); Kelley (1961), bibliography only. Earliest start times are longest paths. | none |
| Topological readiness scan in `O(Tk + Dk)` | *Connections to earlier computer science* | Kahn (1962), not read for this table | none |
| `T <= Wk/s + (1 - 1/s) Lk <= (2 - 1/s) B` for work-conserving list schedules | clause 2 | Graham (1966), bibliography only. The factor `2 - 1/s` and list-scheduling anomalies are also in Graham (1969), bibliography only. | none |
| Sharpness of `2 - 1/s` over list priorities | clause 2 | The example and its proof are as [MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph) states them. A relation to examples in Graham (1966, 1969) is plausible but unverified. | direct corollary |
| `T = Θ(Wk/s + Lk)` | clause 2 | Follows from clauses 1 and 2; see Graham (1966) and Brent (1974), bibliography only | none |
| Vertical and horizontal scaling (`s = h c`, speed `v`) | clause 4 | Substitution into the clause 1 and 2 bounds | direct corollary |
| `T <= Lk + Σ_j W_j/m_j <= (q + 1) max(...)` for `q` disjoint pools | clause 3 | Critical-path charging argument; a relation to Graham (1966) is plausible but unverified. The same inequality and proof have been attributed to Canon, Marchal, Simon and Vivien (2020), as their equation (6). Unverified: the equation number, the exact statement and the model. | attribution to check |
| `T <= Σ_j W_j/m_j + (1 - 1/max m_j) Lk`, ratio `3 - 1/max(m_1, m_2)` for two pools | Remark B1 in [FINDINGS.md](./FINDINGS.md), proved there | The ratio `3 - 1/max(m_1, m_2)` for two resource types with fixed allocation has been attributed to Canon et al. (2020), as their Theorem 7. Unverified: theorem number, ratio and premises. | attribution to check |
| Expected completion-time objective `T = min_{π ∈ Π} E[C_π]` | *Expected completion-time objective* in [MATH.md §23](./MATH.md#23-expected-completion-time-objective) | Stochastic project scheduling: Möhring, Radermacher and Weiss (1984, 1985); approximation in stochastic scheduling: Möhring, Schulz and Uetz (1999). Bibliography only. | none (established objective) |
| The least restrictive valid release graph is the transitive reduction of the required order | *The compiled plan*, corollary 1, in [MATH.md §16](./MATH.md#16-the-compiled-plan) | Transitive reduction: Aho, Garey and Ullman (1972), bibliography only. Removing an edge never lengthens the fastest schedule (monotonicity of feasible sets). | specialised (expressibility in dispat's configuration is dispat-specific) |
| Durable recovery of external effects; forward recovery | clause 5 | Sagas: Garcia-Molina and Salem (1987), not read for this table | established principle |
| No constant factor against `Bcap` with unboundedly many owners (assumptions M1, M2) | I1 | Elementary construction. No source checked. | candidate (see [FINDINGS.md](./FINDINGS.md)) |
| No polynomial-time constant-factor approximation with free lane order and unboundedly many owners, unless `P = NP` (assumptions M1, M2) | I2 | Guruswami, Ren and Tang (2026), Theorem 1.2: "For any constant γ>1, γ-approximating unit-length UMPS is NP-hard." The dispat statement follows through a direct reduction. The gap form (their Theorem 3.1) and the value version are UNVERIFIED BY EYE. UMPS was introduced in a 2022 paper that the arXiv abstract cites as [DKRSTZ22]; its full reference is unverified. | direct corollary of their theorem |
| No constant competitive ratio online with hidden durations and unboundedly many owners (assumptions M1, M2) | I3 | Related work on online scheduling with precedence constraints: Azar and Epstein (2002), bibliography only. Their model and results are not described here because they were not read; the construction here reveals the whole graph in advance. | candidate (construction given in [FINDINGS.md](./FINDINGS.md)) |

*References.*

- A. V. Aho, M. R. Garey, J. D. Ullman. The Transitive Reduction of a Directed Graph. *SIAM Journal on Computing* 1(2):131–137, 1972. DOI [10.1137/0201008](https://doi.org/10.1137/0201008).
- Y. Azar, L. Epstein. On-line scheduling with precedence constraints. *Discrete Applied Mathematics* 119(1–2):169–180, 2002. DOI [10.1016/S0166-218X(01)00272-4](https://doi.org/10.1016/S0166-218X(01)00272-4). A conference version is in SWAT 2000, LNCS, pp. 164–174, DOI [10.1007/3-540-44985-X_15](https://doi.org/10.1007/3-540-44985-X_15).
- R. P. Brent. The Parallel Evaluation of General Arithmetic Expressions. *Journal of the ACM* 21(2):201–206, 1974. DOI [10.1145/321812.321815](https://doi.org/10.1145/321812.321815).
- L.-C. Canon, L. Marchal, B. Simon, F. Vivien. Online Scheduling of Task Graphs on Heterogeneous Platforms. *IEEE Transactions on Parallel and Distributed Systems* 31(3):721–732, 2020. DOI [10.1109/TPDS.2019.2942909](https://doi.org/10.1109/TPDS.2019.2942909). An open copy is listed at HAL as hal-02291268, but it was not reachable to automated fetches, so its equation (6) and Theorem 7 are unverified. An earlier version is in Euro-Par 2018, LNCS, pp. 192–204, DOI [10.1007/978-3-319-96983-1_14](https://doi.org/10.1007/978-3-319-96983-1_14).
- H. Garcia-Molina, K. Salem. Sagas. SIGMOD 1987. DOI [10.1145/38713.38742](https://doi.org/10.1145/38713.38742). Already cited above; not rechecked.
- R. L. Graham. Bounds for Certain Multiprocessing Anomalies. *Bell System Technical Journal* 45(9):1563–1581, 1966. DOI [10.1002/j.1538-7305.1966.tb01709.x](https://doi.org/10.1002/j.1538-7305.1966.tb01709.x).
- R. L. Graham. Bounds on Multiprocessing Timing Anomalies. *SIAM Journal on Applied Mathematics* 17(2):416–429, 1969. DOI [10.1137/0117039](https://doi.org/10.1137/0117039).
- V. Guruswami, X. Ren, S. Tang. Inapproximability of Unique-Machine Precedence Scheduling for Unit-Length Jobs. arXiv:[2607.26590](https://arxiv.org/abs/2607.26590), 29 July 2026. The wording of Theorem 1.2, Theorem 1.3 and the elements of Definition 2.1 paraphrased in [FINDINGS.md](./FINDINGS.md) was verified on arxiv.org. UNVERIFIED BY EYE (read only through a summarising fetch of the HTML version): that Definition 2.1 allows a machine to wait while a job is available, and the gap statement of Theorem 3.1 with its values. Whether starts are real-valued or integer does not matter for unit jobs (Lemma 0 in [FINDINGS.md](./FINDINGS.md)).
- A. B. Kahn. Topological sorting of large networks. *Communications of the ACM* 5(11), 1962. DOI [10.1145/368996.369025](https://doi.org/10.1145/368996.369025). Already cited above; not rechecked.
- J. E. Kelley, M. R. Walker. Critical-path planning and scheduling. *Papers presented at the December 1–3, 1959, Eastern Joint IRE-AIEE-ACM Computer Conference*, pp. 160–173, 1959. DOI [10.1145/1460299.1460318](https://doi.org/10.1145/1460299.1460318). Bibliography only.
- J. E. Kelley. Critical-Path Planning and Scheduling: Mathematical Basis. *Operations Research* 9(3):296–320, 1961. DOI [10.1287/opre.9.3.296](https://doi.org/10.1287/opre.9.3.296). Bibliography only.
- R. H. Möhring, F. J. Radermacher, G. Weiss. Stochastic scheduling problems I — General strategies. *Zeitschrift für Operations Research* 28(7):193–260, 1984. DOI [10.1007/BF01919323](https://doi.org/10.1007/BF01919323).
- R. H. Möhring, F. J. Radermacher, G. Weiss. Stochastic scheduling problems II — set strategies. *Zeitschrift für Operations Research* 29(3):65–104, 1985. DOI [10.1007/BF01918198](https://doi.org/10.1007/BF01918198).
- R. H. Möhring, A. S. Schulz, M. Uetz. Approximation in stochastic scheduling: the power of LP-based priority policies. *Journal of the ACM* 46(6):924–942, 1999. DOI [10.1145/331524.331530](https://doi.org/10.1145/331524.331530). Crossref gives the title as "Approximation in stochastic scheduling"; the subtitle is unverified.

These connections identify prior mathematical tools and results. They do not establish priority or novelty of any
dispat statement. The rows marked "candidate" have had no literature search beyond this table.
