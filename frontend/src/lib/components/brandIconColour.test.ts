// A30-6, R29-6 (owner 2026-12-30): a brand icon keeps its own colour, made lighter or darker only as far as it needs to
// stand out at least 3:1 from what is behind the icon. R29-7: a black, white or grey brand has no colour to keep, so
// under 3:1 its icon is drawn as a plain icon is there.
import { describe, it, expect, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { addIcon } from '@iconify/svelte';
import ColoredIcon from './ColoredIcon.svelte';
import Entry from './Entry.svelte';
import PreviewMini from './layout/PreviewMini.svelte';
import type { TileItem } from '#lib/types/index.ts';
import { ICON_COLORS, brandColourOn, isColourless } from '#lib/utils/iconColors.ts';
import { THEME_PRESET_IDS, themeTokens } from '#lib/stores/theme.ts';
import { PLAIN_ICON, TEXT_PRIMARY } from '#lib/stores/themeColours.ts';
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
/** The brands with no colour of their own: black, white or grey. */
const COLOURLESS = ['apple', 'asus', 'atom', 'deluge', 'github', 'intellijidea', 'ios', 'matrix', 'mikrotik', 'splunk', 'tailscale', 'vmware'];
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
    ['grafana', 'light'], ['docker', 'light'], ['plex', 'light'], ['slack', 'dark'], ['bitwarden', 'dark'], ['debian', 'dark']
  ] as const)('%s is hard to see on the default %s tile: its own colour, shifted only as far as 3:1 needs', async (name, mode) => {
    await theme('default', mode);
    const { '--bg-secondary': surface, '--accent-text': themes } = themeTokens('default', mode)!;
    const drawn = hexOf(onTile({ icon: `simple-icons:${name}` }));
    expect(contrastRatio(ICON_COLORS[`simple-icons:${name}`], surface)).toBeLessThan(3);
    expect(wrongWith(ICON_COLORS[`simple-icons:${name}`], drawn, surface)).toBe('');
    expect(drawn).not.toBe(themes);
  });
  it.each(['github', 'apple', 'tailscale', 'matrix', 'splunk'])('%s has no colour of its own and is lost on the default dark tile: drawn as a plain icon is', async (name) => {
    await theme('default', 'dark');
    expect(onTile({ icon: `simple-icons:${name}` })).toBe('');
  });
  it.each([['docker', 'dark'], ['grafana', 'dark'], ['github', 'light'], ['slack', 'light']] as const)('%s stands out on the default %s tile: its brand colour, unchanged', async (name, mode) => {
    await theme('default', mode);
    expect(onTile({ icon: `simple-icons:${name}` })).toBe(brand(name));
  });
  it('the theme switching redraws it', async () => {
    await theme('default', 'dark');
    const { container } = render(Entry, { entry: tile({}) });
    expect(own(container.querySelector('.icon-backing')!)).toBe('');
    await theme('default', 'light');
    expect(own(container.querySelector('.icon-backing')!)).toBe(brand('github'));
  });
  it('which brands have no colour of their own', () => {
    expect(Object.keys(ICON_COLORS).filter((i) => isColourless(parseHex(ICON_COLORS[i])!)).map((i) => i.split(':')[1]).sort()).toEqual(COLOURLESS);
    // White has none either, though no brand here is white.
    expect(isColourless([255, 255, 255])).toBe(true);
  });
  it('every brand icon in every preset is 3:1 or more: a coloured brand by the smallest shift in its own hue, a colourless one as a plain icon', () => {
    expect(Object.keys(ICON_COLORS).length).toBeGreaterThanOrEqual(112);
    const wrong: string[] = [];
    for (const id of THEME_PRESET_IDS) {
      for (const mode of ['dark', 'light'] as const) {
        const { '--bg-secondary': surface, '--accent-text': plain } = themeTokens(id, mode)!;
        expect(plain).toBe(PLAIN_ICON[mode]);
        // A plain icon there: on a tile, and in a folder's preview.
        for (const c of [plain, TEXT_PRIMARY[mode]]) expect(contrastRatio(c, surface), `${id}, ${mode}`).toBeGreaterThanOrEqual(3);
        for (const [icon, colour] of Object.entries(ICON_COLORS)) {
          const drawn = (brandColourOn(icon, surface, plain) ?? '').toLowerCase();
          const plainly = COLOURLESS.includes(icon.split(':')[1]) && contrastRatio(colour, surface) < 3;
          const why = plainly ? drawn && `${drawn}, not as a plain icon` : wrongWith(colour, drawn, surface);
          if (why) wrong.push(`${icon} on ${id}, ${mode}: ${why}`);
        }
      }
    }
    expect(wrong).toEqual([]);
  });
  it('whatever the colour behind it and a plain icon there, it is 3:1 or more', () => {
    for (let l = 0; l < 256; l++) {
      const grey = rgbHex([l, l, l]);
      for (const icon of ['simple-icons:github', 'simple-icons:docker', 'simple-icons:babel']) {
        for (const plain of ['#bfdbfe', '#1d4ed8', '#ffffff', '#000000']) {
          expect(contrastRatio(brandColourOn(icon, grey, plain) ?? plain, grey), `${icon} on ${grey}, ${plain}`).toBeGreaterThanOrEqual(3);
        }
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
    // Its white text there, as a plain icon's.
    expect(onTile({ color: '#1e3a8a' })).toBe('');
    // Mostly see-through: what shows is the theme's surface, where the tile's black text is no better, so it is shifted.
    expect(wrongWith(GITHUB, hexOf(onTile({ color: '#ffffff', opacity: 0.2 })), DARK())).toBe('');
  });
  it('the icon background decides over the tile', async () => {
    await theme('default', 'dark');
    expect(onTile({ iconBgColor: '#ffffff' })).toBe(brand('github'));
    expect(onTile({ iconBgColor: '#000000' })).toBe(''); // the theme's pale icon colour
    expect(wrongWith(GITHUB, hexOf(onTile({ color: '#ffffff', iconBgColor: '#000000' })), '#000000')).toBe('');
    expect(wrongWith(ICON_COLORS['simple-icons:spotify'], hexOf(onTile({ icon: 'simple-icons:spotify', iconBgColor: '#ffffff' })), '#ffffff')).toBe('');
  });
  it("a closed folder's preview draws the tile's icon the same way", async () => {
    await theme('default', 'dark');
    const mini = (over: Partial<TileItem>) => own(render(PreviewMini, { node: tile(over) as never, dashboardId: 'd1' }).container.querySelector('[data-mini-icon]')!);
    expect(mini({})).toBe('');
    expect(mini({ color: '#ffffff' })).toBe(brand('github'));
    expect(mini({ icon: 'simple-icons:docker' })).toBe(brand('docker'));
    // A preview's plain icon is the theme's text, darker in a light theme than a tile's icon colour: each is judged by its own.
    await theme('default', 'light');
    expect(onTile({ iconBgColor: '#000000' })).toBe('');
    expect(wrongWith(GITHUB, hexOf(mini({ iconBgColor: '#000000' })), '#000000')).toBe('');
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
