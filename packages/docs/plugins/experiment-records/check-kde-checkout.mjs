import {fileURLToPath} from 'node:url';
import {readKdeRecord} from './kde.mjs';

const directory = fileURLToPath(new URL('../../../../tests/experiments/records/kde/', import.meta.url));
try {
  await readKdeRecord(directory);
} catch (error) {
  const message = error instanceof SyntaxError ? 'invalid JSON' : error.code ?? error.message;
  console.error(`KDE checkout validation failed: ${message}`);
  process.exitCode = 1;
}
