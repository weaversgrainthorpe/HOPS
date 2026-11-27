import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { toast } from '$lib/stores/toast';
import { tellRemovedPictures, resetRemovedToast, forgetPageState, REMOVED_TOAST_TEXT } from './removedNoticeToast';

// Task 195: the admin is told wherever they sign in (a dashboard too), with a button straight to the list,
// once per list per sign-in; never inside Settings, where the notice says it.
describe('tellRemovedPictures', () => {
	beforeEach(() => {
		resetRemovedToast();
		sessionStorage.clear();
		for (const t of get(toast)) toast.remove(t.id);
	});
	const notices = [{ id: 'removed-pictures-4', level: 'warning' }, { id: 'removed-pictures-5' }, { id: 'other', level: 'warning' }];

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
});
