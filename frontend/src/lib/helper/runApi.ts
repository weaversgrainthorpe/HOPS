// Remote script tiles talk to HOPS only (backend/internal/api/script_runs.go); HOPS asks the HOPS
// helper on the tile's computer. A run is asked for by tile, never by action:
//
//   GET  /api/runs/tile?dashboardId=&tileId=  → {computer, computerName}, or the refusal a start would get
//   POST /api/runs {dashboardId, tileId}      → {runId, existing}
//   GET  /api/runs?dashboardId=               → RunInfo[] (what this caller may see)
//   GET  /api/runs/computers?dashboardId=     → {tiles: {tileId: {state, computerName?}}} (the tiles' dots)
//   GET  /api/runs/{id}/events                server-sent events: out | err | trimmed | end
//   POST /api/runs/{id}/stop {}
//
// POSTs are JSON and carry the CSRF token when signed in. Refusals are {error, message[, computer]}.
// A 401 here is the tile's own "sign in" answer, never the session-expired path of fetchAPI: these
// calls use fetch directly.

import { SSEParser, type SSEMessage } from './sse';
import { withCSRFHeader } from '#lib/utils/api.ts';
import { REFUSED_AS_INVALID } from '#lib/utils/answerText.ts';
import { HOPS_UNREACHABLE, UNREACHABLE_SHORT } from '#lib/utils/errors.ts';
import { formatDuration } from '#lib/utils/dateTime.ts';
import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';


/**
 * An answer this page couldn't read (a broken event, an unknown shape): the user sees only the
 * plain 'http' message ("HOPS gave an answer this page didn't understand…"); the technical reason
 * goes to the console.
 */
function protocolError(reason: string): RunError {
	console.warn('HOPS helper run:', reason);
	return new RunError('http', {});
}

export const RUN_STATUSES = [
	'finished',
	'failed',
	'stopped',
	'timed-out',
	'could-not-start',
	'missing-action',
	/** HOPS-side: the helper restarted (or was removed) and the run's end wasn't seen. */
	'lost',
	/** HOPS-side: Stop got no answer, so whether the script stopped isn't known. */
	'no-answer',
	/** HOPS-side: the computer's link went away during the run and didn't come back. */
	'offline'
] as const;
export type RunStatus = (typeof RUN_STATUSES)[number];

export interface EndInfo {
	status: RunStatus;
	exitCode?: number;
	durationMs: number;
	reason?: string;
}

export interface RunInfo {
	runId: string;
	tileId: string;
	action: string;
	/** The helper id. */
	computer: string;
	computerName: string;
	startedAt: string;
	/** 'running', or the end status of a run that ended in the last 10 minutes. */
	state: 'running' | RunStatus;
	end?: EndInfo;
	/** Added here: the start of HOPS (X-HOPS-Boot-Id) that listed it. */
	bootId?: string;
}

/** The header naming this start of HOPS on every /api/runs answer. */
export const BOOT_HEADER = 'X-HOPS-Boot-Id';
const bootOf = (res: Response) => res.headers.get(BOOT_HEADER) || undefined;

export type RunEvent =
	| { type: 'out' | 'err'; seq: number; line: string }
	/** HOPS let earlier output go (it keeps about 1 MB per run): "… earlier output trimmed (N KB)". */
	| { type: 'trimmed'; seq: number; line: string }
	| ({ type: 'end'; seq: number } & EndInfo)
	/** The stream can't go on; no more events follow. */
	| { type: 'error'; error: RunError };

/** Codes HOPS answers with, plus the page's own. */
export type RunErrorCode =
	| 'computer-offline'
	| 'helper-uninstalled'
	| 'computer-unknown'
	| 'helper-outdated'
	| 'sign-in-needed'
	| 'busy-output'
	| 'too-many-viewers'
	| 'too-many-streams'
	| 'rate-limited'
	| 'run-unknown'
	| 'tile-unknown'
	| 'not-a-script-tile'
	| 'config-unreadable'
	| 'json-only'
	| 'bad-request'
	| 'server-error'
	/** The dashboard asked about isn't on HOPS any more (the tiles' dots). */
	| 'dashboard-unknown'
	/** HOPS couldn't read its database to check the sign-in (503): its own sentence, never "unreachable". */
	| 'sign-in-unreadable'
	/** 403: the CSRF check (a signed-in page whose token is out of date). */
	| 'csrf'
	/** HOPS couldn't be reached at all (network, HOPS restarting). */
	| 'unreachable'
	/** An answer this page didn't understand. */
	| 'http'
	/** The output stream kept dropping and couldn't be picked up again. */
	| 'stream-lost'
	/** The page failed while showing the output (a page fault, not the run's). */
	| 'display-failed';

