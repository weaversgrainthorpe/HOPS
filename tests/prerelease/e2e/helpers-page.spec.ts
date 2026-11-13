import { test, expect } from '@playwright/test';

// Settings › HOPS helpers in a real browser: the Manage menu by keyboard (Escape gives focus back to
// its button, tabbing out closes it) and Add a computer's steps (system chosen, the command, waiting,
// Cancel). The computers are this page's own (route mocks); the pairing code is a mock too, so
// nothing is ever paired or installed.
const pc = (id: string, name: string, online: boolean) => ({
	id, name, online, account: 'jo', os: 'linux', arch: 'amd64', version: '0.0.0-e2e', folder: '/home/jo/HOPS actions', link: 1,
	actionsAt: null, createdAt: new Date().toISOString(), lastSeen: new Date().toISOString(),
});

test('Settings › HOPS helpers: Manage by keyboard, and Add a computer step by step', async ({ page }) => {
	await page.route('**/api/helpers', (r) => (r.request().method() === 'GET' ? r.fulfill({ json: [pc('e2e01', 'menu-pc', true), pc('e2e02', 'other-pc', false)] }) : r.continue()));
	await page.route('**/api/helpers/*/actions', (r) =>
		r.fulfill({ json: { listing: { folder: '/home/jo/HOPS actions', actions: [{ name: 'backup', file: 'backup.sh' }], ignored: [] }, stale: false, at: null } }));
	await page.route('**/api/helpers/codes', (r) => r.fulfill({ json: { code: 'E2E0-E2E0-E2E0-E2E0', expiresAt: new Date(Date.now() + 3600_000).toISOString() } }));
	await page.goto('/settings/helpers');
	const card = page.getByRole('listitem', { name: 'menu-pc' });
	await expect(card.getByText('backup')).toBeVisible();
	await expect(page.getByRole('button', { name: /Refresh/ })).toHaveCount(0);

	const manage = card.getByRole('button', { name: /^Manage/ });
	await manage.focus();
	await page.keyboard.press('Enter');
	await expect(manage).toHaveAttribute('aria-expanded', 'true');
	await expect(card.getByRole('button', { name: /^Update the helper/ })).toBeFocused();
	await page.keyboard.press('Escape');
	await expect(manage).toHaveAttribute('aria-expanded', 'false');
	await expect(manage).toBeFocused();
	// Tabbing out of the open menu closes it.
	await page.keyboard.press('Enter');
	for (let i = 0; i < 4; i++) await page.keyboard.press('Tab');
	await expect(manage).toHaveAttribute('aria-expanded', 'false');
	// A job opens its panel.
	await manage.click();
	await card.getByRole('button', { name: /^Uninstall the helper from menu-pc/ }).click();
	await expect(card.getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeVisible();

	await page.getByRole('button', { name: 'Add a computer' }).click();
	await expect(page.locator('code[data-platform]')).toContainText('code=E2E0-E2E0-E2E0-E2E0');
	await expect(page.getByText('Waiting for the computer to connect…')).toBeVisible();
	await page.getByRole('button', { name: 'Windows' }).click();
	await expect(page.locator('code[data-platform="windows"]')).toContainText('install.ps1?code=E2E0-E2E0-E2E0-E2E0');
	await page.getByRole('button', { name: 'Cancel' }).click();
	await expect(page.locator('code[data-platform]')).toHaveCount(0);
});
