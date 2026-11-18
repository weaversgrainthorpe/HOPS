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

const pad = (n: number) => String(n).padStart(2, '0');

/**
 * THE downloaded file's name: hops-<what>-<date>.<ext> (2026-11-18), with the time after the date
 * (-140305) where several a day are likely (a log). `what` is made safe for a file name.
 */
export function downloadName(what: string, ext: string, opts: { time?: boolean; now?: Date; fallback?: string } = {}): string {
  const now = opts.now ?? new Date();
  const slug = (t: string) => t.toLowerCase().replace(/\s+/g, '-').replace(/[^a-z0-9-]/g, '').replace(/-+/g, '-').replace(/^-|-$/g, '');
  // A name with no letters or digits HOPS can use ("Дом") gets the kind of thing instead ("dashboard").
  const safe = slug(what) || slug(opts.fallback ?? '') || 'file';
  const day = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
  const time = opts.time ? `-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}` : '';
  return `hops-${safe}-${day}${time}.${ext}`;
}
