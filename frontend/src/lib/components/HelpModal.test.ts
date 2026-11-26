import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import HelpModal from './HelpModal.svelte';

// Search's Locate way (a click, or Shift+Enter; owner 2026-11-24) is listed in Help, so it is
// found without reading the guide (consistency audit: "Show a tile on its dashboard").
describe('HelpModal', () => {
  it('lists Search\'s Locate shortcut beside Search', () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    render(HelpModal, { onClose: () => {} });
    const row = screen.getByTestId('help-search-locate');
    expect(row).toHaveTextContent(/Shift\s*\+\s*Enter/);
    expect(row).toHaveTextContent(/^Click/);
    expect(row).toHaveTextContent(/Enter opens it/);
    expect(row).toHaveTextContent(/Locate/);
  });

  it('says Search can switch between this dashboard and all dashboards, remembered in this browser', () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    render(HelpModal, { onClose: () => {} });
    const row = screen.getByTestId('help-search-scope');
    expect(row).toHaveTextContent(/This dashboard/);
    expect(row).toHaveTextContent(/All dashboards/);
    expect(row).toHaveTextContent(/This browser remembers both choices/);
    expect(row).toHaveTextContent(/Search tabs, folders and tiles/);
    expect(row).toHaveTextContent(/All, Tabs, Folders and Tiles/);
  });

  it('says what a backup holds, where to manage backups, and that it is not encrypted', async () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    const { container } = render(HelpModal, { onClose: () => {} });
    await fireEvent.click(screen.getByRole('button', { name: /Features/ }));
    const text = (container.ownerDocument.body.textContent ?? '').replace(/\s+/g, ' ');
    expect(text).toContain("HOPS backs up your dashboards and settings when it starts and before every change. Restore or download backups, or add one from a file, in Settings › Backups. A backup isn't encrypted, so keep a downloaded one somewhere private.");
  });
});
