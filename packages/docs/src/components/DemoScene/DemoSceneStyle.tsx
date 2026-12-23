import type {FC} from 'react';
import {DEMO_SCENE_CSS, DEMO_SCENE_STYLE_HREF, DEMO_SCENE_STYLE_PRECEDENCE} from './styles';

export interface BaseDemoSceneStyleProps {}

export interface DemoSceneStyleProps extends BaseDemoSceneStyleProps {
  children?: never;
}

/** The embed's rules, written once per page by React however many embeds it holds. */
export const DemoSceneStyle: FC<DemoSceneStyleProps> = () => (
  <style href={DEMO_SCENE_STYLE_HREF} precedence={DEMO_SCENE_STYLE_PRECEDENCE}>{DEMO_SCENE_CSS}</style>
);
