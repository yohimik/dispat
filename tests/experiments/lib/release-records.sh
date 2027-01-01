#!/bin/sh
set -eu

operation=$1

# Only the published campaign uses the bounded release-runner settings.
# The same effective inputs go into prepare's fingerprints and each sweep.
export EXPERIMENTS_BUILD_WORKLOAD=${EXPERIMENTS_BUILD_WORKLOAD-llvm}
export EXPERIMENTS_BUILD_PROFILE=${EXPERIMENTS_BUILD_PROFILE-smoke}
export EXPERIMENTS_BUILD_TIMEOUT=${EXPERIMENTS_BUILD_TIMEOUT-40m}
export EXPERIMENTS_BUILD_JOBS=${EXPERIMENTS_BUILD_JOBS-2}
export EXPERIMENTS_BUILD_CPUS=${EXPERIMENTS_BUILD_CPUS-4}
export EXPERIMENTS_BUILD_REPETITIONS=${EXPERIMENTS_BUILD_REPETITIONS-1}
export EXPERIMENTS_MODES_REPETITIONS=${EXPERIMENTS_MODES_REPETITIONS-3}
# EXPERIMENTS_DISPAT_VERSION names the Alpine package tag. The service
# package has its own version and publishes the executable's digest.
case "$operation" in
  prepare|release|modes|builds|seal)
    service_version=${DISPAT_WORKSPACE_DISPAT_VERSION:?DISPAT_WORKSPACE_DISPAT_VERSION is required}
    service_sha256=${DISPAT_OUTPUT_EXPERIMENTS_SERVICE_SHA256:-}
    ;;
esac
case "$operation" in
  prepare|release|modes|builds)
    export EXPERIMENTS_DISPAT_VERSION=${DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION:?DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION is required}
    ;;
esac
case "$operation" in
  prepare|builds)
    : "${EXPERIMENTS_BUILD_WORKLOAD:?EXPERIMENTS_BUILD_WORKLOAD is required}"
    : "${EXPERIMENTS_BUILD_PROFILE:?EXPERIMENTS_BUILD_PROFILE is required}"
    : "${EXPERIMENTS_BUILD_TIMEOUT:?EXPERIMENTS_BUILD_TIMEOUT is required}"
    : "${EXPERIMENTS_BUILD_JOBS:?EXPERIMENTS_BUILD_JOBS is required}"
    : "${EXPERIMENTS_BUILD_CPUS:?EXPERIMENTS_BUILD_CPUS is required}"
    : "${EXPERIMENTS_BUILD_REPETITIONS:?EXPERIMENTS_BUILD_REPETITIONS is required}"
    ;;
esac
case "$operation" in
  prepare|modes)
    : "${EXPERIMENTS_MODES_REPETITIONS:?EXPERIMENTS_MODES_REPETITIONS is required}"
    ;;
esac

ROOT=$(git rev-parse --show-toplevel)
version=${DISPAT_NEW_VERSION:?the planned experiments version is required}
case "$version" in
  ''|*[!0-9A-Za-z.-]*) echo "invalid planned experiments version" >&2; exit 2 ;;
esac
directory="$ROOT/coverage/experiment-releases/$version"
experiment_cli="$ROOT/packages/docs/plugins/experiment-records/cli.mjs"
package_exec() {
  dispat exec "$1" --for pkg:experiments --in pkg:experiments
}
records() {
  command=$1
  shift
  case "$command" in
    prepare) set -- "$@" "$service_version" "$service_sha256" ;;
    ready|stage|seal)
      set -- "$@" "$service_version" "$service_sha256"
      if [ -z "$service_sha256" ]; then set -- "$@" --resolve-published; fi
      ;;
  esac
  node "$experiment_cli" "$command" "$version" "$@"
}
inspection() {
  docker image inspect --format "$1" "$2"
}

binary_from() {
  checksum=$(docker run --rm --entrypoint sha256sum "$1" /usr/local/bin/dispat) || return 1
  printf '%s\n' "${checksum%% *}"
}

