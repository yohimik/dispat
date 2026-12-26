import Link from '@docusaurus/Link';
import BrowserOnly from '@docusaurus/BrowserOnly';
import type {PlayerRef} from '@remotion/player';
import type {Feature} from '@site/plugins/readme/types';
import {Inlines} from '@site/src/components/Inline';
import React, {type FC} from 'react';
import {calculateStillFrame} from '@site/src/models/demo-scenes/playback';
import {
  DEMO_EXPORT_SOURCE_HEIGHT_PIXELS,
  DEMO_EXPORT_TITLE_CROP_PIXELS,
  DEMO_SCENE_FPS,
  getDemoScene,
  loadDemoScene,
  type DemoSceneDefinition,
  type LoadedDemoScene,
} from '@site/src/models/demo-scenes/scenes';

import styles from './styles.module.css';

// README features use stable IDs to select shared Remotion compositions. The
// scenes, their canvases and transcripts live in the shared registry, which the
// documentation embed reads too. Load only the selected scene. Playback follows
// the user's transport choice, document visibility, and viewport intersection;
// scene timing stays in its source.

const LivePlayer = React.lazy(() => import('./LivePlayer').then((module) => ({default: module.LivePlayer})));

class SceneBoundary extends React.Component<{children: React.ReactNode; fallback: React.ReactNode}, {failed: boolean}> {
  state = {failed: false};
  static getDerivedStateFromError() { return {failed: true}; }
  render() { return this.state.failed ? this.props.fallback : this.props.children; }
}

/** README key-feature IDs and the registry scene each one plays. */
const FEATURE_SCENES = new Map<string, string>([
  ['release-graph', 'order'],
  ['blast-radius', 'blast'],
  ['self-healing', 'heal'],
  ['release-control', 'control'],
  ['polyglot', 'polyglot'],
  ['step-commands', 'terminal'],
]);


/**
 * The slides past the README's bullets: capabilities the docs describe that
 * deserve their own animation. Unlike the bullets these carry their own
 * title and text, kept deliberately close to the pages they restate
 * (compute, run, the single-package example, spaces flow, the control
 * repository, and the release lock).
 */
type ExtraSlide = {body: React.ReactNode; scene: string};

/**
 * The deck's opening argument, replacing the landing page's "why one more
 * monorepo tool?" section: the repository README's two situations, drawn.
 */
const WHY_SLIDE: ExtraSlide = {
  body: (
    <>
      dispat reads package relationships, plans the affected releases, then builds and publishes each dependency
      before its consumers. It records successful publishes with Git tags so the next run can plan unfinished work.
      <Link to="/concepts"> Concepts</Link> follows that workflow end to end.
    </>
  ),
  scene: 'how-it-works',
};

