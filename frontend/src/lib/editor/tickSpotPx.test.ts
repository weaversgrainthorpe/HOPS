// Task 5.A8c (W7): the e2e specs' tickSpotPx (tests/prerelease/tickInset.ts) is a twin of handleFit's tickBadgeSpot
// with a tile's icon: this keeps them equal, as tickInsetTwin.test.ts keeps tickInsetPx equal to tickInset. Task
// 5.B1b: with its text and size class too (a badge clear of text, smaller on a Small, Small+ or Medium item).
import { describe, it, expect } from 'vitest';
import { tickBadgeSpot, cornerHandleFit } from '#lib/editor/handleFit.ts';
import { tickSpotPx } from '../../../../tests/prerelease/tickInset';

describe('the tick box over a tile\'s icon: the e2e twin', () => {
  it('tickSpotPx is handleFit.tickBadgeSpot with an icon, at every size', () => {
    let n = 0;
    for (let w = 26; w <= 300; w++) {
      const f = cornerHandleFit(w, w);
      const handle = { left: w - f.rightPx - f.sizePx, bottom: f.offsetPx + f.sizePx };
      for (const [l, t] of [[0, 0], [5, 20], [5, 29], [7, 36], [Math.round(w / 4), Math.round(w / 4)], [w / 2, w - 10], [3.5, 12.25], [w / 5, w / 5], [3, w / 2 - 6]]) {
        const want = tickBadgeSpot(w, w, 0, 0, 0, { leftPx: l, topPx: t });
        expect(tickSpotPx(w, w, { left: l, top: t }, handle), `${w} px, icon at (${l}, ${t})`).toEqual({ left: want.leftPx, top: want.topPx, size: want.sizePx });
        n++;
      }
      const corner = tickBadgeSpot(w, w);
      expect(tickSpotPx(w, w, null, handle)).toEqual({ left: corner.leftPx, top: corner.topPx, size: corner.sizePx });
    }
    expect(n).toBeGreaterThan(2000);
  });

  it('…and with its text, Small or not, at every size', () => {
    let n = 0, moved = 0, shrunk = 0;
    for (let w = 26; w <= 300; w++) {
      const f = cornerHandleFit(w, w);
      const handle = { left: w - f.rightPx - f.sizePx, bottom: f.offsetPx + f.sizePx };
      // As TileContent draws them: a one- or two-line name over the icon, a description under it, text alone (No
      // icon), text everywhere.
      const line = (top: number, lw = w * 0.7) => ({ left: (w - lw) / 2, top, right: (w + lw) / 2, bottom: top + 13 });
      const texts = [
        [line(5)],
        [line(5), line(17.3, w * 0.6)],
        [line(5), line(w - 20, w * 0.8)],
        [line(w / 2 - 14), line(w / 2 + 1, w * 0.5)],
        [line(w / 2 - 6, w * 0.9)],
        [{ left: 2, top: 2, right: w - 2, bottom: w - 2 }]
      ];
      for (const icon of [null, { left: Math.round(w * 0.1), top: Math.round(w * 0.6) }, { left: 5, top: 29 }]) {
        for (const text of texts) {
          for (const small of [false, true]) {
            const want = tickBadgeSpot(w, w, 0, 0, 0, icon && { leftPx: icon.left, topPx: icon.top }, text, small);
            const got = tickSpotPx(w, w, icon, handle, text, small);
            expect(got, `${w} px, icon ${JSON.stringify(icon)}, text ${JSON.stringify(text)}, small ${small}`).toEqual({ left: want.leftPx, top: want.topPx, size: want.sizePx });
            if (got.size < 24) shrunk++;
            if (got.left !== tickSpotPx(w, w, icon, handle).left || got.top !== tickSpotPx(w, w, icon, handle).top) moved++;
            n++;
          }
        }
      }
    }
    // Every rule is really exercised: moved clear of text, and drawn smaller.
    expect(n).toBeGreaterThan(9000);
    expect(moved).toBeGreaterThan(500);
    expect(shrunk).toBeGreaterThan(100);
  });
});
