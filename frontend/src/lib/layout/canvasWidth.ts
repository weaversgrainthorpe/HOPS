// The width the dashboard's tab canvas was last drawn at, so a new canvas draws its items at once.
//
// Turning edit mode on or off mounts the other canvas (the draft's or the saved one's), and a tab
// switch mounts a new one. A canvas that waited for its ResizeObserver's first answer drew nothing
// meanwhile: for that moment the page was only a screen tall, the browser pulled the scroll back
// to the top, and the view jumped there. Starting at the last drawn width keeps the page as tall as
// it was, so the place on the dashboard is kept.
//
// The width is reused only while the window is as wide as when it was measured: after a resize the
// old width could draw the tab at the wrong size for a moment (and close a folder open too deep for
// it), so the canvas waits to be measured, as before. The observer corrects any width either way.

let last: { canvas: number; window: number } | null = null;

const windowWidth = () => (typeof window !== 'undefined' && Number.isFinite(window.innerWidth) ? window.innerWidth : -1);

/** The width a new canvas starts at: the last drawn one when the window is unchanged, else 0. */
export function initialCanvasWidth(): number {
  return last !== null && last.window === windowWidth() ? last.canvas : 0;
}

/** A canvas was measured at `width` px. */
export function noteCanvasWidth(width: number): void {
  if (Number.isFinite(width) && width > 0) last = { canvas: width, window: windowWidth() };
}

/**
 * The tab's cell on this screen, px: the last drawn canvas width over its 48 columns, or the reference cell
 * (38 px, a 1920 px screen) before any canvas was drawn (tests). A wide note's height is counted at it (Task 108).
 */
export function lastCellPx(): number {
  return last !== null && last.canvas > 0 ? last.canvas / 48 : 38;
}

export function resetCanvasWidthForTests(): void {
  last = null;
}
