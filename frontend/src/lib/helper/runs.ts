// Remote script tiles: the runs this page knows about, keyed by tileKey (<dashboardId>/<tileId>).
//
// - A run belongs to the tile, not the browser: HOPS keeps one run per tile and asks the HOPS
//   helper on the tile's computer to run it. A click on a tile that is starting or running reopens
//   its pop-up; a click from another browser gets the same run (existing).
// - With "Show the output" on, the pop-up opens at once and shows lines as they come; closing it
//   leaves the script running (the tile shows a running marker) and the end comes as a toast.
// - With it off: "'<name>' is running…", then a toast at the end. Failures always show.
// - Each page showing a dashboard with remote script tiles asks HOPS what runs there (once at once,
//   then every pollMs while the page is visible or a run goes on), so runs started from other browsers show their
//   marker and their end toast here too, and a reload reattaches.
// - Only the run whose pop-up is open has its output streamed: a browser allows 6 connections to one
//   HOPS on plain http, all its tabs together, so one for each running script could leave none for
//   anything else. Every other run's end comes from that list.
// - Refusals (computer offline, not set up here, sign in needed, HOPS busy, too many starts…) each
//   have their own words, in the pop-up or as a toast.
//
// Nothing here is a scheduler: HOPS only runs the script and shows what it prints.

import { formatDuration, formatMinutes, hopsNow } from '#lib/utils/dateTime.ts';
import { writable, get, type Readable } from 'svelte/store';
import type { TileItem } from '#lib/types/index.ts';
import { RunError, runApi, visitorCantRun, type EndInfo, type RunErrorCode, type RunEvent, type RunInfo } from './runApi';
import { toast } from '#lib/stores/toast.ts';
import { confirm } from '#lib/stores/confirmModal.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { checkAuth, noteSessionExpired } from '#lib/utils/api.ts';

export interface ScriptTileInfo {
	/** <dashboardId>/<tileId>: HOPS keeps one active run per tile. */
	key: string;
	dashboardId: string;
	tileId: string;
	name: string;
	action: string;
	showOutput: boolean;
	whenClicked: 'run' | 'confirm';
	stopAfterMinutes?: number;
	signedInOnly: boolean;
	/** The id of the computer the tile runs on (its stored field), so the pop-up can name it at once. */
	computer?: string;
}

/**
 * The names of the computers this page has been told about (by the tile editor, Settings › HOPS
 * helpers, or HOPS's run answers), by id: the run window names a tile's computer from the start of a
 * run when the page already knows it. Only a name: never used to decide anything.
 */
const computerNames = new Map<string, string>();
/** The same names as a store, so what shows them (a remote script tile's dot) updates when one is learnt. */
const computerNamesStore = writable<ReadonlyMap<string, string>>(new Map());
export const knownComputerNames: Readable<ReadonlyMap<string, string>> = { subscribe: computerNamesStore.subscribe };
export function rememberComputerNames(list: ReadonlyArray<{ id: string; name: string }>): void {
	let changed = false;
	for (const c of list) {
		if (c.id && c.name && computerNames.get(c.id) !== c.name) {
			computerNames.set(c.id, c.name);
			changed = true;
		}
	}
	if (changed) computerNamesStore.set(new Map(computerNames));
}
export function knownComputerName(id: string | undefined): string | undefined {
	return id ? computerNames.get(id) : undefined;
}

export interface OutLine {
	/** Unique per page: the pop-up keys its lines by it, so a full window drops one node, not all. */
	id: number;
	kind: 'out' | 'err';
	text: string;
}

export interface Shown {
	message: string;
	reason?: string;
	/** A page to go to about it (an admin's "Set it up in Settings › HOPS helpers"). */
	link?: { href: string; text: string };
	/** HOPS no longer has the run (it isn't asked about again). */
	vanished?: boolean;
	/** HOPS has the run, and shows it to visitors no more (NOT_SHOWN). */
	hidden?: boolean;
}

export interface TileRun {
	key: string;
	name: string;
	action: string;
	showOutput: boolean;
	stopAfterMinutes?: number;
	runId?: string;
	/**
	 * starting: asked HOPS; running: following its output; ended: the end came;
	 * failed-to-start: HOPS refused or couldn't start it (error says why); lost: the output stream
	 * couldn't be followed any more (error says why; the script may still be running).
	 */
	phase: 'starting' | 'running' | 'ended' | 'failed-to-start' | 'lost';
	/** ms since the epoch: when the run started (HOPS's time for a reattached run). */
	startedAt: number;
	/**
	 * The newest lines: at most maxLines and about maxBytes (like HOPS's own 1 MiB cap), so a
	 * script that never ends a line can't fill the tab. hiddenLines / hiddenBytes count what was let go
	 * here. Nothing is kept when Show the output is off, and an ended run's lines go once its end has been
	 * shown and its pop-up is closed (only the end is kept).
	 */
	lines: OutLine[];
	keptBytes: number;
	hiddenLines: number;
	hiddenBytes: number;
	/** Which limit let earlier output go here: the line count, the size (each with its limit), or both. */
	trimmedBy?: { lines?: number; bytes?: number };
	/** Lines longer than 64 KiB that were cut, and how many characters the cuts dropped (never silent). */
	cutLines: number;
	cutChars: number;
	/** HOPS's own "… earlier output trimmed (N KB)" note, kept apart so it always shows. */
	trimNote?: string;
	end?: EndInfo;
	error?: Shown;
	stopError?: Shown;
	stopping?: boolean;
	/** HOPS refuses to send this run's output to this page for now (too many streams or viewers). */
	refused?: boolean;
	/** Its end came from HOPS's list after this page lost its output: what it printed isn't known here. */
	outputMissed?: boolean;
	/** The start of HOPS that told this page about the run (X-HOPS-Boot-Id). */
	bootId?: string;
	/** The name of the computer it runs on, once HOPS has named it (the pop-up's "on <computer>"). */
	computer?: string;
}

export type ScriptPopup = { kind: 'run'; key: string };

