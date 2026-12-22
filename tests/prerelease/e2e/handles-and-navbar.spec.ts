//  (1) on a Small item (the Showcase's "Minimised Small" folder) the edit pencil covered the tile's
//      centre, so a click in the middle opened the Edit dialog instead of the folder. The handle is in
//      the top-right corner, sized to the item, never over its centre; at least 24×24; on an item too
//      small for that it hangs just outside the corner.
//  (2) at 1280 in edit mode the navbar's right-hand controls took the room and only "More" showed.
//      With room short the controls go compact (icons only, no "Editing" text). The link row and More are
//      gone: the controls compact only as far as the CENTRED
//      title (the switcher) needs — never more, never a sideways scroll, every control kept.
//  (3) dragging an item out of a folder onto the tab, the ghost stayed at the folder's item size. Over
//      the tab it is the item's OWN size; over a folder's page that folder's item size.
import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, seedDashboard, seedShowcase } from '../helpers';

let seq = 0;
const made: string[] = [];

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.status(), await r.text()).toBe(200);
  }
});

/** The bundled Showcase, seeded through seedShowcase (the wire form), every id prefixed so this copy never
 *  collides with another. */
async function showcase(page: Page, context: BrowserContext, name: string) {
  const p = `w1c${Date.now().toString(36)}${(seq++).toString(36)}`;
  const sc = await seedShowcase(page, context, name, p);
  made.push(sc.dash);
  return { path: sc.path, id: sc.id };
}

/** A small one-tab dashboard called `name`, seeded through seedDashboard (the wire form). */
async function plainDash(page: Page, context: BrowserContext, name: string) {
  const p = `w1c${Date.now().toString(36)}${(seq++).toString(36)}`;
  const d = await seedDashboard(page, context, name, `/${p}`, [{ id: `${p}-tab`, name: 'Main', stopsStatusChecks: false, items: [
    { kind: 'link', id: `${p}-a`, name: 'A tile', icon: 'mdi:home', size: 'medium', placement: { x: 0, y: 0 },
      link: { url: 'http://a.test', openMode: 'newtab', statusCheck: false } }
  ] }]);
  made.push(d.id);
}

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();

async function enterEdit(page: Page) {
  await page.getByRole('button', { name: 'Enter edit mode' }).click();
  const toolbar = page.getByRole('toolbar', { name: 'Editing' });
  await expect(toolbar).toBeVisible();
  return toolbar;
}

// ---------------------------------------------------------------- (1) handles clear of the centre

/**
 * Where `loc` is once it stops moving. Switching tab slides the new tab in (Animations, about a
 * second), so a box read straight after a switch is where the item was, not where the pointer lands.
 */
async function stillBox(page: Page, loc: ReturnType<Page['locator']>) {
  let prev = await loc.boundingBox();
  for (let i = 0; i < 60; i++) {
    await page.waitForTimeout(100);
    const b = await loc.boundingBox();
    if (b && prev && Math.abs(b.x - prev.x) < 0.5 && Math.abs(b.y - prev.y) < 0.5) return b;
    prev = b;
  }
  throw new Error('still moving after 6 seconds');
}

/**
 * Every drawn item on the canvas, innermost first: hover its centre and report what is under it, and
 * the item's corner handle (once shown).
 */
