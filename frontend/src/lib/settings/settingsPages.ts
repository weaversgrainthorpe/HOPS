import { writable } from 'svelte/store';
/**
 * Settings' pages: the sidebar sections and the Discovery, Dashboards and Database sub-lists, in order. Each
 * label is the page's own title (its h2.section-title), so the sidebar, the page and the browser
 * tab ("<title> — HOPS") all say the same thing. settingsPages.test.ts checks every label against
 * its page's title.
 *
 * Sub-list naming rule (both sub-lists): the first link is the section's own page and carries the
 * section's name (Dashboards, Discovery); every other link is named without the parent's name
 * (Dead links, not "Dashboard dead links"; Detectors, not "Discovery detectors").
 */
export interface SettingsPage {
  href: string;
  label: string;
}

/** The browser-tab title outside Settings (the root layout's). */
export const APP_TITLE = 'HOPS - Home Operations Portal System';

// The sections, in order (Icons after Dashboards, Backgrounds after Icons); Sign out is an action
// (the layout). Discovery is a section like the others: its sub-pages keep it highlighted.
export const SECTIONS: Array<SettingsPage & { icon: string }> = [
  { href: '/settings/dashboards', label: 'Dashboards', icon: 'mdi:view-dashboard-outline' },
  { href: '/settings/icons', label: 'Icons', icon: 'mdi:image-multiple-outline' },
  { href: '/settings/backgrounds', label: 'Backgrounds', icon: 'mdi:wallpaper' },
  { href: '/settings/global', label: 'Global settings', icon: 'mdi:tune' },
  { href: '/settings/discovery', label: 'Discovery', icon: 'mdi:radar' },
  { href: '/settings/helpers', label: 'HOPS helpers', icon: 'mdi:laptop' },
  { href: '/settings/backups', label: 'Backups', icon: 'mdi:backup-restore' },
  // Task 172 (owner NF7): the database check's own page, beside Backups, with the Check database button's icon.
  { href: '/settings/database', label: 'Database', icon: 'mdi:database-check-outline' },
  { href: '/settings/logs', label: 'Logs', icon: 'mdi:text-box-search-outline' },
  { href: '/settings/password', label: 'Password', icon: 'mdi:key' },
  { href: '/settings/reset', label: 'Factory reset', icon: 'mdi:delete-forever' }
];

// Discovery's pages, shown under "Discovery" (and as a chip row on phones) on any Discovery page.
// The list page also covers /new and /[id] (a scan's own pages, which have a back link instead).
export const DISCOVERY_PAGES: SettingsPage[] = [
  { href: '/settings/discovery', label: 'Discovery' },
  // Next to the scans: a file's addresses are checked as a scan of their own ("From your file").
  { href: '/settings/discovery/file', label: 'Sites from a file' },
  { href: '/settings/discovery/detectors', label: 'Detectors' },
  { href: '/settings/discovery/diagnostics', label: 'Diagnostics' }
];

// Dashboards' pages, the same way. The list page is /settings/dashboards itself (a row's Tab order
// is a dialog over it, Task 147).
export const DASHBOARD_PAGES: SettingsPage[] = [
  { href: '/settings/dashboards', label: 'Dashboards' },
  { href: '/settings/dashboards/add-to-hops', label: 'Add to HOPS bookmark' },
  { href: '/settings/dashboards/dead-links', label: 'Dead links' },
  { href: '/settings/dashboards/duplicates', label: 'Duplicates' },
  { href: '/settings/dashboards/blocked-status-checks', label: 'Blocked status checks' }
];

// Database's pages, the same way (Task 195): Check database, then the pictures HOPS removed because it
// couldn't copy them in (the admin notice after an update, a restore or an import links there).
export const DATABASE_PAGES: SettingsPage[] = [
  { href: '/settings/database', label: 'Database' },
  { href: '/settings/database/removed-pictures', label: 'Removed pictures' }
];

/** The pages that aren't in the sidebar, by address. Their titles are their h2s too. */
const OTHER_PAGES: Array<{ match: RegExp; title: string }> = [
  { match: /^\/settings\/discovery\/new\/?$/, title: 'New discovery scan' },
  { match: /^\/settings\/discovery\/[^/]+\/?$/, title: 'Scan results' }
];

/** The title of the settings page at `path`: its sidebar label, else its own name, else "Settings". */
export function settingsPageTitle(path: string): string {
  const p = path.length > 1 ? path.replace(/\/$/, '') : path;
  const listed = [...DISCOVERY_PAGES, ...DASHBOARD_PAGES, ...DATABASE_PAGES, ...SECTIONS].find((s) => s.href === p);
  if (listed) return listed.label;
  const other = OTHER_PAGES.find((o) => o.match.test(p));
  if (other) return other.title;
  // A section's deeper address (none today) still names its section.
  const section = SECTIONS.find((s) => p.startsWith(`${s.href}/`));
  return section ? section.label : 'Settings';
}

/**
 * A page whose title depends on what it shows sets it here while it is open (the results of a "From
 * your file" check are "Check results", not "Scan results": consistency audit 3 CA3-01). The settings
 * layout reads it for the browser tab; the page clears it when it closes.
 */
export const pageTitleOverride = writable<string | null>(null);

/** The browser-tab title for a settings page. */
export const settingsDocumentTitle = (path: string) => `${settingsPageTitle(path)} — HOPS`;
