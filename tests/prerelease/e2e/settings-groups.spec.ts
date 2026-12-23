import { test, expect, type Page, type Locator } from './fixtures';
import { getCsrfToken, setSetting, putSettingBack, type SettingWas } from '../helpers';

// Global settings is one long
// page in logical groups; the sidebar lists the groups under "Global settings" (phones: a chip row
// at the top of the page). A link scrolls its group's heading into view, highlights it, focuses
// the heading and puts its id in the address; a deep link works; scrolling moves the highlight.
// In a REAL browser: scrolling, IntersectionObserver and layout need Chromium.

const GROUPS = [
  { id: 'server', label: 'Server' },
  { id: 'syslog', label: 'Send logs to a syslog server' },
  { id: 'sign-in-security', label: 'Sign-in & security' },
  { id: 'look-motion', label: 'Look & motion' },
  { id: 'time-zone', label: 'Time zone' },
  { id: 'uploads', label: 'Uploads' },
  { id: 'editing', label: 'Editing' },
  { id: 'status-checks', label: 'Status checks' },
  { id: 'discovery', label: 'Discovery' },
  { id: 'backups', label: 'Backups' },
  { id: 'advanced', label: 'Advanced' },
];

// Registry keys that are set somewhere other than Global settings, with that place: the same list as
// SET_ELSEWHERE in frontend/src/lib/settings/globalGroups.ts (Task 140: Your domain is typed for each scan
// on Settings › Discovery › New scan). Each is checked: absent here, present there.
const SET_ELSEWHERE: Record<string, { path: string; label: string }> = {
  'discovery.domain': { path: '/settings/discovery/new', label: 'Your domain (optional)' },
};

const subList = (p: Page) => p.getByRole('list', { name: 'Global settings groups' });
const chips = (p: Page) => p.getByRole('navigation', { name: 'Setting groups' });
const heading = (p: Page, label: string) => p.getByRole('heading', { name: label, level: 3, exact: true });

async function open(p: Page, path = '/settings/global') {
  await p.goto(path);
  await expect(heading(p, 'Server')).toBeVisible({ timeout: 10_000 });
}

/** The heading is in the window, below whatever covers the top (the navbar, phones' chip row). */
async function expectHeadingShown(p: Page, label: string) {
  const h = heading(p, label);
  await expect(h).toBeInViewport();
  await expect.poll(async () => {
    const covered = await p.evaluate(() => {
      let bottom = document.querySelector('nav.navbar')!.getBoundingClientRect().bottom;
      const row = document.querySelector('nav.group-chips');
      if (row && getComputedStyle(row).display !== 'none') bottom = Math.max(bottom, row.getBoundingClientRect().bottom);
      return bottom;
    });
    const box = await h.boundingBox();
    return box !== null && box.y >= covered - 1;
  }).toBe(true);
}

/** A zone's standard offset from UTC in minutes (the smaller of mid-January's and mid-July's), as this test's Intl knows it. */
function standardOffset(zone: string): number {
  const at = (ms: number) => {
    const name = new Intl.DateTimeFormat('en-US', { timeZone: zone, timeZoneName: 'longOffset' })
      .formatToParts(ms).find((p) => p.type === 'timeZoneName')!.value;
    const m = /GMT([+-])(\d{2}):(\d{2})/.exec(name);
    return m ? (m[1] === '-' ? -1 : 1) * (Number(m[2]) * 60 + Number(m[3])) : 0;
  };
  return Math.min(at(Date.UTC(2026, 0, 15)), at(Date.UTC(2026, 6, 15)));
}

async function expectCurrent(links: Locator, label: string) {
  await expect(links.locator('[aria-current="location"]')).toHaveCount(1);
  await expect(links.getByRole('link', { name: label, exact: true })).toHaveAttribute('aria-current', 'location');
}

