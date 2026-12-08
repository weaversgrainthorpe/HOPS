import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

vi.mock('$lib/utils/api', async (orig) => ({
	...(await orig<object>()),
	getDatabaseCheck: vi.fn(),
	startDatabaseCheck: vi.fn()
}));
vi.mock('$lib/stores/config', async (orig) => ({
	...(await orig<object>()),
	refreshServerNotices: vi.fn(async () => {})
}));

// /settings/database (Task 172): Check database on its own page, Settings › Password's layout.
import Page from './+page.svelte';
import { getDatabaseCheck, startDatabaseCheck } from '$lib/utils/api';
import { refreshServerNotices } from '$lib/stores/config';

const result = {
	startedAt: '2026-11-25T08:59:59Z',
	tookMs: 8,
	checkedAt: '2026-11-25T09:00:00Z',
	trigger: 'button',
	full: true,
	outcome: 'ok',
	physical: 'sound',
	dataChecked: true,
	findings: [],
	count: 0
};

describe('/settings/database', () => {
	it('shows the title, the lede and Check database, which works as before', async () => {
		vi.mocked(getDatabaseCheck).mockResolvedValue({ running: false, last: null });
		vi.mocked(startDatabaseCheck).mockResolvedValue({ started: true, status: { running: false, last: result } as never });
		render(Page);
		expect(screen.getByRole('heading', { name: 'Database', level: 2 })).toBeTruthy();
		// The owner's agreed words (2026-12-08), exactly.
		expect(document.querySelector('.lede')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			"Check database makes sure your saved dashboards aren't damaged. If something is wrong, it lists each problem and where to find it. Running the check doesn't change anything."
		);
		const button = await screen.findByRole('button', { name: /Check database/ });
		await fireEvent.click(button);
		expect(await screen.findByTestId('database-check-ok')).toHaveTextContent('No problems found');
		await waitFor(() => expect(refreshServerNotices).toHaveBeenCalled());
	});

	it('a damaged database points to Settings › Backups to restore', async () => {
		vi.mocked(getDatabaseCheck).mockResolvedValue({
			running: false,
			last: { ...result, outcome: 'damaged', physical: 'damaged', damagedReason: 'part of the file can\'t be read', findings: [{ kind: 'damaged', text: 'X.' }], count: 1 },
			damaged: { reason: 'part of the file can\'t be read', since: '2026-11-25T08:00:00Z' }
		} as never);
		render(Page);
		const box = await screen.findByTestId('database-check-damaged');
		expect(box.textContent?.replace(/\s+/g, ' ')).toContain('Restore a recent backup: on Settings › Backups, click the circular-arrow button (Restore) on the row of one made before');
		expect(screen.getByRole('link', { name: 'Settings › Backups' })).toHaveAttribute('href', '/settings/backups');
		expect(box.textContent).not.toContain('list below');
	});
});
