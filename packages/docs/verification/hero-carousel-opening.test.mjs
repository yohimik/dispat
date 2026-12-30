// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import assert from 'node:assert/strict';
import {existsSync, readFileSync} from 'node:fs';
import {createRequire, registerHooks} from 'node:module';
import {test} from 'node:test';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import ts from 'typescript';

import * as carousel from '../src/components/DispatTheorem/carousel.ts';
import * as earlyControls from '../src/components/DispatTheorem/earlyControls.ts';

const COMPONENT_DIRECTORY = new URL('../src/components/DispatTheorem/', import.meta.url);
const TYPESCRIPT_EXTENSIONS = ['.ts', '.tsx'];
const INLINE_MODULE_PREFIX = 'data:text/javascript,';
const REACT_URL = import.meta.resolve('react');
const LINK_MODULE = INLINE_MODULE_PREFIX + encodeURIComponent(
  `import {createElement} from ${JSON.stringify(REACT_URL)};
   export default function Link({to, ...props}) { return createElement('a', {href: to, ...props}); }`,
);
const CSS_MODULE = INLINE_MODULE_PREFIX + encodeURIComponent('export default new Proxy({}, {get: (_, name) => name});');

// Render the actual component with React. Only CSS imports and Docusaurus's
// routing wrapper stand in for the site build, which checks the real links.
const hooks = registerHooks({
  resolve(specifier, context, next) {
    if (!context.parentURL?.startsWith(COMPONENT_DIRECTORY.href)) return next(specifier, context);
    if (specifier === '@docusaurus/Link') return {url: LINK_MODULE, shortCircuit: true};
    if (specifier.endsWith('.module.css')) return {url: CSS_MODULE, shortCircuit: true};
    if (!specifier.startsWith('.')) return next(specifier, context);
    const target = TYPESCRIPT_EXTENSIONS
      .map((extension) => new URL(specifier + extension, context.parentURL))
      .find((url) => existsSync(url));
    if (target) return next(target.href, context);
    return next(specifier, context);
  },
  load(url, context, next) {
    if (!url.startsWith(COMPONENT_DIRECTORY.href) || !url.endsWith('.tsx')) return next(url, context);
    const source = ts.transpileModule(readFileSync(new URL(url), 'utf8'), {
      fileName: url,
      compilerOptions: {module: ts.ModuleKind.ESNext, jsx: ts.JsxEmit.ReactJSX},
    }).outputText;
    return {format: 'module', source, shortCircuit: true};
  },
});

const {HeroCarousel, HERO_SLIDE_COUNT} = await import(new URL('HeroCarousel.tsx', COMPONENT_DIRECTORY));
const {HeroCarouselContext, HeroCarouselProvider} = await import(new URL('HeroCarouselProvider.tsx', COMPONENT_DIRECTORY));
hooks.deregister();

// Use the parsers shipped with the site's bundler and search plugin.
const requireCore = createRequire(import.meta.resolve('@docusaurus/core/package.json'));
const {parse} = createRequire(requireCore.resolve('@docusaurus/bundler'))('postcss');
const {load} = createRequire(import.meta.resolve('@easyops-cn/docusaurus-search-local'))('cheerio');
const STYLESHEET_URL = new URL('styles.module.css', COMPONENT_DIRECTORY);
const READY_ACTION = {
  type: 'hydrate',
  hasFocus: false,
  isHovered: false,
  isMotionReduced: false,
};
const ADVANCE_ACTION = {type: 'advance', count: HERO_SLIDE_COUNT};
const OPENING_INDEX = 0;
const SECOND_INDEX = 1;

function revealSelectors() {
  const stylesheet = parse(readFileSync(STYLESHEET_URL, 'utf8'));
  const selectors = [];
  stylesheet.walkDecls(/^animation(-name)?$/, (declaration) => {
    if (declaration.value.split(/[\s,]+/).includes('reveal')) selectors.push(...declaration.parent.selectors);
  });
  assert.ok(selectors.length, 'the carousel has a reveal animation');
  return selectors.join(', ');
}

function renderState(options) {
  const {state} = options;
  return load(renderToStaticMarkup(createElement(
    HeroCarouselContext.Provider, {value: {state}}, createElement(HeroCarousel),
  )));
}

