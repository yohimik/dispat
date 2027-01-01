import fs from 'node:fs/promises';
import path from 'node:path';
import {
  archiveName, campaigns, manifestName, maximumArchiveBytes, maximumManifestBytes,
  releaseTag, serviceTag, unpackArchive, validateManifest,
} from './records.mjs';

export const productionAPI = 'https://api.github.com/repos/yohimik/dispat';
const assetHosts = new Set(['release-assets.githubusercontent.com', 'objects.githubusercontent.com']);
const timeoutMs = 60_000;
const maxRedirects = 2;
const expectedAssets = [manifestName, ...campaigns.map(archiveName)];

export class MissingRelease extends Error {}

async function bytes(response, limit, label) {
  const size = Number(response.headers.get('content-length'));
  if (!response.body || size > limit) throw new Error(`${label}: missing body or size exceeds limit`);
  let length = 0;
  const chunks = [];
  for await (const chunk of response.body) {
    length += chunk.byteLength;
    if (length > limit) throw new Error(`${label}: size exceeds limit`);
    chunks.push(chunk);
  }
  return Buffer.concat(chunks, length);
}

export function releaseClient(base = productionAPI) {
  const root = new URL(base.endsWith('/') ? base : base + '/');
  const production = root.href === productionAPI + '/';
  if (!production && !(root.protocol === 'http:' && ['127.0.0.1', 'localhost', '[::1]'].includes(root.hostname))) {
    throw new Error('experiment release fixture API must use local loopback');
  }

  async function request(relative, accept, redirects = false) {
    const original = new URL(relative, root);
    let url = original;
    const signal = AbortSignal.timeout(timeoutMs);
    for (let attempt = 0; attempt <= maxRedirects; attempt += 1) {
      const headers = {Accept: accept};
      if (production && url.origin === root.origin && process.env.GITHUB_TOKEN) {
        headers.Authorization = `Bearer ${process.env.GITHUB_TOKEN}`;
      }
      const response = await fetch(url, {headers, redirect: 'manual', signal});
      if (![301, 302, 303, 307, 308].includes(response.status)) return response;
      const location = response.headers.get('location');
      await response.body?.cancel();
      if (!redirects || !location) throw new Error('unexpected redirect from the release API');
      const target = new URL(location, url);
      const githubAsset = production && target.protocol === 'https:' && assetHosts.has(target.hostname);
      const localAsset = !production && target.origin === original.origin;
      if (target.username || target.password || target.port && production || !githubAsset && !localAsset) {
        throw new Error('unexpected release asset host');
      }
      url = target;
    }
    throw new Error('too many release asset redirects');
  }

  async function releaseMetadata(tag) {
    const response = await request(`releases/tags/${encodeURIComponent(tag)}`, 'application/vnd.github+json');
    if (response.status === 404) throw new MissingRelease(`missing published GitHub release ${tag}`);
    if (!response.ok) throw new Error(`release lookup returned HTTP ${response.status}`);
    const value = JSON.parse((await bytes(response, maximumManifestBytes, 'release metadata')).toString('utf8'));
    if (value.tag_name !== tag || value.draft !== false || !Array.isArray(value.assets)) {
      throw new Error('release metadata does not name the exact published tag and assets');
    }
    return value;
  }

  async function assets(version) {
    const value = await releaseMetadata(releaseTag(version));
    const result = new Map();
    for (const asset of value.assets) {
      const limit = asset?.name === manifestName ? maximumManifestBytes : maximumArchiveBytes;
      if (!expectedAssets.includes(asset?.name) || result.has(asset.name) || asset.state !== 'uploaded' ||
          !Number.isSafeInteger(asset.id) || asset.id < 1 || !Number.isSafeInteger(asset.size) ||
          asset.size < 1 || asset.size > limit) {
        throw new Error('release metadata contains an unexpected, repeated or incomplete asset');
      }
      result.set(asset.name, asset);
    }
    return result;
  }

  async function download(asset) {
    const response = await request(`releases/assets/${asset.id}`, 'application/octet-stream', true);
    if (!response.ok) throw new Error(`${asset.name}: download returned HTTP ${response.status}`);
    const data = await bytes(response, asset.size, asset.name);
    if (data.length !== asset.size) throw new Error(`${asset.name}: download size differs from release metadata`);
    return data;
  }

  return {assets, download, releaseMetadata};
}

