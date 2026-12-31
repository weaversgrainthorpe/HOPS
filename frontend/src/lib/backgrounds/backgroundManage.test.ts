import { describe, it, expect } from 'vitest';
import { afterDeleteText, sizeText, backgroundTypeProblem } from './backgroundManage';

// Rework 3.4: the list of backgrounds is the server's one list (PictureList). Its sorting, Category list, counts and
// search are the server's (backend/internal/store picture_list_test.go); a row's facts and its missing file are
// pictures/pictureList.test.ts; where each is used is the generated wire type, read as sent; a delete anyway clears
// the places (store TestTablesBackgrounds), so no place is left showing a picture that can't load.

const base = { dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };
const dash = { kind: 'dashboard', id: 'd1', name: 'Home', ...base };
const tab = { kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', ...base };
const folder = {
	kind: 'folder', id: 'f2', name: 'Services', tabId: 't1', tab: 'Media', folderIds: ['f1', 'f2'], folders: ['Outer', 'Services'], ...base
};

describe('backgroundManage', () => {
	it("a delete anyway: what each kind of place shows once it is gone, in its own sentence (R3.4 fifth-builder ruling)", () => {
		// The delete clears each place (store.DeleteBackground): the choice goes, a slideshow loses the picture.
		expect(afterDeleteText([dash, tab, folder])).toBe(
			"A dashboard shows its theme's plain background instead. A tab shows its dashboard's background instead. A folder shows what is behind it."
		);
		expect(afterDeleteText([{ ...tab, slideshow: true }])).toBe(
			'A slideshow goes on with its other backgrounds; one with none left shows what is behind it.'
		);
		// Only the kinds there are, each said once.
		expect(afterDeleteText([folder, folder])).toBe('A folder shows what is behind it.');
		expect(afterDeleteText([])).toBe('');
	});

	it('file sizes in words', () => {
		expect(sizeText(1_572_864)).toBe('1.5 MB');
		expect(sizeText(2048)).toBe('2 KB');
		expect(sizeText(500)).toBe('500 bytes');
		// Task 9.39 (A39-15): the one number style (R30), and GB from 1 GB up.
		expect(sizeText(1_034_000)).toBe('1,010 KB');
		expect(sizeText(1_048_000)).toBe('1,023 KB');
		expect(sizeText(1010 * 1024 ** 2)).toBe('1,010.0 MB');
		expect(sizeText(2 * 1024 ** 3)).toBe('2.0 GB');
		expect(sizeText(1.5 * 1024 ** 4)).toBe('1,536.0 GB');
		// One byte is said as one (Task 5.A3c, item E), through the one counted noun.
		expect(sizeText(1)).toBe('1 byte');
		expect(sizeText(0)).toBe('0 bytes');
	});

	it('upload types', () => {
		expect(backgroundTypeProblem({ type: 'image/png', name: 'a.png' })).toBeNull();
		expect(backgroundTypeProblem({ type: 'image/svg+xml', name: 'a.svg' })).toMatch(/JPEG, PNG, GIF or WebP/);
	});
});
