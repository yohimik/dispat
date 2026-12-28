#!/bin/sh
set -eu

lib=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
bin="$work/bin"
mkdir "$bin"

awk '
  /^  summary: \|$/ { script = 1; next }
  script && !/^    / { exit }
  script { print substr($0, 5) }
' "$lib/../dispat.yaml" > "$work/summary.sh"
test -s "$work/summary.sh"

cat > "$bin/git" <<'STUB'
#!/bin/sh
set -eu
[ "$*" = "rev-parse --show-toplevel" ] || exit 91
printf '%s\n' "$MOCK_ROOT"
STUB
cat > "$bin/node" <<'STUB'
#!/bin/sh
set -eu
[ "$1" = "$MOCK_ROOT/packages/docs/plugins/experiment-records/cli.mjs" ] || exit 92
[ "$3" = 0.1.0-rc.2 ] || exit 92
case "$2" in
  ready) exit 3 ;;
  stage)
    printf '%s\n' "$5" > "$MOCK_ROOT/staged"
    ;;
  *) exit 92 ;;
esac
STUB
cat > "$bin/docker" <<'STUB'
#!/bin/sh
set -eu
case "$1" in
  image)
    [ "$2" = inspect ] || exit 93
    printf '%s\n' image-fixture
    ;;
  run)
    [ "$*" = "run --rm --entrypoint testreport -v $EXPERIMENTS_ARTIFACTS:/artifacts:ro dispat-experiments-modes experiments -markdown /artifacts" ] || exit 93
    printf '%s\n' '| release records | orphan-dispat |'
    ;;
  *) exit 93 ;;
