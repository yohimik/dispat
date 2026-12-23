import {DEMO_SCENE_FPS} from '@site/src/models/demo-scenes/scenes';
import type {FC} from 'react';
import {useDemoSceneContext} from './DemoSceneContext';
import {DEMO_SCENE_CLASS} from './styles';

export interface BaseDemoSceneCanvasProps {}

export interface DemoSceneCanvasProps extends BaseDemoSceneCanvasProps {
  children?: never;
}

const PLAYER_STYLE = {width: '100%', height: '100%'};
const RETRY_LABEL = 'Try again';
const LOAD_FAILURE_MESSAGE = 'The animation could not load. The description below says what it shows.';

/**
 * The reserved canvas. It holds its aspect ratio before anything loads, so
 * the page never shifts; the player fills it once its chunks arrive.
 */
export const DemoSceneCanvas: FC<DemoSceneCanvasProps> = () => {
  const {scene, canvasRef, loadState, chunks, isMobile, initialFrame, attachPlayer, retryLoad} = useDemoSceneContext();

  return (
    <div ref={canvasRef} className={DEMO_SCENE_CLASS.canvas}>
      <div className={DEMO_SCENE_CLASS.viewport} data-demo-layout={isMobile ? 'portrait' : 'landscape'} aria-hidden="true">
        {chunks && (
          <chunks.LivePlayer
            ref={attachPlayer}
            component={chunks.scene.component}
            durationInFrames={chunks.scene.duration}
            mobile={isMobile}
            sourceHeight={scene.sourceHeightPixels}
            cropTop={scene.cropTopPixels}
            fps={DEMO_SCENE_FPS}
            initialFrame={initialFrame}
            controls={false}
            acknowledgeRemotionLicense
            style={PLAYER_STYLE}
          />
        )}
      </div>
      {loadState === 'failed' && (
        <div className={DEMO_SCENE_CLASS.failure} role="status" data-demo-load-status>
          {LOAD_FAILURE_MESSAGE}{' '}
          <button type="button" onClick={retryLoad}>{RETRY_LABEL}</button>
        </div>
      )}
    </div>
  );
};
