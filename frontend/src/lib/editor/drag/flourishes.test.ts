import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

import { apply, undo, redo, save } from '#lib/stores/editSession.ts';
import * as api from '#lib/utils/api.ts';
import { get } from 'svelte/store';
import { session } from '#lib/stores/editSession.ts';
import { deleteNodes } from '#lib/editor/treeOps.ts';
import { extractAndDelete } from '#lib/editor/editorActions.ts';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';
import { setLayout, resetEditor, startSession, home, other, tile, p, folder, at } from '#lib/components/editor/editorTestKit.ts';
import {
  setAnimationEnv, resetDropAnimationForTests, cancelDropAnimations, claimFlourish, type AnimationEnv, type AnimationsMode, type Box
} from './dropAnimation';
import {
  playFolderToggle, playDrill, playPageSlide, playEdit, watchEdits, playSavedTick, playStatusPulse, statusChanged, flipFrom,
  playDuplicate, playExtract, startExtract, EXTRACT_MS, EXTRACT_DELETE_MS, SPLIT_MS, PINCH_MS, MEMBRANE_NEUTRAL, membraneOf, playHoverOpen, HOVER_OPEN_MS, HOLD_TO_OPEN_CUE, HOLD_TO_MAKE_FOLDER_CUE,
  UNDO_GLOW_MS, FOLDER_TOGGLE_MS, DRILL_MS, RECEDE_SCALE, PAGE_MS, GLIDE_MS, DELETE_MS, POP_IN_MS, SAVED_MS, PULSE_MS, MAX_ANIMATED
} from './flourishes';

// Visual flourishes on the drop animations' engine. Decoration only: the change is made first,
// the flourish is transform/opacity on what is already drawn. On / Off / Always + reduced motion gate
// them all; the shared cancel stops them all.

class FakeAnim {
  onfinish: (() => void) | null = null;
  oncancel: (() => void) | null = null;
  cancelled = false;
  finish() { this.onfinish?.(); }
  cancel() { this.cancelled = true; this.oncancel?.(); }
}
type Call = { el: HTMLElement; frames: Keyframe[]; opts: KeyframeAnimationOptions; anim: FakeAnim };
let calls: Call[] = [];
let reduced = false;
let frames: FrameRequestCallback[] = [];
const flush = () => {
  const f = frames;
  frames = [];
  f.forEach((cb) => cb(0));
};
/** Boxes by element (what env.measure returns): tests move elements by changing these. */
let boxes = new Map<Element, Box>();

function withAnimations(mode: AnimationsMode | undefined): TreeDashboard[] {
  const d = home();
  if (mode !== undefined) d.display = { stickyBars: false, animatedFolderBackgrounds: false, animations: mode };
  return [d, other()];
}

function env(over: Partial<AnimationEnv> = {}) {
  setAnimationEnv({
    reducedMotion: () => reduced,
    animate: (el, kf, opts) => {
      const anim = new FakeAnim();
      calls.push({ el, frames: kf, opts, anim });
      return anim as unknown as Animation;
    },
    raf: (cb) => {
      frames.push(cb);
      return frames.length;
    },
    measure: (el) => boxes.get(el) ?? { left: 0, top: 0, width: 0, height: 0 },
    ...over
  });
}

/** A drawn node (data-node-id) at `b`, optionally inside `parent`. */
function node(id: string, b: Box, parent: HTMLElement = document.body, attr = 'data-node-id'): HTMLElement {
  const el = document.createElement('div');
  el.setAttribute(attr, id);
  el.textContent = id;
  parent.appendChild(el);
  boxes.set(el, b);
  return el;
}
const B = (left: number, top: number, width = 100, height = 100): Box => ({ left, top, width, height });

function onlyTransformOpacity(kf: Keyframe[]) {
  for (const f of kf) for (const k of Object.keys(f)) expect(['transform', 'opacity', 'offset', 'easing']).toContain(k);
}

beforeEach(() => {
  vi.useFakeTimers();
  resetEditor();
  resetDropAnimationForTests();
  document.body.innerHTML = '';
  calls = [];
  frames = [];
  boxes = new Map();
  reduced = false;
  env();
  setLayout(withAnimations('on'));
});

afterEach(() => {
  resetDropAnimationForTests();
  document.body.innerHTML = '';
  vi.useRealTimers();
});

describe('FLIP', () => {
  it('draws the new box at the old one (centre origin), and is null when nothing moved', () => {
    expect(flipFrom(B(0, 0), B(100, 50))).toBe('translate(-100.000px, -50.000px) scale(1.000, 1.000)');
    expect(flipFrom(B(0, 0, 50, 50), B(0, 0, 100, 200))).toBe('translate(-25.000px, -75.000px) scale(0.500, 0.250)');
    expect(flipFrom(B(10, 10), B(10.4, 10.4))).toBeNull();
  });
});

describe('1. folder open / minimise', () => {
  it('measures before the change and grows the folder from its tile into its open box (~300 ms)', () => {
    const tileEl = node('f', B(0, 0, 100, 100));
    playFolderToggle('d1', 'f', 'open');
    expect(calls).toHaveLength(0); // nothing until the change is drawn
    tileEl.remove();
    const openEl = node('f', B(0, 0, 400, 300));
    flush();
    expect(calls).toHaveLength(1);
    const c = calls[0];
    expect(c.el).toBe(openEl);
    expect(c.opts.duration).toBe(FOLDER_TOGGLE_MS);
    expect(c.frames[0].transform).toBe(flipFrom(B(0, 0, 100, 100), B(0, 0, 400, 300)));
    expect(c.frames[c.frames.length - 1].transform).toBe('none');
    onlyTransformOpacity(c.frames);
    expect(openEl.getAttribute('data-flourish')).toBe('folder-open');
    c.anim.finish();
    expect(openEl.hasAttribute('data-flourish')).toBe(false);
  });

  it('minimise shrinks it back into its tile', () => {
    const openEl = node('f', B(0, 0, 400, 300));
    playFolderToggle('d1', 'f', 'minimise');
    openEl.remove();
    const tileEl = node('f', B(0, 0, 100, 100));
    flush();
    expect(calls[0].el).toBe(tileEl);
    expect(calls[0].frames[0].transform).toBe('translate(150.000px, 100.000px) scale(4.000, 3.000)');
    expect(tileEl.getAttribute('data-flourish')).toBe('folder-minimise');
  });

  it('Off plays nothing; On under reduced motion plays nothing; Always plays even then', () => {
    for (const [mode, red, plays] of [['off', false, false], ['on', true, false], ['always', true, true]] as const) {
      calls = [];
      frames = [];
      document.body.innerHTML = '';
      reduced = red;
      setLayout(withAnimations(mode));
      const a = node('f', B(0, 0));
      playFolderToggle('d1', 'f', 'open');
      a.remove();
      node('f', B(0, 0, 300, 300));
      flush();
      expect(calls.length > 0, `${mode} reduced=${red}`).toBe(plays);
    }
  });
});

