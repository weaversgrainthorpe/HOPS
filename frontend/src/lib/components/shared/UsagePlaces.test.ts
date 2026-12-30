import { describe, it, expect, vi } from 'vitest';
import { render } from '@testing-library/svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}) }));

import UsagePlaces from './UsagePlaces.svelte';
import type { UsagePlace } from '#lib/usage/places.ts';
import { everyLine } from '../../../test/everyLine';

// The place line (THE report row in its detail form) reads "path › name" with a space each side of the ›, on every
// screen that lists places: Settings › Icons and › Backgrounds (UsageGroup), Removed pictures and Check database
// (controller, review r18 round: "Dashboard ›Messy" had no space after the ›).
describe('a place line', () => {
  it('has a space each side of the ›', () => {
    const places: UsagePlace[] = [
      { key: 'dashboard:d1', kind: 'dashboard', name: 'Messy', path: 'Dashboard', dashboardPath: '/messy' },
      { key: 'folder:f1', kind: 'folder', name: 'Media', path: 'Home › Main', locate: { dashboardId: 'd1', tabId: 't1', nodeId: 'f1' } as never },
      { key: 'detector:x', kind: 'detector', name: 'Plex', path: '' }
    ];
    const { container } = render(UsagePlaces, { places, placesLabel: 'Where it is used' });
    const lines = [...container.querySelectorAll('.detail-line')].map((l) => l.textContent);
    for (const l of lines) everyLine('a place line (Check database, Settings › Icons and › Backgrounds, Removed pictures)', l ?? '');
    expect(lines).toEqual(['Dashboard › Messy', 'Home › Main › Media', 'Plex']);
  });
});
