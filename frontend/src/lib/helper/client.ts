// The browser client HOPS pages use to find and talk to the HOPS helper, a
// small program on this computer listening on 127.0.0.1 (ports 47821, 47822,
// 47823, tried in that order). The helper's API is in helper/internal/api.
//
// What a page gets:
//   - findHelper() says where this browser stands (HelperState), with a
//     `detail` line wherever there is something more to say;
//   - every other call either succeeds or throws a HelperError whose code has
//     its own message (errors.ts). Nothing fails quietly: a blocked browser, a
//     lost helper, a dropped connection and blocked site storage each read
//     differently from "not connected".
//
// The token the helper gave this browser is kept per HOPS address in
// localStorage (store.ts) and sent as X-HOPS-Helper-Token, on hello too: the
// helper only tells a connected browser its account name.
//
// Run output is server-sent events, but read with fetch() (EventSource can't
// send the token header). The client sends Last-Event-ID itself, so a stream
// that ends without an `end` event is picked up again with no repeats or gaps.
import { HelperError, type HelperApiErrorCode, type HelperState } from './errors';
import { createTokenStore, type TokenStore } from './store';

export { HelperError, HELPER_ERROR_MESSAGES } from './errors';
export type { HelperErrorCode, HelperState, HelperApiErrorCode } from './errors';

export const HELPER_PORTS = [47821, 47822, 47823] as const;
export const TOKEN_HEADER = 'X-HOPS-Helper-Token';

// ---- wire shapes (helper/internal/api, runner, actions) ----------------------

export interface Hello {
	app: 'hops-helper';
	version: string;
	os: string;
	arch: string;
	connected: boolean;
	/** Only sent to a connected browser. */
	account?: string;
	/** The helper's settings file was damaged and reset; only to a connected browser. */
	problem?: string;
}

export interface Action {
	name: string;
	file: string;
}

export interface IgnoredFile {
	file: string;
	reason: string;
}

export interface Listing {
	folder: string;
	actions: Action[];
	ignored: IgnoredFile[];
	/** Set when the HOPS actions folder itself can't be read. */
	folderError?: string;
}

export type RunStatus = 'finished' | 'failed' | 'stopped' | 'timed-out' | 'could-not-start' | 'missing-action';

export interface EndInfo {
	status: RunStatus;
	exitCode?: number;
	durationMs: number;
	reason?: string;
}

export interface RunInfo {
	runId: string;
	tileKey: string;
	action: string;
	startedAt: string;
	/** 'running', or the end status of a run that ended in the last 10 minutes. */
	state: 'running' | RunStatus;
	end?: EndInfo;
}

export type RunEvent =
	| { type: 'out' | 'err'; seq: number; line: string }
	| ({ type: 'end'; seq: number } & EndInfo)
	/** The stream can't go on; no more events follow. */
	| { type: 'error'; error: HelperError };

export interface FindResult {
	state: HelperState;
	port?: number;
	hello?: Hello;
	detail?: string;
}

// ---- dependencies (real browser ones by default; fakes in tests) -------------

export interface HelperClientDeps {
	fetch: typeof fetch;
	/** This HOPS page's origin, e.g. https://hops.example. */
	origin: string;
	storage: () => Storage | undefined;
	userAgent: string;
	/** navigator.userAgentData.platform where the browser has it. */
	uaPlatform?: string;
	/** navigator.userAgentData.mobile where the browser has it. */
	uaMobile?: boolean;
	/** navigator.maxTouchPoints (0 when unknown). */
	maxTouchPoints?: number;
	/** navigator.permissions.query(name).state; rejects for unknown names. */
	queryPermission?: (name: string) => Promise<PermissionState>;
	/** Calls onBlocked with the blocked URL of each CSP violation; returns a stop function. */
	watchViolations?: (onBlocked: (blockedURI: string) => void) => () => void;
	/** How long one port may take to answer hello (default 20 s; see probe()). */
	probeTimeoutMs?: number;
	/** How long an ordinary request may take (default 30 s). */
	requestTimeoutMs?: number;
	/** How long a request that waits on a person may take (default 3 minutes). */
	askTimeoutMs?: number;
	/** Waits before each stream reconnect; one more failure after the last gives stream-lost. */
	reconnectDelaysMs?: number[];
}

