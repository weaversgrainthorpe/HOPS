import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, waitFor, fireEvent } from '@testing-library/svelte';
import { writable } from 'svelte/store';

// Task 49 (X1): the copy-only address button uses the shared copyText, with the one wording.
const copyText = vi.hoisted(() => vi.fn(async (_t: string) => {}));
vi.mock('$lib/utils/clipboard', async () => ({ ...(await vi.importActual<object>('$lib/utils/clipboard')), copyText }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$app/state', () => ({ page: { params: { id: 's1' }, url: new URL('http://localhost/settings/discovery/s1') } }));
vi.mock('$lib/stores/auth', () => ({ isAuthenticated: writable(true), waitForAuthChecked: vi.fn(async () => {}) }));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getScan: vi.fn(),
  getScanDiff: vi.fn()
}));

import * as api from '$lib/utils/api';
import { toast } from '$lib/stores/toast';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
function toasts() {
  let list: Array<{ type: string; message: string }> = [];
  toast.subscribe((t) => (list = t as never))();
  return list;
}

beforeEach(() => {
  toast.clear();
  copyText.mockReset();
  copyText.mockResolvedValue(undefined);
  m.getScanDiff.mockResolvedValue({ baselineId: '', new: [], changed: [], gone: [] });
  m.getScan.mockResolvedValue({
    scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 },
    results: [{
      id: 'r1', scanId: 's1', host: '10.0.0.5', port: 5432, detectorId: 'x', confidence: 'high', category: 'other',
      suggestedName: 'db', suggestedUrl: 'postgres://10.0.0.5:5432', curateState: 'pending', createdAt: '2026-11-12T10:00:00Z'
    }],
    recentHosts: [], phase: '', warnings: []
  });
});

describe('discovery copy-only address', () => {
  it('copies with copyText and says "Copied the address"', async () => {
    const { container } = render(Page);
    const btn = await waitFor(() => {
      const b = container.querySelector<HTMLButtonElement>('.input-with-icon button.field-icon');
      expect(b).toBeTruthy();
      return b!;
    });
    // Task 131 (owner): the copy icon sits inside the Tile address box (no word), and the tip says "address".
    expect(btn.textContent?.trim()).toBe('');
    expect(btn).toHaveAttribute('title', 'Copy the address, to paste into the program that opens it');
    await fireEvent.click(btn);
    await waitFor(() => expect(copyText).toHaveBeenCalledWith('postgres://10.0.0.5:5432'));
    await waitFor(() => expect(toasts().some((t) => t.type === 'success' && t.message === 'Copied the address')).toBe(true));
  });
  it('says so on the screen when copyText throws', async () => {
    copyText.mockRejectedValue(new Error('the browser refused'));
    const { container } = render(Page);
    const btn = await waitFor(() => {
      const b = container.querySelector<HTMLButtonElement>('.input-with-icon button.field-icon');
      expect(b).toBeTruthy();
      return b!;
    });
    await fireEvent.click(btn);
    await waitFor(() =>
      expect(toasts().some((t) => t.type === 'error' && /^Couldn't copy the address \(the browser refused\)\. Select the address field and press (Ctrl|Cmd)\+C\.$/.test(t.message))).toBe(true)
    );
  });

  it('Task 51 fix round 2 / Task 131: the actions are a full-width line under their result, with no Copy or Open (those sit in the address box); ticking marks both lines', async () => {
    const { container } = render(Page);
    const group = await waitFor(() => {
      const g = container.querySelector<HTMLElement>('tbody.result[data-result-id="r1"]');
      expect(g).toBeTruthy();
      return g!;
    });
    const lines = group.querySelectorAll('tr');
    expect(lines.length).toBe(2);
    expect(lines[0]).toHaveClass('fields');
    const cell = lines[1].querySelector('td')!;
    const headers = container.querySelectorAll('table.results thead th').length;
    expect(Number(cell.getAttribute('colspan'))).toBe(headers);
    expect(cell.querySelector('.field-icon, [data-action="copy"], a')).toBeNull();
    const inBox = lines[0].querySelector('.input-with-icon button.field-icon');
    expect(inBox).toHaveAttribute('aria-label', 'Copy the address of db');
    expect(container.querySelector('table.results thead')?.textContent).not.toContain('Actions');
    const box = lines[0].querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    const was = box.checked;
    expect(group.classList.contains('selected')).toBe(was);
    await fireEvent.click(box);
    await waitFor(() => expect(group.classList.contains('selected')).toBe(!was));
  });
});

