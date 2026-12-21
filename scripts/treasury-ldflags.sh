#!/bin/sh
# The linker flag that stamps dispat's treasury wallet into a release binary.
#
# DISPAT_TREASURY is the wallet's address, from the release workflow's secret
# of the same name. Set: the address is checked (0x and 40 hexadecimal digits,
# not the zero address) and the -X flag naming internal/sonic.buildTreasury is
# printed on stdout. Unset or empty: nothing is printed and the build is the
# build every local run and every fork makes. A malformed value fails here,
# before anything compiles, so a typo in the secret cannot ship.
# DISPAT_TREASURY_REQUIRED non-empty makes an empty DISPAT_TREASURY fail too:
# the upstream release sets it, so a missing secret cannot ship unstamped
# binaries, while a fork releases without a treasury.
#
# The address itself is never printed: stderr says only whether it is set.
set -eu

treasury_symbol=github.com/yohimik/dispat/services/dispat/internal/sonic.buildTreasury
treasury=${DISPAT_TREASURY:-}
required=${DISPAT_TREASURY_REQUIRED:-}

if [ -z "$treasury" ] && [ -n "$required" ]; then
  echo "DISPAT_TREASURY_REQUIRED is set but DISPAT_TREASURY is empty: this release must carry the treasury wallet" >&2
  exit 1
fi
if [ -z "$treasury" ]; then
  echo "treasury wallet: not set" >&2
  exit 0
fi

case "$treasury" in
  0x0000000000000000000000000000000000000000)
    echo "DISPAT_TREASURY is the zero address; set the treasury wallet's address or leave the variable empty" >&2
    exit 1 ;;
esac
if [ "${#treasury}" -ne 42 ] || ! printf '%s\n' "$treasury" | grep -Eq '^0x[0-9a-fA-F]{40}$'; then
  echo "DISPAT_TREASURY is not an address (0x and 40 hexadecimal digits); the value is not shown" >&2
  exit 1
fi

echo "treasury wallet: set" >&2
printf '%s\n' "-X $treasury_symbol=$treasury"
