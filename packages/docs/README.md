# docs

Open the documentation site at <https://dispat.dev/>. This Docusaurus project contains the site and its live demo player. The CLI and libraries are written in Go.

The site is a released package. dispat discovers it as a folder of the `packages` space declared in the root
[`dispat.yaml`](../../dispat.yaml), and everything it says about itself lives in [`dispat.yaml`](./dispat.yaml) here.
dispat ships it through a release run just like the binaries.

Edit the pages in [`docs/`](./docs). They use Markdown, with optional frontmatter for page metadata.
Ordering and navigation labels live in [`sidebars.ts`](./sidebars.ts).

The Docusaurus docs plugin falls back to the opening paragraph for each page's `<meta name="description">`
(`frontMatter.description ?? excerpt`). The landing page is [`src/pages/index.tsx`](./src/pages/index.tsx). The shared
logo comes from the repository's `imgs/` folder, mounted through `staticDirectories` instead of copied.

## Development

Run everything from the **repository root**. This directory is the pnpm workspace root.

```sh
pnpm install                            # once; installs this package's dependencies
pnpm docs:start                         # dev server on http://localhost:3000/
pnpm docs:build                         # production build into packages/docs/build
pnpm --filter dispat-docs typecheck     # tsc, no emit
```

The landing-page distribution counter reads `/downloads.json`. Production refreshes it through the scheduled workflow;
both the job and the visible browser refresh every 15 minutes, and the browser receives no GitHub or Google Cloud credential. For a local value, run:

```sh
pnpm --filter dispat-docs downloads:refresh
```

The script runs the Go collector in Docker and uses `GITHUB_TOKEN` when exported, otherwise the token from an existing
authenticated `gh` CLI session. It writes a gitignored development snapshot. Docker Hub needs no token. A normal local
site start works without this optional step and shows the unavailable state until a snapshot exists. Repeat the refresh
command for a newer local measurement. The development server serves the generated file; a production build and
`pnpm serve` exclude it. See [the counter reference](./docs/internals/download-counter.md) for counting semantics.

Node comes from [`.nvmrc`](./.nvmrc). The root `package.json` sets pnpm in its `packageManager` field, and CI pins both
tools from these two files. You can also run any pnpm command like `pnpm start` or `pnpm build` from inside this
folder, because pnpm finds the workspace root automatically.

## Design system

The site is styled as a maintainer's field manual: quiet paper and ink, pine links, thin rules, and mostly square
edges. The shared tokens live in [`src/css/custom.css`](./src/css/custom.css): `--site-paper`, `--site-ink`,
`--site-muted`, `--site-rule`, and `--site-wash` define both themes. Infima variables map onto them so the landing
page and documentation share the same palette. Dark remains the default, and the theme toggle is available.

Body text uses the system sans-serif stack at 16px. `--site-serif` supplies normal-weight Georgia headings;
`--site-mono` supplies system monospace for commands and small labels. These stacks need no font download.
Use spacing and rules to separate content; avoid decorative gradients, shadows, and floating cards. Landing-only
layout belongs in [`src/pages/index.module.css`](./src/pages/index.module.css). Preserve focus outlines, reduced-motion
behavior, scrollable code blocks, and the mobile sidebar's viewport sizing when changing shared styles.

## Writing and organizing Next docs

Edit the unreleased pages in `docs/` and their navigation in `sidebars.ts`. Group guides by what the reader is trying
to do; keep command and configuration references available for looking up exact behavior. The FAQ groups common
questions by setup, planning, recovery, repositories, CI, and design choices.

Start a page with its purpose and the first useful action. Explain a technical term before relying on it, separate
conditions from instructions, and keep failure or recovery limits beside the action they affect. Preserve command
syntax, examples, and existing heading anchors when moving sections. If a heading changes, give it its previous
explicit anchor so old links continue to work. Released snapshots have their own content and saved sidebars.

## The build is the link checker

The `docusaurus.config.ts` file sets `onBrokenLinks`, `onBrokenAnchors`, and `onBrokenMarkdownLinks` to `throw`. Every
relative link and every `#anchor` resolves at build time, so a dead link fails the build instead of shipping. The build
job in [`.github/workflows/tests.yml`](../../.github/workflows/tests.yml) runs this check for every change to this
package and does nothing else, because deployment belongs to the release run.

The production container build includes Git history for page timestamps and historical module links. Only the
`build` stage copies it; the `typecheck` target uses the source files without repository history, so an unrelated
commit does not invalidate its test inputs.

