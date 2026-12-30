import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { get } from 'svelte/store';
import TickBox from './TickBox.svelte';
import { selectedNodes, clearSelection, toggleNode } from '#lib/stores/nodeSelection.ts';

beforeEach(() => clearSelection());

describe('TickBox', () => {
  it("is a checkbox with the item's name", () => {
    render(TickBox, { id: 'a', name: 'Router', checked: false });
    const box = screen.getByRole('checkbox', { name: 'Select Router' });
    expect(box.getAttribute('aria-checked')).toBe('false');
    expect(box.hasAttribute('data-tick-box')).toBe(true);
  });

  it('an unnamed item is "Select Untitled"; checked says so', () => {
    render(TickBox, { id: 'a', name: '  ', checked: true });
    expect(screen.getByRole('checkbox', { name: 'Select Untitled' }).getAttribute('aria-checked')).toBe('true');
  });

  it("click ticks and does not reach the cell's selection handler", async () => {
    toggleNode('b', true);
    toggleNode('c', true);
    const { container } = render(TickBox, { id: 'a', name: 'A', checked: false });
    const host = container as HTMLElement;
    const hostClick = vi.fn();
    host.addEventListener('click', hostClick);
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Select A' }));
    expect(hostClick).not.toHaveBeenCalled();
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'b', 'c']);
    // a double-click never reaches the item either (it would edit it)
    const hostDbl = vi.fn();
    host.addEventListener('dblclick', hostDbl);
    await fireEvent.dblClick(screen.getByRole('checkbox', { name: 'Select A' }));
    expect(hostDbl).not.toHaveBeenCalled();
  });

  it('Space toggles', async () => {
    const user = userEvent.setup();
    render(TickBox, { id: 'a', name: 'A', checked: false });
    const box = screen.getByRole('checkbox', { name: 'Select A' });
    box.focus();
    await user.keyboard(' ');
    expect(get(selectedNodes).has('a')).toBe(true);
    await user.keyboard(' ');
    expect(get(selectedNodes).has('a')).toBe(false);
  });

  it('Enter does not toggle (a checkbox toggles on Space)', async () => {
    const user = userEvent.setup();
    render(TickBox, { id: 'a', name: 'A', checked: false });
    screen.getByRole('checkbox', { name: 'Select A' }).focus();
    await user.keyboard('{Enter}');
    expect(get(selectedNodes).has('a')).toBe(false);
  });

  it('a press on it is not stopped, so the item can still be dragged from it', async () => {
    const { container } = render(TickBox, { id: 'a', name: 'A', checked: false });
    const down = vi.fn();
    (container as HTMLElement).addEventListener('pointerdown', down);
    await fireEvent.pointerDown(screen.getByRole('checkbox', { name: 'Select A' }));
    expect(down).toHaveBeenCalledTimes(1);
  });
});
