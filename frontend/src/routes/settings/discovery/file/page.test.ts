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
import { goto } from '$app/navigation';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
const confirmMock = confirm as unknown as ReturnType<typeof vi.fn>;
const gotoMock = goto as unknown as ReturnType<typeof vi.fn>;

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
      { url: 'http://192.168.1.9:8080', state: 'kept', addedAt: '2026-11-20T10:00:00Z', lastState: 'answered', lastStatus: 401 },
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
  gotoMock.mockClear();
  confirmMock.mockResolvedValue(true);
  m.getFileSites.mockResolvedValue(emptyView());
  m.getScan.mockResolvedValue({ scan: { id: 'chk2', state: 'running', cidr: 'from-file', intensity: 'file', createdAt: '', progressTotal: 12, progressDone: 3 }, results: [], phase: 'Looking up 12 names to see which are on your home network…', progressOf: 'names' });
});

async function paste(text: string) {
  render(Page);
  await waitFor(() => expect(screen.getByLabelText('or paste the text here:')).toBeTruthy());
  await fireEvent.input(screen.getByLabelText('or paste the text here:'), { target: { value: text } });
  await fireEvent.click(screen.getByRole('button', { name: 'Find sites' }));
}

/** Opens the remembered list's fold (closed until clicked). */
async function openFold() {
  const fold = await waitFor(() => screen.getByTestId('remembered') as HTMLDetailsElement);
  fold.open = true;
  await fireEvent(fold, new Event('toggle'));
  return fold;
}

// Task 126: the owner-approved words, verbatim.
const LEAD = 'Already have a list of your sites somewhere? HOPS can read it and find the ones that answer, the same way a scan does, but only for the addresses you give it.';
const ABOUT = "Any text file up to 5 MB. HOPS picks out the web addresses in it and skips internet sites like google.com: it only checks addresses inside your own network, such as nas.lan or 192.168.1.20:8080. It saves just that list of addresses, never your file or anything else in it.";
const SOURCES = [
  'Browser bookmarks: Chrome, Edge or Firefox: Bookmarks › Export (an .html file).',
  'Reverse proxy settings: a Caddyfile, an nginx .conf, Traefik rules, an Nginx Proxy Manager export.',
  "Local DNS or DHCP lists: Pi-hole or AdGuard local DNS records, an Unbound or dnsmasq config, your router's DHCP list (only its IP addresses are read, each tried on ports 80 and 443).",
  'nmap results: the file from -oX or -oG.',
  'Anything else: any text with addresses in it, e.g. a notes file or a spreadsheet saved as CSV.',
];
const squash = (t: string | null | undefined) => (t ?? '').replace(/\s+/g, ' ').trim();

