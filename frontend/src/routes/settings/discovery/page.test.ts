import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { onTab } from '../../../test/wireShape';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, waitFor, fireEvent, screen, within } from '@testing-library/svelte';
import { writable } from 'svelte/store';

// Settings › Discovery (phase 3.7c): HOPS keeps one scan, the latest, and Settings › Discovery shows it itself (an old
// scan's address goes here: [id]/redirect.test.ts). Every read is the whole scan (GET /api/discovery/scan); each change
// is one call on the latest scan's routes.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/stores/auth.ts', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('#lib/stores/confirmModal.ts', () => ({ confirm: vi.fn(async () => true) }));
// Locate on a row's "Already a tile" list is the shared reveal (Task 146).
vi.mock('#lib/utils/showIt.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/showIt.ts')),
  showOnDashboard: vi.fn(),
}));
// The dashboards are read by the test itself (setLayout): Already on your dashboards (Task 142, 146) reads them.
vi.mock('#lib/stores/config.ts', async () => ({
  ...(await vi.importActual<object>('#lib/stores/config.ts')),
  loadConfig: vi.fn(async () => {}),
}));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  getDiscoveryCategories: vi.fn(),
  getLatestScan: vi.fn(),
  setResult: vi.fn(),
  addResults: vi.fn(),
  cancelLatestScan: vi.fn(),
  clearScan: vi.fn(),
  startScan: vi.fn(),
  lookupAddress: vi.fn(),
  createDetector: vi.fn(),
}));

import * as api from '#lib/utils/api.ts';
import type { LatestScan, ShownResult, Edits, ScanAnswer } from '#lib/utils/api.ts';
import { categoryList } from '../../../test/discoveryCategoryFixture';
import { latestScan, scanAnswer, shownResult, noEdits } from '../../../test/latestScanFixture';
import { toast } from '#lib/stores/toast.ts';
import { HopsUnreachableError } from '#lib/utils/errors.ts';
import { goto } from '$app/navigation';
import { confirm } from '#lib/stores/confirmModal.ts';
import Page from './+page.svelte';
import { config, configError, otherDashboards } from '#lib/stores/config.ts';
import { showOnDashboard } from '#lib/utils/showIt.ts';
import type { TreeConfig } from '#lib/types/layout.ts';
import { SITE_NO_ICON, SITE_ICON_NOT_HELD, SITE_ICON_NOT_LOADED, ROW_NO_ICON } from '#lib/settings/discoveryRowTile.ts';

/** The dashboards the page reads (whole, as loadConfig leaves them). */
function setLayout(dashboards: unknown[] = []) {
  config.set({ dashboards } as unknown as TreeConfig);
  configError.set(null);
  otherDashboards.set('ready');
}

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

const RESULT_GONE =
  "That result is no longer in the latest scan (a new scan or Clear replaced it), so your change wasn't saved. The page now shows the latest scan.";

/** One row as the server sends it: svc-<id> at `url`, high confidence, Other. */
function result(id: number, url: string, over: Partial<ShownResult> = {}): ShownResult {
  return shownResult(id, { url, detector: 'x', ...over });
}

/** The rows the server holds now: setResult answers with the row as changed (the server's answer). */
let held: ShownResult[] = [];
function serve(scan: LatestScan, over: Partial<ScanAnswer> = {}) {
  held = scan.results;
  m.getLatestScan.mockResolvedValue(scanAnswer(scan, over));
}
function rowAsChanged(id: number, body: { choice?: ShownResult['choice']; category?: string; edits?: Edits }): { result: ShownResult } {
  const r = held.find((x) => x.id === id) ?? result(id, '');
  const next = { ...r, ...(body.choice ? { choice: body.choice } : {}), ...(body.category ? { category: body.category } : {}), ...(body.edits ? { edits: body.edits } : {}) };
  held = held.map((x) => (x.id === id ? next : x));
  return { result: next };
}
const gone = () => api.withHttpStatus(new Error('That result is no longer in the latest scan.'), 404);

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  vi.mocked(goto).mockClear();
  setLayout();
  m.getDiscoveryCategories.mockResolvedValue(categoryList());
  m.setResult.mockImplementation(async (id: number, body: Parameters<typeof rowAsChanged>[1]) => rowAsChanged(id, body));
  serve(latestScan({ results: [result(1, 'javascript:alert(1)'), result(2, 'http://10.0.0.5:80/'), result(3, 'http://')] }));
});

