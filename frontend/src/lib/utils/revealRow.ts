/**
 * THE way a paged list shows a row you just added or changed (Task 67 fix round 1): the list moves to
 * the page that holds it (pageHolding), then the row is scrolled into view and briefly outlined with
 * the new-copy mark Settings › Dashboards gives a duplicated dashboard (app.css [data-copy-hit]: one
 * ring pulse where Animations allow motion, else a still outline, about 1.5 s). Used by Your icons,
 * Your backgrounds, Icon fingerprints and Detectors, so a row never lands unseen on another page.
 *
 * The caller first clears a search or filter that hides the row (as Settings › Dashboards clears a Find
 * that hides a new copy), then sets its page from pageHolding, then calls markRow.
 */
import { tick } from 'svelte';
import { animationsAllowed, GLOBAL_ANIMATIONS } from '$lib/editor/drag/dropAnimation';

export const ROW_MARK_MS = 1500;

/** The 1-based page holding the first row `match` finds, at `size` rows a page; null when none matches. */
export function pageHolding<T>(list: readonly T[], match: (row: T) => boolean, size: number): number | null {
	const i = list.findIndex(match);
	if (i < 0) return null;
	return Math.floor(i / Math.max(1, Math.floor(size) || 1)) + 1;
}

const timers = new WeakMap<Element, ReturnType<typeof setTimeout>>();

/**
 * Once the list has drawn: scroll the row `selector` finds into view and mark it briefly. False when
 * the row isn't on screen (nothing is marked).
 */
export async function markRow(selector: string): Promise<boolean> {
	await tick();
	const el = document.querySelector<HTMLElement>(selector);
	if (!el) return false;
	let motion = false;
	try {
		motion = animationsAllowed(GLOBAL_ANIMATIONS);
	} catch {
		motion = false; // can't tell: no motion
	}
	el.scrollIntoView?.({ block: 'nearest', behavior: motion ? 'smooth' : 'auto' });
	const was = timers.get(el);
	if (was) clearTimeout(was);
	el.setAttribute('data-copy-hit', motion ? 'pulse' : 'still');
	el.setAttribute('data-revealed', '');
	timers.set(
		el,
		setTimeout(() => {
			timers.delete(el);
			el.removeAttribute('data-copy-hit');
			el.removeAttribute('data-revealed');
		}, ROW_MARK_MS)
	);
	return true;
}
