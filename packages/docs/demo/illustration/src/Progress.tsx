import React from 'react';
import {AbsoluteFill, interpolate, useCurrentFrame} from 'remotion';
import {alpha, colors, font} from './theme';
import {SceneTerminal, TermRow, cmdRow, outRow, fadeIO, INF, WRN, msg, kv, NO_RUNTIME_WARNING} from './components';
import {useDemoLayout} from './layout';

// Publishing crosses a network boundary, so this scene separates confirmed
// progress from an unrecorded publication, as recovery.md does. A durable tag
// lets a rerun skip recorded work. When a run stops after npm accepted the
// upload and before the tag was written, the next run plans the same version,
// npm refuses the upload, and dispat asks whether the registry holds this
// run's artefact: npm's dist.integrity against the INTEGRITY the build
// exported (release/adoption.go verifyNpmIntegrity), or a
// publish.adoptPublished verify script for other destinations. A match is
// adopted as published (W196); another artefact is refused with E198, which
// the run reports inside E228 and keeps its release lock. Without either
// check, rerunning the npm publish is unsafe: recover forward with a new
// version.
//
// The second run's rows are verbatim from a run of the current build against
// a registry holding the version, with the timestamp normalized: the runtime
// warning (the configuration names no runtime), npm's refusal as the publish
// stage forwards it, W196 and published. Left out: the plan and the stage
// start and finish lines.

const bar = (frame: number, a: number, b: number) =>
  interpolate(frame, [a, b], [0, 1], {extrapolateLeft: 'clamp', extrapolateRight: 'clamp'});

const rows: TermRow[] = [
  cmdRow(18, 'dispat'),
  outRow(55, [{text: '# the run stopped after npm accepted @acme/api@1.5.0, before its tag was written', color: colors.yellow}]),
  cmdRow(130, 'npm view @acme/api@1.5.0 version'),
  outRow(180, [{text: '1.5.0', color: colors.fg}]),
  cmdRow(204, 'dispat'),
  outRow(222, NO_RUNTIME_WARNING),
  outRow(234, [...WRN, msg('npm error code E403'), ...kv('package', 'api'), ...kv('stage', 'publish'), ...kv('version', '1.5.0')]),
  outRow(238, [...WRN, msg('npm error 403 Forbidden - You cannot publish over the previously published versions: 1.5.0.'), ...kv('package', 'api'), ...kv('stage', 'publish'), ...kv('version', '1.5.0')]),
  outRow(250, [...WRN, msg("the destination already held this version as this run's artefact; adopted it as published"), ...kv('code', 'W196'),
    ...kv('evidence', '"the registry\'s integrity of @acme/api@1.5.0 is sha512-Xk2c9Q4dW1Pq="'), ...kv('package', 'api'), ...kv('stage', 'publish'), ...kv('tag', 'api@1.5.0'), ...kv('version', '1.5.0')]),
  outRow(276, [...INF, msg('published'), ...kv('package', 'api'), ...kv('stage', 'publish'), ...kv('tag', 'api@1.5.0'), ...kv('version', '1.5.0')]),
];

export const PROGRESS_DURATION = 380;

const Card: React.FC<{
  active: number;
  left: number;
  label: string;
  title: string;
  body: string;
  color: string;
  mobile?: boolean;
  index?: number;
}> = ({active, left, label, title, body, color, mobile = false, index = 0}) => (
  <div
    style={{
      position: 'absolute',
      left: mobile ? 30 : left,
      right: mobile ? 30 : undefined,
      top: mobile ? 150 + index * 230 : 390,
      width: mobile ? 'auto' : 470,
      height: mobile ? 220 : 300,
      boxSizing: 'border-box',
      padding: mobile ? '16px 26px' : '28px 30px',
      borderRadius: 18,
      border: `1.5px solid ${alpha(color, 0.55)}`,
      background: colors.panel,
      opacity: active,
      transform: `translateY(${(1 - active) * 18}px)`,
    }}
  >
    <div style={{fontSize: mobile ? 26 : 18, letterSpacing: 2.4, textTransform: 'uppercase', color}}>{label}</div>
    <div style={{marginTop: mobile ? 8 : 17, fontSize: 31, fontWeight: 700, color: colors.fg}}>{title}</div>
    <div style={{marginTop: mobile ? 6 : 15, fontSize: mobile ? 26 : 22, lineHeight: mobile ? '32px' : '33px', color: colors.dim}}>{body}</div>
  </div>
);

export const Progress: React.FC = () => {
  const f = useCurrentFrame();
  const mobile = useDemoLayout();
  const opacity =
    bar(f, 0, 10) *
    interpolate(f, [PROGRESS_DURATION - 10, PROGRESS_DURATION - 2], [1, 0], {
      extrapolateLeft: 'clamp',
      extrapolateRight: 'clamp',
    });

  return (
    <AbsoluteFill style={{background: colors.bg, fontFamily: font}}>
      <div style={{position: 'absolute', inset: 0, opacity}}>
        <div style={{position: 'absolute', left: 48, top: 40, fontSize: 28, fontWeight: 700, color: colors.dim}}>dispat</div>
        <div
          style={{
            position: 'absolute',
            left: mobile ? 360 : 960,
            top: mobile ? 100 : 326,
            width: mobile ? 600 : undefined,
            whiteSpace: 'nowrap',
            textAlign: 'center',
            boxSizing: 'border-box',
            transform: 'translateX(-50%)',
            fontSize: mobile ? 26 : 21,
            letterSpacing: 3,
            textTransform: 'uppercase',
            color: colors.green,
            border: `1.5px solid ${alpha(colors.green, 0.4)}`,
            borderRadius: 999,
            padding: '5px 22px',
          }}
        >
          recorded progress
        </div>
        <Card
          active={bar(f, 32, 50)}
          left={190}
          label="confirmed"
          title="Tag records completion"
          body="A rerun finds durable evidence and skips work already recorded."
          color={colors.green}
          mobile={mobile} index={0}
        />
        <Card
          active={bar(f, 118, 140)}
          left={725}
          label="unrecorded"
          title="Published, no tag"
          body="The run stopped after npm accepted the upload and before the tag was written."
          color={colors.yellow}
          mobile={mobile} index={1}
        />
        <Card
          active={bar(f, 204, 226)}
          left={1260}
          label="identity"
          title="Adopt only a match"
          body="The next run adopts the version when npm's integrity matches its build (W196) and refuses another artefact (E198)."
          color={colors.cyan}
          mobile={mobile} index={2}
        />
        <div
          style={{
            position: 'absolute',
            left: mobile ? 36 : 240,
            right: mobile ? 36 : 240,
            top: mobile ? 840 : 720,
            textAlign: 'center',
            fontSize: mobile ? 26 : 24,
            lineHeight: '36px',
            color: colors.dim,
            opacity: fadeIO(f, 220, 238, 372, 392),
          }}
        >
          Rerunning npm publish is unsafe without INTEGRITY or publish.adoptPublished. Recover forward with a new version.
        </div>
        <SceneTerminal rows={rows} f={f} />
      </div>
    </AbsoluteFill>
  );
};
