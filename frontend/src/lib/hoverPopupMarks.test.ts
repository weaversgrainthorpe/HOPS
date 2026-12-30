// Task 143: data-hover-popup tells the screen census "this element's HOPS pop-up is its hover name" (no
// `title`, rulebook 33). The hover card's action sets it only while it has a pop-up (hoverCard.test.ts).
// A mark written by hand in markup is checked here: every file that writes one is listed, and each marked
// element really opens a pop-up (role=tooltip) on keyboard focus. A new hand-written mark fails until it is
// added here with its own check.
import { describe, it, expect, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const getBackendVersion = vi.fn(async () => ({ version: '3.2.0' }));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts')),
  getBackendVersion: () => getBackendVersion()
}));

import BackendStatus from './components/BackendStatus.svelte';
import PreviewThumb from './components/shared/PreviewThumb.svelte';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(__dirname, '..');
function svelteFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n);
    if (n === 'node_modules') return [];
    return statSync(p).isDirectory() ? svelteFiles(p) : n.endsWith('.svelte') ? [p] : [];
  });
}

describe('hand-written data-hover-popup marks', () => {
  it('only these components write one in markup', () => {
    const marked = svelteFiles(SRC)
      .filter((f) => /\sdata-hover-popup(?=[\s>=])/.test(readFileSync(f, 'utf8')))
      .map((f) => relative(SRC, f))
      .sort();
    expect(marked).toEqual(['lib/components/BackendStatus.svelte', 'lib/components/shared/PreviewThumb.svelte']);
  });

  it('the connection dot: its marked button opens its tooltip', async () => {
    const { container } = render(BackendStatus);
    await new Promise((r) => setTimeout(r, 0));
    const marked = container.querySelectorAll('[data-hover-popup]');
    expect(marked.length).toBe(1);
    await fireEvent.focus(marked[0]);
    expect(document.querySelector('[role="tooltip"]')).not.toBeNull();
  });

  it('PreviewThumb: its marked button opens its popover', async () => {
    const picture = createRawSnippet(() => ({ render: () => '<span>pic</span>' }));
    const { container } = render(PreviewThumb, { props: { name: 'Plex', picture } });
    const marked = container.querySelectorAll('[data-hover-popup]');
    expect(marked.length).toBe(1);
    await fireEvent.focus(marked[0]);
    expect(document.querySelector('[role="tooltip"]')?.textContent).toContain('Plex');
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('hoverPopupMarks', svelteFiles(SRC), 100));
});
