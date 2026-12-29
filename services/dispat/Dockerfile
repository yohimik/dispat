# syntax=docker/dockerfile:1
#
# The dispat CLI's build and its smoke gate, containerised as two targets. The
# `export` target builds the release binaries from this checkout with the
# release version baked in and exports them to the host as a plain folder. The
# `test` target checks exactly those bytes: a release's tests stage builds it
# with `--build-context dist=<the exported folder>`, which replaces the `dist`
# stage below, so what is tested is the folder the build produced and not a
# second compile of the same source. Built without that context, `test`
# checks a fresh build of its own, which is what a hand run wants. A release
# publishes only after its tests stage passed, so what it publishes is six
# binaries that were tested, never six that merely compiled.
#
# One binary per mainstream platform, because `dispat self-update` downloads the
# asset named after the running platform: a target missing here is a platform
# that cannot update itself. The names are part of that contract and must not
# change.
#
# Two more linux binaries ride along, built from the same source by the
# TinyGo fork and named `dispat-tiny-linux-<arch>`. Documentation reads their
# sizes from GitHub release asset metadata.
# They are additive: the six names above are what self-update and install.sh
# resolve, and nothing about them changes. See internals/tinygo.md.
#
# What the smoke proves is tiered by what one builder can execute. Every gc
# binary is read back (`go version -m`) to prove it is a Go executable for the
# platform its name claims — a TinyGo binary carries no such build info, so
# the tiny pair is proven by running it instead. All four linux binaries are
# run — the foreign architecture through binfmt, which the workflows'
# setup-qemu step and Docker Desktop both provide. The builder's own gc linux
# binary carries the e2e smoke suite (tests/integration, -run 'TestSmoke').
# The native TinyGo binary separately carries the entire integration suite,
# including same-compiler versioned self-update fixtures, before export.
# The darwin and windows binaries cannot run here at all;
# executing those falls to the release's post-release matrix, which installs
# the published binary on all three runner operating systems.
#
# The build runs here rather than on the runner so that a CI job needs a Go
# toolchain for nothing but bootstrapping dispat itself. Cross-compilation is
# Go's own, from one native builder — there is no --platform fan-out and no
# emulation, which is why six targets cost roughly what one does.
ARG GO_VERSION=1.27
FROM golang:${GO_VERSION}-alpine AS build

# The version the ldflags bake in. `dev` is what an un-stamped build reports
# (see internal/cli.Version), so it is the honest default for a build run
# outside a release.
ARG DISPAT_VERSION=dev

# dispat's treasury wallet, from the release workflow's DISPAT_TREASURY secret.
# Empty in every other build, which then stamps nothing (see
# scripts/treasury-ldflags.sh). A build argument rather than a build secret:
# the address is public once it is in the binary, and a changed value must
# invalidate the cross-compile below, which a secret mount does not.
ARG DISPAT_TREASURY=
COPY scripts/treasury-ldflags.sh /opt/dispat-build/treasury-ldflags.sh

WORKDIR /src

# pkg/ beside services/, in the layout the host has: the release build is
# bracketed by `dispat autowriter --link-local`, which writes
# `replace github.com/yohimik/dispat/pkg/<name> => ../../pkg/<name>` into
# services/dispat/go.mod. Those redirects resolve in here only because the two
# folders sit at the same relative depth they do in the repository.
COPY pkg ./pkg
COPY services/dispat ./services/dispat

WORKDIR /src/services/dispat

# The release binary is deliberately built without a workspace. A workspace
# build would paper over a gap in this module's own go.mod or
# go.sum with another module's requires; the published module has no workspace,
# so neither does its build.
ENV GOWORK=off

# The asset list is accumulated in the loop rather than written out a second
# time, so the export and the loop can never disagree about which binaries
# exist. It leaves this stage as bare names in /out/dispat-output; the staged
# stage below turns them into the paths the caller will see.
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    set -eu; \
    treasury_flag="$(sh /opt/dispat-build/treasury-ldflags.sh)"; \
    mkdir -p /out; \
    assets=""; \
    for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do \
      GOOS="${target%/*}"; \
      GOARCH="${target#*/}"; \
      case "$GOOS" in windows) ext=".exe" ;; *) ext="" ;; esac; \
      name="dispat-${GOOS}-${GOARCH}${ext}"; \
      GOOS="$GOOS" GOARCH="$GOARCH" CGO_ENABLED=0 go build -trimpath \
        -ldflags "-s -w -X github.com/yohimik/dispat/services/dispat/internal/cli.Version=${DISPAT_VERSION} ${treasury_flag}" \
        -o "/out/$name" .; \
      echo "built $name (version ${DISPAT_VERSION})"; \
      assets="${assets}${assets:+ }$name"; \
    done; \
    echo "DISPAT_EXPORT_GITHUB=$assets" > /out/dispat-output

