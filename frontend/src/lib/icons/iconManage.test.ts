import { describe, it, expect } from 'vitest';
import {
	usageSummary,
	usageShort,
	usageTitle,
	shownIconName,
	usePlace,
	nameFromFile,
	nameProblem,
	uploadTypeProblem,
	iconUrlSummary,
	type IconUse
} from './iconManage';

const use = (kind: IconUse['kind'], name: string, dashboard: string, extra: Partial<IconUse> = {}): IconUse => ({
	kind,
	name,
	dashboard,
	dashboardId: dashboard.toLowerCase(),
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
	});
});

describe('icon and background categories that show an icon (Task 82)', () => {
	it('are counted and named with their kind, never as a dashboard', () => {
		const uses = [use('icon-category', 'Pets', ''), use('background-category', 'Holidays', ''), use('background-category', 'Trips', ''), use('tile', 'a', 'Home')];
		expect(usageSummary(uses)).toBe('Used by 1 tile, 1 icon category and 2 background categories on Home');
		expect(usePlace(use('icon-category', 'Pets', ''))).toBe('Icon category "Pets" in Settings › Icons');
		expect(usePlace(use('background-category', 'Holidays', ''))).toBe('Background category "Holidays" in Settings › Backgrounds');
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

describe('usePlace', () => {
	it('names the kind, the item and where it is', () => {
		expect(usePlace(use('tile', 'Plex', 'Home', { tab: 'Main' }))).toBe('Tile "Plex" on Home › Main');
		expect(usePlace(use('tile', 'Plex', 'Home', { tab: 'Main', folders: ['Outer', 'Media'] }))).toBe('Tile "Plex" on Home › Main, in folder "Media"');
		expect(usePlace(use('tab', 'Main', 'Home', { tab: 'Main' }))).toBe('Tab "Main" on Home');
		expect(usePlace(use('dashboard', 'Home', 'Home'))).toBe('Dashboard "Home"');
		expect(usePlace(use('folder', '', 'Home'))).toBe('Folder (unnamed) on Home');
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
});

describe('uploads', () => {
	it('refuses non-images before sending', () => {
		expect(uploadTypeProblem({ type: 'text/plain', name: 'a.txt' })).toMatch(/PNG, JPG, GIF, WebP or SVG/);
		expect(uploadTypeProblem({ type: 'image/svg+xml', name: 'a.svg' })).toBeNull();
	});
});

describe('iconUrlSummary (the editor names an image icon it holds by address: Discovery until 3.7)', () => {
	it('names one of yours by its name when it is known, never a guess when not', () => {
		expect(iconUrlSummary('/icons/abc.png', 'Plex')).toBe('Your icon: Plex');
		expect(iconUrlSummary('/pictures/abc.png', 'Plex')).toBe('Your icon: Plex');
		expect(iconUrlSummary('/icons/zzz.png')).toBe('One of your icons');
	});
	it('never says "Custom uploaded icon"', () => {
		for (const u of ['/icons/abc.png', '/icons/x.png', 'https://example.com/a.png', '/backgrounds/b.jpg']) {
			expect(iconUrlSummary(u, 'Plex')).not.toMatch(/custom/i);
			expect(iconUrlSummary(u)).not.toMatch(/custom/i);
		}
	});
	it('says what any other address is', () => {
		expect(iconUrlSummary('/api/icons/dashboard/grafana.svg', 'Grafana')).toBe('Dashboard icon: Grafana');
		expect(iconUrlSummary('/api/icons/dashboard/sonarr.svg')).toBe('Dashboard icon: sonarr');
		expect(iconUrlSummary('/presets/nas.png')).toBe('Built-in background: nas.png');
		expect(iconUrlSummary('/backgrounds/b.jpg')).toBe('Uploaded background');
		expect(iconUrlSummary('data:image/png;base64,AAAA')).toBe('Image embedded in the tile');
		expect(iconUrlSummary('https://cdn.example.com/x/logo.png')).toBe('A picture on another site (cdn.example.com), not shown');
		expect(iconUrlSummary('ftp://odd')).toBe('Image: ftp://odd');
	});
});

// R3.4 review B5: one form says where a picture lands, "<category> in Settings › Icons" (or › Backgrounds).
describe('where a picture lands', () => {
	it('is said one way, by one helper', async () => {
		const { picturePlace, uploadsHint, DISCOVERED_PLACE } = await import('./iconManage');
		expect(picturePlace('Icons', 'Uploads')).toBe('Uploads in Settings › Icons');
		expect(picturePlace('Backgrounds', 'Walls')).toBe('Walls in Settings › Backgrounds');
		expect(DISCOVERED_PLACE).toBe('Discovered in Settings › Icons');
		expect(uploadsHint('Icons')).toBe('Uploads go into Uploads in Settings › Icons. To move one, open Settings › Icons and use its Edit…');
	});
});
