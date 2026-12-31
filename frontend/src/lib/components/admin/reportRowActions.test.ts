import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, within, fireEvent, waitFor, cleanup } from '@testing-library/svelte';

// Every Settings › Dashboards report offers the same row actions on a tile, in one order (Locate,
// Edit…, Open address, Delete), from one component (ReportRowActions). Delete asks first, naming the
// tile and its dashboard › tab › folder, saves through the revision-checked report save, and the row
// goes. A refusal (another browser's edit lease, an edit session here) is said on the row.

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return {
    ...actual,
    saveDashboard: vi.fn(),
    getDeadLinks: vi.fn(),
    getLastLinkCheck: vi.fn(),
    startLinkCheck: vi.fn(),
    getLinkCheck: vi.fn(),
    cancelLinkCheck: vi.fn(),
    listSettings: vi.fn()
  };
});
vi.mock('#lib/stores/confirmModal.ts', () => ({ confirm: vi.fn() }));
vi.mock('#lib/utils/showIt.ts', () => ({ showOnDashboard: vi.fn() }));
// A conflict reloads the dashboards: here the "server" hands back `serverDoc` (set per test).
let serverDoc: unknown = null;
vi.mock('#lib/stores/config.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/stores/config.ts')>('#lib/stores/config.ts');
  return {
    ...actual,
    loadConfig: vi.fn(async () => {
      if (serverDoc) actual.config.set(serverDoc as never);
    })
  };
});
vi.mock('#lib/stores/editSession.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/stores/editSession.ts')>('#lib/stores/editSession.ts');
  return { ...actual, dashboardsBeingEdited: vi.fn(() => new Set<string>()) };
});

import * as api from '#lib/utils/api.ts';
import { confirm } from '#lib/stores/confirmModal.ts';
import { showOnDashboard } from '#lib/utils/showIt.ts';
import { dashboardsBeingEdited } from '#lib/stores/editSession.ts';
import { config, configError } from '#lib/stores/config.ts';
import { toast } from '#lib/stores/toast.ts';
import { EDIT_CONFLICT_CLOSED } from '#lib/editor/reportActions.ts';
import { editMode } from '#lib/stores/editMode.ts';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';
import DeadLinks from './DeadLinks.svelte';
import Duplicates from './Duplicates.svelte';
import CheckAllLinks from './CheckAllLinks.svelte';
import BlockedStatusChecks from './BlockedStatusChecks.svelte';

const tile = (id: string, name: string, url: string, on = true) => ({
  kind: 'link', id, name, link: { url, statusCheck: on }, icon: '', size: 'medium'
});

/** Home › Main › Media holds Plex (dead, duplicated and blocked by the Media folder) and Plex 2 (its duplicate). */
function home(): TreeDashboard {
  return {
    id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 4,
    tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
      { kind: 'folder', id: 'f', name: 'Media', placement: { x: 0, y: 0, w: 16, h: 12 }, folder: { stopsStatusChecks: true, items: [
        tile('plex', 'Plex', 'http://plex.example.lan'),
        tile('plex2', 'Plex 2', 'http://plex.example.lan/')
      ], open: false, showTitle: true } }
    ] }]
  } as unknown as TreeDashboard;
}
const setConfig = (d = home()) => config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d] } as unknown as Config);

