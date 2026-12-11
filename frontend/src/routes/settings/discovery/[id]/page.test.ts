import { onTab } from '../../../../test/wireShape';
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
// Locate on a row's "Already a tile" list is the shared reveal (Task 146).
vi.mock('$lib/utils/showIt', async () => ({
  ...(await vi.importActual<object>('$lib/utils/showIt')),
  showOnDashboard: vi.fn(),
}));
// The dashboards are read by the test itself (setLayout): Already on your dashboards (Task 142, 146) reads them.
vi.mock('$lib/stores/config', async () => ({
  ...(await vi.importActual<object>('$lib/stores/config')),
  loadConfig: vi.fn(async () => {}),
}));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getDiscoveryCategories: vi.fn(),
  getScan: vi.fn(),
  getScanDiff: vi.fn(),
  updateScanResult: vi.fn(),
  promoteScan: vi.fn(),
  lookupAddress: vi.fn(),
  cancelScan: vi.fn(),
  createScan: vi.fn(),
}));

import * as api from '$lib/utils/api';
import { categoryList } from '../../../../test/discoveryCategoryFixture';
import { toast } from '$lib/stores/toast';
import Page from './+page.svelte';
import { config, configError, otherDashboards } from '$lib/stores/config';
import { showOnDashboard } from '$lib/utils/showIt';
import type { TreeConfig } from '$lib/types/layout';

/** The dashboards the page reads (whole, as loadConfig leaves them). */
function setLayout(dashboards: unknown[] = []) {
  config.set({ layoutVersion: 2, dashboards } as unknown as TreeConfig);
  configError.set(null);
  otherDashboards.set('ready');
}

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function result(id: string, suggestedUrl: string) {
  return {
    id, scanId: 's1', host: '10.0.0.5', port: 80, detectorId: 'x', confidence: 'high', category: 'other',
    suggestedName: `svc-${id}`, suggestedUrl, curateState: 'pending', createdAt: '2026-11-12T10:00:00Z',
  };
}

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  setLayout();
  m.getScanDiff.mockResolvedValue({ baselineId: '', new: [], changed: [], gone: [] });
  m.getDiscoveryCategories.mockResolvedValue(categoryList());
  m.getScan.mockResolvedValue({
    scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 },
    results: [result('r1', 'javascript:alert(1)'), result('r2', 'http://10.0.0.5:80/'), result('r3', 'http://')],
    recentHosts: [], phase: '', warnings: [],
  });
});

describe('discovery results', () => {
  it('the open icon sits inside the Tile address box: a link for a safe address, disabled for a bad one', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tr').length).toBeGreaterThan(3));
    // Never a link that runs script.
    const links = Array.from(container.querySelectorAll('a.open-link'));
    expect(links.some((a) => (a.getAttribute('href') ?? '').toLowerCase().startsWith('javascript:'))).toBe(false);
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['http://10.0.0.5:80/']);
    // It sits inside the address box's wrapper, in a new tab, and says which row it opens.
    expect(links[0].closest('.input-with-icon')?.querySelector('input')).toHaveValue('http://10.0.0.5:80/');
    expect(links[0]).toHaveAttribute('target', '_blank');
    expect(links[0]).toHaveAttribute('aria-label', 'Open svc-r2 in a new tab');
    expect(links[0]).toHaveAttribute('title', 'Open this address in a new tab');
    // 'javascript:' is never a link (it gets the Copy icon); 'http://' is no address at all: a disabled icon says why.
    const off = Array.from(container.querySelectorAll<HTMLButtonElement>('button.open-link'));
    expect(off.map((b) => b.disabled)).toEqual([true]);
    expect(off[0]).toHaveAttribute('title', 'Not a web address HOPS can open');
    expect(off[0].closest('.input-with-icon')).not.toBeNull();
  });

  it('the old Open button is gone from the actions line', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tr').length).toBeGreaterThan(3));
    for (const line of Array.from(container.querySelectorAll('.row-actions'))) {
      expect(line.querySelector('a, .open-link')).toBeNull();
      expect(line.textContent).not.toMatch(/\bOpen\b|\bCopy\b/);
    }
  });

  it('a non-web address shows the Copy icon in the box, which copies it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    m.getScan.mockResolvedValue({
      scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 },
      results: [result('r1', 'postgres://10.0.0.5:5432')],
      recentHosts: [], phase: '', warnings: [],
    });
    const { container } = render(Page);
    const btn = await screen.findByRole('button', { name: 'Copy the address of svc-r1' });
    expect(btn.closest('.input-with-icon')).not.toBeNull();
    expect(container.querySelector('.row-actions')?.contains(btn)).toBe(false);
    await fireEvent.click(btn);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('postgres://10.0.0.5:5432'));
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
    // Drawn in its version for the (default dark) theme (Task 115); what is sent is the settled icon itself.
    expect(cells[0].querySelector('img')?.getAttribute('src')).toContain('/api/icons/dashboard/proxmox-light.svg');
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

// Task 114: answers that weren't web pages are counted on the scan's page, in one calm information
// line (never a warning) that links to them in Diagnostics › Not listed; a count that couldn't be read
// is said.
describe('discovery results: answers not listed', () => {
  const scan = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '192.0.2.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 };
  it('says how many, with a link to that scan in Diagnostics', async () => {
    m.getScan.mockResolvedValue({ scan, results: [], recentHosts: [], phase: '', warnings: [], leftOutCount: 37 });
    render(Page);
    const note = await screen.findByTestId('left-out-note');
    expect(note.classList.contains('tone-info')).toBe(true);
    expect(note.getAttribute('role')).toBe('status');
    expect(note.textContent).toMatch(/37 other answers weren't web pages, so they aren't listed\.\s*See them in Discovery › Diagnostics\./);
    expect(within(note).getByRole('link', { name: 'Discovery › Diagnostics' }).getAttribute('href')).toBe('/settings/discovery/diagnostics?scan=s1#not-listed');
  });
  it('says nothing when none were left out', async () => {
    m.getScan.mockResolvedValue({ scan, results: [], recentHosts: [], phase: '', warnings: [], leftOutCount: 0 });
    render(Page);
    await screen.findAllByText(/192\.0\.2\.0\/24/);
    expect(screen.queryByTestId('left-out-note')).toBeNull();
  });
  it("a count that couldn't be read is said, with Retry", async () => {
    m.getScan.mockResolvedValue({ scan, results: [], recentHosts: [], phase: '', warnings: [], leftOutError: "Couldn't count the answers that weren't web pages: busy. Reload the page." });
    render(Page);
    expect(await screen.findByText(/Couldn't count the answers that weren't web pages: busy/)).toBeInTheDocument();
    expect(screen.queryByTestId('left-out-note')).toBeNull();
  });
});

// Recognising apps by their icon was removed (3.2): rows carry no icon-match notes or Recognise this
// icon…. A site with no icon is normal (Task 114): no row says its icon couldn't be read; the blank
// placeholder says "This site has no icon" on hover and to a screen reader.
describe('discovery rows: site icons', () => {
  beforeEach(() => {
    m.getScan.mockResolvedValue({
      scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '192.0.2.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 },
      results: [
        { ...result('r1', 'http://192.0.2.6/'), detectorId: 'core/http-fallback', confidence: 'low', rawFingerprint: { favicon_failed: true } },
        { ...result('r2', 'http://192.0.2.7/'), detectorId: 'core/http-fallback', confidence: 'low', rawFingerprint: { favicon_data_url: 'data:image/png;base64,iVBORw0KGgo=' }, tileIconUrl: 'data:image/png;base64,iVBORw0KGgo=' },
      ],
      recentHosts: [], phase: '', warnings: [],
    });
  });

  it("no Recognise this icon…, icon-match note or icon message; the placeholder says the site has no icon", async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('[data-testid="row-icon"]').length).toBe(2));
    expect(screen.queryByRole('button', { name: /Recognise this icon/ })).toBeNull();
    expect(container.textContent).not.toMatch(/Matched by its icon|Icon not checked|couldn't be read|icon couldn't/);
    const cells = Array.from(container.querySelectorAll('[data-testid="row-icon"]'));
    const placeholder = within(cells[0] as HTMLElement).getByRole('img', { name: 'This site has no icon' });
    expect(placeholder.getAttribute('title')).toBeNull(); // rulebook 33: the HOPS hover card, never a native title
    expect(within(cells[1] as HTMLElement).queryByRole('img', { name: 'This site has no icon' })).toBeNull();
    expect(cells[1].querySelector('img.row-icon')).not.toBeNull();
  });
});

