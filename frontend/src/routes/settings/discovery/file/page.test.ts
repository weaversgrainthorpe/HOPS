import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  uploadFileSites: vi.fn(),
}));

import * as api from '$lib/utils/api';
import type { FileSitesUpload } from '$lib/utils/api';
import { goto } from '$app/navigation';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
const gotoMock = goto as unknown as ReturnType<typeof vi.fn>;

function upload(over: Partial<FileSitesUpload> = {}): FileSitesUpload {
  return { found: 12, nmapOther: 0, notRead: 0, nmapSkipped: 0, nmapUnreadable: false, scanId: 'chk2', scanBusy: false, messages: [], ...over };
}

const pageText = () => document.body.textContent ?? '';

beforeEach(() => {
  m.uploadFileSites.mockReset();
  gotoMock.mockClear();
});

async function paste(text: string) {
  render(Page);
  await waitFor(() => expect(screen.getByLabelText('or paste the text here:')).toBeTruthy());
  await fireEvent.input(screen.getByLabelText('or paste the text here:'), { target: { value: text } });
  await fireEvent.click(screen.getByRole('button', { name: 'Find sites' }));
}

// Task 142: the top of the page says plainly that HOPS looks only at this file, keeps what it finds as
// this check's results and never keeps the file.
const LEAD = 'Already have a list of your sites somewhere? Give HOPS the file and it checks the addresses in it, the same way a scan does. It looks only at this file: what it finds becomes this check\'s results, in Discovery like any scan. HOPS never keeps the file itself. To check again later, give it the file again.';
const ABOUT = "Any text file up to 5 MB. HOPS picks out the web addresses in it and checks only the ones inside your own network, such as nas.lan or 192.168.1.20:8080; internet sites like google.com are counted, not checked. Behind a reverse proxy, a site's name is used, not the address it forwards to. In any file, HOPS links a name and an address that show the same app, and says when it isn't sure or couldn't link some of them.";
const SOURCES = [
  'Browser bookmarks: Chrome, Edge or Firefox: Bookmarks › Export (an .html file).',
  'Reverse proxy settings: Caddy (a Caddyfile or its JSON config), an nginx .conf, Traefik rules, an Nginx Proxy Manager export.',
  "Local DNS or DHCP lists: Pi-hole or AdGuard local DNS records, an Unbound or dnsmasq config, your router's DHCP list (only its IP addresses are read, each tried on ports 80 and 443).",
  'nmap results: the file from -oX or -oG.',
  'Anything else: any text with addresses in it, e.g. a notes file or a spreadsheet saved as CSV.',
];
const squash = (t: string | null | undefined) => (t ?? '').replace(/\s+/g, ' ').trim();

