import type {FC} from 'react';
import {DemoSceneFigure} from './DemoSceneFigure';
import {DemoSceneProvider} from './DemoSceneProvider';

export interface BaseDemoSceneProps {
  /** A scene id from `src/models/demo-scenes/scenes.ts`, such as `distribution`. */
  name: string;
}

export interface DemoSceneProps extends BaseDemoSceneProps {
  children?: never;
}

/**
 * A live scene on a documentation page: `<DemoScene name="distribution" />`.
 * The static page carries the caption and transcript; the player and the
 * scene download only when the reader scrolls near it.
 */
export const DemoScene: FC<DemoSceneProps> = (props) => {
  const {name} = props;

  return (
    <DemoSceneProvider sceneId={name}>
      <DemoSceneFigure />
    </DemoSceneProvider>
  );
};