async function centreReport(page: Page) {
  const ids = await page.locator('.tab-canvas [data-node-id]').evaluateAll((els) =>
    els.filter((e) => {
      const r = e.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && r.bottom > 0 && r.top < innerHeight && !e.closest('[aria-hidden="true"]');
    }).map((e) => e.getAttribute('data-node-id')!));
  const out: { id: string; w: number; h: number; underIsHandle: boolean; handle: { w: number; h: number; coversCentre: boolean } | null }[] = [];
  for (const id of [...new Set(ids)]) {
    const el = page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
    // A minimised folder's face is its tile; an open folder's centre is its body (its own items).
    const target = (await el.locator(':scope > .folder-collapsed-tile').count()) ? el.locator(':scope > .folder-collapsed-tile') : el;
    const role = await el.getAttribute('role');
    if (role === 'group') continue; // an open folder: its centre is its items, each checked itself
    const b = (await target.boundingBox())!;
    if (!b || b.y < 0 || b.y + b.height > (page.viewportSize()!.height)) continue;
    const cx = b.x + b.width / 2, cy = b.y + b.height / 2;
    // Arrive from just off the item, so the hover is fresh; then wait out the handle's fade-in.
    await page.mouse.move(cx - 3, cy - 3);
    await page.mouse.move(cx, cy);
    const look = () => page.evaluate(([x, y, nid]) => {
      const under = document.elementFromPoint(x, y);
      const host = document.querySelector(`.tab-canvas [data-node-id="${nid}"]`)!;
      const h = Array.from(host.querySelectorAll(':scope > [data-edit-handle]'))[0] as HTMLElement | undefined;
      const hb = h && getComputedStyle(h).opacity === '1' ? h.getBoundingClientRect() : null;
      return {
        underIsHandle: !!under?.closest('[data-edit-handle]'),
        handle: hb ? { w: hb.width, h: hb.height, coversCentre: hb.left <= x && x <= hb.right && hb.top <= y && y <= hb.bottom } : null
      };
    }, [cx, cy, id] as const);
    let r = await look();
    for (let i = 0; i < 20 && !r.handle; i++) {
      await page.waitForTimeout(50);
      r = await look();
    }
    out.push({ id, w: b.width, h: b.height, ...r });
  }
  return out;
}

test.describe('the edit handle never covers an item\'s centre', () => {
  for (const width of [1280, 1920]) {
    test(`at ${width}: on every tab of the Showcase, every item's centre is the item (the handle is in its corner, ≥ 24 px)`, async ({ page, context }) => {
      test.setTimeout(90_000); // four tabs (including Shapes), every item hovered one by one
      const sc = await showcase(page, context, 'v3 Showcase');
      await page.setViewportSize({ width, height: 2400 });
      await page.goto(sc.path);
      await enterEdit(page);
      for (const tab of ['Grid', 'Sizes', 'Folders', 'Shapes']) {
        await page.getByRole('tab', { name: `Switch to ${tab} tab`, exact: true }).click();
        await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
        // The new tab slides in (Animations, about a second): an item hovered mid-slide moves out
        // from under the pointer, so its handle never shows. Hover only once the tab is still.
        await stillBox(page, page.locator('.tab-canvas [data-node-id]').first());
        const rep = await centreReport(page);
        expect(rep.length, `${tab}: items checked`).toBeGreaterThan(3);
        for (const r of rep) {
          expect(r.underIsHandle, `${tab} ${r.id} (${Math.round(r.w)}×${Math.round(r.h)}): its centre is the item, not the edit handle`).toBe(false);
          expect(r.handle, `${tab} ${r.id}: its handle shows on hover`).not.toBeNull();
          expect(r.handle!.coversCentre, `${tab} ${r.id}: the handle is clear of the centre`).toBe(false);
          expect(r.handle!.w, `${tab} ${r.id}: handle ≥ 24 wide`).toBeGreaterThanOrEqual(24);
          expect(r.handle!.h, `${tab} ${r.id}: handle ≥ 24 tall`).toBeGreaterThanOrEqual(24);
        }
      }
    });
  }

  test('a click on the centre of every Small item opens the folder or selects the tile, never the Edit dialog', async ({ page, context }) => {
    test.setTimeout(150_000); // three widths, every Small item clicked one by one
    const sc = await showcase(page, context, 'v3 Showcase');
    const id = sc.id;
    for (const width of [1280, 1416, 1920]) {
      await page.setViewportSize({ width, height: 2400 });
      await page.goto(sc.path);
      await page.getByRole('tab', { name: 'Switch to Sizes tab', exact: true }).click();
      const toolbar = await enterEdit(page);
      const undo = toolbar.getByRole('button', { name: /Undo/ });

      // The Minimised Small folder: a centre click opens it (one undo step back).
      const face = node(page, id('sc-f-min-s')).locator('.folder-collapsed-tile');
      const fb = (await face.boundingBox())!;
      expect(Math.min(fb.width, fb.height), 'Minimised Small is a small tile').toBeLessThan(80);
      await page.mouse.move(fb.x + fb.width / 2, fb.y + fb.height / 2);
      await page.waitForTimeout(170);
      await page.mouse.click(fb.x + fb.width / 2, fb.y + fb.height / 2);
      await expect(node(page, id('sc-f-min-s'))).toHaveAttribute('role', 'group');
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await undo.click();
      await expect(face).toBeVisible();

      // Small tiles: the Small tile on the tab, and the Small-contents folder's items on its page.
      const smalls = [id('sc-sz-s'), ...(await node(page, id('sc-f-small')).locator('.folder-body [data-node-id]').evaluateAll(
        (els) => els.filter((e) => e.getBoundingClientRect().width > 0).map((e) => e.getAttribute('data-node-id')!)))];
      expect(smalls.length).toBeGreaterThan(3);
      for (const sid of smalls) {
        const t = page.locator(`.tab-canvas [data-node-id="${sid}"]`).first();
        const b = (await t.boundingBox())!;
        await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
        await page.waitForTimeout(170);
        await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
        await expect(t, `${sid} at ${width}: selected`).toHaveClass(/selected/);
        await expect(page.getByRole('dialog'), `${sid} at ${width}: no Edit dialog`).toHaveCount(0);
        await page.waitForTimeout(350); // past the double-click window before the next item
      }
      // Nothing was changed (the open was undone; selecting changes nothing): editing just ends.
      await page.getByRole('button', { name: 'Exit edit mode' }).click();
      await expect(toolbar).toHaveCount(0);
    }
  });
});

