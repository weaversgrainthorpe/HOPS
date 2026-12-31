import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { exportConfig, getCSRFToken, withCSRFHeader, checkAuth, getConfig, getConfigFor, getDashboard, setSessionExpiredHandler, AUTH_CHECK_TIMEOUT_MS, getBackendVersion, BACKEND_PROBE_TIMEOUT_MS, ProbeTimeoutError, getHelperActions, removeHelperComputer, ComputerInUseError, mintHelperCode } from './api';
import { KEPT_HEADER, isKept, keptTime } from './swCache';
import { ANSWER_UNREADABLE } from './errors';

type Api = typeof import('./api');

describe('getCSRFToken', () => {
	beforeEach(() => {
		// Clear cookies between tests
		document.cookie.split(';').forEach((c) => {
			const eqPos = c.indexOf('=');
			const name = eqPos > -1 ? c.substr(0, eqPos).trim() : c.trim();
			document.cookie = `${name}=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/`;
		});
	});

	it('returns empty string when no CSRF cookie is set', () => {
		expect(getCSRFToken()).toBe('');
	});

	it('reads the hops_csrf cookie value', () => {
		document.cookie = 'hops_csrf=test-token-12345';
		expect(getCSRFToken()).toBe('test-token-12345');
	});

	it('handles cookies with other values present', () => {
		document.cookie = 'unrelated=foo';
		document.cookie = 'hops_csrf=mytoken';
		document.cookie = 'another=bar';
		expect(getCSRFToken()).toBe('mytoken');
	});

	it('decodes URL-encoded values', () => {
		document.cookie = 'hops_csrf=' + encodeURIComponent('token+with/special=chars');
		expect(getCSRFToken()).toBe('token+with/special=chars');
	});

	it('returns empty string when only other cookies are set', () => {
		document.cookie = 'session=abc123';
		expect(getCSRFToken()).toBe('');
	});
});

describe('withCSRFHeader', () => {
	beforeEach(() => {
		document.cookie = 'hops_csrf=csrf-test-token';
	});

	afterEach(() => {
		document.cookie = 'hops_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/';
	});

	it('adds X-CSRF-Token header for POST', () => {
		const headers = withCSRFHeader({}, 'POST');
		expect(headers['X-CSRF-Token']).toBe('csrf-test-token');
	});

	it('adds X-CSRF-Token header for PUT', () => {
		const headers = withCSRFHeader({}, 'PUT');
		expect(headers['X-CSRF-Token']).toBe('csrf-test-token');
	});

	it('adds X-CSRF-Token header for DELETE', () => {
		const headers = withCSRFHeader({}, 'DELETE');
		expect(headers['X-CSRF-Token']).toBe('csrf-test-token');
	});

	it('adds X-CSRF-Token header for PATCH', () => {
		const headers = withCSRFHeader({}, 'PATCH');
		expect(headers['X-CSRF-Token']).toBe('csrf-test-token');
	});

	it('handles lowercase method names', () => {
		const headers = withCSRFHeader({}, 'post');
		expect(headers['X-CSRF-Token']).toBe('csrf-test-token');
	});

	it('does NOT add header for GET requests', () => {
		const headers = withCSRFHeader({}, 'GET');
		expect(headers['X-CSRF-Token']).toBeUndefined();
	});

	it('does NOT add header for HEAD requests', () => {
		const headers = withCSRFHeader({}, 'HEAD');
		expect(headers['X-CSRF-Token']).toBeUndefined();
	});

	it('does NOT add header when no method specified', () => {
		const headers = withCSRFHeader({});
		expect(headers['X-CSRF-Token']).toBeUndefined();
	});

	it('preserves existing headers', () => {
		const headers = withCSRFHeader({ 'Content-Type': 'application/json' }, 'POST');
		expect(headers['Content-Type']).toBe('application/json');
		expect(headers['X-CSRF-Token']).toBe('csrf-test-token');
	});

	it('does not mutate the input headers object', () => {
		const input = { 'Content-Type': 'application/json' };
		withCSRFHeader(input, 'POST');
		expect(input).not.toHaveProperty('X-CSRF-Token');
	});

	it('skips header when CSRF cookie is missing', () => {
		document.cookie = 'hops_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/';
		const headers = withCSRFHeader({}, 'POST');
		expect(headers['X-CSRF-Token']).toBeUndefined();
	});
});

