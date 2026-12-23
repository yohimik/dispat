import React from 'react';
import {useCurrentFrame} from 'remotion';
import {cmdRow, outRow, type TermRow} from './components';
import {releaseCommands} from './execution-commands';
import {useDemoLayout} from './layout';
import {Actor, Network, Wire, progress} from './Network';
import {colors} from './theme';

const interval = 244;
const modes = [
  {name: 'Compilation (default)', color: colors.green, notes: [
    'One node signs the complete graph.', 'Choreographers verify and claim.', 'The orchestrator publishes and tags.',
  ]},
  {name: 'Hybrid', color: colors.cyan, notes: [
    'Keep publish and tag commands local.', 'Choreographers take only builds.', 'Both builds unlock publication.',
  ]},
  {name: 'Interpretation', color: colors.blue, notes: [
    'Every node reads the pinned inputs.', 'Each derives its own plan and graph.', 'Digests match. Claims can proceed.',
  ]},
];
export const DISTRIBUTION_DURATION = modes.length * interval + 60;

function timeline(mobile: boolean) {
  const rows: TermRow[] = [];
  const starts = releaseCommands.map((command, i) => {
    const row = cmdRow(i * interval, mobile ? command.replace(' --', ' \\\n  --') : command);
    rows.push(row);
    const start = row.kind === 'cmd' ? row.typeEnd : row.start;
    const {color, notes} = modes[i];
    [0, 46, 118].forEach((offset, j) => rows.push(outRow(start + offset, [{text: `# ${notes[j]}`, color}])));
    return start;
  });
  return {rows, starts};
}
const portrait = timeline(true);
const landscape = timeline(false);

// Two independent builds feed publication, then a release tag. Compilation
// constructs this once. Interpretation constructs a copy at each node.
const Plan: React.FC<{x: number; y: number; frame: number; color: string}> = ({x, y, frame, color}) => (
  <g transform={`translate(${x} ${y})`} data-demo-plan="">
    {[-19, 19].map((dy) => <Wire key={dy} path={`M-53 ${dy} H-26 L0 0`} amount={progress(frame, 5, 9)} color={color} />)}
    <Wire path="M0 0 H53" amount={progress(frame, 14, 9)} color={color} />
    {[[-53, -19, 0], [-53, 19, 4], [0, 0, 14], [53, 0, 23]].map(([cx, cy, at]) => (
      <rect key={at} x={cx - 9} y={cy - 9} width={18} height={18} rx={3}
        fill={frame >= at ? color : colors.bg} stroke={frame >= at ? color : colors.faint} strokeWidth={2} />
    ))}
  </g>
);

const Builds: React.FC<{frame: number; hybrid: boolean; color: string}> = ({frame, hybrid, color}) => {
  const mobile = useDemoLayout();
  const dx = mobile ? 170 : 143;
  const top = mobile ? 54 : 78;
  const bottom = mobile ? 144 : 218;
  const nodeTop = mobile ? 211 : 350;
  const height = mobile ? 86 : 118;
  const local = frame >= 131;
  return (
    <>
      {[-dx, dx].map((x, i) => {
        const end = 92 + i * 15;
        const returning = frame >= end && !local;
        const path = hybrid ? `M${x} ${bottom} V${nodeTop}`
          : `M0 ${bottom} V${(bottom + nodeTop) / 2} H${x} V${nodeTop}`;
        const sent = hybrid ? 10 + i * 10 : 24;
        const pkg = i ? 'web' : 'api';
        const state = frame < sent + 22 ? 'Waiting' : frame < 56 ? (hybrid ? 'Claim build' : 'Verify graph')
          : frame < end ? `Building ${pkg}` : frame < end + 21 ? 'Send output' : `✓ Built ${pkg}`;
        return (
          <g key={x}>
            <Wire path={path} color={returning ? colors.green : color} reverse={returning} arrow
              amount={returning ? progress(frame, end, 21) : progress(frame, sent, 22)} />
            <Actor x={x} y={nodeTop + height / 2} width={mobile ? 310 : 262} height={height}
              title={`Choreographer ${i ? 'B' : 'A'}`} status={state}
              work={progress(frame, 56, end - 56)}
              color={frame >= end ? colors.green : frame >= sent + 22 ? color : colors.panelEdge} />
          </g>
        );
      })}
      <text y={(bottom + nodeTop) / 2 + 9} fontSize={24} fill={frame >= 0 ? color : colors.dim}
        stroke={colors.bg} strokeWidth={12} paintOrder="stroke">
        {frame >= 92 && !local ? 'Outputs' : hybrid ? 'Builds only' : 'Signed graph'}
      </text>
      {hybrid ? (
        <g>
          <rect x={-dx - 112} y={top} width={2 * dx + 224} height={bottom - top} rx={13}
            fill={colors.panel} stroke={frame >= 0 ? color : colors.faint} strokeDasharray="9 7" strokeWidth={3} />
          <text y={top + (mobile ? 29 : 41)} fontWeight={700}>Orchestrator only</text>
          <g transform={`translate(0 ${bottom - (mobile ? 27 : 42)})`}>
            <Wire path="M-50 0 H64" color={colors.green} amount={progress(frame, 135, 14)} arrow />
            <text x={-dx} y={9} fill={local ? colors.green : colors.dim}>{local ? '✓ Publish' : 'Publish'}</text>
            <text x={dx} y={9} fill={frame >= 149 ? colors.green : colors.dim}>{frame >= 149 ? '✓ Tag' : 'Tag'}</text>
            {!local && <g stroke={frame >= 0 ? colors.yellow : colors.dim} strokeWidth={4} fill={colors.panel}>
              <path d="M-10 0 V-7 a10 10 0 0 1 20 0 V0" />
              <rect x={-15} y={-2} width={30} height={20} rx={3} />
            </g>}
          </g>
        </g>
      ) : (
        <g transform={`translate(0 ${(top + bottom) / 2})`}>
          <rect x={-248} y={(top - bottom) / 2} width={496} height={bottom - top} rx={13}
            fill={colors.panel} stroke={frame >= 0 ? color : colors.panelEdge} strokeWidth={3} />
          <Plan x={-154} y={0} frame={frame} color={color} />
          <text x={78} y={-10} fontWeight={700} fontSize={28}>Orchestrator</text>
          <text x={78} y={29} fill={frame >= 0 ? color : colors.dim}>
            {frame < 24 ? 'Plan once' : !local ? 'Graph signed' : frame < 149 ? 'Publishing' : '✓ Release tagged'}
          </text>
        </g>
      )}
    </>
  );
};