describe('guards', () => {
  it('a failing measurement before an open, minimise or drill never stops the change (said, not thrown)', () => {
    env({ findNode: () => { throw new Error('boom'); } });
    expect(() => playFolderToggle('d1', 'f', 'open')).not.toThrow();
    expect(() => playDrill('d1', 'sub', 'top', 'in')).not.toThrow();
    expect(() => playDrill('d1', 'sub', 'top', 'up')).not.toThrow();
    flush();
    expect(calls).toHaveLength(0);
  });

  it('the fallback timer is cleared when a flourish ends', () => {
    const el = document.createElement('span');
    document.body.appendChild(el);
    const before = vi.getTimerCount();
    playStatusPulse('d1', el);
    expect(vi.getTimerCount()).toBe(before + 1);
    calls[0].anim.finish();
    expect(vi.getTimerCount()).toBe(before);
  });
});

describe('2. drill in / up', () => {
  it('in: the inner box zooms forward from its tile and the outer folder recedes slightly, then settles', () => {
    const outer = node('top', B(0, 0, 600, 400));
    const subTile = node('sub', B(20, 60, 100, 100), outer);
    playDrill('d1', 'sub', 'top', 'in');
    subTile.remove();
    const inset = node('sub', B(10, 50, 580, 340), outer);
    flush();
    const zoom = calls.find((c) => c.el === inset)!;
    const recede = calls.find((c) => c.el === outer)!;
    expect(zoom.opts.duration).toBe(DRILL_MS);
    expect(zoom.frames[0].transform).toBe(flipFrom(B(20, 60, 100, 100), B(10, 50, 580, 340)));
    expect(inset.getAttribute('data-flourish')).toBe('drill-in');
    expect(recede.frames.map((f) => f.transform)).toEqual(['scale(1)', `scale(${RECEDE_SCALE})`, 'scale(1)']);
    expect(outer.getAttribute('data-flourish')).toBe('recede');
    [...zoom.frames, ...recede.frames].forEach(() => onlyTransformOpacity(zoom.frames));
    onlyTransformOpacity(recede.frames);
  });

  it('up: the tile shrinks back from the box and the outer folder comes forward; a tile on another page: only the folder', () => {
    const outer = node('top', B(0, 0, 600, 400));
    const inset = node('sub', B(10, 50, 580, 340), outer);
    playDrill('d1', 'sub', 'top', 'up');
    inset.remove();
    const subTile = node('sub', B(20, 60, 100, 100), outer);
    flush();
    const back = calls.find((c) => c.el === subTile)!;
    expect(back.frames[0].transform).toBe(flipFrom(B(10, 50, 580, 340), B(20, 60, 100, 100)));
    expect(subTile.getAttribute('data-flourish')).toBe('drill-up');
    expect(calls.find((c) => c.el === outer)!.frames.map((f) => f.transform)).toEqual([`scale(${RECEDE_SCALE})`, 'scale(1)']);

    calls = [];
    const inset2 = node('sub2', B(10, 50, 580, 340), outer);
    playDrill('d1', 'sub2', 'top', 'up');
    inset2.remove(); // its tile is on another page: not drawn
    flush();
    expect(calls.map((c) => c.el)).toEqual([outer]);
  });

  it('Off: nothing', () => {
    setLayout(withAnimations('off'));
    const outer = node('top', B(0, 0, 600, 400));
    node('sub', B(20, 60), outer);
    playDrill('d1', 'sub', 'top', 'in');
    flush();
    expect(calls).toHaveLength(0);
    expect(frames).toHaveLength(0);
  });
});

describe('3. page change', () => {
  it('next slides in from the right (moving left), previous from the left; ~250 ms; a jump slides once', () => {
    const page = node('f', B(0, 0, 400, 300), document.body, 'data-folder-page-content');
    playPageSlide('d1', 'f', 1);
    flush();
    expect(calls).toHaveLength(1);
    expect(calls[0].el).toBe(page);
    expect(calls[0].opts.duration).toBe(PAGE_MS);
    expect(calls[0].frames[0]).toMatchObject({ transform: 'translateX(200.000px)', opacity: 0 });
    expect(calls[0].frames[1]).toMatchObject({ transform: 'translateX(0px)', opacity: 1 });
    onlyTransformOpacity(calls[0].frames);
    expect(page.getAttribute('data-flourish')).toBe('page');
    playPageSlide('d1', 'f', -1);
    flush();
    expect(calls[1].frames[0].transform).toBe('translateX(-200.000px)');
  });

  it('reduced motion under On: nothing', () => {
    reduced = true;
    node('f', B(0, 0, 400, 300), document.body, 'data-folder-page-content');
    playPageSlide('d1', 'f', 1);
    flush();
    expect(calls).toHaveLength(0);
  });
});

/** The draft with tile `id` moved to `pl` on tab t1. */
const moveTo = (id: string, pl: ReturnType<typeof p>) => (d: TreeDashboard): TreeDashboard => {
  const c = structuredClone(d);
  const n = c.tabs[0].items.find((x) => x.id === id)!;
  // A folder keeps its open box; a tile is placed by its corner (its box is its Size's square).
  (n as { placement: unknown }).placement = n.kind === 'folder' ? pl : { x: pl.x, y: pl.y };
  return c;
};
const addTile = (t: TreeItem) => (d: TreeDashboard): TreeDashboard => {
  const c = structuredClone(d);
  c.tabs[0].items.push(t);
  return c;
};

