import { test, expect, type Page, type BrowserContext } from '@playwright/test';
import { getCsrfToken } from '../helpers';
import { assertHelperPortsFree, startFakeHelper, type FakeHelper } from '../helpers/fakeHelper';

// SSH script tiles against the real dev HOPS helper (fakeHelper.ts: --test-auto-allow, a temporary
// HOME, synthetic scripts only; --test-time-scale 60 makes a 1-minute limit last 1 s): the editor's
// Action list, Run and Confirm-then-run, the pop-up (lines, timer, Stop, each end line), the toasts
// with the output off, the running marker and reattaching after a reload, one run per tile, a 3 MB
// script, and the no-helper message (desktop and phone).

const SCRIPTS = {
  'ok.sh': { content: '#!/bin/sh\necho one\necho two\necho three\n', mode: 0o755 },
  'fail.sh': { content: '#!/bin/sh\necho "about to fail" >&2\nexit 3\n', mode: 0o755 },
  'slow.sh': { content: '#!/bin/sh\necho started\nsleep 30\necho done\n', mode: 0o755 },
  'wait.sh': { content: '#!/bin/sh\necho waiting\nsleep 6\necho done\n', mode: 0o755 },
  // 5 MiB with no newline at all (the helper splits it into 64 KiB pieces), over about 4 s.
  'blob.sh': {
    content:
      "#!/bin/sh\ni=0\nwhile [ $i -lt 80 ]; do head -c 65536 /dev/zero | tr '\\000' 'x'; sleep 0.05; i=$((i+1)); done\necho\necho blob done\n",
    mode: 0o755,
  },
  // About 3 MB of output (30,000 lines of 100 bytes), then a pause so a reload can catch it running.
  'big.sh': {
    content: `#!/bin/sh\nyes '${'x'.repeat(99)}' | head -n 30000\necho last line\nsleep 4\n`,
    mode: 0o755,
  },
};

type Tile = Record<string, unknown> & { id: string; name: string };
function scriptTile(id: string, name: string, action: string, x: number, extra: Record<string, unknown> = {}): Tile {
  return {
    id, kind: 'tile', type: 'sshScript', name, action, icon: 'mdi:script-text-play-outline', size: 'medium', order: x,
    placement: { x: x * 2, y: 0, w: 2, h: 2 }, ...extra,
  };
}

