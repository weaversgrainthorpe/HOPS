import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';

// /settings/backups: the backups themselves are on the page; there is no button that opens a popup.
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	listBackups: vi.fn(async () => ({
		backups: [{ name: 'hops-1.db', createdAt: '2026-10-01T10:00:00Z', size: 1024, kind: 'manual' }],
		problems: []
	}))
}));

import Page from './+page.svelte';

describe('/settings/backups', () => {
	it('has its heading and shows the backups list directly, with no button that opens a popup', async () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Backups', level: 2 })).toBeTruthy();
		// The explanation (Task 187, the owner-approved lines), in the lede's one look: what is in a backup,
		// what never is, and every automatic trigger (an upgrade among them since Task 199); nothing untrue ("scrambled").
		const lede = document.querySelector('.lede')!;
		const text = lede.textContent!.replace(/\s+/g, ' ');
		expect(text).toContain(
			'A backup holds your dashboards, tabs, folders and tiles, your icons and backgrounds and their categories, Discovery and its categories, and every Global setting. It never holds the admin password, who is signed in, or the theme (each browser keeps its own).'
		);
		expect(text).toContain("HOPS takes a backup when it starts, before each change to your dashboards, icons, backgrounds, detectors or categories (saving a Global setting doesn't make one), and before an upgrade, a restore or a factory reset.");
		expect(text).not.toMatch(/scrambled|never holds a sign-in/);
		expect(document.querySelectorAll('.info-box')).toHaveLength(0);
		expect(screen.queryByRole('button', { name: /Open Backups/ })).toBeNull();
		expect(screen.queryByRole('dialog')).toBeNull();
		expect(await screen.findByRole('button', { name: /Create/ })).toBeTruthy();
	});
});
