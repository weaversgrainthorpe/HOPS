import { describe, it, expect } from 'vitest';
import {
	usedByLine,
	shownIconName,
	usePlace,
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

describe('usedByLine: how many of each kind use it', () => {
	it('says not used for none', () => expect(usedByLine([])).toBe('not used'));
	it('counts tiles, whichever dashboards they are on', () => {
		expect(usedByLine([use('tile', 'a', 'Home'), use('tile', 'b', 'Media'), use('tile', 'c', 'Home')])).toBe('used by 3 tiles');
	});
	it('one of a kind is singular; several kinds are joined', () => {
		expect(usedByLine([use('tile', 'a', 'Home')])).toBe('used by 1 tile');
		expect(
			usedByLine([use('tile', 'a', 'Home'), use('folder', 'f', 'Home'), use('tab', 't', 'Home'), use('tile', 'b', 'Home')])
		).toBe('used by 2 tiles, 1 folder and 1 tab');
	});
});

describe('Discovery places that show an icon (Task 80 C6)', () => {
	it('detector categories and detectors are counted and named', () => {
		const uses = [use('detector-category', 'Lab', ''), use('detector-category', 'Rack', ''), use('detector', 'Lab app', ''), use('tile', 'a', 'Home')];
		expect(usedByLine(uses)).toBe('used by 1 tile, 2 detector categories and 1 detector');
		expect(usedByLine([use('detector-category', 'Lab', '')])).toBe('used by 1 detector category');
		expect(usePlace(use('detector-category', 'Lab', ''))).toBe('Detector category "Lab" in Settings › Discovery › Detectors');
		expect(usePlace(use('detector', 'Lab app', ''))).toBe('Detector "Lab app" in Settings › Discovery › Detectors');
		// A scan's results are on Settings › Discovery itself (Task 8.35), as the usage list says (lib/usage/places.ts).
		expect(usePlace(use('scan-result', 'Router', ''))).toBe('Scan result "Router" in Settings › Discovery');
	});
});

describe('icon and background categories that show an icon (Task 82)', () => {
	it('are counted and named with their kind', () => {
		const uses = [use('icon-category', 'Pets', ''), use('background-category', 'Holidays', ''), use('background-category', 'Trips', ''), use('tile', 'a', 'Home')];
		expect(usedByLine(uses)).toBe('used by 1 tile, 1 icon category and 2 background categories');
		expect(usePlace(use('icon-category', 'Pets', ''))).toBe('Icon category "Pets" in Settings › Icons');
		expect(usePlace(use('background-category', 'Holidays', ''))).toBe('Background category "Holidays" in Settings › Backgrounds');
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
		expect(usePlace(use('tile', 'Plex', 'Home', { tab: 'Main' }))).toBe('Tile "Plex" on "Home › Main"');
		expect(usePlace(use('tile', 'Plex', 'Home', { tab: 'Main', folders: ['Outer', 'Media'] }))).toBe('Tile "Plex" on "Home › Main", in folder "Media"');
		expect(usePlace(use('tab', 'Main', 'Home', { tab: 'Main' }))).toBe('Tab "Main" on "Home"');
		expect(usePlace(use('dashboard', 'Home', 'Home'))).toBe('Dashboard "Home"');
		expect(usePlace(use('folder', '', 'Home'))).toBe('Folder "Untitled" on "Home"');
	});
});

describe('names', () => {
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

describe('iconUrlSummary (an image icon shown by its address is named from it)', () => {
	it('names one of yours by its name when it is known, never a guess when not', () => {
		expect(iconUrlSummary('/pictures/abc.png', 'Plex')).toBe('Your icon: Plex');
		expect(iconUrlSummary('/pictures/zzz.png')).toBe('One of your icons');
	});
	it('never says "Custom uploaded icon"', () => {
		for (const u of ['/pictures/abc.png', '/pictures/x.png', 'https://example.com/a.png', '/pictures/b.jpg']) {
			expect(iconUrlSummary(u, 'Plex')).not.toMatch(/custom/i);
			expect(iconUrlSummary(u)).not.toMatch(/custom/i);
		}
	});
	it('says what any other address is', () => {
		expect(iconUrlSummary('/api/icons/dashboard/grafana.svg', 'Grafana')).toBe('Dashboard icon: Grafana');
		expect(iconUrlSummary('/api/icons/dashboard/sonarr.svg')).toBe('Dashboard icon: sonarr');
		expect(iconUrlSummary('/presets/nas.png')).toBe('Built-in background: nas.png');
		// HOPS's old icons and backgrounds folders (Task 3.12 b9): nothing names them since 3.11, so neither is said
		// to be a picture of yours.
		expect(iconUrlSummary('/icons/abc.png', 'Plex')).toBe('Image: /icons/abc.png');
		expect(iconUrlSummary('/backgrounds/b.jpg')).toBe('Image: /backgrounds/b.jpg');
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
		// Task 5.A8c (U12): on that page itself, the line never sends you to it.
		expect(uploadsHint('Icons', true)).toBe('Uploads go into Uploads. To move one, use its Edit…');
		expect(uploadsHint('Backgrounds', true)).toBe('Uploads go into Uploads. To move one, use its Edit…');
	});
});
