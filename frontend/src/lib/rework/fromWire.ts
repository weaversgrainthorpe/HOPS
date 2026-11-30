/**
 * THE adapter of the data rework's phases 3.1 and 3.2a — REMOVED IN 3.2b, when the renderer and the editor move
 * over to the new wire form (controller, 2026-11-30, Q1).
 *
 * The server sends dashboards in the new wire form (design §4.1; the types are generated from the Go model,
 * $lib/generated/wire), and since phase 3.2a takes a save ONLY in that form. Until 3.2b, this one module turns
 * that answer into today's in-memory shape ($lib/types/layout), so every dashboard draws as before
 * (fromWire.test.ts proves it, fixture by fixture, against what today's server sent for the same data,
 * backend/internal/api/testdata/read_cases.generated.json, made by the backend's TestReadCasesFile), and turns
 * today's shape back into the wire form for a save (dashboardToWire): one way in, one way out. No other
 * frontend file reads or writes the new shape.
 *
 * An answer without the format number is today's form already (a kept copy from before), and is passed
 * through unchanged.
 */
import {
  READ_FORMAT,
  type Background,
  type DashSettings,
  type Dashboard,
  type Folder,
  type Item,
  type Link,
  type Look,
  type Note,
  type PictureEntry,
  type Script,
  type Tab,
  type WireDashboard,
  type WireIndexEntry
} from '$lib/generated/wire';
import { LAYOUT_VERSION } from '$lib/generated/layout';
import { sizeSpan } from '$lib/layout/geometry';
import { parseUpCodes } from '$lib/editor/upCodes';

type Obj = Record<string, unknown>;

/** Whether an answer is in the wire form this module reads. */
export function isWireAnswer(resp: unknown): boolean {
  return !!resp && typeof resp === 'object' && (resp as Obj).format === READ_FORMAT;
}

/** GET /api/config (and its ?dashboard= form): the wire answer as today's document. */
export function configFromWire(resp: any): any {
  if (!isWireAnswer(resp)) return resp;
  const { format: _format, dashboards, ...rest } = resp as Obj;
  const list = Array.isArray(dashboards) ? dashboards : [];
  return {
    ...rest,
    schemaVersion: 3,
    layoutVersion: LAYOUT_VERSION,
    dashboards: list.map((d) =>
      d && typeof d === 'object' && (d as Obj).partial === true ? indexEntryFromWire(d as WireIndexEntry) : dashboardFromWire(d as WireDashboard)
    )
  };
}

/** GET /api/config/dashboard/<id>: the wire answer as today's. */
export function dashboardAnswerFromWire(resp: any): any {
  if (!isWireAnswer(resp) || !resp.dashboard || typeof resp.dashboard !== 'object') return resp;
  const { format: _format, dashboard, ...rest } = resp as Obj;
  return { ...rest, dashboard: dashboardFromWire(dashboard as WireDashboard) };
}

function indexEntryFromWire(e: WireIndexEntry): Obj {
  const out: Obj = { id: e.id, name: e.name, path: e.path, position: e.position, revision: e.revision, display: e.display };
  if (e.adminOnly) out.adminOnly = true;
  const header = headerFromWire(e.header);
  if (header) out.header = header;
  if (e.settings) out.settings = { ...e.settings };
  out.partial = true;
  return out;
}

/** One dashboard, whole, as today's in-memory LayoutDashboard. */
export function dashboardFromWire(d: WireDashboard): Obj {
  const pics = pictureAddresses(d.icons, d.backgrounds);
  const out: Obj = { id: d.id, name: d.name, path: d.path, position: d.position, revision: d.revision, display: d.display };
  if (d.adminOnly) out.adminOnly = true;
  if (d.newItemSize) out.newItemSize = d.newItemSize;
  const header = headerFromWire(d.header);
  if (header) out.header = header;
  if (d.settings) out.settings = { ...d.settings };
  const bg = backgroundFromWire(d.background, pics);
  if (bg) out.background = bg;
  if (d.signedOutView) out.signedOutView = true;
  out.tabs = (d.tabs ?? []).map((t) => tabFromWire(t, pics));
  return out;
}

