import React from 'react';
import {AbsoluteFill, interpolate, useCurrentFrame} from 'remotion';
import {colors} from './theme';
import {edges, edgeAnchors, edgePath, pkgs, type Edge, type Pkg} from './graph';
import {MOBILE_NODE_H, NodeView, PkgNode, Wordmark} from './components';
import {MOBILE_HEIGHT, MOBILE_WIDTH, useDemoLayout} from './layout';

const MOBILE_GRAPH_TOP = 110;
const MOBILE_GRAPH_BOTTOM = 840;

/** Stable topological rows for portrait. Cycles fall back to source order. */
const portraitPkgs = (graphPkgs: Pkg[], graphEdges: Edge[]): Pkg[] => {
  const known = new Set(graphPkgs.map(({id}) => id));
  const rank = new Map(graphPkgs.map(({id}) => [id, 0]));
  const indegree = new Map(graphPkgs.map(({id}) => [id, 0]));
  const outgoing = new Map(graphPkgs.map(({id}) => [id, [] as string[]]));
  for (const edge of graphEdges) {
    if (!known.has(edge.from) || !known.has(edge.to)) continue;
    indegree.set(edge.to, (indegree.get(edge.to) ?? 0) + 1);
    outgoing.get(edge.from)?.push(edge.to);
  }
  const queue = graphPkgs.filter(({id}) => indegree.get(id) === 0).map(({id}) => id);
  // The queue grows while it is walked, and the array iterator reads its
  // length on every step, so every package that becomes ready is visited.
  for (const id of queue) {
    for (const next of outgoing.get(id) ?? []) {
      rank.set(next, Math.max(rank.get(next) ?? 0, (rank.get(id) ?? 0) + 1));
      indegree.set(next, (indegree.get(next) ?? 1) - 1);
      if (indegree.get(next) === 0) queue.push(next);
    }
  }
  if (queue.length !== graphPkgs.length) graphPkgs.forEach(({id}) => rank.set(id, 0));

  // Isolated packages sit after the dependency chain so its edges never
  // appear to run through an unrelated package card.
  const connected = new Set(graphEdges.flatMap(({from, to}) => [from, to]));
  const isolatedRank = Math.max(0, ...rank.values()) + 1;
  graphPkgs.filter(({id}) => !connected.has(id)).forEach(({id}) => rank.set(id, isolatedRank));
  const levels = [...new Set(graphPkgs.map(({id}) => rank.get(id) ?? 0))].sort((a, b) => a - b);
  const rows: Pkg[][] = [];
  for (const level of levels) {
    const layer = graphPkgs.filter(({id}) => rank.get(id) === level);
    rows.push(...layer.flatMap((_, index) => (index % 2 === 0 ? [layer.slice(index, index + 2)] : [])));
  }
  const gap = rows.length > 1 ? Math.min(360, (MOBILE_GRAPH_BOTTOM - MOBILE_GRAPH_TOP) / (rows.length - 1)) : 0;
  const span = gap * Math.max(0, rows.length - 1);
  const firstRowY = (MOBILE_GRAPH_TOP + MOBILE_GRAPH_BOTTOM - span) / 2;
  return rows.flatMap((row, rowIndex) =>
    row.map((pkg, column) => ({
      ...pkg,
      x: row.length === 1 ? MOBILE_WIDTH / 2 : column === 0 ? 180 : 540,
      y: firstRowY + rowIndex * gap,
    })),
  );
};

/** One pass from provider to consumer. The trail holds until an optional planning reset. */
export type Pulse = {edge: number; start: number; off?: number};
const TRAVEL_FRAMES = 8;

/**
 * The shared stage: background, wordmark, the edge layer, and the package
 * cards. Scenes supply per-frame node views and propagation windows;
 * everything else is composition-specific overlay.
 */
