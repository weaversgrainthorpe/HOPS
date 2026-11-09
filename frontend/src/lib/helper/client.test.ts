// Unit tests for the browser client of the HOPS helper. Every network call
// goes through a fake fetch; nothing here touches a real port.
import { describe, it, expect, vi } from 'vitest';
import {
	createHelperClient,
	HelperError,
	HELPER_ERROR_MESSAGES,
	HELPER_PORTS,
	type HelperClientDeps,
	type HelperErrorCode,
	type RunEvent
} from './client';
import { createTokenStore, tokenKey } from './store';

const ORIGIN = 'http://hops.lan:8080';
const HTTPS_ORIGIN = 'https://hops.example';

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

/** A Storage stand-in backed by a Map. */
function memStorage(): Storage {
	const m = new Map<string, string>();
	return {
		get length() {
			return m.size;
		},
		clear: () => m.clear(),
		getItem: (k) => (m.has(k) ? (m.get(k) as string) : null),
		key: (i) => Array.from(m.keys())[i] ?? null,
		removeItem: (k) => void m.delete(k),
		setItem: (k, v) => void m.set(k, String(v))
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
	cspBlocked?: boolean;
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
		probeTimeoutMs: 1000,
		reconnectDelaysMs: [0, 0, 0]
	};
	const client = createHelperClient(deps);
	const tokens = createTokenStore(deps.origin, deps.storage);
	return { client, calls, fetchFn, tokens, storage, deps };
}

/** Routes hello to a helper on one port; nothing on the others. */
function helperOn(port: number, routes: Record<string, Route> = {}, helloBody?: (init: RequestInit) => unknown): Route {
	return (url, init) => {
		if (url.port !== String(port)) refused();
		const key = `${init.method ?? 'GET'} ${url.pathname}`;
		if (key === 'GET /v1/hello') {
			return json(200, helloBody ? helloBody(init) : hello());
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
	it('tries ports 47821, 47822, 47823 in that order', async () => {
		const { client, calls } = setup({ route: () => refused() });
		await client.findHelper();
		const ports = calls.map((c) => Number(c.url.port));
		const firstSeen = ports.filter((p, i) => ports.indexOf(p) === i);
		expect(HELPER_PORTS).toEqual([47821, 47822, 47823]);
		expect(firstSeen).toEqual([47821, 47822, 47823]);
		for (const c of calls) {
			expect(c.url.hostname).toBe('127.0.0.1');
			expect(c.url.protocol).toBe('http:');
			expect(c.url.pathname).toBe('/v1/hello');
		}
		// each port is fully probed before the next one
		expect(ports).toEqual([...ports].sort());
	});

	it('gives not-found when every port refuses (http page)', async () => {
		const { client } = setup({ route: () => refused() });
		const r = await client.findHelper();
		expect(r.state).toBe('not-found');
		expect(r.port).toBeUndefined();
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
		const { client } = setup({
			route: () => refused('Failed to fetch: blocked by Private Network Access checks')
		});
		const r = await client.findHelper();
		expect(r.state).toBe('blocked');
	});

	it('gives blocked on a mixed-content rejection from an https page', async () => {
		const { client } = setup({
			origin: HTTPS_ORIGIN,
			route: () => refused("Mixed Content: The page was loaded over HTTPS, but requested an insecure resource 'http://127.0.0.1:47821/v1/hello'")
		});
		const r = await client.findHelper();
		expect(r.state).toBe('blocked');
		expect(r.detail).toMatch(/https/i);
	});

	it('blocked has its own message, different from not-found', () => {
		expect(HELPER_ERROR_MESSAGES.blocked).not.toBe(HELPER_ERROR_MESSAGES['not-found']);
		expect(new HelperError('blocked').message).toBe(HELPER_ERROR_MESSAGES.blocked);
	});

	it('keeps scanning after a wrong-app answer and finds the helper on a later port', async () => {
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

	it('gives found-not-connected with no stored token, sending no token', async () => {
		const { client, calls } = setup({ route: helperOn(47821) });
		const r = await client.findHelper();
		expect(r).toMatchObject({ state: 'found-not-connected', port: 47821 });
		expect(r.hello?.app).toBe('hops-helper');
		expect(header(calls[0].init, 'X-HOPS-Helper-Token')).toBeNull();
	});

	it('sends the stored token on hello and gives connected', async () => {
		const { client, calls, tokens } = setup({
			route: helperOn(47821, {}, (init) =>
				hello(header(init, 'X-HOPS-Helper-Token') === 'tok' ? { connected: true, account: 'jo' } : {})
			)
		});
		tokens.set('tok');
		const r = await client.findHelper();
		expect(r.state).toBe('connected');
		expect(r.hello?.account).toBe('jo');
		expect(header(calls[0].init, 'X-HOPS-Helper-Token')).toBe('tok');
	});

	it('clears a token the helper no longer knows and gives found-not-connected', async () => {
		const { client, tokens } = setup({ route: helperOn(47821) });
		tokens.set('stale');
		const r = await client.findHelper();
		expect(r.state).toBe('found-not-connected');
		expect(tokens.get()).toBeNull();
	});

	it('passes on a settings problem the helper reports', async () => {
		const { client, tokens } = setup({
			route: helperOn(47821, {}, () => hello({ connected: true, problem: 'settings were damaged and reset' }))
		});
		tokens.set('tok');
		const r = await client.findHelper();
		expect(r.state).toBe('connected');
		expect(r.detail).toContain('settings were damaged and reset');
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
		const e = await rejection(client.findHelper());
		expect(e.code).toBe('storage-unavailable');
	});
});

// ---- connecting --------------------------------------------------------------------

describe('connect and disconnect', () => {
	it('pairs and keeps the token for this HOPS address', async () => {
		const { client, tokens, storage } = setup({
			route: helperOn(47822, { 'POST /v1/pair': () => json(200, { token: 'new-token' }) })
		});
		await client.connect();
		expect(tokens.get()).toBe('new-token');
		expect(storage instanceof Function ? null : (storage as Storage).getItem(tokenKey(ORIGIN))).toBe('new-token');
	});

	it('gives denied when Deny is chosen', async () => {
		const { client, tokens } = setup({
			route: helperOn(47821, { 'POST /v1/pair': () => json(403, { error: 'denied' }) })
		});
		const e = await rejection(client.connect());
		expect(e.code).toBe('denied');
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
		const e = await rejection(client.connect());
		expect(e.code).toBe('not-found');
	});

	it('rejects with storage-unavailable when the token cannot be kept', async () => {
		let calls = 0;
		const good = memStorage();
		const { client } = setup({
			route: helperOn(47821, { 'POST /v1/pair': () => json(200, { token: 't' }) }),
			storage: () => {
				calls++;
				if (calls > 1) throw new DOMException('quota', 'QuotaExceededError');
				return good;
			}
		});
		const e = await rejection(client.connect());
		expect(e.code).toBe('storage-unavailable');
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
				(init) => hello({ connected: header(init, 'X-HOPS-Helper-Token') === 'tok' })
			)
		});
		tokens.set('tok');
		await client.disconnect();
		expect(sent).toBe('tok');
		expect(tokens.get()).toBeNull();
	});

	it('disconnect forgets the token but says so when the helper could not be told', async () => {
		const { client, tokens } = setup({ route: () => refused() });
		tokens.set('tok');
		const e = await rejection(client.disconnect());
		expect(e.code).toBe('not-found');
		expect(tokens.get()).toBeNull();
	});
});

