// Which dashboards are being edited in OTHER tabs of this browser, and handing a new tile to one.
// Edit drafts live only in their tab's memory, so "Add to HOPS" in another tab must not save over
// a draft with unsaved changes (that draft's later save would conflict). Instead:
//   - dirty edit elsewhere: /add sends the checked tile to that tab, which adds it to ITS draft
//     through the normal edit path (undoable, unsaved) and acknowledges; /add waits for the ACK.
//     Every hand-off carries an idempotency id, so a retry never adds twice.
//   - clean edit elsewhere: /add saves directly (revision-checked) and announces "saved at N";
//     the editing tab, still clean, moves its session onto that revision, so its next Save is fine.
// Editing tabs also announce changes (start, dirty/clean, end) so /add's note stays current.
import { get } from 'svelte/store';
import { session, parkedDraft, dirty, apply, addPictureEntry, expectExternalSave, setOtherTabsEditing, editLeaseToken } from '#lib/stores/editSession.ts';
import { loadConfig } from '#lib/stores/config.ts';
import { withNewTile } from '#lib/editor/editorActions.ts';
import { refusalWords } from '#lib/editor/treeOps.ts';
import { newItemWords, showNewCopies, showSafely } from '#lib/editor/showCopies.ts';
import { toast } from '#lib/stores/toast.ts';
import type { TreeDashboard, TileItem } from '#lib/types/layout.ts';
import type { PictureEntry } from '#lib/generated/wire.ts';

const CHANNEL = 'hops.editPresence';

/** One tab's edit of one dashboard. `parked`: kept from before a sign-out (can't take a tile now). */
export interface EditInfo {
	dashboardId: string;
	dirty: boolean;
	parked?: boolean;
	/**
	 * The live session's edit-lease token (HOPS's record that the dashboard is being edited there).
	 * Only this browser's tabs hear it: /add's direct save to a CLEAN edit sends it, so that edit's
	 * lease doesn't refuse a save it then follows.
	 */
	lease?: string;
}

export interface AddTo {
	tabId: string;
	folderId?: string;
}

export type Msg =
	| { type: 'who'; reqId: string }
	| { type: 'here'; reqId: string; tabKey: string; edits: EditInfo[] }
	| { type: 'state'; tabKey: string; edits: EditInfo[] }
	| { type: 'add'; addId: string; toTab: string; dashboardId: string; tile: TileItem; to: AddTo; icons?: PictureEntry[] }
	| { type: 'added'; addId: string; ok: true }
	| { type: 'added'; addId: string; ok: false; reason: string }
	| { type: 'saved'; dashboardId: string; revision: number };

/** An edit known in another tab: which tab (its key) and whether it has unsaved changes. */
export interface OtherEdit extends EditInfo {
	tabKey: string;
}

/** dashboardId → the other tabs editing it. */
export type Presence = Map<string, OtherEdit[]>;

export type AddRoute =
	| { kind: 'draft-here' }
	| { kind: 'handoff'; tabKey: string }
	| { kind: 'save-notify'; lease?: string }
	| { kind: 'save' };

/**
 * How /add adds to `dashboardId`: into this tab's draft; handed to another tab with unsaved
 * changes (preferring a live session over a parked draft); a direct save that tells a CLEAN
 * editing tab; or a plain direct save.
 */
export function chooseRoute(dashboardId: string, editingHere: string | null, presence: Presence | null): AddRoute {
	if (dashboardId === editingHere) return { kind: 'draft-here' };
	const edits = presence?.get(dashboardId) ?? [];
	const dirtyOne = edits.find((e) => e.dirty && !e.parked) ?? edits.find((e) => e.dirty);
	if (dirtyOne) return { kind: 'handoff', tabKey: dirtyOne.tabKey };
	if (edits.length) {
		const lease = edits.find((e) => !e.parked && e.lease)?.lease;
		return lease ? { kind: 'save-notify', lease } : { kind: 'save-notify' };
	}
	return { kind: 'save' };
}

/** A fresh id (idempotency key / tab key). */
export function newId(): string {
	return typeof crypto !== 'undefined' && 'randomUUID' in crypto
		? crypto.randomUUID()
		: Math.random().toString(36).slice(2) + Date.now().toString(36);
}

// ---------------------------------------------------------------- the editing tab's side

