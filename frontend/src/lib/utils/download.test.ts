import { describe, it, expect, vi, afterEach } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { downloadBlob, downloadName, backupDownloadName, damagedCopyDownloadName, leftoverBackupDownloadName, oldFileDownloadName, oldPictureDownload, REVOKE_AFTER_MS } from './download';
import { setHopsTimeZone, backupTime } from './dateTime';
import nameCases from '../../../../backend/internal/hopstime/testdata/download_name_cases.json';

afterEach(() => vi.useRealTimers());

describe('downloadBlob (rulebook 57, audit D12)', () => {
  it('clicks a link to the blob and revokes its URL only well after the click', () => {
    vi.useFakeTimers();
    const create = vi.fn(() => 'blob:x');
    const revoke = vi.fn();
    Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke });
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    downloadBlob(new Blob(['a']), 'hops-x-2026-11-18.txt');
    expect(click).toHaveBeenCalledOnce();
    expect(revoke).not.toHaveBeenCalled();
    vi.advanceTimersByTime(REVOKE_AFTER_MS);
    expect(revoke).toHaveBeenCalledWith('blob:x');
    expect(document.querySelector('a[download]')).toBeNull();
  });

  it('names files hops-<what>-<date>.<ext>, with the time where asked', () => {
    const now = new Date('2026-11-18T14:03:05Z');
    expect(downloadName('discovery results', 'csv', { now })).toBe('hops-discovery-results-2026-11-18.csv');
    expect(downloadName('QR Home!', 'svg', { now })).toBe('hops-qr-home-2026-11-18.svg');
    expect(downloadName('log', 'txt', { now, time: true })).toBe('hops-log-2026-11-18-140305.txt'); // the HOPS time zone (UTC here), no zone letter
    expect(downloadName('Дом', 'json', { now, fallback: 'dashboard' })).toBe('hops-dashboard-2026-11-18.json');
  });

  // Owner 2026-12-05: "HOPS's time zone, as on screen". The server's twin, hopstime.DownloadName, runs the same cases.
  it('names every download as the server does, in the HOPS time zone (the shared cases)', () => {
    expect(nameCases.cases.length).toBeGreaterThan(5);
    try {
      for (const c of nameCases.cases as { what: string; ext: string; at: string; zone: string; time: boolean; fallback?: string; name: string }[]) {
        setHopsTimeZone(c.zone);
        expect(downloadName(c.what, c.ext, { now: new Date(c.at), time: c.time, fallback: c.fallback }), `${c.what} ${c.at} ${c.zone}`).toBe(c.name);
      }
    } finally {
      setHopsTimeZone('UTC');
    }
  });

  // Owner 2026-12-10 (review 3.6e-h J1, "a"): the one exception, an old icon or background is named after its picture's
  // name when HOPS knows it, else keeps its own file name; the server's twin, hopstime.OldPictureDownload, runs the same cases.
  it("names an old picture after its picture's name, as the server does (the shared cases)", () => {
    const cases = (nameCases as unknown as { oldPictureCases: { pictureName: string; name: string; ext: string; download: string }[] }).oldPictureCases;
    expect(cases.length).toBeGreaterThan(19);
    for (const c of cases) expect(oldPictureDownload(c.pictureName, c.name, c.ext), `${c.pictureName} ${c.name}`).toBe(c.download);
    expect(oldFileDownloadName({ name: '3fa9c0e1d2b34f5a6b7c8d9e0f1a2b3c.png', ext: 'png', pictureName: 'Router' })).toBe('Router.png');
    expect(oldFileDownloadName({ name: '3fa9c0e1d2b34f5a6b7c8d9e0f1a2b3c.png', ext: 'png' })).toBe('3fa9c0e1d2b34f5a6b7c8d9e0f1a2b3c.png');
  });

  it("a backup's download carries its made time to the second, as its row shows it", () => {
    try {
      setHopsTimeZone('Europe/London');
      expect(backupDownloadName('2026-07-05T06:23:11.480Z')).toBe('hops-backup-2026-07-05-072311.zip');
      expect(backupTime('2026-07-05T06:23:11.480Z', 'named')).toBe('5 Jul 2026, 07:23:11');
      expect(damagedCopyDownloadName('2026-07-05T06:23:11Z', false)).toBe('hops-damaged-copy-2026-07-05-072311.zip');
      expect(damagedCopyDownloadName('2026-07-05T06:23:11Z', true)).toBe('hops-damaged-copy-as-it-is-2026-07-05-072311.zip');
      expect(damagedCopyDownloadName('2026-07-05T06:23:11Z', false, true)).toBe('hops-restore-that-failed-2026-07-05-072311.zip');
      expect(leftoverBackupDownloadName('hops-backup-2026-07-05_06-23-11Z-by-you.db.gz', '2026-07-05T06:23:11Z')).toBe('hops-backup-file-2026-07-05-072311.db.gz');
    } finally {
      setHopsTimeZone('UTC');
    }
  });

  it('is the only place that makes an object URL', () => {
    const SRC = resolve(process.cwd(), 'src');
    const walk = (d: string): string[] =>
      readdirSync(d).flatMap((f) => {
        const p = join(d, f);
        if (f === 'node_modules') return [];
        return statSync(p).isDirectory() ? walk(p) : /\.(svelte|ts)$/.test(f) && !/\.test\.ts$/.test(f) ? [p] : [];
      });
    const bad = walk(SRC).filter((f) => /createObjectURL/.test(readFileSync(f, 'utf8'))).map((f) => relative(SRC, f));
    expect(bad.sort()).toEqual(['lib/utils/download.ts']);
  });
});
