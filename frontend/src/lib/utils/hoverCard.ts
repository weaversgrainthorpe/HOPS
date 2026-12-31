// The one hover popup (tiles and folders): what it says, where it goes, and when it shows.
// One popup for the whole page (HoverCard.svelte, mounted once in the root layout) driven by the
// `hoverCard` action on each tile or folder title. It replaces the browser's native title there,
// which can't be sized; the element keeps no `title` of its own (no double popups). Instead it carries
// HOVER_POPUP_ATTR while it has a popup, as PreviewThumb and the connection dot do: the mark that its
// name (and the full text of anything cut short inside it) shows on hover and keyboard focus, which the
// screen census reads in place of a `title` (rulebook 16 and 33).
//
// Shows: after a short hover (HOVER_DELAY_MS, like the native one; at once when moving straight from
// one popup to the next) and on keyboard focus. Hides: pointer leave, a press (a click or the start of
// a drag), blur, Escape, scroll, resize. Never on a touch tap, never during an editor drag (suppressed for
// the whole drag). Never takes a click (pointer-events: none). A keyboard focus that scrolls its item into
// view keeps its popup (placed again) through that scroll only (FOCUS_SCROLL_MS), so Tab onto a tile below
// the fold still shows it; any later scroll hides it as usual.
import { get, writable, type Readable } from 'svelte/store';
import { named } from '#lib/utils/untitled.ts';

export interface HoverCardContent {
  /** Line 1: the item's name. */
  name: string;
  /** Line 2, smaller and muted, when there is one. */
  description?: string;
  /** Any further notes (away address, an address problem, an edit-mode hint), smaller still. */
  lines?: string[];
}

export interface HoverCardState {
  anchor: HTMLElement;
  content: HoverCardContent;
  /** Shown for a keyboard focus (kept, and placed again, through the scroll that focus causes). */
  byKeyboard: boolean;
  /** When it was shown (Date.now()). */
  shownAt: number;
  /** Placed by the pointer, here (the window's px), not by its anchor: hoverCardAtPointer's. */
  at?: { x: number; y: number };
}

export const HOVER_DELAY_MS = 500;
/** Marks an element whose own HOPS pop-up shows its name on hover and keyboard focus (no `title`). */
export const HOVER_POPUP_ATTR = 'data-hover-popup';
/** On an element while its own note is open (revealNote): the hover popup stays away. */
export const NOTE_OPEN_ATTR = 'data-note-open';
/** Moving from one popup straight onto the next shows it at once (as native tooltips do). */
const WARM_MS = 300;
/** A scroll this soon after a keyboard show is the focus scrolling its item into view; later ones hide it. */
export const FOCUS_SCROLL_MS = 300;

const state = writable<HoverCardState | null>(null);
export const hoverCardState: Readable<HoverCardState | null> = { subscribe: state.subscribe };

let lastHidden = 0;
/** The last input was a key (so a focus is a keyboard focus), not a pointer. */
let keyboardInput = false;
let globalsReady = false;
/** An editor drag is on: no popup at all until it ends. */
let suppressed = false;

/** The editor's drag (HoverCard.svelte follows it): while on, nothing shows and a shown popup goes. */
export function setHoverCardSuppressed(on: boolean): void {
  suppressed = on;
  if (on) hideHoverCard();
}

export function hideHoverCard(): void {
  if (get(state)) lastHidden = Date.now();
  state.set(null);
}

function ensureGlobals() {
  if (globalsReady || typeof document === 'undefined') return;
  globalsReady = true;
  document.addEventListener(
    'keydown',
    (e) => {
      keyboardInput = true;
      if (e.key === 'Escape') hideHoverCard();
    },
    true
  );
  document.addEventListener('pointerdown', () => (keyboardInput = false), true);
  // Any scroll (the page or a scrolling box) moves the anchor: the popup goes rather than float loose.
  // A keyboard focus that scrolled its item into view is the exception: that popup is placed again.
  document.addEventListener(
    'scroll',
    () => {
      const s = get(state);
      const ownScroll = !!s?.byKeyboard && Date.now() - s.shownAt < FOCUS_SCROLL_MS;
      if (s && ownScroll && s.anchor.isConnected && s.anchor.contains(document.activeElement)) state.set({ ...s });
      else hideHoverCard();
    },
    true
  );
  window.addEventListener('resize', () => hideHoverCard());
}

/** Test hook: forget the keyboard/pointer history and any popup. */
export function resetHoverCard(): void {
  keyboardInput = false;
  suppressed = false;
  lastHidden = 0;
  state.set(null);
}

/** Tidy content: a blank description or line is no line at all. */
function clean(c: HoverCardContent): HoverCardContent {
  const description = c.description?.trim() ? c.description : undefined;
  const lines = (c.lines ?? []).filter((l) => !!l && !!l.trim());
  return { name: c.name, description, lines };
}

