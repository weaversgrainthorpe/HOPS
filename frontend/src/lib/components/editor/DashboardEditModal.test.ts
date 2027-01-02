import { describe, it, expect, beforeEach, vi, onTestFinished } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, fireEvent, waitFor, within, cleanup } from '@testing-library/svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => {
	const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
	return {
		...actual,
		ConflictError: actual.ConflictError,
		EditLeaseError: actual.EditLeaseError,
		getDashboardSettings: vi.fn(),
		saveDashboard: vi.fn(),
		listSettings: vi.fn(),
		// The background list (the one PictureList, rework 3.4): none of yours, no built-ins needed here.
		getPictureList: vi.fn(async () => (await import('../../../test/pictureListFixture')).pictureList([])),
		getPictureUsage: vi.fn(async () => (await import('../../../test/pictureListFixture')).pictureUsage()),
		deletePicture: vi.fn()
	};
});

import * as api from '#lib/utils/api.ts';
import DashboardEditModal from './DashboardEditModal.svelte';
import { config, saveConflict } from '#lib/stores/config.ts';
import { session, undo, redo, dirty, resetEditSessionForTests, save as saveDraft, park } from '#lib/stores/editSession.ts';
import { startSession } from './editorTestKit';
import { resetStatusBaseCache } from '#lib/stores/statusCheckBase.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

const allNull = {
	statusChecksEnabled: null,
	statusCheckIntervalMinutes: null,
	statusCheckTimeoutSeconds: null,
	editIdleTimeoutMinutes: null,
	animatedFolderBackgrounds: null
};

const effective = {
	statusChecksEnabled: true,
	statusCheckIntervalMinutes: 5,
	statusCheckTimeoutSeconds: 10,
	editIdleTimeoutMinutes: 15,
	animatedFolderBackgrounds: false
};

const HEADER = { title: 'own' as const, titleText: 'Saved title' };
const BACKGROUND = { kind: 'colour' as const, color: '#112233' };

function dash(revision: number, settings: Record<string, unknown> = {}): TreeDashboard {
	return {
		adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
		id: 'd1', name: 'D', path: '/d', position: 0, revision, header: HEADER, background: BACKGROUND,
		...(Object.keys(settings).length ? { settings } : {}),
		tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [] }]
	};
}

// A settings save's response: the new revision and the committed document.
function saved(revision: number, settings: Record<string, unknown> = {}) {
	return { revision, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash(revision, settings)] } };
}

function serverSettings(overrides = {}, eff = effective) {
	return { overrides: { ...allNull, ...overrides }, effective: eff, inherited: eff, revision: 4 };
}

const draft = () => get(session)!.draft as TreeDashboard & { header?: unknown; background?: unknown };
const undoDepth = () => get(session)!.undo.length;

function open(onClose: () => void = () => {}) {
	return render(DashboardEditModal, {
		props: { dashboardId: 'd1', header: HEADER, background: BACKGROUND, onClose }
	});
}
const save = () => fireEvent.click(screen.getByRole('button', { name: 'Save' }));
/** The dashboard's own settings in the last dashboard sent (they travel inside it). */
const sentSettings = () => (vi.mocked(api.saveDashboard).mock.lastCall![1] as { settings?: unknown }).settings;
const section = (name: 'Name' | 'Header' | 'Background' | 'Settings') =>
	fireEvent.click(screen.getByRole('tab', { name }));

beforeEach(() => {
	vi.clearAllMocks();
	resetEditSessionForTests();
	saveConflict.set(null);
	config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash(4)] } as never);
	startSession('d1');
	vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
	globalIs('true');
	resetStatusBaseCache();
});

function globalIs(v: string) {
	vi.mocked(api.listSettings).mockResolvedValue({
		settings: [
			{ key: 'status.checks_enabled', value: v },
			{ key: 'editmode.idle_timeout_minutes', value: '15', default: '15', type: 'duration_minutes', max: 1440, zeroOff: true }
		]
	} as never);
}

