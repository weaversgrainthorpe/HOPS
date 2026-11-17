// Lists guard (Task 54, consistency audit L1–L5). Similar things share one approach:
//   L1 every Settings › Dashboards report lays its tiles out with THE report row (shared/ReportRow);
//   L2 a short fixed filter is the one chip look (app.css .filter-toggles); many categories are the
//      drop-down (shared/CategorySelect), never a row of category chips;
//   L3 a search box is labelled "Search", its placeholder says what it searches and ends in "…";
//   L4 an empty list is app.css .empty-state, never a page's own copy of it;
//   L5 loading is the muted "Loading…" line, never a spinner with "Loading X…".
// It reads the shipped source, so a retired variant can't quietly come back.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve, relative } from 'node:path';

const SRC = resolve(process.cwd(), 'src');

function svelteFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...svelteFiles(p));
    else if (name.endsWith('.svelte')) out.push(p);
  }
  return out;
}
const files = svelteFiles(SRC).map((p) => ({ path: relative(SRC, p), src: readFileSync(p, 'utf8') }));
const read = (p: string) => readFileSync(join(SRC, p), 'utf8');

/** Every place a retired pattern still appears, as "file: match". */
function hits(re: RegExp): string[] {
  const out: string[] = [];
  for (const f of files) for (const m of f.src.matchAll(re)) out.push(`${f.path}: ${m[0]}`);
  return out;
}

describe('lists share one approach (Task 54)', () => {
  it('L1: the reports and the usage places use THE report row, with the one path line', () => {
    for (const p of [
      'lib/components/admin/DeadLinks.svelte',
      'lib/components/admin/CheckAllLinks.svelte',
      'lib/components/admin/Duplicates.svelte',
      'lib/components/admin/BlockedStatusChecks.svelte',
      'lib/components/admin/CustomStatusRules.svelte',
      'lib/components/shared/UsageGroup.svelte'
    ]) {
      const s = read(p);
      expect(s, p).toMatch(/<ReportRow\b/);
      expect(s, `${p} lays out its own row`).not.toMatch(/<li class="(row|place)"/);
      expect(s, `${p} joins its own path`).not.toMatch(/\.join\(' › '\)/);
    }
  });

  it("L2: no category chips, no radio segments; a fixed filter's count is the chip's .count", () => {
    expect(hits(/class="(category-tab|kind-chip|seg)\b/g)).toEqual([]);
    expect(hits(/role="radiogroup" aria-label="Show/g)).toEqual([]);
    // A count inside a .filter-toggles chip is its badge, never "(n)" text.
    const inChips: string[] = [];
    for (const f of files) {
      for (const block of f.src.matchAll(/<div class="[^"]*filter-toggles[^"]*"[\s\S]*?<\/div>/g)) {
        if (/\(\{[^}]+\}\)/.test(block[0])) inChips.push(f.path);
      }
    }
    expect(inChips).toEqual([]);
  });

  it('L3: search boxes are labelled "Search" with a placeholder ending in "…"', () => {
    expect(hits(/placeholder="(Find|Filter|Search) [^"]*"/g)).toEqual([]);
    expect(hits(/<input[^>]*aria-label="(Find|Filter) [^"]*"/g)).toEqual([]);
    // A search box: type="search", or a text box named Search (the icon picker) or by the search
    // dialog's title (the dashboard search).
    for (const f of files) {
      for (const m of f.src.matchAll(/<input\b[^>]*(type="search"|aria-label="Search"|aria-labelledby="search-title)[^>]*>/g)) {
        const ph = /placeholder="([^"]*)"/.exec(m[0])?.[1];
        if (ph !== undefined) expect(ph, `${f.path}: ${m[0]}`).toMatch(/…$/);
      }
    }
  });

  it('app.css is plain CSS: no :global(), which a browser drops as an unknown pseudo-class', () => {
    expect(read('app.css')).not.toMatch(/:global\(/);
  });

  it("L4: no page keeps its own copy of the empty look", () => {
    expect(hits(/class="empty-message"/g)).toEqual([]);
    expect(hits(/<div class="empty"/g)).toEqual([]);
    // A local `.empty-state {` rule restyles the shared one (the settings layout's :global width rule is the only one).
    const local = files.filter((f) => f.path !== 'routes/settings/+layout.svelte' && /^\s*\.empty-state\s*\{/m.test(f.src));
    expect(local.map((f) => f.path)).toEqual([]);
    // The reports' own bordered "state" box is retired too.
    for (const p of ['DeadLinks', 'CheckAllLinks', 'Duplicates', 'BlockedStatusChecks', 'CustomStatusRules']) {
      expect(read(`lib/components/admin/${p}.svelte`), p).not.toMatch(/class="state\b/);
    }
  });

  it('L5: loading is the muted "Loading…" line, never a spinner block', () => {
    expect(hits(/class="(loading-state|loading-message)"/g)).toEqual([]);
    // "Loading X…" only where a whole page or the dashboard search waits for something it names.
    const ALLOWED = new Set([
      'lib/components/OtherDashboardsStatus.svelte: Loading the other dashboards…',
      'lib/components/Navbar.svelte: Loading the other dashboards…',
      'lib/components/SearchModal.svelte: Loading this dashboard…',
      'lib/components/admin/IconEditModal.svelte: Loading preview…',
      'routes/+page.svelte: Loading dashboards…',
      'routes/add/+page.svelte: Loading your dashboards…'
    ]);
    expect(hits(/Loading [a-z][a-z ]*(…|\.\.\.)/g).filter((h) => !ALLOWED.has(h))).toEqual([]);
  });
});
