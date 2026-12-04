import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

// Settings › Global settings: "Default (…)" beside a setting nothing is saved for, Reset to default (then
// Save stores "not set"), the trusted proxies as a list, and what is said when a save or a Reset fails.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), replaceState: vi.fn(), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	listSettings: vi.fn(),
	getConfig: vi.fn(() => new Promise(() => {}))
}));
vi.mock('$lib/stores/config', async () => ({
	...(await vi.importActual<object>('$lib/stores/config')),
	saveGlobalSetting: vi.fn(async () => ({ success: true })),
	saveGlobalSettingList: vi.fn(async () => ({ success: true })),
	resetGlobalSetting: vi.fn(async () => ({ success: true }))
}));

import * as api from '$lib/utils/api';
import { resetGlobalSetting, saveGlobalSetting, saveGlobalSettingList } from '$lib/stores/config';
import { resetGlobalNavForTests } from '$lib/settings/globalNav';
import { toast } from '$lib/stores/toast';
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
		// Nothing to reset: it is the default already.
		expect(button(rowOf('backup.count'), 'Reset to default')).toBeUndefined();
		first.unmount();

		listSettings.mockResolvedValue({ settings: [{ ...COUNT, chosen: true }] });
		render(Page);
		await box();
		expect(screen.queryByTestId('default-backup.count')).toBeNull();
		// Saved as 100, which a later HOPS with a better default would not change: Reset makes it "not set".
		expect(button(rowOf('backup.count'), 'Reset to default')).toBeDefined();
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
		save.mockRejectedValueOnce(new Error('Use a whole number from 3 to 1000.'));
		render(Page);
		const input = await box();
		const row = rowOf('backup.count');
		await fireEvent.input(input, { target: { value: '250' } });
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(row.textContent).toContain('Use a whole number from 3 to 1000.'));
		expect(input.value).toBe('250');
		expect(row.classList.contains('dirty')).toBe(true);
		await fireEvent.click(button(row, 'Discard')!);
		expect(input.value).toBe('100');
		expect(screen.getByTestId('default-backup.count')).toBeInTheDocument();
	});

	it('saved, but HOPS could not start using it at once: its words are said as a warning, never "Saved" alone', async () => {
		listSettings.mockResolvedValue({ settings: [COUNT] });
		const words = '"Number of backups kept" was saved, but HOPS couldn\'t start using it straight away. Restart HOPS from Settings › Global settings › Restart HOPS.';
		save.mockResolvedValueOnce({ success: true, warning: words });
		render(Page);
		const input = await box();
		await fireEvent.input(input, { target: { value: '250' } });
		await fireEvent.click(button(rowOf('backup.count'), 'Save')!);
		await waitFor(() => expect(get(toast).some((t) => t.type === 'warning' && t.message === words)).toBe(true));
		expect(get(toast).some((t) => t.type === 'success')).toBe(false);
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
		expect(button(rowOf('proxy.trusted_cidrs'), 'Reset to default')).toBeUndefined();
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
