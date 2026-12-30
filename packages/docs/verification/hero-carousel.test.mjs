// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import assert from 'node:assert/strict';
import {existsSync, readFileSync} from 'node:fs';
import {registerHooks} from 'node:module';
import {test} from 'node:test';
import {runInNewContext} from 'node:vm';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import ts from 'typescript';

import {INITIAL_CAROUSEL_STATE, isRotationActive, reduceCarousel} from '../src/components/DispatTheorem/carousel.ts';
import {EARLY_CAROUSEL_SCRIPT, takeEarlyCarouselActions} from '../src/components/DispatTheorem/earlyControls.ts';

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

const OPENING_INDEX = 0;
const LINE_INDEX = 1;
const TOKEN_INDEX = 2;
const FORMULA_INDEX = 4;
const SLIDE_URLS = [
  '/next/comparison/#planning-and-release-time',
  '/next/internals/experiments#release-workflow-and-retry-lines',
  '/next/internals/experiments#release-review-input-tokens',
  '/reference/releasing/recovery',
  'https://github.com/yohimik/dispat/blob/main/specs/ccme-spec/MATH.md#23-expected-completion-time-objective',
];
const SLIDE_TITLES = [
  'Plan and release in seconds',
  'A one-line release workflow',
  'Fewer input tokens for an AI review',
  'Resume an interrupted release',
  'Minimum expected modeled finish time',
];
const READY_STATE = reduceCarousel({
  state: INITIAL_CAROUSEL_STATE,
  action: {type: 'hydrate', hasFocus: false, isHovered: false, isMotionReduced: false},
});
const SLIDE_GROUP_PATTERN = /<div[^>]*role="group" aria-roledescription="slide"[^>]*>/g;

function renderCarousel(options) {
  const {state} = options;
  return renderToStaticMarkup(createElement(HeroCarouselContext.Provider, {value: {state}}, createElement(HeroCarousel)));
}

test('previous, next and position controls can wrap or jump to each slide', () => {
  const last = reduceCarousel({state: READY_STATE, action: {type: 'previous', count: HERO_SLIDE_COUNT}});
  assert.equal(last.index, FORMULA_INDEX);
  assert.equal(last.announcedIndex, FORMULA_INDEX);
  const first = reduceCarousel({state: last, action: {type: 'next', count: HERO_SLIDE_COUNT}});
  assert.equal(first.index, OPENING_INDEX);
  assert.equal(first.announcedIndex, OPENING_INDEX);
  const tokens = reduceCarousel({state: first, action: {type: 'select', index: TOKEN_INDEX}});
  assert.equal(tokens.index, TOKEN_INDEX);
  assert.equal(tokens.announcedIndex, TOKEN_INDEX);
  assert.equal(reduceCarousel({state: tokens, action: {type: 'select', index: TOKEN_INDEX}}), tokens);
});

test('auto rotation waits for hydration and stops when paused, hovered, focused or motion is reduced', () => {
  const advance = {type: 'advance', count: HERO_SLIDE_COUNT};
  assert.equal(reduceCarousel({state: INITIAL_CAROUSEL_STATE, action: advance}), INITIAL_CAROUSEL_STATE);
  assert.equal(isRotationActive({state: READY_STATE}), true);
  const stops = [
    {type: 'togglePause'},
    {type: 'hover', matches: true},
    {type: 'focus', matches: true},
    {type: 'motion', matches: true},
  ];

  for (const action of stops) {
    const stopped = reduceCarousel({state: READY_STATE, action});
    assert.equal(isRotationActive({state: stopped}), false, action.type);
    assert.equal(reduceCarousel({state: stopped, action: advance}), stopped, action.type);
    const manual = reduceCarousel({state: stopped, action: {type: 'next', count: HERO_SLIDE_COUNT}});
    assert.equal(manual.index, LINE_INDEX, action.type);
    const resumed = reduceCarousel({state: stopped, action: {...action, matches: false}});
    assert.equal(isRotationActive({state: resumed}), true, action.type);
  }

  const manual = reduceCarousel({state: READY_STATE, action: {type: 'select', index: FORMULA_INDEX}});
  const automatic = reduceCarousel({state: manual, action: advance});
  assert.equal(automatic.index, OPENING_INDEX);
  assert.equal(automatic.announcedIndex, null);
  assert.match(renderCarousel({state: automatic}), /role="status"><\/span>/);
});

