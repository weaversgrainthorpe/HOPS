import { describe, it, expect, vi, beforeEach } from 'vitest';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getHeldPageIcon: vi.fn(),
}));

import * as api from '$lib/utils/api';
import {
  titleWords, rowIcon, rowIconWords, rowEntry, editsFromEntry, rowEdits, detectorSeedFor,
  SITE_NO_ICON, SITE_ICON_NOT_HELD, SITE_ICON_NOT_LOADED, ROW_NO_ICON, CHOOSE_DETECTOR_ICON
} from './discoveryRowTile';
import { shownResult, noEdits } from '../../test/latestScanFixture';
import type { TileItem } from '$lib/types';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
beforeEach(() => {
  m.getHeldPageIcon.mockReset();
});

// Task 114 (M7): Create detector seeds a title signature only from a real page title, never from a
// name HOPS made from the host or address ("nas (port 8080)"), which no page title contains.
describe('titleWords', () => {
  it('a real page title is the signature', () => {
    expect(titleWords({ name: 'Grafana', nameSource: 'title' })).toEqual(['Grafana']);
  });
  it('a name made from the host, the address, or unknown is none', () => {
    expect(titleWords({ name: 'nas (port 8080)', nameSource: 'host' })).toEqual([]);
    expect(titleWords({ name: '10.0.0.5 (port 80)', nameSource: 'address' })).toEqual([]);
    expect(titleWords({ name: 'Nas', nameSource: '' })).toEqual([]);
  });
});

// Phase 3.7b b16: the icon a row shows is the icon its tile gets (the server's resultTile rule), and the site's own
// icon is only ever HOPS's held picture (R1).
describe('rowIcon: the icon the tile gets', () => {
  const lab = { ref: 'yours:7', name: 'Lab pic', address: '/pictures/ab.png' };
  it("Edit…'s choice first, then the icon HOPS found, then the site's own, else nothing", () => {
    expect(rowIcon(shownResult(1, { icon: 'app:plex', edits: noEdits({ icon: 'yours:7' }) }), [lab])).toEqual({ kind: 'pointer', entry: lab });
    expect(rowIcon(shownResult(1, { icon: 'app:plex', pageIconUrl: 'http://x/f.ico' }), [])).toEqual({ kind: 'pointer', entry: { ref: 'app:plex', name: '' } });
    expect(rowIcon(shownResult(1, { pageIconUrl: 'http://x/f.ico', pageIconHeld: true }), [])).toEqual({ kind: 'page', held: true });
    expect(rowIcon(shownResult(1, { pageIconUrl: 'http://x/f.ico' }), [])).toEqual({ kind: 'page', held: false });
    expect(rowIcon(shownResult(1), [])).toEqual({ kind: 'blank' });
  });
  it('No icon chosen, or the page icon chosen over a found one', () => {
    expect(rowIcon(shownResult(1, { icon: 'app:plex', edits: noEdits({ icon: 'none' }) }), [])).toEqual({ kind: 'none' });
    expect(rowIcon(shownResult(1, { icon: 'app:plex', pageIconHeld: true, pageIconUrl: 'http://x/f.ico', edits: noEdits({ icon: 'page' }) }), [])).toEqual({ kind: 'page', held: true });
  });
  it('says why when no picture shows: none, nothing found, not held, not loaded; an icon or a held picture says nothing', () => {
    expect(rowIconWords({ kind: 'none' }, false)).toBe(ROW_NO_ICON);
    expect(rowIconWords({ kind: 'blank' }, false)).toBe(SITE_NO_ICON);
    expect(rowIconWords({ kind: 'page', held: false }, false)).toBe(SITE_ICON_NOT_HELD);
    expect(rowIconWords({ kind: 'page', held: true }, true)).toBe(SITE_ICON_NOT_LOADED);
    expect(rowIconWords({ kind: 'page', held: true }, false)).toBe('');
    expect(rowIconWords({ kind: 'pointer', entry: lab }, false)).toBe('');
  });
  it('no word ever claims a found icon is the site\'s own (b15b fix round)', () => {
    for (const w of [ROW_NO_ICON, SITE_NO_ICON]) expect(w).not.toMatch(/of its own/);
  });
});

