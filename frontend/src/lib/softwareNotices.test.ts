import { readFileSync, readdirSync } from 'fs';
import { describe, it, expect } from 'vitest';

// The browser packages THIRD_PARTY_NOTICES.md names are the ones the web pages are built from, at the versions
// package-lock.json has. One added or updated without the notices fails here. (The Go software has its own test:
// backend/cmd/licencesgen.) It doesn't see a new package that a listed one brings in: only what HOPS's source imports.
const RUN = 'run scripts/build-licences.sh and commit what it changes';
const listed = readFileSync('../backend/cmd/licencesgen/browser_packages.txt', 'utf-8')
  .split('\n').map((l) => l.trim()).filter((l) => l && !l.startsWith('#'));

describe('the software named in THIRD_PARTY_NOTICES.md', () => {
  it('gives each browser package at its version in package-lock.json', () => {
    const lock = JSON.parse(readFileSync('package-lock.json', 'utf-8')).packages as Record<string, { version: string }>;
    const inHops = readFileSync('../THIRD_PARTY_NOTICES.md', 'utf-8').split('<!-- software: start')[1].split('\nIn the HOPS helper:\n')[0];
    const named = new Map([...inHops.matchAll(/^\| (\S+) \| (\S+) \|/gm)].map((m) => [m[1], m[2]]));
    expect(listed.length).toBeGreaterThan(5);
    const wrong = listed
      .filter((name) => !lock[`node_modules/${name}`] || named.get(name) !== lock[`node_modules/${name}`].version)
      .map((name) => `${name}: package-lock.json has ${lock[`node_modules/${name}`]?.version}, the notices ${named.get(name)}: ${RUN}`);
    expect(wrong).toEqual([]);
  });

  // Go's own tests of this (backend/internal/licences, helper/cmd/hops-helper) can be answered from Go's cache when only
  // the notices or LICENSE changed: they are outside its modules. This one always looks.
  it('is what every copy of HOPS carries', () => {
    const read = (path: string) => readFileSync(`../${path}`, 'utf-8');
    const missing = [
      ['LICENSE', 'backend/internal/licences/licences.txt'],
      ['THIRD_PARTY_NOTICES.md', 'backend/internal/licences/licences.txt'],
      ['LICENSE', 'helper/internal/licences/licences.txt']
    ].filter(([file, texts]) => !read(texts).includes(read(file)))
      .map(([file, texts]) => `${file} has changed since ${texts} was written: ${RUN}`);
    expect(missing).toEqual([]);
  });

  it('lists every package the source imports', () => {
    const files = readdirSync('src', { recursive: true, encoding: 'utf-8' })
      .map((f) => f.replaceAll('\\', '/'))
      .filter((f) => /\.(ts|js|svelte)$/.test(f) && !/\.(test|spec|d)\.ts$|^test\/|test-support\//.test(f));
    const imported = new Map<string, string>();
    for (const file of files) {
      const text = readFileSync(`src/${file}`, 'utf-8');
      for (const m of text.matchAll(/^\s*(?:import|export)\s(?!type\s)[^'";]*?from\s*['"]([^'"]+)['"]|^\s*import\s*['"]([^'"]+)['"]|\bimport\(\s*['"]([^'"]+)['"]/gm)) {
        const from = m[1] ?? m[2] ?? m[3];
        if (/^[.$#/]/.test(from) || from === 'vitest') continue; // HOPS's own, SvelteKit's names for its own parts, or a test's helper
        imported.set(from.split('/').slice(0, from.startsWith('@') ? 2 : 1).join('/'), file);
      }
    }
    expect([...imported.keys()]).toEqual(expect.arrayContaining(['svelte', '@iconify/svelte', 'qrcode']));
    const missing = [...imported].filter(([name]) => !listed.includes(name))
      .map(([name, file]) => `${name} (src/${file}): add it to backend/cmd/licencesgen/browser_packages.txt, with what it brings in, then ${RUN}`);
    expect(missing).toEqual([]);
  });
});
