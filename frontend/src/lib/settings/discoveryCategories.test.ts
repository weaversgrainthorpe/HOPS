// Task 63: the discovery categories have one source, the server (GET /api/discovery/categories).
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve, relative } from 'node:path';
import { categoryShown, categoryUsesText } from './discoveryCategories';
import { categoryList, BUILTIN_DISCOVERY_CATEGORIES } from '../../test/discoveryCategoryFixture';

describe('categoryShown', () => {
  const list = categoryList([{ slug: 'lab', name: 'Lab', icon: 'mdi:flask' }]).categories;
  it('names a category from the list, yours included', () => {
    expect(categoryShown(list, 'lab')).toEqual({ slug: 'lab', name: 'Lab', icon: 'mdi:flask', note: '' });
    expect(categoryShown(list, 'automation').name).toBe('Smart home');
  });
  it('shows one that no longer exists as Other, with a note (never silently)', () => {
    const s = categoryShown(list, 'old-lab');
    expect(s.slug).toBe('other');
    expect(s.note).toContain('Its category no longer exists');
  });
  it('before the list is read, shows the stored name, never a guess', () => {
    expect(categoryShown([], 'lab')).toMatchObject({ name: 'lab', note: '' });
  });
});

// A category row's uses, in the one number style over 999 (review 1 of Task 179, finding 2).
describe('categoryUsesText', () => {
  it('detectors and scan results, with the latest scan when it differs; unknown said so', () => {
    expect(categoryUsesText({ detectors: 1, results: 1234, latestResults: 1500 })).toBe('1 detector · 1,234 scan results (1,500 in the latest scan)');
    expect(categoryUsesText({ detectors: 2, results: 1, latestResults: 1 })).toBe('2 detectors · 1 scan result');
    expect(categoryUsesText(undefined)).toBe('uses unknown');
  });
});

// The guard: no copy of the category list is kept in the app's code. Everything reads the server.
const SRC = resolve(process.cwd(), 'src');
function files(dir: string): string[] {
  const out: string[] = [];
  for (const n of readdirSync(dir)) {
    const p = join(dir, n);
    // src/test holds test-only code (the fixture with the built-ins, checked against the server's
    // list by the Go test TestFrontendCategoryFixtureMatchesBuiltins); the app never imports it.
    if (statSync(p).isDirectory()) {
      if (p !== join(SRC, 'test')) out.push(...files(p));
    } else if (/\.(ts|svelte)$/.test(n) && !/\.test\.ts$/.test(n) && !/^set-categories-.*\.ts$/.test(n)) out.push(p);
    // The generated set-categories-*.ts files (Tasks 149–150) are ICON sets' own category names
    // (Dashboard Icons has a "Security" too); they are not a copy of the discovery list.
  }
  return out;
}

describe('no hard-coded discovery category list in the frontend', () => {
  const app = files(SRC).map((p) => ({ path: relative(SRC, p), src: readFileSync(p, 'utf8') }));
  it('has no CATEGORY_LIST, no DiscoveryCategory union and no copy of the built-in names', () => {
    const hits: string[] = [];
    for (const f of app) {
      if (/\bCATEGORY_LIST\b|\bDiscoveryCategory\b(?!Info|List)/.test(f.src)) hits.push(`${f.path}: CATEGORY_LIST / DiscoveryCategory`);
      // Several built-in display names together are a copy of the list ("Other" is the one fallback).
      const names = BUILTIN_DISCOVERY_CATEGORIES.map((c) => c.name).filter((n) => n !== 'Other' && n !== 'Media' && n !== 'Network' && n !== 'Code');
      const found = names.filter((n) => f.src.includes(`'${n}'`) || f.src.includes(`"${n}"`));
      if (found.length >= 3) hits.push(`${f.path}: ${found.join(', ')}`);
      if (/'mdi:home-automation'|'mdi:cctv'|'mdi:monitor-dashboard'/.test(f.src) && /slug/.test(f.src)) hits.push(`${f.path}: built-in category icons`);
    }
    expect(hits).toEqual([]);
  });
});