export interface RunsDeps {
	/** Which computer the tile runs on (its name), or the refusal a start would get. */
	checkTile(tileId: string, dashboardId: string): Promise<{ computer: string; computerName: string }>;
	startRun(tileId: string, dashboardId: string): Promise<{ runId: string; existing: boolean; bootId?: string }>;
	streamRun(runId: string, onEvent: (e: RunEvent) => void): () => void;
	stopRun(runId: string): Promise<void>;
	activeRuns(dashboardId: string): Promise<RunInfo[]>;
	confirm(o: { title: string; message: string; confirmText: string; cancelText: string; confirmStyle?: 'primary' }): Promise<boolean>;
	toast: {
		info(t: string, ms?: number): unknown;
		success(t: string, ms?: number): unknown;
		error(t: string, ms?: number): unknown;
		warning(t: string, ms?: number): unknown;
	};
	now(): number;
	/** Whether this page is signed in to HOPS (the admin's link; signed-in-only tiles). */
	signedIn(): boolean;
	/** The page believed it was signed in but HOPS says sign in: the app's session-expired flow. */
	sessionExpired?(): void;
	/**
	 * Ask HOPS whether this page's session still holds (GET /api/auth/check): 'unknown' when HOPS
	 * couldn't say. An ended session also goes through the app's session-expired flow.
	 */
	checkSession?(): Promise<'signed-in' | 'signed-out' | 'unknown'>;
	/** The start of HOPS (X-HOPS-Boot-Id) the run API last heard from. */
	bootId?(): string | undefined;
	/** Waits before a refused stream (too many streams or viewers) is asked again: 15 s, doubling to 60 s. */
	refusedRetryMs?: { first: number; max: number };
	/** Whether the page is on screen (no asking while it's hidden). Default: always. */
	visible?(): boolean;
	/** How often a page showing a dashboard asks what runs there. Default 5 s. */
	pollMs?: number;
	/** How often new lines reach the page (batched, so a flood of output never blocks it). Default 100 ms. */
	flushMs?: number;
	/** How many lines a pop-up keeps (the newest). Default 2000. */
	maxLines?: number;
	/** About how many bytes of output a pop-up keeps (counted as characters + 1 per line). Default 1 MiB. */
	maxBytes?: number;
	/** sessionStorage: the runs this tab follows, so an end during a reload is still said. */
	storage(): Pick<Storage, 'getItem' | 'setItem' | 'removeItem'> | undefined;
}

// ---- words ------------------------------------------------------------------------------

/**
 * The reason HOPS sent with an end, as a sentence to put after the end's own words ('' with none): why a
 * stop left something running, why a run failed. No end drops it.
 */
function whyAfter(end: EndInfo): string {
	const reason = end.reason?.trim();
	return reason ? ` ${sentence(reason)}` : '';
}
/** An end's own words, then its reason as a second sentence. */
function withWhy(words: string, end: EndInfo): string {
	const why = whyAfter(end);
	return why ? `${words}.${why}` : words;
}

/** The ends endText words: finished and failed have words of their own, in endToast and in runStatus. */
export type OtherEnd = Exclude<EndInfo['status'], 'finished' | 'failed'>;

/** The words of every other end, for its toast (the pop-up's bar uses some of them too). */
export function endText(status: OtherEnd, end: EndInfo, ctx: { action: string; stopAfterMinutes?: number }): string {
	switch (status) {
		case 'stopped':
			// Never "by you": every page showing the tile says it, and HOPS doesn't know who pressed Stop.
			return withWhy('Stopped before it finished', end);
		case 'timed-out':
			return withWhy(`Stopped after its time limit${ctx.stopAfterMinutes ? ` (${formatMinutes(ctx.stopAfterMinutes)})` : ''}`, end);
		case 'could-not-start':
			return `Couldn't start: ${end.reason?.trim() || 'no reason was given'}`;
		case 'missing-action':
			// The helper says which it was: no such script, or the folder itself is gone.
			return end.reason?.trim() || `That computer's HOPS actions folder has no script called "${ctx.action}"`;
		// HOPS words these with the computer's name (helpers/runs.go); the fallbacks never show in practice.
		case 'lost':
			return end.reason?.trim() || "The HOPS helper on this tile's computer restarted, which stops a running script, so this run ended early.";
		case 'no-answer':
			return end.reason?.trim() || "This tile's computer didn't answer Stop, so HOPS can't tell whether the script stopped. Look on that computer.";
		case 'offline':
			return end.reason?.trim() || `This tile's computer stopped answering while "${ctx.action}" ran; its end wasn't seen.`;
	}
}

/**
 * The pop-up's status bar: a bold first word (Running, Finished, Failed, Stopped, Ended early…), then
 * the rest in plain words, and its colour (tone). Every end and refusal has its own words.
 */
export interface RunStatusBar {
	tone: 'run' | 'ok' | 'bad' | 'warn';
	word: string;
	rest: string;
}
export function runStatus(run: Pick<TileRun, 'phase' | 'end' | 'error' | 'stopping' | 'action' | 'stopAfterMinutes' | 'lines'>): RunStatusBar {
	switch (run.phase) {
		case 'starting':
			return { tone: 'run', word: 'Starting…', rest: '' };
		case 'running':
			return { tone: 'run', word: run.stopping ? 'Stopping…' : 'Running', rest: '' };
		case 'failed-to-start':
			return { tone: 'bad', word: "Couldn't run.", rest: run.error?.message ?? '' };
		case 'lost':
			return { tone: 'warn', word: run.error?.hidden ? 'Not shown any more.' : 'Lost contact.', rest: run.error?.message ?? '' };
	}
	const e = run.end;
	if (!e) return { tone: 'run', word: '', rest: '' };
	// Under a second reads as such, never "0:00".
	const quick = e.durationMs < 1000;
	const inTime = quick ? 'in under a second' : `in ${formatDuration(e.durationMs)}`;
	const after = quick ? 'within a second' : `after ${formatDuration(e.durationMs)}`;
	switch (e.status) {
		case 'finished':
			return { tone: 'ok', word: 'Finished', rest: `${inTime}. It worked.${whyAfter(e)}` };
		case 'failed': {
			const red = run.lines.some((l) => l.kind === 'err') ? ' Its error messages are marked in red below.' : '';
			return { tone: 'bad', word: 'Failed', rest: `${after}${e.exitCode === undefined ? '' : `: the script ended with error code ${e.exitCode}`}.${red}${whyAfter(e)}` };
		}
		case 'stopped':
			return { tone: 'warn', word: 'Stopped', rest: `${after}.${whyAfter(e)}` };
		case 'timed-out':
			return { tone: 'warn', word: 'Stopped', rest: `after its time limit${run.stopAfterMinutes ? ` (${formatMinutes(run.stopAfterMinutes)})` : ''}.${whyAfter(e)}` };
		case 'could-not-start':
			return { tone: 'bad', word: "Couldn't start.", rest: sentence(e.reason?.trim() || 'No reason was given.', run.action) };
		case 'missing-action':
			return { tone: 'bad', word: "Couldn't start.", rest: sentence(endText(e.status, e, run)) };
		case 'no-answer':
			// Not an end: the script may still be running.
			return { tone: 'warn', word: 'Lost contact.', rest: endText(e.status, e, run) };
		case 'lost':
		case 'offline':
			// HOPS's own words may end "…, so this run ended early.": the bold word already says it.
			return { tone: 'warn', word: 'Ended early.', rest: endText(e.status, e, run).replace(/,? so this run ended early\.$/, '.') };
	}
}

