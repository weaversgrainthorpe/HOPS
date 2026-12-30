import type { Background, Dashboard, DashSettings, Folder, Header, Item, Link, MaxTiles, Note, Placement, Script, Tab } from '#lib/generated/wire.ts';
import { WIRE_DASHBOARD_ANSWER_ONLY, WIRE_REQUIRED } from '#lib/generated/wire.ts';
import { SIZE_SPANS } from '#lib/generated/layout.ts';
import { droppedPaths } from './dropHidden';

// The wire form's shape, for tests (review #9 and review 4, finding 4): every key at its level is one of the
// generated types' (each `Required<…>` below has EVERY field of its generated type, so a field the Go model gains or
// loses fails svelte-check here: these key lists are the server's, never typed out by hand), and every key is in its
// right place: a placement only on what sits on a tab (never inside a folder), a tab-level folder with its open
// size, and an item's part (folder, link, note, script) only on its own kind.

type Obj = Record<string, unknown>;

export const placement: Required<Placement> = { x: 0, y: 0, w: 4, h: 4 };
export const maxTiles: Required<MaxTiles> = { cols: 4, rows: 3 };
export const background: Required<Background> = {
  kind: 'slideshow', color: '#000', picture: 'preset:a.jpg', images: ['preset:a.jpg'], opacity: 1, fit: 'cover', overlayOpacity: 0.5,
  overlayBlur: 2, interval: 30, transition: 'crossfade', transitionDuration: 1
};
export const link: Required<Link> = { url: 'https://a.example.com', awayUrl: 'https://b.example.com', openMode: 'newtab', statusCheck: true,
  timeoutSeconds: 5, mustContain: 'ok', upCodes: [{ from: 200, to: 299 }] };
export const note: Required<Note> = { shape: 'pinned', pin: 'round', pinColor: '#123456', pinMetal: 'brass', notePinAt: 'left', noteDroop: true,
  tape: 'corners', noteTail: 'left', noteFold: 'right' };
export const script: Required<Script> = { computer: 'h1', action: 'backup', showOutput: true, whenClicked: 'run', stopAfterMinutes: 5, signedInOnly: true };
export const folder: Required<Folder> = { open: true, contentSize: 'small', itemSizing: 'own', maxTiles, shape: 'rounded', tabPosition: 'left',
  minimisedIcon: 'own', showTitle: true, stopsStatusChecks: false, background, items: [] };
export const item: Required<Item> = { id: 'i', kind: 'link', placement, size: 'small', name: 'n', description: 'd', icon: 'mdi:home',
  iconBgColor: '#000', color: '#000', opacity: 1, textOpacity: 1, iconOpacity: 1, textColor: 'auto', folder, link, note, script };
export const tab: Required<Tab> = { id: 't', name: 'n', icon: 'mdi:home', iconBgColor: '#000', color: '#000', opacity: 1, textOpacity: 1,
  iconOpacity: 1, textColor: 'auto', stopsStatusChecks: false, background, items: [] };
export const header: Required<Header> = { left: 'own', leftText: 'l', title: 'own', titleText: 't' };
export const settings: Required<DashSettings> = { statusChecksEnabled: false, statusCheckIntervalMinutes: 1, statusCheckTimeoutSeconds: 1,
  editIdleTimeoutMinutes: 1, animatedFolderBackgrounds: true };
export const dashboard: Required<Dashboard> = { id: 'd', name: 'n', path: '/d', position: 0, revision: 1, adminOnly: false, newItemSize: 'small',
  header, settings, background, tabs: [] };
export const known: Record<string, string[]> = {
  dashboard: Object.keys(dashboard), header: Object.keys(header), settings: Object.keys(settings), background: Object.keys(background),
  tab: Object.keys(tab), item: Object.keys(item), placement: Object.keys(placement), folder: Object.keys(folder),
  maxTiles: Object.keys(maxTiles), link: Object.keys(link), upCode: ['from', 'to'], note: Object.keys(note), script: Object.keys(script)
};

