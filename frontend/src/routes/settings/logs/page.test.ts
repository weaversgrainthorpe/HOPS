import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// /settings/logs: the recent log lines, honest about what's missing.
const getLogs = vi.hoisted(() => vi.fn());
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	getLogs
}));

vi.mock('@iconify/svelte', async () => ({ default: (await import('../../../test/mocks/IconStub.svelte')).default }));

const copyText = vi.hoisted(() => vi.fn(async (_t: string) => {}));
vi.mock('#lib/utils/clipboard.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/clipboard.ts')), copyText }));

import { toast } from '#lib/stores/toast.ts';
import Page from './+page.svelte';

const base = {
	startedAt: '2026-10-25T09:00:00Z',
	fetchedAt: '2026-10-25T10:00:00Z',
	capacity: 2000,
	dropped: 0,
	buffered: 2,
	matching: 2,
	level: 'info',
	records: [
		{ time: '2026-10-25T09:00:01Z', level: 'info', message: 'HOPS started', attrs: [] },
		{ time: '2026-10-25T09:00:02Z', level: 'error', message: '<b>not html</b>', attrs: [{ key: 'error', value: 'x' }] }
	]
};

beforeEach(() => {
	getLogs.mockReset();
	getLogs.mockResolvedValue(structuredClone(base));
});
afterEach(() => vi.useRealTimers());

