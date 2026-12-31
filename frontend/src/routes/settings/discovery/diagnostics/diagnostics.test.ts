import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, within, waitFor, fireEvent } from '@testing-library/svelte';
import { writable } from 'svelte/store';

// Settings › Discovery › Diagnostics, phase 3.7b: everything is worked out from the latest scan (the only one HOPS
// keeps) in one answer, GET /api/discovery/scan/diagnostics (the wire's DiagnosticsAnswer).

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/stores/auth.ts', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  getDiagnostics: vi.fn(),
  listDetectors: vi.fn(),
  getHeldPageIcon: vi.fn(),
  createDetector: vi.fn(),
}));

import * as api from '#lib/utils/api.ts';
import type { DiagnosticsAnswer, LatestScan, ShownResult, LeftOut } from '#lib/utils/api.ts';
import { setPage } from '../../../../test/mocks/app/page.svelte';
import Page from './+page.svelte';
import { toast } from '#lib/stores/toast.ts';
import { ROW_NO_ICON, SITE_NO_ICON } from '#lib/settings/discoveryRowTile.ts';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function latest(over: Partial<LatestScan> = {}): LatestScan {
  return {
    source: 'network', ranges: '192.168.1.0/24', intensity: 'light', state: 'complete', startedAt: '2026-11-21T09:00:00Z',
    finishedAt: '2026-11-21T09:05:00Z', progressTotal: 1, progressDone: 1, warningsLost: false, results: [], leftOut: [],
    slowHosts: [], fileEntries: [], fileGroupCounts: {}, warnings: [], icons: [], ...over,
  } as LatestScan;
}

function answer(over: Partial<DiagnosticsAnswer> = {}): DiagnosticsAnswer {
  return { scan: latest(), unidentified: [], summary: [], gatewayLines: [], slowHostLines: [], ...over };
}

function row(id: number, name: string, over: Partial<ShownResult> = {}): ShownResult {
  return {
    id, host: '192.0.2.5', hostName: '', port: 2283, url: 'http://192.0.2.5:2283', detector: 'core/http-fallback',
    confidence: 'low', category: '', name, description: '', icon: '', pageIconUrl: '', httpCode: 200, server: '',
    nameSource: '', fileAddress: '', noSiteName: '', pathWord: false, paths: [], behind: [], choice: 'none',
    edits: {} as ShownResult['edits'], added: false, pageIconHeld: false, certNotValid: false, notRecognised: true, ...over,
  };
}

function left(host: string, port: number, words: string, over: Partial<LeftOut> = {}): LeftOut {
  return { host, hostName: '', port, path: '', reason: 'not-page', words, ...over };
}

beforeEach(() => {
  m.getDiagnostics.mockReset();
  m.listDetectors.mockReset();
  m.getHeldPageIcon.mockReset();
  setPage({ url: new URL('http://localhost/settings/discovery/diagnostics') });
});

