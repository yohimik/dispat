(* SPDX-License-Identifier: GPL-3.0-or-later
   Copyright (c) 2026 yohimik *)

(* Optional exact checks for the owner-lane inapproximability theorem in
   FINDINGS.md: the no-M1 fact, Lemma 0, the chain-of-bottlenecks proposition,
   clauses I1 to I4, and Remarks B1 and B2 on clause 3 of the dispat theorem
   in MATH.md section 8.
   Run from any directory: wolframscript -file specs/ccme-spec/verify-inapproximability.wls
   or: mathics --file specs/ccme-spec/verify-inapproximability.wls
   Finite enumeration below is evidence for small cases, not a proof for all
   instances; the proofs are in FINDINGS.md. Most claims have a control; see
   the comment at each.
   Some exhaustive searches take minutes in Mathics; a whole run takes about
   half an hour on one core. *)

Print["Wolfram Language: ", $Version];

(* As in verify-math.wls: Mathics counts evaluations against $IterationLimit
   per top-level statement, so the limit is raised for the whole file. *)
$IterationLimit = 10^9;

(* Bound runaway evaluation, as in verify-math.wls. The exhaustive searches
   here are longer than those of verify-math.wls, so the default bound of
   one check is longer. An explicit limit applies to every check. *)
mathicsTimeoutSetting = Environment["DISPAT_MATHICS_TIMEOUT_SECONDS"];
mathicsTimeoutSeconds = Which[
  mathicsTimeoutSetting === $Failed, 3600,
  StringQ[mathicsTimeoutSetting] && StringLength[mathicsTimeoutSetting] > 0 &&
      StringFreeQ[mathicsTimeoutSetting, RegularExpression["[^0-9]"]],
    FromDigits[mathicsTimeoutSetting],
  True, $Failed];
If[!IntegerQ[mathicsTimeoutSeconds] || mathicsTimeoutSeconds < 1,
  Print["FAIL DISPAT_MATHICS_TIMEOUT_SECONDS must be a positive decimal integer"];
  Exit[1]];

(* Every check that passes adds one to checksPassed, and the last statement
   of the file compares it with checksRequired, the number of lines that
   start, after their indent, with a call of requireTrue, less its
   definition. So every check is its own top-level statement: none runs in
   a loop. A check that an interpreter abandons prints neither PASS nor FAIL
   and is not counted, and the run then fails at the end. A failing check is
   reported and the run continues; it still ends non-zero. *)
checksPassed = 0;
checksFailed = {};
recordPass[label__] := (checksPassed++; Print["PASS ", label]);
recordFail[label_, detail_] := (AppendTo[checksFailed, label]; Print["FAIL ", label, ": ", detail]);
SetAttributes[requireTrue, HoldRest];
requireTrue[label_, expression_] := Module[{answer},
  answer = CheckAbort[Check[TimeConstrained[expression, mathicsTimeoutSeconds, $TimedOut], $Failed], $Aborted];
  If[TrueQ[answer], recordPass[label], recordFail[label, InputForm[answer]]]
];

(* ---------------------------------------------------------------------
   Instance format. Tasks are 1..n. owner[[j]] is the exclusive owner lane of
   task j (0: no lane, e.g. a slot task with unlimited slots). preds[[j]] is
   the list of immediate predecessors of j. dur[[j]] >= 0 is its duration.
   Only owner lanes and the recording capacity mrec can bind. mrec here caps
   the number of running tasks; it does not model the reservation of
   section 13.11 from readiness through the record. In every instance below
   mrec is at least the number of record units that can be ready and
   unfinished at once, so the reservation never binds either. For I1, with
   mrec = k, the check "I1 reservation" computes that number along the
   optimal schedule; every other family passes mrec = n, the number of all
   tasks, which no count of ready units can exceed.
   --------------------------------------------------------------------- *)

