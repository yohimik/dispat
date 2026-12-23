import type {FC} from 'react';
import {useDemoSceneContext} from './DemoSceneContext';
import {DEMO_SCENE_CLASS} from './styles';

export interface BaseDemoSceneControlsProps {}

export interface DemoSceneControlsProps extends BaseDemoSceneControlsProps {
  children?: never;
}

const PLAY_LABEL = 'Play the animation';
const PAUSE_LABEL = 'Pause the animation';
const REPLAY_LABEL = 'Replay the animation from the start';
const CONTROLS_LABEL = 'Animation controls';
const ICON_VIEW_BOX = '0 0 24 24';
const PLAY_ICON_PATH = 'M8 5v14l11-7z';
const PAUSE_ICON_PATH = 'M6 4h4v16H6zM14 4h4v16h-4z';
const REPLAY_ICON_PATH = 'M12 5V1L7 6l5 5V7a5 5 0 1 1-5 5H5a7 7 0 1 0 7-7z';

/** Play or pause, and replay. Both wait for the player to be ready. */
export const DemoSceneControls: FC<DemoSceneControlsProps> = () => {
  const {loadState, isPausedByReader, togglePlayback, replay} = useDemoSceneContext();
  const isDisabled = loadState !== 'ready';
  const toggleLabel = isPausedByReader ? PLAY_LABEL : PAUSE_LABEL;

  return (
    <div className={DEMO_SCENE_CLASS.controls} role="group" aria-label={CONTROLS_LABEL}>
      <button type="button" className={DEMO_SCENE_CLASS.iconButton} aria-label={toggleLabel} title={toggleLabel}
        disabled={isDisabled} onClick={togglePlayback}>
        <svg viewBox={ICON_VIEW_BOX} aria-hidden="true">
          <path fill="currentColor" d={isPausedByReader ? PLAY_ICON_PATH : PAUSE_ICON_PATH} />
        </svg>
      </button>
      <button type="button" className={DEMO_SCENE_CLASS.iconButton} aria-label={REPLAY_LABEL} title={REPLAY_LABEL}
        disabled={isDisabled} onClick={replay}>
        <svg viewBox={ICON_VIEW_BOX} aria-hidden="true">
          <path fill="currentColor" d={REPLAY_ICON_PATH} />
        </svg>
      </button>
    </div>
  );
};
