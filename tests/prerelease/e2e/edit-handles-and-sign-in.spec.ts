import { test, expect, type Page, type BrowserContext, type Browser } from './fixtures';
import { getCsrfToken, flourishesDone, login, longPress, readDashboard, seedDashboard, signInDialog, setSetting, closeContext, putSettingBack, type SettingWas } from '../helpers';
import readCases from '../../../backend/internal/api/testdata/read_cases.generated.json' with { type: 'json' };
import type { Background, Dashboard as WireDashboard, Folder, Item as WireItem, Placement, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';
import { ADMIN_TEST_PASSWORD } from '../constants';

// Editing changes, in a REAL browser: selection rendering, compositing (pixels) and layout need Chromium.

let seq = 0;
const made: string[] = [];

// The wire form (data rework §4.1), seeded through seedDashboard: 48-column grid tabs; a tab tile is placed by its
// corner, its Size its span; folder contents are an ordered list with no placements; a folder's box is `box`.
const placement = (x: number, y: number, w: number, h: number): Required<Placement> => ({ x, y, w, h });
/** A tile as it sits inside a folder: no placement. */
const kid = (id: string, name: string, extra: Partial<WireItem> = {}): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size: 'medium',
  link: { statusCheck: false, url: `https://${name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '')}.example.lan/`, openMode: 'newtab' }, ...extra
});
/** A tile on a tab at cell (x, y) of the 48-column grid. */
const tile = (id: string, name: string, x = 0, y = 0, extra: Partial<WireItem> = {}): WireItem => ({ ...kid(id, name, extra), placement: { x, y } });
/** A folder on a tab (`box` in cells) or inside a folder (`box` null): `part` its folder settings, `item` its own look. */
const folder = (id: string, name: string, box: Required<Placement> | null, items: WireItem[], part: Partial<Folder> = {}, item: Partial<WireItem> = {}): WireItem => ({
  id, kind: 'folder', name, size: 'medium', ...(box ? { placement: box } : {}),
  folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'medium', items, ...part }, ...item
});

type TabSpec = { name: string; children: (id: (s: string) => string) => WireItem[] };

