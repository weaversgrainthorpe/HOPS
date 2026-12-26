import { describe, it, expect, vi, afterEach } from 'vitest';
import { bytesToMBText, formatMB, parseMBInput, uploadTooLargeMessage, checkUploadSize, uploadLimitOf, uploadErrorMessage, sendUpload, MB } from './uploadLimits';
import { failedAnswerText } from './answerText';

// Upload limits are shown and typed in MB, and an oversize file is refused with a
// message naming the limit and the file's size.

afterEach(() => vi.unstubAllGlobals());

describe('MB conversion', () => {
	it('shows bytes as MB without needless decimals', () => {
		expect(bytesToMBText(String(50 * MB))).toBe('50');
		expect(bytesToMBText(String(1.5 * MB))).toBe('1.5');
		expect(bytesToMBText('5000000')).toBe('4.77');
		expect(formatMB(2 * MB)).toBe('2 MB');
		expect(formatMB(1.5 * MB)).toBe('1.5 MB');
		// Ruling R30 (owner, 2026-12-09): 1,000 or more has its comma ("Largest backup you can upload": up to 1,024 MB).
		expect(formatMB(1024 * MB)).toBe('1,024 MB');
		expect(formatMB(1536.5 * MB)).toBe('1,536.5 MB');
	});

	it('parses MB input into bytes within the bounds', () => {
		const bounds = { min: MB, max: 200 * MB };
		expect(parseMBInput('50', bounds)).toEqual({ ok: true, bytes: 50 * MB });
		expect(parseMBInput(' 1.5 ', bounds)).toEqual({ ok: true, bytes: 1.5 * MB });
		expect(parseMBInput('1', bounds)).toEqual({ ok: true, bytes: MB });
	});

	it('refuses a value below 1 MB, empty or invalid', () => {
		const bounds = { min: MB, max: 200 * MB };
		for (const bad of ['0.5', '0', '-3', '', '   ', 'abc', '1e', 'NaN']) {
			const r = parseMBInput(bad, bounds);
			expect(r.ok, bad).toBe(false);
			if (!r.ok) expect(r.error, bad).toBe('Must be at least 1 MB');
		}
	});

	it('refuses a value above the ceiling, naming it', () => {
		const r = parseMBInput('250', { min: MB, max: 200 * MB });
		expect(r).toEqual({ ok: false, error: 'Can be at most 200 MB' });
	});
});

