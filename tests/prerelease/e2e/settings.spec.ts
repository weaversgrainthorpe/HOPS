import { test, expect } from './fixtures';
import { getCsrfToken, setSetting, putSettingBack, type SettingWas } from '../helpers';

// Settings page round-trip. The bug class is "changing a setting on
// the UI saves something different to what's persisted (or doesn't
// save at all)." A settings panel touches: form binding, API write,
// validation feedback, runtime-vs-restart classification.

test('settings page loads and shows all expected groups', async ({ page }) => {
  await page.goto('/settings/global');
  // Page heading
  await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole('heading', { name: 'Global settings', level: 2 })).toBeVisible({ timeout: 10_000 });
  // The setting groups render once the settings have loaded.
  const groups = ['Server', 'Send logs to a syslog server', 'Sign-in & security', 'Look & motion', 'Time zone', 'Uploads', 'Editing', 'Status checks', 'Discovery', 'Backups', 'Advanced'];
  for (const g of groups) {
    await expect(page.getByRole('heading', { name: g, level: 3, exact: true })).toBeVisible({ timeout: 10_000 });
  }
  // In that order, with no "General" group.
  await expect(page.locator('section.group > h3')).toHaveText(groups);
  // Advanced (the four HTTP timeouts) is collapsed until opened.
  const toggle = page.getByRole('button', { name: 'Show the 4 advanced settings' });
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByLabel('Longest time for a browser to send', { exact: true })).toHaveCount(0);
  await toggle.click();
  await expect(page.getByLabel('Longest time for a browser to send', { exact: true })).toBeVisible();
  // One restart phrase everywhere; no key chips.
  await expect(page.locator('.lede .badge')).toHaveText('Applies after restart');
  await expect(page.locator('#server .badge', { hasText: 'Applies after restart' })).toHaveCount(2);
  await expect(page.locator('.meta-key')).toHaveCount(0);
  await expect(page.getByText('server.port', { exact: true })).toHaveCount(0);
});

