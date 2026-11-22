import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import ManageLink from './ManageLink.svelte';

// Task 123 (owner ruling): where categories are managed is plain text inside anything opened while
// editing (the default), an ordinary same-tab link only on a page with no edit open; never a new tab.
describe('ManageLink', () => {
  it('plain text by default: the words, no link', () => {
    render(ManageLink, { props: { to: 'icons' } });
    const line = document.querySelector('[data-manage-link="icons"]')!;
    expect(line.textContent!.trim()).toBe('Categories are managed in Settings › Icons › Manage categories.');
    expect(line.querySelector('a')).toBeNull();
  });

  it('with link: the same words as an ordinary link in the same tab', () => {
    render(ManageLink, { props: { to: 'backgrounds', link: true } });
    const a = screen.getByRole('link', { name: 'Categories are managed in Settings › Backgrounds › Manage categories.' });
    expect(a.getAttribute('href')).toBe('/settings/backgrounds?manage=categories');
    expect(a.hasAttribute('target')).toBe(false);
  });
});
