import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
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
  it('offers Recognise this icon when the hash is unknown', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })));
    render(AddIconAction, { result: result() });
    expect(await screen.findByRole('button', { name: /Recognise this icon/ })).toBeInTheDocument();
  });
  it('shows Known as with a link to the entry', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ name: 'Mine', source: 'added' }), { status: 200 })));
    render(AddIconAction, { result: result() });
    const a = await screen.findByRole('link', { name: /Known as Mine/ });
    expect(a).toHaveAttribute('href', '/settings/discovery/fingerprints?hash=-1234');
  });
  it('shows the failure banner with Retry, never the button', async () => {
    const f = vi.fn().mockRejectedValueOnce(new TypeError('x')).mockResolvedValue(new Response('{}', { status: 404 }));
    vi.stubGlobal('fetch', f);
    render(AddIconAction, { result: result() });
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not check whether this icon is already known');
    expect(screen.queryByRole('button', { name: /Recognise this icon/ })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => expect(screen.getByRole('button', { name: /Recognise this icon/ })).toBeInTheDocument());
  });
  it('renders nothing without a hash', () => {
    const f = vi.fn();
    vi.stubGlobal('fetch', f);
    const { container } = render(AddIconAction, { result: result({}) });
    expect(container.textContent?.trim()).toBe('');
    expect(f).not.toHaveBeenCalled();
  });
  it('says so when the scan could not read the icon', () => {
    const f = vi.fn();
    vi.stubGlobal('fetch', f);
    render(AddIconAction, { result: result({ favicon_failed: true }) });
    expect(screen.getByText("This site's icon couldn't be read, so it can't be recognised by its icon.")).toBeInTheDocument();
    expect(f).not.toHaveBeenCalled();
  });
  it('rows sharing a hash flip together after a save', async () => {
    let known = false;
    vi.stubGlobal('fetch', vi.fn(async () => known ? new Response(JSON.stringify({ name: 'Mine', source: 'added' })) : new Response('{}', { status: 404 })));
    render(AddIconAction, { result: result() });
    render(AddIconAction, { result: result() });
    await waitFor(() => expect(screen.getAllByRole('button', { name: /Recognise this icon/ })).toHaveLength(2));
    known = true;
    invalidateKnown(-1234);
    await waitFor(() => expect(screen.getAllByRole('link', { name: /Known as Mine/ })).toHaveLength(2));
  });

  it('opens the dialog titled Recognise this icon, saying what it does', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })));
    render(AddIconAction, { result: result() });
    await fireEvent.click(await screen.findByRole('button', { name: /Recognise this icon/ }));
    expect(await screen.findByRole('dialog', { name: /Recognise this icon/ })).toBeInTheDocument();
    expect(screen.getByText('Future scans will name this service from its site icon.')).toBeInTheDocument();
  });

  it('Recognise this icon… carries the scan\'s picture and asks for no address', async () => {
    const pic = 'data:image/png;base64,iVBORw0KGgo=';
    const f = vi.fn(async (_u: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'POST') return new Response(JSON.stringify({ hash: -1234, name: 'Pi-hole', category: 'network', icon: '', source: 'added', enabled: true }), { status: 201 });
      return new Response('{}', { status: 404 });
    });
    vi.stubGlobal('fetch', f);
    render(AddIconAction, { result: result({ favicon_mmh3: -1234, favicon_data_url: pic }) });
    await fireEvent.click(await screen.findByRole('button', { name: /Recognise this icon/ }));
    const dialog = await screen.findByRole('dialog', { name: /Recognise this icon/ });
    expect(within(dialog).getByAltText('Site icon')).toHaveAttribute('src', pic);
    expect(within(dialog).queryByLabelText(/Site address/)).toBeNull();
    expect(within(dialog).queryByText(/-1234/)).toBeNull();
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }));
    await waitFor(() => expect(f.mock.calls.some(([, i]) => i?.method === 'POST')).toBe(true));
    const post = f.mock.calls.find(([, i]) => i?.method === 'POST')!;
    expect(JSON.parse(String(post[1]!.body))).toMatchObject({ hash: -1234, name: 'Pi-hole', siteIcon: pic });
  });
});
