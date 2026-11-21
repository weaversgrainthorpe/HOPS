import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken } from '../helpers';

// The folder dialog, in a
// REAL browser:
//  1. the look (picker + tab position) sits between Icon and the colour / Background;
//  2. every look preview sits on a light card and keeps >= 3:1 against it, for dark and light folders;
//  3. no text in the Edit folder or Edit tile dialog is below 4.5:1 (3:1 large), in the dark and light
//     theme — the status-check hints included;
//  4. Look, Status checks, Background and Move or copy are separate sections: the status-check text
//     never sits against the Background button;
//  5. the folder background is backgrounds only; a stored colour background keeps rendering, is shown
//     as such, and "Use as folder colour" moves it to the folder colour (saved).

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;
const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0, ...extra
});
const folder = (id: string, name: string, box: { x: number; y: number; w: number; h: number }, children: Child[], extra: Child = {}): Child => ({
  id, kind: 'folder', name, display: 'expanded', shape: 'folder-flat', size: 'medium', contentSize: 'medium',
  placement: box, content: { children }, ...extra
});

async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[], tabExtra: Child = {}, moreTabs: Child[] = []) {
  const p = `m6a${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `fixes A ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children: children(id) }, ...tabExtra }, ...moreTabs]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'm6a.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id };
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
});

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
async function enterEdit(page: Page) {
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}
async function saveDraft(page: Page) {
  const save = page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ });
  await expect(save).toBeEnabled();
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
  await save.click();
  const r = await saved;
  expect(r.status(), await r.text()).toBe(200);
}
async function storedNode(page: Page, dashId: string, nodeId: string) {
  const cfg = await (await page.request.get('/api/config')).json();
  const d = cfg.dashboards.find((x: { id: string }) => x.id === dashId);
  return d.tabs[0].root.children.find((n: { id: string }) => n.id === nodeId);
}
async function openEdit(page: Page, id: string, name: 'Edit folder' | 'Edit tile') {
  await node(page, id).click({ button: 'right', position: { x: 12, y: 12 } });
  await page.getByRole('menuitem', { name: 'Edit' }).click();
  const dlg = page.getByRole('dialog', { name });
  await expect(dlg).toBeVisible();
  return dlg;
}
const boxOf = async (l: Locator) => {
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
};

/**
 * Every visible piece of text in `root` whose contrast is below WCAG AA (4.5:1; 3:1 for large text),
 * computed from the rendered colours: the text colour (its alpha times every ancestor's opacity) over
 * the composited backgrounds behind it. Placeholders of empty fields are checked too.
 */
