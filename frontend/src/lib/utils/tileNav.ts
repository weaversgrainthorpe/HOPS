import { modalDialogOpen } from './dialogKeys';

const CANDIDATE = '.entry, .folder-collapsed-tile';

/**
 * Spatial arrow-key navigation between dashboard tiles and collapsed folders.
 * Of all candidates in the requested half-plane, picks the closest centre,
 * weighting off-axis distance double. Anything inside [inert] is never a
 * candidate (folders open in place, so their items are ordinary candidates). Returns true if focus moved (caller should preventDefault).
 */
export function navigateTiles(direction: string, root: ParentNode = document): boolean {
	// A modal dialog owns the keyboard: arrow keys never move focus to a tile behind it.
	if (modalDialogOpen(document)) return false;
	const scope: ParentNode = root;

	const tiles = Array.from(scope.querySelectorAll<HTMLElement>(CANDIDATE)).filter((t) => {
		if (t.closest('[inert]')) return false;
		const r = t.getBoundingClientRect();
		return r.width > 0 || r.height > 0;
	});
	if (tiles.length === 0) return false;

	const active = document.activeElement;
	if (!(active instanceof HTMLElement) || !tiles.includes(active)) {
		tiles[0].focus();
		return true;
	}

	const from = active.getBoundingClientRect();
	const fromCx = from.left + from.width / 2;
	const fromCy = from.top + from.height / 2;
	const horizontal = direction === 'ArrowLeft' || direction === 'ArrowRight';

	let best: HTMLElement | null = null;
	let bestScore = Infinity;
	for (const t of tiles) {
		if (t === active) continue;
		const r = t.getBoundingClientRect();
		const dx = r.left + r.width / 2 - fromCx;
		const dy = r.top + r.height / 2 - fromCy;
		if (direction === 'ArrowRight' && dx <= 1) continue;
		if (direction === 'ArrowLeft' && dx >= -1) continue;
		if (direction === 'ArrowDown' && dy <= 1) continue;
		if (direction === 'ArrowUp' && dy >= -1) continue;
		const score = horizontal ? Math.abs(dx) + Math.abs(dy) * 2 : Math.abs(dy) + Math.abs(dx) * 2;
		if (score < bestScore) {
			bestScore = score;
			best = t;
		}
	}

	if (best) {
		best.focus();
		best.scrollIntoView?.({ block: 'nearest', behavior: smoothAllowed() ? 'smooth' : 'auto' });
		return true;
	}
	return false;
}

/**
 * Whether a script may scroll smoothly: the Animations setting the root layout puts on <html data-motion>
 * (UI rulebook 60): Always yes, Off no, On unless the device asks for reduced motion.
 */
function smoothAllowed(): boolean {
	if (typeof document === 'undefined') return false;
	const mode = document.documentElement.dataset.motion;
	if (mode === 'always') return true;
	if (mode === 'off') return false;
	try {
		return !window.matchMedia('(prefers-reduced-motion: reduce)').matches;
	} catch {
		return false;
	}
}
