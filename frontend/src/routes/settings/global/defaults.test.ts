import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

// Settings › Global settings: "Default (…)" beside a setting nothing is saved for, Reset to default (then
// Save stores "not set"), the trusted proxies as a list, and what is said when a save or a Reset fails.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	listSettings: vi.fn(),
	getConfig: vi.fn(() => new Promise(() => {}))
}));
vi.mock('#lib/stores/config.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/config.ts')),
	saveGlobalSetting: vi.fn(async () => ({ success: true })),
	saveGlobalSettingList: vi.fn(async () => ({ success: true })),
	resetGlobalSetting: vi.fn(async () => ({ success: true }))
}));

import * as api from '#lib/utils/api.ts';
import { resetGlobalSetting, saveGlobalSetting, saveGlobalSettingList } from '#lib/stores/config.ts';
import { resetGlobalNavForTests } from '#lib/settings/globalNav.ts';
import { toast } from '#lib/stores/toast.ts';
import Page from './+page.svelte';
import { answering } from '../../../test/settingsAnswer';

const listSettings = answering(api.listSettings);
const save = saveGlobalSetting as unknown as ReturnType<typeof vi.fn>;
const saveList = saveGlobalSettingList as unknown as ReturnType<typeof vi.fn>;
const reset = resetGlobalSetting as unknown as ReturnType<typeof vi.fn>;

const COUNT = { key: 'backup.count', type: 'int', value: '100', default: '100', min: 3, max: 1000, description: 'How many backups HOPS keeps.', restartRequired: false };
const SAVED = { ...COUNT, value: '250', chosen: true };
const PROXIES = { key: 'proxy.trusted_cidrs', type: 'cidr_list', value: '', default: '', description: 'Proxies HOPS trusts.', restartRequired: true, inUse: '' };

const rowOf = (key: string) => document.querySelector(`[data-setting="${key}"]`) as HTMLElement;
const button = (row: HTMLElement, name: string) =>
	Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === name) as HTMLButtonElement | undefined;
const box = async () => (await screen.findByLabelText('Number of backups kept')) as HTMLInputElement;

beforeEach(() => {
	vi.clearAllMocks();
	resetGlobalNavForTests();
	toast.clear();
});

