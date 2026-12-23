// "HOPS didn't open": the page HOPS shows by a name it doesn't know, and the sign-in on it that adds the name.
// In a real browser: a wrong password says so on the page's own address (never the form's), a reload asks for the
// page and never sends the password again, and the right password adds the name and opens HOPS by it, signed in.
import { chromium } from '@playwright/test';
import type { Page } from '@playwright/test';
import { test, expect } from './fixtures';
import { putSettingBack, settingNow } from '../helpers';
import { ADMIN_TEST_PASSWORD } from '../constants';

const NAME = 'hops.example.test';
const OTHER_NAMES = 'server.other_names';

/** The names in Other names for HOPS now, as the settings answer lists them. */
async function otherNames(page: Page): Promise<string[]> {
  const r = await page.request.get('/api/settings');
  expect(r.ok(), await r.text()).toBe(true);
  const item = (await r.json()).settings.find((s: { key: string }) => s.key === OTHER_NAMES);
  expect(item, 'Other names for HOPS is a setting').toBeDefined();
  return (item.list ?? []).map((e: { value: string }) => e.value);
}

test('a wrong password on the page for an unknown name says so there, and the right one adds the name', async ({ page }) => {
  const own = new URL(test.info().project.use.baseURL!);
  const home = `http://${NAME}:${own.port}/`;
  const asked = `${home}some/page?tab=two`;
  const was = await settingNow(page, OTHER_NAMES);
  expect(await otherNames(page), 'no names yet, so putting the setting back leaves none').toEqual([]);
  // A browser of its own, for which the name is this computer (as a name server or hosts file would say).
  const browser = await chromium.launch({ args: [`--host-resolver-rules=MAP ${NAME} 127.0.0.1`] });
  try {
    const ctx = await browser.newContext({ serviceWorkers: 'block' });
    const p = await ctx.newPage();
    const posts: string[] = [];
    p.on('request', (r) => {
      if (r.method() === 'POST') posts.push(new URL(r.url()).pathname);
    });
    const refused = p.getByRole('heading', { level: 1, name: "HOPS didn't open" });
    const password = p.getByLabel('Password');
    const problem = p.getByRole('alert');
    const add = p.getByRole('button', { name: `Add ${NAME} and open HOPS` });

    expect((await p.goto(asked))?.status(), 'turned away').toBe(421);
    await expect(refused).toBeVisible();
    await expect(problem).toHaveCount(0);

    // A wrong password, twice (the second from the page the first came back to).
    for (const wrong of ['not-the-password', 'still-not-it']) {
      await password.fill(wrong);
      await add.click();
      await expect(problem).toHaveText("That password is wrong, so you aren't signed in. Check it and try again.");
      await expect(refused).toBeVisible();
      expect(p.url(), "the page's own address, not the form's").toBe(asked);
      await expect(password).toHaveValue('');
      expect(await otherNames(page), 'nothing was added').toEqual([]);
    }
    expect(posts).toEqual(['/api/auth/add-name', '/api/auth/add-name']);

    // A reload asks for the page: nothing is posted, and the message, already read, is gone.
    await p.reload();
    await expect(refused).toBeVisible();
    await expect(problem).toHaveCount(0);
    expect(p.url()).toBe(asked);
    expect(posts, 'a reload never sends the password again').toHaveLength(2);

    // The right one.
    await password.fill(ADMIN_TEST_PASSWORD);
    await add.click();
    await expect(p.locator('.navbar').getByRole('button', { name: 'Sign out' })).toBeVisible();
    expect(new URL(p.url()).host, 'HOPS is open by the name').toBe(new URL(home).host);
    expect(await otherNames(page), 'the name is in Other names for HOPS').toEqual([NAME]);
    expect((await p.goto(home))?.status(), 'and HOPS opens by it from now on').toBe(200);
  } finally {
    await browser.close();
    await putSettingBack(page, was);
    expect(await otherNames(page), 'the name is taken back out').toEqual([]);
  }
});
