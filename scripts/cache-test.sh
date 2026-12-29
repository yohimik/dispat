#!/bin/sh
set -eu
root=${1:-$(git rev-parse --show-toplevel)}
dockerfile=$root/Dockerfile.gotest

# TEST_COMMIT must not enter the shared base or any test layer before the
# command it certifies. This static contract protects the cross-commit cache
# boundary; the Docker build probe exercises the same ordering by hand.
base=$(sed -n '/^FROM golang:.* AS base$/,/^FROM base AS deps$/p' "$dockerfile")
printf '%s\n' "$base" | grep -q TEST_COMMIT && { echo 'TEST_COMMIT invalidates the shared base' >&2; exit 1; }
for name in ccme config manifest models scanner writer tools dispat integration; do
  stage_name=$name
  [ "$name" = integration ] && stage_name='integration-normal'
  section=$(sed -n "/ AS test-$stage_name\$/,/^FROM .* AS /p" "$dockerfile")
  run=$(printf '%s\n' "$section" | grep -n 'go run github.com/yohimik/dispat/tools/testreport test' | head -1 | cut -d: -f1)
  arg=$(printf '%s\n' "$section" | grep -n '^ARG TEST_COMMIT$' | head -1 | cut -d: -f1)
  stamp=$(printf '%s\n' "$section" | grep -n "$name.commit" | tail -1 | cut -d: -f1)
  if ! { [ -n "$run" ] && [ -n "$arg" ] && [ -n "$stamp" ] &&
    [ "$run" -lt "$arg" ] && [ "$arg" -lt "$stamp" ]; }; then
    echo "test-$stage_name does not measure before its commit attestation" >&2
    exit 1
  fi
done

# Race runs have independent testreport logs, including child race reports
# from the integration harness. They do not produce coverage profiles or
# commit stamps; only the normal run's measured profile is attested above.
for name in ccme config manifest models scanner writer tools dispat integration; do
  section=$(sed -n "/ AS test-$name-race\$/,/^FROM .* AS /p" "$dockerfile")
  export_section=$(sed -n "/ AS export-$name-race\$/,/^FROM .* AS /p" "$dockerfile")
  if ! printf '%s\n' "$section" | grep -q "testreport test $name-race" ||
    printf '%s\n' "$section" | grep -Eq '(^ARG TEST_COMMIT$|[.]commit|-coverprofile=)' ||
    ! printf '%s\n' "$export_section" | grep -q "COPY --from=test-$name-race /src/coverage/testlog/$name-race.json /testlog/$name-race.json" ||
    printf '%s\n' "$export_section" | grep '^COPY ' | grep -Eq '([.]commit|[.]out)'; then
    echo "test-$name-race must export only its independent race log" >&2
    exit 1
  fi
done

# The integration suite's key is the production code, not the checkout: its
# source stage takes pkg and services/dispat only from the pruned stage, never
# from the context and never through src-dispat, and the prune removes the
# unit tests. A unit-test or changelog commit then replays the suite. The one
# file it names under services/dispat is the release Dockerfile, which the
# harness reads to hold the TinyGo fixture stage to its version list.
stage() { sed -n "/^FROM .* AS $1\$/,/^FROM .* AS /p" "$dockerfile" | sed '$d'; }
integration=$(stage src-integration)
printf '%s\n' "$integration" | head -1 | grep -q '^FROM runner AS src-integration$' ||
  { echo 'src-integration must build on runner, not on a stage that copies the checkout' >&2; exit 1; }
if printf '%s\n' "$integration" | grep '^COPY' | grep -v -- '--from=src-production' |
  grep -v ' services/dispat/Dockerfile ./services/dispat/Dockerfile$' |
  grep -Eq '[[:space:]](\./)?(pkg|services/dispat)(/|[[:space:]])'; then
  echo 'src-integration copies pkg or services/dispat from the build context' >&2
  exit 1
fi
for tree in pkg services/dispat; do
  printf '%s\n' "$integration" | grep -q "^COPY --from=src-production .* /src/$tree ./$tree\$" ||
    { echo "src-integration does not take $tree from src-production" >&2; exit 1; }
done
for pruned in src-production tools-production; do
  printf '%s\n' "$(stage "$pruned")" | grep -q "find .*-name '\*_test.go'.*-delete" ||
    { echo "$pruned does not delete the *_test.go files" >&2; exit 1; }
done
stage runner | grep -q '^COPY --from=tools-production ' ||
  { echo 'runner does not take the tooling from tools-production' >&2; exit 1; }

