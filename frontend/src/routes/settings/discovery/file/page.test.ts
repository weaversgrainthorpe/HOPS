import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  uploadFileSites: vi.fn(),
  getFileSites: vi.fn(),
  checkFileSites: vi.fn(),
  forgetFileSites: vi.fn(),
  getScan: vi.fn(),
}));

import * as api from '$lib/utils/api';
import type { FileSitesView, FileSitesUpload, FileCheckSummary } from '$lib/utils/api';
import { confirm } from '$lib/stores/confirmModal';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
const confirmMock = confirm as unknown as ReturnType<typeof vi.fn>;

function emptyView(over: Partial<FileSitesView> = {}): FileSitesView {
  return {
    count: 0, max: 10000, kept: 0, pending: 0, uploadedAt: null, upload: null,
    check: { state: 'none' }, addresses: [], offset: 0, limit: 50, listedTotal: 0,
    ignored: { public: 0, 'lookup-failed': 0, 'no-address': 0, 'not-looked-up': 0 },
    ignoredSample: [], lastScanId: null, checkRunning: false, ...over,
  };
}

const SUMMARY: FileCheckSummary = {
  scanId: 'chk1', kept: 5, public: 6, lookupFailed: 1, noAddress: 0, notLookedUp: 0,
  answered: 2, errors: 1, outside: 1, noAnswer: 1, notChecked: 0, pathsFound: 0,
};

function rememberedView(): FileSitesView {
  return emptyView({
    count: 12, kept: 5, uploadedAt: '2026-11-20T10:00:00Z',
    upload: { uploadedAt: '2026-11-20T10:00:00Z', found: 12, newCount: 12, nmapOther: 0, notRead: 0, nmapSkipped: 0, nmapUnreadable: false, checkedAt: '2026-11-20T10:01:00Z', lastCheck: SUMMARY },
    check: { state: 'done', scanId: 'chk1' },
    addresses: [
      { url: 'http://wiki.lan', state: 'kept', addedAt: '2026-11-20T10:00:00Z', lastState: 'answered', lastStatus: 200 },
      { url: 'https://nas.lan:5001', state: 'kept', addedAt: '2026-11-20T10:00:00Z', lastState: 'error', lastStatus: 500 },
      { url: 'grafana.lan/grafana', state: 'kept', addedAt: '2026-11-20T10:00:00Z', lastState: 'no-answer', lastError: 'nothing answered on port 80' },
      { url: 'http://proxy.lan', state: 'kept', addedAt: '2026-11-20T10:00:00Z', lastState: 'outside', lastStatus: 302 },
      { url: 'http://10.0.0.9:8080', state: 'kept', addedAt: '2026-11-20T10:00:00Z', lastState: 'answered', lastStatus: 401 },
    ],
    listedTotal: 5,
    ignored: { public: 6, 'lookup-failed': 1, 'no-address': 0, 'not-looked-up': 0 },
    ignoredSample: [{ url: 'https://example.com', state: 'public' }, { url: 'gone.lan', state: 'lookup-failed' }],
    lastScanId: 'chk1',
  });
}

function upload(over: Partial<FileSitesUpload> = {}): FileSitesUpload {
  return { found: 12, newCount: 12, nmapOther: 0, notRead: 0, nmapSkipped: 0, nmapUnreadable: false, notSaved: 0, scanId: 'chk2', scanBusy: false, messages: [], ...over };
}

const pageText = () => document.body.textContent ?? '';

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  confirmMock.mockReset();
  confirmMock.mockResolvedValue(true);
  m.getFileSites.mockResolvedValue(emptyView());
  m.getScan.mockResolvedValue({ scan: { id: 'chk2', state: 'running', cidr: 'from-file', intensity: 'file', createdAt: '', progressTotal: 12, progressDone: 3 }, results: [], phase: 'Looking up 12 names to see which are on your home network…' });
});

async function paste(text: string) {
  render(Page);
  await waitFor(() => expect(screen.getByLabelText('Or paste the text')).toBeTruthy());
  await fireEvent.input(screen.getByLabelText('Or paste the text'), { target: { value: text } });
  await fireEvent.click(screen.getByRole('button', { name: 'Find sites' }));
}

