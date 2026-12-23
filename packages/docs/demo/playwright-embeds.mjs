#!/usr/bin/env node
// Checks every <DemoScene> embed on the unreleased documentation pages. The
// page list comes from the pages themselves, so a new embed is covered without
// a new case here.
import fs from 'node:fs';
import {createRequire} from 'node:module';
import path from 'node:path';
import {fileURLToPath} from 'node:url';

const runtime = process.env.PLAYWRIGHT_RUNTIME;
if (!runtime) throw new Error('PLAYWRIGHT_RUNTIME must name a directory containing the playwright package');
const require = createRequire(path.join(runtime, 'package.json'));
const {chromium} = require('playwright');

const base = process.argv[2] ?? 'http://127.0.0.1:3000/';
const output = path.resolve(process.argv[3] ?? 'output/playwright/embeds');
const only = process.argv[4];
const site = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const docs = path.join(site, 'docs');
// Only lazy chunks carry Remotion Player itself; this prop name is read inside it.
const PLAYER_MARKER = 'numberOfSharedAudioTags';
// A phrase from the scene registry's text, which only an embedding page loads.
const REGISTRY_MARKER = 'Seven package cards from web';
const PRELOAD_MARGIN_PIXELS = 600;
const VIEWPORT_HEIGHT_PIXELS = 900;
const PLAYBACK_SAMPLE_MILLISECONDS = 1500;
const READY_TIMEOUT_MILLISECONDS = 20000;
// Most scenes fade in; a few seconds in, the screenshot shows the diagram.
const SCREENSHOT_SETTLE_MILLISECONDS = 4000;
const SIZES = [
  {width: 1280, themes: ['dark', 'light'], full: true, shots: true},
  {width: 390, themes: ['dark', 'light'], full: false, shots: true},
  {width: 320, themes: ['dark'], full: false, shots: false},
];

function readPages(directory) {
  return fs.readdirSync(directory, {withFileTypes: true}).flatMap((entry) => {
    const entryPath = path.join(directory, entry.name);
    if (entry.isDirectory()) return readPages(entryPath);
    return /\.mdx?$/.test(entry.name) ? [entryPath] : [];
  });
}

function routeOf(file) {
  const relative = path.relative(docs, file).replace(/\.mdx?$/, '').split(path.sep).join('/');
  return `/next/${relative.replace(/(^|\/)README$/, '')}/`.replace(/\/+$/, '/');
}

const pages = readPages(docs).map((file) => ({
  route: routeOf(file),
  names: [...fs.readFileSync(file, 'utf8').matchAll(/<DemoScene name="([^"]+)" \/>/g)].map((match) => match[1]),
})).filter((page) => page.names.length && (!only || page.names.includes(only)));
if (!pages.length) throw new Error('no DemoScene embeds found');

const failures = [];
function check(condition, message) {
  if (!condition) failures.push(message);
}

async function openPage(options) {
  const {browser, route, width, theme, reducedMotion = 'no-preference', intercept} = options;
  const context = await browser.newContext({viewport: {width, height: VIEWPORT_HEIGHT_PIXELS}, colorScheme: theme, reducedMotion});
  await context.addInitScript((value) => localStorage.setItem('theme', value), theme);
  const page = await context.newPage();
  if (intercept) await page.route('**/assets/js/**', intercept);
  const errors = [];
  const scripts = [];
  page.on('console', (message) => { if (message.type() === 'error') errors.push(message.text()); });
  page.on('pageerror', (error) => errors.push(error.message));
  page.on('response', async (response) => {
    if (response.request().resourceType() !== 'script') return;
    const body = await response.text().catch(() => '');
    scripts.push({url: response.url(), isPlayer: body.includes(PLAYER_MARKER), isRegistry: body.includes(REGISTRY_MARKER)});
  });
  await page.goto(new URL(route, base).href, {waitUntil: 'networkidle'});
  return {context, page, errors, scripts};
}

const sceneHtml = (figure) => figure.locator('[data-demo-scene-root]').evaluate((node) => node.innerHTML);
const wait = (page, milliseconds) => page.waitForTimeout(milliseconds);

async function waitReady(figure) {
  await figure.locator('[data-demo-scene-root]').waitFor({state: 'attached', timeout: READY_TIMEOUT_MILLISECONDS});
  return figure.getAttribute('data-demo-load-state');
}