async function lowContrastText(root: Locator) {
  // Measured once the dialog's opening transition has finished (fully opaque).
  await expect
    .poll(() => root.evaluate((el) => {
      let o = 1;
      for (let e: Element | null = el; e; e = e.parentElement) o *= Number(getComputedStyle(e).opacity);
      return o;
    }))
    .toBe(1);
  return root.evaluate((rootEl) => {
    type C = [number, number, number, number];
    const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
    const parse = (css: string): C => {
      // The browser resolves any CSS colour (color-mix, oklab, named) to pixels for us.
      probe.clearRect(0, 0, 1, 1);
      probe.fillStyle = '#000';
      probe.fillStyle = css;
      probe.fillRect(0, 0, 1, 1);
      const d = probe.getImageData(0, 0, 1, 1).data;
      return [d[0], d[1], d[2], d[3] / 255];
    };
    const over = (top: C, under: C): C => {
      const a = top[3];
      return [0, 1, 2].map((i) => top[i] * a + under[i] * (1 - a)).concat(1) as C;
    };
    const lum = (c: C) => {
      const [r, g, b] = c.slice(0, 3).map((x) => {
        const s = x / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const ratio = (a: C, b: C) => {
      const x = lum(a), y = lum(b);
      return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
    };
    /** The opaque colour behind `el` (its own background included), or null when a background is behind it. */
    const backdrop = (el: Element): C | null => {
      const layers: C[] = [];
      for (let e: Element | null = el; e; e = e.parentElement) {
        const cs = getComputedStyle(e);
        if (cs.backgroundImage && cs.backgroundImage !== 'none') return null;
        const c = parse(cs.backgroundColor);
        if (c[3] > 0) layers.push(c);
        if (c[3] >= 1) break;
      }
      let out: C = [255, 255, 255, 1];
      for (let i = layers.length - 1; i >= 0; i--) out = over(layers[i], out);
      return out;
    };
    const fade = (el: Element) => {
      let o = 1;
      for (let e: Element | null = el; e && e !== document.body; e = e.parentElement) o *= Number(getComputedStyle(e).opacity);
      return o;
    };
    const visible = (el: Element) => {
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      return r.width > 0 && r.height > 0 && cs.visibility !== 'hidden' && cs.display !== 'none' && !el.closest('[hidden]');
    };
    const large = (cs: CSSStyleDeclaration) => {
      const px = parseFloat(cs.fontSize);
      return px >= 24 || (px >= 18.66 && Number(cs.fontWeight) >= 700);
    };
    const bad: string[] = [];
    let checked = 0;
    const check = (el: Element, colour: string, what: string) => {
      const bg = backdrop(el);
      if (!bg) return;
      const cs = getComputedStyle(el);
      const fg = parse(colour);
      const shown = over([fg[0], fg[1], fg[2], fg[3] * fade(el)], bg);
      const r = ratio(shown, bg);
      checked++;
      // A disabled control is dimmed on purpose (Task 17: disabled keeps >= 3:1, the WCAG
      // exemption's floor here); everything else needs AA.
      const off = !!el.closest('button:disabled, [aria-disabled="true"], input:disabled, select:disabled, textarea:disabled');
      const need = off || large(cs) ? 3 : 4.5;
      if (r < need - 0.005) bad.push(`${what} — ${r.toFixed(2)}:1 (needs ${need}) fg ${colour} on rgb(${bg.slice(0, 3).map(Math.round).join(',')})`);
    };
    for (const el of rootEl.querySelectorAll('*')) {
      if (!visible(el)) continue;
      // Visually-hidden controls (the look radios, the switch checkbox) carry no visible text.
      const own = Array.from(el.childNodes).filter((n) => n.nodeType === Node.TEXT_NODE && n.textContent!.trim()).map((n) => n.textContent!.trim()).join(' ');
      if (own) check(el, getComputedStyle(el).color, `"${own.slice(0, 50)}" <${el.tagName.toLowerCase()}${el.className ? '.' + String(el.className).split(' ')[0] : ''}>`);
      if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) {
        if (el.type === 'text' || el.type === 'url' || el.type === 'number' || el.tagName === 'TEXTAREA') {
          if (el.value) check(el, getComputedStyle(el).color, `value of #${el.id || el.name}`);
          else if (el.placeholder) check(el, getComputedStyle(el, '::placeholder').color, `placeholder "${el.placeholder}"`);
        }
      }
      if (el instanceof HTMLSelectElement) check(el, getComputedStyle(el).color, `select #${el.id}`);
    }
    return { bad, checked };
  });
}

const fixture = (id: (s: string) => string) => [
  folder(id('f'), 'Services', { x: 0, y: 0, w: 12, h: 8 }, [kid(id('in1'), 'Inner')], { color: '#0f172a', statusChecksEnabled: null }),
  folder(id('w'), 'Pale', { x: 13, y: 0, w: 8, h: 8 }, [kid(id('in2'), 'Two')], { color: '#ffffff' }),
  kid(id('t'), 'Router', { placement: { x: 0, y: 9, w: 2, h: 2 } })
];

test.describe('the folder dialog order and sections', () => {
  test('the look sits between Icon and the colour and Background; each part is its own section', async ({ page, context }) => {
    const f = await importDash(page, context, fixture);
    await page.goto(f.path);
    await enterEdit(page);
    const dlg = await openEdit(page, f.id('f'), 'Edit folder');
    // A folder with no icon of its own: THE icon field (the tile dialog's) says Choose an icon.
    const icon = dlg.getByRole('button', { name: /Choose an icon/ });
    const look = dlg.getByRole('radiogroup', { name: 'Look' });
    const tabPos = dlg.getByRole('radiogroup', { name: 'Tab position' });
    const colour = dlg.locator('.color-label', { hasText: 'Colour' });
    const bgBtn = dlg.getByRole('button', { name: /^Background/ });
    // Measured in one scroll position (the dialog body scrolls), top to bottom.
    const ys: number[] = [];
    for (const l of [icon, look, tabPos, colour, bgBtn]) ys.push(await l.evaluate((e) => e.getBoundingClientRect().top));
    for (let i = 1; i < ys.length; i++) expect(ys[i], `order step ${i}`).toBeGreaterThan(ys[i - 1]);
    for (const h of ['Look', 'Colour', 'Background', 'Move or copy']) await expect(dlg.getByRole('heading', { name: h, level: 3 })).toBeVisible();

    // The status-check row (with its Disabled hint) and the Background button: separate sections,
    // with clear space between.
    await dlg.getByRole('group', { name: 'Status checks for tiles in this folder' }).getByRole('radio', { name: 'Off' }).check();
    const status = dlg.locator('.status-checks');
    await bgBtn.scrollIntoViewIfNeeded();
    const s = await boxOf(status);
    const b = await boxOf(bgBtn);
    expect(b.y - (s.y + s.height), 'space between the status-check text and the Background button').toBeGreaterThanOrEqual(24);
    const heading = await boxOf(dlg.getByRole('heading', { name: 'Background', level: 3 }));
    expect(heading.y).toBeGreaterThan(s.y + s.height);
    expect(heading.y + heading.height).toBeLessThanOrEqual(b.y);
    const mv = await boxOf(dlg.getByRole('heading', { name: 'Move or copy', level: 3 }));
    expect(mv.y).toBeGreaterThan(b.y + b.height);
  });
});

test.describe('look previews on a light card', () => {
  for (const [which, id] of [['dark (#0f172a)', 'f'], ['white (#ffffff)', 'w']] as const) {
    test(`a ${which} folder: every preview is on a light card and keeps >= 3:1 against it`, async ({ page, context }) => {
      const f = await importDash(page, context, fixture);
      await page.goto(f.path);
      await enterEdit(page);
      const dlg = await openEdit(page, f.id(id), 'Edit folder');
      const cards = dlg.locator('.shape-picker [data-preview-card]');
      await expect(cards).toHaveCount(7);
      // The whole picker in view (the dialog body scrolls): every card is in the one screenshot.
      await dlg.locator('.shape-picker').evaluate((e) => e.scrollIntoView({ block: 'center', behavior: 'instant' }));
      // Measured once the dialog has finished opening (a box taken mid-transition is not where it is drawn).
      await page.evaluate(() => Promise.all(document.getAnimations().map((x) => x.finished.catch(() => undefined))));
      const boxes = [];
      for (let i = 0; i < 7; i++) boxes.push(await boxOf(cards.nth(i)));
      const png = await page.screenshot({ animations: 'disabled', caret: 'hide' });
      const result = await page.evaluate(
        async ({ b64, bxs }) => {
          const img = new Image();
          img.src = `data:image/png;base64,${b64}`;
          await img.decode();
          const c = document.createElement('canvas');
          c.width = img.naturalWidth;
          c.height = img.naturalHeight;
          const ctx = c.getContext('2d', { willReadFrequently: true })!;
          ctx.drawImage(img, 0, 0);
          const scale = img.naturalWidth / window.innerWidth;
          const lum = (r: number, g: number, b: number) =>
            [r, g, b].map((x) => { const s = x / 255; return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4; })
              .reduce((acc, v, i) => acc + v * [0.2126, 0.7152, 0.0722][i], 0);
          return bxs.map((b) => {
            const x0 = Math.round(b.x * scale), y0 = Math.round(b.y * scale);
            const w = Math.round(b.width * scale), h = Math.round(b.height * scale);
            const d = ctx.getImageData(x0, y0, w, h).data;
            // The card's own colour: a pixel just inside its corner padding.
            const k = (Math.round(3 * scale) * w + Math.round(3 * scale)) * 4;
            const card = [d[k], d[k + 1], d[k + 2]];
            const lc = lum(card[0], card[1], card[2]);
            let best = 1;
            for (let i = 0; i < d.length; i += 4) {
              const l = lum(d[i], d[i + 1], d[i + 2]);
              best = Math.max(best, (Math.max(l, lc) + 0.05) / (Math.min(l, lc) + 0.05));
            }
            return { card, cardLum: lc, best };
          });
        },
        { b64: png.toString('base64'), bxs: boxes }
      );
      for (const [i, r] of result.entries()) {
        expect(r.cardLum, `preview ${i}: the card is light (${r.card})`).toBeGreaterThan(0.75);
        expect(r.best, `preview ${i}: the shape reaches 3:1 against its card`).toBeGreaterThanOrEqual(3);
      }
    });
  }
});

// The audit runs on EVERY theme preset, light and dark — the gradient
// presets (an accent that is a gradient, so never a text background) and the coloured dark ones
// (ocean, forest) included.
const PRESETS = ['default', 'metallic', 'modern', 'subtle', 'cyberpunk', 'sunset', 'ocean', 'forest'] as const;

/** The dialog's Save button: an opaque fill, and its label >= 4.5:1 on it. */
async function saveButtonContrast(dlg: Locator) {
  return dlg.locator('.modal-actions .btn-primary').first().evaluate((el) => {
    const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
    const px = (css: string) => {
      probe.clearRect(0, 0, 1, 1);
      probe.fillStyle = '#000';
      probe.fillStyle = css;
      probe.fillRect(0, 0, 1, 1);
      return Array.from(probe.getImageData(0, 0, 1, 1).data);
    };
    const lum = (c: number[]) => {
      const [r, g, b] = c.slice(0, 3).map((x) => {
        const s = x / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const cs = getComputedStyle(el);
    const bg = px(cs.backgroundColor), fg = px(cs.color);
    const x = lum(bg), y = lum(fg);
    return { alpha: bg[3], image: cs.backgroundImage, ratio: (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05) };
  });
}

test.describe('text contrast in the Edit folder and Edit tile dialogs', () => {
  for (const preset of PRESETS) for (const theme of ['dark', 'light'] as const) {
    test(`${preset} preset, ${theme} theme: no text below 4.5:1 (the status-check hints included)`, async ({ page, context }) => {
      await page.addInitScript(([t, p]) => {
        localStorage.setItem('hops_theme', t);
        localStorage.setItem('hops_theme_preset', p);
      }, [theme, preset]);
      const f = await importDash(page, context, fixture);
      await page.goto(f.path);
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await enterEdit(page);

      const folderDlg = await openEdit(page, f.id('f'), 'Edit folder');
      // Disabled shows the folder's status-check hint: it is checked for contrast too.
      await folderDlg.getByRole('radio', { name: 'Off' }).check();
      await expect(folderDlg.getByTestId('status-gate-hint')).toBeVisible();
      // A shape that warns: the contrast warning text is itself readable.
      await folderDlg.getByRole('radio', { name: 'Dark', exact: true }).check();
      await expect(folderDlg.locator('[data-contrast-warning]')).toBeVisible();
      const a = await lowContrastText(folderDlg);
      expect(a.checked, 'texts checked in Edit folder').toBeGreaterThan(25);
      expect(a.bad, 'Edit folder text below AA').toEqual([]);
      const save = await saveButtonContrast(folderDlg);
      expect(save.alpha, 'Edit folder Save has an opaque fill').toBe(255);
      expect(save.image, 'Edit folder Save is a solid fill').toBe('none');
      expect(save.ratio, 'Edit folder Save label').toBeGreaterThanOrEqual(4.5);
      await folderDlg.getByRole('button', { name: 'Cancel' }).click();
      await expect(folderDlg).toHaveCount(0);

      const tileDlg = await openEdit(page, f.id('t'), 'Edit tile');
      await expect(tileDlg.getByRole('group', { name: 'Status check' }).getByRole('radio', { name: 'Off' })).toBeChecked();
      const b = await lowContrastText(tileDlg);
      expect(b.checked, 'texts checked in Edit tile').toBeGreaterThan(15);
      expect(b.bad, 'Edit tile text below AA').toEqual([]);
      const tsave = await saveButtonContrast(tileDlg);
      expect(tsave.alpha, 'Edit tile Save has an opaque fill').toBe(255);
      expect(tsave.ratio, 'Edit tile Save label').toBeGreaterThanOrEqual(4.5);
    });
  }
});

test.describe('the folder background is backgrounds only', () => {
  test('the picker offers "No background of its own" / "Its own background" with Image and Slideshow only', async ({ page, context }) => {
    const f = await importDash(page, context, fixture);
    await page.goto(f.path);
    await enterEdit(page);
    const dlg = await openEdit(page, f.id('f'), 'Edit folder');
    await expect(dlg.locator('.background-status')).toHaveText(/No background of its own — shows what's behind/);
    await dlg.getByRole('button', { name: /^Background/ }).click();
    const picker = page.getByRole('dialog', { name: 'Folder background' });
    await expect(picker.getByRole('radio', { name: "No background of its own — show what's behind" })).toBeChecked();
    await expect(picker.getByRole('radio', { name: /^Same as/ })).toHaveCount(0);
    await picker.getByRole('radio', { name: 'Its own background' }).check();
    const types = picker.getByRole('group', { name: /Background type/ }).getByRole('button');
    await expect(types).toHaveText(['Image', 'Slideshow']);
    await expect(picker.getByRole('button', { name: /^Colour$/ })).toHaveCount(0);
    await expect(picker.getByRole('button', { name: /^None$/ })).toHaveCount(0);
    // Its own background with nothing chosen: refused visibly.
    await picker.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(picker.getByRole('alert')).toContainText(/Choose a background/);
    await expect(picker).toBeVisible();
  });

  test('the tab picker keeps None, Color, Image and Slideshow', async ({ page, context }) => {
    const f = await importDash(page, context, fixture);
    await page.goto(f.path);
    await enterEdit(page);
    await page.getByRole('tab', { name: 'Switch to Main tab' }).dblclick();
    const tabDlg = page.getByRole('dialog', { name: 'Edit tab' });
    await tabDlg.getByRole('button', { name: 'Background…' }).click();
    const picker = page.getByRole('dialog', { name: 'Tab background' });
    await expect(picker.getByRole('group', { name: /Background type/ }).getByRole('button')).toHaveText(['None', 'Colour', 'Image', 'Slideshow']);
  });

  test('a stored colour background keeps rendering, is shown, and "Use as folder colour" saves it as the folder colour', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('c'), 'Old', { x: 0, y: 0, w: 10, h: 8 }, [kid(id('ci'), 'Inside')], {
        shape: 'rounded', background: { type: 'color', value: '#c82828', opacity: 0.7 }
      }),
      kid(id('t'), 'Anchor', { placement: { x: 12, y: 0, w: 2, h: 2 } })
    ]);
    await page.goto(f.path);
    // Still drawn: the folder surface shows the stored colour.
    const surface = node(page, f.id('c')).locator('.folder-surface .background-root').first();
    await expect(surface).toHaveCount(1);
    await enterEdit(page);

    let dlg = await openEdit(page, f.id('c'), 'Edit folder');
    // Owner ruling (Task 74 fix round 1): never a colour's code or name in what is shown.
    await expect(dlg.getByText('Colour background (set the folder colour instead)')).toBeVisible();
    await expect(dlg.getByText(/#c82828/)).toHaveCount(0);
    // The picker shows it as its own choice, ticked; Cancel changes nothing.
    await dlg.getByRole('button', { name: /^Background/ }).click();
    const picker = page.getByRole('dialog', { name: 'Folder background' });
    await expect(picker.getByRole('radio', { name: 'Colour background (set the folder colour instead)' })).toBeChecked();
    await expect(picker.getByText(/#c82828/)).toHaveCount(0);
    await picker.getByRole('button', { name: 'Cancel' }).click();
    // Saving the dialog untouched keeps it exactly.
    await dlg.getByRole('textbox', { name: /^Name/ }).fill('Old one');
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await saveDraft(page);
    let stored = await storedNode(page, f.id('dash'), f.id('c'));
    expect(stored.name).toBe('Old one');
    expect(stored.background).toEqual({ type: 'color', value: '#c82828', opacity: 0.7 });

    // One click: the colour becomes the folder colour, the background goes, saved as one change.
    dlg = await openEdit(page, f.id('c'), 'Edit folder');
    await dlg.getByRole('button', { name: 'Use as folder colour' }).click();
    await expect(dlg.getByRole('status').filter({ hasText: 'Folder colour set from its colour background, at 70% opacity' })).toBeVisible();
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await saveDraft(page);
    stored = await storedNode(page, f.id('dash'), f.id('c'));
    expect(stored.color).toBe('#c82828');
    expect(stored.opacity).toBe(0.7);
    expect(stored).not.toHaveProperty('background');
    await expect(node(page, f.id('c')).locator('.folder-surface .background-root')).toHaveCount(0);
  });
});

// Items 16, 18 and 19 (3.1 polish F1): one Auto text rule for tiles and folders, an outlined folder
// keeps Text colour (hides only Background opacity), and the tile dialog matches the folder dialog.
const blue = (id: (s: string) => string) => [
  folder(id('f'), 'Blue folder', { x: 0, y: 0, w: 12, h: 8 }, [kid(id('in1'), 'Inner')], { color: '#3b82f6', shape: 'rounded' }),
  folder(id('o'), 'Outlined', { x: 13, y: 0, w: 8, h: 8 }, [kid(id('in2'), 'Two')], { color: '#3b82f6', shape: 'folder-outline', opacity: 0.3 }),
  kid(id('t'), 'Blue tile', { color: '#3b82f6', url: 'https://blue.example.lan/', placement: { x: 0, y: 9, w: 2, h: 2 } })
];

test.describe('one text colour rule, outlined folders and matching dialogs', () => {
  // Batch B 2 (option A): APCA picks white on this blue, and the colour is DRAWN 12% darker so white
  // reaches 4.5:1 — on the tile and the folder alike; the stored colour is unchanged.
  test('the same blue gives white text on a tile and on a folder, both drawn in the same darker blue', async ({ page, context }) => {
    const f = await importDash(page, context, blue);
    await page.goto(f.path);
    const tileName = node(page, f.id('t')).locator('.title');
    await expect(tileName).toHaveCSS('color', 'rgb(255, 255, 255)');
    await expect(page.locator(`[aria-label="Blue folder folder"]`)).toHaveCSS('color', 'rgb(255, 255, 255)');
    await expect(node(page, f.id('t')).locator('.entry-bg')).toHaveCSS('background-color', 'rgb(52, 114, 216)');
    await expect(node(page, f.id('f')).locator('.folder-surface-color').first()).toHaveCSS('background-color', 'rgb(52, 114, 216)');
    expect((await storedNode(page, f.id('dash'), f.id('t'))).color).toBe('#3b82f6');
    expect((await storedNode(page, f.id('dash'), f.id('f'))).color).toBe('#3b82f6');
  });

  // Batch B 1: a folder with no colour inside a coloured one draws the theme surface, so its Auto text
  // is the theme's text, not the coloured parent's.
  test('a closed folder with no colour inside a violet one shows the theme text, not the parent\'s', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('v'), 'Services', { x: 0, y: 0, w: 12, h: 8 }, [
        { ...folder(id('n'), 'New folder', { x: 0, y: 0, w: 4, h: 4 }, [kid(id('in3'), 'Deep')], { shape: 'folder-flat' }), display: 'collapsed', placement: undefined }
      ], { color: '#8b5cf6', shape: 'rounded' })
    ]);
    await page.goto(f.path);
    await expect(page.locator(`[aria-label="Services folder"]`)).toHaveCSS('color', 'rgb(255, 255, 255)');
    const theme = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--text-primary').trim());
    expect(theme).toBe('#f1f5f9');
    await expect(node(page, f.id('n')).locator('.folder-collapsed-tile')).toHaveCSS('color', 'rgb(241, 245, 249)');
  });

  test('an outlined folder keeps Text colour (no contrast number) and hides only Background opacity', async ({ page, context }) => {
    const f = await importDash(page, context, blue);
    await page.goto(f.path);
    await enterEdit(page);
    const dlg = await openEdit(page, f.id('o'), 'Edit folder');
    await expect(dlg.locator('[data-outline-note]')).toHaveText('An outlined folder is see-through, so its colour draws the outline only and it has no background opacity.');
    await expect(dlg.getByRole('slider', { name: /Background opacity/ })).toHaveCount(0);
    const text = dlg.getByRole('group', { name: 'Text colour' });
    await expect(text).toBeVisible();
    await text.getByRole('radio', { name: 'Light' }).check();
    await expect(dlg.locator('[data-contrast-warning]')).toHaveCount(0);
    await dlg.getByRole('textbox', { name: 'Description' }).fill('Things with a line round them');
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toHaveCount(0);
    await expect(page.locator(`[aria-label="Outlined folder"]`)).toHaveCSS('color', 'rgb(255, 255, 255)');
    await saveDraft(page);
    const stored = await storedNode(page, `${f.id('dash')}`, f.id('o'));
    expect(stored).toMatchObject({ textColor: 'light', description: 'Things with a line round them', opacity: 0.3 });
    // Any other look shows Background opacity again.
    const again = await openEdit(page, f.id('f'), 'Edit folder');
    await expect(again.getByRole('slider', { name: /^Background opacity/ })).toBeVisible();
  });

  test('the tile dialog has the folder dialog sections, Text colour with its warning, and Duplicate', async ({ page, context }) => {
    const f = await importDash(page, context, blue);
    await page.goto(f.path);
    await enterEdit(page);
    const dlg = await openEdit(page, f.id('t'), 'Edit tile');
    for (const h of ['Colour', 'Display', 'Move or copy']) await expect(dlg.getByRole('heading', { name: h, level: 3 })).toBeVisible();
    await expect(dlg.getByLabel('Description')).toBeVisible();
    await expect(dlg.getByLabel('When clicked, open')).toBeVisible();
    const text = dlg.getByRole('group', { name: 'Text colour' });
    await expect(text.getByRole('radio', { name: 'Auto' })).toBeChecked();
    // Light is Auto's pick on this blue (drawn darker to 4.5:1): no warning. Dark is not Auto's pick
    // but black is 5.7:1 on the stored blue: no warning either.
    await text.getByRole('radio', { name: 'Light' }).check();
    await expect(dlg.locator('[data-contrast-warning]')).toHaveCount(0);
    await text.getByRole('radio', { name: 'Dark' }).check();
    await expect(dlg.locator('[data-contrast-warning]')).toHaveCount(0);
    // Slate: Auto is white; Dark (black, 4.4:1) is not Auto's pick and is below 4.5:1, so it warns.
    await dlg.getByRole('button', { name: 'Slate', exact: true }).click();
    await expect(dlg.locator('[data-contrast-warning]')).toContainText('contrast 4.4:1');
    await text.getByRole('radio', { name: 'Light' }).check();
    await expect(dlg.locator('[data-contrast-warning]')).toHaveCount(0);
    await text.getByRole('radio', { name: 'Dark' }).check();
    await dlg.getByRole('button', { name: 'Blue', exact: true }).click();
    await expect(dlg.locator('[data-contrast-warning]')).toHaveCount(0);
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toHaveCount(0);
    await saveDraft(page);
    expect(await storedNode(page, f.id('dash'), f.id('t'))).toMatchObject({ textColor: 'dark' });
    // Dark (not Auto's pick) draws the stored colour unchanged.
    await expect(node(page, f.id('t')).locator('.entry-bg')).toHaveCSS('background-color', 'rgb(59, 130, 246)');

    const again = await openEdit(page, f.id('t'), 'Edit tile');
    await again.getByRole('button', { name: /^Duplicate/ }).click();
    await expect(again).toHaveCount(0);
    // The copy is named "Blue tile (Copy)" (Task 31).
    await expect(page.locator('.tab-canvas').getByText('Blue tile', { exact: true })).toHaveCount(1);
    await expect(page.locator('.tab-canvas').getByText('Blue tile (Copy)', { exact: true })).toHaveCount(1);
  });
});

// Fix round 1: a coloured tab's name follows the same rule, open, hovered and on a phone; the Tab
// dialog has the same Text colour control and warning.
test.describe('coloured tabs use the one text colour rule', () => {
  // Batch B 2 (option A): orange gets white text (APCA), its fill drawn 24% darker so white reaches 4.5:1.
  test('an orange tab shows white text on the orange drawn darker; Light (Auto\'s pick) looks the same, without a warning', async ({ page, context }) => {
    const f = await importDash(page, context, blue, { color: '#f97316' });
    await page.goto(f.path);
    const tab = page.locator(`[data-tab-button="${f.id('tab')}"]`);
    await expect(tab).toHaveCSS('color', 'rgb(255, 255, 255)');
    expect(await tab.evaluate((e) => getComputedStyle(e).getPropertyValue('--tab-bg').trim())).toBe('#bd5711');
    await enterEdit(page);
    await tab.dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit tab' });
    const text = dlg.getByRole('group', { name: 'Text colour' });
    await text.getByRole('radio', { name: 'Light' }).check();
    await expect(dlg.locator('[data-contrast-warning]')).toHaveCount(0);
    await text.getByRole('radio', { name: 'Dark' }).check();
    await expect(dlg.locator('[data-contrast-warning]')).toHaveCount(0); // black is 7.5:1 on orange
  });
  test('an amber tab shows black text open, hovered and on a phone; its dialog warns about Light', async ({ page, context }) => {
    const f = await importDash(page, context, blue, { color: '#f59e0b' });
    await page.goto(f.path);
    const tab = page.locator(`[data-tab-button="${f.id('tab')}"]`);
    await expect(tab).toHaveClass(/active/);
    await expect(tab).toHaveCSS('color', 'rgb(0, 0, 0)');
    await expect(tab).toHaveCSS('filter', 'none');
    await tab.hover();
    await expect(tab).toHaveCSS('color', 'rgb(0, 0, 0)');
    await expect(tab).toHaveCSS('filter', 'none');
    await page.setViewportSize({ width: 390, height: 800 });
    await expect(tab).toHaveCSS('color', 'rgb(0, 0, 0)');
    await page.setViewportSize({ width: 1280, height: 720 });

    await enterEdit(page);
    await tab.dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit tab' });
    await expect(dlg).toBeVisible();
    const text = dlg.getByRole('group', { name: 'Text colour' });
    await expect(text.getByRole('radio', { name: 'Auto' })).toBeChecked();
    await text.getByRole('radio', { name: 'Light' }).check();
    await expect(dlg.locator('[data-contrast-warning]')).toBeVisible();
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toHaveCount(0);
    await expect(tab).toHaveCSS('color', 'rgb(255, 255, 255)');
  });
});

// Fix round 2: hover shows on the light theme; an unreadable tab colour says why in visible text and
// keeps the focus ring.
test.describe('coloured tabs: hover on light, unreadable colours', () => {
  test('light theme: hovering a coloured tab changes its border to one that stands out from the page', async ({ page, context }) => {
    await page.addInitScript(() => localStorage.setItem('hops_theme', 'light'));
    const f = await importDash(page, context, blue, {}, [
      { id: `amber-${Date.now().toString(36)}`, name: 'Amber', order: 1, color: '#f59e0b', root: { columns: 24, children: [] } }
    ]);
    await page.goto(f.path);
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    // The coloured tab is not the open one: only hover changes its border.
    const tab = page.getByRole('tab', { name: 'Switch to Amber tab' });
    await expect(tab).not.toHaveClass(/active/);
    const before = await tab.evaluate((e) => getComputedStyle(e).borderTopColor);
    await tab.hover();
    await expect.poll(() => tab.evaluate((e) => getComputedStyle(e).borderTopColor)).not.toBe(before);
    const after = await tab.evaluate((e) => getComputedStyle(e).borderTopColor);
    expect(after).not.toMatch(/rgba?\(255, 255, 255/);
  });

  test('edit mode: an unreadable tab colour is named in visible text, and the tab keeps its focus ring', async ({ page, context }) => {
    const f = await importDash(page, context, blue, { color: 'bluish' });
    await page.goto(f.path);
    await expect(page.getByText(/can't be read/)).toHaveCount(0);
    await enterEdit(page);
    const note = page.getByRole('status').filter({ hasText: `"Main" tab: its colour can't be read, so the theme colour shows.` });
    await expect(note).not.toContainText('bluish'); // never a colour's name (owner ruling)
    await expect(note).toBeVisible();
    const tab = page.locator(`[data-tab-button="${f.id('tab')}"]`);
    await expect(tab).toHaveAttribute('aria-describedby', (await note.getAttribute('id'))!);
    await tab.focus();
    await page.keyboard.press('ArrowRight'); // keyboard use: focus-visible applies
    await tab.focus();
    const ring = await tab.evaluate((e) => getComputedStyle(e).outlineStyle);
    expect(ring).not.toBe('none');
  });
});