describe('Sites from a file', () => {
  it('paste: Find sites sends the pasted text', async () => {
    m.uploadFileSites.mockResolvedValue(upload());
    await paste('http://wiki.lan\nnas.lan:5001');
    await waitFor(() => expect(m.uploadFileSites).toHaveBeenCalledWith('http://wiki.lan\nnas.lan:5001'));
  });

  it('after upload: says how many were found and links to what was found', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ newCount: 3 }));
    await paste('lots of addresses');
    await waitFor(() => expect(pageText()).toContain('Found 12 addresses in the file (3 new to HOPS).'));
    const link = screen.getByRole('link', { name: 'See what was found' });
    expect(link.getAttribute('href')).toBe('/settings/discovery/chk2');
  });

  it('a running check shows its progress (n of m)', async () => {
    m.uploadFileSites.mockResolvedValue(upload());
    m.getFileSites.mockResolvedValueOnce(emptyView()).mockResolvedValue(emptyView({ count: 12, pending: 12, check: { state: 'running', scanId: 'chk2', since: '2026-11-20T10:00:00Z' }, checkRunning: true }));
    await paste('lots of addresses');
    await waitFor(() => expect(pageText()).toContain('Checking which are yours and whether they answer… (3 of 12)'));
    expect(pageText()).toContain('Looking up 12 names');
    expect(m.getScan).toHaveBeenCalledWith('chk2', '');
  });

  it('nmap other ports, unread addresses and an unreadable nmap file are said', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ nmapOther: 3, notRead: 2, nmapUnreadable: true }));
    await paste('<nmaprun>');
    await waitFor(() => expect(pageText()).toContain('3 other open ports, not web pages'));
    expect(pageText()).toContain("2 more addresses in the file weren't read: HOPS reads at most 10,000");
    expect(pageText()).toContain("This nmap file couldn't be read as nmap results");
  });

  it('no addresses: said plainly, and no check link', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ found: 0, newCount: 0, scanId: null, messages: ['No addresses found in this file.'] }));
    await paste('just words');
    await waitFor(() => expect(pageText()).toContain('No addresses found in this file.'));
    expect(screen.queryByRole('link', { name: 'See what was found' })).toBeNull();
    expect(pageText()).not.toContain('Found 0');
  });

  it('busy: a running scan is said, and the addresses are saved for Check again', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ scanId: null, scanBusy: true, messages: ["The addresses were saved. A scan is running, so they'll be checked when you press Check again after it finishes."] }));
    m.getFileSites.mockResolvedValueOnce(emptyView()).mockResolvedValue(emptyView({ count: 12, pending: 12, uploadedAt: '2026-11-20T10:00:00Z' }));
    await paste('http://wiki.lan');
    await waitFor(() => expect(pageText()).toContain('A scan is running'));
    await waitFor(() => expect(screen.getByTestId('pending-note').textContent).toMatch(/12 addresses are saved but not checked yet/));
    expect(screen.queryByRole('link', { name: 'See what was found' })).toBeNull();
  });

  it('a refused upload is shown on the page', async () => {
    m.uploadFileSites.mockRejectedValue(new Error('HOPS is already reading another file. Try again in a moment.'));
    await paste('http://wiki.lan');
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("Couldn't read the addresses: HOPS is already reading another file."));
  });

  it('remembered: the count, the date, the summary and each address\'s last answer in words', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    render(Page);
    await waitFor(() => expect(screen.getByTestId('remembered').textContent).toMatch(/Remembered: 12 addresses, last uploaded 20 Nov 2026/));
    const summary = screen.getByTestId('check-summary').textContent ?? '';
    expect(summary).toMatch(/5\s*yours/);
    expect(summary).toMatch(/6\s*ignored: not on your home network or home domain/);
    expect(summary).toMatch(/1\s*ignored: HOPS couldn't look up their names/);
    expect(summary).toMatch(/2\s*answered/);
    expect(summary).toMatch(/1\s*answered with an error/);
    expect(summary).toMatch(/1\s*didn't answer/);
    expect(summary).toMatch(/1\s*send visitors outside your home network/);
    // The list is there (expandable), each address with its answer.
    const list = screen.getByTestId('kept-list');
    expect(list.tagName).toBe('DETAILS');
    const row = (url: string) => list.querySelector(`tr[data-address="${url}"]`)?.textContent ?? '';
    expect(row('http://wiki.lan')).toContain('Answered');
    expect(row('https://nas.lan:5001')).toContain('Answered with an error (500)');
    expect(row('grafana.lan/grafana')).toContain("Didn't answer");
    expect(row('grafana.lan/grafana')).toContain('nothing answered on port 80');
    expect(row('http://proxy.lan')).toContain('Sends visitors outside your home network');
    // The ignored ones, by why.
    const ignored = screen.getByTestId('ignored-list').textContent ?? '';
    expect(ignored).toContain('Show the 7 addresses ignored (the first 2)');
    expect(ignored).toContain("Couldn't look up its name");
    expect(screen.getByRole('button', { name: 'Check again' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Forget these' })).toBeTruthy();
  });

  it('Check again starts a check', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    m.checkFileSites.mockResolvedValue({ scanId: 'chk3' });
    render(Page);
    await waitFor(() => expect((screen.getByRole('button', { name: 'Check again' }) as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(m.checkFileSites).toHaveBeenCalled());
  });

  it('Check again refused (a scan is running) is said', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    m.checkFileSites.mockRejectedValue(new Error('A scan is running. Try again when it finishes.'));
    render(Page);
    await waitFor(() => expect((screen.getByRole('button', { name: 'Check again' }) as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("Couldn't start the check: A scan is running. Try again when it finishes."));
  });

  it('Forget these asks first, then empties the list', async () => {
    m.getFileSites.mockResolvedValueOnce(rememberedView()).mockResolvedValue(emptyView());
    m.forgetFileSites.mockResolvedValue(undefined);
    render(Page);
    await waitFor(() => expect((screen.getByRole('button', { name: 'Forget these' }) as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: 'Forget these' }));
    await waitFor(() => expect(m.forgetFileSites).toHaveBeenCalled());
    expect(confirmMock).toHaveBeenCalledWith(expect.objectContaining({ title: 'Forget the remembered addresses?', confirmText: 'Forget these', confirmStyle: 'danger' }));
    expect(confirmMock.mock.calls[0][0].message).toMatch(/12 addresses.*This can't be undone\./);
    await waitFor(() => expect(pageText()).toContain('No remembered addresses yet.'));
  });

  it('Forget these, cancelled: nothing is forgotten', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    confirmMock.mockResolvedValue(false);
    render(Page);
    await waitFor(() => expect((screen.getByRole('button', { name: 'Forget these' }) as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: 'Forget these' }));
    await waitFor(() => expect(confirmMock).toHaveBeenCalled());
    expect(m.forgetFileSites).not.toHaveBeenCalled();
  });

  it('a check that never finished says so', async () => {
    m.getFileSites.mockResolvedValue(emptyView({ count: 3, kept: 3, listedTotal: 3, uploadedAt: '2026-11-20T10:00:00Z',
      check: { state: 'incomplete', scanId: 'chk1', problem: "The last check didn't finish (HOPS restarted). Click Check again." } }));
    render(Page);
    await waitFor(() => expect(screen.getByTestId('check-problem').textContent).toBe("The last check didn't finish (HOPS restarted). Click Check again."));
  });

  it('a list that could not be loaded says so (never an empty list)', async () => {
    m.getFileSites.mockRejectedValue(new Error('database is locked'));
    render(Page);
    await waitFor(() => expect(pageText()).toContain("Couldn't load the remembered addresses"));
    expect(pageText()).not.toContain('No remembered addresses yet');
  });

  it('nothing checked: Check again and Forget these are off and say why', async () => {
    render(Page);
    await waitFor(() => expect(pageText()).toContain('No remembered addresses yet.'));
    const check = screen.getByRole('button', { name: 'Check again' }) as HTMLButtonElement;
    expect(check.disabled).toBe(true);
    expect(check.closest('[title]')?.getAttribute('title')).toMatch(/upload a file or paste its text first/);
    expect((screen.getByRole('button', { name: 'Forget these' }) as HTMLButtonElement).disabled).toBe(true);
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

  it('the page text uses HOPS words', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    m.uploadFileSites.mockResolvedValue(upload({ nmapOther: 1 }));
    await paste('x');
    await waitFor(() => expect(screen.getByTestId('check-summary')).toBeTruthy());
    const text = pageText().toLowerCase();
    for (const w of ['fingerprint', 'box', 'block', 'item']) expect(text).not.toMatch(new RegExp(`\\b${w}`));
  });
});
