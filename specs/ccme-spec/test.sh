#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright (c) 2026 yohimik
set -eu

here=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
dispat=${DISPAT_BIN:-$(command -v dispat || true)}
if [ -z "$dispat" ] || [ ! -x "$dispat" ]; then
  echo "native dispat binary is required on PATH or in DISPAT_BIN" >&2
  exit 1
fi
case "$dispat" in
  /*) ;;
  *) dispat=$(CDPATH='' cd -- "$(dirname "$dispat")" && pwd)/$(basename "$dispat") ;;
esac

# The fixtures below are released with this package's own dispat.yaml, whose
# test stage runs this script. The marker turns that stage into a no-op inside
# a fixture, so a fixture release never starts this suite again.
export DISPAT_SPEC_TEST_FIXTURE=1

tmp=$(mktemp -d "${TMPDIR:-/tmp}/ccme-spec-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

# The document itself, before any fixture. Every case below verifies a
# hand-written stand-in for SPEC.md, so a heading the verifier requires can be
# renamed in the real document and nothing here notices: the release then fails
# at its beforeVersion hook, after other packages have already published. The
# verifier and the document it verifies must agree in this checkout.
sh "$here/verify.sh"

fixture() {
  dir=$1
  version=$2
  mkdir -p "$dir"
  cp "$here/verify.sh" "$here/LICENSE" "$here/dispat.yaml" "$here/VCS-PROTOCOL.md" "$here/ROLLBACK.md" "$here/DESIGN-HISTORY.md" "$here/EXPERIMENT-MEASUREMENTS.md" \
    "$here/MATH.md" "$here/FINDINGS.md" "$here/THEORIES.md" "$here/RELATED-WORK.md" "$dir/"
  printf '%s\n' "$version" > "$dir/VERSION"
  cat > "$dir/SPEC.md" <<EOF
**Version:** $version **Status:** Normative
**License:** GPL-3.0-or-later. See [LICENSE](./LICENSE).
An implementation conforms to CCME $version if and only if it:
This document is CCME **$version** and is itself versioned under SemVer:
Example version 1.0.0 is not a normative declaration.
## 25. VCS adapters
[VCS protocol](./VCS-PROTOCOL.md)
## 26. Explicit rollback
[Rollback](./ROLLBACK.md)
## 27. Polyrepository Git profile
### 27.11 Linked peer topology
repository-qualified revision identity
[Design history](./DESIGN-HISTORY.md)

[Experiment measurements](./EXPERIMENT-MEASUREMENTS.md)
[Mathematics](./MATH.md), [findings](./FINDINGS.md), [theories](./THEORIES.md) and [related work](./RELATED-WORK.md)
EOF
}

# The production package config must drive the real release scheduler and
# commit the replacements, without scanning or rewriting unrelated manifests.
repository() {
  repo=$1
  repo_baseline=${2:-2.0.0}
  fixture "$repo/specs/ccme-spec" "$repo_baseline"
  printf '%s\n' '{"name":"ccme-spec","version":"1.0.0"}' > "$repo/specs/ccme-spec/package.json"
  cat > "$repo/dispat.yaml" <<'EOF'
unsafeDisableLock: true
changelog:
  enabled: false
github:
  enabled: false
commit:
  enabled: true
  push: false
scripts:
  changelog: 'true'
  commit: '"$DISPAT_BIN" commit --tag'
versionGroups:
  ccme:
    versioning: fixedMajorMinor
initials:
  ccme-spec: 2.0.0
  ccme: 2.0.0
packages:
  ccme-spec:
    path: specs/ccme-spec
  ccme:
    path: parser
    versionGroup: ccme
EOF
  if [ "$repo_baseline" != 2.0.0 ]; then
    sed "s/ccme-spec: 2.0.0/ccme-spec: $repo_baseline/" "$repo/dispat.yaml" > "$repo/dispat.next"
    mv "$repo/dispat.next" "$repo/dispat.yaml"
  fi
  (
    cd "$repo"
    mkdir parser
    printf '%s\n' unchanged > parser/README.md
    git init -q -b main
    git config user.name 'CCME specification test'
    git config user.email 'ccme-spec-test@example.invalid'
    git add .
    git commit -qm 'chore(ccme-spec): establish baseline'
    printf '%s\n' 'breaking specification revision' > specs/ccme-spec/change.txt
    git add .
    if [ "$repo_baseline" = 3.0.2 ]; then
      git commit -qm 'feat(ccme-spec): add optional polyrepository profile' -m '---' -m 'release(ccme): hold parser implementation' -m 'Release-As: none'
    else
      git commit -qm 'release(ccme-spec): publish specification' -m 'Release-As: 3.0.0' -m '---' -m 'release(ccme): hold parser implementation' -m 'Release-As: none'
    fi
  )
}

release=$tmp/release
repository "$release"
(
  cd "$release"
  DISPAT_BIN="$dispat" "$dispat" release --package ccme-spec --require-release
  test "$(git show specs/ccme-spec/v3.0.0:specs/ccme-spec/VERSION)" = 3.0.0
  git show specs/ccme-spec/v3.0.0:specs/ccme-spec/SPEC.md |
    grep -Fq '**Version:** 3.0.0 **Status:**'
  grep -Fq 'Example version 1.0.0' specs/ccme-spec/SPEC.md
  test "$(cat specs/ccme-spec/package.json)" = '{"name":"ccme-spec","version":"1.0.0"}'
  before=$(git rev-parse HEAD)
  DISPAT_BIN="$dispat" "$dispat" release --package ccme-spec
  test "$(git rev-parse HEAD)" = "$before"
  printf '%s\n' 'editorial correction' >> specs/ccme-spec/change.txt
  git add .
  git commit -qm 'fix(ccme-spec): clarify wording'
  DISPAT_BIN="$dispat" "$dispat" release --package ccme-spec --require-release
  test "$(git show specs/ccme-spec/v3.0.1:specs/ccme-spec/VERSION)" = 3.0.1
  sh specs/ccme-spec/verify.sh
  test -z "$(git tag -l 'ccme@*')"
  test "$(cat parser/README.md)" = unchanged
)

# The opt-in profile is a minor specification release. It must not release
# the held parser or replace the existing major-release regression above.
minor=$tmp/minor
repository "$minor" 3.0.2
(
  cd "$minor"
  DISPAT_BIN="$dispat" "$dispat" release --package ccme-spec --require-release
  test "$(git show specs/ccme-spec/v3.1.0:specs/ccme-spec/VERSION)" = 3.1.0
  printf '%s\n' 'profile wording correction' >> specs/ccme-spec/change.txt
  git add .
  git commit -qm 'fix(ccme-spec): clarify profile wording'
  DISPAT_BIN="$dispat" "$dispat" release --package ccme-spec --require-release
  test "$(git show specs/ccme-spec/v3.1.1:specs/ccme-spec/VERSION)" = 3.1.1
  sh specs/ccme-spec/verify.sh
  test -z "$(git tag -l 'ccme@*')"
  test "$(cat parser/README.md)" = unchanged
)

# Bad source declarations and symlinks must fail before replacement. A fully
# consistent but stale version must also fail the build rather than be tagged.
for problem in malformed symlink stale missing-protocol symlink-protocol missing-math symlink-findings unlinked-theories; do
  repo=$tmp/$problem
  repository "$repo"
  case "$problem" in
    malformed)
      sed 's/conforms to CCME 2.0.0 if and only if/missing conformance declaration/' \
        "$repo/specs/ccme-spec/SPEC.md" > "$repo/specs/ccme-spec/SPEC.new"
      mv "$repo/specs/ccme-spec/SPEC.new" "$repo/specs/ccme-spec/SPEC.md"
      ;;
    symlink)
      mv "$repo/specs/ccme-spec/VERSION" "$repo/specs/ccme-spec/real-version"
      ln -s real-version "$repo/specs/ccme-spec/VERSION"
      ;;
    stale) fixture "$repo/specs/ccme-spec" 9.0.0 ;;
    missing-protocol) rm "$repo/specs/ccme-spec/ROLLBACK.md" ;;
    missing-math) rm "$repo/specs/ccme-spec/MATH.md" ;;
    symlink-findings)
      mv "$repo/specs/ccme-spec/FINDINGS.md" "$repo/findings.md"
      ln -s ../../findings.md "$repo/specs/ccme-spec/FINDINGS.md"
      ;;
    unlinked-theories)
      sed 's/\[theories\](\.\/THEORIES\.md)/theories/' \
        "$repo/specs/ccme-spec/SPEC.md" > "$repo/specs/ccme-spec/SPEC.new"
      mv "$repo/specs/ccme-spec/SPEC.new" "$repo/specs/ccme-spec/SPEC.md"
      ;;
    symlink-protocol)
      mv "$repo/specs/ccme-spec/VCS-PROTOCOL.md" "$repo/protocol.md"
      ln -s ../../protocol.md "$repo/specs/ccme-spec/VCS-PROTOCOL.md"
      ;;
  esac
  (
    cd "$repo"
    git add .
    git commit -qm 'test(ccme-spec): invalid input'
    before=$(cksum specs/ccme-spec/VERSION specs/ccme-spec/SPEC.md)
    if DISPAT_BIN="$dispat" "$dispat" release --package ccme-spec --require-release > "$tmp/$problem.log" 2>&1; then
      echo "$problem specification unexpectedly released" >&2
      exit 1
    fi
    test -z "$(git tag -l 'specs/ccme-spec/*')"
    test "$before" = "$(cksum specs/ccme-spec/VERSION specs/ccme-spec/SPEC.md)"
  )
  case "$problem" in
    symlink | missing-protocol | symlink-protocol | missing-math | symlink-findings)
      if ! grep -Fq 'refusing to verify' "$tmp/$problem.log"; then
        echo "$problem specification failed for another reason" >&2
        exit 1
      fi
      ;;
  esac
done

for version in '1.0.0+build.01' '1.0.0+meta-01'; do
  fixture "$tmp/metadata" "$version"
  (cd "$tmp/metadata" && sh verify.sh)
done

echo "CCME specification release tests passed"