# The two extra linux binaries, built by the TinyGo fork: the same source and
# the same version stamp, roughly half the bytes. They carry no treasury
# wallet: a TinyGo build has no Sonic client, so nothing in it would read one. They are additive downloads
# under names of their own — `dispat self-update` and install.sh resolve
# `dispat-<os>-<arch>`, which is a contract nothing here touches — so a
# release carries them beside the six rather than instead of any of them.
#
# dispat bootstraps the Aqua version tools/bootstrap.yaml pins; Aqua installs
# the custom TinyGo version and GitHub asset checksums recorded in .aqua/,
# whose digests it verifies. The complete toolchain stays
# in Aqua's package cache, with /usr/local/tinygo linked to its root.
# Manifest changes invalidate this stage without duplicating download policy.
#
# Debian rather than alpine, unlike every other stage in this file: the fork
# ships a glibc-linked LLVM beside its own binary, and musl does not run it.
# TinyGo's linux targets link its bundled musl statically, so what comes out
# is a static binary either way — see internals/tinygo.md for what those
# binaries can do and the limits of the historical compatibility probes.
FROM golang:${GO_VERSION} AS tiny-toolchain
# The unprivileged integration runner must be able to read the toolchain tree.
ENV AQUA_ROOT_DIR=/opt/aqua
ARG TARGETARCH
COPY --from=build /out/dispat-linux-${TARGETARCH} /usr/local/bin/dispat
# A stamped binary otherwise checks the GitHub API for a newer dispat while it
# is installing something else; anything that parses as false turns it off.
ENV DISPAT_UPDATE_CHECK=false
COPY .aqua /opt/dispat-tools/.aqua
COPY scripts/install-tools.sh /opt/dispat-tools/scripts/install-tools.sh
COPY tools/bootstrap.yaml /opt/dispat-tools/tools/bootstrap.yaml
# GITHUB_TOKEN as a build secret rather than a build arg, so it never reaches
# the image's history: installation uses the GitHub API, and a runner
# sharing its IP with the rest of a cloud region meets the unauthenticated
# rate limit on a busy day. Optional, because a hand build on a laptop has no
# token and does not need one. The mount is present either way, and the file
# it points at is what decides.
RUN --mount=type=secret,id=GITHUB_TOKEN \
    set -eu; \
    if [ -f /run/secrets/GITHUB_TOKEN ]; then \
      GITHUB_TOKEN="$(cat /run/secrets/GITHUB_TOKEN)"; \
      export GITHUB_TOKEN; \
      echo "installing the toolchain with a GitHub token"; \
    else \
      echo "installing the toolchain unauthenticated (no GITHUB_TOKEN secret)"; \
    fi; \
    sh /opt/dispat-tools/scripts/install-tools.sh tinygo /usr/local; \
    /usr/local/tinygo/bin/tinygo version

