import { describe, it, expect } from 'vitest';
import {
	usageSummary,
	usageShort,
	usageTitle,
	shownIconName,
	sortIcons,
	usePlace,
	filterIcons,
	categoryCounts,
	userCategories,
	nameFromFile,
	nameProblem,
	newCategoryId,
	parseUsageResponse,
	uploadTypeProblem,
	isUploadedIcon,
	iconUrlSummary,
	iconSourceTag,
	type IconUse
} from './iconManage';
import type { Icon, IconCategory } from '$lib/utils/api';

const use = (kind: IconUse['kind'], name: string, dashboard: string, extra: Partial<IconUse> = {}): IconUse => ({
	kind,
	name,
	dashboard,
	dashboardId: dashboard.toLowerCase(),
	...extra
});

const icon = (id: string, name: string, extra: Partial<Icon> = {}): Icon => ({
	id,
	name,
	icon: '',
	categoryId: 'mine',
	imageUrl: `/icons/${id}.png`,
	isPreset: false,
	createdAt: '',
	...extra
});

describe('usageSummary', () => {
	it('says Not used for none', () => expect(usageSummary([])).toBe('Not used'));
	it('counts tiles and names the dashboards once, in order', () => {
		expect(usageSummary([use('tile', 'a', 'Home'), use('tile', 'b', 'Media'), use('tile', 'c', 'Home')])).toBe(
			'Used by 3 tiles on Home, Media'
		);
	});
	it('one of a kind is singular; several kinds are joined', () => {
		expect(usageSummary([use('tile', 'a', 'Home')])).toBe('Used by 1 tile on Home');
		expect(
			usageSummary([use('tile', 'a', 'Home'), use('folder', 'f', 'Home'), use('tab', 't', 'Home'), use('tile', 'b', 'Home')])
		).toBe('Used by 2 tiles, 1 folder and 1 tab on Home');
	});
});

describe('Discovery places that show an icon (Task 80 C6)', () => {
	it('detector categories and detectors are counted and named, never as a dashboard', () => {
		const uses = [use('detector-category', 'Lab', ''), use('detector-category', 'Rack', ''), use('detector', 'Lab app', ''), use('tile', 'a', 'Home')];
		expect(usageSummary(uses)).toBe('Used by 1 tile, 2 detector categories and 1 detector on Home');
		expect(usageSummary([use('detector-category', 'Lab', '')])).toBe('Used by 1 detector category');
		expect(usePlace(use('detector-category', 'Lab', ''))).toBe('Detector category "Lab" in Settings › Discovery › Detectors');
		expect(usePlace(use('detector', 'Lab app', ''))).toBe('Detector "Lab app" in Settings › Discovery › Detectors');
		expect(usePlace(use('fingerprint', 'Lab print', ''))).toBe('Icon fingerprint "Lab print" in Settings › Discovery › Fingerprints');
		expect(usageSummary([use('fingerprint', 'a', ''), use('fingerprint', 'b', '')])).toBe('Used by 2 icon fingerprints');
	});
	it('the server’s answer with them is read, not refused', () => {
		const raw = { fetchedAt: 'x', icons: { a: [{ kind: 'detector-category', id: 'lab', name: 'Lab', dashboard: '', dashboardId: '' }] } };
		expect(parseUsageResponse(raw).icons.a[0].kind).toBe('detector-category');
	});
});

describe('icon and background categories that show an icon (Task 82)', () => {
	it('are counted and named with their kind, never as a dashboard', () => {
		const uses = [use('icon-category', 'Pets', ''), use('background-category', 'Holidays', ''), use('background-category', 'Trips', ''), use('tile', 'a', 'Home')];
		expect(usageSummary(uses)).toBe('Used by 1 tile, 1 icon category and 2 background categories on Home');
		expect(usePlace(use('icon-category', 'Pets', ''))).toBe('Icon category "Pets" in Settings › Icons');
		expect(usePlace(use('background-category', 'Holidays', ''))).toBe('Background category "Holidays" in Settings › Backgrounds');
	});
	it('the server’s answer with them is read, not refused', () => {
		const raw = { fetchedAt: 'x', icons: { a: [{ kind: 'background-category', id: 'b1', name: 'Holidays', dashboard: '', dashboardId: '' }] } };
		expect(parseUsageResponse(raw).icons.a[0].kind).toBe('background-category');
	});
});

