import React from 'react';
import {useCurrentFrame} from 'remotion';
import {cmdRow, outRow} from './components';
import {Actor, Network, Wire, progress} from './Network';
import {useDemoLayout} from './layout';
import {fleetCommands, linkCommands, localRelease} from './repository-commands';
import {colors} from './theme';

const note = (at: number, text: string, color = colors.dim) => outRow(at, [{text: '# ' + text, color}]);

const localRows = [
  cmdRow(4, localRelease),
  note(58, 'Skip fleet links. Lock sdk only.', colors.yellow),
  note(105, 'feat(sdk) selects a minor release.'),
  note(173, 'Publish sdk from this checkout.'),
  note(245, 'Record the tag in sdk alone.', colors.green),
];
export const STANDALONE_DURATION = 332;

export const Standalone: React.FC = () => {
  const f = useCurrentFrame();
  const mobile = useDemoLayout();
  const center = mobile ? 360 : 960;
  const half = mobile ? 330 : 730;
  const gap = mobile ? 216 : 485;
  const y = mobile ? 314 : 237;
  const boundary = mobile ? 470 : 353;
  const peers = mobile ? 734 : 496;
  const side = mobile ? 170 : 350;
  const width = mobile ? 192 : 374;
  const excluded = f >= 58;
  return (
    <Network frame={f} rows={localRows}>
      <g transform={`translate(${center} 0)`}>
        <rect x={-half} y={61} width={half * 2} height={boundary - 61} rx={18}
          stroke={excluded ? colors.green : colors.faint} strokeWidth={3} strokeDasharray="10 8" fill="none" />
        <rect x={-240} y={36} width={480} height={50} fill={colors.bg} />
        <text y={71} fontSize={30} fontWeight={700}>
          sdk · --polyrepo=false
        </text>
        <text y={mobile ? 177 : 137} fill={colors.dim}>feat(sdk): new tokenizer</text>
        {['Plan', 'Publish', 'Tag'].map((title, i) => {
          const x = (i - 1) * gap;
          const start = [86, 154, 226][i];
          const done = f >= start + 19;
          const label = ['Minor', '2.4.0', 'sdk@2.4.0'][i];
          return (
            <g key={title}>
              {i > 0 && <Wire path={`M${x - gap + width / 2} ${y} H${x - width / 2}`}
                arrow color={colors.green} amount={progress(f, start - 20, 20)} />}
              <Actor x={x} y={y} width={width} height={mobile ? 148 : 128} title={title}
                status={done ? label : f < start ? 'Waiting' : 'Running'}
                color={done ? colors.green : f >= start ? colors.cyan : colors.panelEdge} work={progress(f, start, 19)} />
            </g>
          );
        })}
        {[-side, side].map((x, i) => (
          <g key={x}>
            <Wire path={`M${x} ${boundary} V${peers - 72}`} dashed amount={0} color={colors.faint} />
            {excluded && <path transform={`translate(${x} ${(boundary + peers - 72) / 2})`}
              d="M-12 -12 L12 12 M-12 12 L12 -12" stroke={colors.yellow} strokeWidth={5} />}
            <Actor x={x} y={peers} width={mobile ? 310 : 440} height={144} title={i ? 'web' : 'api'}
              color={colors.panelEdge} status={excluded ? 'Outside run' : 'Peer'} detail={i ? 'web@5.0.1' : 'api@1.1.2'} />
          </g>
        ))}
        {mobile && <text y={903} fill={colors.dim}>One history · one release lock</text>}
      </g>
    </Network>
  );
};

const linkRows = [
  cmdRow(5, linkCommands[0]),
  note(60, 'Preview from api. No files change.'),
  note(105, 'Propose links to sdk and web.'),
  cmdRow(145, linkCommands[1]),
  note(211, 'Create .links/sdk inside api.'),
  note(258, 'Stage the reverse link in sdk.'),
  note(303, 'Repeat for web.'),
  note(393, 'Review and commit in each repo.', colors.green),
];
export const LINKED_DURATION = 473;

