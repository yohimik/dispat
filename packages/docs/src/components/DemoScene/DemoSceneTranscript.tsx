import type {FC} from 'react';
import {useDemoSceneContext} from './DemoSceneContext';
import {DEMO_SCENE_CLASS} from './styles';

export interface BaseDemoSceneTranscriptProps {}

export interface DemoSceneTranscriptProps extends BaseDemoSceneTranscriptProps {
  children?: never;
}

const TRANSCRIPT_SUMMARY = 'Description and commands';

/** Everything the animation shows, in text, closed by default. */
export const DemoSceneTranscript: FC<DemoSceneTranscriptProps> = () => {
  const {scene} = useDemoSceneContext();

  return (
    <details className={DEMO_SCENE_CLASS.transcript} data-demo-transcript>
      <summary>{TRANSCRIPT_SUMMARY}</summary>
      <p>{scene.description}</p>
      <pre className={DEMO_SCENE_CLASS.command}><code>{scene.commands}</code></pre>
    </details>
  );
};