describe('Diagnostics: one read of the latest scan', () => {
  it("asks for the latest scan's diagnostics only (no scan of its own, no detectors list)", async () => {
    setPage({ url: new URL('http://localhost/settings/discovery/diagnostics?scan=s2') });
    m.getDiagnostics.mockResolvedValue(answer());
    render(Page);
    await screen.findByTestId('not-listed');
    expect(m.getDiagnostics).toHaveBeenCalledWith();
    expect(m.listDetectors).not.toHaveBeenCalled();
  });

  it("a read that failed is the page's can't-load with Retry, never an empty list or no scan", async () => {
    m.getDiagnostics.mockRejectedValueOnce(new Error("Couldn't load the diagnostics: the database is busy. Reload the page."));
    m.getDiagnostics.mockResolvedValueOnce(answer());
    render(Page);
    expect(await screen.findByText(/Couldn't load the diagnostics: the database is busy/)).toBeInTheDocument();
    expect(screen.queryByTestId('no-scan')).toBeNull();
    expect(screen.queryByText(/Every web page/)).toBeNull();
    expect(screen.queryByTestId('not-listed')).toBeNull();
    screen.getByRole('button', { name: /Retry/ }).click();
    await screen.findByTestId('not-listed');
    expect(m.getDiagnostics).toHaveBeenCalledTimes(2);
  });

  it('no scan: said once, with where to start one, and no section claims all is well', async () => {
    m.getDiagnostics.mockResolvedValue(answer({ scan: undefined }));
    render(Page);
    const none = await screen.findByTestId('no-scan');
    // The words Settings › Discovery says (one wording), with where its buttons are: they aren't on this page.
    expect(none.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      "No scan yet, or you cleared the last one. On Settings › Discovery, click New scan to find what's running on your home network, or Sites from a file to check a list you already have."
    );
    expect(within(none).getByRole('link', { name: 'Settings › Discovery' })).toHaveAttribute('href', '/settings/discovery');
    expect(within(none).getByText('New scan').tagName).toBe('B');
    expect(within(none).getByText('Sites from a file').tagName).toBe('B');
    expect(screen.queryByText(/Every web page/)).toBeNull();
    expect(screen.queryByText(/Nothing was left out/)).toBeNull();
    expect(screen.queryByTestId('gateway')).toBeNull();
  });

  it("what HOPS couldn't check about the scan is said at the top", async () => {
    const why = "HOPS couldn't check whether the latest scan has stopped. Reload the page.";
    m.getDiagnostics.mockResolvedValue(answer({ problems: [why] }));
    render(Page);
    expect((await screen.findByTestId('diagnostics-problem')).textContent).toBe(why);
  });

  it('the lede says it is the latest scan, never "all your scans"', async () => {
    m.getDiagnostics.mockResolvedValue(answer());
    render(Page);
    await screen.findByTestId('not-listed');
    const lede = document.querySelector('.lede')!.textContent!.replace(/\s+/g, ' ');
    expect(lede).toContain('Everything here is from your latest scan or file check, the only one HOPS keeps.');
    expect(document.body.textContent).not.toMatch(/all your scans|past scans|across all scans/);
  });
});

describe('Diagnostics › Detection summary', () => {
  it("names each detector in the server's words, with its counts and the scan it is from; no Last seen", async () => {
    m.getDiagnostics.mockResolvedValue(answer({
      summary: [
        { detector: 'apps/immich', name: 'Immich', count: 2, hosts: 1 },
        { detector: 'apps/gone', name: "A built-in detector this HOPS doesn't have (\"apps/gone\")", count: 1, hosts: 1 },
      ],
    }));
    render(Page);
    const cell = await screen.findByText('Immich');
    const table = cell.closest('table')!;
    expect([...table.querySelectorAll('th')].map((t) => t.textContent)).toEqual(['Detector', 'Detections', 'Devices']);
    expect(within(table).getByText(/A built-in detector this HOPS doesn't have/)).toBeInTheDocument();
    expect(within(table).queryByText('apps/immich')).toBeNull();
    const count = cell.closest('section')!.querySelector('.count')!.textContent!.replace(/\s+/g, ' ').trim();
    expect(count).toMatch(/^From the scan of .+ \(192\.168\.1\.0\/24\)\. 3 total detections across 2 distinct detectors\.$/);
  });

  // Task 7.26: devices that announced themselves and a file's unrecognised sites were made by no detector: they aren't
  // counted as detectors, and don't stand for web pages that matched one.
  it('results no detector made are counted apart, and never said as web pages that matched a detector', async () => {
    const announced = { detector: 'passive/mdns', name: 'No detector: devices that announced themselves', count: 2, hosts: 1, noDetector: true };
    const said = () => screen.getByText(announced.name).closest('section')!.querySelector('.count')!.textContent!.replace(/\s+/g, ' ').trim();
    m.getDiagnostics.mockResolvedValue(answer({ summary: [announced, { detector: 'core/plex', name: 'Plex', count: 1, hosts: 1 }] }));
    const r = render(Page);
    await screen.findByText(announced.name);
    expect(said()).toMatch(/^From the scan of .+\. 1 total detection across 1 distinct detector\. 2 results have no detector\.$/);
    expect(screen.getByTestId('none-unrecognised').textContent).toContain('Every web page in your latest scan matched a detector.');
    r.unmount();

    m.getDiagnostics.mockResolvedValue(answer({ summary: [{ ...announced, count: 1 }] }));
    render(Page);
    await screen.findByText(announced.name);
    expect(said()).toMatch(/^From the scan of .+\)\. 1 result has no detector\.$/);
    expect(screen.getByTestId('none-unrecognised').textContent).toContain('Your latest scan has no web pages in its results, so there is nothing to recognise.');
  });

  it('a finished scan with no web pages says so, and where to look; a running one says not yet', async () => {
    m.getDiagnostics.mockResolvedValue(answer());
    const r = render(Page);
    const none = await screen.findByTestId('no-results');
    expect(none.textContent!.replace(/\s+/g, ' ').trim()).toBe('Your latest scan has no web pages in its results, so no detector matched ' +
      'anything. If you expected some, see what it found on Settings › Discovery.');
    expect(within(none).getByRole('link', { name: 'Settings › Discovery' }).getAttribute('href')).toBe('/settings/discovery');
    expect(screen.queryByText(/No scan yet/)).toBeNull();
    r.unmount();
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ state: 'running' }) }));
    render(Page);
    expect((await screen.findByTestId('no-results')).textContent).toContain("The scan hasn't found any web pages yet.");
  });

  // Task 8.35: a Listen only scan opens no web page, so nothing here says that it found none, whatever its state.
  it('a Listen only scan: it does not look for web pages, and how to do a scan that does', async () => {
    const said = (id: string) => screen.getByTestId(id).textContent!.replace(/\s+/g, ' ').trim();
    const none = "A Listen only scan doesn't look for web pages, so there is nothing to recognise. To find web pages, click New scan on Settings › Discovery and choose Light or Thorough.";
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ intensity: 'passive' }) }));
    let r = render(Page);
    await screen.findByTestId('no-results');
    expect(said('no-results')).toBe("A Listen only scan doesn't look for web pages, so no detector matched anything. To find web pages, click New scan on Settings › Discovery and choose Light or Thorough.");
    expect(said('none-unrecognised')).toBe(none);
    r.unmount();
    for (const state of ['running', 'cancelled', 'failed'] as const) {
      m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ intensity: 'passive', state }) }));
      r = render(Page);
      await screen.findByTestId('no-results');
      expect(said('none-unrecognised')).toBe(none);
      expect(said('no-results')).not.toContain('web pages');
      r.unmount();
    }
  });

  it('a kind of scan this page does not know: a sentence that is true of every kind', async () => {
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ intensity: 'deep' as never }) }));
    render(Page);
    expect((await screen.findByTestId('none-unrecognised')).textContent).toContain('Your latest scan has no web pages in its results, so there is nothing to recognise.');
  });
});

