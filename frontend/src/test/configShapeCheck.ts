import { afterEach, beforeEach } from 'vitest';
import type { Readable } from 'svelte/store';
import { wireFixture } from './wireShape';

// The fixture sweep (Task R3.2b, 2026-12-01): every whole dashboard put into the config store, by a test or by the
// code under test, is checked to be the wire form (wireFixture), so a fixture in an old or impossible shape fails the
// test (when it ends, naming each problem), never passes against data the server would never send. An index entry (`partial`) has
// no tabs to check.

let allowed: string | null = null;
const problems: string[] = [];

/**
 * For the one test that puts a shape the server never sends into the config store on purpose (to show how the page
 * copes with it): the check stands down until the test ends. `why` says what the odd shape is for.
 */
export function allowOddConfigThisTest(why: string): void {
  if (!why.trim()) throw new Error('allowOddConfigThisTest: say why');
  allowed = why;
}

export function installConfigShapeCheck(): void {
  const watched = new WeakSet<object>();
  // Imported here, per test, not at the top: this setup file runs before a test file's vi.mock calls take effect,
  // so a top-level import would load the config store over the real modules the test file mocks.
  beforeEach(async () => {
    const config = (await import('#lib/stores/config.ts')).config as Readable<{ dashboards?: unknown[] } | null> | undefined;
    if (!config || typeof config.subscribe !== 'function' || watched.has(config)) return;
    watched.add(config);
    // Noted, not thrown here: a throw inside a store subscriber would stop svelte's shared subscriber queue and
    // break every store for the rest of the file. The test fails when it ends (below), naming each problem.
    config.subscribe((c) => {
      if (allowed !== null) return;
      for (const d of (c?.dashboards ?? []) as { id?: unknown; partial?: unknown; tabs?: unknown }[]) {
        if (!d || (d.partial === true && d.tabs === undefined)) continue;
        try {
          wireFixture(d);
        } catch (e) {
          problems.push(`dashboard ${String(d.id)}: ${(e as Error).message}`);
        }
      }
    });
  });
  afterEach(() => {
    allowed = null;
    const found = [...new Set(problems)];
    problems.length = 0;
    if (found.length) throw new Error(`the config store was given a dashboard that is not the wire form:\n${found.join('\n')}`);
  });
}