describe('DashboardEditModal: one dialog, one Save, one Cancel', () => {
	it('has four sections: Name first (shown on open), then Header, Background and Settings', async () => {
		open();
		const dlg = screen.getByRole('dialog', { name: 'Edit dashboard: D' });
		expect(within(dlg).getAllByRole('tab').map((t) => t.textContent?.trim())).toEqual(['Name', 'Header', 'Background', 'Settings']);
		expect(screen.getByRole('tab', { name: 'Name' })).toHaveAttribute('aria-selected', 'true');
		await section('Settings');
		expect(await screen.findByText('Global setting: 15 minutes')).toBeVisible();
	});

	// Task 124: the title names the dashboard (as the dialog opened), the full name in the title attribute.
	it('its title names the dashboard: "Edit dashboard: Sample", unchanged while the name is edited', async () => {
		render(DashboardEditModal, { props: { dashboardId: 'd1', name: 'Sample', header: HEADER, background: BACKGROUND, onClose: () => {} } });
		const dlg = screen.getByRole('dialog', { name: 'Edit dashboard: Sample' });
		const h = dlg.querySelector('h2')!;
		expect(h.textContent!.replace(/\s+/g, ' ').trim()).toBe('Edit dashboard: Sample');
		expect(h.querySelector('.title-text')!.getAttribute('title')).toBe('Sample');
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: 'Renamed' } });
		expect(screen.getByRole('dialog', { name: 'Edit dashboard: Sample' })).toBe(dlg);
	});

	// Task 9.96: the dialog gives its first field the cursor a moment after it opens, which scrolled back to the top.
	it('opened for one setting: the cursor is in that setting, and stays there', async () => {
		HTMLElement.prototype.scrollIntoView = () => {};
		onTestFinished(() => { delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView; });
		render(DashboardEditModal, {
			props: { dashboardId: 'd1', header: HEADER, background: BACKGROUND, onClose: () => {}, initialSection: 'settings', focusSetting: 'animatedFolderBackgrounds' }
		});
		const row = await waitFor(() => {
			const el = document.querySelector<HTMLElement>('.row.asked-for');
			expect(el).not.toBeNull();
			return el!;
		});
		await new Promise((r) => setTimeout(r, 60));
		expect(row.contains(document.activeElement)).toBe(true);
	});

	// Task 9.23 (R23-1): from any section, Save goes back to the colour code that can't be used and says why.
	it('Save with a colour code typed that is not one: stays open on Background with why, and nothing is applied', async () => {
		const onClose = vi.fn();
		open(onClose);
		await section('Background');
		const box = screen.getByRole('textbox', { name: 'Custom colour (hex)' });
		await fireEvent.input(box, { target: { value: '#1e29' } });
		await fireEvent.blur(box);
		await section('Name');
		const before = undoDepth();
		await save();
		await waitFor(() => expect(screen.getByRole('tab', { name: 'Background' })).toHaveAttribute('aria-selected', 'true'));
		expect(screen.getAllByRole('alert').map((x) => x.textContent?.trim())).toContain(
			"Colour: That isn't a colour code, so the colour hasn't changed. Type # and then 6 characters, each 0 to 9 or a to f, or pick a colour above.");
		expect(undoDepth()).toBe(before);
		expect(onClose).not.toHaveBeenCalled();
	});

	// R32-4: a browser gives nothing in a hidden section the cursor (jsdom does, so the box here follows the browser's rule).
	it('Save from another section with a colour code that is not one: the cursor goes to its box, once Background shows', async () => {
		open(vi.fn());
		await section('Background');
		const box = screen.getByRole('textbox', { name: 'Custom colour (hex)' });
		await fireEvent.input(box, { target: { value: '#1e29' } });
		await fireEvent.blur(box);
		vi.spyOn(box, 'focus').mockImplementation(() => { if (!box.closest('[hidden]')) HTMLElement.prototype.focus.call(box); });
		await section('Name');
		await save();
		await waitFor(() => expect(screen.getByRole('tab', { name: 'Background' })).toHaveAttribute('aria-selected', 'true'));
		await waitFor(() => expect(document.activeElement).toBe(box));
	});

	it('one Save applies the header and background to the draft as ONE undo step', async () => {
		open();
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'New title' } });
		await section('Background');
		await fireEvent.click(screen.getByRole('button', { name: 'Blue' }));
		const before = undoDepth();
		await save();
		await waitFor(() => expect((draft().header as { titleText?: string }).titleText).toBe('New title'));
		expect(draft().background).toEqual({ kind: 'colour', color: '#3b82f6' });
		expect(undoDepth()).toBe(before + 1);
		expect(api.saveDashboard).not.toHaveBeenCalled(); // nothing is sent until the toolbar's Save
		undo();
		expect(draft().header).toEqual(HEADER);
		expect(draft().background).toEqual(BACKGROUND);
		expect(get(dirty)).toBe(false);
		redo();
		expect((draft().header as { titleText?: string }).titleText).toBe('New title');
		expect(draft().background).toEqual({ kind: 'colour', color: '#3b82f6' });
	});

	// Decision 5 (phase 3.2b step 14): Reset sets a look value absent and shows "Default".
	it('Reset on the background\'s overlay darkness shows Default, and the save holds the key absent', async () => {
		open();
		await screen.findByText('Wait for an answer for');
		await section('Background');
		await fireEvent.input(screen.getByLabelText(/^Overlay darkness/), { target: { value: '40' } });
		expect(screen.getByText('40%')).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Reset to default: overlay darkness' }));
		expect(screen.getByLabelText(/^Overlay darkness/).closest('[data-range-field]')!.textContent).toContain('Default');
		await save();
		await waitFor(() => expect(draft().background).toEqual(BACKGROUND));
		expect(draft().background).not.toHaveProperty('overlayOpacity');
	});

	it('a Save with nothing changed adds no undo step and sends nothing', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(undoDepth()).toBe(0);
		expect(get(dirty)).toBe(false);
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('settings go into the draft with the header as ONE undo step; nothing is sent until the toolbar\'s Save, which sends them in the same write', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Both' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await fireEvent.input(screen.getByLabelText('Leave edit mode after'), { target: { value: '30' } });
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(api.saveDashboard).not.toHaveBeenCalled();
		expect((draft().header as { titleText?: string }).titleText).toBe('Both');
		expect((draft().settings as Record<string, unknown>).editIdleTimeoutMinutes).toBe(30);
		expect(undoDepth()).toBe(1);
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { editIdleTimeoutMinutes: 30 }) as never);
		expect(await saveDraft()).toBe('saved');
		expect(api.saveDashboard).toHaveBeenCalledTimes(1);
		expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.objectContaining({ name: 'D' }), 4);
		expect(sentSettings()).toEqual({ editIdleTimeoutMinutes: 30 });
	});

	it('the editor moved to a newer version while the dialog was open: refused with the reason, nothing applied', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Old' } });
		// A change made elsewhere comes in; the clean session follows it.
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(7), header: { title: 'own', titleText: 'Theirs' } }] } as never);
		await waitFor(() => expect(get(session)!.baseRevision).toBe(7));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Not applied: this dashboard was changed somewhere else. Close this dialog and open it again to see the latest version.'
		);
		expect(onClose).not.toHaveBeenCalled();
		expect(draft().header).toEqual({ title: 'own', titleText: 'Theirs' });
		expect(undoDepth()).toBe(0);
	});

	it('Cancel discards everything: no request, no draft change', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		const before = draft();
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Gone' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(onClose).toHaveBeenCalled();
		expect(api.saveDashboard).not.toHaveBeenCalled();
		expect(draft()).toBe(before);
		expect(undoDepth()).toBe(0);
	});

	it('a background that cannot be saved stops the Save before anything is written', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await section('Background');
		await fireEvent.click(screen.getByRole('button', { name: /^Image$/ }));
		await section('Header');
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(/Choose a background/);
		expect(screen.getByRole('tab', { name: 'Background' })).toHaveAttribute('aria-selected', 'true');
		expect(api.saveDashboard).not.toHaveBeenCalled();
		expect(onClose).not.toHaveBeenCalled();
		expect(undoDepth()).toBe(0);
	});

	it('from Settings › Dashboards, while saving it cannot be closed (Cancel, X, Escape), and closes once saved; the settings go in the one write', async () => {
		resetEditSessionForTests();
		let finish!: (v: unknown) => void;
		vi.mocked(api.saveDashboard).mockReturnValueOnce(new Promise((r) => (finish = r)) as never);
		const onClose = vi.fn();
		render(DashboardEditModal, { props: { dashboardId: 'd1', saveTo: 'server', onClose } });
		const done = { revision: 5, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(5, { editIdleTimeoutMinutes: 15 }), header: { title: 'own', titleText: 'During' } }] } };
		try {
			await screen.findByText('Wait for an answer for');
			await section('Header');
			await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'During' } });
			await section('Settings');
			await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
			await save();
			await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled());
			expect(screen.getByRole('button', { name: /Saving/ })).toBeDisabled();
			const cancel = screen.getByRole('button', { name: 'Cancel' });
			expect(cancel).toBeDisabled();
			await fireEvent.click(cancel);
			await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
			await fireEvent.keyDown(screen.getByRole('tab', { name: 'Settings' }), { key: 'Escape' });
			expect(onClose).not.toHaveBeenCalled();
			finish(done);
			await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
			expect(api.saveDashboard).toHaveBeenCalledTimes(1);
			expect(api.saveDashboard).toHaveBeenCalledWith(
				'd1', expect.objectContaining({ header: expect.objectContaining({ titleText: 'During' }) }), 4, { from: 'edit-dashboard-dialog' }
			);
			expect(sentSettings()).toEqual({ editIdleTimeoutMinutes: 15 });
		} finally {
			finish?.(done); // never leave the save queue blocked
		}
	});

	it('Enter in a header text field saves', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		const title = screen.getByLabelText(/Custom title/);
		await fireEvent.input(title, { target: { value: 'By Enter' } });
		await fireEvent.keyDown(title, { key: 'Enter' });
		await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
		expect((draft().header as { titleText?: string }).titleText).toBe('By Enter');
	});

	it('Ctrl+Enter saves from the Settings section', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'By Ctrl' } });
		await section('Settings');
		await fireEvent.keyDown(screen.getByLabelText('Different for this dashboard: Wait for an answer for'), { key: 'Enter', ctrlKey: true });
		await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
		expect((draft().header as { titleText?: string }).titleText).toBe('By Ctrl');
	});

	it('the dialog\'s Escape cancels it (no request, no draft change)', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Gone' } });
		await fireEvent.keyDown(screen.getByLabelText(/Custom title/), { key: 'Escape' });
		expect(onClose).toHaveBeenCalled();
		expect(undoDepth()).toBe(0);
	});
});

