import { describe, expect, it } from 'vitest';
import { backgroundSummary } from './backgroundSummary';

// Review M1 (owner, 2026-11-21, Task 112): a slideshow's count says backgrounds, the background screens' word.
describe('backgroundSummary', () => {
  it('counts a slideshow in backgrounds, through the one count formatter', () => {
    expect(backgroundSummary({ kind: 'slideshow', images: ['preset:a.jpg', 'preset:b.jpg'] } as never, 'None')).toBe('Slideshow (2 backgrounds)');
    expect(backgroundSummary({ kind: 'slideshow', images: ['preset:a.jpg'] } as never, 'None')).toBe('Slideshow (1 background)');
  });
});
