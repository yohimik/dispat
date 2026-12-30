// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import Link from '@docusaurus/Link';
import {useContext, useId, type FC, type ReactNode} from 'react';

import {DispatTheorem} from './DispatTheorem';
import {EARLY_CAROUSEL_SCRIPT} from './earlyControls';
import {HeroCarouselContext} from './HeroCarouselProvider';
import styles from './styles.module.css';

export interface BaseHeroCarouselProps {
  className?: string;
}

export interface HeroCarouselProps extends BaseHeroCarouselProps {
  children?: never;
}

interface HeroSlide {
  id: string;
  section: string;
  title: string;
  body: ReactNode;
  link: string;
  linkText: string;
  marker?: string;
}

const SLIDE_NUMBER_OFFSET = 1;
const EMPTY_CLASS_NAME = '';
const EMPTY_ANNOUNCEMENT = '';
const MISSING_PROVIDER_ERROR = 'HeroCarousel requires HeroCarouselProvider';
const MODEL_URL = 'https://github.com/yohimik/dispat/blob/main/specs/ccme-spec/MATH.md#23-expected-completion-time-objective';
const TIMING_URL = '/next/comparison/#planning-and-release-time';
const RECOVERY_URL = '/reference/releasing/recovery';
const LINE_COUNT_URL = '/next/internals/experiments#release-workflow-and-retry-lines';
const TOKEN_COUNT_URL = '/next/internals/experiments#release-review-input-tokens';

const SLIDES: ReadonlyArray<HeroSlide> = [
  {
    id: 'speed',
    section: 'PLANNING AND RELEASE',
    title: 'Plan and release in seconds',
    body: (
      <>
        <p className={styles.lead}>
          <strong className={styles.stat}>88–99%</strong> less time to plan with dispat than with
          Changesets and Lerna on 41 packages, one run each.
        </p>
        <p className={styles.notation}>
          <code>dispat status</code> took 0.007 s, Changesets 0.063 s and Lerna 0.80 s.
          Plan commands differ. Nx’s command also runs builds.
        </p>
        <p className={styles.notation}>
          Releasing the same 41 packages took 5.23 s with dispat, 20.26 s with Nx and 28.52 s
          with Lerna, one run each.
        </p>
      </>
    ),
    link: TIMING_URL,
    linkText: 'Compare planning and release times',
  },
  {
    id: 'lines',
    section: 'RELEASE WORKFLOW',
    title: 'A one-line release workflow',
    body: (
      <>
        <p className={styles.lead}>
          <strong className={styles.stat}>1 line</strong> of release workflow for dispat, retry included,
          against 17 to 41 for five alternative examples in one release scenario.
        </p>
        <p className={styles.notation}>
          With project settings, 29 lines for dispat and 27 to 51 for the alternatives. Lerna’s example is two lines
          shorter.
        </p>
        <p className={styles.notation}>Shared setup such as checkout and authentication is outside the count.</p>
      </>
    ),
    link: LINE_COUNT_URL,
    linkText: 'Read the line counts and method',
  },
  {
    id: 'tokens',
    section: 'RELEASE REVIEW',
    title: 'Fewer input tokens for an AI review',
    body: (
      <>
        <p className={styles.lead}>
          <strong className={styles.stat}>42–65%</strong> fewer input tokens for dispat than for five
          alternative workflow examples in one release-review scenario.
        </p>
        <p className={styles.notation}>139 tokens for dispat, 240 to 399 for the alternatives.</p>
        <p className={styles.notation}>The count covers parallel checks and a retry after a confirmed failed upload.</p>
      </>
    ),
    link: TOKEN_COUNT_URL,
    linkText: 'Read the token counts and method',
  },
  {
    id: 'release',
    section: 'RELEASE RECOVERY',
    title: 'Resume an interrupted release',
    body: (
      <>
        <p className={styles.lead}>If a send stops halfway, finish it without hitting the same people twice.</p>
        <ul className={styles.facts}>
          <li>On retry, dispat skips versions with a release record.</li>
          <li>dispat tags a release after its publish succeeds.</li>
          <li>If the registry has the version but its tag is missing, dispat adopts it only after verifying the artifact.</li>
        </ul>
      </>
    ),
    link: RECOVERY_URL,
    linkText: 'Read about recovery and retries',
  },
  {
    id: 'math',
    section: 'THE DISPAT OBJECTIVE',
    marker: 'Math § 23',
    title: 'Minimum expected modeled finish time',
    body: <DispatTheorem />,
    link: MODEL_URL,
    linkText: 'Read the scheduling model',
  },
];