describe('4, 5, 7. edits: delete, glide, pop-in (and undo / redo)', () => {
  let stop: () => void;
  beforeEach(() => {
    startSession();
    stop = watchEdits();
  });
  afterEach(() => stop());

  it('5. a box changed by an edit glides from its old box (~220 ms); unchanged boxes do not move; the draft changes at once', () => {
    const a = node('a', B(0, 0));
    const b = node('b', B(120, 0));
    expect(apply('Move', moveTo('b', p(6, 0)))).toBe(true);
    expect(calls).toHaveLength(0);
    boxes.set(b, B(360, 0)); // drawn at its new spot
    flush();
    expect(calls).toHaveLength(1);
    expect(calls[0].el).toBe(b);
    expect(calls[0].opts.duration).toBe(GLIDE_MS);
    expect(calls[0].frames[0].transform).toBe('translate(-240.000px, 0.000px) scale(1.000, 1.000)');
    expect(b.getAttribute('data-flourish')).toBe('glide');
    expect(a.hasAttribute('data-flourish')).toBe(false);
  });

  it('undo and redo glide too', () => {
    const b = node('b', B(120, 0));
    apply('Move', moveTo('b', p(6, 0)));
    boxes.set(b, B(360, 0));
    flush();
    calls = [];
    undo();
    boxes.set(b, B(120, 0));
    flush();
    expect(calls[0].frames[0].transform).toBe('translate(240.000px, 0.000px) scale(1.000, 1.000)');
    calls = [];
    redo();
    boxes.set(b, B(360, 0));
    flush();
    expect(calls[0].frames[0].transform).toBe('translate(-240.000px, 0.000px) scale(1.000, 1.000)');
  });

  it('4. a deleted item shrinks and fades as a detached copy (no node ids); its undo pops it back in', () => {
    const a = node('a', B(0, 0));
    apply('Delete', (d) => deleteNodes(d, ['a']));
    const ghost = document.querySelector<HTMLElement>('[data-testid="flourish-ghost"]')!;
    expect(ghost).toBeTruthy();
    expect(ghost.getAttribute('aria-hidden')).toBe('true');
    expect(ghost.querySelector('[data-node-id]')).toBeNull();
    expect(ghost.style.left).toBe('0px');
    a.remove(); // Svelte removes it
    flush();
    const del = calls.find((c) => c.el === ghost)!;
    expect(del.opts.duration).toBe(DELETE_MS);
    expect(del.frames[del.frames.length - 1]).toMatchObject({ opacity: 0 });
    onlyTransformOpacity(del.frames);
    del.anim.finish();
    expect(document.querySelector('[data-testid="flourish-ghost"]')).toBeNull();

    calls = [];
    undo();
    const back = node('a', B(0, 0));
    flush();
    expect(calls).toHaveLength(1);
    expect(calls[0].el).toBe(back);
    expect(calls[0].opts.duration).toBe(POP_IN_MS);
    expect(calls[0].frames.map((f) => f.transform)).toEqual(['scale(0.6)', 'scale(1.05)', 'scale(1)']);
    expect(back.getAttribute('data-flourish')).toBe('pop-in');
  });

  it('7. a new item pops in at its spot', () => {
    apply('Add tile', addTile(tile('n1', at(20, 0))));
    const n1 = node('n1', B(500, 0));
    flush();
    expect(calls.map((c) => c.el)).toEqual([n1]);
    expect(n1.getAttribute('data-flourish')).toBe('pop-in');
  });

  it('the dropped / claimed item keeps its own animation: the glide and pop-in skip it', () => {
    const a = node('a', B(0, 0));
    const b = node('b', B(120, 0));
    claimFlourish(['b']);
    apply('Move', (d) => moveTo('a', p(10, 0))(moveTo('b', p(6, 0))(d)));
    boxes.set(a, B(240, 0));
    boxes.set(b, B(360, 0));
    flush();
    expect(calls.map((c) => c.el)).toEqual([a]);
  });

  it('an item inside a moving folder moves with it (never two transforms at once)', () => {
    const f = node('f1', B(0, 200, 400, 300));
    const x = node('x', B(10, 250), f);
    apply('Move', moveTo('f1', p(0, 4, 8, 6)));
    boxes.set(f, B(0, 300, 400, 300));
    boxes.set(x, B(10, 350));
    flush();
    expect(calls.map((c) => c.el)).toEqual([f]);
  });

  it(`Tenet 4: at most ${MAX_ANIMATED} items animate for one edit; the rest snap`, () => {
    const many = Array.from({ length: 60 }, (_, i) => tile(`m${i}`, at(0, 10 + i * 2)));
    const els = many.map((t, i) => node(t.id, B(0, 100 + i * 10, 50, 10)));
    apply('Add many', (d) => { const c = structuredClone(d); c.tabs[0].items.push(...many); return c; });
    flush();
    calls = [];
    apply('Shift all', (d) => {
      const c = structuredClone(d);
      for (const n of c.tabs[0].items) if (n.id.startsWith('m')) (n.placement as { x: number }).x = 4;
      return c;
    });
    els.forEach((el, i) => boxes.set(el, B(200, 100 + i * 10, 50, 10)));
    flush();
    expect(calls).toHaveLength(MAX_ANIMATED);
  });

  it('Off and On under reduced motion: nothing is measured, copied or animated', () => {
    for (const [mode, red] of [['off', false], ['on', true]] as const) {
      reduced = red;
      setLayout(withAnimations(mode));
      const a = node('a', B(0, 0));
      apply('Delete', (d) => deleteNodes(d, ['a']));
      flush();
      expect(document.querySelector('[data-testid="flourish-ghost"]')).toBeNull();
      expect(calls).toHaveLength(0);
      a.remove();
      undo();
    }
  });

  it('the shared cancel (drag start, navigation) and a setting change stop it at once, leaving nothing behind', () => {
    const b = node('b', B(120, 0));
    const a = node('a', B(0, 0));
    apply('Delete a, move b', (d) => moveTo('b', p(6, 0))(deleteNodes(d, ['a'])));
    a.remove();
    boxes.set(b, B(360, 0));
    flush();
    expect(calls.length).toBe(2);
    cancelDropAnimations();
    expect(calls.every((c) => c.anim.cancelled)).toBe(true);
    expect(b.hasAttribute('data-flourish')).toBe(false);
    expect(document.querySelector('[data-testid="flourish-ghost"]')).toBeNull();

    calls = [];
    undo();
    boxes.set(b, B(120, 0));
    node('a', B(0, 0));
    flush();
    expect(calls.length).toBeGreaterThan(0);
    setLayout(withAnimations('off'));
    expect(calls.every((c) => c.anim.cancelled)).toBe(true);
  });

  it('an edit interrupted before its frame (a drag starts at once) never starts later, and leaves no copy', () => {
    const a = node('a', B(0, 0));
    const b = node('b', B(120, 0));
    apply('Delete a, move b', (d) => moveTo('b', p(6, 0))(deleteNodes(d, ['a'])));
    expect(document.querySelector('[data-testid="flourish-ghost"]')).toBeTruthy();
    cancelDropAnimations();
    expect(document.querySelector('[data-testid="flourish-ghost"]')).toBeNull();
    a.remove();
    boxes.set(b, B(360, 0));
    flush();
    expect(calls).toHaveLength(0);
  });

  it('a folder toggle interrupted before its frame never starts', () => {
    const t = node('f', B(0, 0));
    playFolderToggle('d1', 'f', 'open');
    cancelDropAnimations();
    t.remove();
    node('f', B(0, 0, 400, 300));
    flush();
    expect(calls).toHaveLength(0);
  });

  it('a save that brings back the same layout (the server\'s copy) never snaps a running glide', async () => {
    const b = node('b', B(120, 0));
    apply('Move', moveTo('b', p(6, 0)));
    boxes.set(b, B(360, 0));
    flush();
    const glide = calls[0];
    expect(glide.el).toBe(b);
    // The server's normalised copy: the same layout, one field filled in (so a new object, not the draft).
    const stored = { ...structuredClone(get(session)!.draft), revision: 6 };
    (stored.tabs[0].items[0] as unknown as Record<string, unknown>).textOpacity = 1;
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 6, layout: { dashboards: [stored, other()] } } as never);
    expect(await save()).toBe('saved');
    expect(get(session)!.draft).not.toBe(stored); // the draft was replaced by a copy of the stored layout
    flush();
    expect(glide.anim.cancelled, 'the glide keeps running').toBe(false);
    expect(calls).toHaveLength(1);
  });

  it('a new edit stops the last one first, so it measures resting boxes', () => {
    const b = node('b', B(120, 0));
    apply('Move', moveTo('b', p(6, 0)));
    boxes.set(b, B(360, 0));
    flush();
    const first = calls[0];
    apply('Move', moveTo('b', p(10, 0)));
    expect(first.anim.cancelled).toBe(true);
  });

  it('playEdit never throws on a failing browser call (the edit is already made)', () => {
    env({ drawnNodes: () => { throw new Error('boom'); } });
    expect(() => apply('Move', moveTo('b', p(6, 0)))).not.toThrow();
    expect(() => playEdit('d1', home(), home())).toThrow(); // direct call surfaces it; the watcher catches it
  });
});

