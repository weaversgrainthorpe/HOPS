// Settings page structure guard (consistency audit P1–P5, W4; Task 50). Every settings page:
//  - starts with ONE title, an h2.section-title, whose words are the sidebar label (W4, P1);
//  - has a .lede intro paragraph (P2);
//  - uses the shared h3.sub-title for its sub-headings, never a second h2 (P3);
//  - has the "‹ …" back link (BackLink) only when it isn't in the sidebar (P4);
//  - names itself in the browser tab, from the same list (P5).
//  - every settings route is one of the pages checked here (a new page can't slip past the guard);
//  - follows the sub-list naming rule (only the first sub-item carries the section's name).
// The checks read the page's source and the admin components it imports, like iconVocabulary.test.ts.
// Limit: only `#lib/components/admin/*` imports, one level deep, are read (no heading lives in a
// shared/ or settings/ component today, or in an admin component's own children).
import { describe, it, expect } from 'vitest';
import { readFileSync, existsSync, readdirSync, statSync } from 'node:fs';
import { resolve, join, relative } from 'node:path';
import { SECTIONS, DISCOVERY_PAGES, DASHBOARD_PAGES, DATABASE_PAGES, settingsPageTitle, settingsDocumentTitle } from './settingsPages';
import { guardCoverage } from '../../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');

/**
 * A page's source with the admin components its route renders (one level), comments removed. `dialogs: false` leaves
 * out the dialogs it opens (an admin component named …Modal or …Dialog): their headings are the dialog's own parts
 * (the tile dialog's Look, Display, Move or copy), not the page's sub-headings.
 */
function pageSource(routeDir: string, dialogs = true): string {
  const file = resolve(SRC, 'routes', routeDir.replace(/^\//, ''), '+page.svelte');
  expect(existsSync(file), `${file} exists`).toBe(true);
  let text = readFileSync(file, 'utf8');
  for (const m of text.matchAll(/from '#lib\/components\/admin\/(\w+)\.svelte'/g)) {
    if (!dialogs && /(Modal|Dialog)$/.test(m[1])) continue;
    text += '\n' + readFileSync(resolve(SRC, 'lib/components/admin', `${m[1]}.svelte`), 'utf8');
  }
  return text.replace(/<!--[\s\S]*?-->/g, '');
}

const LISTED = [...SECTIONS, ...DASHBOARD_PAGES.slice(1), ...DISCOVERY_PAGES.slice(1), ...DATABASE_PAGES.slice(1)];
const UNLISTED = [
  { dir: '/settings/discovery/new', title: 'New discovery scan', back: '/settings/discovery' }
];

describe('settings pages: one title, the sidebar label', () => {
  for (const p of [...LISTED, ...UNLISTED.map((u) => ({ href: u.dir, label: u.title }))]) {
    it(`${p.href}: h2.section-title "${p.label}"`, () => {
      const src = pageSource(p.href);
      const esc = p.label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
      expect(src).toMatch(new RegExp(`<h2[^>]*class="[^"]*\\bsection-title\\b[^"]*"[^>]*>${esc}\\b`));
      // No other title look: every h2 carries the section-title class.
      for (const m of src.matchAll(/<h2\b[^>]*>/g)) expect(m[0], m[0]).toMatch(/class="[^"]*\bsection-title\b/);
    });
  }
});

describe('settings pages: a lede intro under the title', () => {
  for (const p of [...LISTED, ...UNLISTED.map((u) => ({ href: u.dir, label: u.title }))]) {
    it(`${p.href} has a .lede`, () => {
      expect(pageSource(p.href)).toMatch(/class="lede"/);
    });
  }
});

describe('settings pages: sub-headings are h3.sub-title', () => {
  for (const p of LISTED) {
    it(`${p.href}: every h3 is a .sub-title (or screen-reader only)`, () => {
      const h3s = [...pageSource(p.href, false).matchAll(/<h3\b[^>]*>/g)].map((m) => m[0]);
      for (const h of h3s) expect(h, h).toMatch(/class="[^"]*\b(sub-title|sr-only)\b/);
      // Only one h2 on the page: the title.
      expect([...pageSource(p.href).matchAll(/<h2\b/g)].length, p.href).toBeLessThanOrEqual(1);
    });
  }
});

describe('settings pages: a back link only off the sidebar', () => {
  for (const p of LISTED) {
    it(`${p.href} (in the sidebar) has no back link`, () => {
      const src = pageSource(p.href);
      expect(src).not.toMatch(/BackLink|class="back-link"/);
    });
  }
  for (const u of UNLISTED) {
    it(`${u.dir} has "‹" back to ${u.back}`, () => {
      expect(pageSource(u.dir)).toMatch(new RegExp(`<BackLink href="${u.back}"`));
    });
  }
});

describe('settings browser-tab titles', () => {
  it.each([
    ['/settings/icons', 'Icons — HOPS'],
    ['/settings/dashboards', 'Dashboards — HOPS'],
    ['/settings/dashboards/dead-links', 'Dead links — HOPS'],
    // Tab order is a dialog now (Task 147): its old address goes to Settings › Dashboards.
    ['/settings/dashboards/tab-order/abc', 'Dashboards — HOPS'],
    ['/settings/discovery', 'Discovery — HOPS'],
    ['/settings/discovery/detectors', 'Detectors — HOPS'],
    ['/settings/discovery/new', 'New discovery scan — HOPS'],
    // Settings › Discovery shows the latest scan itself (3.7c): an old scan's address goes there.
    ['/settings/discovery/abc123', 'Discovery — HOPS'],
    ['/settings/global/', 'Global settings — HOPS'],
    ['/settings', 'Settings — HOPS']
  ])('%s → %s', (path, title) => {
    expect(settingsDocumentTitle(path)).toBe(title);
  });

  it('every sidebar label is its own page title', () => {
    for (const p of LISTED) expect(settingsPageTitle(p.href)).toBe(p.label);
  });

  it('no page sets its own <title> (the settings layout does, from this list)', () => {
    for (const p of [...LISTED, ...UNLISTED.map((u) => ({ href: u.dir }))]) {
      expect(pageSource(p.href), p.href).not.toMatch(/<title>/);
    }
  });
});

