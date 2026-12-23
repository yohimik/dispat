import React from 'react';
import {useCurrentFrame} from 'remotion';
import {cmdRow, outRow, typingFrames} from './components';
import {verifyCommand} from './execution-commands';
import {useDemoLayout} from './layout';
import {Actor, Network, Wire, progress} from './Network';
import {colors} from './theme';

// Times are relative to the end of the command. Each beat starts a transfer
// or a local action. The terminal describes the same example as the diagram.
type Beat = [at: number, title: string, note: string];
const opening: Beat[] = [
  [0, 'Fund the job', 'openJob deposits 100 S in escrow.'],
  [44, 'Claim two slots', 'Miners A and B reserve slots.'],
  [82, 'Confirm the miners', 'The sender confirms both claims.'],
  [120, 'Run verify off-chain', 'Each miner runs the pinned inputs.'],
];
const pinned: Beat[] = [
  ...opening,
  [170, 'Commit results', 'A and B commit different results.'],
  [216, 'Compare private digests', 'The client sees a mismatch.'],
  [260, 'Open a third slot', 'The client records disagreement.'],
  [300, 'Admit miner C', 'C claims a slot. Sender confirms.'],
  [350, 'Run the tiebreaker', 'C runs verify and commits.'],
  [410, 'Reveal all three digests', 'A and C match. B is outvoted.'],
  [466, 'Pay the matching miners', 'accept credits A, C and treasury.'],
  [526, 'Deliver artifacts', 'A and C deliver off-chain.'],
  [584, 'Verify the delivery', 'Install the first matching output.'],
];
const bonded: Beat[] = [
  ...opening,
  [170, 'Commit and lock stake', 'Both runs agree for each miner.'],
  [226, 'Reveal both digests', 'A and B reveal the same digest.'],
  [276, 'Hold the payout', 'accept opens the challenge window.'],
  [326, 'Challenge the result', 'A challenger bonds 25 S in fees.'],
  [378, 'Seat the jury', 'Jurors rerun the public job.'],
  [438, 'Commit and reveal votes', 'All five votes match the miners.'],
  [510, 'Uphold the result', 'The appeal period passes. No appeal.'],
  [566, 'Settle the job', 'resolve pays A and B, frees stake.'],
  [626, 'Deliver artifacts', 'Paid miners deliver off-chain.'],
];
const start = typingFrames(verifyCommand) + 10;
type Changes = [number, string][];
const stateAt = (t: number, initial: string, changes: Changes) =>
  changes.reduce((value, [at, next]) => t >= at ? next : value, initial);
const duration = (beats: Beat[]) => start + beats[beats.length - 1][0] + 105;
export const PINNED_DURATION = duration(pinned);
export const BONDED_DURATION = duration(bonded);