export interface EditorDeps {
	/** This tab's edits (session and parked draft). */
	edits(): EditInfo[];
	/**
	 * Add `tile` to this tab's live draft of `dashboardId` (the normal edit path), and `icons` (the entry of an icon
	 * of yours Add to HOPS just saved for it) to the draft's icons as sent; a reason when it can't.
	 */
	addToDraft(dashboardId: string, tile: TileItem, to: AddTo, icons: PictureEntry[]): true | string;
	/** A direct save of `dashboardId` at `revision` was made from /add. */
	externalSave(dashboardId: string, revision: number): void;
}

/**
 * The editing tab's answer to one message, or null. Pure apart from `deps`, so unit-tested.
 * `handled` remembers hand-offs already taken (by idempotency id) with their answers: a repeat
 * gets the same answer and adds nothing.
 */
export function editorReply(msg: Msg, tabKey: string, deps: EditorDeps, handled: Map<string, Msg>): Msg | null {
	if (msg?.type === 'who') {
		const edits = deps.edits();
		return edits.length ? { type: 'here', reqId: msg.reqId, tabKey, edits } : null;
	}
	if (msg?.type === 'add') {
		if (msg.toTab !== tabKey) return null;
		const done = handled.get(msg.addId);
		if (done) return done;
		const r = deps.addToDraft(msg.dashboardId, msg.tile, msg.to, msg.icons ?? []);
		const reply: Msg = r === true ? { type: 'added', addId: msg.addId, ok: true } : { type: 'added', addId: msg.addId, ok: false, reason: r };
		handled.set(msg.addId, reply);
		return reply;
	}
	if (msg?.type === 'saved') deps.externalSave(msg.dashboardId, msg.revision);
	return null;
}

function liveEdits(): EditInfo[] {
	const out: EditInfo[] = [];
	const s = get(session);
	if (s) {
		const lease = editLeaseToken(s.dashboardId);
		out.push({ dashboardId: s.dashboardId, dirty: get(dirty), ...(lease ? { lease } : {}) });
	}
	const p = get(parkedDraft);
	if (p && p.dashboardId !== s?.dashboardId) out.push({ dashboardId: p.dashboardId, dirty: true, parked: true });
	return out;
}

/**
 * This editing tab takes a tile handed over by Add to HOPS in another browser tab: added to its draft (one
 * undoable step), said in its own words (where it came from, and that it needs saving), and shown where it
 * lands as a tile added here is (tenet 12: showNewCopies; on another tab, a message with Show). Returns
 * true, or why not (sent back to the Add to HOPS tab, which shows it).
 */
export function addHandedTile(dashboardId: string, tile: TileItem, to: AddTo, icons: PictureEntry[] = []): true | string {
	const s = get(session);
	if (!s || s.dashboardId !== dashboardId) {
		return get(parkedDraft)?.dashboardId === dashboardId
			? 'that tab was signed out (its unsaved changes are kept, but it is not editing right now)'
			: 'that tab is no longer editing this dashboard';
	}
	let failure = '';
	let next: TreeDashboard | null = null;
	let id = '';
	try {
		const r = withNewTile(s.draft, tile, to);
		next = r.dashboard;
		id = r.id;
	} catch (e) {
		failure = refusalWords(e, "the tile couldn't be placed");
	}
	if (!next) return failure;
	if (!apply('Add tile', () => next!)) return "the tile couldn't be added to its unsaved changes";
	for (const e of icons) addPictureEntry('icons', e);
	toast.success(`Added "${tile.name}" from Add to HOPS — save to keep it.`, 8000);
	const words = newItemWords(tile.kind);
	showSafely(() => {
		const now = get(session)?.draft;
		if (now) showNewCopies(now, [id], words.what, words.called);
	}, words.made);
	return true;
}

const liveDeps: EditorDeps = {
	edits: liveEdits,
	addToDraft: addHandedTile,
	externalSave(dashboardId, revision) {
		const s = get(session);
		if (!s || s.dashboardId !== dashboardId || revision <= s.baseRevision) return;
		if (get(dirty)) {
			toast.warning(
				'A tile was saved to this dashboard from Add to HOPS while you have unsaved changes here. When you save, HOPS will ask how to resolve the clash.',
				0
			);
			return;
		}
		expectExternalSave(dashboardId, revision, 'A tile was added from Add to HOPS. You are editing the latest version.');
		void loadConfig({ background: true });
	}
};

/**
 * This tab answers presence questions, announces its edit state when it changes, takes tiles
 * handed over from /add in another tab, and follows a direct save made there. Returns a stop function.
 */
