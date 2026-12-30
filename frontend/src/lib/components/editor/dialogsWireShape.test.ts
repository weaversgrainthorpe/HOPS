import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return {
    ...actual,
    getDashboardSettings: vi.fn(),
    saveDashboard: vi.fn(),
    listSettings: vi.fn(),
    getBackgrounds: vi.fn(() => Promise.resolve({ categories: [], images: [] })),
    getBackgroundUsage: vi.fn(() => Promise.resolve({ uses: {}, files: {} })),
    deleteBackground: vi.fn()
  };
});

import * as api from '#lib/utils/api.ts';
import cases from '../../../../../backend/internal/api/testdata/read_cases.generated.json';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { config } from '#lib/stores/config.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { session, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { addTabWith, editFolder, editNode, editTab, tabFields } from '#lib/editor/editorActions.ts';
import { resetStatusBaseCache } from '#lib/stores/statusCheckBase.ts';
import { savedDashboard } from '#lib/utils/api.ts';
import { firstFreeCell } from '#lib/editor/treeOps.ts';
import { isFolderItem } from '#lib/types/views.ts';
import type { TreeDashboard, TreeItem, TileItem, FolderItem } from '#lib/types/layout.ts';
import EntryEditModal from '../admin/EntryEditModal.svelte';
import FolderEditModal from './FolderEditModal.svelte';
import TabEditModal from '../admin/TabEditModal.svelte';
import DashboardEditModal from './DashboardEditModal.svelte';
import { startSession } from './editorTestKit';
import { draftShapeProblems, saveShapeProblems } from '../../../test/wireShape';

// Review 4, finding 4 (step 16): each dialog's Save output, put into the draft the way the editor does it
// (EditorDialogs: editNode, editFolder; Dashboard: editTab/addTabWith over tabFields; the dashboard dialog: setLook
// itself), over the fixture dashboards as the server reads them. After each, the draft has no key outside the
// generated types and none in the wrong place, and neither has what a save would send.

const fixtures = (cases as { fixture: string; wire: TreeDashboard[] }[]).flatMap((c) =>
  c.wire.filter((d) => d.tabs.length > 0).map((d): [string, TreeDashboard] => [`${c.fixture} ${d.id}`, d]));

/** The first item of each kind on a tab and inside a folder (each dialog once per place it is used). */
function samples(d: TreeDashboard): TreeItem[] {
  const seen = new Map<string, TreeItem>();
  const walk = (items: TreeItem[], where: string) => items.forEach((n) => {
    const key = `${n.kind}@${where}`;
    if (!seen.has(key)) seen.set(key, n);
    if (isFolderItem(n)) walk(n.folder.items, 'folder');
  });
  d.tabs.forEach((t) => walk(t.items, 'tab'));
  return [...seen.values()];
}

const draft = () => get(session)!.draft;
const clickSave = () => fireEvent.click(screen.getAllByRole('button', { name: /^(Save|Create)/ })[0]);

function expectGoodShape(what: string) {
  expect({ what, problems: draftShapeProblems(draft()) }).toEqual({ what, problems: [] });
  expect({ what, problems: saveShapeProblems(savedDashboard(draft())) }).toEqual({ what, problems: [] });
}

beforeEach(() => {
  vi.clearAllMocks();
  resetEditSessionForTests();
  resetStatusBaseCache();
  editMode.set(true);
  vi.mocked(api.listSettings).mockResolvedValue({ settings: [] } as never);
  vi.mocked(api.getDashboardSettings).mockResolvedValue({
    overrides: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    effective: { statusChecksEnabled: true, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 10, editIdleTimeoutMinutes: 15, animatedFolderBackgrounds: false },
    inherited: { statusChecksEnabled: true, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 10, editIdleTimeoutMinutes: 15, animatedFolderBackgrounds: false },
    revision: 1
  } as never);
});
afterEach(() => {
  cleanup();
  editMode.set(false);
});

function start(d0: TreeDashboard) {
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [structuredClone(d0)] } as never);
  startSession(d0.id);
}

