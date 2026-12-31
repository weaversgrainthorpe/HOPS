import { describe, it, expect, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';

// Each row's reorder buttons (ReorderButtons: their own tests) are most of the cost of drawing a
// row, and a thousand rows of them take seconds. The counts are what is tested here, so an empty
// stand-in draws them; the ticked-row buttons in the bar do the moving.
vi.mock('#lib/components/shared/ReorderButtons.svelte', async () => ({ default: (await import('../../../test/mocks/Empty.svelte')).default }));
// Each row's drag icon (Iconify) is not what is tested either, and 1,001 of them are a good part of the render
// (review 3.6c list r6, R6-4: measured, not a longer timeout).
vi.mock('@iconify/svelte', async () => ({ default: (await import('../../../test/mocks/Empty.svelte')).default }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), beforeNavigate: () => {}, afterNavigate: () => {} }));

import OrderList from './OrderList.svelte';

const ids = Array.from({ length: 1001 }, (_, i) => `t${i + 1}`);
const said = () => document.querySelector('[aria-live="polite"][data-testid="tab-order-announce"]')!.textContent;
// Found by their markup, not by role: a role query works out the accessible name of every one of the
// 1,001 rows' controls on each call, which made this test take seconds. What is checked is the same.
const btn = (name: string) => [...document.querySelectorAll('button')].find((b) => b.textContent?.trim() === name)!;
const tick = (id: string) => document.querySelector<HTMLInputElement>(`[data-tab-row="${id}"] input[type="checkbox"]`)!;

// The ticked count, read from its own element: a text query walks all 1,001 rows' text.
const tickedCount = () => document.querySelector('.order-list .bar > .muted')!.textContent;

function renderList() {
  render(OrderList, {
    order: [...ids], saved: [...ids], names: new Map(ids.map((id) => [id, id])), noun: 'tab', rowAttr: 'data-tab-row',
    busy: false, problem: '', onSave: async () => {}, pageGuard: false
  });
}

// Two cases, each with its own render: each is one full draw and a few passes over 1,001 rows (review 3.6c list r6,
// R6-4); every check of the one case they replace is kept.
describe('OrderList over 999 rows (rulebook 55: one number style)', () => {
  it('one row moved to the bottom: the move line and the row number are grouped', async () => {
    renderList();
    await fireEvent.click(tick('t1'));
    await fireEvent.click(btn('Move ticked to bottom'));
    expect(said()).toBe('"t1" moved to position 1,001 of 1,001.');
    expect(document.querySelector('[data-tab-row="t1"] .num')!.textContent).toBe('1,001');
  });

  it('all ticked: the ticked count, the move line and the hidden count are grouped', async () => {
    renderList();
    const tickAll = document.querySelector<HTMLLabelElement>('[data-tick-all]')!;
    expect(tickAll.textContent?.trim()).toBe('Tick all');
    await fireEvent.click(tickAll.querySelector('input')!);
    expect(tickedCount()).toBe('1,001 ticked');
    await fireEvent.click(btn('Move ticked to bottom'));
    expect(said()).toBe('1,001 tabs moved to position 1 of 1,001.');
    // "t10" shows t10, t100–t109, t1000 and t1001: 13 rows, so 988 ticked are hidden.
    await fireEvent.input(document.querySelector<HTMLInputElement>('input[placeholder="Tab name…"]')!, { target: { value: 't10' } });
    expect(tickedCount()).toBe('1,001 ticked (988 hidden by the search)');
  });
});