/** Seed one dashboard with the given tabs (default: one Main tab); returns its path, id maker and id. */
async function importDash(
  page: Page,
  context: BrowserContext,
  tabs: TabSpec[],
  opts: { background?: Background } = {}
) {
  const p = `m4bw${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const d = await seedDashboard(page, context, `walkthrough ${p}`, `/${p}`,
    tabs.map((t, i) => ({ id: id(`tab${i}`), name: t.name, stopsStatusChecks: false, items: t.children(id) })), opts.background ? { background: opts.background } : {});
  made.push(d.id);
  return { path: d.path, id, dash: d.id };
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
});

// These tests sign in through the UI (some with a wrong password on purpose). The failed-login
// limit is per IP per minute and api/boundaries.spec exhausts it on purpose just before, so each
// test makes sure it is raised and puts the stored value back afterwards. The test server starts
// with it raised (start-test-server.sh), so neither sends anything unless a spec before changed it.
const RATE_LIMIT_KEY = 'auth.login_rate_limit_per_min';
let rateLimitBefore: SettingWas | null = null;
test.beforeEach(async ({ page }) => {
  rateLimitBefore = await setSetting(page, RATE_LIMIT_KEY, '1000');
});
test.afterEach(async ({ page }) => {
  if (rateLimitBefore === null) return;
  const v = rateLimitBefore;
  rateLimitBefore = null;
  await putSettingBack(page, v);
});

async function enterEdit(page: Page) {
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

type RGB = [number, number, number];
type Box = { x: number; y: number; width: number; height: number };
const dist = (a: RGB, b: RGB) => Math.max(...a.map((v, i) => Math.abs(v - b[i])));

/**
 * From one real screenshot (decoded by the browser): the colour at each point, and for each
 * box the pixel closest to white (on a white-text title, a pixel fully inside a glyph).
 */
async function sample(page: Page, points: [number, number][], boxes: Box[]): Promise<{ at: RGB[]; whitest: RGB[] }> {
  const png = await page.screenshot({ animations: 'disabled', caret: 'hide' });
  return page.evaluate(
    async ({ b64, pts, bxs }) => {
      const img = new Image();
      img.src = `data:image/png;base64,${b64}`;
      await img.decode();
      const c = document.createElement('canvas');
      c.width = img.naturalWidth;
      c.height = img.naturalHeight;
      const ctx = c.getContext('2d', { willReadFrequently: true })!;
      ctx.drawImage(img, 0, 0);
      const scale = img.naturalWidth / window.innerWidth;
      const at = pts.map(([x, y]) => {
        const d = ctx.getImageData(Math.round(x * scale), Math.round(y * scale), 1, 1).data;
        return [d[0], d[1], d[2]] as [number, number, number];
      });
      const whitest = bxs.map((b) => {
        const x0 = Math.round(b.x * scale), y0 = Math.round(b.y * scale);
        const w = Math.max(1, Math.round(b.width * scale)), h = Math.max(1, Math.round(b.height * scale));
        const d = ctx.getImageData(x0, y0, w, h).data;
        let best: [number, number, number] = [0, 0, 0];
        let bestD = Infinity;
        for (let i = 0; i < d.length; i += 4) {
          const dd = Math.max(255 - d[i], 255 - d[i + 1], 255 - d[i + 2]);
          if (dd < bestD) { bestD = dd; best = [d[i], d[i + 1], d[i + 2]]; }
        }
        return best;
      });
      return { at, whitest };
    },
    { b64: png.toString('base64'), pts: points, bxs: boxes }
  );
}

test.describe('editing changes in a real browser', () => {
  // ---- the gallery shows each background once

  test('gallery: picking a background listed under several names selects exactly one card', async ({ page, context }) => {
    const f = await importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        tile(id('anchor'), 'Anchor', 44, 0),
        folder(id('fold'), 'Folder', placement(0, 4, 16, 12), [kid(id('in'), 'Inner')])
      ]
    }]);
    const sel = `[data-node-id="${f.id('fold')}"]`;
    await page.goto(f.path);
    await expect(page.locator(sel)).toBeVisible();
    await enterEdit(page);
    // On the name, right of the folder's tick box (which sits in its top-left corner, where a
    // double-click would tick and untick it instead).
    await page.locator(sel).dblclick({ position: { x: 60, y: 20 } });
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg).toBeVisible();
    // A double-click on the folder's name area edits it: it stays open (fix round 1 of batch F).
    await page.waitForTimeout(400);
    await expect(page.locator(sel)).toHaveClass(/\bopen\b/);
    await dlg.getByRole('button', { name: /^Background/ }).click();
    const picker = page.getByRole('dialog', { name: 'Folder background' });
    await expect(picker).toBeVisible();
    await picker.getByRole('radio', { name: 'Its own background' }).check();
    await picker.getByRole('button', { name: /^Image$/ }).click();

    // /presets/network-grid.jpg (Dark server racks): one row in the background list (Settings › Backgrounds' one
    // list, in choose mode; rework 3.4: a row by its pointer, "preset:<file>"), and every row a different background.
    const list = picker.locator('[data-picture-kind="background"]').getByRole('list', { name: 'Backgrounds', exact: true });
    const rows = list.locator(':scope > li[data-picture-ref="preset:network-grid.jpg"]');
    await picker.getByRole('searchbox', { name: 'Search' }).fill('Dark server racks');
    await expect(rows).toHaveCount(1);
    await rows.getByRole('button', { name: 'Choose Dark server racks' }).click();
    await expect(list.locator(':scope > li[data-chosen]')).toHaveCount(1);
    await expect(rows.locator('img').first()).toHaveAttribute('src', /^\/presets\/network-grid\.jpg\?v=/); // drawn with the build's version
    await expect(picker.locator('[data-chosen-picture] .chosen-name')).toHaveText('Dark server racks');
    // Every row in the unfiltered list is a different background.
    await picker.getByRole('searchbox', { name: 'Search' }).fill('');
    await expect(list.locator(':scope > li[data-picture-ref]').nth(1)).toBeVisible();
    const urls = await list.locator(':scope > li[data-picture-ref]').evaluateAll((els) => els.map((e) => e.getAttribute('data-picture-ref')));
    expect(urls.length).toBeGreaterThan(0);
    expect(new Set(urls).size).toBe(urls.length);
  });

  // ---- tile opacity fades the background only

  test('a tile at background opacity 0.2: its text is as solid as a tile at 1.0; its background shows the wallpaper', async ({ page, context }) => {
    // A bright flat wallpaper (no overlay) and blue tiles with white text (custom colour).
    const WALL: RGB = [255, 255, 0];
    const BLUE: RGB = [0, 0, 255];
    const f = await importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        tile(id('faint'), 'Faint', 0, 0, { size: 'large', color: '#0000ff', opacity: 0.2 }),
        tile(id('solid'), 'Solid', 16, 0, { size: 'large', color: '#0000ff', opacity: 1 })
      ]
    }], { background: { kind: 'colour', color: '#ffff00', overlayOpacity: 0, overlayBlur: 0 } });
    await page.goto(f.path);
    const faint = page.locator(`[data-node-id="${f.id('faint')}"] .entry`);
    const solid = page.locator(`[data-node-id="${f.id('solid')}"] .entry`);
    await expect(faint).toBeVisible();
    await expect(solid).toBeVisible();
    await page.mouse.move(1, 1);

    // Nothing on the title's path is faded, in either tile (the old bug faded the whole tile).
    const chain = (loc: typeof faint) => loc.locator('.title').evaluate((el) => {
      let o = 1;
      for (let n: Element | null = el; n; n = n.parentElement) o *= parseFloat(getComputedStyle(n).opacity);
      return o;
    });
    expect(await chain(faint)).toBe(1);
    expect(await chain(solid)).toBe(1);

    const fb = (await faint.boundingBox())!;
    const sb = (await solid.boundingBox())!;
    const ft = (await faint.locator('.title').boundingBox())!;
    const st = (await solid.locator('.title').boundingBox())!;
    // On the tile face near its left edge, mid-height: clear of the title, icon and border.
    const faceF: [number, number] = [fb.x + 8, fb.y + fb.height / 2];
    const faceS: [number, number] = [sb.x + 8, sb.y + sb.height / 2];
    const expectedFace: RGB = [0, 1, 2].map((i) => Math.round(0.2 * BLUE[i] + 0.8 * WALL[i])) as RGB;

    // Poll until the tiles have painted (fonts, transitions) and the colours match.
    await expect
      .poll(async () => {
        const { at, whitest } = await sample(page, [faceF, faceS], [ft, st]);
        return dist(at[0], expectedFace) <= 8 && dist(at[1], BLUE) <= 6 && dist(whitest[0], whitest[1]) <= 12;
      }, { message: 'faint tile: face blended with the wallpaper, text as white as the solid tile' })
      .toBe(true);

    const { at, whitest } = await sample(page, [faceF, faceS], [ft, st]);
    // The backgrounds differ: the faint one shows the wallpaper through it ...
    expect(dist(at[0], at[1]), `faces ${at[0]} vs ${at[1]}`).toBeGreaterThan(100);
    expect(dist(at[0], expectedFace), `faint face ${at[0]} vs ${expectedFace}`).toBeLessThanOrEqual(8);
    // ... while the text matches the solid tile's (white; a faded title would be ~(255,255,204)).
    expect(dist(whitest[0], whitest[1]), `text ${whitest[0]} vs ${whitest[1]}`).toBeLessThanOrEqual(12);
    expect(dist(whitest[0], [255, 255, 255]), `faint text ${whitest[0]}`).toBeLessThanOrEqual(12);
  });

  // ---- the tab panel fills the screen (no edge)

  /** The canvas panel's bottom and the viewport height, in page coordinates. */
  const panelGeometry = (page: Page) => page.evaluate(() => {
    const el = document.querySelector('.canvas-panel');
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { bottom: r.bottom + window.scrollY, vh: window.innerHeight, docH: document.documentElement.scrollHeight };
  });

  // (Was the Showcase's Free tab, the short tab with a background. Free tabs are gone and the Showcase's
  // tabs are all long, so the short tab with a background is its own dashboard here.)
  test('the panel reaches the bottom of the screen on a short tab with a background, in view and edit mode', async ({ page, context }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const f = await importDash(page, context, [
      { name: 'Long', children: (id) => [tile(id('first'), 'First', 0, 0), tile(id('far'), 'Far', 0, 80)] },
      { name: 'Short', children: (id) => [tile(id('a'), 'Alpha', 4, 4), tile(id('big'), 'Big', 16, 4, { size: 'large' })] }
    ], { background: { kind: 'picture', picture: 'preset:galaxy.jpg', fit: 'cover', overlayOpacity: 0, overlayBlur: 0, opacity: 0.6 } });
    await page.goto(f.path);
    await page.getByRole('tab', { name: 'Switch to Short tab' }).click();
    await expect(page.getByRole('tab', { name: 'Switch to Short tab' })).toHaveAttribute('aria-selected', 'true');
    await expect(page.locator('.canvas-panel')).toBeVisible();

    for (const mode of ['view', 'edit'] as const) {
      if (mode === 'edit') {
        await enterEdit(page);
        await expect(page.locator('.canvas-panel.editing')).toBeVisible();
      }
      await expect
        .poll(async () => {
          const g = await panelGeometry(page);
          return g ? g.bottom >= g.vh - 1 : false;
        }, { message: `${mode} mode: the panel reaches the bottom of the viewport` })
        .toBe(true);
      const g = (await panelGeometry(page))!;
      // A short tab is the content case this checks: the page does not need to scroll.
      expect(g.docH, `${mode}: short content, page height ${g.docH} vs viewport ${g.vh}`).toBeLessThanOrEqual(g.vh + 1);
      expect(g.bottom, `${mode}: panel bottom ${g.bottom} vs viewport ${g.vh}`).toBeLessThanOrEqual(g.vh + 1);
    }
  });

  test('on a long tab the panel grows with its content and contains its last tile', async ({ page, context }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const f = await importDash(page, context, [{
      name: 'Long',
      children: (id) => [tile(id('first'), 'First', 0, 0), tile(id('last'), 'Last', 0, 160)]
    }]);
    await page.goto(f.path);
    const last = page.locator(`[data-node-id="${f.id('last')}"]`);
    await expect(last).toBeAttached();
    for (const mode of ['view', 'edit'] as const) {
      if (mode === 'edit') await enterEdit(page);
      await expect
        .poll(async () => page.evaluate((id) => {
          const panel = document.querySelector('.canvas-panel')?.getBoundingClientRect();
          const t = document.querySelector(`[data-node-id="${CSS.escape(id)}"]`)?.getBoundingClientRect();
          if (!panel || !t) return 'missing';
          if (t.bottom <= window.innerHeight) return `tile ends at ${t.bottom}, not below the fold`;
          return panel.top <= t.top && panel.bottom >= t.bottom ? 'contained' : `panel ${panel.top}-${panel.bottom} vs tile ${t.top}-${t.bottom}`;
        }, f.id('last')), { message: `${mode} mode: the last tile is inside the panel` })
        .toBe('contained');
    }
  });

  // ---- log in from the pencil, in place

  /** A fresh browser context with no session (logged out), same server. */
  async function loggedOutPage(browser: Browser): Promise<{ page: Page; ctx: BrowserContext }> {
    // Explicitly empty: in Playwright Test a new context would otherwise inherit the project's auth.json.
    const ctx = await browser.newContext({
      baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
    });
    return { page: await ctx.newPage(), ctx };
  }

  /** Logged out on a dashboard: the pencil opens the sign-in dialog; sign in with the test admin. */
  async function signInFromPencil(page: Page) {
    const pencil = page.getByRole('button', { name: 'Enter edit mode' });
    await expect(pencil).toBeVisible();
    await pencil.click();
    const dlg = page.getByRole('dialog', { name: 'Sign in' });
    await expect(dlg).toBeVisible();
    await expect(dlg.getByLabel('Password', { exact: true })).toBeFocused();
    await dlg.getByLabel('Password', { exact: true }).fill(ADMIN_TEST_PASSWORD);
    await dlg.getByLabel('Password', { exact: true }).press('Enter');
    await expect(dlg).toHaveCount(0);
  }

  test('logged out on a dashboard: pencil, sign in, and edit mode is on, on the same dashboard', async ({ page, context, browser }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    const { page: anon, ctx } = await loggedOutPage(browser);
    try {
      await anon.goto(f.path);
      await expect(anon.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);

      // A wrong password: the error is in the dialog, which stays open; nothing else changes.
      await anon.getByRole('button', { name: 'Enter edit mode' }).click();
      const dlg = anon.getByRole('dialog', { name: 'Sign in' });
      await dlg.getByLabel('Password', { exact: true }).fill('definitely-wrong');
      await dlg.getByRole('button', { name: 'Sign in' }).click();
      await expect(dlg.getByRole('alert')).toContainText('That password is wrong');
      await expect(dlg).toBeVisible();
      await dlg.getByRole('button', { name: 'Cancel' }).click();
      await expect(dlg).toHaveCount(0);
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);

      await signInFromPencil(anon);
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      await expect(anon.getByRole('button', { name: 'Exit edit mode' })).toBeVisible();
      expect(new URL(anon.url()).pathname).toBe(f.path);
      // The edit session is on this dashboard: its tile opens the editor.
      await anon.locator(`[data-node-id="${f.id('a')}"]`).click({ button: 'right' });
      await anon.getByRole('menuitem', { name: 'Edit' }).click();
      await expect(anon.getByRole('dialog').locator('input#name')).toHaveValue('Alpha');
    } finally {
      await closeContext(ctx);
    }
  });

  test('signed in, the pencil pressed before HOPS has answered who is signed in: it waits, then edits, and never asks to sign in', async ({ page, context }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    // The sign-in check is held back until the test lets it answer.
    let letAnswer!: () => void;
    const held = new Promise<void>((resolve) => { letAnswer = resolve; });
    let asked = 0;
    await page.route('**/api/auth/check', async (route) => {
      asked++;
      await held;
      await route.continue();
    });
    await page.goto(f.path);
    await expect(page.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
    await expect.poll(() => asked).toBeGreaterThan(0);

    const pencil = page.getByRole('button', { name: 'Enter edit mode' });
    await pencil.click();
    await expect(pencil).toHaveAttribute('aria-busy', 'true');
    await expect(pencil).toHaveAttribute('title', 'Checking sign-in…');
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);

    letAnswer();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);
    await page.getByRole('button', { name: 'Exit edit mode' }).click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);
  });

  test('signed in, the pencil pressed before the dashboards have arrived: it waits, then edits, with no error', async ({ page, context }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    // Every read of the dashboards is held back until the test lets it answer.
    let letAnswer!: () => void;
    const held = new Promise<void>((resolve) => { letAnswer = resolve; });
    await page.route(/\/api\/config(\?|$)/, async (route) => {
      await held;
      await route.continue();
    });
    await page.goto(f.path);
    const pencil = page.getByRole('button', { name: 'Enter edit mode' });
    await expect(page.getByRole('button', { name: 'Sign out' })).toBeVisible(); // the sign-in check has answered
    await pencil.click();
    await expect(pencil).toHaveAttribute('title', 'Loading…');
    await expect(page.getByText("There's no dashboard here to edit.")).toHaveCount(0);

    letAnswer();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await page.getByRole('button', { name: 'Exit edit mode' }).click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);
  });

  test('a parked draft is restored after signing back in through the pencil dialog', async ({ page, context, browser }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    const { page: anon, ctx } = await loggedOutPage(browser);
    try {
      await anon.goto(f.path);
      await signInFromPencil(anon);
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toBeVisible();

      // A dirty draft: rename the tile (not saved).
      await anon.locator(`[data-node-id="${f.id('a')}"]`).click({ button: 'right' });
      await anon.getByRole('menuitem', { name: 'Edit' }).click();
      const tileDlg = anon.getByRole('dialog');
      await tileDlg.locator('input#name').fill('Alpha draft');
      await tileDlg.getByRole('button', { name: /^Save$/ }).click();
      await expect(anon.locator(`[data-node-id="${f.id('a')}"]`)).toContainText('Alpha draft');

      // The session ends on the server; the next save finds out (401) and parks the draft.
      const csrf = (await ctx.cookies()).find((c) => c.name === 'hops_csrf')!.value;
      const out = await anon.request.post('/api/auth/logout', { headers: { 'X-CSRF-Token': csrf } });
      expect(out.ok(), `logout: ${out.status()}`).toBeTruthy();
      await anon.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
      await expect(anon.locator('.parked-banner')).toContainText('sign in to save your changes');
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);

      // Back in through the pencil dialog: edit mode is on with the draft restored.
      await signInFromPencil(anon);
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      await expect(anon.locator('.parked-banner')).toHaveCount(0);
      await expect(anon.locator(`[data-node-id="${f.id('a')}"]`)).toContainText('Alpha draft');
      await expect(anon.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(1);
      // Nothing reached the server while signed out.
      const stored = await readDashboard(page, f.dash);
      expect(JSON.stringify(stored)).toContain('"Alpha"');
      expect(JSON.stringify(stored)).not.toContain('Alpha draft');
    } finally {
      await closeContext(ctx);
    }
  });

  // ---- every item edits the same way (handle, double-click, menu)

  /** One dashboard with a tile, an expanded folder and a collapsed folder on Main, and a second tab. */
  async function itemsDash(page: Page, context: BrowserContext) {
    return importDash(page, context, [
      {
        name: 'Main',
        children: (id) => [
          tile(id('a'), 'Alpha', 0, 0),
          folder(id('grp'), 'Group', placement(8, 0, 16, 12), [kid(id('in'), 'Inner')]),
          folder(id('box'), 'Box', placement(32, 0, 16, 12), [kid(id('bx'), 'Boxed')], { open: false })
        ]
      },
      { name: 'Two', children: (id) => [tile(id('t2a'), 'Tango')] }
    ]);
  }

  /** The three ways in, for one item: its handle, a double-click, and its menu's Edit. */
  async function editsThreeWays(
    page: Page,
    o: {
      item: ReturnType<Page['locator']>;
      handle: string;
      dialog: string;
      field: ReturnType<Page['locator']>;
      value: string;
      dblAt?: { x: number; y: number };
    }
  ) {
    const dlg = page.getByRole('dialog', { name: o.dialog });
    const handle = page.getByRole('button', { name: o.handle, exact: true });
    // Hidden (and click-through) until the item is hovered; then shown.
    await page.mouse.move(2, 2);
    await expect(handle).toHaveCSS('opacity', '0');
    await o.item.hover({ position: o.dblAt });
    await expect(handle).toHaveCSS('opacity', '1');
    // 1. The handle.
    await handle.click();
    await expect(dlg).toBeVisible();
    await expect(o.field).toHaveValue(o.value);
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    // 2. Double-click.
    await o.item.dblclick({ position: o.dblAt });
    await expect(dlg).toBeVisible();
    await expect(o.field).toHaveValue(o.value);
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    // 3. Right-click: the shared menu; its Edit opens the same dialog.
    await o.item.click({ button: 'right', position: o.dblAt });
    const menu = page.getByRole('menu');
    await expect(menu).toBeVisible();
    await menu.getByRole('menuitem', { name: 'Edit…', exact: true }).click();
    await expect(dlg).toBeVisible();
    await expect(o.field).toHaveValue(o.value);
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    // 4. Keyboard: the handle is a real button; focusing it shows it and Enter edits.
    await page.mouse.move(2, 2);
    await handle.focus();
    await expect(handle).toHaveCSS('opacity', '1');
    await page.keyboard.press('Enter');
    await expect(dlg).toBeVisible();
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(dlg).toHaveCount(0);
  }

  test('tile: the handle, a double-click and the menu all edit it', async ({ page, context }) => {
    const f = await itemsDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    await editsThreeWays(page, {
      item: page.locator(`[data-node-id="${f.id('a')}"]`),
      handle: 'Edit Alpha',
      dialog: 'Edit tile',
      field: page.getByRole('dialog').locator('input#name'),
      value: 'Alpha',
      // Clear of the tick box (the badge on the tile's top-left corner, Task 120) and the handle.
      dblAt: { x: 70, y: 40 }
    });
  });

  test('expanded folder: the handle, a double-click and the menu all edit it', async ({ page, context }) => {
    const f = await itemsDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    await editsThreeWays(page, {
      item: page.locator(`[data-node-id="${f.id('grp')}"]`),
      handle: 'Edit Group',
      dialog: 'Edit folder',
      field: page.locator('#folder-name'),
      value: 'Group',
      dblAt: { x: 60, y: 20 }
    });
    // The double-click on its bar edited it and never also closed it (fix round 1 of batch F).
    await expect(page.locator(`[data-node-id="${f.id('grp')}"]`)).toHaveClass(/\bopen\b/);
  });

  test('collapsed folder: the handle, a double-click and the menu edit it; "Open" in its menu opens it in place', async ({ page, context }) => {
    const f = await itemsDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const item = page.locator(`[data-node-id="${f.id('box')}"]`);
    await editsThreeWays(page, {
      item,
      handle: 'Edit Box',
      dialog: 'Edit folder',
      field: page.locator('#folder-name'),
      value: 'Box',
      dblAt: { x: 30, y: 60 }
    });
    // A double-click edited it: it never opened.
    await expect(item).toHaveClass(/collapsed/);
    await item.click({ button: 'right', position: { x: 30, y: 60 } });
    await page.getByRole('menu').getByRole('menuitem', { name: 'Open', exact: true }).click();
    // in place (edit mode: its saved default), never a pop-over.
    await expect(item).toHaveAttribute('role', 'group');
    await expect(page.locator('[role="dialog"]')).toHaveCount(0);
  });

  test('collapsed folder outside edit mode: a click opens it in place and there is no handle', async ({ page, context }) => {
    const f = await itemsDash(page, context);
    await page.goto(f.path);
    await expect(page.locator(`[data-node-id="${f.id('box')}"]`)).toBeVisible();
    await expect(page.locator('[data-edit-handle]')).toHaveCount(0);
    await page.locator(`[data-node-id="${f.id('box')}"]`).click({ position: { x: 30, y: 60 } });
    await expect(page.getByRole('group', { name: 'Box folder' })).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);
  });

  test('tab: the handle, a double-click and the menu all edit it; the menu also duplicates and deletes', async ({ page, context }) => {
    const f = await itemsDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    // The old per-tab pencil, duplicate and delete buttons are gone.
    await expect(page.locator('.tab-control-btn')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Duplicate Two tab' })).toHaveCount(0);
    const tab = page.getByRole('tab', { name: 'Switch to Two tab' });
    await editsThreeWays(page, {
      item: tab,
      handle: 'Edit Two tab',
      dialog: 'Edit tab',
      field: page.getByRole('dialog').getByLabel('Name *', { exact: true }),
      value: 'Two'
    });
    // The double-click's clicks switched to the tab — harmless, and still the tab edited.
    await expect(tab).toHaveAttribute('aria-selected', 'true');

    // Duplicate from the menu: the copy is shown.
    await tab.click({ button: 'right' });
    const menu = page.getByRole('menu', { name: 'Tab actions: Two' });
    await expect(menu.getByRole('menuitem')).toHaveText(['Edit…', 'Tick', 'Select everything on Two', 'Select all tabs', 'Move or copy to…', 'Duplicate', 'Tab order…', 'Delete']);
    await menu.getByRole('menuitem', { name: 'Duplicate' }).click();
    const copy = page.getByRole('tab', { name: 'Switch to Two (Copy) tab' });
    await expect(copy).toHaveAttribute('aria-selected', 'true');
    // Delete from the menu (asks first).
    await copy.click({ button: 'right' });
    await page.getByRole('menu').getByRole('menuitem', { name: 'Delete', exact: true }).click();
    await page.getByRole('button', { name: 'Delete', exact: true }).last().click();
    await expect(copy).toHaveCount(0);
    await expect(page.getByRole('tab')).toHaveCount(2);
  });
});

// ---- nested handles never overlap; touch shows them without hover

/** An untitled folder (showTitle false) with a tile in its top-right corner, and a tile beside it. */
async function nestedDash(page: Page, context: BrowserContext) {
  return importDash(page, context, [{
    name: 'Main',
    children: (id) => [
      tile(id('out'), 'Outside', 0, 0),
      folder(id('nf'), 'Plain', placement(8, 4, 16, 12), [kid(id('corner'), 'Corner')], { showTitle: false })
    ]
  }]);
}

const overlaps = (a: Box, b: Box) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

test.describe('handles: innermost only, never overlapping', () => {
  test('an untitled folder with a tile in its top-right corner: the tile\'s handle edits the tile', async ({ page, context }) => {
    const f = await nestedDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const corner = page.locator(`[data-node-id="${f.id('corner')}"]`);
    const tileHandle = page.getByRole('button', { name: 'Edit Corner', exact: true });
    const folderHandle = page.getByRole('button', { name: 'Edit Plain', exact: true });
    await corner.hover({ position: { x: 20, y: 40 } });
    // Only the innermost hovered item shows its handle.
    await expect(tileHandle).toHaveCSS('opacity', '1');
    await expect(folderHandle).toHaveCSS('opacity', '0');
    const tb = (await tileHandle.boundingBox())!;
    await page.mouse.move(tb.x + tb.width / 2, tb.y + tb.height / 2);
    await page.mouse.down();
    await page.mouse.up();
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    await expect(dlg).toBeVisible();
    await expect(dlg.locator('input#name')).toHaveValue('Corner');
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    // The folder's own handle (on its frame, outside its content) still edits the folder.
    // (Closing the dialog returns focus to the tile's handle, which keeps it shown: drop that focus.)
    await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
    const nf = page.locator(`[data-node-id="${f.id('nf')}"]`);
    await nf.hover({ position: { x: 4, y: 60 } });
    await expect(folderHandle).toHaveCSS('opacity', '1');
    await expect(tileHandle).toHaveCSS('opacity', '0');
    await folderHandle.click();
    const fdlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(fdlg.locator('#folder-name')).toHaveValue('Plain');
    await fdlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    // Never overlapping, whatever is shown.
    expect(overlaps((await folderHandle.boundingBox())!, (await tileHandle.boundingBox())!)).toBe(false);
  });
});

test.describe('handles on a touch device (hover: none)', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 1280, height: 900 } });

  test('every handle is shown without hovering, none overlap, and a tap on the tile\'s edits the tile', async ({ page, context }) => {
    const f = await nestedDash(page, context);
    await page.goto(f.path);
    expect(await page.evaluate(() => matchMedia('(hover: none)').matches)).toBe(true);
    await page.getByRole('button', { name: 'Enter edit mode' }).tap();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    const names = ['Edit Outside', 'Edit Corner', 'Edit Plain', 'Edit Main tab'];
    const boxes: Box[] = [];
    for (const n of names) {
      const h = page.getByRole('button', { name: n, exact: true });
      await expect(h).toHaveCSS('opacity', '1');
      boxes.push((await h.boundingBox())!);
    }
    for (let i = 0; i < boxes.length; i++)
      for (let j = i + 1; j < boxes.length; j++)
        expect(overlaps(boxes[i], boxes[j]), `${names[i]} vs ${names[j]}`).toBe(false);
    await page.getByRole('button', { name: 'Edit Corner', exact: true }).tap();
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    await expect(dlg).toBeVisible();
    await expect(dlg.locator('input#name')).toHaveValue('Corner');
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).tap();
    await page.getByRole('button', { name: 'Edit Plain', exact: true }).tap();
    await expect(page.getByRole('dialog', { name: 'Edit folder' }).locator('#folder-name')).toHaveValue('Plain');
  });
});

// ---- Escape closes edit dialogs (pre-existing bug: Modal stopped every keydown, so its
// window-level Escape never ran in a real browser). Innermost first; no other key leaks.

test.describe('Escape in edit dialogs (real browser)', () => {
  async function escDash(page: Page, context: BrowserContext) {
    return importDash(page, context, [
      { name: 'Main', children: (id) => [tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0)] },
      { name: 'Two', children: (id) => [tile(id('t2'), 'Tango')] }
    ]);
  }

  test('Escape closes the tile dialog without saving; arrow keys and Delete stay inside it', async ({ page, context }) => {
    const f = await escDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const a = page.locator(`[data-node-id="${f.id('a')}"]`);
    await a.click(); // selected: a Delete reaching the page would delete it
    await a.dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    await expect(dlg).toBeVisible();
    await dlg.locator('input#name').fill('Alpha changed');
    // Arrow keys and Delete on a button inside the dialog stay inside it.
    const cancel = dlg.getByRole('button', { name: 'Cancel', exact: true });
    await cancel.focus();
    for (const k of ['ArrowDown', 'ArrowRight', 'ArrowUp', 'ArrowLeft', 'Delete']) await page.keyboard.press(k);
    await expect(dlg).toBeVisible();
    expect(await page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]'))).toBe(true);
    await expect(a).toBeVisible();
    // Escape (focus in a text field): closes it, nothing applied.
    await dlg.locator('input#name').focus();
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
    await expect(a).toContainText('Alpha');
    await expect(a).not.toContainText('Alpha changed');
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
  });

  test('nested: Escape closes only the innermost (icon picker, then icon editor, then the tile dialog)', async ({ page, context }) => {
    const f = await escDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    await page.locator(`[data-node-id="${f.id('a')}"]`).dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    await dlg.getByRole('button', { name: /Edit icon/ }).click();
    const iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
    await expect(iconDlg).toBeVisible();
    await iconDlg.getByRole('button', { name: /Browse/ }).click();
    const picker = page.getByRole('dialog', { name: 'Choose an icon' });
    await expect(picker).toBeVisible();
    await expect.poll(() => page.evaluate(() => !!document.activeElement?.closest('[aria-labelledby="icon-picker-title"]'))).toBe(true);

    await page.keyboard.press('Escape');
    await expect(picker).toHaveCount(0);
    await expect(iconDlg).toBeVisible();
    await expect(dlg).toBeVisible();
    await iconDlg.locator('#icon-edit-input').focus();
    await page.keyboard.press('Escape');
    await expect(iconDlg).toHaveCount(0);
    await expect(dlg).toBeVisible();
    await dlg.locator('input#name').focus();
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
  });

  test('nested: Escape in the tab background picker closes the picker, then the tab dialog', async ({ page, context }) => {
    const f = await escDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    await page.getByRole('tab', { name: 'Switch to Two tab' }).dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit tab' });
    await expect(dlg).toBeVisible();
    await dlg.getByRole('button', { name: 'Background…' }).click();
    const picker = page.getByRole('dialog', { name: 'Tab background' });
    await expect(picker).toBeVisible();
    await expect.poll(() => page.evaluate(() => !!document.activeElement?.closest('[aria-labelledby="background-config-title"]'))).toBe(true);
    await page.keyboard.press('Escape');
    await expect(picker).toHaveCount(0);
    await expect(dlg).toBeVisible();
    await dlg.getByLabel('Name *', { exact: true }).focus();
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible(); // edit mode stays on
  });

  test('Escape closes the dashboard dialog and discards its edits', async ({ page, context }) => {
    const f = await escDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    await page.getByRole('button', { name: 'Edit dashboard' }).click();
    const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
    await expect(dlg).toBeVisible();
    await dlg.getByRole('tab', { name: 'Header' }).click();
    await dlg.getByLabel(/Custom title/).fill('Never applied');
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
    await expect(page.getByText('Never applied')).toHaveCount(0);
  });
});

// ---- one dashboard dialog (Header, Background, Settings), one Save, one undo step

test.describe('one dashboard dialog', () => {
  async function dash(page: Page, context: BrowserContext) {
    return importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
  }

  test('the three old buttons are gone; one labelled "Dashboard" pencil opens one dialog with three sections', async ({ page, context }) => {
    const f = await dash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    for (const t of ['Configure Background', 'Configure Header', 'Dashboard settings']) {
      await expect(page.getByTitle(t, { exact: true })).toHaveCount(0);
    }
    const handle = page.getByRole('button', { name: 'Edit dashboard' });
    await expect(handle).toBeVisible();
    await expect(handle).toHaveText('Dashboard');
    await expect(handle).toHaveCSS('opacity', '1');
    await handle.click();
    const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
    await expect(dlg.getByRole('tab')).toHaveText(['Name', 'Header', 'Background', 'Settings']);
  });

  test('a header title and a background preset in one Save: one undo step; both persist after the toolbar Save and a reload', async ({ page, context }) => {
    // A dashboard with a background of its own (a colour), so its Background section offers Image.
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }], { background: { kind: 'colour', color: '#1e293b' } });
    await page.goto(f.path);
    await enterEdit(page);
    await page.getByRole('button', { name: 'Edit dashboard' }).click();
    const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
    await dlg.getByRole('tab', { name: 'Header' }).click();
    await dlg.getByLabel(/Custom title/).fill('Walkthrough Title');
    await dlg.getByRole('tab', { name: 'Background' }).click();
    await dlg.getByRole('button', { name: /^Image$/ }).click();
    await dlg.getByRole('searchbox', { name: 'Search' }).fill('Dark server racks');
    await dlg.getByRole('button', { name: 'Choose Dark server racks' }).click();
    await expect(dlg.locator('[data-chosen-picture] img')).toHaveAttribute('src', /^\/presets\/network-grid\.jpg\?v=/); // drawn with the build's version
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    await expect(page.locator('nav').getByText('Walkthrough Title')).toBeVisible();

    // One undo step for both.
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await bar.getByRole('button', { name: 'Undo' }).click();
    await expect(page.locator('nav').getByText('Walkthrough Title')).toHaveCount(0);
    await expect(bar.getByRole('button', { name: 'Undo' })).toBeDisabled();
    await bar.getByRole('button', { name: 'Redo' }).click();
    await expect(page.locator('nav').getByText('Walkthrough Title')).toBeVisible();

    await bar.getByRole('button', { name: /Save/ }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
    await page.reload();
    await expect(page.locator('nav').getByText('Walkthrough Title')).toBeVisible();
    const stored = await readDashboard(page, f.dash);
    expect(stored.header).toMatchObject({ title: 'own', titleText: 'Walkthrough Title' });
    expect(stored.background).toMatchObject({ kind: 'picture', picture: 'preset:network-grid.jpg' });
  });

  test('the dashboard\'s Settings go into the draft with the header (one step): nothing is sent until the toolbar\'s Save', async ({ page, context }) => {
    const f = await dash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const settingsPuts: string[] = [];
    page.on('request', (r) => {
      if (r.method() === 'PUT' && /\/api\/dashboards\/[^/]+\/settings$/.test(r.url())) settingsPuts.push(r.url());
    });
    await page.getByRole('button', { name: 'Edit dashboard' }).click();
    const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
    await dlg.getByRole('tab', { name: 'Header' }).click();
    await dlg.getByLabel(/Custom title/).fill('With settings');
    await dlg.getByRole('tab', { name: 'Settings' }).click();
    await dlg.getByLabel('Different for this dashboard: Leave edit mode after').check();
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
    expect(settingsPuts).toEqual([]);
    // Undo takes both back in one step.
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await bar.getByRole('button', { name: /^Undo/ }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
    await bar.getByRole('button', { name: /^Redo/ }).click();
    // The toolbar's Save sends them in one write.
    const put = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith(`/api/dashboards/${encodeURIComponent(f.dash)}`));
    await bar.getByRole('button', { name: /Save/ }).click();
    expect((await put).status()).toBe(200);
    expect(settingsPuts).toEqual([]);
    const s = await (await page.request.get(`/api/dashboards/${encodeURIComponent(f.dash)}/settings`)).json();
    expect(s.overrides.editIdleTimeoutMinutes).not.toBeNull();
  });
});

// ---- Settings is the admin home; "/" shows a dashboard
test.describe('Settings is the admin home; / shows a dashboard', () => {
  /** A fresh browser context with no session (logged out), same server. */
  async function anonPage(browser: Browser): Promise<{ page: Page; ctx: BrowserContext }> {
    const ctx = await browser.newContext({
      baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
    });
    return { page: await ctx.newPage(), ctx };
  }

  /** The first dashboard in display order, as the server stores it. */
  async function firstDashboard(page: Page): Promise<{ id: string; path: string; name: string }> {
    const cfg = await (await page.request.get('/api/config')).json();
    const all = cfg.dashboards.map((d: { order?: number }, i: number) => ({ d, i, k: typeof d.order === 'number' ? d.order : Infinity }));
    all.sort((a: { k: number; i: number }, b: { k: number; i: number }) => (a.k === b.k ? a.i - b.i : a.k - b.k));
    expect(all.length, 'the server has at least one dashboard').toBeGreaterThan(0);
    return all[0].d;
  }

  test('logged out, the gear opens Settings with the sign-in dialog in place; a wrong password stays in the dialog', async ({ page, context, browser }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.goto(f.path);
      await expect(anon.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
      await expect(anon.getByRole('button', { name: 'Sign out' })).toHaveCount(0);
      await anon.getByRole('link', { name: 'Settings' }).click();
      // The gear's /settings opens its first page, Dashboards.
      await expect(anon).toHaveURL(/\/settings\/dashboards$/);
      const dlg = anon.getByRole('dialog', { name: 'Sign in' });
      await expect(dlg).toBeVisible();
      await expect(dlg).toContainText('Sign in to open Settings.');
      await expect(dlg.getByLabel('Password', { exact: true })).toBeFocused();
      // Nothing admin shows behind the dialog: no sidebar, no dashboard list.
      await expect(anon.getByRole('navigation', { name: 'Settings sections' })).toHaveCount(0);
      await expect(anon.getByRole('button', { name: 'New dashboard' })).toHaveCount(0);

      // A wrong password: the reason shows once, in the dialog (no second copy in a toast), and
      // the cursor is back in the password field.
      await dlg.getByLabel('Password', { exact: true }).fill('definitely-wrong');
      await dlg.getByLabel('Password', { exact: true }).press('Enter');
      await expect(dlg.getByRole('alert')).toContainText('That password is wrong');
      await expect(anon.locator('.toast-error')).toHaveCount(0);
      await expect(dlg.getByLabel('Password', { exact: true })).toBeFocused();
      await expect(dlg).toBeVisible();

      // The right one: Settings, in place.
      await dlg.getByLabel('Password', { exact: true }).fill(ADMIN_TEST_PASSWORD);
      await dlg.getByLabel('Password', { exact: true }).press('Enter');
      await expect(dlg).toHaveCount(0);
      await expect(anon).toHaveURL(/\/settings\/dashboards$/);
      // Every section is in the sidebar; this page is Dashboards.
      const side = anon.getByRole('navigation', { name: 'Settings sections' });
      // The section links only: on a Dashboards page its own pages are listed under it too.
      const sections = ['Dashboards', 'Icons', 'Backgrounds', 'Global settings', 'Discovery', 'HOPS helpers', 'Backups', 'Database', 'Logs', 'Password', 'Factory reset'];
      await expect(side.locator('a.side-item')).toHaveText(sections);
      // Each section's accessible name is exactly its label (the icon adds nothing to it).
      for (const name of sections) await expect(side.locator('a.side-item').and(anon.getByRole('link', { name, exact: true }))).toHaveCount(1);
      await expect(side.getByRole('list', { name: 'Dashboards pages' }).getByRole('link')).toHaveText(['Manage dashboards', 'Add to HOPS bookmark', 'Dead links', 'Duplicates', 'Blocked status checks']);
      await expect(side.getByRole('button', { name: 'Sign out' })).toBeVisible();
      await expect(anon.getByRole('heading', { name: 'Dashboards', level: 2, exact: true })).toBeVisible();
      await expect(anon.locator('.dashboard-info .row-title').filter({ hasText: `walkthrough ${f.path.slice(1)}` })).toBeVisible();
      await expect(anon.getByRole('button', { name: 'Sign out' }).first()).toBeVisible();
    } finally {
      await closeContext(ctx);
    }
  });

  test('Cancel on the Settings sign-in goes back to the dashboard you came from', async ({ page, context, browser }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.goto(f.path);
      await expect(anon.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
      await anon.getByRole('link', { name: 'Settings' }).click();
      const dlg = anon.getByRole('dialog', { name: 'Sign in' });
      await expect(dlg).toBeVisible();
      await dlg.getByRole('button', { name: 'Cancel' }).click();
      await expect(dlg).toHaveCount(0);
      await expect(anon).toHaveURL(new RegExp(`${f.path}$`));
      await expect(anon.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
      const check = await (await anon.request.get('/api/auth/check')).json();
      expect(check.authenticated).toBe(false);
    } finally {
      await closeContext(ctx);
    }
  });

  test('"/" lands on the first dashboard (logged in and logged out), replacing itself in history', async ({ page, browser }) => {
    const first = await firstDashboard(page);
    await page.goto('/settings/global');
    await expect(page.getByRole('heading', { name: 'Global settings', level: 2 })).toBeVisible();
    await page.goto('/');
    await expect(page).toHaveURL(new RegExp(`${first.path}$`));
    await expect(page.locator('.center-title')).toHaveText(first.name);
    // "/" replaced itself: Back goes to the page before it, not to "/" (which would forward again).
    await page.goBack();
    await expect(page).toHaveURL(/\/settings\/global$/);

    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.goto('/');
      await expect(anon).toHaveURL(new RegExp(`${first.path}$`));
      await expect(anon.locator('.center-title')).toHaveText(first.name);
    } finally {
      await closeContext(ctx);
    }
  });

  test('with zero dashboards "/" says "No dashboards yet" and its button opens Settings (logged in and logged out)', async ({ page, context, browser }) => {
    // Keep every dashboard (the export), delete them all, and put them back afterwards.
    const exp = await page.request.get('/api/config/export?scope=dashboards');
    expect(exp.status()).toBe(200);
    const bundle = await exp.json();
    // The export file keeps its lists inside "content" (store.Export), never at its top.
    const ids: string[] = bundle.content.dashboards.map((d: { id: string }) => d.id);
    expect(ids.length).toBeGreaterThan(0);
    // An import gives fresh ids: what comes back is each dashboard at its name and address.
    const placeOf = (d: { name: string; path: string }) => `${d.name} ${d.path}`;
    const places: string[] = bundle.content.dashboards.map(placeOf);
    try {
      for (const id of ids) {
        const cfg = await (await page.request.get('/api/config')).json();
        const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
        const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
          headers: { 'X-CSRF-Token': await getCsrfToken(context) }
        });
        expect(r.ok(), `delete ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
      }
      expect((await (await page.request.get('/api/config')).json()).dashboards).toEqual([]);

      await page.goto('/');
      await expect(page.getByRole('heading', { name: 'No dashboards yet' })).toBeVisible();
      await expect(page).toHaveURL(/\/$/);
      await page.getByRole('button', { name: 'Open settings' }).click();
      await expect(page).toHaveURL(/\/settings\/dashboards$/);
      await expect(page.getByRole('heading', { name: 'Dashboards', level: 2 })).toBeVisible();
      await expect(page.getByRole('button', { name: 'New dashboard' })).toBeVisible();

      // Logged out: the same empty state; its button opens Settings, which signs in in place.
      const { page: anon, ctx } = await anonPage(browser);
      try {
        await anon.goto('/');
        await expect(anon.getByRole('heading', { name: 'No dashboards yet' })).toBeVisible();
        await expect(anon).toHaveURL(/\/$/);
        await anon.getByRole('button', { name: 'Open settings' }).click();
        await expect(anon).toHaveURL(/\/settings\/dashboards$/);
        await expect(anon.getByRole('heading', { name: 'Dashboards', level: 2 })).toHaveCount(0);
        await signInDialog(anon);
        await expect(anon).toHaveURL(/\/settings\/dashboards$/);
        await expect(anon.getByRole('heading', { name: 'Dashboards', level: 2 })).toBeVisible();
        await expect(anon.getByRole('button', { name: 'New dashboard' })).toBeVisible();
      } finally {
        await closeContext(ctx);
      }
    } finally {
      const r = await page.request.post('/api/config/import', {
        headers: { 'X-CSRF-Token': await getCsrfToken(context) },
        multipart: { file: { name: 'restore.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(bundle)) } }
      });
      expect(r.status(), `restore: ${await r.text()}`).toBe(200);
      const after = (await (await page.request.get('/api/config')).json()).dashboards.map(placeOf);
      expect(after.sort()).toEqual([...places].sort());
    }
  });

  test('Sign out: from the navbar it stays on the dashboard, signed out; from Settings it leaves Settings', async ({ page, context, browser }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    // Its own session: logging out must not end the shared one the other tests use.
    const { page: own, ctx } = await anonPage(browser);
    try {
      await login(own);
      await own.goto(f.path);
      await expect(own.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
      await own.getByRole('button', { name: 'Sign out' }).click();
      await expect(own.getByRole('button', { name: 'Sign out' })).toHaveCount(0);
      await expect(own).toHaveURL(new RegExp(`${f.path}$`));
      await expect(own.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
      await expect(own.getByRole('button', { name: 'Enter edit mode' })).toHaveAttribute('title', 'Sign in to edit this dashboard');
      expect((await (await own.request.get('/api/auth/check')).json()).authenticated).toBe(false);

      // Again, from the Settings sidebar: Settings is left (no sign-in dialog pops up).
      await own.goto('/settings');
      await signInDialog(own);
      const side = own.getByRole('navigation', { name: 'Settings sections' });
      await side.getByRole('button', { name: 'Sign out' }).click();
      await expect(own).not.toHaveURL(/\/settings(\/|$)/);
      await expect(own.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);
      await expect(own.getByRole('button', { name: 'Sign out' })).toHaveCount(0);
      expect((await (await own.request.get('/api/auth/check')).json()).authenticated).toBe(false);
    } finally {
      await closeContext(ctx);
    }
  });

  test('logged out from an admin page: Cancel on the Settings sign-in leaves for a dashboard, and Back does not loop', async ({ page, browser }) => {
    const first = await firstDashboard(page);
    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.goto(first.path);
      await expect(anon.locator('.center-title')).toHaveText(first.name);
      await anon.goto('/admin/discovery');
      // the old address redirects to Discovery's Settings page, which asks in place.
      await expect(anon).toHaveURL(/\/settings\/discovery$/);
      const dlg = anon.getByRole('dialog', { name: 'Sign in' });
      await expect(dlg).toBeVisible();
      await dlg.getByRole('button', { name: 'Cancel' }).click();
      await expect(anon).toHaveURL(new RegExp(`${first.path}$`));
      await expect(anon.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);
      // Back: the redirect replaced /admin/discovery, so it never sends you into it again.
      await anon.goBack();
      await expect(anon).not.toHaveURL(/\/admin\/discovery$/);
      if (/\/settings(\/|$)/.test(anon.url())) {
        await anon.getByRole('dialog', { name: 'Sign in' }).getByRole('button', { name: 'Cancel' }).click();
        await expect(anon).not.toHaveURL(/\/(settings|admin\/discovery)(\/|$)/);
      }
    } finally {
      await closeContext(ctx);
    }
  });

  test('an expired session on Settings asks for the password again in place (no redirect)', async ({ browser }) => {
    const { page: own, ctx } = await anonPage(browser);
    try {
      await login(own);
      await own.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Global settings' }).click();
      await expect(own.getByRole('heading', { name: 'Global settings', level: 2 })).toBeVisible();
      const csrf = (await ctx.cookies()).find((c) => c.name === 'hops_csrf')!.value;
      const out = await own.request.post('/api/auth/logout', { headers: { 'X-CSRF-Token': csrf } });
      expect(out.ok()).toBeTruthy();
      // The next request finds out (401): a setting save, which must not be stored.
      const input = own.locator('[id="setting-auth.login_rate_limit_per_min"]');
      const before = await input.inputValue();
      await input.fill(String(Number(before) - 1));
      await own.locator('.row', { has: input }).getByRole('button', { name: 'Save', exact: true }).click();
      const dlg = own.getByRole('dialog', { name: 'Sign in' });
      await expect(dlg).toBeVisible();
      await own.waitForTimeout(1000); // the old handler left after 300 ms
      await expect(own).toHaveURL(/\/settings\/global$/);
      await expect(dlg).toBeVisible();
      await signInDialog(own);
      await expect(own.getByRole('heading', { name: 'Global settings', level: 2 })).toBeVisible();
      await expect(own.locator('[id="setting-auth.login_rate_limit_per_min"]')).toHaveValue(before);
    } finally {
      await closeContext(ctx);
    }
  });

  test('with 8 dashboards at 1280px the navbar keeps the pencil, gear and Sign out clickable; the page is no wider than the screen; the switcher holds them all', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const dashes = [];
    for (let i = 0; i < 8; i++) {
      dashes.push(await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), `Tile ${i}`)] }]));
    }
    const f = dashes[7];
    await page.goto(f.path);
    await expect(page.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
    const pencil = page.getByRole('button', { name: 'Enter edit mode' });
    // trial: every actionability check, including that nothing else receives the click.
    await pencil.click({ trial: true, timeout: 3000 });
    await page.getByRole('link', { name: 'Settings' }).click({ trial: true, timeout: 3000 });
    await page.getByRole('button', { name: 'Sign out' }).click({ trial: true, timeout: 3000 });
    const widths = await page.evaluate(() => ({ doc: document.documentElement.scrollWidth, view: window.innerWidth }));
    expect(widths.doc).toBeLessThanOrEqual(widths.view);
    // Nothing in the bar overlaps: logo/version, the title (the switcher), the controls.
    const checkBar = async () => {
      const boxes = await page.evaluate(() =>
        ['.logo', '.center-title', '.nav-right'].map((sel) => {
          const r = document.querySelector(sel)!.getBoundingClientRect();
          return { sel, left: r.left, right: r.right, width: r.width };
        })
      );
      for (let i = 1; i < boxes.length; i++) {
        expect(boxes[i].left, `${boxes[i].sel} starts after ${boxes[i - 1].sel} ends`).toBeGreaterThanOrEqual(boxes[i - 1].right - 0.5);
      }
    };
    await checkBar();
    // No link row, no More — signed in, the title is the dashboard switcher.
    await expect(page.locator('.nav-links, .nav-link')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'More dashboards' })).toHaveCount(0);
    const switcher = page.locator('.navbar').getByRole('button', { name: /switch dashboard$/ });
    const menu = page.getByRole('menu', { name: 'Dashboards' });
    await expect(switcher).toBeVisible();
    // Every dashboard is reachable (in the switcher, once each), and the pencil really works.
    await switcher.click();
    const inMenu0 = await menu.getByRole('menuitem').evaluateAll((els) => els.map((e) => e.getAttribute('href')));
    await page.keyboard.press('Escape');
    for (const d of dashes) {
      expect(inMenu0.filter((h) => h === d.path), `${d.path} is one click away`).toHaveLength(1);
    }
    await pencil.click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    const editWidths = await page.evaluate(() => ({ doc: document.documentElement.scrollWidth, view: window.innerWidth }));
    expect(editWidths.doc).toBeLessThanOrEqual(editWidths.view);
    await checkBar();
    await page.getByRole('link', { name: 'Settings' }).click({ trial: true, timeout: 3000 });
    await page.getByRole('button', { name: 'Sign out' }).click({ trial: true, timeout: 3000 });
    // A dashboard in the switcher opens: one of these 8 (not the current one).
    await page.getByRole('button', { name: 'Exit edit mode' }).click();
    await switcher.click();
    const inMenu = await menu.getByRole('menuitem').evaluateAll((els) => els.map((e) => e.getAttribute('href')));
    const pick = dashes.find((d) => inMenu.includes(d.path) && d !== f);
    expect(pick, 'one of the 8 (not the current one) is in the switcher').toBeTruthy();
    await menu.locator(`[href="${pick!.path}"]`).click();
    await expect(page).toHaveURL(new RegExp(`${pick!.path}$`));
    await expect(page.locator(`[data-node-id="${pick!.id('a')}"]`)).toBeVisible();
  });

  test('logged out, /admin/discovery sends you to Settings to sign in', async ({ browser }) => {
    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.goto('/admin/discovery');
      // to Discovery's own Settings page (the old address redirects), signing in in place.
      await expect(anon).toHaveURL(/\/settings\/discovery$/);
      await expect(anon.getByRole('dialog', { name: 'Sign in' })).toBeVisible();
    } finally {
      await closeContext(ctx);
    }
  });
});


