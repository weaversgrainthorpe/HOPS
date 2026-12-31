// The Ask each time window (A29-13): it opens the tile's web address, and never an address that isn't one.
import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
vi.mock('#lib/utils/url.ts', async (orig) => ({ ...(await orig<typeof import('#lib/utils/url.ts')>()), safeOpenUrl: vi.fn() }));
import { safeOpenUrl } from '#lib/utils/url.ts';
import PopupModal from './PopupModal.svelte';

describe('the Ask each time window', () => {
  it.each([
    ['Open in new tab', '_blank'],
    ['Open in this tab', '_self']
  ])('%s opens the web address and closes the window', async (name, target) => {
    vi.mocked(safeOpenUrl).mockClear();
    const onClose = vi.fn();
    render(PopupModal, { url: 'nas.lan:5000', title: 'NAS', onClose });
    const link = screen.getByRole('link', { name });
    expect(link).toHaveAttribute('href', 'https://nas.lan:5000');
    await fireEvent.click(link);
    expect(safeOpenUrl).toHaveBeenCalledWith('https://nas.lan:5000', target);
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("an address that isn't a web one is never a link here, and opens nothing", async () => {
    vi.mocked(safeOpenUrl).mockClear();
    render(PopupModal, { url: 'javascript:alert(1)', title: 'Odd', onClose: () => {} });
    expect(document.querySelectorAll('a[href]')).toHaveLength(0);
    await fireEvent.click(screen.getByText('Open in this tab'));
    expect(safeOpenUrl).not.toHaveBeenCalled();
  });
});
