(* SPDX-License-Identifier: GPL-3.0-or-later
   Copyright (c) 2026 yohimik *)

(* Optional exact checks for the ideal task-time claims in MATH.md, FINDINGS.md,
   THEORIES.md and SPEC.md §13.11.
   Run from any directory: wolframscript -file specs/ccme-spec/verify-math.wls
   Finite enumeration below is evidence for small cases, not a proof for all DAGs.
   The claims first checked with FullSimplify or Reduce are decided by sign
   certificates that both interpreters evaluate with Together and Expand
   (see below), with an exact grid of the claim as written beside them. Every
   other check is decided by enumeration or by exact sums and integrals. *)

Print["Wolfram Language: ", $Version];

(* Mathics counts every evaluation of a variable whose value is not a literal
   (a list holding True, False, symbols or expressions) against
   $IterationLimit, and resets the count only once per top-level statement;
   past the limit it prints $IterationLimit::itlim and abandons the whole
   statement, which prints nothing else. Wolfram bounds one evaluation chain
   instead, which none of these enumerations comes near. A long enumeration
   in one statement exceeds the default 4096 in Mathics, so the limit is
   raised for the whole file; Mathics refuses Infinity. *)
$IterationLimit = 10^9;

(* Bound runaway evaluation. The claim search keeps its shorter batch bound
   when no override is set. An explicit limit applies to every guard. *)
mathicsTimeoutSetting = Environment["DISPAT_MATHICS_TIMEOUT_SECONDS"];
mathicsTimeoutSeconds = Which[
  mathicsTimeoutSetting === $Failed, 180,
  StringQ[mathicsTimeoutSetting] && StringLength[mathicsTimeoutSetting] > 0 &&
      StringFreeQ[mathicsTimeoutSetting, RegularExpression["[^0-9]"]],
    FromDigits[mathicsTimeoutSetting],
  True, $Failed];
If[!IntegerQ[mathicsTimeoutSeconds] || mathicsTimeoutSeconds < 1,
  Print["FAIL DISPAT_MATHICS_TIMEOUT_SECONDS must be a positive decimal integer"];
  Exit[1]];

(* Every check that passes adds one to checksPassed, and the last line of
   the file compares it with checksRequired, the number of checks the file
   holds. An interpreter can abandon a whole statement without a result:
   Mathics does so past $IterationLimit, printing only the message, so a
   check inside it would print neither PASS nor FAIL. Such a check is not
   counted, and the run fails at the end. A failing check is reported and
   the run continues, so one run lists every failure; it still ends
   non-zero. checksRequired is counted from the file's own text at its end,
   so a new check needs no number kept by hand. *)
checksPassed = 0;
checksFailed = {};
recordPass[label__] := (checksPassed++; Print["PASS ", label]);
recordFail[label_, detail_] := (AppendTo[checksFailed, label]; Print["FAIL ", label, ": ", detail]);
SetAttributes[requireTrue, HoldRest];
requireTrue[label_, expression_] := Module[{answer},
  answer = CheckAbort[Check[TimeConstrained[expression, mathicsTimeoutSeconds, $TimedOut], $Failed], $Aborted];
  If[TrueQ[answer], recordPass[label], recordFail[label, InputForm[answer]]]
];

(* Sign certificates, decided with Together and Expand only, so that an
   interpreter without Reduce and assumption-driven FullSimplify, Mathics
   among them, decides them as Wolfram does. Each case of a claim is written
   as a substitution that parametrizes it by variables that are nonnegative
   or positive; the comment of each check says why its cases cover the
   claim's domain. Over a common denominator, a rational function of such
   variables is nonnegative everywhere when its numerator is a polynomial
   with no negative coefficient and its denominator a nonzero polynomial with
   no negative coefficient that keeps a term in the positive variables alone,
   so the check holds for every real value in the case, not on a grid. *)
certificateTerms[polynomial_] := If[Head[polynomial] === Plus, List @@ polynomial, {polynomial}];
areCertificateCoefficientsNonnegative[polynomial_, variables_] :=
  PolynomialQ[polynomial, variables] &&
    AllTrue[certificateTerms[polynomial], TrueQ[(# /. Thread[variables -> 1]) >= 0] &];
isCertifiedNonnegative[expression_, nonnegative_, positive_] := Module[
  {together = Together[expression], numerator, denominator, variables = Join[nonnegative, positive]},
  numerator = Expand[Numerator[together]];
  denominator = Expand[Denominator[together]];
  areCertificateCoefficientsNonnegative[numerator, variables] &&
    areCertificateCoefficientsNonnegative[denominator, variables] &&
    Expand[denominator /. Thread[nonnegative -> 0]] =!= 0];
(* Strictly positive: also a positive term in the positive variables alone. *)
isCertifiedPositive[expression_, nonnegative_, positive_] :=
  isCertifiedNonnegative[expression, nonnegative, positive] &&
    Expand[Numerator[Together[expression]] /. Thread[nonnegative -> 0]] =!= 0;
(* A Max whose one argument is certified at least every other is replaced by
   that argument, innermost first; a Min likewise by its certified least.
   Max and Min are first renamed to heads without attributes: Mathics matches
   a pattern with the Flat head Max against the whole expression, and keeps
   Max[{a, b}] with its list, so the arguments are also flattened. *)
certifiedExtreme[arguments_, nonnegative_, positive_, sign_] := Select[arguments, Function[candidate,
  AllTrue[arguments, isCertifiedNonnegative[sign (candidate - #), nonnegative, positive] &]]];
certifiedResolve[expression_, nonnegative_, positive_] := FixedPoint[
  ReplaceAll[#, {
    certifiedMax[arguments__] /; FreeQ[{arguments}, certifiedMax | certifiedMin] &&
        certifiedExtreme[Flatten[{arguments}], nonnegative, positive, 1] =!= {} :>
      First[certifiedExtreme[Flatten[{arguments}], nonnegative, positive, 1]],
    certifiedMin[arguments__] /; FreeQ[{arguments}, certifiedMax | certifiedMin] &&
        certifiedExtreme[Flatten[{arguments}], nonnegative, positive, -1] =!= {} :>
      First[certifiedExtreme[Flatten[{arguments}], nonnegative, positive, -1]]}] &,
  expression /. {Max -> certifiedMax, Min -> certifiedMin}, 20];
(* A case is {substitution, nonnegative variables, positive variables}. *)
isCertifiedZeroInCase[expression_, {substitution_, nonnegative_, positive_}] := Module[
  {resolved = certifiedResolve[expression /. substitution, nonnegative, positive]},
  FreeQ[resolved, certifiedMax | certifiedMin] && Together[resolved] === 0];
isCertifiedNonnegativeInCase[expression_, {substitution_, nonnegative_, positive_}] := Module[
  {resolved = certifiedResolve[expression /. substitution, nonnegative, positive]},
  FreeQ[resolved, certifiedMax | certifiedMin] && isCertifiedNonnegative[resolved, nonnegative, positive]];
(* The exact grid on which each claim below is also evaluated as written, a
   check of the cases' parametrizations rather than of the claim. *)
certificateGrid = {0, 1/2, 1, 2, 3};
certificatePositiveGrid = {1/2, 1, 2, 3};
certificateFreeGrid = {-1, 0, 1/2, 1, 3/2, 2, 3, 4};

(* W <= s T means T = (W + g)/s with g = s T - W >= 0, for s > 0. *)
requireTrue["weighted slot capacity: W <= s T implies T >= W/s",
  isCertifiedNonnegativeInCase[T - W/s, {{T -> (W + g)/s}, {W, g}, {s}}] &&
    AllTrue[Tuples[{certificateGrid, certificatePositiveGrid, certificateFreeGrid}],
      !(#[[1]] <= #[[2]] #[[3]]) || #[[3]] >= #[[1]]/#[[2]] &]];
(* With w = W/s >= 0, either L >= w (L = w + u) or w >= L (w = L + u), u >= 0,
   and T is a >= 0 above the larger of the two, which the hypothesis states. *)
requireTrue["independent work and span lower bounds",
  AllTrue[{{{W -> s w, L -> w + u, T -> w + u + a}, {w, u, a}, {s}},
      {{W -> s (l + u), L -> l, T -> l + u + a}, {l, u, a}, {s}}},
    isCertifiedNonnegativeInCase[T - Max[L, W/s], #] &] &&
    AllTrue[Tuples[{certificateGrid, certificateGrid, certificatePositiveGrid, certificateFreeGrid}],
      !(#[[4]] >= #[[1]]/#[[3]] && #[[4]] >= #[[2]]) || #[[4]] >= Max[#[[2]], #[[1]]/#[[3]]] &]];
(* The system has no solution: with s = 1 + r, r >= 0, the bound on idle is
   idle = (s - 1) L - g with g >= 0, s T = W + idle gives T, and then
   W/s + (1 - 1/s) L - T is nonnegative, so T > W/s + (1 - 1/s) L fails. *)
requireTrue["Graham idle-capacity step",
  isCertifiedNonnegativeInCase[W/s + (1 - 1/s) L - T,
      {{s -> 1 + r, idle -> r L - g, T -> (W + r L - g)/(1 + r)}, {W, L, g, r}, {}}] &&
    AllTrue[Tuples[{{1, 3/2, 2, 3}, certificateGrid, certificateGrid, certificateGrid}],
      Function[point, Module[{slots = point[[1]], work = point[[2]], longest = point[[3]], idleTime = point[[4]]},
        idleTime > (slots - 1) longest ||
          (work + idleTime)/slots <= work/slots + (1 - 1/slots) longest]]]];
(* s = 1 + r with r >= 0, and with w = W/s either L = w + u or w = L + u. *)
requireTrue["Graham expression under one-pool assumptions",
  AllTrue[{{{s -> 1 + r, W -> (1 + r) w, L -> w + u}, {r, w, u}, {}},
      {{s -> 1 + r, W -> (1 + r) (l + u), L -> l}, {r, l, u}, {}}},
    isCertifiedNonnegativeInCase[(2 - 1/s) Max[L, W/s] - (W/s + (1 - 1/s) L), #] &] &&
    AllTrue[Tuples[{certificateGrid, certificateGrid, {1, 3/2, 2, 3}}],
      #[[1]]/#[[3]] + (1 - 1/#[[3]]) #[[2]] <= (2 - 1/#[[3]]) Max[#[[2]], #[[1]]/#[[3]]] &]];
(* With q = W/(h c) >= 0, either L = q + u or q = L + u, u >= 0; h, c and v
   are positive. *)
requireTrue["uniform-speed scaling of work and span",
  AllTrue[{{{W -> h c q, L -> q + u}, {q, u}, {h, c, v}}, {{W -> h c (l + u), L -> l}, {l, u}, {h, c, v}}},
    isCertifiedZeroInCase[Max[L/v, W/(h c v)] - Max[L, W/(h c)]/v, #] &] &&
    AllTrue[Tuples[{certificateGrid, certificateGrid, {1, 2}, {1, 3}, certificatePositiveGrid}],
      Max[#[[2]]/#[[5]], #[[1]]/(#[[3]] #[[4]] #[[5]])] == Max[#[[2]], #[[1]]/(#[[3]] #[[4]])]/#[[5]] &]];
requireTrue["a fixed chain ignores additional slots",
  FullSimplify[L/s + (1 - 1/s) L == L,
    Element[{L, s}, Reals] && L >= 0 && s >= 1]];

(* Vertices are numbered in one topological order; every edge points upward. *)
span[edges_, durations_] := Module[{n = Length[durations], predecessors, finish},
  predecessors = Table[First /@ Select[edges, Last[#] == vertex &], {vertex, n}];
  finish = ConstantArray[0, n];
  Do[
    finish[[vertex]] = durations[[vertex]] +
      If[predecessors[[vertex]] === {}, 0, Max[finish[[predecessors[[vertex]]]]]],
    {vertex, n}
  ];
  Max[finish]
];

(* Nonpreemptive, work-conserving event simulation with a fixed ready priority. *)
listTime[edges_, durations_, slots_, priority_] := Module[
  {n = Length[durations], predecessors, done, running = {}, clock = 0,
   active, ready, started, next, completed},
  predecessors = Table[First /@ Select[edges, Last[#] == vertex &], {vertex, n}];
  done = ConstantArray[False, n];
  While[!And @@ done,
    active = If[running === {}, {}, running[[All, 1]]];
    ready = Select[priority, Function[vertex,
      !done[[vertex]] && !MemberQ[active, vertex] &&
        AllTrue[predecessors[[vertex]], done[[#]] &]]];
    started = Take[ready, Min[slots - Length[running], Length[ready]]];
    running = Join[running, ({#, clock + durations[[#]]} & /@ started)];
    If[running === {}, Break[]];
    next = Min[running[[All, 2]]];
    completed = Select[running, Last[#] == next &];
    Do[done[[job[[1]]]] = True, {job, completed}];
    running = Select[running, Last[#] > next &];
    clock = next;
  ];
  If[And @@ done, clock, $Failed]
];

(* Partition the cases without dropping a remainder. An unfinished part or
   a counterexample is a failed check, with the part that produced it. *)
finiteBatches[cases_, batchSize_] := Table[
  Take[cases, {start, Min[start + batchSize - 1, Length[cases]]}],
  {start, 1, Length[cases], batchSize}];
finitePartFailureTag = "finitePartFailure";
checkFiniteParts[parts_, run_] := Module[{result, partNumber = 0}, Catch[
  If[!ListQ[parts] || parts === {}, Throw["no finite parts", finitePartFailureTag]];
  Do[
    partNumber++;
    result = CheckAbort[Check[TimeConstrained[run[part], mathicsTimeoutSeconds, $TimedOut], $Failed], $Aborted];
    If[result =!= True, Throw[{"part", partNumber, result}, finitePartFailureTag]],
    {part, parts}];
  True, finitePartFailureTag]];

finiteCount = 0;
graphCount = 0;
finiteCounterexampleTag = "finiteCounterexample";
finiteDAGPart[{n_, edgeSets_}] := Module[{priorities, work, longest, observed}, Catch[
  priorities = DeleteDuplicates[{Range[n], Reverse[Range[n]], RotateLeft[Range[n], 1]}];
  Do[
    graphCount++;
    Do[
      work = Total[durations];
      longest = span[edges, durations];
      Do[
        If[!TrueQ[listTime[edges, durations, n, priority] == longest],
          Throw[{"ASAP", n, edges, durations, priority, longest}, finiteCounterexampleTag]];
        Do[
          observed = listTime[edges, durations, slots, priority];
          finiteCount++;
          If[!TrueQ[observed >= Max[longest, work/slots] &&
              observed <= work/slots + (1 - 1/slots) longest],
            Throw[{n, edges, durations, slots, priority, observed, longest, work}, finiteCounterexampleTag]],
          {slots, 1, Min[n, 3]}],
        {priority, priorities}],
      {durations, Tuples[{1, 2}, n]}],
    {edges, edgeSets}];
  True, finiteCounterexampleTag]];
finiteDAGParts = Flatten[Table[
  Table[{n, edgeSets}, {edgeSets, finiteBatches[Subsets[Subsets[Range[n], {2}]], 4]}],
  {n, 1, 4}], 1];
finiteResult = checkFiniteParts[finiteDAGParts, finiteDAGPart];
requireTrue["bounded DAG list bounds and enough-slot ASAP", finiteResult];
Print["Finite DAG checks: ", graphCount,
  " topologically labelled DAGs, ", finiteCount,
  " duration/slot/priority schedules; 1 <= n <= 4, durations in {1,2}, slots <= 3."];
requireTrue["all-zero chain and independent jobs finish at time zero",
  span[{{1, 2}, {2, 3}}, {0, 0, 0}] == 0 &&
    listTime[{{1, 2}, {2, 3}}, {0, 0, 0}, 1, {1, 2, 3}] == 0 &&
    listTime[{}, {0, 0, 0}, 3, {1, 2, 3}] == 0];

requireTrue["sharp list-priority family for s = 2..12",
  And @@ Table[
    Module[{durations = Join[ConstantArray[1, slots (slots - 1)], {slots}],
      count = slots (slots - 1) + 1},
      Total[durations] == slots^2 && span[{}, durations] == slots &&
        listTime[{}, durations, slots, Range[count]] == 2 slots - 1 &&
        listTime[{}, durations, slots, Prepend[Range[count - 1], count]] == slots
    ],
    {slots, 2, 12}]];
requireTrue["finite packing gap: three unit jobs on two slots",
  Max[span[{}, {1, 1, 1}], 3/2] == 3/2 &&
    listTime[{}, {1, 1, 1}, 2, {1, 2, 3}] == 2];
requireTrue["independent equal-job integer packing, n <= 20",
  And @@ Flatten[Table[
    listTime[{}, ConstantArray[d, n], slots, Range[n]]/v ==
      (d/v) Ceiling[n/slots],
    {n, 1, 20}, {slots, 1, 8}, {d, 1, 4}, {v, 1, 3}]]];

(* Width uses transitive reachability: counting comparable tasks as an
   antichain would give a false sufficient saturation threshold. *)
horizontalZeroCount = 0;
horizontalOneCount = 1;
horizontalZeroWork = 0;
horizontalZeroDuration = 0;
horizontalZeroRate = 0;
horizontalOneSpeedup = 1;
horizontalPairSize = 2;
horizontalMinimumVertexCount = 1;
horizontalMaximumVertexCount = 4;
horizontalReverseChainVertexCount = 3;
horizontalShortDuration = 1;
horizontalLongDuration = 2;
horizontalPackingLongestDuration = 3;
horizontalPackingSlotCount = 3;
horizontalWidthCounterexampleTag = "horizontalWidthCounterexample";
horizontalWidthLabel = "bounded width slots attain weighted DAG span";
horizontalReverseWidthLabel = "reverse-labeled reachability preserves poset width";
horizontalCrossoverLabel = "work/span crossover is only a lower-bound crossover";
horizontalPackingWitnessLabel = "work/span crossover can precede ideal saturation";
horizontalTailLabel = "serial setup model rises by a after task-time saturation";
horizontalImprovementLabel = "exact improvement requires saved compute to exceed added setup";
horizontalSharedBoundLabel = "shared mandatory bottleneck contributes Q/R lower bound";
horizontalTransferLabel = "mandatory edge delays augment the path lower bound";
horizontalWidthReportPrefix = "Horizontal width checks: ";
horizontalWidthReportSeparator = " DAGs, ";
horizontalWidthReportSuffix = " schedules.";

(* The reachability closure is computed here rather than with the graph
   builtins TransitiveClosureGraph and EdgeQ, which Mathics does not have:
   with them this width was 1 for every graph there, so the check after it
   passed vacuously and the span check failed. *)
posetReaches[edges_, vertexCount_] := Module[{reach = edges, next},
  next = Union[reach, Flatten[Table[If[first[[2]] === second[[1]], {{first[[1]], second[[2]]}}, {}],
    {first, reach}, {second, reach}], 2]];
  While[next =!= reach, reach = next;
    next = Union[reach, Flatten[Table[If[first[[2]] === second[[1]], {{first[[1]], second[[2]]}}, {}],
      {first, reach}, {second, reach}], 2]]];
  reach];
posetWidth[edges_, vertexCount_] := Module[{closure, antichains},
  closure = posetReaches[edges, vertexCount];
  antichains = Select[Subsets[Range[vertexCount]],
    Function[vertices, AllTrue[Subsets[vertices, {horizontalPairSize}],
      Function[pair, !MemberQ[closure, pair] && !MemberQ[closure, Reverse[pair]]]]]];
  Max[Length /@ antichains]
];
requireTrue[horizontalReverseWidthLabel,
  posetWidth[{{horizontalReverseChainVertexCount, horizontalPairSize},
    {horizontalPairSize, horizontalOneCount}},
    horizontalReverseChainVertexCount] == horizontalOneCount];

horizontalWidthGraphCount = horizontalZeroCount;
horizontalWidthScheduleCount = horizontalZeroCount;
horizontalWidthResult = Check[TimeConstrained[Catch[
  Do[
    horizontalCandidateEdges = Subsets[Range[horizontalVertexCount],
      {horizontalPairSize}];
    horizontalPriorities = DeleteDuplicates[{
      Range[horizontalVertexCount], Reverse[Range[horizontalVertexCount]],
      RotateLeft[Range[horizontalVertexCount], horizontalOneCount]}];
    Do[
      horizontalWidthGraphCount++;
      horizontalWidth = posetWidth[horizontalEdges, horizontalVertexCount];
      Do[
        horizontalExpectedSpan = span[horizontalEdges, horizontalDurations];
        Do[
          horizontalObservedTime = listTime[horizontalEdges,
            horizontalDurations, horizontalWidth, horizontalPriority];
          horizontalWidthScheduleCount++;
          If[horizontalObservedTime =!= horizontalExpectedSpan,
            Throw[{horizontalVertexCount, horizontalEdges,
              horizontalDurations, horizontalWidth, horizontalPriority,
              horizontalObservedTime, horizontalExpectedSpan},
              horizontalWidthCounterexampleTag]],
          {horizontalPriority, horizontalPriorities}],
        {horizontalDurations, Tuples[
          {horizontalShortDuration, horizontalLongDuration},
          horizontalVertexCount]}],
      {horizontalEdges, Subsets[horizontalCandidateEdges]}],
    {horizontalVertexCount, horizontalMinimumVertexCount,
      horizontalMaximumVertexCount}];
  True,
  horizontalWidthCounterexampleTag
], mathicsTimeoutSeconds, $TimedOut], $Failed];
requireTrue[horizontalWidthLabel,
  If[horizontalWidthResult === $TimedOut, $TimedOut, horizontalWidthResult === True]];
Print[horizontalWidthReportPrefix, horizontalWidthGraphCount,
  horizontalWidthReportSeparator, horizontalWidthScheduleCount,
  horizontalWidthReportSuffix];

(* The two bounds are equivalent for every W >= 0, L > 0, h > 0, c > 0 and
   v >= 1: L/v - W/(h c v) is L/(h v) > 0 times h - W/(c L), so the two
   differences have one sign. The grid evaluates the equivalence as written. *)
requireTrue[horizontalCrossoverLabel,
  Together[(L/v - W/(h c v)) - (L/(h v)) (h - W/(c L))] === horizontalZeroCount &&
    isCertifiedPositive[L/(h v), {}, {L, h, v}] &&
    AllTrue[Tuples[{certificateGrid, certificatePositiveGrid, certificatePositiveGrid, {1, 2},
        {horizontalOneSpeedup, 2}}],
      Function[point, Module[{spanBound = point[[1]]/(point[[3]] point[[4]] point[[5]]) <= point[[2]]/point[[5]],
          hostBound = point[[3]] >= point[[1]]/(point[[4]] point[[2]])},
        (spanBound && hostBound) || (!spanBound && !hostBound)]]]];
horizontalPackingDurations = {horizontalPackingLongestDuration,
  horizontalLongDuration, horizontalLongDuration, horizontalLongDuration};
horizontalPackingAllSlots = Length[horizontalPackingDurations];
requireTrue[horizontalPackingWitnessLabel,
  Module[{packingWork = Total[horizontalPackingDurations],
    packingSpan = Max[horizontalPackingDurations]},
    packingWork/horizontalPackingSlotCount == packingSpan &&
      listTime[{}, horizontalPackingDurations, horizontalPackingSlotCount,
        Range[horizontalPackingAllSlots]] > packingSpan &&
      listTime[{}, horizontalPackingDurations, horizontalPackingAllSlots,
        Range[horizontalPackingAllSlots]] == packingSpan
  ]];

horizontalRunTime[hostCount_, taskCount_, slotsPerHost_, taskDuration_,
    speedup_, setupPerAdditionalHost_] :=
  (taskDuration/speedup) Ceiling[taskCount/(hostCount slotsPerHost)] +
    setupPerAdditionalHost (hostCount - horizontalOneCount);
horizontalModelAssumptions = Element[{h, n, c}, Integers] &&
  h >= horizontalOneCount && n >= horizontalOneCount &&
  c >= horizontalOneCount && Element[{d, v, a}, Reals] &&
  d > horizontalZeroDuration && v >= horizontalOneSpeedup &&
  a > horizontalZeroDuration;
(* For integers h >= Ceiling[n/c] the hosts hold every task, h c = n + k with
   an integer k >= 0, so n/(h c) and n/((h + 1) c) lie in (0, 1] and both
   ceilings are 1: the certificates below show it for every real k >= 0,
   n > 0 and c > 0. With the ceilings at 1 the two equalities hold for all
   d, v and a. The enumeration evaluates them as written, with symbolic d, v
   and a, for n <= 24, c <= 6 and the four smallest h the premise allows. *)
horizontalCeilingOne[expression_] := expression /. Ceiling[_] -> horizontalOneCount;
requireTrue[horizontalTailLabel,
  isCertifiedNonnegative[1 - n/(n + k), {k}, {n}] && isCertifiedPositive[n/(n + k), {k}, {n}] &&
    isCertifiedNonnegative[1 - n/(n + k + c), {k}, {n, c}] && isCertifiedPositive[n/(n + k + c), {k}, {n, c}] &&
    Together[horizontalCeilingOne[horizontalRunTime[h, n, c, d, v, a]] -
      (d/v + a (h - horizontalOneCount))] === horizontalZeroCount &&
    Together[horizontalCeilingOne[horizontalRunTime[h + horizontalOneCount, n, c, d, v, a] -
      horizontalRunTime[h, n, c, d, v, a]] - a] === horizontalZeroCount &&
    AllTrue[Flatten[Table[{tasks, slots, hosts}, {tasks, 1, 24}, {slots, 1, 6},
        {hosts, Ceiling[tasks/slots], Ceiling[tasks/slots] + 3}], 2],
      Function[point,
        Together[horizontalRunTime[point[[3]], point[[1]], point[[2]], d, v, a] -
          (d/v + a (point[[3]] - horizontalOneCount))] === horizontalZeroCount &&
        Together[horizontalRunTime[point[[3]] + horizontalOneCount, point[[1]], point[[2]], d, v, a] -
          horizontalRunTime[point[[3]], point[[1]], point[[2]], d, v, a] - a] === horizontalZeroCount]]];
(* The run time with h hosts less the one with h + 1 is exactly the saved
   compute (d/v) (Ceiling[n/(h c)] - Ceiling[n/((h + 1) c)]) less a, for
   every value with the ceilings kept as unknowns, so one more host is faster
   exactly when the saving exceeds a. Mathics's Expand does not merge equal
   ceiling terms, so each distinct ceiling is named by a symbol first. The
   grid evaluates the equivalence as written. *)
horizontalCeilingsNamed[expression_] := Module[{terms = Union[Cases[expression, _Ceiling, Infinity]]},
  expression /. Thread[terms -> Table[horizontalCeiling[index], {index, Length[terms]}]]];
requireTrue[horizontalImprovementLabel,
  Together[horizontalCeilingsNamed[(horizontalRunTime[h, n, c, d, v, a] -
      horizontalRunTime[h + horizontalOneCount, n, c, d, v, a]) -
    ((d/v) (Ceiling[n/(h c)] - Ceiling[n/((h + horizontalOneCount) c)]) - a)]] === horizontalZeroCount &&
    AllTrue[Tuples[{Range[1, 6], Range[1, 12], {1, 2, 3}, {1, 3}, {horizontalOneSpeedup, 2}, {1/2, 1, 2}}],
      Function[point, Module[{hosts = point[[1]], tasks = point[[2]], slots = point[[3]], duration = point[[4]],
          speedup = point[[5]], setup = point[[6]], isFaster, isSavingMore},
        isFaster = horizontalRunTime[hosts + horizontalOneCount, tasks, slots, duration, speedup, setup] <
          horizontalRunTime[hosts, tasks, slots, duration, speedup, setup];
        isSavingMore = (duration/speedup) (Ceiling[tasks/(hosts slots)] -
          Ceiling[tasks/((hosts + horizontalOneCount) slots)]) > setup;
        (isFaster && isSavingMore) || (!isFaster && !isSavingMore)]]]];

(* Mandatory serial work and delayed predecessor edges may overlap in elapsed
   time; their maximum is a lower bound, while their sum could double count. *)
(* As for the independent bounds at the top: with w = Q/R >= 0, either
   L = w + u or w = L + u, u >= 0, and T is a >= 0 above the larger. *)
requireTrue[horizontalSharedBoundLabel,
  AllTrue[{{{Q -> R w, L -> w + u, T -> w + u + a}, {w, u, a}, {R}},
      {{Q -> R (l + u), L -> l, T -> l + u + a}, {l, u, a}, {R}}},
    isCertifiedNonnegativeInCase[T - Max[Q/R, L], #] &] &&
    AllTrue[Tuples[{certificateFreeGrid, certificateGrid, certificatePositiveGrid, certificateGrid}],
      !(#[[1]] >= #[[2]]/#[[3]] && #[[1]] >= #[[4]]) || #[[1]] >= Max[#[[2]]/#[[3]], #[[4]]] &] &&
    (* Negative control: positive work and span can overlap, so their sum can exceed elapsed time. *)
    With[{work = 3, rate = 2, span = 2, elapsed = 2},
      elapsed >= work/rate && elapsed >= span && elapsed < work/rate + span]];
(* The system has no solution: every start that meets the three precedence
   constraints is taskStartA = e0 plus each predecessor's duration and delay
   plus a slack e1, e2 or e3 >= 0, and then the completion time less the
   path's durations and delays is e0 + e1 + e2 + e3 >= 0, never negative.
   The grid evaluates the constraints as written. *)
requireTrue[horizontalTransferLabel,
  isCertifiedNonnegativeInCase[completionTime - (taskDurationA + transferDelayAB + taskDurationB +
      transferDelayBC + taskDurationC),
    {{taskStartA -> e0, taskStartB -> e0 + taskDurationA + transferDelayAB + e1,
        taskStartC -> e0 + taskDurationA + transferDelayAB + e1 + taskDurationB + transferDelayBC + e2,
        completionTime -> e0 + taskDurationA + transferDelayAB + e1 + taskDurationB + transferDelayBC + e2 +
          taskDurationC + e3},
      {e0, e1, e2, e3, taskDurationA, taskDurationB, taskDurationC, transferDelayAB, transferDelayBC}, {}}] &&
    AllTrue[Tuples[{{0, 1}, {0, 2}, {0, 1}, {0, 1}, {0, 1}, {0, 1, 2, 3}, {0, 2, 3, 4, 5}, {3, 4, 5, 6, 7}}],
      Function[point, Module[{durationA = point[[1]], durationB = point[[2]], durationC = point[[3]],
          delayAB = point[[4]], delayBC = point[[5]], startA = point[[6]], startC = point[[7]], completion = point[[8]]},
        AllTrue[Range[0, 6], Function[startB,
          !(startB >= startA + durationA + delayAB && startC >= startB + durationB + delayBC &&
              completion >= startC + durationC &&
              completion < durationA + delayAB + durationB + delayBC + durationC)]]]]]];
(* Two independent jobs start together at time zero: the duration-1 job
   occupies the sole task slot, and the duration-100 record occupies the
   separate recording unit without taking a task slot. *)
requireTrue["separate record capacity invalidates aggregate W/s",
  Module[{slotWork = 1, recordWork = 100, slotCapacity = 1,
    recordCapacity = 1, slotStart = 0, recordStart = 0,
    witnessSpan, scheduleMakespan, separateBound, falseAggregateBound},
    witnessSpan = Max[slotWork, recordWork];
    scheduleMakespan = Max[slotStart + slotWork, recordStart + recordWork];
    separateBound = Max[witnessSpan, slotWork/slotCapacity,
      recordWork/recordCapacity];
    falseAggregateBound = (slotWork + recordWork)/slotCapacity;
    scheduleMakespan == 100 && scheduleMakespan == separateBound &&
      scheduleMakespan < falseAggregateBound
  ]];

oldVisits[p_] := p (3 p - 1)/2;
newVisits[p_] := 2 p - 1;
requireTrue["chain-window visit formulas",
  FullSimplify[Sum[3 i - 2, {i, 1, p}] == oldVisits[p] &&
    p + (p - 1) == newVisits[p], Element[p, Integers] && p >= 1]];
(* Observed AuthorScans/op on the 2026-10-25 chain-window benchmark,
   before and after the verified rank/author-prefix implementation. *)
measuredBefore = <|64 -> 6112, 128 -> 24512, 256 -> 98176|>;
measuredAfter = <|64 -> 127, 128 -> 255, 256 -> 511|>;
requireTrue["chain-window formulas match measured AuthorScans/op",
  And @@ Table[oldVisits[p] == measuredBefore[p] &&
    newVisits[p] == measuredAfter[p], {p, Keys[measuredBefore]}]];
Print["Chain-window AuthorScans/op: ",
  Table[{p, measuredBefore[p], measuredAfter[p]}, {p, Keys[measuredBefore]}]];

(* Finite illustration of the node-player game, not an equilibrium theorem.
   Each independent unit task is eligible only on its own node. The
   orchestrator has already dispatched both at time zero and cannot reroute
   or duplicate them, so the two node start delays are the only actions. *)
requireTrue["bounded node game: ASAP and an inefficient weak equilibrium",
  Module[{actions = Tuples[Range[0, 2], 2], payoff, isNash},
    payoff[choice_] := -Max[choice + {1, 1}];
    isNash[choice_] := And @@ Flatten[Table[
      payoff[choice] >= payoff[ReplacePart[choice, node -> delay]],
      {node, 1, 2}, {delay, 0, 2}]];
    isNash[{0, 0}] && payoff[{0, 0}] == Max[payoff /@ actions] &&
      isNash[{1, 1}] && payoff[{1, 1}] < payoff[{0, 0}]
  ]];
(* Speculative version frames (FINDINGS.md and SPEC.md section 19.2a). Package i
   is numbered in one topological order; a package edge {i, j} with i < j
   means j consumes i, picks up its version (a contribution of i to j) and
   publishes after it. Package i owns three tasks numbered upward: its
   version frame with its build 3 i - 2, its rebuild 3 i - 1 (duration zero
   unless the build is redone) and its publication with its record 3 i. Every
   graph below is built from these precedence premises; spans are computed
   from the graphs and only then compared with closed forms. Finite
   enumeration below is evidence for small cases, not a proof for all
   graphs. *)
releaseMaximumPackageCount = 3;
releaseDurationChoices = {1, 2};
releaseWaitingRelation = "waiting";
releaseSpeculativeRelation = "speculative";
releaseNoneRelation = "none";
releaseCounterexampleTag = "releaseCounterexample";
releaseTaskBuild[package_] := 3 package - 2;
releaseTaskRebuild[package_] := 3 package - 1;
releaseTaskPublish[package_] := 3 package;
releaseOwnEdges[packageCount_] := Flatten[Table[
    {{releaseTaskBuild[package], releaseTaskRebuild[package]},
     {releaseTaskRebuild[package], releaseTaskPublish[package]}},
    {package, packageCount}], 1];
(* "waiting": the consumer's version frame waits for the provider's record,
   which puts the consumer under publish. "speculative": under build the
   frame and the build wait for the provider's build only. "none": they wait
   for nothing of the provider. The consumer's rebuild and publication wait
   for the provider's record in every case. *)
releaseCrossEdges[edge_, relation_] := Join[
  {{releaseTaskPublish[First[edge]], releaseTaskPublish[Last[edge]]},
   {releaseTaskPublish[First[edge]], releaseTaskRebuild[Last[edge]]},
   {releaseTaskRebuild[First[edge]], releaseTaskRebuild[Last[edge]]}},
  If[relation === releaseNoneRelation, {},
    {{releaseTaskBuild[First[edge]], releaseTaskBuild[Last[edge]]}}],
  If[relation === releaseWaitingRelation,
    {{releaseTaskPublish[First[edge]], releaseTaskBuild[Last[edge]]}}, {}]];
releaseEdges[packageCount_, packageEdges_, relation_] := Join[
  releaseOwnEdges[packageCount],
  Flatten[releaseCrossEdges[#, relation] & /@ packageEdges, 1]];
releaseDurations[packageCount_, builds_, publications_, rebuilt_, blocked_] :=
  Flatten[Table[
    {builds[[package]],
     If[MemberQ[rebuilt, package], builds[[package]], 0],
     If[MemberQ[blocked, package], 0, publications[[package]]]},
    {package, packageCount}]];
releaseProviders[packageEdges_, consumer_] :=
  First /@ Select[packageEdges, Last[#] == consumer &];
(* Section 19.3 reduced to this model, as Vector 70 of Appendix B and row 91
   of the edge-case table of section 15 read it, with every provider
   releasing and every edge a blocking contribution: own
   lists the packages with a cause of their own outside contributions (a
   fresh bump, a channel change, a Release-As). A package that did not fail
   is blocked when it has no cause of its own: it is not in own, it has a
   provider, and every provider failed or was blocked, so no contribution
   from a provider that published remains. With every provider releasing,
   the blocking edge kind decides nothing more. A package that proceeds past
   a failed, blocked or rebuilt provider would be rebuilt if it had read the
   provider's planned version. *)
releaseSettle[packageCount_, packageEdges_, failed_, own_] := Module[
  {blocked = {}, rebuilt = {}, providers, bad},
  Do[
    providers = releaseProviders[packageEdges, consumer];
    bad = Select[providers, MemberQ[failed, #] || MemberQ[blocked, #] &];
    Which[
      MemberQ[failed, consumer], Null,
      providers =!= {} && Length[bad] == Length[providers] && !MemberQ[own, consumer],
        AppendTo[blocked, consumer],
      bad =!= {} || AnyTrue[providers, MemberQ[rebuilt, #] &],
        AppendTo[rebuilt, consumer],
      True, Null],
    {consumer, packageCount}];
  {blocked, rebuilt}];
(* Section 19.2a: the consumer's frame is speculative on the provider exactly
   where the provider's failure alone blocks the consumer. *)
releaseSpeculates[packageCount_, packageEdges_, own_, edge_] :=
  MemberQ[First[releaseSettle[packageCount, packageEdges, {First[edge]}, own]], Last[edge]];
releaseSpeculatingEdges[packageCount_, packageEdges_, own_] := Join[
  releaseOwnEdges[packageCount],
  Flatten[releaseCrossEdges[#, If[releaseSpeculates[packageCount, packageEdges, own, #],
    releaseSpeculativeRelation, releaseWaitingRelation]] & /@ packageEdges, 1]];
(* The greatest rebuild work on one path of the package graph. *)
releaseReworkChain[packageCount_, packageEdges_, builds_, rebuilt_] := Module[
  {best = ConstantArray[0, packageCount], providers},
  Do[
    providers = releaseProviders[packageEdges, consumer];
    best[[consumer]] = If[MemberQ[rebuilt, consumer], builds[[consumer]], 0] +
      If[providers === {}, 0, Max[best[[providers]]]],
    {consumer, packageCount}];
  Max[best]];
releaseSubsets[packageCount_] := Subsets[Range[packageCount]];

releaseFailureFreeCount = 0;
releaseFailureFreeResult = Module[{builds, publications, waitingSpan, speculativeSpan},
 Check[TimeConstrained[Catch[
  Do[
    Do[
      Do[
        builds = Take[durations, packageCount];
        publications = Drop[durations, packageCount];
        waitingSpan = span[releaseEdges[packageCount, packageEdges, releaseWaitingRelation],
          releaseDurations[packageCount, builds, publications, {}, {}]];
        speculativeSpan = span[releaseEdges[packageCount, packageEdges, releaseSpeculativeRelation],
          releaseDurations[packageCount, builds, publications, {}, {}]];
        releaseFailureFreeCount++;
        If[!TrueQ[speculativeSpan <= waitingSpan],
          Throw[{"order", packageCount, packageEdges, durations}, releaseCounterexampleTag]];
        If[packageCount >= 2 &&
            packageEdges === Table[{1, consumer}, {consumer, 2, packageCount}] &&
            !TrueQ[waitingSpan == builds[[1]] + publications[[1]] +
                Max[Table[builds[[c]] + publications[[c]], {c, 2, packageCount}]] &&
              speculativeSpan == builds[[1]] +
                Max[Table[Max[builds[[c]], publications[[1]]] + publications[[c]],
                  {c, 2, packageCount}]]],
          Throw[{"star", packageCount, durations}, releaseCounterexampleTag]];
        If[packageEdges === Table[{k, k + 1}, {k, 1, packageCount - 1}] &&
            !TrueQ[waitingSpan == Total[builds] + Total[publications] &&
              speculativeSpan == Max[Table[Total[Take[builds, k]] +
                Total[Drop[publications, k - 1]], {k, packageCount}]]],
          Throw[{"chain", packageCount, durations}, releaseCounterexampleTag]],
        {durations, Tuples[releaseDurationChoices, 2 packageCount]}],
      {packageEdges, Subsets[Subsets[Range[packageCount], {2}]]}],
    {packageCount, 1, releaseMaximumPackageCount}];
  True,
  releaseCounterexampleTag
 ], mathicsTimeoutSeconds, $TimedOut], $Failed]];
requireTrue["speculative builds never lengthen the failure-free release span; star and chain forms",
  releaseFailureFreeResult];

(* The rule of section 19.2a under every failure set and every set of
   packages with a cause of their own: a consumer that proceeds past a failed
   or blocked provider waited for that provider's record (this clause fails
   when the rule is inverted or when every consumer speculates); speculation
   never lengthens the failure-free span; a failure only removes the blocked
   publications from the work and the span. *)
(* Each part fixes the graph and own causes. Settlement and the decision
   to wait depend on neither duration vector, so compute them once per
   failure set. Duration checks depend on the blocked sets alone. *)
releaseCaseParts = Flatten[Table[
  Table[{packageCount, packageEdges, own},
    {packageEdges, Subsets[Subsets[Range[packageCount], {2}]]},
    {own, releaseSubsets[packageCount]}],
  {packageCount, 1, releaseMaximumPackageCount}], 2];
releaseEngineCount = 0;
releaseEnginePart[{packageCount_, packageEdges_, own_}] := Module[
  {durations, failureSets, blockedSets, blocked, builds, publications, failureFreeWork,
    waitingEdges, waitingSpan, engineEdges, engineSpan, realized}, Catch[
  durations = Tuples[releaseDurationChoices, 2 packageCount];
  failureSets = releaseSubsets[packageCount];
  waitingEdges = releaseEdges[packageCount, packageEdges, releaseWaitingRelation];
  engineEdges = releaseSpeculatingEdges[packageCount, packageEdges, own];
  blockedSets = Table[
    blocked = First[releaseSettle[packageCount, packageEdges, failed, own]];
    If[!TrueQ[AllTrue[packageEdges, Function[edge,
          MemberQ[failed, Last[edge]] || MemberQ[blocked, Last[edge]] ||
            !(MemberQ[failed, First[edge]] || MemberQ[blocked, First[edge]]) ||
            MemberQ[engineEdges, {releaseTaskPublish[First[edge]], releaseTaskBuild[Last[edge]]}]]]],
      Throw[{"wait", packageCount, packageEdges, failed, own}, releaseCounterexampleTag]];
    blocked, {failed, failureSets}];
  Do[
    builds = Take[duration, packageCount];
    publications = Drop[duration, packageCount];
    failureFreeWork = Total[builds] + Total[publications];
    waitingSpan = span[waitingEdges, releaseDurations[packageCount, builds, publications, {}, {}]];
    engineSpan = span[engineEdges, releaseDurations[packageCount, builds, publications, {}, {}]];
    If[!TrueQ[engineSpan <= waitingSpan],
      Throw[{"failure-free span", packageCount, packageEdges, duration, own}, releaseCounterexampleTag]];
    Do[
      realized = releaseDurations[packageCount, builds, publications, {}, blocked];
      If[!TrueQ[span[engineEdges, realized] <= engineSpan &&
            Total[realized] == failureFreeWork - Total[publications[[blocked]]]],
        Throw[{"blocked publications", packageCount, packageEdges, duration, blocked, own},
          releaseCounterexampleTag]],
      {blocked, DeleteDuplicates[blockedSets]}],
    {duration, durations}];
  releaseEngineCount += Length[durations] Length[failureSets];
  True, releaseCounterexampleTag]];
releaseEngineResult = checkFiniteParts[releaseCaseParts, releaseEnginePart];
requireTrue["speculation only where a failure alone blocks: a consumer that proceeds waited, no longer span, failures only remove publications",
  releaseEngineResult];
(* Vector 80g: two providers and no cause of its own. Neither failure alone
   blocks package 3, so it speculates on neither and proceeds when package 1
   fails; with 2 consuming 1 as well, 1's failure blocks 2 and with it 3. *)
requireTrue["two providers: a consumer speculates only on a provider whose failure blocks every contribution",
  !releaseSpeculates[3, {{1, 3}, {2, 3}}, {}, {1, 3}] &&
    !releaseSpeculates[3, {{1, 3}, {2, 3}}, {}, {2, 3}] &&
    releaseSettle[3, {{1, 3}, {2, 3}}, {1}, {}] === {{}, {3}} &&
    releaseSpeculates[3, {{1, 2}, {1, 3}, {2, 3}}, {}, {1, 3}] &&
    !releaseSpeculates[3, {{1, 2}, {1, 3}, {2, 3}}, {}, {2, 3}] &&
    !releaseSpeculates[2, {{1, 2}}, {2}, {1, 2}]];

(* The optional rebuild of section 19.2a for consumers that proceed: every
   consumer speculates, and releaseSettle names the rebuilds, the consumers of
   a rebuilt consumer included. *)
(* A duration check only reads the blocked and rebuilt sets, so an identical
   settlement from two failure sets needs the same check just once. *)
releaseReworkCount = 0;
releaseReworkPart[{packageCount_, packageEdges_, own_}] := Module[
  {durations, failureSets, settlements, builds, publications, speculativeEdges, failureFreeSpan,
    failureFreeWork, blocked, rebuilt, realized}, Catch[
  durations = Tuples[releaseDurationChoices, 2 packageCount];
  failureSets = releaseSubsets[packageCount];
  settlements = DeleteDuplicates[Table[releaseSettle[packageCount, packageEdges, failed, own],
    {failed, failureSets}]];
  speculativeEdges = releaseEdges[packageCount, packageEdges, releaseSpeculativeRelation];
  Do[
    builds = Take[duration, packageCount];
    publications = Drop[duration, packageCount];
    failureFreeSpan = span[speculativeEdges, releaseDurations[packageCount, builds, publications, {}, {}]];
    failureFreeWork = Total[builds] + Total[publications];
    Do[
      {blocked, rebuilt} = settlement;
      realized = releaseDurations[packageCount, builds, publications, rebuilt, blocked];
      If[!TrueQ[span[speculativeEdges, realized] <= failureFreeSpan +
            releaseReworkChain[packageCount, packageEdges, builds, rebuilt] &&
          Total[realized] == failureFreeWork - Total[publications[[blocked]]] + Total[builds[[rebuilt]]]],
        Throw[{packageCount, packageEdges, duration, settlement, own}, releaseCounterexampleTag]],
      {settlement, settlements}],
    {duration, durations}];
  releaseReworkCount += Length[durations] Length[failureSets];
  True, releaseCounterexampleTag]];
releaseReworkResult = checkFiniteParts[releaseCaseParts, releaseReworkPart];
requireTrue["rework adds its builds to the work and at most one rebuild chain to the span",
  releaseReworkResult];
requireTrue["a rebuild after a failed provider can end later than waiting would",
  Module[{edges = {{1, 2}}, builds = {1, 2}, publications = {1, 1}},
    span[releaseEdges[2, edges, releaseSpeculativeRelation],
        releaseDurations[2, builds, publications, {2}, {}]] == 6 &&
      span[releaseEdges[2, edges, releaseWaitingRelation],
        releaseDurations[2, builds, publications, {}, {}]] == 5]];
(* The saving with symbolic durations, decided for every nonnegative value
   by cases: under build either b1 = p0 + u or p0 = b1 + u; under none
   b1 = b0 + p0 + u, or b1 = b0 + w with p0 = w + u, or b0 = b1 + u; every
   other duration and u, w >= 0. In each case every Max and Min of the two
   spans and of the saving is resolved by certificate, and the difference is
   zero. *)
releaseSymbolicSaving[relation_] := Module[{durations = {b0, 0, p0, b1, 0, p1}},
  span[releaseEdges[2, {{1, 2}}, releaseWaitingRelation], durations] -
    span[releaseEdges[2, {{1, 2}}, relation], durations]];
requireTrue["one provider and one consumer: speculation saves Min[b1, p0]",
  AllTrue[{{{b1 -> p0 + u}, {b0, p0, u, p1}, {}}, {{p0 -> b1 + u}, {b0, b1, u, p1}, {}}},
    isCertifiedZeroInCase[releaseSymbolicSaving[releaseSpeculativeRelation] - Min[b1, p0], #] &]];
(* Under none the consumer's build waits for nothing of the provider. The
   instance (1, 1), (2, 1) is the one where Min[b1, p0] would be wrong. *)
requireTrue["one provider and one consumer under none: speculation saves Min[b1, b0 + p0]",
  span[releaseEdges[2, {{1, 2}}, releaseWaitingRelation], {1, 0, 1, 2, 0, 1}] == 5 &&
    span[releaseEdges[2, {{1, 2}}, releaseNoneRelation], {1, 0, 1, 2, 0, 1}] == 3 &&
    AllTrue[{{{b1 -> b0 + p0 + u}, {b0, p0, u, p1}, {}}, {{b1 -> b0 + w, p0 -> w + u}, {b0, w, u, p1}, {}},
        {{b0 -> b1 + u}, {b1, u, p0, p1}, {}}},
      isCertifiedZeroInCase[releaseSymbolicSaving[releaseNoneRelation] - Min[b1, b0 + p0], #] &]];

(* The two checks above, decided again by finite exact enumeration. Both
   sides are positively homogeneous and piecewise linear in (b0, p0, b1,
   p1), and every linear piece and every breakpoint hyperplane has
   coefficients in {-1, 0, 1}, so the extreme rays of every cell have
   integer generators with coordinates at most 4 (a 3 by 3 minor of a
   {-1, 0, 1} matrix): equality on the grid {0, ..., 4}^4 proves each
   identity on the whole nonnegative orthant. *)
releaseGridSaving[relation_, saving_] := AllTrue[Tuples[Range[0, 4], 4], Function[point,
  span[releaseEdges[2, {{1, 2}}, releaseWaitingRelation],
      {point[[1]], 0, point[[2]], point[[3]], 0, point[[4]]}] -
    span[releaseEdges[2, {{1, 2}}, relation],
      {point[[1]], 0, point[[2]], point[[3]], 0, point[[4]]}] ==
    saving[point]]];
requireTrue["one provider and one consumer, on the integer grid that decides it: build saves Min[b1, p0], none saves Min[b1, b0 + p0]",
  releaseGridSaving[releaseSpeculativeRelation, Function[point, Min[point[[3]], point[[2]]]]] &&
    releaseGridSaving[releaseNoneRelation, Function[point, Min[point[[3]], point[[1]] + point[[2]]]]]];
(* Under publish the consumer's build starts after the provider is
   published (the relation table of section 19.2a), so one provider and one
   consumer end at b0 + p0 + b1 + p1 whether or not the consumer's frame
   would speculate: the speculative graph with that wait added has that
   span, and the saving is 0. *)
requireTrue["one provider and one consumer under publish: speculation saves nothing",
  AllTrue[Tuples[Range[0, 4], 4], Function[point,
    span[Join[releaseEdges[2, {{1, 2}}, releaseSpeculativeRelation],
        {{releaseTaskPublish[1], releaseTaskBuild[2]}}],
      {point[[1]], 0, point[[2]], point[[3]], 0, point[[4]]}] ==
    point[[1]] + point[[2]] + point[[3]] + point[[4]]]]];

(* Model inputs, not measurements: the median build, 0.59 s, and publication,
   0.21 s, of one package measured in the timing fixtures (DESIGN-HISTORY.md,
   2026-12-16, speculative version frames). Six releases core and its three
   direct consumers; wide releases core, a chain of four after it and 36
   leaves on core. The spans below are unlimited-slot model values; the
   measured releases (1.68 to 1.45 s and 8.93 to 8.24 s) are not checked. *)
releaseMeasuredBuild = 59/100;
releaseMeasuredPublication = 21/100;
releaseMeasuredSpan[packageCount_, packageEdges_, relation_] :=
  span[releaseEdges[packageCount, packageEdges, relation],
    releaseDurations[packageCount, ConstantArray[releaseMeasuredBuild, packageCount],
      ConstantArray[releaseMeasuredPublication, packageCount], {}, {}]];
releaseSixEdges = {{1, 2}, {1, 3}, {1, 4}};
releaseWideEdges = Join[Table[{k, k + 1}, {k, 1, 4}], Table[{1, leaf}, {leaf, 6, 41}]];
requireTrue["timing six, model span from measured medians (not a measurement): before and after speculation",
  releaseMeasuredSpan[4, releaseSixEdges, releaseWaitingRelation] == 8/5 &&
    releaseMeasuredSpan[4, releaseSixEdges, releaseSpeculativeRelation] == 139/100];
requireTrue["timing wide, model span from measured medians (not a measurement): before and after speculation",
  releaseMeasuredSpan[41, releaseWideEdges, releaseWaitingRelation] == 4 &&
    releaseMeasuredSpan[41, releaseWideEdges, releaseSpeculativeRelation] == 79/25];
(* FINDINGS.md's greedy example under budgets. Three packages; package 2
   consumes package 1 under build; builds of 1, publications of 1, 1 and 2;
   task k is package k's build and task 3 + k its publication; one build
   slot (pool 1) and two publication slots (pool 2). Ready tasks start in
   the given priority, each as soon as its pool has a free slot. *)
releasePoolTime[edges_, durations_, pools_, poolSlots_, priority_] := Module[
  {n = Length[durations], predecessors, done, running = {}, clock = 0,
   active, ready, next, completed, busy},
  predecessors = Table[First /@ Select[edges, Last[#] == vertex &], {vertex, n}];
  done = ConstantArray[False, n];
  While[!And @@ done,
    active = If[running === {}, {}, running[[All, 1]]];
    ready = Select[priority, Function[vertex,
      !done[[vertex]] && !MemberQ[active, vertex] &&
        AllTrue[predecessors[[vertex]], done[[#]] &]]];
    Do[
      busy = Count[running, {job_, end_} /; pools[[job]] == pools[[vertex]]];
      If[busy < poolSlots[[pools[[vertex]]]], AppendTo[running, {vertex, clock + durations[[vertex]]}]],
      {vertex, ready}];
    If[running === {}, Break[]];
    next = Min[running[[All, 2]]];
    completed = Select[running, Last[#] == next &];
    Do[done[[job[[1]]]] = True, {job, completed}];
    running = Select[running, Last[#] > next &];
    clock = next;
  ];
  If[And @@ done, clock, $Failed]];
releaseGreedyBase = {{1, 4}, {2, 5}, {3, 6}, {4, 5}};
releaseGreedyDurations = {1, 1, 1, 1, 1, 2};
releaseGreedyPools = {1, 1, 1, 2, 2, 2};
releaseGreedyPackageOrder = {1, 4, 2, 5, 3, 6};
requireTrue["greedy under budgets: 4 waiting, 5 speculative in package order, and a speculative schedule of 4",
  releasePoolTime[Join[releaseGreedyBase, {{4, 2}}], releaseGreedyDurations, releaseGreedyPools, {1, 2},
      releaseGreedyPackageOrder] == 4 &&
    releasePoolTime[Join[releaseGreedyBase, {{1, 2}}], releaseGreedyDurations, releaseGreedyPools, {1, 2},
      releaseGreedyPackageOrder] == 5 &&
    releasePoolTime[Join[releaseGreedyBase, {{1, 2}}], releaseGreedyDurations, releaseGreedyPools, {1, 2},
      {1, 4, 3, 6, 2, 5}] == 4];

(* Section 19.3 with edge kinds, for vector 79's shape. An edge {i, j, kind}
   means j consumes i; kind blocking is in publish.blockingKinds, optional is
   not. sources are the packages with a fresh change, and owed lists the pairs
   {s, j} of a source s and a package j that s's change reaches and is owed
   to: by default (releaseKindSettle) every package a source reaches over any
   edge, as with unbounded depth; a propagation depth, a scope or a delivered
   contribution leaves pairs out (releaseKindSettleOwed). The plan is the
   sources and every package some source is owed to. A contribution of s to j
   survives when s neither failed nor was blocked and a path from s to j
   avoids a set of packages; a planned package that is no source and did not
   fail is blocked when no cause survives, with one exception.
   "kinds" is the normative reading, section 19.3 as the owner ruled on
   2026-12-17: the avoided set is the failed or blocked packages j depends
   on over blocking edges, through any package (run()'s bad set), j is
   blocked wherever no cause survives, and a version j picks up from a
   direct provider that is planned and neither failed nor blocked is a
   cause as well (ownCauses in run()), over an edge of any kind and whatever
   brought that provider into the plan. With every pair owed, that last
   cause changes no outcome below four packages; with pairs left out, as a
   propagation depth of 0 leaves them, it does at three. The check after the
   next one pins both. Two earlier readings stay as non-normative
   comparisons: "run", run()'s pseudo-code before the ruling, filled
   without the picked-up version and blocking only where the bad set is
   not empty; and "path", every failed or blocked package avoided (the
   dispat engine before the ruling). In all three a failed source's
   contribution is lost. Section 19.2a's rule, speculative exactly where
   the provider's failure alone blocks the consumer, must be sound and
   exact under each; the loop below checks it up to three packages. At four
   it would cover 28,468 provider pairs per reading, about 120 times the
   work, past the time bound of these checks; the Python mirror of this
   block runs it at four. That loop compares the rule with soundness under
   the same reading, so it tests their consistency, not the readings: a
   change to a reading that keeps blocking monotone passes it. The readings
   are pinned by the two checks after it, the vectors' shapes and the
   normative reading on the vectors. Avoiding only the failed packages, not
   the blocked ones, gives the same "path" reading, since every path from a
   live source to a package that reading blocks passes a failed one. Kind
   dev is in neither propagation.kinds, so it carries no contribution, nor
   publish.blockingKinds nor the publication order. In this model no version
   stage reconciles a range and no build waits over a dev edge, so the only
   wait a picked-up version causes is that of a package with no cause of its
   own, which section 19.3 decides only once the provider has an outcome. A
   forward dev edge {i, j, dev} closes no cycle and its version counts; a
   backward one {j, i, dev}, j > i, closing a cycle with forward edges of
   the orders from i to j, as #99d's devDependencies edge does, would close
   a cycle of waits, so its version is given up. Packages are decided in
   number order, the publication order, so the picked-up version is read
   only from providers numbered below the package. A backward dev edge that
   closes no cycle is outside the model: its provider would have to be
   decided first. So is a pair of packages that dev-depend on each other,
   unless the one of them with a cause of its own is numbered first: the
   model then gives up the version that one would take, as section 19.3
   gives up first the versions of dependents with a cause of their own.
   Checker C's case below is numbered that way (core 1, fixtures 2, app
   3); numbered in section 19.2's name order, core, app, fixtures, the
   model would block app, where the text publishes it. *)
releaseBlockingKind = "blocking";
releaseOptionalKind = "optional";
releaseDevKind = "dev";
releaseKindsReading = "kinds";
releasePathReading = "path";
releaseRunReading = "run";
releaseKindReaches[edges_, source_, target_, avoid_] := Module[{reached = {source}},
  If[MemberQ[avoid, source], False,
    Do[
      If[(!MemberQ[avoid, vertex] || vertex == target) &&
          AnyTrue[edges, Function[edge, edge[[2]] == vertex && MemberQ[reached, edge[[1]]] &&
            edge[[3]] =!= releaseDevKind]],
        AppendTo[reached, vertex]],
      {vertex, source + 1, target}];
    MemberQ[reached, target]]];
releaseKindPlan[packageCount_, edges_, sources_] := Select[Range[packageCount], Function[package,
  MemberQ[sources, package] ||
    AnyTrue[sources, Function[source, source < package && releaseKindReaches[edges, source, package, {}]]]]];
releaseKindOwedAll[packageCount_, edges_, sources_] := Select[
  Flatten[Table[{source, package}, {source, sources}, {package, packageCount}], 1],
  Function[pair, pair[[1]] < pair[[2]] && releaseKindReaches[edges, pair[[1]], pair[[2]], {}]]];
releaseKindSettle[packageCount_, edges_, sources_, failed_, reading_] :=
  releaseKindSettleOwed[packageCount, edges, sources, releaseKindOwedAll[packageCount, edges, sources],
    failed, reading];
releaseKindSettleOwed[packageCount_, edges_, sources_, owed_, failed_, reading_] := Module[
  {plan, blocked = {}, bad, avoid},
  plan = Select[Range[packageCount], Function[package,
    MemberQ[sources, package] || AnyTrue[owed, Function[pair, pair[[2]] == package]]]];
  Do[
    If[MemberQ[plan, package] && !MemberQ[failed, package] && !MemberQ[sources, package],
      bad = Select[Join[failed, blocked], Function[provider, provider < package &&
        releaseKindReaches[Select[edges, Last[#] === releaseBlockingKind &], provider, package, {}]]];
      avoid = If[reading === releasePathReading, Join[failed, blocked], bad];
      If[(reading =!= releaseRunReading || bad =!= {}) &&
          !(reading === releaseKindsReading && AnyTrue[edges, Function[edge, edge[[2]] == package &&
            edge[[1]] < package && MemberQ[plan, edge[[1]]] && !MemberQ[Join[failed, blocked], edge[[1]]]]]) &&
          !AnyTrue[owed, Function[pair, pair[[2]] == package && !MemberQ[Join[failed, blocked], pair[[1]]] &&
            releaseKindReaches[edges, pair[[1]], package, avoid]]],
        AppendTo[blocked, package]]],
    {package, packageCount}];
  blocked];
releaseKindEdgeSets[packageCount_] := Flatten[Table[
    Table[Table[Join[pairs[[k]], {kinds[[k]]}], {k, Length[pairs]}],
      {kinds, Tuples[{releaseBlockingKind, releaseOptionalKind}, Length[pairs]]}],
    {pairs, Subsets[Subsets[Range[packageCount], {2}]]}], 1];
releaseKindCount = 0;
releaseKindResult = Module[{plan, speculates, sound},
 Check[TimeConstrained[Catch[
  Do[
    Do[
      Do[
        Do[
          plan = releaseKindPlan[packageCount, edges, sources];
          Do[
            If[MemberQ[plan, edge[[1]]] && MemberQ[plan, edge[[2]]],
              releaseKindCount++;
              speculates = MemberQ[releaseKindSettle[packageCount, edges, sources, {edge[[1]]}, reading],
                edge[[2]]];
              sound = AllTrue[Subsets[plan], Function[failed,
                Module[{blocked = releaseKindSettle[packageCount, edges, sources, failed, reading]},
                  !((MemberQ[failed, edge[[1]]] || MemberQ[blocked, edge[[1]]]) &&
                      !MemberQ[failed, edge[[2]]]) || MemberQ[blocked, edge[[2]]]]]];
              If[speculates =!= sound,
                Throw[{reading, packageCount, edges, sources, edge}, releaseCounterexampleTag]]],
            {edge, edges}],
          {sources, Select[Subsets[Range[packageCount]], # =!= {} &]}],
        {edges, releaseKindEdgeSets[packageCount]}],
      {packageCount, 1, releaseMaximumPackageCount}],
    {reading, {releaseRunReading, releaseKindsReading, releasePathReading}}];
  True,
  releaseCounterexampleTag
 ], mathicsTimeoutSeconds, $TimedOut], $Failed]];
requireTrue["edge kinds: the speculation rule is sound and exact under three readings of section 19.3",
  releaseKindResult];
(* What each reading gives on vector 70's shape, core <- ui <- theme over
   blocking edges, and on vector 79's, docs-site consuming ui over an
   optional edge, with the plan from a change of core alone and ui failed.
   Under "path" docs-site is blocked, which vector 79, now stating this
   plan, rules out; the next check confirms the normative reading on the
   vectors themselves. With a change of its own the consumer publishes
   under every reading. The three lines after those pin the
   choice that a failed source's contribution is lost (one optional edge from
   the changed package, which fails), and the last two pin how "run" fills
   ownCauses: a source that failed outside the bad set still counts as lost,
   and a provider that publishes passes on only what traces to a source that
   did not fail. *)
requireTrue["what each reading of section 19.3 gives on vectors 70 and 79's shapes",
  Module[{chain = {{1, 2, releaseBlockingKind}, {2, 3, releaseBlockingKind}},
      optional = {{1, 2, releaseBlockingKind}, {2, 3, releaseOptionalKind}}},
    releaseKindSettle[3, chain, {1}, {2}, releaseRunReading] === {3} &&
      releaseKindSettle[3, chain, {1}, {2}, releaseKindsReading] === {3} &&
      releaseKindSettle[3, chain, {1}, {2}, releasePathReading] === {3} &&
      releaseKindSettle[3, optional, {1}, {2}, releaseRunReading] === {} &&
      releaseKindSettle[3, optional, {1}, {2}, releaseKindsReading] === {} &&
      releaseKindSettle[3, optional, {1}, {2}, releasePathReading] === {3} &&
      releaseKindSettle[3, optional, {1, 3}, {2}, releaseKindsReading] === {} &&
      releaseKindSettle[3, optional, {1, 3}, {2}, releasePathReading] === {} &&
      releaseKindSettle[2, {{1, 2, releaseOptionalKind}}, {1}, {1}, releaseRunReading] === {} &&
      releaseKindSettle[2, {{1, 2, releaseOptionalKind}}, {1}, {1}, releaseKindsReading] === {2} &&
      releaseKindSettle[2, {{1, 2, releaseOptionalKind}}, {1}, {1}, releasePathReading] === {2} &&
      releaseKindSettle[3, {{1, 3, releaseBlockingKind}, {2, 3, releaseOptionalKind}}, {1, 2}, {1, 2},
        releaseRunReading] === {3} &&
      releaseKindSettle[3, {{1, 2, releaseOptionalKind}, {1, 3, releaseBlockingKind}, {2, 3, releaseBlockingKind}},
        {1}, {1}, releaseRunReading] === {3}]];
(* The normative reading on the vectors as section 15 and appendix B state
   them. The workspace of vectors 70 and 79 numbers core 1, cli 2, ui 3,
   api 4, docs-site 5 and @acme/theme 6; the plan is from feat(core)^^,
   within whose depth every package lies, and ui fails: vector 70 blocks
   docs-site and @acme/theme, vector 79, with docs-site -> ui optional,
   blocks @acme/theme alone. Row 91 is core -> ui -> theme with ui failed.
   Row 100: a dependent past a failed optional dependency keeps a
   contribution that passes it and a change of its own, and is blocked only
   where the dependency's own change was its whole cause. The last lines pin
   the picked-up version. Four packages, every pair owed: 3 consumes 2 over
   an optional edge and publishes on 1's contribution when 2 fails, and 4,
   which depends on 2 over a blocking edge, picks up 3's version whether its
   edge to 3 is blocking or optional; the readings without that cause block
   4. Three packages with depth, section 19.3's example: core 1 <- ui 2 <-
   theme 3, feat(core)^^ owes ui and theme, feat(ui) at the default depth 0
   owes nobody, and core fails: ui publishes for its own change and theme
   proceeds on ui's new version, which the reading without it blocks. The
   picked-up version is a planned provider's: with 3 consuming 1 and 2, 1
   the only change and failed, 2 has no new version and 3 is blocked. The
   plan comes from the owed pairs, not from reachability: ui consuming core
   with core's change at depth 0 owes ui nothing, so core's failure leaves
   ui out of the plan and blocks nothing. The picked-up version counts
   whatever brought its provider into the plan: 3 consumes 1 and 2 and 4
   consumes 3, 1's change is owed to 3 and 4 and 2's, at depth 0, to nobody,
   and 1 fails; 3 publishes on 2's version and 4 on 3's, although the only
   source 3 is owed is dead. #99d: core 1 <- lib 2 <- testutils 3, with
   lib dev-depending on testutils; lib publishes first and does not count
   testutils's version, so core's failure blocks both, and testutils's
   failure blocks nothing. Forward dev edges: 3 consumes 1 and dev-depends
   on 2, and with 1 failed it publishes on 2's version; a dev edge carries
   no contribution, so 1's change does not bring 2 into the plan over it;
   and a failed package a dependent depends on only over a dev edge cuts no
   contribution, so 4, owed 1's change through 2 and 3 and dev-depending on
   2, publishes with 2 and 3 failed, as past an optional one; that line
   alone fails where dev edges count as blocking in the bad set, so it
   pins that a provider reached only over a dev edge is no bad provider
   (the dev edit to releaseKindReaches does not reach the bad set, which
   reads blocking edges alone). Checker C's case: app 3 depends on core 1, and app and fixtures 2 dev-depend on each
   other; core's change is owed to app, fixtures has its own, core fails:
   fixtures waits for nothing, so app keeps fixtures's version and
   publishes. Five more pin what a dev edge does: a contribution's path
   does not pass one (4 is owed 1's change through 2, also reaches 1 over 3
   and a dev edge, and 2 fails: 4 is blocked); a failed provider over a dev
   edge supplies no version (3 consumes 1 and dev-depends on 2, both change
   and fail: 3 is blocked); a dev provider outside the plan supplies none
   (only 1 changes and fails: 3 is blocked); and a version picked up over
   a dev edge is a cause whatever brought the provider into the plan, also
   where the dependent has no live source and the provider no cause of its
   own (2, brought in by 1, dev-provides for 4, which consumes 3; 1 and 3
   change and 3 fails: 4 publishes on 2's version). *)
requireTrue["the normative reading of section 19.3 reproduces vectors 70 and 79 and rows 91, 99d and 100 of section 15, with devDependencies edges",
  Module[{fixture = Function[docsKind, {{1, 2, releaseBlockingKind}, {1, 3, releaseBlockingKind},
      {1, 4, releaseBlockingKind}, {3, 5, docsKind}, {3, 6, releaseBlockingKind}}]},
    releaseKindSettle[6, fixture[releaseBlockingKind], {1}, {3}, releaseKindsReading] === {5, 6} &&
      releaseKindSettle[6, fixture[releaseOptionalKind], {1}, {3}, releaseKindsReading] === {6} &&
      releaseKindSettle[3, {{1, 2, releaseBlockingKind}, {2, 3, releaseBlockingKind}}, {1}, {2},
        releaseKindsReading] === {3} &&
      releaseKindSettle[3, {{1, 2, releaseBlockingKind}, {2, 3, releaseOptionalKind}}, {1}, {2},
        releaseKindsReading] === {} &&
      releaseKindSettle[2, {{1, 2, releaseOptionalKind}}, {1, 2}, {1}, releaseKindsReading] === {} &&
      releaseKindSettle[2, {{1, 2, releaseOptionalKind}}, {1}, {1}, releaseKindsReading] === {2} &&
      releaseKindSettle[4, {{1, 2, releaseBlockingKind}, {2, 3, releaseOptionalKind}, {2, 4, releaseBlockingKind},
        {3, 4, releaseBlockingKind}}, {1}, {2}, releaseKindsReading] === {} &&
      releaseKindSettle[4, {{1, 2, releaseBlockingKind}, {2, 3, releaseOptionalKind}, {2, 4, releaseBlockingKind},
        {3, 4, releaseBlockingKind}}, {1}, {2}, releaseRunReading] === {4} &&
      releaseKindSettle[4, {{1, 2, releaseBlockingKind}, {2, 3, releaseOptionalKind}, {2, 4, releaseBlockingKind},
        {3, 4, releaseOptionalKind}}, {1}, {2}, releaseKindsReading] === {} &&
      releaseKindSettle[4, {{1, 2, releaseBlockingKind}, {2, 3, releaseOptionalKind}, {2, 4, releaseBlockingKind},
        {3, 4, releaseOptionalKind}}, {1}, {2}, releaseRunReading] === {4} &&
      releaseKindSettleOwed[3, {{1, 2, releaseBlockingKind}, {2, 3, releaseBlockingKind}}, {1, 2},
        {{1, 2}, {1, 3}}, {1}, releaseKindsReading] === {} &&
      releaseKindSettleOwed[3, {{1, 2, releaseBlockingKind}, {2, 3, releaseBlockingKind}}, {1, 2},
        {{1, 2}, {1, 3}}, {1}, releaseRunReading] === {3} &&
      releaseKindSettle[3, {{1, 2, releaseBlockingKind}, {2, 3, releaseBlockingKind}}, {1, 2}, {1},
        releaseRunReading] === {} &&
      releaseKindSettle[3, {{1, 3, releaseBlockingKind}, {2, 3, releaseBlockingKind}}, {1}, {1},
        releaseKindsReading] === {3} &&
      releaseKindSettleOwed[2, {{1, 2, releaseBlockingKind}}, {1}, {}, {1}, releaseKindsReading] === {} &&
      releaseKindSettleOwed[4, {{1, 3, releaseBlockingKind}, {2, 3, releaseBlockingKind},
        {3, 4, releaseBlockingKind}}, {1, 2}, {{1, 3}, {1, 4}}, {1}, releaseKindsReading] === {} &&
      releaseKindSettle[3, {{1, 2, releaseBlockingKind}, {2, 3, releaseBlockingKind}, {3, 2, releaseDevKind}}, {1},
        {1}, releaseKindsReading] === {2, 3} &&
      releaseKindSettle[3, {{1, 2, releaseBlockingKind}, {2, 3, releaseBlockingKind}, {3, 2, releaseDevKind}}, {1},
        {3}, releaseKindsReading] === {} &&
      releaseKindSettle[3, {{1, 3, releaseBlockingKind}, {2, 3, releaseDevKind}}, {1, 2}, {1},
        releaseKindsReading] === {} &&
      releaseKindSettle[2, {{1, 2, releaseDevKind}}, {1}, {1}, releaseKindsReading] === {} &&
      releaseKindSettle[4, {{1, 2, releaseOptionalKind}, {2, 3, releaseOptionalKind}, {3, 4, releaseOptionalKind},
        {2, 4, releaseDevKind}}, {1}, {2, 3}, releaseKindsReading] === {} &&
      releaseKindSettleOwed[3, {{1, 3, releaseBlockingKind}, {2, 3, releaseDevKind}, {3, 2, releaseDevKind}}, {1, 2},
        {{1, 3}}, {1}, releaseKindsReading] === {} &&
      releaseKindSettleOwed[4, {{1, 2, releaseBlockingKind}, {2, 4, releaseBlockingKind}, {1, 3, releaseOptionalKind},
        {3, 4, releaseDevKind}}, {1}, {{1, 2}, {1, 4}}, {2}, releaseKindsReading] === {4} &&
      releaseKindSettle[3, {{1, 3, releaseBlockingKind}, {2, 3, releaseDevKind}}, {1, 2}, {1, 2},
        releaseKindsReading] === {3} &&
      releaseKindSettle[3, {{1, 3, releaseBlockingKind}, {2, 3, releaseDevKind}}, {1}, {1},
        releaseKindsReading] === {3} &&
      releaseKindSettle[4, {{1, 2, releaseBlockingKind}, {3, 4, releaseBlockingKind}, {2, 4, releaseDevKind}}, {1, 3},
        {3}, releaseKindsReading] === {}]];
(* Section 19.3's picked-up versions given up along a cycle through
   devDependencies edges (#99e, #99f). Packages 1..n in section 19.2's
   order; a package i has a version stage 3i-2, a build 3i-1 and a record
   3i, in that order. A pickup {d, p} is d taking up p's new version over a
   dev edge, which no publication or propagation order and no blocking kind
   reads. Its waits: d's version stage waits for p's record where d's stage
   reads versions (stages), and d's record waits for p's where d has no
   cause of its own that survives every failure (own). The fixed edges are
   each package's stages and the build waits of p's space relation over
   the edge: build, p's build before d's; publish, p's record before d's
   build; none, nothing. devPickupsGivenUp gives up, pickup by pickup, one
   whose wait is not implied by the fixed edges and lies on a cycle of the
   fixed edges and the waits still kept: first the pickups of dependents
   with a cause of their own, then the others, each pass by dependent and,
   for one dependent, by provider; then it takes back, in that order by
   dependent and provider, the two passes taken together, every pickup
   given up whose waits close no cycle with those kept. Kept as
   falsifications: devByProvider orders the pickups by provider first,
   devOnePass has no separate pass for the dependents with a cause of their
   own, devNoTakeBack has no take-back pass, devPassTakeBack takes back in
   the order of the passes, the dependents with a cause of their own
   first. *)
devSpec = "spec";
devByProvider = "byProvider";
devOnePass = "onePass";
devNoTakeBack = "noTakeBack";
devPassTakeBack = "passTakeBack";
devBuildRelation = "build";
devPublishRelation = "publish";
devNoneRelation = "none";
devReaches[edges_, from_, to_] := Module[{seen = {from}, frontier = {from}},
  While[frontier =!= {},
    frontier = Complement[Union[Last /@ Select[edges, MemberQ[frontier, First[#]] &]], seen];
    seen = Union[seen, frontier]];
  MemberQ[seen, to]];
devFixedEdges[packageCount_, pickups_, relations_] := Join[
  Flatten[Table[{{3 i - 2, 3 i - 1}, {3 i - 1, 3 i}}, {i, packageCount}], 1],
  Flatten[Map[Function[pickup, Which[
    relations[[pickup[[2]]]] === devBuildRelation, {{3 pickup[[2]] - 1, 3 pickup[[1]] - 1}},
    relations[[pickup[[2]]]] === devPublishRelation, {{3 pickup[[2]], 3 pickup[[1]] - 1}},
    True, {}]], pickups], 1]];
devWaitEdges[pickup_, stages_, own_] := Join[
  If[stages[[pickup[[1]]]], {{3 pickup[[2]], 3 pickup[[1]] - 2}}, {}],
  If[own[[pickup[[1]]]], {}, {{3 pickup[[2]], 3 pickup[[1]]}}]];
devGraph[fixed_, pickups_, givenUp_, stages_, own_] :=
  Join[fixed, Flatten[Map[devWaitEdges[#, stages, own] &, Complement[pickups, givenUp]], 1]];
devClosesCycle[pickup_, graph_, fixed_, stages_, own_, isFixedExempt_] := AnyTrue[devWaitEdges[pickup, stages, own],
  Function[edge, !(isFixedExempt && devReaches[fixed, edge[[1]], edge[[2]]]) &&
    devReaches[graph, edge[[2]], edge[[1]]]]];
devPickupsGivenUp[packageCount_, pickups_, relations_, stages_, own_, rule_] := Module[
  {fixed = devFixedEdges[packageCount, pickups, relations], ordered, passes, givenUp = {}},
  ordered = If[rule === devByProvider, SortBy[pickups, {#[[2]], #[[1]]} &], SortBy[pickups, {#[[1]], #[[2]]} &]];
  passes = If[rule === devOnePass, {ordered},
    {Select[ordered, own[[#[[1]]]] &], Select[ordered, !own[[#[[1]]]] &]}];
  Do[
    Do[
      If[devClosesCycle[pickup, devGraph[fixed, pickups, givenUp, stages, own], fixed, stages, own, True],
        givenUp = Append[givenUp, pickup]],
      {pickup, pass}],
    {pass, passes}];
  If[rule =!= devNoTakeBack,
    Do[
      If[MemberQ[givenUp, pickup] && !devClosesCycle[pickup,
          devGraph[fixed, pickups, DeleteCases[givenUp, pickup], stages, own], fixed, stages, own, False],
        givenUp = DeleteCases[givenUp, pickup]],
      {pickup, If[rule === devPassTakeBack, Flatten[passes, 1], ordered]}]];
  Sort[givenUp]];
(* What every outcome must satisfy: the waits kept close no cycle that the
   fixed edges do not close by themselves, and no pickup given up can be
   taken back alone. *)
devIsSound[packageCount_, pickups_, relations_, stages_, own_, givenUp_] := Module[
  {fixed = devFixedEdges[packageCount, pickups, relations]},
  !AnyTrue[Complement[pickups, givenUp], devClosesCycle[#, devGraph[fixed, pickups, givenUp, stages, own], fixed,
      stages, own, True] &] &&
    AllTrue[givenUp, devClosesCycle[#, devGraph[fixed, pickups, DeleteCases[givenUp, #], stages, own], fixed,
      stages, own, False] &]];
(* Every case of two packages: pickups over dev edges either way, each
   package's space relation, whether its version stage reads versions and
   whether it has a cause of its own (576 cases); and three packages whose
   version stages read versions, each with a cause of its own, under every
   set of pickups, each space building its consumers under build or none
   (512 cases). *)
devCases = Join[
  Flatten[Table[{2, pickups, relations, stages, own},
    {pickups, Subsets[{{1, 2}, {2, 1}}]},
    {relations, Tuples[{devBuildRelation, devPublishRelation, devNoneRelation}, 2]},
    {stages, Tuples[{True, False}, 2]}, {own, Tuples[{True, False}, 2]}], 3],
  Flatten[Table[{3, pickups, relations, {True, True, True}, {True, True, True}},
    {pickups, Subsets[{{1, 2}, {1, 3}, {2, 1}, {2, 3}, {3, 1}, {3, 2}}]},
    {relations, Tuples[{devBuildRelation, devNoneRelation}, 3]}], 1]];
devHolds[case_, rule_] := devIsSound[case[[1]], case[[2]], case[[3]], case[[4]], case[[5]],
  devPickupsGivenUp[case[[1]], case[[2]], case[[3]], case[[4]], case[[5]], rule]];
devTwoCases = Take[devCases, 576];
devThreeCases = Drop[devCases, 576];
(* #99e: alpha 1 and beta 2 dev-depend on each other, both changed, both
   stages read versions, relation none: alpha gives up beta's version. #99f:
   a 1 under none, b 2 under build, each with a fix: b's version of a stays
   given up, a's is taken back. With 1 lacking a cause of its own, its
   record waits too, and the first pass gives up 2's version of 1. The
   unit test with x 1 dev-depending on y 2 and z 3, both dev-depending on
   x: x gives up both. Three packages, only 2 with a cause of its own, 3's
   space building its consumers under build, pickups 1 <- 2, 1 <- 3,
   2 <- 1, 2 <- 3 and 3 <- 1: all five are given up, and taken back in
   the order by dependent, 2's version of 1 and 1's of 3 stay given up;
   taking back in the order of the passes keeps 1's version of 2 given up
   instead (checker B's case). *)
devPair = {{1, 2}, {2, 1}};
requireTrue["devDependencies cycles: #99e gives up the first dependent's version, #99f takes one back, the dependents with a cause of their own go first, and one dependent's providers in order",
  devPickupsGivenUp[2, devPair, {devNoneRelation, devNoneRelation}, {True, True}, {True, True}, devSpec] ===
      {{1, 2}} &&
    devPickupsGivenUp[2, devPair, {devNoneRelation, devBuildRelation}, {True, True}, {True, True}, devSpec] ===
      {{2, 1}} &&
    devPickupsGivenUp[2, devPair, {devNoneRelation, devNoneRelation}, {True, True}, {False, True}, devSpec] ===
      {{2, 1}} &&
    devPickupsGivenUp[3, {{1, 2}, {1, 3}, {2, 1}, {3, 1}}, {devNoneRelation, devNoneRelation, devNoneRelation},
      {True, True, True}, {True, True, True}, devSpec] === {{1, 2}, {1, 3}} &&
    devPickupsGivenUp[3, {{1, 2}, {1, 3}, {2, 1}, {2, 3}, {3, 1}}, {devNoneRelation, devNoneRelation, devBuildRelation},
      {True, True, True}, {False, True, False}, devSpec] === {{2, 1}, {3, 1}}];
(* Mathics can crash when AllTrue calls devHolds, which evaluates nested
   local functions. Evaluate each case explicitly and keep the first witness. *)
devCounterexampleTag = "devCounterexample";
devCasesPart[cases_] := Catch[
  Do[If[!TrueQ[devHolds[testCase, devSpec]], Throw[testCase, devCounterexampleTag]],
    {testCase, cases}];
  True, devCounterexampleTag];
devTwoResult = checkFiniteParts[finiteBatches[devTwoCases, 128], devCasesPart];
devThreeResult = checkFiniteParts[finiteBatches[devThreeCases, 128], devCasesPart];
requireTrue["devDependencies cycles, two packages: the waits kept close no cycle of their own and no version given up can be taken back alone",
  If[devTwoResult === True, Length[devTwoCases] == 576, devTwoResult]];
requireTrue["devDependencies cycles, three packages: the waits kept close no cycle of their own and no version given up can be taken back alone",
  If[devThreeResult === True, Length[devThreeCases] == 512, devThreeResult]];
requireTrue["devDependencies cycles: ordering by provider, one pass for every dependent, no take-back pass or a take-back in the order of the passes misplans",
  devPickupsGivenUp[2, devPair, {devNoneRelation, devNoneRelation}, {True, True}, {True, True}, devByProvider] =!=
      {{1, 2}} &&
    devPickupsGivenUp[2, devPair, {devNoneRelation, devNoneRelation}, {True, True}, {False, True}, devOnePass] =!=
      {{2, 1}} &&
    devPickupsGivenUp[2, devPair, {devNoneRelation, devBuildRelation}, {True, True}, {True, True}, devNoTakeBack] =!=
      {{2, 1}} &&
    !devHolds[{2, devPair, {devNoneRelation, devBuildRelation}, {True, True}, {True, True}}, devNoTakeBack] &&
    devPickupsGivenUp[3, {{1, 2}, {1, 3}, {2, 1}, {2, 3}, {3, 1}}, {devNoneRelation, devNoneRelation, devBuildRelation},
      {True, True, True}, {False, True, False}, devPassTakeBack] === {{1, 2}, {3, 1}}];
(* Where the two release models overlap, every edge blocking and every
   package releasing (the sources are the packages with a cause of their
   own and the packages with no provider), releaseSettle and
   releaseKindSettle block the same packages under each reading. With every
   edge blocking, the readings' differences over edge kinds do not show:
   this check tests that the two models agree, and the readings themselves
   are pinned by the checks on the vectors above. *)
releaseModelsCount = 0;
releaseModelsPart[{packageCount_, packageEdges_, own_}] := Module[{edges, sources, blocked}, Catch[
  edges = Table[Join[pair, {releaseBlockingKind}], {pair, packageEdges}];
  sources = Select[Range[packageCount], Function[package,
    MemberQ[own, package] || releaseProviders[packageEdges, package] === {}]];
  Do[
    blocked = First[releaseSettle[packageCount, packageEdges, failed, own]];
    Do[
      releaseModelsCount++;
      If[releaseKindSettle[packageCount, edges, sources, failed, reading] =!= blocked,
        Throw[{reading, packageCount, packageEdges, own, failed}, releaseCounterexampleTag]],
      {reading, {releaseRunReading, releaseKindsReading, releasePathReading}}],
    {failed, releaseSubsets[packageCount]}];
  True, releaseCounterexampleTag]];
releaseModelsResult = checkFiniteParts[releaseCaseParts, releaseModelsPart];
requireTrue["the two release models agree where every edge is blocking and every package releases",
  releaseModelsResult];
Print["Release graph checks: ", releaseFailureFreeCount, " failure-free, ",
  releaseEngineCount, " speculating-engine, ", releaseReworkCount,
  " rework cases, ", releaseKindCount,
  " edge-kind provider pairs over three readings and ", releaseModelsCount,
  " model comparisons; 1 <= packages <= 3, durations in {1,2}."];
(* Owner lane of SPEC.md section 28.6 for one owner's publications. Package i
   has an exclusive preparation of duration x_i (zero where it writes nothing
   before its revalidation), then its revalidation and command of duration
   p_i, shared, and later its record of duration r_i, exclusive. A schedule
   gives every package the start s_i of its command and the start t_i of its
   record; the preparation occupies [s_i - x_i, s_i). The premises:
   (1) an exclusive interval overlaps no other interval of the owner;
   (2) shared intervals overlap only each other, at most `slots` at a time;
   (3) the command starts where the preparation ends, so the downgrade admits
   no writer between the revalidation and the command (the lane of section
   13.11, Records and capacity);
   (4) a record starts after its own command ends; times are nonnegative
   integers;
   (5) where record units reserve recording capacity, unit i holds one from
   s_i - x_i to t_i + r_i, at most `recordSlots` at a time; recordSlots equal
   to the number of packages never binds.
   Every schedule the premises admit up to the horizon is enumerated, and each
   claim is computed from those schedules. Finite enumeration below is
   evidence for small cases, not a proof for all owners. *)
laneMaximumPackageCount = 2;
laneDurationChoices = {1, 2};
lanePreparationChoices = {0, 1};
laneExclusiveKind = "exclusive";
laneSharedKind = "shared";
laneCounterexampleTag = "laneCounterexample";
laneCommandIntervals[preparations_, publications_, starts_] := Join[
  Flatten[Table[
    If[preparations[[package]] > 0,
      {{starts[[package]] - preparations[[package]], starts[[package]], laneExclusiveKind}}, {}],
    {package, Length[publications]}], 1],
  Table[{starts[[package]], starts[[package]] + publications[[package]], laneSharedKind},
    {package, Length[publications]}]];
laneRecordInterval[start_, duration_] := {start, start + duration, laneExclusiveKind};
laneIntervals[preparations_, publications_, records_, starts_, recordStarts_] := Join[
  laneCommandIntervals[preparations, publications, starts],
  MapThread[laneRecordInterval, {recordStarts, records}]];
laneOverlaps[first_, second_] := first[[1]] < second[[2]] && second[[1]] < first[[2]];
laneAdmits[intervals_, slots_] := Module[{count = Length[intervals], horizon},
  horizon = Max[intervals[[All, 2]]];
  And @@ Flatten[Table[
      !(laneOverlaps[intervals[[first]], intervals[[second]]] &&
        (intervals[[first, 3]] === laneExclusiveKind || intervals[[second, 3]] === laneExclusiveKind)),
      {first, count}, {second, first + 1, count}]] &&
    And @@ Table[
      Count[intervals, {start_, end_, kind_} /; kind === laneSharedKind && start <= instant < end] <= slots,
      {instant, 0, horizon - 1}]];
(* Recording occupancy can only increase at a unit start. On the integer
   clock, also check time zero for units already open there. *)
laneRecordingAdmits[preparations_, records_, starts_, recordStarts_, recordSlots_, horizon_] := Module[
  {unitStarts = starts - preparations, unitEnds = recordStarts + records, events},
  If[recordSlots >= Length[starts], Return[True]];
  events = Select[DeleteDuplicates[Prepend[Ceiling /@ unitStarts, 0]], 0 <= # <= horizon - 1 &];
  And @@ Table[
    Total[MapThread[Boole[#1 <= instant < #2] &, {unitStarts, unitEnds}]] <= recordSlots,
    {instant, events}]];
laneRecordsAreDisjoint[starts_, ends_] := And @@ Flatten[Table[
  ends[[first]] <= starts[[second]] || ends[[second]] <= starts[[first]],
  {first, Length[starts]}, {second, first + 1, Length[starts]}]];
(* A record can only rule out a schedule. Reject overlapping commands and
   preparations first, then consider only record starts that overlap neither.
   A placement that exceeds recording capacity with the earliest possible
   records cannot regain capacity by moving them later. Check capacity again
   with the actual record starts, and compare the records to each other. *)
laneRecordStarts[earliest_, duration_, horizon_, commands_] := Select[
  Range[earliest, horizon - duration], Function[start,
    !AnyTrue[commands, laneOverlaps[#, laneRecordInterval[start, duration]] &]]];
laneMakespansWithin[preparations_, publications_, records_, slots_, recordSlots_, horizon_] := Module[
  {count = Length[publications], startChoices, recordChoices, makespans = {}, commands, recordEnds},
  startChoices = Tuples[Table[Range[preparations[[package]],
      horizon - publications[[package]] - records[[package]]], {package, count}]];
  Do[
    commands = laneCommandIntervals[preparations, publications, starts];
    If[TrueQ[laneAdmits[commands, slots] &&
        laneRecordingAdmits[preparations, records, starts, starts + publications, recordSlots, horizon]],
      recordChoices = Tuples[Table[
        laneRecordStarts[starts[[package]] + publications[[package]], records[[package]], horizon, commands],
        {package, count}]];
      Do[
        recordEnds = recordStarts + records;
        If[TrueQ[laneRecordsAreDisjoint[recordStarts, recordEnds] &&
            laneRecordingAdmits[preparations, records, starts, recordStarts, recordSlots, horizon]],
          AppendTo[makespans, Max[recordEnds]]],
        {recordStarts, recordChoices}]],
    {starts, startChoices}];
  makespans];
(* Up to the serial horizon, with no recording capacity that binds. *)
laneMakespans[preparations_, publications_, records_, slots_] :=
  laneMakespansWithin[preparations, publications, records, slots, Length[publications],
    Total[preparations + publications + records]];
(* The whole-unit lane of section 27.2: each package's preparation, command
   and record back to back, one package after another. *)
laneSerialSchedule[preparations_, publications_, records_] := Module[
  {count = Length[publications], clock = 0, starts, recordStarts},
  starts = ConstantArray[0, count];
  recordStarts = ConstantArray[0, count];
  Do[
    starts[[package]] = clock + preparations[[package]];
    recordStarts[[package]] = starts[[package]] + publications[[package]];
    clock = recordStarts[[package]] + records[[package]],
    {package, count}];
  laneIntervals[preparations, publications, records, starts, recordStarts]];
(* The owner term O of MATH.md section 8 clause 1, and O', which adds the
   publication time of the publications with a preparing write. For at most
   two publications under premises (1) to (4) O' is the least makespan: with
   no preparing write the commands start together within the budget or run
   one after the other at a budget of 1; with one, its preparation comes first
   and both commands start where it ends; with two, the publications run
   whole one after the other. The loop below asserts that equality. For three
   it can be exceeded: no preparing write, p = r = (1, 1, 1), budget 2 gives 5
   against O' = 9/2. *)
laneOwnerTerm[preparations_, publications_, records_, slots_] :=
  Total[preparations + records] + Max[Max[publications], Total[publications]/slots];
laneDowngradeOwnerTerm[preparations_, publications_, records_, slots_] :=
  Total[preparations + records] + Max[Max[publications], Total[publications]/slots,
    Total[Table[If[preparations[[package]] > 0, publications[[package]], 0],
      {package, Length[publications]}]]];
laneCount = 0;
laneOwnerPart[{packages_, slots_, durationCases_}] := Module[
  {preparations, publications, records, makespans, serial}, Catch[
  Do[
    preparations = Take[durations, packages];
    publications = Take[Drop[durations, packages], packages];
    records = Drop[durations, 2 packages];
    makespans = laneMakespans[preparations, publications, records, slots];
    serial = laneSerialSchedule[preparations, publications, records];
    laneCount++;
    If[!TrueQ[makespans =!= {} &&
        Min[makespans] == laneDowngradeOwnerTerm[preparations, publications, records, slots] &&
        laneDowngradeOwnerTerm[preparations, publications, records, slots] >=
          laneOwnerTerm[preparations, publications, records, slots] &&
        laneAdmits[serial, slots] &&
        Max[serial[[All, 2]]] == Total[preparations + publications + records] &&
        Min[makespans] <= Max[serial[[All, 2]]]],
      Throw[{preparations, publications, records, slots}, laneCounterexampleTag]];
    If[slots >= packages && Total[preparations] == 0 &&
        !TrueQ[Min[makespans] == Max[publications] + Total[records]],
      Throw[{"floor", publications, records, slots}, laneCounterexampleTag]],
    {durations, durationCases}];
  True, laneCounterexampleTag]];
laneParts = Flatten[Table[
  Table[{packages, slots, durationCases}, {slots, 1, packages},
    {durationCases, finiteBatches[Tuples[Join[ConstantArray[lanePreparationChoices, packages],
      ConstantArray[laneDurationChoices, 2 packages]]], 8]}],
  {packages, 1, laneMaximumPackageCount}], 2];
laneResult = checkFiniteParts[laneParts, laneOwnerPart];
requireTrue["owner lane: owner terms O <= O' bound every schedule, serial units admitted, overlap floor max(p) + sum(r)",
  laneResult];
requireTrue["owner lane strictly shortens an owner's three publications",
  Module[{publications = {2, 2, 2}, records = {1, 1, 1}, preparations = {0, 0, 0}, overlapped, serial},
    overlapped = laneIntervals[preparations, publications, records, {0, 0, 0}, {2, 3, 4}];
    serial = laneSerialSchedule[preparations, publications, records];
    laneAdmits[overlapped, 3] && Max[overlapped[[All, 2]]] == 5 &&
      laneOwnerTerm[preparations, publications, records, 3] == 5 &&
      laneAdmits[serial, 3] && Max[serial[[All, 2]]] == 9 &&
      !laneAdmits[overlapped, 2]]];
(* Vector 19c: a budget between 1 and the number of publications. No
   admitted schedule ends by 6, the owner term, and one ends at 7. *)
requireTrue["owner lane with a budget of 2 for three publications: O = 6 bounds every schedule and is not attained",
  Module[{publications = {2, 2, 2}, records = {1, 1, 1}, preparations = {0, 0, 0}},
    laneOwnerTerm[preparations, publications, records, 2] == 6 &&
      laneMakespansWithin[preparations, publications, records, 2, 3, 6] === {} &&
      Min[laneMakespansWithin[preparations, publications, records, 2, 3, 7]] == 7]];
(* Premise (5): with one recording capacity two units cannot overlap, so the
   floor max(p) + sum(r) = 3 needs a capacity of 2. *)
requireTrue["owner lane floor needs a recording capacity per overlapping unit",
  Module[{publications = {1, 1}, records = {1, 1}, preparations = {0, 0}},
    Min[laneMakespansWithin[preparations, publications, records, 2, 2, 4]] == 3 &&
      Min[laneMakespansWithin[preparations, publications, records, 2, 1, 4]] == 4]];
requireTrue["owner lane: a preparing write never overlaps a running command",
  Module[{intervals = laneIntervals[{0, 1}, {2, 2}, {1, 1}, {0, 1}, {3, 4}]},
    !laneAdmits[intervals, 2] &&
      laneAdmits[laneIntervals[{0, 1}, {2, 2}, {1, 1}, {0, 3}, {5, 6}], 2]]];
(* Two publications that both prepare: under premise (3) they end no sooner
   than serialized whole, 8 = O', above O = 6. *)
requireTrue["owner lane: two publications with preparing writes gain nothing from overlap",
  Module[{publications = {2, 2}, records = {1, 1}, preparations = {1, 1}},
    laneOwnerTerm[preparations, publications, records, 2] == 6 &&
      laneDowngradeOwnerTerm[preparations, publications, records, 2] == 8 &&
      Min[laneMakespans[preparations, publications, records, 2]] == 8]];
(* Vector 19c's recording capacities for three publications with a budget of
   3: capacity 1 ends at 9, which is also Wunit / 1, and capacity 2 ends at 7,
   above Wunit / 2 = 9/2. *)
requireTrue["vector 19c: recording capacity 1 gives 9 and capacity 2 gives 7 for three publications",
  Module[{publications = {2, 2, 2}, records = {1, 1, 1}, preparations = {0, 0, 0}},
    Min[laneMakespansWithin[preparations, publications, records, 3, 1, 9]] == 9 ==
        Total[preparations + publications + records]/1 &&
      laneMakespansWithin[preparations, publications, records, 3, 2, 6] === {} &&
      Min[laneMakespansWithin[preparations, publications, records, 3, 2, 7]] == 7 &&
      7 >= Total[preparations + publications + records]/2]];
(* Corollary 2 of *The compiled plan* (MATH.md section 16): ten publications with p_i = 9, r_i = 1 and a
   budget of ten have the owner term 19, and every command at 0 with the
   records one after another ends at 19. *)
requireTrue["ten publications of 9 with records of 1 and a budget of 10: owner term 19, attained",
  Module[{publications = ConstantArray[9, 10], records = ConstantArray[1, 10], preparations = ConstantArray[0, 10],
      intervals},
    intervals = laneIntervals[preparations, publications, records, ConstantArray[0, 10], Range[9, 18]];
    laneOwnerTerm[preparations, publications, records, 10] == 19 &&
      laneAdmits[intervals, 10] && Max[intervals[[All, 2]]] == 19]];
(* The limit of the equality above: three unit publications with unit
   records and a budget of 2 end at 5, above O' = 9/2. *)
requireTrue["owner lane: three publications can end above O' (5 against 9/2)",
  Min[laneMakespansWithin[{0, 0, 0}, {1, 1, 1}, {1, 1, 1}, 2, 3, 6]] == 5 &&
    laneDowngradeOwnerTerm[{0, 0, 0}, {1, 1, 1}, {1, 1, 1}, 2] == 9/2];
(* Section 28.6's revalidation order, for publications without preparing
   writes. Package i's span runs from spans[[i]], at or before its command's
   start, to the command's end e_i; two spans overlap where they are open at
   once for more than an instant (spans that only touch do not). Its
   revalidation after the command runs at k_i, the latest command end among
   i and the publications whose spans overlap i's. While it waits, in
   [e_i, k_i), no new span begins (rule laneBarOnSpans, section 28.6) or, in
   the round-3 sentence kept as a falsification, no command starts (rule
   laneBarOnCommands). A record never overlaps a span or another record.
   A publication that leaves its shared hold without running its command
   (withheld by its revalidation, cancelled) is a publication of length 0
   whose command start is the moment it leaves: its span ends there.
   The budget slot is held over the command (slot last, or slot first
   released at the command's end) or, where slotThroughRecord, from the
   span's start to the record's end (slot first, held to the record: the
   engine's publish task). *)
laneBarOnSpans = "spans";
laneBarOnCommands = "commands";
laneSpanAtCommand = "atCommand";
laneSpanGatingAdmits[publications_, spans_, starts_, rule_] := Module[
  {count = Length[publications], ends, waits},
  ends = starts + publications;
  waits = Table[Max[Table[If[other == package || spans[[other]] < ends[[package]], ends[[other]], 0],
    {other, count}]], {package, count}];
  AllTrue[Range[count], Function[package, AllTrue[Range[count], Function[other,
    other == package || !(ends[[package]] <=
      If[rule === laneBarOnCommands, starts[[other]], spans[[other]]] < waits[[package]])]]]]];
laneSpanMakespans[publications_, records_, slots_, horizon_, spanStarts_, rule_, slotThroughRecord_] := Module[
  {count = Length[publications], startChoices, recordChoices, makespans = {}, spans, ends, intervals},
  startChoices = Tuples[Table[Range[If[spanStarts === laneSpanAtCommand, 0, spanStarts[[package]]],
      horizon - publications[[package]] - records[[package]]], {package, count}]];
  Do[
    spans = If[spanStarts === laneSpanAtCommand, starts, spanStarts];
    ends = starts + publications;
    If[laneSpanGatingAdmits[publications, spans, starts, rule] &&
        (slotThroughRecord ||
          laneRecordingAdmits[ConstantArray[0, count], ConstantArray[0, count], starts, ends, slots, horizon]),
      recordChoices = Tuples[Table[Range[ends[[package]], horizon - records[[package]]], {package, count}]];
      Do[
        intervals = Join[
          Table[{spans[[package]], ends[[package]], laneSharedKind}, {package, count}],
          Table[{recordStarts[[package]], recordStarts[[package]] + records[[package]], laneExclusiveKind},
            {package, count}]];
        If[laneAdmits[intervals, count] &&
            (!slotThroughRecord ||
              laneRecordingAdmits[starts - spans, records, starts, recordStarts, slots, horizon]),
          AppendTo[makespans, Max[intervals[[All, 2]]]]],
        {recordStarts, recordChoices}]],
    {starts, startChoices}];
  makespans];
(* FINDINGS.md and vector 19e: commands of 1, 2 and 1, records of 1, a
   budget of 2. With each span opening at its command (slot first), the
   order gives 6, whether the slot is held to the command's or the record's
   end. Where all three spans open at 0 and the slot is held only over the
   command (slot last), the rule of section 28.6 admits the waiting
   publication's command and ends at 5, while barring commands admits no
   schedule within the serial horizon 7. Where the spans open at 0, 0 and 1,
   before the commands, and the slot is held over the command, the bar on
   spans is what decides: without it the three end at 5, with it at 6, and
   barring commands instead admits no schedule within 7. Vector 19c under
   the engine's slot: 5 at a budget of 3, 7 at 2. Last, a publication
   withheld after its revalidation: A's command runs 0 to 1 beside W's span
   from 0, and W leaves its hold at 2, which ends its span, so A's
   revalidation waits until 2 and a new span may begin at 2, not at 1; were
   W's span left open, as by the letter of a span ending only with a
   command (here: W leaving at the horizon 100), no new span could begin.
   The check is split in six so that each part stays well within the time
   bound of requireTrue under every kernel these checks run on. *)
requireTrue["revalidation order, slot first and held to the record: 1, 2, 1 at budget 2 ends at 6",
  Module[{publications = {1, 2, 1}, records = {1, 1, 1}},
    laneSpanMakespans[publications, records, 2, 5, laneSpanAtCommand, laneBarOnSpans, True] === {} &&
      Min[laneSpanMakespans[publications, records, 2, 6, laneSpanAtCommand, laneBarOnSpans, True]] == 6]];
requireTrue["revalidation order, slot first and held to the command: 1, 2, 1 at budget 2 ends at 6",
  Module[{publications = {1, 2, 1}, records = {1, 1, 1}},
    laneSpanMakespans[publications, records, 2, 5, laneSpanAtCommand, laneBarOnSpans, False] === {} &&
      Min[laneSpanMakespans[publications, records, 2, 6, laneSpanAtCommand, laneBarOnSpans, False]] == 6]];
requireTrue["revalidation order, spans opened before the commands: spans barred, not commands; 5 with spans at 0, 6 with spans at 0, 0 and 1",
  Module[{publications = {1, 2, 1}, records = {1, 1, 1}},
    Min[laneSpanMakespans[publications, records, 2, 5, {0, 0, 0}, laneBarOnSpans, False]] == 5 &&
      laneSpanMakespans[publications, records, 2, 7, {0, 0, 0}, laneBarOnCommands, False] === {} &&
      laneSpanMakespans[publications, records, 2, 5, {0, 0, 1}, laneBarOnSpans, False] === {} &&
      Min[laneSpanMakespans[publications, records, 2, 6, {0, 0, 1}, laneBarOnSpans, False]] == 6 &&
      laneSpanMakespans[publications, records, 2, 7, {0, 0, 1}, laneBarOnCommands, False] === {}]];
requireTrue["revalidation order under the engine's slot: vector 19c unchanged, 5 at a budget of 3 and none within 6 at 2",
  Module[{records = {1, 1, 1}},
    Min[laneSpanMakespans[{2, 2, 2}, records, 3, 5, laneSpanAtCommand, laneBarOnSpans, True]] == 5 &&
      laneSpanMakespans[{2, 2, 2}, records, 2, 6, laneSpanAtCommand, laneBarOnSpans, True] === {}]];
requireTrue["revalidation order under the engine's slot: vector 19c unchanged, 7 at a budget of 2",
  Min[laneSpanMakespans[{2, 2, 2}, {1, 1, 1}, 2, 7, laneSpanAtCommand, laneBarOnSpans, True]] == 7];
requireTrue["revalidation order: a publication withheld after its revalidation ends its span where it leaves its hold",
  laneSpanGatingAdmits[{1, 0, 1}, {0, 0, 2}, {0, 2, 2}, laneBarOnSpans] &&
    !laneSpanGatingAdmits[{1, 0, 1}, {0, 0, 1}, {0, 2, 1}, laneBarOnSpans] &&
    !laneSpanGatingAdmits[{1, 0, 1}, {0, 0, 2}, {0, 100, 2}, laneBarOnSpans]];
(* What a revalidation of a package A may report in the folder of another
   package X, a relevant input of A (SPEC.md sections 28.3 and 28.6). The
   folder has paths 1 and 2, both folderOriginal at first. On one time line:
   A's build reads the folder (folderRead); X's trusted writers run one after
   another: its publication, which revalidates (folderCheckStep) and then
   runs its command (a script: only the folder at the revalidation and at
   the command's end are known) or, as folderLeaver, leaves without it; its
   version frame where X is in A's version group; and the restoration of its
   folder; and one foreign write, of a foreign content on either path or of
   the original content on path 1, a revert. The frame and the restoration
   register the paths and contents they will leave before they write. A
   check after the read must report a path exactly where it differs from the
   same run without the foreign writes that landed after the read, except a
   write that the command's window takes for the command's: one made while
   the command runs, or, once it runs, one made between its revalidation and
   its start (the blind spot section 28.6 states). A revert is placed only
   where no registration is open or will open for a restoration, which
   would take it for its own while open, as the text lets it. Rule
   folderSpec, the specification's: a path is expected to hold what the
   build read, or a content registered by a writer whose registration is
   still open; when a registered writer ends, the paths it wrote after the
   read are expected to hold what it registered, and on a path it wrote
   before the read its content is no longer admitted unless the build read
   it; a build that reads while a command runs reads the folder as that
   command's revalidation captured it, and the truth compares with that;
   from the command's start to
   its end, a path that differs from what the revalidation captured, and
   every path if the build read the folder after that revalidation, is the
   command's; when it ends, those paths are expected to hold what it left. A
   publication that leaves without its command opens no window. Two more
   commands: folderChurnCommand creates a file on path 2 and deletes it
   again twice, as a pack step does in its own folder, which fails no
   check, since captures keep a running command's folder as its
   revalidation read it and a path it changed is its own; and
   folderUncapturedCommand, whose folder cannot be captured at its end: its
   window then closes taking nothing, and the folder is compared as any
   other, the command's own writes and those its window took included, which
   the time lines' truth states for it. A further family has two foreign
   writes on path 1, the second of the frame's registered content or a
   revert, landing where no registration is open or will open. Kept as
   falsifications: folderCapture, the frame and restoration judged by
   captures around them; folderAtCommandStart, a running command's folder
   compared with its revalidation's capture alone, as if no build had read
   after that revalidation; folderSkipAfterCommand, the folder left out
   once a command ended; folderWindowFromCheck, the window open from the
   revalidation, so a check before the command starts misses a write made
   since; folderBaseAtCommandStart, the window compared with the folder at
   the command's start, which reports that write after the command although
   the command may have read it; folderLeaverWindowOpen and
   folderLeaverWindowToLeave, a publication that leaves without its command
   given a window that never closes or one that closes at the leave; and
   folderKeepOpenAtClose, a registration's close that keeps admitting what
   the path held before, which misses a later revert;
   folderCloseKeepsUnwritten, a close that keeps admitting the registered
   content on a path its writer wrote before the read, which misses a later
   foreign write of that content; folderReadLive, a build's read during a
   command taken from the working tree, which misjudges the folder after an
   uncaptured end; and folderUncapturedEndKeepsWindow, a window left open
   where the end was not captured, which takes every later change for the
   command's. *)
folderOriginal = "original";
folderForeign = "foreign";
folderNone = "none";
folderRead = "read";
folderCommand = "command";
folderLeaver = "leaver";
folderChurnCommand = "churnCommand";
folderUncapturedCommand = "uncapturedCommand";
folderFrame = "frame";
folderRestoration = "restoration";
folderCheckStep = "check";
folderStart = "start";
folderWriteStep = "write";
folderEnd = "end";
folderSpec = "spec";
folderCapture = "capture";
folderAtCommandStart = "atCommandStart";
folderSkipAfterCommand = "skipAfterCommand";
folderWindowFromCheck = "windowFromCheck";
folderBaseAtCommandStart = "baseAtCommandStart";
folderLeaverWindowOpen = "leaverWindowOpen";
folderLeaverWindowToLeave = "leaverWindowToLeave";
folderKeepOpenAtClose = "keepOpenAtClose";
folderUncapturedEndKeepsWindow = "uncapturedEndKeepsWindow";
folderReadLive = "readLive";
folderCloseKeepsUnwritten = "closeKeepsUnwritten";
folderWrites[kind_] := If[kind === folderCommand || kind === folderUncapturedCommand, {{1, "commandOutput"}},
  If[kind === folderChurnCommand, {{2, "tarball"}, {2, folderOriginal}, {2, "tarball"}, {2, folderOriginal}},
    If[kind === folderFrame, {{1, "versionEdit"}},
      If[kind === folderRestoration, {{1, folderOriginal}, {2, folderOriginal}}, {}]]]];
folderIsCommand[kind_] := kind === folderCommand || kind === folderChurnCommand || kind === folderUncapturedCommand;
folderIsPublication[kind_] := folderIsCommand[kind] || kind === folderLeaver;
folderWindows[kinds_] := Flatten[Table[
    Join[If[folderIsPublication[kinds[[writer]]], {{kinds[[writer]], folderCheckStep, writer}}, {}],
      If[kinds[[writer]] === folderLeaver, {}, {{kinds[[writer]], folderStart, writer}}],
      Table[{kinds[[writer]], folderWriteStep, writer, write[[1]], write[[2]]}, {write, folderWrites[kinds[[writer]]]}],
      {{kinds[[writer]], folderEnd, writer}}],
    {writer, Length[kinds]}], 1];
folderCheckRun[events_, rule_] := Module[
  {state = {folderOriginal, folderOriginal}, clean = {folderOriginal, folderOriginal}, read = folderNone,
    expected = {{}, {}}, registered = {folderNone, folderNone}, written = {}, checked = folderNone,
    checkedKind = folderNone, inCommand = False, gap = {}, strict = {folderOriginal, folderOriginal},
    window = False, base = folderNone, readAfter = False,
    skipAfter = False, captureStart = folderNone, results = {}, kind, paths, content, isKept},
  Do[
    If[event[[1]] === folderRead,
      read = If[inCommand && rule =!= folderReadLive, checked, state];
      clean = state;
      strict = If[inCommand, checked, state];
      gap = {};
      readAfter = checked =!= folderNone && rule =!= folderAtCommandStart;
      expected = Table[If[registered[[path]] =!= folderNone, {read[[path]], registered[[path]]}, {read[[path]]}],
        {path, 2}]];
    If[event[[1]] === folderForeign,
      state = Table[If[path == event[[2]], event[[3]], state[[path]]], {path, 2}];
      If[read === folderNone || inCommand,
        clean = Table[If[path == event[[2]], event[[3]], clean[[path]]], {path, 2}],
        If[folderIsCommand[checkedKind], gap = Append[gap, event[[2]]]]]];
    If[Length[event] >= 3 && event[[1]] =!= folderForeign,
      kind = event[[1]];
      paths = First /@ folderWrites[kind];
      content = If[paths === {}, folderNone, folderWrites[kind][[1, 2]]];
      If[event[[2]] === folderCheckStep,
        checked = state;
        checkedKind = kind;
        If[(folderIsCommand[kind] && rule === folderWindowFromCheck) || (kind === folderLeaver &&
            (rule === folderLeaverWindowOpen || rule === folderLeaverWindowToLeave)),
          window = True;
          base = state]];
      If[event[[2]] === folderStart && folderIsCommand[kind],
        inCommand = True;
        clean = Table[If[MemberQ[gap, path], state[[path]], clean[[path]]], {path, 2}];
        gap = {};
        window = True;
        base = If[rule === folderBaseAtCommandStart, state, checked]];
      If[event[[2]] === folderStart && !folderIsCommand[kind],
        captureStart = state;
        registered = Table[If[MemberQ[paths, path], content, registered[[path]]], {path, 2}];
        If[read =!= folderNone && rule =!= folderCapture,
          expected = Table[If[MemberQ[paths, path], Join[expected[[path]], {content}], expected[[path]]],
            {path, 2}]]];
      If[event[[2]] === folderWriteStep,
        state = Table[If[path == event[[4]], event[[5]], state[[path]]], {path, 2}];
        clean = Table[If[path == event[[4]], event[[5]], clean[[path]]], {path, 2}];
        If[read === folderNone || !folderIsCommand[kind],
          strict = Table[If[path == event[[4]], event[[5]], strict[[path]]], {path, 2}]];
        If[read =!= folderNone && !folderIsCommand[kind], written = Join[written, {{event[[3]], event[[4]]}}]]];
      If[event[[2]] === folderEnd && folderIsPublication[kind],
        isKept = (kind === folderLeaver && rule === folderLeaverWindowOpen) ||
          (kind === folderUncapturedCommand && rule === folderUncapturedEndKeepsWindow);
        If[kind === folderUncapturedCommand && read =!= folderNone, clean = strict];
        If[window && read =!= folderNone && !isKept && kind =!= folderUncapturedCommand,
          expected = Table[If[readAfter || state[[path]] =!= base[[path]], {state[[path]]}, expected[[path]]],
            {path, 2}]];
        If[!isKept,
          window = False;
          base = folderNone];
        checked = folderNone;
        checkedKind = folderNone;
        inCommand = False;
        gap = {};
        readAfter = False;
        If[rule === folderSkipAfterCommand && folderIsCommand[kind], skipAfter = True]];
      If[event[[2]] === folderEnd && !folderIsPublication[kind],
        registered = Table[If[MemberQ[paths, path], folderNone, registered[[path]]], {path, 2}];
        If[read =!= folderNone && rule =!= folderCapture,
          expected = Table[If[MemberQ[paths, path],
            If[MemberQ[written, {event[[3]], path}],
              If[rule === folderKeepOpenAtClose, Join[expected[[path]], {content}], {content}],
              If[rule === folderCloseKeepsUnwritten || read[[path]] === content, expected[[path]],
                Select[expected[[path]], # =!= content &]]],
            expected[[path]]],
            {path, 2}]];
        If[read =!= folderNone && rule === folderCapture,
          expected = Table[If[state[[path]] =!= captureStart[[path]], {state[[path]]}, expected[[path]]],
            {path, 2}]]]];
    If[read =!= folderNone,
      results = Append[results, {
        Select[{1, 2}, Function[path, !skipAfter &&
          If[window,
            If[rule === folderAtCommandStart, !MemberQ[expected[[path]], base[[path]]],
              !(readAfter || state[[path]] =!= base[[path]]) && !MemberQ[expected[[path]], state[[path]]]],
            !MemberQ[expected[[path]], state[[path]]]]]],
        Select[{1, 2}, state[[#]] =!= clean[[#]] &]}]],
    {event, events}];
  results];
folderCheckExact[events_, rule_] := AllTrue[folderCheckRun[events, rule], #[[1]] === #[[2]] &];
(* Whether a registration is open at a position of a time line, or a
   restoration's opens after it. *)
folderIsRegistrationDue[events_, position_] :=
  Length[Select[Take[events, position], Function[event, Length[event] >= 3 && event[[2]] === folderStart &&
      (event[[1]] === folderFrame || event[[1]] === folderRestoration)]]] >
    Length[Select[Take[events, position], Function[event, Length[event] >= 3 && event[[2]] === folderEnd &&
      (event[[1]] === folderFrame || event[[1]] === folderRestoration)]]] ||
  AnyTrue[Drop[events, position], Function[event, Length[event] >= 3 && event[[1]] === folderRestoration &&
    event[[2]] === folderStart]];
folderForeignWrites = {{1, folderForeign}, {2, folderForeign}, {1, folderOriginal}};
folderSecondWrites = {{1, "versionEdit"}, {1, folderOriginal}};
(* Every placement of the read and of one foreign write around every
   sequence of the writers that keeps their order, with a check at every
   moment after the read: 3099 time lines (878 more with two foreign
   writes, below), 1130 of them with a publication
   that runs its command or with none, 525 with one that leaves without it,
   944 with the command that creates and deletes a file and 500 with the
   one whose end is not captured. *)
folderTimelinesOf[kindsList_] := Flatten[Table[
    Module[{base = folderWindows[kinds], withRead},
      Table[
        withRead = Join[Take[base, readAt], {{folderRead}}, Drop[base, readAt]];
        Join[{withRead}, Flatten[Table[
          If[foreignWrite[[2]] === folderOriginal && folderIsRegistrationDue[withRead, foreignAt], {},
            {Join[Take[withRead, foreignAt], {Join[{folderForeign}, foreignWrite]}, Drop[withRead, foreignAt]]}],
          {foreignWrite, folderForeignWrites}, {foreignAt, 0, Length[withRead]}], 2]],
        {readAt, 0, Length[base]}]],
    {kinds, kindsList}], 2];
(* A foreign write of a foreign content on path 1 placed anywhere, then a
   second foreign write on path 1, of the frame's registered content or of
   the original one, placed after it where no registration is open or will
   open: 878 time lines. *)
folderSecondTimelinesOf[kindsList_] := Flatten[Table[
    Module[{base = folderWindows[kinds], withRead, first},
      Table[
        withRead = Join[Take[base, readAt], {{folderRead}}, Drop[base, readAt]];
        Table[
          first = Join[Take[withRead, firstAt], {{folderForeign, 1, folderForeign}}, Drop[withRead, firstAt]];
          Table[
            If[folderIsRegistrationDue[first, secondAt] || AnyTrue[Drop[first, secondAt],
                Function[event, Length[event] >= 3 && event[[1]] === folderFrame && event[[2]] === folderStart]], {},
              {Join[Take[first, secondAt], {Join[{folderForeign}, secondWrite]}, Drop[first, secondAt]]}],
            {secondWrite, folderSecondWrites}, {secondAt, firstAt + 1, Length[first]}],
          {firstAt, 0, Length[withRead]}],
        {readAt, 0, Length[base]}]],
    {kinds, kindsList}], 5];
(* Check the exact ordered partition before traversing it. Only a completed
   batch of passing timelines returns True to checkFiniteParts. *)
folderTimelineBatchSize = 64;
folderTimelineCounterexampleTag = "folderTimelineCounterexample";
folderTimelinePart[part_] := Module[{checkedCount = 0}, Catch[
  If[!ListQ[part] || part === {} || Length[part] > folderTimelineBatchSize,
    Throw["invalid folder timeline batch", folderTimelineCounterexampleTag]];
  Do[
    If[!ListQ[timeline] || timeline === {} || !TrueQ[folderCheckExact[timeline, folderSpec]],
      Throw[{"timeline", checkedCount + 1, timeline}, folderTimelineCounterexampleTag]];
    checkedCount++,
    {timeline, part}];
  If[checkedCount === Length[part], True, {"checked timeline count", checkedCount}],
  folderTimelineCounterexampleTag]];
SetAttributes[checkFolderTimelines, HoldFirst];
checkFolderTimelines[enumeration_, expectedCount_] := Block[{folderCases, folderParts, folderBuildResult},
  folderBuildResult = CheckAbort[Check[TimeConstrained[
    (folderCases = enumeration;
     If[!ListQ[folderCases] || Length[folderCases] =!= expectedCount,
       {"folder timeline count", Length[folderCases]},
       folderParts = finiteBatches[folderCases, folderTimelineBatchSize];
       If[ListQ[folderParts] && Flatten[folderParts, 1] === folderCases,
         True, "incomplete or out-of-order folder timeline partition"]]),
    mathicsTimeoutSeconds, $TimedOut], $Failed], $Aborted];
  If[folderBuildResult === True, checkFiniteParts[folderParts, folderTimelinePart], folderBuildResult]];

folderTimelineResult = checkFolderTimelines[folderTimelinesOf[{{}, {folderCommand}, {folderFrame}, {folderRestoration},
  {folderFrame, folderCommand}, {folderFrame, folderRestoration}, {folderCommand, folderRestoration},
  {folderFrame, folderCommand, folderRestoration}}], 1130];
requireTrue["trusted folder writers: a revalidation reports exactly the foreign writes that persist, from what the frame and the restoration register and around each command",
  folderTimelineResult];
folderLeaverResult = checkFolderTimelines[folderTimelinesOf[{{folderLeaver}, {folderFrame, folderLeaver},
  {folderLeaver, folderRestoration}, {folderFrame, folderLeaver, folderRestoration}}], 525];
requireTrue["trusted folder writers: a publication that leaves without its command opens no window",
  folderLeaverResult];
folderChurnResult = checkFolderTimelines[folderTimelinesOf[{{folderChurnCommand}, {folderFrame, folderChurnCommand},
  {folderChurnCommand, folderRestoration}}], 944];
requireTrue["trusted folder writers: a command that creates and deletes a file in its folder fails no check",
  folderChurnResult];
folderUncapturedResult = checkFolderTimelines[folderTimelinesOf[{{folderUncapturedCommand}, {folderFrame, folderUncapturedCommand},
  {folderUncapturedCommand, folderRestoration}}], 500];
requireTrue["trusted folder writers: a command whose end is not captured leaves its folder compared as any other",
  folderUncapturedResult];
folderSecondResult = checkFolderTimelines[folderSecondTimelinesOf[{{folderFrame}, {folderRestoration}, {folderFrame, folderCommand},
  {folderFrame, folderRestoration}}], 878];
requireTrue["trusted folder writers: a registration's close keeps the registered content only where its writer wrote after the read, so a second foreign write is reported",
  folderSecondResult];
requireTrue["trusted folder writers: captures around a frame, a command's folder compared with its revalidation alone or left out after it, a window open from the revalidation or compared with the command's start, a window for a publication without its command or left open after an uncaptured end, a close that keeps the open set or the registered content of a path written before the read, and a build's read during a command taken live misreport",
  !folderCheckExact[{{folderRead}, {folderFrame, folderStart, 1}, {folderFrame, folderWriteStep, 1, 1, "versionEdit"},
      {folderForeign, 2, folderForeign}, {folderFrame, folderEnd, 1}}, folderCapture] &&
    !folderCheckExact[{{folderRead}, {folderFrame, folderStart, 1}, {folderFrame, folderWriteStep, 1, 1, "versionEdit"},
      {folderFrame, folderEnd, 1}}, folderCapture] &&
    !folderCheckExact[{{folderCommand, folderCheckStep, 1}, {folderForeign, 2, folderForeign}, {folderRead},
      {folderCommand, folderStart, 1}, {folderCommand, folderWriteStep, 1, 1, "commandOutput"},
      {folderCommand, folderEnd, 1}}, folderAtCommandStart] &&
    !folderCheckExact[{{folderRead}, {folderCommand, folderCheckStep, 1}, {folderCommand, folderStart, 1},
      {folderCommand, folderWriteStep, 1, 1, "commandOutput"}, {folderCommand, folderEnd, 1},
      {folderForeign, 2, folderForeign}}, folderSkipAfterCommand] &&
    !folderCheckExact[{{folderRead}, {folderCommand, folderCheckStep, 1}, {folderForeign, 2, folderForeign},
      {folderCommand, folderStart, 1}, {folderCommand, folderWriteStep, 1, 1, "commandOutput"},
      {folderCommand, folderEnd, 1}}, folderWindowFromCheck] &&
    !folderCheckExact[{{folderRead}, {folderCommand, folderCheckStep, 1}, {folderForeign, 2, folderForeign},
      {folderCommand, folderStart, 1}, {folderCommand, folderWriteStep, 1, 1, "commandOutput"},
      {folderCommand, folderEnd, 1}}, folderBaseAtCommandStart] &&
    !folderCheckExact[{{folderRead}, {folderLeaver, folderCheckStep, 1}, {folderLeaver, folderEnd, 1},
      {folderForeign, 2, folderForeign}}, folderLeaverWindowOpen] &&
    !folderCheckExact[{{folderRead}, {folderLeaver, folderCheckStep, 1}, {folderForeign, 2, folderForeign},
      {folderLeaver, folderEnd, 1}}, folderLeaverWindowToLeave] &&
    !folderCheckExact[{{folderRead}, {folderFrame, folderStart, 1}, {folderFrame, folderWriteStep, 1, 1, "versionEdit"},
      {folderFrame, folderEnd, 1}, {folderForeign, 1, folderOriginal}}, folderKeepOpenAtClose] &&
    !folderCheckExact[{{folderRead}, {folderUncapturedCommand, folderCheckStep, 1},
      {folderUncapturedCommand, folderStart, 1}, {folderUncapturedCommand, folderWriteStep, 1, 1, "commandOutput"},
      {folderUncapturedCommand, folderEnd, 1}, {folderForeign, 2, folderForeign}}, folderUncapturedEndKeepsWindow] &&
    !folderCheckExact[{{folderUncapturedCommand, folderCheckStep, 1}, {folderUncapturedCommand, folderStart, 1},
      {folderUncapturedCommand, folderWriteStep, 1, 1, "commandOutput"}, {folderRead},
      {folderUncapturedCommand, folderEnd, 1}}, folderReadLive] &&
    !folderCheckExact[{{folderFrame, folderStart, 1}, {folderFrame, folderWriteStep, 1, 1, "versionEdit"},
      {folderForeign, 1, folderForeign}, {folderRead}, {folderFrame, folderEnd, 1},
      {folderForeign, 1, "versionEdit"}}, folderCloseKeepsUnwritten] &&
    folderCheckExact[{{folderRead}, {folderFrame, folderStart, 1}, {folderFrame, folderWriteStep, 1, 1, "versionEdit"},
      {folderForeign, 2, folderForeign}, {folderFrame, folderEnd, 1}}, folderSpec]];
(* Four changes to folderCheckRun pass every check above (checker C's
   Z14): a leaver's end that keeps checked, a capture during a captured
   command read live, a close that falls back to the read content alone,
   and a close that counts a path written after the read by any registered
   writer. Each gives folderSpec's report only for a folder held by one
   package whose registered writers (its version frame and the restoration
   after its failure) and command run one after another, as the families
   here do: no window of that folder opens after its publication left
   (section 19.3: a failed or blocked package is not attempted again), so a
   leaver's checked is never read again; no registered write of that
   package lands while its own command runs, so a captured command's read
   is compared with nothing that a live read would change; and no writer
   closes while another registration of the same path is open or after
   another writer wrote the path since the read. That is an argument, and
   an independent port (checker B) found no difference on every such
   sequence it tried; it is not a proof. A folder that packages share
   (section 28.6: they hold it together) is not modelled for any of the
   four: there a later command or a second registration of a path can be
   another package's, and each change then differs from folderSpec (the
   leaver's change takes a foreign write for a later command's, the live
   read differs where a frame write lands during a command, and the two
   close changes differ with one registration and one command end inside
   it), and folderSpec itself is not pinned against the text there. *)
(* A package nested in another's folder (SPEC.md section 28.6, vector
   19h). The folder blocks above have one package folder; here host's
   folder holds path 1, its own, and the folder of inner, which holds path
   2. host runs its publication: revalidation, command start, the
   command's write of path 1, end. inner runs its version frame, whose
   native step registers its manifest on path 2 and writes it, then ends.
   One capture reads both folders anywhere, for inner's build or for a
   package whose relevant inputs are both folders, which then checks after
   every later event; one foreign write of path 2 may land after it. Rule
   nestedSpec, the folder each package holds: a capture during host's
   command keeps path 1 alone as host's revalidation read it, and host's
   window takes path 1 alone. The truth: a capture serves path 1 from
   host's keep while its command runs and path 2 from the working tree, so
   inner is built from its version edit; a check reports path 2 exactly
   where it differs from the same run without the foreign write, and never
   path 1, which only host's command writes. Falsifications:
   nestedWholeFolder keeps and takes host's whole folder, path 2 included,
   as the engine did before F4-KEEP-1; nestedWholeKeep keeps it whole and
   takes path 1 alone; nestedWholeTake keeps path 1 alone and takes the
   whole folder; nestedKeepNothing keeps nothing, so a capture reads host's
   own path live while its command runs. *)
nestedOriginal = "original";
nestedNone = "none";
nestedForeign = "foreign";
nestedVersionEdit = "versionEdit";
nestedCommandOutput = "commandOutput";
nestedHost = "host";
nestedFrame = "frame";
nestedRead = "read";
nestedCheckStep = "check";
nestedStart = "start";
nestedWriteStep = "write";
nestedEnd = "end";
nestedSpec = {{1}, {1}};
nestedWholeFolder = {{1, 2}, {1, 2}};
nestedWholeKeep = {{1, 2}, {1}};
nestedWholeTake = {{1}, {1, 2}};
nestedKeepNothing = {{}, {1}};
nestedHostSteps = {{nestedHost, nestedCheckStep}, {nestedHost, nestedStart}, {nestedHost, nestedWriteStep},
  {nestedHost, nestedEnd}};
nestedInnerSteps = {{nestedFrame, nestedWriteStep}, {nestedFrame, nestedEnd}};
(* A time line yields, per capture, {served, true} and, per check,
   {reported, true}. *)
nestedRun[events_, {kept_, taken_}] := Module[
  {nestedState = {nestedOriginal, nestedOriginal}, nestedClean = {nestedOriginal, nestedOriginal},
    nestedChecked = nestedNone, nestedRunning = False, nestedReadContent = nestedNone, nestedReadAfter = False,
    nestedExpected = {{}, {}}, nestedRegistered = nestedNone, nestedFrameWritten = False, nestedCaptures = {},
    nestedChecks = {}},
  Do[
    Which[
      event === {nestedHost, nestedCheckStep}, nestedChecked = nestedState,
      event === {nestedHost, nestedStart}, nestedRunning = True,
      event === {nestedHost, nestedWriteStep},
        nestedState = {nestedCommandOutput, nestedState[[2]]};
        nestedClean = {nestedCommandOutput, nestedClean[[2]]},
      event === {nestedHost, nestedEnd},
        If[nestedReadContent =!= nestedNone,
          nestedExpected = Table[If[MemberQ[taken, path] &&
              (nestedReadAfter || nestedState[[path]] =!= nestedChecked[[path]]),
            {nestedState[[path]]}, nestedExpected[[path]]], {path, 2}]];
        nestedRunning = False; nestedChecked = nestedNone; nestedReadAfter = False,
      event === {nestedFrame, nestedWriteStep},
        nestedRegistered = nestedVersionEdit;
        nestedState = {nestedState[[1]], nestedVersionEdit};
        nestedClean = {nestedClean[[1]], nestedVersionEdit};
        If[nestedReadContent =!= nestedNone,
          nestedExpected = {nestedExpected[[1]], Append[nestedExpected[[2]], nestedVersionEdit]};
          nestedFrameWritten = True],
      event === {nestedFrame, nestedEnd},
        nestedRegistered = nestedNone;
        If[nestedReadContent =!= nestedNone,
          nestedExpected = {nestedExpected[[1]], If[nestedFrameWritten, {nestedVersionEdit},
            If[nestedReadContent[[2]] === nestedVersionEdit, nestedExpected[[2]],
              DeleteCases[nestedExpected[[2]], nestedVersionEdit]]]}],
      event === {nestedForeign},
        nestedState = {nestedState[[1]], nestedForeign};
        If[nestedReadContent === nestedNone, nestedClean = {nestedClean[[1]], nestedForeign}],
      event === {nestedRead},
        nestedReadContent = Table[If[nestedRunning && MemberQ[kept, path], nestedChecked[[path]],
          nestedState[[path]]], {path, 2}];
        nestedCaptures = Append[nestedCaptures, {nestedReadContent,
          Table[If[nestedRunning && path == 1, nestedChecked[[path]], nestedState[[path]]], {path, 2}]}];
        nestedReadAfter = nestedChecked =!= nestedNone;
        nestedExpected = Table[If[path == 2 && nestedRegistered =!= nestedNone,
          {nestedReadContent[[path]], nestedRegistered}, {nestedReadContent[[path]]}], {path, 2}]];
    If[nestedReadContent =!= nestedNone,
      nestedChecks = Append[nestedChecks, {
        Select[{1, 2}, Function[path,
          If[nestedRunning && MemberQ[taken, path],
            !(nestedReadAfter || nestedState[[path]] =!= nestedChecked[[path]]) &&
              !MemberQ[nestedExpected[[path]], nestedState[[path]]],
            !MemberQ[nestedExpected[[path]], nestedState[[path]]]]]],
        Select[{1, 2}, nestedState[[#]] =!= nestedClean[[#]] &]}]],
    {event, events}];
  {nestedCaptures, nestedChecks}];
nestedAgree[outcome_] := AllTrue[Join[outcome[[1]], outcome[[2]]], #[[1]] === #[[2]] &];
nestedExact[events_, rule_] := nestedAgree[nestedRun[events, rule]];
(* Every interleaving of host's four steps with the frame's two (15),
   the capture placed anywhere (7), and no foreign write or one placed
   anywhere after the capture: 525 time lines. *)
nestedBase[hostAt_] := Table[If[MemberQ[hostAt, position],
    nestedHostSteps[[Count[hostAt, k_ /; k <= position]]],
    nestedInnerSteps[[position - Count[hostAt, k_ /; k <= position]]]], {position, 6}];
nestedWithRead[base_] := Table[Insert[base, {nestedRead}, readAt], {readAt, 1, Length[base] + 1}];
nestedWithForeign[withRead_] := Join[{withRead}, Table[Insert[withRead, {nestedForeign}, foreignAt],
  {foreignAt, First[FirstPosition[withRead, {nestedRead}]] + 1, Length[withRead] + 1}]];
nestedTimelines = Flatten[Map[nestedWithForeign,
  Flatten[Map[nestedWithRead, Map[nestedBase, Subsets[Range[6], {4}]]], 1]], 1];
requireTrue["a package nested in another's folder: captures serve the host's own path from its keep and the nested folder from the working tree, and a check takes no path of the nested folder for the host's command",
  Length[nestedTimelines] == 525 && AllTrue[nestedTimelines, nestedExact[#, nestedSpec] &]];
requireTrue["a package nested in another's folder: the host's whole folder kept and taken, kept alone or taken alone, or the host's own path read live during its command, misreport",
  !AllTrue[nestedTimelines, nestedExact[#, nestedWholeFolder] &] &&
    !AllTrue[nestedTimelines, nestedExact[#, nestedWholeKeep] &] &&
    !AllTrue[nestedTimelines, nestedExact[#, nestedWholeTake] &] &&
    !AllTrue[nestedTimelines, nestedExact[#, nestedKeepNothing] &]];
(* SPEC.md section 11.4: a breaking change arriving mid prerelease train
   moves the whole train. A version is {core, channel, counter}, a stable
   one on prereleaseStable with counter 0; bumps are ranked none < patch <
   minor < major, and a stable baseline S has a major of at least 1, so no
   major-zero remapping applies. The rule, prereleaseSpec: the target is
   applyBump(S, E), E the window's effective bump; the next version takes
   the baseline's counter plus one where the baseline is a prerelease on
   the target channel whose core is that target, and counter 0 otherwise;
   on the stable channel it is the target. The checks: the six rows of the
   section's table; for every S, a train on rc at applyBump(S, E1).N for E1
   a patch or a minor and N up to 3, a breaking unit arriving moves it to
   (S major + 1).0.0-rc.0, which ranks above the baseline, while a run that
   brings nothing that moves the target continues at counter N + 1, as
   does a train already on that major when another breaking unit lands; and in
   a shared-version group with a fixed counter and channel on that train
   (section 13.9a), where the moving major engages the group, a breaking
   unit of one member moves every member to that version, the members with
   no bump of their own included. Kept as falsifications:
   prereleaseTargetFromBaseline, the target taken from the baseline's core,
   which moves a train again on every run that brings a minor (a breaking
   unit reaches the same next major either way);
   prereleaseCounterContinues,
   the counter carried over to the moved target; prereleaseTrainKeepsTarget,
   a train holding its core while on its channel, which misses the break;
   prereleaseMemberAlone, each member versioned from its own window, which
   leaves the other members on the old train; prereleaseMajorOnly, a train
   that moves only on a breaking unit, which keeps a patch train in place
   when a minor arrives; prereleaseGraduateCore, a graduation that publishes
   the train's core although a breaking unit moved the target; and
   prereleaseGroupFirst, a group taking its first member's bump. The
   generated tuples also add a minor to every patch train and put the
   breaking member last as well as first. *)
prereleaseNone = 0;
prereleasePatch = 1;
prereleaseMinor = 2;
prereleaseMajor = 3;
prereleaseStable = "stable";
prereleaseBeta = "beta";
prereleaseRc = "rc";
prereleaseSpec = "spec";
prereleaseTargetFromBaseline = "targetFromBaseline";
prereleaseCounterContinues = "counterContinues";
prereleaseTrainKeepsTarget = "trainKeepsTarget";
prereleaseMemberAlone = "memberAlone";
prereleaseMajorOnly = "majorOnly";
prereleaseGraduateCore = "graduateCore";
prereleaseGroupFirst = "groupFirst";
prereleaseApplyBump[core_, bump_] := Which[bump === prereleaseMajor, {core[[1]] + 1, 0, 0},
  bump === prereleaseMinor, {core[[1]], core[[2]] + 1, 0},
  bump === prereleasePatch, {core[[1]], core[[2]], core[[3]] + 1}, True, core];
prereleaseNext[stable_, baseline_, channel_, bump_, rule_] := Module[{target},
  target = Which[rule === prereleaseTargetFromBaseline, prereleaseApplyBump[baseline[[1]], bump],
    rule === prereleaseTrainKeepsTarget && baseline[[2]] === channel, baseline[[1]],
    rule === prereleaseMajorOnly && baseline[[2]] === channel && bump =!= prereleaseMajor, baseline[[1]],
    rule === prereleaseGraduateCore && channel === prereleaseStable && baseline[[2]] =!= prereleaseStable,
    baseline[[1]],
    True, prereleaseApplyBump[stable, bump]];
  Which[channel === prereleaseStable, {target, prereleaseStable, 0},
    baseline[[2]] === channel && (baseline[[1]] === target || rule === prereleaseCounterContinues),
    {target, channel, baseline[[3]] + 1},
    True, {target, channel, 0}]];
(* Precedence within one channel and the stable line, the ranges below
   being small: a stable version ranks above every prerelease of its core. *)
prereleaseRank[version_] := version[[1, 1]] 10^6 + version[[1, 2]] 10^4 + version[[1, 3]] 10^2 +
  If[version[[2]] === prereleaseStable, 99, version[[3]]];
(* A group engaged by its moving prefix is versioned as one package from
   the members' highest bump; prereleaseMemberAlone versions each member
   from its own. *)
prereleaseGroupNext[stable_, baseline_, channel_, bumps_, rule_] :=
  Which[rule === prereleaseMemberAlone,
    Table[prereleaseNext[stable, baseline, channel, bump, prereleaseSpec], {bump, bumps}],
    rule === prereleaseGroupFirst, Table[prereleaseNext[stable, baseline, channel, First[bumps], rule], {bump, bumps}],
    True, Table[prereleaseNext[stable, baseline, channel, Max[bumps], rule], {bump, bumps}]];
prereleaseStables = {{1, 0, 0}, {1, 2, 3}, {3, 4, 5}};
prereleaseTrainHolds[rule_] := Module[{s = {1, 2, 3}},
  prereleaseNext[s, {s, prereleaseStable, 0}, prereleaseBeta, prereleaseMinor, rule] === {{1, 3, 0}, prereleaseBeta, 0} &&
    prereleaseNext[s, {{1, 3, 0}, prereleaseBeta, 0}, prereleaseBeta, prereleaseMinor, rule] ===
      {{1, 3, 0}, prereleaseBeta, 1} &&
    prereleaseNext[s, {{1, 3, 0}, prereleaseBeta, 1}, prereleaseBeta, Max[prereleaseMinor, prereleasePatch], rule] ===
      {{1, 3, 0}, prereleaseBeta, 2} &&
    prereleaseNext[s, {{1, 3, 0}, prereleaseBeta, 2}, prereleaseBeta, prereleaseMajor, rule] ===
      {{2, 0, 0}, prereleaseBeta, 0} &&
    prereleaseNext[s, {{1, 3, 0}, prereleaseBeta, 2}, prereleaseRc, prereleaseMinor, rule] === {{1, 3, 0}, prereleaseRc, 0} &&
    prereleaseNext[s, {{1, 3, 0}, prereleaseRc, 1}, prereleaseStable, prereleaseMinor, rule] ===
      {{1, 3, 0}, prereleaseStable, 0} &&
    prereleaseNext[s, {{1, 3, 0}, prereleaseRc, 1}, prereleaseStable, prereleaseMajor, rule] ===
      {{2, 0, 0}, prereleaseStable, 0} &&
    AllTrue[Flatten[Table[
      Module[{baseline = {prereleaseApplyBump[stable, first], prereleaseRc, counter},
          moved = {{stable[[1]] + 1, 0, 0}, prereleaseRc, 0}, next},
        next = prereleaseNext[stable, baseline, prereleaseRc, Max[first, prereleaseMajor], rule];
        {next === moved && prereleaseRank[next] > prereleaseRank[baseline],
          prereleaseNext[stable, baseline, prereleaseRc, first, rule] === {baseline[[1]], prereleaseRc, counter + 1},
          AllTrue[prereleaseGroupNext[stable, baseline, prereleaseRc, Join[{prereleaseMajor}, riders], rule],
            # === moved &],
          AllTrue[prereleaseGroupNext[stable, baseline, prereleaseRc, Append[riders, prereleaseMajor], rule],
            # === moved &],
          prereleaseNext[stable, baseline, prereleaseRc, Max[first, prereleaseMinor], rule] ===
            If[first === prereleasePatch, {prereleaseApplyBump[stable, prereleaseMinor], prereleaseRc, 0},
              {baseline[[1]], prereleaseRc, counter + 1}],
          prereleaseNext[stable, {moved[[1]], prereleaseRc, counter}, prereleaseRc, prereleaseMajor, rule] ===
            {moved[[1]], prereleaseRc, counter + 1}}],
      {stable, prereleaseStables}, {first, {prereleasePatch, prereleaseMinor}}, {counter, 0, 3},
      {riders, {{prereleaseNone}, {first}, {prereleaseNone, first}}}]], TrueQ]];
requireTrue["prerelease trains: the table of section 11.4 holds, and a breaking change arriving mid-train moves the whole train, every member of an engaged group included, to the next major with its counter reset",
  prereleaseTrainHolds[prereleaseSpec]];
requireTrue["prerelease trains: a target taken from the baseline, a counter carried over, a train holding its core, members versioned alone, a train moving only on a major, a graduation publishing the train's core and a group taking its first member's bump each break the check",
  !prereleaseTrainHolds[prereleaseTargetFromBaseline] && !prereleaseTrainHolds[prereleaseCounterContinues] &&
    !prereleaseTrainHolds[prereleaseTrainKeepsTarget] && !prereleaseTrainHolds[prereleaseMemberAlone] &&
    !prereleaseTrainHolds[prereleaseMajorOnly] && !prereleaseTrainHolds[prereleaseGraduateCore] &&
    !prereleaseTrainHolds[prereleaseGroupFirst]];
(* SPEC.md sections 10.3, 10.5 and 13.4a: a cancel against a prerelease
   train. A history of one package from its stable baseline S is a list of
   {prereleaseUnit, bump}, {prereleaseCancel}, which discards every earlier
   unit, and {prereleaseTag}, a prerelease cut there on rc. Rule
   prereleaseSpec: a unit counts unless a cancel follows it with no tag
   between the two, since a tag cut before the cancel published it (section
   10.5) and one cut after was computed without it. Falsification
   prereleaseCancelLapses, the literal reading of discharged(P, C) = C not
   in Wfresh(P): a unit the latest tag contains counts whatever cancelled it
   first. The checks: the rule equals an independent replay, in which a tag
   releases every pending unit and a cancel discards every pending one,
   over every history of up to five events (which tells any earlier tag,
   the first tag or a tag before the last cancel apart from the right one);
   cutting a prerelease never changes which units count; a unit cancelled
   before rc.0 was cut leaves the next run at rc.1 (#52a); a unit cut into
   rc.0 before a cancel still counts (#52); and a breaking unit after the
   tag moves the train. Some histories cut a tag with nothing counted,
   which no run does; they change no answer. Then section 13.4a's source
   side, with {prereleaseStableRelease}, a stable release cut there: a unit
   is the package's contribution unless a cancel follows it with no release,
   stable or prerelease, between the two; prereleaseStableRevives, the
   earlier first half of discharged (released past C counts as released),
   makes a cancelled unit a contribution again after the next stable
   release. Cutting any release never changes which units are
   contributions (vector 44b, #134). *)
prereleaseUnit = "unit";
prereleaseCancel = "cancel";
prereleaseTag = "tag";
prereleaseStableRelease = "stableRelease";
prereleaseCancelLapses = "cancelLapses";
prereleaseStableRevives = "stableRevives";
prereleaseCounts[history_, index_, rule_] := Module[
  {cancels = Select[Range[index + 1, Length[history]], history[[#, 1]] === prereleaseCancel &],
    tags = Select[Range[Length[history]], history[[#, 1]] === prereleaseTag &]},
  Which[cancels === {}, True,
    rule === prereleaseCancelLapses, tags =!= {} && index < Max[tags],
    True, AnyTrue[tags, index < # < Min[cancels] &]]];
prereleaseCounted[history_, rule_] := Max[Join[{prereleaseNone},
  Table[If[history[[index, 1]] === prereleaseUnit && prereleaseCounts[history, index, rule], history[[index, 2]],
    prereleaseNone], {index, Length[history]}]]];
prereleaseReplayCounted[history_] := Module[{units = {}},
  Do[Which[event[[1]] === prereleaseUnit, AppendTo[units, {event[[2]], prereleaseUnit}],
      event[[1]] === prereleaseTag,
      units = Table[If[unit[[2]] === prereleaseUnit, {unit[[1]], prereleaseTag}, unit], {unit, units}],
      True, units = Table[If[unit[[2]] === prereleaseUnit, {unit[[1]], prereleaseCancel}, unit], {unit, units}]],
    {event, history}];
  Max[Join[{prereleaseNone}, First /@ Select[units, #[[2]] =!= prereleaseCancel &]]]];
prereleaseHistoryNext[stable_, history_, rule_] := Module[{baseline = {stable, prereleaseStable, 0}},
  Do[If[history[[index, 1]] === prereleaseTag,
      baseline = prereleaseNext[stable, baseline, prereleaseRc, prereleaseCounted[Take[history, index], rule],
        prereleaseSpec]],
    {index, Length[history]}];
  prereleaseNext[stable, baseline, prereleaseRc, prereleaseCounted[history, rule], prereleaseSpec]];
prereleaseHistoriesUpTo[length_] := Flatten[Table[Tuples[{{prereleaseUnit, prereleasePatch},
    {prereleaseUnit, prereleaseMinor}, {prereleaseUnit, prereleaseMajor}, {prereleaseCancel}, {prereleaseTag}}, n],
  {n, 0, length}], 1];
prereleaseHistories = prereleaseHistoriesUpTo[4];
prereleaseCancelHolds[rule_] := Module[{s = {1, 2, 3}},
  AllTrue[prereleaseHistoriesUpTo[5], prereleaseCounted[#, rule] === prereleaseReplayCounted[#] &] &&
    AllTrue[prereleaseHistories,
      prereleaseCounted[Append[#, {prereleaseTag}], rule] === prereleaseCounted[#, rule] &] &&
    prereleaseHistoryNext[s, {{prereleaseUnit, prereleaseMajor}, {prereleaseCancel},
      {prereleaseUnit, prereleaseMinor}, {prereleaseTag}, {prereleaseUnit, prereleasePatch}}, rule] ===
      {{1, 3, 0}, prereleaseRc, 1} &&
    prereleaseHistoryNext[s, {{prereleaseUnit, prereleaseMajor}, {prereleaseTag}, {prereleaseCancel},
      {prereleaseUnit, prereleasePatch}}, rule] === {{2, 0, 0}, prereleaseRc, 1} &&
    prereleaseHistoryNext[s, {{prereleaseUnit, prereleaseMajor}, {prereleaseCancel},
      {prereleaseUnit, prereleaseMinor}, {prereleaseTag}, {prereleaseUnit, prereleaseMajor}}, rule] ===
      {{2, 0, 0}, prereleaseRc, 0}];
requireTrue["prerelease trains and cancel: the rule equals a replay of releases and cancels, cutting a prerelease never revives a cancelled unit, a unit a prerelease published survives a later cancel, and a breaking unit after the tag still moves the train",
  prereleaseCancelHolds[prereleaseSpec]];
requireTrue["prerelease trains and cancel: a cancel that lapses once a later tag contains its unit breaks the check",
  !prereleaseCancelHolds[prereleaseCancelLapses]];
prereleaseIsContribution[history_, index_, rule_] := Module[
  {cancels = Select[Range[index + 1, Length[history]], history[[#, 1]] === prereleaseCancel &],
    releases = Select[Range[index + 1, Length[history]],
      MemberQ[{prereleaseTag, prereleaseStableRelease}, history[[#, 1]]] &]},
  Which[cancels === {}, True,
    rule === prereleaseStableRevives && AnyTrue[releases, history[[#, 1]] === prereleaseStableRelease &], True,
    rule === prereleaseOnlyStableKeeps,
    AnyTrue[releases, # < Min[cancels] && history[[#, 1]] === prereleaseStableRelease &],
    rule === prereleaseSecondCancelRevives, AnyTrue[releases, # < Max[cancels] &],
    True, AnyTrue[releases, # < Min[cancels] &]]];
prereleaseContributions[history_, rule_] := Table[If[history[[index, 1]] === prereleaseUnit,
  prereleaseIsContribution[history, index, rule], prereleaseNone], {index, Length[history]}];
prereleaseOnlyStableKeeps = "onlyStableKeeps";
prereleaseSecondCancelRevives = "secondCancelRevives";
prereleaseReplayContributions[history_] := Module[{units = {}},
  Do[Which[event[[1]] === prereleaseUnit, AppendTo[units, prereleaseUnit],
      MemberQ[{prereleaseTag, prereleaseStableRelease}, event[[1]]],
      units = Table[If[unit === prereleaseUnit, prereleaseTag, unit], {unit, units}],
      True, units = Table[If[unit === prereleaseUnit, prereleaseCancel, unit], {unit, units}]],
    {event, history}];
  (# =!= prereleaseCancel) & /@ units];
prereleaseSourceHistories = Flatten[Table[Tuples[{{prereleaseUnit, prereleaseMajor}, {prereleaseCancel},
    {prereleaseTag}, {prereleaseStableRelease}}, n], {n, 0, 4}], 1];
prereleaseSourceHolds[rule_] := AllTrue[prereleaseSourceHistories, Function[history,
    Select[prereleaseContributions[history, rule], # =!= prereleaseNone &] ===
      prereleaseReplayContributions[history]]] && AllTrue[Flatten[Table[Tuples[{{prereleaseUnit, prereleaseMajor}, {prereleaseCancel},
    {prereleaseTag}, {prereleaseStableRelease}}, n], {n, 0, 4}], 1],
  Function[history, AllTrue[{prereleaseTag, prereleaseStableRelease}, Function[release,
    Take[prereleaseContributions[Append[history, {release}], rule], Length[history]] ===
      prereleaseContributions[history, rule]]]]];
requireTrue["cancel and sources: a release, stable or prerelease, cut after a cancel never makes the cancelled unit the package's contribution again, while one cut before the cancel keeps it",
  prereleaseSourceHolds[prereleaseSpec] &&
    prereleaseContributions[{{prereleaseUnit, prereleaseMajor}, {prereleaseStableRelease}, {prereleaseCancel}},
      prereleaseSpec] === {True, prereleaseNone, prereleaseNone} &&
    prereleaseContributions[{{prereleaseUnit, prereleaseMajor}, {prereleaseCancel}, {prereleaseStableRelease}},
      prereleaseSpec] === {False, prereleaseNone, prereleaseNone} &&
    !prereleaseSourceHolds[prereleaseStableRevives] && !prereleaseSourceHolds[prereleaseOnlyStableKeeps] &&
    !prereleaseSourceHolds[prereleaseSecondCancelRevives]];
(* SPEC.md sections 11.4, 12.5, 12.6 and 13.9a at major zero, where the
   owner's rule that a breaking change arriving mid prerelease train moves
   the whole train needs its own text. A package never released stable: a
   history of {prereleaseUnit, bump} and {prereleaseTag} from no tag at
   all; the target is initialVersion 0.1.0 until a breaking unit arrives
   after the first tag, and then applyBump(0.1.0, major) remapped by
   section 12.6: 0.2.0 under preserveMajorZero, 1.0.0 without it (the
   engine's case). The checks, both ways: a breaking unit in the first
   cut's window leaves 0.1.0 (#63, #75); one arriving after any train of
   up to four events without one moves the next version to the moved
   target at counter 0, above the baseline; a further breaking unit then
   continues that train (#156). Falsifications: prereleaseInitialAlways,
   the earlier text (target initialVersion whatever arrives);
   prereleaseFirstCutMoves, a breaking unit in the first window moving it;
   prereleaseMoveEachBreak, every breaking unit since the last tag moving
   the target again. Then a depth-1 group at major zero under
   preserveMajorZero, every member on 0.3.1-rc.2 from a stable 0.3.0: a
   breaking unit of any member engages the group and moves every member to
   0.4.0-rc.0 (#155), and 1.0.0-rc.0 without preserveMajorZero, the move
   computed from the highest stable baseline of the members (0.6.0 from
   0.3.0 and 0.5.0); in a second step a member that only rode releases a
   fix of its own and stays on the moved train at rc.1, and the graduation
   publishes the moved core (#155a). Falsifications: prereleaseZeroGroupAlone,
   the earlier reading where only the breaking member moves;
   prereleaseZeroRiderFalls, a rider computing its next version from its own
   window again (E195 in the text); prereleaseZeroFromBreaker, the move taken
   from the breaking member's own baseline. Major zero's remapping of minor
   to patch is pinned too. The source check compares the rule with a replay
   of releases and cancels over every history of up to four events, which
   asserts the cancelled units' False as well, against a cancel kept only
   by a stable release and a second cancel reviving a unit; and the
   never-stable check adds #156's last case, a breaking unit in the first
   window that a later tag must not turn into a move. *)
prereleaseInitial = {0, 1, 0};
prereleaseInitialAlways = "initialAlways";
prereleaseFirstCutMoves = "firstCutMoves";
prereleaseMoveEachBreak = "moveEachBreak";
prereleaseFirstWindowMovesLater = "firstWindowMovesLater";
prereleaseZeroGroupAlone = "zeroGroupAlone";
prereleaseZeroBump[core_, bump_] := prereleaseApplyBump[core,
  If[core[[1]] == 0, Which[bump === prereleaseMajor, prereleaseMinor, bump === prereleaseMinor, prereleasePatch,
    True, bump], bump]];
prereleaseMovedInitial[preserve_] := If[preserve, prereleaseZeroBump[prereleaseInitial, prereleaseMajor],
  prereleaseApplyBump[prereleaseInitial, prereleaseMajor]];
prereleaseUnstableTarget[history_, preserve_, rule_] := Module[
  {tags = Select[Range[Length[history]], history[[#, 1]] === prereleaseTag &],
    breaks = Select[Range[Length[history]], history[[#]] === {prereleaseUnit, prereleaseMajor} &]},
  Which[rule === prereleaseInitialAlways, prereleaseInitial,
    rule === prereleaseFirstCutMoves, If[breaks === {}, prereleaseInitial, prereleaseMovedInitial[preserve]],
    rule === prereleaseFirstWindowMovesLater && tags =!= {} && breaks =!= {}, prereleaseMovedInitial[preserve],
    tags === {} || !AnyTrue[breaks, # > Min[tags] &], prereleaseInitial,
    rule === prereleaseMoveEachBreak, prereleaseApplyBump[prereleaseInitial,
      If[preserve, prereleaseMinor, prereleaseMajor]] + {0, Count[breaks, b_ /; b > Min[tags]] - 1, 0},
    True, prereleaseMovedInitial[preserve]]];
prereleaseUnstableNext[history_, preserve_, rule_] := Module[{baseline = {{0, 0, 0}, prereleaseStable, 0}, next},
  next[prefix_] := Module[{target = prereleaseUnstableTarget[prefix, preserve, rule]},
    If[baseline[[2]] === prereleaseRc && baseline[[1]] === target, {target, prereleaseRc, baseline[[3]] + 1},
      {target, prereleaseRc, 0}]];
  Do[If[history[[index, 1]] === prereleaseTag, baseline = next[Take[history, index]]], {index, Length[history]}];
  {next[history], baseline}];
prereleaseUnstableHolds[rule_] := AllTrue[{True, False}, Function[preserve,
  Module[{moved = {prereleaseMovedInitial[preserve], prereleaseRc, 0}},
    prereleaseUnstableNext[{{prereleaseUnit, prereleaseMajor}}, preserve, rule][[1]] ===
        {prereleaseInitial, prereleaseRc, 0} &&
      AllTrue[Select[Flatten[Table[Tuples[{{prereleaseUnit, prereleasePatch}, {prereleaseUnit, prereleaseMinor},
          {prereleaseTag}}, n], {n, 1, 4}], 1], MemberQ[#, {prereleaseTag}] &],
        Function[history, Module[{result = prereleaseUnstableNext[Append[history, {prereleaseUnit, prereleaseMajor}],
            preserve, rule]},
          result[[1]] === moved && prereleaseRank[result[[1]]] > prereleaseRank[result[[2]]]]]] &&
      prereleaseUnstableNext[{{prereleaseUnit, prereleaseMinor}, {prereleaseTag}, {prereleaseUnit, prereleaseMajor},
          {prereleaseTag}, {prereleaseUnit, prereleaseMajor}}, preserve, rule][[1]] ===
        {moved[[1]], prereleaseRc, 1} &&
      prereleaseUnstableNext[{{prereleaseUnit, prereleaseMajor}, {prereleaseTag}, {prereleaseUnit, prereleaseMinor}},
          preserve, rule][[1]] === {prereleaseInitial, prereleaseRc, 1}]]];
requireTrue["prerelease trains never released stable: a breaking unit after the first prerelease moves the train once, to 0.2.0 under preserveMajorZero and to 1.0.0 without it, and one in the first cut does not",
  prereleaseUnstableHolds[prereleaseSpec]];
requireTrue["prerelease trains never released stable: the earlier initialVersion-only text, a first cut that moves and a target moved by every breaking unit each break the check",
  !prereleaseUnstableHolds[prereleaseInitialAlways] && !prereleaseUnstableHolds[prereleaseFirstCutMoves] &&
    !prereleaseUnstableHolds[prereleaseMoveEachBreak] && !prereleaseUnstableHolds[prereleaseFirstWindowMovesLater]];
prereleaseZeroNext[stable_, baseline_, bump_] := Module[{target = prereleaseZeroBump[stable, bump]},
  If[baseline[[1]] === target, {target, prereleaseRc, baseline[[3]] + 1}, {target, prereleaseRc, 0}]];
prereleaseZeroRiderFalls = "zeroRiderFalls";
prereleaseZeroFromBreaker = "zeroFromBreaker";
prereleaseBreakBump[core_, preserve_] := If[preserve, prereleaseZeroBump[core, prereleaseMajor],
  prereleaseApplyBump[core, prereleaseMajor]];
(* The move of a depth-1 group: the members' stable baselines, their
   bumps, preserveMajorZero; every member's next version. *)
prereleaseZeroGroupMove[stables_, bumps_, preserve_, rule_] := Module[
  {breaker = First[Flatten[Position[bumps, prereleaseMajor]]], from},
  from = If[rule === prereleaseZeroFromBreaker, stables[[breaker]],
    First[Select[stables, prereleaseRank[{#, prereleaseStable, 0}] ===
      Max[prereleaseRank[{#, prereleaseStable, 0}] & /@ stables] &]]];
  If[rule === prereleaseZeroGroupAlone,
    Table[If[bumps[[member]] === prereleaseMajor, {prereleaseBreakBump[stables[[member]], preserve], prereleaseRc, 0},
      {stables[[member]], prereleaseStable, 0}], {member, Length[bumps]}],
    Table[{prereleaseBreakBump[from, preserve], prereleaseRc, 0}, {member, Length[bumps]}]]];
(* The second step: a member that only rode the move to moved, from its own
   stable baseline, releases a fix of its own; the line keeps it on the
   moved train. counterShared: under a fixed counter every member rides
   that release. Then the graduation. *)
prereleaseZeroRiderNext[stable_, moved_, preserve_, rule_] := Module[
  {own = If[preserve, prereleaseZeroBump[stable, prereleasePatch], prereleaseApplyBump[stable, prereleasePatch]]},
  If[rule === prereleaseZeroRiderFalls || prereleaseRank[{own, prereleaseRc, 0}] > prereleaseRank[moved],
    {own, prereleaseRc, 0}, {moved[[1]], prereleaseRc, moved[[3]] + 1}]];
prereleaseZeroGraduation[stable_, moved_, rule_] := If[rule === prereleaseZeroRiderFalls,
  {prereleaseZeroBump[stable, prereleasePatch], prereleaseStable, 0}, {moved[[1]], prereleaseStable, 0}];
prereleaseZeroGroupHolds[rule_] := Module[{s = {0, 3, 0}},
  prereleaseZeroBump[s, prereleaseMinor] === {0, 3, 1} && prereleaseZeroBump[s, prereleaseMajor] === {0, 4, 0} &&
    AllTrue[{True, False}, Function[preserve, Module[{moved = {prereleaseBreakBump[s, preserve], prereleaseRc, 0}},
      AllTrue[{{prereleaseMajor, prereleaseNone}, {prereleaseNone, prereleaseMajor},
          {prereleasePatch, prereleaseMajor, prereleaseNone}},
        Function[bumps, AllTrue[prereleaseZeroGroupMove[Table[s, {Length[bumps]}], bumps, preserve, rule],
          # === moved &]]] &&
        prereleaseZeroRiderNext[s, moved, preserve, rule] === {moved[[1]], prereleaseRc, 1} &&
        prereleaseZeroGraduation[s, moved, rule] === {moved[[1]], prereleaseStable, 0}]]] &&
    prereleaseZeroGroupMove[{{0, 3, 0}, {0, 5, 0}}, {prereleaseMajor, prereleaseNone}, True, rule] ===
      {{{0, 6, 0}, prereleaseRc, 0}, {{0, 6, 0}, prereleaseRc, 0}}];
requireTrue["prerelease trains at major zero: a breaking unit of one member of a depth-1 group moves every member, from the highest stable baseline, to the next minor under preserveMajorZero and to 1.0.0 without it, and a rider's next fix and the graduation stay on the moved train",
  prereleaseZeroGroupHolds[prereleaseSpec]];
requireTrue["prerelease trains at major zero: members versioned alone, a rider falling back to its own window and a move computed from the breaking member's baseline each break the check",
  !prereleaseZeroGroupHolds[prereleaseZeroGroupAlone] && !prereleaseZeroGroupHolds[prereleaseZeroRiderFalls] &&
    !prereleaseZeroGroupHolds[prereleaseZeroFromBreaker]];
(* SPEC.md sections 28.3 and 28.4: the two settlement transactions of a
   final Result and the continuation claim of coordination protocol 5. A
   successful, final Result is settled in two atomic transactions: T1, its
   acceptance and its terminal, then, once its outputs are installed and
   admitted, T2, its package settlement, the preparation of every task that
   settlement makes ready, in task order, and at most one continuation
   claim, which names T2's first event. Nodes of 1 slot propose free tasks
   bound to the ledger they read; a node holding a task sends its final
   Result, its output durable first, with a continuation for an unclaimed
   task or without one; the first node decides requests in arrival order,
   and builds a T2 for any Result between its transactions at any later
   moment, so proposals that arrived after the Result may be decided in
   between. Each transaction may land, be refused (T1's events written
   singly; T2's settlement alone; the continuation refused by an event),
   have an unknown outcome and have landed, lose its reply with every ref at
   its prior object (pending: nothing else is decided until the same commits
   land), or end mixed (fault latched). A continuation whose answer the
   first node holds may be refused before T2 when the hold expires: the
   refusal is a ledger event, durable before the answer, and a later T2
   carries no claim for it. Tasks whose preparation a refused T2 left out
   are prepared by single writes. Every task is its own package, so every
   terminal settles its package alone; the case without a T2 is not
   modelled. The checks, by the letters of the design review: a, each
   transaction written at once equals its events applied one by one; b,
   every ledger an observer sees with transactions is one it sees with
   single writes, and no terminal is visible before its acceptance or before
   its output is durable; c and f, at every replay prefix of every
   observable ledger one acceptance, one settlement and one claim per task
   and at most a node's slots, also between T1, whose terminal releases the
   slot, and T2, whose claim charges it; d, the continuation's stale test
   with T2 exempt equals the ordinary test on the ledger before T2, and a
   replaying reader accepts every claim, a continuation through the
   settlement it names; e, no continuation beats another node's earlier
   proposal or takes an idle node's share; g, a Result submitted again after
   a crash before T1, between T1 and T2 or after T2 gives the same ledger
   and the same answer; and for the input identity: i, a reader that derives
   a continuation claim's identity from the ledger accepts every claim the
   first node writes and refuses one whose identity differs; ii, an ordinary
   proposal without its identity is never admitted; iii, a continuation
   document is never admitted by the ordinary path; iv, a claim that names
   its transaction carries a continuation document and one that names none
   does not. Negative controls: a terminal before its acceptance, a terminal
   before the output is durable, task tips advanced to their first event, a
   Result decided again without its index, a chain rebuilt after a lost
   reply while the first push may still land, a reader without the
   exemption, every later event exempt, Results decided before earlier
   proposals, a continuation naming any ready task and a continuation
   admitted at T2 without its capacity test; for the input identity, a
   reader that takes a continuation claim's identity as written, a first
   node that admits an ordinary proposal without its identity, one that
   admits a continuation document by the ordinary path, a continuation built
   as an ordinary proposal (the identity its node read before the terminal
   existed) and a reader that ignores which document a claim carries. The
   arrival order of a continuation against an earlier ordinary proposal for
   its task, the node's slots or the run budget is checked by an enumeration
   of its own (below), with four negative controls. Two rules of §28.3 are
   not modelled, because the model has no such tasks: every task here has
   its predecessors' terminals in the ledger and a prepared input, so a
   continuation naming a task with a virtual predecessor, or one whose input
   identity is the pinned snapshot set, is left to the engine's tests. The
   join model is checked in five parts of one exploration (below). This
   model was re-derived for two transactions from the one-transaction model
   of the first version of this block, which ported a Python model; a Python
   port of this one, without the input identity, gives the same state counts
   for the pair, chain and join models. The input identity was added to it
   in a later revision: a claim's identity, the derived identity, the
   proposal forms and the reader's test of them; the earlier counts are
   unchanged. *)
settleTasks = {1, 2, 3};
settlePreds = {{}, {1}, {2}};
settleNodes = {"a", "b"};
settleSlots = {1, 1};
settleSpec = "spec";
settleTermFirst = "termFirst";
settleNoCapacity = "noCapacity";
settleAnyName = "anyName";
settleResultFirst = "resultFirst";
settleExemptAll = "exemptAll";
settleFirstTip = "firstTip";
settleNoIdempotence = "noIdempotence";
settleNoDurability = "noDurability";
settleOk = "ok";
settleRefused = "refused";
settleUnknownLanded = "unknownLanded";
settleLostPending = "lostPending";
settleRebuildAfterLost = "rebuildAfterLost";
settleUnknownMixed = "unknownMixed";
settleInit = {{"prep", 1}};
settleWaitingProposes = False;
settleContinuationRequired = False;
(* The input identity: a claim's sixth element is the identity it binds,
   here the ledger position of each predecessor's last terminal before it,
   standing for the inputs digest derived from the predecessors' terminals.
   An ordinary proposal {"p", bound, node, task, identity} binds the
   identity the node derives at its bound position; a continuation
   {"c", bound, node, task} leaves it unbound, its head the signed marker.
   With settleForms the nodes also send the forms the rules refuse: an
   ordinary proposal without its identity and a continuation document to
   the ordinary path, and a continuation built as an ordinary proposal. *)
settleForms = False;
settleNoBindRequired = "noBindRequired";
settleContinuationAsOrdinary = "continuationAsOrdinary";
settleOrdinaryAsContinuation = "ordinaryAsContinuation";
settleIdentityBlind = "identityBlind";
settleFormBlind = "formBlind";
settleDerive[task_, ledger_] := Table[{p, Module[{at = Flatten[Position[ledger, {"term", p, _}, {1}]]},
    If[at === {}, 0, Last[at]]]}, {p, settlePreds[[task]]}];
settleDocIdentity[doc_] := If[doc[[1]] === "p" && Length[doc] == 5, doc[[5]], None];
settleDocs[node_, task_, ledger_] := Join[{{"p", Length[ledger], node, task, settleDerive[task, ledger]}},
  If[settleForms, {{"p", Length[ledger], node, task}, {"c", Length[ledger], node, task}}, {}]];
settleConts[node_, task_, ledger_] := Join[If[settleContinuationRequired, {}, {None}],
  Flatten[Table[Join[{{c, Length[ledger], {"c", Length[ledger], node, c}}},
      If[settleForms, {{c, Length[ledger], {"p", Length[ledger], node, c, settleDerive[c, ledger]}}}, {}]],
    {c, Select[settleTasks, # =!= task && !MemberQ[settleClaimed[ledger], #] &]}], 1]];
(* The ordinary path admits only a proposal that binds its identity
   (settleNoBindRequired: one without it too; settleContinuationAsOrdinary:
   a continuation document too); a package settlement transaction carries
   only a continuation document (settleOrdinaryAsContinuation: an ordinary
   proposal too, its claim binding the proposal's identity). *)
settleOrdinaryForm[doc_, rule_] := doc[[1]] === "p" && Length[doc] == 5 ||
  rule === settleNoBindRequired && doc[[1]] === "p" || rule === settleContinuationAsOrdinary && doc[[1]] === "c";
settleContinuationForm[doc_, rule_] := doc[[1]] === "c" && Length[doc] == 4 ||
  rule === settleOrdinaryAsContinuation && doc[[1]] === "p";
settleClaims[ledger_] := Select[ledger, #[[1]] === "claim" &];
settleOf[kind_, ledger_] := #[[2]] & /@ Select[ledger, #[[1]] === kind &];
settleClaimed[ledger_] := #[[2]] & /@ settleClaims[ledger];
settleReady[task_, settled_] := Complement[settlePreds[[task]], settled] === {};
settleSubset[big_, small_] := Complement[small, big] === {};
settleReplace[list_, index_, value_] := Table[If[j == index, value, list[[j]]], {j, Length[list]}];
settleDistinct[list_] := Length[DeleteDuplicates[list]] == Length[list];
settleNodeIndex[node_] := Position[settleNodes, node][[1, 1]];
settleLoad[node_, ledger_] := Module[{terms = settleOf["term", ledger]},
  Length[Select[settleClaims[ledger], #[[3]] === node && !MemberQ[terms, #[[2]]] &]]];
settleFree[ledger_] := Module[{settled = settleOf["settle", ledger], prepared = settleOf["prep", ledger],
    claimed = settleClaimed[ledger]},
  Select[settleTasks, settleReady[#, settled] && MemberQ[prepared, #] && !MemberQ[claimed, #] &]];
(* The node's share of the free tasks: the task at the node's index, the
   first where fewer are free. For the models' one or two nodes and up to
   three tasks it is the task settleShareOf below (chooseFrontierShare's
   rank * tasks / nodes) gives; the "share" violation settleStep records
   restates the naming rule, and the share is checked as a property over a
   fork with two nodes (below). No node here is held up, so the share is
   taken among every node; the nodes it leaves out are checked in the last
   block. *)
settleShare[node_, ledger_] := Module[{free = settleFree[ledger], index = settleNodeIndex[node]},
  If[free === {}, None, If[index <= Length[free], free[[index]], First[free]]]];
(* a dependency event for the task after the bound position and before the
   last exempt events *)
settleStale[task_, bound_, ledger_, exempt_] := bound + 1 <= Length[ledger] - exempt &&
  AnyTrue[Take[ledger, {bound + 1, Length[ledger] - exempt}], #[[2]] === task &];
settleAdmit[node_, task_, bound_, ledger_, rule_, exempt_] :=
  MemberQ[settleFree[ledger], task] && (rule === settleNoCapacity && exempt > 0 ||
    settleLoad[node, ledger] < settleSlots[[settleNodeIndex[node]]]) &&
    !settleStale[task, bound, ledger, If[rule === settleExemptAll, Length[ledger] - bound, exempt]];
(* T1, the Result's acceptance and terminal. *)
settleFirst[node_, task_, rule_] := If[rule === settleTermFirst, {{"term", task, node}, {"res", task, node}},
  {{"res", task, node}, {"term", task, node}}];
(* T2 at a ledger holding T1: the package settlement, the preparation of
   every task it makes ready, and the continuation where the claim rule
   admits it at the chain's tip with the chain's events exempt and the
   naming rule allows it: the one task this settlement makes ready, or the
   node's share. The claim names the chain's first event by its position. *)
settleSecond[node_, task_, cont_, ledger_, rule_] := Module[
  {settled = settleOf["settle", ledger], newly, events, tip, admitted = False},
  newly = Select[settleTasks, !settleReady[#, settled] && settleReady[#, Append[settled, task]] &];
  events = Join[{{"settle", task, node}}, {"prep", #} & /@ newly];
  If[cont =!= None,
    tip = Join[ledger, events];
    If[(rule === settleAnyName || newly === {cont[[1]]} || cont[[1]] === settleShare[node, tip]) &&
        settleAdmit[node, cont[[1]], cont[[2]], tip, rule, Length[events]] && settleContinuationForm[cont[[3]], rule],
      admitted = True;
      events = Append[events, {"claim", cont[[1]], node, cont[[3]], Length[ledger] + 1,
        If[cont[[3, 1]] === "c", settleDerive[cont[[1]], tip], settleDocIdentity[cont[[3]]]]}]]];
  {events, admitted}];
(* One step from a state {ledger, queue, holding, waiting, latched, durable,
   inflight, settling}; returns the successors, the ledgers an observer can
   see on the way and the violations of fairness, share and durability. *)
settleStep[state_, rule_, mode_, outcomes_] := Module[
  {ledger = state[[1]], queue = state[[2]], holding = state[[3]], waiting = state[[4]], latched = state[[5]],
    durable = state[[6]], inflight = state[[7]], settling = state[[8]], succ = {}, seen = {}, bad = {}, free,
    queued, order, k, req, rest, node, i, events, admitted, cont, task, item, newly, okState, second, singly,
    landed},
  If[AnyTrue[ledger, #[[1]] === "term" && !MemberQ[durable, #[[2]]] &], AppendTo[bad, "durability"]];
  If[!settleDistinct[settleOf["res", ledger]] || !settleDistinct[settleOf["settle", ledger]],
    latched = True; inflight = {}];
  If[ListQ[latched], AppendTo[succ, ReplacePart[latched[[3]], 1 -> Join[ledger, latched[[2]]]]]];
  Do[AppendTo[succ, {Join[ledger, inflight[[j]]], queue, holding, waiting, latched, durable, Drop[inflight, {j}],
      settling}], {j, Length[inflight]}];
  If[latched === False,
    free = settleFree[ledger];
    queued = #[[2]] & /@ queue;
    Do[node = settleNodes[[i]];
      If[!MemberQ[queued, node] && (settleWaitingProposes || !waiting[[i]]),
        If[holding[[i]] === None,
          Do[If[MemberQ[free, task],
              Do[AppendTo[succ, {ledger, Append[queue, {"prop", node, task, Length[ledger], doc}], holding, waiting,
                  False, durable, inflight, settling}], {doc, settleDocs[node, task, ledger]}]],
            {task, settleTasks}],
          If[!waiting[[i]],
            task = holding[[i]];
            Do[AppendTo[succ, {ledger, Append[queue, {"result", node, task, cont}], settleReplace[holding, i, None],
                settleReplace[waiting, i, True], False,
                If[rule === settleNoDurability, durable, Union[durable, {task}]], inflight, settling}],
              {cont, settleConts[node, task, ledger]}],
            If[rule === settleNoDurability && !MemberQ[durable, holding[[i]]],
              AppendTo[succ, {ledger, queue, holding, waiting, False, Union[durable, {holding[[i]]}], inflight,
                settling}]]]]],
      {i, Length[settleNodes]}];
    Do[If[settleReady[task, settleOf["settle", ledger]] && !MemberQ[settleOf["prep", ledger], task],
        AppendTo[succ, {Append[ledger, {"prep", task}], queue, holding, waiting, False, durable, inflight,
          settling}]],
      {task, settleTasks}];
    If[queue =!= {},
      order = Range[Length[queue]];
      If[rule === settleResultFirst,
        order = Join[Select[order, queue[[#, 1]] === "result" &], Select[order, queue[[#, 1]] === "prop" &]]];
      k = First[order]; req = queue[[k]]; rest = Drop[queue, {k}];
      node = req[[2]]; i = settleNodeIndex[node];
      If[req[[1]] === "prop",
        If[settleAdmit[node, req[[3]], req[[4]], ledger, rule, 0] && settleOrdinaryForm[req[[5]], rule],
          AppendTo[succ, {Append[ledger, {"claim", req[[3]], node, req[[5]], 0, settleDocIdentity[req[[5]]]}], rest,
            settleReplace[holding, i, req[[3]]], waiting, False, durable, inflight, settling}],
          AppendTo[succ, {ledger, rest, holding, waiting, False, durable, inflight, settling}]],
        task = req[[3]]; cont = req[[4]];
        events = settleFirst[node, task, rule];
        item = {node, task, cont, Select[Take[queue, k - 1], #[[1]] === "prop" &]};
        okState = {Join[ledger, events], rest, holding,
          If[cont === None, settleReplace[waiting, i, False], waiting], False, durable, inflight,
          Append[settling, item]};
        Do[Which[
            outcome === settleOk || outcome === settleUnknownLanded,
            If[mode === "single", AppendTo[seen, Join[ledger, Take[events, 1]]]];
            AppendTo[succ, okState],
            outcome === settleRefused,
            singly = Join[ledger, events];
            AppendTo[seen, Join[ledger, Take[events, 1]]];
            AppendTo[succ, {If[cont === None, singly, Append[singly, {"refuse", 0, node, cont[[3]]}]], rest, holding,
              settleReplace[waiting, i, False], False, durable, inflight,
              Append[settling, ReplacePart[item, 3 -> None]]}],
            outcome === settleLostPending,
            Which[rule =!= settleRebuildAfterLost,
              AppendTo[succ, {ledger, queue, holding, waiting, {"pending", events, okState}, durable, inflight,
                settling}],
              inflight === {}, AppendTo[succ, {ledger, queue, holding, waiting, False, durable, {events}, settling}]],
            True, AppendTo[succ, {ledger, rest, holding, waiting, True, durable, inflight, settling}]],
          {outcome, outcomes}]]];
    Do[item = settling[[j]]; node = item[[1]]; i = settleNodeIndex[node]; cont = item[[3]];
      second = settleSecond[node, item[[2]], cont, ledger, rule]; events = second[[1]]; admitted = second[[2]];
      If[admitted && AnyTrue[item[[4]], MemberQ[queue, #] && #[[3]] === cont[[1]] && #[[2]] =!= node &],
        AppendTo[bad, "fairness"]];
      If[admitted,
        newly = #[[2]] & /@ Select[events, #[[1]] === "prep" &];
        If[!(newly === {cont[[1]]}) &&
            cont[[1]] =!= settleShare[node, Join[ledger, Select[events, #[[1]] =!= "claim" &]]],
          AppendTo[bad, "share"]]];
      okState = {Join[ledger, events], queue, If[admitted, settleReplace[holding, i, cont[[1]]], holding],
        settleReplace[waiting, i, False], False, durable, inflight, Drop[settling, {j}]};
      Do[Which[
          outcome === settleOk || outcome === settleUnknownLanded,
          If[mode === "single", Do[AppendTo[seen, Join[ledger, Take[events, m]]], {m, Length[events] - 1}]];
          AppendTo[succ, okState],
          outcome === settleRefused,
          singly = Append[ledger, First[events]];
          AppendTo[succ, {If[cont === None, singly, Append[singly, {"refuse", 0, node, cont[[3]]}]], queue, holding,
            settleReplace[waiting, i, False], False, durable, inflight, Drop[settling, {j}]}],
          outcome === settleLostPending,
          Which[rule =!= settleRebuildAfterLost,
            AppendTo[succ, {ledger, queue, holding, waiting, {"pending", events, okState}, durable, inflight,
              settling}],
            inflight === {}, AppendTo[succ, {ledger, queue, holding, waiting, False, durable, {events}, settling}]],
          True, AppendTo[succ, {ledger, queue, holding, waiting, True, durable, inflight, settling}]],
        {outcome, outcomes}];
      If[cont =!= None,
        AppendTo[succ, {Append[ledger, {"refuse", 0, node, cont[[3]]}], queue, holding,
          settleReplace[waiting, i, False], False, durable, inflight, ReplacePart[settling, {j, 3} -> None]}]],
      {j, Length[settling]}]];
  {succ, Join[seen, #[[1]] & /@ succ], bad}];
settleHeld = {};
settleQueue = {};
(* The exploration from the model's start state, breadth first: a carry
   {states, frontier, observed ledgers, violations} advanced by at most a
   number of levels, so that a large model can be checked in parts, each
   part the states and ledgers first reached at its levels. *)
settleExploreBegin[] := Module[
  {start = {Join[settleInit, Table[{"claim", settleHeld[[k, 1]], settleHeld[[k, 2]],
        {"p", Length[settleInit] + k - 1, settleHeld[[k, 2]], settleHeld[[k, 1]], settleDerive[settleHeld[[k, 1]],
          settleInit]}, 0, settleDerive[settleHeld[[k, 1]], settleInit]}, {k, Length[settleHeld]}]], {},
      Table[If[MemberQ[settleHeld[[All, 2]], node], First[Select[settleHeld, #[[2]] === node &]][[1]], None],
        {node, settleNodes}], False & /@ settleNodes, False, {}, {}, {}}},
  If[settleQueue =!= {},
    start = {start[[1]], settleQueue, start[[3]], MemberQ[settleQueue[[All, 2]], #] & /@ settleNodes, False,
      settleQueue[[All, 3]], {}, {}}];
  {{start}, {start}, {start[[1]]}, {}}];
settleExploreLevels[carry_, rule_, mode_, outcomes_, levels_] := Module[
  {all = carry[[1]], frontier = carry[[2]], observed = carry[[3]], bad = carry[[4]], level = 0, steps, next},
  While[frontier =!= {} && level < levels,
    steps = settleStep[#, rule, mode, outcomes] & /@ frontier;
    observed = Union[observed, Flatten[#[[2]] & /@ steps, 1]];
    bad = Union[bad, Flatten[#[[3]] & /@ steps]];
    next = Complement[Union[Flatten[#[[1]] & /@ steps, 1]], all];
    all = Union[all, next]; frontier = next; level++];
  {all, frontier, observed, bad}];
settleExplore[rule_, mode_, outcomes_] := Module[
  {carry = settleExploreLevels[settleExploreBegin[], rule, mode, outcomes, Infinity]},
  {carry[[1]], carry[[3]], carry[[4]]}];
(* c, f and b at every replay prefix: one accepted Result, one package
   settlement and one claim per task, at most a node's slots, no terminal
   before its acceptance and no settlement before its terminal. *)
settleSound[ledger_] := settleDistinct[settleOf["res", ledger]] && settleDistinct[settleOf["settle", ledger]] &&
  settleDistinct[settleClaimed[ledger]] &&
  AllTrue[Range[Length[ledger]], Function[m, Module[{prefix = Take[ledger, m]},
    AllTrue[Range[Length[settleNodes]], settleLoad[settleNodes[[#]], prefix] <= settleSlots[[#]] &] &&
      settleSubset[settleOf["res", prefix], settleOf["term", prefix]] &&
      settleSubset[settleOf["term", prefix], settleOf["settle", prefix]]]]];
(* A reader's test of every claim: no dependency event between its bound
   position and the claim; for a continuation, which names the first event
   of its package settlement transaction, none between its bound position
   and that event, which must be a settlement followed only by
   preparations up to the claim (settleReaderBlind: no such exemption). *)
settleReaderAccepts[ledger_, rule_] := AllTrue[Flatten[Position[ledger, {"claim", __}]], Function[at,
  Module[{claim = ledger[[at]], bound, named},
    bound = claim[[4, 2]]; named = claim[[5]];
    If[named == 0 || rule === settleReaderBlind,
      !settleStale[claim[[2]], bound, Take[ledger, at - 1], 0],
      ledger[[named, 1]] === "settle" && AllTrue[Take[ledger, {named + 1, at - 1}], #[[1]] === "prep" &] &&
        !settleStale[claim[[2]], bound, Take[ledger, named - 1], 0]]]]];
settleReaderBlind = "readerBlind";
(* A reader's test of every claim's input identity: a claim that names no
   transaction carries an ordinary proposal that binds its identity, and
   binds that identity; a claim that names its package settlement
   transaction carries a continuation document, and binds the identity the
   reader derives itself from the ledger before the claim
   (settleIdentityBlind: takes the claim's identity as written;
   settleFormBlind: ignores which document a claim carries). Every claim
   binds the identity of its predecessors' terminals: settleIdentitySound. *)
settleClaimPositions[ledger_] := Flatten[Position[ledger, {"claim", __}, {1}]];
settleIdentityAccepts[ledger_, rule_] := AllTrue[settleClaimPositions[ledger], Function[at,
  Module[{claim = ledger[[at]], doc},
    doc = claim[[4]];
    If[claim[[5]] == 0,
      (rule === settleFormBlind || doc[[1]] === "p" && Length[doc] == 5) && claim[[6]] === settleDocIdentity[doc],
      (rule === settleFormBlind || doc[[1]] === "c" && Length[doc] == 4) &&
        (rule === settleIdentityBlind || claim[[6]] === settleDerive[claim[[2]], Take[ledger, at - 1]])]]]];
settleIdentitySound[ledger_] := AllTrue[settleClaimPositions[ledger],
  ledger[[#, 6]] === settleDerive[ledger[[#, 2]], Take[ledger, # - 1]] &];
(* Each claim of a ledger altered: its identity changed, or its document
   swapped for the other form (an ordinary proposal that binds the claim's
   identity under a named claim, a continuation under an unnamed one). *)
settleIdentityTampered[ledger_] := Table[ReplacePart[ledger, {at, 6} -> Append[ledger[[at, 6]], {0, 0}]],
  {at, settleClaimPositions[ledger]}];
settleFormTampered[ledger_] := Table[Module[{doc = ledger[[at, 4]]},
    ReplacePart[ledger, {at, 4} -> If[ledger[[at, 5]] == 0, {"c", doc[[2]], doc[[3]], doc[[4]]},
      {"p", doc[[2]], doc[[3]], doc[[4]], ledger[[at, 6]]}]]], {at, settleClaimPositions[ledger]}];
(* a: what a transaction writes at once, every task's tip advanced to its
   last event in the chain (settleFirstTip: its first), equals its events
   applied one by one. *)
settleView[ledger_] := {Union[settleClaims[ledger]], Union[settleOf["term", ledger]], Union[settleOf["res", ledger]],
  Union[settleOf["settle", ledger]], Union[settleOf["prep", ledger]]};
settleBatch[ledger_, chain_, rule_] := Module[{tasks = DeleteDuplicates[#[[2]] & /@ chain], kept},
  kept = Flatten[Table[If[rule === settleFirstTip, {First[Select[chain, #[[2]] === task &]]},
      Select[chain, #[[2]] === task &]], {task, tasks}], 1];
  settleView[Join[ledger, Union[kept]]]];
(* Every transaction the run builds: {ledger, chain, request or item,
   admitted}, T1 for the Result at the head of the queue and T2 for every
   Result between its transactions. *)
settleTransactionsOf[states_] := Flatten[Table[Join[
    If[state[[2]] =!= {} && state[[2, 1, 1]] === "result",
      {{state[[1]], settleFirst[state[[2, 1, 2]], state[[2, 1, 3]], settleSpec], state[[2, 1]], False}}, {}],
    Table[Module[{second = settleSecond[item[[1]], item[[2]], item[[3]], state[[1]], settleSpec]},
      {state[[1]], second[[1]], item, second[[2]]}], {item, state[[8]]}]], {state, states}], 1];
(* d: the continuation's stale test with its own T2 exempt equals the
   ordinary test on the ledger before T2 (settleExemptAll: every event
   after the bound position exempt). *)
settleExemptionHolds[tx_, rule_] := Module[{cont = tx[[3, 3]], events, tip},
  If[tx[[3, 1]] === "result" || cont === None, True,
    events = Select[tx[[2]], #[[1]] =!= "claim" &]; tip = Join[tx[[1]], events];
    settleStale[cont[[1]], cont[[2]], tip, If[rule === settleExemptAll, Length[tip] - cont[[2]], Length[events]]] ===
      settleStale[cont[[1]], cont[[2]], tx[[1]], 0]]];
(* g: a Result submitted again after a crash before T1, between T1 and T2
   or after T2 gives the same ledger and the same answer: an accepted
   Result is not accepted again, a settled package is not settled again,
   and a continuation is answered from the claim that names T2
   (settleNoIdempotence: decided afresh). *)
settleRecovers[ledger_, req_, rule_] := Module[{node = req[[2]], task = req[[3]], cont = req[[4]], after1, second,
    clean},
  after1 = Join[ledger, settleFirst[node, task, settleSpec]];
  second = settleSecond[node, task, cont, after1, settleSpec];
  clean = Join[after1, second[[1]]];
  AllTrue[{ledger, after1, clean}, Function[current, Module[{mid, again},
    mid = If[rule =!= settleNoIdempotence && MemberQ[settleOf["res", current], task], current,
      Join[current, settleFirst[node, task, settleSpec]]];
    If[rule =!= settleNoIdempotence && MemberQ[settleOf["settle", mid], task],
      mid === clean && (cont === None || MemberQ[mid, {"claim", __, cont[[3]], _, _}] === second[[2]]),
      again = settleSecond[node, task, cont, mid, settleSpec];
      Join[mid, again[[1]]] === clean && again[[2]] === second[[2]]]]]]];
settleAllOutcomes = {settleOk, settleRefused, settleUnknownLanded, settleLostPending, settleUnknownMixed};
settleModel[tasks_, preds_, init_, held_, nodes_, continuationRequired_, waitingProposes_] := (
  settleQueue = {}; settleTasks = tasks; settlePreds = preds; settleInit = init; settleHeld = held; settleNodes = nodes;
  settleSlots = 1 & /@ nodes; settleContinuationRequired = continuationRequired;
  settleWaitingProposes = waitingProposes; settleForms = False);
settlePairModel[] := settleModel[{1, 2}, {{}, {1}}, {{"prep", 1}}, {}, {"a", "b"}, False, False];
settleChainModel[] := settleModel[{1, 2, 3}, {{}, {1}, {2}}, {{"prep", 1}}, {{1, "a"}}, {"a", "b"}, True, False];
settleForkModel[] := settleModel[{1, 2, 3}, {{}, {1}, {1}}, {{"prep", 1}}, {{1, "a"}}, {"a", "b"}, True, False];
settleJoinModel[] := settleModel[{1, 2, 3}, {{}, {}, {1, 2}}, {{"prep", 1}, {"prep", 2}}, {{1, "a"}, {2, "b"}},
  {"a", "b"}, True, False];
settleCapacityModel[] := (settleModel[{1, 2, 3}, {{}, {1}, {}}, {{"prep", 1}, {"prep", 3}, {"claim", 1, "a",
    {"p", 2, "a", 1, {}}, 0, {}}}, {}, {"a"}, True, True];
  settleQueue = {{"result", "a", 1, {2, 3, {"c", 3, "a", 2}}}});
settleResultsOf[states_] := Flatten[Table[{state[[1]], #} & /@ Select[state[[2]], #[[1]] === "result" &],
  {state, states}], 1];
settleFreePairModel[] := settleModel[{1, 2}, {{}, {}}, {{"prep", 1}, {"prep", 2}}, {{1, "a"}}, {"a", "b"}, True,
  False];
requireTrue["settlement transactions, pair model (task 2 after task 1, 2 nodes of 1 slot): every interleaving and every outcome of both transactions, 213 states and 77 observable ledgers, all sound, every claim accepted by a replaying reader, no terminal visible before its output is durable",
  Module[{all},
    settlePairModel[];
    all = settleExplore[settleSpec, "tx", settleAllOutcomes];
    Length[all[[1]]] == 213 && Length[all[[2]]] == 77 && all[[3]] === {} && AllTrue[all[[2]], settleSound] &&
      AllTrue[all[[2]], settleReaderAccepts[#, settleSpec] &]]];
requireTrue["settlement transactions, pair model: with every transaction landing, the 41 observable ledgers are among the 57 of single writes, the 30 transactions replay as their events written one by one, and the 26 Results recover from a crash before T1, between T1 and T2 and after T2",
  Module[{ok, single, transactions, results},
    settlePairModel[];
    ok = settleExplore[settleSpec, "tx", {settleOk}];
    single = settleExplore[settleSpec, "single", {settleOk}];
    transactions = settleTransactionsOf[ok[[1]]];
    results = settleResultsOf[ok[[1]]];
    Length[ok[[2]]] == 41 && Length[single[[2]]] == 57 && settleSubset[single[[2]], ok[[2]]] &&
      Length[transactions] == 30 &&
      AllTrue[transactions, settleBatch[#[[1]], #[[2]], settleSpec] === settleView[Join[#[[1]], #[[2]]]] &] &&
      Length[results] == 26 && AllTrue[results, settleRecovers[#[[1]], #[[2]], settleSpec] &]]];
requireTrue["settlement transactions, pair model: a terminal before its acceptance, a terminal before the output is durable, task tips advanced to their first event, a Result decided again without its index and a chain rebuilt after a lost reply while the first push may still land each break the check",
  Module[{ok},
    settlePairModel[];
    ok = settleExplore[settleSpec, "tx", {settleOk}];
    !AllTrue[settleExplore[settleTermFirst, "tx", {settleOk}][[2]], settleSound] &&
      MemberQ[settleExplore[settleNoDurability, "tx", {settleOk}][[3]], "durability"] &&
      !AllTrue[settleTransactionsOf[ok[[1]]],
        settleBatch[#[[1]], #[[2]], settleFirstTip] === settleView[Join[#[[1]], #[[2]]]] &] &&
      !AllTrue[settleResultsOf[ok[[1]]], settleRecovers[#[[1]], #[[2]], settleNoIdempotence] &] &&
      !AllTrue[settleExplore[settleRebuildAfterLost, "tx", {settleOk, settleLostPending}][[2]], settleSound]]];
settleFormsHold[ledgers_] := AllTrue[ledgers, settleIdentityAccepts[#, settleSpec] && settleIdentitySound[#] &];
settleHasClaim[ledgers_, test_] := AnyTrue[ledgers, Function[ledger,
  AnyTrue[settleClaimPositions[ledger], test[ledger[[#]]] &]]];
requireTrue["input identity, pair model with every form a node may send (an ordinary proposal with and without its identity, a continuation document to either path, a continuation built as an ordinary proposal): every outcome of both transactions, 651 states and 119 observable ledgers, all sound, every claim binding the identity of its predecessors' terminals and accepted by a reader that derives it; each of the 206 claims with its identity changed is refused by that reader, and a reader that takes a continuation claim's identity as written accepts one",
  Module[{all, tampered},
    settlePairModel[]; settleForms = True;
    all = settleExplore[settleSpec, "tx", settleAllOutcomes];
    tampered = Flatten[settleIdentityTampered /@ all[[2]], 1];
    Length[all[[1]]] == 651 && Length[all[[2]]] == 119 && all[[3]] === {} && AllTrue[all[[2]], settleSound] &&
      AllTrue[all[[2]], settleReaderAccepts[#, settleSpec] &] && settleFormsHold[all[[2]]] &&
      Length[tampered] == 206 && !AnyTrue[tampered, settleIdentityAccepts[#, settleSpec] &] &&
      AnyTrue[tampered, settleIdentityAccepts[#, settleIdentityBlind] &]]];
requireTrue["input identity, pair model with every form and every transaction landing: no ordinary proposal without its identity is admitted, which a first node that admits one breaks with a claim that binds no identity",
  Module[{spec, loose},
    settlePairModel[]; settleForms = True;
    spec = settleExplore[settleSpec, "tx", {settleOk}];
    loose = settleExplore[settleNoBindRequired, "tx", {settleOk}];
    Length[spec[[1]]] == 345 && settleFormsHold[spec[[2]]] &&
      !settleHasClaim[spec[[2]], #[[4, 1]] === "p" && Length[#[[4]]] == 4 &] && !settleFormsHold[loose[[2]]] &&
      settleHasClaim[loose[[2]], #[[4, 1]] === "p" && Length[#[[4]]] == 4 && #[[6]] === None &]]];
requireTrue["input identity, pair model with every form and every transaction landing: no continuation document is admitted by the ordinary path, which a first node that admits one there breaks with an unnamed claim of a continuation",
  Module[{spec, loose},
    settlePairModel[]; settleForms = True;
    spec = settleExplore[settleSpec, "tx", {settleOk}];
    loose = settleExplore[settleContinuationAsOrdinary, "tx", {settleOk}];
    !settleHasClaim[spec[[2]], #[[4, 1]] === "c" && #[[5]] == 0 &] && !settleFormsHold[loose[[2]]] &&
      settleHasClaim[loose[[2]], #[[4, 1]] === "c" && #[[5]] == 0 &]]];
requireTrue["input identity, pair model with every form and every transaction landing: each of the 98 claims with its document swapped for the other form (an ordinary proposal under a claim that names its transaction, a continuation under one that names none) is refused by a reader, which a reader that ignores the form breaks; a continuation built as an ordinary proposal binds the identity its node read before the terminal existed, and a reader refuses its claim",
  Module[{spec, swapped, held},
    settlePairModel[]; settleForms = True;
    spec = settleExplore[settleSpec, "tx", {settleOk}];
    swapped = Flatten[settleFormTampered /@ spec[[2]], 1];
    held = settleExplore[settleOrdinaryAsContinuation, "tx", {settleOk}];
    Length[swapped] == 98 && !AnyTrue[swapped, settleIdentityAccepts[#, settleSpec] &] &&
      AnyTrue[swapped, settleIdentityAccepts[#, settleFormBlind] &] &&
      settleHasClaim[held[[2]], #[[4, 1]] === "p" && #[[5]] > 0 &] && !settleFormsHold[held[[2]]]]];
requireTrue["continuation claim, chain model (3 tasks in a chain, task 1 held, every Result with a continuation): every outcome of both transactions, 408 states and 157 observable ledgers, all sound, every claim binding the identity of its predecessors' terminals and accepted by a reader through the settlement it names and refused by a reader without that exemption, and over 104 transactions the stale exemption of T2 equals the ordinary test on the ledger before T2",
  Module[{all, transactions},
    settleChainModel[];
    all = settleExplore[settleSpec, "tx", settleAllOutcomes];
    transactions = settleTransactionsOf[all[[1]]];
    Length[all[[1]]] == 408 && Length[all[[2]]] == 157 && all[[3]] === {} && AllTrue[all[[2]], settleSound] &&
      AllTrue[all[[2]], settleReaderAccepts[#, settleSpec] &] && settleFormsHold[all[[2]]] &&
      !AllTrue[all[[2]], settleReaderAccepts[#, settleReaderBlind] &] &&
      Length[transactions] == 104 && AllTrue[transactions, settleExemptionHolds[#, settleSpec] &]]];
requireTrue["continuation claim: exempting every event after the bound position admits a continuation that a preparation outside its T2 made stale",
  Module[{ledger},
    settleModel[{1, 2, 3}, {{}, {}, {}}, {}, {}, {"a", "b"}, True, False];
    ledger = {{"prep", 1}, {"prep", 2}, {"claim", 1, "a", {"p", 2, "a", 1, {}}, 0, {}},
      {"claim", 2, "b", {"p", 3, "b", 2, {}}, 0, {}},
      {"prep", 3}, {"res", 2, "b"}, {"term", 2, "b"}};
    !settleSecond["b", 2, {3, 4, {"c", 4, "b", 3}}, ledger, settleSpec][[2]] &&
      settleSecond["b", 2, {3, 4, {"c", 4, "b", 3}}, ledger, settleExemptAll][[2]]]];
requireTrue["continuation claim, fairness: with task 2 free and task 1 held, 83 states with no earlier proposal of another node beaten, which deciding Results before earlier proposals breaks (the share is checked over a fork with two nodes, below)",
  Module[{spec},
    settleFreePairModel[];
    spec = settleExplore[settleSpec, "tx", {settleOk}];
    Length[spec[[1]]] == 83 && spec[[3]] === {} && AllTrue[spec[[2]], settleSound] &&
      MemberQ[settleExplore[settleResultFirst, "tx", {settleOk}][[3]], "fairness"]]];
requireTrue["continuation claim, capacity between the transactions: one node of 1 slot whose Result for task 1 carries a continuation for task 2 may claim the free task 3 after T1 released its slot and before T2; 442 states, the slot never exceeded",
  Module[{spec},
    settleCapacityModel[];
    spec = settleExplore[settleSpec, "tx", {settleOk}];
    Length[spec[[1]]] == 442 && spec[[3]] === {} && AllTrue[spec[[2]], settleSound]]];
requireTrue["continuation claim, capacity between the transactions: a continuation admitted at T2 without its capacity test exceeds the slot",
  (settleCapacityModel[]; !AllTrue[settleExplore[settleNoCapacity, "tx", {settleOk}][[2]], settleSound])];
(* The arrival order of a continuation (§28.3): the first node decides a
   continuation only after every ordinary proposal that reached it before
   the Result, and where such proposals are still undecided at the package
   settlement transaction's tip and include one for the continuation's own
   task, or together need node capacity or run budget that admitting the
   continuation would leave short, the continuation is refused as busy
   (two earlier proposals: the enumeration after this one). One ordinary
   proposal P and one Result carrying a continuation C arrive in either
   order and are decided in any order after their arrivals, the
   continuation at T2 (the 6 schedules). Configurations: C's node of 1 or 2 slots with 0 up to all
   in use, a run budget of 1 or 2 with 0 up to all spent, weights 1 or 2,
   P of the same task or another, of C's node or another node of 1 slot, of
   C's budget or another budget of 1, each with 0 or 1 in use. Checks: a P
   that arrived first gets in every schedule what it gets when decided
   before C, and every count stays within its capacity; where both fit
   together, both are admitted in every schedule. Negative controls: the
   busy rule for the same task only, without its node half, without its
   budget half, and refusing a continuation for any earlier undecided
   proposal. *)
settleArrivalSameTaskOnly = "arrivalSameTaskOnly";
settleArrivalNodeOnly = "arrivalNodeOnly";
settleArrivalBudgetOnly = "arrivalBudgetOnly";
settleArrivalAnyEarlier = "arrivalAnyEarlier";
settleArrivalSchedules = Select[Permutations[{"aP", "aR", "dP", "dC"}],
  Position[#, "dP"][[1, 1]] > Position[#, "aP"][[1, 1]] && Position[#, "dC"][[1, 1]] > Position[#, "aR"][[1, 1]] &];
settleArrivalConfigs = Flatten[Table[{cap, used, budget, spent, wc, wp, sameNode, sameBudget, sameTask, otherUsed,
     otherSpent},
    {cap, 1, 2}, {used, 0, cap}, {budget, 1, 2}, {spent, 0, budget}, {wc, 1, 2}, {wp, 1, 2},
    {sameNode, {True, False}}, {sameBudget, {True, False}}, {sameTask, {True, False}},
    {otherUsed, 0, If[sameNode, 0, 1]}, {otherSpent, 0, If[sameBudget, 0, 1]}], 10];
settleArrivalRun[cfg_, schedule_, rule_] := Module[
  {cap = cfg[[1]], budget = cfg[[3]], wc = cfg[[5]], wp = cfg[[6]], sameNode = cfg[[7]], sameBudget = cfg[[8]],
    sameTask = cfg[[9]], used = cfg[[2]], spent = cfg[[4]], otherUsed = cfg[[10]], otherSpent = cfg[[11]],
    claimed = {}, arrivedR = False, earlier = False, decidedP = False, outP = None, outC = None, pUsed, pSpent,
    pTask, busy},
  pTask = If[sameTask, "c", "p"];
  Do[Which[
      event === "aP", earlier = !arrivedR,
      event === "aR", arrivedR = True,
      event === "dP", decidedP = True;
      pUsed = If[sameNode, used, otherUsed]; pSpent = If[sameBudget, spent, otherSpent];
      If[!MemberQ[claimed, pTask] && pUsed + wp <= If[sameNode, cap, 1] &&
          pSpent + wp <= If[sameBudget, budget, 1],
        outP = "claimed"; AppendTo[claimed, pTask];
        If[sameNode, used += wp, otherUsed += wp]; If[sameBudget, spent += wp, otherSpent += wp],
        outP = "refused"],
      event === "dC",
      busy = earlier && !decidedP && (rule === settleArrivalAnyEarlier || sameTask ||
          rule =!= settleArrivalSameTaskOnly && rule =!= settleArrivalBudgetOnly && sameNode &&
            used + wc + wp > cap ||
          rule =!= settleArrivalSameTaskOnly && rule =!= settleArrivalNodeOnly && sameBudget &&
            spent + wc + wp > budget);
      outC = Which[MemberQ[claimed, "c"] || used + wc > cap || spent + wc > budget, "refused", busy, "busy",
        True, AppendTo[claimed, "c"]; used += wc; spent += wc; "claimed"]],
    {event, schedule}];
  {outP, outC, used <= cap && spent <= budget && otherUsed <= 1 && otherSpent <= 1, earlier}];
(* What the earlier proposal gets when it is decided first, and whether both
   fit together at the start. *)
settleArrivalAlone[cfg_] := settleArrivalRun[cfg, {"aP", "dP", "aR", "dC"}, settleSpec][[1]];
settleArrivalRoom[cfg_] := !cfg[[9]] &&
  If[cfg[[7]], cfg[[2]] + cfg[[5]] + cfg[[6]] <= cfg[[1]],
    cfg[[2]] + cfg[[5]] <= cfg[[1]] && cfg[[10]] + cfg[[6]] <= 1] &&
  If[cfg[[8]], cfg[[4]] + cfg[[5]] + cfg[[6]] <= cfg[[3]],
    cfg[[4]] + cfg[[5]] <= cfg[[3]] && cfg[[11]] + cfg[[6]] <= 1];
settleArrivalFirst[cfgs_, rule_] := AllTrue[cfgs, Function[cfg, Module[{alone = settleArrivalAlone[cfg]},
    AllTrue[settleArrivalSchedules, Function[schedule, Module[{run = settleArrivalRun[cfg, schedule, rule]},
        run[[3]] && (!run[[4]] || run[[1]] === alone)]]]]]];
settleArrivalBoth[cfgs_, rule_] := AllTrue[Select[cfgs, settleArrivalRoom],
  Function[cfg, AllTrue[settleArrivalSchedules,
    settleArrivalRun[cfg, #, rule][[;; 2]] === {"claimed", "claimed"} &]]];
requireTrue["continuation claim, arrival order: over 1800 configurations and 6 schedules each, an ordinary proposal that reached the first node before the Result gets what it gets when decided before the continuation, whether it competes for the same task, the node's slots or the run budget, and with room for both, in 17 configurations, both are admitted in every schedule",
  Length[settleArrivalConfigs] == 1800 && Length[settleArrivalSchedules] == 6 &&
    Length[Select[settleArrivalConfigs, settleArrivalRoom]] == 17 &&
    settleArrivalFirst[settleArrivalConfigs, settleSpec] && settleArrivalBoth[settleArrivalConfigs, settleSpec]];
requireTrue["continuation claim, arrival order: a busy rule for the same task only, or without its node half or its budget half, lets a continuation take capacity that an earlier proposal reached first, and refusing a continuation for every earlier undecided proposal refuses one with room for both",
  !settleArrivalFirst[settleArrivalConfigs, settleArrivalSameTaskOnly] &&
    !settleArrivalFirst[settleArrivalConfigs, settleArrivalNodeOnly] &&
    !settleArrivalFirst[settleArrivalConfigs, settleArrivalBudgetOnly] &&
    !settleArrivalBoth[settleArrivalConfigs, settleArrivalAnyEarlier]];
(* Two earlier proposals (§28.3): the ordinary proposals that reached the
   first node before the Result and are still undecided at T2's tip are
   counted together, not one at a time. P1 and P2, for two other tasks,
   compete with the continuation C for one resource, the node's slots or
   the run budget, whose arithmetic is the same; P1 arrives before P2, the
   ordinary proposals are decided in their arrival order, and C is decided
   at T2 after the Result's arrival (30 schedules). Configurations: a
   capacity of 1 to 4 with 0 up to one less in use, weights 1 or 2 for C,
   P1 and P2 (80). Checks: each P that arrived before the Result gets what
   it gets when both are decided before C, every count within its
   capacity, and with room for all three, in 6 configurations, all three
   are admitted in every schedule. Negative control: the busy rule read per
   proposal (settleArrivalEach), which admits C where each earlier proposal
   alone would leave room for it but the two together do not, so that one
   of them is refused, in 13 configurations. *)
settleArrivalEach = "arrivalEach";
settleArrivalTwoSchedules = Select[Permutations[{"a1", "a2", "aR", "d1", "d2", "dC"}],
  Function[schedule, Module[{at = Position[schedule, #][[1, 1]] &},
    at["a1"] < at["a2"] && at["d1"] < at["d2"] && at["a1"] < at["d1"] && at["a2"] < at["d2"] &&
      at["aR"] < at["dC"]]]];
settleArrivalTwoConfigs = Flatten[Table[{cap, used, wc, w1, w2},
    {cap, 1, 4}, {used, 0, cap - 1}, {wc, 1, 2}, {w1, 1, 2}, {w2, 1, 2}], 4];
settleArrivalTwoRun[cfg_, schedule_, rule_] := Module[
  {cap = cfg[[1]], used = cfg[[2]], wc = cfg[[3]], w = {cfg[[4]], cfg[[5]]}, arrivedR = False,
    earlier = {False, False}, decided = {False, False}, out = {None, None}, outC = None, k, open, busy},
  Do[Which[
      event === "a1", earlier[[1]] = !arrivedR,
      event === "a2", earlier[[2]] = !arrivedR,
      event === "aR", arrivedR = True,
      event === "d1" || event === "d2",
      k = If[event === "d1", 1, 2]; decided[[k]] = True;
      If[used + w[[k]] <= cap, out[[k]] = "claimed"; used += w[[k]], out[[k]] = "refused"],
      event === "dC",
      open = Select[{1, 2}, earlier[[#]] && !decided[[#]] &];
      busy = If[rule === settleArrivalEach, AnyTrue[open, used + wc + w[[#]] > cap &],
        used + wc + Total[w[[open]]] > cap];
      outC = Which[used + wc > cap, "refused", busy, "busy", True, used += wc; "claimed"]],
    {event, schedule}];
  {out, outC, used <= cap, earlier}];
settleArrivalTwoFirst[rule_] := Select[settleArrivalTwoConfigs, Function[cfg, Module[
    {alone = settleArrivalTwoRun[cfg, {"a1", "a2", "d1", "d2", "aR", "dC"}, settleSpec][[1]]},
    !AllTrue[settleArrivalTwoSchedules, Function[schedule, Module[{run = settleArrivalTwoRun[cfg, schedule, rule]},
        run[[3]] && AllTrue[{1, 2}, !run[[4, #]] || run[[1, #]] === alone[[#]] &]]]]]]];
settleArrivalTwoRoom = Select[settleArrivalTwoConfigs, #[[2]] + #[[3]] + #[[4]] + #[[5]] <= #[[1]] &];
requireTrue["continuation claim, arrival order with two earlier proposals: over 80 configurations and 30 schedules each, every ordinary proposal that reached the first node before the Result gets what it gets when both are decided before the continuation, the busy rule counting the undecided earlier proposals together, and with room for all three, in 6 configurations, all three are admitted in every schedule",
  Length[settleArrivalTwoConfigs] == 80 && Length[settleArrivalTwoSchedules] == 30 &&
    Length[settleArrivalTwoRoom] == 6 && settleArrivalTwoFirst[settleSpec] === {} &&
    AllTrue[settleArrivalTwoRoom, Function[cfg, AllTrue[settleArrivalTwoSchedules,
      settleArrivalTwoRun[cfg, #, settleSpec][[;; 2]] === {{"claimed", "claimed"}, "claimed"} &]]]];
requireTrue["continuation claim, arrival order with two earlier proposals: the busy rule read per proposal admits a continuation that the two earlier proposals together leave no room for, and one of them is refused, in 13 configurations",
  Length[settleArrivalTwoFirst[settleArrivalEach]] == 13];
(* The node's physical slots across a hand-over (§28.4): a continuation's
   lease intent may take over the weight of the finishing task's lease
   while that lease is held by the node, its command has ended and its
   Result is prepared; the shared weight is counted once, and releasing
   either lease frees only the weight the other does not hold. A state is
   {finishing lease, continuation intent or lease, shared weight, an
   ordinary lease of another task, the node's used capacity, Result sent};
   the finishing lease is released at finality, which comes after T1 and
   before or after the continuation's answer, which comes after T2; the
   answer grants, refuses or never comes, and a granted claim may fail the
   node's verification. At every state the node may crash and reopen its
   slot ledger, which recounts its used capacity. Configurations: slots
   1 or 2, finishing weight up to the slots, continuation weight 1 or 2,
   the other task of weight 1. Negative controls: shared weight counted
   twice (settleLeaseTwice), freed with a refused continuation
   (settleLeaseFreeShared), and no hand-over (settleLeaseNoHandOver). *)
settleLeaseTwice = "leaseTwice";
settleLeaseFreeShared = "leaseFreeShared";
settleLeaseNoHandOver = "leaseNoHandOver";
settleLeaseHeld[x_] := MemberQ[{"intent", "sent", "granted", "confirmed", "running", "held"}, x];
settleLeaseShared[st_] := If[st[[1]] =!= "released" && settleLeaseHeld[st[[2]]], st[[3]], 0];
settleLeaseTruth[st_, cfg_] := If[st[[1]] =!= "released", cfg[[2]], 0] + If[settleLeaseHeld[st[[2]]], cfg[[3]], 0] +
  If[settleLeaseHeld[st[[4]]], cfg[[4]], 0] - settleLeaseShared[st];
settleLeaseCount[st_, cfg_, rule_] := settleLeaseTruth[st, cfg] + If[rule === settleLeaseTwice, settleLeaseShared[st], 0];
settleLeaseRunning[st_, cfg_] := If[st[[1]] === "running", cfg[[2]], 0] + If[st[[2]] === "running", cfg[[3]], 0] +
  If[st[[4]] === "running", cfg[[4]], 0];
settleLeaseReleaseNext[st_, cfg_, rule_] := {st[[1]], "released", 0, st[[4]],
  st[[5]] - cfg[[3]] + If[rule === settleLeaseFreeShared, 0, settleLeaseShared[st]], st[[6]]};
settleLeaseStep[st_, cfg_, rule_] := Module[{fin = st[[1]], next = st[[2]], shared = st[[3]], other = st[[4]],
    used = st[[5]], sent = st[[6]], succ = {}, s},
  If[fin === "running", AppendTo[succ, {"ended", next, shared, other, used, sent}]];
  If[fin === "ended" && next === None && !sent,
    s = Min[cfg[[2]], cfg[[3]]];
    If[rule =!= settleLeaseNoHandOver && used + cfg[[3]] - s <= cfg[[1]],
      AppendTo[succ, {fin, "intent", s, other, used + cfg[[3]] - s, sent}]];
    If[used + cfg[[3]] <= cfg[[1]], AppendTo[succ, {fin, "intent", 0, other, used + cfg[[3]], sent}]]];
  If[fin === "ended" && !sent, AppendTo[succ, {fin, If[next === "intent", "sent", next], shared, other, used, True}]];
  If[sent && fin === "ended",
    AppendTo[succ, {"released", next, 0, other, used - cfg[[2]] + settleLeaseShared[st], sent}]];
  If[next === "sent" || next === "granted",
    AppendTo[succ, {fin, If[next === "sent", "granted", "confirmed"], shared, other, used, sent}];
    AppendTo[succ, settleLeaseReleaseNext[st, cfg, rule]]];
  If[next === "confirmed", AppendTo[succ, {fin, "running", shared, other, used, sent}]];
  If[next === "running", AppendTo[succ, settleLeaseReleaseNext[st, cfg, rule]]];
  If[other === None && used + cfg[[4]] <= cfg[[1]], AppendTo[succ, {fin, next, shared, "held", used + cfg[[4]], sent}]];
  If[other === "held", AppendTo[succ, {fin, next, shared, "running", used, sent}]];
  If[other === "held" || other === "running", AppendTo[succ, {fin, next, shared, "released", used - cfg[[4]], sent}]];
  AppendTo[succ, ReplacePart[st, 5 -> settleLeaseCount[st, cfg, rule]]];
  succ];
settleLeaseExplore[cfg_, rule_] := Module[{all = {{"running", None, 0, None, cfg[[2]], False}}, frontier, next},
  frontier = all;
  While[frontier =!= {},
    next = Complement[Union[Flatten[settleLeaseStep[#, cfg, rule] & /@ frontier, 1]], all];
    all = Union[all, next]; frontier = next];
  all];
settleLeaseHolds[states_, cfg_, rule_] := AllTrue[states, #[[5]] == settleLeaseTruth[#, cfg] &&
    settleLeaseCount[#, cfg, rule] <= cfg[[1]] && settleLeaseRunning[#, cfg] <= cfg[[1]] &&
    !(#[[1]] === "running" && #[[2]] === "running") &];
settleLeaseConfigs = Flatten[Table[{slots, finishing, successor, 1}, {slots, 1, 2}, {finishing, 1, slots},
  {successor, 1, 2}], 2];
requireTrue["lease hand-over, node slots: in all 6 configurations (21, 7, 70, 42, 33 and 21 states) every state of the node, every crash and reopen included, keeps its used capacity equal to the weight its leases hold with shared weight counted once and within its slots, and never runs two commands on shared weight; a one-slot node hands its slot over, runs its continuation and holds 1 throughout, and without the hand-over it never sends one",
  Module[{counts},
    counts = Table[Module[{states = settleLeaseExplore[cfg, settleSpec]},
        If[settleLeaseHolds[states, cfg, settleSpec], Length[states], 0]], {cfg, settleLeaseConfigs}];
    counts === {21, 7, 70, 42, 33, 21} &&
      MemberQ[settleLeaseExplore[{1, 1, 1, 1}, settleSpec], {_, "running", _, _, 1, _}] &&
      AllTrue[settleLeaseExplore[{1, 1, 1, 1}, settleSpec], #[[5]] <= 1 &] &&
      !MemberQ[settleLeaseExplore[{1, 1, 1, 1}, settleLeaseNoHandOver], {_, "sent", __}]]];
requireTrue["lease hand-over, node slots: over the one-slot node's states, the count with shared weight counted twice exceeds the slot where the hand-over is legal, so a slot ledger counting that way would refuse it, and shared weight freed with a refused continuation lets a second lease exceed the slot",
  !settleLeaseHolds[settleLeaseExplore[{1, 1, 1, 1}, settleSpec], {1, 1, 1, 1}, settleLeaseTwice] &&
    AnyTrue[settleLeaseExplore[{1, 1, 1, 1}, settleLeaseFreeShared], settleLeaseTruth[#, {1, 1, 1, 1}] > 1 &]];
(* A node that gets no answer for its Result settles it from the signed
   ledger (§28.3): the Result by its acceptance and the decision of its
   attempt that follows it and names it (here the terminal; the model has no
   retries), its continuation by the claim that names the Result's package
   settlement or by the refusal event that binds it, and otherwise as not
   admitted once the ledger holds that package settlement. Checked over the
   pair model with every outcome of both transactions, the first node
   stopping in any state: the node settles a Result exactly where the
   acceptance and its decision are in the ledger, never one the ledger does
   not accept; every Result whose acceptance is durable can be settled, and
   a continuation is decided once its package settlement is in the ledger;
   in every state where the first node may still admit a continuation (its
   Result queued or between its transactions, or a pending push carrying
   its claim) the node's rule holds it, and no continuation is both claimed
   and refused. Negative controls: settling on the acceptance alone, which
   breaks only the rule's own condition (the decision is the conservative
   half: the first node answers on the acceptance), and releasing the
   continuation at the terminal (settleReleaseAtFirst). The run seal, which
   also releases a continuation, is not modelled, and neither is a terminal
   that carries its package's outcome itself, after which no package
   settlement follows: every task here has a package settlement of its
   own. Settling on the acceptance alone differs from the rule by
   definition, since the model has no retries and every acceptance is
   followed by its terminal; that control shows only that the rule's
   condition is not vacuous. *)
settleAcceptanceAlone = "acceptanceAlone";
settleReleaseAtFirst = "releaseAtFirst";
settleNodeSettlesResult[ledger_, task_, node_, rule_] := Module[
  {at = Flatten[Position[ledger, {"res", task, node}, {1}]]},
  at =!= {} && (rule === settleAcceptanceAlone || MemberQ[Drop[ledger, First[at]], {"term", task, node}])];
settleNodeContinuation[ledger_, finished_, node_, doc_, rule_] := Which[
  AnyTrue[settleClaims[ledger], #[[3]] === node && #[[4]] === doc && #[[5]] > 0 &&
      ledger[[#[[5]]]] === {"settle", finished, node} &], "granted",
  MemberQ[ledger, {"refuse", _, node, doc}], "refused",
  MemberQ[ledger, If[rule === settleReleaseAtFirst, {"term", finished, node}, {"settle", finished, node}]],
  "released",
  True, "held"];
settleSubmissions[states_] := Union[Flatten[Table[Join[
    {#[[3]], #[[2]], #[[4, 3]]} & /@ Select[state[[2]], #[[1]] === "result" && #[[4]] =!= None &],
    {#[[2]], #[[1]], #[[3, 3]]} & /@ Select[state[[8]], #[[3]] =!= None &]], {state, states}], 1]];
settleResultPairs[ledger_] := {#[[2]], #[[3]]} & /@ Select[ledger, #[[1]] === "res" &];
settleLedgerResultExact[observed_, rule_] := AllTrue[observed, Function[ledger,
  AllTrue[settleResultPairs[ledger],
    settleNodeSettlesResult[ledger, #[[1]], #[[2]], rule] === MemberQ[ledger, {"term", #[[1]], #[[2]]}] &]]];
settleLedgerResultAccepted[observed_, subs_, rule_] := AllTrue[observed, Function[ledger,
  AllTrue[subs, !settleNodeSettlesResult[ledger, #[[1]], #[[2]], rule] ||
    MemberQ[ledger, {"res", #[[1]], #[[2]]}] &]]];
settleLedgerLive[states_, subs_] := AllTrue[states, Function[state, Module[{ledger = state[[1]]},
  AllTrue[settleResultPairs[ledger], settleNodeSettlesResult[ledger, #[[1]], #[[2]], settleSpec] &] &&
    AllTrue[subs, !MemberQ[ledger, {"settle", #[[1]], #[[2]]}] ||
      settleNodeContinuation[ledger, #[[1]], #[[2]], #[[3]], settleSpec] =!= "held" &]]]];
settleUndecidedOf[state_] := Join[
  {#[[3]], #[[2]], #[[4, 3]]} & /@ Select[state[[2]], #[[1]] === "result" && #[[4]] =!= None &],
  {#[[2]], #[[1]], #[[3, 3]]} & /@ Select[state[[8]], #[[3]] =!= None &],
  Flatten[Table[Module[{events = chain},
      ({events[[1, 2]], #[[3]], #[[4]]} & /@ Select[events, #[[1]] === "claim" && #[[5]] > 0 &])],
    {chain, Join[state[[7]], If[ListQ[state[[5]]], {state[[5, 2]]}, {}]]}], 1]];
settleLedgerReleaseSafe[states_, rule_] := AllTrue[states, Function[state,
  AllTrue[settleUndecidedOf[state],
    settleNodeContinuation[state[[1]], #[[1]], #[[2]], #[[3]], rule] === "held" &] &&
  AllTrue[settleClaims[state[[1]]], !MemberQ[state[[1]], {"refuse", _, #[[3]], #[[4]]}] &]]];
requireTrue["settlement from the ledger, pair model with every outcome of both transactions (213 states, 77 observable ledgers, 2 continuation documents): a node settles its Result exactly where the ledger shows its acceptance and the terminal that names it, and none the ledger does not accept; in every state every Result whose acceptance is durable can be settled and every continuation whose package settlement is in the ledger is decided; in the 12 states where the first node may still admit a continuation the node's rule holds it, and no continuation is both claimed and refused",
  Module[{all, subs},
    settlePairModel[];
    all = settleExplore[settleSpec, "tx", settleAllOutcomes];
    subs = settleSubmissions[all[[1]]];
    Length[all[[1]]] == 213 && Length[all[[2]]] == 77 && Length[subs] == 2 &&
      Length[Select[all[[1]], settleUndecidedOf[#] =!= {} &]] == 12 &&
      settleLedgerResultExact[all[[2]], settleSpec] && settleLedgerResultAccepted[all[[2]], subs, settleSpec] &&
      settleLedgerLive[all[[1]], subs] && settleLedgerReleaseSafe[all[[1]], settleSpec]]];
requireTrue["settlement from the ledger, pair model: settling a Result on its acceptance alone, which differs from the rule by definition, settles it in the 16 observable ledgers where its attempt is not yet decided, and releasing a continuation at its Result's terminal releases one the first node may still admit",
  Module[{all},
    settlePairModel[];
    all = settleExplore[settleSpec, "tx", settleAllOutcomes];
    Length[Select[all[[2]], Function[ledger, AnyTrue[settleResultPairs[ledger],
        settleNodeSettlesResult[ledger, #[[1]], #[[2]], settleAcceptanceAlone] &&
          !settleNodeSettlesResult[ledger, #[[1]], #[[2]], settleSpec] &]]]] == 16 &&
      !settleLedgerResultExact[all[[2]], settleAcceptanceAlone] &&
      !settleLedgerReleaseSafe[all[[1]], settleReleaseAtFirst]]];
(* A node MAY settle a continuation as refused where the ledger shows that
   its claim can no longer be admitted (§28.3): no claim binds it and a
   dependency event of its own follows its bound position. Read at a head,
   which every state's ledger is, the rule never refuses one the first node
   may still admit; read from a prefix that ends inside a package settlement
   transaction, after its preparation and just before its claim, the same
   rule refuses every continuation that claim admits, which is why the text
   allows it only at a head. A node refused so proposes as usual while the
   claim has no runner: the first node's pickup deadline releases it and
   the attempt is lost. *)
settleDerivedRefusal[ledger_, node_, doc_] := doc[[1]] === "c" &&
  !AnyTrue[settleClaims[ledger], #[[3]] === node && #[[4]] === doc &] && settleStale[doc[[4]], doc[[2]], ledger, 0];
settleClaimPrefixes[ledgers_] := Flatten[Table[Table[If[ledger[[a, 1]] === "claim" && Length[ledger[[a]]] >= 5 &&
    ledger[[a, 5]] > 0, {{Take[ledger, a - 1], ledger[[a]]}}, {}], {a, Length[ledger]}], {ledger, ledgers}], 2];

requireTrue["settlement from the ledger, pair model: a continuation settled as refused where the ledger read at a head shows that its claim can no longer be admitted is refused in none of the 12 states where the first node may still admit it",
  Module[{},
    settlePairModel[];
    settleDerivedExplored = settleExplore[settleSpec, "tx", settleAllOutcomes];
    Length[Select[settleDerivedExplored[[1]], settleUndecidedOf[#] =!= {} &]] == 12 &&
      NoneTrue[settleDerivedExplored[[1]], Function[state, AnyTrue[settleUndecidedOf[state],
        settleDerivedRefusal[state[[1]], #[[2]], #[[3]]] &]]]]];

requireTrue["settlement from the ledger, pair model, negative control: read from the 8 prefixes that end inside a package settlement transaction just before a continuation's claim, the same rule refuses all 8 continuations that claim admits",
  Module[{partial = settleClaimPrefixes[settleDerivedExplored[[2]]]},
    Length[partial] == 8 && AllTrue[partial, settleDerivedRefusal[#[[1]], #[[2, 3]], #[[2, 4]]] &]]];
(* The share rule with tasks no node claims (§28.3): the explored models
   above hold only tasks a node can claim, so the naming decision of T2 is
   enumerated on its own. A node of two ("n1", "n2") finishes a task whose
   settlement makes ready none, one or two claimable tasks ("b", "d"), with
   or without a first-only stage ("f", as a release build's publication)
   and a virtual task ("v"); none, one or two claimable tasks ("a", "c") are
   ready already; the node's feed may lag, so that it sees none of the
   readied tasks ready. The share is chooseFrontierShare's: of the ready
   claimable tasks in order, the one at rank * tasks / nodes. The first node
   admits a claimable task that is the one claimable task made ready or the
   node's share; the node names the one claimable task made ready where its
   feed shows it, and otherwise its share of what its feed shows. Checks:
   no first-only, virtual or already-ready task other than the node's share
   is admitted; the task the node names is admitted in every configuration
   without lag where it has one, the release-build ones (only "f" made
   ready) included; with lag, wherever the node's share agrees with the
   first node's. Negative controls: the earlier either-or rule counting
   every task made ready (settleShareOld), admitting any ready task
   (settleShareAnyReady), and the either-or rule counting only claimable
   tasks (settleShareEither). Preparation is not in the enumeration: every
   task here is prepared by the settlement or before. *)
settleShareOld = "shareOld";
settleShareAnyReady = "shareAnyReady";
settleShareEither = "shareEither";
settleShareConfigs = Flatten[Table[{readied, firstOnly, virtual, ready, node, lag},
    {readied, {{}, {"b"}, {"d"}, {"b", "d"}}}, {firstOnly, {False, True}}, {virtual, {False, True}},
    {ready, {{}, {"a"}, {"c"}, {"a", "c"}}}, {node, {"n1", "n2"}}, {lag, {False, True}}], 5];
settleShareOf[node_, pool_] := If[pool === {}, None,
  pool[[Floor[(Position[{"n1", "n2"}, node][[1, 1]] - 1) Length[pool] / 2] + 1]]];
settleSharePool[cfg_] := Sort[Join[cfg[[1]], cfg[[4]]]];
settleShareAdmits[cfg_, task_, rule_] := Module[{pool = settleSharePool[cfg], readied = cfg[[1]], all},
  all = Sort[Join[readied, If[cfg[[2]], {"f"}, {}], If[cfg[[3]], {"v"}, {}]]];
  MemberQ[pool, task] && Which[
    rule === settleShareAnyReady, True,
    rule === settleShareOld, If[Length[all] == 1, task === all[[1]], task === settleShareOf[cfg[[5]], pool]],
    rule === settleShareEither,
    If[Length[readied] == 1, task === readied[[1]], task === settleShareOf[cfg[[5]], pool]],
    True, Length[readied] == 1 && task === readied[[1]] || task === settleShareOf[cfg[[5]], pool]]];
settleShareNamed[cfg_] := If[!cfg[[6]] && Length[cfg[[1]]] == 1, cfg[[1, 1]],
  settleShareOf[cfg[[5]], If[cfg[[6]], Sort[cfg[[4]]], settleSharePool[cfg]]]];
settleShareFair[cfgs_, rule_] := AllTrue[cfgs, Function[cfg, AllTrue[{"a", "b", "c", "d", "f", "v"}, Function[task,
  !settleShareAdmits[cfg, task, rule] ||
    !MemberQ[{"f", "v"}, task] && (MemberQ[cfg[[1]], task] && Length[cfg[[1]]] == 1 ||
      task === settleShareOf[cfg[[5]], settleSharePool[cfg]])]]]];
settleShareCarries[cfgs_, rule_] := AllTrue[Select[cfgs, !#[[6]] && settleSharePool[#] =!= {} &],
  settleShareAdmits[#, settleShareNamed[#], rule] &];
settleShareLagged[cfgs_, rule_] := AllTrue[Select[cfgs, #[[6]] && Length[#[[1]]] == 1 &&
    settleShareNamed[#] =!= None && settleShareNamed[#] === settleShareOf[#[[5]], settleSharePool[#]] &],
  settleShareAdmits[#, settleShareNamed[#], rule] &];
requireTrue["share rule with first-only and virtual tasks: over 256 configurations no first-only or virtual task is admitted and a task already ready only as the node's own share; the task the node names is admitted in all 120 configurations without lag where it names one, the 12 where a release build's settlement makes ready only a first-only stage included, and in the 28 lagging configurations where its share agrees with the first node's",
  Length[settleShareConfigs] == 256 &&
    Length[Select[settleShareConfigs, !#[[6]] && settleSharePool[#] =!= {} &]] == 120 &&
    Length[Select[settleShareConfigs, !#[[6]] && #[[1]] === {} && #[[2]] && settleSharePool[#] =!= {} &]] == 12 &&
    Length[Select[settleShareConfigs, #[[6]] && Length[#[[1]]] == 1 && settleShareNamed[#] =!= None &&
      settleShareNamed[#] === settleShareOf[#[[5]], settleSharePool[#]] &]] == 28 &&
    settleShareFair[settleShareConfigs, settleSpec] && settleShareCarries[settleShareConfigs, settleSpec] &&
    settleShareLagged[settleShareConfigs, settleSpec]];
requireTrue["share rule with first-only and virtual tasks: the earlier either-or rule counting every task made ready admits no task at all where a release build's settlement makes ready only its first-only stage, admitting any ready task takes another node's share, and the either-or rule counting only claimable tasks refuses a lagging node's share",
  !AnyTrue[Select[settleShareConfigs, #[[1]] === {} && #[[2]] && !#[[3]] &], Function[cfg,
      AnyTrue[{"a", "b", "c", "d", "f", "v"}, settleShareAdmits[cfg, #, settleShareOld] &]]] &&
    !settleShareCarries[settleShareConfigs, settleShareOld] &&
    !settleShareFair[settleShareConfigs, settleShareAnyReady] &&
    !settleShareLagged[settleShareConfigs, settleShareEither]];
(* The share over a fork with two nodes (§28.3): node a holds task 1, whose
   package settlement makes tasks 2 and 3 ready, and node b is idle; every
   Result carries a continuation. The exploration covers its first nine
   levels (375 states), after which every state holds task 1's package
   settlement, so it holds every package settlement transaction of task 1,
   the one settlement of the model that makes two tasks ready while another
   node waits, and the 39 continuations of tasks 2 and 3 admitted by then.
   Checked on every admitted continuation, from the ledger before
   its transaction and the transaction's own events, not from the naming
   rule: its task is not one that the share at the transaction's tip
   assigns to another node and not to its own, unless it is the one task
   the transaction makes ready, which no node could propose before it.
   Negative control: a continuation naming any ready task takes b's share.
   The one task made ready is admitted even where the share assigns it to
   another node: in the share enumeration above, 40 pairs of a
   configuration and a task. *)
settleForkShareCarry[rule_] := (settleForkModel[];
  settleExploreLevels[settleExploreBegin[], rule, "tx", {settleOk}, 9]);
settleForkAdmitted[states_, rule_] := Flatten[Table[Module[
    {second = settleSecond[item[[1]], item[[2]], item[[3]], state[[1]], rule]},
    If[item[[3]] =!= None && second[[2]], {{state[[1]], second[[1]], item}}, {}]],
  {state, states}, {item, state[[8]]}], 2];
settleForkShareTaken[tx_] := Module[{ledger = tx[[1]], events = tx[[2]], node = tx[[3, 1]], task = tx[[3, 3, 1]],
    tip, readied},
  tip = Join[ledger, Select[events, #[[1]] =!= "claim" &]];
  readied = #[[2]] & /@ Select[events, #[[1]] === "prep" &];
  !(readied === {task} && !MemberQ[settleFree[ledger], task]) &&
    AnyTrue[DeleteCases[settleNodes, node], settleShare[#, tip] === task && settleShare[node, tip] =!= task &]];
settleShareOtherNode[node_] := If[node === "n1", "n2", "n1"];
settleShareTakenAlone = Select[Flatten[Table[{cfg, task}, {cfg, settleShareConfigs}, {task, {"a", "b", "c", "d"}}],
    1], Function[pair, Module[{cfg = pair[[1]], task = pair[[2]], pool = settleSharePool[pair[[1]]]},
    settleShareAdmits[cfg, task, settleSpec] && task =!= settleShareOf[cfg[[5]], pool] &&
      task === settleShareOf[settleShareOtherNode[cfg[[5]]], pool]]]];
requireTrue["share over a fork with two nodes: in the first nine levels (375 states, task 1's package settlement in every state after them), no admitted continuation, of 40, takes a task that the share assigns to another node and not to its own unless its transaction makes that task alone ready, which no node could propose before; in the share enumeration the 40 pairs of a configuration and an admitted task that is the other node's share and not the node's own are all the one task made ready, not ready before",
  Module[{carry = settleForkShareCarry[settleSpec], admitted},
    admitted = settleForkAdmitted[carry[[1]], settleSpec];
    Length[carry[[1]]] == 375 && AllTrue[carry[[2]], MemberQ[#[[1]], {"settle", 1, _}] &] &&
      Length[admitted] == 40 && !AnyTrue[admitted, settleForkShareTaken] &&
      Length[settleShareTakenAlone] == 40 &&
      AllTrue[settleShareTakenAlone, #[[1, 1]] === {#[[2]]} && !MemberQ[#[[1, 4]], #[[2]]] &]]];
requireTrue["share over a fork with two nodes: a continuation naming any ready task takes the idle node's share",
  AnyTrue[settleForkAdmitted[settleForkShareCarry[settleAnyName][[1]], settleAnyName], settleForkShareTaken]];
(* The join model in five parts, one breadth-first exploration continued
   from part to part (settleJoinCarry), each part checking the states and
   observable ledgers first reached at its levels: 227 and 173 at levels 0
   to 7, then 90 and 50 at level 8, 180 and 40 at level 9, 240 and 100 at
   level 10, and 100 and none after, so the parts hold the 837 states and
   363 ledgers of the whole model, each once, and check each as the whole
   model's single check did. *)
settleJoinCarry = {};
settleJoinChecked = {};
settleJoinPart[levels_] := Module[{fresh},
  settleJoinCarry = settleExploreLevels[settleJoinCarry, settleSpec, "tx", {settleOk}, levels];
  fresh = Complement[settleJoinCarry[[3]], settleJoinChecked];
  settleJoinChecked = settleJoinCarry[[3]];
  {Length[settleJoinCarry[[1]]], Length[fresh], settleJoinCarry[[4]] === {} && AllTrue[fresh, settleSound] &&
    AllTrue[fresh, settleReaderAccepts[#, settleSpec] &] && settleFormsHold[fresh]}];
requireTrue["settlement transactions, join model (tasks 1 and 2 held by the two nodes, task 3 after both, every Result with a continuation), part 1 of 5, levels 0 to 7: 227 states and 173 observable ledgers, all sound, every claim binding the identity of both predecessors' terminals and accepted by a reader",
  (settleJoinModel[]; settleJoinCarry = settleExploreBegin[]; settleJoinChecked = {};
    settleJoinPart[7] === {227, 173, True})];
requireTrue["settlement transactions, join model, part 2 of 5, level 8: 90 more states (317) and 50 more observable ledgers (223), all sound, every claim binding the identity of both predecessors' terminals and accepted by a reader",
  settleJoinPart[1] === {317, 50, True}];
requireTrue["settlement transactions, join model, part 3 of 5, level 9: 180 more states (497) and 40 more observable ledgers (263), all sound, every claim binding the identity of both predecessors' terminals and accepted by a reader",
  settleJoinPart[1] === {497, 40, True}];
requireTrue["settlement transactions, join model, part 4 of 5, level 10: 240 more states (737) and 100 more observable ledgers (363), all sound, every claim binding the identity of both predecessors' terminals and accepted by a reader",
  settleJoinPart[1] === {737, 100, True}];
requireTrue["settlement transactions, join model, part 5 of 5, the levels after 10: 100 more states and no further ledger, the exploration exhausted at the whole model's 837 states and 363 observable ledgers",
  settleJoinPart[Infinity] === {837, 0, True} && settleJoinCarry[[2]] === {} &&
    Length[settleJoinCarry[[3]]] == 363 && Length[settleJoinChecked] == 363];
(* Model of the design's prediction, not a measurement: publication 0.21 s
   measured (above), record 2/25 s assumed by the design (DESIGN-HISTORY.md,
   2026-12-16, overlapping publication commands), no preparing write. *)
requireTrue["distributed six, model with an assumed record of 2/25 s and no preparing write: three consumer publications and records before and after overlap",
  Module[{publication = 21/100, record = 2/25},
    3 (publication + record) == 87/100 && publication + 3 record == 9/20]];
Print["Owner lane checks: ", laneCount, " owners; 1 <= publications <= ",
  laneMaximumPackageCount, ", preparations in {0,1}, durations in {1,2}."];

(* Dependency-scoped claim admission (SPEC.md section 28.3). A run has a fixed
   task DAG (config[[1]]: the predecessors of each task), tasks that need a
   preparation event before a claim (config[[2]]), the slots each node
   enforces itself (config[[3]]), one run budget (config[[4]]) and the
   capacity the first node admitted each node with (config[[5]]); every weight
   is 1. A task is waiting (-2), ready (-1), claimed by node k (k) or terminal
   (9). The ledger is a list of events {kind, task, node, proposal}, positions
   1 to its length; 0 names no task, node or proposal. A position stands for
   the object identifier of a signed ledger record: a proposal names one it
   has read, or one of no ledger of this run (-1), which this ledger never
   mints; no proposal can name a record not yet signed, so none is bound
   beyond the head. A proposal is {task, node, bound, tip, epoch, prepared,
   state}; its identity is its index in the list of proposals. The first node
   decides one proposal at a time, in the engine's order: it looks the
   proposal's identity up among its claims and written refusals and answers a
   proposal found there as before, refuses as stale where a dependency follows
   the bound position, then validates against the current state. The rule
   under test ("new" or a broken variant) decides with its own view of the
   dependencies, the claims and the refusals; the properties use one canonical
   scan of the ledger: the dependencies of a claim of t by n are every event
   naming t except a refusal, every membership event naming n, and run
   stopping. Every decision must give a signed answer; refuse as stale where a
   dependency follows the bound position or the position is not one (the
   text's MUST), the preparation the first node signs at its decision
   included, since it is written before the answer; admit, where no dependency
   follows, every proposal a refreshed one would be admitted for (the text's
   MUST for a signed run); write any other decline, under a reason that
   validation on the current state gives, and refuse a proposal in writing at
   most once; agree with the old rule at the bound head; answer an admitted
   proposal delivered again with its receipt and one refused in writing with
   that refusal, answer no other proposal with them, and never admit a refused
   proposal; admit only what a proposal refreshed at the head would get from
   the old rule, keeping one claim per task, node capacity and the run budget;
   write each written refusal as an event; leave a ledger whose every claim a
   reader accepts (no earlier claim or refusal of its task binds its proposal
   ID with another proposal, its bound position is one before it, no earlier
   refusal event binds its proposal, and no dependency event lies between);
   and never let the node's feed rule settle an admitted proposal as refused.
   Apart from the decisions, no state may hold more claims than a node's
   admitted capacity or the run budget; a capacity decrease never falls below
   the node's claims (a schedule tries one). Reader cases check each of the
   reader's tests on a ledger no conforming writer leaves; the ID, position
   and refusal tests can be observed only there, since in the search a
   decision property fires first. Removing every node-capacity check at once
   (the decision's, the admission property and the invariant) leaves only the
   schedules' outcomes and the count assertion to reject it. A restart,
   allowed once any proposal is decided, rebuilds the marks and the index of
   claims and refusals from the ledger, so it changes nothing the rule reads;
   five variants model restarts that do not, three a lookup keyed or ordered
   otherwise, and one declines in writing every proposal bound to an earlier
   position. Twenty-four broken variants are run through scripted schedules
   (the cases of vector 56) and through the search. Each must fail at least
   two schedules and, with each property that rejected it switched off, still
   fail at least one. Eleven variants reach a safety or permanence property:
   an admission a refreshed proposal would not get, a capacity exceeded, a
   claim a reader rejects, a refused proposal admitted later or refused twice,
   or one proposal's answer given to another. The others are rejected by the
   text's MUSTs and conventions, and their real consequence lies outside the
   model or its depths: lookup-refusals-only, lookup-after-stale and
   restart-forgets-claims answer an admitted proposal with a signed refusal,
   so its node would release the lease of a claim it holds;
   node-mark-only-dropped, task-mark-only-dropped, restart-forgets-marks and
   restart-forgets-node-marks give no signed answer where the text gives a
   stale refusal, so the node's lease stays held until a later dependency
   event; refusal-is-dependency, inverted-dependencies, restart-floor and
   decline-earlier refuse what the text admits, so the run loses progress (two
   nodes declining each other in writing admit nothing);
   claim-not-task-dependency and stop-not-run-dependency are conventional:
   they refuse either way and differ in the reason and a ledger write only. In
   the search, these two, lookup-refusals-only and restart-forgets-claims are
   rejected by one property, since nothing else follows from them in the
   model. A decision writes its event and gives its answer at once, so a crash
   between the two is a lost answer and a restart (two schedules); an answer
   sent before its event is durable is excluded by the order the text and the
   engine keep and is not modelled, and the search allows one restart. The
   canonical scan is the text's list, independent of every rule; a scan that
   followed the rule under test could not reject a rule that changes the list
   consistently, so the schedules' outcomes, written from vector 56, are the
   second oracle. The search's depth margins: restart-floor is rejected in B
   at 6 and in A at 5, restart-forgets-refusals in A at 6 and in C at 4,
   restart-forgets-claims at 4; the schedules do not depend on depth. The same
   model in Python, kept outside the repository with this check's results,
   counts the same states and outcomes. Finite enumeration below is evidence
   for small cases, not a proof for all runs. *)
(* 0: the committed depths, whose state and outcome counts are asserted. A
   positive value lowers every depth by that much, for an interpreter run of
   the whole logic; the counts and the search's rejections are then not
   asserted, and a reduction that leaves a run no depth fails. *)
claimDepthReduction = 0;
claimWaiting = -2;
claimReady = -1;
claimTerminal = 9;
claimInflight = 0;
claimAccepted = 1;
claimWrittenState = 2;
claimDerived = 3;
claimAdmit = "admit";
claimStale = "stale";
claimWritten = "written";
claimError = "error";
claimNone = "none";
claimPrepareEffect = "prepare";
claimBudgetEffect = "budget";
claimNodeCapacityEffect = "node capacity";
claimAgainEffect = "again";
claimOldRule = "old";
claimNewRule = "new";
claimClaimKind = "claim";
claimRefuseKind = "refuse";
claimTerminalKind = "term";
claimPrepareKind = "prep";
claimMemberKind = "member";
claimStopKind = "stop";
claimOtherKind = "other";
claimDecisionTag = "claimDecision";
claimHandleTag = "claimHandle";
claimViolationTag = "claimViolation";
claimSearchTag = "claimSearch";
claimPassResult = "pass";
claimMaximumInflight = 2;
claimStatus = 1; claimTip = 2; claimPrepared = 3; claimEpoch = 4; claimDraining = 5;
claimCapacity = 6; claimStopping = 7; claimLedger = 8; claimProposals = 9; claimRestart = 10;
claimUsed = 11;
claimUsedEpoch = 1; claimUsedCapacity = 2; claimUsedOther = 3; claimUsedRestart = 4; claimUsedForeign = 5;
claimReachedNames = {"later-head admission", "stale task", "stale membership", "stale run",
  "stale position", "stale preparation", "written budget", "written node capacity", "restart",
  "successor admitted", "written again", "admitted again"};
claimBrokenRules = {"no-node-dependency", "no-task-dependency", "no-capacity",
  "node-mark-only-dropped", "task-mark-only-dropped", "no-run-dependency",
  "derived-capacity-refusal", "head-refusal-unwritten", "refusal-is-dependency",
  "claim-not-task-dependency", "stop-not-run-dependency", "refusal-not-an-event",
  "accept-foreign-position", "restart-forgets-marks", "inverted-dependencies", "no-node-capacity",
  "restart-forgets-node-marks", "restart-forgets-refusals", "restart-floor", "lookup-refusals-only",
  "lookup-by-task-and-node", "lookup-after-stale", "decline-earlier", "restart-forgets-claims"};
(* Counted by the Python mirror at the committed depths: states of B, A and C,
   and the outcomes in the order of claimReachedNames. *)
claimStatesExpected = {34394, 90053, 38482};
claimReachedExpected = {3428, 1958, 12865, 6854, 9811, 103, 1008, 1240, 15998, 4, 1059, 13111};
(* Properties switched off, to show a second rejection path. *)
claimAblated = {};
claimReached = ConstantArray[0, Length[claimReachedNames]];
claimCount[name_] := With[{index = Position[claimReachedNames, name][[1, 1]]},
  claimReached[[index]] = claimReached[[index]] + 1];
claimInitial[config_] := With[{tasks = Length[config[[1]]], nodes = Length[config[[3]]]},
  {Table[If[config[[1, task]] === {}, claimReady, claimWaiting], {task, tasks}],
   ConstantArray[0, tasks], ConstantArray[False, tasks], ConstantArray[0, nodes],
   ConstantArray[False, nodes], config[[5]], False, {}, {}, -1, ConstantArray[0, 5]}];
claimNodeUsed[state_, node_] := Count[state[[claimStatus]], node];
claimBudgetUsed[state_] := Count[state[[claimStatus]], status_ /; 1 <= status < claimTerminal];
(* A state invariant, apart from the admission properties: no node holds more
   claims than its admitted capacity and the run no more than its budget. *)
claimWithinCapacity[config_, state_] := claimBudgetUsed[state] <= config[[4]] &&
  AllTrue[Range[Length[config[[3]]]], claimNodeUsed[state, #] <= state[[claimCapacity, #]] &];
claimInflightCount[state_] := Count[state[[claimProposals]], {_, _, _, _, _, _, claimInflight}];
claimOutstanding[state_, node_] := claimNodeUsed[state, node] +
  Count[state[[claimProposals]], {_, node, _, _, _, _, claimInflight}];
(* Construct new states without changing the state the caller still reads. *)
claimAppend[state_, event_] := ReplacePart[state,
  claimLedger -> Append[state[[claimLedger]], event]];
(* The first node signs task's preparation: a ledger event naming the task. *)
claimPrepareEvent[state_, task_] := claimAppend[
  ReplacePart[state, {claimPrepared, task} -> True], {claimPrepareKind, task, 0, 0}];
(* The canonical dependencies of the text. *)
claimIsDependency[event_, task_, node_] :=
  (event[[2]] == task && event[[1]] =!= claimRefuseKind) ||
    (event[[1]] === claimMemberKind && event[[3]] == node) || event[[1]] === claimStopKind;
claimCanonicalDependency[state_, task_, node_, bound_] :=
  Select[Drop[state[[claimLedger]], bound], claimIsDependency[#, task, node] &, 1];
(* What the rule under test treats as a dependency. *)
claimRuleNames[event_, task_, node_, rule_] := Which[
  event[[2]] == task && (event[[1]] =!= claimRefuseKind || rule === "refusal-is-dependency"),
    !MemberQ[{"no-task-dependency", "task-mark-only-dropped"}, rule] &&
      !(event[[1]] === claimClaimKind && rule === "claim-not-task-dependency"),
  event[[1]] === claimMemberKind && event[[3]] == node,
    !MemberQ[{"no-node-dependency", "node-mark-only-dropped"}, rule],
  event[[1]] === claimStopKind, !MemberQ[{"no-run-dependency", "stop-not-run-dependency"}, rule],
  True, False];
(* Scope scratch values to calls so Mathics releases them on return or unwind.
   Positions bound + 1 to the head; a restart that does not rebuild the
   marks sees only the events after it, or none of the membership events
   before it. *)
claimRuleDependency[state_, task_, node_, bound_, rule_] := Block[
  {dependencyFirst = bound + 1, dependencyLedger, dependencyRestart = state[[claimRestart]]},
  dependencyLedger = state[[claimLedger]];
  If[rule === "restart-forgets-marks" && dependencyRestart >= 0, dependencyFirst = Max[dependencyFirst, dependencyRestart + 1]];
  AnyTrue[Range[dependencyFirst, Length[dependencyLedger]],
    claimRuleNames[dependencyLedger[[#]], task, node, rule] &&
      !(rule === "restart-forgets-node-marks" && dependencyLedger[[#, 1]] === claimMemberKind && # <= dependencyRestart) &]];
(* The identity lookup: proposal index's written refusal or its claim in the
   ledger, answered again, or None. A restart that does not rebuild the index
   sees only the refusals written after it; the other variants look only
   among refusals, or match by task and node. *)
claimLookup[state_, proposal_, index_, rule_] := Block[{lookupLedger, lookupRestart, lookupByTaskAndNode, lookupRefused, lookupClaimed},
  lookupLedger = state[[claimLedger]];
  lookupRestart = state[[claimRestart]];
  lookupByTaskAndNode = rule === "lookup-by-task-and-node";
  lookupRefused = AnyTrue[
    Range[If[rule === "restart-forgets-refusals" && lookupRestart >= 0, lookupRestart + 1, 1], Length[lookupLedger]],
    lookupLedger[[#, 1]] === claimRefuseKind && If[lookupByTaskAndNode,
      lookupLedger[[#, 2]] == proposal[[1]] && lookupLedger[[#, 3]] == proposal[[2]], lookupLedger[[#, 4]] == index] &];
  lookupClaimed = rule =!= "lookup-refusals-only" && AnyTrue[
    Range[If[rule === "restart-forgets-claims" && lookupRestart >= 0, lookupRestart + 1, 1], Length[lookupLedger]],
    lookupLedger[[#, 1]] === claimClaimKind && If[lookupByTaskAndNode,
      lookupLedger[[#, 2]] == proposal[[1]] && lookupLedger[[#, 3]] == proposal[[2]], lookupLedger[[#, 4]] == index] &];
  Which[lookupRefused, {claimWritten, claimAgainEffect}, lookupClaimed, {claimAdmit, claimAgainEffect}, True, None]];
(* The answer to proposal index; index 0 is a proposal with no identity of
   its own, the refreshed probe. *)
claimDecide[config_, state_, proposal_, index_, rule_] := Block[
  {decisionTask = proposal[[1]], decisionNode = proposal[[2]], decisionBound = proposal[[3]], decisionHead, decisionDepends, decisionLater,
   decisionWritten, decisionStatus, decisionFound},
  decisionHead = Length[state[[claimLedger]]];
  Catch[
    If[index > 0 && rule =!= "lookup-after-stale",
      decisionFound = claimLookup[state, proposal, index, rule];
      If[decisionFound =!= None, Throw[decisionFound, claimDecisionTag]]];
    If[rule === claimOldRule,
      If[decisionBound != decisionHead, Throw[{claimStale, claimNone}, claimDecisionTag]],
      If[decisionBound < 0 || decisionBound > decisionHead,
        If[rule =!= "accept-foreign-position", Throw[{claimStale, claimNone}, claimDecisionTag]],
        decisionDepends = claimRuleDependency[state, decisionTask, decisionNode, decisionBound, rule];
        If[rule === "inverted-dependencies", decisionDepends = decisionBound != decisionHead && !decisionDepends];
        If[rule === "restart-floor" && 0 <= decisionBound < state[[claimRestart]], decisionDepends = True];
        If[decisionDepends, Throw[{claimStale, claimNone}, claimDecisionTag]]]];
    If[index > 0 && rule === "lookup-after-stale",
      decisionFound = claimLookup[state, proposal, index, rule];
      If[decisionFound =!= None, Throw[decisionFound, claimDecisionTag]]];
    decisionLater = decisionBound != decisionHead;
    If[decisionLater && rule === "decline-earlier", Throw[{claimWritten, "decline"}, claimDecisionTag]];
    decisionWritten = If[decisionLater && rule === "derived-capacity-refusal" ||
        !decisionLater && rule === "head-refusal-unwritten", claimStale, claimWritten];
    If[rule =!= "no-node-dependency" &&
        (state[[claimDraining, decisionNode]] || state[[claimEpoch, decisionNode]] != proposal[[5]]),
      Throw[{claimError, claimNone}, claimDecisionTag]];
    decisionStatus = state[[claimStatus, decisionTask]];
    If[decisionStatus == claimWaiting, Throw[{decisionWritten, "not ready"}, claimDecisionTag]];
    If[rule =!= "no-run-dependency" && state[[claimStopping]],
      Throw[{decisionWritten, "stopping"}, claimDecisionTag]];
    If[rule =!= "no-task-dependency" &&
        (decisionStatus == claimTerminal || decisionStatus >= 1 || state[[claimTip, decisionTask]] != proposal[[4]]),
      Throw[{decisionWritten, "busy"}, claimDecisionTag]];
    If[rule =!= "no-capacity",
      If[claimBudgetUsed[state] + 1 > config[[4]], Throw[{decisionWritten, claimBudgetEffect}, claimDecisionTag]];
      If[rule =!= "no-node-capacity" && claimNodeUsed[state, decisionNode] + 1 > state[[claimCapacity, decisionNode]],
        Throw[{decisionWritten, claimNodeCapacityEffect}, claimDecisionTag]]];
    If[config[[2, decisionTask]],
      If[!state[[claimPrepared, decisionTask]], Throw[{claimStale, claimPrepareEffect}, claimDecisionTag]];
      If[proposal[[6]] =!= state[[claimPrepared, decisionTask]], Throw[{claimError, claimNone}, claimDecisionTag]]];
    {claimAdmit, claimNone},
    claimDecisionTag]];
claimFail[message_, proposal_] := If[!MemberQ[claimAblated, message],
  Throw[{message, proposal}, claimViolationTag]];
(* The node's feed rule: its own refusal event, or the first dependency event
   after its bound position when that is not its own claim. *)
claimSettledRefused[state_, index_, proposal_] := Block[{firstDependency},
  If[AnyTrue[state[[claimLedger]], #[[1]] === claimRefuseKind && #[[4]] == index &], True,
    If[proposal[[3]] < 0, False,
      firstDependency = claimCanonicalDependency[state, proposal[[1]], proposal[[2]], proposal[[3]]];
      firstDependency =!= {} && !(firstDependency[[1, 1]] === claimClaimKind && firstDependency[[1, 4]] == index)]]];
(* A reader accepts each claim: no earlier claim or refusal of its task binds
   its proposal ID (ids[[k]] for proposal k) with another proposal, its bound
   position is one before it, no earlier refusal event binds its proposal,
   and no dependency event lies strictly between the bound position and the
   claim (none when the claim follows it directly, Range then being empty). *)
claimCheckReader[state_, ids_] := Do[
  If[state[[claimLedger, position, 1]] === claimClaimKind,
    Block[{readerProposal},
      readerProposal = state[[claimProposals, state[[claimLedger, position, 4]]]];
      If[AnyTrue[Range[1, position - 1],
          MemberQ[{claimClaimKind, claimRefuseKind}, state[[claimLedger, #, 1]]] &&
            state[[claimLedger, #, 2]] == state[[claimLedger, position, 2]] &&
            state[[claimLedger, #, 4]] != state[[claimLedger, position, 4]] &&
            ids[[state[[claimLedger, #, 4]]]] == ids[[state[[claimLedger, position, 4]]]] &],
        claimFail["a reader rejects a claim under a proposal ID an earlier claim or refusal of its task binds",
          readerProposal]];
      If[!(0 <= readerProposal[[3]] < position),
        claimFail["a reader rejects an admitted claim: its bound position is not one before it", readerProposal]];
      If[AnyTrue[Range[1, position - 1], state[[claimLedger, #, 1]] === claimRefuseKind &&
          state[[claimLedger, #, 4]] == state[[claimLedger, position, 4]] &],
        claimFail["a reader rejects a claim of a proposal an earlier refusal event binds", readerProposal]];
      If[AnyTrue[Range[Max[readerProposal[[3]] + 1, 1], position - 1],
          claimIsDependency[state[[claimLedger, #]], readerProposal[[1]], readerProposal[[2]]] &],
        claimFail["a reader rejects an admitted claim", readerProposal]]]],
  {position, Length[state[[claimLedger]]]}];
(* The next state after deciding proposal index, or Null for an admitted one
   the rule answers with its receipt again and for a written refusal the rule
   gives again. *)
claimHandle[config_, state_, index_, rule_] := Block[
  {handledProposal, handledTask, handledNode, handledBound, handledHead, handledOutcome, handledEffect, handledIsPosition, handledDependency, handledFresh, handledNext},
  handledProposal = state[[claimProposals, index]];
  handledTask = handledProposal[[1]]; handledNode = handledProposal[[2]]; handledBound = handledProposal[[3]];
  handledHead = Length[state[[claimLedger]]];
  Catch[
    {handledOutcome, handledEffect} = claimDecide[config, state, handledProposal, index, rule];
    If[handledProposal[[7]] == claimAccepted,
      If[{handledOutcome, handledEffect} === {claimAdmit, claimAgainEffect},
        claimCount["admitted again"];
        Throw[Null, claimHandleTag]];
      claimFail["an admitted proposal delivered again got another answer", handledProposal]];
    If[handledProposal[[7]] == claimWrittenState,
      If[{handledOutcome, handledEffect} === {claimWritten, claimAgainEffect},
        claimCount["written again"];
        Throw[Null, claimHandleTag]];
      claimFail["a proposal refused in writing got another answer when delivered again", handledProposal]];
    If[handledEffect === claimAgainEffect, claimFail["a proposal got the answer given to another proposal", handledProposal]];
    (* A preparation the first node signs at its decision is written before
       its answer, so the properties read the ledger with it. *)
    handledNext = If[handledEffect === claimPrepareEffect, claimPrepareEvent[state, handledTask], state];
    handledIsPosition = 0 <= handledBound <= handledHead;
    handledDependency = If[handledIsPosition, claimCanonicalDependency[handledNext, handledTask, handledNode, handledBound], {}];
    If[(!handledIsPosition || handledDependency =!= {}) && handledOutcome =!= claimStale,
      claimFail["a proposal the text says MUST be refused as stale was not", handledProposal]];
    If[handledIsPosition && handledDependency === {} && handledOutcome === claimStale,
      claimFail["a proposal no dependency event follows was declined without a written refusal", handledProposal]];
    If[handledIsPosition && handledDependency === {} && handledOutcome =!= claimAdmit && rule =!= claimOldRule &&
        First[claimDecide[config, state, {handledTask, handledNode, handledHead, state[[claimTip, handledTask]], state[[claimEpoch, handledNode]],
          state[[claimPrepared, handledTask]]}, 0, claimOldRule]] === claimAdmit,
      claimFail["a proposal no dependency event follows was not admitted though it passes validation", handledProposal]];
    If[handledOutcome === claimError, claimFail["an honest proposal got no signed answer", handledProposal]];
    If[handledBound == handledHead && rule =!= claimOldRule &&
        claimDecide[config, state, handledProposal, index, claimOldRule] =!= {handledOutcome, handledEffect},
      claimFail["decision at the bound head differs from the old rule", handledProposal]];
    Which[
      handledOutcome === claimAdmit,
        If[handledProposal[[7]] != claimInflight, claimFail["a refused proposal was later admitted", handledProposal]];
        handledFresh = {state[[claimTip, handledTask]], state[[claimEpoch, handledNode]], state[[claimPrepared, handledTask]]};
        If[handledFresh =!= handledProposal[[{4, 5, 6}]], claimFail["binding differs from a refresh at the head", handledProposal]];
        If[First[claimDecide[config, state, Join[{handledTask, handledNode, handledHead}, handledFresh], 0, claimOldRule]] =!= claimAdmit,
          claimFail["a refreshed proposal would be refused", handledProposal]];
        If[state[[claimStatus, handledTask]] != claimReady, claimFail["second claim of a task", handledProposal]];
        If[state[[claimStopping]] || state[[claimDraining, handledNode]],
          claimFail["claim after stopping or by a draining node", handledProposal]];
        If[claimNodeUsed[state, handledNode] + 1 > state[[claimCapacity, handledNode]],
          claimFail["node capacity exceeded", handledProposal]];
        If[claimBudgetUsed[state] + 1 > config[[4]], claimFail["run budget exceeded", handledProposal]];
        If[handledBound != handledHead, claimCount["later-head admission"]];
        If[config[[1, handledTask]] =!= {}, claimCount["successor admitted"]];
        handledNext = ReplacePart[handledNext, {{claimStatus, handledTask} -> handledNode,
          {claimTip, handledTask} -> handledNext[[claimTip, handledTask]] + 1}];
        handledNext = claimAppend[handledNext, {claimClaimKind, handledTask, handledNode, index}];
        handledNext = ReplacePart[handledNext, {claimProposals, index, 7} -> claimAccepted];
        claimCheckReader[handledNext, Range[Length[handledNext[[claimProposals]]]]],
      handledOutcome === claimWritten,
        If[claimDecide[config, state, {handledTask, handledNode, handledHead, state[[claimTip, handledTask]], state[[claimEpoch, handledNode]],
            state[[claimPrepared, handledTask]]}, 0, claimOldRule] =!= {claimWritten, handledEffect},
          claimFail["a written refusal names no reason that validation on the current state gives", handledProposal]];
        If[AnyTrue[state[[claimLedger]], #[[1]] === claimRefuseKind && #[[4]] == index &],
          claimFail["a proposal was refused in writing twice", handledProposal]];
        If[handledEffect === claimBudgetEffect, claimCount["written budget"]];
        If[handledEffect === claimNodeCapacityEffect, claimCount["written node capacity"]];
        If[rule =!= "refusal-not-an-event", handledNext = claimAppend[handledNext, {claimRefuseKind, handledTask, handledNode, index}]];
        handledNext = ReplacePart[handledNext, {claimProposals, index, 7} -> claimWrittenState];
        If[!AnyTrue[handledNext[[claimLedger]], #[[1]] === claimRefuseKind && #[[4]] == index &],
          claimFail["a written refusal is no ledger event", handledProposal]],
      True,
        Which[
          handledEffect === claimPrepareEffect, claimCount["stale preparation"],
          !handledIsPosition, claimCount["stale position"],
          handledDependency =!= {},
            claimCount[Which[handledDependency[[1, 1]] === claimMemberKind, "stale membership",
              handledDependency[[1, 1]] === claimStopKind, "stale run", True, "stale task"]]];
        handledNext = ReplacePart[handledNext, {claimProposals, index, 7} -> claimDerived]];
    Do[
      If[handledNext[[claimProposals, other, 7]] == claimAccepted &&
          claimSettledRefused[handledNext, other, handledNext[[claimProposals, other]]],
        claimFail["the node's feed rule settles an admitted proposal as refused",
          handledNext[[claimProposals, other]]]],
      {other, Length[handledNext[[claimProposals]]]}];
    handledNext,
    claimHandleTag]];
(* A capacity decrease of node by one, a membership event, never below the
   claims the node holds (section 28.4). *)
claimDecreaseAllowed[state_, node_] := state[[claimCapacity, node]] > 1 &&
  state[[claimCapacity, node]] - 1 >= claimNodeUsed[state, node];
claimDecrease[state_, node_] := claimAppend[ReplacePart[state,
  {{claimCapacity, node} -> state[[claimCapacity, node]] - 1,
   {claimEpoch, node} -> state[[claimEpoch, node]] + 1}], {claimMemberKind, 0, node, 0}];
(* Mathics needs fresh names for the mutable successor lists. Pass those
   exact names through a held helper so Block restores their definitions. *)
SetAttributes[claimSuccessorScratch, HoldAll];
claimSuccessorScratch[locals_List, body_] := Block[locals, body];
claimSuccessors[config_, state_, rule_] := Module[
  {claimSuccessorStates, claimSuccessorNext, claimSuccessorDecision, claimSuccessorHead,
   claimSuccessorTasks, claimSuccessorNodes},
  claimSuccessorScratch[
    {claimSuccessorStates, claimSuccessorNext, claimSuccessorDecision, claimSuccessorHead = Length[state[[claimLedger]]],
     claimSuccessorTasks = Length[config[[1]]], claimSuccessorNodes = Length[config[[3]]]},
    claimSuccessorStates = {};
    Do[
      If[!state[[claimDraining, node]] && !state[[claimStopping]],
        Do[
          If[state[[claimStatus, task]] == claimReady && claimInflightCount[state] < claimMaximumInflight &&
              claimOutstanding[state, node] < config[[3, node]] &&
              !MemberQ[state[[claimProposals]], {task, node, _, _, _, _, claimInflight}],
            claimSuccessorNext = state;
            claimSuccessorNext[[claimProposals]] = Append[state[[claimProposals]],
              {task, node, claimSuccessorHead, state[[claimTip, task]], state[[claimEpoch, node]],
               state[[claimPrepared, task]], claimInflight}];
            AppendTo[claimSuccessorStates, claimSuccessorNext]],
          {task, claimSuccessorTasks}]],
      {node, claimSuccessorNodes}];
    If[state[[claimUsed, claimUsedForeign]] < 1 && claimInflightCount[state] < claimMaximumInflight,
      claimSuccessorNext = state;
      claimSuccessorNext[[claimProposals]] = Append[state[[claimProposals]],
        {1, 1, -1, state[[claimTip, 1]], state[[claimEpoch, 1]], state[[claimPrepared, 1]], claimInflight}];
      claimSuccessorNext[[claimUsed, claimUsedForeign]] = 1;
      AppendTo[claimSuccessorStates, claimSuccessorNext]];
    Do[
      claimSuccessorDecision = claimHandle[config, state, index, rule];
      If[claimSuccessorDecision =!= Null, AppendTo[claimSuccessorStates, claimSuccessorDecision]],
      {index, Length[state[[claimProposals]]]}];
    Do[
      If[config[[2, task]] && state[[claimStatus, task]] == claimReady && !state[[claimPrepared, task]],
        AppendTo[claimSuccessorStates, claimPrepareEvent[state, task]]];
      If[1 <= state[[claimStatus, task]] < claimTerminal,
        claimSuccessorNext = state;
        claimSuccessorNext[[claimStatus, task]] = claimTerminal;
        claimSuccessorNext[[claimTip, task]] = claimSuccessorNext[[claimTip, task]] + 1;
        claimSuccessorNext = claimAppend[claimSuccessorNext, {claimTerminalKind, task, 0, 0}];
        Do[
          If[claimSuccessorNext[[claimStatus, child]] == claimWaiting &&
              AllTrue[config[[1, child]], claimSuccessorNext[[claimStatus, #]] == claimTerminal &],
            claimSuccessorNext[[claimStatus, child]] = claimReady],
          {child, claimSuccessorTasks}];
        AppendTo[claimSuccessorStates, claimSuccessorNext]],
      {task, claimSuccessorTasks}];
    Do[
      If[state[[claimUsed, claimUsedEpoch]] < 1,
        claimSuccessorNext = state;
        claimSuccessorNext[[claimEpoch, node]] = claimSuccessorNext[[claimEpoch, node]] + 1;
        claimSuccessorNext[[claimUsed, claimUsedEpoch]] = 1;
        AppendTo[claimSuccessorStates, claimAppend[claimSuccessorNext, {claimMemberKind, 0, node, 0}]]];
      If[state[[claimUsed, claimUsedCapacity]] < 1 && claimDecreaseAllowed[state, node],
        claimSuccessorNext = claimDecrease[state, node];
        claimSuccessorNext[[claimUsed, claimUsedCapacity]] = 1;
        AppendTo[claimSuccessorStates, claimSuccessorNext]];
      If[!state[[claimDraining, node]],
        claimSuccessorNext = state;
        claimSuccessorNext[[claimDraining, node]] = True;
        AppendTo[claimSuccessorStates, claimAppend[claimSuccessorNext, {claimMemberKind, 0, node, 0}]]],
      {node, claimSuccessorNodes}];
    If[!state[[claimStopping]],
      claimSuccessorNext = state;
      claimSuccessorNext[[claimStopping]] = True;
      AppendTo[claimSuccessorStates, claimAppend[claimSuccessorNext, {claimStopKind, 0, 0, 0}]]];
    If[state[[claimUsed, claimUsedOther]] < 1,
      claimSuccessorNext = state;
      claimSuccessorNext[[claimUsed, claimUsedOther]] = 1;
      AppendTo[claimSuccessorStates, claimAppend[claimSuccessorNext, {claimOtherKind, 0, 0, 0}]]];
    If[state[[claimUsed, claimUsedRestart]] < 1 &&
        AnyTrue[state[[claimProposals]], #[[7]] != claimInflight &],
      claimSuccessorNext = state;
      claimSuccessorNext[[claimUsed, claimUsedRestart]] = 1;
      claimSuccessorNext[[claimRestart]] = claimSuccessorHead;
      claimCount["restart"];
      AppendTo[claimSuccessorStates, claimSuccessorNext]];
    Do[
      If[!claimWithinCapacity[config, successor],
        claimFail["a state holds more claims than a node's admitted capacity or the run budget",
          successor[[claimStatus]]]],
      {successor, claimSuccessorStates}];
    claimSuccessorStates]];
(* Bound expansion chunks separately, retaining the breadth-first level
   barrier. Merge all successors before comparing with the visited set, so
   expansion order and the first rejection witness are unchanged. *)
claimExpansionBatchSize = 64;
claimExpansionLimitSeconds = If[mathicsTimeoutSetting === $Failed, 170, mathicsTimeoutSeconds];
claimExplorationTag = "claimExploration";
claimExpandBatch[config_, rule_, states_] := CheckAbort[Check[TimeConstrained[Catch[
  {claimPassResult, Flatten[Table[claimSuccessors[config, state, rule], {state, states}], 1]},
  claimViolationTag], claimExpansionLimitSeconds, $TimedOut], $Failed], $Aborted];
claimAdvanceLayer[seen_, next_] := Block[{advanceFrontier}, CheckAbort[Check[TimeConstrained[
  advanceFrontier = Complement[next, seen];
  {advanceFrontier, Union[seen, advanceFrontier]}, claimExpansionLimitSeconds, $TimedOut], $Failed], $Aborted]];
claimExplore[config_, rule_, depth_] := Block[
  {claimVisited = {}, claimFrontier, claimNext, claimExpanded, claimLayer}, Catch[
    claimFrontier = {claimInitial[config]};
    Do[
      claimNext = Flatten[Table[
        claimExpanded = claimExpandBatch[config, rule, states];
        If[!MatchQ[claimExpanded, {claimPassResult, _List}], Throw[claimExpanded, claimExplorationTag]];
        Last[claimExpanded],
        {states, finiteBatches[claimFrontier, claimExpansionBatchSize]}], 1];
      claimExpanded =.;
      claimLayer = claimAdvanceLayer[claimVisited, claimNext];
      claimNext =.;
      If[!MatchQ[claimLayer, {_List, _List}], Throw[claimLayer, claimExplorationTag]];
      {claimFrontier, claimVisited} = claimLayer;
      claimLayer =.,
      {level, depth}];
    {claimPassResult, Length[claimVisited]}, claimExplorationTag]];
claimRun[config_, rule_, depth_] := CheckAbort[Check[claimExplore[config, rule, depth], $Failed], $Aborted];
(* Scripted schedules: the cases of vector 56, with the outcome the text
   requires at each decision. Every answer comes from the rule. *)
claimAct[config_, state_, action_, rule_] := Module[{next, head, index, result},
  next = state;
  head = Length[state[[claimLedger]]];
  Which[
    action[[1]] === "read",
      next[[claimProposals]] = Append[state[[claimProposals]], {action[[2]], action[[3]], head,
        state[[claimTip, action[[2]]]], state[[claimEpoch, action[[3]]]], state[[claimPrepared, action[[2]]]],
        claimInflight}];
      {next, claimNone},
    action[[1]] === "foreign",
      next[[claimProposals]] = Append[state[[claimProposals]], {1, 1, -1, state[[claimTip, 1]],
        state[[claimEpoch, 1]], state[[claimPrepared, 1]], claimInflight}];
      {next, claimNone},
    action[[1]] === "decide",
      index = action[[2]];
      result = claimHandle[config, state, index, rule];
      If[result === Null, result = state];
      {result, Which[result[[claimProposals, index, 7]] == claimAccepted, claimAdmit,
        result[[claimProposals, index, 7]] == claimWrittenState, claimWritten, True, claimStale]},
    action[[1]] === "term",
      next[[claimStatus, action[[2]]]] = claimTerminal;
      next[[claimTip, action[[2]]]] = next[[claimTip, action[[2]]]] + 1;
      next = claimAppend[next, {claimTerminalKind, action[[2]], 0, 0}];
      Do[
        If[next[[claimStatus, child]] == claimWaiting &&
            AllTrue[config[[1, child]], next[[claimStatus, #]] == claimTerminal &],
          next[[claimStatus, child]] = claimReady],
        {child, Length[config[[1]]]}];
      {next, claimNone},
    action[[1]] === "prep",
      {claimPrepareEvent[state, action[[2]]], claimNone},
    action[[1]] === "member",
      next[[claimEpoch, action[[2]]]] = next[[claimEpoch, action[[2]]]] + 1;
      {claimAppend[next, {claimMemberKind, 0, action[[2]], 0}], claimNone},
    action[[1]] === "decrease",
      {If[claimDecreaseAllowed[state, action[[2]]], claimDecrease[state, action[[2]]], state], claimNone},
    action[[1]] === "drain",
      next[[claimDraining, action[[2]]]] = True;
      {claimAppend[next, {claimMemberKind, 0, action[[2]], 0}], claimNone},
    action[[1]] === "stop",
      next[[claimStopping]] = True;
      {claimAppend[next, {claimStopKind, 0, 0, 0}], claimNone},
    action[[1]] === "other",
      {claimAppend[next, {claimOtherKind, 0, 0, 0}], claimNone},
    action[[1]] === "restart",
      next[[claimRestart]] = head;
      {next, claimNone}]];
claimConfigA = {{{}, {}}, {False, False}, {1, 1}, 1, {1, 1}};
claimConfigTwo = {{{}, {}}, {False, False}, {1, 1}, 2, {1, 1}};
claimConfigB = {{{}, {1}}, {False, True}, {1, 1}, 1, {1, 1}};
claimConfigC = {{{}, {}}, {False, False}, {1, 2}, 2, {0, 2}};
claimConfigWide = {{{}, {}}, {False, False}, {2, 1}, 1, {2, 1}};
claimConfigNode = {{{}, {}}, {False, False}, {2, 1}, 2, {1, 1}};
claimConfigIdle = {{{}, {}}, {False, False}, {1, 1}, 1, {0, 1}};
claimSchedules = {
  {"two nodes, one position, an unrelated event", claimConfigTwo,
   {{"read", 1, 1}, {"read", 2, 2}, {"other"}, {"decide", 1}, {"decide", 2}}, {claimAdmit, claimAdmit}},
  {"two nodes, one position, another node's membership event", claimConfigTwo,
   {{"read", 1, 1}, {"read", 2, 2}, {"member", 2}, {"decide", 1}}, {claimAdmit}},
  {"room for one: the other is a written refusal", claimConfigA,
   {{"read", 1, 1}, {"read", 2, 2}, {"decide", 1}, {"decide", 2}}, {claimAdmit, claimWritten}},
  {"the same task claimed by another node in between", claimConfigA,
   {{"read", 1, 1}, {"read", 1, 2}, {"decide", 1}, {"decide", 2}}, {claimAdmit, claimStale}},
  {"a membership event of the proposing node", claimConfigA,
   {{"read", 1, 1}, {"member", 1}, {"decide", 1}}, {claimStale}},
  {"a run-level event", claimConfigA, {{"read", 1, 1}, {"stop"}, {"decide", 1}}, {claimStale}},
  {"run stopping after an admission from the same position", claimConfigTwo,
   {{"read", 1, 1}, {"read", 2, 2}, {"decide", 1}, {"stop"}, {"decide", 2}}, {claimAdmit, claimStale}},
  {"a preparation event of the same task, then a refreshed proposal", claimConfigB,
   {{"read", 1, 1}, {"decide", 1}, {"term", 1}, {"read", 2, 2}, {"prep", 2}, {"decide", 2},
    {"read", 2, 2}, {"decide", 3}}, {claimAdmit, claimStale, claimAdmit}},
  {"a preparation the first node signs at its decision", claimConfigB,
   {{"read", 1, 1}, {"decide", 1}, {"term", 1}, {"read", 2, 2}, {"decide", 2}, {"decide", 2},
    {"read", 2, 2}, {"decide", 3}}, {claimAdmit, claimStale, claimStale, claimAdmit}},
  {"a position of no ledger of this run", claimConfigA, {{"foreign"}, {"decide", 1}}, {claimStale}},
  {"a position of no ledger of this run stays refused as the ledger grows", claimConfigA,
   {{"foreign"}, {"decide", 1}, {"read", 2, 2}, {"decide", 2}, {"decide", 1}},
   {claimStale, claimAdmit, claimStale}},
  {"a head-bound refusal delivered again after an unrelated event", claimConfigA,
   {{"read", 1, 1}, {"decide", 1}, {"read", 2, 2}, {"decide", 2}, {"term", 1}, {"decide", 2}},
   {claimAdmit, claimWritten, claimWritten}},
  {"node capacity at a later head, delivered again after a restart and room on the node", claimConfigNode,
   {{"read", 1, 1}, {"read", 2, 1}, {"decide", 1}, {"decide", 2}, {"restart"}, {"term", 1}, {"decide", 2}},
   {claimAdmit, claimWritten, claimWritten}},
  {"a node with no admitted capacity is refused in writing; the other node's proposal is admitted",
   claimConfigIdle, {{"read", 1, 1}, {"read", 1, 2}, {"decide", 1}, {"decide", 2}}, {claimWritten, claimAdmit}},
  {"another node's written refusal of the task is no dependency", claimConfigWide,
   {{"read", 2, 1}, {"decide", 1}, {"read", 1, 1}, {"read", 1, 2}, {"decide", 2}, {"term", 2}, {"decide", 3}},
   {claimAdmit, claimWritten, claimAdmit}},
  {"a stale refusal stays stale after a restart", claimConfigA,
   {{"read", 1, 1}, {"read", 1, 2}, {"decide", 1}, {"decide", 2}, {"restart"}, {"decide", 2}},
   {claimAdmit, claimStale, claimStale}},
  {"a membership event of the proposing node before a restart", claimConfigA,
   {{"read", 1, 1}, {"member", 1}, {"restart"}, {"decide", 1}}, {claimStale}},
  {"a drain of the proposing node before a restart", claimConfigA,
   {{"read", 1, 1}, {"drain", 1}, {"restart"}, {"decide", 1}}, {claimStale}},
  {"a written refusal, then a restart, then the proposal again", claimConfigA,
   {{"read", 1, 1}, {"read", 2, 2}, {"decide", 1}, {"decide", 2}, {"restart"}, {"term", 1}, {"decide", 2}},
   {claimAdmit, claimWritten, claimWritten}},
  {"a proposal bound to the head a restart started at", claimConfigA,
   {{"read", 1, 1}, {"restart"}, {"other"}, {"decide", 1}}, {claimAdmit}},
  {"a proposal bound before the head a restart started at", claimConfigA,
   {{"read", 1, 1}, {"other"}, {"restart"}, {"decide", 1}}, {claimAdmit}},
  {"proposals bound before the head a restart started at: one admitted, one refused in writing", claimConfigA,
   {{"read", 1, 1}, {"read", 2, 2}, {"other"}, {"restart"}, {"decide", 1}, {"decide", 2}},
   {claimAdmit, claimWritten}},
  {"an admitted proposal delivered again after a lost receipt", claimConfigA,
   {{"read", 1, 1}, {"decide", 1}, {"other"}, {"decide", 1}}, {claimAdmit, claimAdmit}},
  {"an admitted proposal delivered again after a restart", claimConfigA,
   {{"read", 1, 1}, {"decide", 1}, {"restart"}, {"decide", 1}}, {claimAdmit, claimAdmit}},
  {"a written refusal delivered again after its node's membership event", claimConfigA,
   {{"read", 1, 1}, {"read", 2, 2}, {"decide", 1}, {"decide", 2}, {"member", 2}, {"decide", 2}},
   {claimAdmit, claimWritten, claimWritten}},
  {"a node's refreshed proposal after its written refusal is judged on its own", claimConfigA,
   {{"read", 1, 1}, {"read", 2, 2}, {"decide", 1}, {"decide", 2}, {"term", 1}, {"read", 2, 2}, {"decide", 3}},
   {claimAdmit, claimWritten, claimAdmit}},
  {"a capacity decrease below the node's claims is not taken", claimConfigC,
   {{"read", 1, 2}, {"read", 2, 2}, {"decide", 1}, {"decide", 2}, {"decrease", 2}}, {claimAdmit, claimAdmit}},
  {"a crash after a refusal event is durable and before its answer", claimConfigA,
   {{"read", 1, 1}, {"read", 2, 2}, {"decide", 1}, {"decide", 2}, {"restart"}, {"decide", 2}},
   {claimAdmit, claimWritten, claimWritten}},
  {"node capacity: an admitted proposal and a written refusal delivered again after a restart", claimConfigNode,
   {{"read", 1, 1}, {"read", 2, 1}, {"decide", 1}, {"decide", 2}, {"restart"}, {"decide", 1}, {"decide", 2}},
   {claimAdmit, claimWritten, claimAdmit, claimWritten}},
  {"after a restart, a refreshed proposal of a node refused in writing is admitted", claimConfigA,
   {{"read", 1, 1}, {"read", 2, 2}, {"decide", 1}, {"decide", 2}, {"restart"}, {"term", 1}, {"read", 2, 2},
    {"decide", 3}}, {claimAdmit, claimWritten, claimAdmit}}};
(* Every schedule whose outcomes differ from the text's, as {label, the
   property violated} or {label, the outcomes}. *)
claimScheduleFailures[rule_] := Module[{failures},
  failures = {};
  Do[
    Module[{state, outcomes, step, caught},
      state = claimInitial[schedule[[2]]];
      outcomes = {};
      caught = Catch[
        Do[
          step = claimAct[schedule[[2]], state, action, rule];
          state = step[[1]];
          If[!claimWithinCapacity[schedule[[2]], state],
            claimFail["a state holds more claims than a node's admitted capacity or the run budget",
              state[[claimStatus]]]];
          If[step[[2]] =!= claimNone, AppendTo[outcomes, step[[2]]]],
          {action, schedule[[3]]}];
        None, claimViolationTag];
      Which[
        caught =!= None, AppendTo[failures, {schedule[[1]], caught[[1]]}],
        outcomes =!= schedule[[4]], AppendTo[failures, {schedule[[1]], outcomes}]]],
    {schedule, claimSchedules}];
  failures];
(* Reader cases: ledgers a writer that breaks the rule could leave, with the
   reader's verdict (None: accepted). In the search the MUST property fires
   before the reader's position test can, so these cases observe each of the
   reader's tests on its own. *)
claimReaderCases = {
  {"a claim bound to a position of no ledger", {{claimClaimKind, 1, 1, 1}},
   {{1, 1, -1, 0, 0, False, claimAccepted}}, {1},
   "a reader rejects an admitted claim: its bound position is not one before it"},
  {"a claim bound to its own position", {{claimOtherKind, 0, 0, 0}, {claimClaimKind, 1, 1, 1}},
   {{1, 1, 2, 0, 0, False, claimAccepted}}, {1},
   "a reader rejects an admitted claim: its bound position is not one before it"},
  {"a dependency event between the bound position and the claim",
   {{claimMemberKind, 0, 1, 0}, {claimClaimKind, 1, 1, 1}}, {{1, 1, 0, 0, 0, False, claimAccepted}}, {1},
   "a reader rejects an admitted claim"},
  {"a claim of a proposal an earlier refusal event binds",
   {{claimRefuseKind, 1, 1, 1}, {claimClaimKind, 1, 1, 1}}, {{1, 1, 0, 0, 0, False, claimAccepted}}, {1},
   "a reader rejects a claim of a proposal an earlier refusal event binds"},
  {"another proposal of the node and task after a refusal of one",
   {{claimRefuseKind, 1, 1, 1}, {claimClaimKind, 1, 1, 2}},
   {{1, 1, 0, 0, 0, False, claimWrittenState}, {1, 1, 0, 0, 0, False, claimAccepted}}, {1, 2}, None},
  {"a claim directly after its bound position", {{claimOtherKind, 0, 0, 0}, {claimClaimKind, 1, 1, 1}},
   {{1, 1, 1, 0, 0, False, claimAccepted}}, {1}, None},
  {"a claim under the proposal ID of a refused proposal with other fields",
   {{claimRefuseKind, 1, 1, 1}, {claimClaimKind, 1, 1, 2}},
   {{1, 1, 0, 0, 0, False, claimWrittenState}, {1, 1, 0, 0, 0, False, claimAccepted}}, {7, 7},
   "a reader rejects a claim under a proposal ID an earlier claim or refusal of its task binds"}};
claimReaderVerdict[ledger_, proposals_, ids_] := Module[{state},
  state = claimInitial[claimConfigA];
  state[[claimLedger]] = ledger;
  state[[claimProposals]] = proposals;
  state = Catch[claimCheckReader[state, ids]; None, claimViolationTag];
  If[state === None, None, First[state]]];
(* For each property that rejected a broken rule in the schedules, how many
   schedules still reject it with that property switched off. *)
claimSchedulePaths[rule_, failures_] := Module[{paths},
  paths = Table[
    claimAblated = {property};
    {property, Length[claimScheduleFailures[rule]]},
    {property, Union[Cases[failures, {_, message_String} :> message]]}];
  claimAblated = {};
  paths];
(* {label, configuration, depth}. B: a chain whose successor needs
   preparation, budget 1. A: two independent tasks, capacities 1, budget 1.
   C: node 1 enforces one slot of its own and is admitted with none, as after
   a decrease to zero while idle; node 2 has two, which a capacity decrease
   can lower; budget 2: node capacity binds from the first decision. Counted
   by the Python mirror for the true rule, with the states expanded (all but
   the last level) in brackets: B 34,394 (8,209), A 90,053 (19,589), C 38,482
   (6,542). A broken variant stops at its first rejecting configuration,
   trying B first. *)
claimChecks = {{"B", claimConfigB, 6 - claimDepthReduction}, {"A", claimConfigA, 6 - claimDepthReduction},
  {"C", claimConfigC, 5 - claimDepthReduction}};
(* The first configuration whose search rejects rule, as {label, result}, or
   None; a result that is no list is a timeout or a message. *)
claimSearchRejection[rule_] := Catch[
  Do[
    Module[{result},
      result = claimRun[check[[2]], rule, check[[3]]];
      If[!ListQ[result] || First[result] =!= claimPassResult, Throw[{check[[1]], result}, claimSearchTag]]],
    {check, claimChecks}];
  None, claimSearchTag];
(* Compute results in statements that print nothing. In Mathics a Print
   in the same statement can make Check return its failure value. *)
claimScheduleResult = claimScheduleFailures[claimNewRule];
requireTrue["claim admission: every schedule of vector 56 has the outcomes the text requires", If[claimScheduleResult === {}, True, {claimScheduleResult}]];
claimReaderFailures = Select[claimReaderCases, claimReaderVerdict[#[[2]], #[[3]], #[[4]]] =!= #[[5]] &];
requireTrue["claim admission: the reader gives each reader case its verdict", If[claimReaderFailures === {}, True, {claimReaderFailures}]];
If[claimDepthReduction != 0,
  Print["claim admission: depth reduction ", claimDepthReduction, " active, depths ", claimChecks[[All, 3]],
    ": state and outcome counts and the search's rejections are not asserted"]];
If[Min[claimChecks[[All, 3]]] < 1,
  Print["FAIL claim admission: the depth reduction ", claimDepthReduction, " leaves a run with no depth"];
  Exit[1]];
claimReached = ConstantArray[0, Length[claimReachedNames]];
claimRunsReported = 0;
claimResults = Table[claimRun[check[[2]], claimNewRule, check[[3]]], {check, claimChecks}];
If[!ListQ[claimResults] || Length[claimResults] != Length[claimChecks],
  Print["FAIL claim admission: the runs gave no result list: ", InputForm[claimResults]];
  Exit[1]];
Do[
  If[!ListQ[claimResults[[k]]] || First[claimResults[[k]]] =!= claimPassResult,
    Print["FAIL claim admission ", claimChecks[[k, 1]], ": ", InputForm[claimResults[[k]]]];
    Exit[1]];
  Print["claim admission ", claimChecks[[k, 1]], ": ", claimResults[[k, 2]], " states"];
  claimRunsReported++,
  {k, Length[claimChecks]}];
(* Count the completed runs and their full-depth mirror comparison together. *)
claimStates = Table[claimResults[[k, 2]], {k, Length[claimChecks]}];
claimReachedTable = Table[{claimReachedNames[[k]], claimReached[[k]]}, {k, Length[claimReachedNames]}];
Print["Claim admission outcomes reached: ", claimReachedTable];
requireTrue["claim admission: the runs B, A and C end in the pass result",
  Which[
    !TrueQ[claimRunsReported == 3 && Length[claimChecks] == 3],
      {"expected three runs", "reported", claimRunsReported, "configured", Length[claimChecks]},
    !IntegerQ[claimDepthReduction] || claimDepthReduction < 0 || !TrueQ[Min[claimChecks[[All, 3]]] >= 1],
      {"invalid depth reduction or run depth", claimDepthReduction, claimChecks[[All, 3]]},
    claimDepthReduction > 0, True,
    claimStates === claimStatesExpected && claimReached === claimReachedExpected, True,
    True, {"the counts differ from the Python mirror's", "states", claimStates, "expected", claimStatesExpected,
      "outcomes", claimReached, "expected", claimReachedExpected}]];
(* A broken variant must fail two schedules, still fail at least one without
   each property that rejected it, and fail the search
   (with a depth reduction, where it can); the search stops at the first
   rejecting run. *)
claimBrokenReported = 0;
claimVariantResults = Table[
  Module[{failures},
    failures = claimScheduleFailures[rule];
    {rule, failures, claimSchedulePaths[rule, failures], claimSearchRejection[rule]}],
  {rule, claimBrokenRules}];
If[!ListQ[claimVariantResults] || Length[claimVariantResults] != Length[claimBrokenRules],
  Print["FAIL claim admission: the broken rules gave no result list: ", InputForm[claimVariantResults]];
  Exit[1]];
Do[
  Module[{rule, failures, paths, search},
    {rule, failures, paths, search} = variant;
    If[failures === {},
      Print["FAIL claim admission: the broken rule ", rule, " passes every schedule"];
      Exit[1]];
    If[Length[failures] < 2,
      Print["FAIL claim admission: the broken rule ", rule, " fails one schedule only: ", InputForm[failures]];
      Exit[1]];
    Do[
      If[path[[2]] == 0,
        Print["FAIL claim admission: the broken rule ", rule, " passes every schedule without the property ",
          InputForm[path[[1]]]];
        Exit[1]],
      {path, paths}];
    If[search =!= None && !ListQ[search[[2]]],
      Print["FAIL claim admission, broken rule ", rule, " ", search[[1]], ": ", InputForm[search[[2]]]];
      Exit[1]];
    If[search === None && claimDepthReduction == 0,
      Print["FAIL claim admission: the broken rule ", rule, " passes the search"];
      Exit[1]];
    If[search === None,
      Print["claim admission: the broken rule ", rule, " is rejected by ", Length[failures],
        " of the schedules, and again without each property that rejected it; first ", InputForm[First[failures]]],
      Print["claim admission: the broken rule ", rule, " is rejected by ", Length[failures],
        " of the schedules, and again without each property that rejected it; first ", InputForm[First[failures]],
        "; the search rejects it in ", search[[1]], ": ", InputForm[search[[2]]]]];
    claimBrokenReported++],
  {variant, claimVariantResults}];
requireTrue["claim admission: each of the 24 broken rules is rejected",
  If[claimBrokenReported == 24 && Length[claimBrokenRules] == 24, True,
    {"expected 24 rejected rules", "reported", claimBrokenReported, "configured", Length[claimBrokenRules]}]];

(* The share among the nodes not held up (§28.3), as one node chooses it.
   The share of a node's continuation is taken among the executors of the
   head of the share's order and the node itself, less a draining node and
   a node held up: one whose claims still charged on its capacity leave
   less of it than the head's weight and that was admitted no claim after
   the claim the choosing node held before the one whose slot it fills; the
   choosing node always counts. The models above have no node held up (every other node there
   has room or a claim that recent), so their share is taken among every
   node. Checked here: the entry is defined in every static configuration
   and is the head where no other node counts; in a simulation of two
   one-slot nodes whose simultaneous choices see the state one claim
   behind, two nodes finishing tasks of one length in turn never meet on
   one task, and of two long tasks sorted first the second starts after
   two short ones while the first runs. Negative controls: a node that does
   not count itself takes no entry; the share among every executor keeps
   the head for a busy node (the second long task waits for the first to
   end); leaving out every node without room, or counting from the
   choosing node's last claim instead of the one before it, makes the two
   nodes in turn name one task. Not modelled: the first node, so whether
   its share at the tip agrees with the node's (the Go tests feed one event
   list to both); a third node that two choosers see differently, and a
   node of several slots, where two nodes can meet on one task at the cost
   of one refusal (§28.3). The simulation has two one-slot nodes only. *)
shareHeldRule = "held"; shareRoomRule = "room"; shareOwnSinceRule = "ownSince"; shareAllRule = "all";
shareNoSelfRule = "noSelf";
(* other = {name, capacity, used weight, number of its latest claim,
   draining}: whether it counts for a node choosing whose claim before its
   last is numbered since and its last own. *)
shareCounts[rule_, other_, weight_, since_, own_] := Which[
  rule === shareAllRule, True,
  other[[5]], False,
  rule === shareRoomRule, other[[3]] + weight <= other[[2]],
  rule === shareOwnSinceRule, other[[3]] + weight <= other[[2]] || other[[4]] > own,
  True, other[[3]] + weight <= other[[2]] || other[[4]] > since];
shareTakersOf[rule_, self_, others_, weight_, since_, own_] := Sort[Join[If[rule === shareNoSelfRule, {}, {self}],
  #[[1]] & /@ Select[others, shareCounts[rule, #, weight, since, own] &]]];
(* the entry, 1-based, the node takes of a pool of length entries; None
   where the node is not among the takers *)
shareEntryOf[rule_, self_, others_, weight_, since_, own_, entries_] := Module[
  {takers = shareTakersOf[rule, self, others, weight, since, own], rank},
  rank = Position[takers, self];
  If[rank === {} || entries == 0, None, Floor[(rank[[1, 1]] - 1) entries / Length[takers]] + 1]];
(* Static configurations: node n2 of three chooses; each other node has
   capacity 1 or 2, a used weight, a latest claim before (0) or after (2)
   the choosing node's claim before its last (1), and may drain; the head
   weighs 1 or 2; the pool holds 1, 2 or 4 entries. *)
shareOtherStates = Flatten[Table[{c, u, l, d}, {c, {1, 2}}, {u, 0, c}, {l, {0, 2}}, {d, {False, True}}], 3];
shareStaticConfigs = Flatten[Table[{"n2", Prepend[o1, "n1"], Prepend[o3, "n3"], w, n},
  {o1, shareOtherStates}, {o3, shareOtherStates}, {w, {1, 2}}, {n, {1, 2, 4}}], 3];
shareStaticEntry[rule_, cfg_] := shareEntryOf[rule, cfg[[1]], {cfg[[2]], cfg[[3]]}, cfg[[4]], 1, 1, cfg[[5]]];
shareDefined[rule_] := AllTrue[shareStaticConfigs, Function[cfg, With[{entry = shareStaticEntry[rule, cfg]}, IntegerQ[entry] && 1 <= entry <= cfg[[5]]]]];
shareAloneTakesHead[rule_] := AllTrue[Select[shareStaticConfigs,
    !shareCounts[shareHeldRule, #[[2]], #[[4]], 1, 1] && !shareCounts[shareHeldRule, #[[3]], #[[4]], 1, 1] &],
  shareStaticEntry[rule, #] === 1 &];
(* Two one-slot nodes n1, n2 in whole time steps. Nodes that finish in the
   same step choose together from the state before the step: neither sees
   the other's finish or new claim, a feed one claim behind. In name order
   a node whose pick another took this step is refused once (a collision)
   and picks again from the state after the earlier claims. Returns
   {collisions, start of each task}. *)
shareSimulate[rule_, durations_] := Module[{pool = First /@ durations, names = {"n1", "n2"}, task = {None, None},
    ending = {0, 0}, claim = {0, 0}, previous = {0, 0}, claims = 0, collisions = 0, starts = {}, t = 0,
    choosers, before, taken, view, others, entry, pick},
  While[(pool =!= {} || AnyTrue[{1, 2}, ending[[#]] > t &]) && t < 100,
    choosers = Select[{1, 2}, ending[[#]] <= t &];
    before = {pool, task, claim};
    taken = {};
    Do[
      If[pool === {}, Continue[]];
      others = Table[{names[[o]], 1, If[before[[2, o]] =!= None, 1, 0], before[[3, o]], False},
        {o, DeleteCases[{1, 2}, node]}];
      entry = shareEntryOf[rule, names[[node]], others, 1, previous[[node]], claim[[node]], Length[before[[1]]]];
      pick = before[[1, entry]];
      If[!MemberQ[pool, pick],
        collisions++;
        others = Table[{names[[o]], 1, If[task[[o]] =!= None, 1, 0], claim[[o]], False},
          {o, DeleteCases[{1, 2}, node]}];
        entry = shareEntryOf[rule, names[[node]], others, 1, previous[[node]], claim[[node]], Length[pool]];
        pick = pool[[entry]]];
      pool = DeleteCases[pool, pick];
      claims++; previous[[node]] = claim[[node]]; claim[[node]] = claims;
      task[[node]] = pick; ending[[node]] = t + First[Cases[durations, {pick, d_} :> d]]; AppendTo[starts, {pick, t}],
      {node, choosers}];
    t++];
  {collisions, starts, t}];
shareLockstep = Table[{"a" <> ToString[k], 1}, {k, 8}];
shareSkew = Join[{{"L1", 6}, {"L2", 6}}, Table[{"s" <> ToString[k], 1}, {k, 8}]];
shareSkewStart[rule_] := First[Cases[shareSimulate[rule, shareSkew][[2]], {"L2", start_} :> start]];
requireTrue["share among the nodes not held up, as one node chooses it: in 2,400 configurations of a node choosing among three the entry is defined, and in the 1,020 where neither other node counts the node takes the head; in two one-slot nodes' simulation, finishing in turn they never name one task, and the second long task starts at step 2 while the first runs to step 6, every task once, done at step 10",
  Length[shareStaticConfigs] == 2400 && shareDefined[shareHeldRule] &&
    Length[Select[shareStaticConfigs, !shareCounts[shareHeldRule, #[[2]], #[[4]], 1, 1] &&
      !shareCounts[shareHeldRule, #[[3]], #[[4]], 1, 1] &]] == 1020 && shareAloneTakesHead[shareHeldRule] &&
    shareSimulate[shareHeldRule, shareLockstep][[1]] == 0 && shareSimulate[shareHeldRule, shareSkew][[1]] == 0 &&
    shareSkewStart[shareHeldRule] == 2 && shareSimulate[shareHeldRule, shareSkew][[3]] == 10 &&
    Sort[First /@ shareSimulate[shareHeldRule, shareSkew][[2]]] === Sort[First /@ shareSkew]];
requireTrue["share among the nodes not held up, negative controls: a node not counting itself takes no entry, the share among every executor keeps the head for a busy node (second long task at step 6, done at 12), and leaving out every node without room or counting from the last claim makes nodes finishing in turn name one task",
  !shareDefined[shareNoSelfRule] && !shareAloneTakesHead[shareAllRule] && shareSkewStart[shareAllRule] == 6 &&
    shareSimulate[shareAllRule, shareSkew][[3]] == 12 && shareSimulate[shareRoomRule, shareLockstep][[1]] > 0 &&
    shareSimulate[shareOwnSinceRule, shareLockstep][[1]] > 0];

(* Expected completion-time objective over execution histories, with the law
   of (D, E) on the selected longest path as its summary. The laws below are
   examples; the general equality is the change of variables in the text. *)
objectiveHistories = Table[{objectiveMass[k], objectiveD[k], objectiveE[k]}, {k, 3}];
AppendTo[objectiveHistories, {objectiveMass[4], objectiveD[1], objectiveE[1]}];
objectiveImage = Table[{Total[First /@ Select[objectiveHistories, Rest[#] === pair &]], pair},
  {pair, Union[Rest /@ objectiveHistories]}];
requireTrue["expected objective, finite histories: the sum of p C over four histories equals the sum of (D + E) under the image law, whose three values merge two histories",
  Length[objectiveImage] == 3 &&
    Expand[Total[(#[[1]] (#[[2]] + #[[3]])) & /@ objectiveHistories]] ===
      Expand[Total[(#[[1]] Total[#[[2]]]) & /@ objectiveImage]]];

objectiveIntegral[integrand_] := Integrate[Integrate[integrand, {x, 0, Infinity}], {y, 0, Infinity}];
objectiveExponential = 2 3 Exp[-2 x - 3 y];
requireTrue["expected objective, independent exponential density with rates 2 and 3: total mass 1 and E[D + E] = 1/2 + 1/3",
  objectiveIntegral[objectiveExponential] == 1 &&
    objectiveIntegral[(x + y) objectiveExponential] == 1/2 + 1/3];
objectiveDependent[t_] := Exp[-x - y] (1 + t (1 - 2 Exp[-x]) (1 - 2 Exp[-y]));
requireTrue["expected objective, dependent density (FGM copula on unit exponentials, t = -1, 0, 1/2, 1): total mass 1 and E[D + E] = 2 for every t, while E[D E] = 1 + t/4 changes, so no independence is needed",
  AllTrue[{-1, 0, 1/2, 1}, Function[t,
    objectiveIntegral[objectiveDependent[t]] == 1 &&
      objectiveIntegral[(x + y) objectiveDependent[t]] == 2 &&
      objectiveIntegral[x y objectiveDependent[t]] == 1 + t/4]]];
requireTrue["expected objective, mixed law: with an atom of mass q at C = 0 beside that exponential density, E[C] = (1 - q)(1/2 + 1/3), and the density part carries mass 1 - q only",
  Expand[q 0 + objectiveIntegral[(1 - q) (x + y) objectiveExponential] - (1 - q) (1/2 + 1/3)] === 0 &&
    Expand[objectiveIntegral[(1 - q) objectiveExponential] - (1 - q)] === 0];

(* Two strategies with completion times (x1, x2) and (y1, y2) on two shared
   outcomes of probability p and 1 - p. *)
objectiveMinOfMeans[{p_, x1_, x2_, y1_, y2_}] := Min[p x1 + (1 - p) x2, p y1 + (1 - p) y2];
objectiveMeanOfMins[{p_, x1_, x2_, y1_, y2_}] := p Min[x1, y1] + (1 - p) Min[x2, y2];
objectiveGrid = Flatten[Table[{p, x1, x2, y1, y2},
  {p, {0, 1/4, 1/2, 3/4, 1}}, {x1, 0, 3}, {x2, 0, 3}, {y1, 0, 3}, {y2, 0, 3}], 4];
requireTrue["expected objective, the minimum outside the expectation: min E = 2 against E min = 1 in the example, and min E >= E min at all 1,280 grid points, strictly at 216",
  objectiveMinOfMeans[{1/2, 1, 3, 3, 1}] == 2 && objectiveMeanOfMins[{1/2, 1, 3, 3, 1}] == 1 &&
    Length[objectiveGrid] == 1280 &&
    AllTrue[objectiveGrid, objectiveMinOfMeans[#] >= objectiveMeanOfMins[#] &] &&
    Length[Select[objectiveGrid, objectiveMinOfMeans[#] > objectiveMeanOfMins[#] &]] == 216];
objectivePaths = {{3, 1}, {1, 3}};
requireTrue["expected objective, D and E on the same path: paths (3, 1) and (1, 3) complete at 4, while separately selected maxima give 6",
  Max[Total /@ objectivePaths] == 4 &&
    Max[First /@ objectivePaths] + Max[Last /@ objectivePaths] == 6];
requireTrue["expected objective, classical additivity: two histories of probability 1/4 add to 1/2, while amplitudes 1/2 and -1/2 give |sum|^2 = 0 against a sum of squares of 1/2",
  1/4 + 1/4 == 1/2 && Abs[1/2 + (-1/2)]^2 == 0 && Abs[1/2]^2 + Abs[-1/2]^2 == 1/2];

(* Section 27.11, W334: a roster member that some composed repository names and
   that no fleet link from the entry reaches. A fleet is a directed link graph,
   {from, to} meaning `from` holds a link to `to`; rosters are {repository,
   members} pairs. The reached set is the closure of the entry along links, not
   entering a repository excluded through repositoryOverrides or one a link
   finding names (a declared link whose checkout is missing during a
   configuration computation); the unreached set is every roster member a
   reached repository names, minus the reached, the excluded and those a link
   finding names. *)
fleetReached[links_, entry_, excluded_, findings_] := FixedPoint[
  Function[reached, Union[reached, Cases[links,
    {from_, to_} /; MemberQ[reached, from] && !MemberQ[excluded, to] && !MemberQ[findings, to] :> to]]],
  {entry}];
fleetUnreached[rosters_, links_, entry_, excluded_, findings_] := Module[
  {reached = fleetReached[links, entry, excluded, findings]},
  Complement[Union @@ Join[{{}}, Last /@ Select[rosters, MemberQ[reached, First[#]] &]],
    reached, excluded, findings]];
fleetNamedBy[rosters_, links_, entry_, excluded_, findings_, peer_] := Module[
  {reached = fleetReached[links, entry, excluded, findings]},
  Sort[First /@ Select[rosters, MemberQ[reached, First[#]] && MemberQ[Last[#], peer] &]]];
fleetBoth[pairs_] := Join[pairs, Reverse /@ pairs];
fleetFullRosters[repos_] := Table[{r, DeleteCases[repos, r]}, {r, repos}];

requireTrue["W334 on five fleets: a two-sided star and a two-sided chain report none from any entry; a one-sided link reports the linker from the unlinked side and nothing from the linking side; an excluded peer is not reported, and the same fleet without the exclusion reports it; a peer named by two rosters is reported once, named by both; a peer a link finding names is not reported again",
  Module[{star, chain, apiSdk = {"api", "sdk"}, web3 = {"api", "sdk", "web"}},
    star = fleetBoth[{{"api", "sdk"}, {"api", "web"}}];
    chain = fleetBoth[{{"a", "b"}, {"b", "c"}}];
    AllTrue[web3, fleetUnreached[fleetFullRosters[web3], star, #, {}, {}] === {} &] &&
    AllTrue[{"a", "b", "c"}, fleetUnreached[fleetFullRosters[{"a", "b", "c"}], chain, #, {}, {}] === {} &] &&
    fleetUnreached[fleetFullRosters[apiSdk], {{"api", "sdk"}}, "sdk", {}, {}] === {"api"} &&
    fleetUnreached[fleetFullRosters[apiSdk], {{"api", "sdk"}}, "api", {}, {}] === {} &&
    fleetUnreached[fleetFullRosters[web3], fleetBoth[{{"api", "sdk"}}], "api", {"web"}, {}] === {} &&
    fleetUnreached[fleetFullRosters[web3], fleetBoth[{{"api", "sdk"}}], "api", {}, {}] === {"web"} &&
    fleetUnreached[fleetFullRosters[web3], fleetBoth[{{"sdk", "web"}}], "sdk", {}, {}] === {"api"} &&
    fleetNamedBy[fleetFullRosters[web3], fleetBoth[{{"sdk", "web"}}], "sdk", {}, {}, "api"] === {"sdk", "web"} &&
    fleetUnreached[fleetFullRosters[apiSdk], {{"api", "sdk"}}, "api", {}, {"sdk"}] === {}]];

fleetRepos = {"a", "b", "c", "d"};
fleetGraphs = fleetBoth /@ Subsets[Subsets[fleetRepos, {2}]];
fleetConnected = Select[fleetGraphs, Length[fleetReached[#, "a", {}, {}]] == 4 &];
requireTrue["W334, every two-sided link graph over four repositories with full rosters (64): the 38 connected ones report none from any entry, and each of the 26 others reports a non-empty set from every entry",
  Length[fleetGraphs] == 64 && Length[fleetConnected] == 38 &&
    AllTrue[fleetConnected, Function[links,
      AllTrue[fleetRepos, fleetUnreached[fleetFullRosters[fleetRepos], links, #, {}, {}] === {} &]]] &&
    AllTrue[Complement[fleetGraphs, fleetConnected], Function[links,
      AllTrue[fleetRepos, fleetUnreached[fleetFullRosters[fleetRepos], links, #, {}, {}] =!= {} &]]]];

(* Section 27.11, a fleet link URL that could carry a credential. The URL is
   committed in .gitmodules, so the rule is a predicate over a row {scheme,
   user, password, readable, scp, local}: the scheme a "scheme://" value
   states ("none" otherwise), whether a user part and a password are written,
   whether a scheme-carrying value can be parsed, and whether the value is in
   git's scp form [user@]host:path or is a local path. The predicate follows
   the order the rule is applied in: a local path is accepted, an scp-form
   value is refused only for a password, an unreadable scheme value is refused,
   and a user part is refused unless it is a bare ssh account. *)
linkUrlRows = Select[Tuples[{{"none", "ssh", "https", "http", "file", "git"},
    {True, False}, {True, False}, {True, False}, {True, False}, {True, False}}],
  Function[row, Module[{s = row[[1]], u = row[[2]], p = row[[3]], ok = row[[4]], scp = row[[5]], loc = row[[6]]},
    (!p || u) && !(scp && loc) &&
    If[scp || loc, s === "none" && ok && !(loc && u), s =!= "none"]]]];
linkUrlRefusedQ[{s_, u_, p_, ok_, scp_, loc_}] := Which[
  loc, False,
  scp, p,
  !ok, True,
  u && (s =!= "ssh" || p), True,
  True, False];
linkUrlAcceptedSet[{s_, u_, p_, ok_, scp_, loc_}] :=
  loc || (scp && !p) || (!scp && ok && (!u || (s === "ssh" && !p)));
(* The cases TestRequireCredentialFreeURLAcceptsAnAccountAndRefusesASecret pins,
   as {value, row, refused}. *)
linkUrlPinned = {
  {"ssh://git@example.test/acme/sdk.git", {"ssh", True, False, True, False, False}, False},
  {"git@example.test:acme/sdk.git", {"none", True, False, True, True, False}, False},
  {"example.test:acme/sdk.git", {"none", False, False, True, True, False}, False},
  {"https://example.test/acme/sdk.git", {"https", False, False, True, False, False}, False},
  {"file:///srv/git/sdk.git", {"file", False, False, True, False, False}, False},
  {"/srv/git/sdk.git", {"none", False, False, True, False, True}, False},
  {"../sdk.git", {"none", False, False, True, False, True}, False},
  {"https://deploy:SECRET@example.test/sdk.git", {"https", True, True, True, False, False}, True},
  {"ssh://git:SECRET@example.test/sdk.git", {"ssh", True, True, True, False, False}, True},
  {"https://SECRET@example.test/sdk.git", {"https", True, False, True, False, False}, True},
  {"deploy:SECRET@example.test:acme/sdk.git", {"none", True, True, True, True, False}, True},
  {"https://deploy:SECRET%zz@example.test/sdk.git", {"https", True, True, False, False, False}, True}};

requireTrue["fleet link URLs, the whole table (34 rows): every row with a password is refused, every http or https row with a user part is refused, and the accepted rows are exactly those with no user information in a readable value, a bare account under ssh or in scp form, or a local path",
  Length[linkUrlRows] == 34 &&
    AllTrue[Select[linkUrlRows, #[[3]] &], linkUrlRefusedQ] &&
    AllTrue[Select[linkUrlRows, MemberQ[{"http", "https"}, #[[1]]] && #[[2]] &], linkUrlRefusedQ] &&
    AllTrue[linkUrlRows, (!linkUrlRefusedQ[#]) === linkUrlAcceptedSet[#] &]];

requireTrue["fleet link URLs: the table agrees row by row with the 12 cases the Go test pins (7 accepted, 5 refused), and each pinned row is a row of the table",
  Length[linkUrlPinned] == 12 && Count[linkUrlPinned, {_, _, False}] == 7 &&
    AllTrue[linkUrlPinned, MemberQ[linkUrlRows, #[[2]]] && linkUrlRefusedQ[#[[2]]] === #[[3]] &]];

requireTrue["fleet link URLs, negative control: the earlier reading that refuses any user information refuses the pinned bare ssh account in both spellings",
  Module[{anyUser = Function[row, !row[[6]] && (row[[2]] || (!row[[5]] && !row[[4]]))]},
    Select[linkUrlPinned, anyUser[#[[2]]] =!= #[[3]] &][[All, 1]] ===
      {"ssh://git@example.test/acme/sdk.git", "git@example.test:acme/sdk.git"}]];

(* A claim held ahead (§28.3): a node whose slot is held by its running task P proposes a
   claim of another task B, its lease intent taking over P's lease weight, and starts B's
   command only once P's command has ended. Safety and liveness by enumeration of every
   interleaving: node n1 (one slot) runs P and may claim B ahead; node n2 (one slot) is busy
   with another task or free and may claim B by the ordinary rule. The first node decides,
   may crash between deciding and persisting, and may stop the run; n1 may crash once at any
   step, and its processes may outlive the crash. Checked: at most one command on n1, at most
   one persisted claim of B, n1's ordinary charge within its slot and at most one claim held
   ahead, no command without the node's own persisted claim or after its Cancel, no claim
   ahead proposed while n2 is free, and a final state (B's terminal, P's terminal or the run
   stopped, no command of B left running) reachable from every state without a further crash.
   Negative controls: a start that does not wait for P's end, a restarted node that starts
   its claim without a pending ref, a first node that does not check that B is unclaimed, a
   start that does not read the task ref again and a node without the share's condition each
   break the property named. Not modelled: weights other than one, several slots, a third
   node, a process group not known stopped (whose claim ahead never starts), and the
   deadline; the Go tests cover them. *)
(* state: {p, known, b, claim, by, ahead, n2, stop, crashed, claims, lateRun}
   p      P's command on n1: "run", "end", or "fin" (its terminal is written)
   known  n1 knows P's command ended (lost at a crash)
   b      n1's attempt of B: "none", "intent", "granted", "pending", "run", "end", "rel",
          after a crash "orph" (no pending ref), "orphPend", "orphRun", "orphEnd"
   claim  the ledger for B: "none", "dec" (decided, not persisted), "claimed", "refused", "term"
   by     the node of the persisted claim: None, "n1", "n2"
   ahead  the ledger counts n1's claim of B apart (1) or not (0)
   n2     "busy", "free", "runB", "done"
   stop   the run is stopping; crashed: n1 crashed; claims: persisted claims of B;
   lateRun: a command of B started after its Cancel *)
aheadInit[n2_] := {"run", False, "none", "none", None, 0, n2, False, False, 0, False};
aheadSpec = "spec"; aheadNoWait = "noWait"; aheadAdopt = "adopt"; aheadNoFairness = "noFairness";
aheadNoClaimCheck = "noClaimCheck"; aheadNoReread = "noReread";
aheadRunning[s_] := Boole[s[[1]] === "run"] + Boole[MemberQ[{"run", "orphRun"}, s[[3]]]];
aheadOrdinary[s_] := Boole[s[[1]] =!= "fin"] + Boole[s[[4]] === "claimed" && s[[5]] === "n1" && s[[6]] == 0];
aheadStep[s_, rule_, withCrash_] := Module[{p = s[[1]], known = s[[2]], b = s[[3]], claim = s[[4]], by = s[[5]],
    ahead = s[[6]], n2 = s[[7]], stop = s[[8]], crashed = s[[9]], claims = s[[10]], late = s[[11]], out = {}, set},
  set[pairs_] := AppendTo[out, ReplacePart[s, pairs]];
  (* n1 proposes B ahead while P runs, its lease intent on P's weight, only where its feed shows
     n2 busy: with n2 free the share's pool of one task is smaller than its two takers *)
  If[!crashed && p === "run" && b === "none" && claim =!= "term" && (n2 =!= "free" || rule === aheadNoFairness),
    set[{3 -> "intent"}]];
  (* the first node decides n1's proposal: B unclaimed and the run not stopping; P's charge
     is the claim of n1 that admits B as held ahead *)
  If[b === "intent" && claim === "none", If[!stop, set[{4 -> "dec"}], set[{4 -> "refused"}]]];
  If[claim === "dec", set[{4 -> "claimed", 5 -> "n1", 6 -> If[p =!= "fin", 1, 0], 10 -> claims + 1}];
    set[{4 -> "none"}]];
  (* n1 reads the answer, by receipt or by the ledger *)
  If[b === "intent" && claim === "claimed" && by === "n1", set[{3 -> "granted"}]];
  If[b === "intent" && (claim === "refused" || claim === "term" || claim === "claimed" && by === "n2"),
    set[{3 -> "rel"}]];
  (* the start: the pending ref only after P's command ended, then the task ref read again *)
  If[b === "granted" && (known || rule === aheadNoWait), set[{3 -> "pending"}]];
  If[b === "pending",
    If[!stop || rule === aheadNoReread, set[{3 -> "run", 11 -> late || stop}], set[{3 -> "rel", 4 -> "term"}]]];
  If[b === "run", set[{3 -> "end"}]];
  If[b === "end", set[{3 -> "rel", 4 -> "term", 6 -> 0}]];
  (* P's command ends; its Result is settled later, which releases its charge to the claim ahead *)
  If[p === "run", set[{1 -> "end", 2 -> !crashed}]];
  If[p === "end" && !crashed, set[{1 -> "fin", 6 -> 0}]];
  (* n2: its own task ends; free, it proposes B, the first node checks B is unclaimed *)
  If[n2 === "busy", set[{7 -> "free"}]];
  If[n2 === "free" && (claim === "none" || claim === "refused" || rule === aheadNoClaimCheck && claim =!= "term"),
    set[{7 -> "runB", 4 -> "claimed", 5 -> "n2", 6 -> 0, 10 -> claims + 1}]];
  If[n2 === "runB", set[{7 -> "done", 4 -> "term"}]];
  (* the run stops: a claim not yet started gets its Cancel (read at the start above) *)
  If[!stop, set[{8 -> True}]];
  (* n1 crashes once: what it knew is lost, its leases stay; a restarted node never starts a
     claim held ahead that has no pending ref; P and B processes may outlive the crash *)
  If[withCrash && !crashed,
    set[{9 -> True, 2 -> False, 3 -> Switch[b, "intent", "orph", "granted", "orph", "pending", "orphPend",
      "run", "orphRun", "end", "orphEnd", _, b]}]];
  If[b === "orphRun", set[{3 -> "orphEnd"}]];
  If[rule === aheadAdopt && b === "orph" && claim === "claimed", set[{3 -> "run"}]];
  (* after the crash the first node fences: an attempt without a pending ref is settled as never
     started; P's and an uncertain attempt's outcome stop the run *)
  If[crashed && b === "orph" && claim === "claimed" && by === "n1", set[{3 -> "rel", 4 -> "term", 6 -> 0}]];
  If[crashed && !stop, set[{8 -> True}]];
  If[crashed && p === "end", set[{1 -> "fin", 6 -> 0}]];
  If[crashed && MemberQ[{"orphPend", "orphEnd"}, b] && stop, set[{3 -> "rel", 4 -> "term", 6 -> 0}]];
  out];
aheadExplore[init_, rule_, withCrash_] := Module[{all = {init}, frontier = {init}, next},
  While[frontier =!= {},
    next = Complement[Union[Flatten[aheadStep[#, rule, withCrash] & /@ frontier, 1]], all];
    all = Union[all, next]; frontier = next];
  all];
aheadOneCommand[s_] := aheadRunning[s] <= 1;
aheadOneClaim[s_] := s[[10]] <= 1;
aheadNotLate[s_] := !s[[11]];
aheadOwnClaim[s_] := (!MemberQ[{"pending", "run", "end"}, s[[3]]] || MemberQ[{"claimed", "term"}, s[[4]]] && s[[5]] === "n1") &&
  (s[[7]] =!= "runB" || s[[5]] === "n2");
aheadSafe[s_] := aheadOneCommand[s] && aheadOneClaim[s] && aheadOrdinary[s] <= 1 && s[[6]] <= 1 && aheadNotLate[s] &&
  aheadOwnClaim[s];
aheadFinal[s_] := s[[4]] === "term" && (s[[1]] === "fin" || s[[8]]) && !MemberQ[{"pending", "run", "orphRun"}, s[[3]]];
(* liveness: from every reachable state, with no further crash, a final state is reachable;
   computed backwards from the final states over the successors without a crash *)
aheadLive[states_, rule_] := Module[{index, succ, good, changed = True},
  Do[index[states[[j]]] = j, {j, Length[states]}];
  succ = Table[(index[#] & /@ aheadStep[states[[i]], rule, False]), {i, Length[states]}];
  good = aheadFinal /@ states;
  While[changed,
    changed = False;
    Do[If[!good[[i]] && AnyTrue[succ[[i]], good[[#]] &], good[[i]] = True; changed = True], {i, Length[states]}]];
  AllTrue[good, TrueQ]];
(* a claim held ahead is proposed only while n2 is not free *)
aheadFair[states_, rule_] := AllTrue[states, Function[st,
  AllTrue[aheadStep[st, rule, True], !(st[[3]] === "none" && #[[3]] === "intent" && st[[7]] === "free") &]]];

aheadStates = Table[aheadExplore[aheadInit[n2], aheadSpec, True], {n2, {"busy", "free"}}];
requireTrue["claim held ahead: every state of both starts (n2 busy or free), a crash of n1 at every step and a first-node crash between deciding and persisting included, runs at most one command on n1, persists at most one claim of B, keeps n1's ordinary charge within its slot and at most one claim ahead, starts no command without its persisted claim or after its Cancel, proposes no claim ahead while n2 is free, and reaches the end of B from every state",
  AllTrue[aheadStates, AllTrue[#, aheadSafe] &] && AllTrue[aheadStates, aheadLive[#, aheadSpec] &] &&
    AllTrue[aheadStates, aheadFair[#, aheadSpec] &] &&
    MemberQ[aheadStates[[1]], {"end", True, "run", __}] &&
    !MemberQ[aheadStates[[2]], {_, _, "granted", __}] ];
(* negative controls, one check each: every weakened rule must break the property it guards *)
requireTrue["claim held ahead, negative control: a start that does not wait for the predecessor's end runs two commands on n1",
  !AllTrue[aheadExplore[aheadInit["busy"], aheadNoWait, True], aheadOneCommand]];
requireTrue["claim held ahead, negative control: a restarted node that starts its claim without a pending ref runs two commands on n1 and runs B without a claim of its own",
  With[{states = aheadExplore[aheadInit["busy"], aheadAdopt, True]}, !AllTrue[states, aheadOneCommand] && !AllTrue[states, aheadOwnClaim]]];
requireTrue["claim held ahead, negative control: a first node that does not check that B is unclaimed persists two claims of B",
  !AllTrue[aheadExplore[aheadInit["busy"], aheadNoClaimCheck, True], aheadOneClaim]];
requireTrue["claim held ahead, negative control: a start that does not read the task ref again starts B after its Cancel",
  !AllTrue[aheadExplore[aheadInit["busy"], aheadNoReread, True], aheadNotLate]];
requireTrue["claim held ahead, negative control: a node without the share's condition proposes a claim ahead while n2 is free",
  !aheadFair[aheadExplore[aheadInit["free"], aheadNoFairness, True], aheadNoFairness]];

(* Schedules of the six measured shapes (EXPERIMENT-MEASUREMENTS.md) with every cost zero:
   two one-slot nodes, a node takes its share when idle, a finished node sends a
   continuation for its share, and with claims held ahead a node whose slot is busy claims
   one task ahead, which starts when its running task ends. Events at one time are taken
   settlements first, then ends, then claims ahead, then continuations, each in node or task
   order; a node tries a claim ahead 5 ms after a start and at every settlement. The rule:
   no task the node may claim has P as its only predecessor without a terminal, the share's
   pool holds at least as many entries as its takers, and the node names the entry the share
   gives the last taker. Checked: every shape completes no later than without claims ahead,
   every task once, and claims ahead are taken in wide, long, skew and chains. Negative
   controls: naming the node's own share entry delays skew by 3,300 ms, dropping the first
   condition delays chains by 1,250 ms, and dropping the pool's condition by 500 ms. With
   costs, and on other graphs, the rule can complete later (DESIGN-HISTORY.md, 2026-12-26). *)
aheadShapes = {
  {"wide", Table[{250, {}}, {16}]},
  {"long", Table[{2000, {}}, {8}]},
  {"skew", Table[{If[i <= 2, 4000, 100], {}}, {i, 16}]},
  {"chain", Table[{100, If[i > 1, {i - 1}, {}]}, {i, 12}]},
  {"ladder", Table[{1000, If[i > 2, {2 Quotient[i - 1, 2] - 1, 2 Quotient[i - 1, 2]}, {}]}, {i, 10}]},
  {"chains", Module[{out = {}, n = 0, prev},
    Do[prev = 0; Do[n++; AppendTo[out, {If[u <= 4, 750, 250], If[prev > 0, {prev}, {}]}]; prev = n, {len}],
      {u, 1, 8}, {len, {{1, 2, 4, 8, 1, 1, 1, 1}[[u]]}}]; out]}};
aheadPathLengths[tasks_] := Module[{pl, succ = Table[{}, {Length[tasks]}]},
  Do[Do[AppendTo[succ[[p]], t], {p, tasks[[t, 2]]}], {t, Length[tasks]}];
  Do[pl[t] = 1 + Max[Append[pl /@ succ[[t]], 0]], {t, Length[tasks], 1, -1}];
  Table[pl[t], {t, Length[tasks]}]];
(* variant: "none" (no claim ahead, today), "rule" (the rule), "share" (the claim ahead
   names the node's own share entry), "noReadied" (no readied-first condition), "noPool"
   (no condition on the pool's size) *)
aheadSchedule[tasks_, variant_] := Module[{n = Length[tasks], pl, state, remaining, claims = {{}, {}},
    running = {None, None}, held = {None, None}, aheadCount = 0, ends, events = {}, seq = 0, pool, lastClaim, before,
    takers, share, claimOf, start, tryAhead, tryIdle, ev, at, kind, data, t, s, m},
  pl = aheadPathLengths[tasks];
  remaining = Length[#[[2]]] & /@ tasks;
  state = If[# == 0, "ready", "wait"] & /@ remaining;
  ends = Table[0, {n}];
  pool[] := SortBy[Select[Range[n], state[[#]] === "ready" &], {-pl[[#]], #} &];
  lastClaim[x_] := If[claims[[x]] === {}, 0, Last[claims[[x]]]];
  before[x_, ref_] := With[{prior = Select[claims[[x]], # < ref &]}, If[prior === {}, None, Last[prior]]];
  takers[x_, ref_] := Module[{since = before[x, ref], y = 3 - x, room, heldUp},
    room = running[[y]] === None && held[[y]] === None;
    heldUp = !room && If[since === None, claims[[y]] === {}, lastClaim[y] <= since];
    Sort[If[heldUp, {x}, {x, y}]]];
  share[p_, x_, tk_] := p[[Floor[(First[First[Position[tk, x]]] - 1) Length[p] / Length[tk]] + 1]];
  claimOf[x_, task_] := (seq++; AppendTo[claims[[x]], seq]; state[[task]] = "claimed"; seq);
  start[x_, task_, sq_, time_] := (running[[x]] = {task, sq, time + tasks[[task, 1]]};
    AppendTo[events, {time + tasks[[task, 1]], 1, x, "end", x}]);
  tryAhead[x_] := Module[{p, tk, pick},
    If[variant === "none" || held[[x]] =!= None || running[[x]] === None, Return[Null]];
    If[variant =!= "noReadied" && AnyTrue[Range[n], MemberQ[tasks[[#, 2]], running[[x, 1]]] && remaining[[#]] == 1 &],
      Return[Null]];
    p = pool[];
    If[p === {}, Return[Null]];
    tk = takers[x, running[[x, 2]]];
    If[variant =!= "noPool" && Length[p] < Length[tk], Return[Null]];
    pick = If[variant === "share", share[p, x, tk], p[[Floor[(Length[tk] - 1) Length[p] / Length[tk]] + 1]]];
    aheadCount++; held[[x]] = {pick, claimOf[x, pick]}];
  tryIdle[x_, time_] := Module[{p, tk, pick, sq},
    If[running[[x]] =!= None || held[[x]] =!= None, Return[Null]];
    p = pool[];
    If[p === {}, Return[Null]];
    tk = takers[x, lastClaim[x] + 1];
    pick = share[p, x, tk];
    sq = claimOf[x, pick];
    start[x, pick, sq, time];
    AppendTo[events, {time + 5, 2, x, "ahead", x}]];
  tryIdle[1, 0]; tryIdle[2, 0];
  While[events =!= {},
    ev = First[SortBy[events, {#[[1]], #[[2]], #[[3]]} &]];
    events = DeleteCases[events, ev, {1}, 1];
    {at, kind, data} = {ev[[1]], ev[[4]], ev[[5]]};
    Which[
      kind === "end",
        {t, s} = Take[running[[data]], 2]; running[[data]] = None; ends[[t]] = at;
        AppendTo[events, {at, 0, t, "settle", t}];
        If[held[[data]] =!= None,
          start[data, held[[data, 1]], held[[data, 2]], at]; held[[data]] = None;
          AppendTo[events, {at + 5, 2, data, "ahead", data}],
          AppendTo[events, {at, 3, 10000 data + s, "cont", {data, s}}]],
      kind === "settle",
        state[[data]] = "done";
        Do[If[MemberQ[tasks[[u, 2]], data], remaining[[u]]--; If[remaining[[u]] == 0, state[[u]] = "ready"]], {u, n}];
        tryAhead[1]; tryAhead[2],
      kind === "cont",
        m = data[[1]];
        If[running[[m]] === None && held[[m]] === None,
          If[pool[] =!= {},
            With[{pick = share[pool[], m, takers[m, data[[2]]]]},
              start[m, pick, claimOf[m, pick], at]; AppendTo[events, {at + 5, 2, m, "ahead", m}]]];
          tryIdle[1, at]; tryIdle[2, at]],
      kind === "ahead", tryAhead[data]]];
  {Max[ends], Sort[Flatten[claims]] === Range[n] && AllTrue[ends, # > 0 &], aheadCount}];
aheadScheduleDiffs[variant_] := Table[With[{today = aheadSchedule[shape[[2]], "none"], ahead = aheadSchedule[shape[[2]], variant]},
  {shape[[1]], today[[1]], ahead[[1]] - today[[1]], today[[2]] && ahead[[2]], ahead[[3]]}], {shape, aheadShapes}];
requireTrue["claim held ahead, six shapes with zero costs: wide, long, skew, chain, ladder and chains complete at 2000, 8000, 4700, 1200, 5000 and 6250 ms with and without claims held ahead, every task once, with 13, 5, 13, 0, 0 and 6 claims ahead",
  aheadScheduleDiffs["rule"] === {{"wide", 2000, 0, True, 13}, {"long", 8000, 0, True, 5}, {"skew", 4700, 0, True, 13},
    {"chain", 1200, 0, True, 0}, {"ladder", 5000, 0, True, 0}, {"chains", 6250, 0, True, 6}}];
requireTrue["claim held ahead, six shapes, negative control: naming the node's own share entry delays skew by 3300 ms and no other shape",
  aheadScheduleDiffs["share"][[All, 3]] === {0, 0, 3300, 0, 0, 0}];
requireTrue["claim held ahead, six shapes, negative control: no readied-first condition delays chains by 1250 ms and no other shape",
  aheadScheduleDiffs["noReadied"][[All, 3]] === {0, 0, 0, 0, 0, 1250}];
requireTrue["claim held ahead, six shapes, negative control: no condition on the pool's size delays chains by 500 ms and no other shape",
  aheadScheduleDiffs["noPool"][[All, 3]] === {0, 0, 0, 0, 0, 500}];

(* The order of a distributed run's start (§28.2, §28.4, vector 64): the
   first node may create the inert task branches and the fixed-size dispatch
   and index refs while preflight is pending; the signed roster, the graph
   root, the initialization-complete event and the participation notices
   follow a passed preflight. Every interleaving of one start with two
   declared nodes is enumerated, each choice made where it happens: a node's
   probe reply passes, fails validation or never comes, and preflight
   decides once both replies are in or at its deadline, where a missing reply
   is a timeout; the push of the inert refs starts, is in flight, and lands,
   is refused, or ends ambiguous with some refs landed and the rest able to
   land later; the ledger create lands, is refused, or ends ambiguous with
   the ledger landed or not; the first node may crash once anywhere, and a
   run that failed closes in process. The journal records the ledger root
   before the ledger create and arms admission after the notices, before any
   claim. Close waits for a push in flight; it deletes the inert refs where
   no ledger exists and every push settled, reports as retained the refs of
   a push that may still land, and keeps every ref, reported, where the
   ledger exists or may.
   Checked in every reachable state: no notice before a passed preflight, a
   settled push of the inert refs and a signed roster on the mailbox; no
   claim by a node that did not pass, or before the notices and the armed
   admission; no task text (the graph root) and no roster before preflight
   passed; no initialization-complete event before the inert refs settled;
   a closed run leaves no ref it does not report; a closed run whose ledger
   exists keeps its refs, reported; a closed run whose ledger does not exist
   while no ledger create is unsettled and the inert refs settled leaves no
   ref (§28.4); admission is armed only with a recorded ledger root. Checked
   in every terminal state: a start that neither crashed nor closed sent its
   notices and armed admission.
   The order before this rule (the ledger root recorded, then the inert refs,
   the ledger and the graph root in one batch after preflight, and a close
   that keeps everything once that batch was attempted) and the order with
   the rule both hold every property. A crash leaves, for the next run, a
   recorded ledger root or none, inert refs or none, and an armed admission
   or not. The new order adds exactly one kind: no recorded ledger root with
   inert refs. The next run still starts there, because admission is armed
   only with a recorded ledger root, so that kind is inert: the next run
   settles the release locks and starts, and the inert refs stay for the
   operator, as after a crash in the probe round before the rule.
   Negative controls, each rejected: notices once the inert refs land, the
   roster signed once they land, the graph root pushed with them, a close
   that keeps them after a refused preflight, initialization-complete before
   they settle, a close that keeps them after a refused ledger create, a
   close that stops a push in flight and reports nothing, and admission
   armed once preflight passes. Not modelled: a third node, a second run on
   the same mailbox (every branch is named by its run), a node that joins
   late, the contents of a reservation (dispat compares the reservations of
   the early push with the graph's before it writes the roster), a ledger
   create that lands after the close (the close keeps and reports those refs
   already), the exact read that decides whether a refused ledger create
   left a ledger (the model takes its answer as true; where dispat's read
   cannot tell, it keeps and reports the refs; a create reported refused
   that lands anyway is not exercised), and nodes of an earlier release,
   which do not read the early refs (an argument by reading their code, not
   a test). Also not modelled: the next run itself, its deletion of the
   dead run's probes and its settlement of the release locks, which only
   dispat's code and tests check; a close whose bound ends while the push
   is in flight (dispat then reports every ref of that push); the fallback
   where the early push does not happen and the order before the rule runs
   (dispat's crash kinds are the union of the two orders, which still adds
   only no recorded ledger root with inert refs); and a crash with the push
   in flight whose refs land afterwards, which leaves a kind already in the
   set. Finite enumeration below is evidence for this case, not a proof for
   every run. *)
startOrderReply1 = 1; startOrderReply2 = 2; startOrderAhead = 3; startOrderPreflight = 4;
startOrderJournal = 5; startOrderLedger = 6; startOrderGraph = 7; startOrderCreate = 8;
startOrderComplete = 9; startOrderNotice = 10; startOrderArmed = 11; startOrderClaim1 = 12;
startOrderClaim2 = 13; startOrderClosed = 14; startOrderCrash = 15; startOrderRefs = 16;
startOrderReported = 17; startOrderLate = 18;
startOrderSize = 18;
(* reply: 0 none yet, 1 passed, 2 failed validation, 3 timed out;
   preflight: 0 pending, 1 passed, 2 refused; the push of the inert refs:
   0 not started, 1 settled, 2 refused, 3 ambiguous, 4 in flight; the
   ledger create: 0 not attempted, 1 landed, 2 refused, 3 ambiguous *)
startOrderPassed = 1; startOrderFailed = 2; startOrderTimedOut = 3;
startOrderSettled = 1; startOrderRefused = 2; startOrderAmbiguous = 3; startOrderInFlight = 4;
startOrderToday = "today"; startOrderNew = "new";
startOrderBrokenRules = {"notice-early", "roster-early", "carrier-early", "close-retains", "complete-early",
  "ledger-refused-retains", "close-cancels", "arm-early"};
startOrderInitial = ConstantArray[0, startOrderSize];
(* Committed counts: states and terminal states of the order before the
   rule and of the order with it. *)
startOrderCountsExpected = {{75, 40}, {329, 174}};
startOrderNewCrashKind = {"bootstrap", 1, 0};
startOrderReplyOf[node_] := If[node == 1, startOrderReply1, startOrderReply2];
startOrderClaimOf[node_] := If[node == 1, startOrderClaim1, startOrderClaim2];
startOrderBothPassed[s_] := s[[startOrderReply1]] == startOrderPassed && s[[startOrderReply2]] == startOrderPassed;
startOrderSet[s_, changes_List] := ReplacePart[s, changes];
startOrderHasFailed[s_] := s[[startOrderPreflight]] == startOrderRefused ||
  MemberQ[{startOrderRefused, startOrderAmbiguous}, s[[startOrderAhead]]] ||
  MemberQ[{startOrderRefused, startOrderAmbiguous}, s[[startOrderCreate]]];
(* A close in process, as each order's code does it. *)
startOrderClose[s_, rule_] := Which[
  rule === startOrderToday && s[[startOrderCreate]] != 0, startOrderSet[s, {startOrderClosed -> 1, startOrderReported -> 1}],
  rule === startOrderToday, startOrderSet[s, {startOrderClosed -> 1}],
  s[[startOrderAhead]] == startOrderInFlight,
    startOrderSet[s, {startOrderClosed -> 1, startOrderAhead -> startOrderAmbiguous, startOrderRefs -> 0, startOrderReported -> 0}],
  rule === "close-retains" && s[[startOrderAhead]] == startOrderSettled, startOrderSet[s, {startOrderClosed -> 1, startOrderReported -> 1}],
  s[[startOrderCreate]] == startOrderAmbiguous, startOrderSet[s, {startOrderClosed -> 1, startOrderReported -> 1}],
  s[[startOrderCreate]] == startOrderRefused && s[[startOrderLedger]] == 0 && rule =!= "ledger-refused-retains",
    startOrderSet[s, {startOrderClosed -> 1, startOrderRefs -> 0, startOrderReported -> 0}],
  s[[startOrderCreate]] == startOrderRefused, startOrderSet[s, {startOrderClosed -> 1, startOrderReported -> 1}],
  s[[startOrderAhead]] == startOrderAmbiguous, startOrderSet[s, {startOrderClosed -> 1, startOrderRefs -> 0, startOrderReported -> 1}],
  True, startOrderSet[s, {startOrderClosed -> 1, startOrderRefs -> 0, startOrderReported -> 0}]];
(* A push that ended ambiguous can still land its other refs, once, even
   after a close or a crash. *)
startOrderLateLanding[s_] := If[s[[startOrderAhead]] == startOrderAmbiguous && s[[startOrderLate]] == 0,
  {startOrderSet[s, {startOrderRefs -> 1, startOrderLate -> 1}]}, {}];
startOrderNext[s_, rule_] := Module[{next = {}, t, today = rule === startOrderToday},
  If[s[[startOrderCrash]] == 1 || s[[startOrderClosed]] == 1, Return[startOrderLateLanding[s]]];
  Do[If[s[[startOrderReplyOf[node]]] == 0 && s[[startOrderPreflight]] == 0,
      AppendTo[next, startOrderSet[s, {startOrderReplyOf[node] -> startOrderPassed}]];
      AppendTo[next, startOrderSet[s, {startOrderReplyOf[node] -> startOrderFailed}]]], {node, 1, 2}];
  If[s[[startOrderPreflight]] == 0,
    If[s[[startOrderReply1]] != 0 && s[[startOrderReply2]] != 0,
      AppendTo[next, startOrderSet[s, {startOrderPreflight -> If[startOrderBothPassed[s], 1, 2]}]]];
    t = s;
    Do[If[t[[startOrderReplyOf[node]]] == 0, t = startOrderSet[t, {startOrderReplyOf[node] -> startOrderTimedOut}]], {node, 1, 2}];
    AppendTo[next, startOrderSet[t, {startOrderPreflight -> If[startOrderBothPassed[t], 1, 2]}]]];
  If[today,
    (* before the rule: the ledger root is recorded once preflight passed,
       then the inert refs, the ledger and the graph root go in one batch *)
    If[s[[startOrderPreflight]] == 1 && s[[startOrderJournal]] == 0, AppendTo[next, startOrderSet[s, {startOrderJournal -> 1}]]];
    If[s[[startOrderJournal]] == 1 && s[[startOrderCreate]] == 0,
      next = Join[next, {
        startOrderSet[s, {startOrderCreate -> startOrderSettled, startOrderAhead -> startOrderSettled, startOrderRefs -> 1, startOrderLedger -> 1, startOrderGraph -> 1}],
        startOrderSet[s, {startOrderCreate -> startOrderRefused, startOrderAhead -> startOrderRefused}],
        startOrderSet[s, {startOrderCreate -> startOrderAmbiguous, startOrderAhead -> startOrderAmbiguous, startOrderRefs -> 1}],
        startOrderSet[s, {startOrderCreate -> startOrderAmbiguous, startOrderAhead -> startOrderAmbiguous, startOrderRefs -> 1, startOrderLedger -> 1, startOrderGraph -> 1}]}]],
    (* with the rule: the inert refs while preflight is pending *)
    If[s[[startOrderAhead]] == 0, AppendTo[next, startOrderSet[s, {startOrderAhead -> startOrderInFlight}]]];
    If[s[[startOrderAhead]] == startOrderInFlight,
      next = Join[next, {startOrderSet[s, {startOrderAhead -> startOrderSettled, startOrderRefs -> 1}],
        startOrderSet[s, {startOrderAhead -> startOrderRefused}],
        startOrderSet[s, {startOrderAhead -> startOrderAmbiguous, startOrderRefs -> 1}]}]];
    If[rule === "carrier-early" && s[[startOrderAhead]] == startOrderSettled && s[[startOrderGraph]] == 0,
      AppendTo[next, startOrderSet[s, {startOrderGraph -> 1}]]];
    If[rule === "roster-early" && s[[startOrderAhead]] == startOrderSettled && s[[startOrderPreflight]] == 0 && s[[startOrderJournal]] == 0,
      AppendTo[next, startOrderSet[s, {startOrderJournal -> 1}]]];
    If[s[[startOrderPreflight]] == 1 && s[[startOrderJournal]] == 0 &&
        (s[[startOrderAhead]] == startOrderSettled || rule === "complete-early"),
      AppendTo[next, startOrderSet[s, {startOrderJournal -> 1}]]];
    If[s[[startOrderJournal]] == 1 && s[[startOrderPreflight]] == 1 && s[[startOrderCreate]] == 0 &&
        (s[[startOrderAhead]] == startOrderSettled || rule === "complete-early"),
      next = Join[next, {startOrderSet[s, {startOrderCreate -> startOrderSettled, startOrderLedger -> 1, startOrderGraph -> 1}],
        startOrderSet[s, {startOrderCreate -> startOrderRefused}],
        startOrderSet[s, {startOrderCreate -> startOrderAmbiguous}],
        startOrderSet[s, {startOrderCreate -> startOrderAmbiguous, startOrderLedger -> 1, startOrderGraph -> 1}]}]]];
  If[s[[startOrderComplete]] == 0 && (s[[startOrderCreate]] == startOrderSettled || (rule === "complete-early" && s[[startOrderLedger]] == 1)),
    AppendTo[next, startOrderSet[s, {startOrderComplete -> 1}]]];
  If[s[[startOrderNotice]] == 0 && (s[[startOrderComplete]] == 1 || (rule === "notice-early" && s[[startOrderAhead]] == startOrderSettled)),
    AppendTo[next, startOrderSet[s, {startOrderNotice -> 1}]]];
  If[s[[startOrderArmed]] == 0 && (s[[startOrderNotice]] == 1 || (rule === "arm-early" && s[[startOrderPreflight]] == 1)),
    AppendTo[next, startOrderSet[s, {startOrderArmed -> 1}]]];
  Do[If[s[[startOrderClaimOf[node]]] == 0 && s[[startOrderNotice]] == 1 && s[[startOrderArmed]] == 1 &&
      s[[startOrderReplyOf[node]]] == startOrderPassed,
      AppendTo[next, startOrderSet[s, {startOrderClaimOf[node] -> 1}]]], {node, 1, 2}];
  If[startOrderHasFailed[s] && s[[startOrderNotice]] == 0 &&
      (s[[startOrderAhead]] != startOrderInFlight || rule === "close-cancels"),
    AppendTo[next, startOrderClose[s, rule]]];
  AppendTo[next, startOrderSet[s, {startOrderCrash -> 1}]];
  Join[next, startOrderLateLanding[s]]];
startOrderViolations[s_] := Module[{v = {}},
  If[s[[startOrderNotice]] == 1 && !(s[[startOrderPreflight]] == 1 && s[[startOrderAhead]] == startOrderSettled &&
      s[[startOrderComplete]] == 1 && s[[startOrderLedger]] == 1),
    AppendTo[v, "notice before a passed preflight, a settled push or a signed roster"]];
  If[(s[[startOrderClaim1]] == 1 && s[[startOrderReply1]] != startOrderPassed) ||
      (s[[startOrderClaim2]] == 1 && s[[startOrderReply2]] != startOrderPassed),
    AppendTo[v, "claim by a node that did not pass"]];
  If[(s[[startOrderClaim1]] == 1 || s[[startOrderClaim2]] == 1) && !(s[[startOrderNotice]] == 1 && s[[startOrderArmed]] == 1),
    AppendTo[v, "claim before the notices and the armed admission"]];
  If[s[[startOrderGraph]] == 1 && s[[startOrderPreflight]] != 1, AppendTo[v, "task text before every node passed"]];
  If[(s[[startOrderJournal]] == 1 || s[[startOrderLedger]] == 1) && s[[startOrderPreflight]] != 1,
    AppendTo[v, "roster signed before preflight passed"]];
  If[s[[startOrderComplete]] == 1 && s[[startOrderAhead]] != startOrderSettled,
    AppendTo[v, "initialization complete before every inert ref settled"]];
  If[s[[startOrderClosed]] == 1 && s[[startOrderRefs]] == 1 && s[[startOrderReported]] == 0,
    AppendTo[v, "closed run leaves a ref it does not report"]];
  If[s[[startOrderClosed]] == 1 && s[[startOrderLedger]] == 1 && !(s[[startOrderRefs]] == 1 && s[[startOrderReported]] == 1),
    AppendTo[v, "closed run with a ledger does not keep its refs"]];
  If[s[[startOrderClosed]] == 1 && s[[startOrderLedger]] == 0 && MemberQ[{0, startOrderRefused}, s[[startOrderCreate]]] &&
      MemberQ[{0, startOrderSettled, startOrderRefused}, s[[startOrderAhead]]] && s[[startOrderRefs]] == 1,
    AppendTo[v, "run refused before its ledger exists keeps its refs"]];
  If[s[[startOrderArmed]] == 1 && s[[startOrderJournal]] == 0, AppendTo[v, "admission armed without a recorded ledger root"]];
  v];
(* What a crash leaves for the next run: a recorded ledger root or not,
   inert refs or not, and an armed admission or not. *)
startOrderCrashKind[s_] := {If[s[[startOrderJournal]] == 1, "ledger", "bootstrap"], s[[startOrderRefs]], s[[startOrderArmed]]};
(* {states, terminal states, violations, crash kinds} of one order *)
startOrderExplore[rule_] := Module[{violations = {}, states = 0, terminals = 0, kinds = {}, stack, s, next},
  Clear[startOrderSeen];
  stack = {startOrderInitial}; startOrderSeen[startOrderInitial] = True;
  While[stack =!= {},
    s = Last[stack]; stack = Most[stack]; states++;
    violations = Join[violations, startOrderViolations[s]];
    If[s[[startOrderCrash]] == 1, AppendTo[kinds, startOrderCrashKind[s]]];
    next = startOrderNext[s, rule];
    If[next === {}, terminals++;
      If[s[[startOrderCrash]] == 0 && s[[startOrderClosed]] == 0 &&
          !(s[[startOrderNotice]] == 1 && s[[startOrderArmed]] == 1),
        AppendTo[violations, "a start that neither crashed nor closed sent no notice"]]];
    Do[If[startOrderSeen[x] =!= True, startOrderSeen[x] = True; AppendTo[stack, x]], {x, next}]];
  {states, terminals, Union[violations], Union[kinds]}];
(* Results are computed in statements that print nothing and reported in
   checks of their own, so an interpreter that cannot run one still runs
   the next. Mathics counts every loop step against $IterationLimit, whose
   default of 4096 a search of a few hundred states exceeds, so the searches
   run with a higher limit. *)
startOrderIterationLimit = 100000000;
startOrderTodayResult = Block[{$IterationLimit = startOrderIterationLimit}, startOrderExplore[startOrderToday]];
startOrderNewResult = Block[{$IterationLimit = startOrderIterationLimit}, startOrderExplore[startOrderNew]];
startOrderBrokenResults = Block[{$IterationLimit = startOrderIterationLimit},
  Table[{rule, startOrderExplore[rule]}, {rule, startOrderBrokenRules}]];
Print["start order counts: ", {startOrderTodayResult[[{1, 2}]], startOrderNewResult[[{1, 2}]]}];
Print["start order crash kinds before the rule: ", startOrderTodayResult[[4]]];
Print["start order crash kinds with the rule: ", startOrderNewResult[[4]]];
requireTrue["start order, every interleaving of two nodes' probe replies (pass, fail, none), the inert refs' push (in flight, lands, refused, ambiguous and landing later), the ledger create (lands, refused, ambiguous), one crash and a close: the order before the rule (75 states, 40 terminal) and the order with it (329, 174) hold every property",
  startOrderTodayResult[[3]] === {} && startOrderNewResult[[3]] === {} &&
    {startOrderTodayResult[[{1, 2}]], startOrderNewResult[[{1, 2}]]} === startOrderCountsExpected];
requireTrue["start order, crashes: the rule adds exactly one kind of state a crash leaves, no recorded ledger root with inert refs, and its admission is never armed, so the next run starts there as after a crash in the probe round",
  Complement[startOrderNewResult[[4]], startOrderTodayResult[[4]]] === {startOrderNewCrashKind} &&
    AllTrue[Join[startOrderTodayResult[[4]], startOrderNewResult[[4]]], #[[1]] === "ledger" || #[[3]] == 0 &]];
Do[Print["start order, broken rule ", variant[[1]], ": ", variant[[2, 3]]], {variant, startOrderBrokenResults}];
requireTrue["start order, negative controls: notices once the inert refs land, the roster signed once they land, the graph root pushed with them, a close that keeps them after a refused preflight, initialization-complete before they settle, a close that keeps them after a refused ledger create, a close that stops a push in flight, and admission armed at preflight are each rejected",
  Length[startOrderBrokenResults] == 8 && AllTrue[startOrderBrokenResults, #[[2, 3]] =!= {} &] &&
    MemberQ[startOrderBrokenResults[[1, 2, 3]], "notice before a passed preflight, a settled push or a signed roster"] &&
    MemberQ[startOrderBrokenResults[[2, 2, 3]], "roster signed before preflight passed"] &&
    MemberQ[startOrderBrokenResults[[3, 2, 3]], "task text before every node passed"] &&
    MemberQ[startOrderBrokenResults[[4, 2, 3]], "run refused before its ledger exists keeps its refs"] &&
    MemberQ[startOrderBrokenResults[[5, 2, 3]], "initialization complete before every inert ref settled"] &&
    MemberQ[startOrderBrokenResults[[6, 2, 3]], "run refused before its ledger exists keeps its refs"] &&
    MemberQ[startOrderBrokenResults[[7, 2, 3]], "closed run leaves a ref it does not report"] &&
    MemberQ[startOrderBrokenResults[[8, 2, 3]], "admission armed without a recorded ledger root"]];

(* The share leaves out a node continuing its own chain (§28.3). A node is
   also held up when the task of its latest claim, still without its package
   settlement, would make ready exactly one task a node can claim and the
   node may run, and the larger of the weight its claims still charge and
   that task's weight leaves no room for the head: its own continuation
   names that task, so the head of the order is not kept for it. This
   extends the share among the nodes not held up above: other gains a sixth
   element, whether the node is continuing so, and its latest task weighs 1.
   Checked over the 2,400 static configurations, each other node continuing
   or not (9,600 in all): the entry is defined and is the head where no
   other node counts; where no other node is continuing the entry is the
   one shareHeldRule gives; a continuing node counts exactly where it has
   room for the head after its latest task's weight. *)
shareCountsContinuing[other_, weight_, since_, own_] := !(Length[other] >= 6 && other[[6]] &&
    Max[other[[3]], 1] + weight > other[[2]]) && shareCounts[shareHeldRule, other, weight, since, own];
shareContinuingEntryOf[self_, others_, weight_, since_, own_, entries_] := Module[
  {takers = Sort[Join[{self}, #[[1]] & /@ Select[others, shareCountsContinuing[#, weight, since, own] &]]], rank},
  rank = Position[takers, self];
  If[rank === {} || entries == 0, None, Floor[(rank[[1, 1]] - 1) entries / Length[takers]] + 1]];
shareContinuingConfigs = Flatten[Table[{cfg[[1]], Append[cfg[[2]], c1], Append[cfg[[3]], c3], cfg[[4]], cfg[[5]]},
  {cfg, shareStaticConfigs}, {c1, {False, True}}, {c3, {False, True}}], 2];
shareContinuingEntry[cfg_] := shareContinuingEntryOf[cfg[[1]], {cfg[[2]], cfg[[3]]}, cfg[[4]], 1, 1, cfg[[5]]];
shareHeldEntryOf[cfg_] := shareStaticEntry[shareHeldRule, {cfg[[1]], Most[cfg[[2]]], Most[cfg[[3]]], cfg[[4]], cfg[[5]]}];
requireTrue["share and continuing nodes, as one node chooses: in 9,600 configurations of a node choosing among three, each other node continuing or not, the entry is defined and is the head where no other node counts, and where neither other node is continuing it is the entry of the share among the nodes not held up; a continuing node counts exactly where it does not drain and its charge, or its latest task's weight where more, leaves room for the head; the two rules give different entries in some configurations",
  Length[shareContinuingConfigs] == 9600 &&
    AllTrue[shareContinuingConfigs, Function[cfg, With[{entry = shareContinuingEntry[cfg]},
      IntegerQ[entry] && 1 <= entry <= cfg[[5]] &&
        (shareCountsContinuing[cfg[[2]], cfg[[4]], 1, 1] || shareCountsContinuing[cfg[[3]], cfg[[4]], 1, 1] || entry == 1) &&
        (cfg[[2, 6]] || cfg[[3, 6]] || entry === shareHeldEntryOf[cfg])]]] &&
    AllTrue[Flatten[Table[{Append[Prepend[o, "n1"], True], w}, {o, shareOtherStates}, {w, {1, 2}}], 1],
      shareCountsContinuing[#[[1]], #[[2]], 1, 1] === (!#[[1, 5]] && Max[#[[1, 3]], 1] + #[[2]] <= #[[1, 2]]) &] &&
    AnyTrue[shareContinuingConfigs, shareContinuingEntry[#] =!= shareHeldEntryOf[#] &]];

(* The model below states the share as rules and plays a run of whole
   milliseconds: R1 order by tasks on the longest path to the graph's end,
   then by name; R2 the prepared tasks where any are prepared; R3 the
   takers are the chooser and every node not held up; R4 held up, under
   "old" a node without room and with no claim after `since`, under "new"
   also a node without room whose latest claim's task, running, readies
   exactly one unclaimed task (a task's terminal and its package settlement
   are one event here, and every task weighs 1, so running is unsettled
   and a slot is the room); R5 the chooser takes entry
   Floor[rank n / k]; R6 a finishing slot takes the one task its
   settlement readies or its share, after hc; R7 free slots propose their
   share after ho; R8 the first node prepares ready tasks in name order
   while fewer than slots + 2 are prepared and unclaimed. Durations are
   the mode cells' (tools/llvmexperiment), hand-offs 53 and 87 ms. Checked:
   the old rule reproduces the measured order of the chains cell, node 2
   taking p16 and p17 before p04 and p01 last, and leaves the head to a
   node only continuing its chain at 3 decisions; the new rule never does,
   ends 106 ms sooner, and leaves the other five cells unchanged. The old
   rule is the negative control. *)
csLoadGraph[g_] := Module[{},
  ClearAll[csDur, csPreds, csChildren, csPl];
  csNames = Sort[g[[All, 1]]];
  Scan[(csDur[#[[1]]] = #[[2]]; csPreds[#[[1]]] = #[[3]]) &, g];
  Scan[(csChildren[#] = {}) &, csNames];
  Scan[Function[e, Scan[(csChildren[#] = Append[csChildren[#], e[[1]]]) &, e[[3]]]], g];
  csPl[k_] := csPl[k] = 1 + Max[0, Map[csPl, csChildren[k]]];
];

(* R1 *)
csBefore[a_, b_] := csPl[a] > csPl[b] || (csPl[a] == csPl[b] && OrderedQ[{a, b}]);

csReadyQ[k_] := csRem[k] == 0 && ! csClaimedQ[k];

(* R8 *)
csPrepare[csReadied_] := Module[{c},
  Scan[If[csReadyQ[#], csPrepQ[#] = True] &, csReadied];
  While[Count[csNames, _?(csReadyQ[#] && csPrepQ[#] &)] < csLimit &&
        (c = Select[csNames, csReadyQ[#] && ! csPrepQ[#] &]) =!= {},
    csPrepQ[First[c]] = True]];

(* R4 *)
csContinuesQ[r_] := Count[csChildren[r], c_ /; csRem[c] == 1 && ! csClaimedQ[c]] == 1;
csHeldUpQ[o_, since_] := Length[csRunning[o]] >= csSlots &&
  (csLastClaim[o] <= since || (csRule === "new" && MemberQ[csRunning[o], csLatestTask[o]] && csContinuesQ[csLatestTask[o]]));

(* R2, R3, R5; records each decision for the property check *)
csShare[csNode_, since_] := Module[{csAll, csPrep, csPool, csTakers, csRank, csPick},
  csAll = Select[csNames, csReadyQ];
  csPrep = Select[csAll, csPrepQ];
  csPool = If[csPrep =!= {}, csPrep, csAll];
  If[csPool === {}, Return[None]];
  csPool = Sort[csPool, csBefore];
  csTakers = Sort[Prepend[Select[csNodes, # =!= csNode && ! csHeldUpQ[#, since] &], csNode]];
  csRank = Position[csTakers, csNode][[1, 1]] - 1;
  csPick = csPool[[Floor[csRank Length[csPool]/Length[csTakers]] + 1]];
  If[csPick =!= First[csPool],
    (* the head goes to the first taker; is that taker only continuing its own chain? *)
    AppendTo[csDecisions, {csNode, First[csPool], csPick, First[csTakers],
      First[csTakers] =!= csNode && Length[csRunning[First[csTakers]]] >= csSlots &&
        MemberQ[csRunning[First[csTakers]], csLatestTask[First[csTakers]]] && csContinuesQ[csLatestTask[First[csTakers]]]}]];
  csPick];

csClaim[csNode_, k_, start_] := (
  csSeq++; csPrevOf[k] = csLastClaim[csNode]; csPrevLast[csNode] = csLastClaim[csNode]; csLastClaim[csNode] = csSeq;
  csClaimedQ[k] = True; csRunning[csNode] = Append[csRunning[csNode], k]; csLatestTask[csNode] = k;
  csCtr++; csEvents = Append[csEvents, {start + csDur[k], csCtr, csNode, k}];
  AppendTo[csStarts, {start, csNode, k}];
  csPrepare[{}]);

(* R7 *)
csFillFree[csNow_] := Module[{csProgress = True, k},
  While[csProgress, csProgress = False;
    Scan[Function[n, If[Length[csRunning[n]] < csSlots,
      k = csShare[n, csPrevLast[n]];
      If[k =!= None, csClaim[n, k, csNow + csHo]; csProgress = True]]], csNodes]]];

csRun[g_, csNNodes_, csNSlots_, csTheRule_, csTheHc_, csTheHo_] := Module[{csEv, csNow, csNode, k, csReadied, csNk, csPicks, csEndT = 0},
  csLoadGraph[g];
  csRule = csTheRule; csHc = csTheHc; csHo = csTheHo; csSlots = csNSlots;
  csNodes = Table["n" <> ToString[i], {i, csNNodes}];
  csLimit = csNNodes csNSlots + 2;
  ClearAll[csRem, csClaimedQ, csPrepQ, csRunning, csLastClaim, csPrevLast, csPrevOf, csLatestTask];
  Scan[(csRem[#] = Length[csPreds[#]]; csClaimedQ[#] = False; csPrepQ[#] = False) &, csNames];
  Scan[(csRunning[#] = {}; csLastClaim[#] = 0; csPrevLast[#] = 0; csLatestTask[#] = None) &, csNodes];
  csSeq = 0; csCtr = 0; csEvents = {}; csStarts = {}; csDecisions = {};
  csPrepare[{}];
  Do[csPicks = Map[{#, csShare[#, 0]} &, csNodes];
     Scan[If[#[[2]] =!= None && ! csClaimedQ[#[[2]]], csClaim[#[[1]], #[[2]], 0]] &, csPicks], {csNSlots}];
  csFillFree[0];
  While[csEvents =!= {},
    csEvents = Sort[csEvents];
    {csNow, csEv, csNode, k} = First[csEvents]; csEvents = Rest[csEvents];
    csEndT = Max[csEndT, csNow];
    csRunning[csNode] = DeleteCases[csRunning[csNode], k, 1, 1];
    csReadied = {};
    Scan[(csRem[#] -= 1; If[csRem[#] == 0, AppendTo[csReadied, #]]) &, csChildren[k]];
    csPrepare[csReadied];
    csNk = If[Length[csReadied] == 1, First[csReadied], csShare[csNode, csPrevOf[k]]];   (* R6 *)
    If[csNk =!= None, csClaim[csNode, csNk, csNow + csHc]];
    csFillFree[csNow]];
  csEndT];

(* cells *)
csNm[i_] := "p" <> IntegerString[i + 1, 10, 2];
csCell["wide"] := Table[{csNm[i], 250, {}}, {i, 0, 15}];
csCell["chain"] := Table[{csNm[i], 100, If[i > 0, {csNm[i - 1]}, {}]}, {i, 0, 11}];
csCell["skew"] := Table[{csNm[i], If[i < 2, 4000, 100], {}}, {i, 0, 15}];
csCell["long"] := Table[{csNm[i], 2000, {}}, {i, 0, 7}];
csCell["ladder"] := Table[{csNm[i], 1000,
    If[i >= 2, {csNm[2 Floor[i/2] - 2], csNm[2 Floor[i/2] - 1]}, {}]}, {i, 0, 9}];
csCell["chains"] := Module[{csOut = {}, i = 0, csPrev, csLengths = {1, 2, 4, 8, 1, 1, 1, 1}},
  Do[csPrev = None;
    Do[AppendTo[csOut, {csNm[i], If[u <= 4, 750, 250], If[csPrev === None, {}, {csPrev}]}]; csPrev = csNm[i]; i++,
      {csLengths[[u]]}], {u, 1, 8}];
  csOut];

(* LB0: the larger of the critical path and the least two-csNode makespan the durations allow,
   total/2 rounded up to a multiple of the durations' GCD. *)
csCp[g_] := Module[{d, p, c}, Scan[(d[#[[1]]] = #[[2]]; p[#[[1]]] = #[[3]]) &, g];
  c[k_] := c[k] = d[k] + Max[0, Map[c, p[k]]]; Max[Map[c, g[[All, 1]]]]];
csLb0[g_, m_] := Module[{csGcd = Apply[GCD, g[[All, 2]]], csTot = Total[g[[All, 2]]]},
  Max[csCp[g], csGcd Ceiling[csTot/(m csGcd)]]];
csCells = {"wide", "chain", "skew", "long", "ladder"};
requireTrue["share and continuing nodes: the chains cell under the old rule ends at 6780 ms with node 2 running p02 p03 p16 p17 p04 p05 p06 p07 p18 p19 p01, as measured, and leaves the head to a node only continuing its chain at 3 of 5 decisions that skip the head",
  csRun[csCell["chains"], 2, 1, "old", 53, 87] == 6780 &&
    Select[csStarts, #[[2]] == "n2" &][[All, 3]] ===
      {"p02", "p03", "p16", "p17", "p04", "p05", "p06", "p07", "p18", "p19", "p01"} &&
    Count[csDecisions, {_, _, _, _, True}] == 3 && Length[csDecisions] == 5];
requireTrue["share and continuing nodes: under the new rule the chains cell ends at 6674 ms, node 2 runs p04 to p07 and p01 before the short builds, and no decision leaves the head to a node only continuing its chain",
  csRun[csCell["chains"], 2, 1, "new", 53, 87] == 6674 &&
    Take[Select[csStarts, #[[2]] == "n2" &][[All, 3]], 7] === {"p02", "p03", "p04", "p05", "p06", "p07", "p01"} &&
    Count[csDecisions, {_, _, _, _, True}] == 0];
requireTrue["share and continuing nodes: wide, chain, skew, long and ladder end at 2371, 1783, 5071, 8159 and 5348 ms under both rules",
  Map[csRun[csCell[#], 2, 1, "old", 53, 87] &, csCells] === {2371, 1783, 5071, 8159, 5348} &&
    Map[csRun[csCell[#], 2, 1, "new", 53, 87] &, csCells] === {2371, 1783, 5071, 8159, 5348}];
requireTrue["share and continuing nodes: the cells' two-node lower bounds, the larger of the critical path and the least makespan the durations allow, are 2000, 1200, 4700, 8000, 5000 and 6250 ms",
  Map[csLb0[csCell[#], 2] &, Append[csCells, "chains"]] === {2000, 1200, 4700, 8000, 5000, 6250}];

(* Section 27.7, the record preflight of a fleet (E340). Two shapes, each a truth table over the
   record settings and the plan. A control repository C with a source S: S's commit.enabled,
   commit.push, tag push and whether its push branch is known, C's commit.enabled, commit.push
   and branch, and whether S releases (256 rows). A linked parent P with a peer K: P's
   commit.enabled, commit.push and branch, K's commit.enabled, commit.push, tag push, branch and
   whether it names a branch to verify against, and whether K releases (512 rows). A release
   writes a commit where commits are enabled; a checkpoint or link records it where the
   recording repository's commits are enabled. The run is simulated as before: the existing
   preflight (E337 for a detached push, E333 for a route repository with commits disabled), then
   publication, then the late checks of each record, which fail after publication with E335
   where a pushed pointer would pin a revision its remote never holds. Checked: the new preflight
   refuses exactly the rows that the old preflight refused or that failed after publication;
   each problem has exactly one code; no row is both refused and published; every row that
   failed with E335 after publication is refused before it, with E340 alone; and a refused row
   never reaches publication. Negative controls: the settings of the example that used to
   publish and then fail pass the old preflight and fail after publication; a widened E335 would
   give one code to a refusal before publication and a failure after it. The block raises
   $IterationLimit and restores it at its end. *)
fpSavedIterationLimit = $IterationLimit; $IterationLimit = 10^7;
fpBool = {True, False};
(* control shape row: {sCommit, sPush, sTag, sBranch, cCommit, cPush, cBranch, sReleases} *)
fpControlRows = Tuples[fpBool, 8];
fpControlOld[{sc_, sp_, st_, sb_, cc_, cp_, cb_, rel_}] := Join[
  If[rel && sc && sp && !sb, {"E337"}, {}],
  If[rel && cc && cp && !cb, {"E337"}, {}]];
fpControlNew[row : {sc_, sp_, st_, sb_, cc_, cp_, cb_, rel_}] := Join[fpControlOld[row],
  If[rel && cc && cp && !sp && !st, {"E340"}, {}]];
(* the run after the old preflight: {published, late code or None} *)
fpControlRun[{sc_, sp_, st_, sb_, cc_, cp_, cb_, rel_}] := Which[
  !rel, {False, None},
  cc && cp && !(sp || st), {True, "E335"},
  True, {True, None}];
(* linked shape row: {pCommit, pPush, pBranch, kCommit, kPush, kTag, kBranch, kVerify, kReleases} *)
fpLinkRows = Tuples[fpBool, 9];
fpLinkWrites[{pc_, pp_, pb_, kc_, kp_, kt_, kb_, kv_, rel_}] := rel && kc;
fpLinkOld[row : {pc_, pp_, pb_, kc_, kp_, kt_, kb_, kv_, rel_}] := Join[
  If[rel && kc && kp && !kb, {"E337"}, {}],
  If[fpLinkWrites[row] && !pc, {"E333"}, {}],
  If[fpLinkWrites[row] && pc && pp && !pb, {"E337"}, {}]];
fpLinkNew[row : {pc_, pp_, pb_, kc_, kp_, kt_, kb_, kv_, rel_}] := Join[fpLinkOld[row],
  If[fpLinkWrites[row] && pc && pp && (!kp || !kv), {"E340"}, {}]];
fpLinkRun[row : {pc_, pp_, pb_, kc_, kp_, kt_, kb_, kv_, rel_}] := Which[
  !rel, {False, None},
  fpLinkWrites[row] && pc && pp && (!kp || !kv), {True, "E335"},
  True, {True, None}];
(* one row through the old or the new rule: {codes before publication, published, late code} *)
fpOutcome[codes_, run_] := If[codes =!= {}, {codes, False, None}, Prepend[run, {}]];
fpCheck[rows_, old_, new_, run_] := AllTrue[rows, Function[row,
  Module[{o = fpOutcome[old[row], run[row]], n = fpOutcome[new[row], run[row]]},
    (n[[1]] =!= {}) === (o[[1]] =!= {} || o[[3]] === "E335") &&
    SubsetQ[{"E333", "E337", "E340"}, n[[1]]] &&
    !(n[[1]] =!= {} && n[[2]]) && n[[3]] === None &&
    (o[[3]] =!= "E335" || (MemberQ[n[[1]], "E340"] && !MemberQ[o[[1]], "E340"])) &&
    (MemberQ[n[[1]], "E340"] === (run[row][[2]] === "E335"))]]];
requireTrue["fleet record preflight, control and source (256 rows) and linked peers (512 rows): exactly the rows the old preflight refused or that failed after publication are refused, each problem with one of E333, E337 or E340, no refused row publishes, no row fails after publication, and E340 is reported exactly where the late check would fail with E335",
  Length[fpControlRows] == 256 && Length[fpLinkRows] == 512 &&
  fpCheck[fpControlRows, fpControlOld, fpControlNew, fpControlRun] &&
  fpCheck[fpLinkRows, fpLinkOld, fpLinkNew, fpLinkRun]];
requireTrue["fleet record preflight: E340 refuses 8 control rows and 24 link rows, each with E340 counted once per problem",
  Count[fpControlRows, r_ /; MemberQ[fpControlNew[r], "E340"]] == 8 &&
  Count[fpLinkRows, r_ /; MemberQ[fpLinkNew[r], "E340"]] == 24 &&
  AllTrue[Join[fpControlNew /@ fpControlRows, fpLinkNew /@ fpLinkRows], Count[#, "E340"] <= 1 &]];
requireTrue["fleet record preflight, negative controls: the example that used to publish and then fail (control pushes checkpoints on a branch, the source keeps its records local) passes the old preflight, publishes and fails with E335, and the new rule refuses it with E340 alone; a widened E335 would name both a refusal with nothing published and a failure after publication",
  Module[{example = {True, False, False, True, True, True, True, True}},
    fpControlOld[example] === {} && fpControlRun[example] === {True, "E335"} && fpControlNew[example] === {"E340"}] &&
  Module[{widened = Function[row, If[MemberQ[fpControlNew[row], "E340"], {"E335"}, fpControlNew[row]]]},
    AnyTrue[fpControlRows, MemberQ[widened[#], "E335"] && fpOutcome[widened[#], fpControlRun[#]][[2]] === False &] &&
    AnyTrue[fpControlRows, fpOutcome[fpControlOld[#], fpControlRun[#]][[3]] === "E335" &]]];
$IterationLimit = fpSavedIterationLimit;

(* Section 28.4, a ledger that holds two settlements of one task. Each task t has three events:
   its claim, which charges one slot, its pickup settlement, which releases that slot, and its
   package settlement, which signs the package outcome and discharges the task's outgoing
   edges. A ledger is an interleaving of the tasks' events, each task's in that order: every
   interleaving for one and two tasks, and for three tasks every interleaving whose claims are in
   task order (1 + 20 + 280 ledgers). Into each, one settlement is repeated at every later
   position, identical or differing in its outcome. The reader's state is the charged slots, each
   task's outcome and the edges discharged. Checked: replaying a ledger with an identical repeat
   reaches the state of the same ledger without it; a differing second settlement is refused in
   every case; and a writer that reads the ledger before it retries a settlement whose write
   landed while its own state was not updated never appends a second one. Negative controls: a
   reader that applies both identical records releases the slot twice or discharges the edges
   twice, and a writer that retries without reading appends the repeat. The block raises
   $IterationLimit and restores it at its end. *)
dsSavedIterationLimit = $IterationLimit; $IterationLimit = 10^7;
dsEvents[t_] := {{"claim", t, None}, {"pickup", t, "settled"}, {"package", t, "released"}};
dsInterleavings[lists_] := If[AllTrue[lists, # === {} &], {{}},
  Flatten[Table[If[lists[[i]] === {}, {},
    Prepend[#, First[lists[[i]]]] & /@ dsInterleavings[ReplacePart[lists, i -> Rest[lists[[i]]]]]],
    {i, Length[lists]}], 1]];
dsLedgers = Join[dsInterleavings[{dsEvents[1]}], dsInterleavings[dsEvents /@ {1, 2}],
  Select[dsInterleavings[dsEvents /@ {1, 2, 3}],
    Function[l, Module[{c = Select[l, #[[1]] === "claim" &][[All, 2]]}, c === Sort[c]]]]];
(* replay: state {slots, outcome per task, discharges per task}, or "refused" *)
dsReplay[ledger_, reader_] := Module[{slots = 0, outcome, discharged, seen, state = "ok"},
  outcome[_] = None; discharged[_] = 0; seen[_] = None;
  Do[If[state === "ok",
    Switch[e[[1]],
      "claim", slots++,
      _, Which[
        seen[{e[[1]], e[[2]]}] === None,
          seen[{e[[1]], e[[2]]}] = e;
          If[e[[1]] === "pickup", slots--, outcome[e[[2]]] = e[[3]]; discharged[e[[2]]]++],
        reader === "naive",
          If[e[[1]] === "pickup", slots--, outcome[e[[2]]] = e[[3]]; discharged[e[[2]]]++],
        seen[{e[[1]], e[[2]]}] === e, Null,
        True, state = "refused"]]], {e, ledger}];
  If[state === "refused", "refused", {slots, outcome /@ {1, 2, 3}, discharged /@ {1, 2, 3}}]];
(* every ledger with one settlement repeated at every later position *)
dsRepeats[ledger_, differ_] := Flatten[Table[If[ledger[[p, 1]] === "claim", {},
  Table[Insert[ledger, If[differ, ReplacePart[ledger[[p]], 3 -> "other"], ledger[[p]]], q], {q, p + 1, Length[ledger] + 1}]],
  {p, Length[ledger]}], 1];
dsPairs[differ_] := Flatten[Table[{l, #} & /@ dsRepeats[l, differ], {l, dsLedgers}], 1];
dsSame = dsPairs[False]; dsDiffer = dsPairs[True];
requireTrue["duplicate settlement: in all 301 ledgers of up to three tasks, replaying a ledger with any one settlement repeated identically at any later position reaches the state of the ledger without the repeat",
  Length[dsLedgers] == 301 && AllTrue[dsSame, dsReplay[#[[1]], "spec"] === dsReplay[#[[2]], "spec"] &]];
requireTrue["duplicate settlement: a second settlement of a task that differs from the first is refused in every case",
  AllTrue[dsDiffer, dsReplay[#[[2]], "spec"] === "refused" &]];
(* the writer: its write landed but its own state was not updated, and it retries *)
dsRetry[ledger_, p_, readsFirst_] := If[readsFirst && MemberQ[Take[ledger, p], ledger[[p]]], ledger,
  Insert[ledger, ledger[[p]], p + 1]];
requireTrue["duplicate settlement: a writer that reads the ledger before it retries a landed settlement never appends a second one",
  AllTrue[dsLedgers, Function[l, AllTrue[Select[Range[Length[l]], l[[#, 1]] =!= "claim" &], dsRetry[l, #, True] === l &]]]];
requireTrue["duplicate settlement, negative controls: a reader that applies both identical records double-counts in every repeated case (a slot released twice or edges discharged twice), and a writer that retries without reading appends the repeat",
  AllTrue[dsSame, dsReplay[#[[2]], "naive"] =!= dsReplay[#[[1]], "naive"] &] &&
  AnyTrue[dsSame, Module[{a = dsReplay[#[[1]], "naive"], b = dsReplay[#[[2]], "naive"]}, b[[1]] == a[[1]] - 1] &] &&
  AllTrue[dsLedgers, Function[l, AllTrue[Select[Range[Length[l]], l[[#, 1]] =!= "claim" &], Length[dsRetry[l, #, False]] == Length[l] + 1 &]]]];
$IterationLimit = dsSavedIterationLimit;

(* A node that is admitted and eligible but never answers (§28.3).
   Discrete clock: a three-tick window from execution start and deadline 3.
   Restart is a fresh start. The checks separate the clock, request decisions
   and the bounded signed attempt transitions that can move its anchors. *)
snSavedIterationLimit = $IterationLimit;
$IterationLimit = 10^7;
snWindow = 3;
snHorizon = 16;
snNever = 10^6;
snSignOfLifeQ[kind_, accepted_, changed_] :=
  accepted && changed && MemberQ[{"claim", "result", "acknowledgement"}, kind];
snLiveQ[tick_, anchors_, hasAttempt_] := hasAttempt || tick - Max[anchors] < snWindow;
snMayExpireQ[tick_, ready_, live_, hasClaim_, hasOffer_] :=
  tick >= snWindow && tick >= ready && !live && !hasClaim && !hasOffer;
snAnchors[anchors_, rule_] := Switch[rule, "start only", {0}, "readiness only", {anchors[[3]]}, _, anchors];

(* The matrix retains all 720 inherited cases and also runs them with nodes
   2, 3 and 4 admitted at tick 2. Tasks are ready at ticks 0, 2 and 4.
   Nodes are fast, slow by d ticks, silent, or returning at b. The slot on
   each node is charged until a Result one tick after the accepted claim.
   Proposal handling precedes expiry at one tick; the decisive late-join
   claims below arrive strictly inside or strictly outside their window. *)
snProposalTick[node_, available_, delay_, comeback_] :=
  Switch[node, 1, available, 2, available + delay, 3, snNever, 4, Max[available, comeback]];
snSimulate[eligible_, delay_, comeback_, admissions_, rule_] :=
  Module[{size = Length[eligible], ready, status, starts, refusals, owner, nodeSet = Union @@ eligible,
    endTick = {-1, -1, -1, -1}, last = {0, 0, 0, 0}, release = 0},
    ready = Range[0, 2 (size - 1), 2];
    status = ConstantArray["open", size];
    starts = ConstantArray[0, size];
    refusals = ConstantArray[0, size];
    owner = ConstantArray[0, size];
    Do[
      Do[If[status[[task]] === "claimed" && endTick[[owner[[task]]]] == tick,
        status[[task]] = "done";
        If[snSignOfLifeQ["result", True, True], last[[owner[[task]]]] = tick];
        release = tick], {task, size}];
      Do[
        If[status[[task]] === "open" || status[[task]] === "expired",
          Do[
            If[endTick[[node]] < tick &&
                snProposalTick[node, Max[ready[[task]], endTick[[node]] + 1, admissions[[node]]], delay, comeback] == tick,
              If[status[[task]] === "open",
                status[[task]] = "claimed"; owner[[task]] = node; starts[[task]]++;
                endTick[[node]] = tick + 1;
                If[snSignOfLifeQ["claim", True, True], last[[node]] = tick];
                Break[],
                refusals[[task]]++]],
            {node, eligible[[task]]}]],
        {task, size}];
      If[rule =!= "no bound" && tick >= snWindow,
        Do[If[status[[task]] === "open" && tick >= ready[[task]] &&
            !AnyTrue[eligible[[task]], Function[node,
              admissions[[node]] <= tick && snLiveQ[tick,
                snAnchors[{admissions[[node]], 0, ready[[task]], release, last[[node]]}, rule],
                endTick[[node]] > tick]]],
          status[[task]] = "expired"], {task, size}]];
      If[!MemberQ[status, "open" | "claimed"] && (FreeQ[nodeSet, 4] || tick >= comeback), Break[]],
      {tick, 0, snHorizon}];
    Table[{status[[task]], starts[[task]], refusals[[task]]}, {task, size}]];
(* Absent nodes have no effect on a run. Reuse identical inputs across the
   matrix while retaining each of the inherited configurations. *)
snCached[eligible_, delay_, comeback_, admissions_] :=
  snCached[eligible, delay, comeback, admissions] =
    snSimulate[eligible, delay, comeback, admissions, "spec"];
snMatrixCase[eligible_, delay_, comeback_, admissions_] := Module[{nodes = Union @@ eligible},
  snCached[eligible, If[MemberQ[nodes, 2], delay, 0], If[MemberQ[nodes, 4], comeback, 4],
    Table[If[MemberQ[nodes, node], admissions[[node]], 0], {node, 4}]]];
snEligibleSets = {{1}, {2}, {3}, {4}, {3, 1}, {3, 2}, {3, 4}};
snSafeRunQ[eligible_, outcome_] := And @@ Table[
  If[outcome[[task, 1]] === "done", outcome[[task, 2]] == 1,
    outcome[[task, 1]] === "expired" && outcome[[task, 2]] == 0 &&
      Intersection[eligible[[task]], {1, 2}] === {}], {task, Length[eligible]}];
snCheckMatrix[configurations_, count_] := Length[configurations] == count &&
  And @@ Flatten[Table[snSafeRunQ[eligible, snMatrixCase[eligible, delay, comeback, admissions]],
    {eligible, configurations}, {delay, 0, 2}, {comeback, {4, 7}},
    {admissions, {{0, 0, 0, 0}, {0, 2, 2, 2}}}]];
requireTrue["silent node: all 84 one-task cases terminate safely without losing a fast or slow node or accepting a late claim",
  snCheckMatrix[Tuples[snEligibleSets, 1], 7]];
requireTrue["silent node: all 588 two-task cases terminate safely without losing a fast or slow node or accepting a late claim",
  snCheckMatrix[Tuples[snEligibleSets, 2], 49]];
requireTrue["silent node: all 768 three-task cases terminate safely without losing a fast or slow node or accepting a late claim",
  snCheckMatrix[Tuples[{{1}, {2}, {3}, {3, 4}}, 3], 64]];
requireTrue["silent node: the returning node is refused for an expired task and starts another task still open exactly once",
  Module[{outcome = snSimulate[{{4}, {3, 4}}, 2, 4, {0, 0, 0, 0}, "spec"]},
    outcome[[1, 1]] === "expired" && outcome[[1, 2]] == 0 && outcome[[1, 3]] > 0 &&
      outcome[[2, 1 ;; 2]] === {"done", 1}]];
requireTrue["silent node, negative controls: in the inherited 42-case and 24-case matrices, no bound hangs a silent-only task and the execution-start clock loses a slow node",
  Module[{one, two, initial = {0, 0, 0, 0}},
    one = Flatten[Table[{eligible, snSimulate[eligible, delay, comeback, initial, "no bound"]},
      {eligible, Tuples[snEligibleSets, 1]}, {delay, 0, 2}, {comeback, {4, 7}}], 2];
    two = Flatten[Table[{eligible, snSimulate[eligible, delay, comeback, initial, "start only"]},
      {eligible, Tuples[{{2}, {3}}, 2]}, {delay, 0, 2}, {comeback, {4, 7}}], 2];
    Length[one] == 42 && AnyTrue[one, #[[1]] === {{3}} && #[[2, 1, 1]] === "open" &] &&
      Length[two] == 24 && AnyTrue[two, Function[row,
        AnyTrue[Range[2], row[[1, #]] === {2} && row[[2, #, 1]] === "expired" &]]]]];

(* A one-task trace with explicit event ticks. A proposal can be accepted
   only after admission and readiness and before no-claim finality.
   Abrupt request and restart schedules are kept separate from the matrix
   so the five anchors can be distinguished at their exact boundaries. *)
snTrace[ready_, events_, rule_] := Module[
  {admitted = snNever, firstStart = 0, release = 0, last = 0, expiry = None, claim = None, refusals = 0, kind, value},
  Do[
    Do[If[event[[1]] == tick,
      kind = event[[2]]; value = event[[3]];
      Switch[kind,
        "admission", If[admitted == snNever, admitted = tick],
        "restart", firstStart = tick,
        "budget release", release = tick,
        "proposal", Which[expiry =!= None, refusals++, admitted <= tick && ready <= tick && claim === None,
          claim = tick; If[snSignOfLifeQ["claim", True, True], last = tick]],
        _, If[snSignOfLifeQ[kind, value[[1]], value[[2]]] || rule === kind ||
            (rule === "capacity increases" && kind === "capacity" && value[[3]] == 2), last = tick]]],
      {event, events}];
    If[expiry === None && snMayExpireQ[tick, ready, admitted <= tick &&
        snLiveQ[tick, snAnchors[{admitted, firstStart, ready, release, last}, rule], False], claim =!= None, False],
      expiry = tick],
    {tick, 0, snHorizon}];
  {expiry, claim, refusals, admitted, release, last}];
snJoinAtTwo = {{2, "admission", None}};
requireTrue["silent node: each of the five clock inputs changes the expiry boundary when uniquely latest",
  AllTrue[Range[5], Function[i, With[{anchors = 2 IdentityMatrix[5][[i]]},
    snLiveQ[4, anchors, False] && !snLiveQ[5, anchors, False] &&
      !snLiveQ[4, Delete[anchors, i], False]]]]];
requireTrue["silent node: a tick-2 admission permits a tick-4 claim, the readiness-only clock refuses it, and an active run accepts a later join",
  snTrace[0, snJoinAtTwo, "spec"] === {5, None, 0, 2, 0, 0} &&
    snTrace[0, {{1, "proposal", None}, {2, "admission", None}, {4, "proposal", None}}, "spec"] ===
      {None, 4, 0, 2, 0, 4} &&
    snTrace[0, Append[snJoinAtTwo, {4, "proposal", None}], "readiness only"] === {3, None, 1, 2, 0, 0} &&
    snTrace[5, {{4, "admission", None}, {5, "proposal", None}}, "spec"] === {None, 5, 0, 4, 0, 5}];
requireTrue["silent node: a later admission event cannot reset first admission, and a proposal after expiry is refused",
  snTrace[0, Join[snJoinAtTwo, {{4, "admission", None}, {6, "proposal", None}}], "spec"] ===
    {5, None, 1, 2, 0, 0}];
requireTrue["silent node: a signed budget release after readiness grants a waiting claimant a full window",
  snTrace[0, {{0, "admission", None}, {4, "proposal", None}}, "spec"] === {3, None, 1, 0, 0, 0} &&
    snTrace[0, {{0, "admission", None}, {2, "budget release", None}, {4, "proposal", None}}, "spec"] ===
      {None, 4, 0, 0, 2, 4}];
requireTrue["silent node: accepted attempts remain live, and a claim or durable offer prevents no-claim expiry",
  snLiveQ[12, ConstantArray[0, 5], True] && !snLiveQ[12, ConstantArray[0, 5], False] &&
    !snMayExpireQ[4, 0, False, True, False] && !snMayExpireQ[4, 0, False, False, True] &&
    !snMayExpireQ[2, 0, False, False, False] && !snMayExpireQ[4, 5, False, False, False]];
snRestarts[ticks_] := Prepend[Table[{tick, "restart", None}, {tick, ticks}], {0, "admission", None}];
requireTrue["silent node: continuous running reaches expiry one window after the final restart, and frequent restarts prevent it",
  snTrace[0, snRestarts[{2}], "spec"][[1]] === 5 &&
    snTrace[0, snRestarts[{2, 4, 6}], "spec"][[1]] === 9 &&
    snTrace[0, snRestarts[Range[2, snHorizon, 2]], "spec"][[1]] === None && 2 < snWindow];
requireTrue["silent node: only fresh durable Claim, Result and acknowledgement decisions count as signs of life",
  AllTrue[{"claim", "result", "acknowledgement"}, Function[kind,
    snSignOfLifeQ[kind, True, True] && !snSignOfLifeQ[kind, True, False] &&
      !snSignOfLifeQ[kind, False, True] && !snSignOfLifeQ[kind, False, False]]] &&
  !AnyTrue[{"admission", "drain", "receipt query", "capacity", "endpoint", "feed read", "probe"},
    snSignOfLifeQ[#, True, True] &]];
(* The isolated clock takes durable decision and signed release times
   separately so the acknowledgement input can be tested on its own. *)
requireTrue["silent node: a fresh durable acknowledgement can be the latest activity input to the clock",
  snTrace[0, {{0, "admission", None}, {1, "budget release", None},
    {2, "acknowledgement", {True, True}}}, "spec"] === {5, None, 0, 0, 1, 2} &&
  snTrace[0, {{0, "admission", None}, {1, "budget release", None},
    {2, "acknowledgement", {True, False}}}, "spec"] === {4, None, 0, 0, 1, 0}];
snPeriodic[kind_, decisions_] := Join[snJoinAtTwo, Table[{tick, kind, decisions}, {tick, 4, snHorizon, 2}]];
requireTrue["silent node, negative controls: renewing from exact Join replay or refused Claim keeps a task queued indefinitely",
  AllTrue[{{"join replay", {True, False}}, {"refused claim", {False, True}}}, Function[row,
    With[{events = snPeriodic[row[[1]], row[[2]]]},
      snTrace[0, events, "spec"] === {5, None, 0, 2, 0, 0} && snTrace[0, events, row[[1]]][[1]] === None]]] &&
  2 < snWindow];
snRevisions[kind_, from_, every_] := Join[snJoinAtTwo,
  Table[{tick, kind, {True, True, 1 + Mod[(tick - from)/every, 2], tick}}, {tick, from, snHorizon, every}]];
requireTrue["silent node, negative controls: alternating signed capacity or endpoint updates renew neither first admission, activity nor budget",
  AllTrue[{"capacity", "endpoint"}, Function[kind, With[{events = snRevisions[kind, 4, 2]},
    snTrace[0, events, "spec"] === {5, None, 0, 2, 0, 0} && snTrace[0, events, kind][[1]] === None]]] &&
  With[{events = snRevisions["capacity", 3, 1]},
    (* First reduction at 3, then an increase at every even tick. *)
    snTrace[0, events, "spec"] === {5, None, 0, 2, 0, 0} &&
      snTrace[0, events, "capacity increases"][[1]] === None] &&
  2 < snWindow];

(* One exact attempt has at most one charge. The abstraction admits each
   request kind once even if both Result and acknowledgement were possible.
   A terminal or retry transition can release a held charge once. Fresh
   membership revisions, duplicates and refusals move neither counter.
   Field order: charged at least once, still charged, Result, acknowledgement,
   count of accepted requests, count of signed run-budget releases. *)
snAttemptStep[state_, action_] := Module[{step = state},
  Switch[action,
    "claim", If[!state[[1]], step[[1]] = True; step[[2]] = True; step[[5]]++],
    "result", If[state[[2]] && !state[[3]], step[[3]] = True; step[[5]]++],
    "acknowledgement", If[state[[2]] && !state[[4]], step[[4]] = True; step[[5]]++],
    "terminal" | "retry", If[state[[2]], step[[2]] = False; step[[6]]++]];
  step];
snAttemptActions = {"claim", "result", "acknowledgement", "terminal", "retry", "capacity", "endpoint", "refused claim", "replay"};
snAttemptSuccessors[states_] := Union[states, Flatten[Table[
  snAttemptStep[state, action], {state, states}, {action, snAttemptActions}], 1]];
requireTrue["silent node: each bounded attempt creates at most three activity anchors and releases at most one run-budget charge",
  Module[{states = FixedPoint[snAttemptSuccessors, {{False, False, False, False, 0, 0}}]},
    AllTrue[states, #[[5]] <= 3 && #[[6]] <= 1 && (!#[[1]] || #[[6]] + Boole[#[[2]]] == 1) &] &&
    MemberQ[states, {True, False, True, True, 3, 1}] &&
    AllTrue[states, Function[state, AllTrue[{"capacity", "endpoint", "refused claim", "replay"},
      snAttemptStep[state, #] === state &]]]]];
(* Summing the per-attempt bound over a finite graph bounds the request
   anchors and releases. First admissions are once per bounded roster and
   readiness is bounded by the graph and its retry steps. After the last
   applicable event, with no attempt/offer protection and no new restart,
   age increases by one each tick and reaches the window. *)
requireTrue["silent node: after the last applicable anchor and an unbroken window, a ready unclaimed task can expire",
  AllTrue[Range[0, snWindow], Function[age,
    snMayExpireQ[12 + age, 12, snLiveQ[12 + age, {12, 12, 12, 12, 12}, False], False, False] ===
      (age == snWindow)]]];
Clear[snCached];
$IterationLimit = snSavedIterationLimit;

(* Run-on (§28.3). Model a chain of 2, 3 or 4 one-slot tasks on A and a
   task on B that waits for chain task 2. Run-wide budget fits all model
   claims. Each task has one attempt. A may crash once and the first node
   may independently restart once with an unpersisted run-on decision.
   Command exit, Result preparation and pending-ref confirmation are
   represented by the ready-to-offer and start steps. Ordinary Result
   transmission is folded into its durable decision because an ordinary
   claim already requires predecessor acceptance. Cancellation combines
   stop, its acknowledgement and finality. No process survives a modelled
   crash. Claims, starts, offers, durable decisions and the two faults can
   interleave. The timing check below separates capture and ref delays. *)
ronSavedIterationLimit = $IterationLimit;
$IterationLimit = 10^7;

ronBatchTimeoutSeconds = 180;
SetAttributes[ronGuardBatch, HoldFirst];
ronGuardBatch[expression_] :=
  CheckAbort[Check[TimeConstrained[expression, ronBatchTimeoutSeconds, $TimedOut], $Failed], $Aborted];

(* Recombine the ordered batches before checking them so that an omitted,
   duplicated or reordered case cannot make the property pass. *)
ronCaseBatchSize = 64;
ronCaseBatchFailureTag = "run-on case batch";
ronCheckAllBatches[cases_, predicate_] := Module[{batches, result, batchNumber = 0}, Catch[
  batches = ronGuardBatch[Table[
    Take[cases, {start, Min[start + ronCaseBatchSize - 1, Length[cases]]}],
    {start, 1, Length[cases], ronCaseBatchSize}]];
  If[!ListQ[batches] || batches === {} || Flatten[batches, 1] =!= cases,
    result = If[ListQ[batches], "incomplete or out-of-order case partition", batches];
    Throw[Failure[ronCaseBatchFailureTag, <|"partition" -> result|>], ronCaseBatchFailureTag]];
  Do[
    batchNumber++;
    result = ronGuardBatch[AllTrue[batch, predicate]];
    If[result =!= True,
      Throw[Failure[ronCaseBatchFailureTag, <|"batch" -> batchNumber, "result" -> result|>],
        ronCaseBatchFailureTag]],
    {batch, batches}];
  True, ronCaseBatchFailureTag]];
(* Task fields: command phase, claim kind, downstream terminal, start count.
   "Accepted" here folds together exact acceptance and any required positive
   output admission. "Failed" includes rejected required output admission.
   The binding checks below exercise the intermediate disposition explicitly.
   A state holds its chain, A's crash flag, volatile pending claim index
   (0 means absent), and the first node's lost-decision flag. *)
ronEmptyTask = {"new", "none", "open", 0};
ronInitial[length_] := {ConstantArray[ronEmptyTask, length], False, 0, False};
ronAcceptedTask = {"prepared", "ordinary", "accepted", 1};
ronReadyToOfferQ[phase_] := MemberQ[{"prepared", "bad exit"}, phase];
ronOfferedQ[phase_] := MemberQ[{"offered", "offered failure"}, phase];
ronClaimedSlots[chain_] := Select[Range[Length[chain]],
  chain[[#, 2]] =!= "none" && chain[[#, 3]] === "open" &];

(* A terminal invalidates its outstanding, still volatile run-on decision. *)
ronEmit[state_, changes_] := Module[{next = ReplacePart[state, changes], pending},
  pending = next[[3]];
  If[pending > 0 && next[[1, pending - 1, 3]] =!= "open", next[[3]] = 0];
  Sow[next]];
ronCrashChanges[chain_] := Flatten[Table[If[chain[[task, 2]] =!= "none" && chain[[task, 3]] === "open",
  {{1, task, 1} -> If[chain[[task, 1]] === "new", "new", "stopped"],
   {1, task, 3} -> "failed"}, {}], {task, Length[chain]}], 1];

(* A settled row cannot move. An unclaimed successor of an unclaimed,
   unsettled predecessor cannot claim, block or run on at this step. *)
ronTaskFrontier[chain_] := Select[Range[Length[chain]], Function[i,
  chain[[i, 3]] === "open" && (chain[[i, 2]] =!= "none" || i == 1 ||
    chain[[i - 1, 3]] =!= "open" || chain[[i - 1, 2]] =!= "none")]];
ronStep[state_, rule_] := With[{chain = state[[1]], crashed = state[[2]],
    pending = state[[3]], lost = state[[4]], held = ronClaimedSlots[state[[1]]],
    tasks = ronTaskFrontier[state[[1]]]},
  Flatten[Reap[
    Do[With[{task = chain[[i]], before = If[i > 1, chain[[i - 1]], ronAcceptedTask],
        previous = If[i > 2, chain[[i - 2]], ronAcceptedTask]},
      If[task[[2]] === "none" && task[[3]] === "open",
        If[before[[3]] === "failed", ronEmit[state, {{1, i, 3} -> "failed"}]];
        If[pending =!= i && (before[[3]] === "accepted" && held === {} ||
            rule === "off early" && before[[3]] === "open" &&
              before[[1]] === "prepared" && held === {i - 1}),
          ronEmit[state, {{1, i, 2} -> "ordinary"}]];
        If[!MemberQ[{"off", "off early"}, rule] && i > 1 && pending == 0 &&
            before[[3]] === "open" && MemberQ[{"running", "prepared", "offered"}, before[[1]]] &&
            (held === {i - 1} && (before[[2]] === "ordinary" || previous[[3]] === "accepted") ||
             rule === "deep" && before[[2]] === "run-on"),
          ronEmit[state, {3 -> i}]]];
      If[task[[3]] === "open" && task[[1]] === "new" &&
          (task[[2]] === "ordinary" || task[[2]] === "run-on" && before[[3]] =!= "failed" &&
            (MemberQ[{"prepared", "offered"}, before[[1]]] ||
             rule === "no wait" && before[[1]] === "running" ||
             rule === "bad exit start" && before[[1]] === "bad exit")),
        ronEmit[state, {{1, i, 1} -> "running", {1, i, 4} -> task[[4]] + 1}]];
      If[task[[1]] === "running",
        ronEmit[state, {{1, i, 1} -> "prepared"}];
        ronEmit[state, {{1, i, 1} -> "bad exit"}]];
      If[task[[3]] === "open" && ronReadyToOfferQ[task[[1]]] && task[[2]] === "run-on" &&
          (before[[3]] === "accepted" || rule === "early offer"),
        ronEmit[state, {{1, i, 1} -> If[task[[1]] === "prepared", "offered", "offered failure"]}]];
      If[task[[3]] === "open" &&
          (task[[2]] === "ordinary" && ronReadyToOfferQ[task[[1]]] ||
           task[[2]] === "run-on" && ronOfferedQ[task[[1]]] && before[[3]] === "accepted"),
        If[MemberQ[{"prepared", "offered"}, task[[1]]], ronEmit[state, {{1, i, 3} -> "accepted"}]];
        ronEmit[state, {{1, i, 3} -> "failed"}]];
      If[rule =!= "no void" && task[[2]] === "run-on" && task[[3]] === "open" && before[[3]] === "failed",
        ronEmit[state, {{1, i, 1} -> If[task[[1]] === "new", "new", "stopped"], {1, i, 3} -> "failed"}]]],
      {i, tasks}];
    If[pending > 0,
      ronEmit[state, {{1, pending, 2} -> "run-on", 3 -> 0}];
      If[!lost || rule === "repeat loss", ronEmit[state, {3 -> 0, 4 -> True}]]];
    If[!crashed, ronEmit[state, Join[{2 -> True}, ronCrashChanges[chain]]]]
  ][[2]], 1]];

(* Independent transition rule for today's claims. No clause can create a
   volatile run-on decision or make either fault flag move on first-node
   restart: there is no such decision to lose in this abstraction. *)
ronTodayStep[state_] := Module[{chain = state[[1]], free, phase, ready, blocked},
  free = !AnyTrue[chain, #[[2]] === "ordinary" && #[[3]] === "open" &];
  Flatten[Reap[
    Do[
      phase = chain[[i, 1]];
      ready = i == 1 || chain[[i - 1, 3]] === "accepted";
      blocked = i > 1 && chain[[i - 1, 3]] === "failed";
      If[chain[[i, 3]] === "open", Which[
        chain[[i, 2]] === "none",
          If[blocked, ronEmit[state, {{1, i, 3} -> "failed"}]];
          If[ready && free, ronEmit[state, {{1, i, 2} -> "ordinary"}]],
        phase === "new", ronEmit[state, {{1, i, 1} -> "running", {1, i, 4} -> 1}],
        phase === "running", ronEmit[state, {{1, i, 1} -> "prepared"}]; ronEmit[state, {{1, i, 1} -> "bad exit"}],
        phase === "prepared", ronEmit[state, {{1, i, 3} -> "accepted"}]; ronEmit[state, {{1, i, 3} -> "failed"}],
        phase === "bad exit", ronEmit[state, {{1, i, 3} -> "failed"}]]],
      {i, Length[chain]}];
    If[!state[[2]], ronEmit[state, Join[{2 -> True}, ronCrashChanges[chain]]]]
  ][[2]], 1]];

(* B's only coupling to A is t2's immutable terminal. The commands have
   independent slots and sufficient run budget, so their enabled steps
   commute after that terminal. For any reachable state of A, schedule B's
   steps after it to reach every compatible state of B. Projecting an
   interleaving gives one state of A and one such state of B. The product
   is therefore the exact reachable state set, including for four tasks.
   Each B transition below also advances its list's phase or terminal. *)
ronPeerStep[task_, gate_] := Switch[task,
  {"new", "none", "open", 0}, Switch[gate, "accepted", {{"new", "ordinary", "open", 0}},
    "failed", {{"new", "none", "failed", 0}}, _, {}],
  {"new", "ordinary", "open", 0}, {{"running", "ordinary", "open", 1}},
  {"running", "ordinary", "open", 1}, {{"prepared", "ordinary", "open", 1},
    {"bad exit", "ordinary", "open", 1}},
  {"prepared", "ordinary", "open", 1}, {{"prepared", "ordinary", "accepted", 1},
    {"prepared", "ordinary", "failed", 1}},
  {"bad exit", "ordinary", "open", 1}, {{"bad exit", "ordinary", "failed", 1}},
  _, {}];

ronPhaseRanks = {"new" -> 0, "running" -> 1, "prepared" -> 2, "bad exit" -> 2,
  "offered" -> 3, "offered failure" -> 3, "stopped" -> 4};
ronTaskRank[task_] := (task[[1]] /. ronPhaseRanks) +
  Boole[task[[2]] =!= "none"] + Boole[task[[3]] =!= "open"];
ronChainRank[state_] := With[{chain = state[[1]]},
  2 (Total[chain[[All, 1]] /. ronPhaseRanks] + 2 Length[chain] -
    Count[chain[[All, 2]], "none"] - Count[chain[[All, 3]], "open"] +
    Boole[state[[2]]] + Boole[state[[4]]]) + Boole[state[[3]] > 0]];
ronClosedTaskQ[task_] := task[[3]] =!= "open" && task[[1]] =!= "running";
ronChainFinalQ[state_] := state[[3]] == 0 && AllTrue[state[[1]], ronClosedTaskQ];
(* Each breadth-first level is its own batch. The next frontier is formed
   only after every state in the current level has been checked. *)
ronReachable[initial_, step_, rank_, final_] := Module[
  {seen = {}, frontier = {initial}, successors, edgesAdvance = True, sinksFinal = True,
   level = 0, batchResult = True},
  While[frontier =!= {} && batchResult === True,
    level++;
    batchResult = ronGuardBatch[
      seen = Union[seen, frontier];
      successors = Table[step[state], {state, frontier}];
      If[Length[successors] =!= Length[frontier] || !AllTrue[successors, ListQ], False,
        Do[With[{children = successors[[i]], state = frontier[[i]], height = rank[frontier[[i]]]},
          If[children === {} && !TrueQ[final[state]], sinksFinal = False];
          If[children =!= {} && !AllTrue[children, rank[#] > height &], edgesAdvance = False]],
          {i, Length[frontier]}];
        frontier = Complement[Union @@ successors, seen];
        True]]];
  If[batchResult === True, {seen, edgesAdvance, sinksFinal},
    Failure["run-on reachability", <|"level" -> level, "result" -> batchResult|>]]];

ronGates = {"open", "accepted", "failed"};
ronPeerGraph[gate_] := ronPeerGraph[gate] =
  ronReachable[ronEmptyTask, ronPeerStep[#, gate] &, ronTaskRank, ronClosedTaskQ];
ronPeerGate[state_] := state[[1, 2, 3]];
ronGraph[length_, step_] := Module[{local, peers},
  local = ronReachable[ronInitial[length], step, ronChainRank, ronChainFinalQ];
  If[Head[local] === Failure, Return[local]];
  peers = Table[ronPeerGraph[gate], {gate, ronGates}];
  If[AnyTrue[peers, Head[#] === Failure &], Return[First[Select[peers, Head[#] === Failure &]]]];
  {local[[1]], peers[[All, 1]], local[[2]] && AllTrue[peers, #[[2]] &],
    local[[3]] && And @@ Table[peers[[i, 3]], {i, 2, 3}]}];
ronGraphQ[graph_, length_] := MatchQ[graph, {_List, _List, True | False, True | False}] &&
  Length[graph[[1]]] > 1 && Length[graph[[1, 1, 1]]] == length &&
  MemberQ[Map[ronPeerGate, graph[[1]]], "accepted"] &&
  MemberQ[Map[ronPeerGate, graph[[1]]], "failed"] &&
  AnyTrue[graph[[2, 2]], #[[4]] == 1 &] &&
  AnyTrue[graph[[2, 3]], #[[2]] === "none" && #[[3]] === "failed" &];
ronProductCount[graph_] := With[{gates = graph[[1, All, 1, 2, 3]], peerCounts = Map[Length, graph[[2]]]},
  Total[Table[Count[gates, ronGates[[i]]] peerCounts[[i]], {i, 3}]]];

ronCheckGraph[graph_, length_] := If[Head[graph] === Failure, graph, ronGraphQ[graph, length]];

(* Compute each graph in guarded levels before reporting its assertion.
   Mathics 10.0.1 reports $Failed when a previous Check prints in the same
   top-level statement, even though the next calculation itself succeeds. *)
ronSpecTwo = ronGraph[2, ronStep[#, "spec"] &];
requireTrue["run-on: build two tasks on A plus the dependent task on B with run-on enabled",
  ronCheckGraph[ronSpecTwo, 2]];
ronOffTwo = ronGraph[2, ronStep[#, "off"] &];
requireTrue["run-on: build two tasks on A plus the dependent task on B with run-on disabled",
  ronCheckGraph[ronOffTwo, 2]];
ronTodayTwo = ronGraph[2, ronTodayStep];
requireTrue["run-on: build two tasks on A plus the dependent task on B under today's rules",
  ronCheckGraph[ronTodayTwo, 2]];
ronSpecThree = ronGraph[3, ronStep[#, "spec"] &];
requireTrue["run-on: build three tasks on A plus the dependent task on B with run-on enabled",
  ronCheckGraph[ronSpecThree, 3]];
ronOffThree = ronGraph[3, ronStep[#, "off"] &];
requireTrue["run-on: build three tasks on A plus the dependent task on B with run-on disabled",
  ronCheckGraph[ronOffThree, 3]];
ronTodayThree = ronGraph[3, ronTodayStep];
requireTrue["run-on: build three tasks on A plus the dependent task on B under today's rules",
  ronCheckGraph[ronTodayThree, 3]];
ronSpecFour = ronGraph[4, ronStep[#, "spec"] &];
requireTrue["run-on: build four tasks on A plus the dependent task on B with run-on enabled",
  ronCheckGraph[ronSpecFour, 4]];
ronOffFour = ronGraph[4, ronStep[#, "off"] &];
requireTrue["run-on: build four tasks on A plus the dependent task on B with run-on disabled",
  ronCheckGraph[ronOffFour, 4]];
ronTodayFour = ronGraph[4, ronTodayStep];
requireTrue["run-on: build four tasks on A plus the dependent task on B under today's rules",
  ronCheckGraph[ronTodayFour, 4]];

ronSpec = {ronSpecTwo, ronSpecThree, ronSpecFour};
ronOff = {ronOffTwo, ronOffThree, ronOffFour};
ronToday = {ronTodayTwo, ronTodayThree, ronTodayFour};
Print["run-on reachable states (enabled, disabled, today) for chain lengths 2, 3 and 4: ",
  Table[Map[ronProductCount, mode], {mode, {ronSpec, ronOff, ronToday}}]];
ronNoPrematureOfferQ[chain_] := AllTrue[Range[2, Length[chain]],
  chain[[#, 2]] =!= "run-on" || !ronOfferedQ[chain[[#, 1]]] || chain[[# - 1, 3]] === "accepted" &];
ronNoPrematureReadQ[chain_] := AllTrue[Range[3, Length[chain]],
  chain[[#, 4]] == 0 || chain[[#, 2]] =!= "run-on" || chain[[# - 2, 3]] === "accepted" &];
ronNoFailedPredecessorQ[chain_] := AllTrue[Range[2, Length[chain]],
  chain[[#, 3]] =!= "accepted" || chain[[# - 1, 3]] === "accepted" &];
ronOneOnA[chain_] := Count[chain, {"running", __}] <= 1;
ronChainSafeQ[chain_] :=
  ronNoPrematureOfferQ[chain] && ronNoPrematureReadQ[chain] && ronNoFailedPredecessorQ[chain] &&
  ronOneOnA[chain] && AllTrue[chain, #[[4]] <= 1 &];
ronCheckProductSafety[graph_] := Module[{chainResult},
  If[Head[graph] === Failure, Return[graph]];
  chainResult = ronCheckAllBatches[DeleteDuplicates[graph[[1, All, 1]]], ronChainSafeQ];
  If[chainResult =!= True, Return[chainResult]];
  AllTrue[Join @@ graph[[2]], #[[4]] <= 1 &] &&
  AllTrue[Join[graph[[2, 1]], graph[[2, 3]]], #[[2]] === "none" &]];

ronSafetyTwo = ronCheckProductSafety[ronSpecTwo];
requireTrue["run-on: every reachable two-task chain with its dependent peer gates offers, reads and acceptance, and starts each command at most once",
  ronSafetyTwo];
ronSafetyThree = ronCheckProductSafety[ronSpecThree];
requireTrue["run-on: every reachable three-task chain with its dependent peer gates offers, reads and acceptance, and starts each command at most once",
  ronSafetyThree];
ronSafetyFour = ronCheckProductSafety[ronSpecFour];
requireTrue["run-on: every reachable four-task chain with its dependent peer gates offers, reads and acceptance, and starts each command at most once",
  ronSafetyFour];
requireTrue["run-on: every modelled execution terminates with at most one A crash and at most one lost decision at first-node restart",
  AllTrue[Join[ronSpec, ronOff, ronToday], #[[3 ;; 4]] === {True, True} &]];
requireTrue["run-on off: all three reachable state sets equal the independent ordinary model with its second node",
  And @@ Table[ronOff[[i, 1 ;; 2]] === ronToday[[i, 1 ;; 2]] && FreeQ[ronOff[[i, 1]], "run-on"], {i, 3}]];
requireTrue["run-on: reached an accepted successor, a stopped successor after starting, and a lost volatile decision",
  AnyTrue[ronSpecTwo[[1]], MemberQ[#[[1]], {_, "run-on", "accepted", 1}] &] &&
  AnyTrue[ronSpecTwo[[1]], #[[1, 1, 3]] === "failed" &&
    MemberQ[#[[1]], {"stopped", "run-on", "failed", 1}] &] &&
  AnyTrue[ronSpecTwo[[1]], #[[2]] && #[[4]] &]];
requireTrue["run-on: after the preceding Result is accepted the same node can grant and settle the next run-on",
  AnyTrue[ronSpecThree[[1]], Count[#[[1]], {_, "run-on", "accepted", 1}] == 2 &]];
requireTrue["run-on: peer B can overlap the last command on A in the three-task and four-task chains",
  AllTrue[{ronSpecThree, ronSpecFour}, Function[graph,
    AnyTrue[graph[[1]], ronPeerGate[#] === "accepted" && Last[#[[1]]][[1]] === "running" &] &&
    AnyTrue[graph[[2, 2]], #[[1]] === "running" &]]]];

(* Targeted controls start at prefixes reachable under the ordinary rules.
   They each change one proposed rule and ask for the first bad edge or
   sink. The off-early check compares a complete two-task state set. *)
ronBeforeProposal = {{{"running", "ordinary", "open", 1}, ronEmptyTask}, False, 0, False};
ronUnstored = ReplacePart[ronBeforeProposal, 3 -> 2];
ronAfterLoss = ReplacePart[ronBeforeProposal, 4 -> True];
ronUnstoredAgain = ReplacePart[ronAfterLoss, 3 -> 2];
requireTrue["run-on, negative control: repeated first-node losses restore an exact two-state cycle",
  MemberQ[ronStep[ronBeforeProposal, "spec"], ronUnstored] &&
  MemberQ[ronStep[ronUnstored, "spec"], ronAfterLoss] &&
  MemberQ[ronStep[ronAfterLoss, "spec"], ronUnstoredAgain] &&
  !MemberQ[ronStep[ronUnstoredAgain, "spec"], ronAfterLoss] &&
  MemberQ[ronStep[ronUnstoredAgain, "repeat loss"], ronAfterLoss] &&
  ronChainRank[ronAfterLoss] < ronChainRank[ronUnstoredAgain]];
ronRepeatLossGraph = ronGraph[2, ronStep[#, "repeat loss"] &];
ronRepeatLossResult = If[ronCheckGraph[ronRepeatLossGraph, 2] === True && !ronRepeatLossGraph[[3]],
  ronCheckProductSafety[ronRepeatLossGraph], False];
requireTrue["run-on, negative control: permitting repeat loss in the two-task graph preserves safety, but introduces a cycle",
  ronRepeatLossResult];
ronEarlyClaimGraph = ronGraph[2, ronStep[#, "off early"] &];
requireTrue["run-on off, negative control: an early ordinary claim reaches a state that today's rules forbid",
  ronGraphQ[ronEarlyClaimGraph, 2] && ronEarlyClaimGraph[[1]] =!= ronTodayTwo[[1]] &&
    AnyTrue[ronEarlyClaimGraph[[1]], !ronNoFailedPredecessorQ[#[[1]]] &]];
ronReadyUnaccepted = {{{"prepared", "ordinary", "open", 1}, {"prepared", "run-on", "open", 1}}, False, 0, False};
ronVoidOwed = {{{"prepared", "ordinary", "failed", 1}, {"prepared", "run-on", "open", 1}}, True, 0, True};
ronDeepPrefix = {{{"prepared", "ordinary", "open", 1}, {"prepared", "run-on", "open", 1}, ronEmptyTask}, False, 0, False};
ronBeforeExit = {{{"running", "ordinary", "open", 1}, {"new", "run-on", "open", 0}}, False, 0, False};
ronAfterBadExit = ReplacePart[ronBeforeExit, {1, 1, 1} -> "bad exit"];
requireTrue["run-on, negative control: removing the offer gate exposes a successor before predecessor acceptance",
  MemberQ[ronSpecTwo[[1]], ronReadyUnaccepted] &&
    AllTrue[ronStep[ronReadyUnaccepted, "spec"], ronNoPrematureOfferQ[#[[1]]] &] &&
    AnyTrue[ronStep[ronReadyUnaccepted, "early offer"], !ronNoPrematureOfferQ[#[[1]]] &]];
requireTrue["run-on, negative control: omitting void leaves a nonterminal sink",
  MemberQ[ronSpecTwo[[1]], ronVoidOwed] &&
    AnyTrue[ronStep[ronVoidOwed, "spec"], ronChainFinalQ] &&
    ronStep[ronVoidOwed, "no void"] === {} && !ronChainFinalQ[ronVoidOwed]];

(* Refine the atomic void above when the predecessor was refused. The
   flags are signed Cancel, verified stop and fencing, exact pending ref
   already present, cancellation-only failed ref, and acknowledgement.
   The pending ref cannot be created here. Result and output offers are
   the distinct transitions already checked above and remain gated. *)
ronVoidEvidenceStep[state_, rule_] := Flatten[Reap[
  If[!state[[1]], Sow[ReplacePart[state, 1 -> True]]];
  If[state[[1]] && !state[[2]], Sow[ReplacePart[state, 2 -> True]]];
  If[state[[1]] && state[[2]] && state[[3]] && !state[[4]] && rule =!= "ban failed ref",
    Sow[ReplacePart[state, 4 -> True]]];
  If[state[[1]] && state[[2]] && (!state[[3]] || state[[4]]) && !state[[5]],
    Sow[ReplacePart[state, 5 -> True]]]
][[2]], 1];
ronVoidEvidenceGraph[pending_, rule_] := ronReachable[
  {False, False, pending, False, False}, ronVoidEvidenceStep[#, rule] &, Count[#, True] &, Last];
requireTrue["run-on: after predecessor refusal, a signed void settles with cancellation evidence only if a pending ref already exists",
  Module[{started = ronVoidEvidenceGraph[True, "spec"], unstarted = ronVoidEvidenceGraph[False, "spec"]},
    started[[2 ;; 3]] === {True, True} && unstarted[[2 ;; 3]] === {True, True} &&
    MemberQ[started[[1]], {True, True, True, True, True}] &&
    MemberQ[unstarted[[1]], {True, True, False, False, True}] &&
    AllTrue[started[[1]], !#[[4]] || #[[1]] && #[[2]] && #[[3]] &] &&
    AllTrue[unstarted[[1]], !#[[3]] && !#[[4]] &]]];
requireTrue["run-on, negative control: banning the cancellation failed ref until acceptance strands a stopped attempt after refusal",
  Module[{mutant = ronVoidEvidenceGraph[True, "ban failed ref"], blocked = {True, True, True, False, False}},
    mutant[[2 ;; 3]] === {True, False} && MemberQ[mutant[[1]], blocked] &&
    ronVoidEvidenceStep[blocked, "ban failed ref"] === {} &&
    ronVoidEvidenceStep[blocked, "spec"] === {{True, True, True, True, False}}]];

(* OIDs and the digest recomputed from signed terminals and admitted inputs
   stand for verified identities. The pending ref records whether s consumed
   p's output. Admission and a later package outcome are separate fields. *)
ronOutputDisposition[pending_, admission_] := Which[
  !pending[[6]], "admitted",
  admission[[2 ;; 4]] === pending[[3 ;; 5]], admission[[1]],
  True, "pending"];
ronAcceptedBindingQ[pending_, terminal_] :=
  terminal[[1]] === "accepted" && terminal[[2 ;; 4]] === pending[[3 ;; 5]];
ronRunOnResultQ[claim_, pending_, terminal_, admission_, result_] :=
  claim[[1]] === "run-on" && claim[[6]] === None &&
  pending[[1 ;; 4]] === claim[[2 ;; 5]] &&
  ronAcceptedBindingQ[pending, terminal] && ronOutputDisposition[pending, admission] === "admitted" &&
  result === {claim[[3]], pending[[5]], terminal[[5]]};
ronVoidOnAdmissionQ[pending_, terminal_, admission_] :=
  ronAcceptedBindingQ[pending, terminal] && ronOutputDisposition[pending, admission] === "rejected";
ronBindingClaim = {"run-on", "s claim", "s pickup", "p attempt", "p pickup", None};
ronBindingPending = {"s claim", "s pickup", "p attempt", "p pickup", "p Result", True};
ronBindingTerminal = {"accepted", "p attempt", "p pickup", "p Result", "derived input digest"};
ronBindingAdmission = {"admitted", "p attempt", "p pickup", "p Result", "package still open"};
ronBindingResult = {"s pickup", "p Result", "derived input digest"};
ronMayReadProvisionalQ[pending_, verifiedResult_, outputsVerified_, isolated_] :=
  pending[[6]] && pending[[5]] === verifiedResult && outputsVerified && isolated;
requireTrue["run-on: local provisional use requires the bound Result, verified output and an isolated checkout",
  ronMayReadProvisionalQ[ronBindingPending, "p Result", True, True] &&
    !ronMayReadProvisionalQ[ronBindingPending, "other Result", True, True] &&
    !ronMayReadProvisionalQ[ronBindingPending, "p Result", False, True] &&
    !ronMayReadProvisionalQ[ronBindingPending, "p Result", True, False]];
requireTrue["run-on: a Claim without an input digest binds through its exact pending ref, accepted predecessor Result and derived digest",
  With[{claim = ronBindingClaim, pending = ronBindingPending, terminal = ronBindingTerminal,
      admission = ronBindingAdmission, result = ronBindingResult},
    ronRunOnResultQ[claim, pending, terminal, admission, result] &&
    !ronRunOnResultQ[ReplacePart[claim, 1 -> "ordinary"], pending, terminal, admission, result] &&
    !ronRunOnResultQ[ReplacePart[claim, 6 -> "early digest"], pending, terminal, admission, result] &&
    !ronRunOnResultQ[claim, ReplacePart[pending, 1 -> "other claim"], terminal, admission, result] &&
    !ronRunOnResultQ[claim, pending, ReplacePart[terminal, 1 -> "refused"], admission, result] &&
    !ronRunOnResultQ[claim, pending, ReplacePart[terminal, 2 -> "other attempt"], admission, result] &&
    !ronRunOnResultQ[claim, pending, ReplacePart[terminal, 3 -> "other pickup"], admission, result] &&
    !ronRunOnResultQ[claim, pending, ReplacePart[terminal, 4 -> "other Result"], admission, result] &&
    !ronRunOnResultQ[claim, pending, terminal, admission, ReplacePart[result, 2 -> "other Result"]] &&
    !ronRunOnResultQ[claim, pending, terminal, admission, ReplacePart[result, 3 -> "other digest"]]]];
requireTrue["run-on: exact terminal acceptance plus pending, foreign or rejected output admission cannot release a provisional successor",
  With[{claim = ronBindingClaim, pending = ronBindingPending, terminal = ronBindingTerminal,
      admission = ronBindingAdmission, result = ronBindingResult},
    ronAcceptedBindingQ[pending, terminal] &&
    !ronRunOnResultQ[claim, pending, terminal, ReplacePart[admission, 1 -> "pending"], result] &&
    !ronRunOnResultQ[claim, pending, terminal, ReplacePart[admission, 3 -> "other pickup"], result] &&
    !ronRunOnResultQ[claim, pending, terminal, ReplacePart[admission, 4 -> "other Result"], result] &&
    !ronRunOnResultQ[claim, pending, terminal, ReplacePart[admission, 1 -> "rejected"], result] &&
    ronVoidOnAdmissionQ[pending, terminal, ReplacePart[admission, 1 -> "rejected"]] &&
    !ronVoidOnAdmissionQ[pending, terminal, ReplacePart[admission, 1 -> "pending"]] &&
    ronRunOnResultQ[claim, pending, terminal, ReplacePart[admission, 5 -> "later package failed"], result] &&
    !ronVoidOnAdmissionQ[pending, terminal, ReplacePart[admission, 5 -> "later package failed"]] &&
    ronRunOnResultQ[claim, ReplacePart[pending, 6 -> False], terminal,
      ReplacePart[admission, 1 -> "pending"], result]]];
ronMayAttachContinuationQ[grantStatus_, eligible_] :=
  MemberQ[{"no proposal", "refused"}, grantStatus] && eligible;
requireTrue["run-on: an otherwise eligible continuation can accompany the predecessor Result only when run-on was not granted",
  ronMayAttachContinuationQ["no proposal", True] && ronMayAttachContinuationQ["refused", True] &&
  !ronMayAttachContinuationQ["pending", True] && !ronMayAttachContinuationQ["granted", True] &&
  !ronMayAttachContinuationQ["no proposal", False] && !ronMayAttachContinuationQ["refused", False]];
ronWeightsInUse[predecessor_, successor_, pOpen_, sOpen_] :=
  Max[predecessor Boole[pOpen], successor Boole[sOpen]];
requireTrue["run-on: an earlier predecessor finality releases its unshared surplus and preserves shared weight until both settle",
  And @@ Flatten[Table[
    ronWeightsInUse[p, s, True, True] == p &&
    ronWeightsInUse[p, s, False, True] == s &&
    ronWeightsInUse[p, s, True, False] == p && ronWeightsInUse[p, s, False, False] == 0,
    {p, 1, 4}, {s, 1, p}]] &&
  ronWeightsInUse[3, 1, False, True] =!= ronWeightsInUse[3, 1, True, True]];

requireTrue["run-on, negative control: extending an unaccepted run-on lets a command read its output",
  MemberQ[ronSpecThree[[1]], ronDeepPrefix] &&
    FreeQ[ronStep[ronDeepPrefix, "spec"][[All, 3]], 3] &&
    With[{pending = ReplacePart[ronDeepPrefix, 3 -> 3],
          granted = ReplacePart[ronDeepPrefix, {1, 3, 2} -> "run-on"]},
      MemberQ[ronStep[ronDeepPrefix, "deep"], pending] &&
      MemberQ[ronStep[pending, "deep"], granted] &&
      AnyTrue[ronStep[granted, "deep"], !ronNoPrematureReadQ[#[[1]]] &]]];
requireTrue["run-on, negative control: starting before predecessor exit overlaps two commands on the one slot",
  MemberQ[ronSpecTwo[[1]], ronBeforeExit] &&
    AllTrue[ronStep[ronBeforeExit, "spec"], ronOneOnA[#[[1]]] &] &&
    AnyTrue[ronStep[ronBeforeExit, "no wait"], !ronOneOnA[#[[1]]] &]];
requireTrue["run-on: a nonzero predecessor exit voids the granted successor before its start",
  Module[{failed = ReplacePart[ronAfterBadExit, {1, 1, 3} -> "failed"]},
    MemberQ[ronSpecTwo[[1]], ronAfterBadExit] &&
    MemberQ[ronStep[ronAfterBadExit, "spec"], failed] &&
    AllTrue[ronStep[ronAfterBadExit, "spec"], #[[1, 2, 4]] == 0 &] &&
    AnyTrue[ronStep[failed, "spec"], #[[1, 2]] === {"new", "run-on", "failed", 0} &] &&
    AnyTrue[ronStep[ronAfterBadExit, "bad exit start"], #[[1, 2, 4]] == 1 &]]];

(* In the ideal comparison, p submits its prepared Result at capture end
   and the ordinary continuation becomes usable with that Result's answer.
   The same pending-ref delay follows eligibility on both routes. If the
   run-on claim is granted, dec is when the node has confirmed the decision.
   Both paths' required output admission is complete by that answer.
   Conservatively hold s's Result until the predecessor's answer, even if
   the complete release gate can be read earlier. A separate admission
   delay beyond that answer is outside these equations. *)
ronTimes[{duration_, capture_, send_, wait_, decision_, pending_, successor_}] :=
  With[{prepared = duration + capture},
    With[{accepted = prepared + send + wait, starts = Max[prepared, decision] + pending},
      {accepted + pending, starts, accepted + pending + successor + capture + send + wait,
       Max[starts + successor + capture, accepted] + send + wait}]];
ronGridAxes = {{1, 4}, {0, 1, 2}, {0, 1, 2}, {0, 2, 5}, {0, 1, 2, 3, 6, 9}, {0, 1}, {1, 3}};
ronGrid = ronGuardBatch[Tuples[ronGridAxes]];
requireTrue["run-on hand-off: retain all 864 original tuples and add two decision durations",
  Module[{original = Tuples[ReplacePart[ronGridAxes, 5 -> {0, 1, 3, 9}]]},
    Length[original] == 864 && Complement[original, ronGrid] === {} && Length[ronGrid] == 1296]];
ronTimingResult = If[Length[ronGrid] == 1296,
  ronCheckAllBatches[ronGrid, Function[row, With[{times = ronTimes[row]},
    times[[1]] - times[[2]] == row[[3]] + row[[4]] - Max[0, row[[5]] - row[[1]] - row[[2]]] &&
    ((times[[1]] - times[[2]] == row[[3]] + row[[4]]) === (row[[5]] <= row[[1]] + row[[2]])) &&
    (row[[5]] > row[[1]] + row[[2]] || times[[4]] <= times[[3]])]]], False];
requireTrue["run-on hand-off: in 1,296 cases, full send plus acceptance saving holds exactly when the claim is confirmed by capture end",
  ronTimingResult];
requireTrue["run-on hand-off, negative control: deferring the claim until capture ends can save less than acceptance wait",
  AnyTrue[ronGrid, Function[row, With[{late = ReplacePart[row, 5 -> row[[1]] + row[[2]] + row[[5]]]},
    ronTimes[late][[1]] - ronTimes[late][[2]] == row[[3]] + row[[4]] - row[[5]] &&
    ronTimes[late][[1]] - ronTimes[late][[2]] < row[[4]]]]]];
$IterationLimit = ronSavedIterationLimit;

(* Bounded decision wait (§28.3, vector 67). Two tasks use a three-tick
   decision window. Each task has a deadline for each decision kind.
   A store error, a new durable decision, a reply and a clock wake are
   distinct events. A store can land before its error is observed. It stays
   unconfirmed until a lookup establishes its durability. An old receipt
   reports a store that predates the operation which started the wait.
   Stop and timeout are absorbing outcomes of admission. *)
dtWindow = 3;
dtClaim = 1;
dtContinuation = 2;
dtResult = 3;
dtKinds = {dtClaim, dtContinuation, dtResult};
dtIdle = {Infinity, Infinity, Infinity};
dtNoWaits = {dtIdle, dtIdle};
dtInitial = {0, dtNoWaits, "admitting"};
dtTick = {"tick", None, None};
dtStop = {"stop", None, None};

(* State: {tick, {deadlines for A, deadlines for B}, admission outcome}.
   Each deadline row is ordered Claim, continuation Claim, Result. *)
dtStep[{tick_, deadlines_, outcome_}, {event_, task_, kind_}, rule_] := Which[
  outcome =!= "admitting", {tick, deadlines, outcome},
  event === "tick", {tick + 1, deadlines,
    If[AnyTrue[Flatten[deadlines], IntegerQ[#] && tick + 1 >= # &], "decision timeout", outcome]},
  event === "stop", {tick, dtNoWaits, "stopped"},
  MemberQ[{"store failed", "store error after durability"}, event] && MemberQ[dtKinds, kind] &&
      (deadlines[[task, kind]] === Infinity || rule === "reset on retry"),
    {tick, ReplacePart[deadlines, {task, kind} -> tick + dtWindow], outcome},
  event === "decision stored" || event === "new store discovered" ||
      (MemberQ[{"old receipt lookup", "old receipt replay"}, event] && rule === "settle on old receipt"),
    {tick, Switch[rule,
      "clear all tasks", dtNoWaits,
      "clear all kinds", ReplacePart[deadlines, task -> dtIdle],
      _, ReplacePart[deadlines, {task, kind} -> Infinity]], outcome},
  True, {tick, deadlines, outcome}];
(* A signed dependency of the named task establishes the proposal's stale
   refusal only when it follows the proposal's bound ledger position. The
   traces separate durability checkpoints with ticks; storedAt is when the
   proof's event became durable, not when a receipt was requested or read. *)
dtStep[{tick_, deadlines_, outcome_}, {"dependency evidence", task_, kind_, storedAt_, bound_, dependency_}, _] :=
  If[outcome === "admitting" && IntegerQ[deadlines[[task, kind]]] &&
      bound < dependency && deadlines[[task, kind]] - dtWindow < storedAt <= tick,
    {tick, ReplacePart[deadlines, {task, kind} -> Infinity], outcome},
    {tick, deadlines, outcome}];
dtTrace[events_, rule_ : "spec"] := FoldList[dtStep[#1, #2, rule] &, dtInitial, events];
dtFinish[events_, rule_ : "spec"] := Last[dtTrace[events, rule]];
dtFailA = {"store failed", 1, dtClaim};
dtFailB = {"store failed", 2, dtClaim};
dtFailResultA = {"store failed", 1, dtResult};
dtStoreA = {"decision stored", 1, dtClaim};
dtStoreB = {"decision stored", 2, dtClaim};
dtStoreResultA = {"decision stored", 1, dtResult};
dtReplyA = {"reply", 1, dtClaim};
dtSilence = ConstantArray[dtTick, dtWindow];

requireTrue["decision wait: the first failed Claim, continuation Claim or Result store starts its deadline and a reply opens no wait",
  dtFinish[{dtTick, dtReplyA, dtTick}] === {2, dtNoWaits, "admitting"} &&
    And @@ Table[dtFinish[{dtTick, dtReplyA, dtTick, {"store failed", 1, kind}}] ===
      {2, {ReplacePart[dtIdle, kind -> 2 + dtWindow], dtIdle}, "admitting"}, {kind, {1, 2, 3}}]];

requireTrue["decision wait: same-kind retries and replies leave the first failed-store deadline unchanged",
  And @@ Table[With[{failure = {"store failed", 1, kind}},
    dtFinish[{failure, dtReplyA, dtTick, failure, dtReplyA, dtTick, failure}] ===
      {2, {ReplacePart[dtIdle, kind -> dtWindow], dtIdle}, "admitting"}], {kind, {1, 2, 3}}]];

requireTrue["decision wait: a fresh matching store clears its wait before any reply, and a later failure can start a new wait",
  And @@ Table[With[{failure = {"store failed", 1, kind}, store = {"decision stored", 1, kind}},
    dtFinish[Join[{failure, dtTick, store}, dtSilence]] === {1 + dtWindow, dtNoWaits, "admitting"} &&
    dtFinish[{failure, dtTick, store, dtTick, failure}] ===
      {2, {ReplacePart[dtIdle, kind -> 2 + dtWindow], dtIdle}, "admitting"}], {kind, {1, 2, 3}}]];

requireTrue["decision wait: discovering that the store reported as failed actually landed confirms settlement",
  With[{errorAfterStore = {"store error after durability", 1, dtResult},
      matchingReceipt = {"new store discovered", 1, dtResult}},
    dtFinish[{errorAfterStore, dtTick}] === {1, {{Infinity, Infinity, dtWindow}, dtIdle}, "admitting"} &&
    dtFinish[Join[{errorAfterStore, dtTick, matchingReceipt}, dtSilence]] ===
      {1 + dtWindow, dtNoWaits, "admitting"} &&
    dtFinish[Join[{dtFailResultA, dtTick, matchingReceipt}, dtSilence]] ===
      {1 + dtWindow, dtNoWaits, "admitting"}]];

requireTrue["decision wait: storing a decision for one task preserves the other task's deadline",
  dtFinish[{dtFailA, dtTick, dtStoreB}] === {1, {{dtWindow, Infinity, Infinity}, dtIdle}, "admitting"} &&
  dtFinish[Join[{dtFailA, dtTick, dtFailB, dtStoreA}, dtSilence]] ===
    {1 + dtWindow, {dtIdle, {1 + dtWindow, Infinity, Infinity}}, "decision timeout"}];

requireTrue["decision wait: two kinds on the same task keep independent deadlines",
  dtFinish[{dtFailA, dtTick, dtFailResultA, dtStoreA}] ===
    {1, {{Infinity, Infinity, 1 + dtWindow}, dtIdle}, "admitting"} &&
  dtFinish[Join[{dtFailA, dtTick, dtFailResultA, dtStoreA}, dtSilence]] ===
    {1 + dtWindow, {{Infinity, Infinity, 1 + dtWindow}, dtIdle}, "decision timeout"}];

requireTrue["decision wait: with two armed deadlines the earlier one ends the run even after repeated replies and before a later store",
  dtFinish[{dtFailB, dtTick, dtFailA, dtTick, dtReplyA, dtReplyA, dtTick, dtStoreB}] ===
    {dtWindow, {{1 + dtWindow, Infinity, Infinity}, {dtWindow, Infinity, Infinity}}, "decision timeout"}];

requireTrue["decision wait: looking up or replaying an old Claim receipt preserves a later Result's deadline",
  And @@ Table[With[{history = {dtStoreA, dtTick, dtFailResultA, dtTick, {event, 1, dtClaim}},
      pending = {{Infinity, Infinity, 1 + dtWindow}, dtIdle}},
    dtFinish[history] === {2, pending, "admitting"} &&
    dtFinish[Join[history, Rest[dtSilence]]] === {1 + dtWindow, pending, "decision timeout"}],
    {event, {"old receipt lookup", "old receipt replay"}}]];

requireTrue["decision wait: the run fails at the deadline without another request, including if the failed request got a reply",
  With[{trace = dtTrace[Join[{dtFailA, dtReplyA}, dtSilence]], pending = {{dtWindow, Infinity, Infinity}, dtIdle}},
    trace[[-2]] === {dtWindow - 1, pending, "admitting"} &&
    Last[trace] === {dtWindow, pending, "decision timeout"} &&
    dtFinish[Prepend[dtSilence, dtFailA]] === {dtWindow, pending, "decision timeout"}]];

requireTrue["decision wait: stopping admission disarms the wait and creates no second timeout failure",
  dtFinish[Join[{dtFailA}, Most[dtSilence], {dtStop, dtFailB}, dtSilence]] ===
    {dtWindow - 1, dtNoWaits, "stopped"} &&
  dtFinish[Join[Prepend[dtSilence, dtFailA], {dtStop}]] ===
    {dtWindow, {{dtWindow, Infinity, Infinity}, dtIdle}, "decision timeout"}];

(* Relative to the clock, one more tick and retry returns the mutant to the
   same wait with the full window left. That cycle can repeat indefinitely. *)
dtRelative[{tick_, deadlines_, outcome_}] := {Map[# - tick &, deadlines, {2}], outcome};
requireTrue["decision wait, negative control: resetting the deadline on each retry keeps a permanent store failure alive",
  With[{events = Join[{dtFailA}, Flatten[ConstantArray[{dtTick, dtFailA}, dtWindow + 1], 1]],
      opened = dtFinish[{dtFailA}, "reset on retry"]},
    dtFinish[events][[3]] === "decision timeout" &&
    dtRelative[dtFinish[events, "reset on retry"]] === {{{dtWindow, Infinity, Infinity}, dtIdle}, "admitting"} &&
    dtRelative[dtStep[dtStep[opened, dtTick, "reset on retry"], dtFailA, "reset on retry"]] === dtRelative[opened]]];

requireTrue["decision wait, negative control: clearing every deadline on another task's durable decision loses the first wait",
  With[{events = Join[{dtFailA, dtTick, dtStoreB}, dtSilence]},
    dtFinish[events][[3]] === "decision timeout" &&
    dtFinish[events, "clear all tasks"] === {1 + dtWindow, dtNoWaits, "admitting"}]];

requireTrue["decision wait, negative control: clearing by task alone loses a wait of another kind",
  With[{events = Join[{dtFailResultA, dtTick, dtStoreA}, dtSilence]},
    dtFinish[events][[3]] === "decision timeout" &&
    dtFinish[events, "clear all kinds"] === {1 + dtWindow, dtNoWaits, "admitting"}]];

requireTrue["decision wait, negative control: treating an old same-kind lookup or replay as fresh loses the later wait",
  And @@ Table[With[{events = Join[{dtStoreResultA, dtTick, dtFailResultA, dtTick, {event, 1, dtResult}},
      Rest[dtSilence]]},
    dtFinish[events] === {1 + dtWindow, {{Infinity, Infinity, 1 + dtWindow}, dtIdle}, "decision timeout"} &&
    dtFinish[events, "settle on old receipt"] === {1 + dtWindow, dtNoWaits, "admitting"}],
    {event, {"old receipt lookup", "old receipt replay"}}]];

requireTrue["decision wait: only a fresh dependency that determines the exact stale refusal settles its wait",
  And @@ Table[With[{failure = {"store failed", 1, kind},
    fresh = {"dependency evidence", 1, kind, 2, 1, 2},
    undetermined = {"dependency evidence", 1, kind, 2, 2, 2},
    older = {"dependency evidence", 1, kind, 0, 1, 2}},
    With[{history = {dtTick, failure, dtTick},
      pending = {ReplacePart[dtIdle, kind -> 1 + dtWindow], dtIdle}},
      dtFinish[Join[history, {fresh}, dtSilence]] === {2 + dtWindow, dtNoWaits, "admitting"} &&
      dtFinish[Join[history, dtSilence]] === {1 + dtWindow, pending, "decision timeout"} &&
      dtFinish[Join[history, {undetermined}, dtSilence]] === {1 + dtWindow, pending, "decision timeout"} &&
      dtFinish[Join[history, {older}, dtSilence]] === {1 + dtWindow, pending, "decision timeout"}]],
    {kind, {dtClaim, dtContinuation}}] &&
  With[{history = {dtTick, dtFailA, dtFailB, dtFailResultA, dtTick,
      {"dependency evidence", 1, dtClaim, 2, 1, 2}},
    pending = {{Infinity, Infinity, 1 + dtWindow}, {1 + dtWindow, Infinity, Infinity}}},
    dtFinish[history] === {2, pending, "admitting"} &&
    dtFinish[Join[history, dtSilence]] === {1 + dtWindow, pending, "decision timeout"}]];

(* Same-checkout retirement (§§28.4, 28.6, vector 68). The retained
   journal, gate and authenticated identities name one stopped generation,
   one native claim, two independent peer pickups and two local leases of
   one capacity authority. Model identity verification by exact equality.
   An external read is a snapshot, and may be stale before the next write.
   Slot quiescence includes fencing delayed starts. A command reply or cut
   is separate from the durable write it reports or leaves uncertain. *)
{rtEffect, rtRead, rtRecord, rtStop, rtPeers, rtSlots, rtHint, rtProof,
  rtLocks, rtLocator, rtPending, rtFirstNode} = Range[12];
rtInitial = {"Unsent", "Unread", "None", "Open", {"Pending", "Pending"},
  {"Held", "Held"}, "None", None, {"Old", "Old"}, "Active", None, "Unfenced"};
rtStopID = {"run", "generation", "epoch", "stopped head", "graph"};
rtRequestID = {"native task", "native claim", "destination", "package", "version", "artifact", "stable request"};
rtPeerIDs = {"first pickup", "second pickup"};
rtLeaseIDs = {{"capacity", "lease A", "run", "task A", "attempt A", "no accepted claim"},
  {"capacity", "lease B", "run", "task B", "attempt B", "accepted claim"}};
rtLockIDs = {{"repository A", "release ref", "old object A"}, {"repository B", "release ref", "old object B"}};

rtPeersFinalQ[peers_] := AllTrue[peers, MemberQ[{"Terminal", "Fenced"}, #] &];
rtSlotsFinalQ[slots_] := slots === {"Disposed", "Disposed"};
rtKnownLocksQ[locks_] := AllTrue[locks, MemberQ[{"Old", "Returned"}, #] &];
rtActualOutcomeQ[effect_, record_] :=
  (effect === "Fenced" && record === "None") || (effect === "ExactPublished" && record === "Exact");
rtObservedOutcomeQ[read_, record_] :=
  (read === "FencedAbsent" && record === "None") || (read === "Exact" && record === "Exact");
rtEvidenceQ[s_] :=
  s[[rtStop]] === rtStopID && s[[rtFirstNode]] === "Fenced" &&
    rtPeersFinalQ[s[[rtPeers]]] && rtSlotsFinalQ[s[[rtSlots]]] &&
    rtActualOutcomeQ[s[[rtEffect]], s[[rtRecord]]] && rtObservedOutcomeQ[s[[rtRead]], s[[rtRecord]]];

rtProofKey[s_] := {rtStopID, s[[rtFirstNode]], {rtRequestID, s[[rtRead]], s[[rtRecord]]},
  Transpose[{rtPeerIDs, s[[rtPeers]]}], Transpose[{rtLeaseIDs, s[[rtSlots]]}], rtLockIDs};
rtValidProofQ[s_] := s[[rtProof]] =!= None && s[[rtProof]] === rtProofKey[s] && rtEvidenceQ[s];
rtCanProveQ[s_, rule_] :=
  s[[rtStop]] === rtStopID && s[[rtFirstNode]] === "Fenced" &&
    (rtPeersFinalQ[s[[rtPeers]]] || (rule === "one pickup" && s[[rtPeers, 2]] === "Terminal")) &&
    (rtSlotsFinalQ[s[[rtSlots]]] || (rule === "process death" && s[[rtHint]] === "ProcessDead") ||
      (rule === "fresh checkout" && s[[rtHint]] === "OtherCheckout") ||
      (rule === "reuse lease" && s[[rtSlots, 1]] === "Disposed")) &&
    (rtObservedOutcomeQ[s[[rtRead]], s[[rtRecord]]] ||
      (rule === "absence only" && s[[rtRead]] === "Absent" && s[[rtRecord]] === "None"));

rtWriteEvidence[s_, event_, change_] :=
  ReplacePart[s, {change, rtPending -> {"Reply", event}}];

(* The counterpart actions belong to ordinary stop, settlement and native
   record recovery. None is written by the checkout retirement operation. *)
rtEvidenceStep[s_, event_] := Switch[event,
  "queue", If[s[[rtEffect]] === "Unsent" && s[[rtFirstNode]] === "Unfenced" && s[[rtStop]] === "Open",
    ReplacePart[s, rtEffect -> "Queued"], $Failed],
  "fence", If[MemberQ[{"Unsent", "Queued"}, s[[rtEffect]]], ReplacePart[s, rtEffect -> "Fenced"], $Failed],
  "late exact", If[s[[rtEffect]] === "Queued", ReplacePart[s, rtEffect -> "ExactPublished"], $Failed],
  "late conflict", If[s[[rtEffect]] === "Queued", ReplacePart[s, rtEffect -> "Conflicting"], $Failed],
  "read destination", With[{seen = Switch[s[[rtEffect]], "Fenced", "FencedAbsent",
      "ExactPublished", "Exact", "Conflicting", "Conflict", _, "Absent"]},
    If[seen === s[[rtRead]], $Failed, ReplacePart[s, rtRead -> seen]]],
  "stop", If[s[[rtStop]] =!= rtStopID, rtWriteEvidence[s, event, rtStop -> rtStopID], $Failed],
  "other stop", If[s[[rtStop]] === "Open",
    rtWriteEvidence[s, event, rtStop -> ReplacePart[rtStopID, 4 -> "other head"]], $Failed],
  "fence first node", If[s[[rtFirstNode]] === "Unfenced",
    ReplacePart[s, rtFirstNode -> "Fenced"], $Failed],
  "first peer", If[s[[rtPeers, 1]] === "Pending",
    rtWriteEvidence[s, event, {rtPeers, 1} -> "Fenced"], $Failed],
  "second peer", If[s[[rtPeers, 2]] === "Pending",
    rtWriteEvidence[s, event, {rtPeers, 2} -> "Terminal"], $Failed],
  "quiesce provisional", If[s[[rtSlots, 1]] === "Held",
    ReplacePart[s, {rtSlots, 1} -> "Quiescent"], $Failed],
  "quiesce accepted", If[s[[rtSlots, 2]] === "Held",
    ReplacePart[s, {rtSlots, 2} -> "Quiescent"], $Failed],
  "dispose provisional", If[s[[rtSlots, 1]] === "Quiescent",
    rtWriteEvidence[s, event, {rtSlots, 1} -> "Disposed"], $Failed],
  "dispose accepted", If[s[[rtSlots, 2]] === "Quiescent",
    rtWriteEvidence[s, event, {rtSlots, 2} -> "Disposed"], $Failed],
  "matching record", If[s[[rtEffect]] === "ExactPublished" && s[[rtRecord]] === "None",
    rtWriteEvidence[s, event, rtRecord -> "Exact"], $Failed],
  "conflicting record", If[s[[rtEffect]] === "ExactPublished" && s[[rtRecord]] === "None",
    rtWriteEvidence[s, event, rtRecord -> "Conflict"], $Failed],
  "process dead", ReplacePart[s, rtHint -> "ProcessDead"],
  "other checkout", ReplacePart[s, rtHint -> "OtherCheckout"],
  _, $Failed];

(* Prepare is an exact read, including the lock set on each retry. A write
   may be cut before durability or after it and before its reply. A retry
   starts with a new read of the same proof/action and the durable states.
   Returned records a known exact deletion, distinct from unexplained
   Missing. Foreign acquisition can race with a prepared conditional write. *)
rtNextWrite[s_, rule_] := Which[
  s[[rtLocator]] =!= "Active" || !rtKnownLocksQ[s[[rtLocks]]], None,
  rule === "locator first" && s[[rtProof]] === None, "Locator",
  s[[rtProof]] === None, If[rtCanProveQ[s, rule], "Proof", None],
  s[[rtProof]] =!= rtProofKey[s], None,
  s[[rtLocks, 1]] === "Old", 1,
  s[[rtLocks, 2]] === "Old", 2,
  True, "Locator"];
rtStore[s_, target_, rule_] := Which[
  target === "Proof" && rtNextWrite[s, rule] === target,
    rtWriteEvidence[s, target, rtProof -> rtProofKey[s]],
  target === "Locator" && rtNextWrite[s, rule] === target,
    rtWriteEvidence[s, target, rtLocator -> "Retired"],
  IntegerQ[target] && (rtNextWrite[s, rule] === target ||
      (rule === "delete by name" && s[[rtLocks, target]] === "Successor")),
    rtWriteEvidence[s, target, {rtLocks, target} -> "Returned"],
  True, $Failed];
rtLockEvent[s_, lock_, owner_] :=
  If[s[[rtLocator]] === "Active" &&
      MemberQ[If[owner === "Missing", {"Old"}, {"Old", "Returned"}], s[[rtLocks, lock]]],
    ReplacePart[s, {rtLocks, lock} -> owner], $Failed];
rtStep[s_List, event_, rule_] := Module[{pending = s[[rtPending]], target},
  Switch[event,
    "cut", If[pending =!= None, ReplacePart[s, rtPending -> None], $Failed],
    "reply", If[ListQ[pending] && First[pending] === "Reply", ReplacePart[s, rtPending -> None], $Failed],
    "store", If[ListQ[pending] && First[pending] === "Prepared", rtStore[s, Last[pending], rule], $Failed],
    "retry", If[pending === None && (target = rtNextWrite[s, rule]) =!= None,
      ReplacePart[s, rtPending -> {"Prepared", target}], $Failed],
    "successor A", rtLockEvent[s, 1, "Successor"],
    "successor B", rtLockEvent[s, 2, "Successor"],
    "missing A", rtLockEvent[s, 1, "Missing"],
    "missing B", rtLockEvent[s, 2, "Missing"],
    "late exact" | "late conflict" | "fence", rtEvidenceStep[s, event],
    "old child starts", If[s[[rtSlots, 2]] === "Held",
      ReplacePart[s, {rtSlots, 2} -> "Running"], $Failed],
    "fresh plan", If[pending === None && s[[rtLocator]] === "Retired" &&
        s[[rtLocks]] === {"Returned", "Returned"},
      ReplacePart[s, rtLocator -> If[s[[rtRecord]] === "Exact", "Accounted", "Owed"]], $Failed],
    _, If[pending === None && s[[rtProof]] === None && s[[rtLocator]] === "Active",
      rtEvidenceStep[s, event], $Failed]
  ]];
rtStep[$Failed, _, _] := $Failed;
rtTrace[start_, events_, rule_ : "spec"] := FoldList[rtStep[#1, #2, rule] &, start, events];
rtFinish[start_, events_, rule_ : "spec"] := Last[rtTrace[start, events, rule]];

rtStateSafeQ[s_] :=
  (s[[rtLocator]] === "Active" ||
    (rtValidProofQ[s] && s[[rtLocks]] === {"Returned", "Returned"})) &&
  (!MemberQ[s[[rtLocks]], "Returned"] || rtValidProofQ[s]);
rtEdgeSafeQ[before_, after_] :=
  (before[[rtProof]] === None || before[[rtProof]] === after[[rtProof]]) &&
  before[[{rtRecord, rtStop, rtPeers, rtSlots, rtFirstNode}]] ===
    after[[{rtRecord, rtStop, rtPeers, rtSlots, rtFirstNode}]] &&
  And @@ MapThread[(#1 =!= "Successor" || #2 === "Successor") &, {before[[rtLocks]], after[[rtLocks]]}];

(* Enumerate reachable recovery states and labelled edges from a state
   obtained by the same transition relation. A cut consumes only the
   volatile prepared write or reply. The graph permits each cut repeatedly. *)
rtRecoveryEvents[s_] := {"retry", "store", "reply", "cut", "successor A", "successor B",
  "missing A", "missing B", "fresh plan"};
rtExplore[start_, choose_] := Module[{seen = {start}, frontier = {start}, edges = {}, layer, next},
  While[frontier =!= {},
    layer = Flatten[Table[With[{to = rtStep[from, event, "spec"]},
      If[to === $Failed, Nothing, {from, event, to}]], {from, frontier}, {event, choose[from]}], 1];
    layer = DeleteCases[layer, Nothing];
    edges = Join[edges, layer];
    next = If[layer === {}, {}, Complement[layer[[All, 3]], seen]];
    seen = Join[seen, next];
    frontier = next];
  {seen, edges}];
(* The evidence graph takes the ordinary stop, pickup, slot and external
   reconciliation stages in that order. Both pickups and both slots can
   settle in either order. The send, if any, precedes the stop. The late
   effect is explored independently of the read and of the external fence.
   Cut and reply edges are distinct for each evidence write. *)
rtEvidenceEvents[s_] := Which[
  s[[rtPending]] =!= None, {"cut", "reply"},
  s[[rtStop]] =!= rtStopID, {"queue", "stop", "other stop"},
  s[[rtFirstNode]] =!= "Fenced", {"fence first node"},
  !rtPeersFinalQ[s[[rtPeers]]], {"first peer", "second peer"},
  !rtSlotsFinalQ[s[[rtSlots]]], {"quiesce provisional", "quiesce accepted", "dispose provisional", "dispose accepted"},
  True, {"fence", "read destination", "late exact", "late conflict", "matching record", "conflicting record"}];
rtLiveFromEverySettledStateQ[{states_, edges_}, plan_] := Module[{live, added, candidates},
  live = Select[states, #[[rtLocator]] === plan &];
  candidates = Select[states, rtKnownLocksQ[#[[rtLocks]]] &];
  While[True,
    added = Complement[Cases[edges, {from_, _, to_} /; MemberQ[live, to] :> from], live];
    If[added === {}, Break[]];
    live = Join[live, added]];
  live =!= {} && Complement[candidates, live] === {} && Complement[live, candidates] === {}];

rtStopEvents = {"stop", "reply"};
rtFirstNodeEvents = {"fence first node"};
rtFirstPeerEvents = {"first peer", "reply"};
rtSecondPeerEvents = {"second peer", "reply"};
rtProvisionalEvents = {"quiesce provisional", "dispose provisional", "reply"};
rtAcceptedEvents = {"quiesce accepted", "dispose accepted", "reply"};
rtPrerequisites = {rtStopEvents, rtFirstNodeEvents, rtFirstPeerEvents, rtSecondPeerEvents,
  rtProvisionalEvents, rtAcceptedEvents};
rtFenceEvents = {"read destination", "fence", "read destination"};
rtExactEvents = {"read destination", "late exact", "read destination", "matching record", "cut"};
rtSettlements = Join @@ rtPrerequisites;
rtQueuedStart = rtStep[rtInitial, "queue", "spec"];
rtFenceStart = rtFinish[rtQueuedStart, Join[rtSettlements, rtFenceEvents]];
rtExactStart = rtFinish[rtQueuedStart, Join[rtSettlements, rtExactEvents]];
rtRecoverCut = {"retry", "store", "cut"};
rtRecoverReply = {"retry", "store", "reply"};
rtRecoverWithCuts = Join[Flatten[ConstantArray[rtRecoverCut, 4], 1], {"fresh plan"}];

requireTrue["retirement: absent observation does not stop a queued request and cannot justify the late exact result",
  Module[{pending = rtFinish[rtQueuedStart, Join[rtSettlements, {"read destination"}]], late},
    late = rtStep[pending, "late exact", "spec"];
    pending[[rtEffect]] === "Queued" && pending[[rtRead]] === "Absent" &&
      late[[rtEffect]] === "ExactPublished" && late[[rtRead]] === "Absent" &&
      rtStep[pending, "retry", "spec"] === $Failed && rtStep[late, "retry", "spec"] === $Failed &&
      rtStep[rtStep[late, "read destination", "spec"], "retry", "spec"] === $Failed]];

requireTrue["retirement: the exact stop, old first-node fence, both pickups and both durable dispositions are independent gates",
  Module[{histories},
    histories = Table[Join @@ Delete[rtPrerequisites, gone], {gone, Length[rtPrerequisites]}];
    histories = Join[histories, {Join[{"other stop", "reply"}, Join @@ Rest[rtPrerequisites]],
      Join[rtSettlements, Most[rtFenceEvents]], Join[Most[rtSettlements], {"cut"}]}];
    And @@ Table[With[{events = If[history === histories[[-2]], history, Join[history, rtFenceEvents]]},
      With[{s = rtFinish[rtQueuedStart, events]},
        ListQ[s] && (rtStep[s, "retry", "spec"] =!= $Failed) === (history === Last[histories])]],
      {history, histories}]]];

requireTrue["retirement: missing or conflicting native records and conflicting effects keep exclusion",
  With[{published = Join[rtSettlements, Take[rtExactEvents, 3]],
        conflicting = Join[rtSettlements, {"late conflict", "read destination"}]},
    And @@ Table[With[{s = rtFinish[rtQueuedStart, events]},
      ListQ[s] && s[[rtLocks]] === {"Old", "Old"} && s[[rtLocator]] === "Active" &&
        rtStep[s, "retry", "spec"] === $Failed],
      {events, {published, Join[published, {"conflicting record", "reply"}], conflicting}}]]];

requireTrue["retirement: authenticated terminal outcomes reach both recovery graphs",
  ListQ[rtFenceStart] && ListQ[rtExactStart] && rtEvidenceQ[rtFenceStart] && rtEvidenceQ[rtExactStart] &&
    rtFenceStart[[rtRecord]] === "None" && rtExactStart[[rtRecord]] === "Exact" &&
    rtStep[rtExactStart, "matching record", "spec"] === $Failed];

rtSavedIterationLimit = $IterationLimit;
$IterationLimit = 200000;
rtEvidenceGraph = TimeConstrained[rtExplore[rtInitial, rtEvidenceEvents], 180, $TimedOut];
requireTrue["retirement: enumerate all publication states and enter either recovery graph only with complete evidence",
  ListQ[rtEvidenceGraph] && With[{states = rtEvidenceGraph[[1]]},
    Sort[DeleteDuplicates[states[[All, rtEffect]]]] ===
      Sort[{"Unsent", "Queued", "Fenced", "ExactPublished", "Conflicting"}] &&
    MemberQ[states, rtFenceStart] && MemberQ[states, rtExactStart] &&
    AllTrue[states, Function[s, (rtStep[s, "retry", "spec"] =!= $Failed) ===
      (s[[rtPending]] === None && rtEvidenceQ[s])]]]];
rtGraphs = TimeConstrained[(rtExplore[#, rtRecoveryEvents] & /@ {rtFenceStart, rtExactStart}), 180, $TimedOut];
If[ListQ[rtEvidenceGraph] && ListQ[rtGraphs],
  Print["Retirement graph {states, edges}: ", Map[Length, Prepend[rtGraphs, rtEvidenceGraph], {2}]]];
requireTrue["retirement: close the finite reachable graphs for both settled outcomes",
  ListQ[rtGraphs] && AllTrue[rtGraphs, Length[#[[1]]] > 4 && Length[#[[2]]] > Length[#[[1]]] &]];

requireTrue["retirement: every reachable lock return and locator retirement has the exact durable proof and all effects settled",
  AllTrue[rtGraphs, AllTrue[#[[1]], rtStateSafeQ] &]];
requireTrue["retirement: every recovery edge preserves successor locks, proof, native records and settled feed evidence",
  AllTrue[rtGraphs, AllTrue[#[[2]], rtEdgeSafeQ[#[[1]], #[[3]]] &] &]];
requireTrue["retirement: from every settled state without a foreign or unexplained lock, successful retries reach the fresh plan",
  rtLiveFromEverySettledStateQ[rtGraphs[[1]], "Owed"] &&
    rtLiveFromEverySettledStateQ[rtGraphs[[2]], "Accounted"]];
requireTrue["retirement: both paths reach the fresh plan after losing all four durable write replies",
  And @@ MapThread[Function[{start, plan}, Module[{trace = rtTrace[start, rtRecoverWithCuts], cuts},
    If[MemberQ[trace, $Failed], Return[False]];
    cuts = trace[[{4, 7, 10, 13}]];
    cuts[[All, rtPending]] === ConstantArray[None, 4] &&
      cuts[[All, rtProof]] === ConstantArray[rtProofKey[start], 4] &&
      cuts[[All, rtLocks]] === {{"Old", "Old"}, {"Returned", "Old"},
        {"Returned", "Returned"}, {"Returned", "Returned"}} &&
      cuts[[All, rtLocator]] === {"Active", "Active", "Active", "Retired"} &&
      Last[trace][[rtLocator]] === plan && AllTrue[trace, #[[rtRecord]] === start[[rtRecord]] &]]],
    {{rtFenceStart, rtExactStart}, {"Owed", "Accounted"}}]];

(* Controls using this helper reach a concrete violation on a history the
   spec refuses. Locator-first instead changes the result of a valid write. *)
rtInvalidWitness[events_, rule_, violation_] :=
  Module[{trace = rtTrace[rtQueuedStart, events, rule]},
    MemberQ[rtTrace[rtQueuedStart, events], $Failed] && FreeQ[trace, $Failed] && TrueQ[violation[trace]]];
rtAbsentWitness = Join[rtSettlements, {"read destination"}, rtRecoverReply,
  {"late exact"}, rtRecoverReply];
requireTrue["retirement, negative control: trusting the absent read returns a lock after the old request publishes",
  rtInvalidWitness[rtAbsentWitness, "absence only",
    Function[trace, With[{s = Last[trace]}, s[[rtEffect]] === "ExactPublished" &&
      s[[rtRead]] === "Absent" && s[[rtLocks, 1]] === "Returned" && !rtStateSafeQ[s]]]]];

requireTrue["retirement, negative control: a successor pickup terminal leaves the first pickup pending when a lock is returned",
  rtInvalidWitness[Join[Join @@ Delete[rtPrerequisites, 3], rtFenceEvents, rtRecoverReply, rtRecoverReply],
    "one pickup", Function[trace, With[{s = Last[trace]}, s[[rtPeers]] === {"Pending", "Terminal"} &&
      s[[rtLocks, 1]] === "Returned" && !rtStateSafeQ[s]]]]];

requireTrue["retirement, negative control: deleting by name loses either replacement acquired after the exact read",
  And @@ Table[rtInvalidWitness[
    Join[rtSettlements, rtFenceEvents, rtRecoverReply, If[lock === 2, rtRecoverReply, {}],
      {"retry", {"successor A", "successor B"}[[lock]], "store"}],
    "delete by name", Function[trace,
      trace[[-2, rtLocks, lock]] === "Successor" && trace[[-1, rtLocks, lock]] === "Returned" &&
        !rtEdgeSafeQ[trace[[-2]], Last[trace]]]], {lock, 2}]];

requireTrue["retirement, negative control: clearing the locator first leaves no durable proof after a cut",
  With[{ordinary = rtFinish[rtFenceStart, rtRecoverCut],
        premature = rtFinish[rtFenceStart, rtRecoverCut, "locator first"]},
    ordinary[[rtLocator]] === "Active" && ordinary[[rtLocks]] === {"Old", "Old"} &&
      rtValidProofQ[ordinary] && rtStateSafeQ[ordinary] &&
      premature[[rtLocator]] === "Retired" && premature[[rtProof]] === None &&
      premature[[rtPending]] === None && !rtStateSafeQ[premature]]];

requireTrue["retirement, negative control: death of the parent or a different checkout still lets an old child start",
  And @@ MapThread[
    rtInvalidWitness[Join[Join @@ Take[rtPrerequisites, 4], rtFenceEvents, {#1}, rtRecoverReply, rtRecoverReply,
      {"old child starts"}], #2,
      Function[trace, With[{s = Last[trace]}, trace[[-2, rtSlots]] === {"Held", "Held"} && s[[rtSlots, 2]] === "Running" &&
        s[[rtLocks, 1]] === "Returned" && !rtStateSafeQ[s]]]] &,
    {{"process dead", "other checkout"}, {"process death", "fresh checkout"}}]];

requireTrue["retirement, negative control: disposition of one lease under the shared authority cannot settle another",
  rtInvalidWitness[Join[Join @@ Take[rtPrerequisites, 5], rtFenceEvents,
    rtRecoverReply, rtRecoverReply], "reuse lease", Function[trace, With[{s = Last[trace]},
      s[[rtSlots]] === {"Disposed", "Held"} && s[[rtLocks, 1]] === "Returned" && !rtStateSafeQ[s]]]]];
$IterationLimit = rtSavedIterationLimit;

(* Section 28.2 placement and vector 13. Scalars select both positions.
   The second position determines whether publication can stay on the first node. *)
runOnlyPlacementPair[value_String] := {value, value};
runOnlyPlacementPair[pair_List] := pair;
runOnlyAcceptsPlacementQ[value_] := Last[runOnlyPlacementPair[value]] =!= "choreographer";
runOnlyPlacementValues = {"both", "choreographer", "orchestrator"};

requireTrue["runOnly placement: scalar expansion refuses choreographer publication and a build-publish pair allows delegation",
  With[{pairs = Tuples[runOnlyPlacementValues, 2]},
    Map[runOnlyPlacementPair, runOnlyPlacementValues] ===
      {{"both", "both"}, {"choreographer", "choreographer"}, {"orchestrator", "orchestrator"}} &&
    Map[runOnlyPlacementPair, pairs] === pairs &&
    Select[Join[runOnlyPlacementValues, pairs], Not[runOnlyAcceptsPlacementQ[#]] &] ===
      {"choreographer", {"both", "choreographer"}, {"choreographer", "choreographer"},
       {"orchestrator", "choreographer"}} &&
    runOnlyAcceptsPlacementQ[{"choreographer", "orchestrator"}]]];

(* Fenced external attempt (SPEC.md §2, §28.4). A stale attempt was sent
   while the sender's generation was 1, and its successor, sent under
   generation 2, wrote first. The sender's check would refuse the stale
   attempt now, but it was already sent, so only the destination can refuse
   it. Destination modes: "createOnly" refuses a different object at a key
   that already holds one, "token" refuses a token below the highest it
   accepted, "none" checks nothing. Safety: no stale write is accepted after
   a successor's write. A create-only key that is still absent accepts the
   stale write, so the key alone is no fence. Negative control: a
   destination that checks nothing accepts the stale write. *)
fenceDefSenderAdmitsQ[generation_, {token_, write_}] := token >= generation;
fenceDefStep[mode_, {value_, top_}, {token_, write_}] := Which[
  mode === "createOnly",
    If[value === "absent" || value === write, {{write, Max[top, token]}, True}, {{value, top}, False}],
  mode === "token",
    If[token >= top, {{write, token}, True}, {{value, top}, False}],
  True, {{write, Max[top, token]}, True}];
fenceDefAccepted[mode_, arrivals_] := Module[{state = {"absent", 0}, step, accepted = {}},
  Do[step = fenceDefStep[mode, state, attempt]; state = First[step];
    AppendTo[accepted, {First[attempt], Last[step]}], {attempt, arrivals}];
  accepted];
fenceDefSafeQ[mode_, arrivals_] := Module[{successorSeen = False, safe = True},
  Do[If[Last[entry],
      If[First[entry] === 2, successorSeen = True, If[successorSeen, safe = False]]],
    {entry, fenceDefAccepted[mode, arrivals]}];
  safe];
fenceDefStale = {1, "J1"};
fenceDefSuccessor = {2, "J2"};

requireTrue["fenced external attempt: a stale attempt sent under generation 1 and arriving after the successor's write is refused by a create-only key holding a different object and by a destination token check",
  fenceDefSenderAdmitsQ[1, fenceDefStale] && !fenceDefSenderAdmitsQ[2, fenceDefStale] &&
  fenceDefSenderAdmitsQ[2, fenceDefSuccessor] &&
  fenceDefAccepted["createOnly", {fenceDefSuccessor, fenceDefStale}] === {{2, True}, {1, False}} &&
  fenceDefAccepted["token", {fenceDefSuccessor, fenceDefStale}] === {{2, True}, {1, False}} &&
  fenceDefSafeQ["createOnly", {fenceDefSuccessor, fenceDefStale}] &&
  fenceDefSafeQ["token", {fenceDefSuccessor, fenceDefStale}]];
requireTrue["fenced external attempt: a create-only key that is still absent accepts the stale write, so the key alone is no fence, and a stale attempt never sent leaves every destination safe",
  fenceDefAccepted["createOnly", {fenceDefStale}] === {{1, True}} &&
  fenceDefAccepted["createOnly", {fenceDefStale, fenceDefSuccessor}] === {{1, True}, {2, False}} &&
  AllTrue[{"createOnly", "token", "none"}, fenceDefSafeQ[#, {fenceDefSuccessor}] &&
    fenceDefAccepted[#, {fenceDefSuccessor}] === {{2, True}} &]];
requireTrue["fenced external attempt, negative control: a destination that checks nothing accepts the stale write after the successor's, whatever the sender's generation",
  fenceDefAccepted["none", {fenceDefSuccessor, fenceDefStale}] === {{2, True}, {1, True}} &&
  !fenceDefSafeQ["none", {fenceDefSuccessor, fenceDefStale}]];

(* Named stage groups (SPEC.md §13.11, Named groups; MATH.md §§2.1, 3).
   Finite witnesses. Numbers denote names: 1 version, 2 build, 3 integration,
   4 unit, 5 publish, 6 record, 7 announce, 8 test, 9 checks (a group key),
   10 an unknown name, 11 bridge, 12 sign, 13 syncLock, 14 propagate (the
   other spelling of 1). namedGroupExpand receives members already sorted by
   stage order and returns the copied placements and the pair assertions.
   namedGroupShape is the declaration check on effective declarations before
   absent built-ins are dropped; namedGroupVerdict applies the ordinary
   conditions in diagnostic order to a reach relation. A member keeping its
   own placement, a stage in two groups and a preparing member are not
   declaration errors: the graph checks decide them. Negative control: pairs
   of adjacent members instead of all pairs miss a pair and undercount. *)
namedGroupRaw[m_, b_, a_] := 1 + Length[m] + Length[b] + Length[a];
namedGroupExpand[m_, b_, a_] := {
  Join[Tuples[{m, b}], Tuples[{a, m}]],
  If[Length[m] < 2, {}, Subsets[m, {2}]]};
namedGroupExpandAdjacent[m_, b_, a_] := {
  Join[Tuples[{m, b}], Tuples[{a, m}]],
  If[Length[m] < 2, {}, Partition[m, 2, 1]]};
namedGroupCount[steps_] := Length[steps[[1]]] + Length[steps[[2]]];
namedGroupCountGridQ[expand_] := And @@ Flatten[Table[
  namedGroupCount[expand[Range[n], ConstantArray[20, h], Range[k]]] == n (h + k) + n (n - 1)/2,
  {n, 0, 5}, {h, 0, 3}, {k, 0, 2}]];
namedGroupThree = namedGroupExpand[{3, 8, 4}, {2}, {1}];
namedGroupCanon[m_] := m /. 14 -> 1;
namedGroupShape[m_, stages_] :=
  Length[m] >= 2 && Length[Union[namedGroupCanon[m]]] == Length[m] &&
  Complement[m, Union[stages, {5, 7, 8, 12, 13, 14}]] === {} &&
  Intersection[m, {6, 9}] === {};
(* Keys: reserved keys and hook spellings are tokens here; knownOrdinary
   holds the ordinary stage names, those a hook defines included. *)
namedGroupKey[key_, knownOrdinary_] :=
  StringMatchQ[key, RegularExpression["[a-z][A-Za-z]*"]] &&
  !MemberQ[{"version", "build", "publish", "syncLock", "record", "beforeUnit"}, key] &&
  !MemberQ[ToLowerCase /@ knownOrdinary, ToLowerCase[key]];
namedGroupFields[v_] := With[{keys = ToLowerCase /@ v},
  MemberQ[keys, "group"] && Length[keys] == Length[Union[keys]] &&
  Complement[keys, {"group", "before", "after"}] === {}];
namedGroupStages = {1, 2, 3, 4, 5};
namedGroupTyp[m_] := namedGroupShape[m, namedGroupStages];
namedGroupFilter[x_] := Select[x, MemberQ[namedGroupStages, #] || !MemberQ[{5, 7, 8, 12, 13}, #] &];
(* Repeated squaring covers every path through |vertices| edges, cycles included. *)
namedGroupCompose[q_] := {q[[1, 1]], q[[2, 2]]};
namedGroupSquare[edges_] := Union[edges, namedGroupCompose /@
  Select[Tuples[{edges, edges}], #[[1, 2]] == #[[2, 1]] &]];
namedGroupClose[edges_, vertices_] := Nest[namedGroupSquare, edges, Ceiling[Log[2, Length[vertices]]]];
namedGroupVerdict[vertices_, references_, reach_, pairs_] := Which[
  Select[references, First[#] == Last[#] || !MemberQ[vertices, Last[#]] &] =!= {}, "E230",
  Select[reach, First[#] == Last[#] &] =!= {}, "E231",
  Intersection[reach, Join[pairs, Reverse /@ pairs]] =!= {}, "E232",
  True, "ok"];
namedGroupDuo = namedGroupExpand[{3, 4}, {2}, {}];
namedGroupNodes = Append[namedGroupStages, 6];
namedGroupBase = {{1, 2}, {1, 3}, {1, 4}, {1, 5}, {2, 5}};
namedGroupEdges = Union[namedGroupBase, namedGroupDuo[[1]], {{3, 5}, {4, 5}, {5, 6}}];
namedGroupReach = namedGroupClose[namedGroupEdges, namedGroupNodes];
namedGroupCycle = namedGroupClose[Join[namedGroupBase, {{3, 5}, {4, 5}, {5, 3}, {5, 4}}], namedGroupStages];
namedGroupBridge = {{4, 11}, {11, 3}};
namedGroupBoundary = {{1, 2}, {1, 4}, {1, 5}, {1, 7}, {2, 4}, {2, 5}, {5, 7}};
namedGroupFull = namedGroupClose[Join[namedGroupBoundary, {{4, 5}, {5, 6}, {6, 7}}], {1, 2, 4, 5, 6, 7}];
namedGroupLate = namedGroupClose[Join[namedGroupBase, {{5, 3}, {5, 4}, {5, 6}, {6, 3}, {6, 4}}], namedGroupNodes];
namedGroupSamePlacement = namedGroupExpand[{3, 4}, {2}, {}];
namedGroupOverlap = namedGroupExpand[{4, 8}, {2}, {}];

requireTrue["named stage groups: a group of n members with h placement names adds n h + n(n - 1)/2 stated names, for n up to 5 with up to three before and two after names",
  namedGroupCountGridQ[namedGroupExpand]];
requireTrue["named stage groups: three members after version and before build give six copied placements and three pair assertions, from six names read",
  namedGroupThree === {{{3, 2}, {8, 2}, {4, 2}, {1, 3}, {1, 8}, {1, 4}}, {{3, 8}, {3, 4}, {8, 4}}} &&
  namedGroupCount[namedGroupThree] == 9 && namedGroupRaw[{3, 8, 4}, {2}, {1}] == 6];
requireTrue["named stage groups: repeated targets and an ordinary duplicate count before coalescing",
  With[{e = namedGroupExpand[{3, 4}, {2, 2}, {}]},
    namedGroupCount[e] + 1 == 6 &&
    Length[Union[e[[1]]]] + Length[Union[e[[2]], {{3, 4}}]] == 3]];
requireTrue["named stage groups: every pair of members is asserted, not only adjacent ones",
  MemberQ[namedGroupThree[[2]], {3, 4}] && !MemberQ[{{3, 8}, {8, 4}}, {3, 4}]];
requireTrue["named stage groups: a nearer declaration replaces the whole inherited group",
  With[{root = namedGroupExpand[{3, 4}, {2}, {}], local = namedGroupExpand[{3, 4}, {}, {2}]},
    local[[1]] === {{2, 3}, {2, 4}} && Intersection[root[[1]], local[[1]]] === {} &&
    local =!= namedGroupExpand[{3, 4}, {2}, {2}]]];
requireTrue["named stage groups: a group key has the form of a user stage name, so a script key with a colon or a leading underscore is none",
  namedGroupKey["unit", {}] && !namedGroupKey["test:unit", {}] && !namedGroupKey["_parallel", {}]];
requireTrue["named stage groups: built-in, reserved and hook keys and a stage name in any case are unavailable as group keys",
  namedGroupKey["checks", {"unit"}] && !namedGroupKey["checks", {"unit", "checks"}] &&
  !namedGroupKey["checks", {"checKs"}] && !namedGroupKey["build", {}] && !namedGroupKey["beforeUnit", {}]];
requireTrue["named stage groups: a group entry holds group and at most before and after, each once",
  namedGroupFields[{"GROUP", "before", "after"}] && !namedGroupFields[{"group", "GROUP"}] &&
  And @@ Table[!namedGroupFields[{"group", x}], {x, {"script", "label", "parallel"}}]];
requireTrue["named stage groups: membership is at least two distinct stage names",
  namedGroupTyp[{3, 4}] && !namedGroupTyp[{}] && !namedGroupTyp[{3}] && !namedGroupTyp[{3, 3}]];
requireTrue["named stage groups: preparing stages are valid members before absent built-ins drop, the record is not",
  And @@ Table[namedGroupTyp[{3, x}], {x, {1, 12, 13, 14}}] && !namedGroupTyp[{6, 13}]];
requireTrue["named stage groups: an absent optional built-in is a valid member, an unknown name, a group or the record is not",
  namedGroupTyp[{3, 8}] && namedGroupTyp[{5, 7}] && !namedGroupTyp[{3, 10}] &&
  !namedGroupTyp[{3, 9}] && !namedGroupTyp[{3, 6}]];
requireTrue["named stage groups: an absent built-in member drops from each group it is in and activates nothing",
  namedGroupTyp[{3, 8}] && namedGroupTyp[{4, 8}] &&
  namedGroupExpand[namedGroupFilter[{3, 8}], {2}, {}] === {{{3, 2}}, {}} &&
  namedGroupExpand[namedGroupFilter[{4, 8}], {2}, {}] === {{{4, 2}}, {}}];
requireTrue["named stage groups: propagate names version and absent preparing members drop",
  namedGroupFilter[namedGroupCanon[{14, 3}]] === {1, 3} &&
  namedGroupFilter[namedGroupCanon[{12, 13, 3}]] === {3} &&
  namedGroupExpand[namedGroupFilter[namedGroupCanon[{12, 13, 3}]], {2}, {}] === {{{3, 2}}, {}}];
requireTrue["named stage groups: a group with no member left is omitted, though its declaration was read",
  namedGroupRaw[{7, 8}, {10}, {}] == 4 &&
  namedGroupExpand[namedGroupFilter[{7, 8}], {10}, {}] === {{}, {}} &&
  namedGroupExpand[{7, 8}, {10}, {}] =!= {{}, {}}];
requireTrue["named stage groups: a sole remaining member keeps the copied placement",
  namedGroupExpand[namedGroupFilter[{4, 8}], {2}, {}] === {{{4, 2}}, {}}];
requireTrue["named stage groups: when every placement target drops, only the pair assertions remain",
  namedGroupExpand[{3, 4}, namedGroupFilter[{7, 8}], {}] === {{}, {{3, 4}}}];
requireTrue["named stage groups: two members before build are realisable, and the group key names no vertex",
  !MemberQ[namedGroupNodes, 9] &&
  namedGroupVerdict[namedGroupStages, namedGroupDuo[[1]], namedGroupReach, namedGroupDuo[[2]]] == "ok" &&
  namedGroupDuo === {{{3, 2}, {4, 2}}, {{3, 4}}} &&
  namedGroupReach === Union[namedGroupEdges, {{1, 6}, {2, 6}, {3, 6}, {4, 6}}]];
requireTrue["named stage groups: members gain no order between them, and an order between them fails condition 3",
  Select[{3, 4}, MemberQ[namedGroupReach, {#, 2}] &] === {3, 4} &&
  Intersection[namedGroupReach, {{3, 4}, {4, 3}}] === {} &&
  namedGroupVerdict[namedGroupStages, {}, Append[namedGroupReach, {3, 4}], {{3, 4}}] == "E232"];
requireTrue["named stage groups: a parallel constraint naming the group key fails condition 1",
  namedGroupVerdict[namedGroupStages, {{3, 9}, {4, 9}}, namedGroupReach, {}] == "E230" &&
  namedGroupVerdict[Append[namedGroupStages, 9], {{3, 9}, {4, 9}}, namedGroupReach, {}] == "ok"];
requireTrue["named stage groups: the ordinary diagnostic order holds after expansion",
  namedGroupVerdict[namedGroupStages, {{4, 4}}, namedGroupCycle, {{3, 4}}] == "E230" &&
  namedGroupVerdict[namedGroupStages, {{3, 10}}, namedGroupCycle, {{3, 4}}] == "E230" &&
  namedGroupVerdict[namedGroupStages, {}, namedGroupCycle, {{3, 4}}] == "E231" &&
  Select[namedGroupStages, MemberQ[namedGroupCycle, {#, #}] &] === {3, 4, 5}];
requireTrue["named stage groups: an order between members through another stage fails condition 3 in either direction",
  namedGroupVerdict[{3, 4, 11}, {}, namedGroupBridge, {{3, 4}}] == "ok" &&
  namedGroupVerdict[{3, 4, 11}, {}, namedGroupClose[namedGroupBridge, {3, 4, 11}], {{3, 4}}] == "E232"];
requireTrue["named stage groups: the record and publication edges decide a pair as for ordinary parallel",
  namedGroupVerdict[{1, 2, 4, 5, 7}, {}, namedGroupClose[namedGroupBoundary, {1, 2, 4, 5, 7}], {{4, 7}}] == "ok" &&
  namedGroupVerdict[{1, 2, 4, 5, 7}, {}, namedGroupFull, {{4, 7}}] == "E232" &&
  namedGroupVerdict[{1, 2, 4, 5, 7}, {}, namedGroupFull, {{4, 5}}] == "E232"];
requireTrue["named stage groups: members placed after the record do not gate it",
  namedGroupVerdict[namedGroupStages, {}, namedGroupLate, {{3, 4}}] == "ok" &&
  Select[namedGroupStages, MemberQ[namedGroupReach, {#, 6}] &] === {1, 2, 3, 4, 5} &&
  Select[namedGroupStages, MemberQ[namedGroupLate, {#, 6}] &] === {1, 2, 5} &&
  Select[namedGroupStages, MemberQ[namedGroupLate, {6, #}] &] === {3, 4}];
requireTrue["named stage groups: a member's own placement is kept beside the copied one and counted, not refused",
  With[{union = Join[{{4, 2}}, namedGroupSamePlacement[[1]]]},
    union === {{4, 2}, {3, 2}, {4, 2}} &&
    Length[union] + Length[namedGroupSamePlacement[[2]]] == 4 &&
    namedGroupVerdict[namedGroupStages, union, namedGroupReach, namedGroupSamePlacement[[2]]] == "ok" &&
    Length[namedGroupSamePlacement[[1]]] =!= Length[union]]];
requireTrue["named stage groups: a member's own opposing placement is refused by the ordinary cycle check",
  With[{union = Join[{{2, 4}}, namedGroupSamePlacement[[1]]]},
    namedGroupVerdict[namedGroupStages, union, namedGroupClose[Join[namedGroupEdges, union], namedGroupNodes],
      namedGroupSamePlacement[[2]]] == "E231" &&
    namedGroupVerdict[namedGroupStages, namedGroupSamePlacement[[1]], namedGroupReach, namedGroupSamePlacement[[2]]] == "ok"]];
requireTrue["named stage groups: a stage in two groups receives both groups' placements and pairs",
  Join[namedGroupSamePlacement[[1]], namedGroupOverlap[[1]]] === {{3, 2}, {4, 2}, {4, 2}, {8, 2}} &&
  Join[namedGroupSamePlacement[[2]], namedGroupOverlap[[2]]] === {{3, 4}, {4, 8}} &&
  namedGroupCount[namedGroupSamePlacement] + namedGroupCount[namedGroupOverlap] == 6];
requireTrue["named stage groups: overlapping groups assert nothing between stages that share no group",
  With[{vertices = {2, 3, 4, 8}, edges = {{3, 2}, {4, 2}, {8, 2}, {3, 8}}},
    namedGroupVerdict[vertices, {}, namedGroupClose[edges, vertices], {{3, 4}, {4, 8}}] == "ok" &&
    namedGroupVerdict[vertices, {}, namedGroupClose[edges, vertices], {{3, 4}, {4, 8}, {3, 8}}] == "E232"]];
requireTrue["named stage groups: conflicting placements of overlapping groups are refused by the ordinary cycle check",
  With[{vertices = {2, 3, 4, 8}, other = namedGroupExpand[{4, 8}, {}, {2}]},
    namedGroupVerdict[vertices, {}, namedGroupClose[Join[namedGroupSamePlacement[[1]], other[[1]]], vertices],
      Join[namedGroupSamePlacement[[2]], other[[2]]]] == "E231" &&
    namedGroupVerdict[vertices, {}, namedGroupClose[namedGroupSamePlacement[[1]], vertices], namedGroupSamePlacement[[2]]] == "ok"]];
requireTrue["named stage groups: a present preparing member keeps its required edge, so pairing it with an ordinary stage fails condition 3",
  And @@ Table[
    With[{vertices = {2, 3, p}, edges = {{p, 2}, {p, 3}}},
      namedGroupVerdict[vertices, {}, namedGroupClose[edges, vertices], {{p, 3}}] == "E232" &&
      namedGroupVerdict[vertices, {}, namedGroupClose[DeleteCases[edges, {p, 3}], vertices], {{p, 3}}] == "ok"],
    {p, {1, 12, 13}}]];
requireTrue["named stage groups: two preparing members that both place themselves follow the ordinary placement rules",
  With[{vertices = {12, 1, 2}, placed = {{12, 2}, {1, 2}}, pair = {{12, 1}}},
    namedGroupVerdict[vertices, placed, namedGroupClose[placed, vertices], pair] == "ok" &&
    namedGroupVerdict[vertices, placed, namedGroupClose[Append[placed, {12, 1}], vertices], pair] == "E232"]];
requireTrue["named stage groups: version and propagate in one group are a repeated member",
  !namedGroupTyp[{1, 14}] && Length[Union[{1, 14}]] == 2 &&
  namedGroupTyp[{14, 2}] && namedGroupFilter[namedGroupCanon[{14, 2}]] === {1, 2} &&
  namedGroupVerdict[{1, 2}, {}, {{1, 2}}, {{1, 2}}] == "E232"];
requireTrue["named stage groups, negative control: asserting only adjacent pairs misses the pair of the first and last of three members and breaks the count",
  !namedGroupCountGridQ[namedGroupExpandAdjacent] &&
  !MemberQ[namedGroupExpandAdjacent[{3, 8, 4}, {2}, {1}][[2]], {3, 4}] &&
  namedGroupCount[namedGroupExpandAdjacent[{3, 8, 4}, {2}, {1}]] == 8];

(* Named stage groups as targets (SPEC.md §13.11, Entries and Named groups;
   MATH.md §2.1). A name in before or after that is a group stands for every
   remaining member. The finite alphabet extends the witnesses above:
   1 version, 2 build, 3 integration, 4 unit, 5 publish, 6 record,
   7 announce, 8 test, 9 checks, 10 unknown, 11 bridge, 12 sign,
   13 syncLock, 14 propagate, 15 audit, 16 summary, 17 reports,
   18 optional, 19 mixed. Each row is an effective key and its member
   list. Existing entry, key and collision checks precede these witnesses.
   Only user stages of equal rank occur in the two complete groups here.
   Inputs with surviving pairs are in stage order. Negative control: a
   target projection that keeps only the first member misses two edges. *)
namedGroupTargetStages = {1, 2, 3, 4, 5, 11, 15, 16};
namedGroupTargetOptional = {5, 7, 8, 12, 13};
namedGroupTargetRows = {{9, {3, 4}}, {17, {15, 16}}, {18, {7, 8}}, {19, {4, 8}}};
namedGroupTargetCanon[x_] := x /. 14 -> 1;
namedGroupTargetValidMembers[names_] := With[{m = namedGroupTargetCanon[names]},
  Length[m] >= 2 && Length[Union[m]] == Length[m] &&
  Complement[m, Union[namedGroupTargetStages, namedGroupTargetOptional]] === {}];
namedGroupTargetKeep[names_] := Select[namedGroupTargetCanon[names],
  MemberQ[namedGroupTargetStages, #] || !MemberQ[namedGroupTargetOptional, #] &];
namedGroupTargetIndex[rows_] := If[And @@ (namedGroupTargetValidMembers[Last[#]] & /@ rows),
  ({First[#], namedGroupTargetKeep[Last[#]]} & /@ rows), $Failed];
namedGroupTargetTable = namedGroupTargetIndex[namedGroupTargetRows];
namedGroupTargetMembers[ix_, name_] := With[{row = Select[ix, First[#] == name &]},
  If[row === {}, {name}, Last[First[row]]]];
namedGroupTargetAll[m_] := m;
namedGroupTargetOne[m_] := If[m === {}, {}, {First[m]}];
namedGroupTargetSubstitute[ix_, names_, project_] := If[names === {}, {},
  Join[project[namedGroupTargetMembers[ix, First[names]]], namedGroupTargetSubstitute[ix, Rest[names], project]]];
namedGroupTargetList[ix_, raw_, project_] := namedGroupTargetSubstitute[ix, namedGroupTargetKeep[raw], project];
(* Return carrier-to-target references for condition 1, directed edges for
   condition 2 and asserted pairs for condition 3. A target key supplies
   only its members. An explicit parallel name remains a stage reference. *)
namedGroupTargetCross[x_, y_] := If[x === {} || y === {}, {}, Tuples[{x, y}]];
namedGroupTargetPairs[m_] := If[Length[m] < 2, {}, Subsets[m, {2}]];
namedGroupTargetEmit[m_, b_, a_, p_] := {
  Join[namedGroupTargetCross[m, Join[b, a, p]], namedGroupTargetPairs[m]],
  Join[namedGroupTargetCross[m, b], namedGroupTargetCross[a, m]],
  Join[namedGroupTargetCross[m, p], namedGroupTargetPairs[m]]};
namedGroupTargetExpand[ix_, source_, before_, after_, parallel_, project_] := namedGroupTargetEmit[
  namedGroupTargetMembers[ix, source], namedGroupTargetList[ix, before, project],
  namedGroupTargetList[ix, after, project], namedGroupTargetKeep[parallel]];
namedGroupTargetStep[s_, b_, a_] := namedGroupTargetExpand[namedGroupTargetTable, s, b, a, {}, namedGroupTargetAll];
namedGroupTargetVerdict[refs_, reach_, pairs_] := Which[
  Select[refs, First[#] == Last[#] || !MemberQ[namedGroupTargetStages, Last[#]] &] =!= {}, "E230",
  Select[reach, First[#] == Last[#] &] =!= {}, "E231",
  Intersection[reach, Join[pairs, Reverse /@ pairs]] =!= {}, "E232",
  True, "ok"];
namedGroupTargetForward = {{3, 15}, {3, 16}, {4, 15}, {4, 16}};
namedGroupTargetReverse = {{15, 3}, {15, 4}, {16, 3}, {16, 4}};
namedGroupTargetFromChecks = namedGroupTargetStep[9, {17}, {}];
namedGroupTargetToReports = namedGroupTargetStep[17, {}, {9}];
namedGroupTargetParallel = namedGroupTargetExpand[namedGroupTargetTable, 11, {}, {}, {9, 18}, namedGroupTargetAll];
namedGroupTargetMutant = namedGroupTargetExpand[namedGroupTargetTable, 17, {}, {9}, {}, namedGroupTargetOne];
namedGroupTargetComplete[step_] := step[[2]] === namedGroupTargetForward && step[[3]] === {{15, 16}};

requireTrue["named stage groups: group targets are indexed after the members pass the declaration check, and a group with no member left keeps its key",
  namedGroupTargetTable === {{9, {3, 4}}, {17, {15, 16}}, {18, {}}, {19, {4}}} &&
  namedGroupTargetIndex[{{9, {3, 17}}}] === $Failed && namedGroupTargetIndex[{{9, {3, 10}}}] === $Failed &&
  namedGroupTargetIndex[{{9, {1, 14}}}] === $Failed && namedGroupTargetIndex[{{9, {8}}}] === $Failed &&
  namedGroupTargetIndex[{{9, {14, 12, 13}}}] === {{9, {1}}}];
requireTrue["named stage groups: a stage before or after a group is placed against both members, and the group key adds no vertex",
  namedGroupTargetStep[11, {9}, {}] === {{{11, 3}, {11, 4}}, {{11, 3}, {11, 4}}, {}} &&
  namedGroupTargetStep[11, {}, {9}] === {{{11, 3}, {11, 4}}, {{3, 11}, {4, 11}}, {}} &&
  Intersection[namedGroupTargetStages, First /@ namedGroupTargetTable] === {}];
requireTrue["named stage groups: a group before another group and the other after it agree on all four edges",
  namedGroupTargetComplete[namedGroupTargetToReports] && namedGroupTargetFromChecks[[2]] === namedGroupTargetForward &&
  namedGroupTargetFromChecks[[3]] === {{3, 4}} && namedGroupTargetStep[9, {}, {17}][[2]] === namedGroupTargetReverse &&
  namedGroupTargetStep[17, {9}, {}][[2]] === namedGroupTargetReverse &&
  namedGroupTargetVerdict[Join[namedGroupTargetFromChecks[[1]], namedGroupTargetToReports[[1]]], namedGroupTargetForward,
    Join[namedGroupTargetFromChecks[[3]], namedGroupTargetToReports[[3]]]] === "ok"];
requireTrue["named stage groups: a group target is read from the effective declarations in any declaration order",
  namedGroupTargetExpand[namedGroupTargetIndex[Reverse[namedGroupTargetRows]], 9, {17}, {}, {}, namedGroupTargetAll] === namedGroupTargetFromChecks &&
  namedGroupTargetExpand[namedGroupTargetIndex[{{9, {3, 8}}}], 11, {}, {9}, {}, namedGroupTargetAll][[2]] === {{3, 11}}];
requireTrue["named stage groups: a target list mixing stages and groups keeps order and repeats while absent built-ins drop",
  namedGroupTargetList[namedGroupTargetTable, {8, 9, 14, 18, 19, 9}, namedGroupTargetAll] === {3, 4, 1, 4, 3, 4} &&
  Length[namedGroupTargetStep[17, {9, 9}, {19, 8}][[1]]] == 2 (2 + 2 + 1) + 1];
requireTrue["named stage groups: targets that expand to nothing leave the default place and the pair assertions",
  namedGroupTargetStep[11, {18}, {8}] === {{}, {}, {}} &&
  namedGroupTargetStep[9, {}, {18}] === {{{3, 4}}, {}, {{3, 4}}} &&
  namedGroupTargetStep[18, {10}, {18}] === {{}, {}, {}} &&
  namedGroupTargetStep[19, {}, {17}] === {{{4, 15}, {4, 16}}, {{15, 4}, {16, 4}}, {}}];
requireTrue["named stage groups: a target that is neither a stage nor a group stays with its carrying stage and fails condition 1",
  With[{r = namedGroupTargetStep[17, {}, {18, 10}]},
    r[[1]] === {{15, 10}, {16, 10}, {15, 16}} &&
    namedGroupTargetVerdict[r[[1]], {}, {}] === "E230"] &&
  namedGroupTargetVerdict[namedGroupTargetStep[11, {10}, {}][[1]], {}, {}] === "E230"];
requireTrue["named stage groups: a group naming itself or a member naming its own group reaches the ordinary check of condition 1",
  And @@ (namedGroupTargetVerdict[#[[1]], {}, {}] === "E230" & /@
    {namedGroupTargetStep[9, {9}, {}], namedGroupTargetStep[3, {}, {9}], namedGroupTargetStep[19, {}, {9}], namedGroupTargetStep[19, {}, {19}]})];
requireTrue["named stage groups: a parallel naming a group, with or without members left, fails condition 1",
  namedGroupTargetParallel === {{{11, 9}, {11, 18}}, {}, {{11, 9}, {11, 18}}} &&
  namedGroupTargetVerdict[namedGroupTargetParallel[[1]], {}, namedGroupTargetParallel[[3]]] === "E230"];
requireTrue["named stage groups: mutual group targets expand once and the resulting cycle fails condition 2",
  With[{opposite = namedGroupTargetStep[17, {9}, {}]},
    namedGroupTargetVerdict[Join[namedGroupTargetFromChecks[[1]], opposite[[1]]],
      Tuples[{{3, 4, 15, 16}, {3, 4, 15, 16}}],
      Join[namedGroupTargetFromChecks[[3]], opposite[[3]]]] === "E231" &&
    Union[namedGroupTargetFromChecks[[2]], opposite[[2]]] === Union[namedGroupTargetForward, namedGroupTargetReverse]]];
requireTrue["named stage groups: an order between members of a group after target expansion still fails condition 3",
  namedGroupTargetVerdict[namedGroupTargetFromChecks[[1]], Append[namedGroupTargetFromChecks[[2]], {3, 4}],
    namedGroupTargetFromChecks[[3]]] === "E232"];
requireTrue["named stage groups: a stage after a group starts only after both members finish, in either completion order",
  And @@ Table[With[{pred = First /@ namedGroupTargetStep[11, {}, {9}][[2]]},
    Complement[pred, Take[order, 1]] === {Last[order]} && Complement[pred, order] === {}],
    {order, {{3, 4}, {4, 3}}}]];
requireTrue["named stage groups, negative control: a group target expanded to its first member only misses both edges out of the other member",
  !namedGroupTargetComplete[namedGroupTargetMutant] && namedGroupTargetMutant[[2]] === {{3, 15}, {3, 16}} &&
  Complement[namedGroupTargetForward, namedGroupTargetMutant[[2]]] === {{4, 15}, {4, 16}}];

ad2AssemblyResults = {};
(* AD2 finite checks on the b290e6f7 candidate with proposed R9 F3, F4 and F10.
   Command, binding, edge and outcome records are symbolic. No shell is run. *)

ad2Fault = "none";
ad2Checks = 0;
ad2Failures = 0;
ad2Require[label_, result_] := AppendTo[ad2AssemblyResults, {label, TrueQ[result]}];

(* Each negative control reevaluates the same predicate against a single
   altered rule. A surviving mutation fails the invocation. *)
SetAttributes[ad2Case, HoldAll];
ad2Case[label_, fault_, predicate_] := (
  ad2Require[label, predicate];
  Block[{ad2Fault = fault}, ad2Require["mutant rejected for " <> label, predicate === False]]);

ad2Name[name_String] := ToLowerCase[name];
ad2SameName[left_String, right_String] := ad2Name[left] === ad2Name[right];
ad2Find[rows_, name_] := Module[{found},
  found = Select[rows, ad2SameName[#[[1]], name] &];
  If[found === {}, None, First[found]]];

ad2Overlay[bindings_, row_] := Module[{previous, value},
  previous = ad2Find[bindings, row[[1]]];
  value = row[[2]];
  If[ad2Fault === "retain-mode" && previous =!= None &&
      Head[previous[[2]]] === ad2Group && Head[value] === ad2Group && value[[2]] === None,
    value = ad2Group[value[[1]], previous[[2, 2]]]];
  Append[Select[bindings, !ad2SameName[#[[1]], row[[1]]] &], {row[[1]], value}]];

ad2Effective[layers_] := Fold[Function[{effective, layer},
  Fold[ad2Overlay, effective, layer]], {}, layers];

ad2Commands[value_String] := {value};
ad2Commands[value_List] :=
  If[ad2Fault === "sort-commands", Sort[value], value];

ad2Canonical[value_String] := value;
ad2Canonical[value_List] := If[Length[value] === 1, First[value], value];
ad2Canonical[value_ad2Group] :=
  If[ad2Fault === "serialize-expansion", value[[1]], value];
ad2Write[bindings_] := {#[[1]], ad2Canonical[#[[2]]]} & /@ bindings;

ad2RunBinding[scripts_, flow_, name_] :=
  If[ad2Fault === "flow-first" && ad2Find[flow, name] =!= None,
    ad2Find[flow, name], ad2Find[scripts, name]];

ad2OrderedBinding[nearestFirst_, name_] := Module[{resolved, found},
  resolved = ad2Find[#, name] & /@ nearestFirst;
  found = Select[resolved, # =!= None &];
  If[ad2Fault === "skip-found-group", found = Select[found, Head[#[[2]]] =!= ad2Group &]];
  If[found === {}, None, First[found]]];

ad2NameListQ[items_] := ListQ[items] && And @@ (StringQ /@ items);

ad2Settlement[None] := "all";
ad2Settlement[Null] := If[ad2Fault === "refuse-null-settle", ad2Refusal["settle"], "all"];
ad2Settlement[mode_] := If[MemberQ[{"all", "any", "race"}, mode], mode, ad2Refusal["settle"]];

(* Null represents an explicitly supplied null; None represents omission.
   Keep the two separate when checking raw field interpretation. *)
ad2ScriptGroupFields[fields_] := Module[{options},
  options = Select[fields, !MemberQ[{"group", "settle"}, First[#]] &];
  If[StringQ[ad2Fault] && MemberQ[{"allow-before", "allow-after"}, ad2Fault],
    options = Select[options, "allow-" <> First[#] =!= ad2Fault &]];
  If[options === {}, "OK", ad2Refusal[First[First[options]]]]];

ad2LoginFields[fields_] := Module[{effective, options},
  effective = If[ad2Fault === "count-null-login-field", fields, Select[fields, Last[#] =!= Null &]];
  options = Select[effective, !MemberQ[{"group", "settle"}, First[#]] &];
  If[options === {}, "OK", ad2Refusal["login field"]]];

ad2Shape[ad2Group[members_, mode_]] := Module[{names, settle},
  If[StringQ[members] && ad2Fault === "scalar-is-member-list",
    Return[ad2Refusal["at least two"]]];
  If[!ad2NameListQ[members], Return[ad2Refusal["member list"]]];
  If[Length[members] < 2 && ad2Fault =!= "one-member", Return[ad2Refusal["at least two"]]];
  names = If[ad2Fault === "case-sensitive-duplicates", members, ad2Name /@ members];
  If[Length[DeleteDuplicates[names]] != Length[names], Return[ad2Refusal["repeated member"]]];
  settle = ad2Settlement[mode];
  If[Head[settle] === ad2Refusal, settle, "OK"]];

(* The strict scope is the effective scope of this particular use. Use
   declared member order for rows, leaving ordinary commands intact. *)
ad2MemberRows[scripts_, members_] := ad2Find[scripts, #] & /@ members;
ad2Nested[rows_] := Or @@ ((# =!= None && Head[#[[2]]] === ad2Group) & /@ rows);

ad2Resolve[scripts_, group_ad2Group] := Module[{shape, members, rows, absent},
  shape = ad2Shape[group];
  If[shape =!= "OK", Return[shape]];
  members = group[[1]];
  rows = ad2MemberRows[scripts, members];
  absent = Select[members, ad2Find[scripts, #] === None &];
  If[absent =!= {} && ad2Fault =!= "skip-unknown", Return[ad2UnknownScript[First[absent]]]];
  If[ad2Nested[rows] && ad2Fault =!= "accept-nesting", Return[ad2Refusal["nested group"]]];
  ad2Resolved[DeleteCases[rows, None]]];

(* The sweep receives only scopes selected by the ordinary run filter.
   A package may have zero or one applicable member without changing shape. *)
ad2Sweep[selected_, group_ad2Group] := Module[{shape, members, rows, absent, bad},
  shape = ad2Shape[group];
  If[shape =!= "OK", Return[shape]];
  If[selected === {}, Return[{}]];
  members = group[[1]];
  rows = ad2MemberRows[#[[2]], members] & /@ selected;
  If[ad2Fault === "require-every-member-per-package" && MemberQ[Flatten[rows, 1], None],
    Return[ad2Refusal["package missing member"]]];
  absent = Select[Range[Length[members]], Function[index, And @@ (#[[index]] === None & /@ rows)]];
  If[absent =!= {} && ad2Fault =!= "drop-unavailable-member",
    Return[ad2UnknownScript[members[[First[absent]]]]]];
  bad = Or @@ (ad2Nested /@ rows);
  If[bad, Return[ad2Refusal["nested group"]]];
  Select[MapThread[{#1[[1]], DeleteCases[#2, None]} &, {selected, rows}], Last[#] =!= {} &]];

ad2Repository = {
  {"lint", "lint"}, {"unit", {"unit setup", "unit run"}}, {"ship", "ship"},
  {"prepare", {"z setup", "a run"}}, {"root-only", "root"},
  {"checks", ad2Group[{"lint", "unit"}, "all"]}
};
ad2SpaceEntry = {{"Checks", ad2Group[{"unit", "lint"}, "any"]}};
ad2SpaceFolder = {{"checks", ad2Group[{"lint", "unit"}, "race"]}};
ad2Package = {{"CHECKS", ad2Group[{"unit", "lint"}, None]},
  {"Unit", {"package setup", "package run"}}};
ad2Layers = {ad2Repository, ad2SpaceEntry, ad2SpaceFolder, ad2Package};
ad2Flow = {{"checks", ad2NamedStageGroup[{"build", "publish"}, {}, {}]}};

ad2Case["AD2 01 scalar and array retain their ordinary command order", "sort-commands",
  ad2Commands["lint"] === {"lint"} && ad2Commands[{"z setup", "a run"}] === {"z setup", "a run"} &&
  ad2Commands[{}] === {}];
ad2Case["AD2 02 group requires a list of ordinary script names", "scalar-is-member-list",
  ad2Resolve[ad2Repository, ad2Group["lint", None]] === ad2Refusal["member list"] &&
  ad2Resolve[ad2Repository, ad2Group[{"lint", 3}, None]] === ad2Refusal["member list"] &&
  ad2Resolve[ad2Repository, ad2Group[{"lint", "checks"}, None]] === ad2Refusal["nested group"]];
ad2Case["AD2 03 empty and singleton groups fail the minimum cardinality", "one-member",
  ad2Resolve[ad2Repository, ad2Group[{}, None]] === ad2Refusal["at least two"] &&
  ad2Resolve[ad2Repository, ad2Group[{"lint"}, None]] === ad2Refusal["at least two"]];
ad2Case["AD2 04 repeated member is checked using resolved script identity", "case-sensitive-duplicates",
  ad2Resolve[ad2Repository, ad2Group[{"lint", "lint"}, None]] === ad2Refusal["repeated member"] &&
  ad2Resolve[ad2Repository, ad2Group[{"lint", "LINT"}, None]] === ad2Refusal["repeated member"] &&
  Head[ad2Resolve[ad2Repository, ad2Group[{"LINT", "UNIT"}, None]]] === ad2Resolved];
ad2Case["AD2 05 strict use reports a missing member in its effective scope", "skip-unknown",
  ad2Resolve[ad2Effective[ad2Layers], ad2Group[{"Unit", "ghost"}, None]] ===
    ad2UnknownScript["ghost"] &&
  ad2Resolve[ad2Effective[ad2Layers], ad2Group[{"unit", "lint"}, None]][[1, 1]] ===
    {"Unit", {"package setup", "package run"}}];

ad2ScopedPackages = {
  {"core", {{"Unit", {"setup", "unit"}}}},
  {"web", {{"lint", "lint"}}}, {"docs", {{"preview", "preview"}}}
};
ad2Case["AD2 05a sweep selects each member across packages independently", "require-every-member-per-package",
  ad2Sweep[ad2ScopedPackages, ad2Group[{"unit", "lint"}, None]] ===
    {{"core", {{"Unit", {"setup", "unit"}}}}, {"web", {{"lint", "lint"}}}} &&
    ad2Sweep[{}, ad2Group[{"unit", "lint"}, None]] === {}];
ad2Case["AD2 05b sweep refuses a member absent from every selected package", "drop-unavailable-member",
  Module[{universe, selected},
    universe = Append[ad2ScopedPackages, {"unselected", {{"ghost", "ghost"}}}];
    selected = Select[universe, First[#] =!= "unselected" &];
    ad2Sweep[selected, ad2Group[{"Unit", "ghost"}, None]] === ad2UnknownScript["ghost"] &&
      ad2Sweep[universe, ad2Group[{"Unit", "ghost"}, None]] ===
        {{"core", {{"Unit", {"setup", "unit"}}}}, {"unselected", {{"ghost", "ghost"}}}}]];

ad2Case["AD2 06 nearer folded binding replaces members and mode and leaves sibling intact", "retain-mode",
  Module[{effective, sibling},
    effective = ad2Effective[ad2Layers];
    sibling = ad2Effective[Take[ad2Layers, 3]];
    ad2Find[effective, "checks"] === {"CHECKS", ad2Group[{"unit", "lint"}, None]} &&
      ad2Find[sibling, "CHECKS"] === {"checks", ad2Group[{"lint", "unit"}, "race"]} &&
      ad2Settlement[ad2Find[effective, "checks"][[2, 2]]] === "all" &&
      ad2Find[effective, "root-only"] === {"root-only", "root"} &&
      ad2Find[sibling, "unit"] === {"unit", {"unit setup", "unit run"}} &&
      Count[ad2Name[#[[1]]] & /@ effective, "checks"] === 1]];

ad2Require["AD2 07 scalar group array replacement never resurrects the old form",
  Module[{scalar, group, array},
    scalar = {{"checks", "old"}};
    group = {{"CHECKS", ad2Group[{"unit", "lint"}, "any"]}};
    array = {{"Checks", {"setup", "run"}}};
    ad2Effective[{scalar, group}] === group &&
      ad2Effective[{scalar, group, array}] === array &&
      ad2Effective[{group, scalar}] === scalar]];
ad2Case["AD2 08 rewrite preserves the group object and authored member order", "serialize-expansion",
  Module[{group, written},
    group = {"checks", ad2Group[{"unit", "LINT"}, "race"]};
    written = ad2Write[{group, {"solo", {"one"}}}];
    written === {group, {"solo", "one"}} && ad2Write[written] === written]];
ad2Case["AD2 09 run keeps the script binding separate from same name flow group", "flow-first",
  ad2RunBinding[ad2Repository, ad2Flow, "CHECKS"] === ad2Find[ad2Repository, "checks"] &&
  ad2RunBinding[{}, ad2Flow, "checks"] === None];
ad2Case["AD2 10 ordered fallback stops on a found group", "skip-found-group",
  ad2OrderedBinding[{ad2Package, {{"checks", "wrong fallback"}}}, "checks"] === First[ad2Package] &&
  ad2OrderedBinding[{{}, {{"checks", "actual fallback"}}}, "checks"] ===
    {"checks", "actual fallback"}];

(* Only selected, ordinary script rows contribute vertices and pairs. *)
ad2Pairs[vertices_] :=
  If[ad2Fault === "adjacent-pairs" && Length[vertices] > 1, Partition[Sort[vertices], 2, 1],
    Subsets[Sort[vertices], {2}]];

ad2Project[ad2Resolved[rows_]] := Module[{vertices},
  vertices = ad2Name[#[[1]]] & /@ rows;
  ad2Plan[vertices, ad2Pairs[vertices], {}]];

ad2Index[vertices_, target_] := Module[{found = 0, index},
  Do[If[vertices[[index]] === target, found = index; Break[]], {index, Length[vertices]}];
  found];
ad2Cell[width_, from_, to_] := width (from - 1) + to;
ad2Reach[vertices_, edges_] := Module[{width, reach, edge, from, to, via},
  width = Length[vertices];
  reach = ConstantArray[False, width width];
  Do[
    from = ad2Index[vertices, edge[[1]]]; to = ad2Index[vertices, edge[[2]]];
    reach[[ad2Cell[width, from, to]]] = True,
    {edge, edges}];
  Do[
    If[reach[[ad2Cell[width, from, via]]] && reach[[ad2Cell[width, via, to]]],
      reach[[ad2Cell[width, from, to]]] = True],
    {via, width}, {from, width}, {to, width}];
  reach];

ad2Graph[vertices_, pairs_, stated_, existing_] := Module[
  {edges, bad, width, reach, diagonal, related},
  edges = Join[stated, existing];
  If[ad2Fault === "drop-self", edges = Select[edges, #[[1]] =!= #[[2]] &]];
  bad = Select[Join[edges, pairs],
    !MemberQ[vertices, #[[1]]] || !MemberQ[vertices, #[[2]]] || #[[1]] === #[[2]] &];
  If[bad =!= {}, Return["E230"]];
  width = Length[vertices];
  reach = ad2Reach[vertices, edges];
  diagonal = Table[reach[[ad2Cell[width, index, index]]], {index, width}];
  If[MemberQ[diagonal, True] && ad2Fault =!= "skip-cycle", Return["E231"]];
  If[ad2Fault === "ignore-indirect", reach = ad2Reach[vertices, {}]];
  related = Select[pairs,
    (reach[[ad2Cell[width, ad2Index[vertices, #[[1]]], ad2Index[vertices, #[[2]]]]]] ||
     reach[[ad2Cell[width, ad2Index[vertices, #[[2]]], ad2Index[vertices, #[[1]]]]]]) &];
  If[related === {}, "OK", "E232"]];

ad2StageScope[stage_, groupWork_, flowEdges_] :=
  If[ad2Fault === "replace-stage", ad2StageWork[groupWork[[1]], groupWork, flowEdges],
    ad2StageWork[stage, groupWork, flowEdges]];

ad2FixtureStage = ad2Stage["build", {"beforeBuild", "postBuild"}, "compiling",
  {"version"}, {"publish"}];
ad2FixtureFlowEdges = {{"version", "build"}, {"build", "publish"}};
ad2FixtureStageGroup = ad2Group[{"lint", "unit"}, None];
ad2FixtureMembers = {"lint", "unit"};

ad2Case["AD2 11 a group contributes selected member work and every unordered pair", "adjacent-pairs",
  ad2Project[ad2Resolve[ad2Repository, ad2Group[{"unit", "ship", "lint"}, None]]] ===
    ad2Plan[{"unit", "ship", "lint"}, {{"lint", "ship"}, {"lint", "unit"}, {"ship", "unit"}}, {}] &&
  ad2Project[ad2Resolved[{{"unit", "unit"}}]] === ad2Plan[{"unit"}, {}, {}] &&
  ad2Project[ad2Resolved[{}]] === ad2Plan[{}, {}, {}]];
ad2Case["AD2 12 scripts group refuses before even for an unselected target", "allow-before",
  ad2ScriptGroupFields[{{"group", {"lint", "unit"}}, {"before", {"ship", 3}}}] === ad2Refusal["before"] &&
  ad2ScriptGroupFields[{{"group", {"lint", "unit"}}, {"before", "ship"}}] === ad2Refusal["before"]];
ad2Case["AD2 12a scripts group refuses after even for an unselected target", "allow-after",
  ad2ScriptGroupFields[{{"group", {"lint", "unit"}}, {"after", "prepare"}}] === ad2Refusal["after"] &&
  ad2ScriptGroupFields[{{"group", {"lint", "unit"}}, {"settle", "any"}}] === "OK"];

ad2StageNamedBinding[stage_, scripts_, flow_, name_, flowEdges_] := Module[{entry, work},
  entry = ad2Find[scripts, name];
  work = If[ad2Fault === "import-named-flow-members",
    ad2Project[ad2Resolved[({#, {}} & /@ ad2Find[flow, name][[2, 1]])]],
    ad2Project[ad2Resolve[scripts, entry[[2]]]]];
  ad2StageScope[stage, work, flowEdges]];

ad2Case["AD2 13 same-name named flow group does not replace the script members", "import-named-flow-members",
  ad2StageNamedBinding[ad2FixtureStage, ad2Repository, ad2Flow, "checks", ad2FixtureFlowEdges] ===
    ad2StageWork[ad2FixtureStage, ad2Plan[ad2FixtureMembers, {{"lint", "unit"}}, {}], ad2FixtureFlowEdges] &&
  ad2Find[ad2Flow, "checks"][[2, 1]] === {"build", "publish"}];
ad2Case["AD2 14 stage retains its identity hooks label placement and gates", "replace-stage",
  Module[{work},
    work = ad2Project[ad2Resolve[ad2Repository, ad2FixtureStageGroup]];
    ad2StageScope[ad2FixtureStage, work, ad2FixtureFlowEdges] ===
      ad2StageWork[ad2FixtureStage, work, {{"version", "build"}, {"build", "publish"}}]]];
ad2Case["AD2 15 enclosing stage still rejects its own placement target with E230", "drop-self",
  ad2Graph[{"build", "publish"}, {}, {{"build", "build"}}, {{"build", "publish"}}] === "E230"];

ad2Case["AD2 16 ordinary cycle check precedes the incomparable pair check", "skip-cycle",
  ad2Graph[{"lint", "unit"}, {{"lint", "unit"}}, {}, {{"lint", "unit"}, {"unit", "lint"}}] === "E231"];
ad2Case["AD2 17 existing indirect ordering still contradicts an unordered pair", "ignore-indirect",
  ad2Graph[{"lint", "unit", "prepare"}, {{"lint", "unit"}}, {},
    {{"lint", "prepare"}, {"prepare", "unit"}}] === "E232"];

(* Text is opaque here. Record which command receives the existing argument
   operation, using lists of tokens so quoting is outside this finite model. *)
ad2Arguments[commands_, args_] := Module[{rows, command},
  rows = {};
  Do[AppendTo[rows, {command, {}}], {command, commands}];
  If[rows === {} || args === {}, rows, Append[Most[rows], {Last[commands], args}]]];

ad2GroupArguments[rows_, args_] := Module[{index = 0, forwarded, row, result = {}},
  Do[
    index++;
    forwarded = If[ad2Fault === "last-member-args" && index =!= Length[rows], {}, args];
    AppendTo[result, {First[row], ad2Arguments[ad2Commands[Last[row]], forwarded]}],
    {row, rows}];
  result];

ad2Case["AD2 18 trailing arguments follow each member last command rule", "last-member-args",
  Module[{resolved, args},
    resolved = ad2Resolve[Append[ad2Repository, {"noop", {}}],
      ad2Group[{"unit", "lint", "noop"}, None]];
    args = {"--watch", "one argument"};
    ad2GroupArguments[resolved[[1]], args] ===
      {{"unit", {{"unit setup", {}}, {"unit run", args}}}, {"lint", {{"lint", args}}}, {"noop", {}}} &&
      ad2GroupArguments[resolved[[1]], {}] ===
      {{"unit", {{"unit setup", {}}, {"unit run", {}}}}, {"lint", {{"lint", {}}}}, {"noop", {}}}]];

ad2MemberRun[commands_] := Module[{executed = {}, status = 0, command},
  Do[
    AppendTo[executed, command[[1]]];
    If[command[[2]] =!= 0 && status === 0, status = command[[2]];
      If[ad2Fault =!= "flatten-member-commands", Break[]]],
    {command, commands}];
  {executed, status}];

ad2OneSlotRun[members_] := Module[{trace = {}, status = 0, member, result},
  Do[
    result = ad2MemberRun[member[[2]]];
    AppendTo[trace, {member[[1]], result[[1]], result[[2]]}];
    If[result[[2]] =!= 0 && (status === 0 || ad2Fault === "last-member-failure"),
      status = result[[2]]];
    If[status =!= 0 && ad2Fault === "stop-after-failed-member", Break[]],
    {member, members}];
  {trace, status}];

ad2GroupMembers = {
  {"unit", {{"prepare", 0}, {"refuse", 7}, {"unreached", 99}}},
  {"lint", {{"lint", 9}}},
  {"ship", {{"ship", 0}}}
};
ad2OneSlotExpected = {{{"unit", {"prepare", "refuse"}, 7}, {"lint", {"lint"}, 9},
  {"ship", {"ship"}, 0}}, 7};

ad2Case["AD2 19 one slot retains queued members after a failure", "stop-after-failed-member",
  ad2OneSlotRun[ad2GroupMembers] === ad2OneSlotExpected];
ad2Case["AD2 20 each member stops within its own failing command list", "flatten-member-commands",
  ad2MemberRun[ad2GroupMembers[[1, 2]]] === {{"prepare", "refuse"}, 7}];
(* These members may already be running. Use the actual observation order,
   including a first failure from a member declared later. *)
ad2AllStatus[trace_] := Module[{failures = Select[trace, Last[#] =!= 0 &]},
  If[failures === {}, 0, Last[If[ad2Fault === "last-member-failure", Last[failures], First[failures]]]]];
ad2Case["AD2 21 all uses the first observed nonzero member result", "last-member-failure",
  ad2AllStatus[ad2OneSlotExpected[[1]]] === 7 &&
  ad2AllStatus[Reverse[ad2OneSlotExpected[[1]]]] === 9 &&
  ad2AllStatus[{{"unit", {"unit"}, 0}, {"lint", {"lint"}, 0}}] === 0];

(* Only the completion orders of siblings already running are enumerated.
   Each completion is an admitted observation, independently of dispatch. *)
ad2MergeOne[outputs_, row_] := Module[{index, merged = outputs, found = 0},
  Do[If[outputs[[index, 1]] === row[[1]], found = index; Break[]],
    {index, Length[outputs]}];
  If[found === 0, Append[outputs, row], ReplacePart[merged, found -> row]]];

ad2MergeBuffers[declaration_, completions_] := Module[{order, exports},
  order = If[ad2Fault === "completion-order-exports", First /@ completions, declaration];
  exports = (ad2Find[completions, #][[3]] &) /@ order;
  Fold[ad2MergeOne, {}, Flatten[exports, 1]]];

ad2SuccessfulCompletions = {
  {"unit", "passed", {{"COLOR", "blue", "unit"}, {"UNIT_DETAIL", "ran", "unit"}}},
  {"lint", "passed", {{"COLOR", "green", "lint"}, {"LINT_DETAIL", "ran", "lint"}}}
};
ad2SuccessfulExports = {{"COLOR", "green", "lint"}, {"UNIT_DETAIL", "ran", "unit"},
  {"LINT_DETAIL", "ran", "lint"}};
ad2Case["delegated: AD2 23 successful all merges admitted exports in declaration order", "completion-order-exports",
  (ad2MergeBuffers[{"unit","lint"}, #] & /@ Permutations[ad2SuccessfulCompletions]) ===
    ConstantArray[ad2SuccessfulExports, 2]];

(* The path rule tests admitted file bytes. Re-exported environment values
   have their independent, ordered merge rule above. *)
ad2FileOutcome[files_] := Module[{conflicts, incident},
  conflicts = Select[Subsets[files, {2}],
    #[[1, 2]] === #[[2, 2]] && #[[1, 3]] =!= #[[2, 3]] &];
  If[conflicts === {} || ad2Fault === "last-file-wins", Return["accepted"]];
  incident = First[conflicts];
  ad2IOIntegrity[incident[[1, 2]], Sort[{incident[[1, 1]], incident[[2, 1]]}]]];

ad2Case["delegated: AD2 24 file conflict reports differing bytes path and both writer identities", "last-file-wins",
  Module[{different, equal, separate, expected},
    different = {{"unit", "coverage/report", {65}}, {"lint", "coverage/report", {66}}};
    equal = {First[different], {"lint", "coverage/report", {65}}};
    separate = {First[different], {"lint", "coverage/lint", {66}}};
    expected = ad2IOIntegrity["coverage/report", {"lint", "unit"}];
    ad2FileOutcome[different] === expected && ad2FileOutcome[Reverse[different]] === expected &&
      ad2FileOutcome[equal] === "accepted" && ad2FileOutcome[separate] === "accepted"]];

ad2RootsFor[entry_, name_] := Module[{row},
  row = ad2Find[entry, name];
  If[row === None, {}, row[[2]]]];

ad2RunRoots[entry_, group_, members_] := Module[{selected},
  selected = ad2Find[entry, group];
  If[selected =!= None && ad2Fault =!= "ignore-group-output-override", Return[selected[[2]]]];
  Union[Flatten[(ad2RootsFor[entry, #] &) /@ members, 1]]];

ad2Case["AD2 25 declared group roots override member union including explicitly empty", "ignore-group-output-override",
  Module[{entry, selected, members},
    entry = {{"unit", {"shared", "unit-results"}}, {"lint", {"shared", "lint-results"}}};
    selected = ad2Sweep[ad2ScopedPackages, ad2Group[{"unit", "lint"}, None]];
    members = First /@ selected[[1, 2]];
    ad2RunRoots[entry, "checks", members] === {"shared", "unit-results"} &&
    ad2RunRoots[entry, "checks", {"unit", "lint"}] === {"lint-results", "shared", "unit-results"} &&
      ad2RunRoots[Append[entry, {"CHECKS", {"group-results"}}], "checks", {"unit", "lint"}] ===
        {"group-results"} &&
      ad2RunRoots[Append[entry, {"CHECKS", {}}], "checks", {"unit", "lint"}] === {}]];

ad2Case["AD2 26 nested and self-referencing groups use the nested shape refusal", "accept-nesting",
  Module[{recursive},
    recursive = ad2Group[{"lint", "checks"}, None];
    ad2Resolve[ad2Repository, ad2Group[{"unit", "checks"}, None]] === ad2Refusal["nested group"] &&
      ad2Resolve[{{"checks", recursive}, {"lint", "lint"}}, recursive] === ad2Refusal["nested group"]]];

ad2ResolveOrdered[nearestFirst_, effective_, name_] := Module[{binding, scope},
  binding = ad2OrderedBinding[nearestFirst, name];
  If[binding === None, Return[ad2UnknownScript[name]]];
  scope = If[ad2Fault === "binding-scope-for-leaves", Last[nearestFirst], effective];
  ad2Resolve[scope, binding[[2]]]];

ad2Case["AD2 27 fallback binding and effective member scope remain separate", "binding-scope-for-leaves",
  Module[{repo, space, resolved},
    repo = {{"testBoth", ad2Group[{"unit", "lint"}, None]},
      {"unit", "root unit"}, {"lint", "root lint"}};
    space = {{"lint", "space lint"}};
    resolved = ad2ResolveOrdered[{space, repo}, ad2Effective[{repo, space}], "testBoth"];
    resolved === ad2Resolved[{{"unit", "root unit"}, {"lint", "space lint"}}]]];

(* Stage script references retain list positions. One group contributes a
   parallel part whose completion precedes the next ordinary part. *)
ad2StagePartEdges[ad2SequenceParts[parts___]] := Module[{nodes, neighboring, edgeGroups},
  nodes = {parts};
  neighboring = Partition[nodes, 2, 1];
  edgeGroups = Tuples /@ neighboring;
  Flatten[edgeGroups, 1]];

ad2StagePartReady[parts_, node_, completed_] := Module[{incoming},
  incoming = Select[ad2StagePartEdges[parts], #[[2]] === node &];
  If[ad2Fault === "next-after-first-member" && incoming =!= {},
    incoming = Take[incoming, 1]];
  And @@ (MemberQ[completed, #[[1]]] & /@ incoming)];

ad2Case["AD2 28 mixed stage reference list waits for successful default all", "next-after-first-member",
  Module[{parts},
    parts = ad2SequenceParts[{"prepare"}, {"lint", "unit"}, {"finish"}];
    ad2StagePartEdges[parts] ===
      {{"prepare", "lint"}, {"prepare", "unit"}, {"lint", "finish"}, {"unit", "finish"}} &&
      !ad2StagePartReady[parts, "lint", {}] && ad2StagePartReady[parts, "lint", {"prepare"}] &&
      !ad2StagePartReady[parts, "finish", {"prepare", "lint"}] &&
      !ad2StagePartReady[parts, "finish", {"prepare", "unit"}] &&
      ad2StagePartReady[parts, "finish", {"prepare", "unit", "lint"}]]];
ad2Case["AD2 29 null settle behaves as omission and non-null modes keep their meaning", "refuse-null-settle",
  ad2Settlement[Null] === ad2Settlement[None] && ad2Settlement[None] === "all" &&
  ad2Settlement["all"] === "all" && ad2Settlement["any"] === "any" &&
  ad2Settlement["race"] === "race" && ad2Settlement["null"] === ad2Refusal["settle"] &&
  ad2Settlement[""] === ad2Refusal["settle"]];
ad2Case["AD2 30 null inline login fields are absent", "count-null-login-field",
  ad2LoginFields[{{"group", {"unit", "lint"}}, {"settle", Null}, {"label", Null}, {"after", Null}}] === "OK" &&
  ad2LoginFields[{{"group", {"unit", "lint"}}, {"label", "Login"}}] === ad2Refusal["login field"]];

requireTrue["AD2 01 scalar and array retain their ordinary command order", MemberQ[ad2AssemblyResults, {"AD2 01 scalar and array retain their ordinary command order", True}]];
requireTrue["mutant rejected for AD2 01 scalar and array retain their ordinary command order", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 01 scalar and array retain their ordinary command order", True}]];
requireTrue["AD2 02 group requires a list of ordinary script names", MemberQ[ad2AssemblyResults, {"AD2 02 group requires a list of ordinary script names", True}]];
requireTrue["mutant rejected for AD2 02 group requires a list of ordinary script names", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 02 group requires a list of ordinary script names", True}]];
requireTrue["AD2 03 empty and singleton groups fail the minimum cardinality", MemberQ[ad2AssemblyResults, {"AD2 03 empty and singleton groups fail the minimum cardinality", True}]];
requireTrue["mutant rejected for AD2 03 empty and singleton groups fail the minimum cardinality", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 03 empty and singleton groups fail the minimum cardinality", True}]];
requireTrue["AD2 04 repeated member is checked using resolved script identity", MemberQ[ad2AssemblyResults, {"AD2 04 repeated member is checked using resolved script identity", True}]];
requireTrue["mutant rejected for AD2 04 repeated member is checked using resolved script identity", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 04 repeated member is checked using resolved script identity", True}]];
requireTrue["AD2 05 strict use reports a missing member in its effective scope", MemberQ[ad2AssemblyResults, {"AD2 05 strict use reports a missing member in its effective scope", True}]];
requireTrue["mutant rejected for AD2 05 strict use reports a missing member in its effective scope", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 05 strict use reports a missing member in its effective scope", True}]];
requireTrue["AD2 05a sweep selects each member across packages independently", MemberQ[ad2AssemblyResults, {"AD2 05a sweep selects each member across packages independently", True}]];
requireTrue["mutant rejected for AD2 05a sweep selects each member across packages independently", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 05a sweep selects each member across packages independently", True}]];
requireTrue["AD2 05b sweep refuses a member absent from every selected package", MemberQ[ad2AssemblyResults, {"AD2 05b sweep refuses a member absent from every selected package", True}]];
requireTrue["mutant rejected for AD2 05b sweep refuses a member absent from every selected package", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 05b sweep refuses a member absent from every selected package", True}]];
requireTrue["AD2 06 nearer folded binding replaces members and mode and leaves sibling intact", MemberQ[ad2AssemblyResults, {"AD2 06 nearer folded binding replaces members and mode and leaves sibling intact", True}]];
requireTrue["mutant rejected for AD2 06 nearer folded binding replaces members and mode and leaves sibling intact", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 06 nearer folded binding replaces members and mode and leaves sibling intact", True}]];
requireTrue["AD2 07 scalar group array replacement never resurrects the old form", MemberQ[ad2AssemblyResults, {"AD2 07 scalar group array replacement never resurrects the old form", True}]];
requireTrue["AD2 08 rewrite preserves the group object and authored member order", MemberQ[ad2AssemblyResults, {"AD2 08 rewrite preserves the group object and authored member order", True}]];
requireTrue["mutant rejected for AD2 08 rewrite preserves the group object and authored member order", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 08 rewrite preserves the group object and authored member order", True}]];
requireTrue["AD2 09 run keeps the script binding separate from same name flow group", MemberQ[ad2AssemblyResults, {"AD2 09 run keeps the script binding separate from same name flow group", True}]];
requireTrue["mutant rejected for AD2 09 run keeps the script binding separate from same name flow group", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 09 run keeps the script binding separate from same name flow group", True}]];
requireTrue["AD2 10 ordered fallback stops on a found group", MemberQ[ad2AssemblyResults, {"AD2 10 ordered fallback stops on a found group", True}]];
requireTrue["mutant rejected for AD2 10 ordered fallback stops on a found group", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 10 ordered fallback stops on a found group", True}]];
requireTrue["AD2 11 a group contributes selected member work and every unordered pair", MemberQ[ad2AssemblyResults, {"AD2 11 a group contributes selected member work and every unordered pair", True}]];
requireTrue["mutant rejected for AD2 11 a group contributes selected member work and every unordered pair", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 11 a group contributes selected member work and every unordered pair", True}]];
requireTrue["AD2 12 scripts group refuses before even for an unselected target", MemberQ[ad2AssemblyResults, {"AD2 12 scripts group refuses before even for an unselected target", True}]];
requireTrue["mutant rejected for AD2 12 scripts group refuses before even for an unselected target", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 12 scripts group refuses before even for an unselected target", True}]];
requireTrue["AD2 12a scripts group refuses after even for an unselected target", MemberQ[ad2AssemblyResults, {"AD2 12a scripts group refuses after even for an unselected target", True}]];
requireTrue["mutant rejected for AD2 12a scripts group refuses after even for an unselected target", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 12a scripts group refuses after even for an unselected target", True}]];
requireTrue["AD2 13 same-name named flow group does not replace the script members", MemberQ[ad2AssemblyResults, {"AD2 13 same-name named flow group does not replace the script members", True}]];
requireTrue["mutant rejected for AD2 13 same-name named flow group does not replace the script members", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 13 same-name named flow group does not replace the script members", True}]];
requireTrue["AD2 14 stage retains its identity hooks label placement and gates", MemberQ[ad2AssemblyResults, {"AD2 14 stage retains its identity hooks label placement and gates", True}]];
requireTrue["mutant rejected for AD2 14 stage retains its identity hooks label placement and gates", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 14 stage retains its identity hooks label placement and gates", True}]];
requireTrue["AD2 15 enclosing stage still rejects its own placement target with E230", MemberQ[ad2AssemblyResults, {"AD2 15 enclosing stage still rejects its own placement target with E230", True}]];
requireTrue["mutant rejected for AD2 15 enclosing stage still rejects its own placement target with E230", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 15 enclosing stage still rejects its own placement target with E230", True}]];
requireTrue["AD2 16 ordinary cycle check precedes the incomparable pair check", MemberQ[ad2AssemblyResults, {"AD2 16 ordinary cycle check precedes the incomparable pair check", True}]];
requireTrue["mutant rejected for AD2 16 ordinary cycle check precedes the incomparable pair check", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 16 ordinary cycle check precedes the incomparable pair check", True}]];
requireTrue["AD2 17 existing indirect ordering still contradicts an unordered pair", MemberQ[ad2AssemblyResults, {"AD2 17 existing indirect ordering still contradicts an unordered pair", True}]];
requireTrue["mutant rejected for AD2 17 existing indirect ordering still contradicts an unordered pair", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 17 existing indirect ordering still contradicts an unordered pair", True}]];
requireTrue["AD2 18 trailing arguments follow each member last command rule", MemberQ[ad2AssemblyResults, {"AD2 18 trailing arguments follow each member last command rule", True}]];
requireTrue["mutant rejected for AD2 18 trailing arguments follow each member last command rule", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 18 trailing arguments follow each member last command rule", True}]];
requireTrue["AD2 19 one slot retains queued members after a failure", MemberQ[ad2AssemblyResults, {"AD2 19 one slot retains queued members after a failure", True}]];
requireTrue["mutant rejected for AD2 19 one slot retains queued members after a failure", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 19 one slot retains queued members after a failure", True}]];
requireTrue["AD2 20 each member stops within its own failing command list", MemberQ[ad2AssemblyResults, {"AD2 20 each member stops within its own failing command list", True}]];
requireTrue["mutant rejected for AD2 20 each member stops within its own failing command list", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 20 each member stops within its own failing command list", True}]];
requireTrue["AD2 21 all uses the first observed nonzero member result", MemberQ[ad2AssemblyResults, {"AD2 21 all uses the first observed nonzero member result", True}]];
requireTrue["mutant rejected for AD2 21 all uses the first observed nonzero member result", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 21 all uses the first observed nonzero member result", True}]];
requireTrue["delegated: AD2 23 successful all merges admitted exports in declaration order", MemberQ[ad2AssemblyResults, {"delegated: AD2 23 successful all merges admitted exports in declaration order", True}]];
requireTrue["mutant rejected for delegated: AD2 23 successful all merges admitted exports in declaration order", MemberQ[ad2AssemblyResults, {"mutant rejected for delegated: AD2 23 successful all merges admitted exports in declaration order", True}]];
requireTrue["delegated: AD2 24 file conflict reports differing bytes path and both writer identities", MemberQ[ad2AssemblyResults, {"delegated: AD2 24 file conflict reports differing bytes path and both writer identities", True}]];
requireTrue["mutant rejected for delegated: AD2 24 file conflict reports differing bytes path and both writer identities", MemberQ[ad2AssemblyResults, {"mutant rejected for delegated: AD2 24 file conflict reports differing bytes path and both writer identities", True}]];
requireTrue["AD2 25 declared group roots override member union including explicitly empty", MemberQ[ad2AssemblyResults, {"AD2 25 declared group roots override member union including explicitly empty", True}]];
requireTrue["mutant rejected for AD2 25 declared group roots override member union including explicitly empty", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 25 declared group roots override member union including explicitly empty", True}]];
requireTrue["AD2 26 nested and self-referencing groups use the nested shape refusal", MemberQ[ad2AssemblyResults, {"AD2 26 nested and self-referencing groups use the nested shape refusal", True}]];
requireTrue["mutant rejected for AD2 26 nested and self-referencing groups use the nested shape refusal", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 26 nested and self-referencing groups use the nested shape refusal", True}]];
requireTrue["AD2 27 fallback binding and effective member scope remain separate", MemberQ[ad2AssemblyResults, {"AD2 27 fallback binding and effective member scope remain separate", True}]];
requireTrue["mutant rejected for AD2 27 fallback binding and effective member scope remain separate", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 27 fallback binding and effective member scope remain separate", True}]];
requireTrue["AD2 28 mixed stage reference list waits for successful default all", MemberQ[ad2AssemblyResults, {"AD2 28 mixed stage reference list waits for successful default all", True}]];
requireTrue["mutant rejected for AD2 28 mixed stage reference list waits for successful default all", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 28 mixed stage reference list waits for successful default all", True}]];
requireTrue["AD2 29 null settle behaves as omission and non-null modes keep their meaning", MemberQ[ad2AssemblyResults, {"AD2 29 null settle behaves as omission and non-null modes keep their meaning", True}]];
requireTrue["mutant rejected for AD2 29 null settle behaves as omission and non-null modes keep their meaning", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 29 null settle behaves as omission and non-null modes keep their meaning", True}]];
requireTrue["AD2 30 null inline login fields are absent", MemberQ[ad2AssemblyResults, {"AD2 30 null inline login fields are absent", True}]];
requireTrue["mutant rejected for AD2 30 null inline login fields are absent", MemberQ[ad2AssemblyResults, {"mutant rejected for AD2 30 null inline login fields are absent", True}]];

(* Delegated output admission and independent attempt accounting. *)
ag6AssemblyResults = {};
(* AG6 finite model on released 5aeae659. The selected observation clock is a proposal. *)

ag6Rank[declared_, member_] := First[FirstPosition[declared, member]];
ag6Declared[declared_, reports_] := Module[{ordered = {}, report},
  Do[
    Do[report = reports[[i]]; If[report[[2]] === member, AppendTo[ordered, report]], {i, Length[reports]}],
    {member, declared}
  ];
  ordered
];
ag6Observations[declared_, reports_, variant_] := Module[{members, ordered = {}, instants = {}, report},
  members = If[variant === "reverse-tie", Reverse[declared], declared];
  Do[AppendTo[instants, reports[[i]][[1]]], {i, Length[reports]}];
  instants = Sort[DeleteDuplicates[instants]];
  Do[
    Do[
      Do[
        report = reports[[i]];
        If[report[[1]] === instant && report[[2]] === member, AppendTo[ordered, report]],
        {i, Length[reports]}
      ],
      {member, members}
    ],
    {instant, instants}
  ];
  ordered
];
ag6Error[report_] := {report[[2]], report[[3]], report[[4]]};
ag6Passed[report_] := report[[3]] === 0;
ag6Snapshot[declared_, reports_, variant_] := Module[{ordered, result = {}, report},
  ordered = ag6Declared[declared, reports];
  Do[
    report = ordered[[i]];
    If[report[[6]] === True || variant === "unproven-outputs", AppendTo[result, {report[[2]], report[[5]]}]],
    {i, Length[ordered]}
  ];
  result
];
ag6At[report_, instant_] := {instant, report[[2]], report[[3]], report[[4]], report[[5]], report[[6]]};
ag6WithProof[report_, proof_] := {report[[1]], report[[2]], report[[3]], report[[4]], report[[5]], proof};
ag6WithOutputs[report_, outputs_] := {report[[1]], report[[2]], report[[3]], report[[4]], outputs, report[[6]]};

(* Return {batch,status,winner,errors,snapshot}. A missing outcome is {}.
   Each input report is verified and uniquely bound to a selected member.
   Its proof field governs the admissibility of its supplied output set. *)
ag6Resolve[mode_, declared_, reports_, variant_ : "base"] := Module[
  {observed, seen = {}, decision = {}, winner = "", status, errors, included, complete},
  observed = ag6Observations[declared, reports, variant];
  Do[
    AppendTo[seen, report];
    complete = Length[seen] === Length[declared];
    decision = Switch[mode,
      "all", If[(!ag6Passed[report] && variant =!= "all-waits") || complete, report, {}],
      "any", If[ag6Passed[report] || complete || variant === "absence-is-failure", report, {}],
      "race", report,
      _, {}
    ];
    If[decision =!= {}, Break[]],
    {report, observed}
  ];
  If[decision === {}, Return[{}]];
  status = If[ag6Passed[decision], "passed", "failed"];
  errors = If[status === "passed", {}, {ag6Error[decision]}];
  included = {decision};
  Switch[mode,
    "all",
      If[AnyTrue[seen, !ag6Passed[#] &], status = "failed"];
      If[status === "failed",
        decision = First[Select[seen, !ag6Passed[#] &]];
        errors = {ag6Error[decision]};
        winner = decision[[2]]
      ];
      included = If[variant === "late-outputs", observed, seen],
    "any", If[status === "failed",
      errors = Map[ag6Error, ag6Declared[declared, seen]];
      If[variant === "aggregate-completion-order", errors = Map[ag6Error, seen]];
      included = If[variant === "aggregate-last-wins", {decision}, {}];
      If[variant === "aggregate-last-wins", winner = decision[[2]]],
      winner = decision[[2]];
      If[variant === "any-merges-losers", included = seen]
    ],
    "race",
      winner = decision[[2]];
      If[variant === "late-outputs", included = observed]
  ];
  {
    If[mode === "all" && variant === "all-waits", Last[seen][[1]], decision[[1]]],
    status, winner, errors, ag6Snapshot[declared, included, variant]
  }
];

(* Timelines carry only own process-end, verified-report and ordinary finality
   events. Their presence remains independent of the logical group outcome. *)
ag6Through[events_, instant_] := Select[events, #[[1]] <= instant &];
ag6ReportsThrough[events_, instant_, variant_ : "base"] := Map[
  #[[4]] &,
  Select[ag6Through[events, instant],
    #[[3]] === "verified" || (variant === "exit-is-verdict" && #[[3]] === "process-end") &
  ]
];
ag6PhysicalState[member_, events_, instant_, group_, variant_ : "base"] := Module[
  {phases},
  phases = Map[#[[3]] &, Select[ag6Through[events, instant], #[[2]] === member &]];
  {
    If[MemberQ[phases, "process-end"], "ended", "running"],
    If[MemberQ[phases, "own-finality"] ||
        (variant === "exit-releases-charge" && MemberQ[phases, "process-end"]) ||
        (variant === "group-releases-charge" && group =!= {}), "released", "charged"],
    If[variant === "settlement-cancels" && group =!= {} && !MemberQ[phases, "process-end"], 1, 0]
  }
];
ag6Dependent[group_, policy_, signed_, variant_ : "base"] := Which[
  policy === "ignore-order", {"independent", {}},
  group === {} || (!signed && variant =!= "unsigned-unlocks"), {"waiting", {}},
  group[[2]] === "failed" && policy === "skip" && variant =!= "skip-continues", {"skip", {}},
  True, {"ready", group[[5]]}
];
ag6MemberDrained[member_, events_, instant_, group_, variant_] := Module[{phases, requiredPhase},
  phases = Map[#[[3]] &, Select[ag6Through[events, instant], #[[2]] === member &]];
  requiredPhase = If[variant === "exit-requires-economic-finality", "own-finality", "member-drained"];
  ag6PhysicalState[member, events, instant, group][[1]] === "ended" && MemberQ[phases, requiredPhase]
];
ag6ProcessExit[group_, roles_, events_, instant_, variant_ : "base"] := Which[
  group === {}, {"waiting", {}},
  variant =!= "exit-at-resolution" && AnyTrue[roles, !ag6MemberDrained[#, events, instant, group, variant] &],
    {"draining", {}},
  True, {"exited", If[group[[2]] === "passed", 0, 1]}
];

ag6Warnings[mode_, declared_, allReports_, group_, variant_ : "base"] := Module[
  {observations, winnerRank},
  If[group === {} || variant === "lose-warnings", Return[{}]];
  observations = ag6Observations[declared, allReports, "base"];
  winnerRank = If[group[[3]] === "", Length[declared], ag6Rank[declared, group[[3]]]];
  Map[ag6Error, Select[observations,
    !ag6Passed[#] && (
      (mode === "any" && group[[2]] === "passed") ||
      #[[1]] > group[[1]] ||
      (#[[1]] === group[[1]] && ag6Rank[declared, #[[2]]] > winnerRank)
    ) &
  ]]
];

(* The caller supplies the task's reserved width. Admission does not
   borrow slots from a peer or suppress queued work after settlement. *)
ag6MemberAdmission[declared_, started_, running_, width_, group_, rule_] := Module[{free},
  free = Max[0, If[rule === "serial", Min[1, width], width] - running];
  If[rule === "suppress" && group =!= {}, {}, With[{pending = Select[declared, !MemberQ[started, #] &]}, Take[pending, Min[Length[pending], free]]]]
];

ag6CheckCount = 0;
ag6BadCount = 0;
SetAttributes[ag6Require, HoldRest];
ag6Require[label_, predicate_, mutant_] := AppendTo[ag6AssemblyResults, {label, predicate === True && mutant === False}];

ag6DeclaredMembers = {"first", "second", "local"};
ag6WorkerFail = {2, "first", 7, "compile", {{"status", "partial"}, {"file", "worker:old"}}, True};
ag6WorkerPass = {2, "first", 0, "", {{"status", "first"}, {"file", "worker:old"}}, True};
ag6MinerFail = {5, "second", 3, "test", {{"status", "late"}, {"file", "miner:new"}}, True};
ag6MinerPass = {5, "second", 0, "", {{"status", "late"}, {"file", "miner:new"}}, True};
ag6LocalPass = {1, "local", 0, "", {{"status", "local"}}, True};
ag6LocalFail = {1, "local", 9, "lint", {{"status", "local"}}, True};
ag6Two = {"first", "second"};
ag6FailureCase = {ag6LocalPass, ag6MinerPass, ag6WorkerFail};
ag6AllFailure = ag6Resolve["all", ag6DeclaredMembers, ag6FailureCase];
ag6SuccessCase = {ag6MinerPass, ag6WorkerPass, ag6LocalPass};
ag6AggregateCase = {ag6LocalFail, ag6MinerFail, ag6WorkerFail};
ag6AnyFailed = ag6Resolve["any", ag6DeclaredMembers, ag6AggregateCase];

ag6AllFirstFailure[variant_] := ag6Resolve["all", ag6DeclaredMembers, ag6FailureCase, variant][[1 ;; 4]] ===
  {2, "failed", "first", {{"first", 7, "compile"}}};
ag6Require["AG6-01 all rejects on first failure before outstanding member", ag6AllFirstFailure["base"], ag6AllFirstFailure["all-waits"]];

ag6AllWaitPass[variant_] := ag6Resolve[variant, ag6DeclaredMembers, ag6SuccessCase][[1 ;; 3]] === {5, "passed", ""};
ag6Require["AG6-02 all passes only after every member passes", ag6AllWaitPass["all"], ag6AllWaitPass["any"]];

ag6AllFailureSnapshot[variant_] := ag6Resolve["all", ag6DeclaredMembers, ag6FailureCase, variant][[5]] ===
  {{"first", ag6WorkerFail[[5]]}, {"local", ag6LocalPass[[5]]}};
ag6Require["delegated: AG6-03 failed all freezes only admitted output in declared order", ag6AllFailureSnapshot["base"], ag6AllFailureSnapshot["late-outputs"]];

ag6AnyWinner[variant_] := ag6Resolve["any", ag6Two, {ag6WorkerFail, ag6MinerPass}, variant] ===
  {5, "passed", "second", {}, {{"second", ag6MinerPass[[5]]}}};


ag6AnyPending[variant_] := ag6Resolve["any", ag6Two, {ag6WorkerFail}, variant] === {};


ag6AnyAggregate[variant_] := ag6Resolve["any", ag6DeclaredMembers, ag6AggregateCase, variant][[1 ;; 4]] ===
  {5, "failed", "", {{"first", 7, "compile"}, {"second", 3, "test"}, {"local", 9, "lint"}}};


ag6AnyNoWinner[variant_] := ag6Resolve["any", ag6DeclaredMembers, ag6AggregateCase, variant][[5]] === {};


ag6RaceFailure[variant_] := ag6Resolve[variant, ag6Two, {ag6MinerPass, ag6WorkerFail}][[1 ;; 4]] ===
  {2, "failed", "first", {{"first", 7, "compile"}}};


ag6RaceSuccess[variant_] := ag6Resolve["race", ag6Two, {ag6MinerFail, ag6WorkerPass}, variant] ===
  {2, "passed", "first", {}, {{"first", ag6WorkerPass[[5]]}}};


ag6Tied = {ag6At[ag6MinerPass, 2], ag6WorkerFail};
ag6TieRace[variant_] := ag6Resolve["race", ag6Two, ag6Tied, variant][[1 ;; 3]] === {2, "failed", "first"};

ag6TieAny[mode_] := ag6Resolve[mode, ag6Two, ag6Tied][[1 ;; 3]] === {2, "passed", "second"};


ag6TieSuccesses = {ag6At[ag6MinerPass, 2], ag6WorkerPass};
ag6AnySuccessTie[variant_] := ag6Resolve["any", ag6Two, ag6TieSuccesses, variant][[1 ;; 3]] === {2, "passed", "first"};


ag6Unproven = ag6WithProof[ag6WorkerFail, False];
ag6ProofGuard[variant_] := ag6Resolve["race", ag6Two, {ag6Unproven, ag6MinerPass}, variant] ===
  {2, "failed", "first", {{"first", 7, "compile"}}, {}};


ag6Timeline = {
  {1, "first", "process-end", ag6At[ag6WorkerPass, 1]},
  {2, "second", "process-end", ag6At[ag6MinerFail, 2]},
  {3, "second", "verified", ag6At[ag6MinerFail, 3]},
  {4, "first", "unverified", ag6At[ag6WorkerPass, 4]},
  {6, "first", "verified", ag6At[ag6WorkerPass, 6]},
  {7, "first", "member-drained", {}},
  {8, "first", "own-finality", {}},
  {8, "second", "member-drained", {}},
  {9, "second", "own-finality", {}}
};
ag6DelayedReportRace[variant_] := ag6Resolve["race", ag6Two, ag6ReportsThrough[ag6Timeline, 6, variant]][[1 ;; 3]] ===
  {3, "failed", "second"};

ag6NoRawAdvance[variant_] := ag6Resolve["race", ag6Two, ag6ReportsThrough[ag6Timeline, 2, variant]] === {};


ag6RaceAt3 = ag6Resolve["race", ag6Two, ag6ReportsThrough[ag6Timeline, 3]];
(* This neutral trace is projected independently onto worker and miner
   lifecycles. It is not a placement permitting both together. *)
ag6NaturalDrain = {
  {2, "first", "process-end", ag6WorkerPass},
  {2, "first", "verified", ag6WorkerPass},
  {5, "second", "process-end", ag6MinerFail},
  {5, "second", "verified", ag6MinerFail},
  {7, "first", "member-drained", {}},
  {7, "first", "own-finality", {}},
  {8, "second", "member-drained", {}},
  {9, "second", "own-finality", {}}
};
ag6RacePassed = ag6Resolve["race", ag6Two, ag6ReportsThrough[ag6NaturalDrain, 2]];
ag6NoCancel[variant_] := ag6PhysicalState["second", ag6NaturalDrain, 2, ag6RacePassed, variant] === {"running", "charged", 0};
ag6Require["AG6-16 group resolution does not cancel a running miner", ag6NoCancel["base"], ag6NoCancel["settlement-cancels"]];
ag6WorkerCharged[variant_] := ag6PhysicalState["first", ag6NaturalDrain, 2, ag6RacePassed, variant] === {"ended", "charged", 0};
ag6Require["AG6-17 worker process end does not release worker charge", ag6WorkerCharged["base"], ag6WorkerCharged["exit-releases-charge"]];
ag6OwnFinality[variant_] := And[
  ag6PhysicalState["first", ag6NaturalDrain, 7, ag6RacePassed, variant] === {"ended", "released", 0},
  ag6PhysicalState["second", ag6NaturalDrain, 7, ag6RacePassed, variant] === {"ended", "charged", 0},
  ag6PhysicalState["second", ag6NaturalDrain, 9, ag6RacePassed, variant] === {"ended", "released", 0}
];
ag6Require["AG6-18 worker and miner release at their own finality", ag6OwnFinality["base"], ag6OwnFinality["group-releases-charge"]];

ag6ExitDrains[variant_] := And[
  ag6ProcessExit[ag6RacePassed, ag6Two, ag6NaturalDrain, 2, variant] === {"draining", {}},
  ag6ProcessExit[ag6RacePassed, ag6Two, ag6NaturalDrain, 5, variant] === {"draining", {}},
  ag6ProcessExit[ag6RacePassed, ag6Two, ag6NaturalDrain, 9, variant] === {"exited", 0},
  ag6ProcessExit[ag6RaceAt3, ag6Two, ag6Timeline, 9, variant] === {"exited", 1}
];
ag6Require["AG6-19 invocation drain preserves settled status despite late failure", ag6ExitDrains["base"], ag6ExitDrains["exit-at-resolution"]];

ag6JournalCanSurviveExit[variant_] := And[
  ag6ProcessExit[ag6RacePassed, ag6Two, ag6NaturalDrain, 8, variant] === {"exited", 0},
  ag6PhysicalState["second", ag6NaturalDrain, 8, ag6RacePassed][[2]] === "charged"
];
ag6Require["AG6-25 miner job journal can outlive invocation without early release",
  ag6JournalCanSurviveExit["base"], ag6JournalCanSurviveExit["exit-requires-economic-finality"]];

ag6FailGate[variant_] := And[
  ag6Dependent[ag6AllFailure, "skip", True, variant] === {"skip", {}},
  ag6Dependent[ag6AllFailure, "continue", True, variant] === {"ready", ag6AllFailure[[5]]},
  ag6Dependent[ag6AllFailure, "ignore-order", True, variant] === {"independent", {}}
];
ag6Require["delegated: AG6-20 skip and continue consume the settled status and frozen exports", ag6FailGate["base"], ag6FailGate["skip-continues"]];
ag6SignedGate[variant_] := And[
  ag6Dependent[ag6RacePassed, "continue", False, variant] === {"waiting", {}},
  ag6Dependent[ag6RacePassed, "continue", True, variant] === {"ready", ag6RacePassed[[5]]},
  ag6PhysicalState["second", ag6NaturalDrain, 2, ag6RacePassed][[1]] === "running"
];
ag6Require["AG6-21 dependency gate can open before drain with settled authority", ag6SignedGate["base"], ag6SignedGate["unsigned-unlocks"]];

ag6WarningsStable[variant_] := And[
  ag6Warnings["race", ag6Two, {ag6WorkerPass, ag6MinerFail}, ag6RacePassed, variant] === {{"second", 3, "test"}},
  ag6Warnings["any", ag6Two, {ag6WorkerFail, ag6MinerPass}, ag6Resolve["any", ag6Two, {ag6WorkerFail, ag6MinerPass}], variant] === {{"first", 7, "compile"}},
  ag6Warnings["any", ag6DeclaredMembers, ag6AggregateCase, ag6AnyFailed, variant] === {}
];




ag6UseWidth[use_, width_, rule_] :=
  If[rule === "keep-ordered-calls" && MemberQ[{"exec","hook","login","syncLock","adoption"},use],
    Min[1,width], width];
ag6ReservedAdmission[rule_] := And[
  And @@ Table[ag6MemberAdmission[ag6Two, {}, 0, ag6UseWidth[use,2,rule], {}, rule] === ag6Two,
    {use, {"stage","run","exec","hook","login","syncLock","adoption"}}],
  ag6MemberAdmission[ag6Two, {}, 0, 1, {}, rule] === {"first"},
  ag6MemberAdmission[ag6Two, {"first"}, 1, 1, {}, rule] === {},
  ag6MemberAdmission[ag6Two, {"first"}, 0, 1, ag6RacePassed, rule] === {"second"},
  ag6MemberAdmission[ag6Two, ag6Two, 0, 2, ag6RacePassed, rule] === {}
];
ag6Require["AG6-24 member admission follows reserved width and keeps queued members alive",
  ag6ReservedAdmission["base"], ag6ReservedAdmission["serial"] ||
    ag6ReservedAdmission["suppress"] || ag6ReservedAdmission["keep-ordered-calls"]];

(* Existing file admission is a separate guard on a frozen logical snapshot. *)
ag6FileInstall[group_, variant_ : "base"] := Module[{files, perPath, conflict},
  files = Select[Flatten[Map[Last, group[[5]]], 1], StringMatchQ[#[[1]], "file:" ~~ __] &];
  perPath = GatherBy[files, First];
  conflict = AnyTrue[perPath, Length[DeleteDuplicates[Map[Last, #]]] > 1 &];
  If[conflict && variant =!= "last-file-wins", {"io-integrity", {}}, {"installed", Map[Last, perPath]}]
];
ag6FilesA = ag6WithOutputs[ag6WorkerPass, {{"file:out/result", "proof-A"}}];
ag6FilesB = ag6WithOutputs[ag6MinerPass, {{"file:out/result", "proof-B"}}];
ag6Publish[group_, variant_ : "base"] := Module[{files},
  files = ag6FileInstall[group, variant];
  If[files[[1]] === "io-integrity", {"withheld", "io-integrity", {}}, {"published", group[[2]], files[[2]]}]
];
ag6ConflictFails[variant_] := ag6Publish[
  ag6Resolve["all", ag6Two, {ag6FilesB, ag6FilesA}], variant] === {"withheld", "io-integrity", {}};
ag6Require["delegated: AG6-26 selected sets with conflicting bytes fail before file visibility",
  ag6ConflictFails["base"], ag6ConflictFails["last-file-wins"]];
ag6LateConflictHidden[variant_] := ag6FileInstall[
  ag6Resolve["race", ag6Two, {ag6FilesB, ag6FilesA}, variant]] === {"installed", {{"file:out/result", "proof-A"}}};
ag6Require["delegated: AG6-27 late nonselected file cannot interfere with frozen file admission",
  ag6LateConflictHidden["base"], ag6LateConflictHidden["late-outputs"]];

(* AG6 rulings at 13:40, 14:05, and 14:30. This block precedes the retained footer. *)

ag6ReadSetting[pairs_, key_] := Module[{row, value = ""},
  Do[row = pairs[[i]]; If[row[[1]] === key, value = row[[2]]; Break[]], {i, Length[pairs]}];
  If[value === Null, "", value]
];
ag6Rule[form_, declarations_, caller_, invocation_, variant_ : "base"] := Module[
  {authored, override, key = If[variant === "renamed-settle", "mode", "settle"]},
  If[form =!= "group" && variant =!= "override-ordinary-script", Return["ordinary"]];
  authored = If[variant === "keep-null-settle" && MemberQ[Last[declarations], {key, Null}],
    Null, ag6ReadSetting[Last[declarations], key]];
  override = ag6ReadSetting[invocation, "--" <> key];
  Which[
    MemberQ[{"run", "exec"}, caller] && override =!= "" && variant =!= "config-wins", override,
    authored =!= "", authored,
    True, "all"
  ]
];
ag6FinalFlag[variant_] := And[
  ag6Rule["group", {{{"settle", "any"}}}, "run", {{"--settle", "race"}}, variant] === "race",
  ag6Rule["group", {{{"settle", "race"}}}, "exec", {{"--settle", "all"}}, variant] === "all",
  ag6Rule["group", {{{"settle", "race"}}, {}}, "run", {}, variant] === "all",
  ag6Rule["group", {{{"settle", "race"}}, {{"settle", Null}}}, "run", {}, variant] === "all",
  ag6Rule["group", {{{"settle", Null}}}, "run", {{"--settle", "any"}}, variant] === "any",
  ag6Rule["group", {{{"settle", Null}}}, "exec", {{"--settle", "race"}}, variant] === "race"
];



(* Existing order is an input. An otherwise ready successor enters that order at
   logical resolution. Each admitted member remains live work until dispatched. *)
ag6OneSlot[declared_, ordinaryOrder_, candidateOutcomes_, variant_ : "base"] := Module[
  {trace = {}, reports = {}, resolved = {}, ready, chosen, row},
  Do[
    ready = {};
    Do[
      If[!MemberQ[trace, candidate] &&
          (MemberQ[declared, candidate] && (resolved === {} || variant =!= "drop-unstarted") ||
           candidate === "successor" && resolved =!= {} &&
             (variant =!= "successor-waits-drain" || Length[reports] === Length[declared])),
        AppendTo[ready, candidate]
      ],
      {candidate, ordinaryOrder}
    ];
    If[ready === {}, Break[]];
    chosen = First[ready];
    If[variant === "successor-priority" && MemberQ[ready, "successor"], chosen = "successor"];
    If[variant === "member-priority" && AnyTrue[ready, MemberQ[declared, #] &],
      chosen = First[Select[ready, MemberQ[declared, #] &]]
    ];
    AppendTo[trace, chosen];
    If[MemberQ[declared, chosen],
      row = First[Select[candidateOutcomes, #[[2]] === chosen &]];
      AppendTo[reports, ag6At[row, tick]];
      If[resolved === {}, resolved = ag6Resolve["race", declared, reports]]
    ],
    {tick, Length[ordinaryOrder]}
  ];
  {trace, resolved}
];
ag6OneSlotOutcomes = {ag6WorkerPass, ag6MinerFail};
ag6OneSlotQueue[variant_] := And[
  ag6OneSlot[ag6Two, {"first", "second", "successor", "unselected"}, ag6OneSlotOutcomes, variant][[1]] ===
    {"first", "second", "successor"},
  ag6OneSlot[ag6Two, {"first", "successor", "second"}, ag6OneSlotOutcomes, variant][[1]] ===
    {"first", "successor", "second"}
];
ag6Require["AG6-R03 one slot retains every selected member after early resolution",
  ag6OneSlotQueue["base"], ag6OneSlotQueue["drop-unstarted"]];
ag6Require["AG6-R04 one slot gives no priority to an eligible successor",
  ag6OneSlotQueue["base"], ag6OneSlotQueue["successor-priority"]];
ag6Require["AG6-R05 one slot gives no priority to a member over an eligible successor",
  ag6OneSlotQueue["base"], ag6OneSlotQueue["member-priority"]];
ag6Require["AG6-R06 successor readiness does not wait for selected queue drain",
  ag6OneSlotQueue["base"], ag6OneSlotQueue["successor-waits-drain"]];

ag6RulingAll[variant_] := Module[{earlier, tied, outcome, expected},
  earlier = ag6At[ag6LocalPass, 1];
  tied = {ag6At[ag6MinerPass, 2], ag6WorkerFail, earlier};
  outcome = ag6Resolve["all", ag6DeclaredMembers, tied, variant];
  expected = {{"first", ag6WorkerFail[[5]]}, {"local", earlier[[5]]}};
  outcome[[1 ;; 3]] === {2, "failed", "first"} &&
    ag6Dependent[outcome, "continue", True][[2]] === expected
];
ag6Require["delegated: AG6-R07 failed all admits earlier batch and deciding partial but excludes later tied member",
  ag6RulingAll["base"], ag6RulingAll["reverse-tie"]];


(* The durable record freezes the accepted batch, selected attempt and snapshot.
   The restart input supplies a competing decision in the negative control. *)
ag6DecisionRecord[run_, attempt_, group_] := {run, attempt, group};
ag6ResumeDecision[record_, recomputed_, variant_: "base"] :=
  If[variant === "recompute-after-restart", recomputed, record];
ag6Retained = ag6DecisionRecord["run-42", "second-attempt-1", ag6RaceAt3];
ag6Alternate = ag6DecisionRecord["run-42", "first-attempt-2", ag6RacePassed];
ag6Require["AG6-R09 restart reuses the recorded verified coordinator decision",
  ag6ResumeDecision[ag6Retained, ag6Alternate] === ag6Retained &&
    ag6Retained[[3]][[1 ;; 3]] === {3, "failed", "second"},
  ag6ResumeDecision[ag6Retained, ag6Alternate, "recompute-after-restart"] === ag6Retained];

(* All writes use their assigned destination from the first byte. The consumer
   copy is a distinct immutable value which is installed once by the group. *)
ag6LatestWrite[writes_, destination_] := Module[{value = "", row},
  Do[row = writes[[i]]; If[row[[1]] === destination, value = row[[2]]], {i, Length[writes]}];
  value
];
ag6Destination[member_, variant_] := If[variant === "shared-before-merge", "public", "private:" <> member];
ag6FileTrace[events_, winner_, variant_: "base"] := Module[
  {writes = {}, reads = {}, phase, member, value, published = False},
  Do[
    phase = event[[1]];
    member = event[[2]];
    value = event[[3]];
    Switch[phase,
      "write", AppendTo[writes, {ag6Destination[member, variant], value}],
      "publish", If[!published && member === winner,
        AppendTo[writes, {"public", ag6LatestWrite[writes, ag6Destination[member, variant]]}];
        published = True
      ],
      "read", AppendTo[reads, ag6LatestWrite[writes, "public"]]
    ],
    {event, events}
  ];
  {reads, ag6LatestWrite[writes, ag6Destination["second", variant]]}
];
ag6IsolatedEvents = {
  {"write", "first", "winning-bytes"},
  {"write", "second", "second-early"},
  {"read", "consumer", ""},
  {"publish", "first", ""},
  {"read", "consumer", ""},
  {"write", "second", "second-late"},
  {"publish", "second", ""},
  {"read", "consumer", ""}
};
ag6IsolatedDestination[variant_] := ag6FileTrace[ag6IsolatedEvents, ag6RacePassed[[3]], variant] ===
  {{"", "winning-bytes", "winning-bytes"}, "second-late"};
ag6Require["delegated: AG6-R10 isolate every member before first write and keep late bytes private",
  ag6IsolatedDestination["base"], ag6IsolatedDestination["shared-before-merge"]];

(* The outcomes below are already-classified independent ordinary settlement
   evidence. They express no new adjudication or spend rule for failed jobs. *)
ag6MinedJobs[selected_, perTask_, variant_ : "base"] := Module[{jobs = {}},
  If[variant === "group-job", Return[{{"job:group", "group", "ordinary-offer", perTask}}]];
  Do[AppendTo[jobs, {"job:" <> member, member, "ordinary-offer", perTask}], {member, selected}];
  jobs
];
ag6MineSettlements[jobs_, ordinaryEvidence_, group_, variant_ : "base"] := Module[{settled = {}, row},
  Do[
    row = Select[ordinaryEvidence, #[[1]] === job[[1]] &];
    If[row =!= {} &&
        (variant =!= "group-status-withholds-pay" || group[[2]] === "passed") &&
        row[[1]][[2]] === "rewarded",
      AppendTo[settled, {job[[1]], job[[4]]}]
    ],
    {job, jobs}
  ];
  settled
];
ag6MineJobs[variant_] := ag6MinedJobs[ag6Two, 11, variant] ===
  {{"job:first", "first", "ordinary-offer", 11}, {"job:second", "second", "ordinary-offer", 11}};
ag6Require["AG6-R11 two mined members use separate ordinary jobs at perTask each",
  ag6MineJobs["base"], ag6MineJobs["group-job"]];
ag6TwoJobs = ag6MinedJobs[ag6Two, 11];
ag6Rewards[variant_] := And[
  ag6MineSettlements[ag6TwoJobs, {{"job:first", "rewarded"}, {"job:second", "rewarded"}},
    ag6Resolve["all", ag6Two, {ag6WorkerPass, ag6MinerPass}], variant] === {{"job:first", 11}, {"job:second", 11}},
  ag6MineSettlements[ag6TwoJobs, {{"job:first", "ordinary-failure"}, {"job:second", "rewarded"}},
    ag6Resolve["all", ag6Two, {ag6WorkerFail, ag6MinerPass}], variant] === {{"job:second", 11}}
];
ag6Require["AG6-R12 member failure leaves another mined member's ordinary reward intact",
  ag6Rewards["base"], ag6Rewards["group-status-withholds-pay"]];
requireTrue["AG6-01 all rejects on first failure before outstanding member", MemberQ[ag6AssemblyResults, {"AG6-01 all rejects on first failure before outstanding member", True}]];
requireTrue["AG6-02 all passes only after every member passes", MemberQ[ag6AssemblyResults, {"AG6-02 all passes only after every member passes", True}]];
requireTrue["delegated: AG6-03 failed all freezes only admitted output in declared order", MemberQ[ag6AssemblyResults, {"delegated: AG6-03 failed all freezes only admitted output in declared order", True}]];
requireTrue["AG6-16 group resolution does not cancel a running miner", MemberQ[ag6AssemblyResults, {"AG6-16 group resolution does not cancel a running miner", True}]];
requireTrue["AG6-17 worker process end does not release worker charge", MemberQ[ag6AssemblyResults, {"AG6-17 worker process end does not release worker charge", True}]];
requireTrue["AG6-18 worker and miner release at their own finality", MemberQ[ag6AssemblyResults, {"AG6-18 worker and miner release at their own finality", True}]];
requireTrue["AG6-19 invocation drain preserves settled status despite late failure", MemberQ[ag6AssemblyResults, {"AG6-19 invocation drain preserves settled status despite late failure", True}]];
requireTrue["AG6-25 miner job journal can outlive invocation without early release", MemberQ[ag6AssemblyResults, {"AG6-25 miner job journal can outlive invocation without early release", True}]];
requireTrue["delegated: AG6-20 skip and continue consume the settled status and frozen exports", MemberQ[ag6AssemblyResults, {"delegated: AG6-20 skip and continue consume the settled status and frozen exports", True}]];
requireTrue["AG6-21 dependency gate can open before drain with settled authority", MemberQ[ag6AssemblyResults, {"AG6-21 dependency gate can open before drain with settled authority", True}]];
requireTrue["AG6-24 member admission follows reserved width and keeps queued members alive", MemberQ[ag6AssemblyResults, {"AG6-24 member admission follows reserved width and keeps queued members alive", True}]];
requireTrue["delegated: AG6-26 selected sets with conflicting bytes fail before file visibility", MemberQ[ag6AssemblyResults, {"delegated: AG6-26 selected sets with conflicting bytes fail before file visibility", True}]];
requireTrue["delegated: AG6-27 late nonselected file cannot interfere with frozen file admission", MemberQ[ag6AssemblyResults, {"delegated: AG6-27 late nonselected file cannot interfere with frozen file admission", True}]];
requireTrue["AG6-R03 one slot retains every selected member after early resolution", MemberQ[ag6AssemblyResults, {"AG6-R03 one slot retains every selected member after early resolution", True}]];
requireTrue["AG6-R04 one slot gives no priority to an eligible successor", MemberQ[ag6AssemblyResults, {"AG6-R04 one slot gives no priority to an eligible successor", True}]];
requireTrue["AG6-R05 one slot gives no priority to a member over an eligible successor", MemberQ[ag6AssemblyResults, {"AG6-R05 one slot gives no priority to a member over an eligible successor", True}]];
requireTrue["AG6-R06 successor readiness does not wait for selected queue drain", MemberQ[ag6AssemblyResults, {"AG6-R06 successor readiness does not wait for selected queue drain", True}]];
requireTrue["delegated: AG6-R07 failed all admits earlier batch and deciding partial but excludes later tied member", MemberQ[ag6AssemblyResults, {"delegated: AG6-R07 failed all admits earlier batch and deciding partial but excludes later tied member", True}]];
requireTrue["AG6-R09 restart reuses the recorded verified coordinator decision", MemberQ[ag6AssemblyResults, {"AG6-R09 restart reuses the recorded verified coordinator decision", True}]];
requireTrue["delegated: AG6-R10 isolate every member before first write and keep late bytes private", MemberQ[ag6AssemblyResults, {"delegated: AG6-R10 isolate every member before first write and keep late bytes private", True}]];
requireTrue["AG6-R11 two mined members use separate ordinary jobs at perTask each", MemberQ[ag6AssemblyResults, {"AG6-R11 two mined members use separate ordinary jobs at perTask each", True}]];
requireTrue["AG6-R12 member failure leaves another mined member's ordinary reward intact", MemberQ[ag6AssemblyResults, {"AG6-R12 member failure leaves another mined member's ordinary reward intact", True}]];

ah4TypedFault=0;
ah4TypedConsume[relation_,kind_,signed_,finished_,ok_,policy_,sameRoots_,f_] := Which[
 !relation || (kind==="build" && f!=1) || (kind=!="typed" && kind=!="build"),"none",
 !signed && f!=2,"none", !finished,"none",
 !ok && (policy=!="continue" || f===3),"none",
 !sameRoots && f!=4,"E227", True,"installed-in-consumer"];
ah4TypedAdmit[accepted_,args___] := If[accepted || ah4TypedFault===3,ah4TypedConsume[args],"none"];
requireTrue["T01 typed-only with provider relation",ah4TypedAdmit[True,True,"build",True,True,True,"continue",True,ah4TypedFault]==="none"&&ah4TypedAdmit[True,False,"typed",True,True,True,"continue",True,ah4TypedFault]==="none"&&ah4TypedAdmit[True,True,"scalar",True,True,True,"continue",True,ah4TypedFault]==="none"];
requireTrue["T02 signed and finished",ah4TypedAdmit[True,True,"typed",False,True,True,"continue",True,ah4TypedFault]==="none"&&ah4TypedAdmit[True,True,"typed",True,False,True,"continue",True,ah4TypedFault]==="none"&&ah4TypedAdmit[True,True,"typed",True,True,True,"continue",True,ah4TypedFault]==="installed-in-consumer"];
requireTrue["T03 failed admitted partial",ah4TypedAdmit[True,True,"typed",True,True,False,"continue",True,ah4TypedFault]==="installed-in-consumer"&&ah4TypedAdmit[True,True,"typed",True,True,False,"skip",True,ah4TypedFault]==="none"&&ah4TypedAdmit[False,True,"typed",True,True,False,"continue",True,0]==="none"&&ah4TypedAdmit[False,True,"typed",True,True,True,"continue",True,0]==="none"&&ah4TypedAdmit[True,True,"typed",True,True,False,"skip",True,ah4TypedFault]==="none"&&ah4TypedAdmit[True,True,"typed",False,True,False,"continue",True,ah4TypedFault]==="none"];
requireTrue["T04 released equal-root installer",ah4TypedAdmit[True,True,"typed",True,True,True,"continue",False,ah4TypedFault]==="E227"&&ah4TypedAdmit[True,True,"typed",True,True,False,"continue",False,ah4TypedFault]==="E227"&&ah4TypedAdmit[True,True,"typed",True,True,True,"continue",True,ah4TypedFault]==="installed-in-consumer"];
requireTrue["T05 malformed policy label",ah4TypedAdmit[True,True,"typed",True,True,False,"abort",True,ah4TypedFault]==="none"];

ah4MineGet[rows_, key_, fallback_] := Module[{v = fallback, i},
  Do[If[ToLowerCase[rows[[i, 1]]] === ToLowerCase[key], v = rows[[i, 2]]], {i, Length[rows]}]; v];
ah4MineRules = {{"checks", {12, 3}}, {"unit", {20, 1}}, {"integration", {9, 1}}};
ah4MineResolve[selected_] := ah4MineGet[ah4MineRules, selected, {6, 1}];
ah4MineJobs[selected_, members_] := Module[{policy = ah4MineResolve[selected], reward, shards},
  reward = policy[[1]]; shards = policy[[2]];
  If[Mod[reward, shards] != 0, "indivisible",
    Flatten[Map[Function[name, Table[{name, i, Quotient[reward, shards]}, {i, shards}]], members], 1]]];
ah4MineBudget[jobRows_, gas_, cap_, gasCap_] := Total[jobRows[[All, 3]]] <= cap && Total[gas] <= gasCap;
ah4MineGroupjobs = ah4MineJobs["CHECKS", {"unit", "integration"}];

ah4MineRules = Append[ah4MineRules, {"uneven", {7, 3}}];
requireTrue["S4-selected-name-shards", ah4MineGroupjobs === {{"unit",1,4},{"unit",2,4},{"unit",3,4},{"integration",1,4},{"integration",2,4},{"integration",3,4}}];
requireTrue["S4-direct-member-policy", ah4MineJobs["unit", {"unit"}] === {{"unit", 1, 20}}];
requireTrue["S4-project-default", ah4MineJobs["absent", {"unit", "integration"}] === {{"unit", 1, 6}, {"integration", 1, 6}}];
requireTrue["S4-ah4MineBudget-shared", ah4MineBudget[ah4MineGroupjobs, {1,1,1,1,1,1}, 24, 6] && !ah4MineBudget[ah4MineGroupjobs, {1,1,1,1,1,1}, 23, 6] && !ah4MineBudget[ah4MineGroupjobs, {1,1,1,1,1,1}, 24, 5]];
requireTrue["S4-indivisible", ah4MineJobs["uneven", {"unit", "integration"}] === "indivisible"];

(* AH18: filesystem events for a local group. Terminal result and visible
   writes are different observations. This model does not merge exports. *)
ah18LocalEvents = {
  {"start","a"}, {"write","a","lock","first"}, {"write","a","prepared","initial"}, {"observe","before-settlement"}, {"settle","failed"},
  {"end","a"}, {"start","b"}, {"write","b","lock","late"},
  {"write","b","upload","verified"}, {"observe","consumer"},
  {"end","b"}, {"trigger","again"}
};
ah18ReverseEnds = ReplacePart[ah18LocalEvents, {
  6 -> {"trigger","while-running"}, 11 -> {"end","b"}, 12 -> {"end","a"}
}];
ah18Write[files_, row_] := Append[Select[files, First[#] =!= First[row] &], row];
ah18SharedStage[stage_, events_, verify_, fault_] := Module[
  {selected={"a","b"}, started={}, ended={}, files={}, status="", observed={}, reads={}, bookkeeping={}, adopted=False,
   guarded, event, kind, i},
  guarded=MemberQ[{"sign","version","propagate","syncLock","publish"},stage] && fault =!= "early-bookkeeping";
  Do[
    event=events[[i]]; kind=First[event];
    Switch[kind,
      "start", If[status===""||fault=!="skip-late",AppendTo[started,event[[2]]]; AppendTo[reads,If[fault==="hide-predecessor",{},files]]],
      "write", If[MemberQ[started,event[[2]]] && (fault =!= "private-writes" && (status===""||fault=!="freeze-files")),
        files=ah18Write[files,Drop[event,2]]],
      "settle", If[status==="",status=event[[2]]],
      "end", If[MemberQ[started,event[[2]]],AppendTo[ended,event[[2]]]],
      "observe", AppendTo[observed,files]];
    If[status=!="" && (bookkeeping==={}||fault==="repeat-bookkeeping") &&
       MemberQ[{"settle","end","trigger"},kind] && (!guarded || Sort[ended]===Sort[selected]),
      AppendTo[bookkeeping,i];
      adopted=(stage==="publish" && verify && MemberQ[files,{"upload","verified"}])],
    {i,Length[events]}];
  {status,bookkeeping,files,observed,started,adopted,reads}
];
ah18BeforeFiles={{"lock","first"},{"prepared","initial"}};
ah18FinalFiles={{"prepared","initial"},{"lock","late"},{"upload","verified"}};
ah18GuardedSnapshot[stage_,events_,clock_,fault_] := ah18SharedStage[stage,events,True,fault] ===
  {"failed",{clock},ah18FinalFiles,{ah18BeforeFiles,ah18FinalFiles},{"a","b"},stage==="publish",{{},ah18BeforeFiles}};
ah18LocalAsyncCheck[fault_] := ah18SharedStage["test",ah18LocalEvents,False,fault] ===
  {"failed",{5},ah18FinalFiles,{ah18BeforeFiles,ah18FinalFiles},{"a","b"},False,{{},ah18BeforeFiles}};
requireTrue["AH18 late writes are visible to the successor despite fixed group failure",
  ah18LocalAsyncCheck["base"] && !ah18LocalAsyncCheck["freeze-files"] && !ah18LocalAsyncCheck["skip-late"] && !ah18LocalAsyncCheck["private-writes"]];
requireTrue["AH18 preparation snapshots contain every live edit after drain in both end orders",
  And @@ Map[ah18GuardedSnapshot[#,ah18LocalEvents,11,"base"] &&
    ah18GuardedSnapshot[#,ah18ReverseEnds,12,"base"] &, {"sign","version","propagate"}] &&
  ah18GuardedSnapshot["syncLock",ah18LocalEvents,11,"base"] &&
  !ah18GuardedSnapshot["sign",ah18LocalEvents,11,"early-bookkeeping"] &&
  !ah18GuardedSnapshot["version",ah18LocalEvents,11,"freeze-files"]];
requireTrue["AH18 publish adopts a verified late upload after drain exactly once",
  ah18GuardedSnapshot["publish",ah18LocalEvents,11,"base"] &&
  ah18GuardedSnapshot["publish",ah18ReverseEnds,12,"base"] &&
  !ah18SharedStage["publish",ah18LocalEvents,False,"base"][[6]] &&
  !ah18GuardedSnapshot["publish",ah18LocalEvents,11,"repeat-bookkeeping"] &&
  !ah18GuardedSnapshot["publish",ah18LocalEvents,11,"early-bookkeeping"]];

requireTrue["AH18 a one-slot member can see previous member edits when it starts",
  ah18SharedStage["syncLock",ah18LocalEvents,False,"base"][[7]] === {{},ah18BeforeFiles} &&
  ah18SharedStage["syncLock",ah18LocalEvents,False,"hide-predecessor"][[7]] =!= {{},ah18BeforeFiles}];
ah18ConcurrentEvents = Join[{{"start","a"},{"start","b"}}, Delete[ah18LocalEvents,{{1},{7}}]];
requireTrue["R10 concurrent members share files without an earlier-write guarantee at start",
  ah18SharedStage["syncLock",ah18ConcurrentEvents,False,"base"][[7]] === {{},{}} &&
  ah18SharedStage["syncLock",ah18ConcurrentEvents,False,"base"][[3]] === ah18FinalFiles &&
  ah18SharedStage["syncLock",ah18ConcurrentEvents,False,"private-writes"][[3]] =!= ah18FinalFiles];

(* Task counts distinguish a stage's entire frame from a run sweep. The
   miner's existing stage return format is deliberately outside this model. *)
r10StageSpans = {{"before",{"setup","probe"},"race"},
  {"command",{"unit","lint"},"all"},{"after",{"package","report"},"any"}};
r10Tasks[placement_, use_, work_, variant_] := Which[
  use === "stage" && variant === "omit-hooks", {{placement, "stage", {work[[2]]}}},
  use === "stage" && variant =!= "split-stage", {{placement, "stage", work}},
  use === "run" && variant === "join-run", {{placement, "run", work}},
  True, ({placement, use, {#}} & /@ work)];
r10TaskBoundary[variant_] := And @@ Table[
  r10Tasks[placement, "stage", r10StageSpans, variant] === {{placement, "stage", r10StageSpans}} &&
  r10Tasks[placement, "run", {"unit", "lint"}, variant] ===
    {{placement, "run", {"unit"}}, {placement, "run", {"lint"}}},
  {placement, {"first-node", "worker", "miner"}}];
requireTrue["R10 stage command and hook spans stay within one task while run has one task per member",
  r10TaskBoundary["base"] && !r10TaskBoundary["split-stage"] && !r10TaskBoundary["omit-hooks"] &&
    !r10TaskBoundary["join-run"]];

(* Settlement, task return, and writer drain use distinct observations.
   Eligibility below assumes every other prerequisite is already satisfied. *)
r10Boundary[settled_, ended_, total_, taskReturned_, variant_] := {
  settled && (variant =!= "inside-waits-drain" || ended === total),
  taskReturned || (variant === "graph-at-settlement" && settled),
  ended === total || (variant === "guard-at-settlement" && settled)};
r10StageBoundaries[variant_] :=
  r10Boundary[False,0,2,False,variant] === {False,False,False} &&
  r10Boundary[True,1,2,False,variant] === {True,False,False} &&
  r10Boundary[True,2,2,False,variant] === {True,False,True} &&
  r10Boundary[True,2,2,True,variant] === {True,True,True};
requireTrue["R10 settlement releases inside work and graph successors still wait for task return",
  r10StageBoundaries["base"] && !r10StageBoundaries["inside-waits-drain"] &&
  !r10StageBoundaries["graph-at-settlement"] && !r10StageBoundaries["guard-at-settlement"]];

ag6AssemblyResults = {};
ag6Require["AG6-04 any first success admits only deciding output", ag6AnyWinner["base"], ag6AnyWinner["any-merges-losers"]];
ag6Require["AG6-05 any cannot fail while a member outcome is absent", ag6AnyPending["base"], ag6AnyPending["absence-is-failure"]];
ag6Require["AG6-06 exhausted any aggregates reasons in declaration order", ag6AnyAggregate["base"], ag6AnyAggregate["aggregate-completion-order"]];
ag6Require["delegated: AG6-07 exhausted any has no winning output", ag6AnyNoWinner["base"], ag6AnyNoWinner["aggregate-last-wins"]];
ag6Require["AG6-08 race takes first failure even with a later success", ag6RaceFailure["race"], ag6RaceFailure["any"]];
ag6Require["AG6-09 race takes first success and freezes its output", ag6RaceSuccess["base"], ag6RaceSuccess["late-outputs"]];
ag6Require["AG6-10 race ties follow declaration rather than transport order", ag6TieRace["base"], ag6TieRace["reverse-tie"]];
ag6Require["AG6-11 any ties still require success", ag6TieAny["any"], ag6TieAny["race"]];
ag6Require["AG6-12 any co-batch successes use declaration order", ag6AnySuccessTie["base"], ag6AnySuccessTie["reverse-tie"]];
ag6Require["delegated: AG6-13 private output without proof cannot be admitted", ag6ProofGuard["base"], ag6ProofGuard["unproven-outputs"]];
ag6Require["AG6-14 first process exit and first verified report can disagree", ag6DelayedReportRace["base"], ag6DelayedReportRace["exit-is-verdict"]];
ag6Require["AG6-15 process ends without verified report do not resolve", ag6NoRawAdvance["base"], ag6NoRawAdvance["exit-is-verdict"]];
ag6Require["AG6-22 late failures warn while exhausted any reports its aggregate", ag6WarningsStable["base"], ag6WarningsStable["lose-warnings"]];
ag6Require["AG6-R01 settle is the key and both invocation flags override the group",
  ag6FinalFlag["base"], ag6FinalFlag["renamed-settle"] || ag6FinalFlag["keep-null-settle"]];
ag6Require["AG6-R02 ordinary scripts ignore the invocation override",
  ag6Rule["command", {{}}, "run", {{"--settle", "race"}}] === "ordinary",
  ag6Rule["command", {{}}, "run", {{"--settle", "race"}}, "override-ordinary-script"] === "ordinary"];
ag6Require["delegated: AG6-R08 exhausted any supplies aggregate and no file or scalar under continue",
  ag6Dependent[ag6Resolve["any", ag6DeclaredMembers, ag6AggregateCase], "continue", True] === {"ready", {}},
  ag6Dependent[ag6Resolve["any", ag6DeclaredMembers, ag6AggregateCase, "aggregate-last-wins"], "continue", True] ===
    {"ready", {}}];
requireTrue["AG6-04 any first success admits only deciding output", MemberQ[ag6AssemblyResults, {"AG6-04 any first success admits only deciding output", True}]];
requireTrue["AG6-05 any cannot fail while a member outcome is absent", MemberQ[ag6AssemblyResults, {"AG6-05 any cannot fail while a member outcome is absent", True}]];
requireTrue["AG6-06 exhausted any aggregates reasons in declaration order", MemberQ[ag6AssemblyResults, {"AG6-06 exhausted any aggregates reasons in declaration order", True}]];
requireTrue["delegated: AG6-07 exhausted any has no winning output", MemberQ[ag6AssemblyResults, {"delegated: AG6-07 exhausted any has no winning output", True}]];
requireTrue["AG6-08 race takes first failure even with a later success", MemberQ[ag6AssemblyResults, {"AG6-08 race takes first failure even with a later success", True}]];
requireTrue["AG6-09 race takes first success and freezes its output", MemberQ[ag6AssemblyResults, {"AG6-09 race takes first success and freezes its output", True}]];
requireTrue["AG6-10 race ties follow declaration rather than transport order", MemberQ[ag6AssemblyResults, {"AG6-10 race ties follow declaration rather than transport order", True}]];
requireTrue["AG6-11 any ties still require success", MemberQ[ag6AssemblyResults, {"AG6-11 any ties still require success", True}]];
requireTrue["AG6-12 any co-batch successes use declaration order", MemberQ[ag6AssemblyResults, {"AG6-12 any co-batch successes use declaration order", True}]];
requireTrue["delegated: AG6-13 private output without proof cannot be admitted", MemberQ[ag6AssemblyResults, {"delegated: AG6-13 private output without proof cannot be admitted", True}]];
requireTrue["AG6-14 first process exit and first verified report can disagree", MemberQ[ag6AssemblyResults, {"AG6-14 first process exit and first verified report can disagree", True}]];
requireTrue["AG6-15 process ends without verified report do not resolve", MemberQ[ag6AssemblyResults, {"AG6-15 process ends without verified report do not resolve", True}]];
requireTrue["AG6-22 late failures warn while exhausted any reports its aggregate", MemberQ[ag6AssemblyResults, {"AG6-22 late failures warn while exhausted any reports its aggregate", True}]];
requireTrue["AG6-R01 settle is the key and both invocation flags override the group", MemberQ[ag6AssemblyResults, {"AG6-R01 settle is the key and both invocation flags override the group", True}]];
requireTrue["AG6-R02 ordinary scripts ignore the invocation override", MemberQ[ag6AssemblyResults, {"AG6-R02 ordinary scripts ignore the invocation override", True}]];
requireTrue["delegated: AG6-R08 exhausted any supplies aggregate and no file or scalar under continue", MemberQ[ag6AssemblyResults, {"delegated: AG6-R08 exhausted any supplies aggregate and no file or scalar under continue", True}]];

Begin["AG12Math`"];
fault = 0;
slots = {"sign","version","propagate","build","test","login","publish","announce"};
hooks = {"beforeAll","beforeSign","postSign","beforeVersion","postVersion","beforePropagate","postPropagate","beforeBuild","postBuild","beforeTest","postTest","beforePublish","postPublish","beforeAnnounce","postAnnounce","onFail","onSkip"};
key[k_] := If[ToLowerCase[k] === "propagate","version",ToLowerCase[k]];
get[rows_, name_, default_] := Module[{v=default,i}, Do[If[ToLowerCase[rows[[i,1]]]===name,v=rows[[i,2]]],{i,Length[rows]}];v];
stageFields={"group","settle","label","before","after","parallel"};
state[k_,fields_]:={k,Map[get[fields,#,Null]&,stageFields]};
group={{"group",{"unit:one","integration"}},{"settle","race"}};
ordinary={{"script",{"x"}}};
read[k_,fields_,scope_,f_] /; Length[fields]>0 && StringQ[First[fields]] := read[k,{{"script",fields}},scope,f];
read[k_,fields_,scope_,f_] := Module[{n=ToLowerCase[k], members=get[fields,"group",Null], names, effective, mode},
 effective=If[f==="count-null-inline",fields,Select[fields,Last[#]=!=Null&]];
 names=ToLowerCase /@ (First /@ effective);
 mode=get[effective,"settle",Null];
 Which[MemberQ[{"tests","beforetests","posttests"},n],"renamed",
 n==="login" && (scope==="package" && (f!=2 || members===Null)),"package-login",
 members===Null, If[MemberQ[names,"settle"],"unknown-settle",{"ordinary",effective}],
 MemberQ[ToLowerCase /@ hooks,n] || MemberQ[{"synclock","record"},n] ||
 StringMatchQ[k,RegularExpression["^(before|post)[A-Z][A-Za-z]*$"]],"reserved",
 MemberQ[slots,n] && !(f===4 && n==="login"),
 Which[
 f==="login-before-script" && n==="login" && Complement[names,{"group","settle"}]=!={},"login-object",
 MemberQ[names,"script"] && f!=3,"script-or-group",
 n==="login" && Complement[names,{"group","settle"}]=!={},"login-object",
 mode=!=Null && !MemberQ[{"all","any","race"},mode],"invalid-settle",
 True,{"inline",If[n==="login","space-command","stage-object"],state[k,effective]}],
 True,{"named-stage-group",fields}]];
merge[base_,near_,f_] := If[near===Null || (f===2 && First[base]==="inline" && First[near]==="ordinary"),base,near];
present[k_,entry_,f_] := MemberQ[{"version","build"},key[k]] ||
 (If[f==="raw-login-presence",k,key[k]]=!="login" && If[f===1,False,MemberQ[{"inline","ordinary"},First[entry]]]);
alias[layer_,f_] := If[f!=8 && Length[DeleteDuplicates[key /@ layer]]!=Length[layer],"alias-conflict",key /@ layer];
graphTargets[k_,groups_,f_] := If[f===11,{k},get[groups,k,{key[k]}]];
flowCost[entry_, declarations_, active_, f_] := Module[{ordinary, expanded, groupInputs},
 ordinary=Join[get[entry,"before",{}],get[entry,"after",{}],get[entry,"parallel",{}]];
 expanded=Total[Map[Length[Select[Last[#],MemberQ[active,#]&]]&, Select[declarations,MemberQ[ordinary,First[#]]&]]];
 groupInputs=Total[Map[1+Length[Last[#]]&,declarations]];
 {If[f===7,Length[get[entry,"group",{}]],1],1+Length[get[entry,"group",{}]]+groupInputs,Length[ordinary]+expanded}
];
canonical[k_,entry_,format_,f_] := Module[{fields, allowed, out},
 fields=Table[{stageFields[[i]],entry[[3,2,i]]},{i,Length[stageFields]}]; allowed=If[key[k]==="login",{"group","settle"},{"group","settle","label","before","after","parallel"}];
 If[f===6,allowed=DeleteCases[allowed,"settle"]];
 out=Map[{#,get[fields,#,Null]}&,allowed];
 {format,If[f==="raw-inline-key",entry[[3,1]],ToLowerCase[entry[[3,1]]]],Select[out,Last[#]=!=Null&]}];
decode[record_,fmt_,scope_,f_] := If[record[[1]]===fmt,read[record[[2]],record[[3]],scope,f],"wrong-format"];
relayout[doc_,deps_,f_] := {First[doc],If[f===12,{},doc[[2]]],deps};
stageGroup[members_,active_,f_] := Module[{m = Select[key /@ members,MemberQ[active,#]&]},
 If[Length[DeleteDuplicates[key /@ members]]!=Length[members],"duplicate",
 If[f===9,{{},{}},{m,Subsets[m,{2}]}]]];
loginLookup[pub_,layer_,f_] := get[If[f===10,layer,Join[layer,pub]],"unit","missing"];
requireTrue["01-present-and-storage", And@@Map[(present[#,read[#,group,"space",fault],fault]&&read[#,group,"space",fault][[2]]==="stage-object")&,{"sign","test","publish","announce"}]];
requireTrue["02-login-merge-and-package", merge[read["login",group,"space",fault],read["login",{"x"},"space",fault],fault]=== {"ordinary",ordinary} && read["login",group,"package",fault]==="package-login" && read["login",Append[group,{"label","Login"}],"space",fault]==="login-object" && merge[read["login",{"x"},"space",fault],read["login",group,"space",fault],fault]===read["login",group,"space",fault] && And@@Map[read["login",Append[group,{#,{"test"}}],"space",fault]==="login-object"&,{"before","after","parallel"}]];
requireTrue["03-exclusive-forms", read["test",Join[group,ordinary],"space",fault]==="script-or-group" && read["test",Append[ordinary,{"settle","all"}],"space",fault]==="unknown-settle"];
requireTrue["04-explicit-dispatch", read["LOGIN",group,"space",fault]==={"inline","space-command",state["LOGIN",group]} && First[read["checks",{{"group",{"unit","integration"}}},"space",fault]]==="named-stage-group" && And@@Map[read[#,group,"space",fault]==="reserved"&,Join[hooks,{"BEFORETEST","beforeLint","syncLock","record"}]] && read["tests",group,"space",fault]==="renamed" && And@@Map[First[read[#,group,"space",fault]]==="inline"&,slots] && read["beforeX",group,"space",fault]==="reserved" && read["postX",group,"space",fault]==="reserved"];
requireTrue["05-settlement-and-drain", Global`ah18LocalAsyncCheck[If[fault===5,"freeze-files","base"]] && Global`ah18GuardedSnapshot["publish",Global`ah18LocalEvents,11,"base"] && Global`ah18GuardedSnapshot["sign",Global`ah18ReverseEnds,12,"base"] && !Global`ah18LocalAsyncCheck["freeze-files"]];
requireTrue["06-canonical-three-formats", And@@Flatten[Table[Module[{e=If[k==="login",group,Join[group,{{"label","Verify"},{"before",{"publish"}},{"after",{"build"}},{"parallel",{"lint"}}}]],w},w=canonical[k,read[k,e,"space",fault],fmt,fault];w==={fmt,k,e} && decode[w,fmt,"space",fault]===read[k,e,"space",fault]],{k,{"login","propagate","test"}},{fmt,{"JSON","YAML","TOML"}}]]];
requireTrue["07-counts", flowCost[Join[group,{{"before",{"publish","announce"}},{"after",{"build","build"}},{"parallel",{"lint"}}}],{},{"test","lint","build"},fault]==={1,3,5}];
requireTrue["08-alias-layer", alias[{"version","propagate"},fault]==="alias-conflict" && alias[{"propagate"},fault]==={"version"}];
requireTrue["09-fresh-group-compatibility", stageGroup[{"propagate","test","lint"},{"version","lint"},fault]==={{"version","lint"},{{"version","lint"}}} && stageGroup[{"version","propagate"},{"version"},fault]==="duplicate" && stageGroup[{"test","announce"},{},fault]==={{},{}} && stageGroup[{"test","announce","lint"},{"test","announce","lint"},fault]==={{"test","announce","lint"},{{"test","announce"},{"test","lint"},{"announce","lint"}}}];
requireTrue["10-first-publisher-binding", loginLookup[{{"unit","A"}},{{"unit","root"}},fault]==="A" && loginLookup[{{"unit","B"}},{{"unit","root"}},fault]==="B" && !present["login",read["login",group,"space",fault],fault]];
requireTrue["11-target-projection", graphTargets["checks",{{"checks",{"test","lint"}}},fault]==={"test","lint"} && graphTargets["test",{},fault]==={"test"} && graphTargets["checks",{{"checks",{}}},fault]==={}];
requireTrue["12-compute-and-whole-entry", relayout[{"repo",{"test",group},"old"},"new",fault]==={"repo",{"test",group},"new"} && merge[read["test",group,"space",fault],read["test",ordinary,"package",fault],fault]==={"ordinary",ordinary}];

(* R9 F10 reader/writer boundary. Null is syntax-level absence; a
   fresh named-stage group's object is still separate from this branch. *)
r9NullLogin[f_] := Module[{nulls, plain},
 plain={{"group",{"unit:one","integration"}}};
 nulls=Join[plain,{{"settle",Null},{"label",Null},{"before",Null},{"after",Null},{"parallel",Null},{"script",Null}}];
 read["LOGIN",nulls,"space",f]===read["LOGIN",plain,"space",f] &&
  read["LOGIN",Append[plain,{"label","Login"}],"space",f]==="login-object" &&
  read["test",Append[ordinary,{"settle",Null}],"space",f]==={"ordinary",ordinary} &&
  read["test",Append[plain,{"settle",""}],"space",f]==="invalid-settle" &&
  read["test",Append[plain,{"settle","null"}],"space",f]==="invalid-settle"];
r9LoginConflict[f_] := read["LOGIN",Join[group,{{"label","Login"},{"script",{"x"}}}],"space",f]==="script-or-group";
r9LoginPresence[f_] := !present["LOGIN",read["LOGIN",group,"space",f],f];
r9CanonicalFold[f_] := And@@Flatten[Table[
 canonical[k,read[k,group,"space",f],fmt,f]==={fmt,ToLowerCase[k],group},
 {k,{"LOGIN","BuIlD","PrOpAgAtE"}},{fmt,{"JSON","YAML","TOML"}}]];
requireTrue["R9-AG12 null fields are absent from inline slots and login", r9NullLogin[fault] && !r9NullLogin["count-null-inline"]];
requireTrue["R9-AG12 script conflict wins over the login object diagnostic", r9LoginConflict[fault] && !r9LoginConflict["login-before-script"]];
requireTrue["R9-AG12 uppercase login stays outside the graph", r9LoginPresence[fault] && !r9LoginPresence["raw-login-presence"]];
requireTrue["R9-AG12 mixed-case built-in keys write canonically", r9CanonicalFold[fault] && !r9CanonicalFold["raw-inline-key"]];

End[];

(* The checks this file holds, counted in its own text: every line that
   starts, after its indent, with a call of requireTrue, less its definition. *)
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
    Print["All optional CCME mathematical checks passed."],
  True,
    Print["FAIL ", checksPassed, " of ", checksRequired, " checks passed; failed: ", checksFailed];
    Exit[1]];