/** The action: `use:hoverCard={content}` (null = no popup on this element). */
export function hoverCard(node: HTMLElement, content: HoverCardContent | null) {
  ensureGlobals();
  let current = content ? clean(content) : null;
  const mark = () => (current ? node.setAttribute(HOVER_POPUP_ATTR, '') : node.removeAttribute(HOVER_POPUP_ATTR));
  mark();
  let timer: ReturnType<typeof setTimeout> | undefined;

  const active = () => get(state)?.anchor === node;
  const cancel = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
  };
  const show = (byKeyboard = false) => {
    cancel();
    if (current && !suppressed && node.isConnected && !node.hasAttribute(NOTE_OPEN_ATTR)) state.set({ anchor: node, content: current, byKeyboard, shownAt: Date.now() });
  };
  const hide = () => {
    cancel();
    if (active()) hideHoverCard();
  };

  const onEnter = (e: PointerEvent) => {
    if (e.pointerType === 'touch' || !current) return;
    cancel();
    if (suppressed) return;
    if (Date.now() - lastHidden < WARM_MS) show();
    else timer = setTimeout(() => show(), HOVER_DELAY_MS);
  };
  const onLeave = () => hide();
  const onFocusIn = () => {
    if (keyboardInput) show(true);
  };
  const onFocusOut = (e: FocusEvent) => {
    if (e.relatedTarget instanceof Node && node.contains(e.relatedTarget)) return;
    hide();
  };

  node.addEventListener('pointerenter', onEnter);
  node.addEventListener('pointerleave', onLeave);
  node.addEventListener('pointerdown', onLeave);
  node.addEventListener('click', onLeave);
  node.addEventListener('dragstart', onLeave);
  node.addEventListener('focusin', onFocusIn);
  node.addEventListener('focusout', onFocusOut);

  return {
    update(next: HoverCardContent | null) {
      current = next ? clean(next) : null;
      mark();
      if (!active()) return;
      const s = get(state);
      if (current) state.set({ anchor: node, content: current, byKeyboard: s?.byKeyboard ?? false, shownAt: s?.shownAt ?? Date.now() });
      else hide();
    },
    destroy() {
      hide();
      node.removeAttribute(HOVER_POPUP_ATTR);
      node.removeEventListener('pointerenter', onEnter);
      node.removeEventListener('pointerleave', onLeave);
      node.removeEventListener('pointerdown', onLeave);
      node.removeEventListener('click', onLeave);
      node.removeEventListener('dragstart', onLeave);
      node.removeEventListener('focusin', onFocusIn);
      node.removeEventListener('focusout', onFocusOut);
    }
  };
}

/** What hoverCardAtPointer says, and the place pointed at it is about (the map: the hour). Put away (Escape, a press, a
 *  scroll), it stays away until the pointer leaves or moves to another place; without a place, its words are the place. */
export interface PointerCardContent extends HoverCardContent {
  place?: string | number;
}

/**
 * The same popup by the pointer (Task 191: the time zone map), for one element whose words depend on the place pointed
 * at: `use:hoverCardAtPointer={content}` (null = nothing to say there; the element's owner passes the words for the
 * place under the pointer as it moves). Shown, as every popup is, after HOVER_DELAY_MS (at once when moving straight on
 * from another), then it follows the pointer and takes new words at once. Hides: pointer leave, a press, null words,
 * Escape, scroll, resize. Put away by a press, Escape, a scroll or a resize, it stays away (as the shared one does until
 * the pointer leaves) until the pointer leaves or moves to another place: words that change on the same place (a new
 * minute) don't bring it back (review 1, finding 2). Never on touch. It never marks its element (HOVER_POPUP_ATTR): the
 * words are about the place pointed at, not the element's name. Keyboard users get the same words some other way (the
 * map: its live read-out).
 */