describe('/settings/global: Default (…) and Reset to default', () => {
	it('a setting nothing is saved for says "Default (…)" beside its name; a saved one does not, even at the default\'s own number', async () => {
		listSettings.mockResolvedValue({ settings: [COUNT] });
		const first = render(Page);
		await box();
		expect(screen.getByTestId('default-backup.count')).toHaveTextContent('Default (100 backups)');
		// Nothing to reset: it is the default already. The button is dimmed, not removed, as Discard and Save are.
		expect(button(rowOf('backup.count'), 'Reset to default')!.disabled).toBe(true);
		first.unmount();

		listSettings.mockResolvedValue({ settings: [{ ...COUNT, chosen: true }] });
		render(Page);
		await box();
		expect(screen.queryByTestId('default-backup.count')).toBeNull();
		// Saved as 100, which a later HOPS with a better default would not change: Reset makes it "not set".
		expect(button(rowOf('backup.count'), 'Reset to default')!.disabled).toBe(false);
	});

	it('saving a value takes "Default (…)" away; Reset to default then Save stores "not set" and brings it back', async () => {
		listSettings.mockResolvedValue({ settings: [COUNT] });
		render(Page);
		const input = await box();
		const row = rowOf('backup.count');
		await fireEvent.input(input, { target: { value: '250' } });
		// While the row is edited it says what is typed, not the default.
		expect(screen.queryByTestId('default-backup.count')).toBeNull();
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('backup.count', '250'));
		await waitFor(() => expect(row.classList.contains('dirty')).toBe(false));
		expect(screen.queryByTestId('default-backup.count')).toBeNull();

		await fireEvent.click(button(row, 'Reset to default')!);
		// Nothing is stored until Save: the row shows the default, unsaved, and Discard takes it back.
		expect(input.value).toBe('100');
		expect(row.classList.contains('dirty')).toBe(true);
		expect(reset).not.toHaveBeenCalled();
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(reset).toHaveBeenCalledWith('backup.count'));
		expect(save).toHaveBeenCalledTimes(1); // never saved as a copy of the default
		expect(await screen.findByTestId('default-backup.count')).toHaveTextContent('Default (100 backups)');
		expect(row.classList.contains('dirty')).toBe(false);
	});

	it('Reset to default, then Discard: nothing is stored and the saved value is back', async () => {
		listSettings.mockResolvedValue({ settings: [SAVED] });
		render(Page);
		const input = await box();
		const row = rowOf('backup.count');
		await fireEvent.click(button(row, 'Reset to default')!);
		expect(input.value).toBe('100');
		await fireEvent.click(button(row, 'Discard')!);
		expect(input.value).toBe('250');
		expect(row.classList.contains('dirty')).toBe(false);
		expect(reset).not.toHaveBeenCalled();
	});

	it('Reset to default, then typing another value: Save saves that value, never a Reset', async () => {
		listSettings.mockResolvedValue({ settings: [SAVED] });
		render(Page);
		const input = await box();
		const row = rowOf('backup.count');
		await fireEvent.click(button(row, 'Reset to default')!);
		await fireEvent.input(input, { target: { value: '300' } });
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('backup.count', '300'));
		expect(reset).not.toHaveBeenCalled();
	});

	it('Reset to default stays in the row, dimmed, once clicked: the row says the default is not saved until Save', async () => {
		listSettings.mockResolvedValue({ settings: [SAVED] });
		render(Page);
		await box();
		const row = rowOf('backup.count');
		expect(screen.queryByTestId('reset-pending-backup.count')).toBeNull();
		const resetButton = button(row, 'Reset to default')!;
		resetButton.focus();
		await fireEvent.click(resetButton);
		// Dimmed where Discard and Save are dimmed when there is nothing to do; never removed (focus has somewhere to stay).
		expect(button(row, 'Reset to default')).toBe(resetButton);
		expect(resetButton.disabled).toBe(true);
		expect(document.body.contains(resetButton)).toBe(true);
		expect(screen.getByTestId('reset-pending-backup.count')).toHaveTextContent('Not saved yet. Click Save to go back to the default.');
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(reset).toHaveBeenCalledWith('backup.count'));
		await waitFor(() => expect(screen.queryByTestId('reset-pending-backup.count')).toBeNull());
	});

	it('any edit after Reset to default is an ordinary edit: typing the default\'s own number saves that number', async () => {
		listSettings.mockResolvedValue({ settings: [SAVED] });
		render(Page);
		const input = await box();
		const row = rowOf('backup.count');
		await fireEvent.click(button(row, 'Reset to default')!);
		await fireEvent.input(input, { target: { value: '300' } });
		// Typed over: no longer a Reset waiting for Save.
		await waitFor(() => expect(screen.queryByTestId('reset-pending-backup.count')).toBeNull());
		await fireEvent.input(input, { target: { value: '100' } });
		expect(screen.queryByTestId('reset-pending-backup.count')).toBeNull();
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('backup.count', '100'));
		expect(reset).not.toHaveBeenCalled();
	});

	it('a refusal that names the setting is shown without the name beside the setting, and once in the toast', async () => {
		listSettings.mockResolvedValue({ settings: [COUNT] });
		save.mockRejectedValueOnce(new Error('"Number of backups kept": use a whole number from 3 to 1,000.'));
		render(Page);
		const input = await box();
		const row = rowOf('backup.count');
		await fireEvent.input(input, { target: { value: '250' } });
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(row.querySelector('.field-error')?.textContent).toBe('Use a whole number from 3 to 1,000.'));
		expect(get(toast).filter((t) => t.type === 'error').map((t) => t.message)).toEqual(['Not saved "Number of backups kept": Use a whole number from 3 to 1,000.']);
	});

	it('a Reset that fails is said on the row and in a toast that names the setting; the saved value stays', async () => {
		listSettings.mockResolvedValue({ settings: [SAVED] });
		reset.mockRejectedValueOnce(new Error("Couldn't save the setting, nothing was changed. Try again; if it keeps happening, restart HOPS from Settings › Global settings."));
		render(Page);
		await box();
		const row = rowOf('backup.count');
		await fireEvent.click(button(row, 'Reset to default')!);
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(row.textContent).toContain("Couldn't save the setting, nothing was changed."));
		expect(get(toast).some((t) => t.type === 'error' && t.message.startsWith('Not saved "Number of backups kept": Couldn\'t save the setting'))).toBe(true);
		// Not shown as reset: no "Default (…)", and the row still holds the unsaved change (Discard brings back 250).
		expect(screen.queryByTestId('default-backup.count')).toBeNull();
		expect(row.classList.contains('dirty')).toBe(true);
		await fireEvent.click(button(row, 'Discard')!);
		expect((await box()).value).toBe('250');
	});

	it('a save that fails is said on the row; the row keeps what was typed and is still unsaved', async () => {
		listSettings.mockResolvedValue({ settings: [COUNT] });
		save.mockRejectedValueOnce(new Error('Use a whole number from 3 to 1,000.'));
		render(Page);
		const input = await box();
		const row = rowOf('backup.count');
		await fireEvent.input(input, { target: { value: '250' } });
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(row.textContent).toContain('Use a whole number from 3 to 1,000.'));
		expect(input.value).toBe('250');
		expect(row.classList.contains('dirty')).toBe(true);
		await fireEvent.click(button(row, 'Discard')!);
		expect(input.value).toBe('100');
		expect(screen.getByTestId('default-backup.count')).toBeInTheDocument();
	});

	it('saved, but HOPS could not start using it at once: its words are said as a warning, never "Saved" alone', async () => {
		listSettings.mockResolvedValue({ settings: [COUNT] });
		const words = '"Number of backups kept" was saved, but HOPS couldn\'t start using it straight away. To be sure it is in use, click Restart HOPS at the top of this page.';
		save.mockResolvedValueOnce({ success: true, warning: words });
		render(Page);
		const input = await box();
		await fireEvent.input(input, { target: { value: '250' } });
		await fireEvent.click(button(rowOf('backup.count'), 'Save')!);
		await waitFor(() => expect(get(toast).some((t) => t.type === 'warning' && t.message === words)).toBe(true));
		expect(get(toast).some((t) => t.type === 'success')).toBe(false);
		// The toast goes after a few seconds; the words stay on the row until the settings are read again.
		const note = screen.getByTestId('saved-note-backup.count');
		expect(note).toHaveTextContent(words);
		expect(rowOf('backup.count').contains(note)).toBe(true);
		// Stored: the row shows the value as saved.
		expect(rowOf('backup.count').classList.contains('dirty')).toBe(false);
	});

	it("the settings can't be read: the page says so with Retry, and shows no setting (never the defaults as if saved)", async () => {
		(api.listSettings as unknown as ReturnType<typeof vi.fn>).mockRejectedValueOnce(new Error("Couldn't read the settings"));
		listSettings.mockResolvedValue({ settings: [COUNT] });
		render(Page);
		const retry = await screen.findByRole('button', { name: /Retry/ });
		expect(document.body.textContent).toContain("Couldn't read the settings");
		expect(screen.queryByLabelText('Number of backups kept')).toBeNull();
		await fireEvent.click(retry);
		expect(await box()).toBeInTheDocument();
	});
});

