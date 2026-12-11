import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, within, waitFor } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getDiagnostics: vi.fn(),
  listDetectors: vi.fn(),
}));

import * as api from '$lib/utils/api';
import { page } from '$app/state';
// The test stand-in's page (a plain object): its url is swapped per test.
const statePage = page as unknown as { url: URL };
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
  m.listDetectors.mockReset();
  m.listDetectors.mockResolvedValue({ detectors: [{ ref: 'apps/immich', name: 'Immich' }], icons: [] });
});

describe('Diagnostics › Detection summary', () => {
  it("names each detector (the id only as a tooltip), and says when the names couldn't be read (PW3-06)", async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [{ detectorId: 'apps/immich', count: 2, distinctHosts: 1, lastSeen: '' }, { detectorId: 'apps/gone', count: 1, distinctHosts: 1, lastSeen: '' }],
      unidentified: [],
    });
    render(Page);
    const cell = await screen.findByText('Immich');
    expect(cell.closest('td')?.getAttribute('title')).toBe('apps/immich');
    expect(screen.getByText('apps/gone')).toBeInTheDocument();
  });

  it("names that couldn't be read are said, never quietly replaced", async () => {
    m.listDetectors.mockRejectedValue(new Error('database is locked'));
    m.getDiagnostics.mockResolvedValue({ summary: [{ detectorId: 'apps/immich', count: 2, distinctHosts: 1, lastSeen: '' }], unidentified: [] });
    render(Page);
    expect(await screen.findByText(/Couldn't load the detectors' names, so their ids are shown: database is locked/)).toBeInTheDocument();
  });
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

  it('a row whose site has no icon shows the ? icon, which says so on hover and to a screen reader, and no note (Task 114)', async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [row('c', 'Plain', {}), row('b', 'Old', { favicon_failed: true })] });
    render(Page);
    for (const name of ['Plain', 'Old']) {
      const tr = (await screen.findByText(name)).closest('tr')!;
      expect(within(tr).queryByText(/couldn't be read/)).toBeNull();
      expect(tr.querySelector('td.icon-cell img')).toBeNull();
      const ph = within(tr).getByRole('img', { name: 'This site has no icon' });
      // Rulebook 33: the HOPS hover card, never a native title.
      expect(ph.getAttribute('title')).toBeNull();
    }
  });
});

describe('Diagnostics › Not listed (Task 114)', () => {
  const left = (id: string, host: string, port: number, reason: string, hostname = '', url = '') => ({
    id, scanId: 's', host, hostname, port, url, reason, createdAt: '2026-11-21T09:00:00Z',
  });
  const scan = { id: 's2', createdAt: '2026-11-21T09:00:00Z', cidr: '192.168.1.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 };

  beforeEach(() => {
    statePage.url = new URL('http://localhost/settings/discovery/diagnostics');
  });

  it("one scan's addresses left out: folded with a count; opened, each shows its address, port, path and reason", async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [], unidentified: [], leftOutScan: scan,
      leftOut: [
        left('a', '192.168.1.11', 8000, 'Answered, but not with a web page (405 Method Not Allowed)'),
        left('b', '192.0.2.7', 9100, 'Answered with data, not a web page', 'printer.lan'),
        left('c', '192.0.2.8', 443, 'Answered with data, not a web page', 'proxy.lan', 'https://proxy.lan/api/'),
      ],
    });
    render(Page);
    const details = (await screen.findByTestId('not-listed')) as HTMLDetailsElement;
    expect(details.open).toBe(false);
    expect(within(details).getByRole('heading', { name: 'Not listed (3)' })).toBeInTheDocument();
    details.querySelector('summary')!.click();
    await waitFor(() => expect(details.open).toBe(true));
    expect(within(details).getByText(/From the scan of .*\(192\.168\.1\.0\/24\)/)).toBeInTheDocument();
    expect(within(details).getByText(/3 addresses answered, but not with a web page you can open/)).toBeInTheDocument();
    const tr = within(details).getByText('192.168.1.11').closest('tr')!;
    expect(within(tr).getByText('8000')).toBeInTheDocument();
    expect(within(tr).getByText('Answered, but not with a web page (405 Method Not Allowed)')).toBeInTheDocument();
    const tr2 = within(details).getByText('192.0.2.7').closest('tr')!;
    expect(within(tr2).getByText('printer.lan')).toBeInTheDocument();
    const tr3 = within(details).getByText('192.0.2.8').closest('tr')!;
    expect(within(tr3).getByText('/api/')).toBeInTheDocument();
    expect(m.getDiagnostics).toHaveBeenCalledWith(undefined);
  });

  it('opened from a scan\'s link: that scan is asked for, and the section starts open', async () => {
    statePage.url = new URL('http://localhost/settings/discovery/diagnostics?scan=s2#not-listed');
    Element.prototype.scrollIntoView = vi.fn();
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOutScan: scan, leftOut: [left('a', '192.168.1.11', 8000, 'x')] });
    render(Page);
    const details = (await screen.findByTestId('not-listed')) as HTMLDetailsElement;
    expect(m.getDiagnostics).toHaveBeenCalledWith('s2');
    await waitFor(() => expect(details.open).toBe(true));
  });

  it('none left out of this scan says so', async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOutScan: scan, leftOut: [] });
    render(Page);
    const details = await screen.findByTestId('not-listed');
    expect(within(details).getByRole('heading', { name: 'Not listed (0)' })).toBeInTheDocument();
    expect(within(details).getByText(/Nothing was left out of this scan/)).toBeInTheDocument();
  });

  it("a list that couldn't be read is said with Retry, never as none", async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [], unidentified: [],
      leftOutError: "Couldn't load the addresses that weren't listed: the database is busy. Reload the page.",
    });
    render(Page);
    const section = (await screen.findByRole('heading', { name: 'Not listed' })).closest('section')!;
    expect(within(section).getByText(/Couldn't load the addresses that weren't listed: the database is busy/)).toBeInTheDocument();
    expect(within(section).getByRole('button', { name: /Retry/ })).toBeInTheDocument();
    expect(within(section).queryByText(/Nothing was left out/)).toBeNull();
  });

  it("a summary that couldn't be read is said, never as no scans", async () => {
    m.getDiagnostics.mockResolvedValue({ unidentified: [], leftOut: [], summaryError: "Couldn't count the detections: busy. Reload the page." });
    render(Page);
    expect(await screen.findByText(/Couldn't count the detections: busy/)).toBeInTheDocument();
    expect(screen.queryByText(/No scan results yet/)).toBeNull();
  });
});

