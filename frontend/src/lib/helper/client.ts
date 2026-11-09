// The browser client HOPS pages use to find and talk to the HOPS helper, a
// small program on this computer listening on 127.0.0.1 (port 47821, falling
// back to 47822 and 47823). The helper's API is in helper/internal/api.
//
// What a page gets:
//   - findHelper() says where this browser stands (HelperState), with a
//     `detail` line wherever there is something more to say, and a
//     `promptPossible` flag (plus an onPrompt callback) for when the browser
//     may be asking the person whether HOPS can reach this computer;
//   - every other call either succeeds or throws a HelperError whose code has
//     its own message (errors.ts). Nothing fails quietly: a blocked browser, a
//     lost helper, a slow answer, a dropped stream and blocked site storage
//     each read differently from "not connected".
//
// The token: the helper gives this browser a token and a non-secret tokenId
// on Allow. Both are kept per HOPS address with the port (store.ts). The
// ports are scanned without the token. Before the token is sent anywhere,
// the helper must prove it holds the token's hash: the client sends
// POST /v1/prove {tokenId, challenge} (32 random bytes) and checks the answer
// against HMAC-SHA256(SHA-256(token), "hops-helper-prove-v1 <port>
// <challenge>"), computed here (sha256.ts). Only a helper that proves it gets
// X-HOPS-Helper-Token. Hello carries no identifier for this computer, so no
// website can use it to follow this computer from site to site.
//
// Run output is server-sent events, read with fetch() (EventSource can't send
// the token header). The client sends Last-Event-ID itself, so a stream that
// ends or stalls without an `end` event is picked up again with no repeats or
// gaps, and once `end` has been seen it never reconnects.
import { HelperError, type HelperApiErrorCode, type HelperState } from './errors';
import { createTokenStore, type HelperConnection, type TokenStore } from './store';
import { hmacSha256, sha256, toHex, utf8 } from './sha256';

export { HelperError, HELPER_ERROR_MESSAGES } from './errors';
export type { HelperErrorCode, HelperState, HelperApiErrorCode } from './errors';
export type { HelperConnection } from './store';

export const HELPER_PORTS = [47821, 47822, 47823] as const;
export const TOKEN_HEADER = 'X-HOPS-Helper-Token';

/** What the page shows while `promptPossible` / onPrompt says the browser may be asking. */
export const BROWSER_PROMPT_HINT =
	'Your browser may be asking whether HOPS can reach programs on this computer. Choose Allow.';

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

export const RUN_STATUSES = ['finished', 'failed', 'stopped', 'timed-out', 'could-not-start', 'missing-action'] as const;
export type RunStatus = (typeof RUN_STATUSES)[number];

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
	/**
	 * No port gave any answer for a while, in a browser that may ask the
	 * person first (Local Network Access): show BROWSER_PROMPT_HINT next to
	 * the state, as the reason may be an unanswered browser question.
	 */
	promptPossible?: boolean;
}

export interface FindOptions {
	/**
	 * Called (at most once) while the search is still waiting, when the
	 * browser may be showing its "reach programs on this computer?" question.
	 * The page shows BROWSER_PROMPT_HINT until findHelper settles.
	 */
	onPrompt?: () => void;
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
	/** How long the ports get to answer hello before a slow one counts as not answering (default 2.5 s). */
	helloTimeoutMs?: number;
	/** How long to keep waiting while the browser may be asking the person (default 60 s). */
	promptWaitMs?: number;
	/** Limit for the no-cors "is anything listening?" check (default 2 s). */
	listenCheckMs?: number;
	/** How long an ordinary request may take (default 30 s). */
	requestTimeoutMs?: number;
	/** How long a request that waits on a person may take (default 3 minutes). */
	askTimeoutMs?: number;
	/** A run stream with no bytes (not even the 15 s ping) for this long is dropped and picked up again (default 45 s). */
	streamIdleMs?: number;
	/** Waits before each stream reconnect; one more failure after the last gives stream-lost. */
	reconnectDelaysMs?: number[];
	/** n cryptographically random bytes (crypto.getRandomValues; works on http pages too). */
	randomBytes?: (n: number) => Uint8Array;
}