// The Settings section in edit mode (audit #3): every row is the dashboard's own, so it goes into the
// draft with the rest of the dialog, and the toolbar's Save, Undo and Discard cover it.
describe('DashboardEditModal Settings section in edit mode (into the draft)', () => {
	const settingsOfDraft = () => draft().settings as Record<string, unknown> | undefined;

	it('the dashboard\'s status-check gate goes into the draft (as on tabs, folders and tiles); Undo takes it back, Redo puts it back', async () => {
		const onClose = vi.fn();
		open(onClose);
		await section('Settings');
		const group = await screen.findByRole('group', { name: 'Status checks for tiles in this dashboard' });
		await fireEvent.click(within(group).getByRole('radio', { name: 'Off' }));
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(api.saveDashboard).not.toHaveBeenCalled();
		expect(settingsOfDraft()?.statusChecksEnabled).toBe(false);
		expect(get(dirty)).toBe(true);
		undo();
		expect(settingsOfDraft()?.statusChecksEnabled).toBeUndefined();
		expect(get(dirty)).toBe(false);
		redo();
		expect(settingsOfDraft()?.statusChecksEnabled).toBe(false);
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { statusChecksEnabled: false }) as never);
		expect(await saveDraft()).toBe('saved');
		expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.anything(), 4);
		expect(sentSettings()).toEqual({ statusChecksEnabled: false });
	});

	it('Discard takes back a per-dashboard setting (check interval and animated folder backgrounds)', async () => {
		const onClose = vi.fn();
		open(onClose);
		await section('Settings');
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Check every'));
		await fireEvent.input(screen.getByLabelText('Check every'), { target: { value: '9' } });
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Moving folder backgrounds'));
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(settingsOfDraft()).toMatchObject({ statusCheckIntervalMinutes: 9, animatedFolderBackgrounds: false });
		const { discard } = await import('#lib/stores/editSession.ts');
		expect(await discard({ confirm: false })).toBe(true);
		expect(settingsOfDraft()).toBeUndefined();
		expect(get(dirty)).toBe(false);
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('animated folder backgrounds changed in the draft show at once on its folders (and their picker); Undo takes it back', async () => {
		const { editedAnimatedFolderBackgrounds } = await import('#lib/stores/editSession.ts');
		const shown = editedAnimatedFolderBackgrounds('d1');
		expect(get(shown)).toBe(false);
		const onClose = vi.fn();
		open(onClose);
		await section('Settings');
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Moving folder backgrounds'));
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Moving folder backgrounds' }));
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(settingsOfDraft()?.animatedFolderBackgrounds).toBe(true);
		expect(get(shown)).toBe(true);
		undo();
		expect(get(shown)).toBe(false);
	});

	it('opens with the draft\'s values (a setting changed earlier in this edit), not the stored ones; rows without one show the inherited value', async () => {
		const { apply } = await import('#lib/stores/editSession.ts');
		apply('Change', (d) => ({ ...d, settings: { statusCheckTimeoutSeconds: 25 } }));
		// The server still holds no override, and says what each one inherits.
		vi.mocked(api.getDashboardSettings).mockResolvedValue({ ...serverSettings(), inherited: { ...effective, statusCheckIntervalMinutes: 6 } } as never);
		open();
		await section('Settings');
		await screen.findByText('Wait for an answer for');
		expect((screen.getByLabelText('Wait for an answer for') as HTMLInputElement).value).toBe('25');
		expect(screen.getByText('Global setting: 6 minutes')).toBeInTheDocument();
	});

	it('a global length of time reads as on Settings › Global settings: 60 minutes is "1 hour" (A37-8)', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue({ ...serverSettings(), inherited: { ...effective, statusCheckIntervalMinutes: 60 } } as never);
		open();
		await section('Settings');
		expect(await screen.findByText('Global setting: 1 hour')).toBeInTheDocument();
	});

	it('a tab dialog\'s status row follows the dashboard gate in the draft (Disabled there before Save)', async () => {
		const { apply } = await import('#lib/stores/editSession.ts');
		apply('Change', (d) => ({ ...d, settings: { statusChecksEnabled: false } }));
		const { default: StatusCheckSetting } = await import('./StatusCheckSetting.svelte');
		render(StatusCheckSetting, { props: { level: 'tab', value: 'enabled', context: { dashboardId: 'd1', dashboardName: 'D', tab: null, folders: [] } } });
		expect(await screen.findByText('Status checks are Off for dashboard "D", so this setting has no effect')).toBeInTheDocument();
	});
});

