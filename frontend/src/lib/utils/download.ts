import { fileDateStamp, toMoment } from './dateTime';
/**
 * THE file download from the browser (UI rulebook 57, same-job audit D12): a Blob saved under a name.
 * The object URL is revoked only well after the click, never straight away: some browsers would
 * otherwise cancel the download before it has started.
 */
export const REVOKE_AFTER_MS = 60_000;

export function downloadBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  a.style.display = 'none';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), REVOKE_AFTER_MS);
}

/**
 * THE downloaded file's name: hops-<what>-<date>.<ext> (2026-11-18), with the time after the date
 * (-140305) where several a day are likely (a log, a backup), in the HOPS time zone as the screen shows it, with no
 * zone letter (owner, 2026-12-05). `what` is made safe for a file name. Every download HOPS offers is named by it.
 * Twin of the server's hopstime.DownloadName (backend/internal/hopstime/download.go), which names the downloads the
 * server sends; shared cases: backend/internal/hopstime/testdata/download_name_cases.json.
 */
export function downloadName(what: string, ext: string, opts: { time?: boolean; now?: Date; fallback?: string } = {}): string {
  const now = opts.now ?? new Date();
  const slug = (t: string) => t.toLowerCase().replace(/\s+/g, '-').replace(/[^a-z0-9-]/g, '').replace(/-+/g, '-').replace(/^-|-$/g, '');
  // A name with no letters or digits HOPS can use ("Дом") gets the kind of thing instead ("dashboard").
  const safe = slug(what) || slug(opts.fallback ?? '') || 'file';
  return `hops-${safe}-${fileDateStamp(now, opts.time)}.${ext}`;
}

/**
 * A backup's download: named with the moment it was made, to the second, so the file matches its row on Settings ›
 * Backups ("hops-backup-2026-12-05-062311.zip" beside "5 Dec 2026, 06:23:11"). The server names it the same way.
 */
export function backupDownloadName(createdAt: string): string {
  return downloadName('backup', 'zip', { time: true, now: toMoment(createdAt) ?? undefined });
}

/** A damaged copy's download (as it is: with what the damage stopped HOPS taking out), named with when it was kept. */
/**
 * A backup file HOPS has no details of, downloaded as it is (to add it back with Add a backup from a file): named
 * with its saved date, keeping its own ending (.db.gz or .db). The server names it the same way.
 */
export function leftoverBackupDownloadName(fileName: string, savedAt: string | undefined): string {
  const dot = fileName.indexOf('.');
  return downloadName('backup file', dot >= 0 ? fileName.slice(dot + 1) : 'db', { time: true, now: toMoment(savedAt) ?? undefined });
}

/**
 * An old picture's download (review 3.6e fixes G9): named by its own name, with today's date and its picture kind's
 * ending, so the downloaded file is easy to find for Upload icons or Upload backgrounds. The server names it the same way.
 */
export function oldFileDownloadName(f: { name: string; ext?: string; picture?: string }): string {
  const dot = f.name.lastIndexOf('.');
  return downloadName(dot > 0 ? f.name.slice(0, dot) : f.name, f.ext || 'bin', { fallback: f.picture });
}

export function damagedCopyDownloadName(createdAt: string, asItIs: boolean, restoreFailed = false): string {
  const what = restoreFailed ? 'restore that failed' : 'damaged copy';
  return downloadName(asItIs ? `${what} as it is` : what, 'zip', { time: true, now: toMoment(createdAt) ?? undefined });
}
