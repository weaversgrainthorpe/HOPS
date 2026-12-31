// Discovery's results (the latest scan's rows, the wire's ShownResult): the tile each row becomes. The icon a row
// shows is the icon its tile gets, by the server's rule (api resultTile): the one chosen in Edit…, else the one HOPS
// found, else the site's own page icon.
import { getHeldPageIcon, heldPageIconAddress, type ShownResult, type Edits } from '#lib/utils/api.ts';
import type { Link, PictureEntry } from '#lib/generated/wire.ts';
import type { TileItem } from '#lib/types/index.ts';
import type { DetectorSeed } from '#lib/settings/detectorPatterns.ts';
import { errorReasonShort } from '#lib/utils/errors.ts';
import { NO_ICON, PAGE_ICON, type PageIconChoice } from '#lib/icons/iconPointer.ts';

/**
 * The hover and screen-reader text of a scan row's blank placeholder icon (a scan's results,
 * Diagnostics). A site with no icon is normal, so a row says nothing more about it (Task 114).
 */
export const SITE_NO_ICON = 'This site has no icon';

/**
 * The words of a row whose site has an icon of its own that HOPS no longer holds (pageIconHeld false: after a restart,
 * or past what HOPS keeps): the blank placeholder shows, and Add fetches the icon from the site again (phase 3.7b).
 */
export const SITE_ICON_NOT_HELD =
  "This site has an icon of its own, but HOPS no longer has it to show (it keeps them only until it restarts, and only up to a limit). Adding the site fetches its icon again";

/** The words of a row whose held picture didn't load (gone since the page was read: a new scan, or a restart). */
export const SITE_ICON_NOT_LOADED = "This site has an icon of its own, but HOPS couldn't show it here. Reload the page to try again";

/**
 * The one placeholder a row's icon cell draws when it shows words instead of a picture (a scan's results,
 * Diagnostics): HOPS's default icon, as the icon field draws "Default icon" and search draws a tile.
 */
export const ROW_PLACEHOLDER_ICON = 'mdi:application-outline';

/** The words of a row whose tile gets no icon (No icon chosen in Edit…). */
export const ROW_NO_ICON = 'No icon: the tile shows its name only';

/** Create detector's words when the site's own icon can't be offered (why first): what to do instead. */
export const CHOOSE_DETECTOR_ICON = 'To give the detector an icon, click Choose an icon.';

/**
 * Create detector's title words for a result of the latest scan: its name only when that name is the page's own title
 * (nameSource 'title'). A name HOPS made from the host or address ("nas (port 8080)") is in no page title, so a
 * detector seeded with it would never match.
 */
export function titleWords(r: Pick<ShownResult, 'nameSource' | 'name'>): string[] {
  return r.nameSource === 'title' && r.name ? [r.name] : [];
}

/**
 * What a row's icon cell draws, by the server's rule for the tile it becomes:
 * - `none`: No icon chosen in Edit…;
 * - `pointer`: an icon (a built-in's key or one of yours), with its entry from the scan's `icons`;
 * - `page`: the site's own page icon, `held` when HOPS has its picture to show (never the site's address, R1);
 * - `blank`: nothing found (the placeholder).
 */
export type RowIcon =
  | { kind: 'none' }
  | { kind: 'pointer'; entry: PictureEntry }
  | { kind: 'page'; held: boolean }
  | { kind: 'blank' };


export function rowIcon(r: Pick<ShownResult, 'icon' | 'pageIconUrl' | 'pageIconHeld' | 'edits'>, icons: readonly PictureEntry[]): RowIcon {
  const pointer = (ref: string): RowIcon =>
    ref === NO_ICON ? { kind: 'none' } : { kind: 'pointer', entry: icons.find((e) => e.ref === ref) ?? { ref, name: '' } };
  const chosen = r.edits.icon;
  if (chosen === PAGE_ICON) return { kind: 'page', held: r.pageIconHeld };
  if (chosen) return pointer(chosen);
  if (r.icon) return pointer(r.icon);
  if (r.pageIconUrl || r.pageIconHeld) return { kind: 'page', held: r.pageIconHeld };
  return { kind: 'blank' };
}

