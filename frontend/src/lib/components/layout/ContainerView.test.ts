// ContainerView's tile cells in edit mode: the cell's capture-phase click selects only that tile, and must
// let a tick box's click through so ticking keeps the rest of the selection (multi-select Task 1).
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import { config } from '#lib/stores/config.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { begin, session, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { selectedNodes, clearSelection, toggleNode, ticking } from '#lib/stores/nodeSelection.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}
const tile = (id: string, x: number): any => ({
  kind: 'link', id, name: id, link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:home', size: 'medium',
  placement: { x, y: 0 }
});

async function renderEditing(children: any[]) {
  const dash: TreeDashboard = { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: children }] };
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
  begin('d1');
  editMode.set(true);
  const d = get(session)!.draft;
  const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
  await tick();
  return r;
}
const cell = (c: ParentNode, id: string) => c.querySelector(`.cell[data-node-id="${id}"]`) as HTMLElement;

beforeEach(() => {
  localStorage.clear();
  editMode.set(false);
  resetEditSessionForTests();
  clearSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => { vi.unstubAllGlobals(); config.set(null); editMode.set(false); });

describe('ContainerView: a tile\'s tick box in edit mode', () => {
  it('ticking a tile keeps the others ticked (the cell\'s click handler lets it through)', async () => {
    const { container } = await renderEditing([tile('a', 0), tile('b', 8), tile('c', 16)]);
    toggleNode('a', true);
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Select b' }));
    expect([...get(selectedNodes)]).toEqual(['a', 'b']);
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Select c' }));
    expect([...get(selectedNodes)]).toEqual(['a', 'b', 'c']);
    // and unticking one keeps the rest
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Select a' }));
    expect([...get(selectedNodes)]).toEqual(['b', 'c']);
    await tick();
    expect(cell(container, 'b').classList.contains('selected')).toBe(true);
    expect(cell(container, 'a').classList.contains('selected')).toBe(false);
    expect(screen.getByRole('checkbox', { name: 'Select b' }).getAttribute('aria-checked')).toBe('true');
  });

  it('a plain click on the tile itself still selects only it, without multi-select', async () => {
    const { container } = await renderEditing([tile('a', 0), tile('b', 8)]);
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Select a' }));
    expect(get(ticking)).toBe(true);
    await fireEvent.click(cell(container, 'b').querySelector('.entry') ?? cell(container, 'b'));
    expect([...get(selectedNodes)]).toEqual(['b']);
    expect(get(ticking)).toBe(false);
  });
});
