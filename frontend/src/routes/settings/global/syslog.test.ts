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
	saveGlobalSetting: vi.fn(async () => {})
}));

import * as api from '$lib/utils/api';
import { saveGlobalSetting } from '$lib/stores/config';
import { resetGlobalNavForTests } from '$lib/settings/globalNav';
import Page from './+page.svelte';

const listSettings = api.listSettings as unknown as ReturnType<typeof vi.fn>;
const sendTest = api.sendSyslogTestLine as unknown as ReturnType<typeof vi.fn>;
const save = saveGlobalSetting as unknown as ReturnType<typeof vi.fn>;

const row = (key: string, type: string, value: string, extra: object = {}) => ({
	key,
	type,
	value,
	default: value,
	restartRequired: false,
	description: `About ${key}`,
	...extra
});
const SYSLOG = [
	row('syslog.enabled', 'bool', 'false'),
	row('syslog.server', 'host', ''),
	row('syslog.port', 'int', '514', { min: 1, max: 65535 }),
	row('syslog.protocol', 'enum', 'udp', { enum: ['udp', 'tcp', 'tls'] }),
	row('syslog.min_level', 'enum', 'info', { enum: ['debug', 'info', 'warn', 'error'] }),
	row('syslog.tls_certificate', 'pem', '')
];

beforeEach(() => {
	vi.clearAllMocks();
	resetGlobalNavForTests();
	listSettings.mockResolvedValue({ settings: structuredClone(SYSLOG) });
});

describe('/settings/global: Send logs to a syslog server', () => {
	it('is its own group with every field, Off by default, the certificate a text box', async () => {
		render(Page);
		const group = (await screen.findByRole('heading', { name: 'Send logs to a syslog server', level: 3 })).closest('section')!;
		expect(group.id).toBe('syslog');
		const on = screen.getByLabelText('Send logs') as HTMLInputElement;
		expect(on.type).toBe('checkbox');
		expect(on.checked).toBe(false);
		const server = screen.getByLabelText('Server') as HTMLInputElement;
		expect(server.type).toBe('text');
		expect(server.placeholder).toMatch(/^e\.g\. /);
		expect((screen.getByLabelText('Port') as HTMLInputElement).value).toBe('514');
		const proto = screen.getByLabelText('Protocol') as HTMLSelectElement;
		expect([...proto.options].map((o) => o.textContent)).toEqual(['UDP', 'TCP', 'TLS (TCP with TLS)']);
		const lvl = screen.getByLabelText('Lowest level to send') as HTMLSelectElement;
		expect(lvl.value).toBe('info');
		expect(screen.getByLabelText('Server certificate').tagName).toBe('TEXTAREA');
		// Empty text settings read "none" as their default, never an empty code box.
		expect(group.textContent).toContain('Default none');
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
