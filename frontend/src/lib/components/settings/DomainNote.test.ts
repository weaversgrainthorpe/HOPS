import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';

// Task 138: Settings › Discovery says whether Your domain is set, and links to the one place it is changed.
const server = vi.hoisted(() => ({ value: '', fail: '' }));

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  listSettings: vi.fn(async () => {
    if (server.fail) throw new Error(server.fail);
    return { settings: [{ key: 'discovery.domain', type: 'domain', value: server.value, default: '', restartRequired: false, description: 'x' }] };
  })
}));

import DomainNote from './DomainNote.svelte';

const line = async () => (await screen.findByTestId('domain-line')).textContent?.replace(/\s+/g, ' ').trim();

beforeEach(() => {
  server.value = '';
  server.fail = '';
});

describe('Your domain line (Settings › Discovery)', () => {
  it('when set: the domain, what scans do, and where to change it', async () => {
    server.value = 'example.com';
    render(DomainNote);
    expect(await line()).toBe("Your domain: example.com — scans try each machine's name there. Change it in Settings › Global settings › Discovery.");
    const a = screen.getByRole('link', { name: 'Settings › Global settings › Discovery' });
    expect(a.getAttribute('href')).toBe('/settings/global#discovery');
    expect(a.getAttribute('target')).toBeNull(); // the same tab
    expect(screen.queryByRole('textbox')).toBeNull(); // nothing to edit here
  });

  it('when unset: how to turn it on', async () => {
    render(DomainNote);
    expect(await line()).toBe("To have scans try each machine's name under your own domain, set Your domain in Settings › Global settings › Discovery.");
  });

  it("a failed read is said, never shown as unset", async () => {
    server.fail = 'HOPS is not answering';
    render(DomainNote);
    await waitFor(() => expect(document.body.textContent).toContain('HOPS is not answering'));
    expect(screen.queryByTestId('domain-line')).toBeNull();
  });
});
