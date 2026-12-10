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
 * THE one exception to downloadName (owner, 2026-12-10, review 3.6e-g H1: "a and a"): an old picture downloaded from
 * Settings › Backups › Old files HOPS no longer uses keeps its own file name ("router.png"), so Upload icons or Upload
 * backgrounds, which name a picture from its file's name, name it as it was. Only its picture kind's ending (`ext`) is
 * added when its name ends with another or none, so the upload accepts it. Nothing else HOPS offers is named this way.
 * Twin of the server's hopstime.OwnNameDownload; shared cases: backend/internal/hopstime/testdata/download_name_cases.json
 * (ownNameCases).
 */
export function ownNameDownload(name: string, ext: string): string {
  const dot = name.lastIndexOf('.');
  if (dot >= 0) {
    const end = name.slice(dot + 1).toLowerCase();
    if (end === ext || (ext === 'jpg' && end === 'jpeg')) return name;
  }
  return `${name}.${ext}`;
}

/** An old picture's download (review 3.6e fixes G9, H1): its own name (ownNameDownload). The server names it the same way. */
export function oldFileDownloadName(f: { name: string; ext?: string }): string {
  return ownNameDownload(f.name, f.ext || 'bin');
}

export function damagedCopyDownloadName(createdAt: string, asItIs: boolean, restoreFailed = false): string {
  const what = restoreFailed ? 'restore that failed' : 'damaged copy';
  return downloadName(asItIs ? `${what} as it is` : what, 'zip', { time: true, now: toMoment(createdAt) ?? undefined });
}
