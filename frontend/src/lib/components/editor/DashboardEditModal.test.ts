import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { get } from 'svelte/store';

vi.mock('$lib/utils/api', async () => {
	const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
	return {
		ConflictError: actual.ConflictError,
		MigrationFailedError: actual.MigrationFailedError,
		getDashboardSettings: vi.fn(),
		saveDashboardSettings: vi.fn(),
		listSettings: vi.fn(),
		getBackgrounds: vi.fn(() => Promise.resolve({ categories: [], images: [] }))
	};
});

import * as api from '$lib/utils/api';
import DashboardEditModal from './DashboardEditModal.svelte';
import { config, migrationFailure, saveConflict } from '$lib/stores/config';
import { session, undo, redo, dirty, resetEditSessionForTests } from '$lib/stores/editSession';
import { startSession } from './editorTestKit';
import { resetStatusBaseCache } from '$lib/stores/statusCheckBase';
import type { LayoutDashboard } from '$lib/types/layout';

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

const HEADER = { centerTitle: 'Saved title' };
const BACKGROUND = { type: 'color' as const, value: '#112233' };

function dash(revision: number, settings: Record<string, unknown> = {}) {
	return {
		id: 'd1', name: 'D', path: '/d', order: 0, revision, header: HEADER, background: BACKGROUND,
		settings: { ...allNull, ...settings },
		tabs: [{ id: 't1', name: 'Main', root: { columns: 24, children: [] } }]
	};
}

// A settings save's response: the new revision and the committed document.
function saved(revision: number, settings: Record<string, unknown> = {}) {
	return { revision, layout: { schemaVersion: 3 as const, dashboards: [dash(revision, settings)] } };
}

function serverSettings(overrides = {}, eff = effective) {
	return { overrides: { ...allNull, ...overrides }, effective: eff, revision: 4 };
}

const draft = () => get(session)!.draft as LayoutDashboard & { header?: unknown; background?: unknown };
const undoDepth = () => get(session)!.undo.length;

function open(onClose: () => void = () => {}) {
	return render(DashboardEditModal, {
		props: { dashboardId: 'd1', header: HEADER, background: BACKGROUND, onClose }
	});
}
const save = () => fireEvent.click(screen.getByRole('button', { name: 'Save' }));
const section = (name: 'Header' | 'Background' | 'Settings') =>
	fireEvent.click(screen.getByRole('tab', { name }));

