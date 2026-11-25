// Error-look guard (consistency audit E1, E2, E3, E5 and W5, 2026-11-17). Cheap greps that keep the
// one approach from drifting back:
// - error words say "Couldn't …", never "Failed to …" or "could not be loaded";
// - no hard-coded red: colours come from the theme (--color-error for fills, --color-error-text for words);
// - no undefined --error / --danger tokens with a hard-coded fallback;
// - a failure in Search never wears the grey "no matches" style;
// - "can't reach HOPS" is drawn by shared/ConnectionNotice, not a hand-made banner.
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
    else if (/\.(ts|svelte|css)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) out.push(p);
  }
  return out;
}

const files = shippedFiles(SRC).map((f) => ({ rel: f.slice(SRC.length + 1), text: readFileSync(f, 'utf8') }));
// Comment lines are left out: they may quote a browser's own words ("Failed to fetch").
const code = (text: string) => text.split('\n').filter((l) => !/^\s*(\/\/|\*|\/\*)/.test(l)).join('\n');
const offending = (re: RegExp, skip: (rel: string) => boolean = () => false) =>
  files.filter((f) => !skip(f.rel) && re.test(code(f.text))).map((f) => f.rel);

describe('error look', () => {
  it('error text says "Couldn\'t", never "Failed to" or "could not be loaded"', () => {
    // Anywhere in a string or in markup text, not only at its start ("… : Failed to …").
    expect(offending(/['"`>][^'"`<\n]*\bFailed to [a-z]/)).toEqual([]);
    expect(offending(/could not be loaded/i)).toEqual([]);
  });

  it('error text says "Couldn\'t <verb>", never "<Verb> failed" (Task 66, W4)', () => {
    expect(offending(/['"`>][^'"`<\n]*\b[A-Z][a-z]+ failed\b/)).toEqual([]);
    // Lowercase fallbacks too: a whole string that is only "<word> failed" ('fetch failed', 'reset failed').
    expect(offending(/['"`](fetch|navigation|request|delete|upload|reset|decode|save|check|toggle|load) failed['"`]/)).toEqual([]);
  });

  it('no hard-coded #ef4444 red outside the theme definitions and the colour picker', () => {
    expect(offending(/#ef4444/i, (rel) => rel === 'app.css' || rel.endsWith('ColorPicker.svelte') || rel.includes('stores/theme') || rel.endsWith('constants/colors.ts'))).toEqual([]);
  });

  it('no undefined --error or --danger token', () => {
    expect(offending(/var\(--(error|danger)[,)]/)).toEqual([]);
  });

  it('a Search failure is never in the grey "no results" style', () => {
    expect(offending(/class="search-no-results"\s+role="alert"/)).toEqual([]);
  });

  it('the old hand-made "can\'t reach" banners are gone', () => {
    expect(offending(/class="(offline-banner|session-notice)"/)).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('errorLookGuard', shippedFiles(SRC), 300));
});
