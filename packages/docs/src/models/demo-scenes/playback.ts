// Pure decisions shared by the landing-page carousel and the documentation
// embed. They take no React or browser objects, so `node --test` covers them.

const STILL_FRAME_DURATION_DIVISOR = 3;
const LAST_FRAME_OFFSET_FRAMES = 1;
const FIRST_FRAME = 0;
const IS_PAUSED_WHILE_PREFERENCE_UNKNOWN = true;

export interface DemoSceneIdentity {
  id: string;
}

export interface FindDemoSceneOptions<Scene extends DemoSceneIdentity> {
  scenes: readonly Scene[];
  id: string;
}

export const UNKNOWN_DEMO_SCENE_ERROR_FORMAT = 'demo scene "%s" is not in the scene registry; known scenes: %s';

/**
 * Returns the registered scene with this id. An unknown id throws while the
 * page renders, so a misspelt embed fails the static build instead of
 * shipping an empty box.
 */
export function findDemoScene<Scene extends DemoSceneIdentity>(options: FindDemoSceneOptions<Scene>): Scene {
  const {scenes, id} = options;
  const scene = scenes.find((candidate) => candidate.id === id);
  if (scene) return scene;
  const known = scenes.map((candidate) => candidate.id).join(', ');
  throw new Error(UNKNOWN_DEMO_SCENE_ERROR_FORMAT.replace('%s', id).replace('%s', known));
}

export interface CalculateStillFrameOptions {
  durationInFrames: number;
  stillFrame?: number;
}

/**
 * The frame a paused or reduced-motion player shows: the scene's chosen
 * still, or a third of the way in, never past the last frame.
 */
export function calculateStillFrame(options: CalculateStillFrameOptions): number {
  const {durationInFrames, stillFrame = Math.round(durationInFrames / STILL_FRAME_DURATION_DIVISOR)} = options;
  return Math.max(FIRST_FRAME, Math.min(stillFrame, durationInFrames - LAST_FRAME_OFFSET_FRAMES));
}

export interface IsScenePlayingOptions {
  isPausedByReader: boolean;
  isOnscreen: boolean;
  isPageVisible: boolean;
}

/** A scene plays only while the reader has not paused it and can see it. */
export function isScenePlaying(options: IsScenePlayingOptions): boolean {
  const {isPausedByReader, isOnscreen, isPageVisible} = options;
  return !isPausedByReader && isOnscreen && isPageVisible;
}

export interface IsPausedForReaderOptions {
  /** The reader's last explicit choice, or `null` before they touched the controls. */
  readerChoice: boolean | null;
  /** The reduced-motion preference, or `null` while it is unknown, as on the server. */
  isReducedMotion: boolean | null;
}

/**
 * The reader's explicit choice wins. Before one, reduced motion starts on a
 * still, and so does a render that cannot know the preference yet.
 */
export function isPausedForReader(options: IsPausedForReaderOptions): boolean {
  const {readerChoice, isReducedMotion} = options;
  if (readerChoice !== null) return readerChoice;
  return isReducedMotion ?? IS_PAUSED_WHILE_PREFERENCE_UNKNOWN;
}
