import React from 'react';
import {AbsoluteFill, interpolate, useCurrentFrame} from 'remotion';
import {SceneTerminal, cmdRow, outRow, typingProgress, type TermRow} from './components';
import {releaseGraph} from './graph';
import {useDemoLayout} from './layout';
import {alpha, colors, font} from './theme';

const release = 'dispat release';
const commit = 'git commit -am "chore(api): repair failing test"';

const CONFIG = 70;
const PLAN = 220;
const CORE_PUBLISHED = 328;
const UTILS_PUBLISHED = 336;
const API_BUILD = 342;
const SDK_PUBLISHED = 388;
const FAILED = 410;
const SKIPPED = 414;
const REPAIR = 476;
const COMMITTED = 550;
const RERUN = 560;
const CATCH_UP = 600;
const API_RETRY = 638;
const API_PUBLISHED = 714;
const WEB_PUBLISHED = 806;
const DONE = 818;

export const ORDER_DURATION = 900;
export const ORDER_STILL_FRAME = 850;

const ramp = (frame: number, start: number, end: number) =>
  interpolate(frame, [start, end], [0, 1], {extrapolateLeft: 'clamp', extrapolateRight: 'clamp'});

type PackageId = 'core' | 'utils' | 'sdk' | 'api' | 'web';
type Status = 'Ready' | 'Waiting' | 'Building' | 'Publishing' | 'Published' | 'Failed' | 'Skipped' | 'Catch up';
type PackageView = {status: Status; detail: string; progress?: number};

const packageInfo: Record<PackageId, {kind: string; tag: string}> = {
  core: {kind: 'Go module', tag: 'core@1.5.0'},
  utils: {kind: 'npm package', tag: 'utils@2.0.4'},
  sdk: {kind: 'npm package', tag: 'sdk@0.3.2'},
  api: {kind: 'Docker image', tag: 'api@0.8.3'},
  web: {kind: 'Docker image', tag: 'web@2.1.1'},
};

function work(frame: number, build: number, publish: number, end: number, tag: string, detail: string): PackageView {
  if (frame < publish) return {status: 'Building', detail, progress: ramp(frame, build, publish)};
  if (frame < end) return {status: 'Publishing', detail: 'Running publish', progress: ramp(frame, publish, end)};
  return {status: 'Published', detail: `Tagged ${tag}`};
}

function view(frame: number, id: PackageId): PackageView {
  const {tag} = packageInfo[id];
  switch (id) {
    case 'core':
      return work(frame, PLAN, 282, CORE_PUBLISHED, tag, 'Building Go module');
    case 'utils':
      return frame < PLAN + 6
        ? {status: 'Ready', detail: 'Independent provider'}
        : work(frame, PLAN + 6, 286, UTILS_PUBLISHED, tag, 'Building npm package');
    case 'sdk':
      return frame < 286
        ? {status: 'Waiting', detail: 'Needs utils build'}
        : work(frame, 286, 352, SDK_PUBLISHED, tag, 'Uses local workspace');
    case 'api':
      if (frame < API_BUILD) return {status: 'Waiting', detail: 'Needs core publish'};
      if (frame < FAILED) return {status: 'Building', detail: 'Uses core@1.5.0', progress: ramp(frame, API_BUILD, FAILED)};
      if (frame < CATCH_UP) return {status: 'Failed', detail: 'Build exited 1'};
      if (frame < API_RETRY) return {status: 'Catch up', detail: 'Build pending'};
      return work(frame, API_RETRY, 680, API_PUBLISHED, tag, 'Retrying the build');
    case 'web':
      if (frame < SKIPPED) return {status: 'Waiting', detail: 'Needs API and SDK'};
      if (frame < CATCH_UP) return {status: 'Skipped', detail: 'Blocked by api'};
      if (frame < API_PUBLISHED) return {status: 'Catch up', detail: 'Needs api publish'};
      return work(frame, API_PUBLISHED, 765, WEB_PUBLISHED, tag, 'Uses API and SDK');
  }
}

const statusColor: Record<Status, string> = {
  Ready: colors.dim, Waiting: colors.dim, Building: colors.cyan, Publishing: colors.cyan,
  Published: colors.green, Failed: colors.red, Skipped: colors.yellow, 'Catch up': colors.yellow,
};