// Task 24 (#8): Edit… opens the tile dialog for a row; Save keeps its values on the row, and Add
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
    return screen.findByRole('dialog', { name: /^Edit the tile to add: / });
  }

  it('Edit… opens the tile dialog prefilled from the row, with Save and no dashboard-only controls', async () => {
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    expect((within(dlg).getByLabelText('Name *') as HTMLInputElement).value).toBe('svc-r1');
    expect((within(dlg).getByLabelText('Address *') as HTMLInputElement).value).toBe('https://10.0.0.5:8006/');
    expect((within(dlg).getByLabelText('Description') as HTMLInputElement).value).toBe('Hypervisor');
    // Its icon is set once it is added (controller ruling, 2026-12-01, until 3.7): no icon field for a row.
    expect(within(dlg).queryByTestId('icon-summary-text')).toBeNull();
    expect(within(dlg).getByRole('button', { name: 'Save' })).toBeTruthy();
    expect(within(dlg).queryByRole('button', { name: /Move or copy/ })).toBeNull();
    expect(within(dlg).queryByRole('button', { name: 'Delete' })).toBeNull();
    expect(within(dlg).queryByRole('button', { name: 'Duplicate' })).toBeNull();
    const types = Array.from((within(dlg).getByLabelText('Tile type') as HTMLSelectElement).options).map((o) => o.value);
    expect(types).toEqual(['link', 'ssh']);
  });

  it('Save stores the values on the row: saved, marked edited, the new name shown; the row keeps its icon', async () => {
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Name *'), { target: { value: 'Cluster' } });
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'The cluster' } });
    // Until Discovery moves to the new storage (3.7), how it opens, its away address, its status check and its icon
    // are set after the tile is added (controller rulings, 2026-12-01): not offered for a row, and the dialog says so.
    expect(within(dlg).queryByLabelText('Away address (optional)')).toBeNull();
    expect(within(dlg).queryByLabelText('When clicked, open')).toBeNull();
    expect(within(dlg).queryByRole('group', { name: 'Status check' })).toBeNull();
    expect(within(dlg).getByTestId('row-link-settings-note').textContent).toBe(
      'How it opens, its away address, its status check and its icon are set once it is added: on its dashboard, in edit mode, right-click the tile and choose its Edit…'
    );
    expect(within(dlg).queryByRole('button', { name: 'No icon' })).toBeNull();
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(m.updateScanResult).toHaveBeenCalled());
    const [, rid, body] = m.updateScanResult.mock.calls.at(-1)!;
    expect(rid).toBe('r1');
    expect(body.overrides).toMatchObject({
      edited: true, name: 'Cluster', url: 'https://10.0.0.5:8006/', description: 'The cluster', icon: '', iconUrl: '/api/icons/dashboard/proxmox.svg'
    });
    expect(body.overrides).not.toHaveProperty('noIcon');
    for (const k of ['link', 'openMode', 'awayUrl', 'statusCheck']) expect(body.overrides).not.toHaveProperty(k);
    expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).toBeNull();
    const row = container.querySelectorAll('tbody.result tr.fields')[0] as HTMLElement;
    expect(within(row).getByTestId('row-edited').textContent).toBe('Edited');
    expect((within(row).getByLabelText(/Name of the tile/) as HTMLInputElement).value).toBe('Cluster');
    expect(within(row).getByTestId('row-icon').querySelector('img')?.getAttribute('src')).toContain('/api/icons/dashboard/proxmox'); // its own, as before
  });

  it("a value HOPS refuses at Save shows in the dialog, which stays open; the row keeps its old values", async () => {
    const refusal = 'The settings for "svc-r1" at https://10.0.0.5:8006/ were refused: Status check › Only these answer codes: "abc" isn\'t a code or range: use numbers like 404 or 200-299. Change it and click Save.';
    m.updateScanResult.mockRejectedValueOnce(new Error(refusal));
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Name *'), { target: { value: 'Cluster' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(within(dlg).getByTestId('entry-save-error').textContent).toBe(refusal));
    expect(screen.getByRole('dialog', { name: /^Edit the tile to add: / })).toBeTruthy();
    const row = container.querySelectorAll('tbody.result tr.fields')[0] as HTMLElement;
    expect(within(row).queryByTestId('row-edited')).toBeNull();
    expect((within(row).getByLabelText(/Name of the tile/) as HTMLInputElement).value).toBe('svc-r1');
  });

  it('adding several ticked rows keeps each row\'s edits', async () => {
    const { container } = render(Page);
    let dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'first' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    dlg = await openEdit(container, 1);
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'second' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    for (const box of container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')) await fireEvent.click(box);
    m.updateScanResult.mockClear();
    await fireEvent.click(screen.getByRole('button', { name: 'Add 2 to dashboard' }));
    const add = await screen.findByRole('dialog', { name: 'Add 2 tiles to a dashboard' });
    await fireEvent.click(within(add).getByLabelText('A new dashboard'));
    await fireEvent.input(within(add).getByLabelText('New dashboard name'), { target: { value: 'Found' } });
    await fireEvent.click(within(add).getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(m.promoteScan).toHaveBeenCalled());
    const sent = Object.fromEntries(m.updateScanResult.mock.calls.map(([, id, b]) => [id, b.overrides]));
    expect(sent.r1).toMatchObject({ edited: true, description: 'first', iconUrl: '/api/icons/dashboard/proxmox.svg' });
    expect(sent.r2).toMatchObject({ edited: true, description: 'second', icon: 'mdi:printer' });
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
    await waitFor(() => expect(container.querySelectorAll('tbody.result tr.fields').length).toBe(2));
    await fireEvent.click(container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')[0]); // tick Grafana – same address
    await waitFor(() => expect(screen.getByTestId('list-notice').textContent).toContain(
      '1 of the ticked results was replaced while the scan finished (the same service was found by its name on your domain). The list has been refreshed and their ticks and changes moved to the new rows'), { timeout: 4000 });
    const rows = Array.from(container.querySelectorAll('tbody.result tr.fields'));
    expect(rows.length).toBe(2);
    expect(container.innerHTML).not.toContain('http://10.0.0.5:3000/');
    const boxes = container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]');
    expect([boxes[0].checked, boxes[1].checked]).toEqual([false, true]); // r2 as it was, r3 took the tick
    await waitFor(() => expect(m.updateScanResult.mock.calls.some(([, id, b]) => id === 'r3' && b.curateState === 'selected')).toBe(true));
  });

  it('a tick that meets a vanished row shows one message and refreshes the list (no toast)', async () => {
    const errSpy = vi.spyOn(toast, 'error');
    let replacedNow = false; // the server deleted r1 after the page listed it
    m.getScan.mockImplementation(async () => ({
      scan: { ...base, state: 'complete' }, results: replacedNow ? [other] : [direct, other], recentHosts: [], phase: '', warnings: [],
    }));
    m.updateScanResult.mockImplementation(async (_s: string, id: string) => {
      if (id === 'r1') throw new api.ResultsGoneError('1 of the results is no longer there (replaced or removed after the page listed them). Reload the results, check the ticks and try again.');
      return { success: true };
    });
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result tr.fields').length).toBe(2));
    const boxes = container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]');
    await fireEvent.click(boxes[1]);
    replacedNow = true;
    // r1 is ticked too, but its tick is refused when sent: the page finds it gone, says so once.
    await fireEvent.click(boxes[0]);
    await waitFor(() => expect(screen.getByTestId('list-notice').querySelector('span')!.textContent).toBe(
      // No replacement is known for it, so no cause is claimed.
      '1 of the ticked results was removed from these results after this page listed them. The list has been refreshed — check the ticks and click Add again.'));
    expect(screen.getAllByTestId('list-notice').length).toBe(1);
    expect(container.querySelectorAll('tbody.result tr.fields').length).toBe(1);
    expect(errSpy).not.toHaveBeenCalled();
    errSpy.mockRestore();
  });
});

describe('Add and rows the scan replaced', () => {
  const base = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', progressTotal: 2, progressDone: 2, state: 'complete' };
  const r1 = { ...result('r1', 'http://10.0.0.5:3000/'), detectorId: 'core/grafana', confidence: 'low', suggestedName: 'Grafana' };
  const r2 = { ...result('r2', 'http://10.0.0.6/'), host: '10.0.0.6', confidence: 'low' };
  const r3 = { ...result('r3', 'https://grafana.example.lan/'), detectorId: 'dns/forward', confidence: 'low', suggestedName: 'Grafana', rawFingerprint: { matchedCore: 'core/grafana' } };

  async function tickAllAndAdd(container: HTMLElement) {
    for (const box of container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')) await fireEvent.click(box);
    await fireEvent.click(screen.getByRole('button', { name: /^Add \d+ to dashboard$/ }));
    const add = await screen.findByRole('dialog', { name: /to a dashboard$/ });
    await fireEvent.click(within(add).getByLabelText('A new dashboard'));
    await fireEvent.input(within(add).getByLabelText('New dashboard name'), { target: { value: 'Found' } });
    await fireEvent.click(within(add).getByRole('button', { name: 'Add' }));
  }

  it("Add refused because a ticked row was replaced: one notice, the list refreshed, no toast", async () => {
    const errSpy = vi.spyOn(toast, 'error');
    let replacedNow = false;
    m.getScan.mockImplementation(async () => ({
      scan: base, results: replacedNow ? [r2, r3] : [r1, r2], recentHosts: [], phase: '', warnings: [],
      ...(replacedNow ? { replaced: { r1: { name: 'Grafana', url: 'http://10.0.0.5:3000/', byId: 'r3', byName: 'Grafana', byUrl: 'https://grafana.example.lan/' } } } : {}),
    }));
    m.updateScanResult.mockResolvedValue({ success: true });
    m.promoteScan.mockImplementation(async () => {
      replacedNow = true;
      throw new api.ResultsGoneError('1 of the results is no longer there: the scan replaced "Grafana" at http://10.0.0.5:3000/ (now "Grafana" at https://grafana.example.lan/) when it found the same service by its name on your domain. Reload the results, check the ticks and try again. Nothing was added.');
    });
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result tr.fields').length).toBe(2));
    await tickAllAndAdd(container);
    await waitFor(() => expect(screen.getByTestId('list-notice').querySelector('span')!.textContent).toBe(
      '1 of the ticked results was replaced while the scan finished (the same service was found by its name on your domain). The list has been refreshed and their ticks and changes moved to the new rows: check them and click Add again.'));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /to a dashboard$/ })).toBeNull());
    expect(container.innerHTML).not.toContain('http://10.0.0.5:3000/');
    expect(errSpy).not.toHaveBeenCalled();
    errSpy.mockRestore();
  });

  it('another refusal at Add is shown as it is, never hidden behind the vanished-row notice', async () => {
    const errSpy = vi.spyOn(toast, 'error');
    m.getScan.mockResolvedValue({ scan: base, results: [r1, r2], recentHosts: [], phase: '', warnings: [] });
    m.updateScanResult.mockResolvedValue({ success: true });
    m.promoteScan.mockRejectedValue(new Error('The settings for "Grafana" at http://10.0.0.5:3000/ were refused: Away address is "x"; it must be an http(s) address. Click Edit… on that row and change it.'));
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result tr.fields').length).toBe(2));
    await tickAllAndAdd(container);
    await waitFor(() => expect(errSpy).toHaveBeenCalledWith(expect.stringContaining('Away address is "x"')));
    expect(screen.queryByTestId('list-notice')).toBeNull();
    errSpy.mockRestore();
  });

  it('edits on a row that survives the completion reload are kept', async () => {
    m.updateScanResult.mockResolvedValue({ success: true });
    m.lookupAddress.mockResolvedValue({ host: '10.0.0.6', reached: true, name: 'X', nameSource: 'title' });
    let done = false;
    m.getScan.mockImplementation(async (_id: string, since?: string) => ({
      scan: { ...base, state: done ? 'complete' : 'running' },
      results: since ? [] : [r1, r2], recentHosts: [], phase: '', warnings: [],
    }));
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('button.edit-row').length).toBe(2));
    await fireEvent.click(container.querySelectorAll<HTMLButtonElement>('button.edit-row')[1]);
    const dlg = await screen.findByRole('dialog', { name: /^Edit the tile to add: / });
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'kept' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(within(container.querySelectorAll('tbody.result tr.fields')[1] as HTMLElement).getByTestId('row-edited')).toBeTruthy());
    const before = m.getScan.mock.calls.length;
    done = true;
    // The completion reload: a whole read after the scan says it has finished.
    await waitFor(() => expect(m.getScan.mock.calls.slice(before).some(([, since]) => !since)).toBe(true), { timeout: 4000 });
    await waitFor(() => expect(within(container.querySelectorAll('tbody.result tr.fields')[1] as HTMLElement).getByTestId('row-edited')).toBeTruthy());
    m.updateScanResult.mockClear();
    await fireEvent.click(container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')[1]);
    await waitFor(() => expect(m.updateScanResult).toHaveBeenCalled());
    expect(m.updateScanResult.mock.calls[0][2].overrides).toMatchObject({ edited: true, description: 'kept' });
  });
});

