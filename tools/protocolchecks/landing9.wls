(* Finite Landing 9 policy models, independent of Go and EVM. *)
assert[label_, condition_] := If[TrueQ[condition], Print["PASS ", label], Print["FAIL ", label]; Quit[1]];

(* 7f470a6c. Ordered planned provider rows, including no-bump providers. *)
preparedUpdates[moved_, known_] := Select[moved, MemberQ[known, First[#]] &];
moved = {{"library", "1.2", "1.3", "edge", "lib-v1.3"},
         {"unknown", "2.3", "2.4", "edge", "unknown-v2.4"},
         {"toolchain", "4.0", "5.0", "stable", "tool-v5"}};
assert["L9 prepared provider rows preserve order and planned fields",
  preparedUpdates[moved, {"library", "toolchain", "unmoved"}] === {moved[[1]], moved[[3]]}];
assert["L9 provider rows are not limited to bump causes",
  preparedUpdates[moved, {"library", "toolchain"}] =!= {moved[[1]]} &&
  preparedUpdates[{}, {"library"}] === {}];

(* cb5dbd52. Running syncLock sequences capture outputs; the callers
   propagate a collection error but discard collected values. *)
syncLock[mode_, stageRan_, captureOK_] :=
  {If[stageRan, {mode, "syncLock"}, None], stageRan && !captureOK, {}};
assert["L9 each running syncLock path gets a capture",
  syncLock["standalone", True, True] === {{"standalone", "syncLock"}, False, {}} &&
  syncLock["closing", True, True] === {{"closing", "syncLock"}, False, {}}];
assert["L9 syncLock capture errors surface and values do not propagate",
  syncLock["closing", True, False] === {{"closing", "syncLock"}, True, {}} &&
  syncLock["standalone", False, False] === {None, False, {}}];

(* 24372e43. Only a confirmed seat or all definite reverts close retry. *)
definiteRevert[estimateReverted_, mined_, explicitFailedStatus_, hasPostState_] :=
  estimateReverted || (mined && explicitFailedStatus && !hasPostState);
claimMarker[outcomes_] := MemberQ[outcomes, "seated"] ||
  (outcomes =!= {} && AllTrue[outcomes, # === "reverted" &]);
assert["L9 empty or unresolved ticket outcomes remain retryable",
  !claimMarker[{}] && !claimMarker[{"unresolved"}] && !claimMarker[{"reverted", "unresolved"}]];
assert["L9 seating or all definite reverts mark the round attempted",
  claimMarker[{"unresolved", "seated"}] && claimMarker[{"reverted", "reverted"}]];
assert["L9 a status omission cannot prove a revert",
  definiteRevert[True, False, False, False] && definiteRevert[False, True, True, False] &&
  !definiteRevert[False, True, False, False] && !definiteRevert[False, True, True, True] &&
  !definiteRevert[False, False, True, False]];

(* 65272ab9. Output is {returned error, run postAll, closing kind}. *)
closing[failures_] := Module[{failed = Or @@ failures}, {failed, !failed, If[failed, "unsettled", "normal"]}];
assert["L9 each task finality failure reaches unsettled closing and suppresses postAll",
  AllTrue[IdentityMatrix[6] /. {0 -> False, 1 -> True}, closing[#] === {True, False, "unsettled"} &]];
assert["L9 absence of lifecycle failures allows normal closing",
  closing[ConstantArray[False, 6]] === {False, True, "normal"}];

(* 54ece595. Output is {try detached abort, return original error, keep evidence, warn}. *)
mergeOutcome[status_, callerCanceled_, abortFailed_] := Switch[status,
  "merged", {False, False, False, False},
  "conflict", {True, True, True, abortFailed},
  _, {False, True, True, False}
];
assert["L9 conflict attempts cleanup even after cancellation",
  mergeOutcome["conflict", True, False] === {True, True, True, False} &&
  mergeOutcome["conflict", False, False] === {True, True, True, False}];
assert["L9 abort failure preserves original error and prepared evidence",
  mergeOutcome["conflict", True, True] === {True, True, True, True} &&
  mergeOutcome["transport", False, False] === {False, True, True, False}];

(* 9987cd6c. Count tickets without modeling order or compiled contract. *)
availableTickets[lock_, historic_, live_] := If[!IntegerQ[lock] || lock <= 0,
  "invalid seat lock", Quotient[Min[historic, live], lock]];
assert["L9 invalid locks are refused before division",
  AllTrue[{None, 0, -1}, availableTickets[#, 15, 12] === "invalid seat lock" &]];
assert["L9 positive locks use the lesser bond and whole tickets",
  availableTickets[5, 15, 12] === 2 && availableTickets[5, 9, 20] === 1 &&
  availableTickets[5, 4, 20] === 0];

(* 9b17c2c5. Both local acquisition paths share this accounting. *)
physicalAfter[otherUses_, tookSlot_, signedStop_] :=
  otherUses + Boole[tookSlot] - Boole[signedStop && tookSlot];
assert["L9 pre-effect cancellation preserves every other physical slot",
  And @@ Flatten[Table[physicalAfter[other, took, True] === other,
    {other, 0, 5}, {took, {True, False}}]]];
assert["L9 an uncanceled charged task remains counted",
  physicalAfter[2, True, False] === 3 && physicalAfter[2, False, False] === 2];
Print["LANDING9 CHECKS COMPLETE (15 PASS)"];
