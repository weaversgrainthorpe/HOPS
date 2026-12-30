// Task 111: a Pinned note's pin (push, round, flat or a thumbtack; its colour or metal) and a Taped note's
// tape (top, top corners, all corners). The dialog shows Pin only for Pinned and Tape only for Taped; Pin
// colour (the shared colour picker) for push, round and flat, Brass/Silver for a thumbtack. Every choice
// renders, square and wide, inside the box and clear of the text; a missing field is the default.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import TabCanvas from './TabCanvas.svelte';
import EntryEditModal from '../admin/EntryEditModal.svelte';
import { config } from '#lib/stores/config.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { NOTE_PINS, NOTE_TAPES, notePinOf, noteTapeOf, pinColourOf, pinMetalOf } from '#lib/layout/geometry.ts';
import { NOTE_OVERHANG_PX, noteShapeParts } from '#lib/layout/noteShapePaths.ts';
import { pinPieces, pinShades, metalShades, lightness } from '#lib/layout/notePins.ts';
import { noteFitRows, NOTE_WIDE_PAD } from '#lib/layout/noteFit.ts';
import type { Pt } from '#lib/layout/noteShapePaths.ts';

const hexRgb = (h: string) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
import type { TileItem } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1920 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

/** A Large note: placed by its corner, or with w and h when it is wider than its size (a wide note). */
const noteNode = (id: string, p: { x: number; y: number; w?: number; h?: number }, extra: Record<string, unknown> = {}): any => ({
  kind: 'note', id, name: `Note ${id}`, description: 'Some text.', icon: '',
  size: 'large', placement: p, ...extra
});
async function view(children: any[]) {
  const d: TreeDashboard = { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: children }] };
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d] } as any);
  const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0] });
  await tick();
  return r;
}
const cell = (c: ParentNode, id: string) => c.querySelector(`[data-node-id="${id}"]`) as HTMLElement;

const note: TileItem = { id: 'n1', kind: 'note', name: 'Note', icon: '', size: 'medium' };
function open(e: TileItem) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  return onSave;
}
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
const radio = (name: string) => screen.getByRole('radio', { name }) as HTMLInputElement;

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeRO);
  editMode.set(true);
});
afterEach(() => {
  vi.unstubAllGlobals();
  config.set(null);
  editMode.set(false);
});

describe('the defaults when the fields are missing', () => {
  it('a red push pin, brass, tape across the top; unknown values are the defaults too', () => {
    expect(notePinOf(undefined)).toBe('push');
    expect(notePinOf('nail')).toBe('push');
    expect(pinColourOf(undefined)).toBe('#ef4444');
    expect(pinColourOf('red')).toBe('#ef4444');
    expect(pinColourOf('#3B82F6')).toBe('#3B82F6');
    expect(pinMetalOf(undefined)).toBe('brass');
    expect(pinMetalOf('silver')).toBe('silver');
    expect(noteTapeOf(undefined)).toBe('top');
    expect(noteTapeOf('sideways')).toBe('top');
  });
  it('a Pinned note with no pin fields draws a red push pin; a Taped note with no tape field, one strip', async () => {
    const { container } = await view([
      noteNode('p', { x: 0, y: 0 }, { note: { shape: 'pinned', noteDroop: false } }),
      noteNode('t', { x: 8, y: 0 }, { note: { shape: 'taped', noteDroop: false } })
    ]);
    const pin = cell(container, 'p').querySelector('.note-pin')!;
    expect(pin.getAttribute('data-pin')).toBe('push');
    expect(pin.getAttribute('data-pin-colour')).toBe('#ef4444');
    expect(cell(container, 't').querySelector('.note-shape')!.getAttribute('data-note-tape')).toBe('top');
    // One strip: one closed path.
    expect(cell(container, 't').querySelectorAll('path.tape')).toHaveLength(1);
  });
});

