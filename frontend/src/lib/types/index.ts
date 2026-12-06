import type { ItemSize, TreeConfig, TileKind, NoteFold, NotePin, NotePinAt, NoteShape, NoteTail, NoteTape, PinMetal } from './layout';
import type { BackgroundFit, TextColorMode, TransitionName } from '$lib/generated/lists';
import type { Link, Note, Script, Notice, NoticeLine } from '$lib/generated/wire';
// Type definitions matching the backend models. Dashboards themselves are the
// v3 tree (types/layout.ts); the types here are the shared leaf shapes.

/**
 * Per-dashboard overrides; null = follows the global setting. statusChecksEnabled is a gate instead:
 * false stops checks on the dashboard, true or null leaves the global setting to decide.
 */
export interface DashboardSettings {
  statusChecksEnabled: string | boolean | null;
  statusCheckIntervalMinutes: string | number | null;
  statusCheckTimeoutSeconds: string | number | null;
  editIdleTimeoutMinutes: string | number | null;
  animatedFolderBackgrounds: string | boolean | null;
}

/**
 * A dashboard's, tab's or folder's own background, as the server sends it (phase 3.2b step 13): absent = use what's
 * behind (no inherit form). `kind` is 'colour', 'picture' or 'slideshow'; a picture is a pointer (a built-in's key,
 * "preset:<file>", or "yours:<id>"), drawn by backgroundPointer.ts.
 */
export type { Background } from '$lib/generated/wire';

/** GET /api/config: the stored v3 document, plus this start's migration notices. */
export interface Config extends TreeConfig {
  /** Ids the startup v2→v3 migration renamed (from GET only; never stored). */
  migrationNotices?: string[];
  /** Signed-in admin only: the port a saved change waits to move to (0: none), as of this read. */
  restartPortWaiting?: number;
  /** One-time notices the server computes per GET; dismissed via POST. Never stored. */
  notices?: ServerNotice[];
  /** How many notices the server sent that this build could not read (shown, never dropped silently). */
  noticesUnreadable?: number;
}

/**
 * A notice from HOPS as the page holds it: the server's wire form (Go: store.Notice, generated: review B13), with
 * `level` narrowed to the two the page draws ('warning' for a problem, 'error' for a failure shown red; absent:
 * information; api.ts drops any other), how many lines of its list this page couldn't read (said, never dropped
 * silently), and how many it couldn't tell the group of.
 */
export type ServerNotice = Omit<Notice, 'level'> & {
  level?: 'warning' | 'error';
  linesUnreadable?: number;
  /** How many lines of its list came with a group this page doesn't know: shown under "You may want to look at", and
   *  said (review 3.6c list fixes, M8). */
  linesGroupUnknown?: number;
};
/** One line of a notice's list (Go: store.NoticeLine, generated). */
export type ServerNoticeLine = NoticeLine;
export type { TileItem, TileKind } from './views';
