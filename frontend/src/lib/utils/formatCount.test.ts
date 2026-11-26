import { describe, it, expect } from 'vitest';
import { countWords } from './formatCount';

// Task 178 review 1, finding 6: one counted-noun helper, in the one number style.
describe('countWords', () => {
  it('says the count and the word, singular for one', () => {
    expect(countWords(1, 'tile')).toBe('1 tile');
    expect(countWords(0, 'tile')).toBe('0 tiles');
    expect(countWords(12345, 'tile')).toBe('12,345 tiles');
    expect(countWords(2, 'icon or picture', 'icons and pictures')).toBe('2 icons and pictures');
  });
});
