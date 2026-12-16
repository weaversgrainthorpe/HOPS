import { test, expect } from './fixtures';
import { refuseOutsideHops } from './outsideHops';

// A fresh install seeds the 3.2 sample (backend/internal/sampleplace/sample.json): the Sample (tabs
// Home, Homelab, Tiles, Folders and Look: folders of every shape, nesting, every tile size, packaged
// backgrounds) and Admin tools, Admin only. It must render fully offline — every tile icon from the
// offline bundle or the packaged Dashboard Icons, every picture packaged — so a fresh install never
// shows a broken image or an empty icon slot. Notes and the one tile set to No icon have none.

// GET /api/config's dashboards in the new wire form (the data rework, phase 3.1: design §4.1): tabs hold items, a
// folder holds its items, every item has its kind.
type SampleNode = { kind?: string; size?: string; items?: SampleNode[]; folder?: SampleNode; tabs?: SampleNode[] };
// Every tile anywhere in a dashboard (all tabs, nested folders).
function allTiles(n: SampleNode): SampleNode[] {
  const kids = [...(n.tabs ?? []), ...(n.items ?? []), ...(n.folder ? [n.folder] : [])];
  return [...(n.kind && n.kind !== 'folder' ? [n] : []), ...kids.flatMap(allTiles)];
}

test('a fresh install shows the v3 Sample on every tab with no failed images or icons (offline)', async ({ page }, testInfo) => {
  const problems: string[] = [];
  // Nothing may leave HOPS (Task 171): every such request is refused, and each one is a problem.
  const outside = await refuseOutsideHops(page, String(testInfo.project.use.baseURL));
  page.on('requestfailed', (r) => problems.push(`request failed: ${r.url()} (${r.failure()?.errorText})`));
  page.on('response', (r) => {
    if (r.status() >= 400 && ['image', 'stylesheet', 'script', 'font'].includes(r.request().resourceType())) {
      problems.push(`${r.status()} for ${r.url()}`);
    }
  });

  const cfg = await (await page.request.get('/api/config')).json();
  expect(cfg.dashboards.map((d: { name: string }) => d.name), 'the fresh server has the Sample and Admin tools').toEqual(['Sample 3.2', 'Admin tools 3.2']);
  expect(cfg.dashboards[1].adminOnly, 'Admin tools is Admin only').toBe(true);
  const sample = cfg.dashboards[0];
  expect(sample.path).toBe('/sample-3-2');
  const tabs: string[] = sample.tabs.map((t: { name: string }) => t.name);
  expect(tabs, 'the Sample tabs').toEqual(['Home', 'Homelab', 'Tiles', 'Folders', 'Look']);
  expect(new Set(allTiles(sample).map((t) => t.size)), 'the Sample shows all five tile sizes').toEqual(new Set(['small', 'smallplus', 'medium', 'mediumplus', 'large']));

  await page.goto('/sample-3-2');
  for (const tab of tabs) {
    await page.getByRole('tab', { name: `Switch to ${tab} tab`, exact: true }).click();
    const entries = page.locator('.tab-canvas .entry');
    await expect(entries.first()).toBeVisible();
    // Every visible tile drew its icon: an inline Iconify <svg> with content, or a loaded <img>.
    await expect.poll(async () => entries.evaluateAll((els) => els
      .filter((e) => (e as HTMLElement).offsetParent !== null)
      .filter((e) => !e.classList.contains('entry-note') && !e.classList.contains('text-only'))
      .filter((e) => {
        const img = e.querySelector('img') as HTMLImageElement | null;
        if (img) return !(img.complete && img.naturalWidth > 0);
        const svg = e.querySelector('svg');
        return !svg || svg.children.length === 0;
      })
      .map((e) => e.textContent?.trim() ?? '?')), { message: `${tab}: tiles with no drawn icon`, timeout: 5000 }).toEqual([]);
    // No broken <img> anywhere on the page (backgrounds are CSS; checked via the responses above).
    const broken = await page.locator('img').evaluateAll((els) => (els as HTMLImageElement[])
      .filter((i) => i.complete && i.naturalWidth === 0 && i.getAttribute('src')).map((i) => i.src));
    expect(broken, `${tab}: broken images`).toEqual([]);
  }
  // The dashboard background picture is packaged and loads.
  const ref = sample.background?.picture as string;
  expect(ref).toMatch(/^preset:/);
  const bg = (sample.backgrounds as { ref: string; address?: string }[]).find((e) => e.ref === ref)?.address as string;
  expect(bg).toMatch(/^\/presets\//);
  const r = await page.request.get(bg);
  expect(r.status(), `background ${bg}`).toBe(200);
  expect(problems).toEqual([]);
  expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
});