/** Today's header: a left text, and the title (the dashboard's name, its own text, or none). */
function headerFromWire(h: Dashboard['header']): Obj | undefined {
  if (!h) return undefined;
  const out: Obj = {};
  if (h.leftText) out.leftText = h.leftText;
  if (h.title === 'none') out.showCenter = false;
  if (h.title === 'own' && h.titleText) out.centerTitle = h.titleText;
  return Object.keys(out).length ? out : undefined;
}

/**
 * Where each picture the dashboard points at is drawn from, by its pointer. Each address is also kept the other
 * way (address → pointer) for the save (dashboardToWire): today's shape names a picture by its address.
 */
function pictureAddresses(icons: PictureEntry[] | undefined, backgrounds: PictureEntry[] | undefined) {
  const icon = new Map<string, string>();
  const bg = new Map<string, string>();
  for (const e of icons ?? []) {
    if (!e.address) continue;
    icon.set(e.ref, e.address);
    iconPointers.set(e.address, e.ref);
  }
  for (const e of backgrounds ?? []) {
    if (!e.address) continue;
    bg.set(e.ref, e.address);
    backgroundPointers.set(e.address, e.ref);
    drawnBackgrounds.add(e.ref);
  }
  return { icon, bg };
}

/** Every picture address this page was sent, and the pointer it stands for (filled by every read). */
const iconPointers = new Map<string, string>();
const backgroundPointers = new Map<string, string>();
/** Every background pointer this page was sent an address for (the rest: pictures this HOPS can't draw). */
const drawnBackgrounds = new Set<string>();
type Pics = ReturnType<typeof pictureAddresses>;

function tabFromWire(t: Tab, pics: Pics): Obj {
  const out: Obj = { id: t.id, name: t.name, ...lookFromWire(t, pics, false) };
  if (t.stopsStatusChecks) out.statusChecksEnabled = false;
  const bg = backgroundFromWire(t.background, pics);
  if (bg) out.background = bg;
  out.root = { columns: 48, children: (t.items ?? []).map((it) => itemFromWire(it, pics)) };
  return out;
}

/**
 * A look as today's fields. The icon pointer becomes today's two fields: a built-in set icon by its name
 * (icon), a picture (yours, or a built-in app icon) by its address (iconUrl), No icon as noIcon on a tile. A
 * pointer with no address (a built-in this HOPS doesn't have, a picture whose file is gone) draws the generic
 * icon, as today, and is kept as iconRef (which the renderer doesn't read) so a save sends it back, never
 * dropping it silently.
 */
function lookFromWire(l: Look, pics: Pics, tile: boolean): Obj {
  const out: Obj = {};
  const ref = l.icon ?? '';
  if (ref === 'none') {
    if (tile) out.noIcon = true;
  } else if (ref.startsWith('yours:') || ref.startsWith('app:')) {
    const at = pics.icon.get(ref);
    if (at) out.iconUrl = at;
    else out.iconRef = ref;
  } else if (ref) {
    out.icon = ref;
  }
  for (const k of ['iconBgColor', 'color', 'opacity', 'textOpacity', 'iconOpacity', 'textColor'] as const) {
    if (l[k] !== undefined && l[k] !== '') out[k] = l[k];
  }
  return out;
}

