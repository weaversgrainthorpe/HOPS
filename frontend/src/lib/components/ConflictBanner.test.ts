import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { config, saveConflict } from '#lib/stores/config.ts';
import type { Config } from '#lib/types/index.ts';
import ConflictBanner from './ConflictBanner.svelte';

// A28-6: this banner comes from Settings › Dashboards, where every dashboard is listed, so it names the one it means.
const said = () => screen.getByRole('alert').querySelector('.text')!.textContent!.replace(/\s+/g, ' ').trim();

describe('a change refused because the dashboard was changed somewhere else', () => {
  beforeEach(() => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [
        { id: 'a', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, tabs: [] },
        { id: 'b', name: 'Media', path: '/media', position: 1, revision: 1, adminOnly: false, tabs: [] }
      ]
    } as unknown as Config);
  });
  afterEach(() => {
    saveConflict.set(null);
    config.set(null);
  });

  it('names the dashboard', () => {
    saveConflict.set({ dashboardId: 'b' });
    render(ConflictBanner);
    expect(said()).toBe('"Media" was changed somewhere else, so your last change to it was not saved.');
    expect(screen.getByRole('button', { name: 'Reload' })).toBeInTheDocument();
  });

  it('a dashboard this page no longer holds: said without a name, never as "This dashboard"', () => {
    saveConflict.set({ dashboardId: 'gone' });
    render(ConflictBanner);
    expect(said()).toBe('A dashboard was changed somewhere else, so your last change to it was not saved.');
  });
});
