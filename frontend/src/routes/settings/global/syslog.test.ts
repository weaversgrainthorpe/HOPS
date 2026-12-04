import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// Settings › Global settings › Send logs to a syslog server (Task 128): its rows, and Send a test line.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), replaceState: vi.fn(), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	listSettings: vi.fn(),
	sendSyslogTestLine: vi.fn(),
	getConfig: vi.fn(() => new Promise(() => {}))
}));
vi.mock('$lib/stores/config', async () => ({
	...(await vi.importActual<object>('$lib/stores/config')),
	saveGlobalSetting: vi.fn(async () => ({ success: true })),
	saveGlobalSettingList: vi.fn(async () => ({ success: true })),
	resetGlobalSetting: vi.fn(async () => ({ success: true }))
}));

import * as api from '$lib/utils/api';
import { saveGlobalSetting, saveGlobalSettingList } from '$lib/stores/config';
import { resetGlobalNavForTests } from '$lib/settings/globalNav';
import Page from './+page.svelte';
import { answering } from '../../../test/settingsAnswer';

const listSettings = answering(api.listSettings);
const sendTest = api.sendSyslogTestLine as unknown as ReturnType<typeof vi.fn>;
const save = saveGlobalSetting as unknown as ReturnType<typeof vi.fn>;
const saveList = saveGlobalSettingList as unknown as ReturnType<typeof vi.fn>;

const row = (key: string, type: string, value: string, extra: object = {}) => ({
	key,
	type,
	value,
	default: value,
	restartRequired: false,
	description: `About ${key}`,
	...extra
});
// Syslog as a HOPS with nothing saved sends it: no server, so Off.
const OFF = [
	row('syslog.server', 'host', ''),
	row('syslog.port', 'int', '514', { min: 1, max: 65535 }),
	row('syslog.protocol', 'enum', 'udp', { enum: ['udp', 'tcp', 'tls'] }),
	row('syslog.min_level', 'enum', 'info', { enum: ['debug', 'info', 'warn', 'error'] }),
	row('syslog.tls_certificate', 'pem', '')
];
const PEM = '-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----';
// With a server saved (On), and one certificate HOPS has read.
const SYSLOG = [
	{ ...OFF[0], value: 'logs.example.lan', chosen: true },
	...OFF.slice(1, 4),
	{ ...OFF[4], list: [{ value: PEM, name: 'logs.example.lan', expiresAt: '2031-01-02T03:04:05Z' }] }
];

beforeEach(() => {
	vi.clearAllMocks();
	resetGlobalNavForTests();
	listSettings.mockResolvedValue({ settings: structuredClone(SYSLOG), syslogOn: true });
});

