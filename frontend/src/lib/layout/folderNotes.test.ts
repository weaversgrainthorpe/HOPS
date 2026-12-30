import { describe, it, expect } from 'vitest';
import { boxNotes, notesHeightPx, NOTE_STRIP } from './folderNotes';
import { MIN_GRID_CELL_PX, FOLDER_CHROME } from './geometry';
import { minOpenFolderCells } from '../../test/minOpenFolder';

const tooBig = boxNotes({ editing: false, scaled: [{ name: 'Plex' } as any], belowMin: null });
const belowMin = boxNotes({ editing: true, scaled: [], belowMin: { w: 6, h: 8 } });
const all = [
  ...boxNotes({ editing: true, scaled: [{ name: 'Plex' } as any, { name: 'Jellyfin' } as any], belowMin: { w: 10, h: 12 } }),
  ...belowMin
];

describe('notesHeightPx: an estimate that is never short (a strip is never cut off)', () => {
  it('at an 80 px body it is at least what Chromium draws (measured: below-min 178 px)', () => {
    expect(notesHeightPx(belowMin, 80)).toBeGreaterThanOrEqual(178);
  });
  it('at the narrowest body a box can have (its minimum at the narrowest grid cell) every note gets at least one line per word', () => {
    const narrowest = minOpenFolderCells('small').w * MIN_GRID_CELL_PX - FOLDER_CHROME.padXPx;
    for (const n of [...tooBig, ...belowMin, ...all]) {
      const words = n.text.split(/\s+/).filter(Boolean).length;
      const h = notesHeightPx([n], narrowest);
      // At this width a line holds about one word: the estimate never counts fewer lines than words.
      expect(h, n.text).toBeGreaterThanOrEqual(NOTE_STRIP.topPx + words * NOTE_STRIP.linePx + NOTE_STRIP.padYPx);
    }
  });
  it('never shrinks as the body narrows, and stacks every note with the gap between them', () => {
    let prev = 0;
    for (const w of [1200, 600, 300, 160, 100, 64, 46]) {
      const h = notesHeightPx(all, w);
      expect(h, `${w}`).toBeGreaterThanOrEqual(prev);
      prev = h;
    }
    expect(notesHeightPx(all, 1200)).toBe(notesHeightPx([all[0]], 1200) + notesHeightPx([all[1]], 1200) - NOTE_STRIP.topPx + NOTE_STRIP.gapPx);
    expect(notesHeightPx([], 300)).toBe(0);
  });
  it('the notes say only what is drawn: an item drawn smaller is named, with the fix (R5: never "too small")', () => {
    expect(tooBig.map((n) => n.text)).toEqual([`"Plex" can't be shown at its full size — make this folder bigger in edit mode.`]);
    expect(boxNotes({ editing: true, scaled: [{ name: 'X' } as any], belowMin: null })[0].text).toBe(`"X" can't be shown at its full size on this screen. Edit on a wider screen, or make this folder bigger.`);
  });
  it('plain words with no grid sizes, in edit and view mode (owner K2): what is not shown or shown smaller, and the fix', () => {
    const two = [{ name: 'Plex' } as any, { name: 'Jellyfin' } as any];
    expect(boxNotes({ editing: true, scaled: two, belowMin: { w: 10, h: 12 } })).toEqual([
      { kind: 'too-big', text: `"Plex" and 1 more can't be shown at their full size.`, fix: 'make-big-enough' }
    ]);
    expect(boxNotes({ editing: false, scaled: [{ name: 'Plex' } as any], hidden: [{ name: 'Radarr' } as any], belowMin: null })[0].text).toBe(
      `"Plex" can't be shown at its full size, and "Radarr" isn't shown — make this folder bigger in edit mode.`
    );
    expect(belowMin).toEqual([{ kind: 'below-min', text: "This folder isn't big enough for what's in it.", fix: 'make-big-enough' }]);
    for (const editing of [false, true])
      for (const scaled of [[], [{ name: 'X' } as any]])
        for (const hidden of [[], [{ name: 'Y' } as any]])
          for (const below of [null, { w: 6, h: 8 }])
            for (const n of boxNotes({ editing, scaled, hidden, belowMin: below })) expect(n.text, n.text).not.toMatch(/\d+\s*×\s*\d+/);
  });
  it('signed out: only what is shown smaller or not shown, never to change it in edit mode (A38-3)', () => {
    const o = { editing: false, signedOut: true, belowMin: null, scaled: [{ name: 'Plex' } as any], hidden: [{ name: 'Radarr' } as any, { name: 'Sonarr' } as any] };
    expect(boxNotes(o)).toEqual([{ kind: 'too-big', text: `"Plex" can't be shown at its full size, and "Radarr" and 1 more aren't shown.` }]);
  });
  it('never a "not enough room" or "too small" note (a folder that does not fit pages instead)', () => {
    for (const editing of [false, true])
      for (const scaled of [[], [{ name: 'X' } as any]])
        for (const belowMin of [null, { w: 6, h: 8 }]) {
          const notes = boxNotes({ editing, scaled, belowMin });
          for (const n of notes) {
            expect(['too-big', 'below-min']).toContain(n.kind);
            expect(n.text).not.toMatch(/room/i);
            expect(n.text).not.toMatch(/too small/i);
          }
        }
  });
});
