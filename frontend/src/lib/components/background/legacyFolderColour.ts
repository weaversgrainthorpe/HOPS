import type { Background } from '$lib/types';

/**
 * A folder background of type `color`. Folders take their colour from the Edit folder
 * dialog now, so the folder background picker offers pictures only — but a stored colour background
 * still renders and is never dropped silently: the dialogs show it and offer "Use as folder colour".
 */
export function isLegacyFolderColour(bg: Background | undefined | null): boolean {
  return !!bg && bg.type === 'color';
}

/**
 * What "Use as folder colour" sets: the colour (a #rgb / #rrggbb value, the only kind a folder colour
 * can be) and, when the colour background was showing at a reduced opacity, that opacity — or the
 * reason it can't be used. `where` says where the folder colour is picked: 'other' (default) from the
 * Background dialog, 'here' inside Edit folder itself.
 */
export function folderColourFromBackground(
  bg: Background | undefined | null,
  where: 'here' | 'other' = 'other'
): { ok: true; color: string; opacity?: number } | { ok: false; problem: string } {
  if (!bg || bg.type !== 'color') return { ok: false, problem: 'This folder has no colour background.' };
  const v = typeof bg.value === 'string' ? bg.value.trim() : '';
  if (!/^#([0-9a-f]{3}|[0-9a-f]{6})$/i.test(v)) {
    const pick = where === 'here' ? 'under Colour above' : 'under Colour in Edit folder';
    return { ok: false, problem: `Its colour can't be read, so it can't become the folder colour. Pick a colour ${pick} instead.` };
  }
  const op = bg.opacity;
  const opacity = !bg.inherit && typeof op === 'number' && Number.isFinite(op) && op < 1 ? Math.max(0, op) : undefined;
  return { ok: true, color: v.toLowerCase(), ...(opacity !== undefined ? { opacity } : {}) };
}
