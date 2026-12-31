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
import { guardCoverage } from '../../../../test-support/guardCoverage';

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
  it('says how many files it scanned, and fails over none', () => guardCoverage('listConsistency', files.map((f) => f.path), 100));

  it('L1: the reports and the usage places use THE report row, with the one path line', () => {
    for (const p of [
      'lib/components/admin/DeadLinks.svelte',
      'lib/components/admin/CheckAllLinks.svelte',
      'lib/components/admin/Duplicates.svelte',
      'lib/components/admin/BlockedStatusChecks.svelte',
      'lib/components/admin/CustomStatusRules.svelte',
      'lib/components/shared/UsagePlaces.svelte'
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

  // Task 67 (consistency audit 2 L1–L3, F1).
  it('audit 2 L1: no-match and empty use shared/EmptyState; no "None of your …" / "No … match" lines', () => {
    expect(hits(/None of your [a-z]+ match/g)).toEqual([]);
    expect(hits(/No [a-z -]+ (match|in this view)\b/g)).toEqual([]);
    expect(hits(/haven't added any/g)).toEqual([]);
    // A hand-made no-match box (a Clear button inside an .empty-state div) is retired.
    expect(hits(/<div class="empty-state"[^>]*>[^\n]*Clear (search|filters)/g)).toEqual([]);
    // Settings › Icons and Settings › Backgrounds draw the one list the pickers draw too (Task 68b; R3.4: PictureList).
    for (const p of [
      'lib/components/admin/PictureList.svelte',
      'routes/settings/discovery/detectors/+page.svelte',
      'lib/components/admin/CheckAllLinks.svelte',
      'lib/components/admin/YourCategories.svelte'
    ]) {
      expect(read(p), p).toMatch(/<EmptyState\b/);
    }
  });

  it('rulebook 47 as amended (2026-11-19): a list\'s count is "Found n of m" beside its search, and "Showing x–y of n" only with the Pager; no stray "Showing n of m" line anywhere', () => {
    const stray: string[] = [];
    const tsFiles: { path: string; src: string }[] = [];
    const walk = (dir: string) => {
      for (const name of readdirSync(dir)) {
        const p = join(dir, name);
        if (statSync(p).isDirectory()) walk(p);
        else if (name.endsWith('.ts') && !/\.test\.ts$/.test(name)) tsFiles.push({ path: relative(SRC, p), src: readFileSync(p, 'utf8') });
      }
    };
    walk(SRC);
    for (const f of [...files, ...tsFiles]) {
      if (f.path === 'lib/components/shared/Pager.svelte') continue;
      for (const m of f.src.matchAll(/Showing (?:\{|\$\{)[^\n]{0,80}? of /g)) stray.push(`${f.path}: ${m[0]}`);
    }
    expect(stray).toEqual([]);
  });

  it('audit 2 L2/L3: every Pager follows the one rule (no own condition), has a plural name and is the one count', () => {
    for (const f of files) {
      if (f.path === 'lib/components/shared/Pager.svelte' || f.path === 'lib/components/shared/PagerTestHarness.svelte') continue;
      for (const m of f.src.matchAll(/<Pager\b[^>]*>/g)) {
        // The one picture list names its Pager from its words (icons or backgrounds): each of those is a plural.
        if (f.path === 'lib/components/admin/PictureList.svelte' && /\bname=\{words\.list\}/.test(m[0])) {
          const words = readFileSync(join(SRC, 'lib/pictures/pictureList.ts'), 'utf8');
          const lists = [...words.matchAll(/\blist: '([^']*)'/g)].map((w) => w[1]);
          expect(lists, 'PICTURE_WORDS list names').toEqual(['Icons', 'Backgrounds']);
        } else {
          expect(m[0], `${f.path}: name a plural`).toMatch(/name="[^"]*s"/);
        }
        expect(m[0], `${f.path}: no all= (a short list has no "Showing n of m" line: rulebook 47 as amended)`).not.toMatch(/\ball=\{/);
      }
      // The page's own pager condition ("> 25", "> DEFAULT_PAGE_SIZE") is gone: Pager decides.
      if (/<Pager\b/.test(f.src)) {
        expect(f.src, `${f.path} decides on its own when to page`).not.toMatch(/DEFAULT_PAGE_SIZE|\.length > 25\b|Paged\b/);
      }
    }
    // A second count line beside the heading's "(n)" is retired.
    expect(hits(/`Showing \$\{[^}]+\} of \$\{/g).filter((h) => !h.startsWith('lib/components/shared/Pager.svelte'))).toEqual([]);
    // Chip counts are totals: "n in all", never "n shown".
    expect(hits(/aria-label=\{`\$\{[^}]+\} shown`\}/g)).toEqual([]);
  });

  it('audit 2 F1: one sort control (shared/SortBy), no clickable sort headers; the icons\' Source is the one drop-down', () => {
    // Check all links' "Sort by" is the same drop-down, laid out with the other fields of its filter bar.
    const ok = ['lib/components/shared/SortBy.svelte', 'lib/components/admin/CheckAllLinks.svelte'];
    expect(hits(/class="sortable"|sortAsc|<span>Sort by<\/span>/g).filter((h) => !ok.some((p) => h.startsWith(p)))).toEqual([]);
    for (const p of ['lib/components/admin/PictureList.svelte', 'routes/settings/discovery/detectors/+page.svelte']) {
      expect(read(p), p).toMatch(/<SortBy\b/);
    }
    // One list of results (owner 2026-11-29): Source is the one drop-down (shared/CategorySelect, labelled Source),
    // in the ruling's order, never a row of chips of its own.
    const list = read('lib/components/admin/PictureList.svelte');
    expect(list).not.toMatch(/<select/);
    expect(list).not.toMatch(/aria-label="Source"/);
    expect(list).toMatch(/<label for=\{`\$\{listId\}-source`\}>Source<\/label>\s*<CategorySelect id=\{`\$\{listId\}-source`\}[^>]*\bfirstIds=/);
  });

  it('fix round 1: a paged list you add to or edit shows the changed row (lib/utils/revealRow)', () => {
    for (const p of ['routes/settings/discovery/detectors/+page.svelte']) {
      const s = read(p);
      expect(s, p).toMatch(/import \{ markRow, pageHolding \} from '#lib\/utils\/revealRow\.ts'/);
      expect(s, p).toMatch(/pageHolding\(/);
    }
    // The one picture list is paged by the server: it asks for the page holding the row (`at`), then marks it.
    const list = read('lib/components/admin/PictureList.svelte');
    expect(list).toMatch(/import \{ markRow \} from '#lib\/utils\/revealRow\.ts'/);
    expect(list).toMatch(/\.\.\.\(at \? \{ at \} : \{\}\)/);
    expect(list).toMatch(/await loadList\(ref\)/);
    expect(list).toMatch(/await markRow\(/);
  });
});

// Owner ruling (rulebook 47, Task 74): every searchable list says "Found n of m" beside its search box,
// from the one SearchField, whenever a search, category or filter chip narrows it.
describe('the number found beside the search box', () => {
  it('every SearchField is given how many were found and how many there are', () => {
    const bad: string[] = [];
    for (const f of svelteFiles(SRC)) {
      const s = readFileSync(f, 'utf8');
      for (const m of s.matchAll(/<SearchField\b[\s\S]*?\/>/g)) {
        if (!/\bfound=\{/.test(m[0]) || !/\btotal=\{/.test(m[0])) bad.push(`${relative(SRC, f)}: ${m[0].slice(0, 80)}`);
      }
    }
    expect(bad).toEqual([]);
  });

  it('SearchField says "Found n of m" with formatCount, politely, outside the box label', () => {
    const s = readFileSync(join(SRC, 'lib/components/shared/SearchField.svelte'), 'utf8');
    expect(s).toMatch(/Found \$\{formatCount\(found!\)\} of \$\{formatCount\(total!\)\}/);
    expect(s).toMatch(/aria-live="polite"/);
  });
});
