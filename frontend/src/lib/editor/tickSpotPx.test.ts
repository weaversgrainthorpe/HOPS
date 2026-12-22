// Task 5.A8c (W7): the e2e specs' tickSpotPx (tests/prerelease/tickInset.ts) is a twin of handleFit's tickBadgeSpot
// with a tile's icon: this keeps them equal, as tickInsetTwin.test.ts keeps tickInsetPx equal to tickInset.
import { describe, it, expect } from 'vitest';
import { tickBadgeSpot, cornerHandleFit } from '$lib/editor/handleFit';
import { tickSpotPx } from '../../../../tests/prerelease/tickInset';

describe('the tick box over a tile\'s icon: the e2e twin', () => {
  it('tickSpotPx is handleFit.tickBadgeSpot with an icon, at every size', () => {
    let n = 0;
    for (let w = 26; w <= 300; w++) {
      const f = cornerHandleFit(w, w);
      const handle = { left: w - f.rightPx - f.sizePx, bottom: f.offsetPx + f.sizePx };
      for (const [l, t] of [[0, 0], [5, 20], [5, 29], [7, 36], [Math.round(w / 4), Math.round(w / 4)], [w / 2, w - 10], [3.5, 12.25], [w / 5, w / 5], [3, w / 2 - 6]]) {
        const want = tickBadgeSpot(w, w, 0, 0, 0, { leftPx: l, topPx: t });
        expect(tickSpotPx(w, w, { left: l, top: t }, handle), `${w} px, icon at (${l}, ${t})`).toEqual({ left: want.leftPx, top: want.topPx });
        n++;
      }
      const corner = tickBadgeSpot(w, w);
      expect(tickSpotPx(w, w, null, handle)).toEqual({ left: corner.leftPx, top: corner.topPx });
    }
    expect(n).toBeGreaterThan(2000);
  });
});
