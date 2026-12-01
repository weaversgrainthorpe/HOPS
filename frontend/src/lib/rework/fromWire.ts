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
  type Header,
  type Item,
  type Link,
  type Look,
  type Note,
  type Placement,
  type Script,
  type Tab,
  type WireDashboard,
  type WireIndexEntry
} from '$lib/generated/wire';
import { LAYOUT_VERSION } from '$lib/generated/layout';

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
  // The header is held as sent (phase 3.2b step 2).
  if (e.header) out.header = { ...e.header };
  if (e.settings) out.settings = { ...e.settings };
  out.partial = true;
  return out;
}

/** One dashboard, whole, as today's in-memory LayoutDashboard. */
export function dashboardFromWire(d: WireDashboard): Obj {
  const out: Obj = { id: d.id, name: d.name, path: d.path, position: d.position, revision: d.revision, display: d.display };
  // The icon entries are held as sent (phase 3.2b step 12): the items' and tabs' icons are drawn from them.
  out.icons = (d.icons ?? []).map((e) => ({ ...e }));
  // The background entries too (phase 3.2b step 13): the backgrounds' pictures are drawn from them.
  out.backgrounds = (d.backgrounds ?? []).map((e) => ({ ...e }));
  if (d.adminOnly) out.adminOnly = true;
  if (d.newItemSize) out.newItemSize = d.newItemSize as Dashboard['newItemSize'];
  if (d.header) out.header = { ...d.header };
  if (d.settings) out.settings = { ...d.settings };
  // Held as sent (phase 3.2b step 13): absent = use what's behind.
  if (d.background) out.background = structuredClone(d.background);
  if (d.signedOutView) out.signedOutView = true;
  out.tabs = (d.tabs ?? []).map((t) => tabFromWire(t));
  return out;
}

function tabFromWire(t: Tab): Obj {
  const out: Obj = { id: t.id, name: t.name, ...lookFromWire(t) };
  if (t.stopsStatusChecks) out.stopsStatusChecks = true;
  if (t.background) out.background = structuredClone(t.background);
  out.items = (t.items ?? []).map((it) => itemFromWire(it));
  return out;
}

/** A look as held: the icon pointer as sent (phase 3.2b step 12), and the colours and opacities. */
function lookFromWire(l: Look): Obj {
  const out: Obj = {};
  for (const k of ['icon', 'iconBgColor', 'color', 'opacity', 'textOpacity', 'iconOpacity', 'textColor'] as const) {
    if (l[k] !== undefined && l[k] !== '') out[k] = l[k];
  }
  return out;
}

function itemFromWire(it: Item): Obj {
  if (it.kind === 'folder' && it.folder) return folderFromWire(it);
  const out: Obj = { kind: it.kind, id: it.id, name: it.name };
  if (it.description) out.description = it.description;
  if (it.size) out.size = it.size;
  Object.assign(out, lookFromWire(it));
  if (it.kind === 'note' && it.note) {
    // The note part is held as sent (phase 3.2b step 8).
    out.note = { ...it.note };
  } else if (it.kind === 'script' && it.script) {
    // The script part is held as sent (phase 3.2b step 9); a signed-out view's comes without what it runs (R17).
    out.script = { ...it.script };
  } else if (it.link) {
    // The link part is held as sent (phase 3.2b step 7).
    out.link = { ...it.link, ...(it.link.upCodes ? { upCodes: it.link.upCodes.map((r) => ({ ...r })) } : {}) };
  }
  // Held as sent (phase 3.2b step 11): its top-left cell; a wide note's own box too.
  if (it.placement) out.placement = { ...it.placement };
  return out;
}

function folderFromWire(it: Item): Obj {
  const f = it.folder!;
  const out: Obj = { kind: 'folder', id: it.id, name: it.name };
  if (it.description) out.description = it.description;
  Object.assign(out, lookFromWire(it));
  if (it.size) out.size = it.size;
  if (it.placement) out.placement = { x: it.placement.x, y: it.placement.y, w: it.placement.w ?? 0, h: it.placement.h ?? 0 };
  // The folder part is held as sent (phase 3.2b steps 10 and 13).
  const { background, items, ...part } = f;
  out.folder = { ...part, ...(part.maxTiles ? { maxTiles: { ...part.maxTiles } } : {}), ...(background ? { background: structuredClone(background) } : {}),
    items: (items ?? []).map((c) => itemFromWire(c)) };
  return out;
}

// ---- the way out: today's in-memory shape → the wire form, for a save (phase 3.2a; removed in 3.2b) ----------

