// The one list's row words (rework 3.4; owner 2026-11-29: one list, each row built-in or showing how one of yours
// came in). Sorting, filtering, paging and counting are the server's (store.ListIcons / ListBackgrounds, tested in
// backend/internal/store/picture_list_test.go); this is what the browser says about a row it was sent.
import { describe, it, expect } from 'vitest';
import type { PictureRow, PictureUsage } from '#lib/generated/wire.ts';
import { BUILT_IN_TAG, addedText, MISSING_TAG, UNKNOWN_TAG, originTag, placesOf, rowFacts, rowParts, shownTag } from './pictureList';

const row = (extra: Partial<PictureRow> = {}): PictureRow => ({
	entry: { ref: 'yours:1', name: 'Plex', address: '/pictures/aa.png' },
	name: 'Plex',
	builtIn: false,
	source: 'yours',
	addedBy: 'upload',
	category: 'uploads',
	categoryName: 'Uploads',
	uses: 0,
	...extra
});

describe('originTag: Built-in, or how one of yours came in', () => {
	it('Uploaded, Discovered, From an address', () => {
		expect(originTag(row({ addedBy: 'upload' }))).toBe('Uploaded');
		expect(originTag(row({ addedBy: 'discovery' }))).toBe('Discovered');
		expect(originTag(row({ addedBy: 'address' }))).toBe('From an address');
	});
	it('a built-in is Built-in, whatever else it carries', () => {
		expect(originTag(row({ builtIn: true, addedBy: 'upload' }))).toBe(BUILT_IN_TAG);
		expect(BUILT_IN_TAG).toBe('Built-in');
	});
	it('one of yours with no origin (or one this browser does not know) is plainly Yours, never a guess', () => {
		expect(originTag(row({ addedBy: undefined }))).toBe('Yours');
		expect(originTag(row({ addedBy: 'something-new' }))).toBe('Yours');
	});
});

describe('rowParts: what a row shows after its name', () => {
	it('its category, then its mark where it adds to the category', () => {
		expect(rowParts(row({ category: 'yours:7', categoryName: 'Mine' }), false)).toEqual([{ text: 'Mine' }, { text: 'Uploaded', kind: 'tag' }]);
		expect(rowParts(row(), false)).toEqual([{ text: 'Uploads' }]);
	});
	it('a missing file and a built-in this HOPS lacks are said, never hidden', () => {
		expect(rowParts(row({ missing: true }), false)).toContainEqual({ text: MISSING_TAG, kind: 'problem' });
		expect(rowParts(row({ builtIn: true, unknown: true }), false)).toContainEqual({ text: UNKNOWN_TAG, kind: 'problem' });
		expect([MISSING_TAG, UNKNOWN_TAG]).toEqual(['File missing', 'Not in this HOPS']);
	});
	it("a file HOPS couldn't check is said, as neither fine nor missing (R3.4 review S3)", () => {
		const parts = rowParts(row({ unchecked: true }), false);
		expect(parts).toContainEqual({ text: "Couldn't check the file", kind: 'problem' });
		expect(parts.some((p) => p.text === 'File missing')).toBe(false);
	});
	it('Chosen in a picker', () => {
		expect(rowParts(row(), true).at(-1)).toEqual({ text: 'Chosen', kind: 'tag' });
		expect(rowParts(row(), false).some((p) => p.text === 'Chosen')).toBe(false);
	});
	it('no category name: no empty part', () => {
		expect(rowParts(row({ category: 'yours:7', categoryName: '' }), false)).toEqual([{ text: 'Uploaded', kind: 'tag' }]);
	});
});

