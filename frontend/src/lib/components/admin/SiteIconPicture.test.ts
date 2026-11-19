import { describe, it, expect } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import SiteIconPicture from './SiteIconPicture.svelte';

// Task 89: a site icon's picture, loaded lazily; never blank, never a number.
describe('SiteIconPicture', () => {
  it('draws a stored picture lazily', () => {
    render(SiteIconPicture, { src: '/api/discovery/fingerprints/7/site-icon', fallback: 'mdi:server' });
    const img = screen.getByAltText('Site icon');
    expect(img.getAttribute('loading')).toBe('lazy');
  });

  it('a stored picture that fails to load shows the "Picture unavailable" mark, not another icon', async () => {
    render(SiteIconPicture, { src: '/api/discovery/fingerprints/7/site-icon', fallback: 'mdi:server' });
    await fireEvent.error(screen.getByAltText('Site icon'));
    const mark = screen.getByRole('img', { name: 'Picture unavailable' });
    expect(mark.getAttribute('title')).toBe('Picture unavailable');
    expect(mark.hasAttribute('data-picture-unavailable')).toBe(true);
    expect(screen.queryByTestId('site-icon-fallback')).toBeNull();
  });

  it('with no picture shows the fingerprint\'s icon, else the ? icon', () => {
    const { unmount } = render(SiteIconPicture, { src: '', fallback: 'mdi:server' });
    expect(screen.getByTestId('site-icon-fallback')).toBeTruthy();
    unmount();
    render(SiteIconPicture, { src: '' });
    expect(screen.getByTestId('site-icon-none')).toBeTruthy();
  });
});
