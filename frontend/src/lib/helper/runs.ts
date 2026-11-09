// SSH script tiles: the runs this page knows about, keyed by tileKey (<dashboardId>/<tileId>).
//
// - One run per tile: a click on a tile that is starting or running reopens its pop-up; the helper
//   also keeps one active run per tileKey, so a second browser tab gets the same run (existing).
// - With "Show the output" on, the pop-up opens at once and shows lines as they come; closing it
//   leaves the script running (the tile shows a running marker) and the end comes as a toast.
// - With it off: "'<name>' is running…", then a toast at the end. Failures always show.
// - No helper (any state but connected): a pop-up in that state's own words, with a link to /helper.
// - After a reload, ONE activeRuns call puts the markers back and follows each running run. It
//   never looks for the helper itself (findHelper is never polled while connected); only a click
//   that finds this browser not connected looks once, to say why.
//
// Nothing here is a scheduler: HOPS only runs the script and shows what it prints.

import { writable, get, type Readable } from 'svelte/store';
import type { Entry } from '$lib/types';
import {
	HelperError,
	type EndInfo,
	type FindResult,
	type HelperErrorCode,
	type RunEvent,
	type RunInfo
} from './client';
import * as helper from './client';
import { toast } from '$lib/stores/toast';
import { confirm } from '$lib/stores/confirmModal';

export interface ScriptTileInfo {
	/** <dashboardId>/<tileId>: the helper keeps one active run per key. */
	key: string;
	name: string;
	action: string;
	showOutput: boolean;
	whenClicked: 'run' | 'confirm';
	stopAfterMinutes?: number;
}

export interface OutLine {
	kind: 'out' | 'err';
	text: string;
}

export interface Shown {
	message: string;
	reason?: string;
}

export interface TileRun {
	key: string;
	name: string;
	action: string;
	showOutput: boolean;
	stopAfterMinutes?: number;
	runId?: string;
	/**
	 * starting: asked the helper; running: following its output; ended: the end came;
	 * failed-to-start: the helper couldn't start it (error says why); lost: the output stream
	 * couldn't be followed any more (the script may still be running).
	 */
	phase: 'starting' | 'running' | 'ended' | 'failed-to-start' | 'lost';
	/** ms since the epoch: when the run started (the helper's time for a reattached run). */
	startedAt: number;
	/** The newest lines (at most maxLines); hiddenLines counts the older ones not kept here. */
	lines: OutLine[];
	hiddenLines: number;
	/** The helper's own "… earlier output trimmed (N KB)" note, kept apart so it always shows. */
	trimNote?: string;
	end?: EndInfo;
	error?: Shown;
	stopError?: Shown;
	stopping?: boolean;
}

export type ScriptPopup =
	| { kind: 'run'; key: string }
	| {
			kind: 'no-helper';
			name: string;
			action: string;
			/** The state this browser is in with the helper (a HelperErrorCode). */
			state: HelperErrorCode;
			lead: string;
			message: string;
			detail?: string;
			/** The browser may have been asking whether HOPS can reach this computer. */
			promptHint?: boolean;
	  };

export interface RunsDeps {
	startRun(action: string, tileKey: string, stopAfterSeconds?: number): Promise<{ runId: string; existing: boolean }>;
	streamRun(runId: string, onEvent: (e: RunEvent) => void): () => void;
	stopRun(runId: string): Promise<void>;
	activeRuns(): Promise<RunInfo[]>;
	findHelper(): Promise<FindResult>;
	confirm(o: { title: string; message: string; confirmText: string; cancelText: string; confirmStyle?: 'primary' }): Promise<boolean>;
	toast: {
		info(t: string, ms?: number): unknown;
		success(t: string, ms?: number): unknown;
		error(t: string, ms?: number): unknown;
		warning(t: string, ms?: number): unknown;
	};
	now(): number;
	/** How often new lines reach the page (batched, so a flood of output never blocks it). Default 100 ms. */
	flushMs?: number;
	/** How many lines a pop-up keeps (the newest). Default 2000. */
	maxLines?: number;
	/** sessionStorage: the runs this tab follows, so an end during a reload is still said. */
	storage(): Pick<Storage, 'getItem' | 'setItem' | 'removeItem'> | undefined;
}