describe("each dialog's Save output over the fixtures (review 4, finding 4)", () => {
  it.each(fixtures)('%s: tile and folder dialogs', async (_name, d0) => {
    start(d0);
    const list = samples(d0);
    expect(list.length).toBeGreaterThan(0);
    for (const n of list) {
      const onSave = vi.fn();
      if (isFolderItem(n)) {
        render(FolderEditModal, { folder: n as FolderItem, onSave, onCancel: vi.fn(), dashboardId: d0.id });
      } else {
        render(EntryEditModal, { entry: n as TileItem, onSave, onCancel: vi.fn() });
      }
      await tick();
      await clickSave();
      if (!onSave.mock.calls.length && !isFolderItem(n)) {
        // An old tile with no name or address (v2_messy): the dialog asks for them before it saves, as for the admin.
        await fireEvent.input(screen.getByLabelText('Name *'), { target: { value: n.name || 'Named' } });
        if (n.kind === 'link') await fireEvent.input(screen.getByLabelText(/^Address/), { target: { value: n.link?.url || 'https://a.example.com' } });
        await clickSave();
      }
      expect(onSave, `${n.kind} ${n.id}: Save`).toHaveBeenCalledTimes(1);
      const [out, extra] = onSave.mock.calls[0];
      const ok = isFolderItem(n) ? editFolder(n.id, out) : editNode(n.id, out, extra ?? {});
      expect(ok, `${n.kind} ${n.id}: put into the draft`).toBe(true);
      expectGoodShape(`${n.kind} ${n.id}`);
      cleanup();
    }
  });

  it('the remote script tile dialog (no fixture has a remote script tile, so one is added to a fixture as the server would send it)', async () => {
    const [, base] = fixtures.find(([n]) => n.startsWith('v32_dev'))!;
    const d0 = structuredClone(base);
    const { x, y } = firstFreeCell(d0.tabs[0].items, 4, 4); // a Medium tile's square; its placement is its corner
    const script = { id: 's1', kind: 'script', name: 'Back up', size: 'medium', placement: { x, y }, script: { computer: 'nas', action: 'backup', showOutput: true, whenClicked: 'run', signedInOnly: true } } as unknown as TileItem;
    d0.tabs[0].items.push(script);
    start(d0);
    const onSave = vi.fn();
    render(EntryEditModal, { entry: script, onSave, onCancel: vi.fn() });
    await tick();
    await clickSave();
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(editNode('s1', onSave.mock.calls[0][0], onSave.mock.calls[0][1] ?? {})).toBe(true);
    expect(draft().tabs[0].items.find((n) => n.id === 's1')?.kind).toBe('script');
    expectGoodShape('a remote script tile');
  });

  it.each(fixtures)('%s: the tab dialog (an edit, and a new tab)', async (_name, d0) => {
    start(d0);
    const t = d0.tabs[0];
    const onSave = vi.fn();
    render(TabEditModal, {
      tabName: t.name, tabIcon: t.icon, tabIconBgColor: t.iconBgColor, tabColor: t.color, tabOpacity: t.opacity, tabTextColor: t.textColor,
      tabTextOpacity: t.textOpacity, tabIconOpacity: t.iconOpacity, tabBackground: t.background, tabStopsStatusChecks: t.stopsStatusChecks === true,
      onSave, onCancel: vi.fn()
    });
    await clickSave();
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(editTab(t.id, tabFields(...(onSave.mock.calls[0] as Parameters<typeof tabFields>)))).toBe(true);
    expectGoodShape('a tab edited');
    cleanup();
    const onNew = vi.fn();
    render(TabEditModal, { tabName: '', onSave: onNew, onCancel: vi.fn() });
    await fireEvent.input(screen.getByRole('textbox', { name: /name/i }), { target: { value: 'New tab' } });
    await clickSave();
    expect(onNew).toHaveBeenCalledTimes(1);
    expect(addTabWith(tabFields(...(onNew.mock.calls[0] as Parameters<typeof tabFields>)))).toBeTruthy();
    expectGoodShape('a new tab');
  });

  it.each(fixtures)('%s: the dashboard dialog', async (_name, d0) => {
    start(d0);
    const onClose = vi.fn();
    render(DashboardEditModal, {
      props: { dashboardId: d0.id, name: d0.name, path: d0.path, header: d0.header, background: d0.background, newItemSize: d0.newItemSize ?? 'medium', onClose }
    });
    await fireEvent.input(screen.getByLabelText('Dashboard name'), { target: { value: `${d0.name} again` } });
    await clickSave();
    await vi.waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(draft().name).toBe(`${d0.name} again`);
    expectGoodShape('the dashboard edited');
  });
});