function itemFromWire(it: Item, pics: Pics): Obj {
  if (it.kind === 'folder' && it.folder) return folderFromWire(it, pics);
  const out: Obj = { kind: 'tile', id: it.id, name: it.name };
  if (it.description) out.description = it.description;
  if (it.size) out.size = it.size;
  Object.assign(out, lookFromWire(it, pics, it.kind !== 'note'));
  if (it.kind === 'note' && it.note) {
    out.type = 'note';
    const n = it.note;
    for (const k of ['shape', 'pin', 'pinColor', 'pinMetal', 'notePinAt', 'tape', 'noteTail', 'noteFold'] as const) {
      if (n[k]) out[k] = n[k];
    }
    if (n.noteDroop) out.noteDroop = true;
  } else if (it.kind === 'script' && it.script) {
    out.type = 'sshScript';
    const s = it.script;
    // A signed-out view's script tile comes without what it runs (R17): left out, as today.
    if (s.computer) out.computer = s.computer;
    if (s.action) out.action = s.action;
    out.showOutput = s.showOutput;
    out.whenClicked = s.whenClicked;
    if (s.stopAfterMinutes !== undefined) out.stopAfterMinutes = s.stopAfterMinutes;
    out.signedInOnly = s.signedInOnly;
  } else if (it.link) {
    const l = it.link;
    out.type = 'link';
    if (l.url) out.url = l.url;
    if (l.awayUrl) out.awayUrl = l.awayUrl;
    if (l.openMode) out.openMode = l.openMode;
    // A check's rules are kept only while it is on (decision 4); off is today's absent check.
    if (l.statusCheck) {
      const check: Obj = { enabled: true };
      if (l.timeoutSeconds !== undefined) check.timeoutSeconds = l.timeoutSeconds;
      if (l.mustContain) check.mustContain = l.mustContain;
      if (l.upCodes?.length) check.upCodes = l.upCodes.map((r) => (r.from === r.to ? `${r.from}` : `${r.from}-${r.to}`)).join(', ');
      out.statusCheck = check;
    }
  }
  if (it.placement) {
    // A tile's box is its size's square, except a wide note's own box.
    const span = sizeSpan(it.size);
    out.placement = { x: it.placement.x, y: it.placement.y, w: it.placement.w || span, h: it.placement.h || span };
  }
  return out;
}

function folderFromWire(it: Item, pics: Pics): Obj {
  const f = it.folder!;
  const out: Obj = { kind: 'folder', id: it.id, name: it.name };
  if (it.description) out.description = it.description;
  Object.assign(out, lookFromWire(it, pics, false));
  out.display = f.open ? 'expanded' : 'collapsed';
  if (it.size) out.size = it.size;
  for (const k of ['contentSize', 'itemSizing', 'shape', 'tabPosition', 'minimisedIcon'] as const) {
    if (f[k]) out[k] = f[k];
  }
  if (f.maxTiles) out.maxTiles = { ...f.maxTiles };
  out.showTitle = f.showTitle;
  if (f.stopsStatusChecks) out.statusChecksEnabled = false;
  const bg = backgroundFromWire(f.background, pics);
  if (bg) out.background = bg;
  if (it.placement) out.placement = { x: it.placement.x, y: it.placement.y, w: it.placement.w ?? 0, h: it.placement.h ?? 0 };
  out.content = { children: (f.items ?? []).map((c) => itemFromWire(c, pics)) };
  return out;
}

/**
 * A background as today's {type, value | images, …}; a picture by its address. A picture this HOPS can't draw
 * is kept (pictureRef; a slideshow's whole list as imageRefs), which the renderer doesn't read, so a save sends
 * it back, never dropping it silently.
 */
function backgroundFromWire(b: Background | undefined, pics: Pics): Obj | undefined {
  if (!b) return undefined;
  const out: Obj = {};
  if (b.kind === 'colour') {
    out.type = 'color';
    out.value = b.color ?? '';
  } else if (b.kind === 'picture') {
    out.type = 'image';
    out.value = (b.picture && pics.bg.get(b.picture)) || '';
    if (b.picture && !out.value) out.pictureRef = b.picture;
  } else if (b.kind === 'slideshow') {
    out.type = 'slideshow';
    const refs = b.images ?? [];
    out.images = refs.map((ref) => pics.bg.get(ref)).filter((a): a is string => !!a);
    if ((out.images as string[]).length !== refs.length) out.imageRefs = [...refs];
  } else {
    return undefined;
  }
  for (const k of ['opacity', 'fit', 'overlayOpacity', 'overlayBlur', 'interval', 'transition', 'transitionDuration'] as const) {
    if (b[k] !== undefined && b[k] !== '') out[k] = b[k];
  }
  return out;
}

// ---- the way out: today's in-memory shape → the wire form, for a save (phase 3.2a; removed in 3.2b) ----------

/** Changes to a dashboard's own settings (absent key = unchanged, null = back to following the global one). */
export type SettingsChangesIn = Partial<Record<keyof DashSettings, string | number | boolean | null>>;

/** A dashboard the adapter couldn't put into the wire form: said in plain words, nothing is sent. */
export class WireSaveError extends Error {}