async function checkLazyLoading(options) {
  const {page, scripts, label} = options;
  const tops = await page.locator('figure[data-demo-embed]').evaluateAll((figures) =>
    figures.map((figure) => figure.getBoundingClientRect().top + window.scrollY));
  const states = await page.locator('figure[data-demo-embed]').evaluateAll((figures) =>
    figures.map((figure) => figure.dataset.demoLoadState));
  const isAnyNear = tops.some((top) => top < VIEWPORT_HEIGHT_PIXELS + PRELOAD_MARGIN_PIXELS);
  if (isAnyNear) return;
  check(states.every((state) => state === 'idle'), `${label}: an embed loaded before it neared the viewport: ${states}`);
  check(!scripts.some((script) => script.isPlayer), `${label}: the player chunk loaded before any embed neared the viewport`);
}

async function checkEmbed(options) {
  const {page, scripts, name, label, full, shotPath} = options;
  const figure = page.locator(`figure[data-demo-embed="${name}"]`);
  check(await figure.count() === 1, `${label}: expected one figure for ${name}`);
  check(await figure.locator('details[data-demo-transcript] p').textContent().then((text) => text.length > 40),
    `${label}: transcript missing`);
  check(await page.locator('h1').count() === 1, `${label}: the page has more than one h1`);
  const boxBefore = await figure.locator('[data-demo-layout]').boundingBox();
  await figure.evaluate((node) => node.scrollIntoView({block: 'center'}));
  await waitReady(figure);
  check(await figure.getAttribute('data-demo-load-state') === 'ready', `${label}: ${name} did not become ready`);
  check(scripts.some((script) => script.isPlayer), `${label}: the player chunk was not requested after scrolling`);
  const boxAfter = await figure.locator('[data-demo-layout]').boundingBox();
  check(boxBefore && boxAfter && Math.abs(boxBefore.height - boxAfter.height) < 1,
    `${label}: the canvas changed height when the player loaded (${boxBefore?.height} -> ${boxAfter?.height})`);
  const width = page.viewportSize().width;
  const layout = await figure.locator('[data-demo-layout]').getAttribute('data-demo-layout');
  check(layout === (width < 720 ? 'portrait' : 'landscape') || width >= 720, `${label}: layout ${layout} at ${width}px`);
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  check(overflow <= 0, `${label}: horizontal overflow of ${overflow}px`);
  if (full) {
    const first = await sceneHtml(figure);
    await wait(page, PLAYBACK_SAMPLE_MILLISECONDS);
    check(first !== await sceneHtml(figure), `${label}: ${name} did not advance while visible`);
    await page.evaluate(() => window.scrollTo(0, 0));
    if (await figure.evaluate((node) => node.getBoundingClientRect().top < window.innerHeight)) {
      await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    }
    await wait(page, PLAYBACK_SAMPLE_MILLISECONDS / 3);
    const away = await sceneHtml(figure);
    await wait(page, PLAYBACK_SAMPLE_MILLISECONDS);
    check(away === await sceneHtml(figure), `${label}: ${name} kept playing while scrolled away`);
    await figure.evaluate((node) => node.scrollIntoView({block: 'center'}));
  }
  if (shotPath) {
    await figure.evaluate((node) => node.scrollIntoView({block: 'center'}));
    await wait(page, SCREENSHOT_SETTLE_MILLISECONDS);
    const box = await figure.boundingBox();
    await page.screenshot({path: shotPath, clip: box});
  }
}

async function checkReducedMotion(options) {
  const {browser, route, name} = options;
  const {context, page, errors} = await openPage({browser, route, width: 1280, theme: 'dark', reducedMotion: 'reduce'});
  const label = `${route} reduced motion`;
  const figure = page.locator(`figure[data-demo-embed="${name}"]`);
  await figure.evaluate((node) => node.scrollIntoView({block: 'center'}));
  await waitReady(figure);
  const still = await sceneHtml(figure);
  await wait(page, PLAYBACK_SAMPLE_MILLISECONDS);
  check(still === await sceneHtml(figure), `${label}: ${name} moved without an explicit play`);
  const play = figure.getByRole('button', {name: 'Play the animation', exact: true});
  check(await play.count() === 1, `${label}: no Play button`);
  await play.focus();
  await page.keyboard.press('Enter');
  await wait(page, PLAYBACK_SAMPLE_MILLISECONDS);
  check(still !== await sceneHtml(figure), `${label}: ${name} did not play after the keyboard play`);
  check(await figure.getByRole('button', {name: 'Pause the animation', exact: true}).count() === 1, `${label}: no Pause button while playing`);
  check(await figure.getByRole('button', {name: 'Replay the animation from the start'}).isEnabled(), `${label}: replay disabled`);
  check(!errors.length, `${label}: console errors ${errors.join(' | ')}`);
  await context.close();
}

