# Shared by every experiment script: the registry, the transcript, the
# observation steps and the verdict. Sourced by run.sh after it has chosen
# the experiment and the tool; the experiment scripts see only the
# functions below and the variables OUT, TOOL, SCENARIO and REGISTRY.

export REGISTRY=http://127.0.0.1:4873
export DENY_DIR=/deny

# The fixture's six packages and the version they all start at, named once
# here and read from the environment by fixture.py, observe.py and
# failproxy.py. Four copies of the same list is how the fixture and the state
# reader come to disagree about what a run is even about.
export EXPERIMENT_PACKAGES="core cli ui api theme docs"
export EXPERIMENT_BASELINE=1.0.0

# The timing experiment's records, one JSON line per build, per `npm publish`
# and per upload, appended by the fixture's build script, the npm shim and the
# proxy. The wide scenario's packages are the fixture's to name.
if [ "${EXPERIMENT:-}" = timing ]; then
  measurement_settings=$(python3 /exp/lib/execution_measurement.py init --output "$OUT" \
    --tool "$TOOL" --scenario "$SCENARIO" --repetition "${EXPERIMENT_REPETITION:-1}") || exit 1
  EXPERIMENT_MEASUREMENT_DIR=$(printf '%s' "$measurement_settings" | jq -er .directory)
  EXPERIMENT_MEASUREMENT_TRIAL_ID=$(printf '%s' "$measurement_settings" | jq -er .trialId)
  EXPERIMENT_MEASUREMENT_PHASE_FILE=$(printf '%s' "$measurement_settings" | jq -er .phaseFile)
  EXPERIMENT_TIMING=$(printf '%s' "$measurement_settings" | jq -er .timingFile)
  export EXPERIMENT_MEASUREMENT_DIR EXPERIMENT_MEASUREMENT_TRIAL_ID EXPERIMENT_MEASUREMENT_PHASE_FILE EXPERIMENT_TIMING
  if [ "${SCENARIO:-}" = wide ]; then
    EXPERIMENT_PACKAGES=$(python3 /exp/lib/fixture.py --packages wide)
  fi
fi

mkdir -p "$DENY_DIR" /registry

# A deliberate registry refusal is one fault. npm retries a 502 three times
# with a backoff by default, which spends a minute repeating an upload the
# proxy is certain to refuse again and makes the record a measurement of npm's
# retry policy. Every propagation cell refuses on purpose, so none of them
# retries; the other experiments keep npm's default.
if [ "${EXPERIMENT:-}" = propagation ]; then
  export NPM_CONFIG_FETCH_RETRIES=0
fi

# ---- transcript -----------------------------------------------------------

say() { printf '\n== %s\n' "$*"; }

# The phase the next step belongs to. A protocol starts in `initial`, which is
# the tool's documented release and whatever the operator does by hand before
# the fault is gone, and calls catch_up once the fault is removed: everything
# after that is what the tool needed to finish what the first run left.
PHASE=initial

# step <kind>:<name> <command...>: run one step of the protocol, recording its
# exit code, kind, phase, duration and wall-clock start and end in
# steps.jsonl beside the observation taken right after it. The command's
# output goes to the transcript and to its own file.
#
# The kind is what the catch-up count is made of, so it is stated for every
# step rather than guessed from the command:
#
#   release  one of the tool's own release commands (`dispat release`,
#            `lerna version`, `lerna publish ...`, `nx release ...`,
#            `changeset version`, `changeset publish`, and the `turbo run
#            build` that opens Turborepo's documented publishing script)
#   manual   anything an operator does by hand: a commit, a push, a checkout,
#            a reset, a file removed, a publish or a build run outside the tool
#   query    a read-only question (`dispat status`, `lerna changed`,
#            `nx release --dry-run`, `changeset status`); never counted
#
# A step without a kind is a protocol error rather than a guess, and ends the
# run with exit 2 before its command runs.
step() {
  local typed=$1; shift
  local kind=${typed%%:*} name=${typed#*:}
  case "$kind" in
    release|manual|query) ;;
    *)
      echo "step $typed: a step is <kind>:<name>, with the kind release, manual or query" >&2
      exit 2 ;;
  esac
  case "$name" in
    ''|*[!a-z0-9-]*)
      echo "step $typed: a step name is lower-case letters, digits and hyphens" >&2
      exit 2 ;;
  esac
  say "$name: $*"
  if [ -n "${EXPERIMENT_MEASUREMENT_DIR:-}" ]; then
    if [ "$kind" = release ]; then
      python3 /exp/lib/execution_measurement.py capture --directory "$EXPERIMENT_MEASUREMENT_DIR" \
        --output "$OUT" --repo "$REPO" --tool "$TOOL" || exit 1
    fi
    python3 /exp/lib/execution_measurement.py begin --directory "$EXPERIMENT_MEASUREMENT_DIR" \
      --step "$name" --kind "$kind" --phase "$PHASE" || exit 1
  fi
  local rc=0 started=$EPOCHREALTIME
  EXPERIMENT_MEASUREMENT_STEP="$name" "$@" > "$OUT/step-$name.log" 2>&1 || rc=$?
  local ended=$EPOCHREALTIME
  if [ -n "${EXPERIMENT_MEASUREMENT_DIR:-}" ]; then
    python3 /exp/lib/execution_measurement.py end --directory "$EXPERIMENT_MEASUREMENT_DIR" \
      --step "$name" --exit "$rc" || exit 1
  fi
  echo "exit=$rc"
  tail -n 12 "$OUT/step-$name.log" | sed 's/^/   | /'
  STEP_RC[$name]=$rc
  jq -nc --arg s "$name" --argjson e "$rc" --arg k "$kind" --arg p "$PHASE" \
    --argjson t0 "$started" --argjson t1 "$ended" \
    '{step: $s, exit: $e, kind: $k, phase: $p, seconds: ((($t1 - $t0) * 100 | round) / 100),
      started: $t0, ended: $t1}' \
    >> "$OUT/steps.jsonl" || {
      echo "step $name could not be recorded; the run is not a record"
      exit 1
    }
}
declare -A STEP_RC