describe('/settings/global: Trusted proxy addresses are a list', () => {
	const two = { ...PROXIES, list: [{ value: '192.0.2.0/24' }, { value: '198.51.100.7/32' }], inUse: '192.0.2.0/24, 198.51.100.7/32' };

	it('shows each saved address; an added one is sent with the whole list, and HOPS\'s own list is shown after', async () => {
		listSettings.mockResolvedValue({ settings: [two] });
		render(Page);
		const input = (await screen.findByLabelText('Trusted proxy addresses')) as HTMLInputElement;
		const row = rowOf('proxy.trusted_cidrs');
		expect(row.textContent).toContain('192.0.2.0/24');
		expect(row.textContent).toContain('198.51.100.7/32');
		expect(button(row, 'Save')!.disabled).toBe(true);
		await fireEvent.input(input, { target: { value: '203.0.113.0/24' } });
		await fireEvent.click(button(row, 'Add')!);
		expect(row.classList.contains('dirty')).toBe(true);
		const after = { ...two, list: [...two.list, { value: '203.0.113.0/24' }], pendingRestart: true };
		listSettings.mockResolvedValue({ settings: [after] });
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(saveList).toHaveBeenCalledWith('proxy.trusted_cidrs', ['192.0.2.0/24', '198.51.100.7/32', '203.0.113.0/24']));
		await waitFor(() => expect(row.classList.contains('dirty')).toBe(false));
		expect(await screen.findByTestId('pending-proxy.trusted_cidrs')).toHaveTextContent('HOPS still uses 192.0.2.0/24, 198.51.100.7/32 until it restarts.');
	});

	it('saved, but the saved list could not be read again: the row is not left looking unsaved, and the page says its settings may be out of date, with Retry', async () => {
		listSettings.mockResolvedValue({ settings: [two] });
		render(Page);
		const input = (await screen.findByLabelText('Trusted proxy addresses')) as HTMLInputElement;
		const row = rowOf('proxy.trusted_cidrs');
		await fireEvent.input(input, { target: { value: '203.0.113.0/24' } });
		await fireEvent.click(button(row, 'Add')!);
		(api.listSettings as unknown as ReturnType<typeof vi.fn>).mockRejectedValue(new Error('HOPS is restarting.'));
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(saveList).toHaveBeenCalled());
		await waitFor(() => expect(document.body.textContent).toContain('The settings below were loaded earlier and may be out of date.'));
		expect(screen.getByRole('button', { name: /Retry/ })).toBeInTheDocument();
		// It was saved: the row holds the saved list and isn't marked unsaved.
		expect(row.classList.contains('dirty')).toBe(false);
		expect(row.textContent).toContain('203.0.113.0/24');
		// Retry reads again; the banner goes.
		const after = { ...two, list: [...two.list, { value: '203.0.113.0/24' }] };
		listSettings.mockResolvedValue({ settings: [after] });
		await fireEvent.click(screen.getByRole('button', { name: /Retry/ }));
		await waitFor(() => expect(document.body.textContent).not.toContain('may be out of date'));
	});

	it('a list HOPS refuses names the bad address on the row; nothing of it is shown as saved', async () => {
		listSettings.mockResolvedValue({ settings: [two] });
		saveList.mockRejectedValueOnce(new Error('"10.0.0.0/33" isn\'t an address with a range HOPS can use.'));
		render(Page);
		await screen.findByLabelText('Trusted proxy addresses');
		const row = rowOf('proxy.trusted_cidrs');
		await fireEvent.click(row.querySelector('[aria-label="Remove 198.51.100.7/32"]')!);
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(row.textContent).toContain('"10.0.0.0/33" isn\'t an address with a range HOPS can use.'));
		expect(row.classList.contains('dirty')).toBe(true);
		await fireEvent.click(button(row, 'Discard')!);
		expect(row.textContent).toContain('198.51.100.7/32');
	});

	it('none saved: "Default (none)", and no Reset to default; Reset to default on a saved list empties it, unsaved', async () => {
		listSettings.mockResolvedValue({ settings: [PROXIES] });
		const first = render(Page);
		await screen.findByLabelText('Trusted proxy addresses');
		expect(screen.getByTestId('default-proxy.trusted_cidrs')).toHaveTextContent('Default (none)');
		expect(button(rowOf('proxy.trusted_cidrs'), 'Reset to default')!.disabled).toBe(true);
		first.unmount();

		listSettings.mockResolvedValue({ settings: [two] });
		render(Page);
		await screen.findByLabelText('Trusted proxy addresses');
		const row = rowOf('proxy.trusted_cidrs');
		await fireEvent.click(button(row, 'Reset to default')!);
		expect(row.textContent).toContain('None');
		expect(saveList).not.toHaveBeenCalled();
		listSettings.mockResolvedValue({ settings: [PROXIES] });
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(saveList).toHaveBeenCalledWith('proxy.trusted_cidrs', []));
	});
});