/**
 * A reason as a sentence: a capital first letter and a full stop. One that begins with a path or a file's name (the
 * script's own, with or without its extension) keeps its own first letter.
 */
function sentence(s: string, script = ''): string {
	const named = /^\S*[./\\]\w/.test(s) || (script !== '' && s.startsWith(`${script} `));
	const t = named ? s : s.charAt(0).toUpperCase() + s.slice(1);
	return /[.!?…]$/.test(t) ? t : `${t}.`;
}

/**
 * How a tile's run looks once it is no longer running (the tile's end flourish and the words its
 * label gains): finished; failed (it failed, timed out, was lost, couldn't start, or this page lost
 * it); quiet (stopped before it finished, still running somewhere this page can't follow, or no run at all).
 */
export function runOutcome(run: Pick<TileRun, 'phase' | 'end' | 'refused' | 'error'> | undefined): 'finished' | 'failed' | 'quiet' {
	if (!run) return 'quiet';
	switch (run.phase) {
		case 'ended':
			if (!run.end) return 'quiet';
			return run.end.status === 'finished' ? 'finished' : run.end.status === 'stopped' ? 'quiet' : 'failed';
		case 'failed-to-start':
			return 'failed';
		case 'lost':
			return run.refused || run.error?.hidden ? 'quiet' : 'failed';
		default:
			return 'quiet';
	}
}

/** The remote script part of a tile, as a run needs it (no part: show output, run at once, no limit, signed-in only). */
export function tileInfo(entry: TileItem, dashboardId: string): ScriptTileInfo {
	return {
		key: `${dashboardId}/${entry.id}`,
		dashboardId,
		tileId: entry.id,
		name: entry.name,
		action: entry.script?.action ?? '',
		showOutput: entry.script?.showOutput !== false,
		whenClicked: entry.script?.whenClicked === 'confirm' ? 'confirm' : 'run',
		stopAfterMinutes: typeof entry.script?.stopAfterMinutes === 'number' ? entry.script.stopAfterMinutes : undefined,
		// No script part (never sent so) is signed-in only (safe by default); only an explicit false lets visitors run it.
		signedInOnly: entry.script?.signedInOnly !== false,
		...(entry.script?.computer ? { computer: entry.script.computer } : {})
	};
}

const SETUP_LINK = { href: '/settings/helpers', text: 'Set it up in Settings › HOPS helpers' };
const UPDATE_LINK = { href: '/settings/helpers', text: 'Update it in Settings › HOPS helpers' };

/** Faults of HOPS itself: its own words for them (its database, its log) are the admin's. */
const HOPS_FAULTS = new Set<RunErrorCode>(['sign-in-unreadable', 'config-unreadable', 'server-error', 'http']);

/** Why a tile couldn't run (or be followed, or stopped), in its own words for each code. */
export function shownFor(e: unknown, tile: { name: string }, signedIn: boolean, during: 'start' | 'follow' | 'stop' = 'start'): Shown {
	if (!(e instanceof RunError)) {
		return { message: 'This page hit a problem. Reload the page and try again.', reason: e instanceof Error ? e.message : String(e) };
	}
	const q = `"${tile.name}"`;
	// Why HOPS itself couldn't is the admin's only (R2, who is told why).
	const withReason = (message: string): Shown => (e.reason && signedIn ? { message, reason: e.reason } : { message });
	if (!signedIn && HOPS_FAULTS.has(e.code)) {
		return { message: during === 'start' ? `HOPS can't run ${q} right now. Try again in a minute.` : "HOPS can't do that right now. Try again in a minute." };
	}
	if (!signedIn && (e.code === 'helper-uninstalled' || e.code === 'computer-unknown' || e.code === 'helper-outdated')) {
		return { message: visitorCantRun(q) };
	}
	switch (e.code) {
		case 'computer-offline':
			return {
				message: e.computer
					? `"${e.computer}" isn't connected to HOPS right now, so ${q} can't run. Check it is switched on and the HOPS helper is running.`
					: `This tile's computer isn't connected to HOPS right now, so ${q} can't run. Check it is switched on and the HOPS helper is running.`
			};
		case 'helper-uninstalled':
			return {
				message: e.computer
					? `The HOPS helper was uninstalled from "${e.computer}", so ${q} can't run. To use this tile again, add the computer again (Settings › HOPS helpers › Add a computer), then choose it in the tile (in edit mode: the tile's Edit… › Computer).`
					: e.message
			};
		case 'computer-unknown':
			return { message: e.message, link: SETUP_LINK };
		case 'helper-outdated': {
			const message = e.computer
				? `The HOPS helper on "${e.computer}" is too old for this HOPS, so ${q} can't run. Update it (Settings › HOPS helpers).`
				: e.message;
			return { message, link: UPDATE_LINK };
		}
		case 'sign-in-needed':
			// The page believed it was signed in: the session ended (the app's session-expired flow says so too).
			return signedIn
				? { message: `Your HOPS sign-in has ended. Sign in again to run ${q}.` }
				: { message: `${q} runs only for people signed in to HOPS. Sign in to run it.` };
		case 'run-unknown':
			// While followed, runs.ts words it with what it knows (vanishedShown); this is the plain case.
			return during === 'stop' ? { message: e.message } : { message: `HOPS restarted while ${q} ran; its end wasn't seen.` };
		default:
			return withReason(e.message);
	}
}

/** HOPS keeps an ended run 10 minutes. */
const KEPT_MS = 10 * 60 * 1000;

