import { test, expect } from './fixtures';
import { getCsrfToken, flourishesDone, seedDashboard } from '../helpers';
// The upgrade proof's B16, written once (tests/prerelease/upgrade/b16.ts): checked here on this tree's own pages, so a
// change to what an empty tab draws is caught without the proof's old release binaries.
import { EMPTY_TAB_LINE, b16Css, emptyTabDrawn, tabCanvas } from '../upgrade/b16';

// Task 5.B1b part 0 (controller's ruling, 2026-12-22): an empty tab's "No tiles yet." line (Task 5.A8c U1) is the one
// accepted difference from 3.1 on a tab with no items, and only that line. So an empty tab draws its line and nothing
// else, and with exactly that line hidden its canvas takes no room, as 3.1 drew it. A tab with items draws no line.

const made: string[] = [];

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()}`).toBeTruthy();
  }
});

test('an empty tab draws its "No tiles yet." line and nothing else; hiding that line leaves no room, as 3.1 drew it', async ({ page, context }) => {
  const p = `etl${Date.now().toString(36)}`;
  const d = await seedDashboard(page, context, `empty tab ${p}`, `/${p}`, [
    { id: `${p}-full`, name: 'Full', stopsStatusChecks: false, items: [
      { id: `${p}-t`, kind: 'link', name: 'NAS', icon: 'mdi:nas', size: 'medium', placement: { x: 0, y: 0 }, link: { url: 'https://nas.example.lan/', openMode: 'newtab', statusCheck: false } }
    ] },
    { id: `${p}-empty`, name: 'Nothing yet', stopsStatusChecks: false, items: [] }
  ]);
  made.push(d.id);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  for (const width of [1920, 1280, 1024]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(d.path);
    await expect(page.locator(`[data-node-id="${p}-t"]`)).toBeVisible();
    // A tab with items draws no line.
    await expect(page.locator(`${tabCanvas(`${p}-full`)} ${EMPTY_TAB_LINE}`)).toHaveCount(0);
    await page.locator(`[data-tab-button="${p}-empty"]`).click();
    const canvas = page.locator(tabCanvas(`${p}-empty`));
    await expect(canvas.locator(`:scope > ${EMPTY_TAB_LINE}`)).toBeVisible();
    await flourishesDone(page);
    expect(await page.evaluate(emptyTabDrawn, { canvas: tabCanvas(`${p}-empty`), line: EMPTY_TAB_LINE }), `${width} px: the empty tab draws its line and nothing else`)
      .toEqual({ found: true, ok: true, detail: '' });
    await page.screenshot({ path: test.info().outputPath(`empty-tab-${width}.png`) });
    // The proof's restored pass: exactly that line hidden, and the canvas takes no room (3.1's zero-size canvas).
    await page.addStyleTag({ content: b16Css(`${p}-empty`) });
    const box = await canvas.boundingBox();
    expect(box, `${width} px: the canvas is laid out`).not.toBeNull();
    expect(box!.height, `${width} px: with its line hidden, the empty tab's canvas takes no room`).toBeLessThan(1);
  }
  expect(errors).toEqual([]);
});
