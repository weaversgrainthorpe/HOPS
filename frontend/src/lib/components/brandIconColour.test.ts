// A30-6 (owner 2026-12-30): a brand icon keeps its brand colour only where that colour stands out at least 3:1 from
// what is behind the icon; under 3:1 it is drawn in the ordinary icon colour there, never lost on the tile.
import { describe, it, expect, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { addIcon } from '@iconify/svelte';
import ColoredIcon from './ColoredIcon.svelte';
import Entry from './Entry.svelte';
import PreviewMini from './layout/PreviewMini.svelte';
import type { TileItem } from '#lib/types/index.ts';
import { ICON_COLORS } from '#lib/utils/iconColors.ts';
import { THEME_PRESET_IDS, themeTokens } from '#lib/stores/theme.ts';
import { contrastRatio, parseHex } from '#lib/utils/colorContrast.ts';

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

describe("a brand icon on the theme's own tile", () => {
  it.each(['github', 'apple', 'slack'])('%s is lost on the default dark tile: the ordinary icon colour', async (name) => {
    await theme('default', 'dark');
    expect(onTile({ icon: `simple-icons:${name}` })).toBe('');
  });
  it.each(['docker', 'grafana'])('%s stands out there: its brand colour', async (name) => {
    await theme('default', 'dark');
    expect(onTile({ icon: `simple-icons:${name}` })).toBe(brand(name));
  });
  it('a light theme: the pale brand colours give way, the dark ones stay', async () => {
    await theme('default', 'light');
    for (const name of ['babel', 'webpack']) expect(onTile({ icon: `simple-icons:${name}` }), name).toBe('');
    for (const name of ['github', 'apple', 'slack']) expect(onTile({ icon: `simple-icons:${name}` }), name).toBe(brand(name));
  });
  it('the theme switching redraws it', async () => {
    await theme('default', 'dark');
    const { container } = render(Entry, { entry: tile({}) });
    expect(own(container.querySelector('.icon-backing')!)).toBe('');
    await theme('default', 'light');
    expect(own(container.querySelector('.icon-backing')!)).toBe(brand('github'));
  });
  it('every brand icon in every preset is drawn at 3:1 or more', async () => {
    for (const id of THEME_PRESET_IDS) {
      for (const mode of ['dark', 'light'] as const) {
        await theme(id, mode);
        const t = themeTokens(id, mode)!;
        for (const [icon, colour] of Object.entries(ICON_COLORS)) {
          const { container, unmount } = render(ColoredIcon, { icon });
          const drawn = own(container) === '' ? t['--accent-text'] : colour;
          expect(contrastRatio(drawn, t['--bg-secondary']), `${icon} on ${id}, ${mode}`).toBeGreaterThanOrEqual(3);
          unmount();
        }
      }
    }
  });
});

describe('a brand icon on a colour of the item\'s own', () => {
  it("the tile's colour decides, not the theme's", async () => {
    await theme('default', 'dark');
    expect(onTile({ color: '#ffffff' })).toBe(brand('github'));
    expect(onTile({ color: '#1d4ed8', icon: 'simple-icons:docker' })).toBe('');
    // Mostly see-through: what shows is the theme's surface.
    expect(onTile({ color: '#ffffff', opacity: 0.2 })).toBe('');
  });
  it('the icon background decides over the tile', async () => {
    await theme('default', 'dark');
    expect(onTile({ iconBgColor: '#ffffff' })).toBe(brand('github'));
    expect(onTile({ color: '#ffffff', iconBgColor: '#000000' })).toBe(brand('github')); // the tile's black text would be no better there
  });
  it('the ordinary colour is worse still (its pale blue on a white icon background): the brand colour stays', async () => {
    await theme('default', 'dark');
    expect(contrastRatio(ICON_COLORS['simple-icons:spotify'], '#ffffff')).toBeLessThan(3);
    expect(onTile({ icon: 'simple-icons:spotify', iconBgColor: '#ffffff' })).toBe(brand('spotify'));
  });
  it("a closed folder's preview draws the tile's icon the same way", async () => {
    await theme('default', 'dark');
    const mini = (over: Partial<TileItem>) => own(render(PreviewMini, { node: tile(over) as never, dashboardId: 'd1' }).container.querySelector('[data-mini-icon]')!);
    expect(mini({})).toBe('');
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
