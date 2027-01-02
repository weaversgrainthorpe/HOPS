import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import IframeModal from './IframeModal.svelte';

// R3.6-IH: a site that doesn't let other pages show it leaves the window blank, and the page can't tell; one line
// says so, with the way out. Only for a site outside HOPS: HOPS never opens itself in a new tab (R8, review IH-3a).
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

  it("no Open in a new tab for a HOPS page: HOPS never opens itself in a new tab", () => {
    for (const url of ['/network', `${location.origin}/x`]) {
      const { unmount } = render(IframeModal, { url, title: 'Here', onClose: vi.fn(), onNewTab: vi.fn() });
      expect(screen.queryByRole('button', { name: 'Open in a new tab' }), url).toBeNull();
      expect(screen.queryByTestId('frame-blank-hint'), url).toBeNull();
      unmount();
    }
  });

  it('is drawn at the top of the page, not inside the tile that opened it', () => {
    const host = document.createElement('div');
    document.body.appendChild(host);
    render(IframeModal, { target: host, props: { url: 'https://nas.example.lan/', title: 'NAS', onClose: vi.fn(), onNewTab: vi.fn() } });
    const backdrop = screen.getByRole('dialog').parentElement!;
    expect(backdrop.parentElement).toBe(document.body);
    expect(host.contains(backdrop)).toBe(false);
  });

  // Task 9.30, A30-5: the frame was left out of what Tab can reach, so the last button sent the focus back to the first
  // and the site could be looked at but not used from the keyboard.
  it('Tab goes from the last button into the site, and Shift+Tab from Close goes there too', async () => {
    render(IframeModal, { url: 'https://nas.example.lan/', title: 'NAS', onClose: vi.fn(), onNewTab: vi.fn() });
    const last = screen.getByRole('button', { name: 'Open in a new tab' });
    last.focus();
    // Left to the browser, whose next stop after the last button is the frame (fireEvent: false = the page stopped it).
    expect(await fireEvent.keyDown(last, { key: 'Tab' })).toBe(true);
    expect(document.activeElement).toBe(last);
    const close = screen.getByRole('button', { name: /close/i });
    close.focus();
    await fireEvent.keyDown(close, { key: 'Tab', shiftKey: true });
    expect(document.activeElement).toBe(screen.getByTitle('NAS'));
  });

  // Task 9.97 (F8): Tab from the last thing in the page went on to the dashboard the window covers.
  it('Tab out of the end of the page goes round to Close; the marker that does it is unseen and unannounced', () => {
    render(IframeModal, { url: 'https://nas.example.lan/', title: 'NAS', onClose: vi.fn(), onNewTab: vi.fn() });
    const frame = screen.getByTitle('NAS');
    const end = screen.getByRole('dialog').querySelector<HTMLElement>('[data-trap-end]')!;
    expect(frame.compareDocumentPosition(end) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(end.getAttribute('aria-hidden')).toBe('true');
    expect(end.textContent).toBe('');
    end.focus();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: /close/i }));
  });

  it('no marker when no page is shown', () => {
    render(IframeModal, { url: 'ftp://files.example.lan/', title: 'Files', onClose: vi.fn(), onNewTab: vi.fn() });
    expect(screen.getByRole('dialog').querySelector('[data-trap-end]')).toBeNull();
  });
});
