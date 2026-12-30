import { test, expect, type Page } from './fixtures';
import { getCsrfToken, startScan, seedDashboard } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';
import { ICON_NAME_SETS } from '../../../frontend/src/lib/generated/lists';
import { refuseOutsideHops, watchPolicyRefusals } from './outsideHops';

// Task 171, Ruling R1 (owner, 2026-11-25): "NO links to internet icons, pictures. they are ALL to be
// internal to hops! without exception". Nothing HOPS draws (icons, backgrounds, pictures, fonts,
// scripts, styles) comes from outside HOPS. This spec refuses EVERY request that leaves HOPS's own
// address, for the whole browser context (pop-ups and frames too), walks the screens that draw
// pictures, and fails on any attempt.
//
// What it walks: a dashboard with icons from every built-in set, a background, and a note holding a
// picture link (shown as text, never loaded); the icon picker with each Source; Settings › Icons;
// Settings › Backgrounds; the Time zone map (Settings › Global settings); a Discovery scan's results and Diagnostics; Help and About. And,
// in its own test, an old tile whose icon is a web address and a dashboard background that is one (removed at
// import, never loaded).
//
// Not walked here: the service worker (the suite blocks it, playwright.config.ts). It passes every
// request to another origin straight through untouched (service-worker/index.ts: `url.origin !==
// sw.location.origin` returns early), so it adds no outside load of its own; covered by review.

// One icon from each set HOPS ships (ICON_NAME_SETS, checked in the walk: a set added later fails until it is here).
const SETS = ['mdi:test-tube', 'simple-icons:forgejo', 'fa6-solid:gauge-high', 'fa6-regular:file-lines', 'fa6-brands:github', 'iconoir:internet'];
// The old export's icons: the sets 3.1 had (Iconoir came later), as before.
const OLD_SETS = ['mdi:test-tube', 'simple-icons:forgejo', 'fa6-solid:gauge-high', 'fa6-regular:file-lines', 'fa6-brands:github', 'mdi:server'];
const NOTE_TEXT = 'A picture link: ![logo](https://pics.example.com/logo.png) and <img src="https://pics.example.com/x.png">';

let made = '';

/** The walk's dashboard, seeded through seedDashboard: the wire form (3.1's 24-column cells doubled; a tile placed by
 *  its corner), a tile per icon set, a wide note holding a picture link, and HOPS's own preset as the tab's background. */
async function seed(page: Page): Promise<{ path: string; id: (s: string) => string }> {
  const p = `t171z${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const items: WireItem[] = SETS.map((icon, i): WireItem => ({
    id: id(`t${i}`), kind: 'link', name: `Tile ${i}`, icon, size: 'medium', placement: { x: (i % 6) * 4, y: 0 },
    link: { url: `https://t${i}.example.lan/`, openMode: 'newtab', statusCheck: false },
  }));
  items.push({
    id: id('note'), kind: 'note', name: 'Picture link', description: NOTE_TEXT, size: 'large', placement: { x: 0, y: 4, w: 24, h: 6 },
    note: { noteDroop: false },
  });
  const d = await seedDashboard(page, page.context(), `Zero outside ${p}`, `/${p}`, [{
    id: id('tab'), name: 'Main', stopsStatusChecks: false, items,
    background: { kind: 'picture', picture: 'preset:dark-gradient.jpg', fit: 'cover', opacity: 1, overlayBlur: 0, overlayOpacity: 0.3 },
  }]);
  made = d.id;
  return { path: d.path, id };
}

/** 3.1's stored form, for the old-export test only: a tile whose icon is a web address and a dashboard background that
 *  is one, as an old export carries them (the import is its subject). */
