import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { get } from 'svelte/store';
import {
  hoverCard,
  hoverCardAtPointer,
  pointerAnchorBox,
  hoverCardState,
  placeCard,
  visibleView,
  tileHoverContent,
  folderHoverContent,
  resetHoverCard,
  setHoverCardSuppressed,
  HOVER_DELAY_MS,
  HOVER_POPUP_ATTR
} from './hoverCard';

describe('hover card content', () => {
  it('a tile with a name only', () => {
    expect(tileHoverContent({ name: 'NAS' })).toEqual({ name: 'NAS', description: undefined, lines: [] });
  });
  it('a tile with a description: the name first, the description second', () => {
    expect(tileHoverContent({ name: 'NAS', description: 'Files' })).toEqual({ name: 'NAS', description: 'Files', lines: [] });
  });
  it('a blank description is no line', () => {
    expect(tileHoverContent({ name: 'NAS', description: '   ' }).description).toBeUndefined();
  });
  it('away: the away address and the home-check note, in the old wording, then an address problem', () => {
    const c = tileHoverContent(
      { name: 'NAS', description: 'Files' },
      { away: { url: 'https://nas.example', checkedAtHome: true }, urlProblem: 'No address: this tile will not open' }
    );
    expect(c.lines).toEqual([
      'Opens away address: https://nas.example',
      'Status checked at home address',
      'No address: this tile will not open'
    ]);
  });
  it('away without status checks: no home-check note', () => {
    expect(tileHoverContent({ name: 'NAS' }, { away: { url: 'https://n', checkedAtHome: false } }).lines).toEqual([
      'Opens away address: https://n'
    ]);
  });
  it('a folder: its name and description; an unnamed one is "Untitled folder"', () => {
    expect(folderHoverContent({ name: 'Media', description: 'Films' })).toEqual({ name: 'Media', description: 'Films', lines: [] });
    expect(folderHoverContent({ name: ' ' }).name).toBe('Untitled folder');
    expect(folderHoverContent({ name: 'M' }, ['Back to M']).lines).toEqual(['Back to M']);
  });
});

describe('placeCard', () => {
  const view = { width: 1000, height: 800 };
  const card = { width: 200, height: 80 };
  it('goes below, centred on the anchor', () => {
    expect(placeCard({ left: 400, right: 500, top: 100, bottom: 200 }, card, view)).toEqual({ left: 350, top: 208, side: 'below' });
  });
  it('flips above when there is no room below', () => {
    expect(placeCard({ left: 400, right: 500, top: 650, bottom: 750 }, card, view)).toEqual({ left: 350, top: 562, side: 'above' });
  });
  it('clamps to the left and right edges', () => {
    expect(placeCard({ left: 0, right: 40, top: 100, bottom: 140 }, card, view).left).toBe(8);
    expect(placeCard({ left: 960, right: 1000, top: 100, bottom: 140 }, card, view).left).toBe(792);
  });
  it('neither side fits: the roomier side, held on screen', () => {
    const p = placeCard({ left: 0, right: 100, top: 30, bottom: 770 }, card, view);
    expect(p.top).toBeGreaterThanOrEqual(8);
    expect(p.top + card.height).toBeLessThanOrEqual(792);
  });
});