describe('every pin and tape renders, square and wide', () => {
  it('each pin, in its colour or metal', async () => {
    const { container } = await view([
      noteNode('a', { x: 0, y: 0 }, { note: { shape: 'pinned', pin: 'push', pinColor: '#ffffff', noteDroop: false } }),
      noteNode('b', { x: 8, y: 0 }, { note: { shape: 'pinned', pin: 'round', pinColor: '#3b82f6', noteDroop: false } }),
      noteNode('c', { x: 16, y: 0 }, { note: { shape: 'pinned', pin: 'flat', pinColor: '#000000', noteDroop: false } }),
      noteNode('d', { x: 24, y: 0 }, { note: { shape: 'pinned', pin: 'tack', noteDroop: false } }),
      noteNode('e', { x: 0, y: 8, w: 30, h: 3 }, { note: { shape: 'pinned', pin: 'tack', pinMetal: 'silver', noteDroop: false } })
    ]);
    const got = ['a', 'b', 'c', 'd', 'e'].map((id) => {
      const g = cell(container, id).querySelector('.note-pin')!;
      return [g.getAttribute('data-pin'), g.getAttribute('data-pin-colour'), g.querySelectorAll('path').length > 2];
    });
    expect(got).toEqual([
      ['push', '#ffffff', true], ['round', '#3b82f6', true], ['flat', '#000000', true], ['tack', 'brass', true], ['tack', 'silver', true]
    ]);
    // Each has its silver needle and a soft shadow.
    for (const id of ['a', 'b', 'c', 'd', 'e']) {
      expect(cell(container, id).querySelector('.note-pin path.pin-needle')).not.toBeNull();
      expect(cell(container, id).querySelector('.note-pin ellipse.pin-shadow')).not.toBeNull();
    }
  });
  it('each tape position', async () => {
    const { container } = await view([
      noteNode('a', { x: 0, y: 0 }, { note: { shape: 'taped', tape: 'top', noteDroop: false } }),
      noteNode('b', { x: 8, y: 0 }, { note: { shape: 'taped', tape: 'top-corners', noteDroop: false } }),
      noteNode('c', { x: 16, y: 0 }, { note: { shape: 'taped', tape: 'corners', noteDroop: false } }),
      noteNode('d', { x: 0, y: 8, w: 30, h: 3 }, { note: { shape: 'taped', tape: 'corners', noteDroop: false } })
    ]);
    const strips = (id: string) => cell(container, id).querySelectorAll('path.tape').length;
    expect(['a', 'b', 'c', 'd'].map(strips)).toEqual([1, 2, 4, 4]);
    expect(cell(container, 'c').querySelector('.note-shape')!.getAttribute('data-note-tape')).toBe('corners');
  });
  it('a pin or tape on a note of another shape is not drawn (and is kept)', async () => {
    const { container } = await view([noteNode('a', { x: 0, y: 0 }, { note: { shape: 'sticky', pin: 'round', tape: 'corners', noteDroop: false } })]);
    expect(cell(container, 'a').querySelector('.note-pin')).toBeNull();
    expect(cell(container, 'a').querySelector('path.tape')).toBeNull();
  });
});

