// Unit tests for the browser client of the HOPS helper. Every network call
// goes through a fake fetch; nothing here touches a real port.
import { describe, it, expect, vi } from 'vitest';
import {
	API_CODES,
	BROWSER_PROMPT_HINT,
	createHelperClient,
	HelperError,
	HELPER_ERROR_MESSAGES,
	HELPER_PORTS,
	type HelperClientDeps,
	type HelperErrorCode,
	type RunEvent
} from './client';
import { createTokenStore, tokenKey } from './store';
import { createHash, createHmac } from 'node:crypto';

const ORIGIN = 'http://hops.lan:8080';
const HTTPS_ORIGIN = 'https://hops.example';
const TID = '0123456789abcdef0123456789abcdef';
const CONN = { token: 'tok', tokenId: TID, port: 47821 };

/** The proof a real helper on `port` gives for `token` (as helper/internal/api ProofFor). */
function proofFor(token: string, port: number | string, challenge: string): string {
	const key = createHash('sha256').update(token).digest();
	return createHmac('sha256', key).update(`hops-helper-prove-v1 ${port} ${challenge}`).digest('hex');
}

type Route = (url: URL, init: RequestInit) => Response | Promise<Response>;

interface Call {
	url: URL;
	init: RequestInit;
}

function json(status: number, body: unknown): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { 'Content-Type': 'application/json' }
	});
}

function hello(extra: Record<string, unknown> = {}) {
	return {
		app: 'hops-helper',
		version: '3.2.0',
		os: 'linux',
		arch: 'amd64',
		connected: false,
		...extra
	};
}

function refused(message = 'Failed to fetch'): never {
	throw new TypeError(message);
}

/** A fetch that never answers until it is aborted (a held connection or a browser prompt). */
function hang(init: RequestInit): Promise<Response> {
	return new Promise((_, reject) => {
		const fail = () => reject(new DOMException('aborted', 'AbortError'));
		if (init.signal?.aborted) fail();
		init.signal?.addEventListener('abort', fail);
	});
}

const tick = (ms = 0) => new Promise((r) => setTimeout(r, ms));

/** A Storage stand-in backed by a Map; `fail` makes chosen methods throw. */
function memStorage(fail: { set?: boolean; remove?: boolean } = {}): Storage {
	const m = new Map<string, string>();
	return {
		get length() {
			return m.size;
		},
		clear: () => m.clear(),
		getItem: (k) => (m.has(k) ? (m.get(k) as string) : null),
		key: (i) => Array.from(m.keys())[i] ?? null,
		removeItem: (k) => {
			if (fail.remove) throw new DOMException('no', 'SecurityError');
			m.delete(k);
		},
		setItem: (k, v) => {
			if (fail.set) throw new DOMException('full', 'QuotaExceededError');
			m.set(k, String(v));
		}
	};
}

interface Setup {
	route: Route;
	origin?: string;
	storage?: Storage | (() => Storage);
	userAgent?: string;
	uaPlatform?: string;
	uaMobile?: boolean;
	maxTouchPoints?: number;
	permissionState?: PermissionState;
	promptWaitMs?: number;
	cspBlocked?: boolean;
	reconnectDelaysMs?: number[];
}

function setup(s: Setup) {
	const calls: Call[] = [];
	const storage = s.storage ?? memStorage();
	const fetchFn = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
		const url = new URL(String(input));
		calls.push({ url, init });
		if (init.signal?.aborted) throw new DOMException('aborted', 'AbortError');
		return s.route(url, init);
	});
	const deps: HelperClientDeps = {
		fetch: fetchFn as unknown as typeof fetch,
		origin: s.origin ?? ORIGIN,
		storage: typeof storage === 'function' ? storage : () => storage,
		userAgent: s.userAgent ?? 'Mozilla/5.0 (X11; Linux x86_64) Chrome/142.0',
		uaPlatform: s.uaPlatform,
		uaMobile: s.uaMobile,
		maxTouchPoints: s.maxTouchPoints ?? 0,
		queryPermission: async (name) => {
			if (s.permissionState && name === 'local-network-access') return s.permissionState;
			throw new TypeError(`unknown permission ${name}`);
		},
		watchViolations: (onBlocked) => {
			if (s.cspBlocked) queueMicrotask(() => onBlocked('http://127.0.0.1:47821/v1/hello'));
			return () => {};
		},
		helloTimeoutMs: 40,
		promptWaitMs: s.promptWaitMs ?? 150,
		listenCheckMs: 40,
		requestTimeoutMs: 60,
		streamIdleMs: 80,
		reconnectDelaysMs: s.reconnectDelaysMs ?? [0, 0, 0]
	};
	const client = createHelperClient(deps);
	const tokens = createTokenStore(deps.origin, deps.storage);
	const tokenedCalls = () => calls.filter((c) => header(c.init, 'X-HOPS-Helper-Token') !== null);
	return { client, calls, fetchFn, tokens, storage, deps, tokenedCalls };
}

/**
 * A helper on one port (nothing on the others). It holds the connection
 * `token` (with tokenId `tokenId`, default TID): prove answers for it, and
 * hello is connected when the request carries it. Routes are keyed
 * "METHOD /path".
 */
function helperOn(
	port: number,
	routes: Record<string, Route> = {},
	opts: { token?: string; tokenId?: string; helloExtra?: Record<string, unknown>; forgotten?: boolean } = {}
): Route {
	return (url, init) => {
		if (url.port !== String(port)) refused();
		const key = `${init.method ?? 'GET'} ${url.pathname}`;
		if (key === 'GET /v1/hello') {
			const t = header(init, 'X-HOPS-Helper-Token');
			const connected = !opts.forgotten && opts.token !== undefined && t === opts.token;
			return json(200, hello({ connected, ...(connected ? { account: 'jo' } : {}), ...opts.helloExtra }));
		}
		if (key === 'POST /v1/prove' && !routes[key]) {
			const q = JSON.parse(String(init.body));
			if (opts.token === undefined || q.tokenId !== (opts.tokenId ?? TID)) return json(404, { error: 'unknown-connection' });
			return json(200, { proof: proofFor(opts.token, port, q.challenge) });
		}
		const r = routes[key];
		if (!r) return json(404, { error: 'not-found' });
		return r(url, init);
	};
}

function header(init: RequestInit, name: string): string | null {
	return new Headers(init.headers).get(name);
}

async function rejection(p: Promise<unknown>): Promise<HelperError> {
	try {
		await p;
	} catch (e) {
		expect(e).toBeInstanceOf(HelperError);
		return e as HelperError;
	}
	throw new Error('expected a HelperError, but the call succeeded');
}

// ---- finding the helper ---------------------------------------------------------