/** Every key of tree (the wire form) not in its generated type, by where it is. */
export function unknownKeys(level: string, o: unknown, at = level): string[] {
  if (!o || typeof o !== 'object') return [];
  if (Array.isArray(o)) return o.flatMap((x, i) => unknownKeys(level, x, `${at}[${i}]`));
  const out: string[] = [];
  for (const [k, v] of Object.entries(o as Obj)) {
    if (!known[level].includes(k)) out.push(`${at}.${k}`);
    const sub = { header: 'header', settings: 'settings', background: 'background', tabs: 'tab', items: 'item', placement: 'placement',
      folder: 'folder', maxTiles: 'maxTiles', link: 'link', upCodes: 'upCode', note: 'note', script: 'script' }[k];
    if (sub) out.push(...unknownKeys(sub, v, `${at}.${k}`));
  }
  return out;
}

const REQUIRED_OF: Record<string, readonly string[]> = {
  dashboard: WIRE_REQUIRED.Dashboard, tab: WIRE_REQUIRED.Tab, item: WIRE_REQUIRED.Item, placement: WIRE_REQUIRED.Placement,
  folder: WIRE_REQUIRED.Folder, maxTiles: WIRE_REQUIRED.MaxTiles, link: WIRE_REQUIRED.Link, upCode: WIRE_REQUIRED.CodeRange,
  note: WIRE_REQUIRED.Note, script: WIRE_REQUIRED.Script, background: WIRE_REQUIRED.Background
};

/** Every key a save must carry (the generated WIRE_REQUIRED, from Go's `wire:"required"` tags) that tree leaves out,
 *  by where it is: the server refuses such a save by name (store.MissingField). */
export function missingKeys(level: string, o: unknown, at = level): string[] {
  if (!o || typeof o !== 'object') return [];
  if (Array.isArray(o)) return o.flatMap((x, i) => missingKeys(level, x, `${at}[${i}]`));
  const obj = o as Obj;
  const out = (REQUIRED_OF[level] ?? []).filter((k) => obj[k] === undefined).map((k) => `${at}.${k} (left out)`);
  for (const [k, v] of Object.entries(obj)) {
    const sub = { background: 'background', tabs: 'tab', items: 'item', placement: 'placement', folder: 'folder',
      maxTiles: 'maxTiles', link: 'link', upCodes: 'upCode', note: 'note', script: 'script' }[k];
    if (sub) out.push(...missingKeys(sub, v, `${at}.${k}`));
  }
  return out;
}

const PARTS = ['folder', 'link', 'note', 'script'] as const;

/** Every known key in the wrong place among `items` (on a tab when `onTab`, else inside a folder), by where it is:
 *  a placement inside a folder or missing on a tab; on a tab, a folder without its open box, and a tile with a size of
 *  its own (a tile's box is its size's square; only a note wider than that keeps w and h, as the server's checkPlace). */
export function misplacedInItems(items: unknown, onTab: boolean, at: string): string[] {
  const out: string[] = [];
  const walk = (list: Obj[] | undefined, onTab: boolean, at: string) => {
    (list ?? []).forEach((it, i) => {
      const here = `${at}[${i}]`;
      const kind = it.kind as string;
      const p = it.placement as Obj | undefined;
      if (!onTab && p !== undefined) out.push(`${here}.placement (inside a folder)`);
      if (onTab) {
        if (!p || typeof p.x !== 'number' || typeof p.y !== 'number') out.push(`${here}.placement (missing on a tab)`);
        else if (kind === 'folder' && (typeof p.w !== 'number' || typeof p.h !== 'number' || p.w === 0 || p.h === 0)) out.push(`${here}.placement (a folder without its size)`);
        else if ((p.w === undefined || p.w === 0) !== (p.h === undefined || p.h === 0)) out.push(`${here}.placement (w or h alone)`);
        else if (kind !== 'folder' && typeof p.w === 'number' && p.w !== 0) {
          const span = SIZE_SPANS[it.size as keyof typeof SIZE_SPANS] ?? SIZE_SPANS.medium;
          if (kind !== 'note') out.push(`${here}.placement (a tile with a size of its own: it is always its size's square)`);
          else if (p.w <= span) out.push(`${here}.placement (a note given its own width no wider than its size)`);
        }
      }
      for (const part of PARTS) {
        if (it[part] !== undefined && part !== kind) out.push(`${here}.${part} (on a ${kind})`);
      }
      if (kind === 'folder') walk((it.folder as { items?: Obj[] } | undefined)?.items, false, `${here}.folder.items`);
    });
  };
  walk(Array.isArray(items) ? (items as Obj[]) : undefined, onTab, at);
  return out;
}

