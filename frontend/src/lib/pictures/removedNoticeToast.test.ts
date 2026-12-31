import { describe, it, expect, vi, beforeEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { get } from 'svelte/store';
import { toast } from '#lib/stores/toast.ts';
import { tellRemovedPictures, resetRemovedToast, forgetPageState, REMOVED_TOAST_TEXT } from './removedNoticeToast';

// Task 195: the admin is told wherever they sign in (a dashboard too), with a button straight to the list,
// once per list per sign-in; never inside Settings, where the notice says it.
describe('tellRemovedPictures', () => {
	beforeEach(() => {
		resetRemovedToast();
		sessionStorage.clear();
		for (const t of get(toast)) toast.remove(t.id);
	});
	// As GET /api/config sends them: the store marks each notice that tells of removed pictures.
	const removedLink = { href: '/settings/database/removed-pictures', label: 'Settings › Database › Removed pictures' };
	const imported = { id: 'stored-4', kind: 'import-pictures-removed', level: 'warning', picturesRemoved: true, link: removedLink, at: '2026-12-05T09:00:00Z' };
	const notices = [imported, { id: 'stored-6', kind: 'restore-recovered', level: 'warning' }];

	it('signed in on a dashboard: one short message with Open the list, once per list', () => {
		const go = vi.fn();
		tellRemovedPictures(notices, true, true, '/home', go);
		const shown = get(toast);
		expect(shown).toHaveLength(1);
		expect(shown[0]).toMatchObject({ type: 'warning', message: REMOVED_TOAST_TEXT, duration: 10000 });
		shown[0].action!.onClick();
		expect(go).toHaveBeenCalledWith('/settings/database/removed-pictures');
		tellRemovedPictures(notices, true, true, '/home', go);
		expect(get(toast)).toHaveLength(1);
	});

	// Task 9.39 (A39-2): the notice's own words (store notices.go, "pictures-removed"): the list also holds picture files
	// of the admin's own that were gone or damaged, and those came from no other site.
	it("says what the notice in Settings says, never that they came from other sites", () => {
		expect(REMOVED_TOAST_TEXT).toBe("Some pictures couldn't be kept. See which, where they were used and why on Settings › Database › Removed pictures.");
		const go = readFileSync(resolve(process.cwd(), '../backend/internal/store/notices.go'), 'utf8');
		expect(go).toContain(`"${REMOVED_TOAST_TEXT.split('.')[0]}"`);
	});

	// Review 2, N2: every full page load starts "signed out, not checked yet": that is never a sign-out.
	it('a reload (not checked yet, then signed in) tells only once', () => {
		tellRemovedPictures(notices, false, false, '/home', vi.fn());
		tellRemovedPictures(notices, true, true, '/home', vi.fn());
		forgetPageState(); // a reload: the page starts again, the session remembers
		tellRemovedPictures(notices, false, false, '/home', vi.fn());
		tellRemovedPictures(notices, true, true, '/home', vi.fn());
		expect(get(toast)).toHaveLength(1);
	});

	it('a real sign-out forgets; the next sign-in tells again', () => {
		tellRemovedPictures(notices, true, true, '/home', vi.fn());
		tellRemovedPictures(notices, false, true, '/home', vi.fn());
		tellRemovedPictures(notices, true, true, '/home', vi.fn());
		expect(get(toast)).toHaveLength(2);
	});

	it('signed out from the start: nothing', () => {
		tellRemovedPictures(notices, false, true, '/home', vi.fn());
		expect(get(toast)).toHaveLength(0);
	});

	it('inside Settings (the notice is there): no message, and it is not used up', () => {
		tellRemovedPictures(notices, true, true, '/settings/backups', vi.fn());
		tellRemovedPictures(notices, true, true, '/settings/database/removed-pictures', vi.fn());
		expect(get(toast)).toHaveLength(0);
		tellRemovedPictures(notices, true, true, '/home', vi.fn());
		expect(get(toast)).toHaveLength(1);
	});

	// The import's, the upgrade's and the restore's notices are told by what the store says of them,
	// never by the shape of their ids.
	it.each([
		['an import', imported],
		['an upgrade', { id: 'stored-2', kind: 'upgrade-changes', report: true, picturesRemoved: true, link: removedLink }],
		['a restore', { id: 'stored-3', kind: 'restore-report', report: true, picturesRemoved: true, link: removedLink }],
		['a restore or upgrade raised on its own', { id: 'stored-7', kind: 'pictures-removed', level: 'warning', picturesRemoved: true, link: removedLink }]
	])('the notice of %s that removed pictures is told', (_what, n) => {
		tellRemovedPictures([n], true, true, '/home', vi.fn());
		expect(get(toast)).toHaveLength(1);
	});

	it('a notice about anything else is not told, whatever its id or kind', () => {
		tellRemovedPictures(
			[
				{ id: 'stored-6', kind: 'restore-recovered', level: 'warning' },
				{ id: 'stored-2', kind: 'upgrade-changes', report: true },
				{ id: 'removed-pictures-5', level: 'warning' },
				{ id: 'stored-8', kind: 'pictures-removed', level: 'warning', picturesRemoved: false }
			],
			true,
			true,
			'/home',
			vi.fn()
		);
		expect(get(toast)).toHaveLength(0);
	});

	it('the same notice raised again (a second import of that file) is told again', () => {
		tellRemovedPictures([imported], true, true, '/home', vi.fn());
		tellRemovedPictures([{ ...imported, at: '2026-12-06T09:00:00Z' }], true, true, '/home', vi.fn());
		expect(get(toast)).toHaveLength(2);
	});
});
