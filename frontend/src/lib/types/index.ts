import type { ItemSize, TreeConfig, TileKind, NoteFold, NotePin, NotePinAt, NoteShape, NoteTail, NoteTape, PinMetal } from './layout';
import type { BackgroundFit, TextColorMode, TransitionName } from '$lib/generated/lists';
import type { Link, Note, Script } from '$lib/generated/wire';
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

export interface ServerNotice {
  id: string;
  text: string;
  /** 'warning' for a problem (e.g. a failed backup), 'error' for a failure (a damaged database: red); absent = information. */
  level?: 'warning' | 'error';
  /** Cannot be dismissed: it goes when its cause is fixed (e.g. the next backup that works). */
  sticky?: boolean;
  /** An in-app page the notice can be acted on from; the banner only renders hrefs under /settings/. */
  link?: { href: string; label: string };
  /** Several pages (Task 156: the one notice about pictures copied in links Settings › Backgrounds and › Icons); `link` is the first. */
  links?: { href: string; label: string }[];
  /**
   * The moment the text names (RFC 3339, UTC) and how the text says it in the HOPS time zone (`atText`):
   * the banner shows that moment in the Date and time style instead (still in the HOPS time zone).
   */
  at?: string;
  atText?: string;
  /** The technical words, shown behind Details. */
  detail?: string;
  /** The notice's list (the upgrade's, phase 3.6c), shown behind "Show the list": each line's own Details. */
  lines?: ServerNoticeLine[];
  /** How many lines of its list this page couldn't read (said, never dropped silently). */
  linesUnreadable?: number;
}
/** One line of a notice's list: its words, its technical words, and a moment it names (as a notice's). */
export interface ServerNoticeLine {
  text: string;
  detail?: string;
  at?: string;
  atText?: string;
}
export type { TileItem, TileKind } from './views';