// Fix round 1 (review I1): the first read failing is said at once, never a blank page.
describe('scan load errors', () => {
  it('a failed first load says which scan and why, with Retry, and Retry shows the scan', async () => {
    const good = await (api.getScan as unknown as () => Promise<unknown>)();
    m.getScan.mockReset();
    m.getScan.mockRejectedValueOnce(new Error('HOPS hit an error'));
    m.getScan.mockResolvedValue(good);
    const { container } = render(Page);
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent("Couldn't load these results: HOPS hit an error.");
    expect(container.querySelectorAll('tr').length).toBe(0);
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }));
    await waitFor(() => expect(container.querySelectorAll('tr').length).toBeGreaterThan(3));
    expect(container.querySelector('[data-load-error]')).toBeNull();
  });
});

// Task 63: the row's Category drop-down is the shared one, filled from the server's list (Other
// first, then A–Z with your own); a category that no longer exists shows as Other with a note.
describe('discovery result categories', () => {
  const scan = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 };
  beforeEach(() => {
    m.getDiscoveryCategories.mockResolvedValue(categoryList([{ ref: 'lab', name: 'Lab', icon: { ref: 'mdi:flask' } }]));
    m.updateScanResult.mockResolvedValue({ success: true });
    m.getScan.mockResolvedValue({
      scan,
      results: [
        { ...result('r1', 'http://10.0.0.5/'), category: 'lab' },
        { ...result('r2', 'http://10.0.0.6/'), category: 'old-lab', categoryNote: 'Its category no longer exists, so it is in Other. Choose another to keep it.' },
      ],
      recentHosts: [], phase: '', warnings: [],
    });
  });

  it("reads the server's list, says where to manage it, and notes a category that no longer exists", async () => {
    render(Page);
    const sel = (await screen.findByLabelText('Category of svc-r1')) as HTMLSelectElement;
    expect(sel.value).toBe('lab');
    const opts = [...sel.options].map((o) => o.textContent);
    expect(opts[0]).toBe('Other');
    expect(opts).toContain('Lab');
    const gone = screen.getByLabelText('Category of svc-r2') as HTMLSelectElement;
    expect(gone.value).toBe('other');
    expect(screen.getByTestId('category-note').textContent).toContain('Its category no longer exists');
    expect(m.updateScanResult).not.toHaveBeenCalled(); // never re-filed until chosen
    // A page with no edit open: an ordinary link, in the same tab (Task 123).
    const link = screen.getByRole('link', { name: 'Categories are managed in Settings › Discovery › Detectors › Manage categories.' });
    expect(link.getAttribute('href')).toBe('/settings/discovery/detectors?manage=categories');
    expect(link.hasAttribute('target')).toBe(false);
    await fireEvent.change(sel, { target: { value: 'media' } });
    await waitFor(() => expect(m.updateScanResult).toHaveBeenCalledWith('s1', 'r1', { category: 'media' }));
  });

  it('an added row (no drop-down) shows only that its category is gone, not "Choose a category"', async () => {
    m.getScan.mockResolvedValue({
      scan,
      results: [{ ...result('r3', 'http://10.0.0.7/'), curateState: 'promoted', category: 'old-lab', categoryNote: 'Its category no longer exists, so it is in Other. Choose another to keep it.' }],
      recentHosts: [], phase: '', warnings: [],
    });
    render(Page);
    const note = await screen.findByTestId('category-note');
    expect(note.textContent).toBe('Its category no longer exists, so it is in Other.');
  });

  it("a category list that couldn't be read shows LoadError with Retry, not a guessed drop-down", async () => {
    m.getDiscoveryCategories.mockRejectedValue(new Error('Server error'));
    render(Page);
    expect(await screen.findByText(/Couldn't load the discovery categories: Server error/)).toBeTruthy();
    expect(screen.queryByLabelText('Category of svc-r1')).toBeNull();
  });
});

// Task 74 fix round 1 (review RT1): on any scan, a first one too, ticked rows the search hides are said.
describe('the search never hides ticked rows quietly', () => {
  it('a first scan: tick all, search, and the line says how many ticked rows are hidden and won\'t be added', async () => {
    render(Page);
    const tickAll = (await screen.findByRole('checkbox', { name: 'Tick all' })) as HTMLInputElement;
    if (!tickAll.checked) await fireEvent.click(tickAll); // high-confidence rows start ticked
    expect(tickAll.checked).toBe(true);
    expect(screen.queryByTestId('hidden-ticked')).toBeNull();
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'svc-r2' } });
    await waitFor(() =>
      expect(screen.getByTestId('hidden-ticked').textContent).toContain("2 ticked results are hidden by the search or filter and won't be added.")
    );
    await fireEvent.click(within(screen.getByTestId('hidden-ticked')).getByRole('button', { name: 'Show all' }));
    await waitFor(() => expect(screen.queryByTestId('hidden-ticked')).toBeNull());
  });
});

describe('a check of the addresses in your file', () => {
  function fileRow(id: string, address: string, url: string, fp: Record<string, unknown> = {}) {
    return { ...result(id, url), host: 'wiki.lan', hostname: 'wiki.lan', detectorId: 'file/site', rawFingerprint: { source: 'file', address, state: 'answered', httpStatus: 200, ...fp } };
  }
  beforeEach(() => {
    m.getScan.mockResolvedValue({
      scan: { id: 's1', createdAt: '2026-11-20T10:00:00Z', cidr: 'from-file', intensity: 'file', label: 'From your file', state: 'complete', progressTotal: 2, progressDone: 2 },
      results: [
        fileRow('f1', 'http://wiki.lan/grafana', 'http://wiki.lan/grafana/', { paths: ['http://wiki.lan/grafana/d/long'] }),
        fileRow('f2', 'sonarr.example.com', 'https://sonarr.example.com/', { behind: ['192.0.2.10:8003'] }),
      ],
      recentHosts: [], phase: '', warnings: [],
    });
  });

  it('says "From your file", offers Check a file (never Check again or Re-scan), and shows each row\'s full address', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result').length).toBe(2));
    expect(container.querySelector('.sub')?.textContent).toMatch(/^\s*From your file · /);
    expect(container.querySelector('.sub')?.textContent).not.toContain('from-file');
    expect(screen.queryByRole('button', { name: 'Re-scan' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Check again' })).toBeNull();
    expect(screen.queryByRole('button', { name: /Edit & re-scan/ })).toBeNull();
    await fireEvent.click(screen.getByTestId('check-a-file'));
    const { goto } = await import('$app/navigation');
    expect(goto).toHaveBeenCalledWith('/settings/discovery/file');
    const hosts = Array.from(container.querySelectorAll('.file-address')).map((e) => e.textContent?.trim());
    expect(hosts).toEqual(['http://wiki.lan/grafana', 'sonarr.example.com']);
    // A file check is never compared with another file's check.
    expect(m.getScanDiff).not.toHaveBeenCalled();
    expect(screen.queryByTestId('diff-bar')).toBeNull();
  });

  it('a name behind your proxy says the address it forwards to', async () => {
    render(Page);
    const notes = await screen.findAllByTestId('behind-note');
    expect(notes.map((n) => n.textContent?.trim())).toEqual(['behind your proxy: 192.0.2.10:8003']);
  });

  it('Task 164: a tile at the forwarded-to address does NOT mark the name row (a tile cares only about its own address); an address checked because its name gave no site says so', async () => {
    setLayout([{ id: 'd1', name: 'Media', path: '/m', position: 0, revision: 1, adminOnly: false, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
      { id: 'x', kind: 'link', name: 'Sonarr', placement: { x: 0, y: 0 }, link: { url: 'http://192.0.2.10:8003', statusCheck: false }, icon: '', size: 'medium' }] }] }]);
    m.getScan.mockResolvedValue({
      scan: { id: 's1', createdAt: '2026-11-20T10:00:00Z', cidr: 'from-file', intensity: 'file', label: 'From your file', state: 'complete', progressTotal: 2, progressDone: 2 },
      results: [
        fileRow('f2', 'sonarr.example.com', 'https://sonarr.example.com/', { behind: ['192.0.2.10:8003'] }),
        fileRow('f3', '192.0.2.11:8004', 'http://192.0.2.11:8004/', { nameNoSite: 'radarr.example.com' }),
      ],
      recentHosts: [], phase: '', warnings: [],
    });
    const { container } = render(Page);
    await screen.findByTestId('already-rule');
    expect(screen.queryAllByTestId('already-tile')).toHaveLength(0);
    expect(container.querySelector('tbody[data-result-id="f2"]')).not.toBeNull();
    expect((await screen.findByTestId('name-no-site-note')).textContent).toBe('its name radarr.example.com gave no site, so this address is used');
  });

  it("a site's other paths are offered in its address box, and choosing one saves it as the row's link", async () => {
    m.updateScanResult.mockResolvedValue({});
    const { container } = render(Page);
    const pick = await screen.findByLabelText('Path for svc-f1') as HTMLSelectElement;
    expect([...pick.options].map((o) => o.value)).toEqual(['http://wiki.lan/grafana/', 'http://wiki.lan/grafana/d/long']);
    // Fix round 1 (I5): a path HOPS didn't check says so.
    expect([...pick.options].map((o) => o.textContent)).toEqual(['http://wiki.lan/grafana/', 'http://wiki.lan/grafana/d/long (not checked)']);
    expect(screen.getByTestId('paths-unchecked').textContent).toContain('marked "not checked" weren\'t checked');
    await fireEvent.change(pick, { target: { value: 'http://wiki.lan/grafana/d/long' } });
    await waitFor(() => expect(m.updateScanResult).toHaveBeenCalledWith('s1', 'f1', expect.objectContaining({ overrides: expect.objectContaining({ url: 'http://wiki.lan/grafana/d/long' }) })));
    const box = container.querySelector('tbody[data-result-id="f1"] .input-with-icon input') as HTMLInputElement;
    expect(box.value).toBe('http://wiki.lan/grafana/d/long');
    // Only rows with other paths offer them.
    expect(screen.getAllByTestId('path-choice')).toHaveLength(1);
  });
});