describe("Diagnostics reads the scan's state (review 3.7b M1)", () => {
  const immich = { detector: 'apps/immich', name: 'Immich', count: 2, hosts: 1 };
  const text = () => (document.body.textContent ?? '').replace(/\s+/g, ' ');

  it('a failed scan with nothing found says why it stopped, never "no web pages" or "every web page matched"', async () => {
    const why = 'The scan stopped because HOPS shut down, so it didn\'t finish. To scan again, click New scan on Settings › Discovery';
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ state: 'failed', failure: 'shutdown', failureWords: why }),
      gatewayMissing: "This scan stopped before HOPS saved what it found on this computer's gateway." }));
    render(Page);
    expect((await screen.findByTestId('scan-failed')).textContent).toBe(`${why}.`);
    expect(screen.getByTestId('no-results').textContent).toContain('The scan stopped before it found anything.');
    expect(screen.getByTestId('none-unrecognised').textContent).toContain('The scan stopped before it found any web pages');
    expect(screen.getByTestId('nothing-left-out').textContent!.trim()).toBe('Nothing that answered before it stopped was left out.');
    expect(screen.getByTestId('not-listed').querySelector('.count')!.textContent).toContain("The scan didn't finish");
    expect(text()).not.toMatch(/no web pages|Every web page|Nothing was left out of this scan/);
  });

  it("a scan that ran out of time marks its counts as partway, under the scan's own words", async () => {
    const why = 'The scan stopped after reaching its time limit of 1 hour, so it is incomplete; the results found so far are kept. To give scans more time: Settings › Global settings › Discovery › Longest scan, change it, and click Save; then click New scan on Settings › Discovery';
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ state: 'failed', failure: 'time-limit', failureWords: why }),
      summary: [immich] }));
    render(Page);
    expect((await screen.findByTestId('scan-failed')).textContent).toBe(`${why}.`);
    const count = screen.getByText('Immich').closest('section')!.querySelector('.count')!.textContent!.replace(/\s+/g, ' ').trim();
    expect(count).toMatch(/^From the scan of .+\. The scan didn't finish, so this is only what it found before it stopped\. 2 total detections/);
    expect(screen.getByTestId('none-unrecognised').textContent).toContain(
      "Every web page the scan found before it stopped matched a detector. It didn't finish, so it may have missed some.");
    expect(text()).not.toMatch(/Every web page in your latest scan matched/);
  });

  it('a cancelled scan: none found says so in the scan page\'s words; found ones are marked as partway', async () => {
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ state: 'cancelled' }) }));
    const r = render(Page);
    expect((await screen.findByTestId('no-results')).textContent!.replace(/\s+/g, ' ').trim()).toBe(
      'Scan cancelled before any services were found. To scan again, click New scan on Settings › Discovery.');
    expect(screen.queryByTestId('scan-failed')).toBeNull();
    expect(text()).not.toMatch(/no web pages|Every web page|Nothing was left out of this scan/);
    r.unmount();

    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ state: 'cancelled' }), summary: [immich],
      unidentified: [row(1, 'Photos')] }));
    render(Page);
    const count = (await screen.findByText('Immich')).closest('section')!.querySelector('.count')!.textContent!.replace(/\s+/g, ' ');
    expect(count).toContain('The scan was cancelled before it finished, so this is only what it found before then.');
    expect(screen.getByText(/1 unrecognised service in your latest scan\./).textContent).toContain('cancelled before it finished');
  });

  it("a running scan with nothing yet never says every web page matched; one with some says so far", async () => {
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ state: 'running' }) }));
    const r = render(Page);
    expect((await screen.findByTestId('none-unrecognised')).textContent).toContain("The scan hasn't found any web pages yet.");
    expect(screen.getByTestId('nothing-left-out').textContent!.trim()).toBe('Nothing that answered so far was left out.');
    expect(screen.getByTestId('not-listed').querySelector('.count')!.textContent).toContain('The scan is still running');
    expect(text()).not.toMatch(/Every web page|Nothing was left out of this scan/);
    r.unmount();

    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ state: 'running' }), summary: [immich] }));
    render(Page);
    const count = (await screen.findByText('Immich')).closest('section')!.querySelector('.count')!.textContent!.replace(/\s+/g, ' ');
    expect(count).toContain('The scan is still running, so this is only what it has found so far.');
    expect(screen.getByTestId('none-unrecognised').textContent).toContain('So far, every web page the scan has found matched a detector.');
  });

  it('a finished scan with web pages and none unrecognised still says every web page matched', async () => {
    m.getDiagnostics.mockResolvedValue(answer({ summary: [immich] }));
    render(Page);
    expect((await screen.findByTestId('none-unrecognised')).textContent).toContain('Every web page in your latest scan matched a detector.');
    expect(screen.getByText('Immich').closest('section')!.querySelector('.count')!.textContent).not.toMatch(/only what it/);
  });
});