describe('the drawing stays in the box, in proportion, clear of the text', () => {
  const boxes = [
    { widthPx: 76, heightPx: 76 },
    { widthPx: 304, heightPx: 304 },
    { widthPx: 1824, heightPx: 114 },
    { widthPx: 400, heightPx: 60 }
  ];
  it('the pin sits near the top centre, above the text\'s room, its head across the box\'s top edge (Task 132)', () => {
    for (const box of boxes) {
      const p = noteShapeParts('pinned', box).pin!;
      const a = (p.angle * Math.PI) / 180;
      // The head's top: PIN_LENGTH units up the pin from the needle point, plus its half width.
      const headX = p.x + Math.sin(a) * 17.2 * p.scale;
      const headY = p.y - Math.cos(a) * 17.2 * p.scale - Math.sin(a) * 4.7 * p.scale;
      expect(headY).toBeGreaterThanOrEqual(-NOTE_OVERHANG_PX - 0.5);
      expect(headY).toBeLessThan(0);
      expect(Math.abs(headX - box.widthPx / 2)).toBeLessThan(box.widthPx / 4);
      expect(noteShapeParts('pinned', box).inset.top).toBeGreaterThan(p.y);
    }
  });
  it('tape stays inside the box but across its top edge (Task 132), and keeps room for the text at the top (and the bottom for all corners)', () => {
    for (const box of boxes) {
      for (const tape of NOTE_TAPES) {
        const p = noteShapeParts('taped', box, { tape });
        for (const m of p.tape!.join('').matchAll(/[ML]([-\d.]+),([-\d.]+)/g)) {
          expect(Number(m[1])).toBeGreaterThanOrEqual(-0.01);
          expect(Number(m[1])).toBeLessThanOrEqual(box.widthPx + 0.01);
          expect(Number(m[2])).toBeGreaterThanOrEqual(-p.above - 0.01);
          expect(p.above).toBeLessThanOrEqual(NOTE_OVERHANG_PX);
          expect(Number(m[2])).toBeLessThanOrEqual(box.heightPx + 0.01);
        }
        expect(p.inset.top).toBeGreaterThan(0);
        expect(p.inset.bottom > 0).toBe(tape === 'corners');
        expect(p.inset.top + p.inset.bottom).toBeLessThan(box.heightPx / 2);
      }
    }
  });
  it('no top strip of tape ever meets the text\'s box; bottom strips stay small in their corners (its room plus the note\'s own padding), square and wide', () => {
    // The two convex outlines meet unless some edge direction of either separates them (separating axes).
    const meets = (a: Pt[], b: Pt[]) => {
      for (const poly of [a, b]) {
        for (let i = 0; i < poly.length; i++) {
          const [x1, y1] = poly[i], [x2, y2] = poly[(i + 1) % poly.length];
          const ax = y1 - y2, ay = x2 - x1;
          const proj = (q: Pt[]) => q.map(([x, y]) => x * ax + y * ay);
          const pa = proj(a), pb = proj(b);
          if (Math.max(...pa) < Math.min(...pb) || Math.max(...pb) < Math.min(...pa)) return false;
        }
      }
      return true;
    };
    const cases = [
      // Square notes: the note's padding is 5% of its side (at least 3 px), as Entry.svelte has it.
      ...[76, 116, 154, 232, 309].map((w) => ({ box: { widthPx: w, heightPx: w }, pad: Math.max(3, 0.05 * w) })),
      // Wide notes: NOTE_WIDE_PAD.
      ...[[600, 76], [1824, 114], [900, 190]].map(([w, h]) => ({ box: { widthPx: w, heightPx: h }, pad: Math.min(NOTE_WIDE_PAD.top, NOTE_WIDE_PAD.left) }))
    ];
    for (const { box, pad } of cases) {
      for (const tape of NOTE_TAPES) {
        const p = noteShapeParts('taped', box, { tape });
        const i = p.inset;
        const x0 = i.left + pad, y0 = i.top + pad, x1 = box.widthPx - i.right - pad, y1 = box.heightPx - i.bottom - pad;
        const text: Pt[] = [[x0, y0], [x1, y0], [x1, y1], [x0, y1]];
        // The top strips never meet the text's box.
        for (const q of p.tapeQuads!.slice(0, 2)) expect(meets(q, text), `${tape} at ${box.widthPx}×${box.heightPx}`).toBe(false);
        // The bottom strips (All corners) are small pieces in the two bottom corners: the text runs between them,
        // so they keep only a small room at the bottom, far less than the top's, and each stays in its corner.
        if (tape === 'corners') {
          expect(i.bottom).toBeLessThan(i.top / 3);
          const side = Math.min(box.widthPx, box.heightPx);
          for (const q of p.tapeQuads!.slice(2)) {
            const xs = q.map(([x]) => x), ys = q.map(([, y]) => y);
            expect(Math.max(...xs) - Math.min(...xs)).toBeLessThan(0.35 * side);
            expect(Math.min(...ys)).toBeGreaterThan(box.heightPx - 0.35 * side);
          }
        }
      }
    }
  });
  it('a wide note\'s pin and tape are as big as on a square note of its height', () => {
    const square = { widthPx: 114, heightPx: 114 };
    const wide = { widthPx: 1824, heightPx: 114 };
    expect(noteShapeParts('pinned', wide).pin!.scale).toBe(noteShapeParts('pinned', square).pin!.scale);
    for (const tape of NOTE_TAPES) expect(noteShapeParts('taped', wide, { tape }).inset).toEqual(noteShapeParts('taped', square, { tape }).inset);
  });
  it('a wide note with all-corner tape is given the rows its text needs inside the tape', () => {
    const n = { name: 'Tape', description: 'A line of text.', note: { shape: 'taped' } };
    expect(noteFitRows({ ...n, note: { shape: 'taped', tape: 'corners' } }, 30, 38)).toBeGreaterThanOrEqual(noteFitRows(n, 30, 38));
  });
});

