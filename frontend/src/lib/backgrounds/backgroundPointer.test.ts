// Phase 3.2b step 13: a background's picture is a pointer, held and saved as the server sends it, and drawn here.
import { describe, it, expect } from 'vitest';
import { pictureAddress, pictureEntryLists } from './backgroundPointer';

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