describe('Create detector from a row', () => {
  it('filled in from the row, offering the held picture of its own icon', async () => {
    m.getHeldPageIcon.mockResolvedValue('data:image/png;base64,AAAA');
    const seed = await detectorSeedFor(shownResult(4, { name: 'Immich', nameSource: 'title', port: 2283, server: 'nginx', category: 'photos', pageIconHeld: true, pageIconUrl: 'http://x/f.ico' }));
    expect(seed).toEqual({
      name: 'Immich', category: 'photos', ports: [2283], rules: { 'title-contains': ['Immich'], 'header-key': ['server'] },
      confidence: 'high', found: 'data:image/png;base64,AAAA'
    });
    expect(m.getHeldPageIcon).toHaveBeenCalledWith(4);
  });
  it("one HOPS no longer has, or can't give, is said in the form, never left out quietly", async () => {
    const notHeld = await detectorSeedFor(shownResult(4, { pageIconUrl: 'http://x/f.ico' }));
    expect(notHeld.foundNote).toBe(`${SITE_ICON_NOT_HELD}. ${CHOOSE_DETECTOR_ICON}`);
  });
  it("a held picture HOPS couldn't give is said in the form", async () => {
    m.getHeldPageIcon.mockRejectedValue(new Error('HOPS no longer has that picture.'));
    const failed = await detectorSeedFor(shownResult(4, { pageIconHeld: true, pageIconUrl: 'http://x/f.ico' }));
    expect(failed.found).toBeUndefined();
    expect(failed.foundNote).toBe(`HOPS no longer has that picture. ${CHOOSE_DETECTOR_ICON}`);
  });
  it('a category that no longer exists starts as Other; a name HOPS made is not a title', async () => {
    // A category that no longer exists starts as Other; a name HOPS made is not a title.
    const gone = await detectorSeedFor(shownResult(4, { name: '', host: '192.0.2.9', category: 'yours:3', categoryNote: 'gone' }));
    expect(gone.category).toBe('');
    expect(gone.name).toBe('Service on 192.0.2.9');
  });
});

describe("Edit…: the row's Edits, saved whole", () => {
  const r = shownResult(2, { name: 'Plex', url: 'http://10.0.0.5:32400/', description: 'Films',
    edits: noEdits({ colour: '#112233', size: 'large', openMode: 'sametab', awayUrl: 'https://plex.example.com/', icon: 'app:plex' }) });
  it('opens with the name and address shown and its saved fields over what HOPS found', () => {
    const e = rowEntry(r, 'My Plex', 'http://10.0.0.5:32400/web') as unknown as Record<string, unknown>;
    expect(e).toMatchObject({ kind: 'link', name: 'My Plex', link: { url: 'http://10.0.0.5:32400/web' }, description: 'Films', color: '#112233', size: 'large' });
  });
  it("Save gives its fields as Edits, marked edited, keeping what the dialog doesn't offer for a row", () => {
    const entry = { ...rowEntry(r, 'My Plex', 'http://10.0.0.5:32400/'), description: 'All the films', iconBgColor: '#000000', opacity: 0.5 } as TileItem;
    expect(editsFromEntry(r, entry, {})).toEqual({
      ...r.edits, name: 'My Plex', url: '', description: 'All the films', colour: '#112233', iconBacking: '#000000',
      textColour: '', opacity: 0.5, textOpacity: undefined, iconOpacity: undefined, size: 'large', edited: true
    });
    expect(editsFromEntry(r, entry, { size: 'small' }).size).toBe('small');
  });
  it("a name or address the same as HOPS's is saved as none (HOPS's), anything else as typed", () => {
    expect(rowEdits(r, 'Plex', 'http://10.0.0.5:32400/')).toMatchObject({ name: '', url: '' });
    expect(rowEdits(r, 'Films', 'http://10.0.0.5:32400/web')).toMatchObject({ name: 'Films', url: 'http://10.0.0.5:32400/web', awayUrl: 'https://plex.example.com/' });
  });
});
