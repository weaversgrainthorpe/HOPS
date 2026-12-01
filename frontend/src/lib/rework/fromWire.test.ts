import { describe, expect, it } from 'vitest';
import { sizeSpan } from '$lib/layout/geometry';
import cases from '../../../../backend/internal/api/testdata/read_cases.generated.json';
import { configFromWire, dashboardAnswerFromWire, dashboardFromWire, dashboardToWire, isWireAnswer } from './fromWire';
import { READ_FORMAT } from '$lib/generated/wire';
import { LAYOUT_VERSION } from '$lib/generated/layout';
import { ICON_NAME_SETS } from '$lib/generated/lists';

// Every dashboard of the fixtures draws as before (data rework phase 3.1): the read adapter turns what the tables
// give into what today's server gave for the same data, every difference a named one below.

type Obj = Record<string, any>;

/** The paths where a and b differ. */
function differences(a: unknown, b: unknown, at = ''): string[] {
  if (Array.isArray(a) && Array.isArray(b)) {
    if (a.length !== b.length) return [`${at}: ${a.length} items, want ${b.length}`];
    return a.flatMap((x, i) => differences(x, b[i], `${at}[${i}]`));
  }
  if (a && b && typeof a === 'object' && typeof b === 'object') {
    const keys = new Set([...Object.keys(a as Obj), ...Object.keys(b as Obj)]);
    return [...keys].sort().flatMap((k) => differences((a as Obj)[k], (b as Obj)[k], `${at}.${k}`));
  }
  return Object.is(a, b) ? [] : [`${at}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`];
}

// The named differences. Each is something the upgrade changes on purpose and lists for the admin (design
// §5.3), or a value at its default that today's document spelled out and the new form leaves absent (one
// spelling for the default, decision 5). Applied to BOTH sides, so neither can hide a real difference.
const DEFAULTS: Obj = {
  // a key whose value here is what the renderer draws when it is absent
  showTitle: true,
  noIcon: false,
  noteDroop: false,
  iconUrl: '',
  icon: '',
  description: '',
  url: '',
  name: '',
  value: '',
  openMode: 'newtab',
  textColor: 'auto', // Auto, the default text colour, is stored absent (decision 5)
  adminOnly: false,
  statusChecksEnabled: true // on is the default (decision 7)
};
// 2.x leftovers and unknown fields the upgrade removes and lists (the converter's `leftover` and `unknown`), and
// `columns`, always 48.
const DROPPED = new Set(['order', 'showStatus', 'slug', 'theme', 'z', 'columns', 'tabExtra', 'futureKey', 'extra', 'custom',
  'x-extra', 'inherit']);
// A picture of yours: its address changes from the old folders to /pictures/<fingerprint> (design §2.4). Today's
// side is mapped through the case's own list (each old address to the one the tables serve that very picture at),
// so a tile drawn with another tile's picture is a difference (review 1, finding 7); the wire's side is as sent.
type Pics = Record<string, string>;

function tidy(v: unknown, key = '', pics: Pics = {}): unknown {
  if (Array.isArray(v)) return v.map((x) => tidy(x, key === 'images' ? 'image' : '', pics));
  if (typeof v === 'string' && (key === 'iconUrl' || key === 'value' || key === 'image') && v in pics) return pics[v];
  if (!v || typeof v !== 'object') return v;
  const o = v as Obj;
  const out: Obj = {};
  for (const [k, x] of Object.entries(o)) {
    if (x === null || x === undefined) continue; // absent and null are one: follow the default
    if (DROPPED.has(k)) continue;
    if (k in DEFAULTS && DEFAULTS[k] === x) continue;
    const t = tidy(x, k, pics);
    if (t !== undefined) out[k] = t;
  }
  if (key === 'statusCheck') {
    delete out.type; // HOPS 2's, never read
    delete out.interval; // HOPS 2's, never read: the dashboard's "Check every" decides
    // A check that is off holds no rules (decision 4) and draws as no check.
    if (out.enabled !== true) return undefined;
  }
  if (key === 'background') {
    if (o.inherit === true) return undefined; // "use what's behind": no background of its own
    // Decision 4: what a kind doesn't use is dropped. A slideshow's own values on another kind, and a colour's
    // fit (its overlay showed, so it is kept: owner, 2026-11-30, "Allow it, with sliders").
    if (out.type !== 'slideshow') for (const k of ['images', 'interval', 'transition', 'transitionDuration']) delete out[k];
    if (out.type === 'color') delete out.fit;
    if (out.type === 'slideshow') delete out.value;
  }
  if (key === 'settings' && Object.keys(out).length === 0) return undefined;
  if (key === 'header' && Object.keys(out).length === 0) return undefined;
  return out;
}

