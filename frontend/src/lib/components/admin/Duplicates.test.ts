import { onTab } from '../../../test/wireShape';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  saveDashboardV3: vi.fn()
}));

import * as api from '$lib/utils/api';
import { config, SIGNED_OUT_VIEW } from '$lib/stores/config';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import Duplicates from './Duplicates.svelte';
import type { Config } from '$lib/types';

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

const groups = () => document.querySelectorAll('[data-dup-group]');

beforeEach(() => localStorage.clear());

describe('Duplicates merge and the signed-out view', () => {
  it('refuses to merge from the signed-out view, says so, and saves nothing', async () => {
    withGroups(1);
    config.update((c) => ({ ...c!, layoutVersion: LAYOUT_VERSION, signedOutView: true }));
    render(Duplicates);
    await fireEvent.click(await screen.findByRole('button', { name: /^Merge, keeping the selected tile/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Delete 1 tile/ }));
    expect((await screen.findByRole('alert')).textContent).toBe(SIGNED_OUT_VIEW);
    expect(api.saveDashboardV3).not.toHaveBeenCalled();
  });
});