/**
 * Today's in-memory dashboard as the design §4.1 tree, with `changes` to its own settings applied, ready for
 * PUT /api/dashboards/{id}. Every value is passed as it is: what another choice hides is dropped and said by the
 * server (decision 4). Only what the wire form can't hold at all is left out here and said in `dropped` (a hidden
 * header left text; a picture kept under "use what's behind"). A picture whose address this page can't turn
 * back into its pointer (one picked from a list not yet moved to the new storage) refuses the save, saying which.
 */
export function dashboardToWire(d: Obj, changes?: SettingsChangesIn): { dashboard: Dashboard; dropped: string[] } {
  const dropped: string[] = [];
  const name = typeof d.name === 'string' ? d.name : '';
  const where = name.trim() ? `the dashboard "${name}"` : 'the dashboard';
  const out: Dashboard = {
    id: String(d.id ?? ''), name, path: typeof d.path === 'string' ? d.path : '',
    position: typeof d.position === 'number' ? d.position : 0, revision: typeof d.revision === 'number' ? d.revision : 0,
    adminOnly: d.adminOnly === true, tabs: []
  };
  if (typeof d.newItemSize === 'string' && d.newItemSize) out.newItemSize = d.newItemSize;
  const header = headerToWire(d.header as Obj | undefined, where, dropped);
  if (header) out.header = header;
  const settings = settingsToWire(d.settings as Obj | undefined, changes);
  if (settings) out.settings = settings;
  const bg = backgroundToWire(d.background as Obj | undefined, where, dropped);
  if (bg) out.background = bg;
  out.tabs = (Array.isArray(d.tabs) ? (d.tabs as Obj[]) : []).map((t) => tabToWire(t, dropped));
  return { dashboard: out, dropped };
}

function headerToWire(h: Obj | undefined, where: string, dropped: string[]): Dashboard['header'] {
  if (!h) return undefined;
  const out: NonNullable<Dashboard['header']> = {};
  const left = typeof h.leftText === 'string' ? h.leftText : '';
  if (left && h.showLeft === false) dropped.push(`${where}: its header's left text (it was hidden)`);
  else if (left) out.leftText = left;
  const own = typeof h.centerTitle === 'string' ? h.centerTitle : '';
  if (h.showCenter === false) out.title = 'none';
  else if (own) out.title = 'own';
  if (own) out.titleText = own; // with "no title", the server drops it and says so
  return Object.keys(out).length ? out : undefined;
}

const SETTING_KEYS = ['statusChecksEnabled', 'statusCheckIntervalMinutes', 'statusCheckTimeoutSeconds', 'editIdleTimeoutMinutes',
  'animatedFolderBackgrounds'] as const;

function settingsToWire(stored: Obj | undefined, changes: SettingsChangesIn | undefined): DashSettings | undefined {
  const out: Record<string, unknown> = {};
  for (const k of SETTING_KEYS) {
    const v = changes && k in changes ? changes[k] : stored?.[k];
    if (v === null || v === undefined || v === '') continue;
    if (k === 'statusChecksEnabled' || k === 'animatedFolderBackgrounds') out[k] = v === true || v === 'true';
    else out[k] = typeof v === 'number' ? v : Number(v);
  }
  return Object.keys(out).length ? (out as DashSettings) : undefined;
}

/** The pointer a picture's address stands for, or a WireSaveError saying which picture. */
function pointerOf(address: string, list: Map<string, string>, what: string): string {
  const known = list.get(address);
  if (known) return known;
  const app = /^\/api\/icons\/dashboard\/([^/]+)\.svg$/.exec(address);
  if (app && list === iconPointers) return `app:${app[1]}`;
  const preset = /^\/presets\/([^/]+)$/.exec(address);
  if (preset && list === backgroundPointers) return `preset:${preset[1]}`;
  throw new WireSaveError(`Not saved: HOPS can't save the picture chosen for ${what} yet. Choose another for it (a built-in one, ` +
    'one already on a dashboard, or none), then Save again.');
}