describe('a pin\'s shading follows its colour', () => {
  it('every pin has a needle and a head', () => {
    for (const p of NOTE_PINS) {
      const roles = pinPieces(p).map((x) => x.role);
      expect(roles[0], p).toBe('needle');
      expect(roles.some((r) => r === 'face' || r === 'ball'), p).toBe(true);
    }
  });
  it('a white pin gets grey shading and outline (it shows on a white note); a black one a lighter outline', () => {
    const w = pinShades('#ffffff');
    expect(w.dark).not.toBe('#ffffff');
    expect(parseInt(w.edge.slice(1, 3), 16)).toBeLessThan(140);
    const b = pinShades('#000000');
    expect(parseInt(b.edge.slice(1, 3), 16)).toBeGreaterThan(110);
    expect(parseInt(b.light.slice(1, 3), 16)).toBeGreaterThan(80);
    const r = pinShades('#ef4444');
    expect(r.base).toBe('#ef4444');
    expect(r.light).not.toBe(r.base);
    expect(r.dark).not.toBe(r.base);
    expect(metalShades('brass').base).not.toBe(metalShades('silver').base);
  });
  it('a dark but not black colour (navy, slate) still gets a lighter outline, so it shows on a dark note', () => {
    // The dark theme's note paper is about #1e293b: the outline is clearly lighter than it, and than the pin.
    const paper = lightness(hexRgb('#1e293b'));
    for (const c of ['#1e293b', '#1e3a8a', '#0f172a', '#14532d', '#000000']) {
      const s = pinShades(c);
      expect(lightness(hexRgb(s.edge)), c).toBeGreaterThan(paper + 0.2);
      expect(lightness(hexRgb(s.edge)), c).toBeGreaterThan(lightness(hexRgb(c)) + 0.1);
    }
  });
  it('the shading changes smoothly with the colour: no jumps (a grey ramp, step by step)', () => {
    let prev: ReturnType<typeof pinShades> | null = null;
    for (let v = 0; v <= 255; v += 3) {
      const h = '#' + v.toString(16).padStart(2, '0').repeat(3);
      const s = pinShades(h);
      if (prev) {
        for (const k of ['light', 'dark', 'edge', 'rim'] as const) {
          expect(Math.abs(hexRgb(s[k])[0] - hexRgb(prev[k])[0]), `${k} at ${h}`).toBeLessThanOrEqual(14);
        }
      }
      prev = s;
    }
  });
});

