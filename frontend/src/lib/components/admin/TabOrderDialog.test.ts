import { describe, it, expect, beforeEach, vi, onTestFinished } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn()
}));
// The leave guard lives in the layout (editSession's guardNavigation); tests play navigations through it.
const nav = vi.hoisted(() => ({ goto: vi.fn(async (_h?: string) => {}), after: [] as (() => void)[] }));
vi.mock('$app/navigation', () => ({ goto: nav.goto, beforeNavigate: () => {}, afterNavigate: (fn: () => void) => nav.after.push(fn) }));
vi.mock('#lib/stores/confirmModal.ts', async () => ({
  ...(await vi.importActual<object>('#lib/stores/confirmModal.ts')),
  confirmChoice: vi.fn()
}));
vi.mock('#lib/stores/config.ts', async () => ({
  ...(await vi.importActual<object>('#lib/stores/config.ts')),
  loadConfig: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { get } from 'svelte/store';
import { loadConfig, config, configError, SIGNED_OUT_VIEW, migrationFailure, migrationFailureKind } from '#lib/stores/config.ts';
import { PAGE_OUT_OF_DATE } from '#lib/utils/api.ts';
import { guardNavigation, guardUnload, pageUnsaved, session, setPageSave, undo, redo, apply as applyEdit } from '#lib/stores/editSession.ts';
import { confirmChoice } from '#lib/stores/confirmModal.ts';
import { draft } from '#lib/components/editor/editorTestKit.ts';
import { toast } from '#lib/stores/toast.ts';
import { setLayout, resetEditor, startSession } from '#lib/components/editor/editorTestKit.ts';
import TabOrderDialog from './TabOrderDialog.svelte';
import type { TreeDashboard } from '#lib/types/layout.ts';

const save = api.saveDashboard as unknown as ReturnType<typeof vi.fn>;
const load = loadConfig as unknown as ReturnType<typeof vi.fn>;
const ask = confirmChoice as unknown as ReturnType<typeof vi.fn>;

const tab = (id: string) => ({ id, name: id, stopsStatusChecks: false, items: [] });
const dash = (ids: string[], revision = 4): TreeDashboard => ({ id: 'd1', name: 'Home', path: '/home', position: 0, revision, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: ids.map(tab) });
const SIX = ['t1', 't2', 't3', 't4', 't5', 't6'];

const rows = () => [...document.querySelectorAll('[data-tab-row]')].map((r) => r.getAttribute('data-tab-row'));
const nums = () => [...document.querySelectorAll('[data-tab-row] .num')].map((n) => n.textContent);
const tickRow = (name: string) => fireEvent.click(screen.getByRole('checkbox', { name }));
const btn = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;
const onClose = vi.fn();
/** The dialog as Settings › Dashboards opens it (Save saves straight away). */
const open = (dashboardId = 'd1') => render(TabOrderDialog, { dashboardId, saveTo: 'server', onClose });

beforeEach(() => {
  resetEditor();
  save.mockReset();
  load.mockReset();
  ask.mockReset();
  nav.goto.mockClear();
  nav.after.length = 0;
  onClose.mockReset();
  configError.set(null);
  setLayout([dash(SIX)]);
});

describe('Tab order dialog (Settings › Dashboards: Save saves straight away)', () => {
  it('shows every tab numbered in the stored order', () => {
    open();
    expect(screen.getByRole('dialog', { name: 'Tab order: Home' })).toBeTruthy();
    expect(document.querySelector('.lede')!.textContent).toContain('6 tabs.');
    expect(document.querySelector('.lede')!.textContent).toContain('Nothing changes on the dashboard until you Save.');
    expect(rows()).toEqual(SIX);
    expect(nums()).toEqual(['1', '2', '3', '4', '5', '6']);
    expect(screen.getByText('No changes')).toBeTruthy();
    expect(btn('Save').disabled).toBe(true);
  });

  it('↓ moves one place and marks unsaved', async () => {
    open();
    await fireEvent.click(btn('Move t1 down'));
    expect(rows()).toEqual(['t2', 't1', 't3', 't4', 't5', 't6']);
    expect(screen.getByText('Unsaved changes')).toBeTruthy();
    expect(btn('Save').disabled).toBe(false);
  });

  it('to the top and to the bottom buttons work, and the ends are disabled', async () => {
    open();
    expect(btn('Move t1 up').disabled).toBe(true);
    expect(btn('Move t6 to the bottom').disabled).toBe(true);
    await fireEvent.click(btn('Move t5 to the top'));
    await fireEvent.click(btn('Move t1 to the bottom'));
    expect(rows()).toEqual(['t5', 't2', 't3', 't4', 't6', 't1']);
  });

  it('tick two and Move ticked to top moves them as a block', async () => {
    open();
    expect(screen.getByText('0 ticked')).toBeTruthy();
    await tickRow('t3');
    await tickRow('t5');
    expect(screen.getByText('2 ticked')).toBeTruthy();
    await fireEvent.click(btn('Move ticked to top'));
    expect(rows()).toEqual(['t3', 't5', 't1', 't2', 't4', 't6']);
    await fireEvent.click(btn('Move ticked to bottom'));
    expect(rows()).toEqual(['t1', 't2', 't4', 't6', 't3', 't5']);
  });

  it('Move ticked to position 4', async () => {
    open();
    await tickRow('t1');
    await tickRow('t2');
    await fireEvent.input(screen.getByLabelText('Move ticked to position'), { target: { value: '4' } });
    await fireEvent.click(btn('Move'));
    expect(rows()).toEqual(['t3', 't4', 't5', 't1', 't2', 't6']);
  });

  it('Sort by name is one Undo step', async () => {
    setLayout([dash(['b', 'c', 'a'])]);
    open();
    await fireEvent.click(btn('Sort by name'));
    expect(rows()).toEqual(['a', 'b', 'c']);
    await fireEvent.click(btn('Undo'));
    expect(rows()).toEqual(['b', 'c', 'a']);
    expect(screen.getByText('No changes')).toBeTruthy();
    expect(btn('Undo').disabled).toBe(true);
  });

  it('Discard returns to the saved order', async () => {
    open();
    await fireEvent.click(btn('Move t1 to the bottom'));
    await fireEvent.click(btn('Move t2 to the bottom'));
    await fireEvent.click(btn('Discard'));
    expect(rows()).toEqual(SIX);
  });

  it('the find box narrows the list but numbers stay the real positions', async () => {
    open();
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 't5' } });
    expect(rows()).toEqual(['t5']);
    expect(nums()).toEqual(['5']);
  });

  it('dropping a row on another moves it there (a ticked row takes the ticked rows with it)', async () => {
    open();
    const row = (id: string) => document.querySelector(`[data-tab-row="${id}"]`)!;
    await fireEvent.dragStart(row('t3'));
    await fireEvent.dragOver(row('t1'));
    await fireEvent.drop(row('t1'));
    expect(rows()).toEqual(['t3', 't1', 't2', 't4', 't5', 't6']);
    await tickRow('t5');
    await tickRow('t6');
    await fireEvent.dragStart(row('t5'));
    await fireEvent.dragOver(row('t1'));
    await fireEvent.drop(row('t1'));
    expect(rows()).toEqual(['t3', 't5', 't6', 't1', 't2', 't4']);
  });

  it('Save sends one reorderTabs save with the base revision', async () => {
    save.mockResolvedValue({ revision: 5, layout: { dashboards: [dash(['t2', 't1', 't3', 't4', 't5', 't6'], 5)] } });
    const ok = vi.spyOn(toast, 'success');
    open();
    await fireEvent.click(btn('Move t1 down'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(ok).toHaveBeenCalledWith('Saved the tab order'));
    expect(save).toHaveBeenCalledTimes(1);
    const [id, d, rev] = save.mock.calls[0];
    expect(id).toBe('d1');
    expect(rev).toBe(4);
    expect(d.tabs.map((t: { id: string }) => t.id)).toEqual(['t2', 't1', 't3', 't4', 't5', 't6']);
    // A save that went through closes the dialog.
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('refuses while that dashboard is being edited, and sends nothing', async () => {
    const { setOtherTabsEditing } = await import('#lib/stores/editSession.ts');
    setOtherTabsEditing(() => new Set(['d1']));
    onTestFinished(() => setOtherTabsEditing(null));
    open();
    await fireEvent.click(btn('Move t1 down'));
    await fireEvent.click(btn('Save'));
    expect(screen.getByRole('alert').textContent).toBe(
      'Not saved: "Home" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then save the tab order.'
    );
    expect(save).not.toHaveBeenCalled();
    expect(rows()[0]).toBe('t2');
    expect(onClose).not.toHaveBeenCalled();
  });

  it("a 409 keeps the user's order, applies it to the latest version, and names what changed", async () => {
    save.mockRejectedValue(new api.ConflictError('d1', 9));
    load.mockImplementation(async () => {
      setLayout([dash(['t1', 't2', 't4', 't5', 't6', 't7'], 9)]);
    });
    open();
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('changed somewhere else'));
    expect(rows()).toEqual(['t6', 't1', 't2', 't4', 't5', 't7']);
    const msg = screen.getByRole('alert').textContent!;
    expect(msg).toContain('new tabs added at the end: t7');
    expect(msg).toContain('tabs no longer there: t3');
    expect(msg.endsWith('Check it and Save again.')).toBe(true);
    expect(save).toHaveBeenCalledTimes(1);
    expect(btn('Save').disabled).toBe(false);
    expect(onClose).not.toHaveBeenCalled();
    // Discard returns to the FRESH saved order.
    await fireEvent.click(btn('Discard'));
    expect(rows()).toEqual(['t1', 't2', 't4', 't5', 't6', 't7']);
  });

  it('a 409 whose latest version cannot be read says so and keeps the order', async () => {
    save.mockRejectedValue(new api.ConflictError('d1', 9));
    load.mockResolvedValue(undefined);
    open();
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('could not be read'));
    expect(rows()[0]).toBe('t6');
  });

  it('any other save failure is shown with its reason and keeps the order', async () => {
    save.mockRejectedValue(new Error('disk full'));
    open();
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('Not saved: disk full'));
    expect(rows()[0]).toBe('t6');
    expect(btn('Save').disabled).toBe(false);
  });

  it('a downward drag shows the line under the row it will land after, an upward one above', async () => {
    open();
    const row = (id: string) => document.querySelector(`[data-tab-row="${id}"]`)!;
    await fireEvent.dragStart(row('t2'));
    await fireEvent.dragOver(row('t5'));
    expect(row('t5').classList.contains('over-after')).toBe(true);
    expect(row('t5').classList.contains('over')).toBe(false);
    await fireEvent.dragOver(row('t1'));
    expect(row('t1').classList.contains('over')).toBe(true);
    expect(row('t1').classList.contains('over-after')).toBe(false);
  });

  it('dropping downward lands after the target', async () => {
    open();
    const row = (id: string) => document.querySelector(`[data-tab-row="${id}"]`)!;
    await fireEvent.dragStart(row('t2'));
    await fireEvent.dragOver(row('t5'));
    await fireEvent.drop(row('t5'));
    expect(rows()).toEqual(['t1', 't3', 't4', 't5', 't2', 't6']);
  });

  it('Move to position is off with an empty or fractional box, and says why', async () => {
    open();
    await tickRow('t1');
    const box = screen.getByLabelText('Move ticked to position');
    await fireEvent.input(box, { target: { value: '' } });
    expect(btn('Move').disabled).toBe(true);
    expect(screen.getByText('Enter a whole number from 1 to 6.')).toBeTruthy();
    await fireEvent.input(box, { target: { value: '2.5' } });
    expect(btn('Move').disabled).toBe(true);
    expect(rows()).toEqual(SIX);
  });

  it('an out-of-range position is refused with the range, never clamped (rulebook 21)', async () => {
    open();
    await tickRow('t1');
    await tickRow('t2');
    const box = screen.getByLabelText('Move ticked to position') as HTMLInputElement;
    await fireEvent.input(box, { target: { value: '99' } });
    expect(btn('Move').disabled).toBe(true);
    expect(screen.getByText('Enter a whole number from 1 to 5.')).toBeTruthy();
    expect(box.value).toBe('99');
    await fireEvent.input(box, { target: { value: '5' } });
    await fireEvent.click(btn('Move'));
    expect(rows()).toEqual(['t3', 't4', 't5', 't6', 't1', 't2']);
  });

  it('config changed elsewhere while open: Save sends nothing, merges onto the latest, second Save uses the new revision', async () => {
    open();
    await fireEvent.click(btn('Move t6 to the top'));
    setLayout([dash(['t1', 't2', 't4', 't5', 't6', 't7'], 9)]);
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('changed somewhere else'));
    expect(save).not.toHaveBeenCalled();
    expect(rows()).toEqual(['t6', 't1', 't2', 't4', 't5', 't7']);
    const msg = screen.getByRole('alert').textContent!;
    expect(msg).toContain('new tabs added at the end: t7');
    expect(msg).toContain('tabs no longer there: t3');
    save.mockResolvedValue({ revision: 10, layout: { dashboards: [dash(['t6', 't1', 't2', 't4', 't5', 't7'], 10)] } });
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    const [, d, rev] = save.mock.calls[0];
    expect(rev).toBe(9);
    expect(d.tabs.map((t: { id: string }) => t.id)).toEqual(['t6', 't1', 't2', 't4', 't5', 't7']);
  });

  it('says so for an unknown id', () => {
    open('nope');
    expect(screen.getByText('This dashboard no longer exists. It may have been deleted.')).toBeTruthy();
  });

  it('is a dialog: the × and Escape close it, sending nothing and keeping nothing', async () => {
    open();
    await fireEvent.click(btn('Move t1 down'));
    await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(onClose).toHaveBeenCalledTimes(1);
    await fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(2);
    expect(save).not.toHaveBeenCalled();
    // Never a link out of it (it is not a page): no "‹ Dashboards".
    expect(screen.queryByRole('link', { name: 'Dashboards' })).toBeNull();
  });

  it('says so for a one-tab dashboard', () => {
    setLayout([dash(['t1'])]);
    open();
    expect(screen.getByText('This dashboard has only one tab, so there is nothing to reorder.')).toBeTruthy();
  });

  it('a failed config load shows the error and a Retry, never Loading… forever', async () => {
    config.set(null);
    configError.set('Server error (500)');
    open();
    expect(screen.queryByText('Loading…')).toBeNull();
    expect(screen.getByRole('alert').textContent).toContain("Couldn't load the dashboards: Server error (500).");
    await fireEvent.click(btn('Retry'));
    expect(load).toHaveBeenCalledTimes(1);
  });

  it('a save HOPS may have made is never called not saved', async () => {
    save.mockRejectedValue(new Error("HOPS may have saved your changes, but this page couldn't read its answer, so it can't tell. Reload the page to check."));
    open();
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe("HOPS may have saved your changes, but this page couldn't read its answer, so it can't tell. Reload the page to check."));
  });

  it('a save error ending in a full stop is not doubled', async () => {
    save.mockRejectedValue(new Error('The tab order is not valid.'));
    open();
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('Not saved: The tab order is not valid. Your order is kept.'));
  });

  it.each([
    ["HOPS couldn't store it", "Couldn't save the dashboard, nothing was changed. Try again; if it keeps happening, restart HOPS from Settings › Global settings."],
    ['HOPS refused what the page sent', "Not saved: HOPS couldn't read what this page sent; reload the page and try again."]
  ])("%s: said once, in HOPS's own words, with your order kept", async (_what, words) => {
    save.mockRejectedValue(new Error(words));
    open();
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(`${words} Your order is kept.`));
  });

  it('the drag handle is no keyboard stop (the move buttons are the keyboard path)', () => {
    open();
    expect(screen.queryByRole('button', { name: 'Drag t1' })).toBeNull();
    const grip = document.querySelector('[data-tab-row="t1"] .grip') as HTMLElement;
    expect(grip.tagName).toBe('SPAN');
    expect(grip.getAttribute('aria-hidden')).toBe('true');
    expect(grip.tabIndex).toBe(-1);
  });

  it("a 409 whose latest version is already in the user's order says there is nothing to save", async () => {
    save.mockRejectedValue(new api.ConflictError('d1', 9));
    // Elsewhere the same move was saved, and t7 was added.
    load.mockImplementation(async () => {
      setLayout([dash(['t6', 't1', 't2', 't3', 't4', 't5', 't7'], 9)]);
    });
    open();
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('changed somewhere else'));
    expect(screen.getByRole('alert').textContent).toBe(
      'Not saved: this dashboard was changed somewhere else. Its tabs are already in your order, so there is nothing to save — new tabs added at the end: t7.'
    );
    expect(btn('Save').disabled).toBe(true);
  });

  // A dialog is closed, not navigated away from (Task 147): its list never joins the page's leave
  // guard (OrderList pageGuard={false}). The page-guard cases that used to be here are the list
  // page's own now (DashboardList.test: the list's order still asks before leaving).
  describe('the leave guard is the page\'s, never the dialog\'s', () => {
    const navTo = (path: string) => {
      const cancel = vi.fn();
      guardNavigation({ willUnload: false, to: { url: new URL(`http://hops.test${path}`) }, cancel, type: 'link' }, async (h) => { await nav.goto(h); });
      return cancel;
    };

    it('an unsaved order in the dialog never sets pageUnsaved, and a navigation is not asked about', async () => {
      const { unmount } = open();
      await fireEvent.click(btn('Move t1 down'));
      expect(get(pageUnsaved)).toBe(false);
      expect(navTo('/settings').mock.calls.length).toBe(0);
      expect(ask).not.toHaveBeenCalled();
      nav.after.forEach((fn) => fn());
      expect(get(pageUnsaved)).toBe(false);
      unmount();
      expect(get(pageUnsaved)).toBe(false);
    });

    it("the page's unsaved state and its Save stay the page's while the dialog opens and closes", async () => {
      const pageSave = vi.fn(async () => true);
      const disposePage = setPageSave(pageSave); // the page under the dialog (Settings › Dashboards' list)
      pageUnsaved.set(true);
      const { unmount } = open();
      await fireEvent.click(btn('Move t1 down'));
      unmount();
      expect(get(pageUnsaved)).toBe(true);
      ask.mockResolvedValue('confirm');
      navTo('/settings');
      await waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
      expect(pageSave).toHaveBeenCalledTimes(1);
      expect(save).not.toHaveBeenCalled();
      disposePage();
      pageUnsaved.set(false);
    });

    it('a page unload is not held back by the dialog', async () => {
      open();
      await fireEvent.click(btn('Move t1 down'));
      const e = new Event('beforeunload', { cancelable: true });
      guardUnload(e as BeforeUnloadEvent);
      expect(e.defaultPrevented).toBe(false);
    });
  });

  describe('announcing a move', () => {
    const said = () => document.querySelector('[aria-live="polite"][data-testid="tab-order-announce"]')!.textContent;

    it('says where a tab went after a button move, a drop and a ticked block', async () => {
      open();
      expect(said()).toBe('');
      await fireEvent.click(btn('Move t2 down'));
      expect(said()).toBe('"t2" moved to position 3 of 6.');
      const row = (id: string) => document.querySelector(`[data-tab-row="${id}"]`)!;
      await fireEvent.dragStart(row('t6'));
      await fireEvent.dragOver(row('t1'));
      await fireEvent.drop(row('t1'));
      expect(said()).toBe('"t6" moved to position 1 of 6.');
      await tickRow('t3');
      await tickRow('t4');
      await fireEvent.click(btn('Move ticked to bottom'));
      expect(said()).toBe('2 tabs moved to position 5 of 6.');
    });

    it('the same words twice still change the text, or a screen reader stays silent', async () => {
      open();
      await tickRow('t3');
      await fireEvent.click(btn('Move ticked to top'));
      const first = said();
      expect(first).toBe('"t3" moved to position 1 of 6.');
      await fireEvent.click(btn('Move ticked to top'));
      const second = said();
      expect(second).not.toBe(first);
      expect(second!.trim()).toBe(first);
      await fireEvent.click(btn('Move ticked to top'));
      expect(said()).not.toBe(second);
      expect(said()!.trim()).toBe(first);
    });

    it('says when a change is undone, each time', async () => {
      open();
      await fireEvent.click(btn('Move t1 down'));
      await fireEvent.click(btn('Move t1 down'));
      await fireEvent.click(btn('Undo'));
      const first = said();
      expect(first).toBe('Last change undone.');
      await fireEvent.click(btn('Undo'));
      expect(said()).not.toBe(first);
      expect(said()!.trim()).toBe(first);
    });
  });

  describe('announcing sort and discard', () => {
    const said = () => document.querySelector('[aria-live="polite"][data-testid="tab-order-announce"]')!.textContent;

    it('says when Sort by name has run', async () => {
      setLayout([dash(['b', 'c', 'a'])]);
      open();
      expect(said()).toBe('');
      await fireEvent.click(btn('Sort by name'));
      expect(said()).toBe('Tabs sorted by name.');
    });

    it('says when changes are discarded', async () => {
      open();
      await fireEvent.click(btn('Move t1 down'));
      await fireEvent.click(btn('Discard'));
      expect(said()).toBe('Changes discarded. The saved order is back.');
    });
  });

  describe('saving checks', () => {
    it('an old layout form is shown and nothing is sent', async () => {
      open();
      await fireEvent.click(btn('Move t1 down'));
      config.update((c) => ({ ...c!, format: 0 }));
      await fireEvent.click(btn('Save'));
      expect(screen.getByRole('alert').textContent).toBe(PAGE_OUT_OF_DATE);
      expect(save).not.toHaveBeenCalled();
      expect(rows()[0]).toBe('t2');
    });

    it('the signed-out view is never saved: refused, said, the order kept', async () => {
      open();
      await fireEvent.click(btn('Move t1 down'));
      config.update((c) => ({ ...c!, signedOutView: true }));
      await fireEvent.click(btn('Save'));
      expect(screen.getByRole('alert').textContent).toBe(SIGNED_OUT_VIEW);
      expect(save).not.toHaveBeenCalled();
      expect(rows()[0]).toBe('t2');
    });

    it('a failed migration shows the migration-failed page state and keeps the order', async () => {
      save.mockRejectedValue(new api.MigrationFailedError('corrupt'));
      open();
      await fireEvent.click(btn('Move t1 down'));
      await fireEvent.click(btn('Save'));
      await waitFor(() => expect(get(migrationFailure)).toBe("HOPS couldn't update your saved dashboards to this version"));
      expect(get(migrationFailureKind)).toBe('corrupt');
      expect(screen.getByRole('alert').textContent).toContain('Your order is kept');
      expect(rows()[0]).toBe('t2');
    });
  });
});