test.describe('one sign-in dialog at a time: navigating closes the pencil\'s', () => {
  async function anonPage(browser: Browser): Promise<{ page: Page; ctx: BrowserContext }> {
    const ctx = await browser.newContext({
      baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
    });
    return { page: await ctx.newPage(), ctx };
  }

  test('pencil dialog open, then Back to /settings: only Settings\' dialog, and its Sign in button signs in', async ({ page, context, browser }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.goto(f.path);
      await expect(anon.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
      // Client-side history: dashboard → /settings (→ /settings/dashboards) → (Cancel) dashboard.
      await anon.getByRole('link', { name: 'Settings' }).click();
      await expect(anon).toHaveURL(/\/settings\/dashboards$/);
      await anon.getByRole('dialog', { name: 'Sign in' }).getByRole('button', { name: 'Cancel' }).click();
      await expect(anon).toHaveURL(new RegExp(`${f.path}$`));
      await expect(anon.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);

      await anon.getByRole('button', { name: 'Enter edit mode' }).click();
      const dlg = anon.getByRole('dialog', { name: 'Sign in' });
      await expect(dlg).toHaveCount(1);
      await expect(dlg).toContainText('Sign in to edit this dashboard.');

      await anon.goBack();
      await expect(anon).toHaveURL(/\/settings\/dashboards$/);
      await expect(dlg).toHaveCount(1);
      await expect(dlg).toContainText('Sign in to open Settings.');
      expect(await anon.locator('form').count(), 'one sign-in form in the page').toBe(1);

      // The footer's Sign in button (not Enter) submits this dialog's own form.
      await dlg.getByLabel('Password', { exact: true }).fill(ADMIN_TEST_PASSWORD);
      await dlg.getByRole('button', { name: 'Sign in' }).click();
      await expect(dlg).toHaveCount(0);
      await expect(anon.getByRole('heading', { name: 'Dashboards', level: 2 })).toBeVisible();
      await expect(anon).toHaveURL(/\/settings\/dashboards$/);
      await expect(anon.getByText("There's no dashboard here to edit")).toHaveCount(0);
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);
    } finally {
      await closeContext(ctx);
    }
  });

  test('pencil dialog open, then Back to another dashboard: no dialog; the pencil there edits that one', async ({ page, context, browser }) => {
    const a = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    const b = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('b'), 'Bravo')] }]);
    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.goto(a.path);
      await expect(anon.locator(`[data-node-id="${a.id('a')}"]`)).toBeVisible();
      // A client-side navigation to B (logged out the navbar has no dashboard links): an ordinary
      // same-origin link, which SvelteKit routes in place.
      await anon.evaluate((href) => {
        const link = document.createElement('a');
        link.href = href;
        document.body.appendChild(link);
        link.click();
        link.remove();
      }, b.path);
      await expect(anon).toHaveURL(new RegExp(`${b.path}$`));
      await expect(anon.locator(`[data-node-id="${b.id('b')}"]`)).toBeVisible();

      await anon.getByRole('button', { name: 'Enter edit mode' }).click();
      await expect(anon.getByRole('dialog', { name: 'Sign in' })).toHaveCount(1);
      await anon.goBack();
      await expect(anon).toHaveURL(new RegExp(`${a.path}$`));
      await expect(anon.locator(`[data-node-id="${a.id('a')}"]`)).toBeVisible();
      await expect(anon.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);

      // Signing in from A's pencil edits A.
      await anon.getByRole('button', { name: 'Enter edit mode' }).click();
      const dlg = anon.getByRole('dialog', { name: 'Sign in' });
      await expect(dlg).toHaveCount(1);
      await dlg.getByLabel('Password', { exact: true }).fill(ADMIN_TEST_PASSWORD);
      await dlg.getByRole('button', { name: 'Sign in' }).click();
      await expect(dlg).toHaveCount(0);
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      expect(new URL(anon.url()).pathname).toBe(a.path);
      await anon.locator(`[data-node-id="${a.id('a')}"]`).click({ button: 'right' });
      await anon.getByRole('menuitem', { name: 'Edit' }).click();
      await expect(anon.getByRole('dialog').locator('input#name')).toHaveValue('Alpha');
    } finally {
      await closeContext(ctx);
    }
  });
});

