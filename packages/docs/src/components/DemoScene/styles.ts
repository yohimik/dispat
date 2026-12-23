// The embed's styles ship with the component instead of a CSS module.
// Docusaurus gathers every CSS module of the site into one stylesheet that
// each page loads, so a module here would put the embed's rules on pages
// without an embed. As a string they travel in the chunk of the pages that
// import DemoScene, and React writes them once per page however many embeds
// it holds (the style element's href deduplicates them).

/** Identifies the style element, so a page with several embeds writes it once. */
export const DEMO_SCENE_STYLE_HREF = 'dispat-demo-scene';
/** Where React orders the element among the page's hoisted styles. */
export const DEMO_SCENE_STYLE_PRECEDENCE = 'default';

/** Class names, global but prefixed so nothing else on the site collides. */
export const DEMO_SCENE_CLASS = {
  figure: 'demo-scene',
  canvas: 'demo-scene__canvas',
  viewport: 'demo-scene__viewport',
  failure: 'demo-scene__failure',
  controls: 'demo-scene__controls',
  iconButton: 'demo-scene__icon-button',
  caption: 'demo-scene__caption',
  title: 'demo-scene__title',
  transcript: 'demo-scene__transcript',
  command: 'demo-scene__command',
} as const;

const C = DEMO_SCENE_CLASS;

// The scene palette: the same variables the carousel sets, so a scene reads
// the site's light or dark theme the same way in both places.
const PALETTE_CSS = `
.${C.figure} {
  --demo-bg: var(--site-paper);
  --demo-panel: var(--site-wash);
  --demo-panel-edge: var(--site-rule);
  --demo-fg: var(--site-ink);
  --demo-dim: var(--site-muted);
  --demo-faint: #65766b;
  --demo-green: #4cd98a;
  --demo-yellow: #f5c542;
  --demo-red: #ff6b6b;
  --demo-cyan: #5fc9b8;
  --demo-blue: #6ea8fe;
  --demo-control: #26372c;
  --demo-hover: #354c3e;
  --demo-active: #8bc7a5;
  --demo-active-text: #101713;
  --demo-terminal: #0b100d;
}
[data-theme='light'] .${C.figure} {
  --demo-faint: #8a9e91;
  --demo-green: #187743;
  --demo-yellow: #8a6200;
  --demo-red: #b83038;
  --demo-cyan: #08796b;
  --demo-blue: #225fac;
  --demo-control: #e7efe9;
  --demo-hover: #d6e5db;
  --demo-active: #246c43;
  --demo-active-text: #fff;
  --demo-terminal: #edf3ef;
}`;

// The portrait scene is tall: in a documentation column it keeps the whole
// canvas within one screen, narrowing and centring itself rather than
// running past the fold. The box is reserved before any chunk loads, so the
// page below never moves. Animation text moves with playback; copyable
// commands live in the transcript.
const LAYOUT_CSS = `
.${C.figure} {
  max-width: 100%;
  min-width: 0;
  margin: 0 0 var(--ifm-leading);
  border: 1px solid var(--demo-panel-edge);
  border-radius: 2px;
  overflow: hidden;
  background: var(--demo-bg);
}
.${C.canvas} {
  position: relative;
  width: 100%;
  min-width: 0;
  overflow: hidden;
  background: var(--demo-bg);
  container-type: inline-size;
}
.${C.viewport} { width: 100%; aspect-ratio: 1920 / 800; line-height: 1.2; }
@container (max-width: 719px) {
  .${C.viewport} {
    max-width: min(100%, max(18rem, calc((100svh - 14rem) * 720 / 1280)));
    margin-inline: auto;
    aspect-ratio: 720 / 1280;
  }
}
.${C.viewport}, .${C.controls} { -webkit-user-select: none; user-select: none; }
.${C.failure} {
  position: absolute;
  z-index: 2;
  left: 50%;
  bottom: 0.75rem;
  width: min(92%, 42rem);
  transform: translateX(-50%);
  padding: 0.65rem 0.85rem;
  border: 1px solid var(--demo-panel-edge);
  border-radius: 0.65rem;
  background: color-mix(in srgb, var(--demo-panel) 94%, transparent);
  color: var(--demo-cyan);
  text-align: center;
  font-size: 0.9rem;
}
.${C.failure} button { margin-left: 0.25rem; }
.${C.controls} {
  display: flex;
  gap: 0.35rem;
  padding: 0.5rem 0.75rem;
  border-block: 1px solid var(--demo-panel-edge);
  background: var(--demo-panel);
}
.${C.iconButton} {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 2.75rem;
  height: 2.75rem;
  padding: 0;
  border: none;
  border-radius: 2px;
  background: var(--demo-control);
  color: var(--demo-fg);
  cursor: pointer;
}
.${C.iconButton} svg { width: 1.2rem; height: 1.2rem; }
.${C.iconButton}:hover:not(:disabled) { background: var(--demo-hover); }
.${C.iconButton}:disabled { cursor: default; opacity: 0.55; }
.${C.iconButton}:focus-visible, .${C.transcript} summary:focus-visible { outline: 2px solid var(--demo-active); outline-offset: -3px; }
.${C.caption} {
  padding: 0.75rem 1rem 0.85rem;
  background: var(--demo-panel);
  color: var(--demo-dim);
  font-size: 0.9rem;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.${C.title} { color: var(--demo-fg); font-weight: 600; }
.${C.transcript} { margin: 0.35rem 0 0; }
.${C.transcript} summary { padding: 0.25rem 0; color: var(--demo-fg); cursor: pointer; }
.${C.transcript} p { margin: 0.5rem 0 0; }
.${C.command} {
  display: block;
  min-width: 0;
  margin: 0.65rem 0 0;
  padding: 0.7rem 0.85rem;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  color: var(--demo-fg);
  background: var(--demo-terminal);
  font-size: 0.85rem;
}
.${C.command} code { padding: 0; border: 0; background: none; font: inherit; white-space: inherit; overflow-wrap: inherit; }`;

/** Every rule the embed needs, whitespace collapsed. */
export const DEMO_SCENE_CSS = `${PALETTE_CSS}${LAYOUT_CSS}`.replace(/\s+/g, ' ').trim();
