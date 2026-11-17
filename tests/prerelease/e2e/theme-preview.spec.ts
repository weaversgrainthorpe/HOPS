import { test, expect, type Page } from './fixtures';

// Theme settings previews as you click (owner, 2026-11-17): a preset clicked recolours the page at once,
// and Cancel puts back exactly what was there; nothing is stored until Save.

const pageBg = (page: Page) => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
const storedPreset = (page: Page) => page.evaluate(() => localStorage.getItem('hops_theme_preset'));

test('Theme settings: the page background changes as a preset is clicked, and goes back on Cancel', async ({ page }) => {
  await page.goto('/');
  const before = await pageBg(page);
  const presetBefore = await storedPreset(page);
  await page.getByRole('button', { name: 'Theme settings' }).click();
  const dlg = page.getByRole('dialog', { name: 'Theme settings' });
  await expect(dlg).toBeVisible();
  // A preset with a different page colour from the one in force.
  const next = presetBefore === 'forest' ? /Ocean/ : /Forest/;
  await dlg.getByRole('radio', { name: next }).click();
  await expect.poll(() => pageBg(page), 'the page shows the clicked preset at once').not.toBe(before);
  expect(await storedPreset(page), 'nothing is stored until Save').toBe(presetBefore);
  await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(dlg).toHaveCount(0);
  await expect.poll(() => pageBg(page), 'Cancel puts back what was there').toBe(before);
  expect(await storedPreset(page)).toBe(presetBefore);
});