describe("a built-in names its set, and a background row says its sizes (R3.4 fifth-builder rulings c and the losses)", () => {
	it('"Built-in · <set>" in the row and its facts; a set named just "Built-in" (as every built-in background is) is not said twice', () => {
		const plex = row({ builtIn: true, addedBy: undefined, source: 'app', category: 'media', categoryName: 'Media & streaming' });
		expect(originTag(plex, 'Dashboard Icons')).toBe('Built-in · Dashboard Icons');
		expect(originTag(plex, 'Built-in')).toBe('Built-in');
		expect(originTag(plex)).toBe('Built-in');
		expect(rowParts(plex, false, { setName: 'Dashboard Icons' })).toEqual([{ text: 'Media & streaming' }, { text: 'Built-in · Dashboard Icons', kind: 'tag' }]);
		expect(rowFacts(plex, { setName: 'Dashboard Icons' })).toBe('Built-in · Dashboard Icons · Media & streaming');
		// One of yours has no set.
		expect(originTag(row(), 'Dashboard Icons')).toBe('Uploaded');
	});
	it('a background row: "2.0 MB, 1920×1080" after its category, as before the one list; what is not known is left out', () => {
		const bg = row({ category: 'yours:7', categoryName: 'Servers', width: 1920, height: 1080, bytes: 2_097_152 });
		expect(rowParts(bg, false, { sizes: true })).toEqual([{ text: 'Servers' }, { text: '2.0 MB, 1920×1080' }, { text: 'Uploaded', kind: 'tag' }]);
		expect(rowParts(row({ bytes: 2048 }), false, { sizes: true })).toEqual([{ text: 'Uploads' }, { text: '2 KB' }]);
		expect(rowParts(row(), false, { sizes: true })).toEqual([{ text: 'Uploads' }]);
		// An icon row has none (its sizes are in its preview and Edit…).
		expect(rowParts(bg, false)).toEqual([{ text: 'Servers' }, { text: 'Uploaded', kind: 'tag' }]);
	});
});

describe('shownTag: the mark only where it adds to the category (never the same words twice)', () => {
	it('an upload in Uploads, a found icon in Discovered: no tag', () => {
		expect(shownTag(row({ addedBy: 'upload', category: 'uploads', categoryName: 'Uploads' }))).toBeNull();
		expect(shownTag(row({ addedBy: 'upload', category: 'uploaded', categoryName: 'Uploaded' }))).toBeNull();
		expect(shownTag(row({ addedBy: 'discovery', category: 'found', categoryName: 'Discovered' }))).toBeNull();
	});
	it('kept where it adds something: an upload in your own category, one From an address among the found ones', () => {
		expect(shownTag(row({ addedBy: 'upload', category: 'yours:3', categoryName: 'Mine' }))).toBe('Uploaded');
		expect(shownTag(row({ addedBy: 'discovery', category: 'yours:3', categoryName: 'Mine' }))).toBe('Discovered');
		expect(shownTag(row({ addedBy: 'address', category: 'found', categoryName: 'Discovered' }))).toBe('From an address');
	});
	it('a category of your own named like the tag: said once', () => {
		expect(shownTag(row({ addedBy: 'upload', category: 'yours:4', categoryName: 'Uploaded' }))).toBeNull();
	});
	it('Built-in is always shown', () => {
		expect(shownTag(row({ builtIn: true, category: 'media', categoryName: 'Built-in' }))).toBe('Built-in');
	});
});

describe('rowFacts: the preview and Edit…', () => {
	it('mark, category, size in pixels and file size, whichever are known', () => {
		expect(rowFacts(row({ width: 128, height: 64, bytes: 2048 }))).toBe('Uploaded · Uploads · 128×64 · 2 KB');
		expect(rowFacts(row({ builtIn: true, categoryName: '' }))).toBe('Built-in');
	});
	it("a size that couldn't be read is said, never left out as an SVG's (R3.4 review S3)", () => {
		expect(rowFacts(row({ sizeUnread: true, bytes: 2048 }))).toBe("Uploaded · Uploads · size in pixels couldn't be read · 2 KB");
		expect(rowParts(row({ sizeUnread: true, bytes: 2048 }), false, { sizes: true })).toContainEqual({ text: "2 KB, size in pixels couldn't be read" });
	});
});

describe('placesOf: where an entry is used', () => {
	const usage: PictureUsage = {
		fetchedAt: '2026-12-03T10:00:00Z',
		uses: [{ ref: 'yours:1', places: [{ kind: 'tile', name: 'Plex', dashboard: 'Home', dashboardId: 'd1' }] }]
	};
	it('its places; [] when it is used nowhere (the whole data was read)', () => {
		expect(placesOf(usage, 'yours:1')).toHaveLength(1);
		expect(placesOf(usage, 'yours:2')).toEqual([]);
	});
	it('unknown (null) with no answer: never "not used" when it is not known', () => {
		expect(placesOf(null, 'yours:1')).toBeNull();
	});
});

// Task 5.A8b: an upload whose name one of yours already has says so in its result line.
describe('addedText: a name already taken', () => {
	it('adds the server\'s words after the result', () => {
		expect(addedText({ reused: false, entry: { ref: 'yours:2', name: 'router' }, sameName: 'You already had an icon called "router", so now 2 have that name' }))
			.toBe('Added as "router". You already had an icon called "router", so now 2 have that name.');
		expect(addedText({ reused: false, entry: { ref: 'yours:2', name: 'router' } })).toBe('Added as "router"');
	});
});
