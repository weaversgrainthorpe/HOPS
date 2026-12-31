import { describe, it, expect, vi } from 'vitest';
import { createRunApi, RunError, RUN_ERROR_MESSAGES, type RunEvent } from './runApi';

// The page's run API: everything goes to HOPS (never to 127.0.0.1), by tile id; POSTs are JSON with
// the CSRF header; each refusal becomes its own RunError (a 401 is the tile's "sign in", not a
// session end); the event stream resumes with Last-Event-ID and says when HOPS no longer has the run.

const json = (status: number, body: unknown) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

/** A text/event-stream response whose body gives `chunks` and then ends (or stays open). */
function sse(chunks: string[], keepOpen = false): Response {
	const enc = new TextEncoder();
	const body = new ReadableStream<Uint8Array>({
		start(c) {
			for (const ch of chunks) c.enqueue(enc.encode(ch));
			if (!keepOpen) c.close();
		}
	});
	return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

const ev = (id: number, kind: string, data: unknown) => `id: ${id}\nevent: ${kind}\ndata: ${JSON.stringify(data)}\n\n`;

function api(fetch: ReturnType<typeof vi.fn>, over: { reconnectDelaysMs?: number[]; streamIdleMs?: number } = {}) {
	return createRunApi({
		fetch: fetch as unknown as typeof globalThis.fetch,
		csrf: (h, m) => (m === 'POST' ? { ...h, 'X-CSRF-Token': 'tok' } : h),
		reconnectDelaysMs: over.reconnectDelaysMs ?? [1, 1, 1],
		streamIdleMs: over.streamIdleMs ?? 2000
	});
}

function collect(a: ReturnType<typeof api>, runId: string) {
	const events: RunEvent[] = [];
	let done!: () => void;
	const finished = new Promise<void>((r) => (done = r));
	const stop = a.streamRun(runId, (e) => {
		events.push(e);
		if (e.type === 'end' || e.type === 'error') done();
	});
	return { events, finished, stop };
}

describe('calls', () => {
	it('start: POST /api/runs with only the tile id and dashboard, as JSON, with the CSRF header', async () => {
		const fetch = vi.fn(async () => json(200, { runId: 'r1', existing: false }));
		expect(await api(fetch).startRun('t1', 'd1')).toEqual({ runId: 'r1', existing: false });
		const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toBe('/api/runs');
		expect(init.method).toBe('POST');
		expect(init.headers).toEqual({ 'Content-Type': 'application/json', 'X-CSRF-Token': 'tok' });
		expect(JSON.parse(init.body as string)).toEqual({ dashboardId: 'd1', tileId: 't1' });
		expect(init.credentials).toBe('same-origin');
	});

	it('the start of HOPS (X-HOPS-Boot-Id) comes with a start, a refusal and is remembered', async () => {
		const withBoot = (status: number, body: unknown, boot: string) =>
			new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json', 'X-HOPS-Boot-Id': boot } });
		const fetch = vi.fn(async () => withBoot(200, { runId: 'r1', existing: false }, 'b1'));
		const a = api(fetch);
		expect(a.bootId()).toBeUndefined();
		expect(await a.startRun('t1', 'd1')).toEqual({ runId: 'r1', existing: false, bootId: 'b1' });
		expect(a.bootId()).toBe('b1');
		fetch.mockResolvedValueOnce(withBoot(404, { error: 'run-unknown' }, 'b2'));
		await expect(a.stopRun('r1')).rejects.toMatchObject({ code: 'run-unknown', bootId: 'b2' });
		expect(a.bootId()).toBe('b2');
		fetch.mockResolvedValueOnce(withBoot(200, [], 'b3'));
		await a.activeRuns('d1');
		expect(a.bootId()).toBe('b3');
	});

	it('stop: POST /api/runs/{id}/stop with {} as JSON', async () => {
		const fetch = vi.fn(async () => new Response(null, { status: 204 }));
		await api(fetch).stopRun('r 1');
		const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toBe('/api/runs/r%201/stop');
		expect(init.body).toBe('{}');
		expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json');
	});

	it('the list: GET /api/runs?dashboardId=; a row in an unknown shape is an error, never dropped', async () => {
		const row = { runId: 'r1', tileId: 't1', action: 'a', computer: 'h1', computerName: 'pgdev', startedAt: 'x', state: 'running' };
		const fetch = vi.fn(async () => json(200, [row]));
		expect(await api(fetch).activeRuns('d 1')).toEqual([row]);
		expect((fetch.mock.calls[0] as unknown as [string])[0]).toBe('/api/runs?dashboardId=d+1');
		fetch.mockResolvedValueOnce(json(200, [{ ...row, state: 'dancing' }]));
		await expect(api(fetch).activeRuns('d1')).rejects.toMatchObject({ code: 'http' });
		fetch.mockResolvedValueOnce(json(200, { not: 'a list' }));
		await expect(api(fetch).activeRuns('d1')).rejects.toMatchObject({ code: 'http' });
	});

	it("the tiles' computers: GET /api/runs/computers?dashboardId=; a state it doesn't know, or no tiles, is an error", async () => {
		const tiles = { t1: { state: 'online', computerName: 'pgdev' }, t2: { state: 'unknown' } };
		const fetch = vi.fn(async () => json(200, { tiles }));
		expect(await api(fetch).computerStates('d1')).toEqual(tiles);
		expect((fetch.mock.calls[0] as unknown as [string])[0]).toBe('/api/runs/computers?dashboardId=d1');
		fetch.mockResolvedValueOnce(json(200, { tiles: { t1: { state: 'sleepy' } } }));
		await expect(api(fetch).computerStates('d1')).rejects.toMatchObject({ code: 'http' });
		fetch.mockResolvedValueOnce(json(200, {}));
		await expect(api(fetch).computerStates('d1')).rejects.toMatchObject({ code: 'http' });
		fetch.mockResolvedValueOnce(json(404, { error: 'dashboard-unknown', message: 'gone' }));
		await expect(api(fetch).computerStates('d1')).rejects.toMatchObject({ code: 'dashboard-unknown' });
		fetch.mockRejectedValueOnce(new TypeError('Failed to fetch'));
		await expect(api(fetch).computerStates('d1')).rejects.toMatchObject({ code: 'unreachable' });
		// The caller's signal goes to fetch, so a timed-out ask really ends its request.
		const ctl = new AbortController();
		fetch.mockResolvedValueOnce(json(200, { tiles: {} }));
		await api(fetch).computerStates('d1', ctl.signal);
		expect((fetch.mock.calls.at(-1) as unknown as [string, RequestInit])[1].signal).toBe(ctl.signal);
	});

	it('the tile check: GET /api/runs/tile?dashboardId=&tileId=', async () => {
		const fetch = vi.fn(async () => json(200, { computer: 'h1', computerName: 'pgdev' }));
		expect(await api(fetch).checkTile('t1', 'd1')).toEqual({ computer: 'h1', computerName: 'pgdev' });
		expect((fetch.mock.calls[0] as unknown as [string])[0]).toBe('/api/runs/tile?dashboardId=d1&tileId=t1');
	});

	it.each([
		[409, 'computer-offline', 'pgdev'],
		[409, 'helper-uninstalled', 'pgdev'],
		[409, 'computer-unknown', undefined],
		[409, 'helper-outdated', 'pgdev'],
		[401, 'sign-in-needed', undefined],
		[503, 'busy-output', undefined],
		[429, 'rate-limited', undefined],
		[404, 'tile-unknown', undefined],
		[503, 'config-unreadable', undefined]
	])("%i %s: its own RunError in HOPS's own words (with the computer HOPS named)", async (status, code, computer) => {
		const fetch = vi.fn(async () => json(status, { error: code, message: "HOPS's own words.", ...(computer ? { computer } : {}) }));
		const e = (await api(fetch).startRun('t1', 'd1').catch((x) => x)) as RunError;
		expect(e).toBeInstanceOf(RunError);
		expect(e.code).toBe(code);
		expect(e.computer).toBe(computer);
		expect(e.message).toBe("HOPS's own words.");
		expect(e.reason).toBeUndefined();
	});

	it("a request this page got wrong: the page's words, never the server's words for a developer", async () => {
		const fetch = vi.fn(async () => json(400, { error: 'bad-request', message: 'Send {"dashboardId": "…", "tileId": "…"}.' }));
		await expect(api(fetch).startRun('t1', 'd1')).rejects.toMatchObject({ code: 'bad-request', message: RUN_ERROR_MESSAGES['bad-request'] });
		fetch.mockResolvedValueOnce(json(415, { error: 'json-only', message: 'Send this as application/json.' }));
		await expect(api(fetch).startRun('t1', 'd1')).rejects.toMatchObject({ code: 'json-only', message: RUN_ERROR_MESSAGES['json-only'] });
	});

	it('a known refusal that came without its words is still said', async () => {
		const fetch = vi.fn(async () => json(404, { error: 'tile-unknown' }));
		await expect(api(fetch).startRun('t1', 'd1')).rejects.toMatchObject({ code: 'tile-unknown', message: RUN_ERROR_MESSAGES.http });
	});

	it("Task 162: HOPS's own 503 sign-in-unreadable: its sentence, never 'unreachable'", async () => {
		const words = "HOPS couldn't check your sign-in because it couldn't read its database, so nothing was shown or changed.";
		const fetch = vi.fn(async () => json(503, { error: 'sign-in-unreadable', message: words }));
		const e = (await api(fetch).startRun('t1', 'd1').catch((x) => x)) as RunError;
		expect(e.code).toBe('sign-in-unreadable');
		expect(e.message).toBe(words);
		expect(e.reason).toBeUndefined();
	});

	it('only what HOPS never words for the page has words here, each its own', () => {
		expect(Object.keys(RUN_ERROR_MESSAGES).sort()).toEqual(['bad-request', 'csrf', 'display-failed', 'http', 'json-only', 'stream-lost', 'unreachable']);
		const words = Object.values(RUN_ERROR_MESSAGES);
		expect(new Set(words).size).toBe(words.length);
	});

	it('a 403 is the CSRF check; a network failure is "unreachable"; an unknown answer is "http"', async () => {
		const fetch = vi.fn(async () => json(403, { error: 'Invalid CSRF token' }));
		await expect(api(fetch).startRun('t', 'd')).rejects.toMatchObject({ code: 'csrf' });
		fetch.mockRejectedValueOnce(new TypeError('Failed to fetch'));
		const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
		await expect(api(fetch).startRun('t', 'd')).rejects.toMatchObject({ code: 'unreachable', reason: undefined, message: "HOPS couldn't be reached. Check that it's running and your network is up, then try again." });
		expect(String(warn.mock.calls[0][1])).toContain('Failed to fetch'); // the browser's own words: the console only
		warn.mockRestore();
		fetch.mockResolvedValueOnce(new Response('<html>', { status: 500 }));
		await expect(api(fetch).startRun('t', 'd')).rejects.toMatchObject({ code: 'http' });
		fetch.mockResolvedValueOnce(json(200, { runId: '' }));
		await expect(api(fetch).startRun('t', 'd')).rejects.toMatchObject({ code: 'http' });
	});
});

describe('the event stream', () => {
	it('gives out, err, trimmed and end, then stops (never reconnects after the end)', async () => {
		const fetch = vi.fn(async () =>
			sse([
				': ping\n\n',
				ev(3, 'trimmed', { line: '… earlier output trimmed (5 KB)', droppedBytes: 5000 }),
				ev(4, 'out', { line: 'a' }),
				ev(5, 'err', { line: 'b' }),
				ev(6, 'end', { status: 'failed', exitCode: 3, durationMs: 10 })
			])
		);
		const c = collect(api(fetch), 'r1');
		await c.finished;
		expect(c.events).toEqual([
			{ type: 'trimmed', seq: 3, line: '… earlier output trimmed (5 KB)' },
			{ type: 'out', seq: 4, line: 'a' },
			{ type: 'err', seq: 5, line: 'b' },
			{ type: 'end', seq: 6, status: 'failed', exitCode: 3, durationMs: 10 }
		]);
		expect(fetch).toHaveBeenCalledTimes(1);
		expect((fetch.mock.calls[0] as unknown as [string])[0]).toBe('/api/runs/r1/events');
	});

	it('a stream that ends without the end (HOPS restarting) is asked again from the last line, and repeats are dropped', async () => {
		const fetch = vi
			.fn()
			.mockResolvedValueOnce(sse([ev(1, 'out', { line: 'one' }), ev(2, 'out', { line: 'two' })]))
			.mockRejectedValueOnce(new TypeError('Failed to fetch')) // HOPS is down for a moment
			.mockResolvedValueOnce(new Response('Bad Gateway', { status: 502 })) // a proxy while it starts
			.mockResolvedValueOnce(sse([ev(2, 'out', { line: 'two' }), ev(3, 'out', { line: 'three' }), ev(4, 'end', { status: 'finished', durationMs: 1 })]));
		const c = collect(api(fetch), 'r1');
		await c.finished;
		expect(c.events.map((e) => (e.type === 'out' ? e.line : e.type))).toEqual(['one', 'two', 'three', 'end']);
		const headers = (i: number) => (fetch.mock.calls[i][1] as RequestInit).headers as Record<string, string>;
		expect(headers(0)['Last-Event-ID']).toBeUndefined();
		expect(headers(3)['Last-Event-ID']).toBe('2');
	});

	it('HOPS no longer has the run when asked again: run-unknown (the page words it "HOPS restarted while …")', async () => {
		const fetch = vi
			.fn()
			.mockResolvedValueOnce(sse([ev(1, 'out', { line: 'one' })]))
			.mockResolvedValueOnce(json(404, { error: 'run-unknown', message: 'gone' }));
		const c = collect(api(fetch), 'r1');
		await c.finished;
		expect(c.events.at(-1)).toMatchObject({ type: 'error', error: { code: 'run-unknown' } });
	});

	it('a refusal other than "unreachable" ends it at once (sign-in-needed, too many streams)', async () => {
		const fetch = vi.fn(async () => json(429, { error: 'too-many-streams', message: 'x' }));
		const c = collect(api(fetch), 'r1');
		await c.finished;
		expect(c.events).toEqual([{ type: 'error', error: expect.objectContaining({ code: 'too-many-streams' }) }]);
		expect(fetch).toHaveBeenCalledTimes(1);
	});

	it("Task 162: a sign-in HOPS couldn't check ends the stream at once with HOPS's words, never reconnecting as unreachable", async () => {
		const fetch = vi.fn(async () => json(503, { error: 'sign-in-unreadable', message: 'HOPS couldn\'t check your sign-in.' }));
		const c = collect(api(fetch), 'r1');
		await c.finished;
		expect(c.events).toEqual([{ type: 'error', error: expect.objectContaining({ code: 'sign-in-unreadable', message: "HOPS couldn't check your sign-in." }) }]);
		expect(fetch).toHaveBeenCalledTimes(1);
	});

	it('after the last reconnect: stream-lost, with the last problem (never a silent stop)', async () => {
		const fetch = vi.fn(async () => {
			throw new TypeError('Failed to fetch');
		});
		const c = collect(api(fetch, { reconnectDelaysMs: [1, 1] }), 'r1');
		await c.finished;
		expect(fetch).toHaveBeenCalledTimes(3);
		expect(c.events).toEqual([{ type: 'error', error: expect.objectContaining({ code: 'stream-lost', reason: "HOPS couldn't be reached." }) }]);
	});

	it('a stream that goes quiet past the idle limit is asked again', async () => {
		const fetch = vi
			.fn()
			.mockResolvedValueOnce(sse([ev(1, 'out', { line: 'one' })], true))
			.mockResolvedValueOnce(sse([ev(2, 'end', { status: 'finished', durationMs: 1 })]));
		const c = collect(api(fetch, { streamIdleMs: 30 }), 'r1');
		await c.finished;
		expect(fetch).toHaveBeenCalledTimes(2);
		expect(((fetch.mock.calls[1][1] as RequestInit).headers as Record<string, string>)['Last-Event-ID']).toBe('1');
	});

	it('a page that fails showing a line: one display-failed error, and the stream stops', async () => {
		const fetch = vi.fn(async () => sse([ev(1, 'out', { line: 'a' }), ev(2, 'out', { line: 'b' })], true));
		const got: RunEvent[] = [];
		await new Promise<void>((resolve) => {
			api(fetch).streamRun('r1', (e) => {
				got.push(e);
				if (e.type === 'out') throw new Error('boom');
				resolve();
			});
		});
		expect(got.map((e) => e.type)).toEqual(['out', 'error']);
		expect(got[1]).toMatchObject({ error: { code: 'display-failed', reason: 'boom' } });
	});

	it('stopping it ends it quietly', async () => {
		const fetch = vi.fn(async () => sse([ev(1, 'out', { line: 'a' })], true));
		const c = collect(api(fetch), 'r1');
		await new Promise((r) => setTimeout(r, 10));
		c.stop();
		await new Promise((r) => setTimeout(r, 20));
		expect(c.events.map((e) => e.type)).toEqual(['out']);
	});
});
