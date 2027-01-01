// HOPS 3.1.0's text-colour rule, frozen (from c9cd3fb: frontend/src/lib/utils/colorContrast.ts and
// frontend/src/lib/layout/folderColours.ts), for the upgrade proof's ACCEPTED differences only: the
// proof re-draws the candidate with these 3.1.0 colours forced on exactly the items whose rule changed
// in 3.2, and that capture must then be pixel-identical to 3.1.0. Never import this into the app.

export type Rgb = [number, number, number];

export function parseHex(v: unknown): Rgb | null {
	if (typeof v !== 'string') return null;
	const m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.exec(v.trim());
	if (!m) return null;
	const h = m[1].length <= 4 ? [...m[1].slice(0, 3)].map((c) => c + c).join('') : m[1].slice(0, 6);
	const n = parseInt(h, 16);
	return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function luminance(c: Rgb): number {
	const [r, g, b] = c.map((x) => {
		const s = x / 255;
		return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
	});
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
function ratio(a: Rgb, b: Rgb): number {
	const la = luminance(a), lb = luminance(b);
	return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}

const WHITE_RGB: Rgb = [255, 255, 255];
const BLACK_RGB: Rgb = [0, 0, 0];
const MIN_TEXT_CONTRAST = 4.5;

/** 3.1.0's Auto: whichever of white / black has the higher WCAG 2 ratio (a tie goes to white). */
export function autoTextFor31(c: Rgb): 'light' | 'dark' {
	return ratio(c, WHITE_RGB) >= ratio(c, BLACK_RGB) ? 'light' : 'dark';
}

/** 3.1.0's text on a coloured tile or tab (the fill was the stored colour). */
export function textOn31(rgb: Rgb, mode?: string | null): '#ffffff' | '#000000' {
	const pick = mode === 'light' || mode === 'dark' ? mode : autoTextFor31(rgb);
	return pick === 'light' ? '#ffffff' : '#000000';
}

function toHex(c: Rgb): string {
	return '#' + c.map((x) => Math.round(Math.min(255, Math.max(0, x))).toString(16).padStart(2, '0')).join('');
}
function mix(c: Rgb, to: Rgb, t: number): Rgb {
	return [0, 1, 2].map((i) => c[i] + (to[i] - c[i]) * t) as Rgb;
}
function shadeKeeping(base: Rgb, to: Rgb, t: number, text: Rgb): string {
	for (let s = Math.round(t * 100); s > 0; s--) {
		const hex = toHex(mix(base, to, s / 100));
		if (ratio(parseHex(hex)!, text) >= MIN_TEXT_CONTRAST) return hex;
	}
	return toHex(base);
}

/** 3.1.0's colours of a coloured folder (the coloured branch of deriveFolderColours). */
export function folderColours31(rgb: Rgb, textColor?: string | null) {
	const autoLight = autoTextFor31(rgb) === 'light';
	const auto = autoLight ? WHITE_RGB : BLACK_RGB;
	const back = autoLight ? toHex(mix(rgb, BLACK_RGB, 0.18)) : shadeKeeping(rgb, BLACK_RGB, 0.18, auto);
	const front = autoLight ? shadeKeeping(rgb, WHITE_RGB, 0.14, auto) : toHex(mix(rgb, WHITE_RGB, 0.14));
	const base = toHex(rgb);
	const explicit = textColor === 'light' || textColor === 'dark';
	const text = explicit ? (textColor === 'light' ? '#ffffff' : '#000000') : autoLight ? '#ffffff' : '#000000';
	return { base, back, front, gradient: { from: front, to: base }, text };
}

/**
 * 3.1.0's open outlined folder with no colour of its own, on the dashboard (its FolderShape.svelte and Folder.svelte): its
 * edge was the theme's second text colour; its marks took the text around it, the page's own text colour.
 */
export const OUTLINE_31 = { edge: 'var(--text-secondary)', marks: 'var(--text-primary)' } as const;
