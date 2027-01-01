import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/stores/auth.ts', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  uploadFileCheck: vi.fn(),
}));

import * as api from '#lib/utils/api.ts';
import type { FileCheckAnswer, LatestScan } from '#lib/utils/api.ts';
import type { FileFacts } from '#lib/generated/wire.ts';
import { goto } from '$app/navigation';
import Page from './+page.svelte';
import { get } from 'svelte/store';
import { guardNavigation, pageUnsaved } from '#lib/stores/editSession.ts';
import { closeConfirmModal, confirmModalState } from '#lib/stores/confirmModal.ts';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
const gotoMock = goto as unknown as ReturnType<typeof vi.fn>;

// POST /api/discovery/scan/file's answer (phase 3.7b): what the file held, and the check it started (the latest scan).
function upload(over: Partial<FileFacts> = {}, rest: { started?: boolean; messages?: string[] } = { started: true }): FileCheckAnswer {
  const upload: FileFacts = {
    found: 12, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false, caddyUnreadable: false, jsonUnreadable: false,
    proxyNotPaired: 0, proxyNoAddress: 0, proxyTooDeep: 0, ...over
  };
  return { upload, messages: rest.messages ?? [], ...(rest.started ? { scan: { state: 'running' } as LatestScan } : {}) };
}

const pageText = () => document.body.textContent ?? '';

// GET /api/upload-limits: Sites from a file reads up to Largest import file (owner 2026-12-12, phase 3.7c c2b).
let importLimit: number | 'unreadable' = 50 * 1024 * 1024;
beforeEach(() => {
  m.uploadFileCheck.mockReset();
  gotoMock.mockClear();
  importLimit = 50 * 1024 * 1024;
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (String(url).endsWith('/api/upload-limits') && importLimit !== 'unreadable') {
      return new Response(JSON.stringify({ import: importLimit, background: 1, icon: 1, backup: 1 }), { status: 200 });
    }
    throw new TypeError('Failed to fetch');
  }));
});

async function paste(text: string) {
  render(Page);
  await waitFor(() => expect(screen.getByLabelText('or paste the text here:')).toBeTruthy());
  await fireEvent.input(screen.getByLabelText('or paste the text here:'), { target: { value: text } });
  await fireEvent.click(screen.getByRole('button', { name: 'Check file' }));
}

// Task 142 / phase 3.7c c8: the top of the page says how many addresses HOPS checks, internet sites included, that a
// new check replaces the latest scan or check, and that HOPS never keeps the file.
const LEAD = 'Already have a list of your sites somewhere? Give HOPS the file and it checks up to 1,000 addresses from it (any more are listed under Not checked), the same way a scan does. A new check replaces your latest scan or check; its results show on Settings › Discovery. HOPS never keeps the file itself: to check again later, give it the file again.';
const ABOUT = "Any text file up to 50 MB (the Largest import file setting, on Settings › Global settings › Uploads). HOPS checks the web addresses in it, on your home network or on the internet: it opens each page to read its name and icon (the icon is saved in HOPS only when you add the site). An internet site's security certificate is checked: if it isn't valid, its row is named by its address and HOPS uses nothing from its page. It checks up to 1,000 addresses from one file and lists the rest as not checked. Each address that answers with a page is a result of its own; addresses that open the same page share one. Behind a reverse proxy, a site's name is used, not the address it forwards to. A site is already on your dashboards when a tile there has the address HOPS found for it (its row is marked Added), or when a tile there has the address you typed as its Tile address, one of the row's Other addresses, or any of these as its away link (its row is marked Already a tile).";
const SOURCES = [
  'Browser bookmarks: Chrome, Edge or Firefox: Bookmarks › Export (an .html file), or a Windows favourite (a .url file). Only each bookmark\'s address is read.',
  'Reverse proxy settings: Caddy (a Caddyfile or its JSON config), an nginx .conf, Traefik rules or Traefik labels in a Docker Compose file, an HAProxy or Apache config, an Nginx Proxy Manager export.',
  "Local DNS or DHCP lists: a hosts file, Pi-hole or AdGuard local DNS records, Pi-hole's settings file (pihole.toml), an Unbound or dnsmasq config, your router's DHCP list (its IP addresses are read, and names with a dot in them, such as printer.lan, each tried on ports 80 and 443).",
  'nmap results: the file from -oX or -oG.',
  'Anything else: any text with addresses in it, e.g. a notes file or a spreadsheet saved as CSV.',
];
// Phase 3.7c c8 (owner 2026-12-12): after Upload a file, the box shows the start of the file, read-only.
const SHOWN_HINT = 'This is the start of the file you chose. Check file reads all of it. To paste text instead, remove the file (×).';
const NOT_TEXT = "HOPS can't show the start of this file: it doesn't look like text. Check file still sends it, and HOPS says what it found in it. To paste text instead, remove the file (×).";
const READING = "HOPS is reading your file. A big file can take a few minutes on a small computer, such as a Raspberry Pi: keep this page open until it's done.";
const squash = (t: string | null | undefined) => (t ?? '').replace(/\s+/g, ' ').trim();

