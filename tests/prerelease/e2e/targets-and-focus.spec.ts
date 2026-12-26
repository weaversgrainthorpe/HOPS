import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, pairComputer, removeComputer, seedDashboard } from '../helpers';

// Task 6.5: what only a real layout can show. A dialog opens on its first field; small buttons are at least 24 px;
// a menu near the window's edge stays on the screen; a banner's words are not squeezed by its buttons; icons and
// waiting controls can be made out in both themes.

const made: string[] = [];
let computer: string | null = null;
let seq = 0;

async function dashboard(page: Page, context: BrowserContext) {
  const p = `tgt${Date.now().toString(36)}${(seq++).toString(36)}`;
  const d = await seedDashboard(page, context, `Targets ${p}`, `/${p}`, [{
    id: `${p}-t`, name: 'Main', stopsStatusChecks: false,
    items: [
      { id: `${p}-a`, kind: 'link', name: 'Alpha', icon: 'mdi:lan', size: 'medium', placement: { x: 0, y: 0 }, link: { url: 'https://alpha.example.lan/', openMode: 'newtab', statusCheck: false } }
    ]
  }]);
  made.push(d.id);
  return d;
}

test.afterEach(async ({ page, context }) => {
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  if (computer) await removeComputer(page, context, computer);
  computer = null;
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok()).toBeTruthy();
  }
});

