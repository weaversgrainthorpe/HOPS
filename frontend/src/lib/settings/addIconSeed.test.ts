import { describe, it, expect, vi, afterEach } from 'vitest';
import { fingerprintSeedFromResult, resolveKnown, knownLink, LOOKUP_FAILED } from './addIconSeed';
import type { DiscoveryResult } from '$lib/utils/api';

const result = (over: Partial<DiscoveryResult> = {}): DiscoveryResult => ({
  id: 'r1', scanId: 's1', host: '10.0.0.5', port: 8080, detectorId: '', confidence: 'low',
  category: 'network', suggestedName: 'Pi-hole', suggestedUrl: 'http://10.0.0.5:8080',
  curateState: 'pending', createdAt: '2026-11-04T00:00:00Z',
  rawFingerprint: { favicon_mmh3: -1234, favicon_data_url: 'data:image/png;base64,AAAA' },
  ...over
} as DiscoveryResult);

afterEach(() => vi.unstubAllGlobals());

describe('fingerprintSeedFromResult', () => {
  it('seeds hash, name, category, hint and favicon', () => {
    expect(fingerprintSeedFromResult(result())).toEqual({
      hash: -1234, name: 'Pi-hole', category: 'network', hint: '10.0.0.5:8080',
      faviconDataUrl: 'data:image/png;base64,AAAA'
    });
  });
  it('falls back to the detector name when there is no suggested name', () => {
    expect(fingerprintSeedFromResult(result({ suggestedName: '', detectorId: 'grafana' }))?.name).toBe('grafana');
  });
  it('returns null without an integer hash', () => {
    expect(fingerprintSeedFromResult(result({ rawFingerprint: {} }))).toBeNull();
    expect(fingerprintSeedFromResult(result({ rawFingerprint: { favicon_mmh3: 1.5 } }))).toBeNull();
    expect(fingerprintSeedFromResult(result({ rawFingerprint: { favicon_mmh3: '12' } }))).toBeNull();
    expect(fingerprintSeedFromResult(result({ rawFingerprint: undefined }))).toBeNull();
  });
  it('gives an empty favicon when the scan has none', () => {
    expect(fingerprintSeedFromResult(result({ rawFingerprint: { favicon_mmh3: 7 } }))?.faviconDataUrl).toBe('');
  });
});

describe('resolveKnown', () => {
  it('is unknown on 404', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"not found"}', { status: 404 })));
    expect(await resolveKnown(5)).toEqual({ known: false });
  });
  it('reports an admin or built-in entry', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ hash: 5, name: 'Mine', source: 'added' }), { status: 200 })));
    expect(await resolveKnown(5)).toEqual({ known: true, name: 'Mine', source: 'added' });
  });
  it('reports a detector claim', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ source: 'detector', name: 'Grafana', detectorId: 'grafana' }), { status: 200 })));
    expect(await resolveKnown(5)).toEqual({ known: true, name: 'Grafana', source: 'detector' });
  });
  it('throws the lookup-failed message on a server error', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('boom', { status: 500 })));
    await expect(resolveKnown(5)).rejects.toThrow(LOOKUP_FAILED);
  });
  it('throws the lookup-failed message when the request cannot be made', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
    await expect(resolveKnown(5)).rejects.toThrow(LOOKUP_FAILED);
  });
});

describe('knownLink', () => {
  it('links an entry to the fingerprints page filtered by hash', () => {
    expect(knownLink(-9, 'added')).toBe('/settings/discovery/fingerprints?hash=-9');
    expect(knownLink(-9, 'builtin')).toBe('/settings/discovery/fingerprints?hash=-9');
  });
  it('links a detector claim to Manage detectors', () => {
    expect(knownLink(-9, 'detector')).toBe('/settings/discovery/detectors');
  });
});

describe('copy', () => {
  it('uses the specified failure text', () => {
    expect(LOOKUP_FAILED).toBe('Could not check whether this icon is already known');
  });
});

import { dataUrlToFile } from './addIconSeed';
describe('dataUrlToFile', () => {
  it('decodes a base64 data URL to a typed file', async () => {
    const f = dataUrlToFile('data:image/png;base64,AAEC', 'x');
    expect(f.type).toBe('image/png');
    expect(f.name).toBe('x.png');
    expect(Array.from(new Uint8Array(await f.arrayBuffer()))).toEqual([0, 1, 2]);
  });
  it('refuses a malformed data URL with a reason', () => {
    expect(() => dataUrlToFile('nope', 'x')).toThrow(/could not be read/);
  });
});

import { resolveKnownCached, invalidateKnown, isAcceptedImageType, MAX_IN_FLIGHT } from './addIconSeed';
describe('resolveKnownCached', () => {
  it('asks once per distinct hash and never exceeds the in-flight cap', async () => {
    invalidateKnown();
    let live = 0, peak = 0;
    const f = vi.fn(async () => { live++; peak = Math.max(peak, live); await new Promise((r) => setTimeout(r, 5)); live--; return new Response('{}', { status: 404 }); });
    vi.stubGlobal('fetch', f);
    const hashes = [1, 2, 3, 1, 2, 3, 1, 2, 3, 1];
    await Promise.all(hashes.map((h) => resolveKnownCached(h)));
    expect(f).toHaveBeenCalledTimes(3);
    expect(peak).toBeLessThanOrEqual(MAX_IN_FLIGHT);
  });
  it('does not keep a failed lookup', async () => {
    invalidateKnown();
    const f = vi.fn().mockRejectedValueOnce(new TypeError('x')).mockResolvedValue(new Response('{}', { status: 404 }));
    vi.stubGlobal('fetch', f);
    await expect(resolveKnownCached(9)).rejects.toThrow(LOOKUP_FAILED);
    await expect(resolveKnownCached(9)).resolves.toEqual({ known: false });
  });
});
describe('isAcceptedImageType', () => {
  it('rejects x-icon and accepts png', () => {
    expect(isAcceptedImageType('image/x-icon')).toBe(false);
    expect(isAcceptedImageType('image/png')).toBe(true);
  });
});