const events: TermRow[] = [
  cmdRow(6, release),
  outRow(PLAN, [{text: 'INF  release plan ready  releasing=5'}]),
  outRow(PLAN + 1, [{text: 'INF  build started  package=core'}]),
  outRow(PLAN + 6, [{text: 'INF  build started  package=utils'}]),
  outRow(286, [{text: 'INF  build started  package=sdk'}]),
  outRow(CORE_PUBLISHED, [{text: 'INF  published  tag=core@1.5.0', color: colors.green}]),
  outRow(UTILS_PUBLISHED, [{text: 'INF  published  tag=utils@2.0.4', color: colors.green}]),
  outRow(API_BUILD, [{text: 'INF  build started  package=api'}]),
  outRow(SDK_PUBLISHED, [{text: 'INF  published  tag=sdk@0.3.2', color: colors.green}]),
  outRow(FAILED, [{text: 'ERR  api build failed: exit status 1', color: colors.red}]),
  outRow(SKIPPED, [{text: 'WRN  W194  web skipped: api failed', color: colors.yellow}]),
  outRow(426, [{text: 'INF  done  published=3 failed=1 skipped=1'}]),
  cmdRow(REPAIR, commit),
  outRow(COMMITTED, [{text: '1 file changed, 1 insertion(+), 1 deletion(-)'}]),
  cmdRow(RERUN, release),
  outRow(CATCH_UP, [{text: 'WRN  W193  api and web: catch-up', color: colors.yellow}]),
  outRow(API_RETRY, [{text: 'INF  build started  package=api'}]),
  outRow(API_PUBLISHED, [{text: 'INF  published  tag=api@0.8.3', color: colors.green}]),
  outRow(API_PUBLISHED + 6, [{text: 'INF  build started  package=web'}]),
  outRow(WEB_PUBLISHED, [{text: 'INF  published  tag=web@2.1.1', color: colors.green}]),
  outRow(DONE, [{text: 'INF  done  published=2 failed=0 skipped=0', color: colors.green}]),
];

function caption(frame: number): [string, string, string] {
  if (frame < CONFIG) return ['One command', 'Release the graph', colors.green];
  if (frame < PLAN) return ['dispat.yaml', 'Only two scripts', colors.cyan];
  if (frame < FAILED) return ['First release', 'Independent builds run together', colors.cyan];
  if (frame < REPAIR) return ['First release stopped', 'Three tags stay published', colors.red];
  if (frame < COMMITTED) return ['Repair', 'Commit the API fix', colors.yellow];
  if (frame < RERUN) return ['Repair committed', 'The API fix is ready', colors.green];
  if (frame < CATCH_UP) return ['Run the same command', release, colors.green];
  if (frame < API_PUBLISHED) return ['Catch-up release', 'Resume at API', colors.yellow];
  if (frame < DONE) return ['Catch-up release', 'Web can build now', colors.cyan];
  return ['Release complete', 'Five published. No repeats.', colors.green];
}

type Point = {x: number; y: number};
const landscape: Record<PackageId, Point> = {
  core: {x: 150, y: 493}, api: {x: 774, y: 493}, web: {x: 1398, y: 493},
  utils: {x: 150, y: 689}, sdk: {x: 774, y: 689},
};
const portrait: Record<PackageId, Point> = {
  core: {x: 34, y: 253}, utils: {x: 380, y: 253},
  api: {x: 34, y: 488}, sdk: {x: 380, y: 488}, web: {x: 207, y: 733},
};

const ids = Object.keys(packageInfo) as PackageId[];
const edgeState = [
  {ready: CORE_PUBLISHED, desktop: 'core publish', mobile: 'publish'},
  {ready: API_PUBLISHED, desktop: 'api publish', mobile: 'publish'},
  {ready: 286, desktop: 'utils build', mobile: 'build'},
  {ready: 352, desktop: 'SDK assets', mobile: 'assets'},
] as const;

