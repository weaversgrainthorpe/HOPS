// New-tab guard (owner ruling, Task 123, 2026-11-22): HOPS never opens itself in a new browser tab. A
// second HOPS tab takes the edit session, so the tab being edited in loses its edit. Inside anything
// opened while editing, a pointer to a HOPS page is plain text (ManageLink's default form); elsewhere it
// is an ordinary same-tab link. The only new tabs that stay are links that leave HOPS: a tile's own
// "open in new tab" setting, external docs, GitHub, and a site's address.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');

function shippedFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...shippedFiles(p));
    else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) out.push(p);
  }
  return out;
}

const rel = (f: string) => f.slice(SRC.length + 1);

/**
 * The <a target=…> links whose address is worked out at run time, each checked by hand to leave HOPS.
 * A literal https:// address needs no entry. A new one fails here until it is checked and listed.
 */
const OUTSIDE_HREFS: Record<string, string[]> = {
  'lib/components/PopupModal.svelte': ['{safeHref}'], // the tile's own address (its "open in new tab")
  'lib/components/AboutModal.svelte': ['{latest.link.href}', '{offline.link.href}'], // the release notes on GitHub; the https guide
  'routes/settings/discovery/[id]/+page.svelte': ['{addr}'] // a found site's own address
};

describe('HOPS never opens itself in a new tab', () => {
  it('every <a target=…> goes outside HOPS: a literal https:// address, or one listed as checked', () => {
    const bad: string[] = [];
    for (const f of shippedFiles(SRC).filter((x) => x.endsWith('.svelte'))) {
      const markup = readFileSync(f, 'utf8').replace(/<style[\s\S]*?<\/style>/, '');
      for (const m of markup.matchAll(/<a\b((?:[^>{]|\{[^}]*\})*)>/g)) {
        const attrs = m[1];
        if (!/\btarget\s*=/.test(attrs)) continue;
        const href = attrs.match(/\bhref\s*=\s*("[^"]*"|'[^']*'|\{[^}]*\})/)?.[1] ?? (/\{href\}/.test(attrs) ? '{href}' : '(none)');
        if (/^["']https?:\/\//.test(href)) continue;
        if ((OUTSIDE_HREFS[rel(f)] ?? []).includes(href)) continue;
        bad.push(`${rel(f)}: <a href=${href} target=…>`);
      }
    }
    expect(bad, 'a HOPS page opens in the same tab (or is plain text while editing), never a new tab').toEqual([]);
  });

  it('no target="_blank" next to a HOPS address (/…) anywhere, nor window.open or safeOpenUrl on one', () => {
    const bad: string[] = [];
    for (const f of shippedFiles(SRC)) {
      const src = readFileSync(f, 'utf8');
      for (const m of src.matchAll(/<a\b((?:[^>{]|\{[^}]*\})*)>/g)) {
        if (/\btarget\s*=/.test(m[1]) && /\bhref\s*=\s*(["'`]|\{\s*[`'"])\//.test(m[1])) bad.push(`${rel(f)}: ${m[0].slice(0, 120)}`);
      }
      for (const m of src.matchAll(/(window\.open|safeOpenUrl)\(\s*(['"`])\//g)) bad.push(`${rel(f)}: ${m[0]}`);
    }
    expect(bad).toEqual([]);
  });

  it('window.open is called only by safeOpenUrl (a tile or a site) and the Add to HOPS bookmark (run on another site)', () => {
    const bad = shippedFiles(SRC)
      .map(rel)
      .filter((r) => r !== join('lib', 'utils', 'url.ts') && r !== join('lib', 'utils', 'addToHops.ts'))
      .filter((r) => /\bwindow\.open\s*\(/.test(readFileSync(join(SRC, r), 'utf8')));
    expect(bad).toEqual([]);
  });

  // safeOpenUrl opens a new tab by default, so a runtime HOPS address passed to it would slip past the
  // literal check above. Every call is listed here, checked by hand to open an address outside HOPS (or
  // this tab, '_self'); a new call fails until it is checked and listed.
  it('every safeOpenUrl call is a listed one, each opening an address outside HOPS', () => {
    const CHECKED: Record<string, number> = {
      'lib/components/Entry.svelte': 3, // the tile's own address: its In a new tab setting, the Inside HOPS window's Open in a new tab, and In this tab
      'lib/components/PopupModal.svelte': 2, // the tile's own address: Open in new tab, Open in this tab
      'lib/components/SearchModal.svelte': 1, // a tile found by Search: its own open setting
      'lib/editor/reportActions.ts': 1, // a report row's tile address
      'routes/+layout.svelte': 1 // the Add to HOPS bookmark made for another HOPS install (leaving this HOPS)
    };
    const found: Record<string, number> = {};
    for (const f of shippedFiles(SRC)) {
      const r = rel(f);
      if (r === join('lib', 'utils', 'url.ts')) continue;
      const n = (readFileSync(f, 'utf8').match(/\bsafeOpenUrl\s*\(/g) ?? []).length;
      if (n) found[r] = n;
    }
    expect(found).toEqual(CHECKED);
  });

  it('ManageLink has no new-tab form: plain text by default, an ordinary link only when asked', () => {
    const src = readFileSync(join(SRC, 'lib/components/shared/ManageLink.svelte'), 'utf8');
    expect(src).not.toMatch(/_blank|newTab/);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('newTabGuard', shippedFiles(SRC), 300));
});
