// Dialog and confirm-question guard (consistency audit M1, M3, C1; Task 53). Every dialog is the shared
// Modal (one backdrop, header, close button, Escape and portal), every Modal has a title icon (or a
// header of its own, About's logo), and every confirm question names the thing as a question
// ("Delete "Name"?") and ends "This can't be undone." where it can't be. These grep the shipped source,
// so a hand-built dialog or a "Delete icon" title can't come back unseen.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const SRC = resolve(process.cwd(), 'src');

function shippedFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) {
      if (name === 'test') continue;
      out.push(...shippedFiles(p));
    } else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) {
      out.push(p);
    }
  }
  return out;
}

const files = shippedFiles(SRC).map((p) => ({ path: relative(SRC, p), text: readFileSync(p, 'utf8') }));
const svelte = files.filter((f) => f.path.endsWith('.svelte'));

// The shared Modal and ConfirmModal, and the panels that are not dialogs in the usual sense (the
// audit's "special panels": Search, the page-in-a-window and pop-up tiles, the party easter egg).
const OWN_DIALOG_MARKUP = new Set([
  'lib/components/shared/Modal.svelte',
  'lib/components/ConfirmModal.svelte',
  'lib/components/SearchModal.svelte',
  'lib/components/IframeModal.svelte',
  'lib/components/PopupModal.svelte',
  'lib/components/PartyTime.svelte'
]);

describe('dialogs are the shared Modal', () => {
  it('no other component builds its own dialog (role="dialog" or a .modal-backdrop)', () => {
    const handBuilt = svelte
      .filter((f) => !OWN_DIALOG_MARKUP.has(f.path))
      .filter((f) => /\srole="dialog"|class="modal-(backdrop|overlay)\b/.test(f.text))
      .map((f) => f.path);
    expect(handBuilt).toEqual([]);
  });

  it('every Modal has a title icon, or a header of its own', () => {
    const missing: string[] = [];
    for (const f of svelte) {
      if (f.path === 'lib/components/shared/Modal.svelte') continue;
      for (const m of f.text.matchAll(/<Modal\b[^>]*>/g)) {
        const tag = m[0];
        if (/\btitleIcon=/.test(tag)) continue;
        // A header snippet straight after the tag (About's logo, the background picker's place line).
        const after = f.text.slice(m.index! + tag.length, m.index! + tag.length + 200);
        if (/^\s*{#snippet header\(\)}/.test(after)) continue;
        missing.push(`${f.path}: ${tag.slice(0, 80)}`);
      }
    }
    expect(missing).toEqual([]);
  });
});

describe('confirm questions', () => {
  const titles = files.flatMap((f) =>
    [...f.text.matchAll(/\btitle:\s*(['"`])((?:Delete|Restore|Remove|Reset)\b(?:(?!\1).)*)\1/g)].map((m) => ({ path: f.path, title: m[2] }))
  );

  it('a delete, restore or reset question is a question ("Delete "Name"?"), never a bare noun phrase', () => {
    expect(titles.length).toBeGreaterThan(5);
    expect(titles.filter((t) => !t.title.trim().endsWith('?')).map((t) => `${t.path}: ${t.title}`)).toEqual([]);
  });

  it('the no-undo line is always "This can\'t be undone."', () => {
    const odd = files.filter((f) => /cannot be undone|can not be undone|removes it for good/i.test(f.text)).map((f) => f.path);
    expect(odd).toEqual([]);
  });
});