// The Settings section saved straight to the server (from Settings › Dashboards, no edit session):
// the old DashboardSettingsModal's behaviour, now inside the one dialog. Its values start from the
// stored dashboard (`stored`), the inherited ones come from the server.
describe('DashboardEditModal Settings section (from Settings › Dashboards)', () => {
	async function openSettings(onClose: () => void = () => {}, stored: Record<string, unknown> = {}) {
		resetEditSessionForTests();
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash(4, stored)] } as never);
		render(DashboardEditModal, { props: { dashboardId: 'd1', saveTo: 'server', onClose } });
		await section('Settings');
	}

	it('shows inherited value when override is null', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		await openSettings();
		expect(await screen.findByText('Global setting: 15 minutes')).toBeInTheDocument();
		expect(screen.getByText('Global setting: 5 minutes')).toBeInTheDocument();
		expect(screen.getByText('Leave edit mode after')).toBeInTheDocument();
		// Free layout is gone, and with it the dashboard's default layout setting.
		expect(screen.queryByText('Default layout for new tabs')).toBeNull();
	});

	it('save sends only changed overrides with revision', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(
			serverSettings({ statusCheckTimeoutSeconds: 20 }, { ...effective, statusCheckTimeoutSeconds: 20 })
		);
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { editIdleTimeoutMinutes: 30 }));
		const onClose = vi.fn();
		await openSettings(onClose, { statusCheckTimeoutSeconds: 20 });
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await fireEvent.input(screen.getByLabelText('Leave edit mode after'), { target: { value: '30' } });
		await save();
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled());
		expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.anything(), 4, { from: 'edit-dashboard-dialog' });
		expect(sentSettings()).toEqual({ statusCheckTimeoutSeconds: 20, editIdleTimeoutMinutes: 30 });
		await waitFor(() => expect(onClose).toHaveBeenCalled());
	});

	it('the status-check gate: Enabled / Disabled, Disabled saved as false, Enabled as null (key removed)', async () => {
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { statusChecksEnabled: false }));
		await openSettings();
		const group = await screen.findByRole('group', { name: 'Status checks for tiles in this dashboard' });
		expect(screen.queryByLabelText('Different for this dashboard: Status checks')).toBeNull();
		expect((within(group).getByRole('radio', { name: 'On' }) as HTMLInputElement).checked).toBe(true);
		await fireEvent.click(within(group).getByRole('radio', { name: 'Off' }));
		expect(within(group).getByText('No tile in this dashboard is checked, whatever its own setting.')).toBeInTheDocument();
		await save();
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.anything(), 4, { from: 'edit-dashboard-dialog' }));
		expect(sentSettings()).toEqual({ statusChecksEnabled: false });
	});

	it('a Disabled dashboard switched to Enabled removes the key; global Disabled is said to make it have no effect', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings({ statusChecksEnabled: false }, { ...effective, statusChecksEnabled: false }));
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { statusChecksEnabled: null }));
		globalIs('false');
		await openSettings(undefined, { statusChecksEnabled: false });
		const group = await screen.findByRole('group', { name: 'Status checks for tiles in this dashboard' });
		expect((within(group).getByRole('radio', { name: 'Off' }) as HTMLInputElement).checked).toBe(true);
		expect(await within(group).findByText('Status checks are Off in Settings › Global settings, so this setting has no effect')).toBeInTheDocument();
		await fireEvent.click(within(group).getByRole('radio', { name: 'On' }));
		await save();
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.anything(), 4, { from: 'edit-dashboard-dialog' }));
		// Following the global setting again: the dashboard sent has no settings of its own.
		expect(sentSettings()).toBeUndefined();
	});

	it('unticking "Different for this dashboard" goes back to the global setting and saves it as following global (an explicit null)', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(
			serverSettings({ statusCheckTimeoutSeconds: 20 }, { ...effective, statusCheckTimeoutSeconds: 20 })
		);
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { statusCheckTimeoutSeconds: null }));
		await openSettings(undefined, { statusCheckTimeoutSeconds: 20 });
		await screen.findByText('Wait for an answer for');
		const tick = screen.getByLabelText('Different for this dashboard: Wait for an answer for');
		expect(tick).toBeChecked();
		expect((document.getElementById('amount-statusCheckTimeoutSeconds') as HTMLInputElement).value).toBe('20');
		await fireEvent.click(tick);
		// The dashboard's own amount is gone; only the global setting is said.
		expect(tick).not.toBeChecked();
		expect(document.getElementById('amount-statusCheckTimeoutSeconds')).toBeNull();
		const row = tick.closest('.setting-row')!;
		expect(row.querySelector('.row-label .desc')).toHaveTextContent(/^Global setting: /);
		expect(row.querySelector('.row-control input:not([type="checkbox"])')).toBeNull();
		await save();
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.anything(), 4, { from: 'edit-dashboard-dialog' }));
		expect(sentSettings()).toBeUndefined();
	});

	it('a number is kept exactly as typed and refused with its range: never rewritten (1e2 is not 100)', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(
			serverSettings({ statusCheckTimeoutSeconds: 20 }, { ...effective, statusCheckTimeoutSeconds: 20 })
		);
		await openSettings(undefined, { statusCheckTimeoutSeconds: 20 });
		await screen.findByText('Wait for an answer for');
		const box = document.getElementById('amount-statusCheckTimeoutSeconds') as HTMLInputElement;
		for (const typed of ['1e2', 'a', '0x1e']) {
			await fireEvent.input(box, { target: { value: typed } });
			expect(box.value).toBe(typed);
			expect(screen.getByText('Enter a whole number of seconds, 1 or more.')).toBeInTheDocument();
		}
		await save();
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('updates the store revision and settings after a successful save', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { editIdleTimeoutMinutes: 30 }));
		await openSettings();
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await fireEvent.input(screen.getByLabelText('Leave edit mode after'), { target: { value: '30' } });
		await save();
		await waitFor(() => expect(get(config)!.dashboards[0].revision).toBe(5));
		expect((get(config)!.dashboards[0].settings as Record<string, unknown>).editIdleTimeoutMinutes).toBe(30);
		expect(vi.mocked(api.saveDashboard).mock.calls[0][2]).toBe(4);
	});

	it('shows an inline error on conflict and does not apply or close', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboard).mockRejectedValue(new api.ConflictError('d1', 9));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(/changed somewhere else/i);
		expect(onClose).not.toHaveBeenCalled();
		expect(get(config)!.dashboards[0].revision).toBe(4);
	});

	it('sends the store revision, not the freshly fetched one', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue({ ...serverSettings(), revision: 6 });
		vi.mocked(api.saveDashboard).mockRejectedValue(new api.ConflictError('d1', 6));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(/changed somewhere else/i);
		expect(vi.mocked(api.saveDashboard).mock.calls[0][2]).toBe(4);
		expect(get(saveConflict)).toEqual({ dashboardId: 'd1' });
		expect(get(config)!.dashboards[0].revision).toBe(4);
		expect(onClose).not.toHaveBeenCalled();
	});

	it('shows the server message on a 400', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboard).mockRejectedValue(new Error('interval must be at least 1'));
		await openSettings();
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Check every'));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent('interval must be at least 1');
	});

	it('shows an inline error when loading fails, not default rows; the Settings tab says so', async () => {
		vi.mocked(api.getDashboardSettings).mockRejectedValue(new Error('nope'));
		resetEditSessionForTests();
		render(DashboardEditModal, { props: { dashboardId: 'd1', saveTo: 'server', onClose: () => {} } });
		const tab = screen.getByRole('tab', { name: /Settings/ });
		await waitFor(() => expect(tab.getAttribute('aria-describedby')).toBe('dash-edit-settings-failed'));
		expect(document.getElementById('dash-edit-settings-failed')).toHaveTextContent(/couldn't load/i);
		await section('Settings');
		expect(await screen.findByRole('alert')).toHaveTextContent('nope');
		expect(screen.queryByText('Wait for an answer for')).not.toBeInTheDocument();
	});

	it('rejects an emptied number field inline and disables Save', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		await openSettings();
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await fireEvent.input(screen.getByLabelText('Leave edit mode after'), { target: { value: '' } });
		expect(await screen.findByText(/whole number/i)).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('the idle timeout (0 = off) is a tick box; unticked saves 0, ticked asks for at least 1; units sit after the box', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { editIdleTimeoutMinutes: 0 }));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		// Overridden: on (the global 15 minutes), the amount with its unit after it.
		const tick = screen.getByLabelText('Leave edit mode after: On') as HTMLInputElement;
		expect(tick.checked).toBe(true);
		const amount = screen.getByLabelText('Leave edit mode after') as HTMLInputElement;
		expect(amount.value).toBe('15');
		expect(amount.nextElementSibling!.textContent).toBe('minutes');
		expect(amount.getAttribute('aria-describedby')).toBe(amount.nextElementSibling!.id);
		await fireEvent.input(amount, { target: { value: '1' } });
		expect(amount.nextElementSibling!.textContent).toBe('minute');
		// A ticked 0 is refused, not saved.
		await fireEvent.input(amount, { target: { value: '0' } });
		expect(await screen.findByText(/at least 1/i)).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
		// Unticked: off, no amount box, saved as 0.
		await fireEvent.click(tick);
		expect(screen.queryByLabelText('Leave edit mode after')).toBeNull();
		await save();
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.anything(), 4, { from: 'edit-dashboard-dialog' }));
		expect(sentSettings()).toEqual({ editIdleTimeoutMinutes: 0 });
		await waitFor(() => expect(onClose).toHaveBeenCalled());
	});

	it('ticking it on again brings back the last amount', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		await openSettings();
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await fireEvent.input(screen.getByLabelText('Leave edit mode after'), { target: { value: '40' } });
		await fireEvent.click(screen.getByLabelText('Leave edit mode after: On'));
		await fireEvent.click(screen.getByLabelText('Leave edit mode after: Off'));
		expect((screen.getByLabelText('Leave edit mode after') as HTMLInputElement).value).toBe('40');
	});

	it('a ticked amount above the global maximum is refused in the dialog, as the global page does; the tick box is named by its visible word (m-d, m-e)', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		await openSettings();
		await screen.findByText('Wait for an answer for');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		const tick = screen.getByLabelText('Leave edit mode after: On') as HTMLInputElement;
		expect(tick.closest('label')!.textContent!.trim()).toBe('On'); // its name contains the visible word
		await fireEvent.input(screen.getByLabelText('Leave edit mode after'), { target: { value: '99999' } });
		expect(await screen.findByText(/at most 1,440/i)).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
		await fireEvent.click(tick);
		expect(screen.getByLabelText('Leave edit mode after: Off')).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Save' })).not.toBeDisabled();
	});

	it('if the global settings cannot be loaded, only the row that needs them says so and is disabled; the others keep working (n-2)', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.listSettings).mockRejectedValue(new Error('Server error (500)'));
		vi.mocked(api.saveDashboard).mockResolvedValue(saved(5, { statusCheckIntervalMinutes: 9 }));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Wait for an answer for');
		// The edit-idle row: a visible reason, its override can't be switched, no amount box.
		const idleRow = screen.getByText('Leave edit mode after').closest('.row') as HTMLElement;
		await waitFor(() => expect(idleRow.textContent).toMatch(/Couldn't load the global settings/));
		expect(idleRow.textContent).toMatch(/Server error \(500\)/);
		expect(screen.getByLabelText('Different for this dashboard: Leave edit mode after')).toBeDisabled();
		expect(screen.queryByLabelText('Leave edit mode after')).toBeNull();
		// The other rows work: override, edit and save one.
		const interval = screen.getByLabelText('Different for this dashboard: Check every');
		expect(interval).not.toBeDisabled();
		await fireEvent.click(interval);
		await fireEvent.input(screen.getByLabelText('Check every'), { target: { value: '9' } });
		expect(screen.getByRole('button', { name: 'Save' })).not.toBeDisabled();
		await save();
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.anything(), 4, { from: 'edit-dashboard-dialog' }));
		expect(sentSettings()).toEqual({ statusCheckIntervalMinutes: 9 });
		await waitFor(() => expect(onClose).toHaveBeenCalled());
	});

	it('an inherited 0 reads Off', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings({}, { ...effective, editIdleTimeoutMinutes: 0 }));
		await openSettings();
		await screen.findByText('Wait for an answer for');
		expect(screen.getByText('Leave edit mode after').closest('.row')!.textContent).toContain('Global setting: Off');
	});
});