# catch_up: the fault is gone, and every step from here on is what the tool
# needed to finish the release the first run left partial. Called once, after
# the fault is cleared and before the first question asked of the tool.
catch_up() {
  PHASE=catch-up
  say "catch-up: the fault is removed, with no new commit and no new release intent"
}

# observe <label> [--mark name=sha ...]: read the clone, the origin and the
# registry into one JSON object, appended to observations.jsonl and shown as
# a per-package summary line.
observe() {
  local label=$1; shift
  python3 /exp/lib/observe.py "$REPO" --label "$label" "$@" > "$OUT/observe-$label.json"
  cat "$OUT/observe-$label.json" >> "$OUT/observations.jsonl"
  jq -r '"   " + .label + ": " + ([.packages | to_entries[] | .key + "=" + .value.registry + "/" + .value.state] | join(" "))' \
    "$OUT/observe-$label.json"
  jq -r '"   origin/main=" + (.origin.main.subject // "none") +
         " local " + (.local.aheadOfOrigin | tostring) + " ahead " + (.local.behindOrigin | tostring) + " behind" +
         ([.marks | to_entries[] | " " + .key + (if .value.onOriginMain then " on main" else " NOT on main" end)] | join(""))' \
    "$OUT/observe-$label.json"
}

# observe_marked <label>: observe with whichever of the two commits this run
# has identified so far. A mark of an empty sha is not a mark, so a commit the
# protocol has not reached yet contributes no argument rather than an argument
# the observer would have to interpret.
observe_marked() {
  local label=$1
  local -a marks=()
  [ -n "${COLLEAGUE:-}" ] && marks+=(--mark "colleague=$COLLEAGUE")
  [ -n "${RELEASE:-}" ] && marks+=(--mark "release=$RELEASE")
  observe "$label" "${marks[@]}"
}

# ---- the registry ---------------------------------------------------------

# wait_for <url> <what> <log>: poll until it answers, or say which one did not
# come up and show its log. Both halves are polled: the proxy is what every
# tool talks to, and a proxy that is not listening yet turns the first publish
# of a run into a connection refused nobody attributes to the harness.
wait_for() {
  local url=$1 what=$2 log=$3 attempt=0
  while [ "$attempt" -lt 60 ]; do
    curl -fsS "$url" > /dev/null 2>&1 && return 0
    attempt=$((attempt + 1))
    sleep 0.5
  done
  echo "$what never answered $url: $attempt attempts over 30s"
  cat "$log" 2>/dev/null
  exit 1
}

start_registry() {
  verdaccio --config /exp/lib/verdaccio.yaml > /registry/verdaccio.log 2>&1 &
  UPSTREAM=127.0.0.1:4874 python3 /exp/lib/failproxy.py > /registry/failproxy.log 2>&1 &
  wait_for http://127.0.0.1:4874/-/ping verdaccio /registry/verdaccio.log
  wait_for "$REGISTRY/-/ping" "the fault proxy" /registry/failproxy.log

  # npm wants a token even where the registry permits anonymous publish. A
  # request that answers with something other than a token is fatal here
  # rather than an empty NPM_TOKEN every later publish fails on for a reason
  # that names the wrong thing.
  local body
  body=$(curl -fsS -X PUT -H 'content-type: application/json' \
    -d '{"name":"experiments","password":"experiments-pass"}' \
    "$REGISTRY/-/user/org.couchdb.user:experiments") || {
      echo "the registry refused the token request"
      cat /registry/failproxy.log 2>/dev/null
      exit 1
    }
  NPM_TOKEN=$(printf '%s' "$body" | jq -er .token) || {
      echo "the registry returned no token: $body"
      exit 1
    }
  export NPM_TOKEN
  echo "registry ready: verdaccio on 4874, the fault proxy on 4873"
}

dispat_version() { dispat --version 2>/dev/null | grep '^dispat '; }

# The compared tools' versions, each read the way that tool reports one. nx
# prints a block rather than a version, and its "Global" line says "Not found"
# for a local install, so the local line is the one that answers the question;
# the package's own manifest is the fallback when the block's wording moves.
lerna_version() { lerna --version 2>/dev/null || echo unknown; }
changesets_version() { changeset --version 2>/dev/null | tail -n 1 || echo unknown; }
turbo_version() { turbo --version 2>/dev/null | tail -n 1 || echo unknown; }

