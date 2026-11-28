import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken } from '../helpers';

// Dead-link report (Settings › Dashboards): tiles failing for longer than the set time, with where
// they live. A real failure needs days, so the report's data is mocked for the listing test; it
// names a real (synthetic) tile so "Locate" lands on it. The checks-off state and the hours/days
// setting run against the real server.

let seq = 0;
const made: string[] = [];

async function setup(page: Page, context: BrowserContext) {
  const p = `dead${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const tile = (tid: string, name: string, extra: Record<string, unknown> = {}) => ({
    id: tid, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
    openMode: 'newtab', size: 'medium', order: 0, ...extra
  });
  const dash = {
    id: id('dash'), name: `Dead ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [
      { id: id('t1'), name: 'Main', order: 0, root: { columns: 24, children: [tile(id('plain'), 'Plainone', { placement: { x: 0, y: 0, w: 2, h: 2 } })] } },
      {
        id: id('t2'), name: 'Media', order: 1,
        root: { columns: 24, children: [{
          id: id('srv'), kind: 'folder', name: 'Servers', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
          placement: { x: 0, y: 0, w: 12, h: 9 }, content: { children: [tile(id('nas'), 'Deadnas')] }
        }] }
      }
    ]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'd.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { p, id, path: `/${p}`, name: dash.name };
}