describe('discovery results', () => {
  it('the open icon sits inside the Tile address box: a link for a safe address, disabled for a bad one', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tr').length).toBeGreaterThan(3));
    // Never a link that runs script.
    const links = Array.from(container.querySelectorAll('a.open-link'));
    expect(links.some((a) => (a.getAttribute('href') ?? '').toLowerCase().startsWith('javascript:'))).toBe(false);
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['http://10.0.0.5:80/']);
    expect(links[0].closest('.input-with-icon')?.querySelector('input')).toHaveValue('http://10.0.0.5:80/');
    expect(links[0]).toHaveAttribute('target', '_blank');
    expect(links[0]).toHaveAttribute('aria-label', 'Open svc-2 in a new tab');
    expect(links[0]).toHaveAttribute('title', 'Open this address in a new tab');
    // 'javascript:' is never a link (it gets the Copy icon); 'http://' is no address at all: a disabled icon says why.
    const off = Array.from(container.querySelectorAll<HTMLButtonElement>('button.open-link'));
    expect(off.map((b) => b.disabled)).toEqual([true]);
    expect(off[0]).toHaveAttribute('title', 'Not a web address HOPS can open');
    expect(off[0].closest('.input-with-icon')).not.toBeNull();
  });

  it('the old Open button is gone from the actions line', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tr').length).toBeGreaterThan(3));
    for (const line of Array.from(container.querySelectorAll('.row-actions'))) {
      expect(line.querySelector('a, .open-link')).toBeNull();
      expect(line.textContent).not.toMatch(/\bOpen\b|\bCopy\b/);
    }
  });

  it('a non-web address shows the Copy icon in the box, which copies it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    serve(latestScan({ results: [result(1, 'postgres://10.0.0.5:5432')] }));
    const { container } = render(Page);
    const btn = await screen.findByRole('button', { name: 'Copy the address of svc-1' });
    expect(btn.closest('.input-with-icon')).not.toBeNull();
    expect(container.querySelector('.row-actions')?.contains(btn)).toBe(false);
    await fireEvent.click(btn);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('postgres://10.0.0.5:5432'));
  });

  it('a tick is saved on the row as the row\'s choice, and nothing else', async () => {
    serve(latestScan({ results: [result(1, 'http://10.0.0.5/', { confidence: 'low' })] }));
    const { container } = render(Page);
    const box = await waitFor(() => {
      const b = container.querySelector<HTMLInputElement>('tbody[data-result-id="1"] input[type="checkbox"]');
      expect(b).not.toBeNull();
      return b!;
    });
    await fireEvent.click(box);
    await waitFor(() => expect(m.setResult).toHaveBeenCalledWith(1, { choice: 'ticked' }));
    await fireEvent.click(box);
    await waitFor(() => expect(m.setResult).toHaveBeenLastCalledWith(1, { choice: 'ignored' }));
  });

  // The next visit reads the rows afresh: what the admin ticked or unticked is still so (Task 9.32, A32-1).
  const ticks = (container: HTMLElement) =>
    Object.fromEntries(Array.from(container.querySelectorAll<HTMLInputElement>('tbody[data-result-id] input[type="checkbox"]'))
      .map((b) => [Number(b.closest<HTMLElement>('tbody')!.dataset.resultId), b.checked]));
  const fourRows = () => latestScan({ results: [result(1, 'http://10.0.0.5/'), result(2, 'http://10.0.0.6/'), result(3, 'http://10.0.0.7/', { confidence: 'low' }), result(4, 'http://10.0.0.8/', { added: true })] });
  /** The page left and opened again: it shows the rows the server holds now. */
  async function openAgain(unmount: () => void) {
    unmount();
    serve({ ...fourRows(), results: held });
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result')).toHaveLength(4));
    return container;
  }

  it('a likely row unticked by hand is still unticked on the next visit', async () => {
    serve(fourRows());
    const { container, unmount } = render(Page);
    await waitFor(() => expect(ticks(container)).toEqual({ 1: true, 2: true, 3: false }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick svc-1' }));
    await waitFor(() => expect(m.setResult).toHaveBeenCalledTimes(1));
    expect(ticks(await openAgain(unmount))).toEqual({ 1: false, 2: true, 3: false });
  });

  it('Tick all and Tick all likely matches are kept too; only rows that would come back different are saved', async () => {
    serve(fourRows());
    const { container, unmount } = render(Page);
    await waitFor(() => expect(ticks(container)).toEqual({ 1: true, 2: true, 3: false }));
    const all = screen.getByRole('checkbox', { name: 'Tick all' });
    await fireEvent.click(all);
    await waitFor(() => expect(m.setResult.mock.calls).toEqual([[3, { choice: 'ticked' }]]));
    await fireEvent.click(all);
    await waitFor(() => expect(m.setResult).toHaveBeenCalledTimes(4));
    expect(m.setResult.mock.calls.slice(1)).toEqual([[1, { choice: 'ignored' }], [2, { choice: 'ignored' }], [3, { choice: 'ignored' }]]);
    const again = await openAgain(unmount);
    expect(ticks(again)).toEqual({ 1: false, 2: false, 3: false });
    await fireEvent.click(screen.getByRole('button', { name: 'Tick all likely matches' }));
    await waitFor(() => expect(held.map((r) => r.choice)).toEqual(['ticked', 'ticked', 'ignored', 'none']));
  });

  it("Tick all that HOPS couldn't save says so once, with how many, and the ticks stay on the page", async () => {
    const error = vi.spyOn(toast, 'error');
    serve(fourRows());
    const { container } = render(Page);
    await waitFor(() => expect(ticks(container)).toEqual({ 1: true, 2: true, 3: false }));
    m.setResult.mockRejectedValue(new HopsUnreachableError());
    const all = screen.getByRole('checkbox', { name: 'Tick all' });
    await fireEvent.click(all);
    await waitFor(() => expect(error).toHaveBeenCalledWith("Couldn't save your ticks for 1 result (HOPS couldn't be reached). They stay as you set them only until you leave this page, so add the ones you want before then."));
    await fireEvent.click(all);
    await waitFor(() => expect(error).toHaveBeenLastCalledWith("Couldn't save your ticks for 2 results (HOPS couldn't be reached). They stay as you set them only until you leave this page, so add the ones you want before then."));
    expect(error).toHaveBeenCalledTimes(2);
    expect(ticks(container)).toEqual({ 1: false, 2: false, 3: false });
    error.mockRestore();
  });

  /** HOPS answering each change only when let: the choices sent, in order, and `answer` lets the next `n` through. */
  function heldAnswers() {
    const waiting: (() => void)[] = [];
    m.setResult.mockImplementation((id: number, body: Parameters<typeof rowAsChanged>[1]) =>
      new Promise((res, rej) => waiting.push(() => { try { res(rowAsChanged(id, body)); } catch (e) { rej(e); } })));
    const answer = async (n: number) => {
      for (let i = 0; i < n; i++) {
        await waitFor(() => expect(waiting.length).toBeGreaterThan(0));
        waiting.shift()!();
      }
    };
    const answerAll = async () => {
      for (let quiet = 0; quiet < 3; ) {
        if (waiting.length) { waiting.shift()!(); quiet = 0; } else quiet++;
        await new Promise((r) => setTimeout(r, 0));
      }
    };
    return { answer, answerAll };
  }
  const rowsOf = (n: number, over: Partial<ShownResult>) => latestScan({ results: Array.from({ length: n }, (_, i) => result(i + 1, `http://10.0.1.${i + 1}/`, over)) });

  it.each([
    ['4 results nobody ticked, ticked and unticked at once: HOPS holds none as ticked', 'low', false, 'ticked'],
    ['4 likely results, unticked and ticked at once: HOPS holds none as unticked', 'high', true, 'ignored']
  ] as const)('Tick all clicked again while its ticks are being saved: %s (R32-1)', async (_, confidence, shown, wrong) => {
    serve(rowsOf(4, { confidence }));
    const { answerAll } = heldAnswers();
    const { container } = render(Page);
    const asShown = { 1: shown, 2: shown, 3: shown, 4: shown };
    await waitFor(() => expect(ticks(container)).toEqual(asShown));
    const all = screen.getByRole('checkbox', { name: 'Tick all' });
    await fireEvent.click(all);
    await fireEvent.click(all);
    expect(ticks(container)).toEqual(asShown);
    await answerAll();
    expect(held.map((r) => r.choice)).not.toContain(wrong);
    expect(ticks(container)).toEqual(asShown);
  });

  it('left while Tick all is still saving: the next visit waits for it, and shows the ticks as they were left (R32-2)', async () => {
    serve(rowsOf(6, { confidence: 'high' }));
    m.getLatestScan.mockImplementation(async () => scanAnswer({ ...rowsOf(6, {}), results: held })); // what HOPS holds at each read
    const { answer, answerAll } = heldAnswers();
    const first = render(Page);
    await waitFor(() => expect(Object.values(ticks(first.container))).toEqual(Array(6).fill(true)));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick all' }));
    await answer(2);
    first.unmount();
    const { container } = render(Page);
    await new Promise((r) => setTimeout(r, 20));
    expect(container.querySelectorAll('tbody.result')).toHaveLength(0); // nothing that is about to change is shown
    await answerAll();
    await waitFor(() => expect(container.querySelectorAll('tbody.result')).toHaveLength(6));
    expect(Object.values(ticks(container))).toEqual(Array(6).fill(false));
  });

  it("ticks HOPS couldn't save after the page was left: said in words true on any page (R32-2)", async () => {
    const error = vi.spyOn(toast, 'error');
    serve(rowsOf(4, { confidence: 'low' }));
    const { answer } = heldAnswers();
    const { container, unmount } = render(Page);
    await waitFor(() => expect(Object.values(ticks(container))).toEqual(Array(4).fill(false)));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick all' }));
    await waitFor(() => expect(m.setResult).toHaveBeenCalledTimes(1));
    unmount();
    m.setResult.mockRejectedValue(new HopsUnreachableError());
    await answer(1);
    await waitFor(() => expect(error).toHaveBeenCalledWith("Couldn't save your ticks for 3 results (HOPS couldn't be reached). On Settings › Discovery, check the ticks before you click Add."));
    expect(error).toHaveBeenCalledTimes(1);
    error.mockRestore();
  });

  it.each([
    ['a likely result unticked, then Tick all likely matches', 'high', 'Tick all likely matches', true],
    ['a result ticked, then Tick all likely matches, which unticks it', 'low', 'Tick all likely matches', false]
  ] as const)('a tick given by hand, then changed before HOPS has saved it: %s: HOPS holds it as it is shown (R32-6)', async (_, confidence, button, shown) => {
    serve(rowsOf(1, { confidence }));
    const { answerAll } = heldAnswers();
    const { container, unmount } = render(Page);
    await waitFor(() => expect(ticks(container)).toEqual({ 1: shown }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick svc-1' }));
    expect(ticks(container)).toEqual({ 1: !shown });
    await fireEvent.click(screen.getByRole('button', { name: button }));
    expect(ticks(container)).toEqual({ 1: shown });
    await answerAll();
    expect(held.map((r) => r.choice)).toEqual([shown ? 'ticked' : 'ignored']);
    expect(ticks(container)).toEqual({ 1: shown });
    // The next visit shows the same.
    unmount();
    serve({ ...rowsOf(1, { confidence }), results: held });
    const again = render(Page);
    await waitFor(() => expect(ticks(again.container)).toEqual({ 1: shown }));
  });

  it('a row ticked or ignored before keeps it; an Added row is read-only, never ticked', async () => {
    serve(latestScan({
      results: [
        result(1, 'http://10.0.0.5/', { confidence: 'low', choice: 'ticked' }),
        result(2, 'http://10.0.0.6/', { choice: 'ignored' }),
        result(3, 'http://10.0.0.7/', { host: '10.0.0.7', added: true }),
      ],
    }));
    const { container } = render(Page);
    const box = (id: number) => container.querySelector<HTMLInputElement>(`tbody[data-result-id="${id}"] input[type="checkbox"]`);
    await waitFor(() => expect(box(1)?.checked).toBe(true));
    expect(box(2)?.checked).toBe(false);
    expect(box(3)).toBeNull();
    expect(within(container.querySelector('tbody[data-result-id="3"]') as HTMLElement).getByText('Added')).toBeTruthy();
    expect((screen.getByLabelText(/^Name of the tile for 10\.0\.0\.7/) as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByText('1 already added ·')).toBeTruthy();
  });
});

describe('no scan, and reads that fail', () => {
  it('no scan (never run, or cleared): said, naming the New scan and Sites from a file buttons above (never an empty list)', async () => {
    m.getLatestScan.mockResolvedValue(scanAnswer(null));
    const { container } = render(Page);
    const empty = await screen.findByTestId('no-scan');
    expect(empty.textContent?.replace(/\s+/g, ' ').trim()).toBe("No scan yet, or you cleared the last one. Click New scan to find what's running on your home network, or Sites from a file to check a list you already have.");
    expect(within(empty).getByText('New scan').tagName).toBe('B');
    expect(within(empty).getByText('Sites from a file').tagName).toBe('B');
    expect(within(empty).queryByRole('link')).toBeNull(); // the buttons are on this page
    expect(container.querySelectorAll('tbody.result')).toHaveLength(0);
    expect(container.querySelector('[data-testid="scan-line"]')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull();
  });

  it('a problem HOPS met while reading is said with no scan too, beside the no-scan words', async () => {
    m.getLatestScan.mockResolvedValue(scanAnswer(null, { problems: ["HOPS couldn't check the scan a restart interrupted."] }));
    render(Page);
    expect((await screen.findByText("HOPS couldn't check the scan a restart interrupted.")).getAttribute('role')).toBe('alert');
    expect(screen.getByTestId('no-scan')).toBeTruthy();
  });

  it('a failed first read says why, with Retry, and Retry shows the scan', async () => {
    const good = scanAnswer(latestScan({ results: [result(1, 'http://10.0.0.5/')] }));
    m.getLatestScan.mockReset();
    m.getLatestScan.mockRejectedValueOnce(new Error('HOPS hit an error'));
    m.getLatestScan.mockResolvedValue(good);
    const { container } = render(Page);
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent("Couldn't load the latest scan: HOPS hit an error.");
    expect(container.querySelectorAll('tr')).toHaveLength(0);
    expect(screen.queryByTestId('no-scan')).toBeNull(); // a failed read is never "no scan"
    expect(diagnosticsButton().disabled).toBe(false); // nor a reason to say there is no scan
    const clear = screen.getByRole('button', { name: 'Clear' }) as HTMLButtonElement;
    expect(clear.disabled).toBe(true); // nothing known to clear, and it says why
    expect(clear).toHaveAttribute('title', "HOPS couldn't load the latest scan. Click Retry, then clear it.");
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }));
    await waitFor(() => expect(container.querySelectorAll('tbody.result')).toHaveLength(1));
    expect(container.querySelector('[data-load-error]')).toBeNull();
  });

  it('a problem HOPS met while reading the scan is said, in its words', async () => {
    serve(latestScan({ results: [result(1, 'http://10.0.0.5/')] }), { problems: ["HOPS couldn't read the results' icons, so some rows show no icon."] });
    render(Page);
    expect((await screen.findByText("HOPS couldn't read the results' icons, so some rows show no icon.")).getAttribute('role')).toBe('alert');
  });
});

const headerButtons = () =>
  Array.from(document.querySelectorAll('header.section-header .section-actions button')).map((b) => b.textContent?.trim());
const diagnosticsButton = () => screen.getByRole('button', { name: 'Diagnostics' }) as HTMLButtonElement;
const scanLine = () => document.querySelector<HTMLElement>('[data-testid="scan-line"]');

// E1 (a), 3.7c: the header holds the pages under Discovery, then Clear (the latest scan), then New scan; the
// latest scan's own line, with its own buttons, sits under the intro, above its results. No list of scans, no back link.
describe('Settings › Discovery is the latest scan', () => {
  it('the title is Discovery, with the intro and the honesty note on top, no back link and no list of scans', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result').length).toBe(3));
    expect(container.querySelector('h2.section-title')?.textContent?.trim()).toBe('Discovery');
    expect(container.querySelectorAll('h2')).toHaveLength(1);
    expect(container.querySelector('.back-link')).toBeNull();
    expect(screen.queryByRole('link', { name: /^\W*Discovery$/ })).toBeNull(); // no "‹ Discovery" back link
    expect(container.querySelector('table.scans')).toBeNull();
    expect(screen.queryByRole('button', { name: /^Open the results/ })).toBeNull();
    expect(container.querySelector('p.lede')?.textContent).toMatch(/^\s*Scan your home network for devices and services/);
    // The intro comes first, then the scan's line, then its results.
    const lede = container.querySelector('p.lede')!;
    const line = scanLine()!;
    const table = container.querySelector('table.results')!;
    expect(lede.compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(line.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("the header's buttons in E1's order: Sites from a file, Detectors, Diagnostics, Clear, New scan; each goes to its page", async () => {
    serve(latestScan({ ranges: '192.0.2.0/24' }));
    render(Page);
    await waitFor(() => expect(headerButtons()).toEqual(['Sites from a file', 'Detectors', 'Diagnostics', 'Clear', 'New scan']));
    for (const [name, to] of [['Sites from a file', '/settings/discovery/file'], ['Detectors', '/settings/discovery/detectors'],
      ['Diagnostics', '/settings/discovery/diagnostics'], ['New scan', '/settings/discovery/new']]) {
      await fireEvent.click(screen.getByRole('button', { name }));
      expect(goto).toHaveBeenLastCalledWith(to);
    }
  });

  it("a network scan's line says its addresses, kind and time, with Re-scan and Edit & re-scan beside it, never in the header", async () => {
    serve(latestScan({ ranges: '192.0.2.0/24' }));
    render(Page);
    await waitFor(() => expect(scanLine()).not.toBeNull());
    expect(scanLine()!.querySelector('.sub')?.textContent?.replace(/\s+/g, ' ').trim()).toMatch(/^192\.0\.2\.0\/24 · Light scan · /);
    const own = Array.from(scanLine()!.querySelectorAll('button')).map((b) => b.textContent?.trim());
    expect(own).toEqual(['Re-scan', 'Edit & re-scan']);
  });

  // Task 9.32 (A32-15): the kind in the words New scan, Diagnostics and Help use.
  it('a Listen only scan is called that on its line', async () => {
    serve(latestScan({ ranges: '192.0.2.0/24', intensity: 'passive' }));
    render(Page);
    await waitFor(() => expect(scanLine()?.querySelector('.sub')?.textContent).toMatch(/· Listen only scan ·/));
  });

  // Restored from the old list page's tests (3.7c review S5): its behaviour is on this page now.
  it('counts over 999 use the one number style', async () => {
    serve(latestScan({ ranges: '10.0.0.0/16', state: 'running', progressTotal: 65534, progressDone: 1200, finishedAt: undefined }));
    render(Page);
    const bar = await screen.findByTestId('scan-progress');
    await waitFor(() => expect(bar.textContent).toContain('Scanned 1,200 of 65,534 addresses in 10.0.0.0/16.'));
  });

  it('a Cancel HOPS refuses says why', async () => {
    const error = vi.spyOn(toast, 'error');
    serve(latestScan({ state: 'running', progressTotal: 2, progressDone: 1, finishedAt: undefined }));
    m.cancelLatestScan.mockRejectedValue(new Error('No scan is running.'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Cancel scan' }));
    await waitFor(() => expect(error).toHaveBeenCalledWith("Couldn't cancel the scan: No scan is running."));
    error.mockRestore();
  });

  it('a running scan: Cancel scan on its line, Clear off in the header', async () => {
    serve(latestScan({ state: 'running', progressTotal: 2, progressDone: 1, finishedAt: undefined }));
    render(Page);
    await waitFor(() => expect(scanLine()).not.toBeNull());
    expect(Array.from(scanLine()!.querySelectorAll('button')).map((b) => b.textContent?.trim())).toEqual(['Cancel scan']);
    expect(headerButtons()).toEqual(['Sites from a file', 'Detectors', 'Diagnostics', 'Clear', 'New scan']);
  });

  it('with no scan: Clear and Diagnostics are off, each saying why (hover and screen readers)', async () => {
    m.getLatestScan.mockResolvedValue(scanAnswer(null));
    render(Page);
    await screen.findByTestId('no-scan');
    expect(headerButtons()).toEqual(['Sites from a file', 'Detectors', 'Diagnostics', 'Clear', 'New scan']);
    const why = 'Not available until there is a scan: Diagnostics shows what your latest scan or file check found.';
    expect(diagnosticsButton().disabled).toBe(true);
    expect(diagnosticsButton().closest('[title]')?.getAttribute('title')).toBe(why);
    expect(diagnosticsButton().parentElement?.textContent).toContain(`(${why})`);
    const clear = screen.getByRole('button', { name: 'Clear' }) as HTMLButtonElement;
    expect(clear.disabled).toBe(true);
    expect(clear).toHaveAttribute('title', 'There is no scan or check to clear.');
    expect(clear).toHaveAccessibleDescription('There is no scan or check to clear.');
  });

  it('the intro says HOPS keeps the latest scan or check until another starts or Clear is clicked', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(scanLine()).not.toBeNull());
    const lede = container.querySelector('p.lede')!.textContent!.replace(/\s+/g, ' ');
    expect(lede).toContain('HOPS keeps your latest scan or file check until you start another or click Clear, so you can start one now and pick from it later.');
    expect(lede).not.toContain('Results are kept');
    // The surest results come ticked, so ticking isn't what adds them (Task 8.35): the words of Help.
    const aside = container.querySelector('p.lede-aside')!.textContent!.replace(/\s+/g, ' ');
    expect(aside).toContain("Nothing is added until you click Add … to dashboard. HOPS ticks the results it is surest of: untick any you don't want.");
    expect(aside).not.toContain('until you tick');
  });

  it('with a scan, Diagnostics is on', async () => {
    render(Page);
    await waitFor(() => expect(scanLine()).not.toBeNull());
    expect(diagnosticsButton().disabled).toBe(false);
    expect(diagnosticsButton().closest('[title]')).toBeNull();
  });

  it('an older read that answers late never replaces a newer one', async () => {
    let lateResolve: (v: unknown) => void = () => {};
    const running = latestScan({ state: 'running', progressTotal: 2, progressDone: 1, finishedAt: undefined });
    m.getLatestScan
      .mockResolvedValueOnce(scanAnswer(running))
      .mockImplementationOnce(() => new Promise((r) => { lateResolve = r; })) // the live read, slow
      .mockResolvedValue(scanAnswer({ ...running, state: 'cancelled' }));
    m.cancelLatestScan.mockResolvedValue({ result: 'cancelling' });
    render(Page);
    await screen.findByRole('button', { name: 'Cancel scan' });
    await waitFor(() => expect(m.getLatestScan).toHaveBeenCalledTimes(2), { timeout: 4000 }); // the live read is out
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel scan' }));
    await waitFor(() => expect(screen.queryByTestId('scan-progress')).toBeNull());
    lateResolve(scanAnswer(running));
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByTestId('scan-progress')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Cancel scan' })).toBeNull();
  }, 10000);
});

describe('while the scan runs', () => {
  beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
  afterEach(() => vi.useRealTimers());
  const running = (over: Partial<LatestScan> = {}) => latestScan({ state: 'running', progressTotal: 254, progressDone: 10, finishedAt: undefined, ...over });

  it('reads the whole scan again every 2 seconds, and stops once it has finished', async () => {
    m.getLatestScan
      .mockResolvedValueOnce(scanAnswer(running({ results: [result(1, 'http://10.0.0.5/')] }), { live: { phase: '', progressOf: '', recentHosts: ['10.0.0.9'] } }))
      .mockResolvedValueOnce(scanAnswer(running({ progressDone: 100, results: [result(1, 'http://10.0.0.5/'), result(2, 'http://10.0.0.6/')] })))
      .mockResolvedValue(scanAnswer(latestScan({ progressTotal: 254, progressDone: 254, results: [result(1, 'http://10.0.0.5/'), result(2, 'http://10.0.0.6/')] })));
    const { container } = render(Page);
    await screen.findByTestId('scan-progress');
    expect(screen.getByText('10.0.0.9')).toBeTruthy();
    expect(container.querySelectorAll('tbody.result')).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(2100);
    await waitFor(() => expect(container.querySelectorAll('tbody.result')).toHaveLength(2));
    await vi.advanceTimersByTimeAsync(2100);
    await waitFor(() => expect(screen.queryByTestId('scan-progress')).toBeNull());
    const calls = m.getLatestScan.mock.calls.length;
    await vi.advanceTimersByTimeAsync(10_000);
    expect(m.getLatestScan.mock.calls.length).toBe(calls);
  });

  it('one failed re-read is not said; the second is, over the rows, which stay on show as possibly out of date', async () => {
    m.getLatestScan
      .mockResolvedValueOnce(scanAnswer(running({ results: [result(1, 'http://10.0.0.5/')] })))
      .mockRejectedValueOnce(new Error('HOPS is not answering'))
      .mockRejectedValueOnce(new Error('HOPS is not answering'))
      .mockResolvedValue(scanAnswer(running({ results: [result(1, 'http://10.0.0.5/')] })));
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result')).toHaveLength(1));
    await vi.advanceTimersByTimeAsync(2100);
    await waitFor(() => expect(m.getLatestScan).toHaveBeenCalledTimes(2));
    expect(container.querySelector('[data-load-error]')).toBeNull();
    await vi.advanceTimersByTimeAsync(4100);
    await waitFor(() => expect(m.getLatestScan).toHaveBeenCalledTimes(3));
    const err = await waitFor(() => {
      const e = container.querySelector<HTMLElement>('[data-load-error]');
      expect(e).not.toBeNull();
      return e!;
    });
    expect(err.textContent).toContain("Couldn't load this scan: HOPS is not answering.");
    expect(err.textContent).toContain('What is shown below was loaded earlier and may be out of date.');
    expect(container.querySelectorAll('tbody.result')).toHaveLength(1);
    // It keeps trying by itself; the next good read clears the error.
    await vi.advanceTimersByTimeAsync(8100);
    await waitFor(() => expect(container.querySelector('[data-load-error]')).toBeNull());
  });

  it('what is typed in a row is kept through the re-reads; a new scan starts its rows afresh', async () => {
    m.getLatestScan.mockResolvedValue(scanAnswer(running({ results: [result(1, 'http://10.0.0.5/')] })));
    render(Page);
    const name = (await screen.findByLabelText(/^Name of the tile for /)) as HTMLInputElement;
    await fireEvent.input(name, { target: { value: 'Typed' } });
    await vi.advanceTimersByTimeAsync(2100);
    await waitFor(() => expect(m.getLatestScan.mock.calls.length).toBeGreaterThan(1));
    expect((screen.getByLabelText(/^Name of the tile for /) as HTMLInputElement).value).toBe('Typed');
    m.getLatestScan.mockResolvedValue(scanAnswer(running({ startedAt: '2026-11-12T11:00:00Z', results: [result(1, 'http://10.0.0.5/')] })));
    await vi.advanceTimersByTimeAsync(2100);
    await waitFor(() => expect((screen.getByLabelText(/^Name of the tile for /) as HTMLInputElement).value).toBe('svc-1'));
  });
});

// The icon a row shows is the icon its tile gets (the server's rule: Edit…'s choice, else the one HOPS found, else the
// site's own, which only ever comes from HOPS itself).
describe('discovery row icons', () => {
  it('an icon HOPS found is drawn; the site\'s own, held by HOPS, is sent by HOPS itself; the others say why not', async () => {
    serve(latestScan({
      icons: [{ ref: 'mdi:printer', name: 'Printer' }],
      results: [
        result(1, 'http://10.0.0.5/', { icon: 'mdi:printer' }),
        result(2, 'http://10.0.0.6/', { pageIconUrl: 'http://10.0.0.6/favicon.ico', pageIconHeld: true }),
        result(3, 'http://10.0.0.7/', { pageIconUrl: 'http://10.0.0.7/favicon.ico' }),
        result(4, 'http://10.0.0.8/'),
        result(5, 'http://10.0.0.9/', { icon: 'mdi:printer', edits: noEdits({ icon: 'none', edited: true }) }),
      ],
    }));
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('[data-testid="row-icon"]')).toHaveLength(5));
    const cell = (id: number) => container.querySelector<HTMLElement>(`tbody[data-result-id="${id}"] [data-testid="row-icon"]`)!;
    expect(cell(1).dataset.icon).toBe('mdi:printer');
    expect(cell(1).querySelector('[data-one-icon="name"]')).not.toBeNull();
    expect(within(cell(1)).queryByRole('img')).toBeNull();
    expect(cell(2).querySelector('img')?.getAttribute('src')).toBe(api.heldPageIconAddress(2));
    // One cell for both pages (review 3.7b N6): every picture at one size.
    expect([cell(2).querySelector('img')?.getAttribute('width'), cell(2).querySelector('img')?.getAttribute('height')]).toEqual(['24', '24']);
    within(cell(3)).getByRole('img', { name: SITE_ICON_NOT_HELD });
    const blank = within(cell(4)).getByRole('img', { name: SITE_NO_ICON });
    expect(blank.getAttribute('title')).toBeNull(); // rulebook 33: the HOPS hover card, never a native title
    within(cell(5)).getByRole('img', { name: ROW_NO_ICON });
    // R1: never a picture from the site's address.
    expect(container.innerHTML).not.toContain('favicon.ico');
    // A held picture gone since says so.
    await fireEvent.error(cell(2).querySelector('img')!);
    await waitFor(() => within(cell(2)).getByRole('img', { name: SITE_ICON_NOT_LOADED }));
  });

  it("no Recognise this icon… or icon-match note", async () => {
    serve(latestScan({ results: [result(1, 'http://192.0.2.6/', { detector: 'core/http-fallback', notRecognised: true, confidence: 'low' })] }));
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('[data-testid="row-icon"]')).toHaveLength(1));
    expect(screen.queryByRole('button', { name: /Recognise this icon/ })).toBeNull();
    expect(container.textContent).not.toMatch(/Matched by its icon|Icon not checked|couldn't be read|icon couldn't/);
  });

  it('Create detector on an unrecognised row opens the form filled in from it', async () => {
    serve(latestScan({ results: [result(1, 'http://192.0.2.6/', { detector: 'core/http-fallback', notRecognised: true, confidence: 'low', name: 'Paperless', port: 8000 })] }));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Create detector from Paperless' }));
    const dlg = await screen.findByRole('dialog');
    expect((within(dlg).getByLabelText(/^Name/) as HTMLInputElement).value).toBe('Paperless');
  });

  // Task 9.32 (A32-5): as on the Detectors page, a refused save says why inside the form, which stays open.
  it("Create detector: a save HOPS refuses says why in the form, which stays open with what is typed", async () => {
    m.createDetector.mockReset().mockRejectedValueOnce(new Error('Not saved: HOPS refused this detector.')).mockResolvedValueOnce({ ref: 'yours-1' });
    const said = vi.spyOn(toast, 'error');
    const done = vi.spyOn(toast, 'success');
    serve(latestScan({ results: [result(1, 'http://192.0.2.6/', { detector: 'core/http-fallback', notRecognised: true, confidence: 'low', name: 'Paperless', port: 8000 })] }));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Create detector from Paperless' }));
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

  // Task 8.50: the server says which rows no app's detector recognised; the page never goes by a detector's key.
  it('Create detector follows the row, not its detector', async () => {
    serve(latestScan({
      results: [
        result(1, 'http://192.0.2.6/', { name: 'Unfamiliar', detector: 'core/some-new-fallback', notRecognised: true }),
        result(2, 'http://192.0.2.7/', { name: 'Known', detector: 'core/http-fallback', notRecognised: false }),
      ],
    }));
    render(Page);
    await screen.findByRole('button', { name: 'Create detector from Unfamiliar' });
    expect(screen.queryByRole('button', { name: 'Create detector from Known' })).toBeNull();
  });

  // Task 8.38 (owner, 2026-12-29): a file check's sites no detector recognised, as Diagnostics offers it for them.
  it("Create detector is on a file's unrecognised site too, filled in from it; never on a recognised one", async () => {
    serve(fileScan({
      results: [
        fileRow(1, 'wiki.lan:8000', 'http://wiki.lan:8000/', { name: 'Wiki', nameSource: 'title', port: 8000, server: 'nginx' }),
        fileRow(2, 'plex.lan:32400', 'http://plex.lan:32400/', { name: 'Plex', detector: 'core/plex', notRecognised: false }),
      ],
    }));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Create detector from Wiki' }));
    expect(screen.queryByRole('button', { name: 'Create detector from Plex' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Edit Plex' })).toBeInTheDocument();
    const dlg = await screen.findByRole('dialog');
    expect((within(dlg).getByLabelText(/^Name/) as HTMLInputElement).value).toBe('Wiki');
    expect([...dlg.querySelectorAll('input')].map((i) => i.value)).toContain('8000');
  });
});

// Answers that weren't web pages are counted on the scan's page, in one calm information line (never a warning)
// that links to them in Diagnostics › Not listed.
describe('discovery results: answers not listed', () => {
  const leftOut = (n: number) => Array.from({ length: n }, (_, i) => ({ host: `192.0.2.${i + 1}`, hostName: '', port: 22, path: '', reason: 'not-page', words: 'not a web page' }));
  it('says how many, with a link to them in Diagnostics', async () => {
    serve(latestScan({ ranges: '192.0.2.0/24', leftOut: leftOut(37) }));
    render(Page);
    const note = await screen.findByTestId('left-out-note');
    expect(note.classList.contains('tone-info')).toBe(true);
    expect(note.getAttribute('role')).toBe('status');
    expect(note.textContent).toMatch(/37 other answers weren't web pages, so they aren't listed\.\s*See them on Settings › Discovery › Diagnostics\./);
    expect(within(note).getByRole('link', { name: 'Settings › Discovery › Diagnostics' }).getAttribute('href')).toBe('/settings/discovery/diagnostics#not-listed');
  });
  // Task 9.32 (A32-9): what to try next is never the scan just done, and "nothing" is never said beside answers that
  // weren't web pages.
  it('a finished scan with no results: its words go by its kind and by what was left out', async () => {
    const said = async (over: Partial<LatestScan>) => {
      serve(latestScan({ ranges: '192.0.2.0/24', results: [], ...over }));
      const { container, unmount } = render(Page);
      await waitFor(() => expect(container.textContent).toMatch(/The scan finished and found/));
      const words = /The scan finished and found.*/.exec(container.textContent!.replace(/\s+/g, ' '))![0].trim();
      unmount();
      return words;
    };
    expect(await said({ intensity: 'passive' })).toBe(
      'The scan finished and found nothing at 192.0.2.0/24. Check the addresses, or scan again with Light or Thorough (Edit & re-scan).');
    expect(await said({ intensity: 'light' })).toBe(
      'The scan finished and found nothing at 192.0.2.0/24. Check the addresses, or scan again with Thorough (Edit & re-scan).');
    expect(await said({ intensity: 'full' })).toBe(
      'The scan finished and found nothing at 192.0.2.0/24. Check the addresses (Edit & re-scan).');
    expect(await said({ intensity: 'full', leftOut: leftOut(2) })).toBe(
      'The scan finished and found no web pages at 192.0.2.0/24. Check the addresses (Edit & re-scan).');
  });
  it('says nothing when none were left out', async () => {
    serve(latestScan({ ranges: '192.0.2.0/24' }));
    render(Page);
    await screen.findAllByText(/192\.0\.2\.0\/24/);
    expect(screen.queryByTestId('left-out-note')).toBeNull();
  });
});

// Edit… opens the tile dialog for a row; Save keeps its values on the row (saved on it), and Add creates each ticked
// row's tile with its own values.
describe('editing a discovery row with the tile dialog', () => {
  beforeEach(() => {
    m.addResults.mockResolvedValue({ promoted: 2, dashboardPath: '' });
    m.lookupAddress.mockResolvedValue({ host: '10.0.0.5', reached: true, name: 'X', nameSource: 'title' });
    serve(latestScan({
      icons: [{ ref: 'mdi:printer', name: 'Printer' }],
      results: [
        result(1, 'https://10.0.0.5:8006/', { confidence: 'low', description: 'Hypervisor', icon: 'mdi:printer' }),
        result(2, 'http://10.0.0.6/', { host: '10.0.0.6', confidence: 'low' }),
      ],
    }));
  });

  async function openEdit(container: HTMLElement, i: number) {
    await waitFor(() => expect(container.querySelectorAll('button.edit-row').length).toBe(2));
    await fireEvent.click(container.querySelectorAll<HTMLButtonElement>('button.edit-row')[i]);
    return screen.findByRole('dialog', { name: /^Edit the tile to add: / });
  }

  it('Edit… opens the tile dialog prefilled from the row, with Save and no dashboard-only controls', async () => {
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    expect((within(dlg).getByLabelText('Name *') as HTMLInputElement).value).toBe('svc-1');
    expect((within(dlg).getByLabelText('Address *') as HTMLInputElement).value).toBe('https://10.0.0.5:8006/');
    expect((within(dlg).getByLabelText('Description') as HTMLInputElement).value).toBe('Hypervisor');
    // Its icon (the one HOPS found) and its link settings, as a tile's dialog has them (phase 3.7b b17).
    expect(within(dlg).getByTestId('icon-summary-text').textContent).toContain('Built-in icon: printer');
    expect((within(dlg).getByLabelText('Away address (optional)') as HTMLInputElement).value).toBe('');
    expect((within(dlg).getByLabelText('When clicked, open') as HTMLSelectElement).value).toBe('newtab');
    expect(within(dlg).getByRole('group', { name: 'Status check' })).toBeTruthy();
    expect(within(dlg).queryByTestId('row-link-settings-note')).toBeNull();
    expect(within(dlg).getByRole('button', { name: 'Save' })).toBeTruthy();
    expect(within(dlg).queryByRole('button', { name: /Move or copy/ })).toBeNull();
    expect(within(dlg).queryByRole('button', { name: 'Delete' })).toBeNull();
    expect(within(dlg).queryByRole('button', { name: 'Duplicate' })).toBeNull();
    const types = Array.from((within(dlg).getByLabelText('Tile type') as HTMLSelectElement).options).map((o) => o.value);
    expect(types).toEqual(['link', 'ssh']);
  });

  it('Save stores the values on the row: saved, marked edited, the new name shown; the row keeps its icon', async () => {
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Name *'), { target: { value: 'Cluster' } });
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'The cluster' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(m.setResult).toHaveBeenCalled());
    const [rid, body] = m.setResult.mock.calls.at(-1)!;
    expect(rid).toBe(1);
    // Whole: the icon HOPS found stays HOPS's (none chosen), and the link settings as they were.
    expect(body.edits).toEqual({
      ...noEdits(), edited: true, name: 'Cluster', description: 'The cluster', icon: '', openMode: undefined, statusCheck: undefined,
      opacity: undefined, textOpacity: undefined, iconOpacity: undefined
    });
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).toBeNull());
    const row = container.querySelector('tbody[data-result-id="1"] tr.fields') as HTMLElement;
    await waitFor(() => expect(within(row).getByTestId('row-edited').textContent).toBe('Edited'));
    expect((within(row).getByLabelText(/Name of the tile/) as HTMLInputElement).value).toBe('Cluster');
    expect(within(row).getByTestId('row-icon').dataset.icon).toBe('mdi:printer'); // its own, as before
  });

  it('Save sends the link settings set in the dialog: how it opens, its away address, its status check (wait up to 120 seconds)', async () => {
    const { container } = render(Page);
    const dlg = await openEdit(container, 1);
    await fireEvent.change(within(dlg).getByLabelText('When clicked, open'), { target: { value: 'sametab' } });
    await fireEvent.input(within(dlg).getByLabelText('Away address (optional)'), { target: { value: 'https://svc.example.com/' } });
    await fireEvent.click(within(within(dlg).getByRole('group', { name: 'Status check' })).getByLabelText('On'));
    expect(within(dlg).getByTestId('status-unplaced').textContent).toBe(
      'It is checked once the tile is added, unless status checks are Off in Settings › Global settings or for the dashboard, tab or folder it goes into.'
    );
    await fireEvent.input(within(dlg).getByLabelText('Wait for an answer for'), { target: { value: '120' } });
    await fireEvent.input(within(dlg).getByLabelText('Page must contain'), { target: { value: 'Welcome' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(m.setResult).toHaveBeenCalled());
    const [rid, body] = m.setResult.mock.calls.at(-1)!;
    expect(rid).toBe(2);
    expect(body.edits).toMatchObject({
      openMode: 'sametab', awayUrl: 'https://svc.example.com/', statusCheck: true, checkTimeoutSeconds: 120,
      checkMustContain: 'Welcome', upCodes: [], edited: true
    });
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).toBeNull());
    // Opened again: the row's settings as saved.
    const again = await openEdit(container, 1);
    expect((within(again).getByLabelText('When clicked, open') as HTMLSelectElement).value).toBe('sametab');
    expect((within(again).getByLabelText('Away address (optional)') as HTMLInputElement).value).toBe('https://svc.example.com/');
    expect((within(again).getByLabelText('Wait for an answer for') as HTMLInputElement).value).toBe('120');
  });

  it("a wait over 120 seconds is refused in the dialog before anything is sent", async () => {
    const { container } = render(Page);
    const dlg = await openEdit(container, 1);
    await fireEvent.click(within(within(dlg).getByRole('group', { name: 'Status check' })).getByLabelText('On'));
    await fireEvent.input(within(dlg).getByLabelText('Wait for an answer for'), { target: { value: '121' } });
    expect((within(dlg).getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true);
    expect(m.setResult).not.toHaveBeenCalled();
  });

  it("the icon: No icon, or the page's own (HOPS's held copy), saved as the row's pointer", async () => {
    serve(latestScan({
      results: [
        result(1, 'http://10.0.0.5/', { confidence: 'low', icon: 'mdi:printer', pageIconUrl: 'http://10.0.0.5/favicon.ico', pageIconHeld: true }),
        result(2, 'http://10.0.0.6/', { host: '10.0.0.6', confidence: 'low' }),
      ],
      icons: [{ ref: 'mdi:printer', name: 'Printer' }],
    }));
    const { container } = render(Page);
    let dlg = await openEdit(container, 0);
    await fireEvent.click(within(dlg).getByRole('button', { name: "Use the page's own icon" }));
    expect(within(dlg).getByTestId('icon-summary-image').getAttribute('src')).toBe('/api/discovery/scan/results/1/page-icon');
    expect(dlg.innerHTML).not.toContain('favicon.ico');
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(m.setResult).toHaveBeenCalledTimes(1));
    expect(m.setResult.mock.calls[0][1].edits.icon).toBe('page');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).toBeNull());
    const row = container.querySelector('tbody[data-result-id="1"] tr.fields') as HTMLElement;
    await waitFor(() => expect(within(row).getByTestId('held-page-icon')).toBeTruthy());
    // A row with no icon of its own: the tile's default, and No icon saves "none".
    dlg = await openEdit(container, 1);
    expect(within(dlg).getByTestId('icon-summary-text').textContent?.trim()).toBe('Default icon');
    expect(within(dlg).queryByRole('button', { name: "Use the page's own icon" })).toBeNull();
    await fireEvent.click(within(dlg).getByRole('button', { name: 'No icon' }));
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(m.setResult).toHaveBeenCalledTimes(2));
    expect(m.setResult.mock.calls[1][1].edits.icon).toBe('none');
  });

  it("a row whose page icon HOPS no longer holds says so in Edit…, never drawing the site's own address", async () => {
    serve(latestScan({ results: [
      result(1, 'http://10.0.0.5/', { confidence: 'low', pageIconUrl: 'http://10.0.0.5/favicon.ico' }),
      result(2, 'http://10.0.0.6/', { host: '10.0.0.6', confidence: 'low' }),
    ] }));
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    expect(within(dlg).getByTestId('icon-summary-text').textContent?.trim()).toBe("The page's own icon");
    expect(within(dlg).getByTestId('page-icon-note').textContent).toBe(`${SITE_ICON_NOT_HELD}.`);
    expect(within(dlg).queryByTestId('icon-summary-image')).toBeNull();
    expect(dlg.innerHTML).not.toContain('favicon.ico');
  });

  it("a value HOPS refuses at Save shows in the dialog, which stays open; the row keeps its old values", async () => {
    const refusal = 'The settings for "svc-1" at https://10.0.0.5:8006/ were refused: its address is not one HOPS can open. Change it and click Save.';
    m.setResult.mockRejectedValueOnce(new Error(refusal));
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Name *'), { target: { value: 'Cluster' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(within(dlg).getByTestId('entry-save-error').textContent).toBe(refusal));
    expect(screen.getByRole('dialog', { name: /^Edit the tile to add: / })).toBeTruthy();
    const row = container.querySelector('tbody[data-result-id="1"] tr.fields') as HTMLElement;
    expect(within(row).queryByTestId('row-edited')).toBeNull();
    expect((within(row).getByLabelText(/Name of the tile/) as HTMLInputElement).value).toBe('svc-1');
  });

  it("adding several ticked rows: each row's edits are on the row, and Add names the rows", async () => {
    const { container } = render(Page);
    let dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'first' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).toBeNull());
    dlg = await openEdit(container, 1);
    await fireEvent.input(within(dlg).getByLabelText('Description'), { target: { value: 'second' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).toBeNull());
    const sent = Object.fromEntries(m.setResult.mock.calls.filter(([, b]) => b.edits).map(([id, b]) => [id, b.edits]));
    expect(sent[1]).toMatchObject({ edited: true, description: 'first' });
    expect(sent[2]).toMatchObject({ edited: true, description: 'second' });
    for (const box of container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')) await fireEvent.click(box);
    await fireEvent.click(screen.getByRole('button', { name: 'Add 2 to dashboard' }));
    const add = await screen.findByRole('dialog', { name: 'Add 2 tiles to a dashboard' });
    await fireEvent.click(within(add).getByLabelText('A new dashboard'));
    await fireEvent.input(within(add).getByLabelText('New dashboard name'), { target: { value: 'Found' } });
    const reads = m.getLatestScan.mock.calls.length;
    await fireEvent.click(within(add).getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(m.addResults).toHaveBeenCalled());
    expect(m.addResults.mock.calls[0][0]).toMatchObject({ newDashboard: { name: 'Found' } });
    expect(m.addResults.mock.calls[0][1]).toEqual([1, 2]);
    // An answer that names no dashboard: Settings › Discovery is this page, so it reads the scan again in place.
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Add 2 tiles to a dashboard' })).toBeNull());
    await waitFor(() => expect(m.getLatestScan.mock.calls.length).toBeGreaterThan(reads));
    expect(goto).not.toHaveBeenCalled();
  });

  // A35-2: the tiles are in, and the page for them couldn't be opened: the dialog is held only while HOPS works.
  it("an added dashboard that couldn't be opened is said, and the dialog closes", async () => {
    m.addResults.mockResolvedValue({ promoted: 2, dashboardPath: '/found' });
    vi.mocked(goto).mockRejectedValueOnce(new Error('the page did not load'));
    const error = vi.spyOn(toast, 'error');
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('button.edit-row').length).toBe(2));
    for (const box of container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')) await fireEvent.click(box);
    await fireEvent.click(screen.getByRole('button', { name: 'Add 2 to dashboard' }));
    const add = await screen.findByRole('dialog', { name: 'Add 2 tiles to a dashboard' });
    await fireEvent.click(within(add).getByLabelText('A new dashboard'));
    await fireEvent.input(within(add).getByLabelText('New dashboard name'), { target: { value: 'Found' } });
    await fireEvent.click(within(add).getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(goto).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Add 2 tiles to a dashboard' })).toBeNull());
    expect(error).toHaveBeenCalledWith(expect.stringMatching(/^Couldn't open "Found": /));
    error.mockRestore();
  });

  it("the row's Edit… dialog stays open while its save is on its way", async () => {
    let answered!: (v: unknown) => void;
    const { container } = render(Page);
    const dlg = await openEdit(container, 0);
    await fireEvent.input(within(dlg).getByLabelText('Name *'), { target: { value: 'Cluster' } });
    const real = m.setResult.getMockImplementation() as ((...a: unknown[]) => unknown) | undefined;
    m.setResult.mockImplementation((...a: unknown[]) => new Promise((r) => (answered = r)).then(() => real?.(...a)));
    try {
      await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
      await waitFor(() => expect(m.setResult).toHaveBeenCalled());
      expect(within(dlg).getByRole('button', { name: 'Cancel' })).toBeDisabled();
      await fireEvent.click(within(dlg).getByRole('button', { name: /^Close/ }));
      expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).not.toBeNull();
    } finally {
      answered(undefined);
    }
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).toBeNull());
  });
});

