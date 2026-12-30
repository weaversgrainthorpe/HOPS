// UI rulebook 1 (Link): one definition in app.css. Every link is underlined, in the accent text colour
// (the colour around it inside problem, warning or information text), and no component keeps a link
// style of its own. A <button> never looks like a link.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');
const files = (dir: string): string[] =>
  readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    if (f === 'node_modules') return [];
    return statSync(p).isDirectory() ? files(p) : p.endsWith('.svelte') ? [p] : [];
  });

// Navigation menus and the Settings sidebar are the only links that aren't underlined; their own
// components colour them.
const NAVIGATION = new Set(['lib/components/Navbar.svelte', 'routes/settings/+layout.svelte']);
// A link drawn as something else on purpose: the Add to HOPS bookmarklet is a thing to drag to the
// bookmarks bar (rulebook 1 allows it).
const ALLOWED = new Set(['lib/components/admin/AddToHopsBookmark.svelte: .bookmarklet']);

const style = (s: string) => (s.match(/<style[^>]*>([\s\S]*?)<\/style>/)?.[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');
const rules = (css: string) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((m) => ({ sel: m[1].trim(), body: m[2] }));

describe('linkGuard: one link look (rulebook 1)', () => {
  it('no component sets a colour or text-decoration on a link', () => {
    const bad: string[] = [];
    for (const f of files(SRC)) {
      const rel = relative(SRC, f);
      if (NAVIGATION.has(rel)) continue;
      const src = readFileSync(f, 'utf8');
      const markup = src.replace(/<style[\s\S]*?<\/style>/, '');
      // The classes this file puts on its links, apart from links drawn as buttons (.btn-*).
      const linkClasses = new Set<string>();
      for (const m of markup.matchAll(/<a\b[^>]*?\sclass="([^"]*)"/g)) {
        if (/\bbtn-/.test(m[1])) continue;
        for (const c of m[1].split(/\s+/)) if (c && !c.includes('{')) linkClasses.add(c);
      }
      for (const { sel, body } of rules(style(src))) {
        if (!/(^|[;\s])(color|text-decoration)\s*:/.test(body)) continue;
        for (const part of sel.split(',')) {
          const last = part.trim().split(/[\s>+~]+/).pop() ?? '';
          const isA = /^a(?=$|[:.[])/.test(last.replace(/^:global\(/, ''));
          const cls = [...last.matchAll(/\.([\w-]+)/g)].map((m) => m[1]);
          const where = `${rel}: ${part.trim()}`;
          if ((isA || cls.some((c) => linkClasses.has(c)) || /link\b/.test(last)) && !ALLOWED.has(where)) bad.push(where);
        }
      }
    }
    expect(bad).toEqual([]);
  });

  it('app.css underlines links, inherits the colour inside coloured text, and darkens or lightens on hover', () => {
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    expect(app).toMatch(/\na \{\s*color: var\(--accent-text\);\s*text-decoration: underline;/);
    expect(app).toMatch(/\na:not\(\.btn\):hover \{\s*color: color-mix\(in srgb, var\(--accent-text\) \d+%, white\);/);
    expect(app).toMatch(/\[data-theme="light"\] a:not\(\.btn\):hover \{\s*color: color-mix\(in srgb, var\(--accent-text\) \d+%, black\);/);
    expect(app).toMatch(/:where\(\.status-banner, \.alert-error, \.alert-warning, \.info-box, \.field-error, \.lede-aside, \.toast\) a,/);
    expect(app).not.toMatch(/\.settings-link \{[^}]*color:/);
  });

  it('a <button> is never underlined like a link', () => {
    const bad: string[] = [];
    for (const f of files(SRC)) {
      const src = readFileSync(f, 'utf8');
      const markup = src.replace(/<style[\s\S]*?<\/style>/, '');
      const buttonClasses = new Set<string>();
      for (const m of markup.matchAll(/<button\b[^>]*?\sclass="([^"]*)"/g)) for (const c of m[1].split(/\s+/)) if (c && !c.includes('{')) buttonClasses.add(c);
      for (const { sel, body } of rules(style(src))) {
        if (!/text-decoration\s*:\s*underline/.test(body)) continue;
        for (const part of sel.split(',')) {
          const last = part.trim().split(/[\s>+~]+/).pop() ?? '';
          const cls = [...last.matchAll(/\.([\w-]+)/g)].map((m) => m[1]);
          if (/^button/.test(last) || cls.some((c) => buttonClasses.has(c))) bad.push(`${relative(SRC, f)}: ${part.trim()}`);
        }
      }
    }
    expect(bad).toEqual([]);
  });

  // Rulebook 1: an <a> looks like a button only for "Open …" and a page's main way onwards. These are the
  // ones allowed (each checked by hand, Task 74 fix round 1); a new one fails here until it is.
  it('no <a class="btn-…"> except the allowed Open and onwards links', () => {
    const ALLOWED_BUTTON_LINKS: Record<string, number> = {
      'lib/components/PopupModal.svelte': 2, // Open in new tab, Open in this tab
      'lib/components/Dashboard.svelte': 1, // Open settings (an empty dashboard's way onwards: reachable, Task 80 AT5: an API save with tabs: [] and a v2 dashboard with none)
      'lib/components/admin/DashboardList.svelte': 1, // Open (the same tab, Task 123); Tab order is a dialog button (Task 147)
      'lib/components/admin/BackupsPanel.svelte': 1, // Download (a server file: an <a download>, rulebook 57)
      'routes/+page.svelte': 1, // Open <dashboard>
      'lib/components/shared/GoHomeLink.svelte': 1, // Go home (a missing dashboard's or page's way onwards, and a faulted page's)
      'routes/add/+page.svelte': 1 // Open the dashboard
    };
    const found: Record<string, number> = {};
    const unmarked: string[] = [];
    for (const f of files(SRC)) {
      const markup = readFileSync(f, 'utf8').replace(/<style[\s\S]*?<\/style>/, '');
      // Every <a …> start tag, over several lines, with a static class="…" or a dynamic class={…}.
      for (const m of markup.matchAll(/<a\b((?:[^>{]|\{[^}]*\})*)>/g)) {
        const attrs = m[1];
        const stat = attrs.match(/\sclass="([^"]*)"/)?.[1] ?? '';
        const dyn = attrs.match(/\sclass=\{([^}]*)\}/)?.[1] ?? '';
        const dirs = [...attrs.matchAll(/\sclass:(btn-[\w-]+)/g)].map((d) => d[1]).join(' ');
        if (!/\bbtn-(primary|secondary|danger|warning)\b/.test(`${stat} ${dyn} ${dirs}`)) continue;
        const rel = relative(SRC, f);
        found[rel] = (found[rel] ?? 0) + 1;
        // The exact marker app.css reads (a:not(.btn):hover), written out, never built at run time.
        if (dyn || dirs || !stat.split(/\s+/).includes('btn')) unmarked.push(`${rel}: <a${attrs.slice(0, 60)}…>`);
      }
    }
    expect(found).toEqual(ALLOWED_BUTTON_LINKS);
    expect(unmarked).toEqual([]);
  });

  it('a link drawn as a button keeps its button colours on hover (the link hover is for plain links only)', () => {
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    expect(app).not.toMatch(/(^|\n)a:hover \{/);
    // An exact marker class, never a substring match (a plain link whose class merely contains "btn-" keeps
    // its hover colour).
    expect(app).not.toMatch(/class\*=/);
    expect(app).toMatch(/\na:not\(\.btn\):hover \{/);
    expect(app).toMatch(/\[data-theme="light"\] a:not\(\.btn\):hover \{/);
    expect(readFileSync(join(SRC, 'lib/components/shared/Button.svelte'), 'utf8')).toMatch(/class="btn btn-\{variant\}/);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('linkGuard', files(SRC), 100));
});