esac
STUB
cat > "$bin/dispat" <<'STUB'
#!/bin/sh
set -eu
[ "$1" = exec ] && [ "$3 $4 $5 $6" = "--for pkg:experiments --in pkg:experiments" ] || exit 94
[ "$EXPERIMENTS_DISPAT_VERSION" = 1.11.0-rc.7 ] || exit 94
case "$EXPERIMENTS_ARTIFACTS" in
  "$MOCK_ROOT"/coverage/experiment-releases/0.1.0-rc.2/*) ;;
  *) exit 94 ;;
esac
record_cells() {
  for cell do
    mkdir "$EXPERIMENTS_ARTIFACTS/$cell"
    printf '{}\n' > "$EXPERIMENTS_ARTIFACTS/$cell/verdict.json"
  done
}
case "$2" in
  cells) printf '%s\n' 'orphan dispat' ;;
  build-cells) printf '%s\n' 'dispat compilation' 'nx manual-split' ;;
  mode-cells) printf '%s\n' 'chains dispat' 'ladder nx' 'long lerna' 'skew dispat' ;;
  experiments)
    printf 'experiments %s\n' "$EXPERIMENTS_DISPAT_VERSION" >> "$MOCK_ROOT/delegated"
    record_cells orphan-dispat
    exit "${MOCK_SWEEP_EXIT:-0}"
    ;;
  build-experiments)
    printf 'build-experiments %s\n' "$EXPERIMENTS_DISPAT_VERSION" >> "$MOCK_ROOT/delegated"
    printf '%s %s %s\n' "$EXPERIMENTS_BUILD_WORKLOAD" "$EXPERIMENTS_BUILD_PROFILE" "$EXPERIMENTS_BUILD_TIMEOUT" > "$MOCK_ROOT/settings"
    record_cells llvm-smoke-compilation-dispat-trial-r1 modes-other-cell
    [ "${MOCK_SWEEP_EXIT:-0}" -eq 0 ] || exit "$MOCK_SWEEP_EXIT"
    record_cells llvm-smoke-manual-split-nx-trial-r1
    ;;
  mode-experiments)
    printf 'mode-experiments %s\n' "$EXPERIMENTS_DISPAT_VERSION" >> "$MOCK_ROOT/delegated"
    record_cells modes-skew-dispat-a modes-ladder-nx-b modes-long-lerna-c modes-chains-dispat-d llvm-other-cell
    exit "${MOCK_SWEEP_EXIT:-0}"
    ;;
  summary)
    printf 'summary %s\n' "$EXPERIMENTS_DISPAT_VERSION" >> "$MOCK_ROOT/delegated"
    [ -s "$EXPERIMENTS_ARTIFACTS/orphan-dispat/verdict.json" ] || exit 94
    [ "${MOCK_SUMMARY_EXIT:-0}" -eq 0 ] || exit "$MOCK_SUMMARY_EXIT"
    sh "$MOCK_SUMMARY_SCRIPT"
    ;;
  mode-image) ;;
  *) exit 94 ;;
esac
STUB
chmod 700 "$bin/"*

prepare_fixture() {
  fixture="$work/$1"
  mkdir -p "$fixture/coverage/experiments/stale-cell"
  printf '{}\n' > "$fixture/coverage/experiments/stale-cell/verdict.json"
  campaign_dir="$fixture/coverage/experiment-releases/0.1.0-rc.2"
}

run_stage() {
  wanted=$1
  operation=$2
  shift 2
  result=0
  env -i "PATH=$bin:$PATH" "MOCK_ROOT=$fixture" "MOCK_SUMMARY_SCRIPT=$work/summary.sh" \
    "DISPAT_OUTPUT=$fixture/outputs" "GITHUB_STEP_SUMMARY=$fixture/summary" \
    DISPAT_NEW_VERSION=0.1.0-rc.2 DISPAT_WORKSPACE_DISPAT_VERSION=1.11.0-rc.9 \
    DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION=1.11.0-rc.7 \
    DISPAT_OUTPUT_EXPERIMENTS_COMMON_IMAGE_ID=image-fixture \
    "$@" sh "$lib/release-records.sh" "$operation" > "$fixture/stdout" 2> "$fixture/stderr" || result=$?
  if [ "$wanted" = failure ]; then
    [ "$result" -ne 0 ] && return
  elif [ "$result" -eq "$wanted" ]; then
    return
  fi
  cat "$fixture/stdout" "$fixture/stderr" >&2
  printf 'wanted %s for %s but got %s\n' "$wanted" "$operation" "$result" >&2
  exit 1
}

check_failed_campaign() {
  printf '{"campaign":"%s","exit":%s}\n' "$1" "$2" > "$fixture/expected-failure"
  cmp "$fixture/expected-failure" "$campaign_dir/failure-$1.json"
  test ! -e "$fixture/staged"
  test ! -e "$campaign_dir/assets"
}

standard_image() {
  prepare_fixture standard-image
  run_stage 0 release
  grep -Fx 'running the release experiments against yohimik/dispat-alpine:1.11.0-rc.7' "$fixture/stdout"
  printf 'experiments 1.11.0-rc.7\nsummary 1.11.0-rc.7\n' > "$fixture/expected"
  cmp "$fixture/expected" "$fixture/delegated"
  printf 'REPORT_EXPERIMENTS=orphan-dispat\nREPORT_EXPERIMENTS_VERSION=1.11.0-rc.7\n' > "$fixture/expected"
  cmp "$fixture/expected" "$fixture/outputs"
  test -f "$fixture/coverage/experiments/stale-cell/verdict.json"
  test "$(cat "$fixture/staged")" = release
  printf '%s\n' 'standard image and current cells passed'
}

summary_precedence() {
  for pair in '17 0 17' '0 29 0' '17 29 17'; do
    read -r sweep_exit summary_exit expected_exit <<EOF
$pair
EOF
    prepare_fixture "standard-precedence-$sweep_exit-$summary_exit"
    run_stage "$expected_exit" release "MOCK_SWEEP_EXIT=$sweep_exit" "MOCK_SUMMARY_EXIT=$summary_exit"
    printf 'experiments 1.11.0-rc.7\nsummary 1.11.0-rc.7\n' > "$fixture/expected"
    cmp "$fixture/expected" "$fixture/delegated"
    grep -Fx 'REPORT_EXPERIMENTS=orphan-dispat' "$fixture/outputs"
    if [ "$summary_exit" -eq 0 ]; then
      grep -Fx '| release records | orphan-dispat |' "$fixture/summary"
    fi
    if [ "$expected_exit" -ne 0 ]; then
      check_failed_campaign release "$expected_exit"
    else
      test "$(cat "$fixture/staged")" = release
    fi
  done
  printf '%s\n' 'release failure and summary precedence passed'
}

build_settings() {
  prepare_fixture build-settings
  run_stage 0 builds EXPERIMENTS_BUILD_WORKLOAD=llvm EXPERIMENTS_BUILD_PROFILE=smoke EXPERIMENTS_BUILD_TIMEOUT=35m
  grep -Fx 'running the llvm smoke build experiments against yohimik/dispat-alpine:1.11.0-rc.7' "$fixture/stdout"
  test "$(cat "$fixture/settings")" = 'llvm smoke 35m'
  test "$(cat "$fixture/delegated")" = 'build-experiments 1.11.0-rc.7'
  test "$(cat "$fixture/outputs")" = 'REPORT_BUILD_EXPERIMENTS=llvm-smoke-compilation-dispat-trial-r1 llvm-smoke-manual-split-nx-trial-r1'
  test "$(cat "$fixture/staged")" = builds
  printf '%s\n' 'build workload, image and cell exports passed'
}

build_failure() {
  prepare_fixture build-failure
  run_stage 19 builds MOCK_SWEEP_EXIT=19
  test "$(cat "$fixture/settings")" = 'llvm smoke 40m'
  test "$(cat "$fixture/outputs")" = 'REPORT_BUILD_EXPERIMENTS=llvm-smoke-compilation-dispat-trial-r1'
  check_failed_campaign builds 19
  printf '%s\n' 'failed build status and cell exports passed'
}

missing_build_inputs() {
  for setting in EXPERIMENTS_BUILD_WORKLOAD EXPERIMENTS_BUILD_PROFILE DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION; do
    prepare_fixture "missing-$setting"
    run_stage failure builds "$setting="
    grep -F "$setting is required" "$fixture/stderr"
    test ! -e "$fixture/delegated"
    test ! -e "$fixture/staged"
    test ! -e "$fixture/outputs"
    test ! -e "$campaign_dir"
  done
  printf '%s\n' 'missing build settings and image refused before launching a campaign'
}

mode_failure() {
  prepare_fixture mode-failure
  run_stage 5 modes MOCK_SWEEP_EXIT=5
  test "$(cat "$fixture/delegated")" = 'mode-experiments 1.11.0-rc.7'
  test "$(cat "$fixture/outputs")" = 'REPORT_MODE_EXPERIMENTS=modes-chains-dispat-d modes-ladder-nx-b modes-long-lerna-c modes-skew-dispat-a'
  check_failed_campaign modes 5
  printf '%s\n' 'mode status 5 and all recorded cell exports passed'
}

case "${1:-all}" in
  all)
    standard_image
    summary_precedence
    build_settings
    build_failure
    missing_build_inputs
    mode_failure
    ;;
  standard_image|summary_precedence|build_settings|build_failure|missing_build_inputs|mode_failure)
    "$1"
    ;;
  *) printf 'unknown release records test %s\n' "$1" >&2; exit 2 ;;
esac
