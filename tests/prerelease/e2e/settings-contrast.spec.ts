// Settings polish: every Settings page and dialog is readable on EVERY theme preset × light/dark, and
// hover never restyles a disabled or non-interactive element.
// - Text >= 4.5:1 (large text >= 3:1); disabled controls' text >= 3:1; placeholders and field
//   borders >= 3:1 — each against what is really behind it (translucent layers composited).
// - Hovering a disabled button changes nothing: its computed colours, and those of the key chips
//   beside it, are identical before and after.
// One browser page; per page the theme is switched in place (the store's tokens on <html>, as
// applyThemePreset does), not by reloading. Every token comes from HOPS's own colour rules
// (frontend/src/lib/stores/themeColours.ts), and each page first checks that what the app painted
// on <html> is exactly what the spec builds.
import { test, expect, type Page } from './fixtures';
import { refuseOutsideHops } from './outsideHops';
import { themeTokens, themePresets } from '../../../frontend/src/lib/stores/themeColours';
import { createDashboardViaUI, deleteDashboardsNamed, uniqueName, closeContext } from '../helpers';

const PRESETS = ['default', 'metallic', 'modern', 'subtle', 'cyberpunk', 'sunset', 'ocean', 'forest'];
const MODES = ['dark', 'light'] as const;

/** Every token the theme store sets for each preset and mode, built by HOPS's own colour rules (nothing copied). */
function presetTokens(): Record<string, Record<string, Record<string, string>>> {
  const out: Record<string, Record<string, Record<string, string>>> = {};
  for (const id of PRESETS) {
    out[id] = {};
    for (const mode of MODES) {
      const t = themeTokens(id, mode);
      if (!t) throw new Error(`themeColours.ts: no preset "${id}"`);
      out[id][mode] = { ...t };
      if (themePresets[id].gradient) out[id][mode]['data-gradient'] = '1';
    }
  }
  return out;
}

/** --… properties other stores set on <html> that are not theme colours (textSize.ts: the Text size setting). */
const NOT_THEME_TOKENS = new Set(['--text-size-base', '--text-size-scale']);

/**
 * What the app itself painted on <html> (applyThemePreset) must be exactly what presetTokens() builds:
 * the same token names and the same values. A token the app sets that the spec doesn't build fails here,
 * so the sweep can never again measure a stale app.css default in place of a preset's colour.
 */
async function expectSameTokensAsApp(page: Page, where: string) {
  const painted = await page.evaluate(() => {
    const root = document.documentElement;
    const props: Record<string, string> = {};
    for (const k of Array.from(root.style)) if (k.startsWith('--')) props[k] = root.style.getPropertyValue(k).trim();
    const preset = localStorage.getItem('hops_theme_preset') || 'default';
    return { mode: root.getAttribute('data-theme'), preset, props };
  });
  const mode = painted.mode === 'light' ? 'light' : 'dark';
  const built = themeTokens(painted.preset, mode);
  expect(built, `${where}: the app's preset "${painted.preset}" is unknown to themeColours.ts`).not.toBeNull();
  const appThemeProps = Object.fromEntries(Object.entries(painted.props).filter(([k]) => !NOT_THEME_TOKENS.has(k)));
  expect(appThemeProps, `${where}: the tokens the app set on <html> (${painted.preset}, ${mode}) differ from what the spec builds`)
    .toEqual(Object.fromEntries(Object.entries(built!).map(([k, v]) => [k, String(v)])));
}

async function applyTheme(page: Page, mode: string, tokens: Record<string, string>) {
  await page.evaluate(([m, t]) => {
    const root = document.documentElement;
    root.setAttribute('data-theme', m);
    root.removeAttribute('style');
    for (const [k, v] of Object.entries(t)) if (k.startsWith('--')) root.style.setProperty(k, v);
    if (t['data-gradient']) root.setAttribute('data-gradient-theme', 'true');
    else root.removeAttribute('data-gradient-theme');
  }, [mode, tokens] as const);
}

type Finding = { ratio: number; min: number; what: string };

