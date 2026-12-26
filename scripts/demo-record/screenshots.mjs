// README / Pages screenshots of the shipped Sample, from a throwaway instance.
// Run by run.sh:  node screenshots.mjs <base-url> <out-dir>
// Nothing here starts a discovery scan: the instance never probes the network.
import { chromium } from 'playwright';
import fs from 'node:fs/promises';
import path from 'node:path';
import { signIn, addName, beat, noOutsideLookups, SHOW_SCROLLBARS } from './lib.mjs';

const [RAW_BASE, OUT] = process.argv.slice(2);
if (!RAW_BASE || !OUT) { console.error('Usage: node screenshots.mjs <base-url> <out-dir>'); process.exit(2); }
// Shown in the QR dialog: a friendly example name, mapped to the throwaway instance.
const NAME = 'hops.example.lan';
const BASE = RAW_BASE.replace('127.0.0.1', NAME);
const RESOLVE = `--host-resolver-rules=MAP ${NAME} 127.0.0.1`;
await fs.mkdir(OUT, { recursive: true });
await signIn(RAW_BASE);
await addName(BASE, NAME, [RESOLVE]);
const storageState = await signIn(BASE, [RESOLVE]);
const browser = await chromium.launch({ headless: true, ignoreDefaultArgs: SHOW_SCROLLBARS, args: [RESOLVE] });

async function shoot(name, { width = 1600, height = 900, mobile = false, signedIn = true } = {}, act) {
  const context = await browser.newContext({
    viewport: { width, height }, deviceScaleFactor: mobile ? 2 : 1, isMobile: mobile, hasTouch: mobile,
    storageState: signedIn ? storageState : undefined, colorScheme: 'dark'
  });
  await noOutsideLookups(context);
  const page = await context.newPage();
  try {
    const target = await act(page);
    await beat(900);
    const file = path.join(OUT, name);
    if (target) await target.screenshot({ path: file });
    else await page.screenshot({ path: file });
    console.log('▸', name);
  } catch (e) {
    await page.screenshot({ path: path.join(OUT, `failed-${name}`) });
    throw new Error(`${name}: ${e.message}`);
  } finally {
    await context.close();
  }
}

// Each shot is its own browser, and only one browser edits a dashboard at a time: take over
// the edit an earlier shot left open (it is this same throwaway instance's own session).
async function enterEdit(page) {
  await page.getByRole('button', { name: 'Enter edit mode' }).click();
  const exit = page.getByRole('button', { name: 'Exit edit mode' });
  const takeOver = page.getByRole('button', { name: 'Take over editing' }).first();
  await Promise.race([exit.waitFor(), takeOver.waitFor()]);
  if (await takeOver.isVisible()) {
    await takeOver.click();
    await page.getByRole('dialog', { name: /Take over editing/ }).getByRole('button', { name: 'Take over editing' }).click();
    await exit.waitFor();
  }
  await beat(800);
}

const tileNamed = (page, name) => page.locator('[data-node-id]').filter({ has: page.getByText(name, { exact: true }) }).first();

const sample = async (page, tab) => {
  await page.goto(BASE + '/sample-3-2');
  await page.locator('[data-node-id="s32-search"]').first().waitFor();
  if (tab) {
    await page.getByRole('tab', { name: new RegExp(tab) }).click();
    await beat(600);
  }
};