test.describe('phones: the page is never wider than the screen', () => {
  const WIDTHS = [360, 375, 390];

  async function anonPage(browser: Browser): Promise<{ page: Page; ctx: BrowserContext }> {
    const ctx = await browser.newContext({
      baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
    });
    return { page: await ctx.newPage(), ctx };
  }

  async function fits(p: Page, what: string) {
    const w = await p.evaluate(() => ({ doc: document.documentElement.scrollWidth, view: window.innerWidth }));
    expect(w.doc, `${what}: page ${w.doc}px wide on a ${w.view}px screen`).toBeLessThanOrEqual(w.view);
  }

  /** The element is shown and lies entirely inside the screen's width. */
  async function inside(p: Page, loc: ReturnType<Page['locator']>, what: string) {
    await expect(loc, what).toBeVisible();
    await loc.scrollIntoViewIfNeeded();
    const box = await loc.boundingBox();
    const view = await p.evaluate(() => window.innerWidth);
    expect(box, what).not.toBeNull();
    expect(box!.x, `${what}: left edge`).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width, `${what}: right edge`).toBeLessThanOrEqual(view + 0.5);
  }

  // A phone shows dashboards only (Task 92): no gear, no Sign out, no sign-in; every Settings page is one
  // plain panel. (These windows have a fine pointer, so the session stays: phone-signed-out.spec.ts is the
  // touch phone, which is signed out.)
  const PANEL = 'Settings needs a bigger screen. Open HOPS on a tablet or computer to change things.';

  test('logged in: a dashboard and /settings fit at 360, 375 and 390px; no gear or Sign out, and Settings is the panel', async ({ page, context }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    for (const width of WIDTHS) {
      await page.setViewportSize({ width, height: 812 });
      await page.goto(f.path);
      await expect(page.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
      await expect(page.locator('.navbar').getByRole('button', { name: /switch dashboard/ })).toBeVisible(); // the bar has rendered
      await fits(page, `${width}px, logged in, dashboard`);
      await expect(page.locator('.navbar').getByRole('link', { name: 'Settings' })).toHaveCount(0);
      await expect(page.locator('nav').getByRole('button', { name: 'Sign out' })).toHaveCount(0);
      await expect(page.getByRole('button', { name: 'Enter edit mode' })).toHaveCount(0);

      await page.goto('/settings');
      await expect(page.getByText(PANEL)).toBeVisible();
      await expect(page.getByRole('navigation', { name: 'Settings sections' })).toHaveCount(0);
      await fits(page, `${width}px, logged in, /settings`);
      await inside(page, page.getByRole('button', { name: 'Back to your dashboard' }), `${width}px /settings: Back to your dashboard`);
    }
  });

  test('logged out: a dashboard and /settings fit at 360, 375 and 390px; no gear and no sign-in dialog', async ({ page, context, browser }) => {
    const f = await importDash(page, context, [{ name: 'Main', children: (id) => [tile(id('a'), 'Alpha')] }]);
    const { page: anon, ctx } = await anonPage(browser);
    try {
      for (const width of WIDTHS) {
        await anon.setViewportSize({ width, height: 812 });
        await anon.goto(f.path);
        await expect(anon.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
        await fits(anon, `${width}px, logged out, dashboard`);
        await expect(anon.locator('.navbar').getByRole('link', { name: 'Settings' })).toHaveCount(0);
        await anon.goto('/settings');
        await expect(anon.getByText(PANEL)).toBeVisible();
        await expect(anon.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);
        await fits(anon, `${width}px, logged out, /settings`);
        await anon.getByRole('button', { name: 'Back to your dashboard' }).click();
        await expect(anon.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
      }
    } finally {
      await closeContext(ctx);
    }
  });
});

// ---- plain words for the background on/off control at every level

test.describe('background on/off wording', () => {
  test('the folder dialog says "No background of its own" / "Its own background"; the tab and dashboard dialogs use their own words', async ({ page, context }) => {
    const f = await importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        tile(id('anchor'), 'Anchor', 44, 0),
        folder(id('fold'), 'Folder', placement(0, 4, 16, 12), [kid(id('in'), 'Inner')])
      ]
    }], { background: { kind: 'colour', color: '#1e293b' } }); // the dashboard has a background (its switch is on)
    const sel = `[data-node-id="${f.id('fold')}"]`;
    await page.goto(f.path);
    await expect(page.locator(sel)).toBeVisible();
    await enterEdit(page);

    // Folder: backgrounds only — no background of its own (what's behind shows), or its own background.
    // On the name, right of the folder's tick box (which sits in its top-left corner, where a
    // double-click would tick and untick it instead).
    await page.locator(sel).dblclick({ position: { x: 60, y: 20 } });
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg).toBeVisible();
    // A double-click on the folder's name area edits it: it stays open (fix round 1 of batch F).
    await page.waitForTimeout(400);
    await expect(page.locator(sel)).toHaveClass(/\bopen\b/);
    await dlg.getByRole('button', { name: /^Background/ }).click();
    const picker = page.getByRole('dialog', { name: 'Folder background' });
    await expect(picker.getByRole('radiogroup', { name: 'Folder background' })).toBeVisible();
    await expect(picker.getByRole('radio', { name: "No background of its own — show what's behind" })).toBeChecked();
    await expect(picker.getByRole('radio', { name: 'Its own background' })).toBeVisible();
    await expect(picker.getByRole('radio', { name: /^Same as/ })).toHaveCount(0);
    await page.keyboard.press('Escape');
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);

    // Tab.
    await page.getByRole('tab', { name: 'Switch to Main tab' }).dblclick();
    const tabDlg = page.getByRole('dialog', { name: 'Edit tab' });
    await tabDlg.getByRole('button', { name: 'Background…' }).click();
    const tabPicker = page.getByRole('dialog', { name: 'Tab background' });
    await expect(tabPicker.getByRole('radio', { name: 'Same as the dashboard' })).toBeVisible();
    await expect(tabPicker.getByRole('radio', { name: 'Its own background' })).toBeVisible();
    await page.keyboard.press('Escape');
    await page.keyboard.press('Escape');
    await expect(tabDlg).toHaveCount(0);

    // Dashboard.
    await page.getByRole('button', { name: 'Edit dashboard' }).click();
    const dashDlg = page.getByRole('dialog', { name: 'Edit dashboard' });
    await dashDlg.getByRole('tab', { name: 'Background' }).click();
    // The switch is a visually hidden checkbox behind a drawn track; its label text is what shows.
    await expect(dashDlg.getByRole('checkbox', { name: 'Show background' })).toBeChecked();
    await expect(dashDlg.getByText('Show background')).toBeVisible();
    await page.keyboard.press('Escape');
  });
});

