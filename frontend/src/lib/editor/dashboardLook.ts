// The Edit dashboard dialog's fields (name, address, header, background, New item size, Admin only and,
// in edit mode, the dashboard's own settings) applied to
// a dashboard. Pure: the edit session (draft, one undo step) and the direct save from Settings ›
// Dashboards (one revision-checked PUT) both build the dashboard to keep with this, so the two
// places can never apply the dialog differently.
import type { Background, HeaderConfig } from '$lib/types';
import type { ItemSize, LayoutDashboard } from '$lib/types/layout';
import { sizeOf } from '$lib/layout/geometry';
import type { SettingsChanges } from '$lib/utils/api';

/** The dashboard's own settings (overrides of the global ones), as stored in `settings`. */
export const DASHBOARD_SETTING_KEYS = [
  'statusChecksEnabled', 'statusCheckIntervalMinutes', 'statusCheckTimeoutSeconds', 'editIdleTimeoutMinutes', 'animatedFolderBackgrounds'
] as const;

export interface DashboardLook {
  /** A key left out leaves it as it is; present but undefined removes it (no header of its own). */
  header?: HeaderConfig | undefined;
  /** A key left out leaves it as it is; present but undefined removes it (no background of its own). */
  background?: Background | undefined;
  /** undefined leaves it as it is. */
  newItemSize?: ItemSize;
  /** undefined leaves it as it is. */
  name?: string;
  /** undefined leaves it as it is. */
  path?: string;
  /** Changes to the dashboard's own settings (absent key = unchanged, null = inherit); undefined = none. */
  settings?: SettingsChanges;
  /** Admin only: for a signed-in admin only. undefined leaves it as it is; off is stored as no key. */
  adminOnly?: boolean;
}

function settingsOf(d: LayoutDashboard): Record<string, unknown> {
  const s = d.settings;
  return s && typeof s === 'object' && !Array.isArray(s) ? (s as Record<string, unknown>) : {};
}

/**
 * What changed in the dashboard's own settings from `from` to `to` (the edit session's saved
 * dashboard and its draft): each changed key with its new value (null = inherit). Empty: none.
 */
export function settingsChanges(from: LayoutDashboard, to: LayoutDashboard): SettingsChanges {
  const a = settingsOf(from);
  const b = settingsOf(to);
  const out: SettingsChanges = {};
  for (const k of DASHBOARD_SETTING_KEYS) {
    if (canonical(a[k] ?? null) !== canonical(b[k] ?? null)) out[k] = (b[k] ?? null) as string | number | boolean | null;
  }
  return out;
}

/** A JSON copy: no shared references with the dialog's own state. */
function plain<T>(v: T): T {
  return v === undefined ? v : (JSON.parse(JSON.stringify(v)) as T);
}

/** Key-order independent JSON, for "did it change". */
function canonical(v: unknown): string {
  return JSON.stringify(v, (_k, x) =>
    x && typeof x === 'object' && !Array.isArray(x)
      ? Object.fromEntries(Object.keys(x).sort().map((k) => [k, (x as Record<string, unknown>)[k]]))
      : x
  );
}

/**
 * `dd` with the dialog's fields applied. Nothing changed (whatever the key order): `dd` itself, the
 * same object, so callers can tell "no change" by reference.
 */
export function withLook(dd: LayoutDashboard, look: DashboardLook): LayoutDashboard {
  const h = 'header' in look ? plain(look.header) : dd.header;
  const b = 'background' in look ? plain(look.background) : dd.background;
  const name = look.name ?? dd.name;
  const path = look.path ?? dd.path;
  // New item size: Medium is the default, stored as no key (undefined leaves it as it is).
  const keepSize = look.newItemSize === undefined;
  const size = keepSize ? sizeOf(dd.newItemSize) : look.newItemSize!;
  const sizeSame = sizeOf(dd.newItemSize) === size && (keepSize || size !== 'medium' || dd.newItemSize === undefined);
  const settings = look.settings && Object.keys(look.settings).length > 0
    ? { ...Object.fromEntries(DASHBOARD_SETTING_KEYS.map((k) => [k, settingsOf(dd)[k] ?? null])), ...plain(look.settings) }
    : undefined;
  const settingsSame = !settings || DASHBOARD_SETTING_KEYS.every((k) => canonical(settingsOf(dd)[k] ?? null) === canonical(settings[k] ?? null));
  const adminOnly = look.adminOnly ?? dd.adminOnly === true;
  const adminOnlySame = adminOnly === (dd.adminOnly === true);
  if (
    name === dd.name && path === dd.path &&
    canonical(dd.header) === canonical(h) && canonical(dd.background) === canonical(b) && sizeSame && settingsSame &&
    adminOnlySame
  ) return dd;
  const next: LayoutDashboard = { ...dd, name, path };
  if (!adminOnlySame) {
    if (adminOnly) next.adminOnly = true;
    else delete next.adminOnly;
  }
  if (!settingsSame) next.settings = settings;
  if ('header' in look) next.header = h;
  if ('background' in look) next.background = b;
  if (!keepSize) {
    if (size === 'medium') delete next.newItemSize;
    else next.newItemSize = size;
  }
  return next;
}