const SERVER_CODES = new Set<string>([
	'computer-offline',
	'helper-uninstalled',
	'computer-unknown',
	'helper-outdated',
	'sign-in-needed',
	'busy-output',
	'too-many-viewers',
	'too-many-streams',
	'rate-limited',
	'run-unknown',
	'tile-unknown',
	'not-a-script-tile',
	'config-unreadable',
	'json-only',
	'bad-request',
	'server-error',
	'dashboard-unknown',
	'sign-in-unreadable'
]);

/**
 * What someone who isn't signed in reads when the tile's computer has to be set up first: they can't do that, so it
 * says who can (Task 6.1, R5-8). `what` is the tile: its name in quotes, or "This tile".
 */
export const visitorCantRun = (what: string): string =>
	`${what} can't run: the computer it runs on isn't set up for it now. Tell whoever runs this HOPS.`;

/**
 * Each code's own words. Those that name the tile or its computer ('computer-offline',
 * 'sign-in-needed', a vanished run) are worded with the tile in runs.ts; these are the plain ones.
 */
export const RUN_ERROR_MESSAGES: Record<RunErrorCode, string> = {
	'computer-offline': "This tile's computer isn't connected to HOPS right now. Check it is switched on and the HOPS helper is running.",
	'helper-uninstalled':
		"The HOPS helper was uninstalled from this tile's computer, so its scripts can't run. To use this tile again, add the computer again (Settings › HOPS helpers › Add a computer), then choose it in the tile (in edit mode: the tile's Edit… › Computer).",
	'computer-unknown': "This tile's computer isn't set up on this HOPS.",
	'helper-outdated': "The HOPS helper on this tile's computer is too old for this HOPS. Update it (Settings › HOPS helpers).",
	'sign-in-needed': 'Sign in to run this.',
	'busy-output': 'HOPS is holding as much script output as it can (8 MB). Try again when a run ends.',
	'too-many-viewers': "Too many pages are following this run's output at once. Close some and try again.",
	'too-many-streams': 'Too many run outputs are open from here at once. Close some and try again.',
	'rate-limited': 'Too many runs started from here in the last minute. Wait a moment.',
	'run-unknown': "HOPS doesn't have this run any more: it ended over 10 minutes ago, or HOPS restarted.",
	'tile-unknown': "This tile isn't on that dashboard any more. Reload the page.",
	'not-a-script-tile': "This tile doesn't name a script to run. Edit the tile and choose one.",
	'config-unreadable': `HOPS can't read its dashboards right now, so it can't run this. Reload the page; ${IF_IT_KEEPS_HAPPENING}.`,
	'json-only': 'HOPS refused the request: this page sent it in a form HOPS doesn\'t take. Reload the page.',
	'bad-request': REFUSED_AS_INVALID,
	'server-error': `HOPS hit a problem running this. Try again; ${IF_IT_KEEPS_HAPPENING}.`,
	'dashboard-unknown': "This dashboard isn't on HOPS any more. Reload the page.",
	'sign-in-unreadable': "HOPS couldn't check your sign-in because it couldn't read its database, so nothing was run. Reload the page in a minute.",
	csrf: "HOPS refused this because the page's sign-in check is out of date. Reload the page and try again.",
	unreachable: HOPS_UNREACHABLE,
	http: `HOPS gave an answer this page didn't understand. Reload the page; ${IF_IT_KEEPS_HAPPENING}.`,
	'stream-lost': "HOPS stopped sending this run's output and couldn't be asked again. The script may still be running.",
	'display-failed': "This page couldn't show the run's output. The script carries on; reload the page to see it again."
};

export class RunError extends Error {
	readonly code: RunErrorCode;
	/** The computer's name, when HOPS named it. */
	readonly computer?: string;
	/** HOPS's own words, or the cause (shown under the message). */
	readonly reason?: string;
	readonly status?: number;
	/** The start of HOPS that answered (X-HOPS-Boot-Id), when it said. */
	readonly bootId?: string;

