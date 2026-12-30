import { describe, it, expect, vi, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import NodePlaceholder from './NodePlaceholder.svelte';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { everyLine } from '../../../test/everyLine';

// Review 3.6c list r18, R18-7 (tenet 12, R5): the one click path's words, "click the pencil in the top bar".
// Round 20 (owner ruling 2026-11-30, R2 "Who is told why"; tenet 12, as ParkedDraftBanner and MigrationFailed decide it):
// the why and the how-to are for the signed-in admin alone; a signed-out visitor sees only that it can't be shown.
describe('a tile or folder that can\'t be shown', () => {
  afterEach(() => isAuthenticated.set(false));

  it('tells the signed-in admin why and what to do, in the one wording', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    isAuthenticated.set(true);
    const { container } = render(NodePlaceholder, { id: 'n1', name: 'Plex', reason: 'no placement' });
    expect(container.querySelector('strong')?.textContent).toBe('"Plex" can\'t be shown');
    everyLine("a tile or folder that can't be shown, signed in", `${container.querySelector('strong')?.textContent}: ${container.querySelector('.reason')?.textContent}`);
    expect(container.querySelector('.reason')?.textContent).toBe(
      "Its saved position or contents are damaged. To delete it, click the pencil in the top bar, right-click it and choose Delete; or restore an earlier backup in Settings (the gear) › Backups."
    );
  });

  it('tells a signed-out visitor only that it can\'t be shown', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    isAuthenticated.set(false);
    const { container } = render(NodePlaceholder, { id: 'n1', name: 'Plex', reason: 'no placement' });
    everyLine("a tile or folder that can't be shown, signed out", container.querySelector('.node-placeholder')!.textContent!.trim());
    expect(container.querySelector('.node-placeholder')!.textContent!.trim()).toBe('"Plex" can\'t be shown');
    expect(container.querySelector('.reason')).toBeNull();
    expect(container.textContent).not.toMatch(/pencil|damaged|Backups|n1/);
  });
});