try {
  await shoot('dashboard-hero.png', { width: 1920, height: 1080 }, (page) => sample(page));
  await shoot('folders.png', { width: 1600, height: 1190 }, async (page) => {
    // Every Look at the top; below them, a folder inside a folder, open where it sits.
    await sample(page, 'Folders');
    await page.locator('[data-node-id="s32-nest-lab"]').first().click();
    await beat(1800);
    await page.mouse.move(5, 700);
  });
  await shoot('edit-mode.png', { width: 1920, height: 1080 }, async (page) => {
    // The Homelab tab, with its Monitoring folder minimised (an unsaved change in the draft) and its
    // three tiles outside any folder ticked.
    await sample(page, 'Homelab');
    await enterEdit(page);
    await page.getByRole('button', { name: 'Minimise Monitoring' }).first().click();
    await beat(900);
    await tileNamed(page, 'Proxmox').click({ modifiers: ['Control'] });
    await tileNamed(page, 'Portainer').click({ modifiers: ['Control'] });
    await tileNamed(page, 'Vaultwarden').click({ modifiers: ['Control'] });
    await page.getByRole('toolbar', { name: 'Ticked items' }).getByText('3 ticked').waitFor();
    await page.mouse.move(960, 1000);
    await page.mouse.move(800, 600);
  });
  await shoot('edit-tile.png', { width: 1280, height: 1000 }, async (page) => {
    await sample(page);
    await enterEdit(page);
    await page.getByRole('button', { name: 'Add tile' }).click();
    const dlg = page.getByRole('dialog');
    await dlg.locator('input#name').fill('NAS');
    await dlg.locator('input#description').fill('Files and photos').catch(() => {}); // nsf: allow In the demo recorder, the description box is optional in this shot.
    await dlg.locator('input#away-url').fill('https://nas.away.invalid');
    // Filled last and left focused, so no lookup starts (one would be answered in the browser by
    // noOutsideLookups anyway): reserved .invalid names, and nothing leaves this machine.
    await dlg.locator('input#url').fill('http://nas.home.invalid:5000');
    return dlg.locator('.modal, [class*="modal"]').first().or(dlg).first();
  });
  await shoot('icon-picker.png', { width: 1280, height: 1600 }, async (page) => {
    await sample(page);
    await enterEdit(page);
    await page.getByRole('button', { name: 'Add tile' }).click();
    await page.getByRole('dialog').getByRole('button', { name: /(Edit icon|Choose an icon)$/ }).first().click();
    await page.getByRole('button', { name: /Browse/ }).click();
    await beat(800);
    const picker = page.getByRole('dialog', { name: 'Choose an icon' });
    await picker.getByRole('searchbox', { name: 'Search' }).fill('prox');
    await beat(1200);
    return picker;
  });
  // As a visitor: on a phone HOPS only shows dashboards, so it would sign this session out for the shots after.
  await shoot('mobile.png', { width: 390, height: 844, mobile: true, signedIn: false }, (page) => sample(page));
  await shoot('settings.png', { width: 1440, height: 900 }, async (page) => {
    await page.goto(BASE + '/settings/dashboards');
    await page.getByRole('heading', { name: 'Dashboards', level: 2 }).waitFor();
  });
  await shoot('qr.png', { width: 1280, height: 900 }, async (page) => {
    await page.goto(BASE + '/settings/dashboards');
    await page.getByRole('button', { name: 'Show QR code for Sample 3.2', exact: true }).click();
    await page.getByRole('dialog', { name: 'QR Code' }).waitFor();
  });
  await shoot('discovery.png', { width: 1440, height: 900 }, async (page) => {
    // The page shows this computer's own network and address: never publish those. Give it an example computer.
    const network = '192.168.1.0/24';
    await page.route('**/api/discovery/suggest-cidr', (route) => route.fulfill({
      status: 200, contentType: 'application/json',
      body: JSON.stringify({
        cidr: network, gateway: '192.168.1.1', gatewayKind: 'router',
        ownAddresses: [{ address: '192.168.1.10', network }], ownNetworks: [network]
      })
    }));
    await page.goto(BASE + '/settings/discovery/new');
    await page.getByRole('button', { name: `Remove ${network}` }).waitFor();
    await page.getByTestId('before-you-scan').getByText('192.168.1.10').first().waitFor();
    const others = (await page.locator('body').innerText()).match(/\b\d{1,3}(\.\d{1,3}){3}\b/g).filter((a) => !a.startsWith('192.168.1.'));
    if (others.length) throw new Error('addresses other than the example network are on the page: ' + others.join(', '));
  });
} finally {
  await browser.close();
}
