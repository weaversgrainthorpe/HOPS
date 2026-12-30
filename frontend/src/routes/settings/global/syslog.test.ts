import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { get } from 'svelte/store';

// Settings › Global settings › Send logs to a syslog server (Task 128): its rows, and Send a test line.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	listSettings: vi.fn(),
	sendSyslogTestLine: vi.fn(),
	getConfig: vi.fn(() => new Promise(() => {}))
}));
vi.mock('#lib/stores/config.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/config.ts')),
	saveGlobalSetting: vi.fn(async () => ({ success: true })),
	saveGlobalSettingList: vi.fn(async () => ({ success: true })),
	resetGlobalSetting: vi.fn(async () => ({ success: true }))
}));

import * as api from '#lib/utils/api.ts';
import { saveGlobalSetting, saveGlobalSettingList } from '#lib/stores/config.ts';
import { resetGlobalNavForTests } from '#lib/settings/globalNav.ts';
import { toast } from '#lib/stores/toast.ts';
import { pageUnsaved } from '#lib/stores/editSession.ts';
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
	{ ...OFF[4], chosen: true, list: [{ value: PEM, name: 'logs.example.lan', expiresAt: '2031-01-02T03:04:05Z' }] }
];

beforeEach(() => {
	vi.clearAllMocks();
	resetGlobalNavForTests();
	toast.clear();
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
		// The pill says what is off: sending, not the server.
		expect(screen.getByTestId('syslog-state').textContent?.trim()).toBe('Sending: Off');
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
			const why = r.querySelector(`[data-testid="read-only-${key}"]`) as HTMLElement;
			expect(why.textContent?.trim()).toBe("Sending is Off. To turn it on, type your syslog server's name or address in Server above and click Save. Then you can change this.");
			expect(Array.from(r.querySelectorAll('button')).some((b) => b.textContent?.trim() === 'Save')).toBe(false);
			// The reason is tied to the dimmed control, so a screen reader that lands on it is told why.
			const control = r.querySelector(`[id="setting-${key}"]`) as HTMLElement;
			expect(why.id).toBe(`setting-${key}-why`);
			expect((control.getAttribute('aria-describedby') ?? '').split(' ')).toContain(why.id);
			// The row is marked as one that can't be changed, and its control is truly disabled (never only read-only),
			// still showing the stored value.
			expect(r.classList.contains('unavailable')).toBe(true);
			expect((control as HTMLInputElement).disabled).toBe(true);
			// Its name says why, straight after the name and before its tags, in full colour (owner, 2026-12-12).
			const name = r.querySelector('.label-text') as HTMLElement;
			const reason = name.querySelector('.unavailable-why') as HTMLElement;
			expect(reason.textContent?.trim()).toBe('— only used while sending is On');
			expect(reason.previousElementSibling?.tagName).toBe('LABEL');
			expect(reason.parentElement!.textContent?.replace(/\s+/g, ' ').trim()).toBe(
				`${(reason.previousElementSibling as HTMLElement).textContent} — only used while sending is On`
			);
			expect(reason.parentElement!.nextElementSibling?.classList.contains('badge')).toBe(true);
		}
		expect((screen.getByLabelText('Port') as HTMLInputElement).readOnly).toBe(false);
		// The Server row is how to turn it on, so it is never marked.
		expect((group.querySelector('[data-setting="syslog.server"]') as HTMLElement).classList.contains('unavailable')).toBe(false);
		// Send a test line is unavailable in the same look, with the same kind of reason, tied to its button.
		const test = screen.getByTestId('syslog-test');
		const send = within(test).getByRole('button', { name: 'Send a test line' }) as HTMLButtonElement;
		expect(send.disabled).toBe(true);
		expect(test.querySelector('.row')!.classList.contains('unavailable')).toBe(true);
		expect(test.querySelector('.label-text .unavailable-why')!.textContent?.trim()).toBe('— only while sending is On');
		const testWhy = within(test).getByTestId('syslog-test-why');
		expect(testWhy.textContent?.trim()).toBe("Sending is Off. To turn it on, type your syslog server's name or address in Server above and click Save. Then you can send a test line.");
		expect(testWhy.classList.contains('setting-note')).toBe(true);
		expect((send.getAttribute('aria-describedby') ?? '').split(' ')).toContain(testWhy.id);
		expect(document.body.textContent).not.toContain('Syslog is Off');
		// Empty text settings read "none" as their default, never an empty box: said once, by the tag.
		expect(screen.getByTestId('default-syslog.server').textContent).toBe('Default (none)');
		expect(group.textContent).not.toContain('Default none');
	});

	it('Send a test line is a row of the group, straight under Server, drawn as the other rows are; it is not a setting', async () => {
		render(Page);
		const group = (await screen.findByRole('heading', { name: 'Send logs to a syslog server', level: 3 })).closest('section')!;
		const rows = Array.from(group.querySelectorAll('.setting-rows > *'));
		const test = screen.getByTestId('syslog-test');
		// In the group's panel of rows, right after Server, before Port.
		expect(rows.indexOf(test)).toBe(1);
		expect(rows[0].querySelector('[data-setting="syslog.server"]')).not.toBeNull();
		expect(rows[2].querySelector('[data-setting="syslog.port"]')).not.toBeNull();
		// The same skeleton as every row: the name, its explanation, the control's column, the buttons' column.
		for (const r of rows) {
			const row = r.firstElementChild!;
			const [text, input] = Array.from(row.children);
			const first = (e: Element) => e.className.split(' ')[0];
			expect([r.hasAttribute('data-setting-row'), first(row), first(text), first(text.firstElementChild!), first(input), Array.from(input.children).map(first)]).toEqual([
				true,
				'row',
				'row-label',
				'label-text',
				'row-input',
				['row-control', 'row-actions']
			]);
		}
		expect(test.querySelector('.label-text')!.textContent?.trim()).toBe('Send a test line');
		expect(test.querySelector('.desc')!.textContent).toBe(
			'Sends one line to the saved server now. With UDP, HOPS can\'t tell whether it arrived: look for "HOPS test line" on your syslog server. Settings › Logs shows how sending is going.'
		);
		// The button is the control, named by the row and described by its explanation.
		const send = within(test.querySelector('.row-control') as HTMLElement).getByRole('button', { name: 'Send a test line' }) as HTMLButtonElement;
		expect(send.disabled).toBe(false);
		expect(send.getAttribute('aria-describedby')).toBe(test.querySelector('.desc')!.id);
		expect(test.getAttribute('role')).toBe('group');
		expect(document.getElementById(test.getAttribute('aria-labelledby')!)?.textContent).toBe('Send a test line');
		// Not a setting: no tag, no Reset to default, Discard or Save, no small print, never marked as changed.
		expect(test.querySelector('.badge')).toBeNull();
		expect(test.querySelector('.row-actions')!.childElementCount).toBe(0);
		expect(test.querySelectorAll('button').length).toBe(1);
		expect(test.querySelector('.meta')).toBeNull();
		expect(test.querySelector('.row')!.hasAttribute('data-setting')).toBe(false);
		expect(test.querySelector('.row')!.classList.contains('unavailable')).toBe(false);
		expect(within(test).queryByTestId('syslog-test-why')).toBeNull();
		// Nothing is left after the group's rows.
		expect(group.querySelector('.setting-rows')!.nextElementSibling).toBeNull();
	});

	it('with a server saved it is On, and every row can be set', async () => {
		render(Page);
		expect((await screen.findByTestId('syslog-state')).textContent?.trim()).toBe('Sending: On');
		expect((screen.getByLabelText('Protocol') as HTMLSelectElement).disabled).toBe(false);
		expect(document.body.textContent).not.toContain('Sending is Off');
		expect(document.querySelector('.row.unavailable')).toBeNull();
		// A saved server and a saved list say "Changed", with "none" as the default they would go back to.
		expect(screen.getByTestId('changed-syslog.server').textContent).toBe('Changed (default none)');
		expect(screen.getByTestId('changed-syslog.tls_certificate').textContent).toBe('Changed (default none)');
		expect(screen.getByTestId('default-syslog.port').textContent).toBe('Default (514)');
		// "On" doesn't mean lines arrive: the group says how to check.
		expect(screen.getByTestId('syslog-test').textContent).toContain('Settings › Logs shows how sending is going.');
	});

	it('the group says, before Save, what saving a server and clearing it do', async () => {
		listSettings.mockResolvedValue({ settings: structuredClone(OFF) });
		render(Page);
		const about = await screen.findByTestId('syslog-about');
		for (const sentence of [
			'Sending is On while a server is saved.',
			'When you save a server, HOPS starts sending at once, to port 514 over UDP until you change them.',
			'To turn sending off, clear Server and click Save: the port, protocol, lowest level and certificates then go back to their defaults.',
			'HOPS hides the passwords and keys it recognises before it sends a line, but one in an unusual place can slip through.',
			"Each line's time is sent in UTC, as syslog servers expect, not in the HOPS time zone.",
			'Settings › Logs shows whether sending works.'
		]) {
			expect(about.textContent).toContain(sentence);
		}
		// It is in the group, above its rows: read before any Save.
		const group = about.closest('section')!;
		expect(group.id).toBe('syslog');
		expect(about.compareDocumentPosition(group.querySelector('[data-setting="syslog.server"]')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it('a waiting row in a container says why with the ordinary icon: the container is not the reason', async () => {
		listSettings.mockResolvedValue({ settings: [row('server.port', 'int', '8080', { min: 1, max: 65535 }), ...structuredClone(OFF)], runtime: { container: true, portMapped: true } });
		render(Page);
		await screen.findByTestId('syslog-about');
		const icon = (testid: string) => screen.getByTestId(testid).querySelector('svg, iconify-icon, [data-icon]');
		const portIcon = screen.getByTestId('container-port-note').innerHTML;
		const syslogIcon = screen.getByTestId('read-only-syslog.port').innerHTML;
		void icon;
		expect(portIcon).toContain('docker');
		expect(syslogIcon).not.toContain('docker');
	});

	it('saving a server says sending is On and how to check that lines arrive, in the toast and on the row', async () => {
		listSettings.mockResolvedValue({ settings: structuredClone(OFF) });
		render(Page);
		const server = (await screen.findByLabelText('Server')) as HTMLInputElement;
		listSettings.mockResolvedValue({ settings: structuredClone(SYSLOG), syslogOn: true }); // HOPS's answer after the save
		await fireEvent.input(server, { target: { value: 'logs.example.lan' } });
		const r = server.closest('[data-setting]') as HTMLElement;
		await fireEvent.click(Array.from(r.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(screen.getByTestId('syslog-state').textContent?.trim()).toBe('Sending: On'));
		const said = 'Sending is On. To check that lines arrive, click Send a test line below; Settings › Logs shows how sending is going.';
		await waitFor(() => expect(get(toast).map((t) => t.message)).toContain(`Saved "Server". ${said}`));
		expect(screen.getByTestId('saved-note-syslog.server')).toHaveTextContent(said);
	});

	it('clearing the server and saving turns syslog Off: the rows are read again from HOPS and say so', async () => {
		render(Page);
		const server = (await screen.findByLabelText('Server')) as HTMLInputElement;
		listSettings.mockResolvedValue({ settings: structuredClone(OFF) }); // HOPS's answer after the save
		await fireEvent.input(server, { target: { value: '' } });
		const row = server.closest('[data-setting]')!;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('syslog.server', ''));
		await waitFor(() => expect(screen.getByTestId('syslog-state').textContent?.trim()).toBe('Sending: Off'));
		// The certificate went with the server: the list is HOPS's own, never the one shown before.
		expect(screen.getByTestId('syslog-certificates').textContent).toContain('None');
		// What else the save did is said, in the toast and (lasting) on the row: never only `Saved "Server"`.
		const said = 'Sending is Off, and the port, protocol, lowest level and certificates are back to their defaults.';
		await waitFor(() => expect(get(toast).map((t) => t.message)).toContain(`Saved "Server". ${said}`));
		expect(screen.getByTestId('saved-note-syslog.server')).toHaveTextContent(said);
	});

	it('an unsaved change to the port is dropped when the server is cleared and saved: nothing is left that can never be saved', async () => {
		render(Page);
		const server = (await screen.findByLabelText('Server')) as HTMLInputElement;
		const port = screen.getByLabelText('Port') as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '6514' } });
		expect(port.closest('[data-setting]')!.classList.contains('dirty')).toBe(true);
		listSettings.mockResolvedValue({ settings: structuredClone(OFF) }); // HOPS's answer after the save
		await fireEvent.input(server, { target: { value: '' } });
		const r = server.closest('[data-setting]')!;
		await fireEvent.click(Array.from(r.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(screen.getByTestId('syslog-state').textContent?.trim()).toBe('Sending: Off'));
		const portRow = (screen.getByLabelText('Port') as HTMLInputElement).closest('[data-setting]')!;
		expect((screen.getByLabelText('Port') as HTMLInputElement).value).toBe('514');
		expect(portRow.classList.contains('dirty')).toBe(false);
		// Leaving asks nothing: no row holds an edit.
		await waitFor(() => expect(get(pageUnsaved)).toBe(false));
	});

	it('saved, but the syslog settings could not be read again: the page says its settings may be out of date, with Retry', async () => {
		render(Page);
		const server = (await screen.findByLabelText('Server')) as HTMLInputElement;
		await fireEvent.input(server, { target: { value: '' } });
		(api.listSettings as unknown as ReturnType<typeof vi.fn>).mockRejectedValue(new Error('HOPS is restarting.'));
		const r = server.closest('[data-setting]')!;
		await fireEvent.click(Array.from(r.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('syslog.server', ''));
		await waitFor(() => expect(document.body.textContent).toContain('The settings below were loaded earlier and may be out of date.'));
		expect(screen.getByRole('button', { name: /Retry/ })).toBeInTheDocument();
		// Nothing is claimed about sending that the page couldn't read.
		expect(get(toast).some((t) => t.message.includes('Sending is'))).toBe(false);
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
		// On the row, where a row says what its last Save did.
		expect(res.getAttribute('role')).toBe('status');
		expect(res.classList.contains('setting-note')).toBe(true);
		expect(res.closest('[data-testid="syslog-test"] .row-label')).not.toBeNull();
		expect(res.textContent?.trim()).toBe('Sent a test line to 192.168.1.5:514 (TCP). Look for "HOPS test line" on your syslog server.');
	});

	it('Send a test line shows exactly why not', async () => {
		sendTest.mockResolvedValue({ ok: false, text: "Couldn't connect to 192.168.1.5:514: connection refused." });
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: /Send a test line/ }));
		const res = await screen.findByTestId('syslog-test-result');
		// Under the control, where every row says why something was refused.
		expect(res.getAttribute('role')).toBe('alert');
		expect(res.classList.contains('field-error')).toBe(true);
		expect(res.closest('[data-testid="syslog-test"] .row-control')).not.toBeNull();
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
		expect(screen.getByTestId('syslog-test-why').textContent?.trim()).toBe('Save your changes to the syslog settings first: the test line goes to what is saved.');
		expect(screen.getByTestId('syslog-test').querySelector('.row')!.classList.contains('unavailable')).toBe(true);
		expect(screen.getByTestId('syslog-test').querySelector('.label-text .unavailable-why')!.textContent?.trim()).toBe('— save your syslog changes first');
		expect((btn.getAttribute('aria-describedby') ?? '').split(' ')).toContain('syslog-test-why');
		expect(sendTest).not.toHaveBeenCalled();
	});
});
