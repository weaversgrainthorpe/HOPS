import { describe, it, expect } from 'vitest';
import { titleSignature } from './discoveryRowTile';

// Task 114 (M7): Create detector seeds a title signature only from a real page title, never from a
// name HOPS made from the host or address ("nas (port 8080)"), which no page title contains.
describe('titleSignature', () => {
  it('a real page title is the signature', () => {
    expect(titleSignature({ suggestedName: 'Grafana', rawFingerprint: { nameSource: 'title' } })).toEqual(['Grafana']);
  });
  it('a name made from the host, the address, or unknown (older rows) is none', () => {
    expect(titleSignature({ suggestedName: 'nas (port 8080)', rawFingerprint: { nameSource: 'host' } })).toEqual([]);
    expect(titleSignature({ suggestedName: '10.0.0.5 (port 80)', rawFingerprint: { nameSource: 'address' } })).toEqual([]);
    expect(titleSignature({ suggestedName: 'Nas', rawFingerprint: {} })).toEqual([]);
  });
});