describe('hoverCard action', () => {
  let el: HTMLButtonElement;
  let action: ReturnType<typeof hoverCard>;
  beforeEach(() => {
    vi.useFakeTimers();
    resetHoverCard();
    el = document.createElement('button');
    document.body.appendChild(el);
    action = hoverCard(el, { name: 'NAS', description: 'Files' });
  });
  afterEach(() => {
    action.destroy();
    el.remove();
    vi.useRealTimers();
  });
  const enter = (pointerType = 'mouse') => {
    const e = new Event('pointerenter') as Event & { pointerType: string };
    Object.defineProperty(e, 'pointerType', { value: pointerType });
    el.dispatchEvent(e);
  };

  it('marks its element as having a hover name (no title of its own) only while it has a popup', () => {
    expect(el.hasAttribute(HOVER_POPUP_ATTR)).toBe(true);
    expect(el.hasAttribute('title')).toBe(false);
    action.update?.(null);
    expect(el.hasAttribute(HOVER_POPUP_ATTR)).toBe(false);
    action.update?.({ name: 'NAS' });
    expect(el.hasAttribute(HOVER_POPUP_ATTR)).toBe(true);
    action.destroy();
    expect(el.hasAttribute(HOVER_POPUP_ATTR)).toBe(false);
    action = hoverCard(el, { name: 'NAS' });
  });
  it('shows after the hover delay, not before; hides on leave', () => {
    enter();
    vi.advanceTimersByTime(HOVER_DELAY_MS - 1);
    expect(get(hoverCardState)).toBeNull();
    vi.advanceTimersByTime(1);
    expect(get(hoverCardState)?.content.name).toBe('NAS');
    el.dispatchEvent(new Event('pointerleave'));
    expect(get(hoverCardState)).toBeNull();
  });
  it('never on a touch tap', () => {
    enter('touch');
    vi.advanceTimersByTime(HOVER_DELAY_MS * 2);
    expect(get(hoverCardState)).toBeNull();
  });
  it('a press (a click or a drag starting) cancels and hides it', () => {
    enter();
    el.dispatchEvent(new Event('pointerdown'));
    vi.advanceTimersByTime(HOVER_DELAY_MS * 2);
    expect(get(hoverCardState)).toBeNull();
  });
  it('keyboard focus shows it at once; a pointer focus does not; blur hides it', () => {
    document.dispatchEvent(new Event('pointerdown'));
    el.dispatchEvent(new FocusEvent('focusin'));
    expect(get(hoverCardState)).toBeNull();
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
    el.dispatchEvent(new FocusEvent('focusin'));
    expect(get(hoverCardState)?.anchor).toBe(el);
    el.dispatchEvent(new FocusEvent('focusout'));
    expect(get(hoverCardState)).toBeNull();
  });
  it('Escape and scroll hide it', () => {
    enter();
    vi.advanceTimersByTime(HOVER_DELAY_MS);
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(get(hoverCardState)).toBeNull();
    el.dispatchEvent(new Event('pointerleave'));
    vi.advanceTimersByTime(1000);
    enter();
    vi.advanceTimersByTime(HOVER_DELAY_MS);
    expect(get(hoverCardState)).not.toBeNull();
    document.dispatchEvent(new Event('scroll'));
    expect(get(hoverCardState)).toBeNull();
  });
  it('a content change while shown updates it; null removes it', () => {
    enter();
    vi.advanceTimersByTime(HOVER_DELAY_MS);
    action.update({ name: 'NAS 2' });
    expect(get(hoverCardState)?.content.name).toBe('NAS 2');
    action.update(null);
    expect(get(hoverCardState)).toBeNull();
  });
  it('unmounted while waiting: the pending timer is cancelled, nothing shows', () => {
    enter();
    action.destroy();
    vi.advanceTimersByTime(HOVER_DELAY_MS * 2);
    expect(get(hoverCardState)).toBeNull();
    action = hoverCard(el, { name: 'NAS' }); // for afterEach
  });
  it('while an editor drag is on: never shows (hover or focus), and a shown one goes', () => {
    enter();
    vi.advanceTimersByTime(HOVER_DELAY_MS);
    expect(get(hoverCardState)).not.toBeNull();
    setHoverCardSuppressed(true);
    expect(get(hoverCardState)).toBeNull();
    el.dispatchEvent(new Event('pointerleave'));
    vi.advanceTimersByTime(1000);
    enter();
    vi.advanceTimersByTime(HOVER_DELAY_MS * 2);
    expect(get(hoverCardState)).toBeNull();
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
    el.dispatchEvent(new FocusEvent('focusin'));
    expect(get(hoverCardState)).toBeNull();
    setHoverCardSuppressed(false);
    el.dispatchEvent(new FocusEvent('focusin'));
    expect(get(hoverCardState)).not.toBeNull();
  });
  it('keyboard focus that scrolls its item into view keeps the popup (re-placed); a hover popup goes on scroll', () => {
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
    el.focus();
    el.dispatchEvent(new FocusEvent('focusin'));
    const before = get(hoverCardState);
    expect(before).not.toBeNull();
    document.dispatchEvent(new Event('scroll'));
    const after = get(hoverCardState);
    expect(after?.anchor).toBe(el);
    expect(after).not.toBe(before); // a new state: the popup measures and places itself again
    // Later, an ordinary scroll (not the focus's own) puts it away, focus or not.
    vi.advanceTimersByTime(400);
    document.dispatchEvent(new Event('scroll'));
    expect(get(hoverCardState)).toBeNull();
    el.blur();
    el.dispatchEvent(new FocusEvent('focusout'));
    expect(get(hoverCardState)).toBeNull();
  });
});

