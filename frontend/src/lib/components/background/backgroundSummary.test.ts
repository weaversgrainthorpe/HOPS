import { describe, expect, it } from 'vitest';
import { backgroundSummary } from './backgroundSummary';

// Review M1 (owner, 2026-11-21, Task 112): a slideshow's count says backgrounds, the background screens' word.
describe('backgroundSummary', () => {
  it('counts a slideshow in backgrounds, through the one count formatter', () => {
    expect(backgroundSummary({ kind: 'slideshow', images: ['preset:a.jpg', 'preset:b.jpg'] } as never, 'None')).toBe('Slideshow (2 backgrounds)');
    expect(backgroundSummary({ kind: 'slideshow', images: ['preset:a.jpg'] } as never, 'None')).toBe('Slideshow (1 background)');
  });

  // Ruling R4 (owner, 2026-11-25): "No colour code is shown in a message or a label" (Task 9.39, A39-5).
  it("names a colour as the colour picker does, never by its code; one that isn't a swatch is just a colour", () => {
    const colour = (color?: string, more = {}) => backgroundSummary({ kind: 'colour', color, ...more } as never, 'None');
    expect(colour('#ef4444')).toBe('Colour: Red');
    expect(colour('#EF4444', { opacity: 0.5 })).toBe('Colour: Red, 50% opacity');
    for (const own of ['#1e293b', 'rebeccapurple', undefined]) expect(colour(own)).toBe('Colour');
  });
});