/** The server's answer to a save: the dashboard as sent, one revision on. */
function savedOk() {
  vi.mocked(api.saveDashboard).mockImplementation(async (_id, d, rev) => ({
    revision: rev + 1,
    layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...d, revision: rev + 1 }] } as never
  }));
}
const tilesIn = (d: TreeDashboard): string[] => {
  const out: string[] = [];
  const walk = (ns: TreeItem[]) => ns.forEach((n) => (n.kind === 'folder' ? walk(n.folder.items) : out.push(n.id)));
  d.tabs.forEach((t) => walk(t.items));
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
  notChecked: { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 }, startedAt: '2026-11-12T00:00:00Z',
  insideHops: { checked: 0, refused: [], unknown: [], unanswered: 0 }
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
    settings: [{ key: 'status.checks_enabled', type: 'bool', value: 'true', chosen: false, default: 'true', restartRequired: false, description: '' }],
    runtime: { container: false, portMapped: false, os: 'linux', port: 8080, listen: 'all' },
    syslogOn: false
  });
  try {
    localStorage.clear();
  } catch {
    /* no storage here */
  }
  editMode.set(false);
  setConfig();
  serverDoc = null;
  configError.set(null);
  toast.clear();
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
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
    const ask = vi.mocked(confirm).mock.calls[0][0];
    // Owner (fix round 1): the title names the tile; its place is its own line.
    expect(ask.title).toBe('Delete "Plex"?');
    expect(ask.message).toBe('"Home › Main › Media"');
    const [id, sent, rev] = vi.mocked(api.saveDashboard).mock.calls[0];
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
    expect(api.saveDashboard).not.toHaveBeenCalled();
    expect(document.querySelector(c.rowSelector('plex'))).not.toBeNull();
  });

  it("another browser's edit lease: the server's words are shown on the row, and the row stays", async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.saveDashboard).mockRejectedValue(
      new api.EditLeaseError("\"Home\" is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first.", 'd', 'Home')
    );
    c.render();
    const row = await c.row('plex');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    const note = await waitFor(() => { const n = row.querySelector('[data-row-note]'); if (!n) throw new Error('no note'); return n; });
    expect(note.textContent).toBe("Not deleted: \"Home\" is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first.");
    expect(document.querySelector(c.rowSelector('plex'))).not.toBeNull();
  });

  it('an edit session on that dashboard here: refused before anything is sent', async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(dashboardsBeingEdited).mockReturnValue(new Set(['d']));
    c.render();
    const row = await c.row('plex');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    const note = await waitFor(() => { const n = row.querySelector('[data-row-note]'); if (!n) throw new Error('no note'); return n; });
    expect(note.textContent).toContain('Not deleted: "Home" is being edited in another tab or window of this browser');
    expect(api.saveDashboard).not.toHaveBeenCalled();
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
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
    const [, sent, rev] = vi.mocked(api.saveDashboard).mock.calls[0];
    expect(rev).toBe(4);
    const media = (sent.tabs[0].items[0] as unknown as { folder: { items: { id: string; name: string }[] } }).folder.items;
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

describe('Check all links: Delete for the ticked tiles', () => {
  it('deletes every ticked tile after one confirmation, and their rows go', async () => {
    savedOk();
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex'), failure('plex2', 'Plex 2')]));
    render(CheckAllLinks);
    await waitFor(() => expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(2));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Plex' }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Plex 2' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Delete 2 tiles' }));
    await waitFor(() => expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(0));
    expect(vi.mocked(confirm).mock.calls[0][0].title).toBe('Delete these 2 tiles?');
    expect(tilesIn(vi.mocked(api.saveDashboard).mock.calls[0][1])).toEqual([]);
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

// ---- Fix round 1: conflicts, the safety net, gone tiles, one message for a lease refusal.

/** The dashboards as "someone else" saved them: `edit` changes Home, revision 5. */
function changedElsewhere(edit: (d: TreeDashboard) => void, more: TreeDashboard[] = []) {
  const d = home();
  edit(d);
  d.revision = 5;
  serverDoc = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d, ...more] };
}
const mediaOf = (d: TreeDashboard) =>
  (d.tabs[0].items[0] as unknown as { folder: { items: Record<string, unknown>[] } }).folder.items;
const conflict = () => new api.ConflictError('d', 5, undefined, 'Home');
const noteOf = (row: HTMLElement) =>
  waitFor(() => {
    const n = row.querySelector('[data-row-note]');
    if (!n) throw new Error('no note');
    return n.textContent!;
  });

describe('Edit… after a conflict', () => {
  async function openAndRename(to: string) {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex')]));
    render(CheckAllLinks);
    const row = await found('[data-check-failed="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit…' }));
    const name = (await screen.findByLabelText(/^Name/)) as HTMLInputElement;
    await fireEvent.input(name, { target: { value: to } });
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    return row;
  }

  it('clean: the dialog carries on from the tile as it is now, with the typed change on top, and saves at the new revision', async () => {
    // Someone else changed Plex 2 (not this tile).
    changedElsewhere((d) => (mediaOf(d)[1].name = 'Plex two'));
    vi.mocked(api.saveDashboard).mockRejectedValueOnce(conflict());
    await openAndRename('Plex server');
    const err = await screen.findByTestId('entry-save-error');
    expect(err.textContent).toContain('someone else changed this dashboard meanwhile');
    expect(((await screen.findByLabelText(/^Name/)) as HTMLInputElement).value).toBe('Plex server');
    savedOk();
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(2));
    const [, sent, rev] = vi.mocked(api.saveDashboard).mock.calls[1];
    expect(rev).toBe(5);
    expect(mediaOf(sent).map((n) => n.name)).toEqual(['Plex server', 'Plex two']);
  });

  it('a colour taken off is one of your changes too: the second Save takes it off', async () => {
    const coloured = (d: TreeDashboard) => (mediaOf(d)[0].color = '#112233');
    const d = home();
    coloured(d);
    setConfig(d);
    changedElsewhere((x) => { coloured(x); mediaOf(x)[1].name = 'Plex two'; });
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex')]));
    vi.mocked(api.saveDashboard).mockRejectedValueOnce(conflict());
    render(CheckAllLinks);
    const row = await found('[data-check-failed="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit…' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'None (use theme default)' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await screen.findByTestId('entry-save-error');
    savedOk();
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(2));
    expect(mediaOf(vi.mocked(api.saveDashboard).mock.calls[1][1])[0]).not.toHaveProperty('color');
  });

  it('a changed Tile type is one of your changes: a note made a link stays a link, its address kept', async () => {
    const note = { kind: 'note', id: 'plex', name: 'Plex', description: 'Upstairs', note: { noteDroop: false }, icon: '', size: 'medium' };
    const d = home();
    mediaOf(d)[0] = { ...note };
    setConfig(d);
    changedElsewhere((x) => { mediaOf(x)[0] = { ...note }; mediaOf(x)[1].name = 'Plex two'; });
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex')]));
    vi.mocked(api.saveDashboard).mockRejectedValueOnce(conflict());
    render(CheckAllLinks);
    const row = await found('[data-check-failed="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit…' }));
    await fireEvent.change(await screen.findByLabelText('Tile type'), { target: { value: 'link' } });
    await fireEvent.input(await screen.findByLabelText(/^Address/), { target: { value: 'http://plex.example.lan:32400' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await screen.findByTestId('entry-save-error');
    expect(((await screen.findByLabelText('Tile type')) as HTMLSelectElement).value).toBe('link');
    expect((screen.getByLabelText(/^Address/) as HTMLInputElement).value).toBe('http://plex.example.lan:32400');
    savedOk();
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(2));
    const [saved, other] = mediaOf(vi.mocked(api.saveDashboard).mock.calls[1][1]);
    expect(saved).toMatchObject({ kind: 'link', link: { url: 'http://plex.example.lan:32400' } });
    expect(saved).not.toHaveProperty('note');
    expect(other.name).toBe('Plex two');
  });

  it('not clean (the same field changed there): the dialog closes and says to click Edit… again', async () => {
    changedElsewhere((d) => (mediaOf(d)[0].name = 'Plex renamed there'));
    vi.mocked(api.saveDashboard).mockRejectedValueOnce(conflict());
    const row = await openAndRename('Plex server');
    expect(await noteOf(row)).toBe(EDIT_CONFLICT_CLOSED);
    expect(document.getElementById('entry-edit')).toBeNull();
    expect(api.saveDashboard).toHaveBeenCalledTimes(1);
  });
});

