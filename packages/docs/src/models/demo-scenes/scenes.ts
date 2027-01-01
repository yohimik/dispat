import {createElement, type ComponentType} from 'react';
import aquaFixture from '../../../demo/fixtures/aqua/expected.json';
import computeFixture from '../../../demo/fixtures/compute/expected.json';
import forFixture from '../../../demo/fixtures/for/expected.json';
import runFixture from '../../../demo/fixtures/run/expected.json';
import {releaseCommands, verifyCommand} from '../../../demo/illustration/src/execution-commands';
import {controlCommands, fleetCommands, linkCommands, localRelease} from '../../../demo/illustration/src/repository-commands';
import {findDemoScene} from './playback';

// The one registry of the live Remotion scenes. The landing-page carousel and
// the documentation embed both read it: the component each scene loads, its
// canvas, and the text that stands in for it (title, description, and the
// commands its terminal types). Each loader is its own chunk, fetched only
// when a reader is about to see that scene.

/** Every composition runs at twenty frames per second (`Root.tsx`). */
export const DEMO_SCENE_FPS = 20;
/** 1920×1080 scenes keep their export title strip above the shared canvas. */
export const DEMO_EXPORT_SOURCE_HEIGHT_PIXELS = 1080;
export const DEMO_EXPORT_TITLE_CROP_PIXELS = 280;
/** Aqua lays its content out directly in the shorter canvas. */
const CANVAS_SOURCE_HEIGHT_PIXELS = 800;
const NO_CROP_PIXELS = 0;
/** Scenes whose last beat is the summary rest this long before their end. */
const SUMMARY_STILL_LEAD_FRAMES = 40;
const WHY_STILL_FRAME = 340;
const GLUE_STILL_FRAME = 420;

export interface LoadedDemoScene {
  component: ComponentType;
  /** Frames at `DEMO_SCENE_FPS`. */
  duration: number;
  /** The frame a paused or reduced-motion player shows, when a third of the way in is not meaningful. */
  stillFrame?: number;
}

export interface DemoSceneDefinition {
  /** Stable key: the carousel's slide id and the documentation embed's `name`. */
  id: string;
  /** The carousel button's word or two. */
  name: string;
  /** A short visible caption for the documentation embed. */
  title: string;
  /** What the animation shows, for a reader who cannot see it. */
  description: string;
  /** The commands the scene's terminal types, copyable from the transcript. */
  commands: string;
  sourceHeightPixels: number;
  cropTopPixels: number;
  load: () => Promise<LoadedDemoScene>;
}

const exportCanvas = {sourceHeightPixels: DEMO_EXPORT_SOURCE_HEIGHT_PIXELS, cropTopPixels: DEMO_EXPORT_TITLE_CROP_PIXELS};

