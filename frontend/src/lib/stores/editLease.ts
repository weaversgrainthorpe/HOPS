// HOPS's edit lease: the server's record that a dashboard is being edited in THIS browser, so a
// write to it from any other browser or device is refused up front (with who and since when),
// instead of being caught only when the editor saves.
//
// - Entering edit mode takes the lease first (enableEditMode → acquireEditLease). Refused: edit
//   mode doesn't start and the server's words are shown.
// - A session begun another way (following the route to another dashboard, Add to HOPS, a draft
//   kept from a sign-out, a reload after a conflict) takes it as it begins.
// - It is renewed after a change to the draft (at most every ACTIVE_RENEW_MIN_MS) and every
//   LEASE_RENEW_MS while the session is open; it is released when the session closes (Save or
//   Discard and leave, a clean close, switching dashboards) and when the page goes.
// - The server forgets leases on a restart: the next renewal takes it again with the same token.
//   If another browser holds it by then, a clean session ends with the reason; a draft with changes
//   is kept and ConflictBanner says so (leaseLost), until the lease is back.
// - The session's own writes (its Save, a move's Undo, removing unknown fields, a move to another
//   dashboard) carry the token, so its own lease never refuses them.
//
// The same-browser check (editSession.dashboardsBeingEdited) stays as the fast first check; the
// server's 409 is the authority.
import { get } from 'svelte/store';
import { session, leaseLost, setEditLeaseHooks, endSessionForLease, isDirtySession, type EditLeaseRefusal } from './editSession';
import { takeEditLease, releaseEditLease, EditLeaseError, httpStatusOf, setEditLeaseRefusedHandler } from '$lib/utils/api';
import { toast } from './toast';
import { confirm } from './confirmModal';
import { takeOverQuestion } from '$lib/utils/editLeaseText';
import { logError } from '$lib/utils/errors';

/** How often an open session renews its lease (the server lets one go after two minutes without). */
export const LEASE_RENEW_MS = 60_000;
/** A change to the draft renews the lease at once, but at most this often. */
export const ACTIVE_RENEW_MIN_MS = 15_000;

/** The lease this browser holds (at most one: one edit session per tab). */
let held: { dashboardId: string; token: string } | null = null;

// The token is also kept in this tab's sessionStorage, so a reload of the tab (whose release may not
// have got out) renews its own lease instead of being refused by it as "another browser".
const STORE_KEY = 'hops.editLease';
function stored(id: string): string {
	try {
		const v = JSON.parse(sessionStorage.getItem(STORE_KEY) ?? 'null') as { dashboardId?: string; token?: string } | null;
		return v?.dashboardId === id && typeof v.token === 'string' ? v.token : '';
	} catch {
		return ''; // no storage: a reload waits for the old lease to lapse (two minutes at most)
	}
}
function remember(h: { dashboardId: string; token: string } | null): void {
	try {
		if (h) sessionStorage.setItem(STORE_KEY, JSON.stringify(h));
		else sessionStorage.removeItem(STORE_KEY);
	} catch {
		// nsf: allow This is per-browser memory only, and HOPS works without it.
	}
}
/** The draft last seen: a new one is a change (an apply, undo, redo, discard or save). */
let lastDraft: unknown = null;
let lastDashboard: string | null = null;
let lastRenew = 0;
/** The editor changed something since the last renewal (sent as `active`). */
let changedSince = false;
/** A take or renewal in flight, by dashboard: never two at once for the same one. */
let inFlight: { dashboardId: string; p: Promise<EditLeaseError | null> } | null = null;
/** A renewal failed for a reason other than a refusal: said once, until one works again. */
let troubleSaid = false;

const reasonOf = (e: unknown) => (e instanceof Error && e.message ? e.message.replace(/\.+$/, '') : 'no answer');

/** Release `h` (never waits; a failure only means it expires by itself within two minutes). */
function releaseHeld(h: { dashboardId: string; token: string }): void {
	releaseEditLease(h.dashboardId, h.token).catch((e) => {
		// Not shown: nothing here depends on it, and another browser is told who holds it and since
		// when until it expires (two minutes at most).
		logError('Release the edit lease', e);
	});
}

