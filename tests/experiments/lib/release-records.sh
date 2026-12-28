#!/bin/sh
set -eu

operation=$1

# Only the published campaign uses the bounded release-runner settings.
# The same effective inputs go into prepare's fingerprints and each sweep.
export EXPERIMENTS_BUILD_WORKLOAD=${EXPERIMENTS_BUILD_WORKLOAD:-llvm}
export EXPERIMENTS_BUILD_PROFILE=${EXPERIMENTS_BUILD_PROFILE:-smoke}
export EXPERIMENTS_BUILD_TIMEOUT=${EXPERIMENTS_BUILD_TIMEOUT:-40m}
export EXPERIMENTS_BUILD_JOBS=${EXPERIMENTS_BUILD_JOBS:-2}
export EXPERIMENTS_BUILD_CPUS=${EXPERIMENTS_BUILD_CPUS:-4}
export EXPERIMENTS_BUILD_REPETITIONS=${EXPERIMENTS_BUILD_REPETITIONS:-1}
export EXPERIMENTS_MODES_REPETITIONS=${EXPERIMENTS_MODES_REPETITIONS:-3}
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
  node "$experiment_cli" "$command" "$version" "$@"
}
inspection() {
  docker image inspect --format "$1" "$2"
}

case "$operation" in
  prepare)
    export EXPERIMENTS_DISPAT_VERSION=${DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION:?the planned Alpine version is required}
    alpine="yohimik/dispat-alpine:$EXPERIMENTS_DISPAT_VERSION"
    docker pull --platform linux/amd64 "$alpine"
    image=$(inspection '{{.Id}}' "$alpine")
    platform=$(inspection '{{.Os}}/{{.Architecture}}' "$alpine")
    harness_commit=${GITHUB_SHA:-$(git rev-parse HEAD)}
    decisions=$(records prepare "$ROOT" "$directory" "${DISPAT_OLD_VERSION:?the previous experiments version is required}" \
      "$EXPERIMENTS_DISPAT_VERSION" "$image" "$platform" "${EXPERIMENTS_RUNNER_LABEL:-github-hosted-ubuntu-latest}" "$harness_commit")
    printf '%s\n' "$decisions"
    if printf '%s\n' "$decisions" | grep -q ' measure$'; then
      package_exec build
      current=$(inspection '{{.Id}}' "$alpine")
      [ "$current" = "$image" ] || { echo "Alpine image changed while preparing experiment campaigns" >&2; exit 1; }
      binary_from() { docker run --rm --entrypoint sha256sum "$1" /usr/local/bin/dispat | cut -d ' ' -f 1; }
      shipped=$(binary_from "$alpine")
      measured=$(binary_from dispat-experiments)
      [ -n "$shipped" ] && [ "$shipped" = "$measured" ] ||
        { echo "the experiments image does not contain the measured Alpine binary" >&2; exit 1; }
      printf 'EXPERIMENTS_COMMON_IMAGE_ID=%s\n' "$(inspection '{{.Id}}' dispat-experiments)" >> "$DISPAT_OUTPUT"
    fi
    ;;
  release|modes|builds)
    status=0
    records ready "$directory" "$operation" || status=$?
    case "$status" in
      0) exit 0 ;;
      3) ;;
      *) exit "$status" ;;
    esac
    export EXPERIMENTS_DISPAT_VERSION=${DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION:?the planned Alpine version is required}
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
        ;;
      modes)
        expected=$(package_exec mode-cells | awk 'NF == 2 { print $1 ":" $2 }')
        sweep=mode-experiments
        image=dispat-experiments-modes
        ;;
      builds)
        expected=$(package_exec build-cells | awk -v repetitions="${EXPERIMENTS_BUILD_REPETITIONS:-1}" \
          'NF == 2 { for (r = 1; r <= repetitions; r++) print $1 ":" $2 ":" r }')
        sweep=build-experiments
        image="dispat-experiments-${EXPERIMENTS_BUILD_WORKLOAD:?the campaign workload is required}"
        ;;
    esac
    started=$(date -u +%FT%TZ)
    package_exec "$sweep"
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
