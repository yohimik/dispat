import type {FC} from 'react';
import {useDemoSceneContext} from './DemoSceneContext';

import styles from './styles.module.css';

export interface BaseDemoSceneTranscriptProps {}

export interface DemoSceneTranscriptProps extends BaseDemoSceneTranscriptProps {
  children?: never;
}

const TRANSCRIPT_SUMMARY = 'Description and commands';

/** Everything the animation shows, in text, closed by default. */
export const DemoSceneTranscript: FC<DemoSceneTranscriptProps> = () => {
  const {scene} = useDemoSceneContext();

  return (
    <details className={styles.transcript} data-demo-transcript>
      <summary>{TRANSCRIPT_SUMMARY}</summary>
      <p>{scene.description}</p>
      <pre className={styles.command}><code>{scene.commands}</code></pre>
    </details>
  );
};