	constructor(code: RunErrorCode, opts: { computer?: string; reason?: string; status?: number; bootId?: string } = {}) {
		// A sign-in HOPS couldn't check: HOPS's own sentence is the message (it says what to do).
		const own = code === 'sign-in-unreadable' && opts.reason ? opts.reason : '';
		super(own || RUN_ERROR_MESSAGES[code]);
		this.name = 'RunError';
		this.code = code;
		if (opts.computer) this.computer = opts.computer;
		if (opts.reason && !own) this.reason = opts.reason;
		if (opts.status !== undefined) this.status = opts.status;
		if (opts.bootId) this.bootId = opts.bootId;
	}
}

// ---- shapes -------------------------------------------------------------------

function isRecord(v: unknown): v is Record<string, unknown> {
	return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function isEndInfo(v: unknown): v is EndInfo {
	return (
		isRecord(v) &&
		typeof v.status === 'string' &&
		(RUN_STATUSES as readonly string[]).includes(v.status) &&
		typeof v.durationMs === 'number' &&
		(v.exitCode === undefined || typeof v.exitCode === 'number') &&
		(v.reason === undefined || typeof v.reason === 'string')
	);
}

function isRunInfo(v: unknown): v is RunInfo {
	return (
		isRecord(v) &&
		typeof v.runId === 'string' &&
		v.runId !== '' &&
		typeof v.tileId === 'string' &&
		v.tileId !== '' &&
		typeof v.action === 'string' &&
		typeof v.computer === 'string' &&
		typeof v.computerName === 'string' &&
		typeof v.startedAt === 'string' &&
		(v.state === 'running' || (RUN_STATUSES as readonly string[]).includes(v.state as string)) &&
		(v.end === undefined || v.end === null || isEndInfo(v.end))
	);
}

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));
const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** The refusal in a non-2xx answer, each code its own RunError; anything else is 'http'. */
async function refusal(res: Response): Promise<RunError> {
	let body: unknown = null;
	try {
		body = await res.json();
	} catch {
		body = null;
	}
	const b = isRecord(body) ? body : {};
	const code = typeof b.error === 'string' ? b.error : '';
	const computer = typeof b.computer === 'string' ? b.computer : undefined;
	const message = typeof b.message === 'string' ? b.message : undefined;
	if (code === 'sign-in-unreadable') return new RunError('sign-in-unreadable', { status: res.status, reason: message, bootId: bootOf(res) });
	if (SERVER_CODES.has(code)) return new RunError(code as RunErrorCode, { computer, status: res.status, bootId: bootOf(res) });
	if (res.status === 403) return new RunError('csrf', { status: 403, reason: message });
	if (res.status === 502 || res.status === 503 || res.status === 504) {
		return new RunError('unreachable', { status: res.status, reason: `HOPS isn't answering properly (error ${res.status}). Try again in a moment.` });
	}
	return new RunError('http', { status: res.status, reason: message ?? `HOPS isn't answering properly (error ${res.status}). Try again in a moment.` });
}

// ---- the client -----------------------------------------------------------------

export interface RunApiDeps {
	fetch: typeof fetch;
	/** Adds the CSRF header for a POST (withCSRFHeader). */
	csrf(headers: Record<string, string>, method: string): Record<string, string>;
	/** A stream with no bytes (not even HOPS's 15 s ping) for this long is dropped and picked up again. Default 45 s. */
	streamIdleMs?: number;
	/** Waits before each stream reconnect (HOPS restarting takes a few seconds); after the last, stream-lost. */
	reconnectDelaysMs?: number[];
}

/** Whether a remote script tile's computer is connected now (GET /api/runs/computers), from its live link. */
export const COMPUTER_STATES = ['online', 'offline', 'unknown', 'outdated', 'uninstalled'] as const;
export type ComputerStateName = (typeof COMPUTER_STATES)[number];
export interface ComputerState {
	state: ComputerStateName;
	/** The computer id the stored tile names (an editor tells a changed, unsaved tile by it). */
	computer?: string;
	/** The computer's name; absent when the tile's computer isn't set up on this HOPS. */
	computerName?: string;
}

function isComputerState(v: unknown): v is ComputerState {
	return (
		isRecord(v) &&
		(COMPUTER_STATES as readonly unknown[]).includes(v.state) &&
		(v.computer === undefined || typeof v.computer === 'string') &&
		(v.computerName === undefined || typeof v.computerName === 'string')
	);
}

