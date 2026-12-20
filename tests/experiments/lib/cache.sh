#!/bin/sh
# Runtime validation for persisted experiment campaigns. The caller supplies
# the canonical, newline-separated cell ids produced by the current config.
# Only the release experiments' campaign is cached.

experiment_cache_valid() {
  artifacts=$1 image=$2 expected=$3
  manifest=$artifacts/.cache-manifest.json
  expected_json=$(printf '%s\n' "$expected" | jq -Rsc 'split("\n") | map(select(length > 0))')
  jq -e --arg image "$image" --argjson cells "$expected_json" \
    '.schema == 1 and .image == $image and .cells == $cells' "$manifest" >/dev/null 2>&1 || return 1

  # The build and mode campaigns write their cells into the same folder and
  # are measured again by every release, so their folders are not this
  # campaign's cells and neither make nor break its reuse.
  actual=$(find "$artifacts" -mindepth 2 -maxdepth 2 -name verdict.json -exec dirname {} \; \
    | while IFS= read -r dir; do basename "$dir"; done \
    | grep -v -e '^llvm-' -e '^linux-kernel-' -e '^modes-' | sort)
  [ "$actual" = "$expected" ] || return 1
  while IFS= read -r cell; do
    [ -s "$artifacts/$cell.log" ] &&
      jq -e 'type == "object" and (.passed | type == "boolean")' \
        "$artifacts/$cell/verdict.json" >/dev/null 2>&1 &&
      jq -e -s 'length > 0 and all(.[]; type == "object")' \
        "$artifacts/$cell/observations.jsonl" >/dev/null 2>&1 || return 1
    case "$cell" in
      *-dispat) jq -e '.passed == true' "$artifacts/$cell/verdict.json" >/dev/null 2>&1 || return 1 ;;
    esac
  done <<EOF
$expected
EOF
}

experiment_cache_write() {
  artifacts=$1 image=$2 expected=$3
  cells=$(printf '%s\n' "$expected" | jq -Rsc 'split("\n") | map(select(length > 0))')
  jq -n --arg image "$image" --argjson cells "$cells" \
    '{schema: 1, image: $image, cells: $cells}' > "$artifacts/.cache-manifest.json"
}