/**
 * The dashboards an edit in another tab protects: unsaved changes, a draft kept from a sign-out, or
 * an open edit session holding HOPS's edit lease (the server refuses writes to it from anywhere
 * else, so this browser says so in its own words before sending).
 */
export function protectedIds(p: Presence): Set<string> {
	const out = new Set<string>();
	for (const [id, list] of p) if (list.some(protects)) out.add(id);
	return out;
}

const protects = (e: EditInfo) => e.dirty || !!e.parked || !!e.lease;

/** How often this tab asks the others again, so a tab that closed without saying so is dropped. */
export const PRESENCE_REFRESH_MS = 20_000;
/** The fallback's entries (no BroadcastChannel): older than this, the tab is taken as gone. */
const STORAGE_PREFIX = 'hops.editPresence.';
const STORAGE_STALE_MS = 60_000;

/**
 * Fallback for a browser without BroadcastChannel: each tab keeps its edits in localStorage (renewed
 * every PRESENCE_REFRESH_MS, removed when the page goes), and reads the others' there.
 */
export function initStoragePresence(tabKey: string): () => void {
	const key = STORAGE_PREFIX + tabKey;
	const write = () => {
		try {
			localStorage.setItem(key, JSON.stringify({ at: Date.now(), edits: liveEdits() }));
		} catch {
			// nsf: allow With no storage, other tabs can't be seen; changes made elsewhere are still caught at Save.
		}
	};
	setOtherTabsEditing(() => {
		const out = new Set<string>();
		try {
			for (let i = 0; i < localStorage.length; i++) {
				const k = localStorage.key(i);
				if (!k || !k.startsWith(STORAGE_PREFIX) || k === key) continue;
				const v = JSON.parse(localStorage.getItem(k) ?? 'null') as { at?: number; edits?: EditInfo[] } | null;
				if (!v || typeof v.at !== 'number' || Date.now() - v.at > STORAGE_STALE_MS) continue;
				for (const e of v.edits ?? []) if (protects(e)) out.add(e.dashboardId);
			}
		} catch {
			// nsf: allow An unreadable record means nothing is known about other tabs; changes made elsewhere are still caught at Save.
		}
		return out;
	});
	const unsubs = [session.subscribe(write), dirty.subscribe(write), parkedDraft.subscribe(write)];
	const timer = setInterval(write, PRESENCE_REFRESH_MS);
	const gone = () => {
		try {
			localStorage.removeItem(key);
		} catch {
			// nsf: allow With no storage, other tabs can't be seen; changes made elsewhere are still caught at Save.
		}
	};
	window.addEventListener('pagehide', gone);
	return () => {
		unsubs.forEach((u) => u());
		clearInterval(timer);
		window.removeEventListener('pagehide', gone);
		gone();
		setOtherTabsEditing(null);
	};
}

export function initEditPresence(): () => void {
	const tabKey = newId();
	if (typeof BroadcastChannel === 'undefined') return initStoragePresence(tabKey);
	const ch = new BroadcastChannel(CHANNEL);
	const handled = new Map<string, Msg>();
	// What the other tabs are editing: their announcements as they come, and the answers to this
	// tab's question, asked at once and every PRESENCE_REFRESH_MS (a closed tab drops out).
	let others: Presence = new Map();
	let asking: { reqId: string; p: Presence } | null = null;
	setOtherTabsEditing(() => protectedIds(others));
	const ask = () => {
		const req = { reqId: newId(), p: new Map() as Presence };
		asking = req;
		ch.postMessage({ type: 'who', reqId: req.reqId } satisfies Msg);
		setTimeout(() => {
			if (asking !== req) return;
			asking = null;
			others = req.p;
		}, 1000);
	};
	ch.onmessage = (e: MessageEvent<Msg>) => {
		if (asking) foldPresence(asking.p, e.data, asking.reqId);
		const before = protectedIds(others);
		foldPresence(others, e.data, asking?.reqId);
		// Another tab's unsaved changes are gone (saved, discarded or closed): what it saved is read now,
		// so a write from this tab is not then refused as "changed somewhere else" by an old copy.
		if (e.data?.type === 'state' && [...before].some((id) => !protectedIds(others).has(id))) {
			void loadConfig({ background: true });
		}

		const reply = editorReply(e.data, tabKey, liveDeps, handled);
		if (reply) ch.postMessage(reply);
	};
	ask();
	const asker = setInterval(ask, PRESENCE_REFRESH_MS);
	let last = '';
	const announce = () => {
		const edits = liveEdits();
		const key = JSON.stringify(edits);
		if (key === last) return;
		last = key;
		ch.postMessage({ type: 'state', tabKey, edits } satisfies Msg);
	};
	const unsubs = [session.subscribe(announce), dirty.subscribe(announce), parkedDraft.subscribe(announce)];
	const gone = () => ch.postMessage({ type: 'state', tabKey, edits: [] } satisfies Msg);
	window.addEventListener('pagehide', gone);
	return () => {
		unsubs.forEach((u) => u());
		window.removeEventListener('pagehide', gone);
		clearInterval(asker);
		setOtherTabsEditing(null);
		ch.close();
	};
}