async function seedOldExport(page: Page): Promise<{ path: string; tileId: (name: string) => string }> {
  const p = `t171z${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const tiles: Record<string, unknown>[] = OLD_SETS.map((icon, i) => ({
    id: id(`t${i}`), kind: 'tile', type: 'link', name: `Tile ${i}`, url: `https://t${i}.example.lan/`, icon,
    openMode: 'newtab', size: 'medium', order: i, placement: { x: (i % 6) * 2, y: 0, w: 2, h: 2 },
  }));
  // A tile whose icon is a web address on another site (as an old export carries it): the import tries
  // once to copy it in and removes it when it can't (Task 195); it is never loaded by the page.
  tiles.push({
    id: id('webicon'), kind: 'tile', type: 'link', name: 'Web icon', url: 'https://webicon.example.lan/', icon: '',
    iconUrl: 'https://pics.example.invalid/x.png', openMode: 'newtab', size: 'medium', order: tiles.length,
    placement: { x: 0, y: 5, w: 2, h: 2 },
  });
  tiles.push({
    id: id('note'), kind: 'tile', type: 'note', name: 'Picture link', description: NOTE_TEXT, shape: 'plain',
    size: 'large', order: tiles.length, placement: { x: 0, y: 2, w: 12, h: 3 },
  });
  const dash = {
    id: id('dash'), name: `Zero outside ${p}`, order: 0, path: `/${p}`, revision: 1,
    // The dashboard's background is a web address on another site (never drawn); the tab's is HOPS's own preset.
    background: { type: 'image', value: 'https://pics.example.invalid/bg.jpg', fit: 'cover', images: [], interval: 0, opacity: 1, overlayBlur: 0, overlayOpacity: 0.3, transition: 'crossfade', transitionDuration: 0 },
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, background: { type: 'image', value: '/presets/dark-gradient.jpg', fit: 'cover', images: [], interval: 0, opacity: 1, overlayBlur: 0, overlayOpacity: 0.3, transition: 'crossfade', transitionDuration: 0 }, root: { columns: 24, children: tiles } }],
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) },
    multipart: { file: { name: 'zero.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } },
  });
  expect(r.status(), await r.text()).toBe(200);
  // An import gives everything fresh ids: the stored dashboard is found by its address, its tiles by their names.
  const cfg = await (await page.request.get('/api/config')).json();
  const stored = cfg.dashboards.find((d: { path: string }) => d.path === `/${p}`);
  expect(stored, 'the imported dashboard is stored at its address').toBeTruthy();
  made = stored.id;
  const ids = new Map<string, string>();
  const walk = (items: { id: string; name: string; folder?: { items: unknown[] } }[]) => {
    for (const n of items) {
      ids.set(n.name, n.id);
      if (n.folder) walk(n.folder.items as typeof items);
    }
  };
  for (const tab of stored.tabs) walk(tab.items);
  const tileId = (name: string) => {
    const got = ids.get(name);
    expect(got, `the tile "${name}" is stored`).toBeTruthy();
    return got!;
  };
  return { path: `/${p}`, tileId };
}

test.afterEach(async ({ page, context }) => {
  if (!made) return;
  const id = made;
  made = '';
  const cfg = await (await page.request.get('/api/config')).json();
  const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
  });
  expect(r.ok(), await r.text()).toBe(true);
});

/** Every built-in icon picture in the list has settled: drawn, or the "unavailable" mark; never loading. */
async function picturesSettled(scope: ReturnType<Page['locator']>) {
  await expect(scope.locator('[data-preview="loading"]')).toHaveCount(0, { timeout: 15_000 });
}