describe('15. undo / redo show what changed', () => {
  let stop: () => void;
  beforeEach(() => {
    startSession();
    stop = watchEdits();
  });
  afterEach(() => stop());

  /** A drawn tile with its face (data-item-face, positioned, as the tile's button is). */
  function tileNode(id: string, b: Box, parent?: HTMLElement): { el: HTMLElement; face: HTMLElement } {
    const el = node(id, b, parent);
    const face = document.createElement('button');
    face.setAttribute('data-item-face', '');
    face.style.position = 'relative';
    el.appendChild(face);
    return { el, face };
  }
  const glows = () => calls.filter((c) => c.el.getAttribute('data-testid') === 'flourish-glow');
  const rename = (id: string, name: string) => (d: TreeDashboard): TreeDashboard => {
    const c = structuredClone(d);
    const n = c.tabs[0].items.find((x) => x.id === id)! as { name?: string };
    n.name = name;
    return c;
  };

  it('an edit itself never glows; its Undo glows what it changed (1.5 s, opacity only), nothing else', () => {
    const a = tileNode('a', B(0, 0));
    const b = tileNode('b', B(120, 0));
    apply('Move', moveTo('b', p(6, 0)));
    boxes.set(b.el, B(360, 0));
    flush();
    expect(glows()).toEqual([]);
    calls = [];
    undo();
    boxes.set(b.el, B(120, 0));
    flush();
    expect(glows()).toHaveLength(1);
    const g = glows()[0];
    expect(g.el.parentElement).toBe(b.face);
    expect(g.el.getAttribute('aria-hidden')).toBe('true');
    expect(g.el.hasAttribute('data-node-id')).toBe(false);
    expect(g.opts.duration).toBe(UNDO_GLOW_MS);
    expect(g.frames.map((f) => f.opacity)).toEqual([0, 1, 1, 0]); // in, held, out
    onlyTransformOpacity(g.frames);
    expect(a.face.querySelector('[data-testid="flourish-glow"]')).toBeNull();
    // The glide still plays as before.
    expect(calls.some((c) => c.el === b.el && String(c.frames[0].transform).startsWith('translate'))).toBe(true);
    calls.forEach((c) => c.anim.finish());
    expect(document.querySelector('[data-testid="flourish-glow"]')).toBeNull();
  });

  it('Redo glows too, and a change that moves nothing (a new name) glows', () => {
    const t = tileNode('a', B(0, 0));
    apply('Rename', rename('a', 'Renamed'));
    flush();
    calls = [];
    undo();
    flush();
    expect(glows().map((g) => g.el.parentElement)).toEqual([t.face]);
    calls = [];
    redo();
    flush();
    expect(glows().map((g) => g.el.parentElement)).toEqual([t.face]);
  });

  describe('a change inside a folder (A26-2)', () => {
    /** f1 holds a folder g, which holds x and y: all drawn, f1 and g with their items inside. */
    function drawn(): void {
      const [d, o] = withAnimations('on');
      const f1 = d.tabs[0].items.find((n) => n.id === 'f1') as { folder: { items: TreeItem[] } };
      f1.folder.items = [folder('g', undefined, [tile('x'), tile('y2')]), tile('z')];
      resetEditor();
      setLayout([d, o]);
      startSession('d1');
      const f = tileNode('f1', B(0, 200, 400, 400));
      const g = tileNode('g', B(10, 210, 200, 200), f.el);
      tileNode('x', B(20, 220, 50, 50), g.el);
      tileNode('y2', B(80, 220, 50, 50), g.el);
    }
    const inG = (change: (items: TreeItem[]) => TreeItem[]) => (d: TreeDashboard): TreeDashboard => {
      const c = structuredClone(d);
      const f = c.tabs[0].items.find((n) => n.id === 'f1') as { folder: { items: TreeItem[] } };
      const g = f.folder.items[0] as unknown as { folder: { items: TreeItem[] } };
      g.folder.items = change(g.folder.items);
      return c;
    };
    const glowing = (): (string | null | undefined)[] => {
      flush();
      calls = [];
      undo();
      flush();
      return glows().map((g) => g.el.closest('[data-node-id]')?.getAttribute('data-node-id'));
    };

    it("a tile's new name: the tile alone glows, not the folders around it", () => {
      drawn();
      apply('Rename', inG((items) => items.map((n) => (n.id === 'x' ? { ...n, name: 'Renamed' } : n))));
      expect(glowing()).toEqual(['x']);
    });

    it('a new order inside a folder: that folder alone glows, as the order is its own, not the folder around it', () => {
      drawn();
      apply('Move', inG((items) => [...items].reverse()));
      expect(glowing()).toEqual(['g']);
    });
  });

  it('an item off screen, or not drawn (another tab), shows nothing', () => {
    tileNode('a', B(0, 5000)); // scrolled far out of view
    apply('Rename', rename('a', 'Renamed'));
    flush();
    calls = [];
    undo();
    flush();
    expect(glows()).toEqual([]);
    // Not drawn at all: nothing to glow, nothing breaks.
    document.body.innerHTML = '';
    redo();
    flush();
    expect(glows()).toEqual([]);
  });

  it('reduced motion: nothing glows', () => {
    tileNode('a', B(0, 0));
    apply('Rename', rename('a', 'Renamed'));
    flush();
    reduced = true;
    calls = [];
    undo();
    flush();
    expect(calls).toEqual([]);
    expect(document.querySelector('[data-testid="flourish-glow"]')).toBeNull();
  });
});