async function checkFailure(options) {
  const {browser, route, name} = options;
  // Only the player chunk fails, from the first request on: an embed near the top of its page starts loading the
  // player while the page itself loads, before a block installed after navigation could catch it.
  let isBlocking = true;
  const blockPlayer = async (request) => {
    const response = await request.fetch();
    const body = await response.text();
    if (isBlocking && body.includes(PLAYER_MARKER)) return request.abort();
    return request.fulfill({response, body});
  };
  const {context, page} = await openPage({browser, route, width: 1280, theme: 'dark', intercept: blockPlayer});
  const label = `${route} failed chunk`;
  const figure = page.locator(`figure[data-demo-embed="${name}"]`);
  await figure.evaluate((node) => node.scrollIntoView({block: 'center'}));
  await figure.locator('[data-demo-load-status]').waitFor({timeout: READY_TIMEOUT_MILLISECONDS});
  check(await figure.getAttribute('data-demo-load-state') === 'failed', `${label}: state is not failed`);
  check(await figure.locator('details[data-demo-transcript]').count() === 1, `${label}: transcript gone after a failure`);
  isBlocking = false;
  await figure.getByRole('button', {name: 'Try again'}).click();
  await waitReady(figure);
  check(await figure.getAttribute('data-demo-load-state') === 'ready', `${label}: retry did not load the scene`);
  await context.close();
}

async function checkStaticHtml(options) {
  const {route, names} = options;
  const html = await fetch(new URL(route, base)).then((response) => response.text());
  for (const name of names) {
    check(html.includes(`data-demo-embed="${name}"`), `${route}: static HTML lacks the ${name} embed`);
  }
  check(html.includes('data-demo-transcript'), `${route}: static HTML lacks the transcript`);
}

fs.mkdirSync(output, {recursive: true});
const browser = await chromium.launch({headless: true});
try {
  for (const {route, names} of pages) {
    await checkStaticHtml({route, names});
    for (const size of SIZES) {
      for (const theme of size.themes) {
        const label = `${route} ${size.width}px ${theme}`;
        const {context, page, errors, scripts} = await openPage({browser, route, width: size.width, theme});
        await checkLazyLoading({page, scripts, label});
        for (const name of names) {
          const shotPath = size.shots ? path.join(output, `${name}-${size.width}-${theme}.png`) : undefined;
          await checkEmbed({page, scripts, name, label, full: size.full && theme === 'dark', shotPath});
        }
        if (size.full && theme === 'dark' && names.length > 1) {
          const mounted = await page.locator('[data-demo-scene-root]').count();
          check(mounted <= names.length, `${label}: ${mounted} players mounted for ${names.length} embeds`);
        }
        check(!errors.length, `${label}: console errors ${errors.join(' | ')}`);
        await context.close();
      }
    }
    await checkReducedMotion({browser, route, name: names[0]});
  }
  await checkFailure({browser, route: pages[0].route, name: pages[0].names[0]});
  // A page without an embed must not pay for the player at all.
  const plain = await openPage({browser, route: '/next/getting-started/', width: 1280, theme: 'dark'});
  await plain.page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await plain.page.waitForLoadState('networkidle');
  check(!plain.scripts.some((script) => script.isPlayer), '/next/getting-started/: a page without an embed loaded the player');
  check(!plain.scripts.some((script) => script.isRegistry), '/next/getting-started/: a page without an embed loaded the scene registry');
  await plain.context.close();
} finally {
  await browser.close();
}

if (failures.length) {
  console.error(failures.join('\n'));
  process.exit(1);
}
console.log(`embed checks passed for ${pages.reduce((count, page) => count + page.names.length, 0)} embeds on ${pages.length} pages; screenshots: ${output}`);
