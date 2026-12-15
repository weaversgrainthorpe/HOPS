import { describe, it, expect } from 'vitest';
import { statusTitle } from './statusTitle';

describe("a tile badge's tooltip", () => {
  it('says an answer, with its reason', () => {
    expect(statusTitle({ status: 'down', detail: 'nothing answered at this address (connection refused)' }, 'Off')).toBe(
      'Offline: nothing answered at this address (connection refused)'
    );
    expect(statusTitle({ status: 'error', detail: 'Not checked: HOPS never contacts this kind of address, for safety.' }, 'Off')).toBe(
      'Not checked: HOPS never contacts this kind of address, for safety.'
    );
  });

  it('a tile not checked says why when HOPS says, else Not checked yet', () => {
    expect(statusTitle({ status: 'unknown', detail: "Not checked: HOPS doesn't check this tile's address." }, 'Off')).toBe(
      "Not checked: HOPS doesn't check this tile's address."
    );
    expect(statusTitle({ status: 'unknown' }, 'Off')).toBe('Not checked yet');
  });
});