// Task 142, shown on the row since Task 146: a found link that is already a tile on any dashboard stays in
// the list, unticked, marked "Already a tile (n)" with a closed list of where (each with Locate). Both
// kinds of job: a network scan here, a check of a file further down.
describe('already on your dashboards', () => {
  const tile = (id: string, name: string, url: string) => ({ id, kind: 'link', name, link: { url, statusCheck: false }, icon: '', size: 'medium' });
  const dash = (id: string, name: string, tiles: unknown[]) => ({ id, name, path: `/${id}`, position: 0, revision: 1, adminOnly: false, tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: onTab(tiles) }] });
  function rows() {
    return [
      { ...result('a1', 'https://JELLYFIN.example.com:443'), suggestedName: 'Jellyfin', confidence: 'high' },
      { ...result('a2', 'http://10.0.0.7:8080/'), suggestedName: 'New app', confidence: 'high' },
      // As the server sends it after Your domain: its link is the name, its address kept apart.
      { ...result('a3', 'https://films.example.com/'), suggestedName: 'By name', confidence: 'high',
        domainCheck: { outcome: 'same', name: 'films.example.com', url: 'https://films.example.com/', addressUrl: 'http://10.0.0.8:8096/' } },
      // Task 164: its link is the name, and its Tile address was switched to the address, where a tile is.
      { ...result('a4', 'https://radarr.example.com/'), suggestedName: 'Radarr', confidence: 'high', curateOverrides: { url: 'http://10.0.0.9:7878/' },
        domainCheck: { outcome: 'same', name: 'radarr.example.com', url: 'https://radarr.example.com/', addressUrl: 'http://10.0.0.9:7878/' } },
    ];
  }
  beforeEach(() => {
    setLayout([
      dash('d1', 'Media', [tile('t1', 'Jellyfin', 'https://jellyfin.example.com/?x=1'), tile('t2', 'Films', 'https://films.example.com'), tile('t4', 'Radarr', 'http://10.0.0.9:7878')]),
      dash('d2', 'Home', [tile('t3', 'Jellyfin again', 'https://jellyfin.example.com/')]),
    ]);
    m.getScan.mockResolvedValue({ scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 },
      results: rows(), recentHosts: [], phase: '', warnings: [] });
    m.getScanDiff.mockResolvedValue({ scanId: 's1', comparable: false, ignored: [], states: {}, previous: {}, counts: { new: 0, changed: 0, unchanged: 0, gone: 0 }, gone: [] });
    vi.mocked(showOnDashboard).mockReset();
  });
  const markOf = (container: HTMLElement, id: string) => container.querySelector<HTMLButtonElement>(`tbody[data-result-id="${id}"] [data-testid="already-tile"]`);
  const placesOfRow = (container: HTMLElement, id: string) => container.querySelector<HTMLElement>(`tbody[data-result-id="${id}"] [data-testid="already-places"]`);

  it('in the main list, in their place, unticked even when likely; each marked with how many; the Tile address as shown counts', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(markOf(container, 'a1')).not.toBeNull());
    expect(screen.queryByTestId('already-on-dashboards')).toBeNull();
    const main = container.querySelector('table[aria-label="Results"]')!;
    expect([...main.querySelectorAll('tbody.result')].map((b) => b.getAttribute('data-result-id'))).toEqual(['a1', 'a2', 'a3', 'a4']);
    expect(container.querySelectorAll('table.results')).toHaveLength(1);
    const marks = ['a1', 'a2', 'a3', 'a4'].map((id) => markOf(container, id)?.textContent?.trim() ?? null);
    expect(marks).toEqual(['Already a tile (2)', null, 'Already a tile (1)', 'Already a tile (1)']);
    // High confidence ticks a new row by default, never one already on a dashboard.
    const box = (id: string) => container.querySelector<HTMLInputElement>(`tbody[data-result-id="${id}"] input[type="checkbox"]`)!;
    expect(box('a2').checked).toBe(true);
    expect(box('a1').checked).toBe(false);
    expect(box('a3').checked).toBe(false);
    expect(box('a4').checked).toBe(false);
    // The summary says how many.
    expect(screen.getByTestId('already-count').textContent).toBe('3 are already on your dashboards (left unticked).');
    // The one rule, in plain words (Task 164).
    expect(screen.getByTestId('already-rule').textContent).toBe('A site is already on your dashboards when a tile there has the same web address.');
  });

  it("Task 164: a row's Tile address switched to its address re-evaluates the mark: a tile there marks it, and its default tick goes", async () => {
    const r = { ...rows()[3], curateOverrides: undefined };
    m.getScan.mockResolvedValue({ scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 },
      results: [r], recentHosts: [], phase: '', warnings: [] });
    m.updateScanResult.mockResolvedValue({});
    const { container } = render(Page);
    const box = () => container.querySelector<HTMLInputElement>('tbody[data-result-id="a4"] input[type="checkbox"]')!;
    // At the name, the tile at its address doesn't count: new, and ticked as a likely match.
    await waitFor(() => expect(box().checked).toBe(true));
    expect(markOf(container, 'a4')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Use the address instead, for Radarr' }));
    await waitFor(() => expect(markOf(container, 'a4')?.textContent?.trim()).toBe('Already a tile (1)'));
    expect(box().checked).toBe(false);
  });

  // Task 164 follow-up: the mark is worked out from the committed Tile address (blur, Enter, a switch),
  // never each keystroke.
  const one = (r: unknown) => m.getScan.mockResolvedValue({ scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 },
    results: [r], recentHosts: [], phase: '', warnings: [] });
  const tickOf = (container: HTMLElement, id: string) => container.querySelector<HTMLInputElement>(`tbody[data-result-id="${id}"] input[type="checkbox"]`)!;

  it('M1: typing through a tile\'s address on the way to another one never marks the row or drops its default tick', async () => {
    one(rows()[1]);
    m.updateScanResult.mockResolvedValue({});
    const { container } = render(Page);
    await waitFor(() => expect(tickOf(container, 'a2').checked).toBe(true));
    const box = screen.getByLabelText('Tile address for New app') as HTMLInputElement;
    // On the way: the box reads a tile's address (Radarr's), but nothing is committed yet.
    await fireEvent.input(box, { target: { value: 'http://10.0.0.9:7878' } });
    expect(markOf(container, 'a2')).toBeNull();
    expect(tickOf(container, 'a2').checked).toBe(true);
    await fireEvent.input(box, { target: { value: 'http://10.0.0.9:7878/other' } });
    await fireEvent.blur(box);
    expect(markOf(container, 'a2')).toBeNull();
    expect(tickOf(container, 'a2').checked).toBe(true);
    // Enter commits as blur does: now a tile's address, it is marked and its default tick goes.
    await fireEvent.input(box, { target: { value: 'http://10.0.0.9:7878/' } });
    await fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(markOf(container, 'a2')?.textContent?.trim()).toBe('Already a tile (1)'));
    expect(tickOf(container, 'a2').checked).toBe(false);
  });

  it('M3: a tick given by hand survives editing the Tile address to a tile\'s address', async () => {
    one({ ...rows()[1], confidence: 'low' });
    m.updateScanResult.mockResolvedValue({});
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelector('tbody[data-result-id="a2"]')).not.toBeNull());
    expect(tickOf(container, 'a2').checked).toBe(false);
    await fireEvent.click(tickOf(container, 'a2'));
    expect(tickOf(container, 'a2').checked).toBe(true);
    const box = screen.getByLabelText('Tile address for New app') as HTMLInputElement;
    await fireEvent.input(box, { target: { value: 'http://10.0.0.9:7878/' } });
    await fireEvent.blur(box);
    await waitFor(() => expect(markOf(container, 'a2')?.textContent?.trim()).toBe('Already a tile (1)'));
    expect(tickOf(container, 'a2').checked).toBe(true);
  });

  it('M2: an emptied Tile address has no mark, and Add says the row needs an address and adds nothing', async () => {
    one(rows()[0]);
    m.updateScanResult.mockResolvedValue({});
    const errSpy = vi.spyOn(toast, 'error');
    const { container } = render(Page);
    await waitFor(() => expect(markOf(container, 'a1')).not.toBeNull());
    const box = screen.getByLabelText('Tile address for Jellyfin') as HTMLInputElement;
    await fireEvent.input(box, { target: { value: '' } });
    await fireEvent.blur(box);
    await waitFor(() => expect(markOf(container, 'a1')).toBeNull());
    await fireEvent.click(tickOf(container, 'a1'));
    await fireEvent.click(screen.getByRole('button', { name: 'Add 1 to dashboard' }));
    expect(errSpy).toHaveBeenCalledWith('"Jellyfin" has no Tile address. Type one, or untick it, then click Add again.');
    expect(m.promoteScan).not.toHaveBeenCalled();
    errSpy.mockRestore();
  });

  it('the list of places is closed at first and opens to each tile with why it matched; Locate is the shared reveal', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(markOf(container, 'a1')).not.toBeNull());
    const mark = markOf(container, 'a1')!;
    expect(mark.getAttribute('aria-expanded')).toBe('false');
    expect(placesOfRow(container, 'a1')).toBeNull();
    await fireEvent.click(mark);
    expect(mark.getAttribute('aria-expanded')).toBe('true');
    // On the full-width line under the row (Task 146 follow-up: too cramped in the Address cell at 720 px).
    expect(placesOfRow(container, 'a1')!.closest('tr')?.classList.contains('actions-line')).toBe(true);
    expect(mark.getAttribute('aria-controls')).toBe(placesOfRow(container, 'a1')!.id);
    const list = within(placesOfRow(container, 'a1')!).getByRole('list', { name: 'Tiles that already use Jellyfin' });
    expect([...list.querySelectorAll('li .where')].map((li) => li.textContent)).toEqual([
      'Media › Main › Jellyfin – same address', 'Home › Main › Jellyfin again – same address'
    ]);
    await fireEvent.click(markOf(container, 'a3')!);
    await fireEvent.click(markOf(container, 'a4')!);
    expect([...placesOfRow(container, 'a3')!.querySelectorAll('li .where')].map((li) => li.textContent)).toEqual(['Media › Main › Films – same address']);
    expect([...placesOfRow(container, 'a4')!.querySelectorAll('li .where')].map((li) => li.textContent)).toEqual(['Media › Main › Radarr – same address']);
    const locates = within(list).getAllByRole('button', { name: /Locate/ });
    expect(locates).toHaveLength(2);
    await fireEvent.click(locates[1]);
    expect(showOnDashboard).toHaveBeenCalledWith({ kind: 'tile', id: 't3', dashboardId: 'd2', dashboardPath: '/d2', dashboardName: 'Home', tabId: 'd2-t', folderIds: [] });
  });

  it('Select all and Tick all likely matches leave them out; one can still be ticked by hand', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(markOf(container, 'a1')).not.toBeNull());
    const box = (id: string) => container.querySelector<HTMLInputElement>(`tbody[data-result-id="${id}"] input[type="checkbox"]`)!;
    await fireEvent.click(box('a2')); // untick, so Select all ticks
    const all = screen.getByRole('checkbox', { name: /Select all|Tick all/ });
    await fireEvent.click(all);
    expect(box('a2').checked).toBe(true);
    expect(box('a1').checked).toBe(false);
    expect(box('a3').checked).toBe(false);
    expect(box('a4').checked).toBe(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Tick all likely matches' }));
    expect(box('a1').checked).toBe(false);
    expect(box('a3').checked).toBe(false);
    await fireEvent.click(box('a1'));
    expect(box('a1').checked).toBe(true);
    expect(screen.getByRole('button', { name: 'Add 2 to dashboard' })).toBeTruthy();
    // Tick all likely matches leaves a hand tick as it is.
    await fireEvent.click(screen.getByRole('button', { name: 'Tick all likely matches' }));
    expect(box('a1').checked).toBe(true);
  });

  it("the dashboards can't be read: said, and every row stays in the list", async () => {
    configError.set('HOPS is busy');
    const { container } = render(Page);
    config.set(null);
    await waitFor(() => expect(container.querySelectorAll('tbody.result').length).toBe(4));
    expect(screen.queryAllByTestId('already-tile')).toHaveLength(0);
    expect(screen.queryByTestId('already-count')).toBeNull();
    await waitFor(() => expect(document.body.textContent).toContain("Couldn't load your dashboards: HOPS is busy. So HOPS can't say which of these are already on your dashboards: none is marked, and none is ticked for you."));
    // None is ticked for you while HOPS can't tell.
    expect(container.querySelectorAll('tbody input[type="checkbox"]:checked')).toHaveLength(0);
  });

  it('fix round 1 (I6): dashboards read after the scan: a quiet reading line, never an alert; rows wait unticked, then are marked', async () => {
    const tiles = [dash('d1', 'Media', [tile('t2', 'Films', 'https://films.example.com')])];
    config.set(null);
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result').length).toBe(4));
    expect(screen.getByTestId('reading-dashboards').textContent).toBe('Reading your dashboards to find which of these you already have…');
    expect(screen.queryByRole('alert')).toBeNull();
    const box = (id: string) => container.querySelector<HTMLInputElement>(`tbody[data-result-id="${id}"] input[type="checkbox"]`)!;
    // High confidence, but not ticked until HOPS knows they aren't already tiles.
    expect(box('a2').checked).toBe(false);
    expect(box('a3').checked).toBe(false);
    expect(screen.queryAllByTestId('already-tile')).toHaveLength(0);
    setLayout(tiles);
    await waitFor(() => expect(markOf(container, 'a3')).not.toBeNull());
    expect(screen.queryAllByTestId('already-tile')).toHaveLength(1);
    expect(box('a3').checked).toBe(false);
    await waitFor(() => expect(box('a2').checked).toBe(true));
    expect(screen.queryByTestId('reading-dashboards')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  // Fix round 2 (R1): a row the comparison with the earlier scan calls unchanged is never ticked for
  // you, whichever answer comes first: the comparison, or the dashboards.
  const compared = {
    scanId: 's1', comparable: true, baseline: { id: 'b', createdAt: '2026-11-11T10:00:00Z', cidr: '10.0.0.0/24', state: 'complete' }, ignored: [],
    states: { a1: 'new', a2: 'unchanged', a3: 'new', a4: 'new' }, previous: {}, counts: { new: 3, changed: 0, unchanged: 1, gone: 0 }, gone: [],
  };
  async function expectUnchangedUnticked(container: HTMLElement) {
    // a2 is hidden by What's new; it must not be a hidden ticked row.
    await waitFor(() => expect(screen.getByRole('button', { name: 'Add 3 to dashboard' })).toBeTruthy());
    expect(screen.queryByTestId('hidden-ticked')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^All/ }));
    const box = container.querySelector<HTMLInputElement>('tbody[data-result-id="a2"] input[type="checkbox"]')!;
    expect(box.checked).toBe(false);
  }

  it('R1, the comparison answers before the dashboards: the unchanged row stays unticked', async () => {
    m.getScanDiff.mockResolvedValue(compared);
    config.set(null);
    const { container } = render(Page);
    await screen.findByTestId('diff-summary');
    expect(screen.getByTestId('reading-dashboards')).toBeTruthy();
    setLayout([]);
    await waitFor(() => expect(screen.queryByTestId('reading-dashboards')).toBeNull());
    await expectUnchangedUnticked(container);
  });

  it('R1, the dashboards answer before the comparison: the unchanged row stays unticked', async () => {
    let answer: (v: unknown) => void = () => {};
    m.getScanDiff.mockReturnValue(new Promise((done) => { answer = done; }));
    config.set(null);
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result').length).toBe(4));
    setLayout([]);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Add 4 to dashboard' })).toBeTruthy());
    answer(compared);
    await screen.findByTestId('diff-summary');
    await expectUnchangedUnticked(container);
  });

  it('over 999 new, changed or gone: the summary and every chip use the one number style', async () => {
    m.getScanDiff.mockResolvedValue({ ...compared, counts: { new: 1200, changed: 1300, unchanged: 1, gone: 1100 } });
    render(Page);
    const summary = await screen.findByTestId('diff-summary');
    expect(summary.querySelector('strong')?.textContent).toBe('1,200 new, 1,100 gone');
    expect(summary.textContent).toContain('1,200 new, 1,100 gone, 1,300 changed');
    const chip = (name: RegExp) => screen.getByRole('button', { name }).querySelector('.count')!;
    expect(chip(/^New or changed/).textContent).toBe('2,500');
    expect(chip(/^New or changed/)).toHaveAttribute('aria-label', '2,500 in all');
    expect(chip(/^Gone/).textContent).toBe('1,100');
    expect(chip(/^Gone/)).toHaveAttribute('aria-label', '1,100 in all');
    expect(chip(/^All/).textContent).toBe('4');
  });

  it('r1: a failed read of the dashboards is said even while an earlier copy is used', async () => {
    configError.set('HOPS is busy');
    render(Page);
    await screen.findAllByTestId('already-tile');
    await waitFor(() => expect(document.body.textContent).toContain("Couldn't load your dashboards: HOPS is busy."));
    expect(document.body.textContent).toContain('The rows are compared with the dashboards read earlier, which may be out of date.');
  });

  it('m5: with every shown row already on a dashboard, Tick all is off', async () => {
    m.getScan.mockResolvedValue({ scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 },
      results: [rows()[0]], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    await screen.findAllByTestId('already-tile');
    expect((screen.getByRole('checkbox', { name: /Tick all/ }) as HTMLInputElement).disabled).toBe(true);
  });
});