// A change that meets a result the latest scan no longer has (a new scan or Clear replaced it): HOPS answers 404. Said
// once, in words, and the page reads the latest scan again.
describe('a result that is no longer there', () => {
  it('a tick that meets it: one notice, the latest scan read again, no toast', async () => {
    const errSpy = vi.spyOn(toast, 'error');
    serve(latestScan({ results: [result(1, 'http://10.0.0.5/', { confidence: 'low' })] }));
    m.setResult.mockRejectedValue(gone());
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result')).toHaveLength(1));
    serve(latestScan({ startedAt: '2026-11-12T11:00:00Z', results: [result(7, 'http://10.0.0.7/')] }));
    await fireEvent.click(container.querySelector<HTMLInputElement>('tbody input[type="checkbox"]')!);
    await waitFor(() => expect(screen.getByTestId('list-notice').querySelector('span')!.textContent).toBe(RESULT_GONE));
    expect(screen.getAllByTestId('list-notice')).toHaveLength(1);
    await waitFor(() => expect(container.querySelector('tbody[data-result-id="7"]')).not.toBeNull());
    expect(container.querySelector('tbody[data-result-id="1"]')).toBeNull();
    expect(errSpy).not.toHaveBeenCalled();
    errSpy.mockRestore();
  });

  it('Edit…\'s Save that meets it closes the dialog and says so once', async () => {
    serve(latestScan({ results: [result(1, 'http://10.0.0.5/', { confidence: 'low' })] }));
    m.setResult.mockRejectedValue(gone());
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('button.edit-row')).toHaveLength(1));
    await fireEvent.click(container.querySelector<HTMLButtonElement>('button.edit-row')!);
    const dlg = await screen.findByRole('dialog', { name: /^Edit the tile to add: / });
    await fireEvent.input(within(dlg).getByLabelText('Name *'), { target: { value: 'Cluster' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(screen.getByTestId('list-notice').textContent).toContain(RESULT_GONE));
    expect(screen.queryByRole('dialog', { name: /^Edit the tile to add: / })).toBeNull();
  });

  it('a row that became a tile meanwhile: HOPS\'s words, and the page reads the scan again to show it Added', async () => {
    const errSpy = vi.spyOn(toast, 'error');
    serve(latestScan({ results: [result(1, 'http://10.0.0.5/', { confidence: 'low' })] }));
    m.setResult.mockRejectedValue(api.withHttpStatus(new Error('"svc-1" is already a tile, so it can\'t be changed here.'), 409));
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result')).toHaveLength(1));
    serve(latestScan({ results: [result(1, 'http://10.0.0.5/', { confidence: 'low', added: true })] }));
    await fireEvent.click(container.querySelector<HTMLInputElement>('tbody input[type="checkbox"]')!);
    await waitFor(() => expect(errSpy).toHaveBeenCalledWith('The changes to "svc-1" weren\'t saved: "svc-1" is already a tile, so it can\'t be changed here.'));
    await waitFor(() => expect(within(container.querySelector('tbody[data-result-id="1"]') as HTMLElement).getByText('Added')).toBeTruthy());
    expect(screen.queryByTestId('list-notice')).toBeNull();
    errSpy.mockRestore();
  });

  it('a refusal at Add is shown as it is (HOPS\'s words), never hidden behind the notice', async () => {
    const errSpy = vi.spyOn(toast, 'error');
    serve(latestScan({ results: [result(1, 'http://10.0.0.5:3000/'), result(2, 'http://10.0.0.6/')] }));
    m.addResults.mockRejectedValue(api.withHttpStatus(new Error('1 ticked result is no longer in the latest scan. Nothing was added: read the list again and tick again.'), 409));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Add 2 to dashboard' }));
    const add = await screen.findByRole('dialog', { name: /to a dashboard$/ });
    await fireEvent.click(within(add).getByLabelText('A new dashboard'));
    await fireEvent.input(within(add).getByLabelText('New dashboard name'), { target: { value: 'Found' } });
    await fireEvent.click(within(add).getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(errSpy).toHaveBeenCalledWith("Couldn't add the tiles: 1 ticked result is no longer in the latest scan. Nothing was added: read the list again and tick again."));
    expect(screen.queryByTestId('list-notice')).toBeNull();
    errSpy.mockRestore();
  });
});

