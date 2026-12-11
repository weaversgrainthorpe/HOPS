// Discovery's results: the tile each row becomes. One icon per row, settled by the server with the
// tile dialog's lookup rule (tileIcon / tileIconUrl), unless the row's icon was changed: the list
// shows exactly that icon, and Add sends it, so the icon you see is the icon the tile gets.
import type { DiscoveryResult, DiscoveryReplacement, ShownResult } from '$lib/utils/api';
import type { TileItem } from '$lib/types';

/**
 * The hover and screen-reader text of a scan row's blank placeholder icon (a scan's results,
 * Diagnostics). A site with no icon is normal, so a row says nothing more about it (Task 114).
 */
export const SITE_NO_ICON = 'This site has no icon';

/**
 * Diagnostics' words for a row whose tile gets an icon HOPS found for it, but no picture of the site's own icon to show
 * (phase 3.7b): the row shows the blank placeholder and says so.
 */
export const SITE_ICON_NOT_SHOWN = "This site has an icon of its own. It isn't shown here; the tile gets it when you add this site";

/**
 * The words of a row whose site has an icon of its own that HOPS no longer holds (pageIconHeld false: after a restart,
 * or past what HOPS keeps): the blank placeholder shows, and Add fetches the icon from the site again (phase 3.7b).
 */
export const SITE_ICON_NOT_HELD =
  "This site has an icon of its own, but HOPS no longer has it to show (it keeps them only until it restarts, and only up to a limit). Adding the site fetches its icon again";

/** The words of a row whose held picture didn't load (gone since the page was read: a new scan, or a restart). */
export const SITE_ICON_NOT_LOADED = "This site has an icon of its own, but HOPS couldn't show it here. Reload the page to try again";

/** Create detector's words when the site's own icon can't be offered (why first): what to do instead. */
export const CHOOSE_DETECTOR_ICON = 'To give the detector an icon, click Choose an icon.';

/**
 * Create detector's title signature for a row: its name only when that name is the page's own title
 * (rawFingerprint.nameSource 'title'). A name HOPS made from the host or address ("nas (port 8080)")
 * is in no page title, so a detector seeded with it would never match.
 */
export function titleSignature(r: Pick<DiscoveryResult, 'rawFingerprint' | 'suggestedName'>): string[] {
	const fp = (r.rawFingerprint ?? {}) as Record<string, unknown>;
	return fp.nameSource === 'title' && r.suggestedName ? [r.suggestedName] : [];
}

/**
 * Create detector's title words for a result of the latest scan (the wire's ShownResult): its name only when that
 * name is the page's own title (nameSource 'title'), as titleSignature.
 */
export function titleWords(r: Pick<ShownResult, 'nameSource' | 'name'>): string[] {
	return r.nameSource === 'title' && r.name ? [r.name] : [];
}

/** A row's icon: an Iconify name or an image address (at most one is set), or none. */
export interface RowIcon {
	icon?: string;
	iconUrl?: string;
	/** Text only (No icon). */
	noIcon?: boolean;
}

/** The row's chosen icon fields, when its overrides name one (icon or iconUrl). */
function overrideIcon(ov: Record<string, unknown> | undefined): RowIcon | null {
	if (!ov || !('icon' in ov || 'iconUrl' in ov)) return null;
	const icon = typeof ov.icon === 'string' && ov.icon ? ov.icon : undefined;
	const iconUrl = typeof ov.iconUrl === 'string' && ov.iconUrl ? ov.iconUrl : undefined;
	return { icon, iconUrl, ...(ov.noIcon === true ? { noIcon: true } : {}) };
}

/**
 * The icon the row shows and its tile gets: the row's stored choice, else the server's settled icon. It is not
 * changed on this page until Discovery moves to the new storage (phase 3.7): the tile's icon is set once it is
 * added (controller ruling, 2026-12-01).
 */
export function rowIcon(r: DiscoveryResult): RowIcon {
	const stored = overrideIcon(r.curateOverrides as Record<string, unknown> | undefined);
	if (stored) return stored;
	return { icon: r.tileIcon || undefined, iconUrl: r.tileIconUrl || undefined };
}

/** The icon as overrides: always both keys, so the server takes this icon (empty = none). */
export function iconOverrides(i: RowIcon): Record<string, unknown> {
	return { icon: i.icon ?? '', iconUrl: i.iconUrl ?? '', ...(i.noIcon ? { noIcon: true } : {}) };
}

// ---- Edit… (the tile dialog for a row) ----
// A row is edited with the tile dialog itself (EntryEditModal, forRow): every tile field. Its values
// are kept on the row (its overrides, saved with PATCH) and are what Add creates; the server checks
// them with a normal tile save's checks. Name and address stay in the row's own inputs too.

/**
 * The tile dialog's fields a row keeps besides its name and address (some of the server's resultOverrideKeys).
 * How it opens, its away address, its status check and its icon are not offered for a row until Discovery moves
 * to the new storage (3.7): they are set after the tile is added (controller rulings, 2026-12-01: a refusal, never
 * a converter between the dialog's link part or icon pointer and the row's own fields). The row's icon is sent
 * with every save as it is (rowOverrides).
 */