type ReadCase = { fixture: string; pictures: Pics; today: Obj[]; wire: Obj[]; todaySignedOut: Obj[]; wireSignedOut: Obj[] };

describe('the read adapter (removed in 3.2b)', () => {
  for (const c of cases as unknown as ReadCase[]) {
    for (const [who, todays, wires] of [['signed in', c.today, c.wire], ['signed out', c.todaySignedOut, c.wireSignedOut]] as const) {
      it(`draws every dashboard of ${c.fixture} as before, ${who}`, () => {
        expect(wires.length).toBe(todays.length);
        wires.forEach((wire, i) => {
          const today = todays[i];
          const got = tidy(dashboardFromWire(wire as any));
          const want = tidy(named(structuredClone(today), wire, c.pictures), '', c.pictures);
          const diff = differences(got, want);
          expect(diff, `${c.fixture} dashboard ${today.id}, ${who}`).toEqual([]);
        });
      });
    }
  }

  // The proof can see what it vouches for: pictures of yours, each its own, on tabs, tiles, folders and in a
  // slideshow; a wide note's own box; a side pin's droop; away addresses; a folder without its title; signed out.
  it('the cases hold what the proof needs', () => {
    const all = JSON.stringify(cases);
    const dev = (cases as unknown as ReadCase[]).find((c) => c.fixture === 'v32_dev.json')!;
    expect(new Set(Object.values(dev.pictures)).size).toBeGreaterThanOrEqual(6);
    for (const needed of ['"noteDroop":true', '"awayUrl"', '"showTitle":false', '"w":16']) expect(all).toContain(needed);
    expect(dev.wireSignedOut.length).toBeGreaterThan(0);
  });

  // A built-in set icon's colour (PictureEntry.color) is held with its entry, as sent (phase 3.2b step 12), but not
  // drawn: today's renderer draws a set icon with no colour from the library (Entry.svelte's ColoredIcon gets none;
  // ICON_COLORS is empty), so it changes nothing on screen (review 1, finding 19).
  it('a built-in icon\'s colour is held with its entry, as sent; the item holds only its pointer', () => {
    const d = dashboardFromWire({ id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false,
      display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true }, icons: [{ ref: 'mdi:server', color: '#ff0000' }],
      tabs: [{ id: 't', name: 'T', items: [{ id: 'a', kind: 'link', name: 'A', icon: 'mdi:server', link: { url: 'https://a.example.com', statusCheck: false } }] }]
    } as any) as Obj;
    const a = d.tabs[0].items[0];
    expect(a.icon).toBe('mdi:server');
    expect(JSON.stringify(a)).not.toContain('#ff0000');
    expect(d.icons).toEqual([{ ref: 'mdi:server', color: '#ff0000' }]);
  });

  it('a script tile: what it runs and when it stops for the admin; a viewer\'s comes without them', () => {
    const tile = (script: Obj) => (dashboardFromWire({ id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false,
      display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true },
      tabs: [{ id: 't', name: 'T', items: [{ id: 's', kind: 'script', name: 'S', script }] }] } as any) as Obj).tabs[0].items[0];
    expect(tile({ computer: 'h-1', action: 'backup', showOutput: true, whenClicked: 'run', stopAfterMinutes: 30, signedInOnly: true }))
      .toMatchObject({ kind: 'script', script: { computer: 'h-1', action: 'backup', showOutput: true, whenClicked: 'run', stopAfterMinutes: 30, signedInOnly: true } });
    // A viewer's comes without what it runs (R17), held as sent.
    const viewer = tile({ computer: '', action: '', showOutput: false, whenClicked: 'ask', signedInOnly: true });
    expect(viewer.script).toEqual({ computer: '', action: '', showOutput: false, whenClicked: 'ask', signedInOnly: true });
  });

  it('passes an answer in today\'s form through, and marks the converted one as today\'s document', () => {
    const today = { schemaVersion: 3, dashboards: [] };
    expect(configFromWire(today)).toBe(today);
    expect(isWireAnswer(today)).toBe(false);
    const doc = configFromWire({ format: READ_FORMAT, dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, revision: 2,
      adminOnly: false, display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true }, partial: true }],
      configRevision: 'abc', timeZone: 'UTC' });
    expect(doc).toEqual({ schemaVersion: 3, layoutVersion: LAYOUT_VERSION, configRevision: 'abc', timeZone: 'UTC',
      dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, revision: 2,
        display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true }, partial: true }] });
    const one = dashboardAnswerFromWire({ format: READ_FORMAT, revision: 2, configRevision: 'abc',
      dashboard: { id: 'd', name: 'D', path: '/d', position: 0, revision: 2, adminOnly: true, tabs: [], icons: [], backgrounds: [],
        display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false } } });
    expect(one.dashboard).toMatchObject({ id: 'd', position: 0, adminOnly: true, tabs: [] });
    expect(one.format).toBeUndefined();
  });

  it('holds each icon pointer, the background and both entry lists as sent', () => {
    const d = dashboardFromWire({
      id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false,
      display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true },
      background: { kind: 'slideshow', images: ['yours:2', 'preset:a.jpg', 'yours:9'] },
      icons: [{ ref: 'yours:1', name: 'NAS', address: '/pictures/aa.png' }, { ref: 'app:plex', address: '/api/icons/dashboard/plex.svg' },
        { ref: 'app:gone' }],
      backgrounds: [{ ref: 'yours:2', address: '/pictures/bb.jpg' }, { ref: 'preset:a.jpg', address: '/presets/a.jpg' }],
      tabs: [{ id: 't', name: 'T', stopsStatusChecks: true, items: [
        { id: 'a', kind: 'link', name: 'A', icon: 'yours:1', placement: { x: 0, y: 0 }, link: { url: 'https://a.example.com', statusCheck: false } },
        { id: 'b', kind: 'link', name: 'B', icon: 'app:plex', size: 'large', placement: { x: 4, y: 0 }, link: { url: 'https://b.example.com', statusCheck: true, upCodes: [{ from: 200, to: 299 }, { from: 404, to: 404 }] } },
        { id: 'c', kind: 'link', name: 'C', icon: 'app:gone', link: { statusCheck: false } },
        { id: 'n', kind: 'script', name: 'S', icon: 'none', script: { computer: '', action: '', showOutput: true, whenClicked: 'run', signedInOnly: true } }
      ] }]
    } as any) as Obj;
    // Phase 3.2b step 13: the background is held as sent, pointers and all (backgroundPointer.ts draws them), and
    // the background entries with the dashboard.
    expect(d.background).toEqual({ kind: 'slideshow', images: ['yours:2', 'preset:a.jpg', 'yours:9'] });
    expect(d.backgrounds).toEqual([{ ref: 'yours:2', address: '/pictures/bb.jpg' }, { ref: 'preset:a.jpg', address: '/presets/a.jpg' }]);
    const [a, b, c, s] = d.tabs[0].items;
    expect(d.tabs[0].stopsStatusChecks).toBe(true);
    // Phase 3.2b step 12: each icon is its pointer, as sent; the entries are held with the dashboard (iconPointer.ts
    // draws them).
    expect(d.icons).toEqual([{ ref: 'yours:1', name: 'NAS', address: '/pictures/aa.png' }, { ref: 'app:plex', address: '/api/icons/dashboard/plex.svg' },
      { ref: 'app:gone' }]);
    expect(a).toMatchObject({ icon: 'yours:1' });
    expect(a.placement).toEqual({ x: 0, y: 0 }); // held as sent: a tile's corner
    expect(b).toMatchObject({ icon: 'app:plex', placement: { x: 4, y: 0 },
      link: { url: 'https://b.example.com', statusCheck: true, upCodes: [{ from: 200, to: 299 }, { from: 404, to: 404 }] } });
    expect(c.icon).toBe('app:gone');
    expect(s).toMatchObject({ kind: 'script', icon: 'none' });
    for (const x of [a, b, c, s]) for (const k of ['iconUrl', 'noIcon', 'iconRef']) expect(x).not.toHaveProperty(k);
    expect(s.computer).toBeUndefined();
    expect(s.action).toBeUndefined();
  });
});

