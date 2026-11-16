import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import HelpModal from './HelpModal.svelte';

// Search's Locate way (Shift+Enter, Shift-click, Ctrl/Cmd-click) is listed in Help, so it is
// found without reading the guide (consistency audit: "Show a tile on its dashboard").
describe('HelpModal', () => {
  it('lists Search\'s Locate shortcut beside Search', () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    render(HelpModal, { onClose: () => {} });
    const row = screen.getByTestId('help-search-locate');
    expect(row).toHaveTextContent(/Shift\s*\+\s*Enter/);
    expect(row).toHaveTextContent(/Shift\s*\+\s*click/);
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
});