describe('/settings/logs', () => {
	it('shows the lines (as text), newest last, with the since line and the level notice', async () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Logs', level: 2 })).toBeTruthy();
		const log = await screen.findByRole('log');
		const items = log.querySelectorAll('li');
		expect(items).toHaveLength(2);
		expect(items[1].textContent).toContain('<b>not html</b>');
		expect(log.querySelector('b')).toBeNull();
		expect(items[1].classList.contains('lvl-error')).toBe(true);
		expect(screen.getByText(/^Showing lines since HOPS started at/)).toBeTruthy();
		expect(screen.getByText(/"How much HOPS writes to its log" is set to "Normal", so lines marked DEBUG aren't recorded\./)).toBeTruthy();
		expect(screen.getByRole('link', { name: 'Settings › Global settings › Server' }).getAttribute('href')).toBe('/settings/global#server');
		expect(getLogs).toHaveBeenCalledWith({ limit: 500, level: 'debug' });
	});

	// It hides only what it recognises (backend/internal/logbuf), so the page never promises more. SECURITY.md says the same.
	it('says that a password can still be in the log, and to read it before sharing it', async () => {
		render(Page);
		await screen.findByRole('log');
		const lede = document.querySelector('.lede')!.textContent!.replace(/\s+/g, ' ').trim();
		expect(lede).toBe(
			'What HOPS has noted since it last started (up to the last 2,000 lines). HOPS hides the passwords and keys it recognises, but one in an unusual place can slip through, so read the log before you share it. The full log is kept on the computer running HOPS: Logs, in Installation & Deployment: the details, says where it is.'
		);
	});

	it('warn and error lines get their class and an aria-hidden icon; info and debug get an empty place, no icon', async () => {
		const recs = ['debug', 'info', 'warn', 'error'].map((level, i) => ({ time: `2026-10-25T09:00:0${i}Z`, level, message: `m-${level}`, attrs: [] }));
		getLogs.mockResolvedValue({ ...structuredClone(base), records: recs });
		render(Page);
		const items = (await screen.findByRole('log')).querySelectorAll('li');
		expect(items).toHaveLength(4);
		const hasIcon = (li: Element) => li.querySelector('.mark [data-icon-stub]') !== null;
		expect(items[0].classList.contains('lvl-debug')).toBe(true);
		expect(items[1].classList.contains('lvl-warn') || items[1].classList.contains('lvl-error')).toBe(false);
		expect(items[2].classList.contains('lvl-warn')).toBe(true);
		expect(items[3].classList.contains('lvl-error')).toBe(true);
		for (const li of items) {
			const mark = li.querySelector('.mark')!;
			expect(mark, 'every line keeps the icon place').toBeTruthy();
			expect(mark.getAttribute('aria-hidden')).toBe('true');
		}
		expect(hasIcon(items[0]) || hasIcon(items[1])).toBe(false);
		expect(items[2].querySelector('.mark [data-icon-stub]')!.getAttribute('data-icon-stub')).toBe('mdi:alert-outline');
		expect(items[3].querySelector('.mark [data-icon-stub]')!.getAttribute('data-icon-stub')).toBe('mdi:alert-circle-outline');
		// the level word is still in the line text for screen readers
		expect(items[2].textContent).toContain('WARN');
		expect(items[3].textContent).toContain('ERROR');
	});

	it('the line count and level filter refetch with their values', async () => {
		render(Page);
		await screen.findByRole('log');
		await fireEvent.change(screen.getByLabelText('Lines'), { target: { value: '100' } });
		await waitFor(() => expect(getLogs).toHaveBeenLastCalledWith({ limit: 100, level: 'debug' }));
		await fireEvent.change(screen.getByLabelText('Level'), { target: { value: 'warn' } });
		await waitFor(() => expect(getLogs).toHaveBeenLastCalledWith({ limit: 100, level: 'warn' }));
		await fireEvent.change(screen.getByLabelText('Lines'), { target: { value: 'all' } });
		await waitFor(() => expect(getLogs).toHaveBeenLastCalledWith({ limit: 'all', level: 'warn' }));
	});

	it('a failed fetch is a visible error, never an empty list', async () => {
		getLogs.mockRejectedValue(new Error('HOPS hit an error'));
		render(Page);
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Couldn't load the log lines: HOPS hit an error");
		expect(screen.queryByText(/No log lines recorded yet/)).toBeNull();
		expect(screen.queryByRole('log')).toBeNull();
	});

	it('a failed refresh keeps the earlier lines but marks them out of date', async () => {
		render(Page);
		await screen.findByRole('log');
		getLogs.mockRejectedValueOnce(new Error('offline'));
		await fireEvent.click(screen.getByRole('button', { name: /Refresh/ }));
		expect((await screen.findByRole('alert')).textContent).toContain('offline');
		expect(screen.getByText(/were loaded at .+ and may be out of date/)).toBeTruthy();
		// The shared out-of-date look (audit E6): the old lines are dimmed, and the error has Retry.
		expect(screen.getByRole('log').closest('.log-box')?.classList.contains('stale-data')).toBe(true);
		expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
		// A good refresh clears it.
		await fireEvent.click(screen.getByRole('button', { name: /Refresh/ }));
		await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
	});

	it('an empty buffer says so', async () => {
		getLogs.mockResolvedValue({ ...structuredClone(base), buffered: 0, matching: 0, records: [] });
		render(Page);
		expect(await screen.findByText(/^No log lines recorded yet since/)).toBeTruthy();
	});

	it('the dropped notice', async () => {
		getLogs.mockResolvedValue({ ...structuredClone(base), dropped: 12 });
		render(Page);
		expect(await screen.findByText('12 older lines were dropped to stay within the last 2,000.')).toBeTruthy();
	});

	it('auto-refresh polls every 5 s while on, and stops when the page is hidden', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		render(Page);
		await screen.findByRole('log');
		const before = getLogs.mock.calls.length;
		await fireEvent.click(screen.getByRole('checkbox', { name: /Auto-refresh/ }));
		await vi.advanceTimersByTimeAsync(5_000);
		await waitFor(() => expect(getLogs.mock.calls.length).toBe(before + 1));
		Object.defineProperty(document, 'hidden', { configurable: true, get: () => true });
		document.dispatchEvent(new Event('visibilitychange'));
		const hiddenAt = getLogs.mock.calls.length;
		await vi.advanceTimersByTimeAsync(15_000);
		expect(getLogs.mock.calls.length).toBe(hiddenAt);
		Object.defineProperty(document, 'hidden', { configurable: true, get: () => false });
		document.dispatchEvent(new Event('visibilitychange'));
		await waitFor(() => expect(getLogs.mock.calls.length).toBe(hiddenAt + 1)); // refreshes on return
	});

	it('Download text makes a .txt file', async () => {
		const create = vi.fn(() => 'blob:x');
		const revoke = vi.fn();
		Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke });
		const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
		render(Page);
		await screen.findByRole('log');
		await fireEvent.click(screen.getByRole('button', { name: /Download text/ }));
		expect(create).toHaveBeenCalledTimes(1);
		const blob = (create.mock.calls[0] as unknown as [Blob])[0];
		expect(blob.type).toContain('text/plain');
		expect(await blob.text()).toContain('HOPS started');
		expect(click).toHaveBeenCalled();
		click.mockRestore();
	});

	it('Download JSON makes a .json file of the same lines: one valid JSON document', async () => {
		const create = vi.fn(() => 'blob:x');
		Object.assign(URL, { createObjectURL: create, revokeObjectURL: vi.fn() });
		let name = '';
		const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
			name = this.download;
		});
		render(Page);
		await screen.findByRole('log');
		await fireEvent.click(screen.getByRole('button', { name: /^Download JSON$/ }));
		const blob = (create.mock.calls[0] as unknown as [Blob])[0];
		expect(blob.type).toBe('application/json;charset=utf-8');
		expect(name).toMatch(/^hops-log-\d{4}-\d\d-\d\d-\d{6}\.json$/);
		const doc = JSON.parse(await blob.text()); // the whole file parses
		expect(doc.notes[0]).toMatch(/^HOPS log — /);
		expect(doc.lines.map((o: { level: string; message: string }) => [o.level, o.message])).toEqual([
			['info', 'HOPS started'],
			['error', '<b>not html</b>']
		]);
		expect(doc.lines[1].error).toBe('x');
		click.mockRestore();
	});

	describe('sending to a syslog server', () => {
		it('off: nothing is said', async () => {
			render(Page);
			await screen.findByRole('log');
			expect(screen.queryByTestId('syslog-status')).toBeNull();
		});
		it('sending: where, how, when last sent, with a link to its settings', async () => {
			getLogs.mockResolvedValue({ ...structuredClone(base), syslog: { target: '192.168.1.5:514', protocol: 'tls', waiting: 0, dropped: 0, lastSentAt: '2026-10-25T09:00:02Z' } });
			render(Page);
			const line = await screen.findByTestId('syslog-status');
			expect(line.textContent).toMatch(/^Sending to 192\.168\.1\.5:514 \(TLS\)\. Last sent .+\./);
			expect(line.classList.contains('syslog-failing')).toBe(false);
			expect(line.querySelector('a')!.getAttribute('href')).toBe('/settings/global#syslog');
		});
		it('UDP says it can\'t confirm delivery', async () => {
			getLogs.mockResolvedValue({ ...structuredClone(base), syslog: { target: '192.168.1.5:514', protocol: 'udp', waiting: 0, dropped: 0 } });
			render(Page);
			expect((await screen.findByTestId('syslog-status')).textContent).toContain("Nothing sent yet. UDP can't tell whether lines arrived.");
		});
		it('failing: since when, why, waiting and dropped, as a warning', async () => {
			getLogs.mockResolvedValue({
				...structuredClone(base),
				syslog: { target: '192.168.1.5:514', protocol: 'tcp', waiting: 120, dropped: 35, failingSince: '2026-10-25T09:00:01Z', reason: 'connection refused', detail: "Couldn't connect to 192.168.1.5:514: connection refused." }
			});
			render(Page);
			const line = await screen.findByTestId('syslog-status');
			expect(line.classList.contains('syslog-failing')).toBe(true);
			expect(line.textContent).toMatch(/Can't reach 192\.168\.1\.5:514 since .+ \(connection refused\)\. 120 lines waiting, 35 dropped\. HOPS keeps trying\./);
			// The plain sentence would only repeat the reason: not shown twice.
			expect(line.textContent).not.toContain("Couldn't connect");
		});
	});

	it('a filter change during a fetch is queued, never dropped; until it lands the page says it is updating', async () => {
		render(Page);
		await screen.findByRole('log');
		let release!: (v: unknown) => void;
		getLogs.mockImplementationOnce(() => new Promise((res) => (release = res)));
		await fireEvent.click(screen.getByRole('button', { name: /Refresh/ })); // slow fetch in flight
		await fireEvent.change(screen.getByLabelText('Level'), { target: { value: 'error' } });
		expect(screen.getByText(/Updating to match the filter/)).toBeTruthy();
		const warnOnly = { ...structuredClone(base), matching: 1, records: [base.records[1]] };
		getLogs.mockResolvedValueOnce(warnOnly);
		release(structuredClone(base)); // the old (unfiltered) answer arrives first
		await waitFor(() => expect(getLogs).toHaveBeenLastCalledWith({ limit: 500, level: 'error' }));
		await waitFor(() => expect(screen.getByRole('log').querySelectorAll('li')).toHaveLength(1));
		expect(screen.queryByText(/Updating to match the filter/)).toBeNull();
		expect(screen.getByRole('log').querySelector('li.lvl-info')).toBeNull();
	});
});

