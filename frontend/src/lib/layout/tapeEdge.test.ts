import { describe, it, expect, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import NoteShape from '../components/layout/NoteShape.svelte';
import { previewTheme } from '#lib/stores/theme.ts';
import { themePresets } from '#lib/stores/themeColours.ts';
import { alphaOf, parseHex, ratio, type Rgb } from '#lib/utils/colorContrast.ts';

const over = (ink: Rgb, alpha: number, under: Rgb): Rgb => [0, 1, 2].map((i) => ink[i] * alpha + under[i] * (1 - alpha)) as Rgb;
/** The edge line a taped note draws: its colour, and its contrast with the paper as shown over `surface`. */
async function edge(paper: string | undefined, surface: string, opacity = 1) {
  const { container, unmount } = render(NoteShape, { shape: 'taped', paper, opacity });
  await tick();
  const style = container.querySelector('.tape')!.getAttribute('style')!;
  const [r, g, b, a] = /rgba\((\d+), ?(\d+), ?(\d+), ?([\d.]+)\)/.exec(style)!.slice(1).map(Number);
  unmount();
  const own = parseHex(paper ?? surface)!;
  const bg = over(own, opacity * alphaOf(paper), parseHex(surface)!);
  return { ink: r, contrast: ratio(over([r, g, b], a, bg), bg) };
}

const papers: [string, string | undefined][] = [
  ['white', '#ffffff'], ['pale yellow', '#fff9c4'], ['mid grey', '#808080'], ['dark', '#1a1a1a'],
  ['no colour', undefined], ['pale blue', '#e0f2fe'], ['mid red', '#c0504d'], ['see-through white', '#ffffff80'], ['white with an alpha part', '#ffffffff']
];
afterEach(() => previewTheme('dark', 'default'));

describe("a taped note's edge line", () => {
  for (const [id, preset] of Object.entries(themePresets)) for (const mode of ['light', 'dark'] as const) {
    it(`reaches 3:1 on every paper in ${id}, ${mode} (A38-5: against that theme's own surface)`, async () => {
      previewTheme(mode, id);
      await tick();
      const low: string[] = [];
      for (const [name, p] of papers) for (const opacity of [1, 0.5]) {
        const e = await edge(p, preset[mode].secondary, opacity);
        if (e.contrast < 3) low.push(`${name} at ${opacity}: ${e.contrast.toFixed(2)}`);
      }
      expect(low).toEqual([]);
    });
  }
  it('is a dark line on pale paper and a light one on dark paper', async () => {
    previewTheme('light', 'default');
    await tick();
    expect((await edge('#ffffff', themePresets.default.light.secondary)).ink).toBe(0);
    expect((await edge('#1a1a1a', themePresets.default.light.secondary)).ink).toBe(255);
  });
  it('follows the theme while the note is on the page', async () => {
    previewTheme('dark', 'default');
    const { container } = render(NoteShape, { shape: 'taped' });
    await tick();
    const stroke = () => container.querySelector('.tape')!.getAttribute('style');
    const was = stroke();
    previewTheme('dark', 'ocean');
    await tick();
    await tick();
    expect(stroke()).not.toBe(was);
  });
});
