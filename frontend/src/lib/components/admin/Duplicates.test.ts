import { onTab } from '../../../test/wireShape';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { config, SIGNED_OUT_VIEW } from '#lib/stores/config.ts';
import Duplicates from './Duplicates.svelte';
import type { Config } from '#lib/types/index.ts';

// A big setup can have thousands of duplicate groups. Drawing them all at once froze the browser
// with no sign of work; the report says it is working, then shows a page of groups at a time.
const tile = (id: string, url: string) =>
  ({ id, kind: 'link', name: id, link: { url, statusCheck: false }, icon: 'mdi:lan', size: 'medium' });

function withGroups(n: number) {
  const children = [];
  for (let i = 0; i < n; i++) children.push(tile(`a${i}`, `https://h${i}.lan/`), tile(`b${i}`, `https://h${i}.lan`));
  config.set({
    format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
    dashboards: [{ id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: onTab(children) }] }]
  } as unknown as Config);
}

beforeEach(() => localStorage.clear());

describe('Duplicates merge and the signed-out view', () => {
  it('refuses to merge from the signed-out view, says so, and saves nothing', async () => {
    withGroups(1);
    config.update((c) => ({ ...c!, signedOutView: true }));
    render(Duplicates);
    expect(screen.getByTestId('duplicates').textContent?.replace(/\s+/g, ' ')).toContain("ignoring capitals in the site's name, a default port");
    await fireEvent.click(await screen.findByRole('button', { name: /^Merge, keeping the selected tile/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Delete 1 tile/ }));
    expect((await screen.findByRole('alert')).textContent).toBe(SIGNED_OUT_VIEW);
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });

  it('the question before a merge names each tile and its place in quotes (R7)', async () => {
    withGroups(1);
    render(Duplicates);
    await fireEvent.click(await screen.findByRole('button', { name: /^Merge, keeping the selected tile/ }));
    const asked = document.querySelector('[data-merge-preview] p')!.textContent!.replace(/\s+/g, ' ').trim();
    expect(asked).toBe('Keeps "Home › Main › a0". Deletes 1 tile: "Home › b0"');
  });
});

describe('what differs between the copies is said in the tile dialog\'s words', () => {
  it('how each opens: never the stored code; one with no choice of its own is "In a new tab"', async () => {
    const t = (id: string, openMode?: string) => ({ ...tile(id, 'https://x.example.lan/'), name: 'X', link: { url: 'https://x.example.lan/', statusCheck: false, ...(openMode ? { openMode } : {}) } });
    const show = async (a?: string, b?: string) => {
      config.set({
        format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
        dashboards: [{ id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: onTab([t('a', a), t('b', b)]) }] }]
      } as unknown as Config);
      const r = render(Duplicates);
      const words = await vi.waitFor(() => { const g = document.querySelector('[data-dup-group]'); if (!g) throw new Error('no group'); return g.textContent!.replace(/\s+/g, ' '); });
      r.unmount();
      return words;
    };
    const differ = await show('newtab', 'sametab');
    expect(differ).toContain('opens: In a new tab');
    expect(differ).toContain('opens: In this tab');
    expect(differ).not.toMatch(/newtab|sametab/);
    expect(await show(undefined, 'newtab')).not.toContain('opens');
  });

  it("each copy's icon, in the tile dialog's words: every kind reads differently, and never by a stored name (A24-12, R24-3)", async () => {
    const pointers = ['app:plex', 'app:plexamp', 'yours:7', 'yours:8', 'yours:9', 'mdi:home-outline', 'none', undefined];
    const t = (id: string, icon?: string) => { const { icon: _, ...rest } = tile(id, 'https://x.example.lan/'); return { ...rest, name: 'X', ...(icon ? { icon } : {}) }; };
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [{
        id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1,
        icons: [{ ref: 'yours:7', name: 'Router', address: '/pictures/r.png' }, { ref: 'yours:8', name: 'Switch', address: '/pictures/s.png' }],
        tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: onTab(pointers.map((x, i) => t(`c${i}`, x))) }]
      }]
    } as unknown as Config);
    render(Duplicates);
    await vi.waitFor(() => expect(document.querySelectorAll('[data-dup-tile]')).toHaveLength(pointers.length));
    const said = [...document.querySelectorAll('[data-dup-tile]')].map((r) => r.querySelector('.detail')!.textContent);
    expect(said).toEqual([
      'Dashboard icon: plex', 'Dashboard icon: plexamp', 'Your icon: Router', 'Your icon: Switch', 'Icon missing', 'Built-in icon: home outline', 'No icon', 'Default icon'
    ]);
  });
});
