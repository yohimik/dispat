import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import test from 'node:test';

// The bonded open market's pages state numbers that live in Go and Solidity.
// These checks read the sources and fail when a page no longer says what the
// code does, so the docs cannot drift from a changed default or bound.
const root = new URL('../../../', import.meta.url);
const read = (path) => fs.readFile(new URL(path, root), 'utf8');
const docs = (path) => read(`packages/docs/docs/${path}`);

const goSources = {
  bonded: 'services/dispat/internal/mining/bonded.go',
  chain: 'services/dispat/internal/mining/bonded_chain.go',
  timing: 'services/dispat/internal/chainprofile/mining_timing.go',
  models: 'pkg/models/mining.go',
  reservation: 'services/dispat/internal/sonic/reservation.go',
  exposure: 'services/dispat/internal/mining/exposure.go',
  reexecution: 'services/dispat/internal/mining/reexecution.go',
  mirror: 'services/dispat/internal/mining/source_mirror.go',
  desk: 'services/dispat/internal/mining/bonded_desk.go',
  deploymentTest: 'tests/integration/bonded_rounds_test.go',
};
const contracts = {
  marketplace: 'contracts/sonic/src/DispatMarketplace.sol',
  jury: 'contracts/sonic/src/DispatJury.sol',
  stake: 'contracts/sonic/src/DispatStake.sol',
  escrow: 'contracts/sonic/src/DispatEscrow.sol',
  settlement: 'contracts/sonic/src/DispatBondedSettlement.sol',
  deploy: 'contracts/sonic/script/DeployBondedMarket.s.sol',
};
const pages = ['README', 'bonded-jobs', 'clients', 'miners', 'jurors', 'risks', 'parameters'];

function goConstant(source, name) {
  const match = source.match(new RegExp(`\\b${name}\\s*=\\s*([^\\n/]+)`));
  assert.ok(match, `Go constant ${name} exists`);
  return match[1].trim();
}

function goJobTiming(source, name) {
  const values = source.match(/^func legacyJobTiming\(\) JobTiming \{\n\s*return JobTiming\{([\s\S]*?)\n\t\}\n\}/m);
  assert.ok(values, 'legacyJobTiming returns a JobTiming literal');
  const matches = [...values[1].matchAll(new RegExp(`(?:^|,)\\s*${name}:\\s*([^,\\n]+)(?=,)`, 'g'))];
  assert.equal(matches.length, 1, `legacyJobTiming sets ${name} once`);
  return matches[0][1].trim();
}

function solidityConstant(source, name) {
  const match = source.match(new RegExp(`constant ${name}\\s*=\\s*([^;]+);`));
  assert.ok(match, `Solidity constant ${name} exists`);
  return match[1].trim();
}

// A Solidity duration of whole days, hours and minutes, in seconds: "7 days + 2 * (1 hours + 1 hours)".
function solidityDuration(expression) {
  const units = {days: 86400, hours: 3600, minutes: 60};
  const arithmetic = expression.replace(/(\d+) (days|hours|minutes)\b/g, (_, count, unit) => String(count * units[unit]));
  assert.match(arithmetic, /^[\d+*() ]+$/, `${expression} is a sum of durations`);
  return Function(`return ${arithmetic};`)();
}

// A page's text with its line breaks as spaces, for sentences the wrapping may split.
const flat = (text) => text.replace(/\s+/g, ' ');

// Wei as the pages write S: 35750000000000000000n is 35.75.
function formatS(wei) {
  const unit = 10n ** 18n;
  const fraction = (wei % unit).toString().padStart(18, '0').replace(/0+$/, '');
  return fraction ? `${wei / unit}.${fraction}` : `${wei / unit}`;
}

// Go durations as the configuration spells them: time.Hour is 1h, 72 * time.Hour is 72h.
function goDuration(value) {
  const match = value.match(/^(?:(\d+) \* )?time\.(Hour|Minute)$/);
  assert.ok(match, `duration ${value} is whole hours or minutes`);
  return `${match[1] ?? 1}${match[2] === 'Hour' ? 'h' : 'm'}`;
}

