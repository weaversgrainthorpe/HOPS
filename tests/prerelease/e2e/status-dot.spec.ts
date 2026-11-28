// The "Backend: Online / version / ms" box is a small coloured dot in the header next to
// the logo. Green online, red offline; hover, focus or tap shows the version and round-trip time.
// The bottom-left box is gone; a failure is still visible (red dot + "Can't reach HOPS" name + Retry).
// The dot is >= 3:1 against the navbar on every preset, light and dark,
// and colour is never the only cue: a glyph inside it (tick online, ! degraded, cross offline) and
// the accessible name say the state.
import { test, expect, type Locator, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken } from '../helpers';

const PRESETS = ['default', 'metallic', 'modern', 'subtle', 'cyberpunk', 'sunset', 'ocean', 'forest'];

/** Contrast of the dot's fill against the navbar, and of the glyph against the fill. */
async function dotContrast(dot: Locator) {
  return dot.evaluate((btn) => {
    const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
    const px = (css: string) => {
      probe.clearRect(0, 0, 1, 1);
      probe.fillStyle = '#000';
      probe.fillStyle = css;
      probe.fillRect(0, 0, 1, 1);
      return Array.from(probe.getImageData(0, 0, 1, 1).data);
    };
    const lum = (c: number[]) => {
      const [r, g, b] = c.slice(0, 3).map((x) => {
        const s = x / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const ratio = (a: number[], b: number[]) => {
      const x = lum(a), y = lum(b);
      return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
    };
    const fill = px(getComputedStyle(btn.querySelector('.backend-dot')!).backgroundColor);
    const glyph = btn.querySelector('.backend-dot svg');
    const nav = px(getComputedStyle(btn.closest('.navbar')!).backgroundColor);
    return {
      fillAlpha: fill[3],
      onNavbar: ratio(fill, nav),
      glyph: glyph ? ratio(px(getComputedStyle(glyph).color), fill) : 0
    };
  });
}

async function expectGlyph(page: Page, name: string, glyph: 'online' | 'degraded' | 'offline' | 'slow') {
  const dot = page.getByRole('button', { name });
  await expect(dot).toBeVisible();
  await expect(dot.locator(`.backend-dot svg[data-glyph="${glyph}"]`)).toBeVisible();
  const c = await dotContrast(dot);
  expect(c.fillAlpha).toBe(255);
  expect(c.onNavbar, `${name} dot on the navbar`).toBeGreaterThanOrEqual(3);
  expect(c.glyph, `${name} glyph on the dot`).toBeGreaterThanOrEqual(3);
  return dot;
}

test.describe('backend status dot', () => {
  test('green dot next to the logo, tooltip on hover with version and ms, no bottom box', async ({ page }) => {
    await page.goto('/settings');
    const dot = page.getByRole('button', { name: 'Connected to HOPS' });
    await expect(dot).toBeVisible();
    await expect(page.getByText('Backend: Online')).toHaveCount(0);
    await expectGlyph(page, 'Connected to HOPS', 'online');
    const logo = await page.locator('.navbar .logo').boundingBox();
    const d = await dot.boundingBox();
    expect(d!.x).toBeGreaterThan(logo!.x + logo!.width - 1);
    expect(d!.x - (logo!.x + logo!.width)).toBeLessThan(40);
    await dot.hover();
    const tip = page.getByRole('tooltip');
    await expect(tip).toContainText(/v\d+\.\d+\.\d+/);
    await expect(tip).toContainText(/\d+ ms/);
    await page.mouse.move(600, 400);
    await expect(tip).toHaveCount(0);
    await dot.focus();
    await expect(page.getByRole('tooltip')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('tooltip')).toHaveCount(0);
  });

  test('red dot and visible Retry when the backend is unreachable', async ({ page }) => {
    await page.goto('/settings');
    await expect(page.getByRole('button', { name: 'Connected to HOPS' })).toBeVisible();
    await page.route('**/api/version', (r) => r.abort());
    await page.reload();
    const dot = await expectGlyph(page, "Can't reach HOPS", 'offline');
    await dot.click();
    await expect(page.getByRole('tooltip')).toContainText("Can't reach the HOPS server");
    await page.unroute('**/api/version');
    await page.getByRole('tooltip').getByRole('button', { name: 'Retry' }).click();
    await expect(page.getByRole('button', { name: 'Connected to HOPS' })).toBeVisible();
  });

  test('reached but answering with an error: amber "!" dot named "HOPS is having problems", with Retry', async ({ page }) => {
    await page.goto('/settings');
    await expect(page.getByRole('button', { name: 'Connected to HOPS' })).toBeVisible();
    await page.route('**/api/version', (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"boom"}' }));
    await page.reload();
    const dot = await expectGlyph(page, 'HOPS is having problems', 'degraded');
    await dot.click();
    await expect(page.getByRole('tooltip')).toContainText(/answered with an error/i);
    await page.unroute('**/api/version');
    await page.getByRole('tooltip').getByRole('button', { name: 'Retry' }).click();
    await expect(page.getByRole('button', { name: 'Connected to HOPS' })).toBeVisible();
  });

  test('no reply within 15 s: its own amber "HOPS is slow to answer" dot (not offline, not an error), and the settings are not greyed out', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/settings');
    await expect(page.getByRole('button', { name: 'Connected to HOPS' })).toBeVisible();
    await page.route('**/api/version', () => {}); // accepted, never answered
    await page.reload();
    await expect(page.getByRole('button', { name: 'HOPS is slow to answer' })).toBeVisible({ timeout: 25_000 });
    const dot = await expectGlyph(page, 'HOPS is slow to answer', 'slow');
    await expect(dot).toHaveAttribute('data-status', 'slow');
    await dot.click();
    const tip = page.getByRole('tooltip');
    await expect(tip).toContainText('No reply in 15 seconds');
    await expect(tip).not.toContainText(/unreachable|answered with an error/i);
    await expect(page.locator('.greyed-out'), 'not greyed out as if the server were down').toHaveCount(0);
    await expect(tip.getByRole('button', { name: 'Retry' })).toBeVisible();
    await expect(page.locator('.greyed-out'), 'still not greyed out').toHaveCount(0);
    // Back: the next poll (or a Retry) finds it answering again.
    await page.unroute('**/api/version');
    await expect(page.getByRole('button', { name: 'Connected to HOPS' })).toBeVisible({ timeout: 45_000 });
  });

  for (const mode of ['light', 'dark'] as const) {
    test(`${mode}: every preset's online, degraded and offline dot is >= 3:1 on the navbar`, async ({ page }) => {
      for (const preset of PRESETS) {
        await page.addInitScript(([t, p]) => {
          localStorage.setItem('hops_theme', t);
          localStorage.setItem('hops_theme_preset', p);
        }, [mode, preset]);
        for (const [route, name, glyph] of [
          [null, 'Connected to HOPS', 'online'],
          [500, 'HOPS is having problems', 'degraded'],
          ['abort', "Can't reach HOPS", 'offline']
        ] as const) {
          await page.unroute('**/api/version');
          if (route === 500) await page.route('**/api/version', (r) => r.fulfill({ status: 500, body: '{}' }));
          if (route === 'abort') await page.route('**/api/version', (r) => r.abort());
          await page.goto('/settings');
          await expect(page.locator('html')).toHaveAttribute('data-theme', mode);
          await test.step(`${preset} ${glyph}`, () => expectGlyph(page, name, glyph));
        }
      }
    });
  }

  for (const width of [375, 1280, 1920]) {
    test(`header at ${width}px: no horizontal scroll, dot visible, title not overlapped`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      const res = await page.request.get('/api/config');
      const cfg = await res.json();
      const first = cfg.dashboards[0];
      await page.goto(first ? `/${first.path.replace(/^\//, '')}` : '/settings');
      const dot = page.getByRole('button', { name: 'Connected to HOPS' });
      await expect(dot).toBeVisible();
      await page.waitForTimeout(400);
      const scroll = await page.evaluate(() => ({
        doc: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        bar: (() => { const b = document.querySelector('.nav-content')!; return b.scrollWidth - b.clientWidth; })()
      }));
      expect(scroll.doc).toBeLessThanOrEqual(0);
      expect(scroll.bar).toBeLessThanOrEqual(0);
      const d = (await dot.boundingBox())!;
      expect(d.x).toBeGreaterThanOrEqual(0);
      expect(d.x + d.width).toBeLessThanOrEqual(width);
      const title = page.locator('.center-title');
      if (await title.count()) {
        const t = (await title.boundingBox())!;
        expect(t.x).toBeGreaterThanOrEqual(d.x + d.width - 0.5);
        if (width >= 1280) {
          const bar = (await page.locator('.nav-content').boundingBox())!;
          expect(Math.abs(t.x + t.width / 2 - (bar.x + bar.width / 2))).toBeLessThanOrEqual(1.5);
        }
      }
    });
  }

  // Without the HOPS logo (left section hidden, or custom text) the dot is quiet while the server is
  // fine and appears the moment it is not - never silent.
  async function headerDash(page: Page, context: BrowserContext, header: Record<string, unknown>) {
    const p = `sd${Date.now().toString(36)}`;
    const dash = {
      id: `${p}-dash`, name: 'Quiet dot', order: 0, path: `/${p}`, revision: 1, header,
      settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
      tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 24, children: [
        { kind: 'tile', id: `${p}-a`, name: 'Router', url: 'http://router.example.lan', icon: 'mdi:home', description: '', openMode: 'newtab', size: 'medium', order: 0, placement: { x: 0, y: 0, w: 2, h: 2 } }
      ] } }]
    };
    const doc = { format: 'hops-export', schemaVersion: 3, exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
    const r = await page.request.post('/api/config/import', {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) },
      multipart: { file: { name: 'sd.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
    });
    expect(r.status(), await r.text()).toBe(200);
    return { id: dash.id, path: dash.path };
  }
  async function dropDash(page: Page, context: BrowserContext, id: string) {
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.status(), await r.text()).toBe(200);
  }
  const variants: [string, Record<string, unknown>][] = [
    ['left section unticked', { showLeft: false, showCenter: true }],
    ['custom left text', { showLeft: true, leftText: 'Home lab', showCenter: true }]
  ];
  for (const [what, header] of variants) {
    test(`1280: ${what} - the dot is gone while online and appears when the backend is unreachable or errors`, async ({ page, context }) => {
      await page.setViewportSize({ width: 1280, height: 800 });
      const d = await headerDash(page, context, header);
      try {
        const answered = page.waitForResponse((r) => r.url().includes('/api/version'));
        await page.goto(d.path);
        await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
        await answered;
        await page.waitForTimeout(300);
        await expect(page.locator('.navbar .backend-dot-btn')).toHaveCount(0);
        await expect(page.locator('.navbar .logo')).toHaveCount(0);

        await page.route('**/api/version', (r) => r.abort());
        await page.reload();
        const dot = await expectGlyph(page, "Can't reach HOPS", 'offline');
        await dot.click();
        await expect(page.getByRole('tooltip')).toContainText("Can't reach the HOPS server");

        await page.unroute('**/api/version');
        await page.route('**/api/version', (r) => r.fulfill({ status: 500, body: '{}' }));
        await page.reload();
        await expectGlyph(page, 'HOPS is having problems', 'degraded');

        await page.unroute('**/api/version');
        await page.reload();
        await expect(page.locator('.navbar .backend-dot-btn')).toHaveCount(0);
      } finally {
        await page.unroute('**/api/version').catch(() => {});
        await dropDash(page, context, d.id);
      }
    });
  }
});
