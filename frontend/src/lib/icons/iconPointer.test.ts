// Phase 3.2b step 12: a dashboard's icon is ONE pointer, held and saved as the server sends it, and drawn here.
import { describe, it, expect } from 'vitest';
import { drawnIcon, entryLists, hasIcon, pickedPointer, pickedPictureRefusal } from './iconPointer';

const own = [{ ref: 'yours:1', name: 'NAS', address: '/pictures/aa.png' }, { ref: 'yours:9', name: 'Gone' }, { ref: 'app:gone' }];

describe('drawnIcon', () => {
  it('nothing chosen, No icon, a set icon by its name', () => {
    expect(drawnIcon(undefined)).toEqual({});
    expect(drawnIcon('  ')).toEqual({});
    expect(drawnIcon('none')).toEqual({ none: true });
    expect(drawnIcon('mdi:home')).toEqual({ name: 'mdi:home' });
  });
  it('one of yours from the dashboard\'s entries; an app icon by its entry, else by its key', () => {
    expect(drawnIcon('yours:1', [own])).toEqual({ address: '/pictures/aa.png' });
    expect(drawnIcon('app:plex', [own])).toEqual({ address: '/api/icons/dashboard/plex.svg' });
    expect(drawnIcon('app:plex', [[{ ref: 'app:plex', address: '/api/icons/dashboard/plex.svg' }]])).toEqual({ address: '/api/icons/dashboard/plex.svg' });
  });
  it('one it can\'t draw (no address, or no entry) is HOPS\'s generic icon, said as missing', () => {
    expect(drawnIcon('yours:9', [own])).toEqual({ name: 'mdi:application', missing: true });
    expect(drawnIcon('app:gone', [own])).toEqual({ name: 'mdi:application', missing: true });
    expect(drawnIcon('yours:5', [own])).toEqual({ name: 'mdi:application', missing: true });
  });
  it('looks in the drawn dashboard first, then the stored ones', () => {
    const lists = entryLists([{ ref: 'yours:2', address: '/pictures/draft.png' }],
      { dashboards: [{ icons: [{ ref: 'yours:2', address: '/pictures/stored.png' }, { ref: 'yours:3', address: '/pictures/other.png' }] }, null] });
    expect(drawnIcon('yours:2', lists)).toEqual({ address: '/pictures/draft.png' });
    expect(drawnIcon('yours:3', lists)).toEqual({ address: '/pictures/other.png' });
  });
  it('hasIcon: anything but nothing and No icon', () => {
    expect([undefined, '', 'none', 'mdi:x', 'yours:1'].map(hasIcon)).toEqual([false, false, false, true, true]);
  });
});

describe('pickedPointer: the old picker\'s choice as a pointer (until phase 3.4)', () => {
  it('a set icon by its name, a built-in app icon by its key, nothing chosen as none', () => {
    expect(pickedPointer('mdi:server', undefined)).toEqual({ pointer: 'mdi:server' });
    expect(pickedPointer('', '/api/icons/dashboard/home-assistant.svg')).toEqual({ pointer: 'app:home-assistant' });
    expect(pickedPointer('', '')).toEqual({ pointer: undefined });
  });
  it('any other picture (yours, an upload, a page\'s own, another site\'s) is refused', () => {
    for (const url of ['/icons/a.png', '/api/icons/uploaded/x.png', 'data:image/png;base64,AA', 'https://x.example.invalid/a.png',
      '/api/icons/dashboard/a/b.svg', '/api/icons/dashboard/x.svg?v=2']) {
      expect(pickedPointer('', url), url).toEqual({ pointer: undefined, refused: true });
    }
  });
  it('the refusal says what and what to do, naming what is being edited', () => {
    expect(pickedPictureRefusal('this folder')).toBe("HOPS can't save that picture for this folder yet. Choose another for it (a built-in one, or none).");
  });
});