# The compile itself, in a stage of its own so that a source edit never
# re-downloads the toolchain. Same layout and same GOWORK=off as the gc build
# above, for the same reasons.
#
# One LLVM warning repeats once per inline asm block on arm64 — hundreds of
# identical lines that bury every other answer — so the build's output is
# captured, the warning counted rather than kept, and the whole of it printed
# when the compile fails. Exactly what the spike does with the same noise.
FROM tiny-toolchain AS tiny-build
ARG DISPAT_VERSION=dev
ARG TINYGO_STACK_SIZE=1MB
WORKDIR /src
COPY pkg ./pkg
COPY services/dispat ./services/dispat
WORKDIR /src/services/dispat
ENV GOWORK=off
ENV PATH=/usr/local/tinygo/bin:$PATH
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/root/.cache/tinygo \
    --mount=type=cache,target=/go/pkg/mod \
    set -eu; \
    mkdir -p /out; \
    tinygo version; \
    for arch in amd64 arm64; do \
      name="dispat-tiny-linux-${arch}"; \
      if GOOS=linux GOARCH="$arch" tinygo build -opt=z -no-debug -stack-size="${TINYGO_STACK_SIZE}" \
        -ldflags "-X github.com/yohimik/dispat/services/dispat/internal/cli.Version=${DISPAT_VERSION}" \
        -o "/out/$name" . > /tmp/tinygo.raw 2>&1; then :; else \
        cat /tmp/tinygo.raw >&2; exit 1; fi; \
      noise="Reserved registers on the clobber list"; \
      n="$(grep -c "$noise" /tmp/tinygo.raw || true)"; \
      grep -v "$noise" /tmp/tinygo.raw || true; \
      [ "$n" -eq 0 ] || echo "($n identical \"$noise\" warnings elided)"; \
      echo "built $name (version ${DISPAT_VERSION})"; \
    done

# The fork's Linux socket writes can raise SIGPIPE before returning EPIPE.
# Run the real pinned compiler's regression on this builder's Linux arch;
# normal Go tests exclude the TinyGo-only signal registration by build tag.
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/root/.cache/tinygo \
    --mount=type=cache,target=/go/pkg/mod \
    GOMAXPROCS=2 GOMEMLIMIT=6GiB tinygo test -p 2 -stack-size="${TINYGO_STACK_SIZE}" -v -run '^TestTinyGoLinux' .

# The two binaries joined to the six, and the asset list extended with their
# names. The list is rewritten as one line because that is what the staged
# stage below joins paths onto; the tiny names go last, so the six the
# contract names keep the order they were built in.
FROM build AS tiny
COPY --from=tiny-build /out/dispat-tiny-linux-amd64 /out/dispat-tiny-linux-arm64 /out/
RUN set -eu; \
    assets="$(sed -n 's/^DISPAT_EXPORT_GITHUB=//p' /out/dispat-output)"; \
    for name in dispat-tiny-linux-amd64 dispat-tiny-linux-arm64; do \
      [ -s "/out/$name" ] || { echo "$name did not come out of the fork build" >&2; exit 1; }; \
      assets="$assets $name"; \
    done; \
    echo "DISPAT_EXPORT_GITHUB=$assets" > /out/dispat-output; \
    cat /out/dispat-output

