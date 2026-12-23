import type {FC} from 'react';
import {DemoSceneCanvas} from './DemoSceneCanvas';
import {useDemoSceneContext} from './DemoSceneContext';
import {DemoSceneControls} from './DemoSceneControls';
import {DemoSceneStyle} from './DemoSceneStyle';
import {DemoSceneTranscript} from './DemoSceneTranscript';
import {DEMO_SCENE_CLASS} from './styles';

export interface BaseDemoSceneFigureProps {}

export interface DemoSceneFigureProps extends BaseDemoSceneFigureProps {
  children?: never;
}

/** The embed's layout: canvas, controls, then the caption and its transcript. */
export const DemoSceneFigure: FC<DemoSceneFigureProps> = () => {
  const {scene, captionId, figureRef, loadState} = useDemoSceneContext();

  return (
    <figure
      ref={figureRef}
      className={DEMO_SCENE_CLASS.figure}
      aria-labelledby={captionId}
      data-demo-embed={scene.id}
      data-demo-load-state={loadState}>
      <DemoSceneStyle />
      <DemoSceneCanvas />
      <DemoSceneControls />
      <figcaption className={DEMO_SCENE_CLASS.caption}>
        <span id={captionId} className={DEMO_SCENE_CLASS.title}>{scene.title}</span>
        <DemoSceneTranscript />
      </figcaption>
    </figure>
  );
};