case "$operation" in
  prepare)
    service_sha256=$(node "$(dirname "$0")/service-digest.mjs" "$service_version")
    alpine="yohimik/dispat-alpine:$EXPERIMENTS_DISPAT_VERSION"
    docker pull --platform linux/amd64 "$alpine"
    image=$(inspection '{{.Id}}' "$alpine")
    platform=$(inspection '{{.Os}}/{{.Architecture}}' "$image")
    [ "$platform" = linux/amd64 ] ||
      { echo "expected a linux/amd64 Alpine image, got $platform" >&2; exit 1; }
    shipped=$(binary_from "$image")
    [ -n "$service_sha256" ] && [ "$shipped" = "$service_sha256" ] ||
      { echo "Alpine $EXPERIMENTS_DISPAT_VERSION executable SHA-256 $shipped differs from dispat-linux-amd64 for service $service_version (SHA-256 $service_sha256)" >&2; exit 1; }
    harness_commit=${GITHUB_SHA:-$(git rev-parse HEAD)}
    decisions=$(records prepare "$ROOT" "$directory" "${DISPAT_OLD_VERSION:?the previous experiments version is required}" \
      "$EXPERIMENTS_DISPAT_VERSION" "$image" "$platform" "${EXPERIMENTS_RUNNER_LABEL:-github-hosted-ubuntu-latest}" "$harness_commit")
    printf '%s\n' "$decisions"
    if printf '%s\n' "$decisions" | grep -q ' measure$'; then
      package_exec build
      current=$(inspection '{{.Id}}' "$alpine")
      [ "$current" = "$image" ] || { echo "Alpine image changed while preparing experiment campaigns" >&2; exit 1; }
      prepared=$(inspection '{{.Id}}' dispat-experiments)
      measured=$(binary_from "$prepared")
      [ "$measured" = "$service_sha256" ] ||
        { echo "the experiments image built on Alpine $EXPERIMENTS_DISPAT_VERSION has executable SHA-256 $measured, expected dispat-linux-amd64 for service $service_version (SHA-256 $service_sha256)" >&2; exit 1; }
      printf 'EXPERIMENTS_COMMON_IMAGE_ID=%s\n' "$prepared" >> "$DISPAT_OUTPUT"
    fi
    printf 'EXPERIMENTS_SERVICE_SHA256=%s\n' "$service_sha256" >> "$DISPAT_OUTPUT"
    ;;
  release|modes|builds)
    status=0
    records ready "$directory" "$operation" || status=$?
    case "$status" in
      0) exit 0 ;;
      3) ;;
      *) exit "$status" ;;
    esac
    export EXPERIMENTS_PREPARED_IMAGE_ID=${DISPAT_OUTPUT_EXPERIMENTS_COMMON_IMAGE_ID:?the common experiment image was not prepared}
    mkdir -p "$directory"
    EXPERIMENTS_ARTIFACTS=$(mktemp -d "$directory/$operation.XXXXXXXX")
    export EXPERIMENTS_ARTIFACTS
    trap 'status=$?; if [ "$status" -ne 0 ]; then
      printf "{\"campaign\":\"%s\",\"exit\":%s}\n" "$operation" "$status" > "$directory/failure-$operation.json"
    fi' EXIT
    case "$operation" in
      release)
        expected=$(package_exec cells | awk 'NF == 2 { print $1 "-" $2 } NF == 3 { print $1 "-" $3 "-" $2 }')
        sweep=experiments
        image=dispat-experiments
        cell_pattern='*'
        cell_output=REPORT_EXPERIMENTS
        ;;
      modes)
        expected=$(package_exec mode-cells | awk 'NF == 2 { print $1 ":" $2 }')
        sweep=mode-experiments
        image=dispat-experiments-modes
        cell_pattern='modes-*'
        cell_output=REPORT_MODE_EXPERIMENTS
        ;;
      builds)
        expected=$(package_exec build-cells | awk -v repetitions="$EXPERIMENTS_BUILD_REPETITIONS" \
          'NF == 2 { for (r = 1; r <= repetitions; r++) print $1 ":" $2 ":" r }')
        sweep=build-experiments
        image="dispat-experiments-$EXPERIMENTS_BUILD_WORKLOAD"
        cell_pattern="$EXPERIMENTS_BUILD_WORKLOAD-*"
        cell_output=REPORT_BUILD_EXPERIMENTS
        ;;
    esac
    alpine="yohimik/dispat-alpine:$EXPERIMENTS_DISPAT_VERSION"
    case "$operation" in
      release) printf 'running the release experiments against %s\n' "$alpine" ;;
      modes) printf 'running the mode experiments against %s\n' "$alpine" ;;
      builds) printf 'running the %s %s build experiments against %s\n' \
        "$EXPERIMENTS_BUILD_WORKLOAD" "$EXPERIMENTS_BUILD_PROFILE" "$alpine" ;;
    esac
    started=$(date -u +%FT%TZ)
    campaign_status=0
    package_exec "$sweep" || campaign_status=$?
    if [ "$operation" = release ]; then
      package_exec summary || true
    fi
    # Export an inventory for diagnostics even when the campaign fails. The
    # archive writer below is reached only after a successful sweep.
    cells=$(find "$EXPERIMENTS_ARTIFACTS" -mindepth 2 -maxdepth 2 -type f \
      -path "$EXPERIMENTS_ARTIFACTS/$cell_pattern/verdict.json" \
      | sed 's|/verdict\.json$||; s|.*/||' \
      | awk '/^[a-z0-9][a-z0-9_-]*$/' \
      | LC_ALL=C sort \
      | paste -sd ' ' -)
    output_status=0
    printf '%s=%s\n' "$cell_output" "$cells" >> "$DISPAT_OUTPUT" || output_status=$?
    if [ "$operation" = release ]; then
      printf 'REPORT_EXPERIMENTS_VERSION=%s\n' "$EXPERIMENTS_DISPAT_VERSION" >> "$DISPAT_OUTPUT" || output_status=$?
    fi
    [ "$campaign_status" -eq 0 ] || exit "$campaign_status"
    [ "$output_status" -eq 0 ] || exit "$output_status"
    records stage "$directory" "$operation" "$EXPERIMENTS_ARTIFACTS" "$(inspection '{{.Id}}' "$image")" \
      "$started" "$(date -u +%FT%TZ)" "$expected"
    ;;
  seal)
    paths=$(records seal "$directory")
    printf 'DISPAT_EXPORT_GITHUB=%s\n' "$paths" >> "$DISPAT_OUTPUT"
    ;;
  verify)
    records compare "$directory/assets"
    ;;
  publish)
    [ "${DISPAT_STAGE:-}" = publish ] || { echo "experiment records publish only in a release" >&2; exit 2; }
    status=0
    records compare "$directory/assets" || status=$?
    case "$status" in
      0) echo "experiment release $version already has the verified assets"; exit 0 ;;
      3|4) ;;
      *) exit "$status" ;;
    esac
    dispat changelog --ignore-errors=false
    dispat commit --tag --push
    dispat github --ignore-errors=false
    records compare "$directory/assets"
    ;;
  *)
    echo "unknown experiment record stage: $operation" >&2
    exit 2
    ;;
esac
