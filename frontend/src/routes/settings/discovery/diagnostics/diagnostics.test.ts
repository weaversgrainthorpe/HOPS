import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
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
import { invalidateKnown } from '$lib/settings/addIconSeed';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function row(id: string, name: string, raw: Record<string, unknown>) {
  return {
    id, scanId: 's', host: '192.0.2.5', port: 2283, detectorId: 'core/http-fallback', confidence: 'low',
    category: 'other', suggestedName: name, suggestedUrl: '', curateState: 'pending', createdAt: '', rawFingerprint: raw,
  };
}

beforeEach(() => {
  invalidateKnown();
  m.getDiagnostics.mockReset();
  // The "is this icon already known?" check: not known.
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })));
});
afterEach(() => vi.unstubAllGlobals());

describe('Diagnostics › Unrecognised services', () => {
  it('a row whose number came from the page icon (no /favicon.ico) shows the number and Recognise this icon…', async () => {
    // A scan gives such a row the page icon's picture and its number.
    m.getDiagnostics.mockResolvedValue({
      summary: [],
      unidentified: [row('a', 'Photos', { favicon_data_url: 'data:image/png;base64,iVBORw0KGgo=', favicon_mmh3: -987654 })],
    });
    render(Page);
    const tr = (await screen.findByText('Photos')).closest('tr')!;
    expect(within(tr).getByText('icon number: -987654')).toBeInTheDocument();
    expect(await within(tr).findByRole('button', { name: /Recognise this icon/ })).toBeInTheDocument();
    expect(within(tr).queryByText(/No icon number/)).toBeNull();
  });

  it('a row whose icon could not be read says so where the number would go', async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [],
      unidentified: [row('b', 'Broken', { favicon_failed: true })],
    });
    render(Page);
    const tr = (await screen.findByText('Broken')).closest('tr')!;
    expect(within(tr).getByText("No icon number: this site's icon couldn't be read.")).toBeInTheDocument();
    expect(within(tr).queryByText(/icon number:\s*-?\d/)).toBeNull();
    expect(within(tr).queryByRole('button', { name: /Recognise this icon/ })).toBeNull();
  });

  it('a row whose site has no icon shows the ? icon and no note', async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [row('c', 'Plain', {})] });
    render(Page);
    const tr = (await screen.findByText('Plain')).closest('tr')!;
    expect(within(tr).queryByText(/No icon number/)).toBeNull();
    expect(tr.querySelector('td.icon-cell img')).toBeNull();
  });
});