// ---- edit mode looks like the real thing (WYSIWYG)

/** Seed a copy of `dash` (the wire form, as the server reads it) under a fresh path and name, every tab and item id
 *  prefixed; returns its stored entry. */
async function importCopy(page: Page, context: BrowserContext, dash: WireDashboard, label: string) {
  const p = `m4bw72${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const renamed = (items: WireItem[]): WireItem[] => items.map((n) => ({
    ...n, id: id(n.id), ...(n.folder ? { folder: { ...n.folder, items: renamed(n.folder.items ?? []) } } : {})
  }));
  const tabs: WireTab[] = dash.tabs.map((t) => ({ ...t, id: id(t.id), items: renamed(t.items) }));
  const d = await seedDashboard(page, context, `${label} ${p}`, `/${p}`, tabs, {
    header: dash.header, settings: dash.settings, background: dash.background, newItemSize: dash.newItemSize
  });
  made.push(d.id);
  return { id: d.id, path: d.path, tabs: dash.tabs.map((t) => ({ name: t.name })) };
}

/** The Showcase export as the server reads it (the read cases Go makes from configdoc's fixture), copied. */
async function showcaseCopy(page: Page, context: BrowserContext) {
  const wire = (readCases as unknown as { fixture: string; wire: WireDashboard[] }[]).find((c) => c.fixture === 'v3_showcase_export.json')!.wire[0];
  return importCopy(page, context, structuredClone(wire), 'Showcase');
}

/** The Sample dashboard every fresh install starts with (the test server's), as the server reads it, copied. */
async function sampleCopy(page: Page, context: BrowserContext) {
  const listed = ((await (await page.request.get('/api/config')).json()).dashboards as { id: string; path: string }[]).find((d) => d.path === '/sample-3-2');
  expect(listed, 'the test server has the default Sample dashboard').toBeTruthy();
  return importCopy(page, context, await readDashboard(page, listed!.id), 'Sample');
}

type Boxes = Record<string, { x: number; y: number; w: number; h: number }>;

/** Page-coordinate boxes of every item on the canvas and every tab (overlays closed). */
async function layoutBoxes(page: Page): Promise<Boxes> {
  return page.evaluate(() => {
    const out: Record<string, { x: number; y: number; w: number; h: number }> = {};
    const add = (key: string, el: Element) => {
      const r = el.getBoundingClientRect();
      let k = key;
      for (let i = 2; k in out; i++) k = `${key}#${i}`;
      out[k] = { x: r.x + scrollX, y: r.y + scrollY, w: r.width, h: r.height };
    };
    document.querySelectorAll('.tab-canvas [data-node-id]').forEach((el) => add(`node ${el.getAttribute('data-node-id')}`, el));
    document.querySelectorAll('[data-dashboard-tabs] [role="tab"]').forEach((el) => add(`tab ${el.getAttribute('aria-label')}`, el));
    const panel = document.querySelector('.canvas-panel');
    if (panel) add('panel', panel);
    return out;
  });
}

/** The boxes once they have stopped moving (tabs animate their border on a switch: 0.2s transition). */
async function settledBoxes(page: Page): Promise<Boxes> {
  let prev = await layoutBoxes(page);
  for (let i = 0; i < 40; i++) {
    await page.waitForTimeout(100);
    const next = await layoutBoxes(page);
    if (JSON.stringify(prev) === JSON.stringify(next)) return next;
    prev = next;
  }
  throw new Error('the layout never settled');
}

/** Every key of `want` is in `got` at the same box, within 1px. Returns the differences. */
function boxDiffs(want: Boxes, got: Boxes): string[] {
  const diffs: string[] = [];
  for (const [k, a] of Object.entries(want)) {
    const b = got[k];
    if (!b) { diffs.push(`${k}: missing in edit mode`); continue; }
    // The panel's height may grow (it fills the screen / its content); its top-left and width may not.
    const keys = k === 'panel' ? (['x', 'y', 'w'] as const) : (['x', 'y', 'w', 'h'] as const);
    for (const c of keys) if (Math.abs(a[c] - b[c]) > 1) diffs.push(`${k}: ${c} ${a[c].toFixed(1)} -> ${b[c].toFixed(1)}`);
  }
  for (const k of Object.keys(got)) if (!(k in want)) diffs.push(`${k}: only in edit mode`);
  return diffs;
}

async function noSideScroll(page: Page, what: string) {
  const w = await page.evaluate(() => ({ doc: document.documentElement.scrollWidth, view: window.innerWidth }));
  expect(w.doc, `${what}: page ${w.doc}px wide on a ${w.view}px screen`).toBeLessThanOrEqual(w.view);
}

/**
 * Enter edit mode at this viewport. Phones (<= 480px) hide the navbar pencil, so there the pencil
 * is pressed at desktop width and the window is narrowed back (edit mode stays on).
 */
async function enterEditAt(page: Page, width: number, height: number) {
  await enterEdit(page);
  await page.setViewportSize({ width, height });
}

/** A tile, a titled folder and an untitled folder (with a tile in its top-right corner) on Main; a second tab. */
async function folderDash(page: Page, context: BrowserContext) {
  return importDash(page, context, [
    {
      name: 'Main',
      children: (id) => [
        tile(id('a'), 'Alpha', 0, 0),
        folder(id('grp'), 'Group', placement(8, 0, 16, 12), [kid(id('in'), 'Inner')]),
        folder(id('plain'), 'Plain', placement(28, 4, 16, 12), [kid(id('pin'), 'Pinned')], { showTitle: false })
      ]
    },
    { name: 'Two', children: (id) => [tile(id('t2a'), 'Tango')] }
  ]);
}

test.describe('edit mode keeps the view layout', () => {
  for (const which of ['Showcase', 'Sample'] as const) {
    for (const width of [1280, 720]) { // 720: the narrowest window that edits (Task 109)
      test(`edit mode keeps every item where it is: ${which} at ${width}x800`, async ({ page, context }) => {
        await page.setViewportSize({ width, height: 800 });
        const d = which === 'Showcase' ? await showcaseCopy(page, context) : await sampleCopy(page, context);
        await page.goto(d.path);
        const tabNames = d.tabs.map((t) => t.name);
        expect(tabNames.length).toBeGreaterThan(0);
        const tabOf = (n: string) => page.getByRole('tab', { name: `Switch to ${n} tab`, exact: true });
        const view: Record<string, Boxes> = {};
        for (const n of tabNames) {
          await tabOf(n).click();
          await expect(tabOf(n)).toHaveAttribute('aria-selected', 'true');
          await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
          await page.evaluate(() => window.scrollTo(0, 0));
          view[n] = await settledBoxes(page);
          await noSideScroll(page, `${which} ${width}px view, ${n}`);
        }
        await enterEditAt(page, width, 800);
        await expect(page.locator('.canvas-panel.editing')).toBeVisible();
        for (const n of tabNames) {
          // In edit mode a narrow tab rail (720) shows only part of the Sample's five tabs, and a tab's
          // middle can sit under the rail's arrow buttons: the click goes to the tab itself (this test
          // is about the layout, not the rail).
          await tabOf(n).dispatchEvent('click');
          await expect(tabOf(n)).toHaveAttribute('aria-selected', 'true');
          await page.evaluate(() => window.scrollTo(0, 0));
          await expect
            .poll(async () => boxDiffs(view[n], await layoutBoxes(page)), { message: `${which} ${width}px, tab ${n}: same boxes in edit mode` })
            .toEqual([]);
          await noSideScroll(page, `${which} ${width}px edit, ${n}`);
        }
        // The toolbar floats over the page: it is fixed to the bottom and inside the screen.
        const bar = page.getByRole('toolbar', { name: 'Editing' });
        expect(await bar.evaluate((el) => getComputedStyle(el).position)).toBe('fixed');
        const bb = (await bar.boundingBox())!;
        expect(bb.x).toBeGreaterThanOrEqual(0);
        expect(bb.x + bb.width).toBeLessThanOrEqual(width + 0.5);
        expect(bb.y + bb.height).toBeLessThanOrEqual(800 + 0.5);
      });
    }
  }



  test('the toolbar holds every editing control; the old Dashboard row, Add Tab button and failed-background row are gone', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const f = await folderDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    for (const n of ['Save', 'Discard', 'Undo', 'Redo', 'Add tile', 'Add folder', 'Add tab', 'Edit dashboard'])
      await expect(bar.getByRole('button', { name: n, exact: true }), n).toBeVisible();
    await expect(page.locator('[data-dashboard-tabs]').getByRole('button', { name: /add/i })).toHaveCount(0);
    await expect(page.locator('.header-actions, .bg-failed-row, .add-tab-btn, .editor-shell')).toHaveCount(0);
    // Add tab from the toolbar.
    await bar.getByRole('button', { name: 'Add tab', exact: true }).click();
    await expect(page.getByRole('dialog', { name: 'New tab' })).toBeVisible();
  });

  test('its buttons are reachable by keyboard, in order, and Enter works', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const f = await folderDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await page.getByRole('tab', { name: 'Switch to Two tab' }).focus();
    const reached: string[] = [];
    for (let i = 0; i < 60 && !reached.includes('Edit dashboard'); i++) {
      await page.keyboard.press('Tab');
      const name = await page.evaluate(() => {
        const a = document.activeElement as HTMLElement | null;
        return a?.closest('[role="toolbar"]') ? a.getAttribute('aria-label') || a.textContent?.trim() || '' : null;
      });
      if (name !== null) reached.push(name);
    }
    expect(reached).toEqual(expect.arrayContaining(['Add tile', 'Add folder', 'Add tab', 'Edit dashboard']));
    await expect(bar.getByRole('button', { name: 'Edit dashboard' })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('dialog', { name: 'Edit dashboard' })).toBeVisible();
  });

  for (const width of [1280, 720]) { // 720: the narrowest window that edits (Task 109)
    test(`the toolbar never covers an open dialog (${width}px)`, async ({ page, context }) => {
      await page.setViewportSize({ width, height: 800 });
      const f = await folderDash(page, context);
      await page.goto(f.path);
      await enterEditAt(page, width, 800);
      const bar = page.getByRole('toolbar', { name: 'Editing' });
      const opens: [string, string][] = [['Edit dashboard', 'Edit dashboard'], ['Add tile', 'New tile'], ['Add tab', 'New tab']];
      for (const [button, dialog] of opens) {
        await bar.getByRole('button', { name: button, exact: true }).click();
        const dlg = page.getByRole('dialog', { name: dialog });
        await expect(dlg).toBeVisible();
        // Wherever the toolbar is, what is on top there is the dialog (or its backdrop), never the toolbar.
        const covered = await bar.evaluate((el) => {
          const r = el.getBoundingClientRect();
          const pts = [[r.left + 4, r.top + 4], [r.left + r.width / 2, r.top + r.height / 2], [r.right - 4, r.bottom - 4]];
          return pts.some(([x, y]) => {
            const top = document.elementFromPoint(x, y);
            return !!top && el.contains(top);
          });
        });
        expect(covered, `${button}: the toolbar is drawn over the ${dialog} dialog`).toBe(false);
        await page.keyboard.press('Escape');
        await expect(dlg).toHaveCount(0);
      }
    });
  }

  test('folder Minimise shows in edit mode (no Maximise); Minimise changes the saved default (undoable); none hit a handle', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const f = await folderDash(page, context);
    await page.goto(f.path);
    const grp = page.locator(`[data-node-id="${f.id('grp')}"]`);
    const plain = page.locator(`[data-node-id="${f.id('plain')}"]`);
    await expect(grp.getByRole('button', { name: 'Minimise Group' })).toBeVisible();
    await enterEdit(page);
    await expect(grp.getByRole('button', { name: 'Minimise Group' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Maximise folder' })).toHaveCount(0);
    await plain.hover({ position: { x: 4, y: 60 } });
    await expect(plain.getByRole('button', { name: 'Minimise Untitled' })).toBeVisible();
    // Neither folder's controls overlap its edit handle (focus shows the handle without a hover).
    for (const [loc, name] of [[grp, 'Edit Group'], [plain, 'Edit Plain']] as const) {
      const handle = page.getByRole('button', { name, exact: true });
      await handle.focus();
      await expect(handle).toHaveCSS('opacity', '1');
      const hb = (await handle.boundingBox())!;
      const cb = (await loc.getByRole('button', { name: /^Minimise / }).boundingBox())!;
      expect(overlaps(hb, cb), `${name} vs its Minimise`).toBe(false);
    }
    // Minimise in edit mode sets the draft's saved default: undoable, and the folder is not also selected.
    await page.mouse.move(2, 2);
    await grp.getByRole('button', { name: 'Minimise Group' }).click();
    await expect(page.locator(`[data-node-id="${f.id('grp')}"].folder-slot.collapsed`)).toBeVisible();
    await expect(page.locator(`[data-node-id="${f.id('grp')}"].selected`)).toHaveCount(0);
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await bar.getByRole('button', { name: 'Undo', exact: true }).click();
    await expect(grp.getByRole('button', { name: 'Minimise Group' })).toBeVisible();
  });
});

