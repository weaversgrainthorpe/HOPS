import { describe, it, expect, beforeEach, vi } from 'vitest';

// Opening Status checks ▾ asks for the global setting: never a real request from a test.
vi.mock('$lib/utils/api', async () => {
  const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
  return {
    ...actual,
    undoTransfer: vi.fn(() => new Promise(() => {})), // an Undo of a move that stays in flight
    getDashboardSettings: vi.fn(async () => ({ overrides: { statusChecksEnabled: null }, revision: 1 })),
    listSettings: vi.fn(async () => ({ settings: [{ key: 'status.checks_enabled', value: 'true' }] }))
  };
});
import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';
import SelectionBar from './SelectionBar.svelte';
import { clearSelection, selectedNodes, tickNode, toggleNode } from '$lib/stores/nodeSelection';
import { resetEditSessionForTests, apply, holdBusy, undo, recordCrossMove, undoCrossMove, sessionBusy } from '$lib/stores/editSession';
import { toast } from '$lib/stores/toast';
import * as kit from './editorTestKit';
import { confirmModalState } from '$lib/stores/confirmModal';
import { nodeClipboard } from '$lib/stores/nodeClipboard';
import { insertNode } from '$lib/editor/treeOps';
import { setLayout, resetEditor, startSession, answerConfirm, draft, nodeIn, tile, p } from './editorTestKit';
import { contrastRatio } from '$lib/utils/colorContrast';
import { editorDialog } from '$lib/editor/editorUi';
import { PASTE_ON_CUT } from '$lib/editor/selectionActions';
import { TEXT_PRIMARY, THEME_PRESET_IDS, themeTokens } from '$lib/stores/theme';

const bar = () => screen.queryByRole('toolbar', { name: 'Ticked items' });

beforeEach(() => {
  resetEditor();
  setLayout();
  startSession();
});