// The Name section: the dashboard's name and address, in the same dialog.
describe('DashboardEditModal Name section', () => {
	const nameBox = () => screen.getByLabelText('Dashboard name') as HTMLInputElement;
	const pathBox = () => screen.getByLabelText('Address') as HTMLInputElement;

	it('shows the name and address it opened with (the draft\'s)', async () => {
		open();
		expect(nameBox().value).toBe('D');
		expect(pathBox().value).toBe('/d');
	});

	it('checks a changed name and address in the server\'s words, and refuses Save with nothing applied', async () => {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash(4), { ...dash(2), id: 'o', name: 'Other', path: '/other' }] } as never);
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(nameBox(), { target: { value: '   ' } });
		expect(screen.getByText('A dashboard needs a name.')).toBeInTheDocument();
		expect(nameBox()).toHaveAttribute('aria-invalid', 'true');
		await fireEvent.input(nameBox(), { target: { value: 'Fine' } });
		expect(screen.queryByText('A dashboard needs a name.')).toBeNull();
		await fireEvent.input(pathBox(), { target: { value: '/settings' } });
		expect(screen.getByText(/\/settings is one of HOPS's own pages/)).toBeInTheDocument();
		await fireEvent.input(pathBox(), { target: { value: '/other' } });
		expect(screen.getByText('/other is already the address of "Other"; choose another')).toBeInTheDocument();
		await fireEvent.input(pathBox(), { target: { value: '' } });
		expect(screen.getByText('Give the dashboard an address, e.g. /home')).toBeInTheDocument();
		await section('Header');
		const before = draft();
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent('Not saved: Give the dashboard an address, e.g. /home');
		expect(screen.getByRole('tab', { name: /Name/ })).toHaveAttribute('aria-selected', 'true');
		expect(onClose).not.toHaveBeenCalled();
		expect(draft()).toBe(before);
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('an unchanged stored name or address is never refused (only a change is checked, as the server does)', async () => {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(4), path: '/admin' }] } as never);
		resetEditSessionForTests();
		startSession('d1');
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		expect(screen.queryByText(/reserved/)).toBeNull();
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
	});

	it('in edit mode a rename goes into the draft with the header as ONE undo step; Undo takes it back; Save sends it', async () => {
		open();
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(nameBox(), { target: { value: 'Den' } });
		await fireEvent.input(pathBox(), { target: { value: '/den' } });
		await section('Header');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'With name' } });
		await save();
		await waitFor(() => expect(draft().name).toBe('Den'));
		expect(draft().path).toBe('/den');
		expect((draft().header as { titleText?: string }).titleText).toBe('With name');
		expect(undoDepth()).toBe(1);
		expect(api.saveDashboard).not.toHaveBeenCalled(); // nothing sent before the toolbar's Save
		undo();
		expect(draft().name).toBe('D');
		expect(draft().path).toBe('/d');
		expect(get(dirty)).toBe(false);
		redo();
		vi.mocked(api.saveDashboard).mockResolvedValue({
			revision: 5,
			layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(5), name: 'Den', path: '/den', header: { title: 'own', titleText: 'With name' } }] }
		} as never);
		expect(await saveDraft()).toBe('saved');
		expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.objectContaining({ name: 'Den', path: '/den' }), 4);
	});

	it('Enter in the name field saves', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(nameBox(), { target: { value: 'By Enter' } });
		await fireEvent.keyDown(nameBox(), { key: 'Enter' });
		await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
		expect(draft().name).toBe('By Enter');
	});
});