export interface HelperClient {
	findHelper(): Promise<FindResult>;
	connect(): Promise<void>;
	disconnect(): Promise<void>;
	listActions(): Promise<Listing>;
	chooseFolder(): Promise<{ folder: string }>;
	openFolder(): Promise<void>;
	startRun(action: string, tileKey: string, stopAfterSeconds?: number): Promise<{ runId: string; existing: boolean }>;
	streamRun(runId: string, onEvent: (e: RunEvent) => void): () => void;
	stopRun(runId: string): Promise<void>;
	activeRuns(): Promise<RunInfo[]>;
}

// Error names the helper sends that map straight onto a HelperError code. The
// helper's own "not-found" / "method-not-allowed" (an unknown route: a helper
// too old or too new for this HOPS) are deliberately absent: they become
// 'http', never the 'not-found' state, which means "no helper answered".
const API_CODES: ReadonlySet<string> = new Set<HelperApiErrorCode>([
	'denied',
	'not-connected',
	'origin-not-allowed',
	'cancelled',
	'busy',
	'own-folder',
	'could-not-ask',
	'could-not-save',
	'could-not-list',
	'no-folder',
	'could-not-open',
	'bad-request',
	'no-such-run',
	'internal',
	'bad-host',
	'bad-origin'
]);

// The permission names Chrome's Local Network Access has used for loopback.
// Browsers without them reject the query, which is fine: no signal.
const LNA_PERMISSIONS = ['local-network-access', 'loopback-network', 'local-network'];

const LOOPBACK_URL = /^https?:\/\/(127\.0\.0\.1|localhost)(:|\/|$)/i;
const PNA_SIGNATURE = /private network|local network|loopback network|address space|unknown address space/i;
const MIXED_SIGNATURE = /mixed content|insecure (resource|content|request)/i;

type Probe =
	| { kind: 'helper'; hello: Hello }
	| { kind: 'other'; what: string }
	| { kind: 'unreachable'; message: string };

class Timeout extends Error {}