test.describe('global settings groups', () => {
  test('desktop: the sidebar lists the groups in order, only on Global settings', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await open(page);
    await expect(subList(page).getByRole('link')).toHaveText(GROUPS.map((g) => g.label));
    await expect(chips(page)).toBeHidden();
    // The headings on the page are in the same order (no "Other": every server key is placed).
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(GROUPS.map((g) => g.label));
    await expectCurrent(subList(page), GROUPS[0].label);
    // The Backups page (not the Backups group of Global settings, listed under it).
    await page.getByRole('navigation', { name: 'Settings sections' }).locator('a[href="/settings/backups"]').click();
    await expect(page.getByRole('heading', { name: 'Backups', level: 2 })).toBeVisible();
    await expect(subList(page)).toHaveCount(0);
  });

  test('desktop: every group link scrolls its heading into view, highlights it, focuses it and sets the hash', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await open(page);
    for (const g of [...GROUPS.slice(1), GROUPS[0], GROUPS[3]]) {
      await subList(page).getByRole('link', { name: g.label, exact: true }).click();
      await expectHeadingShown(page, g.label);
      await expectCurrent(subList(page), g.label);
      await expect(heading(page, g.label)).toBeFocused();
      await expect(page).toHaveURL(new RegExp(`/settings/global#${g.id}$`));
    }
  });

  test('reduced motion: a link jumps (no glide)', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.setViewportSize({ width: 1280, height: 800 });
    await open(page);
    await subList(page).getByRole('link', { name: 'Discovery', exact: true }).click();
    const first = await page.evaluate(() => window.scrollY);
    expect(first).toBeGreaterThan(0);
    await page.waitForTimeout(150);
    expect(await page.evaluate(() => window.scrollY)).toBe(first);
    await expectHeadingShown(page, 'Discovery');
  });

  test('a deep link with a hash opens at that group', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/settings/global#status-checks');
    await expect(heading(page, 'Status checks')).toBeVisible({ timeout: 10_000 });
    await expectHeadingShown(page, 'Status checks');
    await expectCurrent(subList(page), 'Status checks');
    await expect(heading(page, 'Status checks')).toBeFocused();
    expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
  });

  test('scrolling moves the highlight to the group in view', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await open(page);
    await expectCurrent(subList(page), GROUPS[0].label);
    await page.mouse.move(800, 400);
    for (const g of [GROUPS[2], GROUPS[4]]) {
      // Wheel until the group's heading is near the top of the window.
      const y = (await heading(page, g.label).boundingBox())!.y;
      await page.mouse.wheel(0, y - 120);
      await expect.poll(async () => (await heading(page, g.label).boundingBox())!.y).toBeLessThan(200);
      await expectCurrent(subList(page), g.label);
    }
    // And back up to the top.
    await page.mouse.wheel(0, -100_000);
    await expectCurrent(subList(page), GROUPS[0].label);
  });

  test('scrolling by hand to the bottom highlights the last group, and back up moves it off', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await open(page);
    await page.mouse.move(800, 400);
    await page.mouse.wheel(0, 100_000);
    await expect.poll(() => page.evaluate(() => window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2)).toBe(true);
    await expectCurrent(subList(page), 'Advanced');
    // A little way back up, the highlight leaves the last group again: scroll until its heading sits
    // well below the band that makes a group current (the upper 40%), whatever the group's height.
    // Advanced is short (collapsed), so scroll up at least far enough to leave the bottom.
    const y = (await heading(page, 'Advanced').boundingBox())!.y;
    await page.mouse.wheel(0, Math.min(y - 0.7 * 800, -400));
    await expect.poll(async () => (await heading(page, 'Advanced').boundingBox())!.y).toBeGreaterThan(0.55 * 800);
    await expect(subList(page).getByRole('link', { name: 'Advanced', exact: true })).not.toHaveAttribute('aria-current', 'location');
  });

  // Task 92 (and Task 106's phone width): a phone is 480 px and narrower, and shows dashboards only — Settings says
  // it needs a bigger screen there (no chip row to reach). Task 109: narrower than 720 px Settings says to widen the
  // window. At 720 px the groups are the sidebar's sub-list, as on a wider screen, and the page never scrolls sideways.
  test('phone (480): Settings says it needs a bigger screen; 600: make the window at least 720 px wide; 720: the groups are the sidebar\'s, no chip row', async ({ page }) => {
    await page.setViewportSize({ width: 480, height: 844 });
    await page.goto('/settings/global');
    await expect(page.getByText('Settings needs a bigger screen.', { exact: false })).toBeVisible({ timeout: 10_000 });
    await expect(heading(page, 'Server')).toBeHidden();
    await expect(chips(page)).toBeHidden();

    await page.setViewportSize({ width: 600, height: 844 });
    await expect(page.getByTestId('needs-bigger-screen')).toContainText('To edit or open Settings, make this window at least 720 px wide.');
    await expect(heading(page, 'Server')).toBeHidden();
    await expect(chips(page)).toBeHidden();

    await page.setViewportSize({ width: 720, height: 844 });
    await open(page);
    await expect(chips(page)).toBeHidden();
    await expect(subList(page)).toBeVisible();
    await expect(subList(page).getByRole('link')).toHaveText(GROUPS.map((g) => g.label));
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    for (const g of [GROUPS[GROUPS.length - 1], GROUPS[0]]) {
      await subList(page).getByRole('link', { name: g.label, exact: true }).click();
      await expectHeadingShown(page, g.label);
      await expect(page).toHaveURL(new RegExp(`#${g.id}$`));
    }
  });
});

