import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, within, fireEvent, waitFor, cleanup } from '@testing-library/svelte';

// Every Settings › Dashboards report offers the same row actions on a tile, in one order (Locate,
// Edit…, Open address, Delete), from one component (ReportRowActions). Delete asks first, naming the
// tile and its dashboard › tab › folder, saves through the revision-checked report save, and the row
// goes. A refusal (another browser's edit lease, an edit session here) is said on the row.

vi.mock('$lib/utils/api', async () => {
  const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
  return {
    ...actual,
    saveDashboardV3: vi.fn(),
    getDeadLinks: vi.fn(),
    getLastLinkCheck: vi.fn(),
    startLinkCheck: vi.fn(),
    getLinkCheck: vi.fn(),
    cancelLinkCheck: vi.fn(),
    listSettings: vi.fn()
  };
});
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn() }));
vi.mock('$lib/utils/showIt', () => ({ showOnDashboard: vi.fn() }));
vi.mock('$lib/stores/editSession', async () => {
  const actual = await vi.importActual<typeof import('$lib/stores/editSession')>('$lib/stores/editSession');
  return { ...actual, dashboardsBeingEdited: vi.fn(() => new Set<string>()) };
});

import * as api from '$lib/utils/api';
import { confirm } from '$lib/stores/confirmModal';
import { showOnDashboard } from '$lib/utils/showIt';
import { dashboardsBeingEdited } from '$lib/stores/editSession';
import { config } from '$lib/stores/config';
import { editMode } from '$lib/stores/editMode';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import type { Config } from '$lib/types';
import type { LayoutDashboard, LayoutNode } from '$lib/types/layout';
import DeadLinks from './DeadLinks.svelte';
import Duplicates from './Duplicates.svelte';
import CheckAllLinks from './CheckAllLinks.svelte';
import BlockedStatusChecks from './BlockedStatusChecks.svelte';

const tile = (id: string, name: string, url: string, on = true) => ({
  kind: 'tile', id, name, type: 'link', url, icon: '', openMode: 'newtab', size: 'medium', order: 0,
  statusCheck: { type: 'http', enabled: on }
});

/** Home › Main › Media holds Plex (dead, duplicated and blocked by the Media folder) and Plex 2 (its duplicate). */
function home(): LayoutDashboard {
  return {
    id: 'd', name: 'Home', path: '/home', revision: 4,
    tabs: [{ id: 't', name: 'Main', root: { columns: 24, children: [
      { kind: 'folder', id: 'f', name: 'Media', statusChecksEnabled: false, content: { children: [
        tile('plex', 'Plex', 'http://plex.example.lan'),
        tile('plex2', 'Plex 2', 'http://plex.example.lan/')
      ] } }
    ] } }]
  } as unknown as LayoutDashboard;
}
const setConfig = (d = home()) => config.set({ schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: [d] } as unknown as Config);

/** The server's answer to a save: the dashboard as sent, one revision on. */
function savedOk() {
  vi.mocked(api.saveDashboardV3).mockImplementation(async (_id, d, rev) => ({
    revision: rev + 1,
    layout: { schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: [{ ...d, revision: rev + 1 }] } as never
  }));
}
const tilesIn = (d: LayoutDashboard): string[] => {
  const out: string[] = [];
  const walk = (ns: LayoutNode[]) => ns.forEach((n) => (n.kind === 'folder' ? walk(n.content.children) : out.push(n.id)));
  d.tabs.forEach((t) => walk(t.root.children));
  return out;
};

const deadReport = (ids: string[]): api.DeadLinksReport => ({
  checksEnabled: true, thresholdHours: 168, historyStartedAt: '', checkedTiles: 2,
  links: ids.map((id) => ({
    id, name: id === 'plex' ? 'Plex' : 'Plex 2', url: 'http://plex.example.lan', dashboardId: 'd', dashboardPath: '/home',
    dashboardName: 'Home', tabId: 't', folderIds: ['f'], path: ['Home', 'Main', 'Media'],
    failingSince: '2026-11-01T00:00:00Z', lastChecked: '2026-11-12T00:00:00Z', lastError: 'HTTP 502'
  }))
});
const failure = (id: string, name: string): api.LinkCheckFailure => ({
  id, name, url: 'http://plex.example.lan', dashboardId: 'd', dashboardPath: '/home', dashboardName: 'Home',
  tabId: 't', folderIds: ['f'], path: ['Home', 'Main', 'Media'], reason: 'connection refused', ssh: false, watched: false
});
const lastCheck = (failed: api.LinkCheckFailure[]): api.LinkCheck => ({
  id: 's1', state: 'done', total: 2, checked: 2, sshTotal: 0, answered: 0, failed,
  notChecked: { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 }, startedAt: '2026-11-12T00:00:00Z'
});