# The stage's outputs, GITHUB_OUTPUT-style, as the caller will read them: the
# build above knows the binaries' names and nothing about where the export will
# land, so the destination is passed in and joined onto them here. What comes
# out is a file whoever exported the folder can append to the real
# $DISPAT_OUTPUT unread — see the `release-build` script in dispat.yaml.
#
# A stage of its own, and the only place DISPAT_EXPORT_BASE is declared, so
# building from a different checkout path does not invalidate the
# cross-compile layer above it.
#
# The default is what a hand build of this target gets: names relative to the
# folder that was exported, which is the one reading they are always correct
# under. A release passes the absolute path.
FROM tiny AS staged
ARG DISPAT_EXPORT_BASE=.
RUN set -eu; \
    while IFS= read -r line; do \
      paths=""; \
      for name in ${line#*=}; do paths="$paths${paths:+ }$DISPAT_EXPORT_BASE/$name"; done; \
      printf '%s=%s\n' "${line%%=*}" "$paths"; \
    done < /out/dispat-output > /out/dispat-output.joined; \
    mv /out/dispat-output.joined /out/dispat-output; \
    cat /out/dispat-output

# Nothing but the artefacts: `--output type=local` writes this stage's whole
# filesystem to the destination folder, so anything else here would land in
# dist/ beside the binaries.
FROM scratch AS export
COPY --from=staged /out /

# The bytes the smoke gate checks. A build passing `--build-context
# dist=<folder>` replaces this stage with that folder, which is how a release's
# tests stage checks the exact files its build stage exported; without it the
# gate checks this checkout's own build.
FROM scratch AS dist
COPY --from=tiny /out /

# The version-stamped binaries the self-update tests install, built once by
# the same fork, for the builder's own architecture, before any shard starts.
# The versions are harness.SelfUpdateFixtureVersions and the flags, stamp and
# limits are the ones the harness gives a TinyGo build of its own; the harness
# test TestTinyFixtureStageBuildsTheFixtureVersions holds this loop to both.
# One after another, each with two compile jobs, so the stage holds one TinyGo
# link in memory at a time.
FROM tiny-build AS tiny-fixtures
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/root/.cache/tinygo \
    --mount=type=cache,target=/go/pkg/mod \
    set -eu; \
    mkdir -p /fixtures; \
    for version in 1.0.0 1.1.0 1.2.0 1.2.0-rc.1; do \
      if GOMAXPROCS=2 GOMEMLIMIT=6GiB tinygo build -opt=z -no-debug -stack-size="${TINYGO_STACK_SIZE}" -p 2 \
        -ldflags "-X github.com/yohimik/dispat/services/dispat/internal/cli.Version=${version}" \
        -o "/fixtures/dispat-${version}" . > /tmp/tinygo.raw 2>&1; then :; else \
        cat /tmp/tinygo.raw >&2; exit 1; fi; \
      echo "built dispat-${version}"; \
    done

# Full TinyGo acceptance uses the exact native release binary and the same
# compiler for version-stamped fixtures. Keep the Go runner and helper, and
# run unprivileged so permission regressions cannot disappear into skips.
# Go reports a package-level skip for cmd/tsmark, which has no test files;
# reject skipped test cases while requiring the integration package to pass.
#
# One test is left out by name rather than allowed to skip:
# TestGoInstallBuildUsesTheGoToolchainForUpdates builds a dispat of its own
# with `go install` and asserts what Go's build metadata makes self-update
# say, so it never touches the binary this gate accepts, and the harness skips
# it under a prebuilt TinyGo run. Naming it here keeps the rule below absolute:
# a test that skips for any other reason fails the gate, and the gate says
# which test it was. The five mixed-release scenarios are left out the same
# way: each needs an earlier release's binary in DISPAT_IT_PREVIOUS_BINARY,
# is run by hand, and skips everywhere else.
FROM tiny-build AS tiny-test
ARG TARGETARCH
# The TinyGo binary under test is the one in dist, never the one this stage's
# parent compiled: the gate accepts or refuses the bytes that will be
# published.
COPY --from=dist /dispat-tiny-linux-${TARGETARCH} /dist/dispat-tiny-linux-${TARGETARCH}
RUN apt-get update && apt-get install -y --no-install-recommends git jq \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --create-home --uid 1001 gopher
COPY tests/integration /src/tests/integration
COPY tools /src/tools
COPY packages/cli/dispat.yaml /src/packages/cli/dispat.yaml
COPY packages/docs/dispat.yaml /src/packages/docs/dispat.yaml
COPY tests/experiments/dispat.yaml /src/tests/experiments/dispat.yaml
COPY packages/docs/demo/fixtures /src/packages/docs/demo/fixtures
# go.work.sum beside go.work: without ./tools the workspace's sums are the
# modules' go.sum files and this one, and a sum missing from all of them sends
# Go to the checksum database, which this stage cannot reach.
COPY go.work go.work.sum /src/
COPY --from=tiny-fixtures /fixtures /fixtures
RUN cd /src/tools && GOWORK=off go build -o /usr/local/bin/testreport ./testreport \
 && cd /src && go work edit -dropuse=./tools go.work \
 && mkdir -p /gate && chown -R gopher:gopher /src /gate
USER gopher
ENV GOWORK=/src/go.work GOPATH=/home/gopher/go GOMAXPROCS=2 GOMEMLIMIT=6GiB
# The fixtures come from the directory; the compiler is still named, because
# it is what tells the tests that expect TinyGo's runtime that they drive one.
ENV DISPAT_TEST_COMPILER=/usr/local/tinygo/bin/tinygo
ENV DISPAT_TEST_VERSIONED_BINARY_DIR=/fixtures
# Keep the complete event stream on disk, but print only the summary and
# failed tests. Dumping a full suite hides its failures behind BuildKit's
# per-step log limit.
#
# Six shards match the Go integration gate in Dockerfile.gotest and leave
# one combined log. Reusing versioned fixtures avoids concurrent TinyGo
# links inside the shards. Each -timeout bounds one shard.
RUN --mount=type=cache,target=/home/gopher/.cache,uid=1001,gid=1001 \
    --mount=type=cache,target=/home/gopher/go/pkg/mod,uid=1001,gid=1001 \
    set -eu; \
    git --version; \
    DISPAT_TEST_BINARY="/dist/dispat-tiny-linux-${TARGETARCH}" \
      testreport test tiny-integration --shards 6 -- \
        -C /src/tests/integration -count=1 -timeout 120m \
        -skip '^(TestGoInstallBuildUsesTheGoToolchainForUpdates|TestExecutionClaimBindingPreviousReleaseNodeRefusesTheRun|TestExecutionClaimBindingPreviousReleaseRefusesToRetireTheRun|TestExecutionClaimBindingNodeServesAPreviousReleaseRun|TestExecutionLeaseHandoverJournalFailsClosedForAPreviousRelease|TestExecutionRuntimeFramePreviousReleaseNodeNeverRunsItOnTheHost)$' ./...; \
    cp /src/coverage/testlog/tiny-integration.json /gate/integration.json; \
    jq -s -e 'any(.[]; .Action == "pass" and .Package == "github.com/yohimik/dispat/tests/integration" and (has("Test") | not)) and all(.[]; .Action != "fail" and (.Action != "skip" or (has("Test") | not)))' /gate/integration.json > /dev/null \
      || { jq -r 'select(has("Test") and (.Action == "skip" or .Action == "fail")) | "\(.Action): \(.Test)"' /gate/integration.json; \
           echo "the TinyGo acceptance gate refuses failed and skipped tests" >&2; exit 1; }; \
    jq -s '{passed:([.[] | select(.Action == "pass" and has("Test"))] | length),failed:([.[] | select(.Action == "fail")] | length),skipped:([.[] | select(.Action == "skip" and has("Test"))] | length)}' /gate/integration.json; \
    touch /gate/passed

# The smoke gate over the bytes in dist. It fails when full TinyGo
# integration acceptance fails, and then validates and runs the gc binaries.
FROM golang:${GO_VERSION}-alpine AS test
COPY --from=tiny-test /gate/passed /tmp/tinygo-integration-passed
COPY --from=dist / /out/
WORKDIR /src
COPY pkg ./pkg

# The builder's own architecture — which of the six binaries can carry the
# test suite natively.
ARG TARGETARCH

# Redeclared: a stage does not inherit its parent's ARGs, only the value the
# caller passed survives into a stage that asks for it again. What the loop
# below expects of --version is decided by this, and an empty value stamps a
# binary that reports dev (see selfupdate.Describe), so empty and dev are the
# same case there.
ARG DISPAT_VERSION=dev

# The release's treasury wallet, when it has one: each gc linux binary must
# name it. Compared, never printed.
ARG DISPAT_TREASURY=
# Set by the upstream release (as true): then a wallet must have reached this
# stage too, so a value lost on the way to the builder fails here rather than
# shipping binaries the comparison below never checked.
ARG DISPAT_TREASURY_REQUIRED=

RUN apk add --no-cache git && git --version

# Copied here, after the compiles, so a test-only change never invalidates
# the cross-compile layer above.
COPY tests/integration /src/tests/integration
COPY packages/cli/dispat.yaml /src/packages/cli/dispat.yaml
COPY packages/docs/dispat.yaml /src/packages/docs/dispat.yaml
COPY tests/experiments/dispat.yaml /src/tests/experiments/dispat.yaml

# The suite resolves the pkg/* modules through a workspace, exactly as the
# checkout does: the pins in tests/integration/go.mod are only as fresh as the
# last release, so a harness field added beside a new feature would not
# compile against the published copies. Keep the checkout's exact replacement
# rules and remove only modules this test context does not use. GOWORK stays
# off for the binaries' own build and is enabled for the test invocation below.
COPY go.work /src/go.work
RUN cd /src && go work edit -dropuse=./pkg/config -dropuse=./services/dispat -dropuse=./tools go.work

# The same bypass the workflows use: the pkg/* modules this suite pins are
# fetched from their tags directly, not from a proxy that may not have seen a
# tag dispat itself created moments ago.
ENV GOPRIVATE=github.com/yohimik/dispat

# A stamped binary's --version otherwise starts a background update check
# against the GitHub API; anything that parses as false turns it off.
ENV DISPAT_UPDATE_CHECK=false

RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    set -eu; \
    if [ -n "$DISPAT_TREASURY_REQUIRED" ] && [ -z "$DISPAT_TREASURY" ]; then \
      echo "this release must carry the treasury wallet, and the test stage received none" >&2; exit 1; \
    fi; \
    for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do \
      GOOS="${target%/*}"; \
      GOARCH="${target#*/}"; \
      case "$GOOS" in windows) ext=".exe" ;; *) ext="" ;; esac; \
      name="dispat-${GOOS}-${GOARCH}${ext}"; \
      info="$(go version -m "/out/$name")"; \
      echo "$info" | grep -q "GOOS=$GOOS" || { echo "$name is not a $GOOS binary" >&2; exit 1; }; \
      echo "$info" | grep -q "GOARCH=$GOARCH" || { echo "$name is not a $GOARCH binary" >&2; exit 1; }; \
      echo "validated $name"; \
    done; \
    for name in dispat-linux-amd64 dispat-linux-arm64 \
                dispat-tiny-linux-amd64 dispat-tiny-linux-arm64; do \
      arch="${name##*-}"; \
      out="$(/out/$name --version)"; \
      echo "$out" | grep -q "(linux_$arch)" || { echo "$name reports the wrong platform: $out" >&2; exit 1; }; \
      if [ -n "$DISPAT_VERSION" ] && [ "$DISPAT_VERSION" != "dev" ]; then \
        echo "$out" | grep -q "dispat $DISPAT_VERSION " || { echo "$name reports the wrong version: $out" >&2; exit 1; }; \
      fi; \
      echo "executed $name: $(echo "$out" | grep 'dispat ')"; \
    done; \
    if [ -n "$DISPAT_TREASURY" ]; then \
      for name in dispat-linux-amd64 dispat-linux-arm64; do \
        /out/$name --version --log-level debug | grep -qix "treasury wallet: $DISPAT_TREASURY" \
          || { echo "$name does not carry the treasury wallet DISPAT_TREASURY names" >&2; exit 1; }; \
        echo "$name carries the treasury wallet"; \
      done; \
    fi; \
    GOWORK=/src/go.work DISPAT_TEST_BINARY="/out/dispat-linux-${TARGETARCH}" \
      go test -C /src/tests/integration -run 'TestSmoke' -count=1 -timeout 20m .; \
    echo "smoke suite passed against dispat-linux-${TARGETARCH}"