// Every setting is still editable and saved from the page (the regrouping kept per-key Save).
interface Def { key: string; value: string; type: string; chosen: boolean; min?: number; max?: number; enum?: string[]; zeroOff?: boolean; list?: { value: string }[] }
const entries = (d: Def) => (d.list ?? []).map((e) => e.value);
/** What a row holds, as the list says it: saved or not (chosen), its value, and a list's entries. */
const held = (d: Def) => ({ key: d.key, chosen: d.chosen, value: d.value, list: entries(d) });

test.describe('every global setting still saves', () => {
  // Each changed setting is put back exactly as it was: one nothing was saved for (not chosen) is reset to nothing
  // saved, as Reset to default does (a saved value, even the default's, would be "Changed (default …)" from then
  // on); a chosen one is saved at its value, a list as its list, the time zone as below.
  const restore: Array<[string, string | string[] | SettingWas]> = [];
  let before: Def[] = [];
  test.afterEach(async ({ page }) => {
    while (restore.length) {
      const [k, v] = restore.pop()!;
      if (typeof v === 'string') {
        await setSetting(page, k, v);
        continue;
      }
      if (!Array.isArray(v)) {
        await putSettingBack(page, v);
        continue;
      }
      // A list setting is saved as its whole list.
      const r = await page.request.put(`/api/settings/${k}`, {
        headers: { 'X-CSRF-Token': await getCsrfToken(page.context()), 'Content-Type': 'application/json' },
        data: JSON.stringify({ list: v }),
      });
      expect(r.ok(), `restore ${k}: ${r.status()} ${await r.text()}`).toBeTruthy();
    }
    // Every row is as it was: saved or not, its value and its entries.
    if (before.length) {
      const now: Def[] = (await (await page.request.get('/api/settings')).json()).settings;
      expect(now.map(held), 'every setting is put back as it was').toEqual(before.map(held));
      before = [];
    }
  });

  test('each setting can be changed and saved on the page', async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1280, height: 900 });
    const list: Def[] = (await (await page.request.get('/api/settings')).json()).settings;
    expect(list.length).toBeGreaterThan(0);
    before = list;
    await open(page);
    // Advanced is collapsed until opened.
    await page.getByRole('button', { name: 'Show the 4 advanced settings' }).click();
    const MB = 1048576;
    const elsewhere: string[] = [];
    for (const s of list) {
      const input = page.locator(`[id="setting-${s.key}"]`);
      const row = page.locator('.row', { has: input });
      if (SET_ELSEWHERE[s.key]) {
        // Not on Global settings at all; checked at its own place below.
        await expect(input, s.key).toHaveCount(0);
        elsewhere.push(s.key);
        continue;
      }
      await input.scrollIntoViewIfNeeded();
      let want: string;
      let wantStd: number | null = null;
      if (s.key === 'server.listen') {
        // The test server is started with --host 127.0.0.1, which decides: read-only, and it says why.
        await expect(input).toBeDisabled();
        await expect(row).toContainText('HOPS was started with --host 127.0.0.1');
        await expect(row.getByRole('button', { name: 'Save', exact: true })).toHaveCount(0);
        continue;
      }
      if (s.type === 'pem') {
        // The certificates are a list, and each must be a certificate: the refusal names which one, is said
        // under the control, and nothing is saved (Task 128). Discard puts the row back. (The Server row
        // above was saved first, so syslog is On and this row can be set.)
        await input.fill('not a certificate');
        await row.getByRole('button', { name: 'Add' }).click();
        await row.getByRole('button', { name: 'Save', exact: true }).click();
        await expect(row.locator('.field-error'), s.key).toContainText("Certificate 1: That isn't a certificate.");
        await row.getByRole('button', { name: 'Discard', exact: true }).click();
        const kept: Def[] = (await (await page.request.get('/api/settings')).json()).settings;
        expect(entries(kept.find((x) => x.key === s.key)!), s.key).toEqual(entries(s));
        continue;
      }
      let wantList: string[] | null = null;
      if (s.type === 'host') {
        // The syslog server: saving one turns syslog On, so it is this computer (nothing leaves it).
        want = s.value === '127.0.0.1' ? 'localhost' : '127.0.0.1';
        await input.fill(want);
      } else if (s.type === 'time_zone') {
        // The zone is chosen on the map, by its hour, never typed (Tasks 182-185; the row's value is a label):
        // choose an hour other than the saved zone's, and HOPS saves a zone of that hour. Put back as
        // "nothing saved" (the computer's) afterwards.
        wantStd = s.value && standardOffset(s.value) === 60 ? -300 : 60;
        await page.getByTestId('zone-map-hours').locator(`.hour[data-std="${wantStd}"]`).click();
        want = '';
      } else if (s.type === 'bool') {
        want = s.value === 'true' ? 'false' : 'true';
        await input.click();
      } else if (s.enum && s.enum.length) {
        want = s.enum.find((o) => o !== s.value)!;
        await input.selectOption(want);
      } else if (s.type === 'cidr_list') {
        want = '';
        wantList = [...entries(s), '10.99.0.0/16'];
        await input.fill('10.99.0.0/16');
        await row.getByRole('button', { name: 'Add' }).click();
      } else if (s.type === 'host_list') {
        want = '';
        wantList = [...entries(s), 'hops.example.lan'];
        await input.fill('hops.example.lan');
        await row.getByRole('button', { name: 'Add', exact: true }).click();
      } else if (s.key === 'status.dead_after_hours' || s.key === 'auth.session_lifetime_hours') {
        // Set in hours or days, stored in hours: 2 days → 48.
        want = s.value === '48' ? '72' : '48';
        await input.fill(String(Number(want) / 24));
        await page.locator(`[data-unit-for="${s.key}"]`).selectOption('days');
      } else if (s.zeroOff) {
        // 0 means off: a tick box. On → untick (saves 0); off → tick and give an amount of 3.
        if (Number(s.value) > 0) {
          want = '0';
          await input.uncheck();
        } else {
          want = '3';
          await input.check();
          if (s.type === 'duration_hours') await page.locator(`[data-unit-for="${s.key}"]`).selectOption('hours');
          await page.locator(`[id="setting-${s.key}-amount"]`).fill(want);
        }
      } else if (s.type === 'bytes') {
        const mb = Number(s.value) / MB === 1 ? 2 : 1;
        want = String(mb * MB);
        await input.fill(String(mb));
      } else {
        const min = s.min ?? 0;
        want = String(Number(s.value) === min ? min + 1 : min);
        if (s.key === 'server.port') want = String(Number(s.value) === 18999 ? 18998 : 18999);
        await input.fill(want);
      }
      // A time zone nobody saved goes back to "nothing saved" (the computer's), not to the computer's name.
      if (wantList) restore.push([s.key, entries(s)]);
      else if (s.type === 'time_zone') restore.push([s.key, (s as Def & { fromComputer?: boolean }).fromComputer ? '' : s.value]);
      else restore.push([s.key, { key: s.key, chosen: s.chosen, value: s.value }]);
      await row.getByRole('button', { name: 'Save', exact: true }).click();
      await expect(row.getByRole('button', { name: 'Save', exact: true }), s.key).toBeDisabled();
      const after: Def[] = (await (await page.request.get('/api/settings')).json()).settings;
      const saved = after.find((x) => x.key === s.key)!.value;
      if (wantList) {
        expect(entries(after.find((x) => x.key === s.key)!), s.key).toEqual(wantList);
      } else if (wantStd !== null) {
        expect(saved, s.key).not.toBe(s.value);
        expect(standardOffset(saved), `${s.key}: ${saved}`).toBe(wantStd);
      } else {
        expect(saved, s.key).toBe(want);
      }
    }
    // Each setting set elsewhere is there, at its own place.
    expect(elsewhere).toEqual(Object.keys(SET_ELSEWHERE));
    for (const key of elsewhere) {
      await page.goto(SET_ELSEWHERE[key].path);
      await expect(page.getByLabel(SET_ELSEWHERE[key].label, { exact: true }), key).toBeVisible();
    }
  });
});