describe("Diagnostics › This computer's gateway (Task 116)", () => {
  const scan = { id: 's3', createdAt: '2026-11-21T09:00:00Z', cidr: '192.0.2.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 };
  const lines = [
    "This computer's gateway is 192.168.1.1 (router.example.lan), which is usually your router.",
    'Ports that answered: 80 and 443. Each web page is in the results; anything else is under Not listed, with why.',
  ];

  beforeEach(() => {
    statePage.url = new URL('http://localhost/settings/discovery/diagnostics');
  });

  it("shows the scan's gateway lines, and the gateway's Not listed rows carry the router note", async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [], unidentified: [], leftOutScan: scan,
      gateway: { address: '192.168.1.1', kind: 'router', state: 'checked', inRange: false, answered: [80, 443], lines, note: 'Your router (this computer\'s gateway)' },
      leftOut: [
        { id: 'a', scanId: 's3', host: '192.168.1.1', port: 8080, reason: 'Answered with data, not a web page', createdAt: '', gatewayNote: "Your router (this computer's gateway)" },
        { id: 'b', scanId: 's3', host: '192.0.2.9', port: 22, reason: "The port is open, but it didn't answer as a web page", createdAt: '' },
      ],
    });
    render(Page);
    const section = await screen.findByTestId('gateway');
    expect(within(section).getByRole('heading', { name: "This computer's gateway" })).toBeInTheDocument();
    for (const l of lines) expect(within(section).getByText(l)).toBeInTheDocument();
    const details = screen.getByTestId('not-listed');
    const gwRow = within(details).getByText('192.168.1.1').closest('tr')!;
    expect(within(gwRow).getByTestId('gateway-note')).toHaveTextContent("Your router (this computer's gateway)");
    const other = within(details).getByText('192.0.2.9').closest('tr')!;
    expect(within(other).queryByTestId('gateway-note')).toBeNull();
  });

  it("a gateway that wasn't found is said", async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [], unidentified: [], leftOutScan: scan, leftOut: [],
      gateway: { state: 'not-found', inRange: false, answered: [], lines: ["HOPS couldn't find this computer's gateway.", 'HOPS can\'t look up the gateway on this kind of computer.'] },
    });
    render(Page);
    const section = await screen.findByTestId('gateway');
    expect(within(section).getByText("HOPS couldn't find this computer's gateway.")).toBeInTheDocument();
  });

  it("a scan from an older version says it didn't check; an unreadable record is said with Retry; a file check has no section", async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOutScan: scan, leftOut: [] });
    const { unmount } = render(Page);
    expect(await screen.findByText(/This scan didn't check this computer's gateway/)).toBeInTheDocument();
    unmount();

    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOutScan: scan, leftOut: [], gatewayError: "Couldn't load what HOPS found on this computer's gateway: busy. Reload the page." });
    const r2 = render(Page);
    const section = await screen.findByTestId('gateway');
    expect(within(section).getByText(/Couldn't load what HOPS found on this computer's gateway: busy/)).toBeInTheDocument();
    expect(within(section).getByRole('button', { name: /Retry/ })).toBeInTheDocument();
    r2.unmount();

    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOutScan: { ...scan, intensity: 'file', cidr: 'from-file' }, leftOut: [] });
    render(Page);
    await screen.findByTestId('not-listed');
    expect(screen.queryByTestId('gateway')).toBeNull();
  });
});

