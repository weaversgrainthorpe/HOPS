import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// Settings › Global settings › Sign-in & security › Other names for HOPS (Task 5.A5c): the names HOPS answers to
// besides those it always knows, as a list like the trusted proxies'; the names it always knows, said on the row;
// and the names it turned away lately, each with Add (then Save, as any entry).
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	listSettings: vi.fn(),
	checkHostName: vi.fn(),
	getConfig: vi.fn(() => new Promise(() => {}))
}));
vi.mock('#lib/stores/config.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/config.ts')),
	saveGlobalSetting: vi.fn(async () => ({ success: true })),
	saveGlobalSettingList: vi.fn(async () => ({ success: true })),
	resetGlobalSetting: vi.fn(async () => ({ success: true }))
}));

import * as api from '#lib/utils/api.ts';
import { saveGlobalSettingList } from '#lib/stores/config.ts';
import { resetGlobalNavForTests } from '#lib/settings/globalNav.ts';
import { globalSettingsPath } from '#lib/settings/globalGroups.ts';
import { formatDate } from '#lib/utils/dateTime.ts';
import { toast } from '#lib/stores/toast.ts';
import Page from './+page.svelte';
import { answering } from '../../../test/settingsAnswer';

const listSettings = answering(api.listSettings);
const saveList = saveGlobalSettingList as unknown as ReturnType<typeof vi.fn>;
const checkHostName = api.checkHostName as unknown as ReturnType<typeof vi.fn>;

const KEY = 'server.other_names';
const NAMES = {
	key: KEY, type: 'host_list', value: '', default: '', description: 'Names HOPS opens by.', restartRequired: false,
	ownNames: ['pi-hops', 'pi-hops.local']
};
const rowOf = () => document.querySelector(`[data-setting="${KEY}"]`) as HTMLElement;
const button = (row: HTMLElement, name: string) =>
	Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === name) as HTMLButtonElement | undefined;

beforeEach(() => {
	vi.clearAllMocks();
	// HOPS's check (GET /api/host-name-check): every name fine, as HOPS keeps it, unless a test says otherwise.
	checkHostName.mockImplementation(async (n: string) => ({ name: n.trim().toLowerCase().replace(/\.$/, '') }));
	resetGlobalNavForTests();
	toast.clear();
});

