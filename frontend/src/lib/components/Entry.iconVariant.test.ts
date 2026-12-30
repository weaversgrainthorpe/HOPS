// Task 115: a tile draws a built-in icon in its light or dark version to suit what is behind it.
import { describe, it, expect, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import Entry from './Entry.svelte';
import type { TileItem as EntryType } from '#lib/types/index.ts';
import { config } from '#lib/stores/config.ts';

const D = '/api/icons/dashboard/';
const tile = (over: Partial<EntryType>): EntryType => ({
  id: 'e1', kind: 'link', name: 'GitHub', link: { url: 'http://git.example.lan', statusCheck: false }, icon: 'app:github', size: 'medium', ...over
});
const drawn = (c: HTMLElement) => {
  const src = (c.querySelector('.icon-backing img') as HTMLImageElement).getAttribute('src') ?? '';
  return src.replace(/\?v=.*$/, '');
};
async function draw(over: Partial<EntryType>, theme: 'dark' | 'light' = 'dark') {
  document.documentElement.setAttribute('data-theme', theme);
  const r = render(Entry, { entry: tile(over) });
  await tick();
  return r.container;
}

describe('a tile\'s built-in icon suits what is behind it', () => {
  afterEach(() => document.documentElement.setAttribute('data-theme', 'dark'));

  it('a dark tile colour draws the light version, a light one the dark version', async () => {
    expect(drawn(await draw({ color: '#111827' }, 'light'))).toBe(`${D}github-light.svg`);
    expect(drawn(await draw({ color: '#fde68a' }, 'dark'))).toBe(`${D}github.svg`);
  });
  it('the stored name is not what decides: github-light on a light tile draws github', async () => {
    expect(drawn(await draw({ color: '#ffffff', icon: 'app:github-light' }, 'dark'))).toBe(`${D}github.svg`);
  });
  it('a light icon background (Light backing) draws the dark version, even on a dark tile', async () => {
    expect(drawn(await draw({ color: '#111827', iconBgColor: '#ffffff' }, 'dark'))).toBe(`${D}github.svg`);
  });
  it('no colour, or a see-through one, follows the theme', async () => {
    expect(drawn(await draw({}, 'dark'))).toBe(`${D}github-light.svg`);
    expect(drawn(await draw({}, 'light'))).toBe(`${D}github.svg`);
    expect(drawn(await draw({ color: '#ffffff', opacity: 0.2 }, 'dark'))).toBe(`${D}github-light.svg`);
    expect(drawn(await draw({ color: '#000000', opacity: 0.2 }, 'light'))).toBe(`${D}github.svg`);
  });
  it('the theme switching redraws it', async () => {
    const c = await draw({}, 'dark');
    expect(drawn(c)).toBe(`${D}github-light.svg`);
    document.documentElement.setAttribute('data-theme', 'light');
    await new Promise((r) => setTimeout(r, 0));
    await tick();
    expect(drawn(c)).toBe(`${D}github.svg`);
  });
  it('a built-in icon with no light/dark version is unchanged', async () => {
    expect(drawn(await draw({ color: '#111827', icon: 'app:hops' }))).toBe(`${D}hops.svg`);
  });
  it('the other version can\'t be loaded (offline, not kept): the chosen icon shows instead, never a broken picture', async () => {
    const c = await draw({ color: '#111827' }, 'dark');
    const img = c.querySelector('.icon-backing img') as HTMLImageElement;
    expect(drawn(c)).toBe(`${D}github-light.svg`);
    img.dispatchEvent(new Event('error'));
    expect(drawn(c)).toBe(`${D}github.svg`);
  });
  it('a faint icon background (icon opacity under half) leaves the tile colour to decide', async () => {
    expect(drawn(await draw({ color: '#111827', iconBgColor: '#ffffff', iconOpacity: 0.3 }, 'light'))).toBe(`${D}github-light.svg`);
  });
  it('one of your icons is unchanged (drawn from the dashboard\'s icon entries)', async () => {
    config.set({ dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false, tabs: [], icons: [{ ref: 'yours:1', address: '/pictures/github.svg' }, { ref: 'yours:2', address: '/pictures/github-light.png' }] }] } as never);
    try {
      expect(drawn(await draw({ color: '#111827', icon: 'yours:1' }))).toBe('/pictures/github.svg');
      expect(drawn(await draw({ color: '#ffffff', icon: 'yours:2' }))).toBe('/pictures/github-light.png');
    } finally {
      config.set(null);
    }
  });
});