/**
 * HOPS no longer has a run this page saw without its end. Another start of HOPS (boot id): it
 * restarted. Otherwise, a run that started over 10 minutes ago ended while nobody here followed it
 * (HOPS keeps an ended run 10 minutes). `ranAgain`: HOPS lists another run of the tile, and it drops
 * an ended run when its tile runs again. With no boot id to go on, a recent run means a restart.
 */
export function vanishedShown(name: string, run: { bootId?: string; startedAt: number }, answerBoot: string | undefined, now: number, ranAgain = false): Shown {
	const q = `"${name}"`;
	const restarted: Shown = { message: `HOPS restarted while ${q} ran; its end wasn't seen.` };
	if (run.bootId && answerBoot && run.bootId !== answerBoot) return restarted;
	if (ranAgain || now - run.startedAt > KEPT_MS) return { message: `${q} ended while this page wasn't following it; its result is no longer kept.` };
	if (run.bootId && answerBoot) {
		return { message: "HOPS doesn't have this run any more: it ended over 10 minutes ago, or HOPS restarted." };
	}
	return restarted;
}

/**
 * A visitor's page followed a run that HOPS no longer shows to visitors: its tile was limited to people signed in or
 * deleted, or its dashboard was made Admin only. One message for all 3 (owner, 2027-01-02).
 */
const NOT_SHOWN: Shown = {
	message: 'The admin has changed what visitors can see here. The script may still be running.',
	vanished: true,
	hidden: true
};

/** Stream refusals that last a while: asked again only after a wait. */
const REFUSALS = new Set(['too-many-streams', 'too-many-viewers']);

/** Looks in a row with no answer from HOPS (30 seconds) before the page says it lost touch with what it follows. */
const LOOKS_UNTIL_LOST = 6;

const both = (s: Shown) => (s.reason ? `${s.message} ${s.reason}` : s.message);

const WATCH_KEY = 'hops-script-runs-following';
const WARNED_KEY = 'hops-script-reattach-warned';
/** HOPS splits a line at 64 KiB; a longer one here is cut too, so one line can't exceed the cap. */
const MAX_LINE_CHARS = 64 * 1024;

export interface Runs {
	runs: Readable<Record<string, TileRun>>;
	popup: Readable<ScriptPopup | null>;
	/**
	 * Set when HOPS couldn't be asked what is running on a dashboard: the remote script tiles show a quiet
	 * marker (the toast is given once per browser tab session). Cleared by the next answer.
	 */
	reattachProblem: Readable<Shown | null>;
	/** A click on a remote script tile. */
	run(info: ScriptTileInfo): Promise<void>;
	/** A tile on the page says what it is (its name for a run found from the list). */
	register(info: ScriptTileInfo): void;
	/**
	 * A tile of this dashboard is on the page: ask HOPS what runs there now and every pollMs while
	 * any is. Returns the function that says it is gone.
	 */
	watchDashboard(dashboardId: string): () => void;
	/** Ask HOPS what runs on this dashboard now (also what watchDashboard does first). */
	refresh(dashboardId: string): Promise<void>;
	/** The page signed out: every run not known to be open to visitors goes, without a word. */
	signedOut(): void;
	stop(key: string): Promise<void>;
	closePopup(): void;
	/** Whether this page knows the tile well enough to run it again from its pop-up. */
	canRunAgain(key: string): boolean;
	/** The pop-up's Run again: closes it, then runs the tile as a click would (same confirm rule). */
	runAgain(key: string): void;
}