describe('checkAuth', () => {
	afterEach(() => vi.unstubAllGlobals());
	const answer = (status: number, body: unknown) =>
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status })));

	it("can't reach the server: unknown, not signed out", async () => {
		vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
		expect(await checkAuth()).toEqual({ authenticated: false, mustChangePassword: false, unknown: true });
	});
	it.each([502, 503, 504])('a proxy with the backend down (%i): unknown', async (status) => {
		answer(status, {});
		expect(await checkAuth()).toEqual({ authenticated: false, mustChangePassword: false, unknown: true });
	});
	it("Task 162 H2: HOPS's own 503 (its database didn't answer): its words, never unreachable or signed out", async () => {
		const words = "HOPS couldn't check your sign-in because it couldn't read its database, so nothing was shown or changed.";
		const expired = vi.fn();
		setSessionExpiredHandler(expired);
		answer(503, { error: words, status: 503 });
		expect(await checkAuth()).toEqual({ authenticated: false, mustChangePassword: false, failure: words });
		expect(expired).not.toHaveBeenCalled();
	});
	it('passes on only the sign-in state: the sign-in dialog has no notice of its own any more', async () => {
		// The upgrade says why everyone was signed out on its own list; the check never carries it.
		answer(200, { authenticated: false, mustChangePassword: false, signInNotice: 'Why you were signed out.' });
		expect(await checkAuth()).toEqual({ authenticated: false, mustChangePassword: false });
	});
	it("HOPS's own 500: its sentence, and not called unreachable", async () => {
		answer(500, { error: 'Signed in, but the server could not issue a CSRF token.' });
		expect(await checkAuth()).toEqual({
			authenticated: false, mustChangePassword: false, failure: 'Signed in, but the server could not issue a CSRF token.'
		});
	});
	it.each([403, 404, 429])("a proxy's %i with no sentence of its own: reached, and failed", async (status) => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response('<html>nope</html>', { status })));
		const r = await checkAuth();
		expect(r.unknown).toBeUndefined();
		expect(r.failure).toBe(`HOPS didn't answer the sign-in check properly (error ${status}).`);
	});
	it('a 200 that is not the answer (a redirect to a login page): a failure, not a network fault', async () => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response('<html>Sign in to the proxy</html>', { status: 200 })));
		const r = await checkAuth();
		expect(r.unknown).toBeUndefined();
		expect(r.authenticated).toBe(false);
		expect(r.failure).toContain('proxy');
	});
	it('a 200 that is JSON without the answer, or empty: the same', async () => {
		answer(200, { ok: true });
		expect((await checkAuth()).failure).toBeTruthy();
		vi.stubGlobal('fetch', vi.fn(async () => new Response('', { status: 200 })));
		expect((await checkAuth()).failure).toBeTruthy();
	});
	it('the server says signed out: signed out', async () => {
		answer(200, { authenticated: false });
		expect(await checkAuth()).toEqual({ authenticated: false, mustChangePassword: false });
	});
	it('a real 401: signed out, and the session-expired handler hears', async () => {
		const expired = vi.fn();
		setSessionExpiredHandler(expired);
		answer(401, { error: 'unauthorized' });
		expect(await checkAuth()).toEqual({ authenticated: false, mustChangePassword: false });
		expect(expired).toHaveBeenCalledTimes(1);
	});
	it('a wedged server: the check ends as unknown', async () => {
		vi.useFakeTimers();
		try {
			let signal: AbortSignal | undefined;
			vi.stubGlobal('fetch', vi.fn((_u: string, init: RequestInit) => {
				signal = init.signal ?? undefined;
				return new Promise((_res, rej) => signal!.addEventListener('abort', () => rej(new DOMException('Aborted', 'AbortError'))));
			}));
			const check = checkAuth();
			await vi.advanceTimersByTimeAsync(AUTH_CHECK_TIMEOUT_MS);
			expect(await check).toEqual({ authenticated: false, mustChangePassword: false, unknown: true });
			expect(signal?.aborted).toBe(true);
		} finally {
			vi.useRealTimers();
		}
	});
	it('an answer that stalls part way through: unknown too', async () => {
		vi.useFakeTimers();
		try {
			let signal: AbortSignal | undefined;
			vi.stubGlobal('fetch', vi.fn(async (_u: string, init: RequestInit) => {
				signal = init.signal ?? undefined;
				return {
					ok: true, status: 200,
					text: () => new Promise((_res, rej) => signal!.addEventListener('abort', () => rej(new DOMException('Aborted', 'AbortError'))))
				};
			}));
			const check = checkAuth();
			await vi.advanceTimersByTimeAsync(AUTH_CHECK_TIMEOUT_MS);
			expect((await check).unknown).toBe(true);
			expect(signal?.aborted).toBe(true);
		} finally {
			vi.useRealTimers();
		}
	});
	it('signed in', async () => {
		answer(200, { authenticated: true, mustChangePassword: true });
		expect(await checkAuth()).toEqual({ authenticated: true, mustChangePassword: true });
	});
});