// Task 49 (X1): Copy goes through the shared copyText, with the one wording.
describe('/settings/logs copy', () => {
	function toasts() {
		let list: Array<{ type: string; message: string }> = [];
		toast.subscribe((t) => (list = t as never))();
		return list;
	}
	beforeEach(() => {
		toast.clear();
		copyText.mockReset();
		copyText.mockResolvedValue(undefined);
	});
	it('copies the log text with copyText and says "Copied 2 log lines"', async () => {
		render(Page);
		await screen.findByRole('log');
		await fireEvent.click(screen.getByRole('button', { name: /^Copy/ }));
		await waitFor(() => expect(copyText).toHaveBeenCalledWith(expect.stringContaining('HOPS started')));
		await waitFor(() => expect(toasts().some((t) => t.type === 'success' && t.message === 'Copied 2 log lines')).toBe(true));
	});
	// Review 3.6c list r11, R11-11 (R29 4): the failure names the button that is there (Download text).
	it('says so on the screen when copyText throws', async () => {
		copyText.mockRejectedValue(new Error('the browser refused'));
		render(Page);
		await screen.findByRole('log');
		await fireEvent.click(screen.getByRole('button', { name: /^Copy/ }));
		await waitFor(() =>
			expect(toasts().some((t) => t.type === 'error' && /^Couldn't copy the log \(the browser refused\)\. Select it and press (Ctrl|Cmd)\+C\. Or click Download text to save the lines as a file\.$/.test(t.message))).toBe(true)
		);
	});
});