// ---- authed calls --------------------------------------------------------------------

describe('authed calls', () => {
	function connected(routes: Record<string, Route>) {
		const s = setup({
			route: helperOn(47821, routes, (init) =>
				hello({ connected: header(init, 'X-HOPS-Helper-Token') === 'tok' })
			)
		});
		s.tokens.set('tok');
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
		const e = await rejection(client.listActions());
		expect(e.code).toBe('not-connected');
		expect(tokens.get()).toBeNull();
		expect((await client.findHelper()).state).toBe('found-not-connected');
	});

	it('a 403 origin-not-allowed clears the stored token too', async () => {
		const { client, tokens } = connected({ 'GET /v1/actions': () => json(403, { error: 'origin-not-allowed' }) });
		expect((await rejection(client.listActions())).code).toBe('origin-not-allowed');
		expect(tokens.get()).toBeNull();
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
				if (!up || url.port !== '47821') refused();
				if (url.pathname === '/v1/hello') return json(200, hello({ connected: true }));
				return json(200, { folder: 'f', actions: [], ignored: [] });
			}
		});
		s.tokens.set('tok');
		await s.client.listActions();
		up = false;
		expect((await rejection(s.client.listActions())).code).toBe('not-found');
		expect(s.tokens.get()).toBe('tok'); // a lost helper is not a lost connection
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
		const runs = [{ runId: 'r1', tileKey: 'd/t', action: 'a', startedAt: '2026-11-09T10:00:00Z', state: 'running' }];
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

	it('stopRun on an expired run gives no-such-run', async () => {
		const { client } = connected({ 'POST /v1/runs/x/stop': () => json(404, { error: 'no-such-run' }) });
		expect((await rejection(client.stopRun('x'))).code).toBe('no-such-run');
	});
});

// ---- streaming -------------------------------------------------------------------------

/** A Response whose body arrives in the given chunks. */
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

