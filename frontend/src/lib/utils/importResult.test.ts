import { describe, it, expect } from 'vitest';
import { importProblems, initialChoices, choicesReady, allSkipped, summaryLines, copyInLine, importingText, copyInFor, type ImportPreviewRow } from './importResult';

describe('importProblems', () => {
  it('is empty for a clean import', () => {
    expect(importProblems({ success: true, message: 'Imported 1', assetsFailed: [] })).toEqual([]);
  });

  it('lists failed assets, skipped icon matching, skipped items and a failed backup', () => {
    const p = importProblems({
      success: true,
      message: 'Imported 1',
      assetsFailed: ['/icons/a.png: bad base64', '/icons/b.png: empty'],
      iconMatchError: 'no such table: icons',
      skipped: ['dashboards[2] is not an object'],
      warning: 'Pre-update backup failed: disk full. Config saved anyway.'
    });
    expect(p).toHaveLength(4);
    expect(p[0]).toMatch(/2 pictures from the file couldn.t be added.*a\.png.*b\.png/);
    expect(p[1]).toMatch(/HOPS didn't match icons to the new tiles: no such table: icons/);
    expect(p[2]).toMatch(/Left out 1 thing from the file: dashboards\[2\]/);
    expect(p[3]).toBe('Pre-update backup failed: disk full. Config saved anyway.');
  });

  it('lists every folder enlarged on import', () => {
    const line = 'Folder "Media" was smaller than it can be drawn (2×4); it was enlarged to 3×6 (dashboard "Home")';
    expect(importProblems({ success: true, message: 'ok', foldersEnlarged: [line] })).toEqual([line]);
  });

  it('lists what another dashboard\'s file had that could not be carried over', () => {
    const line = "Not brought in: icons for 2 tiles, because HOPS can't draw them (Font Awesome, …): Radarr, Router.";
    expect(importProblems({ success: true, message: 'ok', notCarried: [line] })).toEqual([line]);
  });

  it('tolerates null/absent optional fields', () => {
    expect(importProblems({ success: true, message: 'ok', skipped: null })).toEqual([]);
  });
});

describe('import choices', () => {
  const rows: ImportPreviewRow[] = [
    { index: 0, name: 'Home', path: '/home', tabs: 2, clash: { id: 'd1', name: 'Home', path: '/home' } },
    { index: 1, name: 'Garage', path: '/garage', tabs: 1, clash: null }
  ];

  it('starts with Add for a new dashboard and no choice for a clash', () => {
    expect(initialChoices(rows)).toEqual([null, 'add']);
  });

  it('is ready only when every clash has a choice', () => {
    expect(choicesReady(rows, [null, 'add'])).toBe(false);
    expect(choicesReady(rows, ['keep', 'add'])).toBe(true);
    expect(choicesReady([], [])).toBe(false);
  });

  it('is not ready when every dashboard is skipped, and says so', () => {
    expect(choicesReady(rows, ['skip', 'skip'])).toBe(false);
    expect(allSkipped(['skip', 'skip'])).toBe(true);
    expect(allSkipped(['skip', 'add'])).toBe(false);
    expect(allSkipped([null, 'skip'])).toBe(false); // a choice still to make is not "nothing"
  });

  it('turns the summary into lines the admin reads', () => {
    expect(
      summaryLines({
        added: ['Garage'],
        replaced: ['Home'],
        renamed: [{ from: 'Office', to: 'Office (2)' }],
        skipped: ['Shed', 'Loft']
      })
    ).toEqual(['Added: Garage', 'Replaced: Home', 'Kept both: Office, the new one is "Office (2)"', 'Skipped: Shed, Loft']);
    expect(summaryLines({ added: [], replaced: [], renamed: [], skipped: [] })).toEqual([]);
  });
});

// Task 155 fix round 1 (I3): the preview says how many pictures will be copied in from other sites,
// and the dialog says so while it imports.
describe('pictures copied in from other sites', () => {
	it('names each kind, and nothing when there are none', () => {
		expect(copyInLine({ backgrounds: 3, icons: 5 })).toBe('3 backgrounds and 5 icons at web addresses on other sites: HOPS tries once to copy each into HOPS, and removes any it can\'t (listed on Settings › Database › Removed pictures)');
		expect(copyInLine({ backgrounds: 1 })).toBe('1 background at a web address on another site: HOPS tries once to copy it into HOPS, and removes any it can\'t (listed on Settings › Database › Removed pictures)');
		expect(copyInLine({ backgrounds: 0, icons: 0 })).toBeNull();
		expect(copyInLine(undefined)).toBeNull();
	});
	it('while importing', () => {
		expect(importingText(8)).toBe('Importing and copying 8 pictures into HOPS…');
		expect(importingText(1)).toBe('Importing and copying 1 picture into HOPS…');
		expect(importingText(0)).toBe('Importing…');
	});
});

// Fix round 2 (M8): only the dashboards not skipped count.
describe('copyInFor', () => {
	const p = {
		preview: true as const,
		format: 'x',
		copyIn: { backgrounds: 3, icons: 5 },
		dashboards: [
			{ index: 0, name: 'A', path: '/a', tabs: 1, clash: null, copyBackgrounds: 1, copyIcons: 2 },
			{ index: 1, name: 'B', path: '/b', tabs: 1, clash: null, copyBackgrounds: 2, copyIcons: 3 }
		]
	};
	it('leaves out a skipped dashboard', () => {
		expect(copyInFor(p, ['add', 'skip'])).toEqual({ backgrounds: 1, icons: 2 });
		expect(copyInFor(p, ['add', 'add'])).toEqual({ backgrounds: 3, icons: 5 });
	});
});