function lookToWire(n: Obj, what: string, tile: boolean): Look {
  const out: Look = {};
  if (tile && n.noIcon === true) out.icon = 'none';
  else if (typeof n.iconUrl === 'string' && n.iconUrl) out.icon = pointerOf(n.iconUrl, iconPointers, what);
  else if (typeof n.icon === 'string' && n.icon) out.icon = n.icon;
  else if (typeof n.iconRef === 'string' && n.iconRef) out.icon = n.iconRef; // one this HOPS can't draw, as read
  for (const k of ['iconBgColor', 'color', 'textColor'] as const) if (typeof n[k] === 'string' && n[k]) out[k] = n[k] as string;
  for (const k of ['opacity', 'textOpacity', 'iconOpacity'] as const) if (typeof n[k] === 'number') out[k] = n[k] as number;
  return out;
}

function tabToWire(t: Obj, dropped: string[]): Tab {
  const name = typeof t.name === 'string' ? t.name : '';
  const where = `the "${name}" tab`;
  const out: Tab = { id: String(t.id ?? ''), name, ...lookToWire(t, where, false), stopsStatusChecks: t.statusChecksEnabled === false, items: [] };
  const bg = backgroundToWire(t.background as Obj | undefined, where, dropped);
  if (bg) out.background = bg;
  const kids = ((t.root as Obj | undefined)?.children ?? []) as Obj[];
  out.items = kids.map((k) => itemToWire(k, name, true, dropped));
  return out;
}

function itemWhere(n: Obj, tab: string): string {
  const kind = n.kind === 'folder' ? 'folder' : n.type === 'note' ? 'note' : 'tile';
  return `the ${kind} "${typeof n.name === 'string' ? n.name : ''}" on the "${tab}" tab`;
}

function itemToWire(n: Obj, tab: string, onTab: boolean, dropped: string[]): Item {
  const where = itemWhere(n, tab);
  const out: Item = { id: String(n.id ?? ''), kind: 'link', name: typeof n.name === 'string' ? n.name : '' };
  if (typeof n.description === 'string' && n.description) out.description = n.description;
  if (typeof n.size === 'string' && n.size) out.size = n.size;
  const p = n.placement as Obj | undefined;
  if (n.kind === 'folder') {
    out.kind = 'folder';
    Object.assign(out, lookToWire(n, where, false));
    if (onTab && p) out.placement = { x: Number(p.x ?? 0), y: Number(p.y ?? 0), w: Number(p.w ?? 0), h: Number(p.h ?? 0) };
    const f: Folder = { open: n.display === 'expanded', showTitle: n.showTitle !== false, stopsStatusChecks: n.statusChecksEnabled === false, items: [] };
    for (const k of ['contentSize', 'itemSizing', 'shape', 'tabPosition', 'minimisedIcon'] as const) {
      if (typeof n[k] === 'string' && n[k]) f[k] = n[k] as string;
    }
    const mt = n.maxTiles as Obj | undefined;
    if (mt && typeof mt.cols === 'number' && typeof mt.rows === 'number') f.maxTiles = { cols: mt.cols, rows: mt.rows };
    const bg = backgroundToWire(n.background as Obj | undefined, where, dropped);
    if (bg) f.background = bg;
    f.items = (((n.content as Obj | undefined)?.children ?? []) as Obj[]).map((k) => itemToWire(k, tab, false, dropped));
    out.folder = f;
    return out;
  }
  const isNote = n.type === 'note';
  Object.assign(out, lookToWire(n, where, !isNote));
  if (onTab && p) {
    out.placement = { x: Number(p.x ?? 0), y: Number(p.y ?? 0) };
    // A tile's box is its size's square, so not sent; a wide note's own box is.
    const span = sizeSpan(typeof n.size === 'string' ? n.size : undefined);
    if (isNote && (Number(p.w) !== span || Number(p.h) !== span) && p.w && p.h) {
      out.placement.w = Number(p.w);
      out.placement.h = Number(p.h);
    }
  }
  if (isNote) {
    out.kind = 'note';
    const note: Note = { noteDroop: n.noteDroop === true };
    for (const k of ['shape', 'pin', 'pinColor', 'pinMetal', 'notePinAt', 'tape', 'noteTail', 'noteFold'] as const) {
      if (typeof n[k] === 'string' && n[k]) note[k] = n[k] as string;
    }
    out.note = note;
  } else if (n.type === 'sshScript') {
    out.kind = 'script';
    const s: Script = {
      computer: typeof n.computer === 'string' ? n.computer : '', action: typeof n.action === 'string' ? n.action : '',
      showOutput: n.showOutput !== false, whenClicked: typeof n.whenClicked === 'string' && n.whenClicked ? n.whenClicked : 'run',
      signedInOnly: n.signedInOnly !== false
    };
    if (typeof n.stopAfterMinutes === 'number') s.stopAfterMinutes = n.stopAfterMinutes;
    out.script = s;
  } else {
    const sc = n.statusCheck as Obj | undefined;
    const l: Link = { statusCheck: sc?.enabled === true };
    if (typeof n.url === 'string' && n.url) l.url = n.url;
    if (typeof n.awayUrl === 'string' && n.awayUrl) l.awayUrl = n.awayUrl;
    if (typeof n.openMode === 'string' && n.openMode) l.openMode = n.openMode;
    // The check's settings are sent as they are, on or off: with the check off, the server drops them and says so.
    if (sc && typeof sc.timeoutSeconds === 'number') l.timeoutSeconds = sc.timeoutSeconds;
    if (sc && typeof sc.mustContain === 'string' && sc.mustContain) l.mustContain = sc.mustContain;
    if (sc && typeof sc.upCodes === 'string' && sc.upCodes.trim()) {
      const parsed = parseUpCodes(sc.upCodes);
      if (!parsed.ok) throw new WireSaveError(`Not saved: the status codes of ${where} can't be read: ${parsed.error}. Correct them, then Save again.`);
      l.upCodes = parsed.ranges.map(([from, to]) => ({ from, to }));
    }
    out.link = l;
  }
  return out;
}

