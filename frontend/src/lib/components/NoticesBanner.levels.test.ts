import { describe, it, expect, vi, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import NoticesBanner from './NoticesBanner.svelte';
import { config, migrationNoticesDismissed, noticesStale } from '$lib/stores/config';
import { getConfig } from '$lib/utils/api';

// Task 169 (review I1): a notice HOPS sends with level "error" (a damaged database) goes through the
// REAL GET /api/config parser and shows red, as an alert; a warning stays amber. Nothing is mocked
// between the server's answer and the banner but fetch itself.
describe('NoticesBanner: levels through the real parser', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    config.set(null);
  });

  it('level "error" shows red (tone-error, role alert); "warning" stays amber', async () => {
    const body = {
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [],
      notices: [
        { id: 'backup-database-damaged-1', text: "HOPS's database is damaged (part of the database file can't be read correctly).", level: 'error', sticky: true },
        { id: 'backup-database-problems-1', text: 'HOPS found 2 problems in its saved data.', level: 'warning', sticky: true }
      ]
    };
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })));
    const parsed = await getConfig();
    expect(parsed.notices?.map((n) => n.level)).toEqual(['error', 'warning']);
    migrationNoticesDismissed.set(false);
    noticesStale.set(null);
    config.set(parsed);
    const { container } = render(NoticesBanner);
    const red = container.querySelector('[data-notice-id="backup-database-damaged-1"]')!;
    expect(red.classList.contains('tone-error')).toBe(true);
    expect(red.classList.contains('tone-info')).toBe(false);
    expect(red.getAttribute('role')).toBe('alert');
    const amber = container.querySelector('[data-notice-id="backup-database-problems-1"]')!;
    expect(amber.classList.contains('tone-error')).toBe(false);
    expect(amber.classList.contains('tone-info')).toBe(false);
    expect(amber.getAttribute('role')).toBe('alert');
  });
});
