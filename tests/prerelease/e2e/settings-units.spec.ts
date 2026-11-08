import { test, expect } from '@playwright/test';
import { setSetting } from '../helpers';

// Fixed units are static text after the box ("hours", "seconds"), like the upload limits' "MB", not
// in the label; a setting where 0 means off is a tick box. "Failed sign-ins allowed per minute" is a
// plain count and keeps its label and bare box.
test('a fixed unit sits after its box, singular for 1, and the label no longer carries it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const KEY = 'http.read_timeout_seconds';
  const before = String((await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === KEY).value);
  try {
    await page.goto('/settings/global#server');
    const input = page.locator(`[id="setting-${KEY}"]`);
    const row = page.locator('.row', { has: input });
    await expect(row.locator('.label-text')).toContainText('Wait for a whole request');
    await expect(row.locator('.label-text')).not.toContainText('(seconds)');
    const unit = row.locator('.mb-unit');
    await expect(unit).toHaveText('seconds');
    const [ib, ub] = [await input.boundingBox(), await unit.boundingBox()];
    expect(ub!.x, 'the unit is after the box').toBeGreaterThanOrEqual(ib!.x + ib!.width - 1);
    expect(Math.abs(ub!.y + ub!.height / 2 - (ib!.y + ib!.height / 2)), 'on the same line').toBeLessThan(ib!.height / 2);
    await expect(input).toHaveAttribute('aria-describedby', await unit.getAttribute('id') ?? 'x');
    await expect(row.locator('.meta-defaults')).toContainText(/Default 60 seconds/);
    await input.fill('1');
    await expect(unit).toHaveText('second');

    // The plain count has no unit and its label as it was.
    const rate = page.locator('[id="setting-auth.login_rate_limit_per_min"]');
    const rateRow = page.locator('.row', { has: rate });
    await expect(rateRow.locator('.label-text')).toContainText('Failed sign-ins allowed per minute');
    await expect(rateRow.locator('.mb-unit')).toHaveCount(0);
  } finally {
    await setSetting(page, KEY, before);
  }
});

test('a 0-means-off setting is a tick box: untick saves 0, tick needs an amount over 0, reload keeps it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const KEY = 'backup.keep_days';
  const before = String((await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === KEY).value);
  const stored = async () =>
    (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === KEY).value;
  try {
    await setSetting(page, KEY, '0');
    await page.goto('/settings/global#server');
    const tick = page.locator(`[id="setting-${KEY}"]`);
    const amount = page.locator(`[id="setting-${KEY}-amount"]`);
    const row = page.locator('.row', { has: tick });
    const saveBtn = row.getByRole('button', { name: 'Save', exact: true });
    await expect(row).not.toContainText('0 = off');
    await expect(tick).not.toBeChecked();
    await expect(amount).toHaveCount(0);
    await expect(row.locator('.meta-defaults')).toContainText('Default Off');

    await tick.check();
    await expect(amount).toHaveValue('1');
    await expect(row.locator('.mb-unit')).toHaveText('day');
    await amount.fill('0');
    await saveBtn.click();
    await expect(row).toContainText('Must be at least 1');
    expect(await stored()).toBe('0');
    await amount.fill('30');
    await expect(row.locator('.mb-unit')).toHaveText('days');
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