/** The element `sel` matches, once drawn (waitFor retries only on a throw). */
const found = (sel: string, timeout = 1000) =>
  waitFor(() => {
    const el = document.querySelector<HTMLElement>(sel);
    if (!el) throw new Error(`not drawn: ${sel}`);
    return el;
  }, { timeout });

const COMMON = ['Locate', 'Edit…', 'Open address', 'Delete'];
const actionsOf = (row: HTMLElement) =>
  [...row.querySelectorAll<HTMLElement>('[data-row-actions] .btns > button')].map((b) => b.textContent!.trim());

interface Case {
  name: string;
  render: () => void;
  /** The row of tile `id`, once the report has drawn it. */
  row: (id: string) => Promise<HTMLElement>;
  rowSelector: (id: string) => string;
}
const cases: Case[] = [
  {
    name: 'Dead links',
    render: () => {
      vi.mocked(api.getDeadLinks).mockResolvedValue(deadReport(['plex']));
      render(DeadLinks);
    },
    row: (id) => found(`[data-dead-link="${id}"]`),
    rowSelector: (id) => `[data-dead-link="${id}"]`
  },
  {
    name: 'Check all links now',
    render: () => {
      vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex')]));
      render(CheckAllLinks);
    },
    row: (id) => found(`[data-check-failed="${id}"]`),
    rowSelector: (id) => `[data-check-failed="${id}"]`
  },
  {
    name: 'Duplicates',
    render: () => render(Duplicates),
    row: (id) => found(`[data-dup-tile="${id}"]`, 2000),
    rowSelector: (id) => `[data-dup-tile="${id}"]`
  },
  {
    name: 'Blocked status checks',
    render: () => render(BlockedStatusChecks),
    row: (id) => found(`[data-testid="bsc-row"][data-key="d:${id}"]`),
    rowSelector: (id) => `[data-testid="bsc-row"][data-key="d:${id}"]`
  }
];

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(dashboardsBeingEdited).mockReturnValue(new Set());
  vi.mocked(api.getLastLinkCheck).mockResolvedValue(null);
  vi.mocked(api.getDeadLinks).mockResolvedValue(deadReport([]));
  vi.mocked(api.listSettings).mockResolvedValue({
    settings: [{ key: 'status.checks_enabled', type: 'bool', value: 'true', default: 'true', restartRequired: false, description: '' }]
  });
  try {
    localStorage.clear();
  } catch {
    /* no storage here */
  }
  editMode.set(false);
  setConfig();
});
afterEach(() => {
  cleanup();
  config.set(null);
});