describe('Sites from a file', () => {
  it('says it looks only at this file and never keeps it, which sources and which formats', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sources')).toBeTruthy());
    expect(squash(screen.getByTestId('file-sites-lede').textContent)).toBe(LEAD);
    expect(squash(screen.getByTestId('file-sources').querySelector('.formats-title')?.textContent)).toBe('What you can use:');
    const rows = [...screen.getByTestId('file-sources').querySelectorAll('li')].map((li) => squash(li.textContent));
    expect(rows).toEqual(SOURCES);
    expect(squash(screen.getByTestId('file-sites-about').textContent)).toBe(ABOUT);
  });

  it('keeps no list between checks: no remembered addresses, no Check again, no Forget', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-input-area')).toBeTruthy());
    expect(screen.queryByTestId('remembered')).toBeNull();
    expect(pageText()).not.toMatch(/remember/i);
    expect(screen.queryByRole('button', { name: /Check (now|again)|Forget/ })).toBeNull();
  });

  it('one input area: Upload a file or paste the text, then one primary Find sites; no page buttons', async () => {
    render(Page);
    const area = await waitFor(() => screen.getByTestId('file-input-area'));
    expect(area.querySelectorAll('textarea')).toHaveLength(1);
    expect(document.querySelectorAll('textarea')).toHaveLength(1);
    const buttons = [...area.querySelectorAll('button')].map((b) => squash(b.textContent));
    expect(buttons).toEqual(['Upload a file', 'Find sites']);
    expect(area.querySelector('[data-testid="file-sites-input"]')).toBeTruthy();
    // The "or" follows its first half (Upload a file), on the same row.
    expect(squash(area.querySelector('.choose-row')?.textContent)).toBe('Upload a file or paste the text here:');
    const find = screen.getByRole('button', { name: 'Find sites' });
    expect(find.className).toMatch(/primary/);
    expect(document.querySelector('.section-actions')).toBeNull();
    expect(screen.queryByRole('button', { name: /Check (now|again)/ })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Forget these' })).toBeNull();
  });

  it('paste: Find sites sends the pasted text and goes to the check\'s results page', async () => {
    m.uploadFileSites.mockResolvedValue(upload());
    await paste('http://wiki.lan\nnas.lan:5001');
    await waitFor(() => expect(m.uploadFileSites).toHaveBeenCalledWith('http://wiki.lan\nnas.lan:5001'));
    await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/settings/discovery/chk2'));
    expect(screen.queryByTestId('upload-report')).toBeNull();
  });

  it('Upload a file only fills the input area (name and size, ×); Find sites sends it and goes to the results', async () => {
    m.uploadFileSites.mockResolvedValue(upload());
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-input')).toBeTruthy());
    const find = screen.getByRole('button', { name: 'Find sites' }) as HTMLButtonElement;
    expect(find.disabled).toBe(true);
    const f = new File(['http://wiki.lan'], 'bookmarks.html');
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [f] } });
    // Choosing starts nothing: the file is shown, and the paste box is off (the file is what is read).
    await waitFor(() => expect(squash(screen.getByTestId('chosen-file').textContent)).toBe('bookmarks.html (15 bytes)'));
    expect(m.uploadFileSites).not.toHaveBeenCalled();
    expect((screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement).disabled).toBe(true);
    expect(screen.getByTestId('chosen-hint').textContent).toBe('Find sites reads the file you chose. To paste text instead, remove the file (×).');
    expect(find.disabled).toBe(false);
    await fireEvent.click(find);
    await waitFor(() => expect(m.uploadFileSites).toHaveBeenCalledWith('http://wiki.lan'));
    await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/settings/discovery/chk2'));
  });

  it('a chosen file can be removed; the pasted text is then what Find sites sends', async () => {
    m.uploadFileSites.mockResolvedValue(upload());
    render(Page);
    const box = await waitFor(() => screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement);
    await fireEvent.input(box, { target: { value: 'nas.lan' } });
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [new File(['grafana.lan'], 'notes.txt')] } });
    await waitFor(() => expect(box.disabled).toBe(true));
    await fireEvent.click(screen.getByRole('button', { name: 'Remove notes.txt' }));
    await waitFor(() => expect(screen.queryByTestId('chosen-file')).toBeNull());
    expect(box.disabled).toBe(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Find sites' }));
    await waitFor(() => expect(m.uploadFileSites).toHaveBeenCalledWith('nas.lan'));
  });

  it('no addresses: said plainly here, and nowhere to go', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ found: 0, scanId: null, messages: ['No addresses found in this file.'] }));
    await paste('just words');
    await waitFor(() => expect(pageText()).toContain('No addresses found in this file.'));
    expect(gotoMock).not.toHaveBeenCalled();
    expect(pageText()).not.toContain('Found 0');
  });

  it('a refused upload is shown on the page and takes the focus', async () => {
    m.uploadFileSites.mockRejectedValue(new Error('HOPS is already reading another file. Try again in a moment.'));
    await paste('http://wiki.lan');
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("Couldn't read the addresses: HOPS is already reading another file."));
    await waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('alert'));
    expect(screen.getByTestId('upload-announce').textContent).toContain("Couldn't read the addresses");
  });

  it('a file over 5 MB is refused before it is sent', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-input')).toBeTruthy());
    const big = new File(['x'], 'big.html');
    Object.defineProperty(big, 'size', { value: 6 * 1024 * 1024 });
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [big] } });
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('bigger than 5 MB'));
    expect(m.uploadFileSites).not.toHaveBeenCalled();
  });

  it('after an upload that started no check, the report takes the focus and its words are read out', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ scanId: null, scanBusy: true, messages: ['A network scan is running. Give HOPS this file again when the scan finishes.'] }));
    await paste('http://wiki.lan');
    await waitFor(() => expect(document.activeElement?.textContent).toBe('Found 12 addresses in the file.'));
    expect(screen.getByTestId('upload-report').hasAttribute('data-upload-results')).toBe(true);
    expect(screen.getByRole('button', { name: 'Dismiss' })).toBeTruthy();
    expect(screen.getByTestId('upload-announce').textContent).toContain('Found 12 addresses in the file.');
  });

  it('busy: a running scan is said, nothing is kept, and the file stays chosen to give again', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ scanId: null, scanBusy: true, messages: ['A network scan is running. Give HOPS this file again when the scan finishes.'] }));
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-input')).toBeTruthy());
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [new File(['http://wiki.lan'], 'bookmarks.html')] } });
    await fireEvent.click(screen.getByRole('button', { name: 'Find sites' }));
    await waitFor(() => expect(pageText()).toContain('Give HOPS this file again when the scan finishes.'));
    expect(gotoMock).not.toHaveBeenCalled();
    expect(pageText()).toContain('Found 12 addresses in the file.');
    expect(screen.getByTestId('chosen-file')).toBeTruthy();
  });

  it('the page text uses HOPS words', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-input-area')).toBeTruthy());
    const text = pageText().toLowerCase();
    for (const w of ['fingerprint', 'box', 'block', 'item']) expect(text).not.toMatch(new RegExp(`\\b${w}`));
  });
});