describe('6. saved tick', () => {
  it('plays on the tick (~900 ms, transform/opacity) and not when animations are off', () => {
    const el = document.createElement('span');
    document.body.appendChild(el);
    expect(playSavedTick('d1', el)).toBe(true);
    expect(calls[0].opts.duration).toBe(SAVED_MS);
    expect(el.getAttribute('data-flourish')).toBe('saved');
    onlyTransformOpacity(calls[0].frames);
    expect(calls[0].frames[0].opacity).toBe(0);
    expect(calls[0].frames[calls[0].frames.length - 1].opacity).toBe(0);
    setLayout(withAnimations('off'));
    expect(el.hasAttribute('data-flourish')).toBe(false); // the setting change stopped it
    expect(playSavedTick('d1', el)).toBe(false);
    expect(playSavedTick(undefined, el)).toBe(false);
  });
});

describe('9. status change pulse', () => {
  it('a change is from one real result to another: never the first result, "checking" or "off"', () => {
    expect(statusChanged(undefined, 'up')).toBe(false);
    expect(statusChanged('loading', 'up')).toBe(false);
    expect(statusChanged('up', 'up')).toBe(false);
    expect(statusChanged('up', 'down')).toBe(true);
    expect(statusChanged('down', 'up')).toBe(true);
    expect(statusChanged('up', 'error')).toBe(true);
    expect(statusChanged('disabled', 'up')).toBe(false);
    expect(statusChanged('up', 'disabled')).toBe(false);
    // "unknown" is no result: a failed first fetch (or a first-ever probe) then a real one is not a change.
    expect(statusChanged('unknown', 'up')).toBe(false);
    expect(statusChanged('up', 'unknown')).toBe(false);
    expect(statusChanged('unknown', 'down')).toBe(false);
  });

  it('pulses twice (two peaks), then settles; nothing under Off or reduced motion; Always plays', () => {
    const el = document.createElement('span');
    document.body.appendChild(el);
    expect(playStatusPulse('d1', el)).toBe(true);
    const tf = calls[0].frames.map((f) => f.transform);
    expect(tf.filter((t) => t !== 'scale(1)')).toHaveLength(2);
    expect(tf[tf.length - 1]).toBe('scale(1)');
    expect(calls[0].opts.duration).toBe(PULSE_MS);
    onlyTransformOpacity(calls[0].frames);
    reduced = true;
    expect(playStatusPulse('d1', el)).toBe(false);
    setLayout(withAnimations('always'));
    expect(playStatusPulse('d1', el)).toBe(true);
    setLayout(withAnimations('off'));
    expect(playStatusPulse('d1', el)).toBe(false);
  });
});