async function importDash(page: Page, context: BrowserContext, children: Tile[]) {
  const p = `script${Date.now().toString(36)}`;
  const dash = {
    id: `${p}-dash`, name: `Scripts ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null,
    },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 24, children } }],
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] },
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'scripts.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } },
  });
  expect(r.status(), await r.text()).toBe(200);
  return { id: dash.id, path: `/${p}` };
}

async function deleteDash(page: Page, context: BrowserContext, id: string) {
  const cfg = await (await page.request.get('/api/config')).json();
  const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
  if (rev === undefined) return;
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
  });
  expect(r.ok(), `cleanup ${id}: ${r.status()}`).toBeTruthy();
}

const tileButton = (page: Page, id: string) => page.locator(`[data-node-id="${id}"] button.entry`);
const popup = (page: Page, name: string) => page.getByRole('dialog', { name });
const toastWith = (page: Page, text: string) => page.locator('.toast', { hasText: text });

test.describe.serial('SSH script tiles with the HOPS helper', () => {
  let helper: FakeHelper | undefined;
  let ctx: BrowserContext;
  let page: Page;
  let dash: { id: string; path: string };

  test.beforeAll(async ({ browser }) => {
    await assertHelperPortsFree();
    helper = await startFakeHelper({ files: SCRIPTS, timeScale: 60 });
    ctx = await browser.newContext({ storageState: 'auth.json', viewport: { width: 1280, height: 800 } });
    page = await ctx.newPage();
    // Connect this browser once (Allow is automatic in the dev helper).
    await page.goto('/helper');
    await page.getByRole('button', { name: 'Connect' }).click({ timeout: 15_000 });
    await expect(page.getByRole('heading', { name: 'Connected' })).toBeVisible({ timeout: 15_000 });
    dash = await importDash(page, ctx, [
      scriptTile('t-fail', 'Fail', 'fail', 0),
      scriptTile('t-slow', 'Slow', 'slow', 1),
      scriptTile('t-limit', 'Limited', 'slow', 2, { stopAfterMinutes: 1 }),
      scriptTile('t-big', 'Big', 'big', 3),
      scriptTile('t-confirm', 'Careful', 'ok', 4, { whenClicked: 'confirm' }),
      scriptTile('t-quiet', 'Quiet', 'ok', 5, { showOutput: false }),
      scriptTile('t-wait', 'Waiter', 'wait', 6),
      scriptTile('t-missing', 'Missing', 'no-such-script', 7),
      scriptTile('t-blob', 'Blob', 'blob', 8),
    ]);
  });

  test.afterAll(async () => {
    if (dash) await deleteDash(page, ctx, dash.id).catch(() => {});
    await ctx?.close();
    await helper?.stop();
  });

  test('the editor lists the actions; Save; a click shows the output and "Finished"', async () => {
    await page.goto(dash.path);
    await page.locator('[aria-label="Enter edit mode"]').click();
    const toolbar = page.getByRole('toolbar', { name: 'Editing' });
    await toolbar.getByRole('button', { name: 'Add tile' }).click();
    const dlg = page.getByRole('dialog', { name: 'New tile' });
    await dlg.locator('#entry-type').selectOption('script');
    await expect(dlg.locator('input#url')).toHaveCount(0);
    await expect(dlg.getByText('Whoever writes a script is responsible for its security')).toBeVisible();
    const action = dlg.getByRole('combobox', { name: 'Action *' });
    await expect(action.locator('option')).toHaveText(['Choose a script…', 'big', 'blob', 'fail', 'ok', 'slow', 'wait']);
    await action.selectOption('ok');
    await expect(dlg.locator('input#name')).toHaveValue('ok');
    await dlg.getByRole('button', { name: 'Create' }).click();
    await expect(page.locator('[data-node-id]', { hasText: 'ok' }).first()).toBeVisible();
    const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
    await toolbar.getByRole('button', { name: /Save/ }).click();
    expect((await saved).status()).toBe(200);
    const storedDash = (await (await page.request.get('/api/config')).json()).dashboards.find(
      (d: { id: string }) => d.id === dash.id,
    );
    const made = storedDash.tabs[0].root.children.find((c: { name: string }) => c.name === 'ok');
    // An SSH script tile: its action, and no address, open mode or status check.
    expect(made).toMatchObject({ type: 'sshScript', action: 'ok' });
    for (const k of ['url', 'awayUrl', 'openMode', 'statusCheck']) expect(made).not.toHaveProperty(k);
    await page.locator('[aria-label="Exit edit mode"]').click();
    await expect(page.locator('[aria-label="Enter edit mode"]')).toBeVisible();

    await page.getByRole('button', { name: 'Run ok' }).click();
    const dlgRun = popup(page, 'ok');
    await expect(dlgRun.getByRole('log', { name: 'Output' })).toHaveText(/one\s*two\s*three/);
    await expect(dlgRun.getByTestId('run-state')).toHaveText(/^Finished in \d+\.\d s$/);
    await dlgRun.getByRole('button', { name: 'Close' }).last().click();
    await expect(dlgRun).toHaveCount(0);
  });

  test('a script that exits 3: "Failed (exit 3)", its error line marked', async () => {
    await page.goto(dash.path);
    await tileButton(page, 't-fail').click();
    const dlg = popup(page, 'Fail');
    await expect(dlg.getByTestId('run-state')).toHaveText(/^Failed \(exit 3\) after /);
    await expect(dlg.locator('.line.err')).toContainText('about to fail');
    await dlg.getByRole('button', { name: 'Close' }).last().click();
  });

  test('Stop: "Stopped by you"; a 1-minute limit (time-scaled): "Stopped after its time limit (1 minute)"', async () => {
    await page.goto(dash.path);
    await tileButton(page, 't-slow').click();
    const dlg = popup(page, 'Slow');
    await expect(dlg.getByRole('log', { name: 'Output' })).toContainText('started');
    await expect(dlg.getByTestId('run-timer')).toBeVisible();
    await dlg.getByRole('button', { name: 'Stop' }).click();
    await expect(dlg.getByTestId('run-state')).toHaveText('Stopped by you', { timeout: 10_000 });
    await dlg.getByRole('button', { name: 'Close' }).last().click();

    await tileButton(page, 't-limit').click();
    const lim = popup(page, 'Limited');
    await expect(lim.getByTestId('run-state')).toHaveText('Stopped after its time limit (1 minute)', { timeout: 15_000 });
    await lim.getByRole('button', { name: 'Close' }).last().click();
  });

  test('two clicks give one run; closed while running → the marker; a reload reattaches; the end toast', async () => {
    await page.goto(dash.path);
    const runs: string[] = [];
    page.on('request', (r) => {
      if (r.method() === 'POST' && /127\.0\.0\.1:478\d\d\/v1\/runs$/.test(r.url())) runs.push(r.url());
    });
    const tile = tileButton(page, 't-wait');
    // Two clicks at once (a double click, or a second tab): one run.
    await tile.evaluate((b: HTMLElement) => {
      b.click();
      b.click();
    });
    const dlg = popup(page, 'Waiter');
    await expect(dlg.getByRole('log', { name: 'Output' })).toContainText('waiting');
    await dlg.getByRole('button', { name: 'Close' }).last().click();
    await expect(dlg).toHaveCount(0);
    await expect(page.locator('[data-node-id="t-wait"] [data-testid="script-running"]')).toBeVisible();
    // A second click on the running tile reopens its pop-up: no second run.
    await tile.click();
    await expect(popup(page, 'Waiter').getByRole('log', { name: 'Output' })).toContainText('waiting');
    expect(runs).toHaveLength(1);
    await popup(page, 'Waiter').getByRole('button', { name: 'Close' }).last().click();

    // A reload: the helper says what is still running; the marker is back, and the end comes as a toast.
    // Across the reload and the wait: ONE GET /v1/runs and at most one prove (the client finding its
    // helper once); nothing polls.
    const asked: string[] = [];
    const count = (r: import('@playwright/test').Request) => {
      if (/127\.0\.0\.1:478\d\d\/v1\/(runs|prove)$/.test(r.url())) asked.push(`${r.method()} ${new URL(r.url()).pathname}`);
    };
    page.on('request', count);
    await page.reload();
    await expect(page.locator('[data-node-id="t-wait"] [data-testid="script-running"]')).toBeVisible({ timeout: 15_000 });
    await expect(toastWith(page, "'Waiter' finished")).toBeVisible({ timeout: 15_000 });
    await expect(page.locator('[data-node-id="t-wait"] [data-testid="script-running"]')).toHaveCount(0);
    await page.waitForTimeout(2000);
    page.off('request', count);
    expect(asked.filter((a) => a === 'GET /v1/runs')).toHaveLength(1);
    expect(asked.filter((a) => a === 'POST /v1/prove').length).toBeLessThanOrEqual(1);
  });

  test('a script that never ends a line (5 MiB): the page stays responsive while it prints, and keeps about 1 MB', async () => {
    await page.goto(dash.path);
    await tileButton(page, 't-blob').click();
    const dlg = popup(page, 'Blob');
    const log = dlg.getByRole('log', { name: 'Output' });
    await expect(log).toContainText('xxxx', { timeout: 10_000 });
    // While it prints: the page answers quickly, again and again.
    let samples = 0;
    while ((await dlg.getByTestId('run-state').textContent()) === 'Running') {
      const t0 = Date.now();
      await page.evaluate(() => 1);
      expect(Date.now() - t0).toBeLessThan(750);
      samples++;
      await page.waitForTimeout(200);
    }
    expect(samples).toBeGreaterThan(3);
    await expect(dlg.getByTestId('run-state')).toHaveText(/^Finished in /);
    await expect(log).toContainText('blob done');
    const kept = await log.evaluate((el) => (el.textContent ?? '').length);
    expect(kept).toBeLessThan(1.2 * 1024 * 1024);
    await expect(dlg.getByTestId('run-window-trimmed')).toContainText('… earlier output trimmed here');
    await dlg.getByRole('button', { name: 'Close' }).last().click();
  });

  test('3 MB of output: Close works while it runs; after a reload the helper\'s trimmed note shows', async () => {
    await page.goto(dash.path);
    await tileButton(page, 't-big').click();
    const dlg = popup(page, 'Big');
    await expect(dlg.getByRole('log', { name: 'Output' })).toContainText('last line', { timeout: 20_000 });
    // (Responsiveness while output floods in is checked with blob.sh below.) Close works while it runs.
    await dlg.getByRole('button', { name: 'Close' }).last().click();
    await expect(dlg).toHaveCount(0);
    await page.reload();
    await expect(page.locator('[data-node-id="t-big"] [data-testid="script-running"]')).toBeVisible({ timeout: 15_000 });
    await tileButton(page, 't-big').click();
    const again = popup(page, 'Big');
    await expect(again.getByTestId('run-trimmed')).toHaveText(/^… earlier output trimmed \(\d+ KB\)$/, { timeout: 15_000 });
    await expect(again.getByTestId('run-state')).toHaveText(/^Finished in /, { timeout: 15_000 });
    await again.getByRole('button', { name: 'Close' }).last().click();
  });

  test('Confirm, then run: Cancel runs nothing; Run runs it', async () => {
    await page.goto(dash.path);
    let runs = 0;
    page.on('request', (r) => {
      if (r.method() === 'POST' && /127\.0\.0\.1:478\d\d\/v1\/runs$/.test(r.url())) runs++;
    });
    await tileButton(page, 't-confirm').click();
    const confirm = page.getByRole('dialog').filter({ hasText: "Run 'Careful' on this computer?" });
    await expect(confirm).toBeVisible();
    await confirm.getByRole('button', { name: 'Cancel' }).click();
    await expect(confirm).toHaveCount(0);
    await page.waitForTimeout(500);
    expect(runs).toBe(0);
    await expect(popup(page, 'Careful')).toHaveCount(0);

    await tileButton(page, 't-confirm').click();
    await page.getByRole('dialog').filter({ hasText: "Run 'Careful' on this computer?" }).getByRole('button', { name: 'Run' }).click();
    await expect(popup(page, 'Careful').getByTestId('run-state')).toHaveText(/^Finished in /);
    expect(runs).toBe(1);
    await popup(page, 'Careful').getByRole('button', { name: 'Close' }).last().click();
  });

  test('output off: toasts only; a script the folder lacks says so', async () => {
    await page.goto(dash.path);
    await tileButton(page, 't-quiet').click();
    await expect(toastWith(page, "'Quiet' is running…")).toBeVisible();
    await expect(toastWith(page, "'Quiet' finished")).toBeVisible({ timeout: 10_000 });
    await expect(popup(page, 'Quiet')).toHaveCount(0);

    await tileButton(page, 't-missing').click();
    await expect(popup(page, 'Missing').getByTestId('run-state')).toHaveText(
      "This computer's HOPS actions folder has no script called 'no-such-script'",
    );
    await popup(page, 'Missing').getByRole('button', { name: 'Close' }).last().click();
  });

  test('the helper stopped: the no-helper message with the /helper link', async () => {
    await helper!.stop();
    helper = undefined;
    await page.goto(dash.path);
    await tileButton(page, 't-fail').click();
    const dlg = popup(page, 'Fail');
    // This browser was connected: the helper is installed here, just not running.
    await expect(dlg).toContainText("This tile runs 'fail' through the HOPS helper, which isn't running on this computer.", {
      timeout: 20_000,
    });
    await expect(dlg.getByRole('link', { name: "Open This computer's helper" })).toHaveAttribute('href', '/helper');
  });

  test('a phone: the no-helper message', async ({ browser }) => {
    const phone = await browser.newContext({
      storageState: { cookies: [], origins: [] },
      viewport: { width: 390, height: 844 },
      userAgent:
        'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1',
      hasTouch: true,
      isMobile: true,
    });
    try {
      const p = await phone.newPage();
      await p.goto(dash.path);
      await p.locator('[data-node-id="t-fail"] button.entry').click();
      const dlg = p.getByRole('dialog', { name: 'Fail' });
      await expect(dlg).toContainText("This tile runs 'fail' through the HOPS helper, which isn't on this device.");
      await expect(dlg).toContainText("The HOPS helper isn't available on this device. It runs on Windows and Linux computers.");
      await expect(dlg.getByRole('link', { name: "Open This computer's helper" })).toHaveAttribute('href', '/helper');
    } finally {
      await phone.close();
    }
  });
});