export function createRuns(deps: RunsDeps): Runs {
	const runs = writable<Record<string, TileRun>>({});
	const popup = writable<ScriptPopup | null>(null);
	const reattachProblem = writable<Shown | null>(null);
	const tiles = new Map<string, ScriptTileInfo>();
	const busy = new Set<string>(); // asking to confirm, or starting
	/** The stop function of the open pop-up's stream, by tileKey. */
	const streams = new Map<string, () => void>();
	/** Run ids this page has followed or said the end of: a later list never toasts them again. */
	const seen = new Set<string>();
	/** Dashboards on the page: how many tiles hold each, looks since HOPS last answered, its timer, and a pending let-go. */
	const dashboards = new Map<string, { refs: number; unanswered: number; timer?: ReturnType<typeof setInterval>; closing?: ReturnType<typeof setTimeout> }>();
	/** Dashboards HOPS has answered for (their first list is "after a reload"), and looks under way. */
	const listed = new Set<string>();
	const asking = new Map<string, Promise<void>>();
	/** Runs whose stream HOPS refused (too many streams or viewers): when to ask again. */
	const refused = new Map<string, { delay: number; until: number }>();
	const retry = deps.refusedRetryMs ?? { first: 15_000, max: 60_000 };
	const maxLines = deps.maxLines ?? 2000;
	const maxBytes = deps.maxBytes ?? 1024 * 1024;
	const flushMs = deps.flushMs ?? 100;
	const pollMs = deps.pollMs ?? 5000;
	let nextLineId = 1;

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
			// nsf: allow With storage blocked, an end during a reload isn't said again; the run itself is unaffected.
		}
	}
	/** This page follows the run from now on (its end is said here, once). */
	function follow(runId: string) {
		seen.add(runId);
		const s = following();
		s.add(runId);
		setFollowing(s);
	}
	/** When HOPS last listed each run this page follows as running (by this page's clock). */
	const lastListed = new Map<string, number>();
	/** A run this page follows that HOPS says it doesn't have, or has left out of its list. */
	function gone(r: TileRun, answerBoot: string | undefined, ranAgain = false): Shown {
		const sameStart = !!r.bootId && r.bootId === answerBoot;
		const lastKnown = Math.max(r.startedAt, lastListed.get(r.runId ?? '') ?? 0);
		// HOPS keeps an ended run 10 minutes, so one it had a moment ago is being kept from this visitor.
		if (!deps.signedIn() && sameStart && !ranAgain && deps.now() - lastKnown <= KEPT_MS) return NOT_SHOWN;
		return { ...vanishedShown(r.name, r, answerBoot, deps.now(), ranAgain), vanished: true };
	}
	function unfollow(runId: string) {
		lastListed.delete(runId);
		const s = following();
		if (s.delete(runId)) setFollowing(s);
	}
	/** True the first time in this browser tab's session (the list warning is given once). */
	function firstWarning(): boolean {
		try {
			const s = deps.storage();
			if (!s) return true;
			if (s.getItem(WARNED_KEY)) return false;
			s.setItem(WARNED_KEY, '1');
			return true;
		} catch {
			return true;
		}
	}

	function update(key: string, fn: (r: TileRun) => TileRun) {
		runs.update((all) => (all[key] ? { ...all, [key]: fn(all[key]) } : all));
	}
	const isActive = (r: TileRun | undefined) => !!r && (r.phase === 'starting' || r.phase === 'running');
	const popupOpenFor = (key: string) => get(popup)?.key === key;
	/** Running, and not streamed: its end comes from the list. */
	const byList = (r: TileRun) => r.phase === 'running' && !streams.has(r.key);
	const byListOn = (dashboardId: string) => Object.values(get(runs)).filter((r) => r.key.startsWith(`${dashboardId}/`) && byList(r));
	/** Whether a run's lines are kept at all: only while its tile shows the output. */
	const keepsOutput = (key: string) => tiles.get(key)?.showOutput ?? get(runs)[key]?.showOutput ?? true;
	const noOutput = {
		lines: [] as OutLine[],
		keptBytes: 0,
		hiddenLines: 0,
		hiddenBytes: 0,
		trimNote: undefined,
		trimmedBy: undefined,
		cutLines: 0,
		cutChars: 0
	};
	/** A new run of a tile. info.computer is the tile's computer id (never kept): its name, when known, is. */
	function blankRun(info: Pick<TileRun, 'key' | 'name' | 'action' | 'showOutput' | 'stopAfterMinutes'> & { computer?: string }, startedAt: number): TileRun {
		const { computer: id, ...rest } = info;
		const known = knownComputerName(id);
		return { ...rest, phase: 'starting', startedAt, ...noOutput, ...(known ? { computer: known } : {}) };
	}
	function stopStream(key: string) {
		streams.get(key)?.();
		streams.delete(key);
	}

	function endToast(r: Pick<TileRun, 'name' | 'action' | 'stopAfterMinutes'>, e: EndInfo) {
		const q = `"${r.name}"`;
		const why = whyAfter(e);
		if (e.status === 'finished') deps.toast.success(withWhy(`${q} finished`, e), why ? 10000 : undefined);
		else if (e.status === 'failed') deps.toast.error(withWhy(e.exitCode === undefined ? `${q} failed` : `${q} failed (the script ended with error code ${e.exitCode})`, e), 10000);
		// Stopped as asked is news; with a reason, some of it may still be running.
		else if (e.status === 'stopped' && why) deps.toast.warning(`${q}: ${endText(e.status, e, r)}`, 10000);
		else if (e.status === 'stopped') deps.toast.info(`${q}: ${endText(e.status, e, r)}`);
		else deps.toast.error(`${q}: ${endText(e.status, e, r)}`, 10000);
	}

	/** Shows a tile's pop-up (null: none), and streams its run, no other. */
	function showPopup(key: string | null) {
		const was = get(popup)?.key;
		if (was && was !== key) stopStream(was);
		popup.set(key ? { kind: 'run', key } : null);
		const r = key ? get(runs)[key] : undefined;
		if (r?.runId && byList(r)) watch(r.key, r.runId);
	}

	/** This page lost touch with a run: said in its pop-up, or as a toast when that isn't open. */
	function lose(r: TileRun, error: Shown) {
		if (r.runId) {
			refused.delete(r.runId);
			unfollow(r.runId);
		}
		update(r.key, (x) => (x.runId === r.runId ? { ...x, phase: 'lost', error, stopping: false, refused: false } : x));
		if (!popupOpenFor(r.key)) deps.toast.error(error.message.includes(`"${r.name}"`) ? both(error) : `"${r.name}": ${both(error)}`, 10000);
	}

	/** Stream the open pop-up's run: lines are batched (flushMs), the end and errors go through at once. */
	function watch(key: string, runId: string) {
		stopStream(key);
		let closed = false;
		// HOPS sends the output from its start: the first lines replace what an earlier window kept.
		let first = true;
		let pending: OutLine[] = [];
		let pendingBytes = 0;
		let pendingNote: string | undefined;
		let pendingCutLines = 0;
		let pendingCutChars = 0;
		let timer: ReturnType<typeof setTimeout> | undefined;
		const flush = () => {
			timer = undefined;
			if (pending.length === 0 && pendingNote === undefined) return;
			const add = pending;
			const addBytes = pendingBytes;
			const note = pendingNote;
			const cutL = pendingCutLines;
			const cutC = pendingCutChars;
			pending = [];
			pendingBytes = 0;
			pendingNote = undefined;
			pendingCutLines = 0;
			pendingCutChars = 0;
			update(key, (r) => {
				if (r.runId !== runId) return r;
				if (first) r = { ...r, ...noOutput };
				first = false;
				let lines = r.lines.concat(add);
				let bytes = r.keptBytes + addBytes;
				let drop = 0;
				let dropBytes = 0;
				const by = { ...r.trimmedBy };
				// The newest lines that fit both caps (always at least the newest one); note which cap applied.
				while (lines.length - drop > 1 && (lines.length - drop > maxLines || bytes - dropBytes > maxBytes)) {
					if (lines.length - drop > maxLines) by.lines = maxLines;
					else by.bytes = maxBytes;
					dropBytes += lines[drop].text.length + 1;
					drop++;
				}
				if (drop) lines = lines.slice(drop);
				bytes -= dropBytes;
				return {
					...r,
					lines,
					keptBytes: bytes,
					hiddenLines: r.hiddenLines + drop,
					hiddenBytes: r.hiddenBytes + dropBytes,
					trimmedBy: by.lines || by.bytes ? by : undefined,
					cutLines: r.cutLines + cutL,
					cutChars: r.cutChars + cutC,
					trimNote: note ?? r.trimNote
				};
			});
		};
		const stop = deps.streamRun(runId, (e) => {
			if (closed) return;
			if (e.type !== 'error' && refused.delete(runId)) update(key, (x) => (x.runId === runId ? { ...x, refused: false } : x));
			if (e.type === 'out' || e.type === 'err' || e.type === 'trimmed') {
				if (!keepsOutput(key)) return; // output off: nothing kept, only the end
				if (e.type === 'trimmed') pendingNote = e.line;
				else {
					let text = e.line;
					if (text.length > MAX_LINE_CHARS) {
						pendingCutLines++;
						pendingCutChars += text.length - MAX_LINE_CHARS;
						text = text.slice(0, MAX_LINE_CHARS);
					}
					pending.push({ id: nextLineId++, kind: e.type, text });
					pendingBytes += text.length + 1;
				}
				timer ??= setTimeout(flush, flushMs);
				return;
			}
			if (timer) clearTimeout(timer);
			flush();
			const r = get(runs)[key];
			if (!r || r.runId !== runId) return;
			if (e.type === 'end') {
				const { type: _t, seq: _s, ...info } = e;
				streams.delete(key);
				unfollow(runId);
				update(key, (x) => ({ ...x, phase: 'ended', end: info, stopping: false }));
				return;
			}
			if (e.type !== 'error') return;
			streams.delete(key);
			const code = e.error instanceof RunError ? e.error.code : '';
			if (REFUSALS.has(code)) {
				// HOPS won't send it to this page for now: the pop-up says so, and the list asks again after a wait.
				const prev = refused.get(runId);
				const delay = prev ? Math.min(prev.delay * 2, retry.max) : retry.first;
				refused.set(runId, { delay, until: deps.now() + delay });
				const err = shownFor(e.error, r, deps.signedIn(), 'follow');
				update(key, (x) => ({ ...x, phase: 'lost', error: err, stopping: false, refused: true }));
				return;
			}
			if (code === 'sign-in-needed' && deps.signedIn()) deps.sessionExpired?.();
			const err =
				code === 'run-unknown'
					? gone(r, (e.error as RunError).bootId)
					: code === 'sign-in-needed' && !deps.signedIn()
						? NOT_SHOWN
						: shownFor(e.error, r, deps.signedIn(), 'follow');
			lose(r, err);
		});
		streams.set(key, () => {
			closed = true;
			clearTimeout(timer);
			stop();
		});
	}

	/** A start that didn't happen: in the pop-up (output on) or as a toast; always shown. */
	function failStart(info: ScriptTileInfo, e: unknown) {
		const err = shownFor(e, info, deps.signedIn(), 'start');
		const expired = e instanceof RunError && e.code === 'sign-in-needed' && deps.signedIn();
		// Named only as the refusal names it: a computer this HOPS doesn't know (removed, say) is never
		// shown under an old name the page remembered.
		const computer = e instanceof RunError ? e.computer : undefined;
		if (computer && info.computer) rememberComputerNames([{ id: info.computer, name: computer }]);
		runs.update((all) => ({ ...all, [info.key]: { ...blankRun(info, deps.now()), phase: 'failed-to-start', error: err, computer } }));
		// The page thought it was signed in: the app's session-expired flow says so (and its toast is the one).
		if (expired) deps.sessionExpired?.();
		if (info.showOutput) showPopup(info.key);
		else if (!expired) deps.toast.error(err.message.includes(`"${info.name}"`) ? both(err) : `"${info.name}" didn't run: ${both(err)}`, 10000);
	}

	/** When HOPS said a run already existed (another browser): its real start time, from HOPS. */
	async function startTimeOf(info: ScriptTileInfo, runId: string): Promise<number | undefined> {
		try {
			const ri = (await deps.activeRuns(info.dashboardId)).find((x) => x.runId === runId);
			const t = ri ? Date.parse(ri.startedAt) : NaN;
			return Number.isFinite(t) ? t : undefined;
		} catch {
			return undefined; // the timer then counts from the click; the run itself is followed as usual
		}
	}

	async function run(info: ScriptTileInfo): Promise<void> {
		tiles.set(info.key, info);
		const current = get(runs)[info.key];
		if (busy.has(info.key) || isActive(current)) {
			// Starting or running: show it again (never a silent no-op). While the confirm question is open
			// there is no run yet, and the question itself is on screen.
			if (current && isActive(current)) showPopup(info.key);
			return;
		}
		busy.add(info.key);
		// The page signed out while this click waited (on HOPS or the question): a signed-in-only tile's
		// run is then nothing to this page — no pop-up, toast or stream, even if HOPS started it.
		const wasSignedIn = deps.signedIn();
		const signedOutMeanwhile = () => info.signedInOnly && wasSignedIn && !deps.signedIn();
		const quietly = (runId?: string) => {
			if (runId) seen.add(runId);
			drop([info.key], false);
		};
		let computerName: string | undefined;
		try {
			if (info.whenClicked === 'confirm') {
				// The question names the computer, so HOPS is asked which one first; a tile that can't run
				// now (offline, not set up, sign in needed) says so instead of asking.
				try {
					const checked = await deps.checkTile(info.tileId, info.dashboardId);
					computerName = checked.computerName;
					rememberComputerNames([{ id: checked.computer, name: checked.computerName }]);
				} catch (e) {
					if (signedOutMeanwhile()) return quietly();
					stopStream(info.key);
					failStart(info, e);
					return;
				}
				if (signedOutMeanwhile()) return quietly();
				const ok = await deps.confirm({
					title: 'Run this script?',
					message: `Run "${info.name}" on ${computerName}?`,
					confirmText: 'Run',
					cancelText: 'Cancel',
					confirmStyle: 'primary'
				});
				if (!ok) return;
				if (signedOutMeanwhile()) return quietly();
			}
			stopStream(info.key);
			runs.update((all) => ({ ...all, [info.key]: { ...blankRun(info, deps.now()), ...(computerName ? { computer: computerName } : {}) } }));
			// Shown at once, before HOPS answers.
			if (info.showOutput) showPopup(info.key);
			let started: { runId: string; existing: boolean; bootId?: string };
			try {
				started = await deps.startRun(info.tileId, info.dashboardId);
			} catch (e) {
				if (signedOutMeanwhile()) return quietly();
				failStart(info, e);
				return;
			}
			if (signedOutMeanwhile()) return quietly(started.runId);
			const startedAt = started.existing ? await startTimeOf(info, started.runId) : undefined;
			if (signedOutMeanwhile()) return quietly(started.runId);
			update(info.key, (r) => ({
				...r,
				runId: started.runId,
				phase: 'running',
				bootId: started.bootId ?? deps.bootId?.(),
				...(startedAt !== undefined ? { startedAt } : {})
			}));
			if (!info.showOutput) deps.toast.info(`"${info.name}" is running…`);
			follow(started.runId);
			if (popupOpenFor(info.key)) watch(info.key, started.runId);
		} finally {
			busy.delete(info.key);
		}
	}

	async function list(dashboardId: string): Promise<void> {
		const initial = !listed.has(dashboardId);
		const askedSignedIn = deps.signedIn();
		const before = get(runs);
		let found: RunInfo[];
		try {
			found = await deps.activeRuns(dashboardId);
		} catch (e) {
			// Said: once per browser tab session as a toast, and quietly on each remote script tile until
			// an answer comes. Never a silent "nothing is running".
			const shown = shownFor(e, { name: '' }, deps.signedIn(), 'follow');
			reattachProblem.set(shown);
			if (firstWarning()) {
				deps.toast.warning(`HOPS couldn't say which remote scripts are running on this dashboard. ${both(shown)}`, 10000);
			}
			return;
		}
		const d = dashboards.get(dashboardId);
		if (d) d.unanswered = 0;
		const signedIn = deps.signedIn();
		// Signed out while HOPS was asked: the answer is the admin's, so it isn't used. The next look asks as a visitor.
		if (askedSignedIn && !signedIn) return;
		listed.add(dashboardId);
		reattachProblem.set(null);
		const followed = following();
		const answerBoot = deps.bootId?.();
		const listedIds = new Set(found.map((ri) => ri.runId));
		// A run this page follows by this list, or lost touch with (the stream gave up, e.g. through a long HOPS
		// restart, or HOPS refused it), that HOPS no longer lists: it vanished. Worded by the boot id, so a
		// restart reads as one. A signed-in-only tile's run missing while the page believes it is signed in may only mean the
		// session ended: HOPS is asked first (an ended session goes through the session-expired flow and
		// its runs go quietly; no answer: judged at the next look).
		let session: 'signed-in' | 'signed-out' | 'unknown' | undefined;
		for (const r of Object.values(get(runs))) {
			if (!r.key.startsWith(`${dashboardId}/`) || !r.runId || listedIds.has(r.runId)) continue;
			if (r.phase === 'lost' ? r.error?.vanished : !byList(r)) continue;
			if (before[r.key]?.runId !== r.runId) continue; // started after HOPS was asked: this list can't hold it
			if (tiles.get(r.key)?.signedInOnly !== false && signedIn) {
				session ??= deps.checkSession ? await deps.checkSession() : 'signed-in';
				if (session === 'unknown') continue;
				if (session === 'signed-out') {
					deps.sessionExpired?.();
					drop([r.key], false);
					continue;
				}
			}
			const ranAgain = found.some((ri) => `${dashboardId}/${ri.tileId}` === r.key);
			lose(r, gone(r, answerBoot, ranAgain));
		}
		for (const ri of found) {
			const key = `${dashboardId}/${ri.tileId}`;
			const t = tiles.get(key);
			// HOPS lists no signed-in-only run to a signed-out page; this page never shows one either.
			if (t?.signedInOnly && !signedIn) continue;
			const name = t?.name ?? ri.action;
			const local = get(runs)[key];
			rememberComputerNames([{ id: ri.computer, name: ri.computerName }]);
			// A run this page has (running or just ended): HOPS's list names its computer, for the pop-up.
			if (local && local.runId === ri.runId && ri.computerName && local.computer !== ri.computerName) update(key, (x) => ({ ...x, computer: ri.computerName }));
			if (ri.state === 'running') {
				lastListed.set(ri.runId, deps.now());
				if (isActive(local) || busy.has(key)) continue;
				// Its end overtook this list: HOPS wrote it while the run was still going.
				if (local?.runId === ri.runId && local.phase === 'ended') continue;
				// A refused stream is asked again only after its wait; with its pop-up closed, none is needed.
				const open = popupOpenFor(key);
				if (!open) refused.delete(ri.runId);
				const wait = refused.get(ri.runId);
				if (local?.runId === ri.runId && wait && wait.until > deps.now()) continue;
				const started = Date.parse(ri.startedAt);
				runs.update((all) => ({
					...all,
					[key]: {
						...blankRun(
							{ key, name, action: ri.action, showOutput: t?.showOutput ?? true, stopAfterMinutes: t?.stopAfterMinutes },
							Number.isFinite(started) ? started : deps.now()
						),
						runId: ri.runId,
						phase: 'running',
						bootId: ri.bootId ?? answerBoot,
						...(ri.computerName ? { computer: ri.computerName } : {}),
						...(wait ? { refused: true } : {})
					}
				}));
				follow(ri.runId);
				if (open) watch(key, ri.runId);
			} else if (ri.end && local?.runId === ri.runId && (local.phase === 'lost' || byList(local))) {
				// Followed by this list, or its stream was refused or lost, and HOPS has its end: said now, once.
				refused.delete(ri.runId);
				unfollow(ri.runId);
				const end = ri.end;
				update(key, (x) => ({ ...x, phase: 'ended', end, error: undefined, stopping: false, refused: false, outputMissed: x.phase === 'lost', ...(popupOpenFor(key) ? {} : noOutput) }));
				if (!popupOpenFor(key)) endToast({ name, action: ri.action, stopAfterMinutes: t?.stopAfterMinutes }, end);
			} else if (ri.end && !seen.has(ri.runId)) {
				seen.add(ri.runId);
				const say = { name, action: ri.action, stopAfterMinutes: t?.stopAfterMinutes };
				if (initial) {
					// It ended while this page was reloading: said once, if this tab was following it.
					if (followed.has(ri.runId)) {
						unfollow(ri.runId);
						endToast(say, ri.end);
					}
				} else if (t) {
					// Started and ended elsewhere between two looks: its end shows in every page showing the tile.
					endToast(say, ri.end);
				}
			}
		}
	}

	/** Let runs go without a word: their streams close, their output and markers go (and their pop-up). */
	function drop(keys: string[], forgetSeen: boolean) {
		const gone = new Set(keys);
		if (gone.size === 0) return;
		const all = get(runs);
		for (const key of gone) {
			stopStream(key);
			const id = all[key]?.runId;
			if (id) {
				refused.delete(id);
				if (forgetSeen) seen.delete(id);
				else {
					seen.add(id);
					unfollow(id);
				}
			}
		}
		if (get(popup) && gone.has(get(popup)!.key)) popup.set(null);
		runs.update((cur) => Object.fromEntries(Object.entries(cur).filter(([k]) => !gone.has(k))));
	}

	function closePopup() {
		const p = get(popup);
		showPopup(null);
		// A run whose end (or failure) has been seen: its output goes; only the end is kept.
		if (p) {
			const r = get(runs)[p.key];
			if (r && (r.phase === 'ended' || r.phase === 'failed-to-start')) update(p.key, (x) => ({ ...x, ...noOutput }));
		}
	}

	function refresh(dashboardId: string): Promise<void> {
		const going = asking.get(dashboardId);
		if (going) return going;
		const p = list(dashboardId).finally(() => asking.delete(dashboardId));
		asking.set(dashboardId, p);
		return p;
	}

	return {
		runs: { subscribe: runs.subscribe },
		popup: { subscribe: popup.subscribe },
		reattachProblem: { subscribe: reattachProblem.subscribe },
		run,
		register(info) {
			tiles.set(info.key, info);
			// A run found from the list takes the tile's own name and settings.
			update(info.key, (r) =>
				r.name === info.name && r.showOutput === info.showOutput && r.stopAfterMinutes === info.stopAfterMinutes
					? r
					: {
							...r,
							name: info.name,
							showOutput: info.showOutput,
							stopAfterMinutes: info.stopAfterMinutes,
							...(info.showOutput ? {} : noOutput)
						}
			);
		},
		watchDashboard(dashboardId) {
			let d = dashboards.get(dashboardId);
			if (!d) {
				d = { refs: 0, unanswered: 0 };
				dashboards.set(dashboardId, d);
			}
			const held = d;
			d.refs++;
			if (d.closing) {
				// Let go and taken again at once (a tile redrawn): the same looks carry on.
				clearTimeout(d.closing);
				d.closing = undefined;
			} else if (d.refs === 1) {
				void refresh(dashboardId);
				d.timer = setInterval(() => {
					const going = byListOn(dashboardId);
					// A hidden page asks only while a run goes on: HOPS keeps its end 10 minutes.
					if (deps.visible && !deps.visible() && going.length === 0) return;
					if (++held.unanswered > LOOKS_UNTIL_LOST) {
						const error = new RunError('stream-lost', { reason: get(reattachProblem)?.message });
						for (const r of going) lose(r, shownFor(error, r, deps.signedIn(), 'follow'));
					}
					void refresh(dashboardId);
				}, pollMs);
			}
			let gone = false;
			return () => {
				if (gone) return;
				gone = true;
				const now = dashboards.get(dashboardId);
				if (!now) return;
				now.refs--;
				if (now.refs > 0 || now.closing) return;
				now.closing = setTimeout(() => {
					now.closing = undefined;
					if (now.refs > 0) return;
					if (now.timer) clearInterval(now.timer);
					dashboards.delete(dashboardId);
					// Left the dashboard: its runs' streams close and their output goes, and this page stops
					// following them. Coming back is a first look again: a run still running is found and followed
					// again; one that ended meanwhile (or had already ended and been said) is never toasted, since
					// only a run that ends while the page watches it is said.
					listed.delete(dashboardId);
					drop(Object.keys(get(runs)).filter((k) => k.startsWith(`${dashboardId}/`)), false);
				}, 0);
			};
		},
		refresh,
		signedOut() {
			// Global Constraint: signed-out viewers see nothing of an "Only when signed in" tile's run. A tile this
			// page hasn't drawn (it is on another tab) may be one, so its run goes too: the next look brings it back
			// if a visitor may see it.
			const all = get(runs);
			drop(Object.keys(all).filter((k) => tiles.get(k)?.signedInOnly !== false), false);
		},
		async stop(key) {
			const r = get(runs)[key];
			if (!r?.runId || !isActive(r)) return;
			update(key, (x) => ({ ...x, stopping: true, stopError: undefined }));
			try {
				await deps.stopRun(r.runId);
			} catch (e) {
				if (e instanceof RunError && e.code === 'sign-in-needed' && deps.signedIn()) deps.sessionExpired?.();
				update(key, (x) => ({ ...x, stopping: false, stopError: shownFor(e, x, deps.signedIn(), 'stop') }));
			}
		},
		canRunAgain(key) {
			return tiles.has(key);
		},
		runAgain(key) {
			const info = tiles.get(key);
			if (!info) return;
			closePopup();
			void run(info);
		},
		closePopup,
	};
}

