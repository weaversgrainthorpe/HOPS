import { describe, it, expect } from 'vitest';
import { promotableRows, hiddenTickedCount, hiddenTickedMessage } from './discoverySelection';

const all = [
  { id: 1, added: false },
  { id: 2, added: false },
  { id: 3, added: true },
  { id: 4, added: false },
  { id: 5, added: false }
];
const visible = [all[0], all[2], all[3]]; // 1, 3 (added), 4
const selected = { 1: true, 2: true, 3: true, 4: false, 5: true };

describe('discovery selection with a search', () => {
  it('adds only ticked rows that are shown and not tiles yet', () => {
    expect(promotableRows(visible, selected).map((r) => r.id)).toEqual([1]);
  });
  it('counts ticked hidden rows, ignoring added ones', () => {
    expect(hiddenTickedCount(all, visible, selected)).toBe(2); // 2, 5
  });
  it('keeps hidden ticks: with every row shown they all count again', () => {
    expect(promotableRows(all, selected).map((r) => r.id)).toEqual([1, 2, 5]);
    expect(hiddenTickedCount(all, all, selected)).toBe(0);
  });
  it('says nothing when no hidden row is ticked', () => {
    expect(hiddenTickedMessage(0)).toBe('');
  });
  it('words the line for one and many', () => {
    expect(hiddenTickedMessage(1)).toBe("1 ticked result is hidden by the search and won't be added.");
    expect(hiddenTickedMessage(16)).toBe("16 ticked results are hidden by the search and won't be added.");
  });
});
