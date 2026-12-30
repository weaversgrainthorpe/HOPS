// A30-6, R29-6 (owner 2026-12-30): a brand icon keeps its own colour, made lighter or darker only as far as it needs to
// stand out at least 3:1 from what is behind the icon; it never switches to the theme's icon colour.
import { describe, it, expect, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { addIcon } from '@iconify/svelte';
import ColoredIcon from './ColoredIcon.svelte';
import Entry from './Entry.svelte';
import PreviewMini from './layout/PreviewMini.svelte';
import type { TileItem } from '#lib/types/index.ts';
import { ICON_COLORS, brandColourOn } from '#lib/utils/iconColors.ts';
import { THEME_PRESET_IDS, themeTokens } from '#lib/stores/theme.ts';
import { contrastRatio, parseHex, rgbHex, type Rgb } from '#lib/utils/colorContrast.ts';

for (const name of Object.keys(ICON_COLORS)) addIcon(name, { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 }); // offline: no fetch

const html = document.documentElement;
/** The page in a preset's dark or light mode, as the theme store sets it. */
async function theme(id: string, mode: 'dark' | 'light') {
  html.setAttribute('data-theme', mode);
  for (const [k, v] of Object.entries(themeTokens(id, mode)!)) html.style.setProperty(k, v);
  await new Promise((r) => setTimeout(r, 0)); // the page's own watch on <html>
  await tick();
}
afterEach(() => { html.removeAttribute('style'); html.setAttribute('data-theme', 'dark'); });

const css = (hex: string) => `rgb(${parseHex(hex)!.join(', ')})`;
/** The colour an icon is given of its own; '' = none, so it is drawn in the text colour around it. */
const own = (c: ParentNode) => (c.querySelector('svg') as SVGElement).style.color;
const brand = (name: string) => css(ICON_COLORS[`simple-icons:${name}`]);
const tile = (over: Partial<TileItem>): TileItem => ({
  id: 'e1', kind: 'link', name: 'A tile', link: { url: 'http://app.example.lan', statusCheck: false }, icon: 'simple-icons:github', size: 'medium', ...over
});
const onTile = (over: Partial<TileItem>) => own(render(Entry, { entry: tile(over) }).container.querySelector('.icon-backing')!);

/** The drawn colour (#rrggbb) of an icon given one; '' when it is left to the text colour around it. */
const hexOf = (drawn: string) => (drawn ? rgbHex(drawn.match(/\d+/g)!.map(Number) as Rgb) : '');
/** `hex` moved `s` steps of 1% toward black or white. */
const moved = (hex: string, to: 0 | 255, s: number) => rgbHex(parseHex(hex)!.map((x) => Math.round(x + (to - x) * (s / 100))) as Rgb);
const hueOf = (hex: string) => {
  const [r, g, b] = parseHex(hex)!;
  const max = Math.max(r, g, b), chroma = max - Math.min(r, g, b);
  const h = !chroma ? 0 : max === r ? (g - b) / chroma : max === g ? (b - r) / chroma + 2 : (r - g) / chroma + 4;
  return { hue: (h * 60 + 360) % 360, chroma };
};
/** What is wrong with drawing a brand's colour as `drawn` on `behind`; '' = nothing. */
function wrongWith(colour: string, drawn: string, behind: string): string {
  if (!drawn) return 'no colour of its own';
  const was = colour.toLowerCase();
  if (contrastRatio(was, behind) >= 3) return drawn === was ? '' : `changed to ${drawn}, though it stands out`;
  if (contrastRatio(drawn, behind) < 3) return `${drawn} is under 3:1`;
  // The fewest steps that do it, whichever way they go: one step less is under 3:1 both ways.
  let s = 1;
  while (contrastRatio(moved(was, 0, s), behind) < 3 && contrastRatio(moved(was, 255, s), behind) < 3) s++;
  const least = ([0, 255] as const).map((to) => moved(was, to, s)).filter((c) => contrastRatio(c, behind) >= 3);
  if (!least.includes(drawn)) return `${drawn}, not the smallest shift (${least})`;
  // The same hue, but for the rounding of each channel (which turns a near-grey's hue more).
  const [h, d] = [hueOf(was), hueOf(drawn)];
  const turned = Math.abs(((h.hue - d.hue + 540) % 360) - 180);
  return d.chroma > 0 && turned > 120 / d.chroma ? `hue ${h.hue} became ${d.hue}` : '';
}

describe("a brand icon on the theme's own tile", () => {
  it.each([
    ['grafana', 'light'], ['docker', 'light'], ['plex', 'light'], ['github', 'dark'], ['slack', 'dark'], ['bitwarden', 'dark'], ['apple', 'dark']
  ] as const)('%s is hard to see on the default %s tile: its own colour, shifted only as far as 3:1 needs', async (name, mode) => {
    await theme('default', mode);
    const { '--bg-secondary': surface, '--accent-text': themes } = themeTokens('default', mode)!;
    const drawn = hexOf(onTile({ icon: `simple-icons:${name}` }));
    expect(contrastRatio(ICON_COLORS[`simple-icons:${name}`], surface)).toBeLessThan(3);
    expect(wrongWith(ICON_COLORS[`simple-icons:${name}`], drawn, surface)).toBe('');
    expect(drawn).not.toBe(themes);
  });
  it.each([['docker', 'dark'], ['grafana', 'dark'], ['github', 'light'], ['slack', 'light']] as const)('%s stands out on the default %s tile: its brand colour, unchanged', async (name, mode) => {
    await theme('default', mode);
    expect(onTile({ icon: `simple-icons:${name}` })).toBe(brand(name));
  });
  it('the theme switching redraws it', async () => {
    await theme('default', 'dark');
    const { container } = render(Entry, { entry: tile({}) });
    const dark = own(container.querySelector('.icon-backing')!);
    expect(wrongWith('#181717', hexOf(dark), themeTokens('default', 'dark')!['--bg-secondary'])).toBe('');
    await theme('default', 'light');
    expect(own(container.querySelector('.icon-backing')!)).toBe(brand('github'));
  });
  it('every brand icon in every preset: 3:1 or more, its own hue, the smallest shift', () => {
    expect(Object.keys(ICON_COLORS).length).toBeGreaterThanOrEqual(112);
    const wrong: string[] = [];
    for (const id of THEME_PRESET_IDS) {
      for (const mode of ['dark', 'light'] as const) {
        const surface = themeTokens(id, mode)!['--bg-secondary'];
        for (const [icon, colour] of Object.entries(ICON_COLORS)) {
          const why = wrongWith(colour, (brandColourOn(icon, surface) ?? '').toLowerCase(), surface);
          if (why) wrong.push(`${icon} on ${id}, ${mode}: ${why}`);
        }
      }
    }
    expect(wrong).toEqual([]);
  });
  it('whatever the colour behind it, some shift reaches 3:1', () => {
    for (let l = 0; l < 256; l++) {
      const grey = rgbHex([l, l, l]);
      for (const icon of ['simple-icons:github', 'simple-icons:docker', 'simple-icons:babel']) {
        expect(contrastRatio(brandColourOn(icon, grey)!, grey), `${icon} on ${grey}`).toBeGreaterThanOrEqual(3);
      }
    }
  });
});

describe('a brand icon on a colour of the item\'s own', () => {
  const DARK = () => themeTokens('default', 'dark')!['--bg-secondary'];
  const GITHUB = ICON_COLORS['simple-icons:github'];
  it("the tile's colour decides, not the theme's", async () => {
    await theme('default', 'dark');
    expect(onTile({ color: '#ffffff' })).toBe(brand('github'));
    expect(wrongWith(ICON_COLORS['simple-icons:docker'], hexOf(onTile({ color: '#1d4ed8', icon: 'simple-icons:docker' })), '#1d4ed8')).toBe('');
    // Mostly see-through: what shows is the theme's surface.
    expect(wrongWith(GITHUB, hexOf(onTile({ color: '#ffffff', opacity: 0.2 })), DARK())).toBe('');
  });
  it('the icon background decides over the tile', async () => {
    await theme('default', 'dark');
    expect(onTile({ iconBgColor: '#ffffff' })).toBe(brand('github'));
    expect(wrongWith(GITHUB, hexOf(onTile({ color: '#ffffff', iconBgColor: '#000000' })), '#000000')).toBe('');
    expect(wrongWith(ICON_COLORS['simple-icons:spotify'], hexOf(onTile({ icon: 'simple-icons:spotify', iconBgColor: '#ffffff' })), '#ffffff')).toBe('');
  });
  it("a closed folder's preview draws the tile's icon the same way", async () => {
    await theme('default', 'dark');
    const mini = (over: Partial<TileItem>) => own(render(PreviewMini, { node: tile(over) as never, dashboardId: 'd1' }).container.querySelector('[data-mini-icon]')!);
    expect(wrongWith(GITHUB, hexOf(mini({})), DARK())).toBe('');
    expect(mini({ color: '#ffffff' })).toBe(brand('github'));
    expect(mini({ icon: 'simple-icons:docker' })).toBe(brand('docker'));
  });
});

it('a colour given for the icon is always the one drawn', async () => {
  await theme('default', 'dark');
  expect(own(render(ColoredIcon, { icon: 'simple-icons:docker', color: '#181717' }).container)).toBe('rgb(24, 23, 23)');
});
it("an icon with no brand colour has none of its own", async () => {
  addIcon('mdi:home', { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 });
  expect(own(render(ColoredIcon, { icon: 'mdi:home' }).container)).toBe('');
});
