import { describe, it, expect } from 'vitest';
import {
	afterDeleteText,
	fileText,
	locateTarget,
	matchesBackground,
	backgroundCategoryCounts,
	pictureFactsText,
	BACKGROUND_FIRST_CATEGORY_IDS,
	parseBackgroundUsage,
	placeLabel,
	sortBackgrounds,
	searchBackgrounds,
	isOutsideBackground,
	notCopiedText,
	notTriedWords,
	usageShort,
	backgroundTypeProblem,
	type BackgroundUse
} from './backgroundManage';

const base = { dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };
const dash: BackgroundUse = { kind: 'dashboard', id: 'd1', name: 'Home', ...base };
const tab: BackgroundUse = { kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', ...base };
const folder: BackgroundUse = {
	kind: 'folder', id: 'f2', name: 'Services', tabId: 't1', tab: 'Media', folderIds: ['f1', 'f2'], folders: ['Outer', 'Services'], ...base
};

describe('backgroundManage', () => {
	it('names each place by its path', () => {
		expect(placeLabel(dash)).toBe('Home');
		expect(placeLabel(tab)).toBe('Home › Media');
		expect(placeLabel(folder)).toBe('Home › Media › Outer › Services');
		expect(placeLabel({ ...folder, folders: ['Services'], folderIds: ['f2'] })).toBe('Home › Media › Services');
		expect(placeLabel({ ...tab, off: true })).toBe('Home › Media (off)');
		expect(placeLabel({ ...tab, tab: '' })).toBe('Home › (no name)');
	});

	it('says how many places, and the first by name', () => {
		expect(usageShort([])).toBe('Not used');
		expect(usageShort([tab])).toBe('Used by 1 tab: Home › Media');
		expect(usageShort([dash, { ...dash, id: 'd2', dashboard: 'Lab' }, folder])).toBe(
			'Used by 2 dashboards and 1 folder: Home and 2 more'
		);
	});

	it('Locate: a tab switches to it, a folder opens its chain, a dashboard has no target', () => {
		expect(locateTarget(dash)).toBeNull();
		expect(locateTarget(tab)).toEqual({
			kind: 'tab', id: 't1', tabId: 't1', folderIds: [], dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home'
		});
		expect(locateTarget(folder)).toEqual({
			kind: 'folder', id: 'f2', tabId: 't1', folderIds: ['f1', 'f2'], dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home'
		});
	});

	it('says what each kind of place shows after a delete, and the edit-mode note', () => {
		const t = afterDeleteText([dash, tab, folder]);
		expect(t).toContain('A dashboard shows a plain dark background instead.');
		expect(t).toContain('A tab shows a plain colour instead');
		expect(t).toContain('A folder shows what is behind it.');
		expect(t).toContain(`"Background image couldn't be loaded"`);
		expect(t).not.toContain('slideshow');
		expect(afterDeleteText([{ ...tab, slideshow: true }])).toContain('A slideshow skips it');
		expect(afterDeleteText([{ ...folder, off: true }])).toMatch(/^A switched-off background/);
	});

	it('file sizes in words, and what is unknown says so', () => {
		expect(fileText({ bytes: 1_572_864, width: 1920, height: 1080 })).toBe('1.5 MB, 1920×1080');
		expect(fileText({ bytes: 2048, width: 64, height: 40 })).toBe('2 KB, 64×40');
		expect(fileText({ bytes: 0, missing: true })).toBe('File missing');
		expect(fileText({ bytes: 500, unreadable: true })).toBe('500 bytes, background size unknown');
		expect(fileText(undefined)).toBe('Size unknown');
	});

	it('sorts, with unknowns last', () => {
		const ps = [{ url: 'b', name: 'Bravo' }, { url: 'a', name: 'alpha' }, { url: 'c', name: 'Charlie' }];
		const uses: Record<string, BackgroundUse[] | null> = { a: [], b: [tab, dash], c: null };
		const usesOf = (u: string) => uses[u];
		expect(sortBackgrounds(ps, 'name', usesOf).map((p) => p.name)).toEqual(['alpha', 'Bravo', 'Charlie']);
		expect(sortBackgrounds(ps, 'most-used', usesOf).map((p) => p.url)).toEqual(['b', 'a', 'c']);
		expect(sortBackgrounds(ps, 'unused-first', usesOf).map((p) => p.url)).toEqual(['a', 'b', 'c']);
		const bytes: Record<string, number | null> = { a: 10, b: null, c: 99 };
		expect(sortBackgrounds(ps, 'largest', usesOf, (u) => bytes[u]).map((p) => p.url)).toEqual(['c', 'a', 'b']);
	});

	it('category counts across both lists (a background in two categories counts in both) and the preview facts', () => {
		const m = backgroundCategoryCounts([
			{ category: 'servers' },
			{ category: 'uploaded' },
			{ category: 'network', categories: ['network', 'tech'] },
			{ category: 'network', categories: ['network', 'network'] }
		]);
		expect(Object.fromEntries(m)).toEqual({ servers: 1, uploaded: 1, network: 2, tech: 1 });
		expect(BACKGROUND_FIRST_CATEGORY_IDS).toEqual(['uploaded', 'found']);
		expect(pictureFactsText({ width: 1920, height: 1080 }, 2_097_152)).toBe('1920×1080 · 2.0 MB');
		expect(pictureFactsText(null, 'loading')).toBe('background size unknown · file size: checking…');
		expect(pictureFactsText({ width: 0, height: 0 }, 'unknown')).toBe('background size unknown · file size unknown');
	});

	it('Category list and search', () => {
		const cat = (id: string) => ({ servers: 'Servers', uploaded: 'Uploaded' })[id] ?? id;
		const up = { name: 'Rack', category: 'servers', source: 'uploaded' as const };
		const pre = { name: 'Grid', category: 'network', source: 'preset' as const };
		expect(matchesBackground(pre, 'uploaded', '', cat)).toBe(false);
		expect(matchesBackground(up, '', '', cat)).toBe(true);
		expect(matchesBackground(up, 'servers', '', cat)).toBe(true);
		expect(matchesBackground(pre, 'servers', '', cat)).toBe(false);
		expect(matchesBackground(up, '', 'SERV', cat)).toBe(true);
		expect(matchesBackground(up, '', 'grid', cat)).toBe(false);
	});

	it('refuses an unreadable usage answer (never "not used")', () => {
		expect(() => parseBackgroundUsage(null)).toThrow('unreadable');
		expect(() => parseBackgroundUsage({ fetchedAt: 'x', uses: { a: [{ kind: 'tile' }] }, files: {} })).toThrow();
		expect(() => parseBackgroundUsage({ fetchedAt: 'x', uses: {}, files: { a: {} } })).toThrow();
		const ok = parseBackgroundUsage({ fetchedAt: 'x', uses: { '/a': [tab] }, files: { '/a': { bytes: 3 } }, filesError: 'nope' });
		expect(ok.uses['/a']).toHaveLength(1);
		expect(ok.filesError).toBe('nope');
	});

	it('upload types', () => {
		expect(backgroundTypeProblem({ type: 'image/png', name: 'a.png' })).toBeNull();
		expect(backgroundTypeProblem({ type: 'image/svg+xml', name: 'a.svg' })).toMatch(/JPEG, PNG, GIF or WebP/);
	});
});

describe('searchBackgrounds: one search for Settings › Backgrounds and the background picker', () => {
	const mine = [
		{ url: '/backgrounds/b.jpg', name: 'Beach', category: 'uploaded' },
		{ url: '/backgrounds/a.jpg', name: 'Alps', category: 'nature' }
	];
	const presets = [
		{ url: '/presets/sea.jpg', name: 'Sea', category: 'nature', categories: ['nature', 'water'] },
		{ url: '/presets/city.jpg', name: 'City', category: 'urban' }
	];
	const names: Record<string, string> = { uploaded: 'Uploads', nature: 'Nature', water: 'Water', urban: 'Urban' };
	const q = {
		mine,
		presets,
		query: '',
		category: '',
		sort: 'name' as const,
		categoryName: (id: string) => names[id] ?? id,
		usesOf: () => null
	};

	it('gives both sections in the Sort by order, matched by name or category', () => {
		expect(searchBackgrounds(q).yours.map((p) => p.name)).toEqual(['Alps', 'Beach']);
		expect(searchBackgrounds({ ...q, query: 'nature' }).yours.map((p) => p.name)).toEqual(['Alps']);
		expect(searchBackgrounds({ ...q, query: 'water' }).builtIn.map((p) => p.name)).toEqual(['Sea']);
		expect(searchBackgrounds({ ...q, category: 'water' }).builtIn.map((p) => p.name)).toEqual(['Sea']);
	});

	it('is a pure function of its inputs: the same query gives the same backgrounds in the same order', () => {
		expect(searchBackgrounds({ ...q, query: 'a' })).toEqual(searchBackgrounds({ ...q, query: 'a' }));
	});

	it('marks a background still at another site as not copied into HOPS yet, with why', () => {
		expect(notCopiedText('no answer within 5 seconds')).toBe('Not copied into HOPS yet: no answer within 5 seconds.');
		expect(notCopiedText('it is a web page, not a picture.')).toBe('Not copied into HOPS yet: it is a web page, not a picture.');
		expect(notCopiedText(undefined)).toBe('Not copied into HOPS yet.');
		expect(isOutsideBackground('https://example.invalid/a.jpg')).toBe(true);
		expect(isOutsideBackground('http://example.invalid/a.jpg')).toBe(true);
		expect(isOutsideBackground('/backgrounds/a.jpg')).toBe(false);
		expect(isOutsideBackground('/presets/a.jpg')).toBe(false);
	});
});

// Follow-up (N1): the limit is said truly (one per browser, shared), with what to do once, naming the
// button on that screen.
describe('notTriedWords', () => {
	it('names the kind, the shared limit and the button', () => {
		expect(notTriedWords(1, 'background', 'Retry')).toBe(
			"This browser has reached HOPS's limit of fetches from other sites a minute (Retry, From address and address lookups count together), so 1 background was not tried yet. Wait a minute, then click Retry."
		);
		expect(notTriedWords(3, 'icon', 'Retry all')).toContain('so 3 icons were not tried yet. Wait a minute, then click Retry all.');
		expect(notTriedWords(3, 'icon', 'Retry all').match(/Wait a minute/g)).toHaveLength(1);
	});
});