// The row's Category drop-down is the shared one, filled from the server's list (Other first, then A–Z with your
// own); a category that no longer exists shows as Other with a note.
describe('discovery result categories', () => {
  beforeEach(() => {
    m.getDiscoveryCategories.mockResolvedValue(categoryList([{ ref: 'yours:7', name: 'Lab', icon: { ref: 'mdi:flask' } }]));
    serve(latestScan({
      results: [
        result(1, 'http://10.0.0.5/', { category: 'yours:7' }),
        result(2, 'http://10.0.0.6/', { category: '', categoryNote: 'Its category no longer exists, so it is in Other. Choose another to keep it.' }),
      ],
    }));
  });

  it("reads the server's list, shows your own category by its name, says where to manage it, and notes one that no longer exists", async () => {
    render(Page);
    const sel = (await screen.findByLabelText('Category of svc-1')) as HTMLSelectElement;
    await waitFor(() => expect(sel.value).toBe('yours:7'));
    expect(sel.options[sel.selectedIndex].textContent).toBe('Lab');
    const opts = [...sel.options].map((o) => o.textContent);
    expect(opts[0]).toBe('Other');
    const goneSel = screen.getByLabelText('Category of svc-2') as HTMLSelectElement;
    expect(goneSel.value).toBe('other');
    expect(screen.getByTestId('category-note').textContent).toContain('Its category no longer exists');
    expect(m.setResult).not.toHaveBeenCalled(); // never re-filed until chosen
    const link = screen.getByRole('link', { name: 'Categories are managed in Settings › Discovery › Detectors › Manage categories.' });
    expect(link.getAttribute('href')).toBe('/settings/discovery/detectors?manage=categories');
    expect(link.hasAttribute('target')).toBe(false);
    await fireEvent.change(sel, { target: { value: 'media' } });
    await waitFor(() => expect(m.setResult).toHaveBeenCalledWith(1, { category: 'media' }));
  });

  it('an added row (no drop-down) shows only that its category is gone, not "Choose a category"', async () => {
    serve(latestScan({
      results: [result(3, 'http://10.0.0.7/', { added: true, category: '', categoryNote: 'Its category no longer exists, so it is in Other. Choose another to keep it.' })],
    }));
    render(Page);
    const note = await screen.findByTestId('category-note');
    expect(note.textContent).toBe('Its category no longer exists, so it is in Other.');
  });

  it("a category list that couldn't be read shows LoadError with Retry, not a guessed drop-down", async () => {
    m.getDiscoveryCategories.mockRejectedValue(new Error('Server error'));
    render(Page);
    expect(await screen.findByText(/Couldn't load the discovery categories: Server error/)).toBeTruthy();
    expect(screen.queryByLabelText('Category of svc-1')).toBeNull();
  });
});

describe('the search never hides ticked rows quietly', () => {
  it("tick all, search, and the line says how many ticked rows are hidden and won't be added", async () => {
    render(Page);
    const tickAll = (await screen.findByRole('checkbox', { name: 'Tick all' })) as HTMLInputElement;
    if (!tickAll.checked) await fireEvent.click(tickAll); // high-confidence rows start ticked
    expect(tickAll.checked).toBe(true);
    expect(screen.queryByTestId('hidden-ticked')).toBeNull();
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'svc-2' } });
    await waitFor(() =>
      expect(screen.getByTestId('hidden-ticked').textContent).toContain("2 ticked results are hidden by the search and won't be added.")
    );
    await fireEvent.click(within(screen.getByTestId('hidden-ticked')).getByRole('button', { name: 'Show all' }));
    await waitFor(() => expect(screen.queryByTestId('hidden-ticked')).toBeNull());
  });
});