describe('findHelper', () => {
	it('asks all three ports at once, in port order, without a token', async () => {
		const asked: number[] = [];
		const { client, calls, tokens } = setup({
			route: async (url, init) => {
				if (init.mode === 'no-cors') refused(); // the later "is anything listening?" check
				asked.push(Number(url.port));
				// Every port waits until all three have been asked: a one-by-one
				// scan would stall here until the time limit.
				while (asked.length < 3) await tick(1);
				refused();
			}
		});
		tokens.set(CONN);
		const r = await client.findHelper();
		expect(HELPER_PORTS).toEqual([47821, 47822, 47823]);
		expect(asked).toEqual([47821, 47822, 47823]);
		expect(r.state).toBe('not-found');
		expect(r.detail).toBeUndefined(); // no port timed out
		for (const c of calls) {
			expect(c.url.hostname).toBe('127.0.0.1');
			expect(c.url.protocol).toBe('http:');
			expect(c.url.pathname).toBe('/v1/hello');
			expect(header(c.init, 'X-HOPS-Helper-Token')).toBeNull();
		}
	});

	it('gives not-found when every port refuses (http page)', async () => {
		const { client } = setup({ route: () => refused() });
		const r = await client.findHelper();
		expect(r.state).toBe('not-found');
		expect(r.port).toBeUndefined();
		expect(r.promptPossible).toBeUndefined();
	});

	it('gives not-found, with a hint about blocking, on an https page with no blocking signal', async () => {
		// The browser can't tell us apart "nothing listening" from "refused"
		// here: both are a bare TypeError. See the client's comments.
		const { client } = setup({ origin: HTTPS_ORIGIN, route: () => refused() });
		const r = await client.findHelper();
		expect(r.state).toBe('not-found');
		expect(r.detail).toMatch(/browser/i);
	});

	it('gives blocked when the page security policy refused loopback', async () => {
		const { client } = setup({ route: () => refused(), cspBlocked: true });
		const r = await client.findHelper();
		expect(r.state).toBe('blocked');
		expect(r.detail).toMatch(/security policy/i);
	});

	it('gives blocked when local network access permission is denied', async () => {
		const { client } = setup({ route: () => refused(), permissionState: 'denied' });
		const r = await client.findHelper();
		expect(r.state).toBe('blocked');
		expect(r.detail).toMatch(/local network/i);
	});

	it('gives blocked on a Private Network Access rejection signature', async () => {
		const { client } = setup({ route: () => refused('Failed to fetch: blocked by Private Network Access checks') });
		expect((await client.findHelper()).state).toBe('blocked');
	});

	it('gives blocked on a mixed-content rejection from an https page', async () => {
		const { client } = setup({
			origin: HTTPS_ORIGIN,
			route: () =>
				refused("Mixed Content: The page was loaded over HTTPS, but requested an insecure resource 'http://127.0.0.1:47821/v1/hello'")
		});
		const r = await client.findHelper();
		expect(r.state).toBe('blocked');
		expect(r.detail).toMatch(/https/i);
	});

	it('blocked has its own message, different from not-found', () => {
		expect(HELPER_ERROR_MESSAGES.blocked).not.toBe(HELPER_ERROR_MESSAGES['not-found']);
		expect(new HelperError('blocked').message).toBe(HELPER_ERROR_MESSAGES.blocked);
	});

	it('prefers the helper on a later port to a wrong-app answer on an earlier one', async () => {
		const { client } = setup({
			route: (url) => {
				if (url.port === '47821') return new Response('<html>router</html>', { status: 200 });
				if (url.port === '47822') return json(200, hello());
				refused();
			}
		});
		const r = await client.findHelper();
		expect(r.state).toBe('found-not-connected');
		expect(r.port).toBe(47822);
	});

	it('picks the lowest-port helper when this browser has no connection', async () => {
		const { client } = setup({
			route: (url) => {
				if (url.port === '47821') refused();
				return json(200, hello());
			}
		});
		expect((await client.findHelper()).port).toBe(47822);
	});

	it('gives wrong-app when only other programs answer', async () => {
		const { client } = setup({
			route: (url, init) => {
				if (url.port === '47821') return new Response('<html>router</html>', { status: 200 });
				if (url.port === '47822') return json(200, { app: 'something-else' });
				// 47823: a server that sends no CORS headers: the cors fetch
				// fails, but a no-cors fetch gets an opaque answer.
				if (init.mode === 'no-cors') return new Response(null, { status: 200 });
				refused();
			}
		});
		const r = await client.findHelper();
		expect(r.state).toBe('wrong-app');
		expect(r.detail).toContain('47821');
		expect(r.detail).toContain('47822');
		expect(r.detail).toContain('47823');
	});

	it('a port that never answers is "didn\'t answer" under not-found, never wrong-app', async () => {
		const { client } = setup({
			route: (url, init) => (url.port === '47821' && init.mode !== 'no-cors' ? hang(init) : refused())
		});
		const onPrompt = vi.fn();
		const r = await client.findHelper({ onPrompt });
		expect(r.state).toBe('not-found');
		expect(r.detail).toContain("Something on port 47821 didn't answer.");
		// The other ports answered, so no browser question is holding them: no prompt wait.
		expect(r.promptPossible).toBeUndefined();
		expect(onPrompt).not.toHaveBeenCalled();
	});

	it('a connected browser whose helper may be behind a browser question: the call\'s error keeps the prompt flag', async () => {
		const storage = memStorage();
		storage.setItem(tokenKey(ORIGIN), JSON.stringify(CONN));
		const { client } = setup({ route: (_u, init) => hang(init), permissionState: 'prompt', storage });
		const e = await rejection(client.startRun('backup', 'd/t'));
		expect(e.code).toBe('not-found');
		expect(e.promptPossible).toBe(true);
		expect(e.wasConnected).toBe(true);
	});

	it('no connection kept: not-connected, never "was connected"', async () => {
		const { client } = setup({ route: () => refused() });
		const e = await rejection(client.startRun('backup', 'd/t'));
		expect(e.code).toBe('not-connected');
		expect(e.wasConnected).toBeUndefined();
	});

	it('a connected helper that stops answering mid-call: not-found, and it was connected', async () => {
		const storage = memStorage();
		storage.setItem(tokenKey(ORIGIN), JSON.stringify(CONN));
		let up = true;
		const { client } = setup({
			storage,
			route: (url, init) => (up ? helperOn(47821, { 'GET /v1/runs': () => json(200, []) }, { token: 'tok' })(url, init) : refused())
		});
		await client.activeRuns();
		up = false;
		const e = await rejection(client.startRun('backup', 'd/t'));
		expect(e.code).toBe('not-found');
		expect(e.wasConnected).toBe(true);
	});

	it('a silent port does not delay a helper found on another port beyond the hello limit', async () => {
		const { client } = setup({
			route: (url, init) => (url.port === '47821' ? hang(init) : url.port === '47822' ? json(200, hello()) : refused())
		});
		const r = await client.findHelper();
		expect(r).toMatchObject({ state: 'found-not-connected', port: 47822 });
	});

	it('flags a possible browser question when no port answers at all, and waits for it', async () => {
		const { client } = setup({ route: (_u, init) => hang(init), permissionState: 'prompt' });
		const onPrompt = vi.fn();
		const r = await client.findHelper({ onPrompt });
		expect(onPrompt).toHaveBeenCalledTimes(1);
		expect(r.state).toBe('not-found');
		expect(r.promptPossible).toBe(true);
		expect(r.detail).toContain("Something on ports 47821, 47822, 47823 didn't answer.");
		expect(BROWSER_PROMPT_HINT).toBe(
			'Your browser may be asking whether HOPS can reach programs on this computer. Choose Allow.'
		);
	});

	it('finds the helper once the person answers the browser question', async () => {
		let allowed = false;
		setTimeout(() => (allowed = true), 80); // after the hello limit, inside the prompt wait
		const { client } = setup({
			route: async (url, init) => {
				while (!allowed) {
					if (init.signal?.aborted) throw new DOMException('aborted', 'AbortError');
					await tick(5);
				}
				return url.port === '47821' ? json(200, hello()) : refused();
			}
		});
		const onPrompt = vi.fn();
		const r = await client.findHelper({ onPrompt });
		expect(onPrompt).toHaveBeenCalled();
		expect(r).toMatchObject({ state: 'found-not-connected', port: 47821 });
	});

	it('after the browser question is answered, a hung port does not hold the result for the whole wait', async () => {
		let allowed = false;
		setTimeout(() => (allowed = true), 60);
		const { client } = setup({
			promptWaitMs: 5000,
			route: async (url, init) => {
				while (!allowed) {
					if (init.signal?.aborted) throw new DOMException('aborted', 'AbortError');
					await tick(5);
				}
				if (url.port === '47821') return json(200, hello());
				if (url.port === '47822') return hang(init); // a program that never answers
				refused();
			}
		});
		const started = Date.now();
		const r = await client.findHelper({ onPrompt: () => {} });
		expect(r).toMatchObject({ state: 'found-not-connected', port: 47821 });
		expect(Date.now() - started).toBeLessThan(2500); // not the 5 s prompt wait
	});

	it('does not wait for a prompt when local network access is already granted', async () => {
		const { client } = setup({ route: (_u, init) => hang(init), permissionState: 'granted' });
		const onPrompt = vi.fn();
		const r = await client.findHelper({ onPrompt });
		expect(onPrompt).not.toHaveBeenCalled();
		expect(r.state).toBe('not-found');
		expect(r.promptPossible).toBeUndefined();
	});

	it('gives found-not-connected with no stored connection, sending no token and no prove', async () => {
		const { client, tokenedCalls, calls } = setup({ route: helperOn(47821) });
		const r = await client.findHelper();
		expect(r).toMatchObject({ state: 'found-not-connected', port: 47821 });
		expect(tokenedCalls()).toHaveLength(0);
		expect(calls.some((c) => c.url.pathname === '/v1/prove')).toBe(false);
	});

	it('sends the token only after the helper proves it holds it', async () => {
		const { client, tokens, tokenedCalls, calls } = setup({ route: helperOn(47821, {}, { token: 'tok' }) });
		tokens.set(CONN);
		const r = await client.findHelper();
		expect(r.state).toBe('connected');
		expect(r.hello?.account).toBe('jo');
		const prove = calls.find((c) => c.url.pathname === '/v1/prove')!;
		expect(header(prove.init, 'X-HOPS-Helper-Token')).toBeNull();
		const q = JSON.parse(String(prove.init.body));
		expect(q.tokenId).toBe(TID);
		expect(q.challenge).toMatch(/^[0-9a-f]{64}$/);
		expect(String(prove.init.body)).not.toContain('tok"');
		const t = tokenedCalls();
		expect(t).toHaveLength(1);
		expect(t[0].url.port).toBe('47821');
		expect(t[0].url.pathname).toBe('/v1/hello');
		expect(calls.indexOf(t[0])).toBeGreaterThan(calls.indexOf(prove));
	});

	it('uses a fresh challenge each time', async () => {
		const { client, tokens, calls } = setup({ route: helperOn(47821, {}, { token: 'tok' }) });
		tokens.set(CONN);
		await client.findHelper();
		await client.findHelper();
		const ch = calls.filter((c) => c.url.pathname === '/v1/prove').map((c) => JSON.parse(String(c.init.body)).challenge);
		expect(ch).toHaveLength(2);
		expect(ch[0]).not.toBe(ch[1]);
	});

	it('never sends the token to other programs on the helper ports', async () => {
		const { client, tokens, tokenedCalls } = setup({
			route: (url, init) => {
				if (url.port === '47821') return json(200, { app: 'logger' });
				if (url.port === '47823') return new Response('hi', { status: 200 });
				return helperOn(47822, {}, { token: 'tok' })(url, init);
			}
		});
		tokens.set({ ...CONN, port: 47822 });
		expect((await client.findHelper()).state).toBe('connected');
		expect(tokenedCalls().map((c) => c.url.port)).toEqual(['47822']);
	});

	it('an impersonator that answers like the helper but cannot prove it gets no token', async () => {
		const { client, tokens, tokenedCalls } = setup({
			route: helperOn(47821, { 'POST /v1/prove': () => json(200, { proof: 'f'.repeat(64) }) }, { token: 'tok' })
		});
		tokens.set(CONN);
		const r = await client.findHelper();
		expect(r.state).toBe('unverified-helper');
		expect(r.port).toBe(47821);
		expect(r.detail).toMatch(/couldn't prove/);
		expect(tokenedCalls()).toHaveLength(0);
		expect(tokens.get()).toEqual(CONN);
	});

	it('a program relaying the challenge to the real helper on another port gets no token', async () => {
		const { client, tokens, tokenedCalls } = setup({
			route: (url, init) => {
				if (url.port === '47821' && url.pathname === '/v1/prove') {
					const q = JSON.parse(String(init.body));
					return json(200, { proof: proofFor('tok', 47822, q.challenge) }); // the real helper's answer, for its port
				}
				if (url.port === '47821') return json(200, hello());
				refused();
			}
		});
		tokens.set(CONN);
		expect((await client.findHelper()).state).toBe('unverified-helper');
		expect(tokenedCalls()).toHaveLength(0);
	});

	it('asks the kept port first, over a lower-port helper', async () => {
		const { client, tokens, calls } = setup({
			route: (url, init) => {
				if (url.port === '47821') return helperOn(47821, {}, { token: 'other', tokenId: 'f'.repeat(32) })(url, init);
				if (url.port === '47822') return helperOn(47822, {}, { token: 'tok' })(url, init);
				refused();
			}
		});
		tokens.set({ ...CONN, port: 47822 });
		const r = await client.findHelper();
		expect(r).toMatchObject({ state: 'connected', port: 47822 });
		expect(calls.filter((c) => c.url.pathname === '/v1/prove').map((c) => c.url.port)).toEqual(['47822']);
	});

	it('follows the helper to a new port once it proves itself there, and remembers the port', async () => {
		const { client, tokens, tokenedCalls } = setup({ route: helperOn(47822, {}, { token: 'tok' }) });
		tokens.set(CONN); // given on 47821
		const r = await client.findHelper();
		expect(r).toMatchObject({ state: 'connected', port: 47822 });
		expect(tokenedCalls().map((c) => c.url.port)).toEqual(['47822']);
		expect(tokens.get()).toEqual({ ...CONN, port: 47822 });
	});

	it('forgets a connection no helper knows (e.g. reinstalled), sending no token', async () => {
		const { client, tokens, tokenedCalls } = setup({ route: helperOn(47821, {}, { token: 'tok', tokenId: 'e'.repeat(32) }) });
		tokens.set(CONN);
		const r = await client.findHelper();
		expect(r.state).toBe('found-not-connected');
		expect(r.detail).toMatch(/doesn't know this browser any more/);
		expect(tokenedCalls()).toHaveLength(0);
		expect(tokens.get()).toBeNull();
	});

	it('clears a proven token that hello no longer accepts', async () => {
		const { client, tokens } = setup({ route: helperOn(47821, {}, { token: 'tok', forgotten: true }) });
		tokens.set(CONN);
		expect((await client.findHelper()).state).toBe('found-not-connected');
		expect(tokens.get()).toBeNull();
	});

	it('keeps the connection and says why when the helper could not be checked', async () => {
		const { client, tokens, tokenedCalls } = setup({
			route: helperOn(
				47821,
				{ 'POST /v1/prove': () => json(429, { error: 'rate-limited', reason: 'Too many checks.' }) },
				{ token: 'tok' }
			)
		});
		tokens.set(CONN);
		const r = await client.findHelper();
		expect(r.state).toBe('found-not-connected');
		expect(r.detail).toContain('Too many checks.');
		expect(tokens.get()).toEqual(CONN);
		expect(tokenedCalls()).toHaveLength(0);
	});

	it('gives helper-outdated for a helper with no prove step', async () => {
		const { client, tokens } = setup({
			route: helperOn(47821, { 'POST /v1/prove': () => json(404, { error: 'not-found' }) }, { token: 'tok' })
		});
		tokens.set(CONN);
		expect((await client.findHelper()).state).toBe('helper-outdated');
	});

	it('gives helper-outdated, not wrong-app, for a hello too old for this HOPS', async () => {
		const { client } = setup({
			route: (url) => (url.port === '47821' ? json(200, { app: 'hops-helper', version: '0.1' }) : refused())
		});
		const r = await client.findHelper();
		expect(r.state).toBe('helper-outdated');
		expect(r.detail).toContain('0.1');
	});

	it('passes on a settings problem the helper reports', async () => {
		const { client, tokens } = setup({
			route: helperOn(47821, {}, { token: 'tok', helloExtra: { problem: 'settings were damaged and reset' } })
		});
		tokens.set(CONN);
		const r = await client.findHelper();
		expect(r.state).toBe('connected');
		expect(r.detail).toContain('settings were damaged and reset');
	});

	it('shares one scan between calls made at the same time', async () => {
		const { client, calls } = setup({ route: helperOn(47821) });
		const prompts = vi.fn();
		const [a, b] = await Promise.all([client.findHelper(), client.findHelper({ onPrompt: prompts })]);
		expect(a).toBe(b);
		expect(calls.filter((c) => c.url.pathname === '/v1/hello')).toHaveLength(3);
	});

	it('gives unsupported-os on macOS (userAgentData) without probing', async () => {
		const { client, fetchFn } = setup({ route: helperOn(47821), uaPlatform: 'macOS' });
		expect((await client.findHelper()).state).toBe('unsupported-os');
		expect(fetchFn).not.toHaveBeenCalled();
	});

	it('gives unsupported-os on macOS (user agent string)', async () => {
		const { client } = setup({
			route: helperOn(47821),
			userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15'
		});
		expect((await client.findHelper()).state).toBe('unsupported-os');
	});

	it('gives unsupported-device on an iPad, whose user agent says Macintosh', async () => {
		const { client, fetchFn } = setup({
			route: helperOn(47821),
			userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15',
			maxTouchPoints: 5
		});
		expect((await client.findHelper()).state).toBe('unsupported-device');
		expect(fetchFn).not.toHaveBeenCalled();
	});

	it('a Mac with no touch (maxTouchPoints 0 or 1) stays unsupported-os', async () => {
		for (const maxTouchPoints of [0, 1]) {
			const { client } = setup({
				route: helperOn(47821),
				userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15',
				maxTouchPoints
			});
			expect((await client.findHelper()).state).toBe('unsupported-os');
		}
	});

	it('gives unsupported-device on phones', async () => {
		for (const s of [
			{ userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15', maxTouchPoints: 5 },
			{ userAgent: 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 Chrome/142.0 Mobile', maxTouchPoints: 5 },
			{ userAgent: 'x', uaPlatform: 'Android', uaMobile: true, maxTouchPoints: 5 }
		]) {
			const { client, fetchFn } = setup({ route: helperOn(47821), ...s });
			expect((await client.findHelper()).state).toBe('unsupported-device');
			expect(fetchFn).not.toHaveBeenCalled();
		}
	});

	it('a Windows or Linux touch-screen laptop is still looked for', async () => {
		const { client } = setup({
			route: helperOn(47821),
			userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/142.0',
			uaPlatform: 'Windows',
			uaMobile: false,
			maxTouchPoints: 10
		});
		expect((await client.findHelper()).state).toBe('found-not-connected');
	});

	it('rejects with storage-unavailable when this browser blocks storage, never "not connected"', async () => {
		const { client } = setup({
			route: helperOn(47821),
			storage: () => {
				throw new DOMException('denied', 'SecurityError');
			}
		});
		expect((await rejection(client.findHelper())).code).toBe('storage-unavailable');
	});
});

// ---- connecting --------------------------------------------------------------------

describe('connect and disconnect', () => {
	it('pairs and keeps the token with its tokenId and port for this HOPS address', async () => {
		const st = memStorage();
		const { client, tokens } = setup({
			storage: st,
			route: helperOn(
				47822,
				{ 'POST /v1/pair': () => json(200, { token: 'new-token', tokenId: TID }) },
				{ token: 'new-token' }
			)
		});
		await client.connect();
		expect(tokens.get()).toEqual({ token: 'new-token', tokenId: TID, port: 47822 });
		expect(JSON.parse(st.getItem(tokenKey(ORIGIN)) as string).token).toBe('new-token');
		expect((await client.findHelper()).state).toBe('connected');
	});

	it('a pair answer with no tokenId is helper-outdated, and nothing is kept', async () => {
		const { client, tokens } = setup({
			route: helperOn(47821, { 'POST /v1/pair': () => json(200, { token: 'new-token' }) })
		});
		expect((await rejection(client.connect())).code).toBe('helper-outdated');
		expect(tokens.get()).toBeNull();
	});

	it('will not connect to a helper that failed to prove itself', async () => {
		const pair = vi.fn(() => json(200, { token: 't', tokenId: TID }));
		const { client, tokens } = setup({
			route: helperOn(47821, { 'POST /v1/prove': () => json(200, { proof: '0'.repeat(64) }), 'POST /v1/pair': pair }, { token: 'tok' })
		});
		tokens.set(CONN);
		expect((await rejection(client.connect())).code).toBe('unverified-helper');
		expect(pair).not.toHaveBeenCalled();
	});

	it('disconnect says the helper may still list this address when it could not be checked', async () => {
		const { client, tokens } = setup({
			route: helperOn(47821, { 'POST /v1/prove': () => json(429, { error: 'rate-limited' }) }, { token: 'tok' })
		});
		tokens.set(CONN);
		const e = await rejection(client.disconnect());
		expect(e.code).toBe('not-connected');
		expect(e.reason).toMatch(/may still list this HOPS address/);
		expect(tokens.get()).toBeNull();
	});

	it('disconnect from a helper that moved port tells it at its new port', async () => {
		let unpaired = '';
		const { client, tokens } = setup({
			route: helperOn(
				47823,
				{
					'POST /v1/unpair': (u, init) => {
						unpaired = `${u.port} ${header(init, 'X-HOPS-Helper-Token')}`;
						return new Response(null, { status: 204 });
					}
				},
				{ token: 'tok' }
			)
		});
		tokens.set(CONN); // given on 47821
		await client.disconnect();
		expect(unpaired).toBe('47823 tok');
		expect(tokens.get()).toBeNull();
	});

	it('gives denied when Deny is chosen', async () => {
		const { client, tokens } = setup({
			route: helperOn(47821, { 'POST /v1/pair': () => json(403, { error: 'denied' }) })
		});
		expect((await rejection(client.connect())).code).toBe('denied');
		expect(tokens.get()).toBeNull();
	});

	it('gives busy with the helper reason', async () => {
		const { client } = setup({
			route: helperOn(47821, {
				'POST /v1/pair': () => json(409, { error: 'busy', reason: 'A HOPS helper window is already open.' })
			})
		});
		const e = await rejection(client.connect());
		expect(e.code).toBe('busy');
		expect(e.reason).toBe('A HOPS helper window is already open.');
	});

	it('gives the find state when there is no helper to connect to', async () => {
		const { client } = setup({ route: () => refused() });
		expect((await rejection(client.connect())).code).toBe('not-found');
	});

	it('checks storage can be written before anyone is asked to Allow', async () => {
		const pair = vi.fn(() => json(200, { token: 't' }));
		const { client } = setup({
			storage: memStorage({ set: true }), // reads work, writes throw (a full quota)
			route: helperOn(47821, { 'POST /v1/pair': pair })
		});
		expect((await rejection(client.connect())).code).toBe('storage-unavailable');
		expect(pair).not.toHaveBeenCalled();
	});

	it('disconnect unpairs with the token and forgets it', async () => {
		let sent: string | null = null;
		const { client, tokens } = setup({
			route: helperOn(
				47821,
				{
					'POST /v1/unpair': (_u, init) => {
						sent = header(init, 'X-HOPS-Helper-Token');
						return new Response(null, { status: 204 });
					}
				},
				{ token: 'tok' }
			)
		});
		tokens.set(CONN);
		await client.disconnect();
		expect(sent).toBe('tok');
		expect(tokens.get()).toBeNull();
	});

	it.each([401, 403])('disconnect counts a %i from unpair as done', async (status) => {
		const { client, tokens } = setup({
			route: helperOn(47821, { 'POST /v1/unpair': () => json(status, { error: 'not-connected' }) }, { token: 'tok' })
		});
		tokens.set(CONN);
		await client.disconnect();
		expect(tokens.get()).toBeNull();
	});

	it('disconnect forgets the token but says so when the helper could not be told', async () => {
		const { client, tokens } = setup({ route: () => refused() });
		tokens.set(CONN);
		const e = await rejection(client.disconnect());
		expect(e.code).toBe('not-found');
		expect(e.connectionForgotten).toBe(true);
		expect(tokens.get()).toBeNull();
	});

	it('disconnect reports both problems when the browser also cannot forget', async () => {
		const st = memStorage({ remove: true });
		st.setItem(tokenKey(ORIGIN), JSON.stringify(CONN));
		const { client } = setup({ storage: st, route: () => refused() });
		const e = await rejection(client.disconnect());
		expect(e.code).toBe('not-found');
		expect(e.reason).toContain("couldn't forget the connection");
		expect(e.connectionForgotten).toBe(false);
	});

	it('disconnect that only could not forget says so as a fact, not by its wording', async () => {
		const st = memStorage({ remove: true });
		st.setItem(tokenKey(ORIGIN), JSON.stringify(CONN));
		const { client } = setup({
			storage: st,
			route: helperOn(47821, { 'POST /v1/unpair': () => new Response(null, { status: 204 }) }, { token: 'tok' })
		});
		const e = await rejection(client.disconnect());
		expect(e.code).toBe('storage-unavailable');
		expect(e.connectionForgotten).toBe(false);
	});
});

// ---- authed calls --------------------------------------------------------------------

describe('authed calls', () => {
	function connected(routes: Record<string, Route>) {
		const s = setup({ route: helperOn(47821, routes, { token: 'tok' }) });
		s.tokens.set(CONN);
		return s;
	}

	it('lists actions with the token header', async () => {
		const listing = { folder: '/home/jo/HOPS actions', actions: [{ name: 'backup', file: 'backup.sh' }], ignored: [] };
		const { client, calls } = connected({ 'GET /v1/actions': () => json(200, listing) });
		expect(await client.listActions()).toEqual(listing);
		const c = calls.find((c) => c.url.pathname === '/v1/actions')!;
		expect(header(c.init, 'X-HOPS-Helper-Token')).toBe('tok');
		expect(c.url.port).toBe('47821');
	});

	it('passes a folderError through, never as an empty list that looks fine', async () => {
		const listing = { folder: '/gone', actions: [], ignored: [], folderError: 'The folder /gone is missing' };
		const { client } = connected({ 'GET /v1/actions': () => json(200, listing) });
		expect((await client.listActions()).folderError).toBe('The folder /gone is missing');
	});

	it('a 401 clears the stored token; finding again gives found-not-connected', async () => {
		const { client, tokens } = connected({ 'GET /v1/actions': () => json(401, { error: 'not-connected' }) });
		expect((await rejection(client.listActions())).code).toBe('not-connected');
		expect(tokens.get()).toBeNull();
		expect((await client.findHelper()).state).toBe('found-not-connected');
	});

	it('a 403 origin-not-allowed clears the stored token too', async () => {
		const { client, tokens } = connected({ 'GET /v1/actions': () => json(403, { error: 'origin-not-allowed' }) });
		expect((await rejection(client.listActions())).code).toBe('origin-not-allowed');
		expect(tokens.get()).toBeNull();
	});

	it.each(API_CODES)('maps the helper error %s to its own code, keeping the reason', async (code) => {
		const { client } = connected({ 'GET /v1/actions': () => json(409, { error: code, reason: `why ${code}` }) });
		const e = await rejection(client.listActions());
		expect(e.code).toBe(code);
		expect(e.reason).toBe(`why ${code}`);
		expect(e.status).toBe(409);
	});

	it('gives not-connected without asking the helper when no token is kept', async () => {
		const { client, tokens, calls } = connected({});
		tokens.clear();
		expect((await rejection(client.listActions())).code).toBe('not-connected');
		expect(calls.some((c) => c.url.pathname === '/v1/actions')).toBe(false);
	});

	it('a malformed listing is an http error, not an empty list', async () => {
		const { client } = connected({ 'GET /v1/actions': () => json(200, { folder: 'x' }) });
		expect((await rejection(client.listActions())).code).toBe('http');
	});

	it("maps the helper's route 404 to http, not to the not-found state", async () => {
		const { client } = connected({ 'GET /v1/actions': () => json(404, { error: 'not-found' }) });
		expect((await rejection(client.listActions())).code).toBe('http');
	});

	it('a helper that stops answering gives not-found and is looked for again next time', async () => {
		let up = true;
		const s = setup({
			route: (url, init) => {
				if (!up) refused();
				return helperOn(47821, { 'GET /v1/actions': () => json(200, { folder: 'f', actions: [], ignored: [] }) }, { token: 'tok' })(url, init);
			}
		});
		s.tokens.set(CONN);
		await s.client.listActions();
		up = false;
		expect((await rejection(s.client.listActions())).code).toBe('not-found');
		expect(s.tokens.get()).toEqual(CONN); // a lost helper is not a lost connection
	});

	it('a startRun with no answer in time is no-answer, saying the script may have started', async () => {
		const { client } = connected({ 'POST /v1/runs': (_u, init) => hang(init) });
		const e = await rejection(client.startRun('backup', 'd/t'));
		expect(e.code).toBe('no-answer');
		expect(e.reason).toMatch(/may have started/);
	});

	it('chooseFolder returns the folder, or cancelled, or own-folder with its reason', async () => {
		let answer: Response = json(200, { folder: '/home/jo/acts' });
		const { client } = connected({ 'POST /v1/folder/choose': () => answer });
		expect(await client.chooseFolder()).toEqual({ folder: '/home/jo/acts' });
		answer = json(409, { error: 'cancelled' });
		expect((await rejection(client.chooseFolder())).code).toBe('cancelled');
		answer = json(409, { error: 'own-folder', reason: "That's the helper's own settings folder — choose another." });
		const e = await rejection(client.chooseFolder());
		expect(e.code).toBe('own-folder');
		expect(e.reason).toContain('own settings folder');
	});

	it('openFolder succeeds on 204 and reports no-folder', async () => {
		let answer: Response = new Response(null, { status: 204 });
		const { client } = connected({ 'POST /v1/folder/open': () => answer });
		await client.openFolder();
		answer = json(409, { error: 'no-folder', reason: 'No HOPS actions folder is set.' });
		expect((await rejection(client.openFolder())).code).toBe('no-folder');
	});

	it('startRun sends action, tileKey and stopAfterSeconds', async () => {
		let body: unknown;
		const { client } = connected({
			'POST /v1/runs': (_u, init) => {
				body = JSON.parse(String(init.body));
				return json(200, { runId: 'r1', existing: true });
			}
		});
		expect(await client.startRun('backup', 'dash/tile', 600)).toEqual({ runId: 'r1', existing: true });
		expect(body).toEqual({ action: 'backup', tileKey: 'dash/tile', stopAfterSeconds: 600 });
		await client.startRun('backup', 'dash/tile');
		expect(body).toEqual({ action: 'backup', tileKey: 'dash/tile' });
	});

	it('activeRuns and stopRun', async () => {
		const runs = [
			{ runId: 'r1', tileKey: 'd/t', action: 'a', startedAt: '2026-11-09T10:00:00Z', state: 'running' },
			{
				runId: 'r2', tileKey: 'd/u', action: 'b', startedAt: '2026-11-09T10:00:00Z', state: 'failed',
				end: { status: 'failed', exitCode: 2, durationMs: 9 }
			}
		];
		let stopped = '';
		const { client } = connected({
			'GET /v1/runs': () => json(200, runs),
			'POST /v1/runs/r%201/stop': (u) => {
				stopped = u.pathname;
				return new Response(null, { status: 204 });
			}
		});
		expect(await client.activeRuns()).toEqual(runs);
		await client.stopRun('r 1');
		expect(stopped).toBe('/v1/runs/r%201/stop');
	});

	it.each([
		['no tileKey', { runId: 'r1', action: 'a', startedAt: 'x', state: 'running' }],
		['no runId', { tileKey: 'd/t', action: 'a', startedAt: 'x', state: 'running' }],
		['an unknown state', { runId: 'r1', tileKey: 'd/t', action: 'a', startedAt: 'x', state: 'paused' }],
		['an unknown end status', { runId: 'r1', tileKey: 'd/t', action: 'a', startedAt: 'x', state: 'failed', end: { status: 'odd', durationMs: 1 } }]
	])('activeRuns refuses a run with %s rather than miss it quietly', async (_name, run) => {
		const { client } = connected({ 'GET /v1/runs': () => json(200, [run]) });
		expect((await rejection(client.activeRuns())).code).toBe('http');
	});

	it('stopRun on an expired run gives no-such-run', async () => {
		const { client } = connected({ 'POST /v1/runs/x/stop': () => json(404, { error: 'no-such-run' }) });
		expect((await rejection(client.stopRun('x'))).code).toBe('no-such-run');
	});
});

// ---- streaming -------------------------------------------------------------------------

/** A Response whose body arrives in the given chunks, then closes. */
function sse(chunks: string[], status = 200): Response {
	const enc = new TextEncoder();
	const body = new ReadableStream<Uint8Array>({
		start(c) {
			for (const ch of chunks) c.enqueue(enc.encode(ch));
			c.close();
		}
	});
	return new Response(body, { status, headers: { 'Content-Type': 'text/event-stream' } });
}

/** A Response that sends the chunks, then (optionally) fails or stays open until aborted. */
function sseThen(chunks: string[], init: RequestInit, then: 'error' | 'hang'): Response {
	const enc = new TextEncoder();
	const body = new ReadableStream<Uint8Array>({
		start(c) {
			for (const ch of chunks) c.enqueue(enc.encode(ch));
			if (then === 'error') setTimeout(() => c.error(new TypeError('network error')), 5);
			init.signal?.addEventListener('abort', () => c.error(new DOMException('aborted', 'AbortError')));
		}
	});
	return new Response(body, { status: 200 });
}

const ev = (id: number, event: string, data: string) => `id: ${id}\nevent: ${event}\ndata: ${data}\n\n`;
const out = (id: number, line: string) => ev(id, 'out', JSON.stringify({ line }));
const end = (id: number, status = 'finished') => ev(id, 'end', JSON.stringify({ status, exitCode: 0, durationMs: 5 }));

function collect(client: ReturnType<typeof createHelperClient>, runId: string, handler?: (e: RunEvent) => void) {
	const events: RunEvent[] = [];
	let done!: () => void;
	const finished = new Promise<void>((r) => (done = r));
	const stop = client.streamRun(runId, (e) => {
		events.push(e);
		if (e.type === 'end' || e.type === 'error') done();
		handler?.(e);
	});
	return { events, finished, stop };
}

const seqs = (events: RunEvent[]) => events.map((e) => ('seq' in e ? e.seq : e.error.code));

describe('streamRun', () => {
	function streaming(stream: Route, reconnectDelaysMs?: number[]) {
		const s = setup({
			route: helperOn(47821, { 'GET /v1/runs/r1/stream': stream }, { token: 'tok' }),
			reconnectDelaysMs
		});
		s.tokens.set(CONN);
		const streamCalls = () => s.calls.filter((c) => c.url.pathname.endsWith('/stream'));
		return { ...s, streamCalls };
	}

	it('gives replay, then live, then end, across awkward chunk splits', async () => {
		const { client, streamCalls } = streaming(() =>
			sse([
				'id: 1\nevent: out\ndata: {"line":"replayed one"}\n\n',
				'id: 2\r\nevent: err\r\ndata: {"line":"replayed two"}\r',
				'\n\r\n: ping\n\nid: 3\nevent: o',
				'ut\ndata: {"line":"live ✓"}\n',
				'\nid: 4\nevent: end\ndata: {"status":"failed","exitCode":3,"durationMs":1200}\n\n'
			])
		);
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(events).toEqual([
			{ type: 'out', seq: 1, line: 'replayed one' },
			{ type: 'err', seq: 2, line: 'replayed two' },
			{ type: 'out', seq: 3, line: 'live ✓' },
			{ type: 'end', seq: 4, status: 'failed', exitCode: 3, durationMs: 1200 }
		]);
		const c = streamCalls()[0];
		expect(header(c.init, 'X-HOPS-Helper-Token')).toBe('tok');
		expect(header(c.init, 'Last-Event-ID')).toBeNull();
	});

	it('reconnects with Last-Event-ID when the stream ends with no end event, with no repeats', async () => {
		const lastIds: (string | null)[] = [];
		const { client } = streaming((_u, init) => {
			lastIds.push(header(init, 'Last-Event-ID'));
			if (lastIds.length === 1) return sse([out(1, 'a'), out(2, 'b')]);
			return sse([out(2, 'b'), end(3)]); // a repeat the client must drop
		});
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(lastIds).toEqual([null, '2']);
		expect(seqs(events)).toEqual([1, 2, 3]);
	});

	it('resumes from Last-Event-ID after the stream errors mid-read', async () => {
		const lastIds: (string | null)[] = [];
		const { client } = streaming((_u, init) => {
			lastIds.push(header(init, 'Last-Event-ID'));
			return lastIds.length === 1 ? sseThen([out(1, 'a')], init, 'error') : sse([out(2, 'b'), end(3)]);
		});
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(lastIds).toEqual([null, '1']);
		expect(seqs(events)).toEqual([1, 2, 3]);
	});

	it('drops and picks up again a stream that goes quiet (no pings)', async () => {
		const lastIds: (string | null)[] = [];
		const { client } = streaming((_u, init) => {
			lastIds.push(header(init, 'Last-Event-ID'));
			return lastIds.length === 1 ? sseThen([out(1, 'a')], init, 'hang') : sse([end(2)]);
		});
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(lastIds).toEqual([null, '1']);
		expect(seqs(events)).toEqual([1, 2]);
	});

	it('resets the reconnect count whenever an event arrives', async () => {
		let n = 0;
		const { client, streamCalls } = streaming(() => {
			n++;
			if (n === 1) return sse([out(1, 'a')]);
			if (n === 2) return sse([out(2, 'b')]);
			refused();
		});
		const { events, finished } = collect(client, 'r1');
		await finished;
		// two progressing streams, then three failed reconnects + the one that gives up
		expect(streamCalls()).toHaveLength(5);
		expect(seqs(events)).toEqual([1, 2, 'stream-lost']);
	});

	it('gives a no-such-run error when the run has expired', async () => {
		const { client } = streaming(() => json(404, { error: 'no-such-run' }));
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(seqs(events)).toEqual(['no-such-run']);
	});

	it('gives stream-lost after repeated failures to reach the helper', async () => {
		const { client, streamCalls } = streaming(() => refused());
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(seqs(events)).toEqual(['stream-lost']);
		expect(streamCalls()).toHaveLength(4); // first try + three reconnects
	});

	it('a 401 on the stream clears the token and gives not-connected', async () => {
		const { client, tokens } = streaming(() => json(401, { error: 'not-connected' }));
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(seqs(events)).toEqual(['not-connected']);
		expect(tokens.get()).toBeNull();
	});

	it('an end repeated by the helper (seq not new) is still given, once', async () => {
		let n = 0;
		const { client } = streaming(() => (++n === 1 ? sse([out(1, 'a'), out(2, 'b')]) : sse([end(2)])));
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(events.map((e) => e.type)).toEqual(['out', 'out', 'end']);
	});

	it('an onEvent that throws on end is reported, and never causes a reconnect', async () => {
		const { client, streamCalls } = streaming(() => sse([out(1, 'a'), end(2)]));
		const events: RunEvent[] = [];
		client.streamRun('r1', (e) => {
			events.push(e);
			if (e.type === 'end') throw new Error('render bug');
		});
		await vi.waitFor(() => expect(events.at(-1)?.type).toBe('error'));
		await tick(30);
		expect(seqs(events)).toEqual([1, 2, 'display-failed']);
		const last = events.at(-1)!;
		expect(last.type === 'error' && last.error.reason).toBe('render bug');
		expect(streamCalls()).toHaveLength(1);
	});

	it('an onEvent that throws on a line stops the stream and reports it', async () => {
		const { client, streamCalls } = streaming(() => sse([out(1, 'a'), out(2, 'b'), end(3)]));
		const events: RunEvent[] = [];
		client.streamRun('r1', (e) => {
			events.push(e);
			if (e.type === 'out') throw new Error('boom');
		});
		await tick(30);
		expect(seqs(events)).toEqual([1, 'display-failed']);
		expect(streamCalls()).toHaveLength(1);
	});

	it('skips unknown event kinds, so a newer helper can add some', async () => {
		const { client } = streaming(() => sse([ev(1, 'progress', '{"pct":5}'), out(2, 'a'), end(3)]));
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(seqs(events)).toEqual([2, 3]);
	});

	it.each([
		['invalid JSON', ev(1, 'out', '{nope')],
		['no id', 'event: out\ndata: {"line":"a"}\n\n'],
		['an unknown end status', ev(1, 'end', '{"status":"vanished","durationMs":1}')]
	])('an event with %s ends the stream with an http error', async (_name, text) => {
		const { client, streamCalls } = streaming(() => sse([text]));
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(seqs(events)).toEqual(['http']);
		await tick(20);
		expect(streamCalls()).toHaveLength(1);
	});

	it('stops delivering events once cancelled', async () => {
		let push!: (s: string) => void;
		let aborted = false;
		const { client } = streaming((_u, init) => {
			const enc = new TextEncoder();
			init.signal?.addEventListener('abort', () => (aborted = true));
			const body = new ReadableStream<Uint8Array>({
				start(c) {
					push = (s) => c.enqueue(enc.encode(s));
					init.signal?.addEventListener('abort', () => c.error(new DOMException('aborted', 'AbortError')));
				}
			});
			return new Response(body, { status: 200 });
		});
		const events: RunEvent[] = [];
		const stop = client.streamRun('r1', (e) => events.push(e));
		await vi.waitFor(() => expect(push).toBeDefined());
		push(out(1, 'a'));
		await vi.waitFor(() => expect(events).toHaveLength(1));
		stop();
		expect(aborted).toBe(true);
		await tick(10);
		expect(events).toHaveLength(1);
	});

	it('a stream whose headers never come is dropped after the idle limit and picked up again', async () => {
		let n = 0;
		const { client, streamCalls } = streaming((_u, init) => (++n === 1 ? hang(init) : sse([end(1)])));
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(seqs(events)).toEqual([1]);
		expect(streamCalls()).toHaveLength(2);
	});

	it('stop() while waiting to reconnect: no more requests, no events', async () => {
		let first!: () => void;
		const firstTry = new Promise<void>((r) => (first = r));
		const { client, streamCalls } = streaming(() => {
			first();
			refused();
		}, [40, 40]);
		const events: RunEvent[] = [];
		const stop = client.streamRun('r1', (e) => events.push(e));
		await firstTry;
		await tick(5); // now inside the 40 ms wait
		stop();
		await tick(120);
		expect(streamCalls()).toHaveLength(1);
		expect(events).toHaveLength(0);
	});

	it('stop() while still finding the helper: no stream request, no events', async () => {
		const s = setup({
			route: async (url, init) => {
				await tick(20);
				return helperOn(47821, { 'GET /v1/runs/r1/stream': () => sse([end(1)]) }, { token: 'tok' })(url, init);
			}
		});
		s.tokens.set(CONN);
		const events: RunEvent[] = [];
		const stop = s.client.streamRun('r1', (e) => events.push(e));
		await tick(5);
		stop();
		await tick(80);
		expect(s.calls.some((c) => c.url.pathname.endsWith('/stream'))).toBe(false);
		expect(events).toHaveLength(0);
	});
});

// ---- messages ----------------------------------------------------------------------------

describe('HelperError messages', () => {
	const codes = Object.keys(HELPER_ERROR_MESSAGES) as HelperErrorCode[];

	it('covers every code the helper can send and every client state', () => {
		for (const c of [
			'checking', 'not-found', 'blocked', 'found-not-connected', 'connected', 'unsupported-os', 'unsupported-device',
			'wrong-app', 'denied', 'not-connected', 'origin-not-allowed', 'cancelled', 'http',
			'helper-outdated', 'unverified-helper',
			...API_CODES, 'storage-unavailable', 'stream-lost', 'no-answer', 'display-failed'
		]) {
			expect(codes).toContain(c);
		}
	});

	it('gives each code its own message', () => {
		const messages = codes.map((c) => new HelperError(c).message);
		expect(new Set(messages).size).toBe(codes.length);
		for (const m of messages) expect(m.length).toBeGreaterThan(10);
	});

	it('uses HOPS words and UK spelling', () => {
		for (const c of codes) {
			const m = HELPER_ERROR_MESSAGES[c];
			expect(m).not.toMatch(/\b(canceled|color|recognize|authorize|organize|behavior|dialog)\b/i);
			expect(m).not.toMatch(/\b(pair|token|origin|localhost|endpoint)\b/i);
		}
		expect(HELPER_ERROR_MESSAGES['unsupported-os']).toBe("The HOPS helper isn't available for macOS yet.");
		expect(HELPER_ERROR_MESSAGES['unsupported-device']).toMatch(/isn't available on this device/);
	});

	it('keeps the helper reason apart from the message', () => {
		const e = new HelperError('could-not-ask', 'No answer came within 2 minutes.');
		expect(e.message).toBe(HELPER_ERROR_MESSAGES['could-not-ask']);
		expect(e.reason).toBe('No answer came within 2 minutes.');
		expect(e.name).toBe('HelperError');
	});
});

// ---- the token store ------------------------------------------------------------------------

describe('token store', () => {
	it('keys the connection by HOPS address', () => {
		const st = memStorage();
		const a = createTokenStore('http://a:1', () => st);
		const b = createTokenStore('http://b:2', () => st);
		a.set(CONN);
		expect(a.get()).toEqual(CONN);
		expect(b.get()).toBeNull();
		expect(JSON.parse(st.getItem(tokenKey('http://a:1')) as string)).toEqual(CONN);
		a.clear();
		expect(a.get()).toBeNull();
	});

	it('a value not in the current shape (a bare token) counts as no connection', () => {
		const st = memStorage();
		st.setItem(tokenKey('http://a:1'), 'bare-token');
		expect(createTokenStore('http://a:1', () => st).get()).toBeNull();
	});

	it('throws storage-unavailable when storage throws or is missing', () => {
		const t = createTokenStore('http://a:1', () => {
			throw new DOMException('no', 'SecurityError');
		});
		expect(() => t.get()).toThrow(HelperError);
		const m = createTokenStore('http://a:1', () => undefined);
		try {
			m.set(CONN);
			throw new Error('should have thrown');
		} catch (e) {
			expect((e as HelperError).code).toBe('storage-unavailable');
		}
	});

	it('check() fails when writes fail, though reads work', () => {
		const t = createTokenStore('http://a:1', () => memStorage({ set: true }));
		expect(t.get()).toBeNull();
		expect(() => t.check()).toThrow(HelperError);
		expect(() => createTokenStore('http://a:1', () => memStorage()).check()).not.toThrow();
	});
});