beforeEach(() => {
	vi.clearAllMocks();
	resetEditSessionForTests();
	migrationFailure.set(null);
	saveConflict.set(null);
	config.set({ schemaVersion: 3, dashboards: [dash(4)] } as never);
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
	it('has three sections: Header, Background and Settings', async () => {
		open();
		const dlg = screen.getByRole('dialog', { name: 'Edit dashboard' });
		expect(within(dlg).getAllByRole('tab').map((t) => t.textContent?.trim())).toEqual(['Header', 'Background', 'Settings']);
		expect(screen.getByRole('tab', { name: 'Header' })).toHaveAttribute('aria-selected', 'true');
		await section('Settings');
		expect(await screen.findByText('Inherited: 15 minutes')).toBeVisible();
	});

	it('one Save applies the header and background to the draft as ONE undo step', async () => {
		open();
		await screen.findByText('Check timeout');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'New title' } });
		await section('Background');
		await fireEvent.input(screen.getByLabelText('Colour'), { target: { value: '#445566' } });
		const before = undoDepth();
		await save();
		await waitFor(() => expect((draft().header as { centerTitle?: string }).centerTitle).toBe('New title'));
		expect(draft().background).toEqual({ type: 'color', value: '#445566' });
		expect(undoDepth()).toBe(before + 1);
		expect(api.saveDashboardSettings).not.toHaveBeenCalled(); // settings unchanged: not saved
		undo();
		expect(draft().header).toEqual(HEADER);
		expect(draft().background).toEqual(BACKGROUND);
		expect(get(dirty)).toBe(false);
		redo();
		expect((draft().header as { centerTitle?: string }).centerTitle).toBe('New title');
		expect(draft().background).toEqual({ type: 'color', value: '#445566' });
	});

	it('a Save with nothing changed adds no undo step and sends nothing', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Check timeout');
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(undoDepth()).toBe(0);
		expect(get(dirty)).toBe(false);
		expect(api.saveDashboardSettings).not.toHaveBeenCalled();
	});

	it('settings save first, then the draft; both in one Save', async () => {
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5, { editIdleTimeoutMinutes: 30 }));
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Check timeout');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Both' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await fireEvent.input(screen.getByLabelText('Edit mode idle timeout'), { target: { value: '30' } });
		await save();
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(api.saveDashboardSettings).toHaveBeenCalledWith('d1', { editIdleTimeoutMinutes: 30 }, 4);
		expect((draft().header as { centerTitle?: string }).centerTitle).toBe('Both');
		expect(undoDepth()).toBe(1);
	});

	it('a failed settings save is shown in the dialog, which stays open; the draft is untouched', async () => {
		vi.mocked(api.saveDashboardSettings).mockRejectedValue(new Error('disk full'));
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Check timeout');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Not applied' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await section('Header'); // the error must come into view by itself
		const before = draft();
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent('disk full');
		expect(screen.getByRole('tab', { name: 'Settings' })).toHaveAttribute('aria-selected', 'true');
		expect(onClose).not.toHaveBeenCalled();
		expect(draft()).toBe(before);
		expect(undoDepth()).toBe(0);
		expect(get(dirty)).toBe(false);
	});

	it('Cancel discards everything: no request, no draft change', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Check timeout');
		const before = draft();
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Gone' } });
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(onClose).toHaveBeenCalled();
		expect(api.saveDashboardSettings).not.toHaveBeenCalled();
		expect(draft()).toBe(before);
		expect(undoDepth()).toBe(0);
	});

	it('a background that cannot be saved stops the Save before anything is written', async () => {
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5));
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Check timeout');
		await section('Settings');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await section('Background');
		await fireEvent.click(screen.getByRole('button', { name: /^Image$/ }));
		await section('Header');
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(/Choose an image/);
		expect(screen.getByRole('tab', { name: 'Background' })).toHaveAttribute('aria-selected', 'true');
		expect(api.saveDashboardSettings).not.toHaveBeenCalled();
		expect(onClose).not.toHaveBeenCalled();
		expect(undoDepth()).toBe(0);
	});

	it('while settings are saving it cannot be closed (Cancel, X, Escape), says so, and a late success still applies once', async () => {
		let finish!: (v: unknown) => void;
		vi.mocked(api.saveDashboardSettings).mockReturnValueOnce(new Promise((r) => (finish = r)) as never);
		const onClose = vi.fn();
		open(onClose);
		try {
			await screen.findByText('Check timeout');
			await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'During' } });
			await section('Settings');
			await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
			await save();
			await waitFor(() => expect(api.saveDashboardSettings).toHaveBeenCalled());
			expect(screen.getByRole('button', { name: /Saving/ })).toBeDisabled();
			const cancel = screen.getByRole('button', { name: 'Cancel' });
			expect(cancel).toBeDisabled();
			await fireEvent.click(cancel);
			await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
			await fireEvent.keyDown(screen.getByRole('tab', { name: 'Settings' }), { key: 'Escape' });
			expect(onClose).not.toHaveBeenCalled();
			expect(undoDepth()).toBe(0);
			finish(saved(5, { editIdleTimeoutMinutes: 15 }));
			await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
			expect((draft().header as { centerTitle?: string }).centerTitle).toBe('During');
			expect(undoDepth()).toBe(1);
		} finally {
			finish?.(saved(5, { editIdleTimeoutMinutes: 15 })); // never leave the save queue blocked
		}
	});

	it('Enter in a header text field saves', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Check timeout');
		const title = screen.getByLabelText(/Custom title/);
		await fireEvent.input(title, { target: { value: 'By Enter' } });
		await fireEvent.keyDown(title, { key: 'Enter' });
		await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
		expect((draft().header as { centerTitle?: string }).centerTitle).toBe('By Enter');
	});

	it('Ctrl+Enter saves from the Settings section', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Check timeout');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'By Ctrl' } });
		await section('Settings');
		await fireEvent.keyDown(screen.getByLabelText('Override for this dashboard: Check timeout'), { key: 'Enter', ctrlKey: true });
		await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
		expect((draft().header as { centerTitle?: string }).centerTitle).toBe('By Ctrl');
	});

	it('the dialog\'s Escape cancels it (no request, no draft change)', async () => {
		const onClose = vi.fn();
		open(onClose);
		await screen.findByText('Check timeout');
		await fireEvent.input(screen.getByLabelText(/Custom title/), { target: { value: 'Gone' } });
		await fireEvent.keyDown(screen.getByLabelText(/Custom title/), { key: 'Escape' });
		expect(onClose).toHaveBeenCalled();
		expect(undoDepth()).toBe(0);
	});
});

