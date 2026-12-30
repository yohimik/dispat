# syntax=docker/dockerfile:1
#
# The documentation site's build stage, containerised: the static site, built
# from this checkout and exported to the host as packages/docs/build, which is
# where the publish stage (the deploy-docs script in dispat.yaml beside this
# file) expects to find it.
#
# The build is also the link checker — docusaurus.config.ts sets onBrokenLinks,
# onBrokenAnchors and onBrokenMarkdownLinks to 'throw' — and the `typecheck`
# target below is the second gate, so a CI job needs no Node of its own for
# either.
ARG NODE_VERSION=22

# autoVersion rewrites these packages' own versions during a release. That
# field is publication metadata, not an install input, so normalize it before
# the dependency layer. The source stage restores the real manifest before
# building; DOCS_VERSION separately selects the archived documentation line.
FROM node:${NODE_VERSION}-alpine AS dependency-manifests
WORKDIR /manifests
COPY packages/docs/package.json ./packages/docs/package.json
COPY packages/cli/package.json ./packages/cli/package.json
RUN node -e "for (const p of ['packages/docs/package.json','packages/cli/package.json']) { const v=require('./'+p); v.version='0.0.0-cache'; require('fs').writeFileSync(p, JSON.stringify(v, null, 2)+'\\n') }"

FROM golang:1.27-bookworm AS counter-test
WORKDIR /src
COPY packages/docs/download-counter ./packages/docs/download-counter
RUN cd packages/docs/download-counter \
 && sh test.sh \
 && touch /counter-test-ok