export interface HelperClient {
	findHelper(opts?: FindOptions): Promise<FindResult>;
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
export const API_CODES: readonly HelperApiErrorCode[] = [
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
	'bad-origin',
	'unknown-connection',
	'rate-limited'
];
const API_CODE_SET: ReadonlySet<string> = new Set(API_CODES);

// The permission names Chrome's Local Network Access has used for loopback.
// Browsers without them reject the query, which is fine: no signal.
const LNA_PERMISSIONS = ['local-network-access', 'loopback-network', 'local-network'];

const LOOPBACK_URL = /^https?:\/\/(127\.0\.0\.1|localhost)(:|\/|$)/i;
const PNA_SIGNATURE = /private network|local network|loopback network|address space/i;
const MIXED_SIGNATURE = /mixed content|insecure (resource|content|request)/i;

type Probe =
	| { kind: 'helper'; hello: Hello }
	| { kind: 'other'; what: string }
	/** A HOPS helper too old for this HOPS (its hello lacks what this HOPS needs). */
	| { kind: 'outdated'; hello: Record<string, unknown> }
	| { kind: 'unreachable'; message: string }
	| { kind: 'no-answer' };

class Timeout extends Error {}

function isRecord(v: unknown): v is Record<string, unknown> {
	return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function isHello(v: unknown): v is Hello {
	return (
		isRecord(v) &&
		v.app === 'hops-helper' &&
		typeof v.connected === 'boolean' &&
		typeof v.version === 'string'
	);
}

function isEndInfo(v: unknown): v is EndInfo {
	return (
		isRecord(v) &&
		typeof v.status === 'string' &&
		(RUN_STATUSES as readonly string[]).includes(v.status) &&
		typeof v.durationMs === 'number'
	);
}

function isRunInfo(v: unknown): v is RunInfo {
	return (
		isRecord(v) &&
		typeof v.runId === 'string' &&
		v.runId !== '' &&
		typeof v.tileKey === 'string' &&
		v.tileKey !== '' &&
		typeof v.action === 'string' &&
		typeof v.startedAt === 'string' &&
		(v.state === 'running' || (RUN_STATUSES as readonly string[]).includes(v.state as string)) &&
		(v.end === undefined || isEndInfo(v.end))
	);
}

function errText(e: unknown): string {
	return e instanceof Error ? e.message : String(e);
}

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

export function createHelperClient(deps: HelperClientDeps): HelperClient {
	const tokens: TokenStore = createTokenStore(deps.origin, deps.storage);
	const helloTimeout = deps.helloTimeoutMs ?? 2500;
	const promptWait = deps.promptWaitMs ?? 60_000;
	const listenCheck = deps.listenCheckMs ?? 2000;
	const requestTimeout = deps.requestTimeoutMs ?? 30_000;
	const askTimeout = deps.askTimeoutMs ?? 180_000;
	const streamIdle = deps.streamIdleMs ?? 45_000;
	const reconnectDelays = deps.reconnectDelaysMs ?? [500, 1000, 2000, 4000, 5000];
	const httpsPage = deps.origin.toLowerCase().startsWith('https:');

	/** The port where the helper last answered hello (for connect). */
	let foundPort: number | undefined;
	/** The port where the helper last accepted this browser's token. Only this one gets the token. */
	let connectedPort: number | undefined;
	let finding: { promise: Promise<FindResult>; prompted: boolean; listeners: (() => void)[] } | null = null;

	const url = (p: number, path: string) => `http://127.0.0.1:${p}${path}`;
	const base: RequestInit = { mode: 'cors', credentials: 'omit', cache: 'no-store' };

	/** fetch with an optional time limit; a time-out rejects with Timeout. */
	async function timedFetch(u: string, init: RequestInit, ms: number | undefined, outer?: AbortSignal): Promise<Response> {
		const ac = new AbortController();
		let timedOut = false;
		const timer =
			ms === undefined
				? undefined
				: setTimeout(() => {
						timedOut = true;
						ac.abort();
					}, ms);
		const onOuter = () => ac.abort();
		if (outer?.aborted) ac.abort();
		outer?.addEventListener('abort', onOuter);
		try {
			return await deps.fetch(u, { ...init, signal: ac.signal });
		} catch (e) {
			if (timedOut) throw new Timeout(`no answer within ${Math.round((ms ?? 0) / 100) / 10} seconds`);
			throw e;
		} finally {
			if (timer !== undefined) clearTimeout(timer);
			outer?.removeEventListener('abort', onOuter);
		}
	}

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

	/** The Local Network Access permission state, or undefined where the browser has none. */
	async function lnaState(): Promise<PermissionState | undefined> {
		if (!deps.queryPermission) return undefined;
		for (const name of LNA_PERMISSIONS) {
			try {
				return await deps.queryPermission(name);
			} catch {
				// This browser doesn't know this permission name: try the next.
			}
		}
		return undefined;
	}

	/** Reads a hello answer: the helper, or something else. */
	async function readHello(p: number, res: Response): Promise<Probe> {
		let body: unknown;
		try {
			body = await res.json();
		} catch {
			return { kind: 'other', what: `port ${p} answered with something that isn't the HOPS helper (HTTP ${res.status})` };
		}
		if (isHello(body)) return { kind: 'helper', hello: body };
		if (isRecord(body) && body.app === 'hops-helper') return { kind: 'outdated', hello: body };
		return { kind: 'other', what: `port ${p} answered as a different program (HTTP ${res.status})` };
	}

	/** Untokened hello on one port, with no time limit of its own (find() decides when to stop waiting). */
	async function probe(p: number, signal: AbortSignal): Promise<Probe> {
		let res: Response;
		try {
			res = await timedFetch(url(p, '/v1/hello'), { ...base, method: 'GET' }, undefined, signal);
		} catch (e) {
			if (signal.aborted) return { kind: 'no-answer' };
			return { kind: 'unreachable', message: errText(e) };
		}
		return readHello(p, res);
	}

	/**
	 * A failed CORS fetch is a bare TypeError, the same whether nothing is
	 * listening, a program that isn't the helper answered without CORS
	 * headers, or the browser refused. A no-cors fetch tells the middle case
	 * apart: any listening web server gives it an (opaque) answer; it fails
	 * like the first when nothing listens or the browser refuses loopback.
	 */
	async function somethingListens(p: number): Promise<boolean> {
		try {
			await timedFetch(url(p, '/v1/hello'), { mode: 'no-cors', credentials: 'omit', cache: 'no-store' }, listenCheck);
			return true;
		} catch {
			return false;
		}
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
	function blockedReason(messages: string[], violations: string[], lna: PermissionState | undefined): string | undefined {
		if (violations.length > 0) {
			return "This HOPS page's own security policy doesn't let it reach the HOPS helper (Content-Security-Policy connect-src).";
		}
		if (lna === 'denied') return 'Local network access is turned off for this HOPS address in your browser.';
		if (messages.some((m) => PNA_SIGNATURE.test(m))) {
			return "Your browser's local network protection (Private Network Access) refused the connection.";
		}
		if (httpsPage && messages.some((m) => MIXED_SIGNATURE.test(m))) {
			return 'This HOPS page is https and the HOPS helper answers over plain http on this computer; this browser refuses that mix.';
		}
		return undefined;
	}

	/**
	 * The search. All three ports are asked at once, without the token.
	 * Answers are ranked: a helper this browser is connected to, then any
	 * helper (lowest port first), then something else answering (wrong-app),
	 * then nothing (blocked or not-found).
	 *
	 * Waiting: the ports get helloTimeoutMs. If by then no port has given any
	 * answer at all (not even a refusal) and the browser may be asking the
	 * person (Local Network Access isn't known to be granted or denied: Chrome
	 * holds loopback fetches while its question is open), onPrompt fires and
	 * the search waits up to promptWaitMs more. A port still silent after
	 * that is reported as "didn't answer" under not-found, never as wrong-app:
	 * wrong-app is only for a definite answer from something else.
	 */
	async function find(onPrompt: () => void): Promise<FindResult> {
		const unsupported = platformState();
		if (unsupported) return { state: unsupported };
		const conn = tokens.get(); // throws storage-unavailable: never "not connected"
		const violations: string[] = [];
		const stopWatching =
			deps.watchViolations?.((uri) => {
				if (LOOPBACK_URL.test(uri)) violations.push(uri);
			}) ?? (() => {});
		const ac = new AbortController();
		try {
			const results = new Map<number, Probe>();
			let helperAnswered!: () => void;
			const firstHelper = new Promise<void>((r) => (helperAnswered = r));
			const all = Promise.all(
				HELPER_PORTS.map((p) =>
					probe(p, ac.signal).then((r) => {
						results.set(p, r);
						if (r.kind === 'helper') helperAnswered();
					})
				)
			);
			// Once a helper has answered, the other ports get one more hello
			// limit, not the rest of a long wait (a hung port must not hold
			// the result after the person has answered the browser's question).
			const helperThenGrace = firstHelper.then(() => sleep(helloTimeout));
			const waitFor = (ms: number) => Promise.race([all, sleep(ms), helperThenGrace]);
			await waitFor(helloTimeout);
			let lna: PermissionState | undefined;
			let promptPossible = false;
			if (results.size === 0) {
				lna = await lnaState();
				if (lna !== 'granted' && lna !== 'denied') {
					promptPossible = true;
					onPrompt();
					await waitFor(promptWait);
				}
			}
			ac.abort(); // stop waiting on silent ports
			await all;

			const helpers = HELPER_PORTS.filter((p) => results.get(p)?.kind === 'helper');
			if (helpers.length > 0) {
				connectedPort = undefined;
				const helloOf = (p: number) => (results.get(p) as { hello: Hello }).hello;
				const p = helpers[0];
				foundPort = p;
				if (!conn) return { state: 'found-not-connected', port: p, hello: helloOf(p) };
				return await findMine(conn, helpers, helloOf);
			}
			const outdated = HELPER_PORTS.find((p) => results.get(p)?.kind === 'outdated');
			if (outdated !== undefined) {
				foundPort = undefined;
				connectedPort = undefined;
				const h = (results.get(outdated) as { hello: Record<string, unknown> }).hello;
				const v = typeof h.version === 'string' ? ` (version ${h.version})` : '';
				return { state: 'helper-outdated', port: outdated, detail: `The HOPS helper on port ${outdated}${v} is too old for this HOPS.` };
			}
			foundPort = undefined;
			connectedPort = undefined;

			const others = HELPER_PORTS.map((p) => results.get(p)).flatMap((r) => (r?.kind === 'other' ? [r.what] : []));
			const unreachable = HELPER_PORTS.filter((p) => results.get(p)?.kind === 'unreachable');
			const listening = await Promise.all(unreachable.map((p) => somethingListens(p)));
			unreachable.forEach((p, i) => {
				if (listening[i]) others.push(`port ${p} answered, but not as the HOPS helper does`);
			});
			if (others.length > 0) {
				return { state: 'wrong-app', detail: `No HOPS helper found: ${others.join('; ')}.` };
			}

			await sleep(0); // a CSP violation event may arrive just after the fetch fails
			const messages = HELPER_PORTS.map((p) => results.get(p)).flatMap((r) => (r?.kind === 'unreachable' ? [r.message] : []));
			lna ??= await lnaState();
			const why = blockedReason(messages, violations, lna);
			if (why) return { state: 'blocked', detail: why };

			const silent = HELPER_PORTS.filter((p) => results.get(p)?.kind === 'no-answer');
			const lines: string[] = [];
			if (silent.length > 0) {
				lines.push(
					`Something on port${silent.length > 1 ? 's' : ''} ${silent.join(', ')} didn't answer.`
				);
			}
			if (httpsPage) {
				lines.push(
					"If the HOPS helper is running, your browser may be refusing to let this https page reach it; browsers don't say which."
				);
			}
			return {
				state: 'not-found',
				detail: lines.length > 0 ? lines.join(' ') : undefined,
				promptPossible: promptPossible || undefined
			};
		} finally {
			ac.abort();
			stopWatching();
		}
	}

	type Proved = 'proven' | 'unknown' | 'mismatch' | 'outdated' | { problem: string };

	/**
	 * Asks the helper on port p to prove it holds this connection's token
	 * hash, without sending the token: POST /v1/prove {tokenId, challenge}.
	 * 'proven' only when its proof equals HMAC-SHA256(SHA-256(token),
	 * "hops-helper-prove-v1 <p> <challenge>"); the port is part of it, so a
	 * program on p relaying to a real helper on another port fails.
	 */
	async function proveOn(p: number, conn: HelperConnection): Promise<Proved> {
		const random = deps.randomBytes ?? ((n: number) => crypto.getRandomValues(new Uint8Array(n)));
		const challenge = toHex(random(32));
		let res: Response;
		try {
			res = await timedFetch(
				url(p, '/v1/prove'),
				{
					...base,
					method: 'POST',
					headers: { 'Content-Type': 'application/json' },
					body: JSON.stringify({ tokenId: conn.tokenId, challenge })
				},
				helloTimeout
			);
		} catch (e) {
			return { problem: `The HOPS helper on port ${p} didn't answer the check (${errText(e)}).` };
		}
		let body: unknown;
		try {
			body = await res.json();
		} catch {
			body = undefined;
		}
		const name = isRecord(body) && typeof body.error === 'string' ? body.error : '';
		if (res.status === 404 && name === 'unknown-connection') return 'unknown';
		if (name === 'not-found' || name === 'method-not-allowed') return 'outdated'; // no /v1/prove route
		if (!res.ok) {
			const reason = isRecord(body) && typeof body.reason === 'string' ? `: ${body.reason}` : '';
			return { problem: `The HOPS helper on port ${p} couldn't be checked (HTTP ${res.status}${name ? ` ${name}` : ''}${reason}).` };
		}
		const proof = isRecord(body) && typeof body.proof === 'string' ? body.proof : '';
		const want = toHex(
			hmacSha256(sha256(utf8(conn.token)), utf8(`hops-helper-prove-v1 ${p} ${challenge}`))
		);
		return proof === want ? 'proven' : 'mismatch';
	}

	/**
	 * This browser has a connection: find the helper that holds it. The kept
	 * port is asked first, then any other port with a helper (it may have
	 * moved). The token goes only to a helper that proved itself.
	 */
	async function findMine(
		conn: HelperConnection,
		helpers: number[],
		helloOf: (p: number) => Hello
	): Promise<FindResult> {
		const order = [...helpers].sort((a, b) => Number(b === conn.port) - Number(a === conn.port));
		let impostor: number | undefined;
		let outdated: number | undefined;
		const problems: string[] = [];
		for (const p of order) {
			const r = await proveOn(p, conn);
			if (r === 'proven') return await verify(p, conn);
			if (r === 'mismatch') impostor ??= p;
			else if (r === 'outdated') outdated ??= p;
			else if (r !== 'unknown') problems.push(r.problem);
		}
		const first = helpers[0];
		if (impostor !== undefined) {
			return {
				state: 'unverified-helper',
				port: impostor,
				detail: `The program on port ${impostor} answers like the HOPS helper but couldn't prove it's the one this browser connected to. HOPS didn't send it this browser's connection.`
			};
		}
		if (outdated !== undefined) {
			return { state: 'helper-outdated', port: outdated, hello: helloOf(outdated) };
		}
		if (problems.length > 0) {
			// Couldn't check: keep the connection (it may be fine) and say why.
			return { state: 'found-not-connected', port: first, hello: helloOf(first), detail: problems.join(' ') };
		}
		tokens.clear(); // every helper here says it doesn't know this connection
		return {
			state: 'found-not-connected',
			port: first,
			hello: helloOf(first),
			detail: "The HOPS helper doesn't know this browser any more (it may have been reinstalled), so connect again."
		};
	}

	/** The token's first trip: hello WITH the token, to the helper that just proved itself. */
	async function verify(p: number, conn: HelperConnection): Promise<FindResult> {
		let res: Response;
		try {
			res = await timedFetch(url(p, '/v1/hello'), { ...base, method: 'GET', headers: { [TOKEN_HEADER]: conn.token } }, helloTimeout);
		} catch (e) {
			return { state: 'not-found', detail: `The HOPS helper on port ${p} stopped answering (${errText(e)}).` };
		}
		const r = await readHello(p, res);
		if (r.kind !== 'helper') {
			return { state: 'wrong-app', detail: `Port ${p} changed what answered between two requests.` };
		}
		foundPort = p;
		if (!r.hello.connected) {
			tokens.clear(); // the helper no longer knows this browser
			return { state: 'found-not-connected', port: p, hello: r.hello };
		}
		if (conn.port !== p) tokens.set({ ...conn, port: p }); // it moved: ask there first next time
		connectedPort = p;
		return {
			state: 'connected',
			port: p,
			hello: r.hello,
			detail: r.hello.problem ? `The HOPS helper says: ${r.hello.problem}` : undefined
		};
	}

	function findHelper(opts: FindOptions = {}): Promise<FindResult> {
		if (!finding) {
			const f: { promise: Promise<FindResult>; prompted: boolean; listeners: (() => void)[] } = {
				promise: Promise.resolve({ state: 'checking' }),
				prompted: false,
				listeners: []
			};
			const onPrompt = () => {
				f.prompted = true;
				for (const l of f.listeners) l();
			};
			finding = f;
			f.promise = find(onPrompt).finally(() => {
				if (finding === f) finding = null;
			});
		}
		if (opts.onPrompt) {
			if (finding.prompted) opts.onPrompt();
			else finding.listeners.push(opts.onPrompt);
		}
		return finding.promise;
	}

	/** Forget the connection after the helper said it doesn't know it. */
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
		if (name === 'not-connected' || name === 'origin-not-allowed') {
			forgetToken();
			connectedPort = undefined;
		}
		if (API_CODE_SET.has(name)) return new HelperError(name as HelperApiErrorCode, reason, res.status);
		const what = `HTTP ${res.status}${name ? ` (${name})` : ''}${reason ? `: ${reason}` : ''}`;
		return new HelperError('http', what, res.status);
	}

	/**
	 * Sends one request. A network failure is not-found (and the helper is
	 * looked for again next time); a time-out is no-answer, with `slowNote`
	 * saying what may have happened anyway.
	 */
	async function send(
		p: number,
		method: string,
		path: string,
		opts: { token?: string; body?: unknown; ms?: number; slowNote?: string } = {}
	) {
		const headers: Record<string, string> = {};
		if (opts.token) headers[TOKEN_HEADER] = opts.token;
		if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
		try {
			return await timedFetch(
				url(p, path),
				{ ...base, method, headers, body: opts.body === undefined ? undefined : JSON.stringify(opts.body) },
				opts.ms ?? requestTimeout
			);
		} catch (e) {
			if (e instanceof Timeout) {
				throw new HelperError('no-answer', `The HOPS helper gave ${e.message}.${opts.slowNote ? ` ${opts.slowNote}` : ''}`);
			}
			foundPort = undefined; // look for it again: it may have restarted on another port
			connectedPort = undefined;
			throw new HelperError('not-found', `The HOPS helper stopped answering (${errText(e)}).`);
		}
	}

	/** The port and token for an authed call, or the HelperError saying why not. */
	async function ready(): Promise<{ p: number; token: string }> {
		if (!tokens.get()) throw new HelperError('not-connected');
		if (connectedPort === undefined) {
			const r = await findHelper();
			if (r.state !== 'connected') {
				const e = new HelperError(r.state === 'found-not-connected' ? 'not-connected' : r.state, r.detail);
				e.wasConnected = true; // a connection is kept here
				if (r.promptPossible) e.promptPossible = true;
				throw e;
			}
		}
		const conn = tokens.get();
		if (!conn || connectedPort === undefined || conn.port !== connectedPort) throw new HelperError('not-connected');
		return { p: connectedPort, token: conn.token };
	}

	async function authed(method: string, path: string, opts: { body?: unknown; ms?: number; slowNote?: string } = {}) {
		const { p, token } = await ready();
		let res: Response;
		try {
			res = await send(p, method, path, { ...opts, token });
		} catch (e) {
			if (e instanceof HelperError && e.code === 'not-found') e.wasConnected = true;
			throw e;
		}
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
		tokens.check(); // can this browser keep a connection at all? Ask before anyone clicks Allow.
		const r = await findHelper();
		if (r.state === 'connected') return;
		if (r.state !== 'found-not-connected' || r.port === undefined || !r.hello) throw new HelperError(r.state, r.detail);
		const res = await send(r.port, 'POST', '/v1/pair', {
			ms: askTimeout,
			slowNote: 'If Allow was chosen meanwhile, connect again.'
		});
		if (!res.ok) throw await errorFrom(res);
		let body: unknown;
		try {
			body = await res.json();
		} catch (e) {
			throw new HelperError('http', `The HOPS helper's answer to Connect: ${errText(e)}`, res.status);
		}
		if (!isRecord(body) || typeof body.token !== 'string' || body.token === '') {
			throw new HelperError('http', "The HOPS helper's answer to Connect wasn't in the expected shape.", res.status);
		}
		if (typeof body.tokenId !== 'string' || !/^[0-9a-f]{32}$/.test(body.tokenId)) {
			throw new HelperError('helper-outdated', 'Its answer to Connect has no tokenId.');
		}
		tokens.set({ token: body.token, tokenId: body.tokenId, port: r.port });
		connectedPort = r.port;
	}

	/**
	 * Forgets this browser's connection. The connection is always forgotten
	 * here; if the helper couldn't be told, or the browser couldn't forget,
	 * that is thrown (both, when both happen), so the page can say the helper
	 * may still list this HOPS address.
	 */
	async function disconnect(): Promise<void> {
		const conn = tokens.get();
		if (!conn) return;
		let failure: HelperError | undefined;
		try {
			const r = await findHelper();
			if (r.state === 'connected' && connectedPort !== undefined) {
				const res = await send(connectedPort, 'POST', '/v1/unpair', { token: conn.token });
				// 401/403: the helper had already forgotten this browser. Fine.
				if (!res.ok && res.status !== 401 && res.status !== 403) failure = await errorFrom(res);
			} else if (r.state !== 'found-not-connected') {
				failure = new HelperError(r.state, r.detail);
			} else if (tokens.get()) {
				// The helper is here but couldn't be checked, so it wasn't told:
				// it may still list this HOPS address.
				failure = new HelperError(
					'not-connected',
					`The HOPS helper wasn't told, so it may still list this HOPS address.${r.detail ? ` ${r.detail}` : ''}`
				);
			}
			// found-not-connected with no kept connection: the helper had
			// already forgotten this browser. Nothing to tell it.
		} catch (e) {
			failure = e instanceof HelperError ? e : new HelperError('http', errText(e));
		}
		connectedPort = undefined;
		let clearFailure: HelperError | undefined;
		try {
			tokens.clear();
		} catch (e) {
			clearFailure = e instanceof HelperError ? e : new HelperError('storage-unavailable', errText(e));
		}
		if (failure && clearFailure) {
			const first = failure.reason ? `${failure.reason} ` : '';
			const both = new HelperError(
				failure.code,
				`${first}Also, this browser couldn't forget the connection: ${clearFailure.message}`,
				failure.status
			);
			both.connectionForgotten = false;
			throw both;
		}
		if (failure) {
			failure.connectionForgotten = true;
			throw failure;
		}
		if (clearFailure) {
			clearFailure.connectionForgotten = false;
			throw clearFailure;
		}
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
		const res = await authed('POST', '/v1/folder/choose', {
			ms: askTimeout,
			slowNote: 'A folder may have been chosen meanwhile.'
		});
		return readJSON(res, (v): v is { folder: string } => isRecord(v) && typeof v.folder === 'string', 'The chosen folder');
	}

	async function openFolder(): Promise<void> {
		await authed('POST', '/v1/folder/open');
	}

	async function startRun(action: string, tileKey: string, stopAfterSeconds?: number) {
		const body: Record<string, unknown> = { action, tileKey };
		if (stopAfterSeconds !== undefined) body.stopAfterSeconds = stopAfterSeconds;
		const res = await authed('POST', '/v1/runs', {
			body,
			slowNote: "The script may have started; clicking again won't start a second copy for this tile."
		});
		return readJSON(
			res,
			(v): v is { runId: string; existing: boolean } =>
				isRecord(v) && typeof v.runId === 'string' && v.runId !== '' && typeof v.existing === 'boolean',
			'The started run'
		);
	}

	async function stopRun(runId: string): Promise<void> {
		await authed('POST', `/v1/runs/${encodeURIComponent(runId)}/stop`, {
			slowNote: 'The script may have been stopped anyway.'
		});
	}

	async function activeRuns(): Promise<RunInfo[]> {
		const res = await authed('GET', '/v1/runs');
		return readJSON(res, (v): v is RunInfo[] => Array.isArray(v) && v.every(isRunInfo), 'The list of runs');
	}

	/**
	 * Follows a run's output: what the helper kept first, then live lines,
	 * then `end`.
	 * - A stream that ends, drops or goes quiet for streamIdleMs (the helper
	 *   pings every 15 s) without `end` is picked up again with
	 *   Last-Event-ID; events at or before the last seq seen are dropped.
	 * - Reconnects back off through reconnectDelaysMs; the count resets
	 *   whenever an event arrives. When they run out, one `error` event
	 *   (stream-lost) is given.
	 * - A helper error answer (no-such-run, not-connected, …) ends the stream
	 *   with an `error` event at once.
	 * - Once `end` is seen, the stream is over: it never reconnects.
	 * - If onEvent throws, the stream stops and one `error` event
	 *   (display-failed) reports it; an exception never causes a reconnect.
	 * The returned function stops it; no events follow.
	 */
	function streamRun(runId: string, onEvent: (e: RunEvent) => void): () => void {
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
					console.error('HOPS: showing a HOPS helper stream error failed', err, e.error);
					return;
				}
				try {
					onEvent({ type: 'error', error: new HelperError('display-failed', errText(err)) });
				} catch (err2) {
					console.error('HOPS: showing run output failed', err, err2);
				}
			}
		};
		const fail = (error: HelperError) => {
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
				// The idle limit also covers the wait for the stream's headers:
				// a helper that takes the connection but never answers is caught.
				let headerTimer: ReturnType<typeof setTimeout> | undefined;
				try {
					const { p, token } = await ready();
					if (stopped) return;
					const headers: Record<string, string> = { [TOKEN_HEADER]: token };
					if (lastSeq > 0) headers['Last-Event-ID'] = String(lastSeq);
					headerTimer = setTimeout(() => {
						idle = true;
						ac.abort();
					}, streamIdle);
					res = await deps.fetch(url(p, `/v1/runs/${encodeURIComponent(runId)}/stream`), {
						...base,
						method: 'GET',
						headers,
						signal: ac.signal
					});
				} catch (e) {
					if (stopped) return;
					if (idle) {
						connectedPort = undefined;
						lastProblem = `The HOPS helper took the output stream but didn't answer for ${Math.round(streamIdle / 1000)} seconds.`;
					} else {
						if (e instanceof HelperError && e.code !== 'not-found') return fail(e);
						connectedPort = undefined;
						lastProblem = e instanceof HelperError ? (e.reason ?? e.message) : errText(e);
					}
				} finally {
					if (headerTimer !== undefined) clearTimeout(headerTimer);
				}
				if (res && !res.ok) return fail(await errorFrom(res));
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
									// Given once, even if its seq isn't new (the helper repeats the
									// end to a client that resumed at or past it).
									lastSeq = Math.max(lastSeq, ev.seq);
									deliver(ev);
									stop();
									return true;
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
						lastProblem = 'The output stream ended before the run did.';
					} catch (e) {
						if (stopped) return;
						lastProblem = idle
							? `The output stream went quiet for ${Math.round(streamIdle / 1000)} seconds.`
							: `The output stream dropped (${errText(e)}).`;
					}
				}
				if (progressed) failures = 0;
				if (failures >= reconnectDelays.length) return fail(new HelperError('stream-lost', lastProblem));
				await sleep(reconnectDelays[failures++]);
			}
		})();

		return stop;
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

