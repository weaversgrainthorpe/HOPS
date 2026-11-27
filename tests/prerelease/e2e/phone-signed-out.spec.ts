// Task 92: a touch phone (480 px and narrower, a finger pointer) shows dashboards only. A session there is
// signed out through the logout call, with one message saying why; Settings is one plain panel, and the
// sign-in dialog never opens. This phone has its own session (never the suite's shared one).
import { test, expect } from './fixtures';
import { closeContext } from '../helpers';
import { ADMIN_USERNAME, ADMIN_TEST_PASSWORD } from '../constants';

const SIGNED_OUT = "You've been signed out. On a phone, HOPS shows your dashboards. To change things, use a tablet or computer.";
const PANEL = 'Settings needs a bigger screen. Open HOPS on a tablet or computer to change things.';

test('a touch phone at 375 x 812 with a session: signed out with the message; /settings is the panel, with no sign-in', async ({ browser }) => {
  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL,
    serviceWorkers: 'block',
    storageState: { cookies: [], origins: [] },
    viewport: { width: 375, height: 812 },
    hasTouch: true,
    isMobile: true
  });
  try {
    const page = await ctx.newPage();
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    const login = await ctx.request.post('/api/auth/login', { data: { username: ADMIN_USERNAME, password: ADMIN_TEST_PASSWORD } });
    expect(login.ok(), await login.text()).toBe(true);
    expect((await (await ctx.request.get('/api/auth/check')).json()).authenticated, 'this phone has a session').toBe(true);

    await page.goto('/');
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    expect(await page.evaluate(() => matchMedia('(max-width: 480px) and (pointer: coarse)').matches), 'a touch phone').toBe(true);
    // Signed out, said once: the phone's words only, never the general message (the gear, /settings).
    await expect(page.getByText(SIGNED_OUT)).toHaveCount(1);
    await expect(page.locator('.toast').filter({ hasText: /signed out/i })).toHaveCount(1);
    await expect.poll(async () => (await (await ctx.request.get('/api/auth/check')).json()).authenticated, { message: 'HOPS ended the session' }).toBe(false);
    // The bar: no gear, pencil or Sign out; ☰ holds Text size, Theme, Help and About, as signed in (Task 193).
    const bar = page.locator('.navbar');
    await expect(bar.getByRole('link', { name: 'Settings' })).toHaveCount(0);
    await expect(bar.getByRole('button', { name: 'Enter edit mode' })).toHaveCount(0);
    await expect(bar.getByRole('button', { name: 'Sign out' })).toHaveCount(0);
    await bar.getByRole('button', { name: 'Menu', exact: true }).tap();
    const rows = await bar.getByRole('menu', { name: 'Menu' }).evaluate((m) =>
      [...m.children].map((el) => (el.getAttribute('role') === 'group' ? 'Text size' : (el.querySelector('.switcher-name')?.textContent ?? '').trim()))
    );
    expect(rows).toEqual(['Text size', 'Theme', 'Help', 'About HOPS']);
    // The title is the dashboard switcher, for everyone on a phone.
    await expect(bar.getByRole('button', { name: /switch dashboard$/ })).toBeVisible();

    // Settings: the panel, no sidebar, no page and no sign-in dialog; Back goes to a dashboard.
    await page.goto('/settings');
    await expect(page.getByText(PANEL)).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Settings sections' })).toHaveCount(0);
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);
    await page.getByRole('button', { name: 'Back to your dashboard' }).tap();
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    // A reload: no second message (nothing left to sign out).
    await page.reload();
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    await expect(page.getByText(SIGNED_OUT)).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    await closeContext(ctx);
  }
});

test('a touch phone with a session opening /settings straight away: one message, the phone one, and the panel', async ({ browser }) => {
  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL,
    serviceWorkers: 'block',
    storageState: { cookies: [], origins: [] },
    viewport: { width: 375, height: 812 },
    hasTouch: true,
    isMobile: true
  });
  try {
    const page = await ctx.newPage();
    const login = await ctx.request.post('/api/auth/login', { data: { username: ADMIN_USERNAME, password: ADMIN_TEST_PASSWORD } });
    expect(login.ok(), await login.text()).toBe(true);
    await page.goto('/settings/backups');
    await expect(page.getByText(PANEL)).toBeVisible();
    await expect(page.getByText(SIGNED_OUT)).toHaveCount(1);
    await expect.poll(async () => (await (await ctx.request.get('/api/auth/check')).json()).authenticated, { message: 'HOPS ended the session' }).toBe(false);
    // Give any read that was in flight time to answer: still exactly one "signed out" message.
    await page.waitForTimeout(1500);
    await expect(page.locator('.toast').filter({ hasText: /signed out/i })).toHaveCount(1);
    await expect(page.getByText(/sign in again/i)).toHaveCount(0);
    await expect(page.getByRole('navigation', { name: 'Settings sections' })).toHaveCount(0);
  } finally {
    await closeContext(ctx);
  }
});