const fileScan = (over: Partial<LatestScan> = {}) =>
  latestScan({ source: 'file', ranges: undefined, intensity: undefined, startedAt: '2026-11-20T10:00:00Z', ...over });
function fileRow(id: number, address: string, url: string, over: Partial<ShownResult> = {}): ShownResult {
  return result(id, url, { host: 'wiki.lan', hostName: 'wiki.lan', detector: 'file/site', notRecognised: true, fileAddress: address, ...over });
}

describe('a check of the addresses in your file', () => {
  beforeEach(() => {
    serve(fileScan({
      progressTotal: 2, progressDone: 2,
      results: [
        fileRow(1, 'http://wiki.lan/grafana', 'http://wiki.lan/grafana/', { pathWord: true, paths: [{ url: 'http://wiki.lan/grafana/d/long' }] }),
        fileRow(2, 'sonarr.example.com', 'https://sonarr.example.com/', { behind: ['192.0.2.10:8003'] }),
      ],
    }));
  });

  it('says "From your file", with no button of its own (Sites from a file is in the header; never Check again or Re-scan), and shows each row\'s full address', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result').length).toBe(2));
    expect(container.querySelector('.sub')?.textContent).toMatch(/^\s*From your file · /);
    expect(container.querySelector('[data-testid="scan-line"] button')).toBeNull();
    expect(screen.queryByTestId('check-a-file')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Check a file' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Re-scan' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Check again' })).toBeNull();
    expect(screen.queryByRole('button', { name: /Edit & re-scan/ })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Sites from a file' }));
    expect(goto).toHaveBeenCalledWith('/settings/discovery/file');
    const hosts = Array.from(container.querySelectorAll('.file-address')).map((e) => e.textContent?.trim());
    expect(hosts).toEqual(['http://wiki.lan/grafana', 'sonarr.example.com']);
  });

  it("an internet site whose certificate isn't valid says so under its address (owner ruling N1)", async () => {
    serve(fileScan({
      results: [
        fileRow(2, 'bank.example.com', 'https://bank.example.com/', { certNotValid: true, name: 'bank (port 443)' }),
        fileRow(3, 'cloud.example.com', 'https://cloud.example.com/'),
      ],
    }));
    const { container } = render(Page);
    const notes = await screen.findAllByTestId('cert-note');
    expect(notes.map((n) => n.textContent?.trim())).toEqual([
      "Its security certificate isn't valid, so HOPS didn't use its name or icon. Check the site before adding it.",
    ]);
    expect(container.querySelector('tbody[data-result-id="2"] [data-testid="cert-note"]')).not.toBeNull();
  });

  it("a certificate HOPS couldn't check says so in its row, and the warnings above say why (Task 9.11, R13-1)", async () => {
    serve(fileScan({
      results: [fileRow(2, 'bank.example.com', 'https://bank.example.com/', { certNotValid: true, name: 'bank (port 443)' })],
      warnings: [{ kind: 'certs-not-checked', known: true, words: 'why it could not' }],
    }));
    render(Page);
    expect((await screen.findByTestId('cert-note')).textContent).toBe(
      "HOPS couldn't check its security certificate (the warnings above the results say why), so it didn't use its name or icon. Check the site before adding it.",
    );
    expect(screen.getByText('why it could not')).toBeTruthy();
  });

  it('a name behind your proxy says the address it forwards to', async () => {
    render(Page);
    const notes = await screen.findAllByTestId('behind-note');
    expect(notes.map((n) => n.textContent?.trim())).toEqual(['behind your proxy: 192.0.2.10:8003']);
  });

  it('Task 164: a tile at the forwarded-to address does NOT mark the name row; an address checked because its name gave no site says so', async () => {
    setLayout([{ id: 'd1', name: 'Media', path: '/m', position: 0, revision: 1, adminOnly: false, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
      { id: 'x', kind: 'link', name: 'Sonarr', placement: { x: 0, y: 0 }, link: { url: 'http://192.0.2.10:8003', statusCheck: false }, icon: '', size: 'medium' }] }] }]);
    serve(fileScan({
      results: [
        fileRow(2, 'sonarr.example.com', 'https://sonarr.example.com/', { behind: ['192.0.2.10:8003'] }),
        fileRow(3, '192.0.2.11:8004', 'http://192.0.2.11:8004/', { noSiteName: 'radarr.example.com' }),
      ],
    }));
    const { container } = render(Page);
    await screen.findByTestId('already-rule');
    expect(screen.queryAllByTestId('already-tile')).toHaveLength(0);
    expect(container.querySelector('tbody[data-result-id="2"]')).not.toBeNull();
    expect((await screen.findByTestId('name-no-site-note')).textContent).toBe('its name radarr.example.com gave no site, so this address is used');
  });

  it("a row found by trying the file's path words offers the other pages found there, and choosing one saves it as the row's link", async () => {
    const { container } = render(Page);
    const pick = (await screen.findByLabelText('Other addresses for svc-1')) as HTMLSelectElement;
    expect(pick.closest('label')?.textContent).toMatch(/^Other addresses:/);
    expect([...pick.options].map((o) => o.value)).toEqual(['http://wiki.lan/grafana/', 'http://wiki.lan/grafana/d/long']);
    expect([...pick.options].map((o) => o.textContent)).toEqual(['http://wiki.lan/grafana/', 'http://wiki.lan/grafana/d/long']);
    expect(screen.queryByTestId('paths-unchecked')).toBeNull();
    await fireEvent.change(pick, { target: { value: 'http://wiki.lan/grafana/d/long' } });
    await waitFor(() => expect(m.setResult).toHaveBeenCalledWith(1, { edits: expect.objectContaining({ url: 'http://wiki.lan/grafana/d/long' }) }));
    const box = container.querySelector('tbody[data-result-id="1"] .input-with-icon input') as HTMLInputElement;
    expect(box.value).toBe('http://wiki.lan/grafana/d/long');
    expect(screen.getAllByTestId('path-choice')).toHaveLength(1);
  });
});

