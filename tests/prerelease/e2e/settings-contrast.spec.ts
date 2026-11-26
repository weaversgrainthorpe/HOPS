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
 * The Time zone map's drawing: dots and rings against the sea (the frame) and the land, 3:1 or more; and
 * (Task 176) the edge of the zone under the pointer and of the marked zone against the land round them
 * and the sea, 3:1 or more: their outline is what sets them apart from their neighbours.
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
    const land = rgb(getComputedStyle(map.querySelector('path.zone[data-zone-area]')!).fill);
    // The marked city's ring is measured against the sea and the land only when it sits on them; on its
    // zone's accent fill (Task 176) it is measured against that fill, below.
    const marks: [string, string][] = [
      ['a city dot', getComputedStyle(map.querySelector('circle.dot')!).fill],
      ...(map.querySelector('[data-marked].on-fill')
        ? []
        : [["the marked city's ring", getComputedStyle(map.querySelector('[data-marked]')!).stroke] as [string, string]]),
      ["the pointer's ring", getComputedStyle(map.querySelector('[data-near]')!).stroke]
    ];
    const out: { ratio: number; min: number; what: string }[] = [];
    for (const [what, css] of marks) {
      out.push({ ratio: ratio(rgb(css), sea), min: 3, what: `${what} ${css} on the sea` });
      out.push({ ratio: ratio(rgb(css), land), min: 3, what: `${what} ${css} on the land` });
    }
    const pointed = getComputedStyle(map.querySelector('[data-pointed-area]')!);
    const chosen = getComputedStyle(map.querySelector('[data-chosen-area]')!);
    const edges: [string, CSSStyleDeclaration][] = [
      ["the pointed zone's edge", pointed],
      ["the marked zone's edge", chosen]
    ];
    for (const [what, st] of edges) {
      out.push({ ratio: ratio(rgb(st.stroke), sea), min: 3, what: `${what} ${st.stroke} on the sea` });
      out.push({ ratio: ratio(rgb(st.stroke), land), min: 3, what: `${what} ${st.stroke} against the land round it` });
    }
    // The dots on the marked zone's accent fill (drawn in the colour for things on the accent), and the
    // marked city's own dot, edged in it there.
    const onAccent = getComputedStyle(map.querySelector('[data-testid="zone-map-chosen-dots"] circle.dot-on-accent')!).fill;
    out.push({ ratio: ratio(rgb(onAccent), rgb(chosen.fill)), min: 3, what: `a city dot ${onAccent} on the marked zone's fill ${chosen.fill}` });
    const markedOnFill = map.querySelector('[data-marked].on-fill');
    if (markedOnFill) {
      const edge = getComputedStyle(markedOnFill).stroke;
      out.push({ ratio: ratio(rgb(edge), rgb(chosen.fill)), min: 3, what: `the marked city's edge ${edge} on its zone's fill ${chosen.fill}` });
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
  // Discovery pages show their scan badges and "Create detector" rows only when there is scan data,
  // which otherwise depends on what earlier tests left behind. Supply it, so every run checks them.
  const now = new Date().toISOString();
  await page.route((u) => u.pathname === '/api/discovery/scans', (route) =>
    route.request().method() === 'GET'
      ? route.fulfill({ json: { scans: [
          { id: 'scan-c', createdAt: now, cidr: '192.0.2.0/28', intensity: 'light', state: 'complete', progressTotal: 16, progressDone: 16, finishedAt: now },
          { id: 'scan-f', createdAt: now, cidr: '192.0.2.16/28', intensity: 'light', state: 'failed', progressTotal: 16, progressDone: 3, errorMessage: 'synthetic failure' }
        ] } })
      : route.fallback());
  await page.route((u) => u.pathname === '/api/discovery/diagnostics', (route) =>
    route.fulfill({ json: {
      unidentified: [{ id: 'r1', scanId: 'scan-c', host: '192.0.2.5', port: 8080, detectorId: 'generic/http', confidence: 'low',
        category: 'other', suggestedName: 'Web service on 192.0.2.5', suggestedUrl: 'http://192.0.2.5:8080', curateState: 'pending', createdAt: now }],
      summary: [{ detectorId: 'core/pihole', count: 2, distinctHosts: 1, lastSeen: now }]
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
  await expect(page.getByRole('heading', { name: /^Built-in icons/, level: 3 })).toBeVisible();
  await sweep('Icons');
  await visit('/settings/global', 'Global settings');
  await expect(page.locator('section.group').first()).toBeVisible();
  await sweep('Global settings');
  // The Time zone map (Task 175): its text in the sweep, and its drawing measured on its own (the sweep
  // leaves out svg): each city's dot, the marked city's ring and the pointer's ring stand out at 3:1 or
  // more against the sea and the land, in every preset and mode.
  await page.getByRole('button', { name: 'Pick on the map' }).click();
  const zoneFrame = page.getByTestId('zone-map-frame');
  await expect(zoneFrame).toBeVisible();
  await expect(page.getByTestId('zone-map').locator('[data-marked]')).toHaveCount(1);
  await zoneFrame.scrollIntoViewIfNeeded();
  // Pointing at Paris (inside France's area), with the marked zone elsewhere: both zones' edges are drawn.
  const paris = await page.getByTestId('zone-map').locator('circle[data-zone="Europe/Paris"]').boundingBox();
  await page.mouse.move(paris!.x + paris!.width / 2, paris!.y + paris!.height / 2);
  await expect(page.getByTestId('zone-map').locator('[data-near]')).toHaveCount(1);
  await expect(page.getByTestId('zone-map').locator('[data-pointed-area]')).toHaveCount(1);
  await expect(page.getByTestId('zone-map').locator('[data-chosen-area]')).toHaveCount(1);
  await expect(page.getByTestId('zone-map').locator('[data-marked].on-fill')).toHaveCount(1);
  for (const mode of MODES) {
    for (const preset of PRESETS) {
      await applyTheme(page, mode, tokens[preset][mode]);
      for (const f of await mapContrast(page)) findings.push({ ...f, what: `Time zone map ${mode}/${preset}: ${f.what}` });
    }
  }
  // Pointing inside the marked zone (London's, at London's dot): the pointer's ring sits on the accent fill,
  // and is drawn in the colour for things on it, 3:1 or more there in every preset and mode (Task 176).
  const londonDot = await page.getByTestId('zone-map').locator('circle[data-zone="Europe/London"]').boundingBox();
  await page.mouse.move(londonDot!.x + londonDot!.width / 2, londonDot!.y + londonDot!.height / 2);
  await expect(page.getByTestId('zone-map').locator('[data-near].on-fill')).toHaveCount(1);
  for (const mode of MODES) {
    for (const preset of PRESETS) {
      await applyTheme(page, mode, tokens[preset][mode]);
      const f = await page.evaluate(() => {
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
        const ring = getComputedStyle(document.querySelector('[data-testid="zone-map"] [data-near]')!).stroke;
        const fill = getComputedStyle(document.querySelector('[data-testid="zone-map"] [data-chosen-area]')!).fill;
        const x = lum(rgb(ring)), y = lum(rgb(fill));
        return { ratio: (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05), min: 3, what: `the pointer's ring ${ring} on the marked zone's fill ${fill}` };
      });
      findings.push({ ...f, what: `Time zone map ${mode}/${preset}: ${f.what}` });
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