describe.each(cases)('$name rows', (c) => {
  it('offer Locate, Edit…, Open address and Delete, in that order', async () => {
    c.render();
    const row = await c.row('plex');
    expect(actionsOf(row).slice(0, 4)).toEqual(COMMON);
    await fireEvent.click(within(row).getByRole('button', { name: 'Locate' }));
    expect(showOnDashboard).toHaveBeenCalledWith(expect.objectContaining({ kind: 'tile', id: 'plex', dashboardId: 'd', tabId: 't', folderIds: ['f'] }));
  });

  it('Delete asks first, naming the tile and where it is, then saves at the revision and the row goes', async () => {
    savedOk();
    vi.mocked(confirm).mockResolvedValue(true);
    c.render();
    const row = await c.row('plex');
    // Dead links reloads after a change: the server no longer lists it.
    vi.mocked(api.getDeadLinks).mockResolvedValue(deadReport([]));
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(1));
    const ask = vi.mocked(confirm).mock.calls[0][0];
    expect(ask.title).toBe('Delete this tile?');
    expect(ask.message).toContain('"Plex" on Home › Main › Media');
    const [id, sent, rev] = vi.mocked(api.saveDashboardV3).mock.calls[0];
    expect(id).toBe('d');
    expect(rev).toBe(4);
    expect(tilesIn(sent)).toEqual(['plex2']);
    await waitFor(() => expect(document.querySelector(c.rowSelector('plex'))).toBeNull());
  });

  it('declining the confirmation saves nothing and keeps the row', async () => {
    vi.mocked(confirm).mockResolvedValue(false);
    c.render();
    const row = await c.row('plex');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(confirm).toHaveBeenCalled());
    expect(api.saveDashboardV3).not.toHaveBeenCalled();
    expect(document.querySelector(c.rowSelector('plex'))).not.toBeNull();
  });

  it("another browser's edit lease: the server's words are shown on the row, and the row stays", async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.saveDashboardV3).mockRejectedValue(
      new api.EditLeaseError("'Home' is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first.", 'd', 'Home')
    );
    c.render();
    const row = await c.row('plex');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    const note = await waitFor(() => { const n = row.querySelector('[data-row-note]'); if (!n) throw new Error('no note'); return n; });
    expect(note.textContent).toBe("Not deleted: 'Home' is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first.");
    expect(document.querySelector(c.rowSelector('plex'))).not.toBeNull();
  });

  it('an edit session on that dashboard here: refused before anything is sent', async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(dashboardsBeingEdited).mockReturnValue(new Set(['d']));
    c.render();
    const row = await c.row('plex');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    const note = await waitFor(() => { const n = row.querySelector('[data-row-note]'); if (!n) throw new Error('no note'); return n; });
    expect(note.textContent).toContain('Not deleted: "Home" is being edited');
    expect(api.saveDashboardV3).not.toHaveBeenCalled();
  });

  it('Edit… opens the tile dialog outside edit mode and saves the change at the revision', async () => {
    savedOk();
    c.render();
    const row = await c.row('plex');
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit…' }));
    const name = (await screen.findByLabelText(/^Name/)) as HTMLInputElement;
    expect(name.value).toBe('Plex');
    await fireEvent.input(name, { target: { value: 'Plex server' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(1));
    const [, sent, rev] = vi.mocked(api.saveDashboardV3).mock.calls[0];
    expect(rev).toBe(4);
    const media = (sent.tabs[0].root.children[0] as unknown as { content: { children: { id: string; name: string }[] } }).content.children;
    expect(media.find((n) => n.id === 'plex')?.name).toBe('Plex server');
    await waitFor(() => expect(document.getElementById('entry-edit')).toBeNull());
  });
});

describe('row updates after Edit…', () => {
  it('Check all links: a changed address says to check again, and the new name shows', async () => {
    savedOk();
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex')]));
    render(CheckAllLinks);
    const row = await found('[data-check-failed="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit…' }));
    const url = (await screen.findByLabelText(/^Address/)) as HTMLInputElement;
    await fireEvent.input(url, { target: { value: 'http://plex2.example.lan' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(row.querySelector('[data-now-url]')?.textContent).toContain('Check again to test it'));
    expect(row.querySelector('[data-now-url]')?.textContent).toContain('http://plex2.example.lan');
  });

  it('Dead links: a changed address says it stays listed until its next status check answers', async () => {
    savedOk();
    vi.mocked(api.getDeadLinks).mockResolvedValue(deadReport(['plex']));
    render(DeadLinks);
    const row = await found('[data-dead-link="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit…' }));
    const url = (await screen.findByLabelText(/^Address/)) as HTMLInputElement;
    await fireEvent.input(url, { target: { value: 'http://plex2.example.lan' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    const note = await found('[data-dead-link="plex"] [data-row-changed]');
    expect(note.textContent).toContain('stays listed until its next status check answers');
    expect(api.getDeadLinks).toHaveBeenCalledTimes(2);
  });
});

describe('Check all links: Delete ticked', () => {
  it('deletes every ticked tile after one confirmation, and their rows go', async () => {
    savedOk();
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex'), failure('plex2', 'Plex 2')]));
    render(CheckAllLinks);
    await waitFor(() => expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(2));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Watch Plex' }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Watch Plex 2' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Delete ticked (2)' }));
    await waitFor(() => expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(0));
    expect(vi.mocked(confirm).mock.calls[0][0].title).toBe('Delete these 2 tiles?');
    expect(tilesIn(vi.mocked(api.saveDashboardV3).mock.calls[0][1])).toEqual([]);
    expect(screen.getByText(/Deleted 2 tiles/)).toBeTruthy();
  });

  it('a deleted-since-the-check row says why Locate, Edit… and Delete do nothing', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([{ ...failure('old', 'Old'), gone: true }]));
    render(CheckAllLinks);
    const row = await found('[data-check-failed="old"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    expect(row.querySelector('[data-row-note]')?.textContent).toContain('was deleted after this check ran');
    expect(confirm).not.toHaveBeenCalled();
  });
});
