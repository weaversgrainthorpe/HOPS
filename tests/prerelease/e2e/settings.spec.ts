import { test, expect } from './fixtures';
import { getCsrfToken, setSetting } from '../helpers';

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

// The setting the second test changes, and its stored value to put back. Restored in afterEach
// (which runs even when the test fails midway): later specs share this server, and a raised
// login limit would hide api/boundaries' rate-limit check.
const KEY = 'auth.login_rate_limit_per_min';
let restoreTo: string | null = null;

test.afterEach(async ({ page }) => {
  if (restoreTo === null) return;
  const v = restoreTo;
  restoreTo = null;
  await setSetting(page, KEY, v);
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
    const box = row.getByLabel('Number of backups kept', { exact: true });
    const save = row.getByRole('button', { name: 'Save', exact: true });
    const resetToDefault = row.getByRole('button', { name: 'Reset to default', exact: true });

    // Nothing saved: "Default (…)", the default in the box, and nothing to reset (dimmed, not removed).
    await expect(tag).toHaveText('Default (100 backups)');
    await expect(box).toHaveValue('100');
    await expect(resetToDefault).toBeDisabled();
    expect(await stored(page)).toEqual({ value: '100', chosen: false });

    // Change it and Save: the value is stored as the admin's own, and the tag goes.
    await box.fill('250');
    await expect(tag).toHaveCount(0);
    await save.click();
    await expect(save).toBeDisabled();
    expect(await stored(page)).toEqual({ value: '250', chosen: true });
    await page.reload();
    await expect(box).toHaveValue('250');
    await expect(tag).toHaveCount(0);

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

    // Save: nothing is saved for the setting any more (not a copy of the default), and it says "Default (…)".
    await save.click();
    await expect(tag).toHaveText('Default (100 backups)');
    await expect(page.getByTestId(`reset-pending-${COUNT}`)).toHaveCount(0);
    expect(await stored(page)).toEqual({ value: '100', chosen: false });
    await page.reload();
    await expect(tag).toHaveText('Default (100 backups)');
    await expect(box).toHaveValue('100');
  });
});
