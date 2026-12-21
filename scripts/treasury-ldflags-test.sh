#!/bin/sh
# Tests of treasury-ldflags.sh: malformed values fail without being printed,
# an unset value stamps nothing, and a set value reaches the accessor. The
# last case builds dispat with the flag the script prints and reads the address
# back from `dispat --version --log-level debug`, so a renamed variable or
# package fails here and not after a release shipped an unstamped binary.
set -eu
root=${1:-$(git rev-parse --show-toplevel)}
root=$(cd "$root" && pwd)
script="$root/scripts/treasury-ldflags.sh"
fixture=0x00000000000000000000000000000000000b0001
out=$(mktemp "${TMPDIR:-/tmp}/treasury-ldflags.XXXXXX")
err=$(mktemp "${TMPDIR:-/tmp}/treasury-ldflags.XXXXXX")
trap 'rm -f "$out" "$err"' EXIT
trap 'exit 1' HUP INT TERM

fail() { echo "treasury-ldflags-test: $*" >&2; exit 1; }

for value in \
  00000000000000000000000000000000000b0001 \
  0x0000000000000000000000000000000000b0001 \
  0x000000000000000000000000000000000000b00011 \
  0x00000000000000000000000000000000000b000g \
  " $fixture" \
  "$fixture " \
  0x0000000000000000000000000000000000000000; do
  if DISPAT_TREASURY="$value" sh "$script" > "$out" 2> "$err"; then
    fail "accepted the malformed value \"$value\""
  fi
  [ ! -s "$out" ] || fail "printed a flag for the malformed value \"$value\""
  ! grep -Eq "b0001|b000g" "$err" || fail "printed the malformed value \"$value\""
  echo "ok: refuses \"$value\""
done

DISPAT_TREASURY='' sh "$script" > "$out" 2> "$err" || fail "an empty value failed"
[ ! -s "$out" ] || fail "an empty value printed a flag"
grep -qx "treasury wallet: not set" "$err" || fail "an empty value did not say \"not set\""
(unset DISPAT_TREASURY; sh "$script") > "$out" 2> "$err" || fail "an unset value failed"
[ ! -s "$out" ] || fail "an unset value printed a flag"
echo "ok: no value stamps nothing"

DISPAT_TREASURY=$fixture sh "$script" > "$out" 2> "$err" || fail "a valid value failed"
grep -qx "treasury wallet: set" "$err" || fail "a valid value did not say \"set\""
! grep -q "$fixture" "$err" || fail "printed the address"
flag=$(cat "$out")
binary=$(mktemp -d "${TMPDIR:-/tmp}/treasury-binary.XXXXXX")
trap 'rm -f "$out" "$err"; rm -rf "$binary"' EXIT
CGO_ENABLED=0 go build -C "$root/services/dispat" -ldflags "$flag" -o "$binary/dispat" . \
  || fail "the stamped build failed"
DISPAT_UPDATE_CHECK=false "$binary/dispat" --version --log-level debug > "$out" 2>&1 \
  || { cat "$out" >&2; fail "the stamped binary's --version failed"; }
grep -qix "treasury wallet: $fixture" "$out" \
  || { cat "$out" >&2; fail "the stamped binary does not name the treasury wallet"; }
DISPAT_UPDATE_CHECK=false "$binary/dispat" --version > "$out" 2>&1 || fail "the plain --version failed"
! grep -qi "treasury" "$out" || fail "the plain --version names the treasury wallet"
echo "ok: a stamped binary names the treasury wallet in a verbose --version"