function collect(client: ReturnType<typeof createHelperClient>, runId: string) {
	const events: RunEvent[] = [];
	let done!: () => void;
	const finished = new Promise<void>((r) => (done = r));
	const stop = client.streamRun(runId, (e) => {
		events.push(e);
		if (e.type === 'end' || e.type === 'error') done();
	});
	return { events, finished, stop };
}

describe('streamRun', () => {
	function streaming(stream: Route) {
		const s = setup({
			route: helperOn(47821, { 'GET /v1/runs/r1/stream': stream }, () => hello({ connected: true }))
		});
		s.tokens.set('tok');
		return s;
	}

	it('gives replay, then live, then end, across awkward chunk splits', async () => {
		const { client, calls } = streaming(() =>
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
		const c = calls.find((c) => c.url.pathname.endsWith('/stream'))!;
		expect(header(c.init, 'X-HOPS-Helper-Token')).toBe('tok');
		expect(header(c.init, 'Last-Event-ID')).toBeNull();
	});

	it('reconnects with Last-Event-ID when the stream ends with no end event, with no repeats', async () => {
		const lastIds: (string | null)[] = [];
		const { client } = streaming((_u, init) => {
			lastIds.push(header(init, 'Last-Event-ID'));
			if (lastIds.length === 1) {
				return sse(['id: 1\nevent: out\ndata: {"line":"a"}\n\n', 'id: 2\nevent: out\ndata: {"line":"b"}\n\n']);
			}
			return sse([
				'id: 2\nevent: out\ndata: {"line":"b"}\n\n', // a repeat the client must drop
				'id: 3\nevent: end\ndata: {"status":"finished","exitCode":0,"durationMs":5}\n\n'
			]);
		});
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(lastIds).toEqual([null, '2']);
		expect(events.map((e) => ('seq' in e ? e.seq : 'error'))).toEqual([1, 2, 3]);
		expect(events.at(-1)?.type).toBe('end');
	});

	it('gives a no-such-run error when the run has expired', async () => {
		const { client } = streaming(() => json(404, { error: 'no-such-run' }));
		const { events, finished } = collect(client, 'r1');
		await finished;
		expect(events).toHaveLength(1);
		const e = events[0];
		expect(e.type === 'error' && e.error.code).toBe('no-such-run');
	});

	it('gives stream-lost after repeated failures to reach the helper', async () => {
		let n = 0;
		const { client } = streaming(() => {
			n++;
			refused();
		});
		const { events, finished } = collect(client, 'r1');
		await finished;
		const e = events.at(-1)!;
		expect(e.type === 'error' && e.error.code).toBe('stream-lost');
		expect(n).toBe(4); // first try + three reconnects
	});

	it('a 401 on the stream clears the token and gives not-connected', async () => {
		const { client, tokens } = streaming(() => json(401, { error: 'not-connected' }));
		const { events, finished } = collect(client, 'r1');
		await finished;
		const e = events[0];
		expect(e.type === 'error' && e.error.code).toBe('not-connected');
		expect(tokens.get()).toBeNull();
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
		push('id: 1\nevent: out\ndata: {"line":"a"}\n\n');
		await vi.waitFor(() => expect(events).toHaveLength(1));
		stop();
		expect(aborted).toBe(true);
		await new Promise((r) => setTimeout(r, 10));
		expect(events).toHaveLength(1);
	});
});

// ---- messages ----------------------------------------------------------------------------

describe('HelperError messages', () => {
	const codes = Object.keys(HELPER_ERROR_MESSAGES) as HelperErrorCode[];

	it('covers every code the helper can send and every client state', () => {
		for (const c of [
			'checking', 'not-found', 'blocked', 'found-not-connected', 'connected', 'unsupported-os', 'unsupported-device', 'wrong-app',
			'denied', 'not-connected', 'origin-not-allowed', 'cancelled', 'http',
			'busy', 'own-folder', 'could-not-ask', 'could-not-save', 'could-not-list', 'no-folder', 'could-not-open',
			'bad-request', 'no-such-run', 'internal', 'bad-host', 'bad-origin',
			'storage-unavailable', 'stream-lost'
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
	it('keys the token by HOPS address', () => {
		const st = memStorage();
		const a = createTokenStore('http://a:1', () => st);
		const b = createTokenStore('http://b:2', () => st);
		a.set('ta');
		expect(b.get()).toBeNull();
		expect(st.getItem(tokenKey('http://a:1'))).toBe('ta');
		a.clear();
		expect(a.get()).toBeNull();
	});

	it('throws storage-unavailable when storage throws or is missing', () => {
		const t = createTokenStore('http://a:1', () => {
			throw new DOMException('no', 'SecurityError');
		});
		expect(() => t.get()).toThrow(HelperError);
		const m = createTokenStore('http://a:1', () => undefined);
		try {
			m.set('x');
			throw new Error('should have thrown');
		} catch (e) {
			expect((e as HelperError).code).toBe('storage-unavailable');
		}
	});
});