describe('usageShort', () => {
	it('names up to two dashboards in full', () => {
		expect(usageShort([use('tile', 'a', 'Home'), use('tile', 'b', 'Media')])).toBe('Used by 2 tiles on Home, Media');
		expect(usageShort([])).toBe('Not used');
	});
	it('with more, names the first and says how many more', () => {
		const u = [use('tile', 'a', 'Weavers'), use('tile', 'b', 'Media'), use('folder', 'f', 'Lab'), use('tile', 'c', 'Weavers')];
		expect(usageShort(u)).toBe('Used by 3 tiles and 1 folder on Weavers and 2 more');
		expect(usageTitle(u).split('\n')).toHaveLength(4);
	});
	it('a dashboard name with " on " in it is kept whole', () => {
		const u = [use('tile', 'a', 'Lights on Fire'), use('tile', 'b', 'Media'), use('tile', 'c', 'Lab')];
		expect(usageShort(u)).toBe('Used by 3 tiles on Lights on Fire and 2 more');
		expect(usageShort([use('tile', 'a', 'Home'), use('tile', 'b', 'Lights on Fire'), use('folder', 'c', 'Lab')])).toBe(
			'Used by 2 tiles and 1 folder on Home and 2 more'
		);
	});
});

describe('shownIconName', () => {
	it('shortens a hash name and leaves any other name alone', () => {
		expect(shownIconName('1ffe1c4db4cd19f95e650765d9b361fd')).toBe('1ffe1c4d…');
		expect(shownIconName('Plex')).toBe('Plex');
		expect(shownIconName('cafe')).toBe('cafe');
		expect(shownIconName('Pitacs Twin & Earth Cable (6242Y) Grey 2.5mm2 Drum |')).toBe('Pitacs Twin & Earth Cable (6242Y) Grey 2.5mm2 Drum |');
	});
});

describe('sortIcons', () => {
	const list = [{ id: 'a' }, { id: 'b' }, { id: 'c' }, { id: 'd' }];
	const uses: Record<string, IconUse[] | null> = {
		a: [],
		b: [use('tile', 'x', 'Home'), use('tile', 'y', 'Home')],
		c: null,
		d: [use('tile', 'z', 'Home')]
	};
	const of = (id: string) => uses[id];
	const ids = (l: { id: string }[]) => l.map((i) => i.id);
	it('Name keeps the order', () => expect(ids(sortIcons(list, 'name', of))).toEqual(['a', 'b', 'c', 'd']));
	it('Most used: most places first; unknown last', () => expect(ids(sortIcons(list, 'most-used', of))).toEqual(['b', 'd', 'a', 'c']));
	it('Not used first: unused, then used; unknown last', () => expect(ids(sortIcons(list, 'unused-first', of))).toEqual(['a', 'b', 'd', 'c']));
});

describe('usePlace', () => {
	it('names the kind, the item and where it is', () => {
		expect(usePlace(use('tile', 'Plex', 'Home', { tab: 'Main' }))).toBe('Tile "Plex" on Home › Main');
		expect(usePlace(use('tile', 'Plex', 'Home', { tab: 'Main', folder: 'Media' }))).toBe('Tile "Plex" on Home › Main, in folder "Media"');
		expect(usePlace(use('tab', 'Main', 'Home', { tab: 'Main' }))).toBe('Tab "Main" on Home');
		expect(usePlace(use('dashboard', 'Home', 'Home'))).toBe('Dashboard "Home"');
		expect(usePlace(use('folder', '', 'Home'))).toBe('Folder (unnamed) on Home');
	});
});

