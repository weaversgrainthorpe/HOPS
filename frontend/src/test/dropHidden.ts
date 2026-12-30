// Twin of the server's store.DropHidden (backend/internal/store/drop_hidden.go), for tests only: the paths of every
// value a save would leave out because another choice hides it (decision 4). The editor's output is checked with
// it, so an editor action whose save the server would trim fails in a unit test, not only on screen (review 4
// follow-up, 2026-12-01). shared cases: backend/internal/store/testdata/drop_hidden_cases.json (read by
// dropHidden.test.ts here and TestDropHiddenCases there).
import { FOLDER_SHAPES_WITH_TAB } from '#lib/generated/lists.ts';

type Obj = Record<string, unknown>;
const isObj = (v: unknown): v is Obj => !!v && typeof v === 'object' && !Array.isArray(v);
const has = (v: unknown): boolean => v !== undefined && v !== null && v !== '' && v !== false && !(Array.isArray(v) && v.length === 0);
const BACKGROUND_KINDS = ['colour', 'picture', 'slideshow'];

function background(b: unknown, at: string, out: string[]) {
  if (!isObj(b) || !BACKGROUND_KINDS.includes(b.kind as string)) return;
  const gone = (k: string) => { if (has(b[k])) out.push(`${at}.${k}`); };
  if (b.kind !== 'colour') gone('color');
  if (b.kind !== 'picture') gone('picture');
  if (b.kind !== 'slideshow') ['images', 'interval', 'transition', 'transitionDuration'].forEach(gone);
  if (b.kind === 'colour') gone('fit');
}

function note(n: Obj, at: string, out: string[]) {
  const gone = (k: string) => { if (has(n[k])) out.push(`${at}.${k}`); };
  if (n.shape !== 'pinned') ['pin', 'pinColor', 'pinMetal', 'notePinAt', 'noteDroop'].forEach(gone);
  else if (n.noteDroop === true && n.notePinAt !== 'left' && n.notePinAt !== 'right') out.push(`${at}.noteDroop`);
  if (n.shape !== 'taped') gone('tape');
  if (n.shape !== 'speech' && n.shape !== 'thought') gone('noteTail');
  if (n.shape !== 'sticky') gone('noteFold');
}

/** With no icon drawn, no icon background or icon opacity (a tab's or an item's look; the server's dropIconLook, Task
 *  5.A3c): a link or remote script tile draws none only with No icon, a tab and a note only with an icon chosen, a
 *  folder is left to its own rules. `kind` is 'tab' or the item's kind. */
function iconLook(o: Obj, kind: unknown, at: string, out: string[]) {
  const icon = typeof o.icon === 'string' ? o.icon.trim() : '';
  if (kind === 'folder') return;
  if (kind === 'link' || kind === 'script' ? icon !== 'none' : icon !== '' && icon !== 'none') return;
  if (has(o.iconBgColor)) out.push(`${at}.iconBgColor`);
  if (o.iconOpacity !== undefined && o.iconOpacity !== null) out.push(`${at}.iconOpacity`);
}

function items(list: unknown, at: string, onTab: boolean, out: string[]) {
  if (!Array.isArray(list)) return;
  list.forEach((raw, i) => {
    if (!isObj(raw)) return;
    const w = `${at}[${i}]`;
    iconLook(raw, raw.kind, w, out);
    if (isObj(raw.folder)) {
      const f = raw.folder;
      if (has(f.tabPosition) && !(FOLDER_SHAPES_WITH_TAB as readonly unknown[]).includes(f.shape)) out.push(`${w}.folder.tabPosition`);
      const kids = Array.isArray(f.items) ? f.items : [];
      if (f.itemSizing === 'own' && has(f.contentSize) && kids.length > 0) out.push(`${w}.folder.contentSize`);
      if (has(raw.icon) && raw.icon !== 'none' && f.showTitle !== true && f.minimisedIcon !== 'own') out.push(`${w}.icon`);
      if (f.maxTiles !== undefined && f.maxTiles !== null && onTab) out.push(`${w}.folder.maxTiles`);
      background(f.background, `${w}.folder.background`, out);
      items(f.items, `${w}.folder.items`, false, out);
    } else if (isObj(raw.link)) {
      const l = raw.link;
      if (l.statusCheck !== true) for (const k of ['timeoutSeconds', 'mustContain', 'upCodes']) if (has(l[k])) out.push(`${w}.link.${k}`);
    } else if (isObj(raw.note)) {
      note(raw.note, `${w}.note`, out);
    }
  });
}

/** The paths of the values a save of `d` (the wire form) would leave out, as the server's DropHidden does. */
export function droppedPaths(d: unknown): string[] {
  const out: string[] = [];
  if (!isObj(d)) return out;
  const h = isObj(d.header) ? d.header : {};
  if (h.left !== 'own' && has(h.leftText)) out.push('header.leftText');
  if (h.title !== 'own' && has(h.titleText)) out.push('header.titleText');
  background(d.background, 'background', out);
  (Array.isArray(d.tabs) ? d.tabs : []).forEach((t, i) => {
    if (!isObj(t)) return;
    iconLook(t, 'tab', `tabs[${i}]`, out);
    background(t.background, `tabs[${i}].background`, out);
    items(t.items, `tabs[${i}].items`, true, out);
  });
  return out;
}