describe('Delete after a conflict: the list really is brought up to date', () => {
  it('Dead links reads its list again from the server', async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.saveDashboard).mockRejectedValue(conflict());
    vi.mocked(api.getDeadLinks).mockResolvedValue(deadReport(['plex']));
    changedElsewhere(() => undefined);
    render(DeadLinks);
    const row = await found('[data-dead-link="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    expect(await noteOf(row)).toContain('The list below has been brought up to date');
    expect(api.getDeadLinks).toHaveBeenCalledTimes(2);
  });

  it("Dead links: when its list can't be read again, the row says so, never 'brought up to date'", async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.saveDashboard).mockRejectedValue(conflict());
    vi.mocked(api.getDeadLinks)
      .mockResolvedValueOnce(deadReport(['plex']))
      .mockRejectedValueOnce(new Error('HOPS is unreachable'));
    changedElsewhere(() => undefined);
    render(DeadLinks);
    const row = await found('[data-dead-link="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    const said = () => {
      let t: { message: string }[] = [];
      toast.subscribe((x) => (t = x))();
      return t.map((x) => x.message).join(' | ') + ' | ' + (document.body.textContent ?? '');
    };
    await waitFor(() => expect(said()).toContain("The list couldn't be brought up to date: HOPS is unreachable"));
    expect(said()).not.toContain('The list below has been brought up to date');
    expect(document.body.textContent).toContain("Couldn't load the dead-link report: HOPS is unreachable");
  });

  it('Check all links marks a tile deleted there, and says so', async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.saveDashboard).mockRejectedValue(conflict());
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex'), failure('plex2', 'Plex 2')]));
    changedElsewhere((d) => mediaOf(d).splice(1, 1)); // Plex 2 deleted there
    render(CheckAllLinks);
    const row = await found('[data-check-failed="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    expect(await noteOf(row)).toContain('Not deleted: a dashboard was changed somewhere else');
    expect((await found('[data-check-failed="plex2"] [data-gone]')).textContent).toContain('Deleted after this check ran');
  });

  it('a reload that fails says so instead of claiming the list is up to date', async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.saveDashboard).mockRejectedValue(conflict());
    const { loadConfig } = await import('#lib/stores/config.ts');
    vi.mocked(loadConfig).mockImplementationOnce(async () => configError.set('HOPS is unreachable'));
    render(Duplicates);
    const row = await found('[data-dup-tile="plex"]', 2000);
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    const note = await noteOf(row);
    expect(note).toContain('Reloading the dashboards failed too (HOPS is unreachable)');
    expect(note).not.toContain('brought up to date');
  });
});

