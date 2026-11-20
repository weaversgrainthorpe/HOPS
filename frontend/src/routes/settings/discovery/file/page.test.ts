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
    // Public addresses are forgotten after the check: counted, never in the sample.
    ignoredSample: [{ url: 'gone.lan', state: 'lookup-failed' }],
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
  m.getScan.mockResolvedValue({ scan: { id: 'chk2', state: 'running', cidr: 'from-file', intensity: 'file', createdAt: '', progressTotal: 12, progressDone: 3 }, results: [], phase: 'Looking up 12 names to see which are on your home network…', progressOf: 'names' });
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
    await waitFor(() => expect(pageText()).toContain('Looking up names to see which are yours: 3 of 12.'));
    // The progress words are a polite live region (ProgressBar's text): the count, then the phase (CA3-02).
    expect(screen.getByTestId('check-progress').querySelector('[aria-live="polite"]')?.textContent).toBe('Looking up names to see which are yours: 3 of 12.');
    expect(screen.getByTestId('check-progress').querySelector('.progress-label')).toBeNull();
    expect(pageText()).not.toContain('Looking up 12 names'); // the count is said once, on its own (I3)
    expect(m.getScan).toHaveBeenCalledWith('chk2', '');
  });

  it('nmap other ports, unread addresses and an unreadable nmap file are said', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ nmapOther: 3, notRead: 2, nmapUnreadable: true }));
    await paste('<nmaprun>');
    await waitFor(() => expect(pageText()).toContain("3 other services that aren't web pages (not checked)"));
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
    m.uploadFileSites.mockResolvedValue(upload({ scanId: null, scanBusy: true, messages: ['The addresses were saved, but not checked yet: a network scan is running. When it finishes, click Check now at the top of this page.'] }));
    m.getFileSites.mockResolvedValueOnce(emptyView()).mockResolvedValue(emptyView({ count: 12, pending: 12, uploadedAt: '2026-11-20T10:00:00Z' }));
    await paste('http://wiki.lan');
    await waitFor(() => expect(pageText()).toContain('a network scan is running'));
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
    await waitFor(() => expect(screen.getByTestId('remembered').textContent).toMatch(/^\s*Last uploaded 20 Nov 2026, [0-9:]+\. HOPS remembers at most 10,000\./));
    const summary = screen.getByTestId('check-summary').textContent ?? '';
    expect(summary).toMatch(/5\s*are yours/);
    expect(summary).toMatch(/6\s*ignored: not on your home network or home domain \(forgotten after the check; only their count is kept\)/);
    expect(summary).toMatch(/1\s*ignored: HOPS couldn't look up its name/);
    expect(summary).toMatch(/2\s*answered/);
    expect(summary).toMatch(/1\s*answered with an error/);
    expect(summary).toMatch(/1\s*didn't answer/);
    expect(summary).toMatch(/1\s*sends visitors outside your home network/);
    // The list is open (never behind an expander), with its search, each address with its answer (CA3-04).
    const list = screen.getByTestId('kept-list');
    expect(document.querySelector('details')).toBeNull();
    expect(list.querySelector('input[type="search"]')).toBeTruthy();
    const row = (url: string) => list.querySelector(`tr[data-address="${url}"]`)?.textContent ?? '';
    expect(row('http://wiki.lan')).toContain('Answered');
    expect(row('https://nas.lan:5001')).toContain('Answered with an error (500)');
    expect(row('grafana.lan/grafana')).toContain("Didn't answer");
    expect(row('grafana.lan/grafana')).toContain('nothing answered on port 80');
    expect(row('http://proxy.lan')).toContain('Sends visitors outside your home network');
    // The ignored ones, by why.
    const ignored = screen.getByTestId('ignored-list').textContent ?? '';
    // Only the ignored addresses still remembered are listed (not the forgotten public ones).
    expect(ignored).toMatch(/Not checked because of its name\s*\(1\)/);
    expect(ignored).toContain("Couldn't look up its name");
    expect(ignored).not.toContain('example.com');
    expect(screen.getByRole('button', { name: 'Check again' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Forget these' })).toBeTruthy();
  });

  it('the search reads the matching addresses from HOPS, says how many, and has Clear search (CA3-04)', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    render(Page);
    await waitFor(() => expect(screen.getByTestId('kept-list')).toBeTruthy());
    m.getFileSites.mockResolvedValue({ ...rememberedView(), addresses: [], matched: 0 });
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'zzz' } });
    await waitFor(() => expect(m.getFileSites).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'zzz', offset: 0 })));
    await waitFor(() => expect(pageText()).toContain('Nothing matches "zzz".'));
    expect(pageText()).toMatch(/Found 0 of \d+/);
    expect(screen.getByRole('button', { name: 'Clear search' })).toBeTruthy();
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

  it('nothing checked: Check now and Forget these are off and say why', async () => {
    render(Page);
    await waitFor(() => expect(pageText()).toContain('No remembered addresses yet.'));
    const check = screen.getByRole('button', { name: 'Check now' }) as HTMLButtonElement;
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

  it('after Find sites, the report takes the focus and its words are read out', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ newCount: 3 }));
    await paste('http://wiki.lan');
    await waitFor(() => expect(document.activeElement?.textContent).toBe('Found 12 addresses in the file (3 new to HOPS).'));
    // The report is UploadResults (as Settings › Icons), with the shared Dismiss (CA3-03).
    expect(screen.getByTestId('upload-report').hasAttribute('data-upload-results')).toBe(true);
    expect(screen.getByRole('button', { name: 'Dismiss' })).toBeTruthy();
    expect(screen.getByTestId('upload-announce').textContent).toContain('Found 12 addresses in the file (3 new to HOPS).');
  });

  it('after a refused upload, the problem takes the focus', async () => {
    m.uploadFileSites.mockRejectedValue(new Error('HOPS is already reading another file. Try again in a moment.'));
    await paste('http://wiki.lan');
    await waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('alert'));
    expect(screen.getByTestId('upload-announce').textContent).toContain("Couldn't read the addresses");
  });

  it('a running check never shows the last check\'s summary; addresses read "Being checked…"', async () => {
    const v = rememberedView();
    m.getFileSites.mockResolvedValue({
      ...v, check: { state: 'running', scanId: 'chk2', since: '2026-11-20T11:00:00Z' }, checkRunning: true,
      addresses: v.addresses.map((a) => ({ url: a.url, state: 'pending' as const, addedAt: a.addedAt })),
    });
    render(Page);
    await waitFor(() => expect(screen.getByTestId('check-progress')).toBeTruthy());
    expect(screen.queryByTestId('check-summary')).toBeNull();
    expect(screen.getByTestId('kept-list').querySelector('tr[data-address="http://wiki.lan"]')?.textContent).toContain('Being checked…');
  });

  it('when the check ends, the list is read again and the summary shows', async () => {
    m.getFileSites
      .mockResolvedValueOnce(emptyView({ count: 12, check: { state: 'running', scanId: 'chk2', since: '2026-11-20T11:00:00Z' }, checkRunning: true }))
      .mockResolvedValue(rememberedView());
    m.getScan.mockResolvedValue({ scan: { id: 'chk2', state: 'complete', cidr: 'from-file', intensity: 'file', createdAt: '', progressTotal: 12, progressDone: 12 }, results: [] });
    render(Page);
    await waitFor(() => expect(screen.getByTestId('check-summary')).toBeTruthy());
    expect(m.getFileSites).toHaveBeenCalledTimes(2);
  });

  it('a running check with no start time says no empty "since"', async () => {
    m.getFileSites.mockResolvedValue(emptyView({ count: 12, check: { state: 'running', scanId: 'chk2' }, checkRunning: true }));
    render(Page);
    await waitFor(() => expect(screen.getByTestId('check-progress')).toBeTruthy());
    expect(pageText()).not.toContain('Checking since');
  });

  it('nothing on your home network: says nothing was checked, and no "0 are yours"', async () => {
    m.getFileSites.mockResolvedValue(emptyView({
      uploadedAt: '2026-11-20T10:00:00Z',
      upload: { uploadedAt: '2026-11-20T10:00:00Z', found: 4, newCount: 4, nmapOther: 0, notRead: 0, nmapSkipped: 0, nmapUnreadable: false, checkedAt: '2026-11-20T10:01:00Z',
        lastCheck: { ...SUMMARY, kept: 0, public: 4, lookupFailed: 0, answered: 0, errors: 0, outside: 0, noAnswer: 0 } },
      check: { state: 'done', scanId: 'chk1' },
      ignored: { public: 4, 'lookup-failed': 0, 'no-address': 0, 'not-looked-up': 0 },
    }));
    render(Page);
    await waitFor(() => expect(screen.getByTestId('nothing-checked').textContent).toBe('None of the addresses from your file is on your home network, so nothing was checked.'));
    const summary = screen.getByTestId('check-summary').textContent ?? '';
    expect(summary).not.toMatch(/0\s*are yours/);
    expect(summary).not.toContain('Of the');
    expect(summary).toMatch(/4\s*ignored: not on your home network/);
    // The public ones were forgotten: the list says so, not "No remembered addresses yet".
    expect(pageText()).toContain('none from the last file was on your home network, so HOPS forgot them after the check');
    expect(screen.queryByTestId('ignored-list')).toBeNull();
  });

  it('a stopped check and paths not remembered are said', async () => {
    const v = rememberedView();
    m.getFileSites.mockResolvedValue({ ...v, upload: { ...v.upload!, lastCheck: { ...SUMMARY, stopped: 'the time limit was reached', pathsNotKept: 2 } } });
    render(Page);
    await waitFor(() => expect(screen.getByTestId('check-summary')).toBeTruthy());
    expect(pageText()).toContain('The check stopped before it finished: the time limit was reached');
    expect(pageText()).toContain("2 paths that answered weren't remembered: HOPS remembers at most 10,000 addresses.");
  });

  it('a network failure on load is said, and the turned-off buttons say why (not "nothing to check")', async () => {
    m.getFileSites.mockRejectedValue(new TypeError('Failed to fetch'));
    render(Page);
    await waitFor(() => expect(pageText()).toContain("Couldn't load the remembered addresses"));
    const check = screen.getByRole('button', { name: 'Check again' }) as HTMLButtonElement;
    expect(check.closest('[title]')?.getAttribute('title')).toBe("The remembered addresses couldn't be loaded; click Retry.");
  });
});
