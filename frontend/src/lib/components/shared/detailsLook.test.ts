// Review B7 (R3.6c round 3; tenet 12 "shared rather than copied"): a problem's or notice's technical words behind
// Details (details.problem-details) and a notice's list behind a fold (details.list) have one look, written once in
// app.css. A component says only where its fold sits (a margin above it, a line of its own, its text alignment),
// never the look itself (the words' size, wrapping, the box; a list is never capped or scrolled: Long lists).
// The owner's ruling (2026-12-05, "The rulebook's box"): the technical words are the UI rulebook's code block (entry 9),
// a <pre> on --bg-primary that scrolls inside itself, in every place that has Details.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const SRC = resolve(process.cwd(), 'src');
const files = (dir: string): string[] =>
  readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    return statSync(p).isDirectory() ? files(p) : p.endsWith('.svelte') ? [p] : [];
  });
const styleOf = (s: string) => (s.match(/<style[^>]*>([\s\S]*?)<\/style>/)?.[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');
const rules = (css: string) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((m) => ({ sel: m[1].trim().replace(/\s+/g, ' '), body: m[2] }));
const LOOK = /\b(font-size|white-space|max-height|overflow|overflow-x|overflow-y|overflow-wrap|word-break|padding|padding-left|font-family|background|border|border-radius)\s*:/;

const users = files(SRC)
  .map((f) => ({ rel: relative(SRC, f), text: readFileSync(f, 'utf8') }))
  .filter((f) => /<details class="(problem-details|list)"/.test(f.text));

describe('one Details look and one list fold (review B7)', () => {
  it('app.css draws both', () => {
    const app = rules(readFileSync(join(SRC, 'app.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, ''));
    const body = (sel: string) => app.find((r) => r.sel === sel)?.body ?? '';
    expect(body('.problem-details')).toMatch(/margin-top: 0\.5rem/);
    const pre = body('.problem-details pre');
    expect(pre).toMatch(/background: var\(--bg-primary\)/);
    expect(pre).toMatch(/color: var\(--text-primary\)/);
    expect(pre).toMatch(/border: 1px solid var\(--border\)/);
    expect(pre).toMatch(/overflow: auto/);
    expect(pre).toMatch(/white-space: pre;/);
    expect(pre).toMatch(/max-height: \d/);
    expect(body('details.list')).toMatch(/font-size: var\(--font-small\)/);
    // Every line of a list fold is in the page (owner, 2026-12-08, Long lists: app.css); never a box that scrolls.
    expect(body('details.list ul')).not.toMatch(/max-height|overflow-y|overflow:\s*(auto|scroll|hidden)/);
  });

  it('every component that draws one keeps no copy of the look', () => {
    // The places the owner named: they all draw one, so this reads them all.
    for (const named of ['lib/components/editor/UnknownFieldsNotice.svelte', 'lib/components/admin/DatabaseCheck.svelte',
      'lib/components/admin/BackupsPanel.svelte', 'lib/components/NoticesBanner.svelte',
      'routes/settings/discovery/detectors/+page.svelte', 'lib/components/MigrationFailed.svelte']) {
      expect(users.map((u) => u.rel)).toContain(named);
    }
    const copies = users.flatMap((u) =>
      rules(styleOf(u.text))
        .filter((r) => /(^|[\s,])\.(problem-details|list)\b/.test(r.sel) && LOOK.test(r.body))
        .map((r) => `${u.rel}: ${r.sel} { ${r.body.trim()} }`));
    expect(copies).toEqual([]);
  });

  it('every Details holds its technical words in the one box (a <pre>)', () => {
    const bare = users.flatMap((u) =>
      [...u.text.matchAll(/<details class="problem-details">([\s\S]*?)<\/details>/g)]
        .filter((m) => !/<\/summary>\s*<pre[\s>]/.test(m[1]))
        .map((m) => `${u.rel}: ${m[0]}`));
    expect(bare).toEqual([]);
  });
});
