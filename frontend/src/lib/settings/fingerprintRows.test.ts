import { describe, it, expect } from 'vitest';
import { filterFingerprints } from './fingerprintRows';
import type { Fingerprint } from '$lib/utils/api';

const fp = (over: Partial<Fingerprint>): Fingerprint => ({
  hash: 1, name: 'Thing', category: 'other', icon: 'mdi:x', source: 'added', enabled: true, ...over
});
const rows = [
  fp({ hash: -1338575550, name: 'Pi-hole', category: 'network', source: 'added' }),
  fp({ hash: 1866999254, name: 'Jellyfin', category: 'media', source: 'imported' }),
  fp({ hash: 55, name: 'Builtin app', category: 'network', source: 'builtin' })
];

describe('filterFingerprints', () => {
  it('returns everything for an empty query and source all', () => {
    expect(filterFingerprints(rows, '', 'all')).toHaveLength(3);
  });
  it('matches the name, case-insensitively', () => {
    expect(filterFingerprints(rows, 'PI-HOLE', 'all').map((r) => r.name)).toEqual(['Pi-hole']);
  });
  it('matches the hash as text', () => {
    expect(filterFingerprints(rows, '1866999254', 'all').map((r) => r.name)).toEqual(['Jellyfin']);
    expect(filterFingerprints(rows, '-1338', 'all').map((r) => r.name)).toEqual(['Pi-hole']);
  });
  it('matches the category slug and its label', () => {
    expect(filterFingerprints(rows, 'media', 'all')).toHaveLength(1);
    expect(filterFingerprints(rows, 'network', 'all')).toHaveLength(2);
  });
  it('filters by source', () => {
    expect(filterFingerprints(rows, '', 'builtin').map((r) => r.name)).toEqual(['Builtin app']);
    expect(filterFingerprints(rows, '', 'imported').map((r) => r.name)).toEqual(['Jellyfin']);
    expect(filterFingerprints(rows, '', 'added').map((r) => r.name)).toEqual(['Pi-hole']);
  });
  it('combines query and source', () => {
    expect(filterFingerprints(rows, 'network', 'added').map((r) => r.name)).toEqual(['Pi-hole']);
  });
});
