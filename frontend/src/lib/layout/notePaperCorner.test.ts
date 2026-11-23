// Task 137 (owner 2026-11-23: "a note is not consistent … tiles, folders all have rounded corners"): every paper note
// (Sticky, Pinned, Taped with its tape anywhere, Index card) draws its paper with the Rounded look's corner, ONE
// constant twinned to app.css --rounded-radius. Speech and Thought bubbles are not paper.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { NOTE_PAPER_RADIUS_PX, noteShapeParts, notePaperRounded, noteRules } from './noteShapePaths';

const src = (p: string) => readFileSync(resolve(process.cwd(), 'src', p), 'utf8');
const LINE_R = NOTE_PAPER_RADIUS_PX - 0.5;
const arcs = (d: string) => [...d.matchAll(/A([\d.]+),([\d.]+) /g)].map((m) => [Number(m[1]), Number(m[2])]);

/** Every point a path visits (its M, L, H, V and A end points), absolute (these paths use absolute commands only). */
function points(d: string): [number, number][] {
  const out: [number, number][] = [];
  let x = 0, y = 0;
  for (const m of d.matchAll(/([MLHVAZ])([^MLHVAZ]*)/g)) {
    const n = m[2].trim().split(/[\s,]+/).filter(Boolean).map(Number);
    if (m[1] === 'M' || m[1] === 'L') [x, y] = n;
    else if (m[1] === 'H') x = n[0];
    else if (m[1] === 'V') y = n[0];
    else if (m[1] === 'A') [x, y] = n.slice(5);
    else continue;
    out.push([x, y]);
  }
  return out;
}

describe('the paper corner (Task 137)', () => {
  it('NOTE_PAPER_RADIUS_PX is app.css --rounded-radius in px (at the 16 px base)', () => {
    const app = src('app.css');
    const token = app.match(/--rounded-radius:\s*var\((--radius-[a-z0-9]+)\);/);
    expect(token, '--rounded-radius').not.toBeNull();
    const rem = app.match(new RegExp(`${token![1]}:\\s*([\\d.]+)rem;`));
    expect(rem, token![1]).not.toBeNull();
    expect(Number(rem![1]) * 16).toBe(NOTE_PAPER_RADIUS_PX);
  });

  it('the paper shapes are paper; the bubbles and Rounded are not', () => {
    expect(['sticky', 'pinned', 'taped', 'index-card'].map(notePaperRounded)).toEqual([true, true, true, true]);
    expect(['speech', 'thought', 'plain'].map(notePaperRounded)).toEqual([false, false, false]);
  });

  const boxes = [{ widthPx: 60, heightPx: 60 }, { widthPx: 160, heightPx: 120 }, { widthPx: 600, heightPx: 140 }, { widthPx: 300, heightPx: 300 }];
  const papers: [string, Record<string, unknown>][] = [
    ['pinned', {}], ['pinned', { pin: 'tack' }], ['taped', { tape: 'top' }], ['taped', { tape: 'top-corners' }], ['taped', { tape: 'corners' }], ['index-card', {}]
  ];
  for (const [shape, look] of papers) {
    it(`${shape} ${JSON.stringify(look)}: four Rounded corners, never a square one`, () => {
      for (const b of boxes) {
        const p = noteShapeParts(shape, b, look);
        expect(arcs(p.paper), `${b.widthPx}x${b.heightPx}`).toEqual([[LINE_R, LINE_R], [LINE_R, LINE_R], [LINE_R, LINE_R], [LINE_R, LINE_R]]);
        // No point of the outline in any corner square smaller than the corner (a square corner would be at 0.5, 0.5).
        for (const [x, y] of points(p.paper)) {
          const nearX = x < 2 || x > b.widthPx - 2, nearY = y < 2 || y > b.heightPx - 2;
          expect(nearX && nearY, `${b.widthPx}x${b.heightPx}: a corner point at ${x},${y}`).toBe(false);
        }
      }
    });
  }

  it('sticky: three Rounded corners and the fold at the bottom right; the shadow follows the same outline', () => {
    for (const b of boxes) {
      const p = noteShapeParts('sticky', b);
      expect(arcs(p.paper), `${b.widthPx}x${b.heightPx} paper`).toEqual([[LINE_R, LINE_R], [LINE_R, LINE_R], [LINE_R, LINE_R]]);
      expect(arcs(p.shadow!), `${b.widthPx}x${b.heightPx} shadow`).toEqual([[LINE_R, LINE_R], [LINE_R, LINE_R], [LINE_R, LINE_R]]);
      const pts = points(p.paper);
      // The top-left, top-right and bottom-left corners are never visited; the fold's diagonal is kept.
      for (const [x, y] of pts) {
        const left = x < 2, right = x > b.widthPx - 2, top = y < 2;
        expect((left && top) || (right && top), `a square top corner at ${x},${y}`).toBe(false);
      }
      // The bottom-left corner (the paper ends a 2–6 px shadow above the box's bottom): no point within 2 px of it.
      expect(pts.some(([x, y]) => x < 2 && y > b.heightPx - 8), 'a square bottom-left corner').toBe(false);
      expect(p.paper, 'the fold\'s line').toMatch(/L[\d.]+,[\d.]+H/);
      expect(p.fold).toBeTruthy();
    }
  });

  it('the bubbles keep their own outline (not paper)', () => {
    const b = { widthPx: 160, heightPx: 120 };
    expect(arcs(noteShapeParts('speech', b).paper).every(([r]) => r !== LINE_R)).toBe(true);
  });

  it('an index card\'s lines start and end on the rounded edge, never past it', () => {
    for (let H = 40; H <= 220; H += 3) {
      const W = 200;
      const { margin, rules } = noteRules({ widthPx: W, heightPx: H }, 3, 7, 6);
      for (const d of [margin, rules]) {
        for (const m of d.matchAll(/M([\d.]+),([\d.]+)H([\d.]+)/g)) {
          const [x0, y, x1] = [Number(m[1]), Number(m[2]), Number(m[3])];
          const dy = y < 0.5 + LINE_R ? 0.5 + LINE_R - y : y > H - 0.5 - LINE_R ? y - (H - 0.5 - LINE_R) : 0;
          const edge = dy > 0 ? 0.5 + LINE_R - Math.sqrt(Math.max(0, LINE_R ** 2 - dy ** 2)) : 0;
          expect(x0, `H ${H}: a line at ${y}`).toBeGreaterThanOrEqual(edge - 0.01);
          expect(W - x1, `H ${H}: a line at ${y}`).toBeGreaterThanOrEqual(edge - 0.01);
        }
      }
    }
  });

  it('a paper note\'s box takes the same corner (its selection and focus rings follow the paper)', () => {
    expect(src('lib/components/Entry.svelte')).toMatch(
      /\.entry-note\.shaped-note:is\(\[data-note-shape='sticky'\], \[data-note-shape='pinned'\], \[data-note-shape='taped'\], \[data-note-shape='index-card'\]\) \{\s*border-radius: var\(--rounded-radius\);/
    );
  });
});