// From Settings › Dashboards: no edit session, Save saves straight away.
describe('DashboardEditModal from Settings › Dashboards (saves directly)', () => {
	const openDirect = (onClose: () => void = () => {}) =>
		render(DashboardEditModal, { props: { dashboardId: 'd1', saveTo: 'server', onClose } });

	beforeEach(() => resetEditSessionForTests());

	it('opens on Name with the stored dashboard\'s name, address, header and size', async () => {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(4), newItemSize: 'large' }] } as never);
		openDirect();
		expect(screen.getByRole('tab', { name: 'Name' })).toHaveAttribute('aria-selected', 'true');
		expect((screen.getByLabelText('Dashboard name') as HTMLInputElement).value).toBe('D');
		expect((screen.getByLabelText('Address') as HTMLInputElement).value).toBe('/d');
		await section('Header');
		expect((screen.getByLabelText(/Custom title/) as HTMLInputElement).value).toBe('Saved title');
		await section('Settings');
		// The shared SizeSlider: its spoken value is the size's name.
		expect(screen.getByLabelText('Size for new tiles and folders')).toHaveAttribute('aria-valuetext', 'Large');
	});

	it('Save sends the settings, name, address and header in ONE revision-checked save, and says so', async () => {
		vi.mocked(api.saveDashboard).mockResolvedValue({
			revision: 6,
			layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(6, { editIdleTimeoutMinutes: 30 }), name: 'Den', path: '/den' }] }
		} as never);
		const onClose = vi.fn();
		openDirect(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: 'Den' } });
		await fireEvent.input(screen.getByLabelText('Address'), { target: { value: '/den' } });
		await section('Header');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Direct' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await fireEvent.input(screen.getByLabelText('Leave edit mode after'), { target: { value: '30' } });
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(api.saveDashboard).toHaveBeenCalledTimes(1);
		expect(api.saveDashboard).toHaveBeenCalledWith(
			'd1',
			expect.objectContaining({ name: 'Den', path: '/den', header: expect.objectContaining({ titleText: 'Direct' }), background: BACKGROUND }),
			4, { from: 'edit-dashboard-dialog' }
		);
		expect(sentSettings()).toEqual({ editIdleTimeoutMinutes: 30 });
		expect(get(config)!.dashboards[0].name).toBe('Den');
		expect(get(session)).toBeNull(); // no edit session was involved
	});

	it('a refused save stays in the dialog with the reason; nothing looks saved', async () => {
		vi.mocked(api.saveDashboard).mockRejectedValue(new Error('/den is already the address of \"Den\"; choose another.'));
		const onClose = vi.fn();
		openDirect(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: 'Den' } });
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent('Not saved: /den is already the address of "Den"; choose another.');
		expect(onClose).not.toHaveBeenCalled();
		expect(get(config)!.dashboards[0].name).toBe('D');
	});

	it('a 409 says the dashboard changed somewhere else and raises the conflict banner', async () => {
		vi.mocked(api.saveDashboard).mockRejectedValue(new api.ConflictError('d1', 9));
		const onClose = vi.fn();
		openDirect(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: 'Den' } });
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(/changed somewhere else/);
		expect(get(saveConflict)).toEqual({ dashboardId: 'd1' });
		expect(onClose).not.toHaveBeenCalled();
	});

	it('refused, with the reason and nothing sent, while the dashboard is being edited in another tab', async () => {
		const { setOtherTabsEditing } = await import('#lib/stores/editSession.ts');
		setOtherTabsEditing(() => new Set(['d1']));
		onTestFinished(() => setOtherTabsEditing(null));
		const onClose = vi.fn();
		openDirect(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: 'Den' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent('Not saved: "D" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then save the dashboard.');
		expect(api.saveDashboard).not.toHaveBeenCalled();
		expect(onClose).not.toHaveBeenCalled();
	});

	it('refused, saying its changes are kept, while the dashboard has a parked (signed-out) draft', async () => {
		startSession('d1');
		const { apply } = await import('#lib/stores/editSession.ts');
		apply('Change', (d) => ({ ...d, name: 'Unsaved' }));
		expect(park()).toBe(true);
		openDirect();
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: 'Den' } });
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Not saved: you still have unsaved changes to "D", kept from before you were signed out. Open "D" and click the pencil in the top bar to save them, or click Discard at the top of this page (close any open dialog first), then save the dashboard.'
		);
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('changed elsewhere since it opened (a newer revision in the store): refused before ANY write, saying what to do', async () => {
		const onClose = vi.fn();
		openDirect(onClose);
		await screen.findByText('Wait for an answer for');
		// A background reload brings in someone else's header change.
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(7), header: { title: 'own', titleText: 'Theirs' } }] } as never);
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: 'Only the name' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Not saved: this dashboard was changed somewhere else. Close this dialog and open it again to see the latest version.'
		);
		expect(api.saveDashboard).not.toHaveBeenCalled();
		expect(onClose).not.toHaveBeenCalled();
		expect((get(config)!.dashboards[0] as { header?: unknown }).header).toEqual({ title: 'own', titleText: 'Theirs' });
	});

	it('one write: a refused save saves nothing, settings included, and a retry sends it all again', async () => {
		vi.mocked(api.saveDashboard).mockRejectedValueOnce(new Error('/den is already the address of \"Den\"; choose another'));
		const onClose = vi.fn();
		openDirect(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: 'Den' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Different for this dashboard: Leave edit mode after'));
		await fireEvent.input(screen.getByLabelText('Leave edit mode after'), { target: { value: '30' } });
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent('Not saved: /den is already the address of "Den"; choose another.');
		expect(screen.getByRole('alert').textContent).not.toMatch(/settings changes are saved/);
		expect(onClose).not.toHaveBeenCalled();
		vi.mocked(api.saveDashboard).mockResolvedValueOnce({
			revision: 5,
			layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(5, { editIdleTimeoutMinutes: 30 }), name: 'Den' }] }
		} as never);
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(api.saveDashboard).toHaveBeenLastCalledWith('d1', expect.objectContaining({ name: 'Den' }), 4, { from: 'edit-dashboard-dialog' });
		expect(sentSettings()).toEqual({ editIdleTimeoutMinutes: 30 });
	});

	it('the name is kept without spaces at its ends', async () => {
		vi.mocked(api.saveDashboard).mockResolvedValue({
			revision: 5, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(5), name: 'Den' }] }
		} as never);
		const onClose = vi.fn();
		openDirect(onClose);
		await screen.findByText('Wait for an answer for');
		await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: '  Den  ' } });
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.objectContaining({ name: 'Den' }), 4, { from: 'edit-dashboard-dialog' });
	});

	it('nothing changed: nothing is sent and the dialog closes', async () => {
		const onClose = vi.fn();
		openDirect(onClose);
		await screen.findByText('Wait for an answer for');
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});
});