// ---------------------------------------------------------------- (2) the navbar at 1280 / 1416

/** A typical dev set: Sample and Admin tools (the fresh server's), Weavers, v3 Showcase. */
async function fourDashboards(page: Page, context: BrowserContext) {
  const have = ((await (await page.request.get('/api/config')).json()).dashboards as { name: string }[]).map((d) => d.name);
  expect(have, 'the fresh test server has its Sample and Admin tools dashboards').toEqual(['Sample 3.2', 'Admin tools 3.2']);
  await plainDash(page, context, 'Weavers');
  return showcase(page, context, 'v3 Showcase');
}

const settle = (page: Page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

/** The bar holds: no sideways scroll, nothing overlaps or leaves the screen, every control is there. */
async function barHolds(page: Page, width: number, editing: boolean, label: string) {
  const sideways = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(sideways, `${label}: no sideways scroll`).toBeLessThanOrEqual(0);
  const pieces = await page.evaluate(() => {
    const els = [
      ...document.querySelectorAll('.navbar .logo, .navbar .center-title, .navbar .nav-right > *')
    ].filter((e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0; });
    return els.map((e) => { const r = e.getBoundingClientRect(); return { n: e.className + ' ' + (e.textContent ?? '').trim(), l: r.left, r: r.right, t: r.top, b: r.bottom }; });
  });
  for (let i = 0; i < pieces.length; i++) {
    expect(pieces[i].l, `${label}: ${pieces[i].n} on screen`).toBeGreaterThanOrEqual(-0.5);
    expect(pieces[i].r, `${label}: ${pieces[i].n} on screen`).toBeLessThanOrEqual(width + 0.5);
    for (let j = i + 1; j < pieces.length; j++) {
      const a = pieces[i], b = pieces[j];
      const ov = Math.min(a.r, b.r) - Math.max(a.l, b.l) > 0.5 && Math.min(a.b, b.b) - Math.max(a.t, b.t) > 0.5;
      expect(ov, `${label}: ${a.n} / ${b.n} overlap`).toBe(false);
    }
  }
  // Every control is still in the bar (compact), at a tappable size; only Help and About may move into ☰
  // (Task 193), and then ☰ holds them.
  await helpAndAboutReachable(page, label);
  const names = ['Search', 'Decrease text size', 'Increase text size', 'Theme settings', editing ? 'Exit edit mode' : 'Enter edit mode', 'Sign out'];
  if (editing) names.push('Export dashboards');
  for (const name of names) {
    const b = page.locator('.navbar .nav-right').getByRole('button', { name, exact: true });
    await b.click({ trial: true, timeout: 3000 });
    const bb = (await b.boundingBox())!;
    expect(Math.min(bb.width, bb.height), `${label}: ${name} stays tappable`).toBeGreaterThanOrEqual(24);
  }
  await page.locator('.navbar .nav-right').getByRole('link', { name: 'Settings' }).click({ trial: true, timeout: 3000 });
  // The title is still there, whole, and centred in the bar.
  const t = await page.locator('.navbar .center-title').evaluate((e) => {
    const text = e.querySelector('.title-text') as HTMLElement;
    const bar = document.querySelector('.navbar .nav-content') as HTMLElement;
    const bs = getComputedStyle(bar), bb = bar.getBoundingClientRect(), tb = e.getBoundingClientRect();
    return {
      w: text.clientWidth, sw: text.scrollWidth, mid: (tb.left + tb.right) / 2,
      barMid: (bb.left + parseFloat(bs.paddingLeft) + bb.right - parseFloat(bs.paddingRight)) / 2
    };
  });
  expect(t.sw, `${label}: the title is not cut off`).toBeLessThanOrEqual(t.w + 0.5);
  expect(Math.abs(t.mid - t.barMid), `${label}: the title is centred`).toBeLessThanOrEqual(1);
  // No link row, no More.
  await expect(page.locator('.navbar .nav-link, .navbar .nav-links, .navbar .nav-more-btn'), `${label}: no link row`).toHaveCount(0);
}

/** Help and About are buttons in the bar, or rows of a ☰ menu that opens: never neither (Task 193). */
async function helpAndAboutReachable(page: Page, label: string) {
  const right = page.locator('.navbar .nav-right');
  const help = right.getByRole('button', { name: 'Help', exact: true });
  const about = right.getByRole('button', { name: /^About HOPS/ });
  const menuBtn = right.getByRole('button', { name: 'Menu', exact: true });
  if (await menuBtn.isVisible()) {
    await expect(help, `${label}: Help is in ☰, not also in the bar`).toHaveCount(0);
    await expect(about, `${label}: About is in ☰, not also in the bar`).toHaveCount(0);
    const bb = (await menuBtn.boundingBox())!;
    expect(Math.min(bb.width, bb.height), `${label}: ☰ stays tappable`).toBeGreaterThanOrEqual(24);
    await menuBtn.click();
    const m = page.getByRole('menu', { name: 'Menu' });
    await expect(m.getByRole('menuitem', { name: 'Help', exact: true }), `${label}: Help in ☰`).toBeVisible();
    await expect(m.getByRole('menuitem', { name: /^About HOPS/ }), `${label}: About in ☰`).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(m).toHaveCount(0);
  } else {
    for (const b of [help, about]) {
      await b.click({ trial: true, timeout: 3000 });
      const bb = (await b.boundingBox())!;
      expect(Math.min(bb.width, bb.height), `${label}: Help/About stay tappable`).toBeGreaterThanOrEqual(24);
    }
  }
}

/** The title's text against its box, to the sub-pixel (a Range measures the whole text even when it is cut),
 *  and whether the version still shows. */
async function titleFit(page: Page) {
  return page.evaluate(() => {
    const t = document.querySelector('.navbar .center-title .title-text') as HTMLElement | null;
    const v = document.querySelector('.navbar .version') as HTMLElement | null;
    if (!t) return { text: 0, box: 0, whole: false, version: false };
    const r = document.createRange();
    r.selectNodeContents(t);
    const cs = getComputedStyle(t);
    const text = r.getBoundingClientRect().width;
    const box = t.getBoundingClientRect().width - (parseFloat(cs.paddingLeft) || 0) - (parseFloat(cs.paddingRight) || 0);
    return { text, box, whole: text <= box + 0.05, version: !!v && v.getBoundingClientRect().width > 0 };
  });
}

/** Every dashboard, as the switcher lists them. */
async function switcherNames(page: Page) {
  await page.locator('.navbar').getByRole('button', { name: /switch dashboard$/ }).click();
  const menu = page.getByRole('menu', { name: 'Dashboards' });
  // A row's name without its Admin only mark (the fresh server's Admin tools carries one).
  const names = (await menu.getByRole('menuitem').allInnerTexts()).map((x) => x.replace(/\s*Admin only$/, '').trim());
  await page.keyboard.press('Escape');
  await expect(menu).toHaveCount(0);
  return names;
}

test.describe('with room short, the navbar controls go compact — as far as the centred title needs', () => {
  test('4 dashboards at 1280 and 1416, view and edit: every dashboard in the switcher; the title centred and whole; nothing overlaps; every control stays', async ({ page, context }) => {
    const sc = await fourDashboards(page, context);
    // In Settings order, as the server holds it.
    const all = ((await (await page.request.get('/api/config')).json()).dashboards as { name: string; order?: number }[])
      .map((d, i) => ({ d, i, k: typeof d.order === 'number' ? d.order : Infinity }))
      .sort((a, b) => (a.k === b.k ? a.i - b.i : a.k - b.k)).map((x) => x.d.name);
    expect([...all].sort()).toEqual(['Admin tools 3.2', 'Sample 3.2', 'Weavers', 'v3 Showcase']);
    await page.goto(sc.path);
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    for (const editing of [false, true]) {
      if (editing) await enterEdit(page);
      for (const width of [1280, 1416]) {
        await page.setViewportSize({ width, height: 900 });
        await settle(page);
        const label = `${editing ? 'edit' : 'view'} mode at ${width}`;
        await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth),
          { message: `${label}: no sideways scroll`, timeout: 2000 }).toBeLessThanOrEqual(0);
        await settle(page);
        expect(await switcherNames(page), `${label}: every dashboard once, in order`).toEqual(all);
        await barHolds(page, width, editing, label);
      }
    }
  });

  test('with room to spare nothing compacts; compact only while the centred title needs it, and back', async ({ page, context }) => {
    const sc = await showcase(page, context, 'v3 Showcase'); // Sample, Admin tools + v3 Showcase
    await page.setViewportSize({ width: 1920, height: 900 });
    await page.goto('/');
    await expect(page.locator('.navbar .center-title')).toHaveText('Sample 3.2');
    await settle(page);
    // 1920, view mode: room to spare — the wordmark, the version and "Sign out" all keep their text.
    await expect(page.locator('.navbar .wordmark')).toBeVisible();
    await expect(page.locator('.navbar .version')).toBeVisible();
    await expect(page.locator('.navbar .logout-label')).toBeVisible();
    await barHolds(page, 1920, false, 'view at 1920, 2 dashboards');
    // Edit mode at 1280: the edit controls are wider; they compact so the title stays centred.
    await page.goto(sc.path);
    await enterEdit(page);
    await page.setViewportSize({ width: 1280, height: 900 });
    await settle(page);
    await barHolds(page, 1280, true, 'edit at 1280, 2 dashboards');
    // And back: view mode at 1920 again, the labels return.
    await page.getByRole('button', { name: 'Exit edit mode' }).click();
    await page.setViewportSize({ width: 1920, height: 900 });
    await page.goto('/');
    await settle(page);
    await expect(page.locator('.navbar .wordmark')).toBeVisible();
    await expect(page.locator('.navbar .logout-label')).toBeVisible();
    await barHolds(page, 1920, false, 'view at 1920 again');
  });
});

