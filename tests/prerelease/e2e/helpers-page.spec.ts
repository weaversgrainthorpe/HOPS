import { test, expect } from './fixtures';

// Settings › HOPS helpers in a real browser: the Manage menu by keyboard (Escape gives focus back to
// its button, tabbing out closes it) and Add a computer's steps (system chosen, the command, waiting,
// Cancel). The computers are this page's own (route mocks); the pairing code is a mock too, so
// nothing is ever paired or installed.
const pc = (id: string, name: string, online: boolean) => ({
	id, name, online, account: 'jo', os: 'linux', arch: 'amd64', version: '0.0.0-e2e', link: 1,
	factsAt: new Date().toISOString(), factsShortened: { os: false, arch: false, version: false, account: false },
	createdAt: new Date().toISOString(), lastSeen: new Date().toISOString(),
});

test('Settings › HOPS helpers: Manage by keyboard, and Add a computer step by step', async ({ page }) => {
	// The listed computers; one more once the command has been "run" (below).
	const listed = [pc('e2e01', 'menu-pc', true), pc('e2e02', 'other-pc', false)];
	await page.route('**/api/helpers', (r) => (r.request().method() === 'GET' ? r.fulfill({ json: listed }) : r.continue()));
	// Each computer's scripts, asked live: its own folder (new-pc's account is sam).
	await page.route('**/api/helpers/*/actions', (r) => {
		const folder = r.request().url().includes('/e2e03/') ? '/home/sam/HOPS actions' : '/home/jo/HOPS actions';
		return r.fulfill({ json: { listing: { folder, actions: [{ name: 'backup', file: 'backup.sh' }], ignored: [] }, at: new Date().toISOString() } });
	});
	await page.route('**/api/helpers/codes', (r) => r.fulfill({ json: { code: 'E2E0-E2E0-E2E0-E2E0', expiresAt: new Date(Date.now() + 3600_000).toISOString(), mintedAt: new Date().toISOString() } }));
	await page.goto('/settings/helpers');
	const menuPc = page.getByRole('listitem', { name: 'menu-pc' });
	await expect(menuPc.getByText('backup')).toBeVisible();
	await expect(menuPc.getByTestId('scripts')).toContainText(/1 script in \/home\/jo\/HOPS actions, as of /);
	await expect(menuPc.locator('.facts')).toContainText('as of its last hello, ');
	// The computers update by themselves; only a computer's scripts have a Refresh.
	await expect(page.getByRole('button', { name: 'Refresh', exact: true })).toHaveCount(0);
	await expect(menuPc.getByRole('button', { name: 'Refresh the scripts on menu-pc' })).toBeVisible();

	const manage = menuPc.getByRole('button', { name: /^Manage/ });
	await manage.focus();
	await page.keyboard.press('Enter');
	await expect(manage).toHaveAttribute('aria-expanded', 'true');
	await expect(menuPc.getByRole('menuitem', { name: /^Update the helper/ })).toBeFocused();
	await page.keyboard.press('Escape');
	await expect(manage).toHaveAttribute('aria-expanded', 'false');
	await expect(manage).toBeFocused();
	// Tabbing out of the open menu closes it.
	await page.keyboard.press('Enter');
	for (let i = 0; i < 4; i++) await page.keyboard.press('Tab');
	await expect(manage).toHaveAttribute('aria-expanded', 'false');
	// A job opens its panel.
	await manage.click();
	await menuPc.getByRole('menuitem', { name: /^Uninstall the helper from menu-pc/ }).click();
	await expect(menuPc.getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeVisible();
	// Its × is at the panel's top right, as on every other panel (Task 5.B1b, S6).
	const panel = (await menuPc.locator('.panel').boundingBox())!;
	const close = (await menuPc.locator('.panel').getByRole('button', { name: 'Close', exact: true }).boundingBox())!;
	expect(panel.x + panel.width - (close.x + close.width), 'from the right edge').toBeLessThan(16);
	expect(close.y - panel.y, 'from the top edge').toBeLessThan(16);

	await page.getByRole('button', { name: 'Add a computer' }).click();
	await expect(page.locator('code[data-platform]')).toContainText('code=E2E0-E2E0-E2E0-E2E0');
	await expect(page.getByText('Waiting for the computer to connect…')).toBeVisible();
	await page.getByRole('button', { name: 'Windows' }).click();
	await expect(page.locator('code[data-platform="windows"]')).toContainText('install.ps1?code=E2E0-E2E0-E2E0-E2E0');
	await page.getByRole('button', { name: 'Cancel' }).click();
	await expect(page.locator('code[data-platform]')).toHaveCount(0);

	// A computer connects: the confirmation is on its own entry in Your computers (highlighted, with
	// Next and the buttons), and Add a computer folds back to its button.
	await page.getByRole('button', { name: 'Add a computer' }).click();
	await expect(page.getByText('Waiting for the computer to connect…')).toBeVisible();
	listed.push({ ...pc('e2e03', 'new-pc', true), account: 'sam' });
	const newPc = page.getByRole('listitem', { name: 'new-pc' });
	const note = newPc.getByTestId('just-connected');
	await expect(note).toContainText('"new-pc" is connected. Scripts run there as sam.', { timeout: 15_000 });
	// Its × is at the note's top right, in line with its first line (Task 9.98).
	const noteBox = (await note.boundingBox())!;
	const first = (await note.locator('.okmsg').boundingBox())!;
	const noteClose = (await note.getByRole('button', { name: 'Close', exact: true }).boundingBox())!;
	expect(Math.abs(noteBox.x + noteBox.width - (noteClose.x + noteClose.width)), 'from the right edge').toBeLessThan(16);
	expect(Math.abs(noteClose.y + noteClose.height / 2 - (first.y + first.height / 2)), 'beside the first line').toBeLessThan(16);
	expect(first.x + first.width, 'the first line stops before the ×').toBeLessThanOrEqual(noteClose.x + 1);
	await expect(note).toContainText('Next: put your scripts in /home/sam/HOPS actions on "new-pc".');
	await expect(newPc).toHaveClass(/just-connected/);
	await expect(note).toBeInViewport();
	await expect(page.locator('code[data-platform]')).toHaveCount(0);
	await expect(page.getByText('Command used.')).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Add a computer' })).toBeVisible();
	await note.getByRole('button', { name: 'Close', exact: true }).click();
	await expect(page.getByTestId('just-connected')).toHaveCount(0);
});
