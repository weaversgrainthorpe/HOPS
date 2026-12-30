import { describe, it, expect } from 'vitest';
import { iconPlace, pictureBackgroundPlace } from './places';
import { usedByLine, type IconUse } from '#lib/icons/iconManage.ts';
import { usedByLine as bgUsedByLine } from '#lib/backgrounds/backgroundManage.ts';
import type { UsePlace } from '#lib/generated/wire.ts';

// Task 46: the places listed under an icon or a background background, and the group heading's words.
const home = { dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };

describe('iconPlace', () => {
	it('a detector category or detector: where it is, and Locate opens Settings › Discovery › Detectors', () => {
		const c = iconPlace({ kind: 'detector-category', id: 'lab', name: 'Lab', dashboard: '', dashboardId: '' }, 0);
		expect(c).toMatchObject({ kind: 'detector-category', name: 'Lab', path: 'Detector category in Settings › Discovery › Detectors', settingsHref: '/settings/discovery/detectors?manage=categories&category=lab' });
		const d = iconPlace({ kind: 'detector', id: 'user/lab', name: 'Lab app', dashboard: '', dashboardId: '' }, 1);
		expect(d).toMatchObject({ path: 'Detector in Settings › Discovery › Detectors', settingsHref: '/settings/discovery/detectors' });
	});

	it('an icon or background category: where it is, and Locate opens its Settings page’s Manage categories dialog on it (Tasks 82 and 96)', () => {
		const i = iconPlace({ kind: 'icon-category', id: 'pets', name: 'Pets', dashboard: '', dashboardId: '' }, 0);
		expect(i).toMatchObject({ kind: 'icon-category', name: 'Pets', path: 'Icon category in Settings › Icons', settingsHref: '/settings/icons?manage=categories&category=pets' });
		// An id that needs escaping in an address is escaped.
		expect(iconPlace({ kind: 'icon-category', id: 'a b&c', name: 'X', dashboard: '', dashboardId: '' }, 0).settingsHref).toBe('/settings/icons?manage=categories&category=a%20b%26c');
		const b = iconPlace({ kind: 'background-category', id: 'b1', name: 'Holidays', dashboard: '', dashboardId: '' }, 1);
		expect(b).toMatchObject({ path: 'Background category in Settings › Backgrounds', settingsHref: '/settings/backgrounds?manage=categories&category=b1' });
	});

	it('a tile: its name, the path Dashboard › Tab › Folder…, and the reports’ tile (for Locate and Edit…)', () => {
		const u: IconUse = { kind: 'tile', id: 't1', name: 'Plex', ...home, tabId: 'tab1', tab: 'Main', folderIds: ['f1', 'f2'], folders: ['Media', 'Inner'] };
		const p = iconPlace(u, 0, { iconUrl: '/pictures/a.png' });
		expect(p).toMatchObject({ key: 'tile:d1:t1', kind: 'tile', name: 'Plex', path: 'Home › Main › Media › Inner', iconUrl: '/pictures/a.png' });
		expect(p.tile).toEqual({ id: 't1', name: 'Plex', dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home', tabId: 'tab1', folderIds: ['f1', 'f2'] });
		expect(p.locate).toBeUndefined();
	});

	it('a folder, tab or dashboard says what it is; Locate opens the folder chain, the tab, or the dashboard', () => {
		const f = iconPlace({ kind: 'folder', id: 'f2', name: 'Inner', ...home, tabId: 'tab1', tab: 'Main', folderIds: ['f1'], folders: ['Media'] }, 0);
		expect([f.name, f.path]).toEqual(['Inner', 'Folder on Home › Main › Media']);
		expect(f.locate).toMatchObject({ kind: 'folder', id: 'f2', folderIds: ['f1', 'f2'], tabId: 'tab1' });
		const t = iconPlace({ kind: 'tab', id: 'tab1', name: 'Main', ...home, tabId: 'tab1', tab: 'Main' }, 1);
		expect([t.name, t.path]).toEqual(['Main', 'Tab on Home']);
		expect(t.locate).toMatchObject({ kind: 'tab', id: 'tab1', folderIds: [] });
		const d = iconPlace({ kind: 'dashboard', id: 'd1', name: 'Home', ...home }, 2);
		expect([d.name, d.path, d.dashboardPath]).toEqual(['Home', 'Dashboard', '/home']);
	});

	it('without the ids (an older answer) there is nothing to go to: no buttons, never a button that goes nowhere', () => {
		const p = iconPlace({ kind: 'tile', name: '', dashboardId: 'd1', dashboard: 'Home', tab: 'Main' }, 3);
		expect(p).toMatchObject({ key: 'tile#3', name: 'Untitled', path: 'Home › Main' });
		expect(p.tile).toBeUndefined();
		expect(p.locate).toBeUndefined();
		expect(p.dashboardPath).toBeUndefined();
	});
});

describe('pictureBackgroundPlace', () => {
	const uses: UsePlace[] = [
		{ kind: 'dashboard', id: 'd1', name: 'Home', ...home },
		{ kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', slideshow: true, ...home },
		{ kind: 'folder', id: 'f2', name: 'Services', tabId: 't1', tab: 'Media', folderIds: ['f1'], folders: ['Outer'], ...home }
	];
	it('by name, with what it is; every kind has Edit… for its background (Task 48), a tab or folder Locate', () => {
		const ps = uses.map(pictureBackgroundPlace);
		expect(ps.map((p) => [p.name, p.path])).toEqual([
			['Home', 'Dashboard'],
			['Home › Media', 'Tab, one of its slideshow backgrounds'],
			['Home › Media › Outer › Services', 'Folder']
		]);
		expect(ps.map((p) => p.background)).toEqual([
			{ kind: 'dashboard', id: 'd1', name: 'Home', dashboardId: 'd1', dashboardName: 'Home' },
			{ kind: 'tab', id: 't1', name: 'Home › Media', dashboardId: 'd1', dashboardName: 'Home' },
			{ kind: 'folder', id: 'f2', name: 'Home › Media › Outer › Services', dashboardId: 'd1', dashboardName: 'Home' }
		]);
		expect(ps[0].dashboardPath).toBe('/home');
		expect(ps[0].locate).toBeUndefined();
		expect(ps[1].locate).toMatchObject({ kind: 'tab', id: 't1', tabId: 't1', folderIds: [] });
		expect(ps[2].locate).toMatchObject({ kind: 'folder', id: 'f2', folderIds: ['f1', 'f2'] });
	});
});

describe('group heading words', () => {
	it('"used by …" or "not used"; the places themselves are listed, not named here', () => {
		const t = (n: number): IconUse[] => Array.from({ length: n }, () => ({ kind: 'tile', name: 'x', ...home }));
		expect(usedByLine([])).toBe('not used');
		expect(usedByLine(t(3))).toBe('used by 3 tiles');
		expect(usedByLine([...t(1), { kind: 'folder', name: 'f', ...home }])).toBe('used by 1 tile and 1 folder');
		expect(bgUsedByLine([])).toBe('not used');
		expect(bgUsedByLine([{ kind: 'tab', id: 't', name: 'T', ...home }])).toBe('used by 1 tab');
	});
});
// The source tag (only where it adds to the category) is the one list's row words now: pictures/pictureList.test.ts
// (shownTag). Search by a place that uses an entry is the server's (ruling 2: store TestListSearchMatchesWhereUsed),
// and the usage answer is the generated wire type, read as sent.