COPY tools/go.mod tools/go.sum ./tools/
COPY tools/testreport/*.go ./tools/testreport/
COPY tools/internal/executionmeasurement/*.go ./tools/internal/executionmeasurement/
RUN cd tools \
 && CGO_ENABLED=0 GOWORK=off go build -mod=readonly -o /dispat-docs-testreport ./testreport

FROM node:${NODE_VERSION}-alpine AS deps

# corepack takes the pnpm version from packageManager in the root package.json,
# so the container installs with exactly the pnpm the lockfile was written by.
# The prompt would block a non-interactive build.
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable

WORKDIR /src

# The manifests alone, before the sources: this layer is the expensive one, and
# it should survive every edit that does not change a dependency. The workspace
# root owns the lockfile, so the install runs there and reaches the one member.
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY --from=dependency-manifests /manifests/packages/docs/package.json ./packages/docs/
COPY --from=dependency-manifests /manifests/packages/cli/package.json ./packages/cli/
# The store flag is on the command line because pnpm-workspace.yaml names
# the checkout's own store, which outranks `pnpm config set`.
RUN --mount=type=cache,target=/pnpm-store \
    pnpm install --store-dir /pnpm-store --frozen-lockfile --ignore-scripts

# The lockfile sync the packages space runs after autoVersion rewrites a
# package.json: pnpm regenerates the lockfile in here, and the export hands
# it back over the working tree's. No host Node is involved, and no
# node_modules leaves the build — the site build installs inside this
# Dockerfile already.
FROM deps AS source

# Source restores the package's real release version after the dependency
# install. Every dependency field participated in dependency-manifests, so
# pnpm may skip its automatic second install without hiding a graph change.
ENV pnpm_config_verify_deps_before_run=false

# staticDirectories reaches out of the package to ../../imgs, so it is part of
# this build even though it sits outside packages/docs.
COPY imgs ./imgs
# The landing page is read out of the two READMEs at build time
# (plugins/readme), so they are inputs to this build as much as any page is.
# The layout under /src has to match the repository's, because the plugin
# resolves them from the site folder as ../../.
COPY README.md ./README.md
COPY services/dispat/README.md ./services/dispat/README.md
COPY .github/workflows/download-counter.yml ./.github/workflows/download-counter.yml
COPY packages/docs ./packages/docs

# One gate that is not the build, so it can be asked for on its own.
FROM source AS typecheck
COPY --from=counter-test /counter-test-ok /counter-test-ok
COPY --from=counter-test /dispat-docs-testreport /usr/local/bin/dispat-docs-testreport
ENV DISPAT_DOCS_TESTREPORT=/usr/local/bin/dispat-docs-testreport
# The bonded marketplace pages state numbers defined in these sources, and
# verification/bonded-market.test.mjs reads them. Copied here rather than into
# the source stage, so a code change does not invalidate the site build.
COPY pkg/models/mining.go ./pkg/models/mining.go
COPY services/dispat/internal/chainprofile/mining_timing.go ./services/dispat/internal/chainprofile/
COPY services/dispat/internal/mining/bonded.go services/dispat/internal/mining/bonded_chain.go services/dispat/internal/mining/bonded_desk.go services/dispat/internal/mining/exposure.go services/dispat/internal/mining/reexecution.go services/dispat/internal/mining/source_mirror.go ./services/dispat/internal/mining/
COPY services/dispat/internal/sonic/reservation.go ./services/dispat/internal/sonic/
COPY services/dispat/internal/cli/bonded.go services/dispat/internal/cli/usage.go services/dispat/internal/cli/options.go ./services/dispat/internal/cli/
COPY contracts/sonic/src/DispatMarketplace.sol contracts/sonic/src/DispatJury.sol contracts/sonic/src/DispatStake.sol contracts/sonic/src/DispatEscrow.sol contracts/sonic/src/DispatBondedSettlement.sol ./contracts/sonic/src/
COPY contracts/sonic/script/DeployBondedMarket.s.sol ./contracts/sonic/script/
COPY tests/integration/bonded_rounds_test.go ./tests/integration/
# The recorded mode cells plugins/test-report/modes.test.mjs renders, the same
# fixtures testreport's tests read, so the two readings cannot drift apart.
COPY tools/testreport/testdata/modes-experiments ./tools/testreport/testdata/modes-experiments
# plugins/test-report/experiment-records.test.mjs reads the Go types the test
# report decodes a verdict into, and the execution measurement it validates,
# and checks that the public projection keeps every field they read. The
# context holds only their non-test sources.
COPY tools/testreport/*.go ./tools/testreport/
COPY tools/internal/executionmeasurement/*.go ./tools/internal/executionmeasurement/
RUN pnpm --filter dispat-docs typecheck \
 && pnpm --filter dispat-docs test

# The build, with the version snapshot folded into it.
#
# Freezing a Docusaurus version is not a stage of its own because `docs` and
# `dispat` share the major and minor of the `cli` version group. A docs patch
# can ship independently; a new stable minor freezes the pages during the build
# that publishes them.
#
# DOCS_VERSION is the minor to freeze, or empty for no cut at all (a
# prerelease: the rc train runs long, and every one of them would freeze
# another full copy of the docs). An already-cut minor is left alone, so
# building twice is a no-op the second time.
#
# DOCS_REQUIRE_REPORT=1 makes the build refuse to start without
# packages/docs/data/report.json, the coverage, test-results and benchmark
# numbers the release measured. The release passes it and nothing else does: a
# local build and the CI build gate have no report and render those pages
# without figures, which is fine for them and would not be fine for the site
# people read.
FROM source AS build
# The full versioned site can exceed Node's default heap during the client
# bundle. Keep the build bounded and let constrained builders choose a limit.
ARG DOCS_NODE_HEAP_MB=4096
ENV NODE_OPTIONS=--max-old-space-size=${DOCS_NODE_HEAP_MB}
# Page timestamps and historical module links need Git only during the site
# build. Keep history out of source/typecheck so commits do not invalidate
# otherwise unchanged test inputs.
RUN apk add --no-cache git \
 && git config --system --add safe.directory '*'
COPY .git ./.git
ARG DOCS_VERSION=""
ARG DOCS_REQUIRE_REPORT=""
ARG DOCS_BENCH_PACKAGES=""
ARG DOCS_EXPERIMENTS=""
ARG DOCS_REPORT_COMMIT=""
ARG DOCS_MODULE_VERSIONS=""
ARG DOCS_BINARY_SIZES_VERSION=""
ARG DOCS_BINARY_SIZES_ARCHIVE=""
ENV DISPAT_DOCS_REQUIRE_REPORT=${DOCS_REQUIRE_REPORT}
ENV DISPAT_DOCS_MODULE_VERSIONS=${DOCS_MODULE_VERSIONS}
ENV GITHUB_SHA=${DOCS_REPORT_COMMIT}
ENV DISPAT_DOCS_BINARY_SIZES_VERSION=${DOCS_BINARY_SIZES_VERSION}
ENV DISPAT_DOCS_BINARY_SIZES_ARCHIVE=${DOCS_BINARY_SIZES_ARCHIVE}
# The per-package freshness check, before anything is built.
#
# The release's report stage measured a set of modules and said which; the
# report has to carry every one of them, or a page would ship with a package
# silently absent from a table that lists the others. Checked here rather than
# in the site's own code because a missing section renders as an empty table
# and an empty table reads as "this package has no benchmarks".
#
# It also checks that every frozen docs version carries the benchmarks and
# experiments pages, and that its sidebar lists them. Each version reads its
# own archived report; missing historical records are identified on the page.
# A page the sidebar does not list is the same failure with the file present:
# the build succeeds, the page ships, and no reader of that version has a way
# to reach it.
RUN <<'EOF'
set -eu
[ -n "${DOCS_BENCH_PACKAGES}${DOCS_EXPERIMENTS}" ] || exit 0
for pkg in ${DOCS_BENCH_PACKAGES}; do
  grep -q "\"path\": \"${pkg}\"" packages/docs/data/report.json || {
    echo "the release measured ${pkg} but data/report.json carries nothing for it" >&2
    exit 1
  }
  echo "report carries ${pkg}"
done
# The same check for the experiments: the two experiment stages ran their
# campaigns and said which cells they recorded, and a cell missing from the
# report is a row missing from a table that lists the others, which reads as a
# cell that was never run rather than as one that was lost.
for cell in ${DOCS_EXPERIMENTS}; do
  grep -q "\"id\": \"${cell}\"" packages/docs/data/report.json || {
    echo "the release recorded ${cell} but data/report.json carries nothing for it" >&2
    exit 1
  }
  echo "report carries ${cell}"
done
for dir in packages/docs/versioned_docs/version-*; do
  [ -d "$dir" ] || continue
  sidebars="packages/docs/versioned_sidebars/${dir##*/}-sidebars.json"
  for page in benchmarks experiments; do
    [ -f "$dir/internals/$page.mdx" ] || {
      echo "$dir has no internals/$page.mdx: the measured numbers would reach the current docs and not that version" >&2
      exit 1
    }
    grep -q "\"id\": \"internals/$page\"" "$sidebars" || {
      echo "$sidebars does not list internals/$page: that version's page would build with no way to reach it" >&2
      exit 1
    }
  done