describe('/settings/global: Other names for HOPS', () => {
	it('sits with the trusted proxies, where the refusal page sends the admin', () => {
		expect(globalSettingsPath('sign-in-security')).toBe('Settings › Global settings › Sign-in & security');
	});

	it('a name typed is added as HOPS keeps it and sent with the whole list; the names HOPS always knows are said', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...NAMES, list: [{ value: 'nas.example.lan' }] }] });
		render(Page);
		const input = (await screen.findByLabelText('Other names for HOPS')) as HTMLInputElement;
		const row = rowOf();
		expect(row.textContent).toContain('nas.example.lan');
		expect(screen.getByTestId('own-names')).toHaveTextContent('HOPS also always opens by pi-hops, pi-hops.local.');
		await fireEvent.input(input, { target: { value: ' HOPS.Example.LAN. ' } });
		await fireEvent.click(button(row, 'Add')!);
		await waitFor(() => expect(row.textContent).toContain('hops.example.lan'));
		await fireEvent.input(input, { target: { value: 'nas.example.lan' } });
		await fireEvent.click(button(row, 'Add')!);
		await waitFor(() => expect(row.textContent).toContain('Already in the list.'));
		listSettings.mockResolvedValue({ settings: [{ ...NAMES, list: [{ value: 'hops.example.lan' }, { value: 'nas.example.lan' }] }] });
		await fireEvent.click(button(row, 'Save')!);
		await waitFor(() => expect(saveList).toHaveBeenCalledWith(KEY, ['nas.example.lan', 'hops.example.lan']));
		await waitFor(() => expect(row.classList.contains('dirty')).toBe(false));
	});

	it("this computer's name couldn't be read: the row says what HOPS opens by instead", async () => {
		listSettings.mockResolvedValue({ settings: [{ ...NAMES, ownNames: undefined, ownNamesUnread: true }] });
		render(Page);
		await screen.findByLabelText('Other names for HOPS');
		expect(screen.getByTestId('own-names')).toHaveTextContent(
			"HOPS couldn't read this computer's name, so it opens only by its addresses, localhost and the names in this list."
		);
		expect(rowOf().textContent).toContain('None — HOPS opens only by the names it always knows.');
	});

	it('the names HOPS turned away are listed with their last time; Add puts one in the list, which Save sends', async () => {
		const lastAt = '2026-12-20T10:30:00Z';
		listSettings.mockResolvedValue({
			settings: [{ ...NAMES, turnedAway: [{ name: 'hops.example.lan', lastAt }, { name: 'junk.example', lastAt: '2026-12-20T09:00:00Z' }] }]
		});
		render(Page);
		await screen.findByLabelText('Other names for HOPS');
		const list = screen.getByTestId('turned-away');
		expect(screen.getByTestId('turned-away-note')).toHaveTextContent('Names HOPS turned away:');
		expect(list.textContent).toContain('hops.example.lan');
		expect(list.textContent).toContain(`last ${formatDate(lastAt, 'dateTime')}`);
		await fireEvent.click(screen.getByRole('button', { name: 'Add hops.example.lan' }));
		// In the list (not saved yet), and no longer offered.
		await waitFor(() => expect(rowOf().classList.contains('dirty')).toBe(true));
		expect(screen.getByTestId('turned-away').textContent).not.toContain('hops.example.lan');
		expect(screen.getByTestId('turned-away').textContent).toContain('junk.example');
		await fireEvent.click(button(rowOf(), 'Save')!);
		await waitFor(() => expect(saveList).toHaveBeenCalledWith(KEY, ['hops.example.lan']));
	});

	it('nothing turned away: no list of them', async () => {
		listSettings.mockResolvedValue({ settings: [NAMES] });
		render(Page);
		await screen.findByLabelText('Other names for HOPS');
		expect(screen.queryByTestId('turned-away')).toBeNull();
		expect(screen.queryByTestId('turned-away-note')).toBeNull();
	});

	it('a name HOPS refuses is said on the row, in its words; nothing of it is shown as saved', async () => {
		listSettings.mockResolvedValue({ settings: [NAMES] });
		saveList.mockRejectedValueOnce(new Error('"hops.home.lan:8080": type the name without a port (the : and the number after it): hops.home.lan.'));
		render(Page);
		const input = (await screen.findByLabelText('Other names for HOPS')) as HTMLInputElement;
		await fireEvent.input(input, { target: { value: 'hops.home.lan:8080' } });
		await fireEvent.click(button(rowOf(), 'Add')!);
		await waitFor(() => expect(rowOf().classList.contains('dirty')).toBe(true));
		await fireEvent.click(button(rowOf(), 'Save')!);
		await waitFor(() => expect(rowOf().textContent).toContain('type the name without a port (the : and the number after it): hops.home.lan.'));
		expect(rowOf().classList.contains('dirty')).toBe(true);
	});

	// Task 5.A8b, W8: Add checks the entry at once, in Save's own sentence; nothing goes in the list.
	it('Add refuses a whole address at once, in Save\'s sentence, and the list stays as it was', async () => {
		listSettings.mockResolvedValue({ settings: [NAMES] });
		const said = '"http://hops.example.lan:18431/": that is a whole address. Type only the name in it: hops.example.lan.';
		checkHostName.mockResolvedValueOnce({ problem: said });
		render(Page);
		const input = (await screen.findByLabelText('Other names for HOPS')) as HTMLInputElement;
		await fireEvent.input(input, { target: { value: 'http://hops.example.lan:18431/' } });
		await fireEvent.click(button(rowOf(), 'Add')!);
		await waitFor(() => expect(rowOf().querySelector('.field-error')?.textContent).toBe(said));
		expect(checkHostName).toHaveBeenCalledWith('http://hops.example.lan:18431/');
		expect(rowOf().querySelectorAll('.cidr-chip').length).toBe(0);
		expect(rowOf().classList.contains('dirty')).toBe(false);
	});

	it('a check HOPS couldn\'t make says so, and adds nothing', async () => {
		listSettings.mockResolvedValue({ settings: [NAMES] });
		checkHostName.mockRejectedValueOnce(new Error('HOPS could not be reached.'));
		render(Page);
		const input = (await screen.findByLabelText('Other names for HOPS')) as HTMLInputElement;
		await fireEvent.input(input, { target: { value: 'hops.example.lan' } });
		await fireEvent.click(button(rowOf(), 'Add')!);
		await waitFor(() => expect(rowOf().querySelector('.field-error')?.textContent).toBe(
			"Couldn't check that name just now (HOPS could not be reached), so it wasn't added. Click Add again."));
		expect(rowOf().querySelectorAll('.cidr-chip').length).toBe(0);
	});
});