const Graph: React.FC<{frame: number; mobile: boolean}> = ({frame, mobile}) => {
  const points = mobile ? portrait : landscape;
  const width = mobile ? 306 : 374;
  const height = mobile ? 154 : 146;
  return (
    <>
      <svg width={mobile ? 720 : 1920} height={mobile ? 1280 : 1080} style={{position: 'absolute', inset: 0}} aria-hidden="true">
        {releaseGraph.edges.map((edge, index) => {
          const from = points[edge.from as PackageId];
          const to = points[edge.to as PackageId];
          const {ready, desktop, mobile: compact} = edgeState[index];
          const blocked = index === 1 && frame >= SKIPPED && frame < CATCH_UP;
          const tint = blocked ? colors.red : frame >= ready ? colors.green : colors.faint;
          const x1 = from.x + (mobile ? width / 2 : width);
          const x2 = to.x + (mobile ? width / 2 : 0);
          const y1 = from.y + (mobile ? height : height / 2);
          const y2 = to.y + (mobile ? 0 : height / 2) + (!mobile && index === 3 ? 38 : 0);
          const midX = (x1 + x2) / 2;
          const midY = (y1 + y2) / 2;
          const path = mobile
            ? `M${x1} ${y1} C${x1} ${midY} ${x2} ${midY} ${x2} ${y2}`
            : `M${x1} ${y1} C${midX} ${y1} ${midX} ${y2} ${x2} ${y2}`;
          const label = blocked ? 'blocked' : mobile ? compact : desktop;
          return (
            <g key={edge.from + edge.to}>
              <path d={path} fill="none" stroke={blocked ? colors.red : colors.faint} strokeWidth={3}
                strokeDasharray={blocked ? '9 7' : undefined} />
              {frame >= ready && <path d={path} fill="none" stroke={colors.green}
                strokeWidth={4} pathLength={1} strokeDasharray={1}
                strokeDashoffset={1 - ramp(frame, ready, ready + 16)} />}
              <rect x={midX - label.length * 7 - 12} y={midY - 17}
                width={label.length * 14 + 24} height={34} rx={7} fill={colors.bg} />
              <text data-demo-edge-label x={midX} y={midY + 8} textAnchor="middle" fill={tint}
                fontSize={mobile ? 23 : 21} fontFamily={font}>{label}</text>
            </g>
          );
        })}
      </svg>
      {ids.map((id) => {
        const {status, detail, progress} = view(frame, id);
        const tint = statusColor[status];
        const point = points[id];
        return (
          <div key={id} style={{
            position: 'absolute', left: point.x, top: point.y, width, height,
            boxSizing: 'border-box', border: `1px solid ${alpha(tint, 0.62)}`,
            borderTop: `4px solid ${tint}`, borderRadius: 12, padding: mobile ? '14px 16px' : '14px 21px',
            background: status === 'Failed' ? `linear-gradient(${alpha(tint, 0.13)}, ${colors.panel})` : colors.panel,
            display: 'flex', flexDirection: 'column', justifyContent: 'space-between',
          }}>
            <div style={{display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8}}>
              <strong style={{fontSize: 35}}>{id}</strong>
              <span style={{color: colors.dim, fontSize: mobile ? 19 : 21}}>{packageInfo[id].kind}</span>
            </div>
            <strong style={{color: tint, fontSize: 24}}>{status}</strong>
            <span style={{color: status === 'Published' ? tint : colors.dim, fontSize: mobile ? 19 : 21}}>{detail}</span>
            {progress !== undefined && (
              <div style={{position: 'absolute', bottom: 0, left: 0, width: `${progress * 100}%`,
                height: 4, background: tint, borderRadius: 3}} />
            )}
          </div>
        );
      })}
    </>
  );
};

const packageYaml = [
  'packages:', '  core:', '    path: core', '    isBuildWaitingPublish: true',
  '    flow:', '      build: build', '      publish: publish',
];
const spaceYaml = [
  'spaces:', '  images:', '    path: images', '    flow:', '      build: build', '      publish: publish',
];
const scriptsYaml = ['scripts:', '  build: ./build.sh', '  publish: ./publish.sh'];

const YamlPanel: React.FC<{title: string; lines: string[]; mobile: boolean; frame: number}> = ({title, lines, mobile, frame}) => (
  <div style={{background: colors.terminal, border: `1px solid ${colors.panelEdge}`, borderRadius: 12, overflow: 'hidden'}}>
    <div style={{background: colors.panel, borderBottom: `1px solid ${colors.panelEdge}`,
      color: colors.cyan, padding: '9px 22px', fontSize: 23, fontWeight: 700}}>{title}</div>
    <pre style={{margin: 0, padding: '12px 20px', fontFamily: font, fontSize: mobile ? 26 : 27,
      lineHeight: mobile ? '35px' : '40px', color: colors.fg}}>
      {lines.map((line) => {
        const colon = line.indexOf(':') + 1;
        const key = line.slice(0, colon);
        const binding = key.trim().slice(0, -1);
        const highlight = binding === 'build' ? ramp(frame, CONFIG + 15, CONFIG + 27)
          : binding === 'publish' ? ramp(frame, CONFIG + 58, CONFIG + 70) : 0;
        const accent = binding === 'build' ? colors.cyan : colors.green;
        return (
          <div key={line} style={{background: alpha(accent, highlight * 0.18), borderRadius: 4}}>
            <span style={{color: highlight > 0.5 ? accent : colors.blue}}>{key}</span>
            {line.slice(colon)}
          </div>
        );
      })}
    </pre>
  </div>
);

