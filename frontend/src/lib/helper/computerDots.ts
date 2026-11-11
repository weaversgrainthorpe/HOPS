// SSH script tiles' dots: whether each tile's computer is connected, shown before anyone clicks.
//
// - The state comes from the HOPS helper's live link (GET /api/runs/computers), never from a probe:
//   script tiles stay out of status checks, Dead links and failure history.
// - One request per dashboard on the page (at once, then every pollMs while the page is visible),
//   however many script tiles it has: no per-tile requests.
// - A failed request is said: the dots go grey ("HOPS couldn't say…"), never green, and the last
//   answer is dropped so an old "connected" can't stand in for a fresh one.
// - Signed-in-only tiles: HOPS leaves them out for a signed-out caller, and the dot isn't drawn for
//   them while this page isn't signed in, so nothing of their computer shows. Signing in or out asks
//   again at once (the answer for the other side is dropped first).

import { writable, get, type Readable } from 'svelte/store';
import { RunError, runApi, type ComputerState } from './runApi';
import { isAuthenticated } from '$lib/stores/auth';

export interface DashboardComputers {
	/** The last answer, by tile id. Absent until HOPS answers, and after a failed ask. */
	tiles?: Record<string, ComputerState>;
	/** Why the last ask failed (shown on the dots). */
	error?: string;
}

export interface ComputerDotsDeps {
	computerStates(dashboardId: string): Promise<Record<string, ComputerState>>;
	/** False while the page is hidden: the timer skips its ask. */
	visible?(): boolean;
	pollMs?: number;
}

export interface ComputerDots {
	dots: Readable<Record<string, DashboardComputers>>;
	/** A script tile of this dashboard is on the page: ask now and every pollMs while any is. */
	watch(dashboardId: string): () => void;
	/** Ask again now for every dashboard on the page (signing in or out). Drops the last answers first. */
	refreshAll(): Promise<void>;
}

/** 15 s: a computer going offline or coming back shows within ~30 s even with a missed ask. */
export const COMPUTER_POLL_MS = 15_000;

function errorText(e: unknown): string {
	if (e instanceof RunError) return e.reason ? `${e.message} ${e.reason}` : e.message;
	return e instanceof Error ? e.message : String(e);
}

export function createComputerDots(deps: ComputerDotsDeps): ComputerDots {
	const dots = writable<Record<string, DashboardComputers>>({});
	const pollMs = deps.pollMs ?? COMPUTER_POLL_MS;
	const watched = new Map<string, { refs: number; timer: ReturnType<typeof setInterval> }>();
	/** Each dashboard's ask counter: an answer older than the latest ask (or a sign-in change) is dropped. */
	const asks = new Map<string, number>();

	async function ask(dashboardId: string): Promise<void> {
		const n = (asks.get(dashboardId) ?? 0) + 1;
		asks.set(dashboardId, n);
		let next: DashboardComputers;
		try {
			next = { tiles: await deps.computerStates(dashboardId) };
		} catch (e) {
			next = { error: errorText(e) };
		}
		if (asks.get(dashboardId) !== n || !watched.has(dashboardId)) return;
		dots.update((all) => ({ ...all, [dashboardId]: next }));
	}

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
				const now = watched.get(dashboardId);
				if (!now || --now.refs > 0) return;
				clearInterval(now.timer);
				watched.delete(dashboardId);
				asks.delete(dashboardId);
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

/**
 * What a script tile's dot shows: green (connected), red (offline, not set up here, helper too old),
 * grey (not known yet, or HOPS couldn't say), or nothing (a signed-in-only tile while not signed in).
 */
export function dotFor(
	tile: { id: string; signedInOnly?: boolean },
	dash: DashboardComputers | undefined,
	signedIn: boolean
): Dot {
	if (tile.signedInOnly && !signedIn) return { look: 'none', text: '' };
	if (!dash) return { look: 'checking', text: "Checking whether this tile's computer is connected…" };
	if (dash.error !== undefined) {
		return { look: 'unsure', text: `HOPS couldn't say whether this tile's computer is connected: ${dash.error}` };
	}
	const s = dash.tiles?.[tile.id];
	if (!s) {
		return {
			look: 'unsure',
			text: "HOPS didn't say whether this tile's computer is connected. Reload the page; if you were signed out, sign in again."
		};
	}
	const name = s.computerName ?? '';
	switch (s.state) {
		case 'online':
			return { look: 'online', text: `'${name}' is connected.` };
		case 'offline':
			return { look: 'offline', text: `'${name}' is offline: this tile can't run until it connects.` };
		case 'outdated':
			return {
				look: 'offline',
				text: `The HOPS helper on '${name}' is too old for this HOPS: this tile can't run until it is updated (Settings › HOPS helpers).`
			};
		case 'unknown':
		default:
			return { look: 'offline', text: "This tile's computer isn't set up on this HOPS." };
	}
}

// ---- the page's own dots ----------------------------------------------------------------------

let pageDots: ComputerDots | undefined;

/** The page's script-tile dots (one per browser tab), bound to HOPS's run API. */
export function computerDots(): ComputerDots {
	if (!pageDots) {
		const api = runApi();
		const made = createComputerDots({
			computerStates: (d) => api.computerStates(d),
			visible: () => typeof document === 'undefined' || document.visibilityState !== 'hidden'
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
