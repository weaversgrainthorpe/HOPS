import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, it, expect } from 'vitest';

// Phase 3.6e: a toast's text, and the notice's "may be out of date (…)" reason, wrap a long unbroken word (an address,
// a file name) inside their box, never run off the screen.
describe('long words wrap', () => {
  const rule = (file: string, selector: string) => {
    const src = readFileSync(resolve(__dirname, file), 'utf8');
    const m = src.match(new RegExp(`\\n\\s*${selector.replace('.', '\\.')}\\s*\\{([^}]*)\\}`));
    return m?.[1] ?? '';
  };
  it("in a toast's message", () => {
    expect(rule('Toast.svelte', '.toast-message')).toMatch(/overflow-wrap:\s*anywhere/);
    expect(rule('Toast.svelte', '.toast-message')).toMatch(/min-width:\s*0/);
  });
  it("in the notice's out-of-date reason", () => {
    expect(rule('NoticesBanner.svelte', '.stale')).toMatch(/overflow-wrap:\s*anywhere/);
  });
});