describe('Diagnostics › Unrecognised services', () => {
  it("a row shows its address, name, web server and answer code, and Create detector seeds from it", async () => {
    m.getDiagnostics.mockResolvedValue(answer({
      unidentified: [row(1, 'Photos', { hostName: 'photos.lan', server: 'nginx', httpCode: 401, nameSource: 'title', category: 'media' })],
    }));
    render(Page);
    const tr = (await screen.findByText('Photos')).closest('tr')!;
    expect(within(tr).getByText('photos.lan')).toBeInTheDocument();
    expect(within(tr).getByText('nginx')).toBeInTheDocument();
    expect(within(tr).getByText('401')).toBeInTheDocument();
    expect(screen.getByText('1 unrecognised service in your latest scan.')).toBeInTheDocument();
    within(tr).getByRole('button', { name: /Create detector/ }).click();
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toBeInTheDocument();
  });

  // Task 7.26: a file's sites no detector knows are listed here too, with Create detector, never "every web page matched".
  it("a file check's site no detector knows is listed, and nothing says every web page matched", async () => {
    m.getDiagnostics.mockResolvedValue(answer({
      scan: latest({ source: 'file', ranges: undefined, intensity: undefined }),
      summary: [{ detector: 'file/site', name: "No detector: sites from your file that HOPS didn't recognise", count: 1, hosts: 1, noDetector: true }],
      unidentified: [row(1, 'Wiki', { host: 'wiki.example.lan', detector: 'file/site', fileAddress: 'https://wiki.example.lan' })],
    }));
    render(Page);
    const tr = (await screen.findByText('Wiki')).closest('tr')!;
    expect(within(tr).getByRole('button', { name: /Create detector/ })).toBeInTheDocument();
    expect(screen.getByText('1 unrecognised service in your latest check.')).toBeInTheDocument();
    expect(screen.queryByText(/Every web page/)).toBeNull();
    expect(screen.queryByTestId('none-unrecognised')).toBeNull();
  });

  it("a row whose site has no icon says so; one whose icon HOPS no longer holds says why; an icon HOPS found is drawn", async () => {
    m.getDiagnostics.mockResolvedValue(answer({
      scan: latest({ icons: [{ ref: 'mdi:printer', name: 'Printer' }] }),
      unidentified: [
        row(1, 'Plain'),
        row(2, 'Own', { pageIconUrl: 'http://192.0.2.5:2283/favicon.ico' }),
        row(3, 'Found', { icon: 'mdi:printer' }),
      ],
    }));
    render(Page);
    const plain = (await screen.findByText('Plain')).closest('tr')!;
    const ph = within(plain).getByRole('img', { name: 'This site has no icon' });
    // Rulebook 33: the HOPS hover card, never a native title.
    expect(ph.getAttribute('title')).toBeNull();
    const own = screen.getByText('Own').closest('tr')!;
    within(own).getByRole('img', {
      name: "This site has an icon of its own, but HOPS no longer has it to show (it keeps them only until it restarts, and only up to a limit). Adding the site fetches its icon again",
    });
    const found = screen.getByText('Found').closest('tr')!;
    // The icon HOPS found is drawn, as the scan's page draws it (no words in its place).
    expect(within(found).getByTestId('row-icon').getAttribute('data-icon')).toBe('mdi:printer');
    expect(within(found).queryByRole('img')).toBeNull();
    expect(within(found).getByTestId('row-icon').querySelector('[data-one-icon="name"]')).not.toBeNull();
    // R1: never a picture from outside HOPS.
    expect(document.querySelector('img')).toBeNull();
  });

  it("the icon cell is the scan page's (review 3.7b N6): one size, No icon said as a dash, no icon found as the placeholder", async () => {
    m.getDiagnostics.mockResolvedValue(answer({
      scan: latest({ icons: [{ ref: 'mdi:printer', name: 'Printer' }] }),
      unidentified: [
        row(1, 'Plain'),
        row(2, 'Chose none', { icon: 'mdi:printer', edits: { icon: 'none', edited: true } as ShownResult['edits'] }),
        row(3, 'Held', { pageIconUrl: 'http://192.0.2.5:2283/favicon.ico', pageIconHeld: true }),
      ],
    }));
    render(Page);
    const none = (await screen.findByText('Chose none')).closest('tr')!;
    const dash = within(none).getByRole('img', { name: ROW_NO_ICON });
    expect(dash.textContent).toBe('—');
    expect(dash.querySelector('svg')).toBeNull();
    const plain = screen.getByText('Plain').closest('tr')!;
    expect(within(plain).getByRole('img', { name: SITE_NO_ICON }).textContent).not.toBe('—');
    const img = within(screen.getByText('Held').closest('tr')!).getByTestId('held-page-icon');
    expect([img.getAttribute('width'), img.getAttribute('height')]).toEqual(['24', '24']);
  });

  it("a row whose icon HOPS holds shows it, sent by HOPS itself; one gone since says so", async () => {
    m.getDiagnostics.mockResolvedValue(answer({
      unidentified: [
        row(7, 'Held', { pageIconUrl: 'http://192.0.2.5:2283/favicon.ico', pageIconHeld: true }),
        row(8, 'Gone since', { pageIconUrl: 'http://192.0.2.6/favicon.ico', pageIconHeld: true }),
      ],
    }));
    render(Page);
    const held = (await screen.findByText('Held')).closest('tr')!;
    const img = within(held).getByTestId('held-page-icon') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe('/api/discovery/scan/results/7/page-icon');
    // R1: no picture's address is the site's.
    for (const i of document.querySelectorAll('img')) expect(i.getAttribute('src')).toMatch(/^\/api\/discovery\/scan\/results\/\d+\/page-icon$/);
    const gone = screen.getByText('Gone since').closest('tr')!;
    within(gone).getByTestId('held-page-icon').dispatchEvent(new Event('error'));
    await within(gone).findByRole('img', { name: "This site has an icon of its own, but HOPS couldn't show it here. Reload the page to try again" });
    expect(within(gone).queryByTestId('held-page-icon')).toBeNull();
    expect(within(held).getByTestId('held-page-icon')).toBeInTheDocument();
  });

  it("Create detector offers the site's own icon HOPS holds, from HOPS", async () => {
    const dataUrl = 'data:image/png;base64,iVBORw0KGgo=';
    m.getHeldPageIcon.mockResolvedValue(dataUrl);
    m.getDiagnostics.mockResolvedValue(answer({ unidentified: [row(7, 'Held', { pageIconUrl: 'http://192.0.2.5/favicon.ico', pageIconHeld: true })] }));
    render(Page);
    const tr = (await screen.findByText('Held')).closest('tr')!;
    within(tr).getByRole('button', { name: /Create detector/ }).click();
    const dialog = await screen.findByRole('dialog');
    expect(m.getHeldPageIcon).toHaveBeenCalledWith(7);
    expect(within(dialog).getByTestId('found-icon-note')).toBeInTheDocument();
    expect(dialog.querySelector(`img[src="${dataUrl}"]`)).not.toBeNull();
    expect(within(dialog).queryByTestId('found-icon-not-offered')).toBeNull();
  });

  it("Create detector says why the site's own icon isn't offered: not held, or gone since the page was read", async () => {
    m.getHeldPageIcon.mockRejectedValue(new Error("HOPS no longer has this site's icon to show. It keeps a site's icon only from the latest scan, until HOPS restarts, and only up to a limit. Adding the site to a dashboard fetches its icon from the site again."));
    m.getDiagnostics.mockResolvedValue(answer({
      unidentified: [
        row(7, 'Gone since', { pageIconUrl: 'http://192.0.2.5/favicon.ico', pageIconHeld: true }),
        row(8, 'Not held', { pageIconUrl: 'http://192.0.2.6/favicon.ico' }),
        row(9, 'No icon'),
      ],
    }));
    render(Page);
    const offered = async (name: string) => {
      within((await screen.findByText(name)).closest('tr')!).getByRole('button', { name: /Create detector/ }).click();
      const dialog = await screen.findByRole('dialog');
      expect(within(dialog).queryByTestId('found-icon-note')).toBeNull();
      const note = within(dialog).queryByTestId('found-icon-not-offered')?.textContent?.trim() ?? '';
      within(dialog).getByRole('button', { name: /Cancel/ }).click();
      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
      return note;
    };
    expect(await offered('Gone since')).toBe(
      "HOPS no longer has this site's icon to show. It keeps a site's icon only from the latest scan, until HOPS restarts, and only up to a limit. " +
        'Adding the site to a dashboard fetches its icon from the site again. To give the detector an icon, click Choose an icon.'
    );
    expect(await offered('Not held')).toBe(
      "This site has an icon of its own, but HOPS no longer has it to show (it keeps them only until it restarts, and only up to a limit). " +
        'Adding the site fetches its icon again. To give the detector an icon, click Choose an icon.'
    );
    expect(await offered('No icon')).toBe('');
    expect(m.getHeldPageIcon).toHaveBeenCalledTimes(1);
  });
});

