import { describe, it, expect } from 'vitest';
import { tapeEdge, contrastOf } from './tapeEdge';

const papers: [string, string | undefined][] = [
  ['white', '#ffffff'], ['pale yellow', '#fff9c4'], ['mid grey', '#808080'], ['dark', '#1a1a1a'],
  ['no colour', undefined], ['pale blue', '#e0f2fe'], ['mid red', '#c0504d']
];
describe('tapeEdge', () => {
  for (const theme of ['light', 'dark'] as const) {
    for (const [name, p] of papers) {
      it(`reaches 3:1 on ${name} paper in the ${theme} theme`, () => {
        const e = tapeEdge(p, theme);
        expect(e.contrast).toBeGreaterThanOrEqual(3);
      });
    }
  }
  it('lays a dark line on pale paper and a light one on dark paper', () => {
    expect(tapeEdge('#ffffff', 'light').stroke).toMatch(/^rgba\(0,0,0,/);
    expect(tapeEdge('#1a1a1a', 'light').stroke).toMatch(/^rgba\(255,255,255,/);
  });
  it('reaches 3:1 against the paper as shown at partial opacity', () => {
    const e = tapeEdge('#ffffff', 'dark', 0.5);
    expect(e.contrast).toBeGreaterThanOrEqual(3);
  });
  it('contrast helper is sane', () => {
    expect(contrastOf([0, 0, 0], [255, 255, 255])).toBeCloseTo(21, 0);
  });
});
