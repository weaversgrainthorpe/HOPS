import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import IframeModal from './IframeModal.svelte';

// R3.6-IH: a site that doesn't let other pages show it leaves the window blank, and the page can't tell; one line
// says so, with the way out.
describe('Inside HOPS window', () => {
  it('says what a blank window may mean, and offers Open in a new tab', async () => {
    const onNewTab = vi.fn();
    render(IframeModal, { url: 'https://nas.example.lan/', title: 'NAS', onClose: vi.fn(), onNewTab });
    expect(screen.getByTestId('frame-blank-hint').textContent).toContain('Blank? This site may not allow being shown inside HOPS.');
    await fireEvent.click(screen.getByRole('button', { name: 'Open in a new tab' }));
    expect(onNewTab).toHaveBeenCalledTimes(1);
  });

  it('no line for an address that is refused outright', () => {
    render(IframeModal, { url: 'ftp://files.example.lan/', title: 'Files', onClose: vi.fn(), onNewTab: vi.fn() });
    expect(screen.queryByTestId('frame-blank-hint')).toBeNull();
  });
});
