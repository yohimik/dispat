# Demo animations

The animated demos embedded in the repository README, on the documentation landing page, and on the documentation
pages they illustrate. Each one is an illustrated story, not a screen recording: package cards from web, service, game, and native workspaces (some
never joining a plan, because most of a monorepo is not in any given release), propagation lighting the edges,
manifests rewritten in place, and the CLI's own plan glyphs (`● changed`, `⊘ skipped`, `↻ catch-up`) telling it.
Every scene carries its own terminal at the bottom of the stage: the command that causes the next beat is typed
there, the pretty log's lines print at the moment the diagram shows the state they report, and every piece of text
is typed or printed the way a terminal would, never faded. Regenerating them takes one command:

```sh
brew install ffmpeg gifsicle
packages/docs/demo/render.sh
```

`render.sh` installs [`illustration/`](./illustration)'s dependencies on first run and renders the
[Remotion](https://www.remotion.dev) compositions used by the two committed GIFs in
[`imgs/`](../../../imgs). The landing page plays the React scenes directly with Remotion Player; it does not download
video exports. The source scenes are shared with the export tooling.

Every composition runs at twenty frames per second (`Root.tsx`). Terminal commands share a rate of 14 characters per second, with separate reading holds. Command length determines typing time. The
`Master` composition is the whole release story, forty-five seconds in five scenes; `Heal` is a cut of its timeline
(`SCENES` in [`src/Master.tsx`](./illustration/src/Master.tsx)), and the rest are their own storyboards. `Order` in
particular is not a cut: the master fails api on purpose, and the graph-not-a-list slide wants the run that
completes. The landing page's carousel pairs each CLI README key-feature bullet with its live scene (`FEATURE_MEDIA` in
[`DemoCarousel`](../src/components/DemoCarousel/index.tsx)), in the README's order, and follows them with the
`EXTRA_SLIDES` defined there. The asset column is a stable scene key; only the two GIF rows produce committed media:

