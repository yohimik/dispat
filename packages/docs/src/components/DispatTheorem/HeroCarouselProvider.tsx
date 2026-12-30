// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import {
  createContext, useEffect, useReducer, useRef,
  type FC, type FocusEventHandler, type PointerEventHandler, type ReactNode, type RefObject,
} from 'react';

import {INITIAL_CAROUSEL_STATE, isRotationActive, reduceCarousel, rotationDelay, type CarouselAction} from './carousel';
import {hasEarlyCarouselControls, takeEarlyCarouselActions} from './earlyControls';

export interface BaseHeroCarouselProviderProps {
  slideCount: number;
}

export interface HeroCarouselProviderProps extends BaseHeroCarouselProviderProps {
  children?: ReactNode;
}

interface HeroCarouselContextValue {
  regionRef: RefObject<HTMLElement | null>;
  state: typeof INITIAL_CAROUSEL_STATE;
  dispatch: (action: CarouselAction) => void;
  onPointerEnter: PointerEventHandler;
  onPointerLeave: PointerEventHandler;
  onFocus: FocusEventHandler;
  onBlur: FocusEventHandler;
  onSwipeStart: PointerEventHandler;
  onSwipeEnd: PointerEventHandler;
  onSwipeCancel: PointerEventHandler;
}

interface SwipeStart {
  pointerId: number;
  x: number;
  y: number;
}

export const HeroCarouselContext = createContext<HeroCarouselContextValue | null>(null);

const SWIPE_THRESHOLD_PIXELS = 48;
const HOVER_CAPABILITY_QUERY = '(any-hover: hover)';
const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const TOUCH_POINTER_TYPE = 'touch';
const EMPTY_ACTION_COUNT = 0;
const FIRST_PAINT_ENTRY_INDEX = 0;
const CONTENTFUL_PAINT_ENTRY_NAME = 'first-contentful-paint';
const PAINT_ENTRY_TYPE = 'paint';

export const HeroCarouselProvider: FC<HeroCarouselProviderProps> = (props) => {
  const {slideCount, children} = props;
  const [state, dispatch] = useReducer(
    (previous: typeof INITIAL_CAROUSEL_STATE, action: CarouselAction) => reduceCarousel({state: previous, action}),
    INITIAL_CAROUSEL_STATE,
  );
  const regionRef = useRef<HTMLElement | null>(null);
  const swipeStart = useRef<SwipeStart | null>(null);
  const initialPaint = useRef<number | undefined>(undefined);
  const isPlaying = isRotationActive({state});

  useEffect(() => {
    const preference = window.matchMedia(REDUCED_MOTION_QUERY);
    const lifetime = new AbortController();
    const update = () => dispatch({type: 'motion', matches: preference.matches});
    preference.addEventListener('change', update, {signal: lifetime.signal});
    const updateVisibility = () => dispatch({type: 'visibility', matches: document.hidden});
    document.addEventListener('visibilitychange', updateVisibility, {signal: lifetime.signal});
    const region = regionRef.current;
    // Only the server markup's capture script can use this document's first paint.
    const wasServerRendered = hasEarlyCarouselControls({region});
    const earlyActions = takeEarlyCarouselActions(region, slideCount);
    initialPaint.current = wasServerRendered && earlyActions.length === EMPTY_ACTION_COUNT
      ? performance.getEntriesByName(CONTENTFUL_PAINT_ENTRY_NAME, PAINT_ENTRY_TYPE)[FIRST_PAINT_ENTRY_INDEX]?.startTime
      : undefined;

    // The server-rendered panel can gain focus or hover before React hears any events.
    dispatch({
      type: 'hydrate',
      hasFocus: region?.contains(document.activeElement) ?? false,
      isHovered: window.matchMedia(HOVER_CAPABILITY_QUERY).matches && region?.matches(':hover') === true,
      isMotionReduced: preference.matches,
      isHidden: document.hidden,
      earlyActions,
    });
    return () => lifetime.abort();
  }, [slideCount]);

  useEffect(() => {
    if (!state.isReady) return undefined;
    const firstPaint = initialPaint.current;
    initialPaint.current = undefined;
    if (!isPlaying) return undefined;
    const timeout = window.setTimeout(() => {
      if (!document.hidden) dispatch({type: 'advance', count: slideCount});
    }, rotationDelay({firstPaint, now: performance.now()}));
    return () => window.clearTimeout(timeout);
  }, [isPlaying, slideCount, state.index, state.isReady]);

  const onPointerEnter: PointerEventHandler = (event) => {
    if (event.pointerType !== TOUCH_POINTER_TYPE) dispatch({type: 'hover', matches: true});
  };

  const onPointerLeave: PointerEventHandler = (event) => {
    if (event.pointerType !== TOUCH_POINTER_TYPE) dispatch({type: 'hover', matches: false});
  };

  const onFocus: FocusEventHandler = () => dispatch({type: 'focus', matches: true});

  const onBlur: FocusEventHandler = (event) => {
    if (!event.currentTarget.contains(event.relatedTarget)) dispatch({type: 'focus', matches: false});
  };

  const onSwipeStart: PointerEventHandler = (event) => {
    if (event.pointerType !== TOUCH_POINTER_TYPE || !event.isPrimary) return;
    swipeStart.current = {pointerId: event.pointerId, x: event.clientX, y: event.clientY};
  };

  const onSwipeEnd: PointerEventHandler = (event) => {
    const start = swipeStart.current;
    if (!start || start.pointerId !== event.pointerId) return;
    swipeStart.current = null;
    const dx = event.clientX - start.x;
    const dy = event.clientY - start.y;
    if (Math.abs(dx) < SWIPE_THRESHOLD_PIXELS || Math.abs(dx) <= Math.abs(dy)) return;
    dispatch({type: dx < 0 ? 'next' : 'previous', count: slideCount});
  };

  const onSwipeCancel: PointerEventHandler = (event) => {
    if (swipeStart.current?.pointerId === event.pointerId) swipeStart.current = null;
  };

  return (
    <HeroCarouselContext.Provider value={{
      regionRef, state, dispatch, onPointerEnter, onPointerLeave, onFocus, onBlur, onSwipeStart, onSwipeEnd, onSwipeCancel,
    }}>
      {children}
    </HeroCarouselContext.Provider>
  );
};
