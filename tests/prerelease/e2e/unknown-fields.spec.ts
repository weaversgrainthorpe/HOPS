import { test, expect, type Page } from './fixtures';
import { getCsrfToken, readDashboard, seedDashboard } from '../helpers';
import { READ_FORMAT, WIRE_DASHBOARD_ANSWER_ONLY, type Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// A newly typed field HOPS doesn't recognise in a save is refused by name. (The new storage can't hold a stray
// field at all, so the old "edit mode lists a stored stray field" test is gone: the upgrade lists any it leaves
// out, and a save refuses one by name; Go's TestUnknownFieldSaysWhere and TestTablesSaveRefusals prove it.)

const made: string[] = [];

async function stored(page: Page, id: string) {
  const cfg = await (await page.request.get('/api/config')).json();
  return cfg.dashboards.find((d: { id: string }) => d.id === id);
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const d = await stored(page, id);
    expect(typeof d?.revision).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${d.revision}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok()).toBeTruthy();
  }
});

test('a save with a newly typed unknown field is refused, naming it', async ({ page, context }) => {
  const p = `unk${Date.now().toString(36)}n`;
  const tabs: WireTab[] = [{ stopsStatusChecks: false, id: `${p}-t1`, name: 'Main', items: [
    { id: `${p}-a`, kind: 'link', name: 'Alpha', icon: 'mdi:lan', placement: { x: 0, y: 0 }, link: { statusCheck: false, url: 'https://alpha.example.lan/', openMode: 'newtab' } }
  ] }];
  const d = await seedDashboard(page, context, `Unknown ${p}`, `/${p}`, tabs);
  made.push(d.id);
  const dash = { ...(await readDashboard(page, d.id)) } as Record<string, unknown> & { tabs: { items: Record<string, unknown>[] }[]; revision: number };
  for (const k of WIRE_DASHBOARD_ANSWER_ONLY) delete dash[k];
  dash.tabs[0].items[0].typoed = 1;
  const r = await page.request.put(`/api/dashboards/${encodeURIComponent(d.id)}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context), 'Content-Type': 'application/json' },
    data: { format: READ_FORMAT, dashboard: dash, revision: dash.revision }
  });
  expect(r.status()).toBe(400);
  expect((await r.json()).error).toBe(`Not saved: this page sent a setting HOPS doesn't know ("typoed") on the tile "Alpha" on the "Main" tab; reload the page, then make your change again.`);
  expect((await readDashboard(page, d.id)).tabs[0].items[0]).not.toHaveProperty('typoed');
});
