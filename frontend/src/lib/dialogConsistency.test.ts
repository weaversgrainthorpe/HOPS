// Dialog and confirm-question guard (consistency audit M1, M3, C1; Task 53). Every dialog is the shared
// Modal (one backdrop, header, close button, Escape and portal), every Modal has a title icon (or a
// header of its own, About's logo), and every confirm question names the thing as a question
// ("Delete "Name"?") and ends "This can't be undone." where it can't be. These grep the shipped source,
// so a hand-built dialog or a "Delete icon" title can't come back unseen.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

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

/**
 * Every `<Modal …>` opening tag, whole: the tag ends at the first `>` outside `{…}` (an arrow
 * function's `=>` in `onClose={() => …}` is not its end) and outside quotes.
 */
function modalTags(text: string): { tag: string; end: number }[] {
  const out: { tag: string; end: number }[] = [];
  for (const m of text.matchAll(/<Modal\b/g)) {
    let depth = 0;
    let quote = '';
    for (let i = m.index! + 6; i < text.length; i++) {
      const c = text[i];
      if (quote) {
        if (c === quote) quote = '';
      } else if (c === '"' || c === "'" || c === '`') quote = c;
      else if (c === '{') depth++;
      else if (c === '}') depth--;
      else if (c === '>' && depth === 0) {
        out.push({ tag: text.slice(m.index!, i + 1), end: i + 1 });
        break;
      }
    }
  }
  return out;
}

