import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, deleteDashboardsNamed, setSetting, leaveEditMode } from '../helpers';

// In a real browser: Locate arriving at a dashboard with edit mode on finds the tile once that
// dashboard's draft is ready — never a false "its tab is no longer on this dashboard" (Task 35).
// Every Locate (Search, Dead links, Duplicates, Check all links, Blocked status checks, helpers'
// and icons' where-used) goes through the same reveal; Blocked status checks and Search are driven
// here. Synthetic dashboards only, deleted afterwards; the global setting is put back.

const placement = (x: number, y: number, w = 2, h = 2) => ({ x, y, w, h });
const nulls = { statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null };

async function setup(page: Page, context: BrowserContext, names: string[]) {
  const p = `le${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const on = { type: 'http', enabled: true, interval: 60 };
  const tile = (key: string, name: string, extra: Record<string, unknown> = {}) => ({
    id: id(key), kind: 'tile', type: 'link', name, url: `https://${key}.${p}.example.lan/`, icon: 'mdi:lan',
    openMode: 'newtab', size: 'medium', order: 0, ...extra
  });
  const target = {
    id: id('dash'), name: `Showcase ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, ...nulls },
    tabs: [
      { id: id('main'), name: 'Main', order: 0, root: { columns: 24, children: [tile('first', 'First tile', { placement: placement(0, 0) })] } },
      { id: id('grid'), name: 'Grid', order: 1, root: { columns: 24, children: [
        tile('pad', 'Pad tile', { placement: placement(0, 0) }),
        {
          id: id('off'), kind: 'folder', name: 'Checks off folder', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
          statusChecksEnabled: false, placement: placement(0, 2, 12, 9),
          content: { children: [tile('checked', `Checked tile ${p}`, { statusCheck: on })] }
        }
      ] } }
    ]
  };
  const other = {
    id: id('other'), name: `Elsewhere ${p}`, order: 1, path: `/${p}-other`, revision: 1,
    settings: { statusChecksEnabled: null, ...nulls },
    tabs: [{ id: id('otab'), name: 'Only', order: 0, root: { columns: 24, children: [tile('o', 'Other tile', { placement: placement(0, 0) })] } }]
  };
  for (const dash of [target, other]) {
    const doc = {
      format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
      config: { layoutVersion: 2, dashboards: [dash] }
    };
    const r = await page.request.post('/api/config/import', {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) },
      multipart: { file: { name: 'le.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
    });
    expect(r.status(), await r.text()).toBe(200);
    names.push(dash.name);
  }
  return { id, p, path: `/${p}`, otherPath: `/${p}-other`, dashId: id('dash') };
}

/** Open `path` and turn edit mode on there. */
async function editAt(page: Page, path: string) {
  await page.goto(path);
  await expect(page.locator('.tab-canvas')).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

/** In edit mode, go to Settings › Dashboards › Blocked status checks in place (edit mode stays on). */
async function toBlockedChecks(page: Page) {
  await page.getByRole('link', { name: 'Settings' }).click();
  await expect(page.getByRole('navigation', { name: 'Settings sections' })).toBeVisible();
  await page.getByRole('list', { name: 'Dashboards pages' }).getByRole('link', { name: 'Blocked status checks' }).click();
  await expect(page.getByTestId('blocked-status-checks')).toBeVisible();
}

/** Arrived, still in edit mode, on the Grid tab, the tile shown and marked, and no error said. */
async function expectFound(page: Page, f: { id: (s: string) => string; path: string }) {
  await expect(page).toHaveURL(new RegExp(`${f.path}$`));
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await expect(page.getByRole('tab', { name: 'Switch to Grid tab' })).toHaveAttribute('aria-selected', 'true');
  const tile = page.locator(`.tab-canvas [data-node-id="${f.id('checked')}"]`);
  await expect(tile).toBeVisible();
  await expect(tile).toHaveAttribute('data-search-hit', /pulse|still/);
  await expect(page.locator('.toast-error')).toHaveCount(0);
}

test.describe('Locate in edit mode', () => {
  test('Blocked status checks: Locate a tile on a dashboard while editing another dashboard', async ({ page, context }) => {
    const names: string[] = [];
    const before = await setSetting(page, 'status.checks_enabled', 'true');
    try {
      const f = await setup(page, context, names);
      await editAt(page, f.otherPath);
      await toBlockedChecks(page);
      const row = page.locator(`[data-key="${f.dashId}:${f.id('checked')}"]`);
      await expect(row).toContainText('› Grid › Checks off folder');
      await row.getByRole('button', { name: 'Locate' }).click();
      await expectFound(page, f);
      await leaveEditMode(page);
    } finally {
      await setSetting(page, 'status.checks_enabled', before);
      await deleteDashboardsNamed(page, names);
    }
  });

  test('Blocked status checks: Locate a tile on the dashboard you were editing', async ({ page, context }) => {
    const names: string[] = [];
    const before = await setSetting(page, 'status.checks_enabled', 'true');
    try {
      const f = await setup(page, context, names);
      await editAt(page, f.path); // editing it, on its Main tab
      await toBlockedChecks(page);
      await page.locator(`[data-key="${f.dashId}:${f.id('checked')}"]`).getByRole('button', { name: 'Locate' }).click();
      await expectFound(page, f);
      await leaveEditMode(page);
    } finally {
      await setSetting(page, 'status.checks_enabled', before);
      await deleteDashboardsNamed(page, names);
    }
  });

  test("Search's Locate in edit mode: from another dashboard, and on the same one", async ({ page, context }) => {
    const names: string[] = [];
    try {
      const f = await setup(page, context, names);
      const locate = async () => {
        await page.keyboard.press('/');
        const input = page.getByRole('textbox', { name: /search tiles/i });
        await expect(input).toBeVisible();
        await input.fill(`Checked tile ${f.p}`);
        const hit = page.getByRole('dialog', { name: /^search (this|all|the loaded) dashboard/i }).getByRole('button', { name: new RegExp(`Checked tile ${f.p}`) });
        await hit.click({ modifiers: ['Shift'] }); // Shift-click: Locate (show it, don't open it)
      };
      // Search on a dashboard searches only that dashboard; on Settings it searches them all. So:
      // editing another dashboard, open Settings (edit mode stays on), and Locate from there.
      await editAt(page, f.otherPath);
      await page.getByRole('link', { name: 'Settings' }).click();
      await expect(page.getByRole('navigation', { name: 'Settings sections' })).toBeVisible();
      await locate();
      await expectFound(page, f);
      // Already editing it, on another tab: Locate from its own search does the same.
      await page.getByRole('tab', { name: 'Switch to Main tab' }).click();
      await expect(page.getByRole('tab', { name: 'Switch to Main tab' })).toHaveAttribute('aria-selected', 'true');
      await locate();
      await expectFound(page, f);
      await leaveEditMode(page);
    } finally {
      await deleteDashboardsNamed(page, names);
    }
  });
});
