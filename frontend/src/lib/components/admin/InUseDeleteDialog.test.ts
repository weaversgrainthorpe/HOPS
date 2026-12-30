import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, within, waitFor } from '@testing-library/svelte';

// Task 87 fix round 1 (I1): the in-use question's Locate reveals the place, then closes the question, as
// Search's Locate does, so the place is never left under the dialog (an icon category's Locate stays on
// Settings › Icons). Nothing is deleted.
const nav = vi.hoisted(() => ({ goto: vi.fn() }));
vi.mock('$app/navigation', () => ({ goto: nav.goto }));
const show = vi.hoisted(() => ({ showOnDashboard: vi.fn() }));
vi.mock('#lib/utils/showIt.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/showIt.ts')), showOnDashboard: show.showOnDashboard }));

import InUseDeleteDialog from './InUseDeleteDialog.svelte';
import type { UsagePlace } from '#lib/usage/places.ts';

const place = (p: Partial<UsagePlace> & { key: string }): UsagePlace => ({ kind: 'tab', name: p.key, path: '', ...p }) as UsagePlace;

function open() {
	const oncancel = vi.fn();
	const ondelete = vi.fn();
	render(InUseDeleteDialog, {
		props: {
			id: 'in-use',
			title: 'Delete "Pic"?',
			places: [
				{ label: 'Icon category "Pets" in Settings › Icons', usage: place({ key: 'icon-category:pets', kind: 'icon-category', settingsHref: '/settings/icons?manage=categories&category=pets' }) },
				{ label: 'Tab "Main" on Home', usage: place({ key: 'tab:t1', locate: { kind: 'tab', id: 't1', dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home' } as never }) },
				{ label: 'Dashboard "Home"', usage: place({ key: 'dashboard:d1', kind: 'dashboard', dashboardPath: '/home', dashboardName: 'Home' }) }
			],
			afterText: 'they show no icon.',
			oncancel,
			ondelete
		}
	});
	const list = screen.getByRole('list', { name: 'Where it is used' });
	const locate = (at: number) => within(list.querySelectorAll('li')[at] as HTMLElement).getByRole('button', { name: /Locate/ });
	return { oncancel, ondelete, locate };
}

beforeEach(() => {
	nav.goto.mockReset();
	nav.goto.mockResolvedValue(undefined);
	show.showOnDashboard.mockReset();
});

// Review round 3 of Task 179: a count over 999 is in the one number style (formatCount).
describe('InUseDeleteDialog: how many places', () => {
	it('"It is used by these 1,500 places"', () => {
		render(InUseDeleteDialog, {
			props: {
				id: 'in-use', title: 'Delete "Pic"?',
				places: Array.from({ length: 1500 }, (_, i) => ({ label: `Tab "T${i}" on Home`, usage: place({ key: `tab:t${i}` }) })),
				afterText: 'they show no icon.', oncancel: vi.fn(), ondelete: vi.fn()
			}
		});
		expect(screen.getByText(/It is used by these 1,500 places:/)).toBeTruthy();
	});
});

describe('InUseDeleteDialog: Locate closes the question after revealing the place', () => {
	it('a Settings place (the same page: an icon category on Settings › Icons): opens its Manage categories dialog, then closes', async () => {
		const { oncancel, ondelete, locate } = open();
		await fireEvent.click(locate(0));
		expect(nav.goto).toHaveBeenCalledWith('/settings/icons?manage=categories&category=pets');
		await waitFor(() => expect(oncancel).toHaveBeenCalledTimes(1));
		expect(ondelete).not.toHaveBeenCalled();
	});

	it('a tab or folder: shown on its dashboard, then closes', async () => {
		const { oncancel, ondelete, locate } = open();
		await fireEvent.click(locate(1));
		expect(show.showOnDashboard).toHaveBeenCalledTimes(1);
		expect(oncancel).toHaveBeenCalledTimes(1);
		expect(ondelete).not.toHaveBeenCalled();
	});

	it('a dashboard: opened, then closes', async () => {
		const { oncancel, ondelete, locate } = open();
		await fireEvent.click(locate(2));
		expect(nav.goto).toHaveBeenCalledTimes(1);
		expect(oncancel).toHaveBeenCalledTimes(1);
		expect(ondelete).not.toHaveBeenCalled();
	});
});

// Phase 3.8 a5 (owner ruling 1.8): a helper computer a tile uses can't be removed. The question names the places, says
// what to do instead of what removing does, and has no delete button.
describe('InUseDeleteDialog: refused (no delete)', () => {
	it('lists the places, says what to do and how many more, and has only Cancel', async () => {
		const oncancel = vi.fn();
		render(InUseDeleteDialog, {
			props: {
				id: 'in-use', title: 'Can\'t remove "NAS" from HOPS yet',
				places: [{ label: 'Home › Main › Backup', usage: place({ key: 'tile:t1' }) }],
				more: 3, moreWhat: 'tile',
				refused: 'To remove it, first choose another computer for each of these tiles.',
				afterText: 'unused', oncancel
			}
		});
		const dialog = screen.getByRole('dialog');
		expect(within(dialog).getByText('It is used by these 4 places:')).toBeTruthy();
		expect(dialog.textContent).toContain('…and 3 more tiles.');
		expect(dialog.textContent).toContain('To remove it, first choose another computer for each of these tiles.');
		expect(dialog.textContent).not.toContain('If you');
		expect(within(dialog).queryByRole('button', { name: /anyway|Delete/ })).toBeNull();
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
		expect(oncancel).toHaveBeenCalled();
	});
});