done
EOF
RUN if [ -n "${DOCS_VERSION}" ] && [ ! -d "packages/docs/versioned_docs/version-${DOCS_VERSION}" ]; then \
      pnpm --filter dispat-docs exec docusaurus docs:version "${DOCS_VERSION}"; \
      echo "cut docs version ${DOCS_VERSION}"; \
    fi \
 && if [ "${DOCS_REQUIRE_REPORT}" = "1" ]; then export DISPAT_DOCS_REPORT_VERSION="${DOCS_VERSION}"; fi \
 && pnpm --filter dispat-docs build
# Cache-only placeholder metadata must never become published site content.
RUN ! grep -R -F '0.0.0-cache' packages/docs/build

# The build produces two different kinds of thing, and both go back to the
# package folder:
#
#   build/            the site — output, gitignored, read by the publish stage
#   versioned_docs/   the snapshot — tracked source, picked up by the release
#   versioned_sidebars/   commit that follows the build
#   versions.json
#   static/test-reports/   preserved release measurements, committed with the docs
#   static/binary-sizes/   exact CLI release sizes, committed with the docs
#   plugins/historical-links/refs.json   source commits for each documentation line
#
# They are staged together because `--output type=local` writes a stage's whole
# filesystem to one destination. The three source paths are copied only if they
# exist: before the first stable release none of them do.
FROM build AS staged
RUN mkdir -p /out \
 && cp -R packages/docs/build /out/build \
 && for p in versioned_docs versioned_sidebars versions.json; do \
      if [ -e "packages/docs/$p" ]; then cp -R "packages/docs/$p" "/out/$p"; fi; \
    done \
 && if [ -d packages/docs/static/test-reports ]; then \
      mkdir -p /out/static \
      && cp -R packages/docs/static/test-reports /out/static/test-reports; \
    fi \
 && if [ -d packages/docs/static/binary-sizes ]; then \
      mkdir -p /out/static \
      && cp -R packages/docs/static/binary-sizes /out/static/binary-sizes; \
    fi \
 && mkdir -p /out/plugins/historical-links \
 && cp packages/docs/plugins/historical-links/refs.json /out/plugins/historical-links/refs.json \
 && cp packages/docs/plugins/historical-links/modules.json /out/plugins/historical-links/modules.json

FROM scratch AS export
COPY --from=staged /out /
