import React from 'react';
import {AbsoluteFill, interpolate, useCurrentFrame} from 'remotion';
import {alpha, colors, font} from './theme';
import {SceneTerminal, TermRow, CapSeg, cmdRow, outRow, INF, WRN, msg, kv, NO_RUNTIME_WARNING} from './components';
import {useDemoLayout} from './layout';

// The steps-as-commands claim, twenty-two seconds at Root.tsx's twenty
// frames per second: the release flow is the same everywhere, but each
// package orders its own step set inside it, so the strip is drawn INSIDE
// each package's row. The run keeps the default records (no release commit),
// so every package is tagged and recorded right after its own publish.
//
// core takes the release's own records: changelog and tag, written by the
// run right after the publish. api nests `dispat changelog` and
// `dispat commit --tag` in its beforePublish, so the tagged commit contains
// the changelog; the run's own recorder and tagging then find both done and
// skip them (W223, W226), as TestStandaloneStepsInsideAReleaseFlow asserts.
// utils's announce script opts in by exporting DISPAT_EXPORT_GITHUB and runs
// `dispat github`, so its GitHub release follows the upload. A nested command's output reaches
// the terminal through the stage's stdout, as the run's INF line wrapping
// the nested one, with the stage's package, stage and version fields after
// it (release/linewriter.go). Last, `dispat changelog -p core` run alone
// after the release finds core outside the window: a tagged package has
// nothing pending.
//
// The rows are a subset of a real run's lines, verbatim, with timestamps
// and durations normalized and the concurrent packages interleaved as the
// strips draw them. Left out: the plan lines, the
// other stages' start and finish lines, the script output, each nested
// command's closing "finished" line, the "github release skipped" notices
// for the packages that export no asset, and the per-package summaries.
// The configuration names no runtime, so the run warns once as its first
// script starts.
//
// No title: the landing page crops the clip's empty top strip away and
// shows the feature text under the clip.

const bar = (frame: number, a: number, b: number) =>
  interpolate(frame, [a, b], [0, 1], {extrapolateLeft: 'clamp', extrapolateRight: 'clamp'});

type StepKind = 'stage' | 'step command' | 'record';

type Step = {name: string; at: number; dur: number; kind: StepKind};

type Row = {
  id: string;
  eco: string;
  ecoColor: string;
  y: number;
  note: string;
  steps: Step[];
};

// One strip per package: the same run, each package's own step set. `kind`
// tells a stage from a step command in the flow and from a record the run
// writes itself.
const ROWS: Row[] = [
  {
    id: 'core',
    eco: 'npm',
    ecoColor: colors.red,
    y: 392,
    note: "the release's own records, written by the run right after the publish",
    steps: [
      {name: 'build', at: 40, dur: 62, kind: 'stage'},
      {name: 'publish', at: 106, dur: 22, kind: 'stage'},
      {name: 'changelog', at: 130, dur: 8, kind: 'record'},
      {name: 'tag', at: 138, dur: 8, kind: 'record'},
    ],
  },
  {
    id: 'api',
    eco: 'docker',
    ecoColor: colors.blue,
    y: 562,
    note: 'flow.beforePublish: [changelog, commit --tag]. The tagged commit contains the changelog.',
    steps: [
      {name: 'build', at: 40, dur: 64, kind: 'stage'},
      {name: 'changelog', at: 110, dur: 18, kind: 'step command'},
      {name: 'commit --tag', at: 132, dur: 20, kind: 'step command'},
      {name: 'publish', at: 158, dur: 38, kind: 'stage'},
    ],
  },
  {
    id: 'utils',
    eco: 'go',
    ecoColor: colors.cyan,
    y: 732,
    note: 'flow.announce: dispat github. The GitHub release follows the artifact upload.',
    steps: [
      {name: 'build', at: 40, dur: 60, kind: 'stage'},
      {name: 'publish', at: 106, dur: 40, kind: 'stage'},
      {name: 'github', at: 170, dur: 22, kind: 'step command'},
    ],
  },
];

// A nested step command's line as the run forwards it: the run's own INF,
// then the nested command's line, then the stage's fields.
const NESTED: CapSeg[] = [...INF, ...INF];