/** The words a row's icon cell says instead of a picture ('' when a picture or an icon is drawn). */
export function rowIconWords(i: RowIcon, notLoaded: boolean): string {
  switch (i.kind) {
    case 'none':
      return ROW_NO_ICON;
    case 'blank':
      return SITE_NO_ICON;
    case 'page':
      return !i.held ? SITE_ICON_NOT_HELD : notLoaded ? SITE_ICON_NOT_LOADED : '';
    default:
      return '';
  }
}

/** Create detector's form, filled in from a row of the latest scan. */
function seedOf(r: ShownResult): DetectorSeed {
  return {
    name: r.name || `Service on ${r.host}`,
    category: r.categoryNote ? '' : r.category,
    ports: r.port ? [r.port] : [],
    // Never "a Server header is present": nearly every web server on that port sends one.
    rules: { 'title-contains': titleWords(r) },
    confidence: 'high'
  };
}

/**
 * Create detector (a scan's results and Diagnostics alike): the form filled in from the row, offering the site's own
 * icon when HOPS holds it (kept as one of your icons on Save). A site whose icon can't be offered says why in the
 * form, never silently left out.
 */
export async function detectorSeedFor(r: ShownResult): Promise<DetectorSeed> {
  const seed = seedOf(r);
  if (r.pageIconHeld) {
    try {
      seed.found = await getHeldPageIcon(r.id);
    } catch (e) {
      seed.foundNote = `${errorReasonShort(e)}. ${CHOOSE_DETECTOR_ICON}`;
    }
  } else if (r.pageIconUrl) {
    seed.foundNote = `${SITE_ICON_NOT_HELD}. ${CHOOSE_DETECTOR_ICON}`;
  }
  return seed;
}

/** What Create detector's Save says, on a scan's results and on Diagnostics alike (R3.7c c9, tenet 12): a new
 *  detector is used from the next scan or file check. */
export const detectorCreatedText = (name: string) => `Created "${name}". Your next scan or file check uses it.`;

// ---- Edit… (the tile dialog for a row) ----
// A row is edited with the tile dialog itself (EntryEditModal, forRow). Its values are the row's Edits (saved whole,
// PATCH /api/discovery/scan/results/{id}), and what Add creates; the server checks them with a normal tile save's
// checks. Name and address stay in the row's own inputs too. Its icon is a pointer, as a tile's ("page": the site's
// own page icon), and its link settings (how it opens, its away address, its status check) are the tile's own.

/**
 * The icon pointer a row's Edit… opens with: the one chosen in Edit…, else the one HOPS found, else the site's own
 * page icon when it has one (the server's resultTile rule), else none (the tile's default icon).
 */
function rowPointer(r: Pick<ShownResult, 'icon' | 'pageIconUrl' | 'pageIconHeld' | 'edits'>): string {
  return r.edits.icon || rowHopsPointer(r);
}

/**
 * HOPS's own icon for a row, whatever Edit… chose: the one HOPS found, else the site's own page icon, else none (the
 * tile's default icon). It is what an icon cleared by hand in a row's Edit… stands for (TileIconField emptyPointer),
 * as an empty icon is HOPS's on the server.
 */
export function rowHopsPointer(r: Pick<ShownResult, 'icon' | 'pageIconUrl' | 'pageIconHeld'>): string {
  return r.icon || (r.pageIconUrl || r.pageIconHeld ? PAGE_ICON : '');
}

/**
 * The site's own page icon as a row's Edit… offers it (undefined: the site has none): drawn from HOPS's held copy,
 * else said why not (never the site's address, R1).
 */