// A file check's gone row shows the full remembered address (with its path), not only the host.
describe('discovery gone table', () => {
  it('shows the full address for a file check row, the host for any other', async () => {
    const gone = (o: object) => ({ host: '10.0.0.1', port: 443, detectorId: 'x', suggestedName: 'n', suggestedUrl: 'https://10.0.0.1/', wasPromoted: false, ...o });
    m.getScanDiff.mockResolvedValue({
      scanId: 's1', comparable: true, baseline: { id: 'b', createdAt: '2026-11-11T10:00:00Z', cidr: '10.0.0.0/24', state: 'complete' }, ignored: [],
      states: {}, previous: {}, counts: { new: 0, changed: 0, unchanged: 0, gone: 2 },
      gone: [gone({ detectorId: 'file/site', address: 'proxy.lan/grafana' }), gone({ host: '10.0.0.9', detectorId: 'app/y' })],
    });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /^Gone/ }));
    const rows = (await screen.findByTestId('gone-table')).querySelectorAll('tbody tr');
    expect(rows[0].querySelector('td')?.textContent).toBe('proxy.lan/grafana');
    expect(rows[1].querySelector('td')?.textContent).toBe('10.0.0.9');
  });
});

describe('a file check: where every address went (Task 142)', () => {
  const fileScan = (state: string) => ({ id: 's1', createdAt: '2026-11-20T10:00:00Z', cidr: 'from-file', intensity: 'file', label: 'From your file', state, progressTotal: 1, progressDone: 1 });
  const summary = (over: Record<string, unknown> = {}) => ({ scanId: 's1', found: 0, rows: 0, otherPaths: 0, behindProxy: 0, public: 0, lookupFailed: 0, noAnswer: 0, notPage: 0, notChecked: 0, notRead: 0, pathsFound: 0, ...over });
  const fileRow = (id: string, url: string, fp: Record<string, unknown> = {}) => ({ ...result(id, url), detectorId: 'file/site', confidence: 'medium', rawFingerprint: { source: 'file', address: url, ...fp } });

  it('the groups add up to what the file held, each listing its addresses with why; public sites by name only', async () => {
    setLayout([{ id: 'd1', name: 'Media', path: '/m', position: 0, revision: 1, adminOnly: false, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
      { id: 'x', kind: 'link', name: 'Jellyfin', placement: { x: 0, y: 0 }, link: { url: 'http://jellyfin.lan/', statusCheck: false }, icon: '', size: 'medium' }] }] }]);
    m.getScan.mockResolvedValue({
      scan: fileScan('complete'), recentHosts: [], phase: '', warnings: [],
      results: [fileRow('r1', 'http://wiki.lan/'), fileRow('r2', 'http://jellyfin.lan/'), fileRow('r3', 'http://proxy.lan/grafana/', { pathWord: true })],
      fileNotes: {
        upload: { found: 9, notRead: 1, nmapOther: 2, nmapSkipped: 0, nmapUnreadable: false },
        summary: summary({ found: 9, rows: 2, otherPaths: 1, public: 2, lookupFailed: 1, noAnswer: 1, notPage: 1, notRead: 1, pathsFound: 1 }),
        groups: {
          'other-path': { total: 1, items: [{ address: 'http://wiki.lan/old', reason: 'http://wiki.lan/' }] },
          public: { total: 1, items: [{ address: 'google.com' }] },
          lookup: { total: 1, items: [{ address: 'flaky.example.com', reason: "HOPS couldn't look up its name" }] },
          'no-answer': { total: 1, items: [{ address: 'http://192.0.2.4:81', reason: 'nothing answered' }] },
          'not-page': { total: 1, items: [{ address: 'http://proxy.lan', reason: "Its page wasn't found (404)" }] },
          'not-read': { total: 1, items: [{ address: 'late.example.org', reason: 'HOPS reads at most 10,000 addresses from one file' }] },
        },
      },
    });
    render(Page);
    const box = await screen.findByTestId('file-groups');
    expect(screen.getByTestId('file-found').textContent).toBe('Your file had 9 addresses. Each one is in one place below.');
    const lines = [...box.querySelectorAll('ul.lines > li')].map((li) => (li.querySelector('summary')?.textContent ?? li.textContent ?? '').replace(/\s+/g, ' ').trim());
    expect(lines).toEqual([
      '2 are sites in the list below. 1 is already on your dashboards (left unticked)', 'Other paths of a site in the list (1)',
      'Public sites, not checked (2)', "Name couldn't be looked up (1)", "Didn't answer (1)",
      'Answered, but not with a page you can open (1)', 'Not read (1)',
    ]);
    expect(screen.queryByTestId('file-not-adding-up')).toBeNull();
    const pub = screen.getByTestId('file-line-public');
    expect(within(pub).getByRole('columnheader').textContent).toBe('Name');
    expect(within(pub).getAllByRole('row').map((r) => r.textContent?.trim())).toEqual(['Name', 'google.com']);
    const lookup = screen.getByTestId('file-line-lookup');
    expect(within(lookup).getAllByRole('row')[1].textContent).toContain("flaky.example.comHOPS couldn't look up its name");
    expect(box.textContent).toContain('HOPS also found 1 site by trying the paths your file names (like /grafana).');
    expect(box.textContent).toContain("2 other services in it aren't web pages, so they weren't checked.");
    // The row on a dashboard stays in the list, unticked, marked with where it is (Task 146); the note
    // above says the count, so no second line under the toolbar.
    const mark = await screen.findByTestId('already-tile');
    expect(mark.closest('tbody')?.getAttribute('data-result-id')).toBe('r2');
    expect(mark.textContent?.trim()).toBe('Already a tile (1)');
    expect(mark.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByTestId('already-places')).toBeNull();
    await fireEvent.click(mark);
    const where = await screen.findByTestId('already-places');
    expect([...where.querySelectorAll('li .where')].map((li) => li.textContent)).toEqual(['Media › Main › Jellyfin – same address']);
    await fireEvent.click(within(where).getByRole('button', { name: /Locate/ }));
    expect(showOnDashboard).toHaveBeenCalledWith({ kind: 'tile', id: 'x', dashboardId: 'd1', dashboardPath: '/m', dashboardName: 'Media', tabId: 't', folderIds: [] });
    expect(document.querySelector<HTMLInputElement>('tbody[data-result-id="r2"] input[type="checkbox"]')!.checked).toBe(false);
    expect(screen.queryByTestId('already-count')).toBeNull();
  });

  it('Task 161: lists that could not be saved say so (never "not kept in backups"); a proxy file keeps "Behind your proxy (0)"', async () => {
    m.getScan.mockResolvedValue({
      scan: fileScan('complete'), recentHosts: [], phase: '', warnings: [], results: [fileRow('r1', 'http://wiki.lan/')],
      fileNotes: {
        upload: { found: 3, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false, proxySites: 2 },
        summary: summary({ found: 3, rows: 1, public: 2, entriesUnsaved: true }),
        groups: { public: { total: 0, items: [] } },
      },
    });
    render(Page);
    await screen.findByTestId('file-groups');
    expect(screen.getByTestId('group-unsaved').textContent).toContain("HOPS couldn't save this list when the check ran");
    expect(screen.queryByTestId('group-not-in-backup')).toBeNull();
    expect(screen.getByTestId('file-line-behind').textContent?.replace(/\s+/g, ' ').trim()).toBe('Behind your proxy (0)');
  });

  it('Task 161 fix round (I4): an older check says its warnings are not kept as an information note, never in the warnings box', async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [fileRow('r1', 'http://wiki.lan/')], recentHosts: [], phase: '', warnings: [], warningsNotKept: 'older' });
    render(Page);
    const note = await screen.findByTestId('warnings-not-kept');
    expect(note.getAttribute('role')).toBe('status');
    expect(note.className).toContain('tone-info');
    expect(note.className).toContain('info-note');
    expect(note.textContent).toContain("This check is from an older HOPS, which didn't keep a check's warnings after a restart");
    expect(note.textContent).toContain('click Check a file above');
    expect(document.querySelector('.status-banner.warnings')).toBeNull();
  });

  it('Task 161 follow-up (N10): warnings that could not all be saved are a failure: said in the warnings box', async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [fileRow('r1', 'http://wiki.lan/')], recentHosts: [], phase: '', warnings: [], warningsNotKept: 'some-lost' });
    render(Page);
    const li = await screen.findByTestId('warnings-lost');
    expect(li.textContent).toContain("HOPS couldn't save some of this check's warnings");
    expect(li.closest('.status-banner.warnings')?.getAttribute('role')).toBe('alert');
    expect(screen.queryByTestId('warnings-not-kept')).toBeNull();
  });

  // Round 9 of the 3.6c list fixes, item 4 (tenet 12): the warnings box's heading is THE group heading (app.css
  // .line-group), the same element and look as the notices' list and the Import dialog's groups.
  it('the warnings heading is the shared group heading, straight over its list', async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [fileRow('r1', 'http://wiki.lan/')], recentHosts: [], phase: '', warnings: ['w1'], warningsNotKept: '' });
    render(Page);
    const li = await screen.findByText('w1');
    const list = li.closest('ul')!;
    expect(list.closest('.status-banner.warnings')).not.toBeNull();
    expect(list.parentElement?.className).toBe('line-group');
    const heading = list.previousElementSibling!;
    expect(heading.tagName).toBe('STRONG');
    expect(heading.className).toBe('line-group-heading');
    // Review 3.6c list r9, R9-6: no colon, as every other group heading.
    expect(heading.textContent).toBe('The check finished, but some things may be missing');
    for (const h of document.querySelectorAll('.line-group-heading')) expect(h.textContent).not.toMatch(/:\s*$/);
  });

  it('Task 161 fix round: no note when every warning is here', async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [fileRow('r1', 'http://wiki.lan/')], recentHosts: [], phase: '', warnings: [], warningsNotKept: '' });
    render(Page);
    await screen.findAllByText('http://wiki.lan/');
    expect(screen.queryByTestId('warnings-not-kept')).toBeNull();
  });

  it("Task 161 (M3): a row whose saved changes couldn't be read says so under its link", async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), recentHosts: [], phase: '', warnings: [],
      results: [{ ...fileRow('r1', 'http://wiki.lan/'), overridesUnreadable: true }, { ...fileRow('r2', 'http://nas.lan/'), foundUnreadable: true }] });
    render(Page);
    const notes = await screen.findAllByTestId('overrides-unreadable');
    expect(notes).toHaveLength(1);
    expect(notes[0].textContent).toContain("HOPS couldn't read the changes you made to this row");
    expect(notes[0].closest('tbody')?.getAttribute('data-result-id')).toBe('r1');
    // Fix round (M-d): what HOPS found, in its own words, with where to go.
    const found = screen.getAllByTestId('found-unreadable');
    expect(found).toHaveLength(1);
    expect(found[0].textContent).toContain("HOPS couldn't read some of what it found for this row");
    expect(found[0].textContent).toContain('Settings › Discovery › Sites from a file');
    expect(found[0].closest('tbody')?.getAttribute('data-result-id')).toBe('r2');
  });

  it('Task 161 (L3): a failed check with no rows says it stopped, never "No results yet"', async () => {
    m.getScan.mockResolvedValue({ scan: { ...fileScan('failed'), errorMessage: 'HOPS stopped' }, results: [], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    expect((await screen.findByTestId('failed-empty')).textContent).toContain('The check stopped before it found anything.');
    expect(screen.queryByText('No results yet.')).toBeNull();
  });

  it("counts that don't add up are said", async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [], recentHosts: [], phase: '', warnings: [],
      fileNotes: { summary: summary({ found: 3, noAnswer: 1 }), groups: {} } });
    render(Page);
    expect((await screen.findByTestId('file-not-adding-up')).textContent).toContain("These don't add up to the 3 in your file");
  });

  it('nothing to add: says the groups above say where each address went', async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [], recentHosts: [], phase: '', warnings: [],
      fileNotes: { summary: summary({ found: 2, public: 2 }), groups: { public: { total: 1, items: [{ address: 'google.com' }] } } } });
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-empty').textContent).toMatch(/No address from your file became a site to add\. The groups above say where each one went, and why\./));
  });

  it("the counts can't be read: said, and neutral words that claim no reason", async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [], recentHosts: [], phase: '', warnings: [], fileNotesError: "Couldn't load how many addresses this check found and skipped: busy." });
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-empty').textContent).toMatch(/HOPS can't say why/));
    expect(document.body.textContent).toContain("Couldn't load how many addresses this check found and skipped");
    expect(screen.queryByTestId('file-groups')).toBeNull();
  });

  it('what went wrong is in the warnings', async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [], recentHosts: [], phase: '', warnings: [],
      fileNotes: { upload: { found: 1, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: true }, summary: summary({ found: 1, notChecked: 1, stopped: 'the time limit was reached' }), groups: {} } });
    render(Page);
    await waitFor(() => expect(document.querySelector('.warnings')).toBeTruthy());
    const warnings = document.querySelector('.warnings')?.textContent ?? '';
    expect(warnings).toContain("This nmap file couldn't be read as nmap results");
    expect(warnings).toContain('The check stopped before it finished: the time limit was reached.');
  });

  it('a Caddy JSON file that could not be read is in the warnings (Task 159)', async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('complete'), results: [], recentHosts: [], phase: '', warnings: [],
      fileNotes: { upload: { found: 1, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false, caddyUnreadable: true }, summary: summary({ found: 1, notChecked: 1 }), groups: {} } });
    render(Page);
    await waitFor(() => expect(document.querySelector('.warnings')).toBeTruthy());
    expect(document.querySelector('.warnings')?.textContent ?? '').toContain("This file looks like Caddy's JSON config, but it isn't valid JSON, so HOPS only picked out the addresses in its text");
  });

  it('a check that is still running shows no counts yet', async () => {
    m.getScan.mockResolvedValue({ scan: { ...fileScan('running'), progressDone: 1, progressTotal: 4 }, results: [], recentHosts: [], phase: '', progressOf: 'addresses', warnings: [],
      fileNotes: { upload: { found: 4, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false } } });
    render(Page);
    await screen.findByTestId('scan-progress');
    expect(screen.queryByTestId('file-groups')).toBeNull();
  });

  it('cancelled: says to give HOPS the file again (never "Start a new scan")', async () => {
    m.getScan.mockResolvedValue({ scan: fileScan('cancelled'), results: [], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    await waitFor(() => expect(document.body.textContent).toContain('Check cancelled before any site answered. To check again, give HOPS the file again'));
    expect(document.body.textContent).not.toContain('Start a new scan');
  });

  it('running: Cancel check, one ProgressBar whose words say what they count, a check called a check (CA3-01, CA3-02)', async () => {
    m.getScan.mockResolvedValue({ scan: { ...fileScan('running'), progressDone: 3, progressTotal: 12 }, results: [], recentHosts: [], phase: 'Checking 12 addresses from your file…', progressOf: 'addresses', warnings: ['w1'] });
    const { container } = render(Page);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Cancel check' })).toBeTruthy());
    expect(container.querySelector('[data-testid="scan-progress"] [aria-live="polite"]')?.textContent).toBe('Checked 3 of 12 addresses.');
    expect(container.querySelector('.progress-label, .dot')).toBeNull();
    expect(container.querySelector('.sub')?.classList.contains('mono')).toBe(false);
    expect(container.querySelector('h2.section-title')?.textContent).toBe('Check results');
    expect(container.querySelector('.lede')?.textContent).toMatch(/What this check found\. Tick the sites you want/);
  });
});

