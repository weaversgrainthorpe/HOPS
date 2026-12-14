import { describe, it, expect, vi, afterEach } from 'vitest';
import { missingAssetsFromHeader, missingAssetsWarning, MISSING_ASSETS_HEADER, IMPORT_WARNING_HEADER, importWarningFromHeader } from './exportResult';
import { exportConfig } from './api';

const header = (list: unknown) => encodeURIComponent(JSON.stringify(list));

describe('an export that left pictures out says so', () => {
  it('no header: nothing missing, no warning', () => {
    expect(missingAssetsFromHeader(null)).toEqual([]);
    expect(missingAssetsWarning([])).toBeNull();
  });

  it('names each picture by its kind and name, in double quotes, and why; never a path', () => {
    const missing = missingAssetsFromHeader(header([
      { list: 'icons', name: 'Plex', reason: 'the file is missing from the data folder' },
      { list: 'backgrounds', name: 'Sea', reason: 'could not be read' }
    ]));
    expect(missingAssetsWarning(missing)).toBe(
      "Exported, but 2 pictures couldn't be read and are not in the file: the icon \"Plex\" (the file is missing from the data folder); the background \"Sea\" (could not be read). Everything else is in the file. To put them in, upload them again on Settings › Icons or Settings › Backgrounds, then export again."
    );
    expect(missingAssetsWarning(missing.slice(0, 1))).toMatch(/^Exported, but 1 picture couldn't be read and is not in the file/);
  });

  it('says what to do, naming only the Settings page the missing pictures are on', () => {
    const icon = { list: 'icons' as const, name: 'Plex', reason: 'could not be read' };
    const bg = { list: 'backgrounds' as const, name: 'Sea', reason: 'could not be read' };
    expect(missingAssetsWarning([icon])).toMatch(/Everything else is in the file\. To put it in, upload it again on Settings › Icons, then export again\.$/);
    expect(missingAssetsWarning([icon, { ...icon, name: 'Films' }])).toMatch(/To put them in, upload them again on Settings › Icons, then export again\.$/);
    expect(missingAssetsWarning([bg])).toMatch(/To put it in, upload it again on Settings › Backgrounds, then export again\.$/);
    expect(missingAssetsWarning([{ list: null, name: null, reason: 'x' }])).toMatch(/upload it again on Settings › Icons or Settings › Backgrounds, then export again\.$/);
  });

  it('an unreadable header is a warning too, never "nothing missing"', () => {
    expect(missingAssetsWarning(missingAssetsFromHeader('%E0%A4%A'))).toMatch(/couldn't be read/);
  });
});

describe('exportConfig reads the missing-pictures header', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('returns the file and what it left out', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', {
      status: 200,
      headers: { [MISSING_ASSETS_HEADER]: header([{ list: 'icons', name: 'Gone', reason: 'could not be read' }]) }
    })));
    const { blob, missing } = await exportConfig('d1');
    expect(await blob.text()).toBe('{}');
    expect(missing).toEqual([{ list: 'icons', name: 'Gone', reason: 'could not be read' }]);
  });

  it('returns why the file could not be imported back, or null when it can', async () => {
    const why = 'This export is 60 MB, bigger than the largest file HOPS imports (50 MB). Use Settings › Backups.';
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 200, headers: { [IMPORT_WARNING_HEADER]: encodeURIComponent(why) } })));
    expect((await exportConfig('all-dashboards')).importWarning).toBe(why);
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 200 })));
    expect((await exportConfig('all-dashboards')).importWarning).toBeNull();
  });

  it('asks for JSON only: one dashboard by its id, or every dashboard', async () => {
    const fetch = vi.fn(async () => new Response('{}', { status: 200 }));
    vi.stubGlobal('fetch', fetch);
    await exportConfig('a b');
    await exportConfig('all-dashboards');
    expect(fetch.mock.calls.map((c) => String((c as unknown[])[0]))).toEqual(['/api/config/export?dashboardId=a%20b', '/api/config/export?scope=dashboards']);
  });

  it('a garbled import warning still warns', () => {
    expect(importWarningFromHeader('%E0%A4%A')).toMatch(/may not be able to import this file back/);
  });
});