/**
 * Take (or renew) the lease on `id`: null once it is held here, else the refusal (another browser
 * holds it, or took it over from here). `active` says the editor changed something (or is
 * starting). `takeOver`: Take over editing, confirmed.
 */
function take(id: string, active: boolean, takeOver = false): Promise<EditLeaseError | null> {
	if (inFlight && inFlight.dashboardId === id && !takeOver) return inFlight.p;
	if (held && held.dashboardId !== id) {
		releaseHeld(held);
		held = null;
	}
	const token = held?.dashboardId === id ? held.token : stored(id);
	const p = (async (): Promise<EditLeaseError | null> => {
		try {
			const r = await takeEditLease(id, token, active || !token, takeOver);
			held = { dashboardId: id, token: r.token };
			remember(held);
			lastRenew = Date.now();
			troubleSaid = false;
			if (get(leaseLost)?.dashboardId === id) leaseLost.set(null);
			return null;
		} catch (e) {
			if (e instanceof EditLeaseError) {
				if (held?.dashboardId === id) held = null;
				if (e.takenOver || stored(id)) remember(null); // that token is no longer ours
				return e;
			}
			throw e;
		}
	})();
	inFlight = { dashboardId: id, p };
	const clear = () => {
		if (inFlight?.p === p) inFlight = null;
	};
	p.then(clear, clear);
	return p;
}

/**
 * Before editing starts (enableEditMode): any failure keeps edit mode off, saying why. Another
 * browser holding it can be taken over (canTakeOver).
 */
async function acquire(id: string, takeOver = false): Promise<EditLeaseRefusal | null> {
	try {
		let refused = await take(id, true, takeOver);
		// A token kept from an edit taken over earlier: start afresh, once.
		if (refused?.takenOver) refused = await take(id, true, takeOver);
		return refused ? { message: refused.message, canTakeOver: !refused.takenOver, error: refused } : null;
	} catch (e) {
		logError('Take the edit lease', e);
		if (e instanceof Error && e.message === 'SESSION_EXPIRED') return { message: 'You were signed out, so editing can\'t start. Sign in, then click the pencil in the top bar again.', canTakeOver: false };
		return { message: `Editing can't start: HOPS couldn't note that this dashboard is being edited here (${reasonOf(e)}). Try again.`, canTakeOver: false };
	}
}

/** Ask, then take over editing `e`'s dashboard: true when this browser now holds its lease. */
export async function confirmTakeOver(e: EditLeaseError): Promise<boolean> {
	const ok = await confirm({
		title: 'Take over editing?',
		message: takeOverQuestion(e),
		confirmText: 'Take over editing',
		cancelText: 'Cancel',
		confirmStyle: 'danger'
	});
	if (!ok) return false;
	try {
		const refused = await take(e.dashboardId, true, true);
		if (refused) {
			toast.error(refused.message, 0);
			return false;
		}
		return true;
	} catch (x) {
		logError('Take over editing', x);
		toast.error(`Not taken over: ${reasonOf(x)}. Nothing changed.`, 0);
		return false;
	}
}

/**
 * A write from outside an edit session was refused because another browser is editing the
 * dashboard: say so (the words stay up) with Take over editing. Taking over ends that edit; the
 * lease taken for it is given back at once (nothing is being edited here), so the write can be
 * tried again.
 */
function offerTakeOver(e: EditLeaseError): void {
	if (!e.dashboardId) return;
	toast.add({
		type: 'error',
		message: e.message,
		duration: 0,
		action: {
			label: 'Take over editing',
			onClick: () => {
				void (async () => {
					if (!(await confirmTakeOver(e))) return;
					// Editing it here? Then this browser keeps it; otherwise it is given back now.
					if (held?.dashboardId === e.dashboardId && get(session)?.dashboardId !== e.dashboardId) {
						releaseHeld(held);
						held = null;
						remember(null);
					}
					toast.success(`You took over ${e.dashboardName ? `"${e.dashboardName}"` : 'this dashboard'}: it is no longer being edited in the other browser. Try again.`);
				})();
			}
		}
	});
}

