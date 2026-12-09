// Guard (Task 66c; widened 2026-12-07, owner: "yes" to catching grid sizes in reader messages; Ruling R4: "It never
// shows ids, codes, raw errors or grid units"): the grid's units are internal and never appear in visible text, on
// either side. In the browser's shipped source (.ts and .svelte, comments aside) and in the server's messages (the Go
// of internal/api, store, configdoc and converters, comments, log-only text and the Details of a refusal aside), a
// text fails when it says:
// - "half-step";
// - a size written as two numbers with × or x between them ("4×3", "4 x 3", `${w}×${h}`, "%d×%d", "%dx%d");
// - cell or cells, grid cell(s), span or spans;
// - a count of columns ("a 48-column grid", "across 12 columns"), or a count of rows beside a word of the layout
//   (a tab, folder, tile, grid or page; a count of a database table's rows in a technical error is not a grid's).
// Allowed: a picture's size in pixels (the text itself names a width, height, pixels, an image, picture or icon:
// "1920×1080" from `${row.width}×${row.height}`, "Icons are shrunk to 128×128"; code beside it naming an icon is not
// enough), a folder's tiles across and down in the four folder readouts only (FOLDER_READOUTS: its cols × rows are
// tiles, what the folder dialog's "most tiles across a page" sets, not grid units), Homer's own setting "number of
// columns" (no count), and a refusal's Details (a store checker problem's third part, a failure's technical cause, a
// String() for the log). Narrowed 2026-12-07 (review 3.6c list r17, R17-4): no allowance is wider than its case.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync, existsSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');
const GO = resolve(process.cwd(), '../backend/internal');
const GO_PACKAGES = ['api', 'store', 'configdoc', 'converters'];

function shipped(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...shipped(p));
    else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) out.push(p);
  }
  return out;
}

/** The server's Go message sources: the four packages' non-test files, and any .go file under src (where a canary
 *  plants one; none is shipped there). */
function goFiles(): string[] {
  const out: string[] = [];
  for (const pkg of GO_PACKAGES) {
    const dir = join(GO, pkg);
    if (!existsSync(dir)) continue;
    for (const name of readdirSync(dir)) if (name.endsWith('.go') && !name.endsWith('_test.go')) out.push(join(dir, name));
  }
  const planted = (dir: string) => {
    for (const name of readdirSync(dir)) {
      const p = join(dir, name);
      if (statSync(p).isDirectory()) planted(p);
      else if (name.endsWith('.go')) out.push(p);
    }
  };
  planted(SRC);
  return out;
}

// A number, or a placeholder for one: 4, ${w}, {w} (Svelte markup), %d or %v (Go).
const NUM = String.raw`(?:\d+|\$\{[^}]*\}|\{[^}]*\}|%[dv])`;
const SIZE = new RegExp(`(${NUM})\\s*[×x]\\s*(${NUM})`);
const PICTURE = /\b(width|height|pixels?|px|megapixels?|images?|pictures?|icons?)\b/i;
/** The four folder readouts, by file and expression: the only places a cols × rows is a folder's tiles across and down
 *  (resize.ts's drawn size and its toast, Folder.svelte's max readout, ResizeHandles.svelte's handle label). */
const FOLDER_READOUTS: ReadonlyArray<readonly [string, string]> = [
  ['lib/editor/resize.ts', 'drawn'],
  ['lib/editor/resize.ts', 'sh'],
  ['lib/components/layout/Folder.svelte', 'handleLimits.start'],
  ['lib/components/editor/ResizeHandles.svelte', 't.start']
];
const placeholder = (s: string) => s.replace(/^\$?\{\s*|\s*\}$/g, '');
const TILES_ACROSS_DOWN = (file: string, a: string, b: string) =>
  FOLDER_READOUTS.some(([f, e]) => file === f && placeholder(a) === `${e}.cols` && placeholder(b) === `${e}.rows`);
const CELLS = /(?<![-\w])(grid[- ])?cells?(?![-\w])/i;
const SPAN = /(?<![-\w])spans?(?![-\w])/i;
const HALF_STEP = /half[- ]?steps?/i;
const COLUMNS = new RegExp(`${NUM}[- ]columns?\\b`, 'i');
const ROWS = new RegExp(`${NUM}[- ]rows?\\b`, 'i');
const LAYOUT_WORD = /\b(tabs?|folders?|tiles?|grids?|pages?|across|down)\b/i;

/** Prose: at least two words of letters once placeholders are taken out (a tag name, a class or a format is not). */
const prose = (s: string) => (s.replace(/\$?\{[^}]*\}|%[a-z]/g, ' ').match(/[A-Za-z]{2,}/g) ?? []).length >= 2;

