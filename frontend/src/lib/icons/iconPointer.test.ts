// Phase 3.2b step 12: a dashboard's icon is ONE pointer, held and saved as the server sends it, and drawn here.
import { describe, it, expect } from 'vitest';
import { drawnIcon, entryLists, hasIcon } from './iconPointer';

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