test('every bonded page shows the one status admonition, and it matches the release switch', async () => {
  const [bonded, status] = await Promise.all([read(goSources.bonded), docs('marketplace/_status.mdx')]);
  const released = goConstant(bonded, 'isBondedModeReleased');
  assert.match(released, /^(true|false)$/);
  const shown = status.replace(/\{\/\*[\s\S]*?\*\/\}/g, '');
  const title = released === 'true' ? 'Experimental in this release candidate' : 'Not enabled in this release candidate';
  assert.ok(shown.includes(`:::warning ${title}`), `_status.mdx shows "${title}" while isBondedModeReleased is ${released}`);
  assert.equal(shown.match(/:::warning/g).length, 1, 'exactly one admonition is shown');
  for (const page of [...pages.map((name) => `marketplace/${name}.md`), 'configuration/mining.md']) {
    const text = await docs(page);
    assert.match(text, /^import BondedStatus from '\.{1,2}\/(marketplace\/)?_status\.mdx';$/m, `${page} imports the status`);
    assert.ok(text.includes('<BondedStatus />'), `${page} shows the status`);
  }
});

test('the bonded configuration keys and their defaults match the Go client', async () => {
  const [bonded, chain, timing, models, reference, guide, parameters] = await Promise.all([
    read(goSources.bonded), read(goSources.chain), read(goSources.timing), read(goSources.models),
    docs('configuration/mining.md'), docs('marketplace/clients.md'), docs('marketplace/parameters.md'),
  ]);
  const block = models.match(/type BondedConfig struct \{([\s\S]*?)\n\}/);
  assert.ok(block, 'BondedConfig exists');
  const keys = [...block[1].matchAll(/json:"(\w+),omitempty"/g)].map((match) => match[1]);
  assert.deepEqual(keys.sort(), ['allowShallowPool', 'challengeProbability', 'challengeWindow', 'stakeMultiple']);
  for (const key of keys) {
    assert.ok(reference.includes(`\`decentralized.bonded.${key}\``), `the configuration reference lists bonded.${key}`);
    assert.ok(guide.includes(`\`bonded.${key}\``), `the client guide lists bonded.${key}`);
  }
  for (const key of ['openMarket', 'juror', 'allowShallowJuryPool']) {
    assert.match(models, new RegExp(`json:"${key},omitempty"`), `${key} is a configuration key`);
  }
  assert.ok(reference.includes('`decentralized.openMarket`') && reference.includes('`miner.juror`')
    && reference.includes('`miner.economics.allowShallowJuryPool`'));

  const minimum = goConstant(bonded, 'minimumStakeMultiple');
  const maximum = goConstant(bonded, 'maximumStakeMultiple');
  const multiple = goConstant(bonded, 'defaultStakeMultiple');
  const window = goDuration(goJobTiming(timing, 'DefaultChallengeWindow'));
  const shortest = goDuration(goJobTiming(timing, 'MinimumChallengeWindow'));
  const longest = goDuration(goJobTiming(timing, 'MaximumChallengeWindow'));
  const probability = goConstant(bonded, 'defaultChallengeProbability');
  for (const text of [reference, guide]) {
    assert.ok(text.includes(`bonded.stakeMultiple\` | \`${multiple}\` | ${minimum} to ${maximum} |`), 'stake multiple');
    assert.ok(text.includes(`bonded.challengeWindow\` | \`${window}\` | \`${shortest}\` to \`${longest}\` |`), 'challenge window');
    assert.ok(text.includes(`\`max(${probability}, 2/(1+stakeMultiple))\``), 'challenge probability default');
  }
  assert.match(bonded, /floor := 1\.2 \/ float64\(1\+b\.StakeMultiple\)/, 'the sampling floor is 1.2/(1+k)');
  assert.match(bonded, /max\(defaultChallengeProbability, 2\/float64\(1\+b\.StakeMultiple\)\)/, 'the default is max(0.2, 2/(1+k))');
  assert.ok(guide.includes('above `1.2/(1+stakeMultiple)`, at most 1'));
  assert.equal(goDuration(goJobTiming(timing, 'DefaultDisclosureWindow')), '15m');
  assert.ok(parameters.includes('| Disclosure window | 15 minutes |'));
  const tickets = goConstant(chain, 'minimumPoolTickets');
  const override = goConstant(chain, 'hardPoolTickets');
  assert.ok(parameters.includes(`| Pool size | ${tickets} dependable tickets outside the job's parties | ${override} with the override |`));
  assert.ok(guide.includes(`at least ${tickets} dependable tickets`) && guide.includes(`to ${override} dependable tickets`));
  assert.equal(goConstant(chain, 'maximumWalletShare'), '10');
  assert.ok(parameters.includes('| Largest wallet | At most 1/10 of the dependable tickets |'));
  assert.equal(goConstant(chain, 'positionedShareDenominator'), '4');
  assert.ok(parameters.includes('| Other bond | At most 1/4 of the dependable tickets |'));
  assert.equal(goDuration(goJobTiming(timing, 'DependableBondAge')), '72h');
  assert.ok(parameters.includes('| Dependable bond | Bonded 3 days before'));
  assert.equal(goConstant(chain, 'turnoutNumerator') + '/' + goConstant(chain, 'turnoutDenominator'), '9/10');
});

