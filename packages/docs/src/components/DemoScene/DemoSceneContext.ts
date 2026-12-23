import type {PlayerRef} from '@remotion/player';
import type {LivePlayer} from '@site/src/components/DemoCarousel/LivePlayer';
import type {DemoSceneDefinition, LoadedDemoScene} from '@site/src/models/demo-scenes/scenes';
import {createContext, useContext, type RefObject} from 'react';

export type LivePlayerComponent = typeof LivePlayer;

/** Nothing requested yet, chunks downloading, the player mounted, or a download failed. */
export type DemoSceneLoadState = 'idle' | 'loading' | 'ready' | 'failed';

export interface LoadedDemoSceneChunks {
  LivePlayer: LivePlayerComponent;
  scene: LoadedDemoScene;
}

/** What the embed's rendering components read; the provider owns all of it. */
export interface DemoSceneContextValue {
  scene: DemoSceneDefinition;
  captionId: string;
  figureRef: RefObject<HTMLElement | null>;
  canvasRef: RefObject<HTMLDivElement | null>;
  loadState: DemoSceneLoadState;
  chunks: LoadedDemoSceneChunks | null;
  isMobile: boolean;
  isPausedByReader: boolean;
  hasEnded: boolean;
  initialFrame: number;
  attachPlayer: (player: PlayerRef | null) => void;
  togglePlayback: () => void;
  replay: () => void;
  retryLoad: () => void;
}

export const DemoSceneContext = createContext<DemoSceneContextValue | null>(null);

const MISSING_PROVIDER_ERROR = 'a DemoScene part rendered outside DemoSceneProvider';

/** Reads the embed's state; only the provider writes it. */
export function useDemoSceneContext(): DemoSceneContextValue {
  const value = useContext(DemoSceneContext);
  if (!value) throw new Error(MISSING_PROVIDER_ERROR);
  return value;
}
