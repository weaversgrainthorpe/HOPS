import { MAX_DASHBOARD_NAME } from '#lib/generated/limits.ts';

/**
 * The one naming rule for copies (Task 31), for tiles, folders and tabs alike. The server's
 * transfer follows the same rule for copies to another dashboard. Twin of the server's copyName
 * (backend/internal/api/copyname.go); shared cases: backend/internal/api/testdata/copy_name_cases.json.
 *
 * - Duplicate (`always`): the copy is "<name> (Copy)"; when that is taken in the same place
 *   (`taken`: the names of the same kind there), "<name> (Copy 2)", then 3, and so on.
 * - Paste after Copy, Copy in Move or copy to…, and a copying drag (`always` false): the name is
 *   kept unless the place already holds one of the same kind with that name; then as above.
 * - Cut + Paste and Move never rename (they never call this).
 *
 * A copy of a copy gives "X (Copy 2)", never "X (Copy) (Copy)": an existing "(Copy)" or
 * "(Copy N)" ending is taken off first. A blank name stays blank (a tile may show only its icon).
 */
const COPY_ENDING = /\s*\(Copy(?: \d+)?\)$/i;

/** The name without a "(Copy)" / "(Copy N)" ending. */
export function copyBase(name: string): string {
  return name.replace(COPY_ENDING, '').trimEnd();
}

/** The name a copy gets in a place holding `taken` (names of the same kind there). */
export function copyName(name: string, taken: Iterable<string>, always: boolean): string {
  const trimmed = (name ?? '').trim();
  if (trimmed === '') return name ?? '';
  const used = new Set<string>();
  for (const t of taken) used.add((t ?? '').trim());
  if (!always && !used.has(trimmed)) return name;
  const base = copyBase(trimmed) || trimmed;
  for (let n = 1; ; n++) {
    const candidate = n === 1 ? `${base} (Copy)` : `${base} (Copy ${n})`;
    if (!used.has(candidate)) return candidate;
  }
}

/**
 * copyName for a copied tab, kept within the longest name a save takes (MAX_DASHBOARD_NAME, a tab's limit too): a long
 * original loses letters from the end of its own part, never the "(Copy N)" ending, and the result is still a name not
 * in `taken`. A name the rule doesn't change stays as it is. Tiles and folders have no such limit. Twin of the server's
 * copyNameFitting (backend/internal/api/dashboard_duplicate.go); shared cases:
 * backend/internal/api/testdata/copy_name_cases.json.
 */
export function copyNameFitting(name: string, taken: Iterable<string>, always: boolean): string {
  const used = [...taken];
  let out = copyName(name, used, always);
  if (out === name) return out;
  let own = [...copyBase(name.trim())];
  for (let over = [...out].length - MAX_DASHBOARD_NAME; over > 0; over = [...out].length - MAX_DASHBOARD_NAME) {
    const keep = Math.max(own.length - over, 1);
    if (keep >= own.length) break; // nothing of the original's part left to take
    own = [...own.slice(0, keep).join('').trimEnd()];
    out = copyName(own.join(''), used, true);
  }
  return out;
}

/**
 * Names for several copies going into one place, in order: each takes the rule above against what
 * is there AND the copies named before it (two pasted "Router"s never both stay "Router").
 */
export function copyNames(names: string[], taken: Iterable<string>, always: boolean): string[] {
  const used = [...taken];
  return names.map((n) => {
    const out = copyName(n, used, always);
    used.push(out);
    return out;
  });
}