export async function publishedServiceDigest(client, version) {
  const tag = serviceTag(version);
  const assetName = 'dispat-linux-amd64';
  const release = await client.releaseMetadata(tag);
  const matches = release.assets.filter((asset) => asset?.name === assetName);
  const [asset] = matches;
  if (matches.length !== 1 || asset.state !== 'uploaded' || !Number.isSafeInteger(asset.size) || asset.size < 1 ||
      typeof asset.digest !== 'string' || !/^sha256:[0-9a-f]{64}$/.test(asset.digest)) {
    throw new Error(`${tag} must have one uploaded ${assetName} asset with a SHA-256 digest`);
  }
  return asset.digest.slice('sha256:'.length);
}

export async function fetchRelease(client, version, alpineVersion) {
  const assets = await client.assets(version);
  for (const name of expectedAssets) {
    if (!assets.has(name)) throw new Error(`missing release asset ${name}`);
  }
  const manifestBytes = await client.download(assets.get(manifestName));
  const manifest = validateManifest(JSON.parse(manifestBytes), version, alpineVersion);
  const archives = new Map();
  for (const campaign of campaigns) {
    const asset = assets.get(archiveName(campaign));
    const data = await client.download(asset);
    const records = unpackArchive(campaign, manifest.campaigns[campaign], data);
    archives.set(campaign, {data, records});
  }
  return {manifest, manifestBytes, archives};
}

export async function compareRelease(client, version, directory, requiredKde) {
  const localManifest = await fs.readFile(path.join(directory, manifestName));
  const manifest = validateManifest(JSON.parse(localManifest), version);
  if (requiredKde !== undefined && manifest.kde?.sha256 !== requiredKde.sha256) {
    throw new Error('sealed KDE experiment record differs from the checked-in record');
  }
  const local = new Map([[manifestName, localManifest]]);
  for (const campaign of campaigns) {
    const record = manifest.campaigns[campaign];
    const data = await fs.readFile(path.join(directory, record.archive));
    unpackArchive(campaign, record, data);
    local.set(record.archive, data);
  }
  const assets = await client.assets(version);
  for (const [name, asset] of assets) {
    const remote = await client.download(asset);
    if (!remote.equals(local.get(name))) throw new Error(`${name}: published bytes differ from the sealed bundle`);
  }
  return assets.size === expectedAssets.length;
}

export async function installRecords(bundle, destination) {
  const parent = path.dirname(destination);
  await fs.mkdir(parent, {recursive: true});
  const staging = await fs.mkdtemp(path.join(parent, '.experiment-records-'));
  const ready = path.join(staging, 'records');
  const previous = path.join(staging, 'previous');
  let moved = false;
  try {
    await fs.mkdir(ready);
    for (const campaign of campaigns) {
      for (const cell of bundle.archives.get(campaign).records) {
        const folder = path.join(ready, cell.name);
        await fs.mkdir(folder);
        await fs.writeFile(path.join(folder, 'verdict.json'), JSON.stringify(cell.verdict) + '\n');
        if (cell.observation !== null) {
          await fs.writeFile(path.join(folder, 'observations.jsonl'), JSON.stringify(cell.observation) + '\n');
        }
      }
    }
    try {
      await fs.rename(destination, previous);
      moved = true;
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
    try {
      await fs.rename(ready, destination);
    } catch (error) {
      if (moved) {
        await fs.rename(previous, destination);
        moved = false;
      }
      throw error;
    }
    moved = false;
  } finally {
    if (!moved) await fs.rm(staging, {recursive: true, force: true});
  }
}
