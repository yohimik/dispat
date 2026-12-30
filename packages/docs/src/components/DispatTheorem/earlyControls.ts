// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import type {CarouselControlAction} from './carousel';

interface EarlyControlRegion extends HTMLElement {
  takeEarlyCarouselControls?: () => string[];
}

interface EarlyCarouselControlsOptions {
  region: EarlyControlRegion | null;
}

const FIRST_SLIDE_INDEX = 0;
const CAPTURE_HANDLER_TYPE = 'function';

// Document capture runs before React can handle or replay the same click.
// Keep the queue on the section so it does not change the hydrated markup.
export const EARLY_CAROUSEL_SCRIPT = `(() => {
  const section = document.currentScript.parentElement;
  const actions = [];
  const capture = (event) => {
    const button = event.target.closest?.('button[data-carousel-action]');
    if (!button || button.disabled || !section.contains(button)) return;
    actions.push(button.dataset.carouselAction);
    event.stopPropagation();
  };
  document.addEventListener('click', capture, true);
  section.takeEarlyCarouselControls = () => {
    document.removeEventListener('click', capture, true);
    delete section.takeEarlyCarouselControls;
    return actions;
  };
})();`;

function readAction(control: string, count: number): CarouselControlAction[] {
  switch (control) {
    case 'next':
    case 'previous':
      return [{type: control, count}];
    case 'togglePause':
      return [{type: control}];
    default: {
      const index = Number(control);
      return Number.isInteger(index) && index >= FIRST_SLIDE_INDEX && index < count
        ? [{type: 'select', index}]
        : [];
    }
  }
}

export function hasEarlyCarouselControls(options: EarlyCarouselControlsOptions): boolean {
  const {region} = options;
  return typeof region?.takeEarlyCarouselControls === CAPTURE_HANDLER_TYPE;
}

export function takeEarlyCarouselActions(region: EarlyControlRegion | null, count: number): CarouselControlAction[] {
  return region?.takeEarlyCarouselControls?.().flatMap((control) => readAction(control, count)) ?? [];
}
