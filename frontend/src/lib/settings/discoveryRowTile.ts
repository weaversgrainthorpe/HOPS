// Discovery's results: the tile each row becomes. One icon per row, settled by the server with the
// tile dialog's lookup rule (tileIcon / tileIconUrl), unless the row's icon was changed: the list
// shows exactly that icon, and Add sends it, so the icon you see is the icon the tile gets.
import type { DiscoveryResult } from '$lib/utils/api';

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