export const DEMO_SCENES: readonly DemoSceneDefinition[] = [
  {
    id: 'release',
    name: 'Release story',
    title: 'One release from commit to catch-up',
    description:
      'Seven package cards from web, service, game and native workspaces, with docs and mobile never joining the plan. Two commits decide the blast radius: feat(core)^^ reaches every downstream consumer and fix(utils)^ its direct consumers. dispat status prints the plan. The release builds and publishes in dependency order, in parallel, with api waiting for core@1.5.0. api’s tests fail and web is skipped (W194) while core, utils and sdk publish. After the repair is committed, the same dispat command plans api and web as catch-up releases (W193) and publishes api and then web.',
    commands: [
      'git commit -m "feat(core)^^: add streaming api"',
      'git commit -m "fix(utils)^: close file handle leak"',
      'dispat status',
      'dispat',
      'git commit -am "chore(api): repair failing test"',
      'dispat',
    ].join('\n'),
    ...exportCanvas,
    load: () => Promise.all([
      import('../../../demo/illustration/src/Master'),
      import('../../../demo/illustration/src/title-timeline'),
    ]).then(([master, timeline]) => {
      // The page caption replaces the export's title strip, as in Heal.
      const Release: ComponentType = () => createElement(master.Master, {titles: false});
      return {component: Release, duration: timeline.MASTER_DURATION};
    }),
  },
  {
    id: 'order',
    name: 'Releases the graph',
    title: 'Release the graph, then finish what is left',
    description:
      'Run dispat release. The YAML shows shared build and publish scripts used by one package and a space containing multiple packages. Core and utils build independently, and SDK can build against utils in its local workspace. API waits for core’s published Go module. Its build fails, so web is skipped with W194. The core, utils and SDK tags remain published. Commit the API fix and run the same dispat release command. API and web are picked up as catch-up releases with W193. API publishes before web builds, and the three already published packages are not rebuilt or republished.',
    commands: 'dispat release\ngit commit -am "chore(api): repair failing test"\ndispat release',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Order').then((m) => ({
      component: m.Order, duration: m.ORDER_DURATION, stillFrame: m.ORDER_STILL_FRAME,
    })),
  },
  {
    id: 'blast',
    name: 'Blast radius',
    title: 'The commit chooses which packages release',
    description:
      'The same commit planned twice, with a terminal running dispat status after each version: as feat(core) only core releases, and amended to feat(core)^^ the whole consumer closure joins the plan while utils, a provider, stays unchanged.',
    commands: 'dispat status',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Blast').then((m) => ({component: m.Blast, duration: m.BLAST_DURATION})),
  },
  {
    id: 'heal',
    name: 'Fix and rerun',
    title: 'Fix a failed build and run again',
    description:
      'The API build fails and web, whose build takes the API’s publish as input, is skipped with W194. Independent packages core, utils, and SDK still publish. After repairing the test, the operator commits the change and runs dispat again: the plan names the API and web as catch-up releases (W193), tags preserve completed work, and the API and web finish their pending releases.',
    commands: 'dispat\n# Repair the failing test, then commit the change.\ngit commit -am "chore(api): repair failing test"\ndispat',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Master').then((m) => ({component: m.Heal, duration: m.HEAL_DURATION})),
  },
  {
    id: 'control',
    name: 'Release control',
    title: 'Prerelease trains and holds from commits',
    description:
      'One package card answers commits typed into a terminal: a feat bumps it, %beta starts a prerelease train, a breaking change arriving mid-train moves the whole train to 2.0.0-beta.0, %beta>stable graduates it there, Release-As: none holds it, and Release-As: auto resumes it, with the pretty log confirming each decision.',
    commands: 'dispat status',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Control').then((m) => ({component: m.Control, duration: m.CONTROL_DURATION})),
  },
  {
    id: 'polyglot',
    name: 'Polyglot',
    title: 'Versions written in place in each manifest',
    description:
      'One manifest after another opens in the same editor, package.json to go.mod to Cargo.toml to pom.xml to pubspec.yaml to Info.plist to a Dockerfile, and in each one the version value is rewritten in place while the surrounding manifest structure stays recognizable. Go manifests use the standard formatter.',
    commands: 'dispat',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Polyglot').then((m) => ({component: m.Polyglot, duration: m.POLYGLOT_DURATION})),
  },
  {
    id: 'terminal',
    name: 'Steps as commands',
    title: 'Release steps as standalone commands',
    description:
      'Three package rows, each with its own step set inside the same run: core takes the release’s own records, changelog and tag right after its publish; api nests dispat changelog and dispat commit --tag before its publish, so the tagged commit contains the changelog and the run skips both with W226 and W223; utils runs dispat github from its announce script after the artifact upload. Run alone after the release, dispat changelog -p core finds core outside the window, with nothing to do.',
    commands: 'dispat\ndispat changelog -p core',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Terminal').then((m) => ({component: m.Terminal, duration: m.TERMINAL_DURATION})),
  },
  {
    id: 'how-it-works',
    name: 'How it works',
    title: 'Build and publish one dependency graph',
    description:
      'Three beats: under build-all-then-publish-all a Docker consumer fails to build because its base image was never published; a mid-run error leaves core and utils published, api failed, and web unknown, with a registry unable to say what is owed; then dispat runs build and publish as legs of one graph, api waiting for core@1.5.0 and both publishing with their tags.',
    commands: 'dispat status',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Why').then((m) => ({component: m.Why, duration: m.WHY_DURATION, stillFrame: WHY_STILL_FRAME})),
  },
  {
    id: 'terraform',
    name: 'Terraform',
    title: 'Apply infrastructure before deploying its consumers',
    description: 'A commit versions infrastructure from 1.2.0 to 1.3.0 and selects backend 0.8.3 and frontend 2.1.1. The infrastructure build reconstructs temporary state and saves a Terraform plan. Its publish stage applies that plan and records a Git tag. After the plan is saved, backend and frontend build independently while Terraform applies it. Their deployments wait for infrastructure publish to succeed. Known resource imports replace a persistent state bucket for this specific setup.',
    commands: 'git commit -m "feat(infra)^^: add application database"\ndispat status\ndispat',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Infra').then((m) => ({component: m.Infra, duration: m.INFRA_DURATION})),
  },
  {
    id: 'aqua',
    name: 'Aqua',
    title: 'Aqua manifests, read and rewritten directly',
    description: 'The real Aqua fixture is scanned into cli/cli and corp:private/tool. The writer updates cli/cli from v2.0.0 to v2.1.0, preserves the private tool at 1.4.0, and reports one applied change with one dynamic version skipped.',
    commands: aquaFixture.commands.join('\n'),
    sourceHeightPixels: CANVAS_SOURCE_HEIGHT_PIXELS,
    cropTopPixels: NO_CROP_PIXELS,
    load: () => import('../../../demo/illustration/src/Aqua').then((m) => ({component: m.Aqua, duration: m.AQUA_DURATION})),
  },
  {
    id: 'compute',
    name: 'Compute',
    title: 'Discover dependencies from your package manifests',
    description:
      'A small npm workspace has a web app that depends on core. dispat compute previews that relationship and the two initial versions from package.json files. The preview leaves configuration unchanged; a separate --write command applies the reviewed changes.',
    commands: `${computeFixture.command}\n${computeFixture.writeCommand}`,
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Compute').then((m) => ({component: m.Compute, duration: m.COMPUTE_DURATION})),
  },
  {
    id: 'run',
    name: 'dispat run',
    title: 'Scripts for what changed',
    description:
      'A fix lands in utils and dispat run tests --since HEAD~1 --consumers runs utils first, then api and sdk side by side, then the transitive web consumer; core, docs, and mobile stay unselected and the log ends with ran=4 and failed=0.',
    commands: runFixture.command,
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Run').then((m) => ({component: m.Run, duration: m.RUN_DURATION})),
  },
  {
    id: 'distribution',
    name: 'Execution modes',
    title: 'Three modes of distributed execution',
    description: 'Three alternative runs use one orchestrator and two choreographers. In compilation, the default, the orchestrator plans once and choreographers verify the signed graph. In hybrid, choreographers run compiled build commands while the orchestrator evaluates publication after prerequisites settle. In interpretation, each node derives the plan and graph and checks their digests before claiming work. In all three modes only the orchestrator publishes and writes release tags.',
    commands: releaseCommands.join('\n'),
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Distribution').then((m) => ({
      component: m.Distribution, duration: m.DISTRIBUTION_DURATION, stillFrame: m.DISTRIBUTION_DURATION - SUMMARY_STILL_LEAD_FRAMES,
    })),
  },
  {
    id: 'pinned',
    name: 'Pinned miners',
    title: 'Smart contracts with pinned miners',
    description: 'The transaction sender funds a 100 S job on Sonic. Miners A and B claim slots, run verify and commit their results. Their private digests differ. The sender records the disagreement and admits C. All three reveal. A and C match, earning 35.75 S and 29.25 S respectively. The treasury receives 35 S. B earns nothing. A and C deliver off-chain and the client installs the first matching output.',
    commands: verifyCommand,
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Marketplace').then((m) => ({
      component: m.Pinned, duration: m.PINNED_DURATION, stillFrame: m.PINNED_DURATION - SUMMARY_STILL_LEAD_FRAMES,
    })),
  },
  {
    id: 'bonded',
    name: 'Bonded miners',
    title: 'Smart contracts with bonded miners and a jury',
    description: 'The sender funds a public 100 S job on Sonic testnet. Miners A and B each run verify twice, lock stake and reveal matching digests. A 25 S challenge stops the client run and puts payment on hold. Jurors rerun the job and all five seats uphold the result. With no appeal, Sonic releases the locks and credits A with 35.75 S, B with 29.25 S and the treasury with 35 S. The miners then deliver off-chain.',
    commands: verifyCommand,
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Marketplace').then((m) => ({
      component: m.Bonded, duration: m.BONDED_DURATION, stillFrame: m.BONDED_DURATION - SUMMARY_STILL_LEAD_FRAMES,
    })),
  },
  {
    id: 'single',
    name: 'Single package',
    title: 'One package, no monorepo',
    description:
      'The example’s configuration, two scripts and one app entry with its flow, beside a single app card: a scoped commit marks it changed 0.0.0 to 0.1.0, dispat status prints the plan, and the release builds, publishes and leaves two records under the card: the app@0.1.0 tag and src/CHANGELOG.md. No GitHub release, because no script exports DISPAT_EXPORT_GITHUB.',
    commands: 'git commit -m "feat(app): first version"\ndispat status\ndispat',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Single').then((m) => ({component: m.Single, duration: m.SINGLE_DURATION})),
  },
  {
    id: 'hooks',
    name: 'Hooks',
    title: 'Stages, hooks, and one environment',
    description:
      'Three package rows across two spaces walk the same stages, version, build, login and publish, with only their own configured hooks appearing above each strip: core’s lint and print-env, utils’s verify-sbom with the libs login shared, api’s check-migrations, and an announce stage for api alone, whose flow sets announce: notify-slack. print-env writes the DISPAT_* environment into the terminal.',
    commands: 'dispat',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Hooks').then((m) => ({component: m.Hooks, duration: m.HOOKS_DURATION})),
  },
  {
    id: 'standalone',
    name: '--polyrepo=false',
    title: 'Release one repository with polyrepo disabled',
    description: 'The release starts in sdk with --polyrepo=false. Only sdk is locked, planned, published and tagged. The feature commit raises sdk to 2.4.0. Neither api nor web participates.',
    commands: localRelease,
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/RepositoryPeers').then((m) => ({
      component: m.Standalone, duration: m.STANDALONE_DURATION, stillFrame: m.STANDALONE_DURATION - SUMMARY_STILL_LEAD_FRAMES,
    })),
  },
  {
    id: 'polyrepo',
    name: 'Control repo',
    title: 'Coordinate releases from a control repository',
    description: 'In platform, a commit moves the sdk submodule pointer. The single caret in feat(sdk)^ selects its direct consumer api. The control repository publishes sdk before api, records both tags in platform and leaves web unchanged.',
    commands: controlCommands.join('\n'),
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Polyrepo').then((m) => ({
      component: m.Polyrepo, duration: m.POLYREPO_DURATION, stillFrame: m.POLYREPO_DURATION - SUMMARY_STILL_LEAD_FRAMES,
    })),
  },
  {
    id: 'linked',
    name: 'Linked repos',
    title: 'Link repositories through two-sided submodules',
    description: 'The api roster names sdk and web. The preview proposes two links. Applying the plan checks out sdk and web under .links in api and stages a reverse declaration in each peer. Each team keeps its own configuration. No package has been released.',
    commands: linkCommands.join('\n'),
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/RepositoryPeers').then((m) => ({
      component: m.LinkedRepos, duration: m.LINKED_DURATION, stillFrame: m.LINKED_DURATION - SUMMARY_STILL_LEAD_FRAMES,
    })),
  },
  {
    id: 'fleet',
    name: 'Choreographed fleet',
    title: 'Release a choreographed fleet from any peer',
    description: 'A run from web discovers api and then sdk. The sdk feature commit with two carets reaches both consumers. The run locks all three repositories. After sdk publishes, api records its sdk link and publishes. Web records its api link and publishes last. Each repository records its own tag.',
    commands: fleetCommands.join('\n'),
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/RepositoryPeers').then((m) => ({
      component: m.Fleet, duration: m.FLEET_DURATION, stillFrame: m.FLEET_DURATION - SUMMARY_STILL_LEAD_FRAMES,
    })),
  },
  {
    id: 'math',
    name: 'Math',
    title: 'Deterministic plans and recorded completion',
    description:
      'Two dispat status runs produce the same plan from the same inputs. The planner needs no persistent release cache or database and does not use the clock for version decisions. The plan is a function of history, reachable tags, graph and configuration. The formula release(s) = release(release(s)) describes repeated releases with unchanged inputs and recorded completion; an unrecorded publication is adopted only on a verified identity (W196). A cursor then demonstrates the commit parser moving through the input once, without backtracking.',
    commands: 'dispat status',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Math').then((m) => ({component: m.Math_, duration: m.MATH_DURATION})),
  },
  {
    id: 'progress',
    name: 'Recorded progress',
    title: 'Recorded progress and verified adoption',
    description:
      'Three cards separate recorded progress from an unrecorded publication: a tag records a completed release; a run stopped after npm accepted @acme/api@1.5.0 and before its tag; the next run adopts the version because the registry’s integrity matches the INTEGRITY its build exported (W196), and would refuse another artefact (E198). Without INTEGRITY or a publish.adoptPublished check, rerunning npm publish is unsafe; recover forward with a new version.',
    commands: 'dispat\n# The run stopped after npm accepted @acme/api@1.5.0, before its tag was written.\nnpm view @acme/api@1.5.0 version\ndispat',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Progress').then((m) => ({component: m.Progress, duration: m.PROGRESS_DURATION})),
  },
  {
    id: 'for',
    name: 'dispat for',
    title: 'Run a command for each selected package',
    description: 'An engine change selects the engine, game, and native packages. The same shell command runs for each selected package, in dependency order, printing its name through DISPAT_ITEM.',
    commands: forFixture.command,
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/For').then((m) => ({component: m.For, duration: m.FOR_DURATION})),
  },
  {
    id: 'glue',
    name: 'if & replacer',
    title: 'The glue between the steps',
    description:
      'Three acts in one terminal: dispat if branches on ENV=prod and only the --then script runs; dispat replacer swaps a Gradle coordinate and a README install line in place, each file reporting the pair it does not hold as missing; and autowriter --link-local writes a go.mod replace pointing core at its folder, tests pass against the working tree, --unlink-local removes it, and scanner --root-only --verify-unlinked exits 0.',
    commands: "dispat if 'ENV=prod' --then 'echo deploying to prod' --else 'echo deploying to stage'\ndispat replacer --replace 'com.acme:core:1.4.2=>com.acme:core:1.5.0' --replace '@acme/core@1.4.2=>@acme/core@1.5.0' build.gradle README.md\ndispat autowriter --link-local --since all --sync-lock=false\ndispat tests\ndispat autowriter --unlink-local --since all --sync-lock=false\ndispat scanner --root-only --verify-unlinked",
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Glue').then((m) => ({component: m.Glue, duration: m.GLUE_DURATION, stillFrame: GLUE_STILL_FRAME})),
  },
  {
    id: 'lock',
    name: 'Release lock',
    title: 'One release at a time',
    description:
      'A ci runner claims the dispat-release-lock tag on origin and releases while a laptop\u2019s dispat release is rejected with E336 because the tag already exists; when the runner finishes and returns the lock, the laptop\u2019s retry claims it and plans normally.',
    commands: 'dispat release',
    ...exportCanvas,
    load: () => import('../../../demo/illustration/src/Lock').then((m) => ({component: m.Lock, duration: m.LOCK_DURATION})),
  },
];

/** The registered scene with this id; an unknown id throws while the page renders. */
export function getDemoScene(id: string): DemoSceneDefinition {
  return findDemoScene({scenes: DEMO_SCENES, id});
}

// A requested chunk is shared by every player that shows the scene. A failed
// request is evicted so that asking again retries the download.
const sceneRequests = new Map<string, Promise<LoadedDemoScene>>();

/** Loads a scene's chunk once and shares the result. */
export function loadDemoScene(scene: DemoSceneDefinition): Promise<LoadedDemoScene> {
  const existing = sceneRequests.get(scene.id);
  if (existing) return existing;
  const request = scene.load().catch((error: unknown) => {
    sceneRequests.delete(scene.id);
    throw error;
  });
  sceneRequests.set(scene.id, request);
  return request;
}
