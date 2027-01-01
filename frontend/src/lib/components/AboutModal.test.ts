import { readFileSync } from 'fs';
import { join } from 'path';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('#lib/utils/api.ts', () => ({
  getBackendVersion: vi.fn(async () => ({ version: '3.0.0' })),
  getAbout: vi.fn(async () => ({ dataDir: '/var/lib/hops' })),
  getLatestVersion: vi.fn(async () => ({ state: 'current', current: '3.0.0', latest: '3.0.0', checkedAt: new Date().toISOString(), stale: false })),
  checkLatestVersionNow: vi.fn(async () => ({ state: 'current', current: '3.0.0', latest: '3.0.0', checkedAt: new Date().toISOString(), stale: false })),
  setSessionExpiredHandler: vi.fn(),
  HttpStatusError: class HttpStatusError extends Error {
    constructor(message: string, public readonly status: number) {
      super(message);
    }
  }
}));
import { render, screen, within } from '@testing-library/svelte';
import AboutModal from './AboutModal.svelte';
import { offlineCopy } from '#lib/stores/offlineCopy.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { getAbout, getBackendVersion, getLatestVersion, checkLatestVersionNow, HttpStatusError } from '#lib/utils/api.ts';
import { fireEvent, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { NO_REASON } from '#lib/utils/errors.ts';

const ABOUT_FEATURES = [
  'Everything set in the browser: no config files',
  'Multiple dashboards, each with its own tabs',
  'Folders inside folders, in 7 looks',
  'Tiles in 5 sizes: drag and drop, tick several, undo and redo',
  'Link, SSH, remote script and note tiles',
  'Run scripts on your computers through the HOPS helper',
  'Search every dashboard; keyboard navigation',
  'Home and away addresses',
  '8 theme presets, dark, light or auto, previewed live',
  'Backgrounds and slideshows on dashboards, tabs and folders',
  'About 16,940 built-in icons plus your own, all kept inside HOPS, so they always show, with or without the internet',
  'Text size and Recently used, chosen per browser',
  'Animations and date style, set once for everyone',
  'Status checks you turn on per tile',
  'Network discovery of 90+ homelab services',
  'Dead link and duplicate finder',
  'Add to HOPS bookmark for any web page',
  'Automatic backups; download, upload and restore',
  'Export and import; tiles from Homer, Dashy and Heimdall',
  "An offline copy when HOPS can't be reached (over https)",
  "Dashboard QR codes and your phone's home screen",
  "Viewing needs no password; changing anything, and running remote script tiles, needs the admin's (unless a tile lets visitors)",
  'Check for a newer HOPS when you ask',
  'Restart HOPS from Settings'
];

const ABOUT_GROUPS = ['Build', 'Look', 'Find and check', 'Keep and share'];

// What HOPS is built with: the numbers in frontend/package.json, so an update can't leave this line behind (A28-7).
it('names the versions HOPS is built with', () => {
  const pkg = JSON.parse(readFileSync(join(process.cwd(), 'package.json'), 'utf8'));
  const major = (name: string) => /\d+/.exec(pkg.devDependencies?.[name] ?? pkg.dependencies?.[name])![0];
  render(AboutModal, { onClose: () => {} });
  expect(screen.getByText(/^Built with /).textContent).toBe(
    `Built with SvelteKit ${major('@sveltejs/kit')}, Svelte ${major('svelte')}, Go, and SQLite`);
});

describe('AboutModal features', () => {
  it("lists 3.2's features in four groups, and nothing about shapes or the upgrade", () => {
    render(AboutModal, { onClose: () => {} });
    const list = screen.getByRole('heading', { name: 'Features' }).parentElement!;
    const items = within(list).getAllByRole('listitem');
    expect(items.map((li) => li.textContent?.trim())).toEqual(ABOUT_FEATURES);
    expect(within(list).getAllByRole('heading', { level: 3 }).map((h) => h.textContent?.trim())).toEqual(ABOUT_GROUPS);
    expect(list.textContent).not.toMatch(/shape|v2|upgrade|migrat/i);
  });
});

describe('AboutModal data folder', () => {
  it('shows the data folder the server reports', async () => {
    isAuthenticated.set(true);
    render(AboutModal, { onClose: () => {} });
    expect(await screen.findByText('/var/lib/hops')).toBeTruthy();
    expect(screen.getByText(/Data folder:/)).toBeTruthy();
    isAuthenticated.set(false);
  });

  // Task 199 (B6): the data folder line has the same couldn't-load look as the version line (tenet 12): HOPS's
  // reason, or that it can't be reached, and Retry, which asks again.
  it("can't read the data folder: HOPS's reason and Retry, the shared look", async () => {
    isAuthenticated.set(true);
    vi.mocked(getAbout).mockRejectedValueOnce(new HttpStatusError('HOPS could not read its database', 500));
    render(AboutModal, { onClose: () => {} });
    const alert = await screen.findByRole('alert');
    expect(alert.hasAttribute('data-load-error')).toBe(true);
    expect(alert.textContent).toContain("Couldn't load the data folder: HOPS could not read its database.");
    expect(screen.queryByText(/Reload the page|HOPS didn't say/)).toBeNull();
    vi.mocked(getAbout).mockResolvedValueOnce({ dataDir: '/var/lib/hops' });
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }));
    expect(await screen.findByText('/var/lib/hops')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    isAuthenticated.set(false);
  });

  it("can't reach HOPS for the data folder: says so, with Retry", async () => {
    isAuthenticated.set(true);
    vi.mocked(getAbout).mockRejectedValueOnce(new TypeError('Failed to fetch'));
    render(AboutModal, { onClose: () => {} });
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain("Couldn't load the data folder: the server can't be reached.");
    expect(within(alert).getByRole('button', { name: 'Retry' })).toBeTruthy();
    isAuthenticated.set(false);
  });

  // Task 193: About is for everyone (owner 2026-11-27). The data folder is the admin's (GET /api/about is
  // admin-only: a folder path says something about the server), so a visitor's About never asks for it
  // (a refused ask would end in the "signed out" handling) and has no Data folder line at all.
  it('signed out: no Data folder line, and HOPS is never asked for it', async () => {
    isAuthenticated.set(false);
    vi.mocked(getAbout).mockClear();
    render(AboutModal, { onClose: () => {} });
    await waitFor(() => expect(getBackendVersion).toHaveBeenCalled());
    expect(screen.queryByText(/Data folder:/)).toBeNull();
    expect(document.querySelector('.data-dir')).toBeNull();
    expect(getAbout).not.toHaveBeenCalled();
  });

  it('signed out: no Check now button, and the version line and features are still there', async () => {
    isAuthenticated.set(false);
    render(AboutModal, { onClose: () => {} });
    await waitFor(() => expect(getBackendVersion).toHaveBeenCalled());
    expect(screen.queryByRole('button', { name: 'Check now' })).toBeNull();
    expect(document.querySelector('.version-info .version-item')).not.toBeNull();
    expect(screen.getByRole('heading', { name: 'Features' })).toBeTruthy();
  });
});

describe('AboutModal backend version', () => {
  // Can't reach HOPS: the shared couldn't-load look, with Retry (tenet 12; Task 193), for everyone; why, for the admin (R2).
  const DOWN = "Couldn't load the HOPS server's version: the server can't be reached.";
  const DOWN_VISITOR = "Couldn't load the HOPS server's version. Click Retry in a minute.";
  beforeEach(() => isAuthenticated.set(true));
  afterEach(() => isAuthenticated.set(false));
  for (const signedIn of [false, true]) {
    it(`says it can't reach the server, with Retry, not a bare Error (${signedIn ? 'signed in' : 'signed out'})`, async () => {
      isAuthenticated.set(signedIn);
      vi.mocked(getBackendVersion).mockRejectedValueOnce(new TypeError('Failed to fetch'));
      render(AboutModal, { onClose: () => {} });
      const alert = await screen.findByRole('alert');
      expect(alert.hasAttribute('data-load-error')).toBe(true);
      expect(alert.textContent).toContain(signedIn ? DOWN : DOWN_VISITOR);
      expect(screen.getByText('This page')).toBeTruthy();
      // Retry asks again; the answer replaces the message.
      vi.mocked(getBackendVersion).mockResolvedValueOnce({ version: __APP_VERSION__ } as never);
      await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }));
      await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
      expect(screen.getByText('Version')).toBeTruthy();
      isAuthenticated.set(false);
    });
  }
  it('a proxy with the backend down is the same', async () => {
    vi.mocked(getBackendVersion).mockRejectedValueOnce(new HttpStatusError('down', 502));
    render(AboutModal, { onClose: () => {} });
    expect((await screen.findByRole('alert')).textContent).toContain(DOWN);
  });
  it("a server that answers with an error stays an error, with HOPS's reason and Retry", async () => {
    vi.mocked(getBackendVersion).mockRejectedValueOnce(new HttpStatusError('HOPS could not read its database', 500));
    render(AboutModal, { onClose: () => {} });
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain("Couldn't load the HOPS server's version: HOPS could not read its database.");
    expect(within(alert).getByRole('button', { name: 'Retry' })).toBeTruthy();
    expect(screen.getByText('This page')).toBeTruthy();
  });
  it('an error with no reason says so (NO_REASON), never a bare stop', async () => {
    vi.mocked(getBackendVersion).mockRejectedValueOnce(new HttpStatusError('', 500));
    render(AboutModal, { onClose: () => {} });
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain(`Couldn't load the HOPS server's version: ${NO_REASON}`);
  });
  it('an rc server with the same version is one Version line, its label shown (fix round 1, I-5)', async () => {
    vi.mocked(getBackendVersion).mockResolvedValueOnce({ version: `${__APP_VERSION__}-rc1` } as never);
    render(AboutModal, { onClose: () => {} });
    expect(await screen.findByText(`${__APP_VERSION__}-rc1`)).toBeTruthy();
    expect(screen.getByText('Version')).toBeTruthy();
    expect(screen.queryByText('HOPS server')).toBeNull();
  });
  it('one Version line when the page and the server agree, never Frontend or Backend', async () => {
    vi.mocked(getBackendVersion).mockResolvedValueOnce({ version: __APP_VERSION__ } as never);
    render(AboutModal, { onClose: () => {} });
    expect(await screen.findByText('Version')).toBeTruthy();
    expect(screen.queryByText('Frontend')).toBeNull();
    expect(screen.queryByText('Backend')).toBeNull();
    expect(screen.queryByText('HOPS server')).toBeNull();
  });
});

