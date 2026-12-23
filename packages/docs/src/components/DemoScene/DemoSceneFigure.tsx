import type {FC} from 'react';
import {DemoSceneCanvas} from './DemoSceneCanvas';
import {useDemoSceneContext} from './DemoSceneContext';
import {DemoSceneControls} from './DemoSceneControls';
import {DemoSceneTranscript} from './DemoSceneTranscript';

import styles from './styles.module.css';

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
      className={styles.figure}
      aria-labelledby={captionId}
      data-demo-embed={scene.id}
      data-demo-load-state={loadState}>
      <DemoSceneCanvas />
      <DemoSceneControls />
      <figcaption className={styles.caption}>
        <span id={captionId} className={styles.title}>{scene.title}</span>
        <DemoSceneTranscript />
      </figcaption>
    </figure>
  );
};
