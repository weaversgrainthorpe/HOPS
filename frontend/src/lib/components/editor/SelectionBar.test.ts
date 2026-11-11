import { describe, it, expect, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';
import SelectionBar from './SelectionBar.svelte';
import { selectedNodes, tickNode, toggleNode } from '$lib/stores/nodeSelection';
import { apply, undo } from '$lib/stores/editSession';
import { confirmModalState } from '$lib/stores/confirmModal';
import { insertNode } from '$lib/editor/treeOps';
import { setLayout, resetEditor, startSession, answerConfirm, draft, nodeIn, tile, p } from './editorTestKit';

const bar = () => screen.queryByRole('toolbar', { name: 'Selection' });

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
    expect(screen.getByText('1 selected')).toHaveAttribute('aria-live', 'polite');
    tickNode('b');
    await tick();
    expect(screen.getByText('2 selected')).toBeInTheDocument();
    // An item inside a ticked folder goes with it: it counts once.
    tickNode('f1');
    tickNode('x');
    await tick();
    expect(screen.getByText('3 selected')).toBeInTheDocument();
  });

  it('Clear empties selection and hides', async () => {
    render(SelectionBar);
    tickNode('a');
    tickNode('b');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /Clear/ }));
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
    const [del, clear] = screen.getAllByRole('button');
    // Roving: one Tab stop.
    expect(del).toHaveAttribute('tabindex', '0');
    expect(clear).toHaveAttribute('tabindex', '-1');
    del.focus();
    const right = new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, cancelable: true });
    del.dispatchEvent(right);
    await tick();
    expect(document.activeElement).toBe(clear);
    expect(right.defaultPrevented).toBe(true); // the editor's arrow shortcuts don't also act
    expect(clear).toHaveAttribute('tabindex', '0');
    expect(del).toHaveAttribute('tabindex', '-1');
    await fireEvent.keyDown(clear, { key: 'ArrowRight' });
    expect(document.activeElement).toBe(del); // wraps
    await fireEvent.keyDown(del, { key: 'ArrowLeft' });
    expect(document.activeElement).toBe(clear);
    await fireEvent.keyDown(clear, { key: 'Home' });
    expect(document.activeElement).toBe(del);
    await fireEvent.keyDown(del, { key: 'End' });
    expect(document.activeElement).toBe(clear);
  });

  it('count drops when undo removes a ticked item', async () => {
    render(SelectionBar);
    expect(apply('Add', (d) => insertNode(d, tile('n'), { tabId: 't1' }, p(20, 0)))).toBe(true);
    tickNode('a');
    tickNode('b');
    tickNode('n');
    await tick();
    expect(screen.getByText('3 selected')).toBeInTheDocument();
    undo();
    await tick();
    expect(screen.getByText('2 selected')).toBeInTheDocument();
  });
});