const Configuration: React.FC<{mobile: boolean; frame: number}> = ({mobile, frame}) => (
  <div style={{position: 'absolute', left: mobile ? 38 : 150, right: mobile ? 38 : 150,
    top: mobile ? 199 : 460}}>
    <div style={{marginBottom: mobile ? 20 : 26, color: colors.dim, fontSize: mobile ? 24 : 27}}>
      One package or a group of packages
    </div>
    <div style={{display: 'grid', gap: mobile ? 15 : 22,
      gridTemplateColumns: mobile ? '1fr' : '1fr 1.15fr 1fr', alignItems: 'start'}}>
      <YamlPanel title="Shared scripts" lines={scriptsYaml} mobile={mobile} frame={frame} />
      <YamlPanel title="One package" lines={packageYaml} mobile={mobile} frame={frame} />
      <YamlPanel title="Package group (space)" lines={spaceYaml} mobile={mobile} frame={frame} />
    </div>
  </div>
);

const openingPoints: Record<PackageId, Point> = {
  core: {x: 80, y: 58}, utils: {x: 80, y: 170}, api: {x: 290, y: 58},
  sdk: {x: 290, y: 170}, web: {x: 500, y: 114},
};

const Opening: React.FC<{frame: number; mobile: boolean}> = ({frame, mobile}) => (
  <>
    <svg aria-hidden="true" viewBox="0 0 580 230" style={{
      position: 'absolute', left: mobile ? 37 : 150, width: mobile ? 646 : 1620,
      height: mobile ? 440 : 330, top: mobile ? 342 : 452,
    }}>
      {releaseGraph.edges.map((edge, index) => {
        const from = openingPoints[edge.from as PackageId];
        const to = openingPoints[edge.to as PackageId];
        const path = `M${from.x} ${from.y} L${to.x} ${to.y}`;
        return (
          <g key={edge.from + edge.to}>
            <path d={path} fill="none" stroke={colors.panelEdge} strokeWidth={4} />
            <path d={path} fill="none" stroke={colors.green} strokeWidth={4}
              pathLength={1} strokeDasharray={1} strokeDashoffset={1 - ramp(frame, index * 6, 25 + index * 7)} />
          </g>
        );
      })}
      {ids.map((id) => {
        const {x, y} = openingPoints[id];
        return (
          <g key={id}>
            <rect x={x - 57} y={y - 28} width={114} height={56} rx={10} fill={colors.panel}
              stroke={colors.green} strokeWidth={2} />
            <text x={x} y={y + 8} textAnchor="middle" fill={colors.fg} fontFamily={font}
              fontSize={23} fontWeight={700}>{id}</text>
          </g>
        );
      })}
    </svg>
    <div data-demo-terminal style={{position: 'absolute', left: mobile ? 20 : 150, right: mobile ? 20 : 150,
      bottom: mobile ? 20 : 66, height: mobile ? 300 : 142, boxSizing: 'border-box',
      display: 'flex', alignItems: 'center', background: colors.terminal, border: `1px solid ${colors.panelEdge}`,
      borderRadius: 12, padding: mobile ? '0 31px' : '0 47px', fontSize: mobile ? 40 : 56}}>
      <div>
        <span style={{color: colors.green}}>$ </span>
        {release.slice(0, Math.ceil(release.length * typingProgress(frame, 6, release)))}
        {frame < 31 && <span style={{color: colors.green}}>█</span>}
      </div>
    </div>
  </>
);

export const Order: React.FC = () => {
  const frame = useCurrentFrame();
  const mobile = useDemoLayout();
  const [chapter, title, tint] = caption(frame);
  const completed = ids.filter((id) => frame >= PLAN && view(frame, id).status === 'Published').length;

  return (
    <AbsoluteFill style={{background: colors.bg, color: colors.fg, fontFamily: font}}>
      <div style={{position: 'absolute', left: mobile ? 38 : 150, right: mobile ? 38 : 150, top: mobile ? 42 : 310}}>
        <div style={{color: tint, fontSize: mobile ? 24 : 27, fontWeight: 700}}>{chapter}</div>
        <div style={{fontSize: mobile ? 46 : 54, fontWeight: 700, lineHeight: 1.15, marginTop: 9}}>{title}</div>
        {frame >= PLAN && (
          <div style={{marginTop: 13, display: 'flex', alignItems: 'center', gap: 12,
            color: colors.dim, fontSize: mobile ? 22 : 24}}>
            <span style={{color: completed ? colors.green : colors.dim}}>{completed}/5</span>
            <span>release tags</span>
            <span style={{display: 'flex', gap: 5}} aria-hidden="true">
              {ids.map((id, i) => <span key={id} style={{width: 25, height: 4,
                background: completed > i ? colors.green : colors.panelEdge}} />)}
            </span>
          </div>
        )}
      </div>
      {frame < CONFIG ? (
        <Opening frame={frame} mobile={mobile} />
      ) : frame < PLAN ? (
        <Configuration mobile={mobile} frame={frame} />
      ) : (
        <>
          <Graph frame={frame} mobile={mobile} />
          <SceneTerminal rows={events} f={frame} lines={4} />
        </>
      )}
    </AbsoluteFill>
  );
};
