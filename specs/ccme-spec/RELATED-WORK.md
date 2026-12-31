# Related work

This document relates dispat's statements to established results by others: earlier computer science behind the
readiness scan, list scheduling, causal order, sagas, partial evaluation and dataflow scheduling, the references
for the interpretation and compilation trade-off, and a map from the clauses of the dispat theorem and the owner-lane
inapproximability theorem to known results, with verified references. It also relates the observer, clock and
recovery statements to established distributed-systems results. The sections *Connections to earlier computer
science* and *Established mathematical references for this trade-off* were moved from SPEC.md §13.11 unchanged apart
from cross-references between the documents; the map and the distributed-systems section were added after the move. The program specification is [SPEC.md](./SPEC.md), the proofs it relies on are
in [MATH.md](./MATH.md), further mathematical results in [FINDINGS.md](./FINDINGS.md), and related theory models
in [THEORIES.md](./THEORIES.md). A section sign (§) refers to a section of [SPEC.md](./SPEC.md). Clauses 1 to 5 are
the clauses of *The dispat theorem (bounds for a fixed task graph)* in [MATH.md §8](./MATH.md#8-the-dispat-theorem-bounds-for-a-fixed-task-graph). This document is
informative and adds no conformance requirement (§17.1).

## Contents

- [Connections to earlier computer science](#connections-to-earlier-computer-science)
- [Distributed-systems results behind the observer and recovery statements](#distributed-systems-results-behind-the-observer-and-recovery-statements)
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

## Distributed-systems results behind the observer and recovery statements

**Distributed-systems results behind the observer and recovery statements.** The observer, clock and recovery
statements of [THEORIES.md](./THEORIES.md) and [MATH.md](./MATH.md) §§9–12 apply established results. The
bibliographic facts below were checked against Crossref or arXiv on 2026-12-30. Passages quoted from M. Kleppmann's
Cambridge lecture notes, blog post, book chapter and CACM article, and from page 18 of N. Lynch's 2025
retrospective, were read in those sources. "Bibliography only"
means the reference was verified but not read.

- *Replay of an ordered log.* *Observer-history sufficiency* in [MATH.md §9](./MATH.md#9-observer-history-sufficiency)
  is the state machine replication principle: replicas that start in the same state and apply the same ordered inputs
  with a deterministic transition pass through the same states. See Schneider (1990), bibliography only. Kleppmann's
  lecture notes (2021/22, sec. 5.3, pp. 54–55) give an accessible treatment: "We only require that the update logic is
  deterministic". What is specific to dispat in MATH.md §9 is the binding of each event to run, epoch, task and
  attempt identities, not the replay induction. The same notes (sec. 6.1, pp. 58–60) show that leader terms "Cannot
  prevent having multiple leaders from different terms". This is why a handoff in MATH.md §9 also requires fencing
  of the former authority.
- *Clock offsets cannot be identified from messages.* The construction in
  [*Physical-clock limitation*](./THEORIES.md#physical-clock-limitation) ([THEORIES.md](./THEORIES.md)) is the
  shifting technique of Lundelius and Lynch (1984), bibliography only. Lynch (2025, p. 18) describes that technique
  as "constructing alternative executions by shifting the times of events at different processes". According to Lynch
  (2025, p. 18), their paper gives matching upper and lower bounds, "O(ϵ(1 − 1/n))". The THEORIES model leaves directional
  asymmetry unconstrained and so states only the weaker conclusion: exact offsets cannot be identified. For the
  practical side, Kleppmann's notes (sec. 3.2, p. 30) observe that NTP's estimate "depends on the assumption that the
  network latency is approximately the same in both directions".
- *Timeouts are suspicions.* The rule in §28.3 that a deadline, heartbeat loss or timeout is only grounds to suspect
  follows from the absence of a perfect failure detector under partial synchrony: Chandra and Toueg (1996),
  bibliography only. Kleppmann's notes (sec. 2.4, p. 23) put it as "in a partially synchronous system, a perfect failure
  detector does not exist". The consensus impossibility of Fischer, Lynch and Paterson (1985), bibliography only, is
  consistent with §28 using a single fenced authority with abort-and-rebootstrap and claiming no automatic failover.
- *Uncertain outcomes, idempotence and deduplication.* The crash and delayed-attempt indistinguishability arguments
  of [MATH.md §10](./MATH.md#10-forward-recovery-necessity-the-saga-class) are instances of the standard
  uncertain-RPC-outcome problem. Kleppmann's notes (sec. 1.3, p. 10) state it as: "If the client sends an RPC request but
  receives no response, it doesn't know whether or not the server received and processed the request." His two
  generals discussion (sec. 2.1, pp. 12–14, after Gray 1978, bibliography only) notes that the shop example is solvable
  because a payment "can be undone". CCME's publication cannot be undone, which is why MATH.md §10 requires
  verification or deduplication instead of compensation. The retry semantics of
  [MATH.md §§11–12](./MATH.md#11-conditional-recovery-sufficiency) are the standard ones:
  - "Exactly-once semantics: retry + idempotence or deduplication";
  - deduplication "requires that the database tracks which requests it has already seen (in stable storage)";
  - idempotence alone fails across an intervening write.

  All three are in Kleppmann's notes, sec. 5.1, pp. 47–49. Kleppmann, Beresford and Svingen (2019, p. 46) state why a
  stronger claim is unavailable: "exactly-once semantics cannot be ensured, since doing so would require a
  heterogeneous atomic commit protocol across the stream processor and the storage system". This matches the premise
  of MATH.md §10 and the qualified exactly-once wording of §13.7c G4.
- *Leases and fencing.* The rule in [VCS-PROTOCOL.md](./VCS-PROTOCOL.md) §4 that release locks never expire
  automatically avoids the failure analysed in Kleppmann's "How to do distributed locking" (2016) and in *Designing
  Data-Intensive Applications* (2017), Chapter 8, section "Fencing tokens": a lease holder can outlive its lease. The
  post observes that fencing "requires the storage server to take an active role in checking tokens, and rejecting
  any writes on which the token has gone backwards", and the book that "some kind of check is necessary to avoid
  processing requests outside of the lock's protection". Leases originate with Gray and Cheriton (1989),
  bibliography only. In §28.4 the first node's ledger acts as that checking resource for claims and task results, and
  §28.6 binds claims, assignments and results to the orchestrator's ownership generation. An attempt at an external
  destination is fenced by the destination only where that destination performs such a check, for example where a
  create-only immutable key already holds a different object. §2 defines this sense of *fenced*.

*References for this section.*

- J. N. Gray. Notes on data base operating systems. In *Operating Systems*, LNCS 60, pp. 393–481, Springer, 1978. DOI [10.1007/3-540-08755-9_9](https://doi.org/10.1007/3-540-08755-9_9). Bibliography only.
- C. Gray, D. Cheriton. Leases: an efficient fault-tolerant mechanism for distributed file cache consistency. *SOSP 1989*, pp. 202–210. DOI [10.1145/74850.74870](https://doi.org/10.1145/74850.74870). Bibliography only.
- T. D. Chandra, S. Toueg. Unreliable failure detectors for reliable distributed systems. *Journal of the ACM* 43(2):225–267, 1996. DOI [10.1145/226643.226647](https://doi.org/10.1145/226643.226647). Bibliography only.
- M. J. Fischer, N. A. Lynch, M. S. Paterson. Impossibility of distributed consensus with one faulty process. *Journal of the ACM* 32(2):374–382, 1985. DOI [10.1145/3149.214121](https://doi.org/10.1145/3149.214121). Bibliography only.
- M. Kleppmann. *Distributed Systems*, lecture notes, University of Cambridge, Computer Science Tripos Part IB, Michaelmas term 2021/22. [PDF](https://www.cl.cam.ac.uk/teaching/2122/ConcDisSys/dist-sys-notes.pdf); [video lectures](https://www.youtube.com/playlist?list=PLeKd45zvjcDFUEv_ohr_HdUFe97RItdiB), not watched for this section. A secondary treatment; cited with the primary sources above.
- M. Kleppmann. [How to do distributed locking](https://martin.kleppmann.com/2016/02/08/how-to-do-distributed-locking.html). Blog post, 8 February 2016. Not peer-reviewed.
- M. Kleppmann. *Designing Data-Intensive Applications*. O'Reilly, 1st edition, 2017. ISBN 978-1-449-37332-0. Only Chapter 8 was read. The 2nd edition (2026) was not read, and its chapter numbering differs.
- M. Kleppmann, A. R. Beresford, B. Svingen. Online event processing. *Communications of the ACM* 62(5):43–49, 2019. DOI [10.1145/3312527](https://doi.org/10.1145/3312527).
- J. Lundelius, N. Lynch. An upper and lower bound for clock synchronization. *Information and Control* 62(2–3):190–204, 1984. DOI [10.1016/S0019-9958(84)80033-9](https://doi.org/10.1016/S0019-9958(84)80033-9). Bibliography only; described here through Lynch (2025), below.
- N. Lynch. *Building a Theory of Distributed Systems: Work by Nancy Lynch and Collaborators*. arXiv:[2502.20468](https://arxiv.org/abs/2502.20468), 2025. Page 18 was read.
- F. B. Schneider. Implementing fault-tolerant services using the state machine approach: a tutorial. *ACM Computing Surveys* 22(4):299–319, 1990. DOI [10.1145/98163.98167](https://doi.org/10.1145/98163.98167). Bibliography only.

These connections identify the known results that the recovery and observer statements apply. They establish no
priority or novelty for those statements.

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
concurrently, and records have a capacity of their own. The original bibliography records Crossref or arXiv checks on 2026-12-30 except where marked unverified. For the additions on I1, I3 and typed tasks, the sources are the linked author copies for Kumar et al. and Azar and Epstein and the journal abstract for Jaffe. “Bibliography only” means that the reference was checked without reviewing its content for this table.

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
| Unbounded ratio to the named duration-based `Bcap` with unboundedly many owners | I1 | [Kumar, Marathe, Parthasarathy and Srinivasan (2009), §2.3.1](https://www.cs.umd.edu/~srin/PDF/2007/treesched-jou.pdf#page=12) give the same unit layers on dedicated machines with all arcs between consecutive layers. Their `Pmax = Πmax = m` and optimum `m²` correspond to span and maximum owner load `k` and optimum `k²`. I1 checks the additional recording terms. The forest example immediately before it is a separate construction. | specialised accounting |
| No polynomial-time constant-factor approximation with free lane order and unboundedly many owners, unless `P = NP` (assumptions M1, M2) | I2 | Guruswami, Ren and Tang (2026), Theorem 1.2: "For any constant γ>1, γ-approximating unit-length UMPS is NP-hard." The dispat statement follows through a direct reduction. The gap form (their Theorem 3.1) and the value version are UNVERIFIED BY EYE. UMPS was introduced in a 2022 paper that the arXiv abstract cites as [DKRSTZ22]; its full reference is unverified. | direct corollary of their theorem |
| Online lower bounds with hidden durations | I3 | [Azar and Epstein (2002), Theorems 4.1 and 4.2](https://www.cs.tau.ac.il/~azar/precedence.pdf#page=10) study restricted assignment with general precedence on `m` machines. Theorem 4.1 gives lower bounds `m` for deterministic and `Ω(m)` for randomised algorithms, even with preemption against a nonpreemptive optimum. Theorem 4.2 gives an `m`-competitive greedy algorithm. In their model a job becomes known when its predecessors finish. I3 reveals the graph at the outset and hides durations. | related last-completion and random-rank arguments with different information |
| List schedules with fixed task types | Clause 3, Remarks B1 and B2(iii), I4 | [Jaffe (1980)](https://doi.org/10.1137/0209040) gives the sharp ratio `q + 1 - 1/max_i m_i` against optimum for `q` types with `m_i` identical processors of type `i`. This gives `q` for singleton types. A dedicated owner lane fits the latter comparison when no other resource binds and the schedule serves eligible work without delay. An arbitrary prior serial order need not be a list schedule. | typed-processor comparison |

*References.*

- A. V. Aho, M. R. Garey, J. D. Ullman. The Transitive Reduction of a Directed Graph. *SIAM Journal on Computing* 1(2):131–137, 1972. DOI [10.1137/0201008](https://doi.org/10.1137/0201008).
- Y. Azar, L. Epstein. On-line scheduling with precedence constraints. *Discrete Applied Mathematics* 119(1–2):169–180, 2002. DOI [10.1016/S0166-218X(01)00272-4](https://doi.org/10.1016/S0166-218X(01)00272-4). A conference version is in SWAT 2000, LNCS, pp. 164–174, DOI [10.1007/3-540-44985-X_15](https://doi.org/10.1007/3-540-44985-X_15).
- R. P. Brent. The Parallel Evaluation of General Arithmetic Expressions. *Journal of the ACM* 21(2):201–206, 1974. DOI [10.1145/321812.321815](https://doi.org/10.1145/321812.321815).
- L.-C. Canon, L. Marchal, B. Simon, F. Vivien. Online Scheduling of Task Graphs on Heterogeneous Platforms. *IEEE Transactions on Parallel and Distributed Systems* 31(3):721–732, 2020. DOI [10.1109/TPDS.2019.2942909](https://doi.org/10.1109/TPDS.2019.2942909). An open copy is listed at HAL as hal-02291268, but it was not reachable to automated fetches, so its equation (6) and Theorem 7 are unverified. An earlier version is in Euro-Par 2018, LNCS, pp. 192–204, DOI [10.1007/978-3-319-96983-1_14](https://doi.org/10.1007/978-3-319-96983-1_14).
- H. Garcia-Molina, K. Salem. Sagas. SIGMOD 1987. DOI [10.1145/38713.38742](https://doi.org/10.1145/38713.38742). Already cited above; not rechecked.
- R. L. Graham. Bounds for Certain Multiprocessing Anomalies. *Bell System Technical Journal* 45(9):1563–1581, 1966. DOI [10.1002/j.1538-7305.1966.tb01709.x](https://doi.org/10.1002/j.1538-7305.1966.tb01709.x).
- R. L. Graham. Bounds on Multiprocessing Timing Anomalies. *SIAM Journal on Applied Mathematics* 17(2):416–429, 1969. DOI [10.1137/0117039](https://doi.org/10.1137/0117039).
- V. Guruswami, X. Ren, S. Tang. Inapproximability of Unique-Machine Precedence Scheduling for Unit-Length Jobs. arXiv:[2607.26590](https://arxiv.org/abs/2607.26590), 29 July 2026. The wording of Theorem 1.2, Theorem 1.3 and the elements of Definition 2.1 paraphrased in [FINDINGS.md](./FINDINGS.md) was verified on arxiv.org. UNVERIFIED BY EYE (read only through a summarising fetch of the HTML version): that Definition 2.1 allows a machine to wait while a job is available, and the gap statement of Theorem 3.1 with its values. Whether starts are real-valued or integer does not matter for unit jobs (Lemma 0 in [FINDINGS.md](./FINDINGS.md)).
- J. M. Jaffe. Bounds on the Scheduling of Typed Task Systems. *SIAM Journal on Computing* 9(3), 1980. [DOI 10.1137/0209040](https://doi.org/10.1137/0209040).
- A. B. Kahn. Topological sorting of large networks. *Communications of the ACM* 5(11), 1962. DOI [10.1145/368996.369025](https://doi.org/10.1145/368996.369025). Already cited above; not rechecked.
- J. E. Kelley, M. R. Walker. Critical-path planning and scheduling. *Papers presented at the December 1–3, 1959, Eastern Joint IRE-AIEE-ACM Computer Conference*, pp. 160–173, 1959. DOI [10.1145/1460299.1460318](https://doi.org/10.1145/1460299.1460318). Bibliography only.
- J. E. Kelley. Critical-Path Planning and Scheduling: Mathematical Basis. *Operations Research* 9(3):296–320, 1961. DOI [10.1287/opre.9.3.296](https://doi.org/10.1287/opre.9.3.296). Bibliography only.
- V. S. Anil Kumar, M. V. Marathe, S. Parthasarathy, A. Srinivasan. Scheduling on Unrelated Machines under Tree-Like Precedence Constraints. *Algorithmica* 55(1), 2009. [Author copy, §2.3.1](https://www.cs.umd.edu/~srin/PDF/2007/treesched-jou.pdf#page=12).
- R. H. Möhring, F. J. Radermacher, G. Weiss. Stochastic scheduling problems I — General strategies. *Zeitschrift für Operations Research* 28(7):193–260, 1984. DOI [10.1007/BF01919323](https://doi.org/10.1007/BF01919323).
- R. H. Möhring, F. J. Radermacher, G. Weiss. Stochastic scheduling problems II — set strategies. *Zeitschrift für Operations Research* 29(3):65–104, 1985. DOI [10.1007/BF01918198](https://doi.org/10.1007/BF01918198).
- R. H. Möhring, A. S. Schulz, M. Uetz. Approximation in stochastic scheduling: the power of LP-based priority policies. *Journal of the ACM* 46(6):924–942, 1999. DOI [10.1145/331524.331530](https://doi.org/10.1145/331524.331530). Crossref gives the title as "Approximation in stochastic scheduling"; the subtitle is unverified.

These connections identify prior mathematical tools and results. They do not establish priority or novelty of any
dispat statement. The rows marked "candidate" have had no literature search beyond this table.