describe('Sites from a file', () => {
  it('says what is expected, which sources and which formats, in the approved words', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sources')).toBeTruthy());
    expect(squash(document.querySelector('.lede')?.textContent)).toBe(LEAD);
    expect(squash(screen.getByTestId('file-sources').querySelector('.formats-title')?.textContent)).toBe('What you can use:');
    const rows = [...screen.getByTestId('file-sources').querySelectorAll('li')].map((li) => squash(li.textContent));
    expect(rows).toEqual(SOURCES);
    expect(squash(screen.getByTestId('file-sites-about').textContent)).toBe(ABOUT);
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
    m.uploadFileSites.mockResolvedValue(upload({ found: 0, newCount: 0, scanId: null, messages: ['No addresses found in this file.'] }));
    await paste('just words');
    await waitFor(() => expect(pageText()).toContain('No addresses found in this file.'));
    expect(gotoMock).not.toHaveBeenCalled();
    expect(pageText()).not.toContain('Found 0');
  });

  it('busy: a running scan is said, and the addresses are saved for Check now', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ scanId: null, scanBusy: true, nmapOther: 3, notRead: 2, nmapUnreadable: true,
      messages: ['The addresses were saved, but not checked yet: a network scan is running. When it finishes, open Addresses HOPS remembers from your file, below, and click Check now.'] }));
    m.getFileSites.mockResolvedValueOnce(emptyView()).mockResolvedValue(emptyView({ count: 12, pending: 12, listedTotal: 12, uploadedAt: '2026-11-20T10:00:00Z' }));
    await paste('http://wiki.lan');
    await waitFor(() => expect(pageText()).toContain('a network scan is running'));
    expect(gotoMock).not.toHaveBeenCalled();
    // What the upload found is said here, since no check page holds it.
    expect(pageText()).toContain('Found 12 addresses in the file (12 new to HOPS).');
    expect(pageText()).toContain("3 other services that aren't web pages (not checked)");
    expect(pageText()).toContain("2 more addresses in the file weren't read: HOPS reads at most 10,000");
    expect(pageText()).toContain("This nmap file couldn't be read as nmap results");
    await waitFor(() => expect(squash(screen.getByTestId('pending-note').textContent)).toMatch(/12 addresses are saved but not checked yet.*Open Addresses HOPS remembers from your file, below, and click Check now to check them\./));
    // The fold opens by itself: the note points at its button.
    expect((screen.getByTestId('remembered') as HTMLDetailsElement).open).toBe(true);
  });

  it('a refused upload is shown on the page and takes the focus', async () => {
    m.uploadFileSites.mockRejectedValue(new Error('HOPS is already reading another file. Try again in a moment.'));
    await paste('http://wiki.lan');
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("Couldn't read the addresses: HOPS is already reading another file."));
    await waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('alert'));
    expect(screen.getByTestId('upload-announce').textContent).toContain("Couldn't read the addresses");
  });

  it('after an upload that started no check, the report takes the focus and its words are read out', async () => {
    m.uploadFileSites.mockResolvedValue(upload({ newCount: 3, scanId: null, scanBusy: true, messages: ['A scan is running.'] }));
    await paste('http://wiki.lan');
    await waitFor(() => expect(document.activeElement?.textContent).toBe('Found 12 addresses in the file (3 new to HOPS).'));
    expect(screen.getByTestId('upload-report').hasAttribute('data-upload-results')).toBe(true);
    expect(screen.getByRole('button', { name: 'Dismiss' })).toBeTruthy();
    expect(screen.getByTestId('upload-announce').textContent).toContain('Found 12 addresses in the file (3 new to HOPS).');
  });

  it('nothing remembered: the fold is not shown', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-input-area')).toBeTruthy());
    await waitFor(() => expect(m.getFileSites).toHaveBeenCalled());
    await waitFor(() => expect(pageText()).not.toContain('Loading…'));
    expect(screen.queryByTestId('remembered')).toBeNull();
    expect(pageText()).not.toContain('Addresses HOPS remembers from your file');
  });

  it('remembered: folded, with the count; inside, the search, Forget these and Check again beside it, and each address\'s answer', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    render(Page);
    const fold = await waitFor(() => screen.getByTestId('remembered') as HTMLDetailsElement);
    expect(fold.tagName).toBe('DETAILS');
    expect(fold.open).toBe(false);
    expect(squash(fold.querySelector('summary')?.textContent)).toBe('Addresses HOPS remembers from your file (12)');
    await openFold();
    expect(squash(screen.getByTestId('remembered-note').textContent)).toMatch(/^Last uploaded 20 Nov 2026, [0-9:]+\. HOPS remembers at most 10,000\.$/);
    const toolbar = fold.querySelector('.list-toolbar')!;
    expect(toolbar.querySelector('input[type="search"]')).toBeTruthy();
    expect([...toolbar.querySelectorAll('button')].map((b) => squash(b.textContent))).toEqual(expect.arrayContaining(['Forget these', 'Check again']));
    const list = screen.getByTestId('kept-list');
    const row = (url: string) => list.querySelector(`tr[data-address="${url}"]`)?.textContent ?? '';
    expect(row('http://wiki.lan')).toContain('Answered');
    expect(row('https://nas.lan:5001')).toContain('Answered with an error (500)');
    expect(row('grafana.lan/grafana')).toContain("Didn't answer");
    expect(row('grafana.lan/grafana')).toContain('nothing answered on port 80');
    expect(row('http://proxy.lan')).toContain('Sends visitors outside your home network');
    const ignored = screen.getByTestId('ignored-list').textContent ?? '';
    expect(ignored).toMatch(/Not checked because of its name\s*\(1\)/);
    expect(ignored).toContain("Couldn't look up its name");
    // The old "Last check" summary is gone: the check's results page says it now.
    expect(screen.queryByTestId('check-summary')).toBeNull();
    expect(pageText()).not.toContain('Last check');
  });

  it('the search reads the matching addresses from HOPS, says how many, and has Clear search (CA3-04)', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    render(Page);
    await openFold();
    m.getFileSites.mockResolvedValue({ ...rememberedView(), addresses: [], matched: 0 });
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'zzz' } });
    await waitFor(() => expect(m.getFileSites).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'zzz', offset: 0 })));
    await waitFor(() => expect(pageText()).toContain('Nothing matches "zzz".'));
    expect(pageText()).toMatch(/Found 0 of \d+/);
    expect(screen.getByRole('button', { name: 'Clear search' })).toBeTruthy();
  });

  it('Check again starts a check and goes to its results page', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    m.checkFileSites.mockResolvedValue({ scanId: 'chk3' });
    render(Page);
    await openFold();
    await waitFor(() => expect((screen.getByRole('button', { name: 'Check again' }) as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(m.checkFileSites).toHaveBeenCalled());
    await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/settings/discovery/chk3'));
  });

  it('Check again refused (a scan is running) is said', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    m.checkFileSites.mockRejectedValue(new Error('A scan is running. Try again when it finishes.'));
    render(Page);
    await openFold();
    await waitFor(() => expect((screen.getByRole('button', { name: 'Check again' }) as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("Couldn't start the check: A scan is running. Try again when it finishes."));
    expect(gotoMock).not.toHaveBeenCalled();
  });

  it('Forget these asks first, then the fold goes', async () => {
    m.getFileSites.mockResolvedValueOnce(rememberedView()).mockResolvedValue(emptyView());
    m.forgetFileSites.mockResolvedValue(undefined);
    render(Page);
    await openFold();
    await waitFor(() => expect((screen.getByRole('button', { name: 'Forget these' }) as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: 'Forget these' }));
    await waitFor(() => expect(m.forgetFileSites).toHaveBeenCalled());
    expect(confirmMock).toHaveBeenCalledWith(expect.objectContaining({ title: 'Forget the remembered addresses?', confirmText: 'Forget these', confirmStyle: 'danger' }));
    expect(confirmMock.mock.calls[0][0].message).toMatch(/12 addresses.*This can't be undone\./);
    await waitFor(() => expect(screen.queryByTestId('remembered')).toBeNull());
  });

  it('Forget these, cancelled: nothing is forgotten', async () => {
    m.getFileSites.mockResolvedValue(rememberedView());
    confirmMock.mockResolvedValue(false);
    render(Page);
    await openFold();
    await waitFor(() => expect((screen.getByRole('button', { name: 'Forget these' }) as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: 'Forget these' }));
    await waitFor(() => expect(confirmMock).toHaveBeenCalled());
    expect(m.forgetFileSites).not.toHaveBeenCalled();
  });

  it('only pending addresses: Check now is offered in the fold', async () => {
    m.getFileSites.mockResolvedValue(emptyView({ count: 3, pending: 3, listedTotal: 3, uploadedAt: '2026-11-20T10:00:00Z',
      addresses: [{ url: 'wiki.lan', state: 'pending', addedAt: '2026-11-20T10:00:00Z' }] }));
    render(Page);
    await openFold();
    expect((screen.getByRole('button', { name: 'Check now' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('a check that never finished says so', async () => {
    m.getFileSites.mockResolvedValue(emptyView({ count: 3, kept: 3, listedTotal: 3, uploadedAt: '2026-11-20T10:00:00Z',
      check: { state: 'incomplete', scanId: 'chk1', problem: "The last check didn't finish (HOPS restarted). Open Addresses HOPS remembers from your file, below, and click Check again." } }));
    render(Page);
    await waitFor(() => expect(screen.getByTestId('check-problem').textContent).toBe("The last check didn't finish (HOPS restarted). Open Addresses HOPS remembers from your file, below, and click Check again."));
    expect((screen.getByTestId('remembered') as HTMLDetailsElement).open).toBe(true);
  });

  it('a list that could not be loaded says so (never an empty list)', async () => {
    m.getFileSites.mockRejectedValue(new TypeError('Failed to fetch'));
    render(Page);
    await waitFor(() => expect(pageText()).toContain("Couldn't load the remembered addresses"));
    expect(screen.queryByTestId('remembered')).toBeNull();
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
    render(Page);
    await openFold();
    const text = pageText().toLowerCase();
    for (const w of ['fingerprint', 'box', 'block', 'item']) expect(text).not.toMatch(new RegExp(`\\b${w}`));
  });

  it('a running check shows its progress (n of m) and the way to its results', async () => {
    m.getFileSites.mockResolvedValue(emptyView({ count: 12, pending: 12, check: { state: 'running', scanId: 'chk2', since: '2026-11-20T10:00:00Z' }, checkRunning: true }));
    render(Page);
    await waitFor(() => expect(pageText()).toContain('Looking up names to see which are yours: 3 of 12.'));
    expect(screen.getByTestId('check-progress').querySelector('[aria-live="polite"]')?.textContent).toBe('Looking up names to see which are yours: 3 of 12.');
    expect(screen.getByRole('link', { name: "See the check's results so far" }).getAttribute('href')).toBe('/settings/discovery/chk2');
    expect(m.getScan).toHaveBeenCalledWith('chk2', '');
  });

  it('a running check: addresses read "Being checked…"', async () => {
    const v = rememberedView();
    m.getFileSites.mockResolvedValue({
      ...v, check: { state: 'running', scanId: 'chk2', since: '2026-11-20T11:00:00Z' }, checkRunning: true,
      addresses: v.addresses.map((a) => ({ url: a.url, state: 'kept' as const, addedAt: a.addedAt })),
    });
    render(Page);
    await openFold();
    await waitFor(() => expect(screen.getByTestId('check-progress')).toBeTruthy());
    expect(screen.getByTestId('kept-list').querySelector('tr[data-address="http://wiki.lan"]')?.textContent).toContain('Being checked…');
  });

  it('when the check ends, the list is read again', async () => {
    m.getFileSites
      .mockResolvedValueOnce(emptyView({ count: 12, check: { state: 'running', scanId: 'chk2', since: '2026-11-20T11:00:00Z' }, checkRunning: true }))
      .mockResolvedValue(rememberedView());
    m.getScan.mockResolvedValue({ scan: { id: 'chk2', state: 'complete', cidr: 'from-file', intensity: 'file', createdAt: '', progressTotal: 12, progressDone: 12 }, results: [] });
    render(Page);
    await waitFor(() => expect(m.getFileSites).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByTestId('check-progress')).toBeNull());
  });

  it('a running check with no start time says no empty "since"', async () => {
    m.getFileSites.mockResolvedValue(emptyView({ count: 12, check: { state: 'running', scanId: 'chk2' }, checkRunning: true }));
    render(Page);
    await waitFor(() => expect(screen.getByTestId('check-progress')).toBeTruthy());
    expect(pageText()).not.toContain('Checking since');
  });
});
