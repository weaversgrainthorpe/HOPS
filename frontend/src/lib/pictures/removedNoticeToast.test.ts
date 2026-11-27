import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { toast } from '$lib/stores/toast';
import { tellRemovedPictures, resetRemovedToast, REMOVED_TOAST_TEXT } from './removedNoticeToast';

// Task 195: the admin is told wherever they sign in (a dashboard too), with a button straight to the list.
describe('tellRemovedPictures', () => {
	beforeEach(() => {
		resetRemovedToast();
		sessionStorage.clear();
		for (const t of get(toast)) toast.remove(t.id);
	});
	const notices = [{ id: 'removed-pictures-4', level: 'warning' }, { id: 'removed-pictures-5' }, { id: 'other', level: 'warning' }];

	it('signed in on a dashboard: one short message with Open the list, once per list', () => {
		const go = vi.fn();
		tellRemovedPictures(notices, true, '/home', go);
		const shown = get(toast);
		expect(shown).toHaveLength(1);
		expect(shown[0]).toMatchObject({ type: 'warning', message: REMOVED_TOAST_TEXT, duration: 10000 });
		shown[0].action!.onClick();
		expect(go).toHaveBeenCalledWith('/settings/database/removed-pictures');
		tellRemovedPictures(notices, true, '/home', go);
		expect(get(toast)).toHaveLength(1);
	});

	it('signed out: nothing; the next sign-in tells again', () => {
		tellRemovedPictures(notices, false, '/home', vi.fn());
		expect(get(toast)).toHaveLength(0);
		tellRemovedPictures(notices, true, '/home', vi.fn());
		tellRemovedPictures(notices, false, '/home', vi.fn());
		tellRemovedPictures(notices, true, '/home', vi.fn());
		expect(get(toast)).toHaveLength(2);
	});

	it('on the list itself: no message', () => {
		tellRemovedPictures(notices, true, '/settings/database/removed-pictures', vi.fn());
		expect(get(toast)).toHaveLength(0);
	});
});
