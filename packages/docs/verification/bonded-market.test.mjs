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
  models: 'pkg/models/mining.go',
};
const contracts = {
  marketplace: 'contracts/sonic/src/DispatMarketplace.sol',
  jury: 'contracts/sonic/src/DispatJury.sol',
  stake: 'contracts/sonic/src/DispatStake.sol',
  escrow: 'contracts/sonic/src/DispatEscrow.sol',
};
const pages = ['README', 'bonded-jobs', 'clients', 'miners', 'jurors', 'risks', 'parameters'];

function goConstant(source, name) {
  const match = source.match(new RegExp(`\\b${name}\\s*=\\s*([^\\n/]+)`));
  assert.ok(match, `Go constant ${name} exists`);
  return match[1].trim();
}

function solidityConstant(source, name) {
  const match = source.match(new RegExp(`constant ${name}\\s*=\\s*([^;]+);`));
  assert.ok(match, `Solidity constant ${name} exists`);
  return match[1].trim();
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
  const [bonded, chain, models, reference, guide, parameters] = await Promise.all([
    read(goSources.bonded), read(goSources.chain), read(goSources.models),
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
  const window = goDuration(goConstant(bonded, 'defaultChallengeWindow'));
  const shortest = goDuration(goConstant(bonded, 'minimumChallengeWindow'));
  const longest = goDuration(goConstant(bonded, 'maximumChallengeWindow'));
  const probability = goConstant(bonded, 'defaultChallengeProbability');
  for (const text of [reference, guide]) {
    assert.ok(text.includes(`bonded.stakeMultiple\` | \`${multiple}\` | ${minimum} to ${maximum} |`), 'stake multiple');
    assert.ok(text.includes(`bonded.challengeWindow\` | \`${window}\` | \`${shortest}\` to \`${longest}\` |`), 'challenge window');
    assert.ok(text.includes(`\`max(${probability}, 2/(1+stakeMultiple))\``), 'challenge probability default');
  }
  assert.match(bonded, /floor := 1\.2 \/ float64\(1\+b\.StakeMultiple\)/, 'the sampling floor is 1.2/(1+k)');
  assert.match(bonded, /max\(defaultChallengeProbability, 2\/float64\(1\+b\.StakeMultiple\)\)/, 'the default is max(0.2, 2/(1+k))');
  assert.ok(guide.includes('above `1.2/(1+stakeMultiple)`, at most 1'));
  assert.equal(goDuration(goConstant(bonded, 'bondedDisclosureWindow')), '15m');
  assert.ok(parameters.includes('| Disclosure window | 15 minutes |'));
  const tickets = goConstant(chain, 'minimumPoolTickets');
  const override = goConstant(chain, 'hardPoolTickets');
  assert.ok(parameters.includes(`| Pool size | ${tickets} dependable tickets outside the job's parties | ${override} with the override |`));
  assert.ok(guide.includes(`at least ${tickets} dependable tickets`) && guide.includes(`to ${override} dependable tickets`));
  assert.equal(goConstant(chain, 'maximumWalletShare'), '10');
  assert.ok(parameters.includes('| Largest wallet | At most 1/10 of the dependable tickets |'));
  assert.equal(goConstant(chain, 'positionedShareDenominator'), '4');
  assert.ok(parameters.includes('| Other bond | At most 1/4 of the dependable tickets |'));
  assert.equal(goDuration(goConstant(chain, 'dependableBondAge')), '72h');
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
    [jury, 'MAXIMUM_DRAWS', '3'],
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
    '| Slash for absence or another wrong vote | 3 `f` |',
    '| Unbonding delay | 21 days |',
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
  const juror = ['jurorBond', 'jurorUnbond', 'bondedStatus'].map(word);
  const steps = ['bondedStatus', 'caseNext', 'caseChallenge', 'caseEscalate', 'caseFinalize', 'caseExpire', 'caseDraw',
    'caseClaimSeat', 'caseSeat', 'caseVote', 'caseRule', 'caseAppeal', 'caseClose', 'caseResolve'].map(word);
  const jurorOnly = ['caseClaimSeat', 'caseVote'].map(word);
  for (const action of stake) assert.ok(minerPage.includes(`| \`stake ${action}`), `miner.md lists stake ${action}`);
  for (const action of juror) assert.ok(minerPage.includes(`| \`juror ${action}`), `miner.md lists juror ${action}`);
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
  const groups = {stake, juror, case: steps};
  for (const text of guides) {
    for (const [, command, group, action] of text.matchAll(/dispat\s+(miner|marketplace)\s+(stake|juror|case|pool|duty)(?:\s+([a-z-]+))?/g)) {
      if (group === 'pool' || group === 'duty') {
        assert.ok(group === 'pool' || command === 'marketplace', `${command} ${group} exists`);
        continue;
      }
      assert.ok(command === 'miner' || group === 'case', `dispat ${command} ${group} exists`);
      assert.ok(groups[group].includes(action), `dispat ${command} ${group} ${action} exists`);
      if (command === 'marketplace') assert.ok(!jurorOnly.includes(action), `dispat marketplace case ${action} exists`);
    }
  }
});