test.describe('toolbar, failed backgrounds and drops', () => {
  // A background that fails to load: a built-in picture whose file this test blocks in the browser (blockBroken), since
  // a save refuses a picture HOPS doesn't have.
  const broken = (_p: string): Background => ({ kind: 'picture', picture: 'preset:dark-gradient.jpg' });
  const blockBroken = (page: Page) => page.route(/\/presets\/dark-gradient\.jpg/, (r) => r.abort());

  /** A long Main tab (a tile at row 0 and a last row far below) and a second tab; a broken dashboard background. */
  async function longDash(page: Page, context: BrowserContext) {
    await blockBroken(page);
    return importDash(page, context, [
      {
        name: 'Main',
        children: (id) => [
          tile(id('a'), 'Alpha', 0, 0),
          ...Array.from({ length: 12 }, (_, i) => tile(id(`last${i}`), `Last${i}`, 4 * i, 56))
        ]
      },
      { name: 'Two', children: (id) => [tile(id('t2a'), 'Tango')] }
    ], { background: broken(`m4bw-room${Date.now().toString(36)}`) });
  }

  test('1024px, the toolbar wrapped with a failed-background warning: the last row scrolls fully clear of it; "Unsaved changes" moves no button', async ({ page, context }) => {
    await page.setViewportSize({ width: 1024, height: 800 });
    const f = await longDash(page, context);
    await page.goto(f.path);
    // Large text (the navbar's text size, per browser): the toolbar no longer fits one row at 1024px.
    await page.getByRole('button', { name: 'Increase text size' }).click();
    await expect.poll(() => page.evaluate(() => document.documentElement.style.fontSize)).toBe('18px');
    await enterEdit(page);
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await expect(bar.locator('[data-bg-failed="dashboard"]')).toBeVisible();
    const addTile = bar.getByRole('button', { name: 'Add tile', exact: true });
    const before = (await addTile.boundingBox())!;
    // Make the draft dirty (Alt+Right moves the Main tab): "Unsaved changes" appears.
    await page.getByRole('tab', { name: 'Switch to Main tab' }).focus();
    await page.keyboard.press('Alt+ArrowRight');
    await expect(bar.getByText('Unsaved changes')).toBeVisible();
    const after = (await addTile.boundingBox())!;
    expect(Math.abs(after.x - before.x), 'Add tile x moved when "Unsaved changes" appeared').toBeLessThanOrEqual(1);
    expect(Math.abs(after.y - before.y), 'Add tile y moved when "Unsaved changes" appeared').toBeLessThanOrEqual(1);
    await page.getByRole('tab', { name: 'Switch to Main tab' }).click();
    const tb = (await bar.boundingBox())!;
    expect(tb.height, 'the scenario: a tall (wrapped, with a warning) toolbar').toBeGreaterThan(100);
    await expect
      .poll(async () => {
        await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
        return page.evaluate((ids) => {
          const bar = document.querySelector('[role="toolbar"][aria-label="Editing"]')!.getBoundingClientRect();
          const bottoms = ids.map((id) => document.querySelector(`[data-node-id="${CSS.escape(id)}"]`)!.getBoundingClientRect().bottom);
          const last = Math.max(...bottoms);
          return last <= bar.top ? 'clear' : `last row ends at ${last.toFixed(0)}, toolbar starts at ${bar.top.toFixed(0)}`;
        }, Array.from({ length: 12 }, (_, i) => f.id(`last${i}`)));
      }, { message: 'scrolled to the bottom, the last row is clear of the toolbar' })
      .toBe('clear');
  });

  test('during a drag the toolbar lets the drop through: a tile dropped on a cell under it lands there', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const f = await longDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await expect(bar.locator('[data-bg-failed="dashboard"]')).toBeVisible();
    await page.evaluate(() => window.scrollTo(0, 0));
    const alpha = page.locator(`[data-node-id="${f.id('a')}"]`);
    const a0 = (await alpha.boundingBox())!;
    const tb = (await bar.boundingBox())!;
    // A point inside the toolbar's left end (the drag breadcrumb shows at the bottom centre), above
    // the auto-scroll edge zone (48px), over the grid.
    const x = tb.x + 16;
    // A point on the toolbar and above the 50px auto-scroll zone (the toolbar itself is ~46px tall).
    const y = Math.min(tb.y + 8, 800 - 51);
    expect(y, 'the point is on the toolbar').toBeGreaterThanOrEqual(tb.y);
    expect(y, 'the point is above the auto-scroll zone').toBeLessThan(800 - 50);
    await page.mouse.move(a0.x + a0.width / 2, a0.y + a0.height / 2);
    await page.mouse.down();
    for (let i = 1; i <= 25; i++) {
      await page.mouse.move(a0.x + a0.width / 2 + ((x - a0.x - a0.width / 2) * i) / 25, a0.y + a0.height / 2 + ((y - a0.y - a0.height / 2) * i) / 25);
      await page.waitForTimeout(16);
    }
    await page.waitForTimeout(100);
    // Nothing but the toolbar was over that point: what is there now (pointer-events none) is the canvas.
    expect(await page.evaluate(([px, py]) => !!document.elementFromPoint(px, py)?.closest('.tab-canvas'), [x, y])).toBe(true);
    await page.mouse.up();
    await expect
      .poll(async () => {
        const b = (await alpha.boundingBox())!;
        return b.y - a0.y;
      }, { message: 'Alpha moved down to the cell under the toolbar' })
      .toBeGreaterThan(400);
  });

  // The same through-the-toolbar drop onto an open folder's page (its drop area): it goes in
  // at the pointer's place in the folder's order — before the item under the pointer — as saved.
  test('during a drag the toolbar lets the drop through onto an open folder\'s page: at the item under it', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const f = await importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        tile(id('a'), 'Alpha', 0, 0),
        folder(id('f'), 'Big', placement(0, 4, 48, 40), Array.from({ length: 120 }, (_, i) => kid(id(`k${i}`), `K${i}`)))
      ]
    }]);
    await page.goto(f.path);
    await enterEdit(page);
    await page.evaluate(() => window.scrollTo(0, 0));
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    const alpha = page.locator(`[data-node-id="${f.id('a')}"]`);
    const a0 = (await alpha.boundingBox())!;
    const tb = (await bar.boundingBox())!;
    const x = tb.x + 16;
    // A point on the toolbar and above the 50px auto-scroll zone (the toolbar itself is ~46px tall).
    const y = Math.min(tb.y + 8, 800 - 51);
    expect(y, 'the point is on the toolbar').toBeGreaterThanOrEqual(tb.y);
    expect(y, 'the point is above the auto-scroll zone').toBeLessThan(800 - 50);
    await page.mouse.move(a0.x + a0.width / 2, a0.y + a0.height / 2);
    await page.mouse.down();
    for (let i = 1; i <= 25; i++) {
      await page.mouse.move(a0.x + a0.width / 2 + ((x - a0.x - a0.width / 2) * i) / 25, a0.y + a0.height / 2 + ((y - a0.y - a0.height / 2) * i) / 25);
      await page.waitForTimeout(16);
    }
    await page.waitForTimeout(100);
    // The toolbar lets the pointer through (pointer-events none): under it is an item on the folder's page.
    const hitItem = await page.evaluate(([px, py]) => {
      const el = document.elementFromPoint(px, py)?.closest('[data-folder-page] [data-node-id]');
      if (!el) return null;
      const r = el.getBoundingClientRect();
      return { id: el.getAttribute('data-node-id') ?? '', right: px >= r.left + r.width / 2 };
    }, [x, y]);
    expect(hitItem, 'an item of the open folder is under the toolbar').not.toBeNull();
    const under = hitItem!.id;
    await expect(page.locator('.drag-layer .marker')).toBeVisible();
    await page.mouse.up();
    const save = bar.getByRole('button', { name: /Save/ });
    const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
    await save.click();
    expect((await saved).status()).toBe(200);
    const big = (await readDashboard(page, f.dash)).tabs[0].items.find((n) => n.id === f.id('f'))!;
    const order: string[] = (big.folder?.items ?? []).map((n) => n.id);
    const want = Array.from({ length: 120 }, (_, i) => f.id(`k${i}`));
    // Its left half: before it; its right half: after it.
    want.splice(want.indexOf(under) + (hitItem!.right ? 1 : 0), 0, f.id('a'));
    expect(order).toEqual(want);
  });

  test('a titled folder\'s edit handle never covers its failed-background warning or its controls', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await blockBroken(page);
    const f = await importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        folder(id('grp'), 'Group', placement(0, 0, 16, 12), [kid(id('in'), 'Inner')], { background: broken(`m4bw-fold${Date.now().toString(36)}`) })
      ]
    }]);
    await page.goto(f.path);
    await enterEdit(page);
    const grp = page.locator(`[data-node-id="${f.id('grp')}"]`);
    const badge = grp.locator('[data-bg-failed="folder"]');
    await expect(badge).toBeVisible();
    const handle = page.getByRole('button', { name: 'Edit Group', exact: true });
    await grp.hover({ position: { x: 10, y: 10 } });
    await expect(handle).toHaveCSS('opacity', '1');
    const hb = (await handle.boundingBox())!;
    expect(overlaps(hb, (await badge.boundingBox())!), 'the handle covers the warning').toBe(false);
    expect(overlaps(hb, (await grp.getByRole('button', { name: 'Minimise Group' }).boundingBox())!), 'the handle covers Minimise').toBe(false);
  });
});

test.describe('on a touch device (hover: none)', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 1280, height: 900 } });

  test('every handle, folder control and tab handle is shown and none overlap', async ({ page, context }) => {
    const f = await folderDash(page, context);
    await page.goto(f.path);
    await page.getByRole('button', { name: 'Enter edit mode' }).tap();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    const named = ['Edit Alpha', 'Edit Group', 'Edit Inner', 'Edit Plain', 'Edit Pinned', 'Edit Main tab', 'Edit Two tab'];
    const boxes: [string, Box][] = [];
    for (const n of named) {
      const h = page.getByRole('button', { name: n, exact: true });
      await expect(h).toHaveCSS('opacity', '1');
      boxes.push([n, (await h.boundingBox())!]);
    }
    // One control per open folder (Minimise), in its bar; no Maximise.
    // Each names its folder (I2): Group, and Plain (untitled — its title is hidden).
    const ctl = page.locator('.tab-canvas').getByRole('button', { name: /^Minimise (Group|Untitled)$/ });
    await expect(ctl).toHaveCount(2);
    await expect(page.locator('.tab-canvas').getByRole('button', { name: /^Maximise/ })).toHaveCount(0);
    for (let i = 0; i < 2; i++) boxes.push([`folder control ${i}`, (await ctl.nth(i).boundingBox())!]);
    for (let i = 0; i < boxes.length; i++)
      for (let j = i + 1; j < boxes.length; j++)
        expect(overlaps(boxes[i][1], boxes[j][1]), `${boxes[i][0]} vs ${boxes[j][0]}`).toBe(false);
  });
});

test.describe('nested untitled folders on a touch device', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 1280, height: 900 } });

  // An untitled folder inside an untitled folder is an item on its page (its minimised tile, its
  // handle in its own corner); opening it opens it in place (3.2; it replaced drilling in) — its block
  // inside the parent with its own minimise and handle. Neither level's handles or controls overlap.
  test('an untitled folder inside an untitled folder: no handle or control overlaps another, before and after opening it in place', async ({ page, context }) => {
    const f = await importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        folder(id('outer'), 'Outer', placement(4, 4, 32, 20), [
          folder(id('inner'), 'InnerF', null, [kid(id('deep'), 'Deep')], { showTitle: false })
        ], { showTitle: false })
      ]
    }]);
    await page.goto(f.path);
    await page.getByRole('button', { name: 'Enter edit mode' }).tap();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    const outer = page.locator(`[data-node-id="${f.id('outer')}"]`);
    const noOverlaps = async (names: string[], extra: [string, Box][]) => {
      const boxes: [string, Box][] = [...extra];
      for (const n of names) {
        const h = page.getByRole('button', { name: n, exact: true });
        await expect(h).toHaveCSS('opacity', '1');
        boxes.push([n, (await h.boundingBox())!]);
      }
      for (let i = 0; i < boxes.length; i++)
        for (let j = i + 1; j < boxes.length; j++)
          expect(overlaps(boxes[i][1], boxes[j][1]), `${boxes[i][0]} vs ${boxes[j][0]}`).toBe(false);
    };
    const minimise = async (): Promise<[string, Box]> =>
      ['Outer Minimise', (await outer.locator('.folder-header').getByRole('button', { name: 'Minimise Untitled' }).boundingBox())!];
    // The inner folder is an item: its minimised tile, its handle in its own corner; Outer's in its bar.
    await expect(page.locator(`[data-node-id="${f.id('inner')}"]`)).toHaveClass(/collapsed/);
    await noOverlaps(['Edit Outer', 'Edit InnerF'], [await minimise()]);
    // Open it in place through the item menu a REAL touch long-press opens (its Open): its block in Outer's.
    await longPress(page, page.locator(`[data-node-id="${f.id('inner')}"] .folder-collapsed-tile`));
    const menu = page.getByRole('menu');
    await expect(menu).toBeVisible();
    await menu.getByRole('menuitem', { name: 'Open', exact: true }).tap();
    const inset = outer.locator(`[data-open-in-place="${f.id('inner')}"]`);
    await expect(inset).toBeVisible();
    await flourishesDone(page);
    const innerMin = inset.locator(':scope > .inplace-header').getByRole('button', { name: 'Minimise Untitled' });
    await noOverlaps(['Edit Outer', 'Edit InnerF', 'Edit Deep'], [await minimise(), ['Inner Minimise', (await innerMin.boundingBox())!]]);
  });
});

// ---- a tile's Size sets the space it takes. These dashboards are imported as OLD-form (12-column)
// exports, which the import doubles (finer grid): a Medium is 2 x 2 cells, Large 4 x 4, Small 1 x 1.