// ---- the page's own runs ------------------------------------------------------------------

let pageRuns: Runs | undefined;

/** The page's runs (one per browser tab), bound to HOPS's run API, toasts and confirm. */
export function scriptRuns(): Runs {
	if (!pageRuns) {
		const api = runApi();
		pageRuns = createRuns({
			checkTile: (t, d) => api.checkTile(t, d),
			bootId: () => api.bootId(),
			checkSession: async () => {
				const a = await checkAuth();
				return a.unknown || a.failure ? 'unknown' : a.authenticated ? 'signed-in' : 'signed-out';
			},
			sessionExpired: () => noteSessionExpired(),
			startRun: (t, d) => api.startRun(t, d),
			streamRun: (id, on) => api.streamRun(id, on),
			stopRun: (id) => api.stopRun(id),
			activeRuns: (d) => api.activeRuns(d),
			confirm,
			toast,
			now: () => hopsNow(), // HOPS's clock: a run's start is HOPS's moment (tenet 13)
			signedIn: () => get(isAuthenticated),
			visible: () => typeof document === 'undefined' || document.visibilityState !== 'hidden',
			storage: () => (typeof sessionStorage === 'undefined' ? undefined : sessionStorage)
		});
		watchSignIn(pageRuns);
	}
	return pageRuns;
}

let watchingSignIn = false;
/** The page signing out takes every signed-in-only run off it at once (subscribed once, with the page's runs). */
function watchSignIn(runs: Runs) {
	if (watchingSignIn) return;
	watchingSignIn = true;
	let was = get(isAuthenticated);
	isAuthenticated.subscribe((now) => {
		if (was && !now) runs.signedOut();
		was = now;
	});
}

/** A click on a remote script tile (view mode): confirm if asked, run, and show what it prints. */
export function runSshScript(entry: TileItem, dashboardId: string): Promise<void> {
	return scriptRuns().run(tileInfo(entry, dashboardId));
}
