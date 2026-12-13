import { describe, it, expect, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '$lib/generated/wire';
vi.mock('$lib/utils/api', async (orig) => ({
  ...(await orig<typeof import('$lib/utils/api')>()),
  getConfig: vi.fn(),
  exportConfig: vi.fn()
}));
import { render, screen } from '@testing-library/svelte';
import ExportModal from './ExportModal.svelte';
import { config } from '$lib/stores/config';
import type { Config } from '$lib/types';

afterEach(() => config.set(null));

describe('ExportModal (m7)', () => {
  it('counts and lists every dashboard (the free-layout Showcase included), each exportable, in display order', () => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [
        { id: 'd2', name: 'Work', path: '/work', position: 1, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] },
        { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] },
        { id: 'v3d', name: 'Fancy', path: '/fancy', position: 2, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [{ id: 'f', name: 'F', stopsStatusChecks: false, items: [] }] }
      ]
    } as Config);
    render(ExportModal, { onClose: () => {} });
    expect(screen.getByRole('button', { name: /Export all \(3 dashboards\)/ })).toBeInTheDocument();
    for (const n of ['Home', 'Work', 'Fancy']) expect(screen.getByText(n)).toBeInTheDocument();
    expect(screen.getByText('/fancy')).toBeInTheDocument();
    const items = Array.from(document.querySelectorAll('.dashboard-item'));
    expect(items.map((i) => i.querySelector('.dashboard-name')?.textContent)).toEqual(['Home', 'Work', 'Fancy']);
    const fancy = screen.getByText('Fancy').closest('.dashboard-item') as HTMLElement;
    expect(fancy.textContent).not.toMatch(/view-only/i);
    expect(fancy.querySelector('button')).not.toBeNull();
  });
});

describe('ExportModal with only the index of the other dashboards', () => {
  it('a failed load of every dashboard is said, and nothing is exported', async () => {
    const api = await import('$lib/utils/api');
    const { config, resetPartialLoadingForTests } = await import('$lib/stores/config');
    const { toast } = await import('$lib/stores/toast');
    const { render, screen, fireEvent, waitFor } = await import('@testing-library/svelte');
    const { default: ExportModal } = await import('./ExportModal.svelte');
    const err = vi.spyOn(toast, 'error');
    resetPartialLoadingForTests();
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [
      { id: 'a', name: 'A', path: '/a', position: 0, adminOnly: false, revision: 1, tabs: [] },
      { id: 'b', name: 'B', path: '/b', position: 0, adminOnly: false, revision: 1, partial: true }
    ] } as never);
    vi.mocked(api.getConfig).mockRejectedValue(new Error('HOPS hit an error'));
    render(ExportModal, { onClose: () => {} });
    await fireEvent.click(screen.getByRole('button', { name: /Export all/ }));
    await waitFor(() => expect(err).toHaveBeenCalledWith("Couldn't export: couldn't load all your dashboards: HOPS hit an error"));
    expect(api.exportConfig).not.toHaveBeenCalled();
    resetPartialLoadingForTests();
    config.set(null);
  });
});

describe('ExportModal: one export, its reason on failure, and the unsaved-changes note (audit #5)', () => {
  const home = () => ({ id: 'd1', name: 'Home', path: '/home', position: 0, revision: 4, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [] }] });

  it('a failed export shows its reason in the dialog (and the toast), never only "Couldn\'t export"', async () => {
    const api = await import('$lib/utils/api');
    const { toast } = await import('$lib/stores/toast');
    const { fireEvent, waitFor } = await import('@testing-library/svelte');
    const err = vi.spyOn(toast, 'error');
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home()] } as never);
    vi.mocked(api.exportConfig).mockRejectedValue(new Error('Server error (500): disk full'));
    const onClose = vi.fn();
    render(ExportModal, { onClose });
    await fireEvent.click(screen.getByRole('button', { name: 'Export Home' }));
    expect(await screen.findByTestId('export-error')).toHaveTextContent("Couldn't export: Server error (500): disk full");
    await waitFor(() => expect(err).toHaveBeenCalledWith("Couldn't export: Server error (500): disk full"));
    await fireEvent.click(screen.getByRole('button', { name: /Export all/ }));
    await waitFor(() => expect(api.exportConfig).toHaveBeenCalledTimes(2));
    expect(screen.getByRole('alert')).toHaveTextContent("Couldn't export: Server error (500): disk full");
    expect(onClose).not.toHaveBeenCalled();
  });

  it('HOPS\'s refusal that already says "Couldn\'t export" is said once, not "Couldn\'t export: Couldn\'t export"', async () => {
    const api = await import('$lib/utils/api');
    const { toast } = await import('$lib/stores/toast');
    const { fireEvent, waitFor } = await import('@testing-library/svelte');
    const err = vi.spyOn(toast, 'error');
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home()] } as never);
    vi.mocked(api.exportConfig).mockRejectedValue(new Error("Couldn't export: there are no dashboards yet, so there is nothing to export. To make one, click New dashboard on Settings › Dashboards."));
    render(ExportModal, { onClose: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: /Export all/ }));
    await waitFor(() => expect(err).toHaveBeenCalledWith("Couldn't export: there are no dashboards yet, so there is nothing to export. To make one, click New dashboard on Settings › Dashboards"));
  });

  it('the unsaved-changes note shows only while the edit session has changes, and its Save saves the draft', async () => {
    const api = await import('$lib/utils/api');
    const { fireEvent, waitFor } = await import('@testing-library/svelte');
    const { begin, apply, resetEditSessionForTests } = await import('$lib/stores/editSession');
    const { LAYOUT_VERSION } = await import('$lib/layout/geometry');
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home()] } as never);
    try {
      // No session: no note.
      const r1 = render(ExportModal, { onClose: () => {} });
      expect(screen.queryByTestId('export-unsaved')).toBeNull();
      r1.unmount();
      // A clean session: still no note.
      begin('d1');
      const r2 = render(ExportModal, { onClose: () => {} });
      expect(screen.queryByTestId('export-unsaved')).toBeNull();
      // Unsaved changes: the note says the export is the saved version, and offers Save.
      apply('Rename', (d) => ({ ...d, name: 'Home 2' }));
      const note = await screen.findByTestId('export-unsaved');
      expect(note).toHaveTextContent("Your unsaved changes aren't in the export. Save first to include them.");
      const saveDashboardV3 = vi.spyOn(api, 'saveDashboardV3').mockResolvedValue({
        revision: 5, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...home(), name: 'Home 2', revision: 5 }] }
      } as never);
      await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
      await waitFor(() => expect(screen.queryByTestId('export-unsaved')).toBeNull());
      expect(saveDashboardV3).toHaveBeenCalledWith('d1', expect.objectContaining({ name: 'Home 2' }), 4);
      r2.unmount();
    } finally {
      resetEditSessionForTests();
    }
  });
});
