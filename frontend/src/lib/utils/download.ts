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

/**
 * A backup file HOPS has no details of, downloaded as it is (to add it back with Add a backup from a file): named
 * with its saved date, keeping its own ending (.db.gz or .db). The server names it the same way.
 */
export function leftoverBackupDownloadName(fileName: string, savedAt: string | undefined): string {
  const dot = fileName.indexOf('.');
  return downloadName('backup file', dot >= 0 ? fileName.slice(dot + 1) : 'db', { time: true, now: toMoment(savedAt) ?? undefined });
}

/**
 * THE one exception to downloadName (owner, 2026-12-10, review 3.6e-g H1 "a and a", moved to the picture's name by review
 * 3.6e-h J1 "a"): an old icon or background downloaded from Settings › Backups › Old files HOPS no longer uses is named
 * after its picture's name, when HOPS still knows it (pictureName: "Router" → "Router.png"), so Upload icons or Upload
 * backgrounds, which name a picture from its file's name, name it as it was. Every released HOPS saved an uploaded
 * picture under a code, its name only in the database. The name keeps its letters and case; each character a file name
 * can't hold (/ \ : * ? " < > | and control characters) becomes a space, spaces run together, and spaces and dots go
 * from both ends. A name with nothing left, or no name (''), keeps the file's own name (`name`). The ending is the
 * file's own when it is its picture kind's (`ext`), else `ext`, so the upload accepts it. Nothing else HOPS offers is
 * named this way. Twin of the server's hopstime.OldPictureDownload; shared cases:
 * backend/internal/hopstime/testdata/download_name_cases.json (oldPictureCases).
 */
export function oldPictureDownload(pictureName: string, name: string, ext: string): string {
  const own = ownName(name, ext);
  // eslint-disable-next-line no-control-regex -- control characters are exactly what a file name can't hold
  const stem = pictureName.replace(/[\u0000-\u001f\u007f-\u009f/\\:*?"<>|\s]+/g, ' ').replace(/^[. ]+|[. ]+$/g, '');
  return stem ? stem + own.slice(own.lastIndexOf('.')) : own;
}

/** An old file's own name, with its picture kind's ending added only when its name ends with another or none (H1). */
function ownName(name: string, ext: string): string {
  const dot = name.lastIndexOf('.');
  if (dot >= 0) {
    const end = name.slice(dot + 1).toLowerCase();
    if (end === ext || (ext === 'jpg' && end === 'jpeg')) return name;
  }
  return `${name}.${ext}`;
}

/** An old picture's download (review 3.6e fixes G9, H1; 3.6e-h J1): named after its picture where HOPS knows the name
 *  (oldPictureDownload). The server names it the same way. */
export function oldFileDownloadName(f: { name: string; ext?: string; pictureName?: string }): string {
  return oldPictureDownload(f.pictureName ?? '', f.name, f.ext || 'bin');
}

/** A damaged copy's download (as it is: with what the damage stopped HOPS taking out), named with when it was kept. */
export function damagedCopyDownloadName(createdAt: string, asItIs: boolean, restoreFailed = false): string {
  const what = restoreFailed ? 'restore that failed' : 'damaged copy';
  return downloadName(asItIs ? `${what} as it is` : what, 'zip', { time: true, now: toMoment(createdAt) ?? undefined });
}
