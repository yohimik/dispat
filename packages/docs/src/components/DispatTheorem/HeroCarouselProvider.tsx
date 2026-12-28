// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import {
  createContext, useEffect, useReducer, useRef,
  type FC, type FocusEventHandler, type PointerEventHandler, type ReactNode, type RefObject,
} from 'react';

import {INITIAL_CAROUSEL_STATE, isRotationActive, reduceCarousel, type CarouselAction} from './carousel';
import {takeEarlyCarouselActions} from './earlyControls';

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

const ROTATION_INTERVAL_MILLISECONDS = 8000;
const SWIPE_THRESHOLD_PIXELS = 48;
const HOVER_CAPABILITY_QUERY = '(any-hover: hover)';
const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const TOUCH_POINTER_TYPE = 'touch';

export const HeroCarouselProvider: FC<HeroCarouselProviderProps> = (props) => {
  const {slideCount, children} = props;
  const [state, dispatch] = useReducer(
    (previous: typeof INITIAL_CAROUSEL_STATE, action: CarouselAction) => reduceCarousel({state: previous, action}),
    INITIAL_CAROUSEL_STATE,
  );
  const regionRef = useRef<HTMLElement | null>(null);
  const swipeStart = useRef<SwipeStart | null>(null);
  const isPlaying = isRotationActive({state});

  useEffect(() => {
    const preference = window.matchMedia(REDUCED_MOTION_QUERY);
    const lifetime = new AbortController();
    const update = () => dispatch({type: 'motion', matches: preference.matches});
    preference.addEventListener('change', update, {signal: lifetime.signal});
    const region = regionRef.current;

    // The server-rendered panel can gain focus or hover before React hears any events.
    dispatch({
      type: 'hydrate',
      hasFocus: region?.contains(document.activeElement) ?? false,
      isHovered: window.matchMedia(HOVER_CAPABILITY_QUERY).matches && region?.matches(':hover') === true,
      isMotionReduced: preference.matches,
      earlyActions: takeEarlyCarouselActions(region, slideCount),
    });
    return () => lifetime.abort();
  }, [slideCount]);

  useEffect(() => {
    if (!isPlaying) return undefined;
    const timeout = window.setTimeout(() => dispatch({type: 'advance', count: slideCount}), ROTATION_INTERVAL_MILLISECONDS);
    return () => window.clearTimeout(timeout);
  }, [isPlaying, slideCount, state.index]);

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
