import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import AddIconAction from './AddIconAction.svelte';
import { invalidateKnown } from '$lib/settings/addIconSeed';
import type { DiscoveryResult } from '$lib/utils/api';

const result = (raw: Record<string, unknown> = { favicon_mmh3: -1234 }) => ({
  id: 'r', scanId: 's', host: '10.0.0.5', port: 80, detectorId: '', confidence: 'low', category: 'network',
  suggestedName: 'Pi-hole', suggestedUrl: '', curateState: 'pending', createdAt: '', rawFingerprint: raw
}) as unknown as DiscoveryResult;

beforeEach(() => invalidateKnown());
afterEach(() => vi.unstubAllGlobals());

describe('AddIconAction', () => {
  it('offers Add this icon when the hash is unknown', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })));
    render(AddIconAction, { result: result() });
    expect(await screen.findByRole('button', { name: /Add this icon/ })).toBeInTheDocument();
  });
  it('shows Known as with a link to the entry', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ name: 'Mine', source: 'added' }), { status: 200 })));
    render(AddIconAction, { result: result() });
    const a = await screen.findByRole('link', { name: /Known as Mine/ });
    expect(a).toHaveAttribute('href', '/settings/discovery/fingerprints?hash=-1234');
  });
  it('shows the failure banner with Try again, never the button', async () => {
    const f = vi.fn().mockRejectedValueOnce(new TypeError('x')).mockResolvedValue(new Response('{}', { status: 404 }));
    vi.stubGlobal('fetch', f);
    render(AddIconAction, { result: result() });
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not check whether this icon is already known');
    expect(screen.queryByRole('button', { name: /Add this icon/ })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(screen.getByRole('button', { name: /Add this icon/ })).toBeInTheDocument());
  });
  it('renders nothing without a hash', () => {
    const f = vi.fn();
    vi.stubGlobal('fetch', f);
    const { container } = render(AddIconAction, { result: result({}) });
    expect(container.textContent?.trim()).toBe('');
    expect(f).not.toHaveBeenCalled();
  });
  it('rows sharing a hash flip together after a save', async () => {
    let known = false;
    vi.stubGlobal('fetch', vi.fn(async () => known ? new Response(JSON.stringify({ name: 'Mine', source: 'added' })) : new Response('{}', { status: 404 })));
    render(AddIconAction, { result: result() });
    render(AddIconAction, { result: result() });
    await waitFor(() => expect(screen.getAllByRole('button', { name: /Add this icon/ })).toHaveLength(2));
    known = true;
    invalidateKnown(-1234);
    await waitFor(() => expect(screen.getAllByRole('link', { name: /Known as Mine/ })).toHaveLength(2));
  });
});
