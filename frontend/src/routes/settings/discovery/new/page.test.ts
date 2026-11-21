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

// Task 116: the count includes this computer's gateway when the scan adds it (outside the range),
// never for Listen only, a range that already has it, one that skips it with !, or one that covers
// only this computer.
describe('New discovery scan: the gateway in the count', () => {
  const countText = async () => {
    await waitFor(() => expect(document.querySelector('.count-good')).not.toBeNull());
    return document.querySelector('.count-good')!.textContent!.replace(/\s+/g, ' ').trim();
  };

  it('outside the range: counted, and named', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gateway: '192.168.1.1' });
    render(Page);
    await waitFor(async () =>
      expect(await countText()).toBe(
        "255 addresses will be scanned, including this computer's gateway, 192.168.1.1 (usually your router), which is outside the range.",
      ),
    );
    expect(screen.getByRole('button', { name: 'Start scan (255 addresses)' })).toBeInTheDocument();
  });

  it('Listen only: not counted', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gateway: '192.168.1.1' });
    render(Page);
    await waitFor(async () => expect(await countText()).toContain('255 addresses'));
    await fireEvent.click(screen.getByRole('radio', { name: /Listen only/ }));
    await waitFor(async () => expect(await countText()).toBe('254 addresses will be scanned.'));
  });

  it('in the range, skipped with !, or a range of this computer only: not counted', async () => {
    for (const [targets, want] of [
      ['192.168.1.0%2F24', '254 addresses will be scanned.'],
      ['192.0.2.0%2F24,!192.168.1.1', '254 addresses will be scanned.'],
      ['127.0.0.1', '1 address will be scanned.'],
    ]) {
      state.url = new URL(`http://localhost/settings/discovery/new?targets=${targets}&intensity=light`);
      m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gateway: '192.168.1.1' });
      const r = render(Page);
      await waitFor(() => expect(m.suggestDiscoveryCIDR).toHaveBeenCalled());
      await waitFor(async () => expect(await countText()).toBe(want));
      r.unmount();
      m.suggestDiscoveryCIDR.mockClear();
    }
  });
});

describe('New discovery scan: the gateway kind and an unknown gateway', () => {
  const countText = async () => {
    await waitFor(() => expect(document.querySelector('.count-good')).not.toBeNull());
    return document.querySelector('.count-good')!.textContent!.replace(/\s+/g, ' ').trim();
  };

  it('a Docker host is never called the router', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gateway: '172.17.0.1', gatewayKind: 'docker-host' });
    render(Page);
    await waitFor(async () =>
      expect(await countText()).toBe(
        "255 addresses will be scanned, including this computer's gateway, 172.17.0.1 (the computer Docker runs on), which is outside the range.",
      ),
    );
  });

  it('routes that could not be read, or a failed ask on a filled-in form: the count says it may be one short', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gatewayUnknown: true });
    const r = render(Page);
    await waitFor(async () => expect(await countText()).toContain("HOPS couldn't find this computer's gateway, so it may check one more address than this."));
    r.unmount();

    state.url = new URL('http://localhost/settings/discovery/new?targets=192.0.2.0%2F24&intensity=light');
    m.suggestDiscoveryCIDR.mockRejectedValue(new Error('busy'));
    render(Page);
    await waitFor(async () => expect(await countText()).toBe("254 addresses will be scanned. HOPS couldn't find this computer's gateway, so it may check one more address than this."));
  });
});
