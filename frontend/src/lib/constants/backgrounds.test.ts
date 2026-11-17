import { describe, it, expect } from 'vitest';
import { BACKGROUND_PRESETS, BACKGROUND_CATEGORIES } from './backgrounds';

// Task 58 guards for the built-in backgrounds. (That no two presets are the same picture is checked in
// Go, on the stored files: backend/internal/assets/presets_test.go.)
describe('built-in backgrounds', () => {
  it('no two share a name, ignoring case', () => {
    const seen = new Map<string, string>();
    for (const p of BACKGROUND_PRESETS) {
      const key = p.name.trim().toLowerCase();
      expect(seen.get(key), `${p.id} "${p.name}" has the same name as ${seen.get(key)}`).toBeUndefined();
      seen.set(key, p.id);
    }
  });

  it('ids are unique (saved choices and lists refer to them; they never change)', () => {
    const ids = BACKGROUND_PRESETS.map((p) => p.id);
    expect(new Set(ids).size).toBe(ids.length);
  });

  it('every one is in a category that exists', () => {
    const cats = new Set(BACKGROUND_CATEGORIES.map((c) => c.id));
    for (const p of BACKGROUND_PRESETS) expect(cats.has(p.category), `${p.id}: ${p.category}`).toBe(true);
  });

  it('no two share a picture: one entry, one file, so a picture never shows under two names', () => {
    const seen = new Map<string, string>();
    for (const p of BACKGROUND_PRESETS) {
      expect(seen.get(p.url), `${p.id} uses ${p.url}, as ${seen.get(p.url)} does`).toBeUndefined();
      seen.set(p.url, p.id);
    }
  });

  it('the renamed duplicates say what they show (Task 58)', () => {
    const byId = (id: string) => BACKGROUND_PRESETS.find((p) => p.id === id)!;
    expect(BACKGROUND_PRESETS.filter((p) => p.name === 'Data center')).toHaveLength(0);
    expect(byId('network-2').name).toBe('Patch panel cables');
    expect(byId('storage-4')).toMatchObject({ name: 'Blue-lit motherboard', category: 'tech' });
    expect(byId('server-2')).toMatchObject({ name: 'Soldering at the bench', category: 'homelab' });
    expect(byId('smarthome-1').url).toBe('/presets/modern-smart-home.jpg');
    expect(byId('docker-5')).toMatchObject({ name: 'Warehouse shelves', category: 'storage' });
    expect(byId('minimal-2').name).toBe('Pink to orange');
  });
});
