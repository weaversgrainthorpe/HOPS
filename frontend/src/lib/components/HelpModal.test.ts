import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import HelpModal from './HelpModal.svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { everyLine } from '../../test/everyLine';

// Search's Locate way (a click, or Shift+Enter; owner 2026-11-24) is listed in Help, so it is
// found without reading the guide (consistency audit: "Show a tile on its dashboard").
describe('HelpModal', () => {
  it('lists Search\'s Locate shortcut beside Search', () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    render(HelpModal, { onClose: () => {} });
    const row = screen.getByTestId('help-search-locate');
    expect(row).toHaveTextContent(/Shift\s*\+\s*Enter/);
    expect(row).toHaveTextContent(/^Click/);
    expect(row).toHaveTextContent(/Enter opens it/);
    expect(row).toHaveTextContent(/Locate/);
  });

  it('says Search can switch between this dashboard and all dashboards, remembered in this browser', () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    render(HelpModal, { onClose: () => {} });
    const row = screen.getByTestId('help-search-scope');
    expect(row).toHaveTextContent(/This dashboard/);
    expect(row).toHaveTextContent(/All dashboards/);
    expect(row).toHaveTextContent(/This browser remembers both choices/);
    expect(row).toHaveTextContent(/Search tabs, folders and tiles/);
    expect(row).toHaveTextContent(/All, Tabs, Folders and Tiles/);
  });

  // Task 7.27: the 2 keys Help got wrong. Ctrl+V always pastes onto the tab in view (EditToolbar's onKey,
  // currentContainer); Ctrl+Enter saves only the dashboard's dialog and a background dialog (DashboardEditModal,
  // BackgroundConfigModal), and a tile's, folder's or tab's saves with Enter in its Name field (a form).
  it('says what Ctrl+V and Ctrl+Enter really do', async () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    render(HelpModal, { onClose: () => {} });
    const words = (el: Element | null) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
    const desc = (keys: string) =>
      words([...document.querySelectorAll('.shortcut')].find((r) => words(r.querySelector('.keys')) === keys)?.querySelector('.desc') ?? null);
    expect(desc('Ctrl + V')).toBe('Paste onto the tab you are looking at. To paste into a folder, right-click it and choose Paste.');
    expect(desc('Ctrl + Enter')).toBe(
      "Save and close the dashboard's edit dialog or a background dialog. In a tile's, folder's or tab's dialog, press Enter in the Name field instead."
    );
    await fireEvent.click(screen.getByRole('tab', { name: /Editing/ }));
    const paste = [...document.querySelectorAll('.feature')].find((f) => words(f.querySelector('strong')) === 'Copy/paste tiles');
    expect(words(paste?.querySelector('p') ?? null)).toBe(
      'Tick tiles or folders and press Ctrl+C. Ctrl+V pastes them onto the tab you are looking at, on this dashboard or another. To paste into a folder, right-click it and choose Paste.'
    );
  });

  // Fix round 24 (owner, 2026-12-08: "help looks ok"; "talk about what hops does now"; options one per bullet): the
  // Features tab is the approved draft, grouped by what you want to do, word for word.
  const features = async () => {
    vi.stubGlobal('__APP_VERSION__', 'test');
    const { container } = render(HelpModal, { onClose: () => {} });
    await fireEvent.click(screen.getByRole('tab', { name: /Features/ }));
    return container.ownerDocument.body;
  };
  const textOf = (el: Element) => (el.textContent ?? '').replace(/\s+/g, ' ').trim();

  // Owner finding (2026-12-09): one wording for the icons being inside HOPS, the same as Settings › Icons says.
  it('says the icons are all kept inside HOPS, in the one wording', async () => {
    const body = await features();
    expect(textOf(body)).toContain('All icons are kept inside HOPS, so they always show, with or without the internet.');
    expect(textOf(body)).not.toContain('even with no internet');
  });
  // Review M1 (owner, 2026-11-21, Task 112): a slideshow changes background, the background screens' word.
  it('says a slideshow changes background', async () => {
    const body = await features();
    expect(textOf(body)).toContain('A slideshow changes background as often as you choose, with the transition effect you pick.');
    expect(textOf(body)).not.toContain('changes picture');
  });
  // Task 7.26: a Listen only scan does ask each address a question, so Help never says it touches nothing.
  it('says what a Listen only scan does', async () => {
    const said = textOf(await features());
    expect(said).toContain('Listen only listens for devices that announce themselves, and asks each address one simple question, which many ' +
      'printers and switches answer. It tries no web ports, so it misses most web apps.');
    expect(said).not.toContain('touches nothing');
  });
  // Task 8.62 (owner, 2026-12-29: "use "dot" everywhere"): the mark on a tile that shows whether its site is up is a dot, as
  // the Sample dashboard calls it.
  it('calls the status mark on a tile a dot', async () => {
    const said = textOf(entry(await features(), 'Status checks'));
    expect(said).toContain('Point at the dot to see why.');
    expect(said).not.toMatch(/badge/i);
  });
  const entry = (body: HTMLElement, title: string) => {
    const strong = [...body.querySelectorAll('.feature strong')].find((s) => textOf(s) === title);
    expect(strong, title).toBeDefined();
    return strong!.parentElement!;
  };
  const bullets = (el: Element) => [...el.querySelectorAll('li')].map(textOf);

  // Task 8.35: a QR code made while HOPS is open at localhost can't open on a phone.
  it('says which address to have HOPS open by before showing a QR code', async () => {
    expect(bullets(entry(await features(), 'On a phone'))[0]).toBe('Click its Show QR code button on Settings › Dashboards. ' +
      'Do this with HOPS open by the address other computers use: a code made at localhost opens only on that computer.');
  });

  it('groups Features by what you want to do, in the draft\'s order', async () => {
    const body = await features();
    expect([...body.querySelectorAll('.help-section h3')].map(textOf)).toEqual([
      'Set up your dashboards', 'Find things to add', 'Make it look right', 'Find and open things fast',
      'Know when something is down', 'Keep your work safe', 'Fix problems', 'Who can see and change what'
    ]);
    const text = textOf(body);
    expect(text).not.toMatch(/\[\[|\[number|to add:|Background options|Tile features|In settings/);
  });

  it('says when HOPS takes a backup, what Restore and the pin do, and how many it keeps, one option per bullet', async () => {
    const body = await features();
    const e = entry(body, 'Backups happen by themselves');
    const text = textOf(e);
    expect(text).toContain('You have nothing to set up. HOPS takes a backup:');
    expect(bullets(e)).toEqual([
      'when it starts (not after Restart HOPS)',
      // Task 7.30: exactly what the server backs up first (backend tables_writes.go, tablesChange), in the user guide's sense.
      "before each change to your dashboards, icons, backgrounds, detectors or categories (saving a Global setting doesn't make one)",
      // Task 8.33: the backup is made by the new version, at its first start (startup_upgrade.go), never before the install.
      'when a new version first starts, before it changes anything, and before a restore or a Factory reset.',
      "A backup's Restore button (the circular arrow) puts your dashboards and settings back as they were then, with the icons and backgrounds they used. The list of backups and their pins, Port HOPS answers on and Listen on stay as they are. It asks you for a new admin password, since backups never hold one; then HOPS restarts, and everyone is signed out.",
      // Round 29: the one report after a restore (or an upgrade), with Download.
      "Afterwards, one notice says what the restore did: Show the report lists anything to look at, such as a tile whose picture wasn't in the backup (it shows the plain icon), and Download saves the report. An upgrade to a new version gives one report the same way.",
      'Before a big change, click Create backup. That backup starts pinned (the pin on its row), so HOPS keeps it until you unpin or delete it.'
    ]);
    expect(text).toContain(
      'HOPS keeps the newest others up to Number of backups kept (100 unless you change it in Settings › Global settings › Backups) and deletes older unpinned ones.'
    );
    // 3.6e: the old files list, and that HOPS never deletes them by itself.
    expect(text).toContain(
      'If an older HOPS left files in its data folder, Old files HOPS no longer uses, at the end of Settings › Backups, lists them. HOPS never deletes them by itself: to remove one, click Delete (the bin) on its row.'
    );
    const copy = entry(body, 'Keep a copy somewhere else');
    expect(textOf(copy)).toContain(
      "Keep the file somewhere private, away from the HOPS computer: it isn't encrypted and holds any password you typed into a tile's address."
    );
  });

  // Task 8.33: 3 sentences that weren't what HOPS does. The backup before an upgrade is made when the new version first
  // starts; Check all links now contacts tiles whose check is Off too; a file check stops at 1,000 addresses.
  it('never says these 3 false things', async () => {
    const said = textOf(await features());
    expect(said).toContain('Backups happen by themselves');
    for (const gone of ['before you install a new version', 'HOPS contacts nothing', 'checks every address']) {
      expect(said).not.toContain(gone);
    }
  });

  // Review 3.6c list r11, R11-11 (R29 4): the Logs entry names the buttons Settings › Logs has.
  it("names the Logs page's own buttons", async () => {
    const e = entry(await features(), 'Logs');
    expect(bullets(e)).toContain('When you ask for help, use Copy, Download text or Download JSON.');
  });

  // Review 3.6c list r20, R20-2 (R29 4, tenet 12): About HOPS's entry says where it is the one way (ABOUT_BUTTON_WHERE).
  it('says where About HOPS is the one way, with the dot on ⓘ or on ☰', async () => {
    const e = entry(await features(), 'What version am I on?');
    const want =
      "About HOPS (the ⓘ in the top bar, or in its ☰ menu) shows this HOPS's version. When signed in, Check now asks GitHub whether there is a newer one, with a link to what's new and how to upgrade; a dot on ⓘ (or ☰) means there is. HOPS never checks by itself.";
    expect(textOf(e)).toContain(want);
    everyLine('Help, What version am I on?', want);
  });

  // A bold word inside an entry's text or a bullet stays in its line; only the entry's title is a line of its own
  // (the real-browser shot of round 24 showed "Tile type" and "Save" each on a line of their own).
  it('puts only the entry title on a line of its own', () => {
    const css = (readFileSync(resolve(process.cwd(), 'src/lib/components/HelpModal.svelte'), 'utf8').split('<style')[1] ?? '').replace(/^[^>]*>/, '').replace(/\/\*[\s\S]*?\*\//g, '');
    const blocks = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].filter((m) => /display:\s*block/.test(m[2])).map((m) => m[1].trim());
    expect(blocks).toContain('.feature > div > strong');
    expect(blocks.filter((sel) => /strong/.test(sel))).toEqual(['.feature > div > strong']);
  });

  it('lists each option of an entry as its own bullet', async () => {
    const body = await features();
    expect(bullets(entry(body, 'Where a link opens'))).toEqual([
      'In a new tab keeps your dashboard open behind it.',
      'In this tab replaces it.',
      'Inside HOPS shows the page in a window over the dashboard, handy for a quick look.',
      'Ask each time lets you choose on every click.',
      // The owner's addendum (fix round 26), word for word: where HOPS says a site won't open inside it; the ones it
      // couldn't check too (owner, 2027-01-01).
      "In the tile's dialog: when Inside HOPS is chosen, HOPS asks the site and says under When clicked, open if it won't open there, or if HOPS couldn't check.",
      'In Check all links now (Settings › Dashboards › Dead links): tiles set to Inside HOPS whose site won\'t open there, or that HOPS couldn\'t check, are listed, with Locate.',
      'In the Inside HOPS window: if it stays blank, click Open in a new tab at its top.'
    ]);
    const link = textOf(entry(body, 'Where a link opens'));
    expect(link).toContain("Some sites don't let other pages show them, so Inside HOPS shows a blank window for them. Some browsers also show a blank window for a site that uses http:// when you open HOPS with https://. HOPS tells you which:");
    expect(link).toMatch(/For a site that won't open inside HOPS, set When clicked, open to In a new tab or In this tab\.$/);
    expect(link).not.toContain('Some sites refuse');
    const thorough = bullets(entry(body, 'How thorough a scan should be'));
    expect(thorough).toHaveLength(3);
    // Tasks 7.26 and 7.27: Listen only does send something (one question to each address), just no web port check. The words
    // are the New scan page's own (one way to say it).
    expect(thorough[2]).toBe('Listen only listens for devices that announce themselves, and asks each address one simple question, which many printers and switches answer. It tries no web ports, so it misses most web apps.');
    expect(bullets(entry(body, 'Bring in dashboards from elsewhere'))).toEqual(['Replace', 'Keep both', 'Skip']);
    expect(textOf(entry(body, 'Your own icons'))).toMatch(/choose from the about [\d,]+ built-in ones or your own/);
  });

  // Task R3.7c c12: Discovery keeps only the latest scan or file check, on Settings › Discovery, with Clear; a file
  // check opens every address, internet sites too; Added is a tile with the address HOPS found for the row.
  it('says Discovery keeps the latest scan on Settings › Discovery, and a file check checks internet sites too', async () => {
    const body = await features();
    const again = bullets(entry(body, 'Scan again later'));
    expect(again[0]).toBe('Settings › Discovery keeps your latest scan or file check, so you can pick from it later. A new scan or check replaces it, and Clear at the top of the page empties it.');
    expect(again[1]).toBe('Click Re-scan, beside the scan\'s line on Settings › Discovery, to run the same scan again, or Edit & re-scan to change it first.');
    expect(again[2]).toMatch(/^A result whose address, as HOPS found it, a tile already has \(capitals in the site's name, the usual port, a final \/ and the part after \? don't count\) is marked Added and can't be added again\./);
    // Capitals after the site's name do count (linkKey compares the path as written), and another page of the site
    // matches only when it is one of the row's Other addresses (rowLinks; Task 7.27).
    // An address typed as its Tile address that a tile has is Already a tile, never a read-only Added (controller, 2026-12-12).
    expect(again[2]).toContain('such as the address you typed as its Tile address, one of its Other addresses or a tile\'s away link, stays in the list, unticked, marked Already a tile, and can still be changed.');
    // An internet site whose certificate isn't valid gives nothing from its page (owner ruling 2026-12-12).
    expect(bullets(entry(body, 'Already have a list of your sites?'))[0]).toContain("except from an internet site whose security certificate isn't valid");
    expect(bullets(entry(body, 'Already have a list of your sites?'))[0]).toContain('checks up to 1,000 addresses from a file you already have');
    expect(bullets(entry(body, 'Already have a list of your sites?'))[0]).toContain('sites on your home network and on the internet');
    const text = textOf(body);
    expect(text).not.toMatch(/Open a scan|what's new or changed|backgrounds and scans stay/);
    expect(text).toContain('backgrounds and latest Discovery scan stay');
  });
});

describe("Help's sections are tabs, as Edit dashboard's are (tenet 12)", () => {
  it('says which is open, and the arrow keys move between them', async () => {
    render(HelpModal, { onClose: () => {} });
    const tab = (name: string) => screen.getByRole('tab', { name });
    expect(screen.getByRole('tablist', { name: 'Help sections' })).toBeTruthy();
    expect(tab('Shortcuts').getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('tabpanel', { name: 'Shortcuts' })).toBeTruthy();
    await fireEvent.keyDown(tab('Shortcuts'), { key: 'ArrowLeft' });
    expect(tab('Features').getAttribute('aria-selected')).toBe('true');
    expect(document.activeElement).toBe(tab('Features'));
    await fireEvent.keyDown(tab('Features'), { key: 'ArrowRight' });
    expect(tab('Shortcuts').getAttribute('aria-selected')).toBe('true');
    expect(screen.getAllByRole('tab').map((t) => t.getAttribute('tabindex'))).toEqual(['0', '-1', '-1']);
  });
});
