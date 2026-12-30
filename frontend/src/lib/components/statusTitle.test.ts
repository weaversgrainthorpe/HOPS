import { describe, it, expect } from 'vitest';
import { statusTitle } from './statusTitle';
import { NOT_CHECKED_LEAD } from '#lib/generated/lists.ts';

describe("a tile badge's tooltip", () => {
  it('says an answer, with its reason', () => {
    expect(statusTitle({ status: 'down', detail: 'nothing answered at this address (connection refused)' }, 'Off')).toBe(
      'Offline: nothing answered at this address (connection refused)'
    );
    expect(statusTitle({ status: 'error', detail: 'Not checked: HOPS never contacts this kind of address, for safety.' }, 'Off')).toBe(
      'Not checked: HOPS never contacts this kind of address, for safety.'
    );
  });

  // Task 4.3 (R28): the sentence that stands alone is known by the server's own lead (status.NotCheckedLead), one copy.
  it('a sentence starting with the server\'s "Not checked" lead stands alone', () => {
    expect(NOT_CHECKED_LEAD).toBe('Not checked:');
    const said = `${NOT_CHECKED_LEAD} this tile's address isn't valid. Edit the tile and check its address.`;
    expect(statusTitle({ status: 'error', detail: said }, 'Off')).toBe(said);
  });

  // b4w B2: a reason that starts with HOPS's name is a reason like any other, after the badge's word; only a
  // "Not checked: …" sentence stands alone.
  it('a reason starting with "HOPS" follows the badge word', () => {
    expect(statusTitle({ status: 'down', detail: "HOPS can't reach that address from the computer it runs on" }, 'Off')).toBe(
      "Offline: HOPS can't reach that address from the computer it runs on"
    );
  });

  it('a tile not checked says why when HOPS says, else Not checked yet', () => {
    expect(statusTitle({ status: 'unknown', detail: "Not checked: HOPS doesn't check this tile's address." }, 'Off')).toBe(
      "Not checked: HOPS doesn't check this tile's address."
    );
    expect(statusTitle({ status: 'unknown' }, 'Off')).toBe('Not checked yet');
  });
});
