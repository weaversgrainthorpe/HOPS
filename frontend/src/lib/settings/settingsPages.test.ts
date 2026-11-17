// Settings page structure guard (consistency audit P1–P5, W4; Task 50). Every settings page:
//  - starts with ONE title, an h2.section-title, whose words are the sidebar label (W4, P1);
//  - has a .lede intro paragraph (P2);
//  - uses the shared h3.sub-title for its sub-headings, never a second h2 (P3);
//  - has the "‹ …" back link (BackLink) only when it isn't in the sidebar (P4);
//  - names itself in the browser tab, from the same list (P5).
// The checks read the page's source (and the admin components it renders), like iconVocabulary.test.ts.
import { describe, it, expect } from 'vitest';
import { readFileSync, existsSync } from 'node:fs';
import { resolve } from 'node:path';
import { SECTIONS, DISCOVERY_PAGES, DASHBOARD_PAGES, settingsPageTitle, settingsDocumentTitle } from './settingsPages';

const SRC = resolve(process.cwd(), 'src');

/** A page's source with the admin components its route renders (one level), comments removed. */
function pageSource(routeDir: string): string {
  const file = resolve(SRC, 'routes', routeDir.replace(/^\//, ''), '+page.svelte');
  expect(existsSync(file), `${file} exists`).toBe(true);
  let text = readFileSync(file, 'utf8');
  for (const m of text.matchAll(/from '\$lib\/components\/admin\/(\w+)\.svelte'/g)) {
    text += '\n' + readFileSync(resolve(SRC, 'lib/components/admin', `${m[1]}.svelte`), 'utf8');
  }
  return text.replace(/<!--[\s\S]*?-->/g, '');
}

// The migration-failure branch repeats the title; the normal page is what the guard is about.
const normalPart = (src: string) => src.replace(/\{#if \$migrationFailure\}[\s\S]*?\{:else\}/, '');

const LISTED = [...SECTIONS, ...DASHBOARD_PAGES.slice(1), ...DISCOVERY_PAGES.slice(1)];
const UNLISTED = [
  { dir: '/settings/discovery/new', title: 'New discovery scan', back: '/settings/discovery' },
  { dir: '/settings/discovery/[id]', title: 'Scan results', back: '/settings/discovery' },
  { dir: '/settings/dashboards/tab-order/[id]', title: 'Tab order', back: '/settings/dashboards' }
];

describe('settings pages: one title, the sidebar label', () => {
  for (const p of [...LISTED, ...UNLISTED.map((u) => ({ href: u.dir, label: u.title }))]) {
    it(`${p.href}: h2.section-title "${p.label}"`, () => {
      const src = normalPart(pageSource(p.href));
      const esc = p.label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
      expect(src).toMatch(new RegExp(`<h2[^>]*class="section-title"[^>]*>${esc}\\b`));
      // No other title look: no bare <h2>, and no h3 standing in for the page title.
      expect(src).not.toMatch(/<h2>(?!\s*<\/)/);
    });
  }
});

describe('settings pages: a lede intro under the title', () => {
  for (const p of [...LISTED, ...UNLISTED.map((u) => ({ href: u.dir, label: u.title }))]) {
    it(`${p.href} has a .lede`, () => {
      expect(normalPart(pageSource(p.href))).toMatch(/class="lede"/);
    });
  }
});

describe('settings pages: sub-headings are h3.sub-title', () => {
  for (const p of LISTED) {
    // .row-title: a list row's own name (a dashboard in the list), not a sub-heading.
    it(`${p.href}: every h3 is a .sub-title (or screen-reader only, or a row's name)`, () => {
      const h3s = [...normalPart(pageSource(p.href)).matchAll(/<h3\b[^>]*>/g)].map((m) => m[0]);
      for (const h of h3s) expect(h, h).toMatch(/class="(sub-title|sr-only|row-title)/);
      // Only one h2 on the page: the title.
      expect([...normalPart(pageSource(p.href)).matchAll(/<h2\b/g)].length, p.href).toBeLessThanOrEqual(1);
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
    ['/settings/dashboards/tab-order/abc', 'Tab order — HOPS'],
    ['/settings/discovery', 'Discovery — HOPS'],
    ['/settings/discovery/detectors', 'Discovery detectors — HOPS'],
    ['/settings/discovery/new', 'New discovery scan — HOPS'],
    ['/settings/discovery/abc123', 'Scan results — HOPS'],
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
