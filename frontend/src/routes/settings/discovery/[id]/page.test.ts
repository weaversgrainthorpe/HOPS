import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, waitFor, fireEvent, screen, within } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$app/state', () => ({ page: { params: { id: 's1' }, url: new URL('http://localhost/settings/discovery/s1') } }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getScan: vi.fn(),
  getScanDiff: vi.fn(),
  updateScanResult: vi.fn(),
  promoteScan: vi.fn(),
  lookupAddress: vi.fn(),
}));

import * as api from '$lib/utils/api';
import { toast } from '$lib/stores/toast';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function result(id: string, suggestedUrl: string) {
  return {
    id, scanId: 's1', host: '10.0.0.5', port: 80, detectorId: 'x', confidence: 'high', category: 'other',
    suggestedName: `svc-${id}`, suggestedUrl, curateState: 'pending', createdAt: '2026-11-12T10:00:00Z',
  };
}

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  m.getScanDiff.mockResolvedValue({ baselineId: '', new: [], changed: [], gone: [] });
  m.getScan.mockResolvedValue({
    scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 },
    results: [result('r1', 'javascript:alert(1)'), result('r2', 'http://10.0.0.5:80/'), result('r3', 'http://')],
    recentHosts: [], phase: '', warnings: [],
  });
});

describe('discovery results', () => {
  it('discovery open link is not rendered for an unsafe draft url', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tr').length).toBeGreaterThan(3));
    const links = Array.from(container.querySelectorAll('a.open-link'));
    expect(links.some((a) => (a.getAttribute('href') ?? '').toLowerCase().startsWith('javascript:'))).toBe(false);
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['http://10.0.0.5:80/']);
  });
});

// Task 24 (#8): the icon a row shows is the icon its tile gets, and is sent with it.
describe('discovery row icons', () => {
  const scan = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 };
  const favicon = 'data:image/png;base64,iVBORw0KGgo=';
  beforeEach(() => {
    m.updateScanResult.mockResolvedValue({ success: true });
    m.getScan.mockResolvedValue({
      scan,
      results: [
        { ...result('r1', 'https://10.0.0.5:8006/'), confidence: 'low', suggestedIcon: 'proxmox', tileIconUrl: '/api/icons/dashboard/proxmox.svg', rawFingerprint: { favicon_data_url: favicon } },
        { ...result('r2', 'http://10.0.0.6/'), confidence: 'low', suggestedIcon: 'mdi:printer', tileIcon: 'mdi:printer' },
      ],
      recentHosts: [], phase: '', warnings: [],
    });
  });

  it("shows the server's settled icon (never the favicon), and sends exactly it", async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('[data-testid="row-icon"]').length).toBe(2));
    const cells = Array.from(container.querySelectorAll<HTMLElement>('[data-testid="row-icon"]'));
    expect(cells[0].querySelector('img')?.getAttribute('src')).toContain('/api/icons/dashboard/proxmox.svg');
    expect(container.innerHTML).not.toContain(favicon);
    for (const [i, cell] of cells.entries()) {
      const box = container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')[i];
      await fireEvent.click(box);
      await waitFor(() => expect(m.updateScanResult).toHaveBeenCalledTimes(i + 1));
      const sent = m.updateScanResult.mock.calls[i][2].overrides;
      expect({ icon: sent.icon, iconUrl: sent.iconUrl }).toEqual({ icon: cell.dataset.icon, iconUrl: cell.dataset.iconUrl });
    }
    expect(m.updateScanResult.mock.calls[0][2].overrides).toMatchObject({ icon: '', iconUrl: '/api/icons/dashboard/proxmox.svg' });
    expect(m.updateScanResult.mock.calls[1][2].overrides).toMatchObject({ icon: 'mdi:printer', iconUrl: '' });
  });
});