describe('the dialog: Pin under Shape for a Pinned note, Tape for a Taped note', () => {
  it('a Rounded note shows neither; Pinned shows Pin and Pin colour; Taped shows Tape', async () => {
    open(note);
    await tick();
    expect(screen.queryByRole('radiogroup', { name: 'Pin' })).toBeNull();
    expect(screen.queryByRole('radiogroup', { name: 'Tape' })).toBeNull();
    await fireEvent.click(radio('Pinned note'));
    const pins = screen.getByRole('radiogroup', { name: 'Pin' });
    expect([...pins.querySelectorAll('label')].map((l) => l.textContent!.trim())).toEqual(['Push pin', 'Round pin', 'Flat pin', 'Thumbtack']);
    expect(radio('Push pin').checked).toBe(true);
    expect(screen.queryByRole('radiogroup', { name: 'Tape' })).toBeNull();
    // Push, round and flat: the shared colour picker, labelled Pin colour, Red picked.
    const picker = document.querySelector('[data-pin-colour-choice] .color-picker')!;
    expect(picker.getAttribute('role')).toBe('group');
    expect(document.getElementById(picker.getAttribute('aria-labelledby')!)!.textContent).toBe('Pin colour');
    expect(picker.querySelector('[aria-pressed="true"]')!.getAttribute('aria-label')).toBe('Red');
    await fireEvent.click(radio('Taped note'));
    expect(screen.queryByRole('radiogroup', { name: 'Pin' })).toBeNull();
    const tapes = screen.getByRole('radiogroup', { name: 'Tape' });
    expect([...tapes.querySelectorAll('label')].map((l) => l.textContent!.trim())).toEqual(['Top', 'Top corners', 'All corners']);
    expect(radio('Top').checked).toBe(true);
  });
  it('Pin colour for push, round and flat; Brass and Silver for a thumbtack', async () => {
    open({ ...note, note: { shape: 'pinned', noteDroop: false } });
    await tick();
    for (const p of ['Push pin', 'Round pin', 'Flat pin']) {
      await fireEvent.click(radio(p));
      expect(document.querySelector('[data-pin-colour-choice] .color-picker'), p).not.toBeNull();
      expect(screen.queryByRole('radiogroup', { name: 'Pin colour' })).toBeNull();
    }
    await fireEvent.click(radio('Thumbtack'));
    expect(document.querySelector('[data-pin-colour-choice]')).toBeNull();
    const metals = screen.getByRole('radiogroup', { name: 'Pin colour' });
    expect([...metals.querySelectorAll('label')].map((l) => l.textContent!.trim())).toEqual(['Brass', 'Silver']);
    expect(radio('Brass').checked).toBe(true);
  });
  it('each pin preview shows its pin; each tape preview its tape', async () => {
    open({ ...note, note: { shape: 'pinned', noteDroop: false } });
    await tick();
    const pins = screen.getByRole('radiogroup', { name: 'Pin' });
    expect([...pins.querySelectorAll('.note-pin')].map((g) => g.getAttribute('data-pin'))).toEqual(['push', 'round', 'flat', 'tack']);
    await fireEvent.click(radio('Taped note'));
    const tapes = screen.getByRole('radiogroup', { name: 'Tape' });
    expect([...tapes.querySelectorAll('[data-note-tape]')].map((g) => g.getAttribute('data-note-tape'))).toEqual(['top', 'top-corners', 'corners']);
  });
  it('a round blue pin saves its pin and colour; a silver thumbtack its metal; the defaults save no key', async () => {
    let onSave = open({ ...note, note: { shape: 'pinned', noteDroop: false } });
    await tick();
    await fireEvent.click(radio('Round pin'));
    await fireEvent.click(document.querySelector('[data-pin-colour-choice] button[aria-label="Blue"]')!);
    await save();
    expect(onSave.mock.calls[0][0]).toMatchObject({ note: { shape: 'pinned', pin: 'round', pinColor: '#3b82f6', noteDroop: false } });
    expect(onSave.mock.calls[0][0].note.pinMetal).toBeUndefined();
    expect(onSave.mock.calls[0][0].note.tape).toBeUndefined();
    document.body.innerHTML = '';

    onSave = open({ ...note, note: { shape: 'pinned', pin: 'tack', noteDroop: false } });
    await tick();
    expect(radio('Thumbtack').checked).toBe(true);
    await fireEvent.click(radio('Silver'));
    await save();
    expect(onSave.mock.calls[0][0]).toMatchObject({ note: { pin: 'tack', pinMetal: 'silver', noteDroop: false } });
    expect(onSave.mock.calls[0][0].note.pinColor).toBeUndefined();
    document.body.innerHTML = '';

    onSave = open({ ...note, note: { shape: 'pinned', noteDroop: false } });
    await tick();
    await save();
    const d = onSave.mock.calls[0][0];
    expect(d.note).toEqual({ shape: 'pinned', noteDroop: false });
  });
  it('All corners saves its tape; switching to another shape and back keeps the pin and tape', async () => {
    const onSave = open({ ...note, note: { shape: 'pinned', pin: 'flat', pinColor: '#22c55e', noteDroop: false } });
    await tick();
    expect(radio('Flat pin').checked).toBe(true);
    await fireEvent.click(radio('Taped note'));
    await fireEvent.click(radio('All corners'));
    await fireEvent.click(radio('Sticky note'));
    await fireEvent.click(radio('Pinned note'));
    expect(radio('Flat pin').checked).toBe(true);
    await fireEvent.click(radio('Taped note'));
    expect(radio('All corners').checked).toBe(true);
    await save();
    expect(onSave.mock.calls[0][0]).toMatchObject({ note: { shape: 'taped', tape: 'corners', pin: 'flat', pinColor: '#22c55e', noteDroop: false } });
  });
  it('a note made a link tile saves no pin or tape', async () => {
    const onSave = open({ ...note, note: { shape: 'pinned', pin: 'round', tape: 'corners', noteDroop: false } });
    await tick();
    await fireEvent.change(screen.getByLabelText('Tile type'), { target: { value: 'link' } });
    await tick();
    await fireEvent.input(screen.getByLabelText(/^Address/), { target: { value: 'https://x.example.lan/' } });
    await save();
    expect(onSave).toHaveBeenCalledTimes(1);
    const d = onSave.mock.calls[0][0];
    expect(d.note).toBeUndefined(); // a link tile has no note part
  });

  // Decision 4 (phase 3.2b step 8): the draft keeps the pin whatever the shape. Saved as a Speech bubble, the pin is
  // sent as it is; the server drops it and its answer says so, in one wording (store.DropHidden).
  it('a pinned note saved as a Speech bubble still sends its pin (the server drops it and says so)', async () => {
    const onSave = open({ ...note, note: { shape: 'pinned', pin: 'round', pinColor: '#3b82f6', noteDroop: false } });
    await tick();
    await fireEvent.click(radio('Speech bubble'));
    await save();
    expect(onSave.mock.calls[0][0].note).toEqual({ shape: 'speech', pin: 'round', pinColor: '#3b82f6', noteDroop: false });
  });
});
