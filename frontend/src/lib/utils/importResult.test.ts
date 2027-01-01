import { describe, it, expect } from 'vitest';
import { importProblems, importNotes, importNothingToDo, previewReading, ICON_MATCH_FAILED, initialChoices, choicesReady, allSkipped, copyInLine, importingText, copyInFor, importRevisions, importTargets, type ImportPreviewRow } from './importResult';

describe('importProblems', () => {
  it('is empty for a clean import', () => {
    expect(importProblems({ success: true, message: 'Imported 1', notCarried: [] })).toEqual([]);
  });

  // Review 3.6c list r10, R10-7: each picture that couldn't be added is the server's own plain line, shown as it is
  // (it comes in notCarried, with what else didn't come across); R10-8: nothing is ever "left out" that way any more.
  it('lists each failed picture as its own line, skipped icon matching and a failed backup', () => {
    const a = 'The icon "a.png" couldn\'t be added: its copy in the file is damaged. Where it was used, HOPS shows its plain icon.';
    const b = 'The background "b.jpg" couldn\'t be added: it isn\'t in the file. Where it was used, HOPS shows what\'s behind it.';
    const p = importProblems({
      success: true,
      message: 'Imported 1',
      notCarried: [a, b],
      iconMatchFailed: true,
      warning: 'Pre-update backup failed: disk full. Config saved anyway.'
    });
    expect(p).toHaveLength(4);
    expect(p[1]).toBe(a);
    expect(p[2]).toBe(b);
    expect(p.join(' ')).not.toMatch(/Left out|pictures from the file couldn't be added:/);
    // Review 3.6c list r5, R5-1: once, in plain words, with what to do; never the raw error.
    expect(p[0]).toBe(
      "Auto-match icons didn't run, because HOPS couldn't read its own icons, so the new tiles keep the icons the file gave " +
        "them. To give a tile a better icon: open its dashboard, click the pencil in the top bar, then the tile's pencil, and " +
        "click Edit icon. Settings › Logs has the technical reason, until HOPS next restarts."
    );
    expect(p[0]).toBe(ICON_MATCH_FAILED);
    // Review 3.6c list r9, R9-5: every line the page makes ends with a full stop.
    for (const line of p) expect(line).toMatch(/\.$/);
    expect(p[3]).toBe('Pre-update backup failed: disk full. Config saved anyway.');
  });

  // Controller, 2026-12-06 (review 3.6c list r5, R5-4): a folder made bigger needs nothing from the admin, so it is a
  // note shown with the success, never a problem that turns the import amber.
  it('lists every folder made bigger on import as a note, not a problem', () => {
    const line = 'Dashboard "Home", tab "Apps": the folder "Media" was too narrow for HOPS 3.2.0, so it is now wider. Nothing was lost. Nothing to do, but you may want to look at its tab and tidy it.';
    expect(importProblems({ success: true, message: 'ok', changes: [line] })).toEqual([]);
    expect(importNotes({ success: true, message: 'ok', changes: [line] })).toEqual([line]);
  });

  it('lists what another dashboard\'s file had that could not be carried over', () => {
    const line = "Not brought in: icons for 2 tiles, because HOPS can't draw them (Font Awesome, …): Radarr, Router.";
    expect(importProblems({ success: true, message: 'ok', notCarried: [line] })).toEqual([line]);
  });

  it('tolerates null/absent optional fields', () => {
    expect(importProblems({ success: true, message: 'ok', notCarried: null })).toEqual([]);
  });

  // Review 3.6c list r9, R9-1 (R29 severity): three groups by what each line needs from the admin. A setting HOPS
  // doesn't know, with nothing visible changed: Nothing to do, never a problem that turns the import amber. Tiles
  // whose size HOPS doesn't know became Medium: changed, nothing lost: You may want to look at.
  it('sorts each line into Check these, You may want to look at or Nothing to do', () => {
    const unknown = 'Dashboard "Garage": 1 setting HOPS doesn\'t know wasn\'t kept: "mood" (tab "Main"). Nothing you see has changed. Nothing to do.';
    const tile = 'The tile "A" on dashboard "Home" (was "custom") is now Medium.';
    const folder = 'Dashboard "Home", tab "Apps": the folder "Media" was too narrow for HOPS 3.2.0, so it is now wider. Nothing was lost. Nothing to do, but you may want to look at its tab and tidy it.';
    const r = { success: true, message: 'ok', changesNothingToDo: [unknown], changes: [tile, folder] };
    expect(importProblems(r)).toEqual([]);
    expect(importNotes(r)).toEqual([tile, folder]);
    expect(importNothingToDo(r)).toEqual([unknown]);
    expect(importNothingToDo({ success: true, message: 'ok', changesNothingToDo: null })).toEqual([]);
  });

  // Review 3.6c list r10, R10-2: a HOPS 2 setting that needs nothing (the server says which) is under Nothing to do,
  // after what changed and needs nothing, never a problem that turns the import amber.
  it('puts HOPS 2 settings that need nothing under Nothing to do', () => {
    const unknown = 'Dashboard "Garage": 1 setting HOPS doesn\'t know wasn\'t kept: "mood" (the dashboard). Nothing you see has changed. Nothing to do.';
    const hotkey = 'Settings: HOPS 2\'s "Search hotkey" was "k". HOPS 3 always opens Search with the / key, so "k" no longer does. Nothing to do.';
    const r = { success: true, message: 'ok', changesNothingToDo: [unknown], v2NothingToDo: [hotkey], notCarried: [] };
    expect(importProblems(r)).toEqual([]);
    expect(importNothingToDo(r)).toEqual([unknown, hotkey]);
    expect(importNothingToDo({ success: true, message: 'ok', v2NothingToDo: null })).toEqual([]);
  });
});

describe('import choices', () => {
  const rows: ImportPreviewRow[] = [
    { index: 0, name: 'Home', path: '/home', tabs: 2, copyBackgrounds: 0, copyIcons: 0, clash: { id: 'd1', name: 'Home', path: '/home' } },
    { index: 1, name: 'Garage', path: '/garage', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null }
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
		kind: 'A HOPS 3.2.0 export',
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

// Review 3.6c list r10, R10-10 (R7): the preview names each dashboard in double quotes.
describe('previewReading', () => {
  it('quotes the dashboard names', () => {
    const p = { preview: true as const, kind: 'A HOPS 2 export', dashboards: [
      { index: 0, name: 'Home', path: '/home', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null }, { index: 1, name: 'Work', path: '/work', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null }] };
    expect(previewReading(p).bringIn[0]).toBe('2 dashboards: "Home", "Work"');
    expect(previewReading({ ...p, dashboards: [p.dashboards[0]] }).bringIn[0]).toBe('1 dashboard: "Home"');
  });

  // Review 3.6c list r11, R11-2: a picture of the file that couldn't be added but that nothing imported uses needs nothing: it is
  // under Nothing to do, after HOPS 2's settings, and never turns the import amber.
  it('puts pictures nothing used under Nothing to do', () => {
    const hotkey = 'Settings: HOPS 2\'s "Search hotkey" was "k". HOPS 3 always opens Search with the / key, so "k" no longer does. Nothing to do.';
    const lonely = 'The icon "lonely.png" couldn\'t be added: its copy in the file is damaged. Nothing you imported uses it, so nothing you see is missing. Nothing to do.';
    const r = { success: true, message: 'ok', v2NothingToDo: [hotkey], notCarriedNothingToDo: [lonely], notCarried: [] };
    expect(importProblems(r)).toEqual([]);
    expect(importNothingToDo(r)).toEqual([hotkey, lonely]);
    expect(importNothingToDo({ success: true, message: 'ok', notCarriedNothingToDo: null })).toEqual([]);
  });
});

// Review R27-3: a line that only says where the reason is says it the one way (LOGS_HAVE_REASON).
describe('ICON_MATCH_FAILED (review R27-3)', () => {
  it('points at the log the one way', async () => {
    const { LOGS_HAVE_REASON } = await import('#lib/utils/reportWhere.ts');
    expect(ICON_MATCH_FAILED.endsWith(`click Edit icon. ${LOGS_HAVE_REASON}.`)).toBe(true);
    expect(ICON_MATCH_FAILED).not.toContain('says why');
  });
});


// Phase 3.9 b7: the import on the tables answers with the conversion's lines by what each needs (changes: You may
// want to look at; changesNothingToDo: Nothing to do), and the preview counts the tiles Auto-match icons would give
// an icon (the import's own count).
describe('import on the tables', () => {
  it('puts the conversion lines in their groups', () => {
    const look = 'Dashboard "Home", tab "Apps": the folder "Media" was too narrow for HOPS 3.2.0, so it is now wider.';
    const none = 'Your dashboards: 2 folders inside other folders were closed. Nothing to do.';
    const r = { success: true, message: 'ok', changes: [look], changesNothingToDo: [none] };
    expect(importProblems(r)).toEqual([]);
    expect(importNotes(r)).toEqual([look]);
    expect(importNothingToDo(r)).toEqual([none]);
    expect(importNotes({ success: true, message: 'ok', changes: null })).toEqual([]);
  });

  // Task 5.A6: one icon is "it", never "they" (a Dashy file with one icon of its own read "1 icon brought in as they are").
  it('says one icon in the singular', () => {
    const p = { preview: true as const, kind: 'A Dashy file', dashboards: [{ index: 0, name: 'Home', path: '/home', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null }],
      counts: { dashboards: 1, tabs: 1, folders: 1, tiles: 2, notes: 0, fontAwesome: 1, otherIcons: 1, generic: 0, links: 0 } };
    expect(previewReading(p).icons).toEqual([
      '1 icon from Font Awesome, which is built into HOPS (it shows with no internet)',
      '1 icon brought in as it is'
    ]);
    const two = { ...p, counts: { ...p.counts, fontAwesome: 2, otherIcons: 3 } };
    expect(previewReading(two).icons).toEqual([
      '2 icons from Font Awesome, which is built into HOPS (they show with no internet)',
      '3 icons brought in as they are'
    ]);
  });

  // Task 9.59, fault 9: 2 icons at other sites read "2 icons brought in as they are" and "2 icons at web addresses on other sites".
  it('leaves the icons at other sites to the line that says HOPS copies them', () => {
    const p = { preview: true as const, kind: 'A HOPS 3.1 export', dashboards: [{ index: 0, name: 'Home', path: '/home', tabs: 1, copyBackgrounds: 0, copyIcons: 1, clash: null }],
      counts: { dashboards: 1, tabs: 1, folders: 1, tiles: 3, notes: 0, fontAwesome: 0, otherIcons: 3, generic: 0, links: 0 },
      copyIn: { backgrounds: 0, icons: 1, tileIcons: 2 } };
    expect(previewReading(p).icons).toEqual(['1 icon brought in as it is']);
    expect(previewReading({ ...p, counts: { ...p.counts, otherIcons: 2 } }).icons).toEqual([]);
  });

  it('says how many tiles Auto-match icons gives an icon, only when it is ticked', () => {
    const p = { preview: true as const, kind: 'A HOPS 3.2.0 export', dashboards: [
      { index: 0, name: 'Home', path: '/home', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null, iconsMatched: 2 },
      { index: 1, name: 'Work', path: '/work', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null, iconsMatched: 1 }] };
    expect(previewReading(p, true).icons).toEqual(['Auto-match icons gives 3 tiles an icon that matches their names when you import']);
    expect(previewReading(p, false).icons).toEqual([]);
    const one = { ...p, dashboards: [{ ...p.dashboards[1] }] };
    expect(previewReading(one, true).icons).toEqual(['Auto-match icons gives 1 tile an icon that matches its name when you import']);
  });

  it('with plain-icon tiles, says what Auto-match icons does once, in the plain-icon line (Task 5.A8c, S8)', () => {
    const base = { preview: true as const, kind: 'A HOPS 3.2.0 export',
      counts: { dashboards: 1, tabs: 1, folders: 0, tiles: 3, notes: 0, fontAwesome: 0, otherIcons: 0, generic: 1, links: 0 } };
    const dash = (m: number) => [{ index: 0, name: 'Home', path: '/home', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null, iconsMatched: m }];
    expect(previewReading({ ...base, dashboards: dash(1) }, true).icons).toEqual(['1 tile with the plain icon; Auto-match icons gives it an icon that matches its name when you import']);
    expect(previewReading({ ...base, dashboards: dash(0) }, true).icons).toEqual(['1 tile with the plain icon (Auto-match icons looks for a better one by its name when you import)']);
    const three = { ...base, counts: { ...base.counts, generic: 3 } };
    expect(previewReading({ ...three, dashboards: dash(3) }, true).icons).toEqual(['3 tiles with the plain icon; Auto-match icons gives all 3 an icon that matches their names when you import']);
    expect(previewReading({ ...three, dashboards: dash(2) }, true).icons).toEqual(['3 tiles with the plain icon; Auto-match icons gives 2 of them an icon that matches their names when you import']);
    expect(previewReading({ ...three, dashboards: dash(2) }, false).icons).toEqual(['3 tiles with the plain icon']);
  });

  it('sends the revision of each dashboard a Replace replaces', () => {
    const rows: ImportPreviewRow[] = [
      { index: 0, name: 'Home', path: '/home', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: { id: 'd1', name: 'Home', path: '/home', revision: 7 } },
      { index: 1, name: 'Garage', path: '/garage', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null }
    ];
    expect(importRevisions(rows)).toEqual([7, 0]);
    expect(importTargets(rows)).toEqual(['d1', '']);
  });
});