// Task 24 (#8): Edit… opens the tile dialog for a row; Done keeps its values on the row, and Add
// creates each ticked row's tile with its own values.
describe('editing a discovery row with the tile dialog', () => {
  const scan = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 };
  beforeEach(() => {
    m.updateScanResult.mockResolvedValue({ success: true });
    m.promoteScan.mockResolvedValue({ promoted: 2, dashboardPath: '' });
    m.lookupAddress.mockResolvedValue({ host: '10.0.0.5', reached: true, name: 'X', nameSource: 'title' });
    m.getScan.mockResolvedValue({
      scan,
      results: [
        { ...result('r1', 'https://10.0.0.5:8006/'), confidence: 'low', tileIconUrl: '/api/icons/dashboard/proxmox.svg', suggestedDesc: 'Hypervisor' },
        { ...result('r2', 'http://10.0.0.6/'), host: '10.0.0.6', confidence: 'low', tileIcon: 'mdi:printer' },
      ],
      recentHosts: [], phase: '', warnings: [],
    });
  });

  async function openEdit(container: HTMLElement, i: number) {
    await waitFor(() => expect(container.querySelectorAll('button.edit-row').length).toBe(2));
    await fireEvent.click(container.querySelectorAll<HTMLButtonElement>('button.edit-row')[i]);
    return screen.findByRole('dialog', { name: 'Edit the tile to add' });
  }

  it('Edit… opens the tile dialog prefilled from the row, with Done and no dashboard-only controls', async () => {
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    expect((within(dlg).getByLabelText('Name *') as HTMLInputElement).value).toBe('svc-r1');
    expect((within(dlg).getByLabelText('Address *') as HTMLInputElement).value).toBe('https://10.0.0.5:8006/');
    expect((within(dlg).getByLabelText('Description') as HTMLInputElement).value).toBe('Hypervisor');
    expect(within(dlg).getByTestId('icon-summary-text').textContent).toContain('Dashboard icon: proxmox');
    expect(within(dlg).getByRole('button', { name: 'Done' })).toBeTruthy();
    expect(within(dlg).queryByRole('button', { name: /Move or copy/ })).toBeNull();
    expect(within(dlg).queryByRole('button', { name: 'Delete' })).toBeNull();
    expect(within(dlg).queryByRole('button', { name: 'Duplicate' })).toBeNull();
    const types = Array.from((within(dlg).getByLabelText('Tile type') as HTMLSelectElement).options).map((o) => o.value);
    expect(types).toEqual(['link', 'ssh']);
  });

  it('Done stores the values on the row: saved, marked edited, the new name and icon shown', async () => {
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Name *'), { target: { value: 'Cluster' } });
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'The cluster' } });
    await fireEvent.input(within(dlg).getByLabelText('Away address (optional)'), { target: { value: 'https://pve.example.invalid/' } });
    await fireEvent.change(within(dlg).getByLabelText('Open mode'), { target: { value: 'iframe' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'No icon' }));
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(m.updateScanResult).toHaveBeenCalled());
    const [, rid, body] = m.updateScanResult.mock.calls.at(-1)!;
    expect(rid).toBe('r1');
    expect(body.overrides).toMatchObject({
      edited: true, name: 'Cluster', url: 'https://10.0.0.5:8006/', description: 'The cluster',
      awayUrl: 'https://pve.example.invalid/', openMode: 'iframe', icon: '', iconUrl: '', noIcon: true,
    });
    expect(screen.queryByRole('dialog', { name: 'Edit the tile to add' })).toBeNull();
    const row = container.querySelectorAll('tbody tr')[0] as HTMLElement;
    expect(within(row).getByTestId('row-edited').textContent).toBe('edited');
    expect((within(row).getByLabelText(/Name of the tile/) as HTMLInputElement).value).toBe('Cluster');
    expect(within(row).getByTestId('row-icon').querySelector('img')).toBeNull(); // No icon, as chosen
  });

  it("a value HOPS refuses at Done shows in the dialog, which stays open; the row keeps its old values", async () => {
    const refusal = 'The settings for "svc-r1" at https://10.0.0.5:8006/ were refused: Status check › Only these answers: "abc": not a status code or range; use numbers like 404 or 200-299. Change it and click Done.';
    m.updateScanResult.mockRejectedValueOnce(new Error(refusal));
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Name *'), { target: { value: 'Cluster' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(within(dlg).getByTestId('entry-save-error').textContent).toBe(refusal));
    expect(screen.getByRole('dialog', { name: 'Edit the tile to add' })).toBeTruthy();
    const row = container.querySelectorAll('tbody tr')[0] as HTMLElement;
    expect(within(row).queryByTestId('row-edited')).toBeNull();
    expect((within(row).getByLabelText(/Name of the tile/) as HTMLInputElement).value).toBe('svc-r1');
  });

  it('adding several ticked rows keeps each row\'s edits', async () => {
    const { container } = render(Page);
    let dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'first' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Done' }));
    dlg = await openEdit(container, 1);
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'second' } });
    await fireEvent.change(within(dlg).getByLabelText('Open mode'), { target: { value: 'sametab' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Done' }));
    for (const box of container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')) await fireEvent.click(box);
    m.updateScanResult.mockClear();
    await fireEvent.click(screen.getByRole('button', { name: 'Add 2 to dashboard' }));
    const add = await screen.findByRole('dialog', { name: 'Add 2 tiles to a dashboard' });
    await fireEvent.click(within(add).getByLabelText('A new dashboard'));
    await fireEvent.input(within(add).getByLabelText('New dashboard name'), { target: { value: 'Found' } });
    await fireEvent.input(within(add).getByLabelText('New tab name'), { target: { value: 'Main' } });
    await fireEvent.click(within(add).getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(m.promoteScan).toHaveBeenCalled());
    const sent = Object.fromEntries(m.updateScanResult.mock.calls.map(([, id, b]) => [id, b.overrides]));
    expect(sent.r1).toMatchObject({ edited: true, description: 'first', iconUrl: '/api/icons/dashboard/proxmox.svg' });
    expect(sent.r2).toMatchObject({ edited: true, description: 'second', openMode: 'sametab', icon: 'mdi:printer' });
    expect(m.promoteScan.mock.calls[0][2]).toEqual(['r1', 'r2']);
  });
});

