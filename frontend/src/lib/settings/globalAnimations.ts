/**
 * The global "Animations" setting (display.animations: on / off / always) for pages outside a
 * dashboard (Settings › HOPS helpers): read from the settings themselves, the same list Global
 * settings shows, not from a dashboard. Until it is known (not loaded yet, or the load failed) nothing
 * outside a dashboard animates: motion is decoration, and the page itself is unaffected.
 */
import { writable, get, type Readable } from 'svelte/store';
import { listSettings } from '#lib/utils/api.ts';

export type GlobalAnimations = 'on' | 'off' | 'always';

/** null: not known (no motion). */
export const globalAnimations = writable<GlobalAnimations | null>(null);

/** A value as stored, or null when it isn't one of the three. */
export function animationsValue(v: unknown): GlobalAnimations | null {
	return v === 'on' || v === 'off' || v === 'always' ? v : null;
}

/** Ask HOPS for the setting (Global settings also sets it as it loads and saves). */
export async function loadGlobalAnimations(): Promise<void> {
	try {
		const { settings } = await listSettings();
		const v = animationsValue(settings.find((s) => s.key === 'display.animations')?.value);
		if (v) globalAnimations.set(v);
	} catch {
		// nsf: allow When the setting isn't known, nothing outside a dashboard moves; it is decoration only, and the page shows the same.
	}
}

/**
 * AU7 (Task 80 fix round 1): once a page outside a dashboard has asked for the setting, read it again
 * on each real return to this tab (`returns`: config.ts settingsReturn), so a change made in another tab
 * shows. Returns the unsubscriber.
 */
export function reloadAnimationsOnReturn(returns: Readable<number>): () => void {
	let first = true;
	return returns.subscribe(() => {
		if (first) {
			first = false;
			return;
		}
		if (get(globalAnimations) !== null) void loadGlobalAnimations();
	});
}