describe('Diagnostics › Create detector', () => {
  // Task 9.32 (A32-5): as on the Detectors page, a refused save says why inside the form, which stays open.
  it('a save HOPS refuses says why in the form, which stays open with what is typed', async () => {
    m.createDetector.mockReset().mockRejectedValueOnce(new Error('Not saved: HOPS refused this detector.')).mockResolvedValueOnce({ ref: 'yours-1' });
    const said = vi.spyOn(toast, 'error');
    const done = vi.spyOn(toast, 'success');
    m.getDiagnostics.mockResolvedValue(answer({ unidentified: [row(1, 'Paperless')] }));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Create detector/ }));
    const dlg = await screen.findByRole('dialog');
    await fireEvent.input(within(dlg).getByLabelText(/Page text patterns/), { target: { value: 'paperless-ngx' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: /^Create/ }));
    expect(await within(dlg).findByText('Not saved: HOPS refused this detector.')).toBeInTheDocument();
    expect((within(dlg).getByLabelText(/Page text patterns/) as HTMLTextAreaElement).value).toBe('paperless-ngx');
    expect(said).not.toHaveBeenCalled();
    await fireEvent.click(within(dlg).getByRole('button', { name: /^Create/ }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(done).toHaveBeenCalledTimes(1);
    said.mockRestore();
    done.mockRestore();
  });
});