describe('oversize uploads', () => {
	it('the message names the size and the limit', () => {
		const m = uploadTooLargeMessage('icon', 3 * MB, 2 * MB);
		expect(m).toContain('3 MB');
		expect(m).toContain('2 MB');
		expect(m).toContain('largest icon file');
	});

	it('checkUploadSize refuses a file over the current limit and passes one under it', async () => {
		const fetchMock = vi.fn(async () => new Response(JSON.stringify({ import: 50 * MB, background: 25 * MB, icon: 2 * MB }), { status: 200 }));
		vi.stubGlobal('fetch', fetchMock);
		const big = { size: 3 * MB } as File;
		const small = { size: MB } as File;
		expect(await checkUploadSize('icon', big)).toMatch(/3 MB.*2 MB/);
		expect(await checkUploadSize('icon', small)).toBeNull();
		expect(await checkUploadSize('background', big)).toBeNull();
	});

	it('a backup is checked against its own limit, not the import limit', async () => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ import: 50 * MB, background: 25 * MB, icon: 2 * MB, backup: 500 * MB }), { status: 200 })));
		expect(await checkUploadSize('backup', { size: 79 * MB } as File)).toBeNull();
		expect(await checkUploadSize('import', { size: 79 * MB } as File)).toMatch(/79 MB.*50 MB/);
		expect(await checkUploadSize('backup', { size: 600 * MB } as File)).toBe(
			'This file is 600 MB, but the largest backup you can upload is 500 MB. Choose a smaller file, or raise the limit in Settings › Global settings › Uploads.'
		);
	});

	// Phase 3.7c c2b (owner 2026-12-12): Sites from a file reads up to Largest import file, said in the server's words
	// (api/upload_limits.go uploadFileSites).
	it('Sites from a file is checked against Largest import file and says what to do', async () => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ import: 50 * MB, background: 25 * MB, icon: 2 * MB, backup: 500 * MB }), { status: 200 })));
		expect(await uploadLimitOf('fileSites')).toBe(50 * MB);
		expect(await checkUploadSize('fileSites', { size: 49 * MB } as File)).toBeNull();
		expect(await checkUploadSize('fileSites', { size: 60 * MB } as File)).toBe(
			'This file is 60 MB, but the largest file HOPS reads is 50 MB. Choose a smaller file, paste only the part with the addresses, or raise Largest import file on Settings › Global settings › Uploads.'
		);
		vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
		expect(await uploadLimitOf('fileSites')).toBeUndefined();
	});

	it('checkUploadSize lets the server decide when the limits cannot be read', async () => {
		vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
		expect(await checkUploadSize('icon', { size: 100 * MB } as File)).toBeNull();
	});

	// Task 6.1, P-4: HOPS always says its own limit in words, so a 413 without them came from a proxy (nginx's 1 MB).
	const PROXY_REFUSED =
		"Something between this browser and HOPS, such as a reverse proxy, refused that file as too big. HOPS's own limit isn't the cause: raise the size limit in the proxy's own settings (in nginx, client_max_body_size).";
	it("a proxy's own 413 page says the proxy refused it, never HOPS's limit", async () => {
		const page = () => new Response('<html><head><title>413 Request Entity Too Large</title></head><body><center>nginx</center></body></html>', { status: 413, headers: { 'Content-Type': 'text/html' } });
		expect(await uploadErrorMessage(page(), 'Not imported')).toBe(PROXY_REFUSED);
		expect(await failedAnswerText(page())).toBe(PROXY_REFUSED.replace('that file', 'that'));
	});
	it("a 413 whose words couldn't be read is never blamed on the proxy: it may be HOPS's own", async () => {
		const cut = () => ({ status: 413, url: '', text: async () => { throw new TypeError('network error'); } }) as unknown as Response;
		for (const said of [await uploadErrorMessage(cut(), 'Not imported'), await failedAnswerText(cut())]) {
			expect(said).toMatch(/^HOPS, or a reverse proxy between this browser and HOPS, refused that( file)? as too big/);
			expect(said).toContain('Settings › Global settings › Uploads');
		}
	});

	it('uploadErrorMessage shows the server sentence, not raw JSON', async () => {
		const r = new Response(JSON.stringify({ error: 'This file is 3 MB, but the largest icon file allowed is 2 MB.', status: 413 }), { status: 413 });
		expect(await uploadErrorMessage(r, "Couldn't upload the file")).toBe('This file is 3 MB, but the largest icon file allowed is 2 MB.');
		expect(await uploadErrorMessage(new Response('', { status: 413 }), "Couldn't upload the file")).toBe(PROXY_REFUSED);
		expect(await uploadErrorMessage(new Response('boom', { status: 500 }), "Couldn't upload the file")).toBe("Couldn't upload the file: HOPS hit a problem. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).");
	});
});

// The server may refuse an oversize body before reading it, and the browser
// then reports a dropped connection, not the server's message. Say what that likely means.
describe('sendUpload: a dropped upload is named, never a bare "Failed to fetch"', () => {
	afterEach(() => vi.unstubAllGlobals());
	it('a network failure mid-upload says HOPS may be out of reach, or the file over the limit, and what to do', async () => {
		vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
		await expect(sendUpload('/api/backgrounds', { method: 'POST' })).rejects.toThrow(
			/^HOPS couldn't be reached, or the connection was cut off before the upload finished\. Check .* then try again\..*may be over the upload limit \(Settings › Global settings › Uploads\)\.$/
		);
	});
	it('a response (even an error) is returned as it is', async () => {
		const res = new Response('{"error":"x"}', { status: 413 });
		vi.stubGlobal('fetch', vi.fn(async () => res));
		await expect(sendUpload('/api/backgrounds', { method: 'POST' })).resolves.toBe(res);
	});
});
