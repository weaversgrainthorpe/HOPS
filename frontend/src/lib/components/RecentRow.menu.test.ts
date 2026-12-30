// The Recently used options menu works by keyboard, as the Manage menu of Settings › HOPS helpers does (tenet 12, R10),
// and Clear history asks first (tenet 5).
import { describe, it, expect, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';
import RecentRow from './RecentRow.svelte';
import { confirmModalState, closeConfirmModal } from '#lib/stores/confirmModal.ts';
import { loadRecent, recordTileOpen, setRecentOn } from '#lib/utils/recentTiles.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

const dashboard = {
	id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false,
	tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [
		{ kind: 'link', id: 'a', name: 'Plex', link: { url: 'http://plex.example.lan', statusCheck: false }, placement: { x: 0, y: 0 } }
	] }]
} as unknown as TreeDashboard;

const button = () => screen.getByRole('button', { name: 'Recently used options' });
const item = (name: string) => screen.getByRole('menuitem', { name });

beforeEach(async () => {
	localStorage.clear();
	setRecentOn(true);
	recordTileOpen('d', 'a');
	render(RecentRow, { props: { dashboard } });
	button().focus();
	await fireEvent.click(button());
});

describe('the Recently used options menu', () => {
	it('opens on its first item; the arrows, Home and End move; Escape closes it and goes back to the button', async () => {
		await waitFor(() => expect(document.activeElement).toBe(item('Clear history')));
		const menu = screen.getByRole('menu');
		await fireEvent.keyDown(menu, { key: 'ArrowDown' });
		expect(document.activeElement).toBe(item('Hide recently used'));
		await fireEvent.keyDown(menu, { key: 'ArrowDown' });
		expect(document.activeElement).toBe(item('Clear history'));
		await fireEvent.keyDown(menu, { key: 'End' });
		expect(document.activeElement).toBe(item('Hide recently used'));
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(screen.queryByRole('menu')).toBeNull();
		expect(document.activeElement).toBe(button());
	});

	it('tabbing out of it closes it', async () => {
		const out = document.body.appendChild(document.createElement('button'));
		await fireEvent.focusOut(item('Hide recently used'), { relatedTarget: out });
		expect(screen.queryByRole('menu')).toBeNull();
		out.remove();
	});

	it('Clear history asks first: Cancel keeps the history, the button clears it', async () => {
		await fireEvent.click(item('Clear history'));
		expect(get(confirmModalState).options?.title).toBe('Clear the Recently used history?');
		closeConfirmModal(false);
		await Promise.resolve();
		expect(loadRecent('d')).toHaveLength(1);
		await fireEvent.click(button());
		await fireEvent.click(item('Clear history'));
		closeConfirmModal(true);
		await waitFor(() => expect(loadRecent('d')).toHaveLength(0));
	});
});