# The CI bootstrap: the fresh dispat every workflow job builds from its
# checkout before any dispat command runs, exported as a single native-arch
# binary. This is the containerised twin of the host build the jobs used to
# run (`go build -C services/dispat`), so it resolves the pkg/* modules
# through a workspace exactly as the checkout does — unlike the release
# build above, whose whole point is the published module's workspace-less
# environment — and it stays unstamped: an un-stamped build reports `dev`,
# which is the honest answer for a gate binary that is not a release.
#
# Copy the workspace so its local module replacements also apply before new
# major-version tags exist. Remove the test and tools modules this context
# leaves out. Dependencies remain cached separately from the source files.
FROM golang:${GO_VERSION}-alpine AS bootstrap-deps
WORKDIR /src
# ccme and manifest carry no go.sum: they have no module dependencies to sum,
# and a COPY that names a file that does not exist fails the build.
COPY pkg/ccme/go.mod pkg/ccme/
COPY pkg/config/go.mod pkg/config/go.sum pkg/config/
COPY pkg/manifest/go.mod pkg/manifest/
COPY pkg/models/go.mod pkg/models/go.sum pkg/models/
COPY pkg/scanner/go.mod pkg/scanner/go.sum pkg/scanner/
COPY pkg/writer/go.mod pkg/writer/go.sum pkg/writer/
COPY services/dispat/go.mod services/dispat/go.sum services/dispat/
# go.work.sum too, as in tiny-test: the workspace without ./tools needs sums
# only that file and tools/go.sum hold.
COPY go.work go.work.sum /src/
RUN go work edit -dropuse=./tests/integration -dropuse=./tools /src/go.work
RUN go mod download

FROM bootstrap-deps AS bootstrap
COPY pkg ./pkg
COPY services/dispat ./services/dispat
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -C services/dispat -o /out/dispat .

FROM scratch AS bootstrap-export
COPY --from=bootstrap /out/dispat /dispat
