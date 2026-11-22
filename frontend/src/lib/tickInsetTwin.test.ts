// Task 134 review: the e2e specs' tick inset (tests/prerelease/tickInset.ts) and the tick box's room in a folder bar
// (app.css --tick-room) are twins of handleFit's; these keep them equal.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { tickInset, TICK_ROOM_PX, TICK_BADGE_PX } from '$lib/editor/handleFit';
import { tickInsetPx } from '../../../tests/prerelease/tickInset';

describe('tick box twins', () => {
  it('the e2e specs\' tickInsetPx is handleFit.tickInset at every size (corners of 12 px or less)', () => {
    for (let w = 1; w <= 600; w++) for (const h of [w, Math.round(w * 0.6), Math.round(w * 1.5)]) {
      expect(tickInsetPx(w, h), `${w}×${h}`).toBe(tickInset(w, h));
      expect(tickInsetPx(w, h), `${w}×${h}, a 12 px corner`).toBe(tickInset(w, h, 12));
    }
    expect(tickInsetPx(0, 0)).toBe(tickInset(0, 0));
  });
  it('app.css --tick-room is TICK_ROOM_PX: the badge\'s largest inset, its size and a 2 px gap', () => {
    const css = readFileSync(resolve(process.cwd(), 'src/app.css'), 'utf8');
    const m = css.match(/--tick-room:\s*(\d+)px;/);
    expect(m, '--tick-room in app.css').not.toBeNull();
    expect(Number(m![1])).toBe(TICK_ROOM_PX);
    expect(TICK_ROOM_PX).toBe(tickInset(600, 600) + TICK_BADGE_PX + 2);
  });
});
