// The Edit dashboard dialog's fields (name, address, header, background, New item size) applied to
// a dashboard. Pure: the edit session (draft, one undo step) and the direct save from Settings ›
// Dashboards (one revision-checked PUT) both build the dashboard to keep with this, so the two
// places can never apply the dialog differently.
import type { Background, HeaderConfig } from '$lib/types';
import type { ItemSize, LayoutDashboard } from '$lib/types/layout';
import { sizeOf } from '$lib/layout/geometry';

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
  if (
    name === dd.name && path === dd.path &&
    canonical(dd.header) === canonical(h) && canonical(dd.background) === canonical(b) && sizeSame
  ) return dd;
  const next: LayoutDashboard = { ...dd, name, path };
  if ('header' in look) next.header = h;
  if ('background' in look) next.background = b;
  if (!keepSize) {
    if (size === 'medium') delete next.newItemSize;
    else next.newItemSize = size;
  }
  return next;
}