export const HERO_SLIDE_COUNT = SLIDES.length;

export const HeroCarousel: FC<HeroCarouselProps> = (props) => {
  const {className = EMPTY_CLASS_NAME} = props;
  const carousel = useContext(HeroCarouselContext);
  const id = useId();
  if (!carousel) throw new Error(MISSING_PROVIDER_ERROR);
  const {
    regionRef, state, dispatch, onPointerEnter, onPointerLeave, onFocus, onBlur, onSwipeStart, onSwipeEnd, onSwipeCancel,
  } = carousel;
  const slideDeckId = `${id}-slides`;
  const announcement = state.announcedIndex === null
    ? EMPTY_ANNOUNCEMENT
    : `${state.announcedIndex + SLIDE_NUMBER_OFFSET} of ${HERO_SLIDE_COUNT}: ${SLIDES[state.announcedIndex].title}`;

  const rotationLabel = state.isPaused ? 'Play' : 'Pause';

  return (
    <section
      ref={regionRef}
      className={`${styles.theorem} ${className}`}
      aria-label="dispat features and scheduling"
      aria-roledescription="carousel"
      onPointerEnter={onPointerEnter}
      onPointerLeave={onPointerLeave}
      onFocus={onFocus}
      onBlur={onBlur}
    >
      <div id={slideDeckId} className={styles.slides} data-ready={state.isReady}
        data-slide-changed={state.hasChangedSlide}
        onPointerDown={onSwipeStart} onPointerUp={onSwipeEnd} onPointerCancel={onSwipeCancel}>
        {SLIDES.map((slide, index) => {
          const selected = index === state.index;
          const slideId = `${id}-${slide.id}`;
          return (
            <div key={slide.id} id={slideId} className={styles.slide}
              role="group" aria-roledescription="slide"
              aria-label={`${index + SLIDE_NUMBER_OFFSET} of ${HERO_SLIDE_COUNT}`}
              aria-hidden={selected ? undefined : true} inert={!selected}>
              <div className={styles.header}>
                <span className={styles.sectionNumber}>{slide.section}</span>
                {slide.marker && <span>{slide.marker}</span>}
              </div>
              <div className={styles.statement}>
                <h2 className={styles.label}>{slide.title}</h2>
                {slide.body}
              </div>
              <Link className={styles.proof} to={slide.link}>{slide.linkText} <span aria-hidden="true">↗</span></Link>
            </div>
          );
        })}
      </div>
      <script dangerouslySetInnerHTML={{__html: EARLY_CAROUSEL_SCRIPT}} />
      <div className={styles.controls} role="group" aria-label="Carousel controls">
        <button type="button" className={`${styles.rotation} ${styles.rotationEnabled}`} aria-controls={slideDeckId}
          data-carousel-action="togglePause" onClick={() => dispatch({type: 'togglePause'})}>
          <span aria-hidden="true">{state.isPaused ? '▶' : 'Ⅱ'}</span>{rotationLabel}
        </button>
        <button type="button" className={`${styles.rotation} ${styles.rotationReduced}`} aria-controls={slideDeckId}
          aria-label="Automatic rotation is off with reduced motion" disabled>Auto off</button>
        <div className={styles.navigation}>
          <button type="button" className={styles.step} aria-label="Previous slide" aria-controls={slideDeckId} data-carousel-action="previous"
            onClick={() => dispatch({type: 'previous', count: HERO_SLIDE_COUNT})}>←</button>
          {SLIDES.map((slide, index) => (
            <button type="button" key={slide.id} className={styles.position}
              aria-label={`Slide ${index + SLIDE_NUMBER_OFFSET}: ${slide.title}`}
              aria-controls={`${id}-${slide.id}`}
              aria-current={index === state.index ? 'true' : undefined}
              data-carousel-action={index}
              onClick={() => dispatch({type: 'select', index})}>
              <span aria-hidden="true" />
            </button>
          ))}
          <button type="button" className={styles.step} aria-label="Next slide" aria-controls={slideDeckId} data-carousel-action="next"
            onClick={() => dispatch({type: 'next', count: HERO_SLIDE_COUNT})}>→</button>
        </div>
      </div>
      <span className={styles.announcement} role="status">{announcement}</span>
    </section>
  );
};