describe('kept answers from the service worker', () => {
	afterEach(() => vi.unstubAllGlobals());
	const serve = (body: unknown, kept: boolean) =>
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 200, headers: kept ? { [KEPT_HEADER]: '1' } : {} })));
	const dash = { id: 'a', name: 'A', tabs: [] };
	const doc = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] };

	it('every config read says so', async () => {
		serve(doc, true);
		expect(isKept(await getConfig())).toBe(true);
		expect(isKept((await getConfigFor('a')).config)).toBe(true);
		serve({ dashboard: dash, revision: 1, configRevision: 'r' }, true);
		expect(isKept(await getDashboard('a'))).toBe(true);
	});
	// R3 (phase 3.2b step 15b): the store holds the wire answer as received; the kept-copy mark is set on that answer
	// itself, so a kept copy still says so, and a fresh one never does.
	it('a kept answer in the wire form still says so, its dashboards as sent', async () => {
		const display = { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true };
		const wireDash = { id: 'a', name: 'A', path: '/a', position: 0, revision: 1, adminOnly: false, display, tabs: [], icons: [], backgrounds: [] };
		serve({ format: 1, dashboards: [wireDash], configRevision: 'r' }, true);
		const all = await getConfig();
		expect(all.dashboards[0]).toEqual(wireDash); // as sent: nothing added or dropped
		expect(all.format).toBe(1);
		expect(isKept(all)).toBe(true);
		expect(isKept((await getConfigFor('a')).config)).toBe(true);
		serve({ format: 1, dashboard: wireDash, revision: 1, configRevision: 'r' }, true);
		const one = await getDashboard('a');
		expect(one.dashboard).toEqual(wireDash);
		expect(isKept(one)).toBe(true);
		serve({ format: 1, dashboards: [wireDash], configRevision: 'r' }, false);
		expect(isKept(await getConfig())).toBe(false);
	});
	it('every config read carries the time its kept copy was taken (its Date header)', async () => {
		const at = 'Tue, 15 Dec 2026 04:20:57 GMT';
		const serveAt = (body: unknown) =>
			vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 200, headers: { [KEPT_HEADER]: '1', Date: at } })));
		serveAt(doc);
		expect(keptTime(await getConfig())).toBe('2026-12-15T04:20:57.000Z');
		expect(keptTime((await getConfigFor('a')).config)).toBe('2026-12-15T04:20:57.000Z');
		serveAt({ dashboard: dash, revision: 1, configRevision: 'r' });
		expect(keptTime(await getDashboard('a'))).toBe('2026-12-15T04:20:57.000Z');
		serve(doc, true); // no Date header: kept, time unknown
		const noTime = await getConfig();
		expect(isKept(noTime)).toBe(true);
		expect(keptTime(noTime)).toBeNull();
	});
	it("the server's own answers are not kept", async () => {
		serve(doc, false);
		expect(isKept(await getConfig())).toBe(false);
		expect(isKept((await getConfigFor('a')).config)).toBe(false);
	});
});

describe('getBackendVersion', () => {
	afterEach(() => {
		vi.useRealTimers();
		vi.unstubAllGlobals();
	});

	it('a probe that is never answered fails as a timeout of its own (not a network TypeError, not an HTTP error), not as checking forever', async () => {
		vi.useFakeTimers();
		vi.stubGlobal('fetch', (_u: string, init: RequestInit) => new Promise((_res, rej) => {
			init.signal!.addEventListener('abort', () => rej(new DOMException('aborted', 'AbortError')));
		}));
		const p = getBackendVersion().then(() => null, (e) => e);
		await vi.advanceTimersByTimeAsync(BACKEND_PROBE_TIMEOUT_MS + 1);
		const e = await p;
		expect(e).toBeInstanceOf(ProbeTimeoutError);
		expect(e).not.toBeInstanceOf(TypeError);
		expect(String(e.message)).toBe('No reply in 15 seconds');
	});

	it('an answer in time is returned', async () => {
		vi.stubGlobal('fetch', async () => new Response('{"version":"3.2.0"}', { status: 200 }));
		expect(await getBackendVersion()).toEqual({ version: '3.2.0' });
	});
});