const EXTRA_SLIDES: ExtraSlide[] = [
  {
    body: (
      <>
        Treat infrastructure as a versioned package. Backend and frontend builds can run while Terraform applies its plan;
        their deployments wait for the apply to finish.
        This repository rebuilds temporary Terraform state by importing its known cloud resources, so it needs no
        persistent state bucket. Git tags record completed releases. See the <Link to="/examples/terraform">Terraform example</Link>
        {' '}for the import mapping and deployment configuration.
      </>
    ),
    scene: 'terraform',
  },
  {
    body: (
      <>The scanner follows Aqua package imports, preserves registry-qualified names, and the writer updates literal versions while reporting dynamic entries it cannot safely rewrite. The scene reads the same deterministic fixture the real CLI integration test drives.</>
    ),
    scene: 'aqua',
  },
  {
    body: (
      <>
        <Link to="/cli/compute">
          <code>dispat compute</code>
        </Link>{' '}
        reads manifests in your configured <Link to="/configuration/spaces">spaces</Link> and proposes dependencies
        and starting versions, with manifest evidence for each suggestion. Preview the changes first, then apply
        them with <code>--write</code>. Use <code>--interactive</code> when you want to review each suggestion separately.
      </>
    ),
    scene: 'compute',
  },
  {
    body: (
      <>
        <Link to="/cli/run">
          <code>dispat run tests --since HEAD~1</code>
        </Link>{' '}
        runs scripts for packages changed in the last commit. Without <code>--since</code>, it uses the same
        unreleased commit window as <code>dispat status</code>. Add <code>--consumers</code> to include packages that
        depend on the selected packages, directly or transitively. Scripts run in dependency order; this command
        does not publish packages or create release tags. See <Link to="/reference/pipelines">CI examples</Link>.
      </>
    ),
    scene: 'run',
  },
  {
    body: (
      <>
        With choreographers configured, <Link to="/next/distributed-execution#choosing-a-mode">choose a distribution mode</Link>{' '}
        for the release. Compilation shares a signed graph. Hybrid keeps publish and record commands on the
        orchestrator. Interpretation lets every node derive and verify the plan and graph from the same pinned inputs.
        Compilation is the default; hybrid and interpretation are experimental in 1.11.
      </>
    ),
    scene: 'distribution',
  },
  {
    body: (
      <>
        In <Link to="/next/marketplace#pinned-mode">pinned mode</Link>, the default, the project trusts miners
        it lists in <code>minerKeys</code>. This Sonic testnet job needs two matching results. When the first two
        miners disagree, the sender opens a third slot. The matching pair earns the payout without staking or a jury.
      </>
    ),
    scene: 'pinned',
  },
  {
    body: (
      <>
        In <Link to="/next/marketplace/bonded-jobs">experimental bonded mode</Link>, miners lock stake.
        A matching result opens a challenge window. An unchallenged result can be finalized after the window.
        Here a challenger brings the result to a jury. A conviction would slash the miners’ stake and refund
        sponsors. Read the <Link to="/next/marketplace/risks">risks and assumptions</Link>.
      </>
    ),
    scene: 'bonded',
  },
  {
    body: (
      <>
        One standalone <Link to="/configuration/packages">packages entry</Link> pointing at a folder is{' '}
        <Link to="/examples/single-package">the whole setup</Link>: semantic versions from commits, a changelog, an
        annotated tag, and a GitHub release for a single package, with the same channels, hooks, and commands waiting
        when the repository grows.
      </>
    ),
    scene: 'single',
  },
  {
    body: (
      <>
        A release walks <Link to="/configuration/spaces">named stages</Link>, version, build, a per-space login,
        publish, announce, with a hook before each; everything up to <code>beforePublish</code> can still stop it.
        Every script receives the same <Link to="/reference/environment">DISPAT_* environment</Link>: the package,
        both versions, the channel, and the tag about to be created.
      </>
    ),
    scene: 'hooks',
  },
  {
    body: (
      <>
        A local run reads one Git history. In a linked peer, use{' '}
        <Link to="/next/choreographed-repositories#releasing-one-peer-alone"><code>--polyrepo=false</code></Link>{' '}
        to skip the fleet for this run. Here <code>sdk</code> has no outside providers. A peer that needs an
        absent provider must mark that dependency external. No links are recorded for this release.
      </>
    ),
    scene: 'standalone',
  },
  {
    body: (
      <>
        The <Link to="/next/control-repository#pointer-history-mode">control repository</Link> holds the shared
        configuration. In pointer-history mode its commits describe submodule updates and its tags record releases.
        With <Link to="/next/control-repository#source-history-mode"><code>polyrepo: true</code></Link>, dispat
        reads each pinned source’s history and records tags in the source that owns the package.
      </>
    ),
    scene: 'polyrepo',
  },
  {
    body: (
      <>
        Each peer declares its <code>repository</code> identity and lists the other peers in <code>repositories</code>.
        From api, <Link to="/next/choreographed-repositories#linking-the-fleet-with-dispat-compute">preview a star</Link>{' '}
        with <code>dispat compute --topology star</code>. Apply the links with <code>--write</code>, then review
        and commit the changes in each repository.
      </>
    ),
    scene: 'linked',
  },
  {
    body: (
      <>
        Start in <code>web</code> and follow links through <code>api</code> to <code>sdk</code>. A{' '}
        <Link to="/next/choreographed-repositories#how-a-run-composes-the-fleet">choreographed fleet</Link>{' '}
        combines the three histories into one plan. Changes propagate back through the dependencies.
        Each consumer records its provider’s revision before publishing, and each peer owns its tags.
      </>
    ),
    scene: 'fleet',
  },
  {
    body: (
      <>
        <Link to="/internals/architecture">Planning is deterministic</Link>: the same history, package graph, and
        configuration produce the same plan. It needs no persistent release cache or database, and version decisions
        do not depend on the clock. Repeating a completed release skips its recorded versions; a publish without
        a recorded tag is adopted only when its identity is verified. <Link to="/go/ccme">CCME parsing</Link> reads each commit message from left to right
        without backtracking.
      </>
    ),
    scene: 'math',
  },
  {
    body: (
      <>
        Git tags record completed releases so the next run can skip them. If a run stops after the registry accepted a
        version and before its tag, the next run <strong>adopts</strong> that version only when it is the artefact the
        run built (<code>W196</code>), checked for npm against the <code>INTEGRITY</code> the build exported, and
        refuses another one (<code>E198</code>). Without that check, rerunning the publish is unsafe.{' '}
        <Link to="/reference/releasing/recovery">Read about recovery and retries</Link>.
      </>
    ),
    scene: 'progress',
  },
  {
    body: (
      <>
        <Link to="/cli/for"><code>dispat for</code></Link> runs a command once per item. With <code>--changed</code>,
        it selects changed packages in dependency order and provides each name as <code>DISPAT_ITEM</code>.
        This game workspace adds downstream packages with <code>--consumers</code>. Use <code>dispat run</code>
        when packages already declare the script you want to run.
      </>
    ),
    scene: 'for',
  },
  {
    body: (
      <>
        <Link to="/cli/if">
          <code>dispat if</code>
        </Link>{' '}
        chooses between shell scripts by testing the environment, the filesystem, or what changed, so a stage branches
        without depending on its shell.{' '}
        <Link to="/cli/replacer">
          <code>dispat replacer</code>
        </Link>{' '}
        swaps literal text in the files no manifest parser covers, a Gradle coordinate or a README example, and{' '}
        <Link to="/cli/autowriter">
          <code>autowriter --link-local</code>
        </Link>{' '}
        opens the bracket that points workspace dependencies at their folders for tests, with{' '}
        <code>--unlink-local</code> and <code>scanner --root-only --verify-unlinked</code> closing and proving it.
      </>
    ),
    scene: 'glue',
  },
  {
    body: (
      <>
        <code>dispat release</code> claims the repository before planning anything by pushing a{' '}
        <Link to="/reference/releasing/release-lock">
          <code>dispat-release-lock</code> tag
        </Link>
        ; a rejected push is the lock. Each attempt has a unique tag object, names its host and process, and removes
        the remote lock only with an object-ID lease, so one run cannot delete another run’s claim. A second run stops
        before planning, and cleanup lets the retry claim it cleanly.
      </>
    ),
    scene: 'lock',
  },
];

