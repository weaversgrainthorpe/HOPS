// Discovery's results: the tile each row becomes. One icon per row, settled by the server with the
// tile dialog's lookup rule (tileIcon / tileIconUrl), unless the row's icon was changed: the list
// shows exactly that icon, and Add sends it, so the icon you see is the icon the tile gets.
import type { DiscoveryResult, DiscoveryReplacement } from '$lib/utils/api';
import type { Entry } from '$lib/types';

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
 * The icon the row shows and its tile gets: `chosen` (picked for this row on this page), else the
 * row's stored choice, else the server's settled icon.
 */
export function rowIcon(r: DiscoveryResult, chosen?: RowIcon | null): RowIcon {
	if (chosen) return chosen;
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

/** The tile dialog's fields a row keeps besides its name and address (the server's resultOverrideKeys). */
export const ROW_TILE_KEYS = [
	'description', 'icon', 'iconUrl', 'iconBgColor', 'noIcon', 'openMode', 'size', 'awayUrl', 'statusCheck',
	'color', 'opacity', 'textOpacity', 'iconOpacity', 'textColor'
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

/** The icon chosen for a row in its draft, or null when its draft names none. */
export function draftIcon(d: RowDraft | undefined): RowIcon | null {
	if (!d || !('icon' in d || 'iconUrl' in d || d.noIcon === true)) return null;
	return {
		icon: typeof d.icon === 'string' && d.icon ? d.icon : undefined,
		iconUrl: typeof d.iconUrl === 'string' && d.iconUrl ? d.iconUrl : undefined,
		...(d.noIcon === true ? { noIcon: true } : {})
	};
}

/** The tile dialog's starting values for a row: its name, address, shown icon and chosen fields. */
export function rowEntry(r: DiscoveryResult, name: string, url: string, draft: RowDraft): Entry {
	const shown = rowIcon(r, draftIcon(draft));
	const e: Record<string, unknown> = {
		id: '', type: 'link', name, url,
		description: r.suggestedDesc ?? '',
		openMode: 'newtab',
		...draft,
		icon: shown.icon ?? '',
		iconUrl: shown.iconUrl,
		noIcon: shown.noIcon
	};
	return e as unknown as Entry;
}

/**
 * What the tile dialog's Done gives the row: its name, address and fields. The icon is always named
 * (empty for none), so the shown icon is the tile's. Size only when one was picked (else the row's
 * earlier size, else the dashboard's New item size).
 */
export function draftFromEntry(e: Entry, picked: { size?: string }, prev: RowDraft): { name: string; url: string; draft: RowDraft } {
	const src = e as unknown as Record<string, unknown>;
	const draft: RowDraft = {};
	for (const k of ROW_TILE_KEYS) {
		if (k === 'size') continue;
		const v = src[k];
		if (v !== undefined && v !== null && !(k === 'noIcon' && v === false)) draft[k] = v;
	}
	draft.icon = typeof src.icon === 'string' ? src.icon : '';
	draft.iconUrl = typeof src.iconUrl === 'string' ? src.iconUrl : '';
	const size = picked.size ?? prev.size;
	if (size !== undefined) draft.size = size;
	return { name: e.name ?? '', url: e.url ?? '', draft };
}

/** The overrides a row is saved with: name, address, its fields, the icon it shows, and the edited mark. */
export function rowOverrides(r: DiscoveryResult, name: string, url: string, draft: RowDraft, edited: boolean): Record<string, unknown> {
	return {
		...draft,
		name,
		url,
		...iconOverrides(rowIcon(r, draftIcon(draft))),
		...(edited ? { edited: true } : {})
	};
}

// ---- Rows the scan replaced ----
// Near its end a scan with an internal domain replaces a row found by address with the same service
// found by its name on the domain (the server deletes the old row). The page's list then holds rows
// that are gone: a full reload drops them, and a tick or edit on one moves to its replacement.

/**
 * The rows of `held` missing from `fresh`, each with its replacement in `fresh` (the server's record,
 * else a forward-enum row that matched the same detector), or null when there is none.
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
			by = fresh.find((r) => r.detectorId === 'dns/forward' && (r.rawFingerprint as Record<string, unknown> | undefined)?.matchedCore === row.detectorId) ?? null;
		}
		out.push({ row, by });
	}
	return out;
}

/** The one line for ticked rows that vanished: how many, why, and what to do. */
export function vanishedMessage(ticked: number, moved: number, vanished = ticked): string {
	if (ticked === 0) {
		const v = vanished === 1 ? '1 result was' : `${vanished} results were`;
		return `${v} replaced while the scan finished (the same service was found by its name on your domain). The list has been refreshed: check your changes and try again.`;
	}
	const n = ticked === 1 ? '1 of the ticked results was' : `${ticked} of the ticked results were`;
	const why = `${n} replaced while the scan finished (the same service was found by its name on your domain).`;
	if (moved === ticked) return `${why} The list has been refreshed and the ticks and edits moved to the new rows: check them and press Add again.`;
	return `${why} The list has been refreshed — check the ticks and press Add again.`;
}