| Composition | Asset | Story | Embedded in |
|---|---|---|---|
| `Master` | `demo-release.gif` | All five scenes in one take. | the repository [README](../../../README.md), and [concepts](../docs/concepts.md) (`release`) |
| `Infra` | live scene | A versioned Terraform package rebuilds temporary state from known resources, saves a plan, and applies it while backend and frontend build independently. Both deployments wait for the apply. Git tags record completion without a separate progress database or persistent state bucket in this setup. | the carousel: "Terraform", and [Terraform example](../docs/examples/terraform.md) (`terraform`) |
| `Order` | `demo-order` | The run that completes: builds and publishes in dependency order, in parallel, the API Docker build waiting for core’s published Go module and the derived web image waiting for both the published API image and the built npm SDK assets, while that SDK builds from its local workspace during utils’ publish, and all five selected packages finishing. | the carousel: "Build and publish in dependency order", and [spaces: the provider relation](../docs/configuration/spaces.md#the-provider-relation) (`order`) |
| `Blast` | `demo-blast`, `demo-blast.gif` | The same commit planned twice. As `feat(core)` only core releases; amended to `feat(core)^^` the whole consumer closure joins the plan, and utils, a provider, stays unchanged either way. | the carousel: "Blast radius written in the commit", [commit messages: inline directives](../docs/reference/commits.md#inline-directives) (`blast`), and the GIF on the released copies of that page |
| `Heal` | `demo-heal` | api fails and web is skipped (`W194`) while independent core, utils, and sdk still ship. Repair the failing test, commit it, and rerun the same command: the plan names api and web as catch-up releases (`W193`) and finishes them. | the carousel: "Fix and rerun", and [recovery](../docs/reference/releasing/recovery.md#continue-after-a-dependent-build-fails) (`heal`) |
| `Control` | `demo-control` | One package card answers a series of commits: a feat bumps it, `%beta` starts a prerelease train, a breaking change mid-train moves the whole train to the next major, `%beta>stable` graduates it there, `Release-As: none` holds it, `Release-As: auto` resumes it. | the carousel: "Release control from commits", and [commit messages: channels and prereleases](../docs/reference/commits.md#channels-and-prereleases) (`control`) |
| `Polyglot` | `demo-polyglot` | One manifest after another opens in the same editor and the version write happens in place, package.json to go.mod to Cargo.toml to pom.xml to pubspec.yaml to Info.plist to a Dockerfile, with the plist's build number pointedly untouched. | the carousel: "Polyglot by construction", and [autoVersion](../docs/configuration/autoversion.md#choose-what-to-update) (`polyglot`) |
| `Terminal` | `demo-terminal` | Three package rows, each with its own step set inside one run: core with the run's own records after its publish, api nesting `[changelog, commit --tag]` before its publish so the run skips both (`W226`, `W223`), utils running `dispat github` from announce; then `dispat changelog -p core` alone finds core outside the window. | the carousel: "Every release step is also a command", and [release steps](../docs/reference/releasing/steps.md#a-worked-example) (`terminal`) |
| `Compute` | `demo-compute` | An npm workspace preview proposes one dependency and two initial versions with manifest evidence. A separate `--write` command applies the reviewed changes. | the carousel: "Discover dependencies from your package manifests", and [`dispat compute`](../docs/cli/compute.md) (`compute`) |
| `Run` | live scene | `dispat run tests --since HEAD~1 --consumers`: the checked fixture runs utils, then api and sdk, then the transitive web consumer; nothing releases, while core, docs, and mobile remain unselected. | the carousel: "Scripts for what changed", and [`dispat run`](../docs/cli/run.md#how-the-selection-works) (`run`) |
| `Distribution` | `demo-distribution` | Compare the signed graph in compilation, compiled commands for choreographers in hybrid and independent plans in interpretation. Only the orchestrator publishes and records releases. | the carousel: "Three modes of distributed execution", and [distributed execution: choosing a mode](../docs/distributed-execution.md#choosing-a-mode) (`distribution`) |
| `Pinned` | `demo-pinned` | Two pinned miners disagree. The sender records the mismatch on Sonic and admits a third miner. The matching pair earns the payout, then delivers artifacts for a local check. | the carousel: "Smart contracts with pinned miners", and [running tasks on miners](../docs/configuration/mining.md#estimate-a-sonic-job) (`pinned`) |
| `Bonded` | `demo-bonded` | A challenger contests two bonded miners’ matching result. The jury reruns the task and upholds the result. After the appeal window, settlement pays the miners and they deliver. | the carousel: "Smart contracts with bonded miners and a jury", and [how a bonded job runs](../docs/marketplace/bonded-jobs.md) (`bonded`) |
| `Single` | `demo-single` | The single-package example's own configuration (two scripts, one entry with its flow), a scoped commit, the status line, and a release leaving the `app@0.1.0` tag and `src/CHANGELOG.md` under the card; no GitHub release, since nothing exports `DISPAT_EXPORT_GITHUB`. | the carousel: "One package, no monorepo", and [a single package](../docs/examples/single-package.md#a-manifest-inside-the-package-folder) (`single`) |
| `Hooks` | `demo-hooks` | Three package rows across two spaces, the same stage strip in each, with only that package's configured hooks above it and announce only where the flow sets it and the libs login visibly shared, while core's print-env hook writes the `DISPAT_*` environment into the terminal. | the carousel: "Stages, hooks, and one environment", and [spaces: stages and hooks](../docs/configuration/spaces.md#stages-and-hooks) (`hooks`) |
| `Standalone` | `demo-standalone` | Start in sdk with `--polyrepo=false`. Only sdk is locked, published and tagged. | the carousel: "Release one repository with polyrepo disabled", and [linked repositories: releasing one peer alone](../docs/choreographed-repositories.md#releasing-one-peer-alone) (`standalone`) |
| `Polyrepo` | `demo-polyrepo` | A pointer update in platform selects sdk and api. The control repository records their tags while web stays unchanged. | the carousel: "Coordinate releases from a control repository", and [control repository: why it works](../docs/control-repository.md#why-it-works) (`polyrepo`) |
| `LinkedRepos` | `demo-linked` | Preview a star from api, then stage forward and reverse links with sdk and web for review. | the carousel: "Link repositories through two-sided submodules", and [linked repositories: linking the fleet](../docs/choreographed-repositories.md#linking-the-fleet-with-dispat-compute) (`linked`) |
| `Fleet` | `demo-fleet` | Discover the fleet from web, then publish sdk, api and web in order. Each consumer records its provider link before publishing. | the carousel: "Release a choreographed fleet from any peer", and [linked repositories: settling the links](../docs/choreographed-repositories.md#settling-the-links-before-a-package-publishes) (`fleet`) |
| `Why` | live scene | A concrete dispat workflow: read the package graph, plan affected releases, publish providers before consumers, and use Git tags to plan unfinished work. | the carousel: "Build and publish one dependency graph", and [dispat beside other release tools](../docs/comparison.md) (`how-it-works`) |
| `Aqua` | `demo-aqua` | The checked Aqua fixture is scanned through an imported package file, then its literal CLI version is updated while a dynamic private package is safely skipped. | the carousel: "Aqua manifests, read and rewritten directly", and [Aqua example](../docs/examples/aqua.md#inspect-and-update-the-pin) (`aqua`) |
| `Math` | live scene | The same explicit inputs (history, reachable tags, graph, configuration) produce the same plan, without a persistent release cache, database, or clock-based version decisions. Recorded tags make completed versions safe to skip on reruns; an unrecorded publication is adopted only on a verified identity (`W196`). The parser advances through each commit without backtracking. | the carousel: "Deterministic plans and recorded completion", and [architecture: planning](../docs/internals/architecture.md#planning) (`math`) |
| `Progress` | live scene | Confirmed tags record completed work. A run stopped after npm accepted a version and before its tag; the next run adopts it on matching integrity (`W196`) and would refuse another artefact (`E198`); without that check, rerunning npm publish is unsafe. | the carousel: "Recorded progress and verified adoption", and [recovering from a failed run](../docs/reference/releasing/recovery.md#recover-an-npm-publication-without-a-release-tag) (`progress`) |
| `Glue` | `demo-glue` | Three acts: `dispat if` branching on `ENV=prod`, `dispat replacer` swapping a Gradle coordinate and a README install line, and the local-link bracket: `autowriter --link-local` writing the go.mod `replace`, tests against the tree, `--unlink-local`, and `scanner --root-only --verify-unlinked`. | the carousel: "The glue between the steps", and [pipelines: the link bracket](../docs/reference/pipelines.md#testing-against-the-working-tree-the-link-bracket) (`glue`) |
| `For` | `demo-for` | A game engine change selects engine, game, and native packages. One command runs per package in dependency order through `DISPAT_ITEM`. | the carousel: "Run a command for each selected package", and [`dispat for`](../docs/cli/for.md#changed-and-unchanged-packages) (`for`) |
| `Lock` | live scene | Each run pushes a unique lock object with holder metadata; release removes it with an object-ID lease, so cleanup cannot delete another run's lock. A rejected second run plans and publishes nothing. | the carousel: "One release at a time", and [the release lock](../docs/reference/releasing/release-lock.md#what-a-blocked-run-looks-like) (`lock`) |

Scene data lives in one registry, [`src/models/demo-scenes/scenes.ts`](../src/models/demo-scenes/scenes.ts): each
scene's component loader, duration, still frame, canvas, title, description and transcript commands. The carousel and
the documentation embed both read it. To show a scene on a page of the unreleased documentation, import the component
at the top of the page and write one line under the section it restates, introduced by one sentence:

```md
import {DemoScene} from '@site/src/components/DemoScene';

<DemoScene name="distribution" />
```

The import keeps the component and the registry out of every page that has no embed: they are not registered with
`MDXComponents`, which every page loads. For the same reason its styles are a string in
`src/components/DemoScene/styles.ts`, written once per page by React, and not a CSS module: Docusaurus puts every CSS
module into the one stylesheet all pages load. `registry.test.mjs` checks that a page imports the component exactly
when it embeds a scene. The name is the scene's `id` in the registry; an unknown name fails the build. The static page carries the title, the
description and the commands in a closed `<details>`, so the page says everything without the animation and search
indexes that text. The canvas box is reserved at its aspect ratio, so nothing shifts when the scene arrives. Remotion
Player and the scene download in their own chunks only once the embed comes within 600 pixels of the viewport; a page
without an embed loads neither. A loaded scene plays only while a fifth of it is on screen and the tab is visible,
and it stays mounted but paused when scrolled away, so scrolling back resumes it rather than restarting it. Reduced
motion starts on the still frame, play, pause and replay are buttons, and a failed download leaves the text and a
retry. Below 720 pixels of column width the scene uses the portrait layout, narrowed to fit one screen. Each scene is
embedded on at most one page, and `src/models/demo-scenes/registry.test.mjs` checks every embed's name.

The scenes restate the documentation's claims:
[concepts](https://dispat.dev/concepts/),
[commit messages](https://dispat.dev/reference/commits/), and
[recovering from a failed run](https://dispat.dev/reference/releasing/recovery/). The palette and the
`#101713` background come from the documentation theme, the log captions use the pretty mode's colors, and the type
is JetBrains Mono throughout, so the animations read as the same product as the site and the terminal.

The live player reserves a fixed 1920×800 canvas beneath the page heading. It crops the unused top 280 pixels from
1920×1080 scenes; Aqua lays out its content directly in the shorter canvas. Playback and slide controls sit immediately
below that canvas, before the description, so changing slides or closing the transcript does not move the controls.
The transcript keeps the reader's open or closed choice across slide changes. Captions and open transcripts reserve the tallest content at the current width, so their text column and the page below stay in place. Failure feedback overlays the player without shifting that text. Selecting a scene loads only that scene’s chunk; the current scene and its caption stay visible until the selection is ready. Scene loading displays no indicator or cancel button. Choosing another scene supersedes the pending selection; a late download cannot replace the newer choice. A failed load keeps the current scene available and offers a retry.

The player follows the site's light or dark theme through scoped `--demo-*` CSS variables. Standalone exports use the
dark fallback palette. Below 720px, shared scenes use a 720×1280 portrait layout with stacked cards and a wrapped terminal. The whole diagram fits the page without horizontal panning. Reduced motion starts on a still frame, and playback requires an explicit action.

The silent player starts muted and allocates no audio tags or audio context. The shared font loader requests only upright regular and bold Latin faces.

Run the browser checks against a locally served production build:

```sh
PLAYWRIGHT_RUNTIME=/path/to/node-runtime node packages/docs/demo/playwright-smoke.mjs \
  http://127.0.0.1:3000/ output/playwright/demos
```

`PLAYWRIGHT_RUNTIME` must contain a `node_modules/playwright` installation. The checks record desktop and mobile
playback in both themes and capture each slide. They also verify transcript state, control placement, keyboard
navigation, and reduced motion. `playwright-navigation.mjs` additionally checks delayed and failed scene loads, rapid selection, retries, and the shared sidebar category controls in both themes and current and historical docs. `playwright-anchors.mjs` verifies that page and version navigation clears stale heading anchors while preserving explicit links and browser history. Run both with the same arguments. `playwright-mobile.mjs` checks every portrait scene at three points in its timeline and its paused still. An optional fourth argument names one feature for a focused recheck. `playwright-menu.mjs` checks the mobile overlay height, on-screen clickable links in both menu panels, keyboard close/navigation, and reopening after browser back on landing, current docs, and 1.7 docs at 320, 390, 768, and 996px in both themes. `playwright-resources.mjs` checks silent autoplay, font requests, and audio allocation. `playwright-pages.mjs` checks shared page and code-block widths using `DISPAT_DOCS_URL` and `DISPAT_PAGES_OUTPUT`. `playwright-captions.mjs` checks stable text geometry across all scenes with the transcript open and closed, plus the landing section order. `playwright-stories.mjs` records every complete story at 1× and checks terminal text for horizontal overflow throughout playback. `playwright-embeds.mjs` finds every `<DemoScene>` in `docs/` and checks each embed at 1280, 390 and 320px in both themes: no console errors, no player download before the embed nears the viewport, playback while visible and a pause when scrolled away, the reduced-motion still, the transcript in the static HTML, no layout shift or horizontal overflow, and a failed download's retry. An optional fourth argument names one scene.

Browser assertions must check viewport intersection and hit testing for mobile menu links; a visibility-only
assertion previously missed links clipped outside the viewport. Keep clipping on the outer drawer so translated
secondary panels remain reachable. When upgrading Docusaurus, review the sidebar category and version-dropdown
overrides against upstream, including explicit anchors, version-switch query parameters, and browser back/forward
behavior.

Validate command examples against a built CLI before changing their scenes:

```sh
DISPAT_DEMO_BIN=/absolute/path/to/dispat python3 packages/docs/demo/fixtures/verify.py
DISPAT_DEMO_BIN=/absolute/path/to/dispat python3 packages/docs/demo/fixtures/verify-release.py
DISPAT_DEMO_BIN=/absolute/path/to/dispat python3 packages/docs/demo/fixtures/verify-infra.py
DISPAT_DEMO_BIN=/absolute/path/to/dispat python3 packages/docs/demo/fixtures/verify-control.py
```

The verifiers use disposable Git repositories and check the displayed Compute, Run, For, and utility command results. Separate fixtures exercise scheduling, interrupted releases, infrastructure apply ordering, and every release-control directive. Animation timing remains separate from those command results.

The README gif is budgeted at 2.5 MiB and `render.sh` fails when a regeneration exceeds it. `pnpm studio` inside
`illustration/` opens the Remotion studio for editing the scenes.