export const ROW_TILE_KEYS = [
	'description', 'iconBgColor', 'size', 'color', 'opacity', 'textOpacity', 'iconOpacity', 'textColor'
] as const;
export type RowTileKey = (typeof ROW_TILE_KEYS)[number];
/** A row's tile fields as chosen (absent = the tile's default). */
export type RowDraft = Partial<Record<RowTileKey, unknown>>;

/** The row's tile fields from its stored overrides. */
export function draftFromOverrides(ov: Record<string, unknown> | undefined): RowDraft {
	const out: RowDraft = {};
	for (const k of ROW_TILE_KEYS) if (ov && ov[k] !== undefined && ov[k] !== null) out[k] = ov[k];
	return out;
}

/** The tile dialog's starting values for a row: its name, address and chosen fields (no icon: see ROW_TILE_KEYS). */
export function rowEntry(r: DiscoveryResult, name: string, url: string, draft: RowDraft): TileItem {
	const e: Record<string, unknown> = {
		id: '', kind: 'link', name, link: { url, statusCheck: false },
		description: r.suggestedDesc ?? '',
		...draft
	};
	return e as unknown as TileItem;
}

/**
 * What the tile dialog's Done gives the row: its name, address and fields (its icon is the row's own, sent by
 * rowOverrides). Size only when one was picked (else the row's earlier size, else the dashboard's New item size).
 */
export function draftFromEntry(e: TileItem, picked: { size?: string }, prev: RowDraft): { name: string; url: string; draft: RowDraft } {
	const src = e as unknown as Record<string, unknown>;
	const draft: RowDraft = {};
	for (const k of ROW_TILE_KEYS) {
		if (k === 'size') continue;
		const v = src[k];
		if (v !== undefined && v !== null) draft[k] = v;
	}
	const size = picked.size ?? prev.size;
	if (size !== undefined) draft.size = size;
	return { name: e.name ?? '', url: e.link?.url ?? '', draft };
}

/** The overrides a row is saved with: name, address, its fields, the icon it shows, and the edited mark. */
export function rowOverrides(r: DiscoveryResult, name: string, url: string, draft: RowDraft, edited: boolean): Record<string, unknown> {
	return {
		...draft,
		name,
		url,
		...iconOverrides(rowIcon(r)),
		...(edited ? { edited: true } : {})
	};
}

// ---- Rows the scan replaced (old scans only) ----
// Before 3.2, near its end a scan with a home domain replaced a row found by address with the same
// service found by its name on the domain (the server deleted the old row). Scans no longer do (Task
// 110); this stays for those old scans, and for rows removed after the page listed them: a full
// reload drops them, and a tick or edit on one moves to its replacement when there is one. It can go
// with the server's scan_replaced_results record in a later release.

/**
 * The rows of `held` missing from `fresh`, each with its replacement in `fresh` (the server's record,
 * else an old scan's name-on-domain row that matched the same detector), or null when there is none.
 */
export function vanishedRows(
	held: DiscoveryResult[],
	fresh: DiscoveryResult[],
	replaced: Record<string, DiscoveryReplacement> | undefined
): { row: DiscoveryResult; by: DiscoveryResult | null }[] {
	const ids = new Set(fresh.map((r) => r.id));
	const out: { row: DiscoveryResult; by: DiscoveryResult | null }[] = [];
	for (const row of held) {
		if (ids.has(row.id)) continue;
		const known = replaced?.[row.id]?.byId;
		let by = known ? fresh.find((r) => r.id === known) ?? null : null;
		if (!by) {
			// 'dns/forward' rows come only from scans made before Task 110 removed home-domain guesses; those
			// scans stay stored, so this is kept.
			by = fresh.find((r) => r.detectorId === 'dns/forward' && (r.rawFingerprint as Record<string, unknown> | undefined)?.matchedCore === row.detectorId) ?? null;
		}
		out.push({ row, by });
	}
	return out;
}

/**
 * The one line for rows that vanished. `ticked`: how many of them were ticked; `moved`: how many of
 * those had their tick (and any edits, typed name or address) moved to a replacement; `replaced`:
 * whether every one of them has a known replacement (else the cause isn't claimed); `vanished`: all
 * rows that went (used when none was ticked).
 */
export function vanishedMessage(ticked: number, moved: number, replaced: boolean, vanished = ticked): string {
	const why = replaced
		? // Old scans only (before 3.2): see "Rows the scan replaced" above.
			'replaced while the scan finished (the same service was found by its name on your domain)'
		: 'removed from these results after this page listed them';
	if (ticked === 0) {
		const v = vanished === 1 ? '1 result was' : `${vanished} results were`;
		return `${v} ${why}. The list has been refreshed: check your changes and try again.`;
	}
	const n = ticked === 1 ? '1 of the ticked results was' : `${ticked} of the ticked results were`;
	if (moved === ticked) return `${n} ${why}. The list has been refreshed and their ticks and changes moved to the new rows: check them and click Add again.`;
	if (moved > 0) return `${n} ${why}. The list has been refreshed; ${moved} of them moved their ticks and changes to the new rows — check the ticks and click Add again.`;
	return `${n} ${why}. The list has been refreshed — check the ticks and click Add again.`;
}
