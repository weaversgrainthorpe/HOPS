import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

// Long lists (owner, 2026-12-08, chose (a)): "every list is shown in full in the page and the page scrolls; nothing is
// hidden in a box that scrolls on its own" (review r23, R23-3). A rule that caps a list's height and scrolls inside it
// hides the rows below its edge, with no sign on a Mac or a phone (overlay scrollbars) while the count above says
// more. This file reads every style in frontend/src and fails on any rule that caps a height and scrolls inside,
// unless it is one of the scrolling views below, each a view that scrolls by its nature, not a list of findings,
// problems, notices, changes or places.

const SRC = resolve(process.cwd(), 'src');

// The scrolling views (file, selector): exactly the five the owner allowed (four on 2026-12-08, R24-8: "yes"; the
// Settings menu on 2026-12-23), each a view that scrolls by its nature, never a list a count or a Delete stands for.
// Nothing else may join without his yes.
const SCROLLING_VIEWS: Array<[string, string]> = [
  // Search results (owner, 2026-12-08, R24-8).
  ['lib/components/SearchModal.svelte', '.search-results'],
  // The dashboard switcher menu (owner, 2026-12-08, R24-8).
  ['lib/components/Navbar.svelte', '.switcher-menu'],
  // The "where to" folder tree (owner, 2026-12-08, R24-8).
  ['lib/components/editor/DestinationTree.svelte', '.tree'],
  // The Settings › Logs viewer (owner, 2026-12-08, R24-8).
  ['routes/settings/logs/+page.svelte', '.log-box'],
  // The Settings menu on the left, with a scrollbar that always shows (owner, 2026-12-23: "it can sometimes be
  // difficult to scroll the Settings section on the left, or even to know there are more below/above - can a
  // scrollbar be added").
  ['routes/settings/+layout.svelte', '.sidebar-inner']
];

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n);
    if (statSync(p).isDirectory()) return files(p);
    return /\.(svelte|css)$/.test(n) && !/\.test\./.test(n) ? [p] : [];
  });
}

// Every CSS rule (selector, body) in a file's styles (a .svelte file's <style>, or a whole .css file).
function rules(path: string): Array<{ selector: string; body: string }> {
  const text = readFileSync(path, 'utf8');
  const css = path.endsWith('.svelte') ? (text.split('<style')[1] ?? '').replace(/^[^>]*>/, '') : text;
  const out: Array<{ selector: string; body: string }> = [];
  const noComments = css.replace(/\/\*[\s\S]*?\*\//g, '');
  for (const m of noComments.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    out.push({ selector: m[1].trim().replace(/\s+/g, ' '), body: m[2] });
  }
  return out;
}

const caps = (body: string) => /(^|[;\s])max-height\s*:/.test(body) && /overflow(-y)?\s*:\s*[^;]*\b(auto|scroll)\b/.test(body);

describe('long lists are in the page, never in a box that scrolls on its own', () => {
  const all = files(SRC);

  it('reads the styles it checks', () => {
    expect(all.length).toBeGreaterThan(100);
    expect(all.some((f) => f.endsWith('app.css'))).toBe(true);
  });

  it('no rule caps a height and scrolls inside, except the scrolling views', () => {
    const found: string[] = [];
    for (const f of all) {
      const rel = relative(SRC, f);
      for (const r of rules(f)) {
        if (!caps(r.body)) continue;
        if (SCROLLING_VIEWS.some(([file, sel]) => file === rel && r.selector === sel)) continue;
        found.push(`${rel}: ${r.selector}`);
      }
    }
    expect(found).toEqual([]);
  });

  it('allows exactly the five views the owner said yes to', () => {
    expect(SCROLLING_VIEWS).toHaveLength(5);
  });

  // Review R24-8: OrderList's own scrolling box was never used (both callers flowed with the page), so it is gone.
  it('OrderList has no box of its own that scrolls, and no caller asks for one', () => {
    const list = readFileSync(join(SRC, 'lib/components/admin/OrderList.svelte'), 'utf8');
    expect(list).not.toMatch(/\bscroll\?:/);
    expect(list).not.toMatch(/class:scroll/);
    for (const f of files(SRC).filter((p) => p.endsWith('.svelte'))) {
      const text = readFileSync(f, 'utf8');
      if (text.includes('<OrderList')) expect(text, relative(SRC, f)).not.toMatch(/\bscroll=\{/);
    }
  });

  it('each scrolling view still exists, so the list above names only real ones', () => {
    for (const [file, sel] of SCROLLING_VIEWS) {
      const hit = rules(join(SRC, file)).find((r) => r.selector === sel);
      expect(hit, `${file}: ${sel}`).toBeDefined();
      expect(caps(hit!.body), `${file}: ${sel} no longer scrolls inside: take it off the list`).toBe(true);
    }
  });

  // The lists the owner named, by their rules: none caps its height or scrolls (a rule kept for its other looks).
  it.each([
    ['app.css', '.cleanup-preview ul'],
    ['app.css', 'details.list ul'],
    ['lib/components/NoticesBanner.svelte', '.line-groups'],
    ['lib/components/shared/PlacesList.svelte', '.places'],
    ['lib/components/admin/DatabaseCheck.svelte', '.findings']
  ])('%s %s is in the page', (file, sel) => {
    const hit = rules(join(SRC, file)).find((r) => r.selector === sel);
    expect(hit, `${file}: ${sel}`).toBeDefined();
    expect(hit!.body).not.toMatch(/max-height|overflow-y|overflow:\s*(auto|scroll|hidden)/);
  });
});
