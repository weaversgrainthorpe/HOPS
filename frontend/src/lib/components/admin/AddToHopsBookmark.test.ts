import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import AddToHopsBookmark from './AddToHopsBookmark.svelte';
import { buildBookmarklet } from '$lib/utils/addToHops';

describe('AddToHopsBookmark', () => {
  it('shows the bookmark code in full, wrapped, as a helper command is (never a one-line field cutting it short)', async () => {
    const { container } = render(AddToHopsBookmark);
    await tick();
    const code = container.querySelector('[data-bookmark-code]') as HTMLElement;
    expect(code).not.toBeNull();
    expect(code.tagName).toBe('CODE');
    expect(code.classList.contains('line')).toBe(true);
    expect(code.textContent).toBe(buildBookmarklet(window.location.origin));
    expect(container.querySelector('input')).toBeNull();
  });
});