describe('DashboardEditModal: the Background tab links to Settings › Backgrounds (Task 45)', () => {
	it('says where categories are managed once, only while the pictures are shown, as plain text: no link to leave the edit by (Task 123; Task 5.A8c S7)', async () => {
		open();
		await section('Background');
		const lines = () => [...document.querySelectorAll('[data-manage-link="backgrounds"]')];
		// Show background off (or a colour): there are no categories here, so no line.
		expect(lines()).toHaveLength(0);
		const show = screen.queryByRole('checkbox', { name: /Show background/ });
		if (show && !(show as HTMLInputElement).checked) await fireEvent.click(show);
		await fireEvent.click(screen.getByRole('button', { name: 'Image' }));
		await waitFor(() => expect(lines()).toHaveLength(1));
		expect(lines()[0].textContent!.trim()).toBe('Categories are managed in Settings › Backgrounds › Manage categories.');
		expect(lines()[0].querySelector('a')).toBeNull();
		expect(screen.getByText('No background chosen yet. Click Choose on one below.')).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'None' }));
		await waitFor(() => expect(lines()).toHaveLength(0));
	});
});

// Task 93: Admin only, a tick box on the Settings tab with its hint. It is the dashboard's own field
// (adminOnly, stored only when on), saved with the name and address.
describe('DashboardEditModal: Admin only (Settings tab)', () => {
	const adminOnlyBox = () => screen.getByRole('checkbox', { name: 'Admin only' });

	it('is a tick box with On/Off beside it and the hint, off for a dashboard without it', async () => {
		open();
		await section('Settings');
		const box = adminOnlyBox();
		expect(box).not.toBeChecked();
		expect(box.closest('label')).toHaveTextContent('Off');
		expect(box).toHaveAccessibleDescription('Shown only to the admin, signed in on a tablet or computer.');
		await fireEvent.click(box);
		expect(box.closest('label')).toHaveTextContent('On');
	});

	it('edit mode: ticked and saved, it goes into the draft (one undo step); unticked again, it is false', async () => {
		open();
		await screen.findByText('Wait for an answer for');
		await section('Settings');
		await fireEvent.click(adminOnlyBox());
		const before = undoDepth();
		await save();
		await waitFor(() => expect(draft().adminOnly).toBe(true));
		expect(undoDepth()).toBe(before + 1);

		cleanup();
		open();
		await section('Settings');
		const box = adminOnlyBox();
		expect(box).toBeChecked();
		await fireEvent.click(box);
		await save();
		await waitFor(() => expect(draft().adminOnly).toBe(false)); // the wire type's yes/no
	});

	it('from Settings › Dashboards: Save sends adminOnly: true in the one revision-checked save', async () => {
		resetEditSessionForTests();
		vi.mocked(api.saveDashboard).mockResolvedValue({
			revision: 5,
			layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(5), adminOnly: true }] }
		} as never);
		const onClose = vi.fn();
		render(DashboardEditModal, { props: { dashboardId: 'd1', saveTo: 'server', onClose } });
		await screen.findByText('Wait for an answer for');
		await section('Settings');
		await fireEvent.click(adminOnlyBox());
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.objectContaining({ adminOnly: true }), 4, { from: 'edit-dashboard-dialog' });
		expect(get(config)!.dashboards[0].adminOnly).toBe(true);
	});

	it('shows ticked for a stored Admin only dashboard, and still shows when the settings fail to load', async () => {
		resetEditSessionForTests();
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(4), adminOnly: true }] } as never);
		vi.mocked(api.getDashboardSettings).mockRejectedValue(new Error('HOPS is down'));
		render(DashboardEditModal, { props: { dashboardId: 'd1', saveTo: 'server', onClose: () => {} } });
		await section('Settings');
		expect(adminOnlyBox()).toBeChecked();
	});
});

