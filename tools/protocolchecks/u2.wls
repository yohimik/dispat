(* Git-only admission scheduling. Exact integer nanoseconds model Go time.Duration. *)
assert[label_, condition_] := If[TrueQ[condition], Print["PASS ", label], Print["FAIL ", label]; Quit[1]];
ms = 10^6;
pollWait[gitOnly_, cadence_, remaining_] :=
  If[gitOnly && Quotient[remaining, 2] < cadence, Min[cadence, Max[100 ms, Quotient[remaining, 4]]], cadence];
nextPoll[gitOnly_, cadence_, now_, deadline_] := Module[{next},
  If[now >= deadline, Return[None]];
  next = now + pollWait[gitOnly, cadence, deadline - now];
  If[next < deadline, next, None]
];
mayWeigh[published_, observed_, verified_, cutoff_] :=
  published <= observed && observed <= verified && verified < cutoff;

assert["U2 chain-backed and ordinary Git cadence remain unchanged",
  AllTrue[ms {1, 100, 701, 2001, 4000, 30000}, pollWait[False, 2000 ms, #] === 2000 ms &] &&
  AllTrue[ms {4000, 4001, 30000}, pollWait[True, 2000 ms, #] === 2000 ms &]];
assert["U2 short Git window leaves another observation opportunity",
  nextPoll[True, 2000 ms, 0, 1500 ms] === 375 ms && nextPoll[False, 2000 ms, 0, 1500 ms] === None];
lateObservation = nextPoll[True, 2000 ms, 2299 ms, 3000 ms];
assert["U2 late observation re-evaluates remaining time after the empty listing",
  lateObservation === 2474250000 && 2299 + 750 >= 3000 &&
  mayWeigh[2360 ms, lateObservation, 2675 ms, 3000 ms]];
assert["U2 reserve covers a near-profile-sized remainder",
  pollWait[True, 2000 ms, 2001 ms] === 500250000 && pollWait[True, 2000 ms, 2001 ms] < 2000 ms];
assert["U2 minimum wait bounds polling and expiry stops further observation",
  pollWait[True, 2000 ms, 199 ms] === 100 ms && nextPoll[True, 2000 ms, 2900 ms, 3000 ms] === None &&
  nextPoll[True, 2000 ms, 3000 ms, 3000 ms] === None];
assert["U2 late verification and publication never qualify",
  !mayWeigh[2360, 2800, 3000, 3000] && !mayWeigh[2360, 2800, 3001, 3000] &&
  !mayWeigh[3001, 3010, 3030, 3000] && !mayWeigh[2990, 2980, 2999, 3000]];
assert["U2 bounded polling across representative budgets",
  And @@ Flatten[Table[
    With[{delay = pollWait[True, cadence, remaining]},
      0 < delay <= cadence && delay >= Min[100 ms, cadence] &&
        (remaining >= 2 cadence || remaining <= 100 ms || delay < remaining)],
    {cadence, ms {20, 100, 500, 2000}}, {remaining, ms {1, 99, 100, 101, 401, 701, 2001, 3999, 4000, 30000}}]]];
Print["U2 CHECKS COMPLETE (7 PASS)"];