// Task 30: Export shows HOPS's own reason, never the HTTP status text ("Internal Server Error").
describe('exportConfig failure text', () => {
	afterEach(() => vi.unstubAllGlobals());
	it("HOPS's JSON error is the reason", async () => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: "HOPS couldn't read your saved dashboards, so nothing was exported. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)." }), { status: 500, statusText: 'Internal Server Error' })));
		await expect(exportConfig('all-dashboards')).rejects.toThrow("HOPS couldn't read your saved dashboards, so nothing was exported. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).");
	});
	it('no words of its own (a proxy says HOPS is down): a plain sentence, not statusText', async () => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response('<html>bad gateway</html>', { status: 502, statusText: 'Bad Gateway' })));
		const err = await exportConfig('all-dashboards').catch((e: Error) => e);
		expect((err as Error).message).toBe("HOPS couldn't be reached. Check that it's running and your network is up, then try again.");
		expect((err as Error).message).not.toContain('Bad Gateway');
	});
	// Task 5.A7: the export is written as it goes, so it can stop after it began (HOPS cuts the download when a
	// picture can't be read again). The page says so in words, never the browser's "network error".
	it('a download that stopped partway says so, never the browser\'s words', async () => {
		const stopped = new ReadableStream({
			start(c) {
				c.enqueue(new TextEncoder().encode('{"format": "hops"'));
				c.error(new TypeError('network error'));
			}
		});
		vi.stubGlobal('fetch', vi.fn(async () => new Response(stopped, { status: 200, headers: { 'Content-Type': 'application/json' } })));
		const err = await exportConfig('all-dashboards').catch((e: Error) => e);
		expect((err as Error).message).toBe(
			'the download stopped partway, so no file was saved. Check that this computer can still reach HOPS, then export again; if it stops again, Settings › Logs has the technical reason, until HOPS next restarts.'
		);
	});
});

// Task 68 (C1, fix round 1 M1): a refused picture delete names its places, read as the usage read is (rework 3.4:
// one delete for icons and backgrounds, deletePicture).
describe('deletePicture', () => {
	afterEach(() => vi.unstubAllGlobals());
	const refuse = (places: unknown) =>
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'This background is used in 1 place.', places }), { status: 409 })));

	it('sends clear=1 only when confirmed, and a 409 with its places is PictureInUseError', async () => {
		const { deletePicture, PictureInUseError } = await import('./api');
		const place = { kind: 'tab', id: 't1', name: 'Media', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 't1', tab: 'Media' };
		refuse([place]);
		const err = await deletePicture('background', 'yours:3').catch((e: unknown) => e);
		expect(err).toBeInstanceOf(PictureInUseError);
		expect((err as InstanceType<typeof PictureInUseError>).places).toEqual([place]);
		expect((err as Error).message).toBe('This background is used in 1 place.');
		const f = vi.fn(async () => new Response('{"message":"Deleted","changed":0}', { status: 200 }));
		vi.stubGlobal('fetch', f);
		await deletePicture('background', 'yours:3');
		expect(String((f.mock.calls[0] as unknown[])[0])).toMatch(/\/backgrounds\/yours%3A3$/);
		await deletePicture('icon', 'yours:3', { clear: true });
		expect(String((f.mock.calls[1] as unknown[])[0])).toMatch(/\/icons\/yours%3A3\?clear=1$/);
	});

	it('a 409 whose places are malformed is a plain error in words, never a half-drawn list', async () => {
		const { deletePicture, PictureInUseError, PLACES_UNREADABLE } = await import('./api');
		refuse([{ nonsense: true }]);
		const err = await deletePicture('background', 'yours:3').catch((e: unknown) => e);
		expect(err).not.toBeInstanceOf(PictureInUseError);
		expect((err as Error).message).toBe(PLACES_UNREADABLE);
		expect(PLACES_UNREADABLE).toBe("HOPS couldn't read where it is used, so it was not deleted.");
	});
});