test('a group link beside a setting changed but not saved: goes to the group, keeps the change and asks nothing', async ({ page }) => {
  await page.goto('/settings/global');
  const box = page.locator(`[data-setting="backup.count"]`).getByLabel('Number of backups kept', { exact: true });
  await box.fill('250');
  await page.getByRole('list', { name: 'Global settings groups' }).getByRole('link', { name: 'Editing', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/global#editing$/);
  await expect(page.getByRole('heading', { name: 'Editing', level: 3, exact: true })).toBeFocused();
  await expect(page.getByRole('dialog', { name: 'Unsaved changes' })).toHaveCount(0);
  await expect(box).toHaveValue('250');
  // Leaving the page still asks.
  await page.getByRole('link', { name: 'Icons', exact: true }).first().click();
  await expect(page.getByRole('dialog', { name: 'Unsaved changes' })).toBeVisible();
  await page.getByRole('button', { name: 'Stay', exact: true }).click();
  await expect(box).toHaveValue('250');
});

// The setting the second test changes, and its stored value to put back. Restored in afterEach
// (which runs even when the test fails midway): later specs share this server, and a raised
// login limit would hide api/boundaries' rate-limit check.
const KEY = 'auth.login_rate_limit_per_min';
let restoreTo: SettingWas | null = null;

test.afterEach(async ({ page }) => {
  if (restoreTo === null) return;
  const v = restoreTo;
  restoreTo = null;
  await putSettingBack(page, v);
});

test('updating a setting via API is reflected on the settings page', async ({ page, request }) => {
  // Pick a runtime-changeable setting that's safe to mutate — login rate limit.
  const newValue = 99;
  restoreTo = await setSetting(page, KEY, String(newValue));

  // Verify the GET reflects the change
  const list = await request.get('/api/settings');
  expect(list.ok()).toBeTruthy();
  const settings = await list.json();
  const item = (settings.settings || []).find((s: { key: string }) => s.key === KEY);
  expect(item).toBeDefined();
  expect(String(item.value)).toBe(String(newValue));

  // And the Settings page shows it.
  await page.goto('/settings/global');
  await expect(page.locator(`[id="setting-${KEY}"]`)).toHaveValue(String(newValue));
});

// The owner's own check, on a real HOPS: a setting nothing is saved for says "Default (…)"; change it and
// Save; Reset to default, then Save, and it says "Default (…)" again: stored as nothing saved, not as a copy
// of the default, and still so after a reload.
test.describe('Default (…) and Reset to default', () => {
  const COUNT = 'backup.count';

  // Nothing saved for the setting, before and after (Reset is the one call that stores that), whatever
  // the test did: later specs share this server.
  async function nothingSaved(page: import('@playwright/test').Page) {
    const r = await page.request.delete(`/api/settings/${COUNT}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) },
    });
    expect(r.ok(), `reset ${COUNT}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
  async function stored(page: import('@playwright/test').Page): Promise<{ value: string; chosen: boolean }> {
    const list = await (await page.request.get('/api/settings')).json();
    const item = (list.settings || []).find((s: { key: string }) => s.key === COUNT);
    expect(item, `setting ${COUNT} exists`).toBeDefined();
    return { value: String(item.value), chosen: item.chosen === true };
  }
  test.beforeEach(async ({ page }) => nothingSaved(page));
  test.afterEach(async ({ page }) => nothingSaved(page));

  test('Default (…) → change → Save → Reset to default → Save → Default (…) again, and after a reload', async ({ page }) => {
    await page.goto('/settings/global#backups');
    const row = page.locator(`[data-setting="${COUNT}"]`);
    const tag = page.getByTestId(`default-${COUNT}`);
    // The tag in the same place once the setting is changed or saved: it still says the default.
    const changed = row.locator('.label-text').getByTestId(`changed-${COUNT}`);
    const small = row.locator('.meta');
    const box = row.getByLabel('Number of backups kept', { exact: true });
    const save = row.getByRole('button', { name: 'Save', exact: true });
    const resetToDefault = row.getByRole('button', { name: 'Reset to default', exact: true });

    // Nothing saved: "Default (…)", the default in the box, and nothing to reset (dimmed, not removed).
    await expect(tag).toHaveText('Default (100 backups)');
    await expect(changed).toHaveCount(0);
    // The small print is the range alone, in every state.
    const range = (await small.innerText()).trim();
    expect(range).toMatch(/^Can be set from \d+ to [\d,]+ backups$/);
    await expect(box).toHaveValue('100');
    await expect(resetToDefault).toBeDisabled();
    expect(await stored(page)).toEqual({ value: '100', chosen: false });

    // Change it: the tag says "Changed", and still the default, before Save and after it.
    await box.fill('250');
    await expect(tag).toHaveCount(0);
    await expect(changed).toHaveText('Changed (default 100 backups)');
    await expect(small).toHaveText(range);
    await save.click();
    await expect(save).toBeDisabled();
    expect(await stored(page)).toEqual({ value: '250', chosen: true });
    await expect(changed).toHaveText('Changed (default 100 backups)');
    await page.reload();
    await expect(box).toHaveValue('250');
    await expect(tag).toHaveCount(0);
    await expect(changed).toHaveText('Changed (default 100 backups)');
    await expect(small).toHaveText(range);

    // Reset to default: the default shows in the row, and the row says it is not saved yet. Nothing is stored.
    // By keyboard: the button dims where it is, so the next Tab goes on to Discard in the same row (the
    // keyboard's place isn't lost).
    await resetToDefault.focus();
    await page.keyboard.press('Enter');
    await expect(box).toHaveValue('100');
    await page.keyboard.press('Tab');
    await expect(row.getByRole('button', { name: 'Discard', exact: true })).toBeFocused();
    await expect(page.getByTestId(`reset-pending-${COUNT}`)).toHaveText('Not saved yet. Click Save to go back to the default.');
    await expect(resetToDefault).toBeDisabled();
    expect(await stored(page)).toEqual({ value: '250', chosen: true });
    // Not saved yet, so 250 is still what is stored: the tag still says "Changed".
    await expect(changed).toHaveText('Changed (default 100 backups)');
    await expect(tag).toHaveCount(0);

    // Save: nothing is saved for the setting any more (not a copy of the default), and it says "Default (…)".
    await save.click();
    await expect(tag).toHaveText('Default (100 backups)');
    await expect(changed).toHaveCount(0);
    await expect(small).toHaveText(range);
    await expect(page.getByTestId(`reset-pending-${COUNT}`)).toHaveCount(0);
    expect(await stored(page)).toEqual({ value: '100', chosen: false });
    await page.reload();
    await expect(tag).toHaveText('Default (100 backups)');
    await expect(box).toHaveValue('100');
  });

  // Every group, in a real browser: each row says its default once, on the top line beside its name, as
  // "Default (…)" or "Changed (default …)"; never under the box, never twice, never not at all.
  test('every row on the page says its default once, in the tag beside its name', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 1000 });
    // One saved setting, so both tags are on the page.
    const csrf = await getCsrfToken(page.context());
    const put = await page.request.put(`/api/settings/${COUNT}`, { headers: { 'X-CSRF-Token': csrf }, data: { value: '250' } });
    expect(put.ok(), `save ${COUNT}: ${put.status()} ${await put.text()}`).toBeTruthy();
    await page.goto('/settings/global');
    await page.getByRole('button', { name: /^Show the \d+ advanced settings$/ }).click();
    // Your domain is set where it is used (Settings › Discovery › New scan), so it is not a row of this page.
    const ELSEWHERE = ['discovery.domain'];
    const all: { key: string; chosen?: boolean }[] = (await (await page.request.get('/api/settings')).json()).settings;
    const keys = all.map((s) => s.key).filter((k) => !ELSEWHERE.includes(k));
    // Which settings have a saved value is HOPS's to say (this test server's port is saved, and so is the one above).
    const savedKeys = new Set(all.filter((s) => s.chosen === true).map((s) => s.key));
    expect(savedKeys.has(COUNT)).toBe(true);
    expect(savedKeys.size).toBeLessThan(keys.length);
    expect(keys.length).toBeGreaterThan(30);
    await expect(page.locator(`.row[data-setting="${keys[keys.length - 1]}"], .row[data-setting="${keys[0]}"]`).first()).toBeVisible();
    const drawn = await page.locator('.row[data-setting]').evaluateAll((els) => els.map((e) => e.getAttribute('data-setting')!));
    expect([...drawn].sort(), 'every setting HOPS has is a row on the page').toEqual([...keys].sort());
    const seen: string[] = [];
    for (const key of keys) {
      const row = page.locator(`.row[data-setting="${key}"]`);
      const top = row.locator('.label-text');
      const tags = top.locator(`[data-testid="default-${key}"], [data-testid="changed-${key}"]`);
      await expect(tags, `${key}: one tag beside the name`).toHaveCount(1);
      const words = (await tags.innerText()).trim();
      expect(words, `${key}: the tag says the default`).toMatch(savedKeys.has(key) ? /^Changed \(default .+\)$/ : /^Default \(.+\)$/);
      if (key === COUNT) expect(words).toBe('Changed (default 100 backups)');
      // With the name, above the explanation: on the name's own line where both fit, else straight under it.
      const [nameBox, tagBox, descBox] = [await top.locator('label, span[id]').first().boundingBox(), await tags.boundingBox(), await row.locator('.desc').boundingBox()];
      expect(tagBox!.y + tagBox!.height, `${key}: the tag is above the explanation`).toBeLessThanOrEqual(descBox!.y + 1);
      if ((await top.locator('.name-why').count()) === 0) {
        expect(tagBox!.y - (nameBox!.y + nameBox!.height), `${key}: the tag is with the name`).toBeLessThan(16);
      } else {
        // A row that can't be changed for now says why after its name (owner, 2026-12-12), and its tags follow the
        // two as one run: each straight after (or under) what comes before it, the first after the name and why.
        const gaps = await top.evaluate((el) =>
          Array.from(el.querySelectorAll(':scope > .badge')).map((b) => {
            const prev = b.previousElementSibling!.getBoundingClientRect();
            return b.getBoundingClientRect().top - prev.bottom;
          })
        );
        expect(gaps.length, `${key}: has its tags`).toBeGreaterThan(0);
        for (const g of gaps) expect(g, `${key}: the tags follow the name and why as one run`).toBeLessThan(16);
      }
      const wrapped = tagBox!.y >= nameBox!.y + nameBox!.height - 1;
      // "Default" is said nowhere else in the row's own text: not in the small print, not in a note.
      const small = (await row.locator('.meta').innerText()).trim();
      expect(small, `${key}: the small print is the range alone`).toMatch(/^(Can be set from .+ to .+)?$/);
      const label = (await row.locator('.row-label').innerText()).replace(words, '');
      const desc = (await row.locator('.desc').innerText());
      // The one exception (owner 2026-12-04): a saved time zone's row says in plain view where its default would come
      // from, since "the computer HOPS runs on" doesn't fit in the tag.
      const zoneFrom = row.getByTestId('time-zone-default-from');
      const said = (await zoneFrom.count()) ? (await zoneFrom.innerText()).trim() : '';
      if (said) expect(said).toMatch(/^The default is (the time zone of the computer HOPS runs on|UTC, because HOPS couldn't read the time zone of the computer it runs on)\.$/);
      expect(label.replace(desc, '').replace(said, ''), `${key}: nothing else on the row says the default`).not.toMatch(/\bdefault\b/i);
      seen.push(`${key}: ${words}${wrapped ? ' (wrapped under the name at this width)' : ''}${small ? ` | ${small}` : ''}`);
    }
    console.log(`[defaults] ${seen.length} rows\n${seen.join('\n')}`);
  });
});
