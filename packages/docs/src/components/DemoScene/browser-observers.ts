import {useEffect, useState, type RefObject} from 'react';

// Browser subscriptions owned by DemoSceneProvider. Each one disconnects or
// removes its listener when the provider unmounts. Their initial values match
// the server render, so hydration never disagrees with the static page.

/** Start the downloads this far ahead of the viewport, so the scene is ready when it scrolls in. */
const NEAR_VIEWPORT_MARGIN = '600px 0px';
/** The share of the canvas that must be visible for the scene to play. */
const ONSCREEN_THRESHOLD_RATIO = 0.2;
/** Below this canvas width the scenes switch to their portrait layout, as in the carousel. */
const PORTRAIT_LAYOUT_BELOW_PIXELS = 720;
const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const VISIBLE_DOCUMENT_STATE = 'visible';

export interface ElementObserverOptions {
  elementRef: RefObject<Element | null>;
}

/** Turns true once the element comes within the preload margin, and stays true. */
export function useNearViewport(options: ElementObserverOptions): boolean {
  const {elementRef} = options;
  const [isNearViewport, setNearViewport] = useState(false);
  useEffect(() => {
    const element = elementRef.current;
    if (!element || isNearViewport) return undefined;
    const observer = new IntersectionObserver(([entry]) => {
      if (entry?.isIntersecting) setNearViewport(true);
    }, {rootMargin: NEAR_VIEWPORT_MARGIN});
    observer.observe(element);
    return () => observer.disconnect();
  }, [elementRef, isNearViewport]);
  return isNearViewport;
}

/** Whether enough of the element is in the viewport to be watched. */
export function useOnscreen(options: ElementObserverOptions): boolean {
  const {elementRef} = options;
  const [isOnscreen, setOnscreen] = useState(false);
  useEffect(() => {
    const element = elementRef.current;
    if (!element) return undefined;
    const observer = new IntersectionObserver(([entry]) => setOnscreen(entry?.isIntersecting ?? false), {
      threshold: ONSCREEN_THRESHOLD_RATIO,
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [elementRef]);
  return isOnscreen;
}

/** Whether the element is narrow enough for the portrait layout. */
export function usePortraitLayout(options: ElementObserverOptions): boolean {
  const {elementRef} = options;
  const [isPortrait, setPortrait] = useState(false);
  useEffect(() => {
    const element = elementRef.current;
    if (!element) return undefined;
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setPortrait(entry.contentRect.width < PORTRAIT_LAYOUT_BELOW_PIXELS);
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [elementRef]);
  return isPortrait;
}

/** Whether the tab is in the foreground. */
export function usePageVisible(): boolean {
  const [isPageVisible, setPageVisible] = useState(true);
  useEffect(() => {
    const update = () => setPageVisible(document.visibilityState === VISIBLE_DOCUMENT_STATE);
    update();
    document.addEventListener('visibilitychange', update);
    return () => document.removeEventListener('visibilitychange', update);
  }, []);
  return isPageVisible;
}

/**
 * Whether the reader asked for reduced motion, or `null` until it has been
 * read: the server cannot know, so the first render matches it.
 */
export function useReducedMotion(): boolean | null {
  const [isReducedMotion, setReducedMotion] = useState<boolean | null>(null);
  useEffect(() => {
    const preference = window.matchMedia(REDUCED_MOTION_QUERY);
    const update = () => setReducedMotion(preference.matches);
    update();
    preference.addEventListener('change', update);
    return () => preference.removeEventListener('change', update);
  }, []);
  return isReducedMotion;
}