// Task 191 (owner, 2026-11-27: "when hovering over zone in map what time it is in that zone"): the same hover label, by
// the pointer, over something whose words change as the pointer moves across it (the time zone map's hours).
describe('hoverCardAtPointer action', () => {
  let el: HTMLDivElement;
  let action: ReturnType<typeof hoverCardAtPointer>;
  beforeEach(() => {
    vi.useFakeTimers();
    resetHoverCard();
    el = document.createElement('div');
    document.body.appendChild(el);
    action = hoverCardAtPointer(el, { name: 'UTC+1 · 14:02' });
  });
  afterEach(() => {
    action.destroy();
    el.remove();
    vi.useRealTimers();
  });
  const move = (x: number, y: number, pointerType = 'mouse') => {
    const e = new MouseEvent('pointermove', { clientX: x, clientY: y }) as MouseEvent & { pointerType: string };
    Object.defineProperty(e, 'pointerType', { value: pointerType });
    el.dispatchEvent(e);
  };

  it('shows after the hover delay, by the pointer; follows it and takes the new words at once; hides on leave', () => {
    move(100, 50);
    vi.advanceTimersByTime(HOVER_DELAY_MS - 1);
    expect(get(hoverCardState)).toBeNull();
    vi.advanceTimersByTime(1);
    expect(get(hoverCardState)?.content.name).toBe('UTC+1 · 14:02');
    expect(get(hoverCardState)?.at).toEqual({ x: 100, y: 50 });
    move(300, 60);
    action.update({ name: 'UTC+2 · 15:02' });
    expect(get(hoverCardState)?.at).toEqual({ x: 300, y: 60 });
    expect(get(hoverCardState)?.content.name).toBe('UTC+2 · 15:02');
    el.dispatchEvent(new Event('pointerleave'));
    expect(get(hoverCardState)).toBeNull();
    // It never marks its element as having a hover name: the words are about the place pointed at.
    expect(el.hasAttribute(HOVER_POPUP_ATTR)).toBe(false);
  });
  it('nothing to say there (null) hides it; words again start it', () => {
    move(100, 50);
    vi.advanceTimersByTime(HOVER_DELAY_MS);
    action.update(null);
    expect(get(hoverCardState)).toBeNull();
    action.update({ name: 'UTC' });
    vi.advanceTimersByTime(0);
    expect(get(hoverCardState)?.content.name).toBe('UTC');
  });
  it('never on touch; a press hides it', () => {
    move(100, 50, 'touch');
    vi.advanceTimersByTime(HOVER_DELAY_MS * 2);
    expect(get(hoverCardState)).toBeNull();
    move(100, 50);
    vi.advanceTimersByTime(HOVER_DELAY_MS);
    el.dispatchEvent(new Event('pointerdown'));
    expect(get(hoverCardState)).toBeNull();
  });
  it('unmounted while waiting: nothing shows', () => {
    move(100, 50);
    action.destroy();
    vi.advanceTimersByTime(HOVER_DELAY_MS * 2);
    expect(get(hoverCardState)).toBeNull();
    action = hoverCardAtPointer(el, null); // for afterEach
  });
  // Review 1, finding 2: put away (Escape, a press, a scroll), it stays away while the pointer rests and twitches on the
  // same place, as the shared hover card stays away until the pointer leaves; it comes back on another place (another
  // hour on the map) or after the pointer has left and come back. A new minute's words on the same place don't bring it.
  describe('put away by Escape, a press or a scroll', () => {
    beforeEach(() => {
      action.update({ name: 'UTC+1 · 14:02', place: 'utc+1' });
      move(100, 50);
      vi.advanceTimersByTime(HOVER_DELAY_MS);
      expect(get(hoverCardState)?.content.name).toBe('UTC+1 · 14:02');
    });
    const putAways: [string, () => void][] = [
      ['Escape', () => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))],
      ['a press', () => el.dispatchEvent(new Event('pointerdown'))],
      ['a scroll', () => document.dispatchEvent(new Event('scroll'))]
    ];
    for (const [what, putAway] of putAways) {
      it(`${what}: stays away while the pointer moves on the same place, and at a new minute there`, () => {
        putAway();
        expect(get(hoverCardState)).toBeNull();
        move(101, 51);
        vi.advanceTimersByTime(HOVER_DELAY_MS * 3);
        expect(get(hoverCardState)).toBeNull();
        action.update({ name: 'UTC+1 · 14:03', place: 'utc+1' });
        vi.advanceTimersByTime(HOVER_DELAY_MS * 3);
        expect(get(hoverCardState)).toBeNull();
      });
      it(`${what}: comes back on another place`, () => {
        putAway();
        move(300, 50);
        action.update({ name: 'UTC+2 · 15:02', place: 'utc+2' });
        vi.advanceTimersByTime(HOVER_DELAY_MS);
        expect(get(hoverCardState)?.content.name).toBe('UTC+2 · 15:02');
      });
      it(`${what}: comes back after the pointer leaves and comes back`, () => {
        putAway();
        el.dispatchEvent(new Event('pointerleave'));
        move(101, 51);
        vi.advanceTimersByTime(HOVER_DELAY_MS);
        expect(get(hoverCardState)?.content.name).toBe('UTC+1 · 14:02');
      });
    }
    it('without a place, its words are the place', () => {
      action.update({ name: 'UTC+1' });
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
      move(101, 51);
      vi.advanceTimersByTime(HOVER_DELAY_MS * 3);
      expect(get(hoverCardState)).toBeNull();
      action.update({ name: 'UTC+2' });
      vi.advanceTimersByTime(HOVER_DELAY_MS);
      expect(get(hoverCardState)?.content.name).toBe('UTC+2');
    });
  });
  it('placed as every hover label is (placeCard), round a small box at the pointer: below it, else above', () => {
    const box = pointerAnchorBox({ x: 200, y: 100 });
    expect(placeCard(box, { width: 100, height: 30 }, { width: 1000, height: 800 })).toEqual({ left: 150, top: 124, side: 'below' });
    expect(placeCard(pointerAnchorBox({ x: 200, y: 780 }), { width: 100, height: 30 }, { width: 1000, height: 800 }).side).toBe('above');
  });
});