// Task 94: every setting on the Settings tab has the one layout of Settings › Global settings (SettingRow): the name
// and its explanation on the left, the control and the row's buttons on the right.
describe('Edit dashboard › Settings: one setting layout, the same as Global settings', () => {
	// The row's skeleton, as SettingRow draws it on both screens (routes/settings/global/page.test.ts checks the same).
	const shape = (r: Element) => {
		const row = r.firstElementChild!;
		const [text, input] = Array.from(row.children);
		return [
			r.hasAttribute('data-setting-row'),
			r.className.split(' ')[0],
			row.className.split(' ')[0],
			text.className.split(' ')[0],
			text.firstElementChild!.className.split(' ')[0],
			input.className.split(' ')[0],
			Array.from(input.children).map((c) => c.className.split(' ')[0])
		];
	};
	// SettingRow's own attribute; the buttons' column is drawn only for a row with buttons. No row on this tab has
	// buttons (Task 94c: unticking "Different for this dashboard" is the one way back to the global setting).
	const NO_BUTTONS = [true, 'setting-row', 'row', 'row-label', 'label-text', 'row-input', ['row-control']];
	const panel = () => document.getElementById('dash-edit-panel-settings')!;
	const rowNamed = (name: string) =>
		Array.from(panel().querySelectorAll('.setting-row')).find((r) => r.querySelector('.label-text')?.textContent?.trim() === name)!;

	it('every setting is a SettingRow with the Global settings skeleton, in order', async () => {
		open();
		await section('Settings');
		await screen.findByText('Wait for an answer for');
		const rows = Array.from(panel().querySelectorAll('.setting-row'));
		expect(rows.map((r) => r.querySelector('.label-text')!.textContent!.trim())).toEqual([
			'Size for new tiles and folders',
			'Admin only',
			'Status checks for tiles in this dashboard',
			'Check every',
			'Wait for an answer for',
			'Leave edit mode after',
			'Moving folder backgrounds'
		]);
		rows.forEach((r) => expect(shape(r)).toEqual(NO_BUTTONS));
		expect(panel().querySelectorAll('button.use-global, .row-actions')).toHaveLength(0);
		// Nothing on the tab is laid out outside a row but the one line before the "Different" rows.
		expect(panel().querySelector('.setting-rows')!.children.length).toBe(rows.length + 1);
		// Each control is in the control's place: the slider, the tick box, the radios.
		expect(rowNamed('Size for new tiles and folders').querySelector('.row-control input[type="range"]')).not.toBeNull();
		expect(rowNamed('Admin only').querySelector('.row-control input[type="checkbox"]')).not.toBeNull();
		expect(rowNamed('Status checks for tiles in this dashboard').querySelectorAll('.row-control input[type="radio"]')).toHaveLength(2);
		// The explanations are in the explanation's place.
		expect(rowNamed('Admin only').querySelector('.row-label .desc')).toHaveTextContent('Shown only to the admin, signed in on a tablet or computer.');
		expect(rowNamed('Check every').querySelector('.row-label .desc')).toHaveTextContent('Global setting: 5 minutes');
	});

	it('the status checks note sits under the name in the shared note look, as Global settings places its notes', async () => {
		globalIs('false');
		open();
		await section('Settings');
		const note = await screen.findByText('Status checks are Off in Settings › Global settings, so this setting has no effect');
		expect(note).toHaveClass('setting-note');
		expect(note.closest('.row-label')).not.toBeNull();
		// Off: the gate's line is the row's explanation, in the explanation's place.
		await fireEvent.click(screen.getByRole('radio', { name: 'Off' }));
		const row = rowNamed('Status checks for tiles in this dashboard');
		expect(row.querySelector('.row-label .desc')).toHaveTextContent('No tile in this dashboard is checked, whatever its own setting.');
		expect(screen.getAllByTestId('status-gate-hint')).toHaveLength(1);
		// The row is still the named group of radios.
		const group = screen.getByRole('group', { name: 'Status checks for tiles in this dashboard' });
		expect(within(group).getAllByRole('radio')).toHaveLength(2);
	});

	it('"Different for this dashboard" switches between the global value and the row\'s own control, in the control\'s place', async () => {
		open();
		await section('Settings');
		await screen.findByText('Wait for an answer for');
		const row = rowNamed('Check every');
		const tick = screen.getByLabelText('Different for this dashboard: Check every');
		expect(tick.closest('.row-control')).not.toBeNull();
		expect(row.querySelector('.row-actions')).toBeNull();
		expect(within(row as HTMLElement).queryAllByRole('button')).toHaveLength(0);
		expect(row.querySelector('input[type="text"], input[inputmode]')).toBeNull();
		await fireEvent.click(tick);
		const amount = screen.getByLabelText('Check every') as HTMLInputElement;
		expect(amount.closest('.row-control')).not.toBeNull();
		expect(amount.value).toBe('5');
		// The unit word and box width are Global settings' (AmountField, numberWidth).
		expect(row.querySelector('.setting-unit')).toHaveTextContent('minutes');
		// "Global setting: …" stays as the explanation.
		expect(row.querySelector('.row-label .desc')).toHaveTextContent('Global setting: 5 minutes');
		// Unticking is the one way back to the global setting.
		await fireEvent.click(tick);
		expect(screen.queryByLabelText('Check every')).toBeNull();
		expect(tick).not.toBeChecked();
	});
});