test('the contract constants the pages cite match the Solidity sources', async () => {
  const [marketplace, jury, stake, escrow, parameters] = await Promise.all([
    read(contracts.marketplace), read(contracts.jury), read(contracts.stake), read(contracts.escrow),
    docs('marketplace/parameters.md'),
  ]);
  const expected = [
    [marketplace, 'MINIMUM_STAKE_MULTIPLE', '3'],
    [marketplace, 'MAXIMUM_STAKE_MULTIPLE', '19'],
    [marketplace, 'MINIMUM_TRIO_STAKE_MULTIPLE', '5'],
    [marketplace, 'MINIMUM_CHALLENGE_SECONDS', '1 hours'],
    [marketplace, 'MAXIMUM_CHALLENGE_SECONDS', '3 days'],
    [marketplace, 'JUROR_FEE_BPS', '500'],
    [marketplace, 'MINIMUM_JUROR_FEE_WEI', '0.1 ether'],
    [marketplace, 'MINIMUM_BONDED_REWARD', '2 ether'],
    [marketplace, 'MINIMUM_BONDED_DISCLOSURE_SECONDS', '10 minutes'],
    [marketplace, 'MAXIMUM_BONDED_DISCLOSURE_SECONDS', '1 days'],
    [marketplace, 'MAXIMUM_LOCATION_BYTES', '16384'],
    [marketplace, 'MAXIMUM_TIMEOUT_SECONDS', '1 days'],
    [marketplace, 'MAXIMUM_LIFETIME_SECONDS', '7 days'],
    [marketplace, 'JURY_MARGIN_SECONDS', '1 hours'],
    [jury, 'JURY_SIZE', '5'],
    [jury, 'APPEAL_SIZE', '2 * JURY_SIZE + 1'],
    [jury, 'SEED_SECONDS', '1 days'],
    [jury, 'POOL_SEATS', '16'],
    [jury, 'DRAW_DELAY_BLOCKS', '5'],
    [jury, 'CLAIM_SECONDS', '1 hours'],
    [jury, 'REVEAL_SECONDS', '1 hours'],
    [jury, 'APPEAL_SECONDS', '1 days'],
    [jury, 'MAXIMUM_VOTING_SECONDS', '1 days + 1 hours'],
    [jury, 'JUROR_LOCK_MULTIPLE', '11'],
    [jury, 'ABSENCE_MULTIPLE', '3'],
    [jury, 'BLOCKHASH_HORIZON', '256'],
    [jury, 'NO_INPUTS', 'keccak256("dispat.jury.no-inputs")'],
    [stake, 'UNBONDING_SECONDS', '21 days'],
    [stake, 'JUROR_RELEASE_SECONDS', 'LONGEST_BONDED_SECONDS'],
    [stake, 'MINIMUM_JUROR_BOND', '1.1 ether'],
    [stake, 'BURN_ADDRESS', '0x000000000000000000000000000000000000dEaD'],
    [escrow, 'COMMISSION_BPS', '3500'],
  ];
  for (const [source, name, value] of expected) {
    assert.equal(solidityConstant(source, name), value, `${name} is still ${value}: update the bonded pages with it`);
  }
  for (const row of [
    '| Stake multiple | 9 | 3 to 19 |',
    '| Challenge window | 1 hour | 1 hour to 3 days |',
    '| Juror fee `f` | 5 % of the gross reward | At least 0.1 S |',
    '| Smallest bonded reward | 2 S per job |',
    '| Jury size | 5 seats |',
    '| Appeal size | 11 seats, one appeal per case |',
    '| Claim window | 1 hour |',
    '| Vote reveal window | 1 hour |',
    '| Appeal window | 1 day |',
    '| Seat lock | 11 `f` |',
    '| Seed deadline | 1 day from the round\'s opening |',
    '| Stake multiple with three miners | | At least 5 |',
    '| Juror bond reservation | 16 seat locks, 176 `f` or 8.8 times the reward, from full funding until the job ends |',
    '| Claim floor | 3 `f` (the absence charge) |',
    '`DispatStake.JURY_CODE_HASH`',
    '| Slash for absence or another wrong vote | 3 `f` |',
    '| Unbonding delay | 21 days | Longer than the longest bonded job, 15 days 6 hours;',
    '| Juror bond | | 0 or at least 1.1 S',
    '`keccak256("dispat.jury.no-inputs")`',
    '`0x000000000000000000000000000000000000dEaD`',
  ]) {
    assert.ok(parameters.includes(row), `parameters.md states ${row}`);
  }
});

