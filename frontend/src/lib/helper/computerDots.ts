// Remote script tiles' dots: whether each tile's computer is connected, shown before anyone clicks.
//
// - The state comes from the HOPS helper's live link (GET /api/runs/computers), never from a probe:
//   remote script tiles stay out of status checks, Dead links and failure history.
// - One request per dashboard on the page (at once, then every pollMs while the page is visible),
//   however many remote script tiles it has: no per-tile requests.
// - A failed request is said: the dots go grey ("HOPS couldn't say…"), never green, and the last
//   answer is dropped so an old "connected" can't stand in for a fresh one.
// - Signed-in-only tiles: HOPS leaves them out for a signed-out caller, and the dot isn't drawn for
//   them while this page isn't signed in, so nothing of their computer shows. Signing in or out asks
//   again at once (the answer for the other side is dropped first).

import { writable, get, type Readable } from 'svelte/store';
import { formatDuration, hopsNow } from '#lib/utils/dateTime.ts';
import { RunError, runApi, visitorCantRun, type ComputerState } from './runApi';
import { isAuthenticated } from '#lib/stores/auth.ts';

export interface DashboardComputers {
	/** The last answer, by tile id. Absent until HOPS answers, and after a failed ask. */
	tiles?: Record<string, ComputerState>;
	/** Why the last ask failed (shown on the dots). */
	error?: string;
}

export interface ComputerDotsDeps {
	/** The ask; `signal` aborts it (the ask timed out, or a newer one replaced it). */
	computerStates(dashboardId: string, signal: AbortSignal): Promise<Record<string, ComputerState>>;
	/** False while the page is hidden: the timer skips its ask. */
	visible?(): boolean;
	/** Calls back each time the page becomes visible again; returns the unsubscribe. */
	onVisible?(cb: () => void): () => void;
	now?(): number;
	pollMs?: number;
	timeoutMs?: number;
}

export interface ComputerDots {
	dots: Readable<Record<string, DashboardComputers>>;
	/** A remote script tile of this dashboard is on the page: ask now and every pollMs while any is. */
	watch(dashboardId: string): () => void;
	/** Ask again now for every dashboard on the page (signing in or out). Drops the last answers first. */
	refreshAll(): Promise<void>;
}

/** 15 s: a computer going offline or coming back shows within ~30 s even with a missed ask. */
export const COMPUTER_POLL_MS = 15_000;
/** An ask with no answer after 10 s (under the poll period) is abandoned and said: the dots go grey. */
export const COMPUTER_ASK_TIMEOUT_MS = 10_000;

function errorText(e: unknown): string {
	if (e instanceof RunError) return e.reason ? `${e.message} ${e.reason}` : e.message;
	return e instanceof Error ? e.message : String(e);
}

export function createComputerDots(deps: ComputerDotsDeps): ComputerDots {
	const dots = writable<Record<string, DashboardComputers>>({});
	const pollMs = deps.pollMs ?? COMPUTER_POLL_MS;
	const timeoutMs = deps.timeoutMs ?? COMPUTER_ASK_TIMEOUT_MS;
	const now = deps.now ?? (() => hopsNow()); // HOPS's clock: "last seen" is HOPS's moment (tenet 13)
	const watched = new Map<string, { refs: number; timer: ReturnType<typeof setInterval> }>();
	/**
	 * Each dashboard's ask counter, never reset (a dashboard let go and watched again keeps counting): an
	 * answer older than the latest ask (or a sign-in change) is dropped.
	 */
	const asks = new Map<string, number>();
	/** The ask under way for each dashboard: the timer never starts a second one beside it. */
	const pending = new Map<string, AbortController>();
	/** When each dashboard's last answer came. */
	const answeredAt = new Map<string, number>();

	async function ask(dashboardId: string): Promise<void> {
		pending.get(dashboardId)?.abort(); // replaced: its answer would be dropped anyway
		const n = (asks.get(dashboardId) ?? 0) + 1;
		asks.set(dashboardId, n);
		const ctl = new AbortController();
		pending.set(dashboardId, ctl);
		let timer: ReturnType<typeof setTimeout> | undefined;
		const timedOut = new Promise<never>((_, reject) => {
			timer = setTimeout(() => {
				ctl.abort();
				reject(new RunError('unreachable', { reason: `HOPS didn't answer within ${formatDuration(timeoutMs)}.` }));
			}, timeoutMs);
		});
		let next: DashboardComputers;
		try {
			next = { tiles: await Promise.race([deps.computerStates(dashboardId, ctl.signal), timedOut]) };
		} catch (e) {
			next = { error: errorText(e) };
		} finally {
			clearTimeout(timer);
			if (pending.get(dashboardId) === ctl) pending.delete(dashboardId);
		}
		if (asks.get(dashboardId) !== n || !watched.has(dashboardId)) return;
		answeredAt.set(dashboardId, now());
		dots.update((all) => ({ ...all, [dashboardId]: next }));
	}

	// Back from hidden (a wall tablet, a background tab): ask at once; an answer older than a poll period
	// isn't shown meanwhile (the dots go grey "checking" until the new one comes).
	deps.onVisible?.(() => {
		const stale = [...watched.keys()].filter((d) => now() - (answeredAt.get(d) ?? 0) >= pollMs);
		if (stale.length) {
			dots.update((all) => {
				const rest = { ...all };
				for (const d of stale) delete rest[d];
				return rest;
			});
		}
		for (const d of watched.keys()) void ask(d);
	});

	return {
		dots,
		watch(dashboardId) {
			let w = watched.get(dashboardId);
			if (w) {
				w.refs++;
			} else {
				w = {
					refs: 1,
					timer: setInterval(() => {
						if (deps.visible && !deps.visible()) return;
						if (pending.has(dashboardId)) return; // the last ask is still under way (it times out)
						void ask(dashboardId);
					}, pollMs)
				};
				watched.set(dashboardId, w);
				void ask(dashboardId);
			}
			let gone = false;
			return () => {
				if (gone) return;
				gone = true;
				const cur = watched.get(dashboardId);
				if (!cur || --cur.refs > 0) return;
				clearInterval(cur.timer);
				watched.delete(dashboardId);
				pending.get(dashboardId)?.abort();
				pending.delete(dashboardId);
				answeredAt.delete(dashboardId);
				dots.update((all) => {
					const { [dashboardId]: _gone, ...rest } = all;
					return rest;
				});
			};
		},
		refreshAll() {
			const ids = [...watched.keys()];
			// The answer was for the other side of sign-in: drop it now (the dots wait for the new one).
			dots.set({});
			return Promise.all(ids.map((d) => ask(d))).then(() => {});
		}
	};
}

