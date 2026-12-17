// @vitest-environment node
import { describe, it, expect } from 'vitest';
import { boxOf } from './geometry';
// The upgrade proof's B4 judgment (tests/prerelease/upgrade/upgrade.spec.ts runs it on the real captures; that
// proof needs the old and new release binaries, so its judgment is proved here on synthetic rectangles).
import {
  applyServed, around, judgeB4, parseNotes, servedFolders,
  type B4Box, type Pixels, type Rect, type ServedFolder
} from '../../../../tests/prerelease/upgrade/b4';

// ---- a synthetic capture: a canvas of whole pixels, each a colour number ----

type Canvas = { w: number; h: number; d: Int32Array };
const canvas = (w: number, h: number): Canvas => ({ w, h, d: new Int32Array(w * h) });
function fill(c: Canvas, r: Rect, colour: number) {
  for (let y = Math.max(0, r.y); y < Math.min(c.h, r.y + r.h); y++) c.d.fill(colour, y * c.w + Math.max(0, r.x), y * c.w + Math.min(c.w, r.x + r.w));
}
/** The proof's pixel comparison, on two synthetic canvases (whole-pixel moves). */
function pixels(a: Canvas, b: Canvas, asked: { what: string; region: Rect; up: number }[] = []): Pixels {
  return {
    same(what, region, up) {
      asked.push({ what, region, up });
      let n = 0;
      for (let y = Math.round(region.y); y < Math.round(region.y + region.h); y++) for (let x = Math.round(region.x); x < Math.round(region.x + region.w); x++) {
        const yb = y - Math.round(up);
        if (a.d[y * a.w + x] !== (yb >= 0 && yb < b.h ? b.d[yb * b.w + x] : -1)) n++;
      }
      return n ? `${what} drawn differently (${n} px differ)` : null;
    }
  };
}

// ---- a tab at a 10 px cell: folder F (20 x 20 cells saved; 3.1 drew it 10 rows taller) with tile T below it,
//      and tile S beside them, clear of F's columns ----

const HEAD = 30;
const TITLE = 1, BODY = 2, KID = 3, TILE = 4, NOTE = 5, MARK = 6;
type Kid = Rect & { id: string; colour?: number; open?: boolean; paged?: boolean };
interface Scene {
  f: Rect; kids: Kid[]; t: Rect; s: Rect; bar?: boolean; notes?: string; marker?: Rect; titleColour?: number;
}
function draw(sc: Scene): { c: Canvas; rects: Record<string, B4Box> } {
  const c = canvas(400, 600);
  fill(c, sc.f, BODY);
  fill(c, { ...sc.f, h: HEAD }, sc.titleColour ?? TITLE);
  if (sc.marker) fill(c, sc.marker, MARK);
  const inside: Record<string, Rect & { open?: boolean; paged?: boolean }> = {};
  for (const k of sc.kids) {
    fill(c, { x: sc.f.x + k.x, y: sc.f.y + k.y, w: k.w, h: k.h }, k.colour ?? KID + k.id.charCodeAt(1));
    inside[k.id] = { x: k.x, y: k.y, w: k.w, h: k.h, open: k.open, paged: k.paged };
  }
  if (sc.notes && !sc.marker) fill(c, { x: sc.f.x, y: sc.f.y + sc.f.h - 20, w: sc.f.w, h: 20 }, NOTE);
  fill(c, sc.t, TILE);
  fill(c, sc.s, TILE + 1);
  const F: B4Box = {
    ...sc.f, head: HEAD, kids: sc.kids.map((k) => k.id), inside, notes: sc.notes ?? '', marker: sc.marker,
    barBox: sc.bar ? { x: sc.f.x, y: sc.f.y + sc.f.h - 52, w: sc.f.w, h: 32 } : undefined
  };
  return { c, rects: { F, T: { ...sc.t }, S: { ...sc.s } } };
}
const K = (id: string, col: number, row: number, o: Partial<Kid> = {}): Kid => ({ id, x: 10 + col * 60, y: HEAD + row * 60, w: 50, h: 50, ...o });
/** 3.1: F drawn 300 px tall (10 rows more than its saved 20), two rows of items, T pushed down below it. */
const old = (): Scene => ({
  f: { x: 0, y: 0, w: 200, h: 300 }, kids: [K('k1', 0, 0), K('k2', 1, 0), K('k3', 2, 0), K('k4', 0, 1)],
  t: { x: 0, y: 300, w: 100, h: 50 }, s: { x: 250, y: 0, w: 100, h: 50 }
});
/** 3.2: F at its saved 200 px, its first row and its page bar; T 100 px higher. */
const now = (): Scene => ({
  f: { x: 0, y: 0, w: 200, h: 200 }, kids: [K('k1', 0, 0), K('k2', 1, 0), K('k3', 2, 0)], bar: true,
  t: { x: 0, y: 200, w: 100, h: 50 }, s: { x: 250, y: 0, w: 100, h: 50 }
});
const served = (o: Partial<ServedFolder> = {}): Map<string, ServedFolder> => new Map([['F', {
  w: 20, h: 20, kids: ['k1', 'k2', 'k3', 'k4'], names: { k1: 'Plex', k2: 'Jellyfin', k3: 'Sonarr', k4: 'Radarr', in1: 'Inner tile' }, under: { k1: [], k2: [], k3: [], k4: [] }, belowMin: true, ...o
}]]);
async function judge(a: Scene, b: Scene, saved = served()) {
  const A = draw(a), B = draw(b);
  const asked: { what: string; region: Rect; up: number }[] = [];
  const v = await judgeB4(A.rects, B.rects, saved, pixels(A.c, B.c, asked));
  return { ...v, asked };
}