# is_changesets_flow: whether the tool under test versions and publishes
# through Changesets: changesets itself, and Turborepo's documented publishing
# flow, which builds through turbo and then runs Changesets.
is_changesets_flow() { [ "$TOOL" = changesets ] || [ "$TOOL" = turbo ]; }
nx_version() {
  local v
  v=$(nx --version 2>/dev/null | sed -n 's/.*Local:[[:space:]]*v\{0,1\}\([0-9][^[:space:]]*\).*/\1/p' | head -n 1)
  [ -n "$v" ] || v=$(node -p "require('/opt/tools/node_modules/nx/package.json').version" 2>/dev/null)
  echo "${v:-unknown}"
}

# The version the registry serves for a package, or `absent`. A refusal and an
# empty body are both "absent"; the distinction the record needs between a
# missing package and a broken registry is observe.py's, which reports the
# error rather than folding it into a state.
registry_version() {
  local body
  body=$(curl -fsS "$REGISTRY/$1" 2>/dev/null) || { echo absent; return 0; }
  printf '%s' "$body" | jq -er '."dist-tags".latest' 2>/dev/null || echo absent
}

# deny <package> [<gate-path>]: have the proxy refuse the package's uploads.
# With a gate, the proxy holds each refused upload until that path exists and
# only then answers 502, which turns "the refusal lands after the consumer has
# built" from a race into an order: the gate is the file the consumer's build
# writes. A gate that never appears still ends in the refusal, after
# GATE_TIMEOUT, and the proxy's log says which of the two happened.
deny() { printf '%s' "${2:-}" > "$DENY_DIR/$1"; }
allow() { rm -f "$DENY_DIR/$1"; }

# The line of the proxy's log the baseline ended at. Every upload the
# experiment counts is one after it, so the baseline's own six publications
# are never mistaken for the tool's.
REGISTRY_MARK=0

# proxy_uploads <package> <status regex>: how many uploads of the package the
# proxy answered with a matching status since the baseline, refused ones
# included. Read from the proxy's own decision log, so it counts what reached
# the registry rather than what a tool says it sent.
proxy_uploads() {
  local package=$1 status=$2
  proxy_log_since_mark \
    | grep -cE "^failproxy: (DENY )?PUT [^ ]+ \\(package ${package}\\)( .*)? -> (${status})\$" || true
}

# proxy_refused <package>: how many of the package's uploads since the
# baseline the proxy refused on purpose, as opposed to a 502 the registry
# itself answered.
proxy_refused() {
  proxy_log_since_mark | grep -cE "^failproxy: DENY PUT [^ ]+ \\(package $1\\)" || true
}

proxy_log_since_mark() {
  tail -n +"$((REGISTRY_MARK + 1))" /registry/failproxy.log 2>/dev/null
}

# ---- the fault ------------------------------------------------------------

# The propagation fault, armed before the first run and removed before the
# catch-up, the same way for every tool. The build scenarios fail the
# consumer's build script through a sentinel file that script reads; the
# publish scenario lets the build pass and has the registry refuse the
# consumer's upload. Removing either touches nothing in the repository.
FAULT=""
arm_fault() {
  case "$SCENARIO" in
    build|build-distributed) FAULT=build; touch /fault-consumer-build ;;
    publish) FAULT=publish; deny cli ;;
  esac
}

clear_fault() {
  rm -f /fault-consumer-build
  allow cli
}

# fault_fired: whether the fault this run armed happened at all. The build
# fault leaves /fault-fired behind when the consumer's build script reaches
# it; a refusal leaves a DENY line in the proxy's log. A protocol that arms
# the provider's refusal itself says so with FAULT=provider.
fault_fired() {
  case "$FAULT" in
    build) [ -e /fault-fired ] ;;
    publish) [ "$(proxy_refused cli)" -gt 0 ] ;;
    provider) [ "$(proxy_refused core)" -gt 0 ] ;;
    *) return 0 ;;
  esac
}

# ---- the fixture ----------------------------------------------------------

fixture() { # <flavour> [--feature] [--colleague]
  REPO=/work/$1
  python3 /exp/lib/fixture.py "$REPO" "$@"
  cd "$REPO" || exit 1
  [ -e node_modules ] || ln -s /opt/tools/node_modules node_modules
}

# timing_fixture <flavour>: the scenario's shape with its pending minor to core.
timing_fixture() {
  if [ "$SCENARIO" = wide ]; then
    fixture "$1" --feature --wide
  else
    fixture "$1" --feature
  fi
}

# baseline_publish: every package at the baseline, straight to the registry.
#
# A package whose manifest a later fixture commit changed, such as a hold that
# marks it private, publishes the manifest its baseline tag recorded: npm
# skips a private package and still exits 0, so the working manifest would
# leave that package off the registry while the run carried on. A package
# missing from the registry afterwards fails the run, because every reading
# after it would measure a fixture nobody released.
baseline_publish() {
  local p dir tag tagged
  for p in $EXPERIMENT_PACKAGES; do
    dir=$REPO/packages/$p tag=$p@$EXPERIMENT_BASELINE tagged=""
    if ! git -C "$REPO" diff --quiet "$tag" -- "packages/$p/package.json"; then
      tagged=$(mktemp -d)
      git -C "$REPO" archive "$tag" "packages/$p" | tar -x -C "$tagged"
      dir=$tagged/packages/$p
      echo "   baseline: $p publishes the manifest $tag recorded"
    fi
    (cd "$dir" && npm publish --ignore-scripts --registry "$REGISTRY" > /dev/null 2>&1) \
      || { echo "baseline publish of $p failed"; exit 1; }
    [ -z "$tagged" ] || rm -rf "$tagged"
  done
  local line="" missing="" version
  for p in $EXPERIMENT_PACKAGES; do
    version=$(registry_version "$p")
    line="$line$p=$version "
    [ "$version" = "$EXPERIMENT_BASELINE" ] || missing="$missing $p"
  done
  echo "   baseline: $line"
  if [ -n "$missing" ]; then
    echo "the baseline never reached the registry for:$missing; the run is not a record"
    exit 1
  fi
  # The proxy logs a request before it answers it, so every baseline upload
  # is in the log by now and the mark is past all of them.
  REGISTRY_MARK=$(wc -l < /registry/failproxy.log)
}

