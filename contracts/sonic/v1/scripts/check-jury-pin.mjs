// SPDX-License-Identifier: GPL-3.0-or-later
// Holds a build's DispatJury to the jury the vault pins. With via-IR, the jury's runtime code can depend on which
// files one compiler run holds, so a source the package's standard build compiles to other code than the pin can
// pass a narrower build and still be refused by DispatStake.setJury on deployment. Usage, from contracts/sonic:
//   node scripts/check-jury-pin.mjs [artifacts folder] [Deployment.go]
// The defaults are out and the bindings the Go client carries. Exits 1 when the artifact's runtime keccak256
// differs from DispatStake.JURY_CODE_HASH or from the jury hash generated into Deployment.go.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const DEFAULT_ARTIFACTS_FOLDER = 'out';
const DEFAULT_BINDINGS_PATH = '../../../services/dispat/internal/sonic/bindings/v1/Deployment.go';
const JURY_ARTIFACT_RELATIVE_PATH = 'DispatJury.sol/DispatJury.json';
const STAKE_SOURCE_PATH = 'src/DispatStake.sol';
const PIN_PATTERN = /JURY_CODE_HASH = (0x[0-9a-f]{64});/;
const GENERATED_PATTERN = /Contract:\s*"DispatJury",\s*Bytes:\s*(\d+),\s*MaskedHash:\s*"(0x[0-9a-f]{64})"/;
const HEX_PREFIX_PATTERN = /^0x/;
const TEXT_ENCODING_NAME = 'utf8';
const HEX_ENCODING_NAME = 'hex';
const FIRST_ARGUMENT_INDEX = 2;
const SECOND_ARGUMENT_INDEX = 3;
const FAILURE_EXIT_CODE = 1;
const KECCAK_RATE_BYTES = 136;
const LANE_BYTES = 8;
const DIGEST_LANE_COUNT = 4;
const STATE_LANE_COUNT = 25;
const ROW_LANE_COUNT = 5;
const LANE_BITS = 64;
const PADDING_FIRST_BYTE = 0x01;
const PADDING_LAST_BYTE = 0x80;
const LANE_MASK = (1n << 64n) - 1n;
const EMPTY_INPUT_KECCAK256 = '0xc5d2460186f7233c927e7db2dcc703c0e500b653ca82273b7bfad8045d85a470';
const ROUND_CONSTANTS = [
  0x0000000000000001n, 0x0000000000008082n, 0x800000000000808an, 0x8000000080008000n, 0x000000000000808bn,
  0x0000000080000001n, 0x8000000080008081n, 0x8000000000008009n, 0x000000000000008an, 0x0000000000000088n,
  0x0000000080008009n, 0x000000008000000an, 0x000000008000808bn, 0x800000000000008bn, 0x8000000000008089n,
  0x8000000000008003n, 0x8000000000008002n, 0x8000000000000080n, 0x000000000000800an, 0x800000008000000an,
  0x8000000080008081n, 0x8000000000008080n, 0x0000000080000001n, 0x8000000080008008n,
];
const ROTATION_BITS = [0, 1, 62, 28, 27, 36, 44, 6, 55, 20, 3, 10, 43, 25, 39, 41, 45, 15, 21, 8, 18, 2, 61, 56, 14];
const STALE_PIN_ERROR_MESSAGE = 'the jury of this build is not the pinned one';

function rotateLane(options) {
  const { lane, bits } = options;
  if (bits === 0) return lane;
  return ((lane << BigInt(bits)) | (lane >> BigInt(LANE_BITS - bits))) & LANE_MASK;
}

// Keccak-f[1600], the same permutation services/dispat/internal/sonic/bindings/generate.sh carries; the generated
// hash this script compares with comes from that copy, so the two must agree for a build to pass.
function permuteState(options) {
  const { state } = options;
  for (const roundConstant of ROUND_CONSTANTS) {
    const columns = [0, 1, 2, 3, 4].map((x) => state[x] ^ state[x + 5] ^ state[x + 10] ^ state[x + 15] ^ state[x + 20]);
    for (const [x] of columns.entries()) {
      const mix = columns[(x + 4) % ROW_LANE_COUNT] ^ rotateLane({ lane: columns[(x + 1) % ROW_LANE_COUNT], bits: 1 });
      for (const y of [0, 5, 10, 15, 20]) state[x + y] ^= mix;
    }
    const moved = new Array(STATE_LANE_COUNT);
    for (const x of [0, 1, 2, 3, 4]) {
      for (const y of [0, 1, 2, 3, 4]) {
        const target = y + ROW_LANE_COUNT * ((2 * x + 3 * y) % ROW_LANE_COUNT);
        const source = x + ROW_LANE_COUNT * y;
        moved[target] = rotateLane({ lane: state[source], bits: ROTATION_BITS[source] });
      }
    }
    for (const y of [0, 5, 10, 15, 20]) {
      for (const x of [0, 1, 2, 3, 4]) {
        const next = moved[((x + 1) % ROW_LANE_COUNT) + y];
        state[x + y] = moved[x + y] ^ (~next & LANE_MASK & moved[((x + 2) % ROW_LANE_COUNT) + y]);
      }
    }
    state[0] ^= roundConstant;
  }
}