The `baseUrl` is `/`, served at [dispat.dev](https://dispat.dev/). Routes are registered with the base URL already
included, so route internal links in a `.tsx` page through `@docusaurus/Link` or `useBaseUrl` anyway: the habit keeps
every link correct if the base ever changes again, and `Link` is what makes navigation client-side.

## Search

Search uses [`@easyops-cn/docusaurus-search-local`](https://github.com/easyops-cn/docusaurus-search-local). The index
builds with the site and ships in the artifact, so you need no Algolia account, no crawler, and no API key in a public
repository. Match its `docsRouteBasePath` to `docs.routeBasePath` (`/`), or it silently indexes nothing.

That same `/` is why the index covers only the doc pages. The plugin treats every route under `docsRouteBasePath` as a
doc, and `/` is the parent of everything. The landing page is classified as a doc, matches none, and drops out, so
`indexPages` cannot rescue it and search engines see it through the sitemap instead.

Read [`static/robots.txt`](./static/robots.txt) for details on `robots.txt` and `sitemap.xml`. Served at the domain
root of dispat.dev, the file is authoritative, and it names the sitemap that enumerates the pages.

## Installable, and offline for those who ask

Use [`@docusaurus/plugin-pwa`](https://docusaurus.io/docs/api/plugins/@docusaurus/plugin-pwa) to make the site
installable and let the search index serve without a network. This plugin is pinned to the exact same version as
`@docusaurus/core`, just like every other Docusaurus package here.

**Offline caching is opt-in.** The `offlineModeActivationStrategies` field uses the plugin's default trio
(`appInstalled`, `standalone`, `queryString`), so a visitor following a link never downloads the ~6 MB precache, a
third of which is `search-index.json`. Install the app or open it standalone to turn caching on, because setting this
to `always` spends bandwidth on everyone. A service worker registers either way, and its fetch handler does nothing
when offline mode is off to keep the site installable for everybody.

Two path rules look alike but act differently:

- **`pwaHead` entries are `baseUrl`-aware.** The plugin prefixes any `href` or `content` value that has a file
  extension; with the base at `/` the prefix is invisible, but `#1b1b1d` and `yes` still pass through untouched. The
  top-level `headTags` array is *not* aware, so it emits verbatim.
- **[`static/manifest.json`](./static/manifest.json) is a plain static file.** Nothing rewrites its contents. Every URL
  inside it is spelled out in full, with the trailing slash: behind the load balancer a slashless path is a missing
  object, not a redirect, so the four shortcut URLs carry theirs.

`scope` and `start_url` are `/`, which a dedicated domain makes correct: dispat.dev serves nothing but this site, so
the app window owns the origin, and `/` matches the worker's own scope exactly because the plugin emits `build/sw.js`
at `/sw.js` and a worker's scope defaults to its directory.

The mark is a vector: [`imgs/logo.svg`](../../imgs/logo.svg) draws it on a 9-unit grid (an outlined square of side 6
with a 1-unit stroke, and a filled square of side 6 offset by 3), with `logo-dark.svg` as the light-filled dark-theme
variant. The navbar picks between them through `srcDark`, the landing hero through `ThemedImage`, and
[`static/favicon.svg`](./static/favicon.svg) carries its own `prefers-color-scheme` rule because a favicon follows the
browser's scheme, not the site's toggle.

[`scripts/render-logo.py`](../../scripts/render-logo.py) generates `imgs/logo.png` for the README and social card,
the icons in [`static/img/`](./static/img), and `static/favicon.ico`. It draws the grid
as integer-pixel rectangles instead of resizing anything, so the edges stay strict at every size. Regenerate after any
change to the mark:

```sh
python3 scripts/render-logo.py
```

The icons are flattened onto white there, because iOS composites `apple-touch-icon` alpha onto black and the Android
splash draws the icon over `background_color`, so a dark mark on transparency disappears in both. Chrome requires the
512 image for installability, so you cannot drop it. The maskable art is 288 px because the safe zone is the centred
circle at 80% of the canvas, and the largest square inside a 409.6 px circle has side 409.6/√2.

The plugin returns early unless `NODE_ENV=production`, so **nothing appears in `pnpm docs:start`**. Run a build, then
run `pnpm --filter dispat-docs serve` and open `http://localhost:3000/?offlineMode=true` to test this. Service
workers need a secure context, which `localhost` provides and a LAN IP does not.

Cache Storage stays empty *without* that query string, which means the feature is working. Check DevTools → Application
→ Manifest to verify, because Lighthouse dropped its PWA category in Chrome 129.

A registered service worker outlives the plugin that installed it. Back PWA support out by shipping one release where
`swCustom` calls `self.registration.unregister()` and purges the caches. Delete the plugin only after that release
ships.

## Demo animations

The landing page plays shared [Remotion](https://www.remotion.dev) scenes directly through Remotion Player.
The repository README and commit-messages page use GIF exports from the same source. Run `demo/render.sh` when
updating those exports. See [`demo/README.md`](./demo/README.md) for the scenes, browser checks, and asset budgets.

## Release

dispat releases the `docs` package like any other. It has `keep: true` dependencies on `dispat` and on `infra`, so the
site rebuilds after the CLI it documents and deploys after the footprint it lands on:

| Stage     | Script                                                   | What it does                                                                             |
|-----------|----------------------------------------------------------|------------------------------------------------------------------------------------------|
| `download` | the `binary-sizes` script                               | This reads the exact CLI release's asset sizes from GitHub. It runs beside the three stages below. |
| `experiment` | the `experiments` script                              | This runs the release experiments against the `dispat-alpine` image the same run published. |
| `measure` | the `build-experiments` script                           | This runs the LLVM build experiments, after the release experiments so the two timed campaigns never share the runner. The `env` block of [`dispat.yaml`](./dispat.yaml) sets the workload, profile and per-cell limit. |
| `report`  | the `test-report` script                                 | This measures the test report, which reads both experiment stages' records, into `data/`. |
| `build`   | the `build` script in [`dispat.yaml`](./dispat.yaml)     | This runs the containerised production build via [`Dockerfile`](./Dockerfile) and exports it back into the package folder. It freezes a `versioned_docs` snapshot on the way, once per **stable minor** release. The build uses the `DOCS_VERSION` build arg, and prereleases cut nothing. |
| `publish` | the `deploy-docs` script in [`dispat.yaml`](./dispat.yaml) | This syncs `build/` into the Cloud Storage bucket behind [dispat.dev](https://dispat.dev/), sets the cache lifetimes, and invalidates the CDN. It refuses to run outside CI. |

Tags use the format `packages/docs/v<version>`. The files `versioned_docs/`, `versioned_sidebars/`, and `versions.json`
are **source**, not build output. A script writes them once, and you edit them by hand afterwards, so they remain
tracked in [`.gitignore`](./.gitignore).

Stable builds also preserve the full measured report in `static/test-reports/<minor>.json`, the source commit
for that documentation line in `plugins/historical-links/refs.json`, and its planned Go module versions in
`plugins/historical-links/modules.json`. These paths are exported from Docker and
committed with the release. The build checks the report against the source commit passed in `DOCS_REPORT_COMMIT`.
Ordinary builds never replace archives; prerelease reports belong only to Next.

Historical pages load their own archive. Where complete older reports were not retained, the page identifies
missing details and shows only recovered evidence with its original release-run link. It never substitutes the
latest measurement. The preserved report for a minor is its latest available patch run, with that exact patch
and commit identified.

Historical source links, including the test plan and TinyGo sources, resolve to recorded Git commits. Internal
links keep the selected documentation version. Pages added retrospectively say so, rather than presenting later
experiments as results measured for an earlier release.

The release passes all six `DISPAT_WORKSPACE_<KEY>_VERSION` values to the docs build. Historical API links use this
plan record, so a combined release can link to the module version it is about to tag even though finalize creates
that tag after the site build. Older documentation lines without a module record resolve the newest stable tag
reachable from their recorded source commit.

## Requirements

Install Node 20 or later and pnpm from the root `packageManager` field. The container build and plugin tests use Node 22, as specified in `Dockerfile`. You need
no global installs, because `corepack enable` or `pnpm/action-setup` is enough.

Run `pnpm --filter dispat-docs typecheck` and `pnpm --filter dispat-docs test` before building. The Docker
`typecheck` target runs both gates, including the historical report and link regressions. It also runs the collector’s
format, race, vet and coverage checks through `download-counter/test.sh`, with a 95% statement floor. The Node test
command enforces 95% line and branch coverage for the browser counter model; it does not change coverage requirements
for unrelated plugins.

## Licence

The site implementation is [MIT licensed](../../LICENSE). The [CCME specification](../../specs/ccme-spec/SPEC.md)
is separately licensed under [GPL-3.0-or-later](../../specs/ccme-spec/LICENSE); quoted or adapted specification material
retains those terms. Fonts and other third-party assets retain their own licence notices.
