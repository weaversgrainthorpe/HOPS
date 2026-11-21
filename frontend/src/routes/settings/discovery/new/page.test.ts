import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/svelte';
import { writable } from 'svelte/store';

// Task 110: scans no longer guess app names under a home domain, so the form has no domain field;
// Edit & re-scan of an older scan that had one says, in one line, that it isn't used any more.

const state = vi.hoisted(() => ({ url: new URL('http://localhost/settings/discovery/new') }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$app/state', () => ({
  page: {
    params: {},
    get url() {
      return state.url;
    },
  },
}));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  createScan: vi.fn(),
  suggestDiscoveryCIDR: vi.fn(),
}));

import * as api from '$lib/utils/api';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
const NOTE =
  "This scan's home domain isn't used any more: HOPS now finds sites by address, or from your file in Settings › Discovery › Sites from a file.";

beforeEach(() => {
  m.createScan.mockReset();
  m.suggestDiscoveryCIDR.mockReset();
  m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24' });
  m.createScan.mockResolvedValue({ id: 'new1' });
  state.url = new URL('http://localhost/settings/discovery/new');
});

describe('New discovery scan: no home domain', () => {
  it('has no home domain field, no guessing text, and never sends a domain', async () => {
    render(Page);
    await waitFor(() => expect(document.body.textContent).toContain('192.0.2.0/24'));
    const text = document.body.textContent ?? '';
    expect(text).not.toMatch(/home domain/i);
    expect(text).not.toMatch(/1,900/);
    expect(document.getElementById('internal-domain')).toBeNull();
    expect(screen.queryByTestId('old-domain-note')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /Start scan/ }));
    await waitFor(() => expect(m.createScan).toHaveBeenCalledTimes(1));
    const sent = m.createScan.mock.calls[0][0];
    expect(sent).toEqual({ cidr: '192.0.2.0/24', intensity: 'light', label: '' });
    expect('internalDomain' in sent).toBe(false);
  });

  it('Edit & re-scan of an older scan with a home domain says, in one line, that it is not used', async () => {
    state.url = new URL('http://localhost/settings/discovery/new?targets=192.0.2.0%2F24&intensity=light&internalDomain=example.lan&label=Old');
    render(Page);
    const note = await screen.findByTestId('old-domain-note');
    expect(note.textContent?.replace(/\s+/g, ' ').trim()).toBe(NOTE);
    expect(note.querySelector('a')?.getAttribute('href')).toBe('/settings/discovery/file');
    expect(document.getElementById('internal-domain')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /Start scan/ }));
    await waitFor(() => expect(m.createScan).toHaveBeenCalledTimes(1));
    expect(m.createScan.mock.calls[0][0]).toEqual({ cidr: '192.0.2.0/24', intensity: 'light', label: 'Old' });
  });
});