function calculateKeccak256(options) {
  const { bytes } = options;
  const padded = Buffer.alloc((Math.floor(bytes.length / KECCAK_RATE_BYTES) + 1) * KECCAK_RATE_BYTES);
  bytes.copy(padded);
  padded[bytes.length] ^= PADDING_FIRST_BYTE;
  padded[padded.length - 1] ^= PADDING_LAST_BYTE;
  const state = new Array(STATE_LANE_COUNT).fill(0n);
  const blocks = Array.from({ length: padded.length / KECCAK_RATE_BYTES }, (_, index) => index * KECCAK_RATE_BYTES);
  const lanes = Array.from({ length: KECCAK_RATE_BYTES / LANE_BYTES }, (_, index) => index);
  for (const block of blocks) {
    for (const lane of lanes) {
      state[lane] ^= padded.readBigUInt64LE(block + lane * LANE_BYTES);
    }
    permuteState({ state });
  }
  const digest = Buffer.alloc(DIGEST_LANE_COUNT * LANE_BYTES);
  for (const lane of [0, 1, 2, 3]) digest.writeBigUInt64LE(state[lane], lane * LANE_BYTES);
  return `0x${digest.toString(HEX_ENCODING_NAME)}`;
}

function readJuryRuntime(options) {
  const { artifactsFolder } = options;
  const artifact = JSON.parse(readFileSync(join(artifactsFolder, JURY_ARTIFACT_RELATIVE_PATH), TEXT_ENCODING_NAME));
  const deployed = artifact.deployedBytecode;
  // The pin is the hash of the code as deployed: a jury with immutables or library links would need masking first.
  const immutableCount = Object.keys(deployed.immutableReferences ?? {}).length;
  const linkCount = Object.keys(deployed.linkReferences ?? {}).length;
  if (immutableCount !== 0 || linkCount !== 0) {
    throw new Error('DispatJury has immutables or library links, so its deployed code differs per deployment');
  }
  return Buffer.from(deployed.object.replace(HEX_PREFIX_PATTERN, ''), HEX_ENCODING_NAME);
}

function checkJuryPin(options) {
  const { artifactsFolder, bindingsPath } = options;
  if (calculateKeccak256({ bytes: Buffer.alloc(0) }) !== EMPTY_INPUT_KECCAK256) {
    throw new Error('keccak256 self-test failed');
  }
  const runtime = readJuryRuntime({ artifactsFolder });
  const built = calculateKeccak256({ bytes: runtime });
  const pin = PIN_PATTERN.exec(readFileSync(STAKE_SOURCE_PATH, TEXT_ENCODING_NAME))?.[1];
  const generated = GENERATED_PATTERN.exec(readFileSync(bindingsPath, TEXT_ENCODING_NAME));
  console.log(`built jury: ${built} (${runtime.length} bytes, ${artifactsFolder})`);
  console.log(`pinned (DispatStake.JURY_CODE_HASH): ${pin}`);
  console.log(`generated (Deployment.go): ${generated?.[2]} (${generated?.[1]} bytes)`);
  if (built === pin && pin === generated?.[2]) return;
  console.error(`${STALE_PIN_ERROR_MESSAGE}: build this package the standard way (pnpm run build), pin its jury's`);
  console.error('hash in DispatStake.JURY_CODE_HASH and regenerate the bindings; if builds of other file sets');
  console.error('disagree, the source makes the jury depend on its compilation unit (see DispatJury.claimSeat)');
  process.exitCode = FAILURE_EXIT_CODE;
}

checkJuryPin({
  artifactsFolder: process.argv[FIRST_ARGUMENT_INDEX] ?? DEFAULT_ARTIFACTS_FOLDER,
  bindingsPath: process.argv[SECOND_ARGUMENT_INDEX] ?? DEFAULT_BINDINGS_PATH,
});
