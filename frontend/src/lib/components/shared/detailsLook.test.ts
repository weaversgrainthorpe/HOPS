// Review B7 (R3.6c round 3; tenet 12 "shared rather than copied"): a notice's list behind a fold (details.list) has
// one look, written once in app.css. A component says only where its fold sits (a margin above it, a line of its own,
// its text alignment), never the look itself (the words' size, wrapping, the box; a list is never capped or scrolled:
// Long lists).
// The owner's ruling (2026-12-08, fix round 25, guard change approved "ok"): "failure technical details should go".
// No failure screen has a Details fold (details.problem-details, or a bare <pre> of technical words): each failure
// says, in its own words, how much it matters, what it means and what to do; the technical side is in HOPS's log.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { guardCoverage } from '../../../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');
const files = (dir: string): string[] =>
  readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    return statSync(p).isDirectory() ? files(p) : p.endsWith('.svelte') ? [p] : [];
  });
const styleOf = (s: string) => (s.match(/<style[^>]*>([\s\S]*?)<\/style>/)?.[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');
const rules = (css: string) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((m) => ({ sel: m[1].trim().replace(/\s+/g, ' '), body: m[2] }));
const LOOK = /\b(font-size|white-space|max-height|overflow|overflow-x|overflow-y|overflow-wrap|word-break|padding|padding-left|font-family|background|border|border-radius)\s*:/;

const all = files(SRC).map((f) => ({ rel: relative(SRC, f), text: readFileSync(f, 'utf8') }));
const users = all.filter((f) => /<details class="list"/.test(f.text));

// The failure screens the owner named (round 24's list): each once had a Details fold.
const FAILURE_SCREENS = ['lib/components/admin/DatabaseCheck.svelte', 'lib/components/admin/BackupsPanel.svelte',
  'lib/components/NoticesBanner.svelte', 'routes/settings/discovery/detectors/+page.svelte',
  'lib/components/MigrationFailed.svelte'];

describe('one list fold, and no Details fold on a failure screen (review B7; owner, 2026-12-08)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('detailsLook', all.map((f) => f.rel), 100));

  it('app.css draws the list fold, and no Details box', () => {
    const app = rules(readFileSync(join(SRC, 'app.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, ''));
    const body = (sel: string) => app.find((r) => r.sel === sel)?.body ?? '';
    expect(app.filter((r) => /\.problem-details\b/.test(r.sel)).map((r) => r.sel)).toEqual([]);
    // Not even a note of the old box (its words, size and scroll) is left to copy from.
    expect(readFileSync(join(SRC, 'app.css'), 'utf8')).not.toMatch(/problem-details|THE Details fold/);
    expect(body('details.list')).toMatch(/font-size: var\(--font-small\)/);
    // Every line of a list fold is in the page (owner, 2026-12-08, Long lists: app.css); never a box that scrolls.
    expect(body('details.list ul')).not.toMatch(/max-height|overflow-y|overflow:\s*(auto|scroll|hidden)/);
  });

  it('every component that draws a list fold keeps no copy of the look', () => {
    for (const named of ['lib/components/NoticesBanner.svelte']) {
      expect(users.map((u) => u.rel)).toContain(named);
    }
    const copies = users.flatMap((u) =>
      rules(styleOf(u.text))
        .filter((r) => /(^|[\s,])\.list\b/.test(r.sel) && LOOK.test(r.body))
        .map((r) => `${u.rel}: ${r.sel} { ${r.body.trim()} }`));
    expect(copies).toEqual([]);
  });

  it('no failure screen has a Details fold or a box of technical words', () => {
    for (const named of FAILURE_SCREENS) {
      expect(all.map((f) => f.rel)).toContain(named);
    }
    const folds = all.flatMap((f) =>
      [...f.text.matchAll(/<details class="problem-details"[\s\S]*?<\/details>|<summary>\s*Details\s*<\/summary>/g)]
        .map((m) => `${f.rel}: ${m[0]}`));
    expect(folds).toEqual([]);
    const boxes = all
      .filter((f) => FAILURE_SCREENS.includes(f.rel))
      .flatMap((f) => [...f.text.matchAll(/<pre[\s>][\s\S]*?<\/pre>/g)].map((m) => `${f.rel}: ${m[0]}`));
    expect(boxes).toEqual([]);
    // No component keeps a look of its own for a Details box, or a class for one.
    const screen = (f: { rel: string }) => FAILURE_SCREENS.includes(f.rel);
    const looks = all.flatMap((f) => rules(styleOf(f.text))
      .filter((r) => /\.problem-details\b/.test(r.sel) || (screen(f) && /\.detail\b/.test(r.sel)))
      .map((r) => `${f.rel}: ${r.sel}`));
    expect(looks).toEqual([]);
    expect(all.filter((f) => /class="problem-details"/.test(f.text) || (screen(f) && /class="detail"/.test(f.text)))
      .map((f) => f.rel)).toEqual([]);
    // The failed-upgrade page shows the words it is given, never the technical words it once held ($migrationFailure).
    const failed = all.find((f) => f.rel === 'lib/components/MigrationFailed.svelte')!.text.replace(/<!--[\s\S]*?-->/g, '');
    expect(failed).not.toMatch(/\{\$migrationFailure\}/);
  });
});