test('no request leaves HOPS: a dashboard with every icon set, a background and a picture link in a note, the icon picker, Settings › Icons and Backgrounds, the Time zone map, Discovery, Help and About', async ({ page, context }, testInfo) => {
  test.setTimeout(150_000);
  const outside = await refuseOutsideHops(context, String(testInfo.project.use.baseURL));
  const refused = await watchPolicyRefusals(context);
  // Canaries: the watchers see an attempt, before they are trusted. A page that goes outside HOPS is
  // refused and recorded; a picture from outside, refused by the page's security policy, is recorded.
  const probe = await context.newPage();
  await expect(probe.goto('https://pics.example.com/canary')).rejects.toThrow();
  await probe.close();
  expect(outside, 'the outside-request watcher works').toEqual([expect.stringContaining('https://pics.example.com/canary')]);
  outside.length = 0;
  await page.goto('/');
  await page.evaluate(() => {
    const img = document.createElement('img');
    img.src = 'https://pics.example.com/canary.png';
    document.body.appendChild(img);
  });
  await expect.poll(() => refused.length, { message: 'the security-policy watcher works' }).toBe(1);
  expect(refused[0]).toContain('pics.example.com/canary.png');
  refused.length = 0;
  expect(outside, 'the policy refused the canary picture before it was asked for').toEqual([]);

  const { path, id } = await seed(page);

  // 1. The dashboard: every set's icon draws (sent by HOPS), the background is HOPS's own picture.
  expect([...new Set(SETS.map((n) => n.split(':')[0]))].sort(), 'a tile for every set HOPS ships').toEqual([...ICON_NAME_SETS].sort());
  await page.goto(path);
  for (let i = 0; i < SETS.length; i++) {
    await expect(page.locator(`[data-node-id="${id(`t${i}`)}"] svg`).first(), `${SETS[i]} drew`).toBeVisible({ timeout: 10_000 });
  }
  // 2. The note's picture link is shown as its text and never loaded (no <img> for it anywhere).
  const note = page.locator(`[data-node-id="${id('note')}"]`);
  await expect(note).toContainText('![logo](https://pics.example.com/logo.png)');
  await expect(note.locator('img')).toHaveCount(0);
  await expect(page.locator('img[src*="pics.example.com"]')).toHaveCount(0);

  // 3. The icon picker, with each Source.
  await page.locator('[aria-label="Enter edit mode"]').click();
  await page.locator(`[data-node-id="${id('t0')}"]`).dblclick();
  const tileDlg = page.getByRole('dialog', { name: 'Edit tile' });
  await tileDlg.getByRole('button', { name: /Edit icon/ }).click();
  const iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
  await iconDlg.getByRole('button', { name: /Browse/ }).click();
  const picker = page.getByRole('dialog', { name: 'Choose an icon' });
  // The one Source drop-down (rework 3.4, owner 2026-11-29; its first choice "All icons" since 2026-12-04: All icons,
  // Yours, All built-in, then each set). The old
  // Source buttons were the built-in icons' (All and five sources, one of them HOPS's own picks, which are now icons
  // of their sets): here All built-in and each built-in set, and All icons. Yours is left out: on a fresh HOPS it may
  // hold nothing to draw. The built-in sets are worked out from the list HOPS ships (ICON_NAME_SETS, the server's
  // iconsets.Prefixes; Font Awesome's three styles are one Source, iconsets.SourceOf), plus Dashboard Icons ("app"),
  // so a set added later is walked too, and one missing from the Source list fails here.
  const sourceList = picker.getByLabel('Source', { exact: true });
  await expect(sourceList).toBeVisible({ timeout: 15_000 });
  // Its options come with the list's first answer.
  await expect(sourceList.locator('option', { hasText: 'All built-in' })).toHaveCount(1, { timeout: 15_000 });
  const options = await sourceList.locator('option').evaluateAll((els) => els.map((e) => [(e as HTMLOptionElement).value, (e.textContent ?? '').replace(/ \([\d,]+\)$/, '')]));
  expect(options.slice(0, 3).map(([, l]) => l)).toEqual(['All icons', 'Yours', 'All built-in']);
  const shippedSources = ['app', ...new Set(ICON_NAME_SETS.map((p) => (p.startsWith('fa6-') ? 'font-awesome' : p)))];
  expect(shippedSources.length, 'the shipped list names the built-in sets').toBeGreaterThan(1);
  expect(options.slice(3).map(([v]) => v).sort(), 'every built-in set is a Source').toEqual([...shippedSources].sort());
  const setLabels = options.slice(3).map(([, l]) => l);
  expect(setLabels.every((l) => l.trim() !== ''), 'each set is named').toBe(true);
  expect(new Set(setLabels).size, 'each set has its own name').toBe(setLabels.length);
  expect(setLabels, 'each set by its name').toEqual(expect.arrayContaining(['Dashboard Icons', 'Font Awesome', 'Iconoir', 'Material Design', 'Simple Icons']));
  for (const [value, label] of options.filter(([, l]) => l !== 'Yours')) {
    const read = page.waitForResponse((r) => {
      const u = new URL(r.url());
      return u.pathname === '/api/icons' && r.request().method() === 'GET' && (u.searchParams.get('source') ?? '') === value;
    });
    if ((await sourceList.inputValue()) !== value) {
      await sourceList.selectOption(value);
      expect((await read).ok(), `the list for Source ${label}`).toBe(true);
    }
    await expect(sourceList).toHaveValue(value);
    await picturesSettled(picker);
    await expect(picker.locator('[data-preview="ready"]').first(), `Source ${label} drew`).toBeVisible({ timeout: 15_000 });
  }
  await expect(picker).not.toContainText('Online only');
  await page.keyboard.press('Escape');
  await expect(picker).toHaveCount(0);
  await iconDlg.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(iconDlg).toHaveCount(0);
  await tileDlg.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(tileDlg).toHaveCount(0);

  // 4. Settings › Icons and Settings › Backgrounds.
  await page.goto('/settings/icons');
  // The one list (rework 3.4): the built-in icons are in it, with yours.
  const builtIn = page.getByRole('list', { name: 'Icons', exact: true });
  await expect(builtIn.locator(':scope > li[data-picture-ref]').filter({ hasText: 'Built-in' }).first()).toBeVisible({ timeout: 15_000 });
  await picturesSettled(builtIn);
  // Its words since 3.6c (owner, 2026-12-09: "All icons are inside HOPS").
  await expect(page.getByTestId('shipped-counts')).toContainText('all kept inside HOPS, so they always show, with or without the internet', { timeout: 15_000 });
  await expect(page.locator('body')).not.toContainText('Online only');
  await page.goto('/settings/backgrounds');
  await expect(page.getByRole('heading', { name: 'Backgrounds', level: 2 })).toBeVisible();
  await page.waitForLoadState('networkidle');
  // Settings › Global settings › Time zone, the map always under the row (Tasks 175, 176, 182 and 185): its land, every
  // zone's area and hours are HOPS's own.
  await page.goto('/settings/global#time-zone');
  await expect(page.getByTestId('zone-map-frame')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('zone-map-land')).toHaveCount(1);
  await expect(page.getByTestId('zone-map-hours').locator(':scope > .hour')).toHaveCount(24);
  await page.waitForLoadState('networkidle');

  // 5. Discovery: a loopback scan's results, on Settings › Discovery itself (phase 3.7c), and its Diagnostics (favicons
  // are pictures HOPS fetched, drawn from HOPS's own copy).
  await startScan(page, { leaveRunning: true });
  await expect
    .poll(async () => (await (await page.request.get('/api/discovery/scan')).json()).scan?.state, { timeout: 60_000 })
    .toBe('complete');
  await page.goto('/settings/discovery');
  await expect(page.getByRole('heading', { name: 'Discovery', level: 2 })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('scan-line')).toContainText('127.0.0.1/32', { timeout: 10_000 });
  await expect(page.getByText(/^Loading…$/)).toHaveCount(0);
  await page.waitForLoadState('networkidle');
  await page.goto('/settings/discovery/diagnostics');
  await expect(page.getByTestId('gateway')).toBeVisible({ timeout: 10_000 });
  await page.waitForLoadState('networkidle');

  // 6. Help and About.
  await page.goto('/');
  await page.getByRole('button', { name: 'Help' }).click();
  await expect(page.getByRole('dialog').first()).toBeVisible();
  await page.waitForLoadState('networkidle');
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: /^About HOPS/ }).click();
  await expect(page.getByRole('dialog', { name: 'HOPS' })).toBeVisible();
  await page.waitForLoadState('networkidle');

  expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
  expect(refused, `loads from outside HOPS the page security policy refused: ${refused.join(', ')}`).toEqual([]);
});

// Split from the walk above (controller's ruling (c), 2026-12-02): an old export's outside picture addresses can't be
// in the wire form at all (a save refuses a picture HOPS doesn't have), so they arrive only through import.
test('an old export\'s outside pictures: the import removes them, and the page never loads one', async ({ page, context }, testInfo) => {
  const outside = await refuseOutsideHops(context, String(testInfo.project.use.baseURL));
  const { path, tileId } = await seedOldExport(page);
  await page.goto(path);
  // The web-address icon couldn't be copied in when the file was imported (Task 195), so it was removed:
  // the tile shows HOPS's plain icon (drawn by HOPS, no picture), and no picture of the other site is anywhere.
  await expect(page.locator(`[data-node-id="${tileId('Web icon')}"] img`)).toHaveCount(0);
  await expect(page.locator(`[data-node-id="${tileId('Web icon')}"] svg`).first()).toBeVisible();
  await expect(page.locator('img[src*="pics.example.invalid"]')).toHaveCount(0);
  expect(await page.evaluate(() => [...document.querySelectorAll('*')].some((e) => getComputedStyle(e).backgroundImage.includes('pics.example.invalid')))).toBe(false);
  await page.waitForLoadState('networkidle');
  expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
});
