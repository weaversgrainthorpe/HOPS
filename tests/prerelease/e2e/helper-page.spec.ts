import { test, expect } from '@playwright/test';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { assertHelperPortsFree, startFakeHelper, type FakeHelper } from '../helpers/fakeHelper';

// "This computer's helper" (/helper) against the real dev HOPS helper (fakeHelper.ts):
// not found; Connect (Allow is automatic in the dev build) then the actions and the ignored
// files with their reasons; the HOPS actions folder deleted → its error, never an empty list;
// Disconnect → found, not connected. Signed out throughout: the page needs no sign-in.

const VERSION = JSON.parse(
  fs.readFileSync(path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../../frontend/package.json'), 'utf8'),
).version as string;

const LINUX_UA =
  'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';

test.use({ storageState: { cookies: [], origins: [] }, viewport: { width: 1280, height: 800 } });

test.describe.serial("This computer's helper", () => {
  let helper: FakeHelper | undefined;
  test.afterAll(async () => {
    await helper?.stop();
  });

  test('no helper running: not found, with the download for this computer', async ({ page }) => {
    await assertHelperPortsFree();
    await page.goto('/helper');
    await expect(page.getByRole('heading', { level: 1, name: "This computer's helper" })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Not found on this computer' })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("HOPS can't find the HOPS helper on this computer.")).toBeVisible();
    // The suite's browser is Playwright's "Desktop Chrome", which says Windows: the .exe and SmartScreen.
    const dl = page.getByRole('link', { name: `Download the HOPS helper ${VERSION} for Windows (x64)` });
    await expect(dl).toHaveAttribute(
      'href',
      `https://github.com/weaversgrainthorpe/HOPS/releases/download/v${VERSION}/hops-helper-${VERSION}-windows-amd64.exe`,
    );
    await expect(page.getByText('choose More info, then Run anyway.')).toBeVisible();
    // Signed out, and nothing asked for a password.
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);
    // The navbar links here for everyone.
    await expect(page.getByRole('link', { name: "This computer's helper" })).toHaveAttribute('href', '/helper');
  });

  test('not found on Linux: the one-line command to make the download runnable', async ({ browser }) => {
    const ctx = await browser.newContext({ userAgent: LINUX_UA, viewport: { width: 1280, height: 800 } });
    try {
      const page = await ctx.newPage();
      await page.goto('/helper');
      await expect(page.getByRole('heading', { name: 'Not found on this computer' })).toBeVisible({ timeout: 15_000 });
      await expect(page.getByRole('link', { name: `Download the HOPS helper ${VERSION} for Linux (x64)` })).toHaveAttribute(
        'href',
        `https://github.com/weaversgrainthorpe/HOPS/releases/download/v${VERSION}/hops-helper-${VERSION}-linux-amd64`,
      );
      await expect(page.getByTestId('linux-command')).toHaveText(
        `chmod +x ~/Downloads/hops-helper-${VERSION}-linux-amd64 && ~/Downloads/hops-helper-${VERSION}-linux-amd64`,
      );
      await expect(page.getByRole('button', { name: 'Copy' })).toBeVisible();
    } finally {
      await ctx.close();
    }
  });

  test('connect, list, folder gone, disconnect', async ({ page }) => {
    helper = await startFakeHelper({
      files: {
        'ok.sh': { content: '#!/bin/sh\necho ok\n', mode: 0o755 },
        'notes.txt': { content: 'not a script\n' },
      },
    });
    await page.goto('/helper');
    await expect(page.getByRole('heading', { name: 'Found: HOPS helper dev' })).toBeVisible({ timeout: 15_000 });

    await page.getByRole('button', { name: 'Connect' }).click();
    await expect(page.getByRole('heading', { name: 'Connected' })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId('helper-info')).toContainText(helper.folder);
    await expect(page.getByText('Scripts in this folder are yours: HOPS runs them and shows what they print, nothing more.')).toBeVisible();

    const actions = page.getByRole('list', { name: 'Actions' });
    await expect(actions.getByRole('listitem')).toHaveCount(1);
    await expect(actions).toContainText('ok');
    await expect(actions).toContainText('ok.sh');
    const ignored = page.getByRole('list', { name: 'Ignored files' });
    await expect(ignored).toContainText('notes.txt');
    await expect(ignored).toContainText('not a script type HOPS runs');
    // No Run or Try it button: what a script does is its author's business.
    await expect(page.getByRole('button', { name: /^(run|try it)/i })).toHaveCount(0);

    // The folder is deleted: the page says so, with the helper's reason.
    fs.rmSync(helper.folder, { recursive: true, force: true });
    await page.getByRole('button', { name: 'Refresh the list' }).click();
    const alert = page.getByRole('alert');
    await expect(alert).toContainText("The HOPS actions folder can't be read, so HOPS can't list its actions.");
    await expect(alert).toContainText(helper.folder);
    await expect(page.getByRole('list', { name: 'Actions' })).toHaveCount(0);

    await page.getByRole('button', { name: 'Disconnect' }).click();
    await expect(page.getByRole('heading', { name: 'Found: HOPS helper dev' })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole('button', { name: 'Connect' })).toBeVisible();
    await expect(page.getByRole('alert')).toHaveCount(0);
  });
});
