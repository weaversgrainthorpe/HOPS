import { describe, it, expect, vi } from 'vitest';
import { render } from '@testing-library/svelte';
import NodePlaceholder from './NodePlaceholder.svelte';
import { everyLine } from '../../../test/everyLine';

// Review 3.6c list r18, R18-7 (tenet 12, R5): the one click path's words, "click the pencil in the top bar".
describe('a tile or folder that can\'t be shown', () => {
  it('says what to do in the one wording', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const { container } = render(NodePlaceholder, { id: 'n1', name: 'Plex', reason: 'no placement' });
    expect(container.querySelector('strong')?.textContent).toBe('"Plex" can\'t be shown');
    everyLine("a tile or folder that can't be shown", `${container.querySelector('strong')?.textContent}: ${container.querySelector('.reason')?.textContent}`);
    expect(container.querySelector('.reason')?.textContent).toBe(
      "Its saved position or contents are damaged. To delete it, click the pencil in the top bar, right-click it and choose Delete; or restore an earlier backup in Settings (the gear) › Backups."
    );
  });
});