async function edit(page: Page, path: string) {
  await page.goto(path);
  await expect(page.locator('.tab-canvas .entry').first()).toBeVisible();
  await page.getByRole('button', { name: 'Enter edit mode' }).click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

/** The dialog has finished growing as it opens: sizes and places are its own. */
const opened = (dlg: Locator) => dlg.evaluate((el) => Promise.all(document.getAnimations().filter((a) => {
  const t = (a.effect as KeyframeEffect).target;
  return !!t && (el.contains(t) || t.contains(el));
}).map((a) => a.finished)).then(() => undefined));

async function atLeast24(l: Locator, what: string) {
  await expect(l).toBeVisible();
  await opened(l);
  const b = (await l.boundingBox())!;
  expect(Math.min(b.width, b.height), `${what}: ${b.width} x ${b.height}`).toBeGreaterThanOrEqual(24);
}

/** The contrast of an element's text colour (an icon draws in it) on the fill it is drawn on. */
const contrast = (l: Locator) => l.evaluate((el) => {
  const cv = document.createElement('canvas');
  cv.width = cv.height = 1;
  const px = cv.getContext('2d')!;
  const over: string[] = [];
  for (let e: Element | null = el; e; e = e.parentElement) over.unshift(getComputedStyle(e).backgroundColor);
  const lum = () => {
    const [r, g, b] = [...px.getImageData(0, 0, 1, 1).data].map((v) => v / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  for (const c of over) { px.fillStyle = c; px.fillRect(0, 0, 1, 1); }
  const back = lum();
  px.fillStyle = getComputedStyle(el).color; px.fillRect(0, 0, 1, 1);
  const front = lum();
  return (Math.max(front, back) + 0.05) / (Math.min(front, back) + 0.05);
});

for (const theme of ['dark', 'light'] as const) {
  test(`${theme}: Theme settings' mode icons can be made out (3:1), and a size slider that waits keeps its sizes readable`, async ({ page, context }) => {
    await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
    const d = await dashboard(page, context);
    await edit(page, d.path);
    await page.getByRole('button', { name: 'Theme settings' }).click();
    const icons = page.getByRole('dialog', { name: 'Theme settings' }).locator('[role="radio"] > svg:first-child');
    await expect(icons.first()).toBeVisible();
    for (let i = 0; i < (await icons.count()); i++) expect(await contrast(icons.nth(i))).toBeGreaterThanOrEqual(3);
    await page.keyboard.press('Escape');

    await page.getByRole('button', { name: 'Add folder' }).click();
    const folder = page.getByRole('dialog', { name: 'New folder' });
    await folder.getByRole('radio', { name: 'Each at its own size' }).check();
    const slider = folder.getByRole('slider', { name: 'Contents size' });
    await expect(slider).toBeDisabled();
    const words = slider.locator('xpath=..').locator('.stop-label').first();
    const seen = await words.evaluate((el) => {
      let o = 1;
      for (let e: Element | null = el; e && !e.matches('[role="dialog"]'); e = e.parentElement) o *= Number(getComputedStyle(e).opacity);
      return o;
    });
    expect(seen, 'the sizes under the slider are not dimmed').toBe(1);
    expect(await contrast(words)).toBeGreaterThanOrEqual(4.5);
  });
}

test('a dialog opens on its first field, a question does not', async ({ page, context }) => {
  const d = await dashboard(page, context);
  await edit(page, d.path);
  for (const what of ['tile', 'folder', 'tab']) {
    await page.getByRole('button', { name: `Add ${what}` }).click();
    const dlg = page.getByRole('dialog');
    await expect(dlg).toBeVisible();
    const first = dlg.locator('.modal-body').locator('input:visible, select:visible, textarea:visible').first();
    await expect(first, `New ${what}`).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
  }
  // Delete is never the button that has the focus.
  await page.locator('.tab-canvas [data-node-id]').first().click({ button: 'right', position: { x: 12, y: 12 } });
  await page.getByRole('menuitem', { name: 'Edit' }).first().click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
  const question = page.getByRole('dialog', { name: /^Delete/ });
  await expect(question).toBeVisible();
  await expect(question.getByRole('button', { name: /Delete/ })).not.toBeFocused();
});

test("a chip's × and the place chooser's arrows are at least 24 px", async ({ page, context }) => {
  const d = await dashboard(page, context);
  await page.goto('/settings/dashboards');
  await page.getByRole('button', { name: 'Import', exact: true }).click();
  await page.getByTestId('import-file').setInputFiles({ name: 'dashboards.json', mimeType: 'application/json', buffer: Buffer.from('{}') });
  await atLeast24(page.getByRole('button', { name: 'Remove dashboards.json' }), "the × on Import's file");
  await page.goto('/settings/discovery/new');
  const box = page.getByPlaceholder('e.g. 192.168.1.0/24');
  await box.fill('192.168.1.5');
  await box.press('Enter');
  await atLeast24(page.getByRole('button', { name: /^Remove .*192\.168\.1\.5/ }), 'the × on an address');

  await edit(page, d.path);
  await page.locator('.tab-canvas [data-node-id]').first().click({ button: 'right', position: { x: 12, y: 12 } });
  await page.getByRole('menuitem', { name: 'Move or copy to…' }).click();
  await atLeast24(page.getByRole('dialog').locator('button.chev').first(), 'an arrow in the place chooser');
});

test("a computer's Manage menu stays on the screen in a narrow window", async ({ page, context }) => {
  computer = await pairComputer(page, context, 'attic');
  for (const width of [720, 760, 800, 1000]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/settings/helpers');
    await page.getByRole('button', { name: /^Manage/ }).first().click();
    const b = (await page.locator('[id^="manage-menu-"]').first().boundingBox())!;
    expect(b.x, `at ${width} px`).toBeGreaterThanOrEqual(0);
    expect(b.x + b.width, `at ${width} px`).toBeLessThanOrEqual(width);
  }
});

test('changed somewhere else, at 720 px: the words have the width, and the buttons are under them', async ({ page, context }) => {
  await page.setViewportSize({ width: 720, height: 900 });
  const d = await dashboard(page, context);
  await edit(page, d.path);
  await page.locator('.tab-canvas [data-node-id]').first().click({ button: 'right', position: { x: 12, y: 12 } });
  await page.getByRole('menuitem', { name: 'Duplicate' }).click();
  await page.route(/\/api\/dashboards\/[^/]+$/, (r) => (r.request().method() === 'GET' ? r.fallback()
    : r.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: 'conflict', currentRevision: 99 }) })));
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
  const banner = page.locator('.conflict-banner');
  await expect(banner).toBeVisible();
  const words = (await banner.locator('p, .message, span').filter({ hasText: /changed/ }).first().boundingBox())!;
  const button = (await banner.getByRole('button', { name: 'Keep editing' }).boundingBox())!;
  expect(words.width).toBeGreaterThan(500);
  expect(button.y).toBeGreaterThanOrEqual(words.y + words.height);
});

test("New tile's fields line up as New folder's do", async ({ page, context }) => {
  const d = await dashboard(page, context);
  await edit(page, d.path);
  const inset = async (what: string) => {
    await page.getByRole('button', { name: `Add ${what}` }).click();
    const dlg = page.getByRole('dialog');
    await expect(dlg).toBeVisible();
    await opened(dlg);
    const edge = (await dlg.boundingBox())!;
    const field = (await dlg.locator('.modal-body').locator('input:visible, select:visible').first().boundingBox())!;
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
    return Math.round(field.x - edge.x);
  };
  expect(Math.abs((await inset('tile')) - (await inset('folder')))).toBeLessThanOrEqual(1);
});

test('a tile found by Search grows for 1.5 s and settles', async ({ page, context }) => {
  const d = await dashboard(page, context);
  await page.goto(d.path);
  await expect(page.locator('.tab-canvas .entry').first()).toBeVisible();
  const took = await page.evaluate(async () => {
    const el = document.querySelector('.tab-canvas [data-node-id]')!;
    el.setAttribute('data-search-hit', 'pulse');
    const grow = el.getAnimations().find((a) => (a as CSSAnimation).animationName.endsWith('search-hit-grow'));
    return grow?.effect?.getComputedTiming().duration;
  });
  expect(took).toBe(1500);
});