describe('/settings/global: Send logs to a syslog server', () => {
	it('is its own group with every field; with no server saved it is Off, said on the Server row, and the rest wait for a server', async () => {
		listSettings.mockResolvedValue({ settings: structuredClone(OFF) });
		render(Page);
		const group = (await screen.findByRole('heading', { name: 'Send logs to a syslog server', level: 3 })).closest('section')!;
		expect(group.id).toBe('syslog');
		// No switch of its own: On is "a server is saved".
		expect(screen.queryByLabelText('Send logs')).toBeNull();
		expect(screen.getByTestId('syslog-state')).toHaveTextContent('Off');
		const server = screen.getByLabelText('Server') as HTMLInputElement;
		expect(server.type).toBe('text');
		expect(server.placeholder).toMatch(/^e\.g\. /);
		expect(server.disabled).toBe(false);
		expect((screen.getByLabelText('Port') as HTMLInputElement).value).toBe('514');
		const proto = screen.getByLabelText('Protocol') as HTMLSelectElement;
		expect([...proto.options].map((o) => o.textContent)).toEqual(['UDP', 'TCP', 'TLS (TCP with TLS)']);
		expect(proto.disabled).toBe(true);
		const lvl = screen.getByLabelText('Lowest level to send') as HTMLSelectElement;
		expect(lvl.value).toBe('info');
		expect(lvl.disabled).toBe(true);
		// Each waiting row says why, and what to do; it offers no Save.
		for (const key of ['syslog.port', 'syslog.protocol', 'syslog.min_level', 'syslog.tls_certificate']) {
			const r = group.querySelector(`[data-setting="${key}"]`) as HTMLElement;
			expect(r.textContent).toContain("Syslog is Off. To turn it on, type your syslog server's name or address in Server above and click Save");
			expect(Array.from(r.querySelectorAll('button')).some((b) => b.textContent?.trim() === 'Save')).toBe(false);
		}
		// Empty text settings read "none" as their default, never an empty code box.
		expect(group.textContent).toContain('Default none');
	});

	it('with a server saved it is On, and every row can be set', async () => {
		render(Page);
		expect(await screen.findByTestId('syslog-state')).toHaveTextContent('On');
		expect((screen.getByLabelText('Protocol') as HTMLSelectElement).disabled).toBe(false);
		expect(document.body.textContent).not.toContain('Syslog is Off');
	});

	it('clearing the server and saving turns syslog Off: the rows are read again from HOPS and say so', async () => {
		render(Page);
		const server = (await screen.findByLabelText('Server')) as HTMLInputElement;
		listSettings.mockResolvedValue({ settings: structuredClone(OFF) }); // HOPS's answer after the save
		await fireEvent.input(server, { target: { value: '' } });
		const row = server.closest('[data-setting]')!;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('syslog.server', ''));
		await waitFor(() => expect(screen.getByTestId('syslog-state')).toHaveTextContent('Off'));
		// The certificate went with the server: the list is HOPS's own, never the one shown before.
		expect(screen.getByTestId('syslog-certificates').textContent).toContain('None');
	});

	it('the certificates are a list: each by who it is for and its last day, with Remove; paste one and Add; Save sends the whole list', async () => {
		render(Page);
		const list = await screen.findByTestId('syslog-certificates');
		expect(list.textContent).toContain('logs.example.lan · valid until 2 Jan 2031');
		const box = screen.getByLabelText('Server certificate') as HTMLTextAreaElement;
		expect(box.tagName).toBe('TEXTAREA');
		const second = '-----BEGIN CERTIFICATE-----\nMIIC\n-----END CERTIFICATE-----';
		await fireEvent.input(box, { target: { value: second } });
		const row = list.closest('[data-setting]') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Add')!);
		expect(list.textContent).toContain('Certificate 2 (not saved yet)');
		expect(box.value).toBe('');
		saveList.mockRejectedValueOnce(new Error("Certificate 2: HOPS couldn't read this certificate."));
		const saveBtn = () => Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!;
		await fireEvent.click(saveBtn());
		await waitFor(() => expect(saveList).toHaveBeenCalledWith('syslog.tls_certificate', [PEM, second]));
		// Refused: the reason is on the row, and the list still shows what was typed (nothing was saved).
		await waitFor(() => expect(row.textContent).toContain("Certificate 2: HOPS couldn't read this certificate."));
		expect(list.textContent).toContain('Certificate 2 (not saved yet)');
		// Remove it, then the saved one: Save sends an empty list.
		await fireEvent.click(row.querySelector('[aria-label="Remove Certificate 2 (not saved yet)"]')!);
		await fireEvent.click(row.querySelector('[aria-label^="Remove logs.example.lan"]')!);
		expect(list.textContent).toContain('None');
		await fireEvent.click(saveBtn());
		await waitFor(() => expect(saveList).toHaveBeenLastCalledWith('syslog.tls_certificate', []));
	});

	it('a typed server is saved as typed', async () => {
		render(Page);
		const server = (await screen.findByLabelText('Server')) as HTMLInputElement;
		await fireEvent.input(server, { target: { value: '192.168.1.5' } });
		const row = server.closest('[data-setting]')!;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('syslog.server', '192.168.1.5'));
	});

	it('choosing TLS with port 514 suggests 6514', async () => {
		render(Page);
		const proto = (await screen.findByLabelText('Protocol')) as HTMLSelectElement;
		expect(screen.queryByTestId('syslog-tls-port-note')).toBeNull();
		await fireEvent.change(proto, { target: { value: 'tls' } });
		expect((await screen.findByTestId('syslog-tls-port-note')).textContent).toContain('usually take TLS on port 6514');
	});

	it('Send a test line shows "sent" in words', async () => {
		sendTest.mockResolvedValue({ ok: true, text: 'Sent a test line to 192.168.1.5:514 (TCP). Look for "HOPS test line" on your syslog server.' });
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: /Send a test line/ }));
		const res = await screen.findByTestId('syslog-test-result');
		expect(res.getAttribute('role')).toBe('status');
		expect(res.classList.contains('alert-success')).toBe(true);
		expect(res.textContent).toBe('Sent a test line to 192.168.1.5:514 (TCP). Look for "HOPS test line" on your syslog server.');
	});

	it('Send a test line shows exactly why not', async () => {
		sendTest.mockResolvedValue({ ok: false, text: "Couldn't connect to 192.168.1.5:514: connection refused." });
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: /Send a test line/ }));
		const res = await screen.findByTestId('syslog-test-result');
		expect(res.getAttribute('role')).toBe('alert');
		expect(res.classList.contains('alert-error')).toBe(true);
		expect(res.textContent).toBe("Couldn't connect to 192.168.1.5:514: connection refused.");
	});

	it('a failed request is said, never nothing', async () => {
		sendTest.mockRejectedValue(new Error('server unreachable'));
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: /Send a test line/ }));
		expect((await screen.findByTestId('syslog-test-result')).textContent).toMatch(/^Couldn't send a test line: server unreachable/);
	});

	it('with an unsaved change in the group the test waits for Save, and says so', async () => {
		render(Page);
		const server = (await screen.findByLabelText('Server')) as HTMLInputElement;
		await fireEvent.input(server, { target: { value: '192.168.1.9' } });
		const btn = screen.getByRole('button', { name: /Send a test line/ }) as HTMLButtonElement;
		expect(btn.disabled).toBe(true);
		expect(screen.getByTestId('syslog-test').textContent).toContain('Save your changes above first');
		expect(sendTest).not.toHaveBeenCalled();
	});
});