describe('Diagnostics › Not listed (Task 114)', () => {
  it("folded with a count; opened, each shows its address, name and HOPS's words", async () => {
    m.getDiagnostics.mockResolvedValue(answer({
      scan: latest({
        leftOut: [
          left('192.168.1.11', 8000, 'Answered, but not with a web page (405 Method Not Allowed)'),
          left('192.0.2.7', 9100, 'Answered with data, not a web page', { hostName: 'printer.lan' }),
          left('192.0.2.8', 443, 'Answered with data, not a web page', { hostName: 'proxy.lan' }),
        ],
      }),
    }));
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
    expect(within(within(details).getByText('192.0.2.7').closest('tr')!).getByText('printer.lan')).toBeInTheDocument();
  });

  it('opened at #not-listed, the section starts open', async () => {
    setPage({ url: new URL('http://localhost/settings/discovery/diagnostics#not-listed') });
    Element.prototype.scrollIntoView = vi.fn();
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ leftOut: [left('192.168.1.11', 8000, 'x')] }) }));
    render(Page);
    const details = (await screen.findByTestId('not-listed')) as HTMLDetailsElement;
    await waitFor(() => expect(details.open).toBe(true));
  });

  it('none left out of this scan says so', async () => {
    m.getDiagnostics.mockResolvedValue(answer());
    render(Page);
    const details = await screen.findByTestId('not-listed');
    expect(within(details).getByRole('heading', { name: 'Not listed (0)' })).toBeInTheDocument();
    // Task 9.32 (A32-10): never that everything that answered was a web page: a Listen only scan opens none.
    expect(within(details).getByTestId('nothing-left-out').textContent?.trim()).toBe('No address was left out of this scan.');
  });

  // Task 7.26: only a network scan fills this list. A file check's left-out addresses are with its results, so this
  // list says that, whatever the check's state, and never that nothing was left out.
  it('a file check: says the list is for network scans and where its own addresses are, never "nothing left out"', async () => {
    for (const state of ['complete', 'running', 'cancelled', 'failed'] as const) {
      m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ source: 'file', ranges: undefined, intensity: undefined, state,
        fileGroupCounts: { 'not-page': 2, 'not-checked': 1 } }) }));
      const { unmount } = render(Page);
      const details = await screen.findByTestId('not-listed');
      const said = (details.textContent ?? '').replace(/\s+/g, ' ').trim();
      expect(said, state).toBe('Not listed This list is only for network scans. A check of your file lists the addresses that ' +
        "didn't become results on Settings › Discovery, in groups that say why.");
      expect(within(details).getByRole('link', { name: 'Settings › Discovery' }).getAttribute('href')).toBe('/settings/discovery');
      expect(screen.queryByTestId('nothing-left-out'), state).toBeNull();
      unmount();
    }
  });

  it('the lede says Not listed is for a network scan', async () => {
    m.getDiagnostics.mockResolvedValue(answer());
    render(Page);
    await screen.findByTestId('not-listed');
    expect(document.querySelector('.lede')!.textContent!.replace(/\s+/g, ' ')).toContain(
      "Not listed shows the addresses that answered a network scan but aren't web pages you can open, and why");
  });
});