const rows: TermRow[] = [
  cmdRow(14, 'dispat'),
  outRow(44, [...INF, msg('build started'), ...kv('package', 'core'), ...kv('stage', 'build'), ...kv('version', '1.5.0')]),
  outRow(46, NO_RUNTIME_WARNING),
  // api's beforePublish runs the nested `dispat changelog` and `dispat commit --tag`.
  outRow(126, [...NESTED, msg('changelog written'), ...kv('package', 'api'), ...kv('tag', 'api@0.8.3'),
    ...kv('package', 'api'), ...kv('stage', 'publish'), ...kv('version', '0.8.3')]),
  outRow(148, [...INF, msg('published'), ...kv('package', 'core'), ...kv('stage', 'publish'), ...kv('tag', 'core@1.5.0'), ...kv('version', '1.5.0')]),
  outRow(152, [...NESTED, msg('created release commit'), ...kv('commitMessage', '"chore(release): api@0.8.3"'), ...kv('package', 'api'), ...kv('tag', 'api@0.8.3'),
    ...kv('package', 'api'), ...kv('stage', 'publish'), ...kv('version', '0.8.3')]),
  outRow(160, [...INF, msg('published'), ...kv('package', 'utils'), ...kv('stage', 'publish'), ...kv('tag', 'utils@2.0.4'), ...kv('version', '2.0.4')]),
  // utils's announce runs the nested `dispat github`.
  outRow(194, [...NESTED, msg('github release created'), ...kv('draft', 'false'), ...kv('package', 'utils'), ...kv('tag', 'utils@2.0.4'),
    ...kv('package', 'utils'), ...kv('stage', 'announce'), ...kv('version', '2.0.4')]),
  // The run's own tagging and recorder find what api's flow already wrote.
  outRow(200, [...WRN, msg('tag already exists at the release commit, skipped'), ...kv('code', 'W223'), ...kv('package', 'api'), ...kv('stage', 'publish'), ...kv('tag', 'api@0.8.3'), ...kv('version', '0.8.3')]),
  outRow(208, [...WRN, msg('changelog entry already exists, skipped'), ...kv('code', 'W226'), ...kv('package', 'api'), ...kv('tag', 'api@0.8.3')]),
  outRow(216, [...INF, msg('published'), ...kv('package', 'api'), ...kv('stage', 'publish'), ...kv('tag', 'api@0.8.3'), ...kv('version', '0.8.3')]),
  outRow(250, [...INF, msg('done'), ...kv('cancelled', '0'), ...kv('failed', '0'), ...kv('held', '0'), ...kv('published', '3'), ...kv('skipped', '0'), ...kv('took', '41.8s'), ...kv('unchanged', '0')]),
  cmdRow(300, 'dispat changelog -p core'),
  outRow(344, [...INF, msg('package is outside the window, nothing to do'), ...kv('package', 'core')]),
  outRow(372, [{text: '# run alone after its release, a step finds nothing pending', color: colors.dim}]),
];

export const TERMINAL_DURATION = 442;

const BLOCK_W = 246;

export const Terminal: React.FC = () => {
  const f = useCurrentFrame();
  const mobile = useDemoLayout();
  const opacity =
    bar(f, 0, 10) *
    interpolate(f, [TERMINAL_DURATION - 10, TERMINAL_DURATION - 2], [1, 0], {
      extrapolateLeft: 'clamp',
      extrapolateRight: 'clamp',
    });

  return (
    <AbsoluteFill style={{background: colors.bg, fontFamily: font}}>
      {/* The fade dims the content onto the canvas, never the canvas itself. */}
      <div style={{position: 'absolute', inset: 0, opacity}}>
      <div style={{position: 'absolute', left: 48, top: 40, fontSize: 28, fontWeight: 700, color: colors.dim}}>dispat</div>
      {ROWS.map((row) => (
        <div key={row.id}>
          {/* The package this strip belongs to. */}
          <div style={{position: 'absolute', left: mobile ? 30 : 140, top: mobile ? 150 + ROWS.indexOf(row) * 270 : row.y + 4, width: mobile ? 650 : 310}}>
            <span style={{fontSize: 30, fontWeight: 700, color: colors.fg}}>{row.id}</span>
            <span
              style={{
                marginLeft: 14,
                fontSize: mobile ? 26 : 17,
                color: row.ecoColor,
                border: `1.5px solid ${alpha(row.ecoColor, 0.4)}`,
                borderRadius: 999,
                padding: '1px 12px',
              }}>
              {row.eco}
            </span>
          </div>
          {row.steps.map((step, i) => {
            const lit = f >= step.at;
            const active = lit && f < step.at + step.dur;
            const c = active ? colors.cyan : lit ? colors.green : colors.faint;
            return (
              <div key={step.name} style={{position: 'absolute', left: mobile ? 30 + (i % 3) * 220 : 470 + i * 266, top: mobile ? 215 + ROWS.indexOf(row) * 270 + Math.floor(i / 3) * 76 : row.y - 4, width: mobile ? 200 : BLOCK_W}}>
                <div
                  style={{
                    borderRadius: 12,
                    border: `2px ${step.kind === 'step command' ? 'dashed' : 'solid'} ${c}`,
                    background: colors.panel,
                    boxShadow: active ? `0 0 24px ${alpha(c, 0.2)}` : 'none',
                    padding: '15px 0 13px',
                    textAlign: 'center',
                    fontSize: mobile ? 26 : 22,
                    whiteSpace: 'nowrap',
                    fontWeight: 700,
                    color: lit ? colors.fg : colors.dim,
                  }}>
                  {step.name}
                  {/* A dashed border marks a step command among the stages. */}
                  <div style={{display: mobile ? 'none' : 'block', marginTop: 2, fontSize: 14, fontWeight: 400, color: colors.dim, minHeight: 18}}>
                    {step.kind}
                  </div>
                </div>
              </div>
            );
          })}
          <div style={{position: 'absolute', left: mobile ? 30 : 470, right: mobile ? 30 : 120, top: mobile ? 355 + ROWS.indexOf(row) * 270 : row.y + 88, fontSize: mobile ? 22 : 17, lineHeight: mobile ? '29px' : undefined, color: colors.dim}}>
            {row.note}
          </div>
        </div>
      ))}
      <SceneTerminal rows={rows} f={f} />
      </div>
    </AbsoluteFill>
  );
};
