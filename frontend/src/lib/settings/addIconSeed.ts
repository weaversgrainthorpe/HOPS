import { lookupFingerprint, type DiscoveryResult } from '$lib/utils/api';
import { ICON_UPLOAD_TYPES } from '$lib/icons/iconManage';

export const LOOKUP_FAILED = 'Could not check whether this icon is already known';

export interface FingerprintSeed {
  hash: number;
  name: string;
  category: string;
  hint: string;
  faviconDataUrl: string;
}

/** A scan result as a prefilled Add fingerprint form; null when the scan captured no favicon hash. */
export function fingerprintSeedFromResult(r: DiscoveryResult): FingerprintSeed | null {
  const fp = (r.rawFingerprint ?? {}) as Record<string, unknown>;
  const h = fp.favicon_mmh3;
  if (typeof h !== 'number' || !Number.isInteger(h)) return null;
  return {
    hash: h,
    name: r.suggestedName || r.detectorId || '',
    category: String(r.category ?? 'other'),
    hint: `${r.host}:${r.port}`,
    faviconDataUrl: typeof fp.favicon_data_url === 'string' ? fp.favicon_data_url : ''
  };
}

export type KnownResolution = { known: false } | { known: true; name: string; source: string };

/** Asks the server whether a hash is already claimed. A failed request rejects (never "unknown"). */
export async function resolveKnown(hash: number): Promise<KnownResolution> {
  let claim;
  try {
    claim = await lookupFingerprint(hash);
  } catch {
    throw new Error(LOOKUP_FAILED);
  }
  if (!claim) return { known: false };
  return { known: true, name: claim.name, source: claim.source };
}

/** Where "Known as <name>" leads: the list filtered to the hash, or Manage detectors for a detector claim. */
export function knownLink(hash: number, source: string): string {
  return source === 'detector' ? '/settings/discovery/detectors' : `/settings/discovery/fingerprints?hash=${hash}`;
}

/** The scan's favicon data URL as an uploadable File. */
export function dataUrlToFile(dataUrl: string, baseName: string): File {
  const m = /^data:([^;,]+)?(;base64)?,(.*)$/s.exec(dataUrl);
  if (!m) throw new Error("The site's icon could not be read");
  const mime = m[1] || 'image/png';
  let bytes: Uint8Array;
  try {
    if (m[2]) {
      const bin = atob(m[3]);
      bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0));
    } else {
      bytes = new TextEncoder().encode(decodeURIComponent(m[3]));
    }
  } catch {
    throw new Error("The site's icon could not be read");
  }
  const ext = mime.includes('svg') ? 'svg' : mime.includes('icon') ? 'ico' : mime.split('/')[1] || 'png';
  return new File([bytes as BlobPart], `${baseName}.${ext}`, { type: mime });
}

// ---- Shared lookup cache: one request per distinct hash, at most MAX_IN_FLIGHT at a time ----

export const MAX_IN_FLIGHT = 4;
const cache = new Map<number, Promise<KnownResolution>>();
const listeners = new Set<() => void>();
let inFlight = 0;
const waiting: Array<() => void> = [];

async function limited<T>(fn: () => Promise<T>): Promise<T> {
  if (inFlight >= MAX_IN_FLIGHT) await new Promise<void>((res) => waiting.push(res));
  inFlight++;
  try {
    return await fn();
  } finally {
    inFlight--;
    waiting.shift()?.();
  }
}

/** resolveKnown, deduped by hash. A failed lookup is not kept, so Try again re-asks. */
export function resolveKnownCached(hash: number): Promise<KnownResolution> {
  let p = cache.get(hash);
  if (!p) {
    p = limited(() => resolveKnown(hash));
    cache.set(hash, p);
    p.catch(() => { if (cache.get(hash) === p) cache.delete(hash); });
  }
  return p;
}

/** Forget what is known about a hash (after a save, or Try again) and tell every row to re-check. */
export function invalidateKnown(hash?: number): void {
  if (hash === undefined) cache.clear(); else cache.delete(hash);
  listeners.forEach((l) => l());
}

export function onKnownInvalidated(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

// ---- Icon upload formats ----

/** Whether the upload endpoint takes this image type as it is (THE list: ICON_UPLOAD_TYPES). */
export function isAcceptedImageType(mime: string): boolean {
  return (ICON_UPLOAD_TYPES as readonly string[]).includes(mime.toLowerCase());
}

export const SITE_ICON_UNUSABLE = "This site's icon can't be used (unsupported image)";

/** The file as something the upload endpoint takes: converted to PNG in the browser when its type is not accepted. */
export async function uploadableIconFile(file: File): Promise<File> {
  if (isAcceptedImageType(file.type)) return file;
  const url = URL.createObjectURL(file);
  try {
    const img = new Image();
    await new Promise<void>((res, rej) => { img.onload = () => res(); img.onerror = () => rej(new Error('the picture could not be read')); img.src = url; });
    const w = img.naturalWidth || 32, h = img.naturalHeight || 32;
    const canvas = document.createElement('canvas');
    canvas.width = w; canvas.height = h;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('no canvas');
    ctx.drawImage(img, 0, 0, w, h);
    const blob = await new Promise<Blob | null>((res) => canvas.toBlob(res, 'image/png'));
    if (!blob) throw new Error('no png');
    return new File([blob], file.name.replace(/\.[^.]+$/, '') + '.png', { type: 'image/png' });
  } catch {
    throw new Error(SITE_ICON_UNUSABLE);
  } finally {
    URL.revokeObjectURL(url);
  }
}
