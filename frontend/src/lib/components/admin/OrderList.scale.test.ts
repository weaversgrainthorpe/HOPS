import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

// Each row's reorder buttons (ReorderButtons: their own tests) are most of the cost of drawing a
// row, and a thousand rows of them take seconds. The counts are what is tested here, so an empty
// stand-in draws them; the ticked-row buttons in the bar do the moving.
vi.mock('$lib/components/shared/ReorderButtons.svelte', async () => ({ default: (await import('../../../test/mocks/Empty.svelte')).default }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), beforeNavigate: () => {}, afterNavigate: () => {} }));

import OrderList from './OrderList.svelte';

const ids = Array.from({ length: 1001 }, (_, i) => `t${i + 1}`);
const said = () => document.querySelector('[aria-live="polite"][data-testid="tab-order-announce"]')!.textContent;
// Found by their markup, not by role: a role query works out the accessible name of every one of the
// 1,001 rows' controls on each call, which made this test take seconds. What is checked is the same.
const btn = (name: string) => [...document.querySelectorAll('button')].find((b) => b.textContent?.trim() === name)!;
const tick = (id: string) => document.querySelector<HTMLInputElement>(`[data-tab-row="${id}"] input[type="checkbox"]`)!;

describe('OrderList over 999 rows (rulebook 55: one number style)', () => {
  it('the move line, the row numbers and the ticked count are grouped', async () => {
    render(OrderList, {
      order: [...ids], saved: [...ids], names: new Map(ids.map((id) => [id, id])), noun: 'tab', rowAttr: 'data-tab-row',
      busy: false, problem: '', onSave: async () => {}, pageGuard: false
    });
    await fireEvent.click(tick('t1'));
    await fireEvent.click(btn('Move ticked to bottom'));
    expect(said()).toBe('t1 moved to position 1,001 of 1,001.');
    expect(document.querySelector('[data-tab-row="t1"] .num')!.textContent).toBe('1,001');
    const tickAll = document.querySelector<HTMLLabelElement>('[data-tick-all]')!;
    expect(tickAll.textContent?.trim()).toBe('Tick all');
    await fireEvent.click(tickAll.querySelector('input')!);
    expect(screen.getByText('1,001 ticked')).toBeTruthy();
    await fireEvent.click(btn('Move ticked to bottom'));
    expect(said()).toBe('1,001 tabs moved to position 1 of 1,001.');
    // "t10" shows t10, t100–t109, t1000 and t1001: 13 rows, so 988 ticked are hidden.
    await fireEvent.input(screen.getByPlaceholderText('Tab name…'), { target: { value: 't10' } });
    expect(screen.getByText('1,001 ticked (988 hidden by the search)')).toBeTruthy();
  });
});