describe('filterIcons', () => {
	const icons = [
		icon('b', 'Bravo'),
		icon('a', 'alpha'),
		icon('c', 'Charlie', { categoryId: 'other' }),
		icon('p', 'Preset', { isPreset: true }),
		icon('i', 'Iconify only', { imageUrl: undefined })
	];
	it('keeps only uploads (the picker rule), sorted by name', () => {
		expect(filterIcons(icons, '', '').map((i) => i.id)).toEqual(['a', 'b', 'c']);
		expect(isUploadedIcon(icons[3])).toBe(false);
		expect(isUploadedIcon(icons[4])).toBe(false);
	});
	it('icons with the same name list in one fixed order (by id), whatever order they came in', () => {
		const same = [icon('z2', 'Same'), icon('z1', 'same'), icon('z3', 'Same')];
		expect(filterIcons(same, '', '').map((i) => i.id)).toEqual(['z1', 'z2', 'z3']);
		expect(filterIcons([...same].reverse(), '', '').map((i) => i.id)).toEqual(['z1', 'z2', 'z3']);
	});
	it('searches names case-insensitively and filters by category', () => {
		expect(filterIcons(icons, ' ALP ', '').map((i) => i.id)).toEqual(['a']);
		expect(filterIcons(icons, '', 'other').map((i) => i.id)).toEqual(['c']);
		expect(filterIcons(icons, 'zzz', '')).toEqual([]);
	});
});

describe('categories', () => {
	it('counts icons per category', () => {
		const m = categoryCounts([icon('a', 'a'), icon('b', 'b'), icon('c', 'c', { categoryId: 'x', isPreset: true })]);
		expect(m.get('mine')).toBe(2);
		expect(m.get('x')).toBe(1);
		expect(m.get('none')).toBeUndefined();
	});
	it('lists only the user’s own, in order', () => {
		const cats: IconCategory[] = [
			{ id: 'p', name: 'P', icon: '', order: 0, isPreset: true, createdAt: '' },
			{ id: 'b', name: 'B', icon: '', order: 5, isPreset: false, createdAt: '' },
			{ id: 'a', name: 'A', icon: '', order: 2, isPreset: false, createdAt: '' }
		];
		expect(userCategories(cats).map((c) => c.id)).toEqual(['a', 'b']);
	});
});

