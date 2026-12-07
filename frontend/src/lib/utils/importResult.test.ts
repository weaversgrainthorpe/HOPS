import { describe, it, expect } from 'vitest';
import { importProblems, importNotes, importNothingToDo, ICON_MATCH_FAILED, initialChoices, choicesReady, allSkipped, copyInLine, importingText, copyInFor, type ImportPreviewRow } from './importResult';

describe('importProblems', () => {
  it('is empty for a clean import', () => {
    expect(importProblems({ success: true, message: 'Imported 1', assetsFailed: [] })).toEqual([]);
  });

  it('lists failed assets, skipped icon matching, skipped items and a failed backup', () => {
    const p = importProblems({
      success: true,
      message: 'Imported 1',
      assetsFailed: ['/icons/a.png: bad base64', '/icons/b.png: empty'],
      iconMatchFailed: true,
      skipped: ['dashboards[2] is not an object'],
      warning: 'Pre-update backup failed: disk full. Config saved anyway.'
    });
    expect(p).toHaveLength(4);
    expect(p[0]).toBe("2 pictures from the file couldn't be added: /icons/a.png: bad base64; /icons/b.png: empty.");
    // Review 3.6c list r5, R5-1: once, in plain words, with what to do; never the raw error.
    expect(p[1]).toBe(
      "Auto-match icons didn't run, because HOPS couldn't read its own icons, so the new tiles keep the icons the file gave " +
        "them. To give a tile a better icon: open its dashboard, click the pencil in the top bar, then the tile's pencil, and " +
        "click Edit icon. Settings › Logs says why HOPS couldn't read them."
    );
    expect(p[1]).toBe(ICON_MATCH_FAILED);
    expect(p[2]).toBe('Left out 1 thing from the file: dashboards[2] is not an object.');
    // Review 3.6c list r9, R9-5: every line the page makes ends with a full stop.
    for (const line of p) expect(line).toMatch(/\.$/);
    expect(p[3]).toBe('Pre-update backup failed: disk full. Config saved anyway.');
  });

  // Controller, 2026-12-06 (review 3.6c list r5, R5-4): a folder made bigger needs nothing from the admin, so it is a
  // note shown with the success, never a problem that turns the import amber.
  it('lists every folder made bigger on import as a note, not a problem', () => {
    const line = 'Dashboard "Home", tab "Apps": the folder "Media" was slightly too narrow for HOPS 3.2, so it is now a little wider. Nothing was lost. Nothing to do, but you may want to look at its tab and tidy it.';
    expect(importProblems({ success: true, message: 'ok', foldersEnlarged: [line] })).toEqual([]);
    expect(importNotes({ success: true, message: 'ok', foldersEnlarged: [line] })).toEqual([line]);
    expect(importNotes({ success: true, message: 'ok', foldersEnlarged: null })).toEqual([]);
  });

  it('lists what another dashboard\'s file had that could not be carried over', () => {
    const line = "Not brought in: icons for 2 tiles, because HOPS can't draw them (Font Awesome, …): Radarr, Router.";
    expect(importProblems({ success: true, message: 'ok', notCarried: [line] })).toEqual([line]);
  });

  it('tolerates null/absent optional fields', () => {
    expect(importProblems({ success: true, message: 'ok', skipped: null })).toEqual([]);
  });

  // Review 3.6c list r9, R9-1 (R29 severity): three groups by what each line needs from the admin. Settings HOPS
  // doesn't know were kept and nothing visible changed: Nothing to do, never a problem that turns the import amber.
  // Tiles whose size HOPS doesn't know became Medium: changed, nothing lost: You may want to look at.
  it('sorts each line into Check these, You may want to look at or Nothing to do', () => {
    const unknown = 'Dashboard "Garage": 1 setting HOPS doesn\'t know was kept as it was, though nothing uses it: tab "Main" › mood. Nothing you see has changed. Nothing to do.';
    const tile = 'The tile "A" on dashboard "Home" (was "custom") is now Medium.';
    const folder = 'Dashboard "Home", tab "Apps": the folder "Media" was slightly too narrow for HOPS 3.2, so it is now a little wider. Nothing was lost. Nothing to do, but you may want to look at its tab and tidy it.';
    const r = { success: true, message: 'ok', unknownFields: [unknown], tilesResized: [tile], foldersEnlarged: [folder] };
    expect(importProblems(r)).toEqual([]);
    expect(importNotes(r)).toEqual([tile, folder]);
    expect(importNothingToDo(r)).toEqual([unknown]);
    expect(importNothingToDo({ success: true, message: 'ok', unknownFields: null })).toEqual([]);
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
		kind: 'A HOPS 3 export',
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