// Edit mode (Task 147): right-click a tab › Tab order… opens the same dialog over the dashboard. It
// works on the DRAFT; Save is one "Reorder tabs" step in the editor's Undo, and nothing is sent.
describe('Tab order dialog in edit mode (Save changes the draft)', () => {
  const openDraft = () => render(TabOrderDialog, { dashboardId: 'd1', saveTo: 'draft', onClose });
  const draftOrder = () => draft().tabs.map((t) => t.id);

  beforeEach(() => {
    startSession('d1');
  });

  it("shows the draft's tabs, not the stored ones, and says Save is one change you can undo", () => {
    // The draft already has t2 first (an earlier edit); the stored dashboard does not.
    undoFree(['t2', 't1', 't3', 't4', 't5', 't6']);
    openDraft();
    expect(rows()).toEqual(['t2', 't1', 't3', 't4', 't5', 't6']);
    expect(screen.getByRole('dialog', { name: 'Tab order: Home' })).toBeTruthy();
    const lede = document.querySelector('.lede')!.textContent!;
    expect(lede).toContain('one change you can undo with Undo in the bottom toolbar');
    expect(lede).not.toContain('Nothing changes on the dashboard until you Save');
  });

  it('Save puts the order in the draft as ONE "Reorder tabs" step, sends nothing, and closes; Undo and Redo work', async () => {
    openDraft();
    const before = get(session)!.undo.length;
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Move t1 to the bottom'));
    await fireEvent.click(btn('Save'));
    expect(draftOrder()).toEqual(['t6', 't2', 't3', 't4', 't5', 't1']);
    expect(get(session)!.undo.length).toBe(before + 1);
    expect(get(session)!.lastLabel).toBe('Reorder tabs');
    expect(save).not.toHaveBeenCalled();
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(get(session)?.dashboardId).toBe('d1');
    expect(get(pageUnsaved)).toBe(false);
    undo();
    expect(draftOrder()).toEqual(SIX);
    redo();
    expect(draftOrder()).toEqual(['t6', 't2', 't3', 't4', 't5', 't1']);
  });

  it('the ×, Escape and Discard change nothing and add no undo step', async () => {
    openDraft();
    const before = get(session)!.undo.length;
    await fireEvent.click(btn('Move t1 down'));
    await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    await fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(2);
    await fireEvent.click(btn('Discard'));
    expect(btn('Save').disabled).toBe(true);
    expect(draftOrder()).toEqual(SIX);
    expect(get(session)!.undo.length).toBe(before);
    expect(get(pageUnsaved)).toBe(false);
  });

  it('an order moved back to where it started adds no undo step', async () => {
    openDraft();
    const before = get(session)!.undo.length;
    await fireEvent.click(btn('Move t1 down'));
    await fireEvent.click(btn('Move t1 up'));
    expect(btn('Save').disabled).toBe(true);
    expect(get(session)!.undo.length).toBe(before);
  });

  it('Save when the draft already has that order (changed under the dialog) closes and adds no step', async () => {
    openDraft();
    await fireEvent.click(btn('Move t1 down'));
    // The draft reaches the same order some other way while the dialog is open.
    undoFree(['t2', 't1', 't3', 't4', 't5', 't6']);
    const before = get(session)!.undo.length;
    expect(btn('Save').disabled).toBe(false);
    await fireEvent.click(btn('Save'));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(get(session)!.undo.length).toBe(before);
    expect(draftOrder()).toEqual(['t2', 't1', 't3', 't4', 't5', 't6']);
  });

  it("the draft's tabs changed while it was open: nothing is changed, the order is kept and merged, and it says so; a second Save is one step", async () => {
    openDraft();
    await fireEvent.click(btn('Move t6 to the top'));
    // A tab is added to the draft under the dialog.
    applyEdit('Add tab', (d) => ({ ...d, tabs: [...d.tabs, { id: 't7', name: 't7', stopsStatusChecks: false, items: [] }] }));
    const before = get(session)!.undo.length;
    await fireEvent.click(btn('Save'));
    expect(screen.getByRole('alert').textContent).toBe(
      'Not changed: the tabs on this dashboard changed while this was open. Your order is kept and applied to the latest version — new tabs added at the end: t7. Check it and Save again.'
    );
    expect(onClose).not.toHaveBeenCalled();
    expect(get(session)!.undo.length).toBe(before);
    expect(draftOrder()).toEqual([...SIX, 't7']);
    expect(rows()).toEqual(['t6', 't1', 't2', 't3', 't4', 't5', 't7']);
    await fireEvent.click(btn('Save'));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(get(session)!.undo.length).toBe(before + 1);
    expect(get(session)!.lastLabel).toBe('Reorder tabs');
    expect(draftOrder()).toEqual(['t6', 't1', 't2', 't3', 't4', 't5', 't7']);
  });

  it('is never refused as "being edited" (it IS the edit session)', async () => {
    openDraft();
    await fireEvent.click(btn('Move t1 down'));
    await fireEvent.click(btn('Save'));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(draftOrder()[0]).toBe('t2');
  });
});

/** Put the draft in `ids` order as if an earlier edit had (one apply). */
function undoFree(ids: string[]) {
  applyEdit('Reorder tabs', (d) => ({ ...d, tabs: ids.map((i) => d.tabs.find((t) => t.id === i)!) }));
}