// Task 116: rows from this computer's gateway say so under their address; others don't.
describe('discovery results from the gateway', () => {
  it('a gateway row carries its note; another row has none', async () => {
    m.getDiscoveryCategories.mockResolvedValue(categoryList([]));
    m.getScan.mockResolvedValue({
      scan: { id: 's1', createdAt: '2026-11-21T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 },
      results: [
        { ...result('gw', 'https://192.168.1.1/'), host: '192.168.1.1', gatewayNote: "Your router (this computer's gateway)" },
        { ...result('nas', 'http://10.0.0.6/'), host: '10.0.0.6' },
      ],
      recentHosts: [], phase: '', warnings: [],
    });
    render(Page);
    const note = await screen.findByTestId('gateway-note');
    expect(note).toHaveTextContent("Your router (this computer's gateway)");
    expect(note.closest('td')!.textContent).toContain('192.168.1.1');
    expect(screen.getAllByTestId('gateway-note')).toHaveLength(1);
  });
});

// Task 119: Delete is off while the scan or check runs, with why on hover and for a screen reader; it
// comes back when the job ends, without a reload.
describe('Delete while the job runs', () => {
  const base = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'light', progressTotal: 2, progressDone: 1 };
  const del = () => screen.getByRole('button', { name: 'Delete' }) as HTMLButtonElement;

  it('a running scan: off with its reason, then on when it has finished', async () => {
    m.getScan
      .mockResolvedValueOnce({ scan: { ...base, state: 'running' }, results: [], recentHosts: [], phase: '', warnings: [] })
      .mockResolvedValue({ scan: { ...base, state: 'complete', progressDone: 2 }, results: [], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    await waitFor(() => expect(del().disabled).toBe(true));
    expect(del()).toHaveAttribute('title', 'Cancel the scan first, then delete it.');
    expect(del()).toHaveAccessibleDescription('Cancel the scan first, then delete it.');
    expect(screen.getByRole('button', { name: 'Cancel scan' })).toBeEnabled(); // Cancel stays as it is
    await waitFor(() => expect(del().disabled).toBe(false), { timeout: 4000 });
    expect(del()).not.toHaveAttribute('title');
    expect(del()).not.toHaveAccessibleDescription();
  });

  it('a pending check says "check"', async () => {
    m.getScan.mockResolvedValue({ scan: { ...base, cidr: 'file', intensity: 'file', state: 'pending' }, results: [], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    await waitFor(() => expect(del().disabled).toBe(true));
    expect(del()).toHaveAttribute('title', 'Cancel the check first, then delete it.');
    expect(del()).toHaveAccessibleDescription('Cancel the check first, then delete it.');
  });
});

// Task 119 fix round 1: the out-of-time warning links to THIS scan's Diagnostics; Cancel says what
// really happened.
describe('out-of-time warning and Cancel', () => {
  const base = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'light', progressTotal: 2, progressDone: 2 };
  const words = 'HOPS ran out of time checking 192.168.1.8 and 192.168.1.13, so it may not have recognised every app on them.';

  it("names the machines and links to this scan's Diagnostics", async () => {
    m.getScan.mockResolvedValue({ scan: { ...base, state: 'complete' }, results: [], recentHosts: [], phase: '', warnings: [], outOfTime: words });
    render(Page);
    const li = await screen.findByTestId('out-of-time-warning');
    expect(li).toHaveTextContent(words);
    expect(within(li).getByRole('link', { name: 'Discovery › Diagnostics' })).toHaveAttribute('href', '/settings/discovery/diagnostics?scan=s1#out-of-time');
  });

  it('no machines ran out of time: no such warning', async () => {
    m.getScan.mockResolvedValue({ scan: { ...base, state: 'complete' }, results: [], recentHosts: [], phase: '', warnings: [], outOfTime: '' });
    render(Page);
    await screen.findByRole('button', { name: 'Delete' });
    expect(screen.queryByTestId('out-of-time-warning')).toBeNull();
  });

  it('a Cancel that found nothing running says what happened, never "Cancelled"', async () => {
    const info = vi.spyOn(toast, 'info');
    const success = vi.spyOn(toast, 'success');
    m.getScan.mockResolvedValue({ scan: { ...base, state: 'running' }, results: [], recentHosts: [], phase: '', warnings: [] });
    m.cancelScan.mockResolvedValue({ result: 'stopped', message: 'HOPS had already stopped working on this scan, so it is marked as failed. You can delete it now.' });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Cancel scan' }));
    await waitFor(() => expect(info).toHaveBeenCalledWith('HOPS had already stopped working on this scan, so it is marked as failed. You can delete it now.'));
    expect(success).not.toHaveBeenCalledWith(expect.stringMatching(/Cancelled/));
    info.mockRestore();
    success.mockRestore();
  });
});

// Task 138: Your domain. Each row whose link by name was tried says what happened under its link; the address
// stays one click away; the summary counts the outcomes.
describe('discovery results: links on your domain', () => {
  const scan = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '192.0.2.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 };
  const same = {
    ...result('d1', 'https://proxmox.example.com/'), host: '192.0.2.3', port: 8006,
    domainCheck: { outcome: 'same', name: 'proxmox.example.com', url: 'https://proxmox.example.com/', addressUrl: 'https://192.0.2.3:8006/' },
  };
  const none = {
    ...result('d2', 'http://192.0.2.4:5432/'), host: '192.0.2.4',
    domainCheck: { outcome: 'no-answer', name: 'postgres.example.com', url: 'https://postgres.example.com/', addressUrl: 'http://192.0.2.4:5432/', why: 'no such name' },
  };
  const fallback = {
    ...result('d4', 'http://192.0.2.6/'), host: '192.0.2.6', detectorId: 'core/http-fallback',
    domainCheck: { outcome: 'not-tried', name: 'photos.example.com', url: 'https://photos.example.com/', addressUrl: 'http://192.0.2.6/' },
  };
  it('says each outcome under the link, and counts them', async () => {
    m.getScan.mockResolvedValue({ scan, results: [same, none, result('d3', 'http://192.0.2.5/'), fallback], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    const notes = await screen.findAllByTestId('domain-note');
    expect(notes.map((n) => n.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      'proxmox.example.com: same app, using it Use the address instead',
      'postgres.example.com: no answer (no such name), using the address',
      "not tried: HOPS can't tell which app this is, so it can't check photos.example.com",
    ]);
    expect(screen.getByTestId('domain-summary').textContent).toMatch(
      /3 rows have a machine name\. 1 is the same app and uses the link by name, 1 had no answer, 1 wasn't tried: HOPS can't tell which app it is\./
    );
  });
  it('switches the row back to its address, and saves it as a typed address is saved', async () => {
    m.getScan.mockResolvedValue({ scan, results: [same], recentHosts: [], phase: '', warnings: [] });
    m.updateScanResult.mockResolvedValue({ success: true });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /^Use the address instead, for / }));
    await waitFor(() => expect(m.updateScanResult).toHaveBeenCalled());
    expect(m.updateScanResult.mock.calls[0][2].overrides).toMatchObject({ url: 'https://192.0.2.3:8006/' });
    expect(screen.getByLabelText(/^Tile address for /)).toHaveValue('https://192.0.2.3:8006/');
    // And back to the name; the line says the address is the user's choice.
    expect(await screen.findByRole('button', { name: /^Use proxmox\.example\.com instead, for / })).toBeTruthy();
    expect(screen.getByTestId('domain-note').textContent).toContain('same app; using the address (your choice)');
  });
  it('a scan that tried links on a domain with no named row says so', async () => {
    m.getScan.mockResolvedValue({ scan: { ...scan, intensity: 'passive', domainLinks: 'example.com' }, results: [result('d3', 'http://192.0.2.5/')], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    expect((await screen.findByTestId('domain-summary')).textContent).toContain('Your domain: no row had a machine name, so no link by name was tried.');
  });
  it('a stopped scan with no named row says it ended early; a running one says nothing yet', async () => {
    m.getScan.mockResolvedValue({ scan: { ...scan, state: 'cancelled', domainLinks: 'example.com' }, results: [result('d3', 'http://192.0.2.5/')], recentHosts: [], phase: '', warnings: [] });
    const first = render(Page);
    expect((await screen.findByTestId('domain-summary')).textContent).toContain('the scan ended before any machine with a name was checked');
    expect(screen.getByTestId('domain-summary').textContent).not.toContain('no row had a machine name');
    first.unmount();
    m.getScan.mockResolvedValue({ scan: { ...scan, state: 'running', domainLinks: 'example.com' }, results: [result('d3', 'http://192.0.2.5/')], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    await screen.findAllByText(/192\.0\.2\.0\/24/);
    expect(screen.queryByTestId('domain-summary')).toBeNull();
  });
  it('says nothing when no link was tried', async () => {
    m.getScan.mockResolvedValue({ scan, results: [result('d3', 'http://192.0.2.5/')], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    await screen.findAllByText(/192\.0\.2\.0\/24/);
    expect(screen.queryByTestId('domain-summary')).toBeNull();
    expect(screen.queryByTestId('domain-note')).toBeNull();
  });
});

// Task 140: a scan carries its own Your domain: the header says it, and Re-scan and Edit & re-scan take it along
// like the scan's other options. A scan from before 3.2 with a home domain has it used as Your domain.
describe('discovery results: the scan\'s own domain', () => {
  const scan = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '192.0.2.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1, label: 'Lab' };
  const header = () => document.querySelector('.sub')?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

  it('the header says "Your domain: <value>" when the scan had one, and nothing when it had none', async () => {
    m.getScan.mockResolvedValue({ scan: { ...scan, domainLinks: 'example.com' }, results: [], recentHosts: [], phase: '', warnings: [] });
    const r = render(Page);
    await waitFor(() => expect(header()).toContain('· Your domain: example.com'));
    r.unmount();
    m.getScan.mockResolvedValue({ scan, results: [], recentHosts: [], phase: '', warnings: [] });
    render(Page);
    await waitFor(() => expect(header()).toContain('192.0.2.0/24'));
    expect(header()).not.toContain('Your domain');
  });

  it('Re-scan sends the scan\'s own domain with its other options', async () => {
    m.getScan.mockResolvedValue({ scan: { ...scan, domainLinks: 'example.com' }, results: [], recentHosts: [], phase: '', warnings: [] });
    m.createScan.mockResolvedValue({ id: 's2' });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Re-scan' }));
    await waitFor(() => expect(m.createScan).toHaveBeenCalledTimes(1));
    expect(m.createScan.mock.calls[0][0]).toEqual({ cidr: '192.0.2.0/24', intensity: 'light', label: 'Lab', domain: 'example.com' });
  });

  it('Re-scan of a scan from before 3.2: its home domain is used as Your domain, and the toast says so', async () => {
    m.getScan.mockResolvedValue({ scan: { ...scan, label: undefined, internalDomain: 'Example.LAN' }, results: [], recentHosts: [], phase: '', warnings: [] });
    m.createScan.mockResolvedValue({ id: 's2' });
    const success = vi.spyOn(toast, 'success');
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Re-scan' }));
    await waitFor(() => expect(m.createScan).toHaveBeenCalledTimes(1));
    expect(m.createScan.mock.calls[0][0].domain).toBe('example.lan');
    await waitFor(() =>
      expect(success).toHaveBeenCalledWith("Started a new scan with the same settings. Its home domain is now used as Your domain: each machine's name is tried there.")
    );
    success.mockRestore();
  });

  it('Re-scan refused on the domain says why and where to change it', async () => {
    m.getScan.mockResolvedValue({ scan: { ...scan, internalDomain: 'my_lan' }, results: [], recentHosts: [], phase: '', warnings: [] });
    m.createScan.mockRejectedValue(new api.FieldError('A domain has only letters, numbers, hyphens and dots.', 'domain'));
    const error = vi.spyOn(toast, 'error');
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Re-scan' }));
    await waitFor(() =>
      expect(error).toHaveBeenCalledWith("Couldn't start the new scan: A domain has only letters, numbers, hyphens and dots. Click Edit & re-scan to change Your domain.")
    );
    error.mockRestore();
  });

  it('Edit & re-scan opens New scan with the scan\'s own domain', async () => {
    m.getScan.mockResolvedValue({ scan: { ...scan, domainLinks: 'example.com' }, results: [], recentHosts: [], phase: '', warnings: [] });
    const { goto } = await import('$app/navigation');
    vi.mocked(goto).mockClear();
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Edit & re-scan' }));
    await waitFor(() => expect(goto).toHaveBeenCalled());
    const url = new URL(String(vi.mocked(goto).mock.calls.at(-1)![0]), 'http://localhost');
    expect(url.pathname).toBe('/settings/discovery/new');
    expect(url.searchParams.get('domain')).toBe('example.com');
    expect(url.searchParams.get('targets')).toBe('192.0.2.0/24');
  });
});
