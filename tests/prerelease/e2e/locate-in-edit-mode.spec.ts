import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, deleteDashboardsNamed, setSetting, leaveEditMode, seedDashboard } from '../helpers';
import type { Item as WireItem, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// In a real browser: Locate arriving at a dashboard with edit mode on finds the tile once that
// dashboard's draft is ready — never a false "its tab is no longer on this dashboard" (Task 35).
// Every Locate (Search, Dead links, Duplicates, Check all links, Blocked status checks, helpers'
// and icons' where-used) goes through the same reveal; Blocked status checks and Search are driven
// here. Synthetic dashboards only, deleted afterwards; the global setting is put back.

/** A place in 3.1's 24-column cells, doubled onto the 48-column grid (a tile's corner; a folder's box). */
const corner = (x: number, y: number) => ({ x: 2 * x, y: 2 * y });
const box = (x: number, y: number, w: number, h: number) => ({ x: 2 * x, y: 2 * y, w: 2 * w, h: 2 * h });

/** Two dashboards seeded through seedDashboard (the wire form). */
async function setup(page: Page, context: BrowserContext, names: string[]) {
  const p = `le${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const tile = (key: string, name: string, extra: Partial<WireItem> = {}, statusCheck = false): WireItem => ({
    id: id(key), kind: 'link', name, icon: 'mdi:lan', size: 'medium',
    link: { url: `https://${key}.${p}.example.lan/`, openMode: 'newtab', statusCheck }, ...extra
  });
  const tab = (key: string, name: string, items: WireItem[]): WireTab => ({ id: id(key), name, stopsStatusChecks: false, items });
  const target = await seedDashboard(page, context, `Showcase ${p}`, `/${p}`, [
    tab('main', 'Main', [tile('first', 'First tile', { placement: corner(0, 0) })]),
    tab('grid', 'Grid', [
      tile('pad', 'Pad tile', { placement: corner(0, 0) }),
      {
        id: id('off'), kind: 'folder', name: 'Checks off folder', size: 'medium', placement: box(0, 2, 12, 9),
        folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: true, contentSize: 'medium',
          items: [tile('checked', `Checked tile ${p}`, {}, true)] }
      }
    ])
  ]);
  names.push(`Showcase ${p}`);
  await seedDashboard(page, context, `Elsewhere ${p}`, `/${p}-other`, [tab('otab', 'Only', [tile('o', 'Other tile', { placement: corner(0, 0) })])]);
  names.push(`Elsewhere ${p}`);
  return { id, p, path: `/${p}`, otherPath: `/${p}-other`, dashId: target.id };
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