const Interpretation: React.FC<{frame: number; color: string}> = ({frame, color}) => {
  const mobile = useDemoLayout();
  const gap = mobile ? 224 : 185;
  const input = mobile ? 76 : 132;
  const top = mobile ? 148 : 260;
  const height = mobile ? 150 : 208;
  return (
    <>
      {[-gap, 0, gap].map((x, i) => {
        const ready = 79 + i * 13;
        const building = frame >= 118 && i !== 1;
        const label = i === 1 ? 'Orchestrator' : i === 0 ? 'Choreographer A' : 'Choreographer B';
        const pkg = i === 0 ? 'api' : 'web';
        const state = frame < 28 ? 'Inputs' : frame < ready ? 'Derive' : frame < 118 ? '#a92f'
          : i === 1 ? (frame < 151 ? 'Wait' : '✓ Publish') : frame < 144 ? `Build ${pkg}` : `✓ ${pkg}`;
        return (
          <g key={x}>
            <Wire path={`M0 ${input} H${x} V${top}`} color={color} amount={progress(frame, 0, 28)} arrow />
            <rect x={x - gap / 2 + 6} y={top} width={gap - 12} height={height} rx={12}
              fill={colors.panel} stroke={frame >= ready ? colors.green : frame >= 28 ? color : colors.panelEdge} strokeWidth={3} />
            <text x={x} y={top + 33} fontSize={mobile ? 21 : 18} fontWeight={700}>{label}</text>
            <Plan x={x} y={top + height / 2} frame={frame - 30 - i * 13} color={frame >= ready ? colors.green : color} />
            <text x={x} y={top + height - 14} fontSize={25} fill={frame >= ready ? colors.green : colors.dim}>{state}</text>
            {building && <rect x={x - gap / 2 + 16} y={top + height - 4} width={(gap - 32) * progress(frame, 118, 26)}
              height={7} rx={3} fill={colors.green} />}
          </g>
        );
      })}
      <rect x={-135} y={input - 25} width={270} height={50} rx={12}
        fill={colors.panel} stroke={frame >= 0 ? color : colors.panelEdge} strokeWidth={3} />
      <text y={input + 9} fontWeight={700}>{frame >= 105 && frame < 150 ? 'Digests match' : 'Pinned inputs'}</text>
    </>
  );
};

export const Distribution: React.FC = () => {
  const f = useCurrentFrame();
  const mobile = useDemoLayout();
  const {rows, starts} = mobile ? portrait : landscape;
  const active = Math.min(Math.floor(f / interval), modes.length - 1);
  return (
    <Network frame={f} rows={rows}>
      {modes.map(({name, color}, i) => {
        const frame = f - starts[i];
        const done = frame >= 154;
        return (
          <g key={name} transform={`translate(${mobile ? 360 : 370 + i * 590} ${mobile ? 4 + i * 316 : 20})`}>
            <text y={34} fontSize={mobile ? 32 : 35} fontWeight={700} fill={i <= active ? color : colors.dim}>
              {done ? '✓ ' : i === active ? '▸ ' : ''}{name}
            </text>
            {i === 2 ? <Interpretation frame={frame} color={color} /> : <Builds frame={frame} hybrid={i === 1} color={color} />}
          </g>
        );
      })}
      {!mobile && <text x={960} y={560} fontSize={29} fill={modes[active].color}>
        {f >= DISTRIBUTION_DURATION - 60 ? 'Only the orchestrator publishes artifacts and writes release tags.'
          : ['One signed graph fans out to both choreographers.', 'Publish and tag commands stay behind the dashed boundary.',
            'All three nodes must agree on the plan and graph before work starts.'][active]}
      </text>}
    </Network>
  );
};
