import fs from 'node:fs/promises';
import path from 'node:path';

type Campaign = 'release' | 'modes' | 'builds';

export interface ExperimentRelease {
  version: string;
  alpineVersion: string;
  imageId: string;
  measuredIn: Record<Campaign, string>;
}

function readIdentity(value: unknown): ExperimentRelease {
  const {version, campaigns: records} = value as {
    version: string;
    campaigns: Record<Campaign, {alpineVersion: string; imageId: string; measuredIn: string}>;
  };
  return {
    version,
    alpineVersion: records.release.alpineVersion,
    imageId: records.release.imageId,
    measuredIn: {
      release: records.release.measuredIn,
      modes: records.modes.measuredIn,
      builds: records.builds.measuredIn,
    },
  };
}

export async function experimentReleases(siteDir: string, archiveVersion: string): Promise<Record<string, ExperimentRelease>> {
  const byVersion: Record<string, ExperimentRelease> = {};
  const archived = path.join(siteDir, 'static', 'test-reports', 'experiment-releases');
  try {
    for (const file of (await fs.readdir(archived)).filter((file) => file.endsWith('.json')).sort()) {
      byVersion[file.slice(0, -5)] = readIdentity(JSON.parse(await fs.readFile(path.join(archived, file), 'utf8')));
    }
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== 'ENOENT') throw error;
  }

  let source: string;
  try {
    source = await fs.readFile(path.join(siteDir, 'data', 'experiments-release.json'), 'utf8');
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== 'ENOENT') throw error;
    return byVersion;
  }
  const identity = readIdentity(JSON.parse(source));
  byVersion.current = identity;
  if (archiveVersion) {
    // The existing test-report export preserves this directory with the rest of the snapshot.
    await fs.mkdir(archived, {recursive: true});
    await fs.writeFile(path.join(archived, `${archiveVersion}.json`), source);
    byVersion[archiveVersion] = identity;
  }
  return byVersion;
}