describe('SelectionBar', () => {
  it('hidden for a plain-click single selection', async () => {
    render(SelectionBar);
    toggleNode('a', false);
    await tick();
    expect(bar()).toBeNull();
  });

  it('shows count after a tick', async () => {
    render(SelectionBar);
    tickNode('a');
    await tick();
    expect(bar()).not.toBeNull();
    expect(bar()!.querySelector('[data-ticked-count]')!.textContent!.replace(/\s+/g, ' ')).toBe('1 ticked: 1 tile');
    expect(bar()!.querySelector('[data-ticked-count]')).toHaveAttribute('title', '1 ticked: 1 tile');
    expect(bar()!.querySelector('.tally-total')!.textContent).toBe('1 ticked:');
    tickNode('b');
    await tick();
    expect(bar()!.querySelector('[data-ticked-count]')!.textContent!.replace(/\s+/g, ' ')).toBe('2 ticked: 2 tiles');
    // A ticked folder says what it holds; an item inside it can't be ticked on its own (it goes with it).
    tickNode('f1');
    const info = vi.spyOn(toast, 'info');
    tickNode('x');
    await tick();
    expect(info).toHaveBeenCalledWith('"X" is already included with "F1": untick "F1" to tick it on its own.');
    expect(bar()!.querySelector('[data-ticked-count]')!.textContent!.replace(/\s+/g, ' ')).toBe('3 ticked: 2 tiles and F1 (and the 1 tile in it)');
  });

  it('Untick all empties the selection and hides the row', async () => {
    render(SelectionBar);
    tickNode('a');
    tickNode('b');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /Untick all/ }));
    expect(get(selectedNodes).size).toBe(0);
    expect(bar()).toBeNull();
  });

  it('Delete opens one confirm', async () => {
    render(SelectionBar);
    let opens = 0;
    let wasOpen = false;
    const unsub = confirmModalState.subscribe((s) => {
      if (s.isOpen && !wasOpen) opens++;
      wasOpen = s.isOpen;
    });
    tickNode('a');
    tickNode('b');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /Delete/ }));
    expect(opens).toBe(1);
    expect(get(confirmModalState).options?.title).toBe('Delete these 2 tiles?');
    await answerConfirm(true);
    unsub();
    expect(opens).toBe(1);
    expect(nodeIn(draft(), 'a')).toBeUndefined();
    expect(nodeIn(draft(), 'b')).toBeUndefined();
    await tick();
    expect(bar()).toBeNull();
  });

  it('arrow keys move focus within toolbar', async () => {
    render(SelectionBar);
    tickNode('a');
    await tick();
    const all = screen.getAllByRole('button');
    expect(all.map((b) => b.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      'Cut', 'Copy', 'Paste', 'Move or copy to…', 'Make a folder', 'Size ▾', 'Status checks ▾', 'Delete', 'Untick all (Esc)'
    ]);
    const [first, second] = all;
    const clear = all.at(-1)!;
    // Roving: one Tab stop.
    expect(first).toHaveAttribute('tabindex', '0');
    for (const b of all.slice(1)) expect(b).toHaveAttribute('tabindex', '-1');
    first.focus();
    const right = new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, cancelable: true });
    first.dispatchEvent(right);
    await tick();
    expect(document.activeElement).toBe(second);
    expect(right.defaultPrevented).toBe(true); // the editor's arrow shortcuts don't also act
    expect(second).toHaveAttribute('tabindex', '0');
    expect(first).toHaveAttribute('tabindex', '-1');
    // Every button in turn, Paste too while it is off (its reason can be read there).
    for (let i = 1; i < all.length - 1; i++) {
      await fireEvent.keyDown(all[i], { key: 'ArrowRight' });
      expect(document.activeElement).toBe(all[i + 1]);
    }
    await fireEvent.keyDown(clear, { key: 'ArrowRight' });
    expect(document.activeElement).toBe(first); // wraps
    await fireEvent.keyDown(first, { key: 'ArrowLeft' });
    expect(document.activeElement).toBe(clear);
    await fireEvent.keyDown(clear, { key: 'Home' });
    expect(document.activeElement).toBe(first);
    await fireEvent.keyDown(first, { key: 'End' });
    expect(document.activeElement).toBe(clear);
  });

  it('Make a folder puts the ticked items in a new folder and the bar closes', async () => {
    render(SelectionBar);
    tickNode('b');
    tickNode('a');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /Make a folder/ }));
    await tick();
    expect(bar()).toBeNull();
    const made = draft().tabs[0].root.children.find((n) => n.kind === 'folder' && n.name === 'New folder');
    expect(made && made.kind === 'folder' && made.content.children.map((n) => n.id)).toEqual(['a', 'b']);
  });

  it('Copy puts the ticked items on the clipboard in reading order; the selection stays', async () => {
    render(SelectionBar);
    tickNode('b');
    tickNode('a');
    await tick();
    const before = draft();
    await fireEvent.click(screen.getByRole('button', { name: /^Copy/ }));
    expect(get(nodeClipboard)!.mode).toBe('copy');
    expect(get(nodeClipboard)!.nodes.map((n) => n.id)).toEqual(['a', 'b']);
    expect(draft()).toBe(before); // nothing changed: no undo step
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'b']);
    expect(bar()).not.toBeNull();
  });

  it('T2: Cut puts the ticked items on the clipboard to move them; the ticks clear and the bar says where to paste, with Cancel', async () => {
    render(SelectionBar);
    tickNode('b');
    tickNode('a');
    await tick();
    const cut = screen.getByRole('button', { name: 'Cut' });
    expect(cut).toHaveAttribute('aria-keyshortcuts', 'Control+X');
    await fireEvent.click(cut);
    await tick();
    expect(get(nodeClipboard)).toMatchObject({ mode: 'cut', sourceDashboardId: 'd1' });
    expect(get(nodeClipboard)!.nodes.map((n) => n.id)).toEqual(['a', 'b']);
    expect(get(selectedNodes).size).toBe(0);
    expect(bar()).not.toBeNull();
    expect(within(bar()!).getByText('Cut 2 tiles — right-click (or press and hold) where they should go and choose Paste, or press Ctrl+V on the tab')).toBeInTheDocument();
    // Only the guidance and Cancel: no action that would act on nothing.
    expect(within(bar()!).queryByRole('button', { name: 'Paste' })).toBeNull();
    const cancel = within(bar()!).getByRole('button', { name: /^Cancel/ });
    expect(cancel).toHaveAttribute('aria-keyshortcuts', 'Escape');
    const info = vi.spyOn(toast, 'info');
    await fireEvent.click(cancel);
    await tick();
    expect(get(nodeClipboard)).toBeNull();
    expect(info).toHaveBeenCalledWith('Cut cancelled: the 2 tiles stay where they were');
    expect(bar()).toBeNull();
    info.mockRestore();
  });

  it('T2: Escape in the guidance bar cancels the cut', async () => {
    render(SelectionBar);
    tickNode('a');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Cut' }));
    await tick();
    expect(within(bar()!).getByText(/^Cut 1 tile — right-click \(or press and hold\) where it should go/)).toBeInTheDocument();
    await fireEvent.keyDown(within(bar()!).getByRole('button', { name: /^Cancel/ }), { key: 'Escape' });
    await tick();
    expect(get(nodeClipboard)).toBeNull();
    expect(bar()).toBeNull();
  });

  it('Paste is off with its reason while the clipboard is empty, and says it when chosen', async () => {
    render(SelectionBar);
    tickNode('a');
    await tick();
    const paste = screen.getByRole('button', { name: 'Paste' });
    expect(paste).toHaveAttribute('aria-disabled', 'true');
    expect(paste).toHaveAttribute('title', 'Nothing to paste: copy or cut a tile or folder first.');
    const info = vi.spyOn(toast, 'info');
    const before = draft();
    await fireEvent.click(paste);
    expect(info).toHaveBeenCalledWith('Nothing to paste: copy or cut a tile or folder first.');
    expect(draft()).toBe(before);
    info.mockRestore();
  });

  it('a cut item ticked again: Paste is off with the reason (the same rule as the menu), then on for another item', async () => {
    render(SelectionBar);
    tickNode('a');
    tickNode('b');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Cut' }));
    await tick();
    tickNode('a');
    await tick();
    const paste = screen.getByRole('button', { name: 'Paste' });
    expect(paste).toHaveAttribute('aria-disabled', 'true');
    expect(paste).toHaveAttribute('title', PASTE_ON_CUT);
    const info = vi.spyOn(toast, 'info');
    const before = draft();
    await fireEvent.click(paste);
    expect(info).toHaveBeenCalledWith(PASTE_ON_CUT);
    expect(draft()).toBe(before);
    info.mockRestore();
    // Tick something else instead: Paste is on, beside it.
    clearSelection();
    tickNode('fa');
    await tick();
    expect(screen.getByRole('button', { name: 'Paste' })).not.toHaveAttribute('aria-disabled');
    expect(screen.getByRole('button', { name: 'Paste' })).toHaveAttribute('title', 'Paste beside "FA"');
  });

  it('Paste puts the clipboard beside the first selected item (into it when it is a folder), one undo step', async () => {
    render(SelectionBar);
    tickNode('a');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    await tick();
    const paste = screen.getByRole('button', { name: 'Paste' });
    expect(paste).not.toHaveAttribute('aria-disabled');
    expect(paste).toHaveAttribute('title', 'Paste beside "A"');
    const before = draft();
    // "A" is taken on this tab, so the pasted copy is "A (Copy)" (Task 31).
    const count = (d: typeof before) => d.tabs[0].root.children.filter((n) => n.name === 'A' || n.name === 'A (Copy)').length;
    await fireEvent.click(paste);
    await tick();
    expect(count(draft())).toBe(count(before) + 1);
    // As near A as there is room: A is boxed in by B and F1, so on A's row just past B.
    const copy = draft().tabs[0].root.children.find((n) => n.name === 'A (Copy)' && n.id !== 'a')!.placement!;
    expect(copy).toMatchObject({ x: 8, y: 0 });
    undo();
    expect(count(draft())).toBe(count(before));
    // Only a folder ticked: into it.
    const f1Before = (nodeIn(draft(), 'f1') as { content: { children: unknown[] } }).content.children.length;
    clearSelection(); // the paste selected what it made
    tickNode('f1');
    await tick();
    expect(screen.getByRole('button', { name: 'Paste' })).toHaveAttribute('title', 'Paste into "F1"');
    await fireEvent.click(screen.getByRole('button', { name: 'Paste' }));
    await tick();
    expect((nodeIn(draft(), 'f1') as { content: { children: unknown[] } }).content.children.length).toBe(f1Before + 1);
  });

  it('while an Undo of a move is under way, the bar actions are refused with that reason', async () => {
    render(SelectionBar);
    tickNode('a');
    tickNode('b');
    await tick();
    recordCrossMove({
      label: 'the tile', where: 'Other \u203a OT', nodeIds: ['z'],
      source: { id: 'd1', revisionAfter: 5, before: kit.home() },
      target: { id: 'o', revisionAfter: 2, before: kit.other() }
    });
    void undoCrossMove();
    expect(get(sessionBusy)).toBe('Undoing the move\u2026');
    const info = vi.spyOn(toast, 'info');
    const before = draft();
    await fireEvent.click(screen.getByRole('button', { name: /Make a folder/ }));
    expect(draft()).toBe(before);
    expect(info).toHaveBeenCalledWith('Undoing the move\u2026 Wait for it to finish, then try again.');
    info.mockRestore();
  });

  it('while a move to another dashboard is on its way, Delete is refused at once (no confirm first), the menus stay shut; Copy and Untick all still work', async () => {
    render(SelectionBar);
    tickNode('a');
    tickNode('b');
    await tick();
    const release = holdBusy('Moving to \u2018Lab \u203a Main\u2019\u2026')!;
    try {
      const info = vi.spyOn(toast, 'info');
      const said = 'Moving to \u2018Lab \u203a Main\u2019\u2026 Wait for it to finish, then try again.';
      await fireEvent.click(screen.getByRole('button', { name: /Delete/ }));
      await tick();
      expect(get(confirmModalState).isOpen).toBe(false);
      expect(info).toHaveBeenCalledWith(said);
      info.mockClear();
      await fireEvent.click(screen.getByRole('button', { name: /^Size/ }));
      expect(screen.queryByRole('menu')).toBeNull();
      expect(info).toHaveBeenCalledWith(said);
      await fireEvent.click(screen.getByRole('button', { name: /^Copy/ }));
      await tick();
      expect(get(nodeClipboard)?.nodes.map((n) => n.id)).toEqual(['a', 'b']);
      await fireEvent.click(screen.getByRole('button', { name: /Untick all/ }));
      expect(get(selectedNodes).size).toBe(0);
    } finally {
      release();
    }
  });

  it('count drops when undo removes a ticked item', async () => {
    render(SelectionBar);
    expect(apply('Add', (d) => insertNode(d, tile('n'), { tabId: 't1' }, p(20, 0)))).toBe(true);
    tickNode('a');
    tickNode('b');
    tickNode('n');
    await tick();
    expect(bar()!.querySelector('[data-ticked-count]')!.textContent!.replace(/\s+/g, ' ')).toBe('3 ticked: 3 tiles');
    undo();
    await tick();
    expect(bar()!.querySelector('[data-ticked-count]')!.textContent!.replace(/\s+/g, ' ')).toBe('2 ticked: 2 tiles');
  });
});

