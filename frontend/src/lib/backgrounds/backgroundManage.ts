/**
 * Background words and checks shared by the screens (Settings › Backgrounds, the background picker, removed pictures,
 * Check database), kept out of the components so they can be tested on their own. The list itself is the server's
 * (rework 3.4: PictureList); every name here is plain text, nothing is HTML.
 */

import { countWords, formatCount } from '#lib/utils/formatCount.ts';

const KINDS = ['dashboard', 'tab', 'folder'] as const;

function count(n: number, word: string): string {
	return `${n} ${word}${n === 1 ? '' : 's'}`;
}

function joinAnd(parts: string[]): string {
	if (parts.length <= 1) return parts.join('');
	return `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`;
}

/** "2 dashboards and 1 folder": how many of each kind use the picture. */
function usageCounts(uses: readonly { kind: string }[]): string {
	return joinAnd(
		KINDS.map((k) => [k, uses.filter((u) => u.kind === k).length] as const)
			.filter(([, n]) => n > 0)
			.map(([k, n]) => count(n, k))
	);
}

/**
 * The group heading's usage part (Task 46: every place is listed under it, so none is named here):
 * "used by 2 dashboards and 1 folder", or "not used". The kinds in the order its places are listed
 * (dashboards, tabs, folders); an icon's line is iconManage's (tiles first).
 */
export function usedByLine<U extends { kind: string }>(uses: readonly U[]): string {
	return uses.length === 0 ? 'not used' : `used by ${usageCounts(uses)}`;
}

/**
 * What happens to the places using a background once it is deleted anyway, a sentence for each kind of place there
 * is: the delete clears each (store.DeleteBackground: the choice goes, a slideshow loses the picture), so a dashboard
 * is drawn with no background (its theme's), a tab with its dashboard's, a folder with what's behind it.
 */
export function afterDeleteText(uses: readonly { kind: string; slideshow?: boolean }[]): string {
	const single = uses.filter((u) => !u.slideshow);
	const out: string[] = [];
	if (single.some((u) => u.kind === 'dashboard')) out.push("A dashboard shows its theme's plain background instead.");
	if (single.some((u) => u.kind === 'tab')) out.push("A tab shows its dashboard's background instead.");
	if (single.some((u) => u.kind === 'folder')) out.push('A folder shows what is behind it.');
	if (uses.some((u) => u.slideshow)) out.push('A slideshow goes on with its other backgrounds; one with none left shows what is behind it.');
	return out.join(' ');
}

/** "2.0 MB, 1920×1080", a background row's sizes as its details line says them; what isn't known is left out. */
export function rowSizeText(row: { bytes?: number; width?: number; height?: number; sizeUnread?: boolean }): string {
	const parts: string[] = [];
	if (row.bytes) parts.push(sizeText(row.bytes));
	if (row.width && row.height) parts.push(`${row.width}×${row.height}`);
	else if (row.sizeUnread) parts.push(SIZE_UNREAD);
	return parts.join(', ');
}

/** Said in a picture's facts when its size in pixels couldn't be read (it may be damaged; R3.4 review S3). */
export const SIZE_UNREAD = "size in pixels couldn't be read";

/** "2.0", "1,010.5": one decimal, in the one number style. */
function oneDecimal(n: number): string {
	const [whole, tenth] = n.toFixed(1).split('.');
	return `${formatCount(Number(whole))}.${tenth}`;
}

export function sizeText(bytes: number): string {
	if (bytes < 1024) return countWords(bytes, 'byte'); // "1 byte", "500 bytes": the one counted noun
	if (bytes < 1024 ** 2) return `${formatCount(Math.round(bytes / 1024))} KB`;
	if (bytes < 1024 ** 3) return `${oneDecimal(bytes / 1024 ** 2)} MB`;
	return `${oneDecimal(bytes / 1024 ** 3)} GB`;
}

/** A background's bigger view on hover (PreviewThumb's largeSize): about 320 px wide, at its own proportions. */
export const BACKGROUND_PREVIEW_SIZE = 320;

/** The picture types an upload may be (the server's own list). */
export const BACKGROUND_UPLOAD_TYPES = ['image/jpeg', 'image/png', 'image/gif', 'image/webp'] as const;

/** Why a chosen file can't be sent, in words, or null. */
export function backgroundTypeProblem(file: { type: string; name: string }): string | null {
	if ((BACKGROUND_UPLOAD_TYPES as readonly string[]).includes(file.type)) return null;
	return "That file isn't a picture HOPS can use. Choose a JPEG, PNG, GIF or WebP picture.";
}