test('the bonded pages are listed in the sidebar and carry no placeholders', async () => {
  const sidebars = await read('packages/docs/sidebars.ts');
  for (const page of ['cli/miner', 'cli/marketplace']) assert.ok(sidebars.includes(`id: "${page}"`), `the sidebar lists ${page}`);
  for (const page of pages) {
    assert.ok(sidebars.includes(`id: "marketplace/${page}"`), `the sidebar lists marketplace/${page}`);
    const text = await docs(`marketplace/${page}.md`);
    assert.doesNotMatch(text, /\bTODO\b|\bTBD\b|FIXME/, `marketplace/${page}.md has no placeholder`);
  }
});

test('the miner and marketplace reference pages list every command the CLI accepts', async () => {
  const [bonded, usage, options, minerPage, marketplacePage, ...guides] = await Promise.all([
    read('services/dispat/internal/cli/bonded.go'), read('services/dispat/internal/cli/usage.go'),
    read('services/dispat/internal/cli/options.go'), docs('cli/miner.md'), docs('cli/marketplace.md'),
    ...pages.map((name) => docs(`marketplace/${name}.md`)),
  ]);
  const word = (name) => goConstant(bonded, name).replace(/^"|"$/g, '');
  const stake = ['stakeDeposit', 'stakeRequest', 'stakeWithdraw', 'bondedStatus'].map(word);
  const juror = ['jurorBond', 'jurorUnbond', 'jurorRelease', 'bondedStatus'].map(word);
  const projectStake = ['stakeWithdraw', 'bondedStatus'].map(word);
  const steps = ['bondedStatus', 'caseNext', 'caseChallenge', 'caseEscalate', 'caseFinalize', 'caseExpire', 'caseDraw',
    'caseClaimSeat', 'caseSeat', 'caseVote', 'caseRule', 'caseAppeal', 'caseClose', 'caseResolve'].map(word);
  const jurorOnly = ['caseClaimSeat', 'caseVote'].map(word);
  for (const action of stake) assert.ok(minerPage.includes(`| \`stake ${action}`), `miner.md lists stake ${action}`);
  for (const action of juror) assert.ok(minerPage.includes(`| \`juror ${action}`), `miner.md lists juror ${action}`);
  for (const action of projectStake) {
    assert.ok(marketplacePage.includes(`| \`stake ${action}`), `marketplace.md lists stake ${action}`);
  }
  assert.match(bonded, /return projectStakeUsage, \(action == stakeWithdraw \|\| action == bondedStatus\) && rest <= 1/,
    'a project stake action is withdraw or status');
  assert.equal(word('bondedVerifyGroup'), 'verify-deployment');
  for (const page of [minerPage, marketplacePage]) assert.ok(page.includes('## Verify the deployment'), 'verify-deployment has a section');
  // The refusal counts the failed checks among all of them; the integration test fixes how many there are.
  assert.match(goConstant(bonded, 'deploymentFailedFormat'), /fails %d of %d checks \(%s\): do not stake into it or post bonded jobs on it/);
  const checkCount = (await read(goSources.deploymentTest)).match(/fails \d+ of (\d+) checks/);
  assert.ok(checkCount, 'the integration test states how many deployment checks there are');
  for (const [name, text] of Object.entries({miner: minerPage, parameters: await docs('marketplace/parameters.md')})) {
    assert.ok(text.includes(`of ${checkCount[1]} checks`), `${name} states the ${checkCount[1]} deployment checks`);
  }
  for (const action of steps) assert.ok(minerPage.includes(`| \`${action}`), `miner.md lists case ${action}`);
  for (const action of steps.filter((step) => !jurorOnly.includes(step))) {
    assert.ok(marketplacePage.includes(`\`${action}\``), `marketplace.md lists case ${action}`);
  }
  assert.ok(marketplacePage.includes(`except \`${jurorOnly[0]}\` and \`${jurorOnly[1]}\``));
  assert.match(bonded, /case caseClaimSeat:\n\t\treturn usage, rest == 1 && command == sonicMinerCommand/, 'claim-seat is a miner action');
  assert.match(options, /fs\.String\("reward", ""/, 'the --reward flag exists');

  // Every action word of the two commands, as their help states it, has a row or a section on its page.
  const argsOf = (name) => {
    const match = usage.match(new RegExp(`name: ${name}, args: "([^"]+)"`));
    assert.ok(match, `${name} help states its actions`);
    return match[1].replace(/[[\]]/g, '').split('|').map((action) => action.trim());
  };
  for (const action of argsOf('cmdMiner')) assert.match(minerPage, new RegExp(`\`${action}[ \`]`), `miner.md covers ${action}`);
  for (const action of argsOf('cmdMarketplace')) {
    assert.match(marketplacePage, new RegExp(`\`(dispat marketplace )?${action}[ \`]`), `marketplace.md covers ${action}`);
  }

  // A command a guide spells out must be one the CLI accepts.
  const groups = {miner: {stake, juror, case: steps}, marketplace: {stake: projectStake, case: steps}};
  for (const text of guides) {
    for (const [, command, group, action] of text.matchAll(/dispat\s+(miner|marketplace)\s+(stake|juror|case|pool|duty|verify-deployment)(?:\s+([a-z-]+))?/g)) {
      if (group === 'pool' || group === 'duty' || group === 'verify-deployment') {
        assert.ok(group !== 'duty' || command === 'marketplace', `${command} ${group} exists`);
        continue;
      }
      assert.ok(groups[command][group], `dispat ${command} ${group} exists`);
      assert.ok(groups[command][group].includes(action), `dispat ${command} ${group} ${action} exists`);
      if (command === 'marketplace') assert.ok(!jurorOnly.includes(action), `dispat marketplace case ${action} exists`);
    }
  }
});

test('the R4 timing, pool gate and silent charge the pages state follow the contracts', async () => {
  const [jury, stake, settlement, deploy, bonded, chain, ...texts] = await Promise.all([
    read(contracts.jury), read(contracts.stake), read(contracts.settlement), read(contracts.deploy),
    read(goSources.bonded), read(goSources.chain),
    ...['bonded-jobs', 'parameters', 'risks', 'miners', 'jurors', 'clients'].map((name) => docs(`marketplace/${name}.md`)),
  ]);
  const [jobs, parameters, risks, miners, jurors, clients] = texts;

  // The longest bonded job, which the unbonding delay and the juror bond release must outlast.
  const longest = solidityDuration(solidityConstant(stake, 'LONGEST_BONDED_SECONDS'));
  const days = Math.floor(longest / 86400);
  const hours = (longest % 86400) / 3600;
  assert.deepEqual([days, hours], [15, 6], 'the longest bonded job is still 15 d 6 h: update the pages with it');
  assert.ok(solidityDuration(solidityConstant(stake, 'UNBONDING_SECONDS')) > longest);
  for (const text of [jobs, jurors, risks]) assert.ok(text.includes(`${days} days and ${hours} hours`), 'the longest job is stated');
  assert.ok(parameters.includes(`${days} days ${hours} hours`));
  assert.ok(miners.includes(`at most ${days}\ndays and ${hours} hours`) || miners.includes(`at most ${days} days and ${hours} hours`));

  // Seeds reschedule without limit and lapse after a day; no page may still count tries.
  assert.match(jury, /emit SeedRescheduled\(jobId, c\.round, r\.drawBlock, \+\+r\.reschedules\)/, 'a lapsed seed block reschedules');
  assert.match(jury, /if \(block\.timestamp >= r\.seedDeadline\) return lapse\(jobId, c, r\);/, 'a round with no seed lapses');
  for (const event of ['SeedRescheduled', 'SeedLapsed', 'CaseFinal']) assert.match(jury, new RegExp(`event ${event}\\(`));
  for (const event of ['JurorBondReleasing', 'JurorBondReleased']) assert.match(stake, new RegExp(`event ${event}\\(`));
  assert.match(settlement, /event JobSilenced\(/);
  assert.ok(jobs.includes('`SeedRescheduled`') && risks.includes('`SeedRescheduled`') && risks.includes('EIP-2935'));
  for (const [name, text] of Object.entries({jobs, parameters, risks, jurors})) {
    assert.doesNotMatch(text, /three (seed|tries)|3 seed blocks|MAXIMUM_DRAWS/, `${name} no longer limits seed draws`);
  }
  // The appeal window runs from the first round's reveals, not from the ruling.
  assert.match(jury, /c\.appealEnd = rounds\[jobId\]\[0\]\.revealEnd \+ APPEAL_SECONDS;/);
  assert.ok(jobs.includes("| Appeal window | End of the first round's reveals | 1 day |"));

  // The reservation: a funded job reserves POOL_SEATS seat locks against bond nobody is releasing, the client
  // measures the same capacity before it posts, and the pages state its size in fees and as a multiple of the reward.
  const [reservation, exposure, reexecution, mirror, desk] = await Promise.all([
    read(goSources.reservation), read(goSources.exposure), read(goSources.reexecution), read(goSources.mirror), read(goSources.desk),
  ]);
  const seats = Number(solidityConstant(jury, 'POOL_SEATS'));
  const lockMultiple = Number(solidityConstant(jury, 'JUROR_LOCK_MULTIPLE'));
  const absence = Number(solidityConstant(jury, 'ABSENCE_MULTIPLE'));
  assert.equal(Number(goConstant(reservation, 'poolReservationSeats')), seats, 'the client reserves the contract\'s seats');
  assert.equal(Number(goConstant(reservation, 'reservationLockMultiple')), lockMultiple, 'the client\'s seat lock is the contract\'s');
  assert.match(jury, /uint256 need = POOL_SEATS \* JUROR_LOCK_MULTIPLE \* fee;/, 'a job reserves POOL_SEATS seat locks');
  assert.match(jury, /if \(frozen < total \|\| stake\.totalBonded\(\) < total\) revert ShallowPool\(\);/,
    'admit counts frozen bond and bond nobody is releasing');
  assert.match(stake, /totalBonded \+ totalReleasing - reserved/, 'a release never takes the pool below the reservations');
  // The reservation in juror fees, and as a multiple of the reward at the 5 % fee (the 0.1 S fee floor aside).
  const fees = seats * lockMultiple;
  const reservedFeeBps = Number(solidityConstant(await read(contracts.marketplace), 'JUROR_FEE_BPS'));
  const multiple = String(fees * reservedFeeBps / 10000);
  assert.match(goConstant(reservation, 'poolCapacityFormat'), new RegExp(`ShallowPool.*${fees} juror fees.*${multiple.replace('.', '\\.')} times the rewards`));
  for (const [name, text] of Object.entries({jobs, clients, risks})) {
    assert.ok(flat(text).includes('`ShallowPool`') && flat(text).includes(`${seats} seat locks`), `${name} states the reservation`);
  }
  assert.ok(flat(jobs).includes(`${fees} juror fees or ${multiple} times the reward`) && flat(risks).includes(`divided by ${multiple}`),
    `the pages state the reservation as ${fees} fees, ${multiple} times the reward`);
  assert.ok(parameters.includes(`| Juror bond reservation | ${seats} seat locks, ${fees} \`f\` or ${multiple} times the reward,`));
  assert.match(goConstant(desk, 'releaseReservedFormat'), /a release never takes the pool below their reservations/);
  assert.ok(flat(jurors).includes('a release never takes the pool below their reservations; it goes once one of them ends'));

  // The claim floor is the absence charge: the contract, the client's slack warning and the pages agree.
  assert.match(jury, /lock \/ JUROR_LOCK_MULTIPLE \* ABSENCE_MULTIPLE/, 'a claim locks at least the absence charge');
  assert.equal(Number(goConstant(chain, 'seatClaimFloorFeeCount')), absence, 'the client\'s claim floor is the absence charge');
  const words = {3: 'three'};
  assert.ok(words[absence], `the pages write the claim floor ${absence} as a word`);
  assert.ok(parameters.includes(`| Claim floor | ${absence} \`f\` (the absence charge) |`));
  for (const [name, text] of Object.entries({jobs, jurors, risks})) {
    assert.ok(flat(text).includes(`less than ${words[absence]} fees`) || flat(text).includes(`at least ${words[absence]} fees`),
      `${name} states the ${absence}-fee claim floor`);
  }
  for (const [name, text] of Object.entries({jury, jobs, parameters, risks, jurors})) {
    assert.doesNotMatch(text, /SEAT_FLOOR_DIVISOR|1\/8 of the seat lock|1\.375/, `${name} no longer has the 1/8 floor`);
  }

  // A neutral escalation charges one fee per seat the first round seated.
  assert.match(settlement, /fee \* c\.jury\.seatedCount\(jobId, 0\)/);
  assert.ok(flat(jobs).includes('each seat the first round seated') && flat(parameters).includes('`f` per seat the first round seated'));

  // The miner's exposure rule, its re-executions and its source mirror, as the pages state their defaults.
  const exposureMultiple = goConstant(exposure, 'defaultClientExposureMultiple');
  assert.equal(goConstant(exposure, 'clientExposureWindow'), '40 * 24 * time.Hour');
  assert.match(goConstant(exposure, 'clientExposureFormat'), /within 40 days/);
  for (const [name, text] of Object.entries({miners, risks})) {
    assert.ok(flat(text).includes(`\`economics.clientExposureMultiple\`, ${exposureMultiple} by default`)
      || flat(text).includes(`\`miner.economics.clientExposureMultiple\`, ${exposureMultiple} by default`), `${name} states the exposure default`);
    assert.ok(flat(text).includes('40 days'), `${name} states the exposure window`);
  }
  assert.ok(parameters.includes(`at most the dependable bond divided by ${exposureMultiple} |`));
  assert.equal(goConstant(reexecution, 'defaultJuryReexecutions'), '1');
  assert.ok(parameters.includes('| Juror re-executions at once | 1 |') && flat(jurors).includes('one by default'));
  const mirrors = goConstant(mirror, 'maximumSourceMirrors');
  assert.match(mirror, /\bsourceMirrorRefPrefix\s*=\s*"refs\/dispat\/sources\/"/);
  assert.equal(goConstant(mirror, 'sourceLocationPrefix'), '"dispat-source:"');
  assert.ok(flat(miners).includes('`refs/dispat/sources/<jobId>`') && flat(miners).includes('`dispat-source:<url>`'));
  const spelled = {8: 'eight'};
  for (const [name, text] of Object.entries({miners, jurors})) {
    assert.ok(flat(text).includes(`at most ${spelled[mirrors]}`), `${name} states that a juror tries at most ${mirrors} mirrors`);
  }
  assert.ok(parameters.includes(`jurors try at most ${mirrors} announced mirrors`));

  // Three miners need a stake multiple of 5, in the contract and in configuration loading.
  assert.equal(goConstant(bonded, 'minimumTrioStakeMultiple'), '5');
  assert.match(goConstant(bonded, 'trioStakeMultipleError'), /at least 5/);

  // A client sets aside a challenge bond and an appeal bond, 16 fees, per job.
  assert.equal(Number(goConstant(bonded, 'jurySize')) + Number(goConstant(bonded, 'appealSize')), 16);
  assert.match(goConstant(bonded, 'bondedBudgetError'), /16 juror fees/);
  assert.ok(clients.includes('sixteen juror fees') && clients.includes('18 S for a 10 S job, 180 S for a 100 S job'));

  // The silent committer's charge: one fee and the disclosers' shares grossed up by the commission.
  assert.match(settlement, /uint256 charge = jurorFee\(spec\.reward\) \+ \(grossOf\(owed\) \+ silent - 1\) \/ silent;/);
  assert.match(settlement, /return owed \* FULL_BPS \/ NET_BPS;/);
  const net = BigInt(solidityConstant(settlement, 'NET_BPS'));
  const full = BigInt(solidityConstant(settlement, 'FULL_BPS'));
  const feeBps = BigInt(solidityConstant(settlement, 'JUROR_FEE_BPS'));
  assert.equal(solidityConstant(settlement, 'MINIMUM_JUROR_FEE_WEI'), '0.1 ether');
  for (const reward of [10n, 100n]) {
    const gross = reward * 10n ** 18n;
    const owed = (gross * net / full) * 5500n / full;
    const fee = gross * feeBps / full > 10n ** 17n ? gross * feeBps / full : 10n ** 17n;
    const commission = owed * full / net - owed;
    const charge = fee + owed + commission;
    assert.ok(jobs.includes(formatS(charge)) && jobs.includes(formatS(owed)) && jobs.includes(formatS(commission)),
      `bonded-jobs.md states the ${reward} S silent charge ${formatS(charge)} = ${formatS(owed)} + ${formatS(commission)} + ${formatS(fee)}`);
    if (reward === 100n) {
      for (const text of [miners, risks]) assert.ok(text.includes(`${formatS(charge)} S`), 'the 100 S silent charge');
    }
  }

  // The seat table, row by row, as DispatJury.settleJurors documents and settleSeat applies it.
  assert.match(jury, /if \(vote == NO_INPUTS\) \{\n\s+if \(strict != bytes32\(0\) && strict != c\.paid\) return slash/);
  assert.match(jury, /return slash\(jobId, juror, lock, vote == c\.paid \? lock : charge\);/);
  for (const [source, page] of [
    ['| NO_INPUTS | lock, no fee | 3 fees lost | lock, no fee |', '| `NO_INPUTS` | Lock back, no fee | Loses 3 fees | Lock back, no fee |'],
    ['| absent | 3 fees lost | 3 fees lost | 3 fees lost |', '| No vote revealed | Loses 3 fees | Loses 3 fees | Loses 3 fees |'],
    ['| another digest | 3 fees lost | 3 fees lost | lock + fee |', '| Another digest | Loses 3 fees | Loses 3 fees | Lock back and 1 fee |'],
    ['| the paid digest | (the verdict) | 11 fees lost | lock + fee |', '| The paid digest | | Loses the whole lock, 11 fees | Lock back and 1 fee |'],
  ]) {
    assert.ok(jury.includes(`/// ${source}`), `DispatJury's seat table still has ${source}`);
    assert.ok(jobs.includes(page), `bonded-jobs.md has ${page}`);
  }

  // Deployment: the library, then the jury, then the marketplace, and verify before staking.
  assert.ok(deploy.indexOf('new DispatJury()') < deploy.indexOf('new DispatMarketplace('), 'the script deploys the jury first');
  const order = ['The `DispatBondedSettlement` library.', '`DispatJury`.', '`DispatMarketplace(treasury, jury)`'].map((step) => parameters.indexOf(step));
  assert.ok(order.every((at) => at >= 0) && order[0] < order[1] && order[1] < order[2], 'parameters.md deploys library, jury, marketplace');
  assert.ok(parameters.includes('## Verify before you stake') && parameters.includes('dispat miner verify-deployment'));
});

test('the configuration reference no longer refuses openMarket while bonded mode is released', async () => {
  const [bonded, reference] = await Promise.all([read(goSources.bonded), docs('configuration/mining.md')]);
  if (goConstant(bonded, 'isBondedModeReleased') !== 'true') return;
  assert.doesNotMatch(reference, /`openMarket: true` is refused until|is not available in\s+this release/);
  assert.ok(reference.includes('`decentralized.openMarket`'));
});