# keep_publish_logs <tag>: the per-package publish output the dispat fixture
# redirects to /tmp, copied into the record under the phase it belongs to. The
# refusal's log is overwritten by the recovery's, so a copy at each phase is
# the only way the refused upload's own message survives the container.
keep_publish_logs() {
  local tag=$1 f
  mkdir -p "$OUT/publish-$tag"
  for f in /tmp/publish-*.log; do
    [ -e "$f" ] || continue
    cp "$f" "$OUT/publish-$tag/$(basename "$f")"
  done
}

# ---- the colleague's push -------------------------------------------------

# The action the git shim fires once, from the colleague's clone: a commit
# on origin/main that the release did not plan. The clean scenario changes a
# file no release commit touches; the conflict scenario edits the line
# right above the version field the release rewrites, so the two sides
# cannot be joined without a decision.
# The heredoc lines below are the generated script's source, not this
# shell's: the escapes and the single-quoted expansions are what the colleague's
# script must contain, so they travel through echo unexpanded on purpose.
# shellcheck disable=SC2016,SC2028
colleague_action() {
  local clone=$REPO-colleague script=$OUT/colleague.sh
  {
    echo "set -eu"
    echo "cd $clone"
    case "$SCENARIO" in
      conflict)
        echo "python3 - <<'EOF'"
        echo "import json"
        echo "p = 'packages/core/package.json'"
        echo "d = json.load(open(p))"
        echo "d = {'name': d['name'], 'description': 'the core library', **{k: v for k, v in d.items() if k != 'name'}}"
        echo "json.dump(d, open(p, 'w'), indent=1); open(p, 'a').write('\n')"
        echo "EOF"
        echo 'msg="fix(core): describe the package"'
        is_changesets_flow && echo "printf -- '---\\n\"core\": patch\\n---\\n\\ndescribe the package\\n' > .changeset/describe-the-package.md"
        ;;
      *)
        echo 'echo "// concurrent fix" >> packages/api/index.js'
        echo 'msg="fix(api): concurrent change"'
        is_changesets_flow && echo "printf -- '---\\n\"api\": patch\\n---\\n\\nconcurrent change\\n' > .changeset/concurrent-change.md"
        ;;
    esac
    echo 'git add -A && git commit -q -m "$msg" && git push -q origin HEAD:refs/heads/main'
    echo "git rev-parse HEAD > $OUT/colleague.sha"
    echo 'echo "colleague pushed $(git rev-parse --short HEAD): $msg"'
  } > "$script"
  echo "bash $script"
}

# with_shim <command...>: run the tool's release command with the git shim
# first on PATH, armed to fire the colleague's push right before the tool's
# first push of its own. The trigger reads the git subcommand, so a commit
# whose message happens to say "push" is not one; the exclude carries the
# release lock's tag name, because dispat's push of the lock precedes the plan
# and is not a push of the release, and a receipt-creation refspec, because a
# publication receipt is pushed beside each publish and the colleague's commit
# is meant to land before the atomic branch/tag push. An atomic receipt deletion
# starts with ":refs/dispat/receipts/" and does not match this exclusion.
with_shim() {
  mkdir -p /shim && ln -sf /exp/lib/git-shim /shim/git
  rm -rf /tmp/shim
  SHIM_LOG=$OUT/git-calls.log \
  SHIM_TRIGGER='^push$' \
  SHIM_EXCLUDE='dispat-release-lock|^refs/dispat/receipts/[^:]+:refs/dispat/receipts/[^:]+$' \
  SHIM_ACTION="$(colleague_action)" \
  SHIM_STATE=/tmp/shim \
  PATH=/shim:$PATH "$@"
}

colleague_sha() { cat "$OUT/colleague.sha" 2>/dev/null || echo ""; }

# ---- the timing records ---------------------------------------------------

# with_npm_shim <command...>: run a release command with the npm shim first on
# PATH, so every `npm publish` the tool makes is timed into EXPERIMENT_TIMING.
#
# The shim stands in /work/node_modules/.bin rather than a folder of its own:
# nx runs npm under npm-run-path, which puts every node_modules/.bin above the
# working directory and then node's own folder, where the real npm is, ahead
# of PATH. The fixtures sit in /work, so that folder is one nx reaches before
# node's. It exists only for the command.
with_npm_shim() {
  local shim=/work/node_modules/.bin rc=0
  mkdir -p "$shim" && ln -sf /exp/lib/npm-shim "$shim/npm"
  PATH=$shim:$PATH "$@" || rc=$?
  rm -rf /work/node_modules
  return "$rc"
}