/**
 * Today's in-memory dashboard as the design §4.1 tree, ready for PUT /api/dashboards/{id}. Every value is passed as
 * it is: what another choice hides is dropped and said by the server (decision 4).
 */
export function dashboardToWire(d: Obj): { dashboard: Dashboard } {
  const name = typeof d.name === 'string' ? d.name : '';
  const out: Dashboard = {
    id: String(d.id ?? ''), name, path: typeof d.path === 'string' ? d.path : '',
    position: typeof d.position === 'number' ? d.position : 0, revision: typeof d.revision === 'number' ? d.revision : 0,
    adminOnly: d.adminOnly === true, tabs: []
  };
  if (typeof d.newItemSize === 'string' && d.newItemSize) out.newItemSize = d.newItemSize as Dashboard['newItemSize'];
  // The header is held in the wire form already (phase 3.2b step 2).
  if (d.header && Object.keys(d.header as Obj).length) out.header = { ...(d.header as Header) };
  // The dashboard's own settings are held in the wire form already (phase 3.2b step 3).
  if (d.settings && Object.keys(d.settings as Obj).length) out.settings = { ...(d.settings as DashSettings) };
  // The background is held in the wire form already (phase 3.2b step 13): sent as it is.
  if (d.background) out.background = structuredClone(d.background) as Background;
  out.tabs = (Array.isArray(d.tabs) ? (d.tabs as Obj[]) : []).map((t) => tabToWire(t));
  return { dashboard: out };
}

function lookToWire(n: Obj): Look {
  const out: Look = {};
  // The icon pointer is held in the wire form (phase 3.2b step 12): sent as it is.
  for (const k of ['icon', 'iconBgColor', 'color', 'textColor'] as const) if (typeof n[k] === 'string' && n[k]) (out as Record<string, unknown>)[k] = n[k];
  for (const k of ['opacity', 'textOpacity', 'iconOpacity'] as const) if (typeof n[k] === 'number') out[k] = n[k] as number;
  return out;
}

function tabToWire(t: Obj): Tab {
  const name = typeof t.name === 'string' ? t.name : '';
  const out: Tab = { id: String(t.id ?? ''), name, ...lookToWire(t), stopsStatusChecks: t.stopsStatusChecks === true, items: [] };
  if (t.background) out.background = structuredClone(t.background) as Background;
  const kids = (Array.isArray(t.items) ? t.items : []) as Obj[];
  out.items = kids.map((k) => itemToWire(k, true));
  return out;
}

function itemToWire(n: Obj, onTab: boolean): Item {
  const out: Item = { id: String(n.id ?? ''), kind: 'link', name: typeof n.name === 'string' ? n.name : '' };
  if (typeof n.description === 'string' && n.description) out.description = n.description;
  if (typeof n.size === 'string' && n.size) out.size = n.size as Item['size'];
  const p = n.placement as Obj | undefined;
  if (n.kind === 'folder') {
    out.kind = 'folder';
    Object.assign(out, lookToWire(n));
    if (onTab && p) out.placement = { x: Number(p.x ?? 0), y: Number(p.y ?? 0), w: Number(p.w ?? 0), h: Number(p.h ?? 0) };
    // The folder part is held in the wire form (phase 3.2b steps 10 and 13): sent as it is.
    const { items, ...part } = (n.folder ?? {}) as Obj;
    const f = structuredClone(part) as unknown as Folder;
    f.items = ((Array.isArray(items) ? items : []) as Obj[]).map((k) => itemToWire(k, false));
    out.folder = f;
    return out;
  }
  const isNote = n.kind === 'note';
  Object.assign(out, lookToWire(n));
  // Held in the wire form (phase 3.2b step 11): sent as it is.
  if (onTab && p) out.placement = { ...(p as unknown as Placement) };
  if (isNote) {
    out.kind = 'note';
    // The note part is held in the wire form (phase 3.2b step 8): sent as it is.
    out.note = n.note ? (structuredClone(n.note) as Note) : { noteDroop: false };
  } else if (n.kind === 'script') {
    out.kind = 'script';
    // The script part is held in the wire form (phase 3.2b step 9): sent as it is.
    out.script = n.script
      ? (structuredClone(n.script) as Script)
      : { computer: '', action: '', showOutput: true, whenClicked: 'run', signedInOnly: true };
  } else {
    // The link part is held in the wire form (phase 3.2b step 7): sent as it is.
    out.link = n.link ? (structuredClone(n.link) as Link) : { statusCheck: false };
  }
  return out;
}