function isRecord(v: unknown): v is Record<string, unknown> {
	return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function isHello(v: unknown): v is Hello {
	return isRecord(v) && v.app === 'hops-helper' && typeof v.connected === 'boolean';
}

function errText(e: unknown): string {
	return e instanceof Error ? e.message : String(e);
}

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

export function createHelperClient(deps: HelperClientDeps): HelperClient {
	const tokens: TokenStore = createTokenStore(deps.origin, deps.storage);
	const probeTimeout = deps.probeTimeoutMs ?? 20_000;
	const requestTimeout = deps.requestTimeoutMs ?? 30_000;
	const askTimeout = deps.askTimeoutMs ?? 180_000;
	const reconnectDelays = deps.reconnectDelaysMs ?? [500, 1000, 2000, 4000, 5000];
	const httpsPage = deps.origin.toLowerCase().startsWith('https:');

	/** The port the helper last answered on; cleared when it stops answering. */
	let port: number | undefined;
	let finding: Promise<FindResult> | null = null;

	const url = (p: number, path: string) => `http://127.0.0.1:${p}${path}`;

	/** fetch with a time limit; a time-out rejects with Timeout. */
	async function timedFetch(u: string, init: RequestInit, ms: number, outer?: AbortSignal): Promise<Response> {
		const ac = new AbortController();
		let timedOut = false;
		const timer = setTimeout(() => {
			timedOut = true;
			ac.abort();
		}, ms);
		const onOuter = () => ac.abort();
		outer?.addEventListener('abort', onOuter);
		try {
			return await deps.fetch(u, { ...init, signal: ac.signal });
		} catch (e) {
			if (timedOut) throw new Timeout(`no answer within ${Math.round(ms / 1000)} seconds`);
			throw e;
		} finally {
			clearTimeout(timer);
			outer?.removeEventListener('abort', onOuter);
		}
	}

	const base: RequestInit = { mode: 'cors', credentials: 'omit', cache: 'no-store' };

	/**
	 * Where there is no HOPS helper to look for, said before any probing:
	 *   - phones and tablets get unsupported-device. That includes iPads,
	 *     which in desktop mode send a Mac user agent: real Macs report
	 *     navigator.maxTouchPoints 0 (or 1), an iPad 5;
	 *   - macOS gets unsupported-os ("isn't available for macOS yet").
	 * userAgentData is used where the browser has it (Chromium); Safari and
	 * Firefox fall back to the user agent string.
	 */
	function platformState(): 'unsupported-os' | 'unsupported-device' | undefined {
		const ua = deps.userAgent;
		if (deps.uaMobile || deps.uaPlatform === 'Android' || deps.uaPlatform === 'iOS') return 'unsupported-device';
		if (deps.uaPlatform) return deps.uaPlatform === 'macOS' ? 'unsupported-os' : undefined;
		if (/iPhone|iPad|iPod|Android/.test(ua)) return 'unsupported-device';
		if (/Macintosh|Mac OS X/.test(ua)) return (deps.maxTouchPoints ?? 0) > 1 ? 'unsupported-device' : 'unsupported-os';
		return undefined;
	}

	/**
	 * Asks one port for hello. A failed CORS fetch is a bare TypeError, the
	 * same whether nothing is listening, a program that isn't the helper
	 * answered without CORS headers, or the browser refused. A second,
	 * no-cors fetch tells the middle case apart: it gets an (opaque) answer
	 * from any listening web server, but fails like the first when nothing is
	 * listening or the browser refuses loopback.
	 *
	 * The time limit is long on purpose: Chrome holds a loopback fetch while
	 * its Local Network Access permission prompt is open.
	 */
	async function probe(p: number, token: string | null): Promise<Probe> {
		let res: Response;
		try {
			res = await timedFetch(
				url(p, '/v1/hello'),
				{ ...base, method: 'GET', headers: token ? { [TOKEN_HEADER]: token } : {} },
				probeTimeout
			);
		} catch (e) {
			if (e instanceof Timeout) return { kind: 'other', what: `port ${p} took the connection but gave ${e.message}` };
			try {
				await timedFetch(url(p, '/v1/hello'), { mode: 'no-cors', credentials: 'omit', cache: 'no-store' }, probeTimeout);
				return { kind: 'other', what: `port ${p} answered, but not as the HOPS helper does` };
			} catch {
				return { kind: 'unreachable', message: errText(e) };
			}
		}
		let body: unknown;
		try {
			body = await res.json();
		} catch {
			return { kind: 'other', what: `port ${p} answered with something that isn't the HOPS helper (HTTP ${res.status})` };
		}
		if (isHello(body)) return { kind: 'helper', hello: body };
		return { kind: 'other', what: `port ${p} answered as a different program (HTTP ${res.status})` };
	}

	/**
	 * Every port failed with no answer. Was it the browser? Only these are
	 * real signals, and each gives `blocked`:
	 *   - a CSP violation for a loopback URL (the HOPS page's own policy);
	 *   - the Local Network Access permission reported as denied;
	 *   - an error message that names the reason (Private Network Access or
	 *     mixed content); today's major browsers mostly say only "Failed to
	 *     fetch" / "NetworkError…" / "Load failed", but where one does name
	 *     it, it is used.
	 * Without one of these the browser gives HOPS no way to tell "nothing
	 * listening" from "refused": both are the same TypeError, by design (so
	 * pages can't scan networks). The client then reports `not-found`, and on
	 * an https page adds a detail line saying the browser may be the cause.
	 * Mixed content on its own is not taken as proof: Chrome, Edge and
	 * Firefox treat http://127.0.0.1 as secure and allow it from https pages,
	 * so "https page + http loopback" would wrongly say `blocked` whenever
	 * the helper simply isn't running.
	 */
	async function blockedReason(messages: string[], violations: string[]): Promise<string | undefined> {
		if (violations.length > 0) {
			return "This HOPS page's own security policy doesn't let it reach the HOPS helper (Content-Security-Policy connect-src).";
		}
		if (deps.queryPermission) {
			for (const name of LNA_PERMISSIONS) {
				try {
					if ((await deps.queryPermission(name)) === 'denied') {
						return 'Local network access is turned off for this HOPS address in your browser.';
					}
				} catch {
					// This browser doesn't know this permission name: no signal.
				}
			}
		}
		if (messages.some((m) => PNA_SIGNATURE.test(m))) {
			return "Your browser's local network protection (Private Network Access) refused the connection.";
		}
		if (httpsPage && messages.some((m) => MIXED_SIGNATURE.test(m))) {
			return 'This HOPS page is https and the HOPS helper answers over plain http on this computer; this browser refuses that mix.';
		}
		return undefined;
	}

	async function find(): Promise<FindResult> {
		const unsupported = platformState();
		if (unsupported) return { state: unsupported };
		const token = tokens.get(); // throws storage-unavailable: never "not connected"
		const violations: string[] = [];
		const stopWatching =
			deps.watchViolations?.((uri) => {
				if (LOOPBACK_URL.test(uri)) violations.push(uri);
			}) ?? (() => {});
		try {
			const others: string[] = [];
			const messages: string[] = [];
			for (const p of HELPER_PORTS) {
				const r = await probe(p, token);
				if (r.kind === 'helper') {
					port = p;
					const hello = r.hello;
					if (token && !hello.connected) tokens.clear(); // the helper no longer knows it
					return {
						state: hello.connected ? 'connected' : 'found-not-connected',
						port: p,
						hello,
						detail: hello.problem ? `The HOPS helper says: ${hello.problem}` : undefined
					};
				}
				// Keep going after a wrong-app answer: the helper may be on a later port.
				if (r.kind === 'other') others.push(r.what);
				else messages.push(r.message);
			}
			port = undefined;
			if (others.length > 0) {
				return { state: 'wrong-app', detail: `No HOPS helper found: ${others.join('; ')}.` };
			}
			await sleep(0); // a CSP violation event may arrive just after the fetch fails
			const why = await blockedReason(messages, violations);
			if (why) return { state: 'blocked', detail: why };
			return {
				state: 'not-found',
				detail: httpsPage
					? "If the HOPS helper is running, your browser may be refusing to let this https page reach it; browsers don't say which."
					: undefined
			};
		} finally {
			stopWatching();
		}
	}

	function findHelper(): Promise<FindResult> {
		finding ??= find().finally(() => {
			finding = null;
		});
		return finding;
	}

	/** Forget the token after the helper said it doesn't know it. */
	function forgetToken() {
		try {
			tokens.clear();
		} catch {
			// The caller is already throwing not-connected / origin-not-allowed,
			// which the user sees; the next tokens.get() reports storage itself.
		}
	}

	async function errorFrom(res: Response): Promise<HelperError> {
		let body: unknown;
		try {
			body = await res.json();
		} catch {
			body = undefined;
		}
		const name = isRecord(body) && typeof body.error === 'string' ? body.error : '';
		const reason = isRecord(body) && typeof body.reason === 'string' ? body.reason : undefined;
		if (name === 'not-connected' || name === 'origin-not-allowed') forgetToken();
		if (API_CODES.has(name)) return new HelperError(name as HelperApiErrorCode, reason, res.status);
		const what = `HTTP ${res.status}${name ? ` (${name})` : ''}${reason ? `: ${reason}` : ''}`;
		return new HelperError('http', what, res.status);
	}

	/** Sends one request; a network failure or time-out is not-found. */
	async function send(p: number, method: string, path: string, opts: { token?: string; body?: unknown; ms?: number; signal?: AbortSignal } = {}) {
		const headers: Record<string, string> = {};
		if (opts.token) headers[TOKEN_HEADER] = opts.token;
		if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
		try {
			return await timedFetch(
				url(p, path),
				{ ...base, method, headers, body: opts.body === undefined ? undefined : JSON.stringify(opts.body) },
				opts.ms ?? requestTimeout,
				opts.signal
			);
		} catch (e) {
			if (opts.signal?.aborted) throw e;
			port = undefined; // look for it again next time: it may have restarted on another port
			const why = e instanceof Timeout ? `The HOPS helper gave ${e.message}.` : `The HOPS helper stopped answering (${errText(e)}).`;
			throw new HelperError('not-found', why);
		}
	}

	/** The port and token for an authed call, or the HelperError saying why not. */
	async function ready(): Promise<{ p: number; token: string }> {
		if (!tokens.get()) throw new HelperError('not-connected');
		if (port === undefined) {
			const r = await findHelper();
			if (r.state !== 'connected') {
				throw new HelperError(r.state === 'found-not-connected' ? 'not-connected' : r.state, r.detail);
			}
		}
		const token = tokens.get();
		if (!token || port === undefined) throw new HelperError('not-connected');
		return { p: port, token };
	}

	async function authed(method: string, path: string, body?: unknown, ms?: number): Promise<Response> {
		const { p, token } = await ready();
		const res = await send(p, method, path, { token, body, ms });
		if (!res.ok) throw await errorFrom(res);
		return res;
	}

	async function readJSON<T>(res: Response, valid: (v: unknown) => v is T, what: string): Promise<T> {
		let body: unknown;
		try {
			body = await res.json();
		} catch (e) {
			throw new HelperError('http', `${what}: ${errText(e)}`, res.status);
		}
		if (!valid(body)) throw new HelperError('http', `${what} wasn't in the expected shape.`, res.status);
		return body;
	}

	async function connect(): Promise<void> {
		tokens.get(); // can this browser keep a token at all? Ask before anyone clicks Allow.
		const r = await findHelper();
		if (r.state === 'connected') return;
		if (r.state !== 'found-not-connected' || r.port === undefined) throw new HelperError(r.state, r.detail);
		const res = await send(r.port, 'POST', '/v1/pair', { ms: askTimeout });
		if (!res.ok) throw await errorFrom(res);
		const { token } = await readJSON(
			res,
			(v): v is { token: string } => isRecord(v) && typeof v.token === 'string' && v.token !== '',
			"The HOPS helper's answer to Connect"
		);
		tokens.set(token);
	}

	/**
	 * Forgets this browser's connection. The token is always forgotten here;
	 * if the helper couldn't be told, that is thrown so the page can say the
	 * helper may still list this HOPS address.
	 */
	async function disconnect(): Promise<void> {
		const token = tokens.get();
		if (!token) return;
		let failure: HelperError | undefined;
		try {
			const r = await findHelper();
			if (r.state === 'connected' && r.port !== undefined) {
				const res = await send(r.port, 'POST', '/v1/unpair', { token });
				// 401/403: the helper had already forgotten this browser. Fine.
				if (!res.ok && res.status !== 401 && res.status !== 403) failure = await errorFrom(res);
			} else if (r.state !== 'found-not-connected') {
				failure = new HelperError(r.state, r.detail);
			}
		} catch (e) {
			failure = e instanceof HelperError ? e : new HelperError('http', errText(e));
		} finally {
			tokens.clear();
		}
		if (failure) throw failure;
	}

	async function listActions(): Promise<Listing> {
		const res = await authed('GET', '/v1/actions');
		return readJSON(
			res,
			(v): v is Listing =>
				isRecord(v) && typeof v.folder === 'string' && Array.isArray(v.actions) && Array.isArray(v.ignored),
			'The list of actions'
		);
	}

	async function chooseFolder(): Promise<{ folder: string }> {
		const res = await authed('POST', '/v1/folder/choose', undefined, askTimeout);
		return readJSON(
			res,
			(v): v is { folder: string } => isRecord(v) && typeof v.folder === 'string',
			'The chosen folder'
		);
	}

	async function openFolder(): Promise<void> {
		await authed('POST', '/v1/folder/open');
	}

	async function startRun(action: string, tileKey: string, stopAfterSeconds?: number) {
		const body: Record<string, unknown> = { action, tileKey };
		if (stopAfterSeconds !== undefined) body.stopAfterSeconds = stopAfterSeconds;
		const res = await authed('POST', '/v1/runs', body);
		return readJSON(
			res,
			(v): v is { runId: string; existing: boolean } =>
				isRecord(v) && typeof v.runId === 'string' && typeof v.existing === 'boolean',
			'The started run'
		);
	}

	async function stopRun(runId: string): Promise<void> {
		await authed('POST', `/v1/runs/${encodeURIComponent(runId)}/stop`);
	}

	async function activeRuns(): Promise<RunInfo[]> {
		const res = await authed('GET', '/v1/runs');
		return readJSON(res, (v): v is RunInfo[] => Array.isArray(v), 'The list of runs');
	}

	/**
	 * Follows a run's output: what the helper kept first, then live lines,
	 * then `end`. A stream that ends or drops without `end` is picked up again
	 * with Last-Event-ID (events at or before the last seq seen are dropped,
	 * so nothing repeats). Reconnects back off through reconnectDelaysMs; the
	 * count resets whenever an event arrives. When they run out, one `error`
	 * event (stream-lost) is given. A helper error answer (no-such-run,
	 * not-connected, …) ends the stream with an `error` event at once.
	 * The returned function stops it; no events follow.
	 */
	function streamRun(runId: string, onEvent: (e: RunEvent) => void): () => void {
		let cancelled = false;
		const ac = new AbortController();
		let lastSeq = 0;
		const emit = (e: RunEvent) => {
			if (!cancelled) onEvent(e);
		};
		const fail = (error: HelperError) => {
			emit({ type: 'error', error });
			cancelled = true;
		};

		(async () => {
			let failures = 0;
			let lastProblem = '';
			while (!cancelled) {
				let progressed = false;
				let res: Response | undefined;
				try {
					const { p, token } = await ready();
					const headers: Record<string, string> = { [TOKEN_HEADER]: token };
					if (lastSeq > 0) headers['Last-Event-ID'] = String(lastSeq);
					// No time limit: a quiet script may print nothing for hours (the
					// helper sends a ping every 15 s to keep the line open).
					res = await deps.fetch(url(p, `/v1/runs/${encodeURIComponent(runId)}/stream`), {
						...base,
						method: 'GET',
						headers,
						signal: ac.signal
					});
				} catch (e) {
					if (cancelled) return;
					if (e instanceof HelperError && e.code !== 'not-found') return fail(e);
					port = undefined;
					lastProblem = errText(e instanceof HelperError ? (e.reason ?? e.message) : e);
				}
				if (res && !res.ok) return fail(await errorFrom(res));
				if (res) {
					try {
						const ended = await readEvents(res, (ev) => {
							if (ev.type === 'error') return fail(ev.error);
							if (ev.seq <= lastSeq) return; // already given
							lastSeq = ev.seq;
							progressed = true;
							emit(ev);
						});
						if (ended || cancelled) return;
						lastProblem = 'The output stream ended before the run did.';
					} catch (e) {
						if (cancelled) return;
						lastProblem = `The output stream dropped (${errText(e)}).`;
					}
				}
				if (progressed) failures = 0;
				if (failures >= reconnectDelays.length) return fail(new HelperError('stream-lost', lastProblem));
				await sleep(reconnectDelays[failures++]);
			}
		})();

		return () => {
			cancelled = true;
			ac.abort();
		};
	}

	return {
		findHelper,
		connect,
		disconnect,
		listActions,
		chooseFolder,
		openFolder,
		startRun,
		streamRun,
		stopRun,
		activeRuns
	};
}

// ---- server-sent events -------------------------------------------------------

interface SSEMessage {
	event: string;
	data: string;
	id: string;
}

/**
 * An SSE parser per the HTML spec's event-stream rules: lines end with CRLF,
 * LF or CR (a CR at a chunk's end waits to see whether LF follows); ':' lines
 * are comments (the helper's pings); a blank line dispatches; the last id
 * carries over to events without one.
 */
export class SSEParser {
	private buf = '';
	private data: string[] = [];
	private event = '';
	private lastId = '';

	push(chunk: string): SSEMessage[] {
		const out: SSEMessage[] = [];
		const buf = this.buf + chunk;
		let start = 0;
		for (let i = 0; i < buf.length; i++) {
			const c = buf[i];
			if (c !== '\n' && c !== '\r') continue;
			if (c === '\r' && i + 1 === buf.length) break; // wait: LF may follow in the next chunk
			const line = buf.slice(start, i);
			if (c === '\r' && buf[i + 1] === '\n') i++;
			start = i + 1;
			this.line(line, out);
		}
		this.buf = buf.slice(start);
		return out;
	}

	private line(line: string, out: SSEMessage[]) {
		if (line === '') {
			if (this.data.length > 0) {
				out.push({ event: this.event || 'message', data: this.data.join('\n'), id: this.lastId });
			}
			this.data = [];
			this.event = '';
			return;
		}
		if (line.startsWith(':')) return;
		const colon = line.indexOf(':');
		const field = colon < 0 ? line : line.slice(0, colon);
		let value = colon < 0 ? '' : line.slice(colon + 1);
		if (value.startsWith(' ')) value = value.slice(1);
		if (field === 'data') this.data.push(value);
		else if (field === 'event') this.event = value;
		else if (field === 'id' && !value.includes('\0')) this.lastId = value;
	}
}

/** Reads a run stream; resolves true when `end` was given, false when it ran out first. */
async function readEvents(res: Response, on: (e: RunEvent) => void): Promise<boolean> {
	if (!res.body) return false;
	const reader = res.body.getReader();
	const decoder = new TextDecoder();
	const parser = new SSEParser();
	try {
		for (;;) {
			const { done, value } = await reader.read();
			if (done) return false;
			for (const m of parser.push(decoder.decode(value, { stream: true }))) {
				const ev = toRunEvent(m);
				if (!ev) continue;
				on(ev);
				if (ev.type === 'end' || ev.type === 'error') return true;
			}
		}
	} finally {
		reader.cancel().catch(() => {
			// Already closed or errored: nothing more to read either way.
		});
	}
}

function toRunEvent(m: SSEMessage): RunEvent | null {
	if (m.event !== 'out' && m.event !== 'err' && m.event !== 'end') return null; // future event kinds
	const seq = Number(m.id);
	let data: unknown;
	try {
		data = JSON.parse(m.data);
	} catch (e) {
		return { type: 'error', error: new HelperError('http', `A ${m.event} event wasn't valid JSON: ${errText(e)}`) };
	}
	if (!Number.isFinite(seq) || m.id === '') {
		return { type: 'error', error: new HelperError('http', `A ${m.event} event had no sequence number.`) };
	}
	if (m.event === 'end') {
		if (!isRecord(data) || typeof data.status !== 'string' || typeof data.durationMs !== 'number') {
			return { type: 'error', error: new HelperError('http', "The run's end event wasn't in the expected shape.") };
		}
		return { type: 'end', seq, ...(data as unknown as EndInfo) };
	}
	if (!isRecord(data) || typeof data.line !== 'string') {
		return { type: 'error', error: new HelperError('http', `A ${m.event} event had no line.`) };
	}
	return { type: m.event, seq, line: data.line };
}

// ---- the page's own client --------------------------------------------------------

function browserDeps(): HelperClientDeps {
	const nav = typeof navigator === 'undefined' ? undefined : navigator;
	const uaData = (nav as (Navigator & { userAgentData?: { platform?: string; mobile?: boolean } }) | undefined)
		?.userAgentData;
	return {
		fetch: (input, init) => globalThis.fetch(input, init),
		origin: typeof location === 'undefined' ? '' : location.origin,
		storage: () => (typeof localStorage === 'undefined' ? undefined : localStorage),
		userAgent: nav?.userAgent ?? '',
		uaPlatform: uaData?.platform || undefined,
		uaMobile: uaData?.mobile,
		maxTouchPoints: nav?.maxTouchPoints ?? 0,
		queryPermission: nav?.permissions
			? async (name) => (await nav.permissions.query({ name } as unknown as PermissionDescriptor)).state
			: undefined,
		watchViolations:
			typeof document === 'undefined'
				? undefined
				: (onBlocked) => {
						const fn = (e: SecurityPolicyViolationEvent) => onBlocked(e.blockedURI);
						document.addEventListener('securitypolicyviolation', fn);
						return () => document.removeEventListener('securitypolicyviolation', fn);
					}
	};
}

let pageClient: HelperClient | undefined;
function client(): HelperClient {
	pageClient ??= createHelperClient(browserDeps());
	return pageClient;
}

export const findHelper = () => client().findHelper();
export const connect = () => client().connect();
export const disconnect = () => client().disconnect();
export const listActions = () => client().listActions();
export const chooseFolder = () => client().chooseFolder();
export const openFolder = () => client().openFolder();
export const startRun = (action: string, tileKey: string, stopAfterSeconds?: number) =>
	client().startRun(action, tileKey, stopAfterSeconds);
export const streamRun = (runId: string, onEvent: (e: RunEvent) => void) => client().streamRun(runId, onEvent);
export const stopRun = (runId: string) => client().stopRun(runId);
export const activeRuns = () => client().activeRuns();
