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

// The scrolling views (file, selector): each scrolls by its nature (a search's results, the dashboard menu, the
// log viewer, a tree or order to pick in, a script's output), never a list a count or a Delete stands for.
const SCROLLING_VIEWS: Array<[string, string]> = [
  ['lib/components/SearchModal.svelte', '.search-results'],
  ['lib/components/Navbar.svelte', '.switcher-menu'],
  ['lib/components/editor/DestinationTree.svelte', '.tree'],
  ['lib/components/admin/OrderList.svelte', '.list.scroll'],
  ['routes/settings/logs/+page.svelte', '.log-box'],
  ['app.css', '.problem-details pre']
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
