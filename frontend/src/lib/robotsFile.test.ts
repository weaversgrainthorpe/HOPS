import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// A HOPS reachable from the internet asks search engines not to list it: its pages are one home's own dashboards.
describe('robots.txt', () => {
  it('asks every search engine to leave the whole of HOPS alone', () => {
    const lines = readFileSync(resolve(process.cwd(), 'static/robots.txt'), 'utf8')
      .split('\n').map((l) => l.trim()).filter((l) => l && !l.startsWith('#'));
    expect(lines).toEqual(['User-agent: *', 'Disallow: /']);
  });
});