readyQ[j_, preds_, done_] := AllTrue[preds[[j]], MemberQ[done, #] &];
predsOf[n_, edges_] := Table[Select[edges, #[[2]] == j &][[All, 1]], {j, 1, n}];
fiveListForLemma = {
  {{{1, 2}, {2, 3}, {3, 4}, {4, 5}}, {1, 2, 1, 2, 1}},
  {{{1, 3}, {2, 3}, {3, 5}, {4, 5}}, {1, 1, 2, 2, 1}},
  {{}, {1, 1, 1, 2, 2}},
  {{{1, 4}, {2, 5}}, {1, 1, 2, 1, 2}}};

(* Event simulation of a nonpreemptive schedule.
   mode "priority": when lane and capacity are free, start the ready task with
   the least key[j, readyTime].  mode "order": orders is a list
   {owner -> list of its tasks}; an owner's next task is the first unstarted one
   of its list, and a task starts as soon as it is ready, its lane is free and it
   is next. Returns the makespan, or Infinity on a deadlock. *)
simulate[n_, owner_, dur_, preds_, mrec_, mode_, key_, orders_] := Module[
  {t = 0, done = {}, running = {}, started = {}, readyTime = Table[Infinity, {n}],
   cands, pick, finished, busyOwners, progress, nextOf, stuck = False, guard = 0},
  nextOf[o_] := Module[{rest = Select[o /. orders, !MemberQ[started, #] &]},
    If[rest === {}, 0, First[rest]]];
  While[Length[done] < n && !stuck && guard < 10 n + 10,
    guard++;
    finished = Select[running, #[[2]] == t &];
    done = Union[done, finished[[All, 1]]];
    running = Select[running, #[[2]] != t &];
    Do[If[readyTime[[j]] === Infinity && readyQ[j, preds, done], readyTime[[j]] = t], {j, 1, n}];
    progress = True;
    While[progress,
      busyOwners = Select[owner[[#]] & /@ running[[All, 1]], # =!= 0 &];
      cands = Select[Range[n], !MemberQ[started, #] && readyTime[[#]] =!= Infinity &&
          (owner[[#]] === 0 || !MemberQ[busyOwners, owner[[#]]]) &&
          Length[running] < mrec &&
          (mode =!= "order" || owner[[#]] === 0 || nextOf[owner[[#]]] === #) &];
      If[cands === {}, progress = False,
        pick = First[SortBy[cands, key[#, readyTime[[#]]] &]];
        AppendTo[started, pick];
        AppendTo[running, {pick, t + dur[[pick]]}]]];
    If[running === {},
      If[Length[done] < n, stuck = True],
      t = Min[running[[All, 2]]]]];
  If[Length[done] < n, Infinity, t]];

(* Solver 1 (dispat owner-lane rules): the best makespan over every order of
   each owner's exclusive spans, each order run as early as the lanes, the
   precedence and the running-task cap mrec allow. *)
laneOptimum[n_, owner_, dur_, preds_, mrec_] := Module[{owners, perms, combos},
  owners = Union[Select[owner, # =!= 0 &]];
  perms = Table[Permutations[Select[Range[n], owner[[#]] === o &]], {o, owners}];
  combos = Tuples[perms];
  Min[Table[simulate[n, owner, dur, preds, mrec, "order", {#1} &,
      Thread[owners -> c]], {c, combos}]]];

(* The same optimum, faster, where the recording capacity cannot bind (mrec at
   least the number of record units, as in the reduction): for fixed owner
   orders the earliest schedule is the least fixed point of
   start[j] = max(finish of its predecessors, finish of the task before it in
   its owner's order); a wait cycle between the orders and the precedence
   leaves no fixed point within n + 1 rounds and counts as infeasible. *)
orderTime[n_, owner_, dur_, preds_, orders_] := Module[{st = Table[0, {n}], prev = Table[0, {n}], old, rounds = 0},
  Do[Do[If[i > 1, prev[[ord[[i]]]] = ord[[i - 1]]], {i, 1, Length[ord]}], {ord, orders}];
  old = {};
  While[old =!= st && rounds <= n + 1,
    old = st; rounds++;
    st = Table[Max[Join[{0}, Table[st[[q]] + dur[[q]], {q, preds[[j]]}],
        If[prev[[j]] > 0, {st[[prev[[j]]]] + dur[[prev[[j]]]]}, {}]]], {j, 1, n}]];
  If[old =!= st, Infinity, Max[st + dur]]];
laneOptimumFast[n_, owner_, dur_, preds_] := Module[{owners = Union[Select[owner, # =!= 0 &]]},
  Min[Table[orderTime[n, owner, dur, preds, c],
    {c, Tuples[Table[Permutations[Select[Range[n], owner[[#]] === o &]], {o, owners}]]}]]];

(* Solver 2 (independent UMPS solver, unit jobs): breadth-first search over
   integer time steps; a state is the set of finished jobs; each step runs at
   most one ready job per machine. Integer starts lose nothing for unit jobs
   (flooring every start of a feasible schedule keeps it feasible). *)
umpsOptimum[n_, machine_, preds_] := Module[{frontier = {{}}, steps = 0, machines, next, choices},
  machines = Union[machine];
  While[!MemberQ[frontier, Range[n]] && steps <= n,
    next = {};
    Do[
      choices = Tuples[Table[Join[{0}, Select[Range[n], !MemberQ[state, #] && machine[[#]] === m &&
          readyQ[#, preds, state] &]], {m, machines}]];
      choices = Select[DeleteCases[#, 0] & /@ choices, # =!= {} &];
      next = Join[next, Table[Sort[Join[state, c]], {c, choices}]],
      {state, frontier}];
    frontier = Union[next];
    steps++];
  If[MemberQ[frontier, Range[n]], steps, Infinity]];

longestChain[n_, dur_, preds_] := Module[{fin = Table[0, {n}], order},
  (* tasks are numbered so that predecessors have smaller numbers *)
  Do[fin[[j]] = dur[[j]] + Max[Join[{0}, fin[[preds[[j]]]]]], {j, 1, n}];
  Max[Join[{0}, fin]]];

(* ---------------------------------------------------------------------
   Clause I1: no constant factor against Bcap.
   k layers; layer i is k record-only units of owner i, record duration 1,
   x = p = 0; every unit of layer i+1 waits for every record of layer i.
   --------------------------------------------------------------------- *)
layered[k_, crossEdges_, sharedOwner_] := Module[{n = k^2, owner, preds},
  owner = Table[If[sharedOwner, Quotient[j - 1, k] + 1, j], {j, 1, n}];
  preds = Table[If[crossEdges && j > k,
      Range[(Quotient[j - 1, k] - 1) k + 1, Quotient[j - 1, k] k], {}], {j, 1, n}];
  {n, owner, Table[1, {n}], preds}];

(* Every term of Bcap with O' (clause 1), computed from the instance. Tasks
   with owner 0 are slot tasks: Wslot is their work, divided by s slots, by
   one run-wide stage limit of mstage slots, and by n node slots (all three
   given as 1 here, the smallest positive value, so the terms are as large as
   they can be). Tasks with an owner are record-only units: x = p = 0 and
   r = duration, so O = O' = sum(x + r) + max(max p, sum p / m_p, sum of p
   with x > 0). *)
bcapTerms[k_, mrec_, inst_] := Module[{n, owner, dur, preds, x, p, r, owners, oTerms, wslot, s = 1, mstage = 1, nodes = 1, recs},
  {n, owner, dur, preds} = inst;
  recs = Select[Range[n], owner[[#]] =!= 0 &];
  wslot = Total[dur[[Select[Range[n], owner[[#]] === 0 &]]]];
  x = Table[0, {n}]; p = Table[0, {n}]; r = Table[If[owner[[j]] === 0, 0, dur[[j]]], {j, 1, n}];
  owners = Union[owner[[recs]]];
  oTerms = Table[Module[{mine = Select[recs, owner[[#]] === o &], mp = 1},
      Total[x[[mine]] + r[[mine]]] + Max[Max[p[[mine]]], Total[p[[mine]]]/mp,
        Total[Pick[p[[mine]], (# > 0) & /@ x[[mine]]]]]], {o, owners}];
  {"Lk" -> longestChain[n, dur, preds], "Wslot/s" -> wslot/s, "Wrec/mrec" -> Total[r]/mrec,
   "Wunit/mrec" -> Total[x + p + r]/mrec, "stage" -> wslot/mstage, "node" -> wslot/nodes,
   "maxO'" -> Max[oTerms]}];
bcap[k_, mrec_, inst_] := Max[bcapTerms[k, mrec, inst][[All, 2]]];

(* The chain-of-bottlenecks bound with the layers as the sets S_i and the
   owner load of S_i as its load bound. *)
chainBound[k_, inst_] := Module[{n, owner, dur, preds},
  {n, owner, dur, preds} = inst;
  Sum[Max[Table[Total[dur[[Select[Range[(i - 1) k + 1, i k], owner[[#]] === o &]]]],
      {o, Union[owner[[Range[(i - 1) k + 1, i k]]]]}]], {i, 1, k}]];

i1Claim[k_] := Module[{inst = layered[k, True, True], n, owner, dur, preds},
  {n, owner, dur, preds} = inst;
  bcap[k, k, inst] == k && umpsOptimum[n, owner, preds] == k^2 &&
    If[k <= 3, laneOptimum[n, owner, dur, preds, k] == k^2, True] &&
    If[k <= 3, laneOptimumFast[n, owner, dur, preds] == k^2, True] &&
    simulate[n, owner, dur, preds, k, "priority", {#1} &, {}] == k^2 &&
    chainBound[k, inst] == k^2];
(* Diagnostics print in statements of their own: in Mathics 10.0.1, Check
   returns its failure value when Print runs inside it, so no check prints. *)
Do[Print["I1 k = ", k, ": Bcap terms with mrec = k: ", bcapTerms[k, k, layered[k, True, True]]], {k, 2, 4}];
i1Control[k_] := bcap[k, 1, layered[k, True, True]] == k^2;
requireTrue["I1 layered instance k = 2: Bcap = k, T* = k^2 by BFS and by both lane-order solvers, chain bound k^2", i1Claim[2]];
requireTrue["I1 control k = 2: recording capacity 1 makes Bcap = k^2 (with mrec = 1 the gap vanishes)", i1Control[2]];
requireTrue["I1 layered instance k = 3: Bcap = k, T* = k^2 by BFS and by both lane-order solvers, chain bound k^2", i1Claim[3]];
requireTrue["I1 control k = 3: recording capacity 1 makes Bcap = k^2 (with mrec = 1 the gap vanishes)", i1Control[3]];
requireTrue["I1 layered instance k = 4: Bcap = k, T* = k^2 by BFS, chain bound k^2", i1Claim[4]];
requireTrue["I1 control k = 4: recording capacity 1 makes Bcap = k^2 (with mrec = 1 the gap vanishes)", i1Control[4]];

i1Mutants[k_] := Module[{noEdges = layered[k, False, True], ownOwners = layered[k, True, False]},
  umpsOptimum[noEdges[[1]], noEdges[[2]], noEdges[[4]]] == k &&
    umpsOptimum[ownOwners[[1]], ownOwners[[2]], ownOwners[[4]]] == k &&
    !(umpsOptimum[noEdges[[1]], noEdges[[2]], noEdges[[4]]] == k^2)];
requireTrue["I1 mutants k = 2: without cross-layer edges T* = k, with an owner per task T* = k; the gap claim fails for both", i1Mutants[2]];
requireTrue["I1 mutants k = 3: without cross-layer edges T* = k, with an owner per task T* = k; the gap claim fails for both", i1Mutants[3]];

(* Chain-of-bottlenecks proposition on instances other than I1's. lambda(S)
   is the largest of: the longest duration in S, and each owner's record work
   inside S (the sets below hold whole units, so O and O' of S are defined).
   chainSum adds lambda over the sets; the optimum comes from the lane-order
   solver, which handles zero durations and non-unit durations. *)
lambdaOf[owner_, dur_, set_] := Max[Join[{0}, dur[[set]],
    Table[Total[dur[[Select[set, owner[[#]] === o &]]]], {o, Union[Select[owner[[set]], # =!= 0 &]]}]]];
chainSum[owner_, dur_, sets_] := Total[Table[lambdaOf[owner, dur, st], {st, sets}]];
fullyOrderedQ[n_, preds_, sets_] := Module[{anc},
  anc = Table[{}, {n}];
  Do[anc[[j]] = Union[preds[[j]], Flatten[anc[[preds[[j]]]]]], {j, 1, n}];
  AllTrue[Range[Length[sets] - 1], Function[i,
    AllTrue[sets[[i + 1]], Function[b, AllTrue[sets[[i]], MemberQ[anc[[b]], #] &]]]]]];
(* Instance A: owner 1 runs units 1, 2; task 3 is a zero-duration join (no
   owner); owner 2 runs units 4, 5, 6 after the join; unit 7 of owner 3 is in
   no set. Sets {1, 2}, {4, 5, 6}: bound 2 + 3 = 5 = T*. *)
chainA = {7, {1, 1, 0, 2, 2, 2, 3}, {1, 1, 0, 1, 1, 1, 1}, {{}, {}, {1, 2}, {3}, {3}, {3}, {}}};
(* Instance B: non-unit durations. Unit 1 of owner 1 takes 3; units 2, 3 of
   owner 2 take 1 and 2 and follow unit 1; unit 4 of owner 3 takes 1 and follows
   units 2 and 3. Sets {1}, {2, 3}, {4}: bound 3 + 3 + 1 = 7 = T*. *)
chainB = {4, {1, 2, 2, 3}, {3, 1, 2, 1}, {{}, {1}, {1}, {2, 3}}};
requireTrue["chain-of-bottlenecks: sets fully ordered and the bound holds on two further instances (a join and a task in no set; non-unit durations), here with equality",
  fullyOrderedQ[chainA[[1]], chainA[[4]], {{1, 2}, {4, 5, 6}}] &&
    fullyOrderedQ[chainB[[1]], chainB[[4]], {{1}, {2, 3}, {4}}] &&
    chainSum[chainA[[2]], chainA[[3]], {{1, 2}, {4, 5, 6}}] == 5 &&
    laneOptimum[chainA[[1]], chainA[[2]], chainA[[3]], chainA[[4]], 7] == 5 &&
    chainSum[chainB[[2]], chainB[[3]], {{1}, {2, 3}, {4}}] == 7 &&
    laneOptimum[chainB[[1]], chainB[[2]], chainB[[3]], chainB[[4]], 4] == 7];
(* Control: two owners with two independent units each; taking the two owners'
   units as S_1 and S_2 violates the ordering hypothesis, and the sum 4 then
   exceeds T* = 2. *)
chainC = {4, {1, 1, 2, 2}, {1, 1, 1, 1}, {{}, {}, {}, {}}};
requireTrue["chain-of-bottlenecks control: without the ordering hypothesis the sum exceeds T*",
  !fullyOrderedQ[4, chainC[[4]], {{1, 2}, {3, 4}}] &&
    chainSum[chainC[[2]], chainC[[3]], {{1, 2}, {3, 4}}] == 4 &&
    laneOptimum[4, chainC[[2]], chainC[[3]], chainC[[4]], 4] == 2];

(* Lemma 0: flooring the starts of a feasible schedule of unit records keeps
   it feasible and its makespan no larger. Schedules with fractional starts
   come from fixed owner orders with release times in {0, 1/3, 1/2}. *)
releaseSchedule[n_, owner_, preds_, rel_] := Module[{st = Table[0, {n}], prevOf = Table[0, {n}], last},
  (* owner order: task number order *)
  Do[last = Select[Range[j - 1], owner[[#]] === owner[[j]] &];
    If[last =!= {}, prevOf[[j]] = Last[last]], {j, 1, n}];
  Do[st[[j]] = Max[Join[{rel[[j]]}, st[[preds[[j]]]] + 1, If[prevOf[[j]] > 0, {st[[prevOf[[j]]]] + 1}, {}]]], {j, 1, n}];
  st];
feasibleUnitQ[n_, owner_, preds_, st_] :=
  AllTrue[Range[n], Function[j, AllTrue[preds[[j]], st[[j]] >= st[[#]] + 1 &]]] &&
    AllTrue[Subsets[Range[n], {2}], owner[[#[[1]]]] =!= owner[[#[[2]]]] || Abs[st[[#[[1]]]] - st[[#[[2]]]]] >= 1 &];
lemma0Data = Flatten[Table[Module[{pr = predsOf[5, inst[[1]]], st, fl},
      st = releaseSchedule[5, inst[[2]], pr, rel];
      fl = Floor[st];
      {feasibleUnitQ[5, inst[[2]], pr, st], feasibleUnitQ[5, inst[[2]], pr, fl], Max[fl] <= Max[st],
       !AllTrue[st, IntegerQ]}],
    {inst, fiveListForLemma}, {rel, {{1/3, 0, 1/2, 0, 1/3}, {1/2, 1/2, 1/3, 0, 0}, {0, 1/3, 0, 1/2, 1/2}}}], 1];
requireTrue["Lemma 0: flooring 12 feasible unit-record schedules, at least 6 with fractional starts, keeps them feasible and no longer",
  AllTrue[lemma0Data, #[[1]] && #[[2]] && #[[3]] &] && Count[lemma0Data, {_, _, _, True}] >= 6];
(* Control: with records of duration 1/2 the floor fails. The same builder
   and feasibility test, with the duration as a parameter, put two records of
   one owner at 0 and 1/2; both floor to 0, which the test rejects. *)
releaseScheduleD[n_, owner_, preds_, rel_, d_] := Module[{st = Table[0, {n}], prevOf = Table[0, {n}], last},
  Do[last = Select[Range[j - 1], owner[[#]] === owner[[j]] &];
    If[last =!= {}, prevOf[[j]] = Last[last]], {j, 1, n}];
  Do[st[[j]] = Max[Join[{rel[[j]]}, st[[preds[[j]]]] + d, If[prevOf[[j]] > 0, {st[[prevOf[[j]]]] + d}, {}]]], {j, 1, n}];
  st];
feasibleQD[n_, owner_, preds_, st_, d_] :=
  AllTrue[Range[n], Function[j, AllTrue[preds[[j]], st[[j]] >= st[[#]] + d &]]] &&
    AllTrue[Subsets[Range[n], {2}], owner[[#[[1]]]] =!= owner[[#[[2]]]] || Abs[st[[#[[1]]]] - st[[#[[2]]]]] >= d &];
requireTrue["Lemma 0 control: with duration 1/2 instead of 1, flooring a feasible schedule from the builder breaks lane disjointness",
  Module[{st = releaseScheduleD[2, {1, 1}, {{}, {}}, {0, 0}, 1/2]},
    st == {0, 1/2} && feasibleQD[2, {1, 1}, {{}, {}}, st, 1/2] && !feasibleQD[2, {1, 1}, {{}, {}}, Floor[st], 1/2]]];

(* ---------------------------------------------------------------------
   Clause I2: the reduction from unit-length UMPS preserves the optimum.
   Every DAG on 4 labelled unit jobs (edges i -> j only for i < j) with every
   assignment to 2 machines: the UMPS optimum by BFS equals the optimum of the
   owner-lane model (machine -> owner lane, job -> record-only unit with r = 1,
   edge -> record waits for record, mrec = n, every other duration zero).
   --------------------------------------------------------------------- *)
allPairs4 = Subsets[Range[4], {2}];
(* Machine names are interchangeable, so job 1 is put on machine 1. *)
reductionInstances = Flatten[Table[{e, Prepend[m, 1]}, {e, Subsets[allPairs4]}, {m, Tuples[{1, 2}, 3]}], 1];
(* The compiled side of the reduction: job j becomes a package with a
   zero-duration version task (3j - 2), a zero-duration build task (3j - 1)
   after it and after the record of each provider (the publish relation of
   section 13.11 Cross-package edges puts the provider's record before every
   stage but sign and version), and its record (3j) after its build and the
   providers' records, on the lane of its machine. *)
compiledOf[n_, machine_, edges_] := Module[{pr = predsOf[n, edges], owner, dur, preds},
  owner = Flatten[Table[{0, 0, machine[[j]]}, {j, 1, n}]];
  dur = Flatten[Table[{0, 0, 1}, {j, 1, n}]];
  preds = Flatten[Table[{{}, Join[{3 j - 2}, 3 pr[[j]]], Join[{3 j - 1}, 3 pr[[j]]]}, {j, 1, n}], 1];
  {3 n, owner, dur, preds}];
reductionResults = Table[
  Module[{pr = predsOf[4, inst[[1]]], comp = compiledOf[4, inst[[2]], inst[[1]]]},
    {umpsOptimum[4, inst[[2]], pr], laneOptimumFast[comp[[1]], comp[[2]], comp[[3]], comp[[4]]]}],
  {inst, reductionInstances}];
Print["I2: ", Length[reductionInstances], " instances; optimum values seen: ", Union[reductionResults[[All, 1]]]];
requireTrue["I2 reduction: the UMPS optimum (BFS) equals the optimum of the compiled graph with zero-duration version and build tasks and record lanes (lane-order solver) on all 512 instances with 4 unit jobs and 2 machines (job 1 on machine 1)",
  AllTrue[reductionResults, #[[1]] == #[[2]] &]];
(* Control: an owner-lane solver that forgets the lane (every task its own
   owner) disagrees with UMPS on some instance, so the check can fail. *)
requireTrue["I2 control: dropping lane exclusivity changes the optimum on some instance",
  AnyTrue[reductionInstances, Module[{pr = predsOf[4, #[[1]]]},
      umpsOptimum[4, #[[2]], pr] != laneOptimumFast[4, Range[4], Table[1, {4}], pr]] &]];
(* Five jobs, two machines, a fixed list of instances. *)
fiveList = {
  {{{1, 2}, {2, 3}, {3, 4}, {4, 5}}, {1, 2, 1, 2, 1}},
  {{{1, 3}, {2, 3}, {3, 5}, {4, 5}}, {1, 1, 2, 2, 1}},
  {{{1, 5}}, {1, 1, 1, 1, 2}},
  {{{1, 2}, {1, 3}, {1, 4}, {1, 5}}, {1, 2, 2, 2, 2}},
  {{{2, 3}, {3, 4}}, {1, 1, 2, 1, 1}},
  {{}, {1, 1, 1, 2, 2}},
  {{{1, 4}, {2, 5}}, {1, 1, 2, 1, 2}},
  {{{1, 2}, {3, 4}, {2, 5}, {4, 5}}, {1, 2, 2, 1, 1}}};
requireTrue["I2 reduction: equal optima on 8 fixed instances with 5 unit jobs and 2 machines",
  AllTrue[fiveList, Module[{pr = predsOf[5, #[[1]]]},
      umpsOptimum[5, #[[2]], pr] == laneOptimumFast[5, #[[2]], Table[1, {5}], pr] &&
        laneOptimumFast[5, #[[2]], Table[1, {5}], pr] == laneOptimum[5, #[[2]], Table[1, {5}], pr, 5]] &]];

(* Spec-fixed order: the owner's records in a topological order of the task
   graph, ties broken by the order of section 19.2 (here: by name, the task
   number). k groups of k unit records; group i is owner i; every task of
   group i+1 waits for the last-named task of group i. *)
criticalLast[k_] := Module[{n = k^2},
  {n, Table[Quotient[j - 1, k] + 1, {j, 1, n}], Table[1, {n}],
   Table[If[j > k, {Quotient[j - 1, k] k}, {}], {j, 1, n}]}];
fixedOrder[inst_] := Module[{n, owner, dur, preds},
  {n, owner, dur, preds} = inst;
  simulate[n, owner, dur, preds, n, "order", {#1} &,
    Table[o -> Select[Range[n], owner[[#]] === o &], {o, Union[owner]}]]];
(* criticalFirstOrders runs the critical task first in every group: an
   explicit feasible schedule of makespan 2k - 1, so T* <= 2k - 1; T* >= 2k - 1
   since group k cannot start before k - 1 and takes k. The exhaustive optimum
   is computed for k <= 3 only (the search for k = 4 is too slow in Mathics). *)
criticalFirstOrders[inst_, k_] := Table[o -> Join[{o k}, Range[(o - 1) k + 1, o k - 1]], {o, 1, k}];
i4aClaim[k_] := Module[{inst = criticalLast[k]},
  fixedOrder[inst] == k^2 &&
    simulate[inst[[1]], inst[[2]], inst[[3]], inst[[4]], inst[[1]], "order", {#1} &, criticalFirstOrders[inst, k]] == 2 k - 1 &&
    If[k <= 3, umpsOptimum[inst[[1]], inst[[2]], inst[[4]]] == 2 k - 1, True]];
requireTrue["I4(a) fixed order k = 2: topological order with name ties takes k^2; an explicit schedule takes 2k - 1, the optimum by exhaustive search", i4aClaim[2]];
requireTrue["I4(a) fixed order k = 3: topological order with name ties takes k^2; an explicit schedule takes 2k - 1, the optimum by exhaustive search", i4aClaim[3]];
requireTrue["I4(a) fixed order k = 4: topological order with name ties takes k^2; an explicit schedule takes 2k - 1 (optimality from the proof's lower bound, not computed)", i4aClaim[4]];
(* Control: name the critical task first in each group; the same fixed rule
   then attains 2k - 1, so the loss comes from the order, not the rule's form. *)
criticalFirst[k_] := Module[{n = k^2},
  {n, Table[Quotient[j - 1, k] + 1, {j, 1, n}], Table[1, {n}],
   Table[If[j > k, {(Quotient[j - 1, k] - 1) k + 1}, {}], {j, 1, n}]}];
requireTrue["I4(a) fixed order control: with the critical task named first the fixed order attains 2k - 1, k = 2..4",
  AllTrue[Range[2, 4], fixedOrder[criticalFirst[#]] == 2 # - 1 &]];

(* Lane arrival order (section 13.11 Records and capacity: waiting writers in
   arrival order within records). Level i: owner A_i with k - 1 fillers and a
   critical task v_i, helper owner H_i with one task h_i; fillers and h_i wait
   for v_{i-1}; v_i waits for h_i. Task numbering per level: fillers, h, v. *)
fifoFamily[k_] := Module[{per = k + 1, n, owner, preds},
  n = k per;
  owner = Flatten[Table[Join[Table[2 i - 1, {k - 1}], {2 i, 2 i - 1}], {i, 1, k}]];
  preds = Flatten[Table[Module[{base = (i - 1) per, vPrev = (i - 1) per},
      Join[Table[If[i == 1, {}, {vPrev}], {k - 1}], {If[i == 1, {}, {vPrev}]}, {{base + k}}]], {i, 1, k}], 1];
  {n, owner, Table[1, {n}], preds}];
fifoTime[inst_, tie_] := simulate[inst[[1]], inst[[2]], inst[[3]], inst[[4]], inst[[1]], "priority",
  {#2, tie[#1]} &, {}];
criticalPriority = {-#1} &;
requireTrue["I4(b) lane arrival order: k^2 for k = 3..6 under three tie rules, while a critical-first schedule takes 3k - 2",
  AllTrue[Range[3, 6], Function[k, Module[{inst = fifoFamily[k]},
      fifoTime[inst, (#) &] == k^2 && fifoTime[inst, (-#) &] == k^2 &&
        fifoTime[inst, (Mod[7 # + 3, 11]) &] == k^2 &&
        simulate[inst[[1]], inst[[2]], inst[[3]], inst[[4]], inst[[1]], "priority", criticalPriority, {}] == 3 k - 2]]]];
(* Control: without the helper task the critical task arrives together with
   the fillers, and a tie rule that prefers it escapes k^2; so the k^2 claim
   needs the later arrival, not only the queue. *)
fifoNoHelper[k_] := Module[{inst = fifoFamily[k], per = k + 1},
  {inst[[1]], inst[[2]], inst[[3]],
   Table[If[Mod[j, per] == 0, If[j == per, {}, {j - per}], inst[[4, j]]], {j, 1, inst[[1]]}]}];
requireTrue["I4(b) lane arrival order control: without the helper a tie rule preferring the critical task finishes below k^2, k = 3..5",
  AllTrue[Range[3, 5], fifoTime[fifoNoHelper[#], (-#) &] < #^2 &]];

(* I4(c): the normative one-at-a-time reading of section 19.3 runs every
   publication and record in one total order. k owners with one independent
   unit record each then take k, against T* = 1 when records of different
   owners may run concurrently (mrec >= k). *)
oneAtATime[k_] := {k, Range[k], Table[1, {k}], Table[{}, {k}]};
requireTrue["I4(c) one-at-a-time order: k owners with one independent unit record each take k against T* = 1, k = 2..5",
  AllTrue[Range[2, 5], Function[k, Module[{inst = oneAtATime[k]},
      simulate[k, Table[1, {k}], inst[[3]], inst[[4]], k, "priority", {#1} &, {}] == k &&
        laneOptimum[k, inst[[2]], inst[[3]], inst[[4]], k] == 1]]]];
requireTrue["I4(c) control: with mrec = 1 the concurrent optimum is also k, so the gap needs concurrent records",
  AllTrue[Range[2, 4], laneOptimum[#, Range[#], Table[1, {#}], Table[{}, {#}], 1] == # &]];

(* ---------------------------------------------------------------------
   Clause I3: online lower bound with hidden durations.
   Group tree of depth k: each group has k tasks on its own owner; task c of
   group g unlocks child group (g, c). Active groups: the root, and the child
   of the task finished last in an active group. Active tasks take 1, all
   other tasks take eps = 1/k^2. Policies start, whenever a lane is free, the
   ready task of that lane with the least priority value.
   --------------------------------------------------------------------- *)
(* Groups are lists of child indices from the root ({} is the root). A task is
   {group, c}. *)
groupsOf[k_] := Flatten[Table[Tuples[Range[k], d], {d, 0, k - 1}], 1];

lookup[rules_, key_] := First[Cases[rules, Rule[key, v_] :> v]];
parentTask[g_] := {Most[g], Last[g]};

(* One simulator for the deterministic adversary and the randomised draw.
   prio[task, hist] orders the ready units of a free lane (least first); hist
   is the list of {task, start, finish} completed so far, so a priority may
   depend on everything observed. delay[g] >= 0 holds group g's units back
   for that long after the group becomes ready (an idling policy). rule is
   "last" (the child of the unit finished last in an active group is active),
   "first" (control), or a list of k - 1 fixed child choices (randomised form).
   Returns {makespan, path of activating units, units completed}. *)
runTree[k_, prio_, delay_, rule_, eps_] := Module[
  {t = 0, running = {}, done = {}, hist = {}, active, readyAt = {{} -> 0}, finishedIn, busy, cands, pick, d, fin,
   path = {}, guard = 0, nexts, eligibleQ, pending},
  active = If[ListQ[rule], Table[Take[rule, dd], {dd, 0, k - 1}], {{}}];
  eligibleQ[g_] := lookup[readyAt, g] + delay[g] <= t;
  While[guard < 10^5, guard++;
    fin = Select[running, #[[3]] == t &];
    Do[
      Module[{task = f[[1]], g = f[[1, 1]]},
        AppendTo[done, task]; AppendTo[hist, f];
        finishedIn = Count[done, {g, _}];
        If[!ListQ[rule] && MemberQ[active, g] && If[rule === "last", finishedIn == k, finishedIn == 1],
          AppendTo[active, Append[g, task[[2]]]]; AppendTo[path, task]];
        If[ListQ[rule] && MemberQ[active, g] && Length[g] < k - 1 && rule[[Length[g] + 1]] == task[[2]],
          AppendTo[path, task]];
        If[ListQ[rule] && MemberQ[active, g] && Length[g] == k - 1 && finishedIn == k, AppendTo[path, task]];
        If[Length[g] < k - 1, AppendTo[readyAt, Append[g, task[[2]]] -> t]]],
      {f, fin}];
    running = Select[running, #[[3]] != t &];
    busy = running[[All, 1, 1]];
    Do[
      If[!MemberQ[busy, g] && eligibleQ[g],
        cands = Select[Table[{g, c}, {c, 1, k}], !MemberQ[done, #] && !MemberQ[running[[All, 1]], #] &];
        If[cands =!= {},
          pick = First[SortBy[cands, prio[#, hist] &]];
          d = If[MemberQ[active, g], 1, eps];
          AppendTo[running, {pick, t, t + d}]]],
      {g, readyAt[[All, 1]]}];
    pending = Select[readyAt[[All, 1]], Function[g, lookup[readyAt, g] + delay[g] > t &&
        Count[done, {g, _}] + Count[running[[All, 1]], {g, _}] < k]];
    nexts = Join[running[[All, 3]], Table[lookup[readyAt, g] + delay[g], {g, pending}]];
    If[nexts === {}, Break[]];
    t = Min[nexts]];
  {t, path, Length[done]}];
noDelay = (0) &;

(* The offline schedule of the proof: in active group l (level l = 1..k) run
   the task that unlocks the next active group first, at time l - 1, then the
   other k - 1 tasks back to back; every inactive group starts when its parent
   task ends and runs its k tasks back to back. Feasibility is checked
   explicitly against the instance the adversary fixed. *)
offlineSchedule[k_, path_, eps_] := Module[{groups = groupsOf[k], activeGroups, start = {}, dur = {},
   feasible, makespan, order, tasks},
  activeGroups = FoldList[Append[#1, #2[[2]]] &, {}, Most[path]];
  Do[
    Module[{isActive = MemberQ[activeGroups, g], parentFinish, crit, d0, t0},
      d0 = If[isActive, 1, eps];
      parentFinish = If[g === {}, 0, lookup[start, parentTask[g]] + lookup[dur, parentTask[g]]];
      order = Range[k];
      If[isActive && Length[g] < k - 1,
        crit = Select[path, #[[1]] === g &][[1, 2]];
        order = Join[{crit}, DeleteCases[Range[k], crit]]];
      t0 = parentFinish;
      Do[AppendTo[start, {g, c} -> t0]; AppendTo[dur, {g, c} -> d0]; t0 = t0 + d0, {c, order}]],
    {g, groups}];
  tasks = start[[All, 1]];
  feasible = Length[tasks] == k Length[groups] &&
    AllTrue[tasks, Function[task, task[[1]] === {} ||
        lookup[start, task] >= lookup[start, parentTask[task[[1]]]] + lookup[dur, parentTask[task[[1]]]]]] &&
    AllTrue[groups, Function[g, Module[{iv = Sort[Table[{lookup[start, {g, c}], lookup[start, {g, c}] + lookup[dur, {g, c}]}, {c, 1, k}]]},
        AllTrue[Range[k - 1], iv[[#, 2]] <= iv[[# + 1, 1]] &]]]] &&
    AllTrue[tasks, lookup[dur, #] == If[MemberQ[activeGroups, #[[1]]], 1, eps] &];
  makespan = Max[Table[lookup[start, task] + lookup[dur, task], {task, tasks}]];
  {feasible, makespan}];

(* Tested policies: three fixed priorities, two history-dependent ones and an
   idling one. "rotating" prefers the unit whose index follows the number of
   completions observed so far; "short-count" prefers the unit whose index
   follows the number of completions observed with duration below 1 (units
   seen to lie in inactive groups); "idling" holds every group back by 1/2
   and then takes the lowest index. These are tests of the proof, which
   covers every nonanticipating policy; they are not exhaustive. *)
policies[k_] := {
  {"lowest index", (#1[[2]]) &, noDelay},
  {"highest index", (-#1[[2]]) &, noDelay},
  {"fixed pseudo-random", (Mod[13 #1[[2]] + 7 Length[#1[[1]]] + 3 Total[#1[[1]]], 17]) &, noDelay},
  {"rotating (history-dependent)", (Mod[#1[[2]] - Length[#2] - 1, k]) &, noDelay},
  {"short-count (history-dependent)", (Mod[#1[[2]] - Count[#2, h_ /; h[[3]] - h[[2]] < 1] - 1, k]) &, noDelay},
  {"idling 1/2", (#1[[2]]) &, (1/2) &}};

i3Claim[k_, i_] := Module[{pol = policies[k][[i]], res, off},
  res = runTree[k, pol[[2]], pol[[3]], "last", 1/k^2];
  off = offlineSchedule[k, res[[2]], 1/k^2];
  res[[3]] == k Length[groupsOf[k]] && res[[1]] >= k^2 && off[[1]] && off[[2]] < 2 k && off[[2]] >= 2 k - 1];
requireTrue["I3 k = 2, tested policy lowest index: online >= k^2, feasible offline schedule < 2k", i3Claim[2, 1]];
requireTrue["I3 k = 2, tested policy highest index: online >= k^2, feasible offline schedule < 2k", i3Claim[2, 2]];
requireTrue["I3 k = 2, tested policy fixed pseudo-random: online >= k^2, feasible offline schedule < 2k", i3Claim[2, 3]];
requireTrue["I3 k = 2, tested policy rotating (history-dependent): online >= k^2, feasible offline schedule < 2k", i3Claim[2, 4]];
requireTrue["I3 k = 2, tested policy short-count (history-dependent): online >= k^2, feasible offline schedule < 2k", i3Claim[2, 5]];
requireTrue["I3 k = 2, tested policy idling 1/2: online >= k^2, feasible offline schedule < 2k", i3Claim[2, 6]];
requireTrue["I3 k = 3, tested policy lowest index: online >= k^2, feasible offline schedule < 2k", i3Claim[3, 1]];
requireTrue["I3 k = 3, tested policy highest index: online >= k^2, feasible offline schedule < 2k", i3Claim[3, 2]];
requireTrue["I3 k = 3, tested policy fixed pseudo-random: online >= k^2, feasible offline schedule < 2k", i3Claim[3, 3]];
requireTrue["I3 k = 3, tested policy rotating (history-dependent): online >= k^2, feasible offline schedule < 2k", i3Claim[3, 4]];
requireTrue["I3 k = 3, tested policy short-count (history-dependent): online >= k^2, feasible offline schedule < 2k", i3Claim[3, 5]];
requireTrue["I3 k = 3, tested policy idling 1/2: online >= k^2, feasible offline schedule < 2k", i3Claim[3, 6]];
(* Controls. (a) An adversary that activates the child of the task finished
   first lets a work-conserving policy finish below k^2. (b) With inactive
   tasks of duration 1 instead of eps the same offline construction is not
   below 2k, so the bound needs k (k - 1) eps < 1. *)
requireTrue["I3 control: activating the first-finished child gives online < k^2 for k = 3",
  runTree[3, (#1[[2]]) &, noDelay, "first", 1/9][[1]] < 9];
requireTrue["I3 control: with inactive duration 1 the offline construction is not below 2k (k = 2, 3)",
  AllTrue[{2, 3}, Function[k, Module[{res = runTree[k, (#1[[2]]) &, noDelay, "last", 1]},
      offlineSchedule[k, res[[2]], 1][[2]] >= 2 k]]]];
(* Randomised form: the active child uniform and independent per depth; the
   exact mean over every draw of the k - 1 choices. *)
meanOnline[k_, pol_] := Module[{paths = Tuples[Range[k], k - 1]},
  Total[Table[runTree[k, pol[[2]], pol[[3]], pth, 1/k^2][[1]], {pth, paths}]]/Length[paths]];
i3Randomised[k_] := AllTrue[policies[k], meanOnline[k, #] >= (k^2 + 2 k - 1)/2 &];
requireTrue["I3 randomised form k = 2: mean online over uniform active children >= (k^2 + 2k - 1)/2 for the six tested policies", i3Randomised[2]];
requireTrue["I3 randomised form k = 3: mean online over uniform active children >= (k^2 + 2k - 1)/2 for the six tested policies", i3Randomised[3]];
requireTrue["I3 randomised control: the mean is below the deterministic k^2, so the k^2 bound needs the adaptive choice (k = 3)",
  meanOnline[3, policies[3][[1]]] < 9];

(* ---------------------------------------------------------------------
   Clause-3 sanity and Remark B1 (not in verify-math.wls). Disjoint pools; a
   schedule that never idles a pool slot while a task for the pool is ready,
   ready tasks taken in the order of a priority list.
   --------------------------------------------------------------------- *)
poolSim[n_, pool_, dur_, preds_, caps_, prio_] := Module[{t = 0, done = {}, running = {}, started = {}, cands, fin, free, guard = 0},
  While[Length[done] < n && guard < 200, guard++;
    fin = Select[running, #[[2]] == t &];
    done = Union[done, fin[[All, 1]]];
    running = Select[running, #[[2]] != t &];
    Do[
      free = caps[[q]] - Count[pool[[running[[All, 1]]]], q];
      cands = Select[prio, !MemberQ[started, #] && pool[[#]] == q && readyQ[#, preds, done] &];
      Do[AppendTo[started, c]; AppendTo[running, {c, t + dur[[c]]}], {c, Take[cands, Min[free, Length[cands]]]}],
      {q, 1, Length[caps]}];
    If[running === {}, Break[]];
    t = Min[running[[All, 2]]]];
  t];
(* Two pools, every DAG on 4 tasks, task 1 in pool 1 (pool names are
   interchangeable), m1, m2 in {1, 2}; three variants of durations and
   priority: {2, 1, 1, 2} by task number, {2, 1, 1, 2} by reverse number,
   {1, 3, 2, 1} by task number. 6144 schedules. *)
clause3Cases = Flatten[Table[{e, Prepend[pl, 1], {m1, m2}}, {e, Subsets[allPairs4]}, {pl, Tuples[{1, 2}, 3]}, {m1, 1, 2}, {m2, 1, 2}], 3];
clause3Variants = {{{2, 1, 1, 2}, {1, 2, 3, 4}}, {{2, 1, 1, 2}, {4, 3, 2, 1}}, {{1, 3, 2, 1}, {1, 2, 3, 4}}};
clause3Data = Flatten[Table[Module[{pr = predsOf[4, cs[[1]]], pl = cs[[2]], caps = cs[[3]], du = vr[[1]], tt, lk, w1, w2},
    tt = poolSim[4, pl, du, pr, caps, vr[[2]]];
    lk = longestChain[4, du, pr];
    w1 = Total[Pick[du, (# == 1) & /@ pl]]; w2 = Total[Pick[du, (# == 2) & /@ pl]];
    {tt, lk, w1/caps[[1]], w2/caps[[2]], Max[caps]}], {vr, clause3Variants}, {cs, clause3Cases}], 1];
Print["clause 3 / Remark B1: ", Length[clause3Data], " schedules"];
requireTrue["clause 3 sanity: two pools over 6144 schedules (3 duration/priority variants), T <= Lk + W1/m1 + W2/m2 <= 3 max(...)",
  AllTrue[clause3Data, #[[1]] <= #[[2]] + #[[3]] + #[[4]] && #[[2]] + #[[3]] + #[[4]] <= 3 Max[#[[2]], #[[3]], #[[4]]] &]];
requireTrue["clause 3 control: dropping Lk from the bound fails on some case",
  AnyTrue[clause3Data, #[[1]] > #[[3]] + #[[4]] &]];
requireTrue["Remark B1: over the same 6144 schedules, T <= W1/m1 + W2/m2 + (1 - 1/max(m1, m2)) Lk <= (3 - 1/max(m1, m2)) max(...)",
  AllTrue[clause3Data, #[[1]] <= #[[3]] + #[[4]] + (1 - 1/#[[5]]) #[[2]] &&
      #[[3]] + #[[4]] + (1 - 1/#[[5]]) #[[2]] <= (3 - 1/#[[5]]) Max[#[[2]], #[[3]], #[[4]]] &]];
(* Equality instances: Graham's sharp family in pool 1 of a two-pool system
   with pool 2 empty: s (s - 1) unit jobs before one job of length s in the
   priority, m1 = s, m2 = 1. T = 2s - 1 = W1/m1 + W2/m2 + (1 - 1/s) Lk. The
   coefficient (1 - 1/max m) - 1/10 then fails, so the coefficient is the
   least that holds on these instances. *)
grahamPool[sz_] := Module[{nn = sz (sz - 1) + 1},
  {nn, Table[1, {nn}], Join[Table[1, {nn - 1}], {sz}], Table[{}, {nn}], {sz, 1}, Range[nn]}];
requireTrue["Remark B1 equality: Graham's family in pool 1 attains the bound exactly, s = 2..4",
  AllTrue[Range[2, 4], Function[sz, Module[{g = grahamPool[sz], tt},
      tt = poolSim[g[[1]], g[[2]], g[[3]], g[[4]], g[[5]], g[[6]]];
      tt == 2 sz - 1 && tt == Total[g[[3]]]/sz + 0 + (1 - 1/sz) longestChain[g[[1]], g[[3]], g[[4]]]]]]];
requireTrue["Remark B1 control: the coefficient (1 - 1/max m) - 1/10 fails on the equality instances",
  AllTrue[Range[2, 4], Function[sz, Module[{g = grahamPool[sz], tt},
      tt = poolSim[g[[1]], g[[2]], g[[3]], g[[4]], g[[5]], g[[6]]];
      tt > Total[g[[3]]]/sz + (1 - 1/sz - 1/10) longestChain[g[[1]], g[[3]], g[[4]]]]]]];

(* Remark B2(iii): one stage pool of m = 2 slots and two owner lanes read as
   one-slot pools. Every DAG on 4 tasks, every assignment with task 1 in the
   stage pool, durations {2, 1, 1, 2}, priority by task number:
   T <= Lk + W/m + W_o1 + W_o2 <= (q + q_o + 1) Bcap with q = 1, q_o = 2. *)
b2Cases = Flatten[Table[{e, Prepend[pl, 1]}, {e, Subsets[allPairs4]}, {pl, Tuples[{1, 2, 3}, 3]}], 1];
b2Data = Table[Module[{pr = predsOf[4, cs[[1]]], pl = cs[[2]], du = {2, 1, 1, 2}, caps = {2, 1, 1}, tt, lk, ws},
    tt = poolSim[4, pl, du, pr, caps, {1, 2, 3, 4}];
    lk = longestChain[4, du, pr];
    ws = Table[Total[Pick[du, (# == q) & /@ pl]]/caps[[q]], {q, 1, 3}];
    {tt, lk, ws}], {cs, b2Cases}];
requireTrue["Remark B2(iii): over 1728 schedules with one 2-slot pool and two owner lanes, T <= Lk + W/m + W_o1 + W_o2 <= 4 Bcap",
  AllTrue[b2Data, #[[1]] <= #[[2]] + Total[#[[3]]] && #[[2]] + Total[#[[3]]] <= 4 Max[Join[{#[[2]]}, #[[3]]]] &]];
requireTrue["Remark B2(iii): none of the 1728 schedules exceeds 2 Bcap",
  AllTrue[b2Data, #[[1]] <= 2 Max[Join[{#[[2]]}, #[[3]]]] &]];
(* Control: none of the 1728 small schedules exceeds 2 Bcap, so the control
   uses I1's instance for k = 3 read as three one-slot owner pools (q = 0,
   q_o = 3): T = 9 = 3 Bcap, which breaks a factor of 2 while meeting the
   bound Lk + sum W_o = 12 = (q_o + 1) Bcap with equality. *)
requireTrue["Remark B2(iii) control: on I1's instance (k = 3) as three one-slot pools T = 9 = 3 Bcap > 2 Bcap, and T <= Lk + sum W_o = 12 = (q_o + 1) Bcap",
  Module[{inst = layered[3, True, True], tt, lk},
    tt = poolSim[9, inst[[2]], inst[[3]], inst[[4]], {1, 1, 1}, Range[9]];
    lk = longestChain[9, inst[[3]], inst[[4]]];
    tt == 9 && lk == 3 && tt > 2 Max[lk, 3] && tt <= lk + 9 && lk + 9 == 4 Max[lk, 3]]];

(* I1 reservation: along the optimal schedule of I1 (records back to back in
   task order, record j on [j - 1, j]), count at each integer time the units
   that are ready (every predecessor finished) and unfinished; under the
   reservation of section 13.11 each holds one unit of mrec. The maximum is k,
   so mrec = k suffices and mrec = k - 1 would bind. *)
maxReadyUnfinished[k_] := Module[{inst = layered[k, True, True], n = k^2},
  Max[Table[Count[Range[n], j_ /; AllTrue[inst[[4, j]], # <= t &] && j > t], {t, 0, n - 1}]]];
requireTrue["I1 reservation: at most k units are ready and unfinished at once on the optimal schedule, k = 2..4",
  AllTrue[Range[2, 4], maxReadyUnfinished[#] == # &]];
requireTrue["I1 reservation, corollary of the previous check: the maximum exceeds k - 1, so mrec = k - 1 would bind, k = 2..4",
  AllTrue[Range[2, 4], maxReadyUnfinished[#] > # - 1 &]];

(* Without M1 (records of different owners never concurrent), every record
   runs alone, so T* >= Wrec, the summed record work; a non-idling serial
   order that follows the graph meets it. Here mrec = 1 caps the running
   tasks, which is that serial model, and the index order is topological. *)
noM1Instances = {layered[3, True, True], criticalLast[3], fifoFamily[3], oneAtATime[4],
   compiledOf[4, {1, 2, 1, 2}, {{1, 2}, {1, 3}, {3, 4}}]};
requireTrue["No M1: with records serial a non-idling topological order finishes at Wrec on the I1, I4(a), I4(b), I4(c) and a compiled I2 instance",
  AllTrue[noM1Instances, simulate[#[[1]], #[[2]], #[[3]], #[[4]], 1, "priority", {#1} &, {}] == Total[#[[3]]] &]];
requireTrue["No M1 control: with concurrent records (mrec = k) the I4(c) instance finishes at 1 < Wrec = k, k = 2..5",
  AllTrue[Range[2, 5], Function[k, simulate[k, Range[k], Table[1, {k}], Table[{}, {k}], k, "priority", {#1} &, {}] == 1 && 1 < k]]];

(* ---------------------------------------------------------------------
   Finite witnesses for the narrowed wording of the owner-lane results:
   the request and grant model, the serial comparison, the I1 token
   accounting at every capacity up to k, the exact offline optimum and the
   rank argument of I3, the prompt-start assumption of I4, the strict
   comparison of Remark B2(iii), and arithmetic boundaries of the cited
   results. Every symbol of this block starts with olw. Each check
   evaluates a claim and its control together and passes only on the pair
   {True, False}: the claim holds and its control fails. Intervals are
   half open. These finite checks do not verify the cited papers.
   --------------------------------------------------------------------- *)

olwPair[claim_, control_] := {claim, control} === {True, False};
olwPeak[windows_] := Max[Table[
  Total[Table[If[olwW[[1]] <= olwT < olwW[[2]], 1, 0], {olwW, windows}]],
  {olwT, windows[[All, 1]]}]];

(* A request holds no token: a second record granted when the first ends
   fits one token; granted at its request it does not. *)
olwGrant[start_] := olwPeak[{{0, 1}, {start, 2}}] <= 1;
requireTrue["Request and grant: a request waits without a token; one token fits two records only if the second is granted when the first ends",
  olwPair[olwGrant[1], olwGrant[0]]];

(* Separate owners. A and B are ready at zero with durations 1 and 2. A
   unlocks C and D at time 1. Grant C first and D when a token returns.
   Token chains A-C and B-D make both grants attainable with two tokens. *)
olwFour[dGrant_] := Module[{aEnd = 1, bEnd = 2, cGrant = 1, dEnd = dGrant + 1},
  dGrant >= aEnd && dGrant >= bEnd && cGrant >= aEnd &&
    olwPeak[{{0, aEnd}, {0, bEnd}, {cGrant, cGrant + 1}, {dGrant, dEnd}}] <= 2 &&
    Max[cGrant + 1, dEnd] == 3];
requireTrue["Request and grant: with two tokens a deferred grant of D finishes at 3, and granting D at its request exceeds the capacity",
  olwPair[olwFour[2], olwFour[1]]];

(* A then B on one owner with one token. Giving B the only token would
   create the cycle B finish -> A grant -> A finish -> B start. *)
olwStarts[ready_, admitted_] := Count[Intersection[ready, admitted], 1] == 1;
requireTrue["Request and grant: with one token admitting the owner's first record lets it start, and admitting the second alone blocks the first",
  olwPair[olwStarts[{1, 2}, {1}], olwStarts[{1, 2}, {2}]]];

(* Serial execution that starts every record without delay takes Wrec;
   an idle unit makes it longer. *)
olwSerial[d_, delay_] := Last[FoldList[Plus, delay, d]] == Total[d];
requireTrue["Serial comparison: records started without delay finish at Wrec, and one idle unit does not",
  olwPair[olwSerial[{1, 2, 1}, 0], olwSerial[{1, 2, 1}, 1]]];

(* A zero-duration task closes at readiness inside a positive interval. *)
olwZero[wait_] := Module[{olwTz = If[wait, 2, 1]},
  olwTz == 1 && olwPeak[{{0, 2}, {olwTz, olwTz}}] == 1];
requireTrue["Request and grant: a zero-duration task closes at readiness without a token, and a delayed closure does not",
  olwPair[olwZero[False], olwZero[True]]];

(* A literal reservation from request time can break the left shift: A's
   two children both reserve when A finishes, and B finishes at 2. *)
olwLiteral[aEnd_] := olwPeak[{{0, aEnd}, {0, 2}, {aEnd, aEnd + 1}, {aEnd, aEnd + 1}}] <= 2;
requireTrue["Request and grant: two children of A reserving at A's finish fit two tokens only if A ends with B",
  olwPair[olwLiteral[2], olwLiteral[1]]];

(* I1. k layers that must finish in turn, k unit jobs per lane per layer.
   Dropping the layer barrier allows simultaneous layers. *)
olwLayerEnd[k_, step_] := Max[Table[(olwI - 1) step + olwJ, {olwI, k}, {olwJ, k}]];
requireTrue["I1 wording: k barriers between layers give T* = k^2, k = 1..5, and without barriers k = 3 does not finish at 9",
  olwPair[And @@ Table[olwLayerEnd[k, k] == k^2, {k, 1, 5}], olwLayerEnd[3, 0] == 9]];

(* I1. The named duration-based terms equal k at mrec = k; time held from
   grant at readiness, divided by k, exceeds k already at k = 2. *)
olwTerms[k_, elapsed_] := Module[{rec = k k, owner = k, span = k, slot = 0, unit},
  unit = If[elapsed, Total[Flatten[Table[olwJ, {olwI, k}, {olwJ, k}]]], rec];
  Max[span, slot, owner, rec/k, unit/k] == k];
requireTrue["I1 wording: the named duration-based terms of Bcap equal k at mrec = k, k = 1..5, and counting time held from readiness does not give k at k = 2",
  olwPair[And @@ Table[olwTerms[k, False], {k, 1, 5}], olwTerms[2, True]]];
olwHeld[k_, reserve_] := Total[Flatten[Table[
  olwJ - If[reserve, 0, olwJ - 1], {olwI, k}, {olwJ, k}]]]/k;
requireTrue["I1 wording: token time held from readiness divided by k is k(k + 1)/2, k = 1..5, and time spent executing alone does not give 6 at k = 3",
  olwPair[And @@ Table[olwHeld[k, True] == k (k + 1)/2, {k, 1, 5}], olwHeld[3, False] == 6]];

(* I1. Token h passes from record h to record h + m. One new job per time
   unit can start even when a grant has to wait. *)
olwLayer[k_, m_] := Module[{g = Table[Max[0, olwJ - m], {olwJ, k}], f = Range[k]},
  {Max[g], Max[f], olwPeak[Transpose[{g, f}]]}];
requireTrue["I1 wording: in one layer of k = 4 with m tokens, grant j waits until max(0, j - m) while the layer still ends at k, m = 4, 3, 1",
  olwPair[olwLayer[4, 4] == {0, 4, 4} && olwLayer[4, 3] == {1, 4, 3} && olwLayer[4, 1] == {3, 4, 1},
    olwLayer[4, 3][[2]] > olwLayer[4, 4][[2]]]];
olwGap[k_, m_] := k^2/Max[k, k^2/m];
requireTrue["I1 wording: for 1 <= mrec <= k the optimum k^2 over the named bound k^2/mrec is mrec, k = 2..5, and is not 1 at k = 4, mrec = 2",
  olwPair[And @@ Flatten[Table[olwGap[k, m] == m, {k, 2, 5}, {m, 1, k}]], olwGap[4, 2] == 1]];

(* I3. A run that never finishes costs infinity, even beside a finite
   outcome, and one stalled path of a finite uniform support makes the
   mean infinite. *)
olwWorst[times_] := Max[times];
requireTrue["I3 wording: a supported input on which the run never finishes makes the worst cost infinite, and a finished one does not",
  olwPair[olwWorst[{3, Infinity}] === Infinity, olwWorst[{3}] === Infinity]];
olwStall[paths_] := Total[paths]/Length[paths] === Infinity;
requireTrue["I3 wording: one stalled path of a finite uniform support makes the expected cost infinite, and finite paths do not",
  olwPair[olwStall[{3, 4, 5, Infinity}], olwStall[{3, 4, 5, 9}]]];

(* I3. Offline active levels, with the child-unlocking unit first. Bound
   the inactive suffix that branches off at each active level; the final
   level forces k - 1 earlier completions and k units on one lane. *)
olwPath[k_, rank_, eps_] := Max[Table[(olwL - 1) rank + k + (k - olwL) k eps, {olwL, k}]];
olwOffline[k_, rank_, eps_] := olwPath[k, rank, eps] == (k - 1) + k;
requireTrue["I3 wording: with eps = 1/k^2 the clairvoyant schedule ends at T* = 2k - 1, k = 2..6, and starting the unlocking unit second does not at k = 3",
  olwPair[And @@ Table[olwOffline[k, 1, 1/k^2], {k, 2, 6}], olwOffline[3, 2, 1/9]]];
requireTrue["I3 wording: every inactive branch leaving at level l < k ends before 2k - 1, k = 2..6, and eps = 1/2 breaks T* = 2k - 1 at k = 3",
  olwPair[And @@ Table[Max[Table[(olwL - 1) + k + (k - olwL) k/k^2, {olwL, k - 1}]] < 2 k - 1, {k, 2, 6}],
    olwOffline[3, 1, 1/2]]];

(* I3. The path choosing the last completion pays k per level; a hidden
   label has a uniform rank in a fixed order, while a clairvoyant puts it
   first; the mean over uniform ranks is (k^2 + 2k - 1)/2. *)
olwLast[k_, rank_] := Last[FoldList[Plus, k, Table[rank, {k - 1}]]];
requireTrue["I3 wording: the path of last completions takes k^2, k = 2..6, and first completions do not take 9 at k = 3",
  olwPair[And @@ Table[olwLast[k, k] == k^2, {k, 2, 6}], olwLast[3, 1] == 9]];
olwUniform[k_, know_] := And @@ Table[
  Sort[Table[If[know, 1, First[First[Position[olwOrder, olwJ]]]], {olwJ, k}]] == Range[k],
  {olwOrder, Permutations[Range[k]]}];
requireTrue["I3 wording: in every fixed order the hidden label's rank runs over 1..k, k = 2, 3, and a clairvoyant rank does not",
  olwPair[olwUniform[2, False] && olwUniform[3, False], olwUniform[3, True]]];
olwMean[k_, allowed_] := Module[{costs},
  costs = (k + Total[#] &) /@ Tuples[allowed, k - 1];
  Total[costs]/Length[costs] == (k^2 + 2 k - 1)/2];
requireTrue["I3 wording: uniform ranks give mean cost (k^2 + 2k - 1)/2, k = 2..4, and ranks restricted to {1, 2} do not at k = 3",
  olwPair[And @@ Table[olwMean[k, Range[k]], {k, 2, 4}], olwMean[3, {1, 2}]]];

(* I4. (a) a fixed order, (b) eager helpers with strict arrival priority,
   (c) a global serial order compared with the M1 feasible set, each under
   the assumption that a permitted record starts without delay. *)
olwFixed[k_, rank_, idle_] := (k - 1) (rank + idle) + k + idle;
requireTrue["I4 wording (a): the fixed order takes k^2 at k = 3 and the unlocking order 2k - 1, and one idle unit per level breaks k^2",
  olwPair[olwFixed[3, 3, 0] == 9 && olwFixed[3, 1, 0] == 5, olwFixed[3, 3, 1] == 9]];
olwFIFO[k_, helper_, idle_] := Module[{arrivals, order, gateway},
  arrivals = Join[Table[0, {k - 1}], {helper}];
  order = Sort[Table[{arrivals[[olwJ]], -olwJ}, {olwJ, k}]];
  gateway = First[First[Position[order, {helper, -k}]]];
  (k - 1) (idle + gateway) + idle + k];
requireTrue["I4 wording (b): with the helper arriving one unit after the fillers arrival order takes k^2, k = 3..6, and one idle unit breaks it",
  olwPair[And @@ Table[olwFIFO[k, 1, 0] == k^2, {k, 3, 6}], olwFIFO[3, 1, 1] == 9]];
requireTrue["I4 wording (b): every filler keeps priority over the helper's record, and a helper arriving with the fillers would go first",
  olwPair[olwFIFO[3, 1, 0] == 9, olwFIFO[3, 0, 0] == 9]];
olwSerialGap[k_, m_, idle_] := (k + idle)/Ceiling[k/m];
requireTrue["I4 wording (c): serial time over the M1 optimum is k with k tokens and 1 with one token, k = 2..5, and is not 3 with one token at k = 3",
  olwPair[And @@ Table[olwSerialGap[k, k, 0] == k && olwSerialGap[k, 1, 0] == 1, {k, 2, 5}], olwSerialGap[3, 1, 0] == 3]];
requireTrue["I4 wording (c): the factor k assumes no delay; one idle unit gives no factor 3 at k = 3",
  olwPair[olwSerialGap[3, 3, 0] == 3, olwSerialGap[3, 3, 1] == 3]];

(* Remark B2(iii): I1 at k = 3 as three one-slot pools. The time is
   strictly between 2 Bcap and the upper bound; equality holds only
   between the two upper bounds. *)
olwB2[k_, span_] := Module[{tt = olwLayerEnd[k, k], w = Total[Table[k, {k}]], b = k},
  2 b < tt < span + w && span + w == (k + 1) b];
requireTrue["Remark B2(iii) wording: at k = 3, 2 Bcap < T = 9 < Lk + sum W_o = 12 = (q_o + 1) Bcap, and with span 0 the comparison fails",
  olwPair[olwB2[3, 3], olwB2[3, 0]]];

(* Arithmetic and information boundaries of the cited results. *)
olwProduct[k_, step_] := olwLayerEnd[k, step] == Max[Table[k, {k}]] k;
requireTrue["Related work: unit layers in series give span times maximum load at k = 3, and overlapping layers do not",
  olwPair[olwProduct[3, 3], olwProduct[3, 1]]];
olwRevealed[k_, all_] := Module[{n = k Total[Table[k^olwI, {olwI, 0, k - 1}]]},
  {If[all, n, k], n} == {k, n} && n > k];
requireTrue["Related work: revealing jobs at readiness shows k of the N units at the start at k = 3, while I3 reveals all N",
  olwPair[olwRevealed[3, False], olwRevealed[3, True]]];
olwTyped[m_] := Length[m] + 1 - 1/Max[m];
requireTrue["Related work: q + 1 - 1/max m_i is q for singleton types, q = 3, and not with a type of two processors",
  olwPair[olwTyped[{1, 1, 1}] == 3, olwTyped[{1, 2, 1}] == 3]];

checksLineStartsWith[line_, prefix_] := Module[{trimmed = StringTrim[line]},
  StringLength[trimmed] >= StringLength[prefix] && StringTake[trimmed, StringLength[prefix]] === prefix];
checksSourceLines = Check[ReadList[$InputFileName, String], $Failed];
checksRequired = If[ListQ[checksSourceLines] && AllTrue[checksSourceLines, StringQ],
  Length[Select[checksSourceLines, checksLineStartsWith[#, "requireTrue" <> "["] &]] - 1,
  $Failed];
Which[
  !IntegerQ[checksRequired] || checksRequired < 1,
    Print["FAIL mathematical checks could not be counted from the source file"]; Exit[1],
  checksPassed === checksRequired && checksFailed === {},
    Print["All optional CCME inapproximability checks passed."],
  True,
    Print["FAIL ", checksPassed, " of ", checksRequired, " checks passed; failed: ", checksFailed];
    Exit[1]];
