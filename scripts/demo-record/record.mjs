// HOPS demo video: a walk of 45 s or less through 3.2 on the shipped Sample, recorded as WebM.
// Run by run.sh against a throwaway instance:  node record.mjs <base-url> <out-dir>
import { chromium } from 'playwright';
import fs from 'node:fs/promises';
import path from 'node:path';
import { signIn, beat, CURSOR_SCRIPT, pointer, noOutsideLookups, SHOW_SCROLLBARS } from './lib.mjs';

const [BASE, OUTDIR] = process.argv.slice(2);
if (!BASE || !OUTDIR) { console.error('Usage: node record.mjs <base-url> <out-dir>'); process.exit(2); }
const VIEWPORT = { width: 1280, height: 720 };

await fs.rm(OUTDIR, { recursive: true, force: true });
await fs.mkdir(OUTDIR, { recursive: true });
const storageState = await signIn(BASE);

const browser = await chromium.launch({ headless: true, ignoreDefaultArgs: SHOW_SCROLLBARS });
const context = await browser.newContext({
  viewport: VIEWPORT, storageState, colorScheme: 'dark',
  recordVideo: { dir: OUTDIR, size: VIEWPORT }
});
await noOutsideLookups(context);
await context.addInitScript(CURSOR_SCRIPT);
const page = await context.newPage();
const began = Date.now();
const p = pointer(page);
const node = (id) => page.locator(`[data-node-id="${id}"]`).first();
const tileNamed = (name) => page.locator('[data-node-id]').filter({ has: page.getByText(name, { exact: true }) }).first();

try {
  // 1. The Sample: tabs, folders, a background.
  await page.goto(BASE + '/sample-3-2');
  await node('s32-search').waitFor();
  await page.mouse.move(640, 360);
  await beat(300);
  // The clip starts here, not on the blank page before HOPS has drawn: convert.mjs cuts what comes before.
  await fs.writeFile(path.join(OUTDIR, 'start.txt'), String((Date.now() - began) / 1000));
  await beat(850);

  // 2. A folder inside a folder opens where it sits; its name closes it again.
  await p.click(page.getByRole('tab', { name: 'Folders' }), 300);
  await beat(500);
  await p.click(node('s32-nest-lab'), 400);
  await beat(1200);
  await p.click(node('s32-nest-lab').getByText('Lab', { exact: true }).first(), 400);
  await beat(450);

  // 3. The Homelab tab.
  await p.click(page.getByRole('tab', { name: 'Homelab' }), 300);
  await beat(500);

  // 4. Edit mode: tick a few tiles and see the selection bar, then drag one tile onto another
  // to make a folder.
  await p.click(page.getByRole('button', { name: 'Enter edit mode' }), 300);
  await beat(450);
  for (const name of ['Proxmox', 'Portainer', 'Vaultwarden']) {
    await p.moveTo(tileNamed(name), 250);
    await tileNamed(name).click({ modifiers: ['Control'] });
    await beat(350);
  }
  await beat(550);
  await page.keyboard.press('Escape');
  await beat(350);
  await p.drag(tileNamed('Portainer'), tileNamed('Proxmox'), { settle: 900 });
  const folderDlg = page.getByRole('dialog');
  await folderDlg.locator('#folder-name').waitFor({ timeout: 8000 });
  await beat(300);
  await p.type(folderDlg.locator('#folder-name'), 'Servers');
  await beat(300);
  await p.click(folderDlg.getByRole('button', { name: /^Save/ }), 300);
  await folderDlg.waitFor({ state: 'detached' });
  await beat(400);

  // 5. Add a tile: name, address, away address, icon.
  await p.click(page.getByRole('button', { name: 'Add tile' }), 300);
  const dlg = page.getByRole('dialog');
  await dlg.locator('input#name').waitFor();
  await beat(400);
  await p.type(dlg.locator('input#name'), 'NAS');
  // Reserved .invalid names, and the lookup is answered in the browser (noOutsideLookups):
  // nothing leaves this machine.
  await p.type(dlg.locator('input#away-url'), 'https://nas.away.invalid', 5);
  await p.type(dlg.locator('input#url'), 'http://nas.home.invalid:5000', 5);
  await beat(350);
  await p.click(dlg.getByRole('button', { name: /(Edit icon|Choose an icon)$/ }).first(), 300);
  const iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
  const iconName = iconDlg.locator('input').first();
  await iconName.waitFor();
  await p.type(iconName, 'truenas', 50);
  const pick = iconDlg.getByRole('option', { name: /^truenas/i }).first();
  await pick.waitFor({ timeout: 5000 });
  await beat(500);
  await p.click(pick, 400);
  await beat(500);
  // The icon editor's Save hands the choice over (its Cancel and × throw it away).
  await p.click(iconDlg.getByRole('button', { name: 'Save', exact: true }), 300);
  await iconDlg.waitFor({ state: 'detached' });
  await beat(300);
  await p.click(dlg.getByRole('button', { name: /^(Create|Save)$/ }), 300);
  await beat(450);

  // 6. Save the dashboard and leave edit mode.
  await p.click(page.getByRole('button', { name: 'Save', exact: true }), 400);
  await beat(500);
  await p.click(page.getByRole('button', { name: 'Exit edit mode' }), 300);
  await beat(450);

  // 7. Home / Away: the button appears once a tile has an away address.
  const away = page.getByRole('button', { name: /Switch to Away/ });
  await p.click(away, 400);
  await beat(500);
  await p.moveTo(tileNamed('NAS'), 900);

} catch (e) {
  await page.screenshot({ path: path.join(OUTDIR, 'failed.png') });
  console.error('Recording failed (see failed.png):', e.message);
  await context.close();
  await browser.close();
  process.exit(1);
}

const video = page.video();
await context.close();
await browser.close();
await fs.rename(await video.path(), path.join(OUTDIR, 'demo.webm'));
console.log('▸ recorded', path.join(OUTDIR, 'demo.webm'));
