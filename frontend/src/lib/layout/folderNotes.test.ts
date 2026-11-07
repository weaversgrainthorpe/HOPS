import { describe, it, expect } from 'vitest';
import { boxNotes, notesHeightPx, NOTE_STRIP } from './folderNotes';
import { MIN_GRID_CELL_PX, FOLDER_CHROME, minOpenFolderCells } from './geometry';

const tooBig = boxNotes({ editing: false, tooSmall: false, scaled: [{ name: 'Plex' } as any], belowMin: null });
const belowMin = boxNotes({ editing: true, tooSmall: false, scaled: [], belowMin: { w: 6, h: 8 }, placement: { w: 4, h: 6 } });
const all = [
  ...boxNotes({ editing: true, tooSmall: false, scaled: [{ name: 'Plex' } as any, { name: 'Jellyfin' } as any], belowMin: { w: 10, h: 12 } }),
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
  it('the notes say only what is drawn: none for a box that shows nothing (its "Too small" note replaces them)', () => {
    expect(boxNotes({ editing: true, tooSmall: true, scaled: [{ name: 'X' } as any], belowMin: { w: 6, h: 8 } })).toEqual([]);
  });
  it('never a "not enough room" note (batch D: a folder that does not fit pages instead)', () => {
    for (const editing of [false, true])
      for (const scaled of [[], [{ name: 'X' } as any]])
        for (const belowMin of [null, { w: 6, h: 8 }]) {
          const notes = boxNotes({ editing, tooSmall: false, scaled, belowMin });
          for (const n of notes) {
            expect(['too-big', 'below-min']).toContain(n.kind);
            expect(n.text).not.toMatch(/room/i);
          }
        }
  });
});