export function hoverCardAtPointer(node: HTMLElement, content: PointerCardContent | null) {
  ensureGlobals();
  let current = content ? clean(content) : null;
  const placeOf = (c: PointerCardContent | null) => (c ? String(c.place ?? c.name) : null);
  let place = placeOf(content);
  let at: { x: number; y: number } | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  /** The place it was put away on (null: not put away). */
  let awayFrom: string | null = null;
  /** This action is hiding it itself (pointer leave, null words): not a put-away. */
  let selfHiding = false;
  let wasShown = false;
  const active = () => get(state)?.anchor === node;
  const cancel = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
  };
  const show = () => {
    cancel();
    if (current && at && awayFrom === null && !suppressed && node.isConnected)
      state.set({ anchor: node, content: current, byKeyboard: false, shownAt: get(state)?.shownAt ?? Date.now(), at });
  };
  const hide = () => {
    cancel();
    if (!active()) return;
    selfHiding = true;
    try {
      hideHoverCard();
    } finally {
      selfHiding = false;
    }
  };
  // Hidden by anything but this action while the pointer is still here (Escape, a scroll, a resize, a drag): put away.
  const unsubscribe = state.subscribe((s) => {
    const shown = s?.anchor === node;
    if (wasShown && !s && !selfHiding && at) {
      cancel();
      awayFrom = place;
    }
    wasShown = shown;
  });
  /** The pointer is here and there are words: shown (moved) now if shown, else after the delay; nothing while put away
   *  on this place. */
  const want = () => {
    if (!at || !current || suppressed) return hide();
    if (awayFrom !== null) {
      if (place === awayFrom) return cancel();
      awayFrom = null;
    }
    if (active() || Date.now() - lastHidden < WARM_MS) show();
    else if (timer === undefined) timer = setTimeout(show, HOVER_DELAY_MS);
  };
  const onMove = (e: PointerEvent) => {
    if (e.pointerType === 'touch') return;
    at = { x: e.clientX, y: e.clientY };
    want();
  };
  const onLeave = () => {
    at = null;
    awayFrom = null;
    hide();
  };
  const onPress = () => {
    cancel();
    awayFrom = place;
    hide();
  };
  node.addEventListener('pointermove', onMove);
  node.addEventListener('pointerleave', onLeave);
  node.addEventListener('pointerdown', onPress);
  return {
    update(next: PointerCardContent | null) {
      current = next ? clean(next) : null;
      place = placeOf(next);
      if (at) want();
    },
    destroy() {
      hide();
      unsubscribe();
      node.removeEventListener('pointermove', onMove);
      node.removeEventListener('pointerleave', onLeave);
      node.removeEventListener('pointerdown', onPress);
    }
  };
}

interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

/** The small box round the pointer a popup by the pointer is placed against: so it sits just under the pointer's
 *  arrow (or just above it, near the window's foot), never under it. */
export function pointerAnchorBox(at: { x: number; y: number }): Box {
  return { left: at.x, right: at.x, top: at.y - 8, bottom: at.y + 16 };
}

/**
 * The part of the window the page is drawn in, for placing a popup (review 1, finding 1): the page always keeps room for
 * its scrollbar at the right (app.css, `scrollbar-gutter: stable`), and Chromium's documentElement.clientWidth still says
 * the whole window then, so a popup placed by it ran under that room and lost its right side. The page's own box leaves
 * that room out; the smaller of the two is used, and the window's width when neither can be measured.
 */
export function visibleView(): { width: number; height: number } {
  const root = document.documentElement;
  const widths = [root.getBoundingClientRect().width, root.clientWidth].filter((w) => w > 0);
  return { width: widths.length ? Math.min(...widths) : window.innerWidth, height: window.innerHeight };
}

/**
 * Where the popup goes: below its anchor, centred on it; above when there's no room below; the side
 * with more room when neither fits (then held on screen). Always clamped inside the viewport's sides.
 */
export function placeCard(
  anchor: Box,
  card: { width: number; height: number },
  view: { width: number; height: number },
  gap = 8,
  margin = 8
): { left: number; top: number; side: 'below' | 'above' } {
  const below = anchor.bottom + gap;
  const above = anchor.top - gap - card.height;
  let side: 'below' | 'above';
  let top: number;
  if (below + card.height <= view.height - margin) {
    side = 'below';
    top = below;
  } else if (above >= margin) {
    side = 'above';
    top = above;
  } else {
    side = view.height - anchor.bottom >= anchor.top ? 'below' : 'above';
    top = side === 'below' ? below : above;
    top = Math.max(margin, Math.min(top, view.height - card.height - margin));
  }
  const centre = (anchor.left + anchor.right) / 2;
  const maxLeft = Math.max(margin, view.width - card.width - margin);
  const left = Math.max(margin, Math.min(centre - card.width / 2, maxLeft));
  return { left: Math.round(left), top: Math.round(top), side };
}

/** A tile's popup: its name, its description, then the notes its old hover text carried (same wording). */
export function tileHoverContent(
  entry: { name: string; description?: string },
  opts: { away?: { url: string; checkedAtHome: boolean }; urlProblem?: string } = {}
): HoverCardContent {
  const lines: string[] = [];
  if (opts.away) {
    lines.push(`Opens away address: ${opts.away.url}`);
    if (opts.away.checkedAtHome) lines.push('Status checked at home address');
  }
  if (opts.urlProblem) lines.push(opts.urlProblem);
  return clean({ name: entry.name, description: entry.description, lines });
}

/** A folder's popup: its name ("Untitled" when it has none), its description, any notes. */
export function folderHoverContent(folder: { name?: string; description?: string }, lines: string[] = []): HoverCardContent {
  return clean({ name: named(folder.name), description: folder.description, lines });
}