describe("Diagnostics › This computer's gateway: why a newer scan has none (Task 161, M4)", () => {
  const scan = { id: 's5', createdAt: '2026-11-24T09:00:00Z', cidr: '192.0.2.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 };
  beforeEach(() => {
    statePage.url = new URL('http://localhost/settings/discovery/diagnostics');
  });
  it("says the server's reason (a save that failed), never \"older versions\"", async () => {
    const why = "HOPS couldn't save what it found on this computer's gateway for this scan. Run the scan again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).";
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOutScan: scan, leftOut: [], gatewayMissing: why });
    render(Page);
    const box = await screen.findByTestId('gateway-missing');
    expect(box.textContent).toContain(why);
    expect(box.textContent).not.toContain('older versions');
  });
  it('a running scan says not yet, with no "Start a New scan"', async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOutScan: { ...scan, state: 'running' }, leftOut: [],
      gatewayMissing: "This scan hasn't checked this computer's gateway yet. Reload the page in a moment." });
    render(Page);
    const box = await screen.findByTestId('gateway-missing');
    expect(box.textContent).toContain("hasn't checked this computer's gateway yet");
    expect(box.textContent).not.toContain('New scan');
  });
});

describe('Diagnostics › Ran out of time (Task 119)', () => {
  const scan = { id: 's4', createdAt: '2026-11-22T09:00:00Z', cidr: '192.168.1.0/24', intensity: 'light', state: 'complete', progressTotal: 1, progressDone: 1 };
  const qnap = [
    '192.168.1.13 (qnap.lan): HOPS ran out of time before every app check had run, so an app here may be listed under a general name.',
    'Port 8080 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.',
  ];
  const web = ['192.168.1.20: Port 80 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.'];

  beforeEach(() => {
    statePage.url = new URL('http://localhost/settings/discovery/diagnostics');
  });

  it("shows each slow machine's lines, from the same scan as Not listed", async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [], unidentified: [], leftOutScan: scan, leftOut: [],
      slowHosts: [
        { host: '192.168.1.13', hostname: 'qnap.lan', outOfTime: true, beforePorts: false, stoppedPorts: [8080], lines: qnap },
        { host: '192.168.1.20', outOfTime: false, beforePorts: false, stoppedPorts: [80], lines: web },
      ],
    });
    render(Page);
    const section = await screen.findByTestId('out-of-time');
    expect(within(section).getByRole('heading', { name: 'Ran out of time or stopped answering' })).toBeInTheDocument();
    expect(within(section).getAllByTestId('slow-host')).toHaveLength(2);
    for (const l of [...qnap, ...web]) expect(within(section).getByText(l)).toBeInTheDocument();
    expect(within(section).getByText(/From the scan of .*\(192\.168\.1\.0\/24\)/)).toBeInTheDocument();
  });

  it("no slow machines: no section; unreadable: said with Retry, never as none", async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOutScan: scan, leftOut: [], slowHosts: [] });
    const { unmount } = render(Page);
    await screen.findByTestId('not-listed');
    expect(screen.queryByTestId('out-of-time')).toBeNull();
    unmount();

    m.getDiagnostics.mockResolvedValue({
      summary: [], unidentified: [], leftOutScan: scan, leftOut: [],
      slowHostsError: "Couldn't load the machines HOPS ran out of time on: busy. Reload the page.",
    });
    render(Page);
    const section = await screen.findByTestId('out-of-time');
    expect(within(section).getByText(/Couldn't load the machines HOPS ran out of time on: busy/)).toBeInTheDocument();
    expect(within(section).getByRole('button', { name: /Retry/ })).toBeInTheDocument();
  });
});

describe('Diagnostics › Addresses from your file (Task 142)', () => {
  const check = { id: 'c1', createdAt: '2026-11-20T10:00:00Z', cidr: 'from-file', intensity: 'file', label: 'From your file', state: 'complete', progressTotal: 1, progressDone: 1 };
  const base = { summary: [], unidentified: [], leftOutScan: check, leftOut: [] };

  it("points to the check's results, which list every address of the file; a network scan has no such part", async () => {
    m.getDiagnostics.mockResolvedValue(base);
    const { unmount } = render(Page);
    const sec = await screen.findByTestId('skipped');
    // One name for one idea (review 3.6c list r6, R6-7): what the file's addresses became are "results", as everywhere.
    expect((sec.textContent ?? '').replace(/\s+/g, ' ')).toContain("The check's results list every address of your file: " +
      'the ones that became results, and the rest in groups that say why.');
    expect(within(sec).getByRole('link', { name: "check's results" }).getAttribute('href')).toBe('/settings/discovery/c1');
    unmount();
    m.getDiagnostics.mockResolvedValue({ ...base, leftOutScan: { ...check, intensity: 'light', cidr: '192.168.1.0/24' } });
    render(Page);
    await screen.findByTestId('not-listed');
    expect(screen.queryByTestId('skipped')).toBeNull();
  });
});