describe('AboutModal offline copy', () => {
  const line = () => screen.getByTestId('offline-copy');

  it("is its own line in normal text, not a version box, beside the data folder", () => {
    offlineCopy.set('ready');
    isAuthenticated.set(false);
    render(AboutModal, { onClose: () => {} });
    expect(line().textContent?.replace(/\s+/g, ' ').trim()).toBe(
      'Offline copy: ready. If the HOPS server is down, this browser can still open your dashboards.'
    );
    expect(line().closest('.version-info')).toBeNull();
    expect(line().classList.contains('error')).toBe(false);
  });

  it('signed in, the data folder line follows it', () => {
    isAuthenticated.set(true);
    render(AboutModal, { onClose: () => {} });
    expect(line().nextElementSibling?.classList.contains('data-dir')).toBe(true);
    isAuthenticated.set(false);
  });

  it("doesn't say ready while signed in: this browser keeps no copy then", () => {
    offlineCopy.set('ready');
    isAuthenticated.set(true);
    render(AboutModal, { onClose: () => {} });
    expect(line().textContent).toContain("Offline copy: off while you're signed in, so this browser keeps no copy of private settings.");
    expect(line().textContent).not.toContain('ready');
    isAuthenticated.set(false);
  });

  it('needs https: says why, and links to how to set up https', () => {
    offlineCopy.set('needs-https');
    render(AboutModal, { onClose: () => {} });
    expect(line().textContent).toContain('Browsers only keep an offline copy of a site opened with https://, and this HOPS is opened with http://.');
    const link = within(line()).getByRole('link', { name: 'How to open HOPS with https:// →' });
    expect(link.getAttribute('href')).toMatch(/DEPLOY-DETAILS\.md#https$/);
    expect(link.getAttribute('target')).toBe('_blank');
  });

  it('a failed copy is an error: error colour and an icon', async () => {
    offlineCopy.set('failed');
    render(AboutModal, { onClose: () => {} });
    expect(line().classList.contains('error')).toBe(true);
    await waitFor(() => expect(line().querySelector('svg')).not.toBeNull());
    offlineCopy.set('ready');
  });
});

describe('AboutModal is the shared dialog', () => {
  it('has the shared header and its × close button, and no footer Close (one rule for closing)', async () => {
    const onClose = vi.fn();
    render(AboutModal, { onClose });
    const dlg = screen.getByRole('dialog', { name: 'HOPS' });
    expect(dlg.querySelector('.modal-header')).not.toBeNull();
    expect(dlg.querySelector('.modal-header .close-btn')?.getAttribute('title')).toBe('Close (Esc)');
    expect(dlg.querySelector('.modal-footer')).toBeNull();
    await fireEvent.click(dlg.querySelector('.modal-header .close-btn') as HTMLButtonElement);
    expect(onClose).toHaveBeenCalled();
  });
});

describe('AboutModal latest version line', () => {
  const line = () => screen.getByTestId('latest-version');
  const now = new Date().toISOString();
  // The line is the admin's (owner 2026-11-27: "A visitor's About shows which version this is, and nothing
  // about checking for newer versions, which only the admin can do."): these run signed in.
  beforeEach(() => isAuthenticated.set(true));
  afterEach(() => isAuthenticated.set(false));

  it('newer: the version and a link to its release page in a new tab, in normal text', async () => {
    isAuthenticated.set(true);
    vi.mocked(getLatestVersion).mockResolvedValueOnce({
      state: 'newer', current: '3.0.0', latest: '3.2.1', url: 'https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.1', checkedAt: now, stale: false
    });
    render(AboutModal, { onClose: () => {} });
    const link = await screen.findByRole('link', { name: "What's new and how to upgrade →" });
    expect(link.getAttribute('href')).toBe('https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.1');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toContain('noopener');
    expect(line().textContent).toMatch(/A newer HOPS is available: 3\.2\.1\. What's new and how to upgrade → Checked \d/);
    expect(line().querySelector('strong')?.textContent).toBe('3.2.1');
    // Not in the version boxes (their big monospace style is for version numbers only).
    expect(line().closest('.version-info')).toBeNull();
    expect(line().classList.contains('error')).toBe(false);
    isAuthenticated.set(false);
  });

  it('current', async () => {
    render(AboutModal, { onClose: () => {} });
    expect(await screen.findByText(/^You have the latest HOPS \(checked \d/)).toBeTruthy();
  });

  it('never: says HOPS does not check by itself, and an admin gets a Check now button', async () => {
    isAuthenticated.set(true);
    vi.mocked(getLatestVersion).mockResolvedValueOnce({ state: 'never', current: '3.0.0', stale: false });
    render(AboutModal, { onClose: () => {} });
    await waitFor(() => expect(line().textContent).toContain("HOPS doesn't check by itself. Check now asks GitHub for the latest version"));
    expect(line().textContent).toContain("GitHub sees this server's IP address");
    expect(screen.getByRole('button', { name: 'Check now' })).toBeTruthy();
    isAuthenticated.set(false);
  });

  it("an answer HOPS couldn't save: said under the line, in the error look", async () => {
    vi.mocked(getLatestVersion).mockResolvedValueOnce({ state: 'current', current: '3.0.0', latest: '3.0.0', checkedAt: now, stale: false, notKept: true });
    render(AboutModal, { onClose: () => {} });
    const note = await screen.findByTestId('latest-not-kept');
    expect(note.textContent).toBe("HOPS couldn't save this answer, so after a restart About HOPS won't show it. To save it: click Check now again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).");
    expect(line().textContent).toMatch(/^\s*You have the latest HOPS \(checked /);
  });

  it("a last check HOPS couldn't read: the error look, never \"doesn't check by itself\"", async () => {
    vi.mocked(getLatestVersion).mockResolvedValueOnce({ state: 'failed', current: '3.0.0', error: "HOPS couldn't read what its last check found", stale: false, unread: true });
    render(AboutModal, { onClose: () => {} });
    await waitFor(() => expect(line().textContent).toContain("Couldn't read what HOPS's last check for a newer version found. To ask GitHub again: click Check now."));
    expect(line().classList.contains('error')).toBe(true);
    expect(line().textContent).not.toContain("doesn't check by itself");
  });

  it('signed out: no newer-version line and no Check now, and HOPS is never asked about newer versions', async () => {
    isAuthenticated.set(false);
    vi.mocked(getLatestVersion).mockClear();
    render(AboutModal, { onClose: () => {} });
    // Task 199 (B7): no sleep. Once the version request has finished, what would ask about newer versions has
    // had its turn: it never asked, and nothing about newer versions is shown.
    await waitFor(() => expect(getBackendVersion).toHaveBeenCalled());
    await vi.mocked(getBackendVersion).mock.results.at(-1)?.value;
    await tick();
    expect(getLatestVersion).not.toHaveBeenCalled();
    expect(screen.queryByTestId('latest-version')).toBeNull();
    expect(screen.queryByText(/A newer HOPS is available|check by itself|You have the latest HOPS|Couldn't ask HOPS about newer/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Check now' })).toBeNull();
    expect(getLatestVersion).not.toHaveBeenCalled();
  });

  it('checking', async () => {
    vi.mocked(getLatestVersion).mockResolvedValue({ state: 'checking', current: '3.0.0', stale: false });
    render(AboutModal, { onClose: () => {} });
    expect(await screen.findByText('Checking GitHub…')).toBeTruthy();
    vi.mocked(getLatestVersion).mockReset();
    vi.mocked(getLatestVersion).mockResolvedValue({ state: 'current', current: '3.0.0', latest: '3.0.0', checkedAt: now, stale: false });
  });

  it('failed: error colour, an icon, the error, and the older answer marked old', async () => {
    vi.mocked(getLatestVersion).mockResolvedValueOnce({
      state: 'failed', current: '3.0.0', error: 'GitHub is limiting how often it can be asked. Try again in an hour', latest: '3.2.1', checkedAt: '2026-11-12T09:05:00Z', failedAt: now, stale: true
    });
    render(AboutModal, { onClose: () => {} });
    expect(await screen.findByText(/^Couldn't check GitHub for a newer HOPS: GitHub is limiting how often it can be asked\. Try again in an hour\. Tried \d/)).toBeTruthy();
    expect(line().classList.contains('error')).toBe(true);
    await waitFor(() => expect(line().querySelector('svg')).not.toBeNull());
    expect(screen.getByText(/^Last known: 3\.2\.1, checked .+ \(old\)$/)).toBeTruthy();
  });

  it('HOPS not answering is an error, not "no newer version"', async () => {
    vi.mocked(getLatestVersion).mockRejectedValueOnce(new TypeError('Failed to fetch'));
    render(AboutModal, { onClose: () => {} });
    expect(await screen.findByText("Couldn't ask HOPS about newer versions: Failed to fetch")).toBeTruthy();
    expect(line().classList.contains('error')).toBe(true);
  });

  it('Check now: admin only; a refusal is said', async () => {
    isAuthenticated.set(false);
    const { unmount } = render(AboutModal, { onClose: () => {} });
    await screen.findByText('Features');
    expect(screen.queryByRole('button', { name: 'Check now' })).toBeNull();
    unmount();

    isAuthenticated.set(true);
    render(AboutModal, { onClose: () => {} });
    vi.mocked(checkLatestVersionNow).mockRejectedValueOnce(new Error('HOPS asked GitHub less than a minute ago. Try again in 40 seconds.'));
    await fireEvent.click(await screen.findByRole('button', { name: 'Check now' }));
    expect(await screen.findByText('HOPS asked GitHub less than a minute ago. Try again in 40 seconds.')).toBeTruthy();
    vi.mocked(checkLatestVersionNow).mockResolvedValueOnce({
      state: 'newer', current: '3.0.0', latest: '3.2.1', url: 'https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.1', checkedAt: now, stale: false
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
    expect(await screen.findByRole('link', { name: "What's new and how to upgrade →" })).toBeTruthy();
    isAuthenticated.set(false);
  });
});

describe('AboutModal credits', () => {
  it('credits Font Awesome Free (CC BY 4.0) with a link to its licence, opened like the other outside links', () => {
    render(AboutModal, { onClose: () => {} });
    const credit = screen.getByTestId('fa-credit');
    expect(credit.textContent?.replace(/\s+/g, ' ').trim()).toBe('Font Awesome icons: Font Awesome Free by Fonticons, Inc., CC BY 4.0');
    // Never as if Font Awesome were the only source (owner 2026-11-24): the line before says there is more, with the texts.
    const all = screen.getByTestId('licence-credits');
    expect(all.textContent?.replace(/\s+/g, ' ').trim()).toBe('HOPS includes open-source software, icons and photos, each under its own licence (download the licence texts).');
    // HOPS's own file, downloaded in this tab.
    const texts = within(all).getByRole('link', { name: 'download the licence texts' });
    expect(texts.getAttribute('href')).toBe('/api/licences');
    expect(texts.hasAttribute('download')).toBe(true);
    expect(texts.hasAttribute('target')).toBe(false);
    const link = within(credit).getByRole('link', { name: 'Font Awesome Free' });
    expect(link.getAttribute('href')).toBe('https://fontawesome.com/license/free');
    const github = screen.getByRole('link', { name: /GitHub/ });
    expect(link.getAttribute('target')).toBe(github.getAttribute('target'));
    expect(link.getAttribute('rel')).toBe(github.getAttribute('rel'));
  });
});