/** The string literals in a piece of code ('…', "…" or `…`). */
const literals = (code: string) => [...code.matchAll(/(['"`])((?:(?!\1)[^\\]|\\.)*)\1/g)].map((m) => m[2]);

const files = shippedFiles(SRC).map((p) => ({ path: relative(SRC, p), text: readFileSync(p, 'utf8') }));
const svelte = files.filter((f) => f.path.endsWith('.svelte'));

// The shared Modal and ConfirmModal, and the panels that are not dialogs in the usual sense (the
// audit's "special panels": Search, the page-in-a-window and pop-up tiles, the party easter egg).
const OWN_DIALOG_MARKUP = new Set([
  'lib/components/shared/Modal.svelte',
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
      for (const { tag, end } of modalTags(f.text)) {
        if (/\btitleIcon=/.test(tag)) continue;
        // A header snippet straight after the tag (About's logo, the background picker's place line).
        const after = f.text.slice(end, end + 200);
        if (/^\s*{#snippet header\(\)}/.test(after)) continue;
        missing.push(`${f.path}: ${tag.slice(0, 80)}`);
      }
    }
    expect(missing).toEqual([]);
  });
});

describe('confirm questions', () => {
  // Every title a question could carry: `title: …` / `title = …` in code (a .ts file, or a .svelte
  // file's <script>), and a Modal's `title=…`. Literal or computed (ternaries, template strings): every
  // string in the expression that starts with Delete, Restore, Remove, Reset or Clear is checked.
  const QUESTION = /^(Delete|Restore|Remove|Reset|Clear)\b/;
  const titles = files.flatMap((f) => {
    const code = f.path.endsWith('.svelte')
      ? [...f.text.matchAll(/<script\b[^>]*>([\s\S]*?)<\/script>/g)].map((m) => m[1]).join('\n')
      : f.text;
    const exprs = [...code.matchAll(/\btitle\s*[:=]\s*([^\n]*)/g)].map((m) => m[1]);
    if (f.path.endsWith('.svelte')) {
      for (const { tag } of modalTags(f.text)) {
        const t = tag.match(/\stitle=(\{[^\n]*?\}|"[^"]*")(?=\s|>|$)/);
        if (t) exprs.push(t[1]);
      }
    }
    return exprs.flatMap((e) => literals(e)).filter((l) => QUESTION.test(l)).map((title) => ({ path: f.path, title }));
  });

  it('a delete, restore, reset or clear question is a question ("Delete "Name"?"), never a bare noun phrase', () => {
    expect(titles.length).toBeGreaterThan(5);
    // Computed titles are seen too: a ternary, a `title = …` assignment and a Modal's title={…}.
    const seen = new Set(titles.map((t) => t.path));
    for (const p of ['lib/settings/fileSites.ts', 'lib/editor/selectionActions.ts', 'lib/editor/tabActions.ts', 'lib/components/admin/PictureList.svelte']) {
      expect(seen, p).toContain(p);
    }
    expect(titles.filter((t) => !t.title.trim().endsWith('?')).map((t) => `${t.path}: ${t.title}`)).toEqual([]);
  });

  it('the no-undo line is always "This can\'t be undone."', () => {
    const odd = files.filter((f) => /cannot be undone|can not be undone|removes it for good/i.test(f.text)).map((f) => f.path);
    expect(odd).toEqual([]);
  });
});

// Task 68 (batch J, M1 and X1; owner 2026-11-18 "Closing pop-ups, one rule").
describe('dialog buttons and closing', () => {
  const footers = (text: string) => [...text.matchAll(/\{#snippet (?:footer|\w*[Ff]ooter)\(\)\}([\s\S]*?)\{\/snippet\}/g)].map((m) => m[1]);

  it('every dialog closes with the × top right: no footer Close, and no ActionButton "close" anywhere', () => {
    const bad: string[] = [];
    for (const f of svelte) {
      if (/<ActionButton\b[^>]*\baction=(?:"close"|\{[^}]*'close')/.test(f.text)) bad.push(`${f.path}: ActionButton close`);
      for (const body of footers(f.text)) if (/>\s*Close\b/.test(body)) bad.push(`${f.path}: a footer Close`);
    }
    expect(bad).toEqual([]);
  });

  it('dialog buttons are in the Modal footer, never a .dialog-actions row in the body (M1)', () => {
    expect(svelte.filter((f) => /class="[^"]*\bdialog-actions\b/.test(f.text)).map((f) => f.path)).toEqual([]);
  });

  it('the "don\'t do it" button of a delete question is Cancel, never "Keep icon" / "Keep picture" (M1)', () => {
    expect(svelte.filter((f) => />\s*Keep (icon|picture)\b/.test(f.text)).map((f) => f.path)).toEqual([]);
  });

  it('.field-error and .dialog-form are drawn once, in app.css (X1)', () => {
    const copies = svelte.filter((f) => /^\s*\.(field-error|dialog-form)\s*\{/m.test(f.text)).map((f) => f.path);
    expect(copies).toEqual([]);
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    expect(app).toMatch(/^\.field-error \{/m);
    expect(app).toMatch(/^\.dialog-form \{/m);
  });

  it('icons and pictures share one in-use question and one Edit picture dialog (C1, M3)', () => {
    const text = (p: string) => files.find((f) => f.path === p)!.text;
    // Both kinds are THE one list (PictureList, rework 3.4), so both ask through the same dialogs.
    const p = 'lib/components/admin/PictureList.svelte';
    expect(text(p), p).toContain('<InUseDeleteDialog');
    expect(text(p), p).toContain('uncheckedDeleteText(');
    expect(text(p), p).toContain('<EditPictureDialog');
    expect(text(p), p).toMatch(/\bkind: PictureKind;/);
    // No icon or background screen asks its own way.
    const askers = (re: RegExp) => svelte.filter((f) => re.test(f.text)).map((f) => f.path).sort();
    expect(askers(/<EditPictureDialog\b/)).toEqual([p]);
    expect(askers(/<InUseDeleteDialog\b/)).toEqual([p, 'routes/settings/helpers/+page.svelte']);
  });
});

// UI rulebook 31 (Task 74): four dialog sizes, set by Modal's `size`, never a width of its own.
describe('dialog sizes', () => {
  it('no Modal sets a width of its own (maxWidth=…px): small, medium, large or xlarge only', () => {
    const bad = svelte.filter((f) => /<Modal\b[^>]*\bmaxWidth=/.test(f.text) || /\bmaxWidth="\d+px"/.test(f.text)).map((f) => f.path);
    expect(bad).toEqual([]);
    const modal = svelte.find((f) => f.path === 'lib/components/shared/Modal.svelte')!.text;
    expect(modal).toMatch(/small: '420px', medium: '560px', large: '760px', xlarge: '1000px'/);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('dialogConsistency', shippedFiles(SRC), 100));
});