# record_plan <query step>: the tool's plan, read from that step's output, and
# what the tool was told of the pending change, into plan.json.
record_plan() {
  python3 /exp/lib/plan.py "$TOOL" "$OUT/step-$1.log" "$REPO" > "$OUT/plan.json" || {
    echo "the plan could not be read from step $1; the run is not a record"
    exit 1
  }
  echo "   told: $(jq -r .told "$OUT/plan.json")"
  echo "   plan: $(jq -r '.packages | to_entries | map(.key + "=" + .value) | join(" ")' "$OUT/plan.json")"
}

# measure_timing <relation> <observation>: the release's figures into
# timing.json, from the steps, the timing records and the clone's manifests.
# The relation is the one the tool's configuration declares for what a
# consumer's build waits for (§19.2a): publish, build or none.
measure_timing() {
  python3 /exp/lib/timing.py --steps "$OUT/steps.jsonl" --records "$EXPERIMENT_TIMING" \
    --repo "$REPO" --observation "$OUT/observe-$2.json" --relation "$1" > "$OUT/timing.json" || {
      echo "the timing records could not be measured; the run is not a record"
      exit 1
    }
  jq -r '"   timing: planning \(.planningSeconds)s, makespan \(.makespanSeconds)s, Wk \(.work)s, Lk \(.criticalPath)s, s \(.parallelism), bound \(.bound)s, ratio \(.ratio), idle \(.idleSeconds)s",
         "   relation: \(.relation), the records show \(.observedRelation); \(.violations | length) edge(s) not honoured",
         "   critical chain: " + (.criticalChain | join(" -> "))' "$OUT/timing.json"
}

finalize_measurement() {
  [ -n "${EXPERIMENT_MEASUREMENT_DIR:-}" ] || return 0
  python3 /exp/lib/execution_measurement.py finalize --directory "$EXPERIMENT_MEASUREMENT_DIR" \
    --output "$OUT" --exit "$1" || return 1
  if [ -s "$OUT/execution-measurement.json" ] && [ -s "$OUT/verdict.json" ]; then
    jq --slurpfile measurement "$OUT/execution-measurement.json" \
      '. + {executionMeasurement: $measurement[0]}' "$OUT/verdict.json" > "$OUT/verdict-measured.json" || return 1
    mv "$OUT/verdict-measured.json" "$OUT/verdict.json"
  fi
}

# timing_asserts <observation>: one set of sentences for every tool, about the
# release the plan described. The steps of the release are `run` and
# `run-<part>`.
# shellcheck disable=SC2016 # $o, $plan and $base are jq's own variables
timing_asserts() {
  local observation=$OUT/observe-$1.json
  assert "the plan named the packages it would release" jq -e '.packages | length > 0' "$OUT/plan.json"
  assert "the release exited 0" jq -e -s \
    '[.[] | select(.step == "run" or (.step | startswith("run-")))] | length > 0 and all(.exit == 0)' "$OUT/steps.jsonl"
  assert "the release shipped every package its plan named, at the version it named" \
    jq -e --slurpfile plan "$OUT/plan.json" '. as $o | $plan[0].packages | to_entries | all($o.packages[.key].registry == .value)' "$observation"
  assert "the release shipped nothing its plan did not name" \
    jq -e --slurpfile plan "$OUT/plan.json" --arg base "$EXPERIMENT_BASELINE" \
      '.packages | to_entries | all(.key as $p | ($plan[0].packages | has($p)) or .value.registry == $base)' "$observation"
  assert "every package that shipped is consistent" \
    jq -e --arg base "$EXPERIMENT_BASELINE" '.packages | to_entries | all(.value.registry == $base or .value.state == "consistent")' "$observation"
  assert "the release honoured every edge of the precedence it was measured under" jq -e '.violations == []' "$OUT/timing.json"
}

# release_sha <tag>: the commit a tag the run wrote names, or empty when the
# run wrote none. Empty is a real answer here (a tool that never tagged), so
# every assertion about it guards rather than interpolating an empty string
# into a git command that would then mean something else entirely.
release_sha() { git rev-list -n1 "$1" 2>/dev/null || echo ""; }

# ---- the recoveries -------------------------------------------------------

# recover_by_rebase: the recovery an operator is left with when the tool's own
# push was refused. The rebase stops on the conflict scenario's overlapping
# edit; the release's side of the version line is what a release keeps, so the
# resolution takes it and carries on.
recover_by_rebase() {
  step manual:rebase git pull --rebase origin main
  if [ "${STEP_RC[rebase]}" != 0 ]; then
    step manual:resolve bash -c 'git checkout --theirs -- packages/core/package.json && git add -A && GIT_EDITOR=true git rebase --continue'
  fi
}

# ---- Turborepo's documented publishing script --------------------------------

# Turborepo has no version or publish command. Its "Publishing libraries"
# guide publishes from one root script, `turbo run build && changeset version
# && changeset publish` (lint and test left out, which this fixture has none
# of), with Changesets set to commit what `changeset version` writes. The
# push stays the operator's, as it is under Changesets alone.