describe('names', () => {
	it('derives a name from the file', () => {
		expect(nameFromFile('my-server.png')).toBe('my-server');
		expect(nameFromFile('C:\\x\\plex.svg')).toBe('plex');
		expect(nameFromFile('.png')).toBe('Uploaded icon');
		expect(nameFromFile('x'.repeat(150) + '.png')).toHaveLength(100);
	});
	it('falls back to the tile\'s name when the file gives none (the server\'s rule), never prettified', () => {
		expect(nameFromFile('grafana-logo.png', 'My tile')).toBe('grafana-logo');
		expect(nameFromFile('.png', 'My tile')).toBe('My tile');
		expect(nameFromFile('.png', '  ')).toBe('Uploaded icon');
	});
	it('checks names like the server', () => {
		expect(nameProblem('  ', 'icon')).toMatch(/can't be empty/);
		expect(nameProblem('x'.repeat(101), 'category')).toMatch(/too long/);
		expect(nameProblem('<b>ok</b>', 'icon')).toBeNull();
	});
	it('makes a category id from the name plus a suffix', () => {
		expect(newCategoryId('My Things!', () => 0)).toBe('my-things-000000');
		expect(newCategoryId('***', () => 0.5)).toMatch(/^category-[0-9a-z]{6}$/);
	});
});

describe('parseUsageResponse', () => {
	it('accepts a well-formed answer', () => {
		const r = parseUsageResponse({ fetchedAt: 'now', icons: { a: [use('tile', 'x', 'Home')], b: [] } });
		expect(r.icons.b).toEqual([]);
		expect(r.icons.a[0].name).toBe('x');
	});
	it.each([null, {}, { fetchedAt: 'x', icons: [] }, { fetchedAt: 'x', icons: { a: [{ kind: 'nope' }] } }, { fetchedAt: 'x', icons: { a: 'no' } }])(
		'refuses %j (never "unused")',
		(raw) => expect(() => parseUsageResponse(raw)).toThrow(/unreadable/)
	);
	it('reads the packaged icons\' usage when present, and leaves it unknown when absent', () => {
		const r = parseUsageResponse({
			fetchedAt: 'now',
			icons: {},
			packaged: { images: { '/api/icons/dashboard/plex.svg': [use('tile', 'Plex', 'Home')] }, names: {} }
		});
		expect(r.packaged?.images['/api/icons/dashboard/plex.svg']).toHaveLength(1);
		expect(r.packaged?.names).toEqual({});
		expect(parseUsageResponse({ fetchedAt: 'now', icons: {} }).packaged).toBeUndefined();
	});
	it.each([{ images: [] }, { images: {}, names: { a: 'x' } }, { names: {} }, 'x'])('refuses a broken packaged part %j', (packaged) =>
		expect(() => parseUsageResponse({ fetchedAt: 'now', icons: {}, packaged })).toThrow(/unreadable/)
	);
});

describe('uploads', () => {
	it('refuses non-images before sending', () => {
		expect(uploadTypeProblem({ type: 'text/plain', name: 'a.txt' })).toMatch(/PNG, JPG, GIF, WebP or SVG/);
		expect(uploadTypeProblem({ type: 'image/svg+xml', name: 'a.svg' })).toBeNull();
	});
});

describe('iconUrlSummary (the tile editor names its image icon)', () => {
	const lib = (state: 'idle' | 'loading' | 'ok' | 'failed', icons: { name: string; imageUrl?: string; isPreset: boolean }[] = []) => ({ state, icons });
	const icons = [
		{ name: 'Plex', imageUrl: '/icons/abc.png', isPreset: false },
		{ name: 'Grafana', imageUrl: '/api/icons/dashboard/grafana.svg', isPreset: true },
	];

	it('names an upload from the library', () => {
		expect(iconUrlSummary('/icons/abc.png', lib('ok', icons))).toBe('Uploaded icon: Plex');
	});
	it('names a found icon and one added from an address by their source', () => {
		const more = [...icons, { name: 'Router', imageUrl: '/icons/found-1.png', isPreset: false }, { name: 'Logo', imageUrl: '/icons/addr-1.png', isPreset: false }];
		expect(iconUrlSummary('/icons/found-1.png', lib('ok', more))).toBe('Discovered: Router');
		expect(iconUrlSummary('/icons/addr-1.png', lib('ok', more))).toBe('From an address: Logo');
	});
	it('iconSourceTag: Uploaded, Discovered, From an address', () => {
		expect(iconSourceTag({ id: 'abc' })).toBe('Uploaded');
		expect(iconSourceTag({ id: 'found-1' })).toBe('Discovered');
		expect(iconSourceTag({ id: 'addr-1' })).toBe('From an address');
	});
	it('says when an upload is not in the library, or the library could not load (never a guess)', () => {
		expect(iconUrlSummary('/icons/zzz.png', lib('ok', icons))).toBe('Uploaded icon (not in Settings › Icons)');
		expect(iconUrlSummary('/icons/zzz.png', lib('failed'))).toBe("Uploaded icon (its name couldn't be loaded)");
		expect(iconUrlSummary('/icons/zzz.png', lib('loading'))).toBe('Uploaded icon');
	});
	it('never says "Custom uploaded icon"', () => {
		for (const u of ['/icons/abc.png', '/icons/x.png', 'https://example.com/a.png', '/backgrounds/b.jpg']) {
			expect(iconUrlSummary(u, lib('ok', icons))).not.toMatch(/custom/i);
		}
	});
	it('says what any other address is', () => {
		expect(iconUrlSummary('/api/icons/dashboard/grafana.svg', lib('ok', icons))).toBe('Dashboard icon: Grafana');
		expect(iconUrlSummary('/api/icons/dashboard/sonarr.svg', lib('ok', icons))).toBe('Dashboard icon: sonarr');
		expect(iconUrlSummary('/presets/nas.png', lib('ok'))).toBe('Built-in picture: nas.png');
		expect(iconUrlSummary('/backgrounds/b.jpg', lib('ok'))).toBe('Uploaded background picture');
		expect(iconUrlSummary('data:image/png;base64,AAAA', lib('ok'))).toBe('Image embedded in the tile');
		expect(iconUrlSummary('https://cdn.example.com/x/logo.png', lib('ok'))).toBe('Web image from cdn.example.com');
		expect(iconUrlSummary('ftp://odd', lib('ok'))).toBe('Image: ftp://odd');
	});
});
