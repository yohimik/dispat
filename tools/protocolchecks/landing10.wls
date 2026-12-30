(* Finite checks for Landing 10 at 6b80bdd3. No production effects. *)
$IterationLimit = 1000000;
passed = 0;
verify[label_, fact_] := If[TrueQ[fact],
  passed++; Print["PASS ", label],
  Print["FAIL ", label]; Exit[1]
];

(* Package, recording repository, rendered release tag. *)
releaseKeys = Tuples[{{"a", "b"}, {"origin", "peer"}, {"v1", "v2"}}];
releasePairs = Tuples[releaseKeys, 2];
pushing[mode_] := MemberQ[{"branch", "tag-only"}, mode];
wouldRefuse[mode_, first_, second_] :=
  pushing[mode] && Take[first, -2] === Take[second, -2] && first[[1]] =!= second[[1]];
storable[first_, second_] := Length[DeleteDuplicates[{Take[first, -2], Take[second, -2]}]] ==
  Length[DeleteDuplicates[{first, second}]];
verify["L10-T6-push-plan-is-injective",
  And @@ Flatten[Table[wouldRefuse[mode, pair[[1]], pair[[2]]] ===
      Not[storable[pair[[1]], pair[[2]]]], {mode, {"branch", "tag-only"}}, {pair, releasePairs}]]];
verify["L10-T6-cross-repository-and-local-controls",
  Not[wouldRefuse["branch", {"a", "origin", "v1"}, {"b", "peer", "v1"}]] &&
  Not[wouldRefuse["local-only", {"a", "origin", "v1"}, {"b", "origin", "v1"}]] &&
  Not[wouldRefuse["tag-only", {"a", "origin", "v1"}, {"b", "origin", "v2"}]]];
verify["L10-T6-late-refusal-is-insufficient",
  Module[{plan = {{"a", "origin", "v1"}, {"b", "origin", "v1"}}, published},
    published = If[wouldRefuse["branch", plan[[1]], plan[[2]]], {}, plan];
    published === {} && Length[plan] == 2 && Not[storable[plan[[1]], plan[[2]]]]
  ]];

(* Model only offer identity selection and equality of authenticated tuples.
   The signed text is opaque and equality stands for successful exact verification. *)
family[terms_, listing_] := If[terms === "bonded" || listing === {}, "legacy", "listing"];
makeOffer[terms_, pinned_, listing_] := If[family[terms, listing] === "legacy",
  {"legacy", pinned}, {"listing", pinned, listing}];
offerRef[body_, id_] := If[First[body] === "legacy", {id, "offer"}, {"v2", id, "offer-v2"}];
validEnvelope[signed_, current_] := signed === current;
planInputs = {{"PACKAGE", "a"}, {"NOTES", "one\ntwo"}, {"UPDATED_PROVIDER", "1.1.0"}, {"WORKSPACE_PROVIDER", "1.1.0"}};
termsGrid = {"free", "pinned", "bonded"};
verify["L10-S3-family-and-legacy-tuple",
  Table[family[terms, planInputs], {terms, termsGrid}] === {"listing", "listing", "legacy"} &&
  And @@ Table[makeOffer[terms, "tree", {}] === {"legacy", "tree"}, {terms, termsGrid}] &&
  makeOffer["bonded", "tree", planInputs] === makeOffer["bonded", "tree", {}]];
verify["L10-S3-ref-and-listing-binding",
  Module[{body = makeOffer["free", "tree", planInputs], ref, signed},
    ref = offerRef[body, "id"];
    signed = {ref, body};
    validEnvelope[signed, {ref, body}] &&
    Not[validEnvelope[signed, {{"id", "offer"}, body}]] &&
    Not[validEnvelope[signed, {ref, makeOffer["free", "tree", {}]}]] &&
    Not[validEnvelope[signed, {ref, makeOffer["free", "other-tree", planInputs]}]] &&
    Not[validEnvelope[signed, {ref, makeOffer["free", "tree", ReplacePart[planInputs, {3, 2} -> "1.2.0"]]}]]
  ]];
fallback[eligible_, choice_, split_, state_] :=
  eligible && choice && Not[split] && state === "unclaimed";
verify["L10-S3-fallback-only-without-approval",
  Select[Tuples[{{True, False}, {True, False}, {True, False}, {"unclaimed", "approved", "uncertain"}}],
    Apply[fallback, #] &] === {{True, True, False, "unclaimed"}}];

eligibleOffer[input_] := Not[Or @@ Take[input, 5]] && Last[input] === "immutable-container";
offerInputs = Tuples[Join[ConstantArray[{False, True}, 5],
  {{"immutable-container", "host", "build-definition"}}]];
verify["L10-S3-refuses-unsupported-inputs",
  Select[offerInputs, eligibleOffer] === {{False, False, False, False, False, "immutable-container"}}];

(* Implementation compatibility: S4's names are not specified by CCME. *)
canonicalKey[name_] := Which[
  StringTake[name, Min[StringLength[name], 16]] === "DISPAT_ARTIFACT_", StringDrop[name, 16],
  StringTake[name, Min[StringLength[name], 14]] === "DISPAT_OUTPUT_", StringDrop[name, 14],
  True, name
];
writeArtifact[statements_, name_] := Module[{entries},
  entries = Select[statements, canonicalKey[First[#]] === name &];
  If[entries === {}, {}, Last[Last[entries]]]
];
resolveConfig[canonical_, compat_] := Which[
  canonical === None, compat, compat === None, canonical,
  canonical === compat, canonical, True, "refused"
];
verify["L10-S4-configuration-alias-agreement",
  Table[resolveConfig[a, b], {a, {None, "a", "b"}}, {b, {None, "a", "b"}}] ===
  {{None, "a", "b"}, {"a", "a", "refused"}, {"b", "refused", "b"}}];
verify["L10-S4-output-spellings-and-last-writer",
  Module[{a = {"DISPAT_ARTIFACT_X", 1}, b = {"DISPAT_OUTPUT_X", 2}, c = {"X", 3}},
    And @@ Table[writeArtifact[order, "X"] === Last[Last[order]], {order, Permutations[{a, b, c}]}] &&
    canonicalKey["DISPAT_ARTIFACT_DISPAT_OUTPUT_X"] === "DISPAT_OUTPUT_X"
  ]];
verify["L10-S4-per-command-capture-pair",
  Module[{publish = {"capture-1", "capture-1"}, observer = {"capture-2", "capture-2"}},
    SameQ @@ publish && SameQ @@ observer && First[publish] =!= First[observer] &&
      Not[SameQ @@ {First[publish], First[observer]}]
  ]];

If[passed =!= 10, Print["FAIL Landing 10 check count"]; Exit[1]];
Print["LANDING10-MODEL-PASS"];
Exit[0];
