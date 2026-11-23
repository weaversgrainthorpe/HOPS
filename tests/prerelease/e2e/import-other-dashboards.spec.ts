import { test, expect, type Page } from './fixtures';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { deleteDashboardsNamed } from '../helpers';

// Found in install trials: importing a real Homer config left Font Awesome icon names HOPS can't
// draw (broken icons), Heimdall's tags were ignored, and nothing said what was lost. These import
// the sample configs (backend/internal/converters/testdata) through the dialog, as a user would.

const SAMPLES = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../../backend/internal/converters/testdata');

async function importSample(page: Page, file: string) {
  await page.goto('/settings/dashboards');
  await page.getByRole('button', { name: 'Import' }).click();
  await page.locator('input[type="file"][accept=".json,.yml,.yaml"]').setInputFiles(path.join(SAMPLES, file));
  // The file is checked and its dashboards listed first; a name already used (left from an
  // earlier run) needs a choice, so keep both.
  await page.getByRole('button', { name: 'Next' }).click();
  await expect(page.getByTestId('import-rows')).toBeVisible();
  for (const keep of await page.getByRole('radio', { name: /Keep both/ }).all()) await keep.check();
  await page.getByTestId('import-confirm').click();
}

async function importedPath(page: Page, name: string): Promise<string> {
  const cfg = await (await page.request.get('/api/config')).json();
  const d = cfg.dashboards.filter((x: { name: string }) => x.name.startsWith(name)).at(-1);
  expect(d, `dashboard ${name}`).toBeTruthy();
  return d.path;
}

async function tilesWithoutIcon(page: Page): Promise<string[]> {
  const entries = page.locator('.tab-canvas .entry');
  await expect(entries.first()).toBeVisible();
  return entries.evaluateAll((els) => els
    .filter((e) => (e as HTMLElement).offsetParent !== null)
    .filter((e) => {
      const img = e.querySelector('img') as HTMLImageElement | null;
      if (img) return !(img.complete && img.naturalWidth > 0);
      const svg = e.querySelector('svg');
      return !svg || svg.children.length === 0;
    })
    .map((e) => e.textContent?.trim() ?? '?'));
}

test("Homer's own example: every Font Awesome icon draws with the internet's icon service blocked, links and message come across", async ({ page }) => {
  // Font Awesome Free is built into HOPS (Task 144): nothing may come from api.iconify.design.
  const outside: string[] = [];
  await page.route('**://api.iconify.design/**', (route) => {
    outside.push(route.request().url());
    return route.abort();
  });
  await importSample(page, 'homer-upstream.yml');
  const warning = page.getByTestId('import-warning');
  await expect(warning).toBeVisible();
  await expect(warning).toContainText('Font Awesome icons (built into HOPS');
  // What Homer has that HOPS doesn't bring in is listed, never dropped silently; icons aren't among it.
  await expect(warning).toContainText('Not brought in: tags on 5 tiles');
  await expect(warning).toContainText("Not brought in: Homer's theme and colours");
  await expect(warning).not.toContainText('icons for');
  const p = await importedPath(page, 'Demo dashboard');
  try {
    await page.goto(p);
    await expect.poll(() => tilesWithoutIcon(page), { timeout: 5000 }).toEqual([]);
    for (const f of ['Message', 'Links', 'Applications']) {
      await expect(page.getByRole('group', { name: `${f} folder` })).toBeVisible();
    }
    await expect(page.getByRole('group', { name: 'Links folder' })).toContainText('Contribute');
    await expect(page.getByRole('group', { name: 'Message folder' })).toContainText('Find more information on');
    expect(outside).toEqual([]);
  } finally {
    await deleteDashboardsNamed(page, ['Demo dashboard']);
  }
});

test('Heimdall export: tags become folders, colours kept, packaged icons matched', async ({ page }) => {
  await importSample(page, 'heimdall-export.json');
  await expect(page.getByTestId('import-warning')).toContainText("first tag's folder");
  await expect(page.getByTestId('import-warning')).toContainText('Not brought in: icons for 5 apps, because Heimdall keeps them on its own server');
  const p = await importedPath(page, 'Heimdall Import');
  try {
    await page.goto(p);
    for (const f of ['Media', 'Infrastructure', 'Services']) {
      await expect(page.getByRole('group', { name: `${f} folder` })).toBeVisible();
    }
    await expect.poll(() => tilesWithoutIcon(page), { timeout: 5000 }).toEqual([]);
  } finally {
    await deleteDashboardsNamed(page, ['Heimdall Import']);
  }
});
