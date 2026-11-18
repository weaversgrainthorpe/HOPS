import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  saveDashboardV3: vi.fn()
}));
// The leave guard lives in the layout (editSession's guardNavigation); tests play navigations through it.
const nav = vi.hoisted(() => ({ goto: vi.fn(async (_h?: string) => {}), after: [] as (() => void)[] }));
vi.mock('$app/navigation', () => ({ goto: nav.goto, beforeNavigate: () => {}, afterNavigate: (fn: () => void) => nav.after.push(fn) }));
vi.mock('$lib/stores/confirmModal', async () => ({
  ...(await vi.importActual<object>('$lib/stores/confirmModal')),
  confirmChoice: vi.fn()
}));
vi.mock('$lib/stores/config', async () => ({
  ...(await vi.importActual<object>('$lib/stores/config')),
  loadConfig: vi.fn()
}));

import * as api from '$lib/utils/api';
import { get } from 'svelte/store';
import { loadConfig, config, configError, OLD_LAYOUT_FORM, SIGNED_OUT_VIEW, migrationFailure, migrationFailureKind } from '$lib/stores/config';
import { guardNavigation, guardUnload, pageUnsaved, dirty, session, apply, setPageSave } from '$lib/stores/editSession';
import { confirmChoice } from '$lib/stores/confirmModal';
import { toast } from '$lib/stores/toast';
import { setLayout, resetEditor, startSession } from '$lib/components/editor/editorTestKit';
import TabOrder from './TabOrder.svelte';
import type { LayoutDashboard } from '$lib/types/layout';

const save = api.saveDashboardV3 as unknown as ReturnType<typeof vi.fn>;
const load = loadConfig as unknown as ReturnType<typeof vi.fn>;
const ask = confirmChoice as unknown as ReturnType<typeof vi.fn>;

const tab = (id: string) => ({ id, name: id, root: { columns: 24, children: [] } });
const dash = (ids: string[], revision = 4): LayoutDashboard => ({ id: 'd1', name: 'Home', path: '/home', revision, tabs: ids.map(tab) });
const SIX = ['t1', 't2', 't3', 't4', 't5', 't6'];

const rows = () => [...document.querySelectorAll('[data-tab-row]')].map((r) => r.getAttribute('data-tab-row'));
const nums = () => [...document.querySelectorAll('[data-tab-row] .num')].map((n) => n.textContent);
const tickRow = (name: string) => fireEvent.click(screen.getByRole('checkbox', { name }));
const btn = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;

beforeEach(() => {
  resetEditor();
  save.mockReset();
  load.mockReset();
  ask.mockReset();
  nav.goto.mockClear();
  nav.after.length = 0;
  configError.set(null);
  setLayout([dash(SIX)]);
});