// Task 142, on the row since Task 146: a found link that is already a tile on any dashboard stays in the list,
// unticked, marked "Already a tile (n)" with a closed list of where (each with Locate).
describe('already on your dashboards', () => {
  const tile = (id: string, name: string, url: string) => ({ id, kind: 'link', name, link: { url, statusCheck: false }, icon: '', size: 'medium' });
  const dash = (id: string, name: string, tiles: unknown[]) => ({ id, name, path: `/${id}`, position: 0, revision: 1, adminOnly: false, tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: onTab(tiles) }] });
  const films = { outcome: 'same' as const, name: 'films.example.com', url: 'https://films.example.com/', addressUrl: 'http://10.0.0.8:8096/', words: 'films.example.com: same app, using it' };
  const radarr = { outcome: 'same' as const, name: 'radarr.example.com', url: 'https://radarr.example.com/', addressUrl: 'http://10.0.0.9:7878/', words: 'radarr.example.com: same app; using the address (your choice)' };
  function rows(): ShownResult[] {
    return [
      result(1, 'https://JELLYFIN.example.com:443', { name: 'Jellyfin' }),
      result(2, 'http://10.0.0.7:8080/', { name: 'New app' }),
      // As the server sends it after Your domain: its link is the name, its address kept apart.
      result(3, 'https://films.example.com/', { name: 'By name', domain: films }),
      // Task 164: its link is the name, and its Tile address was switched to the address, where a tile is.
      result(4, 'https://radarr.example.com/', { name: 'Radarr', edits: noEdits({ url: 'http://10.0.0.9:7878/' }), domain: radarr }),
    ];
  }
  beforeEach(() => {
    setLayout([
      dash('d1', 'Media', [tile('t1', 'Jellyfin', 'https://jellyfin.example.com/?x=1'), tile('t2', 'Films', 'https://films.example.com'), tile('t4', 'Radarr', 'http://10.0.0.9:7878')]),
      dash('d2', 'Home', [tile('t3', 'Jellyfin again', 'https://jellyfin.example.com/')]),
    ]);
    serve(latestScan({ results: rows() }));
    vi.mocked(showOnDashboard).mockReset();
  });
  const markOf = (container: HTMLElement, id: number) => container.querySelector<HTMLButtonElement>(`tbody[data-result-id="${id}"] [data-testid="already-tile"]`);
  const placesOfRow = (container: HTMLElement, id: number) => container.querySelector<HTMLElement>(`tbody[data-result-id="${id}"] [data-testid="already-places"]`);
  const tickOf = (container: HTMLElement, id: number) => container.querySelector<HTMLInputElement>(`tbody[data-result-id="${id}"] input[type="checkbox"]`)!;
  const one = (r: ShownResult) => serve(latestScan({ results: [r] }));

  it('in the main list, in their place, unticked even when likely; each marked with how many; the Tile address as shown counts', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(markOf(container, 1)).not.toBeNull());
    const main = container.querySelector('table[aria-label="Results"]')!;
    expect([...main.querySelectorAll('tbody.result')].map((b) => b.getAttribute('data-result-id'))).toEqual(['1', '2', '3', '4']);
    expect(container.querySelectorAll('table.results')).toHaveLength(1);
    const marks = [1, 2, 3, 4].map((id) => markOf(container, id)?.textContent?.trim() ?? null);
    expect(marks).toEqual(['Already a tile (2)', null, 'Already a tile (1)', 'Already a tile (1)']);
    expect(tickOf(container, 2).checked).toBe(true);
    expect(tickOf(container, 1).checked).toBe(false);
    expect(tickOf(container, 3).checked).toBe(false);
    expect(tickOf(container, 4).checked).toBe(false);
    // Its Tile address (typed) is a tile's, but not the address HOPS found: Already a tile, still changeable.
    expect((screen.getByLabelText('Tile address for Radarr') as HTMLInputElement).disabled).toBe(false);
    expect(tickOf(container, 4).disabled).toBe(false);
    expect(screen.getByTestId('already-count').textContent).toBe('3 are already on your dashboards (left unticked).');
    expect(screen.getByTestId('already-rule').textContent).toBe('A site is already on your dashboards when a tile there has the address HOPS found for it (its row is marked Added), or when a tile there has the address you typed as its Tile address, one of the row\'s Other addresses, or any of these as its away link (its row is marked Already a tile).');
  });

  it("Task 164: a row's Tile address switched to its address re-evaluates the mark: a tile there marks it, and its default tick goes", async () => {
    one({ ...rows()[3], edits: noEdits(), domain: { ...radarr, words: 'radarr.example.com: same app, using it' } });
    const { container } = render(Page);
    await waitFor(() => expect(tickOf(container, 4).checked).toBe(true));
    expect(markOf(container, 4)).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Use the address instead, for Radarr' }));
    await waitFor(() => expect(markOf(container, 4)?.textContent?.trim()).toBe('Already a tile (1)'));
    expect(tickOf(container, 4).checked).toBe(false);
    expect(m.setResult).toHaveBeenCalledWith(4, { edits: expect.objectContaining({ url: 'http://10.0.0.9:7878/' }) });
  });

  it("M1: typing through a tile's address on the way to another one never marks the row or drops its default tick", async () => {
    one(rows()[1]);
    const { container } = render(Page);
    await waitFor(() => expect(tickOf(container, 2).checked).toBe(true));
    const box = screen.getByLabelText('Tile address for New app') as HTMLInputElement;
    await fireEvent.input(box, { target: { value: 'http://10.0.0.9:7878' } });
    expect(markOf(container, 2)).toBeNull();
    expect(tickOf(container, 2).checked).toBe(true);
    await fireEvent.input(box, { target: { value: 'http://10.0.0.9:7878/other' } });
    await fireEvent.blur(box);
    expect(markOf(container, 2)).toBeNull();
    expect(tickOf(container, 2).checked).toBe(true);
    await fireEvent.input(box, { target: { value: 'http://10.0.0.9:7878/' } });
    await fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(markOf(container, 2)?.textContent?.trim()).toBe('Already a tile (1)'));
    expect(tickOf(container, 2).checked).toBe(false);
  });

  it("M3: a tick given by hand survives editing the Tile address to a tile's address", async () => {
    one({ ...rows()[1], confidence: 'low' });
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelector('tbody[data-result-id="2"]')).not.toBeNull());
    expect(tickOf(container, 2).checked).toBe(false);
    await fireEvent.click(tickOf(container, 2));
    expect(tickOf(container, 2).checked).toBe(true);
    const box = screen.getByLabelText('Tile address for New app') as HTMLInputElement;
    await fireEvent.input(box, { target: { value: 'http://10.0.0.9:7878/' } });
    await fireEvent.blur(box);
    await waitFor(() => expect(markOf(container, 2)?.textContent?.trim()).toBe('Already a tile (1)'));
    expect(tickOf(container, 2).checked).toBe(true);
  });

  it('M2: an emptied Tile address has no mark, and Add says the row needs an address and adds nothing', async () => {
    one(rows()[0]);
    const errSpy = vi.spyOn(toast, 'error');
    const { container } = render(Page);
    await waitFor(() => expect(markOf(container, 1)).not.toBeNull());
    const box = screen.getByLabelText('Tile address for Jellyfin') as HTMLInputElement;
    await fireEvent.input(box, { target: { value: '' } });
    await fireEvent.blur(box);
    await waitFor(() => expect(markOf(container, 1)).toBeNull());
    await fireEvent.click(tickOf(container, 1));
    await fireEvent.click(screen.getByRole('button', { name: 'Add 1 to dashboard' }));
    expect(errSpy).toHaveBeenCalledWith('"Jellyfin" has no Tile address. Type one, or untick it, then click Add again.');
    expect(m.addResults).not.toHaveBeenCalled();
    errSpy.mockRestore();
  });

  it('the list of places is closed at first and opens to each tile with why it matched; Locate is the shared reveal', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(markOf(container, 1)).not.toBeNull());
    const mark = markOf(container, 1)!;
    expect(mark.getAttribute('aria-expanded')).toBe('false');
    expect(placesOfRow(container, 1)).toBeNull();
    await fireEvent.click(mark);
    expect(mark.getAttribute('aria-expanded')).toBe('true');
    expect(placesOfRow(container, 1)!.closest('tr')?.classList.contains('actions-line')).toBe(true);
    expect(mark.getAttribute('aria-controls')).toBe(placesOfRow(container, 1)!.id);
    const list = within(placesOfRow(container, 1)!).getByRole('list', { name: 'Tiles that already use Jellyfin' });
    expect([...list.querySelectorAll('li .where')].map((li) => li.textContent)).toEqual([
      'Media › Main › Jellyfin – same address', 'Home › Main › Jellyfin again – same address'
    ]);
    await fireEvent.click(markOf(container, 3)!);
    await fireEvent.click(markOf(container, 4)!);
    expect([...placesOfRow(container, 3)!.querySelectorAll('li .where')].map((li) => li.textContent)).toEqual(['Media › Main › Films – same address']);
    expect([...placesOfRow(container, 4)!.querySelectorAll('li .where')].map((li) => li.textContent)).toEqual(['Media › Main › Radarr – same address']);
    const locates = within(list).getAllByRole('button', { name: /Locate/ });
    expect(locates).toHaveLength(2);
    await fireEvent.click(locates[1]);
    expect(showOnDashboard).toHaveBeenCalledWith({ kind: 'tile', id: 't3', dashboardId: 'd2', dashboardPath: '/d2', dashboardName: 'Home', tabId: 'd2-t', folderIds: [] });
  });

  it('Select all and Tick all likely matches leave them out; one can still be ticked by hand', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(markOf(container, 1)).not.toBeNull());
    await fireEvent.click(tickOf(container, 2)); // untick, so Select all ticks
    await fireEvent.click(screen.getByRole('checkbox', { name: /Select all|Tick all/ }));
    expect(tickOf(container, 2).checked).toBe(true);
    expect(tickOf(container, 1).checked).toBe(false);
    expect(tickOf(container, 3).checked).toBe(false);
    expect(tickOf(container, 4).checked).toBe(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Tick all likely matches' }));
    expect(tickOf(container, 1).checked).toBe(false);
    expect(tickOf(container, 3).checked).toBe(false);
    await fireEvent.click(tickOf(container, 1));
    expect(tickOf(container, 1).checked).toBe(true);
    expect(screen.getByRole('button', { name: 'Add 2 to dashboard' })).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Tick all likely matches' }));
    expect(tickOf(container, 1).checked).toBe(true);
  });

  it("the dashboards can't be read: said, and every row stays in the list", async () => {
    configError.set('HOPS is busy');
    const { container } = render(Page);
    config.set(null);
    await waitFor(() => expect(container.querySelectorAll('tbody.result').length).toBe(4));
    expect(screen.queryAllByTestId('already-tile')).toHaveLength(0);
    expect(screen.queryByTestId('already-count')).toBeNull();
    await waitFor(() => expect(document.body.textContent).toContain("Couldn't load your dashboards: HOPS is busy. So HOPS can't say which of these are already on your dashboards: none is marked, and none is ticked for you."));
    expect(container.querySelectorAll('tbody input[type="checkbox"]:checked')).toHaveLength(0);
  });

  it('dashboards read after the scan: a quiet reading line, never an alert; rows wait unticked, then are marked', async () => {
    const tiles = [dash('d1', 'Media', [tile('t2', 'Films', 'https://films.example.com')])];
    config.set(null);
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tbody.result').length).toBe(4));
    expect(screen.getByTestId('reading-dashboards').textContent).toBe('Reading your dashboards to find which of these you already have…');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(tickOf(container, 2).checked).toBe(false);
    expect(tickOf(container, 3).checked).toBe(false);
    setLayout(tiles);
    await waitFor(() => expect(markOf(container, 3)).not.toBeNull());
    expect(screen.queryAllByTestId('already-tile')).toHaveLength(1);
    expect(tickOf(container, 3).checked).toBe(false);
    await waitFor(() => expect(tickOf(container, 2).checked).toBe(true));
    expect(screen.queryByTestId('reading-dashboards')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('a failed read of the dashboards is said even while an earlier copy is used', async () => {
    configError.set('HOPS is busy');
    render(Page);
    await screen.findAllByTestId('already-tile');
    await waitFor(() => expect(document.body.textContent).toContain("Couldn't load your dashboards: HOPS is busy."));
    expect(document.body.textContent).toContain('The rows are compared with the dashboards read earlier, which may be out of date.');
  });

  it('with every shown row already on a dashboard, Tick all is off', async () => {
    one(rows()[0]);
    render(Page);
    await screen.findAllByTestId('already-tile');
    expect((screen.getByRole('checkbox', { name: /Tick all/ }) as HTMLInputElement).disabled).toBe(true);
  });
});

describe('a file check: where every address went (Task 142)', () => {
  const facts = (over: Record<string, unknown> = {}) => ({
    found: 0, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false, caddyUnreadable: false, jsonUnreadable: false,
    proxyNotPaired: 0, proxyNoAddress: 0, proxyTooDeep: 0, ...over
  });
  const entry = (group: string, address: string, words: string) => ({ group, address, words }) as LatestScan['fileEntries'][number];

  // F12: "git.example.c / om" with room to spare: `anywhere` lets a table's column shrink below its longest address.
  it("an address keeps its column wide enough for it, up to a limit, and breaks only past that", () => {
    const css = readFileSync(resolve(process.cwd(), 'src/lib/components/admin/FileCheckGroups.svelte'), 'utf8').split('<style>')[1];
    const rule = /\.address \{([^}]*)\}/.exec(css)![1];
    expect(rule).toContain('width: max-content');
    expect(rule).toMatch(/max-width: min\(/);
    expect(rule).toContain('overflow-wrap: break-word');
  });

  it("the server's counts, then each group listing its addresses with why", async () => {
    setLayout([{ id: 'd1', name: 'Media', path: '/m', position: 0, revision: 1, adminOnly: false, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
      { id: 'x', kind: 'link', name: 'Jellyfin', placement: { x: 0, y: 0 }, link: { url: 'http://jellyfin.lan/', statusCheck: false }, icon: '', size: 'medium' }] }] }]);
    serve(fileScan({
      results: [fileRow(1, 'http://wiki.lan/', 'http://wiki.lan/'), fileRow(2, 'http://jellyfin.lan/', 'http://jellyfin.lan/'), fileRow(3, '', 'http://proxy.lan/grafana/', { pathWord: true })],
      file: { ...facts({ found: 9, notRead: 1, nmapOther: 2 }), countsWords: 'Your file had 9 addresses: 2 are sites in the list below, and each other one is in a group below.' },
      fileGroupCounts: { 'same-page': 1, lookup: 1, 'no-answer': 1, 'not-page': 1, 'not-read': 3 },
      fileEntries: [
        entry('same-page', 'http://wiki.lan/old', 'Opens the same page as "http://wiki.lan/", so they share one result.'),
        entry('lookup', 'flaky.example.com', "HOPS asked for this name's address but got no answer."),
        entry('no-answer', 'http://192.0.2.4:81', 'nothing answered'),
        entry('not-page', 'http://proxy.lan', "Its page wasn't found (404)"),
        entry('not-read', 'late.example.org', 'HOPS reads at most 10,000 addresses from one file'),
      ],
    }));
    render(Page);
    const box = await screen.findByTestId('file-groups');
    expect(screen.getByTestId('file-found').textContent?.replace(/\s+/g, ' ').trim()).toBe(
      'Your file had 9 addresses: 2 are sites in the list below, and each other one is in a group below. 1 is already on your dashboards (left unticked).'
    );
    const lines = [...box.querySelectorAll('ul.lines > li')].map((li) => (li.querySelector('summary')?.textContent ?? li.textContent ?? '').replace(/\s+/g, ' ').trim());
    expect(lines).toEqual([
      'Same page as another address in your file (1)', "Names HOPS couldn't open (1)", "Didn't answer (1)",
      'Answered, but not with a page you can open (1)', 'Not read (3)',
    ]);
    expect(screen.queryByTestId('file-line-public')).toBeNull();
    const notRead = screen.getByTestId('file-line-not-read');
    expect(within(notRead).getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['Address', 'Why']);
    expect(within(notRead).getByTestId('group-listed').textContent).toBe('3 addresses, listed on 1 line.');
    expect(within(screen.getByTestId('file-line-lookup')).getAllByRole('row')[1].textContent).toContain("flaky.example.comHOPS asked for this name's address but got no answer.");
    expect(box.textContent).toContain('HOPS also found 1 site by trying the paths your file names (like /grafana).');
    expect(box.textContent).toContain("2 addresses in your file are for something other than a web page (such as a database on port 3306), so HOPS didn't check them. If one is a web page, paste its address with http:// in front, such as \"http://nas.lan:3306\", into the box on Settings › Discovery › Sites from a file, and click Check file. That doesn't work for a port browsers refuse to open, such as 22 (SSH).");
    // The row on a dashboard stays in the list, unticked, marked with where it is (Task 146).
    const mark = await screen.findByTestId('already-tile');
    expect(mark.closest('tbody')?.getAttribute('data-result-id')).toBe('2');
    await fireEvent.click(mark);
    const where = await screen.findByTestId('already-places');
    await fireEvent.click(within(where).getByRole('button', { name: /Locate/ }));
    expect(showOnDashboard).toHaveBeenCalledWith({ kind: 'tile', id: 'x', dashboardId: 'd1', dashboardPath: '/m', dashboardName: 'Media', tabId: 't', folderIds: [] });
    expect(document.querySelector<HTMLInputElement>('tbody[data-result-id="2"] input[type="checkbox"]')!.checked).toBe(false);
    expect(screen.queryByTestId('already-count')).toBeNull();
  });

  it('a proxy file keeps "Behind your proxy (0)"', async () => {
    serve(fileScan({
      results: [fileRow(1, 'http://wiki.lan/', 'http://wiki.lan/')],
      file: { ...facts({ found: 3, proxySites: 2 }), countsWords: 'Your file had 3 addresses.' },
      fileGroupCounts: { behind: 0 },
    }));
    render(Page);
    await screen.findByTestId('file-groups');
    expect(screen.getByTestId('file-line-behind').textContent?.replace(/\s+/g, ' ').trim()).toBe('Behind your proxy (0)');
  });

  it("warnings that couldn't all be saved are a failure: said in the warnings box", async () => {
    serve(fileScan({ results: [fileRow(1, 'http://wiki.lan/', 'http://wiki.lan/')], warningsLost: true, warningsLostWords: "HOPS couldn't save some of this check's warnings, so not every problem may be listed." }));
    render(Page);
    const li = await screen.findByTestId('warnings-lost');
    expect(li.textContent).toContain("HOPS couldn't save some of this check's warnings");
    expect(li.closest('.status-banner.warnings')?.getAttribute('role')).toBe('alert');
  });

  it('the warnings heading is the shared group heading, straight over its list; the server\'s words and those HOPS couldn\'t save are in it', async () => {
    serve(fileScan({ results: [fileRow(1, 'http://wiki.lan/', 'http://wiki.lan/')], warnings: [{ kind: 'x', known: true, words: 'w1' } as LatestScan['warnings'][number]] }),
      { unsavedWarnings: [{ kind: 'y', known: true, words: 'w2' } as LatestScan['warnings'][number]] });
    render(Page);
    const li = await screen.findByText('w1');
    expect(screen.getByText('w2').closest('ul')).toBe(li.closest('ul'));
    const list = li.closest('ul')!;
    expect(list.closest('.status-banner.warnings')).not.toBeNull();
    expect(list.parentElement?.className).toBe('line-group');
    const heading = list.previousElementSibling!;
    expect(heading.tagName).toBe('STRONG');
    expect(heading.className).toBe('line-group-heading');
    expect(heading.textContent).toBe('The check finished, but some things may be missing');
    for (const h of document.querySelectorAll('.line-group-heading')) expect(h.textContent).not.toMatch(/:\s*$/);
  });

  it('no warnings box when there is nothing to warn about', async () => {
    serve(fileScan({ results: [fileRow(1, 'http://wiki.lan/', 'http://wiki.lan/')] }));
    render(Page);
    await screen.findAllByText('http://wiki.lan/');
    expect(document.querySelector('.status-banner.warnings')).toBeNull();
  });

  it('a failed check with no rows says why, in the server\'s words, and that it stopped, never "No results yet"', async () => {
    serve(fileScan({ state: 'failed', failureWords: 'HOPS restarted while it was checking your file, so the check stopped' }));
    render(Page);
    expect((await screen.findByTestId('scan-failed')).textContent).toBe('HOPS restarted while it was checking your file, so the check stopped.');
    expect((await screen.findByTestId('failed-empty')).textContent).toContain('The check stopped before it found anything.');
    expect(screen.queryByText('No results yet.')).toBeNull();
  });

  it('nothing to add: says the groups above say where each address went', async () => {
    serve(fileScan({ file: { ...facts({ found: 2 }), countsWords: 'Your file had 2 addresses.' }, fileGroupCounts: { 'no-answer': 2 }, fileEntries: [entry('no-answer', 'http://192.0.2.4:81', 'nothing answered'), entry('no-answer', 'http://192.0.2.5:81', 'nothing answered')] }));
    render(Page);
    // Phase 3.7c c8: the counts line above already leads with why nothing became a result; this never repeats it.
    await waitFor(() => expect(screen.getByTestId('file-empty').textContent?.trim()).toBe('The groups above say where each address went.'));
  });

  it("what the file held can't be said: neutral words that claim no reason", async () => {
    serve(fileScan(), { problems: ["HOPS couldn't read what your file held, so it can't say where each address went."] });
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-empty').textContent?.trim()).toBe('The check finished with no sites to add. The note above says what went wrong.'));
    expect(document.body.textContent).toContain("HOPS couldn't read what your file held");
    expect(screen.queryByTestId('file-groups')).toBeNull();
  });

  it('what a file held that HOPS could not use is in the warnings', async () => {
    serve(fileScan({ file: { ...facts({ found: 1, nmapUnreadable: true, caddyUnreadable: true }), countsWords: 'Your file had 1 address.' } }));
    render(Page);
    await waitFor(() => expect(document.querySelector('.warnings')).toBeTruthy());
    const warnings = document.querySelector('.warnings')?.textContent ?? '';
    expect(warnings).toContain("This nmap file couldn't be read as nmap results");
    expect(warnings).toContain("This file looks like Caddy's JSON config, but it isn't valid JSON");
  });

  it('a check that is still running shows no counts yet', async () => {
    serve(fileScan({ state: 'running', progressDone: 1, progressTotal: 4, file: { ...facts({ found: 4 }) } }), { live: { phase: '', progressOf: 'addresses', recentHosts: [] } });
    render(Page);
    await screen.findByTestId('scan-progress');
    expect(screen.queryByTestId('file-groups')).toBeNull();
  });

  it('cancelled: says to give HOPS the file again (never "Start a new scan")', async () => {
    serve(fileScan({ state: 'cancelled' }));
    render(Page);
    await waitFor(() => expect(document.body.textContent).toContain('Check cancelled before any site answered. To check again, give HOPS the file again'));
    expect(document.body.textContent).not.toContain('Start a new scan');
  });

  it('running: Cancel check, one ProgressBar whose words say what they count, a check called a check', async () => {
    serve(fileScan({ state: 'running', progressDone: 3, progressTotal: 12 }), { live: { phase: 'Checking 12 addresses from your file…', progressOf: 'addresses', recentHosts: [] } });
    const { container } = render(Page);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Cancel check' })).toBeTruthy());
    expect(container.querySelector('[data-testid="scan-progress"] [aria-live="polite"]')?.textContent).toBe('Checked 3 of 12 addresses.');
    expect(container.querySelector('.progress-label, .dot')).toBeNull();
    expect(container.querySelector('.sub')?.classList.contains('mono')).toBe(false);
    expect(container.querySelector('h2.section-title')?.textContent?.trim()).toBe('Discovery');
    expect(container.querySelector('.scan-lede')?.textContent).toMatch(/What this check found\. Tick the sites you want/);
  });
});

