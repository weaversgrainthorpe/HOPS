import { describe, it, expect } from 'vitest';
import { stickyBars, stuckHeight, SHORT_SCREEN_PX } from './stickyBars';

describe('stickyBars (Task 64)', () => {
  it('off: neither bar sticks, whatever the screen', () => {
    expect(stickyBars(false, 1080)).toEqual({ tabs: false, recent: false });
    expect(stickyBars(false, 667)).toEqual({ tabs: false, recent: false });
  });
  it('on, a tall screen: both stick', () => {
    expect(stickyBars(true, 1080)).toEqual({ tabs: true, recent: true });
    expect(stickyBars(true, SHORT_SCREEN_PX)).toEqual({ tabs: true, recent: true });
  });
  it('on, under 700 px tall: only the tabs stick', () => {
    expect(SHORT_SCREEN_PX).toBe(700);
    expect(stickyBars(true, 699)).toEqual({ tabs: true, recent: false });
    expect(stickyBars(true, 667)).toEqual({ tabs: true, recent: false });
  });
  it('the stuck height is the sticking bars stacked', () => {
    expect(stuckHeight({ tabs: true, recent: true }, 56, 64)).toBe(120);
    expect(stuckHeight({ tabs: true, recent: false }, 56, 64)).toBe(64);
    expect(stuckHeight({ tabs: false, recent: false }, 56, 64)).toBe(0);
  });
});