describe('Check all links: Delete for the ticked tiles, harder cases', () => {
  const other = (): TreeDashboard => ({
    id: 'e', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 2,
    tabs: [{ id: 'u', name: 'Bench', stopsStatusChecks: false, items: [{ ...tile('nas', 'NAS', 'http://nas.example.lan'), placement: { x: 0, y: 0 } }] }]
  }) as unknown as TreeDashboard;
  const nas = (): api.LinkCheckFailure => ({ ...failure('nas', 'NAS'), dashboardId: 'e', dashboardName: 'Lab', dashboardPath: '/lab', tabId: 'u', folderIds: [], path: ['Lab', 'Bench'] });
  const tickAndDelete = async (names: string[], button: string) => {
    for (const n of names) await fireEvent.click(screen.getByRole('checkbox', { name: `Tick ${n}` }));
    await fireEvent.click(screen.getByRole('button', { name: button }));
  };

  it("a partial failure across two dashboards: the saved one's rows go, the message names it, the others stay", async () => {
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home(), other()] } as unknown as Config);
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.saveDashboard)
      .mockImplementationOnce(async (_id, d, rev) => ({ revision: rev + 1, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...d, revision: rev + 1 }, other()] } as never }))
      .mockRejectedValueOnce(new Error('disk full'));
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex'), nas()]));
    render(CheckAllLinks);
    await waitFor(() => expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(2));
    await tickAndDelete(['Plex', 'NAS'], 'Delete 2 tiles');
    const err = await found('[data-state="delete-failed"]');
    expect(err.textContent).toContain('Not deleted: disk full. Already saved before this failed: "Home".');
    expect(err.textContent).toContain('Settings (the gear) › Backups');
    expect(document.querySelector('[data-check-failed="plex"]')).toBeNull();
    expect(document.querySelector('[data-check-failed="nas"]')).not.toBeNull();
  });

  it('a ticked tile gone since the check is named with what became of it, and its row marked', async () => {
    // Plex 2 was moved to Lab since the check; Plex is still here.
    const lab = other();
    (lab.tabs[0].items as unknown[]).push({ ...tile('plex2', 'Plex 2', 'http://plex.example.lan/'), placement: { x: 4, y: 0 } });
    const d = home();
    mediaOf(d).splice(1, 1);
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d, lab] } as unknown as Config);
    vi.mocked(confirm).mockResolvedValue(true);
    vi.mocked(api.saveDashboard).mockImplementation(async (_id, sent, rev) => ({
      revision: rev + 1,
      layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...sent, revision: rev + 1 }, lab] } as never
    }));
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(lastCheck([failure('plex', 'Plex'), failure('plex2', 'Plex 2')]));
    render(CheckAllLinks);
    await waitFor(() => expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(2));
    await tickAndDelete(['Plex', 'Plex 2'], 'Delete 2 tiles');
    const ok = await found('[data-state="deleted"]');
    expect(ok.textContent).toContain('"Plex 2" (moved to "Lab › Bench")');
    expect(vi.mocked(confirm).mock.calls[0][0].notes?.join(' ')).toContain('"Plex 2" (moved to "Lab › Bench")');
    // Moved, not deleted: the row says where it is now.
    expect((await found('[data-check-failed="plex2"] [data-moved]')).textContent).toContain('it is now in "Lab › Bench"');
    expect(document.querySelector('[data-check-failed="plex2"] [data-gone]')).toBeNull();
  });
});