export const Stage: React.FC<{
  views: Record<string, NodeView>;
  graphPkgs?: Pkg[];
  graphEdges?: Edge[];
  pulses?: Pulse[];
  edgeDraw?: (i: number) => number;
  /** Show the configured build policy on the edges that differ. */
  edgeLabels?: boolean;
  graphOpacity?: number;
  /** The scene's terminal, a block under the graph. */
  terminal?: React.ReactNode;
  children?: React.ReactNode;
}> = ({views, graphPkgs = pkgs, graphEdges = edges, pulses = [], edgeDraw, edgeLabels = false, graphOpacity = 1, terminal, children}) => {
  const frame = useCurrentFrame();
  const mobile = useDemoLayout();
  const displayedPkgs = mobile ? portraitPkgs(graphPkgs, graphEdges) : graphPkgs;
  const nodeLookup = Object.fromEntries(displayedPkgs.map((pkg) => [pkg.id, pkg]));
  const canvasWidth = mobile ? MOBILE_WIDTH : 1920;
  const canvasHeight = mobile ? MOBILE_HEIGHT : 1080;
  const signals = new Map<number, {travel: number; strength: number}>();
  const arrivals = new Map<string, number>();
  for (const {edge, start, off} of pulses) {
    if (frame < start || (off !== undefined && frame >= off + 6)) continue;
    const travel = Math.min(1, (frame - start) / TRAVEL_FRAMES);
    const strength = off === undefined ? 1 : Math.min(1, (off + 6 - frame) / 6);
    signals.set(edge, {travel, strength});
    const to = graphEdges[edge].to;
    const response = interpolate(frame - start - TRAVEL_FRAMES, [-1, 1, 10], [0, 1, 0], {
      extrapolateLeft: 'clamp',
      extrapolateRight: 'clamp',
    });
    arrivals.set(to, Math.max(arrivals.get(to) ?? 0, response * strength));
  }
  return (
    <AbsoluteFill style={{background: colors.bg}}>
      <div style={{opacity: graphOpacity}}>
        <svg
          width={canvasWidth}
          height={canvasHeight}
          style={{position: 'absolute', inset: 0}}
          viewBox={`0 0 ${canvasWidth} ${canvasHeight}`}
        >
          {graphEdges.map((e, i) => {
            const draw = edgeDraw ? edgeDraw(i) : 1;
            const signal = signals.get(i);
            const travel = Math.min(draw, signal?.travel ?? 0);
            const moving = travel > 0 && travel < 1;
            const anchors = mobile
              ? {
                  x1: nodeLookup[e.from].x,
                  y1: nodeLookup[e.from].y + MOBILE_NODE_H / 2,
                  x2: nodeLookup[e.to].x,
                  y2: nodeLookup[e.to].y - MOBILE_NODE_H / 2,
                }
              : edgeAnchors(e, nodeLookup);
            const path = mobile
              ? `M ${anchors.x1} ${anchors.y1} C ${anchors.x1} ${(anchors.y1 + anchors.y2) / 2}, ${anchors.x2} ${(anchors.y1 + anchors.y2) / 2}, ${anchors.x2} ${anchors.y2}`
              : edgePath(e, nodeLookup);
            const siblings = graphEdges.filter((edge) => edge.from === e.from);
            const fanout = mobile && siblings.length > 1;
            const verticalGap = anchors.y2 - anchors.y1;
            const labelT = fanout && verticalGap >= 100 ? 0.8 : 0.5;
            const smoothX = 3 * labelT * labelT - 2 * labelT * labelT * labelT;
            const smoothY = 1.5 * labelT - 1.5 * labelT * labelT + labelT * labelT * labelT;
            const labelX = mobile ? anchors.x1 + (anchors.x2 - anchors.x1) * smoothX : (anchors.x1 + anchors.x2) / 2;
            const labelY = mobile ? anchors.y1 + verticalGap * smoothY : (anchors.y1 + anchors.y2) / 2;
            return (
              <g key={i}>
                <path
                  d={path}
                  fill="none"
                  stroke={colors.faint}
                  strokeWidth={3}
                  pathLength={1}
                  strokeDasharray={1}
                  strokeDashoffset={1 - draw}
                />
                {signal && (
                  <g opacity={signal.strength} fill="none" stroke={colors.green}>
                    <path d={path} pathLength={1} strokeWidth={5} strokeDasharray={1} strokeDashoffset={1 - travel} />
                    {moving && (
                      // A single round dash follows the same path length as the trail, even on bends.
                      <g strokeLinecap="round" strokeDasharray="0.001 2" strokeDashoffset={-travel}>
                        <path d={path} pathLength={1} strokeWidth={18} />
                        <path d={path} pathLength={1} strokeWidth={8} stroke={colors.bg} />
                      </g>
                    )}
                  </g>
                )}
                {edgeLabels && e.label && draw > 0.8 && (
                  <g data-demo-edge-label>
                    <rect
                      x={labelX - (e.label.length * (mobile ? 12 : 10.2) + (mobile ? 24 : 18)) / 2}
                      y={mobile ? labelY - 15 : labelY - 30}
                      width={e.label.length * (mobile ? 12 : 10.2) + (mobile ? 24 : 18)}
                      height={mobile ? 30 : 24}
                      rx={6}
                      fill={colors.bg}
                    />
                    <text
                      x={labelX}
                      y={labelY + (mobile ? 7 : -12)}
                      textAnchor="middle"
                      fill={moving ? colors.green : colors.dim}
                      fontFamily="'JetBrains Mono', monospace"
                      fontSize={mobile ? 20 : 17}
                    >
                      {e.label}
                    </text>
                  </g>
                )}
              </g>
            );
          })}
        </svg>
        {displayedPkgs.map((p) => (
          <PkgNode key={p.id} pkg={p} view={views[p.id] ?? {state: 'idle'}} arrival={arrivals.get(p.id)} />
        ))}
        {terminal}
        <Wordmark />
      </div>
      {children}
    </AbsoluteFill>
  );
};