// R3.4 review S6: every picture write's answer may carry the server's warning (in the preview, that HOPS made no
// backup first, tenet 9); it is shown as dashboards' writes show theirs: a warning toast that stays.
describe('picture writes say their warning', () => {
	afterEach(() => vi.unstubAllGlobals());
	it('upload, found icon, From address, Edit…, Delete and the category writes each show it', async () => {
		const api = await import('./api');
		const { toast } = await import('#lib/stores/toast.ts');
		const warn = vi.spyOn(toast, 'warning');
		const warning = 'HOPS made no backup before this change: this preview doesn\'t back up the new storage yet.';
		const answer = { entry: { ref: 'yours:1', name: 'A' }, reused: false, ok: true, ref: 'yours:9', moved: 0, message: 'Deleted', changed: 0, warning };
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(answer), { status: 200 })));
		await api.uploadPicture('icon', new File([new Uint8Array([1])], 'a.png', { type: 'image/png' }));
		await api.addFoundIcon('data:image/png;base64,AA==', 'A');
		await api.addPictureFromAddress('background', 'data:image/png;base64,AA==', 'A');
		await api.editPicture('icon', 'yours:1', { name: 'B', category: 'uploads' });
		await api.deletePicture('icon', 'yours:1');
		await api.addPictureCategory('icon', { name: 'Shelf' });
		await api.editPictureCategory('icon', 'yours:9', { name: 'Shelf 2' });
		await api.deletePictureCategory('icon', 'yours:9');
		expect(warn).toHaveBeenCalledTimes(8);
		for (const call of warn.mock.calls) expect(call).toEqual([warning, 0]);
	});
});

// Task 6.1, R5-11: a background is never a "picture" in its words.
describe('replacePicture', () => {
	afterEach(() => vi.unstubAllGlobals());
	it.each([
		['icon', "Couldn't replace the picture: "],
		['background', "Couldn't replace the background: "]
	] as const)('a failure with no words of HOPS\'s names the %s as its button does', async (kind, want) => {
		const api = await import('./api');
		vi.stubGlobal('fetch', vi.fn(async () => new Response('boom', { status: 500 })));
		await expect(api.replacePicture(kind, 'yours:1', new File([new Uint8Array([1])], 'a.png', { type: 'image/png' }))).rejects.toThrow(want);
	});
});

// R3.4 review B11: an answer to "add the page's own icon" with no picture in it is an error, said in plain words,
// never a tile pointing at nothing.
describe('addFoundIcon checks its answer', () => {
	afterEach(() => vi.unstubAllGlobals());
	it('an answer with no entry, or an entry with no pointer, is refused in plain words', async () => {
		const api = await import('./api');
		for (const answer of [{ reused: false }, { entry: { name: 'A' }, reused: false }]) {
			vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(answer), { status: 200 })));
			await expect(api.addFoundIcon('data:image/png;base64,AA==', 'A')).rejects.toThrow(
				"HOPS's answer didn't say which icon it added"
			);
		}
	});
});

// Review R27-3: signing in failed, so Settings › Logs can't be opened: a real step, then the one report request that says
// where HOPS's log is, never a command on screen.
describe('login: HOPS hit a problem', () => {
	afterEach(() => vi.unstubAllGlobals());
	it('asks to try again, then for a report with where the log is', async () => {
		const { login } = await import('./api');
		const { IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE } = await import('./reportWhere');
		vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 500 })));
		const err = await login('pw').catch((e: Error) => e);
		expect((err as Error).message).toBe(`Sign-in failed: HOPS hit a problem. Try again; ${IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE}.`);
		expect((err as Error).message).toContain('About HOPS');
		expect((err as Error).message).not.toMatch(/journalctl|docker logs|see the log/);
	});
});