/**
 * Reads a run stream, handing each event to `on`; `on` returns true when the
 * stream is over. Resolves true when it was, false when the body ran out
 * first. If no bytes arrive for idleMs, onIdle is called (which aborts the
 * fetch, so the read rejects).
 */
async function readEvents(
	res: Response,
	on: (e: RunEvent) => boolean,
	idleMs: number,
	onIdle: () => void
): Promise<boolean> {
	if (!res.body) return false;
	const reader = res.body.getReader();
	const decoder = new TextDecoder();
	const parser = new SSEParser();
	let timer: ReturnType<typeof setTimeout> | undefined;
	const arm = () => {
		if (timer !== undefined) clearTimeout(timer);
		timer = setTimeout(onIdle, idleMs);
	};
	try {
		arm();
		for (;;) {
			const { done, value } = await reader.read();
			if (done) return false;
			arm();
			for (const m of parser.push(decoder.decode(value, { stream: true }))) {
				const ev = toRunEvent(m);
				if (ev && on(ev)) return true;
			}
		}
	} finally {
		if (timer !== undefined) clearTimeout(timer);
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
	if (m.id === '' || !Number.isFinite(seq)) {
		return { type: 'error', error: new HelperError('http', `A ${m.event} event had no sequence number.`) };
	}
	if (m.event === 'end') {
		if (!isEndInfo(data)) {
			return { type: 'error', error: new HelperError('http', `The run's end event wasn't one HOPS knows: ${m.data}`) };
		}
		return { type: 'end', seq, ...data };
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
		randomBytes: (n) => globalThis.crypto.getRandomValues(new Uint8Array(n)),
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

export const findHelper = (opts?: FindOptions) => client().findHelper(opts);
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