test.describe('tile size sets the space it takes', () => {
  const box = async (page: Page, id: string) => {
    await flourishesDone(page); // boxes at rest
    return (await page.locator(`.tab-canvas [data-node-id="${id}"]`).boundingBox())!;
  };
  const near = (a: number, b: number, what: string) => expect(Math.abs(a - b), `${what}: ${a} vs ${b}`).toBeLessThanOrEqual(1.5);

  async function sizeDash(page: Page, context: BrowserContext) {
    return importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0), tile(id('d'), 'Delta', 0, 4),
        tile(id('e'), 'Edge', 44, 0), tile(id('f'), 'Foxtrot', 40, 4)
      ]
    }]);
  }

  // 3.2: the dialog's Size is a five-step slider (Small, Small+, Medium, Medium+, Large), not a select.
  const SIZE_STEP: Record<string, number> = { small: 0, smallplus: 1, medium: 2, mediumplus: 3, large: 4 };
  const SIZE_NAME: Record<string, string> = { small: 'Small', smallplus: 'Small+', medium: 'Medium', mediumplus: 'Medium+', large: 'Large' };
  async function pickSize(page: Page, item: ReturnType<Page['locator']>, size: string) {
    await item.dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    await expect(dlg).toBeVisible();
    const slider = dlg.getByRole('slider', { name: 'Size' });
    await slider.fill(String(SIZE_STEP[size]));
    await expect(slider).toHaveAttribute('aria-valuetext', SIZE_NAME[size]);
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dlg).toHaveCount(0);
  }

  async function allApart(page: Page, ids: string[]) {
    const bs = await Promise.all(ids.map((i) => box(page, i)));
    for (let i = 0; i < bs.length; i++)
      for (let j = i + 1; j < bs.length; j++)
        expect(overlaps(bs[i], bs[j]), `${ids[i]} vs ${ids[j]}`).toBe(false);
  }

  test('Large makes a 4 x 4 box (two Medium pitches plus the gap) and pushes its neighbours; Undo restores it', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const f = await sizeDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const [a0, b0, d0] = [await box(page, f.id('a')), await box(page, f.id('b')), await box(page, f.id('d'))];
    const pitchX = b0.x - a0.x;
    const pitchY = d0.y - a0.y;
    const tileBox = async () => (await page.locator(`[data-node-id="${f.id('a')}"] button.entry`).boundingBox())!;
    const t0 = await tileBox();

    await pickSize(page, page.locator(`[data-node-id="${f.id('a')}"]`), 'large');
    const a1 = await box(page, f.id('a'));
    near(a1.x, a0.x, 'x');
    near(a1.y, a0.y, 'y');
    near(a1.width, 2 * pitchX, 'cell width = 2 cells');
    near(a1.height, 2 * pitchY, 'cell height = 2 rows');
    // The drawn tile: two cell widths plus the gap between them (likewise in height).
    const t1 = await tileBox();
    near(t1.width, pitchX + t0.width, 'tile width = 2 cells + the gap');
    near(t1.height, pitchY + t0.height, 'tile height = 2 rows + the gap');
    const b1 = await box(page, f.id('b'));
    const d1 = await box(page, f.id('d'));
    expect(b1.x !== b0.x || b1.y !== b0.y, 'Bravo was pushed aside').toBe(true);
    expect(d1.x !== d0.x || d1.y !== d0.y, 'Delta was pushed aside').toBe(true);
    await allApart(page, ['a', 'b', 'd', 'e', 'f'].map(f.id));
    // Opening it again shows Large.
    await page.locator(`[data-node-id="${f.id('a')}"]`).dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    await expect(dlg.getByRole('slider', { name: 'Size' })).toHaveAttribute('aria-valuetext', 'Large');
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();

    // One undo step restores the tile and its neighbours.
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await bar.getByRole('button', { name: 'Undo' }).click();
    for (const [id, was] of [['a', a0], ['b', b0], ['d', d0]] as const) {
      const now = await box(page, f.id(id));
      near(now.x, was.x, `${id} x after undo`);
      near(now.y, was.y, `${id} y after undo`);
      near(now.width, was.width, `${id} width after undo`);
    }
    await expect(bar.getByRole('button', { name: 'Undo' })).toBeDisabled();
  });

  test('at the right edge Large shifts the tile left; nothing overlaps', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const f = await sizeDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const [e0, f0] = [await box(page, f.id('e')), await box(page, f.id('f'))];
    await pickSize(page, page.locator(`[data-node-id="${f.id('e')}"]`), 'large');
    const e1 = await box(page, f.id('e'));
    near(e1.x, f0.x, 'shifted one cell left');
    near(e1.x + e1.width, e0.x + e0.width, 'still ends at the right edge');
    await allApart(page, ['a', 'b', 'd', 'e', 'f'].map(f.id));
  });

  // Small is one 1 x 1 cell (a quarter of a Medium's 2 x 2), always compact, with a smaller icon.
  for (const width of [1280, 1920]) test(`Small takes one cell (half a Medium each way), is compact and draws a smaller icon (${width}px)`, async ({ page, context }) => {
    await page.setViewportSize({ width, height: 900 });
    const f = await sizeDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const item = page.locator(`[data-node-id="${f.id('a')}"]`);
    const icon = item.locator('.icon svg');
    const a0 = await box(page, f.id('a'));
    const i0 = (await icon.boundingBox())!;
    await pickSize(page, item, 'small');
    await expect(item.locator('button.entry')).toHaveClass(/\bsmall\b/);
    await expect(item.locator('button.entry')).toHaveClass(/\bcompact\b/);
    // The tile's size change is animated (Entry: transition: all 0.2s): measure once it has settled.
    await expect.poll(async () => (await icon.boundingBox())!.width, { message: 'icon is smaller' }).toBeLessThan(i0.width - 4);
    await page.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished)));
    const a1 = await box(page, f.id('a'));
    near(a1.width, a0.width / 2, 'one cell wide: half a Medium');
    near(a1.height, a0.height / 2, 'one cell high: half a Medium');
    near(a1.x, a0.x, 'keeps its top-left (x)');
    near(a1.y, a0.y, 'keeps its top-left (y)');
  });

  /**
   * The root grid's column track and row height, in px, read from the rendered grid. Its 48 tracks
   * come in pairs (each pair is 3.1's one track, split into two whole 1/64 px halves), and so do its
   * rows: a cell is the mean of a pair.
   */
  async function rootCell(page: Page) {
    return page.locator('.tab-canvas').evaluate((canvas) => {
      const grids = [canvas as HTMLElement, ...canvas.querySelectorAll<HTMLElement>('*')].filter((el) => getComputedStyle(el).display === 'grid');
      const g = grids.find((el) => getComputedStyle(el).gridTemplateColumns.split(' ').length === 48);
      if (!g) throw new Error('no 48-column grid: ' + grids.map((el) => el.className + ' ' + getComputedStyle(el).gridTemplateColumns).join(' | '));
      const cs = getComputedStyle(g);
      const pair = (v: string) => { const [a, b] = v.split(' ').map(parseFloat); return (a + (Number.isFinite(b) ? b : a)) / 2; };
      return { col: pair(cs.gridTemplateColumns), row: pair(cs.gridAutoRows) };
    });
  }

  // Small 2 x 2, Medium 4 x 4, Large 8 x 8 cells of the 48-column grid, so the drawn boxes'
  // areas run Small < Medium < Large (1 : 4 : 16).
  for (const width of [1280, 1920]) test(`box sizes: Small 2 x 2, Medium 4 x 4, Large 8 x 8 cells; Small < Medium < Large (${width}px)`, async ({ page, context }) => {
    await page.setViewportSize({ width, height: 900 });
    const f = await sizeDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    await pickSize(page, page.locator(`[data-node-id="${f.id('a')}"]`), 'large');
    await pickSize(page, page.locator(`[data-node-id="${f.id('f')}"]`), 'small');
    const cell = await rootCell(page);
    expect(cell.col, 'a 48-column cell is 1/48 of the canvas').toBeGreaterThan(20);
    const [sm, md, lg] = [await box(page, f.id('f')), await box(page, f.id('b')), await box(page, f.id('a'))];
    for (const [what, b, n] of [['Small', sm, 2], ['Medium', md, 4], ['Large', lg, 8]] as const) {
      near(b.width, n * cell.col, `${what} is ${n} cells wide`);
      near(b.height, n * cell.row, `${what} is ${n} cells high`);
    }
    const area = (b: { width: number; height: number }) => b.width * b.height;
    expect(area(sm), 'Small < Medium').toBeLessThan(area(md));
    expect(area(md), 'Medium < Large').toBeLessThan(area(lg));
    expect(area(md) / area(sm)).toBeCloseTo(4, 0);
    expect(area(lg) / area(md)).toBeCloseTo(4, 0);
    await allApart(page, ['a', 'b', 'd', 'e', 'f'].map(f.id));
  });

  test("a stored large tile inside a folder (the Sample's Jellyfin, in Films on the Folders tab) shows the folder's contents size; its own size stays Large", async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const s = await sampleCopy(page, context);
    await page.goto(s.path);
    await page.getByRole('tab', { name: 'Switch to Folders tab', exact: true }).click();
    const storage = page.locator('.tab-canvas [data-node-id]', { has: page.getByRole('button', { name: 'Open Jellyfin', exact: true }) }).last();
    const hypervisor = page.locator('.tab-canvas [data-node-id]', { has: page.getByRole('button', { name: 'Open Radarr', exact: true }) }).last();
    await expect(storage).toBeVisible();
    const [n, sp] = [(await storage.boundingBox())!, (await hypervisor.boundingBox())!];
    // inside a folder every item shows the folder's contents size (Medium), whatever its own.
    near(n.width, sp.width, 'Jellyfin is drawn at the contents size, like Radarr');
    near(n.height, sp.height, 'Jellyfin is drawn at the contents size, like Radarr');
    await expect(storage.locator('button.entry')).toHaveClass(/\bmedium\b/);
    // Stored: its own size, Large, and no placement inside the folder (nothing silently resized).
    const dash = await readDashboard(page, s.id);
    const found: { size?: string; placement?: unknown }[] = [];
    const walk = (items: WireItem[] | undefined, inFolder: boolean) => {
      for (const x of items ?? []) {
        if (x.kind === 'link' && x.name === 'Jellyfin' && x.size === 'large' && inFolder) found.push(x);
        if (x.kind === 'folder') walk(x.folder?.items, true);
      }
    };
    for (const t of dash.tabs) walk(t.items, false);
    expect(found).toHaveLength(1);
    expect(found[0]).toMatchObject({ size: 'large' });
    expect(found[0]).not.toHaveProperty('placement');

    // The dialog shows its own size (Large; no "Custom"). Picking Small changes the stored size only:
    // the drawn box stays the contents size. Undo restores Large.
    const nid = await storage.getAttribute('data-node-id');
    const nf = page.locator(`.tab-canvas [data-node-id="${nid}"]`);
    await enterEdit(page);
    await nf.dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    // 3.2: a five-step slider (Small … Large) in place of the old three-option select.
    const slider = dlg.getByRole('slider', { name: 'Size' });
    await expect(slider).toHaveAttribute('aria-valuetext', 'Large');
    await expect(slider).toHaveAttribute('max', '4'); // a native range: its last stop is Large
    await slider.fill('0');
    await expect(slider).toHaveAttribute('aria-valuetext', 'Small');
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    const after = (await nf.boundingBox())!;
    near(after.width, n.width, 'still the contents size');
    near(after.height, n.height, 'still the contents size');
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await bar.getByRole('button', { name: 'Undo' }).click();
    await expect(bar.getByRole('button', { name: 'Undo' })).toBeDisabled();
    await nf.dblclick();
    await expect(dlg.getByRole('slider', { name: 'Size' })).toHaveAttribute('aria-valuetext', 'Large');
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
  });
  // Sample's Services folder: Google, GitHub, YouTube). Each tile's size is
  // its own: checked after every step in the dialog, on the drawn tile and in the saved config.
  async function servicesDash(page: Page, context: BrowserContext) {
    return importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        folder(id('services'), 'Services', placement(0, 0, 48, 12), [
          kid(id('google'), 'Google', { description: 'Search Engine', icon: 'mdi:google' }),
          kid(id('github'), 'GitHub', { description: 'Code Repository', icon: 'mdi:github' }),
          kid(id('youtube'), 'YouTube', { description: 'Video Platform', icon: 'mdi:youtube' })
        ], {}, { color: '#8b5cf6', opacity: 0.95 })
      ]
    }]);
  }

  test('Services folder: Google Large, YouTube Medium, GitHub Small; each tile keeps its own size', async ({ page, context }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const f = await servicesDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    const ids = { Google: f.id('google'), GitHub: f.id('github'), YouTube: f.id('youtube') } as const;
    type Name = keyof typeof ids;
    const cell = (n: Name) => page.locator(`.tab-canvas [data-node-id="${ids[n]}"]`);
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    const sizeIn = async (n: Name) => {
      await cell(n).dblclick();
      await expect(dlg.locator('input#name')).toHaveValue(n);
      // The slider's stop (0..4) as its size's key (the five-step slider replaced the select).
      const v = ['small', 'smallplus', 'medium', 'mediumplus', 'large'][Number(await dlg.getByRole('slider', { name: 'Size' }).inputValue())];
      await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
      await expect(dlg).toHaveCount(0);
      return v;
    };
    // in the folder every tile is DRAWN at its contents size (Medium); the dialog shows its own size.
    const expectSizes = async (want: Record<Name, string>, step: string) => {
      for (const n of Object.keys(want) as Name[]) {
        await expect(cell(n).locator('button.entry'), `${step}: ${n} is drawn at the contents size`).toHaveClass(/\bmedium\b/);
        expect(await sizeIn(n), `${step}: ${n}'s dialog shows ${want[n]}`).toBe(want[n]);
      }
    };
    const sizes = async () => ({ Google: await box(page, ids.Google), GitHub: await box(page, ids.GitHub), YouTube: await box(page, ids.YouTube) });
    const sameBoxes = async (was: Awaited<ReturnType<typeof sizes>>, step: string) => {
      const now = await sizes();
      for (const n of ['Google', 'GitHub', 'YouTube'] as const) {
        near(now[n].width, was[n].width, `${step}: ${n} keeps its drawn width`);
        near(now[n].height, was[n].height, `${step}: ${n} keeps its drawn height`);
      }
    };

    await expectSizes({ Google: 'medium', GitHub: 'medium', YouTube: 'medium' }, 'start');
    const folderBox = () => page.locator(`.tab-canvas [data-node-id="${f.id('services')}"]`).boundingBox();
    const [svc0, s0] = [(await folderBox())!, await sizes()];
    near(s0.Google.width, s0.YouTube.width, 'all three are drawn Medium');
    await pickSize(page, cell('Google'), 'large');
    await expectSizes({ Google: 'large', GitHub: 'medium', YouTube: 'medium' }, 'Google Large');
    await sameBoxes(s0, 'Google Large');
    // The folder never grows to fit its contents (it pages them instead).
    const svc1 = (await folderBox())!;
    near(svc1.height, svc0.height, 'Services keeps its height');
    near(svc1.width, svc0.width, 'Services keeps its width');
    await pickSize(page, cell('YouTube'), 'medium');
    await expectSizes({ Google: 'large', GitHub: 'medium', YouTube: 'medium' }, 'YouTube Medium');
    await pickSize(page, cell('GitHub'), 'small');
    await expectSizes({ Google: 'large', GitHub: 'small', YouTube: 'medium' }, 'GitHub Small');
    await sameBoxes(s0, 'GitHub Small');
    // The menu's Edit on YouTube (GitHub was edited last) opens YouTube's own dialog.
    await cell('YouTube').click({ button: 'right' });
    await page.getByRole('menu').getByRole('menuitem', { name: 'Edit…', exact: true }).click();
    await expect(dlg.locator('input#name')).toHaveValue('YouTube');
    await expect(dlg.getByRole('slider', { name: 'Size' })).toHaveAttribute('aria-valuetext', 'Medium');
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();

    // Saved: each tile's own size, and no placements inside the folder.
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await bar.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(bar.getByText('Unsaved changes')).toHaveCount(0);
    const kids = ((await readDashboard(page, f.dash)).tabs[0].items[0].folder?.items ?? []) as { id: string; size: string; placement?: unknown }[];
    const by = (n: Name) => kids.find((k) => k.id === ids[n])!;
    expect(by('Google')).toMatchObject({ size: 'large' });
    expect(by('YouTube')).toMatchObject({ size: 'medium' });
    expect(by('GitHub')).toMatchObject({ size: 'small' });
    for (const k of kids) expect(k, 'no placement inside a folder').not.toHaveProperty('placement');
  });

  /** A tile's drawn icon and title size. */
  async function looks(page: Page, id: string) {
    return page.locator(`.tab-canvas [data-node-id="${id}"]`).evaluate((el) => {
      const icon = el.querySelector('.icon svg, .icon img')!.getBoundingClientRect();
      return { icon: Math.max(icon.width, icon.height), font: parseFloat(getComputedStyle(el.querySelector('.title')!).fontSize) };
    });
  }
  function clearlySmaller(small: { icon: number; font: number }, medium: { icon: number; font: number }, where: string) {
    expect(small.icon, `${where}: Small's icon (${small.icon}px) is at most 0.6 x Medium's (${medium.icon}px)`).toBeLessThanOrEqual(0.6 * medium.icon);
    // A name is never under 12px, so where Medium's is at that floor Small's is too.
    expect(small.font, `${where}: Small's title (${small.font}px) is at most 0.8 x Medium's (${medium.font}px) or the 12px floor`).toBeLessThanOrEqual(Math.max(12, 0.8 * medium.font));
  }

  test('Small is clearly smaller than Medium in the same container: compact cells (1280px) and full cells (1920px)', async ({ page, context }, info) => {
    for (const [width, fit] of [[1280, 'compact'], [1920, 'fill']] as const) {
      await page.setViewportSize({ width, height: 900 });
      const g = await sizeDash(page, context);
      await page.goto(g.path);
      await enterEdit(page);
      await pickSize(page, page.locator(`.tab-canvas [data-node-id="${g.id('a')}"]`), 'small');
      // The size change glides for 1.5 s (animations On): measure the tiles at rest, never part-way.
      await flourishesDone(page);
      const b = page.locator(`.tab-canvas [data-node-id="${g.id('b')}"] button.entry`);
      if (fit === 'compact') await expect(b).toHaveClass(/\bcompact\b/);
      else await expect(b).not.toHaveClass(/\bcompact\b/);
      await info.attach(`tiles-${width}`, { body: await page.screenshot(), contentType: 'image/png' });
      // Medium's icon scales with its tile (two-thirds of its inner height: about 55-60% of its
      // shorter side, TileContent) at either fit; Small is clearly smaller beside it. The lower bound
      // is 48%, not 50%: the name's 12px readable floor (and the padding's) take a bigger share of a
      // smaller tile, and since the page keeps room for the scrollbar (scrollbar-gutter: stable) a
      // compact tile at 1280px is ~100px, where the icon is 49.9% of it (measured; still the same
      // two-thirds-of-the-room rule, nothing shrank out of proportion).
      const med = await looks(page, g.id('b'));
      const tb = (await b.boundingBox())!;
      const side = Math.min(tb.width, tb.height);
      expect(med.icon, `${width}px Medium icon ${med.icon}px on a ${side}px tile`).toBeGreaterThanOrEqual(0.48 * side);
      expect(med.icon, `${width}px Medium icon ${med.icon}px on a ${side}px tile`).toBeLessThanOrEqual(0.7 * side);
      clearlySmaller(await looks(page, g.id('a')), med, `${fit} (${width}px)`);
    }
  });
});