describe('the safety net and one message', () => {
  it('the Delete question is short: where it is, the way back, and a link to which backups are kept', async () => {
    vi.mocked(confirm).mockResolvedValue(false);
    render(Duplicates);
    const row = await found('[data-dup-tile="plex"]', 2000);
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(confirm).toHaveBeenCalled());
    const ask = vi.mocked(confirm).mock.calls[0][0];
    expect(ask.title).toBe('Delete "Plex"?');
    expect(ask.notes?.join(' ')).toContain("There's no Undo. HOPS backs up all dashboards just before saving, so you can get it back from Settings (the gear) › Backups");
    expect(ask.link).toEqual({ href: '/settings/global#backups', text: 'Which backups HOPS keeps' });
    // The retention sentence is behind the link now, not in the question.
    expect(JSON.stringify(ask)).not.toContain('HOPS keeps the newest');
  });

  it("a lease refusal is said on the row once; the toast is fetchAPI's own (with Take over editing)", async () => {
    vi.mocked(confirm).mockResolvedValue(true);
    const words = "\"Home\" is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first.";
    vi.mocked(api.saveDashboard).mockRejectedValue(new api.EditLeaseError(words, 'd', 'Home'));
    render(Duplicates);
    const row = await found('[data-dup-tile="plex"]', 2000);
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete' }));
    expect(await noteOf(row)).toContain(words);
    let toasts: { message: string }[] = [];
    toast.subscribe((t) => (toasts = t))();
    expect(toasts.filter((t) => t.message.includes(words))).toHaveLength(0);
  });

  it('a row gone from its dashboard when Edit… is clicked says it moved, and where', async () => {
    const d = home();
    mediaOf(d).splice(0, 1);
    const lab = { id: 'e', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 2, tabs: [{ id: 'u', name: 'Bench', stopsStatusChecks: false, items: [{ ...tile('plex', 'Plex', 'http://plex.example.lan'), placement: { x: 0, y: 0 } }] }] };
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d, lab] } as unknown as Config);
    vi.mocked(api.getDeadLinks).mockResolvedValue(deadReport(['plex']));
    render(DeadLinks);
    const row = await found('[data-dead-link="plex"]');
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit…' }));
    expect(await noteOf(row)).toBe('"Plex" was moved to "Lab › Bench" since this list was made, so nothing was changed. The list below has been brought up to date.');
    expect(api.getDeadLinks).toHaveBeenCalledTimes(2);
  });
});