// ---------------------------------------------------------------- /add's side

/** Fold one message into a presence map (replies to `reqId`, and live state announcements). */
export function foldPresence(p: Presence, msg: Msg, reqId?: string): boolean {
	if (!(msg?.type === 'state' || (msg?.type === 'here' && msg.reqId === reqId))) return false;
	for (const [id, list] of p) {
		const rest = list.filter((x) => x.tabKey !== msg.tabKey);
		if (rest.length) p.set(id, rest);
		else p.delete(id);
	}
	for (const e of msg.edits) p.set(e.dashboardId, [...(p.get(e.dashboardId) ?? []), { ...e, tabKey: msg.tabKey }]);
	return true;
}

export interface PresenceWatch {
	/** Ask every tab again; resolves with the answers after `waitMs` (null: this browser can't ask). */
	query(waitMs?: number): Promise<Presence | null>;
	/** Hand `tile` to tab `tabKey`; resolves with its answer, or 'timeout' with none within `waitMs`. */
	handOff(
		o: { addId: string; tabKey: string; dashboardId: string; tile: TileItem; to: AddTo; icons?: PictureEntry[] },
		waitMs?: number
	): Promise<{ ok: true } | { ok: false; reason: string } | 'timeout'>;
	/** Tell editing tabs that `dashboardId` was saved at `revision`. */
	announceSaved(dashboardId: string, revision: number): void;
	close(): void;
}

/** /add's channel: live presence (`onChange` on every update) plus querying and hand-offs. */
export function watchPresence(onChange: (p: Presence) => void): PresenceWatch | null {
	if (typeof BroadcastChannel === 'undefined') return null;
	const ch = new BroadcastChannel(CHANNEL);
	let current: Presence = new Map();
	let pendingReq: { reqId: string; p: Presence } | null = null;
	const waiting = new Map<string, (r: { ok: true } | { ok: false; reason: string }) => void>();
	ch.onmessage = (e: MessageEvent<Msg>) => {
		const m = e.data;
		if (m?.type === 'added') {
			waiting.get(m.addId)?.(m.ok ? { ok: true } : { ok: false, reason: m.reason });
			return;
		}
		if (pendingReq) foldPresence(pendingReq.p, m, pendingReq.reqId);
		if (foldPresence(current, m, pendingReq?.reqId)) onChange(new Map(current));
	};
	return {
		query(waitMs = 1000) {
			const reqId = newId();
			const req = { reqId, p: new Map() as Presence };
			pendingReq = req;
			ch.postMessage({ type: 'who', reqId } satisfies Msg);
			return new Promise((resolve) =>
				setTimeout(() => {
					if (pendingReq === req) pendingReq = null;
					current = new Map(req.p);
					onChange(new Map(current));
					resolve(new Map(req.p));
				}, waitMs)
			);
		},
		handOff(o, waitMs = 3000) {
			return new Promise((resolve) => {
				const t = setTimeout(() => {
					waiting.delete(o.addId);
					resolve('timeout');
				}, waitMs);
				waiting.set(o.addId, (r) => {
					clearTimeout(t);
					waiting.delete(o.addId);
					resolve(r);
				});
				ch.postMessage({ type: 'add', addId: o.addId, toTab: o.tabKey, dashboardId: o.dashboardId, tile: o.tile, to: o.to, ...(o.icons?.length ? { icons: o.icons } : {}) } satisfies Msg);
			});
		},
		announceSaved(dashboardId, revision) {
			ch.postMessage({ type: 'saved', dashboardId, revision } satisfies Msg);
		},
		close() {
			ch.close();
		}
	};
}
