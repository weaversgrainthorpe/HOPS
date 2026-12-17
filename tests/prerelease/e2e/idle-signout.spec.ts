import { test, expect } from './fixtures';
import { settingNow, putSettingBack } from '../helpers';

// Optional idle sign-out (auth.session_idle_hours): off by default. Off is a tick box (stored 0); ticked,
// an amount in hours or days (same selector as the dead-link threshold), stored in hours.
const KEY = 'auth.session_idle_hours';

test('idle sign-out: unticked (off) by default, tick it and save in days, untick to turn it off again', async ({ page }) => {
  // Put back afterwards exactly as it was (nothing saved stays nothing saved), even after the last step's save of 0.
  const before = await settingNow(page, KEY);
  try {
    await page.goto('/settings/global#sign-in-security');
    const tick = page.locator('#setting-auth\\.session_idle_hours');
    const amount = page.locator('#setting-auth\\.session_idle_hours-amount');
    const unit = page.locator(`[data-unit-for="${KEY}"]`);
    const row = page.locator('.row', { has: tick });
    const saveBtn = row.getByRole('button', { name: 'Save', exact: true });
    const stored = async () =>
      (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === KEY).value;
    await expect(row).toContainText('Sign out when unused for');
    await expect(row).not.toContainText('0 = off');
    await expect(tick).not.toBeChecked();
    await expect(amount).toHaveCount(0);
    await expect(unit).toHaveCount(0); // no amount, no unit: and never an "Off" unit choice

    await tick.check();
    await expect(amount, 'ticking it on offers 1 day').toHaveValue('1');
    await expect(unit, 'in days (24 hours)').toHaveValue('days');
    await expect(unit.locator('option')).toHaveText(['hours', 'days']);
    await unit.selectOption('days');
    await amount.fill('2');
    await saveBtn.click();
    await expect(saveBtn).toBeDisabled();
    expect(await stored()).toBe('48');

    await page.reload();
    await expect(tick).toBeChecked();
    await expect(amount).toHaveValue('2');
    await expect(unit).toHaveValue('days');

    // Ticked, the amount must be more than 0: refused on the row, nothing saved.
    await amount.fill('0');
    await saveBtn.click();
    await expect(row).toContainText('Must be at least');
    expect(await stored()).toBe('48');

    await tick.uncheck();
    await expect(amount).toHaveCount(0);
    await saveBtn.click();
    await expect(saveBtn).toBeDisabled();
    expect(await stored()).toBe('0');
    await page.reload();
    await expect(tick).not.toBeChecked();
  } finally {
    await putSettingBack(page, before);
  }
});