export interface RunApi {
	/** Each remote script tile on the dashboard this caller could run, by tile id: is its computer connected? */
	computerStates(dashboardId: string, signal?: AbortSignal): Promise<Record<string, ComputerState>>;
	checkTile(tileId: string, dashboardId: string): Promise<{ computer: string; computerName: string }>;
	startRun(tileId: string, dashboardId: string): Promise<{ runId: string; existing: boolean; bootId?: string }>;
	stopRun(runId: string): Promise<void>;
	activeRuns(dashboardId: string): Promise<RunInfo[]>;
	streamRun(runId: string, onEvent: (e: RunEvent) => void): () => void;
	/** The start of HOPS (X-HOPS-Boot-Id) last heard from on any run answer. */
	bootId(): string | undefined;
}

export function createRunApi(deps: RunApiDeps): RunApi {
	const streamIdle = deps.streamIdleMs ?? 45_000;
	const reconnectDelays = deps.reconnectDelaysMs ?? [500, 1000, 2000, 3000, 5000, 5000, 5000, 5000];
	let lastBoot: string | undefined;
	const heard = (res: Response) => {
		lastBoot = bootOf(res) ?? lastBoot;
	};

	async function call(method: 'GET' | 'POST', path: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
		const headers: Record<string, string> = method === 'POST' ? deps.csrf({ 'Content-Type': 'application/json' }, method) : {};
		let res: Response;
		try {
			res = await deps.fetch(`/api${path}`, {
				method,
				headers,
				credentials: 'same-origin',
				...(body !== undefined ? { body: JSON.stringify(body) } : {}),
				...(signal ? { signal } : {})
			});
		} catch (e) {
			console.warn(`No answer from HOPS (${path}):`, e); // the browser's own words: never shown
			throw new RunError('unreachable');
		}
		heard(res);
		if (!res.ok) throw await refusal(res);
		return res;
	}

	async function json<T>(res: Response, ok: (v: unknown) => v is T, what: string): Promise<T> {
		let v: unknown;
		try {
			v = await res.json();
		} catch (e) {
			throw protocolError(`${what} wasn't readable: ${errText(e)}`);
		}
		if (!ok(v)) throw protocolError(`${what} wasn't in a shape this page knows.`);
		return v;
	}

	return {
		async computerStates(dashboardId, signal) {
			const res = await call('GET', `/runs/computers?${new URLSearchParams({ dashboardId })}`, undefined, signal);
			const body = await json(
				res,
				(v): v is { tiles: Record<string, unknown> } => isRecord(v) && isRecord(v.tiles),
				"HOPS's answer about the tiles' computers"
			);
			// A state this page doesn't know is said, never shown as connected or dropped quietly.
			if (!Object.values(body.tiles).every(isComputerState)) {
				throw protocolError("A tile's computer state was in a shape this page doesn't know.");
			}
			return body.tiles as Record<string, ComputerState>;
		},
		async checkTile(tileId, dashboardId) {
			const q = new URLSearchParams({ dashboardId, tileId });
			const res = await call('GET', `/runs/tile?${q}`);
			return json(
				res,
				(v): v is { computer: string; computerName: string } =>
					isRecord(v) && typeof v.computer === 'string' && typeof v.computerName === 'string',
				"HOPS's answer about the tile's computer"
			);
		},
		async startRun(tileId, dashboardId) {
			const res = await call('POST', '/runs', { dashboardId, tileId });
			const started = await json(
				res,
				(v): v is { runId: string; existing: boolean } =>
					isRecord(v) && typeof v.runId === 'string' && v.runId !== '' && typeof v.existing === 'boolean',
				'The started run'
			);
			const bootId = bootOf(res);
			return { runId: started.runId, existing: started.existing, ...(bootId ? { bootId } : {}) };
		},
		async stopRun(runId) {
			await call('POST', `/runs/${encodeURIComponent(runId)}/stop`, {});
		},
		async activeRuns(dashboardId) {
			const res = await call('GET', `/runs?${new URLSearchParams({ dashboardId })}`);
			const list = await json(res, (v): v is unknown[] => Array.isArray(v), 'The list of runs');
			// A row in a shape this page doesn't know is said, never dropped quietly.
			if (!list.every(isRunInfo)) throw protocolError('A run in the list was in a shape this page doesn\'t know.');
			const bootId = bootOf(res);
			return (list as RunInfo[]).map((r) => ({ ...r, end: r.end ?? undefined, ...(bootId ? { bootId } : {}) }));
		},
		streamRun(runId, onEvent) {
			return follow(runId, onEvent);
		},
		bootId: () => lastBoot
	};

	/**
	 * Follows a run's output: what HOPS holds first, then live lines, then `end`.
	 * - A stream that ends, drops or goes quiet for streamIdleMs without `end` (HOPS restarting,
	 *   Wi-Fi) is picked up again with Last-Event-ID; lines at or before the last seq seen are dropped.
	 * - Reconnects back off through reconnectDelaysMs; the count resets whenever a line arrives.
	 *   When they run out, one `error` (stream-lost) is given.
	 * - A refusal (run-unknown when HOPS no longer has the run, sign-in-needed, …) ends it with an
	 *   `error` at once; an unreachable HOPS (or 502–504 from a proxy) is retried.
	 * - Once `end` is seen, the stream is over. If onEvent throws, one `error` (display-failed) says so.
	 * The returned function stops it; no events follow.
	 */
	function follow(runId: string, onEvent: (e: RunEvent) => void): () => void {
		let stopped = false;
		let attempt: AbortController | undefined;
		let lastSeq = 0;
		const stop = () => {
			stopped = true;
			attempt?.abort();
		};
		const deliver = (e: RunEvent) => {
			if (stopped) return;
			try {
				onEvent(e);
			} catch (err) {
				stop();
				if (e.type === 'error') {
					console.error('HOPS: showing a run stream error failed', err, e.error);
					return;
				}
				try {
					onEvent({ type: 'error', error: new RunError('display-failed', { reason: errText(err) }) });
				} catch (err2) {
					console.error('HOPS: showing run output failed', err, err2);
				}
			}
		};
		const fail = (error: RunError) => {
			deliver({ type: 'error', error });
			stop();
		};

		(async () => {
			let failures = 0;
			let lastProblem = '';
			while (!stopped) {
				let progressed = false;
				let res: Response | undefined;
				const ac = new AbortController();
				attempt = ac;
				let idle = false;
				// The idle limit also covers the wait for the headers.
				const headerTimer = setTimeout(() => {
					idle = true;
					ac.abort();
				}, streamIdle);
				try {
					const headers: Record<string, string> = { Accept: 'text/event-stream' };
					if (lastSeq > 0) headers['Last-Event-ID'] = String(lastSeq);
					res = await deps.fetch(`/api/runs/${encodeURIComponent(runId)}/events`, {
						method: 'GET',
						headers,
						credentials: 'same-origin',
						cache: 'no-store',
						signal: ac.signal
					});
				} catch (e) {
					if (stopped) return;
					if (!idle) console.warn("No answer from HOPS (a run's output):", e);
					lastProblem = idle
						? `HOPS took the output stream but didn't answer for ${formatDuration(streamIdle)}.`
						: `${UNREACHABLE_SHORT}.`;
					res = undefined;
				} finally {
					clearTimeout(headerTimer);
				}
				if (res) heard(res);
				if (res && !res.ok) {
					const err = await refusal(res);
					if (err.code !== 'unreachable') return fail(err);
					lastProblem = err.reason ?? err.message;
					res = undefined;
				}
				if (res) {
					try {
						const over = await readEvents(
							res,
							(ev) => {
								if (ev.type === 'error') {
									fail(ev.error);
									return true;
								}
								if (ev.type === 'end') {
									lastSeq = Math.max(lastSeq, ev.seq);
									deliver(ev);
									stop();
									return true;
								}
								if (ev.type === 'trimmed') {
									lastSeq = Math.max(lastSeq, ev.seq);
									deliver(ev);
									return stopped;
								}
								if (ev.seq <= lastSeq) return false; // already given
								lastSeq = ev.seq;
								progressed = true;
								deliver(ev);
								return stopped;
							},
							streamIdle,
							() => {
								idle = true;
								ac.abort();
							}
						);
						if (over || stopped) return;
						lastProblem = idle
							? `The output stream went quiet for ${formatDuration(streamIdle)}.`
							: 'The output stream ended before the run did.';
					} catch (e) {
						if (stopped) return;
						lastProblem = idle
							? `The output stream went quiet for ${formatDuration(streamIdle)}.`
							: 'The output stream dropped.';
					}
				}
				if (progressed) failures = 0;
				if (failures >= reconnectDelays.length) return fail(new RunError('stream-lost', { reason: lastProblem }));
				await sleep(reconnectDelays[failures++]);
			}
		})();

		return stop;
	}
}

