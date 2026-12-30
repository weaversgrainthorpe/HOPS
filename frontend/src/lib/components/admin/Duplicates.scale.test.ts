import { onTab } from '../../../test/wireShape';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

// Each row's actions (ReportRowActions: its own tests) are most of the cost of drawing a group:
// with them, 120 groups took over 5 s under the full suite's load and timed out. Paging is what
// is tested here, so an empty stand-in draws them.
vi.mock('./ReportRowActions.svelte', async () => ({ default: (await import('../../../test/mocks/Empty.svelte')).default }));

import { config } from '#lib/stores/config.ts';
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

const groups = () => document.querySelectorAll('[data-dup-group]');

beforeEach(() => localStorage.clear());

describe('Duplicates report at scale', () => {
  it('says it is working before the search runs, then shows the result', async () => {
    withGroups(3);
    render(Duplicates);
    expect(screen.getByRole('status')).toHaveTextContent('Finding duplicates…');
    expect(await screen.findByText('3 groups across all dashboards')).toBeTruthy();
    expect(groups()).toHaveLength(3);
    expect(document.querySelector('[data-dup-more]')).toBeNull();
  });

  it('shows 50 groups at a time, says how many in all, and Show more adds the next page', async () => {
    withGroups(120);
    render(Duplicates);
    await screen.findByRole('button', { name: 'Show 50 more (70 not shown yet)' });
    expect(groups()).toHaveLength(50);
    await fireEvent.click(screen.getByRole('button', { name: 'Show 50 more (70 not shown yet)' }));
    expect(groups()).toHaveLength(100);
    await fireEvent.click(screen.getByRole('button', { name: 'Show 20 more (20 not shown yet)' }));
    expect(groups()).toHaveLength(120);
    expect(document.querySelector('[data-dup-more]')).toBeNull();
  });

  it('over 999 groups: the count and Show more use the one number style', async () => {
    withGroups(1200);
    render(Duplicates);
    expect(await screen.findByText('1,200 groups across all dashboards')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Show 50 more (1,150 not shown yet)' })).toBeTruthy();
  });
});