// ---- words ------------------------------------------------------------------------------

export function formatDuration(ms: number): string {
	const s = Math.max(0, ms) / 1000;
	if (s < 60) return `${s.toFixed(1)} s`;
	const whole = Math.floor(s);
	if (whole < 3600) return `${Math.floor(whole / 60)} min ${whole % 60} s`;
	return `${Math.floor(whole / 3600)} h ${Math.floor((whole % 3600) / 60)} min`;
}

/** A running timer: 0:07, 12:03, 1:02:03. */
export function formatClock(ms: number): string {
	const t = Math.max(0, Math.floor(ms / 1000));
	const h = Math.floor(t / 3600);
	const m = Math.floor((t % 3600) / 60);
	const s = String(t % 60).padStart(2, '0');
	return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
}

export function limitText(minutes: number): string {
	if (minutes % 60 === 0) {
		const h = minutes / 60;
		return `${h} hour${h === 1 ? '' : 's'}`;
	}
	return `${minutes} minute${minutes === 1 ? '' : 's'}`;
}

/** The pop-up's end line for each end status. */
export function endText(end: EndInfo, ctx: { action: string; stopAfterMinutes?: number }): string {
	switch (end.status) {
		case 'finished':
			return `Finished in ${formatDuration(end.durationMs)}`;
		case 'failed':
			return end.exitCode === undefined
				? `Failed after ${formatDuration(end.durationMs)}`
				: `Failed (exit ${end.exitCode}) after ${formatDuration(end.durationMs)}`;
		case 'stopped':
			return 'Stopped by you';
		case 'timed-out':
			return ctx.stopAfterMinutes
				? `Stopped after its time limit (${limitText(ctx.stopAfterMinutes)})`
				: 'Stopped after its time limit';
		case 'could-not-start':
			return `Couldn't start: ${end.reason?.trim() || 'no reason was given'}`;
		case 'missing-action':
			return `This computer's HOPS actions folder has no script called '${ctx.action}'`;
	}
}

/** The SSH script fields of a tile, with their defaults (absent: show output, run at once, no limit). */
export function tileInfo(entry: Entry, dashboardId: string): ScriptTileInfo {
	return {
		key: `${dashboardId}/${entry.id}`,
		name: entry.name,
		action: entry.action ?? '',
		showOutput: entry.showOutput !== false,
		whenClicked: entry.whenClicked === 'confirm' ? 'confirm' : 'run',
		stopAfterMinutes: typeof entry.stopAfterMinutes === 'number' ? entry.stopAfterMinutes : undefined
	};
}

/** Errors that mean "no usable helper here": the click shows the no-helper pop-up, not a run. */
const NO_HELPER = new Set<HelperErrorCode>([
	'checking',
	'not-found',
	'blocked',
	'found-not-connected',
	'unsupported-os',
	'unsupported-device',
	'wrong-app',
	'helper-outdated',
	'unverified-helper',
	'not-connected',
	'origin-not-allowed',
	'unknown-connection',
	'storage-unavailable'
]);
/** These say only that the connection is gone; one look says what the helper's state is. */
const LOOK_ONCE = new Set<HelperErrorCode>(['not-connected', 'origin-not-allowed', 'unknown-connection']);

function leadFor(state: HelperErrorCode, action: string): string {
	const start = `This tile runs '${action}' through the HOPS helper`;
	switch (state) {
		case 'not-found':
		case 'unsupported-os':
		case 'unsupported-device':
			return `${start}, which isn't on this device.`;
		case 'found-not-connected':
		case 'not-connected':
		case 'origin-not-allowed':
		case 'unknown-connection':
			return `${start}. It's on this computer, but this browser isn't connected to it yet.`;
		default:
			return `${start}, which HOPS can't use from here.`;
	}
}