// Phase 3.7b: the latest scan's calls, on /api/discovery/scan (HOPS keeps one scan, so no scan id). Each sends what
// its route takes, and an answer HOPS doesn't send is a failure in words, never "no scan" or an empty list.
describe('the latest scan: one address, the wire form', () => {
	afterEach(() => vi.unstubAllGlobals());
	const answering = (body: unknown, status = 200) => {
		const f = vi.fn(async () => new Response(JSON.stringify(body), { status }));
		vi.stubGlobal('fetch', f);
		return f;
	};
	// The call's own request: the last one (the file check asks for the upload limits first).
	const sent = (f: ReturnType<typeof vi.fn>) => {
		const [url, init] = f.mock.calls.at(-1) as [string, RequestInit | undefined];
		return { url: String(url), method: init?.method ?? 'GET', body: init?.body };
	};

	it('each call goes to its route, with its body', async () => {
		const api = await import('./api');
		let f = answering({ scan: null });
		expect(await api.getLatestScan()).toEqual({ scan: null });
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan', method: 'GET' });

		f = answering({ scan: { state: 'running' } }, 201);
		await api.startScan({ ranges: '192.0.2.0/24', intensity: 'light', domain: '' });
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan', method: 'POST' });
		expect(JSON.parse(String(sent(f).body))).toEqual({ ranges: '192.0.2.0/24', intensity: 'light', domain: '' });

		f = answering({ result: 'cancelling' });
		expect((await api.cancelLatestScan()).result).toBe('cancelling');
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan/cancel', method: 'POST' });

		f = answering({ cleared: true });
		await api.clearScan();
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan', method: 'DELETE' });

		f = answering({ result: { id: 7, choice: 'ticked' } });
		expect((await api.setResult(7, { choice: 'ticked' })).result.id).toBe(7);
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan/results/7', method: 'PATCH' });
		expect(JSON.parse(String(sent(f).body))).toEqual({ choice: 'ticked' });

		f = answering({ promoted: 2, dashboardPath: '/home', warning: 'No backup.' });
		expect(await api.addResults({ dashboardId: 'd1', tabId: 't1' }, [7, 8])).toEqual({ promoted: 2, dashboardPath: '/home', warning: 'No backup.' });
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan/add', method: 'POST' });
		expect(JSON.parse(String(sent(f).body))).toEqual({ target: { dashboardId: 'd1', tabId: 't1' }, ids: [7, 8] });

		f = answering({ scan: null, unidentified: [], summary: [], gatewayLines: [], slowHostLines: [] });
		expect((await api.getDiagnostics()).scan).toBeNull();
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan/diagnostics', method: 'GET' });

		f = answering({ upload: { found: 0 }, messages: ['No addresses found in this file.'] });
		expect((await api.uploadFileCheck('just words')).messages).toEqual(['No addresses found in this file.']);
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan/file', method: 'POST', body: 'just words' });
	});

	// 3.7c review S2: a chosen file is sent as itself (the File is the body: no text copy, the file's exact bytes,
	// one that isn't UTF-8 included), and a refusal before it is sent gives the File's own size, as its chip does.
	it('a file is sent as itself, its exact bytes; its refusal says its own size', async () => {
		const api = await import('./api');
		const latin1 = new File([new Uint8Array([0x68, 0x74, 0x74, 0x70, 0x3a, 0x2f, 0x2f, 0xe9, 0x2e, 0x6c, 0x61, 0x6e])], 'latin1.txt');
		const read = vi.spyOn(latin1, 'text');
		const f = answering({ upload: { found: 1 }, messages: [] });
		await api.uploadFileCheck(latin1);
		expect(sent(f).body).toBe(latin1);
		expect(read).not.toHaveBeenCalled();
		const big = new File(['x'], 'big.txt');
		Object.defineProperty(big, 'size', { value: 1.5 * 1024 * 1024 }); // what its chip shows: 1.5 MB
		const g = vi.fn(async (url: string) =>
			new Response(JSON.stringify(String(url).includes('upload-limits') ? { import: 1024 * 1024 } : { upload: { found: 1 } })));
		vi.stubGlobal('fetch', g);
		await expect(api.uploadFileCheck(big)).rejects.toThrow('This file is 1.5 MB, but the largest file HOPS reads is 1 MB.');
		expect(g.mock.calls.some(([url]) => String(url).includes('/discovery/scan/file'))).toBe(false);
	});

	it('an answer HOPS does not send is a failure in words', async () => {
		const api = await import('./api');
		const calls: [() => Promise<unknown>, unknown][] = [
			[() => api.getLatestScan(), {}],
			[() => api.startScan({ ranges: '192.0.2.1', intensity: 'light', domain: '' }), null],
			[() => api.cancelLatestScan(), {}],
			[() => api.clearScan(), {}],
			[() => api.setResult(1, { choice: 'ignored' }), {}],
			[() => api.getDiagnostics(), { scan: null, summary: [] }],
		];
		for (const [call, body] of calls) {
			answering(body);
			await expect(call()).rejects.toThrow(api.SCAN_ANSWER_UNREADABLE);
		}
		answering({});
		await expect(api.addResults({ dashboardId: 'd1' }, [1])).rejects.toThrow("HOPS didn't confirm that the tiles were added.");
		answering({ messages: [] });
		await expect(api.uploadFileCheck('x')).rejects.toThrow("HOPS didn't say what it found in the file.");
	});

	it("a refusal is the server's words (a scan running)", async () => {
		const api = await import('./api');
		answering({ error: 'A network scan is running. Wait for it to finish, or click Cancel scan on Settings › Discovery, then click Check file again.' }, 409);
		await expect(api.uploadFileCheck('nas.lan')).rejects.toThrow('A network scan is running. Wait for it to finish, or click Cancel scan on Settings › Discovery, then click Check file again.');
	});

	// c2c: a big file can take HOPS minutes to read on a small computer. A connection lost meanwhile (no answer, or a
	// proxy's 502/504 page) leaves it unknown whether the check started: said in words, with where to look.
	it('a lost connection says the check may have started, and where to see it', async () => {
		const api = await import('./api');
		expect(api.FILE_CHECK_OUTCOME_UNKNOWN).toMatch(/Settings › Discovery/);
		const failing = (fail: () => Promise<Response>) =>
			vi.stubGlobal('fetch', vi.fn(async (url: string) => (String(url).includes('/discovery/scan/file') ? fail() : new Response('{}'))));
		failing(async () => { throw new TypeError('Failed to fetch'); });
		await expect(api.uploadFileCheck('nas.lan')).rejects.toThrow(api.FILE_CHECK_OUTCOME_UNKNOWN);
		failing(async () => new Response('<html>Gateway Time-out</html>', { status: 504 }));
		await expect(api.uploadFileCheck('nas.lan')).rejects.toThrow(api.FILE_CHECK_OUTCOME_UNKNOWN);
		// HOPS's own refusal is its words, never "may have started".
		failing(async () => new Response(JSON.stringify({ error: 'HOPS is already reading another file. Try again in a moment.' }), { status: 503 }));
		await expect(api.uploadFileCheck('nas.lan')).rejects.toThrow('HOPS is already reading another file. Try again in a moment.');
		expect(api.FILE_CHECK_OUTCOME_UNKNOWN).not.toMatch(/fetch|TypeError|504|gateway/i);
	});

	it("a row's held page icon comes from HOPS itself, as a picture inside the page", async () => {
		const api = await import('./api');
		expect(api.heldPageIconAddress(7)).toBe('/api/discovery/scan/results/7/page-icon');
		const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
		const f = vi.fn(async () => new Response(png, { status: 200, headers: { 'Content-Type': 'image/png' } }));
		vi.stubGlobal('fetch', f);
		expect(await api.getHeldPageIcon(7)).toBe('data:image/png;base64,iVBORw0KGgo=');
		expect(sent(f)).toMatchObject({ url: '/api/discovery/scan/results/7/page-icon', method: 'GET' });
		// Not held: the server's words.
		answering({ error: "HOPS no longer has this site's icon to show." }, 404);
		await expect(api.getHeldPageIcon(7)).rejects.toThrow("HOPS no longer has this site's icon to show.");
		// Not a picture: never offered as one.
		vi.stubGlobal('fetch', vi.fn(async () => new Response('<html></html>', { status: 200, headers: { 'Content-Type': 'text/html' } })));
		await expect(api.getHeldPageIcon(7)).rejects.toThrow("HOPS sent something that isn't a picture for this site's icon.");
	});
});