// Task 116: rows from this computer's gateway say so under their address; others don't.
describe('discovery results from the gateway', () => {
  it('a gateway row carries its note; another row has none', async () => {
    m.getDiscoveryCategories.mockResolvedValue(categoryList([]));
    serve(latestScan({
      results: [
        result(1, 'https://192.168.1.1/', { host: '192.168.1.1', gatewayNote: "Your router (this computer's gateway)" }),
        result(2, 'http://10.0.0.6/', { host: '10.0.0.6' }),
      ],
    }));
    render(Page);
    const note = await screen.findByTestId('gateway-note');
    expect(note).toHaveTextContent("Your router (this computer's gateway)");
    expect(note.closest('td')!.textContent).toContain('192.168.1.1');
    expect(screen.getAllByTestId('gateway-note')).toHaveLength(1);
  });
});

// Clear (held decision 2 "a"; E1): the latest scan's results go. It is off while the scan or check runs, with why; it
// comes back when the job ends, without a reload. It asks first, in HOPS's one confirm dialog.
describe('Clear', () => {
  const clr = () => screen.getByRole('button', { name: 'Clear' }) as HTMLButtonElement;

  it('is the shared Clear: danger look, the eraser', async () => {
    serve(latestScan());
    render(Page);
    await waitFor(() => expect(clr().disabled).toBe(false));
    expect(clr()).toHaveClass('btn-danger');
    expect(clr()).toHaveAttribute('data-icon', 'mdi:eraser');
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull();
  });

  it('a running scan: off with its reason, then on when it has finished', async () => {
    m.getLatestScan
      .mockResolvedValueOnce(scanAnswer(latestScan({ state: 'running', progressTotal: 2, progressDone: 1 })))
      .mockResolvedValue(scanAnswer(latestScan({ progressTotal: 2, progressDone: 2 })));
    render(Page);
    await waitFor(() => expect(clr()).toHaveAttribute('title', 'Cancel the scan first, then clear it.'));
    expect(clr().disabled).toBe(true);
    expect(clr()).toHaveAccessibleDescription('Cancel the scan first, then clear it.');
    expect(screen.getByRole('button', { name: 'Cancel scan' })).toBeEnabled();
    await waitFor(() => expect(clr().disabled).toBe(false), { timeout: 4000 });
    expect(clr()).not.toHaveAttribute('title');
    expect(clr()).not.toHaveAccessibleDescription();
  });

  it('a running check says "check"', async () => {
    serve(fileScan({ state: 'running' }));
    render(Page);
    await waitFor(() => expect(clr()).toHaveAttribute('title', 'Cancel the check first, then clear it.'));
    expect(clr().disabled).toBe(true);
  });

  it('asks first, then clears the latest scan, says so, and the page then says there is no scan', async () => {
    serve(latestScan({ ranges: '192.0.2.0/24' }));
    m.clearScan.mockResolvedValue({ cleared: true });
    const success = vi.spyOn(toast, 'success');
    render(Page);
    await waitFor(() => expect(clr().disabled).toBe(false));
    m.getLatestScan.mockResolvedValue(scanAnswer(null)); // HOPS's answer once it is cleared
    await fireEvent.click(clr());
    expect(vi.mocked(confirm).mock.calls.at(-1)![0]).toEqual({
      title: 'Clear the latest scan?',
      message: "Its results go, and nothing else changes: your tiles stay as they are. This can't be undone.",
      confirmText: 'Clear',
      confirmStyle: 'danger',
    });
    await waitFor(() => expect(m.clearScan).toHaveBeenCalledTimes(1));
    expect(success).toHaveBeenCalledWith('Cleared the scan');
    const empty = await screen.findByTestId('no-scan');
    expect(empty.textContent?.replace(/\s+/g, ' ').trim()).toBe("No scan yet, or you cleared the last one. Click New scan to find what's running on your home network, or Sites from a file to check a list you already have.");
    expect(document.querySelectorAll('tbody.result')).toHaveLength(0);
    expect(clr().disabled).toBe(true);
    expect(diagnosticsButton().disabled).toBe(true);
    expect(goto).not.toHaveBeenCalled(); // it is this page
    success.mockRestore();
  });

  it('a check: asks about the latest check, and says "Cleared the check"', async () => {
    serve(fileScan());
    m.clearScan.mockResolvedValue({ cleared: true });
    const success = vi.spyOn(toast, 'success');
    render(Page);
    await waitFor(() => expect(clr().disabled).toBe(false));
    m.getLatestScan.mockResolvedValue(scanAnswer(null));
    await fireEvent.click(clr());
    expect(vi.mocked(confirm).mock.calls.at(-1)![0]).toMatchObject({ title: 'Clear the latest check?', confirmText: 'Clear' });
    await waitFor(() => expect(success).toHaveBeenCalledWith('Cleared the check'));
    success.mockRestore();
  });

  it('answered No: nothing is cleared, and the results stay', async () => {
    vi.mocked(confirm).mockResolvedValueOnce(false);
    serve(latestScan());
    const { container } = render(Page);
    await waitFor(() => expect(clr().disabled).toBe(false));
    const rows = container.querySelectorAll('tbody.result').length;
    await fireEvent.click(clr());
    await waitFor(() => expect(confirm).toHaveBeenCalled());
    expect(m.clearScan).not.toHaveBeenCalled();
    expect(container.querySelectorAll('tbody.result')).toHaveLength(rows);
    expect(screen.queryByTestId('no-scan')).toBeNull();
  });

  it("a Clear HOPS refuses (still running, or it failed) is said, and the results stay", async () => {
    for (const why of ['This scan is still running. Cancel the scan first, then clear it.', "HOPS couldn't clear the scan."]) {
      serve(latestScan({ results: [result(1, 'http://10.0.0.5/')] }));
      m.clearScan.mockReset();
      m.clearScan.mockRejectedValue(new Error(why));
      const error = vi.spyOn(toast, 'error');
      const r = render(Page);
      await waitFor(() => expect(clr().disabled).toBe(false));
      await fireEvent.click(clr());
      await waitFor(() => expect(error).toHaveBeenCalledWith(`Couldn't clear the scan: ${why}`));
      expect(scanLine()).not.toBeNull(); // the scan is still shown
      expect(r.container.querySelectorAll('tbody.result')).toHaveLength(1);
      expect(screen.queryByTestId('no-scan')).toBeNull();
      expect(goto).not.toHaveBeenCalledWith('/settings/discovery');
      error.mockRestore();
      r.unmount();
    }
  });
});