function shownOf(e: unknown): Shown {
	if (e instanceof HelperError) return e.reason ? { message: e.message, reason: e.reason } : { message: e.message };
	return { message: 'Something went wrong in this page.', reason: e instanceof Error ? e.message : String(e) };
}

const both = (s: Shown) => (s.reason ? `${s.message} ${s.reason}` : s.message);

const TRIM_NOTE = /^… earlier output trimmed \(\d+ KB\)$/;
const WATCH_KEY = 'hops-script-runs-following';

export interface Runs {
	runs: Readable<Record<string, TileRun>>;
	popup: Readable<ScriptPopup | null>;
	/** A click on an SSH script tile. */
	run(info: ScriptTileInfo): Promise<void>;
	/** A tile on the page says what it is (its name for a reattached run). */
	register(info: ScriptTileInfo): void;
	/** Once per page: ask the helper what is running for this browser and follow it. */
	reattach(): Promise<void>;
	stop(key: string): Promise<void>;
	closePopup(): void;
}

export function createRuns(deps: RunsDeps): Runs {
	const runs = writable<Record<string, TileRun>>({});
	const popup = writable<ScriptPopup | null>(null);
	const tiles = new Map<string, ScriptTileInfo>();
	const busy = new Set<string>(); // asking to confirm, or starting
	const maxLines = deps.maxLines ?? 2000;
	const flushMs = deps.flushMs ?? 100;
	let reattaching: Promise<void> | null = null;

	// ---- the runs this tab follows (sessionStorage; never trusted for anything but "say its end") ----
	function following(): Set<string> {
		try {
			const raw = deps.storage()?.getItem(WATCH_KEY);
			const v: unknown = raw ? JSON.parse(raw) : [];
			return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []);
		} catch {
			return new Set();
		}
	}
	function setFollowing(ids: Set<string>) {
		try {
			const s = deps.storage();
			if (!s) return;
			if (ids.size === 0) s.removeItem(WATCH_KEY);
			else s.setItem(WATCH_KEY, JSON.stringify([...ids].slice(-50)));
		} catch {
			// Storage blocked: an end during a reload then isn't said again; the run itself is unaffected.
		}
	}
	function follow(runId: string) {
		const s = following();
		s.add(runId);
		setFollowing(s);
	}
	function unfollow(runId: string) {
		const s = following();
		if (s.delete(runId)) setFollowing(s);
	}

	function update(key: string, fn: (r: TileRun) => TileRun) {
		runs.update((all) => (all[key] ? { ...all, [key]: fn(all[key]) } : all));
	}
	const isActive = (r: TileRun | undefined) => !!r && (r.phase === 'starting' || r.phase === 'running');
	const popupOpenFor = (key: string) => {
		const p = get(popup);
		return p?.kind === 'run' && p.key === key;
	};

	function endToast(r: TileRun, e: EndInfo) {
		const q = `'${r.name}'`;
		if (e.status === 'finished') deps.toast.success(`${q} finished`);
		else if (e.status === 'failed') deps.toast.error(e.exitCode === undefined ? `${q} failed` : `${q} failed (exit ${e.exitCode})`, 10000);
		else if (e.status === 'stopped') deps.toast.info(`${q}: ${endText(e, r)}`);
		else deps.toast.error(`${q}: ${endText(e, r)}`, 10000);
	}

	/** Follow a run's output: lines are batched (flushMs), the end and errors go through at once. */
	function watch(key: string, runId: string) {
		follow(runId);
		let pending: OutLine[] = [];
		let pendingNote: string | undefined;
		let timer: ReturnType<typeof setTimeout> | undefined;
		const flush = () => {
			timer = undefined;
			if (pending.length === 0 && pendingNote === undefined) return;
			const add = pending;
			const note = pendingNote;
			pending = [];
			pendingNote = undefined;
			update(key, (r) => {
				if (r.runId !== runId) return r;
				const all = r.lines.concat(add);
				const over = Math.max(0, all.length - maxLines);
				return {
					...r,
					lines: over ? all.slice(over) : all,
					hiddenLines: r.hiddenLines + over,
					trimNote: note ?? r.trimNote
				};
			});
		};
		deps.streamRun(runId, (e) => {
			if (e.type === 'out' || e.type === 'err') {
				if (e.type === 'out' && TRIM_NOTE.test(e.line)) pendingNote = e.line;
				else pending.push({ kind: e.type, text: e.line });
				timer ??= setTimeout(flush, flushMs);
				return;
			}
			if (timer) clearTimeout(timer);
			flush();
			const r = get(runs)[key];
			if (!r || r.runId !== runId) return;
			if (e.type === 'end') {
				const { type: _t, seq: _s, ...info } = e;
				update(key, (x) => ({ ...x, phase: 'ended', end: info, stopping: false }));
				unfollow(runId);
				if (!popupOpenFor(key)) endToast(r, info);
				return;
			}
			if (e.type !== 'error') return;
			const err = shownOf(e.error);
			update(key, (x) => ({ ...x, phase: 'lost', error: err, stopping: false }));
			if (!popupOpenFor(key)) deps.toast.error(`'${r.name}': ${both(err)}`, 10000);
		});
	}

	async function noHelper(info: ScriptTileInfo, e: HelperError) {
		let state: HelperErrorCode = e.code;
		let message = e.message;
		let detail = e.reason;
		let promptHint = false;
		if (LOOK_ONCE.has(e.code)) {
			// The connection is gone, or was never made here: one look says which state this browser is in.
			try {
				const r = await deps.findHelper();
				promptHint = !!r.promptPossible;
				if (r.state !== 'connected') {
					state = r.state;
					message = new HelperError(r.state).message;
					detail = r.detail;
				}
			} catch (err) {
				const s = shownOf(err);
				if (err instanceof HelperError) state = err.code;
				message = s.message;
				detail = s.reason;
			}
		}
		popup.set({
			kind: 'no-helper',
			name: info.name,
			action: info.action,
			state,
			lead: leadFor(state, info.action),
			message,
			...(detail ? { detail } : {}),
			...(promptHint ? { promptHint } : {})
		});
	}

	async function run(info: ScriptTileInfo): Promise<void> {
		tiles.set(info.key, info);
		const current = get(runs)[info.key];
		if (busy.has(info.key)) return;
		if (isActive(current)) {
			popup.set({ kind: 'run', key: info.key });
			return;
		}
		busy.add(info.key);
		try {
			if (info.whenClicked === 'confirm') {
				const ok = await deps.confirm({
					title: 'Run this script?',
					message: `Run '${info.name}' on this computer?`,
					confirmText: 'Run',
					cancelText: 'Cancel',
					confirmStyle: 'primary'
				});
				if (!ok) return;
			}
			const fresh: TileRun = {
				key: info.key,
				name: info.name,
				action: info.action,
				showOutput: info.showOutput,
				stopAfterMinutes: info.stopAfterMinutes,
				phase: 'starting',
				startedAt: deps.now(),
				lines: [],
				hiddenLines: 0
			};
			runs.update((all) => ({ ...all, [info.key]: fresh }));
			let started: { runId: string; existing: boolean };
			try {
				started = await deps.startRun(
					info.action,
					info.key,
					info.stopAfterMinutes ? info.stopAfterMinutes * 60 : undefined
				);
			} catch (e) {
				if (e instanceof HelperError && NO_HELPER.has(e.code)) {
					runs.update((all) => {
						const { [info.key]: _gone, ...rest } = all;
						return rest;
					});
					await noHelper(info, e);
					return;
				}
				const err = shownOf(e);
				update(info.key, (r) => ({ ...r, phase: 'failed-to-start', error: err }));
				if (info.showOutput) popup.set({ kind: 'run', key: info.key });
				else deps.toast.error(`'${info.name}' didn't start: ${both(err)}`, 10000);
				return;
			}
			update(info.key, (r) => ({ ...r, runId: started.runId, phase: 'running' }));
			if (info.showOutput) popup.set({ kind: 'run', key: info.key });
			else deps.toast.info(`'${info.name}' is running…`);
			watch(info.key, started.runId);
		} finally {
			busy.delete(info.key);
		}
	}

	async function doReattach(): Promise<void> {
		let list: RunInfo[];
		try {
			list = await deps.activeRuns();
		} catch (e) {
			// Not connected: this browser can't have started anything there. Anything else is said.
			if (e instanceof HelperError && e.code === 'not-connected') return;
			deps.toast.warning(
				`HOPS couldn't check whether SSH scripts started from this browser are still running. ${both(shownOf(e))}`,
				10000
			);
			return;
		}
		const followed = following();
		for (const ri of list) {
			const t = tiles.get(ri.tileKey);
			const name = t?.name ?? ri.action;
			if (ri.state === 'running') {
				if (isActive(get(runs)[ri.tileKey]) || busy.has(ri.tileKey)) continue;
				const started = Date.parse(ri.startedAt);
				runs.update((all) => ({
					...all,
					[ri.tileKey]: {
						key: ri.tileKey,
						name,
						action: ri.action,
						showOutput: t?.showOutput ?? true,
						stopAfterMinutes: t?.stopAfterMinutes,
						runId: ri.runId,
						phase: 'running',
						startedAt: Number.isFinite(started) ? started : deps.now(),
						lines: [],
						hiddenLines: 0
					}
				}));
				watch(ri.tileKey, ri.runId);
			} else if (ri.end && followed.has(ri.runId)) {
				// It ended while this page was reloading: say how, once.
				unfollow(ri.runId);
				endToast(
					{
						key: ri.tileKey,
						name,
						action: ri.action,
						showOutput: true,
						stopAfterMinutes: t?.stopAfterMinutes,
						phase: 'ended',
						startedAt: 0,
						lines: [],
						hiddenLines: 0
					},
					ri.end
				);
			}
		}
	}

	return {
		runs: { subscribe: runs.subscribe },
		popup: { subscribe: popup.subscribe },
		run,
		register(info) {
			tiles.set(info.key, info);
			// A reattached run first shown under its action's name takes the tile's own.
			update(info.key, (r) => (r.name === r.action && info.name !== r.name ? { ...r, name: info.name, showOutput: info.showOutput, stopAfterMinutes: info.stopAfterMinutes } : r));
		},
		reattach() {
			reattaching ??= doReattach();
			return reattaching;
		},
		async stop(key) {
			const r = get(runs)[key];
			if (!r?.runId || !isActive(r)) return;
			update(key, (x) => ({ ...x, stopping: true, stopError: undefined }));
			try {
				await deps.stopRun(r.runId);
			} catch (e) {
				update(key, (x) => ({ ...x, stopping: false, stopError: shownOf(e) }));
			}
		},
		closePopup() {
			popup.set(null);
		}
	};
}

// ---- the page's own runs ------------------------------------------------------------------

let pageRuns: Runs | undefined;

/** The page's runs (one per browser tab), bound to the HOPS helper client, toasts and confirm. */
export function scriptRuns(): Runs {
	pageRuns ??= createRuns({
		startRun: helper.startRun,
		streamRun: helper.streamRun,
		stopRun: helper.stopRun,
		activeRuns: helper.activeRuns,
		findHelper: () => helper.findHelper(),
		confirm,
		toast,
		now: () => Date.now(),
		storage: () => (typeof sessionStorage === 'undefined' ? undefined : sessionStorage)
	});
	return pageRuns;
}

/** A click on an SSH script tile (view mode): confirm if asked, run, and show what it prints. */
export function runSshScript(entry: Entry, dashboardId: string): Promise<void> {
	return scriptRuns().run(tileInfo(entry, dashboardId));
}
