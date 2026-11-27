// Icon vocabulary guard (icon audit, 2026-11-16). Import, Export, Upload, Download and Select file each
// have ONE icon everywhere in the UI, so the same action never shows two glyphs and two actions never
// share one. Two checks: (1) a label that starts with Import / Export / Upload / Download must sit next
// to its vocabulary icon; (2) the retired glyphs may not return anywhere in shipped source.
// Limitation of (1): it pairs a label with the icons on its own line and the line above (the usual
// `<Icon …/>` then label shape). An icon two or more lines from its label is not checked, and an
// unrelated icon on the line above a label is taken as its icon; keep the two adjacent.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');
const VOCAB: Record<string, string> = {
  import: 'mdi:import',
  export: 'mdi:export',
  upload: 'mdi:upload',
  download: 'mdi:download',
  // The pencil is Edit… alone; Rename has its own (shared/actions.ts, B2).
  rename: 'mdi:form-textbox'
};
// R24, one icon one meaning (owner-approved 2026-11-27, Task 187): the pin means "kept until you
// delete it" and nothing else. mdi:pin (pinned) and mdi:pin-outline (not pinned) are drawn only by the
// backup rows' pin button, so no other screen borrows the glyph for another meaning.
const PIN_ICONS = ['mdi:pin', 'mdi:pin-outline'];
const PIN_OWNERS = new Set(['lib/components/admin/BackupsPanel.svelte']);

// Retired for the actions above (and for Select file, which is mdi:folder-open-outline), plus the
// names the audit moved off: airplay and home-export-outline (now export), landscape (now
// image-filter-hdr). mdi:workflow is not here: it is a stored-value alias, kept in icon-keep.txt.
const RETIRED = [
  'mdi:tray-arrow-up', 'mdi:tray-arrow-down', 'mdi:cloud-upload', 'mdi:cloud-upload-outline', 'mdi:file-upload',
  'mdi:download-multiple', 'mdi:airplay', 'mdi:home-export-outline', 'mdi:landscape',
  // UI rulebook 58 (Task 74): status icons are outline everywhere.
  'mdi:alert', 'mdi:alert-circle', 'mdi:check-circle'
];

function shippedFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) {
      if (name === 'test') continue;
      out.push(...shippedFiles(p));
    } else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name) && name !== 'offline-bundle.ts' && name !== 'icon-names.ts') {
      out.push(p);
    }
  }
  return out;
}

const ICON_RE = /mdi:[a-z0-9-]+/g;
// A visible label that starts with the action word: `>Import CSV`, `> Export all`, or `label: 'Upload'`.
const LABEL_RE = />\s*(Import|Export|Upload|Download|Rename)\b|label:\s*['"`](Import|Export|Upload|Download|Rename)\b/;

describe('icon vocabulary', () => {
  const files = shippedFiles(SRC).map((f) => ({ rel: f.slice(SRC.length + 1), lines: readFileSync(f, 'utf8').split('\n') }));

  it('an Import / Export / Upload / Download label is paired with its vocabulary icon', () => {
    const bad: string[] = [];
    for (const { rel, lines } of files) {
      lines.forEach((line, i) => {
        const m = LABEL_RE.exec(line);
        if (!m) return;
        const word = (m[1] ?? m[2]).toLowerCase();
        // The icon sits on the same line or the line above (the usual <Icon/> then label shape).
        const near = [lines[i - 1] ?? '', line].join('\n');
        const icons: string[] = near.match(ICON_RE) ?? [];
        if (icons.length && !icons.includes(VOCAB[word])) bad.push(`${rel}:${i + 1} ${word} label uses ${icons.join(', ')}, want ${VOCAB[word]}`);
      });
    }
    expect(bad).toEqual([]);
  });

  it('the pin (kept until you delete it) is drawn only by the backup rows\' pin button', () => {
    const hits: string[] = [];
    for (const { rel, lines } of files) {
      if (PIN_OWNERS.has(rel)) continue;
      lines.forEach((line, i) => {
        for (const m of line.match(ICON_RE) ?? []) if (PIN_ICONS.includes(m)) hits.push(`${rel}:${i + 1} ${m}`);
      });
    }
    expect(hits).toEqual([]);
    // And the owner does draw it, so the check above never passes over nothing.
    const owner = files.find((f) => PIN_OWNERS.has(f.rel));
    expect(owner?.lines.join('\n')).toMatch(/mdi:pin-outline/);
  });

  it('the retired upload/download/tray glyphs are gone from shipped source', () => {
    const hits: string[] = [];
    for (const { rel, lines } of files) {
      lines.forEach((line, i) => {
        for (const m of line.match(ICON_RE) ?? []) if (RETIRED.includes(m)) hits.push(`${rel}:${i + 1} ${m}`);
      });
    }
    expect(hits).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('iconVocabulary', shippedFiles(SRC), 300));
});