# turbo_script <suffix> [<version flag>...]: the script's three commands as
# three steps, stopping where `&&` would. The suffix keeps the step names of a
# later run apart from the first's. Returns non-zero when a command failed.
turbo_script() {
  local suffix=$1
  shift
  step "release:build$suffix" turbo run build
  if [ "${STEP_RC[build$suffix]}" != 0 ]; then
    echo "   turbo run build failed, so the script stops before changeset version"
    return 1
  fi
  step "release:version$suffix" changeset version "$@"
  if [ "${STEP_RC[version$suffix]}" != 0 ]; then
    echo "   changeset version failed, so the script stops before changeset publish"
    return 1
  fi
  step "release:publish$suffix" changeset publish
  [ "${STEP_RC[publish$suffix]}" = 0 ]
}

# turbo_rerun <suffix>: the script run again once the fault is gone, the one
# publishing command Turborepo documents. Changesets' `changeset version`
# exits 1 when no changeset is pending, so a script whose earlier run already
# versioned stops there and publishes nothing. What the stopped script did not
# reach is then run on its own: `changeset publish`, which publishes whatever
# the registry is missing and is Changesets' documented recovery. The push,
# which neither tool makes, is the caller's.
turbo_rerun() {
  local suffix=$1
  if ! turbo_script "$suffix" && [ "${STEP_RC[version$suffix]:-}" = 1 ] &&
    grep -q 'No unreleased changesets found' "$OUT/step-version$suffix.log"; then
    echo "   the script stopped at changeset version with nothing to version; changeset publish runs alone"
    step "release:publish-alone$suffix" changeset publish
  fi
}

# ---- what a tool plans next -----------------------------------------------

# The JSON objects of a dispat log, one per line. A line that is not one is
# skipped rather than failing the question asked of the others.
json_lines() { jq -cR 'fromjson? | objects' "$1"; }

# The packages a dispat status step plans, sorted and space-ended: every
# package whose plan line carries a bump.
planned() { json_lines "$OUT/step-$1.log" | jq -r 'select(has("bump")) | .package' | sort | tr '\n' ' '; }

# The packages a lerna step listed, one per line: `lerna changed` prints every
# package on a line of its own and everything else behind a `lerna` prefix.
lerna_listed() { grep -v '^lerna' "$1" | awk 'NF { print $1 }'; }

# The packages a changesets status step would bump, one per line, from the
# `  - <package> -> <version>` rows its verbose listing prints under each bump
# type.
changesets_listed() { sed -nE 's/^[[:space:]]+- ([a-z][a-z0-9-]*) -> [0-9].*$/\1/p' "$1"; }

# The packages an nx step would version, one per line, from the line nx prints
# for every manifest it writes (or would write, under --dry-run).
nx_listed() { sed -nE 's/^([a-z][a-z0-9-]*) .*New version [0-9]+\.[0-9]+\.[0-9]+.*$/\1/p' "$1" | sort -u; }

# plan_is_empty <query step>: the tool's own answer, read from that step,
# that it would release nothing next. Each tool says it its own way: dispat
# exits 3 from `status --require-release`, `lerna changed` exits 1 and lists
# no package, nx writes no new version, and changesets lists no package to
# bump. Turborepo's flow plans through Changesets and answers the same way.
plan_is_empty() {
  local log=$OUT/step-$1.log
  case "$TOOL" in
    dispat) [ "${STEP_RC[$1]:-}" = 3 ] ;;
    lerna) [ "${STEP_RC[$1]:-}" = 1 ] && [ -z "$(lerna_listed "$log")" ] ;;
    nx) ! grep -q 'New version' "$log" ;;
    changesets|turbo) [ -z "$(changesets_listed "$log")" ] ;;
    *) return 1 ;;
  esac
}

# plan_names <query step> <package>: whether that step's plan releases the
# package. dispat's plan is every package whose line carries a bump.
plan_names() {
  local log=$OUT/step-$1.log package=$2
  case "$TOOL" in
    dispat) json_lines "$log" | jq -se --arg p "$package" 'any(.[]; has("bump") and .package == $p)' > /dev/null ;;
    lerna) lerna_listed "$log" | grep -qx "$package" ;;
    nx) nx_listed "$log" | grep -qx "$package" ;;
    changesets|turbo) changesets_listed "$log" | grep -qx "$package" ;;
    *) return 1 ;;
  esac
}

# The query steps of the catch-up phase, in order: the first is the plan the
# catch-up started from, the last is the tool's next plan once it finished.
catch_up_queries() {
  jq -r 'select(.phase == "catch-up" and .kind == "query") | .step' "$OUT/steps.jsonl"
}

# recovery_summary: the catch-up phase in four numbers, written to
# recovery.json and printed, or nothing when no catch-up phase ran.
# lib/recovery.jq does the counting; the one input it cannot read from the
# records is whether the tool's own next plan is empty, which is the tool's
# question and is answered here.
recovery_summary() {
  jq -e -s 'any(.[]; .phase == "catch-up")' "$OUT/steps.jsonl" > /dev/null 2>&1 || return 0
  local final plan_empty=false
  final=$(catch_up_queries | tail -n 1)
  if [ -n "$final" ] && plan_is_empty "$final"; then plan_empty=true; fi
  tail -n 1 "$OUT/observations.jsonl" > "$OUT/last-observation.json"
  jq -s --argjson planEmpty "$plan_empty" --slurpfile last "$OUT/last-observation.json" \
    -f /exp/lib/recovery.jq "$OUT/steps.jsonl" > "$OUT/recovery.json"
  cat "$OUT/recovery.json"
}

# ---- the propagation expectations ------------------------------------------

# One set of sentences for every tool, so four records answer the same
# questions. Only dispat's are expectations that gate a run; the others are
# the same questions asked of a tool that never made these promises.

