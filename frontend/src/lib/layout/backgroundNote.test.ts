import { describe, it, expect } from 'vitest';
import { backgroundNote, NOTE_TEXT } from './barNoteTexts';

// Task 195 review F7: a background at another site's address says where to choose another, by level (R5).
describe('backgroundNote', () => {
  it('names the exact clicks for each level, with the label inside the first sentence', () => {
    const web = ['https://pics.example.invalid/a.jpg'];
    expect(backgroundNote(web, 'folder')).toBe(
      "Background is at a web address on another site, so it isn't shown. To choose another, right-click the folder, choose its Edit…, then click Background…"
    );
    expect(backgroundNote(web, 'tab', '(this tab)')).toBe(
      "Background is at a web address on another site, so it isn't shown (this tab). To choose another, right-click the tab, choose its Edit…, then click Background…"
    );
    expect(backgroundNote(web, 'dashboard', '(dashboard)')).toBe(
      "Background is at a web address on another site, so it isn't shown (dashboard). To choose another, click Dashboard (the pencil) in the editing bar, then Background"
    );
  });
  it('a picture that failed to load says so, as before', () => {
    expect(backgroundNote(['/backgrounds/gone.jpg'], 'folder')).toBe(NOTE_TEXT.backgroundFailed);
    expect(backgroundNote(['/backgrounds/gone.jpg'], 'tab', '(this tab)')).toBe(`${NOTE_TEXT.backgroundFailed} (this tab)`);
  });
});
