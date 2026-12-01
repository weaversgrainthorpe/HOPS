import { describe, it, expect } from 'vitest';
import { backgroundNote, NOTE_TEXT } from './barNoteTexts';

// Phase 3.2b step 13: a background's pictures are pointers to HOPS's own (a built-in's key or one of yours), never a
// picture at another site, so a failed one says it couldn't be loaded, with the label inside the sentence.
describe('backgroundNote', () => {
  it('a picture that failed to load says so, whatever its pointer', () => {
    expect(backgroundNote(['yours:7'], 'folder')).toBe(NOTE_TEXT.backgroundFailed);
    expect(backgroundNote(['preset:gone.jpg'], 'tab', '(this tab)')).toBe(`${NOTE_TEXT.backgroundFailed} (this tab)`);
  });
});