describe('Tab order page', () => {
  it('shows every tab numbered in the stored order', () => {
    render(TabOrder, { dashboardId: 'd1' });
    expect(screen.getByRole('heading', { name: /Tab order: Home/ }).textContent).toContain('(6 tabs)');
    expect(rows()).toEqual(SIX);
    expect(nums()).toEqual(['1', '2', '3', '4', '5', '6']);
    expect(screen.getByText('No changes')).toBeTruthy();
    expect(btn('Save').disabled).toBe(true);
  });

  it('↓ moves one place and marks unsaved', async () => {
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t1 down'));
    expect(rows()).toEqual(['t2', 't1', 't3', 't4', 't5', 't6']);
    expect(screen.getByText('Unsaved changes')).toBeTruthy();
    expect(btn('Save').disabled).toBe(false);
  });

  it('to the top and to the bottom buttons work, and the ends are disabled', async () => {
    render(TabOrder, { dashboardId: 'd1' });
    expect(btn('Move t1 up').disabled).toBe(true);
    expect(btn('Move t6 to the bottom').disabled).toBe(true);
    await fireEvent.click(btn('Move t5 to the top'));
    await fireEvent.click(btn('Move t1 to the bottom'));
    expect(rows()).toEqual(['t5', 't2', 't3', 't4', 't6', 't1']);
  });

  it('tick two and Move ticked to top moves them as a block', async () => {
    render(TabOrder, { dashboardId: 'd1' });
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
    render(TabOrder, { dashboardId: 'd1' });
    await tickRow('t1');
    await tickRow('t2');
    await fireEvent.input(screen.getByLabelText('Move ticked to position'), { target: { value: '4' } });
    await fireEvent.click(btn('Move'));
    expect(rows()).toEqual(['t3', 't4', 't5', 't1', 't2', 't6']);
  });

  it('Sort by name is one Undo step', async () => {
    setLayout([dash(['b', 'c', 'a'])]);
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Sort by name'));
    expect(rows()).toEqual(['a', 'b', 'c']);
    await fireEvent.click(btn('Undo'));
    expect(rows()).toEqual(['b', 'c', 'a']);
    expect(screen.getByText('No changes')).toBeTruthy();
    expect(btn('Undo').disabled).toBe(true);
  });

  it('Discard returns to the saved order', async () => {
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t1 to the bottom'));
    await fireEvent.click(btn('Move t2 to the bottom'));
    await fireEvent.click(btn('Discard'));
    expect(rows()).toEqual(SIX);
  });

  it('the find box narrows the list but numbers stay the real positions', async () => {
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 't5' } });
    expect(rows()).toEqual(['t5']);
    expect(nums()).toEqual(['5']);
  });

  it('dropping a row on another moves it there (a ticked row takes the ticked rows with it)', async () => {
    render(TabOrder, { dashboardId: 'd1' });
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
    save.mockResolvedValue({ revision: 5, layout: { layoutVersion: 3, dashboards: [dash(['t2', 't1', 't3', 't4', 't5', 't6'], 5)] } });
    const ok = vi.spyOn(toast, 'success');
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t1 down'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(ok).toHaveBeenCalledWith('Saved the tab order'));
    expect(save).toHaveBeenCalledTimes(1);
    const [id, d, rev] = save.mock.calls[0];
    expect(id).toBe('d1');
    expect(rev).toBe(4);
    expect(d.tabs.map((t: { id: string }) => t.id)).toEqual(['t2', 't1', 't3', 't4', 't5', 't6']);
    expect(screen.getByText('No changes')).toBeTruthy();
  });

  it('refuses while that dashboard is being edited, and sends nothing', async () => {
    startSession('d1');
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t1 down'));
    await fireEvent.click(btn('Save'));
    expect(screen.getByRole('alert').textContent).toBe(
      'Not saved: "Home" has unsaved changes in this browser. Open it, click Save or Discard in the bottom toolbar, then save the tab order.'
    );
    expect(save).not.toHaveBeenCalled();
    expect(rows()[0]).toBe('t2');
  });

  it("a 409 keeps the user's order, applies it to the latest version, and names what changed", async () => {
    save.mockRejectedValue(new api.ConflictError('d1', 9));
    load.mockImplementation(async () => {
      setLayout([dash(['t1', 't2', 't4', 't5', 't6', 't7'], 9)]);
    });
    render(TabOrder, { dashboardId: 'd1' });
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
    // Discard returns to the FRESH saved order.
    await fireEvent.click(btn('Discard'));
    expect(rows()).toEqual(['t1', 't2', 't4', 't5', 't6', 't7']);
  });

  it('a 409 whose latest version cannot be read says so and keeps the order', async () => {
    save.mockRejectedValue(new api.ConflictError('d1', 9));
    load.mockResolvedValue(undefined);
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('could not be read'));
    expect(rows()[0]).toBe('t6');
  });

  it('any other save failure is shown with its reason and keeps the order', async () => {
    save.mockRejectedValue(new Error('disk full'));
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('Not saved: disk full'));
    expect(rows()[0]).toBe('t6');
    expect(btn('Save').disabled).toBe(false);
  });

  it('a downward drag shows the line under the row it will land after, an upward one above', async () => {
    render(TabOrder, { dashboardId: 'd1' });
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
    render(TabOrder, { dashboardId: 'd1' });
    const row = (id: string) => document.querySelector(`[data-tab-row="${id}"]`)!;
    await fireEvent.dragStart(row('t2'));
    await fireEvent.dragOver(row('t5'));
    await fireEvent.drop(row('t5'));
    expect(rows()).toEqual(['t1', 't3', 't4', 't5', 't2', 't6']);
  });

  it('Move to position is off with an empty or fractional box, and says why', async () => {
    render(TabOrder, { dashboardId: 'd1' });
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
    render(TabOrder, { dashboardId: 'd1' });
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
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t6 to the top'));
    setLayout([dash(['t1', 't2', 't4', 't5', 't6', 't7'], 9)]);
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('changed somewhere else'));
    expect(save).not.toHaveBeenCalled();
    expect(rows()).toEqual(['t6', 't1', 't2', 't4', 't5', 't7']);
    const msg = screen.getByRole('alert').textContent!;
    expect(msg).toContain('new tabs added at the end: t7');
    expect(msg).toContain('tabs no longer there: t3');
    save.mockResolvedValue({ revision: 10, layout: { layoutVersion: 3, dashboards: [dash(['t6', 't1', 't2', 't4', 't5', 't7'], 10)] } });
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    const [, d, rev] = save.mock.calls[0];
    expect(rev).toBe(9);
    expect(d.tabs.map((t: { id: string }) => t.id)).toEqual(['t6', 't1', 't2', 't4', 't5', 't7']);
  });

  it('says so for an unknown id', () => {
    render(TabOrder, { dashboardId: 'nope' });
    expect(screen.getByText('This dashboard no longer exists. It may have been deleted.')).toBeTruthy();
    // The page's one way back: "‹ Dashboards" at the top (as every page off the sidebar).
    expect(screen.getByRole('link', { name: 'Dashboards' }).getAttribute('href')).toBe('/settings/dashboards');
  });

  it('has "‹ Dashboards" at the top on the normal page too', () => {
    setLayout([dash(['t1', 't2'])]);
    render(TabOrder, { dashboardId: 'd1' });
    const back = screen.getByRole('link', { name: 'Dashboards' });
    expect(back.getAttribute('href')).toBe('/settings/dashboards');
    expect(back.className).toBe('back-link');
    expect(back.textContent).toMatch(/‹\s*Dashboards/);
    // Above the title.
    const h2 = screen.getByRole('heading', { level: 2 });
    expect(back.compareDocumentPosition(h2) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('says so for a one-tab dashboard', () => {
    setLayout([dash(['t1'])]);
    render(TabOrder, { dashboardId: 'd1' });
    expect(screen.getByText('This dashboard has only one tab, so there is nothing to reorder.')).toBeTruthy();
  });

  it('a failed config load shows the error and a Retry, never Loading… forever', async () => {
    config.set(null);
    configError.set('Server error (500)');
    render(TabOrder, { dashboardId: 'd1' });
    expect(screen.queryByText('Loading…')).toBeNull();
    expect(screen.getByRole('alert').textContent).toContain("Couldn't load the dashboards: Server error (500).");
    await fireEvent.click(btn('Retry'));
    expect(load).toHaveBeenCalledTimes(1);
  });

  it('a save error ending in a full stop is not doubled', async () => {
    save.mockRejectedValue(new Error('The tab order is not valid.'));
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('Not saved: The tab order is not valid. Your order is kept.'));
  });

  it('the drag handle is no keyboard stop (the move buttons are the keyboard path)', () => {
    render(TabOrder, { dashboardId: 'd1' });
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
    render(TabOrder, { dashboardId: 'd1' });
    await fireEvent.click(btn('Move t6 to the top'));
    await fireEvent.click(btn('Save'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('changed somewhere else'));
    expect(screen.getByRole('alert').textContent).toBe(
      'Not saved: this dashboard was changed somewhere else. Its tabs are already in your order, so there is nothing to save — new tabs added at the end: t7.'
    );
    expect(btn('Save').disabled).toBe(true);
  });

  describe('leaving with unsaved changes', () => {
    const navTo = (path: string, extra: object = {}) => {
      const cancel = vi.fn();
      guardNavigation({ willUnload: false, to: { url: new URL(`http://hops.test${path}`) }, cancel, type: 'link', ...extra }, async (h) => { await nav.goto(h); });
      return cancel;
    };
    const dirtyEdit = () => {
      startSession('d1');
      apply('rename', (d) => ({ ...d, name: 'Renamed' }));
    };

    it('lets a navigation go with nothing unsaved', () => {
      render(TabOrder, { dashboardId: 'd1' });
      expect(navTo('/settings').mock.calls.length).toBe(0);
      expect(ask).not.toHaveBeenCalled();
    });

    it('an unsaved order is flagged to the shared leave guard, and cleared when it is saved or the page closes', async () => {
      const { unmount } = render(TabOrder, { dashboardId: 'd1' });
      expect(get(pageUnsaved)).toBe(false);
      await fireEvent.click(btn('Move t1 down'));
      await waitFor(() => expect(get(pageUnsaved)).toBe(true));
      await fireEvent.click(btn('Discard'));
      await waitFor(() => expect(get(pageUnsaved)).toBe(false));
      await fireEvent.click(btn('Move t1 down'));
      unmount();
      expect(get(pageUnsaved)).toBe(false);
    });

    it('asks first; Stay keeps the page and the order', async () => {
      ask.mockResolvedValue('cancel');
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      expect(navTo('/settings').mock.calls.length).toBe(1);
      await waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
      // This page has a Save of its own, so the prompt offers Save / Discard / Stay.
      expect(ask.mock.calls[0][0]).toMatchObject({ title: 'Unsaved changes', confirmText: 'Save', alternateText: 'Discard', cancelText: 'Stay' });
      expect(ask.mock.calls[0][0].message).toContain('unsaved changes');
      await Promise.resolve();
      expect(nav.goto).not.toHaveBeenCalled();
      expect(rows()[0]).toBe('t2');
      expect(get(pageUnsaved)).toBe(true);
    });

    it('Discard goes on to where the user was going, without asking again', async () => {
      ask.mockResolvedValue('alternate');
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      navTo('/settings/global?x=1');
      await waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings/global?x=1'));
      expect(navTo('/settings').mock.calls.length).toBe(0);
    });

    it('with this page AND an edit session unsaved, one dialog asks once; Stay keeps both', async () => {
      ask.mockResolvedValue('cancel');
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      dirtyEdit();
      expect(get(dirty)).toBe(true);
      navTo('/settings');
      await waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
      await Promise.resolve();
      expect(ask).toHaveBeenCalledTimes(1);
      expect(get(dirty)).toBe(true);
      expect(get(pageUnsaved)).toBe(true);
      expect(rows()[0]).toBe('t2');
    });

    it('with both unsaved, Discard discards both and goes on', async () => {
      ask.mockResolvedValue('alternate');
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      dirtyEdit();
      navTo('/settings');
      await waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
      expect(ask).toHaveBeenCalledTimes(1);
      expect(get(dirty)).toBe(false);
      expect(get(pageUnsaved)).toBe(false);
    });

    it('Discard with only this page unsaved keeps a clean edit session open', async () => {
      ask.mockResolvedValue('alternate');
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      startSession('d1');
      navTo('/settings');
      await waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
      expect(get(session)?.dashboardId).toBe('d1');
    });

    it('a navigation that leaves the page open puts the guard back on the order still unsaved', async () => {
      ask.mockResolvedValue('alternate');
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      navTo('/settings/dashboards/tab-order/d1?x=1');
      await waitFor(() => expect(nav.goto).toHaveBeenCalledTimes(1));
      await waitFor(() => expect(get(pageUnsaved)).toBe(false));
      nav.after.forEach((fn) => fn());
      expect(get(pageUnsaved)).toBe(true);
      ask.mockClear();
      ask.mockResolvedValue('cancel');
      expect(navTo('/settings').mock.calls.length).toBe(1);
      await waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
      expect(rows()[0]).toBe('t2');
    });

    it("Save in the leave prompt is this page's Save, then goes on", async () => {
      ask.mockResolvedValue('confirm');
      save.mockResolvedValue({ revision: 5 });
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      navTo('/settings');
      await waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
      expect(save).toHaveBeenCalledTimes(1);
      expect(save.mock.calls[0][0]).toBe('d1');
      expect(get(pageUnsaved)).toBe(false);
    });

    it('a Save in the leave prompt that fails stays here, with the order kept and the reason shown', async () => {
      ask.mockResolvedValue('confirm');
      save.mockRejectedValue(new Error('Network down'));
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      navTo('/settings');
      await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('Not saved: Network down'));
      expect(nav.goto).not.toHaveBeenCalled();
      expect(rows()[0]).toBe('t2');
      expect(get(pageUnsaved)).toBe(true);
    });

    it("closing this page after the next page registered its Save leaves that page's Save in place", async () => {
      const { unmount } = render(TabOrder, { dashboardId: 'd1' });
      const next = vi.fn(async () => true);
      const disposeNext = setPageSave(next); // the incoming page, created before this one is destroyed
      unmount();
      pageUnsaved.set(true); // the incoming page has unsaved changes
      ask.mockResolvedValue('confirm');
      navTo('/settings');
      await waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
      expect(ask.mock.calls[0][0]).toMatchObject({ confirmText: 'Save', alternateText: 'Discard' });
      expect(next).toHaveBeenCalledTimes(1);
      disposeNext();
    });

    it('a navigation that leaves a clean page open sets nothing', async () => {
      render(TabOrder, { dashboardId: 'd1' });
      nav.after.forEach((fn) => fn());
      expect(get(pageUnsaved)).toBe(false);
    });

    it("going back to the edit session's own dashboard still asks while the order is unsaved", async () => {
      ask.mockResolvedValue(false);
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      dirtyEdit();
      const cancel = vi.fn();
      guardNavigation({ willUnload: false, to: { url: new URL('http://hops.test/home') }, cancel }, async (h) => { await nav.goto(h); }, 'd1');
      expect(cancel).toHaveBeenCalled();
      await waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
    });

    it('a page unload is held back while the order is unsaved', async () => {
      render(TabOrder, { dashboardId: 'd1' });
      const e = new Event('beforeunload', { cancelable: true });
      guardUnload(e as BeforeUnloadEvent);
      expect(e.defaultPrevented).toBe(false);
      await fireEvent.click(btn('Move t1 down'));
      const e2 = new Event('beforeunload', { cancelable: true });
      guardUnload(e2 as BeforeUnloadEvent);
      expect(e2.defaultPrevented).toBe(true);
    });
  });

  describe('announcing a move', () => {
    const said = () => document.querySelector('[aria-live="polite"][data-testid="tab-order-announce"]')!.textContent;

    it('says where a tab went after a button move, a drop and a ticked block', async () => {
      render(TabOrder, { dashboardId: 'd1' });
      expect(said()).toBe('');
      await fireEvent.click(btn('Move t2 down'));
      expect(said()).toBe('t2 moved to position 3 of 6.');
      const row = (id: string) => document.querySelector(`[data-tab-row="${id}"]`)!;
      await fireEvent.dragStart(row('t6'));
      await fireEvent.dragOver(row('t1'));
      await fireEvent.drop(row('t1'));
      expect(said()).toBe('t6 moved to position 1 of 6.');
      await tickRow('t3');
      await tickRow('t4');
      await fireEvent.click(btn('Move ticked to bottom'));
      expect(said()).toBe('2 tabs moved to position 5 of 6.');
    });

    it('the same words twice still change the text, or a screen reader stays silent', async () => {
      render(TabOrder, { dashboardId: 'd1' });
      await tickRow('t3');
      await fireEvent.click(btn('Move ticked to top'));
      const first = said();
      expect(first).toBe('t3 moved to position 1 of 6.');
      await fireEvent.click(btn('Move ticked to top'));
      const second = said();
      expect(second).not.toBe(first);
      expect(second!.trim()).toBe(first);
      await fireEvent.click(btn('Move ticked to top'));
      expect(said()).not.toBe(second);
      expect(said()!.trim()).toBe(first);
    });

    it('says when a change is undone, each time', async () => {
      render(TabOrder, { dashboardId: 'd1' });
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
      render(TabOrder, { dashboardId: 'd1' });
      expect(said()).toBe('');
      await fireEvent.click(btn('Sort by name'));
      expect(said()).toBe('Tabs sorted by name.');
    });

    it('says when changes are discarded', async () => {
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      await fireEvent.click(btn('Discard'));
      expect(said()).toBe('Changes discarded. The saved order is back.');
    });
  });

  describe('saving checks', () => {
    it('an old layout form is shown and nothing is sent', async () => {
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      config.update((c) => ({ ...c!, layoutVersion: 1 }));
      await fireEvent.click(btn('Save'));
      expect(screen.getByRole('alert').textContent).toBe(OLD_LAYOUT_FORM);
      expect(save).not.toHaveBeenCalled();
      expect(rows()[0]).toBe('t2');
    });

    it('the signed-out view is never saved: refused, said, the order kept', async () => {
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      config.update((c) => ({ ...c!, signedOutView: true }));
      await fireEvent.click(btn('Save'));
      expect(screen.getByRole('alert').textContent).toBe(SIGNED_OUT_VIEW);
      expect(save).not.toHaveBeenCalled();
      expect(rows()[0]).toBe('t2');
    });

    it('a failed migration shows the migration-failed page state and keeps the order', async () => {
      save.mockRejectedValue(new api.MigrationFailedError('bad config', 'corrupt'));
      render(TabOrder, { dashboardId: 'd1' });
      await fireEvent.click(btn('Move t1 down'));
      await fireEvent.click(btn('Save'));
      await waitFor(() => expect(get(migrationFailure)).toBe('bad config'));
      expect(get(migrationFailureKind)).toBe('corrupt');
      expect(screen.getByRole('alert').textContent).toContain('Your order is kept');
      expect(rows()[0]).toBe('t2');
    });
  });
});