// Task 5.A8c (S6, R9): at 1366 px entering edit mode took the "HOPS" name away and moved the version left (the
// "Editing" label went at a level after the name, so the name went with it). The name and the version stay put.
test.describe('the HOPS name and version stay put between view and edit mode', () => {
  test('1366 px, a short title: the logo, the HOPS name and the version are where they were', async ({ page, context }) => {
    await plainDash(page, context, 'My Lab');
    const dashPath = ((await (await page.request.get('/api/config')).json()).dashboards as { name: string; path: string }[])
      .find((d) => d.name === 'My Lab')!.path;
    await page.setViewportSize({ width: 1366, height: 900 });
    await page.goto(dashPath);
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    const brand = () => page.evaluate(() =>
      ['.navbar .logo img', '.navbar .wordmark', '.navbar .version'].map((q) => {
        const e = document.querySelector(q);
        const r = e?.getBoundingClientRect();
        return r && r.width > 0 ? `${q} ${Math.round(r.left)},${Math.round(r.top)} ${Math.round(r.width)}x${Math.round(r.height)}` : `${q} not shown`;
      }));
    await settle(page);
    const view = await brand();
    expect(view.some((s) => s.includes('not shown')), `view mode: ${view.join(' | ')}`).toBe(false);
    await enterEdit(page);
    await settle(page);
    expect(await brand(), 'edit mode: the same places as view mode').toEqual(view);
    await barHolds(page, 1366, true, 'edit at 1366');
  });
});

