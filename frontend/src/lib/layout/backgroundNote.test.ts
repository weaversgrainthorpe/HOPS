import { describe, it, expect } from 'vitest';
import { backgroundNote, NOTE_TEXT } from './barNoteTexts';

// Phase 3.2b step 13: a background's pictures are pointers to HOPS's own (a built-in's key or one of yours), never a
// picture at another site, so a failed one says it couldn't be loaded, with the label inside the sentence, and where
// to choose another, by level (R5; review of piece 3, #8).
describe('backgroundNote', () => {
  it('names the exact clicks for each level', () => {
    expect(backgroundNote(['yours:7'], 'folder')).toBe(
      "Background image couldn't be loaded. To choose another, right-click the folder, choose its Edit…, then click Background…"
    );
    expect(backgroundNote(['preset:gone.jpg'], 'tab', '(this tab)')).toBe(
      "Background image couldn't be loaded (this tab). To choose another, right-click the tab, choose its Edit…, then click Background…"
    );
    expect(backgroundNote(['yours:2'], 'dashboard', '(dashboard)')).toBe(
      "Background image couldn't be loaded (dashboard). To choose another, click Dashboard (the pencil) in the editing bar, then Background"
    );
  });
  it('with no level, the note alone', () => {
    expect(backgroundNote(['yours:7'])).toBe(NOTE_TEXT.backgroundFailed);
  });
});