/**
 * Reads a run stream, handing each event to `on`; `on` returns true when the stream is over.
 * Resolves true when it was, false when the body ran out first. If no bytes arrive for idleMs,
 * onIdle is called (which aborts the fetch) and the read is ended.
 */
export async function readEvents(
	res: Response,
	on: (e: RunEvent) => boolean,
	idleMs: number,
	onIdle: () => void,
	onCancelFailed: (e: unknown) => void = (e) => console.error('HOPS: closing a finished run stream failed', e)
): Promise<boolean> {
	if (!res.body) return false;
	const reader = res.body.getReader();
	const decoder = new TextDecoder();
	const parser = new SSEParser();
	let timer: ReturnType<typeof setTimeout> | undefined;
	const arm = () => {
		if (timer !== undefined) clearTimeout(timer);
		timer = setTimeout(() => {
			onIdle();
			// Also end the read itself: an aborted fetch doesn't always end a body already being read.
			reader.cancel().catch(() => {}); // nsf: allow This ends a read that is already over, and onIdle says what happened.
		}, idleMs);
	};
	let over: boolean;
	try {
		arm();
		over = await readUntilOver();
	} catch (e) {
		if (timer !== undefined) clearTimeout(timer);
		// The read's own failure is what the caller shows ("The output stream dropped (…)"). A cancel
		// failing as well is kept with it, as its cause, never dropped.
		const cancelFailure = await reader.cancel().then(
			() => undefined,
			(c: unknown) => c
		);
		if (cancelFailure !== undefined && e instanceof Error && e.cause === undefined) {
			(e as Error & { cause?: unknown }).cause = cancelFailure;
		}
		throw e;
	}
	if (timer !== undefined) clearTimeout(timer);
	try {
		await reader.cancel();
	} catch (c) {
		// A run that has already said it is over stays over: the cancel's failure is reported on its own.
		if (over) {
			onCancelFailed(c);
			return over;
		}
		// Otherwise the stream broke before the run ended: the caller's failure path shows it ("The output
		// stream dropped (…)") and reconnects.
		throw c;
	}
	return over;

	async function readUntilOver(): Promise<boolean> {
		for (;;) {
			const { done, value } = await reader.read();
			if (done) return false;
			arm();
			for (const m of parser.push(decoder.decode(value, { stream: true }))) {
				const ev = toRunEvent(m);
				if (ev && on(ev)) return true;
			}
		}
	}
}

