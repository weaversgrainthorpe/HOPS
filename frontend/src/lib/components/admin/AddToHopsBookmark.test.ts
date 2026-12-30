import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import AddToHopsBookmark from './AddToHopsBookmark.svelte';
import { buildBookmarklet } from '#lib/utils/addToHops.ts';

describe('AddToHopsBookmark', () => {
  it('folds the bookmark code under "Show the code", closed at first; open, it is in full, wrapped, as a helper command is', async () => {
    const { container } = render(AddToHopsBookmark);
    await tick();
    const code = container.querySelector('[data-bookmark-code]') as HTMLElement;
    expect(code).not.toBeNull();
    expect(code.tagName).toBe('CODE');
    expect(code.classList.contains('line')).toBe(true);
    expect(code.textContent).toBe(buildBookmarklet(window.location.origin));
    expect(container.querySelector('input')).toBeNull();
    const fold = container.querySelector('[data-bookmark-fold]') as HTMLDetailsElement;
    expect(fold.tagName).toBe('DETAILS');
    expect(fold.open).toBe(false);
    expect(fold.querySelector('summary')!.textContent).toBe('Show the code');
    expect(fold.contains(code)).toBe(true);
    // Copy stays outside the fold, so it works with the fold closed.
    const copy = container.querySelector('button') as HTMLButtonElement;
    expect(copy).not.toBeNull();
    expect(fold.contains(copy)).toBe(false);
  });
});