# first_run_asserts <publishing step> <observation>: the provider shipped, the
# consumer did not, and the tool said the run failed. The step is the command
# of the first run that published.
first_run_asserts() {
  first_run_shipped "$2"
  assert "the first run reported the failure" [ "${STEP_RC[$1]:-0}" != 0 ]
}

# released_with <step> <observation> <jq filter>: the step exited 0 and the
# observation taken after it meets the filter.
released_with() {
  [ "${STEP_RC[$1]:-}" = 0 ] && observed "$2" "$3" > /dev/null
}

# resume_release <file> <jq filter>: the operator lifts a committed hold as a
# manual step of the first phase. The filter reverses the hold's edit, and the
# commit is dated by the fixture's clock one minute after the fix, like
# dispat's own resume.
resume_release() {
  local file=$1 filter=$2 resumed
  resumed="$(( ${EXPERIMENT_EPOCH:-1735689600} + 60 * 3 )) +0000"
  # shellcheck disable=SC2016 # the inner shell expands its own arguments
  step manual:resume env GIT_AUTHOR_DATE="$resumed" GIT_COMMITTER_DATE="$resumed" \
    bash -c 'jq --indent 1 "$2" "$1" > "$1.resumed" && mv "$1.resumed" "$1" &&
      git commit -qam "chore(release): resume cli" && git push -q origin main' resume "$file" "$filter"
}

# provider_phase_asserts <first step> <observation> <provider observation>:
# the provider's refusal failed the first run and left no release of it, and
# the provider-only run that followed shipped it. The compared tools use
# this helper; dispat retains its lock after an unsettled external upload.
provider_phase_asserts() {
  assert "the first run reported the failure" [ "${STEP_RC[$1]:-0}" != 0 ]
  assert "the provider's refused version is not on the registry" observed "$2" '.packages.core.registry == "1.0.0"'
  assert "the provider shipped in the provider-only run" \
    observed "$3" '.packages.core.registry == "1.0.1" and .packages.core.state == "consistent"'
  if [ "$SCENARIO" = deferred-build ]; then
    # The gate holds the refusal until cli's build output exists, and gives up
    # after GATE_TIMEOUT; which of the two happened is the proxy's log line.
    assert "the provider was refused after cli had built" \
      grep -qE "^failproxy: DENY PUT [^ ]+ \\(package core\\) after " /registry/failproxy.log
  fi
}

# first_run_shipped <observation>: the two halves of a first run that left a
# consumer behind its provider, for the cells whose first run has no fault.
first_run_shipped() {
  assert "the provider shipped in the first run" observed "$1" '.packages.core.registry == "1.0.1"'
  assert "the consumer did not ship in the first run" observed "$1" '.packages.cli.registry == "1.0.0"'
}

# catch_up_asserts <version>: what finishing the release took. The version is
# the one the consumer was first planned at, which is what it is owed.
catch_up_asserts() {
  local planned=$1 first
  first=$(catch_up_queries | head -n 1)
  recovery_summary > /dev/null
  assert "the plan before the catch-up named the owed consumer" plan_names "$first" cli
  assert "the catch-up took one run" jq -e '.runs == 1' "$OUT/recovery.json"
  assert "the catch-up took no manual step" jq -e '.manualCommands == 0' "$OUT/recovery.json"
  # shellcheck disable=SC2016 # $v is jq's own variable
  assert "the consumer shipped at the version first planned" \
    jq -e --arg v "$planned" '.packages.cli.registry == $v' "$OUT/last-observation.json"
  assert "the provider was published once" [ "$(proxy_uploads core '2[0-9][0-9]')" = 1 ]
  assert "the release converged" jq -e '.converged' "$OUT/recovery.json"
}

# orphan_asserts <publish-step>: the three expectations the orphan experiment
# holds every compared tool to. Stated once, because the same three sentences
# in three files drift into three different sentences.
orphan_asserts() {
  local publish=$1
  assert "the refused run exited non-zero" [ "${STEP_RC[$publish]}" != 0 ]
  assert "the refused package carries no tag for an unpublished version" \
    observed after-refusal '.packages.cli.state != "orphan"'
  assert "the recovery published the refused package" \
    observed after-recovery '.packages.cli.registry == "1.0.1"'
}

# ---- the verdict ----------------------------------------------------------

# assert <name> <command...>: an expectation about the state, recorded either
# way. The verdict fails when any expectation does, and run.sh turns that
# into the exit code for the tool the expectations are about.
#
# The command's own output is kept rather than discarded: an expectation that
# fails because jq could not parse a file said so, once, into /dev/null.
declare -a CHECKS
ASSERTS=0
assert() {
  local name=$1; shift
  ASSERTS=$((ASSERTS + 1))
  local log=$OUT/assert-$ASSERTS.log
  if "$@" > "$log" 2>&1; then
    CHECKS+=("$(jq -nc --arg s "$name" '{check: $s, ok: true}')")
    echo "   ok    $name"
  else
    CHECKS+=("$(jq -nc --arg s "$name" '{check: $s, ok: false}')")
    echo "   FAIL  $name"
    tail -n 8 "$log" | sed 's/^/         | /'
  fi
}

# observed <label> <jq filter>: true when the filter holds on that observation.
observed() { jq -e "$2" "$OUT/observe-$1.json"; }