test('hydration starts rotation only after existing focus, hover and reduced motion are considered', () => {
  const unrelatedMotionChange = reduceCarousel({state: INITIAL_CAROUSEL_STATE, action: {type: 'motion', matches: false}});
  assert.equal(isRotationActive({state: unrelatedMotionChange}), false);

  const blockers = [
    {hasFocus: true, isHovered: false, isMotionReduced: false},
    {hasFocus: false, isHovered: true, isMotionReduced: false},
    {hasFocus: true, isHovered: true, isMotionReduced: true},
  ];
  for (const snapshot of blockers) {
    const hydrated = reduceCarousel({state: INITIAL_CAROUSEL_STATE, action: {type: 'hydrate', ...snapshot}});
    assert.equal(hydrated.isReady, true);
    assert.equal(isRotationActive({state: hydrated}), false);
    const advance = {type: 'advance', count: HERO_SLIDE_COUNT};
    assert.equal(reduceCarousel({state: hydrated, action: advance}), hydrated);
    const motionEnabled = reduceCarousel({state: hydrated, action: {type: 'motion', matches: false}});
    const mouseLeft = reduceCarousel({state: motionEnabled, action: {type: 'hover', matches: false}});
    assert.equal(isRotationActive({state: mouseLeft}), !snapshot.hasFocus);
    const focusLeft = reduceCarousel({state: mouseLeft, action: {type: 'focus', matches: false}});
    assert.equal(isRotationActive({state: focusLeft}), true);
    assert.equal(reduceCarousel({state: focusLeft, action: advance}).index, LINE_INDEX);
  }
});

test('the server shows the entire release recovery slide with its controls in the markup', () => {
  const markup = renderToStaticMarkup(createElement(
    HeroCarouselProvider, {slideCount: HERO_SLIDE_COUNT}, createElement(HeroCarousel),
  ));
  assert.match(markup, /<section[^>]*aria-label="dispat features and scheduling" aria-roledescription="carousel"/);
  assert.match(markup, /aria-label="1 of 5">/);
  assert.match(markup, /If a send stops halfway, finish it without hitting the same people twice/);
  assert.match(markup, /dispat skips versions with a release record/);
  assert.match(markup, /dispat tags a release after its publish succeeds/);
  assert.match(markup, /adopts it only after verifying the artifact/);
  assert.match(markup, /href="\/reference\/releasing\/recovery"[^>]*>Read about recovery and retries/);
  assert.match(markup, /role="group" aria-label="Carousel controls">/);
  assert.match(markup, /aria-label="Automatic rotation is off with reduced motion" disabled="">Auto off<\/button>/);
  assert.match(markup, /role="status"><\/span>/);
});

