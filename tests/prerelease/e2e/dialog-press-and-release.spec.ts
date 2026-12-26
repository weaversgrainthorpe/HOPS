import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, seedDashboard } from '../helpers';

// Task 6.5: a dialog closes by a click on the dark page round it only when BOTH the press and the release were
// there. Selecting text in a field and letting go of the mouse outside the dialog closed it, and everything typed
// went with no question. Needs a real browser: a press in one place and a release in another give the click to the
// nearest thing holding both, the page round the dialog, which jsdom doesn't do.

const made: string[] = [];
let seq = 0;

async function dashboard(page: Page, context: BrowserContext) {
  const p = `press${Date.now().toString(36)}${(seq++).toString(36)}`;
  const d = await seedDashboard(page, context, `Press ${p}`, `/${p}`, [{
    id: `${p}-t`, name: 'Main', stopsStatusChecks: false,
    items: [
      { id: `${p}-a`, kind: 'link', name: 'Alpha', icon: 'mdi:lan', size: 'medium', placement: { x: 0, y: 0 }, link: { url: 'https://alpha.example.lan/', openMode: 'newtab', statusCheck: false } },
      { id: `${p}-b`, kind: 'link', name: 'Bravo', icon: 'mdi:lan', size: 'medium', placement: { x: 6, y: 0 }, link: { url: 'https://bravo.example.lan/', openMode: 'popup', statusCheck: false } }
    ]
  }]);
  made.push(d.id);
  return d.path;
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok()).toBeTruthy();
  }
});

/** The page has drawn what the last event changed: a dialog that was closed by it is gone by now. */
const drawn = (page: Page) =>
  page.evaluate(() => new Promise<void>((done) => requestAnimationFrame(() => requestAnimationFrame(() => done()))));

/** A point on the dark page left of the dialog, level with `at`. */
async function outside(dlg: Locator): Promise<{ x: number; y: number }> {
  const b = (await dlg.boundingBox())!;
  expect(b.x, 'there is page to the left of the dialog').toBeGreaterThan(30);
  return { x: b.x - 25, y: b.y + 60 };
}

/** Types in the field, selects it by dragging left out of the dialog, and lets go there. */
async function dragOut(page: Page, dlg: Locator, field: Locator) {
  await field.fill('something typed');
  const f = (await field.boundingBox())!;
  const out = await outside(dlg);
  await page.mouse.move(f.x + Math.min(90, f.width / 2), f.y + f.height / 2);
  await page.mouse.down();
  await page.mouse.move(out.x, f.y + f.height / 2, { steps: 6 });
  await page.mouse.up();
  await drawn(page);
  await expect(dlg).toBeVisible();
  await expect(field).toHaveValue('something typed');
}

/** Pressed on the page round the dialog, dragged in, let go inside: not a click on that page either. */
async function dragIn(page: Page, dlg: Locator) {
  const out = await outside(dlg);
  const b = (await dlg.boundingBox())!;
  await page.mouse.move(out.x, out.y);
  await page.mouse.down();
  await page.mouse.move(b.x + 60, out.y, { steps: 6 });
  await page.mouse.up();
  await drawn(page);
  await expect(dlg).toBeVisible();
}

async function plainClick(page: Page, dlg: Locator) {
  const out = await outside(dlg);
  await page.mouse.click(out.x, out.y);
}

const dialog = (page: Page) => page.getByRole('dialog').last();

async function editing(page: Page, context: BrowserContext) {
  const p = await dashboard(page, context);
  await page.goto(p);
  await expect(page.locator('.tab-canvas .entry').first()).toBeVisible();
  await page.getByRole('button', { name: 'Enter edit mode' }).click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

const DIALOGS: { name: string; open: (page: Page, context: BrowserContext) => Promise<void>; title: RegExp; field: (d: Locator) => Locator }[] = [
  { name: 'New tile', title: /^New tile/, field: (d) => d.locator('input[type=text]:visible').first(),
    open: async (page, context) => { await editing(page, context); await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /tile/i }).first().click(); } },
  { name: 'New folder', title: /^New folder/, field: (d) => d.locator('#folder-name'),
    open: async (page, context) => { await editing(page, context); await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /folder/i }).first().click(); } },
  { name: 'New detector', title: /^New detector/, field: (d) => d.locator('input[type=text]:visible').first(),
    open: async (page) => { await page.goto('/settings/discovery/detectors'); await page.getByRole('button', { name: 'Add detector' }).click(); } }
];

test.use({ viewport: { width: 1280, height: 800 } });

for (const d of DIALOGS) {
  test(`${d.name}: selecting text out past the edge keeps the dialog and what was typed; a plain click outside still closes it`, async ({ page, context }) => {
    await d.open(page, context);
    const dlg = page.getByRole('dialog', { name: d.title });
    await expect(dlg).toBeVisible();
    await dragOut(page, dlg, d.field(dlg));
    await dragIn(page, dlg);
    await plainClick(page, dlg);
    await expect(dlg).toHaveCount(0);
  });
}

test('Search: selecting the words typed out past the edge keeps it open; a plain click outside still closes it', async ({ page, context }) => {
  await page.goto(await dashboard(page, context));
  await expect(page.locator('.tab-canvas .entry').first()).toBeVisible();
  await page.keyboard.press('/');
  const dlg = dialog(page);
  await dragOut(page, dlg, page.getByRole('textbox', { name: /search tiles/i }));
  await plainClick(page, dlg);
  await expect(dlg).toHaveCount(0);
});

test('a tile that asks how to open: selecting its address out past the edge keeps the window; a plain click outside closes it', async ({ page, context }) => {
  await page.goto(await dashboard(page, context));
  await page.locator('.tab-canvas .entry', { hasText: 'Bravo' }).click();
  const dlg = page.getByRole('dialog', { name: 'Bravo' });
  await expect(dlg).toBeVisible();
  const a = (await dlg.locator('.url').boundingBox())!;
  const out = await outside(dlg);
  await page.mouse.move(a.x + 60, a.y + a.height / 2);
  await page.mouse.down();
  await page.mouse.move(out.x, a.y + a.height / 2, { steps: 6 });
  await page.mouse.up();
  await drawn(page);
  await expect(dlg).toBeVisible();
  await plainClick(page, dlg);
  await expect(dlg).toHaveCount(0);
});