describe('out-of-time warning and Cancel', () => {
  const words = 'HOPS ran out of time checking 192.168.1.8 and 192.168.1.13, so it may not have recognised every app on them.';

  it('names the machines and links to Diagnostics', async () => {
    serve(latestScan({ outOfTimeWords: words }));
    render(Page);
    const li = await screen.findByTestId('out-of-time-warning');
    expect(li.textContent!.replace(/\s+/g, ' ').trim()).toBe(`${words} See what HOPS couldn't finish on Settings › Discovery › Diagnostics.`);
    expect(within(li).getByRole('link', { name: 'Settings › Discovery › Diagnostics' })).toHaveAttribute('href', '/settings/discovery/diagnostics#out-of-time');
  });

  it('no machines ran out of time: no such warning', async () => {
    serve(latestScan());
    render(Page);
    await screen.findByRole('button', { name: 'Clear' });
    expect(screen.queryByTestId('out-of-time-warning')).toBeNull();
  });

  it('a Cancel that found nothing running says what happened, never "Cancelled"', async () => {
    const info = vi.spyOn(toast, 'info');
    const success = vi.spyOn(toast, 'success');
    serve(latestScan({ state: 'running', progressTotal: 2, progressDone: 1 }));
    m.cancelLatestScan.mockResolvedValue({ result: 'stopped', message: 'HOPS had already stopped working on this scan, so it is marked as failed. If you need it, click New scan on Settings › Discovery to scan again.' });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Cancel scan' }));
    await waitFor(() => expect(info).toHaveBeenCalledWith('HOPS had already stopped working on this scan, so it is marked as failed. If you need it, click New scan on Settings › Discovery to scan again.'));
    expect(m.cancelLatestScan).toHaveBeenCalledTimes(1);
    expect(success).not.toHaveBeenCalledWith(expect.stringMatching(/Cancelled/));
    info.mockRestore();
    success.mockRestore();
  });
});

// Task 138: Your domain. Each row whose link by name was tried says what happened under its link (the server's words);
// the address stays one click away; the summary counts the outcomes.
describe('discovery results: links on your domain', () => {
  const same = result(1, 'https://proxmox.example.com/', { host: '192.0.2.3', port: 8006,
    domain: { outcome: 'same', name: 'proxmox.example.com', url: 'https://proxmox.example.com/', addressUrl: 'https://192.0.2.3:8006/', words: 'proxmox.example.com: same app, using it' } });
  const none = result(2, 'http://192.0.2.4:5432/', { host: '192.0.2.4',
    domain: { outcome: 'no-answer', name: 'postgres.example.com', url: 'https://postgres.example.com/', addressUrl: 'http://192.0.2.4:5432/', why: 'no such name', words: 'postgres.example.com: no answer (no such name), using the address' } });
  const fallback = result(4, 'http://192.0.2.6/', { host: '192.0.2.6', detector: 'core/http-fallback', notRecognised: true,
    domain: { outcome: 'not-tried', name: 'photos.example.com', url: 'https://photos.example.com/', addressUrl: 'http://192.0.2.6/', words: "not tried: HOPS can't tell which app this is, so it can't check photos.example.com" } });

  it('says each outcome under the link, and counts them', async () => {
    serve(latestScan({ ranges: '192.0.2.0/24', results: [same, none, result(3, 'http://192.0.2.5/'), fallback] }));
    render(Page);
    const notes = await screen.findAllByTestId('domain-note');
    expect(notes.map((n) => n.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      'proxmox.example.com: same app, using it Use the address instead',
      'postgres.example.com: no answer (no such name), using the address',
      "not tried: HOPS can't tell which app this is, so it can't check photos.example.com",
    ]);
    expect(screen.getByTestId('domain-summary').textContent).toMatch(
      /3 rows have a machine name\. 1 is the same app and uses the link by name, 1 had no answer, 1 wasn't tried: HOPS can't tell which app it is\./
    );
  });

  it('switches the row back to its address, and saves it as a typed address is saved', async () => {
    serve(latestScan({ results: [same] }));
    m.setResult.mockImplementation(async (id: number, body: { edits?: Edits }) => {
      const r = rowAsChanged(id, body);
      return { result: { ...r.result, domain: { ...same.domain!, words: 'proxmox.example.com: same app; using the address (your choice)' } } };
    });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /^Use the address instead, for / }));
    await waitFor(() => expect(m.setResult).toHaveBeenCalledWith(1, { edits: expect.objectContaining({ url: 'https://192.0.2.3:8006/' }) }));
    expect(screen.getByLabelText(/^Tile address for /)).toHaveValue('https://192.0.2.3:8006/');
    expect(await screen.findByRole('button', { name: /^Use proxmox\.example\.com instead, for / })).toBeTruthy();
    await waitFor(() => expect(screen.getByTestId('domain-note').textContent).toContain('same app; using the address (your choice)'));
  });

  it('a scan that tried links on a domain with no named row says so', async () => {
    serve(latestScan({ intensity: 'passive', domainTried: 'example.com', results: [result(3, 'http://192.0.2.5/')] }));
    render(Page);
    expect((await screen.findByTestId('domain-summary')).textContent).toContain('Your domain: no row had a machine name, so no link by name was tried.');
  });

  it('a stopped scan with no named row says it ended early; a running one says nothing yet', async () => {
    serve(latestScan({ state: 'cancelled', domainTried: 'example.com', results: [result(3, 'http://192.0.2.5/')] }));
    const first = render(Page);
    expect((await screen.findByTestId('domain-summary')).textContent).toContain('the scan ended before any machine with a name was checked');
    first.unmount();
    serve(latestScan({ ranges: '192.0.2.0/24', state: 'running', domainTried: 'example.com', results: [result(3, 'http://192.0.2.5/')] }));
    render(Page);
    await screen.findAllByText(/192\.0\.2\.0\/24/);
    expect(screen.queryByTestId('domain-summary')).toBeNull();
  });

  it('says nothing when no link was tried', async () => {
    serve(latestScan({ ranges: '192.0.2.0/24', results: [result(3, 'http://192.0.2.5/')] }));
    render(Page);
    await screen.findAllByText(/192\.0\.2\.0\/24/);
    expect(screen.queryByTestId('domain-summary')).toBeNull();
    expect(screen.queryByTestId('domain-note')).toBeNull();
  });
});

// Task 140: a scan carries its own Your domain: the header says it, and Re-scan and Edit & re-scan take it along like
// the scan's other options.
describe("discovery results: the scan's own domain", () => {
  const header = () => document.querySelector('.sub')?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

  it('the header says "Your domain: <value>" when the scan had one, and nothing when it had none', async () => {
    serve(latestScan({ ranges: '192.0.2.0/24', domainTried: 'example.com' }));
    const r = render(Page);
    await waitFor(() => expect(header()).toContain('192.0.2.0/24 · Light scan ·'));
    expect(header()).toContain('· Your domain: example.com');
    r.unmount();
    serve(latestScan({ ranges: '192.0.2.0/24' }));
    render(Page);
    await waitFor(() => expect(header()).toContain('192.0.2.0/24'));
    expect(header()).not.toContain('Your domain');
  });

  it("Re-scan starts a new scan with the scan's addresses, kind and own domain, then shows it", async () => {
    serve(latestScan({ ranges: '192.0.2.0/24', domainTried: 'example.com' }));
    m.startScan.mockResolvedValue({});
    const success = vi.spyOn(toast, 'success');
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Re-scan' }));
    await waitFor(() => expect(m.startScan).toHaveBeenCalledTimes(1));
    expect(m.startScan.mock.calls[0][0]).toEqual({ ranges: '192.0.2.0/24', intensity: 'light', domain: 'example.com' });
    await waitFor(() => expect(success).toHaveBeenCalledWith('Started a new scan with the same settings'));
    await waitFor(() => expect(m.getLatestScan.mock.calls.length).toBeGreaterThan(1));
    success.mockRestore();
  });

  it('Re-scan refused on the domain says why and where to change it', async () => {
    serve(latestScan({ domainTried: 'example.com' }));
    m.startScan.mockRejectedValue(new api.FieldError('A domain has only letters, numbers, hyphens and dots.', 'domain'));
    const error = vi.spyOn(toast, 'error');
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Re-scan' }));
    await waitFor(() =>
      expect(error).toHaveBeenCalledWith("Couldn't start the new scan: A domain has only letters, numbers, hyphens and dots. Click Edit & re-scan to change Your domain.")
    );
    error.mockRestore();
  });

  it("Edit & re-scan opens New scan with the scan's addresses, kind and own domain", async () => {
    serve(latestScan({ ranges: '192.0.2.0/24', domainTried: 'example.com' }));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Edit & re-scan' }));
    await waitFor(() => expect(goto).toHaveBeenCalled());
    const url = new URL(String(vi.mocked(goto).mock.calls.at(-1)![0]), 'http://localhost');
    expect(url.pathname).toBe('/settings/discovery/new');
    expect(url.searchParams.get('domain')).toBe('example.com');
    expect(url.searchParams.get('targets')).toBe('192.0.2.0/24');
    expect(url.searchParams.get('intensity')).toBe('light');
  });
});
