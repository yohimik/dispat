// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

const FIRST_SLIDE_INDEX = 0;
const SLIDE_INDEX_STEP = 1;
const ROTATION_INTERVAL_MILLISECONDS = 8000;
const MINIMUM_OPENING_DELAY_MILLISECONDS = 2000;

export const INITIAL_CAROUSEL_STATE: CarouselState = {
  index: FIRST_SLIDE_INDEX,
  announcedIndex: null,
  isPaused: false,
  isHovered: false,
  hasFocus: false,
  isMotionReduced: true,
  isReady: false,
  isHidden: false,
  hasChangedSlide: false,
};

interface CarouselState {
  index: number;
  announcedIndex: number | null;
  isPaused: boolean;
  isHovered: boolean;
  hasFocus: boolean;
  isMotionReduced: boolean;
  isReady: boolean;
  isHidden: boolean;
  hasChangedSlide: boolean;
}

export type CarouselControlAction =
  | {type: 'next' | 'previous'; count: number}
  | {type: 'select'; index: number}
  | {type: 'togglePause'};

export type CarouselAction =
  | CarouselControlAction
  | {type: 'hydrate'; hasFocus: boolean; isHovered: boolean; isMotionReduced: boolean; isHidden?: boolean; earlyActions?: CarouselControlAction[]}
  | {type: 'advance'; count: number}
  | {type: 'motion' | 'hover' | 'focus' | 'visibility'; matches: boolean};

interface CarouselReducerOptions {
  state: CarouselState;
  action: CarouselAction;
}

interface RotationOptions {
  state: CarouselState;
}

interface RotationDelayOptions {
  firstPaint: number | undefined;
  now: number;
}

export function isRotationActive(options: RotationOptions): boolean {
  const {state} = options;
  return state.isReady && !state.isHidden && !state.isMotionReduced &&
    !state.isPaused && !state.isHovered && !state.hasFocus;
}

export function rotationDelay(options: RotationDelayOptions): number {
  const {firstPaint, now} = options;
  if (firstPaint === undefined || now <= firstPaint) return ROTATION_INTERVAL_MILLISECONDS;
  const elapsed = now - firstPaint;
  return Math.max(MINIMUM_OPENING_DELAY_MILLISECONDS, ROTATION_INTERVAL_MILLISECONDS - elapsed);
}

export function reduceCarousel(options: CarouselReducerOptions): CarouselState {
  const {state, action} = options;
  switch (action.type) {
    case 'hydrate': {
      const {hasFocus, isHovered, isMotionReduced, isHidden = false, earlyActions = []} = action;
      const ready = earlyActions.reduce<CarouselState>(
        (readyState, control) => reduceCarousel({state: readyState, action: control}),
        {...state, isReady: true, hasFocus, isHovered, isMotionReduced, isHidden},
      );
      return {...ready, hasChangedSlide: state.hasChangedSlide || ready.index !== state.index};
    }
    case 'visibility':
      return {...state, isHidden: action.matches};
    case 'motion':
      return {...state, isMotionReduced: action.matches};
    case 'hover':
      return {...state, isHovered: action.matches};
    case 'focus':
      return {...state, hasFocus: action.matches};
    case 'togglePause':
      return {...state, isPaused: !state.isPaused};
    case 'select':
      if (action.index === state.index) return state;
      return {...state, index: action.index, announcedIndex: action.index, hasChangedSlide: true};
    case 'next':
    case 'previous':
    case 'advance': {
      if (action.type === 'advance' && !isRotationActive({state})) return state;
      const step = action.type === 'previous' ? -SLIDE_INDEX_STEP : SLIDE_INDEX_STEP;
      const index = (state.index + step + action.count) % action.count;
      if (index === state.index) return state;
      return {...state, index, announcedIndex: action.type === 'advance' ? null : index, hasChangedSlide: true};
    }
  }
}
