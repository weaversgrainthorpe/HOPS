import { describe, it, expect } from 'vitest';
import { iconPlace, backgroundPlace } from './places';
import { shownSourceTag, usedByLine, filterIcons, parseUsageResponse, type IconUse } from '$lib/icons/iconManage';
import { usedByLine as bgUsedByLine, matchesBackground, type BackgroundUse } from '$lib/backgrounds/backgroundManage';

// Task 46: the places listed under an icon or a background picture, and the group heading's words.
const home = { dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };

describe('iconPlace', () => {
	it('a detector category or detector: where it is, and Locate opens Settings › Discovery › Detectors', () => {
		const c = iconPlace({ kind: 'detector-category', id: 'lab', name: 'Lab', dashboard: '', dashboardId: '' }, 0);
		expect(c).toMatchObject({ kind: 'detector-category', name: 'Lab', path: 'Detector category in Settings › Discovery › Detectors', settingsHref: '/settings/discovery/detectors?manage=categories&category=lab' });
		const d = iconPlace({ kind: 'detector', id: 'user/lab', name: 'Lab app', dashboard: '', dashboardId: '' }, 1);
		expect(d).toMatchObject({ path: 'Detector in Settings › Discovery › Detectors', settingsHref: '/settings/discovery/detectors' });
		const f = iconPlace({ kind: 'fingerprint', id: '4243', name: 'Lab print', dashboard: '', dashboardId: '' }, 2);
		expect(f).toMatchObject({ path: 'Icon fingerprint in Settings › Discovery › Fingerprints', settingsHref: '/settings/discovery/fingerprints' });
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
		const u: IconUse = { kind: 'tile', id: 't1', name: 'Plex', ...home, tabId: 'tab1', tab: 'Main', folder: 'Inner', folderIds: ['f1', 'f2'], folders: ['Media', 'Inner'] };
		const p = iconPlace(u, 0, { iconUrl: '/icons/a.png' });
		expect(p).toMatchObject({ key: 'tile:d1:t1', kind: 'tile', name: 'Plex', path: 'Home › Main › Media › Inner', iconUrl: '/icons/a.png' });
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
		expect(p).toMatchObject({ key: 'tile#3', name: '(no name)', path: 'Home › Main' });
		expect(p.tile).toBeUndefined();
		expect(p.locate).toBeUndefined();
		expect(p.dashboardPath).toBeUndefined();
	});
});

describe('backgroundPlace', () => {
	const uses: BackgroundUse[] = [
		{ kind: 'dashboard', id: 'd1', name: 'Home', ...home },
		{ kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', slideshow: true, ...home },
		{ kind: 'folder', id: 'f1', name: 'Services', tabId: 't1', tab: 'Media', folderIds: ['f1'], folders: ['Services'], off: true, ...home }
	];
	it('by name, with what it is; every kind has Edit… for its background (Task 48)', () => {
		const ps = uses.map(backgroundPlace);
		expect(ps.map((p) => [p.name, p.path])).toEqual([
			['Home', 'Dashboard'],
			['Home › Media', 'Tab, one of its slideshow pictures'],
			['Home › Media › Services (off)', 'Folder']
		]);
		expect(ps.map((p) => p.background)).toEqual([
			{ kind: 'dashboard', id: 'd1', name: 'Home', dashboardId: 'd1', dashboardName: 'Home' },
			{ kind: 'tab', id: 't1', name: 'Home › Media', dashboardId: 'd1', dashboardName: 'Home' },
			{ kind: 'folder', id: 'f1', name: 'Home › Media › Services (off)', dashboardId: 'd1', dashboardName: 'Home' }
		]);
		expect(ps[0].dashboardPath).toBe('/home');
		expect(ps[2].locate).toMatchObject({ kind: 'folder', id: 'f1', folderIds: ['f1'] });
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

	it('the source tag only where it adds to the category (never the same words twice)', () => {
		expect(shownSourceTag({ id: 'abc', categoryId: 'uploads' }, 'Uploads')).toBeNull();
		expect(shownSourceTag({ id: 'found-1', categoryId: 'found' }, 'Discovered')).toBeNull();
		expect(shownSourceTag({ id: 'abc', categoryId: 'mine' }, 'Mine')).toBe('Uploaded');
		expect(shownSourceTag({ id: 'found-1', categoryId: 'mine' }, 'Mine')).toBe('Discovered');
		expect(shownSourceTag({ id: 'addr-1', categoryId: 'found' }, 'Discovered')).toBe('From an address');
		// A category of your own named like the tag: said once.
		expect(shownSourceTag({ id: 'abc', categoryId: 'my-up' }, 'Uploaded')).toBeNull();
	});
});

describe('search by place', () => {
	const icon = (id: string, name: string) => ({ id, name, icon: '', categoryId: 'mine', imageUrl: `/icons/${id}.png`, isPreset: false, createdAt: '' });
	it('an icon is found by the name or path of a place that uses it', () => {
		const uses: Record<string, IconUse[]> = {
			a: [{ kind: 'tile', name: 'Plex', ...home, tab: 'Main', folders: ['Media'] }],
			b: []
		};
		const icons = [icon('a', 'Alpha'), icon('b', 'Bravo')];
		const ids = (q: string) => filterIcons(icons, q, '', (id) => uses[id] ?? null).map((i) => i.id);
		expect(ids('media')).toEqual(['a']);
		expect(ids('plex')).toEqual(['a']);
		expect(ids('bravo')).toEqual(['b']);
		expect(filterIcons(icons, 'media', '').map((i) => i.id)).toEqual([]);
	});

	it('a background is found by a place that uses it', () => {
		const p = { name: 'Rack', category: 'servers', source: 'uploaded' as const };
		const uses: BackgroundUse[] = [{ kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', ...home }];
		expect(matchesBackground(p, '', 'media', (id) => id, uses)).toBe(true);
		expect(matchesBackground(p, '', 'media', (id) => id, [])).toBe(false);
		expect(matchesBackground(p, '', 'media', (id) => id, null)).toBe(false);
	});
});

describe('parseUsageResponse with the place ids', () => {
	it('keeps the ids; a wrong type is an unreadable answer, never "unused"', () => {
		const ok = parseUsageResponse({ fetchedAt: 'now', icons: { a: [{ kind: 'tile', id: 't1', name: 'P', ...home, tabId: 'x', folderIds: ['f'], folders: ['F'] }] } });
		expect(ok.icons.a[0].folderIds).toEqual(['f']);
		expect(() => parseUsageResponse({ fetchedAt: 'now', icons: { a: [{ kind: 'tile', id: 7, name: 'P', ...home }] } })).toThrow();
		expect(() => parseUsageResponse({ fetchedAt: 'now', icons: { a: [{ kind: 'tile', name: 'P', ...home, folderIds: 'f' }] } })).toThrow();
	});
});