const Market: React.FC<{open: boolean}> = ({open}) => {
  const frame = useCurrentFrame();
  const t = frame - start;
  const mobile = useDemoLayout();
  const beats = open ? bonded : pinned;
  const current = Math.max(0, beats.filter(([at]) => at <= t).length - 1);
  const rows = [
    cmdRow(0, verifyCommand),
    ...beats.map(([at, , note]) => outRow(start + at, [{text: `# ${note}`, color: colors.dim}])),
  ];
  const center = mobile ? 360 : 960;
  const offset = mobile ? 173 : 440;
  const sender = open ? -offset : 0;
  const top = mobile ? 176 : 134;
  const sonic = mobile ? 463 : 313;
  const miner = mobile ? 773 : 515;
  const spread = mobile ? 228 : 545;
  const miners = open ? [-offset, offset] : [-spread, 0, spread];
  const reveal = open ? 226 : 410;
  const payout = open ? 566 : 466;
  const deliver = open ? 626 : 526;
  const challenged = open && t >= 326;
  const paid = t >= payout;
  const afterConfirmation: Changes = open ? [[276, 'Await settlement'], [326, 'Run stopped']] : [
    [216, 'Compare digests'], [248, 'Digests differ'], [260, 'Request miner C'], [320, 'Confirm C'],
    [350, 'Await artifacts'], [deliver, 'Check delivery'], [584, '✓ Installed'],
  ];
  const senderStatus = stateAt(t, 'Project wallet', [
    [0, 'Send 100 S'], [44, 'Check claims'], [82, 'Confirm A + B'], [120, 'Await digests'], ...afterConfirmation,
  ]);
  const thirdSlot: Changes = open ? [] : [[286, 'Third slot open'], [346, '3 miners confirmed'], [405, '3 commitments']];
  const challenge: Changes = open ? [[276, 'Challenge window'], [326, 'Disputed · funds held'], [510, 'Result upheld']] : [];
  const escrow = stateAt(t, 'Awaiting funds', [
    [26, 'Escrow · 100 S'], [76, '2 slots claimed'], [108, '2 miners confirmed'], [206, '2 commitments'],
    ...thirdSlot, [reveal, 'Checking digests'], [reveal + 34, '2 matching digests'], ...challenge, [payout, '✓ Settled · 100 S'],
  ]);
  const ledger = paid ? 'Miners 65 S · Treasury 35 S' : open ? 'Bonded · 2 of 2' : 'Pinned · 2 of 3';
  const senderTx = !open && t >= 320 ? 320 : !open && t >= 260 ? 260 : t >= 82 ? 82 : 0;
  const senderWidth = mobile ? (open ? 326 : 462) : 495;
  const minerWidth = mobile ? (open ? 302 : 206) : 410;
  const repoY = mobile ? 906 : miner;

  return (
    <Network frame={frame} rows={rows}>
      <g transform={`translate(${center} 0)`}>
        <text y={mobile ? 50 : 35} fontSize={mobile ? 30 : 32} fontWeight={700}>
          <tspan fill={colors.green}>{String(current + 1).padStart(2, '0')} / {beats.length}  </tspan>
          {beats[current][1]}
        </text>
        <Wire path={`M${sender} ${top + 52} C${sender} ${sonic - 95} ${sender / 2} ${top + 52} ${sender / 2} ${sonic - 70}`} arrow
          amount={progress(t, senderTx, 26)} color={colors.blue} />
        {open && <Wire path={`M${offset / 2} ${sonic - 70} C${offset / 2} ${top + 69} ${offset} ${sonic - 85} ${offset} ${top + 69}`} dashed={!challenged} arrow
          amount={progress(t, t >= 480 ? 480 : 326, 35)} reverse={t >= 480} color={colors.yellow} />}
        {miners.map((x, i) => {
          const third = i === 2;
          const loses = !open && i === 1;
          const claim = third ? 300 : 44 + i * 6;
          const run = third ? 350 : 120;
          const commit = third ? 384 : 170 + i * 10;
          const disclose = reveal + i * 8;
          const credit = paid && !loses;
          const digest = loses ? 'b814' : '7fa2';
          const amount = i === 0 ? '35.75 S' : '29.25 S';
          const counted = t >= reveal + 34;
          const status = stateAt(t, third ? 'Standby' : 'Available', [
            [claim, 'Claimed'], [run, 'Running'], [commit, 'Committed'], [disclose, 'Revealed'],
            [reveal + 34, loses ? 'Outvoted' : 'Matched'], [payout + 26, loses ? 'Outvoted' : '+' + amount],
          ]);
          const detail = t >= disclose || (!open && !third && t >= 216) ? `#${digest} ${counted ? (loses ? '✗' : '✓') : ''}` : t >= commit && open
            ? (i === 0 ? 'Lock 321.75 S' : 'Lock 263.25 S') : open ? 'Free stake' : 'Pinned key';
          const color = t < claim ? colors.panelEdge : !counted ? colors.cyan : loses ? colors.red : colors.green;
          const transfer = credit ? payout : t >= disclose ? disclose : t >= commit ? commit : claim;
          const branch = (sonic + miner) / 2;
          const edge = Math.sign(x) * (mobile ? 341 : 835);
          const side = Math.sign(x);
          const delivery = `M${x} ${miner} H${edge} V${top} H${side * senderWidth / 2}`;
          const toRepo = mobile ? `M${x} ${miner + 72} V${repoY} H${side * 130}`
            : `M${x - side * minerWidth / 2} ${miner} H${side * 130}`;
          return (
            <g key={x}>
              <Wire path={`M${x} ${miner - 72} V${branch} H${x * 0.65} L${x * 0.38} ${sonic + 70}`} arrow
                amount={progress(t, transfer, 26)} reverse={credit} color={color} dashed={third && t < claim} />
              {!open && i === 0 && t >= 216 && t < 260 &&
                <Wire path={delivery} amount={progress(t, 216, 32)} color={colors.blue} arrow />}
              {loses && t >= 216 && t < 260 &&
                <Wire path={`M0 ${miner} V${miner + 83} H${mobile ? 341 : 835} V${top} H${senderWidth / 2}`} arrow
                  amount={progress(t, 216, 32)} color={colors.red} />}
              {credit && t >= deliver && <Wire path={open ? toRepo : delivery} amount={progress(t, deliver + i * 5, 40)} color={colors.green} arrow />}
              <Actor x={x} y={miner} width={minerWidth} height={144} color={color}
                title={`Miner ${'ABC'[i]}`} status={status} detail={detail} work={progress(t, run, commit - run)} />
            </g>
          );
        })}
        <Actor x={sender} y={top} width={senderWidth} height={104}
          title="Transaction sender" status={senderStatus} color={colors.blue} />
        <Actor x={0} y={sonic} width={mobile ? 496 : 588} height={140}
          title="Sonic network" status={escrow} detail={ledger} color={challenged && !paid ? colors.yellow : colors.green} />
        {open && <Actor x={offset} y={top} width={mobile ? 310 : 440} height={138}
          title="Jury" color={challenged ? colors.yellow : colors.panelEdge}
          status={!challenged ? 'On standby' : t < 378 ? 'Seating' : t < 438 ? 'Rerunning' : t < 510 ? 'Voting' : '5 / 5 uphold'}>
          {[0, 1, 2, 3, 4].map((seat) => (
            <circle key={seat} cx={(seat - 2) * 41} cy={42} r={11}
              stroke={t >= 378 ? colors.yellow : colors.faint} strokeWidth={3}
              fill={t >= 448 + seat * 9 ? colors.green : colors.bg} />
          ))}
        </Actor>}
        {open && t >= deliver ? (
          <g transform={`translate(0 ${repoY})`}>
            <rect x={-130} y={-32} width={260} height={64} rx={10} stroke={colors.green} strokeWidth={3} fill={colors.panel} />
            <text y={9}>Git artifacts</text>
          </g>
        ) : mobile && <text y={924} fill={colors.dim}>
          {t >= deliver ? 'Artifacts travel off-chain' : open ? 'Public job · stake required' : 'Private job · pinned keys only'}
        </text>}
      </g>
    </Network>
  );
};

export const Pinned: React.FC = () => <Market open={false} />;
export const Bonded: React.FC = () => <Market open />;