// Task 24 (E): near its end a scan replaces rows found by address with the same service found by its
// name on the domain. The page drops them on completion (the tick moves to the replacement), and an
// Add that meets one says so once, in words.
describe('rows the scan replaces', () => {
  const base = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', progressTotal: 2, progressDone: 1 };
  const direct = { ...result('r1', 'http://10.0.0.5:3000/'), detectorId: 'core/grafana', confidence: 'low', suggestedName: 'Grafana' };
  const other = { ...result('r2', 'http://10.0.0.6/'), host: '10.0.0.6', confidence: 'low' };
  const byName = {
    ...result('r3', 'https://grafana.example.lan/'), detectorId: 'dns/forward', confidence: 'low', suggestedName: 'Grafana',
    rawFingerprint: { matchedCore: 'core/grafana' }, createdAt: '2026-11-12T10:05:00Z',
  };

  it('drops a vanished row when the scan completes, moving its tick to the replacement, and says so', async () => {
    m.updateScanResult.mockResolvedValue({ success: true });
    m.getScan
      .mockResolvedValueOnce({ scan: { ...base, state: 'running' }, results: [direct, other], recentHosts: [], phase: '', warnings: [] })
      .mockResolvedValueOnce({ scan: { ...base, state: 'complete' }, results: [byName], recentHosts: [], phase: '', warnings: [] })
      .mockResolvedValue({
        scan: { ...base, state: 'complete' }, results: [other, byName], recentHosts: [], phase: '', warnings: [],
        replaced: { r1: { name: 'Grafana', url: 'http://10.0.0.5:3000/', byId: 'r3', byName: 'Grafana', byUrl: 'https://grafana.example.lan/' } },
      });
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody tr').length).toBe(2));
    await fireEvent.click(container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')[0]); // tick Grafana (by address)
    await waitFor(() => expect(screen.getByTestId('list-notice').textContent).toContain(
      '1 of the ticked results was replaced while the scan finished (the same service was found by its name on your domain). The list has been refreshed and the ticks and edits moved to the new rows'), { timeout: 4000 });
    const rows = Array.from(container.querySelectorAll('tbody tr'));
    expect(rows.length).toBe(2);
    expect(container.innerHTML).not.toContain('http://10.0.0.5:3000/');
    const boxes = container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]');
    expect([boxes[0].checked, boxes[1].checked]).toEqual([false, true]); // r2 as it was, r3 took the tick
    await waitFor(() => expect(m.updateScanResult.mock.calls.some(([, id, b]) => id === 'r3' && b.curateState === 'selected')).toBe(true));
  });

  it('an Add that meets a vanished row shows one message and refreshes the list (no toast per row)', async () => {
    const errSpy = vi.spyOn(toast, 'error');
    let replacedNow = false; // the server deleted r1 after the page listed it
    m.getScan.mockImplementation(async () => ({
      scan: { ...base, state: 'complete' }, results: replacedNow ? [other] : [direct, other], recentHosts: [], phase: '', warnings: [],
    }));
    m.updateScanResult.mockImplementation(async (_s: string, id: string) => {
      if (id === 'r1') throw new Error('1 of the results is no longer in this scan (the scan replaced or removed them after the page listed them). Reload the results, check the ticks and try again.');
      return { success: true };
    });
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody tr').length).toBe(2));
    const boxes = container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]');
    await fireEvent.click(boxes[1]);
    replacedNow = true;
    // r1 is ticked too, but its tick is refused when sent: the page finds it gone, says so once.
    await fireEvent.click(boxes[0]);
    await waitFor(() => expect(screen.getByTestId('list-notice').querySelector('span')!.textContent).toBe(
      '1 of the ticked results was replaced while the scan finished (the same service was found by its name on your domain). The list has been refreshed — check the ticks and press Add again.'));
    expect(screen.getAllByTestId('list-notice').length).toBe(1);
    expect(container.querySelectorAll('tbody tr').length).toBe(1);
    expect(errSpy).not.toHaveBeenCalled();
    errSpy.mockRestore();
  });
});
