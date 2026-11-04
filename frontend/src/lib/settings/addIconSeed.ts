import { lookupFingerprint, type DiscoveryResult } from '$lib/utils/api';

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