describe("Diagnostics › This computer's gateway (Task 116)", () => {
  const lines = [
    "This computer's gateway is 192.168.1.1 (router.example.lan), which is usually your router.",
    'Ports that answered: 80 and 443. Each web page is in the results; anything else is under Not listed, with why.',
  ];

  it("shows the scan's gateway lines, and the gateway's Not listed rows carry the router note", async () => {
    m.getDiagnostics.mockResolvedValue(answer({
      gatewayLines: lines,
      scan: latest({
        leftOut: [
          left('192.168.1.1', 8080, 'Answered with data, not a web page', { gatewayNote: "Your router (this computer's gateway)" }),
          left('192.0.2.9', 22, "The port is open, but it didn't answer as a web page"),
        ],
      }),
    }));
    render(Page);
    const section = await screen.findByTestId('gateway');
    expect(within(section).getByRole('heading', { name: "This computer's gateway" })).toBeInTheDocument();
    for (const l of lines) expect(within(section).getByText(l)).toBeInTheDocument();
    expect(within(section).getByText(/From the scan of .*\(192\.168\.1\.0\/24\)/)).toBeInTheDocument();
    const details = screen.getByTestId('not-listed');
    const gwRow = within(details).getByText('192.168.1.1').closest('tr')!;
    expect(within(gwRow).getByTestId('gateway-note')).toHaveTextContent("Your router (this computer's gateway)");
    const other = within(details).getByText('192.0.2.9').closest('tr')!;
    expect(within(other).queryByTestId('gateway-note')).toBeNull();
  });

  it("no record: the server's reason, never \"older versions\"; a running scan says not yet, with no New scan", async () => {
    const why = "HOPS couldn't save what it found on this computer's gateway for this scan. Run the scan again.";
    m.getDiagnostics.mockResolvedValue(answer({ gatewayMissing: why }));
    const r = render(Page);
    const box = await screen.findByTestId('gateway-missing');
    expect(box.textContent).toContain(why);
    expect(box.textContent!.replace(/\s+/g, ' ').trim()).toBe(`${why} To check it, click New scan on Settings › Discovery.`);
    expect(box.textContent).not.toContain('older versions');
    r.unmount();

    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ state: 'running' }),
      gatewayMissing: "This scan hasn't checked this computer's gateway yet. Reload the page in a moment." }));
    render(Page);
    const box2 = await screen.findByTestId('gateway-missing');
    expect(box2.textContent).toContain("hasn't checked this computer's gateway yet");
    expect(box2.textContent).not.toContain('New scan');
  });

  it('a file check has no gateway section', async () => {
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ source: 'file', ranges: undefined, intensity: undefined }) }));
    render(Page);
    await screen.findByTestId('not-listed');
    expect(screen.queryByTestId('gateway')).toBeNull();
  });
});