/** Every known key in the wrong place in a dashboard (the wire form), by where it is. */
export function misplacedKeys(d: unknown): string[] {
  const dash = d as { tabs?: { items?: unknown }[] };
  return (dash.tabs ?? []).flatMap((t, i) => misplacedInItems(t.items, true, `dashboard.tabs[${i}].items`));
}

/** Everything wrong with a draft's shape: unknown keys (the read's own fields allowed at the top), misplaced ones and
 *  required ones left out. */
export function draftShapeProblems(d: unknown): string[] {
  const answerOnly: readonly string[] = WIRE_DASHBOARD_ANSWER_ONLY;
  const plain = JSON.parse(JSON.stringify(d)) as Obj;
  const top = Object.fromEntries(Object.entries(plain).filter(([k]) => !answerOnly.includes(k)));
  return [...unknownKeys('dashboard', top), ...misplacedKeys(plain), ...missingKeys('dashboard', plain)];
}

/** Everything wrong with what a save sends: no key outside the generated types at all, none misplaced, none required left out, and nothing
 *  the server would drop because another choice hides it (decision 4; dropHidden.ts mirrors its DropHidden). */
export function saveShapeProblems(body: unknown): string[] {
  const plain = JSON.parse(JSON.stringify(body)) as Obj;
  return [...unknownKeys('dashboard', plain), ...misplacedKeys(plain), ...missingKeys('dashboard', plain),
    ...droppedPaths(plain).map((p) => `${p} (a save drops it)`)];
}

/**
 * A test fixture, checked to be the wire form before any test uses it: every required key there, no key outside the generated types (a
 * dashboard may carry the read's own fields), none misplaced for where it sits (`onTab` for an item: on a tab, or
 * inside a folder). Throws at once, naming each problem, so a fixture in an old or impossible shape can't make a test
 * pass against data the server would never send. Returns the fixture unchanged.
 */
export function wireFixture<T>(v: T, level: 'dashboard' | 'tab' | 'item' = 'dashboard', onTab = true): T {
  const plain = JSON.parse(JSON.stringify(v)) as Obj;
  const problems =
    level === 'dashboard' ? draftShapeProblems(plain)
      : level === 'tab' ? [...unknownKeys('tab', plain), ...misplacedInItems(plain.items, true, 'tab.items'), ...missingKeys('tab', plain)]
        : [...unknownKeys('item', plain), ...misplacedInItems([plain], onTab, 'item'), ...missingKeys('item', plain)];
  if (problems.length) {
    const shown = problems.slice(0, 20); // a 5,000-tile fixture's every problem would bury the first
    const more = problems.length > shown.length ? `\n  and ${problems.length - shown.length} more` : '';
    throw new Error(`not a wire-form ${level} fixture:\n  ${shown.join('\n  ')}${more}`);
  }
  return v;
}

/**
 * For a fixture whose test is not about where things sit on the tab: `items` with a place each, in rows across the
 * 48-column grid, as the server would send them: a tile by its corner (its box is its Size's square), a folder by an
 * open box of 16 × 12 cells. An item that already has a placement keeps it. Nothing else changes.
 */
export function onTab<T>(items: T[]): T[] {
  let x = 0;
  let y = 0;
  let rowH = 0;
  return items.map((raw) => {
    const it = raw as Obj;
    if (it.placement) return raw;
    const folder = it.kind === 'folder';
    const w = folder ? 16 : (SIZE_SPANS[it.size as keyof typeof SIZE_SPANS] ?? SIZE_SPANS.medium);
    const h = folder ? 12 : w;
    if (x + w > 48) {
      x = 0;
      y += rowH;
      rowH = 0;
    }
    const placement = folder ? { x, y, w, h } : { x, y };
    x += w;
    rowH = Math.max(rowH, h);
    return { ...it, placement } as T;
  });
}