// HOPS has one admin, so the sign-in sends only the password (owner, 2026-12-13); a wrong one is said in words
// that say nothing about names.
describe('login: only the password', () => {
	afterEach(() => vi.unstubAllGlobals());
	it('sends just the password', async () => {
		const { login } = await import('./api');
		const fetchMock = vi.fn(async () => new Response('{"mustChangePassword":false}', { status: 200 }));
		vi.stubGlobal('fetch', fetchMock);
		await login('pw');
		const init = (fetchMock.mock.calls[0] as unknown as [string, RequestInit])[1];
		expect(JSON.parse(String(init.body))).toEqual({ password: 'pw' });
	});
	it('a wrong password says so, with nothing about names', async () => {
		const { login } = await import('./api');
		vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 401 })));
		const err = (await login('wrong').catch((e: Error) => e)) as Error;
		expect(err.message).toBe("That password is wrong, so you aren't signed in. Check it and try again.");
		expect(err.message).not.toMatch(/user ?name/i);
	});
});

// Phase 3.8 a4: the scripts list is asked live and never stored. HOPS answers {listing, at} or {problem} only.
// A33-14: HOPS sends all 3 with every code, so an answer without one isn't readable; the page guesses nothing for it.
describe('mintHelperCode', () => {
	const answer = { code: 'K7Q1-ABCD-EFGH-JKMN', expiresAt: '2026-12-13T11:00:00Z', mintedAt: '2026-12-13T10:00:00Z' };
	const respond = (body: unknown) =>
		vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => body, text: async () => JSON.stringify(body) }));
	afterEach(() => vi.unstubAllGlobals());
	it('the code, when it expires and when it was made', async () => {
		respond(answer);
		expect(await mintHelperCode()).toEqual(answer);
	});
	it.each(['code', 'expiresAt', 'mintedAt'])('without its %s: not readable', async (field) => {
		respond({ ...answer, [field]: undefined });
		await expect(mintHelperCode()).rejects.toThrow(ANSWER_UNREADABLE);
	});
});

