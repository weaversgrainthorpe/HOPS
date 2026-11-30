/**
 * THE read adapter of the data rework's phase 3.1 — REMOVED IN 3.2 (controller, 2026-11-30, Q1).
 *
 * The server now sends dashboards in the new wire form (design §4.1; the types are generated from the Go
 * model, $lib/generated/wire). Until phase 3.2 moves the renderer and the editor over to it, this one module
 * turns that answer into today's in-memory shape ($lib/types/layout), so every dashboard draws as before.
 * No other frontend file reads the new shape. fromWire.test.ts proves it, fixture by fixture, against what
 * today's server sent for the same data (backend/internal/api/testdata/read_cases.generated.json, made by the backend's TestReadCasesFile).
 *
 * An answer without the format number is today's form already (a kept copy from before), and is passed
 * through unchanged.
 */
import {
  READ_FORMAT,
  type Background,
  type Dashboard,
  type Item,
  type Look,
  type PictureEntry,
  type Tab,
  type WireDashboard,
  type WireIndexEntry
} from '$lib/generated/wire';
import { LAYOUT_VERSION } from '$lib/generated/layout';
import { sizeSpan } from '$lib/layout/geometry';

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
  const out: Obj = { id: e.id, name: e.name, path: e.path, order: e.position, revision: e.revision, display: e.display };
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
  const out: Obj = { id: d.id, name: d.name, path: d.path, order: d.position, revision: d.revision, display: d.display };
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

/** Where each picture the dashboard points at is drawn from, by its pointer. */
function pictureAddresses(icons: PictureEntry[] | undefined, backgrounds: PictureEntry[] | undefined) {
  const icon = new Map<string, string>();
  const bg = new Map<string, string>();
  for (const e of icons ?? []) if (e.address) icon.set(e.ref, e.address);
  for (const e of backgrounds ?? []) if (e.address) bg.set(e.ref, e.address);
  return { icon, bg };
}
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
 * icon, as today.
 */
function lookFromWire(l: Look, pics: Pics, tile: boolean): Obj {
  const out: Obj = {};
  const ref = l.icon ?? '';
  if (ref === 'none') {
    if (tile) out.noIcon = true;
  } else if (ref.startsWith('yours:') || ref.startsWith('app:')) {
    const at = pics.icon.get(ref);
    if (at) out.iconUrl = at;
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

/** A background as today's {type, value | images, …}; a picture by its address. */
function backgroundFromWire(b: Background | undefined, pics: Pics): Obj | undefined {
  if (!b) return undefined;
  const out: Obj = {};
  if (b.kind === 'colour') {
    out.type = 'color';
    out.value = b.color ?? '';
  } else if (b.kind === 'picture') {
    out.type = 'image';
    out.value = (b.picture && pics.bg.get(b.picture)) || '';
  } else if (b.kind === 'slideshow') {
    out.type = 'slideshow';
    out.images = (b.images ?? []).map((ref) => pics.bg.get(ref)).filter((a): a is string => !!a);
  } else {
    return undefined;
  }
  for (const k of ['opacity', 'fit', 'overlayOpacity', 'overlayBlur', 'interval', 'transition', 'transitionDuration'] as const) {
    if (b[k] !== undefined && b[k] !== '') out[k] = b[k];
  }
  return out;
}
