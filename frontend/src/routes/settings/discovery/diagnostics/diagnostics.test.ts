import { describe, it, expect, vi, beforeEach } from 'vitest';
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
  listDetectors: vi.fn(),
}));

import * as api from '$lib/utils/api';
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
  m.listDetectors.mockResolvedValue({ detectors: [{ id: 'apps/immich', name: 'Immich' }] });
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

  it('a row whose icon could not be read says so, never as "no icon"', async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [],
      unidentified: [row('b', 'Broken', { favicon_failed: true })],
    });
    render(Page);
    const tr = (await screen.findByText('Broken')).closest('tr')!;
    expect(within(tr).getByText("This site's icon couldn't be read.")).toBeInTheDocument();
  });

  it('a row whose site has no icon shows the ? icon and no note', async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [row('c', 'Plain', {})] });
    render(Page);
    const tr = (await screen.findByText('Plain')).closest('tr')!;
    expect(within(tr).queryByText(/couldn't be read/)).toBeNull();
    expect(tr.querySelector('td.icon-cell img')).toBeNull();
  });
});

describe('Diagnostics › Not listed (Task 114)', () => {
  const left = (id: string, host: string, port: number, reason: string, hostname = '') => ({
    id, scanId: 's', host, hostname, port, reason, createdAt: '2026-11-21T09:00:00Z',
  });

  it('each address left out shows its address, port and reason', async () => {
    m.getDiagnostics.mockResolvedValue({
      summary: [], unidentified: [],
      leftOut: [
        left('a', '172.16.0.11', 8000, 'Answered, but not with a web page (405 Method Not Allowed)'),
        left('b', '192.0.2.7', 9100, 'Answered with data, not a web page', 'printer.lan'),
      ],
    });
    render(Page);
    const section = (await screen.findByRole('heading', { name: 'Not listed' })).closest('section')!;
    expect(within(section).getByText(/2 addresses answered, but not with a web page you can open/)).toBeInTheDocument();
    const tr = within(section).getByText('172.16.0.11').closest('tr')!;
    expect(within(tr).getByText('8000')).toBeInTheDocument();
    expect(within(tr).getByText('Answered, but not with a web page (405 Method Not Allowed)')).toBeInTheDocument();
    const tr2 = within(section).getByText('192.0.2.7').closest('tr')!;
    expect(within(tr2).getByText('printer.lan')).toBeInTheDocument();
    expect(within(tr2).getByText('Answered with data, not a web page')).toBeInTheDocument();
  });

  it('none left out says so', async () => {
    m.getDiagnostics.mockResolvedValue({ summary: [], unidentified: [], leftOut: [] });
    render(Page);
    const section = (await screen.findByRole('heading', { name: 'Not listed' })).closest('section')!;
    expect(within(section).getByText(/No addresses left out yet/)).toBeInTheDocument();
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
    expect(within(section).queryByText(/No addresses left out yet/)).toBeNull();
  });

  it("a summary that couldn't be read is said, never as no scans", async () => {
    m.getDiagnostics.mockResolvedValue({ unidentified: [], leftOut: [], summaryError: "Couldn't count the detections: busy. Reload the page." });
    render(Page);
    expect(await screen.findByText(/Couldn't count the detections: busy/)).toBeInTheDocument();
    expect(screen.queryByText(/No scan results yet/)).toBeNull();
  });
});