test('server controls paint with the matching motion preference and hide when scripting is off', () => {
  const markup = renderCarousel({state: INITIAL_CAROUSEL_STATE});
  const stylesheet = readFileSync(new URL('styles.module.css', COMPONENT_DIRECTORY), 'utf8');
  assert.match(markup, /<button[^>]*class="rotation rotationEnabled"[^>]*data-carousel-action="togglePause"><span aria-hidden="true">Ⅱ<\/span>Pause<\/button>/);
  assert.match(markup, /<button[^>]*class="rotation rotationReduced"[^>]*disabled="">Auto off<\/button>/);
  assert.match(markup, /<button[^>]*data-carousel-action="previous"/);
  assert.match(markup, /<button[^>]*data-carousel-action="next"/);
  assert.match(markup, /<button[^>]*data-carousel-action="0"/);
  assert.match(stylesheet, /@media \(scripting: none\)\s*{\s*\.controls\s*{ visibility: hidden; }/);
  assert.match(stylesheet, /\.controls \.rotation\.rotationReduced \{ display: none; }/);
  assert.match(stylesheet, /@media \(prefers-reduced-motion: reduce\)\s*{\s*\.controls \.rotation\.rotationEnabled \{ display: none; }\s*\.controls \.rotation\.rotationReduced \{ display: inline-flex; }/);
  assert.ok(markup.indexOf('<script>') < markup.indexOf('aria-label="Carousel controls"'));
});

test('early carousel presses are transferred into the first ready state in order and only once', () => {
  const region = {contains: (button) => button.belongsHere};
  let capture;
  const document = {
    currentScript: {parentElement: region},
    addEventListener(type, listener, isCapture) {
      assert.equal(type, 'click');
      assert.equal(isCapture, true);
      capture = listener;
    },
    removeEventListener(type, listener, isCapture) {
      assert.equal(type, 'click');
      assert.equal(isCapture, true);
      assert.equal(listener, capture);
      capture = undefined;
    },
  };
  runInNewContext(EARLY_CAROUSEL_SCRIPT, {document});

  function press(action, belongsHere = true, disabled = false) {
    let wasStopped = false;
    capture({
      target: {closest: () => ({belongsHere, disabled, dataset: {carouselAction: action}})},
      stopPropagation: () => { wasStopped = true; },
    });
    assert.equal(wasStopped, belongsHere && !disabled, action);
  }

  press('previous');
  press('next');
  press('4');
  press('next');
  press('next');
  press('togglePause');
  press('4', false);
  press('togglePause', true, true);

  const earlyActions = Array.from(takeEarlyCarouselActions(region, HERO_SLIDE_COUNT));
  assert.deepEqual(earlyActions, [
    {type: 'previous', count: HERO_SLIDE_COUNT},
    {type: 'next', count: HERO_SLIDE_COUNT},
    {type: 'select', index: FORMULA_INDEX},
    {type: 'next', count: HERO_SLIDE_COUNT},
    {type: 'next', count: HERO_SLIDE_COUNT},
    {type: 'togglePause'},
  ]);
  const ready = reduceCarousel({
    state: INITIAL_CAROUSEL_STATE,
    action: {type: 'hydrate', hasFocus: true, isHovered: false, isMotionReduced: false, earlyActions},
  });
  assert.equal(ready.isReady, true);
  assert.equal(ready.index, LINE_INDEX);
  assert.equal(ready.announcedIndex, LINE_INDEX);
  assert.equal(ready.isPaused, true);
  assert.equal(ready.hasFocus, true);
  assert.equal(capture, undefined);
  assert.deepEqual(takeEarlyCarouselActions(region, HERO_SLIDE_COUNT), []);
});

test('all slides have real content, reachable links when active, and only manual announcements', () => {
  assert.equal(HERO_SLIDE_COUNT, SLIDE_TITLES.length);
  for (const [index, title] of SLIDE_TITLES.entries()) {
    const state = {...READY_STATE, index, announcedIndex: index};
    const markup = renderCarousel({state});
    const groups = markup.match(SLIDE_GROUP_PATTERN);
    assert.equal(groups?.length, HERO_SLIDE_COUNT);
    for (const [position, group] of groups.entries()) {
      assert.ok(group.includes(`aria-label="${position + 1} of 5"`));
      assert.equal(group.includes('aria-hidden="true" inert=""'), position !== index);
    }
    const openingTag = groups[index];
    const slideStart = markup.indexOf(openingTag) + openingTag.length;
    const slideEnd = groups[index + 1] ? markup.indexOf(groups[index + 1]) : markup.indexOf('role="group" aria-label="Carousel controls"');
    const slide = markup.slice(slideStart, slideEnd);
    assert.ok(slide.includes(`>${title}</h2>`));
    assert.ok(slide.includes(`href="${SLIDE_URLS[index]}"`));
    assert.ok(markup.includes(`role="status">${index + 1} of 5: ${title}</span>`));
    assert.ok(markup.includes(`aria-label="Slide ${index + 1}: ${title}"`));
    assert.equal((markup.match(/aria-current="true"/g) ?? []).length, 1);
    assert.match(markup, /<button[^>]*aria-label="Previous slide"/);
    assert.match(markup, /<button[^>]*aria-label="Next slide"/);
    assert.match(markup, /<button[^>]*><span aria-hidden="true">Ⅱ<\/span>Pause<\/button>/);
  }
  const paused = reduceCarousel({state: READY_STATE, action: {type: 'togglePause'}});
  assert.match(renderCarousel({state: paused}), /<button[^>]*><span aria-hidden="true">▶<\/span>Play<\/button>/);
});

test('line and token claims are conditional and the formula retains its MathML and original translation', () => {
  const markup = renderCarousel({state: READY_STATE});
  assert.match(markup, /<strong[^>]*>1 line<\/strong> of release workflow for dispat, retry included,\s+against 17 to 41 for five alternative examples in one release scenario/);
  assert.match(markup, /With project settings, 29 lines for dispat and 27 to 51 for the alternatives\. Lerna’s example is two lines\s+shorter\./);
  assert.match(markup, /Shared setup such as checkout and authentication is outside the count/);
  assert.match(markup, /<strong[^>]*>42–65%<\/strong> fewer input tokens for dispat than for five alternative workflow examples in one release-review scenario/);
  assert.match(markup, /139 tokens for dispat, 240 to 399 for the alternatives/);
  assert.match(markup, /<math[^>]*aria-label="T equals the minimum over strategies pi in capital Pi of the integral over the execution histories capital Omega sub pi of the completion time C sub pi of omega with respect to the probability measure P sub pi"/);
  assert.match(markup, /<annotation encoding="application\/x-tex">T=\\min_\{\\pi\\in\\Pi\}\\int_\{\\Omega_\\pi\}C_\\pi\(\\omega\)\\,\\mathrm\{d\}P_\\pi\(\\omega\)<\/annotation>/);
  assert.match(markup, /Choose the feasible execution strategy with the lowest expected completion time/);
  assert.match(markup, /leaves open whether dispat attains it/);
  assert.match(markup, /Graham.*identical slots with fixed task durations and zero overhead/);
  assert.match(markup, /Minimizing makespan for independent, nonpreemptive jobs on two identical machines is <a [^>]*>NP-hard<\/a>\./);
  assert.match(markup, /href="https:\/\/perso\.ens-lyon\.fr\/loris\.marchal\/scheduling\/ptas\.pdf#page=10"[^>]*aria-label="NP-hard \(Schuurman and Woeginger, section 0\.3\.1\)"/);
});