/**
 * The differences the upgrade makes on purpose, each listed for the admin (design §5.3), applied to today's
 * dashboard (a copy) so the rest is compared as it is. Each is narrow: it changes today's side only where the
 * wire shows that very change.
 */
function named(today: Obj, wire: Obj, pics: Pics = {}): Obj {
  const ids = new Set<string>();
  const walkWire = (items: Obj[] = []) => items.forEach((it) => { ids.add(it.id); walkWire(it.folder?.items); });
  (wire.tabs ?? []).forEach((t: Obj) => walkWire(t.items));
  const wireItem = new Map<string, Obj>();
  const index = (items: Obj[] = []) => items.forEach((it) => { wireItem.set(it.id, it); index(it.folder?.items); });
  (wire.tabs ?? []).forEach((t: Obj) => index(t.items));

  // The conversion counts as one save (phase 3.2): the stored revision is one past the old one, or 1 for none.
  if (wire.revision === (typeof today.revision === 'number' && today.revision >= 1 ? today.revision + 1 : 1)) today.revision = wire.revision;
  // Phase 3.2b step 1: the page holds the dashboard's place as `position`, as sent (the upgrade numbers the
  // dashboards in their old order: the store's conversion tests prove it); today's `order` is a leftover.
  today.position = wire.position;
  // Phase 3.2b step 2: the header is held as sent. A left side or title that was switched off is "none" (its
  // text dropped and listed, decision 4); its own text is "own".
  if (today.header) {
    const h = today.header;
    const out: Obj = {};
    if (h.showLeft === false) out.left = 'none';
    else if (h.leftText) Object.assign(out, { left: 'own', leftText: h.leftText });
    if (h.showCenter === false) out.title = 'none';
    else if (h.centerTitle) Object.assign(out, { title: 'own', titleText: h.centerTitle });
    today.header = out;
  }
  // A dashboard with no address gets /<its id> (listed: "no address").
  if (!today.path && wire.path === `/${today.id}`) today.path = wire.path;
  // Phase 3.2b step 6: a tile's kind is held as sent (link, note or script); today's `type` (absent = link) is it.
  // Phase 3.2b step 7: a link's own fields are held as sent, in its `link` part; a check that is off holds no rules
  // (decision 4), its codes are ranges.
  const kinds = (n: Obj) => {
    if (n.kind === 'tile') {
      n.kind = n.type === 'note' ? 'note' : n.type === 'sshScript' ? 'script' : 'link';
      delete n.type;
    }
    if (n.kind === 'link' || n.kind === 'note' || n.kind === 'script') {
      const sc = n.statusCheck && typeof n.statusCheck === 'object' ? n.statusCheck : undefined;
      const on = sc?.enabled === true;
      const link: Obj = { statusCheck: on };
      for (const k of ['url', 'awayUrl', 'openMode']) if (n[k] !== undefined) link[k] = n[k];
      if (on) {
        if (sc.timeoutSeconds !== undefined) link.timeoutSeconds = sc.timeoutSeconds;
        if (sc.mustContain) link.mustContain = sc.mustContain;
        if (sc.upCodes) link.upCodes = String(sc.upCodes).split(',').map((t) => t.trim()).filter(Boolean)
          .map((t) => { const [a, b] = t.split('-'); return { from: Number(a), to: Number(b ?? a) }; });
      }
      for (const k of ['url', 'awayUrl', 'openMode', 'statusCheck']) delete n[k];
      if (n.kind === 'link') n.link = link;
      // Phase 3.2b step 8: a note's own fields are held as sent, in its `note` part.
      const NOTE = ['shape', 'pin', 'pinColor', 'pinMetal', 'notePinAt', 'noteDroop', 'tape', 'noteTail', 'noteFold'];
      if (n.kind === 'note') {
        const note: Obj = { noteDroop: n.noteDroop === true };
        for (const k of NOTE) if (k !== 'noteDroop' && n[k] !== undefined) note[k] = n[k];
        n.note = note;
      }
      for (const k of NOTE) delete n[k];
      // Phase 3.2b step 11: a tile holds its corner only (its box is its Size's square); a wide note its own box.
      if (n.placement) {
        const pl = n.placement;
        const wide = n.kind === 'note' && pl.w > sizeSpan(n.size) && pl.h >= 1;
        n.placement = wide ? { x: pl.x, y: pl.y, w: pl.w, h: pl.h } : { x: pl.x, y: pl.y };
      }
    }
    (n.items ?? n.content?.children ?? []).forEach(kinds);
  };
  // Phase 3.2b step 12: a look's icon is held as the server's pointer: a set icon by its name, a picture by its
  // entry's ref (its address mapped through the case's own list, as tidy does), No icon on a tile as "none". A
  // picture whose entry has no address (its file gone) is the wire's own pointer for that very item.
  const entries: Obj[] = wire.icons ?? [];
  const wireTab = new Map<string, Obj>((wire.tabs ?? []).map((t: Obj) => [t.id, t]));
  const pointer = (n: Obj) => {
    const tile = n.kind === 'link' || n.kind === 'script';
    if (tile && n.noIcon === true) n.icon = 'none';
    else if (typeof n.iconUrl === 'string' && n.iconUrl) {
      const at = pics[n.iconUrl] ?? n.iconUrl;
      const e = entries.find((x) => x.address === at);
      const own = (n.items && !n.kind ? wireTab.get(n.id) : wireItem.get(n.id))?.icon;
      if (e) n.icon = e.ref;
      else if (own && !entries.find((x) => x.ref === own)?.address) n.icon = own;
    }
    delete n.iconUrl;
    delete n.noIcon;
  };
  // Phase 3.2b step 13: a background is held as sent: no inherit form (absent = use what's behind), its kind and
  // its pictures' pointers (an address mapped through the case's own list to its entry's ref; a built-in by its key).
  const bgEntries: Obj[] = wire.backgrounds ?? [];
  const picturePointer = (a: string) => {
    const at = pics[a] ?? a;
    const e = bgEntries.find((x) => x.address === at);
    if (e) return e.ref;
    const preset = /^\/presets\/([^/?]+)$/.exec(at);
    return preset ? `preset:${preset[1]}` : a;
  };
  const wireBackground = (b: Obj | undefined): Obj | undefined => {
    if (!b || typeof b !== 'object' || b.inherit === true || !b.type) return undefined;
    const out: Obj = { kind: b.type === 'color' ? 'colour' : b.type === 'image' ? 'picture' : 'slideshow' };
    if (b.type === 'color' && b.value) out.color = b.value;
    if (b.type === 'image' && b.value) out.picture = picturePointer(b.value);
    if (b.type === 'slideshow' && Array.isArray(b.images)) out.images = b.images.map(picturePointer);
    for (const k of ['opacity', 'fit', 'overlayOpacity', 'overlayBlur', 'interval', 'transition', 'transitionDuration']) {
      if (b[k] !== undefined) out[k] = b[k];
    }
    return out;
  };
  const background = (n: Obj) => {
    if (!('background' in n)) return;
    const b = wireBackground(n.background);
    if (b) n.background = b;
    else delete n.background;
  };
  const fix = (n: Obj) => {
    pointer(n);
    // Phase 3.2b step 4: a tab's or folder's gate is held as the server sends it (stopsStatusChecks).
    if ((n.items || n.kind === 'folder') && n.statusChecksEnabled === false) {
      delete n.statusChecksEnabled;
      n.stopsStatusChecks = true;
    }
    // HOPS 3.0.0's own name for a cross-fade (listed: an old name).
    if (n.background?.transition === 'fade') n.background.transition = 'crossfade';
    background(n);
    // A built-in icon of a set this HOPS doesn't have is removed and listed; the generic icon shows.
    if (typeof n.icon === 'string' && n.icon.includes(':') && !ICON_NAME_SETS.includes(n.icon.split(':')[0] as any) &&
        !n.icon.startsWith('app:') && wireItem.get(n.id) && !wireItem.get(n.id)!.icon) delete n.icon;
    // Decision 4: a note keeps only what its shape uses (the pin on a pinned note, the tape on a taped one, the
    // tail on a bubble, the fold on a sticky note; the droop only with a side pin), the rest dropped and listed.
    if (n.kind === 'note' && n.note) {
      const m = n.note;
      const shape = m.shape;
      if (shape !== 'pinned') { for (const k of ['pin', 'pinColor', 'pinMetal', 'notePinAt']) delete m[k]; m.noteDroop = false; }
      else if (m.noteDroop && m.notePinAt !== 'left' && m.notePinAt !== 'right') m.noteDroop = false;
      if (shape !== 'taped') delete m.tape;
      if (shape !== 'speech' && shape !== 'thought') delete m.noteTail;
      if (shape !== 'sticky') delete m.noteFold;
    }
    // Owner, 2026-11-28, "Kept while empty": a folder whose items keep their own size keeps its one size only
    // while it is empty (listed).
    if (n.kind === 'folder' && n.itemSizing === 'own' && n.content?.children?.length) delete n.contentSize;
    const kids: Obj[] | undefined = n?.items ?? n.content?.children;
    if (kids) {
      // A 3.2 development build's script tiles are removed and listed (owner, 2026-11-29: helpers are new in 3.2,
      // so no released data has them).
      const kept = kids.filter((k) => !(k.kind === 'script' && !ids.has(k.id)));
      kids.splice(0, kids.length, ...kept);
      kids.forEach(fix);
    }
  };
  if (today.background?.transition === 'fade') today.background.transition = 'crossfade';
  // Phase 3.2b step 12: the dashboard holds its icon entries as sent.
  today.icons = structuredClone(wire.icons ?? []);
  // A background whose pictures HOPS couldn't find (not an address HOPS serves pictures at) is removed and
  // listed: what's behind shows.
  const unfound = (b: Obj | undefined) => !!b && (b.images ?? [b.value]).every((a: string) => typeof a === 'string' && a.startsWith('/api/'));
  if (!wire.background && unfound(today.background)) delete today.background;
  background(today);
  // Phase 3.2b step 13: the dashboard holds its background entries as sent.
  today.backgrounds = structuredClone(wire.backgrounds ?? []);
  // Phase 3.2b step 5: a tab holds its tiles and folders as `items`, as sent (its 48 columns are fixed).
  (today.tabs ?? []).forEach((t: Obj) => {
    t.items = t.root?.children ?? [];
    delete t.root;
  });
  (today.tabs ?? []).forEach(kinds);
  (today.tabs ?? []).forEach(fix);
  // Phase 3.2b step 10: a folder's own fields are held as sent, in its `folder` part (open, not display; items,
  // not content.children).
  const PART = ['contentSize', 'itemSizing', 'maxTiles', 'shape', 'tabPosition', 'minimisedIcon', 'showTitle', 'background'];
  const folders = (list: Obj[] = []) => list.forEach((n) => {
    if (n?.kind !== 'folder') return;
    const part: Obj = { open: n.display === 'expanded', stopsStatusChecks: n.stopsStatusChecks === true };
    for (const k of PART) if (n[k] !== undefined) part[k] = n[k];
    part.items = n.content?.children ?? [];
    for (const k of [...PART, 'display', 'stopsStatusChecks', 'content']) delete n[k];
    n.folder = part;
    folders(part.items);
  });
  (today.tabs ?? []).forEach((t: Obj) => folders(t.items));
  return today;
}