describe('SelectionBar — announcing, focus and keys', () => {
  const status = () => screen.getByRole('status');
  const wait = () => new Promise((r) => setTimeout(r, 0));

  it('one live region, there before the bar opens: says the opening count, changes, and the clearing', async () => {
    render(SelectionBar);
    expect(status()).toHaveAttribute('aria-live', 'polite');
    expect(status().textContent).toBe('');
    tickNode('a');
    await tick();
    expect(status().textContent).toBe('1 ticked: 1 tile');
    tickNode('b');
    await tick();
    expect(status().textContent).toBe('2 ticked: 2 tiles');
    await fireEvent.click(screen.getByRole('button', { name: /Untick all/ }));
    await tick();
    expect(status().textContent).toBe('All unticked');
  });

  /** A stand-in edit canvas holding items a and b, each with its own tick box. */
  function canvas(): HTMLElement {
    const panel = document.createElement('div');
    panel.className = 'canvas-panel editing';
    panel.innerHTML = ['a', 'b'].map((id) => `<div data-node-id="${id}"><button data-tick-box>t</button></div>`).join('');
    document.body.appendChild(panel);
    return panel;
  }

  it('Untick all sends focus to the first ticked item (in reading order), never the page body', async () => {
    const panel = canvas();
    render(SelectionBar);
    tickNode('b');
    tickNode('a');
    await tick();
    const clear = screen.getByRole('button', { name: /Untick all/ });
    clear.focus();
    await fireEvent.click(clear);
    await wait();
    expect(bar()).toBeNull();
    expect(document.activeElement).toBe(panel.querySelector('[data-node-id="a"] [data-tick-box]'));
    panel.remove();
  });

  it('Esc in the bar clears it and sends focus to an item', async () => {
    const panel = canvas();
    render(SelectionBar);
    tickNode('a');
    tickNode('b');
    await tick();
    const del = screen.getByRole('button', { name: /Delete/ });
    del.focus();
    const esc = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
    del.dispatchEvent(esc);
    await wait();
    expect(esc.defaultPrevented).toBe(true);
    expect(get(selectedNodes).size).toBe(0);
    expect(document.activeElement).toBe(panel.querySelector('[data-node-id="a"] [data-tick-box]'));
    panel.remove();
  });

  it('roving works for any number of buttons, and starts on the first each time the bar opens', async () => {
    render(SelectionBar);
    tickNode('a');
    await tick();
    const row = bar()!;
    // A later action's button, added to the bar.
    const extra = document.createElement('button');
    extra.textContent = 'Extra';
    const scroller = row.querySelector<HTMLElement>('.row')!;
    scroller.insertBefore(extra, scroller.querySelector('.spacer'));
    await wait(); // MutationObserver
    const buttons = () => Array.from(row.querySelectorAll<HTMLButtonElement>('button'));
    const n = buttons().length; // the actions, Extra, Untick all
    const stops = (at: number) => Array.from({ length: n }, (_, i) => (i === at ? 0 : -1));
    expect(buttons().map((b) => b.tabIndex)).toEqual(stops(0));
    buttons()[0].focus();
    await fireEvent.keyDown(buttons()[0], { key: 'ArrowRight' });
    expect(document.activeElement).toBe(buttons()[1]);
    for (let i = 1; i < n - 2; i++) await fireEvent.keyDown(buttons()[i], { key: 'ArrowRight' });
    expect(document.activeElement).toBe(extra);
    expect(buttons().map((b) => b.tabIndex)).toEqual(stops(n - 2));
    await fireEvent.keyDown(extra, { key: 'End' });
    expect(buttons().map((b) => b.tabIndex)).toEqual(stops(n - 1));
    // Close and reopen: the Tab stop is the first button again.
    await fireEvent.click(buttons()[n - 1]); // Untick all
    tickNode('a');
    await tick();
    expect(Array.from(bar()!.querySelectorAll<HTMLButtonElement>('button')).map((b) => b.tabIndex)).toEqual(stops(0).slice(0, n - 1));
  });

  it('Task 130: keyboard focus is kept clear of the editing bar at the bottom (the edit canvas items\' scroll margin adds its reach, which grows with the ticked row); no page class or scroll-padding', async () => {
    render(SelectionBar);
    const root = document.documentElement;
    tickNode('a');
    await tick();
    expect(root.classList.contains('hops-selection-padding')).toBe(false);
    expect(root.style.getPropertyValue('scroll-padding-top')).toBe('');
    expect(root.style.getPropertyValue('scroll-padding-bottom')).toBe('');
    const dash = readFileSync(join(resolve(process.cwd(), 'src/lib/components'), 'Dashboard.svelte'), 'utf8');
    expect(dash).not.toContain('hops-selection-padding');
    expect(dash).not.toContain('--selection-bar-reach');
    const at = dash.indexOf(':global(.canvas-panel.editing *)');
    expect(at).toBeGreaterThan(0);
    expect(dash.slice(at, at + 200)).toMatch(/scroll-margin-bottom: calc\(var\(--edit-toolbar-reach, 0px\)/);
  });
});

describe('SelectionBar — the CSS contract with the canvas', () => {
  const src = (f: string) => readFileSync(join(resolve(process.cwd(), 'src/lib/components'), f), 'utf8');
  const bar = src('editor/SelectionBar.svelte');
  const dash = src('Dashboard.svelte');
  const rem = (name: string) => {
    const m = bar.match(new RegExp(`${name}:\\s*([\\d.]+)rem`));
    expect(m, `${name} set in rem`).toBeTruthy();
    return parseFloat(m![1]);
  };
  const rule = (css: string, sel: string) => {
    const i = css.indexOf(`\n  ${sel} {`);
    expect(i, `${sel} rule`).toBeGreaterThan(-1);
    return css.slice(i, css.indexOf('}', i));
  };

  it('Task 130: one row in the editing bar (no strip over the canvas): the count sits outside the part that scrolls, so it is never cut off', () => {
    expect(bar).not.toMatch(/selection-anchor|position: sticky|--selection-bar-top|--selection-bar-reach/);
    expect(rule(bar, '.selection-bar')).toMatch(/height: var\(--selection-bar-height\)/);
    expect(rule(bar, '.selection-bar')).toMatch(/overflow: hidden/);
    // The count is a child of the row's toolbar, before the strip that scrolls (not inside it).
    const markup = bar.slice(bar.indexOf('{#if shown}'), bar.indexOf('{#if openMenu}'));
    const count = markup.indexOf('data-ticked-count');
    const strip = markup.indexOf('class="strip"');
    const row = markup.indexOf('class="row"');
    expect(count).toBeGreaterThan(-1);
    expect(count).toBeLessThan(strip);
    expect(strip).toBeLessThan(row);
    expect(rule(bar, '.count')).toMatch(/flex: none/);
    expect(rule(bar, '.count')).toMatch(/white-space: nowrap/);
    // Buttons: 2px row padding + their height fit, with room for the thin scrollbar.
    const height = rem('--selection-bar-height');
    expect(rule(bar, '.sb')).toMatch(/height: 1\.25rem/);
    expect(2 + 1.25 * 16 + 4).toBeLessThanOrEqual(height * 16);
    // EditToolbar draws it, first, inside the one floating bar; the dashboard no longer does.
    const toolbar = src('editor/EditToolbar.svelte');
    const open = toolbar.indexOf('<div class="edit-toolbar" role="toolbar" aria-label="Editing"');
    expect(open).toBeGreaterThan(-1);
    expect(toolbar.indexOf('<SelectionBar')).toBeGreaterThan(open);
    expect(toolbar.indexOf('<SelectionBar')).toBeLessThan(toolbar.indexOf('<div class="controls">'));
    expect(dash).not.toContain('<SelectionBar');
  });

  it('Task 130: the total always shows; what follows it may be cut with … (at most half the row), said in full on hover', () => {
    expect(rule(bar, '.count.tally')).toMatch(/flex: none;/);
    expect(rule(bar, '.count.tally')).toMatch(/max-width: 50%;/);
    expect(rule(bar, '.tally-total')).toMatch(/flex: none;/);
    expect(rule(bar, '.tally-what')).toMatch(/min-width: 0;/);
    expect(rule(bar, '.tally-what')).toMatch(/text-overflow: ellipsis;/);
    expect(bar).toMatch(/data-ticked-count title=\{countText\}/);
  });

  it('on touch screens its buttons are 24px, still inside the same row', () => {
    const i = bar.indexOf('@media (pointer: coarse)');
    expect(i).toBeGreaterThan(-1);
    const block = bar.slice(i, bar.indexOf('\n  }\n', i));
    expect(block).toMatch(/\.sb,\s*\.count \{\s*height: 1\.5rem;/);
    expect(block).toMatch(/\.row::-webkit-scrollbar \{\s*height: 2px;/);
    // 2px row padding + 24px buttons + the 2px scrollbar fit the unchanged row height.
    const height = rem('--selection-bar-height');
    expect(2 + 1.5 * 16 + 2).toBeLessThanOrEqual(height * 16);
    expect(block).not.toMatch(/--selection-bar-height|\.selection-bar \{/);
  });

  it('no focus ring uses --accent (it can be a gradient, which a box-shadow or border cannot use)', () => {
    for (const f of ['editor/SelectionBar.svelte', 'editor/MoveCopyDialog.svelte', 'editor/NodeContextMenu.svelte']) {
      expect(src(f)).not.toMatch(/box-shadow: inset 0 0 0 2px var\(--accent\)/);
    }
    const layer = readFileSync(join(resolve(process.cwd(), 'src/lib/editor/drag'), 'DragLayer.svelte'), 'utf8');
    expect(layer).not.toMatch(/solid var\(--accent\)/);
  });

  it('one row at every width: it scrolls sideways, never wraps', () => {
    expect(rule(bar, '.row')).toMatch(/flex-wrap: nowrap/);
    expect(rule(bar, '.row')).toMatch(/overflow-x: auto/);
    expect(bar).not.toMatch(/flex-wrap:\s*wrap/);
    // A visible scrollbar in the bar's colours.
    expect(bar).toMatch(/::-webkit-scrollbar-thumb \{\s*background: var\(--on-accent\)/);
    expect(bar).toMatch(/scrollbar-color: var\(--on-accent\)/);
  });

  it('T4: its buttons are page-coloured with page text — >= 4.5:1 text, and the button >= 3:1 against the bar, on every preset', () => {
    const sb = rule(bar, '.sb');
    expect(sb).toMatch(/background: var\(--bg-primary\)/);
    expect(sb).toMatch(/color: var\(--text-primary\)/);
    expect(rule(bar, ".sb:hover:not([aria-disabled='true'])")).toMatch(/background: var\(--bg-secondary\)/);
    for (const id of THEME_PRESET_IDS) {
      for (const mode of ['light', 'dark'] as const) {
        const t = themeTokens(id, mode)!;
        const text = TEXT_PRIMARY[mode];
        for (const fill of ['--bg-primary', '--bg-secondary']) {
          expect(contrastRatio(text, t[fill]), `${id}/${mode}: text on ${fill}`).toBeGreaterThanOrEqual(4.5);
          expect(contrastRatio(t[fill], t['--accent-solid']), `${id}/${mode}: ${fill} button on the bar`).toBeGreaterThanOrEqual(3);
        }
      }
    }
  });

  it('Task 21 U2: an off Delete is dimmed like the other off buttons (declared after the danger fill, hover included)', () => {
    const css = bar;
    const at = css.indexOf(".sb.danger[aria-disabled='true'],");
    expect(at).toBeGreaterThan(css.indexOf('.sb.danger {'));
    const off = rule(bar, ".sb.danger[aria-disabled='true']:hover");
    expect(off).toMatch(/calc\(var\(--disabled-opacity\) \* 100%\)/);
    expect(off).toMatch(/cursor: not-allowed/);
    expect(off).not.toMatch(/danger-solid/);
  });

  it('Delete: white on the danger fill with an --on-accent edge, >= 4.5:1 on every preset', () => {
    const del = rule(bar, '.sb.danger');
    expect(del).toMatch(/background: var\(--danger-solid\)/);
    expect(del).toMatch(/border-color: var\(--on-accent\)/);
    expect(del).toMatch(/color: white/);
    const app = readFileSync(join(resolve(process.cwd(), 'src'), 'app.css'), 'utf8');
    const danger = app.match(/--danger-solid:\s*(#[0-9a-f]{6})/i)![1];
    expect(contrastRatio('#ffffff', danger)).toBeGreaterThanOrEqual(4.5);
    for (const id of THEME_PRESET_IDS) {
      for (const mode of ['light', 'dark'] as const) {
        const t = themeTokens(id, mode)!;
        // The edge stands out from the bar, and the bar's own text reads, on every preset.
        expect(contrastRatio(t['--on-accent'], t['--accent-solid']), `${id}/${mode}`).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});

describe('SelectionBar — Size and Status checks menus', () => {
  const menu = () => screen.queryByRole('menu');
  const ticked = async () => {
    render(SelectionBar);
    tickNode('a');
    tickNode('b');
    await tick();
    return {
      size: screen.getByRole('button', { name: /^Size/ }),
      status: screen.getByRole('button', { name: /^Status checks/ })
    };
  };

  it('menus are keyboard operable', async () => {
    const { size, status } = await ticked();
    expect(size).toHaveAttribute('aria-haspopup', 'menu');
    expect(size).toHaveAttribute('aria-expanded', 'false');
    size.focus();
    // ArrowDown on the button opens its menu on the first item.
    const down = new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true });
    size.dispatchEvent(down);
    await tick();
    await tick();
    expect(down.defaultPrevented).toBe(true);
    const m = menu()!;
    expect(m).toHaveAccessibleName('Size');
    expect(size).toHaveAttribute('aria-expanded', 'true');
    expect(size).toHaveAttribute('aria-controls', m.id);
    // Drawn outside the sideways-scrolling bar, so the bar never clips it.
    expect(bar()!.closest('.selection-bar')!.contains(m)).toBe(false);
    const items = within(m).getAllByRole('menuitem');
    expect(items.map((i) => i.textContent?.trim())).toEqual(['Small', 'Small+', 'Medium', 'Medium+', 'Large']);
    expect(document.activeElement).toBe(items[0]);
    await fireEvent.keyDown(items[0], { key: 'ArrowDown' });
    expect(document.activeElement).toBe(items[1]);
    await fireEvent.keyDown(items[1], { key: 'ArrowUp' });
    await fireEvent.keyDown(items[0], { key: 'ArrowUp' });
    expect(document.activeElement).toBe(items[4]); // wraps
    await fireEvent.keyDown(items[4], { key: 'Home' });
    expect(document.activeElement).toBe(items[0]);
    await fireEvent.keyDown(items[0], { key: 'End' });
    expect(document.activeElement).toBe(items[4]);
    // Escape closes the menu only: focus back on its button, the selection stays.
    const esc = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
    items[4].dispatchEvent(esc);
    await tick();
    expect(esc.defaultPrevented).toBe(true);
    expect(menu()).toBeNull();
    expect(document.activeElement).toBe(size);
    expect(get(selectedNodes).size).toBe(2);
    // Choosing an item sets every selected tile, as one undo step; focus returns to the button.
    size.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true }));
    await tick();
    await tick();
    await fireEvent.click(within(menu()!).getByRole('menuitem', { name: 'Small' }));
    expect(menu()).toBeNull();
    expect(document.activeElement).toBe(size);
    expect(nodeIn(draft(), 'a')).toMatchObject({ size: 'small' });
    expect(nodeIn(draft(), 'b')).toMatchObject({ size: 'small' });
    undo();
    expect(nodeIn(draft(), 'a')).toMatchObject({ size: 'medium' });

    // Status checks: ArrowUp opens on the last item (Off); Tab closes and lets focus move on.
    status.focus();
    await fireEvent.keyDown(status, { key: 'ArrowUp' });
    await tick();
    const sm = menu()!;
    expect(sm).toHaveAccessibleName('Status checks');
    const opts = within(sm).getAllByRole('menuitem');
    expect(opts.map((i) => i.textContent?.trim())).toEqual(['On', 'Off']);
    expect(document.activeElement).toBe(opts[1]);
    // Tab: back on its button first (not prevented), so the browser moves on from the bar.
    const tab = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true });
    opts[1].dispatchEvent(tab);
    await tick();
    expect(tab.defaultPrevented).toBe(false);
    expect(menu()).toBeNull();
    expect(document.activeElement).toBe(status);
    // A click opens it too; On sets both tiles.
    await fireEvent.click(status);
    await tick();
    await fireEvent.click(within(menu()!).getByRole('menuitem', { name: 'On' }));
    for (const id of ['a', 'b']) {
      expect((nodeIn(draft(), id) as unknown as { statusCheck: unknown }).statusCheck).toEqual({ interval: 60, type: 'http', enabled: true });
    }
  });

  it('a click outside closes the menu; clicking its button again closes it', async () => {
    const { size } = await ticked();
    await fireEvent.click(size);
    await tick();
    expect(menu()).not.toBeNull();
    await fireEvent.pointerDown(document.body);
    expect(menu()).toBeNull();
    await fireEvent.click(size);
    await tick();
    expect(menu()).not.toBeNull();
    await fireEvent.click(size);
    expect(menu()).toBeNull();
  });

  it('a scroll of the page closes the menu, with focus back on its button; a scroll inside the menu does not', async () => {
    const { size } = await ticked();
    size.focus();
    await fireEvent.keyDown(size, { key: 'ArrowDown' });
    await tick();
    await fireEvent.scroll(menu()!);
    expect(menu()).not.toBeNull();
    await fireEvent.scroll(document);
    expect(menu()).toBeNull();
    expect(document.activeElement).toBe(size);
  });

  it('kept inside the window on the left, and above its button when there is more room there (scrolling when too tall)', async () => {
    const { size } = await ticked();
    const w = window.innerWidth, h = window.innerHeight;
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 360 });
    Object.defineProperty(window, 'innerHeight', { configurable: true, value: 300 });
    const rect = (r: Partial<DOMRect>) => () => ({ x: 0, y: 0, top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0, toJSON: () => ({}), ...r }) as DOMRect;
    // Half-scrolled out past the left edge, low in a short window.
    size.getBoundingClientRect = rect({ left: -30, right: 20, top: 220, bottom: 240 });
    const proto = HTMLElement.prototype.getBoundingClientRect;
    HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
      return this.getAttribute('role') === 'menu' ? rect({ width: 140, height: 400 })() : proto.call(this);
    };
    try {
      await fireEvent.click(size);
      await tick();
      await tick();
      const m = menu()!;
      expect(m.style.left).toBe('8px');
      // Below: 300 - 244 - 8 = 48px; above: 220 - 12 = 208px. It goes above, capped at 208px.
      expect(m.style.maxHeight).toBe('208px');
      expect(m.style.top).toBe('8px');
    } finally {
      HTMLElement.prototype.getBoundingClientRect = proto;
      Object.defineProperty(window, 'innerWidth', { configurable: true, value: w });
      Object.defineProperty(window, 'innerHeight', { configurable: true, value: h });
    }
  });

  it('opens below its button only when it does not fit above and there is more room below, kept inside the window on the right', async () => {
    const { size } = await ticked();
    const w = window.innerWidth;
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 360 });
    const rect = (r: Partial<DOMRect>) => () => ({ x: 0, y: 0, top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0, toJSON: () => ({}), ...r }) as DOMRect;
    size.getBoundingClientRect = rect({ left: 330, right: 380, bottom: 40 });
    const proto = HTMLElement.prototype.getBoundingClientRect;
    HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
      return this.getAttribute('role') === 'menu' ? rect({ width: 140, height: 200 })() : proto.call(this);
    };
    try {
      await fireEvent.click(size);
      await tick();
      await tick();
      const m = menu()!;
      expect(m.style.left).toBe(`${360 - 140 - 8}px`);
      expect(m.style.top).toBe('44px');
    } finally {
      HTMLElement.prototype.getBoundingClientRect = proto;
      Object.defineProperty(window, 'innerWidth', { configurable: true, value: w });
    }
  });

  // Task 191 review 2, finding 7: the page keeps room for its scrollbar at the right (scrollbar-gutter: stable), so the
  // page (345 px) is narrower than the window (360 px): the menu is held 8 px inside the page, never under that room.
  it("kept 8 px inside the page, not the window, when the page keeps room for its scrollbar", async () => {
    const { size } = await ticked();
    const w = window.innerWidth;
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 360 });
    const rect = (r: Partial<DOMRect>) => () => ({ x: 0, y: 0, top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0, toJSON: () => ({}), ...r }) as DOMRect;
    size.getBoundingClientRect = rect({ left: 330, right: 380, bottom: 40 });
    const proto = HTMLElement.prototype.getBoundingClientRect;
    HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
      if (this === document.documentElement) return rect({ width: 345, height: 40 })();
      return this.getAttribute('role') === 'menu' ? rect({ width: 140, height: 200 })() : proto.call(this);
    };
    try {
      await fireEvent.click(size);
      await tick();
      await tick();
      expect(menu()!.style.left).toBe(`${345 - 140 - 8}px`);
    } finally {
      HTMLElement.prototype.getBoundingClientRect = proto;
      Object.defineProperty(window, 'innerWidth', { configurable: true, value: w });
    }
  });

  it('Task 130: opens upward from its button in the bar at the bottom of the screen', async () => {
    const { size } = await ticked();
    const h = window.innerHeight;
    Object.defineProperty(window, 'innerHeight', { configurable: true, value: 800 });
    const rect = (r: Partial<DOMRect>) => () => ({ x: 0, y: 0, top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0, toJSON: () => ({}), ...r }) as DOMRect;
    size.getBoundingClientRect = rect({ left: 300, right: 360, top: 740, bottom: 760 });
    const proto = HTMLElement.prototype.getBoundingClientRect;
    HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
      return this.getAttribute('role') === 'menu' ? rect({ width: 140, height: 170 })() : proto.call(this);
    };
    try {
      await fireEvent.click(size);
      await tick();
      await tick();
      const m = menu()!;
      // Its bottom 4px above the button's top: 740 - 4 - 170.
      expect(m.style.top).toBe('566px');
      expect(m.style.maxHeight).toBe('170px');
      expect(m.style.left).toBe('300px');
    } finally {
      HTMLElement.prototype.getBoundingClientRect = proto;
      Object.defineProperty(window, 'innerHeight', { configurable: true, value: h });
    }
  });

  it('Move or copy to… opens the one Move or copy dialog for the selection (no menu of its own)', async () => {
    await ticked();
    const mc = screen.getByRole('button', { name: 'Move or copy to…' });
    expect(mc).not.toHaveAttribute('aria-haspopup');
    await fireEvent.click(mc);
    await tick();
    expect(menu()).toBeNull();
    expect(get(editorDialog)).toEqual({ kind: 'movecopy', ids: ['a', 'b'] });
  });

  it('the menu closes with the bar', async () => {
    const { size } = await ticked();
    await fireEvent.click(size);
    await tick();
    expect(menu()).not.toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /Untick all/ }));
    await tick();
    expect(menu()).toBeNull();
  });
});
