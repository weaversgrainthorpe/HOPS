import type { ItemSize, LayoutDoc, NoteFold, NotePin, NotePinAt, NoteShape, NoteTail, NoteTape, PinMetal } from './layout';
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

export interface HeaderConfig {
  leftText?: string;
  centerTitle?: string;
  showLeft?: boolean;
  showCenter?: boolean;
}

export interface Entry {
  id: string;
  // "link" (default; URL-opening tile), "note" (text-only — name +
  // description, no URL, no status check, no click action) or "sshScript"
  // (runs a script on a computer through the HOPS helper there; never status-checked). Treated as
  // "link" when undefined, so configs from older HOPS releases continue
  // to load unchanged.
  type?: 'link' | 'note' | 'sshScript';
  /** SSH script tile: the computer it runs on (the HOPS helper's id, 1–64 characters; Settings › HOPS helpers). */
  computer?: string;
  /** SSH script tile: the name of the script in the HOPS actions folder (1–200 characters, no / or \). */
  action?: string;
  /** SSH script tile: show the run's output pop-up. Missing = true. */
  showOutput?: boolean;
  /** SSH script tile: "run" at once or "confirm" first. Missing = run. */
  whenClicked?: 'run' | 'confirm';
  /** SSH script tile: stop the run after this many minutes (1–10080). Missing = never. */
  stopAfterMinutes?: number;
  /** SSH script tile: only signed-in people may run it (signed-out viewers see nothing of its runs, nor its computer, action or time limit: the server leaves those out of their config). Missing = true (safe by default): only an explicit false lets visitors run it. */
  signedInOnly?: boolean;
  name: string;
  url: string;
  /** Optional away address (Tailscale/VPN/public): opened instead of url when this browser is set to Away. Absent = none. Status checks always use url. */
  awayUrl?: string;
  icon: string;
  iconUrl?: string;
  description?: string;
  openMode: 'iframe' | 'newtab' | 'sametab' | 'popup';
  statusCheck?: StatusCheck;
  /** Its square size (geometry.ITEM_SIZES). */
  size: ItemSize;
  color?: string;
  /** 0–1 opacity of the tile's background only (default 0.95); clamped when rendered. */
  opacity?: number;
  /** 0–1 opacity of the name, description and note text (default 1); clamped when rendered. */
  textOpacity?: number;
  /** 0–1 opacity of the icon and its backing (default 1); clamped when rendered. */
  iconOpacity?: number;
  // Optional coloured backing behind the icon graphic — useful for dark
  // logos (e.g. GitHub's octocat) on dark tiles where they'd otherwise
  // vanish. Undefined means "no backing, icon sits directly on the tile".
  iconBgColor?: string;
  /**
   * No icon, chosen in the tile dialog: a link tile is drawn as text only (name and description). Missing
   * or false: the chosen icon, or the generic one when none is chosen (as in 3.1). A note ignores it (a
   * note without an icon is already text only).
   */
  noIcon?: boolean;
  /**
   * The colour of the name and description on a coloured tile: Auto (the more readable of white and
   * black on its colour, the one rule folders use too), Light or Dark. Missing = Auto. A tile with no
   * colour of its own shows the theme's text.
   */
  textColor?: 'auto' | 'light' | 'dark';
  /** A note's shape (Task 108; notes only, the server refuses it on any other tile). Missing = Rounded (`plain`). */
  shape?: NoteShape;
  /**
   * A Pinned note's pin, its colour (push, round and flat pins; a colour as `color` has it) and a Thumbtack's
   * metal (Task 111; notes only, the server refuses them on any other tile). Missing = a red Push pin, a
   * Brass thumbtack. Kept when the note is given another shape, so switching back keeps the choice.
   */
  pin?: NotePin;
  pinColor?: string;
  pinMetal?: PinMetal;
  /** Where a Taped note's tape goes (Task 111; notes only). Missing = Top. Kept as `pin` is. */
  tape?: NoteTape;
  /**
   * Task 139 (notes only; each kept whatever the shape, as `pin` is; missing = the default, today's look): where a
   * Speech bubble's tail or a Thought bubble's bubbles sit (missing = left), where a Pinned note's pin goes (missing =
   * centre), whether a Pinned note with its pin at the left or right droops in view mode (missing = no), and which
   * bottom corner of a Sticky note is folded (missing = right).
   */
  noteTail?: NoteTail;
  notePinAt?: NotePinAt;
  noteDroop?: boolean;
  noteFold?: NoteFold;
  order: number;
  showStatus?: boolean;
}

/**
 * A dashboard, tab or folder background. Missing, or `inherit: true`,
 * means the level inherits its parent's background; the inherit form keeps
 * any stored picture fields (an "off but kept" picture). Otherwise `type`
 * names the picture kind. The backend verifies this shape on every save.
 */
export interface Background {
  /** Present on a picture; optional only in the inherit form. */
  type?: 'image' | 'slideshow' | 'color';
  /** true: inherit the parent's background, keeping these picture fields stored. */
  inherit?: boolean;
  /** 0–1 show-through opacity of this level's surface (default 1); distinct from overlayOpacity. */
  opacity?: number;
  value?: string;
  images?: string[]; // at most 200
  interval?: number; // Duration in seconds between slides
  fit?: 'cover' | 'contain' | 'fill'; // How to fit the image
  transition?: 'crossfade' | 'slide' | 'slide-up' | 'slide-down' | 'zoom' | 'zoom-out' | 'fade-black' | 'blur' | 'flip' | 'swirl' | 'wipe' | 'curtain' | 'circle' | 'diamond' | 'dissolve' | 'flash' | 'glitch' | 'kenburns' | 'none' | 'random'; // Transition effect
  transitionDuration?: number; // Duration in seconds (0.5 to 5)
  overlayOpacity?: number; // 0-1, darkness of overlay on content area (default 0.7)
  overlayBlur?: number; // 0-20, blur in px on content area (default 10)
}

export interface StatusCheck {
  type: 'http';
  /**
   * The tile's own switch: true = On, anything else (false, null or missing) = Off. It is
   * checked only when On and every gate above it (global, dashboard, tab, folders) is Enabled.
   */
  enabled?: boolean | null;
  interval: number;
  /** Optional: seconds to wait for this tile's answer (1 to 60); absent = the global timeout. */
  timeoutSeconds?: number;
  /** Optional: codes or ranges that count as up, as typed (e.g. "200-299, 404"); absent = Normal. */
  upCodes?: string;
  /** Optional: text the page must contain (exact, case-insensitive); absent = not checked. */
  mustContain?: string;
}

/** GET /api/config: the stored v3 document, plus this start's migration notices. */
export interface Config extends LayoutDoc {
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
}