function toRunEvent(m: SSEMessage): RunEvent | null {
	if (m.event !== 'out' && m.event !== 'err' && m.event !== 'end' && m.event !== 'trimmed') return null; // future kinds
	const seq = Number(m.id);
	let data: unknown;
	try {
		data = JSON.parse(m.data);
	} catch (e) {
		return { type: 'error', error: protocolError(`A ${m.event} event wasn't valid JSON: ${errText(e)}`) };
	}
	if (m.id === '' || !Number.isFinite(seq)) {
		return { type: 'error', error: protocolError(`A ${m.event} event had no sequence number.`) };
	}
	if (m.event === 'end') {
		if (!isEndInfo(data)) {
			return { type: 'error', error: protocolError(`The run's end wasn't one this page knows: ${m.data.slice(0, 200)}`) };
		}
		return { type: 'end', seq, ...data };
	}
	if (!isRecord(data) || typeof data.line !== 'string') {
		return { type: 'error', error: protocolError(`A ${m.event} event had no line.`) };
	}
	return { type: m.event, seq, line: data.line };
}

// ---- the page's own client ----------------------------------------------------------

let pageApi: RunApi | undefined;

/** The page's run API, bound to fetch and the CSRF header. */
export function runApi(): RunApi {
	pageApi ??= createRunApi({
		fetch: (input, init) => globalThis.fetch(input, init),
		csrf: (h, m) => withCSRFHeader(h, m)
	});
	return pageApi;
}
