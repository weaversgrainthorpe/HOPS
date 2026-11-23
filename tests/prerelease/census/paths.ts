// Shared names for the census: where its output goes, the sizes and themes, and the record types.
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import type { CollectResult } from './collect';

const HERE = path.dirname(fileURLToPath(import.meta.url));

/** tests/prerelease/census-out (gitignored). Deleted before every run, so a failed run leaves no
 *  older results looking new. */
export const OUT_DIR = path.resolve(HERE, '../census-out');
export const DATA_DIR = path.join(OUT_DIR, 'data');
export const SHOTS_DIR = path.join(OUT_DIR, 'shots');
export const RUN_FILE = path.join(OUT_DIR, 'run.json');
/** The census's own signed-in session (never tests/prerelease/auth.json, the main suite's). */
export const AUTH_FILE = path.join(OUT_DIR, 'auth.json');
/** What census-setup.ts seeded, item by item. */
export const SEED_FILE = path.join(OUT_DIR, 'seed.json');

export interface Seed {
  items: Record<string, { ok: boolean; error?: string; [k: string]: unknown }>;
}

export interface Size {
  id: string;
  width: number;
  height: number;
}

export const DESKTOP: Size = { id: 'desktop', width: 1280, height: 800 };
export const PHONE: Size = { id: 'phone', width: 375, height: 740 };
/** The narrowest window that edits and opens Settings (Task 109: at least 720 px wide). A state that
 *  needs editing or Settings is shown here instead of at phone width, where it can't exist by design. */
export const EDIT_NARROWEST: Size = { id: 'edit-720', width: 720, height: 740 };
/** A small laptop, or a tablet held sideways: wide enough that a tab is laid out on its grid in edit mode
 *  (a narrower canvas, under frontend geometry.ts PHONE_BREAKPOINT_PX = 768 px, stacks its items and draws
 *  a folder full width, its notes in a strip). A state that exists only on the grid, such as a small
 *  folder's warning mark and its pop-up, is shown here. */
export const GRID_SMALL: Size = { id: 'edit-1024', width: 1024, height: 740 };
/** An iPad mini held upright (744 px, the reason the editing width is 720 rather than 768: frontend
 *  stores/phoneScreen.ts EDIT_QUERY): it edits, and its canvas is under 768 px, so a tab stacks. */
export const IPAD_MINI_UPRIGHT: Size = { id: 'edit-744', width: 744, height: 1133 };
/** Too narrow to edit but wider than a phone (481–719 px, Task 109): the "make this window at least
 *  720 px wide" messages. */
export const TOO_NARROW: Size = { id: 'narrow-600', width: 600, height: 740 };

/** Every state is captured at two sizes: these by default. */
export const SIZES: readonly [Size, Size] = [DESKTOP, PHONE];
/** The two sizes of a state that needs editing or Settings. */
export const EDIT_SIZES: readonly [Size, Size] = [DESKTOP, EDIT_NARROWEST];
/** The two sizes of a state that exists only in a stacked tab in edit mode (a canvas under 768 px). */
export const STACKED_EDIT_SIZES: readonly [Size, Size] = [EDIT_NARROWEST, IPAD_MINI_UPRIGHT];
/** The two sizes of a state that shows why a window is too narrow to edit (it exists only there). */
export const NARROW_SIZES: readonly [Size, Size] = [TOO_NARROW, PHONE];
/** Every size any state uses, widest first (the report's columns). */
export const ALL_SIZES: readonly Size[] = [DESKTOP, GRID_SMALL, IPAD_MINI_UPRIGHT, EDIT_NARROWEST, TOO_NARROW, PHONE];
/** Captures per state and theme. */
export const SIZES_PER_STATE = 2;

/** A dark and a light preset: the Default preset in each brightness mode. */
export const THEMES = [
  { id: 'dark', mode: 'dark', preset: 'default' },
  { id: 'light', mode: 'light', preset: 'default' }
] as const;

export interface Capture {
  size: string;
  ok: boolean;
  shot: string;
  error?: string;
  shotError?: string;
  note?: string;
  result?: CollectResult;
}

export interface StateRecord {
  state: { id: string; kind: string; title: string; path: string };
  theme: string;
  captures: Capture[];
  blocked: string[];
  /** Outside addresses answered by the census in the browser (never contacted). */
  stubbed?: string[];
  pageErrors: string[];
  ms?: number;
}

export const shotName = (state: string, theme: string, size: string) => `${state}__${theme}__${size}.png`;
