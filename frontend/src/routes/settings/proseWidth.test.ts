// The settings width rule (routes/settings/+layout.svelte): text uses the full width of its section,
// with no reading-measure cap. A page's own narrow cap on prose (max-width in ch, as the helpers page
// had: its Add a computer text wrapped early with empty space to the right) breaks it. Input fields
// may keep a sensible width; those caps are in rem and on the input itself.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';

function svelteFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...svelteFiles(p));
    else if (name.endsWith('.svelte')) out.push(p);
  }
  return out;
}

describe('settings prose uses the section width', () => {
  it('no Settings page or admin component caps text with max-width in ch', () => {
    const src = resolve(process.cwd(), 'src');
    const files = [...svelteFiles(join(src, 'routes/settings')), ...svelteFiles(join(src, 'lib/components/admin'))];
    expect(files.length).toBeGreaterThan(20);
    const capped = files.filter((f) => /max-width:\s*[\d.]+ch\b/.test(readFileSync(f, 'utf8')));
    expect(capped).toEqual([]);
  });

  it('the helpers page keeps its width cap on the input, not on the text', () => {
    const page = readFileSync(resolve(process.cwd(), 'src/routes/settings/helpers/+page.svelte'), 'utf8');
    const block = (sel: string) => page.match(new RegExp(`\\n  ${sel.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`))?.[1] ?? '';
    expect(block('.field')).not.toMatch(/max-width/);
    expect(block('.intro')).not.toMatch(/max-width/);
    expect(block('.field input')).toMatch(/max-width/);
  });
});
