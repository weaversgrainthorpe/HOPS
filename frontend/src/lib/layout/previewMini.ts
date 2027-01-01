/**
 * What a closed folder's preview draws for each item it shows (Task 34): a miniature of the item as it
 * looks open in the folder, never a bare icon.
 *  - A tile is a mini tile: its own background colour and opacity, the tile shape, its icon at its icon
 *    opacity, and its status dot (scaled; PreviewMini drops it below MINI_DOT_MIN_PX). No name: too small
 *    to read; the name is the miniature's accessible label and title.
 *  - A folder is a mini folder: its colour, shape and tab outline (FolderShape, still), and inside it its
 *    own icon when it shows one closed (minimisedIcon 'own'), else up to MINI_FOLDER_ITEMS of its items'
 *    icons. Only an empty folder (or one whose items can't be drawn) is a plain folder glyph, drawn in the
 *    folder's own colour; PreviewMini draws that glyph too when the cell is too small for the rest.
 * Pure: the component (PreviewMini.svelte) draws exactly this.
 */
import { drawnIcon, hasIcon, type DrawnIcon, type IconEntryLists } from '#lib/icons/iconPointer.ts';
import type { FolderItem, FolderShape, TreeItem, TabPosition, TileItem } from '#lib/types/layout.ts';
import { clamp01 } from '#lib/utils/opacity.ts';
import { textColourOn } from '#lib/utils/colorContrast.ts';
import { dashboardGround, deriveFolderColours, outlineLook, type FolderGround } from './folderColours';
import { FOLDER_ICON, minimisedShowsOwnIcon } from './folderIcon';
import { previewChildren } from './geometry';
import { tileMayBeChecked } from '#lib/editor/statusChecks.ts';
import { named } from '#lib/utils/untitled.ts';

/** The most items' icons a mini folder shows inside it (2 × 2), so they stay legible at any size. */
export const MINI_FOLDER_ITEMS = 4;
/** A mini tile narrower than this drops its status dot (it would cover the icon). */
export const MINI_DOT_MIN_PX = 16;

/** One icon as drawn (iconPointer.drawnIcon): a picture by its address, or a set icon by its name. */
export interface MiniIcon {
  name?: string;
  address?: string;
}

export interface MiniTile {
  kind: 'tile';
  id: string;
  /** Its name: the miniature's accessible label and title (never drawn: too small). */
  label: string;
  /** Its own colour as the tile draws it (textColourOn's fill), or null: the theme's tile surface. */
  fill: string | null;
  /** Its background opacity, as the full tile's (default 0.95). */
  bgOpacity: string;
  /** The colour its icon is drawn in on its own colour (the tile's text), or null: the theme's. */
  text: string | null;
  iconOpacity: string;
  /** Its icon, or null: no icon (a note, or No icon). */
  glyph: MiniIcon | null;
  iconBgColor?: string;
  /** The dot the full tile shows: a status check, a remote script tile's computer, or none. */
  dot: 'status' | 'script' | null;
}

export interface MiniFolder {
  kind: 'folder';
  id: string;
  label: string;
  /** Its look, as FolderShape draws it (no background picture: a miniature is colour only). */
  look: { shape?: FolderShape; tabPosition?: TabPosition; color?: string; textColor?: FolderItem['textColor']; opacity?: number };
  /** The colour its contents (and an outlined one's line) are drawn in on its own colour (its text colour). */
  text: string;
  /** The colour behind its icons; null: the theme's surface. */
  behind: string | null;
  /** An outlined one on Auto, on a picture: its line needs two tones, its icons the theme's panel. */
  onPicture: boolean;
  /** Its own colour, for the plain glyph; null (no colour of its own): the colour around it (currentColor). */
  glyphColour: string | null;
  iconOpacity: string;
  /** Inside it: its own icon, its first items' icons, or (empty) a plain folder glyph. */
  inside: { kind: 'own'; icon: MiniIcon; iconBgColor?: string } | { kind: 'items'; items: (MiniIcon & { id: string })[] } | { kind: 'glyph' };
}

export type MiniItem = MiniTile | MiniFolder;

const str = (v: unknown): string | undefined => (typeof v === 'string' && v.trim() !== '' ? v : undefined);

/** A drawn pointer as a miniature's icon. */
function miniIcon(d: DrawnIcon): MiniIcon {
  return d.address ? { address: d.address } : { name: d.name };
}

