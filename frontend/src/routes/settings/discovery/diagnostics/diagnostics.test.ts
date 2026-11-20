import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, within } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getDiagnostics: vi.fn(),
}));

import * as api from '$lib/utils/api';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function row(id: string, name: string, raw: Record<string, unknown>) {
  return {
    id, scanId: 's', host: '192.0.2.5', port: 2283, detectorId: 'core/http-fallback', confidence: 'low',
    category: 'other', suggestedName: name, suggestedUrl: '', curateState: 'pending', createdAt: '', rawFingerprint: raw,
  };
}

beforeEach(() => {
  m.getDiagnostics.mockReset();
});

describe('Diagnostics › Unrecognised services', () => {
  it('a row with a site icon shows its picture and Create detector; there is no Recognise this icon…', async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [],
      unidentified: [row('a', 'Photos', { favicon_data_url: 'data:image/png;base64,iVBORw0KGgo=' })],
    });
    render(Page);
    const tr = (await screen.findByText('Photos')).closest('tr')!;
    expect(tr.querySelector('td.icon-cell img')).not.toBeNull();
    expect(within(tr).getByRole('button', { name: /Create detector/ })).toBeInTheDocument();
    expect(within(tr).queryByRole('button', { name: /Recognise this icon/ })).toBeNull();
    expect(within(tr).queryByText(/couldn't be read/)).toBeNull();
  });

  it('a row whose icon could not be read says so, never as "no icon"', async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [],
      unidentified: [row('b', 'Broken', { favicon_failed: true })],
    });
    render(Page);
    const tr = (await screen.findByText('Broken')).closest('tr')!;
    expect(within(tr).getByText("This site's icon couldn't be read.")).toBeInTheDocument();
  });

  it('a row whose site has no icon shows the ? icon and no note', async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [row('c', 'Plain', {})] });
    render(Page);
    const tr = (await screen.findByText('Plain')).closest('tr')!;
    expect(within(tr).queryByText(/couldn't be read/)).toBeNull();
    expect(tr.querySelector('td.icon-cell img')).toBeNull();
  });
});
