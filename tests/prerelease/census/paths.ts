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

export const SIZES = [
  { id: 'desktop', width: 1280, height: 800 },
  { id: 'phone', width: 375, height: 740 }
] as const;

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
