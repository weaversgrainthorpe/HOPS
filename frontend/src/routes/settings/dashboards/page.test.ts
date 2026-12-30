import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';

// /settings/dashboards: the dashboard list, its own page under the settings shell.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));

import { config, migrationFailure } from '#lib/stores/config.ts';
import Page from './+page.svelte';
import type { Config } from '#lib/types/index.ts';

beforeEach(() => {
	migrationFailure.set(null);
	config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1, tabs: [] }] } as unknown as Config);
});

describe('/settings/dashboards', () => {
	it('shows the dashboard list with New dashboard', () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Dashboards', level: 2 })).toBeTruthy();
		expect(screen.getByRole('button', { name: /New dashboard/ })).toBeTruthy();
		// A row's name is not a heading (it sits inside the row's Open button).
		expect(screen.getByRole('button', { name: /^Home/ }).querySelector('.row-title')?.textContent).toBe('Home');
	});

	it('a failed migration: says the dashboards cannot be shown; never an empty list as if there were none', () => {
		migrationFailure.set('could not migrate');
		config.set(null);
		render(Page);
		expect(screen.getByRole('heading', { name: 'Dashboards', level: 2 })).toBeTruthy();
		expect(screen.getByText(/can't be shown until the problem at the top of this page is put right\. What to do is said there\.$/)).toBeTruthy();
		expect(screen.queryByRole('button', { name: /New dashboard/ })).toBeNull();
	});

	it('holds only the dashboards: no global settings, backups or factory reset here', () => {
		render(Page);
		expect(screen.queryByRole('button', { name: /Factory reset/ })).toBeNull();
		expect(screen.queryByRole('heading', { name: 'Global settings' })).toBeNull();
	});
});