export function rowPageIcon(r: Pick<ShownResult, 'id' | 'pageIconUrl' | 'pageIconHeld'>): PageIconChoice | undefined {
  if (!r.pageIconUrl && !r.pageIconHeld) return undefined;
  return {
    ...(r.pageIconHeld ? { address: heldPageIconAddress(r.id) } : {}),
    notShown: `${SITE_ICON_NOT_HELD}.`,
    notLoaded: `${SITE_ICON_NOT_LOADED}.`
  };
}

/** The tile dialog's starting values for a row: its name and address as shown, and its Edits over what HOPS found. */
export function rowEntry(r: ShownResult, name: string, url: string): TileItem {
  const e = r.edits;
  const link: Link = { url, statusCheck: e.statusCheck === true };
  if (e.awayUrl) link.awayUrl = e.awayUrl;
  if (e.openMode) link.openMode = e.openMode;
  if (e.checkTimeoutSeconds) link.timeoutSeconds = e.checkTimeoutSeconds;
  if (e.checkMustContain) link.mustContain = e.checkMustContain;
  if (e.upCodes.length > 0) link.upCodes = e.upCodes.map((c) => ({ ...c }));
  const entry: Record<string, unknown> = {
    id: '', kind: 'link', name, link,
    description: e.description ?? r.description
  };
  const icon = rowPointer(r);
  if (icon) entry.icon = icon;
  if (e.colour) entry.color = e.colour;
  if (e.iconBacking) entry.iconBgColor = e.iconBacking;
  if (e.textColour) entry.textColor = e.textColour;
  if (e.opacity !== undefined) entry.opacity = e.opacity;
  if (e.textOpacity !== undefined) entry.textOpacity = e.textOpacity;
  if (e.iconOpacity !== undefined) entry.iconOpacity = e.iconOpacity;
  if (e.size) entry.size = e.size;
  return entry as unknown as TileItem;
}

/**
 * The row's Edits after the tile dialog's Save, whole: its name, address and every field as the dialog gives them,
 * marked edited. The icon as it opened is kept as the row had it (none chosen stays HOPS's); another one is that
 * pointer. Size only when one was picked (else the row's earlier size, else the dashboard's New item size at Add).
 * The status check's wait, words and codes are kept while it is Off, as a tile keeps them.
 */
export function editsFromEntry(r: ShownResult, e: TileItem, picked: { size?: string }): Edits {
  const src = e as unknown as Record<string, unknown>;
  const text = (k: string) => (typeof src[k] === 'string' ? (src[k] as string) : '');
  const num = (k: string) => (typeof src[k] === 'number' ? (src[k] as number) : undefined);
  const size = (picked.size ?? r.edits.size) as Edits['size'];
  const link: Partial<Link> = e.link ?? {};
  const pointer = (e.icon ?? '').trim();
  const statusCheck = link.statusCheck === true ? true : r.edits.statusCheck === undefined ? undefined : false;
  return {
    ...rowEdits(r, e.name ?? '', link.url ?? ''),
    description: text('description') === r.description ? undefined : text('description'), // '' is a description emptied
    icon: pointer === rowPointer(r) ? r.edits.icon : pointer,
    colour: text('color'),
    iconBacking: text('iconBgColor'),
    textColour: text('textColor'),
    opacity: num('opacity'),
    textOpacity: num('textOpacity'),
    iconOpacity: num('iconOpacity'),
    openMode: link.openMode,
    awayUrl: link.awayUrl ?? '',
    statusCheck,
    checkTimeoutSeconds: link.timeoutSeconds ?? 0,
    checkMustContain: link.mustContain ?? '',
    upCodes: (link.upCodes ?? []).map((c) => ({ ...c })),
    ...(size ? { size } : {}),
    edited: true
  };
}

/**
 * The row's Edits with the name and address shown in its own inputs: each the same as what HOPS found is saved as
 * none (HOPS's), so a later scan's own value isn't hidden behind a copy of it.
 */
export function rowEdits(r: ShownResult, name: string, url: string): Edits {
  return { ...r.edits, name: name === r.name ? '' : name, url: url === r.url ? '' : url };
}