// The way out (phase 3.2a; removed in 3.2b): what the page holds goes back to the server as the very tree it was
// sent, for every dashboard of every case, so a save that changes nothing sends nothing changed.
describe('the save adapter (removed in 3.2b)', () => {
  const treeOf = (w: Obj): Obj => {
    const { display: _d, icons: _i, backgrounds: _b, signedOutView: _s, ...rest } = w;
    return rest;
  };
  for (const c of cases as unknown as ReadCase[]) {
    it(`sends every dashboard of ${c.fixture} back as it was read`, () => {
      for (const wire of c.wire) {
        const { dashboard } = dashboardToWire(dashboardFromWire(structuredClone(wire) as any));
        expect(differences(JSON.parse(JSON.stringify(dashboard)), treeOf(wire)), `${c.fixture} ${wire.id}`).toEqual([]);
      }
    });
  }

  // Pictures this HOPS can't draw (a built-in it doesn't have, a picture whose file is gone): their entries come
  // with no address, and a save never loses them (review 1 of 3.2a, finding 2).
  const missing: Obj = {
    id: 'm', name: 'M', path: '/m', position: 0, revision: 2, adminOnly: false,
    display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true },
    background: { kind: 'slideshow', images: ['yours:9', 'yours:2', 'preset:gone.jpg'] },
    icons: [{ ref: 'yours:5', name: 'Gone' }, { ref: 'app:gone' }, { ref: 'yours:1', name: 'NAS', address: '/pictures/aa.png' }],
    backgrounds: [{ ref: 'yours:2', address: '/pictures/bb.jpg' }, { ref: 'yours:9', name: 'No file' }, { ref: 'preset:gone.jpg' },
      { ref: 'yours:7', name: 'No file either' }],
    tabs: [{ id: 't', name: 'T', icon: 'app:gone', stopsStatusChecks: false, background: { kind: 'picture', picture: 'yours:7' }, items: [
      { id: 'a', kind: 'link', name: 'A', icon: 'yours:5', placement: { x: 0, y: 0 }, link: { url: 'https://a.example.com', statusCheck: false } },
      { id: 'b', kind: 'link', name: 'B', icon: 'yours:1', placement: { x: 4, y: 0 }, link: { url: 'https://b.example.com', statusCheck: false } },
      { id: 'f', kind: 'folder', name: 'F', icon: 'app:gone', placement: { x: 8, y: 0, w: 8, h: 8 },
        folder: { open: true, showTitle: true, stopsStatusChecks: false, background: { kind: 'picture', picture: 'yours:7' }, items: [] } }
    ] }]
  };

  it('sends back a picture this HOPS can\'t draw as it was read, never dropping it', () => {
    const { dashboard } = dashboardToWire(dashboardFromWire(structuredClone(missing) as any));
    expect(differences(JSON.parse(JSON.stringify(dashboard)), treeOf(missing))).toEqual([]);
  });

  it('a pointer chosen in its place is sent as it is, the ones it can\'t draw too (phase 3.2b steps 12 and 13)', () => {
    const d = dashboardFromWire(structuredClone(missing) as any) as Obj;
    const [a] = d.tabs[0].items;
    a.icon = 'yours:1'; // a pointer the dashboard already holds, picked for another tile
    d.background.images = ['preset:a.jpg', 'yours:2', 'yours:9'];
    d.tabs[0].background.picture = 'yours:2';
    const { dashboard } = dashboardToWire(d);
    expect(dashboard.tabs[0].items[0].icon).toBe('yours:1');
    expect(dashboard.tabs[0].background).toEqual({ kind: 'picture', picture: 'yours:2' });
    expect(dashboard.background).toEqual({ kind: 'slideshow', images: ['preset:a.jpg', 'yours:2', 'yours:9'] });
  });

  const base = (extra: Obj = {}): Obj => ({ id: 'd', name: 'D', path: '/d', position: 3, revision: 4, tabs: [], ...extra });

  it('sends the dashboard\'s own settings as the page holds them (the wire form)', () => {
    const d = base({ settings: { statusCheckIntervalMinutes: 5, animatedFolderBackgrounds: false } });
    const { dashboard } = dashboardToWire(d);
    expect(dashboard.settings).toEqual({ statusCheckIntervalMinutes: 5, animatedFolderBackgrounds: false });
    expect(dashboardToWire(base()).dashboard.settings).toBeUndefined();
    expect(dashboard).toMatchObject({ position: 3, revision: 4, adminOnly: false });
  });

  it('sends what another choice hides, for the server to drop and say', () => {
    const d = base({
      header: { left: 'none', leftText: 'Hi', title: 'none', titleText: 'Mine' },
      // A colour background with a fit (a picture's): sent, for the server to drop and say (decision 4).
      background: { kind: 'colour', color: '#123456', fit: 'cover' },
      tabs: [{ id: 't', name: 'T', items: [
        { kind: 'note', id: 'n', name: 'N', note: { shape: 'speech', pin: 'round', noteDroop: false }, placement: { x: 0, y: 0 } },
        { kind: 'link', id: 'a', name: 'A', link: { url: 'https://a.example.com', statusCheck: false, mustContain: 'ok', upCodes: [{ from: 200, to: 299 }] },
          placement: { x: 4, y: 0 } }
      ] }]
    });
    const { dashboard } = dashboardToWire(d);
    expect(dashboard.header).toEqual({ left: 'none', leftText: 'Hi', title: 'none', titleText: 'Mine' }); // held and sent as is
    expect(dashboard.background).toEqual({ kind: 'colour', color: '#123456', fit: 'cover' });
    expect(dashboard.tabs[0].items[0]).toEqual({ id: 'n', kind: 'note', name: 'N', placement: { x: 0, y: 0 }, note: { shape: 'speech', pin: 'round', noteDroop: false } });
    expect(dashboard.tabs[0].items[1].link).toEqual({ url: 'https://a.example.com', statusCheck: false, mustContain: 'ok', upCodes: [{ from: 200, to: 299 }] });
    expect(dashboard).not.toHaveProperty('dropped');
  });

  it('sends an icon and a background as their pointers, as held (phase 3.2b steps 12 and 13)', () => {
    const d = base({ tabs: [{ id: 't', name: 'Home', icon: 'app:plex', background: { kind: 'slideshow', images: ['preset:a.jpg'] },
      items: [] }] });
    const { dashboard } = dashboardToWire(d);
    expect(dashboard.tabs[0]).toMatchObject({ icon: 'app:plex', background: { kind: 'slideshow', images: ['preset:a.jpg'] } });
  });
});
