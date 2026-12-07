import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import HelpModal from './HelpModal.svelte';
import { everyLine } from '../../test/everyLine';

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

  it('says when HOPS takes a backup, where to manage backups, that it never holds the password, and that it is not encrypted', async () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    const { container } = render(HelpModal, { onClose: () => {} });
    await fireEvent.click(screen.getByRole('button', { name: /Features/ }));
    const text = (container.ownerDocument.body.textContent ?? '').replace(/\s+/g, ' ');
    expect(text).toContain(
      "HOPS takes a backup when it starts, before each change is saved, and before an upgrade, a restore or a factory reset. Restore or download backups, or add one from a file, in Settings › Backups. A backup never holds the admin password: Restore asks for a new one. A downloaded backup isn't encrypted and holds any password typed into a tile's address, so keep it somewhere private. HOPS keeps every backup you pin, plus your newest N others. N is Number of backups kept: 100 unless you change it in Settings › Global settings › Backups. The pin is on each backup's row."
    );
    expect(text).not.toMatch(/of every kind together|kept until you delete it\. Before/);
  });

  // Review 3.6c list r11, R11-11 (R29 4): the Logs line names the buttons Settings › Logs has.
  it('names the Logs page\'s own buttons', async () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    const { container } = render(HelpModal, { onClose: () => {} });
    await fireEvent.click(screen.getByRole('button', { name: /Features/ }));
    const text = (container.ownerDocument.body.textContent ?? '').replace(/\s+/g, ' ');
    expect(text).toContain(
      'Settings › Logs shows what HOPS has been doing, with Copy, Download text and Download JSON Lines for when you ask for help.'
    );
  });

  // Review 3.6c list r20, R20-2 (R29 4, tenet 12): About HOPS's line says where it is the one way (ABOUT_BUTTON_WHERE),
  // as About HOPS may be in the bar's ☰ menu on a phone or a crowded bar, and the dot can be on ☰ too.
  it("says where About HOPS is the one way, with the dot on ⓘ or on ☰", async () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    const { container } = render(HelpModal, { onClose: () => {} });
    await fireEvent.click(screen.getByRole('button', { name: /Features/ }));
    const text = (container.ownerDocument.body.textContent ?? '').replace(/\s+/g, ' ');
    const want =
      "About HOPS (the ⓘ in the top bar, or in its ☰ menu) shows this HOPS's version, its data folder, and what the last Check now found out about a newer HOPS on GitHub, and when, with a link to what's new and how to upgrade. A dot on ⓘ (or on ☰, when About HOPS is in its menu) means that check found one. HOPS never checks GitHub by itself: only an admin pressing Check now asks. It sends nothing about you; GitHub sees this server's IP address.";
    expect(text).toContain(want);
    expect(text).not.toContain('The ⓘ button in the top bar');
    everyLine('Help, About HOPS', want);
  });
});