// One arrangement at every size and fit (TileContent): the name at the top, the icon a fixed share
// under it, the description in the room left below; the content scales with the tile (container units).
test.describe('tile content layout', () => {
  type R = { top: number; bottom: number; left: number; right: number; width: number; height: number };
  type Look = { tile: R; title: R; icon: R; sub: R | null; font: number; subFont: number | null; subLines: number | null; fit: string };

  /** Services-shaped tiles in the finer grid's own units: Large 4 x 4, Medium 2 x 2, Small 1 x 1. */
  async function layoutDash(page: Page, context: BrowserContext) {
    return importDash(page, context, [{
      name: 'Main',
      children: (id) => [
        tile(id('lg'), 'Google', 0, 0, { description: 'Search Engine', icon: 'mdi:google', size: 'large' }),
        tile(id('md'), 'YouTube', 8, 0, { description: 'Video Platform', icon: 'mdi:youtube' }),
        tile(id('sm'), 'GitHub', 12, 0, { description: 'Code Repository', icon: 'mdi:github', size: 'small' })
      ]
    }]);
  }

  /** The drawn boxes of a tile and its name, icon graphic and description (null when not shown). */
  async function look(page: Page, id: string): Promise<Look> {
    return page.locator(`.tab-canvas [data-node-id="${id}"]`).evaluate((cell) => {
      const r = (el: Element) => {
        const b = el.getBoundingClientRect();
        return { top: b.top, bottom: b.bottom, left: b.left, right: b.right, width: b.width, height: b.height };
      };
      const btn = cell.querySelector('button.entry')!;
      const sub = btn.querySelector('.subtitle');
      const shown = sub && getComputedStyle(sub).display !== 'none' && sub.getBoundingClientRect().height > 0;
      return {
        tile: r(btn), title: r(btn.querySelector('.title')!), icon: r(btn.querySelector('.icon svg, .icon img')!),
        sub: shown ? r(sub) : null, font: parseFloat(getComputedStyle(btn.querySelector('.title')!).fontSize),
        subFont: shown ? parseFloat(getComputedStyle(sub).fontSize) : null,
        subLines: shown ? sub.getBoundingClientRect().height / parseFloat(getComputedStyle(sub).lineHeight) : null,
        fit: btn.classList.contains('compact') ? 'compact' : btn.classList.contains('fill') ? 'fill' : 'none'
      };
    });
  }

  const f1 = (n: number) => n.toFixed(1);
  const describeLook = (l: Look) =>
    `tile ${f1(l.tile.width)}x${f1(l.tile.height)} (${l.fit}); title y ${f1(l.title.top - l.tile.top)}; ` +
    `icon y ${f1(l.icon.top - l.tile.top)} size ${f1(l.icon.width)}; ` +
    `description ${l.sub ? 'y ' + f1(l.sub.top - l.tile.top) + ' font ' + l.subFont + 'px' : 'hidden'}; name font ${l.font}px`;

  /** Name at the top, above the icon, above the description; small gaps; nothing spills out of the tile. */
  function arranged(l: Look, what: string) {
    const h = l.tile.height;
    expect(l.title.bottom, `${what}: the name is above the icon`).toBeLessThanOrEqual(l.icon.top + 0.5);
    const gapTop = l.icon.top - l.title.bottom;
    expect(gapTop, `${what}: name-icon gap ${f1(gapTop)}px <= 12% of ${f1(h)}px`).toBeLessThanOrEqual(0.12 * h);
    let last = l.icon.bottom;
    if (l.sub) {
      expect(l.icon.bottom, `${what}: the icon is above the description`).toBeLessThanOrEqual(l.sub.top + 0.5);
      const gapBot = l.sub.top - l.icon.bottom;
      expect(gapBot, `${what}: icon-description gap ${f1(gapBot)}px <= 12% of ${f1(h)}px`).toBeLessThanOrEqual(0.12 * h);
      last = l.sub.bottom;
    }
    // The name keeps its place at the top: only the padding (at most ~7.5% of the tile) above it.
    const above = l.title.top - l.tile.top;
    const below = l.tile.bottom - last;
    expect(above, `${what}: the name is at the top (${f1(above)}px down)`).toBeLessThanOrEqual(0.08 * Math.min(h, l.tile.width) + 4);
    expect(above, `${what}: the name is inside the tile`).toBeGreaterThanOrEqual(0);
    expect(below, `${what}: the content is inside the tile`).toBeGreaterThanOrEqual(0);
    for (const [k, b] of [['name', l.title], ['icon', l.icon]] as const) {
      expect(b.left, `${what}: ${k} inside on the left`).toBeGreaterThanOrEqual(l.tile.left - 0.5);
      expect(b.right, `${what}: ${k} inside on the right`).toBeLessThanOrEqual(l.tile.right + 0.5);
    }
  }

  for (const width of [1280, 1600, 1920]) test(`name above icon above description, close together, and the icon grows Small < Medium < Large (${width}px)`, async ({ page, context }, info) => {
    await page.setViewportSize({ width, height: 900 });
    const f = await layoutDash(page, context);
    await page.goto(f.path);
    await expect(page.locator(`.tab-canvas [data-node-id="${f.id('sm')}"] .icon svg`)).toBeVisible();
    const [sm, md, lg] = [await look(page, f.id('sm')), await look(page, f.id('md')), await look(page, f.id('lg'))];
    const report = `${width}px\n  Small:  ${describeLook(sm)}\n  Medium: ${describeLook(md)}\n  Large:  ${describeLook(lg)}`;
    console.log(report);
    await info.attach(`layout-${width}`, { body: report, contentType: 'text/plain' });
    await info.attach(`layout-${width}.png`, { body: await page.screenshot(), contentType: 'image/png' });
    for (const [what, l] of [['Small', sm], ['Medium', md], ['Large', lg]] as const) arranged(l, `${what} at ${width}px`);
    expect(sm.icon.width, `${width}px: Small's icon < Medium's`).toBeLessThan(md.icon.width);
    expect(md.icon.width, `${width}px: Medium's icon < Large's`).toBeLessThan(lg.icon.width);
    // The name and description are shown on Medium and Large at every width.
    expect(md.sub, `${width}px: Medium shows its description`).not.toBeNull();
    expect(lg.sub, `${width}px: Large shows its description`).not.toBeNull();
    // Still clearly smaller than Medium beside it: at most 0.6x the icon, 0.8x the name.
    expect(sm.icon.width, `${width}px: Small's icon is at most 0.6 x Medium's`).toBeLessThanOrEqual(0.6 * md.icon.width);
    // ... and its name at most 0.8x Medium's, unless both sit at the 12px floor.
    expect(sm.font, `${width}px: Small's name is at most 0.8 x Medium's (or the 12px floor)`).toBeLessThanOrEqual(Math.max(12, 0.8 * md.font));
  });

  // Fix round 1 (binding): readable text. A name is never under 12px and a description never under
  // 11px; a description that cannot fit at that floor (2 lines plus gaps) is hidden, not shrunk.
  for (const width of [1280, 1600, 1920]) test(`readable text: wherever shown, the name is >= 12px and the description >= 11px (${width}px)`, async ({ page, context }) => {
    await page.setViewportSize({ width, height: 900 });
    const f = await layoutDash(page, context);
    await page.goto(f.path);
    await expect(page.locator(`.tab-canvas [data-node-id="${f.id('sm')}"] .icon svg`)).toBeVisible();
    for (const k of ['sm', 'md', 'lg']) {
      const l = await look(page, f.id(k));
      const what = `${k} at ${width}px: ${describeLook(l)}`;
      expect(l.title.height, `${what}: the name is shown`).toBeGreaterThan(0);
      expect(l.font, `${what}: name >= 12px`).toBeGreaterThanOrEqual(12);
      if (l.sub) {
        expect(l.subFont!, `${what}: description >= 11px`).toBeGreaterThanOrEqual(11);
        expect(l.subLines!, `${what}: description at most 2 lines`).toBeLessThanOrEqual(2.05);
        expect(l.sub.bottom, `${what}: the description fits in the tile`).toBeLessThanOrEqual(l.tile.bottom + 0.5);
      }
      arranged(l, what);
    }
    // Medium keeps its description at every width, at the readable size.
    expect((await look(page, f.id('md'))).sub, `${width}px: Medium shows its description`).not.toBeNull();
  });

  test('a Medium at a typical width (1600px) uses its tile: the icon over half its height, a 12-14px name', async ({ page, context }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    const f = await layoutDash(page, context);
    await page.goto(f.path);
    const md = await look(page, f.id('md'));
    expect(md.icon.height / md.tile.height, describeLook(md)).toBeGreaterThanOrEqual(0.5);
    expect(md.icon.height / md.tile.height, describeLook(md)).toBeLessThanOrEqual(0.7);
    expect(md.font, describeLook(md)).toBeGreaterThanOrEqual(12);
    expect(md.font, describeLook(md)).toBeLessThanOrEqual(14.5);
  });

  test('a long name stays on one line and a long description on at most two', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const long = 'A very long description that goes on and on and certainly needs more than two lines to show it all';
    const f = await importDash(page, context, [{
      name: 'Main',
      children: (id) => [tile(id('md'), 'An extremely long tile name', 0, 0, { description: long })]
    }]);
    await page.goto(f.path);
    const m = await page.locator(`.tab-canvas [data-node-id="${f.id('md')}"] button.entry`).evaluate((btn) => {
      const lh = (el: Element) => parseFloat(getComputedStyle(el).lineHeight);
      const t = btn.querySelector('.title')!, s = btn.querySelector('.subtitle')!;
      return { th: t.getBoundingClientRect().height, tl: lh(t), sh: s.getBoundingClientRect().height, sl: lh(s) };
    });
    expect(m.th, 'the name is one line').toBeLessThanOrEqual(m.tl * 1.5);
    expect(m.sh, 'the description is at most two lines').toBeLessThanOrEqual(m.sl * 2.5);
    expect(m.sh, 'the description shows (it is not dropped)').toBeGreaterThan(m.sl * 0.5);
    arranged(await look(page, f.id('md')), 'long text Medium');
  });

  test('in edit mode the arrangement is the same, and on a phone (stacked) too', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const f = await layoutDash(page, context);
    await page.goto(f.path);
    await enterEdit(page);
    for (const k of ['sm', 'md', 'lg']) arranged(await look(page, f.id(k)), `edit mode ${k}`);
    await page.goto(f.path);
    await page.setViewportSize({ width: 375, height: 812 });
    await expect(page.locator(`.tab-canvas [data-node-id="${f.id('md')}"] .icon svg`)).toBeVisible();
    // Phones keep sizes (3.2 Task 7): a phone tile is its span of the phone's 12 cells, fitted to that cell
    // box as on a desktop (Small compact), arranged the same way.
    const canvas = (await page.locator('.tab-canvas').boundingBox())!;
    const cell = canvas.width / 12;
    for (const [k, span] of [['sm', 2], ['md', 4], ['lg', 8]] as const) {
      const l = await look(page, f.id(k));
      expect(l.fit, `phone ${k}: fitted to its cells`).not.toBe('none');
      if (k === 'sm') expect(l.fit, 'phone sm: Small is compact').toBe('compact');
      expect(Math.abs(l.tile.width - span * cell), `phone ${k}: ${span} of the phone's cells wide`).toBeLessThanOrEqual(2);
      arranged(l, `phone ${k}`);
    }
    // Medium and Large keep their description on a phone too (as at every desktop width); Small is compact
    // there, as on a desktop at its size (Task 7 review M2: every size checked again).
    expect((await look(page, f.id('md'))).sub, 'phone md: shows its description').not.toBeNull();
    expect((await look(page, f.id('lg'))).sub, 'phone lg: shows its description').not.toBeNull();
  });
});