function backgroundToWire(b: Obj | undefined, where: string, dropped: string[]): Background | undefined {
  if (!b) return undefined;
  const of = `${where}'s background`;
  if (b.inherit === true) {
    // "Use what's behind": this level has no background of its own; a picture kept with it goes.
    if ((typeof b.value === 'string' && b.value) || (Array.isArray(b.images) && b.images.length)) {
      dropped.push(`${of}: its own picture or colour (it is set to use what's behind)`);
    }
    return undefined;
  }
  const out: Background = { kind: '' };
  const value = typeof b.value === 'string' ? b.value : '';
  const images = Array.isArray(b.images) ? (b.images as unknown[]).filter((x): x is string => typeof x === 'string' && x !== '') : [];
  if (b.type === 'color') {
    out.kind = 'colour';
    if (value) out.color = value;
  } else if (b.type === 'image') {
    out.kind = 'picture';
    if (value) out.picture = pointerOf(value, backgroundPointers, of);
    else if (typeof b.pictureRef === 'string' && b.pictureRef) out.picture = b.pictureRef; // one this HOPS can't draw, as read
  } else if (b.type === 'slideshow') {
    out.kind = 'slideshow';
    out.images = images.map((a) => pointerOf(a, backgroundPointers, of));
    // The pictures this HOPS can't draw go back too: in their places while the rest is as read, after the rest
    // once the slideshow was changed.
    const refs = Array.isArray(b.imageRefs) ? (b.imageRefs as unknown[]).filter((x): x is string => typeof x === 'string' && x !== '') : [];
    const unchanged = refs.filter((r) => drawnBackgrounds.has(r));
    if (refs.length) {
      out.images = unchanged.join('\n') === out.images.join('\n') ? refs : [...out.images, ...refs.filter((r) => !drawnBackgrounds.has(r))];
    }
    if (out.images.length === 0) delete out.images;
  } else {
    return undefined;
  }
  // What the kind doesn't use is sent too (the server drops it and says so), except pictures it can't name.
  if (out.kind !== 'slideshow' && images.length) {
    const named = images.flatMap((a) => (backgroundPointers.has(a) || /^\/presets\//.test(a) ? [pointerOf(a, backgroundPointers, of)] : []));
    if (named.length) out.images = named;
  }
  for (const k of ['fit', 'transition'] as const) if (typeof b[k] === 'string' && b[k]) out[k] = b[k] as string;
  for (const k of ['opacity', 'overlayOpacity', 'overlayBlur', 'interval', 'transitionDuration'] as const) {
    if (typeof b[k] === 'number') out[k] = b[k] as number;
  }
  return out;
}