export type DotLook = 'none' | 'checking' | 'online' | 'offline' | 'unsure';
export interface Dot {
	look: DotLook;
	/** The hover / screen-reader text. */
	text: string;
}

/** Where the dot is drawn, and what the page knows of the tile's computer. */
export interface DotContext {
	/** Drawn in the editor: the tile may differ from the stored one until Save. */
	inEditor?: boolean;
	/** The name of the computer the tile (as shown) names, when the page knows it. */
	computerName?: string;
}

/**
 * What a remote script tile's dot shows: green (connected), red (offline, not set up here, helper uninstalled or too
 * old), grey (not known yet, HOPS couldn't say, or the answer is about the stored tile while the tile shown
 * names another computer), or nothing (a signed-in-only tile while not signed in).
 */
export function dotFor(
	tile: { id: string; script?: { signedInOnly?: boolean; computer?: string } },
	dash: DashboardComputers | undefined,
	signedIn: boolean,
	ctx: DotContext = {}
): Dot {
	if (tile.script?.signedInOnly !== false && !signedIn) return { look: 'none', text: '' };
	if (!dash) return { look: 'checking', text: "Checking whether this tile's computer is connected…" };
	if (dash.error !== undefined) {
		// Why is the admin's only (R2, who is told why).
		return { look: 'unsure', text: `HOPS couldn't say whether this tile's computer is connected${signedIn ? `: ${dash.error}` : '.'}` };
	}
	const s = dash.tiles?.[tile.id];
	// HOPS answers for the saved tile. One being edited (a new tile, or another computer chosen) isn't
	// that tile yet: never its old state, never the old computer's name.
	// (HOPS always names the stored computer, "" when the tile has none; a missing field counts as "".)
	const changed = !!s && (s.computer ?? '') !== (tile.script?.computer ?? '');
	if (ctx.inEditor && (!s || changed)) {
		const which = ctx.computerName || tile.script?.computer;
		return {
			look: 'unsure',
			text: which
				? `Save the dashboard to see whether "${which}" is connected.`
				: "Choose this tile's computer, then save the dashboard to see whether it is connected."
		};
	}
	if (changed) {
		return { look: 'unsure', text: "This tile was changed since the page loaded. Reload the page to see whether its computer is connected." };
	}
	if (!s) {
		return {
			look: 'unsure',
			text: "HOPS didn't say whether this tile's computer is connected. Reload the page; if you were signed out, sign in again."
		};
	}
	const name = s.computerName ?? '';
	if (!signedIn && s.state !== 'online' && s.state !== 'offline') return { look: 'offline', text: visitorCantRun('This tile') };
	switch (s.state) {
		case 'online':
			return { look: 'online', text: `"${name}" is connected.` };
		case 'offline':
			return { look: 'offline', text: `"${name}" is offline: this tile can't run until it connects.` };
		case 'uninstalled':
			return {
				look: 'offline',
				text: `The HOPS helper was uninstalled from "${name}": this tile can't run until you choose another computer for it, or add that one again (Settings › HOPS helpers) and choose it.`
			};
		case 'outdated':
			return {
				look: 'offline',
				text: `The HOPS helper on "${name}" is too old for this HOPS: this tile can't run until it is updated (Settings › HOPS helpers).`
			};
		case 'unknown':
		default:
			return { look: 'offline', text: "This tile's computer isn't set up on this HOPS." };
	}
}

// ---- the page's own dots ----------------------------------------------------------------------

let pageDots: ComputerDots | undefined;

/** The page's remote script tile dots (one per browser tab), bound to HOPS's run API. */
export function computerDots(): ComputerDots {
	if (!pageDots) {
		const api = runApi();
		const made = createComputerDots({
			computerStates: (d, signal) => api.computerStates(d, signal),
			visible: () => typeof document === 'undefined' || document.visibilityState !== 'hidden',
			onVisible: (cb) => {
				if (typeof document === 'undefined') return () => {};
				const on = () => {
					if (document.visibilityState === 'visible') cb();
				};
				document.addEventListener('visibilitychange', on);
				return () => document.removeEventListener('visibilitychange', on);
			}
		});
		pageDots = made;
		// Signing in or out changes which tiles HOPS answers for: ask again at once.
		let was = get(isAuthenticated);
		isAuthenticated.subscribe((now) => {
			if (now !== was) void made.refreshAll();
			was = now;
		});
	}
	return pageDots;
}