// Task 193 (owner 2026-11-27): "When the bar runs out of room, a ☰ button appears and Help and About move into
// it, exactly as on phones. One click away, never lost". Signed in and out, Medium and Extra large text, a
// long dashboard name: at every width Help and About are buttons in the bar or rows of ☰, and the bar never
// spills.
test.describe('Help and About are never lost when the bar runs out of room', () => {
  test('signed in and out, Medium and Extra large, 481–1280 px, a long name: in the bar or in ☰; the bar never spills', async ({ page, context, browser }) => {
    test.setTimeout(120_000);
    const name = 'The whole house and garden lab dashboard';
    await plainDash(page, context, name);
    const dashPath = ((await (await page.request.get('/api/config')).json()).dashboards as { name: string; path: string }[])
      .find((d) => d.name === name)!.path;
    const visitorCtx = await browser.newContext({
      baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
    });
    try {
      const visitor = await visitorCtx.newPage();
      for (const [who, p] of [['signed in', page], ['signed out', visitor]] as const) {
        for (const size of ['medium', 'xlarge']) {
          await p.setViewportSize({ width: 1280, height: 900 });
          await p.goto(dashPath);
          await p.evaluate((s) => localStorage.setItem('hops_text_size', s), size);
          await p.reload();
          await expect(p.locator('.navbar .center-title')).toContainText(name);
          await expect(p.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
          for (const width of [481, 600, 719, 720, 800, 1000, 1280]) {
            const label = `${who}, ${size}, ${width} px`;
            await p.setViewportSize({ width, height: 900 });
            await settle(p);
            await expect.poll(() => p.evaluate(() => {
              const bar = document.querySelector('.navbar .nav-content') as HTMLElement;
              return Math.max(document.documentElement.scrollWidth - document.documentElement.clientWidth, bar.scrollWidth - bar.clientWidth - 0.5);
            }), { message: `${label}: the bar never spills`, timeout: 2000 }).toBeLessThanOrEqual(0);
            await helpAndAboutReachable(p, label);
            // The version goes before the title is cut (the last level hides it).
            const f = await titleFit(p);
            if (!f.whole) expect(f.version, `${label}: the title is cut (${f.text} > ${f.box}) only once the version is hidden`).toBe(false);
          }
        }
        await p.evaluate(() => localStorage.setItem('hops_text_size', 'medium'));
      }
      // From the wider ☰ each opens, signed out at 600 px.
      await visitor.setViewportSize({ width: 600, height: 900 });
      await visitor.goto(dashPath);
      await expect(visitor.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
      const menuBtn = visitor.locator('.navbar').getByRole('button', { name: 'Menu', exact: true });
      await expect(menuBtn).toBeVisible();
      for (const [item, dlg] of [['Help', 'Help'], ['About HOPS', 'HOPS']] as const) {
        await menuBtn.click();
        await visitor.getByRole('menu', { name: 'Menu' }).getByRole('menuitem', { name: item, exact: true }).click();
        const d = visitor.getByRole('dialog', { name: dlg });
        await expect(d).toBeVisible();
        await d.locator('.modal-header').getByRole('button', { name: 'Close' }).click();
        await expect(d).toHaveCount(0);
      }
    } finally {
      await visitorCtx.close();
    }
  });
});

// Task 193 review F1/F2: the ☰ must not cut a title that was whole before it (69fd596f), measured to the
// sub-pixel, on a fresh load and after a resize.
test.describe('the ☰ never cuts a title that fits', () => {
  test('600 px signed in (Medium, Extra large) "Sample 3.2", and 1000 px signed out Extra large with a long name: whole', async ({ page, context, browser }) => {
    test.setTimeout(90_000);
    const name = 'The whole house and garden lab dashboard';
    await plainDash(page, context, name);
    const longPath = ((await (await page.request.get('/api/config')).json()).dashboards as { name: string; path: string }[])
      .find((d) => d.name === name)!.path;
    const visitorCtx = await browser.newContext({
      baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
    });
    try {
      const visitor = await visitorCtx.newPage();
      const cases = [
        { who: 'signed in', p: page, path: '/', title: 'Sample 3.2', size: 'medium', width: 600 },
        { who: 'signed in', p: page, path: '/', title: 'Sample 3.2', size: 'xlarge', width: 600 },
        { who: 'signed out', p: visitor, path: longPath, title: name, size: 'xlarge', width: 1000 }
      ];
      for (const c of cases) {
        for (const how of ['fresh load', 'after a resize']) {
          const label = `${c.who}, ${c.size}, ${c.width} px, "${c.title}", ${how}`;
          await c.p.setViewportSize({ width: how === 'fresh load' ? c.width : 1280, height: 900 });
          await c.p.goto(c.path);
          await c.p.evaluate((s) => localStorage.setItem('hops_text_size', s), c.size);
          await c.p.reload();
          await expect(c.p.locator('.navbar .center-title')).toContainText(c.title);
          await expect(c.p.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
          if (how === 'after a resize') await c.p.setViewportSize({ width: c.width, height: 900 });
          await settle(c.p);
          await expect.poll(async () => (await titleFit(c.p)).whole, { message: `${label}: the title is whole`, timeout: 3000 }).toBe(true);
          await helpAndAboutReachable(c.p, label);
        }
        await c.p.evaluate(() => localStorage.setItem('hops_text_size', 'medium'));
      }
    } finally {
      await visitorCtx.close();
    }
  });
});

// ---------------------------------------------------------------- (3) the ghost follows the target

test.describe('dragging out of a folder, the ghost is the item\'s own size over the tab', () => {
  test('"Large inside" (Large, shown Medium in its folder): over the tab it is Large at once; back over a folder, that folder\'s item size', async ({ page, context }) => {
    const sc = await showcase(page, context, 'v3 Showcase');
    const id = sc.id;
    await page.setViewportSize({ width: 1416, height: 1200 });
    await page.goto(sc.path);
    await page.getByRole('tab', { name: 'Switch to Sizes tab', exact: true }).click();
    await enterEdit(page);

    const big = (await node(page, id('sc-big')).boundingBox())!; // a Large tile on the tab: its own size
    const item = node(page, id('sc-ff-2'));
    const ib = (await item.boundingBox())!;
    expect(ib.width, 'shown at Medium in its folder').toBeLessThan(big.width * 0.75);
    const canvas = (await page.locator('.tab-canvas').first().boundingBox())!;
    const cell = canvas.width / 48;
    const ghost = page.locator('.drag-layer .ghost');

    // Press on it and travel (a real mouse) right, past its folder, onto the tab's empty cells (x 38–47, y 2–7).
    const x0 = ib.x + ib.width / 2, y0 = ib.y + ib.height / 2;
    await page.mouse.move(x0, y0);
    await page.mouse.down();
    const tabX = canvas.x + cell * 41, tabY = canvas.y + cell * 4;
    const steps = 30;
    let switchedAt = -1;
    const folderBox = (await node(page, id('sc-ff')).boundingBox())!;
    for (let i = 1; i <= steps; i++) {
      const x = x0 + ((tabX - x0) * i) / steps, y = y0 + ((tabY - y0) * i) / steps;
      await page.mouse.move(x, y);
      await page.waitForTimeout(20);
      const outside = x > folderBox.x + folderBox.width + 1;
      if (outside && switchedAt < 0) {
        // The first move past the folder's edge, onto the tab: the ghost is the item's own (Large) size now.
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        const g = (await ghost.boundingBox())!;
        expect(Math.abs(g.width - big.width), `just over the tab: ghost ${g.width}px vs its own Large ${big.width}px`).toBeLessThanOrEqual(1.5);
        switchedAt = i;
      }
    }
    expect(switchedAt, 'the drag crossed onto the tab').toBeGreaterThan(0);
    let g = (await ghost.boundingBox())!;
    expect(Math.abs(g.width - big.width), 'over the tab: its own size').toBeLessThanOrEqual(1.5);
    expect(Math.abs(g.height - big.height)).toBeLessThanOrEqual(1.5);

    // Back over a folder's page (Small contents): that folder's item size.
    const smallItem = (await node(page, id('sc-f-small')).locator('.folder-body [data-node-id]').first().boundingBox())!;
    const sb = (await node(page, id('sc-f-small')).locator('.folder-body').boundingBox())!;
    for (let i = 1; i <= 20; i++) {
      await page.mouse.move(tabX + ((sb.x + sb.width / 2 - tabX) * i) / 20, tabY + ((sb.y + sb.height / 2 - tabY) * i) / 20);
      await page.waitForTimeout(16);
    }
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    g = (await ghost.boundingBox())!;
    expect(Math.abs(g.width - smallItem.width), `over Small contents: ghost ${g.width}px vs its item ${smallItem.width}px`).toBeLessThanOrEqual(1.5);
    // And over the tab again: its own size.
    for (let i = 1; i <= 20; i++) {
      await page.mouse.move(sb.x + sb.width / 2 + ((tabX - sb.x - sb.width / 2) * i) / 20, sb.y + sb.height / 2 + ((tabY - sb.y - sb.height / 2) * i) / 20);
      await page.waitForTimeout(16);
    }
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    g = (await ghost.boundingBox())!;
    expect(Math.abs(g.width - big.width), 'back over the tab: its own size').toBeLessThanOrEqual(1.5);
    // Dropped there: it lands Large, under where the ghost was drawn.
    const drawn = g;
    await page.mouse.up();
    const landed = (await node(page, id('sc-ff-2')).boundingBox())!;
    expect(Math.abs(landed.width - big.width)).toBeLessThanOrEqual(1.5);
    expect(Math.abs(landed.x - drawn.x), 'it lands where its ghost was').toBeLessThanOrEqual(cell / 2 + 1);
    expect(Math.abs(landed.y - drawn.y), 'it lands where its ghost was').toBeLessThanOrEqual(cell / 2 + 1);
  });
});
