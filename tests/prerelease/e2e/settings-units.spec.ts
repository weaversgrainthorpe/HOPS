import { test, expect } from './fixtures';
import { setSetting } from '../helpers';

// Fixed units are static text after the box ("seconds", "sign-ins"), like the upload limits' "MB", not
// in the label; big values in a bigger unit ("1 minute"); a setting where 0 means off is a tick box.
// Counts have a unit too.
test('a fixed unit sits after its box, singular for 1, and the label no longer carries it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const KEY = 'http.read_timeout_seconds';
  const before = String((await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === KEY).value);
  try {
    // In Advanced: a deep link to it opens it.
    await page.goto('/settings/global#advanced');
    const input = page.locator(`[id="setting-${KEY}"]`);
    const row = page.locator('.row', { has: input });
    await expect(row.locator('.label-text')).toContainText('Longest time for a browser to send');
    await expect(row.locator('.label-text')).not.toContainText('(seconds)');
    const unit = row.locator('.setting-unit');
    await expect(unit).toHaveText('seconds');
    const [ib, ub] = [await input.boundingBox(), await unit.boundingBox()];
    expect(ub!.x, 'the unit is after the box').toBeGreaterThanOrEqual(ib!.x + ib!.width - 1);
    expect(Math.abs(ub!.y + ub!.height / 2 - (ib!.y + ib!.height / 2)), 'on the same line').toBeLessThan(ib!.height / 2);
    await expect(input).toHaveAttribute('aria-describedby', await unit.getAttribute('id') ?? 'x');
    // Nothing is saved for it: the tag beside the name says the default; the small print says only the range.
    await expect(row.getByTestId(`default-${KEY}`)).toHaveText('Default (1 minute)');
    await expect(row.locator('.meta')).toHaveText('Can be set from 1 second up to 1 hour');
    await input.fill('1');
    await expect(unit).toHaveText('second');
    // Changed: the tag in the same place says so and still the default; the small print is still the range alone.
    await expect(row.getByTestId(`default-${KEY}`)).toHaveCount(0);
    await expect(row.locator('.label-text').getByTestId(`changed-${KEY}`)).toHaveText('Changed (default 1 minute)');
    await expect(row.locator('.meta')).toHaveText('Can be set from 1 second up to 1 hour');

    // A count has its unit too.
    const rate = page.locator('[id="setting-auth.login_rate_limit_per_min"]');
    const rateRow = page.locator('.row', { has: rate });
    await expect(rateRow.locator('.label-text')).toContainText('Failed sign-ins allowed per minute');
    await expect(rateRow.locator('.setting-unit')).toHaveText('sign-ins');
  } finally {
    await setSetting(page, KEY, before);
  }
});

test('a 0-means-off setting is a tick box: untick saves 0, tick needs an amount over 0, reload keeps it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  // Task 172: the backup days setting is gone; Leave edit mode after is the 0-means-off setting with a fixed unit.
  const KEY = 'editmode.idle_timeout_minutes';
  const before = String((await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === KEY).value);
  const stored = async () =>
    (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === KEY).value;
  try {
    await setSetting(page, KEY, '0');
    await page.goto('/settings/global#editing');
    const tick = page.locator(`[id="setting-${KEY}"]`);
    const amount = page.locator(`[id="setting-${KEY}-amount"]`);
    const row = page.locator('.row', { has: tick });
    const saveBtn = row.getByRole('button', { name: 'Save', exact: true });
    await expect(row).not.toContainText('0 = off');
    await expect(tick).not.toBeChecked();
    await expect(amount).toHaveCount(0);
    await expect(row.locator('.label-text').getByTestId(`changed-${KEY}`)).toHaveText('Changed (default 15 minutes)');
    await expect(row.locator('.meta')).not.toContainText('Default');

    await tick.check();
    await expect(amount).toHaveValue('15');
    await expect(row.locator('.setting-unit')).toHaveText('minutes');
    await amount.fill('0');
    await saveBtn.click();
    await expect(row).toContainText('Must be at least 1');
    expect(await stored()).toBe('0');
    await amount.fill('30');
    await expect(row.locator('.setting-unit')).toHaveText('minutes');
    await saveBtn.click();
    await expect(saveBtn).toBeDisabled();
    expect(await stored()).toBe('30');

    await page.reload();
    await expect(tick).toBeChecked();
    await expect(amount).toHaveValue('30');

    await tick.uncheck();
    await saveBtn.click();
    await expect(saveBtn).toBeDisabled();
    expect(await stored()).toBe('0');
    await page.reload();
    await expect(tick).not.toBeChecked();
  } finally {
    await setSetting(page, KEY, before);
  }
});
