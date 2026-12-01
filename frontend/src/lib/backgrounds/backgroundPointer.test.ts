// Phase 3.2b step 13: a background's picture is a pointer, held and saved as the server sends it, and drawn here.
import { describe, it, expect } from 'vitest';
import { pickedBackgroundRefusal, pickedPicture, pictureAddress, pictureEntryLists } from './backgroundPointer';

const own = [{ ref: 'yours:2', address: '/pictures/bb.jpg' }, { ref: 'yours:9', name: 'No file' }, { ref: 'preset:gone.jpg' }];

describe('pictureAddress', () => {
  it('one of yours from the entries; a built-in by its entry, else by its key', () => {
    expect(pictureAddress('yours:2', [own])).toBe('/pictures/bb.jpg');
    expect(pictureAddress('preset:galaxy.jpg', [own])).toBe('/presets/galaxy.jpg');
  });
  it('one it can\'t draw (no address, no entry) is "": nothing is loaded, and it is reported', () => {
    expect(pictureAddress('yours:9', [own])).toBe('');
    expect(pictureAddress('preset:gone.jpg', [own])).toBe('');
    expect(pictureAddress('yours:5', [own])).toBe('');
    expect(pictureAddress(undefined)).toBe('');
  });
  it('looks in the drawn dashboard first, then the stored ones', () => {
    const lists = pictureEntryLists([{ ref: 'yours:3', address: '/pictures/draft.jpg' }],
      { dashboards: [{ backgrounds: [{ ref: 'yours:3', address: '/pictures/stored.jpg' }, { ref: 'yours:4', address: '/pictures/other.jpg' }] }] });
    expect(pictureAddress('yours:3', lists)).toBe('/pictures/draft.jpg');
    expect(pictureAddress('yours:4', lists)).toBe('/pictures/other.jpg');
  });
});

describe('pickedPicture: the picture list\'s choice as a pointer (until phase 3.4)', () => {
  it('a built-in by its key; anything else is refused', () => {
    expect(pickedPicture('/presets/galaxy.jpg')).toEqual({ pointer: 'preset:galaxy.jpg' });
    for (const a of ['/backgrounds/mine.jpg', '/pictures/aa.jpg', 'https://x.example.invalid/a.jpg', '/presets/a.jpg?v=1']) {
      expect(pickedPicture(a), a).toEqual({ refused: true });
    }
  });
  it('the refusal says what and what to do, naming what is being edited', () => {
    expect(pickedBackgroundRefusal('this folder', '"No background of its own — show what\'s behind"')).toBe("HOPS can't save that background for this folder yet. Pick one from Built-in backgrounds, or choose \"No background of its own — show what's behind\".");
  });
});