/** Another browser holds the lease of the open session on `id` now: said, never edited against. */
function refusedNow(id: string, message: string): void {
	const s = get(session);
	if (!s || s.dashboardId !== id) return;
	if (isDirtySession(s)) leaseLost.set({ dashboardId: id, message });
	else endSessionForLease(id, message);
}

/** Renew the open session's lease (or take it again when it was lost or never taken). */
async function renew(): Promise<void> {
	const s = get(session);
	if (!s) return;
	const id = s.dashboardId;
	const active = changedSince;
	changedSince = false;
	lastRenew = Date.now();
	try {
		const why = await take(id, active);
		if (why) refusedNow(id, why.message);
		// The session moved on while this was in flight: what was taken is not needed.
		else if (get(session)?.dashboardId !== id && held?.dashboardId === id) {
			releaseHeld(held);
			held = null;
		}
	} catch (e) {
		changedSince = changedSince || active;
		// The dashboard is gone: the editor says so itself (sessionGone). Signed out: the draft is parked.
		if (httpStatusOf(e) === 404 || (e instanceof Error && e.message === 'SESSION_EXPIRED')) return;
		logError('Renew the edit lease', e);
		if (!troubleSaid) {
			troubleSaid = true;
			const name = s.saved.name || s.saved.path;
			toast.warning(
				`HOPS lost touch while you edit '${name}' (${reasonOf(e)}), so another browser could start editing it too. Your changes here are kept; HOPS keeps trying every minute.`,
				0
			);
		}
	}
}

/** Follow the session: take the lease when it begins, note changes, release it when it ends. */
function onSession(): void {
	const s = get(session);
	if (!s) {
		lastDraft = null;
		lastDashboard = null;
		changedSince = false;
		if (held) {
			releaseHeld(held);
			held = null;
		}
		remember(null);
		return;
	}
	if (s.dashboardId !== lastDashboard) {
		lastDashboard = s.dashboardId;
		lastDraft = s.draft;
		// Begun without enableEditMode (route, Add to HOPS, a kept draft, a reload): take it now.
		if (held?.dashboardId !== s.dashboardId) void renew();
		return;
	}
	if (s.draft === lastDraft) return;
	lastDraft = s.draft;
	changedSince = true;
	if (Date.now() - lastRenew >= ACTIVE_RENEW_MIN_MS) void renew();
}

let installed: (() => void) | null = null;

/** Install the lease (the root layout, once). Returns its stop function. */
export function initEditLease(): () => void {
	if (installed) return installed;
	setEditLeaseHooks({
		acquire: (id) => acquire(id),
		takeOver: async (id) => (await acquire(id, true))?.message ?? null,
		tokenFor: (id) => (held?.dashboardId === id ? held.token : undefined),
		release(id) {
			if (held?.dashboardId === id && get(session)?.dashboardId !== id) {
				releaseHeld(held);
				held = null;
				remember(null);
			}
		}
	});
	setEditLeaseRefusedHandler(offerTakeOver);
	const unsub = session.subscribe(() => onSession());
	const timer = setInterval(() => {
		if (get(session)) void renew();
	}, LEASE_RENEW_MS);
	// The page is going (closed, reloaded, navigated away): release now rather than in two minutes.
	const gone = () => {
		if (held) releaseHeld(held);
		held = null;
	};
	// Back from the back/forward cache: the session is still open, so take the lease again now
	// (pagehide gave it back), not at the next tick.
	const back = (e: PageTransitionEvent) => {
		if (e.persisted && get(session)) void renew();
	};
	if (typeof window !== 'undefined') {
		window.addEventListener('pagehide', gone);
		window.addEventListener('pageshow', back);
	}
	installed = () => {
		unsub();
		clearInterval(timer);
		if (typeof window !== 'undefined') {
			window.removeEventListener('pagehide', gone);
			window.removeEventListener('pageshow', back);
		}
		setEditLeaseHooks(null);
		setEditLeaseRefusedHandler(null);
		installed = null;
	};
	return installed;
}

/** Tests only: forget everything held. */
export function resetEditLeaseForTests(): void {
	installed?.();
	held = null;
	lastDraft = null;
	lastDashboard = null;
	lastRenew = 0;
	changedSince = false;
	inFlight = null;
	troubleSaid = false;
}
