// A29-10 (R23): the loading boxes move by opacity only, so a slow HOPS doesn't repaint dozens of them on every frame.
import { it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

it('the loading shimmer animates opacity and nothing else', () => {
  const src = readFileSync(resolve(process.cwd(), 'src/lib/components/Skeleton.svelte'), 'utf8');
  const frames = /@keyframes skeleton-pulse \{([\s\S]*?)\n  \}/.exec(src)![1];
  expect([...new Set([...frames.matchAll(/([a-z-]+):/g)].map((m) => m[1]))]).toEqual(['opacity']);
  expect(src).toContain('animation: skeleton-pulse 1.5s ease-in-out infinite;');
});