describe('Diagnostics › Ran out of time (Task 119)', () => {
  const qnap = [
    '192.168.1.13 (qnap.lan): HOPS ran out of time before every app check had run, so an app here may be listed under a general name.',
    'Port 8080 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.',
  ];
  const web = ['192.168.1.20: Port 80 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.'];

  it("shows each slow machine's lines, from the latest scan", async () => {
    m.getDiagnostics.mockResolvedValue(answer({ slowHostLines: [{ host: '192.168.1.13', lines: qnap }, { host: '192.168.1.20', lines: web }] }));
    render(Page);
    const section = await screen.findByTestId('out-of-time');
    expect(within(section).getByRole('heading', { name: 'Ran out of time or stopped answering' })).toBeInTheDocument();
    expect(within(section).getAllByTestId('slow-host')).toHaveLength(2);
    for (const l of [...qnap, ...web]) expect(within(section).getByText(l)).toBeInTheDocument();
    expect(within(section).getByText(/From the scan of .*\(192\.168\.1\.0\/24\)/)).toBeInTheDocument();
  });

  it('no slow machines: no section', async () => {
    m.getDiagnostics.mockResolvedValue(answer());
    render(Page);
    await screen.findByTestId('not-listed');
    expect(screen.queryByTestId('out-of-time')).toBeNull();
  });
});

describe('Diagnostics › Addresses from your file (Task 142)', () => {
  it("points to the check's results, which list every address of the file; a network scan has no such part", async () => {
    m.getDiagnostics.mockResolvedValue(answer({ scan: latest({ source: 'file', ranges: undefined, intensity: undefined }) }));
    const { unmount } = render(Page);
    const sec = await screen.findByTestId('skipped');
    // One name for one idea (review 3.6c list r6, R6-7): what the file's addresses became are "results", as everywhere.
    expect((sec.textContent ?? '').replace(/\s+/g, ' ')).toContain("The check's results on Settings › Discovery list every address of your file: " +
      'the ones that became results, and the rest in groups that say why.');
    expect(within(sec).getByRole('link', { name: 'Settings › Discovery' }).getAttribute('href')).toBe('/settings/discovery');
    unmount();
    m.getDiagnostics.mockResolvedValue(answer());
    render(Page);
    await screen.findByTestId('not-listed');
    expect(screen.queryByTestId('skipped')).toBeNull();
  });
});