assert_cache_settings() {
  actual=$(awk -v script="    $1:" '
    /^    [^ ]/ { selected = ($0 == script) }
    selected && /^        cache(From|To): / {
      sub(/^        /, "")
      print
    }
  ' "$2")
  if [ "$actual" != "$3" ]; then
    printf '%s\n' "$2: $1 cache settings were:" "$actual" >&2
    exit 1
  fi
}

# Both combined entrypoints assemble the existing normal and race results.
# Keep the leaf writes at full depth so a fresh builder can read those stages.
combined_imports='cacheFrom: ["type=gha,scope=gotest-integration-normal", "type=gha,scope=gotest-integration-race"]'
assert_cache_settings tests:integration "$root/services/dispat/dispat.yaml" "$combined_imports"
assert_cache_settings tests "$root/tests/integration/dispat.yaml" "$combined_imports"
for lane in normal race; do
  lane_script=test:integration
  [ "$lane" = race ] && lane_script=test:race
  assert_cache_settings "$lane_script" "$root/tests/integration/dispat.yaml" \
    "cacheFrom: [\"type=gha,scope=gotest-integration-$lane\"]
cacheTo: [\"type=gha,scope=gotest-integration-$lane,mode=max\"]"
done

flags=$(GITHUB_ACTIONS=true GITHUB_SHA=commit sh "$root/scripts/buildx-cache.sh" measured gotest-a gotest-b)
case "$flags" in
  *'--build-arg TEST_COMMIT=commit'*'--cache-from type=gha,scope=measured'*'--cache-from type=gha,scope=gotest-a'*'--cache-from type=gha,scope=gotest-b'*'--cache-to type=gha,scope=measured,mode=max'*) ;;
  *) echo "aggregate cache flags are incomplete: $flags" >&2; exit 1 ;;
esac
# Exercise the actual docs script's Docker arguments with its tool replaced.
record_measured_args() (
  cd "$root/packages/docs"
  {
    cat <<'EOF'
docker() { printf '%s\n' "$@"; exit 0; }
EOF
    awk '
      /^  test-report: \|$/ { selected = 1; next }
      selected && /^  [^ ]/ { exit }
      selected { sub(/^    /, ""); print }
    ' dispat.yaml
  } | GITHUB_ACTIONS="$1" GITHUB_SHA=commit sh -e
)
flags=$(record_measured_args true)
writers=$(printf '%s\n' "$flags" | awk '/^--cache-to$/ { getline; print }')
readers=$(printf '%s\n' "$flags" | awk '/^--cache-from$/ { getline; print }' | LC_ALL=C sort)
expected_readers=$(
  {
    printf 'type=gha,scope=%s\n' measured gotest-integration gotest-integration-normal gotest-integration-race
    for module in ccme config manifest models scanner writer tools dispat; do
      printf 'type=gha,scope=gotest-%s\ntype=gha,scope=gotest-%s-race\n' "$module" "$module"
    done
  } | LC_ALL=C sort
)
if [ "$writers" != 'type=gha,scope=measured,mode=min' ] || [ "$readers" != "$expected_readers" ]; then
  printf '%s\n' 'docs measurement cache imports or final-stage export differ' "$flags" >&2
  exit 1
fi
flags=$(record_measured_args false)
if printf '%s\n' "$flags" | grep -q '^--cache-'; then
  echo 'local docs measurement received Actions cache flags' >&2
  exit 1
fi

# Report and fragment assembly can read the Go layers exported by repo-checks.
for entry in test-report:report export-badge:badge \
  "collect-fragment:test-fragment-\$DISPAT_TEST_LANE" test-fragment-merge:test-fragments; do
  script=${entry%%:*}
  scope=${entry#*:}
  assert_cache_settings "$script" "$root/dispat.yaml" \
    "cacheFrom: [\"type=gha,scope=$scope\", \"type=gha,scope=repo-checks\"]
cacheTo: [\"type=gha,scope=$scope,mode=min\"]"
done
assert_cache_settings repo-checks "$root/tools/dispat.yaml" \
  'cacheFrom: ["type=gha,scope=repo-checks"]
cacheTo: ["type=gha,scope=repo-checks,mode=max"]'
assert_cache_settings chain-tests "$root/dispat.yaml" \
  'cacheFrom: ["type=gha,scope=chain"]
cacheTo: ["type=gha,scope=chain,mode=max"]'
echo 'Docker cache layout passed'