// Review 1, finding 1: the page always keeps room for its scrollbar (app.css, `scrollbar-gutter: stable`), and Chromium's
// documentElement.clientWidth still says the whole window then. Every popup is placed inside the part the page is drawn
// in: the page's own box (which leaves that room out), never the whole window.
describe('visibleView', () => {
  afterEach(() => vi.restoreAllMocks());
  it("the page's own width, without the scrollbar's room, though clientWidth says the whole window", () => {
    vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(1280);
    vi.spyOn(document.documentElement, 'getBoundingClientRect').mockReturnValue({ width: 1265, height: 40 } as DOMRect);
    vi.spyOn(window, 'innerWidth', 'get').mockReturnValue(1280);
    vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(900);
    expect(visibleView()).toEqual({ width: 1265, height: 900 });
    // A card placed against it at the right edge ends 8 px inside the page.
    const p = placeCard({ left: 1250, right: 1260, top: 100, bottom: 120 }, { width: 300, height: 40 }, visibleView());
    expect(p.left + 300).toBe(1265 - 8);
  });
  it('the smaller of the two when the scrollbar itself shows; the window when nothing can be measured', () => {
    vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(1265);
    vi.spyOn(document.documentElement, 'getBoundingClientRect').mockReturnValue({ width: 1280, height: 40 } as DOMRect);
    expect(visibleView().width).toBe(1265);
    vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(0);
    vi.spyOn(document.documentElement, 'getBoundingClientRect').mockReturnValue({ width: 0, height: 0 } as DOMRect);
    vi.spyOn(window, 'innerWidth', 'get').mockReturnValue(1024);
    expect(visibleView().width).toBe(1024);
  });
});
