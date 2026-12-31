import { describe, it, expect, vi, beforeEach } from 'vitest';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  getHeldPageIcon: vi.fn(),
}));

import * as api from '#lib/utils/api.ts';
import {
  titleWords, rowIcon, rowIconWords, rowEntry, rowPageIcon, rowHopsPointer, editsFromEntry, rowEdits, detectorSeedFor, detectorCreatedText,
  SITE_NO_ICON, SITE_ICON_NOT_HELD, SITE_ICON_NOT_LOADED, ROW_NO_ICON, CHOOSE_DETECTOR_ICON
} from './discoveryRowTile';
import { shownResult, noEdits } from '../../test/latestScanFixture';
import type { TileItem } from '#lib/types/index.ts';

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
      name: 'Immich', category: 'photos', ports: [2283], rules: { 'title-contains': ['Immich'] },
      confidence: 'high', found: 'data:image/png;base64,AAAA'
    });
    expect(m.getHeldPageIcon).toHaveBeenCalledWith(4);
  });
  // A37-1: a bare "Server" header matches nearly every web server on that port, so it is never offered as a rule.
  it('a Server header is never filled in as something to recognise the service by', async () => {
    const seed = await detectorSeedFor(shownResult(4, { name: '', host: '192.0.2.9', port: 80, server: 'nginx/1.24.0' }));
    expect(seed.rules).toEqual({ 'title-contains': [] });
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

// R3.7c c9: one wording on the scan's page and on Diagnostics (tenet 12): a new detector is used from the next scan
// or file check (never "Re-scan", which a file check has none of).
describe('Create detector: what Save says', () => {
  it('the same words on both pages', () => {
    expect(detectorCreatedText('Paperless')).toBe('Created "Paperless". Your next scan or file check uses it.');
  });
});

describe("Edit…: the row's Edits, saved whole", () => {
  const r = shownResult(2, { name: 'Plex', url: 'http://10.0.0.5:32400/', description: 'Films',
    edits: noEdits({ colour: '#112233', size: 'large', openMode: 'sametab', awayUrl: 'https://plex.example.com/', icon: 'app:plex' }) });
  it('opens with the name and address shown and its saved fields over what HOPS found', () => {
    const e = rowEntry(r, 'My Plex', 'http://10.0.0.5:32400/web') as unknown as Record<string, unknown>;
    expect(e).toMatchObject({ kind: 'link', name: 'My Plex', link: { url: 'http://10.0.0.5:32400/web' }, description: 'Films', color: '#112233', size: 'large' });
  });
  it("Save gives its fields as Edits, marked edited, the icon and link settings as the dialog has them", () => {
    const entry = { ...rowEntry(r, 'My Plex', 'http://10.0.0.5:32400/'), description: 'All the films', iconBgColor: '#000000', opacity: 0.5 } as TileItem;
    expect(editsFromEntry(r, entry, {})).toEqual({
      ...r.edits, name: 'My Plex', url: '', description: 'All the films', colour: '#112233', iconBacking: '#000000',
      textColour: '', opacity: 0.5, textOpacity: undefined, iconOpacity: undefined, size: 'large', edited: true,
      statusCheck: undefined
    });
    expect(editsFromEntry(r, entry, { size: 'small' }).size).toBe('small');
  });
  it("a description emptied stays empty when Edit… opens again; one left as HOPS found it is saved as none", () => {
    const entry = rowEntry(r, 'Plex', r.url);
    for (const emptied of [{ ...entry, description: '' }, { ...entry, description: undefined }] as TileItem[]) {
      const edits = editsFromEntry(r, emptied, {});
      expect(edits.description).toBe('');
      expect(rowEntry({ ...r, edits }, 'Plex', r.url).description).toBe('');
    }
    expect(editsFromEntry(r, entry, {}).description).toBeUndefined();
  });
  it("a name or address the same as HOPS's is saved as none (HOPS's), anything else as typed", () => {
    expect(rowEdits(r, 'Plex', 'http://10.0.0.5:32400/')).toMatchObject({ name: '', url: '' });
    expect(rowEdits(r, 'Films', 'http://10.0.0.5:32400/web')).toMatchObject({ name: 'Films', url: 'http://10.0.0.5:32400/web', awayUrl: 'https://plex.example.com/' });
  });
});

// Phase 3.7b b17: Edit… offers a row's icon as a pointer ("page": the site's own) and the tile's own link settings
// (how it opens, its away address, its status check with a wait up to 120 seconds, its words and codes), saved whole.
describe("Edit…: the row's icon and link settings", () => {
  const checked = shownResult(3, { name: 'Grafana', url: 'http://10.0.0.7:3000/', icon: 'app:grafana',
    edits: noEdits({ openMode: 'iframe', awayUrl: 'https://grafana.example.com/', statusCheck: true, checkTimeoutSeconds: 120,
      checkMustContain: 'Grafana', upCodes: [{ from: 200, to: 299 }, { from: 401, to: 401 }] }) });

  it("opens with the row's link settings as the tile's own", () => {
    expect(rowEntry(checked, 'Grafana', 'http://10.0.0.7:3000/').link).toEqual({
      url: 'http://10.0.0.7:3000/', awayUrl: 'https://grafana.example.com/', openMode: 'iframe', statusCheck: true,
      timeoutSeconds: 120, mustContain: 'Grafana', upCodes: [{ from: 200, to: 299 }, { from: 401, to: 401 }]
    });
    expect(rowEntry(shownResult(4), 'svc-4', 'http://10.0.0.5:80/r4').link).toEqual({ url: 'http://10.0.0.5:80/r4', statusCheck: false });
  });

  it('Save sends every link setting the dialog holds', () => {
    const entry = rowEntry(checked, 'Grafana', 'http://10.0.0.7:3000/');
    entry.link = { url: 'http://10.0.0.7:3000/', openMode: 'sametab', awayUrl: 'https://g.example.com/', statusCheck: true, timeoutSeconds: 60, mustContain: 'Login', upCodes: [{ from: 200, to: 204 }] };
    expect(editsFromEntry(checked, entry, {})).toMatchObject({
      openMode: 'sametab', awayUrl: 'https://g.example.com/', statusCheck: true, checkTimeoutSeconds: 60,
      checkMustContain: 'Login', upCodes: [{ from: 200, to: 204 }], edited: true
    });
  });

  it('a check switched Off is saved Off, keeping its wait, words and codes (as a tile keeps them); none set stays none', () => {
    const entry = rowEntry(checked, 'Grafana', 'http://10.0.0.7:3000/');
    entry.link = { ...entry.link!, statusCheck: false };
    expect(editsFromEntry(checked, entry, {})).toMatchObject({ statusCheck: false, checkTimeoutSeconds: 120, checkMustContain: 'Grafana' });
    const plain = shownResult(4);
    expect(editsFromEntry(plain, rowEntry(plain, 'svc-4', plain.url), {})).toMatchObject({
      statusCheck: undefined, openMode: undefined, awayUrl: '', checkTimeoutSeconds: 0, checkMustContain: '', upCodes: []
    });
  });

  it("opens with the icon the tile will get: Edit…'s choice, else HOPS's, else the page's own, else none", () => {
    expect(rowEntry(shownResult(1, { icon: 'app:plex', edits: noEdits({ icon: 'yours:7' }) }), 'a', 'b').icon).toBe('yours:7');
    expect(rowEntry(shownResult(1, { icon: 'app:plex', pageIconUrl: 'http://x/f.ico' }), 'a', 'b').icon).toBe('app:plex');
    expect(rowEntry(shownResult(1, { pageIconUrl: 'http://x/f.ico' }), 'a', 'b').icon).toBe('page');
    expect(rowEntry(shownResult(1, { pageIconHeld: true }), 'a', 'b').icon).toBe('page');
    expect(rowEntry(shownResult(1), 'a', 'b').icon).toBeUndefined();
  });

  it("an icon left as it opened stays as the row had it (HOPS's stays HOPS's); another is saved as its pointer", () => {
    const found = shownResult(1, { icon: 'app:plex', pageIconUrl: 'http://x/f.ico' });
    const entry = rowEntry(found, 'a', found.url);
    expect(editsFromEntry(found, entry, {}).icon).toBe('');
    for (const p of ['page', 'none', 'yours:9', 'mdi:server']) expect(editsFromEntry(found, { ...entry, icon: p }, {}).icon).toBe(p);
    const chosen = shownResult(1, { icon: 'app:plex', edits: noEdits({ icon: 'page' }) });
    expect(editsFromEntry(chosen, rowEntry(chosen, 'a', chosen.url), {}).icon).toBe('page');
    expect(editsFromEntry(chosen, { ...rowEntry(chosen, 'a', chosen.url), icon: 'app:plex' }, {}).icon).toBe('app:plex');
  });

  it("an icon cleared in Edit… is HOPS's own for the row: the one it found, else the page's own, else none", () => {
    expect(rowHopsPointer(shownResult(1, { icon: 'app:plex', pageIconUrl: 'http://x/f.ico', edits: noEdits({ icon: 'yours:7' }) }))).toBe('app:plex');
    expect(rowHopsPointer(shownResult(1, { pageIconUrl: 'http://x/f.ico', edits: noEdits({ icon: 'yours:7' }) }))).toBe('page');
    expect(rowHopsPointer(shownResult(1, { pageIconHeld: true }))).toBe('page');
    expect(rowHopsPointer(shownResult(1, { edits: noEdits({ icon: 'none' }) }))).toBe('');
    // Saved as it shows: HOPS's own icon while nothing else was chosen, else that icon's pointer.
    const found = shownResult(1, { icon: 'app:plex' });
    expect(editsFromEntry(found, { ...rowEntry(found, 'a', found.url), icon: rowHopsPointer(found) }, {}).icon).toBe('');
  });

  it("the page's own icon is offered from HOPS's held copy, else with words saying why none shows (never the site's address)", () => {
    expect(rowPageIcon(shownResult(5))).toBeUndefined();
    expect(rowPageIcon(shownResult(5, { pageIconUrl: 'http://10.0.0.5/favicon.ico', pageIconHeld: true }))).toEqual({
      address: '/api/discovery/scan/results/5/page-icon', notShown: `${SITE_ICON_NOT_HELD}.`, notLoaded: `${SITE_ICON_NOT_LOADED}.`
    });
    const notHeld = rowPageIcon(shownResult(5, { pageIconUrl: 'http://10.0.0.5/favicon.ico' }))!;
    expect(notHeld.address).toBeUndefined();
    expect(JSON.stringify(notHeld)).not.toContain('favicon.ico');
  });
});
