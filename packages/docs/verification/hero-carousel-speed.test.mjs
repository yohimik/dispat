// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import assert from 'node:assert/strict';
import {existsSync, readFileSync} from 'node:fs';
import {registerHooks} from 'node:module';
import {test} from 'node:test';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import ts from 'typescript';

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
const {HeroCarouselProvider} = await import(new URL('HeroCarouselProvider.tsx', COMPONENT_DIRECTORY));
hooks.deregister();

test('the first slide shows measured planning and release times with their conditions', () => {
  const markup = renderToStaticMarkup(createElement(
    HeroCarouselProvider, {slideCount: HERO_SLIDE_COUNT}, createElement(HeroCarousel),
  ));
  const openingSlide = markup.match(
    /<div[^>]*role="group" aria-roledescription="slide" aria-label="1 of 4">([\s\S]*?)<a [^>]*href="([^"]*)"[^>]*>/,
  );

  assert.ok(openingSlide, 'the opening slide is visible in the server markup and has a link');
  const [, body, link] = openingSlide;
  assert.match(body, /<h2[^>]*>Plan and release in seconds<\/h2>/);
  assert.match(body, /In one run per tool on the 41-package fixture, <code>dispat status<\/code> took 0\.007 s, Changesets 0\.063 s, and Lerna 0\.80 s \(over 10× as long as dispat\)/);
  assert.match(body, /Plan commands differ\. Nx’s command also runs builds/);
  assert.match(body, /Releasing the same 41 packages took 5\.23 s with dispat, 20\.26 s with Nx and 28\.52 s with Lerna, one run each/);
  assert.equal(link, '/next/comparison/#planning-and-release-time');
});