describe('Sites from a file', () => {
  it('says it looks only at this file and never keeps it, which sources and which formats', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sources')).toBeTruthy());
    expect(squash(screen.getByTestId('file-sites-lede').textContent)).toBe(LEAD);
    expect(squash(screen.getByTestId('file-sources').querySelector('.formats-title')?.textContent)).toBe('What you can use:');
    const rows = [...screen.getByTestId('file-sources').querySelectorAll('li')].map((li) => squash(li.textContent));
    expect(rows).toEqual(SOURCES);
    await waitFor(() => expect(squash(screen.getByTestId('file-sites-about').textContent)).toBe(ABOUT));
  });

  it("says the limit's setting and where it is, without a size, when the limit can't be read", async () => {
    importLimit = 'unreadable';
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-about')).toBeTruthy());
    await waitFor(() => expect(squash(screen.getByTestId('file-sites-about').textContent)).toMatch(
      /^Any text file up to the size set in Largest import file, on Settings › Global settings › Uploads\. HOPS checks the web addresses in it/));
  });

  it('keeps no list between checks: no remembered addresses, no Check again, no Forget', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-input-area')).toBeTruthy());
    expect(screen.queryByTestId('remembered')).toBeNull();
    expect(pageText()).not.toMatch(/remember/i);
    expect(screen.queryByRole('button', { name: /Check (now|again)|Forget/ })).toBeNull();
  });

  it('one input area: Upload a file or paste the text, then one primary Check file; no page buttons', async () => {
    render(Page);
    const area = await waitFor(() => screen.getByTestId('file-input-area'));
    expect(area.querySelectorAll('textarea')).toHaveLength(1);
    expect(document.querySelectorAll('textarea')).toHaveLength(1);
    const buttons = [...area.querySelectorAll('button')].map((b) => squash(b.textContent));
    expect(buttons).toEqual(['Upload a file', 'Check file']);
    expect(area.querySelector('[data-testid="file-sites-input"]')).toBeTruthy();
    // The "or" follows its first half (Upload a file), on the same row.
    expect(squash(area.querySelector('.choose-row')?.textContent)).toBe('Upload a file or paste the text here:');
    const find = screen.getByRole('button', { name: 'Check file' });
    expect(find.className).toMatch(/primary/);
    expect(document.querySelector('.section-actions')).toBeNull();
    expect(screen.queryByRole('button', { name: /Check (now|again)/ })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Forget these' })).toBeNull();
  });

  it('paste: Check file sends the pasted text and goes to the check\'s results page', async () => {
    m.uploadFileCheck.mockResolvedValue(upload());
    await paste('http://wiki.lan\nnas.lan:5001');
    await waitFor(() => expect(m.uploadFileCheck).toHaveBeenCalledWith('http://wiki.lan\nnas.lan:5001'));
    await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/settings/discovery'));
    expect(screen.queryByTestId('upload-report')).toBeNull();
  });

  it('Upload a file only fills the input area (name and size, ×); Check file sends it and goes to the results', async () => {
    m.uploadFileCheck.mockResolvedValue(upload());
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-input')).toBeTruthy());
    const find = screen.getByRole('button', { name: 'Check file' }) as HTMLButtonElement;
    expect(find.disabled).toBe(true);
    const f = new File(['http://wiki.lan'], 'bookmarks.html');
    // The file is sent as itself (3.7c review S2): never read into text here.
    const read = vi.spyOn(f, 'text');
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [f] } });
    // Choosing starts nothing: the file is shown, and the paste box is off (the file is what is read).
    await waitFor(() => expect(squash(screen.getByTestId('chosen-file').textContent)).toBe('bookmarks.html (15 bytes)'));
    expect(m.uploadFileCheck).not.toHaveBeenCalled();
    expect((screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement).disabled).toBe(true);
    expect(screen.getByTestId('chosen-hint').textContent).toBe(SHOWN_HINT);
    expect(find.disabled).toBe(false);
    await fireEvent.click(find);
    await waitFor(() => expect(m.uploadFileCheck).toHaveBeenCalledWith(f));
    expect(read).not.toHaveBeenCalled();
    await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/settings/discovery'));
  });

  it('a file that can no longer be read when Check file is clicked is said as itself, and nothing is sent', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-input')).toBeTruthy());
    const f = new File(['http://wiki.lan'], 'bookmarks.html');
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [f] } });
    await waitFor(() => expect(screen.getByTestId('chosen-file')).toBeTruthy());
    // Deleted since it was chosen: the browser can't read it any more.
    vi.spyOn(f, 'slice').mockReturnValue({ arrayBuffer: () => Promise.reject(new Error('The file could not be read.')) } as unknown as Blob);
    await fireEvent.click(screen.getByRole('button', { name: 'Check file' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('Couldn\'t read "bookmarks.html": The file could not be read.'));
    expect(m.uploadFileCheck).not.toHaveBeenCalled();
  });

  it('a chosen file can be removed; the pasted text is then what Check file sends', async () => {
    m.uploadFileCheck.mockResolvedValue(upload());
    render(Page);
    const box = await waitFor(() => screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement);
    await fireEvent.input(box, { target: { value: 'nas.lan' } });
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [new File(['grafana.lan'], 'notes.txt')] } });
    await waitFor(() => expect(box.disabled).toBe(true));
    await fireEvent.click(screen.getByRole('button', { name: 'Remove notes.txt' }));
    await waitFor(() => expect(screen.queryByTestId('chosen-file')).toBeNull());
    expect(box.disabled).toBe(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Check file' }));
    await waitFor(() => expect(m.uploadFileCheck).toHaveBeenCalledWith('nas.lan'));
  });

  it('no addresses: said plainly here, and nowhere to go', async () => {
    m.uploadFileCheck.mockResolvedValue(upload({ found: 0 }, { messages: ['No addresses found in this file.'] }));
    await paste('just words');
    await waitFor(() => expect(pageText()).toContain('No addresses found in this file.'));
    expect(gotoMock).not.toHaveBeenCalled();
    expect(pageText()).not.toContain('Found 0');
  });

  it('a refused upload is shown on the page and takes the focus', async () => {
    m.uploadFileCheck.mockRejectedValue(new Error('HOPS is already reading another file. Try again in a moment.'));
    await paste('http://wiki.lan');
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe("Couldn't check the addresses in your file: HOPS is already reading another file. Try again in a moment."));
    await waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('alert'));
    expect(screen.getByTestId('upload-announce').textContent).toContain("Couldn't check the addresses in your file");
  });

  it('a file over the Largest import file setting is refused before it is sent, saying the setting and where', async () => {
    importLimit = 1024 * 1024;
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-input')).toBeTruthy());
    const big = new File(['x'], 'big.html');
    Object.defineProperty(big, 'size', { value: 1.5 * 1024 * 1024 });
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [big] } });
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(
      'Couldn\'t read "big.html": This file is 1.5 MB, but the largest file HOPS reads is 1 MB. Choose a smaller file, ' +
      'paste only the part with the addresses, or raise Largest import file on Settings › Global settings › Uploads.'));
    expect(screen.queryByTestId('chosen-file')).toBeNull();
    expect(m.uploadFileCheck).not.toHaveBeenCalled();
  });

  it('a file bigger than the old 5 MB is taken at the default 50 MB', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-input')).toBeTruthy());
    const f = new File(['x'], 'bookmarks.html');
    Object.defineProperty(f, 'size', { value: 6 * 1024 * 1024 });
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [f] } });
    await waitFor(() => expect(screen.getByTestId('chosen-file')).toBeTruthy());
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('after an upload whose check HOPS could not show, the report takes the focus and its words are read out', async () => {
    const why = "HOPS is checking the addresses in your file, but couldn't load the check to show it here. Open Settings › Discovery to see it.";
    m.uploadFileCheck.mockResolvedValue(upload({}, { messages: [why] }));
    await paste('http://wiki.lan');
    await waitFor(() => expect(document.activeElement?.textContent).toBe('Found 12 addresses in the file.'));
    expect(screen.getByTestId('upload-report').hasAttribute('data-upload-results')).toBe(true);
    expect(screen.getByRole('button', { name: 'Dismiss' })).toBeTruthy();
    expect(screen.getByTestId('upload-announce').textContent).toContain('Found 12 addresses in the file.');
    expect(pageText()).toContain(why);
    expect(gotoMock).not.toHaveBeenCalled();
  });

  // Phase 3.7b: a scan or check running refuses the file (409, the server's words): the alert says so, nothing is
  // kept, and the file stays chosen to give again.
  it('busy: a running scan is said, nothing is kept, and the file stays chosen to give again', async () => {
    m.uploadFileCheck.mockRejectedValue(new Error('A network scan is running. Wait for it to finish, or click Cancel scan on Settings › Discovery, then click Check file again.'));
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-sites-input')).toBeTruthy());
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [new File(['http://wiki.lan'], 'bookmarks.html')] } });
    // The file is taken once its size is checked against the limit (GET /api/upload-limits).
    await waitFor(() => expect(screen.getByTestId('chosen-file')).toBeTruthy());
    await fireEvent.click(screen.getByRole('button', { name: 'Check file' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(
      "Couldn't check the addresses in your file: A network scan is running. Wait for it to finish, or click Cancel scan on Settings › Discovery, then click Check file again."
    ));
    expect(gotoMock).not.toHaveBeenCalled();
    expect(screen.queryByTestId('upload-report')).toBeNull();
    expect(screen.getByTestId('chosen-file')).toBeTruthy();
  });

  it('a chosen file: the box shows its first 20 lines, read-only, with a "…" line when there is more; × brings the pasted text back', async () => {
    render(Page);
    const box = await waitFor(() => screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement);
    await fireEvent.input(box, { target: { value: 'nas.lan' } });
    const lines = Array.from({ length: 25 }, (_, i) => `http://site${i + 1}.lan`);
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [new File([lines.join('\r\n')], 'notes.txt')] } });
    await waitFor(() => expect(box.value).toBe([...lines.slice(0, 20), '…'].join('\n')));
    expect(box.disabled).toBe(true);
    expect(screen.getByTestId('chosen-hint').textContent).toBe(SHOWN_HINT);
    expect(box.getAttribute('aria-describedby')).toBe('file-sites-chosen-hint');
    await fireEvent.click(screen.getByRole('button', { name: 'Remove notes.txt' }));
    await waitFor(() => expect(box.value).toBe('nas.lan'));
    expect(box.disabled).toBe(false);
    expect(screen.queryByTestId('chosen-hint')).toBeNull();
  });

  it('a short file shows whole, with no "…" line', async () => {
    render(Page);
    const box = await waitFor(() => screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement);
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [new File(['grafana.lan\nnas.lan\n'], 'notes.txt')] } });
    await waitFor(() => expect(box.value).toBe('grafana.lan\nnas.lan\n'));
  });

  it('only the first 8 KB is read to show it, never the whole file; Check file then sends all of it', async () => {
    m.uploadFileCheck.mockResolvedValue(upload());
    render(Page);
    const box = await waitFor(() => screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement);
    // One long line past 8 KB: the box shows its first 8 KB and a "…" line.
    const whole = 'http://wiki.lan/' + 'a'.repeat(20000);
    const f = new File([whole], 'one-line.txt');
    const slice = vi.spyOn(f, 'slice');
    const text = vi.spyOn(f, 'text');
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [f] } });
    await waitFor(() => expect(box.value).toBe(whole.slice(0, 8192) + '\n…'));
    expect(slice).toHaveBeenCalledWith(0, 8192);
    expect(text).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Check file' }));
    await waitFor(() => expect(m.uploadFileCheck).toHaveBeenCalledWith(f)); // the file itself, all of it
  });

  it("a file that isn't text: the box stays empty, the hint says why, and Check file still sends it", async () => {
    m.uploadFileCheck.mockResolvedValue(upload());
    render(Page);
    const box = await waitFor(() => screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement);
    const f = new File(['PK\u0003\u0004\u0000\u0000http://wiki.lan'], 'export.zip');
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [f] } });
    await waitFor(() => expect(screen.getByTestId('chosen-hint').textContent).toBe(NOT_TEXT));
    expect(box.value).toBe('');
    expect(box.disabled).toBe(true);
    await fireEvent.click(screen.getByRole('button', { name: 'Check file' }));
    await waitFor(() => expect(m.uploadFileCheck).toHaveBeenCalledWith(f));
  });

  it("the browser can't read the chosen file: said in the page's alert, and the file isn't kept", async () => {
    render(Page);
    const box = await waitFor(() => screen.getByLabelText('or paste the text here:') as HTMLTextAreaElement);
    const f = new File(['x'], 'gone.txt');
    vi.spyOn(f, 'slice').mockImplementation(() => { throw new Error('The file could not be read'); });
    await fireEvent.change(screen.getByTestId('file-sites-input'), { target: { files: [f] } });
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('Couldn\'t read "gone.txt": The file could not be read'));
    expect(screen.queryByTestId('chosen-file')).toBeNull();
    expect(box.value).toBe('');
    expect(box.disabled).toBe(false);
  });

  it('while HOPS reads the file, the button says Checking… and a line says a big file can take minutes', async () => {
    let answer: (a: FileCheckAnswer) => void = () => {};
    m.uploadFileCheck.mockReturnValue(new Promise<FileCheckAnswer>((r) => { answer = r; }));
    await paste('http://wiki.lan');
    await waitFor(() => expect(squash(screen.getByTestId('file-reading').textContent)).toBe(READING));
    expect(screen.getByTestId('file-reading').getAttribute('role')).toBe('status');
    expect(screen.getByRole('button', { name: 'Checking…' })).toBeTruthy();
    answer(upload());
    await waitFor(() => expect(screen.queryByTestId('file-reading')).toBeNull());
  });

  it('the page text uses HOPS words', async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId('file-input-area')).toBeTruthy());
    const text = pageText().toLowerCase();
    for (const w of ['fingerprint', 'box', 'block', 'item']) expect(text).not.toMatch(new RegExp(`\\b${w}`));
  });
});

