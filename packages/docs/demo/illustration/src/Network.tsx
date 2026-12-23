import React from 'react';
import {AbsoluteFill} from 'remotion';
import {SceneTerminal, Wordmark, type TermRow} from './components';
import {useDemoLayout} from './layout';
import {colors, font} from './theme';

export const progress = (frame: number, start: number, duration: number) =>
  Math.max(0, Math.min(1, (frame - start) / duration));

export const Network: React.FC<React.PropsWithChildren<{frame: number; rows: TermRow[]}>> = ({frame, rows, children}) => {
  const mobile = useDemoLayout();
  return (
    <AbsoluteFill style={{background: colors.bg, fontFamily: font}}>
      <Wordmark />
      <svg width={mobile ? 720 : 1920} height={mobile ? 950 : 600}
        style={{position: 'absolute', top: mobile ? 0 : 280}}
        textAnchor="middle" fill={colors.fg} fontFamily={font} fontSize={26}>
        {children}
      </svg>
      <SceneTerminal f={frame} rows={rows} />
    </AbsoluteFill>
  );
};

// Normalize by path length so the same transfer follows bends and reverses
// on the return trip, including when seeking to a frame in the player.
export const Wire: React.FC<{
  path: string; color: string; amount: number; reverse?: boolean; dashed?: boolean; arrow?: boolean;
}> = ({path, color, amount, reverse = false, dashed = false, arrow = false}) => {
  const id = React.useId();
  const marker = arrow && amount === 1 ? `url(#${id})` : undefined;
  const moving = amount > 0 && amount < 1;
  return (
    <g fill="none" strokeLinecap="round" strokeLinejoin="round">
      {arrow && <defs>
        <marker id={id} markerWidth={5} markerHeight={5} refX={5} refY={2.5} orient="auto-start-reverse">
          <path d="M0 0 L5 2.5 L0 5 Z" fill={color} />
        </marker>
      </defs>}
      <path d={path} stroke={colors.panelEdge} strokeWidth={3} strokeDasharray={dashed ? '8 10' : undefined} />
      {amount > 0 && <path d={path} pathLength={1} stroke={color} strokeWidth={4}
        markerStart={reverse ? marker : undefined} markerEnd={reverse ? undefined : marker}
        strokeDasharray={1} strokeDashoffset={(reverse ? -1 : 1) * (1 - amount)} />}
      {moving && <path d={path} pathLength={1} stroke={color} strokeWidth={14}
        strokeDasharray="0.025 1" strokeDashoffset={reverse ? amount - 0.975 : 0.025 - amount} />}
    </g>
  );
};

export const Actor: React.FC<React.PropsWithChildren<{
  x: number; y: number; width: number; height: number; color: string; title: string; status: string;
  detail?: string; work?: number;
}>> = ({x, y, width, height, color, title, status, detail, work, children}) => (
  <g transform={`translate(${x} ${y})`}>
    <rect x={-width / 2} y={-height / 2} width={width} height={height} rx={13}
      fill={colors.panel} stroke={color} strokeWidth={3} />
    <text y={detail || children ? -30 : -10} fontSize={Math.min(28, (width - 24) / (title.length * 0.61))} fontWeight={700}>{title}</text>
    <text y={detail || children ? 9 : 29} fill={color === colors.panelEdge ? colors.dim : color}>{status}</text>
    {detail && <text y={47} fontSize={24} fill={colors.dim}>{detail}</text>}
    {children}
    {work !== undefined && <rect x={-width / 2 + 12} y={height / 2 - 4} height={7} rx={3}
      width={(width - 24) * work} fill={color} />}
  </g>
);