// Batch T part 4: Duplicate is "a cell splitting". Batch M: cell division, as the approved prototype.
describe('8. duplicate: cell division', () => {
  let stop: () => void;
  beforeEach(() => {
    startSession();
    stop = watchEdits();
  });
  afterEach(() => stop());

  /** The duplicate as the editor makes it: the draft gains the copy, then playDuplicate (before the redraw). */
  function duplicateDrawn(at: Box | null, reveal = vi.fn(), make: (id: string, b: Box) => HTMLElement = node) {
    apply('Duplicate', addTile(tile('copy', { x: 40, y: 0 })));
    playDuplicate('d1', 'a', 'copy', { reveal });
    const copy = at ? make('copy', at) : null;
    return { reveal, copy };
  }
  /** A tile as Entry draws it: its face (the outline, 12 px corners) and its surface (the drawn background). */
  function tileNode(id: string, b: Box, bg: string | null = 'background-color: rgb(10, 20, 30); opacity: 0.8', rest = ''): HTMLElement {
    const el = node(id, b);
    const surface = bg === null ? '' : `<span data-item-surface="${rest}" style="${bg}"></span>`;
    el.innerHTML = `<div class="entry-container"><button data-item-face style="border-radius: 12px">${surface}${id}</button></div>`;
    return el;
  }
  const faceIn = (el: HTMLElement) => el.querySelector<HTMLElement>('[data-item-face]')!;
  const bridge = () => document.querySelector<HTMLElement>('[data-testid="flourish-bridge"]');
  const isTransform = (c: Call) => c.frames.some((f) => f.transform !== undefined) && c.el.getAttribute('data-testid') !== 'flourish-bridge';
  const at = (c: Call, offset: number) => c.frames.find((f) => f.offset === offset)!;

  it('the original rounds up, the copy (whole, on it) parts from it along the line, a membrane joins them, pinches and snaps; the copy goes to its slot (2 s)', () => {
    const a = tileNode('a', B(0, 0));
    const { reveal, copy } = duplicateDrawn(B(200, 0), vi.fn(), tileNode);
    expect(calls).toHaveLength(0); // nothing until the copy is drawn
    expect(bridge()).toBeNull();
    flush();
    const br = bridge()!;
    // Only the division: the edit's pop-in skips the copy and the original.
    expect(calls.map((c) => c.el)).toEqual([a, copy, faceIn(a), faceIn(copy!), br]);
    expect(SPLIT_MS).toBe(2000);
    for (const c of calls) expect(c.opts.duration).toBe(SPLIT_MS);
    const [o, cp, of, cf, b] = calls;
    onlyTransformOpacity(b.frames);
    // The item itself: transform, plus its own corners (the selection outline) rounding with its face.
    for (const c of [o, cp]) {
      for (const f of c.frames) for (const k of Object.keys(f)) expect(['transform', 'borderRadius', 'offset', 'easing']).toContain(k);
      expect(c.frames[0].borderRadius).toBe(c.frames[c.frames.length - 1].borderRadius); // its own corners, before and after
      expect(at(c, 0.18).borderRadius).toBe('50%');
    }
    expect(o.frames[o.frames.length - 1].transform).toBe('none');
    expect(cp.frames[cp.frames.length - 1].transform).toBe('none');
    // 0–18 %: rounds up like a cell (both faces: 50 %, back to their own 12 px corners at the end).
    for (const f of [of, cf]) {
      for (const k of f.frames) for (const key of Object.keys(k)) expect(['borderRadius', 'offset', 'easing']).toContain(key);
      expect(f.frames[0].borderRadius).toBe('12px');
      expect(at(f, 0.18).borderRadius).toBe('50%');
      expect(at(f, 0.66).borderRadius).toBe('50%');
      expect(f.frames[f.frames.length - 1].borderRadius).toBe('12px');
    }
    expect(at(o, 0.18).transform).toMatch(/scale\(1\.04\)/);
    // The copy is whole from the start, exactly on the original: no fade.
    expect(cp.frames.every((f) => f.opacity === undefined)).toBe(true);
    expect(cp.frames[0].transform).toBe('translate(-200.000px, 0.000px) scale(1.000, 1.000)');
    // 18–42 %: they part a little along the line to the slot (half = 32 px): one peanut-shaped body.
    expect(String(at(o, 0.42).transform)).toMatch(/^translate\(-8\.000px, 0\.000px\)/);
    expect(String(at(cp, 0.42).transform)).toMatch(/^translate\(-160\.000px, 0\.000px\)/);
    expect(String(at(cp, 0.66).transform)).toMatch(/^translate\(-145\.600px, 0\.000px\)/);
    // 66–100 %: the copy travels on to its slot with the small capped overshoot.
    expect(String(at(cp, 0.86).transform)).toMatch(/^translate\(12\.000px, 0\.000px\)/);
    // The membrane: in an overlay of its own on <body> (fixed, never inside the dashboard's elements), the
    // tile's own background (colour and fade); spanning the centres of the two cells while joined
    // (1.625 halves = 52 px), centred on the original, as thick as the tile. Two halves, each with its own
    // cell cut out (a hole a little larger than the cell), so it fills only the waist, never over a cell.
    expect(br.parentElement).toBe(document.body);
    expect(br.style.position).toBe('fixed');
    expect(br.getAttribute('aria-hidden')).toBe('true');
    expect(br.hasAttribute('inert')).toBe(true);
    expect(br.style.pointerEvents).toBe('none');
    expect(br.getAttribute('data-membrane')).toBe('own');
    expect(parseFloat(br.style.width)).toBeCloseTo(52, 3);
    expect(parseFloat(br.style.height)).toBeCloseTo(100, 3);
    expect(parseFloat(br.style.left)).toBeCloseTo(24, 3);
    expect(parseFloat(br.style.top)).toBeCloseTo(0, 3);
    const halves = Array.from(br.querySelectorAll<HTMLElement>('[data-membrane-half]'));
    expect(halves.map((h) => h.getAttribute('data-membrane-half'))).toEqual(['left', 'right']);
    for (const h of halves) {
      expect(h.style.backgroundColor).toBe('rgb(10, 20, 30)');
      const side = h.getAttribute('data-membrane-half') === 'left' ? '0%' : '100%';
      // The hole: the cell's own radii (50 px), 4 % larger, centred on its cell (the half's outer end).
      expect(h.getAttribute('style')).toContain(`radial-gradient(52.000px 52.000px at ${side} 50%, transparent 99%, rgb(0, 0, 0) 100%)`);
    }
    expect(b.frames[0].opacity).toBe(0);
    expect(at(b, 0.36).opacity).toBe(0);
    expect(at(b, 0.42)).toMatchObject({ opacity: 0.8 });
    // Centred between the two cells: at 42 % they are at -8 and +40 px, so the middle is +16 px.
    expect(String(at(b, 0.42).transform)).toBe('translate(16.000px, 0.000px) rotate(0.000deg)');
    expect(at(b, 0.58).opacity).toBe(0);
    expect(br.hasAttribute('data-flourish')).toBe(false); // a ghost, never mistaken for an item
    expect(a.getAttribute('data-flourish')).toBe('split');
    expect(copy!.getAttribute('data-flourish')).toBe('split');
    expect(reveal).toHaveBeenCalledTimes(1);
    for (const c of calls) c.anim.finish();
    // Nothing is left transformed or marked, and the membrane is gone.
    expect(bridge()).toBeNull();
    expect(document.querySelector('[data-flourish]')).toBeNull();
    expect(calls.every((c) => c.anim.cancelled)).toBe(true);
  });

  it('a copy below divides vertically: the membrane turns along the line, as thick as the tile is wide', () => {
    tileNode('a', B(0, 0, 100, 60));
    duplicateDrawn(B(0, 300, 100, 60), vi.fn(), tileNode);
    flush();
    const [o, cp] = calls.filter(isTransform);
    // half = 60 * 0.32 = 19.2 px
    expect(String(at(o, 0.42).transform)).toMatch(/^translate\(0\.000px, -4\.800px\) scale\(0\.980, 1\.020\)/);
    expect(String(at(cp, 0.42).transform)).toMatch(/^translate\(0\.000px, -276\.000px\)/);
    const br = bridge()!;
    expect(parseFloat(br.style.height)).toBeCloseTo(100, 3);
    expect(parseFloat(br.style.width)).toBeCloseTo(31.2, 3);
    const b = calls.find((c) => c.el === br)!;
    expect(String(at(b, 0.42).transform)).toMatch(/rotate\(90\.000deg\)/);
  });

  it('any direction (the next row, a different size): along the line to the slot, the copy at the original\'s size', () => {
    tileNode('a', B(300, 0));
    duplicateDrawn(B(0, 200, 200, 100), vi.fn(), tileNode);
    flush();
    const [, cp] = calls.filter(isTransform);
    // On the original, at its size: scaled to half its own width.
    expect(cp.frames[0].transform).toBe('translate(250.000px, -200.000px) scale(0.500, 1.000)');
    const d = Math.hypot(-250, 200);
    const k = 32 * 1.25; // half * 1.25 along the unit line
    const m = /^translate\((-?[\d.]+)px, (-?[\d.]+)px\)/.exec(String(at(cp, 0.42).transform))!;
    expect(Number(m[1])).toBeCloseTo(250 + (-250 / d) * k, 2);
    expect(Number(m[2])).toBeCloseTo(-200 + (200 / d) * k, 2);
    const b = calls.find((c) => c.el === bridge())!;
    const deg = (Math.atan2(200, -250) * 180) / Math.PI;
    expect(String(at(b, 0.42).transform)).toContain(`rotate(${deg.toFixed(3)}deg)`);
  });

  it('an open folder (no face) never rounds into an ellipse: it keeps its own corners, and there is no membrane', () => {
    const a = node('a', B(0, 0, 300, 200));
    const { copy } = duplicateDrawn(B(400, 0, 300, 200));
    flush();
    expect(calls.map((c) => c.el)).toEqual([a, copy]);
    for (const c of calls) {
      onlyTransformOpacity(c.frames);
      expect(c.frames.some((f) => f.borderRadius !== undefined)).toBe(false);
    }
    expect(bridge()).toBeNull();
    expect(String(calls[1].frames[calls[1].frames.length - 2].transform)).toMatch(/^translate\(16\.000px, 0\.000px\)/); // still divides and travels
  });

  it('the membrane colour: its resting colour; a picture or gradient, or no surface found, gives the neutral membrane; a see-through surface a faint one', () => {
    const run1 = (bg: string | null, rest = '') => {
      document.body.innerHTML = '';
      calls = [];
      const make = (id: string, b: Box) => tileNode(id, b, bg, rest);
      make('a', B(0, 0));
      duplicateDrawn(B(200, 0), vi.fn(), make);
      flush();
      const br = bridge()!;
      const b = calls.find((c) => c.el === br)!;
      const r = { kind: br.getAttribute('data-membrane'), colour: br.querySelector<HTMLElement>('[data-membrane-half]')!.style.backgroundColor, peak: at(b, 0.42).opacity };
      for (const c of calls) c.anim.finish();
      return r;
    };
    expect(run1('background-color: rgb(1, 2, 3)')).toEqual({ kind: 'own', colour: 'rgb(1, 2, 3)', peak: 1 });
    expect(run1('background-image: url(x.png); background-color: rgb(1, 2, 3)')).toMatchObject({ kind: 'neutral', peak: 1 });
    expect(run1('background-image: linear-gradient(red, blue)')).toMatchObject({ kind: 'neutral' });
    expect(run1(null)).toMatchObject({ kind: 'neutral', peak: 1 });
    expect(run1('background-color: rgb(1, 2, 3); opacity: 0')).toMatchObject({ kind: 'neutral', peak: 0.5 });
    expect(MEMBRANE_NEUTRAL).toMatch(/^var\(--/);
    // Its resting colour when the surface says it, never what is drawn now (a hovered tile's hover colour).
    expect(run1('background-color: rgb(9, 9, 9)', 'rgb(5, 6, 7)')).toEqual({ kind: 'own', colour: 'rgb(5, 6, 7)', peak: 1 });
    // A nested item's surface is never the folder's: an open folder with no surface of its own is neutral.
    document.body.innerHTML = '';
    const f = node('f', B(0, 0));
    f.appendChild(tileNode('inner', B(10, 10), 'background-color: rgb(9, 9, 9)'));
    expect(membraneOf(f)).toMatchObject({ own: false });
  });

  it('the membrane is removed however it ends: a drag (the shared cancel) mid-division, or Off', () => {
    tileNode('a', B(0, 0));
    duplicateDrawn(B(200, 0), vi.fn(), tileNode);
    flush();
    expect(bridge()).not.toBeNull();
    cancelDropAnimations();
    expect(bridge()).toBeNull();
    expect(calls.every((c) => c.anim.cancelled)).toBe(true);
    expect(document.querySelector('[data-flourish]')).toBeNull();

    document.body.innerHTML = '';
    calls = [];
    tileNode('a', B(0, 0));
    duplicateDrawn(B(200, 0), vi.fn(), tileNode);
    flush();
    expect(bridge()).not.toBeNull();
    setLayout(withAnimations('off'));
    expect(bridge()).toBeNull();
  });

  it('the copy on another page: the original rounds up and pinches, then the page turns (only if it changed, the way it went)', () => {
    const a = tileNode('a', B(0, 0));
    let page = 0;
    const reveal = vi.fn(() => { page = 2; });
    apply('Duplicate', addTile(tile('copy', { x: 40, y: 0 })));
    playDuplicate('d1', 'a', 'copy', { reveal, folderId: 'f', pageOf: () => page });
    flush(); // the copy is not drawn (another page)
    expect(calls.map((c) => c.el)).toEqual([a, faceIn(a)]);
    expect(calls.every((c) => c.opts.duration === PINCH_MS)).toBe(true);
    expect(a.getAttribute('data-flourish')).toBe('pinch');
    expect(calls[0].frames.every((f) => f.opacity === undefined)).toBe(true);
    expect(calls[1].frames.some((f) => f.borderRadius === '50%')).toBe(true);
    expect(calls[1].frames[calls[1].frames.length - 1].borderRadius).toBe('12px');
    expect(bridge()).toBeNull(); // no membrane: there is no copy in view
    expect(reveal).not.toHaveBeenCalled(); // the page waits for the pinch
    calls[0].anim.finish();
    expect(reveal).not.toHaveBeenCalled();
    calls[1].anim.finish();
    expect(reveal).toHaveBeenCalledTimes(1);
    expect(a.hasAttribute('data-flourish')).toBe(false);
    // The page turns forward (it went 0 → 2): it comes in from the right.
    node('f', B(0, 0, 400, 300), document.body, 'data-folder-page-content');
    flush();
    const slide = calls[calls.length - 1];
    expect(slide.opts.duration).toBe(PAGE_MS);
    expect(String(slide.frames[0].transform)).toMatch(/^translateX\(200\.000px\)/);
  });

  const finishAll = () => calls.forEach((c) => c.anim.finish());

  it('a page that went back slides in from the left; an unchanged page does not slide', () => {
    node('a', B(0, 0));
    node('f', B(0, 0, 400, 300), document.body, 'data-folder-page-content');
    let page = 3;
    playDuplicate('d1', 'a', 'copy', { reveal: () => { page = 1; }, folderId: 'f', pageOf: () => page });
    flush();
    finishAll();
    flush();
    expect(String(calls[calls.length - 1].frames[0].transform)).toMatch(/^translateX\(-200\.000px\)/);

    calls = [];
    page = 1;
    playDuplicate('d1', 'a', 'copy', { reveal: () => {}, folderId: 'f', pageOf: () => page });
    flush();
    finishAll();
    flush();
    expect(calls).toHaveLength(1); // the pinch only (no face: its corners stay)
  });

  it('a copy merely scrolled out of view: it is shown at once and the original pinches; no page turn, no membrane', () => {
    const a = node('a', B(0, 0));
    node('f', B(0, 0, 400, 300), document.body, 'data-folder-page-content');
    const reveal = vi.fn();
    playDuplicate('d1', 'a', 'copy', { reveal, folderId: 'f', pageOf: () => 0 });
    node('copy', B(0, 5000));
    flush();
    expect(reveal).toHaveBeenCalledTimes(1);
    expect(calls.map((c) => c.el)).toEqual([a]);
    expect(a.getAttribute('data-flourish')).toBe('pinch');
    expect(bridge()).toBeNull();
    finishAll();
    flush();
    expect(calls).toHaveLength(1);
  });

  it('a drag starting during the pinch shows the copy at once, with no page turn mid-drag', () => {
    node('a', B(0, 0));
    node('f', B(0, 0, 400, 300), document.body, 'data-folder-page-content');
    let page = 0;
    const reveal = vi.fn(() => { page = 1; });
    playDuplicate('d1', 'a', 'copy', { reveal, folderId: 'f', pageOf: () => page });
    flush(); // pinch running
    expect(reveal).not.toHaveBeenCalled();
    cancelDropAnimations(); // what a drag start does
    expect(reveal).toHaveBeenCalledTimes(1);
    flush();
    flush();
    expect(calls).toHaveLength(1); // no page slide
    expect(calls.every((c) => c.anim.cancelled)).toBe(true);
  });

  it('Off or reduced motion: nothing plays and the copy just appears (its page shown at once)', () => {
    node('a', B(0, 0));
    setLayout(withAnimations('off'));
    startSession();
    const r1 = vi.fn();
    playDuplicate('d1', 'a', 'copy', { reveal: r1 });
    expect(r1).toHaveBeenCalledTimes(1);
    setLayout(withAnimations('on'));
    startSession();
    reduced = true;
    const r2 = vi.fn();
    playDuplicate('d1', 'a', 'copy', { reveal: r2 });
    node('copy', B(200, 0));
    expect(r2).toHaveBeenCalledTimes(1);
    flush();
    expect(calls).toHaveLength(0);
    expect(bridge()).toBeNull();
  });

  it('never blocks: the shared cancel before the frame or mid-pinch still shows the copy once', () => {
    node('a', B(0, 0));
    const r1 = vi.fn();
    playDuplicate('d1', 'a', 'copy', { reveal: r1 });
    cancelDropAnimations();
    flush();
    expect(r1).toHaveBeenCalledTimes(1);
    expect(calls).toHaveLength(0);

    const r2 = vi.fn();
    playDuplicate('d1', 'a', 'copy', { reveal: r2 });
    flush(); // pinch (copy not drawn)
    cancelDropAnimations();
    expect(r2).toHaveBeenCalledTimes(1);
    expect(calls[0].anim.cancelled).toBe(true);
  });

  it('the original not drawn: nothing plays, the copy is shown', () => {
    const reveal = vi.fn();
    playDuplicate('d1', 'gone', 'copy', { reveal });
    flush();
    expect(calls).toHaveLength(0);
    expect(reveal).toHaveBeenCalledTimes(1);
  });
});

describe('10. a folder a drag opened by holding over it (Task 6)', () => {
  it('the cues say what holding does: "Hold to open" a folder, "Hold to make a folder" on a tile', () => {
    expect(HOLD_TO_OPEN_CUE).toBe('Hold to open');
    expect(HOLD_TO_MAKE_FOLDER_CUE).toBe('Hold to make a folder');
  });

  it('it fades in where it opened, opacity only (never a transform: the drop target is never moved), once drawn', () => {
    const el = node('S', B(0, 0, 400, 300));
    playHoverOpen('d1', 'S');
    expect(calls).toHaveLength(0); // on the next frame, once it is drawn open
    flush();
    expect(calls).toHaveLength(1);
    const c = calls[0];
    expect(c.el).toBe(el);
    expect(c.opts.duration).toBe(HOVER_OPEN_MS);
    expect(HOVER_OPEN_MS).toBeGreaterThanOrEqual(1500);
    for (const f of c.frames) expect(Object.keys(f).filter((k) => k !== 'offset' && k !== 'easing')).toEqual(['opacity']);
    expect(el.getAttribute('data-flourish')).toBe('hover-open');
    cancelDropAnimations();
    expect(c.anim.cancelled).toBe(true);
    expect(el.hasAttribute('data-flourish')).toBe(false);
  });

  it('gated like every flourish: Off (or reduced motion with On) plays nothing', () => {
    node('S', B(0, 0, 400, 300));
    setLayout(withAnimations('off'));
    playHoverOpen('d1', 'S');
    flush();
    expect(calls).toHaveLength(0);
    setLayout(withAnimations('on'));
    reduced = true;
    playHoverOpen('d1', 'S');
    flush();
    expect(calls).toHaveLength(0);
  });
});

describe('11. extract and delete', () => {
  function drawn() {
    const f = node('f', B(0, 0, 300, 300));
    const x = node('x', B(10, 40, 100, 100), f);
    const y = node('y', B(120, 40, 100, 100), f);
    return { f, x, y };
  }

  it('items fly together (one timing) to where they now are, then the emptied shell shrinks and fades; total under about 0.8 s', () => {
    const { f } = drawn();
    const start = startExtract('d1', 'f', ['x', 'y']);
    expect(start).not.toBeNull();
    // the redraw: the folder is gone, the items are on the tab
    f.remove();
    const nx = node('x', B(400, 0, 100, 100));
    const ny = node('y', B(500, 0, 100, 100));
    playExtract(start);
    expect(calls).toHaveLength(0); // nothing until drawn
    flush();
    const flights = calls.filter((c) => c.opts.duration === EXTRACT_MS && c.el.getAttribute('data-testid') === 'flourish-ghost');
    expect(flights).toHaveLength(2);
    expect(new Set(flights.map((c) => `${c.opts.duration}|${c.opts.easing}`)).size).toBe(1);
    expect(flights[0].frames[1].transform).toBe(flipFrom(B(400, 0, 100, 100), B(10, 40, 100, 100)));
    const shell = calls.find((c) => c.opts.duration === EXTRACT_DELETE_MS)!;
    expect(shell.opts.delay).toBe(EXTRACT_MS);
    expect(EXTRACT_MS + EXTRACT_DELETE_MS).toBeLessThanOrEqual(800);
    // the real items wait hidden while their copies fly
    expect(calls.filter((c) => c.el === nx || c.el === ny).every((c) => c.frames.every((fr) => fr.opacity === 0))).toBe(true);
    onlyTransformOpacity(calls.flatMap((c) => c.frames).map((fr) => fr));
    calls.forEach((c) => c.anim.finish());
    expect(document.querySelectorAll('[data-testid="flourish-ghost"]')).toHaveLength(0);
  });

  it('a deleted item that has its own animation (claimed) gets no second delete copy from the edit', () => {
    startSession();
    const stop = watchEdits();
    node('b', B(0, 0));
    claimFlourish(['b']);
    apply('Take everything out, then delete folder', (d) => deleteNodes(d, ['b']));
    expect(document.querySelectorAll('[data-testid="flourish-ghost"]')).toHaveLength(0);
    stop();
  });

  it('is skipped under reduced motion: no start, nothing played', () => {
    drawn();
    reduced = true;
    const start = startExtract('d1', 'f', ['x', 'y']);
    expect(start).toBeNull();
    playExtract(start);
    flush();
    expect(calls).toHaveLength(0);
    expect(document.querySelectorAll('[data-testid="flourish-ghost"]')).toHaveLength(0);
  });

  it('does nothing harmful when the elements are missing', () => {
    expect(startExtract('d1', 'nope', ['x'])).toBeNull();
    const f = node('f', B(0, 0, 300, 300));
    const start = startExtract('d1', 'f', ['x']); // the folder is drawn, its item is not
    f.remove();
    expect(() => { playExtract(start); flush(); }).not.toThrow();
    calls.forEach((c) => c.anim.finish());
    expect(document.querySelectorAll('[data-testid="flourish-ghost"]')).toHaveLength(0);
    playExtract(null);
  });

  it('a refused extract (an empty folder), animations on, leaves no overlay behind and the draft unchanged', () => {
    // Every tab is 48 columns, so a tab always has room below; an empty folder is the extract HOPS refuses.
    const d = withAnimations('on')[0];
    d.tabs[0].items = [folder('f', { x: 0, y: 0, w: 2, h: 2 }, [])];
    setLayout([d, other()]);
    startSession();
    node('f', B(0, 0, 300, 300));
    const before = get(session)!.draft;
    expect(extractAndDelete('f')).toBe(false);
    flush();
    expect(get(session)!.draft).toBe(before);
    expect(document.querySelectorAll('[data-testid="flourish-ghost"]')).toHaveLength(0);
    expect(document.body.children.length).toBe(1); // only the drawn folder; no overlay of any kind
    expect(calls).toHaveLength(0);
  });
});