/**
 * The fallback nav name for a bullet the map does not know: everything
 * before the title's first comma or colon, which is where a README title
 * finishes naming the feature and starts qualifying it.
 */
function shortName(title: string): string {
  const cut = title.search(/[,:]/);
  return cut < 0 ? title : title.slice(0, cut);
}

/**
 * The deck's one control surface, shaped like a player bar: the transport
 * cluster (play/pause and repeat-one) on the left, a hairline divider, then
 * the named slides. Pause freezes the clip and the rotation; repeat keeps
 * the clip looping with the rotation staying put.
 */
function DeckControls({
  slides,
  active,
  onSelect,
  loop,
  onToggleLoop,
  playing,
  onTogglePlay,
  speed,
  onCycleSpeed,
}: {
  slides: Array<{id: string; title: string; name: string}>;
  active: number;
  onSelect: (i: number) => void;
  loop: boolean;
  onToggleLoop: () => void;
  playing: boolean;
  onTogglePlay: () => void;
  speed: number;
  onCycleSpeed: () => void;
}): React.ReactElement {
  return (
    <div className={styles.controls} role="toolbar" aria-label="Slide controls">
      <div className={styles.transport}>
        <button
          type="button"
          className={loop ? `${styles.iconButton} ${styles.activeIconButton}` : styles.iconButton}
          aria-label="Loop the current slide"
          aria-pressed={loop}
          title="Loop the current slide"
          onClick={onToggleLoop}>
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path
              fill="currentColor"
              d="M17 2l4 4-4 4V7H7a3 3 0 0 0-3 3v2H2v-2a5 5 0 0 1 5-5h10V2zM7 22l-4-4 4-4v3h10a3 3 0 0 0 3-3v-2h2v2a5 5 0 0 1-5 5H7v3z"
            />
            {/* Repeat-one, the way a player marks it. */}
            {loop && (
              <text x="12" y="15.4" textAnchor="middle" fontSize="9.5" fontWeight="700" fill="currentColor">
                1
              </text>
            )}
          </svg>
        </button>
        <button
          type="button"
          className={styles.iconButton}
          aria-label={playing ? 'Pause the slide' : 'Play the slide'}
          title={playing ? 'Pause' : 'Play'}
          onClick={onTogglePlay}>
          <svg viewBox="0 0 24 24" aria-hidden="true">
            {playing ? (
              <path fill="currentColor" d="M6 4h4v16H6zM14 4h4v16h-4z" />
            ) : (
              <path fill="currentColor" d="M8 5v14l11-7z" />
            )}
          </svg>
        </button>
        <button
          type="button"
          className={styles.speedButton}
          aria-label={`Playback speed ${speed}x, click to change`}
          title="Playback speed"
          onClick={onCycleSpeed}>
          {speed}×
        </button>
      </div>
      <span className={styles.divider} />
      <div className={styles.pills} role="group" aria-label="Key features">
        {slides.map(({id, title, name}, i) => (
          <button
            key={id}
            data-demo-feature={id}
            type="button"
            className={i === active ? `${styles.navButton} ${styles.activeNavButton}` : styles.navButton}
            aria-label={title}
            aria-current={i === active}
            onClick={() => onSelect(i)}>
            {name}
          </button>
        ))}
      </div>
    </div>
  );
}