async function setSetting(page: Page, context: BrowserContext, key: string, value: string) {
  const r = await page.request.put(`/api/settings/${key}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context), 'Content-Type': 'application/json' },
    data: { value }
  });
  expect(r.ok(), await r.text()).toBeTruthy();
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok()).toBeTruthy();
  }
});

/**
 * The arrival mark: with motion, the ring pulse and the grow-and-settle run (about 2 s); without, a
 * thick still outline. Either way an accent outline that is drawn.
 */
async function expectArrivalMark(tile: import('@playwright/test').Locator) {
  await expect(tile).toHaveAttribute('data-search-hit', /pulse|still/, { timeout: 5000 });
  const mark = await tile.evaluate((el) => {
    const cs = getComputedStyle(el);
    return {
      kind: el.getAttribute('data-search-hit'),
      outline: cs.outlineStyle,
      width: parseFloat(cs.outlineWidth),
      names: el.getAnimations().map((a) => (a as CSSAnimation).animationName ?? '')
    };
  });
  expect(mark.outline).toBe('solid');
  expect(mark.width).toBeGreaterThanOrEqual(3);
  if (mark.kind === 'pulse') {
    // Svelte scopes keyframe names (svelte-xxxx-search-hit-ring).
    for (const k of ['search-hit-ring', 'search-hit-grow']) expect(mark.names.some((n) => n.endsWith(k)), `${k} in ${mark.names}`).toBeTruthy();
  }
}

test.describe('dead-link report', () => {
  test('lists a dead tile with its path, and Locate lands on it', async ({ page, context }) => {
    const f = await setup(page, context);
    const since = new Date(Date.now() - 9 * 24 * 3600_000 - 3600_000).toISOString();
    await page.route('**/api/dead-links', (r) => r.fulfill({
      status: 200, contentType: 'application/json',
      body: JSON.stringify({
        checksEnabled: true, thresholdHours: 168, historyStartedAt: '2026-09-01T00:00:00Z', checkedTiles: 3,
        links: [{
          id: f.id('nas'), name: 'Deadnas', url: 'https://deadnas.example.lan/',
          dashboardId: f.id('dash'), dashboardPath: f.path, dashboardName: f.name,
          tabId: f.id('t2'), folderIds: [f.id('srv')], path: [f.name, 'Media', 'Servers'],
          failingSince: since, lastChecked: new Date().toISOString(), lastError: 'HTTP 502'
        }]
      })
    }));
    await page.goto('/settings/dashboards/dead-links');
    const row = page.locator(`[data-dead-link="${f.id('nas')}"]`);
    await expect(row).toContainText('Deadnas');
    await expect(row).toContainText(`${f.name} › Media › Servers`);
    await expect(row).toContainText('for 9 days');
    await expect(row).toContainText('HTTP 502');
    await expect(page.getByTestId('dead-links')).toContainText('more than 7 days');
    await expect(page.getByTestId('dead-links')).toContainText('Failure history started on');

    await row.getByRole('button', { name: 'Locate' }).click();
    await expect(page).toHaveURL(new RegExp(`${f.path}$`));
    const tile = page.locator(`.tab-canvas [data-node-id="${f.id('nas')}"]`);
    await expect(tile).toBeVisible();
    await expect(tile).toHaveAttribute('data-search-hit', /pulse|still/);
    await expectArrivalMark(tile);
  });

  // "Check all links now": the scan is mocked (a real one would probe every tile on the test server,
  // and the tests never contact real hosts); Watch these goes through the real dashboard save.
  test('Check all links now lists tiles that did not answer, and Watch these turns their checks on', async ({ page, context }) => {
    const f = await setup(page, context);
    const failed = [{
      id: f.id('nas'), name: 'Deadnas', url: 'https://deadnas.example.lan/',
      dashboardId: f.id('dash'), dashboardPath: f.path, dashboardName: f.name,
      tabId: f.id('t2'), folderIds: [f.id('srv')], path: [f.name, 'Media', 'Servers'],
      reason: "Offline: the name couldn't be found", kind: 'connect', ssh: false, watched: false
    }];
    const base = {
      id: 'scan1', total: 2, sshTotal: 0, notChecked: { sshScripts: 1, notes: 2, noAddress: 0, notWeb: 0, blocked: 1 },
      startedAt: new Date().toISOString()
    };
    let polls = 0;
    await page.route('**/api/dead-links/check-all**', (r) => {
      if (r.request().method() === 'GET' && !r.request().url().includes('id=')) {
        return r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ last: null }) });
      }
      const running = r.request().method() === 'POST' || polls++ < 1;
      const body = running
        ? { ...base, state: 'running', checked: 1, answered: 1, failed: [] }
        : { ...base, state: 'done', checked: 2, answered: 1, failed, finishedAt: new Date().toISOString() };
      return r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await page.goto('/settings/dashboards/dead-links');
    const box = page.getByTestId('check-all-links');
    await expect(box.locator('[data-state="no-last-check"]')).toHaveText('No check since HOPS started.');
    await box.getByRole('button', { name: 'Check all links now' }).click();
    await expect(box).toContainText('Checked 1 of 2 tiles…');
    await expect(box).toContainText("Checked 2 tiles: 1 didn't answer.");
    await expect(box).toContainText('Not checked: 1 SSH script tile, 2 notes, 1 blocked.');
    const row = page.locator(`[data-check-failed="${f.id('nas')}"]`);
    await expect(row).toContainText(`${f.name} › Media › Servers`);
    await expect(row).toContainText("Offline: the name couldn't be found");

    await row.getByRole('checkbox', { name: 'Tick Deadnas' }).check();
    await box.getByRole('button', { name: 'Turn on status checks (1)' }).click();
    await expect(box.locator('[data-state="watched"]')).toContainText('Status checks turned on for 1 tile. If it stays down, it’ll be listed under Dead links.');
    await expect(row).toContainText('Status check on');

    const cfg = await (await page.request.get('/api/config')).json();
    const dash = cfg.dashboards.find((d: { id: string }) => d.id === f.id('dash'));
    const nas = dash.tabs[1].root.children[0].content.children[0];
    expect(nas.id).toBe(f.id('nas'));
    expect(nas.statusCheck?.enabled).toBe(true);
    const plain = dash.tabs[0].root.children[0];
    expect(plain.statusCheck?.enabled ?? false).toBe(false);
  });

  test("a dead row's Edit… fixes the address straight away, and the row says it stays listed until checked", async ({ page, context }) => {
    const f = await setup(page, context);
    await page.route('**/api/dead-links', (r) => r.fulfill({
      status: 200, contentType: 'application/json',
      body: JSON.stringify({
        checksEnabled: true, thresholdHours: 168, historyStartedAt: '2026-09-01T00:00:00Z', checkedTiles: 1,
        links: [{
          id: f.id('nas'), name: 'Deadnas', url: 'https://deadnas.example.lan/',
          dashboardId: f.id('dash'), dashboardPath: f.path, dashboardName: f.name,
          tabId: f.id('t2'), folderIds: [f.id('srv')], path: [f.name, 'Media', 'Servers'],
          failingSince: new Date(Date.now() - 9 * 24 * 3600_000).toISOString(), lastChecked: new Date().toISOString(), lastError: 'HTTP 502'
        }]
      })
    }));
    await page.goto('/settings/dashboards/dead-links');
    const row = page.locator(`[data-dead-link="${f.id('nas')}"]`);
    await expect(row.locator('[data-row-actions] .btns > button')).toHaveText(['Locate', 'Edit…', 'Open address', 'Delete']);
    await row.getByRole('button', { name: 'Edit…' }).click();
    const dlg = page.getByRole('dialog', { name: 'Edit tile' });
    await dlg.getByLabel('Address *').fill('https://newnas.example.lan/');
    await dlg.getByRole('button', { name: 'Save' }).click();
    await expect(dlg).toHaveCount(0);
    await expect(row.locator('[data-row-changed]')).toContainText('It stays listed until its next status check answers.');
    const cfg = await (await page.request.get('/api/config')).json();
    const nas = cfg.dashboards.find((d: { id: string }) => d.id === f.id('dash')).tabs[1].root.children[0].content.children[0];
    expect(nas.url).toBe('https://newnas.example.lan/');
  });

  test('Check all links now: Delete (the ticked tiles) asks once, deletes the ticked tiles and their rows go', async ({ page, context }) => {
    const f = await setup(page, context);
    const row = (id: string, name: string, extra: Record<string, unknown>) => ({
      id, name, url: `https://${name.toLowerCase()}.example.lan/`, dashboardId: f.id('dash'), dashboardPath: f.path, dashboardName: f.name,
      reason: "Offline: the service says it's unavailable (503)", kind: 'http5', ssh: false, watched: false, ...extra
    });
    const at = new Date().toISOString();
    const last = {
      id: 'scan7', state: 'done', total: 2, sshTotal: 0, checked: 2, answered: 0, startedAt: at, finishedAt: at,
      notChecked: { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 },
      failed: [
        row(f.id('plain'), 'Plainone', { order: 0, tabId: f.id('t1'), folderIds: [], path: [f.name, 'Main'] }),
        row(f.id('nas'), 'Deadnas', { order: 1, tabId: f.id('t2'), folderIds: [f.id('srv')], path: [f.name, 'Media', 'Servers'] })
      ]
    };
    await page.route('**/api/dead-links/check-all**', (r) =>
      r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ last }) }));
    await page.goto('/settings/dashboards/dead-links');
    const box = page.getByTestId('check-all-links');
    await expect(box.locator('[data-check-failed]')).toHaveCount(2);
    await box.getByRole('checkbox', { name: 'Tick Plainone' }).check();
    await box.getByRole('checkbox', { name: 'Tick Deadnas' }).check();
    await box.getByRole('button', { name: 'Delete 2 tiles' }).click();
    const ask = page.getByRole('alertdialog').or(page.getByRole('dialog', { name: /^Delete / }));
    // Several: a short list, one tile and its place per line (owner, fix round 1).
    await expect(ask.getByRole('listitem')).toHaveText([`"Plainone" — ${f.name} › Main`, `"Deadnas" — ${f.name} › Media › Servers`]);
    await expect(ask).toContainText('Settings (the gear) › Backups');
    await ask.getByRole('button', { name: 'Delete 2 tiles', exact: true }).click();
    await expect(box.locator('[data-check-failed]')).toHaveCount(0);
    await expect(box.locator('[data-state="deleted"]')).toContainText('Deleted 2 tiles.');
    const cfg = await (await page.request.get('/api/config')).json();
    const dash = cfg.dashboards.find((d: { id: string }) => d.id === f.id('dash'));
    expect(dash.tabs[0].root.children).toHaveLength(0);
    expect(dash.tabs[1].root.children[0].content.children).toHaveLength(0);
  });

  test('Check all links now says so when it cannot start', async ({ page }) => {
    await page.route('**/api/dead-links/check-all**', (r) =>
      r.request().method() === 'GET'
        ? r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ last: null }) })
        : r.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: 'Config unavailable, so no links were checked' }) }));
    await page.goto('/settings/dashboards/dead-links');
    await page.getByRole('button', { name: 'Check all links now' }).click();
    await expect(page.locator('[data-state="check-start-failed"]')).toContainText("Couldn't start the check: Config unavailable");
  });

  // The server keeps the last check (mocked here: a real one would probe the tiles' addresses).
  // Coming back shows it with when it ran; deleted and moved tiles say so; filters narrow the list;
  // Locate lands on a tile inside a folder and marks it, also at the narrowest Settings width (720 px, Task 109).
  test('the last check comes back with when it ran, filters narrow it, and Locate works at the narrowest Settings width', async ({ page, context }) => {
    const f = await setup(page, context);
    await page.setViewportSize({ width: 720, height: 844 });
    // 12 minutes and a half ago: the page counts "ago" on HOPS's clock, which it learns from the answers' Date
    // header in whole seconds (up to a second behind), so exactly 12 minutes could read as 11.
    const at = new Date(Date.now() - 12.5 * 60_000).toISOString();
    const row = (id: string, name: string, extra: Record<string, unknown>) => ({
      id, name, url: `https://${name.toLowerCase()}.example.lan/`, dashboardId: f.id('dash'), dashboardPath: f.path, dashboardName: f.name,
      tabId: f.id('t2'), folderIds: [f.id('srv')], path: [f.name, 'Media', 'Servers'], reason: "Offline: the service says it's unavailable (503)", kind: 'http5', ssh: false, watched: false, ...extra
    });
    const last = {
      id: 'scan9', state: 'done', total: 3, sshTotal: 0, checked: 3, answered: 0, startedAt: at, finishedAt: at,
      notChecked: { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 },
      failed: [
        row(f.id('nas'), 'Deadnas', { order: 1, moved: true }),
        row(f.id('old'), 'Oldcam', { order: 2, gone: true, reason: 'Offline: no answer in 10 s', kind: 'timeout' }),
        row(f.id('plain'), 'Plainone', { order: 0, tabId: f.id('t1'), folderIds: [], path: [f.name, 'Main'], reason: 'Offline: nothing answered at this address (connection refused)', kind: 'connect' })
      ]
    };
    await page.route('**/api/dead-links/check-all**', (r) =>
      r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ last }) }));
    await page.goto('/settings/dashboards/dead-links');
    const box = page.getByTestId('check-all-links');
    await expect(box.locator('[data-provenance]')).toHaveText(/^Results of the check at \d\d:\d\d (today|yesterday) \(12 minutes ago\)\.$/);
    await expect(box.getByRole('button', { name: 'Check again' })).toBeVisible();
    // Nothing narrows the list yet: no number found beside Search (rulebook 47, Task 74).
    await expect(box.locator('[data-found]')).toHaveText('');
    await expect(box.locator(`[data-check-failed="${f.id('old')}"] [data-gone]`)).toContainText('Deleted after this check ran');
    await expect(box.locator(`[data-check-failed="${f.id('nas')}"] [data-moved]`)).toContainText('Moved since the check');

    // Filters: reason, then a dashboard › tab, then cleared.
    await box.getByRole('combobox', { name: 'Reason' }).selectOption('http5');
    await expect(box.locator('[data-found]')).toHaveText('Found 1 of 3');
    await box.getByRole('button', { name: 'Clear filters' }).first().click();
    await box.getByRole('combobox', { name: 'Dashboard' }).selectOption(f.id('dash'));
    await box.getByRole('combobox', { name: 'Tab' }).selectOption(f.id('t1'));
    await expect(box.locator('[data-check-failed]')).toHaveCount(1);
    await box.getByRole('button', { name: 'Clear filters' }).first().click();
    await expect(box.locator('[data-check-failed]')).toHaveCount(3);
    // The longest button words at the narrowest Settings width (Task 74 fix round 3; 720 px since Task 109): "Turn on status checks
    // (n, m hidden)" wraps inside the screen rather than pushing the page wider.
    await page.setViewportSize({ width: 720, height: 800 });
    await box.getByRole('checkbox', { name: 'Tick all' }).check();
    await box.getByRole('combobox', { name: 'Reason' }).selectOption('http5');
    const watch = box.locator('[data-watch-these]');
    await expect(watch).toHaveText(/Turn on status checks \(\d+, \d+ hidden\)/);
    const wb = (await watch.boundingBox())!;
    expect(wb.x).toBeGreaterThanOrEqual(0);
    expect(wb.x + wb.width).toBeLessThanOrEqual(720);
    await box.getByRole('button', { name: 'Clear filters' }).first().click();
    // No sideways scroll at the narrowest Settings width.
    // (The page keeps a scrollbar gutter, so innerWidth includes it: compare with clientWidth.)
    const o = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth }));
    expect(o.scroll).toBeLessThanOrEqual(o.client);

    // Locate on the deleted tile says so; on the moved one it lands inside the folder.
    await box.locator(`[data-check-failed="${f.id('old')}"]`).getByRole('button', { name: 'Locate' }).click();
    await expect(box.locator(`[data-check-failed="${f.id('old')}"] [data-row-note]`)).toContainText('was deleted after this check ran');
    await box.locator(`[data-check-failed="${f.id('nas')}"]`).getByRole('button', { name: 'Locate' }).click();
    await expect(page).toHaveURL(new RegExp(`${f.path}$`));
    const tile = page.locator(`.tab-canvas [data-node-id="${f.id('nas')}"]`);
    await expect(tile).toBeVisible();
    await expectArrivalMark(tile);
  });

  // With the device asking for reduced motion (Animations "On", the default), Locate's mark is a
  // thick, still outline that stays about 3 s: no animation at all.
  test('Locate with reduced motion marks the tile with a still, thick outline for about 3 s', async ({ page, context }) => {
    const f = await setup(page, context);
    await setSetting(page, context, 'display.animations', 'on');
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.route('**/api/dead-links', (r) => r.fulfill({
      status: 200, contentType: 'application/json',
      body: JSON.stringify({
        checksEnabled: true, thresholdHours: 168, historyStartedAt: '2026-09-01T00:00:00Z', checkedTiles: 1,
        links: [{
          id: f.id('nas'), name: 'Deadnas', url: 'https://deadnas.example.lan/',
          dashboardId: f.id('dash'), dashboardPath: f.path, dashboardName: f.name,
          tabId: f.id('t2'), folderIds: [f.id('srv')], path: [f.name, 'Media', 'Servers'],
          failingSince: new Date(Date.now() - 9 * 24 * 3600_000).toISOString(), lastChecked: new Date().toISOString(), lastError: 'HTTP 502'
        }]
      })
    }));
    await page.goto('/settings/dashboards/dead-links');
    await page.locator(`[data-dead-link="${f.id('nas')}"]`).getByRole('button', { name: 'Locate' }).click();
    const tile = page.locator(`.tab-canvas [data-node-id="${f.id('nas')}"]`);
    await expect(tile).toHaveAttribute('data-search-hit', 'still', { timeout: 5000 });
    const marked = Date.now();
    const mark = await tile.evaluate((el) => {
      const cs = getComputedStyle(el);
      return { outline: cs.outlineStyle, width: parseFloat(cs.outlineWidth), animations: el.getAnimations().length };
    });
    expect(mark).toEqual({ outline: 'solid', width: 5, animations: 0 });
    // Still there well after we first saw it (we may see it a few hundred ms late), then gone by about 3 s.
    await page.waitForTimeout(1500);
    await expect(tile).toHaveAttribute('data-search-hit', 'still');
    await expect(tile).not.toHaveAttribute('data-search-hit', /.*/, { timeout: 3000 });
    expect(Date.now() - marked).toBeGreaterThanOrEqual(1500);
  });

  test('says so when status checks are off globally', async ({ page, context }) => {
    await setSetting(page, context, 'status.checks_enabled', 'false');
    try {
      await page.goto('/settings/dashboards/dead-links');
      const state = page.locator('[data-state="checks-off"]');
      await expect(state).toContainText('Status checks are turned off');
      await expect(state.getByRole('link', { name: /Global settings/ })).toHaveAttribute('href', '/settings/global#status-checks');
    } finally {
      await setSetting(page, context, 'status.checks_enabled', 'true');
    }
  });

  test('the threshold is set in days and stored in hours', async ({ page, context }) => {
    try {
      await page.goto('/settings/global#status-checks');
      const input = page.locator('#setting-status\\.dead_after_hours');
      await expect(input).toHaveValue('7');
      await expect(page.locator('[data-unit-for="status.dead_after_hours"]')).toHaveValue('days');
      await input.fill('36');
      await page.locator('[data-unit-for="status.dead_after_hours"]').selectOption('hours');
      const row = page.locator('.row', { has: input });
      await row.getByRole('button', { name: 'Save' }).click();
      await expect(row.getByRole('button', { name: 'Save' })).toBeDisabled();
      const list = await (await page.request.get('/api/settings')).json();
      expect(list.settings.find((s: { key: string }) => s.key === 'status.dead_after_hours').value).toBe('36');
    } finally {
      await setSetting(page, context, 'status.dead_after_hours', '168');
    }
  });
});
