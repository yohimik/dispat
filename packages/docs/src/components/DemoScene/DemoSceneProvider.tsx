import type {PlayerRef} from '@remotion/player';
import {calculateStillFrame, isPausedForReader, isScenePlaying} from '@site/src/models/demo-scenes/playback';
import {getDemoScene, loadDemoScene} from '@site/src/models/demo-scenes/scenes';
import {useCallback, useEffect, useId, useMemo, useRef, useState, type FC, type ReactNode} from 'react';
import {useNearViewport, useOnscreen, usePageVisible, usePortraitLayout, useReducedMotion} from './browser-observers';
import {
  DemoSceneContext,
  type DemoSceneContextValue,
  type DemoSceneLoadState,
  type LoadedDemoSceneChunks,
} from './DemoSceneContext';

export interface BaseDemoSceneProviderProps {
  /** A scene id from the shared registry; an unknown id fails the render. */
  sceneId: string;
}

export interface DemoSceneProviderProps extends BaseDemoSceneProviderProps {
  children?: ReactNode;
}

const FIRST_FRAME = 0;
const FIRST_LOAD_ATTEMPT = 0;
const NEXT_LOAD_ATTEMPT_STEP = 1;
const IS_PAUSED_AFTER_ENDING = true;
const IS_PLAYING_AFTER_REPLAY = false;

/**
 * Owns one embed's state: when its chunks download, whether it plays, and the
 * reader's transport choices. The player stays mounted once loaded and is
 * paused while off-screen or in a background tab: a scene is a few hundred SVG
 * and DOM nodes with no media, and remounting would restart it.
 */
export const DemoSceneProvider: FC<DemoSceneProviderProps> = (props) => {
  const {sceneId, children} = props;
  const scene = getDemoScene(sceneId);
  const captionId = useId();
  const figureRef = useRef<HTMLElement | null>(null);
  const canvasRef = useRef<HTMLDivElement | null>(null);
  const isNearViewport = useNearViewport({elementRef: figureRef});
  const isOnscreen = useOnscreen({elementRef: canvasRef});
  const isMobile = usePortraitLayout({elementRef: canvasRef});
  const isPageVisible = usePageVisible();
  const isReducedMotion = useReducedMotion();
  const [readerChoice, setReaderChoice] = useState<boolean | null>(null);
  const [hasEnded, setEnded] = useState(false);
  const [loadState, setLoadState] = useState<DemoSceneLoadState>('idle');
  const [loadAttempt, setLoadAttempt] = useState(FIRST_LOAD_ATTEMPT);
  const [chunks, setChunks] = useState<LoadedDemoSceneChunks | null>(null);
  const [player, setPlayer] = useState<PlayerRef | null>(null);
  const startedPlayer = useRef<PlayerRef | null>(null);
  const isPausedByReader = isPausedForReader({readerChoice, isReducedMotion});
  const shouldPlay = isScenePlaying({isPausedByReader, isOnscreen, isPageVisible});

  // Remotion Player and the scene arrive in their own chunks, requested only
  // once the embed nears the viewport. A retry bumps the attempt.
  useEffect(() => {
    if (!isNearViewport) return undefined;
    const lifetime = new AbortController();
    setLoadState('loading');
    Promise.all([import('@site/src/components/DemoCarousel/LivePlayer'), loadDemoScene(scene)])
      .then(([playerModule, loaded]) => {
        if (lifetime.signal.aborted) return;
        setChunks({LivePlayer: playerModule.LivePlayer, scene: loaded});
        setLoadState('ready');
      })
      .catch(() => {
        if (lifetime.signal.aborted) return;
        setLoadState('failed');
      });
    return () => lifetime.abort();
  }, [isNearViewport, loadAttempt, scene]);

  useEffect(() => {
    if (!player) return;
    if (!shouldPlay) {
      player.pause();
      return;
    }
    // A reduced-motion still is a preview: the first playback tells the
    // whole story, later pauses and resumes keep the reader's position.
    if (startedPlayer.current !== player) {
      player.seekTo(FIRST_FRAME);
      startedPlayer.current = player;
    }
    player.play();
  }, [player, shouldPlay]);

  useEffect(() => {
    if (!player) return undefined;
    const end = () => {
      setEnded(true);
      setReaderChoice(IS_PAUSED_AFTER_ENDING);
    };
    player.addEventListener('ended', end);
    return () => player.removeEventListener('ended', end);
  }, [player]);

  const replay = useCallback(() => {
    player?.seekTo(FIRST_FRAME);
    setEnded(false);
    setReaderChoice(IS_PLAYING_AFTER_REPLAY);
  }, [player]);

  const togglePlayback = useCallback(() => {
    if (hasEnded) {
      replay();
      return;
    }
    setReaderChoice(!isPausedByReader);
  }, [hasEnded, isPausedByReader, replay]);

  const retryLoad = useCallback(() => setLoadAttempt((attempt) => attempt + NEXT_LOAD_ATTEMPT_STEP), []);

  const initialFrame = chunks && isPausedByReader
    ? calculateStillFrame({durationInFrames: chunks.scene.duration, stillFrame: chunks.scene.stillFrame})
    : FIRST_FRAME;

  const value = useMemo<DemoSceneContextValue>(() => ({
    scene,
    captionId,
    figureRef,
    canvasRef,
    loadState,
    chunks,
    isMobile,
    isPausedByReader,
    hasEnded,
    initialFrame,
    attachPlayer: setPlayer,
    togglePlayback,
    replay,
    retryLoad,
  }), [scene, captionId, loadState, chunks, isMobile, isPausedByReader, hasEnded, initialFrame, togglePlayback, replay, retryLoad]);

  return <DemoSceneContext.Provider value={value}>{children}</DemoSceneContext.Provider>;
};