/** An item's icon as the folder preview has always drawn it: its icon, else a stand-in (No icon too). */
function iconOf(n: TreeItem, lists: IconEntryLists): MiniIcon {
  const d = drawnIcon(n.icon, lists);
  if (d.address || d.name) return miniIcon(d);
  return { name: n.kind === 'folder' ? FOLDER_ICON : 'mdi:application' };
}

/** A tile's miniature (pure). */
export function miniTile(t: TileItem, lists: IconEntryLists = []): MiniTile {
  const text = textColourOn(t.color, t.textColor);
  const note = t.kind === 'note';
  const script = t.kind === 'script';
  const d = drawnIcon(t.icon, lists);
  // A note with no icon of its own and a No icon tile show no icon in full, so none in miniature.
  const glyph = (!note && d.none) || (note && !hasIcon(t.icon)) ? null : d.address || d.name ? miniIcon(d) : { name: 'mdi:application' };
  const out: MiniTile = {
    kind: 'tile',
    id: t.id,
    label: named(str(t.name)),
    fill: text.themed ? null : text.fill,
    bgOpacity: String(clamp01(t.opacity, 0.95)),
    text: text.themed ? null : text.text,
    iconOpacity: String(clamp01(t.iconOpacity, 1)),
    glyph,
    dot: note ? null : script ? 'script' : tileMayBeChecked(t) ? 'status' : null
  };
  const bg = str(t.iconBgColor);
  if (bg) out.iconBgColor = bg;
  return out;
}

/** A folder's miniature (pure): its look, and what it shows inside. `ground`: what it lies on, for an outlined one. */
export function miniFolder(f: FolderItem, lists: IconEntryLists = [], ground: FolderGround = dashboardGround('dark')): MiniFolder {
  const outlined = f.folder.shape === 'folder-outline';
  const c = deriveFolderColours(f.color, f.textColor, null, outlined);
  const outline = outlined ? outlineLook(f.textColor, ground) : null;
  const look: MiniFolder['look'] = {};
  if (f.folder.shape !== undefined) look.shape = f.folder.shape;
  if (f.folder.tabPosition !== undefined) look.tabPosition = f.folder.tabPosition;
  if (f.color !== undefined) look.color = f.color;
  if (f.textColor !== undefined) look.textColor = f.textColor;
  if (f.opacity !== undefined) look.opacity = f.opacity;
  let inside: MiniFolder['inside'];
  const items = previewChildren(f).slice(0, MINI_FOLDER_ITEMS);
  if (minimisedShowsOwnIcon(f) && hasIcon(f.icon)) {
    inside = { kind: 'own', icon: miniIcon(drawnIcon(f.icon, lists)), ...(str(f.iconBgColor) ? { iconBgColor: f.iconBgColor } : {}) };
  } else if (!minimisedShowsOwnIcon(f) && items.length > 0) {
    inside = { kind: 'items', items: items.map((n) => ({ id: n.id, ...iconOf(n, lists) })) };
  } else {
    // Empty, its items unreadable, or set to a folder icon with none of its own: the plain glyph.
    inside = { kind: 'glyph' };
  }
  return {
    kind: 'folder',
    id: f.id,
    label: named(str(f.name)),
    look,
    text: outline?.text ?? c.text,
    behind: outline ? outline.behind : (f.color ?? null),
    onPicture: outlined && !!ground.picture && f.textColor !== 'light' && f.textColor !== 'dark',
    glyphColour: c.themed ? null : c.base,
    iconOpacity: String(clamp01(f.iconOpacity, 1)),
    inside
  };
}

/** The miniature of one previewed item. */
export function miniItem(n: TreeItem, lists: IconEntryLists = [], ground?: FolderGround): MiniItem {
  return n.kind === 'folder' ? miniFolder(n, lists, ground) : miniTile(n, lists);
}

/**
 * A status dot's state in words, for a mini tile's label (fix round 1, M-2): the dot drawn is said too,
 * never shown only to the eye. Empty when there is nothing to say (no check, checks off).
 */
export function statusWords(info: { status?: string; fetchError?: string } | undefined, stale = false): string {
  if (!info) return '';
  if (stale || info.fetchError) return 'status out of date';
  switch (info.status) {
    case 'up': return 'up';
    case 'down': return 'down';
    case 'error': return "couldn't be checked";
    case 'loading': return 'checking';
    default: return '';
  }
}