describe('upgrade proof B4: a folder at its saved size (judgeB4)', () => {
  it('accepts a folder drawn at its saved size, its first items as 3.1 drew them, and what is below it moved up by as much', async () => {
    const v = await judge(old(), now());
    expect(v.why).toEqual([]);
    expect(v.shorter).toEqual([{ id: 'F', shrank: 100 }]);
    // Its inside was looked at: its title bar, each item at its size, and the tile below it 100 px higher.
    expect(v.asked.map((q) => q.what)).toEqual(["F's title bar", "F's item k1", "F's item k2", "F's item k3", 'S', 'T']);
    expect(v.asked.find((q) => q.what === "F's title bar")!.region).toEqual({ x: 0, y: 0, w: 200, h: HEAD });
    expect(v.asked.find((q) => q.what === 'T')!.up).toBe(100);
  });

  it('rejects a folder drawn at a height that is not its saved one', async () => {
    const b = now();
    b.f.h = 180; // two rows short of its saved 20
    b.t.y = 180;
    const v = await judge(old(), b);
    expect(v.why.join('; ')).toMatch(/F drawn 180\.0 px tall, not its saved 20 rows \(200\.0 px\)/);
  });

  it('judges the size the folder was SERVED, not a bigger stored one', async () => {
    // The stored box is 20 x 24 (B3 enlarged it); the page was served 20 x 20 and drew that.
    expect((await judge(old(), now(), served({ h: 24 }))).why.join('; ')).toMatch(/not its saved 24 rows/);
    expect((await judge(old(), now(), served({ h: 20 }))).why).toEqual([]);
  });

  it('rejects an item below it that moved up by less, or by more, than the folder shrank', async () => {
    for (const y of [240, 150, 300]) {
      const b = now();
      b.t.y = y;
      const v = await judge(old(), b);
      expect(v.why.join('; '), `T at ${y}`).toMatch(/T .*px higher than 3\.1 drew it, but what is above it in its columns shrank or moved up by 100\.0 px/);
    }
    // ±1 px is the same move.
    const b = now();
    b.t.y = 201;
    const a = old();
    const A = draw(a), B = draw(b);
    const v = await judgeB4(A.rects, B.rects, served(), { same: () => null });
    expect(v.why).toEqual([]);
  });

  it('rejects an item that moved though nothing above it in its columns shrank', async () => {
    const b = now();
    b.s.y = 20;
    expect((await judge(old(), b)).why.join('; ')).toMatch(/^S .*moved up by 0\.0 px/);
  });

  it('moves are transitive, and a folder may both move up and be at its saved size', async () => {
    // G, another folder below F: 3.1 drew it 50 px taller too, and pushed by F. T2 is below G.
    const A = draw(old()), B = draw(now());
    const g = (y: number, h: number): B4Box => ({ x: 100, y, w: 100, h, head: HEAD, kids: [], inside: {}, notes: '' });
    A.rects.G = g(300, 150); B.rects.G = g(200, 100);
    A.rects.T2 = { x: 100, y: 450, w: 100, h: 50 }; B.rects.T2 = { x: 100, y: 300, w: 100, h: 50 };
    const saved = served();
    saved.set('G', { w: 10, h: 10, kids: [], names: {}, under: {}, belowMin: true });
    const asked: { what: string; up: number }[] = [];
    const px: Pixels = { same: (what, _r, up) => { asked.push({ what, up }); return null; } };
    const v = await judgeB4(A.rects, B.rects, saved, px);
    expect(v.why).toEqual([]);
    expect(v.shorter.map((t) => t.id)).toEqual(['F', 'G']);
    expect(asked.find((q) => q.what === 'T2')!.up).toBe(150);
    // T2 moved by only F's shrink: not the 150 px above it.
    B.rects.T2 = { x: 100, y: 350, w: 100, h: 50 };
    expect((await judgeB4(A.rects, B.rects, saved, px)).why.join('; ')).toMatch(/T2 .*moved up by 150\.0 px/);
  });

  it('rejects a changed title bar', async () => {
    const b = now();
    b.titleColour = 99;
    const v = await judge(old(), b);
    expect(v.why).toHaveLength(1);
    expect(v.why[0]).toMatch(/F at its saved size: F's title bar drawn differently/);
    // A title bar of another height is not compared: it fails outright.
    const A = draw(old()), B = draw(now());
    B.rects.F.head = HEAD + 6;
    expect((await judgeB4(A.rects, B.rects, served(), pixels(A.c, B.c))).why.join('; ')).toMatch(/its title bar is 36\.0 px tall, 3\.1's 30\.0 px/);
  });

  it('a title-bar notes marker is the one part of the title bar that may differ, and only its own rectangle', async () => {
    const b = now();
    b.kids[2] = K('k3', 2, 0, { w: 30, h: 30 });
    b.notes = `"Sonarr" can't be shown at its full size — make this folder bigger in edit mode.`;
    b.marker = { x: 150, y: 6, w: 16, h: 16 };
    expect((await judge(old(), b)).why).toEqual([]);
    // Anything else in the bar still fails.
    const A = draw(old()), B = draw(b);
    fill(B.c, { x: 20, y: 6, w: 10, h: 10 }, 77);
    expect((await judgeB4(A.rects, B.rects, served(), pixels(A.c, B.c))).why.join('; ')).toMatch(/F's title bar drawn differently/);
  });

  it('a title-bar marker may push the name: the name, from where it starts to the marker, may differ, nothing else (Task 107)', async () => {
    // b3-f at its 3.1 size (the restored pass) is below its 3.2 minimum: its notes are said by a marker in its bar,
    // and its name gives way to it ("Tight" -> "T…"). The intended 3.2 warning; B3 makes the folder bigger anyway.
    const a = old(), b = now();
    b.kids[2] = K('k3', 2, 0, { w: 30, h: 30 });
    b.notes = `"Sonarr" can't be shown at its full size — make this folder bigger in edit mode.`;
    b.marker = { x: 150, y: 6, w: 16, h: 16 };
    const A = draw(a), B = draw(b);
    A.rects.F.name = { x: 16, y: 5, w: 120, h: 20 };
    B.rects.F.name = { x: 16, y: 5, w: 100, h: 20 };
    fill(A.c, { x: 20, y: 8, w: 110, h: 12 }, 81); // 3.1's whole name
    fill(B.c, { x: 20, y: 8, w: 60, h: 12 }, 81); // 3.2's, shortened
    fill(B.c, { x: 82, y: 8, w: 14, h: 12 }, 82); // and its ellipsis
    const asked: { what: string; region: Rect; up: number; aa?: boolean }[] = [];
    const px = pixels(A.c, B.c, asked);
    const same = px.same;
    px.same = async (what, region, up, aa) => { const r = await same(what, region, up); asked[asked.length - 1].aa = aa; return r; };
    expect((await judgeB4(A.rects, B.rects, served(), px)).why).toEqual([]);
    // Only the title bar with a marker asks for the anti-aliasing allowance.
    expect(asked.filter((q) => q.aa).every((q) => q.what === "F's title bar")).toBe(true);
    expect(asked.some((q) => q.aa)).toBe(true);
    // Past the marker (the "−"'s place) it still fails.
    fill(B.c, { x: 175, y: 8, w: 10, h: 10 }, 77);
    expect((await judgeB4(A.rects, B.rects, served(), pixels(A.c, B.c))).why.join('; ')).toMatch(/F's title bar drawn differently/);
    // Without a marker, a name drawn differently fails.
    const E = draw(old()), F2 = draw(now());
    E.rects.F.name = { x: 16, y: 5, w: 120, h: 20 };
    F2.rects.F.name = { x: 16, y: 5, w: 100, h: 20 };
    fill(E.c, { x: 20, y: 8, w: 110, h: 12 }, 81);
    fill(F2.c, { x: 20, y: 8, w: 60, h: 12 }, 81);
    expect((await judgeB4(E.rects, F2.rects, served(), pixels(E.c, F2.c))).why.join('; ')).toMatch(/F's title bar drawn differently/);
  });

  it('rejects an item drawn smaller that its notes do not name', async () => {
    const b = now();
    b.kids[2] = K('k3', 2, 0, { w: 30, h: 30 });
    expect((await judge(old(), b)).why.join('; ')).toMatch(/F at its saved size draws "Sonarr" smaller than 3\.1 did, and its notes don't say so/);
    // Named: accepted. A note that names something else, or counts too few, is not.
    b.notes = `"Sonarr" can't be shown at its full size — make this folder bigger in edit mode.`;
    expect((await judge(old(), b)).why).toEqual([]);
    b.notes = `"Elsewhere" can't be shown at its full size — make this folder bigger in edit mode.`;
    expect((await judge(old(), b)).why.join('; ')).toMatch(/draws "Sonarr" smaller than 3\.1 did, but its notes name "Elsewhere" and 0 more/);
    b.kids[1] = K('k2', 1, 0, { w: 30, h: 30 });
    b.notes = `"Jellyfin" can't be shown at its full size — make this folder bigger in edit mode.`;
    expect((await judge(old(), b)).why.join('; ')).toMatch(/draws "Jellyfin", "Sonarr" smaller than 3\.1 did, but its notes name "Jellyfin" and 0 more/);
    b.notes = `"Jellyfin" and 1 more can't be shown at their full size — make this folder bigger in edit mode.`;
    expect((await judge(old(), b)).why).toEqual([]);
  });

  it('an item at its size must be where 3.1 drew it and the same picture; none may be bigger or outside the folder', async () => {
    let b = now();
    b.kids[1] = K('k2', 1, 0, { x: 75 });
    expect((await judge(old(), b)).why.join('; ')).toMatch(/its item k2 is at its size but not where 3\.1 drew it/);
    b = now();
    b.kids[1] = K('k2', 1, 0, { colour: 88 });
    expect((await judge(old(), b)).why.join('; ')).toMatch(/F at its saved size: F's item k2 drawn differently/);
    b = now();
    b.kids[1] = K('k2', 1, 0, { w: 56 });
    expect((await judge(old(), b)).why.join('; ')).toMatch(/its item k2 is drawn bigger than 3\.1 drew it/);
    b = now();
    b.kids[2] = K('k3', 2, 0, { w: 30, h: 30, y: 190 });
    b.notes = `"Sonarr" can't be shown at its full size — make this folder bigger in edit mode.`;
    expect((await judge(old(), b)).why.join('; ')).toMatch(/its item k3, drawn smaller, is not inside it/);
  });

  it('a folder open in place drawn smaller pages its own items, or the notes name an item inside it', async () => {
    const a = old();
    a.kids[2] = K('k3', 2, 0, { open: true, h: 110 });
    const saved = served({ under: { k1: [], k2: [], k3: ['in1'], k4: [] } });
    const b = now();
    b.kids[2] = K('k3', 2, 0, { open: true, paged: true, h: 80 });
    expect((await judge(a, b, saved)).why).toEqual([]);
    b.kids[2] = K('k3', 2, 0, { open: true, h: 80 });
    expect((await judge(a, b, saved)).why.join('; ')).toMatch(/draws "Sonarr" smaller than 3\.1 did, and its notes don't say so/);
    b.notes = `"Inner tile" can't be shown at its full size — make this folder bigger in edit mode.`;
    expect((await judge(a, b, saved)).why).toEqual([]);
  });

  it('the first smaller item in page order is the one named, never an item inside an open sub-folder that comes after it', async () => {
    const a = old(), b = now();
    b.kids[2] = K('k3', 2, 0, { w: 30, h: 30 });
    b.kids[0] = K('k1', 0, 0, { open: true });
    const saved = served({ under: { k1: ['in1'], k2: [], k3: [], k4: [] } });
    // k1 is open and drawn at its size, before k3: an item inside it may be the first named.
    b.notes = `"Inner tile" can't be shown at its full size — make this folder bigger in edit mode.`;
    a.kids[0] = K('k1', 0, 0, { open: true });
    expect((await judge(a, b, saved)).why).toEqual([]);
    // The open folder comes AFTER the smaller tile: the tile is the first, and the inner name is wrong.
    const b2 = now(), a2 = old();
    b2.kids[0] = K('k1', 0, 0, { w: 30, h: 30 });
    b2.kids[1] = K('k2', 1, 0, { open: true });
    a2.kids[1] = K('k2', 1, 0, { open: true });
    const saved2 = served({ under: { k1: [], k2: ['in1'], k3: [], k4: [] } });
    b2.notes = `"Inner tile" and 1 more can't be shown at their full size — make this folder bigger in edit mode.`;
    expect((await judge(a2, b2, saved2)).why.join('; ')).toMatch(/its notes name "Inner tile"/);
    b2.notes = `"Plex" and 1 more can't be shown at their full size — make this folder bigger in edit mode.`;
    expect((await judge(a2, b2, saved2)).why).toEqual([]);
  });

  it('no page bar and fewer items is accepted only for a folder served below its smallest open box', async () => {
    const b = now();
    b.bar = false;
    b.notes = `"Radarr" isn't shown — make this folder bigger in edit mode.`;
    expect((await judge(old(), b, served({ belowMin: true }))).why).toEqual([]);
    expect((await judge(old(), b, served({ belowMin: false }))).why.join('; ')).toMatch(/with no page bar, but it is not stored below its smallest open box/);
  });

  it('fewer items than 3.1 showed: a page bar, or notes that name and count what is not shown; never no item, never another order', async () => {
    const b = now();
    b.bar = false;
    expect((await judge(old(), b)).why.join('; ')).toMatch(/shows 3 of 3\.1's 4 items with no page bar, and its notes don't name what is not shown/);
    b.notes = `"Radarr" isn't shown — make this folder bigger in edit mode.`;
    expect((await judge(old(), b)).why).toEqual([]);
    b.notes = `"Plex" isn't shown — make this folder bigger in edit mode.`;
    expect((await judge(old(), b)).why.join('; ')).toMatch(/does not show 1 of 3\.1's items and has no page bar, but its notes name "Plex"/);
    const none = now();
    none.kids = [];
    expect((await judge(old(), none)).why.join('; ')).toMatch(/F at its saved size shows no item/);
    const swapped = now();
    swapped.kids = [K('k2', 0, 0), K('k1', 1, 0), K('k3', 2, 0)];
    expect((await judge(old(), swapped)).why.join('; ')).toMatch(/not a first run of 3\.1's/);
  });

  it('other changes are never B4: a folder taller, wider or moved sideways, an item in one build only, an inside not captured, no folder shrunk', async () => {
    let b = now();
    b.f.h = 320;
    expect((await judge(old(), b)).why.join('; ')).toMatch(/F .*neither a folder at its saved size nor moved up below one/);
    b = now();
    b.f.w = 210;
    expect((await judge(old(), b)).why.join('; ')).toMatch(/F .*neither a folder at its saved size nor moved up below one/);
    const A = draw(old()), B = draw(now());
    delete B.rects.S;
    expect((await judgeB4(A.rects, B.rects, served(), pixels(A.c, B.c))).why).toContain('S drawn in one build only');
    const C = draw(now());
    delete C.rects.F.inside;
    expect((await judgeB4(A.rects, C.rects, served(), pixels(A.c, C.c))).why.join('; ')).toMatch(/its inside was not captured, so it is not proved/);
    // A shrunk item that is not a served folder; and a shot where nothing shrank.
    expect((await judge(old(), now(), new Map())).why.join('; ')).toMatch(/F .*neither a folder at its saved size/);
    expect((await judge(now(), now())).why).toEqual(['no folder 3.1 drew taller is drawn at its saved size here']);
  });
});

describe('upgrade proof B4: the served layout (applyServed, servedFolders)', () => {
  const config = () => ({
    dashboards: [{
      id: 'd', path: '/d', tabs: [{
        id: 't', name: 'Main', items: [
          { id: 'b3', kind: 'folder', name: 'Holds a folder', placement: { x: 0, y: 0, w: 12, h: 14 }, folder: { open: true, showTitle: true, stopsStatusChecks: false, items: [
            { id: 'a', kind: 'link', name: 'Plex' },
            { id: 'sub', kind: 'folder', name: ' ', folder: { open: true, showTitle: true, stopsStatusChecks: false, items: [{ id: 'in', kind: 'link', name: 'Inner' }] } }
          ] } },
          { id: 'bo-a', kind: 'folder', name: 'Below one item', placement: { x: 12, y: 0, w: 6, h: 8 }, folder: { open: true, showTitle: true, stopsStatusChecks: false, items: [] } },
          { id: 'mini', kind: 'folder', placement: { x: 0, y: 14, w: 2, h: 2 }, folder: { open: false, showTitle: true, stopsStatusChecks: false, items: [] } },
          { id: 'tile', kind: 'link', placement: { x: 0, y: 16, w: 2, h: 2 } }
        ]
      }]
    }]
  });
  const folders = (json: unknown) => {
    const out = new Map<string, ServedFolder>();
    for (const d of (json as ReturnType<typeof config>).dashboards) servedFolders(d.tabs, out);
    return out;
  };

  it('with nothing served differently, the stored boxes: open tab-level folders only, with their items\' names', () => {
    const json = config();
    applyServed(json);
    const f = folders(json);
    expect([...f.keys()]).toEqual(['b3', 'bo-a']);
    expect(f.get('b3')).toEqual({ w: 12, h: 14, kids: ['a', 'sub'], names: { a: 'Plex', sub: 'Untitled', in: 'Inner' }, under: { a: [], sub: ['in'] }, belowMin: true });
  });

  it('B3\'s folder at its 3.1 placement and a box below one item at its served size (doubled on a 48-column tab), as the page gets them', () => {
    const json = config();
    applyServed(json, { 'bo-a': { w: 1, h: 1 } }, { '/d|Main|0': { x: 0, y: 0, w: 12, h: 10 } });
    const f = folders(json);
    expect(f.get('b3')).toMatchObject({ w: 12, h: 10 });
    expect(f.get('bo-a')).toMatchObject({ w: 2, h: 2 });
    // The very object the route fulfils with: its placements are the served ones.
    expect(boxOf(json.dashboards[0].tabs[0].items[0] as never)).toEqual({ x: 0, y: 0, w: 12, h: 10 });
    expect(boxOf(json.dashboards[0].tabs[0].items[1] as never)).toEqual({ x: 12, y: 0, w: 2, h: 2 });
  });

  it('a tile B3 pushed down is served its new corner only: its box is its Size\'s square, never a size of its own', () => {
    const json = config();
    const tile = json.dashboards[0].tabs[0].items[3] as { placement: Record<string, number>; size?: string };
    tile.size = 'medium';
    tile.placement = { x: 0, y: 16 };
    applyServed(json, undefined, { '/d|Main|3': { x: 0, y: 20, w: 4, h: 4 } });
    expect(tile.placement).toEqual({ x: 0, y: 20 });
    expect(boxOf(tile as never)).toEqual({ x: 0, y: 20, w: 4, h: 4 });
    // Asked to serve it at another size: refused, loudly (B3 never resizes a tile).
    expect(() => applyServed(config(), undefined, { '/d|Main|3': { x: 0, y: 20, w: 6, h: 6 } })).toThrow(/is a tile .* but is to be served 6x6/);
  });

  // 3.1.0's own layout document, as 3.1.0 serves it: a tab's root.children in 24-column cells.
  const layout = (columns = 24) => ({
    dashboards: [{
      id: 'd', path: '/d', tabs: [{
        id: 't', name: 'Main', order: 0, root: { columns, children: [
          { id: 'bo-a', kind: 'folder', name: 'Below one item', display: 'expanded', placement: { x: 6, y: 0, w: 3, h: 4 }, content: { children: [] } },
          { id: 'tile', kind: 'tile', type: 'link', placement: { x: 0, y: 8, w: 1, h: 1 } }
        ] }
      }]
    }]
  });

  it('3.1.0\'s layout document gets the same served sizes in its own 24-column cells, not doubled', () => {
    const json = layout();
    applyServed(json, { 'bo-a': { w: 1, h: 1 } });
    expect(json.dashboards[0].tabs[0].root.children[0].placement).toEqual({ x: 6, y: 0, w: 1, h: 1 });
    expect(json.dashboards[0].tabs[0].root.children[1].placement).toEqual({ x: 0, y: 8, w: 1, h: 1 });
    // A grid that isn't 3.1's: refused, never served a guess.
    expect(() => applyServed(layout(48), { 'bo-a': { w: 1, h: 1 } })).toThrow(/has 48 columns, not 3\.1's 24/);
    // B3's places are the candidate's restored pass only: never served to 3.1.0.
    expect(() => applyServed(layout(), undefined, { '/d|Main|0': { x: 0, y: 0, w: 2, h: 2 } })).toThrow(/wire form only/);
  });
});

describe('upgrade proof B4: helpers', () => {
  it('parseNotes reads what a folder\'s notes name and count', () => {
    expect(parseNotes(`"Plex" can't be shown at its full size — make this folder bigger in edit mode.`)).toEqual({ smaller: { name: 'Plex', count: 1 }, hidden: null });
    expect(parseNotes(`"Plex" and 2 more can't be shown at their full size, and "Sonarr" and 4 more aren't shown — make this folder bigger in edit mode.`))
      .toEqual({ smaller: { name: 'Plex', count: 3 }, hidden: { name: 'Sonarr', count: 5 } });
    expect(parseNotes('')).toEqual({ smaller: null, hidden: null });
  });

  it('parseNotes reads the app\'s own note text (folderNotes.boxNotes)', async () => {
    const { boxNotes } = await import('./folderNotes');
    const n = (name: string) => ({ name }) as never;
    const text = boxNotes({ editing: false, scaled: [n('Plex'), n('Jellyfin')], hidden: [n('Sonarr')], belowMin: null }).map((x) => x.text).join(' ');
    expect(parseNotes(text)).toEqual({ smaller: { name: 'Plex', count: 2 }, hidden: { name: 'Sonarr', count: 1 } });
  });

  it('around leaves a rectangle\'s parts beside, above and below a hole', () => {
    const r = { x: 0, y: 0, w: 100, h: 30 };
    expect(around(r, null)).toEqual([r]);
    expect(around(r, { x: 200, y: 0, w: 10, h: 10 })).toEqual([r]);
    expect(around(r, { x: 60, y: 5, w: 20, h: 20 })).toEqual([
      { x: 0, y: 0, w: 60, h: 30 }, { x: 80, y: 0, w: 20, h: 30 }, { x: 60, y: 0, w: 20, h: 5 }, { x: 60, y: 25, w: 20, h: 5 }
    ]);
  });
});
