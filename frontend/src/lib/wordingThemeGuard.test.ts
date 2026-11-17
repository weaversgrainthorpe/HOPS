// Consistency batch G guard (Task 56, audit W1–W3, T1, T3 and the owner's K2 / search additions): cheap grep
// checks so the inconsistencies don't come back.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';

const SRC = resolve(process.cwd(), 'src');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf8');
const style = (text: string) => /<style[^>]*>([\s\S]*?)<\/style>/.exec(text)?.[1] ?? '';

function shippedFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...shippedFiles(p));
    else if (/\.(svelte|ts)$/.test(name) && !/\.test\.ts$/.test(name)) out.push(p);
  }
  return out;
}
const shipped = shippedFiles(SRC).map((p) => ({ p: p.slice(SRC.length + 1), text: readFileSync(p, 'utf8') }));

describe('wording (W1, W2, W3)', () => {
  it('W1: the user\'s own icon category is "Uploads" (Settings › Icons) in every message, one source', () => {
    for (const { p, text } of shipped) {
      expect(text, p).not.toMatch(/Icons › Uploads|Uploads category \(Settings/);
    }
    expect(read('lib/icons/iconManage.ts')).toContain("export const UPLOADS_PLACE = 'Uploads (Settings › Icons)'");
    // The server's import message names the place the same way (backend api/handlers.go).
    const handlers = readFileSync(resolve(process.cwd(), '../backend/internal/api/handlers.go'), 'utf8');
    expect(handlers).not.toMatch(/Icons \(Uploads\)|icon\(s\) to/);
    expect(handlers).toContain('to Uploads (Settings › Icons)');
  });
  it('W2: status checks are On or Off in what the reports say, never "Disabled"', () => {
    for (const rel of ['lib/components/admin/BlockedStatusChecks.svelte', 'lib/components/admin/CheckAllLinks.svelte']) {
      const lines = read(rel).split('\n').filter((l) => !/^\s*(\/\/|\*|\/\*|<!--)/.test(l));
      expect(lines.join('\n'), rel).not.toMatch(/(is|are) Disabled\b|Enable them/);
    }
  });
  it('W3: a minimised folder\'s name counts tiles and folders, never "items"', () => {
    expect(read('lib/components/layout/Folder.svelte')).not.toMatch(/folder with \$\{itemCount\}|'item' : 'items'/);
  });
});

describe('theme and text size (T1, T3)', () => {
  // The top-of-page banners and Settings' backup problem card: the theme's colours (app.css .status-banner,
  // .btn-secondary), never a fixed colour, so a preset recolours them like every other notice.
  const BANNERS = [
    'lib/components/ParkedDraftBanner.svelte',
    'lib/components/ConflictBanner.svelte',
    'lib/components/VersionMismatchBanner.svelte',
    'lib/components/NoticesBanner.svelte',
    'lib/components/MigrationFailed.svelte',
    'lib/components/admin/BackupsPanel.svelte'
  ];
  it.each(BANNERS)('T1: %s uses no fixed colour', (rel) => {
    expect(style(read(rel)), rel).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(|linear-gradient/);
  });
  it('T1: every top-of-page banner uses the one banner look', () => {
    for (const rel of BANNERS.slice(0, 5)) expect(read(rel), rel).toContain('status-banner');
  });
  it('K2: the fix in a folder\'s bar is a normal control: no warning colour in its style', () => {
    const css = style(read('lib/components/layout/Folder.svelte'));
    const rules = [...css.matchAll(/([^{}]*\.bar-box-notes button[^{}]*)\{([^}]*)\}/g)];
    expect(rules.length).toBeGreaterThan(0);
    for (const [, sel, body] of rules) expect(body, sel).not.toMatch(/currentColor|--color-error|--danger|(?:^|[^-])color:\s*inherit/m);
  });
  it('T3: a folder\'s notes follow the text size (rem, never a fixed px text size)', () => {
    expect(style(read('lib/components/layout/Folder.svelte'))).not.toMatch(/font-size:\s*\d+(\.\d+)?px/);
  });
});

describe('the standard close button (owner: search\'s "Esc" box)', () => {
  it('every dialog header draws the one shared × (shared/CloseButton); search has no clickable Esc box', () => {
    for (const rel of ['lib/components/shared/Modal.svelte', 'lib/components/SearchModal.svelte', 'lib/components/PopupModal.svelte', 'lib/components/IframeModal.svelte']) {
      const text = read(rel);
      expect(text, rel).toMatch(/<CloseButton\b/);
      expect(text, rel).not.toMatch(/<button[^>]*close-btn/);
    }
    expect(read('lib/components/SearchModal.svelte')).not.toMatch(/<button[^>]*>\s*<kbd>Esc<\/kbd>/);
  });
});