describe('getHelperActions', () => {
	afterEach(() => vi.unstubAllGlobals());
	const answer = (body: unknown) =>
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })));

	it('a live list comes with when HOPS got it', async () => {
		const listing = { folder: '/home/jo/HOPS actions', actions: [], ignored: [] };
		answer({ listing, at: '2026-12-13T10:00:00Z' });
		expect(await getHelperActions('h1')).toEqual({ listing, at: '2026-12-13T10:00:00Z' });
	});

	it('a problem comes with no list', async () => {
		answer({ problem: 'Couldn\'t reach "pgdev" — it isn\'t connected to HOPS. Check it is switched on and the HOPS helper is running.' });
		const v = await getHelperActions('h1');
		expect(v.listing).toBeNull();
		expect(v.at).toBeNull();
		expect('stale' in v).toBe(false);
		expect(v.problem).toContain("Couldn't reach");
	});

	it('anything else is unreadable, never an empty list', async () => {
		for (const body of [{}, { listing: null, at: null }, { listing: { folder: '' } }, { problem: '' }, []]) {
			answer(body);
			await expect(getHelperActions('h1')).rejects.toThrow(ANSWER_UNREADABLE);
		}
	});
});

// Phase 3.8 a5: Remove from HOPS has no Remove anyway (owner ruling 1.8). The refusal names the tiles.
describe('removeHelperComputer', () => {
	afterEach(() => vi.unstubAllGlobals());

	it('never asks to force it', async () => {
		const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
		vi.stubGlobal('fetch', fetchMock);
		await removeHelperComputer('h1');
		expect(String((fetchMock.mock.calls[0] as unknown[])[0])).not.toContain('force');
	});

	it('the in-use refusal carries the tiles it names and how many more', async () => {
		const body = {
			error: 'in-use', message: 'Couldn\'t remove the computer "NAS", nothing was changed: remote script tiles run on it.', tiles: 12,
			uses: [{ dashboard: 'Home', place: 'the remote script tile "Back up" in the "Main" tab' }], moreUses: 11
		};
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 409, headers: { 'Content-Type': 'application/json' } })));
		const err = await removeHelperComputer('h1').catch((e) => e);
		expect(err).toBeInstanceOf(ComputerInUseError);
		expect(err.tiles).toBe(12);
		expect(err.uses).toEqual([{ dashboard: 'Home', place: 'the remote script tile "Back up" in the "Main" tab' }]);
		expect(err.moreUses).toBe(11);
	});
});

// Task 9.30, A30-2: an upload made after the sign-in ran out is a sign-in that ended, as for every other call: the words
// that say so and what to do, its status (Import tells a refused file from it), and the page is told. HOPS's bare
// "Unauthorized" was shown as the reason.
describe('an upload after the sign-in ran out', () => {
	beforeEach(() => vi.resetModules()); // the page is told once a second (noteSessionExpired): each test starts afresh
	afterEach(() => vi.unstubAllGlobals());
	const file = () => new File(['x'], 'x.png', { type: 'image/png' });
	it.each([
		['Import', (api: Api) => api.previewImport(file())],
		['Upload icons and Upload backgrounds', (api: Api) => api.uploadPicture('icon', file())],
		['Replace picture', (api: Api) => api.replacePicture('background', 'yours:3', file())],
		['Add a backup from a file', (api: Api) => api.uploadBackup(file())]
	])('%s says so, and the page is told', async (_what, upload) => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"Unauthorized"}', { status: 401 })));
		const expired = vi.fn();
		const api = await import('./api');
		api.setSessionExpiredHandler(expired);
		const err = await upload(api).catch((e: unknown) => e);
		expect((err as Error).message).toBe(api.SIGNED_OUT_TEXT);
		expect(api.httpStatusOf(err)).toBe(401);
		expect(expired).toHaveBeenCalledTimes(1);
	});
});