test('hydration leaves the painted slide visible until the index changes', () => {
  const server = load(renderToStaticMarkup(createElement(
    HeroCarouselProvider, {slideCount: HERO_SLIDE_COUNT}, createElement(HeroCarousel),
  )));
  const opening = carousel.reduceCarousel({state: carousel.INITIAL_CAROUSEL_STATE, action: READY_ACTION});
  const advanced = carousel.reduceCarousel({state: opening, action: ADVANCE_ACTION});
  const hydrated = renderState({state: opening});
  const changed = renderState({state: advanced});
  const reveal = revealSelectors();

  assert.equal(server('.slides').attr('data-ready'), 'false');
  assert.equal(server(reveal).length, 0, 'server paint must not fade in');
  assert.equal(hydrated('.slides').attr('data-ready'), 'true');
  assert.equal(hydrated(reveal).length, 0, 'hydration must not restart the reveal on the painted slide');
  assert.equal(changed(reveal).length, 1);
  assert.equal(changed(reveal).get(0), changed('.slide').get(SECOND_INDEX));
  for (const page of [server, hydrated, changed]) {
    const deck = page('.slides');
    assert.equal(page('[data-slide-changed]').length, 1);
    assert.equal(deck.attr('data-slide-changed'), String(page === changed));
    assert.equal(deck.children('.slide').length, HERO_SLIDE_COUNT);
  }
  assert.equal(opening.index, carousel.INITIAL_CAROUSEL_STATE.index);
  assert.equal(opening.hasChangedSlide, false);
  assert.equal(advanced.hasChangedSlide, true);
});

test('pre-hydration input reveals a different slide only when the final index changes', () => {
  const next = {type: 'next', count: HERO_SLIDE_COUNT};
  const moved = carousel.reduceCarousel({
    state: carousel.INITIAL_CAROUSEL_STATE,
    action: {...READY_ACTION, earlyActions: [next]},
  });
  assert.equal(moved.index, SECOND_INDEX);
  assert.equal(moved.hasChangedSlide, true);
  const returned = carousel.reduceCarousel({
    state: carousel.INITIAL_CAROUSEL_STATE,
    action: {...READY_ACTION, earlyActions: [next, {type: 'previous', count: HERO_SLIDE_COUNT}]},
  });
  assert.equal(returned.index, OPENING_INDEX);
  assert.equal(returned.hasChangedSlide, false);
});

test('initial rotation credits paint time but leaves at least two seconds after hydration', () => {
  assert.equal(carousel.rotationDelay({firstPaint: 120, now: 3120}), 5000);
  assert.equal(carousel.rotationDelay({firstPaint: 120, now: 6119}), 2001);
  assert.equal(carousel.rotationDelay({firstPaint: 120, now: 6121}), 2000);
  assert.equal(carousel.rotationDelay({firstPaint: 120, now: 9120}), 2000);
  assert.equal(carousel.rotationDelay({firstPaint: 120, now: 20000}), 2000);
  assert.equal(carousel.rotationDelay({firstPaint: undefined, now: 20000}), 8000);
});

test('a client-side mount cannot reuse the previous page paint', () => {
  assert.equal(earlyControls.hasEarlyCarouselControls({region: null}), false);
  assert.equal(earlyControls.hasEarlyCarouselControls({region: {}}), false);
  assert.equal(earlyControls.hasEarlyCarouselControls({region: {takeEarlyCarouselControls: () => []}}), true);
});

test('a hidden document cannot advance at hydration or while rotating', () => {
  const hiddenAtHydration = carousel.reduceCarousel({
    state: carousel.INITIAL_CAROUSEL_STATE,
    action: {...READY_ACTION, isHidden: true},
  });
  assert.equal(carousel.isRotationActive({state: hiddenAtHydration}), false);
  assert.equal(carousel.reduceCarousel({state: hiddenAtHydration, action: ADVANCE_ACTION}), hiddenAtHydration);
  const visible = carousel.reduceCarousel({state: hiddenAtHydration, action: {type: 'visibility', matches: false}});
  assert.equal(carousel.isRotationActive({state: visible}), true);
  const hidden = carousel.reduceCarousel({state: visible, action: {type: 'visibility', matches: true}});
  assert.equal(carousel.reduceCarousel({state: hidden, action: ADVANCE_ACTION}), hidden);
});