// The Settings section: the old DashboardSettingsModal's behaviour, now inside the one dialog.
describe('DashboardEditModal Settings section', () => {
	async function openSettings(onClose: () => void = () => {}) {
		open(onClose);
		await section('Settings');
	}

	it('shows inherited value when override is null', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		await openSettings();
		expect(await screen.findByText('Inherited: 15 minutes')).toBeInTheDocument();
		expect(screen.getByText('Inherited: 5 minutes')).toBeInTheDocument();
		expect(screen.getByText('Edit mode idle timeout')).toBeInTheDocument();
		// Free layout is gone, and with it the dashboard's default layout setting.
		expect(screen.queryByText('Default layout for new tabs')).toBeNull();
	});

	it('save sends only changed overrides with revision', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(
			serverSettings({ statusCheckTimeoutSeconds: 20 }, { ...effective, statusCheckTimeoutSeconds: 20 })
		);
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5, { editIdleTimeoutMinutes: 30 }));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await fireEvent.input(screen.getByLabelText('Edit mode idle timeout'), { target: { value: '30' } });
		await save();
		await waitFor(() => expect(api.saveDashboardSettings).toHaveBeenCalled());
		expect(api.saveDashboardSettings).toHaveBeenCalledWith('d1', { editIdleTimeoutMinutes: 30 }, 4);
		await waitFor(() => expect(onClose).toHaveBeenCalled());
	});

	it('the status-check gate: Enabled / Disabled, Disabled saved as false, Enabled as null (key removed)', async () => {
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5, { statusChecksEnabled: false }));
		await openSettings();
		const group = await screen.findByRole('group', { name: 'Status checks for tiles in this dashboard' });
		expect(screen.queryByLabelText('Override for this dashboard: Status checks')).toBeNull();
		expect((within(group).getByRole('radio', { name: 'Enabled' }) as HTMLInputElement).checked).toBe(true);
		await fireEvent.click(within(group).getByRole('radio', { name: 'Disabled' }));
		expect(within(group).getByText('No tile in this dashboard is checked, whatever its own setting.')).toBeInTheDocument();
		await save();
		await waitFor(() => expect(api.saveDashboardSettings).toHaveBeenCalledWith('d1', { statusChecksEnabled: false }, 4));
	});

	it('a Disabled dashboard switched to Enabled removes the key; global Disabled is said to make it have no effect', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings({ statusChecksEnabled: false }, { ...effective, statusChecksEnabled: false }));
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5, { statusChecksEnabled: null }));
		globalIs('false');
		await openSettings();
		const group = await screen.findByRole('group', { name: 'Status checks for tiles in this dashboard' });
		expect((within(group).getByRole('radio', { name: 'Disabled' }) as HTMLInputElement).checked).toBe(true);
		expect(await within(group).findByText('Status monitoring is disabled in Settings, so this setting has no effect')).toBeInTheDocument();
		await fireEvent.click(within(group).getByRole('radio', { name: 'Enabled' }));
		await save();
		await waitFor(() => expect(api.saveDashboardSettings).toHaveBeenCalledWith('d1', { statusChecksEnabled: null }, 4));
	});

	it('reset to inherit sends an explicit null', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(
			serverSettings({ statusCheckTimeoutSeconds: 20 }, { ...effective, statusCheckTimeoutSeconds: 20 })
		);
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5, { statusCheckTimeoutSeconds: null }));
		await openSettings();
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByRole('button', { name: 'Reset to inherit: Check timeout' }));
		await save();
		await waitFor(() =>
			expect(api.saveDashboardSettings).toHaveBeenCalledWith('d1', { statusCheckTimeoutSeconds: null }, 4)
		);
	});

	it('updates the store revision and settings after a successful save (the session follows)', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5, { editIdleTimeoutMinutes: 30 }));
		await openSettings();
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await fireEvent.input(screen.getByLabelText('Edit mode idle timeout'), { target: { value: '30' } });
		await save();
		await waitFor(() => expect(get(config)!.dashboards[0].revision).toBe(5));
		expect((get(config)!.dashboards[0].settings as Record<string, unknown>).editIdleTimeoutMinutes).toBe(30);
		expect(vi.mocked(api.saveDashboardSettings).mock.calls[0][2]).toBe(4);
		expect(get(session)!.baseRevision).toBe(5);
	});

	it('shows an inline error on conflict and does not apply or close', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboardSettings).mockRejectedValue(new api.ConflictError('d1', 9));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(/changed somewhere else/i);
		expect(onClose).not.toHaveBeenCalled();
		expect(get(config)!.dashboards[0].revision).toBe(4);
	});

	it('sends the store revision, not the freshly fetched one', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue({ ...serverSettings(), revision: 6 });
		vi.mocked(api.saveDashboardSettings).mockRejectedValue(new api.ConflictError('d1', 6));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent(/changed somewhere else/i);
		expect(vi.mocked(api.saveDashboardSettings).mock.calls[0][2]).toBe(4);
		expect(get(saveConflict)).toEqual({ dashboardId: 'd1' });
		expect(get(config)!.dashboards[0].revision).toBe(4);
		expect(onClose).not.toHaveBeenCalled();
	});

	it('shows the server message on a 400', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboardSettings).mockRejectedValue(new Error('interval must be at least 1'));
		await openSettings();
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Check interval'));
		await save();
		expect(await screen.findByRole('alert')).toHaveTextContent('interval must be at least 1');
	});

	it('routes a migration failure to the migrationFailure store', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboardSettings).mockRejectedValue(new api.MigrationFailedError('boom'));
		await openSettings();
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Check interval'));
		await save();
		await waitFor(() => expect(get(migrationFailure)).toBe('boom'));
	});

	it('shows an inline error when loading fails, not default rows; the Settings tab says so', async () => {
		vi.mocked(api.getDashboardSettings).mockRejectedValue(new Error('nope'));
		open();
		const tab = screen.getByRole('tab', { name: /Settings/ });
		await waitFor(() => expect(tab.getAttribute('aria-describedby')).toBe('dash-edit-settings-failed'));
		expect(document.getElementById('dash-edit-settings-failed')).toHaveTextContent(/couldn't load/i);
		await section('Settings');
		expect(await screen.findByRole('alert')).toHaveTextContent('nope');
		expect(screen.queryByText('Check timeout')).not.toBeInTheDocument();
	});

	it('rejects an emptied number field inline and disables Save', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		await openSettings();
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await fireEvent.input(screen.getByLabelText('Edit mode idle timeout'), { target: { value: '' } });
		expect(await screen.findByText(/whole number/i)).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
		expect(api.saveDashboardSettings).not.toHaveBeenCalled();
	});

	it('the idle timeout (0 = off) is a tick box; unticked saves 0, ticked asks for at least 1; units sit after the box', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5, { editIdleTimeoutMinutes: 0 }));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		// Overridden: on (the global 15 minutes), the amount with its unit after it.
		const tick = screen.getByLabelText('Edit mode idle timeout: On') as HTMLInputElement;
		expect(tick.checked).toBe(true);
		const amount = screen.getByLabelText('Edit mode idle timeout') as HTMLInputElement;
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
		expect(screen.queryByLabelText('Edit mode idle timeout')).toBeNull();
		await save();
		await waitFor(() => expect(api.saveDashboardSettings).toHaveBeenCalledWith('d1', { editIdleTimeoutMinutes: 0 }, 4));
		await waitFor(() => expect(onClose).toHaveBeenCalled());
	});

	it('ticking it on again brings back the last amount', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		await openSettings();
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		await fireEvent.input(screen.getByLabelText('Edit mode idle timeout'), { target: { value: '40' } });
		await fireEvent.click(screen.getByLabelText('Edit mode idle timeout: On'));
		await fireEvent.click(screen.getByLabelText('Edit mode idle timeout: Off'));
		expect((screen.getByLabelText('Edit mode idle timeout') as HTMLInputElement).value).toBe('40');
	});

	it('a ticked amount above the global maximum is refused in the dialog, as the global page does; the tick box is named by its visible word (m-d, m-e)', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		await openSettings();
		await screen.findByText('Check timeout');
		await fireEvent.click(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout'));
		const tick = screen.getByLabelText('Edit mode idle timeout: On') as HTMLInputElement;
		expect(tick.closest('label')!.textContent!.trim()).toBe('On'); // its name contains the visible word
		await fireEvent.input(screen.getByLabelText('Edit mode idle timeout'), { target: { value: '99999' } });
		expect(await screen.findByText(/at most 1440/i)).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
		await fireEvent.click(tick);
		expect(screen.getByLabelText('Edit mode idle timeout: Off')).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Save' })).not.toBeDisabled();
	});

	it('if the global settings cannot be loaded, only the row that needs them says so and is disabled; the others keep working (n-2)', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings());
		vi.mocked(api.listSettings).mockRejectedValue(new Error('Server error (500)'));
		vi.mocked(api.saveDashboardSettings).mockResolvedValue(saved(5, { statusCheckIntervalMinutes: 9 }));
		const onClose = vi.fn();
		await openSettings(onClose);
		await screen.findByText('Check timeout');
		// The edit-idle row: a visible reason, its override can't be switched, no amount box.
		const idleRow = screen.getByText('Edit mode idle timeout').closest('.row') as HTMLElement;
		await waitFor(() => expect(idleRow.textContent).toMatch(/Couldn't load the global settings/));
		expect(idleRow.textContent).toMatch(/Server error \(500\)/);
		expect(screen.getByLabelText('Override for this dashboard: Edit mode idle timeout')).toBeDisabled();
		expect(screen.queryByLabelText('Edit mode idle timeout')).toBeNull();
		// The other rows work: override, edit and save one.
		const interval = screen.getByLabelText('Override for this dashboard: Check interval');
		expect(interval).not.toBeDisabled();
		await fireEvent.click(interval);
		await fireEvent.input(screen.getByLabelText('Check interval'), { target: { value: '9' } });
		expect(screen.getByRole('button', { name: 'Save' })).not.toBeDisabled();
		await save();
		await waitFor(() => expect(api.saveDashboardSettings).toHaveBeenCalledWith('d1', { statusCheckIntervalMinutes: 9 }, 4));
		await waitFor(() => expect(onClose).toHaveBeenCalled());
	});

	it('an inherited 0 reads Off', async () => {
		vi.mocked(api.getDashboardSettings).mockResolvedValue(serverSettings({}, { ...effective, editIdleTimeoutMinutes: 0 }));
		await openSettings();
		await screen.findByText('Check timeout');
		expect(screen.getByText('Edit mode idle timeout').closest('.row')!.textContent).toContain('Inherited: Off');
	});
});