// Tenet 5 and 12: what was typed or chosen here is not lost without a question, as on the other pages.
describe('Sites from a file: leaving with something not checked yet', () => {
  it('a pasted list is unsaved until it is cleared or its check starts; leaving asks', async () => {
    render(Page);
    const box = await screen.findByLabelText('or paste the text here:');
    expect(get(pageUnsaved)).toBe(false);
    await fireEvent.input(box, { target: { value: 'http://nas.example.lan' } });
    expect(get(pageUnsaved)).toBe(true);
    const cancel = vi.fn();
    expect(guardNavigation({ willUnload: false, type: 'link', to: { url: new URL('http://localhost/settings/logs') }, cancel }, async () => {})).toBe(true);
    expect(cancel).toHaveBeenCalled();
    expect(get(confirmModalState).options?.title).toBe('Unsaved changes');
    closeConfirmModal(false);
    await fireEvent.input(box, { target: { value: ' ' } });
    expect(get(pageUnsaved)).toBe(false);
  });
  it('a check that starts goes to its results without asking; one that fails keeps the text, unsaved', async () => {
    m.uploadFileCheck.mockRejectedValueOnce(new Error('HOPS is busy.'));
    await paste('http://nas.example.lan');
    await screen.findByRole('alert');
    expect(get(pageUnsaved)).toBe(true);
    let atGoto: boolean | undefined;
    gotoMock.mockImplementationOnce(async () => { atGoto = get(pageUnsaved); });
    m.uploadFileCheck.mockResolvedValueOnce(upload());
    await fireEvent.click(screen.getByRole('button', { name: 'Check file' }));
    await waitFor(() => expect(gotoMock).toHaveBeenCalled());
    expect(atGoto).toBe(false);
  });
});
