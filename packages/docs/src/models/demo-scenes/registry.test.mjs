import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import {fileURLToPath} from 'node:url';

// The registry imports JSON fixtures and scene chunks, which only the site's
// bundler resolves, so these checks read its source rather than import it.
const here = path.dirname(fileURLToPath(import.meta.url));
const site = path.resolve(here, '../../..');
const registry = fs.readFileSync(path.join(here, 'scenes.ts'), 'utf8');
const ids = [...registry.matchAll(/^ {4}id: '([a-z-]+)',$/gm)].map((match) => match[1]);

function readPages(directory) {
  return fs.readdirSync(directory, {withFileTypes: true}).flatMap((entry) => {
    const entryPath = path.join(directory, entry.name);
    if (entry.isDirectory()) return readPages(entryPath);
    return /\.mdx?$/.test(entry.name) ? [entryPath] : [];
  });
}

test('every registered scene id is unique', () => {
  assert.ok(ids.length > 0, 'no scene ids found in scenes.ts');
  assert.deepEqual(ids, [...new Set(ids)]);
});

test('every documentation embed names a registered scene, and each scene is embedded at most once', () => {
  const embeds = readPages(path.join(site, 'docs')).flatMap((page) =>
    [...fs.readFileSync(page, 'utf8').matchAll(/<DemoScene name="([^"]+)" \/>/g)].map((match) => ({
      page: path.relative(site, page),
      name: match[1],
    })));
  assert.ok(embeds.length > 0, 'no DemoScene embeds found under docs/');
  for (const {page, name} of embeds) assert.ok(ids.includes(name), `${page} embeds unknown scene "${name}"`);
  const names = embeds.map(({name}) => name);
  assert.deepEqual(names.filter((name, index) => names.indexOf(name) !== index), []);
});

// The component is imported by the pages that use it rather than registered
// with MDXComponents, so pages without an embed never load the registry.
const DEMO_SCENE_IMPORT = "import {DemoScene} from '@site/src/components/DemoScene';";

test('a page imports DemoScene exactly when it embeds a scene', () => {
  for (const page of readPages(path.join(site, 'docs'))) {
    const source = fs.readFileSync(page, 'utf8');
    const isEmbedding = /<DemoScene name="[^"]+" \/>/.test(source);
    const isImporting = source.split('\n').includes(DEMO_SCENE_IMPORT);
    assert.equal(isImporting, isEmbedding, `${path.relative(site, page)}: import and embed disagree`);
  }
});

test('DemoScene is not registered as a global MDX component', () => {
  const components = fs.readFileSync(path.join(site, 'src/theme/MDXComponents.tsx'), 'utf8');
  assert.doesNotMatch(components, /DemoScene/);
});