export const LinkedRepos: React.FC = () => {
  const f = useCurrentFrame();
  const mobile = useDemoLayout();
  const top = mobile ? 183 : 124;
  const bottom = mobile ? 724 : 460;
  const gap = mobile ? 171 : 443;
  const applied = f >= 211;
  return (
    <Network frame={f} rows={linkRows}>
      <g transform={`translate(${mobile ? 360 : 960} 0)`}>
        <text y={mobile ? 52 : 32} fill={applied ? colors.green : colors.yellow} fontWeight={700}>
          {f < 60 ? 'Read the roster' : !applied ? 'Preview · star topology' : f < 393 ? 'Stage reciprocal links' : 'Review before committing'}
        </text>
        {['sdk', 'web'].map((name, i) => {
          const sign = i ? 1 : -1;
          const x = sign * gap;
          const start = i ? 303 : 211;
          const staged = f >= start + 84;
          const path = (d: number) => `M${sign * (118 + d)} ${top + 72} C${sign * (118 + d)} ${top + 184} ${x + sign * d} ${bottom - 184} ${x + sign * d} ${bottom - 72}`;
          return (
            <g key={name}>
              {f >= 60 + i * 45 && <>
                <Wire path={path(44)} color={colors.cyan} amount={progress(f, start, 38)} dashed arrow />
                <Wire path={path(-44)} color={colors.green} amount={progress(f, start + 46, 38)} dashed arrow reverse />
                <g transform={`translate(${sign * (118 + gap) / 2} ${(top + bottom) / 2})`}>
                  <rect x={-106} y={-21} width={212} height={42} fill={colors.bg} />
                  <text y={9} fill={staged ? colors.green : colors.dim}>
                    {staged ? '✓ Both ways' : f >= start ? 'Linking' : 'Proposed'}
                  </text>
                </g>
              </>}
              <Actor x={x} y={bottom} width={mobile ? 316 : 466} height={144} title={`repository: ${name}`}
                status={staged ? '.links/api' : 'Own dispat.yaml'} detail={staged ? 'Backlink staged' : 'Roster declared'}
                color={staged ? colors.green : f >= start ? colors.cyan : colors.panelEdge} />
            </g>
          );
        })}
        <Actor x={0} y={top} width={mobile ? 562 : 580} height={144} title="repository: api"
          status="Roster · sdk + web" color={colors.cyan}
          detail={f < 249 ? 'Entry repository' : f < 341 ? '.links/sdk' : '.links/sdk + .links/web'} />
        <text y={mobile ? 894 : 582} fill={colors.dim}>Each peer keeps its own policy.</text>
      </g>
    </Network>
  );
};

const fleetRows = [
  cmdRow(6, fleetCommands[0]),
  note(34, 'Enter web. Follow api to sdk.'),
  note(118, 'feat(sdk)^^ reaches api and web.'),
  cmdRow(180, fleetCommands[1]),
  note(212, 'Lock all three repositories.'),
  note(286, 'Publish and tag sdk.'),
  note(331, 'Record .links/sdk before api ships.'),
  note(405, 'Publish and tag api.'),
  note(450, 'Record .links/api before web ships.'),
  note(524, 'Publish and tag web.', colors.green),
];
export const FLEET_DURATION = 600;
const repos = [
  {name: 'sdk', version: '2.4.0', input: 'feat(sdk)^^'},
  {name: 'api', version: '1.1.3', input: '.links/sdk'},
  {name: 'web', version: '5.0.2', input: '.links/api'},
];

export const Fleet: React.FC = () => {
  const f = useCurrentFrame();
  const mobile = useDemoLayout();
  const gap = mobile ? 283 : 588;
  const width = mobile ? 474 : 398;
  const height = mobile ? 166 : 206;
  const publishing = f >= 212;
  return (
    <Network frame={f} rows={fleetRows}>
      <g transform={`translate(${mobile ? 360 : 960} ${mobile ? 475 : 290})`}>
        <text y={mobile ? -418 : -209} fontSize={31} fontWeight={700} fill={publishing ? colors.green : colors.cyan}>
          {f < 118 ? 'Start in web · follow links' : !publishing ? 'Propagate from sdk' : f < 524 ? 'Publish in dependency order' : 'Three repositories · three tags'}
        </text>
        {repos.map(({name, version, input}, i) => {
          const start = 212 + i * 119;
          const done = f >= start + 74;
          const active = f >= start;
          const found = f >= 34 + (2 - i) * 40;
          const selected = f >= 118 + i * 26;
          const pos = (i - 1) * gap;
          const x = mobile ? 0 : pos;
          const y = mobile ? pos : 0;
          const status = done ? '✓ ' + name + '@' + version : active ? 'Publishing' : selected ? 'Planned · ' + version
            : found ? 'Read history' : 'Waiting';
          const path = mobile ? `M0 ${pos - gap + height / 2} V${pos - height / 2}` : `M${pos - gap + width / 2} 0 H${pos - width / 2}`;
          const pin = start - 45;
          return (
            <g key={name}>
              {i > 0 && <Wire path={path} arrow reverse={f < 118} color={f < 118 ? colors.cyan : colors.green}
                amount={f < 118 ? progress(f, 34 + (2 - i) * 40, 40) : f < pin ? progress(f, 118 + (i - 1) * 26, 26) : progress(f, pin, 45)} />}
              <Actor x={x} y={y} width={width} height={height} title={name === 'web' ? 'web · entry' : name}
                status={status} detail={i === 0 ? input : active ? input + ' recorded' : 'Reads ' + input}
                color={done ? colors.green : active ? colors.yellow : found ? colors.cyan : colors.panelEdge}
                work={progress(f, start, 74)} />
            </g>
          );
        })}
        <text y={mobile ? 448 : 238} fill={colors.dim}>
          {f < 212 ? 'One configuration per peer' : f < 524 ? 'All three repositories locked' : 'Each peer owns its release tag'}
        </text>
      </g>
    </Network>
  );
};