export interface BaseDemoCarouselProps {
  features: Feature[];
}

export interface DemoCarouselProps extends BaseDemoCarouselProps {
  children?: never;
}

export const DemoCarousel: FC<DemoCarouselProps> = (props) => {
  const {features} = props;
  const slides = React.useMemo(
    () => [
      ...features.map((feature) => {
        const sceneId = FEATURE_SCENES.get(feature.id);
        const scene = sceneId === undefined ? undefined : getDemoScene(sceneId);
        return {
          id: feature.id,
          title: feature.title,
          name: scene?.name ?? shortName(feature.title),
          scene,
          body: <Inlines tokens={feature.body} />,
        };
      }),
      ...[WHY_SLIDE, ...EXTRA_SLIDES].map((extra) => {
        const scene = getDemoScene(extra.scene);
        return {id: scene.id, title: scene.title, name: scene.name, scene, body: extra.body};
      }),
    ],
    [features],
  );
  const requestGeneration = React.useRef(0);
  const [pending, setPending] = React.useState<{index: number; revision: number} | null>({index: 0, revision: 0});
  const [displayed, setDisplayed] = React.useState<{index: number; scene?: LoadedDemoScene}>({index: 0});
  const active = displayed.index;
  const scene = displayed.scene;
  const selectSlide = React.useCallback((index: number) => {
    const revision = ++requestGeneration.current;
    setFailedRequest(null);
    setPending({index, revision});
  }, []);
  const [loop, setLoop] = React.useState(false);
  // SSR starts on the meaningful still. Hydration opts into motion only
  // after reading the user's preference, avoiding a moving server fallback.
  const [paused, setPaused] = React.useState(true);
  const [speed, setSpeed] = React.useState(1);
  const [transcriptOpen, setTranscriptOpen] = React.useState(true);
  const [onscreen, setOnscreen] = React.useState(false);
  const [mobile, setMobile] = React.useState(false);
  const [pageVisible, setPageVisible] = React.useState(true);
  const transportTouched = React.useRef(false);
  const root = React.useRef<HTMLDivElement>(null);
  const frame = React.useRef<HTMLDivElement>(null);
  const [player, setPlayer] = React.useState<PlayerRef | null>(null);
  const current = slides[active];
  const requestedScene: DemoSceneDefinition | undefined = pending ? slides[pending.index]?.scene : undefined;
  const [failedRequest, setFailedRequest] = React.useState<number | null>(null);
  const sceneFailed = failedRequest !== null;
  React.useEffect(() => {
    if (!pending) return undefined;
    const lifetime = new AbortController();
    const {index, revision} = pending;
    setFailedRequest(null);
    if (requestedScene) {
      void loadDemoScene(requestedScene)
        .then((loaded) => {
          if (lifetime.signal.aborted || requestGeneration.current !== revision) return;
          setDisplayed({index, scene: loaded});
          setPending(null);
        })
        .catch(() => {
          if (lifetime.signal.aborted || requestGeneration.current !== revision) return;
          setFailedRequest(index);
          setPending(null);
        });
    } else {
      if (!lifetime.signal.aborted && requestGeneration.current === revision) {
        setDisplayed({index});
        setPending(null);
      }
    }
    return () => lifetime.abort();
  }, [pending, requestedScene]);

  React.useEffect(() => {
    const node = frame.current;
    if (!node) return undefined;
    const observer = new ResizeObserver(([entry]) => setMobile(entry.contentRect.width < 720));
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  React.useEffect(() => {
    const node = root.current;
    if (!node) return undefined;
    const observer = new IntersectionObserver(([entry]) => setOnscreen(entry.isIntersecting), {threshold: 0.2});
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  React.useEffect(() => {
    const preference = window.matchMedia('(prefers-reduced-motion: reduce)');
    const changed = () => { if (!transportTouched.current) setPaused(preference.matches); };
    changed();
    preference.addEventListener('change', changed);
    return () => preference.removeEventListener('change', changed);
  }, []);
  React.useEffect(() => {
    const changed = () => setPageVisible(document.visibilityState === 'visible');
    changed();
    document.addEventListener('visibilitychange', changed);
    return () => document.removeEventListener('visibilitychange', changed);
  }, []);

  const startedPlayer = React.useRef<PlayerRef | null>(null);
  const shouldPlay = !paused && onscreen && pageVisible;
  React.useEffect(() => {
    if (shouldPlay && player) {
      // A reduced-motion still is a preview. First playback tells the whole
      // story; subsequent pause/resume keeps the reader’s position.
      if (startedPlayer.current !== player) {
        player.seekTo(0);
        startedPlayer.current = player;
      }
      player.play();
    } else player?.pause();
  }, [shouldPlay, active, scene, player]);

  const slidesCount = React.useRef(slides.length);
  slidesCount.current = slides.length;
  const onClipEnded = React.useCallback(() => {
    if (!loop && !pending && !sceneFailed) selectSlide((active + 1) % slidesCount.current);
  }, [loop, pending, active, sceneFailed, selectSlide]);
  React.useEffect(() => {
    if (!player) return undefined;
    player.addEventListener('ended', onClipEnded);
    return () => player.removeEventListener('ended', onClipEnded);
  }, [active, onClipEnded, scene, player]);

  return (
    <div className={styles.carousel} ref={root} data-demo-id="landing-demos">
      <div className={styles.frame} ref={frame}>
        <div className={styles.stack}>
          <div className={styles.slide} data-slide-id={current.id}>
            <h3 id="landing-demo-title" className={styles.slideTitle}>
              {current.title}
            </h3>
            <div key={current.id} className={styles.video}>
              <div
                className={styles.sceneScroller}
                data-demo-canvas
                role="region"
                aria-labelledby="landing-demo-title"
                aria-describedby="landing-demo-description"
                tabIndex={0}>
                <div className={styles.sceneViewport} data-demo-layout={mobile ? 'portrait' : 'landscape'} data-demo-duration={scene?.duration} data-demo-fps={DEMO_SCENE_FPS} aria-hidden="true">
                  {scene ? (
                    <BrowserOnly fallback={null}>
                      {() => (
                        <SceneBoundary fallback={<div className={styles.placeholder}>Demo unavailable. Read the description below.</div>}>
                          <React.Suspense fallback={null}>
                            <LivePlayer
                              ref={setPlayer}
                              component={scene.component}
                              durationInFrames={scene.duration}
                              mobile={mobile}
                              sourceHeight={current.scene?.sourceHeightPixels ?? DEMO_EXPORT_SOURCE_HEIGHT_PIXELS}
                              cropTop={current.scene?.cropTopPixels ?? DEMO_EXPORT_TITLE_CROP_PIXELS}
                              fps={DEMO_SCENE_FPS}
                              loop={loop}
                              playbackRate={speed}
                              initialFrame={paused ? calculateStillFrame({durationInFrames: scene.duration, stillFrame: scene.stillFrame}) : 0}
                              controls={false}
                              acknowledgeRemotionLicense
                              style={{width: '100%', height: '100%'}}
                            />
                          </React.Suspense>
                        </SceneBoundary>
                      )}
                    </BrowserOnly>
                  ) : <div className={styles.placeholder}>{sceneFailed ? 'Demo unavailable. Read the description below.' : ''}</div>}
                </div>
              </div>
              {sceneFailed && (
                <div className={styles.loadOverlay} role="status" data-demo-load-status>
                  {scene ? 'The next demo could not load. The current demo is still available. ' : 'This demo could not load. Choose another scene or try again. '}
                  <button type="button" onClick={() => { if (failedRequest !== null) selectSlide(failedRequest); }}>Try again</button>
                </div>
              )}
            </div>
            <DeckControls
              slides={slides}
              active={active}
              onSelect={selectSlide}
              loop={loop}
              onToggleLoop={() => setLoop((l) => !l)}
              playing={!paused}
              onTogglePlay={() => { transportTouched.current = true; setPaused((p) => !p); }}
              speed={speed}
              onCycleSpeed={() => setSpeed((s) => ({1: 1.5, 1.5: 2, 2: 0.5, 0.5: 1}[s] ?? 1))}
            />
            <div className={styles.band} data-demo-description-band>
              <div className={styles.bandContent}>
              <div className={styles.captionStack} data-demo-caption-stack>
                {slides.map((slide, index) => {
                  const selected = index === active;
                  return <div key={slide.id} data-demo-caption-layer className={selected ? styles.activeLayer : styles.inactiveLayer} aria-hidden={!selected} inert={!selected ? true : undefined}>
                    <p id={selected ? 'landing-demo-description' : undefined} className={styles.bandBody}>{slide.body}</p>
                  </div>;
                })}
              </div>
              <details
                className={styles.transcript}
                open={transcriptOpen}
                onToggle={(event) => setTranscriptOpen(event.currentTarget.open)}>
                <summary>Accessible description and transcript</summary>
                <div className={styles.transcriptStack} data-demo-transcript-stack>
                  {slides.map((slide, index) => {
                    const selected = index === active;
                    return <div key={slide.id} data-demo-transcript-layer className={selected ? styles.activeLayer : styles.inactiveLayer} aria-hidden={!selected} inert={!selected ? true : undefined}>
                      {slide.scene && <>
                        <pre className={styles.command}><code>{slide.scene.commands}</code></pre>
                        <p>{slide.scene.description}</p>
                      </>}
                    </div>;
                  })}
                </div>
              </details>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};