/** Measures every visible text, field border and placeholder under `scope`. */
async function audit(page: Page, scope: string): Promise<Finding[]> {
  return page.evaluate((sel) => {
    const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
    const rgba = (css: string): number[] => {
      probe.clearRect(0, 0, 1, 1);
      probe.fillStyle = 'rgba(0,0,0,0)';
      probe.fillStyle = css;
      probe.fillRect(0, 0, 1, 1);
      const d = Array.from(probe.getImageData(0, 0, 1, 1).data);
      return d[3] === 0 ? [0, 0, 0, 0] : [d[0], d[1], d[2], d[3] / 255];
    };
    const over = (t: number[], u: number[]) => [0, 1, 2].map((i) => t[i] * t[3] + u[i] * (1 - t[3])).concat(1);
    /** The opaque colour behind `start` (its own background included); null over a gradient/image. */
    const behind = (start: Element | null): number[] | null => {
      const layers: number[][] = [];
      for (let e = start; e; e = e.parentElement) {
        const cs = getComputedStyle(e);
        if (cs.backgroundImage !== 'none') return null;
        const c = rgba(cs.backgroundColor);
        if (c[3] > 0) layers.push(c);
        if (c[3] >= 1) break;
      }
      let acc = [255, 255, 255, 1];
      if (layers.length && layers[layers.length - 1][3] >= 1) acc = layers.pop()!;
      for (let i = layers.length - 1; i >= 0; i--) acc = over(layers[i], acc);
      return acc;
    };
    const lum = (c: number[]) => {
      const [r, g, b] = c.slice(0, 3).map((x) => {
        const s = x / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const ratio = (fgCss: string, bg: number[], alpha: number) => {
      const f = rgba(fgCss);
      const fg = over([f[0], f[1], f[2], f[3] * alpha], bg);
      const x = lum(fg), y = lum(bg);
      return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
    };
    const opacityOf = (el: Element) => {
      let o = 1;
      for (let e: Element | null = el; e; e = e.parentElement) o *= Number(getComputedStyle(e).opacity);
      return o;
    };
    const name = (el: Element) => {
      const t = (el.textContent || (el as HTMLInputElement).placeholder || '').trim().slice(0, 40);
      return `<${el.tagName.toLowerCase()}${el.className && typeof el.className === 'string' ? '.' + el.className.split(' ')[0] : ''}> "${t}"`;
    };
    const out: { ratio: number; min: number; what: string }[] = [];
    const root = document.querySelector(sel);
    if (!root) return [{ ratio: 0, min: 1, what: `scope ${sel} not found` }];
    for (const el of Array.from(root.querySelectorAll('*'))) {
      if (el.closest('svg, option, [aria-hidden="true"], .visually-hidden, .sr-only')) continue;
      const r = el.getBoundingClientRect();
      if (r.width < 2 || r.height < 2) continue;
      const cs = getComputedStyle(el);
      if (cs.visibility !== 'visible' || !(el as HTMLElement).checkVisibility?.({ opacityProperty: true })) continue;
      const alpha = opacityOf(el);
      if (alpha < 0.05) continue;
      const disabled = !!el.closest(':disabled, [aria-disabled="true"]');
      const hasText = Array.from(el.childNodes).some((n) => n.nodeType === 3 && n.textContent!.trim() !== '');
      const isField = el.matches('input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=color]):not([type=file]):not([type=hidden]), textarea, select');
      if (hasText || (isField && (el as HTMLInputElement).value)) {
        const bg = behind(el);
        if (bg) {
          const px = parseFloat(cs.fontSize);
          const large = px >= 24 || (px >= 18.66 && Number(cs.fontWeight) >= 700);
          const min = disabled || large ? 3 : 4.5;
          out.push({ ratio: ratio(cs.color, bg, alpha), min, what: `${disabled ? 'disabled ' : ''}text ${name(el)} ${cs.color}` });
        }
      }
      if (isField && !disabled) {
        const outside = behind(el.parentElement);
        if (outside && cs.borderTopStyle !== 'none' && parseFloat(cs.borderTopWidth) > 0) {
          out.push({ ratio: ratio(cs.borderTopColor, outside, alpha), min: 3, what: `field border ${name(el)} ${cs.borderTopColor}` });
        }
        const ph = (el as HTMLInputElement).placeholder;
        const inside = behind(el);
        if (ph && inside) {
          const p = getComputedStyle(el, '::placeholder');
          out.push({ ratio: ratio(p.color, inside, alpha * Number(p.opacity || '1')), min: 3, what: `placeholder ${name(el)} ${p.color}` });
        }
      }
    }
    return out;
  }, scope);
}

/**
 * The Time zone map's drawing (Task 185: a clean map, the chosen and the pointed hour shaded with no outline): the
 * chosen hour's land and column against the plain land and sea, 3:1 or more; the pointed hour's grey, 1.3:1 or more;
 * and the hours' words along the bottom on their shading, 4.5:1 or more.
 */
async function mapContrast(page: Page): Promise<Finding[]> {
  return page.evaluate(() => {
    const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
    const rgb = (css: string): number[] => {
      probe.clearRect(0, 0, 1, 1);
      probe.fillStyle = css;
      probe.fillRect(0, 0, 1, 1);
      return Array.from(probe.getImageData(0, 0, 1, 1).data).slice(0, 3);
    };
    const lum = (c: number[]) => {
      const [r, g, b] = c.map((x) => {
        const v = x / 255;
        return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const ratio = (a: number[], b: number[]) => {
      const x = lum(a), y = lum(b);
      return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
    };
    const map = document.querySelector('[data-testid="zone-map"]')!;
    const sea = rgb(getComputedStyle(map.querySelector('[data-testid="zone-map-frame"]')!).backgroundColor);
    // Task 185 (owner, 2026-11-26: clean and simple): no outline on anything, so the tints themselves set the hour
    // apart: the chosen hour's land against the plain land, and its column against the plain sea, 3:1 or more. The
    // pointed hour's quieter grey is measured too, at 1.3:1 (the owner asked for it "clearly visible but quieter";
    // nothing depends on it alone: the row's label says the hour chosen).
    const fillOf = (sel: string) => {
      const el = map.querySelector(sel);
      return el ? rgb(getComputedStyle(el).fill) : null;
    };
    const land = fillOf('[data-testid="zone-map-land"]')!;
    const out: { ratio: number; min: number; what: string }[] = [];
    for (const [what, sel, ground, min] of [
      ["the chosen hour's land", 'path.band-land', land, 3],
      ["the chosen hour's column", '[data-testid="zone-map-chosen-strip"]', sea, 3],
      ["the pointed hour's land", 'path.lit-land', land, 1.3],
      ["the pointed hour's column", '[data-testid="zone-map-lit-strip"]', sea, 1.3]
    ] as [string, string, number[], number][]) {
      const fill = fillOf(sel);
      // Review 1, finding 8: a shading not found is a finding, never passed over.
      if (!fill) out.push({ ratio: 0, min, what: `${what} wasn't found on the map (${sel}), so it couldn't be measured` });
      else out.push({ ratio: ratio(fill, ground), min, what: `${what} rgb(${fill.join(', ')}) against the plain ${ground === sea ? 'sea' : 'land'}` });
    }
    // The hours along the bottom: the pointed and the chosen one's words on their shading, 4.5:1 or more.
    for (const sel of ['.hour.on', '.hour.chosen']) {
      const el = map.querySelector(sel);
      if (!el) {
        out.push({ ratio: 0, min: 4.5, what: `the hour's cell (${sel}) wasn't found, so its words couldn't be measured` });
        continue;
      }
      const st = getComputedStyle(el);
      out.push({ ratio: ratio(rgb(st.color), rgb(st.backgroundColor)), min: 4.5, what: `the hour's words ${st.color} on its shading ${st.backgroundColor} (${sel})` });
    }
    return out;
  });
}

const LOOK = ['color', 'backgroundColor', 'borderTopColor', 'opacity', 'boxShadow', 'filter', 'outlineColor'] as const;

/** Hovers each disabled button (up to 4) in `scope`; nothing it or its row's key chips show may change. */
async function hoverDisabledChangesNothing(page: Page, scope: string, where: string) {
  const buttons = page.locator(`${scope} button:disabled`);
  const n = Math.min(await buttons.count(), 4);
  for (let i = 0; i < n; i++) {
    const b = buttons.nth(i);
    if (!(await b.isVisible())) continue;
    const snap = () => b.evaluate((el, keys) => {
      const row = el.closest('.row') ?? el.parentElement!;
      const pick = (e: Element) => Object.fromEntries(keys.map((k) => [k, getComputedStyle(e)[k as keyof CSSStyleDeclaration] as string]));
      return { button: pick(el), chips: Array.from(row.querySelectorAll('code')).map(pick) };
    }, [...LOOK]);
    await page.mouse.move(1, 1);
    await page.waitForTimeout(260); // past any transition
    const before = await snap();
    await b.hover({ force: true });
    await page.waitForTimeout(260);
    const after = await snap();
    expect.soft(after, `${where}: hovering disabled button #${i} changed its look`).toEqual(before);
  }
  await page.mouse.move(1, 1);
}

const made: string[] = [];
test.afterAll(async ({ browser }) => {
  if (!made.length) return;
  const context = await browser.newContext({ storageState: 'auth.json' });
  const page = await context.newPage();
  await deleteDashboardsNamed(page, made);
  await closeContext(context);
});

test('every Settings page and dialog is readable on every preset × mode; hover leaves disabled controls alone', async ({ page }, testInfo) => {
  test.setTimeout(300_000);
  // Nothing may leave HOPS (Task 171): refused, and checked at the end.
  const outside = await refuseOutsideHops(page, String(testInfo.project.use.baseURL));
  // Discovery pages show their scan badge, its results and "Create detector" rows only when there is a scan,
  // which otherwise depends on what earlier tests left behind. Supply the latest scan (the wire's shape, every list
  // present), so every run checks them.
  const now = new Date().toISOString();
  const edits = { name: '', url: '', description: '', icon: '', colour: '', textColour: '', iconBacking: '', awayUrl: '',
    checkTimeoutSeconds: 0, checkMustContain: '', upCodes: [], edited: false };
  const row = (id: number, detector: string, name: string, confidence: string) => ({
    id, host: '192.0.2.5', hostName: '', port: 8080 + id, url: `http://192.0.2.5:${8080 + id}/`, detector, confidence,
    category: 'other', name, description: '', icon: '', pageIconUrl: '', httpCode: 200, server: '', nameSource: '',
    fileAddress: '', noSiteName: '', pathWord: false, paths: [], behind: [], choice: 'none', edits, added: false,
    pageIconHeld: false });
  const unidentified = row(1, 'generic/http', 'Web service on 192.0.2.5', 'low');
  const scan = { source: 'network', ranges: '192.0.2.0/28', intensity: 'light', state: 'complete', startedAt: now,
    finishedAt: now, progressTotal: 16, progressDone: 16, warningsLost: false,
    results: [row(0, 'core/pihole', 'Pi-hole', 'high'), unidentified], leftOut: [], slowHosts: [], fileEntries: [],
    fileGroupCounts: {}, warnings: [], privateEntriesLeftOut: false, icons: [] };
  await page.route((u) => u.pathname === '/api/discovery/scan', (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: { scan } }) : route.fallback());
  await page.route((u) => u.pathname === '/api/discovery/scan/diagnostics', (route) =>
    route.fulfill({ json: {
      scan, unidentified: [unidentified], summary: [{ detector: 'core/pihole', name: 'Pi-hole', count: 1, hosts: 1 }],
      gatewayLines: [], slowHostLines: []
    } }));
  const tokens = presetTokens();
  const findings: Finding[] = [];

  async function sweep(where: string, scope = 'body') {
    await page.mouse.move(1, 1);
    for (const mode of MODES) {
      for (const preset of PRESETS) {
        await applyTheme(page, mode, tokens[preset][mode]);
        for (const f of await audit(page, scope)) {
          findings.push({ ...f, what: `${where} ${mode}/${preset}: ${f.what}` });
        }
      }
      await applyTheme(page, mode, tokens.default[mode]);
      await hoverDisabledChangesNothing(page, scope, `${where} ${mode}`);
    }
  }

  // Colours are read the instant a theme is applied: no transition may be mid-way.
  const noMotion = () => page.addStyleTag({ content: '*,*::before,*::after{transition:none!important;animation:none!important}' });

  async function visit(url: string, heading: string | RegExp) {
    await page.goto(url);
    await noMotion();
    await expect(page.getByRole('heading', { name: heading, level: 2 }).first()).toBeVisible();
    await page.waitForTimeout(400);
    await expectSameTokensAsApp(page, url);
  }

  await visit('/settings/dashboards', 'Dashboards');
  await sweep('Dashboards');
  await visit('/settings/icons', /Icons/);
  // The one list (rework 3.4) is drawn with its built-in icons before the sweep.
  await expect(page.getByRole('list', { name: 'Icons', exact: true }).locator(':scope > li[data-picture-ref]').filter({ hasText: 'Built-in' }).first()).toBeVisible();
  await sweep('Icons');
  await visit('/settings/global', 'Global settings');
  await expect(page.locator('section.group').first()).toBeVisible();
  await sweep('Global settings');
  // The Time zone map (Tasks 175, 182 and 185, always shown under its row): its text in the sweep, and its drawing
  // measured on its own (the sweep leaves out svg): the chosen and the pointed hour's shading against the plain land
  // and sea, and the hours' words on their shading, in every preset and mode.
  const zoneFrame = page.getByTestId('zone-map-frame');
  await expect(zoneFrame).toBeVisible();
  await expect(page.getByTestId('zone-map').locator('[data-chosen-area]').first()).toBeAttached();
  await zoneFrame.scrollIntoViewIfNeeded();
  // Pointing at the "+1" hour along the bottom: UTC+1 shaded grey, with the chosen hour elsewhere.
  await page.getByTestId('zone-map').locator('.hour[data-std="60"]').hover();
  await expect(page.getByTestId('zone-map').locator('[data-pointed-area]').first()).toBeVisible();
  await expect(page.getByTestId('zone-map').locator('.hour.on')).toHaveCount(1);
  for (const mode of MODES) {
    for (const preset of PRESETS) {
      await applyTheme(page, mode, tokens[preset][mode]);
      for (const f of await mapContrast(page)) findings.push({ ...f, what: `Time zone map ${mode}/${preset}: ${f.what}` });
    }
  }
  await page.mouse.move(1, 1);
  await sweep('Time zone map', '[data-testid="zone-map"]');
  await visit('/settings/discovery', /Discovery/);
  await sweep('Discovery scan');
  await visit('/settings/discovery/new', /Discovery/i);
  await sweep('Discovery new scan');
  await visit('/settings/discovery/diagnostics', /Discovery|Diagnostics/);
  await expect(page.getByRole('button', { name: /Create detector/ }).first()).toBeVisible();
  await sweep('Discovery diagnostics');
  await visit('/settings/discovery/detectors', /Discovery|detectors/i);
  await sweep('Discovery detectors');
  await visit('/settings/backups', /Backups/);
  await sweep('Backups');
  await expect(page.locator('#backups .backup-item').first()).toBeVisible();
  await sweep('Backups list', '#backups');
  await visit('/settings/logs', /Logs/);
  await sweep('Logs');
  await visit('/settings/password', /Password/);
  await sweep('Password');
  await visit('/settings/reset', /reset/i);
  await sweep('Factory reset');

  // The tile dialog, and its SSH form.
  await createDashboardViaUI(page, uniqueName('Contrast'), undefined, made);
  await noMotion();
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Add tile' }).click();
  const dlg = page.getByRole('dialog', { name: 'New tile' });
  await expect(dlg).toBeVisible();
  await sweep('Tile dialog', '[role="dialog"]');
  await dlg.locator('#entry-type').selectOption('ssh');
  await expect(dlg.locator('#ssh-port')).toBeVisible();
  await sweep('SSH dialog', '[role="dialog"]');

  const failed = findings.filter((f) => f.ratio < f.min).sort((a, b) => a.ratio - b.ratio);
  const worst = [...findings].sort((a, b) => a.ratio / a.min - b.ratio / b.min).slice(0, 3);
  console.log(`[settings-contrast] ${findings.length} checks; worst: ${worst.map((w) => `${w.ratio.toFixed(2)} (min ${w.min}) ${w.what}`).join(' | ')}`);
  // Unique by element + theme-independent description, so one bad token reads as one line per place.
  const lines = [...new Set(failed.map((f) => `${f.ratio.toFixed(2)}<${f.min} ${f.what}`))];
  expect(lines.slice(0, 60), `${failed.length} contrast failures`).toEqual([]);
  expect(outside, `requests left HOPS: ${outside.join(", ")}`).toEqual([]);
});