/** A style written in a string ("grid-column: 1 / span 2; …") is CSS, not words. */
const CSS = /^\s*[a-z-]+\s*:[^;]*;/;

/** Why the text says a grid unit, or '' when it doesn't. `file` is the source's name, for the folder readouts; the
 *  picture allowance reads the text itself, its placeholders included, never the code beside it. */
function gridUnitIn(text: string, file: string): string {
  if (CSS.test(text)) return '';
  const s = SIZE.exec(text);
  if (s && !PICTURE.test(text) && !TILES_ACROSS_DOWN(file, s[1], s[2])) return `a grid size "${s[0]}"`;
  if (HALF_STEP.test(text)) return 'half-step';
  if (!prose(text)) return '';
  const words = text.replace(/\$?\{[^}]*\}/g, ' 0 ');
  if (CELLS.test(words)) return 'cell';
  if (SPAN.test(words)) return 'span';
  if (COLUMNS.test(text)) return 'a count of columns';
  if (ROWS.test(text) && LAYOUT_WORD.test(words)) return 'a count of rows';
  return '';
}

type Source = { name: string; text: string };
const read = (root: string, files: string[]): Source[] => files.map((f) => ({ name: f.slice(root.length + 1), text: readFileSync(f, 'utf8') }));

/** What a browser source line shows: what is in quotes, and (in a .svelte file's markup) the text between > and <. */
function browserLine(raw: string, markup: boolean, file: string): string {
  const t = raw.trim();
  if (t.startsWith('//') || t.startsWith('*') || t.startsWith('/*') || t.startsWith('<!--')) return '';
  const line = raw.replace(/\s\/\/\s.*$/, '').replace(/\/\*.*?\*\//g, '').replace(/<!--.*?-->/g, '');
  const texts = [...line.matchAll(/(['"`])((?:\\.|(?!\1)[^\\])*)\1/g)].map((m) => m[2]);
  if (markup) for (const m of line.matchAll(/(?:^|>)([^<>]+)(?=<|$)/g)) if (!/^\s*[\w:|-]+=/.test(m[1])) texts.push(m[1]);
  for (const text of texts) {
    const why = gridUnitIn(text, file);
    if (why) return why;
  }
  return '';
}

/** The generated icon-name list, as browserBreaches names its file. */
const ICON_NAME_LIST = 'lib/icons/icon-names.ts';

function browserBreaches(sources: Source[]): string[] {
  const bad: string[] = [];
  for (const { name, text } of sources) {
    // The generated list of the built-in sets' icon names (scripts/generate-icon-bundle.mjs): each is an icon's own
    // name in its set (Iconoir's "table-2-columns"), never HOPS's words about a grid (Task R3.6c-IC).
    if (name === ICON_NAME_LIST) continue;
    const svelte = name.endsWith('.svelte');
    let block = '';
    let comment = ''; // the end of a comment that runs over several lines: */ or -->
    for (const [i, raw] of text.split('\n').entries()) {
      const t = raw.trim();
      if (comment) {
        if (t.includes(comment)) comment = '';
        continue;
      }
      const opened = /(^|\s)\/\*(?!.*\*\/)/.test(raw) ? '*/' : /<!--(?!.*-->)/.test(raw) ? '-->' : '';
      if (opened && (t.startsWith('/*') || t.startsWith('<!--'))) {
        comment = opened;
        continue;
      }
      if (svelte && /^<(script|style)\b/.test(t)) block = t.startsWith('<script') ? 'script' : 'style';
      const inBlock = block;
      if (block && new RegExp(`</${block}>`).test(t)) block = '';
      if (inBlock === 'style') continue;
      const why = browserLine(raw, svelte && !inBlock, name);
      if (why) bad.push(`${name}:${i + 1}: ${why}: ${t.slice(0, 140)}`);
    }
  }
  return bad;
}

/** A Go call's arguments at its top level (strings and brackets kept whole); `closed` when its ) was reached. */
function goCall(call: string): { args: string[]; closed: boolean } {
  const args: string[] = [];
  let depth = 0, cur = '', q = '';
  for (let i = 0; i < call.length; i++) {
    const c = call[i];
    if (q) {
      cur += c;
      if (c === '\\' && q === '"') cur += call[++i] ?? '';
      else if (c === q) q = '';
      continue;
    }
    if (c === '"' || c === '`') { q = c; cur += c; continue; }
    if (c === '(' || c === '[' || c === '{') depth++;
    if (c === ')' || c === ']' || c === '}') {
      if (depth === 0) {
        args.push(cur);
        return { args, closed: true };
      }
      depth--;
    }
    if (c === ',' && depth === 0) { args.push(cur); cur = ''; continue; }
    cur += c;
  }
  args.push(cur);
  return { args, closed: false };
}
const goArgs = (call: string) => goCall(call).args;

const goLiterals = (code: string) => [...code.matchAll(/"((?:\\.|[^"\\])*)"|`([^`]*)`/g)].map((m) => m[1] ?? m[2]);

/** What a Go line (not a checker problem) says to a reader, or '' for none. */
function goLine(raw: string): string {
  const t = raw.trim();
  if (t.startsWith('//')) return '';
  let code = raw.replace(/\s\/\/\s.*$/, '');
  if (/\bslog\.\w+\(|\blog\.(Print|Fatal)/.test(code)) return ''; // log-only text
  // Details: a record's technical fields, a failure's step and cause, and a format read back (Sscanf).
  code = code.replace(/\b(Technical|Detail|Cause|Old|New):.*$/, '').replace(/fmt\.Sscanf\(.*$/, '');
  const fail = code.indexOf('failure(');
  if (fail >= 0) code = code.slice(0, fail) + (goArgs(code.slice(fail + 'failure('.length))[0] ?? '');
  for (const text of goLiterals(code)) {
    const why = gridUnitIn(text, '');
    if (why) return why;
  }
  return '';
}

function goBreaches(sources: Source[]): string[] {
  const bad: string[] = [];
  for (const { name, text } of sources) {
    const lines = text.split('\n');
    let stringer = false;
    for (let i = 0; i < lines.length; i++) {
      const raw = lines[i];
      const t = raw.trim();
      // A String() method is for the log (no reader sees it).
      if (/^func \([^)]*\) String\(\) string \{/.test(t)) stringer = true;
      if (stringer) {
        if (raw === '}') stringer = false;
        continue;
      }
      if (t.startsWith('//')) continue;
      // A store checker problem: where, the rule (what the reader reads), and its Details (the third part).
      const at = raw.indexOf('c.add(');
      if (at >= 0) {
        let call = raw.slice(at + 'c.add('.length);
        let j = i;
        while (!goCall(call).closed && j + 1 < lines.length && j - i < 6) call += ' ' + lines[++j].trim();
        const rule = goArgs(call)[1] ?? '';
        for (const text of goLiterals(rule)) {
          const why = gridUnitIn(text, '');
          if (why) bad.push(`${name}:${i + 1}: ${why}: ${t.slice(0, 140)}`);
        }
        i = j;
        continue;
      }
      const why = goLine(raw);
      if (why) bad.push(`${name}:${i + 1}: ${why}: ${t.slice(0, 140)}`);
    }
  }
  return bad;
}

describe('grid units stay out of visible text', () => {
  it('no "half-step" outside comments in shipped source', () => {
    const bad: string[] = [];
    for (const f of shipped(SRC)) {
      readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
        const t = line.trim();
        if (t.startsWith('//') || t.startsWith('*') || t.startsWith('/*') || t.startsWith('<!--')) return;
        const code = line.replace(/\s\/\/\s.*$/, '').replace(/\/\*.*?\*\//g, '');
        if (/half[- ]?steps?/i.test(code)) bad.push(`${f.slice(SRC.length + 1)}:${i + 1}`);
      });
    }
    expect(bad).toEqual([]);
  });

  it('no grid size, cell, span or count of columns or rows in what the browser shows', () => {
    expect(browserBreaches(read(SRC, shipped(SRC)))).toEqual([]);
  });

  it('no grid size, cell, span or count of columns or rows in the server\'s messages', () => {
    expect(goBreaches([...read(GO, goFiles().filter((f) => f.startsWith(GO))), ...read(SRC, goFiles().filter((f) => f.startsWith(SRC)))])).toEqual([]);
  });
});

// The patterns themselves, on every run (GUARDS G1): each planted breach must be caught, each clean sample let by.
describe('the patterns catch what they must and allow what they may', () => {
  const ts = (line: string) => browserBreaches([{ name: 'c.ts', text: line }]);
  const svelte = (line: string) => browserBreaches([{ name: 'C.svelte', text: line }]);
  const go = (text: string) => goBreaches([{ name: 'c.go', text }]);
  it.each([
    ['a size in a message', () => go('\treturn fmt.Sprintf("the folder is too small (%v×%v; it needs at least %d×%d)", w, h, a, b)')],
    ['a size with x', () => ts("export const m = 'it is 4 x 3 now';")],
    ['a size from placeholders', () => ts('export const m = (p: P) => `now ${p.w}×${p.h} on the tab`;')],
    ['a Go size', () => go('\tv.add("%s: span is %v×%v, want %d×%d", n, w, h, s, s)')],
    ['a Go size with x', () => go('\treturn fmt.Errorf("it was %dx%d", w, h)')],
    ['cells', () => go('\tv.add("%s: placement.%s is %v, want a whole number of grid cells", n, k, f)')],
    ['span', () => ts("export const m = 'its span is too big for this tab';")],
    ['half-step', () => ts("export const t = 'two half-steps down';")],
    ['columns with a count', () => go('\tv.add("%s: placement %s is outside the %d-column grid", n, p, c)')],
    ['columns with a placeholder', () => ts("export const m = (cols: number) => `Those tiles don't fit across ${cols} columns here.`;")],
    ['rows beside a layout word', () => ts("export const m = 'the folder is 3 rows tall';")],
    ['a size in markup', () => svelte('<p>It is now {w} × {h}</p>')],
    ['a checker rule', () => go('\tc.add(w, "it is 3×2; make it bigger", "")')],
    ['a grid size written as cols × rows', () => ts('export const m = (g: G) => `now ${g.cols}×${g.rows} on the tab`;')],
    ["a folder readout's expression in another file", () => svelte('<p>It is {handleLimits.start.cols} × {handleLimits.start.rows} on the tab</p>')],
    ['a size in a message on a line that names an icon', () => ts('notify(icon, `It is now ${p.w}×${p.h} on the tab.`);')],
    ['a Go size on a line whose code names an icon', () => go('\treturn withIcon(icon, fmt.Sprintf("it is now %d×%d on the tab", w, h))')]
  ])('catches %s', (_, found) => {
    expect(found()).toHaveLength(1);
  });
  it.each([
    ['a picture in pixels', () => ts('if (row.width && row.height) parts.push(`${row.width}×${row.height}`);')],
    ['an icon size', () => ts('description: "Icons are shrunk to 128×128, so a few MB is plenty.",')],
    ["a folder's tiles across and down", () => browserBreaches([{ name: 'lib/components/layout/Folder.svelte', text: '<span class="max-readout">max {handleLimits.start.cols} × {handleLimits.start.rows}</span>' }])],
    ["a folder's tiles across and down in its toast", () => browserBreaches([{ name: 'lib/editor/resize.ts', text: 'toast.info(`"${n}" now shows at most ${sh.cols} × ${sh.rows} tiles; it grows to that as you add tiles.`);' }])],
    ['an image size in words', () => go('\treturn fmt.Errorf("%d×%d is not a valid image size", w, h)')],
    ['pixels per side', () => ts("export const m = (n: number) => `Up to ${n}×${n} pixels per side.`;")],
    ["Homer's own setting", () => go('\tnotes = append(notes, "Homer\'s number of columns isn\'t brought in.")')],
    ["a database table's rows", () => go('\treturn fmt.Errorf("%d rows point at nothing (%s)", n, s)')],
    ['a tag name', () => ts("const g = document.createElement('span');")],
    ['a code line', () => ts('  const cols = own ? room : Math.max(1, Math.floor(room / span)) * span;')],
    ['a format read back', () => go('\t_, e1 := fmt.Sscanf(old, "%d×%d", &ow, &oh)')],
    ['the log', () => go('\tslog.Info("grew", "size", fmt.Sprintf("%d×%d cells", w, h))')],
    ["a String() for the log", () => go('func (g G) String() string {\n\treturn fmt.Sprintf("was %d×%d", g.W, g.H)\n}')],
    ["a checker problem's Details", () => go('\t\tc.add(w, "a tile is always its size\'s square; only a note can be made wider", fmt.Sprintf("%d×%d cells", p.W, p.H))')],
    ["a failure's cause", () => go('\treturn failure(scrubFailed, "checking "+what, fmt.Errorf("%d rows still there in the tab", n))')],
    ['a record\'s Details', () => go('\tch := Change{Kind: k, Old: fmt.Sprintf("%d×%d", w, h), New: fmt.Sprintf("%d×%d", a, b)}')],
    ['a comment', () => go('\t// a 4×3 folder spans 12 cells')],
    ['a comment over several lines', () => svelte('<!-- A folder of 4×3\n     cells at its size -->\n<p>x</p>')],
    ['a style in a string', () => ts('const area = `grid-column: ${s.x + 1} / span ${s.w}; grid-row: 1 / span 1;`;')],
    ["a checker problem's Details on its next line", () => go('\t\tc.add(w, "it sticks out past the edge of the tab; move it in",\n\t\t\tfmt.Sprintf("x %d, %d×%d cells, on a %d-column grid", x, w, h, c))')]
  ])('allows %s', (_, found) => {
    expect(found()).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('gridUnitsGuard', shipped(SRC), 300));
  it('reads the server\'s message sources too', () => {
    const go = goFiles();
    console.log(`[guard] gridUnitsGuardGo: ${go.length} files scanned`);
    expect(go.length).toBeGreaterThanOrEqual(150);
  });
});
