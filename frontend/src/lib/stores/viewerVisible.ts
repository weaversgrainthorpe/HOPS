import { derived, type Readable } from 'svelte/store';
import { dashboards, layoutDoc } from './config';
import { isAuthenticated } from './auth';
import { phoneScreen } from './phoneScreen';
import type { ConfigDashboard, TreeDashboard, TreeConfig } from '#lib/types/layout.ts';

/**
 * Admin only dashboards (Task 93) are for a signed-in admin on a wider screen. HOPS never sends them to
 * anyone not signed in; this is the page's own rule on top, for a store that still holds them: not signed in
 * (a sign-out whose logout call failed, so the cookie may still read the admin's view) or a narrow screen
 * (Task 92: a narrow screen is view only, as for a visitor) leaves them out. THE one rule: the switcher,
 * Search, "/" and the dashboard page all use it.
 */
export function viewerVisible<T extends Pick<TreeDashboard, 'adminOnly'>>(list: readonly T[], signedIn: boolean, narrow: boolean): T[] {
  return signedIn && !narrow ? [...list] : list.filter((d) => d.adminOnly !== true);
}

/** Whether this page shows Admin only dashboards at all (signed in, on a wider screen). */
export const showsAdminOnly: Readable<boolean> = derived([isAuthenticated, phoneScreen], ([$a, $p]) => $a && !$p);

/** The dashboards, in display order, that this page may show (viewerVisible). */
export const visibleDashboards: Readable<ConfigDashboard[]> = derived([dashboards, showsAdminOnly], ([$d, $s]) =>
  viewerVisible($d, $s, false)
);

/** The held document with only the dashboards this page may show (Search's index). */
export const visibleLayoutDoc: Readable<TreeConfig | null> = derived([layoutDoc, showsAdminOnly], ([$doc, $s]) =>
  $doc && !$s && $doc.dashboards.some((d) => d.adminOnly === true)
    ? { ...$doc, dashboards: viewerVisible($doc.dashboards, false, false) }
    : $doc
);