# validate_records: every line-oriented record this run wrote is one JSON
# object per line, or the run failed.
#
# This is a check on the harness rather than on the tool, which is why it is
# not an expectation: a record nobody can parse is not a record, and every
# reader downstream (the report, the summary, the page) would report its
# absence as a tool that did nothing. It exists because the shim's own logger
# once handed git's arguments to `jq --args`, which parsed `-C` as a colour
# flag and refused `-m` outright, so the calls that mattered most were the
# ones missing from the log.
validate_records() {
  local f
  for f in "$OUT/steps.jsonl" "$OUT/observations.jsonl" "$OUT/git-calls.log"; do
    [ -s "$f" ] || continue
    python3 -c 'import json, sys
path = sys.argv[1]
for n, line in enumerate(open(path), 1):
    if not line.strip():
        continue
    try:
        json.loads(line)
    except ValueError as e:
        raise SystemExit(f"{path}:{n} is not one JSON object on one line: {e}")' "$f" || {
      echo "the records are not readable; the run is not a record"
      exit 1
    }
  done
}

# keep_registry_logs: verdaccio's own log and the fault proxy's decision log,
# copied into the record. Without them a question about what the registry did
# (which request was denied, what a retry got, whether the proxy answered at
# all) can only be asked by running the cell again.
keep_registry_logs() {
  mkdir -p "$OUT/registry"
  cp /registry/verdaccio.log /registry/failproxy.log "$OUT/registry/" 2>/dev/null || true
}

# validate_timing: a timing cell timed every task of its release, or the run
# failed. A shipped package without a build or an accepted upload in the
# records, a record of a package outside the graph, and a record that
# straddles the release's span are each the fixture's or the proxy's failure
# to record, and figures summed over them would read as the tool's.
validate_timing() {
  [ "$EXPERIMENT" = timing ] || return 0
  jq -e '.untimed == [] and .unknown == [] and .straddling == 0' "$OUT/timing.json" > /dev/null 2>&1 || {
    jq -r '"untimed: \(.untimed), outside the graph: \(.unknown), straddling the release: \(.straddling)"' \
      "$OUT/timing.json" 2>/dev/null || true
    echo "the timing records do not cover the release; the run is not a record"
    exit 1
  }
}

# validate_fault: the fault this run armed happened, or the run failed.
#
# A check on the harness rather than on the tool, for the reason
# validate_records is one: a cell whose fault never fired recorded a tool
# releasing without a fault, and every reader downstream would read its row
# as the tool's answer to a fault it was never given.
validate_fault() {
  if ! fault_fired; then
    echo "the injected $FAULT fault never fired; the run is not a record"
    exit 1
  fi
  [ -z "$FAULT" ] || echo "   the injected $FAULT fault fired"
}

verdict() {
  keep_registry_logs
  validate_records
  validate_fault
  validate_timing
  local checks recovery
  if [ "${#CHECKS[@]}" -eq 0 ]; then
    # A protocol that recorded nothing has not passed. The empty array read as
    # "no failures" is how a run that fell over before its first expectation
    # reported that everything held.
    checks=$(jq -nc '[{check: "no expectations were recorded", ok: false}]')
  else
    checks=$(printf '%s\n' "${CHECKS[@]}" | jq -s '.')
  fi
  # Present only when a catch-up phase ran, so a protocol that measures none
  # writes the verdict every earlier record has.
  recovery=$(recovery_summary)
  # The plan and the figures, present only in the cells that measure them.
  local plan=null timing=null
  [ -s "$OUT/plan.json" ] && plan=$(jq -c . "$OUT/plan.json")
  [ -s "$OUT/timing.json" ] && timing=$(jq -c . "$OUT/timing.json")
  jq -n --arg experiment "$EXPERIMENT" --arg tool "$TOOL" --arg scenario "$SCENARIO" \
        --arg dispat "$(dispat_version)" \
        --arg binaryId "${EXPERIMENTS_DISPAT_BINARY_ID:-unknown}" \
        --arg binarySha256 "$(cat /etc/dispat-experiments-binary.sha256 2>/dev/null || echo unknown)" \
        --argjson checks "$checks" \
        --argjson recovery "${recovery:-null}" \
        --argjson plan "$plan" --argjson timing "$timing" \
        --slurpfile steps "$OUT/steps.jsonl" \
        '{experiment: $experiment, tool: $tool, scenario: $scenario, dispat: $dispat,
          binaryId: $binaryId,
          binarySha256: $binarySha256,
          steps: $steps, checks: $checks,
          passed: ([$checks[] | select(.ok == false)] | length == 0)}
         + (if $recovery == null then {} else {recovery: $recovery} end)
         + (if $plan == null then {} else {plan: $plan} end)
         + (if $timing == null then {} else {timing: $timing} end)' > "$OUT/verdict.json"
  finalize_measurement 0 || return 1
  if [ -n "$recovery" ]; then
    jq -r '.recovery | "CATCH-UP: \(.runs) run(s), \(.releaseCommands) release and \(.manualCommands) manual command(s), " +
           (if .converged then "converged" else "did not converge" end)' "$OUT/verdict.json"
  fi
  jq -r 'if .passed then "VERDICT: all expectations hold" else "VERDICT: " + ([.checks[] | select(.ok == false) | .check] | join("; ")) end' "$OUT/verdict.json"
}