describe('every settings route is checked', () => {
  // Every +page.svelte under routes/settings, as its address ("/settings/discovery/new").
  function routes(dir: string): string[] {
    const out: string[] = [];
    for (const name of readdirSync(dir)) {
      const p = join(dir, name);
      if (statSync(p).isDirectory()) out.push(...routes(p));
      else if (name === '+page.svelte') out.push('/' + relative(resolve(SRC, 'routes'), dir).split('\\').join('/'));
    }
    return out;
  }
  it('each one is in the sidebar, a sub-list or the off-sidebar list (or is /settings itself)', () => {
    const known = new Set(['/settings', ...LISTED.map((p) => p.href), ...UNLISTED.map((u) => u.dir)]);
    const all = routes(resolve(SRC, 'routes/settings'));
    expect(all.length).toBeGreaterThan(15);
    expect(all.filter((r) => !known.has(r))).toEqual([]);
  });
});

describe('sub-list naming rule', () => {
  // The first line says what the page does; the page keeps the section's name (owner, 2027-01-02).
  for (const [section, pages, first] of [['Dashboards', DASHBOARD_PAGES, 'Manage dashboards'], ['Discovery', DISCOVERY_PAGES, 'Perform discovery'], ['Database', DATABASE_PAGES, 'Check database']] as const) {
    it(`${section}: the first sub-item is the section's own page; the others don't repeat its name`, () => {
      expect(pages[0].label).toBe(first);
      expect(settingsPageTitle(pages[0].href)).toBe(section); // the page's own title stays the section's
      expect(SECTIONS.find((s) => s.label === section)!.href).toBe(pages[0].href);
      const stem = section.replace(/s$/, '').toLowerCase();
      for (const p of pages.slice(1)) expect(p.label.toLowerCase(), p.label).not.toContain(stem);
    });
  }
});

// Default (…) and Reset to default: ONE pattern, on the one page that sets global settings (rework 3.5).
//  - a setting nothing is saved for says "Default (…)" beside its name, from the server's `chosen`;
//  - Reset to default puts the default in the row, unsaved; Save then stores "not set" (never a copy of
//    the default), through the one Reset call;
//  - nothing else in the browser saves or resets a global setting: only stores/config.ts calls the
//    client's three save calls, and only the Global settings page uses those.
describe('settings: Default (…) and Reset to default, one pattern', () => {
  const page = readFileSync(resolve(SRC, 'routes/settings/global/+page.svelte'), 'utf8');
  it('the Global settings page says "Default (…)" for a setting that isn\'t chosen', () => {
    expect(page).toMatch(/\{#if !s\.chosen && !edited\(s\)\}[\s\S]{0,400}data-testid=\{`default-\$\{s\.key\}`\}[^>]*>Default \(\{defaultText\(s\)\}\)</);
  });
  it('Reset to default is unsaved until Save, which stores "not set" through the one Reset call', () => {
    // The button only changes the row (no request in resetToDefault).
    const resetFn = page.match(/function resetToDefault\(s: Setting\) \{[\s\S]*?\n  \}/)?.[0] ?? '';
    expect(resetFn, 'resetToDefault exists').not.toBe('');
    expect(resetFn).not.toMatch(/await|resetGlobalSetting|saveGlobalSetting/);
    expect(resetFn).toContain('toDefault[s.key] = true');
    // Save on such a row is the Reset, and it is the page's only use of it.
    expect(page).toMatch(/if \(followsAgain\(s\) \|\| resetsOnSave\(s\)\) return saveReset\(s\);/);
    expect(page.match(/resetGlobalSetting\(/g)?.length).toBe(1);
    // Never a save of the default's own value in its place.
    expect(page).not.toMatch(/saveGlobalSetting\(s\.key, s\.default\)/);
  });
  it('only stores/config.ts calls the client\'s save and Reset; only it is used to change a global setting', () => {
    const callers: string[] = [];
    const users: string[] = [];
    const walk = (dir: string) => {
      for (const name of readdirSync(dir)) {
        const full = join(dir, name);
        if (statSync(full).isDirectory()) {
          walk(full);
          continue;
        }
        if (!/\.(ts|svelte)$/.test(name) || /\.test\.ts$/.test(name)) continue;
        const rel = relative(SRC, full).replace(/\\/g, '/');
        const text = readFileSync(full, 'utf8');
        if (rel !== 'lib/utils/api.ts' && /\b(updateSetting|updateSettingList|resetSetting)\(/.test(text)) callers.push(rel);
        if (rel !== 'lib/stores/config.ts' && /\b(saveGlobalSetting|saveGlobalSettingList|resetGlobalSetting)\(/.test(text)) users.push(rel);
      }
    };
    walk(SRC);
    expect(callers).toEqual(['lib/stores/config.ts']);
    expect(users.sort()).toEqual(['routes/settings/global/+page.svelte']);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many pages it checked, and fails over none', () =>
    guardCoverage('settingsPages', [...LISTED.map((p) => p.href), ...UNLISTED.map((u) => u.dir)], 15));
});
